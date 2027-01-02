package game

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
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

// A cobrança do relógio pode passar entre a abertura de B e a cópia da gravação de A.
func TestTurnCloseKeepsTheLatestCharge(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		charge, saved, duringWrite bool
	}{
		{name: "prior write pending"},
		{name: "new charge pending", charge: true},
		{name: "new charge persisted", charge: true, saved: true},
		{name: "new charge during write", duringWrite: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := new(Room)
			sheet := newCombatSheet(t)
			id := uuid.New()
			change := []matchsession.DamagedCharacter{{CharacterID: id, Sheet: sheet}}
			hp := sheet.GetAllStatusBar()[enum.Health]
			if err := hp.SetCurrent(0); err != nil {
				t.Fatal(err)
			}
			r.markSheetsUnwrittenLocked(change)
			before := r.unwrittenSheets[id]
			hp.DecreaseAt(1)
			r.markTurnSheetsUnwrittenLocked(change)
			opened := map[uuid.UUID]*openingSheet{id: {before: before, after: r.unwrittenSheets[id], hp: 0}}
			if tc.charge {
				hp.DecreaseAt(1)
				r.markSheetsUnwrittenLocked(change)
				if tc.saved {
					charge, marks := r.pendingClockChargeWritesLocked()
					r.forgetRoundCloseWritesLocked(charge, marks)
				}
			}
			written, bars := r.closedSheetsLocked(nil, opened)
			if tc.duringWrite {
				hp.DecreaseAt(1)
				r.markSheetsUnwrittenLocked(change)
			}
			r.forgetClosedSheetsLocked(written, opened)
			if tc.saved {
				if len(bars) != 0 {
					t.Fatal("o fechamento recolocou uma cobrança já gravada")
				}
				return
			}
			if tc.charge {
				if len(bars) != 1 || bars[0].Health.GetCurrent() != -2 {
					t.Fatalf("o fechamento desfez a cobrança: %+v", bars)
				}
				return
			}
			if len(bars) != 1 || bars[0].Health.GetCurrent() != 0 {
				t.Fatalf("a gravação anterior recebeu a Vida de B: %+v", bars)
			}
			clock, _ := r.pendingClockChargeWritesLocked()
			if tc.duringWrite {
				if len(clock.StatusBars) != 1 || clock.StatusBars[0].Health.GetCurrent() != -2 {
					t.Fatal("o fechamento apagou a cobrança feita durante a gravação")
				}
				return
			}
			if len(clock.StatusBars) != 0 {
				t.Fatal("o relógio levou o desconto pendente de B")
			}
			_, bars = r.closedSheetsLocked(nil, nil)
			if len(bars) != 1 || bars[0].Health.GetCurrent() != -1 {
				t.Fatalf("o fechamento de B perdeu o desconto: %+v", bars)
			}
		})
	}
}
