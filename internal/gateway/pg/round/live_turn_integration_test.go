//go:build integration

package round_test

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/pgtest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

func TestTreatmentOnTurnChange(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, verb := range []string{"open_next_action", "pull_action"} {
		for _, tc := range []struct {
			name            string
			attack, restart bool
			stamina         bool
			afterA, afterB  int
			treatments      int
		}{
			{name: "test", afterA: 30, afterB: 29, treatments: 1},
			{name: "test/restart", restart: true, afterA: 30, afterB: 29, treatments: 1},
			{name: "attack", attack: true, afterA: 26, afterB: 25, treatments: 1},
			{name: "attack/restart", attack: true, restart: true, afterA: 26, afterB: 25, treatments: 1},
			{name: "stamina", stamina: true, afterA: 30, afterB: 29, treatments: 1},
			{name: "two treatments", attack: true, afterA: 26, afterB: 24, treatments: 2},
		} {
			t.Run(verb+"/"+tc.name, func(t *testing.T) {
				f := newOpeningTable(t, pool, false)
				var initialVersion string
				if err := pool.QueryRow(t.Context(), `
					UPDATE character_sheets SET health_curr_pts=30, stamina_curr_pts=8
					WHERE uuid=$1 RETURNING xmin::text`, f.pc).Scan(&initialVersion); err != nil {
					t.Fatal(err)
				}
				effects := f.seedTreatments(t, tc.treatments)
				master := f.lobby(t, f.master)
				player := f.lobby(t, f.player)
				command(t, master, "start_match", struct{}{})
				readWS(t, master, game.MsgTypeMatchStarted, nil)
				a := f.openFirstTurn(t, master, tc.attack)
				sp := 8
				if tc.stamina {
					command(t, master, "adjust_status_bar", map[string]any{
						"characterId": f.pc, "resource": "sp", "operation": "subtract", "value": 1, "expectedCurrent": sp,
					})
					readWS(t, master, game.MsgTypeCharacterVitalsUpdated, nil)
					sp = 7
				}
				b := f.openTreatment(t, master, player, verb, effects, tc.afterB)
				version := f.checkTreatment(t, effects, a, tc.afterA, sp, false)
				if !tc.attack && !tc.stamina && version != initialVersion {
					t.Fatal("o fechamento de A regravou uma ficha alterada somente em B")
				}
				if tc.restart {
					f.hub.Stop()
					f.serve(t)
					master = f.connect(t, f.master)
					var full game.MatchFullStatePayload
					readWS(t, master, game.MsgTypeMatchFullState, &full)
					if full.OpenTurn != nil || full.Vitals[f.pc].HP == nil || full.Vitals[f.pc].HP.Current != tc.afterA ||
						len(full.StatusEffects[f.pc]) != 1 || full.StatusEffects[f.pc][0].ID != effects[0] {
						t.Fatalf("retomada: Vida = %+v, efeitos = %+v, turno = %+v", full.Vitals[f.pc].HP, full.StatusEffects[f.pc], full.OpenTurn)
					}
					player = f.connect(t, f.player)
					readWS(t, player, game.MsgTypeMatchFullState, nil)
					b = f.openTreatment(t, master, player, verb, effects, tc.afterB)
				}
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
				f.checkTreatment(t, effects, b, tc.afterB, sp, true)
			})
		}
	}
}

func (f *openingTable) seedTreatments(t *testing.T, count int) []uuid.UUID {
	t.Helper()
	at := time.Now().UTC().Truncate(time.Microsecond)
	var effects []uuid.UUID
	var writes []statuseffect.Write
	for _, kind := range []statuseffect.Kind{statuseffect.KindBleeding, statuseffect.KindBurning}[:count] {
		id := uuid.New()
		effects = append(effects, id)
		writes = append(writes, statuseffect.Write{Effect: statuseffect.Effect{
			ID: id, Kind: kind, CharacterID: f.pc,
			Params: statuseffect.Params{Intensity: 10, Reserve: 5}, AppliedAt: at, UpdatedAt: at,
		}})
	}
	if err := pgstatuseffect.NewRepository(f.pool).Write(t.Context(), writes, nil); err != nil {
		t.Fatal(err)
	}
	return effects
}

