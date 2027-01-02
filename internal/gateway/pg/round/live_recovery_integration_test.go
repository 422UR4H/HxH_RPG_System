//go:build integration

package round_test

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
)

// O PostgreSQL recusa a gravação dentro da transação real. Desfaça a
// restrição antes da recuperação, inclusive se a prova parar com erro.
func (f *openingTable) rejectWrite(t *testing.T, add, drop string) func() {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), add); err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(func() {
		if _, err := f.pool.Exec(context.Background(), drop); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(release)
	return release
}

func (f *openingTable) prepareBars(t *testing.T) {
	t.Helper()
	if _, err := f.pool.Exec(t.Context(), `UPDATE character_sheets SET health_curr_pts=CASE WHEN uuid=$1 THEN 30 ELSE 20 END`, f.pc); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Microsecond)
	if err := pgstatuseffect.NewRepository(f.pool).Write(t.Context(), []statuseffect.Write{{Effect: statuseffect.Effect{
		ID: uuid.New(), CharacterID: f.npc, Kind: statuseffect.KindBleeding, Params: statuseffect.Params{Intensity: 10}, AppliedAt: at, UpdatedAt: at,
	}}}, nil); err != nil {
		t.Fatal(err)
	}
}

func (f *openingTable) requestRoll(t *testing.T, master *websocket.Conn) uuid.UUID {
	t.Helper()
	return f.requestRollFor(t, master, f.pc)
}

func (f *openingTable) requestRollFor(t *testing.T, master *websocket.Conn, target uuid.UUID) uuid.UUID {
	t.Helper()
	cd, damage := 999, 2
	command(t, master, "request_skill_test", game.RequestSkillTestPayload{
		Subject: game.SkillTestSubjectPayload{Skill: "Acrobatics"}, Difficulty: &game.SkillTestDifficultyPayload{Value: &cd},
		Characters: []game.RequestSkillTestCharacterPayload{{CharacterID: target}},
		Failure:    &game.SkillTestFailurePayload{Statuses: []game.SkillTestFailureStatusPayload{{Kind: "prone"}}, Damage: &game.SkillTestDamagePayload{Value: &damage}},
	})
	var update struct {
		Batch game.MasterSkillTestBatchPayload
	}
	readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
	if len(update.Batch.Tests) != 1 {
		t.Fatalf("pedido = %+v", update.Batch)
	}
	return update.Batch.Tests[0].ID
}

func (f *openingTable) roll(t *testing.T, master, player *websocket.Conn, id uuid.UUID) uuid.UUID {
	t.Helper()
	command(t, player, "roll_skill_test", game.RollSkillTestPayload{TestID: id})
	var update struct {
		Batch game.MasterSkillTestBatchPayload
	}
	readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
	if len(update.Batch.Tests) != 1 || update.Batch.Tests[0].ID != id || update.Batch.Tests[0].State != "rolled" {
		t.Fatalf("rolagem = %+v", update.Batch)
	}
	var effects game.StatusEffectsUpdatedPayload
	readWS(t, master, game.MsgTypeStatusEffectsUpdated, &effects)
	if effects.CharacterID != f.pc || len(effects.StatusEffects) != 1 || effects.StatusEffects[0].Kind != "prone" {
		t.Fatalf("efeitos da falha = %+v", effects)
	}
	return effects.StatusEffects[0].ID
}

