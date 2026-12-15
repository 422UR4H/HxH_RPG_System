//go:build integration

package pgtest

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const defaultTestDatabaseURL = "postgres://postgres:postgres@localhost:5432/hxh_rpg_test?sslmode=disable"

func GetDatabaseURL() string {
	if url := os.Getenv("TEST_DATABASE_URL"); url != "" {
		return url
	}
	return defaultTestDatabaseURL
}

func SetupTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()

	dbURL := GetDatabaseURL()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("failed to connect to test database: %v", err)
	}

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("failed to ping test database: %v (is PostgreSQL running? try: docker compose up -d)", err)
	}

	runMigrations(t, dbURL)
	TruncateAll(t, pool)

	return pool
}

func runMigrations(t *testing.T, dbURL string) {
	t.Helper()

	db, err := sql.Open("pgx", dbURL)
	if err != nil {
		t.Fatalf("failed to open DB for migrations: %v", err)
	}
	defer db.Close() //nolint:errcheck

	migrationsDir := findMigrationsDir()
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("failed to set goose dialect: %v", err)
	}
	if err := goose.Up(db, migrationsDir); err != nil {
		t.Fatalf("failed to run migrations: %v", err)
	}
}

// MigrateTo leva o banco de teste até a versão dada do goose, para cima ou para baixo. Serve ao
// teste de uma migração de dados: desce para antes dela, grava linhas no formato antigo e sobe.
// Quem desce precisa subir de volta (t.Cleanup com MigrateTo(t, math.MaxInt64)), senão os
// pacotes seguintes acham o banco velho.
func MigrateTo(t *testing.T, version int64) {
	t.Helper()
	db, err := sql.Open("pgx", GetDatabaseURL())
	if err != nil {
		t.Fatalf("failed to open DB for migrations: %v", err)
	}
	defer db.Close() //nolint:errcheck

	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("failed to set goose dialect: %v", err)
	}
	current, err := goose.GetDBVersion(db)
	if err != nil {
		t.Fatalf("failed to read goose version: %v", err)
	}
	switch {
	case current > version:
		err = goose.DownTo(db, findMigrationsDir(), version)
	case current < version:
		err = goose.UpTo(db, findMigrationsDir(), version)
	}
	if err != nil {
		t.Fatalf("failed to migrate to %d: %v", version, err)
	}
}

func findMigrationsDir() string {
	// All integration test packages are at internal/gateway/pg/<pkg>/,
	// so migrations is always 4 levels up from the test working directory.
	return "../../../../migrations"
}

func TruncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()

	_, err := pool.Exec(ctx, `
		TRUNCATE TABLE match_boards, match_events, master_actions, cancelled_actions,
			actions, turns, rounds, scenes,
			enrollments, submissions, sessions,
			match_participants, matches, maps, campaigns, scenarios,
			joint_proficiencies, proficiencies, character_profiles,
			character_sheets, users
		CASCADE
	`)
	if err != nil {
		t.Fatalf("failed to truncate tables: %v", err)
	}
}

func InsertTestUser(t *testing.T, pool *pgxpool.Pool, nick, email, password string) string {
	t.Helper()
	ctx := context.Background()

	var userUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO users (nick, email, password) VALUES ($1, $2, $3) RETURNING uuid`,
		nick, email, password,
	).Scan(&userUUID)
	if err != nil {
		t.Fatalf("failed to insert test user: %v", err)
	}
	return userUUID
}

func InsertTestScenario(t *testing.T, pool *pgxpool.Pool, userUUID, name string) string {
	t.Helper()
	ctx := context.Background()

	var scenarioUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO scenarios (user_uuid, name, description) VALUES ($1, $2, $3) RETURNING uuid`,
		userUUID, name, "Test scenario description",
	).Scan(&scenarioUUID)
	if err != nil {
		t.Fatalf("failed to insert test scenario: %v", err)
	}
	return scenarioUUID
}

func InsertTestCampaign(t *testing.T, pool *pgxpool.Pool, masterUUID, name string) string {
	t.Helper()
	ctx := context.Background()

	var campaignUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO campaigns (master_uuid, name, story_start_at)
		 VALUES ($1, $2, $3) RETURNING uuid`,
		masterUUID, name, time.Now(),
	).Scan(&campaignUUID)
	if err != nil {
		t.Fatalf("failed to insert test campaign: %v", err)
	}
	return campaignUUID
}

func InsertTestMatch(t *testing.T, pool *pgxpool.Pool, masterUUID, campaignUUID, title string) string {
	t.Helper()
	ctx := context.Background()

	var matchUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO matches (master_uuid, campaign_uuid, title, game_scheduled_at, story_start_at)
		 VALUES ($1, $2, $3, $4, $5) RETURNING uuid`,
		masterUUID, campaignUUID, title, time.Now().Add(24*time.Hour), time.Now(),
	).Scan(&matchUUID)
	if err != nil {
		t.Fatalf("failed to insert test match: %v", err)
	}
	return matchUUID
}

