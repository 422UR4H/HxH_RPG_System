package game_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A cobrança do round disputado na sala (Task 7, I-1): o round que fecha cobra os status, a Vida
// vai ao mestre e ao dono, e tudo é gravado na transação do fim do round.

// bleedOn põe um Sangrando no personagem, antes de conectar (nada em voo).
func (f *combatFixture) bleedOn(t *testing.T, charID uuid.UUID, intensity int) uuid.UUID {
	t.Helper()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	e := statuseffect.Effect{
		ID: uuid.New(), CharacterID: charID, Kind: statuseffect.KindBleeding,
		Params: statuseffect.Params{Intensity: intensity}, AppliedAt: at, UpdatedAt: at,
	}
	f.session.ReplaceStatusEffects(charID, append(f.session.StatusEffectsOf(charID), e))
	return e.ID
}

func TestE2E_RaceRoundChargesBleeding(t *testing.T) {
	f := newCombatFixture(t)
	f.bleedOn(t, f.attackerID, 15)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	for who, c := range map[string]*collector{"master": mc, "owner": pc} {
		deadline := time.Now().Add(2 * time.Second)
		var got []game.CharacterHpChangedPayload
		for time.Now().Before(deadline) {
			if got = hpChangesFor(t, c, f.attackerID); len(got) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(got) != 1 || got[0].HPChange != -1 {
			t.Fatalf("%s hp changes of the bleeder = %+v, want one of -1", who, got)
		}
	}
	// Gravado na transação do fim do round: o efeito (com o evento da cobrança), a ficha, o livro.
	calls := f.roundRepo.roundCloseCalls()
	if len(calls) == 0 {
		t.Fatal("PersistRoundClose was never called")
	}
	w := calls[len(calls)-1].writes
	if len(w.Automatic.Charges) != 1 || len(w.StatusBars) != 1 || w.StatusBars[0].CharacterID != f.attackerID {
		t.Fatalf("round close writes = %+v, want the charge and the bleeder's bars", w)
	}
	// Só a reserva mudou (15 = 1 de Vida e reserva 5): o efeito é gravado, sem evento.
	if len(w.StatusEffects) != 1 || w.StatusEffects[0].Effect.CharacterID != f.attackerID ||
		w.StatusEffects[0].Effect.Params.Reserve != 5 || w.StatusEffects[0].Event != nil {
		t.Fatalf("status writes = %+v, want the bleeding with reserve 5 and no event", w.StatusEffects)
	}
}

// Um lote de aplicar que não muda nada (Atordoado com pontos + Atordoado sem pontos = o mesmo,
// "sem evento nem mensagem") não manda nada a ninguém.
func TestE2E_NoOpApplyIsSilent(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "stunned", "params": map[string]any{"points": 3},
	})
	awaitStatusCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	before := map[*collector]int{mc: len(mc.snapshotMessages()), pc: len(pc.snapshotMessages()), bc: len(bc.snapshotMessages())}
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "stunned"})
	chatBarrier(t, master, mc, pc, bc)
	for c, n := range before {
		for _, m := range c.snapshotMessages()[n:] {
			if m.Type != game.MsgTypeChatMessage {
				t.Fatalf("the no-op apply sent %s", m.Type)
			}
		}
	}
}

