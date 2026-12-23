// Package statuswire é a forma de um efeito de status no fio, a mesma para a sala (WS) e para
// o histórico (REST): os dois leem o mesmo efeito, e duas cópias do mapeamento divergiriam.
package statuswire

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Params são os parâmetros de um efeito no fio. Na entrada, ponteiro nil = não informado; na
// saída, só os campos que o tipo possui, com os padrões já aplicados.
type Params struct {
	Domains   []string          `json:"domains,omitempty"`
	Injuries  map[string]string `json:"injuries,omitempty"`
	Level     string            `json:"level,omitempty"`
	Faces     []string          `json:"faces,omitempty"`
	Points    *int              `json:"points,omitempty"`
	Intensity *int              `json:"intensity,omitempty"`
	Cold      *Cold             `json:"cold,omitempty"`
	Penalty   *int              `json:"penalty,omitempty"`
	// Disadvantage são níveis (0–10); um bool no fio é erro de tipo (invalid_payload).
	Disadvantage *int       `json:"disadvantage,omitempty"`
	Conduct      string     `json:"conduct,omitempty"`
	Irresistible *bool      `json:"irresistible,omitempty"`
	ControllerID *uuid.UUID `json:"controllerId,omitempty"`
	// Preso: por quem ("character" | "thing"), quem segura, a CD da coisa e quem a vê.
	By                    string      `json:"by,omitempty"`
	HolderID              *uuid.UUID  `json:"holderId,omitempty"`
	Difficulty            *Difficulty `json:"difficulty,omitempty"`
	DifficultyDisplayMode string      `json:"difficultyDisplayMode,omitempty"`
	// Reserve é o resto da barra do Sangrando, Queimando e Envenenado (0–9): só saída, sempre
	// presente nesses três (0 inclusive); na entrada é ignorada (a edição mantém a do efeito).
	Reserve *int `json:"reserve,omitempty"`
	// Exit é a saída do sentido e do Debilitado ("cause" padrão, "recovery", "treatment"); na
	// saída, sempre presente nesses dois. Points e RecoveryTest só com "recovery".
	Exit         string        `json:"exit,omitempty"`
	RecoveryTest *RecoveryTest `json:"recoveryTest,omitempty"`
	// InjuryLevels são os níveis do Lesionado por parte marcada (1–10); na saída, sempre com
	// todas as partes marcadas.
	InjuryLevels map[string]int `json:"injuryLevels,omitempty"`
}

// RecoveryTest é o teste de recuperação da saída "recovery": skill OU attribute (os nomes do
// enum), face só com a perícia Tact — a forma do subject dos testes de perícia.
type RecoveryTest struct {
	Skill     string `json:"skill,omitempty"`
	Attribute string `json:"attribute,omitempty"`
	Face      string `json:"face,omitempty"`
}

// RecoveryTestOf é o teste de recuperação no fio.
func RecoveryTestOf(t statuseffect.TestRef) *RecoveryTest {
	return &RecoveryTest{Skill: string(t.Skill), Attribute: string(t.Attribute), Face: string(t.Face)}
}

// RecoveryTestIn é o teste de recuperação da entrada (o domínio confere os nomes); nil = ausente.
func RecoveryTestIn(t *RecoveryTest) *statuseffect.TestRef {
	if t == nil {
		return nil
	}
	return &statuseffect.TestRef{
		Skill: enum.SkillName(t.Skill), Attribute: enum.AttributeName(t.Attribute), Face: statuseffect.TouchFace(t.Face),
	}
}

// InjuryLevelsIn são os níveis da entrada por parte, crus (o domínio confere as partes); nil =
// ausente. ok=false: uma chave que não é parte.
func InjuryLevelsIn(in map[string]int) (map[statuseffect.Domain]int, bool) {
	if in == nil {
		return nil, true
	}
	out := make(map[statuseffect.Domain]int, len(in))
	for k, v := range in {
		d, err := statuseffect.ParseDomain(k)
		if err != nil {
			return nil, false
		}
		out[d] = v
	}
	return out, true
}

// exitOf põe a saída do sentido e do Debilitado: sempre a saída (a gravada antes lê "cause"); com
// "recovery", os pontos (ausentes = não definidos) e o teste.
func exitOf(out *Params, p statuseffect.Params) {
	x := p.EffectiveExit()
	out.Exit = string(x)
	if x == statuseffect.ExitRecovery {
		out.Points = pointsOf(p.Points)
		t := p.RecoveryTest
		if t.Skill == "" && t.Attribute == "" {
			t = statuseffect.TestRef{Skill: enum.Tenacity}
		}
		out.RecoveryTest = RecoveryTestOf(t)
	}
}

