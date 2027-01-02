package game

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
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
			r.openingSheets = make(map[uuid.UUID]openingSheet)
			hp.DecreaseAt(1)
			r.markTurnSheetsUnwrittenLocked(change)
			if tc.charge {
				hp.DecreaseAt(1)
				r.markSheetsUnwrittenLocked(change)
				if tc.saved {
					charge, marks := r.pendingClockChargeWritesLocked()
					r.forgetRoundCloseWritesLocked(charge, marks)
				}
			}
			written, bars := r.closedSheetsLocked(nil)
			if tc.duringWrite {
				hp.DecreaseAt(1)
				r.markSheetsUnwrittenLocked(change)
			}
			r.forgetClosedSheetsLocked(written)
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
			_, bars = r.closedSheetsLocked(nil)
			if len(bars) != 1 || bars[0].Health.GetCurrent() != -1 {
				t.Fatalf("o fechamento de B perdeu o desconto: %+v", bars)
			}
		})
	}
}

// O jogador pode rolar um lote em B antes da cópia de A ou enquanto o banco a grava.
func TestTurnCloseKeepsNextTurnRolls(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		treatment, prior, duringWrite bool
	}{
		{name: "roll alone"},
		{name: "roll after treatment", treatment: true},
		{name: "roll after a prior change", prior: true},
		{name: "roll after treatment and a prior change", treatment: true, prior: true},
		{name: "roll during write", treatment: true, prior: true, duringWrite: true},
		{name: "first roll during write", prior: true, duringWrite: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, id, other := racingSessionWithTwoActors(t)
			r := &Room{session: s}
			sheet, _ := s.GetCharSheet(id)
			before := sheet.GetAllStatusBar()[enum.Health].GetCurrent()
			if tc.prior {
				r.markSheetsUnwrittenLocked([]matchsession.DamagedCharacter{{CharacterID: id, Sheet: sheet}})
			}
			tr, err := s.OpenNextAction()
			if err != nil {
				t.Fatal(err)
			}
			damage := func(char uuid.UUID, points int) matchsession.DamagedCharacter {
				_, d, err := s.DamageFromSkillTest(char, points, false)
				if err != nil || d == nil {
					t.Fatalf("dano de %d em %s: %v", points, char, err)
				}
				return *d
			}
			if tc.treatment {
				tr.OpenedChain.AgainstHP = []matchsession.DamagedCharacter{damage(id, 1)}
			}
			r.transitionChainsLocked(tr.Closed, tr.ClosedChains, tr.Opened, tr.OpenedChain)
			roll := func() {
				r.markTurnSheetsUnwrittenLocked([]matchsession.DamagedCharacter{damage(id, 2), damage(other, 2)})
			}
			if !tc.duringWrite {
				roll()
			}
			written, bars := r.closedSheetsLocked(nil)
			if tc.duringWrite {
				roll()
			}
			r.forgetClosedSheetsLocked(written)
			if tc.prior {
				if len(bars) != 1 || bars[0].CharacterID != id || bars[0].Health.GetCurrent() != before {
					t.Errorf("A perdeu a Vida anterior à rolagem: %+v", bars)
				}
			} else if len(bars) != 0 {
				t.Errorf("A levou %d ficha(s) de B", len(bars))
			}
			if clock, _ := r.pendingClockChargeWritesLocked(); len(clock.StatusBars) != 0 {
				t.Error("o relógio levou uma alteração de B")
			}
			_, bars = r.closedSheetsLocked(nil)
			if len(bars) != 2 {
				t.Fatalf("B recebeu %d fichas, esperava 2", len(bars))
			}
			for _, b := range bars {
				live, _ := s.GetCharSheet(b.CharacterID)
				if b.Health.GetCurrent() != live.GetAllStatusBar()[enum.Health].GetCurrent() {
					t.Error("B perdeu a Vida após a rolagem")
				}
			}
		})
	}
}

