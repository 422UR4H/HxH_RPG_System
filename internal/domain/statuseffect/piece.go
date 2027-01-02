package statuseffect

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

// PieceKind é o tipo de uma peça: o que um status faz, em unidades combináveis.
type PieceKind string

const (
	PieceNoAct              PieceKind = "noAct"
	PieceNoReact            PieceKind = "noReact"
	PieceDomainLocked       PieceKind = "domainLocked"
	PieceDomainWarning      PieceKind = "domainWarning"
	PieceReactionRestricted PieceKind = "reactionRestricted"
	PieceTestPenalty        PieceKind = "testPenalty"
	PieceAutoFail           PieceKind = "autoFail"
	PieceNoDisplacement     PieceKind = "noDisplacement"
	PieceLosesHP            PieceKind = "losesHp"
	PieceRecovery           PieceKind = "recovery"
	PieceTriggeredTest      PieceKind = "triggeredTest"
	PieceConduct            PieceKind = "conduct"
	PieceControl            PieceKind = "control"
	PieceCounter            PieceKind = "counter"
)

// Reaction é a reação afetada por uma restrição.
type Reaction string

const (
	ReactionReflexDodge Reaction = "reflexDodge"
	ReactionEvasion     Reaction = "evasion"
	ReactionDefense     Reaction = "defense"
	ReactionRepel       Reaction = "repel"
	ReactionEscape      Reaction = "escape"
)

// Restriction é o grau de restrição de uma reação.
type Restriction string

const (
	RestrictionForbidden    Restriction = "forbidden"
	RestrictionDisadvantage Restriction = "disadvantage"
	RestrictionRolledOnly   Restriction = "rolledOnly"
)

// Trigger é o gatilho de um teste automático.
type Trigger string

const (
	TriggerOnHit  Trigger = "onHit"
	TriggerOnMove Trigger = "onMove"
)

// Scope delimita o alcance de uma peça; só um campo é usado por vez.
type Scope struct {
	Perception bool
	Domain     Domain
	Aptitude   Aptitude
	Sense      Sense
	Face       TouchFace // junto de Sense = Tact
	// Attributes alcança os testes de perícia desses atributos e os testes desses atributos.
	Attributes []enum.AttributeName
}

// TestRef aponta o teste: uma perícia ou, sem perícia, um atributo.
type TestRef struct {
	Skill     enum.SkillName
	Attribute enum.AttributeName
	Face      TouchFace // só com Skill == enum.Tact; "" = toque
}

// Piece usa só os campos que o seu Kind pede; o resto fica zerado.
type Piece struct {
	Kind         PieceKind
	Domain       Domain // domainLocked, domainWarning
	Reaction     Reaction
	Restriction  Restriction
	Scope        Scope
	Disadvantage int // níveis de desvantagem (testPenalty)
	Penalty      int
	Intensity    int // losesHp
	Test         TestRef
	Points       int
	Triggers     []Trigger
	OnFail       Kind
	Conduct      string
	Irresistible bool
	ControllerID *uuid.UUID
}

