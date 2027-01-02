package matchsession_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

var skillTestNow = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

// skillTestFixture é uma mesa com três PJs (de três jogadores) e um NPC do mestre.
type skillTestFixture struct {
	s       *matchsession.MatchSession
	master  uuid.UUID
	players []uuid.UUID
	chars   []uuid.UUID
	npc     uuid.UUID
	sheets  map[uuid.UUID]*csSheet.CharacterSheet
}

// newSkillTestFixture monta a mesa com os dados roteirizados: cada face sai na ordem e a última
// se repete. Sem faces, todo dado cai 5.
func newSkillTestFixture(t *testing.T, faces ...int) *skillTestFixture {
	t.Helper()
	matchUUID, master := uuid.New(), uuid.New()
	f := &skillTestFixture{master: master, sheets: map[uuid.UUID]*csSheet.CharacterSheet{}}
	var parts []*match.Participant
	for i := 0; i < 3; i++ {
		pl := uuid.New()
		p := makeParticipant(matchUUID, &pl)
		f.players = append(f.players, pl)
		f.chars = append(f.chars, p.Sheet.UUID)
		f.sheets[p.Sheet.UUID] = buildPlainSheet(t)
		parts = append(parts, p)
	}
	npc := makeNPCParticipant(matchUUID, &master)
	f.npc = npc.Sheet.UUID
	f.sheets[f.npc] = buildPlainSheet(t)
	parts = append(parts, npc)
	f.s = matchsession.NewMatchSession(matchUUID, f.sheets, parts)
	if len(faces) == 0 {
		faces = []int{5}
	}
	f.s.SetRollSource(&scriptedFaces{faces: faces})
	return f
}

func (f *skillTestFixture) raise(t *testing.T, char uuid.UUID, skill enum.SkillName) int {
	t.Helper()
	cs := f.sheets[char]
	if err := cs.IncreaseExpForSkill(experience.NewUpgradeCascade(500), skill); err != nil {
		t.Fatalf("IncreaseExpForSkill(%s): %v", skill, err)
	}
	v, err := cs.GetValueForTestOfSkill(skill)
	if err != nil || v == 0 {
		t.Fatalf("%s value = %d, %v: the fixture did not raise it", skill, v, err)
	}
	return v
}

func (f *skillTestFixture) request(t *testing.T, req matchsession.SkillTestRequest) (*skilltest.Batch, []*skilltest.Check) {
	t.Helper()
	b, resolved, err := f.s.RequestSkillTests(f.master, req, skillTestNow)
	if err != nil {
		t.Fatalf("RequestSkillTests: %v", err)
	}
	return b, resolved
}

func cdOf(v int) *skilltest.Difficulty { return &skilltest.Difficulty{Value: v} }
func intPtr(v int) *int                { return &v }
func boolPtr(v bool) *bool             { return &v }

func skillSubject(s enum.SkillName) skilltest.Subject { return skilltest.Subject{Skill: s} }

func (f *skillTestFixture) simpleRequest(subject skilltest.Subject, chars ...int) matchsession.SkillTestRequest {
	req := matchsession.SkillTestRequest{
		Subject: subject, Display: skilltest.DisplayAfterRoll,
		Shared: matchsession.SkillTestSpec{Difficulty: cdOf(15)},
	}
	for _, i := range chars {
		req.Characters = append(req.Characters, matchsession.SkillTestCharacter{CharacterID: f.chars[i]})
	}
	return req
}

func TestRequestSkillTests_SharedAndOverride(t *testing.T) {
	f := newSkillTestFixture(t)
	req := f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1, 2)
	req.Characters[1].Override = matchsession.SkillTestSpec{Difficulty: cdOf(20), Bias: intPtr(1), Modifier: intPtr(-2)}
	req.Shared.Modifier = intPtr(3)

	b, resolved := f.request(t, req)

	if b.Version != 1 || len(b.Checks) != 3 || len(resolved) != 0 {
		t.Fatalf("version %d, %d checks, %d resolved; want 1, 3, 0", b.Version, len(b.Checks), len(resolved))
	}
	wantCD := []int{15, 20, 15}
	for i, c := range b.Checks {
		if c.State != skilltest.StateAwaiting || c.Producer != "" || !c.Attempts.IsEmpty() || c.Outcome != nil {
			t.Errorf("check %d = %+v, want awaiting with no producer and no dice", i, c)
		}
		if c.Difficulty.Value != wantCD[i] || c.CharacterID != f.chars[i] {
			t.Errorf("check %d: cd %d for %s, want %d for %s", i, c.Difficulty.Value, c.CharacterID, wantCD[i], f.chars[i])
		}
		if c.Origin.Kind != skilltest.OriginRequest || c.Origin.BatchID != b.ID {
			t.Errorf("check %d origin = %+v", i, c.Origin)
		}
	}
	// O ajuste de um personagem troca o campo inteiro: o viés dele vem do ajuste, o modificador
	// também (o do lote vale só para quem não o trocou).
	if got := b.Checks[1].Condition; got.Bias != 1 || got.Modifier != -2 {
		t.Errorf("override condition = %+v, want bias 1 modifier -2", got)
	}
	if got := b.Checks[0].Condition; got.Bias != 0 || got.Modifier != 3 {
		t.Errorf("shared condition = %+v, want modifier 3", got)
	}
	if got := f.s.SkillTestBatches(); len(got) != 1 || got[0].ID != b.ID {
		t.Errorf("SkillTestBatches = %v, want the new batch", got)
	}
	if b.MasterID != f.master || b.Display != skilltest.DisplayAfterRoll || b.CreatedAt != skillTestNow {
		t.Errorf("batch = %+v", b)
	}
}

