//go:build integration

package round_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/api/auth"
	apiMatch "github.com/422UR4H/HxH_RPG_System/internal/app/api/match"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/actioncodec"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
	matchPg "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	sheetPg "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPersistTurnClose(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()

	t.Run("happy path — persists scene, round, turn, action atomically", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm1", "gm1@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp1")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match1")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)
		// The actor is the CHARACTER SHEET, not the player — that is what Action.actorID has
		// carried since phase 2, and what a real match hands this repository.
		sheetUUID := pgtest.InsertTestCharacterSheet(t, pool, &masterUUID, nil, &campaignUUID, "hero1")
		actorUUIDParsed, _ := uuid.Parse(sheetUUID)

		sc := sceneentity.NewScene(enum.Battle, "Arena")
		r := roundentity.NewRound(enum.Free)

		act := action.NewAction(
			actorUUIDParsed,
			nil,
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil,
		)
		actCopy := *act
		tRn := turnentity.NewTurn(actCopy)
		tRn.Close(time.Now())

		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r, Turn: tRn, Action: act, MatchUUID: matchUUIDParsed,
		})
		if err != nil {
			t.Fatalf("PersistTurnClose error: %v", err)
		}

		var sceneCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM scenes WHERE uuid = $1`, sc.GetID()).Scan(&sceneCount) //nolint:errcheck
		if sceneCount != 1 {
			t.Errorf("expected 1 scene row, got %d", sceneCount)
		}

		var roundCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM rounds WHERE uuid = $1`, r.GetID()).Scan(&roundCount) //nolint:errcheck
		if roundCount != 1 {
			t.Errorf("expected 1 round row, got %d", roundCount)
		}

		var turnCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tRn.GetID()).Scan(&turnCount) //nolint:errcheck
		if turnCount != 1 {
			t.Errorf("expected 1 turn row, got %d", turnCount)
		}

		var actionCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM actions WHERE actor_uuid = $1`, actorUUIDParsed).Scan(&actionCount) //nolint:errcheck
		if actionCount != 1 {
			t.Errorf("expected 1 action row, got %d", actionCount)
		}
	})

	t.Run("persists the turn's reactions, with their declared kind", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm3", "gm3@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp3")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match3")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)

		attackerUUID, _ := uuid.Parse(
			pgtest.InsertTestCharacterSheet(t, pool, &masterUUID, nil, &campaignUUID, "attacker"))
		// An NPC: a sheet with no player. The FK has to accept it, or the master could never
		// persist a turn of theirs.
		npcUUID, _ := uuid.Parse(
			pgtest.InsertTestCharacterSheet(t, pool, nil, &masterUUID, &campaignUUID, "npc"))

		sc := sceneentity.NewScene(enum.Battle, "Arena")
		r := roundentity.NewRound(enum.Race)

		act := action.NewAction(
			attackerUUID, []uuid.UUID{npcUUID}, uuid.Nil, nil, action.ActionSpeed{},
			nil, nil, &action.Attack{}, nil, nil, nil, nil,
		)

		// The NPC repels. Its kind is declared; nothing about the shape says "repel".
		repel := action.NewAction(
			npcUUID, nil, act.GetID(), nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil,
		)
		repel.ReactionKind = action.ReactRepel
		repel.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: "Sword", Result: 17}}

		actCopy := *act
		tRn := turnentity.NewTurn(actCopy)
		tRn.AddReaction(repel)
		tRn.Close(time.Now())

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r, Turn: tRn, Action: act, MatchUUID: matchUUIDParsed,
		}); err != nil {
			t.Fatalf("PersistTurnClose error: %v", err)
		}

		var rowCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM actions WHERE turn_uuid = $1`, tRn.GetID()).Scan(&rowCount) //nolint:errcheck
		if rowCount != 2 {
			t.Fatalf("expected the action and its reaction, got %d rows", rowCount)
		}

		var kind, rowType string
		var reactTo uuid.UUID
		var repelJSON []byte
		err := pool.QueryRow(ctx,
			`SELECT type, reaction_kind, react_to_uuid, repel FROM actions WHERE uuid = $1`,
			repel.GetID(),
		).Scan(&rowType, &kind, &reactTo, &repelJSON)
		if err != nil {
			t.Fatalf("reading the reaction row: %v", err)
		}
		if rowType != "reaction" {
			t.Errorf("expected type %q, got %q", "reaction", rowType)
		}
		if kind != string(action.ReactRepel) {
			t.Errorf("expected reaction_kind %q, got %q", action.ReactRepel, kind)
		}
		if reactTo != act.GetID() {
			t.Errorf("expected react_to_uuid %s, got %s", act.GetID(), reactTo)
		}
		if len(repelJSON) == 0 {
			t.Error("expected the repel component to be persisted, got SQL NULL")
		}
	})

	t.Run("ON CONFLICT upsert — second call with same scene/round UUIDs is idempotent", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm2", "gm2@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp2")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match2")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)
		sheetUUID := pgtest.InsertTestCharacterSheet(t, pool, &masterUUID, nil, &campaignUUID, "hero2")
		actorUUIDParsed, _ := uuid.Parse(sheetUUID)

		sc := sceneentity.NewScene(enum.Roleplay, "Inn")
		r := roundentity.NewRound(enum.Free)

		// First call
		act1 := action.NewAction(
			actorUUIDParsed,
			nil,
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil,
		)
		act1Copy := *act1
		tRn1 := turnentity.NewTurn(act1Copy)
		tRn1.Close(time.Now())
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r, Turn: tRn1, Action: act1, MatchUUID: matchUUIDParsed,
		}); err != nil {
			t.Fatalf("first PersistTurnClose error: %v", err)
		}

		// Second call with same scene/round UUIDs — only new turn+action should insert
		act2 := action.NewAction(
			actorUUIDParsed,
			nil,
			uuid.Nil,
			nil,
			action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil,
		)
		act2Copy := *act2
		tRn2 := turnentity.NewTurn(act2Copy)
		tRn2.Close(time.Now())
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r, Turn: tRn2, Action: act2, MatchUUID: matchUUIDParsed,
		}); err != nil {
			t.Fatalf("second PersistTurnClose error: %v", err)
		}

		var sceneCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM scenes WHERE uuid = $1`, sc.GetID()).Scan(&sceneCount) //nolint:errcheck
		if sceneCount != 1 {
			t.Errorf("expected exactly 1 scene row after two calls, got %d", sceneCount)
		}

		var roundCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM rounds WHERE uuid = $1`, r.GetID()).Scan(&roundCount) //nolint:errcheck
		if roundCount != 1 {
			t.Errorf("expected exactly 1 round row after two calls, got %d", roundCount)
		}

		var turnCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM turns`).Scan(&turnCount) //nolint:errcheck
		if turnCount != 2 {
			t.Errorf("expected 2 turn rows after two calls, got %d", turnCount)
		}
	})
}

func TestFindActiveSession(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()

	t.Run("returns nil when no active session exists", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm1", "gm1@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp1")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match1")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)

		data, err := repo.FindActiveSession(ctx, matchUUIDParsed)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if data != nil {
			t.Errorf("expected nil, got %+v", data)
		}
	})

	t.Run("returns active session when scene and round are open", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm2", "gm2@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp2")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match2")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)

		sceneUUID := pgtest.InsertTestScene(t, pool, matchUUID, "Battle")
		roundUUID := pgtest.InsertTestRound(t, pool, sceneUUID, "Free")

		data, err := repo.FindActiveSession(ctx, matchUUIDParsed)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if data == nil {
			t.Fatal("expected non-nil ActiveSessionData")
		}
		if data.SceneID.String() != sceneUUID {
			t.Errorf("expected SceneID %s, got %s", sceneUUID, data.SceneID)
		}
		if data.RoundID.String() != roundUUID {
			t.Errorf("expected RoundID %s, got %s", roundUUID, data.RoundID)
		}
		if data.Category != "Battle" {
			t.Errorf("expected category Battle, got %q", data.Category)
		}
		if data.Mode != "Free" {
			t.Errorf("expected mode Free, got %q", data.Mode)
		}
	})

	t.Run("ignores finished scenes", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm3", "gm3@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp3")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match3")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)

		sceneUUID := pgtest.InsertTestScene(t, pool, matchUUID, "Roleplay")
		pgtest.InsertTestRound(t, pool, sceneUUID, "Free")

		// Close the scene
		pool.Exec(ctx, `UPDATE scenes SET finished_at = $1 WHERE uuid = $2`, time.Now(), sceneUUID) //nolint:errcheck

		data, err := repo.FindActiveSession(ctx, matchUUIDParsed)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if data != nil {
			t.Errorf("expected nil for finished scene, got %+v", data)
		}
	})
}

// O fechamento da cena antiga leva, numa transação, o finished_at da cena e do round, o
// resumo final e o fim na história da cena, e o relógio.
func TestCloseSceneAndRound(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()

	t.Run("happy path — closes the pair with the final description, story end and clock", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", base)
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, base, true, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound: %v", err)
		}

		at := base.Add(time.Hour)
		storyEnd := time.Date(2000, 1, 1, 23, 59, 59, 0, time.UTC)
		final := "Os bandidos fugiram"
		sc.Close(at)
		sc.BriefFinalDescription = &final
		sc.SetStoryFinishedAt(storyEnd)
		rd.SetDrained(true)
		rd.Close(at)

		err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sc, Round: rd}, clockSnap(storyEnd, storyEnd), appmatch.RoundCloseWrites{})
		if err != nil {
			t.Fatalf("CloseSceneAndRound error: %v", err)
		}

		var sceneFinishedAt, roundFinishedAt, storyFinished time.Time
		var gotFinal *string
		var drained bool
		pool.QueryRow(ctx, `SELECT finished_at, brief_final_description, story_finished_at FROM scenes WHERE uuid = $1`, sc.GetID()).Scan(&sceneFinishedAt, &gotFinal, &storyFinished) //nolint:errcheck
		pool.QueryRow(ctx, `SELECT finished_at, drained FROM rounds WHERE uuid = $1`, rd.GetID()).Scan(&roundFinishedAt, &drained)                                                     //nolint:errcheck

		if !sceneFinishedAt.Equal(at) || !roundFinishedAt.Equal(at) {
			t.Errorf("finished_at scene %v / round %v, want %v", sceneFinishedAt, roundFinishedAt, at)
		}
		if gotFinal == nil || *gotFinal != final {
			t.Errorf("brief_final_description = %v, want %q", gotFinal, final)
		}
		if !storyFinished.Equal(storyEnd) {
			t.Errorf("story_finished_at = %v, want %v (naive, no zone shift)", storyFinished, storyEnd)
		}
		if !drained {
			t.Error("rounds.drained = false, want true")
		}
		snap, err := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID)
		if err != nil || snap == nil || !snap.StoryAt.Equal(storyEnd) {
			t.Errorf("clock = %+v (%v), want story_at %v", snap, err, storyEnd)
		}
	})

	t.Run("a pair that was never a row lands closed", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		at := time.Date(2026, 11, 8, 11, 0, 0, 0, time.UTC)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "", at)
		rd := roundentity.ReconstructRound(uuid.New(), enum.Free, at, false, false)
		sc.Close(at)
		rd.Close(at)
		if err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sc, Round: rd}, nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("CloseSceneAndRound error: %v", err)
		}
		if finished, exists, open := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !exists || finished == nil || open != 0 {
			t.Errorf("round row exists=%v finished=%v open=%d, want a closed row", exists, finished, open)
		}
		if snap, _ := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID); snap != nil {
			t.Errorf("a nil clock wrote %+v", snap)
		}
	})

	t.Run("an end that is not closed is refused", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.NewScene(enum.Roleplay, "")
		rd := roundentity.NewRound(enum.Free)
		if err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sc, Round: rd}, nil, appmatch.RoundCloseWrites{}); err == nil {
			t.Error("CloseSceneAndRound accepted a round with no finished_at")
		}
	})
}

// resolutionFixture is a match, a master, and two character sheets to attack and be
// attacked — everything TestPersistTurnCloseWritesTheSettledResolution and its neighbour
// need to build a turn whose action targets a real FK-satisfying victim.
type resolutionFixture struct {
	matchUUID                  uuid.UUID
	masterUUID                 uuid.UUID
	scene                      *sceneentity.Scene
	round                      *roundentity.Round
	attackerSheet, victimSheet uuid.UUID
}

func seedMatchAndSheets(t *testing.T, pool *pgxpool.Pool) resolutionFixture {
	t.Helper()
	masterUUID := pgtest.InsertTestUser(t, pool, "gm-resolution", "gm-resolution@test.com", "pass")
	masterUUIDParsed, err := uuid.Parse(masterUUID)
	if err != nil {
		t.Fatalf("parse master uuid: %v", err)
	}
	campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "CampResolution")
	matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "MatchResolution")
	matchUUIDParsed, err := uuid.Parse(matchUUID)
	if err != nil {
		t.Fatalf("parse match uuid: %v", err)
	}
	attackerUUID, err := uuid.Parse(
		pgtest.InsertTestCharacterSheet(t, pool, &masterUUID, nil, &campaignUUID, "attacker"))
	if err != nil {
		t.Fatalf("parse attacker uuid: %v", err)
	}
	// An NPC victim: a sheet with no player, same as the reaction test above.
	victimUUID, err := uuid.Parse(
		pgtest.InsertTestCharacterSheet(t, pool, nil, &masterUUID, &campaignUUID, "victim"))
	if err != nil {
		t.Fatalf("parse victim uuid: %v", err)
	}
	return resolutionFixture{
		matchUUID:     matchUUIDParsed,
		masterUUID:    masterUUIDParsed,
		scene:         sceneentity.NewScene(enum.Battle, "Arena"),
		round:         roundentity.NewRound(enum.Free),
		attackerSheet: attackerUUID,
		victimSheet:   victimUUID,
	}
}

func buildAttackAction(t *testing.T, attackerID, victimID uuid.UUID) *action.Action {
	t.Helper()
	return action.NewAction(
		attackerID, []uuid.UUID{victimID}, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, &action.Attack{}, nil, nil, nil, nil,
	)
}

func TestPersistTurnCloseWritesTheSettledResolution(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	// hitOutcome/dodgeOutcome/defenseOutcome carry real, distinct non-zero values in every
	// field — not just the flat damage numbers — because the round trip below has to prove
	// the derived roll math (Bias/Modifier/Passive/DiceTotal) survives, not merely that the
	// JSONB column is non-NULL.
	hitOutcome := service.RollOutcome{
		SkillName: "Strength", SkillValue: 5, Dice: []int{6, 4}, DiceTotal: 10,
		Bias: 1, Modifier: 2, Total: 13,
	}
	dodgeOutcome := service.RollOutcome{
		SkillName: "Legerity", SkillValue: 4, Dice: []int{3, 2}, DiceTotal: 5,
		Bias: -1, Passive: true, Total: 4,
	}
	defenseOutcome := service.RollOutcome{
		SkillName: "Fortitude", SkillValue: 2, DiceTotal: 0, Modifier: 1, Passive: true, Total: 3,
	}
	// The payout's scope is ScopeOnly, not ScopeAnyone: the earlier version of this test only
	// ever drove ScopeAnyone through the real persistence path, leaving ScopeOnly/ScopeAllBut
	// covered at the unit level only.
	payoutScope := match.ScopeOnly(fx.attackerSheet)

	res := &service.TurnResolution{
		IsSettled:    true,
		ActionResult: service.RollResult{SkillName: "Legerity", Total: 19, DiceRolled: []int{10, 9}},
		CharacterResults: []service.CharacterResult{{
			TargetID: fx.victimSheet, RawDamage: 11, DefenseApplied: 3, EffectiveDamage: 8,
			ReactionKind: string(action.ReactRepel),
			Hit:          hitOutcome, Dodge: dodgeOutcome, Defense: defenseOutcome,
			Ladder: service.LadderOutcome{Rung: service.RungNearMiss, Margin: -4, Difference: 4},
			Payouts: []match.Modifier{{
				Amount: -4, Applies: match.DimActionSpeed, Source: match.SourceSystem,
				// A vida real dos pagamentos do duelo (dono e PO, 2026-12-19): até o próximo ato do dono.
				Against: payoutScope, ExpiresAt: match.LifetimeNextOwnAct,
				Reason: "parry penalty",
			}},
		}},
		WallResults: []service.WallResult{{
			UpdatedWall:     mapentity.WallSegment{ID: "wall-north-1"},
			EffectiveDamage: 7, ReboundDamage: 2, Kind: service.WallResultKindAttack,
		}},
	}

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Resolution: res,
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var raw []byte
	if err := pool.QueryRow(ctx,
		`SELECT resolution FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&raw); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("turns.resolution is NULL — the collision was not persisted")
	}

	got := roundrepo.DecodeResolution(raw)
	if got == nil || len(got.CharacterResults) != 1 {
		t.Fatalf("round trip lost the character results: %+v", got)
	}
	cr := got.CharacterResults[0]
	if cr.EffectiveDamage != 8 || cr.RawDamage != 11 {
		t.Fatalf("damage did not survive: raw=%d effective=%d", cr.RawDamage, cr.EffectiveDamage)
	}
	if cr.Ladder.Rung != service.RungNearMiss || cr.Ladder.Difference != 4 {
		t.Fatalf("the ladder did not survive: %+v", cr.Ladder)
	}
	if len(cr.Payouts) != 1 {
		t.Fatalf("expected 1 payout, got %+v", cr.Payouts)
	}
	// A non-anyone scope, through the real persistence path: Kind AND ID both have to
	// survive, or a ScopeOnly modifier would read back applying to nobody or to everybody.
	if cr.Payouts[0].Against.Kind() != payoutScope.Kind() || cr.Payouts[0].Against.ID() != fx.attackerSheet {
		t.Fatalf("the payout's non-anyone scope did not survive: %+v", cr.Payouts[0].Against)
	}
	if cr.Payouts[0].ExpiresAt != match.LifetimeNextOwnAct {
		t.Fatalf("the payout's lifetime did not survive: got %q, want %q",
			cr.Payouts[0].ExpiresAt, match.LifetimeNextOwnAct)
	}
	// RollOutcome carries a []int (Dice), so it is not comparable with == — reflect.DeepEqual
	// is the straightforward way to assert every field round-tripped, dice slice included.
	if !reflect.DeepEqual(cr.Hit, hitOutcome) {
		t.Fatalf("the hit roll's derived math did not survive: got %+v, want %+v", cr.Hit, hitOutcome)
	}
	if !reflect.DeepEqual(cr.Dodge, dodgeOutcome) {
		t.Fatalf("the dodge roll's derived math did not survive: got %+v, want %+v", cr.Dodge, dodgeOutcome)
	}
	if !reflect.DeepEqual(cr.Defense, defenseOutcome) {
		t.Fatalf("the defense roll's derived math did not survive: got %+v, want %+v", cr.Defense, defenseOutcome)
	}
	if len(got.WallResults) != 1 {
		t.Fatalf("expected 1 wall result, got %+v", got.WallResults)
	}
	wr := got.WallResults[0]
	if wr.UpdatedWall.ID != "wall-north-1" || wr.EffectiveDamage != 7 || wr.ReboundDamage != 2 ||
		wr.Kind != service.WallResultKindAttack {
		t.Fatalf("the wall result did not survive: %+v", wr)
	}
}

// B13: an escape's verdict — and where the master put a failed one — is part of the settled
// resolution, so the history can say why a piece moved (or did not) a year later. Three
// shapes: no escape at all (nil must stay nil, not become a zero verdict), one that escaped,
// and one that failed with the master's landing.
func TestPersistTurnCloseKeepsTheEscape(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	landing := [3]int{7, 6, 0}
	noEscape, escaped, landed := uuid.New(), uuid.New(), uuid.New()
	res := &service.TurnResolution{
		IsSettled: true,
		CharacterResults: []service.CharacterResult{
			{TargetID: noEscape},
			{TargetID: escaped, ReactionKind: string(action.ReactEscape),
				Escape: &service.EscapeResult{MovePassed: true, DodgePassed: true, Escaped: true}},
			{TargetID: landed, ReactionKind: string(action.ReactEscapeGuard),
				Escape: &service.EscapeResult{DodgePassed: true, Landing: &landing}},
		},
	}
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Resolution: res,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var raw []byte
	if err := pool.QueryRow(ctx,
		`SELECT resolution FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&raw); err != nil {
		t.Fatalf("read back: %v", err)
	}
	got := roundrepo.DecodeResolution(raw)
	if got == nil || len(got.CharacterResults) != 3 {
		t.Fatalf("round trip lost the character results: %+v", got)
	}
	byTarget := map[uuid.UUID]service.CharacterResult{}
	for _, cr := range got.CharacterResults {
		byTarget[cr.TargetID] = cr
	}
	if e := byTarget[noEscape].Escape; e != nil {
		t.Fatalf("a result with no escape read back with one: %+v", *e)
	}
	if e := byTarget[escaped].Escape; e == nil || *e != (service.EscapeResult{MovePassed: true, DodgePassed: true, Escaped: true}) {
		t.Fatalf("the escaped verdict did not survive: %+v", e)
	}
	e := byTarget[landed].Escape
	if e == nil || e.Escaped || e.MovePassed || !e.DodgePassed || e.Landing == nil || *e.Landing != landing {
		t.Fatalf("the failed escape and its landing did not survive: %+v", e)
	}
}

func TestPersistTurnCloseAcceptsANilResolution(t *testing.T) {
	// A turn with nothing resolvable still closes. NULL, not an error, and not a zero-value
	// record that would read back as "a collision that produced nothing".
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Resolution: nil,
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var raw []byte
	if err := pool.QueryRow(ctx,
		`SELECT resolution FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&raw); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if raw != nil {
		t.Fatalf("expected SQL NULL for a nil resolution, got %d bytes", len(raw))
	}
}

func TestPersistTurnCloseWritesOverriddenValues(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Overrides: []match.OverriddenValue{{
			ActionID: act.GetID(), Field: "skills", Origin: match.OriginPlayer,
			MasterUUID: fx.masterUUID, At: time.Now(),
			Original: []action.Skill{{SkillName: "Acrobatics"}},
		}},
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM overridden_action_values WHERE action_uuid = $1`,
		act.GetID()).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("wrote %d rows, want 1 — one row per field", n)
	}

	// A nil Original must land as SQL NULL — "there was no value" — not the JSON string
	// 'null', which would claim there was a value and it was null.
	var isNull bool
	if err := pool.QueryRow(ctx,
		`SELECT original_value IS NULL FROM overridden_action_values
		 WHERE action_uuid = $1 AND field = 'skills'`,
		act.GetID()).Scan(&isNull); err != nil {
		t.Fatalf("read original_value: %v", err)
	}
	if isNull {
		t.Fatal("original_value is NULL, want the marshaled []action.Skill")
	}
}

func TestPersistTurnCloseWritesNoRowForAnUneditedTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Overrides: nil,
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM overridden_action_values WHERE action_uuid = $1`,
		act.GetID()).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Fatalf("wrote %d rows, want 0 — a turn the master never touched leaves no trace", n)
	}
}