// Pieces devolve a composição do efeito (§5.1–§5.4).
func (e Effect) Pieces() []Piece {
	p := e.Params
	switch e.Kind {
	case KindParalyzed:
		return appendParalyzedPieces(nil, p.Domains, p.Points, true)
	case KindStupefied:
		return stupefiedPieces(p.Points, true)
	case KindStunned:
		return stunnedPieces(p.Points, true)
	case KindUnconscious, KindDead:
		// Inconsciente herda o que o Atordoado faz, não como ele termina; o Morto contém o Inconsciente.
		return stunnedPieces(0, false)
	case KindRestrained:
		return []Piece{
			{Kind: PieceNoDisplacement},
			restrict(ReactionEscape, RestrictionForbidden),
		}
	case KindInjured:
		return injuredPieces(p.Injuries, p.InjuryLevels)
	case KindSlowed:
		return []Piece{{Kind: PieceTestPenalty, Scope: Scope{Attributes: []enum.AttributeName{enum.Agility, enum.Celerity}}, Disadvantage: p.Disadvantage}}
	case KindSense:
		return append(sensePieces(e.Sense, p), exitRecovery(p)...)
	case KindWeakened:
		return append([]Piece{penaltyPiece(Scope{Aptitude: e.Aptitude}, p)}, exitRecovery(p)...)
	case KindFreezing:
		return []Piece{{Kind: PieceCounter}}
	case KindBleeding, KindBurning, KindPoisoned:
		return []Piece{{Kind: PieceLosesHP, Intensity: p.Intensity}}
	case KindAsphyxiating:
		// Fôlego e afogamento: fase posterior (spec §5.3 Ar).
		return []Piece{{Kind: PieceCounter}}
	case KindProne:
		// Provisório até o movimento (spec §13): só rolar/deslizar (Caído), só a trajetória (No ar).
		return []Piece{
			restrict(ReactionReflexDodge, RestrictionDisadvantage),
			restrict(ReactionRepel, RestrictionDisadvantage),
			// TODO(movimento): provisório — o desenho do movimento decide por tipo de escape (rolar talvez sem penalidade); spec §16.4 itens 33 e 37.
			restrict(ReactionEscape, RestrictionDisadvantage),
		}
	case KindAirborne:
		// Provisório até o movimento (spec §13): só rolar/deslizar (Caído), só a trajetória (No ar).
		return []Piece{
			restrict(ReactionReflexDodge, RestrictionForbidden),
			restrict(ReactionEscape, RestrictionForbidden),
		}
	case KindOpenGuard:
		return []Piece{
			{Kind: PieceTestPenalty, Scope: Scope{Perception: true}, Disadvantage: 1},
			restrict(ReactionReflexDodge, RestrictionForbidden),
			restrict(ReactionRepel, RestrictionForbidden),
			restrict(ReactionDefense, RestrictionRolledOnly),
			restrict(ReactionEscape, RestrictionDisadvantage),
		}
	case KindCompelled:
		return []Piece{{Kind: PieceConduct, Conduct: p.Conduct, Irresistible: p.Irresistible}}
	case KindControlled:
		return []Piece{{Kind: PieceControl, ControllerID: p.ControllerID}}
	}
	return nil // hidden e desconhecidos: nenhuma peça
}

func restrict(r Reaction, rs Restriction) Piece {
	return Piece{Kind: PieceReactionRestricted, Reaction: r, Restriction: rs}
}

// Points 0 = intensidade não definida: não se recupera sozinho (a Recuperação, quando existir, pula).
func tenacityRecovery(points int) Piece {
	return Piece{Kind: PieceRecovery, Test: TestRef{Skill: enum.Tenacity}, Points: points}
}

func appendParalyzedPieces(out []Piece, domains []Domain, points int, recovery bool) []Piece {
	moves := false
	for _, d := range domains {
		out = append(out, Piece{Kind: PieceDomainLocked, Domain: d})
		moves = moves || d == DomainMovement
	}
	if moves {
		out = append(out, Piece{Kind: PieceNoDisplacement})
	}
	if recovery {
		out = append(out, tenacityRecovery(points))
	}
	return out
}

func stupefiedPieces(points int, recovery bool) []Piece {
	// TODO Nen: "não usa habilidades" (spec §13).
	out := []Piece{{Kind: PieceNoAct}, {Kind: PieceNoReact}}
	if recovery {
		out = append(out, Piece{Kind: PieceRecovery, Test: TestRef{Attribute: enum.Resilience}, Points: points})
	}
	return out
}