func TestRequestSkillTests_RolledDifficultyOnce(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6, 2, 3)
	req := f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1, 2)
	req.Shared.Difficulty = &skilltest.Difficulty{Dice: []enum.DieSides{enum.D10, enum.D10}}
	req.Characters[2].Override = matchsession.SkillTestSpec{
		Difficulty: &skilltest.Difficulty{Dice: []enum.DieSides{enum.D6, enum.D6}},
	}

	b, _ := f.request(t, req)

	for i, want := range []struct {
		value  int
		rolled []int
	}{{10, []int{4, 6}}, {10, []int{4, 6}}, {5, []int{2, 3}}} {
		d := b.Checks[i].Difficulty
		if d.Value != want.value || !slices.Equal(d.Rolled, want.rolled) || len(d.Dice) != 2 {
			t.Errorf("check %d difficulty = %+v, want value %d rolled %v", i, d, want.value, want.rolled)
		}
	}
}

func TestRequestSkillTests_DamageDiceOnce(t *testing.T) {
	f := newSkillTestFixture(t, 3, 5)
	req := f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1)
	req.Shared.Failure = &skilltest.Failure{Damage: &skilltest.Damage{
		Fixed: 2, Dice: []enum.DieSides{enum.D6, enum.D6}, Defendable: true,
	}}

	b, _ := f.request(t, req)

	for i, c := range b.Checks {
		d := c.Failure.Damage
		if d == nil || !slices.Equal(d.Rolled, []int{3, 5}) || d.Raw() != 10 {
			t.Fatalf("check %d damage = %+v, want rolled [3 5], raw 10", i, d)
		}
	}
	// Cada teste tem a sua cópia: mexer num não mexe no outro.
	b.Checks[0].Failure.Damage.Rolled[0] = 99
	if b.Checks[1].Failure.Damage.Rolled[0] != 3 {
		t.Error("the checks share the damage dice slice")
	}
}

func TestRequestSkillTests_NPCRollsAtOnce(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6)
	req := f.simpleRequest(skillSubject(enum.Acrobatics), 0)
	req.Characters = append(req.Characters, matchsession.SkillTestCharacter{CharacterID: f.npc})

	b, resolved := f.request(t, req)

	pc, npc := b.Checks[0], b.Checks[1]
	if pc.State != skilltest.StateAwaiting {
		t.Errorf("PC state = %s, want awaiting", pc.State)
	}
	if npc.State != skilltest.StateRolled || npc.Producer != skilltest.ProducerSystem || npc.Outcome == nil {
		t.Fatalf("NPC check = %+v, want rolled by the system", npc)
	}
	if npc.ResolvedAt == nil || !npc.ResolvedAt.Equal(skillTestNow) {
		t.Errorf("ResolvedAt = %v, want now", npc.ResolvedAt)
	}
	if !slices.Equal(npc.Outcome.Dice, []int{4, 6}) {
		t.Errorf("NPC dice = %v, want [4 6]", npc.Outcome.Dice)
	}
	if len(resolved) != 1 || resolved[0] != npc {
		t.Errorf("resolved = %v, want only the NPC check", resolved)
	}
}

func TestRequestSkillTests_SecretRollsPlayerCharacterAtOnce(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6)
	req := f.simpleRequest(skillSubject(enum.Acrobatics), 0)
	req.Display = skilltest.DisplaySecret

	b, resolved := f.request(t, req)

	c := b.Checks[0]
	if c.State != skilltest.StateRolled || c.Producer != skilltest.ProducerSystem || c.Outcome == nil {
		t.Fatalf("secret PC check = %+v, want rolled by the system", c)
	}
	if !slices.Equal(c.Outcome.Dice, []int{4, 6}) {
		t.Errorf("dice = %v, want [4 6]", c.Outcome.Dice)
	}
	if len(resolved) != 1 || resolved[0] != c {
		t.Errorf("resolved = %v, want the secret PC check", resolved)
	}

	t.Run("a non-secret mode still waits for the player", func(t *testing.T) {
		b, resolved := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0))
		if b.Checks[0].State != skilltest.StateAwaiting || len(resolved) != 0 {
			t.Errorf("state = %s with %d resolved, want awaiting", b.Checks[0].State, len(resolved))
		}
	})

	t.Run("the passive flag the master set stays passive", func(t *testing.T) {
		src := &countingSource{face: 5}
		f.s.SetRollSource(src)
		req := f.simpleRequest(skillSubject(enum.Acrobatics), 0)
		req.Display, req.Passive = skilltest.DisplaySecret, true
		b, _ := f.request(t, req)
		if !b.Passive || src.rolls != 0 || !b.Checks[0].Attempts.IsEmpty() {
			t.Errorf("passive %v with %d dice, want a passive test with none", b.Passive, src.rolls)
		}
	})
}

func TestRequestSkillTests_PassiveResolvesWithoutDice(t *testing.T) {
	f := newSkillTestFixture(t)
	value := f.raise(t, f.chars[0], enum.Vision)
	src := &countingSource{face: 5}
	f.s.SetRollSource(src)
	req := f.simpleRequest(skillSubject(enum.Vision), 0)
	req.Passive = true

	b, resolved := f.request(t, req)

	c := b.Checks[0]
	if c.State != skilltest.StateRolled || c.Producer != skilltest.ProducerSystem || len(resolved) != 1 {
		t.Fatalf("check = %+v (%d resolved), want rolled by the system", c, len(resolved))
	}
	if c.Outcome.Total != value+11 || src.rolls != 0 || !c.Attempts.IsEmpty() {
		t.Errorf("total %d with %d dice, want %d with none", c.Outcome.Total, src.rolls, value+11)
	}

	t.Run("a bias rolls", func(t *testing.T) {
		src.rolls = 0
		req := f.simpleRequest(skillSubject(enum.Vision), 0)
		req.Passive = true
		req.Shared.Bias = intPtr(1)
		b, _ := f.request(t, req)
		if src.rolls == 0 || b.Checks[0].Attempts.IsEmpty() {
			t.Errorf("a passive test with advantage rolled %d dice, want some", src.rolls)
		}
	})
}

