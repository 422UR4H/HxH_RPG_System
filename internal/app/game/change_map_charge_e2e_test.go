package game_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// A troca de mapa cobra os status como a troca de cena (fase 3 dos testes, PR 2): o salto do
// change_map passa pela mesma prévia e pela mesma cobrança, gravada na transação da troca.

// recordingMapStore é o liveMapStore que guarda cada MapChangeData gravado.
type recordingMapStore struct {
	*liveMapStore
	mu     sync.Mutex
	writes []appmatch.MapChangeData
}

func (s *recordingMapStore) PersistMapChange(ctx context.Context, d appmatch.MapChangeData) error {
	if err := s.liveMapStore.PersistMapChange(ctx, d); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, d)
	return nil
}

func (s *recordingMapStore) written() []appmatch.MapChangeData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]appmatch.MapChangeData(nil), s.writes...)
}

// newMapClockFixture é a mesa do relógio com a troca de mapa ligada e um tabuleiro de partida.
func newMapClockFixture(t *testing.T) (*clockFixture, *recordingMapStore) {
	t.Helper()
	store := &recordingMapStore{liveMapStore: &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}}
	cf := newClockFixture(t, false, time.Hour, withRoomDeps(func(d *game.RoomDeps) {
		d.MapDestination = store
		d.MapWriter = store
	}))
	store.boards = cf.boards
	cf.seedBoard(t)
	return cf, store
}

// Avançar com perda de Vida: a prévia primeiro (nem mapa nem relógio mudam, nada é gravado); o
// mesmo change_map com confirmPreview troca o mapa e aplica a Vida da prévia, e a cobrança (uma
// cobrança clock do trecho todo) e a marca vão na transação da troca, não num Save do relógio.
func TestE2E_ChangeMapJumpPreviewThenConfirm(t *testing.T) {
	cf, store := newMapClockFixture(t)
	cf.bleedOn(t, cf.attackerID, 10) // 1 de Vida por segundo
	mc, pc := cf.connectCollectors(t)
	hp0, _ := cf.hpOf(t, cf.attackerID)
	awaitCount(mc, game.MsgTypeMapFullState, 1, 2*time.Second)
	maps := mc.count(game.MsgTypeMapFullState)
	cmd := map[string]any{"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T00:00:20"}

	sendWS(t, cf.masterConn, "change_map", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	if pv.From != "2000-01-01T00:00:00" || pv.To != "2000-01-01T00:00:20" || len(pv.Characters) != 1 ||
		pv.Characters[0].CharacterID != cf.attackerID || pv.Characters[0].HPLost != 20 {
		t.Fatalf("preview = %+v", pv)
	}
	chatBarrierMaster(t, cf, mc)
	if mc.count(game.MsgTypeMapFullState) != maps || len(store.written()) != 0 || !cf.storyNow(t).Equal(clockStart) {
		t.Fatal("the map, the clock or the database changed on a preview")
	}
	if pc.count(game.MsgTypeClockJumpPreview) != 0 {
		t.Fatal("the player got the preview")
	}

	cmd["confirmPreview"] = pv.PreviewID
	sendWS(t, cf.masterConn, "change_map", cmd)
	if !awaitCount(pc, game.MsgTypeMapFullState, 2, 2*time.Second) {
		t.Fatal("no map_full_state after the confirm")
	}
	if hp, _ := cf.hpOf(t, cf.attackerID); hp != hp0-20 || hp != pv.Characters[0].HP {
		t.Fatalf("HP = %d, want %d (the preview's)", hp, hp0-20)
	}
	if !pc.await(game.MsgTypeCharacterHpChanged, 2*time.Second) {
		t.Fatal("the owner never received character_hp_changed after the confirm")
	}
	if ch := hpChangesFor(t, pc, cf.attackerID); len(ch) != 1 || ch[0].HPChange != -20 {
		t.Fatalf("owner hp changes = %+v", ch)
	}
	got := awaitClockChanged(t, pc, 1)
	if got.Change.Kind != "set" || strOf(got.Clock.StoryAt) != "2000-01-01T00:00:20" {
		t.Fatalf("clock_changed = %+v", got)
	}
	ws := store.written()
	if len(ws) != 1 {
		t.Fatalf("map change writes = %d, want 1", len(ws))
	}
	w := ws[0]
	if len(w.Charge.Automatic.Charges) != 1 || w.Charge.Automatic.Charges[0].Cause != statustick.CauseClock ||
		!w.Charge.Automatic.Charges[0].To.Equal(clockStart.Add(20*time.Second)) {
		t.Fatalf("map change charge = %+v, want one clock charge to 00:00:20", w.Charge.Automatic)
	}
	if bars, ok := barsOf(w.Charge.StatusBars, cf.attackerID); !ok || bars.Health.GetCurrent() != hp0-20 {
		t.Fatalf("map change bars = %+v, want the bleeder's at %d", w.Charge.StatusBars, hp0-20)
	}
	if m := w.Plan.Clock.ChargedThrough; m == nil || !m.Equal(clockStart.Add(20*time.Second)) {
		t.Fatalf("map change clock mark = %v, want 00:00:20", m)
	}
	if n := len(cf.repo.chargeWrites()); n != 0 {
		t.Fatalf("clock saves with a charge = %d: the charge left the map change's transaction", n)
	}
	// A prévia usada some.
	sendWS(t, cf.masterConn, "change_map", map[string]any{
		"mapUuid": uuid.NewString(), "expectedRevision": 1, "storyAt": "2000-01-01T00:00:30", "confirmPreview": pv.PreviewID,
	})
	awaitClockError(t, mc, "invalid_payload")
}

// Avançar só com recuperações (nenhuma perda de Vida): aplica direto, sem prévia, com a cobrança
// na transação da troca.
func TestE2E_ChangeMapRecoveryOnlyAppliesAtOnce(t *testing.T) {
	cf, store := newMapClockFixture(t)
	mc, pc := cf.connectCollectors(t)
	cf.stunnedOn(t, cf.attackerID, 1)

	sendWS(t, cf.masterConn, "change_map", map[string]any{"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T00:00:30"})
	if !awaitCount(pc, game.MsgTypeMapFullState, 2, 2*time.Second) {
		t.Fatalf("no map change: %v", errorCodes(t, mc))
	}
	if mc.count(game.MsgTypeClockJumpPreview) != 0 {
		t.Fatal("a recovery-only jump asked for a preview")
	}
	ws := store.written()
	if len(ws) != 1 || len(ws[0].Charge.Automatic.Charges) != 1 || ws[0].Charge.Automatic.Charges[0].Cause != statustick.CauseClock ||
		len(ws[0].Charge.Automatic.Tests) == 0 {
		t.Fatalf("map change writes = %+v, want one clock charge with its recovery tests", ws)
	}
	if m := ws[0].Plan.Clock.ChargedThrough; m == nil || !m.Equal(clockStart.Add(30*time.Second)) {
		t.Fatalf("map change clock mark = %v, want 00:00:30", m)
	}
}

// Recuar não existe na troca de mapa: o mínimo é o agora (como no change_scene), então um storyAt
// atrás do relógio é clock_below_limit, sem a pergunta do recuo e sem devolver nada — mesmo com
// refundHp: true e cobranças no trecho.
func TestE2E_ChangeMapNeverRewinds(t *testing.T) {
	cf, store := newMapClockFixture(t)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, pc := cf.connectCollectors(t)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 5, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, pc, 1)
	hp, _ := cf.hpOf(t, cf.attackerID)

	sendWS(t, cf.masterConn, "change_map", map[string]any{
		"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T00:00:02", "refundHp": true,
	})
	awaitClockError(t, mc, "clock_below_limit")
	chatBarrierMaster(t, cf, mc)
	if mc.count(game.MsgTypeClockRewindQuestion) != 0 || len(store.written()) != 0 {
		t.Fatal("a backward map change asked, or wrote")
	}
	if now, _ := cf.hpOf(t, cf.attackerID); now != hp || !cf.storyNow(t).Equal(clockStart.Add(5*time.Second)) {
		t.Fatalf("HP %d (want %d), clock %v: a refused map change refunded or moved", now, hp, cf.storyNow(t))
	}
}

