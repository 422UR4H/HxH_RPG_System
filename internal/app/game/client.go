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
	// Durante a releitura, a ReadPump já pode observar o fechamento
	// remoto. Só roomReady autoriza entregar comandos à sala.
	waitingForFog chan fogWait

	userUUID  uuid.UUID
	nickname  string
	conn      *websocket.Conn
	send      chan []byte
	room      *Room
	roomReady chan struct{}
	done      chan struct{}
	// closeMu protege done e closeFrame: o quadro de fechamento é fixado junto do fechamento,
	// para a WritePump ler o mesmo que CloseWith gravou.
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
}

func NewClient(userUUID uuid.UUID, conn *websocket.Conn, nickname string) *Client {
	return &Client{
		waitingForFog: make(chan fogWait, 1),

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
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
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
// (é chamada com r.mu na mão em vários lugares); só a trava do livro, que é uma folha.
func (c *Client) sendData(data []byte) {
	if c.npcCards != nil {
		c.npcCards.sendWith(data, c.enqueue)
		return
	}
	_ = c.enqueue(data)
}

// enqueue é o envio sem bloqueio: com o buffer cheio a mensagem cai, com log. Diz se a mensagem
// entrou na fila.
func (c *Client) enqueue(data []byte) bool {
	select {
	case <-c.done:
		return false // shutting down; nothing is draining send anymore
	default:
	}
	select {
	case c.send <- data:
		return true
	case <-c.done:
		return false
	default:
		log.Printf("client %s send buffer full, dropping message", c.userUUID)
		return false
	}
}

func (c *Client) Close() {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	select {
	case <-c.done:
	default:
		close(c.done)
	}
}

// CloseWith fecha como Close, mas a WritePump, depois de esvaziar o que já está na fila, escreve
// o quadro de fechamento com esse código e texto (ex.: 4002 "match ended"). Um cliente já
// fechado fica como estava.
func (c *Client) CloseWith(code int, text string) {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	select {
	case <-c.done:
	default:
		c.closeFrame = websocket.FormatCloseMessage(code, text)
		close(c.done)
	}
}

func (c *Client) closeMessage() []byte {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	if c.closeFrame == nil {
		return []byte{}
	}
	return c.closeFrame
}

// A saída remota antes dos retratos invalida a fila. A mesma trava de
// SetRoom ordena os sinais sem fechar done, reservado à WritePump.
func (c *Client) cancelEarlyCommands(wait fogWait) {
	c.closeMu.Lock()
	defer c.closeMu.Unlock()
	select {
	case <-c.roomReady:
	default:
		close(wait.left)
	}
}

func (c *Client) ReadPump() {
	// O registro começa antes da carga do tabuleiro. Na releitura da
	// exploração já precisamos ouvir a saída, mesmo antes dos retratos.
	var wait fogWait
	select {
	case wait = <-c.waitingForFog:
	case <-c.roomReady:
		wait.room = c.room
	case <-c.done:
		// Rejected during registration. WritePump flushes the final frame.
		return
	}

	room := wait.room
	defer func() {
		if room != nil {
			// B7 (spec §4.6): c.room.done is closed once Run has returned, which means
			// nobody is draining c.room.unregister anymore — sending there unconditionally
			// would hang this goroutine forever. Racing the send against done lets it exit
			// either way: delivered if Run is still up, dropped (safely — Run already tore
			// every client down on its way out) if it already isn't.
			select {
			case room.unregister <- c:
			case <-room.done:
			}
		}
		// Na troca de aba e no fim da partida, a WritePump ainda
		// pode estar escrevendo o último aviso e o quadro de fechamento.
		select {
		case <-c.done:
		default:
			_ = c.conn.Close()
		}
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	var early chan []byte
	var drained chan struct{}
	for {
		_, rawMsg, err := c.conn.ReadMessage()
		if err != nil {
			if early != nil {
				c.cancelEarlyCommands(wait)
				<-drained
			}
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("websocket error for user %s: %v", c.userUUID, err)
			}
			break
		}
		if wait.full != nil && early == nil {
			select {
			case <-c.roomReady:
				wait.full = nil
			default:
				early, drained = make(chan []byte), make(chan struct{})
				wait.left = make(chan struct{})
				go c.holdCommands(wait, early, drained)
			}
		}
		if early != nil {
			select {
			case early <- rawMsg:
				continue
			case <-drained:
				// Os retratos e todos os comandos anteriores já saíram.
				wait.full, early = nil, nil
			}
		}
		select {
		case <-c.done:
			return
		default:
			if room != nil {
				room.handleClientMessage(c, rawMsg)
			}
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