// TestPersistTurnCloseWritesTheTurnsMasterActions: what the master did inside an open turn is
// written in the SAME transaction as the turn (owner decision, 2026-10-01) — both land, or
// neither does. A master action that fails to insert rolls the turn back with it.
func TestPersistTurnCloseWritesTheTurnsMasterActions(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	build := func(t *testing.T, fx resolutionFixture, tn *turnentity.Turn, masterUUID uuid.UUID) masteraction.Record {
		t.Helper()
		turnID := tn.GetID()
		return masteraction.Record{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: fx.scene.GetID(),
			RoundUUID: fx.round.GetID(), TurnUUID: &turnID, MasterUUID: masterUUID,
			Kind: masteraction.KindMovePiece, Content: []byte(`{"characterId":"c","pieceId":"p"}`),
			Views:      map[uuid.UUID]masteraction.View{fx.masterUUID: masteraction.ViewFull},
			HappenedAt: time.Now().UTC().Truncate(time.Microsecond),
		}
	}
	countOf := func(t *testing.T, q string, id uuid.UUID) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, id).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("writes the turn and its master actions together", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		recs := []masteraction.Record{build(t, fx, tn, fx.masterUUID), build(t, fx, tn, fx.masterUUID)}

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
			MatchUUID: fx.matchUUID, MasterActions: recs,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM master_actions WHERE turn_uuid = $1`, tn.GetID()); n != 2 {
			t.Fatalf("master_actions rows for the turn = %d, want 2", n)
		}
		var views []byte
		if err := pool.QueryRow(ctx, `SELECT jsonb_object_agg(player_uuid,verdict) FROM master_action_viewers WHERE master_action_uuid=$1`, recs[0].UUID).Scan(&views); err != nil {
			t.Fatalf("read views: %v", err)
		}
		if len(views) <= 2 {
			t.Fatalf("views = %s, want what the record carried", views)
		}
	})

	t.Run("a master action that fails to insert rolls the turn back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		// A master who is not a user: master_actions.master_uuid's FK refuses it.
		bad := build(t, fx, tn, uuid.New())

		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
			MatchUUID: fx.matchUUID, MasterActions: []masteraction.Record{build(t, fx, tn, fx.masterUUID), bad},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a master action the database refuses")
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 0 {
			t.Fatalf("turns rows = %d, want 0 — the turn must not outlive its master actions' failure", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM master_actions WHERE turn_uuid = $1`, tn.GetID()); n != 0 {
			t.Fatalf("master_actions rows = %d, want 0 — the good one must roll back too", n)
		}
	})
}

// TestPersistTurnCloseWritesTheTurnsCancelledActions: an action cancelled while a turn was open
// is written in that turn's own transaction (spec 2026-10-10 §8.1 P7) — both land, or neither.
func TestPersistTurnCloseWritesTheTurnsCancelledActions(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	build := func(t *testing.T, fx resolutionFixture, tn *turnentity.Turn, actor uuid.UUID) cancelledaction.Record {
		t.Helper()
		turnID := tn.GetID()
		act := buildAttackAction(t, actor, fx.victimSheet)
		act.SystemBias = -1
		return cancelledaction.Record{
			UUID: act.GetID(), MatchUUID: fx.matchUUID, SceneUUID: fx.scene.GetID(),
			RoundUUID: fx.round.GetID(), TurnUUID: &turnID, ActorUUID: actor,
			CancelledBy: fx.masterUUID, Action: *act,
			CancelledAt: time.Now().UTC().Truncate(time.Microsecond),
		}
	}
	countOf := func(t *testing.T, q string, id uuid.UUID) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, id).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("writes the turn and its cancelled actions together", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		rec := build(t, fx, tn, fx.victimSheet)

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
			MatchUUID: fx.matchUUID, CancelledActions: []cancelledaction.Record{rec},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		var raw []byte
		var turnUUID *uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT turn_uuid, action FROM cancelled_actions WHERE uuid = $1`, rec.UUID).
			Scan(&turnUUID, &raw); err != nil {
			t.Fatalf("read cancelled action: %v", err)
		}
		if turnUUID == nil || *turnUUID != tn.GetID() {
			t.Fatalf("turn_uuid = %v, want %s", turnUUID, tn.GetID())
		}
		got, err := actioncodec.Unmarshal(rec.UUID, rec.ActorUUID, raw)
		if err != nil {
			t.Fatalf("decode action: %v", err)
		}
		if got.SystemBias != -1 || got.Attack == nil {
			t.Fatalf("action = %+v, want the cancelled attack with its SystemBias -1", got)
		}
	})

	t.Run("a cancelled action that fails to insert rolls the turn back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		good := build(t, fx, tn, fx.victimSheet)
		// An actor that is not a sheet: cancelled_actions.actor_uuid's FK refuses it.
		bad := build(t, fx, tn, uuid.New())

		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
			MatchUUID: fx.matchUUID, CancelledActions: []cancelledaction.Record{good, bad},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a cancelled action the database refuses")
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 0 {
			t.Fatalf("turns rows = %d, want 0 — the turn must not outlive its cancelled actions' failure", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM cancelled_actions WHERE uuid = $1`, good.UUID); n != 0 {
			t.Fatalf("cancelled_actions rows = %d, want 0 — the good one must roll back too", n)
		}
	})
}

// TestPersistTurnCloseWritesTheStatusEffectsWithTheTurn: os efeitos de status que o mestre
// mudou com o turno aberto são gravados na transação do próprio fechamento — se qualquer parte
// falha (aqui, um efeito numa ficha que não existe), nenhum efeito nem o turno ficam.
func TestPersistTurnCloseWritesTheStatusEffectsWithTheTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	countOf := func(t *testing.T, q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	proneOn := func(sheet uuid.UUID) statuseffect.Effect {
		at := time.Now().UTC().Truncate(time.Microsecond)
		return statuseffect.Effect{
			ID: uuid.New(), CharacterID: sheet, Kind: statuseffect.KindProne,
			AppliedAt: at, UpdatedAt: at,
		}
	}

	t.Run("writes status effects in the turn transaction", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		e := proneOn(fx.victimSheet)

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusEffects: []statuseffect.Write{{Effect: e}},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 1 {
			t.Fatalf("turns rows = %d, want 1", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM character_status_effects WHERE uuid = $1`, e.ID); n != 1 {
			t.Fatalf("status rows = %d, want 1", n)
		}
	})

	t.Run("status events ride the turn close", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		e := proneOn(fx.victimSheet)
		turnID, actionID := tn.GetID(), act.GetID()
		ev := &statuseffect.Event{
			ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID,
			SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(), TurnID: &turnID, ActionID: &actionID,
			Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{},
			HappenedAt: e.AppliedAt,
		}
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusEffects: []statuseffect.Write{{Effect: e, Event: ev}},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM status_effect_events WHERE uuid = $1 AND turn_uuid = $2 AND action_uuid = $3`,
			ev.ID, turnID, actionID); n != 1 {
			t.Fatalf("event rows with the turn = %d, want 1", n)
		}
	})

	t.Run("a failing close writes no status event", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		good := proneOn(fx.victimSheet)
		bad := proneOn(fx.victimSheet)
		bad.Kind = statuseffect.Kind(strings.Repeat("x", 40)) // kind > VARCHAR(32): o banco recusa
		turnID := tn.GetID()
		ev := &statuseffect.Event{
			ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID,
			SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(), TurnID: &turnID,
			Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{},
			HappenedAt: good.AppliedAt,
		}
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusEffects: []statuseffect.Write{{Effect: good, Event: ev}, {Effect: bad}},
		}); err == nil {
			t.Fatal("PersistTurnClose succeeded with a status effect the database refuses")
		}
		if n := countOf(t, `SELECT COUNT(*) FROM status_effect_events`); n != 0 {
			t.Fatalf("event rows = %d, want 0", n)
		}
	})

	t.Run("a failing close writes no status effect", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		good := proneOn(fx.victimSheet)
		bad := proneOn(fx.victimSheet)
		bad.Kind = statuseffect.Kind(strings.Repeat("x", 40)) // kind > VARCHAR(32): the database refuses it

		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusEffects: []statuseffect.Write{{Effect: good}, {Effect: bad}},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a status effect the database refuses")
		}
		if !strings.Contains(err.Error(), "PersistTurnClose status effects") {
			t.Fatalf("error = %q, want it wrapped as PersistTurnClose status effects", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 0 {
			t.Fatalf("turns rows = %d, want 0", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM character_status_effects`); n != 0 {
			t.Fatalf("status rows = %d, want 0", n)
		}
	})
}

// TestPersistTurnCloseWritesTheBoardWithTheTurn: the board the close left, and every player's
// fog memory, are written in the turn's own transaction — a failure anywhere in it (here, a
// master action the database refuses) leaves the board row and the memories as they were.
func TestPersistTurnCloseWritesTheBoardWithTheTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	setup := func(t *testing.T) (resolutionFixture, uuid.UUID, *turnentity.Turn, *action.Action) {
		t.Helper()
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		var campaignUUID string
		if err := pool.QueryRow(ctx, `SELECT campaign_uuid FROM matches WHERE uuid = $1`, fx.matchUUID).Scan(&campaignUUID); err != nil {
			t.Fatalf("read campaign: %v", err)
		}
		mapUUID := uuid.MustParse(pgtest.InsertTestMap(t, pool, campaignUUID, "Board map"))
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		return fx, mapUUID, tn, act
	}
	boardOf := func(fx resolutionFixture, mapUUID uuid.UUID, col int) *matchboard.Board {
		return &matchboard.Board{
			MatchUUID: fx.matchUUID, MapUUID: mapUUID,
			Grid: mapentity.GridShape{Kind: mapentity.GridKindSquare, Cols: 10, Rows: 10, CellSize: 64, SkewRatio: 1},
			Pieces: []mapentity.Piece{{
				ID: "p1", CharacterID: fx.attackerSheet.String(), Visible: true,
				Coord: mapentity.PieceCoord{Slot: mapentity.SquareCoord{Kind: "square", Col: col, Row: 1}},
			}},
		}
	}
	memoryOf := func(fx resolutionFixture, mapUUID uuid.UUID) fogentity.PlayerMemory {
		return fogentity.PlayerMemory{
			MatchID: fx.matchUUID, MapID: mapUUID, PlayerID: fx.masterUUID,
			Seen: map[fogentity.FeatureRef]struct{}{{Kind: fogentity.FeatureKind("wall"), ID: "w1"}: {}},
		}
	}
	piecesOf := func(t *testing.T, matchUUID uuid.UUID) string {
		t.Helper()
		var pieces string
		if err := pool.QueryRow(ctx, `SELECT pieces::text FROM match_boards WHERE match_uuid = $1`, matchUUID).Scan(&pieces); err != nil {
			t.Fatalf("read board: %v", err)
		}
		return pieces
	}
	memoriesOf := func(t *testing.T, matchUUID uuid.UUID) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM player_memories WHERE match_id = $1`, matchUUID).Scan(&n); err != nil {
			t.Fatalf("count memories: %v", err)
		}
		return n
	}

	t.Run("writes the board and the memories with the turn", func(t *testing.T) {
		fx, mapUUID, tn, act := setup(t)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			Board: boardOf(fx, mapUUID, 7), Memories: []fogentity.PlayerMemory{memoryOf(fx, mapUUID)},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if p := piecesOf(t, fx.matchUUID); !strings.Contains(p, `"col": 7`) {
			t.Fatalf("board pieces = %s, want the close's piece at col 7", p)
		}
		if n := memoriesOf(t, fx.matchUUID); n != 1 {
			t.Fatalf("player_memories rows = %d, want 1", n)
		}
	})

	t.Run("a failing master action rolls the board back with the turn", func(t *testing.T) {
		fx, mapUUID, tn, act := setup(t)
		// The board as the LAST close left it.
		if err := pgmatchboard.NewRepository(pool).Save(ctx, boardOf(fx, mapUUID, 2)); err != nil {
			t.Fatalf("seed board: %v", err)
		}
		turnID := tn.GetID()
		bad := masteraction.Record{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: fx.scene.GetID(), RoundUUID: fx.round.GetID(),
			TurnUUID: &turnID, MasterUUID: uuid.New(), // not a user: the FK refuses it
			Kind: masteraction.KindMovePiece, Content: []byte(`{}`), HappenedAt: time.Now().UTC(),
		}
		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			MasterActions: []masteraction.Record{bad},
			Board:         boardOf(fx, mapUUID, 7), Memories: []fogentity.PlayerMemory{memoryOf(fx, mapUUID)},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a master action the database refuses")
		}
		if p := piecesOf(t, fx.matchUUID); !strings.Contains(p, `"col": 2`) {
			t.Fatalf("board pieces = %s, want the last close's col 2 — the board must roll back with the turn", p)
		}
		if n := memoriesOf(t, fx.matchUUID); n != 0 {
			t.Fatalf("player_memories rows = %d, want 0 — the memories roll back too", n)
		}
	})
}

// TestPersistTurnCloseWritesTheStatusBarsWithTheTurn: the HP a close applied is written in the
// turn's own transaction (owner decision, 2026-10-02) — one master command, one transaction. A
// failure anywhere in it (here, a master action the database refuses, written after the bars)
// leaves the sheet as the last close did.
func TestPersistTurnCloseWritesTheStatusBarsWithTheTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	barsOf := func(id uuid.UUID, hp int) appmatch.SheetStatusBars {
		return appmatch.SheetStatusBars{
			CharacterID: id,
			Health:      status.ReconstructBar(0, hp, 20),
			Stamina:     status.ReconstructBar(0, 9, 10),
			Aura:        status.ReconstructBar(0, 4, 5),
		}
	}
	healthOf := func(t *testing.T, id uuid.UUID) (curr, max, stamina, aura int) {
		t.Helper()
		if err := pool.QueryRow(ctx,
			// A seeded sheet has no bars yet (NULL): -1 stands for "never written".
			`SELECT COALESCE(health_curr_pts, -1), COALESCE(health_max_pts, -1),
			        COALESCE(stamina_curr_pts, -1), COALESCE(aura_curr_pts, -1)
			 FROM character_sheets WHERE uuid = $1`, id,
		).Scan(&curr, &max, &stamina, &aura); err != nil {
			t.Fatalf("read sheet: %v", err)
		}
		return curr, max, stamina, aura
	}

	t.Run("writes the damaged sheet's bars with the turn", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusBars: []appmatch.SheetStatusBars{barsOf(fx.victimSheet, 13)},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		curr, max, stamina, aura := healthOf(t, fx.victimSheet)
		if curr != 13 || max != 20 || stamina != 9 || aura != 4 {
			t.Fatalf("victim bars = hp %d/%d, stamina %d, aura %d — want 13/20, 9, 4", curr, max, stamina, aura)
		}
	})

	t.Run("a failing master action rolls the sheet back with the turn", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		before, beforeMax, _, _ := healthOf(t, fx.victimSheet)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		turnID := tn.GetID()
		bad := masteraction.Record{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: fx.scene.GetID(), RoundUUID: fx.round.GetID(),
			TurnUUID: &turnID, MasterUUID: uuid.New(), // not a user: the FK refuses it
			Kind: masteraction.KindMovePiece, Content: []byte(`{}`), HappenedAt: time.Now().UTC(),
		}
		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			StatusBars:    []appmatch.SheetStatusBars{barsOf(fx.victimSheet, 13)},
			MasterActions: []masteraction.Record{bad},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a master action the database refuses")
		}
		if curr, max, _, _ := healthOf(t, fx.victimSheet); curr != before || max != beforeMax {
			t.Fatalf("victim hp = %d/%d, want it untouched at %d/%d — the bars must roll back with the turn", curr, max, before, beforeMax)
		}
	})
}

