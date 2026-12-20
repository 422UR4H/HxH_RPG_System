package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Efeitos de status ao vivo (Task 8): os três comandos do mestre e o status_effects_updated
// projetado por destinatário — a lista de quem vê (statuseffect.Listed) somada à visão
// (névoa): o jogador só recebe os efeitos de um personagem que enxerga; o dono e o mestre
// sempre enxergam. Mesa: o PC (victimID) é do jogador do fixture, o bystander tem o seu, e o
// NPC é do mestre.

// withStatusEffects dá à sala o caso de uso real dos efeitos de status.
var withStatusEffects = withRoomDeps(func(d *game.RoomDeps) {
	d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
})

const (
	statusVictimPieceID = "piece-status-victim"
	statusNPCPieceID    = "piece-status-npc"
)

// statusNPCInSight põe o NPC à vista de todos (nenhuma parede no meio); statusNPCBehindWall o
// põe na metade esquerda do moveBoardWall, longe do bystander (20,4) e das peças do jogador.
var (
	statusNPCInSight    = [2]int{16, 4}
	statusNPCBehindWall = [2]int{4, 4}
)

// seedStatusBoard monta o tabuleiro: atacante (14,4) e vítima (18,4) do jogador, bystander
// (20,4) e o NPC em npcAt; walls separam quem a cena pedir.
func (f *combatFixture) seedStatusBoard(t *testing.T, npcAt [2]int, walls ...mapentity.WallSegment) {
	t.Helper()
	sq := func(c, r int) mapentity.PieceCoord {
		return mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: c, Row: r}}
	}
	pieces := []mapentity.Piece{
		{ID: attackerPieceID, CharacterID: f.attackerID.String(), Coord: sq(14, 4), Visible: true},
		{ID: statusVictimPieceID, CharacterID: f.victimID.String(), Coord: sq(18, 4), Visible: true},
	}
	if f.npcID != uuid.Nil {
		pieces = append(pieces, mapentity.Piece{
			ID: statusNPCPieceID, CharacterID: f.npcID.String(), Coord: sq(npcAt[0], npcAt[1]), Visible: true,
		})
	}
	f.seedHiddenMoveBoard(t, pieces, walls...)
}

func newStatusFixture(t *testing.T, opts ...combatOpt) *combatFixture {
	t.Helper()
	return newCombatFixture(t, append([]combatOpt{withBystander, withNPCTarget, withStatusEffects}, opts...)...)
}

func sendApplyStatus(t *testing.T, conn *websocket.Conn, payload map[string]any) {
	t.Helper()
	sendWS(t, conn, string(game.MsgTypeApplyStatusEffect), payload)
}

// statusUpdates devolve, em ordem, todo status_effects_updated que o coletor recebeu.
func statusUpdates(t *testing.T, c *collector) []game.StatusEffectsUpdatedPayload {
	t.Helper()
	var out []game.StatusEffectsUpdatedPayload
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeStatusEffectsUpdated {
			continue
		}
		var p game.StatusEffectsUpdatedPayload
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal status_effects_updated: %v", err)
		}
		out = append(out, p)
	}
	return out
}

func lastStatusUpdate(t *testing.T, c *collector) game.StatusEffectsUpdatedPayload {
	t.Helper()
	all := statusUpdates(t, c)
	if len(all) == 0 {
		t.Fatal("no status_effects_updated arrived")
	}
	return all[len(all)-1]
}

// awaitStatusCount espera n status_effects_updated no coletor.
func awaitStatusCount(t *testing.T, who string, c *collector, n int) {
	t.Helper()
	if !awaitCount(c, game.MsgTypeStatusEffectsUpdated, n, 2*time.Second) {
		t.Fatalf("%s: got %d status_effects_updated, want %d", who, c.count(game.MsgTypeStatusEffectsUpdated), n)
	}
}

// assertStatusCount confere a contagem exata depois de uma barreira.
func assertStatusCount(t *testing.T, who string, c *collector, n int) {
	t.Helper()
	if got := c.count(game.MsgTypeStatusEffectsUpdated); got != n {
		t.Fatalf("%s: got %d status_effects_updated, want %d", who, got, n)
	}
}

func kindsOf(list []game.StatusEffectPayload) []string {
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.Kind)
	}
	return out
}

func assertKinds(t *testing.T, who string, list []game.StatusEffectPayload, want ...string) {
	t.Helper()
	got := kindsOf(list)
	if len(got) != len(want) {
		t.Fatalf("%s: kinds = %v, want %v", who, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: kinds = %v, want %v", who, got, want)
		}
	}
}

func TestStatusEffects_ApplyPublic(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)
	awaitStatusCount(t, "owner", pc, 1)
	awaitStatusCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 1)
	assertStatusCount(t, "owner", pc, 1)
	assertStatusCount(t, "bystander", bc, 1)

	m := lastStatusUpdate(t, mc)
	if m.CharacterID != f.victimID {
		t.Fatalf("master: characterId = %s, want the victim", m.CharacterID)
	}
	assertKinds(t, "master", m.StatusEffects, "prone")
	e := m.StatusEffects[0]
	if e.Visibility == nil || e.Visibility.Mode != "default" {
		t.Fatalf("master: visibility = %+v, want mode default", e.Visibility)
	}
	if e.Public == nil || !*e.Public {
		t.Fatalf("master: public = %v, want true", e.Public)
	}
	if e.ID == uuid.Nil || e.AppliedAt.IsZero() {
		t.Fatalf("master: id/appliedAt missing: %+v", e)
	}
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		p := lastStatusUpdate(t, c)
		assertKinds(t, who, p.StatusEffects, "prone")
		if p.StatusEffects[0].Visibility != nil || p.StatusEffects[0].Public != nil {
			t.Fatalf("%s: a player got the viewer list: %+v", who, p.StatusEffects[0])
		}
	}
}

