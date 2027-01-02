package match

import (
	"errors"
	"fmt"
	"time"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// IStatusEffects é o que a sala chama quando o mestre mexe nos efeitos de status. Sem I/O:
// muda a sessão (sob o r.mu de quem chama) e devolve o que a sala deve gravar e difundir.
type IStatusEffects interface {
	Apply(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, in ApplyStatusEffectInput, now time.Time) (StatusEffectChange, error)
	Edit(s *matchsession.MatchSession, masterUUID, callerUUID, id uuid.UUID, p statuseffect.Patch, now time.Time) (StatusEffectChange, error)
	// hp é o HP com que o personagem volta ao tirar o Morto (nil = o mínimo da barra, só se
	// estiver abaixo dele); recusado em qualquer outro tipo.
	Remove(s *matchsession.MatchSession, masterUUID, callerUUID, id uuid.UUID, hp *int) (StatusEffectChange, error)
}

type ApplyStatusEffectInput struct {
	CharacterIDs []uuid.UUID
	Draft        statuseffect.Draft
	// Marcam os campos presentes mesmo quando o mestre envia "" ou a visibilidade padrão.
	SetAlias, SetAudience bool
}

// StatusEffectChange é o resultado de uma mudança já aplicada na sessão.
type StatusEffectChange struct {
	// Characters são as fichas cujo conjunto mudou.
	Characters []uuid.UUID
	// Writes são as gravações a fazer, em ordem.
	Writes []statuseffect.Write
	// HiddenChanged: um efeito escondido entrou, saiu ou teve a audiência trocada (quem o vê
	// mudou, então a peça e as barras precisam ser reavaliadas).
	HiddenChanged bool
	// HP são as fichas cujo HP a mudança já moveu na sessão (a remoção do Morto; o último
	// desconto da edição para intensidade 0, E15). A sala as grava com as gravações de status e
	// avisa o mestre e o dono (character_hp_changed).
	HP []HPChange
}

// HPChange preserva a Vida anterior lida na sessão, inclusive se o dano veio de um teste de lote.
type HPChange = matchsession.DamagedCharacter

type StatusEffectsUC struct {
	newID func() uuid.UUID
}

func NewStatusEffectsUC() *StatusEffectsUC {
	return &StatusEffectsUC{newID: uuid.New}
}

// StatusEffectExistsError é a recusa de aplicar um efeito que já existe: diz TODOS os
// personagens do lote que já o têm (na ordem do lote). Cause é o primeiro erro do domínio,
// que dá a frase; errors.Is(err, statuseffect.ErrAlreadyApplied) continua valendo.
type StatusEffectExistsError struct {
	CharacterIDs []uuid.UUID
	Cause        error
}

func (e *StatusEffectExistsError) Error() string { return e.Cause.Error() }
func (e *StatusEffectExistsError) Unwrap() error { return e.Cause }

func invalidParams(msg string) error {
	return errtext.Wrap(statuseffect.ErrInvalidParams, msg)
}

// guard cobre o que vale para as três operações: só o mestre, e só com a partida aberta.
func (uc *StatusEffectsUC) guard(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID) error {
	if callerUUID != masterUUID {
		return ErrNotMatchMaster
	}
	if s.IsEnded() {
		return matchsession.ErrMatchEnded
	}
	return nil
}

// checkAudience exige que cada jogador listado seja jogador da partida e não o mestre (o mestre
// aparece nos participantes por causa dos NPCs, mas já vê tudo).
func checkAudience(s *matchsession.MatchSession, masterUUID uuid.UUID, a *statuseffect.Audience) error {
	if a == nil {
		return nil
	}
	if err := a.Validate(); err != nil {
		return err
	}
	for _, p := range a.Players {
		if p == masterUUID || !s.IsPlayerParticipant(p) {
			return errtext.Wrap(statuseffect.ErrInvalidAudience, "Um dos jogadores escolhidos não está na partida.")
		}
	}
	return nil
}

// checkHolder exige que quem segura o Preso seja um personagem da sessão (a mesma conferência do
// controlador; segurar a si mesmo o domínio recusa).
func checkHolder(s *matchsession.MatchSession, holder *uuid.UUID) error {
	if holder == nil {
		return nil
	}
	if _, err := s.GetCharSheet(*holder); err != nil {
		return invalidParams("Quem segura precisa estar na partida.")
	}
	return nil
}

// checkController exige que quem controla seja um personagem da sessão.
func checkController(s *matchsession.MatchSession, controller *uuid.UUID) error {
	if controller == nil {
		return nil
	}
	// Controlar a si mesmo é permitido (decisão do dono 2026-12-06).
	if _, err := s.GetCharSheet(*controller); err != nil {
		return invalidParams("O controlador precisa ser um personagem da partida.")
	}
	return nil
}

// ValidateStatusApplication verifica os alvos e o rascunho sem rolar a CD
// nem decidir se o efeito vai somar. Essa decisão usa o estado após o acerto.
func ValidateStatusApplication(s *matchsession.MatchSession, masterUUID uuid.UUID, in ApplyStatusEffectInput, now time.Time) error {
	if err := checkStatusTargets(s, masterUUID, in); err != nil {
		return err
	}
	params, err := in.Draft.Params.ForValidation()
	if err != nil {
		return err
	}
	in.Draft.Params = params
	for _, id := range in.CharacterIDs {
		if _, _, _, err := statuseffect.Apply(nil, id, in.Draft, func() uuid.UUID { return uuid.Nil }, now); err != nil {
			return err
		}
	}
	return nil
}

func checkStatusTargets(s *matchsession.MatchSession, masterUUID uuid.UUID, in ApplyStatusEffectInput) error {
	// O Morto entra só pela regra, no fechamento do turno (decisão 9 do plano).
	if in.Draft.Kind == statuseffect.KindDead {
		return invalidParams("O Morto entra só pela regra.")
	}
	if len(in.CharacterIDs) == 0 {
		return invalidParams("Escolha ao menos um personagem.")
	}
	seen := make(map[uuid.UUID]struct{}, len(in.CharacterIDs))
	for _, id := range in.CharacterIDs {
		if _, dup := seen[id]; dup {
			return invalidParams("Um personagem foi escolhido duas vezes.")
		}
		seen[id] = struct{}{}
		if _, err := s.GetCharSheet(id); err != nil {
			return err
		}
	}
	if err := checkAudience(s, masterUUID, in.Draft.Audience); err != nil {
		return err
	}
	if err := checkHolder(s, in.Draft.Params.HolderID); err != nil {
		return err
	}
	return checkController(s, in.Draft.Params.ControllerID)
}

func (uc *StatusEffectsUC) Apply(
	s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, in ApplyStatusEffectInput, now time.Time,
) (StatusEffectChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return StatusEffectChange{}, err
	}
	// O Postgres guarda microssegundos: truncar aqui faz memória e disco concordarem e
	// mantém estável, depois de um reinício, a ordem por applied_at (ex.: Inconsciente/Caído).
	now = now.Truncate(time.Microsecond)
	if err := checkStatusTargets(s, masterUUID, in); err != nil {
		return StatusEffectChange{}, err
	}
	// A CD do Preso rola uma vez por comando: o mesmo efeito (e a mesma CD) para todo o lote.
	draft := in.Draft
	if err := s.RollStatusDifficulty(&draft.Params); err != nil {
		return StatusEffectChange{}, err
	}
	fields := statuseffect.SumFields{
		Alias:    in.SetAlias || draft.Alias != "",
		Audience: in.SetAudience || draft.Audience != nil,
	}

	// Tudo ou nada: calcula o conjunto seguinte de cada ficha; só depois troca todos.
	// nexts[i] == nil é o sinal de que a ficha i não muda (reaplicar sem somar nada): fica fora da
	// troca, das escritas e de change.Characters.
	nexts := make([][]statuseffect.Effect, len(in.CharacterIDs))
	var change StatusEffectChange
	var existing []uuid.UUID
	var existsCause error
	for i, id := range in.CharacterIDs {
		next, added, merged, err := statuseffect.ApplyWithSumFields(s.StatusEffectsOf(id), id, draft, fields, uc.newID, now)
		if errors.Is(err, statuseffect.ErrAlreadyApplied) {
			// Segue o lote para nomear todos; qualquer outra recusa ainda para na primeira.
			if existsCause == nil {
				existsCause = err
			}
			existing = append(existing, id)
			continue
		}
		if err != nil {
			return StatusEffectChange{}, err
		}
		if merged == nil && len(added) == 0 {
			// Atordoado sem pontos novos nem mudança de apelido ou visibilidade.
			continue
		}
		next, writes := applicationWrites(next, added, merged, now)
		nexts[i] = next
		change.Characters = append(change.Characters, id)
		// E11: reaplicar soma no existente, gravado como edição.
		for _, w := range writes {
			change.Writes = append(change.Writes, w)
			if w.Effect.Kind == statuseffect.KindHidden {
				change.HiddenChanged = true
			}
		}
	}
	if len(existing) > 0 {
		return StatusEffectChange{}, &StatusEffectExistsError{CharacterIDs: existing, Cause: existsCause}
	}
	for i, id := range in.CharacterIDs {
		if unchanged := nexts[i] == nil; unchanged {
			continue
		}
		s.ReplaceStatusEffects(id, nexts[i])
	}
	return change, nil
}

