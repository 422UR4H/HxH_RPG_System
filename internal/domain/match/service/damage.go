package service

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/item"
)

// unarmed is what "no weapon" resolves to. The catalogue already carries a Fist entry
// (D6 + D6 + D4, flat damage 0), so bare hands are a weapon like any other instead of a
// branch everything downstream has to remember.
const unarmed = enum.Fist

// WeaponDice returns the dice a weapon rolls for damage.
//
// This is the second family of roll in the system, and it is NOT MatchRules.DiceSet. The
// test set (hit, skill, actionSpeed) is 2 D10 for everyone; damage comes from the weapon —
// a Sword is D10 + D4, a Rifle is D12 + D10.
func WeaponDice(name *enum.WeaponName, cat *item.WeaponsManager) ([]enum.DieSides, error) {
	w, err := lookupWeapon(name, cat)
	if err != nil {
		return nil, err
	}
	raw := w.GetDice()
	sides := make([]enum.DieSides, 0, len(raw))
	for _, d := range raw {
		sides = append(sides, enum.DieSides(d))
	}
	return sides, nil
}

// RawDamage is the weapon's rolled dice plus its flat damage bonus plus the attacker's Force.
//
// Force is the skill that measures damage, and it is NOT selectable: the weapon is what deals
// the damage, and the player does not choose which skill measures it. The master does not swap
// it either: see actorDamageSkill.
//
// The hit margin deliberately does NOT enter here. Product owner: "it will not add into the
// damage, at least not for now, because this system is already very punishing." It is the
// one place in the system where a margin does not circulate, and that is on purpose —
// revisiting it is a post-MVP playtest question, not a TODO.
func RawDamage(dice []int, name *enum.WeaponName, cat *item.WeaponsManager, force int) (int, error) {
	w, err := lookupWeapon(name, cat)
	if err != nil {
		return 0, err
	}
	total := w.GetDamage() + force
	for _, d := range dice {
		total += d
	}
	return total, nil
}

// DefenseInput is everything the applicable-defense rules read.
type DefenseInput struct {
	AttackWeapon  *enum.WeaponName // nil = unarmed attack
	DefenseWeapon *enum.WeaponName // nil = bare-handed defense
	Defended      bool             // whether the target's defense actually succeeded
	Total         int              // total do teste de Defesa
}

// DefenseOutcome is what a defense does to the raw damage.
type DefenseOutcome struct {
	Amount         int  // subtracted from the raw damage
	BlocksEntirely bool // nothing passes through at all
}

// ApplicableDefense separa a redução deste alvo da defesa da arma que diminui o
// golpe que segue na cadeia. Sem tipos de dano, mãos nuas não reduzem ataque armado.
func ApplicableDefense(in DefenseInput) DefenseOutcome {
	if !in.Defended {
		return DefenseOutcome{}
	}
	if in.AttackWeapon == nil || *in.AttackWeapon == unarmed {
		return DefenseOutcome{Amount: max(0, in.Total)}
	}
	return DefenseOutcome{BlocksEntirely: in.DefenseWeapon != nil && *in.DefenseWeapon != unarmed}
}

// Split separa o dano recebido do que volta. O bloqueio com arma não gera excedente.
func (d DefenseOutcome) Split(raw int) (taken, excess int) {
	if d.BlocksEntirely {
		return 0, 0
	}
	return SplitDamage(raw, d.Amount)
}

func lookupWeapon(name *enum.WeaponName, cat *item.WeaponsManager) (item.Weapon, error) {
	n := unarmed
	if name != nil {
		n = *name
	}
	return cat.Get(n)
}

// SplitDamage preserva o excedente da redução para o golpe que volta.
func SplitDamage(raw, reduction int) (taken, excess int) {
	return max(0, raw-reduction), max(0, reduction-raw)
}

// ReturnDamage aplica o crítico do acerto antes da Defesa de quem bateu.
func ReturnDamage(excess int, hit RollOutcome) int {
	switch {
	case hit.IsCritical:
		return excess / 2
	case hit.IsCriticalFailure:
		return excess * 2
	default:
		return excess
	}
}
