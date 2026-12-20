// internal/gateway/pg/sheet/read_character_sheet.go
package sheet

import (
	"context"
	"errors"
	"fmt"
	"math"

	charactersheet "github.com/422UR4H/HxH_RPG_System/internal/application/character_sheet"
	csEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/proficiency"
	sheetEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) GetCharacterSheetByUUID(
	ctx context.Context, uuid string,
) (*sheetEntity.CharacterSheet, bool, error) {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			// TODO: maybe throws other error
			panic(p)
		}
		_ = tx.Rollback(ctx)
	}()

	const query = `
		SELECT
			cs.id, cs.uuid, cs.player_uuid, cs.master_uuid, cs.campaign_uuid,
			cs.category_name, cs.curr_hex_value, cs.talent_exp,
			cs.health_min_pts, cs.health_curr_pts, cs.health_max_pts,
			cs.stamina_min_pts, cs.stamina_curr_pts, cs.stamina_max_pts,
			cs.aura_min_pts, cs.aura_curr_pts, cs.aura_max_pts,
			cs.resistance_pts, cs.strength_pts, cs.agility_pts, cs.celerity_pts, cs.flexibility_pts, cs.dexterity_pts, cs.sense_pts, cs.constitution_pts,
			cs.resilience_pts, cs.adaptability_pts, cs.judgment_pts, cs.creativity_pts, cs.resilience_exp, cs.adaptability_exp, cs.judgment_exp, cs.creativity_exp,
			cs.vitality_exp, cs.energy_exp, cs.defense_exp, cs.force_exp, cs.grab_exp, cs.charge_exp, cs.quickness_exp, cs.accelerate_exp, cs.brake_exp,
			cs.legerity_exp, cs.repel_exp, cs.feint_exp, cs.acrobatics_exp, cs.evasion_exp, cs.sneak_exp, cs.reflex_exp, cs.accuracy_exp, cs.stealth_exp,
			cs.vision_exp, cs.hearing_exp, cs.smell_exp, cs.tact_exp, cs.taste_exp, cs.heal_exp, cs.breath_exp, cs.tenacity_exp,
			cs.focus_exp, cs.will_power_exp, cs.self_knowledge_exp, cs.coa_exp, cs.mop_exp, cs.aop_exp,
			cs.ten_exp, cs.zetsu_exp, cs.ren_exp, cs.gyo_exp, cs.shu_exp, cs.kou_exp, cs.ken_exp, cs.ryu_exp, cs.in_exp, cs.en_exp,
			cs.reinforcement_exp, cs.transmutation_exp, cs.materialization_exp, cs.specialization_exp, cs.manipulation_exp, cs.emission_exp,
			cs.created_at, cs.updated_at,
			cp.uuid, cp.nickname, cp.fullname, COALESCE(cp.alignment, ''), cp.character_class, COALESCE(cp.long_description, ''), COALESCE(cp.brief_description, ''), cp.birthday, cp.age,
			cp.avatar_url, cp.cover_url,
			cp.created_at, cp.updated_at
		FROM character_sheets cs
		JOIN character_profiles cp ON cs.uuid = cp.character_sheet_uuid
		WHERE cs.uuid = $1
	`
	row := tx.QueryRow(ctx, query, uuid)

	var m model.CharacterSheet
	var profile model.CharacterProfile

	err = row.Scan(
		&m.ID, &m.UUID, &m.PlayerUUID, &m.MasterUUID, &m.CampaignUUID,
		&m.CategoryName, &m.CurrHexValue, &m.TalentExp,
		&m.Health.Min, &m.Health.Curr, &m.Health.Max,
		&m.Stamina.Min, &m.Stamina.Curr, &m.Stamina.Max,
		&m.Aura.Min, &m.Aura.Curr, &m.Aura.Max,
		&m.ResistancePts, &m.StrengthPts, &m.AgilityPts, &m.CelerityPts, &m.FlexibilityPts, &m.DexterityPts, &m.SensePts, &m.ConstitutionPts,
		&m.ResiliencePts, &m.AdaptabilityPts, &m.JudgmentPts, &m.CreativityPts, &m.ResilienceExp, &m.AdaptabilityExp, &m.JudgmentExp, &m.CreativityExp,
		&m.VitalityExp, &m.EnergyExp, &m.DefenseExp, &m.ForceExp, &m.GrabExp, &m.ChargeExp, &m.QuicknessExp, &m.AccelerateExp, &m.BrakeExp,
		&m.LegerityExp, &m.RepelExp, &m.FeintExp, &m.AcrobaticsExp, &m.EvasionExp, &m.SneakExp, &m.ReflexExp, &m.AccuracyExp, &m.StealthExp,
		&m.VisionExp, &m.HearingExp, &m.SmellExp, &m.TactExp, &m.TasteExp, &m.HealExp, &m.BreathExp, &m.TenacityExp,
		&m.FocusExp, &m.WillPowerExp, &m.SelfKnowledgeExp, &m.CoaExp, &m.MopExp, &m.AopExp,
		&m.TenExp, &m.ZetsuExp, &m.RenExp, &m.GyoExp, &m.ShuExp, &m.KouExp, &m.KenExp, &m.RyuExp, &m.InExp, &m.EnExp,
		&m.ReinforcementExp, &m.TransmutationExp, &m.MaterializationExp, &m.SpecializationExp, &m.ManipulationExp, &m.EmissionExp,
		&m.CreatedAt, &m.UpdatedAt,
		&profile.UUID, &profile.NickName, &profile.FullName, &profile.Alignment, &profile.CharacterClass, &profile.Description, &profile.BriefDescription, &profile.Birthday, &profile.Age,
		&profile.AvatarURL, &profile.CoverURL,
		&profile.CreatedAt, &profile.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, charactersheet.ErrCharacterSheetNotFound
		}
		return nil, false, fmt.Errorf("failed to fetch character sheet: %w", err)
	}
	m.Profile = profile

	const proficienciesQuery = `
		SELECT weapon, exp
		FROM proficiencies
		WHERE character_sheet_uuid = $1
	`
	rows, err := tx.Query(ctx, proficienciesQuery, uuid)
	if err != nil {
		return nil, false, fmt.Errorf("failed to fetch proficiencies: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var prof model.Proficiency
		if err := rows.Scan(&prof.Weapon, &prof.Exp); err != nil {
			return nil, false, fmt.Errorf("failed to scan proficiency: %w", err)
		}
		m.Proficiencies = append(m.Proficiencies, prof)
	}

	const jointProficienciesQuery = `
		SELECT name, weapons, exp
		FROM joint_proficiencies
		WHERE character_sheet_uuid = $1
	`
	rows, err = tx.Query(ctx, jointProficienciesQuery, uuid)
	if err != nil {
		return nil, false, fmt.Errorf("failed to fetch joint proficiencies: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var jointProf model.JointProficiency
		if err := rows.Scan(&jointProf.Name, &jointProf.Weapons, &jointProf.Exp); err != nil {
			return nil, false, fmt.Errorf("failed to scan joint proficiency: %w", err)
		}
		m.JointProficiencies = append(m.JointProficiencies, jointProf)
	}

	if err = tx.Commit(ctx); err != nil {
		return nil, false, fmt.Errorf("failed to commit transaction: %w", err)
	}

	domainProfile := modelToProfile(&m.Profile)
	categoryName := (*enum.CategoryName)(&m.CategoryName)
	factory := sheetEntity.NewCharacterSheetFactory()
	charSheet, err := factory.Build(
		m.PlayerUUID,
		m.MasterUUID,
		m.CampaignUUID,
		*domainProfile,
		m.CurrHexValue,
		categoryName,
		nil,
	)
	if err != nil {
		return nil, false, fmt.Errorf("failed to build character sheet entity: %w", err)
	}

	if m.Profile.CharacterClass != "" {
		charClass, err := enum.CharacterClassNameFrom(m.Profile.CharacterClass)
		if err != nil {
			return nil, false, err
		}
		if err := charSheet.AddDryCharacterClass(&charClass); err != nil {
			return nil, false, err
		}
	}

	wasCorrected, err := wrap(charSheet, &m)
	if err != nil {
		return nil, false, err
	}
	return charSheet, wasCorrected, nil
}

func (r *Repository) GetCharacterSheetPlayerUUID(
	ctx context.Context, sheet_uuid uuid.UUID,
) (uuid.UUID, error) {
	const query = `
		SELECT player_uuid
		FROM character_sheets
		WHERE uuid = $1
	`
	var playerUUID uuid.UUID
	err := r.q.QueryRow(ctx, query, sheet_uuid).Scan(&playerUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, repository.ErrCharacterSheetNotFound
		}
		return uuid.Nil, fmt.Errorf("failed to fetch character sheet player UUID: %w", err)
	}
	return playerUUID, nil
}

