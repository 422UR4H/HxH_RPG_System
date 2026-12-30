package game_test

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// O relógio que cobra os status (fase 3, PR 2, Task 8): o salto com prévia, o recuo com a
// pergunta, a troca de cena como uma cobrança clock e o tempo real que pausa antes da morte.

var clockStart = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// lastOf devolve o payload da última mensagem do tipo, esperando por ela até 2 s.
func lastOf[T any](t *testing.T, c *collector, typ game.MessageType) T {
	t.Helper()
	if !c.await(typ, 2*time.Second) {
		t.Fatalf("%s never arrived", typ)
	}
	msgs := c.snapshotMessages()
	var out T
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type == typ {
			if err := json.Unmarshal(msgs[i].Payload, &out); err != nil {
				t.Fatalf("unmarshal %s: %v", typ, err)
			}
			return out
		}
	}
	return out
}

// hpOf lê a Vida e o mínimo da barra sob a trava da sala.
func (cf *clockFixture) hpOf(t *testing.T, id uuid.UUID) (cur, minHP int) {
	t.Helper()
	cf.inRoomLock(t, func() {
		sh, err := cf.session.GetCharSheet(id)
		if err != nil {
			t.Fatalf("sheet %s: %v", id, err)
		}
		b := sh.GetAllStatusBar()[enum.Health]
		cur, minHP = b.GetCurrent(), b.GetMin()
	})
	return cur, minHP
}

// storyNow lê o relógio da sessão sob a trava.
func (cf *clockFixture) storyNow(t *testing.T) time.Time {
	t.Helper()
	var at time.Time
	cf.inRoomLock(t, func() { at = cf.session.Clock().Now(cf.now.Now()) })
	return at
}

// chatBarrierMaster: tudo o que o mestre mandou antes já foi tratado (chatBarrier).
func chatBarrierMaster(t *testing.T, cf *clockFixture, mc *collector) {
	t.Helper()
	chatBarrier(t, cf.masterConn, mc)
}

func awaitClockWrites(t *testing.T, cf *clockFixture, n int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(cf.repo.chargeWrites()) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("clock saves with a charge = %d, want %d", len(cf.repo.chargeWrites()), n)
}

// Salto de 1 h com Sangrando: o relógio não anda, o mestre (só ele) recebe a prévia, e a
// confirmação aplica a mesma Vida da prévia, gravada com o relógio numa transação (causa clock).
func TestE2E_ClockJumpPreviewThenConfirm(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 3)
	mc, pc := cf.connectCollectors(t)
	hp0, _ := cf.hpOf(t, cf.attackerID)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 3600})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if pv.From != "2000-01-01T00:00:00" || pv.To != "2000-01-01T01:00:00" || len(pv.Characters) != 1 ||
		pv.Characters[0].CharacterID != cf.attackerID || pv.Characters[0].HPLost <= 0 {
		t.Fatalf("preview = %+v", pv)
	}
	chatBarrierMaster(t, cf, mc)
	if !cf.storyNow(t).Equal(clockStart) || mc.count(game.MsgTypeClockChanged) != 0 {
		t.Fatal("the clock moved on a preview")
	}
	if pc.count(game.MsgTypeClockJumpPreview) != 0 {
		t.Fatal("the player got the preview")
	}

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 3600, "confirmPreview": pv.PreviewID})
	got := awaitClockChanged(t, pc, 1)
	if got.Change.Kind != "adjust" || strOf(got.Clock.StoryAt) != "2000-01-01T01:00:00" {
		t.Fatalf("clock_changed = %+v", got)
	}
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != pv.Characters[0].HP || hp0-hp != pv.Characters[0].HPLost {
		t.Fatalf("HP after the confirm = %d (from %d), preview said %d (-%d)", hp, hp0, pv.Characters[0].HP, pv.Characters[0].HPLost)
	}
	ch := hpChangesFor(t, pc, cf.attackerID)
	if len(ch) != 1 || ch[0].HP != pv.Characters[0].HP {
		t.Fatalf("owner hp changes = %+v", ch)
	}
	awaitClockWrites(t, cf, 1)
	w := cf.repo.chargeWrites()[0]
	if len(w.Automatic.Charges) != 1 || w.Automatic.Charges[0].Cause != statustick.CauseClock ||
		len(w.StatusBars) != 1 || w.StatusBars[0].CharacterID != cf.attackerID {
		t.Fatalf("clock save writes = %+v, want the clock charge and the bleeder's bars", w)
	}
	// A prévia usada some: confirmar de novo é uma prévia que não existe mais.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 3600, "confirmPreview": pv.PreviewID})
	awaitClockError(t, mc, "invalid_payload")
}

// Review Focus 3: uma mudança de status entre a prévia e a confirmação a recusa
// (clock_preview_stale), sem mover o relógio; outro destino com o id dela também; um id que não é
// a prévia de agora é invalid_payload.
func TestE2E_ClockPreviewStale(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, _ := cf.connectCollectors(t)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30, "confirmPreview": uuid.New()})
	awaitClockError(t, mc, "invalid_payload")

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 40, "confirmPreview": pv.PreviewID})
	awaitClockError(t, mc, "clock_preview_stale")

	cf.inRoomLock(t, func() {
		es := cf.session.StatusEffectsOf(cf.attackerID)
		es[0].Params.Intensity = 20
		cf.session.ReplaceStatusEffects(cf.attackerID, es)
	})
	n := len(mc.snapshotMessages())
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30, "confirmPreview": pv.PreviewID})
	chatBarrierMaster(t, cf, mc)
	stale := 0
	for _, m := range mc.snapshotMessages()[n:] {
		if m.Type == game.MsgTypeError {
			var p game.ErrorPayload
			_ = json.Unmarshal(m.Payload, &p)
			if p.Code == "clock_preview_stale" {
				stale++
			}
		}
	}
	if stale != 1 || !cf.storyNow(t).Equal(clockStart) {
		t.Fatalf("stale errors = %d, clock at %v: want the confirm refused and the clock still", stale, cf.storyNow(t))
	}
}

