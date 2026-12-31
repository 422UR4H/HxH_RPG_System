package matchsession_test

import (
	"slices"
	"testing"

	csSheet "github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/sheet"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/service"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// Os testes deste arquivo provam a vida das mecânicas do fluxo disputado na sessão (dono e PO,
// 2026-12-19): o bônus do repelir, a penalidade do aparar e a reserva da esquiva fechada são do
// personagem que os ganhou e duram até a próxima ação ou reação DELE que usa velocidade de ação.
// A ação gasta quando abre, a reação quando é enviada; enquanto espera na fila, a ação já carrega
// o bônus — e por isso ele pode mudar quem abre a seguir.

// freeSpeed é a actionSpeed passiva de uma ficha sem XP num round livre: 11 (a média de 2D10) + 0
// de Legerity.
const freeSpeed = 11

// duelRig é uma sessão com três personagens de ficha real (X, Y e Z) e dados determinísticos.
type duelRig struct {
	s          *matchsession.MatchSession
	x, y, z    uuid.UUID
	px, py, pz uuid.UUID
}

func newDuelRig(t *testing.T, mode enum.RoundMode) *duelRig {
	t.Helper()
	matchUUID := uuid.New()
	px, py, pz := uuid.New(), uuid.New(), uuid.New()
	parts := []*match.Participant{
		makeParticipant(matchUUID, &px), makeParticipant(matchUUID, &py), makeParticipant(matchUUID, &pz),
	}
	sheets := map[uuid.UUID]*csSheet.CharacterSheet{}
	for _, p := range parts {
		sheets[p.Sheet.UUID] = buildPlainSheet(t)
	}
	s := matchsession.NewMatchSession(matchUUID, sheets, parts)
	if mode == enum.Race {
		if _, err := s.SetRoundMode(enum.Race); err != nil {
			t.Fatalf("SetRoundMode: %v", err)
		}
	}
	// Dado 1 por padrão: o acerto de um ataque fica em 2 e a esquiva passiva (11) o evita, então
	// ninguém toma dano e nenhuma morte mexe na fila.
	s.SetRollSource(fixedSource{face: 1})
	return &duelRig{
		s: s, x: parts[0].Sheet.UUID, y: parts[1].Sheet.UUID, z: parts[2].Sheet.UUID,
		px: px, py: py, pz: pz,
	}
}

func (r *duelRig) status(t *testing.T, char uuid.UUID) *match.CharacterStatus {
	t.Helper()
	st, err := r.s.GetCharacterStatus(char)
	if err != nil {
		t.Fatalf("GetCharacterStatus: %v", err)
	}
	return st
}

func (r *duelRig) grant(t *testing.T, char uuid.UUID, m match.Modifier) {
	t.Helper()
	r.status(t, char).Ledger.Add(m)
}

func (r *duelRig) holdsOwnAct(t *testing.T, char uuid.UUID) bool {
	t.Helper()
	return r.status(t, char).Ledger.HasOwnAct()
}

func (r *duelRig) enqueue(t *testing.T, player uuid.UUID, a *action.Action) *action.Action {
	t.Helper()
	if err := r.s.EnqueueAction(player, a); err != nil {
		t.Fatalf("EnqueueAction: %v", err)
	}
	return a
}

func (r *duelRig) attach(t *testing.T, player uuid.UUID, re *action.Action) *service.TurnResolution {
	t.Helper()
	res, err := r.s.AttachReaction(player, re)
	if err != nil {
		t.Fatalf("AttachReaction: %v", err)
	}
	return res
}

// liveReaction é a reação como o turno aberto a guarda (AttachReaction guarda uma cópia).
func (r *duelRig) liveReaction(t *testing.T, id uuid.UUID) *action.Action {
	t.Helper()
	live := r.s.GetActiveRound().CurrentTurn().ReactionRef(id)
	if live == nil {
		t.Fatalf("reaction %v is not on the open turn", id)
	}
	return live
}

// repelBonus é o bônus de um repelir feito com espada — a arma de attackOn e de repelTo.
func repelBonus(against uuid.UUID, amount int) match.Modifier {
	sword := enum.Sword
	return repelBonusWith(against, amount, &sword)
}

// repelBonusWith é o bônus de um repelir feito com weapon (nil = mãos nuas).
func repelBonusWith(against uuid.UUID, amount int, weapon *enum.WeaponName) match.Modifier {
	return match.Modifier{
		Amount: amount, Applies: match.DimActionSpeed, Source: match.SourceSystem,
		Against: match.ScopeOnly(against), ExpiresAt: match.LifetimeNextOwnAct, Reason: "repel: great success bonus",
		MadeWith: &match.MadeWith{Weapon: weapon},
	}
}

func parryPenalty(amount int) match.Modifier {
	return match.Modifier{
		Amount: -amount, Applies: match.DimActionSpeed, Source: match.SourceSystem,
		Against: match.ScopeAnyone(), ExpiresAt: match.LifetimeNextOwnAct, Reason: "repel: near miss penalty",
	}
}

func dodgeReserve(allBut uuid.UUID, amount int) match.Modifier {
	return match.Modifier{
		Amount: amount, Applies: match.DimDodge, Source: match.SourceSystem,
		Against: match.ScopeAllBut(allBut), ExpiresAt: match.LifetimeNextOwnAct, Reason: "closed dodge reserve",
	}
}

// presetAttack é um ataque com o acerto e o dano já rolados, para o desfecho não depender da fonte.
func presetAttack(actor uuid.UUID, hit [2]int, targets ...uuid.UUID) *action.Action {
	atk := &action.Attack{
		Hit:    action.RollCheck{SkillName: enum.Accuracy.String(), Attempts: action.RollAttempts{Primary: []int{hit[0], hit[1]}}},
		Damage: action.RollCheck{Attempts: action.RollAttempts{Primary: []int{1, 1}}},
	}
	return action.NewAction(actor, targets, uuid.Nil, nil, action.ActionSpeed{}, nil, nil, atk, nil, nil, nil, nil)
}

// repelTo é um repelir com espada, a arma de attackOn.
func repelTo(actor, actionID uuid.UUID, dice [2]int) *action.Action {
	sword := enum.Sword
	return repelWith(actor, actionID, dice, &sword)
}

// repelWith é um repelir feito com weapon (nil = mãos nuas).
func repelWith(actor, actionID uuid.UUID, dice [2]int, weapon *enum.WeaponName) *action.Action {
	r := makeReactionTo(actor, actionID)
	r.ReactionKind = action.ReactRepel
	r.Repel = &action.Repel{Weapon: weapon, RollCheck: action.RollCheck{
		SkillName: enum.Repel.String(), Attempts: action.RollAttempts{Primary: []int{dice[0], dice[1]}},
	}}
	return r
}

func dodgeTo(actor, actionID uuid.UUID, kind action.ReactionKind) *action.Action {
	r := action.NewAction(actor, nil, actionID, nil, action.ActionSpeed{}, nil, nil, nil, nil,
		&action.Dodge{RollCheck: action.RollCheck{SkillName: enum.Reflex.String()}}, nil, nil)
	r.ReactionKind = kind
	if kind.Displaces() {
		r.Move = &action.Move{Category: enum.Dash}
	}
	return r
}

func pureMove(actor uuid.UUID) *action.Action {
	return action.NewAction(actor, nil, uuid.Nil, nil, action.ActionSpeed{},
		nil, &action.Move{Category: enum.Shift}, nil, nil, nil, nil, nil)
}

func dodgeTotalOf(t *testing.T, res *service.TurnResolution, char uuid.UUID) int {
	t.Helper()
	if res == nil {
		t.Fatal("no resolution")
	}
	for _, cr := range res.CharacterResults {
		if cr.TargetID == char {
			return cr.Dodge.Total
		}
	}
	t.Fatalf("no character result for %v", char)
	return 0
}

// TestDuelModifiers_RepelBonusReordersTheQueueInTime é o caso "agir num turno em que não agiria"
// (item 4): o bônus nasce no fechamento do turno e a ação de X que espera na fila já o carrega na
// escolha seguinte, abrindo antes de Z.
//
// Números (fichas sem XP, Legerity 0): Y ataca X a 9+9 = 18; Z tem uma ação a 3+3 = 6 (o preço
// congela em 6). X repele (velocidade 9+9 = 18, cobrada na hora) e depois manda um ataque em Y a
// 2+2 = 4. Com o repelir 9+9 contra o acerto 3+2 as velocidades empatam e a margem dá +13 contra Y. A
// chave de X é média(18, 4+13) − 6 = 11,5 contra os 6 de Z; sem bônus seria média(18, 4) − 6 = 5.
func TestDuelModifiers_RepelBonusReordersTheQueueInTime(t *testing.T) {
	cases := []struct {
		name       string
		repelDice  [2]int
		charge     int
		wantSpeed  int
		wantOpener func(r *duelRig) uuid.UUID
	}{
		{"a bonus of 13 makes X open before Z", [2]int{9, 9}, 0, 4 + 13, func(r *duelRig) uuid.UUID { return r.x }},
		{"a bonus of 3 makes X open before Z", [2]int{4, 4}, 0, 7, func(r *duelRig) uuid.UUID { return r.x }},
		{"a tie leaves X after Z", [2]int{3, 2}, 0, 4, func(r *duelRig) uuid.UUID { return r.z }},
		{"charge 5 leaves X ahead at 6.5", [2]int{9, 9}, 5, 17, func(r *duelRig) uuid.UUID { return r.x }},
		{"charge 6 delays X to 5.5", [2]int{9, 9}, 6, 17, func(r *duelRig) uuid.UUID { return r.z }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 9})
			yAtk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
			r.s.SetRollSource(fixedSource{face: 3})
			r.enqueue(t, r.pz, bareAction(r.z))
			if opened := mustOpenNext(t, r.s).Opened; opened == nil || opened.ActionRef().GetActorID() != r.y {
				t.Fatalf("first opener should be Y")
			}

			r.s.SetRollSource(fixedSource{face: 9})
			rep := repelTo(r.x, yAtk.GetID(), tc.repelDice)
			r.attach(t, r.px, rep)
			r.s.SetRollSource(fixedSource{face: 2})
			xAtk := attackOn(r.x, r.y)
			if tc.charge == 0 {
				r.enqueue(t, r.px, xAtk)
			} else {
				spec := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Charge}}, ChargePoints: []*int{&tc.charge}}
				if err := r.s.EnqueueActionWithChain(r.px, xAtk, spec); err != nil {
					t.Fatal(err)
				}
			}
			if xAtk.Speed.Result != 4 {
				t.Fatalf("X's attack speed at enqueue = %d, want 4 (the bonus is not born yet)", xAtk.Speed.Result)
			}
			if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
				t.Fatalf("OpenReaction: %v", err)
			}

			tr := mustOpenNext(t, r.s)
			if tr.Opened == nil {
				t.Fatal("nothing opened")
			}
			opened := tr.Opened.GetAction()
			if want := tc.wantOpener(r); opened.GetActorID() != want {
				t.Fatalf("opened actor = %v, want %v (X=%v, Z=%v)", opened.GetActorID(), want, r.x, r.z)
			}
			speed := opened.Speed.Result
			if opened.GetActorID() != r.x {
				speed = r.s.PendingActions()[0].Speed.Result
			}
			// A Carga de 2+2 falha sem bônus. O golpe ainda ganha os 13 do repelir.
			if tc.charge > 0 && xAtk.Chain.StrikeSpeed != 17 {
				t.Errorf("strike speed after repel = %d, want 17", xAtk.Chain.StrikeSpeed)
			}
			if speed != tc.wantSpeed {
				t.Errorf("X's attack speed = %d, want %d", speed, tc.wantSpeed)
			}
			if opened.GetActorID() == r.x {
				if r.holdsOwnAct(t, r.x) {
					t.Error("X's attack opened: the bonus must be spent")
				}
				if !slices.Contains(tr.LedgerChanged, r.x) {
					t.Errorf("LedgerChanged = %v, want X in it (born and spent)", tr.LedgerChanged)
				}
			}
		})
	}
}

