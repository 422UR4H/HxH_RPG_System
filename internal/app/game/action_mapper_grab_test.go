package game

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
)

func TestGrabMapping(t *testing.T) {
	for mode, want := range map[string]string{"simple": "Quickness", "targeted": "Accuracy"} {
		p := ActionPayload{TargetID: []uuid.UUID{uuid.New()}}
		if err := json.Unmarshal([]byte(`{"attack":{"grab":"`+mode+`","hit":{"skillName":"Sneak"}}}`), &p); err != nil {
			t.Fatal(err)
		}
		a, err := buildAction(uuid.New(), p)
		if err != nil || a.Attack.Hit.SkillName != want {
			t.Fatalf("%s: got %v, err %v", mode, a, err)
		}
	}
}

func TestGrabRefusesIncompatibleFields(t *testing.T) {
	weapon := "Sword"
	for _, atk := range []AttackPayload{
		{Grab: "other"},
		{Grab: "simple", Weapon: &weapon},
		{Grab: "targeted", Charge: &RollCheckPayload{}},
		{Grab: "simple", Spread: "simultaneous"},
	} {
		if _, err := buildAction(uuid.New(), ActionPayload{TargetID: []uuid.UUID{uuid.New()}, Attack: &atk}); err == nil {
			t.Errorf("accepted %+v", atk)
		}
	}
}

func TestGrabEditFields(t *testing.T) {
	var p EditActionPayload
	if err := json.Unmarshal([]byte(`{"hitSkill":"Sneak","vetoRestraint":false}`), &p); err != nil {
		t.Fatal(err)
	}
	ma, err := buildEditAction(p)
	if err != nil || ma.HitSkill == nil || *ma.HitSkill != "Sneak" || ma.VetoRestraint == nil || *ma.VetoRestraint {
		t.Fatalf("edit %v, error %v", ma, err)
	}
}
