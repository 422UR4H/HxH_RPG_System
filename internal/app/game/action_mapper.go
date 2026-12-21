package game

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

// buildAction maps an ActionPayload received from the WebSocket client to an Action domain
// entity.
//
// actorCharID is the acting CHARACTER's sheet UUID, taken from the payload by the caller and
// checked against the authenticated player by the session. The combat entity is the
// character: one person drives several of them.
//
// The mapper never rolls. The dice fall in MatchSession the moment the action is accepted,
// so a payload that is rejected costs nothing and an accepted one is rolled exactly once.
func buildAction(actorCharID uuid.UUID, p ActionPayload) (*action.Action, error) {
	skills, err := buildSkills(p.Skills)
	if err != nil {
		return nil, err
	}

	feint, err := buildRollCheck(p.Feint)
	if err != nil {
		return nil, err
	}

	var move *action.Move
	if p.Move != nil {
		category, moveSkill, err := moveSpeedSkill(p.Move.Category)
		if err != nil {
			return nil, err
		}
		moveCharge, err := buildRollCheck(p.Move.Charge)
		if err != nil {
			return nil, err
		}
		move = &action.Move{
			Category: category,
			// From is NOT read off the payload (B6, spec §4.3 "B5, B6 e B10"): the server
			// owns the board, so whatever the client declared here is parsed, then discarded.
			// room.go's enqueue_action arm fills it in afterwards from the actor's own piece
			// position — nil when the actor has none. A reaction's Move goes through this
			// same mapper and gets the same nil; nothing derives a reaction's origin today,
			// since a reaction's movement is applied only at turn close (see applyClosedEscapes
			// / applyMove), never checked against a wall at attach time.
			Position: p.Move.Position,
			// The skill comes from the category, never from the payload. The front shows the
			// tactical move types explicitly; switching Dash to Shift in the bottom sheet
			// switches the skill on its own.
			Speed:  &action.RollCheck{SkillName: moveSkill.String()},
			Charge: moveCharge,
		}
		// FinalSpeed is computed by the engine, never taken from the client.
	}

	var attack *action.Attack
	if p.Attack != nil {
		hit, err := buildRollCheck(&p.Attack.Hit)
		if err != nil {
			return nil, err
		}
		damage, err := buildRollCheck(&p.Attack.Damage)
		if err != nil {
			return nil, err
		}
		charge, err := buildRollCheck(p.Attack.Charge)
		if err != nil {
			return nil, err
		}
		weapon, err := buildWeaponName(p.Attack.Weapon)
		if err != nil {
			return nil, err
		}
		// The hit's skill is ALWAYS Accuracy, whatever the payload named — the same rule
		// actionSpeed follows above, and for the same reason: the player picks a weapon and a
		// target, never the skill the swing is read on. The payload is still VALIDATED by
		// buildRollCheck (an unknown name is refused at the boundary, as it always was); it
		// simply stops deciding.
		//
		// Accuracy is the single default because nothing maps a weapon to a skill yet: the
		// combat catalogue publishes a proficiencyLevel per weapon, but no roll reads it. THIS
		// is the line that changes the day weapon proficiency enters the hit.
		hit.SkillName = enum.Accuracy.String()
		attack = &action.Attack{
			Weapon: weapon,
			Hit:    *hit,
			Damage: *damage,
			Charge: charge,
		}
	}

	var defense *action.Defense
	if p.Defense != nil {
		rc, err := buildRollCheck(&p.Defense.RollCheck)
		if err != nil {
			return nil, err
		}
		weapon, err := buildWeaponName(p.Defense.Weapon)
		if err != nil {
			return nil, err
		}
		defense = &action.Defense{Weapon: weapon, RollCheck: *rc}
	}

	var dodge *action.Dodge
	if p.Dodge != nil {
		rc, err := buildRollCheck(p.Dodge.RollCheck)
		if err != nil {
			return nil, err
		}
		dodge = &action.Dodge{}
		if rc != nil {
			dodge.RollCheck = *rc
		}
		// Derived, like the hit's Accuracy: the dodge is ALWAYS read on Reflex (deriveReflex,
		// reaction_collision.go, reads exactly that name). The payload's name was validated above
		// — an unknown one is still a client bug — and is replaced here, so the front never has
		// to write a skill name to react (front-combat-phases.md §7, item 10).
		dodge.SkillName = enum.Reflex.String()
	}

	var interact *action.Interact
	if p.Interact != nil {
		interact = &action.Interact{Kind: action.InteractKind(p.Interact.Kind)}
	}

	var repel *action.Repel
	if p.Repel != nil {
		rc, err := buildRollCheck(&p.Repel.RollCheck)
		if err != nil {
			return nil, err
		}
		weapon, err := buildWeaponName(p.Repel.Weapon)
		if err != nil {
			return nil, err
		}
		repel = &action.Repel{Weapon: weapon, RollCheck: *rc}
		// Derived for the same reason as the dodge's Reflex: resolveRepel reads Repel by name.
		repel.SkillName = enum.Repel.String()
	}

	var kind action.ReactionKind
	if p.ReactionKind != "" {
		kind, err = action.ReactionKindFrom(p.ReactionKind)
		if err != nil {
			return nil, err
		}
		// RequiredComponents is where each kind's own requirements live — beside Bars() and
		// Displaces() — so this is enforcement, not a second copy of the rule. A reaction
		// missing one of its required components is a client bug: refused here, the same way
		// an unsupported move category is, rather than let through to derive against an empty
		// RollCheck deep in the resolver.
		for _, c := range kind.RequiredComponents() {
			switch c {
			case action.ComponentDodge:
				if dodge == nil {
					return nil, errtext.Sentence("Essa reação precisa de uma esquiva.")
				}
			case action.ComponentMove:
				if p.Move == nil {
					return nil, errtext.Sentence("Essa reação precisa de um movimento.")
				}
				// Displaces() says THAT it moves; RequiredMoveCategory says WITH WHAT. Both
				// live on the kind — this is enforcement, not a second copy of the rule.
				if want, required := kind.RequiredMoveCategory(); required && p.Move.Category != string(want) {
					return nil, errtext.Sentence("Essa reação precisa de outro tipo de movimento.")
				}
			case action.ComponentRepel:
				if repel == nil {
					return nil, errtext.Sentence("Essa reação precisa de um aparo.")
				}
			}
		}
		// The loop above enforces PRESENCE for kinds that require a component; it never
		// forbids one that arrived uninvited. A dodge/closedDodge/nothing reaction is free
		// precisely because it does not displace — so a Move riding along on one of those must
		// be refused HERE, at the door, rather than silently ignored downstream. Silence is what
		// let a free dodge carrying a Dash displace the piece on open_reaction before this check
		// existed: nothing rejected the extra field, so it sat on the Action inert until the
		// delivery layer read it. This is a PRESENCE check ("should this kind carry Move at
		// all"), distinct from the move-category check above ("which category must the Move
		// use") — a displacing kind with the wrong category is refused by that one; a
		// non-displacing kind with ANY Move, right category or not, is refused by this one.
		if !kind.Displaces() && p.Move != nil {
			return nil, errtext.Sentence("Essa reação não leva movimento.")
		}
		// Evasion is not a ReactionComponent — it names an entry inside Skills — so the loop
		// above does not cover it. The closed variants need it: without it they derive against
		// an empty RollCheck and end up strictly worse than a plain dodge. The KIND already says
		// the player wants it, so the server adds the entry instead of refusing a payload that
		// forgot it (item 10: the server derives the reactions' skill names). See
		// ReactionKind.RequiresEvasionSkill.
		if kind.RequiresEvasionSkill() {
			hasEvasion := false
			for _, s := range skills {
				if s.SkillName == enum.Evasion.String() {
					hasEvasion = true
					break
				}
			}
			if !hasEvasion {
				ev := enum.Evasion.String()
				skills = append(skills, action.Skill{SkillName: ev, RollCheck: action.RollCheck{SkillName: ev}})
			}
		}
	}

	a := action.NewAction(
		actorCharID, p.TargetID, p.ReactToID,
		skills, action.ActionSpeed{},
		feint, move, attack, defense, dodge, nil, interact,
	)
	a.Repel = repel
	a.ReactionKind = kind
	// actionSpeed is Legerity, and only an action that charges the action bar has one: a pure
	// move (and a move-only escape) is ordered by its moveSpeed alone. Whatever the payload
	// carried is discarded: the player picks a move type or an attack, never the skill behind
	// its speed. ActionSpeedPayload.Bar is likewise ignored — which bar an action pays from is
	// derived from its content by Action.Bars(), never trusted from the client. This runs after
	// Repel and ReactionKind are set because Bars() reads both.
	if a.ChargesActionBar() {
		a.Speed = action.ActionSpeed{RollCheck: action.RollCheck{SkillName: enum.Legerity.String()}}
	}
	return a, nil
}

