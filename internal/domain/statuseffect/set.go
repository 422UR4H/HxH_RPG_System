package statuseffect

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/google/uuid"
)

const maxAliasRunes = 60

func cloneAll(es []Effect) []Effect {
	out := make([]Effect, len(es))
	for i, e := range es {
		out[i] = e.Clone()
	}
	return out
}

// bringsAlong é o que cada status traz junto ao ser aplicado.
var bringsAlong = map[Kind][]Kind{
	KindUnconscious: {KindProne},
}

// BringsAlong diz o que o status traz junto ao ser aplicado (hoje: Inconsciente traz Caído).
func BringsAlong(k Kind) []Kind {
	return slices.Clone(bringsAlong[k])
}

// validBringAlong recusa uma chave de "traz junto" que o tipo não traz.
func validBringAlong(d Draft) error {
	for k := range d.BringAlong {
		if !slices.Contains(bringsAlong[d.Kind], k) {
			return errtext.Wrap(ErrInvalidParams, "Esse efeito não traz "+k.Label()+".")
		}
	}
	return nil
}

// wantsAlong diz se o mestre deixou o tipo vir junto (ausente = vem).
func wantsAlong(d Draft, k Kind) bool {
	v, ok := d.BringAlong[k]
	return !ok || v
}

// notSelfHolder recusa o Preso em que o personagem segura a si mesmo.
func notSelfHolder(p Params, characterID uuid.UUID) error {
	if p.HolderID != nil && *p.HolderID == characterID {
		return ErrSelfHolder
	}
	return nil
}

func normAlias(s string) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxAliasRunes {
		return "", invalid("alias")
	}
	return s, nil
}

// sumsOnReapply diz se reaplicar o tipo soma no existente (E11): Sangrando, Queimando e
// Envenenado somam a intensidade; o Atordoado, os pontos. Os outros são recusados.
func sumsOnReapply(k Kind) bool {
	return LosesHP(k) || k == KindStunned
}

// Apply aplica um efeito ao conjunto atual do personagem. Devolve o novo
// conjunto e o que foi acrescentado (Inconsciente traz Caído, se ainda não há e o mestre não o
// deixou de fora em BringAlong).
// Reaplicar um tipo que soma (sumsOnReapply) num personagem que já o tem não acrescenta nada:
// merged é o existente com a intensidade ou os pontos somados e a mesma reserva.
// A soma automática preserva o apelido e a audiência. Pontos não definidos somam como 0.
// Se nada muda, merged é nil e next é igual a current (nada a gravar).
// Nunca altera current; falha sem devolver conjunto.
func Apply(current []Effect, characterID uuid.UUID, d Draft, newID func() uuid.UUID, now time.Time) (next, added []Effect, merged *Effect, err error) {
	return ApplyWithSumFields(current, characterID, d, SumFields{}, newID, now)
}

// SumFields indica quais campos do pedido do mestre também valem na soma.
// A escolha fica fora de Draft porque a falha de um teste usa o mesmo rascunho.
type SumFields struct {
	Alias, Audience bool
}

// ApplyWithSumFields aplica como Apply e substitui na soma os campos indicados.
func ApplyWithSumFields(
	current []Effect, characterID uuid.UUID, d Draft, fields SumFields, newID func() uuid.UUID, now time.Time,
) (next, added []Effect, merged *Effect, err error) {
	if err := validBringAlong(d); err != nil {
		return nil, nil, nil, err
	}
	params, err := Normalize(d.Kind, d.Sense, d.Aptitude, d.Params)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := notSelfHolder(params, characterID); err != nil {
		return nil, nil, nil, err
	}
	alias, err := normAlias(d.Alias)
	if err != nil {
		return nil, nil, nil, err
	}
	if d.Audience != nil {
		if err := d.Audience.Validate(); err != nil {
			return nil, nil, nil, err
		}
	}
	e := Effect{
		ID: newID(), CharacterID: characterID,
		Kind: d.Kind, Sense: d.Sense, Aptitude: d.Aptitude,
		Params: params, Alias: alias, Audience: cloneAudience(d.Audience),
		AppliedAt: now, UpdatedAt: now,
	}
	for i, c := range current {
		if c.Identity() != e.Identity() {
			continue
		}
		if !sumsOnReapply(e.Kind) {
			return nil, nil, nil, wrapAlready(e.Identity())
		}
		next = cloneAll(current)
		m := &next[i]
		if fields.Alias {
			m.Alias = e.Alias
		}
		if fields.Audience {
			m.Audience = e.Audience
		}
		if params.Intensity == 0 && params.Points == 0 && m.Alias == c.Alias && sameAudience(m.Audience, c.Audience) {
			return next, nil, nil, nil
		}
		m.Params.Intensity += params.Intensity
		m.Params.Points += params.Points
		m.UpdatedAt = now
		out := m.Clone()
		return next, nil, &out, nil
	}
	added = []Effect{e}
	if d.Kind == KindUnconscious && wantsAlong(d, KindProne) && !has(current, Identity{Kind: KindProne}) {
		// Inconsciente traz Caído, com parâmetros, apelido e audiência padrão.
		added = append(added, Effect{
			ID: newID(), CharacterID: characterID, Kind: KindProne,
			AppliedAt: now, UpdatedAt: now,
		})
	}
	next = append(cloneAll(current), cloneAll(added)...)
	return next, added, nil, nil
}

