// internal/app/game/board.go
package game

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"sort"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// slotShape is what a piece's Coord.Slot decodes to, whichever of its two real shapes it
// started as. Reading it through json.Marshal/Unmarshal — rather than a type switch on
// mapentity.SquareCoord/HexCoord — is what makes this robust to BOTH forms a persisted board
// can hand back: the concrete entity structs a Go caller builds by hand, and the
// map[string]any (with float64 numbers) a driver decodes a JSONB column into. The round trip
// also normalizes a whole-valued float64 like 2.0 to the JSON literal "2", which is what lets
// it unmarshal into *int without error.
type slotShape struct {
	Kind string `json:"kind"`
	Col  *int   `json:"col"`
	Row  *int   `json:"row"`
	Q    *int   `json:"q"`
	R    *int   `json:"r"`
}

// pieceToPayload converts a persisted board piece (internal/domain/map/entity.Piece) into the
// WS wire shape, for loadBoard to hand the room's in-memory r.pieces. An unknown slot kind is
// an error: the caller is expected to log and skip the piece rather than propagate one bad
// slot into a board-wide failure.
func pieceToPayload(p mapentity.Piece) (PieceMovedPayload, error) {
	raw, err := json.Marshal(p.Coord.Slot)
	if err != nil {
		return PieceMovedPayload{}, fmt.Errorf("piece %s: marshal slot: %w", p.ID, err)
	}
	var s slotShape
	if err := json.Unmarshal(raw, &s); err != nil {
		return PieceMovedPayload{}, fmt.Errorf("piece %s: unmarshal slot: %w", p.ID, err)
	}

	var slot SlotPayload
	switch s.Kind {
	case "hex":
		slot = SlotPayload{Kind: "hex", Q: s.Q, R: s.R}
	case "square":
		slot = SlotPayload{Kind: "square", Col: s.Col, Row: s.Row}
	default:
		return PieceMovedPayload{}, fmt.Errorf("piece %s: unknown slot kind %q", p.ID, s.Kind)
	}

	visible := p.Visible
	return PieceMovedPayload{
		PieceID:     p.ID,
		Slot:        slot,
		CharacterID: p.CharacterID,
		Visible:     &visible,
		Z:           p.Coord.Z,
	}, nil
}

// payloadToPiece converts the WS wire shape back into a persisted board piece, for the
// board's own persistence (T3's persistBoard) to write. It never errors: an unrecognized
// Slot.Kind falls back to the square shape rather than failing a save over one bad piece —
// pieceToPayload is the boundary that refuses that, on the way IN.
func payloadToPiece(p PieceMovedPayload) mapentity.Piece {
	var slot any
	if p.Slot.Kind == "hex" {
		var q, r int
		if p.Slot.Q != nil {
			q = *p.Slot.Q
		}
		if p.Slot.R != nil {
			r = *p.Slot.R
		}
		slot = mapentity.HexCoord{Kind: "hex", Q: q, R: r}
	} else {
		var col, row int
		if p.Slot.Col != nil {
			col = *p.Slot.Col
		}
		if p.Slot.Row != nil {
			row = *p.Slot.Row
		}
		slot = mapentity.SquareCoord{Kind: p.Slot.Kind, Col: col, Row: row}
	}

	// Visible defaults to true when the wire omitted it — the same default
	// applyAndRelayPieceMove's `hidden` check gives an absent pointer, read the other way
	// round: nil never means "hidden".
	visible := true
	if p.Visible != nil {
		visible = *p.Visible
	}

	return mapentity.Piece{
		ID:          p.PieceID,
		CharacterID: p.CharacterID,
		Coord:       mapentity.PieceCoord{Slot: slot, Z: p.Z},
		Visible:     visible,
	}
}

// O contador da conexão protege o reenvio ao autor. O da sala protege
// a recarga contra edições de qualquer conexão, inclusive a substituída.
// O chamador segura r.mu para escrita desde a alteração da peça.
func (r *Room) noteLobbyEditLocked(origin *Client) {
	origin.lobbyChanges++
	r.lobbyEdits++
}

// persistBoard writes the match's board — pieces, walls, and every player's fog memory — as it
// stands NOW, for every definitive change to the board that is NOT a turn closing: the lobby's
// moves, start_match, and — between turns — the master's piece actions (applyMasterPieceAction,
// the "move"/"remove" of B9/B14) and the master's wall interactions and reveals (spec §4.3,
// "Quando persiste", B3). Those last two go through persistBoardOutsideTurn: inside a turn the
// board is only written by its close. The close does not come here at all: persistClosedTurn
// takes the same snapshot (boardSnapshotLocked) and hands it to PersistTurnClose, so the board
// is written in the turn's own transaction (owner decision, 2026-10-01).
//
// persistMu protege a captura e a gravação para que gravações concorrentes
// de diferentes ReadPumps sigam a ordem das capturas. A sala toma r.mu para capturar
// o tabuleiro, solta a trava durante a gravação e, em caso de sucesso, volta a
// tomá-la para confirmar as edições pendentes do lobby incluídas no retrato.
// A failure is logged and swallowed — the table goes on, same policy as
// persistClosedTurn.
//
// r.deps.SaveBoardUC == nil means the room has no persistence capability, the same "field left
// nil is a capability the room does not have" rule RoomDeps documents — every test built
// before T3 leaves it unset, and this is a no-op for them.
//
// The caller must NOT hold r.mu.
func (r *Room) persistBoard(reason string) {
	r.savePersistedBoard(reason, false)
}

