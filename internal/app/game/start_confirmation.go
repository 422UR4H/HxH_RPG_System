package game

import (
	"context"
	"errors"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

// beginStart e confirmStart exigem transitionMu para escrita. A sala só
// volta a admitir registros no lobby se o banco descartar o início.
func (r *Room) beginStart(ctx context.Context, master uuid.UUID) error {
	err := r.deps.StartMatchUC.Start(ctx, r.matchUUID, master)
	if err != nil && !errors.Is(err, repository.ErrMatchStartUncertain) {
		return err
	}
	r.mu.Lock()
	if r.state == RoomStateClosed {
		r.mu.Unlock()
		return ErrRoomClosed
	}
	r.state = roomStateStarting
	r.mu.Unlock()
	if err == nil {
		return nil
	}

	r.startUnconfirmed = true
	started, readErr := r.confirmStart(ctx)
	if !started {
		return errors.Join(err, readErr)
	}
	return nil
}

// Uma retomada após falha ao montar a sessão já tem o início confirmado.
// Só a perda da resposta da gravação exige esperar a decisão da transação.
func (r *Room) confirmStart(ctx context.Context) (bool, error) {
	if !r.startUnconfirmed {
		return true, nil
	}
	if r.deps.matchRepo == nil {
		return false, repository.ErrMatchStartUncertain
	}
	started, err := r.deps.matchRepo.IsStarted(ctx, r.matchUUID)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == RoomStateClosed {
		return false, ErrRoomClosed
	}
	r.startUnconfirmed = false
	if !started {
		r.state = RoomStateLobby
	}
	return started, nil
}
