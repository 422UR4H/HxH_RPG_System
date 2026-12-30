package match_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

var skillTestUCNow = time.Date(2026, 12, 8, 12, 0, 0, 123456789, time.UTC)

// stFixture é uma mesa com dois PJs de ficha real (de dois jogadores) e um NPC do mestre.
type stFixture struct {
	s       *matchsession.MatchSession
	uc      *appmatch.SkillTestsUC
	master  uuid.UUID
	p1, p2  uuid.UUID
	pc1     uuid.UUID
	pc2     uuid.UUID
	npc     uuid.UUID
	sheet1  *csSheet.CharacterSheet
	healthy int
}

func newSTFixture(t *testing.T) *stFixture {
	t.Helper()
	f := &stFixture{uc: appmatch.NewSkillTestsUC(), master: uuid.New(), p1: uuid.New(), p2: uuid.New(),
		pc1: uuid.New(), pc2: uuid.New(), npc: uuid.New()}
	f.sheet1 = buildPlainSheet(t)
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{
		f.pc1: f.sheet1, f.pc2: buildPlainSheet(t), f.npc: buildPlainSheet(t),
	}
	parts := []*match.Participant{
		{Sheet: csEntity.Summary{UUID: f.pc1, PlayerUUID: &f.p1}},
		{Sheet: csEntity.Summary{UUID: f.pc2, PlayerUUID: &f.p2}},
		{Sheet: csEntity.Summary{UUID: f.npc, MasterUUID: &f.master}},
	}
	f.s = matchsession.NewMatchSession(uuid.New(), sheets, parts)
	f.s.SetRollSource(fixedSource{face: 5})
	f.healthy = f.sheet1.GetAllStatusBar()[enum.Health].GetCurrent()
	return f
}

// request pede um teste de Acrobacia para os personagens, com a CD e a falha dadas.
func (f *stFixture) request(t *testing.T, cd int, failure *skilltest.Failure, chars ...uuid.UUID) appmatch.SkillTestChange {
	t.Helper()
	req := matchsession.SkillTestRequest{
		Subject: skilltest.Subject{Skill: enum.Acrobatics}, Display: skilltest.DisplayAfterRoll,
		Shared: matchsession.SkillTestSpec{Difficulty: &skilltest.Difficulty{Value: cd}, Failure: failure},
	}
	for _, c := range chars {
		req.Characters = append(req.Characters, matchsession.SkillTestCharacter{CharacterID: c})
	}
	ch, err := f.uc.Request(f.s, f.master, f.master, req, skillTestUCNow)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	return ch
}

func (f *stFixture) has(char uuid.UUID, k statuseffect.Kind) bool {
	return slices.ContainsFunc(f.s.StatusEffectsOf(char), func(e statuseffect.Effect) bool { return e.Kind == k })
}

func damageFailure(fixed int, defendable bool) *skilltest.Failure {
	return &skilltest.Failure{Damage: &skilltest.Damage{Fixed: fixed, Defendable: defendable}}
}

func proneFailure(fixed int) *skilltest.Failure {
	f := damageFailure(fixed, false)
	f.Statuses = []statuseffect.Draft{{Kind: statuseffect.KindProne}}
	return f
}

func (f *stFixture) roll(t *testing.T, ch appmatch.SkillTestChange, player uuid.UUID, char uuid.UUID) appmatch.SkillTestChange {
	t.Helper()
	var id uuid.UUID
	for _, c := range ch.Batch.Checks {
		if c.CharacterID == char {
			id = c.ID
		}
	}
	out, err := f.uc.Roll(f.s, player, id, nil, skillTestUCNow)
	if err != nil {
		t.Fatalf("Roll: %v", err)
	}
	return out
}

func checkOf(ch appmatch.SkillTestChange, char uuid.UUID) *skilltest.Check {
	for _, c := range ch.Batch.Checks {
		if c.CharacterID == char {
			return c
		}
	}
	return nil
}