func sameAudience(a, b *Audience) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Everyone == b.Everyone && a.Owner == b.Owner && slices.Equal(a.Players, b.Players)
}

// ApplyWrites é o que gravar do resultado de um Apply, a forma única de todo chamador: o merged
// (reaplicar soma, E11) como edição e cada added como aplicação, nessa ordem. Vazio quando nada
// mudou (merged nil e added vazio).
func ApplyWrites(added []Effect, merged *Effect) []Write {
	out := make([]Write, 0, len(added)+1)
	if merged != nil {
		out = append(out, Write{Effect: merged.Clone(), Event: &Event{Change: ChangeEdited}})
	}
	for _, e := range added {
		out = append(out, Write{Effect: e.Clone(), Event: &Event{Change: ChangeApplied}})
	}
	return out
}

func has(es []Effect, id Identity) bool {
	for _, e := range es {
		if e.Identity() == id {
			return true
		}
	}
	return false
}

// ValidateEdit confere o pedido sem ler o progresso do efeito. O relógio
// ainda pode acrescentar o primeiro ponto de frio antes de Edit.
func ValidateEdit(e Effect, p Patch) error {
	if p.Params != nil {
		if _, err := editParams(e, *p.Params); err != nil {
			return err
		}
	}
	return editAliasAndAudience(&e, p)
}

func editParams(e Effect, in ParamsInput) (Params, error) {
	params, err := NormalizeEdit(e.Kind, e.Sense, e.Aptitude, in)
	if err != nil {
		return Params{}, err
	}
	return params, notSelfHolder(params, e.CharacterID)
}

func editAliasAndAudience(e *Effect, p Patch) error {
	if p.Alias != nil {
		alias, err := normAlias(*p.Alias)
		if err != nil {
			return err
		}
		e.Alias = alias
	}
	if p.SetAudience {
		if p.Audience != nil {
			if err := p.Audience.Validate(); err != nil {
				return err
			}
		}
		e.Audience = cloneAudience(p.Audience)
	}
	return nil
}

// Edit troca os parâmetros (inteiros), o apelido e/ou a audiência de um efeito. A reserva da
// perda de Vida é só leitura: fica a que o efeito tem.
// Intensidade 0 num tipo que perde Vida (NormalizeEdit) tira o efeito: removed é true, edited
// é o efeito como ficou (intensidade 0), next não o tem mais e lastDiscount é a Vida do último
// desconto (LastDiscount da reserva), que quem chama aplica.
func Edit(current []Effect, id uuid.UUID, p Patch, now time.Time) (next []Effect, edited Effect, removed bool, lastDiscount int, err error) {
	idx := indexOf(current, id)
	if idx < 0 {
		return nil, Effect{}, false, 0, wrapNotFound()
	}
	e := current[idx].Clone()
	if p.Params != nil {
		params, err := editParams(e, *p.Params)
		if err != nil {
			return nil, Effect{}, false, 0, err
		}
		if e.Kind == KindFreezing {
			if err := preserveColdProgress(&params, e.Params); err != nil {
				return nil, Effect{}, false, 0, err
			}
		}
		params.ColdSource = e.Params.ColdSource
		if params.ColdSource != uuid.Nil && e.Sense == SenseTact {
			// O toque pertence ao frio. As faces que o mestre acrescentou ficam ao aquecer.
			if !slices.Contains(params.Faces, FaceTouch) {
				params.ColdSource = uuid.Nil
			} else {
				params.ColdTouch = len(params.Faces) > 1
			}
		}
		params.Reserve = e.Params.Reserve
		e.Params = params
	}
	if err := editAliasAndAudience(&e, p); err != nil {
		return nil, Effect{}, false, 0, err
	}
	e.UpdatedAt = now
	next = cloneAll(current)
	if LosesHP(e.Kind) && e.Params.Intensity == 0 {
		next = append(next[:idx], next[idx+1:]...)
		return next, e.Clone(), true, LastDiscount(e.Params.Reserve), nil
	}
	next[idx] = e
	return next, e.Clone(), false, 0, nil
}

// Remove tira um efeito pelo id. Caído e Inconsciente são independentes
// (decisão do dono 7): remover um não remove o outro.
func Remove(current []Effect, id uuid.UUID) (next []Effect, removed Effect, err error) {
	idx := indexOf(current, id)
	if idx < 0 {
		return nil, Effect{}, wrapNotFound()
	}
	removed = current[idx].Clone()
	next = cloneAll(current)
	next = append(next[:idx], next[idx+1:]...)
	return next, removed, nil
}

func indexOf(es []Effect, id uuid.UUID) int {
	for i, e := range es {
		if e.ID == id {
			return i
		}
	}
	return -1
}
