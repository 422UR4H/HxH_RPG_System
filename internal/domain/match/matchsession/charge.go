package matchsession

import (
	"log"
	"slices"
	"sort"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/errtext"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// O motor de cobrança dos status (plano 2026-12-19, E1–E6). Cada segundo da história depois da
// marca "cobrado até" do relógio é um round de status, cobrado uma vez. A cobrança roda primeiro
// numa simulação (SimulateCharge), sobre cópias dos efeitos e da Vida, com os dados de verdade;
// a aplicação (ApplyCharge) escreve o resultado dessa mesma simulação, sem rolar de novo. A sala
// segura o r.mu, grava e anuncia; aqui não há I/O.
//
// Por segundo, por personagem vivo com efeitos (L4, E3): (a) a perda de Vida de cada efeito que
// perde Vida (ChargeHP); Vida abaixo do mínimo da barra = morte naquele segundo (o caminho do
// DeathBySystem), e o personagem para de ser cobrado; (b) o Inconsciente que sangra rola Cura e o
// total sai do Sangrando (Discount; o último desconto tira Vida na hora e também pode matar);
// (c) cada recuperação com pontos rola o seu teste e o total sai dos pontos (Recover),
// e (d) por último a barra de frio e os efeitos dos degraus.
//
// O trecho de uma cobrança é (From, To]: From é a marca antes dela (exclusiva), To a marca
// depois (inclusiva) — a mesma forma do livro (statustick) e do clock_jump_preview.

// ChargeCause é o caminho que cobrou: round · clock · realTime (o mesmo tipo do livro).
type ChargeCause = statustick.Cause

const (
	ChargeRound    = statustick.CauseRound
	ChargeClock    = statustick.CauseClock
	ChargeRealTime = statustick.CauseRealTime
)

// ErrChargePlanStale: entre a simulação e a aplicação um efeito, a Vida ou a marca mudou.
var ErrChargePlanStale = errtext.Sentence("A situação mudou desde a prévia. Peça o salto de novo.")

// ChargeResult é o que ApplyCharge mudou na sessão, para a sala gravar e anunciar.
type ChargeResult struct {
	// Charge é a linha do livro de cobranças (já guardada no livro em memória da sessão).
	Charge statustick.Charge
	// Writes são as mudanças dos efeitos (intensidade, reserva, pontos; os que saíram), com o
	// evento (edited/removed) que a sala carimba.
	Writes []statuseffect.Write
	// Characters são as fichas cujos efeitos mudaram (sem contar o Morto), em ordem estável.
	Characters []uuid.UUID
	// Damaged é a Vida aplicada, uma por personagem, com o total perdido na cobrança.
	Damaged []DamagedCharacter
	// Deaths são as aplicações do Morto (evento ChangeApplied); DeathDrops, as ações da fila
	// que o Morto ou o Inconsciente do frio tirou.
	Deaths     []statuseffect.Write
	DeathDrops []StatusDrop
	// DeathSwaps são as reações não abertas que o Morto ou o Inconsciente trocou pela sentada no turno
	// aberto (só uma cobrança do relógio ou do tempo real pode correr com turno aberto).
	DeathSwaps []DeathSwap
	// Tests são os testes automáticos da cobrança (Cura, recuperações e frio), já rolados. Os leitores
	// ficam para a sala (Viewers vazio, ViewersFixed false).
	Tests []*skilltest.Check
	// StoppedBeforeDeath: a cobrança parou no segundo anterior a uma morte (tempo real).
	StoppedBeforeDeath *time.Time
	// Recovered são quem ganhou a sobra das recuperações (E4) no ledger: o round fechado
	// re-deriva as ações deles na fila com o round novo de pé.
	Recovered []uuid.UUID
}

// EndingEffect é um efeito que sai na cobrança (zerou).
type EndingEffect struct {
	ID   uuid.UUID
	Kind statuseffect.Kind
}

// ChargePreview é o resumo de um personagem na simulação (o clock_jump_preview).
type ChargePreview struct {
	CharacterID uuid.UUID
	HPLost      int
	// HP é a Vida no fim do trecho (ou no segundo da morte); MaxHP, o máximo da barra.
	HP, MaxHP int
	Dies      bool
	DiesAt    *time.Time
	Ending    []EndingEffect
}

// ChargePlan é uma simulação guardada: o que ApplyCharge escreve se nada mudou desde ela.
type ChargePlan struct {
	// ID é o id da cobrança (a linha do livro e o TickID dos testes automáticos).
	ID    uuid.UUID
	Cause ChargeCause
	// From é a marca no instante da simulação; To, até onde ela cobrou (o destino pedido, ou o
	// segundo anterior à morte com stopBeforeDeath).
	From, To time.Time
	// StoppedBeforeDeath é o segundo em que a simulação parou antes de uma morte (nil = não
	// parou); a morte seria no segundo seguinte.
	StoppedBeforeDeath *time.Time
	lastActivity       time.Time // último segundo com perda, reserva, teste ou progresso do frio
	version            uint64
	chars              []*simChar
	tests              []*skilltest.Check
	// dying são os personagens que morreriam no segundo seguinte a StoppedBeforeDeath (o
	// dying_warning do mestre).
	dying []uuid.UUID
}

// Dying são os personagens que morreriam no segundo depois de StoppedBeforeDeath; vazio quando a
// simulação não parou antes de uma morte.
func (p *ChargePlan) Dying() []uuid.UUID {
	if p == nil {
		return nil
	}
	return slices.Clone(p.dying)
}

// simChar é um personagem na simulação: cópias dos efeitos e da Vida.
type simChar struct {
	id             uuid.UUID
	startHP, hp    int
	minHP, maxHP   int
	start, effects []statuseffect.Effect
	losses         []statustick.Loss
	diedAt         *time.Time
	leftover       int
	coldDeath      bool
	transitions    []statuseffect.Write // mudanças intermediárias e saídas na ordem da simulação
	// stalled são os efeitos cujo teste (Cura ou recuperação) falhou automaticamente nesta
	// cobrança (Outcome.AutoFailed: o total é 0 por estrutura e nunca anda), então rola uma vez e
	// é pulado no resto dela, e a conta do fim pode entrar. Um total <= 0 por azar (falha crítica,
	// penalidade) não trava: não desconta naquele segundo e rola de novo no seguinte.
	stalled map[uuid.UUID]bool
}

func (c *simChar) clone() *simChar {
	out := *c
	out.effects = cloneEffects(c.effects)
	out.losses = slices.Clone(c.losses)
	if c.stalled != nil {
		out.stalled = make(map[uuid.UUID]bool, len(c.stalled))
		for k, v := range c.stalled {
			out.stalled[k] = v
		}
	}
	return &out
}

func (c *simChar) lose(at time.Time, hp int) {
	if hp <= 0 {
		return
	}
	c.hp -= hp
	if n := len(c.losses); n > 0 && c.losses[n-1].At.Equal(at) {
		c.losses[n-1].HP += hp
		return
	}
	c.losses = append(c.losses, statustick.Loss{At: at, HP: hp})
}

func (c *simChar) hpLost() int { return c.startHP - c.hp }

func (c *simChar) has(k statuseffect.Kind) bool {
	return slices.ContainsFunc(c.effects, func(e statuseffect.Effect) bool { return e.Kind == k })
}

// rollPending diz se o personagem ainda rola algo: a Cura do Inconsciente que sangra, o frio
// ou uma recuperação com pontos, fora as travadas (stalled).
func (c *simChar) rollPending() bool {
	if c.diedAt != nil {
		return false
	}
	if c.has(statuseffect.KindFreezing) || c.healTarget() >= 0 {
		return true
	}
	for _, e := range c.effects {
		if _, ok := statuseffect.RecoveryOf(e); ok && !c.stalled[e.ID] {
			return true
		}
	}
	return false
}

// healTarget é o índice do Sangrando que a Cura do Inconsciente desconta (-1 = nenhum, ou travado).
func (c *simChar) healTarget() int {
	if !c.has(statuseffect.KindUnconscious) {
		return -1
	}
	i := slices.IndexFunc(c.effects, func(e statuseffect.Effect) bool { return e.Kind == statuseffect.KindBleeding })
	if i >= 0 && c.stalled[c.effects[i].ID] {
		return -1
	}
	return i
}

// stall marca o efeito como travado quando o teste falhou automaticamente.
func (c *simChar) stall(id uuid.UUID, out *service.RollOutcome) {
	if out == nil || !out.AutoFailed {
		return
	}
	if c.stalled == nil {
		c.stalled = map[uuid.UUID]bool{}
	}
	c.stalled[id] = true
}

func (c *simChar) remove(i int, last statuseffect.Effect) {
	c.transitions = append(c.transitions, statuseffect.Write{
		Delete: true, Effect: last.Clone(), Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved},
	})
	c.effects = slices.Delete(c.effects, i, i+1)
}

