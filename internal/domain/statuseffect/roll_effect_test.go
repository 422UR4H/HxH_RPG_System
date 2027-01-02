package statuseffect_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func weakened(a se.Aptitude, dis int, pen int) se.Effect {
	return se.Effect{Kind: se.KindWeakened, Aptitude: a, Params: se.Params{Disadvantage: dis, Penalty: pen}}
}

func sense(s se.Sense, lvl se.SenseLevel, dis int, pen int, faces ...se.TouchFace) se.Effect {
	return se.Effect{Kind: se.KindSense, Sense: s,
		Params: se.Params{Level: lvl, Disadvantage: dis, Penalty: pen, Faces: faces}}
}

func TestRollEffectOfAutoFailKeepsExactEffects(t *testing.T) {
	vision, hearing := sense(se.SenseVision, se.SenseNullified, 0, 0), sense(se.SenseHearing, se.SenseNullified, 0, 0)
	vision.ID, hearing.ID = uuid.New(), uuid.New()
	stunned := se.Effect{Kind: se.KindStunned, ID: uuid.New()}
	got := se.RollEffectOf([]se.Effect{vision, stunned, hearing}, se.Test{Skill: enum.Hearing})
	if ids := got.AutoFailEffectIDs; len(ids) != 2 || !slices.Contains(ids, hearing.ID) || !slices.Contains(ids, stunned.ID) {
		t.Fatalf("causes = %v, want hearing %s and stunned %s", ids, hearing.ID, stunned.ID)
	}
}

