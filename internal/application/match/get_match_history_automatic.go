package match

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"
	"github.com/google/uuid"
)

// IStatusTickLister lê o livro de cobranças da partida inteiro, devolvidas inclusive (o
// histórico as mostra com refundedAt). A implementação real é pgstatustick.Repository.
type IStatusTickLister interface {
	ListForMatch(ctx context.Context, matchID uuid.UUID) ([]statustick.Charge, error)
}

// IAutomaticTestLister lê os testes automáticos da partida (E9), cada um com o contêiner em
// Origin (TickID, ActionID ou BatchID) e os leitores fixados no instante. A implementação real é
// pgskilltest.Repository.
type IAutomaticTestLister interface {
	ListAutomaticForMatch(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Check, error)
}

// WithStatusTicks liga a leitura do livro de cobranças; nil = nenhuma cobrança entra.
func (uc *GetMatchHistoryUC) WithStatusTicks(l IStatusTickLister) *GetMatchHistoryUC {
	uc.statusTicks = l
	return uc
}

// WithAutomaticTests liga a leitura dos testes automáticos; nil = nenhum entra.
func (uc *GetMatchHistoryUC) WithAutomaticTests(l IAutomaticTestLister) *GetMatchHistoryUC {
	uc.automaticTests = l
	return uc
}

// automaticByContainer são os testes automáticos da partida separados pelo contêiner, na ordem
// em que o gateway os deu (o ordinal dentro de cada contêiner).
type automaticByContainer struct {
	byTick   map[uuid.UUID][]skilltest.Check
	byAction map[uuid.UUID][]skilltest.Check
	byBatch  map[uuid.UUID][]skilltest.Check
}

func (uc *GetMatchHistoryUC) readAutomaticTests(ctx context.Context, matchUUID uuid.UUID) (automaticByContainer, error) {
	out := automaticByContainer{
		byTick: map[uuid.UUID][]skilltest.Check{}, byAction: map[uuid.UUID][]skilltest.Check{},
		byBatch: map[uuid.UUID][]skilltest.Check{},
	}
	if uc.automaticTests == nil {
		return out, nil
	}
	checks, err := uc.automaticTests.ListAutomaticForMatch(ctx, matchUUID)
	if err != nil {
		return automaticByContainer{}, err
	}
	for _, c := range checks {
		switch o := c.Origin; {
		case o.TickID != uuid.Nil:
			out.byTick[o.TickID] = append(out.byTick[o.TickID], c)
		case o.ActionID != uuid.Nil:
			out.byAction[o.ActionID] = append(out.byAction[o.ActionID], c)
		case o.BatchID != uuid.Nil:
			out.byBatch[o.BatchID] = append(out.byBatch[o.BatchID], c)
		}
	}
	return out, nil
}

// automaticTestFor é o teste automático como este leitor o lê, ou false quando ele não o lê. O
// mestre lê todos. O jogador, só os de que é leitor pela regra única do granted_at
// (skilltest.SeesInHistory, os leitores gravados no instante, nunca recalculados), cortados por
// skilltest.ViewFor no modo afterRoll — o mesmo corte do automatic_tests ao vivo.
func automaticTestFor(c skilltest.Check, viewer service.Viewer, userUUID uuid.UUID) (HistoryAutomaticTest, bool) {
	if viewer.IsMaster {
		return HistoryAutomaticTest{Check: c, Master: true}, true
	}
	if !skilltest.SeesInHistory(&c, userUUID) {
		return HistoryAutomaticTest{}, false
	}
	v, ok := skilltest.ViewFor(&c, skilltest.DisplayAfterRoll, viewer.Owns[c.CharacterID])
	if !ok {
		return HistoryAutomaticTest{}, false
	}
	return HistoryAutomaticTest{Check: c, View: v}, true
}

// automaticTestsFor são os testes que este leitor lê, na ordem dada. Nunca nil.
func automaticTestsFor(checks []skilltest.Check, viewer service.Viewer, userUUID uuid.UUID) []HistoryAutomaticTest {
	out := make([]HistoryAutomaticTest, 0, len(checks))
	for _, c := range checks {
		if t, ok := automaticTestFor(c, viewer, userUUID); ok {
			out = append(out, t)
		}
	}
	return out
}