// O ajuste de Vida do mestre (adjust_status_bar) entre a prévia e a confirmação a deixa velha: a
// prévia contou com a Vida de antes.
func TestE2E_ClockPreviewStaleAfterHPAdjust(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, _ := cf.connectCollectors(t)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	hp, _ := cf.hpOf(t, cf.attackerID)
	sendWS(t, cf.masterConn, string(game.MsgTypeAdjustStatusBar), map[string]any{
		"characterId": cf.attackerID, "resource": "hp", "operation": "subtract", "value": 1, "expectedCurrent": hp,
	})
	awaitVitals(t, mc, 1)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30, "confirmPreview": pv.PreviewID})
	awaitClockError(t, mc, "clock_preview_stale")
	if !cf.storyNow(t).Equal(clockStart) {
		t.Fatalf("clock moved to %v on a stale confirm", cf.storyNow(t))
	}
}

// Review Focus 1: avançar, recuar sem devolver e avançar de novo até o mesmo ponto não cobra; passar
// do ponto cobra só o excedente.
func TestE2E_ClockRewindWithoutRefundThenAdvance(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10) // 1 de Vida por segundo
	mc, pc := cf.connectCollectors(t)
	hp0, _ := cf.hpOf(t, cf.attackerID)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, pc, 1)
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-5 {
		t.Fatalf("HP after 5 s = %d, want %d", hp, hp0-5)
	}

	// O recuo sobre o trecho cobrado pergunta e não move.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -5})
	q := lastOf[game.ClockRewindQuestionPayload](t, mc, game.MsgTypeClockRewindQuestion)
	if len(q.Characters) != 1 || q.Characters[0].HPRefund != 5 || q.Characters[0].HP != hp0 || q.Characters[0].Revives {
		t.Fatalf("rewind question = %+v", q)
	}
	chatBarrierMaster(t, cf, mc)
	if !cf.storyNow(t).Equal(clockStart.Add(5 * time.Second)) {
		t.Fatal("the clock moved on the question")
	}

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -5, "refundHp": false})
	awaitClockChanged(t, pc, 2)
	// Avançar até o mesmo ponto: sem prévia, sem Vida.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5})
	awaitClockChanged(t, pc, 3)
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-5 || mc.count(game.MsgTypeClockJumpPreview) != 1 {
		t.Fatalf("HP = %d (want %d) / previews %d: the same time was charged twice", hp, hp0-5, mc.count(game.MsgTypeClockJumpPreview))
	}
	// Passar do ponto cobra só o excedente.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 3})
	awaitCount(mc, game.MsgTypeClockJumpPreview, 2, 2*time.Second)
	pv = lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if mc.count(game.MsgTypeClockJumpPreview) != 2 || pv.Characters[0].HPLost != 3 || pv.From != "2000-01-01T00:00:05" {
		t.Fatalf("preview beyond the mark = %+v", pv)
	}
}

// L2: devolver traz a Vida de volta (character_hp_changed positivo), grava a devolução com o
// relógio, e avançar de novo cobra de novo.
func TestE2E_ClockRewindWithRefund(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp0, _ := cf.hpOf(t, cf.attackerID)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, pc, 1)
	awaitClockWrites(t, cf, 1)
	chargeID := cf.repo.chargeWrites()[0].Automatic.Charges[0].ID

	// refundHp já presente é a resposta: sem pergunta.
	sendWS(t, cf.masterConn, "set_clock", map[string]any{"storyAt": "2000-01-01T00:00:02", "refundHp": true})
	awaitClockChanged(t, pc, 2)
	if mc.count(game.MsgTypeClockRewindQuestion) != 0 {
		t.Fatal("a refundHp answer still asked")
	}
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-2 {
		t.Fatalf("HP after the refund = %d, want %d", hp, hp0-2)
	}
	ch := hpChangesFor(t, pc, cf.attackerID)
	if last := ch[len(ch)-1]; last.HPChange != 3 {
		t.Fatalf("refund hp change = %+v, want +3", last)
	}
	awaitClockWrites(t, cf, 2)
	w := cf.repo.chargeWrites()[1]
	if len(w.Automatic.Refunded) != 1 || w.Automatic.Refunded[0] != chargeID || len(w.Automatic.Charges) != 1 ||
		w.Automatic.Charges[0].To != clockStart.Add(2*time.Second) || len(w.StatusBars) != 1 {
		t.Fatalf("refund writes = %+v, want the original refunded, the kept part and the bars", w)
	}
	// Avançar de novo cobra de novo (dados novos).
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 3})
	awaitCount(mc, game.MsgTypeClockJumpPreview, 2, 2*time.Second)
	pv = lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if mc.count(game.MsgTypeClockJumpPreview) != 2 || pv.Characters[0].HPLost != 3 {
		t.Fatalf("advance after the refund = %+v, want a preview of 3", pv)
	}
}

