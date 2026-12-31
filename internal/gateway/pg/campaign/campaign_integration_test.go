//go:build integration

package campaign_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	entityCampaign "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/campaign"
	pgCampaign "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
)

func newTestCampaign(masterUUID uuid.UUID, scenarioUUID *uuid.UUID, name string) *entityCampaign.Campaign {
	now := time.Now().Truncate(time.Microsecond)
	return &entityCampaign.Campaign{
		UUID:                    uuid.New(),
		MasterUUID:              masterUUID,
		ScenarioUUID:            scenarioUUID,
		Name:                    name,
		BriefInitialDescription: "A brief description for " + name,
		Description:             "Full description for " + name,
		IsPublic:                true,
		CallLink:                "https://meet.example.com/" + name,
		StoryStartAt:            now,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
}

func TestCreateCampaign(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master1", "master1@hunter.com", "pass"))

	t.Run("happy path with scenario_uuid", func(t *testing.T) {
		scenUUID := mustParseUUID(t, pgtest.InsertTestScenario(t, pool, masterUUID.String(), "Greed Island"))
		c := newTestCampaign(masterUUID, &scenUUID, "Campaign With Scenario")

		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatalf("CreateCampaign() unexpected error: %v", err)
		}

		got, err := repo.GetCampaign(ctx, c.UUID)
		if err != nil {
			t.Fatalf("GetCampaign() after create: %v", err)
		}
		if got.UUID != c.UUID {
			t.Errorf("UUID = %v, want %v", got.UUID, c.UUID)
		}
		if got.Name != c.Name {
			t.Errorf("Name = %q, want %q", got.Name, c.Name)
		}
		if got.ScenarioUUID == nil || *got.ScenarioUUID != scenUUID {
			t.Errorf("ScenarioUUID = %v, want %v", got.ScenarioUUID, scenUUID)
		}
	})

	t.Run("happy path without scenario_uuid", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID2 := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master2", "master2@hunter.com", "pass"))

		c := newTestCampaign(masterUUID2, nil, "Campaign Without Scenario")

		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatalf("CreateCampaign() unexpected error: %v", err)
		}

		got, err := repo.GetCampaign(ctx, c.UUID)
		if err != nil {
			t.Fatalf("GetCampaign() after create: %v", err)
		}
		if got.ScenarioUUID != nil {
			t.Errorf("ScenarioUUID = %v, want nil", got.ScenarioUUID)
		}
	})
}

