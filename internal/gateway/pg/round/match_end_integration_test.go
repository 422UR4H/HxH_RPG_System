//go:build integration

package round_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	cssheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchevent"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// matchEndFixture é uma partida com o par ativo já em linha e os dados do fim prontos.
type matchEndFixture struct {
	resolutionFixture
	campaignUUID uuid.UUID
	data         appmatch.MatchEndData
}

func newMatchEndFixture(t *testing.T, pool *pgxpool.Pool, repo *roundrepo.Repository, withEvent bool) matchEndFixture {
	t.Helper()
	ctx := context.Background()
	fx := seedMatchAndSheets(t, pool)
	var campaignUUID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT campaign_uuid FROM matches WHERE uuid = $1`, fx.matchUUID).Scan(&campaignUUID); err != nil {
		t.Fatalf("campaign of match: %v", err)
	}
	base := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	sc := sceneentity.ReconstructScene(uuid.New(), enum.Roleplay, "Taverna", base)
	rd := roundentity.ReconstructRound(uuid.New(), enum.Free, base, false, false)
	if err := repo.EnsureSceneAndRound(ctx, fx.matchUUID, sc, rd); err != nil {
		t.Fatalf("EnsureSceneAndRound: %v", err)
	}
	real := base.Add(2 * time.Hour)
	storyAt := time.Date(2000, 1, 3, 21, 15, 30, 0, time.UTC)
	sc.Close(real)
	sc.SetStoryFinishedAt(storyAt)
	rd.SetDrained(true)
	rd.Close(real)
	final := "A caravana chegou"
	d := appmatch.MatchEndData{
		MatchUUID: fx.matchUUID, GameEndAt: real, StoryAt: storyAt, BriefFinalDescription: &final,
		End:   appmatch.RoundEnd{Scene: sc, Round: rd},
		Clock: clock.Snapshot{StoryAt: &storyAt, LimitAt: &storyAt, LimitReason: clock.LimitScene},
	}
	if withEvent {
		payload, _ := json.Marshal(map[string]any{"from": "2000-01-03T21:00:00", "to": "2000-01-03T21:15:30", "elapsedSeconds": 930, "reason": "end"})
		d.RealTimeEvent = &matchevent.Event{
			UUID: uuid.New(), MatchUUID: fx.matchUUID, SceneUUID: sc.GetID(), RoundUUID: rd.GetID(),
			Kind: matchevent.KindClockRealTime, Payload: payload, CreatedAt: real,
		}
	}
	return matchEndFixture{resolutionFixture: fx, campaignUUID: campaignUUID, data: d}
}

func addParticipant(t *testing.T, pool *pgxpool.Pool, matchUUID, sheetUUID uuid.UUID) {
	t.Helper()
	pgtest.InsertTestMatchParticipant(t, pool, matchUUID.String(), sheetUUID.String(), time.Now())
}

func sheetStoryDate(t *testing.T, pool *pgxpool.Pool, sheetUUID uuid.UUID) *time.Time {
	t.Helper()
	var d *time.Time
	if err := pool.QueryRow(context.Background(), `SELECT story_current_at FROM character_sheets WHERE uuid = $1`, sheetUUID).Scan(&d); err != nil {
		t.Fatalf("sheet story_current_at: %v", err)
	}
	return d
}

func campaignStoryAt(t *testing.T, pool *pgxpool.Pool, campaignUUID uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := pool.QueryRow(context.Background(), `SELECT story_current_at FROM campaigns WHERE uuid = $1`, campaignUUID).Scan(&at); err != nil {
		t.Fatalf("campaign story_current_at: %v", err)
	}
	return at
}

func TestPersistMatchEnd(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()

	t.Run("writes the end in one transaction", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, true)
		if _, err := pool.Exec(ctx, `UPDATE campaigns SET story_current_at = NULL WHERE uuid = $1`, fx.campaignUUID); err != nil {
			t.Fatalf("clear campaign story: %v", err)
		}

		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}

		var gameEnd, storyEnd time.Time
		var final *string
		if err := pool.QueryRow(ctx, `SELECT game_end_at, story_end_at, brief_final_description FROM matches WHERE uuid = $1`,
			fx.matchUUID).Scan(&gameEnd, &storyEnd, &final); err != nil {
			t.Fatalf("read match: %v", err)
		}
		if !gameEnd.Equal(fx.data.GameEndAt) {
			t.Errorf("game_end_at = %v, want %v", gameEnd, fx.data.GameEndAt)
		}
		if storyEnd.Format("2006-01-02") != "2000-01-03" {
			t.Errorf("story_end_at = %v, want the date of storyAt (2000-01-03)", storyEnd)
		}
		if final == nil || *final != "A caravana chegou" {
			t.Errorf("brief_final_description = %v", final)
		}

		var sceneFinished, roundFinished *time.Time
		var storyFinished *time.Time
		pool.QueryRow(ctx, `SELECT finished_at, story_finished_at FROM scenes WHERE uuid = $1`, fx.data.End.Scene.GetID()).Scan(&sceneFinished, &storyFinished) //nolint:errcheck
		pool.QueryRow(ctx, `SELECT finished_at FROM rounds WHERE uuid = $1`, fx.data.End.Round.GetID()).Scan(&roundFinished)                                    //nolint:errcheck
		if sceneFinished == nil || roundFinished == nil {
			t.Errorf("scene finished %v / round finished %v, want both closed", sceneFinished, roundFinished)
		}
		if storyFinished == nil || !storyFinished.Equal(fx.data.StoryAt) {
			t.Errorf("story_finished_at = %v, want %v", storyFinished, fx.data.StoryAt)
		}

		snap, err := pgclock.NewRepository(pool).Load(ctx, fx.matchUUID)
		if err != nil || snap == nil || snap.StoryAt == nil || !snap.StoryAt.Equal(fx.data.StoryAt) || snap.Running {
			t.Errorf("clock = %+v (%v), want paused at %v", snap, err, fx.data.StoryAt)
		}

		var kind string
		var evScene uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT kind, scene_uuid FROM match_events WHERE uuid = $1`, fx.data.RealTimeEvent.UUID).Scan(&kind, &evScene); err != nil {
			t.Fatalf("clockRealTime event not written: %v", err)
		}
		if kind != string(matchevent.KindClockRealTime) || evScene != fx.data.End.Scene.GetID() {
			t.Errorf("event kind %q scene %s, want clockRealTime in the closed scene", kind, evScene)
		}

		if at := campaignStoryAt(t, pool, fx.campaignUUID); at == nil || !at.Equal(fx.data.StoryAt) {
			t.Errorf("campaign story_current_at = %v, want %v", at, fx.data.StoryAt)
		}
	})

	t.Run("without real time running writes no event", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM match_events WHERE match_uuid = $1`, fx.matchUUID).Scan(&n) //nolint:errcheck
		if n != 0 {
			t.Errorf("match_events = %d, want 0", n)
		}
	})

	t.Run("an unwritten round end lands closed with it", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		at := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
		oldSc := sceneentity.ReconstructScene(uuid.New(), enum.Battle, "", at)
		oldRd := roundentity.ReconstructRound(uuid.New(), enum.Race, at, true, true)
		oldSc.Close(at.Add(time.Minute))
		oldRd.Close(at.Add(time.Minute))
		fx.data.UnwrittenRoundEnds = []appmatch.RoundEnd{{Scene: oldSc, Round: oldRd}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		if finished, exists, _ := roundRowsOf(t, pool, oldRd.GetID(), oldSc.GetID()); !exists || finished == nil {
			t.Errorf("unwritten round exists=%v finished=%v, want a closed row", exists, finished)
		}
	})

	t.Run("writes pending status effects with the match end", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		at := time.Now().UTC().Truncate(time.Microsecond)
		kept := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at}
		gone := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.attackerSheet, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at}
		fx.data.StatusEffects = []statuseffect.Write{{Effect: kept}, {Effect: gone}, {Delete: true, Effect: gone}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM character_status_effects WHERE uuid = $1`, kept.ID).Scan(&n); err != nil || n != 1 {
			t.Errorf("applied effect rows = %d (%v), want 1", n, err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM character_status_effects WHERE uuid = $1`, gone.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("removed effect rows = %d (%v), want 0", n, err)
		}
	})

	t.Run("status events ride the match end", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		at := time.Now().UTC().Truncate(time.Microsecond)
		e := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.KindProne, AppliedAt: at, UpdatedAt: at}
		ev := &statuseffect.Event{
			ID: uuid.New(), Change: statuseffect.ChangeApplied, MatchID: fx.matchUUID,
			SceneID: fx.scene.GetID(), RoundID: fx.round.GetID(),
			Listing: statuseffect.Audience{Everyone: true}, Views: map[uuid.UUID]masteraction.View{},
			HappenedAt: at,
		}
		fx.data.StatusEffects = []statuseffect.Write{{Effect: e, Event: ev}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_effect_events WHERE uuid = $1 AND turn_uuid IS NULL`, ev.ID).Scan(&n); err != nil || n != 1 {
			t.Errorf("event rows = %d (%v), want 1", n, err)
		}
	})

	t.Run("writes skill test batches in the transaction", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		b := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, time.Now().UTC().Truncate(time.Microsecond))
		fx.data.SkillTests = []skilltest.Batch{b}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM skill_tests WHERE batch_uuid = $1`, b.ID).Scan(&n); err != nil || n != 1 {
			t.Errorf("test rows = %d (%v), want 1", n, err)
		}
	})

	t.Run("a skill test batch the database refuses rolls the end back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		b := skillTestBatch(fx.matchUUID, fx.masterUUID, fx.victimSheet, time.Now().UTC().Truncate(time.Microsecond))
		b.Checks[0].State = skilltest.State(strings.Repeat("x", 40)) // state > VARCHAR(16): o banco recusa
		fx.data.SkillTests = []skilltest.Batch{b}
		if err := repo.PersistMatchEnd(ctx, fx.data); err == nil {
			t.Fatal("PersistMatchEnd succeeded with a batch the database refuses")
		}
		var ended *time.Time
		if err := pool.QueryRow(ctx, `SELECT game_end_at FROM matches WHERE uuid = $1`, fx.matchUUID).Scan(&ended); err != nil || ended != nil {
			t.Errorf("game_end_at = %v (%v), want NULL after the rollback", ended, err)
		}
	})

	t.Run("a status effect the database refuses rolls the end back", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		at := time.Now().UTC().Truncate(time.Microsecond)
		bad := statuseffect.Effect{ID: uuid.New(), CharacterID: fx.victimSheet, Kind: statuseffect.Kind(strings.Repeat("x", 40)), // kind > VARCHAR(32): o banco recusa
			AppliedAt: at, UpdatedAt: at}
		fx.data.StatusEffects = []statuseffect.Write{{Effect: bad}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err == nil {
			t.Fatal("PersistMatchEnd succeeded with a status effect the database refuses")
		}
		var ended *time.Time
		if err := pool.QueryRow(ctx, `SELECT game_end_at FROM matches WHERE uuid = $1`, fx.matchUUID).Scan(&ended); err != nil || ended != nil {
			t.Errorf("game_end_at = %v (%v), want NULL after the rollback", ended, err)
		}
	})

	t.Run("a finished match is refused and nothing moves", func(t *testing.T) {
		pgtest.TruncateAll(t, pool)
		fx := newMatchEndFixture(t, pool, repo, false)
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("first PersistMatchEnd: %v", err)
		}
		later := fx.data
		later.GameEndAt = fx.data.GameEndAt.Add(time.Hour)
		laterStory := fx.data.StoryAt.Add(48 * time.Hour)
		later.StoryAt = laterStory
		if err := repo.PersistMatchEnd(ctx, later); err == nil {
			t.Fatal("a second PersistMatchEnd was accepted")
		}
		if at := campaignStoryAt(t, pool, fx.campaignUUID); at == nil || !at.Equal(fx.data.StoryAt) {
			t.Errorf("campaign story_current_at = %v after a refused end, want %v", at, fx.data.StoryAt)
		}
	})
}

func TestPersistMatchEndNeverRegressesCampaign(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := newMatchEndFixture(t, pool, repo, false)
	ahead := time.Date(2000, 6, 1, 8, 0, 0, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE campaigns SET story_current_at = $1 WHERE uuid = $2`, ahead, fx.campaignUUID); err != nil {
		t.Fatalf("seed campaign story: %v", err)
	}

	if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
		t.Fatalf("PersistMatchEnd: %v", err)
	}

	if at := campaignStoryAt(t, pool, fx.campaignUUID); at == nil || !at.Equal(ahead) {
		t.Errorf("campaign story_current_at = %v, want %v unchanged — a match played out of order never pulls it back", at, ahead)
	}
}