func TestStatusEffects_ApplyHiddenOnPC(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "poisoned"})
	awaitStatusCount(t, "master", mc, 1)
	awaitStatusCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "bystander", bc, 0)

	m := lastStatusUpdate(t, mc).StatusEffects
	assertKinds(t, "master", m, "poisoned")
	// A intensidade padrão é 10 (fase 3).
	if m[0].Params.Intensity == nil || *m[0].Params.Intensity != 10 {
		t.Fatalf("master: intensity = %v, want 10", m[0].Params.Intensity)
	}
	if m[0].Public == nil || *m[0].Public {
		t.Fatalf("master: public = %v, want false", m[0].Public)
	}
	assertKinds(t, "owner", lastStatusUpdate(t, pc).StatusEffects, "poisoned")
	if !lastStatusUpdate(t, pc).StatusEffects[0].OnlyYou || m[0].OnlyYou {
		t.Fatal("only the owner should see the exclusive hint")
	}
}

func TestStatusEffects_ApplyHiddenOnNPC(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "poisoned"})
	awaitStatusCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "player", pc, 0)
	assertStatusCount(t, "bystander", bc, 0)
}

func TestStatusEffects_VisibilityChange(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "poisoned"})
	awaitStatusCount(t, "master", mc, 1)
	awaitStatusCount(t, "owner", pc, 1)
	chatBarrier(t, master, mc, pc, bc)
	id := lastStatusUpdate(t, mc).StatusEffects[0].ID

	// Escondido → público: o bystander passa a vê-lo; o dono perde o aviso de exclusividade.
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{
		"statusEffectId": id, "visibility": map[string]any{"mode": "public"},
	})
	awaitStatusCount(t, "master", mc, 2)
	awaitStatusCount(t, "bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "owner", pc, 2)
	if lastStatusUpdate(t, pc).StatusEffects[0].OnlyYou {
		t.Fatal("public effect still shown as exclusive")
	}
	assertKinds(t, "bystander", lastStatusUpdate(t, bc).StatusEffects, "poisoned")
	if v := lastStatusUpdate(t, mc).StatusEffects[0].Visibility; v == nil || v.Mode != "public" {
		t.Fatalf("master: visibility = %+v, want public", v)
	}

	// Público → só o mestre: dono e bystander recebem a lista vazia.
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{
		"statusEffectId": id, "visibility": map[string]any{"mode": "players", "playerIds": []string{}},
	})
	awaitStatusCount(t, "master", mc, 3)
	awaitStatusCount(t, "owner", pc, 3)
	awaitStatusCount(t, "bystander", bc, 2)
	for who, c := range map[string]*collector{"owner": pc, "bystander": bc} {
		p := lastStatusUpdate(t, c)
		if p.StatusEffects == nil || len(p.StatusEffects) != 0 {
			t.Fatalf("%s: statusEffects = %v, want []", who, p.StatusEffects)
		}
	}
	if v := lastStatusUpdate(t, mc).StatusEffects[0].Visibility; v == nil || v.Mode != "players" || len(v.PlayerIDs) != 0 {
		t.Fatalf("master: visibility = %+v, want players []", v)
	}

	// Só o apelido: ninguém além do mestre o vê.
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": id, "alias": "Peçonha"})
	awaitStatusCount(t, "master", mc, 4)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "owner", pc, 3)
	assertStatusCount(t, "bystander", bc, 2)
	if a := lastStatusUpdate(t, mc).StatusEffects[0].Alias; a != "Peçonha" {
		t.Fatalf("master: alias = %q", a)
	}
}

func TestStatusEffects_PublicNeedsSight(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 1)
	assertStatusCount(t, "bystander", bc, 0)
	assertStatusCount(t, "player", pc, 0)
}

// connectNoBoard liga a mesa sem tabuleiro: espera o match_full_state de cada um, em vez do
// map_full_state que connectTable espera.
func (f *combatFixture) connectNoBoard(t *testing.T) (master, player, blind *websocket.Conn, mc, pc, bc *collector) {
	t.Helper()
	master, player = f.connect(t)
	blind = connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	readMessage(t, blind) // room_state
	mc, pc, bc = collectFrom(master), collectFrom(player), collectFrom(blind)
	for name, c := range map[string]*collector{"master": mc, "player": pc, "bystander": bc} {
		if !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
			t.Fatalf("the %s never got match_full_state", name)
		}
	}
	return master, player, blind, mc, pc, bc
}

func TestStatusEffects_NoBoardEveryoneSees(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)
	awaitStatusCount(t, "bystander", bc, 1)
	awaitStatusCount(t, "player", pc, 1)
	assertKinds(t, "bystander", lastStatusUpdate(t, bc).StatusEffects, "prone")
}

func TestStatusEffects_Remove(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)
	awaitStatusCount(t, "owner", pc, 1)
	awaitStatusCount(t, "bystander", bc, 1)
	id := lastStatusUpdate(t, mc).StatusEffects[0].ID

	sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": id})
	for who, c := range map[string]*collector{"master": mc, "owner": pc, "bystander": bc} {
		awaitStatusCount(t, who, c, 2)
		p := lastStatusUpdate(t, c)
		if p.CharacterID != f.victimID || p.StatusEffects == nil || len(p.StatusEffects) != 0 {
			t.Fatalf("%s: got %+v, want the victim with []", who, p)
		}
	}
}