func TestSkillTestsUC_RequestGuard(t *testing.T) {
	f := newSTFixture(t)
	req := matchsession.SkillTestRequest{
		Subject:    skilltest.Subject{Skill: enum.Acrobatics},
		Shared:     matchsession.SkillTestSpec{Difficulty: &skilltest.Difficulty{Value: 10}},
		Characters: []matchsession.SkillTestCharacter{{CharacterID: f.pc1}},
	}
	if _, err := f.uc.Request(f.s, f.master, f.p1, req, skillTestUCNow); !errors.Is(err, appmatch.ErrNotMatchMaster) {
		t.Errorf("non-master err = %v, want ErrNotMatchMaster", err)
	}
	if _, err := f.uc.DecideSwap(f.s, f.master, f.p1, uuid.New(), matchsession.SwapDecision{Kind: matchsession.SwapDeny}, skillTestUCNow); !errors.Is(err, appmatch.ErrNotMatchMaster) {
		t.Errorf("DecideSwap non-master err = %v", err)
	}
	if _, err := f.uc.Conclude(f.s, f.master, f.p1, uuid.New(), false, skillTestUCNow); !errors.Is(err, appmatch.ErrNotMatchMaster) {
		t.Errorf("Conclude non-master err = %v", err)
	}
	if len(f.s.SkillTestBatches()) != 0 {
		t.Error("a refused request must leave no batch")
	}

	ended := endedSession(t)
	endedMaster := uuid.New()
	if _, err := f.uc.Request(ended, endedMaster, endedMaster, req, skillTestUCNow); !errors.Is(err, matchsession.ErrMatchEnded) {
		t.Errorf("ended err = %v, want ErrMatchEnded", err)
	}
	if _, err := f.uc.Roll(ended, f.p1, uuid.New(), nil, skillTestUCNow); !errors.Is(err, matchsession.ErrMatchEnded) {
		t.Errorf("Roll on an ended match err = %v, want ErrMatchEnded", err)
	}
}

// A falha do pedido passa pela mesma conferência do apply_status_effect: o controlador é um
// personagem da partida e a audiência só nomeia jogadores dela.
func TestSkillTestsUC_RequestChecksFailureStatusAudienceAndController(t *testing.T) {
	stranger := uuid.New()
	controlled := func(controller uuid.UUID) *skilltest.Failure {
		return &skilltest.Failure{Statuses: []statuseffect.Draft{{
			Kind: statuseffect.KindControlled, Params: statuseffect.ParamsInput{ControllerID: &controller},
		}}}
	}
	audienceOf := func(players ...uuid.UUID) *skilltest.Failure {
		return &skilltest.Failure{Statuses: []statuseffect.Draft{{
			Kind: statuseffect.KindProne, Audience: &statuseffect.Audience{Players: players},
		}}}
	}
	tests := []struct {
		name    string
		failure func(f *stFixture) *skilltest.Failure
		viaOver bool
		want    error
	}{
		{"controller outside the match", func(*stFixture) *skilltest.Failure { return controlled(stranger) }, false, statuseffect.ErrInvalidParams},
		{"audience names a stranger", func(*stFixture) *skilltest.Failure { return audienceOf(stranger) }, false, statuseffect.ErrInvalidAudience},
		{"audience names the master", func(f *stFixture) *skilltest.Failure { return audienceOf(f.master) }, false, statuseffect.ErrInvalidAudience},
		{"override controller outside the match", func(*stFixture) *skilltest.Failure { return controlled(stranger) }, true, statuseffect.ErrInvalidParams},
		{"override audience names a stranger", func(*stFixture) *skilltest.Failure { return audienceOf(stranger) }, true, statuseffect.ErrInvalidAudience},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSTFixture(t)
			req := matchsession.SkillTestRequest{
				Subject:    skilltest.Subject{Skill: enum.Acrobatics},
				Shared:     matchsession.SkillTestSpec{Difficulty: &skilltest.Difficulty{Value: 10}},
				Characters: []matchsession.SkillTestCharacter{{CharacterID: f.pc1}},
			}
			if tt.viaOver {
				req.Characters[0].Override.Failure = tt.failure(f)
			} else {
				req.Shared.Failure = tt.failure(f)
			}
			if _, err := f.uc.Request(f.s, f.master, f.master, req, skillTestUCNow); !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if len(f.s.SkillTestBatches()) != 0 {
				t.Error("a refused request left a batch in the session")
			}
		})
	}

	t.Run("a valid controller and audience pass", func(t *testing.T) {
		f := newSTFixture(t)
		fail := &skilltest.Failure{Statuses: []statuseffect.Draft{{
			Kind: statuseffect.KindControlled, Params: statuseffect.ParamsInput{ControllerID: &f.pc2},
			Audience: &statuseffect.Audience{Players: []uuid.UUID{f.p2}},
		}}}
		f.request(t, 10, fail, f.pc1)
	})
}

