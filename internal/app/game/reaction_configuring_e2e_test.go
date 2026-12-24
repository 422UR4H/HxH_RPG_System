package game_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/app/game"
	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/entity/enum"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/skilltest"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// A finta percebida e o card "configurando a reação" (fase 2, Tarefa 9). O alvo é o personagem
// do espectador da mesa (bystanderID): o dono do ator (player) não é o dono do alvo, então "quem
// percebeu" e "quem não percebeu" são conexões diferentes.

// feintPerceivedMsg lê o feint_perceived.
type feintPerceivedMsg struct {
	TurnID   uuid.UUID `json:"turnId"`
	ActionID uuid.UUID `json:"actionId"`
	TargetID uuid.UUID `json:"targetId"`
	Feint    struct {
		SkillName string `json:"skillName"`
	} `json:"feint"`
	Test struct {
		ID      uuid.UUID `json:"id"`
		Subject struct {
			Skill string `json:"skill"`
		} `json:"subject"`
		State  string `json:"state"`
		Total  *int   `json:"total"`
		Passed *bool  `json:"passed"`
	} `json:"test"`
}

func feintPerceived(t *testing.T, c *collector) []feintPerceivedMsg {
	t.Helper()
	var out []feintPerceivedMsg
	for _, m := range c.snapshotMessages() {
		if m.Type != game.MsgTypeFeintPerceived {
			continue
		}
		var p feintPerceivedMsg
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatalf("unmarshal feint_perceived: %v", err)
		}
		out = append(out, p)
	}
	return out
}

// enqueueFeintAtBystander manda um ataque com finta do atacante no personagem do espectador.
func (f *combatFixture) enqueueFeintAtBystander(t *testing.T, player *websocket.Conn, mc *collector) {
	t.Helper()
	enqueueChainAttack(t, player, f.attackerID, f.bystanderID, map[string]any{
		"feint": map[string]any{"skillName": enum.Feint.String()},
	})
	if !awaitCount(mc, game.MsgTypeActionQueued, 1, 2*time.Second) {
		t.Fatalf("master: the feinting action never queued; errors: %v", errorCodes(t, mc))
	}
}

// feintTable abre o turno de uma ação com finta contra o personagem do espectador; passes diz se
// o teste do alvo (Visão passiva contra o total da finta) passa: dados baixos na finta passam,
// dados altos não.
func feintTable(t *testing.T, passes bool) (f *combatFixture, master, player, blind *websocket.Conn, mc, pc, bc *collector) {
	t.Helper()
	f = newSkillTestFixture(t, nil, nil)
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	if passes {
		f.setRollSource(faceSource(1))
	} else {
		f.setRollSource(topFaceSource{})
	}
	master, player, blind, mc, pc, bc = f.connectNoBoard(t)
	f.enqueueFeintAtBystander(t, player, mc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	return
}

func TestTargetWhoPassesSeesFeint(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, true)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	got := feintPerceived(t, bc)
	if len(got) != 1 {
		t.Fatalf("target owner: got %d feint_perceived, want 1; errors: %v", len(got), errorCodes(t, bc))
	}
	p := got[0]
	if p.TargetID != f.bystanderID || p.Feint.SkillName != enum.Feint.String() ||
		p.Test.Subject.Skill != enum.Vision.String() || p.Test.Passed == nil || !*p.Test.Passed {
		t.Fatalf("target owner: feint_perceived = %+v, want the passed Vision test against the feint", p)
	}
	if n := len(feintPerceived(t, pc)) + len(feintPerceived(t, mc)); n != 0 {
		t.Fatalf("the actor's owner and the master got %d feint_perceived, want 0", n)
	}
	// A Visão que passou já está na linha quando o turn_opened é montado: ele leva a finta (o
	// feint_perceived é a mensagem própria, com o teste, para quem já tem o turn_opened).
	if opened := unmarshalTurnOpened(t, bc); opened.Action.Feint == nil {
		t.Fatal("target owner: turn_opened has no feint although the test passed before it was built")
	}
	if third := unmarshalTurnOpened(t, pc); third.Action.Feint == nil {
		t.Fatal("actor owner: turn_opened lost the feint")
	}

	// Reconexão: o openTurn do match_full_state já leva a finta para ele.
	blind.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("target owner: no match_full_state on reconnect")
	}
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &full); err != nil {
		t.Fatal(err)
	}
	if full.OpenTurn == nil || full.OpenTurn.Action.Feint == nil {
		t.Fatalf("target owner: match_full_state.openTurn has no feint after reconnect: %+v", full.OpenTurn)
	}
}

