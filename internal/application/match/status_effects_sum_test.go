package match_test

import (
	"reflect"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func intp(n int) *int { return &n }

func TestStatusEffectsUC_SumOnReapply(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	uc := appmatch.NewStatusEffectsUC()
	bleeding := statuseffect.Draft{Kind: statuseffect.KindBleeding}

	t.Run("batch: who has it sums as edited, who lacks it gets it applied", func(t *testing.T) {
		f := newSESession(t)
		mustApply(t, uc, f, f.pc1, bleeding, now)
		existing := f.s.StatusEffectsOf(f.pc1)[0]
		ch, err := uc.Apply(f.s, f.master, f.master,
			appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1, f.pc2}, Draft: bleeding}, now)
		if err != nil {
			t.Fatalf("Apply: %v", err)
		}
		if len(ch.Characters) != 2 || len(ch.Writes) != 2 {
			t.Fatalf("characters=%v writes=%d", ch.Characters, len(ch.Writes))
		}
		if w := ch.Writes[0]; w.Event.Change != statuseffect.ChangeEdited || w.Effect.ID != existing.ID || w.Effect.Params.Intensity != 20 {
			t.Errorf("sum write = %+v", w)
		}
		if w := ch.Writes[1]; w.Event.Change != statuseffect.ChangeApplied || w.Effect.CharacterID != f.pc2 {
			t.Errorf("apply write = %+v", w)
		}
		if got := f.s.StatusEffectsOf(f.pc1); len(got) != 1 || got[0].Params.Intensity != 20 {
			t.Errorf("session pc1 = %+v", got)
		}
	})

	t.Run("a merge keeps the restricted audience and the alias", func(t *testing.T) {
		for _, kind := range []statuseffect.Kind{statuseffect.KindStunned, statuseffect.KindBleeding} {
			f := newSESession(t)
			draft := statuseffect.Draft{Kind: kind, Alias: "Golpe na nuca",
				Audience: &statuseffect.Audience{Players: []uuid.UUID{f.p2}}}
			if kind == statuseffect.KindStunned {
				draft.Params.Points = intp(5)
			}
			mustApply(t, uc, f, f.pc1, draft, now)
			// Reaplicado sem apelido nem audiência (o padrão do tipo): ficam os do existente.
			again := statuseffect.Draft{Kind: kind}
			if kind == statuseffect.KindStunned {
				again.Params.Points = intp(3)
			}
			ch, err := uc.Apply(f.s, f.master, f.master,
				appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1}, Draft: again}, now)
			if err != nil || len(ch.Writes) != 1 {
				t.Fatalf("%s: err=%v writes=%+v", kind, err, ch.Writes)
			}
			for where, e := range map[string]statuseffect.Effect{"write": ch.Writes[0].Effect, "session": f.s.StatusEffectsOf(f.pc1)[0]} {
				if e.Alias != "Golpe na nuca" || e.Audience == nil || e.Audience.Everyone || e.Audience.Owner ||
					len(e.Audience.Players) != 1 || e.Audience.Players[0] != f.p2 {
					t.Errorf("%s %s: alias %q audience %+v, want the existing ones", kind, where, e.Alias, e.Audience)
				}
			}
		}
	})

	for _, tc := range []struct {
		name        string
		draft       statuseffect.Draft
		wantAliases [2]string
		wantPublic  bool
	}{
		{"only alias", statuseffect.Draft{Kind: statuseffect.KindBleeding, Alias: "Ferida"}, [2]string{"Ferida", "Ferida"}, false},
		{"only visibility", statuseffect.Draft{Kind: statuseffect.KindBleeding, Audience: &statuseffect.Audience{Everyone: true}}, [2]string{"Corte", "Arranhão"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSESession(t)
			ids := []uuid.UUID{f.pc1, f.pc2}
			viewers := []*statuseffect.Audience{{Players: []uuid.UUID{f.p1}}, {Players: []uuid.UUID{f.p2}}}
			for i, alias := range []string{"Corte", "Arranhão"} {
				mustApply(t, uc, f, ids[i], statuseffect.Draft{Kind: statuseffect.KindBleeding, Alias: alias, Audience: viewers[i]}, now)
			}
			in := appmatch.ApplyStatusEffectInput{CharacterIDs: ids, Draft: tc.draft}
			ch, err := uc.Apply(f.s, f.master, f.master, in, now)
			if err != nil || len(ch.Writes) != 2 {
				t.Fatalf("soma em lote = %+v, erro = %v", ch, err)
			}
			for i, id := range ids {
				want := viewers[i]
				if tc.wantPublic {
					want = &statuseffect.Audience{Everyone: true}
				}
				e := f.s.StatusEffectsOf(id)[0]
				if e.Params.Intensity != 20 || e.Alias != tc.wantAliases[i] || !reflect.DeepEqual(e.Audience, want) {
					t.Errorf("soma em %s: intensidade %d, apelido %q, lista %+v", id, e.Params.Intensity, e.Alias, e.Audience)
				}
			}
		})
	}

	t.Run("stunned without extra points can still change its alias", func(t *testing.T) {
		f := newSESession(t)
		mustApply(t, uc, f, f.pc1, statuseffect.Draft{Kind: statuseffect.KindStunned, Params: statuseffect.ParamsInput{Points: intp(5)}}, now)
		in := appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1}, Draft: statuseffect.Draft{Kind: statuseffect.KindStunned, Alias: "Choque"}}
		ch, err := uc.Apply(f.s, f.master, f.master, in, now)
		if err != nil || len(ch.Writes) != 1 || ch.Writes[0].Effect.Alias != "Choque" || ch.Writes[0].Effect.Params.Points != 5 {
			t.Fatalf("troca sem pontos = %+v, erro = %v", ch, err)
		}
	})

	t.Run("stunned without points on an existing stunned changes nothing", func(t *testing.T) {
		f := newSESession(t)
		mustApply(t, uc, f, f.pc1, statuseffect.Draft{Kind: statuseffect.KindStunned, Params: statuseffect.ParamsInput{Points: intp(5)}}, now)
		ch, err := uc.Apply(f.s, f.master, f.master,
			appmatch.ApplyStatusEffectInput{CharacterIDs: []uuid.UUID{f.pc1}, Draft: statuseffect.Draft{Kind: statuseffect.KindStunned}}, now)
		if err != nil || len(ch.Characters) != 0 || len(ch.Writes) != 0 {
			t.Fatalf("err=%v change=%+v", err, ch)
		}
		if got := f.s.StatusEffectsOf(f.pc1); len(got) != 1 || got[0].Params.Points != 5 {
			t.Errorf("session = %+v", got)
		}
	})
}

