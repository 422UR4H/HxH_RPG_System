package action

import "github.com/google/uuid"

// FeintMargin é a leitura anterior do par. A corrente comum e a Carga
// recalculam Bonus sem mudar o que a finta passou ao ato.
type FeintMargin struct {
	Target uuid.UUID
	Amount int
}

// ChainEffect é o que a corrente de testes decide para o resolvedor. A corrente mora na
// sessão (skilltest importa action, então action não pode importá-la); a ação carrega só
// este resumo, e nenhum fio o mapeia.
type ChainEffect struct {
	Feint            FeintMargin
	Tests            int  // quantos testes a corrente tem (a barra de ação, Bars)
	Bonus            int  // a margem que chega ao ataque / à reação
	Skipped          bool // o ataque (ou a esquiva/repelir) não acontece
	PreviewOpenGuard bool // a reação ainda não abriu, mas sua queda abrirá a Guarda
	MoveSkipped      bool
	InteractSkipped  bool
	ChargePoints     int // atraso integral na fila
	ChargeBonus      int // acréscimo ao dano e à velocidade do golpe
	ChargeShortfall  int // falta já descontada em Bonus
	StrikeSpeed      int // velocidade do golpe, sem efeito na fila
}
