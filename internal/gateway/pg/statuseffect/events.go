package pgstatuseffect

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// snapshotRow é o efeito como o evento o guarda (status_effect_events.snapshot): o mesmo
// formato de parâmetros de character_status_effects, mais a identidade do efeito.
type snapshotRow struct {
	ID          uuid.UUID       `json:"id"`
	CharacterID uuid.UUID       `json:"characterId"`
	Kind        string          `json:"kind"`
	Sense       string          `json:"sense,omitempty"`
	Aptitude    string          `json:"aptitude,omitempty"`
	Params      json.RawMessage `json:"params"`
	Alias       string          `json:"alias,omitempty"`
	AppliedAt   time.Time       `json:"appliedAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

func encodeSnapshot(e statuseffect.Effect) ([]byte, error) {
	params, err := encodeParams(e.Params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(snapshotRow{

		ID: e.ID, CharacterID: e.CharacterID, Kind: string(e.Kind), Sense: string(e.Sense),
		Aptitude: string(e.Aptitude), Params: params, Alias: e.Alias,
		AppliedAt: e.AppliedAt, UpdatedAt: e.UpdatedAt,
	})
}

func decodeSnapshot(raw []byte) (statuseffect.Effect, error) {
	var row snapshotRow
	if err := json.Unmarshal(raw, &row); err != nil {
		return statuseffect.Effect{}, err
	}

	e := statuseffect.Effect{
		ID: row.ID, CharacterID: row.CharacterID, Kind: statuseffect.Kind(row.Kind),
		Sense: statuseffect.Sense(row.Sense), Aptitude: statuseffect.Aptitude(row.Aptitude),
		Alias: row.Alias, AppliedAt: row.AppliedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC(),
	}
	var err error
	if e.Params, err = decodeParams(statuseffect.Kind(row.Kind), row.Params); err != nil {
		return statuseffect.Effect{}, fmt.Errorf("params: %w", err)
	}
	return e, nil
}

// insertEvent é idempotente. Só o primeiro INSERT grava os leitores. A trava
// compartilhada serializa o carimbo com a revelação pública desse efeito.
func insertEvent(ctx context.Context, tx pgx.Tx, op statuseffect.Write) error {
	ev, e := op.Event, op.Effect
	snapshot, err := encodeSnapshot(e)
	if err != nil {
		return fmt.Errorf("codificar o evento %s: %w", ev.ID, err)
	}
	if err := LockVisibility(ctx, tx, e.ID); err != nil {
		return err
	}
	mode, players := audienceOf(e.Audience)
	at := ev.HappenedAt.UTC().Truncate(time.Microsecond)
	const q = `
		INSERT INTO status_effect_events
			(uuid,effect_uuid,character_sheet_uuid,match_uuid,scene_uuid,round_uuid,turn_uuid,action_uuid,
			 change,snapshot,happened_at,tick_uuid,audience_mode,lists_everyone,holder_recorded,
			 controller_recorded,holder_hidden_by,controller_hidden_by,revealed)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,
		    EXISTS (SELECT FROM status_effect_reveals WHERE effect_uuid=$2 AND revealed_at >= $11)
		WHERE EXISTS (SELECT FROM character_sheets WHERE uuid=$3)
		  AND EXISTS (SELECT FROM matches WHERE uuid=$4)
		ON CONFLICT(uuid) DO NOTHING RETURNING revealed`
	var published bool
	err = tx.QueryRow(ctx, q, ev.ID, e.ID, e.CharacterID, ev.MatchID, ev.SceneID, ev.RoundID, ev.TurnID, ev.ActionID,
		string(ev.Change), snapshot, at, ev.TickID, mode, ev.Listing.Everyone, ev.HolderViewers != nil,
		ev.ControllerViewers != nil, ev.HolderHiddenBy, ev.ControllerHiddenBy).Scan(&published)
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("gravar evento %s: %w", ev.ID, err)
	}
	var seen, blocked, blockers []uuid.UUID
	if !published {
		for id := range ev.Views {
			seen = append(seen, id)
		}
		for id, effect := range ev.HiddenFrom {
			blocked = append(blocked, id)
			blockers = append(blockers, effect)
		}
	}
	_, err = tx.Exec(ctx, `SELECT write_event_viewers($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		ev.ID, ev.MatchID, at, seen, blocked, blockers, players, ev.Listing.Players, ev.HolderViewers, ev.ControllerViewers)
	if err != nil {
		return fmt.Errorf("gravar leitores do evento %s: %w", ev.ID, err)
	}
	return nil
}