// Prévia velha: uma mudança de status entre a prévia e a confirmação a recusa
// (clock_preview_stale), sem trocar o mapa; a mesma prévia com outro destino também; e uma prévia
// do adjust_clock feita antes de uma troca de mapa fica velha.
func TestE2E_ChangeMapPreviewStale(t *testing.T) {
	cf, store := newMapClockFixture(t)
	cf.bleedOn(t, cf.attackerID, 10)
	mc, _ := cf.connectCollectors(t)
	dest := uuid.NewString()
	cmd := map[string]any{"mapUuid": dest, "expectedRevision": 0, "storyAt": "2000-01-01T00:00:20"}

	sendWS(t, cf.masterConn, "change_map", cmd)
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	other := map[string]any{"mapUuid": uuid.NewString(), "expectedRevision": 0, "storyAt": "2000-01-01T00:00:20", "confirmPreview": pv.PreviewID}
	sendWS(t, cf.masterConn, "change_map", other)
	awaitClockError(t, mc, "clock_preview_stale")

	cf.inRoomLock(t, func() {
		es := cf.session.StatusEffectsOf(cf.attackerID)
		es[0].Params.Intensity = 20
		cf.session.ReplaceStatusEffects(cf.attackerID, es)
	})
	cmd["confirmPreview"] = pv.PreviewID
	n := len(mc.snapshotMessages())
	sendWS(t, cf.masterConn, "change_map", cmd)
	chatBarrierMaster(t, cf, mc)
	if stale := errorCodesSince(t, mc, n, "clock_preview_stale"); stale != 1 || len(store.written()) != 0 || !cf.storyNow(t).Equal(clockStart) {
		t.Fatalf("stale errors = %d, writes %d, clock %v: want the confirm refused and nothing changed", stale, len(store.written()), cf.storyNow(t))
	}

	// Uma prévia do relógio, depois uma troca só de mapa (nada a cobrar): a prévia envelhece.
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30})
	awaitCount(mc, game.MsgTypeClockJumpPreview, 2, 2*time.Second)
	clockPv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, cf.masterConn, "change_map", map[string]any{"mapUuid": dest, "expectedRevision": 0})
	if !awaitCount(mc, game.MsgTypeMapFullState, 2, 2*time.Second) {
		t.Fatalf("the plain map change failed: %v", errorCodes(t, mc))
	}
	n = len(mc.snapshotMessages())
	sendWS(t, cf.masterConn, "adjust_clock", map[string]any{"deltaSeconds": 30, "confirmPreview": clockPv.PreviewID})
	chatBarrierMaster(t, cf, mc)
	if stale := errorCodesSince(t, mc, n, "clock_preview_stale"); stale != 1 || !cf.storyNow(t).Equal(clockStart) {
		t.Fatalf("stale errors = %d, clock %v: a preview made before the map change still applied", stale, cf.storyNow(t))
	}
}

// errorCodesSince conta os erros com o código dado a partir da mensagem n.
func errorCodesSince(t *testing.T, c *collector, n int, code string) int {
	t.Helper()
	count := 0
	for _, m := range c.snapshotMessages()[n:] {
		if m.Type != game.MsgTypeError {
			continue
		}
		var p game.ErrorPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal error: %v", err)
		}
		if p.Code == code {
			count++
		}
	}
	return count
}