// No modo secreto o PJ é rolado pelo sistema no pedido: a consequência cai junto, no pedido.
func TestSkillTestsUC_SecretPlayerCharacterFailsAtRequest(t *testing.T) {
	f := newSTFixture(t)
	req := matchsession.SkillTestRequest{
		Subject: skilltest.Subject{Skill: enum.Acrobatics}, Display: skilltest.DisplaySecret,
		Shared: matchsession.SkillTestSpec{
			Difficulty: &skilltest.Difficulty{Value: 999}, Failure: proneFailure(8),
		},
		Characters: []matchsession.SkillTestCharacter{{CharacterID: f.pc1}},
	}
	ch, err := f.uc.Request(f.s, f.master, f.master, req, skillTestUCNow)
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	c := checkOf(ch, f.pc1)
	if c.State != skilltest.StateRolled || c.Producer != skilltest.ProducerSystem || c.Consequence == nil {
		t.Fatalf("check = %+v, want rolled by the system with its consequence", c)
	}
	if !f.has(f.pc1, statuseffect.KindProne) || len(ch.Status.HP) != 1 || ch.Status.HP[0].NewHP != f.healthy-8 {
		t.Errorf("the failure was not applied at the request: HP %+v", ch.Status.HP)
	}
}

func TestSkillTestsUC_FailureAppliesStatusesAndDamage(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, proneFailure(8), f.pc1)
	if len(req.Status.Writes) != 0 || checkOf(req, f.pc1).Consequence != nil {
		t.Fatal("nothing may be applied before the roll")
	}

	ch := f.roll(t, req, f.p1, f.pc1)

	if !f.has(f.pc1, statuseffect.KindProne) {
		t.Fatal("prone not in the session")
	}
	if len(ch.Status.HP) != 1 || ch.Status.HP[0].CharacterID != f.pc1 || ch.Status.HP[0].Delta != -8 ||
		ch.Status.HP[0].NewHP != f.healthy-8 || ch.Status.HP[0].Sheet != f.sheet1 {
		t.Fatalf("HP = %+v, want delta -8 from %d", ch.Status.HP, f.healthy)
	}
	if len(ch.Status.Writes) != 1 || ch.Status.Writes[0].Effect.Kind != statuseffect.KindProne ||
		ch.Status.Writes[0].Delete || ch.Status.Writes[0].Event == nil ||
		ch.Status.Writes[0].Event.Change != statuseffect.ChangeApplied {
		t.Fatalf("writes = %+v", ch.Status.Writes)
	}
	if !slices.Equal(ch.Status.Characters, []uuid.UUID{f.pc1}) || ch.Status.HiddenChanged {
		t.Errorf("characters = %v hidden = %v", ch.Status.Characters, ch.Status.HiddenChanged)
	}
	cons := checkOf(ch, f.pc1).Consequence
	if cons == nil || len(cons.Applied) != 1 || cons.Applied[0] != ch.Status.Writes[0].Effect.ID ||
		len(cons.Skipped) != 0 || cons.Died {
		t.Fatalf("consequence = %+v", cons)
	}
	if cons.Damage == nil || cons.Damage.Raw != 8 || cons.Damage.Final != 8 || cons.Damage.NewHP != f.healthy-8 {
		t.Errorf("damage = %+v", cons.Damage)
	}
	// A sessão subiu a Version na rolagem (1 -> 2); a consequência sobe mais uma vez.
	if ch.Batch.Version != 3 {
		t.Errorf("version = %d, want 3", ch.Batch.Version)
	}
	// O retrato é uma cópia: o lote vivo é outro objeto.
	if f.s.SkillTestBatches()[0].Checks[0] == ch.Batch.Checks[0] {
		t.Error("the returned batch must be a deep copy")
	}
}

