//go:build integration

package pgmatchmap_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaign "github.com/422UR4H/HxH_RPG_System/internal/application/campaign"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	matchmapuc "github.com/422UR4H/HxH_RPG_System/internal/application/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	pgcampaign "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pground "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestInheritEveryVisitedBoard(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "gm-inherit", "gm-inherit@test.com", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
	src := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Source"))
	dst := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Destination"))
	newMap := func(name string) uuid.UUID { return uuid.MustParse(pgtest.InsertTestMap(t, pool, camp, name)) }
	a, b, c := newMap("Cliff"), newMap("Forest"), newMap("Hotel")
	maps := pgmatchmap.NewRepository(pool)
	boards := pgmatchboard.NewRepository(pool)
	fogRepo := fog.NewPlayerMemoryRepository(pool)
	player := uuid.New()
	save := func(id, mid uuid.UUID, wall string) {
		t.Helper()
		if err := boards.Save(ctx, &matchboard.Board{MatchUUID: id, MapUUID: mid, Grid: mapentity.DefaultGrid(), Walls: []mapentity.WallSegment{{ID: wall}}}); err != nil {
			t.Fatal(err)
		}
		if err := fogRepo.Upsert(ctx, fogentity.PlayerMemory{PlayerID: player, MatchID: id, MapID: mid, Seen: map[fogentity.FeatureRef]struct{}{{Kind: fogentity.FeatureWall, ID: wall}: {}}}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(mid uuid.UUID, wall string) {
		t.Helper()
		board, err := boards.GetByMap(ctx, dst, mid)
		if err != nil {
			t.Fatal(err)
		}
		mem, err := fogRepo.FindByMatchMap(ctx, dst, mid)
		if err != nil {
			t.Fatal(err)
		}
		if wall == "" {
			if board != nil || len(mem) != 0 {
				t.Fatalf("residue %v %v", board, mem)
			}
			return
		}
		if board == nil || len(board.Walls) != 1 || board.Walls[0].ID != wall || len(mem) != 1 || !mem[0].Has(fogentity.FeatureWall, wall) {
			t.Fatalf("want %s got %v %v", wall, board, mem)
		}
	}
	if _, err := maps.AttachMap(ctx, src, a, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := maps.AttachMap(ctx, dst, c, nil); err != nil {
		t.Fatal(err)
	}
	save(src, a, "A")
	save(src, b, "B")
	save(dst, c, "C")
	if _, err := pool.Exec(ctx, "UPDATE matches SET game_start_at=$2,active_map_uuid=$3 WHERE uuid=$1", src, time.Now(), b); err != nil {
		t.Fatal(err)
	}
	if mm, err := maps.GetMatchMap(ctx, src); err != nil || mm.MapUUID != a.String() || mm.ActiveMapUUID != b.String() {
		t.Fatalf("initial/active %+v %v", mm, err)
	}
	if _, err := maps.AttachMap(ctx, dst, a, &src); !errors.Is(err, matchmapuc.ErrSourceMatchOnAnotherMap) {
		t.Fatal(err)
	}
	check(c, "C")
	if _, err := maps.AttachMap(ctx, dst, b, &src); err != nil {
		t.Fatal(err)
	}
	save(src, a, "edited")
	check(a, "A")
	check(b, "B")
	check(c, "")
	if _, err := maps.AttachMap(ctx, dst, b, nil); err != nil {
		t.Fatal(err)
	}
	check(a, "A")
	if _, err := maps.AttachMap(ctx, dst, b, &src); err != nil {
		t.Fatal(err)
	}
	check(a, "edited")
	if _, err := maps.AttachMap(ctx, dst, c, nil); err != nil {
		t.Fatal(err)
	}
	check(a, "")
	check(b, "")
	save(dst, c, "C")
	if err := maps.DetachMap(ctx, dst); err != nil {
		t.Fatal(err)
	}
	check(c, "")
}

func TestLobbyWriteRequiresOriginalAttachment(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	ctx := context.Background()
	master := pgtest.InsertTestUser(t, pool, "old-lobby", "old-lobby@example.org", "pass")
	camp := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
	id := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Lobby"))
	mid := uuid.MustParse(pgtest.InsertTestMap(t, pool, camp, "Forest"))
	links := pgmatchmap.NewRepository(pool)
	boards := pgmatchboard.NewRepository(pool)
	if _, err := links.AttachMap(ctx, id, mid, nil); err != nil {
		t.Fatal(err)
	}
	mm, err := links.GetMatchMap(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	b := &matchboard.Board{MatchUUID: id, MapUUID: mid, Grid: mapentity.DefaultGrid(), LobbyAttachedAt: mm.AttachedAt}
	if err := boards.Save(ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := links.DetachMap(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := links.AttachMap(ctx, id, mid, nil); err != nil {
		t.Fatal(err)
	}
	if err := boards.Save(ctx, b); err == nil {
		t.Fatal("accepted stale lobby save")
	}
	if got, err := boards.GetByMap(ctx, id, mid); err != nil || got != nil {
		t.Fatal("stale board recreated")
	}
}

// A cópia segura o destino enquanto espera o mapa ou a origem. A exclusão
// precisa esperar a cópia ou recusar uma campanha cuja partida já começou.
func TestCampaignDeletionDuringBoardInheritance(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	maps := pgmatchmap.NewRepository(pool)
	boards := pgmatchboard.NewRepository(pool)
	matches := pgmatch.NewRepository(pool)
	attach := matchmapuc.NewAttachMatchMapUC(maps, matches, boards)
	remove := appcampaign.NewDeleteCampaignUC(pgcampaign.NewRepository(pool))

	for _, tc := range []struct {
		name            string
		started, ending bool
	}{
		{name: "two lobbies"},
		{name: "another match started", started: true},
		{name: "source match ending", started: true, ending: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			master := pgtest.InsertTestUser(t, pool, "gm", "gm@test.com", "pass")
			camp := pgtest.InsertTestCampaign(t, pool, master, "Campaign")
			src := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "First"))
			dst := uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Second"))
			// Na disputa entre duas salas, forçamos a exclusão a visitar a origem primeiro.
			if src.String() > dst.String() {
				src, dst = dst, src
			}
			mid := uuid.MustParse(pgtest.InsertTestMap(t, pool, camp, "Forest"))
			if _, err := maps.AttachMap(ctx, src, mid, nil); err != nil {
				t.Fatal(err)
			}
			board := &matchboard.Board{MatchUUID: src, MapUUID: mid, Grid: mapentity.DefaultGrid(), Walls: []mapentity.WallSegment{{ID: "gate"}}}
			if err := boards.Save(ctx, board); err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC().Truncate(time.Microsecond)
			npc := pgtest.InsertTestCharacterSheet(t, pool, nil, &master, &camp, "Guard")
			pgtest.InsertTestMatchParticipant(t, pool, src.String(), npc, now)
			if tc.started {
				started := src
				if !tc.ending {
					started = uuid.MustParse(pgtest.InsertTestMatch(t, pool, master, camp, "Started"))
				}
				if err := matches.StartMatch(ctx, started, now); err != nil {
					t.Fatal(err)
				}
			}

			hold, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = hold.Rollback(context.Background()) }()
			blocker := int(hold.Conn().PgConn().PID())
			var ended chan error
			if tc.ending {
				// Pause o encerramento depois que ele travou a origem, antes de atualizar a campanha.
				if _, err := hold.Exec(ctx, "SELECT 1 FROM character_sheets WHERE uuid=$1 FOR UPDATE", npc); err != nil {
					t.Fatal(err)
				}
				ended = make(chan error, 1)
				end := sourceMatchEnd(src, uuid.MustParse(npc), now)
				go func() { ended <- pground.NewRepository(pool).PersistMatchEnd(ctx, end) }()
				blocker, err = waitForBlockedRequest(ctx, hold, blocker, ended)
				if err != nil || blocker == 0 {
					t.Fatalf("expected end to wait for the sheet: %v", err)
				}
			} else if _, err := hold.Exec(ctx, "SELECT 1 FROM maps WHERE uuid=$1 FOR UPDATE", mid); err != nil {
				t.Fatal(err)
			}
			gm, campaign := uuid.MustParse(master), uuid.MustParse(camp)
			copied := make(chan error, 1)
			go func() {
				_, err := attach.Attach(ctx, &matchmapuc.AttachMatchMapInput{RequesterUUID: gm, MatchUUID: dst, MapUUID: mid, InheritBoardFromMatchUUID: &src})
				copied <- err
			}()
			copyPID, err := waitForBlockedRequest(ctx, hold, blocker, copied)
			if err != nil || copyPID == 0 {
				t.Fatalf("expected copy to wait for the lock: %v", err)
			}
			deleted := make(chan error, 1)
			go func() {
				deleted <- remove.Delete(ctx, &appcampaign.DeleteCampaignInput{CampaignUUID: campaign, MasterUUID: gm})
			}()
			deletePID, deleteErr := waitForBlockedRequest(ctx, hold, copyPID, deleted)
			if err := hold.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if ended != nil {
				if err := <-ended; err != nil {
					t.Errorf("end: %v", err)
				}
			}
			if err := <-copied; err != nil {
				t.Errorf("copy: %v", err)
			}
			if deletePID != 0 {
				deleteErr = <-deleted
			}
			var want error
			if tc.started {
				want = appcampaign.ErrCampaignHasStartedMatch
			}
			if !errors.Is(deleteErr, want) {
				t.Errorf("delete: %v, want %v", deleteErr, want)
			}
			var present bool
			err = pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM campaigns WHERE uuid=$1)", campaign).Scan(&present)
			if err != nil || present != tc.started {
				t.Errorf("campaign present %t, want %t: %v", present, tc.started, err)
			}
			if tc.started {
				b, err := boards.Get(ctx, dst)
				if err != nil || b == nil || len(b.Walls) != 1 || b.Walls[0].ID != "gate" {
					t.Errorf("inherited board %+v: %v", b, err)
				}
			}
		})
	}
}

