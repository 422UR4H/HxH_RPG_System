package match

import (
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/google/uuid"
)

// Dimension is WHAT a Modifier modifies.
//
// The system has more than one kind of accumulated reserve, and they are not
// interchangeable: the duel reserve (repel/parry) moves actionSpeed, while the closed
// dodge's reserve moves the dodge itself. Without this field the ledger cannot hold both,
// and a caller would have to know which entries it was allowed to read — which is exactly
// how the "always an actionSpeed adjustment" over-generalization happened.
type Dimension string

const (
	DimActionSpeed Dimension = "action_speed"
	DimDodge       Dimension = "dodge"
	// DimBarSpeed é um bônus de velocidade repartido pelas barras que o ato cobra
	// (action.SplitSpeedBonus: a ação combinada, metade em cada; a de uma barra só, tudo nela).
	// Hoje é só a sobra das recuperações da cobrança do round disputado (plano 2026-12-19, E4),
	// LifetimeNextOwnAct: o próximo ato do dono que cobra alguma barra a usa.
	DimBarSpeed Dimension = "bar_speed"
)

// Lifetime is when a Modifier stops applying.
//
// LifetimeNextOwnAct é o das mecânicas do fluxo disputado — o bônus do repelir, a penalidade
// do aparar e a reserva da esquiva fechada (dono, 2026-12-19). Elas são do personagem que as
// ganhou e duram até o PRÓXIMO ato DELE que as gasta, no mesmo round ou no seguinte, ou até o
// fluxo parar para ele (um round disputado em que podia agir e não agiu nem reagiu; o fim da
// batalha, a troca de cena, o fim da partida). A penalidade e a reserva são gastas pela próxima
// ação ou reação dele que usa velocidade de ação; o bônus do repelir (um bônus de fluxo, com
// MadeWith) tem regra própria — ver ModifierLedger.Act. Não é um relógio nem a contagem de
// turnos da partida. A primeira espera também gasta o ajuste de velocidade que
// entrou no crédito. A sessão usa Act, SpendWaitingSpeed, CloseRaceRound,
// ResetRoundWindow e DropOwnAct, que a sessão chama nesses momentos. A sobra das recuperações do
// round disputado (DimBarSpeed, plano 2026-12-19 E4) tem a mesma vida: é gasta pelo próximo ato
// do dono que cobra alguma barra.
type Lifetime string

const (
	LifetimeEndOfTurn  Lifetime = "end_of_turn"
	LifetimeNextOwnAct Lifetime = "next_own_act"
	LifetimeEndOfRound Lifetime = "end_of_round"
)

// Source records who created a Modifier. The system generates disadvantage on its own
// (swapping a declared action, converting an action into a reaction); the master grants
// or cancels advantage by hand. Keeping them apart is what lets the master cancel the
// system's disadvantage without either one overwriting the other, and it is what the
// audit trail reads to tell the two apart.
type Source string

const (
	SourceSystem Source = "system"
	SourceMaster Source = "master"
)

// ScopeKind is the shape of a Scope. It is not used directly — build a Scope through one of
// the three constructors, so an unset ID can never be mistaken for "anyone".
type ScopeKind string

const (
	scopeAnyone ScopeKind = "anyone"
	scopeOnly   ScopeKind = "only"
	scopeAllBut ScopeKind = "all_but"
)

// Scope is WHOM a Modifier counts against, and it has three forms rather than two.
//
// "All but X" is not a convenience: it is the only shape that expresses the closed dodge's
// reserve — the dodge a character did not need to spend, kept for whoever comes at them from
// outside the duel. A nil-or-one-target pointer cannot say it.
type Scope struct {
	kind ScopeKind
	id   uuid.UUID
}

func ScopeAnyone() Scope             { return Scope{kind: scopeAnyone} }
func ScopeOnly(id uuid.UUID) Scope   { return Scope{kind: scopeOnly, id: id} }
func ScopeAllBut(id uuid.UUID) Scope { return Scope{kind: scopeAllBut, id: id} }

