package pgskilltest

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// O teste mantém o formato das demais rolagens. Aqui a âncora é a ocorrência,
// inclusive numa busca sem ação ou com o mesmo dado contra vários alvos.
type observationCheck struct {
	ID          uuid.UUID       `json:"id"`
	CharacterID uuid.UUID       `json:"characterId"`
	ActionID    uuid.UUID       `json:"actionId,omitzero"`
	TickID      uuid.UUID       `json:"tickId,omitzero"`
	Body        json.RawMessage `json:"body"`
}

type readingBody struct {
	TargetID uuid.UUID        `json:"targetId"`
	Grade    string           `json:"grade"`
	Check    observationCheck `json:"check"`
}

type observationBody struct {
	StatusBias       int               `json:"statusBias,omitempty"`
	GradeCuts        [3]int            `json:"gradeCuts,omitzero"`
	Stealth          *observationCheck `json:"stealth,omitempty"`
	Readings         []readingBody     `json:"readings,omitempty"`
	TurnNotPersisted bool              `json:"turnNotPersisted,omitempty"`
}

func encodeObservationCheck(c *skilltest.Check) (observationCheck, error) {
	body, err := encodeCheck(c)
	return observationCheck{
		ID: c.ID, CharacterID: c.CharacterID, ActionID: c.Origin.ActionID, TickID: c.Origin.TickID, Body: body,
	}, err
}

func (b observationCheck) check() (skilltest.Check, error) {
	c := skilltest.Check{ID: b.ID, CharacterID: b.CharacterID}
	err := decodeCheck(b.Body, &c)
	c.Origin.ActionID, c.Origin.TickID = b.ActionID, b.TickID
	return c, err
}

func encodeObservation(o *skilltest.Observation) ([]byte, error) {
	b := observationBody{TurnNotPersisted: o.TurnNotPersisted, StatusBias: o.StatusBias, GradeCuts: o.GradeCuts}
	if o.Stealth != nil {
		test, err := encodeObservationCheck(o.Stealth)
		if err != nil {
			return nil, err
		}
		b.Stealth = &test
	}
	for i := range o.Readings {
		r := &o.Readings[i]
		test, err := encodeObservationCheck(&r.Check)
		if err != nil {
			return nil, err
		}
		b.Readings = append(b.Readings, readingBody{TargetID: r.TargetID, Grade: r.Grade, Check: test})
	}
	return json.Marshal(b)
}

func decodeObservation(raw []byte, o *skilltest.Observation) error {
	var b observationBody
	if err := json.Unmarshal(raw, &b); err != nil {
		return err
	}
	o.TurnNotPersisted = b.TurnNotPersisted
	o.StatusBias, o.GradeCuts = b.StatusBias, b.GradeCuts
	if b.Stealth != nil {
		c, err := b.Stealth.check()
		if err != nil {
			return err
		}
		o.Stealth = &c
	}
	for _, r := range b.Readings {
		c, err := r.Check.check()
		if err != nil {
			return err
		}
		o.Readings = append(o.Readings, skilltest.Reading{TargetID: r.TargetID, Grade: r.Grade, Check: c})
	}
	return nil
}

