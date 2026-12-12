//go:build integration

package pgcancelledaction_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/actioncodec"
	pgcancelledaction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/cancelledaction"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
)

func TestCancelledAction(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := pgcancelledaction.NewRepository(pool)
	ctx := context.Background()

	t.Run("insert with and without a turn — the row reads back by match, action whole", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterStr := pgtest.InsertTestUser(t, pool, "gm-ca", "gm-ca@test.com", "pass")
		playerStr := pgtest.InsertTestUser(t, pool, "pl-ca", "pl-ca@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterStr, "CA Campaign")
		matchStr := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CA Match")
		sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
		roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Race")
		sheetStr := pgtest.InsertTestCharacterSheet(t, pool, &playerStr, nil, nil, "Gon")
		matchUUID, sheetUUID := uuid.MustParse(matchStr), uuid.MustParse(sheetStr)

		build := func(turn *uuid.UUID, at time.Time) cancelledaction.Record {
			act := action.NewAction(sheetUUID, []uuid.UUID{uuid.New()}, uuid.Nil, nil,
				action.ActionSpeed{Bar: 1, RollCheck: action.RollCheck{SkillName: "Legerity", Result: 8}},
				nil, nil, &action.Attack{Hit: action.RollCheck{SkillName: "Accuracy", Result: 12}},
				nil, nil, nil, nil)
			act.SystemBias = -1
			return cancelledaction.Record{
				UUID: act.GetID(), MatchUUID: matchUUID,
				SceneUUID: uuid.MustParse(sceneStr), RoundUUID: uuid.MustParse(roundStr),
				TurnUUID: turn, ActorUUID: sheetUUID, CancelledBy: uuid.MustParse(playerStr),
				Action: *act, CancelledAt: at,
			}
		}
		turnID := uuid.New()
		at := time.Now().UTC().Truncate(time.Microsecond)
		withTurn := build(&turnID, at)
		withoutTurn := build(nil, at.Add(time.Second))

		for _, rec := range []cancelledaction.Record{withTurn, withoutTurn} {
			if err := repo.Insert(ctx, rec); err != nil {
				t.Fatalf("Insert: %v", err)
			}
		}

		rows, err := pool.Query(ctx,
			`SELECT uuid, scene_uuid, round_uuid, turn_uuid, actor_uuid, cancelled_by, action, cancelled_at
			 FROM cancelled_actions WHERE match_uuid = $1 ORDER BY cancelled_at`, matchUUID)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		defer rows.Close()
		var got []cancelledaction.Record
		for rows.Next() {
			rec := cancelledaction.Record{MatchUUID: matchUUID}
			var raw []byte
			if err := rows.Scan(&rec.UUID, &rec.SceneUUID, &rec.RoundUUID, &rec.TurnUUID, &rec.ActorUUID,
				&rec.CancelledBy, &raw, &rec.CancelledAt); err != nil {
				t.Fatalf("scan: %v", err)
			}
			act, err := actioncodec.Unmarshal(rec.UUID, rec.ActorUUID, raw)
			if err != nil {
				t.Fatalf("decode action: %v", err)
			}
			rec.Action = *act
			rec.CancelledAt = rec.CancelledAt.UTC()
			got = append(got, rec)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("rows = %d, want 2", len(got))
		}
		for i, want := range []cancelledaction.Record{withTurn, withoutTurn} {
			if !reflect.DeepEqual(got[i], want) {
				t.Errorf("row %d:\n got  %+v\n want %+v", i, got[i], want)
			}
		}
	})

	t.Run("ListByMatch reads this match's records in time order, action decoded", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterStr := pgtest.InsertTestUser(t, pool, "gm-cl", "gm-cl@test.com", "pass")
		playerStr := pgtest.InsertTestUser(t, pool, "pl-cl", "pl-cl@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterStr, "CL Campaign")
		sheetStr := pgtest.InsertTestCharacterSheet(t, pool, &playerStr, nil, nil, "Gon")
		sheetUUID := uuid.MustParse(sheetStr)

		build := func(matchStr string, turn *uuid.UUID, at time.Time) cancelledaction.Record {
			sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
			roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Race")
			act := action.NewAction(sheetUUID, []uuid.UUID{uuid.New()}, uuid.Nil, nil,
				action.ActionSpeed{Bar: 1, RollCheck: action.RollCheck{SkillName: "Legerity", Result: 8}},
				nil, nil, &action.Attack{Hit: action.RollCheck{SkillName: "Accuracy", Result: 12}},
				nil, nil, nil, nil)
			return cancelledaction.Record{
				UUID: act.GetID(), MatchUUID: uuid.MustParse(matchStr),
				SceneUUID: uuid.MustParse(sceneStr), RoundUUID: uuid.MustParse(roundStr),
				TurnUUID: turn, ActorUUID: sheetUUID, CancelledBy: uuid.MustParse(playerStr),
				Action: *act, CancelledAt: at,
			}
		}
		matchStr := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CL Match")
		otherMatch := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CL Other")
		turnID := uuid.New()
		at := time.Now().UTC().Truncate(time.Microsecond)
		first := build(matchStr, &turnID, at)
		second := build(matchStr, nil, at.Add(time.Second))
		elsewhere := build(otherMatch, nil, at.Add(500*time.Millisecond))

		// Inserted out of time order: the read orders.
		for _, rec := range []cancelledaction.Record{second, elsewhere, first} {
			if err := repo.Insert(ctx, rec); err != nil {
				t.Fatalf("Insert: %v", err)
			}
		}

		got, err := repo.ListByMatch(ctx, uuid.MustParse(matchStr))
		if err != nil {
			t.Fatalf("ListByMatch: %v", err)
		}
		if len(got) != 2 {
			t.Fatalf("records = %d, want 2 (only this match's)", len(got))
		}
		for i, want := range []cancelledaction.Record{first, second} {
			got[i].CancelledAt = got[i].CancelledAt.UTC()
			if !reflect.DeepEqual(got[i], want) {
				t.Errorf("record %d:\n got  %+v\n want %+v", i, got[i], want)
			}
		}

		empty, err := repo.ListByMatch(ctx, uuid.New())
		if err != nil || empty == nil || len(empty) != 0 {
			t.Fatalf("ListByMatch of a match with none = %#v, %v; want a non-nil empty slice", empty, err)
		}
	})

	t.Run("the status cause round-trips: none is NULL, an owner who saw nothing is '{}'", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterStr := pgtest.InsertTestUser(t, pool, "gm-cb", "gm-cb@test.com", "pass")
		playerStr := pgtest.InsertTestUser(t, pool, "pl-cb", "pl-cb@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterStr, "CB Campaign")
		matchStr := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CB Match")
		sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
		roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Race")
		sheetStr := pgtest.InsertTestCharacterSheet(t, pool, &playerStr, nil, nil, "Gon")
		matchUUID, sheetUUID := uuid.MustParse(matchStr), uuid.MustParse(sheetStr)

		build := func(at time.Time, blocked *cancelledaction.BlockedBy) cancelledaction.Record {
			act := action.NewAction(sheetUUID, []uuid.UUID{uuid.New()}, uuid.Nil, nil,
				action.ActionSpeed{Bar: 1, RollCheck: action.RollCheck{SkillName: "Legerity", Result: 8}},
				nil, nil, &action.Attack{Hit: action.RollCheck{SkillName: "Accuracy", Result: 12}},
				nil, nil, nil, nil)
			return cancelledaction.Record{
				UUID: act.GetID(), MatchUUID: matchUUID,
				SceneUUID: uuid.MustParse(sceneStr), RoundUUID: uuid.MustParse(roundStr),
				ActorUUID: sheetUUID, CancelledBy: uuid.MustParse(masterStr),
				Action: *act, CancelledAt: at, Blocked: blocked,
			}
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		withCause := build(at, &cancelledaction.BlockedBy{All: []string{"stunned", "paralyzed"}, Owner: []string{"stunned"}})
		noCause := build(at.Add(time.Second), nil)
		// Owner nil na entrada: gravado como '{}' e lido como lista vazia, não como "sem causa".
		ownerBlind := build(at.Add(2*time.Second), &cancelledaction.BlockedBy{All: []string{"hidden"}})

		for _, rec := range []cancelledaction.Record{withCause, noCause, ownerBlind} {
			if err := repo.Insert(ctx, rec); err != nil {
				t.Fatalf("Insert: %v", err)
			}
		}

		var nullAll, nullOwner bool
		if err := pool.QueryRow(ctx,
			`SELECT blocked_by IS NULL, blocked_by_owner IS NULL FROM cancelled_actions WHERE uuid = $1`,
			noCause.UUID).Scan(&nullAll, &nullOwner); err != nil {
			t.Fatalf("query no-cause row: %v", err)
		}
		if !nullAll || !nullOwner {
			t.Errorf("no-cause row: blocked_by NULL = %v, blocked_by_owner NULL = %v; want both NULL", nullAll, nullOwner)
		}
		var ownerCard int
		if err := pool.QueryRow(ctx,
			`SELECT cardinality(blocked_by_owner) FROM cancelled_actions WHERE uuid = $1 AND blocked_by_owner IS NOT NULL`,
			ownerBlind.UUID).Scan(&ownerCard); err != nil {
			t.Fatalf("query owner-blind row (want blocked_by_owner = '{}', not NULL): %v", err)
		}
		if ownerCard != 0 {
			t.Errorf("owner-blind row: cardinality(blocked_by_owner) = %d, want 0", ownerCard)
		}

		got, err := repo.ListByMatch(ctx, matchUUID)
		if err != nil {
			t.Fatalf("ListByMatch: %v", err)
		}
		if len(got) != 3 {
			t.Fatalf("records = %d, want 3", len(got))
		}
		ownerBlind.Blocked.Owner = []string{}
		for i, want := range []cancelledaction.Record{withCause, noCause, ownerBlind} {
			got[i].CancelledAt = got[i].CancelledAt.UTC()
			if !reflect.DeepEqual(got[i], want) {
				t.Errorf("record %d:\n got  %+v (blocked %+v)\n want %+v (blocked %+v)", i, got[i], got[i].Blocked, want, want.Blocked)
			}
		}
	})

	t.Run("denied round-trips: false by default, true when the master denied", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterStr := pgtest.InsertTestUser(t, pool, "gm-cd", "gm-cd@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterStr, "CD Campaign")
		matchStr := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CD Match")
		sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
		roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Race")
		sheetStr := pgtest.InsertTestCharacterSheet(t, pool, &masterStr, nil, nil, "Gon")
		matchUUID, sheetUUID := uuid.MustParse(matchStr), uuid.MustParse(sheetStr)

		build := func(at time.Time, denied bool) cancelledaction.Record {
			act := action.NewAction(sheetUUID, nil, uuid.Nil, nil, action.ActionSpeed{Bar: 1}, nil, nil, nil, nil, nil, nil, nil)
			return cancelledaction.Record{
				UUID: act.GetID(), MatchUUID: matchUUID,
				SceneUUID: uuid.MustParse(sceneStr), RoundUUID: uuid.MustParse(roundStr),
				ActorUUID: sheetUUID, CancelledBy: uuid.MustParse(masterStr),
				Action: *act, CancelledAt: at, Denied: denied,
			}
		}
		at := time.Now().UTC().Truncate(time.Microsecond)
		plain, denied := build(at, false), build(at.Add(time.Second), true)
		for _, rec := range []cancelledaction.Record{plain, denied} {
			if err := repo.Insert(ctx, rec); err != nil {
				t.Fatalf("Insert: %v", err)
			}
		}
		got, err := repo.ListByMatch(ctx, matchUUID)
		if err != nil || len(got) != 2 {
			t.Fatalf("ListByMatch = %d records, %v; want 2", len(got), err)
		}
		if got[0].Denied || !got[1].Denied || got[1].Blocked != nil {
			t.Errorf("denied = [%v %v], blocked of the denied = %+v; want [false true], nil", got[0].Denied, got[1].Denied, got[1].Blocked)
		}
	})

	t.Run("an actor that is not a sheet is refused", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		masterStr := pgtest.InsertTestUser(t, pool, "gm-ca2", "gm-ca2@test.com", "pass")
		campaignUUID := pgtest.InsertTestCampaign(t, pool, masterStr, "CA Campaign")
		matchStr := pgtest.InsertTestMatch(t, pool, masterStr, campaignUUID, "CA Match")
		sceneStr := pgtest.InsertTestScene(t, pool, matchStr, "Battle")
		roundStr := pgtest.InsertTestRound(t, pool, sceneStr, "Race")
		act := action.NewAction(uuid.New(), nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		err := repo.Insert(ctx, cancelledaction.Record{
			UUID: act.GetID(), MatchUUID: uuid.MustParse(matchStr),
			SceneUUID: uuid.MustParse(sceneStr), RoundUUID: uuid.MustParse(roundStr),
			ActorUUID: act.GetActorID(), CancelledBy: uuid.MustParse(masterStr),
			Action: *act, CancelledAt: time.Now().UTC(),
		})
		if err == nil {
			t.Fatal("Insert accepted an actor_uuid with no character sheet")
		}
	})
}
