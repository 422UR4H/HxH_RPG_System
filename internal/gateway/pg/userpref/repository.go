// internal/gateway/pg/userpref/repository.go
package pguserpref

import (
	"context"
	"errors"
	"fmt"

	pgfs "github.com/422UR4H/HxH_RPG_System/pkg"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Repository persiste as preferências do usuário (tabela user_preferences). q é o pool ou uma
// transação.
type Repository struct {
	q pgfs.IQuerier
}

func NewRepository(q pgfs.IQuerier) *Repository {
	return &Repository{q: q}
}

// SkillTestRollMissing é o padrão de "rolar quem falta" ao concluir um lote de testes. Quem
// nunca mexeu na preferência (sem linha) fica com o padrão ligado.
func (r *Repository) SkillTestRollMissing(ctx context.Context, userUUID uuid.UUID) (bool, error) {
	var v bool
	err := r.q.QueryRow(ctx,
		`SELECT skill_test_roll_missing FROM user_preferences WHERE user_uuid = $1`, userUUID).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read skill test roll missing preference: %w", err)
	}
	return v, nil
}

// SetSkillTestRollMissing grava a preferência (upsert).
func (r *Repository) SetSkillTestRollMissing(ctx context.Context, userUUID uuid.UUID, v bool) error {
	const q = `
		INSERT INTO user_preferences (user_uuid, skill_test_roll_missing, updated_at)
		VALUES ($1, $2, now())
		ON CONFLICT (user_uuid) DO UPDATE SET
			skill_test_roll_missing = EXCLUDED.skill_test_roll_missing, updated_at = now()
	`
	if _, err := r.q.Exec(ctx, q, userUUID, v); err != nil {
		return fmt.Errorf("set skill test roll missing preference: %w", err)
	}
	return nil
}
