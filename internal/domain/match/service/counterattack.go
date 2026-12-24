package service

import (
	"iter"

	"github.com/google/uuid"
)

// CounterattackResult contém um único confronto contra o autor da ação.
// Result.ReactionID identifica a resposta, inclusive a padrão.
type CounterattackResult struct {
	HitTotalHidden bool // só na projeção com CD oculta
	ActionID       uuid.UUID
	ActorID        uuid.UUID
	Result         CharacterResult
	Return         *ReturnResult
}

// AllCharacterResults percorre cada resposta na ordem de liquidação.
func (res *TurnResolution) AllCharacterResults() iter.Seq[CharacterResult] {
	return func(yield func(CharacterResult) bool) {
		for _, cr := range res.CharacterResults {
			if !yield(cr) {
				return
			}
		}
		for _, counter := range res.Counterattacks {
			if !yield(counter.Result) {
				return
			}
		}
	}
}

// A ordem dos golpes é a da abertura, seguida pela chegada dos que
// ficaram sem abrir. A ordem de abertura das defesas não a altera.
func (tr TurnResolver) resolveCounterattacks(in ResolveInput, res *TurnResolution) {
	t := in.Turn
	ids := t.OpenedReactionIDs()
	for _, r := range t.UnopenedReactions() {
		ids = append(ids, r.GetID())
	}
	damage := 0
	lethal := false
	for _, id := range ids {
		r := t.Counterattack(id)
		if r == nil {
			continue
		}
		var strike TurnResolution
		tr.resolveStrike(in, *r, &strike)
		res.DiceShort = append(res.DiceShort, strike.DiceShort...)
		res.Errors = append(res.Errors, strike.Errors...)
		if len(strike.CharacterResults) == 0 {
			continue
		}
		cr := strike.CharacterResults[0]
		damage += cr.EffectiveDamage
		// A prévia marca só o golpe que atravessou o mínimo.
		cr.Dies = !lethal && dies(in.Sheets[cr.TargetID], damage, in.Effects[cr.TargetID])
		lethal = lethal || cr.Dies
		res.Counterattacks = append(res.Counterattacks, CounterattackResult{
			ActionID: id, ActorID: r.GetActorID(), Result: cr, Return: strike.Return,
		})
	}
}