// TestPersistTurnCloseWritesFinishedAtAsCreatedAt guards AGENTS.md's own known-issues entry:
// Turn has no createdAt field of its own, so persistence is documented as using finishedAt as
// the approximation. Persistence always happens strictly AFTER the turn resolves — a
// time.Now() taken here instead would put every turn's created_at strictly AFTER its
// finished_at, which is invisible until something sorts by created_at (Task 12's
// HistoryTurnResponse.CreatedAt) and then reads as nonsense.
func TestPersistTurnCloseWritesFinishedAtAsCreatedAt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	finishedAt := time.Now().Truncate(time.Microsecond)
	tn.Close(finishedAt)

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	// Both columns are read back from the DB and compared to EACH OTHER, not against the
	// in-memory finishedAt: turns.created_at/finished_at is a bare TIMESTAMP (no time zone),
	// so a value round-tripped through the driver and one that never left the process compare
	// unequal on offset alone even when they name the same wall-clock instant. Reading both
	// back cancels that out and asks the only question this test actually cares about: does
	// the row's created_at equal its own finished_at.
	var createdAt, dbFinishedAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT created_at, finished_at FROM turns WHERE uuid = $1`, tn.GetID(),
	).Scan(&createdAt, &dbFinishedAt); err != nil {
		t.Fatalf("select created_at, finished_at: %v", err)
	}
	if !createdAt.Equal(dbFinishedAt) {
		t.Fatalf("turns.created_at = %v, want it to equal turns.finished_at %v — "+
			"a time.Now() taken at persist time is always strictly after the real close",
			createdAt, dbFinishedAt)
	}
}

func TestPersistTurnCloseWritesANullOriginalAsSQLNull(t *testing.T) {
	// The commonest capture: a RollCondition the player never sent. Original is a bare nil
	// (no type at all), and the honest row says NULL, not the JSON string 'null'.
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Overrides: []match.OverriddenValue{{
			ActionID: act.GetID(), Field: "rollCondition", Origin: match.OriginSystem,
			MasterUUID: fx.masterUUID, At: time.Now(), Original: nil,
		}},
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var isNull bool
	if err := pool.QueryRow(ctx,
		`SELECT original_value IS NULL FROM overridden_action_values
		 WHERE action_uuid = $1 AND field = 'rollCondition'`,
		act.GetID()).Scan(&isNull); err != nil {
		t.Fatalf("read original_value: %v", err)
	}
	if !isNull {
		t.Fatal("original_value is not SQL NULL for a nil Original")
	}
}

// TestFindMatchHistoryIsNested proves the read side of Task 11: a match's closed turns come
// back as Scene -> Round -> Turn -> Action, not a flat list, with reactions attached to the
// right turn and the settled resolution round-tripped alongside it.
func TestFindMatchHistoryIsNested(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	// Turn 1: a plain action, no reaction, no resolution — closes first.
	act1 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn1 := turnentity.NewTurn(*act1)
	tn1.Close(time.Now())
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn1, Action: act1, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 1: %v", err)
	}

	// Turn 2: same scene, same round — a reaction and a settled resolution, closes after.
	act2 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	reaction := action.NewAction(
		fx.victimSheet, nil, act2.GetID(), nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil,
	)
	reaction.ReactionKind = action.ReactRepel
	reaction.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: "Sword", Result: 17}}

	tn2 := turnentity.NewTurn(*act2)
	tn2.AddReaction(reaction)
	tn2.Close(time.Now().Add(time.Second)) // strictly after tn1, so ordering is provable

	res := &service.TurnResolution{
		IsSettled:    true,
		ActionResult: service.RollResult{SkillName: "Legerity", Total: 19, DiceRolled: []int{10, 9}},
		CharacterResults: []service.CharacterResult{{
			TargetID: fx.victimSheet, RawDamage: 11, DefenseApplied: 3, EffectiveDamage: 8,
		}},
	}
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn2, Action: act2,
		MatchUUID: fx.matchUUID, Resolution: res,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 2: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 2 {
		t.Fatalf("the tree is wrong: %d scenes", len(scenes))
	}
	turns := scenes[0].Rounds[0].Turns
	if turns[0].FinishedAt.After(turns[1].FinishedAt) {
		t.Fatal("turns came back out of order")
	}
	// The two-sided claim: turn 1 got no reaction attached, and must come back with none —
	// not just "turn 2 has one", which alone would also pass if the two turns' rows had
	// interleaved and both ended up pointing at the same reaction.
	if len(turns[0].Reactions) != 0 {
		t.Fatalf("turn 1 has no reaction, want 0 Reactions, got %d", len(turns[0].Reactions))
	}
	withReaction := turns[1]
	if len(withReaction.Reactions) != 1 {
		t.Fatalf("reactions = %d, want 1 — they are persisted since PR #69",
			len(withReaction.Reactions))
	}
	if withReaction.Reactions[0].ReactionKind == "" {
		t.Fatal("reaction_kind did not come back")
	}
	// Internal consistency, not just a match against the fixture: the reaction's ReactToID is
	// read straight off the DB row, so if the action's own id is fabricated (a fresh
	// uuid.New() instead of the persisted actions.uuid) these two would silently disagree —
	// a tree that lies about its own shape, still passing a check that only looked at the
	// fixture in isolation.
	if withReaction.Action.GetID() != act2.GetID() {
		t.Fatalf("action id did not round-trip: got %s, want %s (the persisted uuid)",
			withReaction.Action.GetID(), act2.GetID())
	}
	if withReaction.Reactions[0].GetID() != reaction.GetID() {
		t.Fatalf("reaction id did not round-trip: got %s, want %s (the persisted uuid)",
			withReaction.Reactions[0].GetID(), reaction.GetID())
	}
	if withReaction.Reactions[0].ReactToID != withReaction.Action.GetID() {
		t.Fatalf("reaction's ReactToID (%s) does not match its own turn's action id (%s) — "+
			"the reaction answers an action that, by id, is not in the tree",
			withReaction.Reactions[0].ReactToID, withReaction.Action.GetID())
	}
	if withReaction.Resolution == nil || len(withReaction.Resolution.CharacterResults) == 0 {
		t.Fatal("the settled resolution did not come back")
	}
	if withReaction.Resolution.AttackerID != fx.attackerSheet {
		t.Fatalf("resolution attacker = %s, want %s from the action row", withReaction.Resolution.AttackerID, fx.attackerSheet)
	}
	// Not just "non-nil" — a real value inside it, proving the round trip, not just presence.
	if withReaction.Resolution.CharacterResults[0].EffectiveDamage != 8 {
		t.Fatalf("resolution's character result did not survive: %+v",
			withReaction.Resolution.CharacterResults[0])
	}
	// Turn 1 resolved nothing — must come back nil, not a zero-value record.
	if turns[0].Resolution != nil {
		t.Fatalf("turn 1 should have no resolution, got %+v", turns[0].Resolution)
	}
}

// TestFindMatchHistoryDoesNotInterleaveTurnsThatTieOnFinishedAt proves the ORDER BY's t.uuid
// tiebreaker earns its place. insertAction writes the SAME timestamp as both created_at and
// finished_at for a turn's action AND every one of its reactions, so two turns closed in the
// same instant tying on t.finished_at is the norm, not a corner case an unlucky clock might
// hit. Without t.uuid keeping each turn's rows contiguous, the assembly loop — which decides
// "this row starts a new turn" purely from "does turnUUID match the turn I'm building" — could
// see turn B's action land between turn A's action and turn A's reaction, and misclassify
// that reaction as turn B's own action.
func TestFindMatchHistoryDoesNotInterleaveTurnsThatTieOnFinishedAt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	sharedFinish := time.Now() // deliberately identical for both turns — forces the tie

	act1 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn1 := turnentity.NewTurn(*act1)
	tn1.Close(sharedFinish)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn1, Action: act1, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 1: %v", err)
	}

	act2 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	reaction := action.NewAction(
		fx.victimSheet, nil, act2.GetID(), nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil,
	)
	reaction.ReactionKind = action.ReactRepel
	tn2 := turnentity.NewTurn(*act2)
	tn2.AddReaction(reaction)
	tn2.Close(sharedFinish) // ties tn1's finished_at exactly
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn2, Action: act2, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 2: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 2 {
		t.Fatalf("the tree is wrong under a finished_at tie: %d scenes", len(scenes))
	}
	turns := scenes[0].Rounds[0].Turns
	for _, tn := range turns {
		// A misclassified reaction masquerading as a turn's own action would carry a non-nil
		// ReactToID — react_to_uuid IS NULL is exactly what discriminates "this is the turn's
		// own action" in the first place.
		if tn.Action.ReactToID != uuid.Nil {
			t.Fatalf("turn %s's Action is actually a reaction (ReactToID=%s) — "+
				"turns interleaved on the finished_at tie", tn.UUID, tn.Action.ReactToID)
		}
	}
	// A tie means arrival order between the two turns is not guaranteed (t.uuid is a random
	// value, not a clock), so find the reaction by summing across both rather than assuming
	// which index it landed on.
	var reactionsSeen int
	for _, tn := range turns {
		reactionsSeen += len(tn.Reactions)
	}
	if reactionsSeen != 1 {
		t.Fatalf("expected exactly 1 reaction across both tied turns, got %d", reactionsSeen)
	}
}

// TestFindMatchHistoryDoesNotInterleaveScenesOrRoundsThatTieOnCreatedAt is
// TestFindMatchHistoryDoesNotInterleaveTurnsThatTieOnFinishedAt's exact same defect one level
// up: the assembly groups a scene by "does the UUID still match the one being built"
// (curScene.UUID != sceneUUID) and a round the same way (curRound.UUID != roundUUID). Two
// scenes tied on created_at could interleave without s.uuid tiebreaking the ORDER BY — and
// scene A carries TWO turns here specifically so an interleave has something to split: if
// scene B's row lands between scene A's two turn-rows, scene A stops being contiguous and the
// assembly appends a THIRD HistoryScene entry (A, B, A again) instead of two.
// ReconstructScene/ReconstructRound let the fixture force the tie explicitly, unlike the
// turn-level test's naturally-tying insertAction timestamps.
func TestFindMatchHistoryDoesNotInterleaveScenesOrRoundsThatTieOnCreatedAt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	sharedCreated := time.Now() // deliberately identical across both scenes AND both rounds

	sceneA := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Scene A", sharedCreated)
	sceneB := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Scene B", sharedCreated)
	roundA := roundentity.ReconstructRound(uuid.New(), enum.Free, sharedCreated, false, false)
	roundB := roundentity.ReconstructRound(uuid.New(), enum.Free, sharedCreated, false, false)

	// Scene A's first turn.
	actA1 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	turnA1 := turnentity.NewTurn(*actA1)
	turnA1.Close(sharedCreated)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sceneA, Round: roundA, Turn: turnA1, Action: actA1, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose scene A turn 1: %v", err)
	}

	// Scene B's only turn, sandwiched between scene A's two — a naive scan order would put
	// this row physically between turnA1's and turnA2's.
	actB := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	turnB := turnentity.NewTurn(*actB)
	turnB.Close(sharedCreated)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sceneB, Round: roundB, Turn: turnB, Action: actB, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose scene B: %v", err)
	}

	// Scene A's second turn, same scene and round as the first.
	actA2 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	turnA2 := turnentity.NewTurn(*actA2)
	turnA2.Close(sharedCreated)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sceneA, Round: roundA, Turn: turnA2, Action: actA2, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose scene A turn 2: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 2 {
		t.Fatalf("expected 2 scenes under a created_at tie, got %d — scene A's rows split "+
			"across two entries instead of staying contiguous", len(scenes))
	}
	for _, sc := range scenes {
		if len(sc.Rounds) != 1 {
			t.Fatalf("scene %s has %d rounds, want exactly 1 — rounds interleaved on the tie",
				sc.UUID, len(sc.Rounds))
		}
	}
	var sceneAResult, sceneBResult *appmatch.HistoryScene
	for i := range scenes {
		switch scenes[i].UUID {
		case sceneA.GetID():
			sceneAResult = &scenes[i]
		case sceneB.GetID():
			sceneBResult = &scenes[i]
		}
	}
	if sceneAResult == nil || sceneBResult == nil {
		t.Fatalf("expected both scene A (%s) and scene B (%s) in the result, got %+v",
			sceneA.GetID(), sceneB.GetID(), scenes)
	}
	if len(sceneAResult.Rounds[0].Turns) != 2 {
		t.Fatalf("scene A's round has %d turns, want 2 — its rows split across two scene "+
			"entries", len(sceneAResult.Rounds[0].Turns))
	}
	if len(sceneBResult.Rounds[0].Turns) != 1 {
		t.Fatalf("scene B's round has %d turns, want 1", len(sceneBResult.Rounds[0].Turns))
	}
}

// TestFindMatchHistoryDropsATurnWhoseActionFailsToDecode proves the containment
// DecodeResolution already established for a bad stored resolution, now for a bad stored
// action: one unreadable JSONB blob must not take the whole match's history offline. The
// corruption here is on the turn's OWN action, so that turn can never even start being
// assembled — it must be entirely absent from the result, while every OTHER turn in the same
// match comes back untouched.
func TestFindMatchHistoryDropsATurnWhoseActionFailsToDecode(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	// Turn 1: healthy, closes first.
	act1 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn1 := turnentity.NewTurn(*act1)
	tn1.Close(time.Now())
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn1, Action: act1, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 1: %v", err)
	}

	// Turn 2: needs a non-nil Move so the column exists to corrupt afterwards — the zero-value
	// Move is enough, its content doesn't matter, only that the column is non-NULL going in.
	act2 := action.NewAction(
		fx.attackerSheet, []uuid.UUID{fx.victimSheet}, uuid.Nil, nil, action.ActionSpeed{},
		nil, &action.Move{}, nil, nil, nil, nil, nil,
	)
	tn2 := turnentity.NewTurn(*act2)
	tn2.Close(time.Now().Add(time.Second))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn2, Action: act2, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 2: %v", err)
	}

	// Corrupt turn 2's action: valid JSON — jsonb itself would reject a syntax error outright
	// — but the wrong SHAPE for action.Move (a bare string, not an object). This is what
	// schema drift or a future migration bug actually produces, not a syntax error.
	if _, err := pool.Exec(ctx,
		`UPDATE actions SET move = '"not-a-move-object"'::jsonb WHERE uuid = $1`, act2.GetID(),
	); err != nil {
		t.Fatalf("corrupting turn 2's action: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory must contain the bad row, not fail outright: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 {
		t.Fatalf("the healthy scene/round should still come back: %d scenes", len(scenes))
	}
	turns := scenes[0].Rounds[0].Turns
	if len(turns) != 1 {
		t.Fatalf("expected only the healthy turn 1 to survive, got %d turns", len(turns))
	}
	if turns[0].UUID != tn1.GetID() {
		t.Fatalf("the surviving turn is not turn 1: got %s, want %s", turns[0].UUID, tn1.GetID())
	}
}

// TestFindMatchHistoryDropsATurnWhoseReactionFailsToDecode proves the same containment when
// the corruption is on a REACTION instead of the turn's own action: the action row decodes
// fine and is provisionally appended, but the whole turn — not just the bad reaction — must
// come back out, or the history would silently under-report a reaction that really happened.
func TestFindMatchHistoryDropsATurnWhoseReactionFailsToDecode(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	// Turn 1: healthy, closes first.
	act1 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn1 := turnentity.NewTurn(*act1)
	tn1.Close(time.Now())
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn1, Action: act1, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 1: %v", err)
	}

	// Turn 2: a healthy action, a reaction whose Move column will be corrupted after
	// persisting.
	act2 := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	reaction := action.NewAction(
		fx.victimSheet, nil, act2.GetID(), nil, action.ActionSpeed{},
		nil, &action.Move{}, nil, nil, nil, nil, nil,
	)
	reaction.ReactionKind = action.ReactEscape
	tn2 := turnentity.NewTurn(*act2)
	tn2.AddReaction(reaction)
	tn2.Close(time.Now().Add(time.Second))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn2, Action: act2, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 2: %v", err)
	}

	if _, err := pool.Exec(ctx,
		`UPDATE actions SET move = '"not-a-move-object"'::jsonb WHERE uuid = $1`, reaction.GetID(),
	); err != nil {
		t.Fatalf("corrupting turn 2's reaction: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory must contain the bad row, not fail outright: %v", err)
	}
	turns := scenes[0].Rounds[0].Turns
	if len(turns) != 1 {
		t.Fatalf("expected only the healthy turn 1 to survive, got %d turns", len(turns))
	}
	if turns[0].UUID != tn1.GetID() {
		t.Fatalf("the surviving turn is not turn 1: got %s, want %s", turns[0].UUID, tn1.GetID())
	}
}

// TestFindMatchHistoryOfAMatchWithNoTurns proves the empty case: an empty slice, not an error
// and not nil-that-marshals-to-null — Task 12 will put this straight on the wire.
func TestFindMatchHistoryOfAMatchWithNoTurns(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)

	masterUUID := pgtest.InsertTestUser(t, pool, "gm-empty", "gm-empty@test.com", "pass")
	campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "CampEmpty")
	matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "MatchEmpty")
	matchUUIDParsed, err := uuid.Parse(matchUUID)
	if err != nil {
		t.Fatalf("parse match uuid: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, matchUUIDParsed)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if scenes == nil {
		t.Fatal("expected a non-nil empty slice, got nil")
	}
	if len(scenes) != 0 {
		t.Fatalf("expected 0 scenes for a match with no closed turns, got %d", len(scenes))
	}
}

func TestPersistTurnCloseOverridesUniqueConstraintKeepsOneRowPerField(t *testing.T) {
	// Two captures naming the same (action_uuid, field) — the unique constraint plus ON
	// CONFLICT DO NOTHING must keep exactly one row, not error and not duplicate.
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Overrides: []match.OverriddenValue{
			{
				ActionID: act.GetID(), Field: "skills", Origin: match.OriginPlayer,
				MasterUUID: fx.masterUUID, At: time.Now(),
				Original: []action.Skill{{SkillName: "Acrobatics"}},
			},
			{
				ActionID: act.GetID(), Field: "skills", Origin: match.OriginPlayer,
				MasterUUID: fx.masterUUID, At: time.Now(),
				Original: []action.Skill{{SkillName: "Persuasion"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM overridden_action_values WHERE action_uuid = $1 AND field = 'skills'`,
		act.GetID()).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 1 {
		t.Fatalf("wrote %d rows for the same (action_uuid, field), want 1", n)
	}
}

// TestPersistTurnCloseWritesTheResolutionsEngineFaults keeps the settled record honest about
// what it could NOT compute.
//
// A missing-sheet fault means a target the action aimed at produced no CharacterResult at
// all. Dropping the fault on the way to storage would make that turn read back, years later,
// as a turn that simply never targeted them — which is precisely the silence the fault was
// introduced to break. The record's own doc requires every omission from
// service.TurnResolution to be justified; this field is not omitted.
func TestPersistTurnCloseWritesTheResolutionsEngineFaults(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())

	ghost := uuid.New()
	res := &service.TurnResolution{
		IsSettled: true,
		Errors: []service.ResolutionError{
			{
				Subject: ghost,
				Kind:    service.ResolutionErrUnknownTarget,
				Detail:  "action target is neither a character nor a wall segment",
			},
			{
				Subject: fx.victimSheet,
				Kind:    service.ResolutionErrMissingSheet,
				Detail:  "the target character's sheet was not handed to the resolver",
			},
		},
	}

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act,
		MatchUUID: fx.matchUUID, Resolution: res,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var raw []byte
	if err := pool.QueryRow(ctx,
		`SELECT resolution FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&raw); err != nil {
		t.Fatalf("read back: %v", err)
	}
	got := roundrepo.DecodeResolution(raw)
	if got == nil {
		t.Fatal("the stored resolution did not decode")
	}
	if len(got.Errors) != 2 {
		t.Fatalf("Errors = %+v, want both faults", got.Errors)
	}
	if !reflect.DeepEqual(got.Errors, res.Errors) {
		t.Fatalf("the faults did not survive the round trip: got %+v, want %+v",
			got.Errors, res.Errors)
	}
}

// TestPersistTurnCloseRoundTripsInteractAndSystemBias covers the two pieces of an Action the
// actions table had no column for.
//
// Interact is the worse of the two: opening a door carries NO other payload, so a turn whose
// whole content was an interaction persisted as type "unspecified" with every JSONB column
// NULL — a row that says an action happened and refuses to say which.
//
// SystemBias is the engine-imposed advantage/disadvantage the action was charged under (see
// its doc on action.Action). Losing it costs the history the reason a number was that number,
// on a surface whose entire purpose is to let the table reconstruct the reasoning.
func TestPersistTurnCloseRoundTripsInteractAndSystemBias(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	doorID := uuid.New()
	act := action.NewAction(
		fx.attackerSheet, []uuid.UUID{doorID}, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil,
		&action.Interact{Kind: action.InteractOpen},
	)
	tn := turnentity.NewTurn(*act)

	// A reaction that displaced a queued action: the one thing that sets a non-zero
	// SystemBias today (MatchSession.AttachReaction's "swapping what you were going to do
	// costs Disadvantage").
	reaction := action.NewAction(
		fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil,
	)
	reaction.ReactionKind = action.ReactRepel
	reaction.SystemBias = -1
	tn.AddReaction(reaction)
	tn.Close(time.Now())

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var storedType string
	if err := pool.QueryRow(ctx,
		`SELECT type FROM actions WHERE uuid = $1`, act.GetID()).Scan(&storedType); err != nil {
		t.Fatalf("read back type: %v", err)
	}
	if storedType != "interact" {
		t.Errorf("actions.type = %q, want \"interact\" — an opened door is not unspecified",
			storedType)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 1 {
		t.Fatalf("the tree is wrong: %+v", scenes)
	}
	got := scenes[0].Rounds[0].Turns[0]

	if got.Action.Interact == nil {
		t.Fatal("the interaction did not come back — the history cannot say what was done")
	}
	if got.Action.Interact.Kind != action.InteractOpen {
		t.Errorf("Interact.Kind = %q, want %q", got.Action.Interact.Kind, action.InteractOpen)
	}
	if len(got.Reactions) != 1 {
		t.Fatalf("reactions = %d, want 1", len(got.Reactions))
	}
	if got.Reactions[0].SystemBias != -1 {
		t.Errorf("SystemBias = %d, want -1 — the Disadvantage the reaction was charged under",
			got.Reactions[0].SystemBias)
	}
	// The action itself was charged nothing, and must read back as nothing rather than
	// inheriting its reaction's bias.
	if got.Action.SystemBias != 0 {
		t.Errorf("the action's SystemBias = %d, want 0", got.Action.SystemBias)
	}
}

// TestFindMatchHistoryKeepsEachTiedTurnsReactionWithItsOwnTurn is the test PR #71 owed.
//
// The t.uuid tiebreaker was landed as "correct by the semantics of the SQL, not verified by a
// test": the existing tie test could not reproduce the defect, because only ONE of its two
// tied turns carried a reaction. With one reaction, dropping t.uuid still produces a workable
// order — action(t1), action(t2), reaction(t2) — and the assembly copes.
//
// Both turns carry one here, and that is the whole point. insertAction writes the SAME
// timestamp as created_at for a turn's action AND its reactions, and both turns close on the
// same finished_at, so once t.uuid is gone the only live sort key left is the
// `(a.react_to_uuid IS NOT NULL)` boolean — which groups every ACTION before every REACTION,
// across both turns:
//
//	action(t1), action(t2), reaction(t1), reaction(t2)
//
// reaction(t1) then arrives while curTurn is t2. The UUID does not match, so the assembly
// falls into the branch that opens a NEW turn and reads that row as the turn's own action —
// producing three turns, one of them a reaction wearing an action's clothes. That is exactly
// the discriminator bug the tiebreaker exists to prevent, and this test fails without it.
func TestFindMatchHistoryKeepsEachTiedTurnsReactionWithItsOwnTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	sharedFinish := time.Now() // deliberately identical for both turns — forces the tie

	closeWithReaction := func(label string) (turnID, reactionID uuid.UUID) {
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		reaction := action.NewAction(
			fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil,
		)
		reaction.ReactionKind = action.ReactRepel
		tn := turnentity.NewTurn(*act)
		tn.AddReaction(reaction)
		tn.Close(sharedFinish)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose %s: %v", label, err)
		}
		return tn.GetID(), reaction.GetID()
	}

	turn1, reaction1 := closeWithReaction("turn 1")
	turn2, reaction2 := closeWithReaction("turn 2")

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 {
		t.Fatalf("the tree is wrong under a finished_at tie: %+v", scenes)
	}
	turns := scenes[0].Rounds[0].Turns
	if len(turns) != 2 {
		t.Fatalf("turns = %d, want 2 — a reaction row was read as a turn's own action, "+
			"which is what happens when two turns tied on finished_at interleave", len(turns))
	}

	// Each turn must carry ITS OWN reaction, not the other's and not none. Counting across
	// both would pass even on a swap; naming them is what makes the claim two-sided.
	wantReactionOf := map[uuid.UUID]uuid.UUID{turn1: reaction1, turn2: reaction2}
	for _, tn := range turns {
		if tn.Action.ReactToID != uuid.Nil {
			t.Fatalf("turn %s's Action is actually a reaction (ReactToID=%s) — "+
				"turns interleaved on the finished_at tie", tn.UUID, tn.Action.ReactToID)
		}
		want, known := wantReactionOf[tn.UUID]
		if !known {
			t.Fatalf("unexpected turn %s in the result", tn.UUID)
		}
		if len(tn.Reactions) != 1 {
			t.Fatalf("turn %s has %d reactions, want exactly its own", tn.UUID, len(tn.Reactions))
		}
		if got := tn.Reactions[0].GetID(); got != want {
			t.Fatalf("turn %s came back carrying reaction %s, want its own %s — the "+
				"reactions swapped turns across the tie", tn.UUID, got, want)
		}
		delete(wantReactionOf, tn.UUID)
	}
	if len(wantReactionOf) != 0 {
		t.Fatalf("turns missing from the result: %+v", wantReactionOf)
	}
}

// EnsureSceneAndRound is the idempotent half PersistTurnClose used to keep to itself (spec
// §4.5, §4.8): a master action is recorded the instant it happens, and master_actions has an
// FK to the ACTIVE scene and round — which, before the first closed turn, exist only in memory.
// Calling it any number of times writes each row once, and the turn that closes later in that
// same round still goes through.
func TestEnsureSceneAndRound(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()

	t.Run("twice is once, and the round's turn still closes afterwards", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterUUID := pgtest.InsertTestUser(t, pool, "gm1", "gm1@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterUUID, "Camp1")
		matchUUID := pgtest.InsertTestMatch(t, pool, masterUUID, campaignUUID, "Match1")
		matchUUIDParsed, _ := uuid.Parse(matchUUID)
		sheetUUID := pgtest.InsertTestCharacterSheet(t, pool, &masterUUID, nil, &campaignUUID, "hero1")
		actorUUIDParsed, _ := uuid.Parse(sheetUUID)

		sc := sceneentity.NewScene(enum.Battle, "Arena")
		r := roundentity.NewRound(enum.Free)

		for i := 0; i < 2; i++ {
			if err := repo.EnsureSceneAndRound(ctx, matchUUIDParsed, sc, r); err != nil {
				t.Fatalf("EnsureSceneAndRound call %d: %v", i+1, err)
			}
		}

		var sceneCount, roundCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM scenes WHERE uuid = $1 AND match_uuid = $2`, sc.GetID(), matchUUIDParsed).Scan(&sceneCount) //nolint:errcheck
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM rounds WHERE uuid = $1 AND scene_uuid = $2`, r.GetID(), sc.GetID()).Scan(&roundCount)       //nolint:errcheck
		if sceneCount != 1 || roundCount != 1 {
			t.Fatalf("scene rows = %d, round rows = %d, want exactly 1 of each", sceneCount, roundCount)
		}

		// The active scene/round are now open rows: a restart rehydrates onto them.
		data, err := repo.FindActiveSession(ctx, matchUUIDParsed)
		if err != nil {
			t.Fatalf("FindActiveSession: %v", err)
		}
		if data == nil || data.SceneID != sc.GetID() || data.RoundID != r.GetID() {
			t.Fatalf("FindActiveSession = %+v, want the ensured scene %s / round %s", data, sc.GetID(), r.GetID())
		}

		act := action.NewAction(actorUUIDParsed, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		tRn := turnentity.NewTurn(*act)
		tRn.Close(time.Now())
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r, Turn: tRn, Action: act, MatchUUID: matchUUIDParsed,
		}); err != nil {
			t.Fatalf("PersistTurnClose after EnsureSceneAndRound: %v", err)
		}
		var turnCount int
		pool.QueryRow(ctx, `SELECT COUNT(*) FROM turns WHERE round_uuid = $1`, r.GetID()).Scan(&turnCount) //nolint:errcheck
		if turnCount != 1 {
			t.Fatalf("turn rows = %d, want 1", turnCount)
		}
	})
}

// TestFindMatchHistoryKeepsWhatIsNotATurn is B15 (spec §4.5): a scene and a round are rows the
// moment they are born, so the history has to show them even when no turn ever closed inside
// them — the inner JOIN it used to run dropped both. A turn row with no action row (which
// PersistTurnClose's own transaction never writes, so only drift produces one) must not break
// the assembly either: the turn cannot be shown, but its round still is.
func TestFindMatchHistoryKeepsWhatIsNotATurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	// Fixed, increasing timestamps: the tree's order is (created_at, uuid), and uuid is random.
	base := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }

	// Scene A — born, and ended, with no turn: one round, no turn.
	sceneA := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "Taverna", at(0))
	roundA := roundentity.ReconstructRound(uuid.New(), enum.Free, at(0), false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sceneA, roundA); err != nil {
		t.Fatalf("EnsureSceneAndRound A: %v", err)
	}
	sceneA.Close(at(5))
	roundA.Close(at(5))
	if err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sceneA, Round: roundA}, nil, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("CloseSceneAndRound A: %v", err)
	}

	// Scene B — a round closed with no turn, a round with a turn, and a round whose only turn
	// lost its action row.
	sceneB := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(10))
	roundB1 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(10), false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sceneB, roundB1); err != nil {
		t.Fatalf("EnsureSceneAndRound B1: %v", err)
	}
	// B1 ends with no turn: its end and B2's birth go together.
	roundB1.Close(at(11))
	roundB2 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(12), false, false)
	if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sceneB, Round: roundB1}}, sceneB, roundB2, nil, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("PersistRoundClose B1 -> B2: %v", err)
	}
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(at(13))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sceneB, Round: roundB2, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose B2: %v", err)
	}

	roundB3 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(14), false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sceneB, roundB3); err != nil {
		t.Fatalf("EnsureSceneAndRound B3: %v", err)
	}
	orphanTurn := uuid.New()
	if _, err := pool.Exec(ctx,
		`INSERT INTO turns (uuid, round_uuid, created_at, finished_at) VALUES ($1, $2, $3, $3)`,
		orphanTurn, roundB3.GetID(), at(15),
	); err != nil {
		t.Fatalf("insert turn with no action: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 2 {
		t.Fatalf("scenes = %d, want 2 — a scene with no turn is still a scene", len(scenes))
	}

	a := scenes[0]
	if a.UUID != sceneA.GetID() || a.Category != string(enum.Roleplay) || a.FinishedAt == nil {
		t.Fatalf("scene A = %+v, want the turnless, finished roleplay scene", a)
	}
	if len(a.Rounds) != 1 || a.Rounds[0].UUID != roundA.GetID() {
		t.Fatalf("scene A rounds = %+v, want only round A", a.Rounds)
	}
	if a.Rounds[0].Turns == nil || len(a.Rounds[0].Turns) != 0 {
		t.Fatalf("round A turns = %#v, want a non-nil empty slice", a.Rounds[0].Turns)
	}

	b := scenes[1]
	if b.UUID != sceneB.GetID() || len(b.Rounds) != 3 {
		t.Fatalf("scene B = %s with %d rounds, want %s with 3", b.UUID, len(b.Rounds), sceneB.GetID())
	}
	wantRounds := []uuid.UUID{roundB1.GetID(), roundB2.GetID(), roundB3.GetID()}
	for i, want := range wantRounds {
		if b.Rounds[i].UUID != want {
			t.Fatalf("scene B round %d = %s, want %s", i, b.Rounds[i].UUID, want)
		}
	}
	if b.Rounds[0].FinishedAt == nil || len(b.Rounds[0].Turns) != 0 || b.Rounds[0].Mode != string(enum.Race) {
		t.Fatalf("round B1 = %+v, want the closed Race round with no turn", b.Rounds[0])
	}
	if len(b.Rounds[1].Turns) != 1 || b.Rounds[1].Turns[0].UUID != tn.GetID() ||
		b.Rounds[1].Turns[0].Action.GetID() != act.GetID() {
		t.Fatalf("round B2 turns = %+v, want exactly the persisted turn", b.Rounds[1].Turns)
	}
	if b.Rounds[2].Turns == nil || len(b.Rounds[2].Turns) != 0 {
		t.Fatalf("round B3 turns = %#v, want a non-nil empty slice — a turn with no action cannot be shown", b.Rounds[2].Turns)
	}
}

// TestEnsureSceneAndRoundRefreshesTheRoundsMode: a round is a row from birth now, so a regime
// change after that has to reach the row, or the history would read every round as the regime
// it was born in. EnsureSceneAndRound is what the change_round_mode arm calls.
func TestEnsureSceneAndRoundRefreshesTheRoundsMode(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, fx.scene, fx.round); err != nil {
		t.Fatalf("EnsureSceneAndRound (born Free): %v", err)
	}
	fx.round.SetMode(enum.Race)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, fx.scene, fx.round); err != nil {
		t.Fatalf("EnsureSceneAndRound (now Race): %v", err)
	}

	var mode string
	var n int
	if err := pool.QueryRow(ctx, `SELECT mode, (SELECT COUNT(*) FROM rounds WHERE uuid = $1) FROM rounds WHERE uuid = $1`,
		fx.round.GetID()).Scan(&mode, &n); err != nil {
		t.Fatalf("read round: %v", err)
	}
	if n != 1 || mode != string(enum.Race) {
		t.Fatalf("rounds row = %d with mode %q, want exactly 1 with %q", n, mode, enum.Race)
	}
}

// TestEnsureSceneAndRoundCarriesFinishedAt (F3): a round whose birth write failed, and that
// nothing else marked as a row, is closed in memory when no action can still pay its price. Its
// last turn's PersistTurnClose then writes it for the first time — and must write it CLOSED, or the scene ends up with two open rounds (the
// stray one and the next one, born right after). A finish already on the row is never moved.
func TestEnsureSceneAndRoundCarriesFinishedAt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	base := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	finishedAt := func(t *testing.T, table string, id uuid.UUID) *time.Time {
		t.Helper()
		var f *time.Time
		if err := pool.QueryRow(ctx, `SELECT finished_at FROM `+table+` WHERE uuid = $1`, id).Scan(&f); err != nil {
			t.Fatalf("read %s.finished_at: %v", table, err)
		}
		return f
	}

	t.Run("a turn closing on a round closed in memory writes it closed, and only the next round is open", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		stray := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		// The birth write of `stray` failed: no row. No action could still pay: it closes in memory.
		stray.Close(at(3))

		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(at(2))
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: stray, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if f := finishedAt(t, "rounds", stray.GetID()); f == nil || !f.Equal(at(3)) {
			t.Fatalf("stray round finished_at = %v, want %v — it was written open", f, at(3))
		}

		next := roundentity.ReconstructRound(uuid.New(), enum.Race, at(3), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, next); err != nil {
			t.Fatalf("EnsureSceneAndRound next: %v", err)
		}
		var open int
		if err := pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM rounds WHERE scene_uuid = $1 AND finished_at IS NULL`, sc.GetID(),
		).Scan(&open); err != nil {
			t.Fatalf("count open rounds: %v", err)
		}
		if open != 1 {
			t.Fatalf("open rounds in the scene = %d, want 1 (only the next one)", open)
		}
	})

	t.Run("an open row is closed by a later ensure of the closed round; a finish is never moved", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Free, at(0), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound (open): %v", err)
		}
		if f := finishedAt(t, "rounds", rd.GetID()); f != nil {
			t.Fatalf("round finished_at = %v right after its birth, want NULL", f)
		}

		rd.Close(at(5))
		sc.Close(at(5))
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound (closed): %v", err)
		}
		if f := finishedAt(t, "rounds", rd.GetID()); f == nil || !f.Equal(at(5)) {
			t.Fatalf("round finished_at = %v, want %v", f, at(5))
		}
		if f := finishedAt(t, "scenes", sc.GetID()); f == nil || !f.Equal(at(5)) {
			t.Fatalf("scene finished_at = %v, want %v", f, at(5))
		}

		// A later ensure carrying a DIFFERENT finish (or none) never moves the recorded one.
		later := roundentity.ReconstructRound(rd.GetID(), enum.Free, at(0), false, false)
		later.Close(at(9))
		laterScene := sceneentity.ReconstructScene(sc.GetID(), enum.Battle, "Arena", at(0))
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, laterScene, later); err != nil {
			t.Fatalf("EnsureSceneAndRound (later finish): %v", err)
		}
		if f := finishedAt(t, "rounds", rd.GetID()); f == nil || !f.Equal(at(5)) {
			t.Fatalf("round finished_at = %v after a later ensure, want it kept at %v", f, at(5))
		}
		if f := finishedAt(t, "scenes", sc.GetID()); f == nil || !f.Equal(at(5)) {
			t.Fatalf("scene finished_at = %v after a later ensure with no finish, want it kept at %v", f, at(5))
		}
	})
}