// O atordoamento do golpe (E10): o stun aparece no resolution_updated aberto só ao mestre; no
// fechamento o teste vai em automatic_tests (cause hit, com o turno) antes do turn_closed, e a
// falha vira o Atordoado.
func TestE2E_HitStunAtTheClose(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// Os dados do ataque caem no envio; os da abertura (a Tenacidade do alvo inclusive) caem 1:
	// o alvo falha no atordoamento.
	f.enqueueAttackAt(t, player, f.attackerID, f.npcID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the attack on the NPC was never queued")
	}
	f.inRoomLock(t, func() { f.setRollSource(faceSource(1)) })
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("no turn opened")
	}
	turnID := lastTurnOpened(t, mc).TurnID
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("the master never got the open resolution")
	}
	var open game.ResolutionUpdatedPayload
	for _, m := range mc.snapshotMessages() {
		if m.Type == game.MsgTypeResolutionUpdate {
			if err := json.Unmarshal(m.Payload, &open); err != nil {
				t.Fatal(err)
			}
		}
	}
	var stun *game.StunPayload
	for _, tg := range open.Targets {
		if tg.TargetID == f.npcID {
			stun = tg.Stun
		}
	}
	if stun == nil || stun.Outcome == nil || stun.Total != nil || stun.FinalDamage <= 0 {
		t.Fatalf("open stun = %+v, want the master's shape with a final damage", stun)
	}

	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatal("the turn never closed")
	}
	msgs := mc.snapshotMessages()
	auto, closed := -1, -1
	for i, m := range msgs {
		switch m.Type {
		case game.MsgTypeAutomaticTests:
			if auto < 0 {
				auto = i
			}
		case game.MsgTypeTurnClosed:
			closed = i
		}
	}
	if auto < 0 || auto > closed {
		t.Fatalf("automatic_tests at %d, turn_closed at %d: want the test before the close", auto, closed)
	}
	var at struct {
		Tests []map[string]any `json:"tests"`
	}
	if err := json.Unmarshal(msgs[auto].Payload, &at); err != nil || len(at.Tests) != 1 {
		t.Fatalf("automatic_tests = %s (%v)", msgs[auto].Payload, err)
	}
	if at.Tests[0]["cause"] != "hit" || at.Tests[0]["turnId"] != turnID.String() || at.Tests[0]["origin"] != "automatic" {
		t.Fatalf("automatic test = %+v, want cause hit with the turn", at.Tests[0])
	}
	// Nenhum jogador recebeu o stun no cálculo aberto.
	for who, c := range map[string]*collector{"player": pc, "blind": bc} {
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeResolutionUpdate {
				continue
			}
			var p game.ResolutionUpdatedPayload
			_ = json.Unmarshal(m.Payload, &p)
			if p.IsSettled {
				continue
			}
			for _, tg := range p.Targets {
				if tg.Stun != nil {
					t.Fatalf("%s got the open stun", who)
				}
			}
		}
	}
	// O teste fica gravado com o fechamento do turno.
	f.awaitPersisted(t)
	cds := f.roundRepo.closeData()
	if n := len(cds[len(cds)-1].Automatic.Tests); n != 1 {
		t.Fatalf("automatic tests in the turn close = %d, want 1", n)
	}
	if !stun.Failed || stun.Points != stun.FinalDamage-*stunTotal(stun) {
		t.Fatalf("stun = %+v, want a failure (all dice 1)", *stun)
	}
	if _, i := awaitStunned(t, mc, f.npcID); i > closed {
		t.Fatalf("the Stunned came after turn_closed")
	}
}

func awaitStunned(t *testing.T, c *collector, charID uuid.UUID) (game.StatusEffectsUpdatedPayload, int) {
	t.Helper()
	for i, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeStatusEffectsUpdated {
			continue
		}
		var u game.StatusEffectsUpdatedPayload
		_ = json.Unmarshal(m.Payload, &u)
		if u.CharacterID != charID {
			continue
		}
		for _, e := range u.StatusEffects {
			if e.Kind == string(statuseffect.KindStunned) {
				return u, i
			}
		}
	}
	t.Fatal("no Stunned was announced")
	return game.StatusEffectsUpdatedPayload{}, -1
}

func stunTotal(s *game.StunPayload) *int {
	n := s.Outcome.Total
	return &n
}