func (f *openingTable) checkTreatment(t *testing.T, effects []uuid.UUID, closed game.TurnOpenedPayload, want, wantSP int, treated bool) string {
	t.Helper()
	var hp, sp, turns, active, removed int
	var version string
	var paused, sameWrite bool
	// O xmin da ficha e o do turno identificam a transação que gravou as duas linhas.
	err := f.pool.QueryRow(t.Context(), `
        SELECT s.health_curr_pts, s.stamina_curr_pts, s.xmin::text, s.xmin=t.xmin,
               (SELECT story_at IS NOT NULL AND running_since IS NULL FROM match_clocks),
               (SELECT count(*) FROM turns),
               (SELECT count(*) FROM character_status_effects WHERE uuid=ANY($3)),
               (SELECT count(*) FROM status_effect_events
                WHERE effect_uuid=ANY($3) AND change='removed' AND turn_uuid=t.uuid AND action_uuid=$4)
        FROM character_sheets s, turns t WHERE s.uuid=$1 AND t.uuid=$2`,
		f.pc, closed.TurnID, effects, closed.ActionID).Scan(&hp, &sp, &version, &sameWrite, &paused, &turns, &active, &removed)
	if err != nil {
		t.Fatal(err)
	}
	changed := want != 30 || wantSP != 8
	if hp != want || sp != wantSP || !paused || sameWrite != changed {
		t.Errorf("Vida/Stamina no banco = %d/%d, esperava %d/%d, gravada com o turno = %v, relógio parado = %v", hp, sp, want, wantSP, sameWrite, paused)
	}
	if treated {
		if turns != 2 || active != 0 || removed != len(effects) {
			t.Errorf("B fechado: turnos = %d, efeitos = %d, remoções de B = %d", turns, active, removed)
		}
	} else if turns != 1 || active != len(effects) || removed != 0 {
		t.Errorf("B aberto: turnos = %d, efeitos = %d, remoções de A = %d", turns, active, removed)
	}
	return version
}

func (f *openingTable) openFirstTurn(t *testing.T, master *websocket.Conn, attack bool) game.TurnOpenedPayload {
	t.Helper()
	a := game.ActionPayload{ActorID: f.npc}
	if attack {
		sword := "Sword"
		a.TargetID = []uuid.UUID{f.pc}
		a.Speed = &game.ActionSpeedPayload{RollCheck: &game.RollCheckPayload{SkillName: "Legerity"}}
		a.Attack = &game.AttackPayload{Weapon: &sword, Hit: game.RollCheckPayload{SkillName: "Accuracy"}, Damage: game.RollCheckPayload{SkillName: "Force"}}
	} else {
		a.Tests = []game.ChainTestPayload{{Subject: game.SkillTestSubjectPayload{Skill: "Force"}}}
	}
	command(t, master, "enqueue_action", a)
	readWS(t, master, game.MsgTypeActionEnqueued, nil)
	command(t, master, "open_next_action", struct{}{})
	var opened game.TurnOpenedPayload
	readWS(t, master, game.MsgTypeTurnOpened, &opened)
	if !attack {
		return opened
	}
	var res game.ResolutionUpdatedPayload
	readWS(t, master, game.MsgTypeResolutionUpdate, &res)
	if len(res.Targets) != 1 || res.Targets[0].DodgeTotal == nil || res.Action.Total == nil {
		t.Fatalf("golpe em A sem acerto e esquiva: %+v", res)
	}
	cond := []game.ConditionEditPayload{{Field: "hit", Modifier: *res.Targets[0].DodgeTotal + 1 - *res.Action.Total}}
	command(t, master, "edit_action", game.EditActionPayload{Conditions: cond})
	readWS(t, master, game.MsgTypeResolutionUpdate, &res)
	cond = append(cond, game.ConditionEditPayload{Field: "damage", Modifier: 4 - res.Targets[0].ProjectedDamage})
	command(t, master, "edit_action", game.EditActionPayload{Conditions: cond})
	readWS(t, master, game.MsgTypeResolutionUpdate, &res)
	if res.Targets[0].ProjectedDamage != 4 {
		t.Fatalf("dano em A = %+v", res.Targets)
	}
	return opened
}

func (f *openingTable) openTreatment(t *testing.T, master, player *websocket.Conn, verb string, effects []uuid.UUID, want int) game.TurnOpenedPayload {
	t.Helper()
	id := f.startTreatment(t, master, player, verb, effects)
	return f.readTreatment(t, master, id, want)
}

