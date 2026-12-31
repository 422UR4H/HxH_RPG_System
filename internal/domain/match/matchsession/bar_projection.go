package matchsession

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

type barClosing struct {
	in       service.ScheduleInput
	waiting  service.WaitingActions
	debt     map[uuid.UUID]int
	readings waitReadings
}

func (s *MatchSession) closing(in service.ScheduleInput) barClosing {
	waiting := s.scheduler.WaitingActions(in)
	in.Provisional = s.scheduler.ProvisionalPrices(in)
	return barClosing{in: in, waiting: waiting}
}

// Gasta o ajuste na conta em que a pendente foi escolhida. Só o ledger
// da conta real pode mudar a fila e gerar avisos ao mestre.
func (s *MatchSession) spendWaiting(c *barClosing, id uuid.UUID, ledger *match.ModifierLedger) bool {
	a := c.waiting[action.BarAction][id]
	if a == nil || !ledger.SpendWaitingSpeed(match.OwnActOf(a, a.TargetID)) {
		return false
	}
	if a.Speed.Result < 0 {
		// Só a parcela de uma vez pode criar dívida. Releia os mesmos
		// dados sem ela para preservar também o cálculo dos críticos.
		projection := queueProjection{
			session:  s,
			ledgers:  map[uuid.UUID]*match.ModifierLedger{id: ledger},
			readings: c.readings,
		}
		base := projection.projectSpeed(a, a.Chain.Feint).Speed.Result
		if c.debt == nil {
			c.debt = make(map[uuid.UUID]int)
		}
		// Com base −4 e resultado −18, só 14 são dívida. Com
		// base 10 e resultado −4, a velocidade já pagou 10 dos 14.
		c.debt[id] = max(0, min(0, base)-a.Speed.Result)
	}
	return true
}

func (c barClosing) balance(id uuid.UUID, bar action.Bar, carry float64, acted []int, price, idle int) float64 {
	eco := service.BarEconomy{}
	if len(acted) > 0 {
		return eco.CloseBalance(carry, acted, price)
	}
	if next := c.waiting[bar][id]; next != nil {
		idle = max(0, next.SpeedOn(bar))
		if bar == action.BarAction {
			idle -= c.debt[id]
		}
	}
	return eco.IdleBalance(carry, idle, price)
}