// Kind and ID expose a Scope for serialization only. They are read-only on purpose: the
// three constructors stay the only way to BUILD one, so an unset ID can still never be
// mistaken for "anyone".
func (s Scope) Kind() string  { return string(s.kind) }
func (s Scope) ID() uuid.UUID { return s.id }

// ScopeFrom rebuilds a Scope read back from storage. It is the inverse of Kind/ID and
// nothing else should call it: an unknown kind reads as "anyone", which is the safe answer
// for a modifier whose scope was lost.
func ScopeFrom(kind string, id uuid.UUID) Scope {
	switch ScopeKind(kind) {
	case scopeOnly:
		return ScopeOnly(id)
	case scopeAllBut:
		return ScopeAllBut(id)
	default:
		return ScopeAnyone()
	}
}

// AppliesToAny reports whether this scope counts for a roll made against a set of targets
// (an action's targets; a reaction's single attacker is a set of one).
//
// An empty set is "nobody in particular": a targeted bonus does not reach it, and an all-but
// exclusion does not exclude it. Uma ação com vários alvos, entre eles o oponente repelido,
// recebe o bônus dele; e a reserva "todos menos X" conta se algum alvo não é X.
func (s Scope) AppliesToAny(targets []uuid.UUID) bool {
	switch s.kind {
	case scopeOnly:
		for _, t := range targets {
			if t == s.id {
				return true
			}
		}
		return false
	case scopeAllBut:
		if len(targets) == 0 {
			return true
		}
		for _, t := range targets {
			if t != s.id {
				return true
			}
		}
		return false
	default:
		return true
	}
}

// Modifier is one accumulated bonus or penalty carried by a character.
//
// Amount and Bias are different currencies and never substitute for each other:
// Amount is a flat adjustment to the total; Bias is advantage/disadvantage on the dice
// (−1/0/+1, accumulating), which is a change in how the roll is made, not a number that
// can be added to it.
type Modifier struct {
	Amount    int
	Bias      int
	Applies   Dimension
	Source    Source
	Against   Scope
	ExpiresAt Lifetime
	Reason    string // surfaced in the Action History and in the audit trail
	// MadeWith marca um bônus de fluxo — hoje só o do repelir (dono, 2026-12-19): com o que o
	// ato que o ganhou foi feito. Ele só é usado por um ataque ou um repelir contra Against feito
	// com a mesma coisa; nil = não é bônus de fluxo (a penalidade, a reserva). Fica na memória da
	// sessão: o wire e a gravação dos payouts não o levam.
	MadeWith *MadeWith
}

// MadeWith é com o que um ato foi feito, para o bônus de fluxo saber se o ato seguinte é "o
// mesmo golpe". Hoje é só a arma (nil = mãos nuas). Quando as habilidades existirem, uma
// habilidade pode permitir armas diferentes, e o bônus seguirá a habilidade antes da arma (com
// o mestre decidindo a troca de arma dentro dela): é este tipo que ganha o campo, e Same a
// regra, sem mexer em quem o usa.
type MadeWith struct {
	Weapon *enum.WeaponName
}

// Same considera a arma omitida e Fist o mesmo punho, preservando a declaração de cada ato.
func (m MadeWith) Same(o MadeWith) bool {
	return m.weaponName() == o.weaponName()
}

func (m MadeWith) weaponName() enum.WeaponName {
	if m.Weapon == nil {
		return enum.Fist
	}
	return *m.Weapon
}

// ModifierLedger is the accumulated difference a character carries: the bonuses and
// penalties that the repel ladder, the closed dodge, the system and the master have piled on.
//
// This is deliberately NOT RollCondition. RollCondition is the master's struct for one
// roll — their dice bias and their manual adjustment. The ledger is the character's
// standing state across turns and rounds.
type ModifierLedger struct {
	entries []ledgerEntry
}

