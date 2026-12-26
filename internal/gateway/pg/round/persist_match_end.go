package round

import (
	"context"
	"errors"
	"fmt"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	pgmatchevent "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchevent"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrMatchEndRefused: a partida não existe ou já foi encerrada.
var ErrMatchEndRefused = errors.New("match not found or already ended")

// naiveStory entrega o horário da história como relógio de parede UTC (colunas TIMESTAMP/DATE).
func naiveStory(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), u.Hour(), u.Minute(), u.Second(), u.Nanosecond(), time.UTC)
}

// PersistMatchEnd grava o fim da partida numa transação (spec 2026-11-08 §5): fins de round ainda
// não gravados e o par ativo, fechados; o relógio parado no instante final; o clockRealTime da
// pausa; as barras das fichas que um fechamento não gravou; as mudanças de efeitos de status
// ainda não gravadas; a marca de morte das fichas (dead_at); matches.game_end_at/story_end_at/brief_final_description (recusa partida já encerrada);
// campaigns.story_current_at e o story_current_at de toda ficha participante avançam ao
// instante final (a data, nas fichas), sem nunca regredir.
//
// Vive no pacote round, não no match: precisa do upsert do par (ensureSceneAndRound) e recebe
// tipos de application/match, que já importa gateway/pg/match (ciclo).
func (r *Repository) PersistMatchEnd(ctx context.Context, d appmatch.MatchEndData) error {
	if err := validateRoundEnds(append(append([]appmatch.RoundEnd(nil), d.UnwrittenRoundEnds...), d.End)); err != nil {
		return fmt.Errorf("PersistMatchEnd: %w", err)
	}
	if d.End.Scene.GetFinishedAt() == nil {
		return fmt.Errorf("PersistMatchEnd: the scene must be closed")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("PersistMatchEnd begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx) // no-op after Commit
	}()

	storyAt := naiveStory(d.StoryAt)
	storyDate := time.Date(storyAt.Year(), storyAt.Month(), storyAt.Day(), 0, 0, 0, 0, time.UTC)

	// A partida primeiro: a recusa (já encerrada) não pode deixar nada para trás.
	tag, err := tx.Exec(ctx,
		`UPDATE matches SET game_end_at = $2, story_end_at = $3, brief_final_description = $4, updated_at = $5
		 WHERE uuid = $1 AND game_end_at IS NULL`,
		d.MatchUUID, d.GameEndAt.UTC(), storyDate, d.BriefFinalDescription, d.GameEndAt,
	)
	if err != nil {
		return fmt.Errorf("PersistMatchEnd match: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("PersistMatchEnd %s: %w", d.MatchUUID, ErrMatchEndRefused)
	}

	for _, end := range d.UnwrittenRoundEnds {
		if err := ensureSceneAndRound(ctx, tx, d.MatchUUID, end.Scene, end.Round); err != nil {
			return fmt.Errorf("PersistMatchEnd unwritten round end: %w", err)
		}
	}
	if err := ensureSceneAndRound(ctx, tx, d.MatchUUID, d.End.Scene, d.End.Round); err != nil {
		return fmt.Errorf("PersistMatchEnd: %w", err)
	}
	if err := pgclock.UpsertTx(ctx, tx, d.MatchUUID, d.Clock, time.Now()); err != nil {
		return fmt.Errorf("PersistMatchEnd clock: %w", err)
	}
	if d.RealTimeEvent != nil {
		if err := pgmatchevent.NewRepository(tx).Insert(ctx, *d.RealTimeEvent); err != nil {
			return fmt.Errorf("PersistMatchEnd clock event: %w", err)
		}
	}

	// O HP que um fechamento de turno não gravou: o fim é a última escrita da partida.
	if len(d.StatusBars) > 0 {
		sheets := pgsheet.NewRepository(tx)
		for _, sb := range d.StatusBars {
			if err := sheets.UpdateStatusBars(ctx, sb.CharacterID.String(), sb.Health, sb.Stamina, sb.Aura); err != nil {
				return fmt.Errorf("PersistMatchEnd status bars of %s: %w", sb.CharacterID, err)
			}
		}
	}

	// As mudanças de efeitos de status que uma gravação anterior não gravou, pelo mesmo motivo,
	// e a cobrança pendente (livro, testes, canceladas) logo depois delas: o fim é a última escrita
	// da partida. O mesmo gravador da cobrança do relógio e do fim de round (pgclock.WriteChargeTx).
	if err := pgclock.WriteChargeTx(ctx, tx, d.MatchUUID, appmatch.RoundCloseWrites{
		StatusEffects: d.StatusEffects, Automatic: d.Automatic,
	}); err != nil {
		return fmt.Errorf("PersistMatchEnd %w", err)
	}

	// Os lotes de testes de perícia que uma gravação anterior não gravou, depois dos efeitos.
	if len(d.Observations) > 0 {
		for _, o := range d.Observations {
			if o.MatchID != d.MatchUUID {
				return fmt.Errorf("observação de outra partida no encerramento")
			}
		}
		if err := pgskilltest.NewRepository(tx).SaveObservations(ctx, d.Observations); err != nil {
			return fmt.Errorf("gravar observações no fim da partida: %w", err)
		}
	}
	if len(d.SkillTests) > 0 {
		if err := pgskilltest.NewRepository(tx).Write(ctx, d.SkillTests, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			return fmt.Errorf("PersistMatchEnd skill tests: %w", err)
		}
	}

	// A marca de morte da ficha: quem morreu na partida ganha a data do fim (a anterior fica);
	// quem teve a morte desfeita a perde. Ficha fora de DeadMarks não é tocada.
	for _, m := range d.DeadMarks {
		query := `UPDATE character_sheets SET dead_at = NULL WHERE uuid = $1`
		args := []any{m.SheetID}
		if m.Dead {
			query = `UPDATE character_sheets SET dead_at = COALESCE(dead_at, $2) WHERE uuid = $1`
			args = append(args, d.GameEndAt.UTC())
		}
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return fmt.Errorf("PersistMatchEnd dead mark of %s: %w", m.SheetID, err)
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE campaigns SET story_current_at = GREATEST(COALESCE(story_current_at, $2), $2)
		 WHERE uuid = (SELECT campaign_uuid FROM matches WHERE uuid = $1)`,
		d.MatchUUID, storyAt,
	); err != nil {
		return fmt.Errorf("PersistMatchEnd campaign story: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE character_sheets cs SET story_current_at = GREATEST(COALESCE(cs.story_current_at, $2::date), $2::date)
		 FROM match_participants mp
		 WHERE mp.match_uuid = $1 AND mp.character_sheet_uuid = cs.uuid`,
		d.MatchUUID, storyDate,
	); err != nil {
		return fmt.Errorf("PersistMatchEnd participant sheets: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("PersistMatchEnd commit: %w", err)
	}
	return nil
}

// ReadMatchEnd devolve o fim gravado (game_end_at e o story_at do relógio), ou (nil, nil) quando a
// partida não foi encerrada.
func (r *Repository) ReadMatchEnd(ctx context.Context, matchUUID uuid.UUID) (*appmatch.MatchEndState, error) {
	var gameEnd, storyAt *time.Time
	err := r.pool.QueryRow(ctx,
		`SELECT m.game_end_at, c.story_at
		 FROM matches m LEFT JOIN match_clocks c ON c.match_uuid = m.uuid
		 WHERE m.uuid = $1`,
		matchUUID,
	).Scan(&gameEnd, &storyAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("ReadMatchEnd: %w", err)
	}
	if gameEnd == nil {
		return nil, nil
	}
	out := &appmatch.MatchEndState{GameEndAt: gameEnd.UTC()}
	if storyAt != nil {
		s := naiveStory(*storyAt)
		out.StoryAt = &s
	}
	return out, nil
}

var _ appmatch.IMatchEndRepository = (*Repository)(nil)