func (f *openingTable) checkRoll(t *testing.T, id uuid.UUID, rolled bool) []skilltest.Viewer {
	t.Helper()
	hp, count, version, state := 30, 0, 1, skilltest.StateAwaiting
	if rolled {
		hp, count, version, state = 28, 1, 3, skilltest.StateRolled
	}
	var gotHP, effects, applied int
	err := f.pool.QueryRow(t.Context(), `SELECT health_curr_pts,
      (SELECT count(*) FROM character_status_effects WHERE character_sheet_uuid=$1 AND kind='prone'),
      (SELECT count(*) FROM status_effect_events WHERE character_sheet_uuid=$1 AND change='applied')
      FROM character_sheets WHERE uuid=$1`, f.pc).Scan(&gotHP, &effects, &applied)
	if err != nil {
		t.Fatal(err)
	}
	batches, err := pgskilltest.NewRepository(f.pool).LoadOpen(t.Context(), f.match)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range batches {
		if len(b.Checks) != 1 || b.Checks[0].ID != id {
			continue
		}
		c := b.Checks[0]
		if gotHP != hp || effects != count || applied != count || b.Version != version || c.State != state || (c.Outcome != nil) != rolled || (c.Consequence != nil) != rolled {
			t.Fatalf("Vida %d, efeitos %d, aplicações %d, lote v%d %s, esperava %d/%d/%d/v%d/%s", gotHP, effects, applied, b.Version, c.State, hp, count, count, version, state)
		}
		if rolled {
			damage := c.Consequence.Damage
			if damage == nil || damage.Final != 2 || damage.NewHP != 28 || len(c.Consequence.Applied) != 1 {
				t.Fatalf("consequências gravadas = %+v", c.Consequence)
			}
		}
		if len(c.Viewers) != 1 || c.Viewers[0].PlayerID != f.player || c.Viewers[0].GrantedAt.IsZero() {
			t.Fatalf("leitores do teste = %+v", c.Viewers)
		}
		return c.Viewers
	}
	t.Fatalf("teste %s ausente dos lotes abertos", id)
	return nil
}

func (f *openingTable) advance(t *testing.T, master *websocket.Conn, verb string) {
	t.Helper()
	f.advanceAndCharge(t, master, verb, f.npc, 19)
}