// roundRowsOf reads what a round-end test asserts: a round's finished_at (exists=false when the
// round is not a row) and how many rounds of the scene are open.
func roundRowsOf(t *testing.T, pool *pgxpool.Pool, rd uuid.UUID, sc uuid.UUID) (finished *time.Time, exists bool, open int) {
	t.Helper()
	ctx := context.Background()
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM rounds WHERE uuid = $1`, rd).Scan(&n); err != nil {
		t.Fatalf("count round: %v", err)
	}
	if n == 1 {
		if err := pool.QueryRow(ctx, `SELECT finished_at FROM rounds WHERE uuid = $1`, rd).Scan(&finished); err != nil {
			t.Fatalf("read round finished_at: %v", err)
		}
	}
	if err := pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM rounds WHERE scene_uuid = $1 AND finished_at IS NULL`, sc,
	).Scan(&open); err != nil {
		t.Fatalf("count open rounds: %v", err)
	}
	return finished, n == 1, open
}

// TestPersistTurnCloseWritesTheRoundEndWithTheTurn: an open_next_action that closes the last
// turn of a round and finds nothing that can still pay its price ends the round too — one master
// command, one transaction (owner decision, 2026-10-02). The round's finish and its successor's
// birth go in the turn's transaction (TurnCloseData.NextRound), and roll back with it.
func TestPersistTurnCloseWritesTheRoundEndWithTheTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	base := time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	setup := func(t *testing.T) (resolutionFixture, *sceneentity.Scene, *roundentity.Round, *roundentity.Round, *turnentity.Turn, *action.Action) {
		t.Helper()
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		// Born a row (B15), open.
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound: %v", err)
		}
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(at(2))
		rd.Close(at(2))
		next := roundentity.ReconstructRound(uuid.New(), enum.Race, at(2), false, false)
		return fx, sc, rd, next, tn, act
	}

	t.Run("the round's finish and the successor's birth go with the turn", func(t *testing.T) {
		fx, sc, rd, next, tn, act := setup(t)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: rd, NextRound: next, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if f, ok, _ := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !ok || f == nil || !f.Equal(at(2)) {
			t.Fatalf("closed round finished_at = %v (row %v), want %v", f, ok, at(2))
		}
		f, ok, open := roundRowsOf(t, pool, next.GetID(), sc.GetID())
		if !ok || f != nil {
			t.Fatalf("successor round row %v with finished_at %v, want an open row", ok, f)
		}
		if open != 1 {
			t.Fatalf("open rounds in the scene = %d, want 1 — the successor alone", open)
		}
	})

	t.Run("a failing master action rolls the round's end back with the turn", func(t *testing.T) {
		fx, sc, rd, next, tn, act := setup(t)
		turnID := tn.GetID()
		bad := masteraction.Record{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: sc.GetID(), RoundUUID: rd.GetID(),
			TurnUUID: &turnID, MasterUUID: uuid.New(), // not a user: the FK refuses it
			Kind: masteraction.KindMovePiece, Content: []byte(`{}`), HappenedAt: at(1),
		}
		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: rd, NextRound: next, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			MasterActions: []masteraction.Record{bad},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a master action the database refuses")
		}
		if f, ok, open := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("closed round row %v finished_at %v, %d open — want it still the one open round", ok, f, open)
		}
		if _, ok, _ := roundRowsOf(t, pool, next.GetID(), sc.GetID()); ok {
			t.Fatal("the successor became a row although the turn's transaction failed")
		}
	})

	t.Run("a successor with an open round refuses to write two open rounds", func(t *testing.T) {
		fx, sc, rd, next, tn, act := setup(t)
		stillOpen := roundentity.ReconstructRound(rd.GetID(), enum.Race, at(0), false, false)
		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: stillOpen, NextRound: next, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		})
		if err == nil {
			t.Fatal("PersistTurnClose wrote a successor next to a round that is not finished")
		}
		if _, ok, open := roundRowsOf(t, pool, next.GetID(), sc.GetID()); ok || open != 1 {
			t.Fatalf("successor row %v, %d open rounds — want no successor and the one open round", ok, open)
		}
	})
}

// TestPersistRoundClose: a round that ends with no turn closing in the same command writes its
// end and its successor's birth in one transaction of their own — never one without the other,
// so the scene never holds two open rounds, nor none.
func TestPersistRoundClose(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	base := time.Date(2026, 10, 2, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }

	t.Run("writes the round's finish and the successor's birth", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound: %v", err)
		}
		rd.Close(at(3))
		next := roundentity.ReconstructRound(uuid.New(), enum.Race, at(3), false, false)

		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("PersistRoundClose: %v", err)
		}
		if f, ok, _ := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !ok || f == nil || !f.Equal(at(3)) {
			t.Fatalf("closed round finished_at = %v (row %v), want %v", f, ok, at(3))
		}
		if f, ok, open := roundRowsOf(t, pool, next.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("successor row %v finished_at %v, %d open — want the successor as the one open round", ok, f, open)
		}
		data, err := repo.FindActiveSession(ctx, fx.matchUUID)
		if err != nil || data == nil || data.RoundID != next.GetID() {
			t.Fatalf("FindActiveSession = %+v (%v), want the successor %s", data, err, next.GetID())
		}
	})

	t.Run("a round that was never a row lands closed", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		rd.Close(at(3))
		next := roundentity.ReconstructRound(uuid.New(), enum.Race, at(3), false, false)

		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("PersistRoundClose: %v", err)
		}
		if f, ok, open := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !ok || f == nil || open != 1 {
			t.Fatalf("closed round row %v finished_at %v, %d open — want it written closed", ok, f, open)
		}
	})

	t.Run("a successor the database refuses rolls the round's finish back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound: %v", err)
		}
		rd.Close(at(3))
		// rounds.mode is VARCHAR(16): a longer regime is refused by the database.
		next := roundentity.ReconstructRound(uuid.New(), enum.RoundMode("a-regime-too-long-for-the-column"), at(3), false, false)

		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil, appmatch.RoundCloseWrites{}); err == nil {
			t.Fatal("PersistRoundClose succeeded with a successor the database refuses")
		}
		if f, ok, open := roundRowsOf(t, pool, rd.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("closed round row %v finished_at %v, %d open — want it still the one open round", ok, f, open)
		}
	})

	t.Run("a round that is not finished is refused", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		next := roundentity.ReconstructRound(uuid.New(), enum.Race, at(3), false, false)
		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil, appmatch.RoundCloseWrites{}); err == nil {
			t.Fatal("PersistRoundClose accepted a round with no finished_at")
		}
	})
}

// TestRoundEndsAnEarlierCommandCouldNotWrite: a round end whose own write failed is folded into
// the next write of the round the session is in now, in the same transaction — so that round is
// never born open next to a predecessor still open on disk.
func TestRoundEndsAnEarlierCommandCouldNotWrite(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	base := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	// r1 was born a row and ended at(3), but that end was never written; r2 is the round the
	// session is in now, not a row yet.
	setup := func(t *testing.T) (resolutionFixture, *sceneentity.Scene, *roundentity.Round, *roundentity.Round) {
		t.Helper()
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))
		r1 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, r1); err != nil {
			t.Fatalf("EnsureSceneAndRound r1: %v", err)
		}
		r1.Close(at(3))
		r2 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(3), false, false)
		return fx, sc, r1, r2
	}

	t.Run("the successor's first turn close writes the earlier end with it", func(t *testing.T) {
		fx, sc, r1, r2 := setup(t)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(at(5))
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r2, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			UnwrittenRoundEnds: []appmatch.RoundEnd{{Scene: sc, Round: r1}},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if f, ok, _ := roundRowsOf(t, pool, r1.GetID(), sc.GetID()); !ok || f == nil || !f.Equal(at(3)) {
			t.Fatalf("r1 row %v finished_at %v, want %v", ok, f, at(3))
		}
		if f, ok, open := roundRowsOf(t, pool, r2.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("r2 row %v finished_at %v, %d open — want r2 as the one open round", ok, f, open)
		}
	})

	t.Run("a failing turn close leaves the earlier end unwritten and the successor unborn", func(t *testing.T) {
		fx, sc, r1, r2 := setup(t)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(at(5))
		turnID := tn.GetID()
		bad := masteraction.Record{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: sc.GetID(), RoundUUID: r2.GetID(),
			TurnUUID: &turnID, MasterUUID: uuid.New(), // not a user: the FK refuses it
			Kind: masteraction.KindMovePiece, Content: []byte(`{}`), HappenedAt: at(4),
		}
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r2, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			UnwrittenRoundEnds: []appmatch.RoundEnd{{Scene: sc, Round: r1}},
			MasterActions:      []masteraction.Record{bad},
		}); err == nil {
			t.Fatal("PersistTurnClose succeeded with a master action the database refuses")
		}
		if f, ok, open := roundRowsOf(t, pool, r1.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("r1 row %v finished_at %v, %d open — want r1 untouched, the one open round", ok, f, open)
		}
		if _, ok, _ := roundRowsOf(t, pool, r2.GetID(), sc.GetID()); ok {
			t.Fatal("r2 became a row although the transaction failed")
		}
	})

	t.Run("an ensure of the successor goes through PersistRoundClose with the earlier end", func(t *testing.T) {
		fx, sc, r1, r2 := setup(t)
		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: r1}}, sc, r2, nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("PersistRoundClose: %v", err)
		}
		if f, ok, open := roundRowsOf(t, pool, r2.GetID(), sc.GetID()); !ok || f != nil || open != 1 {
			t.Fatalf("r2 row %v finished_at %v, %d open — want r2 as the one open round", ok, f, open)
		}
	})

	t.Run("several ends, from two scenes, then the round being written", func(t *testing.T) {
		fx, sc, r1, r2 := setup(t)
		r2.Close(at(6)) // r2 also ended and its write failed — never a row
		sc2 := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "Taverna", at(7))
		r3 := roundentity.ReconstructRound(uuid.New(), enum.Free, at(7), false, false)
		if err := repo.PersistRoundClose(ctx, fx.matchUUID,
			[]appmatch.RoundEnd{{Scene: sc, Round: r1}, {Scene: sc, Round: r2}}, sc2, r3, nil, appmatch.RoundCloseWrites{}); err != nil {
			t.Fatalf("PersistRoundClose: %v", err)
		}
		if f, ok, open := roundRowsOf(t, pool, r2.GetID(), sc.GetID()); !ok || f == nil || open != 0 {
			t.Fatalf("r2 row %v finished_at %v, %d open in the first scene — want both its rounds closed", ok, f, open)
		}
		if _, ok, open := roundRowsOf(t, pool, r3.GetID(), sc2.GetID()); !ok || open != 1 {
			t.Fatalf("r3 row %v, %d open in the new scene — want r3 open", ok, open)
		}
	})

	t.Run("an end that did not end is refused", func(t *testing.T) {
		fx, sc, _, r2 := setup(t)
		open := roundentity.ReconstructRound(uuid.New(), enum.Race, at(1), false, false)
		if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: open}}, sc, r2, nil, appmatch.RoundCloseWrites{}); err == nil {
			t.Fatal("PersistRoundClose accepted an end with no finished_at")
		}
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(at(5))
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: r2, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			UnwrittenRoundEnds: []appmatch.RoundEnd{{Scene: sc, Round: open}},
		}); err == nil {
			t.Fatal("PersistTurnClose accepted an end with no finished_at")
		}
	})
}

// TestFindActiveSessionIsDeterministic (F3): LIMIT 1 with no ORDER BY picked whichever open
// round the plan happened to hand back first. If drift ever leaves two open rounds in an open
// scene, the active one is the NEWEST — the round born last is the one the table is in.
func TestFindActiveSessionIsDeterministic(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	base := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", base)
	older := roundentity.ReconstructRound(uuid.New(), enum.Race, base, false, false)
	newer := roundentity.ReconstructRound(uuid.New(), enum.Race, base.Add(time.Minute), false, false)
	// The older one is written first, so it is also first on disk.
	for _, rd := range []*roundentity.Round{older, newer} {
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
			t.Fatalf("EnsureSceneAndRound: %v", err)
		}
	}

	data, err := repo.FindActiveSession(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindActiveSession: %v", err)
	}
	if data == nil || data.RoundID != newer.GetID() {
		t.Fatalf("FindActiveSession round = %+v, want the newest open round %s", data, newer.GetID())
	}
}