// applicationWrites também monta os degraus iniciais de uma exposição já em andamento.
// O mestre e a falha de um teste passam pela mesma operação.
func applicationWrites(next, added []statuseffect.Effect, merged *statuseffect.Effect, now time.Time) ([]statuseffect.Effect, []statuseffect.Write) {
	writes := statuseffect.ApplyWrites(added, merged)
	if len(added) == 0 || added[0].Kind != statuseffect.KindFreezing || added[0].Params.Cold.Step == 0 {
		return next, writes
	}
	next, children := matchsession.ColdChildren(next, added[0], 0, added[0].Params.Cold.Step, now)
	return next, append(writes, children...)
}

// ValidateStatusEdit usa a edição pura do domínio em uma cópia. A aplicação
// efetiva relê o efeito, que pode ter mudado durante a cobrança.
func ValidateStatusEdit(s *matchsession.MatchSession, masterUUID, id uuid.UUID, p statuseffect.Patch, now time.Time) error {
	cur, err := checkEditTarget(s, masterUUID, id, p, now)
	if err != nil {
		return err
	}
	if p.Params != nil {
		params, err := p.Params.ForValidation()
		if err != nil {
			return err
		}
		p.Params = &params
	}
	_, _, _, _, err = statuseffect.Edit([]statuseffect.Effect{cur}, id, p, now)
	return err
}