func sourceMatchEnd(src, npc uuid.UUID, start time.Time) appmatch.MatchEndData {
	finish := start.Add(time.Hour)
	sc := scene.ReconstructScene(uuid.New(), enum.Roleplay, "Forest", start)
	rd := round.ReconstructRound(uuid.New(), enum.Free, start, false, false)
	sc.Close(finish)
	sc.SetStoryFinishedAt(finish)
	rd.Close(finish)
	return appmatch.MatchEndData{
		MatchUUID: src, GameEndAt: finish, StoryAt: finish,
		End:       appmatch.RoundEnd{Scene: sc, Round: rd},
		Clock:     clock.Snapshot{StoryAt: &finish, LimitAt: &finish, LimitReason: clock.LimitScene},
		DeadMarks: []appmatch.DeadMark{{SheetID: npc, Dead: true}},
	}
}

// Aguarda a dependência observada pelo banco ou a resposta, caso o pedido
// termine sem esperar (por exemplo, a recusa de uma campanha já iniciada).
func waitForBlockedRequest(ctx context.Context, tx pgx.Tx, blocker int, done <-chan error) (int, error) {
	for {
		select {
		case err := <-done:
			return 0, err
		default:
		}
		var pid int
		err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT pid FROM pg_locks
			WHERE NOT granted AND $1 = ANY(pg_blocking_pids(pid)) LIMIT 1),0)`, blocker).Scan(&pid)
		if err != nil || pid != 0 {
			return pid, err
		}
		time.Sleep(time.Millisecond)
	}
}
