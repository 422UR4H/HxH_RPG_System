package skilltest_test

import (
	"slices"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestPublicByDefault(t *testing.T) {
	skill := func(s enum.SkillName) skilltest.Subject { return skilltest.Subject{Skill: s} }
	attr := func(a enum.AttributeName) skilltest.Subject { return skilltest.Subject{Attribute: a} }
	tact := func(f se.TouchFace) skilltest.Subject { return skilltest.Subject{Skill: enum.Tact, Face: f} }
	tests := []struct {
		name    string
		subject skilltest.Subject
		failure []se.Kind
		want    bool
	}{
		{"vision", skill(enum.Vision), nil, false},
		{"hearing", skill(enum.Hearing), nil, false},
		{"smell", skill(enum.Smell), nil, false},
		{"taste", skill(enum.Taste), nil, false},
		{"tact touch", tact(se.FaceTouch), nil, false},
		{"tact without face reads as touch", tact(""), nil, false},
		{"tact preemption", tact(se.FacePreemption), nil, false},
		{"tact balance", tact(se.FaceBalance), nil, true},
		{"self knowledge", skill(enum.SelfKnowledge), nil, false},
		{"resilience", attr(enum.Resilience), nil, false},
		{"adaptability", attr(enum.Adaptability), nil, false},
		{"judgment", attr(enum.Judgment), nil, false},
		{"creativity", attr(enum.Creativity), nil, false},
		{"stealth", skill(enum.Stealth), nil, true},
		{"feint", skill(enum.Feint), nil, true},
		{"acrobatics", skill(enum.Acrobatics), nil, true},
		{"strength attribute", attr(enum.Strength), nil, true},
		{"conscience", attr(enum.Conscience), nil, true},
		{"acrobatics failing into a hidden status", skill(enum.Acrobatics), []se.Kind{se.KindPoisoned}, false},
		{"acrobatics failing into a public status", skill(enum.Acrobatics), []se.Kind{se.KindProne}, true},
		{"one hidden status among public ones", skill(enum.Acrobatics), []se.Kind{se.KindProne, se.KindPoisoned}, false},
		{"balance failing into a hidden status", tact(se.FaceBalance), []se.Kind{se.KindWeakened}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := skilltest.PublicByDefault(tt.subject, tt.failure); got != tt.want {
				t.Errorf("PublicByDefault = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrivateByDefaultMatchesPublicByDefault(t *testing.T) {
	p := skilltest.PrivateByDefault()
	for _, s := range p.Skills {
		if skilltest.PublicByDefault(skilltest.Subject{Skill: s}, nil) && s != enum.Tact {
			t.Errorf("skill %s is listed as private but is public", s)
		}
	}
	for _, a := range p.Attributes {
		if skilltest.PublicByDefault(skilltest.Subject{Attribute: a}, nil) {
			t.Errorf("attribute %s is listed as private but is public", a)
		}
	}
	for _, f := range p.TactFaces {
		if skilltest.PublicByDefault(skilltest.Subject{Skill: enum.Tact, Face: f}, nil) {
			t.Errorf("tact face %s is listed as private but is public", f)
		}
	}
	for _, want := range []enum.SkillName{enum.Vision, enum.Hearing, enum.Smell, enum.Taste, enum.SelfKnowledge} {
		if !slices.Contains(p.Skills, want) {
			t.Errorf("skill %s missing from the private list", want)
		}
	}
	if slices.Contains(p.TactFaces, se.FaceBalance) || !slices.Contains(p.TactFaces, se.FaceTouch) ||
		!slices.Contains(p.TactFaces, se.FacePreemption) {
		t.Errorf("tact faces = %v, want touch and preemption", p.TactFaces)
	}
	if len(p.Attributes) != 4 {
		t.Errorf("attributes = %v, want the four mentals", p.Attributes)
	}
}
