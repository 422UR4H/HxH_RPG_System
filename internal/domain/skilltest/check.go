package skilltest

import (
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Difficulty é a CD do teste: um número, ou dados rolados pelo sistema no pedido.
type Difficulty struct {
	Value  int
	Dice   []enum.DieSides // não vazio = CD rolada
	Rolled []int           // as faces que caíram (só na rolada)
}

// Damage é o dano que a falha causa.
type Damage struct {
	Fixed         int
	Dice          []enum.DieSides
	Rolled        []int
	Defendable    bool
	HalfOnSuccess bool
}

// Raw é o dano bruto: o fixo mais a soma dos dados que caíram.
func (d Damage) Raw() int {
	total := d.Fixed
	for _, r := range d.Rolled {
		total += r
	}
	return total
}

// Failure é o que a falha causa: status e/ou dano.
type Failure struct {
	Statuses []statuseffect.Draft
	Damage   *Damage
}

// Producer é quem produziu os dados do teste (D2): a fonte é trocável, o Derive não muda.
type Producer string

const (
	ProducerSystem Producer = "system"
	ProducerPlayer Producer = "player"
)

// State é onde o teste está.
type State string

const (
	StateAwaiting      State = "awaiting"
	StateRolled        State = "rolled"
	StateSwapRequested State = "swapRequested"
	StateNotRolled     State = "notRolled"
)

// OriginKind diz de onde o teste nasceu. As fases 2 e 3 acrescentam action, reaction e automatic.
type OriginKind string

const OriginRequest OriginKind = "request"

// Origin é o contêiner do teste: o pedido do mestre (o lote) nesta fase.
type Origin struct {
	Kind    OriginKind
	BatchID uuid.UUID
}

// Viewer é um jogador que vê o teste, e desde quando (D3).
type Viewer struct {
	PlayerID  uuid.UUID
	GrantedAt time.Time
}

// DamageResult é o dano da falha já aplicado.
type DamageResult struct {
	Raw, Defense, Final, NewHP int
	DefenseRoll                *service.RollOutcome
}

// Consequence é o que a falha de fato causou.
type Consequence struct {
	Applied []uuid.UUID         // ids dos efeitos aplicados
	Skipped []statuseffect.Kind // já estavam no personagem (D6)
	Damage  *DamageResult
	Died    bool
}

// Check é um teste de um personagem. O lote é só o primeiro contêiner dele (D1).
type Check struct {
	ID, CharacterID uuid.UUID
	Origin          Origin
	Subject         Subject
	Difficulty      Difficulty
	Condition       action.RollCondition // viés + modificador do mestre
	Failure         Failure
	Attempts        action.RollAttempts
	Producer        Producer
	State           State
	SwapTo          *Subject             // pedido do jogador (só perícia ou atributo)
	Outcome         *service.RollOutcome // nil até resolver
	AutoFailKinds   []statuseffect.Kind  // quem causou a falha automática
	Consequence     *Consequence
	Viewers         []Viewer
	ResolvedAt      *time.Time
}

// Resolved diz se o teste já tem desfecho: rolou ou ficou sem rolar.
func (c *Check) Resolved() bool {
	return c.State == StateRolled || c.State == StateNotRolled
}

// Passed diz se o teste passou: rolou, não falhou sozinho e o total atingiu a CD (igual passa).
func (c *Check) Passed() bool {
	if c.State != StateRolled || c.Outcome == nil || c.Outcome.AutoFailed {
		return false
	}
	return c.Outcome.Total >= c.Difficulty.Value
}

// Margin é o total menos a CD; false se o teste não rolou.
func (c *Check) Margin() (int, bool) {
	if c.State != StateRolled || c.Outcome == nil {
		return 0, false
	}
	return c.Outcome.Total - c.Difficulty.Value, true
}