// changed diz se a cobrança mudou o efeito (só intensidade, reserva e pontos mudam aqui).
func changed(a, b statuseffect.Effect) bool {
	return a.Params.Intensity != b.Params.Intensity || a.Params.Reserve != b.Params.Reserve ||
		a.Params.Points != b.Params.Points
}

// SimulateCharge simula a cobrança de ChargedThrough()+1s até `to` (normalizado ao segundo), sem
// mudar a sessão. nil quando não há o que cobrar: relógio sem hora ou `to` não passa da marca
// (o mesmo tempo nunca é cobrado duas vezes). Sem ninguém a cobrar, o plano vem vazio, e
// aplicá-lo só move a marca. stopBeforeDeath (tempo real) para no segundo anterior à primeira
// morte.
func (s *MatchSession) SimulateCharge(to time.Time, cause ChargeCause, stopBeforeDeath bool) *ChargePlan {
	if !s.clock.IsSet() {
		return nil
	}
	mark := s.clock.ChargedThrough()
	to = clockNorm(to)
	if !to.After(mark) {
		return nil
	}
	p := &ChargePlan{ID: uuid.New(), Cause: cause, From: mark, To: to, lastActivity: mark, version: s.statusVersion}
	for _, id := range s.CharactersWithStatusEffects() {
		if s.IsDead(id) {
			continue
		}
		sheet := s.charSheets[id]
		if sheet == nil {
			continue
		}
		bar, ok := sheet.GetAllStatusBar()[enum.Health]
		if !ok || bar == nil {
			continue
		}
		es := s.statusEffects[id]
		p.chars = append(p.chars, &simChar{
			id: id, startHP: bar.GetCurrent(), hp: bar.GetCurrent(), minHP: bar.GetMin(), maxHP: bar.GetMax(),
			start: cloneEffects(es), effects: cloneEffects(es),
		})
	}
	if len(p.chars) > 0 {
		s.runCharge(p, stopBeforeDeath)
	}
	return p
}

