//go:build integration

package pgmatchmap_test

import (
	"context"
	"errors"
	"testing"
	"time"

	matchmapuc "github.com/422UR4H/HxH_RPG_System/internal/application/matchmap"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	fogentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/fog"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgmatchmap "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchmap"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/google/uuid"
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
