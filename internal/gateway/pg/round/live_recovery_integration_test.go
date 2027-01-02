//go:build integration

package round_test

import (
	"context"
	"slices"
	"sync"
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
	cd, damage := 999, 2
	command(t, master, "request_skill_test", game.RequestSkillTestPayload{
		Subject: game.SkillTestSubjectPayload{Skill: "Acrobatics"}, Difficulty: &game.SkillTestDifficultyPayload{Value: &cd},
		Characters: []game.RequestSkillTestCharacterPayload{{CharacterID: f.pc}},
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
	player := f.connect(t, f.player)
	var state struct {
		SkillTestBatches []game.PlayerSkillTestBatchPayload
		Vitals           map[uuid.UUID]game.CharacterVitals
	}
	readWS(t, player, game.MsgTypeMatchFullState, &state)
	found := slices.ContainsFunc(state.SkillTestBatches, func(b game.PlayerSkillTestBatchPayload) bool {
		return len(b.Tests) == 1 && b.Tests[0].ID == id && b.Tests[0].State == "rolled" && b.Tests[0].Total != nil
	})
	if !found || state.Vitals[f.pc].HP == nil || state.Vitals[f.pc].HP.Current != 28 {
		t.Fatalf("retomada do jogador = %+v", state)
	}
	command(t, player, "roll_skill_test", game.RollSkillTestPayload{TestID: id})
	var refusal game.ErrorPayload
	readWS(t, player, game.MsgTypeError, &refusal)
	if refusal.Code != "skill_test_state" {
		t.Fatalf("segunda rolagem = %+v", refusal)
	}
	f.checkRoll(t, id, true)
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