func (f *openingTable) startTreatment(t *testing.T, master, player *websocket.Conn, verb string, effects []uuid.UUID) uuid.UUID {
	t.Helper()
	a := game.ActionPayload{ActorID: f.pc}
	for _, id := range effects {
		a.Tests = append(a.Tests, game.ChainTestPayload{Subject: game.SkillTestSubjectPayload{Skill: "Force"}, Against: &id})
	}
	command(t, player, "enqueue_action", a)
	var queued game.ActionEnqueuedPayload
	readWS(t, player, game.MsgTypeActionEnqueued, &queued)
	var m struct {
		ActionID uuid.UUID
		Chain    struct{ Tests []skilltestwire.MasterCheck }
	}
	for m.ActionID != queued.ActionID {
		readWS(t, master, game.MsgTypeActionChainUpdated, &m)
	}
	for i := range effects {
		if len(m.Chain.Tests) != len(effects) || m.Chain.Tests[i].Outcome == nil {
			t.Fatalf("corrente de tratamento incompleta: %+v", m.Chain.Tests)
		}
		check := m.Chain.Tests[i]
		mod := 15 - check.Outcome.Total
		command(t, master, "edit_chain_test", game.EditChainTestPayload{TestID: check.ID, Modifier: &mod})
		readWS(t, master, game.MsgTypeActionChainUpdated, &m)
		if m.ActionID != queued.ActionID || len(m.Chain.Tests) != len(effects) ||
			m.Chain.Tests[i].Outcome == nil || m.Chain.Tests[i].Outcome.Total != 15 {
			t.Fatalf("tratamento = %+v", m.Chain.Tests)
		}
	}
	if verb == "pull_action" {
		command(t, master, verb, game.PullActionPayload{ActionID: queued.ActionID})
	} else {
		command(t, master, verb, struct{}{})
	}
	return queued.ActionID
}

func (f *openingTable) readTreatment(t *testing.T, master *websocket.Conn, id uuid.UUID, want int) game.TurnOpenedPayload {
	t.Helper()
	var opened game.TurnOpenedPayload
	readWS(t, master, game.MsgTypeTurnOpened, &opened)
	var hp game.CharacterHpChangedPayload
	readWS(t, master, game.MsgTypeCharacterHpChanged, &hp)
	if opened.ActionID != id || hp.CharacterID != f.pc || hp.HP != want || hp.HPChange != -1 {
		t.Fatalf("B aberto = %v, Vida = %+v, esperava %d", opened.ActionID, hp, want)
	}
	return opened
}

// O relógio cobra o NPC quando a corrente de B já tratou o jogador.
// O primeiro commit deve recuperar a Stamina sem antecipar o desconto de B.
func TestClockRecoversStaminaBeforeTurnClose(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, verb := range []string{"open_next_action", "pull_action"} {
		for _, path := range []string{"close", "restart"} {
			t.Run(verb+"/"+path, func(t *testing.T) {
				now := time.Now().UTC().Truncate(time.Microsecond)
				var elapsed atomic.Int64
				var ready <-chan struct{}
				var resume func()
				f := newOpeningTable(t, pool, false, func(d *game.RoomDeps) {
					d.Now = func() time.Time { return now.Add(time.Duration(elapsed.Load())) }
					ready, resume = d.PauseFirstTurnWrite()
				})
				defer resume()
				f.prepareBars(t)
				effects := f.seedTreatments(t, 1)
				if _, err := pool.Exec(t.Context(), `UPDATE character_sheets SET stamina_curr_pts=110 WHERE uuid=$1`, f.pc); err != nil {
					t.Fatal(err)
				}
				master, player := f.lobby(t, f.master), f.lobby(t, f.player)
				command(t, master, "start_match", struct{}{})
				readWS(t, master, game.MsgTypeMatchStarted, nil)
				command(t, master, "play_clock", struct{}{})
				readWS(t, master, game.MsgTypeClockChanged, nil)
				f.failStaminaAdjustment(t, master)
				f.openFirstTurn(t, master, false)
				id := f.startTreatment(t, master, player, verb, effects)
				select {
				case <-ready:
				case <-time.After(5 * time.Second):
					t.Fatal("A não chegou à gravação")
				}
				room, ok := f.hub.GetRoom(f.match)
				if !ok {
					t.Fatal("sala ausente")
				}
				elapsed.Store(int64(time.Second))
				room.ChargeRealTimeForTest()
				f.checkStaminaRecovery(t, effects[0], 0)
				resume()
				b := f.readTreatment(t, master, id, 29)
				f.checkStaminaRecovery(t, effects[0], 1)
				command(t, master, "pause_clock", struct{}{})
				readWS(t, master, game.MsgTypeClockChanged, nil)
				if path == "restart" {
					master = f.restart(t)
					player = f.connect(t, f.player)
					readWS(t, player, game.MsgTypeMatchFullState, nil)
					b = f.openTreatment(t, master, player, verb, effects, 29)
				}
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
				f.checkTreatment(t, effects, b, 29, 109, true)
			})
		}
	}
}