// O recuo que devolve a vida grava a saída do Morto na hora. O que o turno aberto tinha mudado
// nesse Morto é mais velho: o fechamento só leva o evento, e não o traz de volta.
func TestE2E_ClockRewindRevivalOutlivesTheTurnEdit(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	cf.bleedOn(t, cf.attackerID, 100)
	mc, _ := cf.connectCollectors(t)
	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 600})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 600, "confirmPreview": pv.PreviewID})
	if !awaitStatusKind(mc, cf.attackerID, statuseffect.KindDead) {
		t.Fatalf("setup: not dead: %v", errorCodes(t, mc))
	}
	id := lastEffectID(t, mc, cf.attackerID, "dead")
	sendWS(t, cf.masterConn, "edit_status_effect", map[string]any{"statusEffectId": id, "visibility": map[string]any{"mode": "public"}})
	chatBarrierMaster(t, cf, mc)
	sendWS(t, cf.masterConn, "set_clock", map[string]any{"storyAt": "2000-01-01T00:00:00", "refundHp": true})
	awaitClockWrites(t, cf, 2)
	closeTurnAndWait(t, cf.masterConn, mc)
	edits := 0
	for _, w := range lastCloseStatusOps(t, cf.combatFixture) {
		if w.Effect.ID != id || w.Delete {
			continue
		}
		edits++
		if !w.EventOnly {
			t.Error("the close would bring the revived character's Dead back")
		}
	}
	if edits == 0 {
		t.Error("setup: the edit made in the turn was not written")
	}
}

// Um recuo sem cobrança no trecho não pergunta, e refundHp é ignorado.
func TestE2E_ClockRewindWithoutChargesJustMoves(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	mc, pc := cf.connectCollectors(t)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 60})
	awaitClockChanged(t, pc, 1)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -30, "refundHp": true})
	got := awaitClockChanged(t, pc, 2)
	if strOf(got.Clock.StoryAt) != "2000-01-01T00:00:30" || mc.count(game.MsgTypeClockRewindQuestion) != 0 {
		t.Fatalf("clock = %+v", got.Clock)
	}
}

// Mais de 48 h: a recusa do salto longo vem antes da prévia, e a confirmação leva o mesmo
// confirmLongSkip.
func TestE2E_ClockLongJumpPreview(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 49 * 3600})
	awaitClockError(t, mc, "clock_long_skip_unconfirmed")
	if mc.count(game.MsgTypeClockJumpPreview) != 0 {
		t.Fatal("a preview before the long skip confirmation")
	}
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 49 * 3600, "confirmLongSkip": true})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if len(pv.Characters) != 1 || !pv.Characters[0].Dies {
		t.Fatalf("49 h of bleeding 10 = %+v, want a death", pv)
	}
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{
		"deltaSeconds": 49 * 3600, "confirmLongSkip": true, "confirmPreview": pv.PreviewID,
	})
	awaitClockChanged(t, pc, 1)
	var dead bool
	cf.inRoomLock(t, func() { dead = cf.session.IsDead(cf.attackerID) })
	if !dead {
		t.Fatal("the confirmed jump did not kill")
	}
}

// change_scene com storyAt: uma cobrança clock do trecho todo, na prévia e na transação do
// fechamento do par antigo.
func TestE2E_ChangeSceneIsOneClockCharge(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp0, _ := cf.hpOf(t, cf.attackerID)
	scene := map[string]any{"category": "roleplay", "briefInitialDescription": "Taverna", "storyAt": "2000-01-01T00:00:20"}

	sendWS(t, cf.masterConn, "change_scene", scene)
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if pv.Characters[0].HPLost != 20 || pv.To != "2000-01-01T00:00:20" {
		t.Fatalf("scene preview = %+v", pv)
	}
	chatBarrierMaster(t, cf, mc)
	if mc.count(game.MsgTypeSceneChanged) != 0 {
		t.Fatal("the scene changed on a preview")
	}
	scene["confirmPreview"] = pv.PreviewID
	sendWS(t, cf.masterConn, "change_scene", scene)
	if !pc.await(game.MsgTypeSceneChanged, 2*time.Second) {
		t.Fatal("no scene_changed after the confirm")
	}
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-20 {
		t.Fatalf("HP = %d, want %d", hp, hp0-20)
	}
	calls := cf.roundRepo.sceneCloseCalls()
	if len(calls) == 0 {
		t.Fatal("CloseSceneAndRound never called")
	}
	w := calls[len(calls)-1].writes
	if len(w.Automatic.Charges) != 1 || w.Automatic.Charges[0].Cause != statustick.CauseClock ||
		w.Automatic.Charges[0].RoundID != calls[len(calls)-1].end.Round.GetID() {
		t.Fatalf("scene close writes = %+v, want one clock charge on the closed round", w.Automatic)
	}
}

