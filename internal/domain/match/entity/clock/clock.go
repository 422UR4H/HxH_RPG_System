// Package clock modela o relógio da história de uma partida: um tempo
// ingênuo (UTC usado como relógio de parede) que avança em tempo real
// enquanto roda e nunca desce abaixo de um limite.
package clock

import "time"

type LimitReason string

const (
	LimitStart     LimitReason = "start"
	LimitTurn      LimitReason = "turn"
	LimitScene     LimitReason = "scene"
	LimitRoundMode LimitReason = "roundMode"
	LimitRound     LimitReason = "round"
)

type PauseReason string

const (
	PauseManual     PauseReason = "manual"
	PauseRoundMode  PauseReason = "roundMode"
	PauseScene      PauseReason = "scene"
	PauseMap        PauseReason = "map"
	PauseMasterLeft PauseReason = "masterLeft"
	PauseEnd        PauseReason = "end"
	PauseRestart    PauseReason = "restart"
	// PauseDying: o tempo real parou 1 segundo antes de uma morte pela perda de Vida (L11). Só o
	// mestre lê este motivo; os jogadores recebem PauseAwaitingMaster no lugar.
	PauseDying PauseReason = "dying"
	// PauseAwaitingMaster: uma prévia de avanço ou uma pergunta de recuo parou o tempo real (o
	// relógio só anda quando o mestre responde).
	PauseAwaitingMaster PauseReason = "awaitingMaster"
)

// LongSkip é o maior avanço sem confirmação.
const LongSkip = 48 * time.Hour

// Snapshot é um checkpoint do relógio: StoryAt vale no instante real
// RunningSince (quando rodando).
type Snapshot struct {
	StoryAt      *time.Time
	Running      bool
	RunningSince *time.Time
	LimitAt      *time.Time
	LimitReason  LimitReason
	// ChargedThrough é a marca "cobrado até" dos status (E1): todo segundo da história até ela
	// já foi cobrado. nil num relógio sem horário.
	ChargedThrough *time.Time
	// EmptySince inicia o trecho final comprovadamente vazio (EmptySince, ChargedThrough].
	EmptySince *time.Time
}

type Pause struct {
	From, To time.Time
	Elapsed  time.Duration
	Reason   PauseReason
}

type Clock struct {
	set          bool
	storyAt      time.Time
	running      bool
	runningSince time.Time
	// baseline do Play atual: só Play (e Reconstruct) escrevem; ajustes e
	// checkpoints não mexem, para Pause reportar a corrida inteira.
	playStoryAt    time.Time
	playRealAt     time.Time
	limitAt        time.Time
	limitReason    LimitReason
	chargedThrough time.Time
	emptySince     time.Time
}