// runCharge anda segundo a segundo enquanto alguém rola; daí em diante é só conta (chargeTail).
//
// Dentro de um segundo, a fase (a) — a perda de Vida e a morte — roda para TODOS antes de qualquer
// rolagem de (b) ou (c). Os personagens são independentes, então a ordem (a), (b), (c) de cada um
// fica a mesma; o ganho é que stopBeforeDeath acha o segundo que mata antes de qualquer dado cair
// nele, e nenhum dado é descartado ("os dados caem uma vez"). A única morte que não se vê antes é
// a do último desconto da Cura em (b), que depende do dado daquele segundo: ela entra direto,
// mesmo no tempo real.
func (s *MatchSession) runCharge(p *ChargePlan, stop bool) {
	for t := p.From.Add(time.Second); !t.After(p.To); t = t.Add(time.Second) {
		if !slices.ContainsFunc(p.chars, (*simChar).rollPending) {
			s.chargeTail(p, t, stop)
			return
		}
		// O intervalo de Nen pode durar mais do que o salto. Quando só o frio
		// anda, avançamos até a véspera do primeiro ponto em uma conta.
		if skipped := p.skipColdSeconds(int(p.To.Sub(t)/time.Second) + 1); skipped > 0 {
			t = t.Add(time.Duration(skipped-1) * time.Second)
			p.lastActivity = t // O intervalo parcial de frio avançou.
			continue
		}
		var snap []*simChar
		if stop {
			snap = make([]*simChar, len(p.chars))
			for i, c := range p.chars {
				snap[i] = c.clone()
			}
		}
		died := false
		for _, c := range p.chars {
			if c.diedAt == nil && (chargeLoss(c, t) || stop && c.freezesNext()) {
				c.diedAt = &t
				died = true
			}
		}
		if stop && died {
			// O segundo que mataria não acontece: volta ao retrato (nenhum dado caiu nele) e
			// para no anterior.
			for _, c := range p.chars {
				if c.diedAt != nil && c.diedAt.Equal(t) {
					p.dying = append(p.dying, c.id)
				}
			}
			p.chars = snap
			p.stopAt(t.Add(-time.Second))
			return
		}
		p.lastActivity = t // Havia rolagem ou frio pendente, ou a perda de Vida matou antes.
		for _, c := range p.chars {
			if c.diedAt == nil {
				s.chargeRolls(p, c, t)
				if c.diedAt == nil {
					s.chargeCold(p, c, t)
				}
			}
		}
	}
}

func (p *ChargePlan) stopAt(prev time.Time) {
	p.StoppedBeforeDeath = &prev
	p.To = prev
}

// chargeLoss é a fase (a) do segundo t: a perda de Vida de cada efeito que perde Vida. true = o
// personagem morreu em t (Vida abaixo do mínimo da barra).
func chargeLoss(c *simChar, t time.Time) bool {
	lost := 0
	for i, e := range c.effects {
		if statuseffect.LosesHP(e.Kind) {
			hp, next := statuseffect.ChargeHP(e)
			c.effects[i] = next
			lost += hp
		}
	}
	c.lose(t, lost)
	if c.hp < c.minHP {
		c.diedAt = &t
		return true
	}
	return false
}

// chargeRolls são as fases (b) e (c) do segundo t de um personagem vivo, na ordem da L4.
func (s *MatchSession) chargeRolls(p *ChargePlan, c *simChar, t time.Time) {
	// (b) a Cura de quem sangra desacordado
	if i := c.healTarget(); i >= 0 {
		e := c.effects[i]
		ck := s.automaticCheck(p, c, e, statuseffect.TestRef{Skill: enum.Heal})
		c.stall(e.ID, ck.Outcome)
		next, gone, hp := statuseffect.Discount(e, max(ck.Outcome.Total, 0))
		if gone {
			c.remove(i, next)
		} else {
			c.effects[i] = next
		}
		// O último desconto tira Vida na hora: abaixo do mínimo, morre aqui e não rola mais.
		c.lose(t, hp)
		if c.hp < c.minHP {
			c.diedAt = &t
			return
		}
	}
	// (c) as recuperações
	for i := 0; i < len(c.effects); {
		e := c.effects[i]
		ref, ok := statuseffect.RecoveryOf(e)
		if !ok || c.stalled[e.ID] {
			i++
			continue
		}
		ck := s.automaticCheck(p, c, e, ref)
		c.stall(e.ID, ck.Outcome)
		next, gone, left := statuseffect.Recover(e, max(ck.Outcome.Total, 0))
		if p.Cause == ChargeRound && left > 0 {
			// A sobra só vale no round disputado (L10, E4).
			ck.Leftover = left
			c.leftover += left
		}
		// A recuperação do Tato de outra causa não cura o toque emprestado pelo frio.
		if gone && !e.Params.ColdTouch {
			c.remove(i, next)
			continue
		}
		if gone {
			next.Params = statuseffect.Params{
				Level: statuseffect.SenseImpaired, Faces: []statuseffect.TouchFace{statuseffect.FaceTouch},
				ColdSource: e.Params.ColdSource, Disadvantage: 1, Exit: statuseffect.ExitCause,
			}
		}
		// O frio pode editar ou tirar o mesmo Tato ainda neste segundo.
		// Guarde o resultado da recuperação antes que esse estado se perca.
		if e.Sense == statuseffect.SenseTact && changed(e, next) && c.has(statuseffect.KindFreezing) {
			c.transitions = append(c.transitions, statuseffect.ApplyWrites(nil, &next)...)
		}
		c.effects[i] = next
		i++
	}
}

