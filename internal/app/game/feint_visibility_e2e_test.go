package game_test

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// O aviso identifica a ação vista na abertura. A Guarda descreve uma brecha ainda ativa.
func TestFeintAudienceAfterVisibilityChange(t *testing.T) {
	for _, tc := range []struct {
		name         string
		hiddenAtOpen bool
		margin       int
	}{
		{"hidden at opening, pass by 2", true, 2},
		{"hidden at opening, pass by 12", true, 12},
		{"seen at opening, pass by 2", false, 2},
		{"seen at opening, pass by 12", false, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
			if _, err := f.session.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			f.setRollSource(faceSource(7))
			h := &hiddenTable{f: f}
			h.master, h.player, h.blind, h.mc, h.pc, h.bc = f.connectNoBoard(t)
			defer h.master.Close() //nolint:errcheck
			defer h.player.Close() //nolint:errcheck
			t.Cleanup(func() { _ = h.blind.Close() })
			var effect uuid.UUID
			if tc.hiddenAtOpen {
				effect = h.hide(t, f.attackerID, nil)
			}
			f.enqueueFeintAtBystander(t, h.player, h.mc)
			turnID := h.openNext(t)
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			open := lastTurnOpened(t, h.bc)
			check := lastOf[game.ActionChainUpdatedPayload](t, h.mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
			if open.ActorHidden != tc.hiddenAtOpen || (open.ActionID == uuid.Nil) != tc.hiddenAtOpen || open.Action.Feint != nil {
				t.Fatalf("abertura inesperada %+v", open)
			}
			if check.Margin == nil || *check.Margin >= 0 {
				t.Fatalf("esperava falha na abertura, actorHidden=%t, teste %+v", open.ActorHidden, check)
			}

			setSight := func(seen bool) {
				t.Helper()
				before := h.mc.count(game.MsgTypeStatusEffectsUpdated)
				if effect == uuid.Nil {
					effect = h.hide(t, f.attackerID, nil)
				} else {
					players := []uuid.UUID{f.playerUUID}
					if seen {
						players = append(players, f.bystanderUUID)
					}
					sendWS(t, h.master, string(game.MsgTypeEditStatusEffect), map[string]any{
						"statusEffectId": effect, "visibility": map[string]any{"mode": "players", "playerIds": players},
					})
				}
				chatBarrier(t, h.master, h.mc, h.pc, h.bc)
				if h.mc.count(game.MsgTypeStatusEffectsUpdated) == before {
					t.Fatalf("mudança de visão recusada %v", errorCodes(t, h.mc))
				}
			}
			seenAtEdit := tc.hiddenAtOpen // A visão se inverte antes do primeiro sucesso.
			setSight(seenAtEdit)
			sendWS(t, h.master, "edit_chain_test", map[string]any{"testId": check.ID, "modifier": tc.margin - *check.Margin})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			edited := lastOf[game.ActionChainUpdatedPayload](t, h.mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
			if edited.Margin == nil || *edited.Margin != tc.margin {
				t.Fatalf("margem esperada +%d, teste %+v", tc.margin, edited)
			}
			got := h.bc.count(game.MsgTypeFeintPerceived)
			if tc.hiddenAtOpen && got != 0 || !tc.hiddenAtOpen && got != 1 {
				t.Errorf("actorHidden=%t na abertura, alvo recebeu %d avisos", tc.hiddenAtOpen, got)
			} else if !tc.hiddenAtOpen {
				msg := lastOf[game.FeintPerceivedPayload](t, h.bc, game.MsgTypeFeintPerceived)
				if msg.TurnID != turnID || msg.ActionID != open.ActionID || msg.TargetID != f.bystanderID ||
					msg.Test.ID != check.ID || msg.Test.Margin == nil || *msg.Test.Margin != tc.margin ||
					msg.Test.Total == nil || msg.Test.Difficulty == nil || *msg.Test.Total-*msg.Test.Difficulty != tc.margin {
					t.Errorf("aviso divergente da ação e do teste %+v", msg)
				}
			}

			// Só a Guarda acompanha as próximas mudanças de visão.
			assertGuard := func(seen bool, updates int) {
				t.Helper()
				if tc.margin == 2 {
					updates = 0
				}
				if n := h.bc.count(game.MsgTypeFeintGuardsUpdated); n != updates {
					t.Fatalf("visão %t, margem +%d, atualizações de Guarda %d, esperadas %d", seen, tc.margin, n, updates)
				}
				if updates == 0 {
					return
				}
				raw := rawLast(t, "alvo", h.bc, game.MsgTypeFeintGuardsUpdated)["feintGuards"]
				if seen {
					assertFeintGuard(t, raw, f.attackerID, f.bystanderID)
				} else if string(raw) != "[]" {
					t.Errorf("Guarda ainda visível %s", raw)
				}
			}
			first := 0
			if seenAtEdit {
				first = 1
			}
			assertGuard(seenAtEdit, first)
			setSight(!seenAtEdit)
			assertGuard(!seenAtEdit, first+1)
			setSight(seenAtEdit)
			assertGuard(seenAtEdit, first+2)
			if h.bc.count(game.MsgTypeFeintPerceived) != got || h.bc.count(game.MsgTypeActionChainUpdated) != 0 {
				t.Error("aviso repetido ou corrente secreta exposta")
			}
			if h.pc.count(game.MsgTypeFeintGuardsUpdated) != 0 || h.pc.count(game.MsgTypeFeintPerceived) != 0 {
				t.Error("autor recebeu Guarda ou aviso do alvo")
			}

			_ = h.blind.Close()
			conn := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer conn.Close() //nolint:errcheck
			late := collectFrom(conn)
			full, raw := fullStateFrom(t, "alvo", late)
			if full.OpenTurn == nil || full.OpenTurn.ActorHidden != tc.hiddenAtOpen || full.OpenTurn.ActionID != open.ActionID ||
				(full.OpenTurn.Action.Feint == nil) != tc.hiddenAtOpen || len(full.Chains) != 0 {
				t.Errorf("reconexão divergente da abertura %+v", full.OpenTurn)
			}
			if tc.margin == 12 && seenAtEdit {
				assertFeintGuard(t, raw["feintGuards"], f.attackerID, f.bystanderID)
			} else if raw["feintGuards"] != nil {
				t.Errorf("Guarda indevida na reconexão %s", raw["feintGuards"])
			}
			closeTurnAndWait(t, h.master, h.mc)
			chatBarrier(t, h.master, h.mc, h.pc, late)
			if res := lastResolutionUpdated(t, late); !res.IsSettled || res.FeintActionID != open.ActionID {
				t.Errorf("liquidação divergente da abertura %+v", res)
			}
			f.awaitPersisted(t)
			assertFeintHistoryAfterEdit(t, f, check.ID, effect, tc.hiddenAtOpen)
		})
	}
}

// Sem ação seguinte, nenhuma mudança da fila pode corrigir a barra do alvo.
func TestFeintMovementBarsAfterHiddenOpening(t *testing.T) {
	for _, tc := range []struct {
		name   string
		attack bool
		margin int
	}{
		{"move, pass by 2", false, 2},
		{"move, pass by 12", false, 12},
		{"attack with move, pass by 2", true, 2},
		{"attack with move, pass by 12", true, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, nil, &fakeStatusEffectStore{})
			if _, err := f.session.SetRoundMode(enum.Race); err != nil {
				t.Fatal(err)
			}
			f.setRollSource(faceSource(7))
			h := &hiddenTable{f: f}
			h.master, h.player, h.blind, h.mc, h.pc, h.bc = f.connectNoBoard(t)
			defer h.master.Close() //nolint:errcheck
			defer h.player.Close() //nolint:errcheck
			defer h.blind.Close()  //nolint:errcheck
			effect := h.hide(t, f.attackerID, nil)
			extra := map[string]any{"feint": map[string]any{}, "move": map[string]any{
				"category": "Dash", "position": [3]int{5, 4},
			}}
			imitation := map[string]int{"move": 14}
			if tc.attack {
				imitation["action"] = 14
			} else {
				extra["attack"] = nil
			}
			enqueueChainAttack(t, h.player, f.attackerID, f.bystanderID, extra)
			turnID := h.openNext(t)
			if opened := lastTurnOpened(t, h.bc); !opened.ActorHidden || opened.ActionID != uuid.Nil {
				t.Fatal("target saw the hidden action")
			}
			sendWS(t, h.master, "edit_status_effect", map[string]any{
				"statusEffectId": effect,
				"visibility":     map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.playerUUID, f.bystanderUUID}},
			})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			before := lastBarsUpdated(t, h.bc)
			check := lastOf[game.ActionChainUpdatedPayload](t, h.mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
			if check.Margin == nil || *check.Margin != -3 || !maps.Equal(before.Prices, imitation) || len(barsByChar(before)[f.attackerID].MoveSpeeds) != 1 {
				t.Fatalf("expected a failed check and the visible imitation, got %+v, %+v", check, before)
			}

			count := h.bc.count(game.MsgTypeBarsUpdated)
			authorCount := h.pc.count(game.MsgTypeBarsUpdated)
			sendWS(t, h.master, "edit_chain_test", map[string]any{"testId": check.ID, "modifier": tc.margin - *check.Margin})
			chatBarrier(t, h.master, h.mc, h.pc, h.bc)
			edited := lastOf[game.ActionChainUpdatedPayload](t, h.mc, game.MsgTypeActionChainUpdated).Chain.FeintChecks[0]
			if edited.Margin == nil || *edited.Margin != tc.margin {
				t.Fatalf("unexpected edited check: %+v", edited)
			}
			if h.bc.count(game.MsgTypeFeintPerceived) != 0 || h.bc.count(game.MsgTypeActionChainUpdated) != 0 {
				t.Error("target received the hidden action or its check")
			}
			if h.pc.count(game.MsgTypeBarsUpdated) != authorCount || h.pc.count(game.MsgTypeFeintPerceived) != 0 {
				t.Error("target's perception reached the author")
			}
			raw := string(lastBarsRaw(t, h.bc))
			assertPlayerBarsView(t, raw)
			if strings.Contains(raw, lastTurnOpened(t, h.mc).ActionID.String()) || strings.Contains(raw, check.ID.String()) {
				t.Error("target's bars exposed the action or check id")
			}
			after := lastBarsUpdated(t, h.bc)
			row := barsByChar(after)[f.attackerID]
			if n := h.bc.count(game.MsgTypeBarsUpdated) - count; n != 1 || after.Seq <= before.Seq ||
				len(after.Prices) != 1 || after.Prices["action"] != 14 ||
				len(row.MoveSpeeds) != 0 || !slices.Equal(row.ActionSpeeds, []int{14}) {
				t.Errorf("target got %d updates, prices %v, seq %d -> %d, speeds %v/%v", n, after.Prices, before.Seq, after.Seq, row.ActionSpeeds, row.MoveSpeeds)
			}
			conn, full, _ := reconnectFullState(t, "target", h.blind, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer conn.Close() //nolint:errcheck
			if full.OpenTurn == nil || full.OpenTurn.TurnID != turnID || !full.OpenTurn.ActorHidden ||
				full.OpenTurn.ActionID != uuid.Nil || len(full.Chains) != 0 {
				t.Error("reconnection revealed the hidden action")
			}
			if !reflect.DeepEqual(full.Bars, after) {
				t.Errorf("live prices %v (seq %d), reconnected %v (seq %d)", after.Prices, after.Seq, full.Bars.Prices, full.Bars.Seq)
			}
		})
	}
}

