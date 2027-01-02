package matchsession

import (
	"slices"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A corrente contra um status (E12, L1): um teste da corrente pode ser contra um efeito de
// qualquer personagem da sessão. Tratar (Sangrando, Queimando, Envenenado): o total sai da
// intensidade, sem CD. Sair do Preso por coisa: a CD é a guardada no efeito; passar tira o
// Preso. O efeito muda uma vez, quando a corrente acontece; mudar a corrente depois não desfaz
// (o mestre edita o status). Tudo roda sob o r.mu de quem chama.

const (
	againstMissing   = "Esse efeito não existe."
	againstTie       = "O empate só permite outra tentativa no próximo round."
	againstWrongKind = "Esse teste não age sobre esse efeito."
	// Escolhidas nesta tarefa (o contrato não as tem): a CD de um teste contra um status vem do
	// efeito, e o mestre não a muda pelo teste.
	againstTreatNoDifficulty = "Esse teste não tem CD: ele trata o efeito."
	againstEscapeDifficulty  = "A CD de sair do Preso vem do efeito."
)

// againstEffect valida o efeito de um teste contra um status. A existência e a visão vêm
// antes de qualquer frase que dependa do tipo: uma resposta pelo tipo revelaria um efeito
// invisível. canSee nil = vê todos (o mestre).
func (s *MatchSession) againstEffect(id, actor uuid.UUID, reaction bool, canSee func(uuid.UUID) bool) (statuseffect.Effect, error) {
	e, ok := s.FindStatusEffect(id)
	if !ok || (canSee != nil && !canSee(id)) {
		return statuseffect.Effect{}, chainInvalid(againstMissing)
	}
	switch {
	case treatable(e):
	case e.Kind == statuseffect.KindRestrained && e.Params.RestrainedBy == statuseffect.RestraintThing:
	case held(e):
		if actor == *e.Params.HolderID {
			return statuseffect.Effect{}, chainInvalid(releaseOnly)
		}
		if reaction {
			return statuseffect.Effect{}, chainInvalid("Sair do agarrão exige uma ação.")
		}
		if s.HoldTied(id, *e.Params.HolderID) {
			return statuseffect.Effect{}, chainInvalid(againstTie)
		}
	default:
		// O Congelando inclusive: fora deste PR.
		return statuseffect.Effect{}, chainInvalid(againstWrongKind)
	}
	return e, nil
}

// treatable diz se o teste contra este efeito é um tratar (o total sai da intensidade).
func treatable(e statuseffect.Effect) bool { return statuseffect.LosesHP(e.Kind) }

// escapable identifica a saída por CD fixa, própria do Preso por coisa.
func escapable(e statuseffect.Effect) bool {
	return e.Kind == statuseffect.KindRestrained && e.Params.RestrainedBy == statuseffect.RestraintThing
}

// aimCheckAt aponta o teste para o efeito (já validado): guarda o Against e, num Preso por
// coisa, põe a CD e o modo de mostrar do efeito. O tratar fica sem CD.
func (s *MatchSession) aimCheckAt(ck *skilltest.Check, effectID uuid.UUID) {
	id := effectID
	ck.Against = &id
	if e, ok := s.FindStatusEffect(effectID); ok {
		if held(e) {
			ck.Hold = &skilltest.HoldContest{HolderID: *e.Params.HolderID}
			ck.NoDifficulty = true
			return
		}
		escapeDifficultyFrom(ck, e)
	}
}

// escapeDifficultyFrom copia a CD do Preso por coisa para o teste: com CD, o valor e o modo de
// mostrar do efeito (o explicit também: o jogador já vê a CD no status); sem CD, o teste fica
// sem CD (o fluxo de sempre do mestre). Outro efeito não muda o teste.
func escapeDifficultyFrom(ck *skilltest.Check, e statuseffect.Effect) {
	if !escapable(e) {
		return
	}
	if e.Params.Difficulty == nil {
		ck.Difficulty = skilltest.Difficulty{}
		ck.NoDifficulty = true
		return
	}
	// A sala decide quem lê a CD pela mesma cópia do efeito, antes que um passo
	// da corrente o remova. A prévia da fila é substituída na abertura.
	if e.Params.DisplayMode != statuseffect.DisplayHidden {
		ck.ThingRestraint = &e
	}
	ck.Difficulty = skilltest.Difficulty{Value: e.Params.Difficulty.Value}
	ck.NoDifficulty = false
	switch e.Params.DisplayMode {
	case statuseffect.DisplayExplicit:
		ck.Display = skilltest.DisplayExplicit
	case statuseffect.DisplayHidden:
		ck.Display = skilltest.DisplayHidden
	default:
		ck.Display = skilltest.DisplayAfterRoll
	}
}

// syncEscapeDifficulties relê, no instante em que a corrente acontece, a CD de cada teste
// contra um Preso por coisa: vale a CD guardada no efeito agora (o mestre pode tê-la mudado
// depois do envio). Se o efeito já saiu, fica o cálculo da prévia, sem prova de leitura da CD.
// A sala precisa da corrente se houver leitores da CD a fixar ou se a releitura mudar o teste.
func (s *MatchSession) syncEscapeDifficulties(c *skilltest.Chain) bool {
	announce := false
	for _, ck := range c.Tests {
		if ck.Hold != nil || ck.Against == nil || ck.AgainstSettled {
			continue
		}
		ck.ThingRestraint = nil
		if e, ok := s.FindStatusEffect(*ck.Against); ok {
			value, display, absent := ck.Difficulty.Value, ck.Display, ck.NoDifficulty
			escapeDifficultyFrom(ck, e)
			if ck.ThingRestraint != nil || value != ck.Difficulty.Value || display != ck.Display || absent != ck.NoDifficulty {
				announce = true
			}
		}
	}
	return announce
}

// validAgainstEdit recusa a CD (e, no Preso, o modo de mostrar) num teste contra um status: ela
// vem do efeito. O tratar nunca tem CD, então nunca derruba nem passa margem.
func (s *MatchSession) validAgainstEdit(ck *skilltest.Check, e ChainTestEdit) error {
	if ck.Against == nil || (e.Difficulty == nil && e.Display == nil) {
		return nil
	}
	if ck.Hold != nil {
		return skillTestInvalid(againstEscapeDifficulty)
	}
	ef, ok := s.FindStatusEffect(*ck.Against)
	switch {
	case ok && treatable(ef):
		if e.Difficulty != nil {
			return skillTestInvalid(againstTreatNoDifficulty)
		}
	case ok && ef.Kind == statuseffect.KindRestrained:
		return skillTestInvalid(againstEscapeDifficulty)
	}
	return nil
}

// settleAgainstTests faz pesar, uma vez, cada teste contra um status de uma corrente que
// acaba de acontecer (ou de ganhar um teste depois de acontecer). Só o teste rolado pesa: o
// pulado (veio depois da queda) e o que não rolou não. Tratar: Discount com o total (negativo
// conta como 0); zerou, o efeito sai e o último desconto tira Vida pelo caminho de sempre
// (applyDamage), com o Morto na hora se passou do mínimo (D8). Sair: passou, o Preso sai;
// falhou, nada. Efeito que já saiu (o mestre o tirou): nada, em silêncio.
func (s *MatchSession) settleAgainstTests(c *skilltest.Chain, now time.Time) ChainHappening {
	var h ChainHappening
	if c == nil || c.HappenedAt == nil {
		return h
	}
	actionID := c.ActionID
	var changed []uuid.UUID
	for _, ck := range c.Tests {
		if ck.Against == nil || ck.AgainstSettled {
			continue
		}
		ck.AgainstSettled = true
		if ck.Hold != nil && ck.State == skilltest.StateSkipped {
			ck.Hold.Unavailable = true
		}
		if ck.State != skilltest.StateRolled || ck.Outcome == nil {
			continue
		}
		owner, e, ok := s.locateStatusEffect(*ck.Against)
		if !ok || (ck.Hold != nil && (!held(e) || *e.Params.HolderID != ck.Hold.HolderID)) {
			continue
		}
		event := func(ch statuseffect.Change) *statuseffect.Event {
			id := actionID
			return &statuseffect.Event{Change: ch, ActionID: &id}
		}
		switch {
		case treatable(e):
			next, gone, hpLost := statuseffect.Discount(e, max(ck.Outcome.Total, 0))
			next.UpdatedAt = now
			if gone {
				s.replaceOneEffect(owner, e.ID, nil)
				h.AgainstWrites = append(h.AgainstWrites, statuseffect.Write{
					Delete: true, Effect: next, Event: event(statuseffect.ChangeRemoved)})
			} else {
				s.replaceOneEffect(owner, e.ID, &next)
				h.AgainstWrites = append(h.AgainstWrites, statuseffect.Write{
					Effect: next.Clone(), Event: event(statuseffect.ChangeEdited)})
			}
			if dc, hit := s.applyDamage(service.CharacterResult{TargetID: owner, EffectiveDamage: hpLost}); hit {
				h.AgainstHP = append(h.AgainstHP, dc)
				if w, died := s.DeathBySystem(owner, now); died {
					id := actionID
					w.Event.ActionID = &id
					c.OwnEffects = append(c.OwnEffects, w.Effect.ID)
					h.AgainstWrites = append(h.AgainstWrites, w)
					// Toda morte tira a fila do morto (death.go): as ações e, com turno aberto, as
					// reações não abertas dele (refeitas pela sentada).
					drops, swapped := s.DropRefusedByStatusWithReactions(owner)
					h.DeathDrops = append(h.DeathDrops, drops...)
					if len(swapped) > 0 {
						h.DeathSwaps = append(h.DeathSwaps, DeathSwap{CharacterID: owner, EffectID: w.Effect.ID, Reactions: swapped})
					}
				}
			}
		case (escapable(e) || ck.Hold != nil) && ck.Passed():
			// Um Preso que o mestre trocou para "por personagem" no meio não sai: pulado em silêncio.
			s.replaceOneEffect(owner, e.ID, nil)
			e.UpdatedAt = now
			h.AgainstWrites = append(h.AgainstWrites, statuseffect.Write{
				Delete: true, Effect: e, Event: event(statuseffect.ChangeRemoved)})
		default:
			continue
		}
		if !slices.Contains(changed, owner) {
			changed = append(changed, owner)
		}
	}
	// O efeito que mudou muda o que o personagem lê: refaz o que ele deriva, depois de tudo.
	for _, id := range changed {
		if !s.IsDead(id) {
			s.rederiveForStatus(id)
		}
	}
	return h
}

// locateStatusEffect acha um efeito pelo id e devolve a ficha dona e uma cópia.
func (s *MatchSession) locateStatusEffect(id uuid.UUID) (uuid.UUID, statuseffect.Effect, bool) {
	for owner, es := range s.statusEffects {
		for _, e := range es {
			if e.ID == id {
				return owner, e.Clone(), true
			}
		}
	}
	return uuid.Nil, statuseffect.Effect{}, false
}

// replaceOneEffect troca (next != nil) ou tira (nil) um efeito da ficha, pelo caminho que sobe
// o statusVersion (ReplaceStatusEffects).
func (s *MatchSession) replaceOneEffect(owner, id uuid.UUID, next *statuseffect.Effect) {
	es := slices.Clone(s.statusEffects[owner])
	i := slices.IndexFunc(es, func(e statuseffect.Effect) bool { return e.ID == id })
	if i < 0 {
		return
	}
	if next == nil {
		es = slices.Delete(es, i, i+1)
	} else {
		es[i] = next.Clone()
	}
	s.ReplaceStatusEffects(owner, es)
}
