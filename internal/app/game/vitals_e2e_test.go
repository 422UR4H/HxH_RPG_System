package game_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/experience"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/character_sheet/status"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/matchboard"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

func awaitVitals(t *testing.T, c *collector, n int) game.CharacterVitalsUpdatedPayload {
	t.Helper()
	if !awaitCount(c, game.MsgTypeCharacterVitalsUpdated, n, 2*time.Second) {
		t.Fatalf("missing vitals update %d", n)
	}
	var p game.CharacterVitalsUpdatedPayload
	for _, msg := range c.snapshotMessages() {
		if msg.Type != game.MsgTypeCharacterVitalsUpdated {
			continue
		}
		n--
		if n == 0 {
			if err := json.Unmarshal(msg.Payload, &p); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
	t.Fatal("missing vitals")
	return p
}

func TestAdjustStatusBar_ProjectionAndRefusals(t *testing.T) {
	store := &fakeStatusEffectStore{}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	// Mesmo com uma reserva gravada, a ficha ainda não liberou o Nen da Consciência.
	f.victim.GetAllStatusBar()[enum.Aura].(*status.AuraPoints).Bar = status.ReconstructBar(0, 27, 40)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	all, _ := fullStateFrom(t, "master", mc)
	owner, _ := fullStateFrom(t, "owner", pc)
	other, _ := fullStateFrom(t, "other", bc)
	if len(all.Vitals) != 4 || all.Vitals[f.npcID].HP == nil || len(owner.Vitals) != 2 || owner.Vitals[f.attackerID].SP == nil || len(other.Vitals) != 1 || other.Vitals[f.bystanderID].SP == nil {
		t.Fatalf("master=%v owner=%v third=%v", all.Vitals, owner.Vitals, other.Vitals)
	}
	for _, state := range []map[uuid.UUID]game.CharacterVitals{all.Vitals, owner.Vitals, other.Vitals} {
		for id, bars := range state {
			if bars.Aura != nil {
				t.Errorf("locked aura for %s on connect: %+v", id, bars.Aura)
			}
		}
	}
	hp := owner.Vitals[f.victimID].HP
	if hp == nil || hp.Min >= 0 || hp.Current != f.victimHP(t) {
		t.Fatalf("owner hp=%v", hp)
	}
	payload := map[string]any{"characterId": f.victimID, "resource": "hp", "operation": "set", "value": hp.Min, "expectedCurrent": hp.Current, "requestId": "req-1"}
	sendWS(t, player, "adjust_status_bar", payload)
	if err := awaitErrorWithCode(t, pc, "forbidden", time.Second); err.SentType != "adjust_status_bar" || err.RequestID != "req-1" {
		t.Fatalf("refusal=%v", err)
	}
	delete(payload, "expectedCurrent")
	sendWS(t, master, "adjust_status_bar", payload)
	awaitErrorWithCode(t, mc, "invalid_payload", time.Second)
	payload["expectedCurrent"] = hp.Current
	payload["value"] = hp.Min - 1
	sendWS(t, master, "adjust_status_bar", payload)
	awaitErrorWithCode(t, mc, "invalid_status_bar", time.Second)
	payload["value"] = hp.Min
	sendWS(t, master, "adjust_status_bar", payload)
	got, own := awaitVitals(t, mc, 1), awaitVitals(t, pc, 1)
	if got.Vitals.Aura != nil || own.Vitals.Aura != nil {
		t.Error("HP update exposed locked aura")
	}
	if got.CharacterID != f.victimID || got.RequestID != "req-1" || own.RequestID != "" || got.Vitals.HP.Current != hp.Min || own.Vitals.HP.Current != hp.Min {
		t.Fatalf("got=%+v owner=%+v", got, own)
	}
	sendWS(t, master, "adjust_status_bar", payload)
	if err := awaitErrorWithCode(t, mc, "stale_status_bar", time.Second); err.RequestID != "req-1" {
		t.Fatalf("stale=%v", err)
	}
	if stale := awaitVitals(t, mc, 2); stale.RequestID != "" || stale.Vitals.HP.Current != hp.Min {
		t.Fatalf("stale update=%+v", stale)
	}
	chatBarrier(t, master, mc, pc, bc)
	if bc.count(game.MsgTypeCharacterVitalsUpdated) != 0 || bc.count(game.MsgTypeCharacterHpChanged) != 0 || pc.count(game.MsgTypeCharacterVitalsUpdated) != 1 || pc.count(game.MsgTypeCharacterHpChanged) != 1 {
		t.Fatal("unexpected projection of vitals or HP delta")
	}
	if writes := store.barWrites(); len(writes) != 1 || len(writes[0]) != 1 || writes[0][0].Health.GetCurrent() != hp.Min || writes[0][0].Aura.GetCurrent() != 27 {
		t.Fatalf("writes=%v", writes)
	}
}

func TestAdjustStatusBar_RetryAndTurnClose(t *testing.T) {
	store := &fakeStatusEffectStore{fail: errors.New("offline")}
	f := newCombatFixture(t, withBystander, withNPCTarget, withStatusEffectStore(store))
	// Libera o Nen da Consciência e começa com a Aura esgotada.
	conscience := f.victim.GetSpiritualAttributes()[enum.Conscience]
	if err := f.victim.IncreaseExpForSkill(experience.NewUpgradeCascade(conscience.GetNextLvlBaseExp()), enum.Coa); err != nil {
		t.Fatal(err)
	}
	bars := f.victim.GetAllStatusBar()
	bars[enum.Stamina].(*status.StaminaPoints).Bar = status.ReconstructBar(0, 15, 20)
	bars[enum.Aura].(*status.AuraPoints).Bar = status.ReconstructBar(0, 0, 40)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	sendWS(t, master, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "sp", "operation": "set", "value": 0, "expectedCurrent": 15})
	if v := awaitVitals(t, pc, 1); v.Vitals.SP.Current != 0 || v.Vitals.Aura == nil || v.Vitals.Aura.Current != 0 || v.Vitals.Aura.Max != 40 {
		t.Fatalf("wrong stamina update %+v", v)
	}
	if _, attempts := store.snapshot(); attempts != 1 || len(store.barWrites()) != 0 {
		t.Fatal("expected one failed attempt")
	}
	store.setFail(nil)
	applyProneAndWait(t, master, mc, f.bystanderID)
	if writes := store.barWrites(); len(writes) != 1 || len(writes[0]) != 1 || writes[0][0].Stamina.GetCurrent() != 0 {
		t.Fatalf("retry=%v", writes)
	}
	turnID := f.openAttackTurn(t, master, player, mc)
	sendWS(t, master, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "aura", "operation": "add", "value": 30, "expectedCurrent": 0})
	if v := awaitVitals(t, mc, 2); v.Vitals.Aura.Current != 30 || v.Vitals.SP.Current != 0 || len(store.barWrites()) != 1 {
		t.Fatalf("open turn=%+v", v)
	}
	full := reconnectMatchFullState(t, f, player, f.playerUUID)
	if full.Vitals[f.victimID].Aura.Current != 30 || full.Vitals[f.victimID].SP.Current != 0 {
		t.Fatalf("reconnect=%v", full.Vitals)
	}
	closeTurnAndWait(t, master, mc)
	f.awaitPersistedTurn(t, turnID)
	closes := f.roundRepo.closeData()
	for _, b := range closes[len(closes)-1].StatusBars {
		if b.CharacterID == f.victimID && b.Stamina.GetCurrent() == 0 && b.Aura.GetCurrent() == 30 {
			return
		}
	}
	t.Fatal("turn close omitted live SP or Aura")
}