// TestPersistTurnCloseRoundTripsTheViewsRecordedLive is the persistence half of "the history
// shows each reader a move as they saw it live" (owner decision, 2026-10-01): the opened move's
// os vereditos ficam em action_move_viewers e turn_landing_viewers.
// FindMatchHistory lê ambos. A turn closed without them — what every
// row written before this column existed looks like — reads back with neither, and decodes.
func TestPersistTurnCloseRoundTripsTheViewsRecordedLive(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	player := func(name string) uuid.UUID {
		return uuid.MustParse(pgtest.InsertTestUser(t, pool, name, name+"@test.com", "pass"))
	}
	sawAll, sawLeave, sawLanding := player("all"), player("left"), player("land")
	landing := [3]int{7, 6, 0}
	escapeRes := func() *service.TurnResolution {
		return &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{{
			TargetID: fx.victimSheet, ReactionKind: string(action.ReactEscapeGuard),
			Escape: &service.EscapeResult{DodgePassed: true, Landing: &landing},
		}}}
	}
	dash := func() *action.Action {
		return action.NewAction(
			fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil,
			&action.Move{Category: enum.Dash, From: &[3]int{1, 1, 0}, Position: [3]int{4, 4, 0}},
			nil, nil, nil, nil, nil,
		)
	}

	// Turn 1 carries the views; turn 2 is shaped like a row from before them.
	act1 := dash()
	tn1 := turnentity.NewTurn(*act1)
	tn1.Close(time.Now())
	moveViews := map[uuid.UUID]masteraction.View{sawAll: masteraction.ViewFull, sawLeave: masteraction.ViewLeft}
	landingViews := map[uuid.UUID]map[uuid.UUID]masteraction.View{fx.victimSheet: {sawLanding: masteraction.ViewFull}}
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn1, Action: act1, MatchUUID: fx.matchUUID,
		Resolution: escapeRes(), MoveViews: moveViews, LandingViews: landingViews,
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 1: %v", err)
	}
	act2 := dash()
	tn2 := turnentity.NewTurn(*act2)
	tn2.Close(time.Now().Add(time.Second))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn2, Action: act2, MatchUUID: fx.matchUUID,
		Resolution: escapeRes(),
	}); err != nil {
		t.Fatalf("PersistTurnClose turn 2: %v", err)
	}

	var verdict string
	if err := pool.QueryRow(ctx, `SELECT verdict FROM turn_landing_viewers WHERE turn_uuid=$1 AND character_uuid=$2 AND player_uuid=$3`, tn1.GetID(), fx.victimSheet, sawLanding).Scan(&verdict); err != nil || verdict != "full" {
		t.Fatalf("veredito de pouso %q, %v", verdict, err)
	}
	var raw []byte
	if err := pool.QueryRow(ctx, `SELECT jsonb_object_agg(player_uuid,verdict) FROM action_move_viewers WHERE action_uuid=$1`, act2.GetID()).Scan(&raw); err != nil {
		t.Fatalf("read move_views of turn 2: %v", err)
	}
	if raw != nil {
		t.Fatalf("a turn closed with no views wrote move_views = %s, want NULL", raw)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	turns := scenes[0].Rounds[0].Turns
	if len(turns) != 2 {
		t.Fatalf("got %d turns, want 2", len(turns))
	}
	if !reflect.DeepEqual(turns[0].MoveViews, moveViews) {
		t.Errorf("move views read back = %v, want %v", turns[0].MoveViews, moveViews)
	}
	if !reflect.DeepEqual(turns[0].LandingViews, landingViews) {
		t.Errorf("landing views read back = %v, want %v", turns[0].LandingViews, landingViews)
	}
	if turns[1].MoveViews != nil || turns[1].LandingViews != nil {
		t.Errorf("a row with no views read back with some: move %v, landing %v", turns[1].MoveViews, turns[1].LandingViews)
	}
	// The resolution itself is untouched by the views, old row or new.
	for i, tu := range turns {
		if tu.Resolution == nil || len(tu.Resolution.CharacterResults) != 1 {
			t.Fatalf("turn %d: the resolution did not decode: %+v", i+1, tu.Resolution)
		}
		if e := tu.Resolution.CharacterResults[0].Escape; e == nil || e.Landing == nil || *e.Landing != landing {
			t.Errorf("turn %d: the escape's landing did not survive: %+v", i+1, e)
		}
	}
}

// An escape that ESCAPED has no landing — its piece went to its own destination — and who saw
// it arrive is recorded all the same: it is what the history shows the reaction's move.position
// by. An escape whose piece did not move records nothing.
func TestPersistTurnCloseKeepsWhoSawAnEscapedEscapeArrive(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())
	stayed := uuid.New()
	saw := uuid.MustParse(pgtest.InsertTestUser(t, pool, "saw", "saw@test.com", "pass"))
	landingViews := map[uuid.UUID]map[uuid.UUID]masteraction.View{
		fx.victimSheet: {saw: masteraction.ViewFull},
		stayed:         {saw: masteraction.ViewFull}, // not a move: must not be written
	}
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		Resolution: &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{
			{TargetID: fx.victimSheet, ReactionKind: string(action.ReactEscape),
				Escape: &service.EscapeResult{MovePassed: true, DodgePassed: true, Escaped: true}},
			{TargetID: stayed, ReactionKind: string(action.ReactEscape),
				Escape: &service.EscapeResult{MovePassed: true}},
		}},
		LandingViews: landingViews,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	got := scenes[0].Rounds[0].Turns[0].LandingViews
	want := map[uuid.UUID]map[uuid.UUID]masteraction.View{fx.victimSheet: {saw: masteraction.ViewFull}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("landing views read back = %v, want %v", got, want)
	}
}

// TestFindMatchHistoryReturnsTheRealInstant guards Fix D (fix-tz-brief.md, 2026-10-02):
// scenes.created_at/finished_at, rounds.created_at/finished_at and turns.created_at/finished_at
// used to be TIMESTAMP with no time zone. Go wrote the process's local wall clock (a zoned
// time.Time, e.g. 11:57:33-03:00); pgx's TIMESTAMP codec drops the zone and keeps the wall-clock
// digits, and reads them back labelled UTC — the same row came back as "...11:57:33Z", three
// hours before the real instant, while master_actions.happened_at (already TIMESTAMPTZ, same
// transaction, same close) read back correctly in the SAME response.
//
// America/Belem is loaded explicitly (not time.Local) so this test catches the regression
// regardless of the machine running it — it has no DST, so the offset never shifts under it.
func TestFindMatchHistoryReturnsTheRealInstant(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	loc, err := time.LoadLocation("America/Belem")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	// 2026-10-01T11:57:33-03:00 == 2026-10-01T14:57:33Z. The bug reads this back as
	// 2026-10-01T11:57:33Z — the local digits, mislabelled UTC — three hours off.
	closedAt := time.Date(2026, 10, 1, 11, 57, 33, 0, loc)

	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", closedAt)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Free, closedAt, false, false)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(closedAt)

	turnID := tn.GetID()
	ma := masteraction.Record{
		UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: sc.GetID(), RoundUUID: rd.GetID(),
		TurnUUID: &turnID, MasterUUID: fx.masterUUID, Kind: masteraction.KindMovePiece,
		Content: []byte(`{}`), HappenedAt: closedAt, // same instant, already TIMESTAMPTZ
	}

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sc, Round: rd, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		MasterActions: []masteraction.Record{ma},
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 1 {
		t.Fatalf("unexpected tree shape: %+v", scenes)
	}
	gotScene, gotRound := scenes[0], scenes[0].Rounds[0]
	gotTurn := gotRound.Turns[0]

	if !gotScene.CreatedAt.Equal(closedAt) {
		t.Errorf("scene.CreatedAt = %v, want the real instant %v (off by %v)",
			gotScene.CreatedAt, closedAt, gotScene.CreatedAt.Sub(closedAt))
	}
	if !gotRound.CreatedAt.Equal(closedAt) {
		t.Errorf("round.CreatedAt = %v, want the real instant %v (off by %v)",
			gotRound.CreatedAt, closedAt, gotRound.CreatedAt.Sub(closedAt))
	}
	if !gotTurn.FinishedAt.Equal(closedAt) {
		t.Errorf("turn.FinishedAt = %v, want the real instant %v (off by %v)",
			gotTurn.FinishedAt, closedAt, gotTurn.FinishedAt.Sub(closedAt))
	}

	// Cross-check against master_actions (already TIMESTAMPTZ, same close, same transaction):
	// a turn and a master action written at the same instant must read back equal to EACH
	// OTHER too, not just each individually close to the fixture.
	records, err := pgmasteraction.NewRepository(pool).ListByMatch(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("ListByMatch: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("expected 1 master action, got %d", len(records))
	}
	if !gotTurn.FinishedAt.Equal(records[0].HappenedAt) {
		t.Errorf("turn.FinishedAt %v != master action.HappenedAt %v for the same instant",
			gotTurn.FinishedAt, records[0].HappenedAt)
	}
}

// TestPersistTurnClose_WritesTheReactionsConsumedActionsAndMoveViews: what a charged reaction
// consumed (actions.consumed_action_ids) and what each player saw of an opened reaction's
// destination (action_move_viewers) are written with the turn and read back
// unprojected. A reaction that consumed nothing reads back with a nil list.
func TestPersistTurnClose_WritesTheReactionsConsumedActionsAndMoveViews(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	bystander, consumedID := uuid.MustParse(pgtest.InsertTestUser(t, pool, "outside", "outside@test.com", "pass")), uuid.New()
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	mkReaction := func(consumed []uuid.UUID) *action.Action {
		r := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil,
			&action.Move{Category: enum.Dash, Position: [3]int{9, 9, 0}}, nil, nil, &action.Dodge{}, nil, nil)
		r.ReactionKind = action.ReactEscape
		r.ConsumedActionIDs = consumed
		return r
	}
	charged, free := mkReaction([]uuid.UUID{consumedID}), mkReaction(nil)

	tn := turnentity.NewTurn(*act)
	tn.AddReaction(charged)
	tn.AddReaction(free)
	tn.Close(time.Now())
	views := map[uuid.UUID]map[uuid.UUID]masteraction.View{charged.GetID(): {bystander: masteraction.ViewFull}}
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		ReactionMoveViews: views,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var freeRaw []byte
	var freeConsumed []uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT (SELECT jsonb_object_agg(player_uuid,verdict) FROM action_move_viewers WHERE action_uuid=$1), consumed_action_ids FROM actions WHERE uuid=$1`,
		free.GetID()).Scan(&freeRaw, &freeConsumed); err != nil {
		t.Fatalf("read the free reaction's row: %v", err)
	}
	if freeRaw != nil || freeConsumed != nil {
		t.Errorf("a reaction with nothing recorded wrote move_views = %s, consumed = %v, want NULL both", freeRaw, freeConsumed)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	turn := scenes[0].Rounds[0].Turns[0]
	if len(turn.Reactions) != 2 {
		t.Fatalf("got %d reactions, want 2", len(turn.Reactions))
	}
	for _, r := range turn.Reactions {
		switch r.GetID() {
		case charged.GetID():
			if !reflect.DeepEqual(r.ConsumedActionIDs, []uuid.UUID{consumedID}) {
				t.Errorf("charged reaction consumed = %v, want [%s]", r.ConsumedActionIDs, consumedID)
			}
		case free.GetID():
			if r.ConsumedActionIDs != nil {
				t.Errorf("free reaction consumed = %v, want nil", r.ConsumedActionIDs)
			}
		}
	}
	if got := turn.ReactionMoveViews[charged.GetID()][bystander]; got != masteraction.ViewFull {
		t.Errorf("reaction move views read back = %v, want the bystander's full", turn.ReactionMoveViews)
	}
	if _, ok := turn.ReactionMoveViews[free.GetID()]; ok {
		t.Errorf("a reaction never opened has a move-views entry: %v", turn.ReactionMoveViews)
	}
}

// TestFindMatchHistory_KeepsTheReactionsTruthUnprojected (spec §4.6.1): the end of the match
// will reveal everything to its participants, so the database keeps the whole reaction — kind,
// the Evasion the closed escape folds in, the destination, what it consumed. The repository
// does not project; the use case does.
func TestFindMatchHistory_KeepsTheReactionsTruthUnprojected(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	consumedID := uuid.New()
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	pos := [3]int{9, 9, 0}
	r := action.NewAction(fx.victimSheet, nil, act.GetID(),
		[]action.Skill{{SkillName: enum.Evasion.String()}}, action.ActionSpeed{}, nil,
		&action.Move{Category: enum.Dash, Position: pos}, nil, nil, &action.Dodge{}, nil, nil)
	r.ReactionKind = action.ReactClosedEscape
	r.ConsumedActionIDs = []uuid.UUID{consumedID}

	tn := turnentity.NewTurn(*act)
	tn.AddReaction(r)
	tn.Close(time.Now())
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	reactions := scenes[0].Rounds[0].Turns[0].Reactions
	if len(reactions) != 1 {
		t.Fatalf("got %d reactions, want 1", len(reactions))
	}
	got := reactions[0]
	if got.ReactionKind != action.ReactClosedEscape {
		t.Errorf("ReactionKind = %q, want %q", got.ReactionKind, action.ReactClosedEscape)
	}
	hasEvasion := false
	for _, s := range got.Skills {
		hasEvasion = hasEvasion || s.SkillName == enum.Evasion.String()
	}
	if !hasEvasion {
		t.Errorf("the Evasion entry did not survive: %+v", got.Skills)
	}
	if got.Move == nil || got.Move.Position != pos {
		t.Errorf("Move = %+v, want position %v", got.Move, pos)
	}
	if !reflect.DeepEqual(got.ConsumedActionIDs, []uuid.UUID{consumedID}) {
		t.Errorf("ConsumedActionIDs = %v, want [%s]", got.ConsumedActionIDs, consumedID)
	}
}

// TestPersistTurnClose_TheDefaultReactionIsARealReaction (owner decision, 2026-10-12): the
// default reaction the engine seats for a target that never answered is written like any
// other — kind "default", the dodge the master biased with the dice that bias made fall, and
// its default defense — and the history reads it back whole.
func TestPersistTurnClose_TheDefaultReactionIsARealReaction(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	def := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil,
		&action.Dodge{RollCheck: action.RollCheck{
			SkillName: enum.Reflex.String(),
			Attempts:  action.RollAttempts{Primary: []int{8, 7}},
			Context:   action.RollContext{Condition: &action.RollCondition{Bias: 1, Description: "atento"}},
		}}, nil, nil)
	def.ReactionKind = action.ReactDefault
	def.DefaultDefense = &action.RollCheck{
		SkillName: enum.Defense.String(),
		Context:   action.RollContext{Condition: &action.RollCondition{Modifier: -1}},
	}
	tn := turnentity.NewTurn(*act)
	tn.Seat(def)
	tn.Close(time.Now())
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	reactions := scenes[0].Rounds[0].Turns[0].Reactions
	if len(reactions) != 1 {
		t.Fatalf("got %d reactions, want the default one", len(reactions))
	}
	got := reactions[0]
	if got.GetID() != def.GetID() || got.ReactionKind != action.ReactDefault {
		t.Fatalf("reaction = %s kind %q, want %s kind default", got.GetID(), got.ReactionKind, def.GetID())
	}
	if got.Dodge == nil || !reflect.DeepEqual(got.Dodge.Attempts.Primary, []int{8, 7}) ||
		got.Dodge.Context.Condition == nil || got.Dodge.Context.Condition.Description != "atento" {
		t.Fatalf("dodge = %+v, want the biased reflex with the dice it rolled", got.Dodge)
	}
	// The history's read does not select default_defense (it is off every wire): read the
	// column itself.
	var col []byte
	if err := pool.QueryRow(ctx,
		`SELECT default_defense FROM actions WHERE uuid = $1`, def.GetID()).Scan(&col); err != nil {
		t.Fatalf("read default_defense: %v", err)
	}
	var stored action.RollCheck
	if err := json.Unmarshal(col, &stored); err != nil || stored.Context.Condition == nil ||
		stored.Context.Condition.Modifier != -1 {
		t.Fatalf("default_defense = %s (%v), want the master's −1", col, err)
	}
}

func TestPersistTurnCloseWritesTheDefaultDefense(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)

	edited := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil)
	edited.ReactionKind = action.ReactDodge
	edited.DefaultDefense = &action.RollCheck{
		SkillName: "Defense",
		Context:   action.RollContext{Condition: &action.RollCondition{Modifier: 4, Description: "cansado"}},
	}
	tn.AddReaction(edited)
	tn.Close(time.Now())

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var reactionCol, actionCol []byte
	if err := pool.QueryRow(ctx,
		`SELECT default_defense FROM actions WHERE uuid = $1`, edited.GetID()).Scan(&reactionCol); err != nil {
		t.Fatalf("read reaction default_defense: %v", err)
	}
	if !strings.Contains(string(reactionCol), "cansado") {
		t.Errorf("default_defense = %s, want the master's condition in it", reactionCol)
	}
	if err := pool.QueryRow(ctx,
		`SELECT default_defense FROM actions WHERE uuid = $1`, act.GetID()).Scan(&actionCol); err != nil {
		t.Fatalf("read action default_defense: %v", err)
	}
	if actionCol != nil {
		t.Errorf("default_defense = %s on an action with none, want SQL NULL", actionCol)
	}
}

func TestPersistTurnCloseWritesTheDamageSkill(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())
	res := &service.TurnResolution{
		IsSettled:   true,
		DamageSkill: "Grab",
		// A resolution handed in with conditions must not write them: they live in actions.
		Conditions: []service.CheckCondition{{ActionID: act.GetID(), Field: "hit",
			Condition: action.RollCondition{Modifier: 2, Description: "nao-gravar"}}},
	}

	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		Resolution: res,
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var stored []byte
	if err := pool.QueryRow(ctx, `SELECT resolution FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&stored); err != nil {
		t.Fatalf("read back resolution: %v", err)
	}
	// JSONB re-renders the document (`"key": "value"`), so the key is read, not grepped.
	var keys map[string]any
	if err := json.Unmarshal(stored, &keys); err != nil {
		t.Fatalf("unmarshal turns.resolution: %v", err)
	}
	if keys["damageSkill"] != "Grab" {
		t.Errorf("turns.resolution = %s, want damageSkill Grab", stored)
	}
	if strings.Contains(string(stored), "nao-gravar") {
		t.Errorf("turns.resolution carries the master's conditions: %s", stored)
	}
	if got := roundrepo.DecodeResolution(stored); got == nil || got.DamageSkill != "Grab" {
		t.Errorf("DecodeResolution lost damageSkill: %+v", got)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if got := scenes[0].Rounds[0].Turns[0]; got.Action.Attack == nil {
		t.Errorf("the attack was not read back: %+v", got.Action)
	}
}

func clockSnap(storyAt, limitAt time.Time) *clock.Snapshot {
	return &clock.Snapshot{StoryAt: &storyAt, LimitAt: &limitAt, LimitReason: clock.LimitTurn}
}

// O turno carrega o horário da história que recebeu na abertura (story_at) e o relógio que o
// fechamento deixou; os dois vão na transação do fechamento.
func TestPersistTurnCloseWritesClockAndStoryAt(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	sc := sceneentity.NewScene(enum.Battle, "Arena")
	rd := roundentity.NewRound(enum.Race)
	rd.MarkCounted()
	act := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	tn := turnentity.NewTurn(*act)
	opened := time.Date(2000, 1, 1, 8, 30, 15, 0, time.UTC)
	tn.SetStoryAt(opened)
	tn.Close(time.Now())

	now := time.Date(2000, 1, 1, 8, 30, 20, 0, time.UTC)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sc, Round: rd, Turn: tn, Action: act, MatchUUID: fx.matchUUID, Clock: clockSnap(now, now),
	}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}

	var storyAt time.Time
	if err := pool.QueryRow(ctx, `SELECT story_at FROM turns WHERE uuid=$1`, tn.GetID()).Scan(&storyAt); err != nil || !storyAt.Equal(opened) {
		t.Errorf("turns.story_at = %v (%v), want %v", storyAt, err, opened)
	}
	var counted bool
	if err := pool.QueryRow(ctx, `SELECT counted FROM rounds WHERE uuid=$1`, rd.GetID()).Scan(&counted); err != nil || !counted {
		t.Errorf("rounds.counted = %v (%v), want true", counted, err)
	}
	snap, err := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID)
	if err != nil || snap == nil || !snap.StoryAt.Equal(now) || snap.LimitReason != clock.LimitTurn {
		t.Errorf("clock = %+v (%v), want story_at %v / turn", snap, err, now)
	}

	t.Run("a nil clock leaves match_clocks alone", func(t *testing.T) {
		act2 := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		t2 := turnentity.NewTurn(*act2)
		t2.Close(time.Now())
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sc, Round: rd, Turn: t2, Action: act2, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		snap, _ := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID)
		if snap == nil || !snap.StoryAt.Equal(now) {
			t.Errorf("clock changed to %+v", snap)
		}
		var null bool
		pool.QueryRow(ctx, `SELECT story_at IS NULL FROM turns WHERE uuid=$1`, t2.GetID()).Scan(&null) //nolint:errcheck
		if !null {
			t.Error("a turn with no story time must keep story_at NULL")
		}
	})
}

// counted/drained do round que acabou, e o +1 s do relógio, saem na transação do fim do round.
func TestPersistRoundCloseWritesCountedDrained(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", base)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Race, base, false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatal(err)
	}
	rd.MarkCounted()
	rd.SetDrained(true)
	rd.Close(base.Add(time.Minute))
	next := roundentity.ReconstructRound(uuid.New(), enum.Race, base.Add(time.Minute), false, false)
	at := time.Date(2000, 1, 1, 0, 0, 1, 0, time.UTC)

	if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, clockSnap(at, at), appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("PersistRoundClose: %v", err)
	}
	var counted, drained bool
	if err := pool.QueryRow(ctx, `SELECT counted, drained FROM rounds WHERE uuid=$1`, rd.GetID()).Scan(&counted, &drained); err != nil || !counted || !drained {
		t.Errorf("closed round counted=%v drained=%v (%v), want both true", counted, drained, err)
	}
	if err := pool.QueryRow(ctx, `SELECT counted, drained FROM rounds WHERE uuid=$1`, next.GetID()).Scan(&counted, &drained); err != nil || counted || drained {
		t.Errorf("successor counted=%v drained=%v (%v), want both false", counted, drained, err)
	}
	snap, err := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID)
	if err != nil || snap == nil || !snap.StoryAt.Equal(at) {
		t.Errorf("clock = %+v (%v), want story_at %v", snap, err, at)
	}
	data, err := repo.FindActiveSession(ctx, fx.matchUUID)
	if err != nil || data == nil || data.RoundCounted || data.RoundDrained {
		t.Errorf("FindActiveSession = %+v (%v)", data, err)
	}
}