func (f *openingTable) advanceAndCharge(t *testing.T, master *websocket.Conn, verb string, target uuid.UUID, wantHP int) {
	t.Helper()
	var story time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT story_at FROM match_clocks WHERE match_uuid=$1`, f.match).Scan(&story); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"deltaSeconds": 1}
	if verb != "adjust_clock" {
		payload = map[string]any{"storyAt": story.Add(time.Second).Format("2006-01-02T15:04:05"), "category": "roleplay", "briefInitialDescription": "Chegada"}
	}
	if verb == "change_map" {
		payload["mapUuid"] = pgtest.InsertTestMap(t, f.pool, f.campaign.String(), "Destino")
		payload["expectedRevision"] = 0
	}
	command(t, master, verb, payload)
	var preview game.ClockJumpPreviewPayload
	readWS(t, master, game.MsgTypeClockJumpPreview, &preview)
	if len(preview.Characters) != 1 || preview.Characters[0].CharacterID != target || preview.Characters[0].HPLost != 1 {
		t.Fatalf("prévia = %+v", preview)
	}
	payload["confirmPreview"] = preview.PreviewID
	command(t, master, verb, payload)
	readWS(t, master, game.MsgTypeClockChanged, nil)
	var hp, ticks int
	err := f.pool.QueryRow(t.Context(), `SELECT health_curr_pts, (SELECT count(*) FROM status_ticks) FROM character_sheets WHERE uuid=$1`, target).Scan(&hp, &ticks)
	if err != nil || hp != wantHP || ticks != 1 {
		t.Fatalf("Vida da ficha cobrada = %d, cobranças = %d, erro = %v", hp, ticks, err)
	}
}

func (f *openingTable) checkRestart(t *testing.T, id uuid.UUID, ended bool) {
	t.Helper()
	f.hub.Stop()
	f.serve(t)
	master := f.connect(t, f.master)
	if ended {
		var end game.MatchEndedPayload
		readWS(t, master, game.MsgTypeMatchEnded, &end)
		if _, _, err := master.ReadMessage(); end.MatchID != f.match || !websocket.IsCloseError(err, 4002) {
			t.Fatalf("retorno à partida encerrada = %+v, fechamento = %v", end, err)
		}
		return
	}
	readWS(t, master, game.MsgTypeMatchFullState, nil)
	f.checkPlayerRoll(t, f.player, f.pc, id, 28)
	f.checkRoll(t, id, true)
}

func (f *openingTable) checkPlayerRoll(t *testing.T, owner, sheet, id uuid.UUID, wantHP int) {
	t.Helper()
	player := f.connect(t, owner)
	var state struct {
		SkillTestBatches []game.PlayerSkillTestBatchPayload
		Vitals           map[uuid.UUID]game.CharacterVitals
	}
	readWS(t, player, game.MsgTypeMatchFullState, &state)
	found := slices.ContainsFunc(state.SkillTestBatches, func(b game.PlayerSkillTestBatchPayload) bool {
		return len(b.Tests) == 1 && b.Tests[0].ID == id && b.Tests[0].State == "rolled" && b.Tests[0].Total != nil
	})
	if !found || state.Vitals[sheet].HP == nil || state.Vitals[sheet].HP.Current != wantHP {
		t.Fatalf("retomada do jogador = %+v", state)
	}
	command(t, player, "roll_skill_test", game.RollSkillTestPayload{TestID: id})
	var refusal game.ErrorPayload
	readWS(t, player, game.MsgTypeError, &refusal)
	if refusal.Code != "skill_test_state" {
		t.Fatalf("segunda rolagem = %+v", refusal)
	}
}

func TestFailedSkillRollRecovery(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, path := range []string{"edit_status_effect", "request_skill_test", "adjust_clock", "change_scene", "change_map", "round", "close_turn", "end_match", "second failure", "open turn"} {
		t.Run(path, func(t *testing.T) {
			f := newOpeningTable(t, pool, path == "change_map")
			f.prepareBars(t)
			master, player := f.lobby(t, f.master), f.lobby(t, f.player)
			command(t, master, "start_match", struct{}{})
			readWS(t, master, game.MsgTypeMatchStarted, nil)
			if path == "round" {
				command(t, master, "change_round_mode", map[string]string{"mode": "Race"})
				readWS(t, master, game.MsgTypeRoundModeChanged, nil)
				f.openFirstTurn(t, master, false)
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
			}
			id := f.requestRoll(t, master)
			viewers := f.checkRoll(t, id, false)
			// A versão nova entra depois dos efeitos e das barras.
			unblock := f.rejectWrite(t, `ALTER TABLE skill_test_batches ADD CONSTRAINT hold_roll CHECK (version=1)`,
				`ALTER TABLE skill_test_batches DROP CONSTRAINT hold_roll`)
			if path == "open turn" {
				f.openFirstTurn(t, master, false)
			}
			effect := f.roll(t, master, player, id)
			f.checkRoll(t, id, false)
			edit := func() {
				alias := "Queda"
				command(t, master, "edit_status_effect", game.EditStatusEffectPayload{StatusEffectID: effect, Alias: &alias})
				readWS(t, master, game.MsgTypeStatusEffectsUpdated, nil)
			}
			if path == "second failure" {
				edit()
				f.checkRoll(t, id, false)
			}
			unblock()
			switch path {
			case "edit_status_effect":
				edit()
			case "request_skill_test":
				f.requestRoll(t, master)
			case "adjust_clock", "change_map", "change_scene":
				f.advance(t, master, path)
			case "second failure":
				f.advance(t, master, "adjust_clock")
			case "round":
				command(t, master, "open_next_action", struct{}{})
				readWS(t, master, game.MsgTypeRoundClosed, nil)
			case "open turn", "close_turn":
				if path == "open turn" {
					f.advance(t, master, "adjust_clock")
					f.checkRoll(t, id, false)
				} else {
					f.openFirstTurn(t, master, false)
				}
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
			case "end_match":
				var story time.Time
				if err := pool.QueryRow(t.Context(), `SELECT story_at FROM match_clocks WHERE match_uuid=$1`, f.match).Scan(&story); err != nil {
					t.Fatal(err)
				}
				command(t, master, "end_match", map[string]any{"storyAt": story.Format("2006-01-02T15:04:05")})
				readWS(t, master, game.MsgTypeMatchEnded, nil)
			}
			if got := f.checkRoll(t, id, true); !slices.Equal(got, viewers) {
				t.Fatalf("leitores após recuperar = %+v, esperava %+v", got, viewers)
			}
			if path == "edit_status_effect" || path == "second failure" {
				var alias string
				if err := pool.QueryRow(t.Context(), `SELECT alias FROM character_status_effects WHERE uuid=$1`, effect).Scan(&alias); err != nil || alias != "Queda" {
					t.Fatalf("edição após a falha = %q, erro %v", alias, err)
				}
			}
			f.checkRestart(t, id, path == "end_match")
		})
	}
}

// O dano do teste é do turno, mas não faz parte do golpe da resolução.
// A próxima gravação deve recuperar as barras de A, inclusive a Stamina
// que já estava pendente quando o jogador rolou.
func TestFailedTurnRollRecovery(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, path := range []string{"edit_status_effect", "adjust_clock"} {
		t.Run(path, func(t *testing.T) {
			f := newOpeningTable(t, pool, false)
			f.prepareBars(t)
			if _, err := pool.Exec(t.Context(), `UPDATE character_sheets SET stamina_curr_pts=110 WHERE uuid=$1`, f.pc); err != nil {
				t.Fatal(err)
			}
			master, player := f.lobby(t, f.master), f.lobby(t, f.player)
			command(t, master, "start_match", struct{}{})
			readWS(t, master, game.MsgTypeMatchStarted, nil)
			id := f.requestRoll(t, master)
			viewers := f.checkRoll(t, id, false)
			f.failStaminaAdjustment(t, master)
			f.openFirstTurn(t, master, false)
			effect := f.roll(t, master, player, id)
			f.checkRoll(t, id, false)
			unblock := f.rejectWrite(t, `ALTER TABLE skill_test_batches ADD CONSTRAINT hold_turn_roll CHECK (version=1)`,
				`ALTER TABLE skill_test_batches DROP CONSTRAINT hold_turn_roll`)
			command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			readWS(t, master, game.MsgTypeTurnClosed, nil)
			unblock()
			f.checkRoll(t, id, false)
			check := func(wantSP int) {
				t.Helper()
				var turns, sp int
				err := pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM turns), stamina_curr_pts FROM character_sheets WHERE uuid=$1`, f.pc).Scan(&turns, &sp)
				if err != nil || turns != 0 || sp != wantSP {
					t.Fatalf("turnos %d, Stamina %d, esperava 0 e %d, erro %v", turns, sp, wantSP, err)
				}
			}
			check(110)
			if path == "adjust_clock" {
				f.advance(t, master, path)
			} else {
				alias := "Queda"
				command(t, master, path, game.EditStatusEffectPayload{StatusEffectID: effect, Alias: &alias})
				readWS(t, master, game.MsgTypeStatusEffectsUpdated, nil)
			}
			if got := f.checkRoll(t, id, true); !slices.Equal(got, viewers) {
				t.Fatalf("leitores após recuperar = %+v, esperava %+v", got, viewers)
			}
			check(109)
			f.checkRestart(t, id, false)
		})
	}
}