// TestDuelModifiers_BonusLivesUntilTheOwnersOwnAct: o turno de outro personagem e a troca de round
// não tocam no bônus (X reagiu com uma esquiva grátis, então o round não o derruba); a primeira
// ação de X que usa velocidade de ação o gasta.
func TestDuelModifiers_BonusLivesUntilTheOwnersOwnAct(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.grant(t, r.x, repelBonus(r.y, 7))

	r.s.SetRollSource(fixedSource{face: 9})
	yAtk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
	r.s.SetRollSource(fixedSource{face: 4})
	r.enqueue(t, r.pz, bareAction(r.z))
	mustOpenNext(t, r.s) // Y
	r.attach(t, r.px, dodgeTo(r.x, yAtk.GetID(), action.ReactDodge))
	if !r.holdsOwnAct(t, r.x) {
		t.Fatal("a free dodge must not spend the bonus")
	}
	mustOpenNext(t, r.s) // Z: o turno de Y fecha
	if !r.holdsOwnAct(t, r.x) {
		t.Fatal("other characters' turns must not touch X's bonus")
	}
	closeRoundWhenNoActionCanPay(t, r.s)
	if !r.holdsOwnAct(t, r.x) {
		t.Fatal("the bonus must survive the round change")
	}

	r.s.SetRollSource(fixedSource{face: 2})
	first := r.enqueue(t, r.px, attackOn(r.x, r.y))
	if first.Speed.Result != 4+7 {
		t.Fatalf("queued speed = %d, want %d — the queued action already carries the bonus", first.Speed.Result, 4+7)
	}
	tr := mustOpenNext(t, r.s)
	if tr.Opened == nil || tr.Opened.ActionRef().GetID() != first.GetID() {
		t.Fatal("X's attack should open")
	}
	if r.holdsOwnAct(t, r.x) {
		t.Fatal("X's attack opened: the bonus must be gone")
	}
	if !slices.Contains(tr.LedgerChanged, r.x) {
		t.Errorf("LedgerChanged = %v, want X (spent)", tr.LedgerChanged)
	}
	second := r.enqueue(t, r.px, attackOn(r.x, r.y))
	if second.Speed.Result != 4 {
		t.Errorf("next action speed = %d, want 4 — nothing left to carry", second.Speed.Result)
	}
}