// persistBoardOutsideTurn is persistBoard for a change the master makes during the match that
// may happen INSIDE an open turn (a piece action, a wall interact or reveal): with a turn open
// it writes nothing (owner decision, 2026-10-01). The board then already holds the turn's
// opened move, and a row written now would outlive the turn if the server died before its
// close; the close writes the board — this change included — in the turn's transaction, and a
// restart mid-turn rolls the whole turn back to the last close. With no turn open it is
// persistBoard.
//
// The check runs in the SAME critical section as the snapshot, so a turn opening on another
// read pump cannot slip its opened move into a save that decided there was no turn.
//
// The caller must NOT hold r.mu.
func (r *Room) persistBoardOutsideTurn(reason string) {
	r.savePersistedBoard(reason, true)
}

// Uma retomada não pode juntar a posição nova à permissão antiga.
// Fora da transação do turno, tente recuperar as escritas antes do mapa
// e confira de novo com a trava do próprio retrato.
func (r *Room) hiddenWritePendingLocked() bool {
	for _, op := range r.unwrittenStatusEffects {
		if op.Effect.Kind == statuseffect.KindHidden {
			return true
		}
	}
	return false
}

func (r *Room) retryBoardSight() {
	r.mu.RLock()
	observations, hidden := len(r.unwrittenObservations) != 0, r.hiddenWritePendingLocked()
	r.mu.RUnlock()
	if observations {
		r.flushPendingObservations()
	}
	if hidden {
		r.flushStatusEffects()
	}
}

func (r *Room) savePersistedBoard(reason string, outsideTurnOnly bool) {
	if r.deps.SaveBoardUC == nil {
		return
	}
	r.retryBoardSight()
	r.persistMu.Lock()
	defer r.persistMu.Unlock()
	r.persistBoardLocked(context.Background(), reason, outsideTurnOnly)
}

// persistBoardLocked is persistBoard for a caller that already holds persistMu — StartMatch,
// which keeps it from its board reload's read through this save. outsideTurnOnly skips the save
// when a turn is open (persistBoardOutsideTurn). The caller must hold persistMu and must NOT
// hold r.mu.
func (r *Room) persistBoardLocked(ctx context.Context, reason string, outsideTurnOnly bool) {
	if r.deps.SaveBoardUC == nil {
		return
	}
	r.mu.RLock()
	if outsideTurnOnly && r.openTurnIDLocked() != uuid.Nil {
		r.mu.RUnlock()
		return
	}
	if len(r.unwrittenObservations) != 0 || r.hiddenWritePendingLocked() {
		r.mu.RUnlock()
		log.Printf("Tabuleiro da partida %s aguarda gravação da visibilidade.", r.matchUUID)
		return
	}
	b, mems := r.boardSnapshotLocked()
	edits := r.lobbyEdits
	pending := edits != r.lobbySaved
	r.mu.RUnlock()
	if b == nil {
		return
	}
	if err := r.deps.SaveBoardUC.Save(ctx, b, mems); err != nil {
		log.Printf("persistBoard(%s) FAILED — board of match %s was NOT saved: %v", reason, r.matchUUID, err)
		return
	}
	if pending {
		// Confirme só as edições do retrato. Uma troca de anexo
		// durante a escrita já pode ter avançado essa marca.
		r.mu.Lock()
		r.lobbySaved = max(r.lobbySaved, edits)
		r.mu.Unlock()
	}
}

// boardSnapshotLocked is the board as it stands NOW — pieces, walls, grid, bg — and every
// player's fog memory, copied so the write that follows can run after r.mu is released. nil
// board when no map is attached: there is nothing to write a match_boards row for (matches
// loadBoard's own (nil, nil) no-op for an unattached match). The caller must hold r.mu
// (read or write).
func (r *Room) boardSnapshotLocked() (*matchboard.Board, []fogentity.PlayerMemory) {
	if r.mapUUID == uuid.Nil {
		return nil, nil
	}
	b := &matchboard.Board{LobbyAttachedAt: r.lobbyAttachedAt, MatchUUID: r.matchUUID, MapUUID: r.mapUUID, Grid: r.grid, Bg: r.bg}
	if r.session != nil {
		b.Grid = r.session.GetGrid()
	}
	for _, p := range r.pieces {
		b.Pieces = append(b.Pieces, payloadToPiece(p))
	}
	for _, w := range r.walls {
		b.Walls = append(b.Walls, w)
	}
	var mems []fogentity.PlayerMemory
	if r.session != nil {
		for _, pid := range r.session.PlayerIDs() {
			if m, ok := r.session.GetPlayerMemory(pid); ok && m != nil {
				// A copy, with its own Seen map: the snapshot must not alias state the session
				// keeps mutating after r.mu is released.
				cp := *m
				// Vale para a gravação avulsa, o fechamento do turno e a troca
				// de mapa, mesmo se a releitura terminar antes da escrita.
				cp.Partial = r.partialMemory
				cp.Seen = maps.Clone(m.Seen)
				mems = append(mems, cp)
			}
		}
	}
	// Deterministic order: two saves racing on the same match must not flip which piece/wall
	// lands where in the JSONB array for reasons that have nothing to do with the data itself.
	sort.Slice(b.Pieces, func(i, j int) bool { return b.Pieces[i].ID < b.Pieces[j].ID })
	sort.Slice(b.Walls, func(i, j int) bool { return b.Walls[i].ID < b.Walls[j].ID })
	return b, mems
}