func TestRequestSkillTests_AutoFail(t *testing.T) {
	f := newSkillTestFixture(t)
	f.s.ReplaceStatusEffects(f.chars[0], []statuseffect.Effect{
		effectOf(f.chars[0], statuseffect.KindUnconscious, statuseffect.Params{}),
	})
	src := &countingSource{face: 5}
	f.s.SetRollSource(src)

	b, resolved := f.request(t, f.simpleRequest(skillSubject(enum.Vision), 0, 1))

	c := b.Checks[0]
	if c.State != skilltest.StateRolled || c.Outcome == nil || !c.Outcome.AutoFailed || c.Outcome.Total != 0 {
		t.Fatalf("check = %+v, want an auto-failed 0", c)
	}
	if !slices.Contains(c.AutoFailKinds, statuseffect.KindUnconscious) {
		t.Errorf("AutoFailKinds = %v, want unconscious", c.AutoFailKinds)
	}
	if c.Producer != skilltest.ProducerSystem || len(resolved) != 1 || resolved[0] != c || src.rolls != 0 {
		t.Errorf("producer %s, %d resolved, %d dice; want system, only it, none", c.Producer, len(resolved), src.rolls)
	}
	if b.Checks[1].State != skilltest.StateAwaiting {
		t.Errorf("the healthy character's check is %s, want awaiting", b.Checks[1].State)
	}
}

// AutoFailKinds nomeia só quem causou a falha automática, não os que apenas pesam no teste.
func TestRequestSkillTests_AutoFailKindsNamesOnlyTheCause(t *testing.T) {
	f := newSkillTestFixture(t)
	f.s.ReplaceStatusEffects(f.chars[0], []statuseffect.Effect{
		effectOf(f.chars[0], statuseffect.KindUnconscious, statuseffect.Params{}),
		{ID: uuid.New(), CharacterID: f.chars[0], Kind: statuseffect.KindSense, Sense: statuseffect.SenseVision,
			Params: statuseffect.Params{Level: statuseffect.SenseImpaired, Penalty: 2}},
	})

	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Vision), 0))

	c := b.Checks[0]
	if c.Outcome == nil || !c.Outcome.AutoFailed {
		t.Fatalf("check = %+v, want an auto-failed outcome", c)
	}
	if want := []statuseffect.Kind{statuseffect.KindUnconscious}; !slices.Equal(c.AutoFailKinds, want) {
		t.Errorf("AutoFailKinds = %v, want exactly %v", c.AutoFailKinds, want)
	}
}

func TestRequestSkillTests_PublicDefault(t *testing.T) {
	cases := []struct {
		name    string
		subject skilltest.Subject
		public  *bool
		want    bool
	}{
		{"vision is private", skillSubject(enum.Vision), nil, false},
		{"acrobatics is public", skillSubject(enum.Acrobatics), nil, true},
		{"explicit wins over the table", skillSubject(enum.Vision), boolPtr(true), true},
		{"explicit off wins too", skillSubject(enum.Acrobatics), boolPtr(false), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t)
			req := f.simpleRequest(tc.subject, 0)
			req.Public = tc.public
			if b, _ := f.request(t, req); b.Public != tc.want {
				t.Errorf("Public = %v, want %v", b.Public, tc.want)
			}
		})
	}
	t.Run("a hidden-by-default status makes it private", func(t *testing.T) {
		f := newSkillTestFixture(t)
		req := f.simpleRequest(skillSubject(enum.Acrobatics), 0)
		req.Shared.Failure = &skilltest.Failure{Statuses: []statuseffect.Draft{{Kind: statuseffect.KindHidden}}}
		if b, _ := f.request(t, req); b.Public {
			t.Error("Public = true with a hidden status on the failure, want false")
		}
	})
}

func TestRequestSkillTests_Refusals(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(f *skillTestFixture, r *matchsession.SkillTestRequest)
		want   error
		text   string
	}{
		{"no character", func(f *skillTestFixture, r *matchsession.SkillTestRequest) { r.Characters = nil },
			matchsession.ErrSkillTestInvalid, "Escolha ao menos um personagem."},
		{"unknown character", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Characters = append(r.Characters, matchsession.SkillTestCharacter{CharacterID: uuid.New()})
		}, matchsession.ErrCharSheetNotFound, ""},
		{"repeated character", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Characters = append(r.Characters, r.Characters[0])
		}, matchsession.ErrSkillTestInvalid, "Um personagem foi escolhido duas vezes."},
		{"no difficulty", func(f *skillTestFixture, r *matchsession.SkillTestRequest) { r.Shared.Difficulty = nil },
			matchsession.ErrSkillTestInvalid, "Escolha a CD do teste."},
		{"difficulty out of range", func(f *skillTestFixture, r *matchsession.SkillTestRequest) { r.Shared.Difficulty = cdOf(1000) },
			matchsession.ErrSkillTestInvalid, "A CD precisa ficar entre 0 e 999."},
		{"invalid die", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Shared.Difficulty = &skilltest.Difficulty{Dice: []enum.DieSides{enum.D100}}
		}, matchsession.ErrSkillTestInvalid, "Esse dado não existe."},
		{"too many dice", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Shared.Difficulty = &skilltest.Difficulty{Dice: slices.Repeat([]enum.DieSides{enum.D6}, 21)}
		}, matchsession.ErrSkillTestInvalid, "Escolha entre 1 e 20 dados."},
		{"negative damage", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Shared.Failure = &skilltest.Failure{Damage: &skilltest.Damage{Fixed: -1}}
		}, matchsession.ErrSkillTestInvalid, "O dano precisa ser 0 ou mais."},
		{"dead on the failure", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Shared.Failure = &skilltest.Failure{Statuses: []statuseffect.Draft{{Kind: statuseffect.KindDead}}}
		}, matchsession.ErrSkillTestInvalid, "O Morto entra só pela regra."},
		{"invalid status draft", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Characters[1].Override.Failure = &skilltest.Failure{Statuses: []statuseffect.Draft{{Kind: statuseffect.Kind("nope")}}}
		}, nil, ""},
		{"no subject", func(f *skillTestFixture, r *matchsession.SkillTestRequest) { r.Subject = skilltest.Subject{} },
			matchsession.ErrSkillTestInvalid, "Escolha a perícia ou o atributo."},
		{"override without a difficulty anywhere", func(f *skillTestFixture, r *matchsession.SkillTestRequest) {
			r.Shared.Difficulty = nil
			r.Characters[0].Override.Difficulty = cdOf(10)
		}, matchsession.ErrSkillTestInvalid, "Escolha a CD do teste."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t)
			src := &countingSource{face: 5}
			f.s.SetRollSource(src)
			req := f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1)
			req.Characters = append(req.Characters, matchsession.SkillTestCharacter{CharacterID: f.npc})
			// Dados rolados antes da recusa: nada pode ter caído.
			req.Characters[0].Override.Difficulty = &skilltest.Difficulty{Dice: []enum.DieSides{enum.D10}}
			tc.mutate(f, &req)

			b, resolved, err := f.s.RequestSkillTests(f.master, req, skillTestNow)

			if err == nil {
				t.Fatal("RequestSkillTests succeeded, want a refusal")
			}
			if b != nil || resolved != nil {
				t.Errorf("a refusal returned %v / %v", b, resolved)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want it to match %v", err, tc.want)
			}
			if tc.text != "" && err.Error() != tc.text {
				t.Errorf("message = %q, want %q", err.Error(), tc.text)
			}
			if src.rolls != 0 {
				t.Errorf("a refused request consumed %d dice", src.rolls)
			}
			if got := f.s.SkillTestBatches(); len(got) != 0 {
				t.Errorf("a refused request left %d batch(es)", len(got))
			}
		})
	}
}

