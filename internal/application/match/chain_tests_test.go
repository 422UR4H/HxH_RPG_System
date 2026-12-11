package match_test

import (
	"errors"
	"testing"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
)

func TestChainTestsUCRefusesPlayer(t *testing.T) {
	f := newSTFixture(t)
	uc := appmatch.NewChainTestsUC()
	id := uuid.New()
	subject := skilltest.Subject{Skill: enum.Acrobatics}
	cases := map[string]func() error{
		"edit": func() error {
			_, err := uc.Edit(f.s, f.master, f.p1, id, matchsession.ChainTestEdit{})
			return err
		},
		"remove": func() error { _, err := uc.Remove(f.s, f.master, f.p1, id); return err },
		"add": func() error {
			_, err := uc.Add(f.s, f.master, f.p1, id, subject, 0, matchsession.ChainTestEdit{})
			return err
		},
		"reorder": func() error { _, err := uc.Reorder(f.s, f.master, f.p1, id, nil); return err },
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			if err := run(); !errors.Is(err, appmatch.ErrNotMatchMaster) {
				t.Fatalf("player: err = %v, want ErrNotMatchMaster", err)
			}
		})
	}
}

func TestChainTestsUCPassesSessionErrors(t *testing.T) {
	f := newSTFixture(t)
	uc := appmatch.NewChainTestsUC()
	if _, err := uc.Edit(f.s, f.master, f.master, uuid.New(), matchsession.ChainTestEdit{}); !errors.Is(err, matchsession.ErrChainTestNotFound) {
		t.Fatalf("edit of a test that does not exist: err = %v, want ErrChainTestNotFound", err)
	}
	if _, err := uc.Remove(f.s, f.master, f.master, uuid.New()); !errors.Is(err, matchsession.ErrChainTestNotFound) {
		t.Fatalf("remove of a test that does not exist: err = %v, want ErrChainTestNotFound", err)
	}
	// Sem turno aberto não se acrescenta nem se reordena.
	if _, err := uc.Add(f.s, f.master, f.master, uuid.New(), skilltest.Subject{Skill: enum.Acrobatics}, 0, matchsession.ChainTestEdit{}); !errors.Is(err, matchsession.ErrChainNotOpen) {
		t.Fatalf("add without an open turn: err = %v, want ErrChainNotOpen", err)
	}
	if _, err := uc.Reorder(f.s, f.master, f.master, uuid.New(), nil); !errors.Is(err, matchsession.ErrChainNotOpen) {
		t.Fatalf("reorder without an open turn: err = %v, want ErrChainNotOpen", err)
	}
}