func (f *openingTable) checkStaminaRecovery(t *testing.T, effect uuid.UUID, closed int) {
	t.Helper()
	var hp, sp, npc, turns, ticks int
	var active bool
	err := f.pool.QueryRow(t.Context(), `SELECT health_curr_pts,stamina_curr_pts,
      (SELECT health_curr_pts FROM character_sheets WHERE uuid=$2),
      (SELECT count(*) FROM turns),(SELECT count(*) FROM status_ticks),
      EXISTS (SELECT FROM character_status_effects WHERE uuid=$3)
      FROM character_sheets WHERE uuid=$1`, f.pc, f.npc, effect).Scan(&hp, &sp, &npc, &turns, &ticks, &active)
	if err != nil || hp != 30 || sp != 109 || npc != 19 || turns != closed || ticks != 1 || !active {
		t.Fatalf("Vida/Stamina %d/%d, NPC %d, turnos %d, cobranças %d, Sangrando %t, erro %v", hp, sp, npc, turns, ticks, active, err)
	}
}

func (f *openingTable) failStaminaAdjustment(t *testing.T, master *websocket.Conn) {
	t.Helper()
	unblock := f.rejectWrite(t, `ALTER TABLE character_sheets ADD CONSTRAINT hold_stamina CHECK (stamina_curr_pts<>109)`,
		`ALTER TABLE character_sheets DROP CONSTRAINT hold_stamina`)
	command(t, master, "adjust_status_bar", map[string]any{
		"characterId": f.pc, "resource": "sp", "operation": "subtract", "value": 1, "expectedCurrent": 110,
	})
	readWS(t, master, game.MsgTypeCharacterVitalsUpdated, nil)
	unblock()
	var sp int
	if err := f.pool.QueryRow(t.Context(), `SELECT stamina_curr_pts FROM character_sheets WHERE uuid=$1`, f.pc).Scan(&sp); err != nil || sp != 110 {
		t.Fatalf("Stamina antes da recuperação = %d, erro %v", sp, err)
	}
}

// A já feriu o jogador e B já tratou Sangrando quando o banco recusa A.
// Ao cobrar o NPC, o relógio recupera os 4 pontos de dano de A. Se cobrar
// a própria ficha, grava a Vida atual dela, como em qualquer cobrança.
func TestFailedAttackRecoveryWithTreatment(t *testing.T) {
	pool := pgtest.SetupTestDB(t)
	t.Cleanup(pool.Close)
	for _, verb := range []string{"open_next_action", "pull_action"} {
		for _, path := range []string{"other sheet", "same sheet"} {
			t.Run(verb+"/"+path, func(t *testing.T) {
				f := newOpeningTable(t, pool, false)
				target, chargedHP, afterCharge, afterB := f.npc, 19, 26, 25
				var effects []uuid.UUID
				if path == "same sheet" {
					if _, err := pool.Exec(t.Context(), `UPDATE character_sheets SET health_curr_pts=30 WHERE uuid=$1`, f.pc); err != nil {
						t.Fatal(err)
					}
					// A corrente remove Sangrando. Queimando cobra a mesma ficha.
					effects = f.seedTreatments(t, 2)[:1]
					target, chargedHP, afterCharge, afterB = f.pc, 24, 24, 24
				} else {
					f.prepareBars(t)
					effects = f.seedTreatments(t, 1)
				}
				master, player := f.lobby(t, f.master), f.lobby(t, f.player)
				command(t, master, "start_match", struct{}{})
				readWS(t, master, game.MsgTypeMatchStarted, nil)
				f.openFirstTurn(t, master, true)
				unblock := f.rejectWrite(t, `ALTER TABLE turns ADD CONSTRAINT hold_attack CHECK (false)`,
					`ALTER TABLE turns DROP CONSTRAINT hold_attack`)
				b := f.openTreatment(t, master, player, verb, effects, 25)
				unblock()
				check := func(wantHP, wantTurns int) {
					t.Helper()
					var hp, turns, removed int
					var active bool
					err := pool.QueryRow(t.Context(), `SELECT health_curr_pts,(SELECT count(*) FROM turns),
						EXISTS (SELECT FROM character_status_effects WHERE uuid=$2),
						(SELECT count(*) FROM status_effect_events WHERE effect_uuid=$2 AND change='removed' AND turn_uuid=$3)
						FROM character_sheets WHERE uuid=$1`, f.pc, effects[0], b.TurnID).Scan(&hp, &turns, &active, &removed)
					if err != nil || hp != wantHP || turns != wantTurns || active != (wantTurns == 0) || removed != wantTurns {
						t.Fatalf("Vida %d, turnos %d, Sangrando %t, remoções em B %d, esperava Vida %d e %d turno(s), erro %v", hp, turns, active, removed, wantHP, wantTurns, err)
					}
				}
				check(30, 0)
				f.advanceAndCharge(t, master, "adjust_clock", target, chargedHP)
				check(afterCharge, 0)
				command(t, master, "close_turn", game.CloseTurnPayload{Confirm: true})
				readWS(t, master, game.MsgTypeTurnClosed, nil)
				check(afterB, 1)
			})
		}
	}
}
