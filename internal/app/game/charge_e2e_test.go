package game_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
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