// automaticCheck rola um teste automático do personagem contra o efeito, pelos dados da sessão,
// lendo os efeitos da simulação (não os da sessão).
func (s *MatchSession) automaticCheck(p *ChargePlan, c *simChar, against statuseffect.Effect, ref statuseffect.TestRef) *skilltest.Check {
	id := against.ID
	ck := &skilltest.Check{
		ID: uuid.New(), CharacterID: c.id,
		Origin:       skilltest.Origin{Kind: skilltest.OriginAutomatic, TickID: p.ID},
		Subject:      skilltest.Subject{Skill: ref.Skill, Attribute: ref.Attribute, Face: ref.Face},
		Producer:     skilltest.ProducerSystem,
		State:        skilltest.StateRolled,
		NoDifficulty: true,
		Against:      &id,
		Cause:        skilltest.CauseOfCharge(p.Cause),
	}
	status := service.StatusRollOf(c.effects, ck.Subject.StatusTest())
	out := s.deriveSkillTestReading(ck, false, 0, status)
	ck.Outcome = &out
	if out.AutoFailed {
		ck.AutoFailKinds = statuseffect.RollEffectOf(c.effects, ck.Subject.StatusTest()).AutoFailKinds
	}
	p.tests = append(p.tests, ck)
	return ck
}

