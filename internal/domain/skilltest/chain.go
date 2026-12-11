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
	GuardEffectID     *uuid.UUID // a Guarda aberta que a corrente pôs
	// WasBroken: a corrente já estava quebrada na última leitura depois de acontecer. A Guarda
	// aberta entra na passagem de "não quebrada" para "quebrada", não a cada leitura: a que o
	// mestre tirou não volta sozinha.
	WasBroken bool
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
			if broken {
				t.State = StateSkipped
				t.Outcome = nil
				t.Breaks = false
				continue
			}
			out := derive(t, carry)
			t.Bonus = carry
			t.Outcome = &out
			t.State = StateRolled
			if t.NoDifficulty {
				carry = 0
				t.Breaks = false
				continue
			}
			m := out.Total - t.Difficulty.Value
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
