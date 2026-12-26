package match_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/application/testutil"
	cs "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	domainMatch "github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

type observationHistory struct {
	items []skilltest.Observation
	err   error
}

func (h observationHistory) ListObservationsForMatch(context.Context, uuid.UUID) ([]skilltest.Observation, error) {
	return h.items, h.err
}

func TestObservationHistoryOnlyShowsOwnersTheirOwnStealth(t *testing.T) {
	master, owner, viewer := uuid.New(), uuid.New(), uuid.New()
	matchID, actor, target := uuid.New(), uuid.New(), uuid.New()
	repo := &testutil.MockMatchRepo{
		GetMatchFn: func(context.Context, uuid.UUID) (*domainMatch.Match, error) {
			return &domainMatch.Match{UUID: matchID, MasterUUID: master, IsPublic: true}, nil
		},
		ListParticipantsByMatchUUIDFn: func(context.Context, uuid.UUID) ([]*domainMatch.Participant, error) {
			return []*domainMatch.Participant{
				{Sheet: cs.Summary{UUID: actor, PlayerUUID: &owner}},
				{Sheet: cs.Summary{UUID: target, PlayerUUID: &viewer}},
			}, nil
		},
	}
	rounds := &mockHistoryRoundRepo{fn: func(context.Context, uuid.UUID) ([]match.HistoryScene, error) { return nil, nil }}
	uc := match.NewGetMatchHistoryUC(repo, rounds, nil, nil, nil, nil)
	at := time.Now().UTC()
	stealth := skilltest.Observation{
		ID: uuid.New(), Kind: "stealth", At: at, ActorID: actor, ActionID: uuid.New(), TurnID: uuid.New(), EffectID: uuid.New(), MatchID: matchID,
		Everyone: true, Grants: map[uuid.UUID]time.Time{viewer: at},
		Stealth: &skilltest.Check{
			ID: uuid.New(), CharacterID: actor, Against: &target, Subject: skilltest.Subject{Skill: enum.Stealth},
			State: skilltest.StateRolled, NoDifficulty: true, Display: skilltest.DisplaySecret,
			Outcome: &service.RollOutcome{AutoFailed: true, Total: 17}, AutoFailKinds: []statuseffect.Kind{statuseffect.KindFreezing},
		},
		Readings: []skilltest.Reading{{TargetID: target, Grade: "failure"}},
	}
	items := []skilltest.Observation{
		stealth,
		{ID: uuid.New(), Kind: "search", MatchID: matchID, ActorID: actor},
		{ID: uuid.New(), Kind: "ambush", MatchID: matchID, ActorID: actor, Readings: stealth.Readings},
		{ID: uuid.New(), Kind: "stealth", MatchID: matchID, ActorID: actor, EffectID: uuid.New()},
	}
	uc.WithObservations(observationHistory{items: items})
	get := func(user uuid.UUID) []match.HistoryObservation {
		t.Helper()
		res, err := uc.Get(context.Background(), matchID, user)
		if err != nil {
			t.Fatal(err)
		}
		return res.Observations
	}
	if got := get(viewer); len(got) != 0 {
		t.Fatalf("percepção exposta ao escolhido: %+v", got)
	}
	if got := get(uuid.New()); len(got) != 0 {
		t.Fatalf("percepção exposta a terceiro: %+v", got)
	}
	got := get(owner)
	if len(got) != 1 || got[0].Stealth == nil || got[0].MasterStealth != nil || got[0].ActorID != actor || got[0].Kind != "stealth" || got[0].At != at {
		t.Fatalf("dono: %+v", got)
	}
	if got[0].ID != uuid.Nil || got[0].EffectID != uuid.Nil || got[0].ActionID != uuid.Nil || got[0].TurnID != uuid.Nil || got[0].Readings != nil {
		t.Fatalf("vínculos expostos ao dono: %+v", got[0])
	}
	v := got[0].Stealth
	if v.Total == nil || *v.Total != 17 || !v.AutoFailed || len(v.AutoFailKinds) != 0 || v.Against != nil || v.Passed != nil {
		t.Fatalf("resultado do dono: %+v", v)
	}
	got = get(master)
	if len(got) != 4 || got[0].MasterStealth == nil || len(got[0].MasterStealth.AutoFailKinds) != 1 || got[0].Readings[0].TargetID != target || got[0].ActionID != stealth.ActionID || got[1].Readings == nil || len(got[1].Readings) != 0 {
		t.Fatalf("mestre: %+v", got)
	}
	failure := errors.New("leitura de observações indisponível")
	uc.WithObservations(observationHistory{err: failure})
	if _, err := uc.Get(context.Background(), matchID, master); !errors.Is(err, failure) {
		t.Fatalf("erro de leitura: %v", err)
	}
}