func TestStatusEffects_MultiTargetAllOrNothing(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, 1)

	// O atacante não tem; a vítima já tem: nada muda para nenhum dos dois.
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String(), f.victimID.String()}, "kind": "prone",
	})
	if ep := awaitErrorWithCode(t, mc, "status_effect_exists", 2*time.Second); ep.Message == "" {
		t.Fatal("status_effect_exists with no message")
	} else if len(ep.CharacterIDs) != 1 || ep.CharacterIDs[0] != f.victimID {
		t.Fatalf("characterIds = %v, want [victim]", ep.CharacterIDs)
	}
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 1)

	// Com os dois livres, os dois recebem.
	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String(), f.npcID.String()}, "kind": "airborne",
	})
	awaitStatusCount(t, "master", mc, 3)
	got := map[uuid.UUID]bool{}
	for _, u := range statusUpdates(t, mc)[1:] {
		got[u.CharacterID] = true
	}
	if !got[f.attackerID] || !got[f.npcID] {
		t.Fatalf("master updates = %v, want attacker and npc", got)
	}
}

func TestStatusEffects_Refusals(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, player, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone"})
	awaitErrorWithCode(t, pc, "forbidden", 2*time.Second)

	tests := []struct {
		name    string
		msgType game.MessageType
		payload map[string]any
		code    string
	}{
		{"unknown kind", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "flying"}, "status_effect_invalid"},
		{"param foreign to the kind", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone", "params": map[string]any{"points": 2}},
			"status_effect_invalid"},
		{"unknown character", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{uuid.New().String()}, "kind": "prone"}, "unknown_character"},
		{"empty character ids", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{}, "kind": "prone"}, "invalid_payload"},
		{"repeated character ids", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String(), f.victimID.String()}, "kind": "prone"}, "invalid_payload"},
		{"unknown sense", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "sense", "sense": "sixth",
				"params": map[string]any{"level": "impaired"}}, "invalid_payload"},
		{"unknown visibility mode", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone",
				"visibility": map[string]any{"mode": "some"}}, "invalid_payload"},
		{"audience player outside the match", game.MsgTypeApplyStatusEffect,
			map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "prone",
				"visibility": map[string]any{"mode": "players", "playerIds": []string{uuid.New().String()}}}, "status_effect_invalid"},
		{"edit unknown id", game.MsgTypeEditStatusEffect,
			map[string]any{"statusEffectId": uuid.New().String(), "alias": "x"}, "status_effect_not_found"},
		{"remove unknown id", game.MsgTypeRemoveStatusEffect,
			map[string]any{"statusEffectId": uuid.New().String()}, "status_effect_not_found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := mc.count(game.MsgTypeError)
			sendWS(t, master, string(tt.msgType), tt.payload)
			if !awaitCount(mc, game.MsgTypeError, before+1, 2*time.Second) {
				t.Fatal("no error arrived")
			}
			if got := lastError(t, mc); got.Code != tt.code {
				t.Fatalf("code = %q (%s), want %q", got.Code, got.Message, tt.code)
			}
		})
	}
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 0)

	t.Run("lobby", func(t *testing.T) {
		lf := newStatusFixture(t, inLobby)
		lm := connectWS(t, lf.server.URL, lf.masterUUID, lf.matchUUID)
		defer lm.Close()   //nolint:errcheck
		readMessage(t, lm) // room_state
		lc := collectFrom(lm)
		sendApplyStatus(t, lm, map[string]any{"characterIds": []string{lf.victimID.String()}, "kind": "prone"})
		awaitErrorWithCode(t, lc, "match_not_started", 2*time.Second)
	})
}

// reconnectFullState fecha a conexão de who, liga de novo e devolve o statusEffects do
// match_full_state que a nova conexão recebe.
func (f *combatFixture) reconnectFullState(t *testing.T, old *websocket.Conn, who uuid.UUID) map[uuid.UUID][]game.StatusEffectPayload {
	t.Helper()
	_ = old.Close()
	conn := connectWS(t, f.server.URL, who, f.matchUUID)
	t.Cleanup(func() { _ = conn.Close() })
	c := collectFrom(conn)
	if !c.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("no match_full_state on reconnect")
	}
	var p game.MatchFullStatePayload
	if err := json.Unmarshal(findMessage(t, c.snapshotMessages(), game.MsgTypeMatchFullState).Payload, &p); err != nil {
		t.Fatalf("unmarshal match_full_state: %v", err)
	}
	return p.StatusEffects
}

func TestStatusEffects_Reconnect(t *testing.T) {
	for _, tc := range []struct {
		name    string
		npcAt   [2]int
		walls   []mapentity.WallSegment
		inSight bool
	}{
		{"npc in sight", statusNPCInSight, nil, true},
		{"npc out of sight", statusNPCBehindWall, []mapentity.WallSegment{moveBoardWall}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStatusFixture(t)
			f.seedStatusBoard(t, tc.npcAt, tc.walls...)
			master, player, blind, mc, _, _ := f.connectTable(t)

			sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "prone"})
			sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.npcID.String()}, "kind": "poisoned"})
			sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "poisoned"})
			awaitStatusCount(t, "master", mc, 3)

			// bystander: só o público do NPC, e só se o vê.
			got := f.reconnectFullState(t, blind, f.bystanderUUID)
			if tc.inSight {
				if len(got) != 1 {
					t.Fatalf("bystander: statusEffects = %v, want only the npc", got)
				}
				assertKinds(t, "bystander npc", got[f.npcID], "prone")
				if got[f.npcID][0].Visibility != nil || got[f.npcID][0].Public != nil {
					t.Fatal("bystander: got the viewer list")
				}
			} else if len(got) != 0 {
				t.Fatalf("bystander: statusEffects = %v, want none", got)
			}

			// dono: o público do NPC (se o vê) e o escondido do próprio PC.
			got = f.reconnectFullState(t, player, f.playerUUID)
			assertKinds(t, "owner victim", got[f.victimID], "poisoned")
			if tc.inSight {
				if len(got) != 2 {
					t.Fatalf("owner: statusEffects = %v, want npc + victim", got)
				}
				assertKinds(t, "owner npc", got[f.npcID], "prone")
			} else if len(got) != 1 {
				t.Fatalf("owner: statusEffects = %v, want only the victim", got)
			}

			// mestre: tudo, com a lista de quem vê.
			got = f.reconnectFullState(t, master, f.masterUUID)
			if len(got) != 2 {
				t.Fatalf("master: statusEffects = %v, want npc + victim", got)
			}
			assertKinds(t, "master npc", got[f.npcID], "prone", "poisoned")
			assertKinds(t, "master victim", got[f.victimID], "poisoned")
			for _, list := range got {
				for _, e := range list {
					if e.Visibility == nil || e.Public == nil {
						t.Fatalf("master: %s with no visibility/public", e.Kind)
					}
				}
			}
		})
	}
}