func TestStatusEffects_OnlyYouOnSomeoneElse(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	sendApplyStatus(t, master, map[string]any{"characterIds": []uuid.UUID{f.victimID}, "kind": "poisoned", "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.bystanderUUID}}})
	awaitStatusCount(t, "chosen", bc, 1)
	effect := lastStatusUpdate(t, bc).StatusEffects[0]
	if !effect.OnlyYou || effect.Visibility != nil || effect.Public != nil {
		t.Fatalf("exclusive projection=%+v", effect)
	}
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "owner", pc, 0)
	full := reconnectMatchFullState(t, f, blind, f.bystanderUUID)
	if !full.StatusEffects[f.victimID][0].OnlyYou {
		t.Fatal("missing hint on reconnect")
	}
}

func TestAdjustStatusBar_RefreshDeathPreview(t *testing.T) {
	f := newStatusFixture(t)
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	full, _ := fullStateFrom(t, "master", mc)
	hp := full.Vitals[f.victimID].HP
	f.openAttackTurn(t, master, player, mc)
	if !mc.await(game.MsgTypeResolutionUpdate, 2*time.Second) {
		t.Fatal("no initial preview")
	}
	before := lastResolutionUpdated(t, mc).Targets[0]
	if before.Dies || before.ProjectedDamage <= 0 {
		t.Fatalf("expected a non-lethal attack, got %+v", before)
	}
	sendWS(t, master, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "hp", "operation": "set", "value": hp.Min, "expectedCurrent": hp.Current})
	awaitVitals(t, mc, 1)
	after := lastResolutionUpdated(t, mc).Targets[0]
	if !after.Dies || after.ProjectedDamage != before.ProjectedDamage {
		t.Fatalf("expected lethal preview without reroll, got %+v", after)
	}
	chatBarrier(t, master, mc, pc, bc)
	assertStatusCount(t, "master", mc, 0)
	assertStatusCount(t, "owner", pc, 0)
	closeTurnAndWait(t, master, mc)
	awaitDead(t, "master", mc, f.victimID)
}

