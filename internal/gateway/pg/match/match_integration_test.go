//go:build integration

package match_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"

	entityMatch "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	pgMatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
)

func newTestMatch(masterUUID, campaignUUID uuid.UUID, title string, isPublic bool, gameScheduledAt time.Time) *entityMatch.Match {
	now := time.Now().Truncate(time.Microsecond)
	return &entityMatch.Match{
		UUID:                    uuid.New(),
		MasterUUID:              masterUUID,
		CampaignUUID:            campaignUUID,
		Title:                   title,
		BriefInitialDescription: "Brief description for " + title,
		Description:             "Full description for " + title,
		IsPublic:                isPublic,
		GameScheduledAt:         gameScheduledAt.Truncate(time.Microsecond),
		StoryStartAt:            now,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
}

func TestCreateMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm1", "gm1@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Test Campaign"))

	t.Run("happy path", func(t *testing.T) {
		m := newTestMatch(masterUUID, campaignUUID, "First Session", true, time.Now().Add(24*time.Hour))

		if err := repo.CreateMatch(ctx, m); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}

		got, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() after create: %v", err)
		}
		if got.UUID != m.UUID {
			t.Errorf("UUID = %v, want %v", got.UUID, m.UUID)
		}
		if got.Title != m.Title {
			t.Errorf("Title = %q, want %q", got.Title, m.Title)
		}
		if got.MasterUUID != masterUUID {
			t.Errorf("MasterUUID = %v, want %v", got.MasterUUID, masterUUID)
		}
		if got.CampaignUUID != campaignUUID {
			t.Errorf("CampaignUUID = %v, want %v", got.CampaignUUID, campaignUUID)
		}
		if got.IsPublic != true {
			t.Errorf("IsPublic = %v, want true", got.IsPublic)
		}
	})
}

func TestGetMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm2", "gm2@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Get Match Campaign"))

	t.Run("found", func(t *testing.T) {
		m := newTestMatch(masterUUID, campaignUUID, "Greed Island Session", true, time.Now().Add(48*time.Hour))

		if err := repo.CreateMatch(ctx, m); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}

		got, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() unexpected error: %v", err)
		}
		if got.UUID != m.UUID {
			t.Errorf("UUID = %v, want %v", got.UUID, m.UUID)
		}
		if got.BriefInitialDescription != m.BriefInitialDescription {
			t.Errorf("BriefInitialDescription = %q, want %q", got.BriefInitialDescription, m.BriefInitialDescription)
		}
		if got.Description != m.Description {
			t.Errorf("Description = %q, want %q", got.Description, m.Description)
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetMatch(ctx, uuid.New())
		if err == nil {
			t.Fatal("GetMatch() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrMatchNotFound)
		}
	})
}

func TestGetMatchCampaignUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm3", "gm3@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "CampaignUUID Lookup"))

	t.Run("found", func(t *testing.T) {
		m := newTestMatch(masterUUID, campaignUUID, "Campaign Lookup Session", true, time.Now().Add(24*time.Hour))

		if err := repo.CreateMatch(ctx, m); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}

		got, err := repo.GetMatchCampaignUUID(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatchCampaignUUID() unexpected error: %v", err)
		}
		if got != campaignUUID {
			t.Errorf("campaignUUID = %v, want %v", got, campaignUUID)
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetMatchCampaignUUID(ctx, uuid.New())
		if err == nil {
			t.Fatal("GetMatchCampaignUUID() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrMatchNotFound)
		}
	})
}

func TestListMatchesByMasterUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm4", "gm4@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "List Matches Campaign"))

	t.Run("returns list", func(t *testing.T) {
		now := time.Now().Truncate(time.Microsecond)

		m1 := newTestMatch(masterUUID, campaignUUID, "Session Alpha", true, now.Add(24*time.Hour))
		m1.StoryStartAt = now.Add(-2 * time.Hour)

		m2 := newTestMatch(masterUUID, campaignUUID, "Session Beta", true, now.Add(48*time.Hour))
		m2.StoryStartAt = now.Add(-1 * time.Hour)

		if err := repo.CreateMatch(ctx, m1); err != nil {
			t.Fatalf("CreateMatch(m1) unexpected error: %v", err)
		}
		if err := repo.CreateMatch(ctx, m2); err != nil {
			t.Fatalf("CreateMatch(m2) unexpected error: %v", err)
		}

		list, err := repo.ListMatchesByMasterUUID(ctx, masterUUID)
		if err != nil {
			t.Fatalf("ListMatchesByMasterUUID() unexpected error: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("list length = %d, want 2", len(list))
		}
		// ordered by story_start_at ASC
		if list[0].Title != "Session Alpha" {
			t.Errorf("list[0].Title = %q, want %q", list[0].Title, "Session Alpha")
		}
		if list[1].Title != "Session Beta" {
			t.Errorf("list[1].Title = %q, want %q", list[1].Title, "Session Beta")
		}
	})

	t.Run("empty", func(t *testing.T) {
		otherUUID := uuid.New()
		list, err := repo.ListMatchesByMasterUUID(ctx, otherUUID)
		if err != nil {
			t.Fatalf("ListMatchesByMasterUUID() unexpected error: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("list length = %d, want 0", len(list))
		}
	})
}

func TestListPublicUpcomingMatches(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm5", "gm5@hunter.com", "pass"))
	otherMasterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm6", "gm6@hunter.com", "pass"))

	campaignOwn := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Own Campaign"))
	campaignOther := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, otherMasterUUID.String(), "Other Campaign"))

	now := time.Now().Truncate(time.Microsecond)

	t.Run("returns future public matches excluding own", func(t *testing.T) {
		// public + future + other master → should be returned
		m1 := newTestMatch(otherMasterUUID, campaignOther, "Public Future Other", true, now.Add(72*time.Hour))
		// public + future + own master → should be excluded
		m2 := newTestMatch(masterUUID, campaignOwn, "Public Future Own", true, now.Add(72*time.Hour))
		// private + future + other master → should be excluded
		m3 := newTestMatch(otherMasterUUID, campaignOther, "Private Future Other", false, now.Add(72*time.Hour))
		// public + past + other master → should be excluded
		m4 := newTestMatch(otherMasterUUID, campaignOther, "Public Past Other", true, now.Add(-72*time.Hour))

		for _, m := range []*entityMatch.Match{m1, m2, m3, m4} {
			if err := repo.CreateMatch(ctx, m); err != nil {
				t.Fatalf("CreateMatch(%s) unexpected error: %v", m.Title, err)
			}
		}

		list, err := repo.ListPublicUpcomingMatches(ctx, now, masterUUID)
		if err != nil {
			t.Fatalf("ListPublicUpcomingMatches() unexpected error: %v", err)
		}
		if len(list) != 1 {
			t.Fatalf("list length = %d, want 1", len(list))
		}
		if list[0].Title != "Public Future Other" {
			t.Errorf("list[0].Title = %q, want %q", list[0].Title, "Public Future Other")
		}
	})

	t.Run("empty when no matching criteria", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		reqMasterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm7", "gm7@hunter.com", "pass"))

		list, err := repo.ListPublicUpcomingMatches(ctx, now, reqMasterUUID)
		if err != nil {
			t.Fatalf("ListPublicUpcomingMatches() unexpected error: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("list length = %d, want 0", len(list))
		}
	})
}

func TestStartMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("atomically starts match, rejects pending, registers accepted", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_start", "gm_start@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Start Campaign"))
		player1UUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "p1_start", "p1_start@hunter.com", "pass"))
		player2UUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "p2_start", "p2_start@hunter.com", "pass"))

		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Start Session"))
		sheet1UUID := pgtest.InsertTestCharacterSheet(t, pool, &[]string{player1UUID.String()}[0], nil, nil, "Gon")
		sheet2UUID := pgtest.InsertTestCharacterSheet(t, pool, &[]string{player2UUID.String()}[0], nil, nil, "Killua")

		pgtest.InsertTestEnrollment(t, pool, matchUUID.String(), sheet1UUID, "accepted")
		pgtest.InsertTestEnrollment(t, pool, matchUUID.String(), sheet2UUID, "pending")

		gameStartAt := time.Now().UTC().Truncate(time.Microsecond)
		if err := repo.StartMatch(ctx, matchUUID, gameStartAt); err != nil {
			t.Fatalf("StartMatch() unexpected error: %v", err)
		}

		got, err := repo.GetMatch(ctx, matchUUID)
		if err != nil {
			t.Fatalf("GetMatch() after StartMatch: %v", err)
		}
		if got.GameStartAt == nil {
			t.Error("GameStartAt = nil, want non-nil")
		}

		var pendingCount int
		if err := pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM enrollments WHERE match_uuid = $1 AND status = 'pending'`, matchUUID,
		).Scan(&pendingCount); err != nil {
			t.Fatalf("pending count query: %v", err)
		}
		if pendingCount != 0 {
			t.Errorf("pending enrollments = %d, want 0", pendingCount)
		}

		var participantCount int
		if err := pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM match_participants WHERE match_uuid = $1`, matchUUID,
		).Scan(&participantCount); err != nil {
			t.Fatalf("participant count query: %v", err)
		}
		if participantCount != 1 {
			t.Errorf("participant count = %d, want 1 (only accepted)", participantCount)
		}

		var joinedAt time.Time
		if err := pool.QueryRow(ctx,
			`SELECT joined_at FROM match_participants WHERE match_uuid = $1`, matchUUID,
		).Scan(&joinedAt); err != nil {
			t.Fatalf("joined_at query: %v", err)
		}
		if !joinedAt.UTC().Truncate(time.Microsecond).Equal(gameStartAt) {
			t.Errorf("joined_at = %v, want %v", joinedAt.UTC().Truncate(time.Microsecond), gameStartAt)
		}
	})

	t.Run("already started returns error", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_dup", "gm_dup@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Dup Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Dup Session"))

		if err := repo.StartMatch(ctx, matchUUID, time.Now()); err != nil {
			t.Fatalf("StartMatch() first call unexpected error: %v", err)
		}

		err := repo.StartMatch(ctx, matchUUID, time.Now())
		if err == nil {
			t.Fatal("StartMatch() second call expected error, got nil")
		}
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrMatchNotFound)
		}
	})

	t.Run("non-existent match returns error", func(t *testing.T) {
		err := repo.StartMatch(ctx, uuid.New(), time.Now())
		if err == nil {
			t.Fatal("StartMatch() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrMatchNotFound)
		}
	})
}

func TestListParticipantsByMatchUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("returns participants with sheet data", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_list", "gm_list@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "List Campaign"))
		playerUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "p_list", "p_list@hunter.com", "pass"))

		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "List Session"))
		sheetUUID := pgtest.InsertTestCharacterSheet(t, pool, &[]string{playerUUID.String()}[0], nil, nil, "Leorio")

		joinedAt := time.Now().UTC().Truncate(time.Microsecond)
		pgtest.InsertTestMatchParticipant(t, pool, matchUUID.String(), sheetUUID, joinedAt)

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 1 {
			t.Fatalf("got %d participants, want 1", len(participants))
		}

		p := participants[0]
		if p.MatchUUID != matchUUID {
			t.Errorf("MatchUUID = %v, want %v", p.MatchUUID, matchUUID)
		}
		if p.Sheet.NickName != "Leorio" {
			t.Errorf("NickName = %q, want %q", p.Sheet.NickName, "Leorio")
		}
		if !p.JoinedAt.UTC().Truncate(time.Microsecond).Equal(joinedAt) {
			t.Errorf("JoinedAt = %v, want %v", p.JoinedAt, joinedAt)
		}
		if p.LeftAt != nil {
			t.Errorf("LeftAt = %v, want nil", p.LeftAt)
		}
	})

	t.Run("returns empty slice when no participants", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_empty", "gm_empty@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Empty Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Empty Session"))

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 0 {
			t.Errorf("got %d participants, want 0", len(participants))
		}
	})
}

func mustParseUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatalf("failed to parse UUID %q: %v", s, err)
	}
	return id
}

func TestUpdateMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("happy path updates fields and bumps updated_at", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_upd", "gm_upd@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Update Campaign"))

		m := newTestMatch(masterUUID, campaignUUID, "Original", true, time.Now().Add(24*time.Hour))
		if err := repo.CreateMatch(ctx, m); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}

		original, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() after create: %v", err)
		}
		originalUpdated := original.UpdatedAt

		time.Sleep(10 * time.Millisecond) // ensure UpdatedAt differs measurably
		original.Title = "Patched"
		original.BriefInitialDescription = "Patched brief"
		original.Description = "Patched description"
		original.IsPublic = false
		original.GameScheduledAt = time.Now().Add(72 * time.Hour).Truncate(time.Microsecond)
		original.StoryStartAt = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
		original.UpdatedAt = time.Now().Truncate(time.Microsecond)

		if err := repo.UpdateMatch(ctx, original); err != nil {
			t.Fatalf("UpdateMatch() unexpected error: %v", err)
		}

		got, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() after update: %v", err)
		}
		if got.Title != "Patched" {
			t.Errorf("Title = %q, want %q", got.Title, "Patched")
		}
		if got.IsPublic != false {
			t.Errorf("IsPublic = %v, want false", got.IsPublic)
		}
		if !got.UpdatedAt.After(originalUpdated) {
			t.Errorf("UpdatedAt = %v, want after %v", got.UpdatedAt, originalUpdated)
		}
	})

	t.Run("race guard — already started rejects update", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_race", "gm_race@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Race Campaign"))

		m := newTestMatch(masterUUID, campaignUUID, "Will Start", true, time.Now().Add(24*time.Hour))
		if err := repo.CreateMatch(ctx, m); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}
		if err := repo.StartMatch(ctx, m.UUID, time.Now()); err != nil {
			t.Fatalf("StartMatch() unexpected error: %v", err)
		}

		m.Title = "Should not persist"
		m.UpdatedAt = time.Now()
		err := repo.UpdateMatch(ctx, m)
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("UpdateMatch() after start: got %v, want repository.ErrMatchNotFound", err)
		}
	})

	t.Run("unknown uuid returns not found", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		m := &entityMatch.Match{
			UUID:                    uuid.New(),
			Title:                   "Ghost",
			BriefInitialDescription: "x",
			Description:             "x",
			IsPublic:                true,
			GameScheduledAt:         time.Now(),
			StoryStartAt:            time.Now(),
			UpdatedAt:               time.Now(),
		}
		err := repo.UpdateMatch(ctx, m)
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("UpdateMatch() for unknown uuid: got %v, want repository.ErrMatchNotFound", err)
		}
	})
}

func TestDeleteMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("happy path — deletes match and cascades enrollments", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_d1", "gm_d1@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Camp D1"))
		playerStr := pgtest.InsertTestUser(t, pool, "pl_d1", "pl_d1@hunter.com", "pass")

		matchUUIDStr := pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Match D1")
		matchUUID := mustParseUUID(t, matchUUIDStr)

		sheetUUID := pgtest.InsertTestCharacterSheet(t, pool, &playerStr, nil, nil, "Nick")
		pgtest.InsertTestEnrollment(t, pool, matchUUIDStr, sheetUUID, "pending")

		if err := repo.DeleteMatch(ctx, matchUUID); err != nil {
			t.Fatalf("DeleteMatch() unexpected error: %v", err)
		}

		_, err := repo.GetMatch(ctx, matchUUID)
		if !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("match should be gone after delete, got: %v", err)
		}
	})

	t.Run("race guard — game_start_at IS NOT NULL returns repository.ErrMatchNotFound", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_d2", "gm_d2@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Camp D2"))

		matchUUIDStr := pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Started D2")
		matchUUID := mustParseUUID(t, matchUUIDStr)

		if err := repo.StartMatch(ctx, matchUUID, time.Now()); err != nil {
			t.Fatalf("StartMatch() failed: %v", err)
		}

		if err := repo.DeleteMatch(ctx, matchUUID); !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("DeleteMatch() on started match: got %v, want repository.ErrMatchNotFound", err)
		}
	})

	t.Run("unknown uuid returns repository.ErrMatchNotFound", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		if err := repo.DeleteMatch(ctx, uuid.New()); !errors.Is(err, repository.ErrMatchNotFound) {
			t.Errorf("got %v, want repository.ErrMatchNotFound", err)
		}
	})
}

