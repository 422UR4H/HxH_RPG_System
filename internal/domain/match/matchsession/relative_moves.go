package matchsession

import (
	"math"

	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	mapservice "github.com/422UR4H/HxH_RPG_System/internal/domain/map/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/google/uuid"
)

// A unidade local é um passo entre centros vizinhos. CellSize mede o lado do
// quadrado, mas o raio do hexágono. Rotação e inclinação são só de desenho.
func unitGrid(g mapentity.GridShape) mapentity.GridShape {
	g.CellSize = 1
	if g.Kind == mapentity.GridKindHex {
		g.CellSize = 1 / math.Sqrt(3)
	}
	return g
}

// captureMove guarda cada trecho só uma vez, já com a origem do empilhamento.
// Uma declaração sem peça ou sem destino representável não ganha vetor depois.
func (s *MatchSession) captureMove(m *action.Move) {
	if m == nil || m.From == nil || !mapservice.SlotInGrid(m.From[0], m.From[1], s.grid) || !mapservice.SlotInGrid(m.Position[0], m.Position[1], s.grid) {
		return
	}
	g := unitGrid(s.grid)
	x, y := mapservice.SlotCenterToLocal(m.From[0], m.From[1], g)
	tx, ty := mapservice.SlotCenterToLocal(m.Position[0], m.Position[1], g)
	m.Vector = &[2]float64{tx - x, ty - y}
}

// ProjectMove parte da peça (ou da ponta da cadeia na prévia) e arredonda
// uma única vez na grade vigente, sempre a partir do vetor original.
// Sem destino válido, a peça fica parada e o próximo trecho parte dali.
func (s *MatchSession) ProjectMove(m *action.Move, origin *[3]int) {
	m.From = origin
	m.Unplaced = true
	m.Position = [3]int{}
	if origin == nil {
		return
	}
	m.Position = *origin
	if m.Vector == nil || !mapservice.SlotInGrid(origin[0], origin[1], s.grid) {
		return
	}
	g := unitGrid(s.grid)
	x, y := mapservice.SlotCenterToLocal(origin[0], origin[1], g)
	a, b := mapservice.LocalToSlot(x+m.Vector[0], y+m.Vector[1], g)
	if !mapservice.SlotInGrid(a, b, g) {
		return
	}
	m.Position = [3]int{a, b}
	m.Unplaced = false
}

// RebaseMoves atualiza prévias, origens das próximas declarações e comparação
// de fuga sem tocar em dependências, dados ou custos. A fila está em ordem de chegada.
func (s *MatchSession) RebaseMoves(piece func(uuid.UUID) *[3]int) {
	tips := make(map[uuid.UUID]*[3]int)
	for _, a := range s.PendingActions() {
		if !a.HasRealMove() {
			continue
		}
		id := a.GetActorID()
		from, known := tips[id]
		if !known {
			from = piece(id)
		}
		s.ProjectMove(a.Move, from)
		to := a.Move.Position
		if from != nil {
			tips[id] = &to
		}
	}
}
