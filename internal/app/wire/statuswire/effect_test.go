package statuswire_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/statuswire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func TestFrom(t *testing.T) {
	ctrl := uuid.MustParse("00000000-0000-0000-0000-0000000000cc")
	cases := []struct {
		name   string
		effect statuseffect.Effect
		params string // JSON esperado de params
	}{
		{"paralyzed", statuseffect.Effect{Kind: statuseffect.KindParalyzed, Params: statuseffect.Params{
			Domains: []statuseffect.Domain{statuseffect.DomainAttack, statuseffect.DomainDodge}, Points: 3}},
			`{"domains":["attack","dodge"],"points":3}`},
		{"paralyzed without points omits the key", statuseffect.Effect{Kind: statuseffect.KindParalyzed, Params: statuseffect.Params{
			Domains: []statuseffect.Domain{statuseffect.DomainAttack}}},
			`{"domains":["attack"]}`},
		{"stunned without points omits the key", statuseffect.Effect{Kind: statuseffect.KindStunned}, `{}`},
		{"stupefied", statuseffect.Effect{Kind: statuseffect.KindStupefied, Params: statuseffect.Params{Points: 2}},
			`{"points":2}`},
		{"stunned", statuseffect.Effect{Kind: statuseffect.KindStunned, Params: statuseffect.Params{Points: 4}},
			`{"points":4}`},
		{"unconscious", statuseffect.Effect{Kind: statuseffect.KindUnconscious}, `{}`},
		{"restrained by a thing without a difficulty", statuseffect.Effect{Kind: statuseffect.KindRestrained,
			Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayAfterRoll}},
			`{"by":"thing","difficultyDisplayMode":"afterRoll"}`},
		{"restrained by a thing with a rolled difficulty", statuseffect.Effect{Kind: statuseffect.KindRestrained,
			Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayHidden,
				Difficulty: &statuseffect.Difficulty{Value: 17, Dice: []int{10, 10}, Rolled: []int{9, 8}}}},
			`{"by":"thing","difficulty":{"value":17,"dice":[10,10],"rolled":[9,8]},"difficultyDisplayMode":"hidden"}`},
		{"restrained by a thing with a number difficulty", statuseffect.Effect{Kind: statuseffect.KindRestrained,
			Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintThing, DisplayMode: statuseffect.DisplayExplicit,
				Difficulty: &statuseffect.Difficulty{Value: 0}}},
			`{"by":"thing","difficulty":{"value":0},"difficultyDisplayMode":"explicit"}`},
		{"restrained by a character", statuseffect.Effect{Kind: statuseffect.KindRestrained,
			Params: statuseffect.Params{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &ctrl}},
			`{"by":"character","holderId":"00000000-0000-0000-0000-0000000000cc"}`},
		{"injured", statuseffect.Effect{Kind: statuseffect.KindInjured, Params: statuseffect.Params{
			Injuries: map[statuseffect.Domain]statuseffect.InjuryLevel{statuseffect.DomainMovement: statuseffect.InjuryDisabled}}},
			`{"injuries":{"movement":"disabled"},"injuryLevels":{"movement":1}}`},
		{"slowed", statuseffect.Effect{Kind: statuseffect.KindSlowed, Params: statuseffect.Params{Disadvantage: 2}},
			`{"disadvantage":2}`},
		{"sense impaired", statuseffect.Effect{Kind: statuseffect.KindSense, Sense: statuseffect.SenseVision,
			Params: statuseffect.Params{Level: statuseffect.SenseImpaired, Disadvantage: 1}},
			`{"level":"impaired","penalty":0,"disadvantage":1,"exit":"cause"}`},
		{"sense nullified drops disadvantage and penalty", statuseffect.Effect{Kind: statuseffect.KindSense,
			Sense: statuseffect.SenseHearing, Params: statuseffect.Params{Level: statuseffect.SenseNullified, Disadvantage: 1}},
			`{"level":"nullified","exit":"cause"}`},
		{"tact carries faces", statuseffect.Effect{Kind: statuseffect.KindSense, Sense: statuseffect.SenseTact,
			Params: statuseffect.Params{Level: statuseffect.SenseNullified, Faces: []statuseffect.TouchFace{statuseffect.FaceBalance}}},
			`{"level":"nullified","faces":["balance"],"exit":"cause"}`},
		{"weakened", statuseffect.Effect{Kind: statuseffect.KindWeakened, Aptitude: statuseffect.AptitudeMental,
			Params: statuseffect.Params{Penalty: 1}},
			`{"penalty":1,"disadvantage":0,"exit":"cause"}`},
		{"bleeding", statuseffect.Effect{Kind: statuseffect.KindBleeding, Params: statuseffect.Params{Intensity: 1}},
			`{"intensity":1,"reserve":0}`},
		{"burning", statuseffect.Effect{Kind: statuseffect.KindBurning, Params: statuseffect.Params{Intensity: 2}},
			`{"intensity":2,"reserve":0}`},
		{"freezing", statuseffect.Effect{Kind: statuseffect.KindFreezing, Params: statuseffect.Params{Intensity: 1, Cold: statuseffect.ColdState{Mode: "cold", Elapsed: 29}}},
			`{"intensity":1,"cold":{"mode":"cold","bar":0,"step":0,"elapsed":29,"descents":0,"unconsciousRises":0}}`},
		{"poisoned", statuseffect.Effect{Kind: statuseffect.KindPoisoned, Params: statuseffect.Params{Intensity: 3}},
			`{"intensity":3,"reserve":0}`},
		{"asphyxiating", statuseffect.Effect{Kind: statuseffect.KindAsphyxiating}, `{}`},
		{"prone", statuseffect.Effect{Kind: statuseffect.KindProne}, `{}`},
		{"airborne", statuseffect.Effect{Kind: statuseffect.KindAirborne}, `{}`},
		{"openGuard", statuseffect.Effect{Kind: statuseffect.KindOpenGuard}, `{}`},
		{"compelled", statuseffect.Effect{Kind: statuseffect.KindCompelled, Params: statuseffect.Params{
			Conduct: "fugir", Irresistible: true}},
			`{"conduct":"fugir","irresistible":true}`},
		{"controlled", statuseffect.Effect{Kind: statuseffect.KindControlled, Params: statuseffect.Params{ControllerID: &ctrl}},
			`{"controllerId":"00000000-0000-0000-0000-0000000000cc"}`},
		{"hidden", statuseffect.Effect{Kind: statuseffect.KindHidden}, `{}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := json.Marshal(statuswire.From(c.effect).Params)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.params {
				t.Fatalf("params = %s, want %s", got, c.params)
			}
		})
	}

	t.Run("identity fields and no visibility", func(t *testing.T) {
		id := uuid.New()
		at := time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
		e := statuseffect.Effect{ID: id, Kind: statuseffect.KindSense, Sense: statuseffect.SenseSmell,
			Alias: "nariz", AppliedAt: at, Audience: &statuseffect.Audience{Everyone: true},
			Params: statuseffect.Params{Level: statuseffect.SenseNullified}}
		w := statuswire.From(e)
		if w.ID != id || w.Kind != "sense" || w.Sense != "smell" || w.Alias != "nariz" || !w.AppliedAt.Equal(at) {
			t.Fatalf("wire = %+v", w)
		}
		if w.Visibility != nil || w.Public != nil {
			t.Fatalf("From must not fill visibility/public: %+v", w)
		}
	})
}

func TestVisibilityOf(t *testing.T) {
	p := uuid.New()
	cases := []struct {
		name string
		in   *statuseffect.Audience
		want string
	}{
		{"default", nil, `{"mode":"default"}`},
		{"public", &statuseffect.Audience{Everyone: true}, `{"mode":"public"}`},
		{"owner", &statuseffect.Audience{Owner: true}, `{"mode":"owner"}`},
		{"master only", &statuseffect.Audience{Players: []uuid.UUID{}}, `{"mode":"players"}`},
		{"players", &statuseffect.Audience{Players: []uuid.UUID{p}}, `{"mode":"players","playerIds":["` + p.String() + `"]}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := json.Marshal(statuswire.VisibilityOf(c.in))
			if string(got) != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
		})
	}
}

