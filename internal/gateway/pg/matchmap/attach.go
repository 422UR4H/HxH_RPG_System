package pgmatchmap

import (
	"context"
	"errors"
	"fmt"
	"time"

	matchmapuc "github.com/422UR4H/HxH_RPG_System/internal/application/matchmap"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/matchmap/entity"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// lockLobby serializes a lobby edit with starting the match.
func lockLobby(ctx context.Context, tx pgx.Tx, id uuid.UUID) (uuid.UUID, error) {
	var campaign uuid.UUID
	var started bool
	err := tx.QueryRow(ctx, "SELECT campaign_uuid,game_start_at IS NOT NULL FROM matches WHERE uuid=$1 FOR UPDATE", id).Scan(&campaign, &started)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, matchmapuc.ErrMatchNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if started {
		return uuid.Nil, matchmapuc.ErrMatchAlreadyStarted
	}
	return campaign, nil
}

func (r *Repository) AttachMap(ctx context.Context, id, mid uuid.UUID, src *uuid.UUID) (*entity.MatchMap, error) {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if src != nil {
		// A exclusão trava a campanha antes das partidas. Proteja a mesma
		// chave antes do destino para a exclusão não se interpor entre ele
		// e a origem. O encerramento ainda pode avançar a data da campanha.
		if _, err := tx.Exec(ctx, `
			SELECT 1 FROM campaigns
			WHERE uuid = (SELECT campaign_uuid FROM matches WHERE uuid = $1)
			FOR KEY SHARE`, id); err != nil {
			return nil, fmt.Errorf("lock campaign for board inheritance: %w", err)
		}
	}
	campaign, err := lockLobby(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	var same bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM match_maps WHERE match_uuid=$1 AND map_uuid=$2)
        FROM maps WHERE uuid=$2 AND campaign_uuid=$3 FOR KEY SHARE`, id, mid, campaign).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, matchmapuc.ErrMapNotFound
	}
	if err != nil {
		return nil, err
	}
	boards := pgmatchboard.NewRepository(tx)
	if src != nil {
		if *src == id {
			return nil, matchmapuc.ErrSourceMatchIsTheSameMatch
		}
		// Hold the source stable across the active-map check and copy.
		var sc uuid.UUID
		err = tx.QueryRow(ctx, "SELECT campaign_uuid FROM matches WHERE uuid=$1 FOR SHARE", *src).Scan(&sc)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, matchmapuc.ErrMatchNotFound
		}
		if err != nil {
			return nil, err
		}
		if sc != campaign {
			return nil, matchmapuc.ErrSourceMatchNotInCampaign
		}
		current, err := boards.Get(ctx, *src)
		if err != nil {
			return nil, err
		}
		if current == nil {
			return nil, matchmapuc.ErrSourceMatchHasNoBoard
		}
		if current.MapUUID != mid {
			return nil, matchmapuc.ErrSourceMatchOnAnotherMap
		}
		if err := boards.Copy(ctx, *src, id); err != nil {
			return nil, err
		}
	} else if !same {
		if err := boards.Clear(ctx, id); err != nil {
			return nil, err
		}
	}
	var attachedAt time.Time
	err = tx.QueryRow(ctx, `
        INSERT INTO match_maps (match_uuid,map_uuid,attached_at) VALUES ($1,$2,$3)
        ON CONFLICT (match_uuid) DO UPDATE SET map_uuid=EXCLUDED.map_uuid,attached_at=EXCLUDED.attached_at
        RETURNING attached_at`, id, mid, time.Now()).Scan(&attachedAt)
	if err != nil {
		return nil, fmt.Errorf("attach match map: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &entity.MatchMap{MatchUUID: id.String(), MapUUID: mid.String(), AttachedAt: attachedAt}, nil
}
