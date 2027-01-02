package round

import (
	"context"
	"fmt"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// O gravador usa a transação de quem pediu o par, inclusive em PersistTurnClose.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// EnsureSceneAndRound writes the scene and the round as rows, if they are not rows yet
// (spec §4.5, §4.8). Idempotent: calling it any number of times for the same pair writes each
// once, and a later PersistTurnClose of the same round — which runs these same two inserts —
// does not fail over them either.
//
// It exists because the scene and round used to become rows only when their first turn
// closed, and both are now rows from the moment they are born (start_match, rehydration,
// change_scene, a round closing and the next one opening) — master_actions and match_events
// reference both.
//
// On conflict the scene only gains a finished_at (and the story times and final description of
// its close) it did not have yet; the round refreshes its
// mode (and likewise gains a missing finished_at — see below). Being a row from birth
// means a round is written in the regime it was born in, and the master may switch it after
// that: the change_round_mode arm calls this again, and a turn closing does too, so the row
// always carries the regime the round was last seen in — what the history's round.mode says.
// Which regime it passed through, and when, is match_events' job (roundModeChanged).
//
// Both carry finished_at when the entity already has one, and a finish already on the row is
// never moved (COALESCE keeps the first). A round whose birth write failed and that nothing
// else marked as a row is closed in memory when no action can still pay its price; its last
// turn's PersistTurnClose (or PersistRoundClose) is then its first write, and it must land
// closed — or the scene would carry two open rounds, it and the one born right after.
func (r *Repository) EnsureSceneAndRound(
	ctx context.Context, matchUUID uuid.UUID, sc *sceneentity.Scene, rd *roundentity.Round,
) error {
	// A retomada busca uma cena com round aberto. Se a gravação for
	// interrompida entre os dois INSERTs, uma cena isolada ficaria órfã.
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("EnsureSceneAndRound begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := ensureSceneAndRound(ctx, tx, matchUUID, sc, rd); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("EnsureSceneAndRound commit: %w", err)
	}
	return nil
}

func ensureSceneAndRound(
	ctx context.Context, q execer, matchUUID uuid.UUID, sc *sceneentity.Scene, rd *roundentity.Round,
) error {
	if sc == nil || rd == nil {
		return fmt.Errorf("EnsureSceneAndRound: scene and round are required")
	}
	_, err := q.Exec(ctx,
		`INSERT INTO scenes (uuid, match_uuid, category, brief_initial_description, created_at, finished_at,
		                     story_started_at, story_finished_at, brief_final_description)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 ON CONFLICT (uuid) DO UPDATE SET
		   finished_at = COALESCE(scenes.finished_at, EXCLUDED.finished_at),
		   story_started_at = COALESCE(scenes.story_started_at, EXCLUDED.story_started_at),
		   story_finished_at = COALESCE(scenes.story_finished_at, EXCLUDED.story_finished_at),
		   brief_final_description = COALESCE(scenes.brief_final_description, EXCLUDED.brief_final_description)`,
		sc.GetID(), matchUUID, string(sc.GetCategory()), sc.BriefInitialDescription, sc.GetCreatedAt(),
		sc.GetFinishedAt(), sc.GetStoryStartedAt(), sc.GetStoryFinishedAt(), sc.BriefFinalDescription,
	)
	if err != nil {
		return fmt.Errorf("insert scene: %w", err)
	}

	_, err = q.Exec(ctx,
		`INSERT INTO rounds (uuid, scene_uuid, mode, created_at, finished_at, counted, drained)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 ON CONFLICT (uuid) DO UPDATE SET
		   mode = EXCLUDED.mode,
		   finished_at = COALESCE(rounds.finished_at, EXCLUDED.finished_at),
		   counted = rounds.counted OR EXCLUDED.counted,
		   drained = rounds.drained OR EXCLUDED.drained`,
		rd.GetID(), sc.GetID(), string(rd.GetMode()), rd.GetCreatedAt(), rd.GetFinishedAt(),
		rd.IsCounted(), rd.IsDrained(),
	)
	if err != nil {
		return fmt.Errorf("insert round: %w", err)
	}
	// O round livre não trava ninguém por empate: os da batalha que acabou nele não voltam num
	// reinício, mesmo que outra comece no mesmo round.
	if rd.GetMode() == enum.Free {
		if _, err := q.Exec(ctx,
			`UPDATE turns SET tied_holds = NULL WHERE round_uuid = $1 AND tied_holds IS NOT NULL`, rd.GetID(),
		); err != nil {
			return fmt.Errorf("forget hold ties: %w", err)
		}
	}
	return nil
}