// buildRollCheck crosses the string→enum boundary for a skill name. An unknown name is a
// client bug and comes back as an error here, where it can still be answered with a WS
// error, instead of contributing a silent zero deep inside the resolver.
func buildRollCheck(p *RollCheckPayload) (*action.RollCheck, error) {
	if p == nil {
		return nil, nil
	}
	if p.SkillName != "" {
		if _, err := enum.SkillNameFrom(p.SkillName); err != nil {
			return nil, err
		}
	}
	return &action.RollCheck{SkillName: p.SkillName}, nil
}

func buildSkills(ps []ActionSkillPayload) ([]action.Skill, error) {
	if len(ps) == 0 {
		return nil, nil
	}
	out := make([]action.Skill, 0, len(ps))
	for _, s := range ps {
		if _, err := enum.SkillNameFrom(s.SkillName); err != nil {
			return nil, err
		}
		out = append(out, action.Skill{
			SkillName:  s.SkillName,
			Difficulty: s.Difficulty,
			RollCheck:  action.RollCheck{SkillName: s.SkillName},
		})
	}
	return out, nil
}

func buildWeaponName(s *string) (*enum.WeaponName, error) {
	if s == nil {
		return nil, nil
	}
	name, err := enum.WeaponNameFrom(*s)
	if err != nil {
		return nil, err
	}
	return &name, nil
}