// chargeTail cobra de t0 a p.To quando ninguém mais rola: só a perda de Vida, que é conta. Por
// efeito, depois de k segundos a Vida perdida é ⌊(reserva + k × intensidade) ÷ 10⌋, então o
// j-ésimo ponto cai no segundo ⌈(10j − reserva) ÷ intensidade⌉ e a morte é o menor k em que a
// soma passa do mínimo (busca binária). O laço é por ponto de Vida perdido (limitado pela
// morte), nunca por segundo: um salto de 48 h é instantâneo.
func (s *MatchSession) chargeTail(p *ChargePlan, t0 time.Time, stop bool) {
	n := int64(p.To.Sub(t0)/time.Second) + 1
	type bar struct {
		idx  int
		r, i int64
	}
	bars := make([][]bar, len(p.chars))
	cum := func(bs []bar, k int64) int64 {
		var total int64
		for _, b := range bs {
			total += (b.r + k*b.i) / 10
		}
		return total
	}
	deathK := make([]int64, len(p.chars)) // 0 = não morre no trecho
	firstDeath := int64(0)
	for ci, c := range p.chars {
		if c.diedAt != nil {
			continue
		}
		for i, e := range c.effects {
			if statuseffect.LosesHP(e.Kind) && e.Params.Intensity > 0 {
				bars[ci] = append(bars[ci], bar{idx: i, r: int64(e.Params.Reserve), i: int64(e.Params.Intensity)})
			}
		}
		if len(bars[ci]) == 0 || int64(c.hp)-cum(bars[ci], n) >= int64(c.minHP) {
			continue
		}
		k := int64(sort.Search(int(n), func(x int) bool {
			return int64(c.hp)-cum(bars[ci], int64(x)+1) < int64(c.minHP)
		})) + 1
		deathK[ci] = k
		if firstDeath == 0 || k < firstDeath {
			firstDeath = k
		}
	}
	limit := n
	if stop && firstDeath > 0 {
		limit = firstDeath - 1
		p.stopAt(t0.Add(time.Duration(firstDeath-2) * time.Second))
		for ci, c := range p.chars {
			if deathK[ci] == firstDeath {
				p.dying = append(p.dying, c.id)
			}
		}
	}
	at := func(k int64) time.Time { return t0.Add(time.Duration(k-1) * time.Second) }
	for ci, c := range p.chars {
		if len(bars[ci]) == 0 {
			continue
		}
		nc := limit
		if !stop && deathK[ci] > 0 {
			nc = deathK[ci]
		}
		if nc <= 0 {
			continue
		}
		if last := at(nc); last.After(p.lastActivity) {
			p.lastActivity = last
		}
		perSecond := map[int64]int{}
		for _, b := range bars[ci] {
			for j := int64(1); ; j++ {
				k := (10*j - b.r + b.i - 1) / b.i // ⌈(10j − r) ÷ i⌉
				if k > nc {
					break
				}
				perSecond[k]++
			}
			e := c.effects[b.idx]
			e.Params.Reserve = int((b.r + nc*b.i) % 10)
			c.effects[b.idx] = e
		}
		ks := make([]int64, 0, len(perSecond))
		for k := range perSecond {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		for _, k := range ks {
			c.lose(at(k), perSecond[k])
		}
		if !stop && deathK[ci] > 0 {
			d := at(deathK[ci])
			c.diedAt = &d
		}
	}
}

// Empty diz se a simulação não muda nada (aplicá-la só move a marca).
func (p *ChargePlan) Empty() bool {
	if p == nil {
		return true
	}
	if len(p.tests) > 0 {
		return false
	}
	for _, c := range p.chars {
		if c.hpLost() != 0 || c.diedAt != nil || len(c.transitions) > 0 {
			return false
		}
		if _, writes := c.writes(time.Time{}); len(writes) > 0 {
			return false
		}
	}
	return true
}

// LosesHP diz se alguém perde Vida na simulação (o salto do relógio pede prévia, E7).
func (p *ChargePlan) LosesHP() bool {
	if p == nil {
		return false
	}
	return slices.ContainsFunc(p.chars, func(c *simChar) bool { return c.hpLost() > 0 })
}

// NeedsPreview inclui a morte sem perda de Vida.
func (p *ChargePlan) NeedsPreview() bool {
	return p.LosesHP() || p != nil && slices.ContainsFunc(p.chars, func(c *simChar) bool { return c.coldDeath })
}

// Preview inclui perdas de Vida, mortes e efeitos que saem.
func (p *ChargePlan) Preview() []ChargePreview {
	if p == nil {
		return nil
	}
	var out []ChargePreview
	for _, c := range p.chars {
		if c.hpLost() == 0 && !c.coldDeath && !slices.ContainsFunc(c.transitions, func(w statuseffect.Write) bool { return w.Delete }) {
			continue
		}
		pv := ChargePreview{
			CharacterID: c.id, HPLost: c.hpLost(), HP: c.hp, MaxHP: c.maxHP,
			Dies: c.diedAt != nil, DiesAt: c.diedAt, Ending: []EndingEffect{},
		}
		for _, w := range c.transitions {
			if w.Delete {
				pv.Ending = append(pv.Ending, EndingEffect{ID: w.Effect.ID, Kind: w.Effect.Kind})
			}
		}
		out = append(out, pv)
	}
	return out
}

// Tests são os testes automáticos que a simulação rolou (cópia rasa da lista).
func (p *ChargePlan) Tests() []*skilltest.Check {
	if p == nil {
		return nil
	}
	return slices.Clone(p.tests)
}

// finalEffects é o conjunto do personagem no fim da simulação, com UpdatedAt nos que mudaram.
// O índice de start não acompanha effects depois de uma saída: casa por id.
func (c *simChar) writes(now time.Time) (final []statuseffect.Effect, writes []statuseffect.Write) {
	startByID := make(map[uuid.UUID]statuseffect.Effect, len(c.start))
	for _, e := range c.start {
		startByID[e.ID] = e
	}
	// Os pontos e as transições intermediárias do salto pertencem à mesma cobrança.
	last := map[uuid.UUID]statuseffect.Effect{}
	for _, w := range c.transitions {
		w.Effect.UpdatedAt = now
		if w.Event.Change == statuseffect.ChangeApplied {
			w.Effect.AppliedAt = now
		}
		last[w.Effect.ID] = w.Effect
		writes = append(writes, w)
	}
	for _, e := range c.effects {
		e = e.Clone()
		before, existed := startByID[e.ID]
		if previous, ok := last[e.ID]; ok {
			before = previous
			e.UpdatedAt = now
			if !existed {
				e.AppliedAt = now
			}
		}
		if e.Kind == statuseffect.KindFreezing && e.Params.Cold.Elapsed > 0 && before.Params.Cold != e.Params.Cold {
			e.UpdatedAt = now
			writes = append(writes, statuseffect.ApplyWrites(nil, &e)...)
		}
		if existed && changed(before, e) {
			e.UpdatedAt = now
			w := statuseffect.Write{Effect: e.Clone()}
			// Só a reserva mudou: o efeito é gravado, mas sem evento (a reserva muda a cada segundo;
			// o statusTick já conta a Vida perdida — contrato, "O que a cobrança grava no histórico").
			if before.Params.Intensity != e.Params.Intensity || before.Params.Points != e.Params.Points {
				w.Event = &statuseffect.Event{Change: statuseffect.ChangeEdited}
			}
			writes = append(writes, w)
		}
		final = append(final, e)
	}
	return final, writes
}

// ApplyCharge escreve a simulação na sessão: os efeitos, a Vida (pelo applyDamage), as mortes
// (applyDeaths: o Morto e a fila), a sobra (só round), a marca do relógio e a linha do livro.
// Nada rola de novo. ErrChargePlanStale se um efeito, a Vida ou a marca mudou desde a simulação.
// nil sem erro quando o plano é nil ou vazio (a marca anda mesmo assim).
func (s *MatchSession) ApplyCharge(p *ChargePlan, now time.Time) (*ChargeResult, error) {
	if p == nil {
		return nil, nil
	}
	if s.planStale(p) {
		return nil, ErrChargePlanStale
	}
	s.pruneCharges()
	if p.Empty() {
		s.clock.MarkEmptyThrough(p.To)
		return nil, nil
	}
	previousEmpty := s.clock.EmptySince()
	s.clock.MarkCharged(p.lastActivity)
	s.clock.MarkEmptyThrough(p.To)
	res := &ChargeResult{StoppedBeforeDeath: p.StoppedBeforeDeath}
	for _, c := range p.chars {
		final, writes := c.writes(now)
		if len(writes) > 0 {
			s.ReplaceStatusEffects(c.id, final)
			res.Writes = append(res.Writes, writes...)
			res.Characters = append(res.Characters, c.id)
		}
		if lost := c.hpLost(); lost > 0 {
			if dc, ok := s.applyDamage(service.CharacterResult{TargetID: c.id, EffectiveDamage: lost}); ok {
				res.Damaged = append(res.Damaged, dc)
			}
		}
		if p.Cause == ChargeRound && c.leftover > 0 && c.diedAt == nil && s.grantRecoveryLeftover(c.id, c.leftover) {
			res.Recovered = append(res.Recovered, c.id)
		}
	}
	res.Deaths, res.DeathDrops, res.DeathSwaps = s.applyDeaths(res.Damaged, now)
	for _, c := range p.chars {
		if s.IsDead(c.id) {
			continue
		}
		var blocker uuid.UUID
		if c.coldDeath {
			if w, ok := s.markDead(c.id, now); ok {
				res.Deaths = append(res.Deaths, w)
				blocker = w.Effect.ID
			}
		} else {
			for _, w := range c.transitions {
				if w.Effect.Kind == statuseffect.KindUnconscious && !w.Delete {
					blocker = w.Effect.ID
				}
			}
		}
		if blocker != uuid.Nil {
			drops, swaps := s.DropRefusedByStatusWithReactions(c.id)
			res.DeathDrops = append(res.DeathDrops, drops...)
			if len(swaps) > 0 {
				res.DeathSwaps = append(res.DeathSwaps, DeathSwap{CharacterID: c.id, EffectID: blocker, Reactions: swaps})
			}
		}
	}
	deathEffect := map[uuid.UUID]uuid.UUID{}
	for _, w := range res.Deaths {
		deathEffect[w.Effect.CharacterID] = w.Effect.ID
	}
	for _, id := range res.Characters {
		if !s.IsDead(id) {
			// Um efeito que diminuiu ou saiu muda o que o personagem deriva.
			s.rederiveForStatus(id)
		}
	}
	charge := statustick.Charge{
		ID: p.ID, MatchID: s.matchUUID, Cause: p.Cause, From: p.From, To: p.To, CreatedAt: now,
	}
	if previousEmpty.Before(p.From) {
		charge.PreviousEmptySince = &previousEmpty
	}
	if p.lastActivity.Before(p.To) {
		at := p.lastActivity
		charge.LastActivityAt = &at
	}
	if s.activeScene != nil {
		charge.SceneID = s.activeScene.GetID()
	}
	if s.activeRound != nil {
		charge.RoundID = s.activeRound.GetID()
	}
	for _, c := range p.chars {
		if c.hpLost() == 0 && c.diedAt == nil {
			continue
		}
		cc := statustick.CharacterCharge{CharacterID: c.id, Losses: slices.Clone(c.losses)}
		if c.diedAt != nil {
			at := *c.diedAt
			cc.Died, cc.DiedAt, cc.ColdDeath = true, &at, c.coldDeath
			if id, ok := deathEffect[c.id]; ok {
				cc.DeathEffectID = &id
			} else {
				log.Printf("matchsession: a cobrança %s matou %s sem aplicar o Morto", p.ID, c.id)
			}
		}
		charge.Characters = append(charge.Characters, cc)
	}
	for _, ck := range p.tests {
		at := now
		ck.ResolvedAt = &at
	}
	res.Tests = p.tests
	res.Charge = charge
	s.charges = append(s.charges, cloneCharge(charge))
	s.statusVersion++
	return res, nil
}

// planStale: um efeito, a Vida ou a marca mudou desde a simulação.
func (s *MatchSession) planStale(p *ChargePlan) bool {
	return p.version != s.statusVersion || !s.clock.ChargedThrough().Equal(p.From)
}

// StatusVersion é o contador das mudanças de efeito e de Vida (uma prévia guarda o seu).
func (s *MatchSession) StatusVersion() uint64 { return s.statusVersion }

// grantRecoveryLeftover põe a sobra das recuperações do round disputado (E4) no ledger do
// personagem, como as mecânicas do fluxo disputado (match.LifetimeNextOwnAct, duel_modifiers.go):
// o próximo ato dele que cobra alguma barra a usa (match.DimBarSpeed); ela cai quando o fluxo
// para para ele (round disputado em que podia agir e não agiu, fim da batalha, troca de cena,
// fim da partida). Só o round disputado contado a dá (L10): o round livre e o salto do relógio,
// nunca. false quando o personagem não tem estado de combate.
func (s *MatchSession) grantRecoveryLeftover(charID uuid.UUID, amount int) bool {
	status, ok := s.statuses[charID]
	if !ok {
		return false
	}
	status.Ledger.Add(match.Modifier{
		Amount:    amount,
		Applies:   match.DimBarSpeed,
		Source:    match.SourceSystem,
		Against:   match.ScopeAnyone(),
		ExpiresAt: match.LifetimeNextOwnAct,
		Reason:    "recovery leftover",
	})
	return true
}

// RecoveryBonus é a sobra das recuperações (E4) ainda viva no ledger do personagem.
func (s *MatchSession) RecoveryBonus(charID uuid.UUID) int {
	status, ok := s.statuses[charID]
	if !ok {
		return 0
	}
	return status.Ledger.TotalAmount(match.DimBarSpeed, nil)
}

// ---- O livro em memória e a devolução (E5, E6) ----

func cloneCharge(c statustick.Charge) statustick.Charge {
	out := c
	out.LastActivityAt = cloneTime(c.LastActivityAt)
	out.PreviousEmptySince = cloneTime(c.PreviousEmptySince)
	out.Characters = make([]statustick.CharacterCharge, len(c.Characters))
	for i, cc := range c.Characters {
		cc.Losses = slices.Clone(cc.Losses)
		out.Characters[i] = cc
	}
	return out
}

// LoadCharges põe no livro em memória as cobranças não devolvidas depois do limite do relógio
// (a sala as lê com ListAfter no nascimento da sessão). Rede de segurança (I-2 da revisão final):
// a atividade mais recente do livro corrige um retrato atrasado e preserva uma cauda vazia já recuada.
func (s *MatchSession) LoadCharges(cs []statustick.Charge) {
	s.charges = nil
	var latest *statustick.Charge
	for i := range cs {
		c := &cs[i]
		if c.RefundedAt == nil {
			s.charges = append(s.charges, cloneCharge(*c))
			if latest == nil || c.ActivityEnd().After(latest.ActivityEnd()) {
				latest = c
			}
		}
	}
	if latest != nil {
		// O fim nominal pode estar à frente de um recuo legítimo na cauda vazia.
		if latest.ActivityEnd().After(s.clock.ChargedThrough()) {
			s.clock.MarkEmptyThrough(latest.To)
		}
		s.clock.MarkCharged(latest.ActivityEnd())
	}
	s.pruneCharges()
}

// Charges devolve uma cópia do livro em memória, em ordem.
func (s *MatchSession) Charges() []statustick.Charge {
	out := make([]statustick.Charge, len(s.charges))
	for i, c := range s.charges {
		out[i] = cloneCharge(c)
	}
	return out
}

// pruneCharges esquece as cobranças até o limite do relógio: antes dele o relógio não volta, e
// nada as devolve. Preguiçoso: roda em toda leitura e escrita do livro, então vale como se
// rodasse a cada subida do limite.
func (s *MatchSession) pruneCharges() {
	if !s.clock.IsSet() {
		return
	}
	limit, _ := s.clock.Limit()
	s.charges = slices.DeleteFunc(s.charges, func(c statustick.Charge) bool { return !c.To.After(limit) })
}

// RefundLine é o que a devolução de um recuo faria a um personagem (clock_rewind_question).
type RefundLine struct {
	CharacterID uuid.UUID
	HPRefund    int
	// HP é a Vida depois de devolver (no máximo o da barra); MaxHP, o máximo.
	HP, MaxHP int
	Revives   bool
}

// RefundResult é o que Refund mudou.
type RefundResult struct {
	// Refunded são as cobranças marcadas como devolvidas (refunded_at = RefundedAt).
	Refunded   []uuid.UUID
	RefundedAt time.Time
	// Charges são as linhas novas: a parte até `to` de uma cobrança que atravessava o ponto do
	// recuo (a original vai em Refunded). A sala as grava junto (WriteTx).
	Charges []statustick.Charge
	// Healed é a Vida devolvida (Delta positivo); Revived, as saídas do Morto (evento removed).
	Healed  []DamagedCharacter
	Revived []statuseffect.Write
	// Characters são as fichas que perderam o Morto, em ordem.
	Characters []uuid.UUID
}

// refundPart é o que a devolução para `to` tira de uma cobrança.
type refundPart struct {
	charge statustick.Charge
	// kept é a parte até `to`, quando a cobrança atravessa o ponto; nil = devolvida inteira.
	kept *statustick.Charge
}

// refundParts são as cobranças não devolvidas com segundos depois de `to`.
func (s *MatchSession) refundParts(to time.Time) []refundPart {
	var out []refundPart
	for _, c := range s.charges {
		if !c.ActivityEnd().After(to) {
			continue
		}
		part := refundPart{charge: c}
		if c.From.Before(to) {
			// Atravessa: fica a parte (From, to]; o resto é devolvido.
			kept := statustick.Charge{
				ID: uuid.New(), MatchID: c.MatchID, SceneID: c.SceneID, RoundID: c.RoundID,
				Cause: c.Cause, From: c.From, To: to, PreviousEmptySince: cloneTime(c.PreviousEmptySince),
			}
			for _, cc := range c.Characters {
				k := statustick.CharacterCharge{CharacterID: cc.CharacterID}
				for _, l := range cc.Losses {
					if !l.At.After(to) {
						k.Losses = append(k.Losses, l)
					}
				}
				if cc.Died && (cc.DiedAt == nil || !cc.DiedAt.After(to)) {
					k.Died, k.DiedAt, k.DeathEffectID, k.ColdDeath = true, cc.DiedAt, cc.DeathEffectID, cc.ColdDeath
				}
				if len(k.Losses) > 0 || k.Died {
					k.DiedAt = cloneTime(k.DiedAt)
					k.DeathEffectID = cloneID(k.DeathEffectID)
					kept.Characters = append(kept.Characters, k)
				}
			}
			part.kept = &kept
		}
		out = append(out, part)
	}
	return out
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := *t
	return &v
}

func cloneID(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := *id
	return &v
}

// refundTotals soma, por personagem e na ordem em que aparecem, a Vida perdida depois de `to` e
// o Morto a tirar (o que uma cobrança do trecho pôs e que o personagem ainda tem).
func (s *MatchSession) refundTotals(parts []refundPart, to time.Time) (order []uuid.UUID, hp map[uuid.UUID]int, dead map[uuid.UUID]uuid.UUID) {
	hp, dead = map[uuid.UUID]int{}, map[uuid.UUID]uuid.UUID{}
	seen := map[uuid.UUID]bool{}
	for _, part := range parts {
		for _, cc := range part.charge.Characters {
			add := 0
			for _, l := range cc.Losses {
				if l.At.After(to) {
					add += l.HP
				}
			}
			revive := cc.Died && !cc.ColdDeath && cc.DiedAt != nil && cc.DiedAt.After(to) && cc.DeathEffectID != nil &&
				s.hasEffect(cc.CharacterID, *cc.DeathEffectID)
			if add == 0 && !revive {
				continue
			}
			if !seen[cc.CharacterID] {
				seen[cc.CharacterID] = true
				order = append(order, cc.CharacterID)
			}
			hp[cc.CharacterID] += add
			if revive {
				dead[cc.CharacterID] = *cc.DeathEffectID
			}
		}
	}
	return order, hp, dead
}

func (s *MatchSession) hasEffect(charID, effectID uuid.UUID) bool {
	return slices.ContainsFunc(s.statusEffects[charID], func(e statuseffect.Effect) bool { return e.ID == effectID })
}

// RefundPreview é o que devolver as cobranças depois de `to` faria: por personagem, a Vida que
// volta e se o Morto sai. Vazio = não há o que perguntar.
func (s *MatchSession) RefundPreview(to time.Time) []RefundLine {
	s.pruneCharges()
	to = clockNorm(to)
	order, hp, dead := s.refundTotals(s.refundParts(to), to)
	out := make([]RefundLine, 0, len(order))
	for _, id := range order {
		line := RefundLine{CharacterID: id, HPRefund: hp[id]}
		_, line.Revives = dead[id]
		if sheet := s.charSheets[id]; sheet != nil {
			if bar, ok := sheet.GetAllStatusBar()[enum.Health]; ok && bar != nil {
				line.MaxHP = bar.GetMax()
				line.HP = min(bar.GetCurrent()+hp[id], line.MaxHP)
			}
		}
		out = append(out, line)
	}
	return out
}

// Refund devolve as cobranças depois de `to` (E6): a Vida volta às fichas (no máximo o da
// barra), o Morto que uma delas pôs sai (se o personagem ainda está morto por ele), as cobranças
// ficam devolvidas e a marca volta a `to`. Intensidade, pontos, efeitos que saíram e testes
// rolados ficam como estão.
//
// Uma cobrança que atravessa `to` (From < to < To) é devolvida inteira e substituída por uma
// linha nova com a parte (From, to] — o livro é imutável salvo refunded_at, então dividir é
// devolver a original e gravar o que fica. A linha nova leva o CreatedAt da original, e não nasce
// se a parte que fica não teve perda de Vida nem morte. Os testes automáticos dela continuam ligados à
// original.
//
// Sem linhas a devolver é um no-op. O recuo sem perda de Vida usa Clock.RewindEmpty. O que pode
// falhar é calculado antes de mudar a sessão.
func (s *MatchSession) Refund(to time.Time, now time.Time) (*RefundResult, error) {
	s.pruneCharges()
	to = clockNorm(to)
	parts := s.refundParts(to)
	if len(parts) == 0 {
		return nil, nil
	}
	order, hp, dead := s.refundTotals(parts, to)
	// Primeiro o que pode falhar, sem mutar: a saída de cada Morto.
	type revive struct {
		next    []statuseffect.Effect
		removed statuseffect.Effect
	}
	revives := map[uuid.UUID]revive{}
	for _, id := range order {
		if effectID, ok := dead[id]; ok {
			next, removed, err := statuseffect.Remove(s.StatusEffectsOf(id), effectID)
			if err != nil {
				return nil, err
			}
			revives[id] = revive{next: next, removed: removed}
		}
	}
	res := &RefundResult{RefundedAt: now}
	for _, id := range order {
		if rv, ok := revives[id]; ok {
			s.ReplaceStatusEffects(id, rv.next)
			rv.removed.UpdatedAt = now
			res.Revived = append(res.Revived, statuseffect.Write{
				Delete: true, Effect: rv.removed, Event: &statuseffect.Event{Change: statuseffect.ChangeRemoved},
			})
			res.Characters = append(res.Characters, id)
		}
		if add := hp[id]; add > 0 {
			sheet := s.charSheets[id]
			if sheet == nil {
				continue
			}
			bar, ok := sheet.GetAllStatusBar()[enum.Health]
			if !ok || bar == nil {
				continue
			}
			old := bar.GetCurrent()
			newHP := bar.IncreaseAt(add)
			res.Healed = append(res.Healed, DamagedCharacter{CharacterID: id, Sheet: sheet, Delta: newHP - old, NewHP: newHP})
		}
	}
	first := parts[0].charge
	refunded := map[uuid.UUID]bool{}
	for _, part := range parts {
		if part.charge.From.Before(first.From) {
			first = part.charge
		}
		res.Refunded = append(res.Refunded, part.charge.ID)
		refunded[part.charge.ID] = true
		// A linha nova da parte que fica leva o CreatedAt da original: no histórico, ela fica onde
		// a cobrança aconteceu (ordem da história), não no instante do recuo. Uma parte sem perda de Vida
		// nem morte fica sem linha, mesmo que tenha havido reserva ou recuperação.
		if part.kept != nil && len(part.kept.Characters) > 0 {
			kept := *part.kept
			kept.CreatedAt = part.charge.CreatedAt
			if kept.CreatedAt.IsZero() {
				kept.CreatedAt = now
			}
			res.Charges = append(res.Charges, kept)
		}
	}
	s.charges = slices.DeleteFunc(s.charges, func(c statustick.Charge) bool { return refunded[c.ID] })
	for _, c := range res.Charges {
		s.charges = append(s.charges, cloneCharge(c))
	}
	for _, id := range res.Characters {
		s.rederiveForStatus(id)
	}
	// Se a primeira cobrança foi devolvida inteira, a prova que ela guardou
	// vale até From. Ao cortá-la por dentro, o prefixo continua pago.
	emptySince := to
	if !to.After(first.From) && first.PreviousEmptySince != nil && first.PreviousEmptySince.Before(to) {
		emptySince = *first.PreviousEmptySince
	}
	s.clock.RewindCharged(emptySince)
	s.clock.MarkEmptyThrough(to)
	s.statusVersion++
	return res, nil
}