func TestSkillTestsUC_HiddenFailureFlagsHiddenChanged(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, &skilltest.Failure{Statuses: []statuseffect.Draft{{Kind: statuseffect.KindHidden}}}, f.pc1)
	ch := f.roll(t, req, f.p1, f.pc1)
	if !ch.Status.HiddenChanged {
		t.Error("HiddenChanged must be set when a hidden effect entered")
	}
}

func TestSkillTestsUC_AlreadyHasStatus(t *testing.T) {
	f := newSTFixture(t)
	if _, err := appmatch.NewStatusEffectsUC().Apply(f.s, f.master, f.master, appmatch.ApplyStatusEffectInput{
		CharacterIDs: []uuid.UUID{f.pc1}, Draft: statuseffect.Draft{Kind: statuseffect.KindProne},
	}, skillTestUCNow); err != nil {
		t.Fatal(err)
	}
	req := f.request(t, 999, proneFailure(8), f.pc1)

	ch := f.roll(t, req, f.p1, f.pc1)

	cons := checkOf(ch, f.pc1).Consequence
	if cons == nil || !slices.Equal(cons.Skipped, []statuseffect.Kind{statuseffect.KindProne}) || len(cons.Applied) != 0 {
		t.Fatalf("consequence = %+v, want Skipped [prone]", cons)
	}
	if len(ch.Status.Writes) != 0 || len(ch.Status.Characters) != 0 {
		t.Errorf("nothing new may be written: %+v", ch.Status)
	}
	if len(ch.Status.HP) != 1 || ch.Status.HP[0].Delta != -8 {
		t.Errorf("the damage must still apply: %+v", ch.Status.HP)
	}
	if n := len(f.s.StatusEffectsOf(f.pc1)); n != 1 {
		t.Errorf("effects = %d, want the original only", n)
	}
}

func TestSkillTestsUC_FailureSumsOnExistingBleeding(t *testing.T) {
	f := newSTFixture(t)
	if _, err := appmatch.NewStatusEffectsUC().Apply(f.s, f.master, f.master, appmatch.ApplyStatusEffectInput{
		CharacterIDs: []uuid.UUID{f.pc1}, Draft: statuseffect.Draft{Kind: statuseffect.KindBleeding,
			Alias: "Corte", Audience: &statuseffect.Audience{Owner: true}},
	}, skillTestUCNow); err != nil {
		t.Fatal(err)
	}
	existing := f.s.StatusEffectsOf(f.pc1)[0]
	req := f.request(t, 999, &skilltest.Failure{Statuses: []statuseffect.Draft{{
		Kind: statuseffect.KindBleeding, Alias: "Ferida", Audience: &statuseffect.Audience{Everyone: true},
	}}}, f.pc1)

	ch := f.roll(t, req, f.p1, f.pc1)

	cons := checkOf(ch, f.pc1).Consequence
	if cons == nil || len(cons.Skipped) != 0 || !slices.Equal(cons.Applied, []uuid.UUID{existing.ID}) {
		t.Fatalf("consequence = %+v, want Applied [existing]", cons)
	}
	if len(ch.Status.Writes) != 1 || ch.Status.Writes[0].Event.Change != statuseffect.ChangeEdited ||
		ch.Status.Writes[0].Effect.Params.Intensity != 20 {
		t.Fatalf("writes = %+v, want one edited with intensity 20", ch.Status.Writes)
	}
	if got := f.s.StatusEffectsOf(f.pc1); len(got) != 1 || got[0].Params.Intensity != 20 ||
		got[0].Alias != "Corte" || got[0].Audience == nil || !got[0].Audience.Owner {
		t.Errorf("session = %+v", got)
	}
}

// Quem passa não leva dano nenhum, nem status, nem o atordoamento do dano (dono, 2026-12-22).
func TestSkillTestsUC_SuccessCausesNothing(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 0, proneFailure(9), f.pc1)

	ch := f.roll(t, req, f.p1, f.pc1)

	if !checkOf(ch, f.pc1).Passed() {
		t.Fatal("test setup: the check must pass")
	}
	if checkOf(ch, f.pc1).Consequence != nil || len(ch.Status.HP) != 0 || len(ch.Status.Writes) != 0 ||
		f.has(f.pc1, statuseffect.KindProne) || f.has(f.pc1, statuseffect.KindStunned) {
		t.Errorf("a pass causes nothing: %+v", ch)
	}
	if ch.Batch.Version != 2 {
		t.Errorf("version = %d, want 2 (only the roll)", ch.Batch.Version)
	}
}