// TestForPlayer: o corte do jogador é um só, para a sala e para o histórico. A CD do Preso só sai
// no modo explicit, e só o número; dice, rolled e o modo nunca; quem segura e quem controla
// Escondidos para ele não saem.
func TestForPlayer(t *testing.T) {
	holder := uuid.New()
	thing := func(mode statuseffect.DifficultyDisplay) statuseffect.Effect {
		return statuseffect.Effect{Kind: statuseffect.KindRestrained, Params: statuseffect.Params{
			RestrainedBy: statuseffect.RestraintThing, DisplayMode: mode,
			Difficulty: &statuseffect.Difficulty{Value: 17, Dice: []int{10, 10}, Rolled: []int{9, 8}}}}
	}
	byChar := statuseffect.Effect{Kind: statuseffect.KindRestrained, Params: statuseffect.Params{
		RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder}}
	ctrl := statuseffect.Effect{Kind: statuseffect.KindControlled, Params: statuseffect.Params{ControllerID: &holder}}
	hidden := func(id uuid.UUID) bool { return id == holder }
	cases := []struct {
		name   string
		effect statuseffect.Effect
		hidden func(uuid.UUID) bool
		params string
	}{
		{"explicit keeps only the value", thing(statuseffect.DisplayExplicit), nil, `{"by":"thing","difficulty":{"value":17}}`},
		{"afterRoll drops the difficulty", thing(statuseffect.DisplayAfterRoll), nil, `{"by":"thing"}`},
		{"hidden drops the difficulty", thing(statuseffect.DisplayHidden), nil, `{"by":"thing"}`},
		{"perceived holder stays", byChar, nil, `{"by":"character","holderId":"` + holder.String() + `"}`},
		{"hidden holder is cut", byChar, hidden, `{"by":"character"}`},
		{"hidden controller is cut", ctrl, hidden, `{}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := statuswire.From(c.effect)
			// O aviso "Soltar" é só do mestre: o corte do jogador sempre o tira.
			w.ReleaseSuggested = []string{"stunned"}
			statuswire.ForPlayer(&w, c.hidden)
			if w.ReleaseSuggested != nil {
				t.Fatalf("releaseSuggested = %v, want cut", w.ReleaseSuggested)
			}
			got, _ := json.Marshal(w.Params)
			if string(got) != c.params {
				t.Fatalf("params = %s, want %s", got, c.params)
			}
		})
	}
}

func TestFreezingReadOnlyCounters(t *testing.T) {
	var params statuswire.Params
	if err := json.Unmarshal([]byte(`{"cold":{"mode":"treated","bar":5,"step":2,"elapsed":119,"descents":4,"unconsciousRises":29}}`), &params); err != nil {
		t.Fatal(err)
	}
	cold := statuswire.ColdIn(params.Cold)
	if cold == nil || *cold != (statuseffect.ColdState{Mode: "treated", Bar: 5, Step: 2}) {
		t.Fatal(cold)
	}
}

func TestFreezingLegacyHistory(t *testing.T) {
	got, err := json.Marshal(statuswire.From(statuseffect.Effect{Kind: statuseffect.KindFreezing, Params: statuseffect.Params{Intensity: 10}}).Params)
	if err != nil || string(got) != `{"intensity":10}` {
		t.Fatal(string(got), err)
	}
}
