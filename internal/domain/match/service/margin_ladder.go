package service

// LadderRung is where a margin landed.
//
// The shape of the ladder — how many rungs and what each one does — stays in code, because
// changing it changes the game. Only the step size is a match rule (MatchRules.LadderStep).
//
// The asymmetry is intentional and comes from the product owner: "it should be easier to
// parry than to hit the target; this system is already very punishing." Hence the near-miss
// rung, where failing by less than a step still costs the attacker the damage.
type LadderRung string

const (
	// RungGreatSuccess permanece para a leitura dos turnos antigos.
	RungGreatSuccess LadderRung = "great_success"
	RungSuccess      LadderRung = "success"
	RungNearMiss     LadderRung = "near_miss"
	RungFailure      LadderRung = "failure"
)

// LadderOutcome descreve o contato. O saldo de velocidade está em Payouts.
type LadderOutcome struct {
	Rung   LadderRung
	Margin int
	// Difference é a falta no aparo. No histórico antigo também podia ser
	// a sobra em great_success.
	Difference int
}

// ClimbLadder compara a margem bruta do repelir ao patamar de falha.
// O empate favorece o defensor e qualquer sucesso interrompe o golpe.
func ClimbLadder(margin, step int) LadderOutcome {
	out := LadderOutcome{Margin: margin}
	switch {
	case margin >= 0:
		out.Rung = RungSuccess
	case margin > -step:
		out.Rung = RungNearMiss
		out.Difference = -margin
	default:
		out.Rung = RungFailure
	}
	return out
}