type closingRollTable struct {
	*openingTable
	masterConn, first, other *websocket.Conn
	owner, otherPC           uuid.UUID
	ready                    <-chan struct{}
	resume                   func()
	elapsed                  atomic.Int64
}

func newClosingRollTable(t *testing.T, pool *pgxpool.Pool) *closingRollTable {
	t.Helper()
	f := new(closingRollTable)
	now := time.Now().UTC().Truncate(time.Microsecond)
	f.openingTable = newOpeningTable(t, pool, false, func(d *game.RoomDeps) {
		d.Now = func() time.Time { return now.Add(time.Duration(f.elapsed.Load())) }
		f.ready, f.resume = d.PauseFirstTurnWrite()
	})
	t.Cleanup(f.resume)
	second := pgtest.InsertTestUser(t, pool, "other", "other@test.com", "pass")
	f.owner = uuid.MustParse(second)
	f.otherPC = f.character(t, &f.owner, nil, "Aliado").UUID
	pgtest.InsertTestEnrollment(t, pool, f.match.String(), f.otherPC.String(), "accepted")
	f.prepareBars(t)
	f.masterConn, f.first, f.other = f.lobby(t, f.master), f.lobby(t, f.player), f.lobby(t, f.owner)
	command(t, f.masterConn, "start_match", struct{}{})
	readWS(t, f.masterConn, game.MsgTypeMatchStarted, nil)
	command(t, f.masterConn, "play_clock", struct{}{})
	readWS(t, f.masterConn, game.MsgTypeClockChanged, nil)
	return f
}