func TestGetCampaign(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("found without sheets or matches", func(t *testing.T) {
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm1", "gm1@hunter.com", "pass"))
		c := newTestCampaign(masterUUID, nil, "Yorknew City Arc")

		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatalf("CreateCampaign() unexpected error: %v", err)
		}

		got, err := repo.GetCampaign(ctx, c.UUID)
		if err != nil {
			t.Fatalf("GetCampaign() unexpected error: %v", err)
		}
		if got.UUID != c.UUID {
			t.Errorf("UUID = %v, want %v", got.UUID, c.UUID)
		}
		if got.MasterUUID != masterUUID {
			t.Errorf("MasterUUID = %v, want %v", got.MasterUUID, masterUUID)
		}
		if got.Name != "Yorknew City Arc" {
			t.Errorf("Name = %q, want %q", got.Name, "Yorknew City Arc")
		}
		if got.BriefInitialDescription != c.BriefInitialDescription {
			t.Errorf("BriefInitialDescription = %q, want %q", got.BriefInitialDescription, c.BriefInitialDescription)
		}
		if got.IsPublic != true {
			t.Errorf("IsPublic = %v, want true", got.IsPublic)
		}
		if len(got.CharacterSheets) != 0 {
			t.Errorf("CharacterSheets length = %d, want 0", len(got.CharacterSheets))
		}
		if len(got.PendingSheets) != 0 {
			t.Errorf("PendingSheets length = %d, want 0", len(got.PendingSheets))
		}
		if len(got.Matches) != 0 {
			t.Errorf("Matches length = %d, want 0", len(got.Matches))
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetCampaign(ctx, uuid.New())
		if err == nil {
			t.Fatal("GetCampaign() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrCampaignNotFound)
		}
	})
}

func TestListCampaignsByMasterUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master3", "master3@hunter.com", "pass"))
	scenUUID := mustParseUUID(t, pgtest.InsertTestScenario(t, pool, masterUUID.String(), "HxH World"))

	t.Run("returns list", func(t *testing.T) {
		c1 := newTestCampaign(masterUUID, &scenUUID, "Alpha Campaign")
		c2 := newTestCampaign(masterUUID, &scenUUID, "Beta Campaign")

		if err := repo.CreateCampaign(ctx, c1); err != nil {
			t.Fatalf("CreateCampaign(c1) unexpected error: %v", err)
		}
		if err := repo.CreateCampaign(ctx, c2); err != nil {
			t.Fatalf("CreateCampaign(c2) unexpected error: %v", err)
		}

		list, err := repo.ListCampaignsByMasterUUID(ctx, masterUUID)
		if err != nil {
			t.Fatalf("ListCampaignsByMasterUUID() unexpected error: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("list length = %d, want 2", len(list))
		}
		// ordered by name ASC
		if list[0].Name != "Alpha Campaign" {
			t.Errorf("list[0].Name = %q, want %q", list[0].Name, "Alpha Campaign")
		}
		if list[1].Name != "Beta Campaign" {
			t.Errorf("list[1].Name = %q, want %q", list[1].Name, "Beta Campaign")
		}
	})

	t.Run("empty", func(t *testing.T) {
		otherUUID := uuid.New()
		list, err := repo.ListCampaignsByMasterUUID(ctx, otherUUID)
		if err != nil {
			t.Fatalf("ListCampaignsByMasterUUID() unexpected error: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("list length = %d, want 0", len(list))
		}
	})
}

func TestGetCampaignMasterUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master4", "master4@hunter.com", "pass"))
		c := newTestCampaign(masterUUID, nil, "Master Lookup Campaign")

		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatalf("CreateCampaign() unexpected error: %v", err)
		}

		got, err := repo.GetCampaignMasterUUID(ctx, c.UUID)
		if err != nil {
			t.Fatalf("GetCampaignMasterUUID() unexpected error: %v", err)
		}
		if got != masterUUID {
			t.Errorf("masterUUID = %v, want %v", got, masterUUID)
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetCampaignMasterUUID(ctx, uuid.New())
		if err == nil {
			t.Fatal("GetCampaignMasterUUID() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrCampaignNotFound)
		}
	})
}

func TestGetCampaignStoryDates(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master5", "master5@hunter.com", "pass"))
		c := newTestCampaign(masterUUID, nil, "Story Dates Campaign")

		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatalf("CreateCampaign() unexpected error: %v", err)
		}

		got, err := repo.GetCampaignStoryDates(ctx, c.UUID)
		if err != nil {
			t.Fatalf("GetCampaignStoryDates() unexpected error: %v", err)
		}
		if got.UUID != c.UUID {
			t.Errorf("UUID = %v, want %v", got.UUID, c.UUID)
		}
		if got.MasterUUID != masterUUID {
			t.Errorf("MasterUUID = %v, want %v", got.MasterUUID, masterUUID)
		}
		if got.StoryStartAt.IsZero() {
			t.Error("StoryStartAt is zero, expected non-zero")
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetCampaignStoryDates(ctx, uuid.New())
		if err == nil {
			t.Fatal("GetCampaignStoryDates() expected error, got nil")
		}
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("error = %v, want %v", err, repository.ErrCampaignNotFound)
		}
	})
}

