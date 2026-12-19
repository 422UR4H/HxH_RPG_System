package statuseffect

// As contas puras da cobrança por round de status (plano 2026-12-19, E3): a barra de perda de
// Vida, o último desconto, o tratamento e a recuperação. Nada aqui rola dados: quem cobra rola
// e passa o total.

// hpBar é a barra da perda de Vida: 10 dela = 1 de Vida.
const hpBar = 10

// LosesHP diz se o tipo perde Vida pela intensidade a cada round: Sangrando, Queimando e
// Envenenado. O Congelando fica de fora até a barra de frio (PR 3).
func LosesHP(k Kind) bool {
	switch k {
	case KindBleeding, KindBurning, KindPoisoned:
		return true
	}
	return false
}

// ChargeHP cobra um round da perda de Vida: barra = reserva + intensidade, Vida perdida =
// barra ÷ 10 e a nova reserva = o resto. Um tipo que não perde Vida volta como veio.
func ChargeHP(e Effect) (hpLost int, next Effect) {
	next = e.Clone()
	if !LosesHP(e.Kind) {
		return 0, next
	}
	bar := e.Params.Reserve + e.Params.Intensity
	next.Params.Reserve = bar % hpBar
	return bar / hpBar, next
}

// LastDiscount é a Vida que a intensidade zerada ainda tira: reserva de 5 a 9 → 1; de 0 a 4 → 0.
func LastDiscount(reserve int) int {
	if reserve >= hpBar/2 {
		return 1
	}
	return 0
}

// Discount tira o total (tratar, ou a Cura de quem sangra desacordado) da intensidade. Chegou
// a 0 ou menos: o efeito sai (gone, intensidade 0) com o último desconto em hpLost.
func Discount(e Effect, total int) (next Effect, gone bool, hpLost int) {
	next = e.Clone()
	next.Params.Intensity -= total
	if next.Params.Intensity > 0 {
		return next, false, 0
	}
	next.Params.Intensity = 0
	return next, true, LastDiscount(next.Params.Reserve)
}

// Recover tira o total da recuperação dos pontos. Chegou a 0 ou menos: o efeito sai (gone,
// pontos 0) e leftover é quanto o total passou dos pontos.
func Recover(e Effect, total int) (next Effect, gone bool, leftover int) {
	next = e.Clone()
	next.Params.Points -= total
	if next.Params.Points > 0 {
		return next, false, 0
	}
	leftover = -next.Params.Points
	next.Params.Points = 0
	return next, true, leftover
}

// RecoveryOf é o teste de recuperação do efeito (a peça PieceRecovery) e se ele roda: só com
// pontos definidos (> 0). Sem a peça (Inconsciente, sentido pela causa…) devolve false.
func RecoveryOf(e Effect) (TestRef, bool) {
	for _, p := range e.Pieces() {
		if p.Kind == PieceRecovery {
			return p.Test, p.Points > 0
		}
	}
	return TestRef{}, false
}
