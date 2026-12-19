package match

import "github.com/google/uuid"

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
)

// Lifetime is when a Modifier stops applying.
//
// LifetimeNextOwnAct é o das mecânicas do fluxo disputado — o bônus do repelir, a penalidade
// do aparar e a reserva da esquiva fechada (dono, 2026-12-19). Elas são do personagem que as
// ganhou e duram até a PRÓXIMA ação ou reação DELE que usa velocidade de ação, no mesmo round
// ou no seguinte, ou até o fluxo parar para ele (um round disputado em que podia agir e não
// agiu nem reagiu; o fim da batalha, a troca de cena, o fim da partida). Não é um relógio nem
// a contagem de turnos da partida: é implementado pelas operações do ledger SpendOwnAct,
// MarkActed, CloseRaceRound, ResetRoundWindow e DropOwnAct, que a sessão chama nesses momentos.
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
// LifetimeNextOwnAct. actedSince: o dono agiu (um ato grátis, MarkActed) desde que a entrada
// nasceu ou desde o último fechamento de round. turnsAtEarn: quantos turnos o round já tinha
// quando ela nasceu — o round em que foi ganha só conta se houve turno depois (R3).
type ledgerEntry struct {
	mod         Modifier
	actedSince  bool
	turnsAtEarn int
}

func NewModifierLedger() ModifierLedger { return ModifierLedger{} }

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

// SpendOwnAct é a primeira ação ou reação do dono que usa velocidade de ação: tira TODAS as
// entradas LifetimeNextOwnAct e as devolve num ledger novo, que o ato gasto continua lendo
// (o bônus contra quem ele mira, mais as penalidades). As outras vidas ficam.
func (l *ModifierLedger) SpendOwnAct() ModifierLedger {
	var spent ModifierLedger
	kept := l.entries[:0]
	for _, e := range l.entries {
		if e.mod.ExpiresAt == LifetimeNextOwnAct {
			spent.entries = append(spent.entries, ledgerEntry{mod: e.mod})
			continue
		}
		kept = append(kept, e)
	}
	l.entries = kept
	return spent
}

// MarkActed anota que o dono agiu sem usar velocidade de ação (movimento puro, reação
// grátis): não gasta nada, mas conta como "agiu" para o fechamento do round.
func (l *ModifierLedger) MarkActed() {
	for i := range l.entries {
		if l.entries[i].mod.ExpiresAt == LifetimeNextOwnAct {
			l.entries[i].actedSince = true
		}
	}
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
