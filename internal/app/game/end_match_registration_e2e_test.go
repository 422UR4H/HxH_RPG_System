package game_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/gorilla/websocket"
)

// A conexão passou pelo handler e Run já a recebeu, mas ainda não
// substituiu a anterior nem a incluiu entre os destinatários do fim.
func TestMatchEndBeforeInstallingAcceptedConnection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		replace bool
	}{
		{"new player", false},
		{"replacement", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cf := newClockFixture(t, false, 0, withBystander)
			cf.seedBoard(t)
			master, player := cf.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			for _, c := range []*websocket.Conn{master, player} {
				for _, want := range []game.MessageType{game.MsgTypeMapFullState, game.MsgTypeMatchFullState} {
					if got := readMessage(t, c).Type; got != want {
						t.Fatalf("recebi %s, esperava %s", got, want)
					}
				}
			}
			if got := readMessage(t, master).Type; got != game.MsgTypePlayerJoined {
				t.Fatalf("esperava a entrada do jogador, recebi %s", got)
			}
			id := cf.bystanderUUID
			if tc.replace {
				id = cf.playerUUID
			}
			room, _ := cf.hub.GetRoom(cf.matchUUID)
			b := pauseLobby(t)
			room.SetLobbyHooksForTest(b.pause, nil)
			joining := connectWS(t, cf.server.URL, id, cf.matchUUID)
			defer joining.Close() //nolint:errcheck
			b.await(t)
			sendWS(t, master, "end_match", map[string]any{"storyAt": "2000-01-01T05:00:00"})
			for _, c := range []*websocket.Conn{master, player, joining} {
				if c == joining {
					b.resume()
				}
				got := readMessage(t, c)
				var p game.MatchEndedPayload
				if got.Type != game.MsgTypeMatchEnded || json.Unmarshal(got.Payload, &p) != nil || p.MatchID != cf.matchUUID {
					t.Fatalf("esperava o fim da partida, recebi %s %s", got.Type, got.Payload)
				}
				_, data, err := c.ReadMessage()
				var ce *websocket.CloseError
				if !errors.As(err, &ce) || ce.Code != 4002 || ce.Text != "match ended" {
					t.Fatalf("após match_ended recebi %q, %v", data, err)
				}
			}
		})
	}
}