// ─── quando a gravação acontece (Task 9) ────────────────────────────────────

// fakeStatusEffectStore é o character_status_effects do teste: guarda cada Write que deu
// certo (writes), conta toda tentativa (attempts), falha enquanto fail estiver posto e serve
// ListBySheets a partir de effects (ou falha com listErr).
type fakeStatusEffectStore struct {
	beforeBarWrite func()
	mu             sync.Mutex
	writes         [][]statuseffect.Write
	attempts       int
	// tried é cada chamada a Write, a que falhou inclusive, na ordem.
	tried [][]statuseffect.Write
	// bars são as barras que cada Write que deu certo levou junto (paralelo a writes).
	bars    [][]appmatch.SheetStatusBars
	fail    error
	effects map[uuid.UUID][]statuseffect.Effect
	listErr error
	lists   [][]uuid.UUID
}

func (s *fakeStatusEffectStore) Write(_ context.Context, ops []statuseffect.Write, bars []appmatch.SheetStatusBars) error {
	if len(bars) > 0 && s.beforeBarWrite != nil {
		s.beforeBarWrite()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.attempts++
	s.tried = append(s.tried, append([]statuseffect.Write(nil), ops...))
	if s.fail != nil {
		return s.fail
	}
	s.writes = append(s.writes, append([]statuseffect.Write(nil), ops...))
	s.bars = append(s.bars, append([]appmatch.SheetStatusBars(nil), bars...))
	return nil
}

func (s *fakeStatusEffectStore) barWrites() [][]appmatch.SheetStatusBars {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]appmatch.SheetStatusBars(nil), s.bars...)
}

func (s *fakeStatusEffectStore) ListBySheets(_ context.Context, ids []uuid.UUID) (map[uuid.UUID][]statuseffect.Effect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists = append(s.lists, append([]uuid.UUID(nil), ids...))
	if s.listErr != nil {
		return nil, s.listErr
	}
	out := map[uuid.UUID][]statuseffect.Effect{}
	for _, id := range ids {
		if es, ok := s.effects[id]; ok {
			out[id] = append([]statuseffect.Effect(nil), es...)
		}
	}
	return out, nil
}

func (s *fakeStatusEffectStore) setFail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

func (s *fakeStatusEffectStore) snapshot() (writes [][]statuseffect.Write, attempts int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]statuseffect.Write(nil), s.writes...), s.attempts
}

func (s *fakeStatusEffectStore) triedWrites() [][]statuseffect.Write {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]statuseffect.Write(nil), s.tried...)
}

func (s *fakeStatusEffectStore) listCalls() [][]uuid.UUID {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]uuid.UUID(nil), s.lists...)
}

// withStatusEffectStore dá à sala o caso de uso real e store como repositório.
func withStatusEffectStore(store *fakeStatusEffectStore) combatOpt {
	return withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.StatusEffectRepo = store
	})
}

// opsOn resume as gravações como "personagem:tipo" (ou "-personagem:tipo" numa remoção), em ordem.
func opsOn(ops []statuseffect.Write) []string {
	out := make([]string, 0, len(ops))
	for _, op := range ops {
		s := op.Effect.CharacterID.String() + ":" + string(op.Effect.Kind)
		if op.Delete {
			s = "-" + s
		}
		out = append(out, s)
	}
	return out
}

func assertOps(t *testing.T, who string, got []statuseffect.Write, want ...string) {
	t.Helper()
	g := opsOn(got)
	if len(g) != len(want) {
		t.Fatalf("%s: ops = %v, want %v", who, g, want)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Fatalf("%s: ops = %v, want %v", who, g, want)
		}
	}
}

func op(char uuid.UUID, kind string) string { return char.String() + ":" + kind }

// applyProneAndWait aplica prone em char e espera o status_effects_updated do mestre — a
// gravação fora de turno acontece antes dele, então ele serve de barreira.
func applyProneAndWait(t *testing.T, master *websocket.Conn, mc *collector, char uuid.UUID) game.StatusEffectsUpdatedPayload {
	t.Helper()
	before := mc.count(game.MsgTypeStatusEffectsUpdated)
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{char.String()}, "kind": "prone"})
	awaitStatusCount(t, "master", mc, before+1)
	return lastStatusUpdate(t, mc)
}

// closeTurnAndWait fecha o turno aberto; o PersistTurnClose roda antes do turn_closed.
func closeTurnAndWait(t *testing.T, master *websocket.Conn, mc *collector) {
	t.Helper()
	sendWS(t, master, string(game.MsgTypeCloseTurn), game.CloseTurnPayload{Confirm: true})
	if !mc.await(game.MsgTypeTurnClosed, 3*time.Second) {
		t.Fatal("the turn never closed")
	}
}

