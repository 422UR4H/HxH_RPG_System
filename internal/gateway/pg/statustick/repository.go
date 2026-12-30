// internal/gateway/pg/statustick/repository.go
package pgstatustick

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	pgfs "github.com/422UR4H/HxH_RPG_System/pkg"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Repository persiste o livro de cobranças dos status (status_ticks, E5).
type Repository struct {
	q pgfs.IQuerier
}

func NewRepository(q pgfs.IQuerier) *Repository {
	return &Repository{q: q}
}

// Formato de armazenamento do body (JSON camelCase, tags próprias): o domínio não carrega tags.
type lossBody struct {
	At time.Time `json:"at"` // o segundo da história (ingênuo, gravado em UTC)
	HP int       `json:"hp"`
}

type characterBody struct {
	CharacterID uuid.UUID  `json:"characterId"`
	Losses      []lossBody `json:"losses,omitempty"`
	Died        bool       `json:"died,omitempty"`
	ColdDeath   bool       `json:"coldDeath,omitempty"`
	// DiedAt (ingênuo, UTC) e DeathEffectID: o segundo da morte e o Morto que a cobrança pôs.
	DiedAt        *time.Time `json:"diedAt,omitempty"`
	DeathEffectID *uuid.UUID `json:"deathEffectId,omitempty"`
}

type chargeBody struct {
	Characters []characterBody `json:"characters"`
}

// naive entrega o horário como relógio de parede UTC: story_from/story_to são TIMESTAMP (sem
// fuso), e o valor gravado nunca pode depender do TimeZone da sessão (como o relógio).
func naive(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), u.Hour(), u.Minute(), u.Second(), u.Nanosecond(), time.UTC)
}

func naivePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	at := naive(*t)
	return &at
}

func encodeBody(cs []statustick.CharacterCharge) ([]byte, error) {
	body := chargeBody{Characters: make([]characterBody, 0, len(cs))}
	for _, c := range cs {
		cb := characterBody{CharacterID: c.CharacterID, ColdDeath: c.ColdDeath, Died: c.Died, DeathEffectID: c.DeathEffectID}
		if c.DiedAt != nil {
			at := naive(*c.DiedAt)
			cb.DiedAt = &at
		}
		for _, l := range c.Losses {
			cb.Losses = append(cb.Losses, lossBody{At: naive(l.At), HP: l.HP})
		}
		body.Characters = append(body.Characters, cb)
	}
	return json.Marshal(body)
}

func decodeBody(raw []byte) ([]statustick.CharacterCharge, error) {
	var body chargeBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	var out []statustick.CharacterCharge
	for _, cb := range body.Characters {
		c := statustick.CharacterCharge{CharacterID: cb.CharacterID, ColdDeath: cb.ColdDeath, Died: cb.Died, DeathEffectID: cb.DeathEffectID}
		if cb.DiedAt != nil {
			at := naive(*cb.DiedAt)
			c.DiedAt = &at
		}
		for _, l := range cb.Losses {
			c.Losses = append(c.Losses, statustick.Loss{At: naive(l.At), HP: l.HP})
		}
		out = append(out, c)
	}
	return out, nil
}