// O resumo do combate lê os rounds FECHADOS da cena, na ordem dela, com o primeiro e o último
// turno (ator e tipo da ação). O round aberto e os rounds de outra cena ficam de fora.
func TestListSceneRoundsForSummary(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	at := func(min int) time.Time { return base.Add(time.Duration(min) * time.Minute) }
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at(0))

	// R1: Race, contado, drenado, dois turnos (ataque, depois uma ação sem tipo).
	r1 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(0), false, false)
	r1.MarkCounted()
	first := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	t1 := turnentity.NewTurn(*first)
	t1.Close(at(1))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{Scene: sc, Round: r1, Turn: t1, Action: first, MatchUUID: fx.matchUUID}); err != nil {
		t.Fatalf("PersistTurnClose t1: %v", err)
	}
	second := action.NewAction(fx.victimSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	t2 := turnentity.NewTurn(*second)
	t2.Close(at(2))
	r1.SetDrained(true)
	r1.Close(at(3))
	r2 := roundentity.ReconstructRound(uuid.New(), enum.Free, at(3), false, false)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
		Scene: sc, Round: r1, Turn: t2, Action: second, MatchUUID: fx.matchUUID, NextRound: r2,
	}); err != nil {
		t.Fatalf("PersistTurnClose t2: %v", err)
	}
	// R2: Free, fechado sem turno. R3: aberto (o ativo) — fora.
	r2.Close(at(4))
	r3 := roundentity.ReconstructRound(uuid.New(), enum.Race, at(4), false, false)
	if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: r2}}, sc, r3, nil, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("PersistRoundClose: %v", err)
	}
	// Outra cena, com um round fechado: fora.
	other := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "", at(5))
	otherRound := roundentity.ReconstructRound(uuid.New(), enum.Race, at(5), false, false)
	otherRound.Close(at(6))
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, other, otherRound); err != nil {
		t.Fatalf("EnsureSceneAndRound other: %v", err)
	}

	got, err := repo.ListSceneRoundsForSummary(ctx, sc.GetID())
	if err != nil {
		t.Fatalf("ListSceneRoundsForSummary: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rounds = %+v, want R1 and R2 only", got)
	}
	g1, g2 := got[0], got[1]
	if g1.UUID != r1.GetID() || g1.Mode != enum.Race || !g1.Counted || !g1.Drained {
		t.Errorf("R1 = %+v, want Race counted drained", g1)
	}
	if g1.First == nil || g1.First.TurnUUID != t1.GetID() || g1.First.ActorUUID != fx.attackerSheet || g1.First.ActionKind != "attack" {
		t.Errorf("R1 first = %+v, want t1 by the attacker, attack", g1.First)
	}
	if g1.Last == nil || g1.Last.TurnUUID != t2.GetID() || g1.Last.ActorUUID != fx.victimSheet || g1.Last.ActionKind != "unspecified" {
		t.Errorf("R1 last = %+v, want t2 by the victim, unspecified", g1.Last)
	}
	if g2.UUID != r2.GetID() || g2.Mode != enum.Free || g2.Counted || g2.Drained || g2.First != nil || g2.Last != nil {
		t.Errorf("R2 = %+v, want Free with no turn", g2)
	}
}

// O histórico carrega os campos do relógio: a cena (resumo final, início e fim na história), o
// round (contado, drenado) e o turno (story_at) — tempos ingênuos, sem deslocar pelo fuso.
func TestHistoryCarriesClockFields(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	storyStart := time.Date(2000, 1, 1, 23, 59, 0, 0, time.UTC)
	storyTurn := time.Date(2000, 1, 1, 23, 59, 30, 0, time.UTC)
	storyEnd := time.Date(2000, 1, 1, 23, 59, 59, 0, time.UTC)

	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", base)
	sc.SetStoryStartedAt(storyStart)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Race, base, false, false)
	rd.MarkCounted()
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.SetStoryAt(storyTurn)
	tn.Close(base.Add(time.Minute))
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{Scene: sc, Round: rd, Turn: tn, Action: act, MatchUUID: fx.matchUUID}); err != nil {
		t.Fatalf("PersistTurnClose: %v", err)
	}
	final := "Fim da luta"
	sc.BriefFinalDescription = &final
	sc.SetStoryFinishedAt(storyEnd)
	sc.Close(base.Add(2 * time.Minute))
	rd.SetDrained(true)
	rd.Close(base.Add(2 * time.Minute))
	if err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sc, Round: rd}, nil, appmatch.RoundCloseWrites{}); err != nil {
		t.Fatalf("CloseSceneAndRound: %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 || len(scenes[0].Rounds) != 1 || len(scenes[0].Rounds[0].Turns) != 1 {
		t.Fatalf("history = %+v, want one scene / round / turn", scenes)
	}
	s := scenes[0]
	if s.BriefFinalDescription == nil || *s.BriefFinalDescription != final {
		t.Errorf("scene final description = %v, want %q", s.BriefFinalDescription, final)
	}
	if s.StoryStartedAt == nil || !s.StoryStartedAt.Equal(storyStart) || s.StoryFinishedAt == nil || !s.StoryFinishedAt.Equal(storyEnd) {
		t.Errorf("scene story times = %v → %v, want %v → %v", s.StoryStartedAt, s.StoryFinishedAt, storyStart, storyEnd)
	}
	if r := s.Rounds[0]; !r.Counted || !r.Drained {
		t.Errorf("round counted=%v drained=%v, want both true", r.Counted, r.Drained)
	}
	if got := s.Rounds[0].Turns[0].StoryAt; got == nil || !got.Equal(storyTurn) {
		t.Errorf("turn story_at = %v, want %v", got, storyTurn)
	}
}

// A primeira cena vira linha sem início na história (nasceu antes do relógio ter horário); a
// gravação seguinte do par, já carimbado, preenche o story_started_at, e o histórico o mostra.
func TestEnsureFillsSceneStoryStartLater(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)

	base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	start := time.Date(1999, 4, 1, 8, 30, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "Início", base)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Free, base, false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound (unstamped): %v", err)
	}
	sc.SetStoryStartedAt(start)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound (stamped): %v", err)
	}

	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatalf("FindMatchHistory: %v", err)
	}
	if len(scenes) != 1 {
		t.Fatalf("history = %+v, want one scene", scenes)
	}
	if got := scenes[0].StoryStartedAt; got == nil || !got.Equal(start) {
		t.Errorf("scene story_started_at = %v, want %v", got, start)
	}
}

// Uma restrição vazia continua escondendo o personagem. A ausência de restrição
// volta como nil, e nenhuma lista com usuário inválido pode gravar o turno.
func TestPersistTurnClose_HiddenFrom(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)

	setup := func(t *testing.T) (resolutionFixture, *action.Action, *action.Action, *action.Action, *turnentity.Turn) {
		t.Helper()
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		mk := func() *action.Action {
			r := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil)
			r.ReactionKind = action.ReactDodge
			return r
		}
		hiddenReact, plainReact := mk(), mk()
		tn := turnentity.NewTurn(*act)
		tn.AddReaction(hiddenReact)
		tn.AddReaction(plainReact)
		tn.Close(time.Now())
		return fx, act, hiddenReact, plainReact, tn
	}
	t.Run("concealment round-trips on action and reaction", func(t *testing.T) {
		fx, act, hiddenReact, plainReact, tn := setup(t)
		player, hid, hid2 := uuid.MustParse(pgtest.InsertTestUser(t, pool, "hf", "hf@test.com", "pass")), uuid.New(), uuid.New()
		actionHF := appmatch.HiddenFrom{
			fx.attackerSheet: {Effect: hid, PerceivedBy: []uuid.UUID{}},
			fx.victimSheet:   {Effect: hid2, PerceivedBy: []uuid.UUID{player}},
		}
		reactHF := appmatch.HiddenFrom{fx.victimSheet: {Effect: hid2, PerceivedBy: []uuid.UUID{player}}}
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			ActionHiddenFrom:   actionHF,
			ReactionHiddenFrom: map[uuid.UUID]appmatch.HiddenFrom{hiddenReact.GetID(): reactHF},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
		if err != nil {
			t.Fatalf("FindMatchHistory: %v", err)
		}
		turn := scenes[0].Rounds[0].Turns[0]
		if !reflect.DeepEqual(turn.ActionHiddenFrom, actionHF) {
			t.Fatalf("ActionHiddenFrom = %v, want %v", turn.ActionHiddenFrom, actionHF)
		}
		if !reflect.DeepEqual(turn.ReactionHiddenFrom[hiddenReact.GetID()], reactHF) {
			t.Fatalf("ReactionHiddenFrom = %v, want %v for %s", turn.ReactionHiddenFrom, reactHF, hiddenReact.GetID())
		}
		if _, ok := turn.ReactionHiddenFrom[plainReact.GetID()]; ok || len(turn.ReactionHiddenFrom) != 1 {
			t.Fatalf("ReactionHiddenFrom = %v, want only the hidden reactor's", turn.ReactionHiddenFrom)
		}
		if !turn.ActionHiddenFrom.Conceals(fx.attackerSheet, player, turn.CreatedAt, nil) {
			t.Fatal("uma restrição vazia virou pública")
		}
	})

	t.Run("no restriction reads as nil", func(t *testing.T) {
		fx, act, hiddenReact, plainReact, tn := setup(t)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			ActionHiddenFrom: appmatch.HiddenFrom{},
			ReactionHiddenFrom: map[uuid.UUID]appmatch.HiddenFrom{
				hiddenReact.GetID(): {}, plainReact.GetID(): nil,
			},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
		if err != nil {
			t.Fatalf("FindMatchHistory: %v", err)
		}
		turn := scenes[0].Rounds[0].Turns[0]
		if turn.ActionHiddenFrom != nil || turn.ReactionHiddenFrom != nil {
			t.Fatalf("hidden from = %v / %v, want nil", turn.ActionHiddenFrom, turn.ReactionHiddenFrom)
		}
	})

	t.Run("unknown viewer rolls back the entire turn", func(t *testing.T) {
		fx, act, _, _, tn := setup(t)
		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			ActionHiddenFrom: appmatch.HiddenFrom{fx.attackerSheet: {Effect: uuid.New(), PerceivedBy: []uuid.UUID{uuid.New()}}},
		})
		if err == nil {
			t.Fatal("aceitou leitor inexistente")
		}
		if scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID); err != nil || len(scenes) != 0 {
			t.Fatalf("turno parcial: %+v, %v", scenes, err)
		}
	})
}

// TestPersistTurnClose_OpeningTimes (Task 15b): turns.created_at é a abertura real do turno
// (sem ela, como antes, o fechamento); actions.opened_at é a abertura da linha — a da action é
// a do turno, a da reação a dela, NULL na que nunca abriu. O histórico os lê de volta.
func TestPersistTurnClose_OpeningTimes(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	t0 := time.Date(2026, 11, 19, 10, 0, 0, 123456000, time.UTC)

	t.Run("stored and served", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		mk := func() *action.Action {
			r := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil)
			r.ReactionKind = action.ReactDodge
			return r
		}
		opened, never := mk(), mk()
		tn := turnentity.NewTurn(*act)
		tn.SetOpenedAt(t0)
		tn.AddReaction(opened)
		tn.AddReaction(never)
		tn.OpenReactionAt(opened.GetID(), t0.Add(time.Second))
		tn.Close(t0.Add(5 * time.Second))
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		var created time.Time
		if err := pool.QueryRow(ctx, `SELECT created_at FROM turns WHERE uuid = $1`, tn.GetID()).Scan(&created); err != nil {
			t.Fatal(err)
		}
		if !created.Equal(t0) {
			t.Fatalf("turns.created_at = %v, want the opening %v", created, t0)
		}
		readOpened := func(id uuid.UUID) *time.Time {
			var at *time.Time
			if err := pool.QueryRow(ctx, `SELECT opened_at FROM actions WHERE uuid = $1`, id).Scan(&at); err != nil {
				t.Fatal(err)
			}
			return at
		}
		if at := readOpened(act.GetID()); at == nil || !at.Equal(t0) {
			t.Fatalf("action opened_at = %v, want %v", at, t0)
		}
		if at := readOpened(opened.GetID()); at == nil || !at.Equal(t0.Add(time.Second)) {
			t.Fatalf("reaction opened_at = %v, want %v", at, t0.Add(time.Second))
		}
		if at := readOpened(never.GetID()); at != nil {
			t.Fatalf("never-opened reaction opened_at = %v, want NULL", at)
		}
		scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
		if err != nil {
			t.Fatal(err)
		}
		turn := scenes[0].Rounds[0].Turns[0]
		if !turn.CreatedAt.Equal(t0) {
			t.Fatalf("history createdAt = %v, want %v", turn.CreatedAt, t0)
		}
		if len(turn.ReactionOpenedAt) != 1 || !turn.ReactionOpenedAt[opened.GetID()].Equal(t0.Add(time.Second)) {
			t.Fatalf("ReactionOpenedAt = %v, want only the opened reaction's", turn.ReactionOpenedAt)
		}
	})

	t.Run("a turn with no opening keeps the close as created_at", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(t0)
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		var created time.Time
		var openedAt *time.Time
		if err := pool.QueryRow(ctx, `SELECT t.created_at, a.opened_at FROM turns t JOIN actions a ON a.turn_uuid = t.uuid WHERE t.uuid = $1`,
			tn.GetID()).Scan(&created, &openedAt); err != nil {
			t.Fatal(err)
		}
		if !created.Equal(t0) || openedAt != nil {
			t.Fatalf("created_at/opened_at = %v/%v, want %v/NULL", created, openedAt, t0)
		}
	})
}

// skillTestBatch é um lote mínimo da partida, com um teste da ficha.
func skillTestBatch(matchID, masterID, sheet uuid.UUID, at time.Time) skilltest.Batch {
	b := skilltest.Batch{
		ID: uuid.New(), MatchID: matchID, MasterID: masterID, SceneID: uuid.New(), RoundID: uuid.New(),
		Display: skilltest.DisplayAfterRoll, CreatedAt: at, Version: 1,
	}
	b.Checks = []*skilltest.Check{{
		ID: uuid.New(), CharacterID: sheet, Origin: skilltest.Origin{Kind: skilltest.OriginRequest, BatchID: b.ID},
		Subject: skilltest.Subject{Skill: enum.Vitality}, Difficulty: skilltest.Difficulty{Value: 15},
		Producer: skilltest.ProducerSystem, State: skilltest.StateAwaiting,
	}}
	return b
}

// TestPersistTurnCloseWritesTheSkillTestsWithTheTurn: os lotes de testes que mudaram com o turno
// aberto vão na transação do fechamento — se o lote falha, o turno também não fica.
func TestPersistTurnCloseWritesTheSkillTestsWithTheTurn(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	countOf := func(t *testing.T, q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}

	t.Run("writes skill test batches in the transaction", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		b := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, time.Now().UTC().Truncate(time.Microsecond))

		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			SkillTests: []skilltest.Batch{b},
		}); err != nil {
			t.Fatalf("PersistTurnClose: %v", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 1 {
			t.Fatalf("turns rows = %d, want 1", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM skill_test_batches WHERE uuid = $1`, b.ID); n != 1 {
			t.Fatalf("batch rows = %d, want 1", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM skill_tests WHERE batch_uuid = $1`, b.ID); n != 1 {
			t.Fatalf("test rows = %d, want 1", n)
		}
	})

	t.Run("a batch the database refuses takes the turn back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := seedMatchAndSheets(t, pool)
		act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
		tn := turnentity.NewTurn(*act)
		tn.Close(time.Now())
		b := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, time.Now().UTC().Truncate(time.Microsecond))
		b.Checks[0].State = skilltest.State(strings.Repeat("x", 40)) // state > VARCHAR(16): o banco recusa

		err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
			SkillTests: []skilltest.Batch{b},
		})
		if err == nil {
			t.Fatal("PersistTurnClose succeeded with a batch the database refuses")
		}
		if !strings.Contains(err.Error(), "PersistTurnClose skill tests") {
			t.Fatalf("error = %q, want it wrapped as PersistTurnClose skill tests", err)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM turns WHERE uuid = $1`, tn.GetID()); n != 0 {
			t.Fatalf("turns rows = %d, want 0 after the rollback", n)
		}
		if n := countOf(t, `SELECT COUNT(*) FROM skill_test_batches`); n != 0 {
			t.Fatalf("batch rows = %d, want 0", n)
		}
	})
}

// TestPersistRoundCloseCarriesTheCharge: a cobrança do round disputado (E5) vai na transação do
// fim do round — o efeito e o evento (com tick_uuid), a linha do livro e o teste automático que
// mora nela.
func TestPersistRoundCloseCarriesTheCharge(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at, true, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound: %v", err)
	}
	rd.Close(at.Add(time.Second))
	next := roundentity.ReconstructRound(uuid.New(), enum.Race, at.Add(time.Second), true, false)

	e := statuseffect.Effect{
		ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at,
	}
	tick := uuid.New()
	ev := &statuseffect.Event{
		ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID,
		SceneID: sc.GetID(), RoundID: rd.GetID(), TickID: &tick,
		Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{},
		HappenedAt: e.AppliedAt,
	}
	ch := statustick.Charge{
		ID: tick, MatchID: fx.matchUUID, SceneID: sc.GetID(), RoundID: rd.GetID(), Cause: statustick.CauseRound,
		From: at, To: at.Add(time.Second), CreatedAt: at,
		Characters: []statustick.CharacterCharge{{CharacterID: fx.victimSheet, Losses: []statustick.Loss{{At: at.Add(time.Second), HP: 1}}}},
	}
	ck := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: tick},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll, NoDifficulty: true,
		Cause: skilltest.CauseRound, ResolvedAt: &at,
	}
	err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil,
		appmatch.RoundCloseWrites{
			StatusEffects: []statuseffect.Write{{Effect: e, Event: ev}},
			Automatic:     appmatch.AutomaticWrites{Charges: []statustick.Charge{ch}, Tests: []skilltest.Check{ck}},
		})
	if err != nil {
		t.Fatalf("PersistRoundClose: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_ticks WHERE uuid = $1`, tick).Scan(&n); err != nil || n != 1 {
		t.Fatalf("status_ticks rows = %d (%v), want 1", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM skill_tests WHERE uuid = $1 AND tick_uuid = $2`, ck.ID, tick).Scan(&n); err != nil || n != 1 {
		t.Fatalf("automatic skill test rows = %d (%v), want 1 in the tick", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_effect_events WHERE uuid = $1 AND tick_uuid = $2`, ev.ID, tick).Scan(&n); err != nil || n != 1 {
		t.Fatalf("status event rows with tick = %d (%v), want 1", n, err)
	}
	evs, err := pgstatuseffect.NewRepository(pool).ListEventsByMatch(ctx, fx.matchUUID)
	if err != nil || len(evs) != 1 || evs[0].Event.TickID == nil || *evs[0].Event.TickID != tick {
		t.Fatalf("ListEventsByMatch = %+v (%v), want the event with its tick", evs, err)
	}
}

// Fase 3, PR 2 (Task 8): o Save do relógio leva a cobrança de um salto (efeito, barras, livro,
// teste) e, num recuo, a devolução (refunded_at + a linha nova) na transação dele; a troca de cena
// leva a cobrança clock no CloseSceneAndRound, depois do par que a linha referencia.
func TestClockSaveAndSceneCloseCarryTheCharge(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	clocks := pgclock.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	at := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	real := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "Taverna", real)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Free, real, false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound: %v", err)
	}
	chargeOf := func(from, to time.Time, cause statustick.Cause) statustick.Charge {
		return statustick.Charge{
			ID: uuid.New(), MatchID: fx.matchUUID, SceneID: sc.GetID(), RoundID: rd.GetID(), Cause: cause,
			From: from, To: to, CreatedAt: real,
			Characters: []statustick.CharacterCharge{{CharacterID: fx.victimSheet, Losses: []statustick.Loss{{At: to, HP: 1}}}},
		}
	}
	countTicks := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	snapAt := func(story, mark time.Time) clock.Snapshot {
		return clock.Snapshot{StoryAt: &story, LimitAt: &at, LimitReason: clock.LimitStart, ChargedThrough: &mark}
	}

	jump := chargeOf(at, at.Add(5*time.Second), statustick.CauseClock)
	ck := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: jump.ID},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll, NoDifficulty: true,
		Cause: skilltest.CauseClock, ResolvedAt: &real,
	}
	if err := clocks.Save(ctx, fx.matchUUID, snapAt(at.Add(5*time.Second), at.Add(5*time.Second)), nil, appmatch.RoundCloseWrites{
		Automatic: appmatch.AutomaticWrites{Charges: []statustick.Charge{jump}, Tests: []skilltest.Check{ck}},
	}); err != nil {
		t.Fatalf("clock Save with a charge: %v", err)
	}
	if n := countTicks(`SELECT count(*) FROM status_ticks WHERE uuid = $1 AND cause = 'clock'`, jump.ID); n != 1 {
		t.Fatalf("jump rows = %d", n)
	}
	if n := countTicks(`SELECT count(*) FROM skill_tests WHERE uuid = $1 AND tick_uuid = $2`, ck.ID, jump.ID); n != 1 {
		t.Fatalf("automatic test rows = %d", n)
	}

	// O recuo devolvendo: a original fica devolvida e a parte até `to` vira linha nova, com o relógio.
	kept := chargeOf(at, at.Add(2*time.Second), statustick.CauseClock)
	if err := clocks.Save(ctx, fx.matchUUID, snapAt(at.Add(2*time.Second), at.Add(2*time.Second)), nil, appmatch.RoundCloseWrites{
		Automatic: appmatch.AutomaticWrites{Charges: []statustick.Charge{kept}, Refunded: []uuid.UUID{jump.ID}, RefundedAt: real},
	}); err != nil {
		t.Fatalf("clock Save with a refund: %v", err)
	}
	if n := countTicks(`SELECT count(*) FROM status_ticks WHERE uuid = $1 AND refunded_at IS NOT NULL`, jump.ID); n != 1 {
		t.Fatal("the refunded charge has no refunded_at")
	}
	snap, err := clocks.Load(ctx, fx.matchUUID)
	if err != nil || snap == nil || !snap.ChargedThrough.Equal(at.Add(2*time.Second)) {
		t.Fatalf("clock after the refund = %+v (%v), want the mark back at +2 s", snap, err)
	}

	// A troca de cena: a cobrança do trecho, depois do par fechado.
	scene := chargeOf(at.Add(2*time.Second), at.Add(20*time.Second), statustick.CauseClock)
	sc.Close(real.Add(time.Minute))
	rd.Close(real.Add(time.Minute))
	end := at.Add(20 * time.Second)
	clk := snapAt(end, end)
	if err := repo.CloseSceneAndRound(ctx, fx.matchUUID, appmatch.RoundEnd{Scene: sc, Round: rd}, &clk, appmatch.RoundCloseWrites{
		Automatic: appmatch.AutomaticWrites{Charges: []statustick.Charge{scene}},
	}); err != nil {
		t.Fatalf("CloseSceneAndRound with a charge: %v", err)
	}
	if n := countTicks(`SELECT count(*) FROM status_ticks WHERE uuid = $1 AND round_uuid = $2`, scene.ID, rd.GetID()); n != 1 {
		t.Fatalf("scene charge rows = %d", n)
	}
}