func TestPersistMatchEndAdvancesParticipantSheets(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := newMatchEndFixture(t, pool, repo, false)
	masterUUID := fx.masterUUID.String()
	campaign := fx.campaignUUID.String()

	// attacker: ficha de jogador (player_uuid); victim: NPC (master_uuid). Os dois numa data anterior.
	player := pgtest.InsertTestUser(t, pool, "player-end", "player-end@test.com", "pass")
	playerSheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, &player, nil, &campaign, "jogador"))
	npcSheet := fx.victimSheet
	aheadSheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, nil, &masterUUID, &campaign, "adiante"))
	otherSheet := uuid.MustParse(pgtest.InsertTestCharacterSheet(t, pool, nil, &masterUUID, &campaign, "outra"))

	earlier := time.Date(1999, 12, 25, 0, 0, 0, 0, time.UTC)
	ahead := time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, s := range []uuid.UUID{playerSheet, npcSheet, otherSheet} {
		if _, err := pool.Exec(ctx, `UPDATE character_sheets SET story_current_at = $1 WHERE uuid = $2`, earlier, s); err != nil {
			t.Fatalf("seed sheet date: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE character_sheets SET story_current_at = $1 WHERE uuid = $2`, ahead, aheadSheet); err != nil {
		t.Fatalf("seed sheet date: %v", err)
	}
	addParticipant(t, pool, fx.matchUUID, playerSheet)
	addParticipant(t, pool, fx.matchUUID, npcSheet)
	addParticipant(t, pool, fx.matchUUID, aheadSheet)
	// otherSheet participa de OUTRA partida.
	otherMatch := uuid.MustParse(pgtest.InsertTestMatch(t, pool, masterUUID, campaign, "Outra"))
	addParticipant(t, pool, otherMatch, otherSheet)

	if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
		t.Fatalf("PersistMatchEnd: %v", err)
	}

	endDate := "2000-01-03"
	for name, s := range map[string]uuid.UUID{"player sheet": playerSheet, "npc sheet": npcSheet} {
		if d := sheetStoryDate(t, pool, s); d == nil || d.Format("2006-01-02") != endDate {
			t.Errorf("%s story_current_at = %v, want %s", name, d, endDate)
		}
	}
	if d := sheetStoryDate(t, pool, aheadSheet); d == nil || !d.Equal(ahead) {
		t.Errorf("sheet already later = %v, want %v unchanged", d, ahead)
	}
	if d := sheetStoryDate(t, pool, otherSheet); d == nil || !d.Equal(earlier) {
		t.Errorf("sheet of another match = %v, want %v unchanged", d, earlier)
	}
}

