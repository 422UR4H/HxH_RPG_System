package matchsession

import (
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
	in := s.scheduleInput()
	view := BarsView{Prices: s.RoundPrices(), RoundTurns: s.RoundTurnCount()}
	var mask *feintBars
	var imitated map[barKey]float64
	if !isMaster {
		hidden := s.hiddenFeintMoves(pid)
		if len(hidden) > 0 {
			imitated = s.feintCarryFor(hidden, func(id uuid.UUID) bool { return s.charToPlayer[id.String()] == pid })
			if s.feintBars != nil && hidden[s.feintBars.id] {
				mask = s.feintBars
			}
			if s.feintPrices.initial != nil {
				r := s.feintPrices.projected(hidden)
				clear(view.Prices)
				for _, bar := range viewBars {
					if price, ok := r.Price(bar); ok {
						view.Prices[bar] = price
					}
				}
			}
		}
	}

	var provisional map[action.Bar]int
	var proj service.RoundProjection
	if isMaster {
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
				if value, ok := imitated[barKey{id, bar}]; ok {
					carry = value
				}
				if mask != nil && id == mask.actor {
					if bar == action.BarMove {
						bv.Acted = slices.Insert(bv.Acted, mask.moveIndex, mask.speed)
					} else if mask.pure {
						bv.Acted = slices.Delete(bv.Acted, mask.actionIndex, mask.actionIndex+1)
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

// Só existe durante a imitação de movimento. As posições são as da
// abertura, antes de qualquer reação e das edições posteriores do mestre.
type feintBars struct {
	id, actor                     uuid.UUID
	pure                          bool
	speed, actionIndex, moveIndex int
}