func stunnedPieces(points int, recovery bool) []Piece {
	// TODO Nen: "não usa habilidades" (spec §13).
	domains := AllDomains()
	stupefied := stupefiedPieces(0, false)
	senses := [...]Sense{SenseVision, SenseHearing, SenseSmell, SenseTact, SenseTaste}
	// Paralisar todos os domínios inclui uma peça extra de bloqueio de deslocamento.
	size := len(domains) + 1 + len(stupefied) + len(senses)
	if recovery {
		size++
	}
	out := make([]Piece, 0, size)
	out = appendParalyzedPieces(out, domains, 0, false)
	out = append(out, stupefied...)
	for _, s := range senses {
		out = append(out, Piece{Kind: PieceAutoFail, Scope: Scope{Sense: s}})
	}
	if recovery {
		out = append(out, tenacityRecovery(points))
	}
	return out
}

// A parte inutilizada pesa pelo menos 3 níveis sem alterar os níveis do machucado.
func injuredPieces(injuries map[Domain]InjuryLevel, levels map[Domain]int) []Piece {
	var out []Piece
	for _, d := range AllDomains() {
		lvl, ok := injuries[d]
		if !ok {
			continue
		}
		minLevels := 1
		if lvl == InjuryDisabled {
			minLevels = 3
		}
		n := max(minLevels, levels[d])
		out = append(out, Piece{Kind: PieceTestPenalty, Scope: Scope{Domain: d}, Disadvantage: n})
		if lvl == InjuryDisabled {
			out = append(out, Piece{Kind: PieceDomainWarning, Domain: d})
		}
	}
	return out
}

func penaltyPiece(s Scope, p Params) Piece {
	return Piece{Kind: PieceTestPenalty, Scope: s, Disadvantage: p.Disadvantage, Penalty: p.Penalty}
}

// exitRecovery é a recuperação da saída 2 do sentido e do Debilitado: só na saída por
// recuperação, com o teste escolhido; Points 0 = não definidos (não se recupera sozinho).
func exitRecovery(p Params) []Piece {
	if p.EffectiveExit() != ExitRecovery {
		return nil
	}
	test := p.RecoveryTest
	if test == (TestRef{}) {
		test = TestRef{Skill: enum.Tenacity}
	}
	return []Piece{{Kind: PieceRecovery, Test: test, Points: p.Points}}
}

func sensePieces(s Sense, p Params) []Piece {
	scopes := []Scope{{Sense: s}}
	if s == SenseTact {
		scopes = nil
		for _, f := range p.Faces {
			scopes = append(scopes, Scope{Sense: s, Face: f})
		}
	}
	nullified := p.Level == SenseNullified
	var out []Piece
	for _, sc := range scopes {
		if p.ColdTouch && sc.Face == FaceTouch {
			out = append(out, Piece{Kind: PieceTestPenalty, Scope: sc, Disadvantage: 1})
		} else if nullified {
			out = append(out, Piece{Kind: PieceAutoFail, Scope: sc})
		} else {
			out = append(out, penaltyPiece(sc, p))
		}
	}
	if nullified && s == SenseVision {
		out = append(out,
			Piece{Kind: PieceTestPenalty, Scope: Scope{Domain: DomainAttack}, Disadvantage: 1},
			Piece{Kind: PieceTestPenalty, Scope: Scope{Domain: DomainDefense}, Disadvantage: 1},
			Piece{Kind: PieceTestPenalty, Scope: Scope{Domain: DomainDodge}, Disadvantage: 1})
	}
	if s == SenseTact {
		for _, f := range p.Faces {
			if f != FaceBalance {
				continue
			}
			out = append(out, Piece{
				Kind:     PieceTriggeredTest,
				Triggers: []Trigger{TriggerOnHit, TriggerOnMove},
				Test:     TestRef{Skill: enum.Tact, Face: FaceBalance},
				OnFail:   KindProne,
			})
			// G1: o equilíbrio afeta ataque, defesa, esquiva e movimento.
			g1 := penaltyPiece(Scope{}, p)
			if nullified {
				g1 = Piece{Kind: PieceTestPenalty, Disadvantage: 1}
			}
			for _, d := range AllDomains() {
				pc := g1
				pc.Scope = Scope{Domain: d}
				out = append(out, pc)
			}
		}
	}
	return out
}