// moveSpeedSkill maps a movement category to the skill its speed is tested on.
//
//	Dash  (arrancada)            → Accelerate, rolled
//	Shift (controlled step)      → Brake, taken passively (see MatchSession.deriveSpeeds)
//
// enum.MoveCategory has five other values — Back (cait), Roll, Slide, Jump, FlatJump — and
// they are REFUSED here rather than mapped. Their skills belong to the movement slice, which
// is where they will actually be exercised. Mapping them by analogy would work silently and
// wrongly: a leap would cost like a controlled step, and nobody would find out until someone
// complained at the table.
func moveSpeedSkill(raw string) (enum.MoveCategory, enum.SkillName, error) {
	switch enum.MoveCategory(raw) {
	case enum.Dash:
		return enum.Dash, enum.Accelerate, nil
	case enum.Shift:
		return enum.Shift, enum.Brake, nil
	default:
		return "", "", errtext.Sentence("Esse tipo de movimento ainda não existe.")
	}
}

// buildMasterAction maps a MasterActionPayload received from the WebSocket client to a MasterAction domain entity.
// masterUUID is always the authenticated master's UUID — never trusted from the payload.
func buildMasterAction(masterUUID uuid.UUID, p MasterActionPayload) *action.MasterAction {
	_ = masterUUID
	ma := action.NewMasterAction()
	ma.TargetID = p.TargetIDs
	if p.ActionSpeed != nil {
		ma.ActionSpeed = &action.RollCheck{SkillName: p.ActionSpeed.SkillName}
	}
	for _, s := range p.Skills {
		ma.Skills = append(ma.Skills, action.Skill{SkillName: s.SkillName})
	}
	if p.Move != nil {
		// TODO: map Move fully once frontend contract is finalized
		//
		// Only Position is mapped, and on purpose: a master action's move is the master's
		// DRAG (spec §4.3, "Master action de peça"), not a game movement. Category, speed and
		// charge are what make a movement cost bars and roll dice — the drag does neither, so
		// they are ignored even when a client sends them. From is not read either: the server
		// knows where the piece is.
		ma.Move = &action.Move{Position: p.Move.Position}
	}
	// There is no Attack branch here (B9, spec §2): the TODO that used to sit on this line is
	// gone BECAUSE the decision was taken, not because it was forgotten. The master attacks
	// through an NPC, with enqueue_action — room.go's enqueue_master_action arm refuses an
	// "attack" key before it ever reaches this mapper.
	if p.Interact != nil {
		ma.Interact = &action.Interact{Kind: action.InteractKind(p.Interact.Kind)}
	}
	return ma
}