func TestSkillTestsUC_DeathOnFailure(t *testing.T) {
	f := newSTFixture(t)
	bar := f.sheet1.GetAllStatusBar()[enum.Health]
	if err := bar.SetCurrent(bar.GetMin() + 2); err != nil {
		t.Fatal(err)
	}
	req := f.request(t, 999, damageFailure(8, false), f.pc1)

	ch := f.roll(t, req, f.p1, f.pc1)

	if bar.GetCurrent() >= bar.GetMin() {
		t.Fatalf("hp = %d, still at or above the min %d", bar.GetCurrent(), bar.GetMin())
	}
	if !f.s.IsDead(f.pc1) {
		t.Fatal("the character must be dead in the session")
	}
	if len(ch.Status.Writes) != 1 || ch.Status.Writes[0].Effect.Kind != statuseffect.KindDead ||
		ch.Status.Writes[0].Event == nil || ch.Status.Writes[0].Event.Change != statuseffect.ChangeApplied {
		t.Fatalf("writes = %+v, want the dead effect", ch.Status.Writes)
	}
	if !slices.Equal(ch.Status.Characters, []uuid.UUID{f.pc1}) {
		t.Errorf("characters = %v", ch.Status.Characters)
	}
	if cons := checkOf(ch, f.pc1).Consequence; cons == nil || !cons.Died {
		t.Errorf("consequence = %+v, want Died", cons)
	}
}

func TestSkillTestsUC_NotRolledFails(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 10, proneFailure(8), f.pc1, f.pc2)
	f.roll(t, req, f.p2, f.pc2) // o pc2 rola antes; o pc1 fica sem rolar

	ch, err := f.uc.Conclude(f.s, f.master, f.master, req.Batch.ID, false, skillTestUCNow)
	if err != nil {
		t.Fatalf("Conclude: %v", err)
	}

	c := checkOf(ch, f.pc1)
	if c.State != skilltest.StateNotRolled {
		t.Fatalf("state = %s, want notRolled", c.State)
	}
	if c.Consequence == nil || c.Consequence.Damage == nil || c.Consequence.Damage.Final != 8 || len(c.Consequence.Applied) != 1 {
		t.Fatalf("consequence = %+v, want the full failure", c.Consequence)
	}
	if !f.has(f.pc1, statuseffect.KindProne) || len(ch.Status.HP) == 0 || ch.Status.HP[0].CharacterID != f.pc1 {
		t.Errorf("failure not applied: %+v", ch.Status)
	}
	// O pc2 já tinha rolado antes do comando: o Conclude não o resolve de novo.
	if c2 := checkOf(ch, f.pc2); c2.State != skilltest.StateRolled {
		t.Errorf("pc2 state = %s", c2.State)
	}
	if ch.Batch.ConcludedAt == nil {
		t.Error("the batch must be concluded")
	}
}

func TestSkillTestsUC_ConcludeRollMissingAppliesFailure(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, damageFailure(5, false), f.pc1)

	ch, err := f.uc.Conclude(f.s, f.master, f.master, req.Batch.ID, true, skillTestUCNow)
	if err != nil {
		t.Fatalf("Conclude: %v", err)
	}
	c := checkOf(ch, f.pc1)
	if c.State != skilltest.StateRolled || c.Producer != skilltest.ProducerSystem || c.Consequence == nil ||
		c.Consequence.Damage == nil || c.Consequence.Damage.Final != 5 {
		t.Errorf("check = %+v", c)
	}
}

