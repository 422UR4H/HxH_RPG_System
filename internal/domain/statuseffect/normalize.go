package statuseffect

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"strings"
	"unicode/utf8"
)

const maxConductRunes = 255

// fieldLabel é o campo como o mestre o chama, com o artigo ("os pontos").
var fieldLabel = map[string]string{
	"sense": "um sentido", "aptitude": "uma aptidão", "domains": "as ações bloqueadas",
	"injuries": "as lesões", "level": "a gravidade", "faces": "as faces do Tato",
	"points": "os pontos", "intensity": "a intensidade", "penalty": "a penalidade",
	"disadvantage": "a desvantagem", "conduct": "a conduta", "irresistible": "o irresistível",
	"controllerId": "quem controla", "by": "o tipo de Preso", "holderId": "quem segura",
	"difficulty": "a CD", "difficultyDisplayMode": "como a CD aparece",
}

// foreignLabel completa "Esse efeito não …" para o campo que o tipo não aceita.
var foreignLabel = map[string]string{
	"sense": "tem sentido", "aptitude": "tem aptidão", "domains": "tem ações bloqueadas",
	"injuries": "tem lesões", "level": "tem gravidade", "faces": "tem faces do Tato",
	"points": "tem pontos", "intensity": "tem intensidade", "penalty": "tem penalidade",
	"disadvantage": "tem desvantagem", "conduct": "tem conduta", "irresistible": "pode ser irresistível",
	"controllerId": "tem controlador", "by": "tem tipo de Preso", "holderId": "tem quem segura",
	"difficulty": "tem CD", "difficultyDisplayMode": "tem modo de mostrar a CD",
}

// missingText é a frase de um campo exigido: "Informe a penalidade do efeito."
func missingText(field string) string {
	return "Informe " + fieldLabel[field] + " do efeito."
}

// invalid é o campo que o tipo não aceita: "Esse efeito não tem pontos."
func invalid(field string) error {
	return errtext.Wrap(ErrInvalidParams, "Esse efeito não "+foreignLabel[field]+".")
}

// missing é o campo que o tipo exige e veio vazio ou fora da faixa: "Informe a penalidade do efeito."
func missing(field string) error {
	return errtext.Wrap(ErrInvalidParams, missingText(field))
}

// allowed declara quais campos de ParamsInput um tipo aceita.
type allowed struct {
	domains, injuries, level, faces, points, intensity, penalty, disadvantage, conduct, irresistible, controller bool
	restraint                                                                                                    bool // by, holderId, difficulty, difficultyDisplayMode
}

const (
	maxDisadvantageLevels = 10
	defaultIntensity      = 10
)

