package game

import (
	"context"
	"errors"
	"log"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// applyMasterPieceAction is enqueue_master_action's piece branch (spec §4.3, "Master action de
// peça" — B14, the `move` of B9, and B11 with the room alive): during a match, the master drags
// a piece, puts one on the board, or takes one off, for the character in targetIds[0].
//
//   - drag: the character has a piece → it goes to move.position, keeping its slot shape and
//     its Z, exactly the write applyMove does for a game movement.
//   - place: the character has no piece → a new one (new id, slot shape from the grid,
//     visible, z 0). A player's character that is not a participant is refused
//     (not_participant); the master's NPC that is not one yet is enrolled first, through the
//     SAME enrollLiveNPC add_npc uses, so the master hears npc_added either way.
//   - remove: the piece leaves the board. Nothing else: no un-enrolling, no death, no history
//     erased.
//
// It applies at once, with or without an open turn; with one, the master action also hangs on
// it. Each emits piece_moved/piece_removed fog-projected for everyone, the master included —
// the master's screen waits for that confirmation — and master_action_enqueued to the master
// ALONE: the echo carries the position, which for a hidden piece would leak to the table.
// Then the board is saved and the master action recorded with what each player saw (§4.8) —
// at once with no turn open; with one, both wait for that turn's close and are written with it
// (persistBoardOutsideTurn, recordMasterAction; owner decision, 2026-10-01). The NPC enrolment
// of a place is the exception: its participant row is written at once either way, and survives
// a restart that loses the turn — the NPC is then in the match with no piece on the board.
//
// In the lobby there is no session: the master moves pieces with piece_moved there.
//
// The caller must NOT hold r.mu.
func (r *Room) applyMasterPieceAction(client *Client, ma *action.MasterAction, remove, forced bool) {
	r.mu.RLock()
	session := r.session
	r.mu.RUnlock()
	if session == nil {
		client.SendMessage(NewErrorMessage("match_not_started", "A partida ainda não começou."))
		return
	}
	if len(ma.TargetID) != 1 {
		client.SendMessage(NewErrorMessage("invalid_action",
			"Escolha exatamente um personagem para a ação de peça."))
		return
	}
	if remove && ma.Move != nil {
		client.SendMessage(NewErrorMessage("invalid_action", "Mover e tirar a peça não podem ir juntos."))
		return
	}
	charID := ma.TargetID[0]

	var (
		kind    masteraction.Kind
		content masteraction.PieceContent
		views   map[uuid.UUID]masteraction.View
		ok      bool
	)
	if remove {
		kind, content, views, ok = r.masterRemovePiece(client, charID)
	} else {
		kind, content, views, ok = r.masterMoveOrPlacePiece(client, session, charID, ma.Move.Position, forced)
	}
	if !ok {
		return // already answered
	}

	// Hung on the open turn too, when there is one; with none, ErrNoActiveTurn stops nothing —
	// the piece already moved (spec §4.3).
	r.mu.Lock()
	err := session.EnqueueMasterAction(ma)
	r.mu.Unlock()
	if err != nil && !errors.Is(err, matchsession.ErrNoActiveTurn) {
		log.Printf("master piece action: hanging it on the open turn: %v", err)
	}

	// Inside an open turn neither writes now: the turn's close saves the board and writes the
	// master action with the turn, in one transaction.
	r.persistBoardOutsideTurn("master_piece")
	r.recordMasterAction(kind, content, views)
	r.sendPendingMoves()

	echo := MasterActionEnqueuedPayload{TargetIDs: ma.TargetID}
	if remove {
		echo.Remove = &RemovePiecePayload{}
	} else {
		echo.Move = &MovePayload{Position: ma.Move.Position}
	}
	client.SendMessage(NewServerMessage(MsgTypeMasterActionEnqueued, echo))
}

// masterRemovePiece takes the character's piece off the board — the same piece applyMove would
// move (pieceOfLocked). ok false: the character has no piece, and the master was told.
func (r *Room) masterRemovePiece(
	client *Client, charID uuid.UUID,
) (masteraction.Kind, masteraction.PieceContent, map[uuid.UUID]masteraction.View, bool) {
	r.mu.Lock()
	pieceID := r.pieceOfLocked(charID.String())
	if pieceID == "" {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("invalid_action", "Esse personagem não tem peça no mapa."))
		return "", masteraction.PieceContent{}, nil, false
	}
	old := r.pieces[pieceID]
	delete(r.pieces, pieceID)
	r.rebaseMovesLocked()
	r.mu.Unlock()

	views := r.relayPieceRemoved(old, true, uuid.Nil)
	from := slotPosition(old.Slot)
	return masteraction.KindRemovePiece,
		masteraction.PieceContent{CharacterID: old.CharacterID, PieceID: pieceID, From: &from},
		views, true
}

