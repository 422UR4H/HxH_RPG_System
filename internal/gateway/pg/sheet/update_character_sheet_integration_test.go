//go:build integration

package sheet_test

import (
	"context"
	"sync"
	"testing"
	"time"

	charactersheet "github.com/422UR4H/HxH_RPG_System/internal/application/character_sheet"
	cc "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_class"
	domainsheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	pgcampaign "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/campaign"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgsubmission "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/submission"
	"github.com/google/uuid"
)

// A mesa confirma um golpe depois que o caso de uso leu e remontou a ficha.
type damageBeforeEdit struct {
	*sheet.Repository
	target *domainsheet.CharacterSheet
}

func (r damageBeforeEdit) UpdateCharacterSheet(ctx context.Context, edited *domainsheet.CharacterSheet) error {
	bars := r.target.GetAllStatusBar()
	bars[enum.Health].DecreaseAt(5)
	if err := r.UpdateStatusBars(ctx, r.target.UUID.String(), bars[enum.Health], bars[enum.Stamina], bars[enum.Aura]); err != nil {
		return err
	}
	return r.Repository.UpdateCharacterSheet(ctx, edited)
}

func TestUpdateCharacterSheetPreservesResources(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	repo := sheet.NewRepository(pool)
	factory := domainsheet.NewCharacterSheetFactory()
	for _, tc := range []struct {
		name                string
		free, awakened, hit bool
		hp, sp, ap          int
		wantHP              int
		points              map[enum.AttributeName]int
	}{
		{name: "npc at three hp", hp: 3, sp: 4, wantHP: 3},
		{name: "npc with negative hp and spent aura", awakened: true, hp: -3, sp: 5, ap: 7, wantHP: -3},
		{name: "hit after read", hit: true, hp: 3, sp: 4, wantHP: -2},
		{name: "free player sheet with empty bars", free: true, awakened: true},
		{
			name: "full health follows higher limit while spent stamina stays put",
			hp:   20, sp: 4, wantHP: 24,
			points: map[enum.AttributeName]int{enum.Resistance: 1, enum.Agility: 1, enum.Flexibility: 1},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			ctx := t.Context()
			owner := uuid.MustParse(pgtest.InsertTestUser(t, pool, "owner", "owner@test.com", "pass"))
			input := &charactersheet.CreateCharacterSheetInput{
				CharacterClass: enum.Swordsman,
				Profile: domainsheet.CharacterProfile{
					NickName: "Lina", FullName: "Lina Alves", Birthday: time.Date(0, 5, 15, 0, 0, 0, 0, time.UTC),
				},
			}
			if tc.free {
				input.PlayerUUID = &owner
			} else {
				campaign := uuid.MustParse(pgtest.InsertTestCampaign(t, pool, owner.String(), "Campaign"))
				input.MasterUUID, input.CampaignUUID = &owner, &campaign
			}
			class := cc.BuildSwordsman()
			if tc.awakened {
				// Nen liberado na classe de teste, tanto na criação quanto na edição.
				class.ApplySkills(spiritualExp)
			}
			classes := &sync.Map{}
			classes.Store(enum.Swordsman, class)
			create := charactersheet.NewCreateCharacterSheetUC(classes, &sync.Map{}, factory, repo, pgcampaign.NewRepository(pool))
			s, err := create.CreateCharacterSheet(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			bars := s.GetAllStatusBar()
			if bars[enum.Health].GetCurrent() != 20 || bars[enum.Stamina].GetMax() <= tc.sp {
				t.Fatalf("Vida inicial %d, Stamina máxima %d", bars[enum.Health].GetCurrent(), bars[enum.Stamina].GetMax())
			}
			if tc.awakened && (s.AvailableStatusBar(enum.Aura) == nil || bars[enum.Aura].GetMax() <= tc.ap) {
				t.Fatal("a ficha precisa ter Aura disponível acima do saldo de teste")
			}

			for name, value := range map[enum.StatusName]int{enum.Health: tc.hp, enum.Stamina: tc.sp, enum.Aura: tc.ap} {
				if err := s.SetCurrStatus(name, value); err != nil {
					t.Fatal(err)
				}
			}
			if err := repo.UpdateStatusBars(ctx, s.UUID.String(), bars[enum.Health], bars[enum.Stamina], bars[enum.Aura]); err != nil {
				t.Fatal(err)
			}
			var edits charactersheet.IRepository = repo
			if tc.hit {
				edits = damageBeforeEdit{repo, s}
			}
			input.Profile.NickName = "Lua"
			input.AttributePoints = tc.points
			update := charactersheet.NewUpdateCharacterSheetUC(classes, factory, edits, pgsubmission.NewRepository(pool))
			if err := update.UpdateCharacterSheet(ctx, s.UUID, owner, input); err != nil {
				t.Fatal(err)
			}

			got, corrected, err := repo.GetCharacterSheetByUUID(ctx, s.UUID.String())
			if err != nil {
				t.Fatal(err)
			}
			if got.GetProfile().NickName != "Lua" || corrected {
				t.Fatalf("apelido %q, normalização %t", got.GetProfile().NickName, corrected)
			}
			for name, want := range map[enum.StatusName]int{enum.Health: tc.wantHP, enum.Stamina: tc.sp, enum.Aura: tc.ap} {
				bar := got.GetAllStatusBar()[name]
				if bar.GetCurrent() != want {
					t.Errorf("%s = %d/%d, esperado %d", name, bar.GetCurrent(), bar.GetMax(), want)
				}
			}
		})
	}
}