func (r *Repository) ListCharacterSheetsByPlayerUUID(
	ctx context.Context, playerUUID string,
) ([]csEntity.Summary, error) {
	const query = `
		SELECT
			cs.id, cs.uuid, cs.player_uuid, cs.master_uuid, cs.campaign_uuid,
			cs.category_name, cs.curr_hex_value,
			COALESCE(cs.level, 0), COALESCE(cs.points, 0),
			-- char_exp is a denormalized copy for summary responses; do NOT use for game logic.
			COALESCE(cs.char_exp, 0),
			COALESCE(cs.talent_lvl, 0), COALESCE(cs.skills_lvl, 0),
			COALESCE(cs.physicals_lvl, 0), COALESCE(cs.mentals_lvl, 0), COALESCE(cs.spirituals_lvl, 0),
			COALESCE(cs.health_min_pts, 0), COALESCE(cs.health_curr_pts, 0), COALESCE(cs.health_max_pts, 0),
			COALESCE(cs.stamina_min_pts, 0), COALESCE(cs.stamina_curr_pts, 0), COALESCE(cs.stamina_max_pts, 0),
			COALESCE(cs.aura_min_pts, 0), COALESCE(cs.aura_curr_pts, 0), COALESCE(cs.aura_max_pts, 0),
			cs.story_start_at, cs.story_current_at, cs.dead_at,
			cs.created_at, cs.updated_at,
			cp.nickname, cp.fullname, cp.alignment, cp.character_class, cp.birthday,
			cp.avatar_url, cp.cover_url
		FROM character_sheets cs
		JOIN character_profiles cp ON cs.uuid = cp.character_sheet_uuid
		WHERE cs.player_uuid = $1
		ORDER BY cp.nickname ASC
	`
	rows, err := r.q.Query(ctx, query, playerUUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list character sheets: %w", err)
	}
	defer rows.Close()

	var out []csEntity.Summary
	for rows.Next() {
		var s csEntity.Summary
		err := rows.Scan(
			&s.ID, &s.UUID, &s.PlayerUUID, &s.MasterUUID, &s.CampaignUUID,
			&s.CategoryName, &s.CurrHexValue,
			&s.Level, &s.Points, &s.CharExp, &s.TalentLvl, &s.SkillsLvl,
			&s.PhysicalsLvl, &s.MentalsLvl, &s.SpiritualsLvl,
			&s.Health.Min, &s.Health.Curr, &s.Health.Max,
			&s.Stamina.Min, &s.Stamina.Curr, &s.Stamina.Max,
			&s.Aura.Min, &s.Aura.Curr, &s.Aura.Max,
			&s.StoryStartAt, &s.StoryCurrentAt, &s.DeadAt,
			&s.CreatedAt, &s.UpdatedAt,
			&s.NickName, &s.FullName, &s.Alignment, &s.CharacterClass, &s.Birthday,
			&s.AvatarURL, &s.CoverURL,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan character sheet summary: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}
	return out, nil
}

func (r *Repository) GetCharacterSheetRelationshipUUIDs(
	ctx context.Context, sheet_uuid uuid.UUID,
) (csEntity.RelationshipUUIDs, error) {
	const query = `
		SELECT player_uuid, master_uuid, campaign_uuid
		FROM character_sheets
		WHERE uuid = $1
	`
	var rel csEntity.RelationshipUUIDs
	err := r.q.QueryRow(ctx, query, sheet_uuid).Scan(
		&rel.PlayerUUID,
		&rel.MasterUUID,
		&rel.CampaignUUID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return csEntity.RelationshipUUIDs{}, charactersheet.ErrCharacterSheetNotFound
		}
		return csEntity.RelationshipUUIDs{},
			fmt.Errorf("failed to fetch character sheet relationship UUIDs: %w", err)
	}
	return rel, nil
}