func TestCountCampaignsByMasterUUID(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "master6", "master6@hunter.com", "pass"))

	t.Run("count zero", func(t *testing.T) {
		count, err := repo.CountCampaignsByMasterUUID(ctx, masterUUID)
		if err != nil {
			t.Fatalf("CountCampaignsByMasterUUID() unexpected error: %v", err)
		}
		if count != 0 {
			t.Errorf("count = %d, want 0", count)
		}
	})

	t.Run("count greater than zero", func(t *testing.T) {
		c1 := newTestCampaign(masterUUID, nil, "Count Campaign A")
		c2 := newTestCampaign(masterUUID, nil, "Count Campaign B")

		if err := repo.CreateCampaign(ctx, c1); err != nil {
			t.Fatalf("CreateCampaign(c1) unexpected error: %v", err)
		}
		if err := repo.CreateCampaign(ctx, c2); err != nil {
			t.Fatalf("CreateCampaign(c2) unexpected error: %v", err)
		}

		count, err := repo.CountCampaignsByMasterUUID(ctx, masterUUID)
		if err != nil {
			t.Fatalf("CountCampaignsByMasterUUID() unexpected error: %v", err)
		}
		if count != 2 {
			t.Errorf("count = %d, want 2", count)
		}
	})
}

func TestDeleteCampaign(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("release accepted sheet", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		master := pgtest.InsertTestUser(t, pool, "master", "master@test.com", "pass")
		player := pgtest.InsertTestUser(t, pool, "player", "player@test.com", "pass")
		id := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
		sheet := pgtest.InsertTestCharacterSheet(t, pool, &player, nil, &id, "Gon")

		if err := repo.DeleteCampaign(ctx, mustParseUUID(t, id)); err != nil {
			t.Fatal(err)
		}
		var released bool
		if err := pool.QueryRow(ctx, `SELECT campaign_uuid IS NULL FROM character_sheets WHERE uuid = $1`, sheet).Scan(&released); err != nil {
			t.Fatal(err)
		}
		if !released {
			t.Fatal("a ficha continua vinculada à campanha excluída")
		}
	})

	t.Run("happy_path", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "delmaster", "delmaster@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Campaign To Delete"))

		if err := repo.DeleteCampaign(ctx, campaignUUID); err != nil {
			t.Fatalf("DeleteCampaign() unexpected error: %v", err)
		}

		_, err := repo.GetCampaignMasterUUID(ctx, campaignUUID)
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("expected ErrCampaignNotFound after delete, got: %v", err)
		}
	})

	t.Run("not_found", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		err := repo.DeleteCampaign(ctx, uuid.New())
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("expected ErrCampaignNotFound, got: %v", err)
		}
	})

	t.Run("has_started_match", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "delmaster2", "delmaster2@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Campaign With Started Match"))
		matchUUIDStr := pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Started Match")

		if _, err := pool.Exec(ctx, `UPDATE matches SET game_start_at = $1 WHERE uuid = $2`, time.Now(), matchUUIDStr); err != nil {
			t.Fatalf("failed to set game_start_at: %v", err)
		}

		err := repo.DeleteCampaign(ctx, campaignUUID)
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Errorf("expected ErrCampaignNotFound (campaign has started match), got: %v", err)
		}
	})

	t.Run("cascade_unstarted_match", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "delmaster3", "delmaster3@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "Campaign With Pending Match"))
		matchUUIDStr := pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "Pending Match")

		if err := repo.DeleteCampaign(ctx, campaignUUID); err != nil {
			t.Fatalf("DeleteCampaign() unexpected error: %v", err)
		}

		var count int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM matches WHERE uuid = $1`, matchUUIDStr).Scan(&count); err != nil {
			t.Fatalf("failed to check match existence: %v", err)
		}
		if count != 0 {
			t.Errorf("expected match to be cascade deleted, but found %d row(s)", count)
		}
	})
}

func TestGetCampaignForUpdate(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("not found", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		_, err := repo.GetCampaignForUpdate(ctx, uuid.New())
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Fatalf("expected ErrCampaignNotFound, got %v", err)
		}
	})

	t.Run("no started match", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "m_gfu2", "gfu2@test.com", "pass"))
		camp := newTestCampaign(master, nil, "ForUpdate Campaign")
		if err := repo.CreateCampaign(ctx, camp); err != nil {
			t.Fatal(err)
		}
		got, err := repo.GetCampaignForUpdate(ctx, camp.UUID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.MasterUUID != master {
			t.Errorf("MasterUUID = %v, want %v", got.MasterUUID, master)
		}
		if got.Name != camp.Name {
			t.Errorf("Name = %q, want %q", got.Name, camp.Name)
		}
		if got.HasStartedMatch {
			t.Error("HasStartedMatch should be false")
		}
	})

	t.Run("has started match", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "m_gfu3", "gfu3@test.com", "pass"))
		campUUID := pgtest.InsertTestCampaign(t, pool, master.String(), "Has Started Match Camp")
		matchUUID := pgtest.InsertTestMatch(t, pool, master.String(), campUUID, "Match A")
		_, err := pool.Exec(ctx,
			`UPDATE matches SET game_start_at = $1 WHERE uuid = $2`, time.Now(), matchUUID)
		if err != nil {
			t.Fatalf("failed to start match: %v", err)
		}
		campParsedUUID := mustParseUUID(t, campUUID)
		got, err := repo.GetCampaignForUpdate(ctx, campParsedUUID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !got.HasStartedMatch {
			t.Error("HasStartedMatch should be true")
		}
	})
}

func TestUpdateCampaign(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()

	t.Run("happy path", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "m_upd", "upd@test.com", "pass"))
		c := newTestCampaign(master, nil, "Before Update")
		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatal(err)
		}
		c.Name = "After Update"
		c.IsPublic = false
		c.UpdatedAt = time.Now().Truncate(time.Microsecond)

		if err := repo.UpdateCampaign(ctx, c); err != nil {
			t.Fatalf("UpdateCampaign() unexpected error: %v", err)
		}
		got, err := repo.GetCampaignForUpdate(ctx, c.UUID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "After Update" {
			t.Errorf("Name = %q, want %q", got.Name, "After Update")
		}
		if got.IsPublic {
			t.Error("IsPublic should be false")
		}
	})

	t.Run("not found returns repository.ErrCampaignNotFound", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		c := newTestCampaign(uuid.New(), nil, "Ghost")
		c.UUID = uuid.New()
		c.UpdatedAt = time.Now()
		err := repo.UpdateCampaign(ctx, c)
		if !errors.Is(err, repository.ErrCampaignNotFound) {
			t.Fatalf("expected ErrCampaignNotFound, got %v", err)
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

func insertMatchWithScheduledAt(
	t *testing.T, pool *pgxpool.Pool,
	masterUUID, campaignUUID uuid.UUID,
	title string, scheduledAt time.Time,
) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`INSERT INTO matches (master_uuid, campaign_uuid, title, game_scheduled_at, story_start_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		masterUUID, campaignUUID, title, scheduledAt, time.Now(),
	)
	if err != nil {
		t.Fatalf("insertMatchWithScheduledAt: %v", err)
	}
}