func TestUpdateCharacterSheetChangesAllResourceLimits(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	defer pool.Close()
	repo := sheet.NewRepository(pool)
	factory := domainsheet.NewCharacterSheetFactory()
	for _, tc := range []struct {
		name  string
		lower bool
	}{
		{"full bars grow with their limits", false},
		{"partial bars above the new limits are capped", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pgtest.TruncateAll(t, pool)
			ctx := t.Context()
			id := uuid.MustParse(pgtest.InsertTestUser(t, pool, "owner", "owner@test.com", "pass"))
			input := &charactersheet.CreateCharacterSheetInput{
				PlayerUUID: &id, CharacterClass: enum.Swordsman,
				Profile: domainsheet.CharacterProfile{NickName: "Lua", FullName: "Lua Alves", Birthday: time.Date(0, 5, 15, 0, 0, 0, 0, time.UTC)},
			}
			classes := &sync.Map{}
			// A classe de teste permite variar também os máximos de Stamina e Aura.
			useLimits := func(high bool) {
				class := cc.BuildSwordsman()
				class.ApplySkills(spiritualExp)
				if high {
					class.ApplySkills(map[enum.SkillName]int{enum.Energy: 4000, enum.Mop: 3000})
				}
				classes.Store(enum.Swordsman, class)
			}
			useLimits(tc.lower)
			create := charactersheet.NewCreateCharacterSheetUC(classes, &sync.Map{}, factory, repo, pgcampaign.NewRepository(pool))
			original, err := create.CreateCharacterSheet(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			bars := original.GetAllStatusBar()
			names := []enum.StatusName{enum.Health, enum.Stamina, enum.Aura}
			for _, name := range names {
				if bars[name].GetCurrent() != bars[name].GetMax() || bars[name].GetMax() <= 0 {
					t.Fatalf("%s: expected a full nonempty bar", name)
				}
				if tc.lower {
					bars[name].DecreaseAt(1)
				}
			}
			if err := repo.UpdateStatusBars(ctx, original.UUID.String(), bars[enum.Health], bars[enum.Stamina], bars[enum.Aura]); err != nil {
				t.Fatal(err)
			}
			useLimits(!tc.lower)
			update := charactersheet.NewUpdateCharacterSheetUC(classes, factory, repo, pgsubmission.NewRepository(pool))
			if err := update.UpdateCharacterSheet(ctx, original.UUID, id, input); err != nil {
				t.Fatal(err)
			}
			got, corrected, err := repo.GetCharacterSheetByUUID(ctx, original.UUID.String())
			if err != nil {
				t.Fatal(err)
			}
			if corrected {
				t.Error("reading the edited sheet should not have to correct the stored balances")
			}
			for _, name := range names {
				before, after := bars[name], got.GetAllStatusBar()[name]
				if tc.lower && before.GetCurrent() <= after.GetMax() {
					t.Fatalf("%s: setup requires a balance above the new limit", name)
				}
				if !tc.lower && before.GetMax() >= after.GetMax() {
					t.Fatalf("%s: setup requires a higher limit", name)
				}
				if after.GetCurrent() != after.GetMax() {
					t.Errorf("%s: before %d/%d, after %d/%d", name, before.GetCurrent(), before.GetMax(), after.GetCurrent(), after.GetMax())
				}
			}
		})
	}
}
