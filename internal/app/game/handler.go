package game

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	pkgAuth "github.com/422UR4H/HxH_RPG_System/pkg/auth"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type MatchRepository interface {
	GetMatchMaster(ctx context.Context, matchUUID uuid.UUID) (uuid.UUID, error)
	IsStarted(ctx context.Context, matchUUID uuid.UUID) (bool, error)
}

type EnrollmentChecker interface {
	IsPlayerEnrolledInMatch(ctx context.Context, playerUUID, matchUUID uuid.UUID) (bool, error)
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		// TODO: IN PRODUCTION, IMPLEMENT ORIGIN CHECKING
		return true
	},
}

type Handler struct {
	hub            *Hub
	matchRepo      MatchRepository
	enrollmentRepo EnrollmentChecker
	deps           RoomDeps
}

func NewHandler(
	hub *Hub,
	matchRepo MatchRepository,
	enrollmentRepo EnrollmentChecker,
	deps RoomDeps,
) *Handler {
	deps.matchRepo = matchRepo
	return &Handler{
		hub:            hub,
		matchRepo:      matchRepo,
		enrollmentRepo: enrollmentRepo,
		deps:           deps,
	}
}

func (h *Handler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	userUUID, err := h.authenticateRequest(r)
	if err != nil {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return
	}

	matchUUIDStr := r.URL.Query().Get("match_uuid")
	if matchUUIDStr == "" {
		http.Error(w, `{"error":"match_uuid query parameter required"}`, http.StatusBadRequest)
		return
	}
	matchUUID, err := uuid.Parse(matchUUIDStr)
	if err != nil {
		http.Error(w, `{"error":"invalid match_uuid format"}`, http.StatusBadRequest)
		return
	}

	masterUUID, err := h.matchRepo.GetMatchMaster(r.Context(), matchUUID)
	if err != nil {
		http.Error(w, `{"error":"match not found"}`, http.StatusNotFound)
		return
	}

	isMaster := masterUUID == userUUID
	if !isMaster {
		enrolled, err := h.enrollmentRepo.IsPlayerEnrolledInMatch(r.Context(), userUUID, matchUUID)
		if err != nil || !enrolled {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
	}

	// Partida encerrada (spec 2026-11-08 §5): mestre ou jogador, lobby ou mesa, recebe
	// match_ended e o fechamento 4002 logo depois do upgrade — nenhuma sala nasce para ela.
	// Lido antes do upgrade para uma falha de leitura ainda poder responder em HTTP.
	ended, err := h.readMatchEnd(r.Context(), matchUUID)
	if err != nil {
		log.Printf("read match end of %s: %v", matchUUID, err)
		http.Error(w, `{"error":"could not read the match"}`, http.StatusInternalServerError)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("websocket upgrade failed: %v", err)
		return
	}

	if ended != nil {
		rejectMatchEnded(conn, matchUUID, ended)
		return
	}

	nickname := r.URL.Query().Get("nickname")
	if nickname == "" {
		nickname = userUUID.String()[:8]
	}

	ctx, unlock := h.hub.lockEntry(r.Context(), matchUUID)
	if unlock == nil {
		_ = conn.Close()
		return
	}
	defer unlock()
	if !isMaster {
		room, ok := h.hub.GetRoom(matchUUID)
		if !ok {
			h.rejectClosedRoom(ctx, conn, matchUUID)
			return
		}
		client := NewClient(userUUID, conn, nickname)
		// O jogador recebe cards de NPC (npc_cards.go); o livro nasce aqui, antes do Register, para
		// que todo envio — inclusive o da própria ReadPump — já o encontre.
		client.npcCards = newNPCCardLedger()
		// B7 (spec §4.6): the room can have closed in the gap between GetRoom above and this
		// Register — Run's goroutine already returned, so Register comes back with
		// ErrRoomClosed instead of hanging. A player gets the same refusal as "never opened":
		// there is nothing to retry into, a lobby only reopens when the master reconnects.
		if err := room.Register(client); err != nil {
			h.rejectClosedRoom(ctx, conn, matchUUID)
			return
		}
		go client.WritePump()
		go client.ReadPump()
		return
	}

	client := NewClient(userUUID, conn, nickname)

	// A última conexão pode sair entre a consulta da sala e o registro.
	// Só o mestre pode tentar de novo e abrir outra sala nessa janela.
	for attempt := 0; ; attempt++ {
		room, end, err := h.masterRoom(ctx, matchUUID, masterUUID)
		if errors.Is(err, ErrRoomClosed) && attempt == 0 && ctx.Err() == nil {
			continue
		}
		if err != nil {
			log.Printf("Não foi possível abrir a sala da partida %s: %v", matchUUID, err)
			rejectWithClose(conn, resumeFailedMessage(),
				websocket.CloseTryAgainLater, "try again later")
			return
		}

		if end != nil {
			rejectMatchEnded(conn, matchUUID, end)
			return
		}
		err = room.Register(client)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrRoomClosed) || attempt > 0 {
			// Register's only error is ErrRoomClosed, and the retry above already gave this
			// one fresh shot — a second failure means something is genuinely wrong, not the
			// ordinary closing race this loop exists for.
			log.Printf("master register failed for match %s: %v", matchUUID, err)
			_ = conn.Close()
			return
		}
	}

	go client.WritePump()
	go client.ReadPump()
}

