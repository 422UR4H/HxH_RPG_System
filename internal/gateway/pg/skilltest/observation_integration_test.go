//go:build integration

package pgskilltest_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	roundentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/round"
	sceneentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/scene"
	turnentity "github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/turn"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	roundrepo "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/round"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	"github.com/google/uuid"
)

func hiddenAttempt(fx fixture, at time.Time) skilltest.Observation {
	return skilltest.Observation{
		ID: uuid.New(), MatchID: fx.match, EffectID: uuid.New(), ActorID: fx.sheetA,
		Kind: "stealth", At: at,
		Stealth: &skilltest.Check{
			ID: uuid.New(), CharacterID: fx.sheetA,
			Subject: skilltest.Subject{Skill: enum.Stealth}, NoDifficulty: true,
			Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
			Outcome:    &service.RollOutcome{Total: 45, Dice: []int{10, 4}, IsCritical: true},
			ResolvedAt: &at,
		},
		Grants: map[uuid.UUID]time.Time{fx.player: at},
	}
}

func TestObservationHistoryAndCurrentAttempt(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx, repo, at := context.Background(), pgskilltest.NewRepository(pool), now()
	first := hiddenAttempt(fx, at)
	// Uma nova tentativa no mesmo microssegundo também substitui a antiga.
	last := hiddenAttempt(fx, at)
	last.EffectID = first.EffectID
	// O fechamento anterior falhou. Sem turno gravado, a tentativa deve
	// continuar distinta de um empurrão entre turnos, mesmo ao editar leitores.
	last.TurnNotPersisted = true
	last.StatusBias = -10
	last.GradeCuts = [3]int{2, 5, 11}
	last.Stealth.Outcome.Total = 7
	last.Grants = nil
	last.Readings = []skilltest.Reading{{
		TargetID: fx.sheetA, Grade: "success",
		Check: skilltest.Check{
			ID: uuid.New(), CharacterID: fx.sheetB, Against: &last.EffectID,
			Subject: skilltest.Subject{Skill: enum.Tact}, Difficulty: skilltest.Difficulty{Value: 7},
			Producer: skilltest.ProducerSystem, State: skilltest.StateRolled,
			Outcome:       &service.RollOutcome{Total: 0, AutoFailed: true},
			AutoFailKinds: []statuseffect.Kind{statuseffect.KindFreezing},
		},
	}}
	manual := hiddenAttempt(fx, at.Add(time.Second))
	manual.Stealth = nil
	search := skilltest.Observation{
		ID: uuid.New(), MatchID: fx.match, ActorID: fx.sheetB, Kind: "search", At: at.Add(2 * time.Second),
	}
	ambush := skilltest.Observation{
		ID: uuid.New(), MatchID: fx.match, ActorID: fx.sheetA, Kind: "ambush", At: at.Add(3 * time.Second),
		Readings: last.Readings,
	}
	all := []skilltest.Observation{first, last, manual, search, ambush}
	if err := repo.SaveObservations(ctx, all); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveObservations(ctx, []skilltest.Observation{first}); err != nil {
		t.Fatal(err)
	}
	current, err := repo.CurrentObservations(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(current, []skilltest.Observation{last, manual}) {
		t.Fatalf("tentativas vigentes = %+v, erro %v", current, err)
	}
	history, err := repo.ListObservationsForMatch(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(history, all) {
		t.Fatalf("histórico = %+v, erro %v", history, err)
	}
	missing, err := repo.CurrentObservations(ctx, uuid.New())
	if err != nil || len(missing) != 0 {
		t.Fatalf("outra partida = %+v, erro %v", missing, err)
	}

	manual.Grants, manual.Everyone = nil, true
	if err := repo.SaveObservations(ctx, []skilltest.Observation{manual}); err != nil {
		t.Fatal(err)
	}
	last.Grants = map[uuid.UUID]time.Time{fx.player: at}
	if err := repo.SaveObservations(ctx, []skilltest.Observation{last}); err != nil {
		t.Fatal(err)
	}
	current, err = repo.CurrentObservations(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(current, []skilltest.Observation{last, manual}) {
		t.Fatalf("novas permissões = %+v, erro %v", current, err)
	}
	last.Grants = nil
	manual.Everyone = false
	if err := repo.SaveObservations(ctx, []skilltest.Observation{last, manual}); err != nil {
		t.Fatal(err)
	}
	current, err = repo.CurrentObservations(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(current, []skilltest.Observation{last, manual}) {
		t.Fatalf("revogação = %+v, erro %v", current, err)
	}
}

func TestObservationTurnCloseRollsBackAndRetries(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx, rounds := context.Background(), roundrepo.NewRepository(pool)
	act := action.NewAction(fx.sheetA, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
	tr := turnentity.NewTurn(*act)
	tr.Close(time.Now())
	obs := hiddenAttempt(fx, now())
	obs.TurnID, obs.ActionID = tr.GetID(), act.GetID()
	obs.Stealth.Origin = skilltest.Origin{Kind: skilltest.OriginAction, ActionID: act.GetID()}
	d := appmatch.TurnCloseData{
		Scene: sceneentity.NewScene(enum.Battle, "Arena"), Round: roundentity.NewRound(enum.Free),
		Turn: tr, Action: act, MatchUUID: fx.match, Observations: []skilltest.Observation{obs},
	}
	d.Observations[0].Grants = map[uuid.UUID]time.Time{uuid.New(): now()}
	if err := rounds.PersistTurnClose(ctx, d); err == nil {
		t.Fatal("concessão para jogador inexistente aceita")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM turns WHERE uuid = $1", tr.GetID()).Scan(&count); err != nil || count != 0 {
		t.Fatalf("turnos após falha = %d, erro %v", count, err)
	}
	d.Observations[0] = obs
	if err := rounds.PersistTurnClose(ctx, d); err != nil {
		t.Fatal(err)
	}
	got, err := pgskilltest.NewRepository(pool).CurrentObservations(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(got, d.Observations) {
		t.Fatalf("tentativa após repetir = %+v, erro %v", got, err)
	}
}

func TestObservationFailedWithoutPreviousEffectIsHistoricalOnly(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx, repo := context.Background(), pgskilltest.NewRepository(pool)
	failed := hiddenAttempt(fx, now())
	failed.EffectID, failed.Grants = uuid.Nil, nil
	if err := repo.SaveObservations(ctx, []skilltest.Observation{failed}); err == nil {
		t.Fatal("Furtividade bem-sucedida sem efeito foi aceita")
	}
	failed.Stealth.Outcome = &service.RollOutcome{AutoFailed: true}
	if err := repo.SaveObservations(ctx, []skilltest.Observation{failed}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.ListObservationsForMatch(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(got, []skilltest.Observation{failed}) {
		t.Fatalf("histórico = %+v, erro %v", got, err)
	}
	current, err := repo.CurrentObservations(ctx, fx.match)
	if err != nil || len(current) != 0 {
		t.Fatalf("vigente = %+v, erro %v", current, err)
	}
}

func TestObservationsCanUpdateAnEarlierTurn(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx, repo := context.Background(), pgskilltest.NewRepository(pool)
	rounds := roundrepo.NewRepository(pool)
	obs := hiddenAttempt(fx, now())
	closeTurn := func(first bool) {
		t.Helper()
		act := action.NewAction(fx.sheetA, nil, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, nil, nil, nil, nil, nil)
		tr := turnentity.NewTurn(*act)
		tr.Close(time.Now())
		if first {
			obs.TurnID, obs.ActionID = tr.GetID(), act.GetID()
		}
		err := rounds.PersistTurnClose(ctx, appmatch.TurnCloseData{
			Scene: sceneentity.NewScene(enum.Battle, "Arena"), Round: roundentity.NewRound(enum.Free),
			Turn: tr, Action: act, MatchUUID: fx.match, Observations: []skilltest.Observation{obs},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	closeTurn(true)
	obs.Grants = nil
	if err := repo.SaveObservations(ctx, []skilltest.Observation{obs}); err != nil {
		t.Fatal(err)
	}
	obs.Everyone = true
	closeTurn(false)
	got, err := repo.ListObservationsForMatch(ctx, fx.match)
	if err != nil || !reflect.DeepEqual(got, []skilltest.Observation{obs}) {
		t.Fatalf("histórico = %+v, erro %v", got, err)
	}
}

// Uma emboscada com Escondido mantido grava a leitura do golpe e acrescenta
// o leitor à tentativa original. A concessão só sobrevive se o golpe fechar.
func TestAmbushGrantCommitsWithRolledPerceptionAndKeepsOriginalAttempt(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	fx := seed(t, pool)
	ctx, at := context.Background(), now()
	tests, rounds := pgskilltest.NewRepository(pool), roundrepo.NewRepository(pool)
	hidden := hiddenAttempt(fx, at)
	hidden.ActorID, hidden.Stealth.CharacterID, hidden.Grants = fx.sheetB, fx.sheetB, nil
	hidden.Stealth.Outcome = &service.RollOutcome{Total: 12, Dice: []int{7, 5}}
	if err := tests.SaveObservations(ctx, []skilltest.Observation{hidden}); err != nil {
		t.Fatal(err)
	}
	attack := action.NewAction(fx.sheetB, []uuid.UUID{fx.sheetA}, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, &action.Attack{}, nil, nil, nil, nil)
	tr := turnentity.NewTurn(*attack)
	tr.Close(time.Now())
	impact := at.Add(time.Second)
	ambush := skilltest.Observation{
		ID: uuid.New(), MatchID: fx.match, ActorID: fx.sheetB, Kind: "ambush", At: impact,
		EffectID: hidden.EffectID, TurnID: tr.GetID(), ActionID: attack.GetID(),
		Readings: []skilltest.Reading{{
			TargetID: fx.sheetB, Grade: string(skilltest.GradePresence),
			Check: skilltest.Check{
				ID: uuid.New(), CharacterID: fx.sheetA, Subject: skilltest.Subject{Skill: enum.Smell},
				Display: skilltest.DisplaySecret, Producer: skilltest.ProducerSystem, State: skilltest.StateRolled, ResolvedAt: &impact,
				Difficulty: skilltest.Difficulty{Value: 12}, Attempts: action.RollAttempts{Primary: []int{7, 9}, Extra: []int{5}},
				Outcome: &service.RollOutcome{Total: 12, DiceTotal: 12, Bias: -1, Dice: []int{7, 5}, Rolled: []int{7, 9, 5}},
			},
		}},
	}
	d := appmatch.TurnCloseData{
		Scene: sceneentity.NewScene(enum.Battle, "Arena"), Round: roundentity.NewRound(enum.Free),
		Turn: tr, Action: attack, MatchUUID: fx.match, Observations: []skilltest.Observation{ambush, hidden},
	}
	d.Observations[1].Grants = map[uuid.UUID]time.Time{uuid.New(): impact}
	if err := rounds.PersistTurnClose(ctx, d); err == nil {
		t.Fatal("accepted an unknown player")
	}
	if got, err := tests.ListObservationsForMatch(ctx, fx.match); err != nil || !reflect.DeepEqual(got, []skilltest.Observation{hidden}) {
		t.Fatalf("rollback: %+v, %v", got, err)
	}
	hidden.Grants = map[uuid.UUID]time.Time{fx.player: impact}
	d.Observations[1] = hidden
	if err := rounds.PersistTurnClose(ctx, d); err != nil {
		t.Fatal(err)
	}
	if got, err := tests.CurrentObservations(ctx, fx.match); err != nil || !reflect.DeepEqual(got, []skilltest.Observation{hidden}) {
		t.Fatalf("resume: %+v, %v", got, err)
	}
	if got, err := tests.ListObservationsForMatch(ctx, fx.match); err != nil || !reflect.DeepEqual(got, []skilltest.Observation{hidden, ambush}) {
		t.Fatalf("history: %+v, %v", got, err)
	}
}