func TestRollEffectOf(t *testing.T) {
	hit := se.Test{Skill: enum.Force, Domains: []se.Domain{se.DomainAttack}}
	tests := []struct {
		name    string
		effects []se.Effect
		test    se.Test
		want    se.RollEffect
	}{
		{"weakened physical weighs on hit", []se.Effect{weakened(se.AptitudePhysical, 1, 2)}, hit,
			se.RollEffect{Bias: -1, Penalty: -2, Kinds: []se.Kind{se.KindWeakened}}},
		{"weakened spiritual ignores hit", []se.Effect{weakened(se.AptitudeSpiritual, 1, 2)}, hit, se.RollEffect{}},
		{"weakened number only", []se.Effect{weakened(se.AptitudePhysical, 0, 3)}, hit,
			se.RollEffect{Penalty: -3, Kinds: []se.Kind{se.KindWeakened}}},
		{"weakened spiritual weighs on a spiritual skill", []se.Effect{weakened(se.AptitudeSpiritual, 1, 0)},
			se.Test{Skill: enum.Focus}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindWeakened}}},
		{"injured hurt weighs on its domain",
			[]se.Effect{{Kind: se.KindInjured, Params: se.Params{Injuries: map[se.Domain]se.InjuryLevel{se.DomainAttack: se.InjuryHurt}}}},
			hit, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindInjured}}},
		{"injured hurt ignores another domain",
			[]se.Effect{{Kind: se.KindInjured, Params: se.Params{Injuries: map[se.Domain]se.InjuryLevel{se.DomainAttack: se.InjuryHurt}}}},
			se.Test{Skill: enum.Reflex, Domains: []se.Domain{se.DomainDodge}}, se.RollEffect{}},
		{"vision nullified weighs on attack defense and dodge",
			[]se.Effect{sense(se.SenseVision, se.SenseNullified, 0, 0)}, hit,
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"vision nullified weighs on defense",
			[]se.Effect{sense(se.SenseVision, se.SenseNullified, 0, 0)}, se.Test{Domains: []se.Domain{se.DomainDefense}},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"vision nullified weighs on dodge",
			[]se.Effect{sense(se.SenseVision, se.SenseNullified, 0, 0)}, se.Test{Domains: []se.Domain{se.DomainDodge}},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"vision nullified auto fails a vision test",
			[]se.Effect{sense(se.SenseVision, se.SenseNullified, 0, 0)}, se.Test{Skill: enum.Vision},
			se.RollEffect{AutoFail: true, Kinds: []se.Kind{se.KindSense}}},
		{"vision impaired on a vision skill",
			[]se.Effect{sense(se.SenseVision, se.SenseImpaired, 1, 1)}, se.Test{Skill: enum.Vision},
			se.RollEffect{Bias: -1, Penalty: -1, Kinds: []se.Kind{se.KindSense}}},
		{"tact touch weighs on a tact skill test",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceTouch)}, se.Test{Skill: enum.Tact},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"weakened physical weighs on a physical attribute", []se.Effect{weakened(se.AptitudePhysical, 1, 1)},
			se.Test{Attribute: enum.Strength}, se.RollEffect{Bias: -1, Penalty: -1, Kinds: []se.Kind{se.KindWeakened}}},
		{"weakened mental weighs on a mental attribute", []se.Effect{weakened(se.AptitudeMental, 1, 0)},
			se.Test{Attribute: enum.Creativity}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindWeakened}}},
		{"weakened mental ignores a physical attribute", []se.Effect{weakened(se.AptitudeMental, 1, 0)},
			se.Test{Attribute: enum.Strength}, se.RollEffect{}},
		{"weakened spiritual weighs on a spiritual attribute", []se.Effect{weakened(se.AptitudeSpiritual, 1, 0)},
			se.Test{Attribute: enum.Conscience}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindWeakened}}},
		{"weakened physical ignores a mental attribute", []se.Effect{weakened(se.AptitudePhysical, 1, 0)},
			se.Test{Attribute: enum.Creativity}, se.RollEffect{}},
		{"tact balance weighs on a tact balance test",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceBalance)},
			se.Test{Skill: enum.Tact, Face: se.FaceBalance}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"tact touch ignores a tact balance test",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceTouch)},
			se.Test{Skill: enum.Tact, Face: se.FaceBalance}, se.RollEffect{}},
		{"tact touch weighs on a tact test with the touch face",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceTouch)},
			se.Test{Skill: enum.Tact, Face: se.FaceTouch}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"tact preemption weighs only on the preemption face",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FacePreemption)},
			se.Test{Skill: enum.Tact, Face: se.FacePreemption}, se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"tact preemption ignores a tact test without face",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FacePreemption)},
			se.Test{Skill: enum.Tact}, se.RollEffect{}},
		{"stunned auto fails the tact balance face too",
			[]se.Effect{{Kind: se.KindStunned, Params: se.Params{Points: 1}}},
			se.Test{Skill: enum.Tact, Face: se.FaceBalance}, se.RollEffect{AutoFail: true, Kinds: []se.Kind{se.KindStunned}}},
		{"tact balance only ignores a tact skill test",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 0, se.FaceBalance)}, se.Test{Skill: enum.Tact},
			se.RollEffect{}},
		{"tact balance weighs on the four domains",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 2, se.FaceBalance)}, hit,
			se.RollEffect{Bias: -1, Penalty: -2, Kinds: []se.Kind{se.KindSense}}},
		{"tact balance nullified weighs one level on a domain",
			[]se.Effect{sense(se.SenseTact, se.SenseNullified, 0, 0, se.FaceBalance)}, se.Test{Domains: []se.Domain{se.DomainMovement}},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"stunned auto fails every sense test",
			[]se.Effect{{Kind: se.KindStunned, Params: se.Params{Points: 1}}}, se.Test{Skill: enum.Smell},
			se.RollEffect{AutoFail: true, Kinds: []se.Kind{se.KindStunned}}},
		{"stunned auto fails the tact test whatever the face",
			[]se.Effect{{Kind: se.KindStunned, Params: se.Params{Points: 1}}}, se.Test{Skill: enum.Tact},
			se.RollEffect{AutoFail: true, Kinds: []se.Kind{se.KindStunned}}},
		{"dead auto fails every sense test", []se.Effect{{Kind: se.KindDead}}, se.Test{Skill: enum.Hearing},
			se.RollEffect{AutoFail: true, Kinds: []se.Kind{se.KindDead}}},
		{"prone weighs on reflex", []se.Effect{{Kind: se.KindProne}}, se.Test{Reaction: se.ReactionReflexDodge},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindProne}}},
		{"prone weighs on repel", []se.Effect{{Kind: se.KindProne}}, se.Test{Reaction: se.ReactionRepel},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindProne}}},
		{"prone weighs on escape", []se.Effect{{Kind: se.KindProne}}, se.Test{Reaction: se.ReactionEscape},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindProne}}},
		{"prone ignores evasion", []se.Effect{{Kind: se.KindProne}}, se.Test{Reaction: se.ReactionEvasion}, se.RollEffect{}},
		{"open guard escape disadvantage on both tests", []se.Effect{{Kind: se.KindOpenGuard}},
			se.Test{Reaction: se.ReactionEscape},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindOpenGuard}}},
		{"open guard default defense rolled only", []se.Effect{{Kind: se.KindOpenGuard}},
			se.Test{Domains: []se.Domain{se.DomainDefense}, Reaction: se.ReactionDefense},
			se.RollEffect{RolledOnly: true, Kinds: []se.Kind{se.KindOpenGuard}}},
		{"sources accumulate",
			[]se.Effect{weakened(se.AptitudePhysical, 1, 0), sense(se.SenseVision, se.SenseNullified, 0, 0)}, hit,
			se.RollEffect{Bias: -2, Kinds: []se.Kind{se.KindSense, se.KindWeakened}}},
		{"no effects is neutral", nil, hit, se.RollEffect{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := se.RollEffectOf(tt.effects, tt.test)
			if got.Bias != tt.want.Bias || got.Penalty != tt.want.Penalty || got.AutoFail != tt.want.AutoFail ||
				got.RolledOnly != tt.want.RolledOnly || !slices.Equal(got.Kinds, tt.want.Kinds) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// AutoFailKinds nomeia só quem causou a falha automática; quem apenas pesa no teste fica só em Kinds.
func TestRollEffectOfAutoFailKinds(t *testing.T) {
	vision := se.Test{Skill: enum.Vision}
	tests := []struct {
		name         string
		effects      []se.Effect
		wantKinds    []se.Kind
		wantAutoFail []se.Kind
	}{
		{"auto fail kind is listed",
			[]se.Effect{sense(se.SenseVision, se.SenseNullified, 0, 0)},
			[]se.Kind{se.KindSense}, []se.Kind{se.KindSense}},
		{"penalty-only kind is not listed",
			[]se.Effect{weakened(se.AptitudePhysical, 1, 2)}, []se.Kind(nil), nil},
		{"auto fail beside a penalty names only the cause",
			[]se.Effect{{Kind: se.KindUnconscious}, sense(se.SenseVision, se.SenseImpaired, 1, 1)},
			[]se.Kind{se.KindSense, se.KindUnconscious}, []se.Kind{se.KindUnconscious}},
		{"two causes are sorted and deduped",
			[]se.Effect{{Kind: se.KindUnconscious}, {Kind: se.KindStunned}, {Kind: se.KindUnconscious}},
			[]se.Kind{se.KindStunned, se.KindUnconscious}, []se.Kind{se.KindStunned, se.KindUnconscious}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := se.RollEffectOf(tt.effects, vision)
			if !slices.Equal(got.AutoFailKinds, tt.wantAutoFail) {
				t.Errorf("AutoFailKinds = %v, want %v", got.AutoFailKinds, tt.wantAutoFail)
			}
			if tt.name == "auto fail beside a penalty names only the cause" && !slices.Equal(got.Kinds, tt.wantKinds) {
				t.Errorf("Kinds = %v, want %v", got.Kinds, tt.wantKinds)
			}
		})
	}
}

// R4: num teste que está em dois conjuntos (o repelir, ataque E defesa), um mesmo status pesa
// uma vez só, pela parte mais forte; status diferentes somam.
func TestRollEffectOfRepelWeighsEachEffectOnce(t *testing.T) {
	repel := se.Test{Skill: enum.Repel, Domains: []se.Domain{se.DomainAttack, se.DomainDefense}, Reaction: se.ReactionRepel}
	injured := func(ds ...se.Domain) se.Effect {
		m := map[se.Domain]se.InjuryLevel{}
		for _, d := range ds {
			m[d] = se.InjuryHurt
		}
		return se.Effect{Kind: se.KindInjured, Params: se.Params{Injuries: m}}
	}
	vision := sense(se.SenseVision, se.SenseNullified, 0, 0)
	tests := []struct {
		name    string
		effects []se.Effect
		want    se.RollEffect
	}{
		{"vision nullified weighs one level", []se.Effect{vision},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindSense}}},
		{"injured attack only weighs on repel", []se.Effect{injured(se.DomainAttack)},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindInjured}}},
		{"injured attack and defense weighs one level", []se.Effect{injured(se.DomainAttack, se.DomainDefense)},
			se.RollEffect{Bias: -1, Kinds: []se.Kind{se.KindInjured}}},
		{"vision nullified plus injured attack sum", []se.Effect{vision, injured(se.DomainAttack)},
			se.RollEffect{Bias: -2, Kinds: []se.Kind{se.KindInjured, se.KindSense}}},
		{"vision nullified plus injured attack and defense sum per effect",
			[]se.Effect{vision, injured(se.DomainAttack, se.DomainDefense)},
			se.RollEffect{Bias: -2, Kinds: []se.Kind{se.KindInjured, se.KindSense}}},
		{"tact balance penalty weighs once",
			[]se.Effect{sense(se.SenseTact, se.SenseImpaired, 1, 3, se.FaceBalance)},
			se.RollEffect{Bias: -1, Penalty: -3, Kinds: []se.Kind{se.KindSense}}},
		{"prone and vision nullified sum", []se.Effect{{Kind: se.KindProne}, vision},
			se.RollEffect{Bias: -2, Kinds: []se.Kind{se.KindProne, se.KindSense}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := se.RollEffectOf(tt.effects, repel)
			if got.Bias != tt.want.Bias || got.Penalty != tt.want.Penalty || got.AutoFail != tt.want.AutoFail ||
				got.RolledOnly != tt.want.RolledOnly || !slices.Equal(got.Kinds, tt.want.Kinds) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAptitudeAndSenseOfSkill(t *testing.T) {
	for s, want := range map[enum.SkillName]se.Aptitude{
		enum.Focus: se.AptitudeSpiritual, enum.WillPower: se.AptitudeSpiritual, enum.SelfKnowledge: se.AptitudeSpiritual,
		enum.Coa: se.AptitudeSpiritual, enum.Mop: se.AptitudeSpiritual, enum.Aop: se.AptitudeSpiritual,
		enum.Force: se.AptitudePhysical, enum.Vision: se.AptitudePhysical, "": "",
	} {
		if got := se.AptitudeOfSkill(s); got != want {
			t.Errorf("AptitudeOfSkill(%q) = %q, want %q", s, got, want)
		}
	}
	if sn, ok := se.SenseOfSkill(enum.Taste); !ok || sn != se.SenseTaste {
		t.Errorf("SenseOfSkill(Taste) = %q, %v", sn, ok)
	}
	if _, ok := se.SenseOfSkill(enum.Force); ok {
		t.Error("Force is not a sense skill")
	}
	if _, ok := se.SenseOfSkill(""); ok {
		t.Error("no skill is not a sense skill")
	}
}

func TestRollEffectOf_Levels(t *testing.T) {
	tests := []struct {
		name    string
		effects []se.Effect
		test    se.Test
		want    se.RollEffect
	}{
		{"physical weakened with three levels", []se.Effect{weakened(se.AptitudePhysical, 3, 0)},
			se.Test{Skill: enum.Acrobatics}, se.RollEffect{Bias: -3, Kinds: []se.Kind{se.KindWeakened}}},
		{"impaired sense with two levels and a penalty", []se.Effect{sense(se.SenseHearing, se.SenseImpaired, 2, 1)},
			se.Test{Skill: enum.Hearing}, se.RollEffect{Bias: -2, Penalty: -1, Kinds: []se.Kind{se.KindSense}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := se.RollEffectOf(tt.effects, tt.test)
			if got.Bias != tt.want.Bias || got.Penalty != tt.want.Penalty || !slices.Equal(got.Kinds, tt.want.Kinds) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// O Lento pesa em todo teste de Agilidade e de Celeridade (perícia ou atributo), e só neles.
func TestRollEffectOf_Slowed(t *testing.T) {
	slowed := func(levels int) []se.Effect {
		return []se.Effect{{Kind: se.KindSlowed, Params: se.Params{Disadvantage: levels}}}
	}
	reached := []se.Test{
		{Skill: enum.Quickness}, {Skill: enum.Accelerate}, {Skill: enum.Brake},
		{Skill: enum.Legerity}, {Skill: enum.Repel}, {Skill: enum.Feint},
		{Attribute: enum.Agility}, {Attribute: enum.Celerity},
		{Skill: enum.Accelerate, Domains: []se.Domain{se.DomainMovement}},
	}
	for _, tt := range reached {
		name := string(tt.Skill) + string(tt.Attribute)
		t.Run(name+" one level", func(t *testing.T) {
			got := se.RollEffectOf(slowed(1), tt)
			if got.Bias != -1 || got.Penalty != 0 || !slices.Equal(got.Kinds, []se.Kind{se.KindSlowed}) {
				t.Errorf("got %+v, want Bias -1", got)
			}
		})
		t.Run(name+" four levels", func(t *testing.T) {
			if got := se.RollEffectOf(slowed(4), tt); got.Bias != -4 {
				t.Errorf("got %+v, want Bias -4", got)
			}
		})
	}
	untouched := []se.Test{
		{Skill: enum.Reflex}, {Skill: enum.Accuracy}, {Skill: enum.Stealth},
		{Skill: enum.Acrobatics}, {Skill: enum.Evasion}, {Attribute: enum.Dexterity}, {},
	}
	for _, tt := range untouched {
		t.Run(string(tt.Skill)+string(tt.Attribute)+" untouched", func(t *testing.T) {
			if got := se.RollEffectOf(slowed(4), tt); got.Bias != 0 || got.Penalty != 0 || len(got.Kinds) != 0 {
				t.Errorf("got %+v, want neutral", got)
			}
		})
	}
}

func TestAttributeOfSkill(t *testing.T) {
	tests := []struct {
		skill enum.SkillName
		want  enum.AttributeName
	}{
		{enum.Quickness, enum.Agility}, {enum.Accelerate, enum.Agility}, {enum.Brake, enum.Agility},
		{enum.Legerity, enum.Celerity}, {enum.Repel, enum.Celerity}, {enum.Feint, enum.Celerity},
		{enum.Vitality, enum.Resistance}, {enum.Defense, enum.Resistance},
		{enum.Force, enum.Strength}, {enum.Grab, enum.Strength},
		{enum.Acrobatics, enum.Flexibility}, {enum.Evasion, enum.Flexibility}, {enum.Sneak, enum.Flexibility},
		{enum.Reflex, enum.Dexterity}, {enum.Accuracy, enum.Dexterity}, {enum.Stealth, enum.Dexterity},
		{enum.Vision, enum.Sense}, {enum.Taste, enum.Sense},
		{enum.Heal, enum.Constitution}, {enum.Tenacity, enum.Constitution},
		{enum.Focus, enum.Flame}, {enum.SelfKnowledge, enum.Flame},
		{enum.Coa, enum.Conscience}, {enum.Aop, enum.Conscience},
		{"", ""},
	}
	for _, tt := range tests {
		if got := se.AttributeOfSkill(tt.skill); got != tt.want {
			t.Errorf("AttributeOfSkill(%q) = %q, want %q", tt.skill, got, tt.want)
		}
	}
	for _, s := range enum.AllSkillNames() {
		if se.AttributeOfSkill(s) == "" {
			t.Errorf("AttributeOfSkill(%q) has no attribute", s)
		}
	}
}

func TestOpenGuardPerception(t *testing.T) {
	guard := se.Effect{Kind: se.KindOpenGuard}
	for _, tc := range []struct {
		test se.Test
		bias int
	}{
		{se.Test{Skill: enum.Vision}, -1},
		{se.Test{Skill: enum.Hearing}, -1},
		{se.Test{Skill: enum.Smell}, -1},
		{se.Test{Skill: enum.Tact, Face: se.FacePreemption}, -1},
		{se.Test{Skill: enum.Tact, Face: se.FaceBalance}, -1},
		{se.Test{Skill: enum.Tact, Face: se.FaceTouch}, 0},
		{se.Test{Skill: enum.Tact}, 0},
		{se.Test{Skill: enum.Taste}, 0},
		{se.Test{Attribute: enum.Sense}, 0},
		{se.Test{Skill: enum.Vision, Reaction: se.ReactionEscape}, -1},
	} {
		t.Run(string(tc.test.Skill)+string(tc.test.Face)+string(tc.test.Attribute)+string(tc.test.Reaction), func(t *testing.T) {
			got := se.RollEffectOf([]se.Effect{guard}, tc.test)
			if got.Bias != tc.bias || (tc.bias != 0) != slices.Contains(got.Kinds, se.KindOpenGuard) {
				t.Errorf("%+v got %+v, want bias %d", tc.test, got, tc.bias)
			}
		})
	}
	got := se.RollEffectOf([]se.Effect{guard, sense(se.SenseHearing, se.SenseImpaired, 2, 3)}, se.Test{Skill: enum.Hearing})
	if got.Bias != -3 || got.Penalty != -3 {
		t.Fatalf("stacked effects = %+v", got)
	}
	got = se.RollEffectOf([]se.Effect{guard, sense(se.SenseHearing, se.SenseNullified, 0, 0)}, se.Test{Skill: enum.Hearing})
	if !got.AutoFail || !slices.Equal(got.AutoFailKinds, []se.Kind{se.KindSense}) {
		t.Fatalf("auto failure = %+v", got)
	}
}