// ledgerEntry é um Modifier com o estado do seu ciclo de vida, que só interessa às entradas
// LifetimeNextOwnAct. actedSince: o dono agiu (um ato que não gastou a entrada, Act) desde que a entrada
// nasceu ou desde o último fechamento de round. turnsAtEarn: quantos turnos o round já tinha
// quando ela nasceu — o round em que foi ganha só conta se houve turno depois (R3).
type ledgerEntry struct {
	mod         Modifier
	actedSince  bool
	turnsAtEarn int
}

func NewModifierLedger() ModifierLedger { return ModifierLedger{} }

// Clone isola as entradas que Act altera ao simular a abertura da fila.
func (l ModifierLedger) Clone() ModifierLedger {
	return ModifierLedger{entries: slices.Clone(l.entries)}
}

func (l *ModifierLedger) Add(m Modifier) { l.AddEarned(m, 0) }

// AddEarned guarda m anotando quantos turnos o round tinha no instante em que foi ganho
// (turnsInRound). CloseRaceRound o lê para não cobrar do dono um round em que ele não teve
// mais chance de agir depois de ganhar.
func (l *ModifierLedger) AddEarned(m Modifier, turnsInRound int) {
	l.entries = append(l.entries, ledgerEntry{mod: m, turnsAtEarn: turnsInRound})
}

// All returns a copy, so a caller iterating the ledger cannot mutate it.
func (l *ModifierLedger) All() []Modifier {
	out := make([]Modifier, len(l.entries))
	for i, e := range l.entries {
		out[i] = e.mod
	}
	return out
}

// TotalAmount sums the flat adjustments on one dimension that apply against the targets
// (nil/empty = nobody in particular).
func (l *ModifierLedger) TotalAmount(dim Dimension, against []uuid.UUID) int {
	total := 0
	for _, e := range l.entries {
		if e.mod.Applies == dim && e.mod.Against.AppliesToAny(against) {
			total += e.mod.Amount
		}
	}
	return total
}

// TotalBias sums the dice biases on one dimension that apply against the targets. Advantage
// and disadvantage accumulate and can cancel each other out.
func (l *ModifierLedger) TotalBias(dim Dimension, against []uuid.UUID) int {
	total := 0
	for _, e := range l.entries {
		if e.mod.Applies == dim && e.mod.Against.AppliesToAny(against) {
			total += e.mod.Bias
		}
	}
	return total
}

// Expire drops every modifier whose validity ended at lifetime.
func (l *ModifierLedger) Expire(lifetime Lifetime) {
	l.dropWhere(func(e ledgerEntry) bool { return e.mod.ExpiresAt == lifetime })
}

// AdvanceTurn moves the ledger one turn forward: what was scoped to this turn dies.
//
// Ninguém cria LifetimeEndOfTurn hoje, mas o fechamento de turno já chama isto. As
// mecânicas do fluxo disputado (LifetimeNextOwnAct) não são do relógio da partida: o turno
// de outro personagem não as toca.
func (l *ModifierLedger) AdvanceTurn() {
	l.dropWhere(func(e ledgerEntry) bool { return e.mod.ExpiresAt == LifetimeEndOfTurn })
}

// Act é um ato do dono (a ação que abriu, a reação que ele mandou) e decide, entrada por
// entrada LifetimeNextOwnAct, o que ele faz com ela:
//   - bônus de fluxo (MadeWith != nil, o do repelir): USADO por um golpe (ataque ou repelir) contra
//     o oponente dele feito com a mesma coisa; MANTIDO por um ato neutro (as reações padrão, a
//     esquiva, a esquiva fechada, não fazer nada), que conta como "agiu"; PERDIDO por qualquer
//     outro ato — sai sem ser lido por ele;
//   - as outras (a penalidade do aparar, a reserva da esquiva fechada): gastas por um ato que usa
//     velocidade de ação; senão o ato só conta como "agiu".
//
// spent é o que o ato usou e continua lendo (o ato nunca lê um bônus que perdeu). changed diz se
// alguma entrada saiu do ledger (usada, gasta ou perdida).
func (l *ModifierLedger) Act(act OwnAct) (spent ModifierLedger, changed bool) {
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.mod.ExpiresAt != LifetimeNextOwnAct {
			kept = append(kept, e)
			continue
		}
		switch {
		case act.uses(e.mod):
			spent.entries = append(spent.entries, ledgerEntry{mod: e.mod})
			changed = true
		case e.mod.MadeWith != nil && !act.Neutral:
			changed = true // perdido
		default:
			e.actedSince = true
			kept = append(kept, e)
		}
	}
	l.entries = kept
	return spent, changed
}