func TestListPublicUpcomingCampaigns(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()
	now := time.Now()

	t.Run("returns campaigns ordered by nearest future match asc", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		requester := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "req", "req@hunter.com", "pass"))
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm", "gm@hunter.com", "pass"))

		cFar := newTestCampaign(master, nil, "Far Campaign")
		cNear := newTestCampaign(master, nil, "Near Campaign")
		if err := repo.CreateCampaign(ctx, cFar); err != nil {
			t.Fatalf("CreateCampaign(cFar): %v", err)
		}
		if err := repo.CreateCampaign(ctx, cNear); err != nil {
			t.Fatalf("CreateCampaign(cNear): %v", err)
		}
		insertMatchWithScheduledAt(t, pool, master, cFar.UUID, "Far Match", now.Add(48*time.Hour))
		insertMatchWithScheduledAt(t, pool, master, cNear.UUID, "Near Match", now.Add(24*time.Hour))

		list, err := repo.ListPublicUpcomingCampaigns(ctx, now, requester)
		if err != nil {
			t.Fatalf("ListPublicUpcomingCampaigns() unexpected error: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("expected 2 campaigns, got %d", len(list))
		}
		if list[0].UUID != cNear.UUID {
			t.Errorf("list[0] = %v, want Near Campaign %v", list[0].UUID, cNear.UUID)
		}
		if list[1].UUID != cFar.UUID {
			t.Errorf("list[1] = %v, want Far Campaign %v", list[1].UUID, cFar.UUID)
		}
		if list[0].NextGameScheduledAt == nil {
			t.Error("list[0].NextGameScheduledAt is nil, want non-nil")
		}
	})

	t.Run("campaign without future match appears last with nil next_game_scheduled_at", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		requester := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "req", "req@hunter.com", "pass"))
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm", "gm@hunter.com", "pass"))

		cWithMatch := newTestCampaign(master, nil, "Has Future Match")
		cNoMatch := newTestCampaign(master, nil, "No Future Match")
		if err := repo.CreateCampaign(ctx, cWithMatch); err != nil {
			t.Fatalf("CreateCampaign(cWithMatch): %v", err)
		}
		if err := repo.CreateCampaign(ctx, cNoMatch); err != nil {
			t.Fatalf("CreateCampaign(cNoMatch): %v", err)
		}
		insertMatchWithScheduledAt(t, pool, master, cWithMatch.UUID, "Future Match", now.Add(24*time.Hour))
		insertMatchWithScheduledAt(t, pool, master, cNoMatch.UUID, "Past Match", now.Add(-24*time.Hour))

		list, err := repo.ListPublicUpcomingCampaigns(ctx, now, requester)
		if err != nil {
			t.Fatalf("ListPublicUpcomingCampaigns() unexpected error: %v", err)
		}
		if len(list) != 2 {
			t.Fatalf("expected 2 campaigns, got %d", len(list))
		}
		if list[0].UUID != cWithMatch.UUID {
			t.Errorf("list[0] = %v, want %v (campaign with future match)", list[0].UUID, cWithMatch.UUID)
		}
		if list[0].NextGameScheduledAt == nil {
			t.Error("list[0].NextGameScheduledAt is nil, want non-nil")
		}
		if list[1].UUID != cNoMatch.UUID {
			t.Errorf("list[1] = %v, want %v (campaign without future match)", list[1].UUID, cNoMatch.UUID)
		}
		if list[1].NextGameScheduledAt != nil {
			t.Errorf("list[1].NextGameScheduledAt = %v, want nil", list[1].NextGameScheduledAt)
		}
	})

	t.Run("excludes campaigns owned by requesting user", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		requester := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "req", "req@hunter.com", "pass"))
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm", "gm@hunter.com", "pass"))

		cOwn := newTestCampaign(requester, nil, "Own Campaign")
		cOther := newTestCampaign(master, nil, "Other Campaign")
		if err := repo.CreateCampaign(ctx, cOwn); err != nil {
			t.Fatalf("CreateCampaign(cOwn): %v", err)
		}
		if err := repo.CreateCampaign(ctx, cOther); err != nil {
			t.Fatalf("CreateCampaign(cOther): %v", err)
		}

		list, err := repo.ListPublicUpcomingCampaigns(ctx, now, requester)
		if err != nil {
			t.Fatalf("ListPublicUpcomingCampaigns() unexpected error: %v", err)
		}
		if len(list) != 1 {
			t.Fatalf("expected 1 campaign, got %d", len(list))
		}
		if list[0].UUID != cOther.UUID {
			t.Errorf("list[0] = %v, want Other Campaign %v", list[0].UUID, cOther.UUID)
		}
	})

	t.Run("excludes non-public campaigns", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		requester := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "req", "req@hunter.com", "pass"))
		master := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm", "gm@hunter.com", "pass"))

		cPrivate := newTestCampaign(master, nil, "Private Campaign")
		cPrivate.IsPublic = false
		if err := repo.CreateCampaign(ctx, cPrivate); err != nil {
			t.Fatalf("CreateCampaign(cPrivate): %v", err)
		}

		list, err := repo.ListPublicUpcomingCampaigns(ctx, now, requester)
		if err != nil {
			t.Fatalf("ListPublicUpcomingCampaigns() unexpected error: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("expected empty list, got %d campaigns", len(list))
		}
	})

	t.Run("empty when no public campaigns from other users", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		requester := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "req", "req@hunter.com", "pass"))

		list, err := repo.ListPublicUpcomingCampaigns(ctx, now, requester)
		if err != nil {
			t.Fatalf("ListPublicUpcomingCampaigns() unexpected error: %v", err)
		}
		if len(list) != 0 {
			t.Errorf("expected empty list, got %d campaigns", len(list))
		}
	})
}

