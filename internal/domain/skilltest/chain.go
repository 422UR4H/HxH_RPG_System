package skilltest

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/google/uuid"
)

// StepKind é o tipo de um passo da corrente.
type StepKind string

const (
	StepMove     StepKind = "move"
	StepAttack   StepKind = "attack"
	StepInteract StepKind = "interact"
	StepTest     StepKind = "test"
	StepReaction StepKind = "reaction"
)

// Step é um passo da corrente; TestID só vale em StepTest.
type Step struct {
	Kind   StepKind
	TestID uuid.UUID
}

// Chain é a corrente de testes de uma ação ou reação: uma lista explícita de passos
// (não depende de existirem duas barras).
type Chain struct {
	ActionID, ActorID uuid.UUID
	Origin            OriginKind // OriginAction ou OriginReaction
	Steps             []Step
	Tests             []*Check // os testes dos passos, em qualquer ordem; Test(id) acha
	FeintChecks       []*Check // um por alvo personagem, nascem na abertura
	HappenedAt        *time.Time
	GuardEffectID     *uuid.UUID // a Guarda que esta corrente sustenta, possivelmente com outras
	// WasBroken marca se a corrente já pedia Guarda na leitura anterior.
	// Só uma nova causa a abre depois de uma retirada manual.
	WasBroken bool
	// Declared é a declaração como o jogador a mandou, fixada na chegada: o que o dono recebe
	// antes de a corrente acontecer. As mudanças do mestre (acrescentar, mudar, tirar, reordenar)
	// nunca chegam a ela. nil = o jogador não declarou testes (corrente só do mestre ou da finta).
	Declared *Declaration
	// MoveSkippedAtHappen é o "movimento pulado" no instante em que a corrente aconteceu: é ele
	// que decide se a peça andou, e o que o jogador recebe da ação aberta. Uma marca ou ordem do
	// mestre depois pode virar o MoveSkipped da ação, mas a peça nunca volta nem anda (§17.3d).
	MoveSkippedAtHappen bool
	// OwnEffects são os efeitos que a própria corrente causou (a Guarda aberta da queda, o Morto
	// do último desconto de um tratar). Os testes dela não os leem: o que veio antes vale. Só em
	// memória, como GuardEffectID.
	OwnEffects []uuid.UUID
}

// Declaration é a corrente como o dono a declarou: os passos e, de cada teste, só o id e o
// assunto (spec §5.6).
type Declaration struct {
	Steps []Step
	Tests []DeclaredTest
}

// DeclaredTest é um teste declarado: o id e o assunto, sem dado nem resultado.
type DeclaredTest struct {
	ChargePoints int
	ID           uuid.UUID
	Subject      Subject
	// Against é o efeito contra o qual o jogador declarou o teste (E12); nil = contra nenhum.
	Against *uuid.UUID
}

// Declare fixa a declaração com os passos e os testes de agora; chamado na chegada, antes de
// qualquer mudança do mestre.
func (c *Chain) Declare() {
	d := &Declaration{Steps: slices.Clone(c.Steps)}
	for _, t := range c.Tests {
		dt := DeclaredTest{ChargePoints: t.ChargePoints, ID: t.ID, Subject: t.Subject}
		if t.Against != nil {
			id := *t.Against
			dt.Against = &id
		}
		d.Tests = append(d.Tests, dt)
	}
	c.Declared = d
}