func lastCloseStatusOps(t *testing.T, f *combatFixture) []statuseffect.Write {
	t.Helper()
	closes := f.roundRepo.closeData()
	if len(closes) == 0 {
		t.Fatal("no PersistTurnClose succeeded")
	}
	return closes[len(closes)-1].StatusEffects
}

func TestStatusEffects_WritesOutsideATurnAtOnce(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	applyProneAndWait(t, master, mc, f.victimID)
	writes, _ := store.snapshot()
	if len(writes) != 1 {
		t.Fatalf("store got %d write(s), want 1 — outside a turn the change is written at once", len(writes))
	}
	assertOps(t, "write", writes[0], op(f.victimID, "prone"))
}

func TestStatusEffects_InsideATurnWaitsForTheClose(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	turnID := f.openAttackTurn(t, master, player, mc)

	applied := applyProneAndWait(t, master, mc, f.bystanderID)
	applyProneAndWait(t, master, mc, f.npcID)
	before := mc.count(game.MsgTypeStatusEffectsUpdated)
	sendWS(t, master, string(game.MsgTypeRemoveStatusEffect), map[string]any{"statusEffectId": applied.StatusEffects[0].ID})
	awaitStatusCount(t, "master", mc, before+1)
	if writes, attempts := store.snapshot(); len(writes) != 0 || attempts != 0 {
		t.Fatalf("store got %d write(s) (%d attempt(s)) with the turn open, want none", len(writes), attempts)
	}

	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	// O prone do terceiro foi aplicado e removido no mesmo turno: a remoção desfaz a aplicação
	// (Task 15b) e nada dele é gravado.
	assertOps(t, "close", lastCloseStatusOps(t, f), op(f.npcID, "prone"))
	if writes, attempts := store.snapshot(); len(writes) != 0 || attempts != 0 {
		t.Fatalf("store got %d write(s) (%d attempt(s)), want none — the turn's changes ride its close", len(writes), attempts)
	}
}

func TestStatusEffects_AFailedOutOfTurnWriteIsRetriedWithTheNextOne(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	store.setFail(errors.New("connection reset"))
	applyProneAndWait(t, master, mc, f.victimID)
	if writes, attempts := store.snapshot(); len(writes) != 0 || attempts != 1 {
		t.Fatalf("writes=%d attempts=%d, want one failed attempt", len(writes), attempts)
	}
	store.setFail(nil)
	applyProneAndWait(t, master, mc, f.bystanderID)
	applyProneAndWait(t, master, mc, f.npcID)

	writes, _ := store.snapshot()
	if len(writes) != 2 {
		t.Fatalf("store got %d write(s), want 2", len(writes))
	}
	assertOps(t, "retry", writes[0], op(f.victimID, "prone"), op(f.bystanderID, "prone"))
	assertOps(t, "after the retry", writes[1], op(f.npcID, "prone"))
}

func TestStatusEffects_AFailedCloseKeepsTheTurnsStatusWritesForTheNextWrite(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	f.openAttackTurn(t, master, player, mc)
	f.roundRepo.setFailPersist(errors.New("transaction rolled back"))

	applyProneAndWait(t, master, mc, f.bystanderID)
	closeTurnAndWait(t, master, mc)
	f.roundRepo.setFailPersist(nil)
	if writes, attempts := store.snapshot(); len(writes) != 0 || attempts != 0 {
		t.Fatalf("store got %d write(s) (%d attempt(s)) before the next write, want none", len(writes), attempts)
	}

	applyProneAndWait(t, master, mc, f.npcID)
	writes, _ := store.snapshot()
	if len(writes) != 1 {
		t.Fatalf("store got %d write(s), want 1", len(writes))
	}
	assertOps(t, "next write", writes[0], op(f.bystanderID, "prone"), op(f.npcID, "prone"))
}

func TestStatusEffects_UnwrittenWritesRideTheNextCloseFirst(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	store.setFail(errors.New("connection reset"))
	applyProneAndWait(t, master, mc, f.victimID)
	store.setFail(nil)

	turnID := f.openAttackTurn(t, master, player, mc)
	applyProneAndWait(t, master, mc, f.bystanderID)
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	assertOps(t, "close", lastCloseStatusOps(t, f), op(f.victimID, "prone"), op(f.bystanderID, "prone"))

	applyProneAndWait(t, master, mc, f.npcID)
	writes, attempts := store.snapshot()
	if len(writes) != 1 || attempts != 2 {
		t.Fatalf("writes=%d attempts=%d, want 1 write after the failed attempt", len(writes), attempts)
	}
	assertOps(t, "after the close", writes[0], op(f.npcID, "prone"))
}