// buildEditAction maps an EditActionPayload received from the WebSocket client to a
// MasterAction domain entity carrying the master's condition edits, crossing the
// string → action.ConditionField boundary the same way buildRollCheck crosses
// string → skill name: an unrecognized field name is refused HERE, as a client bug, rather
// than being let through as an empty ConditionField and surfacing deep inside the session as
// ErrConditionTargetMissing — that error means something different (the master named a real
// field, but this action genuinely does not carry that check), and conflating the two would
// hand back the wrong message for both.
//
// Skills and TargetIDs are mapped too — Task 8's half of this same edit surface — so
// AddMasterAction records the whole edit even though this phase only APPLIES Conditions.
func buildEditAction(p EditActionPayload) (*action.MasterAction, error) {
	ma := action.NewMasterAction()
	ma.ActionID = p.ActionID

	for _, c := range p.Conditions {
		edit := action.ConditionEdit{
			SkillName: c.SkillName,
			Condition: action.RollCondition{
				Bias:        c.Bias,
				Modifier:    c.Modifier,
				Description: c.Description,
			},
		}
		if c.Field != "" {
			field, err := conditionFieldFrom(c.Field)
			if err != nil {
				return nil, err
			}
			edit.Field = field
		}
		ma.Conditions = append(ma.Conditions, edit)
	}

	if p.Skills != nil {
		skills, err := buildSkills(*p.Skills)
		if err != nil {
			return nil, err
		}
		// buildSkills collapses a length-0 input to a nil slice — right for buildAction, where
		// there is no separate "absent" signal to preserve, but wrong here: a present-but-empty
		// *p.Skills means "remove them all," and ApplyMasterAction reads that meaning off
		// ma.Skills != nil. Losing the non-nil-ness here would silently turn "clear the list"
		// into "do not touch it."
		if skills == nil {
			skills = []action.Skill{}
		}
		ma.Skills = skills
	}
	if p.TargetIDs != nil {
		ma.TargetID = *p.TargetIDs
	}
	return ma, nil
}

// conditionFieldFrom crosses the string → action.ConditionField boundary. An unrecognized name
// is a client bug — refused here, the same way an unknown skill name is in buildRollCheck —
// rather than reaching the session as an empty ConditionField.
func conditionFieldFrom(s string) (action.ConditionField, error) {
	switch action.ConditionField(s) {
	case action.FieldSpeed, action.FieldHit, action.FieldDamage, action.FieldDodge,
		action.FieldDefense, action.FieldRepel, action.FieldFeint, action.FieldMoveSpeed:
		return action.ConditionField(s), nil
	default:
		return "", errtext.Sentence("Essa condição não existe.")
	}
}

// chainSpecOf lê a corrente de testes do pedido (ação ou reação). nil = sem corrente (nenhum
// teste e nenhuma ordem). A ordem só é conferida pela sessão (planChain); aqui só o assunto de
// cada teste e um passo test sem índice (vira um índice que a sessão recusa).
func chainSpecOf(p ActionPayload) (*matchsession.ChainSpec, error) {
	if len(p.Tests) == 0 && len(p.Chain) == 0 {
		return nil, nil
	}
	spec := &matchsession.ChainSpec{}
	hasAgainst := false
	for _, t := range p.Tests {
		sub, err := subjectOf(t.Subject)
		if err != nil {
			return nil, err
		}
		spec.Tests = append(spec.Tests, sub)
		against := uuid.Nil
		if t.Against != nil {
			against, hasAgainst = *t.Against, true
		}
		spec.Against = append(spec.Against, against)
	}
	if !hasAgainst {
		spec.Against = nil
	}
	for _, st := range p.Chain {
		step := matchsession.ChainStepSpec{Kind: skilltest.StepKind(st.Kind), Test: -1}
		if st.Test != nil {
			step.Test = *st.Test
		}
		spec.Steps = append(spec.Steps, step)
	}
	return spec, nil
}