// TestHistoryReadsTheChargeBack: ida e volta da cobrança pelo GET /history de verdade (fase 3,
// PR 2, Task 9) — o que PersistRoundClose gravou (a linha do livro, o teste automático nela, o
// evento de status com tick_uuid) volta pelo GetMatchHistoryUC ligado aos gateways reais: o
// evento statusTick no round que fechou, com a Vida perdida e o teste, e o evento de status com
// o tickId nos eventos do round.
func TestHistoryReadsTheChargeBack(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "Arena", at)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Race, at, true, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound: %v", err)
	}
	rd.Close(at.Add(time.Second))
	next := roundentity.ReconstructRound(uuid.New(), enum.Race, at.Add(time.Second), true, false)

	// Dois jogadores da campanha: um é leitor do teste automático (granted_at = resolvedAt, como a
	// sala fixa), o outro não lê nada da cobrança (o personagem dela é um NPC).
	var campaign string
	if err := pool.QueryRow(ctx, `SELECT campaign_uuid::text FROM matches WHERE uuid = $1`, fx.matchUUID).Scan(&campaign); err != nil {
		t.Fatalf("campaign: %v", err)
	}
	reader := pgtest.InsertTestUser(t, pool, "tick-reader", "tick-reader@test.com", "pass")
	stranger := pgtest.InsertTestUser(t, pool, "tick-stranger", "tick-stranger@test.com", "pass")
	pgtest.InsertTestCharacterSheet(t, pool, &reader, nil, &campaign, "reader-pc")
	pgtest.InsertTestCharacterSheet(t, pool, &stranger, nil, &campaign, "stranger-pc")
	readerID, strangerID := uuid.MustParse(reader), uuid.MustParse(stranger)

	tick := uuid.New()
	charged := at.Add(time.Second)
	listing := statuseffect.Audience{Everyone: true}
	e := statuseffect.Effect{
		ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindStunned,
		Params: statuseffect.Params{Points: 2}, Audience: &listing, AppliedAt: at, UpdatedAt: charged,
	}
	ev := &statuseffect.Event{
		ID: uuid.New(), Change: statuseffect.ChangeEdited, MatchID: fx.matchUUID,
		SceneID: sc.GetID(), RoundID: rd.GetID(), TickID: &tick,
		Listing: listing, Views: map[uuid.UUID]masteraction.View{}, HappenedAt: charged,
	}
	ch := statustick.Charge{
		ID: tick, MatchID: fx.matchUUID, SceneID: sc.GetID(), RoundID: rd.GetID(), Cause: statustick.CauseRound,
		From: at, To: at.Add(time.Second), CreatedAt: charged,
		Characters: []statustick.CharacterCharge{{CharacterID: fx.victimSheet, Losses: []statustick.Loss{{At: at.Add(time.Second), HP: 3}}}},
	}
	ck := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: tick},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll, NoDifficulty: true,
		Cause: skilltest.CauseRound, Against: &e.ID, Leftover: 4, ResolvedAt: &charged,
		Outcome: &service.RollOutcome{Total: 6, Dice: []int{2, 4}, Rolled: []int{2, 4}, DiceTotal: 6},
		Viewers: []skilltest.Viewer{{PlayerID: readerID, GrantedAt: charged}},
	}
	if err := repo.PersistRoundClose(ctx, fx.matchUUID, []appmatch.RoundEnd{{Scene: sc, Round: rd}}, sc, next, nil,
		appmatch.RoundCloseWrites{
			StatusEffects: []statuseffect.Write{{Effect: e, Event: ev}},
			Automatic:     appmatch.AutomaticWrites{Charges: []statustick.Charge{ch}, Tests: []skilltest.Check{ck}},
		}); err != nil {
		t.Fatalf("PersistRoundClose: %v", err)
	}

	statusRepo := pgstatuseffect.NewRepository(pool)
	skillRepo := pgskilltest.NewRepository(pool)
	uc := appmatch.NewGetMatchHistoryUC(
		matchPg.NewRepository(pool), repo, sheetPg.NewRepository(pool), nil, nil, nil,
	).WithStatusEffectEvents(statusRepo).WithStatusEffectReveals(statusRepo).
		WithSkillTests(skillRepo).WithChains(skillRepo).
		WithStatusTicks(pgstatustick.NewRepository(pool)).WithAutomaticTests(skillRepo)
	res, err := uc.Get(ctx, fx.matchUUID, fx.masterUUID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	var closed *appmatch.HistoryRound
	for i := range res.Scenes {
		for j := range res.Scenes[i].Rounds {
			if res.Scenes[i].Rounds[j].UUID == rd.GetID() {
				closed = &res.Scenes[i].Rounds[j]
			}
		}
	}
	if closed == nil {
		t.Fatal("the closed round is not in the history")
	}
	var gotTick *appmatch.HistoryStatusTick
	var gotEvent *appmatch.HistoryStatusEffect
	for _, he := range closed.Events {
		switch he.Kind {
		case appmatch.HistoryEventStatusTick:
			gotTick = he.StatusTick
		case appmatch.HistoryEventStatusEffect:
			gotEvent = he.StatusEffect
		}
	}
	if gotTick == nil || gotTick.ID != tick || gotTick.Cause != statustick.CauseRound || gotTick.RefundedAt != nil ||
		!gotTick.From.Equal(at) || !gotTick.To.Equal(at.Add(time.Second)) {
		t.Fatalf("statusTick = %+v", gotTick)
	}
	if len(gotTick.Characters) != 1 || gotTick.Characters[0] != (appmatch.HistoryTickCharacter{CharacterID: fx.victimSheet, HPLost: 3}) {
		t.Fatalf("tick characters = %+v", gotTick.Characters)
	}
	if len(gotTick.Tests) != 1 || !gotTick.Tests[0].Master {
		t.Fatalf("tick tests = %+v", gotTick.Tests)
	}
	got := gotTick.Tests[0].Check
	if got.ID != ck.ID || got.Cause != skilltest.CauseRound || got.Leftover != 4 || got.Against == nil || *got.Against != e.ID ||
		got.Origin.TickID != tick || got.Outcome == nil || got.Outcome.Total != 6 {
		t.Fatalf("tick test = %+v", got)
	}
	if gotEvent == nil || gotEvent.TickID == nil || *gotEvent.TickID != tick {
		t.Fatalf("status event = %+v, want it with the tickId in the round's events", gotEvent)
	}

	// O lado do jogador: o leitor gravado recebe a cobrança só com o teste (o NPC não é dele),
	// cortado por ViewFor; quem não lê nada não recebe o evento.
	tickFor := func(player uuid.UUID) *appmatch.HistoryStatusTick {
		t.Helper()
		res, err := uc.Get(ctx, fx.matchUUID, player)
		if err != nil {
			t.Fatalf("Get as %s: %v", player, err)
		}
		for _, sc := range res.Scenes {
			for _, ro := range sc.Rounds {
				for _, he := range ro.Events {
					if he.Kind == appmatch.HistoryEventStatusTick {
						return he.StatusTick
					}
				}
			}
		}
		return nil
	}
	pt := tickFor(readerID)
	if pt == nil || pt.ID != tick || len(pt.Characters) != 0 || len(pt.Tests) != 1 {
		t.Fatalf("reader's statusTick = %+v, want the tick with the test only", pt)
	}
	if v := pt.Tests[0]; v.Master || v.View.ID != ck.ID || v.View.Total == nil || *v.View.Total != 6 {
		t.Fatalf("reader's test = %+v, want the afterRoll cut", v)
	}
	if st := tickFor(strangerID); st != nil {
		t.Fatalf("stranger's statusTick = %+v, want none", st)
	}
}

func TestPhase4HistoryReturnedDamage(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	repo := roundrepo.NewRepository(pool)
	fx := seedMatchAndSheets(t, pool)
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	tn.Close(time.Now())
	defense := service.RollOutcome{SkillName: "Defense", SkillValue: 10, Dice: []int{5, 7}, Rolled: []int{5, 7}, DiceTotal: 12, Total: 22}
	res := &service.TurnResolution{
		IsSettled: true,
		CharacterResults: []service.CharacterResult{{
			TargetID: fx.victimSheet, RawDamage: 20, Defended: true, DefenseApplied: 50,
			Returned: &service.ReturnedDamage{Raw: 30, Defense: defense, Final: 8},
		}},
		Return: &service.ReturnResult{ActorID: fx.attackerSheet, Final: 8, Stun: &service.StunOutcome{FinalDamage: 8, Points: 2, Failed: true}},
	}
	at := time.Now().Truncate(time.Microsecond)
	check := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.attackerSheet,
		Origin:  skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: uuid.New()},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll,
		Cause: skilltest.CauseHit, ResolvedAt: &at, Difficulty: skilltest.Difficulty{Value: 8},
		Outcome: &service.RollOutcome{Total: 6},
	}
	data := appmatch.TurnCloseData{
		MatchUUID: fx.matchUUID, Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, Resolution: res,
		Automatic: appmatch.AutomaticWrites{Tests: []skilltest.Check{check}},
	}
	// A referência à ação inexistente força o rollback depois de gravar a resolução.
	if err := repo.PersistTurnClose(ctx, data); err == nil {
		t.Fatal("accepted a return test for a missing action")
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM turns WHERE uuid = $1)`, tn.GetID()).Scan(&exists); err != nil || exists {
		t.Fatalf("turn persisted after rollback: %t (%v)", exists, err)
	}
	data.Automatic.Tests[0].Origin.ActionID = act.GetID()
	if err := repo.PersistTurnClose(ctx, data); err != nil {
		t.Fatal(err)
	}
	checks, err := pgskilltest.NewRepository(pool).ListAutomaticForMatch(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || checks[0].Origin.ActionID != act.GetID() || checks[0].CharacterID != fx.attackerSheet || checks[0].Cause != skilltest.CauseHit || checks[0].Difficulty.Value != 8 {
		t.Fatalf("lost return test: %+v", checks)
	}
	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	got := scenes[0].Rounds[0].Turns[0].Resolution
	if got == nil || got.Return == nil || got.Return.ActorID != fx.attackerSheet || got.Return.Final != 8 || got.Return.Stun != nil {
		t.Fatalf("expected return without duplicate stun, got %+v", got)
	}
	if len(got.CharacterResults) != 1 || !reflect.DeepEqual(got.CharacterResults[0].Returned, res.CharacterResults[0].Returned) {
		t.Fatalf("lost return defense: %+v", got.CharacterResults)
	}
}

func TestPhase4GrabHistory(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	act.Attack.Grab = "targeted"
	tn := turnentity.NewTurn(*act)
	reaction := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil)
	reaction.ReactionKind = action.ReactDodge
	reaction.GrabResistance = "Sneak"
	tn.AddReaction(reaction)
	at := time.Now().UTC().Truncate(time.Microsecond)
	tn.Close(at)
	grab := &service.GrabOutcome{
		Contact: true, Held: true, ApplyRestraint: true, ResistanceSkill: "Sneak",
		Grab:       service.RollOutcome{SkillName: "Grab", Dice: []int{8, 7}, Total: 30},
		Resistance: service.RollOutcome{SkillName: "Sneak", Dice: []int{4, 6}, Total: 18},
		Defense:    service.RollOutcome{SkillName: "Defense", Passive: true, Total: 7},
	}
	res := &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{{TargetID: fx.victimSheet, Grab: grab, EffectiveDamage: 5}}}
	effect := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindRestrained, AppliedAt: at, UpdatedAt: at, Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &fx.attackerSheet}}
	turnID, actionID := tn.GetID(), act.GetID()
	ev := &statuseffect.Event{ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID, SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(), TurnID: &turnID, ActionID: &actionID, Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{}, HappenedAt: at}
	data := appmatch.TurnCloseData{Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID, Resolution: res, StatusEffects: []statuseffect.Write{{Effect: effect, Event: ev}}}
	// Um tipo acima de VARCHAR(32) força o rollback depois de gravar a disputa.
	data.StatusEffects[0].Effect.Kind = statuseffect.Kind(strings.Repeat("x", 40))
	if err := repo.PersistTurnClose(ctx, data); err == nil {
		t.Fatal("accepted an invalid status kind")
	}
	data.StatusEffects[0].Effect = effect
	if err := repo.PersistTurnClose(ctx, data); err != nil {
		t.Fatal(err)
	}
	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	turn := scenes[0].Rounds[0].Turns[0]
	if turn.Action.Attack.Grab != "targeted" || len(turn.Reactions) != 1 || turn.Reactions[0].GrabResistance != "Sneak" || !reflect.DeepEqual(turn.Resolution.CharacterResults[0].Grab, grab) {
		t.Fatalf("lost grab: %+v %+v", turn.Reactions, turn.Resolution)
	}
	statuses := pgstatuseffect.NewRepository(pool)
	effects, err := statuses.ListBySheets(ctx, []uuid.UUID{fx.victimSheet})
	if err != nil {
		t.Fatal(err)
	}
	if list := effects[fx.victimSheet]; len(list) != 1 || list[0].Params.HolderID == nil || *list[0].Params.HolderID != fx.attackerSheet {
		t.Fatalf("lost holder: %+v", list)
	}
	events, err := statuses.ListEventsByMatch(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || !events[0].AnchorStored || events[0].Event.ActionID == nil || *events[0].Event.ActionID != actionID {
		t.Fatalf("lost grab event: %+v", events)
	}
}

func TestReleaseHoldHistory(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	statuses := pgstatuseffect.NewRepository(pool)
	at := time.Now().UTC().Truncate(time.Microsecond)
	effect := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindRestrained, AppliedAt: at, UpdatedAt: at, Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &fx.attackerSheet}}
	if err := statuses.Write(ctx, []statuseffect.Write{{Effect: effect}}, nil); err != nil {
		t.Fatal(err)
	}
	act := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	act.ReleaseEffectID = &effect.ID
	tn := turnentity.NewTurn(*act)
	tn.Close(at)
	turnID, actionID := tn.GetID(), act.GetID()
	ev := &statuseffect.Event{ID: uuid.New(), Change: statuseffect.ChangeRemoved, MatchID: fx.matchUUID, SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(), TurnID: &turnID, ActionID: &actionID, Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{}, HappenedAt: at}
	data := appmatch.TurnCloseData{Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID, StatusEffects: []statuseffect.Write{{Delete: true, Effect: effect, Event: ev}}}
	// Um tipo acima de VARCHAR(32) força o rollback depois da remoção.
	bad := effect
	bad.ID = uuid.New()
	bad.Kind = statuseffect.Kind(strings.Repeat("x", 40))
	data.StatusEffects = append(data.StatusEffects, statuseffect.Write{Effect: bad})
	if err := repo.PersistTurnClose(ctx, data); err == nil {
		t.Fatal("accepted an invalid status kind")
	}
	checkCount := func(want int) {
		t.Helper()
		m, err := statuses.ListBySheets(ctx, []uuid.UUID{fx.victimSheet})
		if err != nil || len(m[fx.victimSheet]) != want {
			t.Fatalf("remaining restraints: %v, %v", m, err)
		}
	}
	checkCount(1)
	data.StatusEffects = data.StatusEffects[:1]
	if err := repo.PersistTurnClose(ctx, data); err != nil {
		t.Fatal(err)
	}
	checkCount(0)
	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	got := scenes[0].Rounds[0].Turns[0].Action
	if got.ReleaseEffectID == nil || *got.ReleaseEffectID != effect.ID || got.TypeName() != "release" {
		t.Fatalf("lost release: %+v", got)
	}
	events, err := statuses.ListEventsByMatch(ctx, fx.matchUUID)
	if err != nil || len(events) != 1 || events[0].Event.Change != statuseffect.ChangeRemoved || events[0].Event.ActionID == nil || *events[0].Event.ActionID != actionID {
		t.Fatalf("release events: %+v, %v", events, err)
	}
}

func TestFindActiveSessionRestoresOnlyCurrentRoundHoldTies(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	write := func(next *roundentity.Round, ties ...turnentity.HoldTie) {
		t.Helper()
		at := time.Now().UTC().Truncate(time.Microsecond)
		act := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		tn := turnentity.NewTurn(*act)
		for _, tie := range ties {
			tn.AddHoldTie(tie)
		}
		tn.Close(at)
		if next != nil {
			fx.round.Close(at)
		}
		if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID, NextRound: next}); err != nil {
			t.Fatal(err)
		}
		if next != nil {
			fx.round = next
		}
	}
	tie := func() turnentity.HoldTie { return turnentity.HoldTie{EffectID: uuid.New(), HolderID: fx.victimSheet} }
	fx.round = roundentity.NewRound(enum.Race)
	write(roundentity.NewRound(enum.Race), tie())
	a, b, c := tie(), tie(), tie()
	write(nil, a, b)
	write(nil)
	write(nil, c)
	data, err := repo.FindActiveSession(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	if data == nil || len(data.TiedHolds) != 3 || !slices.Contains(data.TiedHolds, a) || !slices.Contains(data.TiedHolds, b) || !slices.Contains(data.TiedHolds, c) {
		t.Fatalf("restored wrong ties: %+v", data)
	}
	// A batalha acaba e outra começa no mesmo round: a trava não volta com o servidor.
	for _, mode := range []enum.RoundMode{enum.Free, enum.Race} {
		again := roundentity.ReconstructRound(fx.round.GetID(), mode, fx.round.GetCreatedAt(), false, false)
		if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, fx.scene, again); err != nil {
			t.Fatal(err)
		}
	}
	if data, err = repo.FindActiveSession(ctx, fx.matchUUID); err != nil || data == nil || len(data.TiedHolds) != 0 {
		t.Fatalf("the ended battle still locks after a restart: %+v, %v", data, err)
	}
}

func TestFindMatchHistoryKeepsRepelBalance(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	for _, tc := range []struct {
		name   string
		ladder service.LadderOutcome
		amount int
	}{
		{"success with penalty", service.LadderOutcome{Rung: service.RungSuccess, Margin: 2}, -1},
		{"parry with bonus", service.LadderOutcome{Rung: service.RungNearMiss, Margin: -3, Difference: 3}, 2},
		{"legacy great success", service.LadderOutcome{Rung: service.RungGreatSuccess, Margin: 12, Difference: 12}, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			fx := seedMatchAndSheets(t, pool)
			act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
			tn := turnentity.NewTurn(*act)
			rep := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
			rep.ReactionKind = action.ReactRepel
			rep.Repel = &action.Repel{RollCheck: action.RollCheck{SkillName: enum.Repel.String()}}
			tn.AddReaction(rep)
			tn.Close(time.Now())
			scope := match.ScopeAnyone()
			if tc.amount > 0 {
				scope = match.ScopeOnly(fx.attackerSheet)
			}
			payout := match.Modifier{Amount: tc.amount, Applies: match.DimActionSpeed, Source: match.SourceSystem, Against: scope, ExpiresAt: match.LifetimeNextOwnAct}
			res := &service.TurnResolution{IsSettled: true, CharacterResults: []service.CharacterResult{{
				TargetID: fx.victimSheet, ReactionID: rep.GetID(), ReactionKind: string(action.ReactRepel), Avoided: true,
				Ladder: tc.ladder, Payouts: []match.Modifier{payout},
			}}}
			if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
				Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID, Resolution: res,
			}); err != nil {
				t.Fatal(err)
			}
			scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
			if err != nil {
				t.Fatal(err)
			}
			got := scenes[0].Rounds[0].Turns[0].Resolution
			if got == nil || len(got.CharacterResults) != 1 {
				t.Fatalf("resolução perdida: %+v", got)
			}
			cr := got.CharacterResults[0]
			if cr.Ladder != tc.ladder || len(cr.Payouts) != 1 || cr.Payouts[0] != payout {
				t.Fatalf("resultado alterado: %+v", cr)
			}
		})
	}
}

func TestCounterattackRoundTrip(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	root := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	strike := buildAttackAction(t, fx.victimSheet, fx.attackerSheet)
	strike.ReactionKind, strike.ReactToID = action.ReactCounterattack, root.GetID()
	answer := action.NewAction(fx.attackerSheet, nil, strike.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	answer.ReactionKind = action.ReactEscape
	tn := turnentity.NewTurn(*root)
	tn.AddReaction(answer)
	tn.AddReaction(strike)
	at := time.Now().Truncate(time.Microsecond)
	tn.Close(at)
	res := &service.TurnResolution{IsSettled: true, Counterattacks: []service.CounterattackResult{{
		ActionID: strike.GetID(), ActorID: fx.victimSheet, Return: &service.ReturnResult{ActorID: fx.victimSheet, Final: 2},
		Result: service.CharacterResult{
			ReactionID: answer.GetID(), ReactionKind: "escape", TargetID: fx.attackerSheet,
			Hit: service.RollOutcome{Total: 42}, Escape: &service.EscapeResult{Landing: &[3]int{3, 4}},
		},
	}}}
	check := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet,
		Origin:  skilltest.Origin{Kind: skilltest.OriginAutomatic, ActionID: strike.GetID()},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll,
		Cause: skilltest.CauseHit, ResolvedAt: &at, Difficulty: skilltest.Difficulty{Value: 2},
		Outcome: &service.RollOutcome{Total: 6},
	}
	views := map[uuid.UUID]map[uuid.UUID]masteraction.View{fx.attackerSheet: {fx.masterUUID: masteraction.ViewFull}}
	data := appmatch.TurnCloseData{
		Scene: fx.scene, Round: fx.round, Turn: tn, Action: root, MatchUUID: fx.matchUUID,
		Resolution: res, LandingViews: views, Automatic: appmatch.AutomaticWrites{Tests: []skilltest.Check{check}},
	}
	if err := repo.PersistTurnClose(ctx, data); err != nil {
		t.Fatal(err)
	}
	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	got := scenes[0].Rounds[0].Turns[0]
	if len(got.Reactions) != 2 || got.Reactions[0].GetID() != strike.GetID() || got.Reactions[1].ReactToID != strike.GetID() ||
		!reflect.DeepEqual(got.Resolution.Counterattacks, res.Counterattacks) || !reflect.DeepEqual(got.LandingViews, views) {
		t.Fatalf("history %+v, landing %+v, reactions %+v", got.Resolution, got.LandingViews, got.Reactions)
	}
	// A Tenacidade do retorno referencia a reação no banco. Verificar o fio
	// final pelo handler real, inclusive o vínculo da resposta.
	uc := appmatch.NewGetMatchHistoryUC(matchPg.NewRepository(pool), repo, sheetPg.NewRepository(pool), nil, nil, nil).
		WithAutomaticTests(pgskilltest.NewRepository(pool))
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	resp := api.GetCtx(context.WithValue(ctx, auth.UserIDKey, fx.masterUUID), "/matches/"+fx.matchUUID.String()+"/history")
	var body apiMatch.GetMatchHistoryResponseBody
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &body) != nil {
		t.Fatalf("response %d %s", resp.Code, resp.Body.String())
	}
	turn := body.Scenes[0].Rounds[0].Turns[0]
	back := turn.Resolution.Counterattacks[0].Return
	if back == nil || back.Stun == nil || back.Stun.FinalDamage != 2 || back.Stun.Outcome == nil ||
		turn.Reactions[1].ReactToID == nil || *turn.Reactions[1].ReactToID != strike.GetID() {
		t.Fatalf("lost counterattack return %s", resp.Body.String())
	}
}

func TestFeintAudience(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	repo := roundrepo.NewRepository(pool)
	root := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	root.Speed.RollCheck = action.RollCheck{SkillName: "Feint", Result: 14}
	root.Feint = &root.Speed.RollCheck
	tn := turnentity.NewTurn(*root)
	at := time.Now().Truncate(time.Microsecond)
	tn.Close(at)
	res := service.TurnResolver{}.Resolve(service.ResolveInput{Turn: tn})
	check := &skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet, Origin: skilltest.Origin{Kind: skilltest.OriginFeint, ActionID: root.GetID()},
		Subject: skilltest.Subject{Skill: enum.Hearing}, Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
		Display: skilltest.DisplaySecret, ResolvedAt: &at, Difficulty: skilltest.Difficulty{Value: 14}, Outcome: &service.RollOutcome{Total: 26},
	}
	data := appmatch.TurnCloseData{Scene: fx.scene, Round: fx.round, Turn: tn, Action: root, MatchUUID: fx.matchUUID, Resolution: res,
		Chains: []skilltest.Chain{{ActionID: root.GetID(), ActorID: fx.attackerSheet, Origin: skilltest.OriginAction, FeintChecks: []*skilltest.Check{check}}},
	}
	if err := repo.PersistTurnClose(ctx, data); err != nil {
		t.Fatal(err)
	}
	uc := appmatch.NewGetMatchHistoryUC(matchPg.NewRepository(pool), repo, sheetPg.NewRepository(pool), nil, nil, nil).WithChains(pgskilltest.NewRepository(pool))
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	resp := api.GetCtx(context.WithValue(ctx, auth.UserIDKey, fx.masterUUID), "/matches/"+fx.matchUUID.String()+"/history")
	var body apiMatch.GetMatchHistoryResponseBody
	if resp.Code != 200 || json.Unmarshal(resp.Body.Bytes(), &body) != nil {
		t.Fatal(resp.Body.String())
	}
	got := body.Scenes[0].Rounds[0].Turns[0]
	if got.Action.Feint == nil || got.Action.Chain == nil || len(got.Action.Chain.FeintChecks) != 1 {
		t.Fatal(resp.Body.String())
	}
	ck := got.Action.Chain.FeintChecks[0]
	if ck.ID != check.ID || ck.Margin == nil || *ck.Margin != 12 || !strings.Contains(resp.Body.String(), `"feintActionId":"`+root.GetID().String()+`"`) || strings.Contains(resp.Body.String(), "feintGuards") {
		t.Error(resp.Body.String())
	}
}

func TestRevealCompactsOnlyCoveredSubjects(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprintf("late write %t", late), func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			fx := seedMatchAndSheets(t, pool)
			reader := uuid.MustParse(pgtest.InsertTestUser(t, pool, "reader", "reader@test.com", "pass"))
			hid, other := uuid.New(), uuid.New()
			at := time.Now().UTC().Truncate(time.Microsecond)
			act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
			react := action.NewAction(fx.victimSheet, nil, act.GetID(), nil, action.ActionSpeed{}, nil, nil, nil, nil, &action.Dodge{}, nil, nil)
			react.ReactionKind = action.ReactDodge
			tn := turnentity.NewTurn(*act)
			tn.SetOpenedAt(at)
			tn.AddReaction(react)
			tn.Close(at.Add(2 * time.Second))
			reveal := func() {
				t.Helper()
				if err := pgstatuseffect.NewRepository(pool).InsertReveal(ctx, fx.matchUUID, hid, at); err != nil {
					t.Fatal(err)
				}
			}
			if late {
				reveal()
			}
			repo := roundrepo.NewRepository(pool)
			if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{
				Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID,
				ActionHiddenFrom: appmatch.HiddenFrom{
					fx.attackerSheet: {Effect: hid, PerceivedBy: []uuid.UUID{reader}},
					fx.victimSheet:   {Effect: other, PerceivedBy: []uuid.UUID{reader}, TargetedAt: at.Add(time.Second)},
				},
				ReactionHiddenFrom: map[uuid.UUID]appmatch.HiddenFrom{react.GetID(): {fx.victimSheet: {Effect: hid, PerceivedBy: []uuid.UUID{reader}}}},
			}); err != nil {
				t.Fatal(err)
			}
			if !late {
				reveal()
			}
			check := func() {
				t.Helper()
				var n, public, readers int
				if err := pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE c.revealed AND c.effect_uuid=$1 AND c.effective_at=$2),count(v.player_uuid)
					FROM action_concealments c LEFT JOIN action_viewers v USING(action_uuid,character_uuid)
					WHERE c.match_uuid=$3`, hid, at, fx.matchUUID).Scan(&n, &public, &readers); err != nil || n != 3 || public != 1 || readers != 2 {
					t.Fatalf("proteções=%d públicas=%d leitores=%d, %v", n, public, readers, err)
				}
				scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
				if err != nil {
					t.Fatal(err)
				}
				turn := scenes[0].Rounds[0].Turns[0]
				if turn.ActionHiddenFrom.Conceals(fx.attackerSheet, uuid.New(), at, nil) || !turn.ActionHiddenFrom[fx.victimSheet].TargetedAt.Equal(at.Add(time.Second)) || !turn.ReactionHiddenFrom[react.GetID()].Conceals(fx.victimSheet, uuid.New(), at, nil) {
					t.Fatalf("corte por personagem falhou %+v", turn)
				}
			}
			check()
			reveal()
			check()
		})
	}
}

