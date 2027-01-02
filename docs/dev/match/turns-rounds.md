# Turnos e rounds

O **round** é o ciclo, livre ou disputado. O **turno** é uma ação com as reações
a ela. Por exemplo, um ataque e as esquivas de dois alvos formam um turno.
Se outro ataque abrir no mesmo round, começa o segundo turno desse ciclo.

Em `internal/domain/match/`, a `matchsession.MatchSession` mantém a fila, o round
ativo e as barras dos personagens. O `service.RoundOrchestrator` extrai a ação,
cria um `turn.Turn` e o acrescenta ao `round.Round`. `Round.Turns()` devolve os
turnos na ordem de abertura. `CurrentTurn()` devolve o último mesmo depois de
fechado. Para saber se ainda aceita reações, consulte `HasOpenTurn()`.

## Como a próxima ação é escolhida

O regime pertence ao round (`enum.RoundMode`). Com o relógio definido, o mestre
pode chamar [`change_round_mode`](../api/match-combat-ws.md#change_round_mode) **entre turnos**.
Com turno aberto, `MatchSession.SetRoundMode` devolve `ErrModeChangeWithOpenTurn` antes de
alterar o estado, mesmo se o pedido repetir o regime atual. Uma troca efetiva preserva a
[cena](scenes.md) e os turnos, pausa o tempo real e atualiza o limite do relógio.

| Regime | Escolha em `OpenNextAction` | Quando não há candidata |
| --- | --- | --- |
| Livre (`Free`) | `PriorityQueue.ExtractMax` escolhe a maior `OrderSpeed`, sem cobrar as barras. | `ErrQueueEmpty`. O round continua. |
| Disputado (`Race`) | `RoundScheduler.SelectNext` escolhe a maior chave entre as ações que podem pagar. | `TurnTransition.NoActionCanPay` indica que o caso de uso deve avaliar o fim do round. |

Nos dois regimes, o desempate segue a ordem de entrada. Um movimento empilhado
espera o movimento anterior do mesmo personagem sair da fila. A ordem vale
também se um deles é imitado. Só movimentos reais fornecem a origem do próximo
trecho no tabuleiro. O mestre pode antecipar uma ação por
UUID com `pull_action`, mesmo sem saldo suficiente. Uma ação não pode ultrapassar o
movimento do qual depende nem a finta que a antecede. A sessão recusa a
antecipação nesses casos antes de fechar o turno.

### Preço e ordem no round disputado

Cada barra (`action` e `move`) tem um preço comum às fichas. O preço mostrado
em cada leitura considera as declarações como o leitor as reconhece. Antes de extrair a ação,
`ProvisionalPrices` calcula o piso de cada barra ainda sem preço como um quarto da maior
velocidade, arredondado para cima, com mínimo de 1. O preço é a menor velocidade que
alcança o piso. Se todas forem zero ou negativas, o preço fica em 1.
Só entram as declarações que usam a barra, inclusive as que chegam no meio do round
enquanto ela não tiver preço. Quando uma ação abre, `FreezeAt` fixa os preços das barras
com declarações pelo restante do round.
A sessão registra em cada barra a contribuição da ação aberta. Para pagar, a parte
negativa de um status ou ajuste do mestre vale zero. A ordem preserva a velocidade real de
todas as ações, inclusive das que já abriram. Com velocidade −4 por status e 12
guardados, a ação paga um preço de 12, fica com 0 e entra na ordem pela chave 8.

`BarEconomy.IsEligible` decide se o personagem pode agir. Na primeira ação da
barra, o saldo trazido mais a velocidade precisa alcançar o preço. Nas seguintes,
o saldo deixado pelas ações anteriores precisa alcançar o preço. Já `BarEconomy.Key`
inclui a velocidade candidata na média para ordenar as ações elegíveis.
Uma ação combinada precisa passar nas duas barras e usa a menor das duas chaves.

Por exemplo, com preço 11 e saldo inicial zero, uma ação de velocidade 23 deixa
12. A próxima, de velocidade 17, pode abrir porque sobraram 12. Sua chave é
`(23 + 17) / 2 − 11 = 9`. Ela pode ficar atrás de outra ação de chave 11 e
ainda assim acontecer no mesmo round.

## Continuação de uma finta

A primeira declaração posterior do mesmo ator fica ligada à finta. A sequência
pode começar com as duas na fila ou receber a segunda até a próxima abertura,
mesmo após um `close_turn`. O cancelamento ou consumo da sucessora desfaz o
vínculo. A declaração seguinte não herda o lugar deixado por ela.

Uma continuação pode abrir sem saldo na barra de ação. O preço, a média e as
restrições da barra de movimento continuam valendo. A ordem considera a diferença
de velocidade e parte da prioridade na qual a finta abriu. Assim, a sequência
pode ter uma ação de outro personagem no meio ou passar para o round seguinte.
Na espera, quem vê um ataque imitado recebe o crédito da velocidade
aparente dele antes do golpe vinculado. Se a margem de uma finta já
revelada vencer no fechamento, a pendente escolhida dá crédito sem ela.
Veja [a conta na barra](../../game/combate/barra-de-acao.md#a-vez-depois-de-uma-finta).

No fim da batalha, a sessão encerra as sequências e tira da fila as fintas ainda
pendentes. O mestre e o dono acompanham o cancelamento sem penalidade de troca.
Não restaure uma finta de uma batalha anterior ao desfazer um status.

## Abertura, reações e fechamento

1. Com o relógio definido, `OpenNextAction` e `PullAction` fecham o turno aberto
   antes de extrair a ação. O fechamento pode alterar a fila, por exemplo ao
   remover as ações de quem morreu. Se a abertura falhar depois disso,
   `TurnTransition.Closed` ainda informa o turno que a sala precisa gravar.
2. A sessão registra os horários real e da história, atribui uma reação automática
   a cada personagem alvo do ataque e calcula a resolução provisória.
   `seatedReactionFor` usa a reação padrão com as passivas que os status permitem.
   Se o alvo não puder reagir ou tiver perdido as duas passivas, recebe `nothing`.
   Uma resposta aceita substitui só a automática do mesmo personagem para
   o mesmo `ReactToID`. Esse id aponta para a ação original ou para um
   contra-ataque. Ao abrir cada contra-ataque, o mestre permite que o atacante
   original responda a ele sob as restrições da Guarda aberta. Se o turno
   terminar antes, a Defesa rolada já entra no cálculo quando permitida.
3. Abrir uma reação dá a vez de narrá-la dentro do turno. As reações ainda
   fechadas também entram no cálculo. No comando explícito `close_turn`,
   `CloseTurnUC` pede confirmação se houver reações aguardando narração.
4. `CloseOpenTurn` usa o mesmo fechamento que os dois comandos de abertura.
   A sessão resolve o turno uma última vez e aplica os danos. O comando
   `close_turn` termina aí, sem selecionar outra ação nem fechar o round.

## Quando o ciclo termina

Antes do primeiro turno, se ninguém pagar, a seleção automática tenta pela ordem
de prioridade, exigindo velocidade real de pelo menos 1 em cada barra cobrada.
Uma ação com saldo suficiente já passou pela seleção normal, mesmo com velocidade zero.

No disputado, se nenhuma ação puder abrir, inclusive com a fila vazia,
`OpenNextActionUC` verifica se houve algum turno no round. Sem nenhum turno,
devolve `ErrRoundHasNoTurns`. Caso contrário, chama `CloseRoundUC`. Nessa última
seleção, a sessão também fixa os preços provisórios que faltavam para o acerto.

`MatchSession.CloseRound` exige que não haja turno aberto. Acerta as barras
com preço, expira os modificadores de fim de round e abre outro round no mesmo
regime. As ações adiadas ficam na fila com os dados já rolados. Em cada barra com
preço, quem não agiu soma ao saldo o menor entre o preço e sua velocidade, até o
teto de um preço. A sessão lê a próxima pendente, mesmo que tenha chegado depois do
congelamento. Sem pendente, usa a passiva da ficha com os status atuais. A passiva
não entra no cálculo do preço. Uma passiva ou uma velocidade reduzida por status
ou pelo mestre a zero ou menos não acrescenta dívida.

O mestre vê o saldo real. O saldo do próprio personagem segue o preço que o
jogador vê, mesmo quando um segredo alheio muda esse preço. Para proteger a
passiva da ficha, a sessão escolhe a pendente dos demais leitores pelos saldos
públicos das duas barras. Para quem ainda não reconheceu uma finta, a ação
imitada determina o preço, o crédito e o gasto dos ajustes. Para esse leitor, o
ataque imitado precede o golpe ligado à finta no cálculo do crédito de ação,
mesmo que esse golpe seja mais rápido.
Depois da revelação, o leitor acompanha a continuação
pela prioridade, pelo atraso e pelo portão que os saldos dele permitem calcular. Veja
[a projeção das barras](../api/match-combat-ws.md#bars_updated).

A primeira espera que usa o bônus do repelir ou a penalidade do aparar consome o
ajuste de velocidade, mesmo que ele deixe a barra negativa. `SpendWaitingSpeed`
preserva os demais modificadores, inclusive a reserva da esquiva. Antes de calcular
o próximo preço, o portão e a ordem, a sessão deriva a velocidade com os dados
originais e os status atuais.

Duas marcas do round fechado respondem a perguntas distintas.

- `IsDrained()` indica se a fila estava vazia ao fechar.
- `IsCounted()` indica se algum turno abriu em modo disputado. Nesse caso o
  fechamento soma um segundo à história, mesmo que o mestre tenha voltado
  ao modo livre.

A sala grava o fim do round e o sucessor com o turno fechado no mesmo comando
(`PersistTurnClose`) ou, sem turno a gravar, em `PersistRoundClose`. A
[troca de cena](scenes.md) tem seu próprio caminho de fechamento.

Veja o [motor de combate](combat-engine.md) para a resolução e o
[contrato de combate](../api/match-combat-ws.md) para os comandos e eventos,
incluindo `bars_updated`, `round_mode_changed` e `round_closed`.