func checkEditTarget(s *matchsession.MatchSession, masterUUID, id uuid.UUID, p statuseffect.Patch, now time.Time) (statuseffect.Effect, error) {
	cur, ok := s.FindStatusEffect(id)
	if !ok {
		// Pede ao domínio o erro de não encontrado, para ter uma só redação.
		_, _, _, _, err := statuseffect.Edit(nil, id, p, now)
		return cur, err
	}
	if p.SetAudience {
		if err := checkAudience(s, masterUUID, p.Audience); err != nil {
			return cur, err
		}
	}
	if p.Params != nil {
		if err := checkController(s, p.Params.ControllerID); err != nil {
			return cur, err
		}
		if err := checkHolder(s, p.Params.HolderID); err != nil {
			return cur, err
		}
	}
	return cur, nil
}

func (uc *StatusEffectsUC) Edit(
	s *matchsession.MatchSession, masterUUID, callerUUID, id uuid.UUID, p statuseffect.Patch, now time.Time,
) (StatusEffectChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return StatusEffectChange{}, err
	}
	now = now.Truncate(time.Microsecond) // mesmo motivo do Apply
	cur, err := checkEditTarget(s, masterUUID, id, p, now)
	if err != nil {
		return StatusEffectChange{}, err
	}
	if p.Params != nil {
		// Editar com { dice } rola de novo; a cópia não muda o patch de quem chamou.
		in := *p.Params
		if err := s.RollStatusDifficulty(&in); err != nil {
			return StatusEffectChange{}, err
		}
		p.Params = &in
	}
	next, edited, removed, lastDiscount, err := statuseffect.Edit(s.StatusEffectsOf(cur.CharacterID), id, p, now)
	if err != nil {
		return StatusEffectChange{}, err
	}
	s.ReplaceStatusEffects(cur.CharacterID, next)
	if removed {
		// E15: intensidade 0 tira o efeito (um evento removed, com o efeito como ficou).
		change := StatusEffectChange{
			Characters: []uuid.UUID{cur.CharacterID},
			Writes:     []statuseffect.Write{{Delete: true, Effect: edited, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved}}},
		}
		// O último desconto (reserva 5–9 → −1 de Vida) pelo caminho do dano; passou do mínimo, o
		// Morto entra na hora (D8), depois da remoção. A fila do morto sai pela sala, como em toda
		// mudança de status (o personagem já está em Characters).
		if dc, death := s.LoseHPBySystem(cur.CharacterID, lastDiscount, now); dc != nil {
			change.HP = []HPChange{*dc}
			if death != nil {
				change.Writes = append(change.Writes, *death)
			}
		}
		return change, nil
	}
	return StatusEffectChange{
		Characters:    []uuid.UUID{cur.CharacterID},
		Writes:        []statuseffect.Write{{Effect: edited, Event: &statuseffect.Event{Change: statuseffect.ChangeEdited}}},
		HiddenChanged: cur.Kind == statuseffect.KindHidden && p.SetAudience,
	}, nil
}

// ValidateStatusRemoval confere o alvo e a Vida do retorno sem mudar a ficha.
func ValidateStatusRemoval(s *matchsession.MatchSession, id uuid.UUID, hp *int) error {
	_, _, err := checkRemovalTarget(s, id, hp)
	return err
}