func TestStatusEffectsUC_EditToZero(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	uc := appmatch.NewStatusEffectsUC()

	for _, tt := range []struct {
		name    string
		reserve int
	}{
		{name: "reserve 7 costs the last discount", reserve: 7},
		{name: "reserve 3 costs nothing", reserve: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newSESession(t)
			// Uma ficha de verdade (com a barra de Vida) para pc1: o último desconto a desce.
			f.s = matchsession.NewMatchSession(uuid.New(), map[uuid.UUID]*csSheet.CharacterSheet{
				f.pc1: buildPlainSheet(t), f.pc2: {}, f.npc: {},
			}, []*match.Participant{
				{Sheet: csEntity.Summary{UUID: f.pc1, PlayerUUID: &f.p1}},
				{Sheet: csEntity.Summary{UUID: f.pc2, PlayerUUID: &f.p2}},
				{Sheet: csEntity.Summary{UUID: f.npc, MasterUUID: &f.master}},
			})
			mustApply(t, uc, f, f.pc1, statuseffect.Draft{Kind: statuseffect.KindPoisoned}, now)
			cur := f.s.StatusEffectsOf(f.pc1)
			cur[0].Params.Reserve = tt.reserve
			f.s.ReplaceStatusEffects(f.pc1, cur)

			ch, err := uc.Edit(f.s, f.master, f.master, cur[0].ID,
				statuseffect.Patch{Params: &statuseffect.ParamsInput{Intensity: intp(0)}}, now)
			if err != nil {
				t.Fatalf("Edit: %v", err)
			}
			if len(ch.Writes) != 1 || !ch.Writes[0].Delete || ch.Writes[0].Event.Change != statuseffect.ChangeRemoved ||
				ch.Writes[0].Effect.Params.Intensity != 0 {
				t.Fatalf("writes = %+v", ch.Writes)
			}
			if len(f.s.StatusEffectsOf(f.pc1)) != 0 {
				t.Error("effect still in the session")
			}
			want := 0
			if tt.reserve >= 5 {
				want = 1
			}
			// O último desconto já desceu a Vida na sessão (E15) e volta em HP.
			if want == 0 && len(ch.HP) != 0 {
				t.Errorf("HP = %+v, want nothing", ch.HP)
			}
			if want > 0 && (len(ch.HP) != 1 || ch.HP[0].CharacterID != f.pc1 || ch.HP[0].Delta != -want) {
				t.Errorf("HP = %+v, want -%d on %s", ch.HP, want, f.pc1)
			}
		})
	}
}
