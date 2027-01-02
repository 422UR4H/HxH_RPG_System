package game

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestStatusViewsDropClearedListsOnly(t *testing.T) {
	r, master, player, active := liveMatchRoom(t)
	r.mu.Lock()
	r.clients[master] = NewClient(master, nil, "master")
	r.clients[player] = NewClient(player, nil, "player")
	r.session.ReplaceStatusEffects(active, []statuseffect.Effect{{
		ID: uuid.New(), CharacterID: active, Kind: statuseffect.KindProne,
	}})
	// O último efeito saiu de 32 fichas sem peça no tabuleiro. Só o mestre
	// vê a remoção agora. O jogador ainda guarda o que viu antes.
	const removed = 32
	for range removed {
		id := uuid.New()
		r.noteStatusViewLocked(master, id, []byte(`[{"kind":"prone"}]`))
		r.noteStatusViewLocked(player, id, []byte(`[{"kind":"prone"}]`))
	}
	r.mu.Unlock()

	r.syncStatusSight()

	r.mu.RLock()
	defer r.mu.RUnlock()
	if views := r.statusViews[master]; len(views) != 1 || views[active] == nil {
		t.Errorf("master kept %d lists, want only the active character", len(views))
	}
	if views := r.statusViews[player]; len(views) != removed+1 || views[active] == nil {
		t.Errorf("player kept %d lists, want the active character and all %d out of sight", len(views), removed)
	}
}
