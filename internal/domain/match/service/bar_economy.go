package service

// BarEconomy is the arithmetic of one resource bar, for one character, in one round.
// Stateless: every number it needs arrives as a parameter, so it is trivially testable and
// the state stays where it belongs, in match.CharacterStatus.
//
// Velocidades e preço são inteiros. Os valores derivados (média, chave, saldo e crédito)
// preservam a fração em float64. Arredondar acumularia o erro de um round para o outro.
//
// Vocabulário de docs/dev/match/combat-engine.md.
//
//	carry — saldo trazido do round anterior, inclusive dívida
//	acted — velocidades das ações já abertas nesta barra, em ordem
//	speed — velocidade da pendente na barra ou a passiva de quem não declarou
//	price — preço congelado da barra e teto do saldo que atravessa o round
type BarEconomy struct{}

// Mean is the round's average speed on this bar, exact.
func (BarEconomy) Mean(acted []int) float64 {
	if len(acted) == 0 {
		return 0
	}
	sum := 0
	for _, s := range acted {
		sum += s
	}
	return float64(sum) / float64(len(acted))
}

// Balance is what is left after paying for the actions that have already acted.
//
//	carry + mean(acted) − len(acted) × price
func (e BarEconomy) Balance(carry float64, acted []int, price int) float64 {
	return carry + e.Mean(acted) - float64(len(acted)*price)
}

// Key is where a pending action sits in the queue. It ORDERS ONLY — it never decides whether
// the action happens. See IsEligible.
//
//	carry + mean(acted ++ [speed]) − len(acted) × price
//
// The pending action's own speed is inside the average, which is why sending a second, slower
// action delays it within the round: the average drops and the key drops with it.
func (e BarEconomy) Key(carry float64, acted []int, speed, price int) float64 {
	withPending := make([]int, 0, len(acted)+1)
	withPending = append(withPending, acted...)
	withPending = append(withPending, speed)
	return carry + e.Mean(withPending) - float64(len(acted)*price)
}

// IsEligible is the gate: whether this pending action happens in this round at all.
//
// THERE ARE TWO GATES, AND NEITHER OF THEM IS THE KEY:
//
//   - First action of the round — the BAR reaches the price: carry + speed >= price.
//     Measured on the bar and not on the raw roll, so standing credit can rescue a bad roll.
//     With no carry (round 0) the two readings coincide.
//   - Second action onward — the LEFTOVER of the ones that already acted reaches the price.
//     Note what this means: the right to act again is decided BEFORE the new die falls, and a
//     bad roll does not revoke it. It only makes the action cost more afterwards, by dragging
//     the average down. In the canonical example p2's second action enters at key 9, below the
//     price of 11, and happens anyway.
//
// Using the key as the gate loses exactly that action and breaks the round's published order.
func (e BarEconomy) IsEligible(carry float64, acted []int, speed, price int) bool {
	if len(acted) == 0 {
		return carry+float64(speed) >= float64(price)
	}
	return e.Balance(carry, acted, price) >= float64(price)
}

// CloseBalance aplica o teto depois da cobrança. Sem ações, o crédito integral só
// cabe a quem alcança o preço. A sessão passa a velocidade de quem esperou a IdleBalance.
func (e BarEconomy) CloseBalance(carry float64, acted []int, price int) float64 {
	if len(acted) == 0 {
		return e.IdleBalance(carry, price, price)
	}
	return min(e.Balance(carry, acted, price), float64(price))
}

// IdleBalance limita o crédito pela velocidade de quem não agiu. A dívida anterior
// entra na soma antes de aplicar o teto, tanto na fila quanto parado de propósito.
func (BarEconomy) IdleBalance(carry float64, speed, price int) float64 {
	return min(carry+float64(min(speed, price)), float64(price))
}