func TestDuelModifiers_WhomTheActAims(t *testing.T) {
	t.Run("a bonus against Y does not count on an attack on Z, and that attack loses it", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		a := r.enqueue(t, r.px, attackOn(r.x, r.z))
		if a.Speed.Result != freeSpeed {
			t.Fatalf("speed against Z = %d, want %d", a.Speed.Result, freeSpeed)
		}
		mustOpen(t, r.s)
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("an attack on someone else only loses the bonus")
		}
		if b := r.enqueue(t, r.px, attackOn(r.x, r.y)); b.Speed.Result != freeSpeed {
			t.Errorf("speed against Y after spending = %d, want %d", b.Speed.Result, freeSpeed)
		}
	})

	t.Run("an area action whose targets include Y gets the bonus", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		if a := r.enqueue(t, r.px, attackOn(r.x, r.z, r.y)); a.Speed.Result != freeSpeed+7 {
			t.Errorf("speed = %d, want %d", a.Speed.Result, freeSpeed+7)
		}
	})

	t.Run("the parry penalty counts against anyone, then is spent", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, parryPenalty(4))
		a := r.enqueue(t, r.px, attackOn(r.x, r.z))
		if a.Speed.Result != freeSpeed-4 {
			t.Fatalf("speed = %d, want %d", a.Speed.Result, freeSpeed-4)
		}
		mustOpen(t, r.s)
		if b := r.enqueue(t, r.px, attackOn(r.x, r.y)); b.Speed.Result != freeSpeed {
			t.Errorf("speed after spending = %d, want %d", b.Speed.Result, freeSpeed)
		}
	})

	t.Run("accumulated ones: the attack on Y uses Y's bonus and the penalty, and loses Z's bonus", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		r.grant(t, r.x, repelBonus(r.z, 5))
		r.grant(t, r.x, parryPenalty(2))
		a := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if a.Speed.Result != freeSpeed+7-2 {
			t.Fatalf("speed = %d, want %d", a.Speed.Result, freeSpeed+7-2)
		}
		mustOpen(t, r.s)
		if r.holdsOwnAct(t, r.x) {
			t.Error("Y's bonus and the penalty were used, Z's bonus was lost: nothing is left")
		}
	})
}

func TestDuelModifiers_WhatSpends(t *testing.T) {
	t.Run("a pure move loses the repel bonus and keeps the penalty", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		r.grant(t, r.x, parryPenalty(2))
		r.enqueue(t, r.px, pureMove(r.x))
		tr := mustOpenNext(t, r.s)
		if !slices.Contains(tr.LedgerChanged, r.x) {
			t.Errorf("LedgerChanged = %v, want X (the bonus was lost)", tr.LedgerChanged)
		}
		if a := r.enqueue(t, r.px, attackOn(r.x, r.y)); a.Speed.Result != freeSpeed-2 {
			t.Errorf("speed = %d, want %d — the bonus is gone, the penalty stays", a.Speed.Result, freeSpeed-2)
		}
	})

	t.Run("pulling an action spends, and the owner's other queued actions lose the bonus", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		first := r.enqueue(t, r.px, attackOn(r.x, r.y))
		second := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if second.Speed.Result != freeSpeed+7 {
			t.Fatalf("both queued actions carry the bonus while they wait; got %d", second.Speed.Result)
		}
		tr, err := r.s.PullAction(first.GetID())
		if err != nil {
			t.Fatalf("PullAction: %v", err)
		}
		if got := tr.Opened.GetAction().Speed.Result; got != freeSpeed+7 {
			t.Errorf("opened speed = %d, want %d — it opens with what it spent", got, freeSpeed+7)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the pulled action spends the bonus")
		}
		if second.Speed.Result != freeSpeed {
			t.Errorf("the other queued action = %d, want %d — re-derived without the spent bonus", second.Speed.Result, freeSpeed)
		}
		if !slices.Contains(tr.LedgerChanged, r.x) {
			t.Errorf("LedgerChanged = %v, want X", tr.LedgerChanged)
		}
	})

	t.Run("a cancelled queued action does not spend", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		a := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if _, err := r.s.CancelAction(r.px, a.GetID()); err != nil {
			t.Fatalf("CancelAction: %v", err)
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("cancelling must not spend the bonus")
		}
	})
}

