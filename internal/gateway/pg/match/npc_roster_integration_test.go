//go:build integration

package match_test

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	appcampaign "github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	pgcampaign "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	pgMatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDeleteMatchWithNPC(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	repo := pgMatch.NewRepository(pool)
	deleteMatch := appmatch.NewDeleteMatchUC(repo)
	deleteCampaign := appcampaign.NewDeleteCampaignUC(pgcampaign.NewRepository(pool))

	for _, tc := range []struct {
		name              string
		campaign, started bool
		wantErr           error
	}{
		{name: "delete match"},
		{name: "delete campaign", campaign: true},
		{name: "keep started match", started: true, wantErr: appmatch.ErrMatchAlreadyStarted},
		{name: "keep campaign with started match", campaign: true, started: true, wantErr: appcampaign.ErrCampaignHasStartedMatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			ctx := t.Context()
			master := pgtest.InsertTestUser(t, pool, "master", "master@test.com", "pass")
			player := pgtest.InsertTestUser(t, pool, "player", "player@test.com", "pass")
			campaign := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
			match := pgtest.InsertTestMatch(t, pool, master, campaign, "Match")
			npc := pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "Guard")
			sheet := pgtest.InsertTestCharacterSheet(t, pool, &player, nil, &campaign, "Hero")
			enrollment := pgtest.InsertTestEnrollment(t, pool, match, sheet, "accepted")
			matchID, masterID := mustParseUUID(t, match), mustParseUUID(t, master)
			now := time.Now().UTC().Truncate(time.Microsecond)
			participant, err := repo.AddNPCParticipant(ctx, matchID, mustParseUUID(t, npc), now)
			if err != nil {
				t.Fatal(err)
			}
			if tc.started {
				if err := repo.StartMatch(ctx, matchID, now); err != nil {
					t.Fatal(err)
				}
			}

			if tc.campaign {
				err = deleteCampaign.Delete(ctx, &appcampaign.DeleteCampaignInput{CampaignUUID: mustParseUUID(t, campaign), MasterUUID: masterID})
			} else {
				err = deleteMatch.Delete(ctx, &appmatch.DeleteMatchInput{MatchUUID: matchID, MasterUUID: masterID})
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("delete = %v, want %v", err, tc.wantErr)
			}

			var hasMatch, hasNPC, hasEnrollment, hasCampaign bool
			err = pool.QueryRow(ctx, `SELECT
				EXISTS (SELECT FROM matches WHERE uuid = $1),
				EXISTS (SELECT FROM match_participants WHERE uuid = $2),
				EXISTS (SELECT FROM enrollments WHERE uuid = $3),
				EXISTS (SELECT FROM campaigns WHERE uuid = $4)`,
				match, participant.UUID, enrollment, campaign).Scan(&hasMatch, &hasNPC, &hasEnrollment, &hasCampaign)
			if err != nil {
				t.Fatal(err)
			}
			wantCampaign := !tc.campaign || tc.started
			if hasMatch != tc.started || hasNPC != tc.started || hasEnrollment != tc.started || hasCampaign != wantCampaign {
				t.Fatalf("match %t, npc participant %t, enrollment %t, campaign %t", hasMatch, hasNPC, hasEnrollment, hasCampaign)
			}
			var sheets int
			err = pool.QueryRow(ctx, `SELECT count(*) FROM character_sheets
				WHERE ((uuid = $1 AND master_uuid = $2) OR (uuid = $3 AND player_uuid = $4))
				AND campaign_uuid IS NOT DISTINCT FROM CASE WHEN $5 THEN $6::uuid END`,
				npc, master, sheet, player, wantCampaign, campaign).Scan(&sheets)
			if err != nil || sheets != 2 {
				t.Fatalf("sheets with expected owner and campaign = %d, want 2: %v", sheets, err)
			}
		})
	}
}