func TestActionVisibilityMigration(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	t.Cleanup(func() { pgtest.MigrateTo(t, math.MaxInt64) })
	fx := seedMatchAndSheets(t, pool)
	reader := uuid.MustParse(pgtest.InsertTestUser(t, pool, "witness", "witness@test.com", "pass"))
	other := uuid.MustParse(pgtest.InsertTestUser(t, pool, "excluded", "excluded@test.com", "pass"))
	act := buildAttackAction(t, fx.attackerSheet, fx.victimSheet)
	tn := turnentity.NewTurn(*act)
	at := time.Now().UTC().Truncate(time.Microsecond)
	tn.SetOpenedAt(at)
	tn.Close(at.Add(2 * time.Second))
	repo := roundrepo.NewRepository(pool)
	if err := repo.PersistTurnClose(ctx, appmatch.TurnCloseData{MatchUUID: fx.matchUUID, Scene: fx.scene, Round: fx.round, Action: act, Turn: tn}); err != nil {
		t.Fatal(err)
	}
	pgtest.MigrateTo(t, 20261223000004)
	late := at.Add(time.Second)
	hid, another := uuid.New(), uuid.New()
	raw := fmt.Sprintf(`{"%s":{"effect":"%s","perceivedBy":[]},"%s":{"effect":"%s","perceivedBy":["%s"],"targetedAt":"%s"}}`, fx.attackerSheet, hid, fx.victimSheet, another, reader, late.Format(time.RFC3339Nano))
	if _, err := pool.Exec(ctx, `UPDATE actions SET hidden_from=$1, move_views=jsonb_build_object($2::text,'left') WHERE uuid=$3`, raw, reader.String(), act.GetID()); err != nil {
		t.Fatal(err)
	}
	resolution := fmt.Sprintf(`{"characters":[{"targetId":"%s","escape":{"landing":[1,2,0],"landingViews":{"%s":"full"}}}],"counterattacks":[{"result":{"targetId":"%s","escape":{"escaped":true,"landingViews":{"%s":"full"}}}}]}`, fx.victimSheet, other, fx.attackerSheet, reader)
	if _, err := pool.Exec(ctx, `UPDATE turns SET resolution=$1 WHERE uuid=$2`, resolution, tn.GetID()); err != nil {
		t.Fatal(err)
	}
	pgtest.MigrateTo(t, math.MaxInt64)
	scenes, err := repo.FindMatchHistory(ctx, fx.matchUUID)
	if err != nil {
		t.Fatal(err)
	}
	got := scenes[0].Rounds[0].Turns[0]
	if !got.ActionHiddenFrom.Conceals(fx.attackerSheet, reader, at, nil) || got.ActionHiddenFrom.Conceals(fx.victimSheet, reader, at, nil) || !got.ActionHiddenFrom.Conceals(fx.victimSheet, other, at, nil) || !got.ActionHiddenFrom.Conceals(fx.victimSheet, uuid.New(), at, nil) || !got.ActionHiddenFrom[fx.victimSheet].TargetedAt.Equal(late) {
		t.Fatalf("restrições %+v", got.ActionHiddenFrom)
	}
	if got.MoveViews[reader] != masteraction.ViewLeft || got.LandingViews[fx.victimSheet][other] != masteraction.ViewFull || got.LandingViews[fx.attackerSheet][reader] != masteraction.ViewFull {
		t.Fatalf("vereditos %+v %+v", got.MoveViews, got.LandingViews)
	}
	var grants int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM action_viewers WHERE player_uuid=$1 AND granted_at=$2`, reader, late).Scan(&grants); err != nil || grants != 1 {
		t.Fatalf("instante do alvo: %d, %v", grants, err)
	}
	pgtest.MigrateTo(t, 20261223000004)
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT resolution=$1::jsonb FROM turns WHERE uuid=$2`, resolution, tn.GetID()).Scan(&ok); err != nil || !ok {
		t.Fatalf("pousos após a volta: %t, %v", ok, err)
	}
}

func TestHistoryKeepsSearchPublicAndStealthPrivate(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	pgtest.TruncateAll(t, pool)
	fx := seedMatchAndSheets(t, pool)
	owner := pgtest.InsertTestUser(t, pool, "owner", "owner@test.com", "pass")
	var campaign string
	if err := pool.QueryRow(ctx, "UPDATE matches SET is_public=true WHERE uuid=$1 RETURNING campaign_uuid::text", fx.matchUUID).Scan(&campaign); err != nil {
		t.Fatal(err)
	}
	sheet := pgtest.InsertTestCharacterSheet(t, pool, &owner, nil, &campaign, "explorer")
	at := time.Now().UTC().Truncate(time.Microsecond)
	pgtest.InsertTestMatchParticipant(t, pool, fx.matchUUID.String(), sheet, at)
	repo := roundrepo.NewRepository(pool)
	hidden, reader := uuid.New(), uuid.New()
	for i := range 3 {
		act := action.NewAction(uuid.MustParse(sheet), nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		switch i {
		case 0:
			act.Stealth = true
		case 1:
			act.Search = enum.Hearing.String()
		}
		tn := turnentity.NewTurn(*act)
		at = at.Add(time.Second)
		tn.SetOpenedAt(at)
		tn.Close(at.Add(time.Millisecond))
		data := appmatch.TurnCloseData{Scene: fx.scene, Round: fx.round, Turn: tn, Action: act, MatchUUID: fx.matchUUID}
		if i < 2 {
			data.ActionHiddenFrom = appmatch.HiddenFrom{act.GetActorID(): {Effect: hidden}}
		}
		if err := repo.PersistTurnClose(ctx, data); err != nil {
			t.Fatal(err)
		}
	}
	uc := appmatch.NewGetMatchHistoryUC(matchPg.NewRepository(pool), repo, sheetPg.NewRepository(pool), nil, nil, nil)
	_, api := humatest.New(t)
	huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
	history := func(viewer uuid.UUID, private, visible bool) {
		t.Helper()
		resp := api.GetCtx(context.WithValue(ctx, auth.UserIDKey, viewer), "/matches/"+fx.matchUUID.String()+"/history")
		var body apiMatch.GetMatchHistoryResponseBody
		if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &body) != nil {
			t.Fatal(resp.Body.String())
		}
		turns := body.Scenes[0].Rounds[0].Turns
		if !visible {
			if len(turns) != 1 || strings.Contains(resp.Body.String(), `"search":`) || strings.Contains(resp.Body.String(), `"stealth":`) {
				t.Errorf("ações ocultas reveladas a terceiro: %s", resp.Body.String())
			}
			return
		}
		if len(turns) != 3 || turns[0].Action.Stealth != private || turns[1].Action.Search != enum.Hearing.String() ||
			strings.Count(resp.Body.String(), `"search":`) != 1 || strings.Contains(resp.Body.String(), `"stealth":`) != private || strings.Contains(resp.Body.String(), `"stealth":false`) {
			t.Errorf("intenções incorretas para %s: %s", viewer, resp.Body.String())
		}
	}
	history(fx.masterUUID, true, true)
	history(uuid.MustParse(owner), true, true)
	history(reader, false, false)
	if err := pgstatuseffect.NewRepository(pool).InsertReveal(ctx, fx.matchUUID, hidden, at); err != nil {
		t.Fatal(err)
	}
	history(reader, false, true)
}

// A barreira segura só o leitor, depois de consumir a árvore de turnos.
// A ordem das demais consultas pode mudar sem antecipar o fechamento.
type historyBarrier struct {
	once              sync.Once
	afterTree, resume chan struct{}
}

type historyTreeQueryKey struct{}

func (b *historyBarrier) TraceQueryStart(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	if strings.Contains(q.SQL, "FROM scenes") && strings.Contains(q.SQL, "JOIN turns") && strings.Contains(q.SQL, "JOIN actions") {
		return context.WithValue(ctx, historyTreeQueryKey{}, b)
	}
	return ctx
}

func (b *historyBarrier) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, q pgx.TraceQueryEndData) {
	if q.Err != nil || ctx.Value(historyTreeQueryKey{}) != b {
		return
	}
	b.once.Do(func() {
		close(b.afterTree)
		select {
		case <-b.resume:
		case <-ctx.Done():
		}
	})
}

func snapshotTurnClose(fx resolutionFixture, at time.Time, viewer uuid.UUID, seesMove bool) appmatch.TurnCloseData {
	act := action.NewAction(fx.attackerSheet, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, nil, nil, nil, nil, nil, nil)
	act.Search = enum.Hearing.String()
	turn := turnentity.NewTurn(*act)
	turn.SetOpenedAt(at)
	turn.Close(at.Add(time.Second))
	turnID := turn.GetID()
	move := masteraction.Record{
		UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: fx.scene.GetID(), RoundUUID: fx.round.GetID(),
		TurnUUID: &turnID, MasterUUID: fx.masterUUID, Kind: masteraction.KindMovePiece, HappenedAt: at,
		Content: []byte(`{"characterId":"c","pieceId":"p","from":[0,0,0],"to":[1,1,0]}`),
	}
	// O status sem âncora e o lote são visíveis até para quem não viu o arrasto.
	all := statuseffect.Audience{Everyone: true}
	effect := statuseffect.Effect{
		ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindStunned,
		Params: statuseffect.Params{Points: 2}, Audience: &all, AppliedAt: at, UpdatedAt: at,
	}
	ev := &statuseffect.Event{
		ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID,
		SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(), TurnID: &turnID, HappenedAt: at,
		Listing: all, Views: map[uuid.UUID]masteraction.View{},
	}
	batch := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, at)
	batch.SceneID, batch.RoundID, batch.TurnID = fx.scene.GetID(), fx.round.GetID(), &turnID
	if viewer != fx.masterUUID {
		ev.Views[viewer] = masteraction.ViewFull
		batch.Checks[0].Viewers = []skilltest.Viewer{{PlayerID: viewer, GrantedAt: at}}
		if seesMove {
			move.Views = map[uuid.UUID]masteraction.View{viewer: masteraction.ViewFull}
		}
	}
	obs := skilltest.Observation{
		ID: uuid.New(), MatchID: fx.matchUUID, ActorID: fx.attackerSheet, TurnID: turnID,
		ActionID: act.GetID(), Kind: "search", At: at,
	}

	return appmatch.TurnCloseData{
		MatchUUID: fx.matchUUID, Scene: fx.scene, Round: fx.round, Turn: turn, Action: act,
		MasterActions: []masteraction.Record{move}, StatusEffects: []statuseffect.Write{{Effect: effect, Event: ev}},
		SkillTests: []skilltest.Batch{batch}, Observations: []skilltest.Observation{obs},
	}
}

func TestMatchHistorySnapshot(t *testing.T) {
	writer := pgtest.SetupTestDB(t)
	defer writer.Close()
	repo := roundrepo.NewRepository(writer)

	for _, tc := range []struct {
		name             string
		master, seesMove bool
	}{
		{"master", true, true},
		{"player who saw the move", false, true},
		{"player who missed the move", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, writer)
			fx := seedMatchAndSheets(t, writer)
			gate := &historyBarrier{afterTree: make(chan struct{}), resume: make(chan struct{})}
			cfg := writer.Config()
			cfg.MaxConns = 1
			cfg.ConnConfig.Tracer = gate
			reader, err := pgxpool.NewWithConfig(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, fx.scene, fx.round); err != nil {
				t.Fatal(err)
			}
			viewer := fx.masterUUID
			at := time.Now().UTC().Truncate(time.Microsecond)
			if !tc.master {
				var campaign string
				if err := writer.QueryRow(ctx, "SELECT campaign_uuid::text FROM matches WHERE uuid=$1", fx.matchUUID).Scan(&campaign); err != nil {
					t.Fatal(err)
				}
				player := pgtest.InsertTestUser(t, writer, "reader", "reader@test.com", "pass")
				sheet := pgtest.InsertTestCharacterSheet(t, writer, &player, nil, &campaign, "reader")
				pgtest.InsertTestMatchParticipant(t, writer, fx.matchUUID.String(), sheet, at)
				viewer = uuid.MustParse(player)
			}

			data := snapshotTurnClose(fx, at, viewer, tc.seesMove)
			uc := roundrepo.NewMatchHistory(reader)
			_, api := humatest.New(t)
			huma.Register(api, huma.Operation{Method: http.MethodGet, Path: "/matches/{uuid}/history"}, apiMatch.GetMatchHistoryHandler(uc))
			get := func() *httptest.ResponseRecorder {
				return api.GetCtx(context.WithValue(ctx, auth.UserIDKey, viewer), "/matches/"+fx.matchUUID.String()+"/history")
			}
			decode := func(resp *httptest.ResponseRecorder) (apiMatch.HistoryRoundResponse, []apiMatch.HistoryObservationResponse) {
				t.Helper()
				var body apiMatch.GetMatchHistoryResponseBody
				if resp.Code != http.StatusOK || json.Unmarshal(resp.Body.Bytes(), &body) != nil ||
					len(body.Scenes) != 1 || len(body.Scenes[0].Rounds) != 1 || body.Scenes[0].Rounds[0].UUID != fx.round.GetID() {
					t.Fatalf("histórico sem o round já gravado: %d %s", resp.Code, resp.Body.String())
				}
				return body.Scenes[0].Rounds[0], body.Observations
			}

			first := make(chan *httptest.ResponseRecorder, 1)
			go func() { first <- get() }()
			select {
			case <-gate.afterTree:
			case resp := <-first:
				t.Fatalf("resposta sem confirmar a leitura da árvore: %s", resp.Body.String())
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			err = repo.PersistTurnClose(ctx, data)
			close(gate.resume)
			resp := <-first
			if err != nil {
				t.Fatalf("o fechamento precisa terminar com a leitura parada: %v", err)
			}
			before, observations := decode(resp)
			if len(before.Turns) != 0 || len(before.Events) != 0 || len(observations) != 0 {
				t.Errorf("fechamento misturado à leitura anterior: turnos=%d, eventos=%d, observações=%d",
					len(before.Turns), len(before.Events), len(observations))
			}

			after, observations := decode(get())
			if len(after.Events) != 0 || len(after.Turns) != 1 || after.Turns[0].UUID != data.Turn.GetID() {
				t.Fatalf("round após o fechamento: %+v", after)
			}
			got := after.Turns[0]
			if tc.seesMove {
				if len(got.MasterActions) != 1 || got.MasterActions[0].UUID != data.MasterActions[0].UUID {
					t.Errorf("arrasto no turno: %+v", got.MasterActions)
				}
			} else if len(got.MasterActions) != 0 {
				t.Errorf("arrasto oculto vazou: %+v", got.MasterActions)
			}
			if len(got.StatusEffects) != 1 || got.StatusEffects[0].UUID != data.StatusEffects[0].Event.ID || got.StatusEffects[0].ActionID != nil {
				t.Errorf("status sem âncora no turno: %+v", got.StatusEffects)
			}
			if len(got.SkillTestBatches) != 1 {
				t.Fatalf("lotes no turno: %+v", got.SkillTestBatches)
			}
			if batch, ok := got.SkillTestBatches[0].(map[string]any); !ok || batch["id"] != data.SkillTests[0].ID.String() {
				t.Errorf("lote inesperado no turno: %+v", got.SkillTestBatches)
			}
			if tc.master && (len(observations) != 1 || observations[0].ID != data.Observations[0].ID) || !tc.master && len(observations) != 0 {
				t.Errorf("observações após o fechamento: %+v", observations)
			}
		})
	}
}

func TestMatchHistorySnapshotReleasesConnectionAfterReadError(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fx := seedMatchAndSheets(t, pool)
	if err := roundrepo.NewRepository(pool).EnsureSceneAndRound(ctx, fx.matchUUID, fx.scene, fx.round); err != nil {
		t.Fatal(err)
	}
	batch := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, time.Now().UTC().Truncate(time.Microsecond))
	batch.SceneID, batch.RoundID = fx.scene.GetID(), fx.round.GetID()
	skills := pgskilltest.NewRepository(pool)
	if err := skills.Write(ctx, []skilltest.Batch{batch}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
		t.Fatal(err)
	}
	// Uma falha ao decodificar o lote ocorre quando já existem cena e round em memória.
	if _, err := pool.Exec(ctx, "UPDATE skill_test_batches SET body='[]' WHERE uuid=$1", batch.ID); err != nil {
		t.Fatal(err)
	}
	uc := roundrepo.NewMatchHistory(pool)
	result, err := uc.Get(ctx, fx.matchUUID, fx.masterUUID)
	var decodeErr *json.UnmarshalTypeError
	if !errors.As(err, &decodeErr) || result != nil {
		t.Fatalf("resultado parcial após erro no lote: %+v, erro %v", result, err)
	}
	if n := pool.Stat().AcquiredConns(); n != 0 {
		t.Fatalf("conexões ainda ocupadas depois do erro: %d", n)
	}
	defer pool.Close()
	batch.Version++
	if err := skills.Write(ctx, []skilltest.Batch{batch}, nil, nil, appmatch.AutomaticWrites{}); err != nil {
		t.Fatal(err)
	}
	result, err = uc.Get(ctx, fx.matchUUID, fx.masterUUID)
	if err != nil || result == nil || len(result.Scenes) != 1 || len(result.Scenes[0].Rounds) != 1 ||
		len(result.Scenes[0].Rounds[0].Events) != 1 || result.Scenes[0].Rounds[0].Events[0].Kind != appmatch.HistoryEventSkillTestBatch {
		t.Fatalf("nova leitura após corrigir o lote: %+v, erro %v", result, err)
	}
}