func InsertTestEnrollment(t *testing.T, pool *pgxpool.Pool, matchUUID, sheetUUID, status string) string {
	t.Helper()
	ctx := context.Background()

	var enrollmentUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO enrollments (uuid, match_uuid, character_sheet_uuid, status, created_at)
		 VALUES (gen_random_uuid(), $1, $2, $3, $4) RETURNING uuid`,
		matchUUID, sheetUUID, status, time.Now(),
	).Scan(&enrollmentUUID)
	if err != nil {
		t.Fatalf("failed to insert test enrollment: %v", err)
	}
	return enrollmentUUID
}

func InsertTestMatchParticipant(
	t *testing.T, pool *pgxpool.Pool,
	matchUUID, sheetUUID string, joinedAt time.Time,
) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var participantUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO match_participants
		 (uuid, match_uuid, character_sheet_uuid, joined_at, created_at, updated_at)
		 VALUES (gen_random_uuid(), $1, $2, $3, $4, $5) RETURNING uuid`,
		matchUUID, sheetUUID, joinedAt, now, now,
	).Scan(&participantUUID)
	if err != nil {
		t.Fatalf("failed to insert test match participant: %v", err)
	}
	return participantUUID
}

func InsertTestCharacterSheet(t *testing.T, pool *pgxpool.Pool, playerUUID *string, masterUUID *string, campaignUUID *string, nick string) string {
	t.Helper()
	ctx := context.Background()

	var sheetUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO character_sheets (player_uuid, master_uuid, campaign_uuid, category_name)
		 VALUES ($1, $2, $3, 'Reinforcement') RETURNING uuid`,
		playerUUID, masterUUID, campaignUUID,
	).Scan(&sheetUUID)
	if err != nil {
		t.Fatalf("failed to insert test character sheet: %v", err)
	}

	birthday := time.Date(0, 5, 15, 0, 0, 0, 0, time.UTC)
	_, err = pool.Exec(ctx,
		`INSERT INTO character_profiles (character_sheet_uuid, nickname, fullname, alignment, character_class, birthday, age)
		 VALUES ($1, $2, $3, 'Neutral', 'Swordsman', $4, 20)`,
		sheetUUID, nick, nick+" FullName", birthday,
	)
	if err != nil {
		t.Fatalf("failed to insert test character profile: %v", err)
	}
	return sheetUUID
}

func InsertTestMap(t *testing.T, pool *pgxpool.Pool, campaignUUID, name string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var mapUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO maps (campaign_uuid, name, description, grid, pieces, walls, decorations, items, created_at, updated_at)
		 VALUES ($1, $2, $3, '{"kind":"square","cols":25,"rows":25,"cell_size":64,"skew_ratio":1,"rotation":0,"color":"#ffffff","opacity":0.5,"line_style":"solid"}',
		         '[]', '[]', '[]', '[]', $4, $5)
		 RETURNING uuid`,
		campaignUUID, name, "Test map description", now, now,
	).Scan(&mapUUID)
	if err != nil {
		t.Fatalf("failed to insert test map: %v", err)
	}
	return mapUUID
}

func InsertTestScene(t *testing.T, pool *pgxpool.Pool, matchUUID, category string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var sceneUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO scenes (match_uuid, category, brief_initial_description, created_at)
		 VALUES ($1, $2, $3, $4) RETURNING uuid`,
		matchUUID, category, "test scene", now,
	).Scan(&sceneUUID)
	if err != nil {
		t.Fatalf("failed to insert test scene: %v", err)
	}
	return sceneUUID
}

func InsertTestRound(t *testing.T, pool *pgxpool.Pool, sceneUUID, mode string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var roundUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO rounds (scene_uuid, mode, created_at) VALUES ($1, $2, $3) RETURNING uuid`,
		sceneUUID, mode, now,
	).Scan(&roundUUID)
	if err != nil {
		t.Fatalf("failed to insert test round: %v", err)
	}
	return roundUUID
}

func InsertTestTurn(t *testing.T, pool *pgxpool.Pool, roundUUID string) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now()

	var turnUUID string
	err := pool.QueryRow(ctx,
		`INSERT INTO turns (round_uuid, created_at, finished_at) VALUES ($1, $2, $3) RETURNING uuid`,
		roundUUID, now, now,
	).Scan(&turnUUID)
	if err != nil {
		t.Fatalf("failed to insert test turn: %v", err)
	}
	return turnUUID
}