func TestStatusEffects_LiveNPCArrivesWithItsEffects(t *testing.T) {
	npcID := uuid.New()
	stored := statuseffect.Effect{
		ID: uuid.New(), CharacterID: npcID, Kind: statuseffect.KindProne,
		AppliedAt: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
	}

	t.Run("its stored effects reach the master", func(t *testing.T) {
		store := &fakeStatusEffectStore{effects: map[uuid.UUID][]statuseffect.Effect{npcID: {stored}}}
		uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
		f := newCombatFixture(t, withAddLiveNPC(uc), withStatusEffectStore(store))
		master, player := f.connect(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		mc := collectFrom(master)

		sendAddNPC(t, master, npcID)
		if got := awaitVitals(t, mc, 1); got.CharacterID != npcID || got.Vitals.HP == nil {
			t.Fatalf("NPC vitals: %+v", got)
		}
		awaitStatusCount(t, "master", mc, 1)
		got := lastStatusUpdate(t, mc)
		if got.CharacterID != npcID {
			t.Fatalf("status_effects_updated for %s, want the NPC %s", got.CharacterID, npcID)
		}
		assertKinds(t, "master", got.StatusEffects, "prone")
		if got.StatusEffects[0].ID != stored.ID {
			t.Fatalf("effect id = %s, want the stored %s", got.StatusEffects[0].ID, stored.ID)
		}
		calls := store.listCalls()
		if len(calls) != 1 || len(calls[0]) != 1 || calls[0][0] != npcID {
			t.Fatalf("ListBySheets calls = %v, want one for [%s]", calls, npcID)
		}
		if ids := npcAddedIDs(t, mc); len(ids) != 1 || ids[0] != npcID {
			t.Fatalf("npc_added = %v, want [%s]", ids, npcID)
		}
		// Carregar os efeitos de quem chega não é uma mudança: nenhum evento, nenhuma gravação.
		if writes, attempts := store.snapshot(); len(writes) != 0 || attempts != 0 {
			t.Fatalf("store got %d write(s) (%d attempt(s)) for loaded effects, want none", len(writes), attempts)
		}
	})

	t.Run("a failed read refuses the add_npc to the master only", func(t *testing.T) {
		store := &fakeStatusEffectStore{listErr: errors.New("connection reset")}
		uc := &recordingAddLiveNPC{sheet: newCombatSheet(t)}
		f := newCombatFixture(t, withAddLiveNPC(uc), withStatusEffectStore(store))
		master, player := f.connect(t)
		defer master.Close() //nolint:errcheck
		defer player.Close() //nolint:errcheck
		mc := collectFrom(master)
		pc := collectFrom(player)

		sendAddNPC(t, master, npcID)
		if !mc.await(game.MsgTypeError, 2*time.Second) {
			t.Fatal("the master never got an error")
		}
		chatBarrier(t, master, mc, pc)
		if n := mc.count(game.MsgTypeNPCAdded); n != 0 {
			t.Fatalf("master got %d npc_added, want none — the NPC must not join", n)
		}
		if codes := errorCodes(t, mc); len(codes) != 1 || codes[0] != "game_error" {
			t.Fatalf("master error codes = %v, want [game_error]", codes)
		}
		if n := pc.count(game.MsgTypeError); n != 0 {
			t.Fatalf("player got %d errors, want none", n)
		}
		assertNoCards(t, "player", pc)
	})
}

func TestStatusEffects_NoRepoNoAccumulation(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffects)
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	applyProneAndWait(t, master, mc, f.victimID)
	turnID := f.openAttackTurn(t, master, player, mc)
	applyProneAndWait(t, master, mc, f.bystanderID)
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	assertOps(t, "close", lastCloseStatusOps(t, f), op(f.bystanderID, "prone"))
}

// Uma gravação fora de turno que falhou vai na transação do fim da partida: o fim é a última
// escrita da partida.
func TestStatusEffects_AFailedOutOfTurnWriteRidesTheMatchEnd(t *testing.T) {
	store := &fakeStatusEffectStore{}
	now := &fakeNow{t: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)}
	ends := &fakeMatchEndRepo{}
	f := newCombatFixture(t, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.StatusEffectRepo = store
		d.ClockUC = appmatch.NewClockCommandsUC(fakeMatchGetter{storyStart: time.Date(1999, 4, 1, 0, 0, 0, 0, time.UTC)})
		d.ClockRepo = &fakeClockRepo{}
		d.Now = now.Now
		d.MatchEndRepo = ends
	}))
	f.session.SetClock(clock.NewAt(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)))
	master, player := f.connect(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	mc := collectFrom(master)
	if !mc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("the master never got match_full_state")
	}

	store.setFail(errors.New("connection reset"))
	applyProneAndWait(t, master, mc, f.victimID)

	sendWS(t, master, string(game.MsgTypeEndMatch), map[string]any{"storyAt": "2000-01-01T05:00:00"})
	awaitMatchEnded(t, mc)
	ws := ends.writes()
	if len(ws) != 1 {
		t.Fatalf("PersistMatchEnd calls = %d, want 1", len(ws))
	}
	assertOps(t, "match end", ws[0].StatusEffects, op(f.victimID, "prone"))
	if writes, _ := store.snapshot(); len(writes) != 0 {
		t.Fatalf("store got %d write(s), want none — the pending write rides the match end", len(writes))
	}
}

func TestStatusEffectEditWithoutPointsLeavesUndefined(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{"characterIds": []string{f.victimID.String()}, "kind": "stunned"})
	awaitStatusCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	first := lastStatusUpdate(t, mc).StatusEffects[0]
	if first.Params.Points != nil {
		t.Fatalf("applied without points: points = %d, want absent", *first.Params.Points)
	}

	// params {} sobre um efeito sem pontos é aceito (nada muda, logo nada é difundido).
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": first.ID, "params": map[string]any{}})
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": first.ID, "params": map[string]any{"points": 2}})
	awaitStatusCount(t, "master", mc, 2)
	if p := lastStatusUpdate(t, mc).StatusEffects[0].Params.Points; p == nil || *p != 2 {
		t.Fatalf("edit with points 2: points = %v, want 2", p)
	}

	// Um edit que omite points volta a deixá-los não definidos.
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": first.ID, "params": map[string]any{}})
	awaitStatusCount(t, "master", mc, 3)
	if p := lastStatusUpdate(t, mc).StatusEffects[0].Params.Points; p != nil {
		t.Fatalf("edit with empty params: points = %d, want absent", *p)
	}
	if got := mc.count(game.MsgTypeError); got != 0 {
		t.Fatalf("master got %d error messages, want 0", got)
	}
}