func TestRequestSkillTests_RefusedWhenEnded(t *testing.T) {
	f := newSkillTestFixture(t)
	if _, err := f.s.EndMatchAt(skillTestNow, true, skillTestNow); err != nil {
		t.Fatalf("EndMatchAt: %v", err)
	}
	_, _, err := f.s.RequestSkillTests(f.master, f.simpleRequest(skillSubject(enum.Acrobatics), 0), skillTestNow)
	if !errors.Is(err, matchsession.ErrMatchEnded) {
		t.Errorf("err = %v, want ErrMatchEnded", err)
	}
}

func TestRollSkillTest(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6)
	value := f.raise(t, f.chars[0], enum.Acrobatics)
	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1))
	c := b.Checks[0]
	later := skillTestNow.Add(time.Minute)

	if _, _, err := f.s.RollSkillTest(f.players[1], c.ID, nil, later); !errors.Is(err, matchsession.ErrSkillTestNotYours) {
		t.Fatalf("another player's roll: err = %v, want ErrSkillTestNotYours", err)
	}
	if !c.Attempts.IsEmpty() || c.State != skilltest.StateAwaiting || b.Version != 1 {
		t.Fatal("a refused roll changed the check")
	}
	if _, _, err := f.s.RollSkillTest(f.master, c.ID, nil, later); !errors.Is(err, matchsession.ErrSkillTestNotYours) {
		t.Fatalf("the master rolling a PC's test: err = %v, want ErrSkillTestNotYours", err)
	}
	if _, _, err := f.s.RollSkillTest(f.players[0], uuid.New(), nil, later); !errors.Is(err, matchsession.ErrSkillTestNotFound) {
		t.Fatalf("unknown test: err = %v, want ErrSkillTestNotFound", err)
	}

	gotB, got, err := f.s.RollSkillTest(f.players[0], c.ID, nil, later)
	if err != nil {
		t.Fatalf("RollSkillTest: %v", err)
	}
	if gotB != b || got != c {
		t.Error("RollSkillTest returned another batch or check than the stored ones")
	}
	if c.Producer != skilltest.ProducerPlayer || c.State != skilltest.StateRolled || c.Outcome == nil {
		t.Fatalf("check = %+v, want rolled by the player", c)
	}
	if c.Outcome.Total != 10+value || !slices.Equal(c.Outcome.Dice, []int{4, 6}) {
		t.Errorf("total %d dice %v, want %d from [4 6] + skill %d", c.Outcome.Total, c.Outcome.Dice, 10+value, value)
	}
	if c.ResolvedAt == nil || !c.ResolvedAt.Equal(later) || b.Version != 2 {
		t.Errorf("ResolvedAt %v version %d, want %v and 2", c.ResolvedAt, b.Version, later)
	}

	before := slices.Clone(c.Attempts.Primary)
	if _, _, err := f.s.RollSkillTest(f.players[0], c.ID, nil, later); !errors.Is(err, matchsession.ErrSkillTestAlreadyRolled) {
		t.Fatalf("second roll: err = %v, want ErrSkillTestAlreadyRolled", err)
	}
	if !slices.Equal(c.Attempts.Primary, before) || b.Version != 2 {
		t.Error("a second roll changed the dice or the version")
	}

	if _, _, err := f.s.ConcludeSkillTestBatch(b.ID, false, later); err != nil {
		t.Fatalf("ConcludeSkillTestBatch: %v", err)
	}
	if _, _, err := f.s.RollSkillTest(f.players[1], b.Checks[1].ID, nil, later); !errors.Is(err, matchsession.ErrSkillTestConcluded) {
		t.Fatalf("roll after concluding: err = %v, want ErrSkillTestConcluded", err)
	}
}

func TestRollSkillTest_AttributeValue(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6)
	want, err := f.sheets[f.chars[0]].GetValueForTestOfAttribute(enum.Resilience)
	if err != nil {
		t.Fatalf("GetValueForTestOfAttribute: %v", err)
	}
	b, _ := f.request(t, f.simpleRequest(skilltest.Subject{Attribute: enum.Resilience}, 0))

	_, c, err := f.s.RollSkillTest(f.players[0], b.Checks[0].ID, nil, skillTestNow)
	if err != nil {
		t.Fatalf("RollSkillTest: %v", err)
	}
	if c.Outcome.Total != 10+want || c.Outcome.SkillValue != want {
		t.Errorf("total %d (value %d), want 10 + %d", c.Outcome.Total, c.Outcome.SkillValue, want)
	}
}