// Difficulty é a CD do Preso no fio. Na entrada, { value } ou { dice: [lados…] }; na saída do
// mestre, { value, dice?, rolled? } (dice e rolled só numa CD rolada); na do jogador, { value }.
type Difficulty struct {
	Value  *int  `json:"value,omitempty"`
	Dice   []int `json:"dice,omitempty"`
	Rolled []int `json:"rolled,omitempty"`
}

// Visibility é a lista de quem vê um efeito. Mode: "default" (padrão do tipo), "public"
// (todos), "owner" (o mestre e o dono do personagem) ou "players" (PlayerIDs; vazio = só o mestre).
type Visibility struct {
	Mode      string      `json:"mode"`
	PlayerIDs []uuid.UUID `json:"playerIds,omitempty"`
}

// Effect é um efeito como o destinatário o vê. Visibility e Public só vão ao mestre; Public
// diz se todo jogador está na lista (a visão à parte).
type Effect struct {
	// OnlyYou só sai na sala, para o único jogador da lista efetiva.
	OnlyYou    bool        `json:"onlyYou,omitempty"`
	ID         uuid.UUID   `json:"id"`
	Kind       string      `json:"kind"`
	Sense      string      `json:"sense,omitempty"`
	Aptitude   string      `json:"aptitude,omitempty"`
	Params     Params      `json:"params"`
	Alias      string      `json:"alias,omitempty"`
	AppliedAt  time.Time   `json:"appliedAt"`
	Visibility *Visibility `json:"visibility,omitempty"`
	Public     *bool       `json:"public,omitempty"`
	// TurnActionID é só da sala e só do mestre: a âncora da última mudança deste efeito ainda
	// pendente no turno aberto (a action ou a reação a que ela pertence). Ausente sem turno
	// aberto, sem mudança nele ou sem âncora; o histórico nunca a põe.
	TurnActionID *uuid.UUID `json:"turnActionId,omitempty"`
	// CancelledActionIDs é só da sala e só do mestre, com o mesmo corte do TurnActionID: as
	// ações da fila que ESTE efeito tirou no turno aberto e que um remove_status_effect com
	// restoreCancelledActions ainda pode devolver (D3). Ausente fora da janela do desfazer (efeito
	// não aplicado neste turno, sem turno aberto, depois do fechamento); o histórico nunca o põe.
	CancelledActionIDs []uuid.UUID `json:"cancelledActionIds,omitempty"`
	// SwappedReactionIDs é o par do CancelledActionIDs para as reações, com o mesmo corte: as
	// reações não abertas que ESTE efeito tirou do turno aberto (a sentada entrou no lugar) e
	// que o mesmo restoreCancelledActions ainda pode devolver. Ausente fora da janela.
	SwappedReactionIDs []uuid.UUID `json:"swappedReactionIds,omitempty"`
	// ReleaseSuggested é só da sala e só do mestre, num Preso por personagem: o que aconteceu
	// com quem segura e sugere soltar o preso ("stunned", "prone", "dead", "movedAway", nessa
	// ordem). Ausente quando vazio; o histórico nunca o põe e ForPlayer o corta.
	ReleaseSuggested []string `json:"releaseSuggested,omitempty"`
}

// From é o efeito no fio, sem Visibility nem Public (quem é mestre as põe).
func From(e statuseffect.Effect) Effect {
	return Effect{
		ID:        e.ID,
		Kind:      string(e.Kind),
		Sense:     string(e.Sense),
		Aptitude:  string(e.Aptitude),
		Params:    paramsOf(e),
		Alias:     e.Alias,
		AppliedAt: e.AppliedAt,
	}
}

// VisibilityOf traduz a lista de quem vê: nil = "default" (padrão do tipo).
func VisibilityOf(a *statuseffect.Audience) Visibility {
	switch {
	case a == nil:
		return Visibility{Mode: "default"}
	case a.Everyone:
		return Visibility{Mode: "public"}
	case a.Owner:
		return Visibility{Mode: "owner"}
	}
	return Visibility{Mode: "players", PlayerIDs: append([]uuid.UUID(nil), a.Players...)}
}

// pointsOf omite a intensidade não definida (0).
func pointsOf(v int) *int {
	if v <= 0 {
		return nil
	}
	return &v
}