// modelToProfile converts a pg/model CharacterProfile to the domain entity profile.
func modelToProfile(profile *model.CharacterProfile) *sheetEntity.CharacterProfile {
	return &sheetEntity.CharacterProfile{
		NickName:         profile.NickName,
		FullName:         profile.FullName,
		Alignment:        profile.Alignment,
		Description:      profile.Description,
		BriefDescription: profile.BriefDescription,
		Birthday:         profile.Birthday,
		Age:              profile.Age,
		AvatarURL:        profile.AvatarURL,
		CoverURL:         profile.CoverURL,
	}
}

// wrap populates charSheet with experience and status values from the DB model.
func wrap(charSheet *sheetEntity.CharacterSheet, m *model.CharacterSheet) (wasCorrected bool, err error) {
	charSheet.UUID = m.UUID

	// Only primary physical attributes are restored; middle ones (Strength,
	// Celerity, Dexterity, Constitution) are derived from primaries and
	// recalculated automatically by the domain entity.
	// Use ReconstructPrimaryPhysicalPoints (no capacity validation) because
	// AddDryCharacterClass does not apply ability levels, so physLvl=0 here.
	physicalPrimaryAttrs := map[enum.AttributeName]int{
		enum.Resistance:  m.ResistancePts,
		enum.Agility:     m.AgilityPts,
		enum.Flexibility: m.FlexibilityPts,
		enum.Sense:       m.SensePts,
	}
	for name, points := range physicalPrimaryAttrs {
		if points == 0 {
			continue
		}
		if err := charSheet.ReconstructPrimaryPhysicalPoints(name, points); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreasePhysAttrPts, name, err)
		}
	}

	mentalPrimaryAttrs := map[enum.AttributeName]int{
		enum.Resilience:   m.ResiliencePts,
		enum.Adaptability: m.AdaptabilityPts,
		enum.Judgment:     m.JudgmentPts,
		enum.Creativity:   m.CreativityPts,
	}
	for name, points := range mentalPrimaryAttrs {
		if points == 0 {
			continue
		}
		if err := charSheet.ReconstructPrimaryMentalPoints(name, points); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreaseMentalExp, name, err)
		}
	}

	mentalExps := map[enum.AttributeName]int{
		enum.Resilience:   m.ResilienceExp,
		enum.Adaptability: m.AdaptabilityExp,
		enum.Judgment:     m.JudgmentExp,
		enum.Creativity:   m.CreativityExp,
	}
	for name, exp := range mentalExps {
		if exp == 0 {
			continue
		}
		if err := charSheet.IncreaseExpForMentals(experience.NewUpgradeCascade(exp), name); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreaseMentalExp, name, err)
		}
	}

	physicalSkills := map[enum.SkillName]int{
		enum.Vitality:   m.VitalityExp,
		enum.Energy:     m.EnergyExp,
		enum.Defense:    m.DefenseExp,
		enum.Force:      m.ForceExp,
		enum.Grab:       m.GrabExp,
		enum.Charge:     m.ChargeExp,
		enum.Quickness:  m.QuicknessExp,
		enum.Accelerate: m.AccelerateExp,
		enum.Brake:      m.BrakeExp,
		enum.Legerity:   m.LegerityExp,
		enum.Repel:      m.RepelExp,
		enum.Feint:      m.FeintExp,
		enum.Acrobatics: m.AcrobaticsExp,
		enum.Evasion:    m.EvasionExp,
		enum.Sneak:      m.SneakExp,
		enum.Reflex:     m.ReflexExp,
		enum.Accuracy:   m.AccuracyExp,
		enum.Stealth:    m.StealthExp,
		enum.Vision:     m.VisionExp,
		enum.Hearing:    m.HearingExp,
		enum.Smell:      m.SmellExp,
		enum.Tact:       m.TactExp,
		enum.Taste:      m.TasteExp,
		enum.Heal:       m.HealExp,
		enum.Breath:     m.BreathExp,
		enum.Tenacity:   m.TenacityExp,
	}
	for name, exp := range physicalSkills {
		if exp == 0 {
			continue
		}
		if err := charSheet.IncreaseExpForSkill(experience.NewUpgradeCascade(exp), name); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreaseSkillExp, name, err)
		}
	}

	spiritualSkills := map[enum.SkillName]int{
		enum.Focus:         m.FocusExp,
		enum.WillPower:     m.WillPowerExp,
		enum.SelfKnowledge: m.SelfKnowledgeExp,
		enum.Coa:           m.CoaExp,
		enum.Mop:           m.MopExp,
		enum.Aop:           m.AopExp,
	}
	for name, exp := range spiritualSkills {
		if exp == 0 {
			continue
		}
		if err := charSheet.IncreaseExpForSkill(experience.NewUpgradeCascade(exp), name); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreaseSkillExp, name, err)
		}
	}

	spiritualPrinciples := map[enum.PrincipleName]int{
		enum.Ten:   m.TenExp,
		enum.Zetsu: m.ZetsuExp,
		enum.Ren:   m.RenExp,
		enum.Gyo:   m.GyoExp,
		enum.Shu:   m.ShuExp,
		enum.Kou:   m.KouExp,
		enum.Ken:   m.KenExp,
		enum.Ryu:   m.RyuExp,
		enum.In:    m.InExp,
		enum.En:    m.EnExp,
	}
	for name, exp := range spiritualPrinciples {
		if exp == 0 {
			continue
		}
		if err := charSheet.IncreaseExpForPrinciple(experience.NewUpgradeCascade(exp), name); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreasePrincipleExp, name, err)
		}
	}

	spiritualCategories := map[enum.CategoryName]int{
		enum.Reinforcement:   m.ReinforcementExp,
		enum.Transmutation:   m.TransmutationExp,
		enum.Materialization: m.MaterializationExp,
		enum.Specialization:  m.SpecializationExp,
		enum.Manipulation:    m.ManipulationExp,
		enum.Emission:        m.EmissionExp,
	}
	for name, exp := range spiritualCategories {
		if exp == 0 {
			continue
		}
		if err := charSheet.IncreaseExpForCategory(experience.NewUpgradeCascade(exp), name); err != nil {
			return false, fmt.Errorf("%w %s: %v", sheetEntity.ErrFailedToIncreaseCategoryExp, name, err)
		}
	}

	physSkExp, err := charSheet.GetPhysSkillExpReference()
	if err != nil {
		return false, sheetEntity.ErrFailedToGetPhysSkillExpRef
	}
	expTable := experience.NewExpTable(sheetEntity.PHYSICAL_SKILLS_COEFF)
	newExp := experience.NewExperience(expTable)
	for _, prof := range m.Proficiencies {
		domainProf := proficiency.NewProficiency(
			enum.WeaponName(prof.Weapon), *newExp, physSkExp,
		)
		if err := charSheet.AddCommonProficiency(enum.WeaponName(prof.Weapon), domainProf); err != nil {
			return false, fmt.Errorf("%w: %v", sheetEntity.ErrFailedToAddCommonProficiency, err)
		}
		if err := charSheet.IncreaseExpForProficiency(
			experience.NewUpgradeCascade(prof.Exp), enum.WeaponName(prof.Weapon),
		); err != nil {
			return false, fmt.Errorf("%w: %v", sheetEntity.ErrFailedToIncreaseProficiencyExp, err)
		}
	}

	for _, jointProf := range m.JointProficiencies {
		weapons := []enum.WeaponName{}
		for _, weapon := range jointProf.Weapons {
			weapons = append(weapons, enum.WeaponName(weapon))
		}
		domainJointProf := proficiency.NewJointProficiency(
			*newExp, jointProf.Name, weapons,
		)
		if err := charSheet.AddJointProficiency(domainJointProf); err != nil {
			return false, fmt.Errorf("%w: %v", sheetEntity.ErrFailedToAddJointProficiency, err)
		}
		// TODO: implement for create and add here too
		if jointProf.Exp > 0 {
			if err := charSheet.IncreaseExpForJointProficiency(
				experience.NewUpgradeCascade(jointProf.Exp), jointProf.Name,
			); err != nil {
				return false, fmt.Errorf("%w: %v", sheetEntity.ErrFailedToIncreaseJointProfExp, err)
			}
		}
	}

	charSheet.IncreaseExpForTalent(m.TalentExp)

	// Normalization runs after full restoration so that GetMaxOfStatus reflects
	// the final domain-computed max (including proficiency bonuses). Running it
	// mid-wrap causes Upgrade() calls from proficiency restoration to undo the
	// SetCurrStatus correction (curr==max triggers curr=newMaxVal in Upgrade).
	type statusEntry struct {
		name   enum.StatusName
		curr   int
		oldMax int
	}
	for _, e := range []statusEntry{
		{enum.Health, m.Health.Curr, m.Health.Max},
		{enum.Stamina, m.Stamina.Curr, m.Stamina.Max},
		{enum.Aura, m.Aura.Curr, m.Aura.Max},
	} {
		newMax, err := charSheet.GetMaxOfStatus(e.name)
		if err != nil {
			return false, fmt.Errorf("%w (%s): %v", sheetEntity.ErrFailedToGetStatus, e.name, err)
		}
		minVal, err := charSheet.GetMinOfStatus(e.name)
		if err != nil {
			return false, fmt.Errorf("%w (%s): %v", sheetEntity.ErrFailedToGetStatus, e.name, err)
		}
		corrected, correctionApplied := normalizeStatus(e.curr, e.oldMax, newMax, minVal)
		if correctionApplied {
			wasCorrected = true
		}
		if newMax == 0 {
			if e.name != enum.Aura {
				fmt.Printf("TODO(logger): status normalized anomaly: newMax is 0, curr %d not corrected\n", e.curr)
			}
			continue
		}
		if err := charSheet.SetCurrStatus(e.name, corrected); err != nil {
			return false, fmt.Errorf("%w (%s): %v", sheetEntity.ErrFailedToSetStatus, e.name, err)
		}
	}
	return wasCorrected, nil
}