// Uma rolagem do jogador já copiou as barras e está no banco quando o mestre
// ajusta a mesma ficha. O fim da primeira gravação não pode apagar a segunda.
func TestAdjustStatusBar_DuringSkillTestWrite(t *testing.T) {
	writing := make(chan int, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	skills := &fakeSkillTestStore{beforeBarWrite: func(bars []appmatch.SheetStatusBars) {
		writing <- bars[0].Health.GetCurrent()
		<-release
	}}
	store := &fakeStatusEffectStore{}
	f := newSkillTestFixture(t, skills, store)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	defer unblock()

	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{"damage": map[string]any{"value": 2, "defendable": false}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	var damaged int
	select {
	case damaged = <-writing:
	case <-time.After(2 * time.Second):
		t.Fatal("the player's roll never reached the database")
	}
	sendWS(t, master, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "hp", "operation": "add", "value": 1, "expectedCurrent": damaged})
	for deadline := time.Now().Add(2 * time.Second); ; {
		var hp int
		f.inRoomLock(t, func() { hp = f.victimHP(t) })
		if hp == damaged+1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the adjustment did not run while the skill test write was pending")
		}
		time.Sleep(time.Millisecond)
	}
	unblock()
	awaitVitals(t, mc, 1)
	assertCurrentHP(t, mc, damaged+1)
	assertCurrentHP(t, pc, damaged+1)
	if writes := store.barWrites(); len(writes) != 1 || len(writes[0]) != 1 || writes[0][0].Health.GetCurrent() != damaged+1 {
		t.Fatalf("adjustment lost after concurrent damage, writes=%v", writes)
	}
}

func TestAdjustStatusBar_SkillDamageDuringAdjustmentWrite(t *testing.T) {
	writing := make(chan struct{})
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	store := &fakeStatusEffectStore{beforeBarWrite: func() { close(writing); <-release }}
	skills := &fakeSkillTestStore{}
	f := newSkillTestFixture(t, skills, store)
	master, player, blind, mc, pc, _ := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	defer unblock()

	req := skillRequest(999, f.victimID)
	req["failure"] = map[string]any{"damage": map[string]any{"value": 2, "defendable": false}}
	sendRequestSkillTest(t, master, req)
	awaitSkillTestCount(t, "owner", pc, 1)
	hp := f.victimHP(t)
	sendWS(t, master, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "hp", "operation": "subtract", "value": 1, "expectedCurrent": hp, "requestId": "adjust"})
	select {
	case <-writing:
	case <-time.After(2 * time.Second):
		t.Fatal("the adjustment never reached the database")
	}
	sendRollSkillTest(t, player, lastSkillTestUpdate(t, "owner", pc).Batch.Tests[0].ID)
	final := hp - 3
	for deadline := time.Now().Add(2 * time.Second); ; {
		var live int
		f.inRoomLock(t, func() { live = f.victimHP(t) })
		if live == final {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("skill test damage pending: HP=%d want %d", live, final)
		}
		time.Sleep(time.Millisecond)
	}
	unblock()
	for _, c := range []*collector{mc, pc} {
		if got := awaitVitals(t, c, 1); got.Vitals.HP.Current != final || c == mc && got.RequestID != "adjust" {
			t.Fatalf("obsolete confirmation: %+v, want HP=%d", got.Vitals.HP, final)
		}
	}
	awaitSkillTestCount(t, "master", mc, 2)
	assertCurrentHP(t, mc, final)
	assertCurrentHP(t, pc, final)
	calls := skills.snapshot()
	if len(calls) != 2 || len(calls[1].bars) != 1 || calls[1].bars[0].Health.GetCurrent() != final {
		t.Fatalf("lost concurrent damage, calls=%v", calls)
	}
}