// masterMoveOrPlacePiece drags the character's piece to pos, or — when it has none — puts a new
// one there, enrolling the master's NPC first when it is not a participant yet. ok false: it
// was refused, and the master was told.
func (r *Room) masterMoveOrPlacePiece(
	client *Client, session *matchsession.MatchSession, charID uuid.UUID, pos [3]int, forced bool,
) (masteraction.Kind, masteraction.PieceContent, map[uuid.UUID]masteraction.View, bool) {
	to := pos
	// Drag: the same single critical section applyMove uses to find the piece and write it back.
	r.mu.Lock()
	if pieceID := r.pieceOfLocked(charID.String()); pieceID != "" {
		old := r.pieces[pieceID]
		moved := old
		moved.Slot = slotKeepingKind(old.Slot, pos)
		// Z is not touched, for the reason applyMove gives: it is metres, pos[2] a grid index.
		fromPos := slotPosition(old.Slot)
		_, hidden := r.hiddenEffectOfLocked(charID)
		renew := forced && hidden && (fromPos[0] != pos[0] || fromPos[1] != pos[1])
		var before statusBefore
		if renew {
			before = r.statusBeforeLocked(session, nil)
		}
		r.pieces[pieceID] = moved
		r.rebaseMovesLocked()
		var change perceptionChange
		if renew {
			change = r.hideLocked(before, charID, r.openTurnIDLocked(), uuid.Nil, true)
		}
		r.mu.Unlock()
		r.announcePerception(change)

		views := r.relayPieceMove(moved, old, true, uuid.Nil)
		from := slotPosition(old.Slot)
		return masteraction.KindMovePiece,
			masteraction.PieceContent{CharacterID: old.CharacterID, PieceID: pieceID, From: &from, To: &to},
			views, true
	}
	if forced {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("invalid_action", "O empurrão exige uma peça no tabuleiro."))
		return "", masteraction.PieceContent{}, nil, false
	}
	_, participant := session.GetCharToPlayer()[charID.String()]
	r.mu.Unlock()

	// Place. A character that is not a participant has to become one first, and only the
	// master's NPC can: a player's character enters a match by enrollment, not by the master
	// dropping a token. The ownership read is I/O, so it runs unlocked.
	if !participant {
		if r.deps.SheetOwnership != nil {
			rel, err := r.deps.SheetOwnership.GetCharacterSheetRelationshipUUIDs(context.Background(), charID)
			if err == nil && rel.PlayerUUID != nil {
				client.SendMessage(NewErrorMessage("not_participant",
					"Um personagem de jogador que não está na partida não pode ir para o mapa."))
				return "", masteraction.PieceContent{}, nil, false
			}
			// A read error falls through on purpose: enrollLiveNPC reads the sheet again through
			// AddMatchNPCUC, whose guards answer it (not_found, invalid_npc) exactly as add_npc does.
		}
		if !r.enrollLiveNPC(client, charID) {
			return "", masteraction.PieceContent{}, nil, false // already answered
		}
	}

	visible := true
	placed := PieceMovedPayload{
		PieceID:     uuid.NewString(),
		CharacterID: charID.String(),
		Slot:        slotFor(r.gridShape(), pos),
		Visible:     &visible,
	}
	r.mu.Lock()
	// Re-checked in the SAME critical section as the write: the lookup above released r.mu for
	// the ownership and enrollment I/O, and a second master socket could have placed this
	// character meanwhile. A second piece for one character is the undecided situation
	// applyMove's TODO describes — never created here.
	if r.pieceOfLocked(charID.String()) != "" {
		r.mu.Unlock()
		client.SendMessage(NewErrorMessage("invalid_action", "Esse personagem já tem peça no mapa."))
		return "", masteraction.PieceContent{}, nil, false
	}
	r.pieces[placed.PieceID] = placed
	r.rebaseMovesLocked()
	r.mu.Unlock()

	views := r.relayPieceMove(placed, PieceMovedPayload{}, false, uuid.Nil)
	return masteraction.KindPlacePiece,
		masteraction.PieceContent{CharacterID: placed.CharacterID, PieceID: placed.PieceID, To: &to},
		views, true
}

