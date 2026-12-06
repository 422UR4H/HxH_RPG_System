package statuseffect

import (
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/google/uuid"
)

// Audience é a lista de quem vê um efeito. Everyone = todos; Players vazio (nil ou não) =
// só o mestre; Owner = o mestre e o dono de cada personagem que carrega o efeito (num NPC, só
// o mestre); já um *Audience nil no Effect é o padrão do tipo. O dono não entra implicitamente
// nas outras formas. Owner não combina com Everyone nem com Players.
type Audience struct {
	Everyone bool
	Owner    bool
	Players  []uuid.UUID
}

// Viewer é quem olha: o usuário e se ele é o mestre da mesa.
type Viewer struct {
	UserID   uuid.UUID
	IsMaster bool
}

// Subject é o personagem que carrega o efeito.
type Subject struct {
	OwnerID uuid.UUID
	IsNPC   bool
}

// Validate recusa Everyone junto de jogadores, jogador repetido e uuid.Nil.
// Lista vazia é válida: significa só o mestre.
func (a Audience) Validate() error {
	if a.Owner && (a.Everyone || len(a.Players) > 0) {
		return errtext.Wrap(ErrInvalidAudience, "Escolha o dono do personagem ou outra forma de visibilidade, não as duas.")
	}
	if a.Everyone && len(a.Players) > 0 {
		return errtext.Wrap(ErrInvalidAudience, "Escolha todos ou jogadores específicos, não os dois.")
	}
	seen := make(map[uuid.UUID]struct{}, len(a.Players))
	for _, p := range a.Players {
		if p == uuid.Nil {
			return errtext.Wrap(ErrInvalidAudience, "Um dos jogadores escolhidos não é válido.")
		}
		if _, dup := seen[p]; dup {
			return errtext.Wrap(ErrInvalidAudience, "Um jogador foi escolhido duas vezes.")
		}
		seen[p] = struct{}{}
	}
	return nil
}

// Listed diz se a lista de quem vê (ou o padrão do tipo) inclui este
// espectador. A visão (névoa) NÃO entra aqui: a sala a soma depois.
func Listed(e Effect, v Viewer, s Subject, pcPublicByDefault bool) bool {
	if v.IsMaster {
		return true
	}
	if e.Audience != nil {
		if e.Audience.Owner {
			return !s.IsNPC && v.UserID == s.OwnerID
		}
		if e.Audience.Everyone {
			return true
		}
		for _, p := range e.Audience.Players {
			if p == v.UserID {
				return true
			}
		}
		return false
	}
	switch {
	case e.Kind.PublicByDefault():
		return true
	case s.IsNPC:
		return false
	case pcPublicByDefault:
		return true
	}
	return v.UserID == s.OwnerID
}