// Os dois pedidos se sobrepuseram antes de qualquer envio. As mensagens
// de Vida, assim como a confirmação do ajuste, precisam refletir o resultado atual.
func assertCurrentHP(t *testing.T, c *collector, want int) {
	t.Helper()
	if !c.await(game.MsgTypeCharacterHpChanged, 2*time.Second) {
		t.Fatal("missing HP update")
	}
	for _, change := range collectedHpChanges(t, c) {
		if change.HP != want {
			t.Fatalf("obsolete HP=%d, want %d", change.HP, want)
		}
	}
}

func TestSetVitalViewersRefusesInvalidSelection(t *testing.T) {
	f := newStatusFixture(t)
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	sendWS(t, owner, "set_vital_viewers", map[string]any{"allPcs": true})
	awaitErrorWithCode(t, oc, "forbidden", time.Second)
	for i, p := range []map[string]any{
		{"allPcs": true, "characterId": f.victimID},
		{"allPcs": true, "characterId": uuid.Nil},
		{"allPcs": true, "visibility": nil},
		{"allPcs": nil, "characterId": f.npcID, "visibility": map[string]any{"mode": "public"}},
		{"allPcs": true, "allNpcs": true},
		{"characterId": f.npcID, "visibility": map[string]any{"mode": "all"}},
		{"characterId": f.npcID, "visibility": map[string]any{"mode": "public", "playerIds": []uuid.UUID{f.playerUUID}}},
		{"characterId": uuid.New(), "visibility": map[string]any{"mode": "public"}},
		{"characterId": f.npcID, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.bystanderUUID, uuid.New()}}},
		{"characterId": f.npcID, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.masterUUID}}},
	} {
		sendWS(t, m, "set_vital_viewers", p)
		if !awaitCount(mc, game.MsgTypeError, i+1, time.Second) || lastError(t, mc).Code != "invalid_payload" {
			t.Fatalf("selection %v was not rejected: %v", p, errorCodes(t, mc))
		}
	}
	chatBarrier(t, m, mc, oc, tc)
	if mc.count("vital_viewers_updated") != 0 || oc.count(game.MsgTypeCharacterVitalsUpdated)+tc.count(game.MsgTypeCharacterVitalsUpdated) != 0 {
		t.Fatal("part of a refused selection was applied")
	}
}