// slotFor is the slot a NEW piece gets at grid position pos: its shape follows the grid, since
// there is no previous slot to keep the shape of.
func slotFor(g mapentity.GridShape, pos [3]int) SlotPayload {
	a, b := pos[0], pos[1]
	if g.Kind == mapentity.GridKindHex {
		return SlotPayload{Kind: "hex", Q: &a, R: &b}
	}
	return SlotPayload{Kind: "square", Col: &a, Row: &b}
}

// slotPosition reads a slot back as a grid position [col, row, 0] (or [q, r, 0]) for a master
// action's record. The third coordinate is 0: the piece's Z is a height in metres, not the grid
// index a position carries, and the two have never been reconciled (see applyMove).
func slotPosition(s SlotPayload) [3]int {
	var a, b int
	if s.Kind == "hex" {
		if s.Q != nil {
			a = *s.Q
		}
		if s.R != nil {
			b = *s.R
		}
	} else {
		if s.Col != nil {
			a = *s.Col
		}
		if s.Row != nil {
			b = *s.Row
		}
	}
	return [3]int{a, b, 0}
}

// enrollLiveNPC puts the master's NPC into the match: the SAME AddMatchNPCUC the REST POST
// /npcs runs (same guards, same match_participants write), then — with a live session — the
// sheet goes into it, the master hears npc_added and the table a new bars_updated (each its
// own view). Both add_npc and the "place" of a piece master action call it, so the two
// announce an NPC the same way (spec §4.3, "B11 … Com a sala viva").
//
// It returns true once the NPC is enrolled — in the live session when there is one; in the
// lobby, in the roster the session will load. false means it answered the master with the
// error itself.
//
// The caller must NOT hold r.mu.
func (r *Room) enrollLiveNPC(client *Client, sheetUUID uuid.UUID) bool {
	if r.deps.AddLiveNPCUC == nil {
		client.SendMessage(NewErrorMessage("game_error", "Esta partida não aceita NPCs agora."))
		return false
	}
	// DB I/O, so no r.mu here. The use case already swallows ErrNPCAlreadyInMatch: every
	// guard runs BEFORE the INSERT that reports the duplicate, so "already in the database"
	// means "passed everything, only the session is behind" — exactly the NPC the master
	// added over REST mid-match. Re-sending add_npc is how the session catches up; the
	// duplicate this verb does refuse is the SESSION's, below.
	sheet, err := r.deps.AddLiveNPCUC.Execute(context.Background(), &appmatch.AddMatchNPCInput{
		RequesterUUID: client.userUUID,
		MatchUUID:     r.matchUUID,
		SheetUUID:     sheetUUID,
	})
	if err != nil {
		code := "game_error"
		switch {
		case errors.Is(err, appmatch.ErrNotMatchMaster):
			code = "forbidden"
		case errors.Is(err, appmatch.ErrMatchNotFound),
			errors.Is(err, appmatch.ErrCharacterSheetNotFound):
			code = "not_found"
		case errors.Is(err, appmatch.ErrSheetNotNPC),
			errors.Is(err, appmatch.ErrSheetNotOwnedByMaster),
			errors.Is(err, appmatch.ErrMatchAlreadyFinished):
			code = "invalid_npc"
		}
		client.SendMessage(NewErrorMessage(code, gameErrorText(err)))
		return false
	}
	// Os efeitos guardados na ficha (um NPC pode chegar já Escondido) são lidos ANTES de o NPC
	// entrar na sessão, sem r.mu (I/O), e entram na MESMA seção de escrita do AddNPC: não há
	// instante em que o NPC está no charToPlayer sem o Escondido dele — um registro de jogador
	// nesse meio catalogaria o card como visível (npc_cards), e as barras de uma partida sem
	// tabuleiro o listariam.
	// Falha na leitura = recusa (falha fechada): um NPC guardado como Escondido entraria
	// catalogado como visível e o card dele vazaria. Reenviar o add_npc tenta de novo.
	status, readErr := r.readLiveNPCStatusEffects(sheetUUID)
	if readErr != nil {
		log.Printf("leitura dos efeitos de status do NPC %s FALHOU na partida %s — o add_npc foi recusado: %v",
			sheetUUID, r.matchUUID, readErr)
		client.SendMessage(NewErrorMessage("game_error", "Não foi possível carregar os status do NPC. Tente de novo."))
		return false
	}
	// Depois das consultas, publique com exclusividade para que o mapa
	// do dono capturado sem o NPC não apague a peça recém-anunciada.
	r.mapPublishMu.Lock()
	// AddNPC altera as fichas, os status e charToPlayer. No lobby, o
	// InitMatchSessionUC lerá a inscrição do banco no início da partida.
	r.mu.Lock()
	session := r.session
	var addErr error
	var hadPiece bool
	if session != nil {
		addErr = session.AddNPC(sheetUUID, sheet, r.masterUUID)
		if addErr == nil && status != nil {
			session.ReplaceStatusEffects(sheetUUID, status.effects)
			session.LoadDeathRemovals(status.deathRemovals)
		}
		// O card entra no catálogo na MESMA seção de escrita do AddNPC: um registro de jogador
		// no meio não vê o NPC sem o Escondido dele.
		if addErr == nil {
			r.refreshNPCCardsLocked()
			hadPiece = r.showEnrolledPiecesLocked(sheetUUID)
		}
	}
	r.mu.Unlock()
	r.mapPublishMu.Unlock()
	if errors.Is(addErr, matchsession.ErrCharacterAlreadyInSession) {
		client.SendMessage(NewErrorMessage("npc_already_in_match", gameErrorText(addErr)))
		return false
	}
	if addErr != nil {
		client.SendMessage(NewErrorMessage("game_error", gameErrorText(addErr)))
		return false
	}
	// npc_added é o ack do mestre, e só dele (decisão do dono 3): o NPC chega aos jogadores
	// pela névoa, como qualquer peça — e um NPC ainda sem peça não é visto por ninguém.
	// O mestre recebe as barras da ficha antes de o syncSight atualizar barras de ação e
	// efeitos. O broadcastBars avança seq. Já o match_full_state repete
	// o seq atual. Se o reenviássemos aqui, um bars_updated atrasado com o mesmo seq
	// poderia apagar o NPC da tela.
	r.sendToMaster(NewServerMessage(MsgTypeNPCAdded, NPCAddedPayload{CharacterID: sheetUUID}))
	if hadPiece {
		r.pushMasterPieceView()
	}
	if session != nil {
		r.publishVitals(sheetUUID, nil, 0)
		// As barras e os efeitos chegam depois da peça, quando ela já estava no mapa.
		r.syncSight()
	}
	return true
}