// Tempo real (E8, L11): o relógio rodando cobra segundo a segundo e pausa 1 s antes da morte — o
// mestre recebe dying e o dying_warning, o jogador awaitingMaster; announce_dying chega a quem vê;
// o ▶ seguinte deixa a morte entrar.
func TestE2E_RealTimePausesBeforeDeath(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp0, minHP := cf.hpOf(t, cf.attackerID)
	k := hp0 - minHP + 1 // o segundo da morte
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}

	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	// Dois segundos: duas perdas, gravadas na hora (algo aconteceu).
	cf.now.advance(2 * time.Second)
	room.ChargeRealTimeForTest()
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-2 {
		t.Fatalf("HP after 2 real seconds = %d, want %d", hp, hp0-2)
	}
	awaitClockWrites(t, cf, 1)
	if c := cf.repo.chargeWrites()[0].Automatic.Charges; len(c) != 1 || c[0].Cause != statustick.CauseRealTime {
		t.Fatalf("real time charge = %+v", c)
	}

	cf.now.advance(time.Duration(k) * time.Second) // passa do segundo da morte
	room.ChargeRealTimeForTest()
	master := awaitClockChanged(t, mc, 2)
	player := awaitClockChanged(t, pc, 2)
	before := clockStart.Add(time.Duration(k-1) * time.Second)
	if master.Change.Reason != "dying" || player.Change.Reason != "awaitingMaster" ||
		master.Clock.Running || strOf(master.Clock.StoryAt) != before.Format("2006-01-02T15:04:05") {
		t.Fatalf("pause: master %+v / player %+v", master, player)
	}
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != minHP {
		t.Fatalf("HP at the pause = %d, want the minimum %d", hp, minHP)
	}
	w := lastOf[game.DyingWarningPayload](t, mc, game.MsgTypeDyingWarning)
	if len(w.CharacterIDs) != 1 || w.CharacterIDs[0] != cf.attackerID || w.At != before.Add(time.Second).Format("2006-01-02T15:04:05") {
		t.Fatalf("dying_warning = %+v", w)
	}
	if pc.count(game.MsgTypeDyingWarning) != 0 {
		t.Fatal("the player got the dying_warning")
	}

	sendWS(t, cf.masterConn, "announce_dying", map[string]any{"characterIds": []uuid.UUID{cf.attackerID}})
	d := lastOf[game.CharacterDyingPayload](t, pc, game.MsgTypeCharacterDying)
	if d.CharacterID != cf.attackerID {
		t.Fatalf("character_dying = %+v", d)
	}
	sendWS(t, cf.masterConn, "announce_dying", map[string]any{"characterIds": []uuid.UUID{}})
	awaitClockError(t, mc, "invalid_payload")
	if mc.count(game.MsgTypeCharacterDying) != 0 {
		t.Fatal("the master got character_dying")
	}

	// ▶ de novo: o segundo da morte é cobrado e a morte entra.
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 3)
	cf.now.advance(time.Second)
	room.ChargeRealTimeForTest()
	var dead bool
	cf.inRoomLock(t, func() { dead = cf.session.IsDead(cf.attackerID) })
	if !dead {
		t.Fatal("the play after the warning did not let the death in")
	}
	if !awaitStatusKind(pc, cf.attackerID, statuseffect.KindDead) {
		t.Fatal("the owner never saw the Dead")
	}
}

// awaitStatusKind espera um status_effects_updated do personagem com o efeito do tipo.
func awaitStatusKind(c *collector, charID uuid.UUID, kind statuseffect.Kind) bool {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range c.snapshotMessages() {
			if m.Type != game.MsgTypeStatusEffectsUpdated {
				continue
			}
			var p struct {
				CharacterID uuid.UUID `json:"characterId"`
				Effects     []struct {
					Kind string `json:"kind"`
				} `json:"statusEffects"`
			}
			if json.Unmarshal(m.Payload, &p) != nil || p.CharacterID != charID {
				continue
			}
			for _, e := range p.Effects {
				if e.Kind == string(kind) {
					return true
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// Com o tempo real ligado, a prévia pausa o relógio (awaitingMaster, a mesa inteira), e a
// confirmação aplica o salto a partir de onde ele parou.
func TestE2E_ClockPreviewPausesRealTime(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)

	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 10})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	got := awaitClockChanged(t, pc, 2)
	if got.Change.Kind != "pause" || got.Change.Reason != "awaitingMaster" || got.Clock.Running {
		t.Fatalf("clock_changed = %+v, want the awaitingMaster pause", got)
	}
	cf.now.advance(5 * time.Second) // parado: o tempo real não conta
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 10, "confirmPreview": pv.PreviewID})
	got = awaitClockChanged(t, pc, 3)
	if got.Change.Kind != "adjust" || strOf(got.Clock.StoryAt) != "2000-01-01T00:00:10" {
		t.Fatalf("clock_changed = %+v", got)
	}
}