func TestSkillTestsUC_NPCResolvesOnRequest(t *testing.T) {
	f := newSTFixture(t)
	ch := f.request(t, 999, proneFailure(3), f.npc)

	if checkOf(ch, f.npc).Consequence == nil || !f.has(f.npc, statuseffect.KindProne) {
		t.Errorf("the NPC's failure must apply on the request: %+v", ch.Status)
	}
	if len(ch.Status.HP) != 1 || ch.Status.HP[0].CharacterID != f.npc {
		t.Errorf("HP = %+v", ch.Status.HP)
	}
}

func TestSkillTestsUC_SwapPendingNoConsequence(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, proneFailure(8), f.pc1)
	id := checkOf(req, f.pc1).ID
	swapTo := skilltest.Subject{Skill: enum.Evasion}

	ch, err := f.uc.Roll(f.s, f.p1, id, &swapTo, skillTestUCNow)
	if err != nil {
		t.Fatalf("Roll with swap: %v", err)
	}
	c := checkOf(ch, f.pc1)
	if c.State != skilltest.StateSwapRequested || c.Consequence != nil {
		t.Fatalf("state %s consequence %+v, want a pending swap with nothing applied", c.State, c.Consequence)
	}
	if len(ch.Status.Writes) != 0 || len(ch.Status.HP) != 0 || f.has(f.pc1, statuseffect.KindProne) {
		t.Fatalf("nothing may apply while the swap is pending: %+v", ch.Status)
	}

	done, err := f.uc.DecideSwap(f.s, f.master, f.master, id, matchsession.SwapDecision{Kind: matchsession.SwapDeny}, skillTestUCNow)
	if err != nil {
		t.Fatalf("DecideSwap: %v", err)
	}
	if checkOf(done, f.pc1).Consequence == nil || !f.has(f.pc1, statuseffect.KindProne) ||
		len(done.Status.HP) != 1 || done.Status.HP[0].Delta != -8 {
		t.Errorf("the decision must apply the failure: %+v", done.Status)
	}
}

func TestSkillTestsUC_RollOfSomeoneElsesTestRefused(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, proneFailure(8), f.pc1)
	if _, err := f.uc.Roll(f.s, f.p2, checkOf(req, f.pc1).ID, nil, skillTestUCNow); !errors.Is(err, matchsession.ErrSkillTestNotYours) {
		t.Errorf("err = %v, want ErrSkillTestNotYours", err)
	}
}

func TestSkillTestsUC_TimestampsTruncatedToMicroseconds(t *testing.T) {
	f := newSTFixture(t)
	req := f.request(t, 999, proneFailure(1), f.pc1)
	ch := f.roll(t, req, f.p1, f.pc1)
	if ch.Batch.CreatedAt.Nanosecond()%1000 != 0 {
		t.Errorf("createdAt = %v, want µs precision", ch.Batch.CreatedAt)
	}
	if e := ch.Status.Writes[0].Effect; e.AppliedAt.Nanosecond()%1000 != 0 {
		t.Errorf("appliedAt = %v, want µs precision", e.AppliedAt)
	}
}

// restrainedBy é uma falha que prende o personagem testado, segurado por holder.
func restrainedBy(holder uuid.UUID) *skilltest.Failure {
	return &skilltest.Failure{Statuses: []statuseffect.Draft{{
		Kind:   statuseffect.KindRestrained,
		Params: statuseffect.ParamsInput{RestrainedBy: statuseffect.RestraintCharacter, HolderID: &holder},
	}}}
}

// Quem segura não pode estar entre os que testam: a falha o prenderia a ele mesmo. O pedido é
// recusado antes de algum dado cair, na falha do lote e na de um personagem.
func TestSkillTestsUC_RequestRefusesHolderAmongTested(t *testing.T) {
	for _, viaOver := range []bool{false, true} {
		t.Run(map[bool]string{false: "shared failure", true: "override failure"}[viaOver], func(t *testing.T) {
			f := newSTFixture(t)
			req := matchsession.SkillTestRequest{
				Subject:    skilltest.Subject{Skill: enum.Acrobatics},
				Shared:     matchsession.SkillTestSpec{Difficulty: &skilltest.Difficulty{Value: 10}},
				Characters: []matchsession.SkillTestCharacter{{CharacterID: f.pc1}, {CharacterID: f.pc2}},
			}
			// pc2 segura e também testa: na falha de pc1 ou do lote, é recusado.
			if viaOver {
				req.Characters[0].Override.Failure = restrainedBy(f.pc2)
			} else {
				req.Shared.Failure = restrainedBy(f.pc2)
			}
			_, err := f.uc.Request(f.s, f.master, f.master, req, skillTestUCNow)
			if !errors.Is(err, statuseffect.ErrInvalidParams) || err.Error() != "Quem segura não pode estar entre os que testam." {
				t.Fatalf("err = %v, want the holder-among-tested refusal", err)
			}
			if len(f.s.SkillTestBatches()) != 0 {
				t.Error("a refused request left a batch in the session")
			}
		})
	}

	t.Run("a holder outside the batch passes", func(t *testing.T) {
		f := newSTFixture(t)
		f.request(t, 10, restrainedBy(f.pc2), f.pc1)
	})
}

