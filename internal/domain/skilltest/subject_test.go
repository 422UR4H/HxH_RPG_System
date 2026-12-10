package skilltest_test

import (
	"errors"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestParseSubject(t *testing.T) {
	tests := []struct {
		name                   string
		skill, attribute, face string
		want                   skilltest.Subject
		wantErr                bool
	}{
		{"skill", "Stealth", "", "", skilltest.Subject{Skill: enum.Stealth}, false},
		{"attribute", "", "Strength", "", skilltest.Subject{Attribute: enum.Strength}, false},
		{"both", "Stealth", "Strength", "", skilltest.Subject{}, true},
		{"none", "", "", "", skilltest.Subject{}, true},
		{"face outside tact", "Stealth", "", "touch", skilltest.Subject{}, true},
		{"face on an attribute", "", "Strength", "touch", skilltest.Subject{}, true},
		{"unknown face", "Tact", "", "elbow", skilltest.Subject{}, true},
		{"unknown skill", "Juggling", "", "", skilltest.Subject{}, true},
		{"unknown attribute", "", "Luck", "", skilltest.Subject{}, true},
		{"tact without face", "Tact", "", "", skilltest.Subject{Skill: enum.Tact}, false},
		{"tact balance", "Tact", "", "balance", skilltest.Subject{Skill: enum.Tact, Face: statuseffect.FaceBalance}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := skilltest.ParseSubject(tt.skill, tt.attribute, tt.face)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if !errors.Is(err, skilltest.ErrInvalidSubject) {
					t.Errorf("err = %v, want it to wrap ErrInvalidSubject", err)
				}
				return
			}
			if got.Skill != tt.want.Skill || got.Attribute != tt.want.Attribute || got.Face != tt.want.Face {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestSubjectNameAndStatusTest(t *testing.T) {
	skill := skilltest.Subject{Skill: enum.Tact, Face: statuseffect.FaceBalance}
	if skill.Name() != "Tact" {
		t.Errorf("Name = %q, want Tact", skill.Name())
	}
	if got := skill.StatusTest(); got.Skill != enum.Tact || got.Face != statuseffect.FaceBalance || got.Attribute != "" {
		t.Errorf("StatusTest = %+v", got)
	}
	attr := skilltest.Subject{Attribute: enum.Creativity}
	if attr.Name() != "Creativity" {
		t.Errorf("Name = %q, want Creativity", attr.Name())
	}
	if got := attr.StatusTest(); got.Attribute != enum.Creativity || got.Skill != "" {
		t.Errorf("StatusTest = %+v", got)
	}
}

func TestParseDisplayMode(t *testing.T) {
	tests := []struct {
		in      string
		want    skilltest.DisplayMode
		wantErr bool
	}{
		{"", skilltest.DisplayAfterRoll, false},
		{"explicit", skilltest.DisplayExplicit, false},
		{"afterRoll", skilltest.DisplayAfterRoll, false},
		{"hidden", skilltest.DisplayHidden, false},
		{"secret", skilltest.DisplaySecret, false},
		{"loud", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := skilltest.ParseDisplayMode(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr && !errors.Is(err, skilltest.ErrInvalidDisplayMode) {
				t.Errorf("err = %v, want ErrInvalidDisplayMode", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