// hitStunsFor remonta o atordoamento de quem recebeu o golpe ou o retorno pelos testes que o leitor lê
// (contrato, targets[].stun e return.stun): o mesmo desfecho que a sala leu (service.NewStunOutcome, CD = o dano
// final). Quem morreu no golpe não tem teste, então não tem stun. nil quando nenhum.
func hitStunsFor(tests []HistoryAutomaticTest) map[uuid.UUID]HistoryStun {
	var out map[uuid.UUID]HistoryStun
	for _, t := range tests {
		if t.Check.Cause != skilltest.CauseHit || t.Check.Outcome == nil {
			continue
		}
		if out == nil {
			out = map[uuid.UUID]HistoryStun{}
		}
		out[t.Check.CharacterID] = HistoryStun{
			Outcome: service.NewStunOutcome(*t.Check.Outcome, t.Check.Difficulty.Value),
			Master:  t.Master,
		}
	}
	return out
}

// statusTickFor é a cobrança como este leitor a recebe, ou false quando não sobra nada para ele.
// A Vida perdida vai só ao mestre (todos) e ao dono (os personagens dele); os testes, pela regra
// dos testes automáticos. Um personagem que não perdeu Vida nem morreu ali não entra. A devolução
// (RefundedAt) vai a quem recebe o evento: a linha devolvida continua no histórico, marcada. Uma mudança visível
// da barra de frio também leva a cobrança. Fora disso, uma linha vazia (nenhum personagem com perda ou morte e nenhum teste — a parte que fica de uma
// devolução que não cobrou ninguém, que a sala não grava mais) não chega a leitor nenhum.
func statusTickFor(c statustick.Charge, tests []skilltest.Check, viewer service.Viewer, userUUID uuid.UUID, visibleCold bool) (HistoryStatusTick, bool) {
	if !visibleCold && len(tests) == 0 && !slices.ContainsFunc(c.Characters, func(ch statustick.CharacterCharge) bool {
		return ch.HPLost() > 0 || ch.Died
	}) {
		return HistoryStatusTick{}, false
	}
	out := HistoryStatusTick{
		ID: c.ID, Cause: c.Cause, From: c.From, To: c.To, CreatedAt: c.CreatedAt,
		Characters: []HistoryTickCharacter{},
		Tests:      automaticTestsFor(tests, viewer, userUUID),
	}
	if c.RefundedAt != nil {
		at := *c.RefundedAt
		out.RefundedAt = &at
	}
	for _, ch := range c.Characters {
		lost := ch.HPLost()
		if lost <= 0 && !ch.Died {
			continue
		}
		if !viewer.IsMaster && !viewer.Owns[ch.CharacterID] {
			continue
		}
		out.Characters = append(out.Characters, HistoryTickCharacter{
			CharacterID: ch.CharacterID, HPLost: lost, Died: ch.Died,
		})
	}
	if !visibleCold && !viewer.IsMaster && len(out.Characters) == 0 && len(out.Tests) == 0 {
		return HistoryStatusTick{}, false
	}
	return out, true
}

// clockEventFor é o evento de relógio como este leitor o lê. A pausa antes de uma morte
// (reason dying) só o mestre a lê: o jogador lê awaitingMaster no lugar (contrato; só o
// announce_dying conta à mesa que alguém está morrendo). Um payload que não é objeto JSON segue
// como foi gravado (a sala sempre grava um objeto).
func clockEventFor(payload json.RawMessage, isMaster bool) json.RawMessage {
	if isMaster || len(payload) == 0 {
		return payload
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(payload, &m); err != nil {
		return payload
	}
	var reason string
	if err := json.Unmarshal(m["reason"], &reason); err != nil || reason != string(clock.PauseDying) {
		return payload
	}
	m["reason"], _ = json.Marshal(string(clock.PauseAwaitingMaster))
	out, err := json.Marshal(m)
	if err != nil {
		return payload
	}
	return out
}