// Defesa em profundidade: se o Preso por si mesmo chegar à consequência (o pedido não passou pelo
// caso de uso), o status é pulado para aquele personagem; o acerto não é abortado.
func TestSkillTestsUC_SelfHolderFailureIsSkipped(t *testing.T) {
	f := newSTFixture(t)
	fail := restrainedBy(f.pc1)
	fail.Damage = &skilltest.Damage{Fixed: 3}
	req := matchsession.SkillTestRequest{
		Subject: skilltest.Subject{Skill: enum.Acrobatics}, Display: skilltest.DisplayAfterRoll,
		Shared:     matchsession.SkillTestSpec{Difficulty: &skilltest.Difficulty{Value: 999}, Failure: fail},
		Characters: []matchsession.SkillTestCharacter{{CharacterID: f.pc1}},
	}
	b, _, err := f.s.RequestSkillTests(f.master, req, skillTestUCNow)
	if err != nil {
		t.Fatalf("session request: %v", err)
	}

	ch, err := f.uc.Roll(f.s, f.p1, b.Checks[0].ID, nil, skillTestUCNow)
	if err != nil {
		t.Fatalf("Roll aborted: %v", err)
	}
	cons := checkOf(ch, f.pc1).Consequence
	if cons == nil || !slices.Equal(cons.Skipped, []statuseffect.Kind{statuseffect.KindRestrained}) || len(cons.Applied) != 0 {
		t.Fatalf("consequence = %+v, want Skipped [restrained]", cons)
	}
	if f.has(f.pc1, statuseffect.KindRestrained) {
		t.Error("a character may not hold itself")
	}
	if cons.Damage == nil || cons.Damage.Raw != 3 {
		t.Errorf("the rest of the failure must still apply: damage %+v", cons.Damage)
	}
}

// E10: o dano final da falha rola Tenacidade contra ele (dados 5: Tenacidade 0 + 10).
func TestSkillTestsUC_NonpositiveDefenseAgainstFailureDamage(t *testing.T) {
	for _, tc := range []struct {
		name    string
		penalty int
		total   int
	}{
		{"negative defense", 14, -3},
		{"zero defense", 11, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newSTFixture(t)
			f.s.ReplaceStatusEffects(f.pc1, []statuseffect.Effect{{
				ID: uuid.New(), CharacterID: f.pc1, Kind: statuseffect.KindWeakened,
				Aptitude: statuseffect.AptitudeOfSkill(enum.Defense),
				Params:   statuseffect.Params{Penalty: tc.penalty},
			}})
			ch := f.roll(t, f.request(t, 999, damageFailure(5, true), f.pc1), f.p1, f.pc1)
			cons := checkOf(ch, f.pc1).Consequence
			if cons == nil || cons.Damage == nil || cons.Damage.DefenseRoll == nil {
				t.Fatalf("expected damage and a defense roll, got %+v", cons)
			}
			damage := cons.Damage
			if damage.DefenseRoll.Total != tc.total {
				t.Errorf("defense roll total = %d, want %d", damage.DefenseRoll.Total, tc.total)
			}
			if damage.Defense != 0 || damage.Final != 5 || damage.NewHP != f.healthy-5 {
				t.Errorf("damage = %+v, want zero reduction, final 5 and HP %d", damage, f.healthy-5)
			}
			if hp := f.sheet1.GetAllStatusBar()[enum.Health].GetCurrent(); hp != f.healthy-5 {
				t.Errorf("sheet HP = %d, want %d", hp, f.healthy-5)
			}
			if cons.Stun == nil || cons.Stun.Difficulty.Value != 5 {
				t.Errorf("stun test = %+v, want Tenacity against 5", cons.Stun)
			}
		})
	}
}

