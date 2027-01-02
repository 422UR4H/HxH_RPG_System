package game_test

import (
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/gorilla/websocket"
)

// O registro lê os polígonos e a memória enquanto o arrasto recalcula a visão.
// Com -race, retirar a trava de escrita de RecomputeVisibility deve acusar a disputa.
func TestE2E_PlayerJoinsDuringMasterDragsKeepsFogDiscoveries(t *testing.T) {
	f := newFogFixture(t)
	behind := f.wall
	behind.ID = "behind"
	behind.P1, behind.P2 = [2]float64{832, 64}, [2]float64{832, 256}
	f.seedBoardWithWalls(t, []mapentity.WallSegment{f.wall, behind})

	disconnect := func(conn *websocket.Conn) {
		frame := websocket.FormatCloseMessage(websocket.CloseNormalClosure, "")
		_ = conn.WriteControl(websocket.CloseMessage, frame, time.Now().Add(2*time.Second))
		_ = conn.Close()
	}
	master := f.connectMaster(t)
	defer disconnect(master)
	if view := awaitMapFullState(t, master, 2*time.Second); view == nil || !hasWall(view.Walls, behind.ID) {
		t.Fatal("o mestre não recebeu a parede atrás da divisória")
	}

	join := func() *game.MapFullStatePayload {
		t.Helper()
		player := f.connectPlayer(t)
		defer disconnect(player)
		view := awaitMapFullState(t, player, 2*time.Second)
		assertPlayerCanSee(t, f, view)
		if view.FogMode != "explored" || !hasWall(view.Walls, f.wall.ID) {
			t.Fatalf("esperava a divisória na névoa explorada, recebi %+v", view)
		}
		// O primeiro mapa também pode vir do movimento. Aguarde o registro
		// completo antes de desconectar, seja qual for a ordem dos mapas.
		for readMessage(t, player).Type != game.MsgTypeMatchFullState {
		}
		return view
	}
	if hasWall(join().Walls, behind.ID) {
		t.Fatal("o jogador já via a parede antes de atravessar a divisória")
	}

	// O mestre envia a ida e a volta sem esperar resposta. A entrada acontece
	// em paralelo na sala. Qualquer dos dois lados é válido durante o arrasto.
	for i := range 150 {
		sendMasterMove(t, master, f.sheetUUID, [3]int{10, 2, 0})
		sendMasterMove(t, master, f.sheetUUID, [3]int{2, 2, 0})
		view := join()
		if i > 0 && !hasWall(view.Walls, behind.ID) {
			t.Fatalf("entrada %d perdeu a parede descoberta na primeira ida", i+1)
		}
		for confirmed := 0; confirmed < 2; {
			msg := readMessage(t, master)
			switch msg.Type {
			case game.MsgTypeMasterActionEnqueued:
				confirmed++
			case game.MsgTypeError:
				t.Fatalf("arrasto recusado na entrada %d: %s", i+1, msg.Payload)
			}
		}
	}

	// Após as duas confirmações, só a memória explica a parede no ponto de partida.
	view := join()
	piece := findPayloadPiece(t, view.Pieces, f.piece.ID)
	if piece.Slot.Col == nil || *piece.Slot.Col != 2 || !hasWall(view.Walls, behind.ID) {
		t.Fatalf("esperava a peça de volta na coluna 2 e a parede descoberta, recebi %+v", view)
	}
}