// Review Focus 2: um Sangrando aplicado no meio do round, com turno aberto, não é cobrado no
// fechamento do turno — só uma vez, no fechamento do round.
func TestE2E_BleedingAppliedInAnOpenTurnIsChargedOnceAtTheRound(t *testing.T) {
	f := newCombatFixture(t, withStatusEffects)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	raceRoundWithOneOpenTurn(t, f, master, player, mc, pc)
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String()}, "kind": "bleeding", "params": map[string]any{"intensity": 10},
	})
	if !mc.await(game.MsgTypeStatusEffectsUpdated, 2*time.Second) {
		t.Fatal("the bleeding was never announced")
	}
	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatal("the turn never closed")
	}
	chatBarrier(t, master, mc)
	if got := hpChangesFor(t, mc, f.attackerID); len(got) != 0 {
		t.Fatalf("hp changes at the turn close = %+v, want none", got)
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	chatBarrier(t, master, mc)
	if got := hpChangesFor(t, mc, f.attackerID); len(got) != 1 || got[0].HPChange != -1 {
		t.Fatalf("hp changes after the round = %+v, want one of -1", got)
	}
}

// Review Focus 5: o teste de recuperação vai a quem vê o status — o dono do PC recebe o do seu
// personagem; o de um NPC com status só do mestre não chega a jogador nenhum.
func TestE2E_RecoveryTestReachesOnlyWhoSeesTheStatus(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	weak := func(charID uuid.UUID, aud *statuseffect.Audience) {
		at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
		e := statuseffect.Effect{
			ID: uuid.New(), CharacterID: charID, Kind: statuseffect.KindWeakened, Aptitude: statuseffect.AptitudeMental,
			Params:   statuseffect.Params{Penalty: 1, Exit: statuseffect.ExitRecovery, Points: 50},
			Audience: aud, AppliedAt: at, UpdatedAt: at,
		}
		f.session.ReplaceStatusEffects(charID, append(f.session.StatusEffectsOf(charID), e))
	}
	weak(f.attackerID, nil)
	weak(f.npcID, &statuseffect.Audience{Owner: true})
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	chatBarrier(t, master, mc, pc, bc)
	tests := func(c *collector) []string {
		var out []string
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeAutomaticTests {
				continue
			}
			var p struct {
				Tests []struct {
					CharacterID string `json:"characterId"`
					Cause       string `json:"cause"`
				} `json:"tests"`
			}
			_ = json.Unmarshal(m.Payload, &p)
			for _, tt := range p.Tests {
				if tt.Cause == "round" {
					out = append(out, tt.CharacterID)
				}
			}
		}
		return out
	}
	if got := tests(mc); len(got) != 2 {
		t.Fatalf("master recovery tests = %v, want both", got)
	}
	if got := tests(pc); len(got) != 1 || got[0] != f.attackerID.String() {
		t.Fatalf("owner recovery tests = %v, want only the attacker's", got)
	}
	for _, id := range tests(bc) {
		if id == f.npcID.String() {
			t.Fatal("the blind player got the NPC's master-only recovery test")
		}
	}
}

// replayStatus aplica gravações de status como o banco as aplica (upsert/DELETE por uuid, a
// última vence) e devolve o estado final dos efeitos de charID.
func replayStatus(ops []statuseffect.Write, charID uuid.UUID) map[uuid.UUID]statuseffect.Effect {
	out := map[uuid.UUID]statuseffect.Effect{}
	for _, w := range ops {
		if w.Effect.CharacterID != charID {
			continue
		}
		if w.Delete {
			delete(out, w.Effect.ID)
			continue
		}
		out[w.Effect.ID] = w.Effect
	}
	return out
}