// Um add_npc pode confirmar os status de uma ficha que já tinha peças
// no mapa. Até a inscrição, só o mestre as via. Na colocação normal a
// peça ainda não existe e o próprio movimento vai anunciá-la.
// Informa se havia peça, inclusive se o dono do PJ observado estiver
// desconectado. O chamador segura mapPublishMu e r.mu para escrita.
func (r *Room) showEnrolledPiecesLocked(sheetUUID uuid.UUID) bool {
	found := false
	for _, p := range r.pieces {
		id, err := uuid.Parse(p.CharacterID)
		if err != nil || id != sheetUUID {
			continue
		}
		found = true
		for pid, c := range r.clients {
			if pid != r.masterUUID && r.seesPieceLocked(pid, p) {
				c.SendMessage(NewServerMessage(MsgTypePieceMoved, p))
			}
		}
	}
	return found
}

type liveNPCStatus struct {
	effects       []statuseffect.Effect
	deathRemovals []uuid.UUID
}

// readLiveNPCStatusEffects lê os efeitos da ficha e as remoções de Morto nesta partida.
// O NPC pode ter ficado fora da lista quando o InitMatchSessionUC reabriu a mesa.
// Sem repositório devolve nil. Se uma leitura falhar, enrollLiveNPC recusa a entrada.
//
// O chamador NÃO segura r.mu (é I/O).
func (r *Room) readLiveNPCStatusEffects(sheetUUID uuid.UUID) (*liveNPCStatus, error) {
	repo := r.deps.StatusEffectRepo
	if repo == nil {
		return nil, nil
	}
	ctx, ids := context.Background(), []uuid.UUID{sheetUUID}
	byChar, err := repo.ListBySheets(ctx, ids)
	if err != nil {
		return nil, err
	}
	removed, err := repo.ListDeathRemovals(ctx, r.matchUUID, ids)
	if err != nil {
		return nil, err
	}
	return &liveNPCStatus{effects: byChar[sheetUUID], deathRemovals: removed}, nil
}
