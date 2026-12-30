package matchsession_test

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"testing"
)

func TestStatusRestoreCarriesOnlyItsOwnAttackPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, policy string
		blocked      bool
	}{
		{"keep", "keep", false}, {"remove", "remove", false}, {"default", "", false}, {"refused", "keep", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newDefaultFixture(t)
			a := mustEnqueue(t, f.session, f.playerB, attackBy(f.b, f.c))
			if err := f.session.SetHiddenAttackPolicy(a.GetID(), tc.policy); err != nil {
				t.Fatal(err)
			}
			setEffects(f.session, f.b, kindOnly(f.b, statuseffect.KindStunned))
			drops := f.session.DropRefusedByStatus(f.b)
			if len(drops) != 1 || len(f.session.HiddenAttackPolicies()) != 0 {
				t.Fatal("cancelled policy remained active")
			}
			if !tc.blocked {
				setEffects(f.session, f.b)
			}
			restored, refused := f.session.RestoreCancelledByStatus(drops)
			if tc.blocked {
				if len(restored) != 0 || len(refused) != 1 || len(f.session.HiddenAttackPolicies()) != 0 {
					t.Fatal("refused action restored a policy")
				}
				return
			}
			if len(restored) != 1 || restored[0].GetID() != a.GetID() || f.session.HiddenAttackPolicy(a.GetID()) != tc.policy {
				t.Errorf("restored policies %v, want %q on %v", f.session.HiddenAttackPolicies(), tc.policy, a.GetID())
			}
			if _, err := f.session.CancelAction(f.playerB, a.GetID()); err != nil {
				t.Fatal(err)
			}
			b := mustEnqueue(t, f.session, f.playerB, attackBy(f.b, f.c))
			if b.GetID() == a.GetID() || len(f.session.HiddenAttackPolicies()) != 0 {
				t.Fatal("new attack inherited an old policy")
			}
		})
	}
}