// C-1: o último golpe de um round disputado deixa o alvo Atordoado no fechamento, e a cobrança
// do round, no MESMO open_next_action, rola a recuperação dele. A transação grava o Atordoado do
// fechamento antes da cobrança (a ordem da sessão), e o banco relido bate com a sessão.
func TestE2E_HitStunAndRecoveryChargeInTheSameOpenNextAction(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, _ := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{Mode: string(enum.Race)})
	if !mc.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
		t.Fatal("the regime switch was never announced")
	}
	f.enqueueAttackAt(t, player, f.attackerID, f.npcID)
	if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the attack was never enqueued")
	}
	f.inRoomLock(t, func() { f.setRollSource(faceSource(1)) })
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("no turn opened")
	}
	// Fecha o turno e, sem nada na fila, o round: o Atordoado e a cobrança no mesmo comando.
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	f.awaitPersisted(t)
	cds := f.roundRepo.closeData()
	ops := cds[len(cds)-1].StatusEffects
	var stunned uuid.UUID
	applied, charged := -1, -1
	for i, w := range ops {
		if w.Effect.CharacterID == f.npcID && w.Effect.Kind == statuseffect.KindStunned &&
			w.Event != nil && w.Event.Change == statuseffect.ChangeApplied {
			applied, stunned = i, w.Effect.ID
		}
	}
	for i, w := range ops {
		if w.Effect.ID == stunned && i != applied {
			charged = i
		}
	}
	if applied < 0 || charged < 0 || charged < applied {
		t.Fatalf("stunned writes at %d (close) and %d (charge): want the close first, then the charge — ops %+v",
			applied, charged, ops)
	}
	if n := len(cds[len(cds)-1].Automatic.Charges); n != 1 {
		t.Fatalf("charges in the turn close transaction = %d, want 1", n)
	}
	// O "reinício": o banco relido (a última escrita vence) tem o Atordoado que a sessão tem.
	disk := replayStatus(ops, f.npcID)
	var live *statuseffect.Effect
	f.inRoomLock(t, func() {
		for _, e := range f.session.StatusEffectsOf(f.npcID) {
			if e.ID == stunned {
				c := e
				live = &c
			}
		}
	})
	got, onDisk := disk[stunned]
	if (live == nil) != !onDisk || (live != nil && got.Params.Points != live.Params.Points) {
		t.Fatalf("disk stunned = %+v (%v), session = %+v", got, onDisk, live)
	}
}

// I-1: a cobrança é uma unidade. Um PersistRoundClose que falha a deixa pendente; o flush de fora
// de turno nunca grava os efeitos dela sem o livro (vai pelo gravador que leva tudo, ou fica); e
// o end_match leva o livro e os testes automáticos.
func TestE2E_FailedRoundCloseChargeHealsAsOneUnit(t *testing.T) {
	statusStore := &fakeStatusEffectStore{}
	skillStore := &fakeSkillTestStore{}
	ends := &fakeMatchEndRepo{}
	f := newCombatFixture(t, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.StatusEffectRepo = statusStore
		d.SkillTestRepo = skillStore
		d.ClockUC = appmatch.NewClockCommandsUC(fakeMatchGetter{storyStart: time.Date(1999, 4, 1, 0, 0, 0, 0, time.UTC)})
		d.ClockRepo = &fakeClockRepo{}
		d.MatchEndRepo = ends
	}))
	bleed := f.bleedOn(t, f.attackerID, 15)
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	f.session.ReplaceStatusEffects(f.attackerID, append(f.session.StatusEffectsOf(f.attackerID), statuseffect.Effect{
		ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindWeakened, Aptitude: statuseffect.AptitudeMental,
		Params:    statuseffect.Params{Penalty: 1, Exit: statuseffect.ExitRecovery, Points: 50},
		AppliedAt: at, UpdatedAt: at,
	}))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	f.roundRepo.setFailRoundClose(errors.New("connection reset"))
	skillStore.setFail(errors.New("connection reset"))
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	// Uma gravação de fora de turno com a cobrança pendente: o gravador que leva tudo falha, e o
	// dos efeitos sozinho não pode levar os da cobrança.
	applyProneAndWait(t, master, mc, f.victimID)
	statusStore.mu.Lock()
	for _, call := range statusStore.tried {
		for _, w := range call {
			if w.Effect.ID == bleed {
				statusStore.mu.Unlock()
				t.Fatal("flushStatusEffects wrote the charge's bleeding without its ledger")
			}
		}
	}
	statusStore.mu.Unlock()

	sendWS(t, master, string(game.MsgTypeEndMatch), map[string]any{"storyAt": "2000-01-01T05:00:00"})
	awaitMatchEnded(t, mc)
	ws := ends.writes()
	if len(ws) != 1 {
		t.Fatalf("PersistMatchEnd calls = %d, want 1", len(ws))
	}
	d := ws[0]
	if len(d.Automatic.Charges) != 1 || len(d.Automatic.Tests) != 1 || d.Automatic.MatchID != f.matchUUID {
		t.Fatalf("end automatic = %+v, want the charge and its recovery test", d.Automatic)
	}
	found := false
	for _, w := range d.StatusEffects {
		found = found || w.Effect.ID == bleed
	}
	if !found {
		t.Fatalf("end status effects = %+v, want the charge's bleeding with its ledger", d.StatusEffects)
	}
}

