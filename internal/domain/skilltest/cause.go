package skilltest

import "github.com/422UR4H/HxH_RPG_System/internal/domain/statustick"

// Cause é a leva de um teste automático (E9), o enum `cause` do fio: as três da cobrança dos
// status (as mesmas de statustick.Cause, de onde vêm) e as duas do atordoamento depois do dano.
// Um lugar só para as cinco: o fio e o histórico leem daqui.
type Cause string

const (
	CauseRound           = Cause(statustick.CauseRound)    // a cobrança do round disputado que fechou
	CauseClock           = Cause(statustick.CauseClock)    // a cobrança de um salto do relógio
	CauseRealTime        = Cause(statustick.CauseRealTime) // a cobrança de um segundo de tempo real
	CauseHit       Cause = "hit"                           // o atordoamento do golpe, no fechamento do turno
	CauseSkillTest Cause = "skillTest"                     // o atordoamento da falha de um teste com dano
)

// CauseOfCharge é a causa do teste automático de uma cobrança.
func CauseOfCharge(c statustick.Cause) Cause { return Cause(c) }