func TestSkillTestsUC_FailureDamageStuns(t *testing.T) {
	t.Run("a failed stun test applies stunned for the difference", func(t *testing.T) {
		f := newSTFixture(t)
		ch := f.roll(t, f.request(t, 999, damageFailure(12, false), f.pc1), f.p1, f.pc1)
		c := checkOf(ch, f.pc1)
		stun := c.Consequence.Stun
		if stun == nil || stun.Outcome == nil || stun.Outcome.Total != 10 || stun.Difficulty.Value != 12 ||
			stun.Origin.Kind != skilltest.OriginAutomatic || stun.Origin.BatchID != ch.Batch.ID ||
			stun.Cause != "skillTest" || stun.Against == nil {
			t.Fatalf("stun test = %+v, want Tenacity 10 against 12 in the batch", stun)
		}
		var stunned *statuseffect.Effect
		for _, e := range f.s.StatusEffectsOf(f.pc1) {
			if e.Kind == statuseffect.KindStunned {
				stunned = &e
			}
		}
		if stunned == nil || stunned.Params.Points != 2 || *stun.Against != stunned.ID {
			t.Fatalf("stunned = %+v, want 12 − 10 = 2 points, the test against it", stunned)
		}
		if len(ch.Status.Writes) != 1 || ch.Status.Writes[0].Effect.ID != stunned.ID ||
			ch.Status.Writes[0].Event == nil || ch.Status.Writes[0].Event.Change != statuseffect.ChangeApplied {
			t.Fatalf("writes = %+v, want the stunned applied", ch.Status.Writes)
		}
		if !slices.Equal(ch.Status.Characters, []uuid.UUID{f.pc1}) {
			t.Errorf("characters = %v", ch.Status.Characters)
		}
		// O retrato do lote é uma cópia profunda, o teste de atordoamento inclusive.
		live := f.s.SkillTestBatches()[0].Checks[0].Consequence.Stun
		if live == stun {
			t.Error("the returned stun test must be a copy")
		}
	})

	t.Run("a passed stun test applies nothing", func(t *testing.T) {
		f := newSTFixture(t)
		ch := f.roll(t, f.request(t, 999, damageFailure(8, false), f.pc1), f.p1, f.pc1)
		stun := checkOf(ch, f.pc1).Consequence.Stun
		if stun == nil || !stun.Passed() || stun.Against != nil || len(ch.Status.Writes) != 0 {
			t.Fatalf("stun = %+v, writes = %+v, want a passed test and nothing applied", stun, ch.Status.Writes)
		}
	})

	t.Run("killed by the damage, no stun test", func(t *testing.T) {
		f := newSTFixture(t)
		bar := f.sheet1.GetAllStatusBar()[enum.Health]
		if err := bar.SetCurrent(bar.GetMin() + 2); err != nil {
			t.Fatal(err)
		}
		ch := f.roll(t, f.request(t, 999, damageFailure(12, false), f.pc1), f.p1, f.pc1)
		cons := checkOf(ch, f.pc1).Consequence
		if cons == nil || !cons.Died || cons.Stun != nil {
			t.Fatalf("consequence = %+v, want dead and no stun test", cons)
		}
	})
}

func TestFreezingEntryFromFailure(t *testing.T) {
	f := newSTFixture(t)
	level := 5
	req := f.request(t, 999, &skilltest.Failure{Statuses: []statuseffect.Draft{{Kind: statuseffect.KindFreezing, Params: statuseffect.ParamsInput{Intensity: &level}}}}, f.pc1)
	ch := f.roll(t, req, f.p1, f.pc1)
	if len(ch.Status.Writes) != 1 || ch.Status.Writes[0].Effect.Params.Cold != (statuseffect.ColdState{Mode: "cold"}) || len(ch.Status.HP) > 0 {
		t.Fatalf("entry = %+v", ch.Status)
	}
}
