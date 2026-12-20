package mapuc_test

import (
	"context"
	"errors"
	"testing"

	mapuc "github.com/422UR4H/HxH_RPG_System/internal/application/map"
	entity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/repository"
	"github.com/google/uuid"
)

type accessRepo struct {
	*fakeMapRepo
	player uuid.UUID
	err    error
}

func (r accessRepo) HasAcceptedEnrollmentForMap(_ context.Context, mapID, userID uuid.UUID) (bool, error) {
	return r.m.ID == mapID && userID == r.player, r.err
}

func (r accessRepo) DeleteMap(context.Context, uuid.UUID) error { return r.err }

func TestMapAccess(t *testing.T) {
	master, player := uuid.New(), uuid.New()
	m := entity.NewTacticalMap(uuid.New(), "Floresta", "segredo")
	dbErr := errors.New("falha ao consultar inscrição")
	for _, tt := range []struct {
		name             string
		user             uuid.UUID
		failure, wantErr error
		wantMaster       bool
	}{
		{"master", master, dbErr, nil, true},
		{"accepted", player, nil, nil, false},
		{"outsider", uuid.New(), nil, mapuc.ErrMapNotFound, false},
		{"lookup failure", player, dbErr, dbErr, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := accessRepo{&fakeMapRepo{m: m}, player, tt.failure}
			uc := mapuc.NewGetMapUC(repo, &fakeCampaignRepo{master: master})
			got, isMaster, err := uc.GetMap(t.Context(), m.ID, tt.user)
			if !errors.Is(err, tt.wantErr) || isMaster != tt.wantMaster || (got == nil) != (tt.wantErr != nil) {
				t.Fatalf("mapa=%v mestre=%v erro=%v", got, isMaster, err)
			}
			if got != nil && (got.Name != m.Name || (!isMaster && got.Description != "")) {
				t.Fatalf("projeção indevida: %+v", got)
			}
		})
	}
}

func TestDeleteMapInUse(t *testing.T) {
	master := uuid.New()
	m := entity.NewTacticalMap(uuid.New(), "Floresta", "")
	repo := accessRepo{&fakeMapRepo{m: m}, uuid.Nil, repository.ErrMapInUse}
	uc := mapuc.NewDeleteMapUC(repo, &fakeCampaignRepo{master: master})
	if err := uc.DeleteMap(t.Context(), master, m.ID); !errors.Is(err, mapuc.ErrMapInUse) {
		t.Fatalf("erro=%v", err)
	}
}
