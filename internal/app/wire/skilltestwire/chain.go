package skilltestwire

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// A corrente de testes de uma ação ou reação no fio (fase 2). Três cortes do mesmo desenho:
//   - mestre (MasterChainOf): tudo, com o resultado previsto antes de a corrente acontecer, os
//     testes contra a finta e o efeito na ação;
//   - jogador, depois de acontecer: os passos e, dos testes, só os de que ele é leitor, cada um
//     cortado por skilltest.ViewFor (a sala junta os testes: PlayerChainHeader + PlayerCheckOf);
//   - dono, antes de acontecer (DeclaredChain): só a declaração original.

// ChainStep é um passo da corrente; testId só num passo "test".
type ChainStep struct {
	Kind   string     `json:"kind"`
	TestID *uuid.UUID `json:"testId,omitempty"`
}

// ChainEffect é o que a corrente decidiu para a ação (só o mestre).
type ChainEffect struct {
	Bonus           int  `json:"bonus"`
	Skipped         bool `json:"skipped"`
	MoveSkipped     bool `json:"moveSkipped"`
	InteractSkipped bool `json:"interactSkipped"`
}

// Chain é a corrente no fio. tests leva MasterCheck (mestre), PlayerCheck (jogador) ou
// DeclaredTest (a declaração ao dono); sempre lista.
type Chain struct {
	Origin      string        `json:"origin"`
	ActorID     uuid.UUID     `json:"actorId"`
	Steps       []ChainStep   `json:"steps"`
	Tests       []any         `json:"tests"`
	FeintChecks []MasterCheck `json:"feintChecks,omitempty"`
	Happened    bool          `json:"happened"`
	Effect      *ChainEffect  `json:"effect,omitempty"`
}

// MasterHold traz a oposição completa, sem a lista de leitores.
type MasterHold struct {
	HolderID    uuid.UUID `json:"holderId"`
	Grab        *Outcome  `json:"grab,omitempty"`
	Tied        bool      `json:"tiedAtSettlement,omitempty"`
	Unavailable bool      `json:"unavailable,omitempty"`
}

// PlayerHold só aparece para quem viu quem segurava e conhece a CD.
type PlayerHold struct {
	HolderID  uuid.UUID `json:"holderId"`
	GrabTotal int       `json:"grabTotal"`
	Tied      bool      `json:"tiedAtSettlement,omitempty"`
}

// ChargedStrike separa a quantidade declarada dos resultados protegidos pela margem.
type ChargedStrike struct {
	ChargePoints    int  `json:"chargePoints,omitempty"`
	ChargeBonus     *int `json:"chargeBonus,omitempty"`
	ChargeShortfall *int `json:"chargeShortfall,omitempty"`
	StrikeSpeed     *int `json:"strikeSpeed,omitempty"`
}

func chargedStrikeOf(c *skilltest.Check, showResult bool) ChargedStrike {
	if c.ChargePoints <= 0 {
		return ChargedStrike{}
	}
	out := ChargedStrike{ChargePoints: c.ChargePoints}
	if showResult && c.State == skilltest.StateRolled {
		bonus, shortfall, speed := c.ChargeBonus, c.ChargeShortfall, c.StrikeSpeed
		out.ChargeBonus, out.ChargeShortfall, out.StrikeSpeed = &bonus, &shortfall, &speed
	}
	return out
}

// MasterCheck é um teste da corrente como o mestre o vê: o MasterTest da fase 1 e os campos
// próprios de um teste fora de lote.
type MasterCheck struct {
	MasterTest
	ChargedStrike
	Hold           *MasterHold `json:"hold,omitempty"`
	Display        string      `json:"display"`
	Public         bool        `json:"public"`
	Bonus          int         `json:"bonus"`
	Breaks         bool        `json:"breaks"`
	BreaksOverride *bool       `json:"breaksOverride,omitempty"`
	NoDifficulty   bool        `json:"noDifficulty,omitempty"`
}

// PlayerCheck é um teste da corrente como um leitor o vê: o PlayerTest da fase 1 (o corte do
// ViewFor) e o modo, se está sem CD e — só a quem o ViewFor dá a margem deste teste — a margem
// que chegou e se derrubou (Bonus é a margem do teste anterior e Breaks sai da deste: dados
// assim denunciariam a margem de um teste oculto, secreto ou fora do alcance do leitor).
type PlayerCheck struct {
	PlayerTest
	ChargedStrike
	Hold         *PlayerHold `json:"hold,omitempty"`
	Display      string      `json:"display"`
	Bonus        *int        `json:"bonus,omitempty"`
	Breaks       *bool       `json:"breaks,omitempty"`
	NoDifficulty bool        `json:"noDifficulty,omitempty"`
}

