package pgmap_test

import (
	"context"
	"errors"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	pgmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/map"
	pgfs "github.com/422UR4H/HxH_RPG_System/pkg"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

type deleteMapDB struct {
	pgfs.IQuerier
	err error
}

func (db deleteMapDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, db.err
}

func TestDeleteMapConstraintErrors(t *testing.T) {
	for _, tt := range []struct {
		code, constraint string
		inUse            bool
	}{
		{"23503", "match_maps_map_uuid_fkey", true},
		{"23001", "match_maps_map_uuid_fkey", true},
		{"23503", "match_boards_map_uuid_fkey", true},
		{"23001", "match_boards_map_uuid_fkey", true},
		{"23001", "other_fkey", false},
		{"23505", "match_maps_map_uuid_fkey", false},
	} {
		t.Run(tt.code+"/"+tt.constraint, func(t *testing.T) {
			cause := &pgconn.PgError{Code: tt.code, ConstraintName: tt.constraint}
			repo := pgmap.NewRepository(deleteMapDB{err: cause})
			err := repo.DeleteMap(t.Context(), uuid.New())
			var want error = cause
			if tt.inUse {
				want = repository.ErrMapInUse
			}
			if !errors.Is(err, want) {
				t.Fatalf("erro = %v, esperado %v", err, want)
			}
		})
	}
}