func TestRollSkillTest_SwapRequested(t *testing.T) {
	f := newSkillTestFixture(t, 4, 6)
	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0))
	c := b.Checks[0]
	swap := skillSubject(enum.Legerity)

	// Um assunto inválido na troca é recusado sem derrubar dados.
	if _, _, err := f.s.RollSkillTest(f.players[0], c.ID, &skilltest.Subject{}, skillTestNow); !errors.Is(err, matchsession.ErrSkillTestInvalid) {
		t.Fatalf("empty swap subject: err = %v, want ErrSkillTestInvalid", err)
	}
	if !c.Attempts.IsEmpty() {
		t.Fatal("a refused swap dropped dice")
	}

	_, got, err := f.s.RollSkillTest(f.players[0], c.ID, &swap, skillTestNow)
	if err != nil {
		t.Fatalf("RollSkillTest: %v", err)
	}
	if got.State != skilltest.StateSwapRequested || got.Outcome != nil || got.ResolvedAt != nil {
		t.Fatalf("check = %+v, want a pending swap with no outcome", got)
	}
	if !slices.Equal(got.Attempts.Primary, []int{4, 6}) || got.SwapTo == nil || *got.SwapTo != swap {
		t.Errorf("dice %v swapTo %v, want [4 6] and %v", got.Attempts.Primary, got.SwapTo, swap)
	}
	if got.Producer != skilltest.ProducerPlayer || got.Subject != skillSubject(enum.Acrobatics) {
		t.Errorf("producer %s subject %v, want the player and the original subject", got.Producer, got.Subject)
	}
	if _, _, err := f.s.RollSkillTest(f.players[0], c.ID, nil, skillTestNow); !errors.Is(err, matchsession.ErrSkillTestAlreadyRolled) {
		t.Errorf("rolling a pending swap again: err = %v, want ErrSkillTestAlreadyRolled", err)
	}
}

// swapped devolve um teste de PJ com troca pedida (dados 4 e 6, perícia original Acrobacia).
func swapped(t *testing.T, f *skillTestFixture, to enum.SkillName) (*skilltest.Batch, *skilltest.Check) {
	t.Helper()
	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1))
	swap := skillSubject(to)
	if _, _, err := f.s.RollSkillTest(f.players[0], b.Checks[0].ID, &swap, skillTestNow); err != nil {
		t.Fatalf("RollSkillTest: %v", err)
	}
	return b, b.Checks[0]
}

func TestDecideSkillTestSwap(t *testing.T) {
	t.Run("accept reads the requested skill with the same dice", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6)
		athletics := f.raise(t, f.chars[0], enum.Legerity)
		b, c := swapped(t, f, enum.Legerity)

		gb, got, err := f.s.DecideSkillTestSwap(c.ID, matchsession.SwapDecision{Kind: "accept"}, skillTestNow)
		if err != nil {
			t.Fatalf("DecideSkillTestSwap: %v", err)
		}
		if gb != b || got != c || got.State != skilltest.StateRolled || got.Subject != skillSubject(enum.Legerity) {
			t.Fatalf("check = %+v, want rolled on Legerity", got)
		}
		if !slices.Equal(got.Outcome.Dice, []int{4, 6}) || got.Outcome.Total != 10+athletics {
			t.Errorf("dice %v total %d, want [4 6] and %d", got.Outcome.Dice, got.Outcome.Total, 10+athletics)
		}
		if got.Producer != skilltest.ProducerPlayer || got.ResolvedAt == nil || b.Version != 3 {
			t.Errorf("producer %s version %d", got.Producer, b.Version)
		}
	})
	t.Run("deny keeps the original skill with the same dice", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6)
		acro := f.raise(t, f.chars[0], enum.Acrobatics)
		_, c := swapped(t, f, enum.Legerity)

		_, got, err := f.s.DecideSkillTestSwap(c.ID, matchsession.SwapDecision{Kind: "deny"}, skillTestNow)
		if err != nil {
			t.Fatalf("DecideSkillTestSwap: %v", err)
		}
		if got.Subject != skillSubject(enum.Acrobatics) || got.Outcome.Total != 10+acro {
			t.Errorf("subject %v total %d, want Acrobatics and %d", got.Subject, got.Outcome.Total, 10+acro)
		}
	})
	t.Run("replace reads a third skill", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6)
		force := f.raise(t, f.chars[0], enum.Force)
		_, c := swapped(t, f, enum.Legerity)
		third := skillSubject(enum.Force)

		_, got, err := f.s.DecideSkillTestSwap(c.ID, matchsession.SwapDecision{Kind: "replace", Subject: &third}, skillTestNow)
		if err != nil {
			t.Fatalf("DecideSkillTestSwap: %v", err)
		}
		if got.Subject != third || got.Outcome.Total != 10+force {
			t.Errorf("subject %v total %d, want Force and %d", got.Subject, got.Outcome.Total, 10+force)
		}
	})
	t.Run("a new difficulty and bias apply", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6, 9)
		_, c := swapped(t, f, enum.Legerity)

		_, got, err := f.s.DecideSkillTestSwap(c.ID, matchsession.SwapDecision{
			Kind: "accept", Difficulty: cdOf(30), Bias: intPtr(1),
		}, skillTestNow)
		if err != nil {
			t.Fatalf("DecideSkillTestSwap: %v", err)
		}
		if got.Difficulty.Value != 30 || got.Condition.Bias != 1 {
			t.Errorf("difficulty %d bias %d, want 30 and 1", got.Difficulty.Value, got.Condition.Bias)
		}
		// O dado que o viés pede cai uma vez e o par mantido é o dos maiores (9 e 6).
		if !slices.Equal(got.Attempts.Primary, []int{4, 6}) || !slices.Equal(got.Attempts.Extra, []int{9}) {
			t.Errorf("attempts = %+v, want primary [4 6] and extra [9]", got.Attempts)
		}
		if got.Outcome.Total != 15 {
			t.Errorf("total = %d, want 15 (the two highest of 4, 6, 9)", got.Outcome.Total)
		}
	})
	t.Run("a rolled difficulty rolls once", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6, 3, 3)
		_, c := swapped(t, f, enum.Legerity)

		_, got, err := f.s.DecideSkillTestSwap(c.ID, matchsession.SwapDecision{
			Kind: "accept", Difficulty: &skilltest.Difficulty{Dice: []enum.DieSides{enum.D6, enum.D6}},
		}, skillTestNow)
		if err != nil {
			t.Fatalf("DecideSkillTestSwap: %v", err)
		}
		if got.Difficulty.Value != 6 || !slices.Equal(got.Difficulty.Rolled, []int{3, 3}) {
			t.Errorf("difficulty = %+v, want 6 from [3 3]", got.Difficulty)
		}
	})
	t.Run("no pending swap", func(t *testing.T) {
		f := newSkillTestFixture(t)
		b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0))
		_, _, err := f.s.DecideSkillTestSwap(b.Checks[0].ID, matchsession.SwapDecision{Kind: "accept"}, skillTestNow)
		if !errors.Is(err, matchsession.ErrSkillTestNoSwap) {
			t.Errorf("err = %v, want ErrSkillTestNoSwap", err)
		}
		_, _, err = f.s.DecideSkillTestSwap(uuid.New(), matchsession.SwapDecision{Kind: "accept"}, skillTestNow)
		if !errors.Is(err, matchsession.ErrSkillTestNotFound) {
			t.Errorf("unknown test: err = %v, want ErrSkillTestNotFound", err)
		}
	})
	t.Run("an invalid decision changes nothing", func(t *testing.T) {
		f := newSkillTestFixture(t, 4, 6)
		b, c := swapped(t, f, enum.Legerity)
		version := b.Version
		for _, d := range []matchsession.SwapDecision{
			{Kind: "replace"},
			{Kind: "maybe"},
			{Kind: "accept", Difficulty: cdOf(5000)},
		} {
			if _, _, err := f.s.DecideSkillTestSwap(c.ID, d, skillTestNow); !errors.Is(err, matchsession.ErrSkillTestInvalid) {
				t.Errorf("decision %+v: err = %v, want ErrSkillTestInvalid", d, err)
			}
		}
		if c.State != skilltest.StateSwapRequested || b.Version != version {
			t.Error("an invalid decision changed the check")
		}
	})
}