func TestDuelModifiers_Reactions(t *testing.T) {
	// openYAttack abre um ataque de Y em X num round livre.
	openYAttack := func(t *testing.T, r *duelRig) *action.Action {
		t.Helper()
		a := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
		mustOpen(t, r.s)
		return a
	}

	t.Run("the seated default reaction does not spend", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		openYAttack(t, r)
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("the reaction the system seated is not X's act")
		}
	})

	t.Run("a free dodge neither spends nor uses", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		atk := openYAttack(t, r)
		r.attach(t, r.px, dodgeTo(r.x, atk.GetID(), action.ReactDodge))
		if _, err := r.s.CloseOpenTurn(); err != nil {
			t.Fatalf("CloseOpenTurn: %v", err)
		}
		if !r.holdsOwnAct(t, r.x) {
			t.Fatal("a free reaction must not spend the bonus")
		}
	})

	t.Run("a repel against Y spends, and its own speed carries the bonus through a re-derive", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		atk := openYAttack(t, r)
		rep := repelTo(r.x, atk.GetID(), [2]int{1, 1})
		r.attach(t, r.px, rep)
		if got := r.liveReaction(t, rep.GetID()).Speed.Result; got != freeSpeed+7 {
			t.Fatalf("repel speed = %d, want %d — the reaction aims at Y, its attacker", got, freeSpeed+7)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("a repel uses action speed: it spends the bonus when sent")
		}
		if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
			t.Errorf("TakeLedgerChanged = %v, want X", changed)
		}
		// A edição do mestre re-deriva a velocidade: ela continua lendo o que a reação gastou.
		ma := action.NewMasterAction()
		ma.ActionID = rep.GetID()
		ma.Conditions = []action.ConditionEdit{{Field: action.FieldSpeed, Condition: action.RollCondition{Modifier: 3}}}
		if _, err := r.s.ApplyMasterAction(ma, uuid.New()); err != nil {
			t.Fatalf("ApplyMasterAction: %v", err)
		}
		if got := r.liveReaction(t, rep.GetID()).Speed.Result; got != freeSpeed+7+3 {
			t.Errorf("re-derived repel speed = %d, want %d", got, freeSpeed+7+3)
		}
	})

	t.Run("an action consumed by a reaction: the reaction spends", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		r.enqueue(t, r.px, attackOn(r.x, r.y))
		atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
		if _, err := r.s.PullAction(atk.GetID()); err != nil {
			t.Fatalf("PullAction: %v", err)
		}
		rep := repelTo(r.x, atk.GetID(), [2]int{1, 1})
		r.attach(t, r.px, rep)
		if len(r.s.PendingActions()) != 0 {
			t.Fatalf("pending = %d, want 0 — the repel consumed X's queued attack", len(r.s.PendingActions()))
		}
		if got := r.liveReaction(t, rep.GetID()).Speed.Result; got != freeSpeed+7 {
			t.Errorf("repel speed = %d, want %d", got, freeSpeed+7)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Error("the reaction that took the action's place spends the bonus")
		}
	})
}

func TestDuelModifiers_ClosedDodgeReserve(t *testing.T) {
	t.Run("read by any later dodge against a third party until X acts with action speed", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, dodgeReserve(r.y, 5))

		r.enqueue(t, r.pz, presetAttack(r.z, [2]int{1, 1}, r.x))
		withReserve := dodgeTotalOf(t, mustOpenNext(t, r.s).OpenedResolution, r.x)

		r.enqueue(t, r.pz, presetAttack(r.z, [2]int{1, 1}, r.x))
		if got := dodgeTotalOf(t, mustOpenNext(t, r.s).OpenedResolution, r.x); got != withReserve {
			t.Fatalf("dodge in a later turn = %d, want %d — the seated default reads the reserve and does not spend it", got, withReserve)
		}

		r.enqueue(t, r.px, attackOn(r.x, r.z))
		mustOpenNext(t, r.s) // o ataque de X gasta a reserva
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("X's attack spends the reserve")
		}
		r.enqueue(t, r.pz, presetAttack(r.z, [2]int{1, 1}, r.x))
		without := dodgeTotalOf(t, mustOpenNext(t, r.s).OpenedResolution, r.x)
		if withReserve-without != 5 {
			t.Errorf("dodge with reserve %d, without %d: want a difference of 5", withReserve, without)
		}
	})

	t.Run("a standard escape against a third party spends it and still reads it in its own resolution", func(t *testing.T) {
		closedDodge := func(t *testing.T, reserve bool) (int, *duelRig) {
			t.Helper()
			r := newDuelRig(t, enum.Free)
			if reserve {
				r.grant(t, r.x, dodgeReserve(r.y, 5))
			}
			atk := r.enqueue(t, r.pz, presetAttack(r.z, [2]int{1, 1}, r.x))
			mustOpen(t, r.s)
			// Dados 4 na esquiva da fuga: longe do 1 e do 10, o total é só a soma.
			r.s.SetRollSource(fixedSource{face: 4})
			r.attach(t, r.px, dodgeTo(r.x, atk.GetID(), action.ReactEscape))
			tr, err := r.s.CloseOpenTurn()
			if err != nil {
				t.Fatalf("CloseOpenTurn: %v", err)
			}
			return dodgeTotalOf(t, tr.ClosedResolution, r.x), r
		}
		with, r := closedDodge(t, true)
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("a standard escape uses action speed: it spends the reserve")
		}
		without, _ := closedDodge(t, false)
		if with-without != 5 {
			t.Errorf("escape dodge with reserve %d, without %d: want a difference of 5", with, without)
		}
	})
}

// TestDuelModifiers_PullOpensWithTheBonusBornInTheTurnItCloses: o mestre puxa a ação de X num round
// disputado, e a puxada fecha o turno em que o bônus nasceu (pullAction fecha antes de medir o
// preço e de abrir). A ação abre já com o bônus e o gasta. Números do caso do bônus de 13 em
// TestDuelModifiers_RepelBonusReordersTheQueueInTime.
func TestDuelModifiers_PullOpensWithTheBonusBornInTheTurnItCloses(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 9})
	yAtk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
	r.s.SetRollSource(fixedSource{face: 3})
	r.enqueue(t, r.pz, bareAction(r.z))
	mustOpenNext(t, r.s) // Y
	r.s.SetRollSource(fixedSource{face: 9})
	rep := repelTo(r.x, yAtk.GetID(), [2]int{9, 9})
	r.attach(t, r.px, rep)
	r.s.SetRollSource(fixedSource{face: 2})
	xAtk := r.enqueue(t, r.px, attackOn(r.x, r.y))
	if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
		t.Fatalf("OpenReaction: %v", err)
	}
	r.s.TakeLedgerChanged() // o que o envio do repelir anotou não interessa aqui

	tr, err := r.s.PullAction(xAtk.GetID())
	if err != nil {
		t.Fatalf("PullAction: %v", err)
	}
	if got := tr.Opened.GetAction().Speed.Result; got != 4+13 {
		t.Errorf("pulled speed = %d, want %d — the bonus born in the closed turn", got, 4+13)
	}
	if r.holdsOwnAct(t, r.x) {
		t.Error("the pulled action spends the bonus")
	}
	if !slices.Contains(tr.LedgerChanged, r.x) {
		t.Errorf("LedgerChanged = %v, want X", tr.LedgerChanged)
	}
}

