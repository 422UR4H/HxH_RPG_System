package round

import (
	"context"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	pgcancelledaction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/cancelledaction"
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
	pgmatch "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/match"
	pgmatchevent "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchevent"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	pgstatustick "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statustick"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type matchHistory struct{ pool *pgxpool.Pool }

// NewMatchHistory liga o caso de uso aos leitores de um único instantâneo por pedido.
// O fechamento pode terminar entre duas consultas sem separar o turno dos seus eventos.
func NewMatchHistory(pool *pgxpool.Pool) appmatch.IGetMatchHistory {
	return matchHistory{pool: pool}
}

func (h matchHistory) Get(ctx context.Context, matchID, userID uuid.UUID) (*appmatch.GetMatchHistoryResult, error) {
	var result *appmatch.GetMatchHistoryResult
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, h.pool, opts, func(tx pgx.Tx) error {
		status := pgstatuseffect.NewRepository(tx)
		skills := pgskilltest.NewRepository(tx)
		// O servidor de jogo grava os eventos da partida, as ações do mestre
		// e as canceladas (spec §4.5, §4.8 e spec 2026-10-10 §8.1 P6).
		// Na API, só o histórico lê os três.
		uc := appmatch.NewGetMatchHistoryUC(
			pgmatch.NewRepository(tx), historyTree{q: tx}, pgsheet.NewRepository(tx),
			pgmatchevent.NewRepository(tx), pgmasteraction.NewRepository(tx), pgcancelledaction.NewRepository(tx),
		).WithStatusEffectEvents(status).WithStatusEffectReveals(status).
			WithSkillTests(skills).WithChains(skills).
			WithStatusTicks(pgstatustick.NewRepository(tx)).WithAutomaticTests(skills).
			WithObservations(skills)

		var err error
		result, err = uc.Get(ctx, matchID, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