func (f *closingRollTable) rollBeforeWrite(t *testing.T, player *websocket.Conn, id uuid.UUID) {
	t.Helper()
	wait := func(ch <-chan struct{}, what string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatalf("a sala parou em %s", what)
		}
	}
	wait(f.ready, "fechamento de A")
	room, ok := f.hub.GetRoom(f.match)
	if !ok {
		t.Fatal("sala ausente")
	}
	arrived := room.ObserveNextRoll()
	command(t, player, "roll_skill_test", game.RollSkillTestPayload{TestID: id})
	wait(arrived, "segunda rolagem")
	f.elapsed.Store(int64(time.Second))
	tick := make(chan struct{})
	go func() {
		room.ChargeRealTimeForTest()
		close(tick)
	}()
	wait(tick, "cobrança do NPC")
}

func (f *closingRollTable) pause(t *testing.T) {
	t.Helper()
	command(t, f.masterConn, "pause_clock", struct{}{})
	var changed game.ClockChangedPayload
	for changed.Change.Kind != "pause" {
		readWS(t, f.masterConn, game.MsgTypeClockChanged, &changed)
	}
}

// O primeiro PJ rola em A. O segundo rola no mesmo lote depois de A fechar
// em memória, antes de o fechamento tomar persistMu. Uma cobrança do NPC
// precisa passar nesse intervalo sem levar o lote nem parte das falhas.
func TestRollBetweenTurnCloseAndWrite(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name                          string
		failClose, failRoll, nextTurn bool
	}{
		{name: "success"},
		{name: "next turn", nextTurn: true},
		{name: "failed close", failClose: true},
		{name: "failed roll", failRoll: true},
		{name: "both failed", failClose: true, failRoll: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClosingRollTable(t, pool)
			master := f.masterConn
			cd, damage, public := 999, 2, false
			command(t, master, "request_skill_test", game.RequestSkillTestPayload{
				Public: &public, Subject: game.SkillTestSubjectPayload{Skill: "Acrobatics"}, Difficulty: &game.SkillTestDifficultyPayload{Value: &cd},
				Characters: []game.RequestSkillTestCharacterPayload{{CharacterID: f.pc}, {CharacterID: f.otherPC}},
				Failure:    &game.SkillTestFailurePayload{Statuses: []game.SkillTestFailureStatusPayload{{Kind: "prone"}}, Damage: &game.SkillTestDamagePayload{Value: &damage}},
			})
			var update struct {
				Batch game.MasterSkillTestBatchPayload
			}
			readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
			if len(update.Batch.Tests) != 2 {
				t.Fatalf("pedido = %+v", update.Batch)
			}
			ids := [2]uuid.UUID{update.Batch.Tests[0].ID, update.Batch.Tests[1].ID}
			f.openFirstTurn(t, master, false)
			command(t, f.first, "roll_skill_test", game.RollSkillTestPayload{TestID: ids[0]})
			readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
			var effects game.StatusEffectsUpdatedPayload
			readWS(t, master, game.MsgTypeStatusEffectsUpdated, &effects)
			if update.Batch.Tests[0].State != "rolled" || update.Batch.Tests[1].State != "awaiting" || len(effects.StatusEffects) != 1 {
				t.Fatalf("rolagem de A = %+v, efeitos = %+v", update.Batch, effects)
			}
			if tc.nextTurn {
				command(t, f.other, "enqueue_action", game.ActionPayload{
					ActorID: f.otherPC, Tests: []game.ChainTestPayload{{Subject: game.SkillTestSubjectPayload{Skill: "Force"}}},
				})
				readWS(t, f.other, game.MsgTypeActionEnqueued, nil)
				command(t, master, "open_next_action", struct{}{})
			} else {
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			}
			f.rollBeforeWrite(t, f.other, ids[1])
			if tc.nextTurn {
				// B já abriu. A rolagem é anunciada antes de liberar A.
				readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
			}
			check := func(version, turns int) {
				t.Helper()
				f.checkTurnRolls(t, ids, version, turns)
			}
			check(1, 0)
			if t.Failed() {
				f.resume()
				f.pause(t)
				t.FailNow()
			}
			turns := 1
			if tc.failClose {
				turns = 0
				f.rejectWrite(t, "ALTER TABLE turns ADD CONSTRAINT hold_turn CHECK (false)", "ALTER TABLE turns DROP CONSTRAINT hold_turn")
			}
			var unblock func()
			if tc.failRoll {
				unblock = f.rejectWrite(t, "ALTER TABLE skill_test_batches ADD CONSTRAINT hold_second CHECK (version<5)",
					"ALTER TABLE skill_test_batches DROP CONSTRAINT hold_second")
			}
			f.resume()
			if tc.nextTurn {
				readWS(t, master, game.MsgTypeTurnOpened, nil)
				check(3, 1)
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
				turns = 2
			} else {
				readWS(t, master, game.MsgTypeSkillTestBatchUpdated, &update)
			}
			if update.Batch.Tests[0].State != "rolled" || update.Batch.Tests[1].State != "rolled" {
				t.Fatalf("rolagem depois de A = %+v", update.Batch)
			}
			if tc.failRoll {
				if tc.failClose {
					check(1, 0)
				} else {
					check(3, 1)
				}
				unblock()
				alias := "Queda"
				command(t, master, "edit_status_effect", game.EditStatusEffectPayload{StatusEffectID: effects.StatusEffects[0].ID, Alias: &alias})
				readWS(t, master, game.MsgTypeStatusEffectsUpdated, nil) // segundo PJ
				readWS(t, master, game.MsgTypeStatusEffectsUpdated, nil) // edição
			}
			check(5, turns)
			f.pause(t)
			f.restart(t)
			f.checkPlayerRoll(t, f.player, f.pc, ids[0], 28)
			f.checkPlayerRoll(t, f.owner, f.otherPC, ids[1], 18)
			check(5, turns)
		})
	}
}