// DeclaredTest é um teste como o dono o declarou, sem resultados.
type DeclaredTest struct {
	ChargePoints int        `json:"chargePoints,omitempty"`
	ID           uuid.UUID  `json:"id"`
	Subject      Subject    `json:"subject"`
	Against      *uuid.UUID `json:"against,omitempty"`
}

func chainHeader(c *skilltest.Chain) Chain { return chainHeaderWith(c, c.Steps) }

func chainHeaderWith(c *skilltest.Chain, steps []skilltest.Step) Chain {
	out := Chain{
		Origin: string(c.Origin), ActorID: c.ActorID,
		Steps: make([]ChainStep, 0, len(steps)), Tests: []any{},
		Happened: c.HappenedAt != nil,
	}
	for _, st := range steps {
		s := ChainStep{Kind: string(st.Kind)}
		if st.Kind == skilltest.StepTest {
			id := st.TestID
			s.TestID = &id
		}
		out.Steps = append(out.Steps, s)
	}
	return out
}

// MasterCheckOf é um teste da corrente inteiro, como o mestre o vê.
func MasterCheckOf(c *skilltest.Check) MasterCheck {
	out := MasterCheck{
		ChargedStrike: chargedStrikeOf(c, true), MasterTest: MasterTestOf(c), Display: string(c.Display), Public: c.Public,
		Bonus: c.Bonus, Breaks: c.Breaks, BreaksOverride: c.BreaksOverride, NoDifficulty: c.NoDifficulty,
	}
	if h := c.Hold; h != nil {
		out.Hold = &MasterHold{HolderID: h.HolderID, Tied: h.Tied, Unavailable: h.Unavailable}
		if !h.Unavailable && !c.NoDifficulty && c.State == skilltest.StateRolled {
			out.Hold.Grab = OutcomeOf(&h.Grab)
		}
	}
	return out
}

// MasterChainOf é a corrente inteira, como o mestre a vê, com o efeito que ela deu à ação.
func MasterChainOf(c *skilltest.Chain, eff ChainEffect) Chain {
	out := chainHeader(c)
	for _, t := range c.Tests {
		out.Tests = append(out.Tests, MasterCheckOf(t))
	}
	for _, t := range c.FeintChecks {
		out.FeintChecks = append(out.FeintChecks, MasterCheckOf(t))
	}
	out.Effect = &eff
	return out
}

// DeclaredChain é a corrente como o dono a declarou (c.Declared, fixada na chegada), antes de
// acontecer: passos, ids e assuntos — nenhum dado, total, margem nem "derruba" (spec §5.6), e
// nada do que o mestre mudou depois. O chamador garante c.Declared != nil.
func DeclaredChain(c *skilltest.Chain) Chain {
	out := chainHeaderWith(c, c.Declared.Steps)
	out.Happened = false
	for _, t := range c.Declared.Tests {
		out.Tests = append(out.Tests, DeclaredTest{ID: t.ID, Subject: SubjectOf(t.Subject), Against: cloneID(t.Against), ChargePoints: t.ChargePoints})
	}
	return out
}

// PlayerChainHeader é a corrente de um jogador ainda sem testes, com os passos que
// skilltest.ProjectChainFor lhe deu (steps): o chamador junta cada teste de que o leitor é
// leitor (PlayerCheckOf).
func PlayerChainHeader(c *skilltest.Chain, steps []skilltest.Step) Chain {
	return chainHeaderWith(c, steps)
}

// PlayerCheckOf é o teste da corrente que o leitor vê (v = skilltest.ViewFor). Bonus e Breaks
// só vão quando o ViewFor deu ao leitor a margem deste teste (v.Margin); do contrário (modo
// oculto, troca pedida, teste que não aconteceu ou não rolou) ficam de fora.
func PlayerCheckOf(c *skilltest.Check, v skilltest.CheckView, autoFailedBy []string) PlayerCheck {
	out := PlayerCheck{PlayerTest: PlayerTestOf(v, autoFailedBy), Display: string(c.Display), NoDifficulty: c.NoDifficulty}
	// A quantidade revela a CD do golpe carregado.
	if v.Difficulty != nil {
		out.ChargedStrike = chargedStrikeOf(c, v.Margin != nil)
	}
	if v.Margin != nil {
		bonus, breaks := c.Bonus, c.Breaks
		out.Breaks = &breaks
		if !v.HideBonus {
			out.Bonus = &bonus
		}
		if h := c.Hold; h != nil && v.Difficulty != nil {
			out.Hold = &PlayerHold{HolderID: h.HolderID, GrabTotal: h.Grab.Total, Tied: h.Tied}
		}
	}
	return out
}
