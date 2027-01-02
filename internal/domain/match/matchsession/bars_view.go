package matchsession

import (
	"maps"
	"slices"
	"sort"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// BarView is one character's one bar as a given recipient may see it.
type BarView struct {
	Carry float64
	// Balance is live, with no ceiling: BarEconomy.Balance(carry, acted ++ pending[:1], price).
	// Only the NEXT pending action counts (the first in projected order): what the bar will
	// read once it opens. The ones behind it weigh nothing until they are the next. A player
	// has no pending, so theirs is acted only. It is just Carry when there is no price.
	Balance float64
	// Acted is every speed for the master, only the public ones for a player.
	Acted []int
	// Pending (master only) are the speeds that open this round, in projected order.
	Pending []int
	// Deferred (master only) are the queued speeds that do not fit this round.
	Deferred []int
}

// CharacterBarsView holds both bars of one character.
type CharacterBarsView struct {
	CharacterID  uuid.UUID
	Action, Move BarView
}

// BarsView is the domain view of both bars for one kind of recipient.
type BarsView struct {
	Prices      map[action.Bar]int // frozen; public
	Provisional map[action.Bar]int // master only (nil for players)
	Characters  []CharacterBarsView
	Order       []service.OrderSlot // master only (nil for players)
	RoundTurns  int
}

var viewBars = []action.Bar{action.BarAction, action.BarMove}

// BarsView builds the view for the master (everything, live) or for a player (only what the
// master has already opened: frozen prices and public speeds), over every character.
func (s *MatchSession) BarsView(isMaster bool) BarsView {
	return s.BarsViewFor(isMaster, func(uuid.UUID) bool { return true })
}

// BarsViewFor is BarsView listing only the characters sees accepts — a sala passa a visão do
// jogador (decisão do dono 5: as barras seguem a mesma visão dos status). O resto (preços,
// ordem, provisórios) não muda com a visão.
func (s *MatchSession) BarsViewFor(isMaster bool, sees func(charID uuid.UUID) bool) BarsView {
	return s.barsView(isMaster, uuid.Nil, sees)
}

// PlayerBarsView mantém a imitação na vista de quem ainda não percebeu.
func (s *MatchSession) PlayerBarsView(pid uuid.UUID, sees func(uuid.UUID) bool) BarsView {
	return s.barsView(false, pid, sees)
}

func (s *MatchSession) barsView(isMaster bool, pid uuid.UUID, sees func(uuid.UUID) bool) BarsView {
	view := BarsView{Prices: s.RoundPrices(), RoundTurns: s.RoundTurnCount()}
	var mask *feintBars
	var account *barAccount
	if !isMaster {
		account, mask = s.barAccountFor(pid)
		if account != nil && account.prices != nil {
			view.Prices = maps.Clone(account.prices)
		}
	}

	var provisional map[action.Bar]int
	var proj service.RoundProjection
	if isMaster {
		in := s.scheduleInput()
		provisional = s.scheduler.ProvisionalPrices(in)
		proj = s.scheduler.ProjectRound(in)
		view.Provisional = provisional
		view.Order = proj.Order
	}

	ids := s.CharacterIDs()
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	view.Characters = make([]CharacterBarsView, 0, len(ids))
	for _, id := range ids {
		if sees != nil && !sees(id) {
			continue
		}
		c := CharacterBarsView{CharacterID: id}
		for _, bar := range viewBars {
			bv := &c.Action
			if bar == action.BarMove {
				bv = &c.Move
			}
			var carry float64
			if isMaster {
				carry, bv.Acted = s.BarState(id, bar)
				bv.Pending = speedsOn(proj.Order, id, bar)
				bv.Deferred = speedsOn(proj.Deferred, id, bar)
			} else {
				carry, bv.Acted = s.PublicBarState(id, bar)
				if pid != uuid.Nil && s.charToPlayer[id.String()] == pid {
					// O dono conhece a passiva, mas as reações fechadas continuam secretas.
					carry, _ = s.BarState(id, bar)
				}
				if account != nil {
					if value, ok := account.carry[barKey{id, bar}]; ok {
						carry = value
					}
				}
				if mask != nil && id == mask.actor {
					if bar == action.BarMove {
						if mask.move {
							bv.Acted = slices.Insert(bv.Acted, mask.moveIndex, account.payment.Move)
						}
					} else if mask.pure {
						bv.Acted = slices.Delete(bv.Acted, mask.actionIndex, mask.actionIndex+1)
					} else {
						bv.Acted[mask.actionIndex] = account.payment.Action
					}
				}
			}
			bv.Carry = carry
			bv.Balance = carry
			price, hasPrice := view.Prices[bar]
			if !hasPrice && isMaster {
				price, hasPrice = provisional[bar]
			}
			if hasPrice {
				counted := slices.Clone(bv.Acted)
				if len(bv.Pending) > 0 {
					counted = append(counted, bv.Pending[0])
				}
				bv.Balance = service.BarEconomy{}.Balance(carry, counted, price)
			}
		}
		view.Characters = append(view.Characters, c)
	}
	return view
}

// speedsOn lists the speeds one character has on a bar across the slots, in slot order.
func speedsOn(slots []service.OrderSlot, id uuid.UUID, bar action.Bar) []int {
	var out []int
	for _, sl := range slots {
		if sl.ActorID != id {
			continue
		}
		if speed, ok := sl.Speeds[bar]; ok {
			out = append(out, speed)
		}
	}
	return out
}

// Só existe durante a abertura de uma finta. As posições são as da
// abertura, antes de qualquer reação e das edições posteriores do mestre.
type feintBars struct {
	id, actor              uuid.UUID
	pure, move             bool
	actionIndex, moveIndex int
}

// ProjectOpenAction aplica o mesmo corte da declaração e ajusta só os
// totais ainda imitados para a conta do leitor. O preço e o pagamento
// continuam os da abertura, mesmo depois de uma edição do mestre.
func (s *MatchSession) ProjectOpenAction(pid uuid.UUID, a action.Action, v service.Viewer) action.Action {
	out := service.ProjectAction(a, v, false)
	if s == nil || a.Feint == nil || out.Feint != nil {
		return out
	}
	account, mask := s.barAccountFor(pid)
	if mask == nil || mask.id != a.GetID() {
		return out
	}
	projection := queueProjection{session: s, ledgers: account.ledgers, readings: waitReadings{a.GetID(): s.barReading(&a)}}
	seq, _ := account.successor(&a)
	shown := projection.barAction(&a, seq.margin, true)
	out.Speed.Result = shown.Speed.Result
	if out.Move != nil {
		out.Move.FinalSpeed = shown.Move.FinalSpeed
		if out.Move.Speed != nil {
			out.Move.Speed.Result = shown.Move.FinalSpeed
		}
	}
	return out
}