// Test acha um teste da corrente pelo id; nil se não existe.
func (c *Chain) Test(id uuid.UUID) *Check {
	for _, t := range c.Tests {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// Clone é uma cópia profunda da corrente.
func (c *Chain) Clone() Chain {
	out := *c
	out.Steps = slices.Clone(c.Steps)
	out.Tests = cloneChecks(c.Tests)
	out.FeintChecks = cloneChecks(c.FeintChecks)
	out.HappenedAt = clonePtr(c.HappenedAt)
	out.GuardEffectID = clonePtr(c.GuardEffectID)
	out.OwnEffects = slices.Clone(c.OwnEffects)
	if c.Declared != nil {
		d := Declaration{Steps: slices.Clone(c.Declared.Steps), Tests: slices.Clone(c.Declared.Tests)}
		out.Declared = &d
	}
	return out
}

func cloneChecks(in []*Check) []*Check {
	if in == nil {
		return nil
	}
	out := make([]*Check, len(in))
	for i, c := range in {
		out[i] = c.clone()
	}
	return out
}

// ChainResult é o que a corrente decidiu.
type ChainResult struct {
	FinalBonus      int  // margem que chega ao ataque (ação) ou à esquiva/repelir (reação)
	FinalSkipped    bool // ataque (ação) / esquiva-repelir (reação) não acontece
	MoveSkipped     bool
	InteractSkipped bool
	BrokenAt        uuid.UUID // teste que derrubou; Nil = nenhum
}

// DeriveFunc devolve o resultado do teste com o bônus somado ao modificador.
type DeriveFunc func(c *Check, bonus int) service.RollOutcome

// breakThreshold: faltar 10 ou mais derruba a corrente (§5.3).
const breakThreshold = -10

// BodyBreak considera só o teste que derrubou a corrente na última leitura.
// A queda pode ter vindo depois do ataque. A Carga com pontos não o derruba.
func (c *Chain) BodyBreak() bool {
	return slices.ContainsFunc(c.Tests, func(t *Check) bool { return t.Breaks && t.Subject.CommitsBody() })
}

// OpensGuard inclui a exceção da Carga, que deixa o ataque sair.
func (c *Chain) OpensGuard() bool {
	return c.BodyBreak() || slices.ContainsFunc(c.Tests, func(t *Check) bool { return t.ChargeShortfall >= -breakThreshold })
}

// Walk percorre os passos na ordem e escreve o resultado nos testes. É puro (não rola nada):
// roda a cada mudança. Antes de a corrente acontecer o resultado é a previsão do mestre.
func (c *Chain) Walk(derive DeriveFunc, now time.Time) ChainResult {
	var res ChainResult
	carry := 0
	broken := false
	for _, st := range c.Steps {
		switch st.Kind {
		case StepTest:
			t := c.Test(st.TestID)
			if t == nil {
				continue
			}
			// O instante do teste é fixado uma vez, quando a corrente já aconteceu — pulado ou
			// rolado: o histórico conta os leitores desde ele (SeesInHistory), e sem ele cairia
			// para "agora".
			if t.ResolvedAt == nil && c.HappenedAt != nil {
				n := now
				t.ResolvedAt = &n
			}
			t.ChargeBonus, t.ChargeShortfall, t.StrikeSpeed = 0, 0, 0
			if broken {
				t.State = StateSkipped
				t.Outcome = nil
				t.Breaks = false
				continue
			}
			out := derive(t, carry)
			if t.Hold != nil && t.Hold.Unavailable {
				// A tentativa não aconteceu: a margem passa por cima dela, como pelo movimento.
				t.State = StateSkipped
				t.Outcome = nil
				t.Breaks = false
				t.Bonus = 0
				continue
			}
			t.Bonus = carry
			t.Outcome = &out
			t.State = StateRolled
			if t.NoDifficulty {
				carry = 0
				t.Breaks = false
				continue
			}
			m := out.Total - t.Difficulty.Value
			if t.ChargePoints > 0 {
				// A sobra não aumenta o golpe. Mesmo no patamar do 10 o ataque sai.
				t.ChargeShortfall = max(0, -m)
				t.ChargeBonus = max(0, t.ChargePoints-t.ChargeShortfall)
				t.Breaks = false
				carry = -t.ChargeShortfall
				continue
			}
			if t.BreaksOverride != nil {
				t.Breaks = *t.BreaksOverride
			} else {
				t.Breaks = m <= breakThreshold
			}
			if t.Breaks {
				broken = true
				res.BrokenAt = t.ID
				carry = 0
				continue
			}
			carry = m // a falta também passa (§5.2)
		case StepMove:
			res.MoveSkipped = broken
		case StepInteract:
			res.InteractSkipped = broken
		case StepAttack:
			res.FinalSkipped = broken
			if !broken {
				res.FinalBonus = carry
			}
			carry = 0
		case StepReaction:
			res.FinalSkipped = broken
			if !broken {
				res.FinalBonus = carry
			}
		}
	}
	return res
}