func TestReadMatchEnd(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := newMatchEndFixture(t, pool, repo, false)

	if got, err := repo.ReadMatchEnd(ctx, fx.matchUUID); err != nil || got != nil {
		t.Fatalf("ReadMatchEnd before the end = %+v, %v; want nil, nil", got, err)
	}
	if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
		t.Fatalf("PersistMatchEnd: %v", err)
	}
	got, err := repo.ReadMatchEnd(ctx, fx.matchUUID)
	if err != nil || got == nil {
		t.Fatalf("ReadMatchEnd after the end = %+v, %v", got, err)
	}
	if !got.GameEndAt.Equal(fx.data.GameEndAt) || got.StoryAt == nil || !got.StoryAt.Equal(fx.data.StoryAt) {
		t.Errorf("ReadMatchEnd = %+v, want gameEndAt %v, storyAt %v", got, fx.data.GameEndAt, fx.data.StoryAt)
	}
}

// O HP que um fechamento de turno não gravou vai na transação do fim.
func TestPersistMatchEndWritesUnwrittenStatusBars(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := newMatchEndFixture(t, pool, repo, false)
	fx.data.StatusBars = []appmatch.SheetStatusBars{{
		CharacterID: fx.victimSheet,
		Health:      status.ReconstructBar(0, 7, 20),
		Stamina:     status.ReconstructBar(0, 9, 10),
		Aura:        status.ReconstructBar(0, 4, 5),
	}}

	if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
		t.Fatalf("PersistMatchEnd: %v", err)
	}

	var curr, max int
	if err := pool.QueryRow(ctx,
		`SELECT COALESCE(health_curr_pts, -1), COALESCE(health_max_pts, -1) FROM character_sheets WHERE uuid = $1`,
		fx.victimSheet).Scan(&curr, &max); err != nil {
		t.Fatalf("read bars: %v", err)
	}
	if curr != 7 || max != 20 {
		t.Errorf("health = %d/%d, want 7/20", curr, max)
	}
}