func TestConcludeSkillTestBatch(t *testing.T) {
	setup := func(t *testing.T) (*skillTestFixture, *skilltest.Batch) {
		f := newSkillTestFixture(t, 4, 6)
		b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1, 2))
		swap := skillSubject(enum.Legerity)
		// O 0 pediu troca, o 1 e o 2 aguardam.
		if _, _, err := f.s.RollSkillTest(f.players[0], b.Checks[0].ID, &swap, skillTestNow); err != nil {
			t.Fatalf("RollSkillTest: %v", err)
		}
		return f, b
	}
	later := skillTestNow.Add(time.Hour)

	t.Run("roll the missing", func(t *testing.T) {
		f, b := setup(t)
		gb, resolved, err := f.s.ConcludeSkillTestBatch(b.ID, true, later)
		if err != nil {
			t.Fatalf("ConcludeSkillTestBatch: %v", err)
		}
		if gb != b || len(resolved) != 3 {
			t.Fatalf("%d resolved, want 3", len(resolved))
		}
		// Troca pendente = negar: a perícia original, com os dados que já caíram.
		if c := b.Checks[0]; c.State != skilltest.StateRolled || c.Subject != skillSubject(enum.Acrobatics) ||
			c.Producer != skilltest.ProducerPlayer || !slices.Equal(c.Outcome.Dice, []int{4, 6}) {
			t.Errorf("pending swap check = %+v, want denied with the player's dice", c)
		}
		for _, c := range b.Checks[1:] {
			if c.State != skilltest.StateRolled || c.Producer != skilltest.ProducerSystem || c.Outcome == nil {
				t.Errorf("missing check = %+v, want rolled by the system", c)
			}
		}
		if !b.Concluded() || !b.ConcludedAt.Equal(later) || b.RollMissing == nil || !*b.RollMissing || b.Version != 3 {
			t.Errorf("batch = %+v, want concluded with rollMissing true and version 3", b)
		}
		if got := f.s.SkillTestBatches(); len(got) != 0 {
			t.Errorf("SkillTestBatches = %d, want the concluded batch out of the open list", len(got))
		}
		if _, _, err := f.s.ConcludeSkillTestBatch(b.ID, true, later); !errors.Is(err, matchsession.ErrSkillTestConcluded) {
			t.Errorf("concluding twice: err = %v, want ErrSkillTestConcluded", err)
		}
	})
	t.Run("leave the missing", func(t *testing.T) {
		f, b := setup(t)
		_, resolved, err := f.s.ConcludeSkillTestBatch(b.ID, false, later)
		if err != nil {
			t.Fatalf("ConcludeSkillTestBatch: %v", err)
		}
		if len(resolved) != 3 || b.RollMissing == nil || *b.RollMissing {
			t.Fatalf("%d resolved, rollMissing %v", len(resolved), b.RollMissing)
		}
		if c := b.Checks[0]; c.State != skilltest.StateRolled || c.Subject != skillSubject(enum.Acrobatics) {
			t.Errorf("pending swap check = %+v, want denied in both cases", c)
		}
		for _, c := range b.Checks[1:] {
			if c.State != skilltest.StateNotRolled || c.Outcome != nil || !c.Attempts.IsEmpty() {
				t.Errorf("missing check = %+v, want not rolled with no dice", c)
			}
		}
	})
	t.Run("only what resolved in this call comes back", func(t *testing.T) {
		f, b := setup(t)
		if _, _, err := f.s.RollSkillTest(f.players[1], b.Checks[1].ID, nil, skillTestNow); err != nil {
			t.Fatalf("RollSkillTest: %v", err)
		}
		_, resolved, err := f.s.ConcludeSkillTestBatch(b.ID, false, later)
		if err != nil {
			t.Fatalf("ConcludeSkillTestBatch: %v", err)
		}
		for _, c := range resolved {
			if c == b.Checks[1] {
				t.Error("a check rolled before the conclusion came back as resolved now")
			}
		}
		if len(resolved) != 2 {
			t.Errorf("%d resolved, want 2", len(resolved))
		}
	})
	t.Run("unknown batch", func(t *testing.T) {
		f, _ := setup(t)
		if _, _, err := f.s.ConcludeSkillTestBatch(uuid.New(), true, later); !errors.Is(err, matchsession.ErrSkillTestNotFound) {
			t.Errorf("err = %v, want ErrSkillTestNotFound", err)
		}
	})
}