// atTheMinimum põe o HP do personagem no mínimo da barra: qualquer perda o mata. Só antes de
// conectar, ou dentro de inRoomLock.
func (f *combatFixture) atTheMinimum(t *testing.T, charID uuid.UUID) {
	t.Helper()
	sheet, err := f.session.GetCharSheet(charID)
	if err != nil {
		t.Fatalf("GetCharSheet: %v", err)
	}
	bar := sheet.GetAllStatusBar()[enum.Health]
	if err := bar.SetCurrent(bar.GetMin()); err != nil {
		t.Fatalf("SetCurrent: %v", err)
	}
}

// queuedOf devolve a ação na fila do ator (a primeira), lida sob a trava da sala.
func (f *combatFixture) queuedOf(t *testing.T, actorID uuid.UUID) *uuid.UUID {
	t.Helper()
	var id *uuid.UUID
	f.inRoomLock(t, func() {
		for _, a := range f.session.PendingActions() {
			if a.GetActorID() == actorID {
				x := a.GetID()
				id = &x
				return
			}
		}
	})
	return id
}

// I-2: a morte pela perda por round tira da fila a ação do morto (action_cancelled), e o registro
// vai com a cobrança, na transação do fim do round (M-2).
func TestE2E_DeathByTheRoundLossDropsTheQueue(t *testing.T) {
	f := newCombatFixture(t)
	f.bleedOn(t, f.attackerID, 10)
	f.atTheMinimum(t, f.attackerID)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	// A segunda ação do atacante não paga o preço neste round: fica na fila e o round fecha.
	queuedBefore := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttack(t, player)
	deadline := time.Now().Add(2 * time.Second)
	for mc.count(game.MsgTypeActionQueued) == queuedBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	queued := f.queuedOf(t, f.attackerID)
	if queued == nil {
		t.Fatalf("no queued action of the attacker; errors %v", errorCodes(t, pc))
	}
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed (the second action may still pay its price)")
	}
	awaitCancelled(t, "master", mc, *queued)
	awaitCancelled(t, "owner", pc, *queued)
	calls := f.roundRepo.roundCloseCalls()
	w := calls[len(calls)-1].writes
	if len(w.Automatic.CancelledActions) != 1 || w.Automatic.CancelledActions[0].UUID != *queued {
		t.Fatalf("round close cancelled actions = %+v, want the dead's queued action", w.Automatic.CancelledActions)
	}
}