func TestMatchStoryStartTimeAndGameEndAt(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gmst", "gmst@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Clock Campaign"))

	m := newTestMatch(masterUUID, campaignUUID, "Clock Session", true, time.Now().Add(24*time.Hour))
	startTime := 8*time.Hour + 30*time.Minute + 15*time.Second
	m.StoryStartTime = &startTime

	if err := repo.CreateMatch(ctx, m); err != nil {
		t.Fatalf("CreateMatch() unexpected error: %v", err)
	}
	got, err := repo.GetMatch(ctx, m.UUID)
	if err != nil {
		t.Fatalf("GetMatch() unexpected error: %v", err)
	}
	if got.StoryStartTime == nil || *got.StoryStartTime != startTime {
		t.Errorf("StoryStartTime = %v, want %v", got.StoryStartTime, startTime)
	}
	if got.GameEndAt != nil || got.IsFinished() {
		t.Errorf("GameEndAt = %v, want nil", got.GameEndAt)
	}

	t.Run("update changes and clears the time", func(t *testing.T) {
		newTime := 22 * time.Hour
		got.StoryStartTime = &newTime
		if err := repo.UpdateMatch(ctx, got); err != nil {
			t.Fatalf("UpdateMatch() unexpected error: %v", err)
		}
		after, _ := repo.GetMatch(ctx, m.UUID)
		if after.StoryStartTime == nil || *after.StoryStartTime != newTime {
			t.Errorf("StoryStartTime = %v, want %v", after.StoryStartTime, newTime)
		}
		after.StoryStartTime = nil
		if err := repo.UpdateMatch(ctx, after); err != nil {
			t.Fatalf("UpdateMatch() unexpected error: %v", err)
		}
		cleared, _ := repo.GetMatch(ctx, m.UUID)
		if cleared.StoryStartTime != nil {
			t.Errorf("StoryStartTime = %v, want nil", cleared.StoryStartTime)
		}
	})

	t.Run("game_end_at is read", func(t *testing.T) {
		end := time.Now().Truncate(time.Microsecond)
		if _, err := pool.Exec(ctx, `UPDATE matches SET game_end_at = $1 WHERE uuid = $2`, end, m.UUID); err != nil {
			t.Fatalf("setting game_end_at: %v", err)
		}
		fin, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() unexpected error: %v", err)
		}
		if !fin.IsFinished() {
			t.Error("IsFinished() = false, want true")
		}
		if fin.StoryEndTime != nil {
			t.Errorf("StoryEndTime = %v with no clock row, want nil", fin.StoryEndTime)
		}
	})

	t.Run("a finished match reads its story end time from the clock and summaries carry game_end_at", func(t *testing.T) {
		storyAt := time.Date(2000, 1, 3, 21, 15, 30, 0, time.UTC)
		if _, err := pool.Exec(ctx,
			`INSERT INTO match_clocks (match_uuid, story_at, limit_at, limit_reason, updated_at) VALUES ($1, $2, $2, 'scene', $3)`,
			m.UUID, storyAt, time.Now()); err != nil {
			t.Fatalf("insert clock: %v", err)
		}
		fin, err := repo.GetMatch(ctx, m.UUID)
		if err != nil {
			t.Fatalf("GetMatch() unexpected error: %v", err)
		}
		want := 21*time.Hour + 15*time.Minute + 30*time.Second
		if fin.StoryEndTime == nil || *fin.StoryEndTime != want {
			t.Errorf("StoryEndTime = %v, want %v", fin.StoryEndTime, want)
		}
		list, err := repo.ListMatchesByMasterUUID(ctx, masterUUID)
		if err != nil || len(list) != 1 || list[0].GameEndAt == nil {
			t.Errorf("ListMatchesByMasterUUID = %+v (%v), want one summary with GameEndAt", list, err)
		}
	})

	t.Run("a match not finished has no story end time even with a clock", func(t *testing.T) {
		other := newTestMatch(masterUUID, campaignUUID, "Open Session", true, time.Now().Add(48*time.Hour))
		if err := repo.CreateMatch(ctx, other); err != nil {
			t.Fatalf("CreateMatch() unexpected error: %v", err)
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO match_clocks (match_uuid, story_at, limit_at, limit_reason, updated_at) VALUES ($1, $2, $2, 'start', $3)`,
			other.UUID, time.Date(2000, 1, 1, 8, 0, 0, 0, time.UTC), time.Now()); err != nil {
			t.Fatalf("insert clock: %v", err)
		}
		got, err := repo.GetMatch(ctx, other.UUID)
		if err != nil {
			t.Fatalf("GetMatch() unexpected error: %v", err)
		}
		if got.StoryEndTime != nil {
			t.Errorf("StoryEndTime = %v, want nil while not finished", got.StoryEndTime)
		}
	})
}

// 32 emojis simples cabem no VARCHAR(32): o limite conta code points, não bytes.
func TestCreateMatch_EmojiTitleFitsVarchar(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()
	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gmemoji", "gmemoji@hunter.com", "pass"))
	campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Emoji Campaign"))

	title := strings.Repeat("😀", 32)
	m := newTestMatch(masterUUID, campaignUUID, title, true, time.Now().Add(24*time.Hour))
	m.BriefInitialDescription = strings.Repeat("😀", 255)
	if err := repo.CreateMatch(ctx, m); err != nil {
		t.Fatalf("CreateMatch() with 32 emoji title: %v", err)
	}
	got, err := repo.GetMatch(ctx, m.UUID)
	if err != nil {
		t.Fatalf("GetMatch(): %v", err)
	}
	if got.Title != title {
		t.Errorf("Title = %q, want %q", got.Title, title)
	}
}

func TestStartAfterConcurrentAttachment(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	master := pgtest.InsertTestUser(t, pool, "gm-lobby", "gm-lobby@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Lobby")
	match := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, campaign, "Start"))
	mid := uuid.MustParse(pgtest.InsertTestMap(t, pool, campaign, "Forest"))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var pid int
	if err := tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM matches WHERE uuid=$1 FOR UPDATE", match).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO match_maps(match_uuid,map_uuid) VALUES ($1,$2)", match, mid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- pgMatch.NewRepository(pool).StartMatch(ctx, match, time.Now()) }()
	// Commit only when StartMatch is already waiting on the lobby lock.
	for {
		var waiting bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_locks WHERE NOT granted AND $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var got uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT active_map_uuid FROM matches WHERE uuid=$1", match).Scan(&got); err != nil || got != mid {
		t.Fatalf("active %v %v", got, err)
	}
}

func TestPerceptionRulesByMatch(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "sense", "sense@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
	first := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, master, campaign, "First"))
	second := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, master, campaign, "Second"))
	character := mustParseUUID(t, pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "Observer"))
	pgtest.InsertTestMatchParticipant(t, pool, first.String(), character.String(), time.Now())
	check := func(id uuid.UUID, want skilltest.PerceptionRules) {
		t.Helper()
		got, err := repo.LoadPerceptionRules(ctx, id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("rules %+v want %+v error=%v", got, want, err)
		}
	}
	defaults := skilltest.DefaultPerceptionRules()
	check(first, defaults)
	rules := skilltest.DefaultPerceptionRules()
	rules.Cuts = [3]int{2, 5, 9}
	rules.Steps = [4]int{0, 1, 2, 3}
	rules.Walls = [3]int{8, 4, 6}
	rules.Senses[character] = skilltest.BestSense
	if err := repo.SavePerceptionRules(ctx, first, rules); err != nil {
		t.Fatal(err)
	}
	check(first, rules)
	check(second, defaults)
	if err := repo.SavePerceptionRules(ctx, second, rules); err == nil {
		t.Fatal("accepted a character in a different match")
	}
	check(second, defaults)
	invalid := skilltest.DefaultPerceptionRules()
	invalid.Senses[uuid.New()] = enum.Hearing
	if err := repo.SavePerceptionRules(ctx, first, invalid); err == nil {
		t.Fatal("accepted an unknown character")
	}
	check(first, rules)
	if err := repo.SavePerceptionRules(ctx, first, defaults); err != nil {
		t.Fatal(err)
	}
	check(first, defaults)
}

func TestVitalViewersRoundTrip(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "master", "master@test.com", "pass")
	player := pgtest.InsertTestUser(t, pool, "player", "player@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Vitais")
	id := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, master, campaign, "Primeira"))
	other := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, master, campaign, "Segunda"))
	pc := mustParseUUID(t, pgtest.InsertTestCharacterSheet(t, pool, &player, nil, &campaign, "Player"))
	npc := mustParseUUID(t, pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "NPC"))
	second := mustParseUUID(t, pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "NPC2"))
	now := time.Now().Truncate(time.Microsecond)
	pid := mustParseUUID(t, player)
	v := matchsession.VitalViewers{AllPCs: true, ChangedAt: now, Characters: map[uuid.UUID]matchsession.VitalGrant{
		pc:     {Audience: statuseffect.Audience{Owner: true}, GrantedAt: now},
		npc:    {Audience: statuseffect.Audience{Players: []uuid.UUID{pid}}, GrantedAt: now},
		second: {Audience: statuseffect.Audience{Everyone: true}, GrantedAt: now},
	}}
	if err := repo.SaveVitalViewers(ctx, id, v); err != nil {
		t.Fatal(err)
	}
	v.Characters[npc] = matchsession.VitalGrant{Audience: statuseffect.Audience{Players: []uuid.UUID{uuid.New()}}, GrantedAt: now}
	if err := repo.SaveVitalViewers(ctx, id, v); err == nil {
		t.Fatal("expected FK failure")
	}
	got, err := repo.LoadVitalViewers(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !got.AllPCs || !got.ChangedAt.Equal(now) || !got.Characters[pc].Audience.Owner || !got.Characters[npc].Audience.Lists(pid) || !got.Characters[npc].GrantedAt.Equal(now) || !got.Characters[second].Audience.Everyone {
		t.Fatalf("grants not restored after rollback: %+v", got)
	}
	if otherView, err := repo.LoadVitalViewers(ctx, other); err != nil || otherView.AllPCs || len(otherView.Characters) != 0 {
		t.Fatalf("leaked to another match: %+v, %v", otherView, err)
	}
	delete(got.Characters, npc)
	got.AllPCs = false
	if err := repo.SaveVitalViewers(ctx, id, got); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.LoadVitalViewers(ctx, id); err != nil || got.AllPCs || len(got.Characters) != 2 || got.Characters[npc].Audience.Lists(pid) {
		t.Fatalf("revoked grant returned: %+v, %v", got, err)
	}
}
