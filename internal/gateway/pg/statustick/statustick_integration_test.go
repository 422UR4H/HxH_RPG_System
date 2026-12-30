//go:build integration

package pgstatustick_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
)

var story = time.Date(2000, 1, 1, 8, 30, 0, 0, time.UTC)

func sec(n int) time.Duration { return time.Duration(n) * time.Second }

func seedMatch(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	master := pgtest.InsertTestUser(t, pool, "gm-tick", "gm-tick@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "CampTick")
	return uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "MatchTick"))
}

func charge(match uuid.UUID, cause statustick.Cause, from, to time.Time, chars ...statustick.CharacterCharge) statustick.Charge {
	return statustick.Charge{
		ID: uuid.New(), MatchID: match, SceneID: uuid.New(), RoundID: uuid.New(), Cause: cause,
		From: from, To: to, Characters: chars,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}
}

func write(t *testing.T, pool *pgxpool.Pool, charges []statustick.Charge, refunded []uuid.UUID, at time.Time) error {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := pgstatustick.WriteTx(ctx, tx, charges, refunded, at); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func TestStatusTickRepository(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgstatustick.NewRepository(pool)
	ctx := context.Background()

	t.Run("round trip with losses, death and refund", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		match := seedMatch(t, pool)
		a, b := uuid.New(), uuid.New()
		diedAt, deadID := story.Add(sec(2)), uuid.New()
		jump := charge(match, statustick.CauseClock, story, story.Add(sec(600)),
			statustick.CharacterCharge{CharacterID: a, Losses: []statustick.Loss{
				{At: story.Add(sec(1)), HP: 1}, {At: story.Add(sec(3)), HP: 2},
			}},
			statustick.CharacterCharge{CharacterID: b, Losses: []statustick.Loss{{At: story.Add(sec(2)), HP: 4}}, Died: true,
				DiedAt: &diedAt, DeathEffectID: &deadID},
		)
		last := story.Add(sec(3))
		jump.LastActivityAt = &last
		previous := story.Add(-time.Minute)
		jump.PreviousEmptySince = &previous
		round := charge(match, statustick.CauseRound, story.Add(sec(600)), story.Add(sec(601)),
			statustick.CharacterCharge{CharacterID: a, Died: true, ColdDeath: true})
		// ListForMatch desempata pelo UUID se o relógio der o mesmo microssegundo.
		round.CreatedAt = jump.CreatedAt.Add(time.Microsecond)
		if err := write(t, pool, []statustick.Charge{jump, round}, nil, time.Time{}); err != nil {
			t.Fatalf("WriteTx: %v", err)
		}

		all, err := repo.ListForMatch(ctx, match)
		if err != nil {
			t.Fatalf("ListForMatch: %v", err)
		}
		if len(all) != 2 || !reflect.DeepEqual(all[0], jump) || !reflect.DeepEqual(all[1], round) {
			t.Fatalf("round trip differs:\n got  %+v\n want %+v %+v", all, jump, round)
		}

		refundedAt := time.Now().UTC().Truncate(time.Microsecond)
		if err := write(t, pool, nil, []uuid.UUID{jump.ID}, refundedAt); err != nil {
			t.Fatalf("WriteTx refund: %v", err)
		}
		all, err = repo.ListForMatch(ctx, match)
		if err != nil || len(all) != 2 || all[0].RefundedAt == nil || !all[0].RefundedAt.Equal(refundedAt) ||
			all[1].RefundedAt != nil {
			t.Fatalf("after refund = %+v, %v", all, err)
		}

		// Devolver de novo não troca o instante da primeira devolução.
		if err := write(t, pool, nil, []uuid.UUID{jump.ID}, refundedAt.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		all, _ = repo.ListForMatch(ctx, match)
		if !all[0].RefundedAt.Equal(refundedAt) {
			t.Errorf("second refund moved refunded_at to %v", all[0].RefundedAt)
		}
	})

	t.Run("ListAfter skips refunded and up to the limit", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		match := seedMatch(t, pool)
		other := seedMatch2(t, pool)
		c1 := charge(match, statustick.CauseRealTime, story, story.Add(sec(1)))
		c2 := charge(match, statustick.CauseRealTime, story.Add(sec(1)), story.Add(sec(2)))
		c3 := charge(match, statustick.CauseClock, story.Add(sec(2)), story.Add(sec(60)))
		c4 := charge(match, statustick.CauseRound, story.Add(sec(60)), story.Add(sec(61)))
		foreign := charge(other, statustick.CauseRound, story.Add(sec(60)), story.Add(sec(61)))
		// c4 é gravada e devolvida na mesma chamada
		if err := write(t, pool, []statustick.Charge{c1, c2, c3, c4, foreign}, []uuid.UUID{c4.ID}, time.Now()); err != nil {
			t.Fatalf("WriteTx: %v", err)
		}
		got, err := repo.ListAfter(ctx, match, story.Add(sec(1)))
		if err != nil {
			t.Fatalf("ListAfter: %v", err)
		}
		if len(got) != 2 || got[0].ID != c2.ID || got[1].ID != c3.ID {
			t.Errorf("ListAfter = %v, want [c2 c3]", ids(got))
		}
	})

	t.Run("write is idempotent and skips a deleted match", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		match := seedMatch(t, pool)
		c := charge(match, statustick.CauseRound, story, story.Add(sec(1)))
		gone := charge(uuid.New(), statustick.CauseRound, story, story.Add(sec(1)))
		for i := 0; i < 2; i++ {
			if err := write(t, pool, []statustick.Charge{c, gone}, nil, time.Time{}); err != nil {
				t.Fatalf("WriteTx #%d: %v", i, err)
			}
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_ticks`).Scan(&n); err != nil || n != 1 {
			t.Errorf("rows = %d, %v; want 1", n, err)
		}
	})

	t.Run("story times are naive", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		match := seedMatch(t, pool)
		late := time.Date(2000, 1, 1, 23, 59, 59, 0, time.UTC)
		c := charge(match, statustick.CauseRound, late.Add(-time.Second), late)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `SET LOCAL TIME ZONE 'America/Belem'`); err != nil {
			t.Fatal(err)
		}
		if err := pgstatustick.WriteTx(ctx, tx, []statustick.Charge{c}, nil, time.Time{}); err != nil {
			t.Fatal(err)
		}
		var wall string
		if err := tx.QueryRow(ctx, `SELECT story_to::text FROM status_ticks WHERE uuid = $1`, c.ID).Scan(&wall); err != nil {
			t.Fatal(err)
		}
		if wall != "2000-01-01 23:59:59" {
			t.Errorf("stored story_to = %q", wall)
		}
	})
}

func seedMatch2(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	master := pgtest.InsertTestUser(t, pool, "gm-tick2", "gm-tick2@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "CampTick2")
	return uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "MatchTick2"))
}

func ids(cs []statustick.Charge) []uuid.UUID {
	var out []uuid.UUID
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}