func TestRecoveredBatchKeepsOnlyNewerChanges(t *testing.T) {
	r := new(Room)
	id, other := uuid.New(), uuid.New()
	pending := func(id uuid.UUID, v int) map[uuid.UUID]skilltest.Batch {
		return map[uuid.UUID]skilltest.Batch{id: {ID: id, Version: v}}
	}
	r.keepSkillTestsUnwrittenLocked(pending(id, 1))
	turn := r.skillTestsToWriteLocked(pending(id, 3))
	if len(turn) != 1 || turn[0].Version != 3 {
		t.Fatalf("versão no fechamento = %+v", turn)
	}
	r.forgetSkillTestsWrittenLocked(turn)
	if left := r.skillTestsToWriteLocked(nil); len(left) != 0 {
		t.Errorf("o pedido antigo voltou após gravar a rolagem: %+v", left)
	}

	r.keepSkillTestsUnwrittenLocked(pending(id, 3))
	first, second := statuseffect.Write{Effect: statuseffect.Effect{ID: uuid.New()}}, statuseffect.Write{Effect: statuseffect.Effect{ID: uuid.New()}}
	r.unwrittenStatusEffects = []statuseffect.Write{first}
	inFlight, sheets := r.pendingClockChargeWritesLocked()
	if len(inFlight.SkillTests) != 1 || inFlight.SkillTests[0].Version != 3 {
		t.Fatalf("cobrança sem a rolagem: %+v", inFlight.SkillTests)
	}
	r.unwrittenStatusEffects = append(r.unwrittenStatusEffects, second)
	r.keepSkillTestsUnwrittenLocked(pending(id, 4))
	r.keepSkillTestsUnwrittenLocked(pending(other, 1))
	r.forgetRoundCloseWritesLocked(inFlight, sheets)
	if len(r.unwrittenStatusEffects) != 1 || r.unwrittenStatusEffects[0].Effect.ID != second.Effect.ID {
		t.Fatalf("a confirmação apagou a alteração posterior: %+v", r.unwrittenStatusEffects)
	}
	if len(r.unwrittenSkillTests) != 2 || r.unwrittenSkillTests[id].Version != 4 || r.unwrittenSkillTests[other].Version != 1 {
		t.Fatalf("a confirmação apagou lotes posteriores: %+v", r.unwrittenSkillTests)
	}
}

// As marcas podem mudar depois da cópia das barras de A e antes do erro do banco.
func TestFailedTurnKeepsNewerChanges(t *testing.T) {
	for _, tc := range []struct {
		name         string
		charge, roll bool
		want         int
	}{
		{name: "roll in B", roll: true, want: -1},
		{name: "charge", charge: true, want: -2},
		{name: "charge then roll in B", charge: true, roll: true, want: -2},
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
			hp.DecreaseAt(1)
			r.openingSheets = make(map[uuid.UUID]openingSheet)
			written, bars := r.closedSheetsLocked(change)
			var charged *pendingSheet
			if tc.charge {
				hp.DecreaseAt(1)
				r.markSheetsUnwrittenLocked(change)
				charged = r.unwrittenSheets[id]
			}
			if tc.roll {
				change[0].PreviousHP = hp.GetCurrent()
				hp.DecreaseAt(1)
				r.markTurnSheetsUnwrittenLocked(change)
			}
			r.keepFailedTurnSheetsLocked(written, bars)
			clock, marks := r.pendingClockChargeWritesLocked()
			if len(clock.StatusBars) != 1 {
				t.Fatalf("a recuperação levou %d fichas, esperava 1", len(clock.StatusBars))
			}
			if got := clock.StatusBars[0].Health.GetCurrent(); got != tc.want {
				t.Fatalf("Vida pendente após a falha de A = %d, esperava %d", got, tc.want)
			}
			if tc.charge && marks[id] != charged {
				t.Fatal("a falha de A substituiu a marca de uma cobrança posterior")
			}
			r.forgetRoundCloseWritesLocked(clock, marks)
			if later, _ := r.pendingClockChargeWritesLocked(); len(later.StatusBars) != 0 {
				t.Fatal("a cobrança seguinte levou a Vida do turno B")
			}
			_, turn := r.closedSheetsLocked(nil)
			if tc.roll {
				if len(turn) != 1 || turn[0].Health.GetCurrent() != hp.GetCurrent() {
					t.Fatal("a falha de A perdeu a rolagem posterior de B")
				}
			} else if len(turn) != 0 {
				t.Fatal("a cobrança quitada voltou ao fechar B")
			}
		})
	}
}
