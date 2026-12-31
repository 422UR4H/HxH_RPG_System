package matchsession

import (
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// A morte no fechamento do turno (decisão do dono 4): o sistema aplica o Morto a quem o dano
// que o fechamento DE FATO aplicou deixou com o HP abaixo do mínimo da barra (um além do
// máximo negativo). Decidido pelo HP aplicado, não pelo "dies" da resolução: o cálculo é uma
// prévia, o fechamento é o que vale.

// LoadDeathRemovals recupera a memória de quem teve Morto removido nesta partida.
// Se a ficha morreu de novo, DeadMarks dá precedência ao efeito atual.
func (s *MatchSession) LoadDeathRemovals(ids []uuid.UUID) {
	for _, id := range ids {
		if s.charSheets[id] != nil {
			s.everDead[id] = true
		}
	}
}

// IsDead diz se o personagem tem o Morto.
func (s *MatchSession) IsDead(charID uuid.UUID) bool {
	for _, e := range s.statusEffects[charID] {
		if e.Kind == statuseffect.KindDead {
			return true
		}
	}
	return false
}

// DeathBySystem aplica o Morto a quem está com o HP abaixo do mínimo da barra (um além do máximo
// negativo) e ainda não o tem. Devolve a gravação (a aplicação, com o evento ChangeApplied que a
// sala carimba) e true; false quando nada mudou. Marca o personagem como já morto na partida
// (everDead), mas NÃO mexe na fila: quem chama tira o que o morto tinha pendente
// (DropRefusedByStatusWithReactions), cada um a seu tempo.
func (s *MatchSession) DeathBySystem(charID uuid.UUID, now time.Time) (statuseffect.Write, bool) {
	sheet := s.charSheets[charID]
	if s.IsDead(charID) || sheet == nil {
		return statuseffect.Write{}, false
	}
	bar, ok := sheet.GetAllStatusBar()[enum.Health]
	if !ok || bar == nil || bar.GetCurrent() >= bar.GetMin() {
		return statuseffect.Write{}, false
	}
	return s.markDead(charID, now)
}

// markDead é o caminho comum da morte por dano e por frio.
func (s *MatchSession) markDead(charID uuid.UUID, now time.Time) (statuseffect.Write, bool) {
	next, added, _, err := statuseffect.Apply(s.statusEffects[charID], charID,
		statuseffect.Draft{Kind: statuseffect.KindDead}, uuid.New, now)
	if err != nil {
		// O Morto não tem parâmetros nem traz outro efeito: falhar aqui é um defeito.
		log.Printf("matchsession: Morto não aplicado em %s: %v", charID, err)
		return statuseffect.Write{}, false
	}
	s.ReplaceStatusEffects(charID, next)
	// Sem Morto antes, o Apply acrescenta exatamente um efeito.
	return statuseffect.Write{
		Effect: added[0].Clone(), Event: &statuseffect.Event{Change: statuseffect.ChangeApplied},
	}, true
}

// applyDeaths aplica o Morto a cada ficha danificada que ficou abaixo do mínimo e ainda não
// estava morta, e tira da fila (pelo mesmo caminho de qualquer status) o que ela tinha
// pendente. Devolve as gravações (uma aplicação por morto, com o evento ChangeApplied que a sala
// carimba), as ações que saíram da fila, para a sala gravá-las como canceladas pelo mestre, e as
// reações não abertas do morto que o Morto trocou pela sentada num turno aberto (uma cobrança do
// relógio ou do tempo real com turno aberto, I-1 da revisão final): a sala refaz a resolução. No fechamento do turno não há turno
// aberto, e as trocas vêm vazias.
func (s *MatchSession) applyDeaths(damaged []DamagedCharacter, now time.Time) ([]statuseffect.Write, []StatusDrop, []DeathSwap) {
	var writes []statuseffect.Write
	var drops []StatusDrop
	var swaps []DeathSwap
	for _, dc := range damaged {
		w, ok := s.DeathBySystem(dc.CharacterID, now)
		if !ok {
			continue
		}
		writes = append(writes, w)
		d, swapped := s.DropRefusedByStatusWithReactions(dc.CharacterID)
		drops = append(drops, d...)
		if len(swapped) > 0 {
			swaps = append(swaps, DeathSwap{CharacterID: dc.CharacterID, EffectID: w.Effect.ID, Reactions: swapped})
		}
	}
	return writes, drops, swaps
}

// LoseHPBySystem tira hp de Vida do personagem pelo caminho do dano (applyDamage, que sobe o
// statusVersion) e, se ele passou do mínimo da barra, aplica o Morto na hora (D8) — o último
// desconto da edição para intensidade 0 (E15). Não mexe na fila: quem chama a tira, como em
// DeathBySystem. nil, nil quando nada mudou (hp <= 0, ficha fora da partida).
func (s *MatchSession) LoseHPBySystem(charID uuid.UUID, hp int, now time.Time) (*DamagedCharacter, *statuseffect.Write) {
	dc, hit := s.applyDamage(service.CharacterResult{TargetID: charID, EffectiveDamage: hp})
	if !hit {
		return nil, nil
	}
	if w, died := s.DeathBySystem(charID, now); died {
		return &dc, &w
	}
	return &dc, nil
}