// I-1: um tick do tempo real entre o começo do end_match e a gravação dele não cobra nada (o fim
// não cobra o salto final) e não manda nada depois do match_ended.
func TestE2E_RealTimeTickInsideEndMatchChargesNothing(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	_, pc := cf.connectCollectors(t)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	hp0, _ := cf.hpOf(t, cf.attackerID)
	cf.now.advance(5 * time.Second)

	ticked := make(chan struct{})
	cf.ends.onPersist = func() {
		// O tick roda enquanto o fim grava (r.mu solta): sem a guarda, ele cobraria e depois
		// travaria no clockPersistMu que o end_match segura.
		go func() { room.ChargeRealTimeForTest(); close(ticked) }()
		select {
		case <-ticked:
		case <-time.After(time.Second):
			t.Error("the tick inside end_match did not return at once")
		}
	}
	sendWS(t, cf.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
	awaitMatchEnded(t, pc)
	<-ticked
	var hp int
	room.WithSessionLockForTest(func() {
		sh, _ := cf.session.GetCharSheet(cf.attackerID)
		hp = sh.GetAllStatusBar()[enum.Health].GetCurrent()
	})
	if hp != hp0 {
		t.Fatalf("HP = %d, want %d: the tick charged inside end_match", hp, hp0)
	}
	if n := pc.count(game.MsgTypeCharacterHpChanged); n != 0 {
		t.Fatalf("character_hp_changed after the end: %d", n)
	}
	if len(cf.repo.chargeWrites()) != 0 {
		t.Fatal("a charge was written inside end_match")
	}
}

// stunnedOn põe um Atordoado (pontos) no personagem, sob a trava da sala.
func (cf *clockFixture) stunnedOn(t *testing.T, charID uuid.UUID, points int) {
	t.Helper()
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	cf.inRoomLock(t, func() {
		cf.session.ReplaceStatusEffects(charID, append(cf.session.StatusEffectsOf(charID), statuseffect.Effect{
			ID: uuid.New(), CharacterID: charID, Kind: statuseffect.KindStunned,
			Params: statuseffect.Params{Points: points}, AppliedAt: at, UpdatedAt: at,
		}))
	})
}

// I-2: com um turno aberto, a gravação de um comando de relógio leva só a cobrança dele. O HP que
// a remoção do Morto devolveu dentro do turno fica para o fechamento; os eventos da cobrança não
// levam o turno aberto (só o round e a cobrança).
func TestE2E_ClockChargeInsideOpenTurnKeepsTheTurnWrites(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	mc, pc := cf.connectCollectors(t)
	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)

	var deadID uuid.UUID
	cf.inRoomLock(t, func() {
		sh, err := cf.session.GetCharSheet(cf.victimID)
		if err != nil {
			t.Fatalf("victim sheet: %v", err)
		}
		bar := sh.GetAllStatusBar()[enum.Health]
		if err := bar.SetCurrent(bar.GetMin() - 5); err != nil {
			t.Fatalf("SetCurrent: %v", err)
		}
		next, added, _, err := statuseffect.Apply(cf.session.StatusEffectsOf(cf.victimID), cf.victimID,
			statuseffect.Draft{Kind: statuseffect.KindDead}, uuid.New, time.Now().UTC().Truncate(time.Microsecond))
		if err != nil {
			t.Fatalf("apply dead: %v", err)
		}
		cf.session.ReplaceStatusEffects(cf.victimID, next)
		deadID = added[0].ID
	})
	sendWS(t, cf.masterConn, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": deadID, "hp": 3})
	deadline := time.Now().Add(2 * time.Second)
	for len(hpChangesFor(t, mc, cf.victimID)) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if len(hpChangesFor(t, mc, cf.victimID)) == 0 {
		t.Fatalf("the in-turn revive never reached the master: %v", errorCodes(t, mc))
	}

	cf.stunnedOn(t, cf.attackerID, 1)
	n := pc.count(game.MsgTypeClockChanged)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	awaitClockChanged(t, pc, n+1)
	awaitClockWrites(t, cf, 1)
	w := cf.repo.chargeWrites()[0]
	if len(w.Automatic.Charges) != 1 || w.Automatic.Charges[0].Cause != statustick.CauseClock {
		t.Fatalf("clock save = %+v, want the clock charge", w.Automatic)
	}
	if _, ok := barsOf(w.StatusBars, cf.victimID); ok {
		t.Fatalf("the clock save wrote the in-turn revive's HP: %+v", w.StatusBars)
	}
	for _, se := range w.StatusEffects {
		if se.Event != nil && se.Event.TurnID != nil {
			t.Fatalf("charge event %+v carries the open turn", se.Event)
		}
	}

	sendWS(t, cf.masterConn, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatal("the turn never closed")
	}
	cf.awaitPersisted(t)
	cds := cf.roundRepo.closeData()
	// O HP devolvido dentro do turno vai com o fechamento (o golpe do turno pode tê-lo mexido).
	if _, ok := barsOf(cds[len(cds)-1].StatusBars, cf.victimID); !ok {
		t.Fatalf("turn close bars = %+v, want the victim's", cds[len(cds)-1].StatusBars)
	}
}

// O ajuste de Vida do mestre (adjust_status_bar, #133) dentro de um turno aberto espera o
// fechamento (turnSheets), como a volta do Morto: a gravação de um comando de relógio no meio do
// turno não leva a barra, e o fechamento leva.
func TestE2E_ClockChargeInsideOpenTurnLeavesTheAdjustedHPForTheClose(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	mc, pc := cf.connectCollectors(t)
	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)

	hp, _ := cf.hpOf(t, cf.victimID)
	sendWS(t, cf.masterConn, string(game.MsgTypeAdjustStatusBar), map[string]any{
		"characterId": cf.victimID, "resource": "hp", "operation": "subtract", "value": 1, "expectedCurrent": hp,
	})
	if got := awaitVitals(t, mc, 1); got.Vitals.HP == nil || got.Vitals.HP.Current != hp-1 {
		t.Fatalf("adjust vitals = %+v (errors %v)", got.Vitals, errorCodes(t, mc))
	}

	cf.stunnedOn(t, cf.attackerID, 1)
	n := pc.count(game.MsgTypeClockChanged)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	awaitClockChanged(t, pc, n+1)
	awaitClockWrites(t, cf, 1)
	if _, ok := barsOf(cf.repo.chargeWrites()[0].StatusBars, cf.victimID); ok {
		t.Fatalf("the clock save wrote the in-turn adjust: %+v", cf.repo.chargeWrites()[0].StatusBars)
	}

	sendWS(t, cf.masterConn, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatal("the turn never closed")
	}
	cf.awaitPersisted(t)
	cds := cf.roundRepo.closeData()
	if _, ok := barsOf(cds[len(cds)-1].StatusBars, cf.victimID); !ok {
		t.Fatalf("turn close bars = %+v, want the adjusted victim's", cds[len(cds)-1].StatusBars)
	}
}