// SpendWaitingSpeed gasta só o bônus do repelir e a penalidade do aparar
// usados no crédito da pendente. Esperar não é um ato e preserva a reserva
// da esquiva, a recuperação e o bônus contra outro adversário.
func (l *ModifierLedger) SpendWaitingSpeed(act OwnAct) bool {
	return l.dropWhere(func(e ledgerEntry) bool {
		m := e.mod
		return m.ExpiresAt == LifetimeNextOwnAct && m.Applies == DimActionSpeed && act.uses(m)
	})
}

// ViewFor é o que um ato ainda não feito (uma ação que espera na fila) lê: o ledger sem os
// bônus de fluxo que ele não usaria. Uma cópia; o ledger não muda.
func (l *ModifierLedger) ViewFor(act OwnAct) ModifierLedger {
	var v ModifierLedger
	for _, e := range l.entries {
		if e.mod.MadeWith != nil && e.mod.ExpiresAt == LifetimeNextOwnAct && !act.uses(e.mod) {
			continue
		}
		v.entries = append(v.entries, e)
	}
	return v
}

// CloseRaceRound é o fim de um round disputado para o dono. Uma entrada LifetimeNextOwnAct
// cai se ele podia agir (couldAct), não agiu nem reagiu, e houve turno depois de ela nascer
// (turnsInRound > turnsAtEarn) — o fluxo parou para ele. A que fica recomeça a contar do
// início do round seguinte. Diz se alguma caiu.
func (l *ModifierLedger) CloseRaceRound(couldAct bool, turnsInRound int) (dropped bool) {
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.mod.ExpiresAt == LifetimeNextOwnAct {
			if !e.actedSince && couldAct && turnsInRound > e.turnsAtEarn {
				dropped = true
				continue
			}
			e.actedSince, e.turnsAtEarn = false, 0
		}
		kept = append(kept, e)
	}
	l.entries = kept
	return dropped
}

// ResetRoundWindow é o fim de um round livre para o dono: nada cai (R4), mas a janela do round
// recomeça em toda entrada LifetimeNextOwnAct — o ato grátis e o turno em que ela nasceu são do
// round que fechou, e o round disputado seguinte conta do início dele.
func (l *ModifierLedger) ResetRoundWindow() {
	for i := range l.entries {
		if l.entries[i].mod.ExpiresAt == LifetimeNextOwnAct {
			l.entries[i].actedSince, l.entries[i].turnsAtEarn = false, 0
		}
	}
}

// DropOwnAct tira toda entrada LifetimeNextOwnAct: a batalha acabou (disputado → livre), a
// cena trocou ou a partida acabou. Diz se alguma caiu.
func (l *ModifierLedger) DropOwnAct() (dropped bool) {
	return l.dropWhere(func(e ledgerEntry) bool { return e.mod.ExpiresAt == LifetimeNextOwnAct })
}

// HasOwnAct diz se há alguma entrada LifetimeNextOwnAct viva (a sessão a usa para pular
// trabalho).
func (l *ModifierLedger) HasOwnAct() bool {
	for _, e := range l.entries {
		if e.mod.ExpiresAt == LifetimeNextOwnAct {
			return true
		}
	}
	return false
}

func (l *ModifierLedger) dropWhere(drop func(ledgerEntry) bool) (dropped bool) {
	kept := l.entries[:0]
	for _, e := range l.entries {
		if drop(e) {
			dropped = true
			continue
		}
		kept = append(kept, e)
	}
	l.entries = kept
	return dropped
}