// paramsOf põe no fio todo campo que o tipo possui, e só esses (tabela da Task 2). Um sentido
// anulado não leva desvantagem nem penalidade.
func paramsOf(e statuseffect.Effect) Params {
	p := e.Params
	intp := func(v int) *int { return &v }
	boolp := func(v bool) *bool { return &v }
	var out Params
	switch e.Kind {
	case statuseffect.KindParalyzed:
		out.Domains = domainsOf(p.Domains)
		out.Points = pointsOf(p.Points)
	case statuseffect.KindStupefied, statuseffect.KindStunned:
		out.Points = pointsOf(p.Points)
	case statuseffect.KindInjured:
		out.Injuries = make(map[string]string, len(p.Injuries))
		out.InjuryLevels = make(map[string]int, len(p.Injuries))
		for d, l := range p.Injuries {
			out.Injuries[string(d)] = string(l)
			// Parte marcada sem nível gravado (efeito de antes) vale 1.
			out.InjuryLevels[string(d)] = max(p.InjuryLevels[d], 1)
		}
	case statuseffect.KindSlowed:
		out.Disadvantage = intp(p.Disadvantage)
	case statuseffect.KindSense:
		out.Level = string(p.Level)
		if p.Level == statuseffect.SenseImpaired {
			out.Disadvantage = intp(p.Disadvantage)
			out.Penalty = intp(p.Penalty)
		}
		if e.Sense == statuseffect.SenseTact {
			for _, f := range p.Faces {
				out.Faces = append(out.Faces, string(f))
			}
		}
		exitOf(&out, p)
	case statuseffect.KindWeakened:
		out.Disadvantage = intp(p.Disadvantage)
		out.Penalty = intp(p.Penalty)
		exitOf(&out, p)
	case statuseffect.KindBleeding, statuseffect.KindBurning, statuseffect.KindPoisoned:
		out.Intensity = intp(p.Intensity)
		out.Reserve = intp(p.Reserve)
	case statuseffect.KindFreezing:
		if p.Intensity > 0 {
			out.Intensity = intp(p.Intensity)
		}
		if p.Cold.Mode != "" {
			out.Cold = ColdDraft(&p.Cold)
			out.Cold.Elapsed = intp(p.Cold.Elapsed)
			out.Cold.Descents = intp(p.Cold.Descents)
			out.Cold.UnconsciousRises = intp(p.Cold.UnconsciousRises)
		}
	case statuseffect.KindRestrained:
		out.By = string(p.RestrainedBy)
		if p.HolderID != nil {
			id := *p.HolderID
			out.HolderID = &id
		}
		if d := p.Difficulty; d != nil {
			out.Difficulty = &Difficulty{Value: intp(d.Value), Dice: slices.Clone(d.Dice), Rolled: slices.Clone(d.Rolled)}
		}
		out.DifficultyDisplayMode = string(p.DisplayMode)
	case statuseffect.KindCompelled:
		out.Conduct = p.Conduct
		out.Irresistible = boolp(p.Irresistible)
	case statuseffect.KindControlled:
		if p.ControllerID != nil {
			id := *p.ControllerID
			out.ControllerID = &id
		}
	}
	return out
}

func domainsOf(ds []statuseffect.Domain) []string {
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		out = append(out, string(d))
	}
	return out
}

// ForPlayer corta, num efeito já no fio, o que um jogador não recebe — o mesmo corte para a sala
// e para o histórico. A CD do Preso só sai no modo "explicit", e só o número (dice, rolled e o
// modo são do mestre). hidden diz se um personagem está Escondido para o jogador: quem segura e
// quem controla Escondidos para ele não saem. nil = ninguém está (o histórico ainda não sabe
// quem cada leitor percebia).
func ForPlayer(w *Effect, hidden func(uuid.UUID) bool) {
	p := &w.Params
	if p.Difficulty != nil {
		if p.DifficultyDisplayMode == string(statuseffect.DisplayExplicit) && p.Difficulty.Value != nil {
			v := *p.Difficulty.Value
			p.Difficulty = &Difficulty{Value: &v}
		} else {
			p.Difficulty = nil
		}
	}
	p.DifficultyDisplayMode = ""
	// O aviso "Soltar" é só do mestre.
	w.ReleaseSuggested = nil
	if hidden == nil {
		return
	}
	if p.HolderID != nil && hidden(*p.HolderID) {
		p.HolderID = nil
	}
	if p.ControllerID != nil && hidden(*p.ControllerID) {
		p.ControllerID = nil
	}
}