// I-2: a morte pelo dano da falha de um teste tira a fila do morto.
func TestE2E_DeathBySkillTestDamageDropsTheQueue(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	f.atTheMinimum(t, f.victimID)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	f.enqueueAttackAt(t, player, f.victimID, f.attackerID)
	if !mc.await(game.MsgTypeActionQueued, 2*time.Second) {
		t.Fatal("the victim's action was never queued")
	}
	queued := f.queuedOf(t, f.victimID)
	if queued == nil {
		t.Fatal("no queued action of the victim")
	}
	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{"damage": map[string]any{"value": 2, "defendable": false}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitDead(t, "master", mc, f.victimID)
	awaitCancelled(t, "master", mc, *queued)
	awaitCancelled(t, "owner", pc, *queued)
}

// I-2: editar a intensidade para 0 pelo fio é a remoção com o último desconto: o efeito sai
// (removed), a Vida cai 1 (reserva 5–9) e, no mínimo da barra, o personagem morre.
func TestE2E_EditToIntensityZeroOverTheWire(t *testing.T) {
	for _, lethal := range []bool{false, true} {
		name := map[bool]string{false: "discount", true: "lethal"}[lethal]
		t.Run(name, func(t *testing.T) {
			f := newStatusFixture(t)
			f.seedStatusBoard(t, statusNPCInSight)
			at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
			poison := statuseffect.Effect{
				ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindPoisoned,
				Params: statuseffect.Params{Intensity: 10, Reserve: 7}, AppliedAt: at, UpdatedAt: at,
			}
			f.session.ReplaceStatusEffects(f.attackerID, append(f.session.StatusEffectsOf(f.attackerID), poison))
			if lethal {
				f.atTheMinimum(t, f.attackerID)
			}
			master, player, blind, mc, pc, _ := f.connectTable(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			zero := 0
			sendWS(t, master, string(game.MsgTypeEditStatusEffect), game.EditStatusEffectPayload{
				StatusEffectID: poison.ID, Params: &game.StatusEffectParamsPayload{Intensity: &zero},
			})
			for who, c := range map[string]*collector{"master": mc, "owner": pc} {
				deadline := time.Now().Add(2 * time.Second)
				var got []game.CharacterHpChangedPayload
				for time.Now().Before(deadline) {
					if got = hpChangesFor(t, c, f.attackerID); len(got) > 0 {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				if len(got) != 1 || got[0].HPChange != -1 {
					t.Fatalf("%s hp changes = %+v, want one of -1", who, got)
				}
			}
			chatBarrier(t, master, mc)
			last := lastStatusUpdate(t, mc)
			for _, e := range last.StatusEffects {
				if e.ID == poison.ID {
					t.Fatalf("the poisoned is still listed: %+v", last.StatusEffects)
				}
			}
			if lethal {
				awaitDead(t, "master", mc, f.attackerID)
			}
		})
	}
}

// I-2: o Atordoado que sai na cobrança do round com sobra (o teste passou dos pontos) dá a sobra
// de velocidade ao próximo ato do personagem. Ela mora no ledger do duelo (LifetimeNextOwnAct,
// desde o merge do #128): as duas ações iguais na fila a mostram até a primeira abrir e gastá-la;
// a outra é re-derivada sem ela e re-descrita ao mestre.
func TestE2E_StunnedExitSpeedsUpTheNextAction(t *testing.T) {
	f := newCombatFixture(t)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	roundWithOneClosedTurn(t, f, master, player, mc, pc)
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	f.inRoomLock(t, func() {
		f.session.ReplaceStatusEffects(f.attackerID, append(f.session.StatusEffectsOf(f.attackerID), statuseffect.Effect{
			ID: uuid.New(), CharacterID: f.attackerID, Kind: statuseffect.KindStunned,
			Params: statuseffect.Params{Points: 1}, AppliedAt: at, UpdatedAt: at,
		}))
	})
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	f.awaitPersisted(t)
	calls := f.roundRepo.roundCloseCalls()
	tests := calls[len(calls)-1].writes.Automatic.Tests
	if len(tests) != 1 || tests[0].Leftover <= 0 {
		t.Fatalf("recovery tests = %+v, want one with a leftover", tests)
	}
	left := tests[0].Leftover

	// Dados iguais nas duas ações: a diferença de velocidade é só o bônus.
	f.inRoomLock(t, func() { f.setRollSource(faceSource(3)) })
	for i := 0; i < 2; i++ {
		before := mc.count(game.MsgTypeActionQueued)
		f.enqueueAttack(t, player)
		deadline := time.Now().Add(2 * time.Second)
		for mc.count(game.MsgTypeActionQueued) == before && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	var bonuses, speeds []int
	f.inRoomLock(t, func() {
		for _, a := range f.session.PendingActions() {
			if a.GetActorID() == f.attackerID {
				bonuses = append(bonuses, a.RecoveryBonus.Action)
				speeds = append(speeds, a.Speed.Result)
			}
		}
	})
	if len(bonuses) != 2 {
		t.Fatalf("queued actions of the attacker = %d, want 2 (errors %v)", len(bonuses), errorCodes(t, pc))
	}
	if bonuses[0] != left || bonuses[1] != left || speeds[0] != speeds[1] {
		t.Fatalf("bonuses %v, speeds %v, want +%d on both queued actions", bonuses, speeds, left)
	}
	queuedBefore := mc.count(game.MsgTypeActionQueued)
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatalf("no turn opened (errors %v)", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc)
	var opened *action.Action
	bonuses, speeds = nil, nil
	f.inRoomLock(t, func() {
		opened = f.session.GetActiveRound().CurrentTurn().ActionRef()
		for _, a := range f.session.PendingActions() {
			if a.GetActorID() == f.attackerID {
				bonuses = append(bonuses, a.RecoveryBonus.Action)
				speeds = append(speeds, a.Speed.Result)
			}
		}
	})
	if opened.GetActorID() != f.attackerID || opened.RecoveryBonus.Action != left {
		t.Fatalf("opened %v with bonus %+v, want the attacker's with +%d", opened.GetActorID(), opened.RecoveryBonus, left)
	}
	if len(bonuses) != 1 || bonuses[0] != 0 || opened.Speed.Result-speeds[0] != left {
		t.Fatalf("left in the queue: bonuses %v, speeds %v (opened %d), want one without the bonus", bonuses, speeds, opened.Speed.Result)
	}
	if mc.count(game.MsgTypeActionQueued) == queuedBefore {
		t.Error("the master was not told the queued action lost the leftover (action_queued)")
	}
}

// N-1: a cobrança que mata no mesmo open_next_action que fecha um turno leva as canceladas na
// unidade dela. O fechamento do turno falha; a gravação que vem depois (o salvamento do fim do
// round) as leva, uma vez, apontando o round e não o turno que não virou linha.
func TestE2E_ChargeDeathCancellationSurvivesAFailedTurnClose(t *testing.T) {
	f := newCombatFixture(t)
	f.bleedOn(t, f.attackerID, 10)
	f.atTheMinimum(t, f.attackerID)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	raceRoundWithOneOpenTurn(t, f, master, player, mc, pc)
	before := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttack(t, player)
	deadline := time.Now().Add(2 * time.Second)
	for mc.count(game.MsgTypeActionQueued) == before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	queued := f.queuedOf(t, f.attackerID)
	if queued == nil {
		t.Fatalf("no queued action of the attacker; errors %v", errorCodes(t, pc))
	}
	f.roundRepo.setFailPersist(errors.New("connection reset"))
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	awaitCancelled(t, "master", mc, *queued)
	deadline = time.Now().Add(2 * time.Second)
	for len(f.roundRepo.roundCloseCalls()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if cds := f.roundRepo.closeData(); len(cds) != 0 {
		t.Fatalf("PersistTurnClose succeeded %d time(s), want the failure", len(cds))
	}
	written := 0
	for _, c := range f.roundRepo.roundCloseCalls() {
		for _, rec := range c.writes.Automatic.CancelledActions {
			if rec.UUID != *queued {
				continue
			}
			written++
			if rec.TurnUUID != nil {
				t.Fatalf("the charge's cancellation points at turn %s, want none (the round)", *rec.TurnUUID)
			}
		}
	}
	if written != 1 {
		t.Fatalf("the charge's cancellation was written %d time(s), want once", written)
	}
}

// N-2: com o fim do round que a cobrança cancelou ainda não gravado, o flush de fora de turno que
// leva a cobrança (SkillTestRepo.Write) grava primeiro as linhas de cena/round que as canceladas
// referenciam: a FK nunca barra o flush.
func TestE2E_ChargeFlushEnsuresTheRoundRowsFirst(t *testing.T) {
	skillStore := &fakeSkillTestStore{}
	f := newSkillTestFixture(t, skillStore, &fakeStatusEffectStore{})
	f.bleedOn(t, f.attackerID, 10)
	f.atTheMinimum(t, f.attackerID)
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc, pc := collectFrom(master), collectFrom(player)

	round1, _ := roundWithOneClosedTurn(t, f, master, player, mc, pc)
	before := mc.count(game.MsgTypeActionQueued)
	f.enqueueAttack(t, player)
	deadline := time.Now().Add(2 * time.Second)
	for mc.count(game.MsgTypeActionQueued) == before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	queued := f.queuedOf(t, f.attackerID)
	if queued == nil {
		t.Fatalf("no queued action of the attacker; errors %v", errorCodes(t, pc))
	}
	f.roundRepo.setFailRoundClose(errors.New("connection reset"))
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	awaitCancelled(t, "master", mc, *queued)
	f.roundRepo.setFailRoundClose(nil)

	// Uma gravação de fora de turno: o pedido de teste dispara o flushSkillTests.
	sendRequestSkillTest(t, master, skillRequest(5, f.victimID))
	awaitSkillTestCount(t, "master", mc, 1)
	deadline = time.Now().Add(2 * time.Second)
	carried := false
	for !carried && time.Now().Before(deadline) {
		for _, c := range skillStore.snapshot() {
			for _, rec := range c.auto.CancelledActions {
				carried = carried || rec.UUID == *queued
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !carried {
		t.Fatal("the flush never carried the charge's cancellation")
	}
	calls := f.roundRepo.roundCloseCalls()
	if len(calls) != 1 || calls[0].closed == nil || calls[0].closed.GetID() != round1 || !calls[0].writes.Automatic.Empty() {
		t.Fatalf("round close calls = %+v, want the round rows ensured (round %s) before the flush", calls, round1)
	}
}

// N-3: o alvo que o golpe atordoou e deixou vivo, e que a cobrança do mesmo open_next_action
// matou, não "morreu no golpe": o mestre recebe o stun dele na resolução liquidada.
func TestE2E_SettledStunIgnoresTheChargeDeath(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	f.bleedOn(t, f.npcID, 10)
	master, player, blind, mc, pc, _ := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendWS(t, master, string(game.MsgTypeChangeRoundMode), game.ChangeRoundModePayload{Mode: string(enum.Race)})
	if !mc.await(game.MsgTypeRoundModeChanged, 2*time.Second) {
		t.Fatal("the regime switch was never announced")
	}
	f.enqueueAttackAt(t, player, f.attackerID, f.npcID)
	if !pc.await(game.MsgTypeActionEnqueued, 2*time.Second) {
		t.Fatal("the attack was never enqueued")
	}
	f.inRoomLock(t, func() { f.setRollSource(faceSource(1)) })
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeTurnOpened, 2*time.Second) {
		t.Fatal("no turn opened")
	}
	turnID := lastTurnOpened(t, mc).TurnID
	// O golpe deixa o NPC exatamente no mínimo (vivo); a perda do round o mata depois.
	f.inRoomLock(t, func() {
		res := f.session.ResolveOpenTurn()
		for _, cr := range res.CharacterResults {
			if cr.TargetID != f.npcID {
				continue
			}
			if cr.Stun == nil || cr.EffectiveDamage <= 0 {
				t.Errorf("open result = %+v, want damage and a stun", cr)
				return
			}
			sheet, err := f.session.GetCharSheet(f.npcID)
			if err != nil {
				t.Error(err)
				return
			}
			bar := sheet.GetAllStatusBar()[enum.Health]
			if err := bar.SetCurrent(bar.GetMin() + cr.EffectiveDamage); err != nil {
				t.Error(err)
			}
		}
	})
	sendWS(t, master, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	awaitDead(t, "master", mc, f.npcID)
	var settled *game.ResolutionUpdatedPayload
	for _, m := range mc.snapshotMessages() {
		if m.Type != game.MsgTypeResolutionUpdate {
			continue
		}
		var p game.ResolutionUpdatedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.TurnID == turnID {
			settled = &p
		}
	}
	if settled == nil {
		t.Fatal("no settled resolution")
	}
	for _, tg := range settled.Targets {
		if tg.TargetID == f.npcID && tg.Stun == nil {
			t.Fatal("the master lost the stun of a target the charge (not the hit) killed")
		}
	}
}