// Um ajuste de Vida dentro de um turno aberto, numa ficha que uma cobrança do relógio está
// gravando agora (cópia já tirada), não se perde: o descarte da cobrança esquece só a marca que
// copiou, e a barra ajustada vai com a próxima gravação (aqui, o fechamento do turno). O ajuste
// chega por uma aba nova do mestre enquanto a da cobrança espera o banco (o relógio não roda com
// turno aberto: o tick não serve aqui).
func TestE2E_InTurnHPAdjustSurvivesAConcurrentClockSave(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withStatusEffectStore(&fakeStatusEffectStore{}))
	mc, _ := cf.connectCollectors(t)
	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
	cf.inRoomLock(t, func() { cf.bleedOn(t, cf.attackerID, 10) })

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 2})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	saving, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	cf.repo.setOnSave(func() {
		once.Do(func() {
			close(saving)
			<-release
		})
	})
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 2, "confirmPreview": pv.PreviewID})
	select {
	case <-saving:
	case <-time.After(2 * time.Second):
		t.Fatalf("the clock never saved its charge: %v", errorCodes(t, mc))
	}
	hp, _ := cf.hpOf(t, cf.attackerID)

	tab := connectWS(t, cf.server.URL, cf.masterUUID, cf.matchUUID)
	t.Cleanup(func() { tab.Close() }) //nolint:errcheck
	readMessage(t, tab)               // room_state
	tc := collectFrom(tab)
	if !tc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the new tab never got match_full_state")
	}
	sendWS(t, tab, string(game.MsgTypeAdjustStatusBar), map[string]any{
		"characterId": cf.attackerID, "resource": "hp", "operation": "subtract", "value": 1, "expectedCurrent": hp,
	})
	if got := awaitVitals(t, tc, 1); got.Vitals.HP == nil || got.Vitals.HP.Current != hp-1 {
		t.Fatalf("adjust vitals = %+v (errors %v)", got.Vitals, errorCodes(t, tc))
	}
	close(release)
	awaitClockWrites(t, cf, 1)
	if b, ok := barsOf(cf.repo.chargeWrites()[0].StatusBars, cf.attackerID); !ok || b.Health.GetCurrent() != hp {
		t.Fatalf("the charge's save = %+v, want the attacker's bars as copied before the adjust (%d)",
			cf.repo.chargeWrites()[0].StatusBars, hp)
	}

	sendWS(t, tab, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !tc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatalf("the turn never closed: %v", errorCodes(t, tc))
	}
	cf.awaitPersisted(t)
	cds := cf.roundRepo.closeData()
	b, ok := barsOf(cds[len(cds)-1].StatusBars, cf.attackerID)
	if !ok || b.Health.GetCurrent() != hp-1 {
		t.Fatalf("turn close bars = %+v, want the adjusted attacker at %d", cds[len(cds)-1].StatusBars, hp-1)
	}
}

// Task 9, C-1: os leitores de um teste automático são fixados no instante do teste. Com um relógio
// que anda a cada leitura (sessão e sala leem instantes diferentes, como em produção), o dono
// listado ainda lê o teste no histórico (granted_at <= resolvedAt).
func TestE2E_AutomaticTestViewersGrantedAtTheTest(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	_, pc := cf.connectCollectors(t)
	cf.stunnedOn(t, cf.attackerID, 1)
	cf.now.setStep(time.Millisecond)

	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	awaitClockChanged(t, pc, 1)
	awaitClockWrites(t, cf, 1)
	tests := cf.repo.chargeWrites()[0].Automatic.Tests
	if len(tests) == 0 {
		t.Fatal("no automatic test written")
	}
	for i := range tests {
		if tests[i].ResolvedAt == nil || !skilltest.SeesInHistory(&tests[i], cf.playerUUID) {
			t.Fatalf("test %d: resolvedAt %v, viewers %+v — the owner cannot read it", i, tests[i].ResolvedAt, tests[i].Viewers)
		}
	}
}