func deadAtOf(t *testing.T, pool *pgxpool.Pool, sheet uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := pool.QueryRow(context.Background(), `SELECT dead_at FROM character_sheets WHERE uuid = $1`, sheet).Scan(&at); err != nil {
		t.Fatalf("read dead_at: %v", err)
	}
	return at
}

// Uma ficha completa permite ao Init reconstruir as barras pelo gateway real.
func createDeadNPC(t *testing.T, sheets *pgsheet.Repository, a matchEndFixture, name string) uuid.UUID {
	t.Helper()
	profile := cssheet.CharacterProfile{
		NickName: name, FullName: name, Alignment: "Neutral", Birthday: a.data.StoryAt.AddDate(-20, 0, 0),
	}
	sh, err := cssheet.NewCharacterSheetFactory().Build(nil, &a.masterUUID, &a.campaignUUID, profile, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sh.UUID = uuid.New()
	// A ficha precisa de Stamina máxima positiva para a leitura das barras.
	if err := sh.IncreaseExpForSkill(experience.NewUpgradeCascade(10_000), enum.Energy); err != nil {
		t.Fatal(err)
	}
	hp := sh.GetAllStatusBar()[enum.Health]
	if err := hp.SetCurrent(hp.GetMin() - 1); err != nil {
		t.Fatal(err)
	}
	if err := sheets.CreateCharacterSheet(t.Context(), sh); err != nil {
		t.Fatal(err)
	}
	return sh.UUID
}

func TestPersistMatchEndDeadMarks(t *testing.T) {
	setup := func(t *testing.T) (*pgxpool.Pool, *roundrepo.Repository, matchEndFixture) {
		pool := pgtest.SetupTestDB(t)
		repo := roundrepo.NewRepository(pool)
		pgtest.TruncateAll(t, pool)
		return pool, repo, newMatchEndFixture(t, pool, repo, false)
	}
	ctx := context.Background()

	t.Run("end marks the dead", func(t *testing.T) {
		pool, repo, fx := setup(t)
		fx.data.DeadMarks = []appmatch.DeadMark{{SheetID: fx.victimSheet, Dead: true}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		at := deadAtOf(t, pool, fx.victimSheet)
		if at == nil || !at.UTC().Equal(fx.data.GameEndAt.UTC()) {
			t.Errorf("dead_at = %v, want %v", at, fx.data.GameEndAt)
		}
	})

	t.Run("end keeps an earlier death date", func(t *testing.T) {
		pool, repo, fx := setup(t)
		earlier := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		if _, err := pool.Exec(ctx, `UPDATE character_sheets SET dead_at = $2 WHERE uuid = $1`, fx.victimSheet, earlier); err != nil {
			t.Fatalf("seed dead_at: %v", err)
		}
		fx.data.DeadMarks = []appmatch.DeadMark{{SheetID: fx.victimSheet, Dead: true}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		if at := deadAtOf(t, pool, fx.victimSheet); at == nil || !at.UTC().Equal(earlier) {
			t.Errorf("dead_at = %v, want the earlier %v", at, earlier)
		}
	})

	t.Run("end clears an undone death", func(t *testing.T) {
		pool, repo, fx := setup(t)
		if _, err := pool.Exec(ctx, `UPDATE character_sheets SET dead_at = $2 WHERE uuid = $1`, fx.victimSheet, time.Now().UTC()); err != nil {
			t.Fatalf("seed dead_at: %v", err)
		}
		fx.data.DeadMarks = []appmatch.DeadMark{{SheetID: fx.victimSheet, Dead: false}}
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		if at := deadAtOf(t, pool, fx.victimSheet); at != nil {
			t.Errorf("dead_at = %v, want NULL", at)
		}
	})

	t.Run("end after rehydration clears only the death undone in this match", func(t *testing.T) {
		pool, repo, a := setup(t)
		sheets := pgsheet.NewRepository(pool)
		statuses := pgstatuseffect.NewRepository(pool)
		initSession := appmatch.NewInitMatchSessionUC(pgmatch.NewRepository(pool), sheets, repo, nil, nil, nil).
			WithStatusEffects(statuses)
		// A termina com três NPCs mortos. Só dois entram em B.
		revived := createDeadNPC(t, sheets, a, "Revived")
		stillDead := createDeadNPC(t, sheets, a, "Dead")
		absent := a.victimSheet
		for _, id := range []uuid.UUID{revived, stillDead, absent} {
			addParticipant(t, pool, a.matchUUID, id)
			at := a.data.GameEndAt.Add(-time.Minute)
			a.data.StatusEffects = append(a.data.StatusEffects, statuseffect.Write{
				Effect: statuseffect.Effect{ID: uuid.New(), CharacterID: id, Kind: statuseffect.KindDead, AppliedAt: at, UpdatedAt: at},
				Event: &statuseffect.Event{ID: uuid.New(), MatchID: a.matchUUID, SceneID: a.data.End.Scene.GetID(),
					RoundID: a.data.End.Round.GetID(), Change: statuseffect.ChangeApplied, HappenedAt: at},
			})
			a.data.DeadMarks = append(a.data.DeadMarks, appmatch.DeadMark{SheetID: id, Dead: true})
		}
		if err := repo.PersistMatchEnd(ctx, a.data); err != nil {
			t.Fatal(err)
		}

		b := uuid.MustParse(pgtest.InsertTestMatch(t, pool, a.masterUUID.String(), a.campaignUUID.String(), "B"))
		addParticipant(t, pool, b, revived)
		addParticipant(t, pool, b, stillDead)
		session, err := initSession.Init(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		if !session.IsDead(revived) || !session.IsDead(stillDead) {
			t.Fatal("the two NPCs must start B with the deaths from A")
		}
		if err := repo.EnsureSceneAndRound(ctx, b, session.GetActiveScene(), session.GetActiveRound()); err != nil {
			t.Fatal(err)
		}
		hp := 3
		change, err := appmatch.NewStatusEffectsUC().Remove(session, a.masterUUID, a.masterUUID, session.StatusEffectsOf(revived)[0].ID, &hp)
		if err != nil {
			t.Fatal(err)
		}
		if len(change.HP) != 1 || len(change.Writes) != 1 || change.Writes[0].Event == nil {
			t.Fatalf("expected an HP change and a removal event: %+v", change)
		}
		ev := change.Writes[0].Event
		ev.ID, ev.MatchID, ev.HappenedAt = uuid.New(), b, time.Now().UTC().Truncate(time.Microsecond)
		ev.SceneID, ev.RoundID = session.GetActiveScene().GetID(), session.GetActiveRound().GetID()
		bars := change.HP[0].Sheet.GetAllStatusBar()
		if err := statuses.Write(ctx, change.Writes, []appmatch.SheetStatusBars{{
			CharacterID: revived, Health: bars[enum.Health], Stamina: bars[enum.Stamina], Aura: bars[enum.Aura],
		}}); err != nil {
			t.Fatal(err)
		}

		resumed, err := initSession.Init(ctx, b)
		if err != nil {
			t.Fatal(err)
		}
		if resumed.IsDead(revived) || !resumed.IsDead(stillDead) || resumed.GetActiveRound().GetID() != ev.RoundID {
			t.Fatal("the saved round must resume with only the second NPC dead")
		}
		sheet, err := resumed.GetCharSheet(revived)
		if err != nil || sheet.GetAllStatusBar()[enum.Health].GetCurrent() != hp {
			t.Fatalf("the revived NPC must resume at %d HP: %v", hp, err)
		}
		if at := deadAtOf(t, pool, revived); at == nil || !at.Equal(a.data.GameEndAt) {
			t.Fatalf("dead_at changed before B ended: %v", at)
		}
		real := ev.HappenedAt.Add(time.Hour)
		end, err := resumed.EndMatchAt(a.data.StoryAt, true, real)
		if err != nil {
			t.Fatal(err)
		}
		data := appmatch.MatchEndData{MatchUUID: b, GameEndAt: real, StoryAt: end.StoryAt, Clock: resumed.Clock().Snapshot(real),
			End: appmatch.RoundEnd{Scene: end.Scene, Round: end.Round}}
		dead, undone := resumed.DeadMarks()
		for _, id := range dead {
			data.DeadMarks = append(data.DeadMarks, appmatch.DeadMark{SheetID: id, Dead: true})
		}
		for _, id := range undone {
			data.DeadMarks = append(data.DeadMarks, appmatch.DeadMark{SheetID: id})
		}
		if err := repo.PersistMatchEnd(ctx, data); err != nil {
			t.Fatal(err)
		}
		if at := deadAtOf(t, pool, revived); at != nil {
			t.Errorf("revived NPC dead_at = %v after B, want NULL", at)
		}
		for _, id := range []uuid.UUID{stillDead, absent} {
			if at := deadAtOf(t, pool, id); at == nil || !at.Equal(a.data.GameEndAt) {
				t.Errorf("NPC %s dead_at = %v, want the end of A", id, at)
			}
		}
	})

	t.Run("end leaves a manual mark alone", func(t *testing.T) {
		pool, repo, fx := setup(t)
		manual := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
		if _, err := pool.Exec(ctx, `UPDATE character_sheets SET dead_at = $2 WHERE uuid = $1`, fx.victimSheet, manual); err != nil {
			t.Fatalf("seed dead_at: %v", err)
		}
		// Nenhuma marca para a ficha: nunca esteve morta nesta partida.
		if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
			t.Fatalf("PersistMatchEnd: %v", err)
		}
		if at := deadAtOf(t, pool, fx.victimSheet); at == nil || !at.UTC().Equal(manual) {
			t.Errorf("dead_at = %v, want the manual %v", at, manual)
		}
	})
}

// A cobrança que um fim de round não gravou (I-1) vai na transação do fim da partida, inteira: o
// livro e o teste automático; e a mesma cobrança de novo (um retry) não duplica nada.
func TestPersistMatchEndWritesThePendingCharge(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	repo := roundrepo.NewRepository(pool)
	ctx := context.Background()
	pgtest.TruncateAll(t, pool)
	fx := newMatchEndFixture(t, pool, repo, false)
	at := time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC)
	tick := uuid.New()
	end := fx.data.End
	ch := statustick.Charge{
		ID: tick, MatchID: fx.matchUUID, SceneID: end.Scene.GetID(), RoundID: end.Round.GetID(),
		Cause: statustick.CauseRound, From: at, To: at.Add(time.Second), CreatedAt: at,
		Characters: []statustick.CharacterCharge{{CharacterID: fx.victimSheet, Losses: []statustick.Loss{{At: at.Add(time.Second), HP: 1}}}},
	}
	ck := skilltest.Check{
		ID: uuid.New(), CharacterID: fx.victimSheet, Origin: skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: tick},
		Subject: skilltest.Subject{Skill: enum.Tenacity}, Producer: skilltest.ProducerSystem,
		State: skilltest.StateRolled, Display: skilltest.DisplayAfterRoll, NoDifficulty: true,
		Cause: skilltest.CauseRound, ResolvedAt: &at,
	}
	fx.data.Automatic = appmatch.AutomaticWrites{MatchID: fx.matchUUID, Charges: []statustick.Charge{ch}, Tests: []skilltest.Check{ck}}

	if err := repo.PersistMatchEnd(ctx, fx.data); err != nil {
		t.Fatalf("PersistMatchEnd: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_ticks WHERE uuid = $1`, tick).Scan(&n); err != nil || n != 1 {
		t.Fatalf("status_ticks rows = %d (%v), want 1", n, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM skill_tests WHERE uuid = $1 AND tick_uuid = $2`, ck.ID, tick).Scan(&n); err != nil || n != 1 {
		t.Fatalf("automatic skill test rows = %d (%v), want 1 in the tick", n, err)
	}
	// O retry da mesma unidade (outro gravador depois de um commit cuja resposta se perdeu).
	if err := pgskilltest.NewRepository(pool).Write(ctx, nil, nil, nil, fx.data.Automatic); err != nil {
		t.Fatalf("skill test Write retry: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM status_ticks WHERE match_uuid = $1`, fx.matchUUID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("status_ticks rows after the retry = %d (%v), want 1", n, err)
	}
}
