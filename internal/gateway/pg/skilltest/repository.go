// internal/gateway/pg/skilltest/repository.go
package pgskilltest

import (
	"context"
	"fmt"
	pgcancelledaction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/cancelledaction"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
	"slices"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	pgfs "github.com/422UR4H/HxH_RPG_System/pkg"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Repository persiste os lotes de testes (skill_test_batches, skill_tests, skill_test_viewers).
//
// q é o pool ou uma transação já aberta: Write abre a própria transação sobre q, que vira
// savepoint quando q é uma pgx.Tx — o mesmo código roda sozinho ou dentro do fechamento de turno.
type Repository struct {
	q pgfs.IQuerier
}

func NewRepository(q pgfs.IQuerier) *Repository {
	return &Repository{q: q}
}

// Write grava, numa transação só, os efeitos de status e as barras (pgstatuseffect.Write) e
// depois cada lote: ou tudo ou nada.
//
// O lote é um retrato (D4): o upsert só vale se a version que chega é maior que a gravada, então
// um retrato velho nunca sobrescreve um novo (e, nesse caso, os testes dele também não são
// tocados). Os testes são upsert por uuid, com o body inteiro trocado; os viewers entram com
// ON CONFLICT DO NOTHING (a primeira concessão fica). Um lote cuja partida já não existe é
// pulado, e um teste cuja ficha já não existe também, sem erro (o mesmo que os efeitos de
// status fazem com a ficha apagada).
func (r *Repository) Write(
	ctx context.Context, batches []skilltest.Batch, ops []statuseffect.Write, bars []appmatch.SheetStatusBars,
	auto appmatch.AutomaticWrites,
) error {
	if len(batches) == 0 && len(ops) == 0 && len(bars) == 0 && auto.Empty() {
		return nil
	}
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin skill test write: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx) // no-op depois do Commit
	}()

	if err := pgstatuseffect.NewRepository(tx).Write(ctx, ops, bars); err != nil {
		return err
	}
	for i := range batches {
		if err := writeBatch(ctx, tx, &batches[i]); err != nil {
			return err
		}
	}
	// A cobrança pendente (livro, testes, canceladas) vai com os efeitos dela, nesta transação.
	if err := WriteAutomaticWritesTx(ctx, tx, auto.MatchID, auto); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit skill test write: %w", err)
	}
	return nil
}

// WriteAutomaticWritesTx grava, na transação tx, o que uma cobrança deixou além dos efeitos: as
// linhas do livro (e as devolvidas), os testes automáticos (o contêiner antes: a linha do livro
// vem primeiro) e as ações que a morte tirou da fila. Idempotente: uma gravação que se cura
// depois de uma falha não duplica nada.
func WriteAutomaticWritesTx(ctx context.Context, tx pgx.Tx, matchID uuid.UUID, w appmatch.AutomaticWrites) error {
	if len(w.Charges) > 0 || len(w.Refunded) > 0 {
		if err := pgstatustick.WriteTx(ctx, tx, w.Charges, w.Refunded, w.RefundedAt); err != nil {
			return fmt.Errorf("status ticks: %w", err)
		}
		if err := raiseChargedThroughTx(ctx, tx, matchID, w); err != nil {
			return err
		}
	}
	if len(w.Tests) > 0 {
		if err := WriteAutomaticTx(ctx, tx, matchID, w.Tests); err != nil {
			return fmt.Errorf("automatic tests: %w", err)
		}
	}
	if len(w.CancelledActions) > 0 {
		cas := pgcancelledaction.NewRepository(tx)
		for i := range w.CancelledActions {
			if err := cas.Insert(ctx, w.CancelledActions[i]); err != nil {
				return fmt.Errorf("charge cancelled action %d: %w", i, err)
			}
		}
	}
	return nil
}

