//go:build integration

package round_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	pgcancelled "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/cancelledaction"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// A esquiva trata um aliado que tem a única ação da fila. O último desconto
// o mata no fechamento. Só open_next_action troca o round no mesmo comando.
func TestUnopenedReactionCancellationKeepsTurnRound(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, verb := range []string{"open_next_action", "close_turn"} {
		t.Run(verb, func(t *testing.T) {
			f := newOpeningTable(t, pool, false)
			// Todos veem o ataque. O alvo continua sem acesso à fila do aliado.
			if _, err := pool.Exec(t.Context(), "DELETE FROM character_status_effects WHERE character_sheet_uuid=$1 AND kind='hidden'", f.npc); err != nil {
				t.Fatal(err)
			}
			owner := uuid.MustParse(pgtest.InsertTestUser(t, pool, "ally", "ally@test.com", "pass"))
			ally := f.character(t, &owner, nil, "Aliado")
			pgtest.InsertTestEnrollment(t, pool, f.match.String(), ally.UUID.String(), "accepted")
			minHP := ally.GetAllStatusBar()[enum.Health].GetMin()
			if _, err := pool.Exec(t.Context(), "UPDATE character_sheets SET health_curr_pts=$1 WHERE uuid=$2", minHP, ally.UUID); err != nil {
				t.Fatal(err)
			}
			bleed := uuid.New()
			now := time.Now().UTC().Truncate(time.Microsecond)
			if err := pgstatuseffect.NewRepository(pool).Write(t.Context(), []statuseffect.Write{{Effect: statuseffect.Effect{
				ID: bleed, Kind: statuseffect.KindBleeding, CharacterID: ally.UUID, AppliedAt: now, UpdatedAt: now,
				Params: statuseffect.Params{Intensity: 10, Reserve: 5}, Audience: &statuseffect.Audience{Everyone: true},
			}}}, nil); err != nil {
				t.Fatal(err)
			}
			master := f.lobby(t, f.master)
			target := f.lobby(t, f.player)
			player := f.lobby(t, owner)
			command(t, master, "start_match", struct{}{})
			readWS(t, master, game.MsgTypeMatchStarted, nil)
			command(t, master, "change_round_mode", game.ChangeRoundModePayload{Mode: string(enum.Race)})
			readWS(t, master, game.MsgTypeRoundModeChanged, nil)
			turn := f.openFirstTurn(t, master, true)
			var origin uuid.UUID
			if err := pool.QueryRow(t.Context(), "SELECT uuid FROM rounds WHERE finished_at IS NULL").Scan(&origin); err != nil {
				t.Fatal(err)
			}
			command(t, player, "enqueue_action", game.ActionPayload{
				ActorID: ally.UUID, Tests: []game.ChainTestPayload{{Subject: game.SkillTestSubjectPayload{Skill: "Force"}}},
			})
			var queued game.ActionEnqueuedPayload
			readWS(t, player, game.MsgTypeActionEnqueued, &queued)
			reaction := f.attachTreatment(t, master, target, turn.ActionID, bleed)
			advance := verb == "open_next_action"
			if advance {
				command(t, master, verb, struct{}{})
			} else {
				command(t, master, verb, game.CloseTurnPayload{Confirm: true})
			}
			for _, c := range []*websocket.Conn{master, player} {
				var cancel game.ActionCancelledPayload
				readWS(t, c, game.MsgTypeActionCancelled, &cancel)
				if cancel.ActionID != queued.ActionID || !cancel.ByStatus || !slices.Equal(cancel.BlockedBy, []string{"dead"}) {
					t.Fatalf("cancelamento = %+v", cancel)
				}
				readWS(t, c, game.MsgTypeTurnClosed, nil)
			}
			if advance {
				readWS(t, master, game.MsgTypeRoundClosed, nil)
			}
			check := func() {
				t.Helper()
				f.checkCancellationRows(t, origin, turn.TurnID, reaction, bleed, queued.ActionID, advance)
				f.checkCancellationHistory(t, origin, queued.ActionID, owner)
			}
			check()
			f.hub.Stop()
			f.serve(t)
			var full game.MatchFullStatePayload
			readWS(t, f.connect(t, f.master), game.MsgTypeMatchFullState, &full)
			if effects := full.StatusEffects[ally.UUID]; full.OpenTurn != nil || len(effects) != 1 || effects[0].Kind != "dead" {
				t.Fatalf("retomada com turno = %+v, efeitos = %+v", full.OpenTurn, effects)
			}
			check()
		})
	}
}