func TestDeleteCampaignDuringMatchTransition(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	for _, phase := range []string{"start", "end"} {
		t.Run(phase, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			master := pgtest.InsertTestUser(t, pool, "master", "master@test.com", "pass")
			campaign := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
			match := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, master, campaign, "Match"))
			npc := pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "Guard")
			now := time.Now().UTC().Truncate(time.Microsecond)
			repo := pgMatch.NewRepository(pool)
			if _, err := repo.AddNPCParticipant(ctx, match, mustParseUUID(t, npc), now); err != nil {
				t.Fatal(err)
			}
			if phase == "end" {
				if err := repo.StartMatch(ctx, match, now); err != nil {
					t.Fatal(err)
				}
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			uc := appcampaign.NewDeleteCampaignUC(pgcampaign.NewRepository(pool))
			input := &appcampaign.DeleteCampaignInput{CampaignUUID: mustParseUUID(t, campaign), MasterUUID: mustParseUUID(t, master)}
			if phase == "end" {
				// O encerramento já tem a partida e ainda vai atualizar a campanha.
				// A recusa da exclusão precisa sair sem esperar por essa partida.
				if _, err := tx.Exec(ctx, "SELECT 1 FROM matches WHERE uuid = $1 FOR UPDATE", match); err != nil {
					t.Fatal(err)
				}
				if err := uc.Delete(ctx, input); !errors.Is(err, appcampaign.ErrCampaignHasStartedMatch) {
					t.Fatalf("delete while ending = %v", err)
				}
				return
			}

			// A transação externa segura o início até a exclusão esperar pela partida.
			if err := pgMatch.NewRepository(tx).StartMatch(ctx, match, now); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- uc.Delete(ctx, input) }()
			for {
				var waiting bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM pg_locks
					WHERE NOT granted AND pg_backend_pid() = ANY(pg_blocking_pids(pid)))`).Scan(&waiting); err != nil {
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
			if err := <-done; !errors.Is(err, appcampaign.ErrCampaignHasStartedMatch) {
				t.Errorf("delete during start = %v", err)
			}
			if m, err := repo.GetMatch(ctx, match); err != nil || m.GameStartAt == nil {
				t.Fatalf("started match missing: %v", err)
			}
		})
	}
}

func TestParticipantCascadeMigration(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	const before, cascade = 20261226002001, 20261230000004
	pgtest.MigrateTo(t, before)
	ctx := t.Context()
	repo := pgMatch.NewRepository(pool)
	master := pgtest.InsertTestUser(t, pool, "master", "master@test.com", "pass")
	campaign := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
	npc := pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &campaign, "Guard")
	first := pgtest.InsertTestMatch(t, pool, master, campaign, "First")
	second := pgtest.InsertTestMatch(t, pool, master, campaign, "Second")
	now := time.Now().UTC().Truncate(time.Microsecond)
	a := pgtest.InsertTestMatchParticipant(t, pool, first, npc, now)
	b := pgtest.InsertTestMatchParticipant(t, pool, second, npc, now)

	pgtest.MigrateTo(t, cascade)
	var participants int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM match_participants
		WHERE character_sheet_uuid = $1 AND uuid IN ($2, $3)`, npc, a, b).Scan(&participants)
	if err != nil || participants != 2 {
		t.Fatalf("participants after upgrade = %d, want 2: %v", participants, err)
	}
	if err := repo.DeleteMatch(ctx, mustParseUUID(t, first)); err != nil {
		t.Fatal(err)
	}
	pgtest.MigrateTo(t, before)
	secondID := mustParseUUID(t, second)
	var fk *pgconn.PgError
	if err := repo.DeleteMatch(ctx, secondID); !errors.As(err, &fk) || fk.Code != "23503" {
		t.Fatalf("delete after rollback = %v, want foreign key violation", err)
	}
	var matches int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM matches WHERE uuid = $1),
		(SELECT count(*) FROM match_participants WHERE character_sheet_uuid = $2)`,
		first, npc).Scan(&matches, &participants); err != nil || matches != 0 || participants != 1 {
		t.Fatalf("deleted matches restored %d, participants %d: %v", matches, participants, err)
	}
	pgtest.MigrateTo(t, cascade)
	if err := repo.DeleteMatch(ctx, secondID); err != nil {
		t.Fatal(err)
	}
}

func TestAddNPCParticipant(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("adds npc", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_npc_add", "gm_npc_add@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "NPC Add Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "NPC Add Session"))

		sheetUUIDStr := pgtest.InsertTestCharacterSheet(t, pool, nil, &[]string{masterUUID.String()}[0], &[]string{campaignUUID.String()}[0], "Goblin")
		sheetUUID := mustParseUUID(t, sheetUUIDStr)

		joinedAt := time.Now().UTC().Truncate(time.Microsecond)
		p, err := repo.AddNPCParticipant(ctx, matchUUID, sheetUUID, joinedAt)
		if err != nil {
			t.Fatalf("AddNPCParticipant() unexpected error: %v", err)
		}
		if p.Sheet.UUID != sheetUUID {
			t.Errorf("Sheet.UUID = %v, want %v", p.Sheet.UUID, sheetUUID)
		}
		if p.MatchUUID != matchUUID {
			t.Errorf("MatchUUID = %v, want %v", p.MatchUUID, matchUUID)
		}

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 1 {
			t.Fatalf("got %d participants, want 1", len(participants))
		}
		got := participants[0]
		if got.Sheet.PlayerUUID != nil {
			t.Errorf("Sheet.PlayerUUID = %v, want nil", got.Sheet.PlayerUUID)
		}
		if got.Sheet.MasterUUID == nil || *got.Sheet.MasterUUID != masterUUID {
			t.Errorf("Sheet.MasterUUID = %v, want %v", got.Sheet.MasterUUID, masterUUID)
		}
	})

	t.Run("duplicate returns repository.ErrNPCAlreadyInMatch", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_npc_dup", "gm_npc_dup@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "NPC Dup Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "NPC Dup Session"))

		sheetUUIDStr := pgtest.InsertTestCharacterSheet(t, pool, nil, &[]string{masterUUID.String()}[0], &[]string{campaignUUID.String()}[0], "Slime")
		sheetUUID := mustParseUUID(t, sheetUUIDStr)

		joinedAt := time.Now().UTC().Truncate(time.Microsecond)
		if _, err := repo.AddNPCParticipant(ctx, matchUUID, sheetUUID, joinedAt); err != nil {
			t.Fatalf("AddNPCParticipant() first call unexpected error: %v", err)
		}

		_, err := repo.AddNPCParticipant(ctx, matchUUID, sheetUUID, joinedAt)
		if !errors.Is(err, repository.ErrNPCAlreadyInMatch) {
			t.Errorf("error = %v, want %v", err, repository.ErrNPCAlreadyInMatch)
		}

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 1 {
			t.Fatalf("got %d participants, want 1", len(participants))
		}
	})

	t.Run("player sheet is rejected", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_npc_rej", "gm_npc_rej@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "NPC Reject Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "NPC Reject Session"))
		playerUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "p_npc_rej", "p_npc_rej@hunter.com", "pass"))

		sheetUUIDStr := pgtest.InsertTestCharacterSheet(t, pool, &[]string{playerUUID.String()}[0], nil, nil, "Gon")
		sheetUUID := mustParseUUID(t, sheetUUIDStr)

		_, err := repo.AddNPCParticipant(ctx, matchUUID, sheetUUID, time.Now().UTC().Truncate(time.Microsecond))
		if !errors.Is(err, repository.ErrSheetNotEligibleNPC) {
			t.Errorf("error = %v, want %v", err, repository.ErrSheetNotEligibleNPC)
		}

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 0 {
			t.Errorf("got %d participants, want 0", len(participants))
		}
	})
}

func TestRemoveNPCParticipant(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgMatch.NewRepository(pool)
	ctx := context.Background()

	t.Run("removes npc", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_npc_rm", "gm_npc_rm@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "NPC Remove Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "NPC Remove Session"))

		sheetUUIDStr := pgtest.InsertTestCharacterSheet(t, pool, nil, &[]string{masterUUID.String()}[0], &[]string{campaignUUID.String()}[0], "Orc")
		sheetUUID := mustParseUUID(t, sheetUUIDStr)

		joinedAt := time.Now().UTC().Truncate(time.Microsecond)
		if _, err := repo.AddNPCParticipant(ctx, matchUUID, sheetUUID, joinedAt); err != nil {
			t.Fatalf("AddNPCParticipant() unexpected error: %v", err)
		}

		if err := repo.RemoveNPCParticipant(ctx, matchUUID, sheetUUID); err != nil {
			t.Fatalf("RemoveNPCParticipant() unexpected error: %v", err)
		}

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 0 {
			t.Errorf("got %d participants, want 0", len(participants))
		}

		err = repo.RemoveNPCParticipant(ctx, matchUUID, sheetUUID)
		if !errors.Is(err, repository.ErrNPCNotInMatch) {
			t.Errorf("error = %v, want %v", err, repository.ErrNPCNotInMatch)
		}
	})

	t.Run("does not delete player participant", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)

		masterUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "gm_npc_guard", "gm_npc_guard@hunter.com", "pass"))
		campaignUUID := mustParseUUID(t, pgtest.InsertTestCampaign(t, pool, masterUUID.String(), "NPC Guard Campaign"))
		matchUUID := mustParseUUID(t, pgtest.InsertTestMatch(t, pool, masterUUID.String(), campaignUUID.String(), "NPC Guard Session"))
		playerUUID := mustParseUUID(t, pgtest.InsertTestUser(t, pool, "p_npc_guard", "p_npc_guard@hunter.com", "pass"))

		sheetUUIDStr := pgtest.InsertTestCharacterSheet(t, pool, &[]string{playerUUID.String()}[0], nil, nil, "Killua")
		sheetUUID := mustParseUUID(t, sheetUUIDStr)

		joinedAt := time.Now().UTC().Truncate(time.Microsecond)
		pgtest.InsertTestMatchParticipant(t, pool, matchUUID.String(), sheetUUIDStr, joinedAt)

		err := repo.RemoveNPCParticipant(ctx, matchUUID, sheetUUID)
		if !errors.Is(err, repository.ErrNPCNotInMatch) {
			t.Errorf("error = %v, want %v", err, repository.ErrNPCNotInMatch)
		}

		participants, err := repo.ListParticipantsByMatchUUID(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListParticipantsByMatchUUID() unexpected error: %v", err)
		}
		if len(participants) != 1 {
			t.Fatalf("got %d participants, want 1 (player must remain)", len(participants))
		}
		if participants[0].Sheet.UUID != sheetUUID {
			t.Errorf("remaining participant Sheet.UUID = %v, want %v", participants[0].Sheet.UUID, sheetUUID)
		}
	})
}