// raiseChargedThroughTx leva a marca "cobrado até" de match_clocks junto das cobranças gravadas
// (I-2 da revisão final): todo gravador de uma cobrança — não só os que gravam o relógio — sobe a
// marca se o último segundo com atividade ultrapassa o retrato. Reentregar uma cobrança
// conhecida preserva o recuo feito em sua cauda vazia.
func raiseChargedThroughTx(ctx context.Context, tx pgx.Tx, matchID uuid.UUID, w appmatch.AutomaticWrites) error {
	var latest *statustick.Charge
	for i := range w.Charges {
		c := &w.Charges[i]
		if c.RefundedAt != nil || slices.Contains(w.Refunded, c.ID) {
			continue
		}
		if latest == nil || c.ActivityEnd().After(latest.ActivityEnd()) {
			latest = c
		}
	}
	if latest == nil {
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE match_clocks SET
		   charged_through = CASE WHEN $2 <= COALESCE(charged_through, story_at)
		     THEN COALESCE(charged_through, story_at) ELSE $3 END,
		   empty_since = GREATEST(COALESCE(empty_since, charged_through, story_at), $2)
		 WHERE match_uuid = $1`,
		matchID, latest.ActivityEnd().UTC(), latest.To.UTC()); err != nil {
		return fmt.Errorf("raise charged_through: %w", err)
	}
	return nil
}

func writeBatch(ctx context.Context, tx pgx.Tx, b *skilltest.Batch) error {
	body, err := encodeBatch(*b)
	if err != nil {
		return fmt.Errorf("marshal skill test batch %s: %w", b.ID, err)
	}
	// SELECT ... WHERE EXISTS: a partida apagada com a sessão ainda a segurando não grava nada,
	// em vez de a FK recusar a transação inteira. O WHERE do DO UPDATE é o "só se for mais novo":
	// sem linha afetada, o retrato é velho (ou a partida sumiu) e os testes não são tocados.
	const q = `
		INSERT INTO skill_test_batches
			(uuid, match_uuid, scene_uuid, round_uuid, turn_uuid, version, concluded_at, body, created_at)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9
		WHERE EXISTS (SELECT 1 FROM matches WHERE uuid = $2)
		ON CONFLICT (uuid) DO UPDATE SET
			turn_uuid = EXCLUDED.turn_uuid, version = EXCLUDED.version,
			concluded_at = EXCLUDED.concluded_at, body = EXCLUDED.body
		WHERE skill_test_batches.version < EXCLUDED.version
	`
	tag, err := tx.Exec(ctx, q, b.ID, b.MatchID, b.SceneID, b.RoundID, b.TurnID, b.Version,
		utcPtr(b.ConcludedAt), body, b.CreatedAt.UTC())
	if err != nil {
		return fmt.Errorf("upsert skill test batch %s: %w", b.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	var stuns []skilltest.Check
	for i, c := range b.Checks {
		if err := writeCheck(ctx, tx, b, i, c); err != nil {
			return err
		}
		if c.Consequence != nil && c.Consequence.Stun != nil {
			stuns = append(stuns, *c.Consequence.Stun)
		}
	}
	// O atordoamento da falha de um teste (Consequence.Stun, fora do corpo do teste) é um teste
	// automático que mora no lote: gravado depois dele, na mesma transação, com os leitores que a
	// sala fixou. O histórico o relê por ListAutomaticForMatch (BatchID).
	if len(stuns) > 0 {
		if err := WriteAutomaticTx(ctx, tx, b.MatchID, stuns); err != nil {
			return err
		}
	}
	return nil
}

func writeCheck(ctx context.Context, tx pgx.Tx, b *skilltest.Batch, ordinal int, c *skilltest.Check) error {
	body, err := encodeCheck(c)
	if err != nil {
		return fmt.Errorf("marshal skill test %s: %w", c.ID, err)
	}
	const q = `
		INSERT INTO skill_tests (uuid, batch_uuid, match_uuid, character_sheet_uuid, ordinal, state, body)
		SELECT $1, $2, $3, $4, $5, $6, $7
		WHERE EXISTS (SELECT 1 FROM character_sheets WHERE uuid = $4)
		ON CONFLICT (uuid) DO UPDATE SET
			ordinal = EXCLUDED.ordinal, state = EXCLUDED.state, body = EXCLUDED.body
	`
	tag, err := tx.Exec(ctx, q, c.ID, b.ID, b.MatchID, c.CharacterID, ordinal, string(c.State), body)
	if err != nil {
		return fmt.Errorf("upsert skill test %s: %w", c.ID, err)
	}
	if tag.RowsAffected() == 0 { // ficha apagada: o teste é pulado
		return nil
	}
	return writeViewers(ctx, tx, b.MatchID, c)
}

// writeViewers grava os leitores do teste; quem já foi concedido fica (a primeira concessão vale).
func writeViewers(ctx context.Context, tx pgx.Tx, matchID uuid.UUID, c *skilltest.Check) error {
	// Um jogador que já não existe é pulado, como a ficha.
	const qv = `
		INSERT INTO skill_test_viewers (test_uuid, player_uuid, match_uuid, granted_at)
		SELECT $1, $2, $3, $4
		WHERE EXISTS (SELECT 1 FROM users WHERE uuid = $2)
		ON CONFLICT (test_uuid, player_uuid) DO NOTHING
	`
	for _, v := range c.Viewers {
		if _, err := tx.Exec(ctx, qv, c.ID, v.PlayerID, matchID, v.GrantedAt.UTC()); err != nil {
			return fmt.Errorf("insert viewer of skill test %s: %w", c.ID, err)
		}
	}
	return nil
}

// LoadOpen devolve os lotes não concluídos da partida, por created_at, com os testes na ordem
// original e cada um com os viewers.
func (r *Repository) LoadOpen(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Batch, error) {
	return r.load(ctx, matchUUID, true)
}

// ListForMatch devolve todos os lotes da partida, do mesmo jeito (para o histórico).
func (r *Repository) ListForMatch(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Batch, error) {
	return r.load(ctx, matchUUID, false)
}

func (r *Repository) load(ctx context.Context, matchUUID uuid.UUID, onlyOpen bool) ([]skilltest.Batch, error) {
	where := ""
	if onlyOpen {
		where = " AND concluded_at IS NULL"
	}
	rows, err := r.q.Query(ctx, `
		SELECT uuid, scene_uuid, round_uuid, turn_uuid, body
		FROM skill_test_batches
		WHERE match_uuid = $1`+where+`
		ORDER BY created_at, uuid`, matchUUID)
	if err != nil {
		return nil, fmt.Errorf("list skill test batches: %w", err)
	}
	defer rows.Close()

	out := []skilltest.Batch{}
	for rows.Next() {
		b := skilltest.Batch{MatchID: matchUUID}
		var body []byte
		if err := rows.Scan(&b.ID, &b.SceneID, &b.RoundID, &b.TurnID, &body); err != nil {
			return nil, fmt.Errorf("scan skill test batch: %w", err)
		}
		if err := decodeBatch(body, &b); err != nil {
			return nil, fmt.Errorf("decode skill test batch %s: %w", b.ID, err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate skill test batches: %w", err)
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}

	ids := make([]uuid.UUID, len(out))
	index := make(map[uuid.UUID]int, len(out))
	for i := range out {
		ids[i] = out[i].ID
		index[out[i].ID] = i
	}
	checks, err := r.loadChecks(ctx, ids)
	if err != nil {
		return nil, err
	}
	for batchID, list := range checks {
		out[index[batchID]].Checks = list
	}
	return out, nil
}

// loadChecks lê os testes pedidos nos lotes; os automáticos que moram num lote (o atordoamento
// da falha) ficam de fora: são lidos por ListAutomaticForMatch.
func (r *Repository) loadChecks(ctx context.Context, batchIDs []uuid.UUID) (map[uuid.UUID][]*skilltest.Check, error) {
	rows, err := r.q.Query(ctx, `
		SELECT uuid, batch_uuid, character_sheet_uuid, body
		FROM skill_tests
		WHERE batch_uuid = ANY($1) AND origin_kind <> 'automatic'
		ORDER BY batch_uuid, ordinal`, batchIDs)
	if err != nil {
		return nil, fmt.Errorf("list skill tests: %w", err)
	}
	defer rows.Close()

	out := map[uuid.UUID][]*skilltest.Check{}
	byID := map[uuid.UUID]*skilltest.Check{}
	var testIDs []uuid.UUID
	for rows.Next() {
		c := &skilltest.Check{}
		var batchID uuid.UUID
		var body []byte
		if err := rows.Scan(&c.ID, &batchID, &c.CharacterID, &body); err != nil {
			return nil, fmt.Errorf("scan skill test: %w", err)
		}
		if err := decodeCheck(body, c); err != nil {
			return nil, fmt.Errorf("decode skill test %s: %w", c.ID, err)
		}
		out[batchID] = append(out[batchID], c)
		byID[c.ID] = c
		testIDs = append(testIDs, c.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate skill tests: %w", err)
	}
	rows.Close()
	if len(testIDs) == 0 {
		return out, nil
	}

	if err := r.attachViewers(ctx, testIDs, byID); err != nil {
		return nil, err
	}
	return out, nil
}

// attachViewers carrega os leitores dos testes e os põe em cada um (por granted_at).
func (r *Repository) attachViewers(ctx context.Context, testIDs []uuid.UUID, byID map[uuid.UUID]*skilltest.Check) error {
	vrows, err := r.q.Query(ctx, `
		SELECT test_uuid, player_uuid, granted_at
		FROM skill_test_viewers
		WHERE test_uuid = ANY($1)
		ORDER BY granted_at, player_uuid`, testIDs)
	if err != nil {
		return fmt.Errorf("list skill test viewers: %w", err)
	}
	defer vrows.Close()
	for vrows.Next() {
		var testID uuid.UUID
		var v skilltest.Viewer
		if err := vrows.Scan(&testID, &v.PlayerID, &v.GrantedAt); err != nil {
			return fmt.Errorf("scan skill test viewer: %w", err)
		}
		v.GrantedAt = v.GrantedAt.UTC()
		byID[testID].Viewers = append(byID[testID].Viewers, v)
	}
	if err := vrows.Err(); err != nil {
		return fmt.Errorf("iterate skill test viewers: %w", err)
	}
	return nil
}