func TestTargetWhoFailsSeesNoFeint(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	for who, c := range map[string]*collector{"target owner": bc, "actor owner": pc, "master": mc} {
		if n := len(feintPerceived(t, c)); n != 0 {
			t.Errorf("%s: got %d feint_perceived, want 0 (the test against the feint failed)", who, n)
		}
	}
	if opened := unmarshalTurnOpened(t, bc); opened.Action.Feint != nil {
		t.Fatalf("target owner: turn_opened carries the feint of a test that failed")
	}
	_ = f
}

func TestConfiguringCardReachesMaster(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	cfg := map[string]any{"actorId": f.bystanderID.String(), "configuring": true}
	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), cfg)
	if !awaitCount(mc, game.MsgTypeReactionConfiguring, 1, 2*time.Second) {
		t.Fatalf("master: no reaction_configuring; target errors: %v", errorCodes(t, bc))
	}
	var p game.ReactionConfiguringPayload
	if err := json.Unmarshal([]byte(payloadOf(t, mc, game.MsgTypeReactionConfiguring)), &p); err != nil {
		t.Fatal(err)
	}
	if p.ActorID != f.bystanderID || !p.Configuring || p.TurnID == uuid.Nil {
		t.Fatalf("master: reaction_configuring = %+v, want the target's card on", p)
	}

	// Repetir true não reenvia.
	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), cfg)
	chatBarrier(t, master, mc, pc, bc)
	if n := mc.count(game.MsgTypeReactionConfiguring); n != 1 {
		t.Fatalf("master: %d reaction_configuring after a repeated true, want 1", n)
	}

	// O mestre que reconecta vê o card no match_full_state; o jogador, não.
	master.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.masterUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("master: no match_full_state on reconnect")
	}
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &full); err != nil {
		t.Fatal(err)
	}
	if full.ConfiguringReactions == nil || len(*full.ConfiguringReactions) != 1 ||
		(*full.ConfiguringReactions)[0].ActorID != f.bystanderID {
		t.Fatalf("master: configuringReactions = %+v, want the target's card", full.ConfiguringReactions)
	}

	// false desliga e avisa o mestre (a conexão nova, do mestre).
	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), map[string]any{"actorId": f.bystanderID.String(), "configuring": false})
	if !awaitCount(lc, game.MsgTypeReactionConfiguring, 1, 2*time.Second) {
		t.Fatal("master: no reaction_configuring false")
	}
	var off game.ReactionConfiguringPayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeReactionConfiguring)), &off); err != nil {
		t.Fatal(err)
	}
	if off.Configuring {
		t.Fatalf("master: reaction_configuring = %+v, want the card off", off)
	}
}

func TestConfiguringCardClearsOnDisconnect(t *testing.T) {
	f, master, player, blind, mc, _, _ := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck

	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), map[string]any{"actorId": f.bystanderID.String(), "configuring": true})
	if !awaitCount(mc, game.MsgTypeReactionConfiguring, 1, 2*time.Second) {
		t.Fatal("master: no reaction_configuring on")
	}
	blind.Close() //nolint:errcheck
	if !awaitCount(mc, game.MsgTypeReactionConfiguring, 2, 2*time.Second) {
		t.Fatal("master: the card never cleared when the target's connection dropped")
	}
	var off game.ReactionConfiguringPayload
	msgs := mc.snapshotMessages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Type == game.MsgTypeReactionConfiguring {
			if err := json.Unmarshal(msgs[i].Payload, &off); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if off.Configuring || off.ActorID != f.bystanderID {
		t.Fatalf("master: reaction_configuring = %+v, want the target's card off", off)
	}
}

func TestConfiguringCardDoesNotBlockClose(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), map[string]any{"actorId": f.bystanderID.String(), "configuring": true})
	if !awaitCount(mc, game.MsgTypeReactionConfiguring, 1, 2*time.Second) {
		t.Fatal("master: no reaction_configuring on")
	}
	sendWS(t, master, string(game.MsgTypeCloseTurn), map[string]any{})
	if !awaitCount(mc, game.MsgTypeTurnClosed, 1, 2*time.Second) {
		t.Fatalf("master: the card held the close; errors: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)
	// O fechamento limpa o card sem mensagem.
	if n := mc.count(game.MsgTypeReactionConfiguring); n != 1 {
		t.Fatalf("master: %d reaction_configuring after the close, want only the opening one", n)
	}
}

func TestConfiguringRefusedForNonTarget(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, false)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck

	// O dono do ator (que também é dono da vítima) não é alvo da ação aberta.
	sendWS(t, player, string(game.MsgTypeConfiguringReaction), map[string]any{"actorId": f.victimID.String(), "configuring": true})
	chatBarrier(t, master, mc, pc, bc)
	if got := errorCodes(t, pc); len(got) != 1 || got[0] != "game_error" {
		t.Fatalf("non-target: errors = %v, want one game_error", got)
	}
	if n := mc.count(game.MsgTypeReactionConfiguring); n != 0 {
		t.Fatalf("master: %d reaction_configuring for a non-target, want 0", n)
	}

	// Sem turno aberto também recusa.
	sendWS(t, master, string(game.MsgTypeCloseTurn), map[string]any{})
	if !awaitCount(mc, game.MsgTypeTurnClosed, 1, 2*time.Second) {
		t.Fatal("master: turn never closed")
	}
	sendWS(t, blind, string(game.MsgTypeConfiguringReaction), map[string]any{"actorId": f.bystanderID.String(), "configuring": true})
	chatBarrier(t, master, mc, pc, bc)
	if got := errorCodes(t, bc); len(got) != 1 || got[0] != "game_error" {
		t.Fatalf("no open turn: errors = %v, want one game_error", got)
	}
}