// WriteTx grava cobranças e devoluções na transação de quem chama (o fechamento de turno, de
// round, o Save do relógio, a troca de cena): a cobrança e o que ela mudou ficam duráveis juntos
// ou não ficam ("um comando do mestre, uma transação").
//
// As cobranças entram por uuid e uma que já está gravada não muda (uma gravação que se cura na
// próxima não duplica); a de uma partida que já não existe é pulada. Depois, as linhas de
// refunded ainda não devolvidas ganham refunded_at — inclusive uma cobrança gravada nesta mesma
// chamada.
func WriteTx(
	ctx context.Context, tx pgx.Tx, charges []statustick.Charge, refunded []uuid.UUID, refundedAt time.Time,
) error {
	const q = `
		INSERT INTO status_ticks
			(uuid, match_uuid, scene_uuid, round_uuid, cause, story_from, story_to, body, refunded_at, created_at, last_activity_at, previous_empty_since)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12
		WHERE EXISTS (SELECT 1 FROM matches WHERE uuid = $2)
		ON CONFLICT (uuid) DO NOTHING
	`
	for i := range charges {
		c := &charges[i]
		body, err := encodeBody(c.Characters)
		if err != nil {
			return fmt.Errorf("marshal status tick %s: %w", c.ID, err)
		}
		var refundedAtCol *time.Time
		if c.RefundedAt != nil {
			r := c.RefundedAt.UTC()
			refundedAtCol = &r
		}
		if _, err := tx.Exec(ctx, q, c.ID, c.MatchID, c.SceneID, c.RoundID, string(c.Cause),
			naive(c.From), naive(c.To), body, refundedAtCol, c.CreatedAt.UTC(), naivePtr(c.LastActivityAt), naivePtr(c.PreviousEmptySince)); err != nil {
			return fmt.Errorf("insert status tick %s: %w", c.ID, err)
		}
	}
	if len(refunded) > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE status_ticks SET refunded_at = $1 WHERE uuid = ANY($2) AND refunded_at IS NULL`,
			refundedAt.UTC(), refunded,
		); err != nil {
			return fmt.Errorf("refund status ticks: %w", err)
		}
	}
	return nil
}

// WriteTx é o mesmo que a função do pacote (q não é usado: a transação é de quem chama).
func (r *Repository) WriteTx(
	ctx context.Context, tx pgx.Tx, charges []statustick.Charge, refunded []uuid.UUID, refundedAt time.Time,
) error {
	return WriteTx(ctx, tx, charges, refunded, refundedAt)
}

// ListAfter devolve as cobranças não devolvidas da partida com story_to depois de `after` (as
// que a sessão guarda em memória: depois do limite do relógio, E5), por story_to.
func (r *Repository) ListAfter(ctx context.Context, matchID uuid.UUID, after time.Time) ([]statustick.Charge, error) {
	return r.list(ctx, `
		WHERE match_uuid = $1 AND refunded_at IS NULL AND story_to > $2
		ORDER BY story_to, created_at, uuid`, matchID, naive(after))
}

// ListForMatch devolve todas as cobranças da partida, devolvidas inclusive (para o histórico),
// por created_at.
func (r *Repository) ListForMatch(ctx context.Context, matchID uuid.UUID) ([]statustick.Charge, error) {
	return r.list(ctx, `
		WHERE match_uuid = $1
		ORDER BY created_at, uuid`, matchID)
}

func (r *Repository) list(ctx context.Context, where string, args ...any) ([]statustick.Charge, error) {
	rows, err := r.q.Query(ctx, `
		SELECT uuid, match_uuid, scene_uuid, round_uuid, cause, story_from, story_to, body,
		       refunded_at, created_at, last_activity_at, previous_empty_since
		FROM status_ticks `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list status ticks: %w", err)
	}
	defer rows.Close()
	out := []statustick.Charge{}
	for rows.Next() {
		var c statustick.Charge
		var cause string
		var body []byte
		if err := rows.Scan(&c.ID, &c.MatchID, &c.SceneID, &c.RoundID, &cause, &c.From, &c.To, &body,
			&c.RefundedAt, &c.CreatedAt, &c.LastActivityAt, &c.PreviousEmptySince); err != nil {
			return nil, fmt.Errorf("scan status tick: %w", err)
		}
		c.Cause = statustick.Cause(cause)
		c.From, c.To, c.CreatedAt = naive(c.From), naive(c.To), c.CreatedAt.UTC()
		if c.RefundedAt != nil {
			u := c.RefundedAt.UTC()
			c.RefundedAt = &u
		}
		if c.Characters, err = decodeBody(body); err != nil {
			return nil, fmt.Errorf("decode status tick %s: %w", c.ID, err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate status ticks: %w", err)
	}
	return out, nil
}

var _ appmatch.IStatusTickRepository = (*Repository)(nil)