func TestSharedVitalsShortcutAndIndividualNPC(t *testing.T) {
	f := newStatusFixture(t)
	second := uuid.New()
	if err := f.session.AddNPC(second, newSturdyCombatSheet(t), f.masterUUID); err != nil {
		t.Fatal(err)
	}
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	sendWS(t, m, "set_vital_viewers", map[string]any{"allPcs": true})
	sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": f.npcID, "visibility": map[string]any{"mode": "players", "playerIds": []uuid.UUID{f.bystanderUUID}}})
	chatBarrier(t, m, mc, oc, tc)
	if mc.count("vital_viewers_updated") != 2 || oc.count("vital_viewers_updated")+tc.count("vital_viewers_updated") != 0 || oc.count(game.MsgTypeCharacterVitalsUpdated) != 1 || tc.count(game.MsgTypeCharacterVitalsUpdated) != 3 {
		t.Fatalf("master=%v owner=%v third=%v", messageTypes(mc.snapshotMessages()), messageTypes(oc.snapshotMessages()), messageTypes(tc.snapshotMessages()))
	}
	if v := awaitVitals(t, tc, 3); v.CharacterID != f.npcID || v.Vitals.HP == nil || v.Vitals.SP == nil {
		t.Fatalf("NPC grant=%+v", v)
	}
	if v := awaitVitals(t, oc, 1); v.CharacterID != f.bystanderID {
		t.Fatalf("wrong sheet %v", v)
	}
	f.openAttackTurn(t, m, owner, mc)
	closeTurnAndWait(t, m, mc)
	chatBarrier(t, m, mc, oc, tc)
	if hp := hpChangesFor(t, tc, f.victimID); len(hp) != 1 || hp[0].HPChange >= 0 {
		t.Fatalf("missing damage: %+v", hp)
	}
	full := reconnectMatchFullState(t, f, other, f.bystanderUUID)
	if len(full.Vitals) != 4 || full.Vitals[second].HP != nil || full.Vitals[f.npcID].HP == nil || full.Vitals[f.victimID].HP.Current != f.victimHP(t) {
		t.Fatalf("wrong reconnect projection: %v", full.Vitals)
	}
	if rawMatchFullState(t, oc)["vitalViewers"] != nil || rawMatchFullState(t, mc)["vitalViewers"] == nil {
		t.Fatal("the selection belongs to the master alone")
	}
}