func (r *Repository) GetCharacterSheetNick(ctx context.Context, sheetUUID uuid.UUID) (string, error) {
	const query = `
		SELECT nickname
		FROM character_profiles
		WHERE character_sheet_uuid = $1
	`
	var nick string
	err := r.q.QueryRow(ctx, query, sheetUUID).Scan(&nick)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", repository.ErrCharacterSheetNotFound
		}
		return "", fmt.Errorf("failed to fetch character sheet nickname: %w", err)
	}
	return nick, nil
}

func (r *Repository) ExistsCharacterWithNick(ctx context.Context, nick string) (bool, error) {
	const query = `
		SELECT EXISTS (
			SELECT 1
			FROM character_profiles
			WHERE nickname = $1
		)
	`
	var exists bool
	err := r.q.QueryRow(ctx, query, nick).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("failed to check if character profile exists by nickname: %w", err)
	}
	return exists, nil
}

func (r *Repository) CountCharactersByPlayerUUID(ctx context.Context, playerUUID uuid.UUID) (int, error) {
	tx, err := r.q.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx)
	}()

	const query = `
		SELECT COUNT(*)
		FROM character_sheets
		WHERE player_uuid = $1
	`
	var count int
	err = tx.QueryRow(ctx, query, playerUUID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("failed to count player character sheets: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit transaction: %w", err)
	}
	return count, nil
}

// normalizeStatus corrects curr when it exceeds the recalculated newMax.
func normalizeStatus(curr, oldMax, newMax, minVal int) (int, bool) {
	if newMax == 0 {
		return curr, false
	}
	if curr <= newMax {
		return curr, false
	}
	if oldMax <= 0 {
		fmt.Printf("TODO(logger): status normalized (fallback): curr %d → new_max %d\n", curr, newMax)
		return newMax, true
	}
	corrected := int(math.Round(float64(newMax) * float64(curr) / float64(oldMax)))
	corrected = max(minVal, min(newMax, corrected))
	fmt.Printf("TODO(logger): status normalized: curr %d → %d (old_max: %d, new_max: %d)\n", curr, corrected, oldMax, newMax)
	return corrected, true
}
