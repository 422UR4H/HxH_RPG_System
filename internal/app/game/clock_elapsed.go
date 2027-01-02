package game

import (
	"log"
	"time"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/entity/clock"
	"github.com/422UR4H/HxH_RPG_System/internal/domain/match/matchsession"
	"github.com/google/uuid"
)

// elapsedCharge separa o que o relógio já deve do que o comando ainda vai mudar.
// Um salto ou uma pausa leva a cobrança na própria gravação.
type elapsedCharge struct {
	news    []chargeNews
	chains  chainNews
	pause   *clock.Pause
	warning *DyingWarningPayload
	// A corrente ainda vai anunciar a lista final destas fichas.
	laterStatus []uuid.UUID
}

// chargeElapsedLocked acerta o trecho já vencido, inclusive sem efeitos. O tick e
// o comando disputam a mesma marca sob r.mu. Use o mesmo instante ao pausar.
func (r *Room) chargeElapsedLocked(sess *matchsession.MatchSession, real time.Time) elapsedCharge {
	var paid elapsedCharge
	if sess == nil || r.ending || sess.IsEnded() || !sess.Clock().Running() {
		return paid
	}
	now := sess.Clock().Now(real)
	for now.After(sess.Clock().ChargedThrough()) {
		target, stop := now, true
		if at := r.deathAllowedAt; at != nil && !now.Before(*at) {
			// Só o segundo autorizado passa sem a pausa. Se já venceu
			// outro segundo, cobre o restante com a proteção de volta.
			r.deathAllowedAt = nil
			target, stop = *at, false
		}
		plan := sess.SimulateCharge(target, matchsession.ChargeRealTime, stop)
		queuedBefore := r.queuedForChargeLocked(sess, plan)
		res, err := sess.ApplyCharge(plan, real.Truncate(time.Microsecond))
		if err != nil {
			// Simulado e aplicado sob a mesma trava: velho aqui é um defeito.
			log.Printf("real time charge of match %s: %v", r.matchUUID, err)
			break
		}
		if res != nil {
			paid.news = append(paid.news, r.recordChargeLocked(res, sess.GetActiveRound(), nil, queuedBefore))
			// Uma recuperação pode mudar a corrente do turno aberto.
			paid.chains = paid.chains.merge(r.drainChainHappeningLocked())
		}
		if plan != nil && plan.StoppedBeforeDeath != nil {
			paid.pause = sess.Clock().PauseAt(clock.PauseDying, *plan.StoppedBeforeDeath, real)
			// A pausa pode voltar à origem da prévia sem mudar a marca nem a Vida.
			if r.clockPreview != nil {
				r.clockPreview.plan.Invalidate()
			}
			r.clearClockMergeLocked()
			r.dyingWarning = &dyingWarning{ids: plan.Dying(), at: plan.StoppedBeforeDeath.Add(time.Second)}
			paid.warning = r.dyingWarningPayloadLocked()
			break
		}
	}
	return paid
}

// Sem outra gravação do relógio, só uma mudança ou pausa grava na hora.
// A marca sozinha continua indo no checkpoint. O chamador soltou r.mu.
func (r *Room) persistElapsed(sess *matchsession.MatchSession, paid elapsedCharge) {
	if paid.pause != nil {
		r.persistClock(sess, pauseEvent(paid.pause), "real time dying")
	} else if len(paid.news) != 0 {
		r.persistClock(sess, nil, "real time charge")
	}
}

func (r *Room) announceElapsed(sess *matchsession.MatchSession, paid elapsedCharge) {
	for _, news := range paid.news {
		news.laterStatus = paid.laterStatus
		r.announceCharge(news)
	}
	r.announceChainNews(paid.chains)
	if paid.pause != nil {
		r.announceDyingPause(sess, paid.pause, paid.warning)
	}
}

func (r *Room) finishElapsed(sess *matchsession.MatchSession, paid elapsedCharge) {
	if paid.pause == nil && len(paid.news) == 0 {
		return
	}
	r.persistElapsed(sess, paid)
	r.announceElapsedIfActive(sess, paid)
}

// elapsedCheck valida o pedido sem dados nem mutação. Uma recusa estática
// não antecipa o tick. O caso de uso ainda confere o estado após o acerto.
type elapsedCheck func(*matchsession.MatchSession, time.Time) error

func (r *Room) chargeBeforeChangeLocked(sess *matchsession.MatchSession, check elapsedCheck) (elapsedCharge, error) {
	if check == nil || r.ending || sess.IsEnded() || !sess.Clock().Running() {
		return elapsedCharge{}, nil
	}
	real := r.now()
	if !sess.Clock().Now(real).After(sess.Clock().ChargedThrough()) {
		return elapsedCharge{}, nil
	}
	if err := check(sess, real); err != nil {
		return elapsedCharge{}, err
	}
	return r.chargeElapsedLocked(sess, real), nil
}

// chargeBeforeTransitionLocked só acerta o tempo que já correu. A hora e os
// parâmetros da troca passam antes pela validação sem dados. No Livre, começar
// uma cena com ou sem troca de mapa usa o mesmo plano de fechamento.
func (r *Room) chargeBeforeTransitionLocked(sess *matchsession.MatchSession, change matchsession.MapChange, real time.Time) elapsedCharge {
	clk := sess.Clock()
	if !clk.Running() || !clk.Now(real).After(clk.ChargedThrough()) {
		return elapsedCharge{}
	}
	if _, err := sess.PlanMapChange(change, real); err != nil {
		return elapsedCharge{}
	}
	return r.chargeElapsedLocked(sess, real)
}