// TestPerceivedFeintSurvivesAMasterEditOnReconnect: quem viu, viu (T10). Depois de o alvo
// perceber a finta, o mestre muda o teste e ele passa a falhar; a reconexão ainda leva a finta.
func TestPerceivedFeintSurvivesAMasterEditOnReconnect(t *testing.T) {
	f, master, player, blind, mc, pc, bc := feintTable(t, true)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	if len(feintPerceived(t, bc)) != 1 {
		t.Fatalf("target owner: the feint was not perceived; errors: %v", errorCodes(t, bc))
	}
	var feintCheck uuid.UUID
	f.inRoomLock(t, func() {
		for _, ch := range f.session.Chains() {
			for _, ck := range ch.FeintChecks {
				feintCheck = ck.ID
			}
		}
	})
	minus := -100
	f.editChainTest(t, feintCheck, matchsession.ChainTestEdit{Modifier: &minus})
	chatBarrier(t, master, mc, pc, bc)

	blind.Close() //nolint:errcheck
	late := connectWS(t, f.server.URL, f.bystanderUUID, f.matchUUID)
	defer late.Close()   //nolint:errcheck
	readMessage(t, late) // room_state
	lc := collectFrom(late)
	if !lc.await(game.MsgTypeMatchFullState, 2*time.Second) {
		t.Fatal("target owner: no match_full_state on reconnect")
	}
	var full game.MatchFullStatePayload
	if err := json.Unmarshal([]byte(payloadOf(t, lc, game.MsgTypeMatchFullState)), &full); err != nil {
		t.Fatal(err)
	}
	if full.OpenTurn == nil || full.OpenTurn.Action.Feint == nil {
		t.Fatalf("target owner: the feint he saw is gone after a master edit and a reconnect: %+v", full.OpenTurn)
	}
}

// O dono do alvo que passou no teste contra a finta o lê no histórico: o leitor é dado com o
// instante do teste (ResolvedAt), não com o de depois, mesmo com um relógio que anda a cada
// leitura (sessão e sala leem instantes diferentes, como em produção).
func TestFeintReaderSeesTheTestInHistory(t *testing.T) {
	f := newCombatFixture(t, withBystander, withNPCTarget, withRoomDeps(func(d *game.RoomDeps) {
		d.StatusEffectsUC = appmatch.NewStatusEffectsUC()
		d.SkillTestsUC = appmatch.NewSkillTestsUC()
		d.ChainTestsUC = appmatch.NewChainTestsUC()
		d.Now = advancingClock()
	}))
	if _, err := f.session.SetRoundMode(enum.Race); err != nil {
		t.Fatal(err)
	}
	f.setRollSource(faceSource(1))
	master, player, blind, mc, pc, bc := f.connectNoBoard(t)
	defer master.Close() //nolint:errcheck
	defer player.Close() //nolint:errcheck
	defer blind.Close()  //nolint:errcheck
	f.enqueueFeintAtBystander(t, player, mc)
	openNext(t, master, mc)
	chatBarrier(t, master, mc, pc, bc)
	if len(feintPerceived(t, bc)) != 1 {
		t.Fatalf("target owner: no feint_perceived; errors: %v", errorCodes(t, bc))
	}
	sendWS(t, master, "close_turn", map[string]any{"confirm": true})
	if !mc.await(game.MsgTypeTurnClosed, 2*time.Second) {
		t.Fatalf("master: the turn never closed; errors: %v", errorCodes(t, mc))
	}
	chatBarrier(t, master, mc, pc, bc)

	closes := f.roundRepo.closeData()
	if len(closes) != 1 || len(closes[0].Chains) != 1 || len(closes[0].Chains[0].FeintChecks) != 1 {
		t.Fatalf("persisted closes = %+v, want one chain with the feint test", closes)
	}
	ck := closes[0].Chains[0].FeintChecks[0]
	if ck.ResolvedAt == nil || !skilltest.SeesInHistory(ck, f.bystanderUUID) {
		t.Fatalf("the target owner does not read the feint test in history: viewers %+v resolvedAt %v", ck.Viewers, ck.ResolvedAt)
	}
}