func checkRemovalTarget(s *matchsession.MatchSession, id uuid.UUID, hp *int) (statuseffect.Effect, *hpTarget, error) {
	cur, ok := s.FindStatusEffect(id)
	if !ok {
		_, _, err := statuseffect.Remove(nil, id)
		return cur, nil, err
	}
	if hp != nil && cur.Kind != statuseffect.KindDead {
		return cur, nil, invalidParams("Só a remoção do Morto aceita HP.")
	}
	// Tudo validado antes de mexer na sessão: o HP com que o Morto volta.
	var revive *hpTarget
	if cur.Kind == statuseffect.KindDead {
		t, err := reviveHP(s, cur.CharacterID, hp)
		if err != nil {
			return cur, nil, err
		}
		revive = t
	}
	return cur, revive, nil
}

func (uc *StatusEffectsUC) Remove(
	s *matchsession.MatchSession, masterUUID, callerUUID, id uuid.UUID, hp *int,
) (StatusEffectChange, error) {
	if err := uc.guard(s, masterUUID, callerUUID); err != nil {
		return StatusEffectChange{}, err
	}
	cur, revive, err := checkRemovalTarget(s, id, hp)
	if err != nil {
		return StatusEffectChange{}, err
	}
	next, removed, err := statuseffect.Remove(s.StatusEffectsOf(cur.CharacterID), id)
	if err != nil {
		return StatusEffectChange{}, err
	}
	change := StatusEffectChange{
		Characters:    []uuid.UUID{cur.CharacterID},
		Writes:        []statuseffect.Write{{Delete: true, Effect: removed, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved}}},
		HiddenChanged: removed.Kind == statuseffect.KindHidden,
	}
	switch removed.Kind {
	case statuseffect.KindFreezing:
		var children []statuseffect.Write
		next, children = matchsession.ColdChildren(next, removed, removed.Params.Cold.Step, 0, time.Now().Truncate(time.Microsecond))
		change.Writes = append(change.Writes, children...)
	case statuseffect.KindDead:
		for i, e := range next {
			if e.Kind == statuseffect.KindFreezing && e.Params.Cold.UnconsciousRises > 0 {
				e.Params.Cold.UnconsciousRises = 0
				e.UpdatedAt = time.Now().Truncate(time.Microsecond)
				next[i] = e
				change.Writes = append(change.Writes, statuseffect.ApplyWrites(nil, &e)...)
			}
		}
	}
	s.ReplaceStatusEffects(cur.CharacterID, next)
	if revive != nil {
		old := revive.bar.GetCurrent()
		if err := revive.bar.SetCurrent(revive.hp); err != nil {
			// Já conferido contra o máximo em reviveHP: falhar aqui é um defeito.
			return StatusEffectChange{}, fmt.Errorf("set revive hp of %s: %w", cur.CharacterID, err)
		}
		change.HP = []HPChange{{
			CharacterID: cur.CharacterID, Sheet: revive.sheet, PreviousHP: old, NewHP: revive.hp, Delta: revive.hp - old,
		}}
	}
	return change, nil
}

// hpTarget é o HP que a remoção do Morto vai pôr na barra de vida da ficha.
type hpTarget struct {
	sheet *csSheet.CharacterSheet
	bar   interface {
		GetCurrent() int
		SetCurrent(int) error
	}
	hp int
}

// reviveHP decide o HP com que o personagem volta do Morto (decisão do dono 4): o dado pelo
// mestre, dentro de [mínimo, máximo] da barra; sem ele, o mínimo — só se o HP estiver abaixo
// dele (nunca rebaixa). nil quando o HP fica como está.
func reviveHP(s *matchsession.MatchSession, charID uuid.UUID, hp *int) (*hpTarget, error) {
	sheet, err := s.GetCharSheet(charID)
	if err != nil {
		return nil, err
	}
	bar, ok := sheet.GetAllStatusBar()[enum.Health]
	if !ok || bar == nil {
		if hp != nil {
			return nil, invalidParams("Esta ficha não tem barra de vida.")
		}
		return nil, nil
	}
	lo, hi := bar.GetMin(), bar.GetMax()
	if hp != nil {
		if *hp < lo || *hp > hi {
			return nil, invalidParams(fmt.Sprintf("O HP precisa ficar entre %d e %d.", lo, hi))
		}
		// O mesmo HP de agora não é mudança: nada a gravar nem a avisar.
		if *hp == bar.GetCurrent() {
			return nil, nil
		}
		return &hpTarget{sheet: sheet, bar: bar, hp: *hp}, nil
	}
	if bar.GetCurrent() >= lo {
		return nil, nil
	}
	return &hpTarget{sheet: sheet, bar: bar, hp: lo}, nil
}

var _ IStatusEffects = (*StatusEffectsUC)(nil)