func (f *closingRollTable) checkTurnRolls(t *testing.T, ids [2]uuid.UUID, version, turns int) {
	t.Helper()
	batches, err := pgskilltest.NewRepository(f.pool).LoadOpen(t.Context(), f.match)
	if err != nil || len(batches) != 1 || len(batches[0].Checks) != 2 {
		t.Fatalf("lotes = %+v, erro %v", batches, err)
	}
	b := batches[0]
	var npc, ticks, closed int
	err = f.pool.QueryRow(t.Context(), `SELECT health_curr_pts, (SELECT count(*) FROM status_ticks), (SELECT count(*) FROM turns)
		FROM character_sheets WHERE uuid=$1`, f.npc).Scan(&npc, &ticks, &closed)
	if err != nil || npc != 19 || ticks != 1 || closed != turns {
		t.Fatalf("NPC %d, cobranças %d, turnos %d, erro %v", npc, ticks, closed, err)
	}
	for i, sheet := range []uuid.UUID{f.pc, f.otherPC} {
		wantHP, count, wantState := []int{30, 20}[i], 0, skilltest.StateAwaiting
		if version == 5 || version == 3 && i == 0 {
			wantHP, count, wantState = wantHP-2, 1, skilltest.StateRolled
		}
		var hp, effects, applied int
		err = f.pool.QueryRow(t.Context(), `SELECT health_curr_pts,
			(SELECT count(*) FROM character_status_effects WHERE character_sheet_uuid=$1 AND kind='prone'),
			(SELECT count(*) FROM status_effect_events WHERE character_sheet_uuid=$1 AND change='applied')
			FROM character_sheets WHERE uuid=$1`, sheet).Scan(&hp, &effects, &applied)
		c := b.Checks[i]
		if err != nil || hp != wantHP || effects != count || applied != count || b.Version != version || c.State != wantState || c.ID != ids[i] {
			t.Errorf("PJ %d Vida %d, Caído %d, aplicações %d, lote v%d %s, esperava %d/%d/%d/v%d/%s, erro %v",
				i+1, hp, effects, applied, b.Version, c.State, wantHP, count, count, version, wantState, err)
		}
	}
}