func TestConcludeSkillTestBatch_RemovedCharacter(t *testing.T) {
	f := newSkillTestFixture(t)
	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0, 1))
	src := &countingSource{face: 5}
	f.s.SetRollSource(src)
	// A ficha do primeiro saiu da sessão com o teste aberto.
	delete(f.sheets, f.chars[0])

	_, resolved, err := f.s.ConcludeSkillTestBatch(b.ID, true, skillTestNow)
	if err != nil {
		t.Fatalf("ConcludeSkillTestBatch: %v", err)
	}
	if c := b.Checks[0]; c.State != skilltest.StateNotRolled || c.Outcome != nil || !c.Attempts.IsEmpty() {
		t.Errorf("removed character's check = %+v, want not rolled, no dice", c)
	}
	if c := b.Checks[1]; c.State != skilltest.StateRolled || src.rolls == 0 {
		t.Errorf("the other check = %+v after %d dice, want it rolled", c, src.rolls)
	}
	if len(resolved) != 2 {
		t.Errorf("%d resolved, want 2", len(resolved))
	}
}

func TestConcludeSkillTestBatch_SwapRequestedOfRemovedCharacterHasNoProducer(t *testing.T) {
	f := newSkillTestFixture(t)
	b, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0))
	swap := skillSubject(enum.Legerity)
	if _, _, err := f.s.RollSkillTest(f.players[0], b.Checks[0].ID, &swap, skillTestNow); err != nil {
		t.Fatalf("RollSkillTest: %v", err)
	}
	// A ficha saiu da sessão com a troca ainda pendente.
	delete(f.sheets, f.chars[0])

	if _, _, err := f.s.ConcludeSkillTestBatch(b.ID, false, skillTestNow); err != nil {
		t.Fatalf("ConcludeSkillTestBatch: %v", err)
	}
	if c := b.Checks[0]; c.State != skilltest.StateNotRolled || c.Producer != "" {
		t.Errorf("check = %s/%q, want notRolled with no producer", c.State, c.Producer)
	}
}

func TestDamageFromSkillTest(t *testing.T) {
	f := newSkillTestFixture(t)
	defense := f.raise(t, f.chars[0], enum.Defense)
	hp := currentHP(t, f.sheets[f.chars[0]])

	res, dc, err := f.s.DamageFromSkillTest(f.chars[0], 20, true)
	if err != nil {
		t.Fatalf("DamageFromSkillTest: %v", err)
	}
	wantFinal := 20 - (defense + 11)
	if res.Raw != 20 || res.Defense != defense+11 || res.Final != wantFinal || res.NewHP != hp-wantFinal {
		t.Fatalf("result = %+v, want defense %d final %d hp %d", res, defense+11, wantFinal, hp-wantFinal)
	}
	if res.DefenseRoll != nil && len(res.DefenseRoll.Dice) != 0 {
		t.Errorf("a passive defense rolled %v", res.DefenseRoll.Dice)
	}
	if dc == nil || dc.CharacterID != f.chars[0] || dc.Delta != -wantFinal || dc.NewHP != hp-wantFinal {
		t.Errorf("damaged = %+v, want -%d", dc, wantFinal)
	}
	if got := currentHP(t, f.sheets[f.chars[0]]); got != hp-wantFinal {
		t.Errorf("HP = %d, want %d", got, hp-wantFinal)
	}

	t.Run("not defendable takes the raw damage", func(t *testing.T) {
		before := currentHP(t, f.sheets[f.chars[0]])
		res, _, err := f.s.DamageFromSkillTest(f.chars[0], 20, false)
		if err != nil {
			t.Fatalf("DamageFromSkillTest: %v", err)
		}
		if res.Final != 20 || res.Defense != 0 || res.DefenseRoll != nil || res.NewHP != before-20 {
			t.Errorf("result = %+v, want the full 20", res)
		}
	})
	t.Run("a defense above the damage takes nothing", func(t *testing.T) {
		before := currentHP(t, f.sheets[f.chars[0]])
		res, dc, err := f.s.DamageFromSkillTest(f.chars[0], 5, true)
		if err != nil {
			t.Fatalf("DamageFromSkillTest: %v", err)
		}
		if res.Final != 0 || res.NewHP != before || dc != nil || currentHP(t, f.sheets[f.chars[0]]) != before {
			t.Errorf("result = %+v damaged %v, want no change from %d", res, dc, before)
		}
	})
	t.Run("an open guard rolls the defense", func(t *testing.T) {
		g := newSkillTestFixture(t, 4, 6)
		value := g.raise(t, g.chars[0], enum.Defense)
		g.s.ReplaceStatusEffects(g.chars[0], []statuseffect.Effect{kindOnly(g.chars[0], statuseffect.KindOpenGuard)})

		res, _, err := g.s.DamageFromSkillTest(g.chars[0], 30, true)
		if err != nil {
			t.Fatalf("DamageFromSkillTest: %v", err)
		}
		if res.DefenseRoll == nil || !slices.Equal(res.DefenseRoll.Dice, []int{4, 6}) {
			t.Fatalf("defense roll = %+v, want the dice [4 6]", res.DefenseRoll)
		}
		if res.Defense != 10+value || res.Final != 30-(10+value) {
			t.Errorf("defense %d final %d, want %d and %d", res.Defense, res.Final, 10+value, 30-(10+value))
		}
	})
	t.Run("unknown character", func(t *testing.T) {
		if _, _, err := f.s.DamageFromSkillTest(uuid.New(), 5, true); !errors.Is(err, matchsession.ErrCharSheetNotFound) {
			t.Errorf("err = %v, want ErrCharSheetNotFound", err)
		}
	})
}