func TestApplyStatusEffectOwnerVisibility(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String(), f.bystanderID.String(), f.npcID.String()},
		"kind":         "prone",
		"visibility":   map[string]any{"mode": "owner"},
	})
	awaitStatusCount(t, "master", mc, 3)
	awaitStatusCount(t, "owner of the victim", pc, 1)
	awaitStatusCount(t, "owner of the bystander", bc, 1)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "owner of the victim", pc, 1)
	assertStatusCount(t, "owner of the bystander", bc, 1)

	if u := lastStatusUpdate(t, pc); u.CharacterID != f.victimID {
		t.Fatalf("player received the list of %s, want the victim's", u.CharacterID)
	}
	if u := lastStatusUpdate(t, bc); u.CharacterID != f.bystanderID {
		t.Fatalf("bystander received the list of %s, want their own", u.CharacterID)
	}
	assertKinds(t, "victim owner", lastStatusUpdate(t, pc).StatusEffects, "prone")
	assertKinds(t, "bystander owner", lastStatusUpdate(t, bc).StatusEffects, "prone")

	seen := map[uuid.UUID]game.StatusEffectsUpdatedPayload{}
	for _, u := range statusUpdates(t, mc) {
		seen[u.CharacterID] = u
	}
	for _, id := range []uuid.UUID{f.victimID, f.bystanderID, f.npcID} {
		u, ok := seen[id]
		if !ok || len(u.StatusEffects) != 1 {
			t.Fatalf("master: no list with the effect for %s", id)
		}
		ef := u.StatusEffects[0]
		if ef.Visibility == nil || ef.Visibility.Mode != "owner" || len(ef.Visibility.PlayerIDs) != 0 {
			t.Fatalf("master: visibility = %+v, want mode owner", ef.Visibility)
		}
		if ef.Public == nil || *ef.Public {
			t.Fatalf("master: public = %v, want false", ef.Public)
		}
	}

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()},
		"kind":         "airborne",
		"visibility":   map[string]any{"mode": "owner", "playerIds": []string{f.playerUUID.String()}},
	})
	awaitErrorWithCode(t, mc, "invalid_payload", 2*time.Second)
}

// status_effect_exists names, in batch order, every character that already has the effect;
// any other error carries no characterIds key at all.
func TestStatusEffects_ExistsNamesCharactersOnTheWire(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCInSight)
	master, player, blind, mc, pc, bc := f.connectTable(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String(), f.victimID.String()},
		"kind":         "paralyzed", "params": map[string]any{"points": 2},
	})
	awaitStatusCount(t, "master", mc, 2)

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.attackerID.String(), f.npcID.String(), f.victimID.String()},
		"kind":         "paralyzed", "params": map[string]any{"points": 2},
	})
	awaitErrorWithCode(t, mc, "status_effect_exists", 2*time.Second)
	var raw map[string]any
	for _, m := range mc.snapshotMessages() {
		if m.Type != game.MsgTypeError {
			continue
		}
		if err := json.Unmarshal(m.Payload, &raw); err != nil {
			t.Fatal(err)
		}
	}
	if raw["code"] != "status_effect_exists" || raw["message"] != "O personagem já está paralisado." {
		t.Fatalf("payload = %v", raw)
	}
	ids, _ := raw["characterIds"].([]any)
	if len(ids) != 2 || ids[0] != f.attackerID.String() || ids[1] != f.victimID.String() {
		t.Fatalf("characterIds = %v, want [attacker victim]", ids)
	}

	// Outro erro: sem a chave.
	sendApplyStatus(t, master, map[string]any{"characterIds": []string{uuid.NewString()}, "kind": "prone"})
	awaitErrorWithCode(t, mc, "unknown_character", 2*time.Second)
	chatBarrier(t, master, mc, pc, bc)
	for _, m := range mc.snapshotMessages() {
		if m.Type != game.MsgTypeError {
			continue
		}
		var q map[string]any
		_ = json.Unmarshal(m.Payload, &q)
		if _, has := q["characterIds"]; has && q["code"] != "status_effect_exists" {
			t.Errorf("error %v must not carry characterIds", q["code"])
		}
	}
}

// ─── fase 3: Preso, níveis e "traz junto" ───────────────────────────────────

// restrainedOf é o Preso da lista (falha se não há).
func restrainedOf(t *testing.T, who string, list []game.StatusEffectPayload) game.StatusEffectPayload {
	t.Helper()
	for _, e := range list {
		if e.Kind == "restrained" {
			return e
		}
	}
	t.Fatalf("%s: no restrained in %v", who, kindsOf(list))
	return game.StatusEffectPayload{}
}

// rawRestrainedParams é o params cru do Preso no último status_effects_updated de c.
func rawRestrainedParams(t *testing.T, who string, c *collector) map[string]json.RawMessage {
	t.Helper()
	raw := rawLast(t, who, c, game.MsgTypeStatusEffectsUpdated)
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(raw["statusEffects"], &list); err != nil {
		t.Fatalf("%s: statusEffects = %s (%v)", who, raw["statusEffects"], err)
	}
	for _, e := range list {
		if string(e["kind"]) == `"restrained"` {
			var p map[string]json.RawMessage
			if err := json.Unmarshal(e["params"], &p); err != nil {
				t.Fatalf("%s: params = %s (%v)", who, e["params"], err)
			}
			return p
		}
	}
	t.Fatalf("%s: no restrained in %s", who, raw["statusEffects"])
	return nil
}