func (f *openingTable) attachTreatment(t *testing.T, master, target *websocket.Conn, attack, bleed uuid.UUID) uuid.UUID {
	t.Helper()
	command(t, target, "attach_reaction", game.ActionPayload{
		ActorID: f.pc, ReactToID: attack, ReactionKind: "dodge", Dodge: &game.DodgePayload{},
		Tests: []game.ChainTestPayload{{Subject: game.SkillTestSubjectPayload{Skill: "Acrobatics"}, Against: &bleed}},
	})
	var reaction game.ReactionAttachedPayload
	readWS(t, target, game.MsgTypeReactionAttached, &reaction)
	var m struct {
		ActionID uuid.UUID
		Chain    struct{ Tests []skilltestwire.MasterCheck }
	}
	for m.ActionID != reaction.ReactionID {
		readWS(t, master, game.MsgTypeActionChainUpdated, &m)
	}
	if len(m.Chain.Tests) != 1 || m.Chain.Tests[0].Outcome == nil {
		t.Fatalf("corrente de tratamento = %+v", m)
	}
	test := m.Chain.Tests[0]
	mod := 17 - test.Outcome.Total
	command(t, master, "edit_chain_test", game.EditChainTestPayload{TestID: test.ID, Modifier: &mod})
	readWS(t, master, game.MsgTypeActionChainUpdated, &m)
	if m.ActionID != reaction.ReactionID || len(m.Chain.Tests) != 1 || m.Chain.Tests[0].Outcome == nil || m.Chain.Tests[0].Outcome.Total != 17 {
		t.Fatalf("tratamento editado = %+v", m)
	}
	return reaction.ReactionID
}

func (f *openingTable) checkCancellationRows(t *testing.T, origin, turn, reaction, bleed, queued uuid.UUID, advance bool) {
	t.Helper()
	var turnRound, removed, dead, cancelled, active uuid.UUID
	err := f.pool.QueryRow(t.Context(), `
		SELECT t.round_uuid,
		       (SELECT round_uuid FROM status_effect_events WHERE turn_uuid=t.uuid AND action_uuid=$2 AND change='removed' AND effect_uuid=$3),
		       (SELECT round_uuid FROM status_effect_events WHERE turn_uuid=t.uuid AND action_uuid=$2 AND change='applied' AND snapshot->>'kind'='dead'),
		       (SELECT round_uuid FROM cancelled_actions WHERE turn_uuid=t.uuid AND uuid=$4),
		       (SELECT uuid FROM rounds WHERE finished_at IS NULL)
		FROM turns t JOIN actions a ON a.turn_uuid=t.uuid
		WHERE t.uuid=$1 AND a.uuid=$2 AND a.opened_at IS NULL`, turn, reaction, bleed, queued).
		Scan(&turnRound, &removed, &dead, &cancelled, &active)
	if err != nil {
		t.Fatalf("vínculos da reação não aberta: %v", err)
	}
	if turnRound != origin || removed != origin || dead != origin || cancelled != origin || (active != origin) != advance {
		t.Errorf("round de origem %s, turno %s, remoção %s, Morto %s, cancelada %s, ativo %s", origin, turnRound, removed, dead, cancelled, active)
	}
}

func (f *openingTable) checkCancellationHistory(t *testing.T, origin, queued, owner uuid.UUID) {
	t.Helper()
	effects := pgstatuseffect.NewRepository(f.pool)
	uc := appmatch.NewGetMatchHistoryUC(pgmatch.NewRepository(f.pool), roundrepo.NewRepository(f.pool), pgsheet.NewRepository(f.pool),
		nil, nil, pgcancelled.NewRepository(f.pool)).WithStatusEffectEvents(effects).WithStatusEffectReveals(effects).
		WithChains(pgskilltest.NewRepository(f.pool))
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	for _, reader := range []struct {
		name string
		id   uuid.UUID
		want int
	}{{"mestre", f.master, 1}, {"dono", owner, 1}, {"alvo", f.player, 0}} {
		resp := api.GetCtx(context.WithValue(t.Context(), auth.UserIDKey, reader.id), "/matches/"+f.match.String()+"/history")
		var body apiMatch.GetMatchHistoryResponseBody
		if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &body) != nil {
			t.Fatalf("histórico do %s: %s", reader.name, resp.Body.String())
		}
		count := 0
		sawTurn := false
		for _, scene := range body.Scenes {
			for _, round := range scene.Rounds {
				if round.UUID == origin && len(round.Turns) == 1 {
					sawTurn = true
				}
				for _, event := range round.Events {
					if event.Kind != "actionCancelled" {
						continue
					}
					count++
					if event.UUID != queued || event.Action == nil || !event.ByStatus || !slices.Equal(event.BlockedBy, []string{"dead"}) || round.UUID != origin {
						t.Errorf("histórico do %s: cancelada %s no round %s, esperava %s no round %s", reader.name, event.UUID, round.UUID, queued, origin)
					}
				}
			}
		}
		if !sawTurn {
			t.Errorf("histórico do %s sem o turno do ataque", reader.name)
		}
		if count != reader.want {
			t.Errorf("histórico do %s: %d canceladas, esperava %d", reader.name, count, reader.want)
		}
	}
}
