//go:build integration

package round_test

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/google/uuid"
)

func TestMatchFogKeepsMovement(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, name := range []string{"close before retry", "open while player retries"} {
		t.Run(name, func(t *testing.T) {
			f := newFogTable(t, pool, false, []string{"antiga"})
			master := f.reopenWithPartialFog(t)
			command(t, master, "enqueue_action", game.ActionPayload{
				ActorID: f.npc, Move: &game.MovePayload{Category: "Shift", Position: [3]int{5, 3, 0}},
			})
			readWS(t, master, game.MsgTypeActionEnqueued, nil)
			open := func() {
				t.Helper()
				command(t, master, "open_next_action", struct{}{})
				readWS(t, master, game.MsgTypeTurnOpened, nil)
			}
			if name == "open while player retries" {
				// O turno abre enquanto o SELECT aguarda a trava. A releitura
				// não pode reinstalar a posição da peça salva na coluna 4.
				db := liveNPCMatch{pool: pool}
				tx := db.hold(t, "LOCK TABLE player_memories IN ACCESS EXCLUSIVE MODE")
				player := f.connect(t, f.player)
				db.waitBlocked(t, tx, "FROM player_memories")
				open()
				if err := tx.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
				readWS(t, player, game.MsgTypeRoomState, nil)
				var view game.MapFullStatePayload
				readWS(t, player, game.MsgTypeMapFullState, &view)
				checkWalls(t, view, "antiga", "muro")
				if len(view.VisiblePolygons) == 0 {
					t.Fatal("o vigia perdeu a visão na releitura")
				}
				readWS(t, player, game.MsgTypeMatchFullState, nil)
			} else {
				open()
			}

			command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
			readWS(t, master, game.MsgTypeTurnClosed, nil)
			f.checkFog(t, f.board, "antiga", "muro")
			f.hub.Stop()
			f.serve(t)
			var saved game.MapFullStatePayload
			readWS(t, f.connect(t, f.master), game.MsgTypeMapFullState, &saved)
			for _, piece := range saved.Pieces {
				if piece.PieceID == "segredo" && piece.Slot.Col != nil && *piece.Slot.Col == 5 &&
					piece.Slot.Row != nil && *piece.Slot.Row == 3 {
					return
				}
			}
			t.Fatalf("a peça não chegou a (5, 3) após salvar e reabrir: %+v", saved.Pieces)
		})
	}
}

func TestMatchFogKeepsEscapeWall(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, verb := range []string{"attach_reaction", "enqueue_action", "edit_action"} {
		t.Run(verb, func(t *testing.T) {
			f := newFogTable(t, pool, false, []string{"antiga"})
			if _, err := pool.Exec(t.Context(), "DELETE FROM character_status_effects WHERE character_sheet_uuid=$1", f.npc); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), `UPDATE match_boards SET walls =
				jsonb_set(jsonb_set(walls,'{0,move}','true'),'{0,direction}','"both"')
				WHERE match_uuid=$1`, f.match); err != nil {
				t.Fatal(err)
			}
			master := f.reopenWithPartialFog(t)
			player, _ := f.failFogRead(t, f.player)

			sword := "Sword"
			command(t, master, "enqueue_action", game.ActionPayload{
				ActorID: f.npc, TargetID: []uuid.UUID{f.pc}, Attack: &game.AttackPayload{
					Weapon: &sword, Hit: game.RollCheckPayload{SkillName: "Accuracy"}, Damage: game.RollCheckPayload{SkillName: "Force"},
				},
			})
			var ack game.ActionEnqueuedPayload
			readWS(t, master, game.MsgTypeActionEnqueued, &ack)
			command(t, master, "open_next_action", struct{}{})
			readWS(t, master, game.MsgTypeTurnOpened, nil)
			readWS(t, player, game.MsgTypeTurnOpened, nil)

			behind := [3]int{9, 2, 0}
			escape := game.ActionPayload{
				ActorID: f.pc, ReactToID: ack.ActionID, ReactionKind: "escape",
				Move: &game.MovePayload{Category: "Dash", Position: behind}, Dodge: &game.DodgePayload{},
			}
			actor := player
			if verb == "edit_action" {
				// A fuga até a coluna 3 é válida. A queda atrás do muro não é.
				escape.Move.Position[0] = 3
				command(t, player, "attach_reaction", escape)
				var reaction game.ReactionAttachedPayload
				readWS(t, player, game.MsgTypeReactionAttached, &reaction)
				actor = master
				command(t, master, verb, game.EditActionPayload{
					ActionID: reaction.ReactionID, EscapeLanding: &game.EscapeLandingPayload{Position: &behind},
				})
			} else {
				command(t, player, verb, escape)
			}
			var refusal game.ErrorPayload
			readWS(t, actor, game.MsgTypeError, &refusal)
			if refusal.Code != "move_blocked" || refusal.Message != "Uma parede bloqueia o movimento." {
				t.Fatalf("recusa da travessia da coluna 8 = %+v", refusal)
			}
		})
	}
}
