package game_test

import (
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