// Normalize valida os parâmetros de acordo com o tipo e aplica os padrões.
// O que não pertence ao tipo deve vir vazio.
func Normalize(k Kind, s Sense, a Aptitude, in ParamsInput) (Params, error) {
	if _, err := ParseKind(string(k)); err != nil {
		return Params{}, err
	}
	if k == KindSense {
		if _, err := ParseSense(string(s)); err != nil {
			return Params{}, err
		}
	} else if s != "" {
		return Params{}, invalid("sense")
	}
	if k == KindWeakened {
		if _, err := ParseAptitude(string(a)); err != nil {
			return Params{}, err
		}
	} else if a != "" {
		return Params{}, invalid("aptitude")
	}

	var al allowed
	switch k {
	case KindParalyzed:
		al = allowed{domains: true, points: true}
	case KindStupefied, KindStunned:
		al = allowed{points: true}
	case KindInjured:
		al = allowed{injuries: true}
	case KindSlowed:
		al = allowed{disadvantage: true}
	case KindSense:
		al = allowed{level: true, faces: s == SenseTact, penalty: true, disadvantage: true}
	case KindWeakened:
		al = allowed{penalty: true, disadvantage: true}
	case KindBleeding, KindBurning, KindFreezing, KindPoisoned:
		al = allowed{intensity: true}
	case KindRestrained:
		al = allowed{restraint: true}
	case KindCompelled:
		al = allowed{conduct: true, irresistible: true}
	case KindControlled:
		al = allowed{controller: true}
	}
	if err := rejectForeign(al, in); err != nil {
		return Params{}, err
	}

	var p Params
	switch k {
	case KindParalyzed:
		doms, err := normDomains(in.Domains)
		if err != nil {
			return Params{}, err
		}
		p.Domains = doms
		pts, err := optionalPositive(in.Points)
		if err != nil {
			return Params{}, err
		}
		p.Points = pts
	case KindStupefied, KindStunned:
		pts, err := optionalPositive(in.Points)
		if err != nil {
			return Params{}, err
		}
		p.Points = pts
	case KindInjured:
		if len(in.Injuries) == 0 {
			return Params{}, missing("injuries")
		}
		p.Injuries = make(map[Domain]InjuryLevel, len(in.Injuries))
		for d, l := range in.Injuries {
			if _, err := ParseDomain(string(d)); err != nil {
				return Params{}, err
			}
			if _, err := ParseInjuryLevel(string(l)); err != nil {
				return Params{}, err
			}
			p.Injuries[d] = l
		}
	case KindSlowed:
		p.Disadvantage = 1
		if in.Disadvantage != nil {
			if *in.Disadvantage < 1 || *in.Disadvantage > maxDisadvantageLevels {
				return Params{}, errtext.Wrap(ErrInvalidParams, "O Lento vai de 1 a 10 níveis.")
			}
			p.Disadvantage = *in.Disadvantage
		}
	case KindSense:
		if _, err := ParseSenseLevel(string(in.Level)); err != nil {
			return Params{}, err
		}
		p.Level = in.Level
		if in.Level == SenseNullified {
			if in.Disadvantage != nil {
				return Params{}, errtext.Wrap(ErrInvalidParams, "Um sentido anulado não aceita desvantagem.")
			}
			if in.Penalty != nil {
				return Params{}, errtext.Wrap(ErrInvalidParams, "Um sentido anulado não aceita penalidade.")
			}
		} else if err := disadvantageOrPenalty(&p, in); err != nil {
			return Params{}, err
		}
		if s == SenseTact {
			faces, err := normFaces(in.Faces)
			if err != nil {
				return Params{}, err
			}
			p.Faces = faces
		}
	case KindWeakened:
		if err := disadvantageOrPenalty(&p, in); err != nil {
			return Params{}, err
		}
	case KindBleeding, KindBurning, KindFreezing, KindPoisoned:
		p.Intensity = defaultIntensity
		if in.Intensity != nil {
			if *in.Intensity < 1 {
				return Params{}, errtext.Wrap(ErrInvalidParams, "A intensidade precisa ser 1 ou mais.")
			}
			p.Intensity = *in.Intensity
		}
	case KindRestrained:
		if err := normRestraint(&p, in); err != nil {
			return Params{}, err
		}
	case KindCompelled:
		c := strings.TrimSpace(in.Conduct)
		if n := utf8.RuneCountInString(c); n < 1 || n > maxConductRunes {
			return Params{}, errtext.Wrap(ErrInvalidParams, "Informe a conduta, com até 255 caracteres.")
		}
		p.Conduct = c
		p.Irresistible = in.Irresistible != nil && *in.Irresistible
	case KindControlled:
		if in.ControllerID != nil {
			id := *in.ControllerID
			p.ControllerID = &id
		}
	}
	return p, nil
}

func rejectForeign(al allowed, in ParamsInput) error {
	switch {
	case !al.domains && len(in.Domains) > 0:
		return invalid("domains")
	case !al.injuries && len(in.Injuries) > 0:
		return invalid("injuries")
	case !al.level && in.Level != "":
		return invalid("level")
	case !al.faces && len(in.Faces) > 0:
		return invalid("faces")
	case !al.points && in.Points != nil:
		return invalid("points")
	case !al.intensity && in.Intensity != nil:
		return invalid("intensity")
	case !al.penalty && in.Penalty != nil:
		return invalid("penalty")
	case !al.disadvantage && in.Disadvantage != nil:
		return invalid("disadvantage")
	case !al.conduct && in.Conduct != "":
		return invalid("conduct")
	case !al.irresistible && in.Irresistible != nil:
		return invalid("irresistible")
	case !al.controller && in.ControllerID != nil:
		return invalid("controllerId")
	case !al.restraint && in.RestrainedBy != "":
		return invalid("by")
	case !al.restraint && in.HolderID != nil:
		return invalid("holderId")
	case !al.restraint && (in.Difficulty != nil || in.RolledDifficulty != nil):
		return invalid("difficulty")
	case !al.restraint && in.DisplayMode != "":
		return invalid("difficultyDisplayMode")
	}
	return nil
}

// optionalPositive lê os pontos de intensidade: ausente = 0 (não definida); se vier, precisa ser >= 1.
func optionalPositive(v *int) (int, error) {
	if v == nil {
		return 0, nil
	}
	if *v < 1 {
		return 0, errtext.Wrap(ErrInvalidParams, "Os pontos do efeito precisam ser 1 ou mais.")
	}
	return *v, nil
}