func TestApplyRestrainedThingRolledDifficulty(t *testing.T) {
	f := newStatusFixture(t)
	f.setRollSource(faceSource(7))
	master, player, blind, mc, _, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	got := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "restrained",
		"params": map[string]any{"difficulty": map[string]any{"dice": []int{10, 10}}},
	})
	e := restrainedOf(t, "master", got.StatusEffects)
	d := e.Params.Difficulty
	if d == nil || d.Value == nil || *d.Value != 14 || len(d.Rolled) != 2 || d.Rolled[0] != 7 || d.Rolled[1] != 7 ||
		len(d.Dice) != 2 || d.Dice[0] != 10 {
		t.Fatalf("master: difficulty = %+v, want value 14 rolled [7 7] dice [10 10]", d)
	}
	if e.Params.By != "thing" || e.Params.DifficultyDisplayMode != "afterRoll" {
		t.Fatalf("master: by = %q, mode = %q, want thing/afterRoll", e.Params.By, e.Params.DifficultyDisplayMode)
	}

	before := mc.count(game.MsgTypeStatusEffectsUpdated)
	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{
		"statusEffectId": e.ID, "params": map[string]any{"difficulty": map[string]any{"value": 18}},
	})
	awaitStatusCount(t, "master", mc, before+1)
	d = restrainedOf(t, "master", lastStatusUpdate(t, mc).StatusEffects).Params.Difficulty
	if d == nil || d.Value == nil || *d.Value != 18 || len(d.Dice) != 0 || len(d.Rolled) != 0 {
		t.Fatalf("master after edit {value: 18}: difficulty = %+v", d)
	}

	sendWS(t, master, string(game.MsgTypeEditStatusEffect), map[string]any{"statusEffectId": e.ID, "params": map[string]any{}})
	awaitStatusCount(t, "master", mc, before+2)
	if d := restrainedOf(t, "master", lastStatusUpdate(t, mc).StatusEffects).Params.Difficulty; d != nil {
		t.Fatalf("master after edit without difficulty: difficulty = %+v, want absent", d)
	}
	if n := mc.count(game.MsgTypeError); n != 0 {
		t.Fatalf("master got %d error(s): %+v", n, lastError(t, mc))
	}
}

func TestRestrainedDifficultyPlayerCut(t *testing.T) {
	for _, mode := range []string{"explicit", "afterRoll", "hidden"} {
		t.Run(mode, func(t *testing.T) {
			f := newStatusFixture(t)
			f.setRollSource(faceSource(4))
			master, player, blind, mc, pc, bc := f.connectNoBoard(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			defer blind.Close()  //nolint:errcheck

			before := pc.count(game.MsgTypeStatusEffectsUpdated)
			applyAndWait(t, master, mc, map[string]any{
				"characterIds": []string{f.victimID.String()}, "kind": "restrained",
				"params": map[string]any{
					"difficulty": map[string]any{"dice": []int{6, 6}}, "difficultyDisplayMode": mode,
				},
				"visibility": map[string]any{"mode": "public"},
			})
			awaitStatusCount(t, "owner", pc, before+1)
			chatBarrier(t, master, mc, pc, bc)
			p := rawRestrainedParams(t, "owner", pc)
			for _, k := range []string{"dice", "rolled", "difficultyDisplayMode"} {
				if _, ok := p[k]; ok {
					t.Fatalf("owner: params carry %q: %v", k, p)
				}
			}
			d, ok := p["difficulty"]
			if mode == "explicit" {
				if !ok || string(d) != `{"value":8}` {
					t.Fatalf("owner: difficulty = %s, want {\"value\":8}", d)
				}
				return
			}
			if ok {
				t.Fatalf("owner: difficulty = %s in mode %s, want absent", d, mode)
			}
		})
	}
}

func TestRestrainedHolderHiddenFromPlayer(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(&fakeStatusEffectStore{}))
	f.seedHiddenNPC()
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	before := pc.count(game.MsgTypeStatusEffectsUpdated)
	got := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "restrained",
		"params":     map[string]any{"by": "character", "holderId": f.npcID.String()},
		"visibility": map[string]any{"mode": "public"},
	})
	if h := restrainedOf(t, "master", got.StatusEffects).Params.HolderID; h == nil || *h != f.npcID {
		t.Fatalf("master: holderId = %v, want the NPC", h)
	}
	awaitStatusCount(t, "owner", pc, before+1)
	chatBarrier(t, master, mc, pc, bc)
	p := rawRestrainedParams(t, "owner", pc)
	if _, ok := p["holderId"]; ok || string(p["by"]) != `"character"` {
		t.Fatalf("owner: params = %v, want by character without holderId", p)
	}
}

func TestApplyUnconsciousWithoutProne(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	got := applyAndWait(t, master, mc, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "unconscious",
		"bringAlong": map[string]any{"prone": false},
	})
	chatBarrier(t, master, mc, pc, bc)
	assertKinds(t, "master", lastStatusUpdate(t, mc).StatusEffects, "unconscious")
	assertKinds(t, "master (first)", got.StatusEffects, "unconscious")
}

func TestSkillTestFailureBringAlong(t *testing.T) {
	f := newSkillTestFixture(t, nil, nil)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{"statuses": []map[string]any{
		{"kind": "unconscious", "bringAlong": map[string]any{"prone": false}},
		{"kind": "restrained", "params": map[string]any{"difficulty": map[string]any{"dice": []int{8, 8}}}},
	}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	awaitStatusCount(t, "master", mc, 1)
	chatBarrier(t, master, mc, pc, bc)
	list := lastStatusUpdate(t, mc).StatusEffects
	assertKinds(t, "master", list, "unconscious", "restrained")
	// A CD em dados rola quando a falha vale (faceSource(3): 3 + 3).
	if d := restrainedOf(t, "master", list).Params.Difficulty; d == nil || d.Value == nil || *d.Value != 6 || len(d.Rolled) != 2 {
		t.Fatalf("master: failure restrained difficulty = %+v, want value 6 rolled", d)
	}
}

func TestDisadvantageBoolRefused(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendApplyStatus(t, master, map[string]any{
		"characterIds": []string{f.victimID.String()}, "kind": "weakened", "aptitude": "physical",
		"params": map[string]any{"disadvantage": true},
	})
	awaitErrorWithCode(t, mc, "invalid_payload", 2*time.Second)
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 0)
}