func TestSharedVitalsAuraAndNegativeHealth(t *testing.T) {
	f := newStatusFixture(t)
	conscience := f.victim.GetSpiritualAttributes()[enum.Conscience]
	if err := f.victim.IncreaseExpForSkill(experience.NewUpgradeCascade(conscience.GetNextLvlBaseExp()), enum.Coa); err != nil {
		t.Fatal(err)
	}
	bars := f.victim.GetAllStatusBar()
	bars[enum.Aura].(*status.AuraPoints).Bar = status.ReconstructBar(0, 0, 40)
	bars[enum.Stamina].(*status.StaminaPoints).Bar = status.ReconstructBar(0, 15, 25)
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": f.victimID, "visibility": map[string]any{"mode": "public"}})
	if v := awaitVitals(t, tc, 1); v.Vitals.Aura == nil || v.Vitals.Aura.Current != 0 || v.Vitals.SP != nil {
		t.Fatalf("stack=%+v", v)
	}
	adjust := func(resource string, from, to int) {
		sendWS(t, m, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": resource, "operation": "set", "value": to, "expectedCurrent": from, "requestId": "private"})
		chatBarrier(t, m, mc, oc, tc)
	}
	adjust("sp", 15, 0)
	if tc.count(game.MsgTypeCharacterVitalsUpdated) != 1 || awaitVitals(t, oc, 1).Vitals.SP.Current != 0 || awaitVitals(t, mc, 1).Vitals.SP.Current != 0 {
		t.Fatal("hidden SP update was leaked, or lost by master or owner")
	}
	assertVitalDelta(t, oc, "sp", -15)
	adjust("aura", 0, 5)
	assertVitalDelta(t, tc, "aura", 5)
	if v := awaitVitals(t, tc, 2); v.RequestID != "" || v.Vitals.SP != nil || v.Vitals.Aura.Current != 5 {
		t.Fatalf("aura update=%+v", v)
	}
	hp := f.victimHP(t)
	adjust("hp", hp, -1)
	if v := awaitVitals(t, tc, 3); v.RequestID != "" || v.Vitals.HP.Current != -1 || v.Vitals.SP != nil {
		t.Fatalf("negative HP update=%+v", v)
	}
	if h := hpChangesFor(t, tc, f.victimID); len(h) != 1 || h[0].HPChange != -1-hp || h[0].HP != -1 {
		t.Fatalf("delta=%v", h)
	}
	full := reconnectMatchFullState(t, f, other, f.bystanderUUID)
	if v := full.Vitals[f.victimID]; v.Aura == nil || v.SP != nil || v.HP.Current != -1 {
		t.Fatalf("reconnect stack=%v", v)
	}
}

func TestSharedVitalsRespectSightAndRevokeOutsideIt(t *testing.T) {
	f := newStatusFixture(t)
	f.seedStatusBoard(t, statusNPCBehindWall, moveBoardWall)
	m, owner, other, mc, oc, tc := f.connectTable(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	grant := func(mode string) {
		sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": f.npcID, "visibility": map[string]any{"mode": mode}})
		chatBarrier(t, m, mc, oc, tc)
	}
	move := func(at [2]int) {
		sendMasterMove(t, m, f.npcID, [3]int{at[0], at[1], 0})
		chatBarrier(t, m, mc, oc, tc)
	}
	grant("public")
	if tc.count(game.MsgTypeCharacterVitalsUpdated)+tc.count(game.MsgTypeNPCCards) != 0 {
		t.Fatal("unseen NPC was revealed")
	}
	move(statusNPCInSight)
	hp := awaitVitals(t, tc, 1).Vitals.HP.Current
	move(statusNPCBehindWall)
	sendWS(t, m, "adjust_status_bar", map[string]any{"characterId": f.npcID, "resource": "hp", "operation": "set", "value": 0, "expectedCurrent": hp})
	chatBarrier(t, m, mc, oc, tc)
	if tc.count(game.MsgTypeCharacterVitalsUpdated) != 1 || tc.count(game.MsgTypeCharacterHpChanged) != 0 {
		t.Fatal("lost sight must leave the previous value alone")
	}
	move(statusNPCInSight)
	if v := awaitVitals(t, tc, 2); v.Vitals.HP.Current != 0 {
		t.Fatal("sight did not restore the updated HP")
	}
	move(statusNPCBehindWall)
	grant("owner")
	v := lastOf[struct {
		Revoked bool
		Vitals  game.CharacterVitals
	}](t, tc, game.MsgTypeCharacterVitalsUpdated)
	if !v.Revoked || v.Vitals.HP != nil || v.Vitals.SP != nil {
		t.Fatalf("no out-of-sight removal: %+v", v)
	}
	move(statusNPCInSight)
	if tc.count(game.MsgTypeCharacterVitalsUpdated) != 3 {
		t.Fatal("revoked stack returned on sight")
	}
}

func TestSharedVitalsRequireSightAfterBoardLoadFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		npcAt   [2]int
		visible bool
	}{
		{"behind wall", statusNPCBehindWall, false},
		{"in sight", statusNPCInSight, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Falha na retomada do mestre e na tentativa do primeiro jogador.
			loader := &flakyBoardLoader{outcomes: []bool{true, true}}
			f := newStatusFixture(t, withRoomDeps(func(d *game.RoomDeps) { d.LoadBoardUC = loader }))
			f.seedStatusBoard(t, tc.npcAt, moveBoardWall)
			var err error
			loader.board, err = f.boards.Load(t.Context(), f.matchUUID)
			if err != nil {
				t.Fatal(err)
			}
			f.session.LoadVitalViewers(matchsession.VitalViewers{Characters: map[uuid.UUID]matchsession.VitalGrant{
				f.npcID: {Audience: statuseffect.Audience{Everyone: true}},
			}})
			master, player := f.connect(t)
			defer master.Close() //nolint:errcheck
			defer player.Close() //nolint:errcheck
			mc, pc := collectFrom(master), collectFrom(player)
			all, _ := fullStateFrom(t, "master", mc)
			own, _ := fullStateFrom(t, "player", pc)
			if countBoardUnavailable(t, pc.snapshotMessages()) != 1 || all.Vitals[f.npcID].HP == nil || own.Vitals[f.victimID].HP == nil {
				t.Fatal("master and owner must retain their bars while the board is unavailable")
			}
			if _, ok := own.Vitals[f.npcID]; ok {
				t.Error("shared NPC bars leaked before the board was available")
			}
			sendWS(t, master, "adjust_status_bar", map[string]any{
				"characterId": f.npcID, "resource": "hp", "operation": "set", "value": 1,
				"expectedCurrent": all.Vitals[f.npcID].HP.Current,
			})
			awaitVitals(t, mc, 1)
			chatBarrier(t, master, mc, pc)
			if pc.count(game.MsgTypeCharacterVitalsUpdated) != 0 || pc.count(game.MsgTypeCharacterHpChanged) != 0 {
				t.Error("shared HP update leaked while the board was unavailable")
			}

			// A entrada de outro jogador recupera o mapa sem reiniciar a interface do primeiro.
			other := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
			defer other.Close() //nolint:errcheck
			fullStateFrom(t, "bystander", collectFrom(other))
			chatBarrier(t, master, mc, pc)
			if pc.count(game.MsgTypeMapFullState) != 1 || pc.count(game.MsgTypeMatchFullState) != 1 {
				t.Fatal("board recovery should only resend the map")
			}
			if !tc.visible {
				if pc.count(game.MsgTypeCharacterVitalsUpdated) != 0 {
					t.Error("NPC behind the wall was revealed after recovery")
				}
				return
			}
			got := awaitVitals(t, pc, 1)
			if got.CharacterID != f.npcID || got.Vitals.HP == nil || got.Vitals.HP.Current != 1 || got.Change != nil || pc.count(game.MsgTypeCharacterHpChanged) != 0 {
				t.Errorf("expected a fresh stack without past changes, got %+v", got)
			}
		})
	}
}