type feintReveals map[uuid.UUID]time.Time

func (r feintReveals) RevealedAt(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]time.Time, error) {
	out := make(map[uuid.UUID]time.Time)
	for _, id := range ids {
		if at, ok := r[id]; ok {
			out[id] = at
		}
	}
	return out, nil
}

// O leitor fica no teste mesmo se o turno inteiro aguarda a revelação do mestre.
func assertFeintHistoryAfterEdit(t *testing.T, f *combatFixture, testID, effect uuid.UUID, hidden bool) {
	t.Helper()
	data := lastClose(t, f)
	if len(data.Chains) != 1 || len(data.Chains[0].FeintChecks) != 1 {
		t.Fatal("teste da finta perdido no fechamento")
	}
	ck := data.Chains[0].FeintChecks[0]
	if ck.ID != testID || ck.ResolvedAt == nil || !skilltest.SeesInHistory(ck, f.bystanderUUID) {
		t.Fatalf("teste ou leitor perdido no fechamento %+v", ck)
	}
	reveals := feintReveals{}
	uc := appmatch.NewGetMatchHistoryUC(&testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*match.Match, error) {
			return &match.Match{UUID: f.matchUUID, MasterUUID: f.masterUUID, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*match.Participant, error) {
			return []*match.Participant{
				{Sheet: csEntity.Summary{UUID: f.attackerID, PlayerUUID: &f.playerUUID}},
				{Sheet: csEntity.Summary{UUID: f.bystanderID, PlayerUUID: &f.bystanderUUID}},
			}, nil
		},
	}, f.roundRepo, historyNoParticipationCheck{}, nil, nil, nil).WithStatusEffectReveals(reveals)
	for _, revealed := range []bool{false, true} {
		if revealed {
			reveals[effect] = data.Turn.GetFinishedAt().Add(time.Second)
		}
		history, err := uc.Get(t.Context(), f.matchUUID, f.bystanderUUID)
		if err != nil {
			t.Fatal(err)
		}
		turns := history.Scenes[0].Rounds[0].Turns
		if hidden && !revealed {
			if len(turns) != 0 {
				t.Error("turno oculto apareceu antes da revelação")
			}
		} else if len(turns) != 1 || turns[0].Action.GetID() != data.Action.GetID() || turns[0].Action.Feint == nil {
			t.Errorf("finta ausente do histórico, revelado=%t", revealed)
		}
	}
}