func norm(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

func NewUnset() *Clock { return &Clock{} }

func NewAt(storyAt time.Time) *Clock {
	c := &Clock{}
	_ = c.Start(storyAt)
	return c
}

func Reconstruct(s Snapshot) *Clock {
	if s.StoryAt == nil {
		return NewUnset()
	}
	c := &Clock{set: true, storyAt: norm(*s.StoryAt)}
	if s.LimitAt != nil {
		c.limitAt = norm(*s.LimitAt)
		c.limitReason = s.LimitReason
	} else {
		c.limitAt = c.storyAt
		c.limitReason = LimitStart
	}
	// sem a marca gravada (linha anterior a ela), nada antes do StoryAt é cobrado
	if s.ChargedThrough != nil {
		c.chargedThrough = norm(*s.ChargedThrough)
	} else {
		c.chargedThrough = c.storyAt
	}
	// Um retrato legado só atesta o vazio dos avanços feitos depois da recarga.
	c.emptySince = c.chargedThrough
	if s.EmptySince != nil && s.ChargedThrough != nil && !s.EmptySince.After(c.chargedThrough) {
		c.emptySince = norm(*s.EmptySince)
	}
	// rodando sem referência real não é reconstruível: fica pausado
	if s.Running && s.RunningSince != nil {
		c.running = true
		c.runningSince = s.RunningSince.UTC()
		// o baseline do Play de um relógio reconstruído é o checkpoint
		// (StoryAt, RunningSince): um restart perde no máximo o intervalo
		// desde o último checkpoint, o que o spec aceita.
		c.playStoryAt = c.storyAt
		c.playRealAt = c.runningSince
	}
	return c
}

func (c *Clock) IsSet() bool   { return c.set }
func (c *Clock) Running() bool { return c.running }

// Now devolve o tempo da história em real; relógio não definido devolve
// o time.Time zero.
func (c *Clock) Now(real time.Time) time.Time {
	if !c.set {
		return time.Time{}
	}
	if !c.running {
		return c.storyAt
	}
	elapsed := real.Sub(c.runningSince)
	if elapsed < 0 {
		elapsed = 0
	}
	return norm(c.storyAt.Add(elapsed))
}

func (c *Clock) Limit() (time.Time, LimitReason) { return c.limitAt, c.limitReason }

func (c *Clock) Start(at time.Time) error {
	if c.set {
		return ErrAlreadySet
	}
	c.set = true
	c.storyAt = norm(at)
	c.limitAt = c.storyAt
	c.limitReason = LimitStart
	c.chargedThrough = c.storyAt
	c.emptySince = c.storyAt
	return nil
}

// ChargedThrough é a marca "cobrado até"; relógio não definido devolve o time.Time zero.
func (c *Clock) ChargedThrough() time.Time {
	if !c.set {
		return time.Time{}
	}
	return c.chargedThrough
}

// EmptySince inicia o trecho comprovadamente vazio antes da próxima cobrança.
func (c *Clock) EmptySince() time.Time { return c.emptySince }

// HasChargeState confere as duas marcas de um checkpoint antes de gravá-lo.
func (c *Clock) HasChargeState(s Snapshot) bool {
	if !c.set {
		return s.ChargedThrough == nil && s.EmptySince == nil
	}
	return s.ChargedThrough != nil && s.EmptySince != nil &&
		c.chargedThrough.Equal(*s.ChargedThrough) && c.emptySince.Equal(*s.EmptySince)
}

// MarkCharged registra um segundo com cobrança, inclusive ao recuperar o livro.
func (c *Clock) MarkCharged(to time.Time) {
	if !c.set {
		return
	}
	to = norm(to)
	if to.After(c.emptySince) {
		c.emptySince = to
	}
	c.MarkEmptyThrough(to)
}

// MarkEmptyThrough estende o trecho verificado sem cobrança.
func (c *Clock) MarkEmptyThrough(to time.Time) {
	if to = norm(to); c.set && to.After(c.chargedThrough) {
		c.chargedThrough = to
	}
}

// RewindEmpty recua a marca somente se todo o trecho até ela está comprovadamente vazio.
func (c *Clock) RewindEmpty(to time.Time) {
	if to = norm(to); c.set && !to.Before(c.limitAt) && !to.Before(c.emptySince) && to.Before(c.chargedThrough) {
		c.chargedThrough = to
	}
}

// RewindCharged recua a marca até `to` (a devolução das cobranças depois de `to`, E6); nunca a
// avança.
func (c *Clock) RewindCharged(to time.Time) {
	if !c.set {
		return
	}
	if to = norm(to); to.Before(c.chargedThrough) {
		c.emptySince = to // A devolução da Vida não prova que o prefixo ficou sem cobrança.
		c.chargedThrough = to
	}
}

// CheckMove valida um movimento para `to` sem mutar o relógio.
func (c *Clock) CheckMove(to, minimum time.Time, confirmLong bool, real time.Time) error {
	if !c.set {
		return ErrNotSet
	}
	to = norm(to)
	if to.Before(minimum) {
		return ErrBelowLimit
	}
	if to.Sub(c.Now(real)) > LongSkip && !confirmLong {
		return ErrLongSkipUnconfirmed
	}
	return nil
}

// PlanMove valida um movimento para `to` como Set/Adjust, sem mutar: devolve o instante de
// agora (o from do movimento). ErrZeroDelta quando `to` é o próprio agora.
func (c *Clock) PlanMove(to time.Time, confirmLong bool, real time.Time) (time.Time, error) {
	if !c.set {
		return time.Time{}, ErrNotSet
	}
	from := c.Now(real)
	to = norm(to)
	if to.Equal(from) {
		return from, ErrZeroDelta
	}
	return from, c.CheckMove(to, c.limitAt, confirmLong, real)
}

func (c *Clock) move(to time.Time, confirmLong bool, real time.Time) (time.Time, error) {
	from, err := c.PlanMove(to, confirmLong, real)
	if err != nil {
		return from, err
	}
	c.storyAt = norm(to)
	if c.running {
		c.runningSince = real
	}
	return from, nil
}

func (c *Clock) Adjust(delta time.Duration, confirmLong bool, real time.Time) (from, to time.Time, err error) {
	if !c.set {
		return time.Time{}, time.Time{}, ErrNotSet
	}
	to = c.Now(real).Add(delta)
	from, err = c.move(to, confirmLong, real)
	if err != nil {
		return from, time.Time{}, err
	}
	return from, norm(to), nil
}

func (c *Clock) Set(to time.Time, confirmLong bool, real time.Time) (from time.Time, err error) {
	return c.move(to, confirmLong, real)
}

func (c *Clock) Play(real time.Time) error {
	if !c.set {
		return ErrNotSet
	}
	if c.running {
		return ErrAlreadyRunning
	}
	c.running = true
	c.runningSince = real
	c.playStoryAt = c.storyAt
	c.playRealAt = real
	return nil
}

// Pause devolve nil (sem mudar nada) quando o relógio não estava rodando.
func (c *Clock) Pause(reason PauseReason, real time.Time) *Pause {
	if !c.set || !c.running {
		return nil
	}
	from := c.playStoryAt
	to := c.Now(real)
	elapsed := real.Sub(c.playRealAt)
	if elapsed < 0 {
		elapsed = 0
	}
	c.storyAt = to
	c.running = false
	return &Pause{From: from, To: to, Elapsed: elapsed.Truncate(time.Second), Reason: reason}
}

// PauseAt pausa o tempo real e deixa o relógio em `at` quando o agora passou dele (a pausa antes
// da morte: o segundo que mataria não acontece, mesmo que o tick tenha chegado atrasado). Nunca
// leva o relógio para a frente nem abaixo do limite. nil quando não estava rodando.
func (c *Clock) PauseAt(reason PauseReason, at, real time.Time) *Pause {
	p := c.Pause(reason, real)
	if p == nil {
		return nil
	}
	if at = norm(at); at.Before(c.storyAt) && !at.Before(c.limitAt) {
		c.storyAt = at
		p.To = at
	}
	return p
}

// RaiseLimit fixa o limite no tempo atual da história.
func (c *Clock) RaiseLimit(reason LimitReason, real time.Time) {
	if !c.set {
		return
	}
	c.limitAt = c.Now(real)
	c.limitReason = reason
}

// AddRoundSecond avança 1 s (1 round = 1 s) e sobe o limite.
func (c *Clock) AddRoundSecond(real time.Time) {
	if !c.set {
		return
	}
	c.storyAt = c.Now(real).Add(time.Second)
	if c.running {
		c.runningSince = real
	}
	c.RaiseLimit(LimitRound, real)
}

// Minimum é o menor tempo permitido: max(limite, agora+extra).
func (c *Clock) Minimum(extra time.Duration, real time.Time) time.Time {
	m := c.Now(real).Add(extra)
	if c.limitAt.After(m) {
		return c.limitAt
	}
	return m
}

func (c *Clock) Snapshot(real time.Time) Snapshot {
	if !c.set {
		return Snapshot{}
	}
	now := c.Now(real)
	limit := c.limitAt
	charged, emptySince := c.chargedThrough, c.emptySince
	s := Snapshot{
		StoryAt: &now, Running: c.running, LimitAt: &limit, LimitReason: c.limitReason,
		ChargedThrough: &charged, EmptySince: &emptySince,
	}
	if c.running {
		r := real
		s.RunningSince = &r
	}
	return s
}

// RoundEquivalents converte um intervalo em rounds (1 round = 1 s).
func RoundEquivalents(from, to time.Time) int {
	return int(to.Sub(from) / time.Second)
}