// ListDeathRemovals lê só as fichas com remoção de Morto. O evento de remoção
// guarda o tipo mesmo quando a aplicação aconteceu em outra partida.
func (r *Repository) ListDeathRemovals(ctx context.Context, matchUUID uuid.UUID, sheetUUIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(sheetUUIDs) == 0 {
		return nil, nil
	}
	const q = `
		SELECT DISTINCT character_sheet_uuid
		FROM status_effect_events
		WHERE match_uuid = $1 AND character_sheet_uuid = ANY($2)
		  AND change = 'removed' AND snapshot->>'kind' = 'dead'`
	rows, err := r.q.Query(ctx, q, matchUUID, sheetUUIDs)
	if err != nil {
		return nil, fmt.Errorf("consultar remoções de Morto na partida %s: %w", matchUUID, err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("ler remoções de Morto na partida %s: %w", matchUUID, err)
	}
	return ids, nil
}

// ListEventsByMatch agrega os papéis por evento na própria consulta. Uma linha
// de bloqueio não concede visão. A presença do registro distingue [] de nil.
func (r *Repository) ListEventsByMatch(ctx context.Context, matchUUID uuid.UUID) ([]statuseffect.EventRecord, error) {
	const q = `
		SELECT e.uuid,e.effect_uuid,e.character_sheet_uuid,e.match_uuid,e.scene_uuid,e.round_uuid,e.turn_uuid,
		       e.action_uuid,e.change,e.snapshot,e.happened_at,e.tick_uuid,e.audience_mode,e.lists_everyone,
		       e.holder_recorded,e.controller_recorded,e.holder_hidden_by,e.controller_hidden_by,e.revealed,
		       EXISTS (SELECT 1 FROM actions a WHERE a.uuid=e.action_uuid AND a.turn_uuid=e.turn_uuid),
		       array_agg(v.player_uuid ORDER BY v.audience_pos) FILTER(WHERE v.audience_pos IS NOT NULL),
		       array_agg(v.player_uuid ORDER BY v.listing_pos) FILTER(WHERE v.listing_pos IS NOT NULL),
		       array_agg(v.player_uuid ORDER BY v.holder_pos) FILTER(WHERE v.holder_pos IS NOT NULL),
		       array_agg(v.player_uuid ORDER BY v.controller_pos) FILTER(WHERE v.controller_pos IS NOT NULL),
		       array_agg(v.player_uuid) FILTER(WHERE v.granted_at<=e.happened_at),
		       jsonb_object_agg(v.player_uuid,v.hidden_by) FILTER(WHERE v.hidden_by IS NOT NULL)
		FROM status_effect_events e LEFT JOIN status_event_viewers v ON v.event_uuid=e.uuid
		WHERE e.match_uuid=$1 GROUP BY e.uuid ORDER BY e.happened_at,e.seq`
	rows, err := r.q.Query(ctx, q, matchUUID)
	if err != nil {
		return nil, fmt.Errorf("listar eventos: %w", err)
	}
	defer rows.Close()
	out := []statuseffect.EventRecord{}
	for rows.Next() {
		var ev statuseffect.Event
		var effectID, sheetID uuid.UUID
		var change, mode string
		var snapshot, hidden []byte
		var audience, listing, holders, controllers, seen []uuid.UUID
		var hasHolder, hasController, anchorStored bool
		if err := rows.Scan(&ev.ID, &effectID, &sheetID, &ev.MatchID, &ev.SceneID, &ev.RoundID, &ev.TurnID,
			&ev.ActionID, &change, &snapshot, &ev.HappenedAt, &ev.TickID, &mode, &ev.Listing.Everyone,
			&hasHolder, &hasController, &ev.HolderHiddenBy, &ev.ControllerHiddenBy, &ev.Revealed, &anchorStored,
			&audience, &listing, &holders, &controllers, &seen, &hidden); err != nil {
			return nil, fmt.Errorf("ler evento: %w", err)
		}
		e, err := decodeSnapshot(snapshot)
		if err != nil {
			log.Printf("evento de status %s da partida %s ilegível: %v", ev.ID, matchUUID, err)
			continue
		}
		e.ID, e.CharacterID = effectID, sheetID
		e.Audience = readAudience(mode, append([]uuid.UUID{}, audience...))
		ev.Change = statuseffect.Change(change)
		ev.HappenedAt = ev.HappenedAt.UTC()
		if !ev.Listing.Everyone {
			ev.Listing.Players = append([]uuid.UUID{}, listing...)
		}
		if hasHolder {
			ev.HolderViewers = append([]uuid.UUID{}, holders...)
		}
		if hasController {
			ev.ControllerViewers = append([]uuid.UUID{}, controllers...)
		}
		ev.Views = map[uuid.UUID]masteraction.View{}
		for _, id := range seen {
			ev.Views[id] = masteraction.ViewFull
		}
		if len(hidden) > 0 {
			if err := json.Unmarshal(hidden, &ev.HiddenFrom); err != nil {
				return nil, fmt.Errorf("ler bloqueio do evento %s: %w", ev.ID, err)
			}
		}
		out = append(out, statuseffect.EventRecord{Event: ev, Effect: e, AnchorStored: anchorStored})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("percorrer eventos: %w", err)
	}
	return out, nil
}

// LatestListings é, por efeito, a lista do seu último evento (maior seq), em qualquer partida.
// Nunca devolve nil; entrada vazia não consulta o banco. Um efeito sem evento não aparece.
func (r *Repository) LatestListings(ctx context.Context, effectIDs []uuid.UUID) (map[uuid.UUID]statuseffect.Audience, error) {
	out := map[uuid.UUID]statuseffect.Audience{}
	if len(effectIDs) == 0 {
		return out, nil
	}
	const q = `
		SELECT e.effect_uuid,e.lists_everyone,
			ARRAY(SELECT player_uuid FROM status_event_viewers WHERE event_uuid=e.uuid AND listing_pos IS NOT NULL ORDER BY listing_pos)
		FROM (SELECT DISTINCT ON (effect_uuid) uuid,effect_uuid,lists_everyone
		FROM status_effect_events
		WHERE effect_uuid = ANY($1)
		ORDER BY effect_uuid, seq DESC) e
	`
	rows, err := r.q.Query(ctx, q, effectIDs)
	if err != nil {
		return nil, fmt.Errorf("latest status effect listings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var a statuseffect.Audience
		if err := rows.Scan(&id, &a.Everyone, &a.Players); err != nil {
			return nil, fmt.Errorf("ler lista resolvida: %w", err)
		}
		if a.Everyone {
			a.Players = nil
		}
		out[id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate status effect listings: %w", err)
	}
	return out, nil
}