// TestDuelModifiers_FailedCommandKeepsTheChangedSet: um comando que falha não entrega o conjunto
// dos ledgers mudados — ele fica para o próximo comando que dá certo (ou para TakeLedgerChanged).
func TestDuelModifiers_FailedCommandKeepsTheChangedSet(t *testing.T) {
	r := newDuelRig(t, enum.Free)
	r.grant(t, r.x, repelBonus(r.y, 7))
	atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
	mustOpen(t, r.s)
	r.attach(t, r.px, repelTo(r.x, atk.GetID(), [2]int{1, 1})) // gasta: X entra no conjunto

	if _, err := r.s.PullAction(uuid.New()); err == nil {
		t.Fatal("pulling an unknown action must fail")
	}
	if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
		t.Errorf("TakeLedgerChanged after a failed pull = %v, want X kept", changed)
	}
}

// TestDuelModifiers_RestoredActionDoesNotCarryASpentBonus: um status tira da fila uma ação de X
// que carregava o bônus; antes de o mestre desfazer o status, X gasta o bônus com outro ato. A
// ação devolvida não pode trazer o bônus de novo dentro da velocidade de antes da saída (contaria
// duas vezes). Sem gasto no meio, ela volta exatamente como saiu.
func TestDuelModifiers_RestoredActionDoesNotCarryASpentBonus(t *testing.T) {
	cases := []struct {
		name      string
		spend     bool
		wantSpeed int
	}{
		{"spent in between: restored without the bonus", true, freeSpeed},
		{"nothing spent: restored with the speed it had", false, freeSpeed + 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Free)
			r.grant(t, r.x, repelBonus(r.y, 7))
			// O ataque que anda junto cai com o Preso; o ataque parado fica.
			walking := r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
			standing := r.enqueue(t, r.px, attackOn(r.x, r.y))
			if walking.Speed.Result != freeSpeed+7 {
				t.Fatalf("setup: queued speed = %d, want %d", walking.Speed.Result, freeSpeed+7)
			}
			before := rollsOf(walking)

			setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindRestrained))
			drops := r.s.DropRefusedByStatus(r.x)
			if len(drops) != 1 || drops[0].Action.GetID() != walking.GetID() {
				t.Fatalf("setup: drops = %v, want only the walking attack", idsOf(matchsession.DroppedActions(drops)))
			}
			if tc.spend {
				if _, err := r.s.PullAction(standing.GetID()); err != nil {
					t.Fatalf("PullAction: %v", err)
				}
				if r.holdsOwnAct(t, r.x) {
					t.Fatal("setup: the pulled attack must spend the bonus")
				}
			}

			setEffects(r.s, r.x)
			if restored, refused := r.s.RestoreCancelledByStatus(drops); len(restored) != 1 {
				t.Fatalf("restored = %v, refused = %+v, want the walking attack", idsOf(restored), refused)
			}
			if got := walking.Speed.Result; got != tc.wantSpeed {
				t.Errorf("restored speed = %d, want %d", got, tc.wantSpeed)
			}
			if !tc.spend {
				if got := rollsOf(walking); got != before {
					t.Errorf("restored with %s, want exactly %s", got, before)
				}
			}
		})
	}
}

// TestDuelModifiers_RepelBonusWeapon: o bônus do repelir é usado só por um golpe com a arma que
// repeliu (dono, 2026-12-19). Com outra arma a ação na fila não o carrega, e abri-la o perde.
func TestDuelModifiers_RepelBonusWeapon(t *testing.T) {
	fist, sword := enum.Fist, enum.Sword
	for _, tc := range []struct {
		name          string
		repel, attack *enum.WeaponName
		want          int
	}{
		{"implicit fist to explicit fist", nil, &fist, 25},
		{"explicit fist to implicit fist", &fist, nil, 25},
		{"explicit fist to sword", &fist, &sword, 18},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Race)
			r.s.SetRollSource(fixedSource{face: 9})
			atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
			mustOpen(t, r.s)
			// Velocidades iguais a 18. Repelir 12 contra acerto 5 dá +7 contra Y.
			rep := repelWith(r.x, atk.GetID(), [2]int{6, 6}, tc.repel)
			r.attach(t, r.px, rep)
			if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
			next := attackOn(r.x, r.y)
			next.Attack.Weapon = tc.attack
			if got := r.enqueue(t, r.px, next).Speed.Result; got != tc.want {
				t.Fatalf("velocidade do ataque contra Y = %d, esperava %d", got, tc.want)
			}
		})
	}

	t.Run("a queued attack on Y with another weapon does not carry it, and opening it loses it", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7)) // espada
		bare := attackOn(r.x, r.y)
		bare.Attack.Weapon = nil
		a := r.enqueue(t, r.px, bare)
		if a.Speed.Result != freeSpeed {
			t.Fatalf("queued speed = %d, want %d — bare hands do not use a sword bonus", a.Speed.Result, freeSpeed)
		}
		same := r.enqueue(t, r.px, attackOn(r.x, r.y))
		if same.Speed.Result != freeSpeed+7 {
			t.Fatalf("queued sword attack = %d, want %d", same.Speed.Result, freeSpeed+7)
		}
		tr, err := r.s.PullAction(a.GetID())
		if err != nil {
			t.Fatalf("PullAction: %v", err)
		}
		if got := tr.Opened.GetAction().Speed.Result; got != freeSpeed {
			t.Errorf("opened speed = %d, want %d — a lost bonus never counts in the act that lost it", got, freeSpeed)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("the attack with another weapon loses the bonus")
		}
		if !slices.Contains(tr.LedgerChanged, r.x) {
			t.Errorf("LedgerChanged = %v, want X", tr.LedgerChanged)
		}
		if same.Speed.Result != freeSpeed {
			t.Errorf("the queued sword attack = %d, want %d — re-derived without the lost bonus", same.Speed.Result, freeSpeed)
		}
	})

	t.Run("bare hands both: the bare-hands attack uses the bare-hands bonus", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonusWith(r.y, 7, nil))
		bare := attackOn(r.x, r.y)
		bare.Attack.Weapon = nil
		if a := r.enqueue(t, r.px, bare); a.Speed.Result != freeSpeed+7 {
			t.Errorf("speed = %d, want %d", a.Speed.Result, freeSpeed+7)
		}
		if a := r.enqueue(t, r.px, attackOn(r.x, r.y)); a.Speed.Result != freeSpeed {
			t.Errorf("sword speed = %d, want %d", a.Speed.Result, freeSpeed)
		}
	})

	t.Run("a repel against Y with another weapon does not read it and loses it", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
		mustOpen(t, r.s)
		rep := repelWith(r.x, atk.GetID(), [2]int{1, 1}, nil)
		r.attach(t, r.px, rep)
		if got := r.liveReaction(t, rep.GetID()).Speed.Result; got != freeSpeed {
			t.Errorf("repel speed = %d, want %d", got, freeSpeed)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("a repel with another weapon loses the bonus")
		}
		if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
			t.Errorf("TakeLedgerChanged = %v, want X", changed)
		}
	})

	t.Run("a repel against Z with the sword loses the bonus against Y", func(t *testing.T) {
		r := newDuelRig(t, enum.Free)
		r.grant(t, r.x, repelBonus(r.y, 7))
		atk := r.enqueue(t, r.pz, presetAttack(r.z, [2]int{1, 1}, r.x))
		mustOpen(t, r.s)
		rep := repelTo(r.x, atk.GetID(), [2]int{1, 1})
		r.attach(t, r.px, rep)
		if got := r.liveReaction(t, rep.GetID()).Speed.Result; got != freeSpeed {
			t.Errorf("repel speed = %d, want %d", got, freeSpeed)
		}
		if r.holdsOwnAct(t, r.x) {
			t.Fatal("a repel against someone else loses the bonus")
		}
	})
}