func TestDamageFromSkillTest_DefenseRestrictions(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		status                statuseffect.Kind
		openGuard, defendable bool
		defense, final        int
		dice                  []int
	}{
		{"passive defense", "", false, true, 11, 0, nil},
		{"open guard rolls", "", true, true, 10, 0, []int{4, 6}},
		{"stupefied", statuseffect.KindStupefied, false, true, 0, 5, nil},
		{"stupefied with open guard", statuseffect.KindStupefied, true, true, 0, 5, nil},
		{"paralyzed defense", statuseffect.KindParalyzed, false, true, 0, 5, nil},
		{"stunned", statuseffect.KindStunned, false, true, 0, 5, nil},
		{"unconscious", statuseffect.KindUnconscious, false, true, 0, 5, nil},
		{"undefendable with open guard", "", true, false, 0, 5, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSkillTestFixture(t, 4, 6, 8, 9)
			id := f.chars[0]
			var effects []statuseffect.Effect
			switch tc.status {
			case statuseffect.KindParalyzed:
				effects = append(effects, paralyzedIn(id, statuseffect.DomainDefense))
			case statuseffect.KindStupefied, statuseffect.KindStunned, statuseffect.KindUnconscious:
				effects = append(effects, kindOnly(id, tc.status))
			}
			if tc.openGuard {
				effects = append(effects, kindOnly(id, statuseffect.KindOpenGuard))
			}
			setEffects(f.s, id, effects...)
			res, dc, err := f.s.DamageFromSkillTest(id, 5, tc.defendable)
			if err != nil {
				t.Fatal(err)
			}
			if res.Raw != 5 || res.Defense != tc.defense || res.Final != tc.final || res.NewHP != 20-tc.final ||
				currentHP(t, f.sheets[id]) != 20-tc.final {
				t.Fatalf("damage = %+v, want defense %d, final %d and HP %d", res, tc.defense, tc.final, 20-tc.final)
			}
			if tc.final == 0 {
				if dc != nil || res.DefenseRoll == nil || res.DefenseRoll.Total != tc.defense || !slices.Equal(res.DefenseRoll.Dice, tc.dice) {
					t.Fatalf("damage = %+v, roll = %+v, want no HP loss and defense dice %v", dc, res.DefenseRoll, tc.dice)
				}
				return
			}
			if dc == nil || dc.CharacterID != id || dc.Delta != -5 || dc.NewHP != 15 || res.DefenseRoll != nil {
				t.Fatalf("damage = %+v, roll = %+v, want -5 HP without defense", dc, res.DefenseRoll)
			}
			// Sem Defesa, os primeiros dados da sessão ainda são os da Tenacidade.
			stun, _, err := f.s.StunFromSkillTest(id, res.Final, uuid.New(), skillTestNow)
			if err != nil || stun == nil || stun.Subject.Skill != enum.Tenacity || stun.Difficulty.Value != 5 ||
				stun.Outcome == nil || !slices.Equal(stun.Outcome.Dice, []int{4, 6}) {
				t.Fatalf("stun = %+v (%v), want Tenacity against 5 with [4 6]", stun, err)
			}
		})
	}
}

func TestDeathBySystem(t *testing.T) {
	f := newSkillTestFixture(t)
	bar := f.sheets[f.chars[0]].GetAllStatusBar()[enum.Health]

	if err := bar.SetCurrent(bar.GetMin()); err != nil {
		t.Fatalf("SetCurrent: %v", err)
	}
	if _, ok := f.s.DeathBySystem(f.chars[0], skillTestNow); ok {
		t.Fatal("DeathBySystem at the bar's minimum = true, want false (dead is one below it)")
	}

	if err := bar.SetCurrent(bar.GetMin() - 1); err != nil {
		t.Fatalf("SetCurrent: %v", err)
	}
	w, ok := f.s.DeathBySystem(f.chars[0], skillTestNow)
	if !ok || w.Delete || w.Effect.Kind != statuseffect.KindDead || w.Effect.CharacterID != f.chars[0] {
		t.Fatalf("write = %+v ok %v, want a dead applied", w, ok)
	}
	if w.Event == nil || w.Event.Change != statuseffect.ChangeApplied {
		t.Errorf("event = %+v, want ChangeApplied", w.Event)
	}
	if !f.s.IsDead(f.chars[0]) {
		t.Error("IsDead = false after the death")
	}
	if got, _ := f.s.DeadMarks(); !slices.Contains(got, f.chars[0]) {
		t.Errorf("DeadMarks = %v, want the character remembered", got)
	}
	if _, ok := f.s.DeathBySystem(f.chars[0], skillTestNow); ok {
		t.Error("DeathBySystem on someone already dead = true, want false")
	}
}

func TestLoadAndForgetSkillTestBatches(t *testing.T) {
	f := newSkillTestFixture(t)
	first, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 0))
	second, _ := f.request(t, f.simpleRequest(skillSubject(enum.Acrobatics), 1))
	if got := f.s.SkillTestBatches(); len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("SkillTestBatches = %v, want both in creation order", got)
	}
	if _, _, err := f.s.ConcludeSkillTestBatch(first.ID, false, skillTestNow); err != nil {
		t.Fatalf("ConcludeSkillTestBatch: %v", err)
	}
	f.s.ForgetConcludedSkillTests()
	if _, _, err := f.s.ConcludeSkillTestBatch(first.ID, false, skillTestNow); !errors.Is(err, matchsession.ErrSkillTestNotFound) {
		t.Errorf("a forgotten batch: err = %v, want ErrSkillTestNotFound", err)
	}

	g := newSkillTestFixture(t)
	snap := second.Clone()
	g.s.LoadSkillTestBatches([]*skilltest.Batch{&snap})
	if got := g.s.SkillTestBatches(); len(got) != 1 || got[0].ID != second.ID {
		t.Errorf("after loading, SkillTestBatches = %v, want the loaded batch", got)
	}
}
