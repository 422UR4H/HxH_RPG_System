package game

import (
	"log"
	"sort"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// What a failed write left behind, and that the NEXT write of the same kind carries in its own
// transaction — so a failure heals itself on the next success instead of leaving the database
// wrong until a restart (controller ruling on Fix C, 2026-10-02). Both live on the Room, guarded
// by r.mu, and die with the process: after a restart the session is rebuilt from what IS on disk,
// which is then consistent with itself.
//
//   - unwrittenSheets: fichas com barras pendentes de gravação após ajuste manual,
//     remoção do Morto ou falha do PersistTurnClose. O próximo
//     fechamento as grava com as fichas que ele mesmo danificou; fora de turno, o
//     flushStatusEffects as leva na mesma transação das gravações de status; o end_match, na
//     dele. Só essas, nunca todas as fichas da sessão: gravar uma ficha que a partida não tocou
//     apagaria uma edição feita nela por REST nesse meio-tempo.
//   - unwrittenRoundEnds: rounds that ended at the table but whose end was not written (a failed
//     PersistRoundClose, a failed turn close plus a failed salvage, a change_scene whose old pair
//     was never a row or whose CloseSceneAndRound failed). The next write that could
//     give birth to the round the session is in now — a turn close, an ensure (master action,
//     regime change, change_scene), another round's end — writes them closed first, in its own
//     transaction: no round is ever born open next to a predecessor still open on disk.
//   - unwrittenStatusEffects: gravações de efeitos de status (aplicar, editar, remover) que
//     falharam, ou que um fechamento de turno falho devolveu. Vão na frente da próxima gravação
//     de status fora de turno, do próximo fechamento de turno ou do end_match, em ordem, e cada
//     uma descarta só o prefixo que copiou. Uma sala que fecha com elas pendentes registra no log.

// Cada marcação ganha uma referência própria, mesmo quando a ficha viva é a
// mesma. Outra conexão pode alterá-la enquanto o banco grava as cópias das barras.
type pendingSheet struct {
	sheet *csSheet.CharacterSheet
	// A marca de fora do turno congela as barras. Se o turno também
	// mudar a ficha, a nova marca leva a anterior até alguém confirmá-la.
	snapshot *appmatch.SheetStatusBars
	prior    *pendingSheet
}

// openingSheet guarda a marca e a Vida anteriores à primeira mudança da ficha no novo turno.
type openingSheet struct {
	before *pendingSheet
	hp     int
}

// sheetsToWriteLocked copia as marcas pendentes sob r.mu. No fechamento, deixa de fora
// as do novo turno. Uma cobrança que já substituiu a marca leva a barra atual.
func (r *Room) sheetsToWriteLocked(opening map[uuid.UUID]openingSheet) map[uuid.UUID]*pendingSheet {
	out := make(map[uuid.UUID]*pendingSheet, len(r.unwrittenSheets))
	for id, sh := range r.unwrittenSheets {
		if change, ok := opening[id]; ok {
			sh = change.before
		}
		if sh != nil {
			out[id] = sh
		}
	}
	return out
}

// closedSheetsLocked junta o dano do fechamento às pendências e copia as três barras.
// Enquanto o mestre fecha um turno, a corrente e os jogadores só podem alterar a Vida.
func (r *Room) closedSheetsLocked(
	damaged []matchsession.DamagedCharacter,
) (map[uuid.UUID]*pendingSheet, []appmatch.SheetStatusBars) {
	sheets := r.sheetsToWriteLocked(r.openingSheets)
	for _, d := range damaged {
		if d.Sheet != nil && sheets[d.CharacterID] == nil {
			sheets[d.CharacterID] = &pendingSheet{sheet: d.Sheet}
		}
	}
	bars := statusBarsLocked(sheets)
	for i, b := range bars {
		if change, ok := r.openingSheets[b.CharacterID]; ok {
			bars[i].Health = status.ReconstructBar(b.Health.GetMin(), change.hp, b.Health.GetMax())
		}
	}
	return sheets, bars
}

// markSheetsUnwrittenLocked remembers changed sheets for the next write. The
// caller must hold r.mu.
func (r *Room) markSheetsUnwrittenLocked(damaged []matchsession.DamagedCharacter) {
	for _, d := range damaged {
		if d.Sheet == nil {
			continue
		}
		if r.unwrittenSheets == nil {
			r.unwrittenSheets = make(map[uuid.UUID]*pendingSheet)
		}
		r.unwrittenSheets[d.CharacterID] = &pendingSheet{sheet: d.Sheet, snapshot: copyStatusBars(d.CharacterID, d.Sheet)}
		// Pendente por uma unidade de fora do turno: as barras vão com ela (N-1).
		delete(r.turnSheets, d.CharacterID)
		delete(r.openingSheets, d.CharacterID)
	}
}

// markTurnSheetsUnwrittenLocked guarda as fichas cujo HP mudou dentro de um turno e espera o
// fechamento dele. Se ainda havia barras de fora do turno, a recuperação leva
// só a marca anterior. Uma cobrança nova na própria ficha a substitui pela
// barra atual em markSheetsUnwrittenLocked.
// O chamador segura r.mu (escrita).
func (r *Room) markTurnSheetsUnwrittenLocked(damaged []matchsession.DamagedCharacter) {
	for _, d := range damaged {
		if d.Sheet == nil {
			continue
		}
		before, pending := r.unwrittenSheets[d.CharacterID]
		if _, seen := r.openingSheets[d.CharacterID]; r.openingSheets != nil && !seen {
			r.openingSheets[d.CharacterID] = openingSheet{before: before, hp: d.PreviousHP}
		}
		otherUnit := pending && !r.turnSheets[d.CharacterID]
		if r.unwrittenSheets == nil {
			r.unwrittenSheets = make(map[uuid.UUID]*pendingSheet)
		}
		next := &pendingSheet{sheet: d.Sheet}
		r.unwrittenSheets[d.CharacterID] = next
		if otherUnit {
			next.prior = before
			if before.prior != nil {
				next.prior = before.prior
			}
		} else {
			r.holdSheetForTurnLocked(d.CharacterID)
		}
	}
}

func (r *Room) holdSheetForTurnLocked(id uuid.UUID) {
	if r.turnSheets == nil {
		r.turnSheets = make(map[uuid.UUID]bool)
	}
	r.turnSheets[id] = true
}

// keepFailedTurnSheetsLocked deixa as barras copiadas no fechamento de A
// para a próxima gravação. Inclui o dano de testes, que não aparece nos
// danos da resolução. A ficha viva já pode ter recebido o tratamento de B.
func (r *Room) keepFailedTurnSheetsLocked(sheets map[uuid.UUID]*pendingSheet, bars []appmatch.SheetStatusBars) {
	for i := range bars {
		id := bars[i].CharacterID
		mark := sheets[id]
		failed := &pendingSheet{sheet: mark.sheet, snapshot: &bars[i]}
		current := r.unwrittenSheets[id]
		if current == nil || current == mark {
			if r.unwrittenSheets == nil {
				r.unwrittenSheets = make(map[uuid.UUID]*pendingSheet)
			}
			r.unwrittenSheets[id] = failed
		} else {
			// B pode ter mudado a ficha antes ou durante a gravação. Se
			// uma cobrança substituiu a marca de A, mantenha a mais nova.
			change, opened := r.openingSheets[id]
			if !opened || (change.before != nil && change.before != mark) {
				continue
			}
			current.prior = failed
		}
		delete(r.turnSheets, id)
	}
	r.openingSheets = nil
}

// Se o fechamento levou uma sobra de falha na mesma ficha, só o novo turno
// continua pendente. Uma cobrança posterior tem marca própria e vai com o relógio.
func (r *Room) forgetClosedSheetsLocked(written map[uuid.UUID]*pendingSheet) {
	r.forgetSheetsWrittenLocked(written)
	for id, change := range r.openingSheets {
		if change.before != nil && change.before == written[id] {
			r.holdSheetForTurnLocked(id)
		}
	}
	r.openingSheets = nil
}

// forgetSheetsWrittenLocked drops the sheets a successful close just wrote. The caller must hold
// r.mu.
// Uma marca refeita enquanto o banco gravava (outra conexão mudou a ficha) fica pendente, e com
// ela a marca de turno.
func (r *Room) forgetSheetsWrittenLocked(written map[uuid.UUID]*pendingSheet) {
	for id, mark := range written {
		current := r.unwrittenSheets[id]
		if current != nil && current.prior == mark {
			// Outra gravação quitou a pendência antiga. A mudança do turno
			// continua na fila, mesmo se ocorreu durante a gravação.
			current.prior = nil
			r.holdSheetForTurnLocked(id)
			if change, ok := r.openingSheets[id]; ok && change.before == mark {
				change.before = nil
				r.openingSheets[id] = change
			}
		}
		if current == mark {
			delete(r.unwrittenSheets, id)
			delete(r.openingSheets, id)
			delete(r.turnSheets, id)
		}
	}
}

// statusBarsLocked copies the three bars of each sheet, one entry per sheet in id order, for the
// turn's own transaction (TurnCloseData.StatusBars). The caller must hold r.mu: the sheets are the
// session's. A sheet missing one of its bars is left out and logged — writing a zero in its place
// would wipe the row.
func statusBarsLocked(sheets map[uuid.UUID]*pendingSheet) []appmatch.SheetStatusBars {
	return collectStatusBarsLocked(sheets, false)
}

func collectStatusBarsLocked(sheets map[uuid.UUID]*pendingSheet, recoverPrior bool) []appmatch.SheetStatusBars {
	if len(sheets) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(sheets))
	for id := range sheets {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	out := make([]appmatch.SheetStatusBars, 0, len(ids))
	for _, id := range ids {
		sh := sheets[id]
		bars := sh.snapshot
		if !recoverPrior || bars == nil {
			bars = copyStatusBars(id, sh.sheet)
		}
		if bars != nil {
			out = append(out, *bars)
		}
	}
	return out
}

func copyStatusBars(id uuid.UUID, sheet *csSheet.CharacterSheet) *appmatch.SheetStatusBars {
	bars := sheet.GetAllStatusBar()
	health, stamina, aura := bars[enum.Health], bars[enum.Stamina], bars[enum.Aura]
	if health == nil || stamina == nil || aura == nil {
		log.Printf("sheet %s has no %s/%s/%s bar — its HP after the close is NOT written",
			id, enum.Health, enum.Stamina, enum.Aura)
		return nil
	}
	return &appmatch.SheetStatusBars{
		CharacterID: id,
		Health:      status.ReconstructBar(health.GetMin(), health.GetCurrent(), health.GetMax()),
		Stamina:     status.ReconstructBar(stamina.GetMin(), stamina.GetCurrent(), stamina.GetMax()),
		Aura:        status.ReconstructBar(aura.GetMin(), aura.GetCurrent(), aura.GetMax()),
	}
}

// unwrittenRoundEndsLocked copies the round ends still waiting for a write. The caller must hold
// r.mu (read or write).
func (r *Room) unwrittenRoundEndsLocked() []appmatch.RoundEnd {
	return append([]appmatch.RoundEnd(nil), r.unwrittenRoundEnds...)
}

// markRoundEndUnwrittenLocked remembers a round end whose write failed (snapshots), once. The
// caller must hold r.mu.
func (r *Room) markRoundEndUnwrittenLocked(end appmatch.RoundEnd) {
	for _, e := range r.unwrittenRoundEnds {
		if e.Round.GetID() == end.Round.GetID() {
			return
		}
	}
	r.unwrittenRoundEnds = append(r.unwrittenRoundEnds, end)
}

// forgetRoundEndsWrittenLocked drops the round ends a successful write just carried. Compared by
// round id: an end marked while that write was in flight stays. The caller must hold r.mu.
func (r *Room) forgetRoundEndsWrittenLocked(written []appmatch.RoundEnd) {
	if len(written) == 0 {
		return
	}
	done := make(map[uuid.UUID]bool, len(written))
	for _, e := range written {
		done[e.Round.GetID()] = true
	}
	kept := r.unwrittenRoundEnds[:0]
	for _, e := range r.unwrittenRoundEnds {
		if !done[e.Round.GetID()] {
			kept = append(kept, e)
		}
	}
	r.unwrittenRoundEnds = kept
}

// markRoundPersistedIfActiveLocked tells the session its active round is a row, if the round a
// write just made a row is still the active one — a later command may already have moved on, and
// then the new active round is not a row yet. The caller must hold r.mu for writing.
func markRoundPersistedIfActiveLocked(sess *matchsession.MatchSession, written uuid.UUID) {
	if active := sess.GetActiveRound(); active != nil && active.GetID() == written {
		sess.MarkRoundPersisted()
	}
}
