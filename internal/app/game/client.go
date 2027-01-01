package game

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
	// maxMessageSize used to have to fit the master's map_state_sync, whose size grew with
	// the board: every wall segment and every piece serialized in one frame, and a real
	// 35x35 map with 17 walls already exceeded 4 KB. Since B14 (spec §4.3, "Quem carrega")
	// the board is the server's own — loaded from the database, never carried in over this
	// socket — but a generous limit is still cheap insurance against whatever message grows
	// large next, so it stays at 1 MiB rather than shrinking back down.
	maxMessageSize = 1 << 20 // 1 MiB
)

type Client struct {
	userUUID  uuid.UUID
	nickname  string
	conn      *websocket.Conn
	send      chan []byte
	room      *Room
	roomReady chan struct{}
	done      chan struct{}
	// closeMu ordena os envios com o fechamento. A WritePump lê o quadro
	// depois de esvaziar a fila, sem segurar a trava ao escrever no socket.
	closeMu sync.Mutex
	// closeFrame é o quadro de fechamento que a WritePump escreve ao sair (CloseWith); nil é o
	// fechamento sem código de sempre.
	closeFrame []byte
	// npcCards é o livro de cards de NPC desta conexão (npc_cards.go); nil para o mestre, que
	// nunca recebe npc_cards. Posto pelo handler antes do Register (a entrega pelo canal
	// register publica o campo ao Run) e nunca trocado depois.
	npcCards *npcCardLedger
	// chains guarda a última leitura enviada de cada corrente (chain_ledger.go).
	chains chainLedger
	// Barras compartilhadas já enviadas a esta conexão. false indica perda de visão,
	// sem revogação. Somente sob a trava da sala.
	vitalSight map[uuid.UUID]bool
	// Mudanças de peça aplicadas por esta conexão no lobby. Sob r.mu.
	lobbyChanges uint64
}

func NewClient(userUUID uuid.UUID, conn *websocket.Conn, nickname string) *Client {
	return &Client{
		userUUID:  userUUID,
		nickname:  nickname,
		conn:      conn,
		send:      make(chan []byte, 256),
		done:      make(chan struct{}),
		roomReady: make(chan struct{}),
	}
}

func (c *Client) GetUserUUID() uuid.UUID {
	return c.userUUID
}

func (c *Client) GetNickname() string {
	return c.nickname
}

func (c *Client) GetSendChan() <-chan []byte {
	return c.send
}

// SetRoom publishes the room once, after Run has queued the initial state.
func (c *Client) SetRoom(room *Room) {
	c.room = room
	close(c.roomReady)
}

// SendMessage queues a message for this client. It is safe to call concurrently with
// the client being torn down: shutdown closes `done`, never `send`, so a send here can
// never hit a closed channel (which would panic and take the whole server down).
func (c *Client) SendMessage(msg Message) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("error marshaling message: %v", err)
		return
	}
	if msg.chainRevision > 0 {
		c.chains.sendWith(msg.chainID, msg.chainRevision, data, c.sendData)
		return
	}
	c.sendData(data)
}

// sendData enfileira uma mensagem já serializada. Para um jogador, passa pelo livro de cards:
// um NPC citado pela primeira vez nesta conexão ganha o npc_cards logo antes. Nunca toma r.mu
// (é chamada com r.mu na mão em vários lugares). Ordem de travas no cliente:
// correntes, closeMu e livro de cards. O fim nunca separa o card da mensagem dele.
func (c *Client) sendData(data []byte) {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	select {
	case <-c.done:
		return
	default:
	}
	if c.npcCards != nil {
		c.npcCards.sendWith(data, c.enqueue)
		return
	}
	_ = c.enqueue(data)
}

// enqueue é o envio sem bloqueio: com o buffer cheio a mensagem cai, com log. Diz se a mensagem
// entrou na fila. O chamador segura closeMu e já conferiu done.
func (c *Client) enqueue(data []byte) bool {
	select {
	case c.send <- data:
		return true
	default:
		if c.closeFrame != nil {
			log.Printf("client %s send buffer full, dropping final message before close %q", c.userUUID, c.closeFrame)
		} else {
			log.Printf("client %s send buffer full, dropping message", c.userUUID)
		}
		return false
	}
}

func (c *Client) Close() {
	c.closeAfter(nil, nil)
}

// CloseWith fecha como Close, mas a WritePump, depois de esvaziar o que já está na fila, escreve
// o quadro de fechamento com esse código e texto (ex.: 4002 "match ended"). Um cliente já
// fechado fica como estava.
func (c *Client) CloseWith(code int, text string) {
	c.closeAfter(nil, websocket.FormatCloseMessage(code, text))
}

// closeAfter enfileira a mensagem final e sinaliza o fechamento sem
// abrir uma janela para outro envio. Preserva o primeiro fechamento.
func (c *Client) closeAfter(last, frame []byte) {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	select {
	case <-c.done:
		return
	default:
	}
	c.closeFrame = frame
	if last != nil {
		c.enqueue(last)
	}
	close(c.done)
}

func (c *Client) closeMessage() []byte {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closeFrame == nil {
		return []byte{}
	}
	return c.closeFrame
}

func (c *Client) ReadPump() {
	// Register hands us to Run before the board is loaded. Leave any early
	// commands on the socket until the initial projections are ready.
	select {
	case <-c.roomReady:
	case <-c.done:
		// Rejected during registration. WritePump flushes the final frame.
		return
	}

	defer func() {
		if c.room != nil {
			// B7 (spec §4.6): c.room.done is closed once Run has returned, which means
			// nobody is draining c.room.unregister anymore — sending there unconditionally
			// would hang this goroutine forever. Racing the send against done lets it exit
			// either way: delivered if Run is still up, dropped (safely — Run already tore
			// every client down on its way out) if it already isn't.
			select {
			case c.room.unregister <- c:
			case <-c.room.done:
			}
		}
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, rawMsg, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("websocket error for user %s: %v", c.userUUID, err)
			}
			break
		}
		if c.room != nil {
			c.room.handleClientMessage(c, rawMsg)
		}
	}
}

// flushSend writes every message already buffered, stopping at the first write error.
func (c *Client) flushSend() {
	for {
		select {
		case message := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		default:
			return
		}
	}
}

func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case message := <-c.send:
			// send nunca é fechado (o fechamento é pelo done, abaixo): não há "canal fechado"
			// para tratar aqui.
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.TextMessage, message); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			// Shutdown signals `done`, never closes `send`. Because select picks at
			// random among ready cases, anything already queued would otherwise be
			// dropped — including the final message that triggered the shutdown, such
			// as lobby_closed. Flush the backlog first, then close.
			c.flushSend()
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			_ = c.conn.WriteMessage(websocket.CloseMessage, c.closeMessage())
			return
		}
	}
}