func TestSharedVitalsRevivalAndClock(t *testing.T) {
	f := newClockFixture(t, false, time.Hour, withBystander, withNPCTarget, withStatusEffects)
	f.bleedOn(t, f.victimID, 10)
	dead, _, before := f.npcDead(t)
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	for _, id := range []uuid.UUID{f.victimID, f.npcID} {
		sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": id, "visibility": map[string]any{"mode": "public"}})
	}
	sendWS(t, m, "remove_status_effect", map[string]any{"statusEffectId": dead, "hp": 3})
	sendWS(t, m, "adjust_clock", map[string]any{"deltaSeconds": 1})
	pv := lastOf[game.ClockJumpPreviewPayload](t, mc, game.MsgTypeClockJumpPreview)
	sendWS(t, m, "adjust_clock", map[string]any{"deltaSeconds": 1, "confirmPreview": pv.PreviewID})
	awaitClockChanged(t, tc, 1)
	chatBarrier(t, m, mc, oc, tc)
	if h := hpChangesFor(t, tc, f.victimID); len(h) != 1 || h[0].HPChange != -1 {
		t.Fatalf("clock delta=%+v", h)
	}
	if h := hpChangesFor(t, tc, f.npcID); len(h) != 1 || h[0].HPChange != 3-before {
		t.Fatalf("revival delta=%+v", h)
	}
}

func assertVitalDelta(t *testing.T, c *collector, resource string, delta int) {
	t.Helper()
	v := lastOf[struct {
		Change struct {
			Resource string
			Delta    int
		}
	}](t, c, game.MsgTypeCharacterVitalsUpdated)
	if v.Change.Resource != resource || v.Change.Delta != delta {
		t.Fatalf("change=%+v, want %s %d", v.Change, resource, delta)
	}
}

type failingVitalStore struct{}

func (failingVitalStore) SaveVitalViewers(context.Context, uuid.UUID, matchsession.VitalViewers) error {
	return errors.New("write failed")
}

func TestSharedVitalsWriteFailure(t *testing.T) {
	f := newStatusFixture(t, withRoomDeps(func(d *game.RoomDeps) { d.VitalViewersRepo = failingVitalStore{} }))
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	sendWS(t, m, "set_vital_viewers", map[string]any{"allPcs": true})
	awaitErrorWithCode(t, mc, "game_error", time.Second)
	chatBarrier(t, m, mc, oc, tc)
	full := reconnectMatchFullState(t, f, other, f.bystanderUUID)
	if mc.count("vital_viewers_updated") != 0 || tc.count(game.MsgTypeCharacterVitalsUpdated) != 0 || len(full.Vitals) != 1 {
		t.Fatal("failed grant was published or installed")
	}
}

