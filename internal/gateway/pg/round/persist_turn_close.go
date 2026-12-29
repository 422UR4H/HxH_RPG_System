package round

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	appmatch "github.com/422UR4H/HxH_RPG_System/internal/application/match"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/masteraction"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/action"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/actioncodec"
	pgcancelledaction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/cancelledaction"
	pgclock "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/fog"
	pgmasteraction "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/masteraction"
	pgmatchboard "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/matchboard"
	pgsheet "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/sheet"
	pgskilltest "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/skilltest"
	pgstatuseffect "github.com/422UR4H/HxH_RPG_System/internal/gateway/pg/statuseffect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PersistTurnClose atomically writes scene (idempotent), round (idempotent — with its
// finished_at when this close also ended it, and then the round born in its place, NextRound),
// turn, action, the action's reactions, the turn's settled resolution (nullable), the values
// the master's edits displaced, the bars of every sheet the close damaged, the master actions
// applied, the actions cancelled and the status effects changed while the turn was open, and the board (with every player's fog memory) as the close
// left it, within a single database transaction.
//
// A turn is an action AND its reactions — that is the vocabulary the whole engine is built
// on — so writing only the action would persist half a turn. The reactions go in after the
// action they answer, because actions.react_to_uuid points back at it inside this same
// transaction.
func (r *Repository) PersistTurnClose(ctx context.Context, d appmatch.TurnCloseData) error {
	sc, rnd, t, act, matchUUID := d.Scene, d.Round, d.Turn, d.Action, d.MatchUUID
	if t.GetFinishedAt() == nil {
		return fmt.Errorf("PersistTurnClose: turn must be closed before persisting")
	}
	// A successor is born only when this close also ended the round: written next to a round
	// that is still open, the scene would hold two.
	if d.NextRound != nil && (rnd == nil || rnd.GetFinishedAt() == nil) {
		return fmt.Errorf("PersistTurnClose: a next round needs the closed round's finished_at")
	}
	if err := validateRoundEnds(d.UnwrittenRoundEnds); err != nil {
		return fmt.Errorf("PersistTurnClose: %w", err)
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("PersistTurnClose begin tx: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		_ = tx.Rollback(ctx) // no-op after Commit
	}()

	// Round ends an earlier command could not write go first, closed: the round below may be the
	// one born after them, and it must never be born open next to a predecessor still open on disk.
	if err := writeRoundEnds(ctx, tx, matchUUID, d.UnwrittenRoundEnds); err != nil {
		return fmt.Errorf("PersistTurnClose %w", err)
	}

	// Scene and round — idempotent upserts (on conflict only the round's mode and a missing
	// finished_at are refreshed, see ensureSceneAndRound), and the SAME two inserts
	// EnsureSceneAndRound runs on its own: a master action may already have written them before
	// this round's first turn closed (spec §4.8). Inside this transaction, like everything else.
	if err := ensureSceneAndRound(ctx, tx, matchUUID, sc, rnd); err != nil {
		return fmt.Errorf("PersistTurnClose %w", err)
	}
	// This close also ended the round (rnd carries its finished_at, which the upsert above just
	// wrote — the round-close SQL is that COALESCE): the round born in its place is a row from
	// this same transaction (owner decision, 2026-10-02). The round's end, the successor's birth
	// and the turn are one master command, so they are durable together or not at all.
	if d.NextRound != nil {
		if err := ensureSceneAndRound(ctx, tx, matchUUID, sc, d.NextRound); err != nil {
			return fmt.Errorf("PersistTurnClose next round: %w", err)
		}
	}

	// created_at é a abertura real do turno (Turn.GetOpenedAt, carimbada pela sessão com o relógio
	// da sala). Um turno sem ela (montado à mão, testes) fica com o fechamento, a aproximação de
	// antes: nunca time.Now(), que poria o created_at depois do finished_at.
	finishedAt := t.GetFinishedAt()
	createdAt := *finishedAt
	var actionOpenedAt *time.Time
	if at := t.GetOpenedAt(); !at.IsZero() {
		createdAt, actionOpenedAt = at, &at
	}
	reactions := t.GetReactions()
	resolutionJSON, err := encodeResolution(d.Resolution, reactions...)
	if err != nil {
		return fmt.Errorf("PersistTurnClose marshal resolution: %w", err)
	}
	// Só o empate deste turno é durável. O próximo já pode estar aberto na sessão.
	var tiedHolds any
	if ties := t.TiedHolds(); len(ties) > 0 {
		tiedHolds = ties
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO turns (uuid, round_uuid, created_at, finished_at, resolution, story_at, tied_holds)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		t.GetID(), rnd.GetID(), createdAt, finishedAt, resolutionJSON, t.GetStoryAt(), tiedHolds,
	)
	if err != nil {
		return fmt.Errorf("PersistTurnClose insert turn: %w", err)
	}

	// Um pouso visto pertence à ficha e ao turno, inclusive no contra-ataque.
	if d.Resolution != nil && len(d.LandingViews) > 0 {
		landings := map[uuid.UUID]map[uuid.UUID]masteraction.View{}
		for cr := range d.Resolution.AllCharacterResults() {
			if cr.Escape != nil && (cr.Escape.Landing != nil || cr.Escape.Escaped) && len(d.LandingViews[cr.TargetID]) > 0 {
				landings[cr.TargetID] = d.LandingViews[cr.TargetID]
			}
		}
		if len(landings) > 0 {
			if _, err = tx.Exec(ctx, `INSERT INTO turn_landing_viewers(turn_uuid,character_uuid,match_uuid,player_uuid,granted_at,verdict)
				SELECT $1,c.key::uuid,$2,v.key::uuid,$3,v.value FROM jsonb_each($4::jsonb) c
				CROSS JOIN LATERAL jsonb_each_text(c.value) v`, t.GetID(), matchUUID, finishedAt, landings); err != nil {
				return fmt.Errorf("gravar visão dos pousos: %w", err)
			}
		}
	}

	if err := insertAction(ctx, tx, act, matchUUID, t.GetID(), *finishedAt, actionOpenedAt, d.MoveViews, d.ActionHiddenFrom); err != nil {
		return fmt.Errorf("PersistTurnClose insert action: %w", err)
	}

	// A chave estrangeira exige primeiro as reações à raiz, depois as respostas.
	slices.SortStableFunc(reactions, func(a, b action.Action) int {
		if (a.ReactToID == act.GetID()) == (b.ReactToID == act.GetID()) {
			return 0
		}
		if a.ReactToID == act.GetID() {
			return -1
		}
		return 1
	})
	for i := range reactions {
		id := reactions[i].GetID()
		var openedAt *time.Time
		if at, ok := t.ReactionOpenedAt(id); ok {
			openedAt = &at
		}
		if err := insertAction(ctx, tx, &reactions[i], matchUUID, t.GetID(), *finishedAt, openedAt, d.ReactionMoveViews[id], d.ReactionHiddenFrom[id]); err != nil {
			return fmt.Errorf("PersistTurnClose insert reaction %d: %w", i, err)
		}
	}

	// The overrides go in the SAME transaction as the actions they point at: the FK requires
	// the action row to exist, and a capture that outlived its action would be unreadable.
	for _, ov := range d.Overrides {
		original, err := marshalNullableAny(ov.Original)
		if err != nil {
			return fmt.Errorf("PersistTurnClose marshal override %s: %w", ov.Field, err)
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO overridden_action_values
			 (action_uuid, field, origin, master_uuid, overridden_at, original_value)
			 VALUES ($1,$2,$3,$4,$5,$6)
			 ON CONFLICT (action_uuid, field) DO NOTHING`,
			ov.ActionID, ov.Field, string(ov.Origin), ov.MasterUUID, ov.At, original,
		)
		if err != nil {
			return fmt.Errorf("PersistTurnClose insert override: %w", err)
		}
	}

	// The HP the close applied, in this same transaction (owner decision, 2026-10-02): one master
	// command, one transaction — a failure anywhere in it (the master actions, the board) takes
	// the sheets back with the turn. The sheet gateway's own UpdateStatusBars, run on this
	// transaction — the SQL lives in one place.
	if len(d.StatusBars) > 0 {
		sheets := pgsheet.NewRepository(tx)
		for _, sb := range d.StatusBars {
			if err := sheets.UpdateStatusBars(ctx, sb.CharacterID.String(), sb.Health, sb.Stamina, sb.Aura); err != nil {
				return fmt.Errorf("PersistTurnClose status bars of %s: %w", sb.CharacterID, err)
			}
		}
	}

	// What the master did while this turn was open becomes durable with the turn or not at all
	// (owner decision, 2026-10-01): a turn lost to a restart takes its master actions with it,
	// and a master action that fails here takes the turn back with it. The master-action
	// gateway's own Insert, run on this transaction — the SQL lives in one place.
	if len(d.MasterActions) > 0 {
		mas := pgmasteraction.NewRepository(tx)
		for i := range d.MasterActions {
			if err := mas.Insert(ctx, d.MasterActions[i]); err != nil {
				return fmt.Errorf("PersistTurnClose master action %d: %w", i, err)
			}
		}
	}

	// The actions cancelled while this turn was open follow the master actions' rule (spec
	// 2026-10-10 §8.1 P7): durable with the turn or not at all. pgcancelledaction's own Insert,
	// run on this transaction.
	if len(d.CancelledActions) > 0 {
		cas := pgcancelledaction.NewRepository(tx)
		for i := range d.CancelledActions {
			if err := cas.Insert(ctx, d.CancelledActions[i]); err != nil {
				return fmt.Errorf("PersistTurnClose cancelled action %d: %w", i, err)
			}
		}
	}

	// Os efeitos de status que o mestre mudou com o turno aberto seguem a regra das ações
	// canceladas: duram com o turno ou não duram (spec §10). O Write do pgstatuseffect, rodado
	// nesta transação (vira savepoint), em ordem.
	if len(d.StatusEffects) > 0 {
		if err := pgstatuseffect.NewRepository(tx).Write(ctx, d.StatusEffects, nil); err != nil {
			return fmt.Errorf("PersistTurnClose status effects: %w", err)
		}
	}

	// Os lotes de testes de perícia que mudaram com o turno aberto vão na mesma transação, depois
	// dos efeitos de status (retratos: só o de version maior vale).
	if len(d.SkillTests) > 0 {
		if err := pgskilltest.NewRepository(tx).Write(ctx, d.SkillTests, nil, nil, appmatch.AutomaticWrites{}); err != nil {
			return fmt.Errorf("PersistTurnClose skill tests: %w", err)
		}
	}
	if len(d.Observations) > 0 {
		for _, o := range d.Observations {
			if o.MatchID != d.MatchUUID {
				return fmt.Errorf("observação de outra partida no fechamento do turno")
			}
		}
		if err := pgskilltest.NewRepository(tx).SaveObservations(ctx, d.Observations); err != nil {
			return fmt.Errorf("gravar observações no fechamento do turno: %w", err)
		}
	}

	// As correntes de testes da ação e das reações vão depois das linhas de actions: o teste
	// referencia a ação (action_uuid) e actions.chain é escrito sobre a linha já existente.
	if len(d.Chains) > 0 {
		if err := pgskilltest.WriteChains(ctx, tx, matchUUID, d.Chains); err != nil {
			return fmt.Errorf("PersistTurnClose chains: %w", err)
		}
	}

	// As cobranças dos status e os testes automáticos do comando (o atordoamento do golpe, a
	// cobrança do round que fechou junto), depois das actions: o teste do golpe mora na ação.
	// O mesmo gravador da cobrança do relógio e do fim de round (pgclock.WriteChargeTx); os efeitos
	// e as barras do fechamento foram acima, antes das actions.
	if err := pgclock.WriteChargeTx(ctx, tx, matchUUID, appmatch.RoundCloseWrites{Automatic: d.Automatic}); err != nil {
		return fmt.Errorf("PersistTurnClose %w", err)
	}

	// The board the close left — the turn's move, its escapes, the master's changes inside it —
	// and every player's fog memory, in this same transaction: a turn on disk always has its
	// board on disk, and a turn that is not written leaves the board as the last close did.
	// Unlike SaveMatchBoardUC, one memory failing fails the whole close: inside a transaction
	// there is no "keep the others" — the first error aborts it anyway. Same pattern as
	// pgmatchboard.Copy: both gateways run on the tx, their SQL stays where it lives.
	if d.Board != nil {
		if err := pgmatchboard.NewRepository(tx).Save(ctx, d.Board); err != nil {
			return fmt.Errorf("PersistTurnClose board: %w", err)
		}
		mems := fog.NewPlayerMemoryRepository(tx)
		for i := range d.Memories {
			if err := mems.Upsert(ctx, d.Memories[i]); err != nil {
				return fmt.Errorf("PersistTurnClose player memory %s: %w", d.Memories[i].PlayerID, err)
			}
		}
	}

	// O relógio da história vai na mesma transação do turno que o moveu (nil: não grava).
	if d.Clock != nil {
		if err := pgclock.UpsertTx(ctx, tx, matchUUID, *d.Clock, time.Now()); err != nil {
			return fmt.Errorf("PersistTurnClose clock: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("PersistTurnClose commit: %w", err)
	}
	return nil
}

// insertAction writes one row of the actions table, for the turn's action or for one of its
// reactions. The two are the same shape and the same table; what tells them apart in the row
// is react_to_uuid being set and reaction_kind carrying the declared kind.
//
// move_recorded diferencia movimento sem leitores de movimento sem registro.
//
// openedAt é opened_at: a abertura da linha (a do turno para a action); nil = nunca aberta.
//
// hiddenFrom grava uma restrição por personagem Escondido, mesmo sem leitores.
func insertAction(
	ctx context.Context,
	tx pgx.Tx,
	act *action.Action,
	matchID, turnID uuid.UUID,
	createdAt time.Time,
	openedAt *time.Time,
	moveViews map[uuid.UUID]masteraction.View,
	hiddenFrom appmatch.HiddenFrom,
) error {
	// The JSON pieces are actioncodec's: cancelled_actions stores the same pieces, mapped once.
	cols, err := actioncodec.EncodeColumns(act)
	if err != nil {
		return err
	}

	// react_to_uuid: nil SQL when ReactToID is zero UUID
	var reactToUUID *uuid.UUID
	if act.ReactToID != uuid.Nil {
		v := act.ReactToID
		reactToUUID = &v
	}

	// reaction_kind: nil SQL on an action, the declared kind on a reaction
	var reactionKind *string
	if act.ReactionKind != "" {
		v := string(act.ReactionKind)
		reactionKind = &v
	}

	// target_ids: ensure it's never nil (use empty slice if nil)
	targetIDs := act.TargetID
	if targetIDs == nil {
		targetIDs = []uuid.UUID{}
	}

	_, err = tx.Exec(ctx,
		`INSERT INTO actions
		 (uuid, turn_uuid, actor_uuid, react_to_uuid, target_ids, type,
		  speed, skills, move, attack, defense, dodge, repel, feint, trigger,
		  interact, system_bias, reaction_kind, created_at, move_recorded, consumed_action_ids,
		  default_defense, opened_at, grab_resistance, release_effect_id, stealth, search)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,NULLIF($24,''),$25,$26,NULLIF($27,''))`,
		act.GetID(), turnID, act.GetActorID(), reactToUUID,
		targetIDs, act.TypeName(),
		cols.Speed, cols.Skills, cols.Move, cols.Attack,
		cols.Defense, cols.Dodge, cols.Repel, cols.Feint, cols.Trigger,
		cols.Interact, act.SystemBias,
		reactionKind, createdAt, moveViews != nil, consumedOrNil(act.ConsumedActionIDs),
		cols.DefaultDefense, openedAt, act.GrabResistance, act.ReleaseEffectID, act.Stealth, act.Search,
	)
	if err != nil {
		return err
	}
	at := createdAt
	if openedAt != nil {
		at = *openedAt
	}
	if len(moveViews) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO action_move_viewers(action_uuid,match_uuid,player_uuid,granted_at,verdict)
			SELECT $1,$2,key::uuid,$3,value FROM jsonb_each_text($4::jsonb)`, act.GetID(), matchID, at, moveViews); err != nil {
			return fmt.Errorf("gravar visão do movimento: %w", err)
		}
	}
	for charID, h := range hiddenFrom {
		if err := pgstatuseffect.LockVisibility(ctx, tx, h.Effect); err != nil {
			return err
		}
		effective := h.EffectiveAt(at).UTC().Truncate(time.Microsecond)
		var published bool
		err := tx.QueryRow(ctx, `INSERT INTO action_concealments
			(action_uuid,character_uuid,match_uuid,effect_uuid,effective_at,late_target,revealed)
			VALUES($1,$2,$3,$4,$5,$6,EXISTS(SELECT FROM status_effect_reveals WHERE effect_uuid=$4 AND revealed_at>=$5))
			RETURNING revealed`, act.GetID(), charID, matchID, h.Effect, effective, !h.TargetedAt.IsZero()).Scan(&published)
		if err != nil {
			return fmt.Errorf("gravar restrição da ação %s: %w", act.GetID(), err)
		}
		if published || len(h.PerceivedBy) == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO action_viewers(action_uuid,character_uuid,match_uuid,player_uuid,granted_at,ordinal)
			SELECT $1,$2,$3,p,$4,pos FROM unnest($5::uuid[]) WITH ORDINALITY AS readers(p,pos)`,
			act.GetID(), charID, matchID, effective, h.PerceivedBy); err != nil {
			return fmt.Errorf("gravar leitores da ação %s: %w", act.GetID(), err)
		}
	}
	return nil
}

// consumedOrNil is consumed_action_ids: NULL when the reaction consumed nothing (or the row is a
// plain action), never an empty array — one way to say "nothing", the way the history reads it.
func consumedOrNil(ids []uuid.UUID) []uuid.UUID {
	if len(ids) == 0 {
		return nil
	}
	return ids
}

// marshalNullableAny returns nil (SQL NULL) for a nil value. NULL says "there was no value"
// — which is the honest answer for a RollCondition the player never sent — where 'null'::jsonb
// would claim there was one and it was null.
func marshalNullableAny(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}