// 32 emojis simples cabem no VARCHAR(32): o limite conta code points, não bytes.
func TestCreateCampaign_EmojiNameFitsVarchar(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgCampaign.NewRepository(pool)
	ctx := context.Background()
	masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "emojimaster", "emojimaster@hunter.com", "pass"))

	name := strings.Repeat("😀", 32)
	c := newTestCampaign(masterUUID, nil, name)
	c.CallLink = "https://meet.example.com/x"
	c.BriefInitialDescription = strings.Repeat("😀", 255)
	if err := repo.CreateCampaign(ctx, c); err != nil {
		t.Fatalf("CreateCampaign() with 32 emoji name: %v", err)
	}
	got, err := repo.GetCampaign(ctx, c.UUID)
	if err != nil {
		t.Fatalf("GetCampaign(): %v", err)
	}
	if got.Name != name {
		t.Errorf("Name = %q, want %q", got.Name, name)
	}
}

func TestPublicCampaignScheduleFollowsMatchVisibility(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	pgtest.TruncateAll(t, pool)
	ctx := t.Context()
	repo := pgCampaign.NewRepository(pool)
	owner := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "owner", "owner@test.com", "pass"))
	visitor := pgtest.InsertTestUser(t, pool, "visitor", "visitor@test.com", "pass")
	visitorID := mustParseUUID(t, visitor)
	now := time.Now().UTC().Truncate(time.Second)
	mixed := newTestCampaign(owner, nil, "Mixed")
	early := newTestCampaign(owner, nil, "Early")
	hidden := newTestCampaign(owner, nil, "Private matches")
	for _, c := range []*entityCampaign.Campaign{mixed, early, hidden} {
		if err := repo.CreateCampaign(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	later := func(hours int) time.Time { return now.Add(time.Duration(hours) * time.Hour) }
	insertMatchWithScheduledAt(t, pool, owner, hidden.UUID, "Hidden", later(1))
	insertMatchWithScheduledAt(t, pool, owner, mixed.UUID, "Private", later(2))
	insertMatchWithScheduledAt(t, pool, owner, early.UUID, "Public first", later(3))
	insertMatchWithScheduledAt(t, pool, owner, mixed.UUID, "Public later", later(4))
	if _, err := pool.Exec(ctx, "UPDATE matches SET is_public=false WHERE title IN ('Hidden','Private')"); err != nil {
		t.Fatal(err)
	}
	check := func(name string, reader, first, second uuid.UUID, firstHour int) {
		t.Helper()
		got, err := repo.ListPublicUpcomingCampaigns(ctx, now, reader)
		if err != nil || len(got) != 3 {
			t.Fatalf("%s: campaigns %v, err %v", name, got, err)
		}
		for i, id := range []uuid.UUID{first, second} {
			date := got[i].NextGameScheduledAt
			want := later(firstHour + i)
			if got[i].UUID != id || date == nil || !date.Equal(want) {
				t.Errorf("%s[%d]: got %s %v, want %s %v", name, i, got[i].UUID, date, id, want)
			}
		}
		if got[2].UUID != hidden.UUID || got[2].NextGameScheduledAt != nil {
			t.Errorf("%s: expected undated campaign last, got %s %v", name, got[2].Name, got[2].NextGameScheduledAt)
		}
	}
	check("visitor", visitorID, early.UUID, mixed.UUID, 3)
	// Uma ficha aceita só libera os horários da própria campanha, mesmo sem inscrição.
	campaignID := mixed.UUID.String()
	pgtest.InsertTestCharacterSheet(t, pool, &visitor, nil, &campaignID, "Gon")
	check("member", visitorID, mixed.UUID, early.UUID, 2)

	otherVisitorID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "other", "other@test.com", "pass"))
	check("second visitor", otherVisitorID, early.UUID, mixed.UUID, 3)
}
