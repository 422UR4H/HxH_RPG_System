//go:build integration

package pguserpref_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pguserpref "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/userpref"
)

func TestUserPreferences(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pguserpref.NewRepository(pool)
	ctx := context.Background()

	t.Run("default true", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		user := uuid.MustParse(pgtest.InsertTestUser(t, pool, "pref1", "pref1@test.com", "pass"))
		got, err := repo.SkillTestRollMissing(ctx, user)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if !got {
			t.Fatal("roll missing = false with no row, want true")
		}
	})

	t.Run("set and read", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		user := uuid.MustParse(pgtest.InsertTestUser(t, pool, "pref2", "pref2@test.com", "pass"))
		other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "pref3", "pref3@test.com", "pass"))
		for _, want := range []bool{false, true, false} {
			if err := repo.SetSkillTestRollMissing(ctx, user, want); err != nil {
				t.Fatalf("set %v: %v", want, err)
			}
			got, err := repo.SkillTestRollMissing(ctx, user)
			if err != nil || got != want {
				t.Fatalf("read = %v (%v), want %v", got, err, want)
			}
		}
		if got, _ := repo.SkillTestRollMissing(ctx, other); !got {
			t.Fatal("another user's preference changed")
		}
	})
}