// O segundo lote tem outra versão, mas o dano soma na mesma ficha.
// Se a ficha for outra, a rolagem pode ser gravada antes de A.
func TestSeparateBatchesDuringTurnClose(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, tc := range []struct {
		name      string
		sameSheet bool
	}{
		{name: "same sheet", sameSheet: true},
		{name: "other sheet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newClosingRollTable(t, pool)
			master := f.masterConn
			first := f.requestRoll(t, master)
			target, player := f.otherPC, f.other
			if tc.sameSheet {
				target, player = f.pc, f.first
			}
			second := f.requestRollFor(t, master, target)
			f.openFirstTurn(t, master, false)
			f.roll(t, master, f.first, first)
			f.rejectWrite(t, "ALTER TABLE turns ADD CONSTRAINT hold_turn CHECK (false)", "ALTER TABLE turns DROP CONSTRAINT hold_turn")
			command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			f.rollBeforeWrite(t, player, second)
			if !tc.sameSheet {
				readWS(t, master, game.MsgTypeSkillTestBatchUpdated, nil)
			}
			check := func(wantHP, wantOther, wantEffects, v1, v2 int) {
				t.Helper()
				var hp, other, effects int
				err := pool.QueryRow(t.Context(), `SELECT health_curr_pts,
					(SELECT health_curr_pts FROM character_sheets WHERE uuid=$2),
					(SELECT count(*) FROM character_status_effects WHERE kind='prone')
					FROM character_sheets WHERE uuid=$1`, f.pc, f.otherPC).Scan(&hp, &other, &effects)
				if err != nil || hp != wantHP || other != wantOther || effects != wantEffects {
					t.Errorf("Vida %d/%d, Caídos %d, esperava %d/%d e %d, erro %v", hp, other, effects, wantHP, wantOther, wantEffects, err)
				}
				batches, err := pgskilltest.NewRepository(pool).LoadOpen(t.Context(), f.match)
				if err != nil || len(batches) != 2 {
					t.Fatalf("lotes = %+v, erro %v", batches, err)
				}
				versions := map[uuid.UUID]int{first: v1, second: v2}
				for _, b := range batches {
					if len(b.Checks) != 1 {
						t.Fatalf("lote = %+v", b)
					}
					want := versions[b.Checks[0].ID]
					if b.Version != want {
						t.Errorf("lote v%d, esperava v%d", b.Version, want)
					}
				}
			}
			if tc.sameSheet {
				check(30, 20, 0, 1, 1)
			} else {
				check(30, 18, 1, 1, 3)
			}
			f.resume()
			if tc.sameSheet {
				readWS(t, master, game.MsgTypeSkillTestBatchUpdated, nil)
				check(26, 20, 1, 3, 3)
			}
			f.pause(t)
			if tc.sameSheet {
				f.restart(t)
				f.checkPlayerRoll(t, f.player, f.pc, first, 26)
				f.checkPlayerRoll(t, f.player, f.pc, second, 26)
				check(26, 20, 1, 3, 3)
			}
		})
	}
}