// TestDuelModifiers_NeutralReactionsKeepTheBonus: as reações padrão, a esquiva, a esquiva fechada
// e o não fazer nada não mexem no bônus do repelir (dono, 2026-12-19).
func TestDuelModifiers_NeutralReactionsKeepTheBonus(t *testing.T) {
	for _, kind := range []action.ReactionKind{action.ReactDefault, action.ReactDodge, action.ReactClosedDodge, action.ReactNothing} {
		t.Run(string(kind), func(t *testing.T) {
			r := newDuelRig(t, enum.Free)
			r.grant(t, r.x, repelBonus(r.y, 7))
			atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
			mustOpen(t, r.s)
			r.attach(t, r.px, dodgeTo(r.x, atk.GetID(), kind))
			if !r.holdsOwnAct(t, r.x) {
				t.Fatalf("%s must keep the bonus", kind)
			}
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatalf("CloseOpenTurn: %v", err)
			}
			// A esquiva fechada e o não fazer nada levam o golpe, e o dano pode deixar X Atordoado
			// (o atordoamento depois do dano, fase 3 dos testes): tirado aqui, para X poder agir.
			setEffects(r.s, r.x)
			if a := r.enqueue(t, r.px, attackOn(r.x, r.y)); a.Speed.Result != freeSpeed+7 {
				t.Errorf("speed after %s = %d, want %d", kind, a.Speed.Result, freeSpeed+7)
			}
		})
	}
}

// TestDuelModifiers_EscapesLoseTheBonus: toda fuga perde o bônus do repelir, e a própria fuga não
// o lê na sua velocidade (um bônus perdido nunca conta no ato que o perdeu). A fuga fechada que
// consome o "andar + atacar Y" da fila é o ato da fuga, não o do ataque: o bônus é perdido.
func TestDuelModifiers_EscapesLoseTheBonus(t *testing.T) {
	// escapeAgainstY monta a cena — com ou sem o bônus — e devolve a fuga como o turno a guarda.
	escapeAgainstY := func(t *testing.T, kind action.ReactionKind, bonus bool) (*duelRig, *action.Action) {
		t.Helper()
		r := newDuelRig(t, enum.Free)
		if bonus {
			r.grant(t, r.x, repelBonus(r.y, 7))
		}
		queued := attackOn(r.x, r.y)
		queued.Move = &action.Move{Category: enum.Shift, Position: [3]int{4, 4, 0}}
		if kind != action.ReactClosedEscape {
			queued.Move.Category = enum.Dash
		}
		r.enqueue(t, r.px, queued)
		want := freeSpeed
		if bonus {
			want += 7
		}
		if queued.Speed.Result != want {
			t.Fatalf("setup: queued speed = %d, want %d", queued.Speed.Result, want)
		}
		atk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{1, 1}, r.x))
		if _, err := r.s.PullAction(atk.GetID()); err != nil {
			t.Fatalf("PullAction: %v", err)
		}
		esc := dodgeTo(r.x, atk.GetID(), kind)
		if kind == action.ReactClosedEscape {
			esc.Move = &action.Move{Category: enum.Shift}
		}
		r.attach(t, r.px, esc)
		if slices.ContainsFunc(r.s.PendingActions(), func(p *action.Action) bool { return p.GetID() == queued.GetID() }) {
			t.Fatal("setup: the escape should consume X's queued move + attack")
		}
		return r, r.liveReaction(t, esc.GetID())
	}

	for _, kind := range []action.ReactionKind{action.ReactEscape, action.ReactEscapeGuard, action.ReactClosedEscape} {
		t.Run(string(kind), func(t *testing.T) {
			r, esc := escapeAgainstY(t, kind, true)
			if r.holdsOwnAct(t, r.x) {
				t.Fatalf("%s loses the bonus", kind)
			}
			if changed := r.s.TakeLedgerChanged(); !slices.Contains(changed, r.x) {
				t.Errorf("TakeLedgerChanged = %v, want X", changed)
			}
			// Controle: a mesma fuga sem bônus nenhum (com a mesma troca e os mesmos dados).
			_, control := escapeAgainstY(t, kind, false)
			if esc.Speed.Result != control.Speed.Result {
				t.Errorf("escape speed = %d, want %d — the lost bonus must not count in the escape", esc.Speed.Result, control.Speed.Result)
			}
		})
	}
}