// SaveObservations troca a lista completa de cada ocorrência na mesma transação.
// Dentro de PersistTurnClose, Begin cria um ponto de restauração no fechamento.
func (r *Repository) SaveObservations(ctx context.Context, obs []skilltest.Observation) error {
	if len(obs) == 0 {
		return nil
	}
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("iniciar gravação de observações: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i := range obs {
		if err := writeObservation(ctx, tx, &obs[i]); err != nil {
			return fmt.Errorf("gravar observação %s: %w", obs[i].ID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("confirmar gravação de observações: %w", err)
	}
	return nil
}

func writeObservation(ctx context.Context, tx pgx.Tx, o *skilltest.Observation) error {
	if o.Kind != "stealth" && (o.Stealth != nil || len(o.Grants) > 0) {
		return fmt.Errorf("somente a Furtividade aceita CD própria ou concessões")
	}
	body, err := encodeObservation(o)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO perception_observations AS o
			(uuid, match_uuid, turn_uuid, action_uuid, actor_uuid, effect_uuid, kind, occurred_at, everyone, body)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (uuid) DO UPDATE SET everyone = EXCLUDED.everyone, body = EXCLUDED.body
		WHERE o.match_uuid = EXCLUDED.match_uuid AND o.actor_uuid = EXCLUDED.actor_uuid
		  AND o.kind = EXCLUDED.kind AND o.occurred_at = EXCLUDED.occurred_at
		  AND o.effect_uuid IS NOT DISTINCT FROM EXCLUDED.effect_uuid`,
		o.ID, o.MatchID, nilUUID(o.TurnID), nilUUID(o.ActionID), o.ActorID, nilUUID(o.EffectID),
		o.Kind, o.At.Truncate(time.Microsecond), o.Everyone, body)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("identidade da observação divergente")
	}
	if o.Kind != "stealth" {
		return nil
	}
	if _, err := tx.Exec(ctx, `DELETE FROM perception_grants WHERE observation_uuid = $1`, o.ID); err != nil {
		return err
	}
	for id, at := range o.Grants {
		if _, err := tx.Exec(ctx, `
			INSERT INTO perception_grants (match_uuid, observation_uuid, player_uuid, granted_at)
			VALUES ($1,$2,$3,$4)`, o.MatchID, o.ID, id, at.Truncate(time.Microsecond)); err != nil {
			return err
		}
	}
	return nil
}

// CurrentObservations traz a última Furtividade de cada efeito da partida. A
// sessão cruza os resultados com os efeitos ativos. Regravar uma tentativa
// anterior não muda sua posição, nem se as duas tiverem o mesmo instante.
func (r *Repository) CurrentObservations(ctx context.Context, matchID uuid.UUID) ([]skilltest.Observation, error) {
	return r.observations(ctx, matchID, `
		SELECT DISTINCT ON (effect_uuid) * FROM perception_observations
		WHERE match_uuid = $1 AND kind = 'stealth' AND effect_uuid IS NOT NULL
		ORDER BY effect_uuid, occurred_at DESC, sequence DESC`)
}

func (r *Repository) ListObservationsForMatch(ctx context.Context, matchID uuid.UUID) ([]skilltest.Observation, error) {
	return r.observations(ctx, matchID, `SELECT * FROM perception_observations WHERE match_uuid = $1`)
}

func (r *Repository) observations(ctx context.Context, matchID uuid.UUID, source string) ([]skilltest.Observation, error) {
	rows, err := r.q.Query(ctx, `
		SELECT o.uuid, o.turn_uuid, o.action_uuid, o.actor_uuid, o.effect_uuid, o.kind, o.occurred_at,
			o.everyone, o.body, (SELECT jsonb_object_agg(g.player_uuid, g.granted_at)
				FROM perception_grants g WHERE g.observation_uuid = o.uuid)
		FROM (`+source+`) o ORDER BY o.occurred_at, o.sequence`, matchID)
	if err != nil {
		return nil, fmt.Errorf("consultar observações: %w", err)
	}
	defer rows.Close()
	var out []skilltest.Observation
	for rows.Next() {
		o := skilltest.Observation{MatchID: matchID}
		var turn, action, effect uuid.NullUUID
		var body []byte
		if err := rows.Scan(&o.ID, &turn, &action, &o.ActorID, &effect, &o.Kind, &o.At, &o.Everyone, &body, &o.Grants); err != nil {
			return nil, fmt.Errorf("ler observação: %w", err)
		}
		o.TurnID, o.ActionID, o.EffectID = turn.UUID, action.UUID, effect.UUID
		o.At = o.At.UTC()
		for id, at := range o.Grants {
			o.Grants[id] = at.UTC()
		}
		if err := decodeObservation(body, &o); err != nil {
			return nil, fmt.Errorf("ler testes da observação %s: %w", o.ID, err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listar observações: %w", err)
	}
	return out, nil
}
