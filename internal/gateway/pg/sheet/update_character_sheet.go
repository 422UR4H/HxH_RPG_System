package sheet

import (
	"context"
	"fmt"
	"time"

	sheetEntity "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
)

func (r *Repository) UpdateCharacterSheet(
	ctx context.Context, sheet *sheetEntity.CharacterSheet,
) error {
	m := charSheetToModel(sheet)
	now := time.Now()

	tx, err := r.q.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx)
	}()

	// A montagem começa com as barras cheias. Preserve cada saldo parcial que
	// ainda cabe no limite novo, lendo a própria linha no UPDATE para incluir
	// dano ou gasto confirmado pela mesa depois da leitura da ficha.
	const sheetQuery = `
		UPDATE character_sheets SET
			category_name = $1, curr_hex_value = $2, talent_exp = $3,
			level = $4, points = $5, talent_lvl = $6, physicals_lvl = $7, mentals_lvl = $8, spirituals_lvl = $9, skills_lvl = $10,
			health_min_pts = $11, health_curr_pts = CASE
				WHEN health_curr_pts < health_max_pts AND health_curr_pts <= $13 THEN health_curr_pts
				ELSE $12 END, health_max_pts = $13,
			stamina_min_pts = $14, stamina_curr_pts = CASE
				WHEN stamina_curr_pts < stamina_max_pts AND stamina_curr_pts <= $16 THEN stamina_curr_pts
				ELSE $15 END, stamina_max_pts = $16,
			aura_min_pts = $17, aura_curr_pts = CASE
				WHEN aura_curr_pts < aura_max_pts AND aura_curr_pts <= $19 THEN aura_curr_pts
				ELSE $18 END, aura_max_pts = $19,
			resistance_pts = $20, strength_pts = $21, agility_pts = $22, celerity_pts = $23, flexibility_pts = $24, dexterity_pts = $25, sense_pts = $26, constitution_pts = $27,
			resilience_pts = $28, adaptability_pts = $29, judgment_pts = $30, creativity_pts = $31, resilience_exp = $32, adaptability_exp = $33, judgment_exp = $34, creativity_exp = $35,
			vitality_exp = $36, energy_exp = $37, defense_exp = $38, force_exp = $39, grab_exp = $40, charge_exp = $41, quickness_exp = $42, accelerate_exp = $43, brake_exp = $44,
			legerity_exp = $45, repel_exp = $46, feint_exp = $47, acrobatics_exp = $48, evasion_exp = $49, sneak_exp = $50, reflex_exp = $51, accuracy_exp = $52, stealth_exp = $53,
			vision_exp = $54, hearing_exp = $55, smell_exp = $56, tact_exp = $57, taste_exp = $58, heal_exp = $59, breath_exp = $60, tenacity_exp = $61,
			focus_exp = $62, will_power_exp = $63, self_knowledge_exp = $64, coa_exp = $65, mop_exp = $66, aop_exp = $67,
			ten_exp = $68, zetsu_exp = $69, ren_exp = $70, gyo_exp = $71, shu_exp = $72, kou_exp = $73, ken_exp = $74, ryu_exp = $75, in_exp = $76, en_exp = $77,
			reinforcement_exp = $78, transmutation_exp = $79, materialization_exp = $80, specialization_exp = $81, manipulation_exp = $82, emission_exp = $83,
			char_exp = $84,
			updated_at = $85
		WHERE uuid = $86 AND (player_uuid = $87 OR master_uuid = $88)
	`

	result, err := tx.Exec(ctx, sheetQuery,
		m.CategoryName, m.CurrHexValue, m.TalentExp,
		m.Level, m.Points, m.TalentLvl, m.PhysicalsLvl, m.MentalsLvl, m.SpiritualsLvl, m.SkillsLvl,
		m.Health.Min, m.Health.Curr, m.Health.Max,
		m.Stamina.Min, m.Stamina.Curr, m.Stamina.Max,
		m.Aura.Min, m.Aura.Curr, m.Aura.Max,
		m.ResistancePts, m.StrengthPts, m.AgilityPts, m.CelerityPts, m.FlexibilityPts, m.DexterityPts, m.SensePts, m.ConstitutionPts,
		m.ResiliencePts, m.AdaptabilityPts, m.JudgmentPts, m.CreativityPts, m.ResilienceExp, m.AdaptabilityExp, m.JudgmentExp, m.CreativityExp,
		m.VitalityExp, m.EnergyExp, m.DefenseExp, m.ForceExp, m.GrabExp, m.ChargeExp, m.QuicknessExp, m.AccelerateExp, m.BrakeExp,
		m.LegerityExp, m.RepelExp, m.FeintExp, m.AcrobaticsExp, m.EvasionExp, m.SneakExp, m.ReflexExp, m.AccuracyExp, m.StealthExp,
		m.VisionExp, m.HearingExp, m.SmellExp, m.TactExp, m.TasteExp, m.HealExp, m.BreathExp, m.TenacityExp,
		m.FocusExp, m.WillPowerExp, m.SelfKnowledgeExp, m.CoaExp, m.MopExp, m.AopExp,
		m.TenExp, m.ZetsuExp, m.RenExp, m.GyoExp, m.ShuExp, m.KouExp, m.KenExp, m.RyuExp, m.InExp, m.EnExp,
		m.ReinforcementExp, m.TransmutationExp, m.MaterializationExp, m.SpecializationExp, m.ManipulationExp, m.EmissionExp,
		m.CharExp,
		now, m.UUID, m.PlayerUUID, m.MasterUUID,
	)
	if err != nil {
		return fmt.Errorf("failed to update character sheet: %w", err)
	}

	if result.RowsAffected() == 0 {
		return repository.ErrCharacterSheetNotFound
	}

	// Update profile
	const profileQuery = `
		UPDATE character_profiles SET
			nickname = $1, fullname = $2, alignment = $3, character_class = $4,
			long_description = $5, brief_description = $6, birthday = $7, age = $8,
			updated_at = $9
		WHERE character_sheet_uuid = $10
	`
	_, err = tx.Exec(ctx, profileQuery,
		m.Profile.NickName, m.Profile.FullName, m.Profile.Alignment, m.Profile.CharacterClass,
		m.Profile.Description, m.Profile.BriefDescription, m.Profile.Birthday, m.Profile.Age,
		now,
		m.UUID,
	)
	if err != nil {
		return fmt.Errorf("failed to update character profile: %w", err)
	}

	// Delete and recreate proficiencies
	const deleteProficienciesQuery = `
		DELETE FROM proficiencies WHERE character_sheet_uuid = $1
	`
	_, err = tx.Exec(ctx, deleteProficienciesQuery, m.UUID)
	if err != nil {
		return fmt.Errorf("failed to delete proficiencies: %w", err)
	}

	const proficienciesQuery = `
		INSERT INTO proficiencies (character_sheet_uuid, weapon, exp)
		VALUES ($1, $2, $3)
	`
	for _, proficiency := range m.Proficiencies {
		_, err = tx.Exec(ctx, proficienciesQuery, m.UUID, proficiency.Weapon, proficiency.Exp)
		if err != nil {
			return fmt.Errorf("failed to save proficiency %s: %w", proficiency.Weapon, err)
		}
	}

	// Delete and recreate joint proficiencies
	const deleteJointProficienciesQuery = `
		DELETE FROM joint_proficiencies WHERE character_sheet_uuid = $1
	`
	_, err = tx.Exec(ctx, deleteJointProficienciesQuery, m.UUID)
	if err != nil {
		return fmt.Errorf("failed to delete joint proficiencies: %w", err)
	}

	const jointProficienciesQuery = `
		INSERT INTO joint_proficiencies (character_sheet_uuid, name, weapons, exp)
		VALUES ($1, $2, $3, $4)
	`
	for _, jointProficiency := range m.JointProficiencies {
		_, err = tx.Exec(ctx, jointProficienciesQuery, m.UUID, jointProficiency.Name, jointProficiency.Weapons, jointProficiency.Exp)
		if err != nil {
			return fmt.Errorf("failed to save joint proficiency %s: %w", jointProficiency.Name, err)
		}
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}