// disadvantageOrPenalty: níveis de desvantagem (padrão 1, de 0 a 10), penalidade >= 0, ao menos
// um dos dois valendo algo.
func disadvantageOrPenalty(p *Params, in ParamsInput) error {
	p.Disadvantage = 1
	if in.Disadvantage != nil {
		if *in.Disadvantage < 0 || *in.Disadvantage > maxDisadvantageLevels {
			return errtext.Wrap(ErrInvalidParams, "A desvantagem vai de 0 a 10 níveis.")
		}
		p.Disadvantage = *in.Disadvantage
	}
	if in.Penalty != nil {
		if *in.Penalty < 0 {
			return errtext.Wrap(ErrInvalidParams, "A penalidade não pode ser negativa.")
		}
		p.Penalty = *in.Penalty
	}
	if p.Disadvantage == 0 && p.Penalty == 0 {
		return errtext.Wrap(ErrInvalidParams, "Deixe ao menos um nível de desvantagem ou informe uma penalidade.")
	}
	return nil
}

// normRestraint lê o Preso: por coisa (padrão) aceita CD e modo de mostrá-la (padrão afterRoll)
// e recusa quem segura; por personagem exige quem segura e recusa CD e modo. Que quem segura
// não seja o próprio preso é conferido no Apply/Edit, que conhecem o personagem.
func normRestraint(p *Params, in ParamsInput) error {
	by := RestraintThing
	if in.RestrainedBy != "" {
		r, err := ParseRestraint(string(in.RestrainedBy))
		if err != nil {
			return err
		}
		by = r
	}
	p.RestrainedBy = by
	if by == RestraintCharacter {
		switch {
		case in.Difficulty != nil || in.RolledDifficulty != nil:
			return errtext.Wrap(ErrInvalidParams, "Um Preso por personagem não tem CD.")
		case in.DisplayMode != "":
			return errtext.Wrap(ErrInvalidParams, "Um Preso por personagem não tem modo de mostrar a CD.")
		case in.HolderID == nil:
			return errtext.Wrap(ErrInvalidParams, "Informe quem segura o personagem.")
		}
		id := *in.HolderID
		p.HolderID = &id
		return nil
	}
	if in.HolderID != nil {
		return errtext.Wrap(ErrInvalidParams, "Um Preso por uma coisa não tem quem segura.")
	}
	p.DisplayMode = DisplayAfterRoll
	if in.DisplayMode != "" {
		m, err := ParseDifficultyDisplay(string(in.DisplayMode))
		if err != nil {
			return err
		}
		p.DisplayMode = m
	}
	if in.Difficulty != nil {
		if err := in.Difficulty.Validate(); err != nil {
			return err
		}
		if in.RolledDifficulty == nil {
			// Erro de programação: quem tem os dados resolve a CD antes (DifficultyInput.Roll).
			return errtext.Wrap(ErrInvalidParams, "A CD não foi rolada.")
		}
		d := in.RolledDifficulty.Clone()
		p.Difficulty = &d
	} else if in.RolledDifficulty != nil {
		return errtext.Wrap(ErrInvalidParams, "Informe a CD.")
	}
	return nil
}

func normDomains(in []Domain) ([]Domain, error) {
	if len(in) == 0 {
		return AllDomains(), nil
	}
	seen := map[Domain]bool{}
	for _, d := range in {
		if _, err := ParseDomain(string(d)); err != nil {
			return nil, err
		}
		if seen[d] {
			return nil, errtext.Wrap(ErrInvalidParams, "As ações bloqueadas não podem se repetir.")
		}
		seen[d] = true
	}
	out := make([]Domain, 0, len(seen))
	for _, d := range AllDomains() {
		if seen[d] {
			out = append(out, d)
		}
	}
	return out, nil
}

func normFaces(in []TouchFace) ([]TouchFace, error) {
	if len(in) == 0 {
		return nil, errtext.Wrap(ErrInvalidParams, "Informe ao menos uma face do Tato.")
	}
	seen := map[TouchFace]bool{}
	for _, f := range in {
		if _, err := ParseTouchFace(string(f)); err != nil {
			return nil, err
		}
		if seen[f] {
			return nil, errtext.Wrap(ErrInvalidParams, "As faces do Tato não podem se repetir.")
		}
		seen[f] = true
	}
	var out []TouchFace
	for _, f := range allFaces {
		if seen[f] {
			out = append(out, f)
		}
	}
	return out, nil
}
