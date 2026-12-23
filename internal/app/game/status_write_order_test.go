package game

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Um turno fechou e ainda espera o banco; nesse intervalo o efeito muda fora de turno. A gravação
// do turno vem depois, então o valor velho dele não pode substituir o novo: fica só o evento.
func TestOffTurnStatusWriteOutlivesTheClosedTurnStillWaiting(t *testing.T) {
	r, _, _, actor := liveMatchRoom(t)
	r.deps.StatusEffectRepo = struct{ IStatusEffectRepo }{}
	effect := func(kind statuseffect.Kind, points int) statuseffect.Write {
		return statuseffect.Write{Effect: statuseffect.Effect{
			ID: uuid.New(), CharacterID: actor, Kind: kind, Params: statuseffect.Params{Points: points},
		}}
	}
	older, other := effect(statuseffect.KindStunned, 30), effect(statuseffect.KindProne, 0)
	closed := r.turnWritesLocked(uuid.New())
	closed.statusEffects = []statuseffect.Write{older, other}
	newer := older
	newer.Effect.Params.Points = 80
	if !r.holdStatusEffectWritesLocked([]statuseffect.Write{newer}) {
		t.Fatal("setup: the change was held for a turn")
	}
	if !closed.statusEffects[0].EventOnly {
		t.Error("the closed turn would write the older value over the newer one")
	}
	if closed.statusEffects[1].EventOnly {
		t.Error("an effect nobody changed lost its write")
	}
}

// Quem cancelou a ação no meio-tempo já avisou o mestre: a descrição atrasada não a traz de volta.
func TestQueueNewsSkipsAnActionThatLeftTheQueue(t *testing.T) {
	r, masterUUID, playerUUID, _ := liveMatchRoom(t)
	master, owner := barsRecipient(r, masterUUID), barsRecipient(r, playerUUID)
	gone := ActionQueuedPayload{ActionID: uuid.New()}
	r.announceRequeued([]ActionQueuedPayload{gone})
	r.announceRestored(givenBack{actions: []restoredNotice{{queued: gone, owner: playerUUID, ownerMsg: &ActionRestoredPayload{}}}})
	if len(master.send) != 0 || len(owner.send) != 0 {
		t.Errorf("sent %d to the master and %d to the owner, want none", len(master.send), len(owner.send))
	}
}