// M-1: uma cobrança pendente que não pode ir com o fechamento da cena (um fim de round anterior
// não gravado) não deixa o relógio ir sem ela: o CloseSceneAndRound vai sem o retrato (a marca
// nunca à frente do livro), e a cobrança e o relógio vão juntos na gravação seguinte.
func TestE2E_SceneCloseNeverWritesTheMarkAheadOfTheLedger(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	mc, pc := cf.connectCollectors(t)
	roundWithOneClosedTurn(t, cf.combatFixture, cf.masterConn, cf.playerConn, mc, pc)
	cf.inRoomLock(t, func() { cf.bleedOn(t, cf.attackerID, 10) })
	cf.roundRepo.setFailRoundClose(errors.New("connection reset"))
	sendWS(t, cf.masterConn, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	chatBarrierMaster(t, cf, mc)
	cf.roundRepo.setFailRoundClose(nil)

	sendWS(t, cf.masterConn, "change_scene", map[string]any{"category": "roleplay", "briefInitialDescription": "Taverna"})
	if !pc.await(game.MsgTypeSceneChanged, 2*time.Second) {
		t.Fatal("no scene_changed")
	}
	chatBarrierMaster(t, cf, mc)
	calls := cf.roundRepo.sceneCloseCalls()
	if len(calls) == 0 {
		t.Fatal("CloseSceneAndRound never called")
	}
	last := calls[len(calls)-1]
	if last.clock != nil || !last.writes.Automatic.Empty() {
		t.Fatalf("scene close = clock %v, writes %+v; want neither while the charge cannot go", last.clock, last.writes.Automatic)
	}
	// O fim pendente vai com o par novo, também sem o relógio (a cobrança não vai com ele).
	for _, c := range cf.roundRepo.roundCloseCalls() {
		if c.clock != nil && c.writes.Automatic.Empty() {
			t.Fatalf("a round close wrote the clock without the pending charge: %+v", c)
		}
	}
	// O próximo Save do relógio leva a cobrança pendente com a sua, numa transação.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	awaitClockWrites(t, cf, 1)
	if c := cf.repo.chargeWrites()[0].Automatic.Charges; len(c) != 2 ||
		c[0].Cause != statustick.CauseRound || c[1].Cause != statustick.CauseClock {
		t.Fatalf("clock save charges = %+v, want the pending round charge and the clock one", c)
	}
}

// M-4/G2: announce_dying não chega a quem não vê o personagem (só o awaitingMaster da pausa), e o
// mestre que reconecta recebe o dyingWarning no match_full_state.
func TestE2E_DyingWarningReachesOnlyWhoSees(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour, withBystander)
	cf.seedBoard(t)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	bc := cf.connectBystander(t)
	hp0, minHP := cf.hpOf(t, cf.attackerID)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, bc, 1)
	cf.now.advance(time.Duration(hp0-minHP+1) * time.Second)
	room.ChargeRealTimeForTest()
	awaitClockChanged(t, mc, 2)
	if b := awaitClockChanged(t, bc, 2); b.Change.Reason != "awaitingMaster" {
		t.Fatalf("bystander pause reason = %q, want awaitingMaster", b.Change.Reason)
	}
	lastOf[game.DyingWarningPayload](t, mc, game.MsgTypeDyingWarning)

	sendWS(t, cf.masterConn, "announce_dying", map[string]any{"characterIds": []uuid.UUID{cf.attackerID}})
	lastOf[game.CharacterDyingPayload](t, pc, game.MsgTypeCharacterDying)
	chatBarrier(t, cf.masterConn, mc, pc, bc)
	if n := bc.count(game.MsgTypeCharacterDying) + bc.count(game.MsgTypeDyingWarning); n != 0 {
		t.Fatalf("the bystander who does not see the dying got %d message(s) about it", n)
	}

	// O mestre reconecta (aba nova): o aviso volta no match_full_state.
	again := connectWS(t, cf.server.URL, cf.masterUUID, cf.matchUUID)
	t.Cleanup(func() { again.Close() }) //nolint:errcheck
	readMessage(t, again)               // room_state
	ac := collectFrom(again)
	full := lastOf[game.MatchFullStatePayload](t, ac, game.MsgTypeMatchFullState)
	if full.DyingWarning == nil || len(full.DyingWarning.CharacterIDs) != 1 || full.DyingWarning.CharacterIDs[0] != cf.attackerID {
		t.Fatalf("match_full_state.dyingWarning = %+v", full.DyingWarning)
	}
}

// M-4/G2: o checkpoint de 60 s leva uma cobrança que uma gravação anterior deixou pendente.
func TestE2E_ClockCheckpointCarriesAPendingCharge(t *testing.T) {
	cf := newClockFixture(t, false, 20*time.Millisecond)
	cf.bleedOn(t, cf.attackerID, 1)
	_, pc := cf.connectCollectors(t)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	cf.repo.setFail(true)
	cf.now.advance(2 * time.Second)
	room.ChargeRealTimeForTest()
	if len(cf.repo.chargeWrites()) != 0 {
		t.Fatal("the failing save wrote the charge")
	}
	cf.repo.setFail(false)
	awaitClockWrites(t, cf, 1) // só o checkpoint grava daqui em diante
	if c := cf.repo.chargeWrites()[0].Automatic.Charges; len(c) != 1 || c[0].Cause != statustick.CauseRealTime {
		t.Fatalf("checkpoint charge = %+v", c)
	}
}