// TestDuelModifiers_RestoredActionCarriesABonusEarnedMeanwhile: um status tira da fila o ataque de
// X em Y; enquanto ele está fora, X ganha o bônus contra Y com um repelir de espada. Desfeito o
// status, a ação volta re-derivada (o ledger de X mudou) e carrega o bônus — como as que ficaram
// na fila.
func TestDuelModifiers_RestoredActionCarriesABonusEarnedMeanwhile(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.s.SetRollSource(fixedSource{face: 6})
	const speed = 12
	walking := r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
	if walking.Speed.Result != speed {
		t.Fatalf("setup: queued speed = %d, want %d", walking.Speed.Result, speed)
	}
	setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindRestrained))
	drops := r.s.DropRefusedByStatus(r.x)
	if len(drops) != 1 {
		t.Fatalf("setup: drops = %d, want 1", len(drops))
	}

	yAtk := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
	mustOpen(t, r.s)
	rep := repelTo(r.x, yAtk.GetID(), [2]int{9, 9})
	r.attach(t, r.px, rep)
	if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
		t.Fatalf("OpenReaction: %v", err)
	}
	if _, err := r.s.CloseOpenTurn(); err != nil {
		t.Fatalf("CloseOpenTurn: %v", err)
	}
	bonus := r.status(t, r.x).Ledger.TotalAmount(match.DimActionSpeed, []uuid.UUID{r.y})
	if bonus <= 0 {
		t.Fatalf("setup: X should have earned a bonus against Y; ledger reads %d", bonus)
	}

	setEffects(r.s, r.x)
	if restored, refused := r.s.RestoreCancelledByStatus(drops); len(restored) != 1 {
		t.Fatalf("restored = %v, refused = %+v", idsOf(restored), refused)
	}
	if got := walking.Speed.Result; got != speed+bonus {
		t.Errorf("restored speed = %d, want %d — the bonus earned while it was out", got, speed+bonus)
	}
}

// TestDuelModifiers_RestoreRederiveKeepsTheSwapDisadvantage: a re-derivação do desfazer usa o viés
// do sistema com que a ação chegou (a troca: X cancelou antes, no round disputado).
func TestDuelModifiers_RestoreRederiveKeepsTheSwapDisadvantage(t *testing.T) {
	r := newDuelRig(t, enum.Race)
	r.grant(t, r.x, repelBonus(r.y, 7))
	first := r.enqueue(t, r.px, bareAction(r.x))
	if _, err := r.s.CancelAction(r.px, first.GetID()); err != nil {
		t.Fatalf("CancelAction: %v", err)
	}
	walking := r.enqueue(t, r.px, attackMoveBy(r.x, r.y))
	standing := r.enqueue(t, r.px, attackOn(r.x, r.y))
	if walking.SystemBias != -1 {
		t.Fatalf("setup: SystemBias = %d, want -1 (swap after a cancel in Race)", walking.SystemBias)
	}
	setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindRestrained))
	drops := r.s.DropRefusedByStatus(r.x)
	if len(drops) != 1 {
		t.Fatalf("setup: drops = %d, want 1", len(drops))
	}
	if _, err := r.s.PullAction(standing.GetID()); err != nil {
		t.Fatalf("PullAction: %v", err)
	}
	if r.holdsOwnAct(t, r.x) {
		t.Fatal("setup: the pulled attack must use the bonus (the ledger moves)")
	}
	setEffects(r.s, r.x)
	if restored, refused := r.s.RestoreCancelledByStatus(drops); len(restored) != 1 {
		t.Fatalf("restored = %v, refused = %+v", idsOf(restored), refused)
	}
	if walking.SystemBias != -1 {
		t.Errorf("restored SystemBias = %d, want -1 — the re-derive keeps the swap disadvantage", walking.SystemBias)
	}
}

func TestChargedStrikeRestoredAfterRepel(t *testing.T) {
	r := newDuelRig(t, enum.Free)
	r.grant(t, r.x, repelBonus(r.y, 7))
	src := &countingSource{face: 9}
	r.s.SetRollSource(src)
	a := attackOn(r.x, r.y)
	points := 8
	spec := &matchsession.ChainSpec{Tests: []skilltest.Subject{{Skill: enum.Charge}}, ChargePoints: []*int{&points}}
	if err := r.s.EnqueueActionWithChain(r.px, a, spec); err != nil {
		t.Fatal(err)
	}
	before := src.rolls
	setEffects(r.s, r.x, kindOnly(r.x, statuseffect.KindUnconscious))
	drops := r.s.DropRefusedByStatus(r.x)
	setEffects(r.s, r.x)
	restored, refused := r.s.RestoreCancelledByStatus(drops)
	if len(restored) != 1 || restored[0].GetID() != a.GetID() || len(refused) != 0 {
		t.Fatalf("restored=%v refused=%v", idsOf(restored), refused)
	}
	// Velocidade 11+7, fila 18−8, golpe 18+8. A Carga conserva os dois noves.
	ck := r.s.Chain(a.GetID()).Tests[0]
	if src.rolls != before || !slices.Equal(ck.Attempts.Primary, []int{9, 9}) || a.OrderSpeed() != 10 || a.Chain.StrikeSpeed != 26 || ck.StrikeSpeed != 26 {
		t.Fatalf("rolls=%d (was %d), dice=%v order=%d strike=%d check=%d", src.rolls, before, ck.Attempts.Primary, a.OrderSpeed(), a.Chain.StrikeSpeed, ck.StrikeSpeed)
	}
}

func TestRepelSpeedUsesTheReactionsWeaponAndOpponent(t *testing.T) {
	for _, tc := range []struct {
		name                string
		bare, otherOpponent bool
		want, balance       int
	}{
		{"same weapon reads the bonus once", false, false, 25, 4},
		{"switching weapons loses the queued bonus", true, false, 18, -3},
		{"a different attacker loses the queued bonus", false, true, 18, -3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newDuelRig(t, enum.Race)
			d.grant(t, d.x, repelBonus(d.y, 7))
			player, attacker := d.py, d.y
			if tc.otherOpponent {
				player, attacker = d.pz, d.z
			}
			d.s.SetRollSource(fixedSource{face: 9})
			atk := d.enqueue(t, player, presetAttack(attacker, [2]int{4, 5}, d.x))
			mustOpen(t, d.s)
			// Velocidade 27 contra 25 (ou 18 sem o bônus), margem 15 − 9.
			if _, err := d.s.ApplyMasterAction(conditionOn(atk.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 9}), uuid.New()); err != nil {
				t.Fatal(err)
			}
			queued := d.enqueue(t, d.px, attackOn(d.x, d.y))
			if queued.Speed.Result != 25 {
				t.Fatalf("a ação na fila esperava com velocidade %d, queria 25", queued.Speed.Result)
			}
			rep := repelTo(d.x, atk.GetID(), [2]int{7, 8})
			if tc.bare {
				rep.Repel.Weapon = nil
			}
			if tc.otherOpponent {
				rep.TargetID = []uuid.UUID{d.y}
			}
			d.s.SetRollSource(&scriptedFaces{faces: []int{9, 2, 3}})
			preview := d.attach(t, d.px, rep)
			if got := preview.CharacterResults[0].Payouts; len(got) != 1 || got[0].Amount != tc.balance {
				t.Fatalf("saldo esperado %+d, obtido %+v", tc.balance, got)
			}
			if got := rep.Speed.Result; got != tc.want || d.holdsOwnAct(t, d.x) {
				t.Fatalf("velocidade = %d, queria %d e o bônus gasto", got, tc.want)
			}
			edited, err := d.s.ApplyMasterAction(conditionOn(rep.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 1}), uuid.New())
			if err != nil {
				t.Fatal(err)
			}
			if got := edited.CharacterResults[0].Payouts; len(got) != 1 || got[0].Amount != tc.balance+1 {
				t.Fatalf("saldo após edição esperado %+d, obtido %+v", tc.balance+1, got)
			}
			if _, speeds := d.s.BarState(d.x, action.BarAction); !slices.Equal(speeds, []int{tc.want}) {
				t.Fatalf("velocidade já paga mudou após a edição: %v", speeds)
			}
			if got := d.liveReaction(t, rep.GetID()).Speed.Result; got != tc.want+1 {
				t.Errorf("velocidade após edição = %d, queria %d", got, tc.want+1)
			}
		})
	}
}

