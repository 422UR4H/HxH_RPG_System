package matchsession

import (
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// "defense" numa reação que caiu na corrente endereça a DefaultDefense, para qualquer tipo
// menos o "nada": é o que o resolvedor lê (rolada) quando a reação falha.
func TestResolveRollCheckDefenseOnChainSkippedReaction(t *testing.T) {
	newReaction := func(kind action.ReactionKind, skipped bool) *action.Action {
		r := action.NewAction(uuid.New(), nil, uuid.New(), nil, action.ActionSpeed{},
			nil, nil, nil, nil, nil, nil, nil)
		r.ReactionKind = kind
		r.Chain = action.ChainEffect{Skipped: skipped}
		return r
	}
	edit := action.ConditionEdit{Field: action.FieldDefense}

	for _, kind := range []action.ReactionKind{action.ReactEscape, action.ReactClosedEscape, action.ReactRepel} {
		t.Run(string(kind)+" fallen gets the carrier", func(t *testing.T) {
			r := newReaction(kind, true)
			rc, err := resolveRollCheck(r, edit)
			if err != nil {
				t.Fatalf("err = %v, want the DefaultDefense carrier", err)
			}
			if rc != r.DefaultDefense || rc == nil {
				t.Error("want the reaction's DefaultDefense")
			}
		})
		t.Run(string(kind)+" standing keeps the old behaviour", func(t *testing.T) {
			if _, err := resolveRollCheck(newReaction(kind, false), edit); err != ErrConditionTargetMissing {
				t.Errorf("err = %v, want ErrConditionTargetMissing", err)
			}
		})
	}
	t.Run("nothing stays nothing", func(t *testing.T) {
		if _, err := resolveRollCheck(newReaction(action.ReactNothing, true), edit); err != ErrConditionTargetMissing {
			t.Errorf("err = %v, want ErrConditionTargetMissing", err)
		}
	})
}
