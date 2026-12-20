package game_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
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