func TestRepelNoBalanceInFreeRound(t *testing.T) {
	for _, tc := range []struct {
		name string
		dice [2]int
	}{
		{"success", [2]int{9, 9}},
		{"parry", [2]int{2, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newDuelRig(t, enum.Free)
			attack := r.enqueue(t, r.py, presetAttack(r.y, [2]int{3, 2}, r.x))
			mustOpenNext(t, r.s)
			rep := repelTo(r.x, attack.GetID(), tc.dice)
			res := r.attach(t, r.px, rep)
			cr := res.CharacterResults[0]
			if !cr.Avoided || len(cr.Payouts) != 0 || rep.Speed.Result != freeSpeed {
				t.Fatalf("livre com velocidade %d e resultado %+v", rep.Speed.Result, cr)
			}
			if _, _, err := r.s.OpenReaction(rep.GetID()); err != nil {
				t.Fatal(err)
			}
			if _, err := r.s.CloseOpenTurn(); err != nil {
				t.Fatal(err)
			}
			if r.holdsOwnAct(t, r.x) {
				t.Fatal("saldo de duelo no modo livre")
			}
		})
	}
}

func TestRepelBalanceTracksSlowedOnOpenAttackWithoutRepricing(t *testing.T) {
	d := newDuelRig(t, enum.Race)
	d.s.SetRollSource(fixedSource{face: 9})
	a := d.enqueue(t, d.py, presetAttack(d.y, [2]int{4, 5}, d.x))
	open := mustOpen(t, d.s).ActionRef()
	rep := repelTo(d.x, a.GetID(), [2]int{7, 8})
	d.attach(t, d.px, rep)
	if _, _, err := d.s.OpenReaction(rep.GetID()); err != nil {
		t.Fatal(err)
	}
	d.s.SetRollSource(fixedSource{face: 4})
	check := func(speed, balance int) {
		t.Helper()
		got := d.s.ResolveOpenTurn().CharacterResults[0].Payouts
		if open.Speed.Result != speed || len(got) != 1 || got[0].Amount != balance {
			t.Errorf("velocidade %d, saldo %+v, esperados %d e %+d", open.Speed.Result, got, speed, balance)
		}
		if _, paid := d.s.PublicBarState(d.y, action.BarAction); !slices.Equal(paid, []int{18}) {
			t.Fatalf("média alterada após a abertura: %v", paid)
		}
	}
	check(18, 6) // 15 − 9, velocidades iguais
	changeStatus(d.s, d.y, slowedOf(d.y, 1))
	check(13, 11) // Lento usa 9 e 4
	if _, err := d.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldDamage, action.RollCondition{Modifier: 1}), uuid.New()); err != nil {
		t.Fatal(err)
	}
	check(13, 11)
	if _, err := d.s.ApplyMasterAction(conditionOn(a.GetID(), action.FieldSpeed, action.RollCondition{Modifier: 2}), uuid.New()); err != nil {
		t.Fatal(err)
	}
	check(15, 9)
	changeStatus(d.s, d.y)
	check(20, 4)
	if !slices.Equal(open.Speed.Attempts.Primary, []int{9, 9}) || !slices.Equal(open.Speed.Attempts.Extra, []int{4}) {
		t.Fatalf("dados da velocidade: %+v", open.Speed.Attempts)
	}
	tr, err := d.s.CloseOpenTurn()
	if err != nil {
		t.Fatal(err)
	}
	if got := tr.ClosedResolution.CharacterResults[0].Payouts; len(got) != 1 || got[0].Amount != 4 {
		t.Fatalf("saldo liquidado: %+v", got)
	}
}

func TestOpenedDefaultReplacementRevealsOnlyItsPaidSpeeds(t *testing.T) {
	for _, kind := range []action.ReactionKind{action.ReactRepel, action.ReactEscape} {
		t.Run(string(kind), func(t *testing.T) {
			d := sequenceRig(t)
			a := d.enqueue(t, d.py, presetAttack(d.y, [2]int{4, 5}, d.x, d.z))
			turn := mustOpen(t, d.s)
			seat := turn.SeatedFor(d.x).GetID()
			if _, _, err := d.s.OpenReaction(seat); err != nil {
				t.Fatal(err)
			}
			at, _ := turn.ReactionOpenedAt(seat)
			d.attach(t, d.pz, repelTo(d.z, a.GetID(), [2]int{7, 8}))
			r := repelTo(d.x, a.GetID(), [2]int{7, 8})
			bars := []action.Bar{action.BarAction}
			if kind == action.ReactEscape {
				r = dodgeTo(d.x, a.GetID(), kind)
				bars = append(bars, action.BarMove)
			}
			d.attach(t, d.px, r)
			if got, ok := turn.ReactionOpenedAt(r.GetID()); !ok || !at.Equal(got) || turn.IsOpened(seat) {
				t.Error("abertura não foi transferida")
			}
			for _, bar := range bars {
				b := d.status(t, d.x).BarFor(bar)
				if !slices.Equal(b.Speeds, []int{12}) || !slices.Equal(b.PublicSpeeds(), []int{12}) {
					t.Errorf("barra %s, paga %v pública %v", bar, b.Speeds, b.PublicSpeeds())
				}
			}
			if got := d.status(t, d.z).BarFor(action.BarAction).PublicSpeeds(); len(got) != 0 {
				t.Errorf("outra reação exposta: %v", got)
			}
		})
	}
}