func TestSharedVitalsSightChangesDuringWrite(t *testing.T) {
	writing, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	store := &fakeStatusEffectStore{beforeBarWrite: func() { close(writing); <-release }}
	f := newStatusFixture(t, withStatusEffectStore(store))
	m, owner, other, mc, oc, tc := f.connectNoBoard(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	defer unblock()
	sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": f.victimID, "visibility": map[string]any{"mode": "public"}})
	hp := awaitVitals(t, tc, 1).Vitals.HP.Current
	sendWS(t, m, "adjust_status_bar", map[string]any{"characterId": f.victimID, "resource": "hp", "operation": "set", "value": 0, "expectedCurrent": hp})
	select {
	case <-writing:
	case <-time.After(2 * time.Second):
		t.Fatal("missing write")
	}
	f.inRoomLock(t, func() {
		f.session.ReplaceStatusEffects(f.victimID, []statuseffect.Effect{{ID: uuid.New(), Kind: statuseffect.KindHidden, CharacterID: f.victimID}})
	})
	unblock()
	chatBarrier(t, m, mc, oc, tc)
	if oc.count(game.MsgTypeCharacterHpChanged) != 1 || tc.count(game.MsgTypeCharacterHpChanged) != 0 || tc.count(game.MsgTypeCharacterVitalsUpdated) != 1 {
		t.Fatal("adjustment used the sight from before the write")
	}
}

func TestSharedVitalsDoNotGateWallHP(t *testing.T) {
	f := newCombatFixture(t, withBystander)
	seedGeomBoard(t, f, squareGeomGrid, []mapentity.Piece{squarePiece("attacker", f.attackerID, 3, 4), squarePiece("other", f.bystanderID, 3, 5)}, []mapentity.WallSegment{reachDoor(false)})
	m, owner, other, mc, oc, tc := f.connectTable(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	sendWS(t, m, "set_vital_viewers", map[string]any{"allPcs": false})
	sendWS(t, m, "enqueue_master_action", map[string]any{"targetIds": []string{reachDoorID}, "interact": map[string]any{"kind": "destroy"}})
	for _, c := range []*collector{mc, oc, tc} {
		if v := awaitWallHp(t, c, reachDoorID, time.Second); !v.Destroyed || v.HP != 0 {
			t.Fatalf("wall HP=%v", v)
		}
	}
}

func TestSharedVitalsReturnOnMapRevisit(t *testing.T) {
	store := &liveMapStore{snapshots: map[uuid.UUID]*matchboard.Board{}}
	f := newStatusFixture(t, withRoomDeps(func(d *game.RoomDeps) { d.MapDestination = store; d.MapWriter = store }))
	store.boards = f.boards
	f.seedStatusBoard(t, statusNPCInSight)
	m, owner, other, mc, oc, tc := f.connectTable(t)
	defer m.Close()     //nolint:errcheck
	defer owner.Close() //nolint:errcheck
	defer other.Close() //nolint:errcheck
	origin := lastOf[game.MapFullStatePayload](t, mc, game.MsgTypeMapFullState).MapUUID
	sendWS(t, m, "set_vital_viewers", map[string]any{"characterId": f.npcID, "visibility": map[string]any{"mode": "public"}})
	hp := awaitVitals(t, tc, 1).Vitals.HP.Current
	sendWS(t, m, "change_map", map[string]any{"mapUuid": uuid.New(), "expectedRevision": 0})
	sendWS(t, m, "adjust_status_bar", map[string]any{"characterId": f.npcID, "resource": "hp", "operation": "set", "value": 1, "expectedCurrent": hp})
	chatBarrier(t, m, mc, oc, tc)
	if tc.count(game.MsgTypeCharacterVitalsUpdated) != 1 || tc.count(game.MsgTypeCharacterHpChanged) != 0 {
		t.Fatal("out-of-sight change leaked on new map")
	}
	sendWS(t, m, "change_map", map[string]any{"mapUuid": origin, "expectedRevision": 1})
	if v := awaitVitals(t, tc, 2); v.CharacterID != f.npcID || v.Vitals.HP.Current != 1 {
		t.Fatalf("wrong stack on return: %+v", v)
	}
	full := reconnectMatchFullState(t, f, m, f.masterUUID)
	if full.VitalViewers == nil || full.VitalViewers.Characters[f.npcID].Mode != "public" {
		t.Fatalf("master lost selection: %+v", full.VitalViewers)
	}
}
