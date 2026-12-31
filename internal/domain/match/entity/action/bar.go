package action

import "github.com/google/uuid"

// Bar names one of the two clocks a character runs on. They have independent prices but
// share a single clock, and both live on the same scale — skill + the dice set — so the
// engine compares value against value with no conversion.
type Bar string

const (
	BarAction Bar = "action" // attack, item, ability
	BarMove   Bar = "move"   // shift, dash, leap, roll
)

// Bars reports which clocks this action is paid from.
//
// A combined action — cait, arremetida, investida — is ONE action with Move and Attack both
// filled in, and it charges BOTH bars. It is not split into two actions and it does not open
// two turns: the master opens it once, it is one turn, and it happens at the time of its
// slower half. See combat-engine.md § Ações compostas.
//
// The action bar is always first, and the result is never empty: an action with nothing in it
// at all still belongs to the action bar, or the scheduler would have nothing to price it by.
//
// Reações seguem o tipo declarado. O movimento de uma finta é só uma imitação.
func (a *Action) Bars() []Bar {
	// A reaction answers with its declared kind. This gate comes first because the three
	// escapes are shape-identical and priced differently — no inspection below could tell
	// them apart. It is also the only path that may answer empty.
	if a.ReactionKind != "" {
		return a.ReactionKind.Bars()
	}
	if !a.HasRealMove() {
		return []Bar{BarAction}
	}
	if a.chargesActionBar() {
		return []Bar{BarAction, BarMove}
	}
	return []Bar{BarMove}
}

// HasRealMove indica um movimento que cobra a barra e desloca a peça.
// A ordem entre movimentos na fila também vale para uma imitação.
func (a *Action) HasRealMove() bool { return a.Move != nil && a.Feint == nil }

// PaidStrike indica o repelir ou o contra-ataque, inclusive o que caiu na reação padrão e guarda
// a velocidade que já pagou. Uma reação padrão comum não tem velocidade.
func (a *Action) PaidStrike() bool {
	return a.ReactionKind == ReactRepel || a.ReactionKind == ReactCounterattack ||
		(a.ReactToID != uuid.Nil && a.ReactionKind.IsFree() && a.Speed.SkillName != "")
}

// FakesMoveSpeed indica a finta que imita um ataque com movimento. Ela rola uma velocidade de
// movimento só para a mesa ver: duas velocidades iguais denunciariam a imitação (PO, 2026-12-24).
// A ordem entre movimentos continua valendo. A chave e o pagamento reais
// usam só a Finta. Na que imita só movimento, a mesa vê o total da Finta.
func (a *Action) FakesMoveSpeed() bool { return a.Feint != nil && a.Move != nil && a.Attack != nil }

// chargesActionBar reports whether the action carries anything paid from the action bar, as
// opposed to being pure movement.
func (a *Action) chargesActionBar() bool {
	return a.Attack != nil || a.Defense != nil || a.Dodge != nil || a.Repel != nil ||
		a.Interact != nil || a.Feint != nil || len(a.Skills) > 0 ||
		a.Chain.Tests > 0
}

// ChargesActionBar indica se o ato paga a barra de ação. A velocidade
// usa Ligeireza ou Finta. Mesmo imitando só movimento, a finta paga ação.
func (a *Action) ChargesActionBar() bool {
	for _, b := range a.Bars() {
		if b == BarAction {
			return true
		}
	}
	return false
}

// QueueDelay desconta a carga inteira só na chave de ação, depois da média
// quando houver. A velocidade que paga a barra permanece intacta.
func (a *Action) QueueDelay(bar Bar) int {
	if bar == BarAction && a.ReactionKind == "" {
		return a.Chain.ChargePoints
	}
	return 0
}

// OrderSpeed usa a menor chave das barras para a fila livre e as reações.
func (a *Action) OrderSpeed() int {
	bars := a.Bars()
	if len(bars) == 0 {
		return 0
	}
	key := a.SpeedOn(bars[0]) - a.QueueDelay(bars[0])
	for _, b := range bars[1:] {
		if v := a.SpeedOn(b) - a.QueueDelay(b); v < key {
			key = v
		}
	}
	return key
}

// SpeedOn is the speed this action entered the round with on one bar. Both speeds are derived
// once, when the action arrives, and neither is ever re-rolled — a combined action keeps its
// actionSpeed AND its moveSpeed; what the combination changes is only when it happens.
//
// A bar the action does not charge reads 0, which no caller reaches: the scheduler only ever
// asks about the bars Bars() returned.
func (a *Action) SpeedOn(bar Bar) int {
	if bar == BarMove {
		if !a.HasRealMove() {
			return 0
		}
		return a.Move.FinalSpeed
	}
	if !a.chargesActionBar() && a.Move != nil {
		return 0
	}
	return a.Speed.Result
}

// BarSpeed é a contribuição para o saldo. SpeedOn continua sendo a velocidade
// real para a ordem, o preço e a exceção que abre a primeira ação de um devedor.
func (a *Action) BarSpeed(bar Bar) int {
	speed := a.SpeedOn(bar)
	if speed >= 0 {
		return speed
	}
	if bar == BarMove {
		return speed + a.StatusBarRelief.Move
	}
	return speed + a.StatusBarRelief.Action
}

// SpeedBonus é um bônus em cada barra (velocidade da ação e do movimento).
type SpeedBonus struct {
	Action, Move int
}

// SplitSpeedBonus reparte um bônus pelas barras que a ação cobra: a ação combinada recebe
// metade em cada barra (para baixo); a de uma barra só, tudo nela.
func (a *Action) SplitSpeedBonus(total int) SpeedBonus {
	bars := a.Bars()
	switch {
	case len(bars) == 0 || total == 0:
		return SpeedBonus{}
	case len(bars) == 2:
		return SpeedBonus{Action: total / 2, Move: total / 2}
	case bars[0] == BarMove:
		return SpeedBonus{Move: total}
	default:
		return SpeedBonus{Action: total}
	}
}