// N-2: um tick que cobrou logo antes de o end_match tomar a vez não grava o relógio da partida
// encerrada nem manda nada depois do match_ended (Vida, relógio, aviso de morte): a cobrança dele
// foi com o fim.
func TestE2E_TickChargedBeforeEndMatchSaysNothingAfterTheEnd(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp0, minHP := cf.hpOf(t, cf.attackerID)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	// Passa do segundo da morte: o tick cobra até o anterior e pausa (dying).
	cf.now.advance(time.Duration(hp0-minHP+1) * time.Second)
	var savesAtEnd int
	room.SetAfterTickChargeForTest(func() {
		sendWS(t, cf.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
		awaitMatchEnded(t, pc)
		awaitMatchEnded(t, mc)
		savesAtEnd = cf.repo.saveCount()
	})
	room.ChargeRealTimeForTest()

	if n := cf.repo.saveCount(); n != savesAtEnd {
		t.Fatalf("clock saves after the end = %d, want none", n-savesAtEnd)
	}
	ws := cf.ends.writes()
	if len(ws) != 1 || len(ws[0].Automatic.Charges) != 1 {
		t.Fatalf("end writes = %d, want one carrying the tick's charge", len(ws))
	}
	for name, c := range map[string]*collector{"master": mc, "player": pc} {
		ended := false
		for _, m := range c.snapshotMessages() {
			if m.Type == game.MsgTypeMatchEnded {
				ended = true
				continue
			}
			if ended && (m.Type == game.MsgTypeCharacterHpChanged || m.Type == game.MsgTypeClockChanged ||
				m.Type == game.MsgTypeDyingWarning || m.Type == game.MsgTypeStatusEffectsUpdated) {
				t.Fatalf("%s got %s after match_ended", name, m.Type)
			}
		}
	}
}

// Um end_match que começa depois de o tick gravar e FALHA não cala o tick: ele decide depois do
// desfecho do fim (clockPersistMu), e a Vida e a pausa dying chegam à mesa.
func TestE2E_TickAnnouncesAfterAFailedEndMatch(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	hp0, minHP := cf.hpOf(t, cf.attackerID)
	room, ok := cf.hub.GetRoom(cf.matchUUID)
	if !ok {
		t.Fatal("no room")
	}
	sendWS(t, cf.masterConn, "play_clock", map[string]any{})
	awaitClockChanged(t, pc, 1)
	// Passa do segundo da morte: o tick cobra até o anterior e pausa (dying).
	cf.now.advance(time.Duration(hp0-minHP+1) * time.Second)

	cf.ends.setFail(true)
	persisting, release := make(chan struct{}), make(chan struct{})
	cf.ends.onPersist = func() {
		close(persisting)
		<-release
	}
	room.SetAfterTickPersistForTest(func() {
		// O fim começa agora (encerrando) e fica gravando; falha depois que o tick já decidiria.
		sendWS(t, cf.masterConn, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
		select {
		case <-persisting:
		case <-time.After(2 * time.Second):
			t.Fatal("end_match never started writing")
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			close(release)
		}()
	})
	room.ChargeRealTimeForTest()

	awaitClockError(t, mc, "game_error")
	// O erro chega pelo socket do mestre. O leitor do jogador pode ainda
	// não ter recebido a atualização de Vida quando o mestre já recebeu o erro.
	if !pc.await(game.MsgTypeCharacterHpChanged, 2*time.Second) {
		t.Fatal("missing HP update after the failed end")
	}
	if len(hpChangesFor(t, pc, cf.attackerID)) == 0 {
		t.Fatal("the tick's HP never reached the owner after the failed end")
	}
	if c := awaitClockChanged(t, pc, 2); c.Change.Reason != "awaitingMaster" {
		t.Fatalf("player's pause = %+v, want the dying pause as awaitingMaster", c.Change)
	}
	if c := awaitClockChanged(t, mc, 2); c.Change.Reason != "dying" {
		t.Fatalf("master's pause = %+v, want dying", c.Change)
	}
	if mc.count(game.MsgTypeMatchEnded) != 0 {
		t.Fatal("the failed end sent match_ended")
	}
}

// N-1: com um turno aberto, a gravação do relógio deixa de fora só o que é do turno. A sobra de uma
// gravação que falhou (a cobrança do round: livro, efeitos e a ficha cobrada) vai inteira, com as
// barras da ficha — nunca o livro sem a Vida.
func TestE2E_ClockSaveInsideTurnCarriesAFailedWriteWhole(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	mc, pc := cf.connectCollectors(t)
	roundWithOneClosedTurn(t, cf.combatFixture, cf.masterConn, cf.playerConn, mc, pc)
	cf.inRoomLock(t, func() { cf.bleedOn(t, cf.victimID, 10) })
	cf.roundRepo.setFailRoundClose(errors.New("connection reset"))
	sendWS(t, cf.masterConn, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("the round never closed")
	}
	chatBarrierMaster(t, cf, mc)
	cf.roundRepo.setFailRoundClose(nil)
	// A sobra fica pendente; o Sangrando sai (direto na sessão), então o salto não cobra ninguém.
	cf.inRoomLock(t, func() { cf.session.ReplaceStatusEffects(cf.victimID, nil) })

	cf.openAttackTurn(t, cf.masterConn, cf.playerConn, mc)
	n := pc.count(game.MsgTypeClockChanged)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	awaitClockChanged(t, pc, n+1)
	awaitClockWrites(t, cf, 1)
	w := cf.repo.chargeWrites()[0]
	var round bool
	for _, c := range w.Automatic.Charges {
		if c.Cause == statustick.CauseRound {
			round = true
		}
	}
	if !round {
		t.Fatalf("clock save charges = %+v, want the pending round charge", w.Automatic.Charges)
	}
	if _, ok := barsOf(w.StatusBars, cf.victimID); !ok {
		t.Fatalf("the clock save carried the round charge without the victim's bars: %+v", w.StatusBars)
	}
}

func TestE2E_EmptyMinuteRewindChargesNextRound(t *testing.T) {
	cf := newClockFixture(t, false, time.Hour)
	mc, pc := cf.connectCollectors(t)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 60})
	awaitClockChanged(t, pc, 1)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": -60})
	awaitClockChanged(t, pc, 2)
	if mc.count(game.MsgTypeClockRewindQuestion) != 0 {
		t.Fatal("unexpected refund question for an empty minute")
	}
	cf.repo.mu.Lock()
	snap := cf.repo.saves[len(cf.repo.saves)-1]
	cf.repo.mu.Unlock()
	cf.inRoomLock(t, func() {
		cf.session.SetClock(clock.Reconstruct(snap))
		cf.session.LoadCharges(nil)
	})
	roundWithOneClosedTurn(t, cf.combatFixture, cf.masterConn, cf.playerConn, mc, pc)
	cf.inRoomLock(t, func() { cf.bleedOn(t, cf.attackerID, 10) })
	hp, _ := cf.hpOf(t, cf.attackerID)
	sendWS(t, cf.masterConn, string(game.MsgTypeOpenNextAction), struct{}{})
	if !mc.await(game.MsgTypeRoundClosed, 2*time.Second) {
		t.Fatal("round did not close")
	}
	if got, _ := cf.hpOf(t, cf.attackerID); got != hp-1 {
		t.Errorf("HP after first round = %d, want %d", got, hp-1)
	}
}