// Só um lobby confirmado pode receber o tabuleiro sem os filtros da sessão.
// A sala nova só é publicada depois de recuperar os efeitos e as permissões.
func (h *Handler) masterRoom(ctx context.Context, matchID, masterID uuid.UUID) (*Room, *appmatch.MatchEndState, error) {
	room, exists := h.hub.GetRoom(matchID)
	if !exists {
		// Entre a leitura anterior ao upgrade e a reserva no Hub, a sala
		// pode ter encerrado a partida. Só releia se for criar outra sala,
		// inclusive na nova tentativa depois de ErrRoomClosed.
		if end, err := h.readMatchEnd(ctx, matchID); err != nil || end != nil {
			return nil, end, err
		}
		room = NewRoom(matchID, masterID, h.deps)
	} else if room.GetSession() == nil {
		// O outro socket pode estar em start_match. Só confira se é preciso
		// reconstruir a sessão depois de ele terminar, inclusive se falhar.
		lock := room.resumeLock()
		lock.Lock()
		defer lock.Unlock()
		switch room.GetState() {
		case RoomStateClosed:
			return nil, nil, ErrRoomClosed
		case roomStateStarting:
			started, err := room.confirmStart(ctx)
			if err != nil || !started {
				return room, nil, err
			}
			return room, nil, room.resumeStart(ctx)
		}
	}
	if room.GetSession() == nil {
		started, err := h.matchRepo.IsStarted(ctx, matchID)
		if err != nil {
			return nil, nil, err
		}
		if started {
			session, err := h.deps.InitSessionUC.Init(ctx, matchID)
			if err != nil {
				return nil, nil, err
			}
			room.RehydrateSession(ctx, session)
		}
	}
	if !exists && h.hub.publishRoom(room) == nil {
		return nil, nil, ErrRoomClosed
	}
	return room, nil, nil
}

func resumeFailedMessage() Message {
	return NewErrorMessage("game_error", "Não foi possível carregar a partida. Tente entrar de novo.")
}

// A confirmação pode acontecer entre masterRoom e o registro em Run.
// O socket que tentou iniciar continua aberto, só o novo recebe a recusa.
func rejectPendingStart(c *Client, master bool) {
	if master {
		c.SendMessage(resumeFailedMessage())
		c.CloseWith(websocket.CloseTryAgainLater, "try again later")
		return
	}
	c.SendMessage(NewServerMessage(MsgTypeLobbyNotOpen, struct{}{}))
	c.CloseWith(4001, "lobby not open")
}

func (h *Handler) readMatchEnd(ctx context.Context, matchUUID uuid.UUID) (*appmatch.MatchEndState, error) {
	if h.deps.MatchEndRepo == nil {
		return nil, nil
	}
	return h.deps.MatchEndRepo.ReadMatchEnd(ctx, matchUUID)
}

// rejectClosedRoom recusa um jogador sem sala aberta: match_ended + 4002 se a partida acabou de
// ser encerrada (a sala fechou com o fim, depois da primeira conferência), senão o 4001 do lobby.
func (h *Handler) rejectClosedRoom(ctx context.Context, conn *websocket.Conn, matchUUID uuid.UUID) {
	end, err := h.readMatchEnd(ctx, matchUUID)
	if err != nil {
		log.Printf("re-read match end of %s: %v", matchUUID, err)
	} else if end != nil {
		rejectMatchEnded(conn, matchUUID, end)
		return
	}
	rejectLobbyNotOpen(conn)
}

// rejectLobbyNotOpen tells a connecting player there is no lobby to join — either it never
// opened, or it closed in the gap between the handler's own check and Register (B7, spec
// §4.6); both look the same from a player's side, since a closed lobby only reopens when the
// master reconnects.
func rejectLobbyNotOpen(conn *websocket.Conn) {
	rejectWithClose(conn, NewServerMessage(MsgTypeLobbyNotOpen, struct{}{}), 4001, "lobby not open")
}

// rejectWithClose escreve msg e o quadro de fechamento (code, text) numa conexão que nunca entra
// numa sala, e a drena até o cliente fechar.
func rejectWithClose(conn *websocket.Conn, msg Message, code int, text string) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("failed to marshal %s: %v", msg.Type, err)
	} else if wErr := conn.WriteMessage(websocket.TextMessage, data); wErr != nil {
		log.Printf("%s write failed: %v", msg.Type, wErr)
	}
	_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(code, text))
	// Drain in a separate goroutine so the HTTP handler returns immediately
	// while the close handshake completes. Without this, conn.Close() may
	// send a TCP RST before the browser receives the text frame above,
	// causing onclose to fire with code 1006 instead of the intended close code.
	go func() {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				break
			}
		}
		_ = conn.Close()
	}()
}

func (h *Handler) authenticateRequest(r *http.Request) (uuid.UUID, error) {
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		authHeader := r.Header.Get("Authorization")
		const bearerPrefix = "Bearer "
		if strings.HasPrefix(authHeader, bearerPrefix) {
			tokenStr = authHeader[len(bearerPrefix):]
		}
	}
	if tokenStr == "" {
		return uuid.Nil, http.ErrNoCookie
	}

	claims, err := pkgAuth.ValidateToken(tokenStr)
	if err != nil {
		return uuid.Nil, err
	}
	return claims.UserID, nil
}
