# Motor de Batalha — modelo técnico

> Consolidação da sessão de design de 2026-08-14/16. As regras de jogo valem como estão em
> [`docs/game/combate/`](../../game/combate/); por que foram decididas, com as citações do dono
> do produto, em
> [`docs/superpowers/specs/2026-08-14-action-flow-design-notes.md`](../../superpowers/specs/2026-08-14-action-flow-design-notes.md).
>
> **Fases 1 a 5 implementadas** (`RollCalculator`, `CharacterStatus`, `MatchRules`, colisão de
> personagem, as duas barras com preço/média/porteiro duplo, o fechamento automático do round,
> reações com a cadeia em área, encerramento explícito do turno, edição do mestre e projeção
> por destinatário), mais as fases 7 e 8 do combate no front (reações e regência). O que ainda
> está oco: [`flows/05-lacunas.md`](flows/05-lacunas.md).

## Índice por assunto

| Assunto | Neste capítulo | Capítulos relacionados |
|---|---|---|
| Turno e round | [Ciclo da ação](#ciclo-de-uma-action) · [Duas barras](#economia-de-turno--duas-barras) · [Fim do round](#quando-o-round-fecha) | [Ordem da fila](turns-rounds.md#como-a-próxima-ação-é-escolhida) · [Fluxo da ação](flows/03-fluxo-de-acao.md) |
| Edições e dados | [Rolagem](#rolagem) · [Edição do mestre](#a-edição-do-mestre) · [Valores originais](#os-valores-deslocados) | [Corrente de testes](skill-tests.md#fase-2--a-corrente-t1t15) · [Efeitos de status](status-effects.md#rolagens-fase-2) |
| Reações | [Passivas e ativas](#reações) · [Modificadores do duelo](#até-quando-vale-um-modificador-do-duelo) · [Escape](#o-escape-esquiva-e-movimento-e-a-peça-só-no-fechamento-b13) | [Catálogo de reações](../../game/combate/reacoes.md#o-catálogo) |
| Dano | [Vários alvos](#resolução-com-vários-alvos-é-uma-cadeia) · [Dano devolvido](#o-dano-que-volta-ao-atacante) · [Golpe carregado](#golpe-carregado) | [Cálculo do dano](../../game/combate/acoes.md#dano) · [Teste de Carga](skill-tests.md#golpe-carregado) |
| Agarrão | [Esmagamento](#agarrão-e-esmagamento) · [Soltar](#soltar-um-personagem) | [Preso pelo agarrão](status-effects.md#preso-pelo-agarrão) · [Disputa para sair](skill-tests.md#disputa-para-sair-do-preso) |
| Golpes vinculados | [Finta](#finta-leitura-e-brecha) · [Contra-ataque](#contra-ataque-no-turno-original) · [Surpresa](#surpresa-por-golpe) | [Continuação da finta](turns-rounds.md#continuação-de-uma-finta) · [Resultado dos contra-ataques](../api/match-combat-ws.md#resultado-dos-contra-ataques) |
| Visibilidade | [Quem vê o quê](#visibilidade) · [Barras por destinatário](#as-barras-são-por-destinatário) | [Percepção por ficha](skill-tests.md#percepção-por-ficha) · [Resolução no WebSocket](../api/match-combat-ws.md#6-resolution_updated-tem-dois-eixos) · [Histórico](../api/match-history.md) |

## Princípios

1. **Servidor autoritativo em tudo.** Todo cálculo roda no Go. O client do mestre envia
   inputs (CD, vantagem, edições) e renderiza. Nenhuma fórmula de jogo em TypeScript.
2. **"Abrir" é passar o microfone.** A operação é de regência da mesa — *"agora é a vez desta
   pessoa narrar"*. O cálculo é efeito colateral. Vale igual para action e para reaction.
3. **Sorteio uma vez; resultado derivado quantas vezes precisar.** Os dados caem quando a
   action ou reaction chega. O número final é refeito a cada edição do mestre e a cada
   reaction que colide. **O mestre nunca re-sorteia o dado do jogador.**
4. **O resultado de um teste é a margem, não um booleano.** Sucesso e falha são leituras da
   margem contra limiares.
5. **A action não carrega status.** Onde ela está diz em que ponto do ciclo está: na fila,
   no turno aberto, ou no histórico.

## Vocabulário

| Termo | Significado | Tipo |
|---|---|---|
| **Turno** | 1 action + suas reactions | `entity/turn.Turn` |
| **Round** | sequência de turnos | `entity/round.Round` |
| **Cena** | sequência de rounds | `entity/scene.Scene` |
| **Fila** | actions declaradas, ordenadas pela velocidade das suas barras (Free) ou pelo `RoundScheduler` (Race); atravessa turnos | `action.PriorityQueue` |

`SceneCategory` (`Roleplay`/`Battle`) é organização **narrativa**. `RoundMode`
(`Free`/`Race`) é **regime de motor**. São eixos independentes: um round `Race` pode ficar
salvo numa cena de Roleplay. Pedir iniciativa **força** `Race`.

## Rolagem

- **Teste padrão = 2 D10 somados.** Vale para perícia, acerto e actionSpeed.
- **Crítico** = todos os dados **mantidos** na face máxima (ambos 10 no 2D10; 20 no D20).
  **Erro crítico** = todos em 1. Não é a soma — é a combinação, então o motor guarda os dados
  individuais (`RollOutcome.Dice`). **A regra vive em `match.MatchRules`** (`CriticalTotal`,
  `CriticalDamage`), nunca em `die`, `enum.DieSides` nem `RollSource`. Vale em **qualquer** teste
  que rola dados (não nos passivos que ficaram no valor base). Efeito:
  - **total** = `(dados + valor do teste + todo número somado ao teste) × 2` no crítico; esse mesmo
    valor `÷ 2` na falha crítica, com **piso verdadeiro** (−7 → −4; o `/` do Go trunca para zero e
    não serve);
  - **dano**: um acerto crítico dobra o **dano final de cada alvo** (depois de toda redução; 0
    continua 0 — `CharacterResult.CriticalDamage` só é `true` se havia dano) e o dano a uma
    **parede** (`ApplyStructuralDamage(..., critical)`, o rebote não muda). O resíduo que segue na
    cadeia **não** é dobrado: cada alvo dobra o que ele mesmo toma. Nada disto vale para o dano da
    arma, que não é teste de acerto (rola um conjunto só e não tem viés).
- **Passivo vs. ativo.** Testes passivos usam o **valor médio do conjunto de dados** em vez de
  rolar: **11** para 2 D10, **10** para D20. Usado em: actionSpeed (de quem a tem) com `RoundMode == Free`,
  esquiva por reflexo (`Reflexo + 11`), defesa à mão livre, deslocamento Shift.
  > O passivo ser exatamente a média é intencional: rolar tem expectativa **zero** de ganho,
  > então o jogador só arrisca quando precisa de sorte acima da média.
- **Vantagem/desvantagem (spec §16.4 item 28).** Cada **nível** acrescenta **um dado extra** do
  conjunto (`RollAttempts.Extra`); o resultado mantém `SetSize` dados do monte (2 no 2D10, 1 no
  D20): os maiores na vantagem, os menores na desvantagem (empate: fica o que caiu primeiro). Os
  níveis das **quatro origens** somam e se cancelam um a um — sistema (`SystemBias`, a troca de
  reação), mestre (`RollCondition.Bias`, inteiro, não mais só −1/0/+1), ledger e **status**
  (`RollInput.Status`, `RollEffectOf`) — com teto de `MaxBiasLevels` = 10. Os números (modificador do
  mestre, do ledger, penalidade de status) **somam** ao total; não viram nível.
- **Viés num teste passivo o torna rolado** (dono do produto, 2026-10-12; o do sistema desde
  2026-10-13; N níveis desde a fase 2). Um passivo com N níveis rola o conjunto **mais N** dados
  (2+N no 2D10) e o par mantido é comparado com o valor base: vantagem fica com o melhor dos dois,
  desvantagem com o pior, empate com a base (`readPassiveBias`, `roll_calculator.go`), lido pelo
  viés **líquido**. Um efeito de status pode também forçar o teste a ser rolado (`RolledOnly`: a
  defesa padrão da Guarda aberta).
- **Rolou uma vez, nunca de novo — o `TopUp`.** O conjunto cai na chegada (`RollCalculator.Roll`,
  só `Primary`) ou, num passivo, na primeira vez que um viés o pede. Um viés que **cresce** tira só
  os dados que faltam (`RollOutcome.Short` → `RollCalculator.TopUp`, que completa primeiro o
  conjunto e põe o resto em `Extra`); um que **diminui** só deixa de ler os últimos extras (o que
  caiu fica: tirar e repor o viés lê os mesmos dados). `Derive` e `TurnResolver.Resolve` **nunca
  rolam**: informam a falta (`Short`, `TurnResolution.DiceShort`) e a sessão completa apenas o que falta em cada
  etapa e deriva de novo — as velocidades e `skills[]` por `MatchSession.deriveCheck`, os testes que
  a resolução lê por `MatchSession.ResolveTurn` (`drawShortDice`, no endereço do `edit_action`).
  **Todo comando que muda um viés resolve sob a trava de escrita** (`PeekTurnResolution`, a leitura
  de leitura, loga em vez de rolar). A edição do mestre sozinha não tira dado: um teste que
  ninguém lê não ganha dado.
- **Falha automática.** Um `autoFail` de status (sentido anulado, Atordoado, Inconsciente, Morto)
  faz `Derive` devolver `Total 0`, `AutoFailed`, sem dados lidos nem pedidos e sem crítico.
- **`RollCondition` é a struct do mestre**: `Bias` = dados; `Modifier` = ajuste manual
  (*"+3 porque teve criatividade estratégica"*).

⚠️ `docs/game/dados.md` foi corrigido nesta sessão; a implementação precisa bater com ele.

### Efeitos de status na rolagem e a morte

O desenho completo está em [`status-effects.md`](status-effects.md) (seções *Rolagens* e *Morte*);
aqui, o que o motor de combate precisa saber:

- Quem testa tem os **efeitos de status** lidos por `statuseffect.RollEffectOf(effects, Test)`;
  `ResolveInput.Effects` os entrega ao resolvedor (acerto: os do **atacante**; reações: os do
  **alvo**) e a sessão os lê nas velocidades e em `skills[]`. É a quarta origem de viés.
- **Domínio → teste** (decisão 3 do plano, pelos conjuntos do `fluxos.excalidraw`): ataque = o
  acerto; defesa = a defesa padrão; **repelir = ataque ∩ defesa, um teste só** (é atacar o
  ataque, e o golpe que você ia dar contra quem te ataca pode virar o repelir sem penalidade;
  travar qualquer um dos dois o proíbe); esquiva = o reflexo (padrão, `dodge`, `closedDodge`,
  escapes) e a evasão; movimento = o `moveSpeed` (o componente de movimento e o segundo teste dos
  escapes, que lê só o movimento — o reflexo do escape lê só a esquiva). A reação padrão **não** é
  interseção: defesa e esquiva, cada uma no seu teste. A velocidade de ação e o dano **não** são
  testes de domínio. A velocidade de uma finta é o próprio teste de Finta, do conjunto de ataque.
- **Um status pesa uma vez só no mesmo teste:** num teste em dois conjuntos (o Repel), um efeito
  que alcança os dois (Visão anulada, Tato no equilíbrio, Lesionado) pesa uma vez, pela parte mais
  forte; efeitos diferentes somam. Detalhe e exemplos em [`status-effects.md`](status-effects.md)
  (*Rolagens*, R1–R5).
- **Guarda aberta na percepção.** A Visão passiva que reconhece uma finta também
  lê a desvantagem da Guarda aberta. A sessão conserva os dados da primeira leitura
  com viés e só completa os que faltarem. Veja [percepção](skill-tests.md#percepção-por-ficha).
- **Escape (provisório):** Caído e Guarda aberta põem desvantagem nos **dois** testes de cada
  escape. TODO até o redesenho do movimento; "rolar sem penalidade" é só um ponto possível dele
  (spec §16.4 itens 33 e 37), não regra.
- **Morte:** o fechamento do turno (`closeOpenTurn`) aplica o dano, depois `applyDeaths` aplica o
  `dead` a quem terminou **abaixo** do mínimo da barra (um além do máximo negativo), antes de o
  próximo turno abrir. O cálculo do turno aberto só avisa o mestre (`CharacterResult.Dies`).

## Economia de turno — duas barras

Cada personagem tem **duas barras independentes**: `actionSpeed` (ataque, item, habilidade) e
`moveSpeed` (shift, dash, salto, rolamento).

**Um movimento puro não tem `actionSpeed`** (2026-11-06, D1): só rola/deriva `Speed` (Legerity) a
action que cobra a barra de ação (`Action.ChargesActionBar()` — `Bars()` contém `action`): ataque,
interação, finta, habilidade, repelir ou movimento+ataque — e defesa/esquiva quando **declaradas
como ação** na fila. Uma reação de esquiva (`dodge`, `closedDodge`) ou a reação padrão (`default`)
tem `Bars()` vazio e não carrega Legerity. Um movimento puro e um escape só de movimento
(`closedEscape`) carregam `speed.rollCheck` vazio (sem perícia, sem dado, resultado 0); o mapper
não carimba Legerity neles, `rollActionDice` não rola e `deriveSpeeds` não deriva. Editar a
condição `speed` de uma action assim dá `ErrConditionTargetMissing`. A reserva do duelo
(repelir/aparar) é lida na derivação do `actionSpeed` e simplesmente não se aplica.

**Free ordena pela mesma velocidade do combate** (D2): `Action.OrderSpeed()` = menor `SpeedOn(bar)`
sobre `Bars()` (0 sem barras) — o mesmo critério de `reactionKey`. `PriorityQueue.ExtractMax` usa
essa chave; empate, quem entrou primeiro.

### A chave de prioridade

**A velocidade que rolou e a posição na fila deixaram de ser a mesma coisa.**

> **chave da n-ésima ação de um personagem = saldo anterior + média(velocidades reais até n) − (n−1) × preço**

No exemplo canônico (p1=20, p2=23, p3=11, preço=11, segunda rolagem de p2 = 17):

| | n | média | chave |
|---|---|---|---|
| p2, 1ª | 1 | 23 | `23 − 0×11` = **23** |
| p1, 1ª | 1 | 20 | `20 − 0×11` = **20** |
| p3, 1ª | 1 | 11 | `11 − 0×11` = **11** |
| p2, 2ª | 2 | `(23+17)/2` = 20 | `20 − 1×11` = **9** |

Ordem: **p2 → p1 → p3 → p2**. A segunda ação de p2 **rolou 17 e entra na fila em 9** — um
número que não existe dentro da action. Ele nasce de estado do personagem: a média do round,
quantas ações já foram tomadas, e o preço.

A chave usa as velocidades reais. O portão e a liquidação desconsideram a parcela
negativa de um status persistente ou ajuste do mestre, inclusive em movimento. Com 12 guardados,
velocidade −4 por Debilitado e preço 12, a chave é 8. O personagem paga 12 e fica com 0.
Com 24 guardados, após a mesma ação, uma segunda de velocidade 10 tem chave
`24 + média(−4, 10) − 12 = 15`. O saldo depois das duas é `24 + média(0, 10) − 24 = 5`.
`OrderAdjustment` conserva a diferença da soma para ordenar a fila real e a simulada.
A Carga continua atrasando a chave.

⚠️ **Consequência estrutural: a fila não pode guardar a chave.** `PriorityQueue` ordena hoje
por `Action.Speed.Result`, um valor guardado. Mas a chave muda quando o personagem manda outra
ação (a média se move), e um heap não suporta re-chaveamento de item já inserido — quebra em
silêncio. **A chave passa a ser calculada na hora de escolher o próximo.** Com uma mesa de 4 a
6 personagens, varrer a lista custa menos que manter heap — e o `ExtractByID` já varre
linearmente, então o heap nunca pagou o próprio custo.

### Fechamento do round, por barra

```
piso  = max(1, ⌈maior velocidade ÷ 4⌉)
preço = menor velocidade declarada que alcança o piso
se agiu      saldo = saldo anterior + média das velocidades usadas − quantidade de usos × preço
se não agiu  saldo = saldo anterior + min(preço, velocidade própria)
saldo_final = min(saldo, preço)
```

- **A média não arredonda.** Ela é guardada com a fração (`float64` no código): truncar seria
  escolher uma política de arredondamento que a regra não pede, e a diferença se acumula ao
  longo dos rounds pelo carry. O exemplo canônico continua dando inteiro exato.
- **A média é por round**, e conta **só as ações que efetivamente agiram**. Uma ação enviada
  mas que não coube no round pertence ao round seguinte e **não entra na média deste**.
- **Preço do round** (`ActionBarCoast`). Cada barra considera as declarações que a usam,
  inclusive as adiadas. A maior velocidade define o piso. Só as velocidades iguais ou
  superiores ao piso disputam o mínimo. Se todas forem zero ou negativas, o motor mantém
  o preço mínimo de 1. Sem declarações, a barra continua sem preço.
- **Carry-over** atravessa para o round seguinte, como crédito ou débito, limitado ao teto.
- Quem não agiu usa a velocidade da próxima ação pendente naquela barra, mesmo sem saldo.
  A prioridade considera as duas barras de uma ação combinada antes de liquidar qualquer uma.
  Uma simples de chave 2 vem antes de uma combinada de chaves 3 e 1. A primeira limita o
  crédito de ação a 2 e a combinada limita o de movimento a 1.
  Sem declaração, usa a passiva da ficha com os status no fechamento. Para ação vale Ligeireza
  e para movimento vale o `Brake` passivo do shift. O limite considera penalidades numéricas
  como a de Debilitado. Como o fechamento não rola dados, a desvantagem de Lento sozinha
  mantém o valor base. A passiva só limita o crédito e nunca compõe o preço. Sem preço,
  o saldo fica como estava.
- **Velocidade própria na espera.** A passiva, um status ou um ajuste do mestre podem deixar
  a velocidade em zero ou abaixo. Nesse caso o crédito é zero. Quando o status sai,
  a sessão deriva de novo a velocidade da pendente
  com os mesmos dados. A penalidade de aparar ainda pode deixar dívida uma vez. Com −14 sobre
  10 e preço 12, o saldo vai a −4, depois 6, e o portão abre com 16. Com +3 de repelir sobre
  2 e preço 20, os saldos são 5, 7, 9 e assim por diante até a ação abrir com 21 no nono round.
  Se um status já reduziu a velocidade a −4 e o aparar cobra 14, só esses 14 geram dívida.
  A projeção com os mesmos dados sem o ajuste isola a parcela de uma vez, inclusive em críticos.
  Só a declaração que determinou o crédito pode consumir o ajuste na espera. Se outro golpe
  abrir antes, vale a regra de perda de `ModifierLedger.Act`. Cancelá-lo não gasta o bônus.
- **Visão do saldo.** A fila continua privada, mas o crédito da pendente depois do fechamento
  pode mostrar sua lentidão. Sem declaração na barra, só o mestre e o dono usam a
  passiva da ficha. O saldo do dono segue o preço que ele vê, inclusive quando um
  segredo de outro personagem faz esse preço divergir do real.
  Para os outros, `PublicBalance` acumula um preço a partir do saldo público anterior, com teto
  e dívida. A sessão também escolhe a pendente que limita a espera com os dois saldos
  públicos. Uma simples de 6 e uma combinada de 7/7 podem trocar de lugar quando a
  passiva da ficha muda. Reusar a escolha real revelaria essa diferença.
  Cada `barAccount` gasta o bônus do repelir na declaração que o usa e avalia
  sua validade pelo próprio portão. Se a penalidade de aparar reduz uma combinada
  de 10/10 em 14, a espera a preço 12 deixa −4 em ação e 10 em movimento.
  Só a conta real altera a fila, a ordem, a cobrança e as ações do mestre.
- Com velocidades 1, 10, 12 e 13, o piso é 4 e o preço é 10. Quem espera com velocidade 1
  acumula 1 a 9 e age no décimo round. O preço também seria 10 sem essa declaração.
  Um quinto declarante de velocidade 4 passa pelo piso e baixa o preço para 4.
- **Agir de novo sempre acontece** quando há saldo — o que a segunda rolagem decide é o custo
  posterior. Uma rolagem fraca puxa a média para baixo, atrasa a própria segunda ação dentro
  do round e pode deixar débito para o seguinte.
- **A recalculação é forward-only.** A primeira action já aconteceu; o que a média move é
  apenas a posição da segunda na fila.

### O preço congela na primeira ação aberta

Na primeira abertura, cada barra com declarações congela o preço calculado com a ação que vai abrir
ainda na fila. O piso só filtra a escolha do preço. A chave e a média usam as velocidades reais.

**Declaração no meio do round.** A ação entra com a velocidade rolada e pode ser a próxima
a abrir. Cada barra já congelada conserva seu preço. Na que ainda não congelou, a declaração
participa do cálculo provisório deste round. Se continuar pendente na virada, participa também
do próximo. Para quem não agiu na barra, a próxima pendente substitui a passiva no limite
do crédito, mesmo que tenha chegado depois do congelamento.

**Quem não alcança o preço** com saldo anterior mais velocidade espera com a rolagem intacta.
A dívida continua valendo. Se ninguém puder pagar antes da primeira abertura, vale
a prioridade entre as ações com velocidade positiva em todas as barras que usam.
Se todas estiverem travadas, nenhuma abre. Depois da primeira vale o portão normal.

#### Preço provisório

Antes da primeira abertura a barra ainda não tem preço, mas o preço que vai congelar já é
calculado pela mesma regra de seleção (só disputado). Essa conta é uma
função só de leitura, usada tanto pelo congelamento (`RoundScheduler.FreezeAt`) quanto pela projeção (que a
publica como **preço provisório**). A projeção pontua a barra não congelada contra o provisório
— chave e portão — então a ordem publicada ao mestre é a que a mesa vai jogar se nada mais
chegar (F5 do spec `2026-11-04-live-bars`). `OpenNextAction` e `PullAction` calculam o provisório antes de abrir e só congelam **depois** que uma ação de fato abre (o provisório entra na seleção por `ScheduleInput.Provisional`); um comando que falha antes não vaza preço.

#### Saldo ao vivo

`BarEconomy.Balance(carry, velocidades, preço)` é o saldo sem teto: `carry + média − n × preço`;
sem preço (nem congelado, nem provisório) é o próprio carry. O teto só vale no fechamento, em `CloseBalance` e `IdleBalance`.
No wire, `actionBalance`/`moveBalance` é esse saldo ao vivo (para o mestre, as velocidades
contadas são as que agiram **mais só a próxima pendente**; para o jogador, só as públicas); o carry vai em
`actionCarry`/`moveCarry`.

> Decisão do dono do produto, pela simplicidade: *"uma action que chegue depois com valor
> menor poderia simplesmente não ter custo suficiente pra agir neste turno, então esse valor
> seria um acúmulo para o próximo. Não teria problema algum nisso."*

Descartadas: preço dinâmico que só cai, e recálculo retroativo de tudo. Ambos fariam o mesmo
round cobrar valores diferentes de pessoas diferentes, ou reordenar o que já foi jogado — o
que já havia sido rejeitado antes.

**Corolário:** se depois de pagar o saldo ficou abaixo do preço, a próxima ação que o
personagem mandar **já pertence ao round seguinte**.

### Modificadores: o que cada um modifica, e contra quem

O sistema tem **mais de um tipo de reserva acumulada**, e por isso o `Modifier` precisa dizer
duas coisas que hoje não diz:

```go
type Modifier struct {
    Amount    int
    Bias      int
    Applies   Dimension    // ← novo: actionSpeed | dodge | …  o QUE ele modifica
    Source    Source       // system | master
    Against   Scope        // ← muda: todos | apenas X | todos MENOS X
    ExpiresAt Lifetime
    Reason    string
}
```

**`Applies`** existe porque a reserva do duelo (repelir/aparar) modifica `actionSpeed`,
enquanto a da esquiva fechada modifica **esquiva**. Sem esse campo o ledger não consegue
segurar as duas.

**`Against` deixa de ser um ponteiro** (`nil` = todos, senão um alvo). Falta a terceira forma:
**todos menos X** — que é exatamente o que a esquiva fechada produz, um bônus contra
*terceiros*, isto é, contra qualquer um que não seja o oponente do duelo.

### O bônus da esquiva fechada

A rolagem de **Evasão não soma** à esquiva ou ao escape. Ela entra na **lógica de
Desvantagem**: rola-se os dois e vale o **pior**.

> No round disputado, **a diferença vira reserva contra terceiros**. Com Reflexo 18 e
> Evasão 13, valem 13 de esquiva e 5 de reserva. No livre, valem os mesmos 13 de esquiva
> e nenhuma reserva. Isso vale para a esquiva fechada e para o escape fechado.

É literalmente a estratégia do Kuroro: esquivar sem usar o máximo, e guardar a sobra para quem
vier de fora do duelo.

### A cadeia em área — o que passa de um alvo para o outro

**Não há regra rígida: é contextual, e o mestre pode alterar em qualquer ponto.** O que existe
é um **padrão por tipo de reação**, e o mestre sobrepõe quando a cena pedir.

O que a cadeia carrega é o **ataque residual** — o que sobrou do golpe depois de cada alvo.

| O alvo… | O que chega no próximo |
|---|---|
| **Esquivou** | o ataque **cheio**, sem alteração — desviar não gasta o golpe |
| **Repeliu com sucesso** | **nada — o ataque para aqui** |
| **Foi atingido** | reduzido pela **armadura** do alvo atingido |
| **Defendeu** | reduzido pela **defesa da arma** com que ele defendeu |

**Repelir encerra o ataque, mas não cancela as reações seguintes.** Elas **acontecem** — quem
tinha mandado scape se desloca —, só que sem chance de ser atingido. A reação é "desperdiçada"
no sentido mecânico, não no narrativo.

> ⚠️ **O mestre pode permitir que o ataque siga mesmo após um repelir bem-sucedido.** É
> sobreposição de regra padrão, não exceção codificada. ⏳ **Ainda não existe:** nenhum comando
> do mestre muda o desfecho da cadeia (o spec da Fase 5, §2, deixou isso de fora).

**A armadura reduz duas vezes:** para o alvo que a veste **e** para quem vem depois. Vale igual
para o **Nen**, que funciona como armadura — quando existir.

**A defesa da arma só entra aqui.** É neste ponto da cadeia que o campo `Weapon.defense` tem
função: ele reduz o que passa adiante quando alguém defende.

#### Ataque sequencial × simultâneo

O padrão acima descreve um ataque **sequencial**, que atravessa os alvos. Existe outro tipo:
o que **atinge todos ao mesmo tempo**.

No simultâneo, **o ataque não diminui** — todos recebem o mesmo. Mas narrativamente o mestre
**ainda abre um alvo por vez**, para cada um dizer como reagiu. A cadeia continua sendo o
gesto de mesa; só a aritmética muda.

> **Reservar na modelagem.** Isso será uma **configuração do tipo de habilidade**. As
> habilidades especiais **ainda não existem** no sistema e só chegam pós-MVP — mas o modelo do
> ataque precisa nascer com esse eixo previsto, senão a cadeia vira `if` retrofitado depois.

### Quem pode agir — são DOIS porteiros, não um

⚠️ **A chave de ordenação e o porteiro de elegibilidade são coisas diferentes.** A chave diz
**quando** a ação sai; o porteiro diz **se** ela sai. Confundir os dois quebra o exemplo
canônico por uma ação.

| | Porteiro |
|---|---|
| **1ª ação do personagem no round** | a **barra** alcança o preço: `carry + rolagem ≥ preço` |
| **2ª em diante** | o **troco** das que já agiram alcança o preço: `saldo após as anteriores ≥ preço` |

A **chave** — `carry + média(até n) − (n−1) × preço` — **só ordena**. Ela pode ficar abaixo do
preço sem que isso impeça a ação de acontecer.

**No exemplo canônico:** depois da 1ª ação, p2 tem troco `23 − 11 = 12` ≥ 11, então **ganha**
a segunda. Só então ela rola 17, a média cai para 20 e a chave dessa segunda ação fica em
`20 − 11 = 9` — abaixo do preço, e mesmo assim ela acontece, em quarto lugar.

> **A elegibilidade é decidida antes da nova rolagem; a chave, depois dela.** É o que sustenta
> *"agir de novo sempre acontece quando há saldo — o que a segunda rolagem decide é o custo
> posterior"*. **O direito, uma vez concedido, não é revogado** por uma rolagem ruim.

⚠️ **O porteiro da 1ª ação é a barra, não a rolagem crua.** A frase *"só quem rola abaixo do
preço fica de fora"* só é exata quando o carry é zero — isto é, no round 0. Com carry
positivo, um personagem que rolou abaixo do preço **pode ser resgatado pelo crédito**.

### Quando o round fecha

> **O round fecha quando nenhuma action pendente passa no porteiro que lhe cabe.**

Não é "quando as barras acabam". A barra **não zera** — termina em qualquer valor, inclusive
negativo. E não é sobre a chave: uma ação com chave abaixo do preço ainda acontece, se já
tinha passado no porteiro.

Quem não tem ação na fila não segura o round. Ao fechar, o crédito de quem ficou parado
segue o mesmo limite de quem esperou por saldo.

Depois de aberto o primeiro turno, a falta de ações elegíveis fecha o round.
Com todas as ações travadas antes do primeiro turno, a fila e o relógio ficam como estão.
O mestre pode alterar as condições ou receber outras declarações.

### Como o carry-over entra no round seguinte

O saldo que atravessou **soma na barra** do round novo, antes de qualquer pagamento:

> **chave da n-ésima ação = carry + média(velocidades até n) − (n−1) × preço**

Vem do desenho: *"quando um jogador envia sua action, o sistema rola a actionSpeed somada à
iniciativa (ou não), que define o valor da barra"*, e o excedente *"é um bônus que fica na
barra de ação"*. É também o que faz o teto estabilizar em vez de crescer: quem age uma vez
com rolagem 20 e preço 11 leva 9; no round seguinte tem `20 + 9 = 29`, paga 11, sobra 18 →
limitado a 11. Estabiliza.

❓ Derivado, não dito com todas as letras. Vetar em uma linha se o carry não somasse na barra
e servisse apenas para decidir quantas ações cabem.

### Ações compostas (move + attack)

Duas formas, e a escolha é do jogador:

| Forma | Resolução |
|---|---|
| **Duas actions separadas** | cada uma na sua barra, resolvida quando aquela barra chegar. A ordem sai do relógio, não da intenção. Quem quiser ordem garantida **não enfileira as duas de uma vez**: manda o movimento, espera resolver, e só então manda o ataque. |
| **Ação combinada** (cait, arremetida, investida) | **uma action só**, com `Move` e `Attack` preenchidos, que **cobra as duas barras** e acontece **no tempo da mais lenta** |

#### A ação combinada é UMA action

`Move` e `Attack` vivem dentro da mesma `Action`. O mestre **abre uma vez**, e é **um turno
só**. Não existe divisão em duas actions, nem duas entradas na fila, nem aresta de dependência
entre metades: a modelagem foi construída para haver uma action, e o movimento mora dentro dela.

**Ela ocorre no instante da metade mais lenta.** As duas velocidades continuam gravadas na
action — `Speed.Result` para a barra de ação, `Move.FinalSpeed` para a de movimento — e as duas
barras são cobradas. O que a combinação decide é apenas **quando** a action acontece:

```
chave da ação combinada = min(chave na barra de ação, chave na barra de movimento)
```

Como a chave maior age primeiro, o `min` é a mais lenta. Se o personagem é rápido de mão e
lento de pé, o golpe espera o pé; se é o contrário, o deslocamento fica "atrasado" até a vez do
ataque.

**Ela só age se passar no porteiro das duas barras.** Cobra as duas, então precisa poder pagar
as duas. Uma investida cuja barra de ação não alcança o preço fica de fora do round inteira —
não só o ataque. O contrário deixaria um personagem sem barra de ação atacar de carona no
movimento, e a economia deixaria de valer.

> Racional do dono do produto: *"um round é praticamente todo mundo agindo ao mesmo tempo. A
> resolução das actions é discreta, mas estamos numa simulação muito mais próxima da
> dinamicidade de uma batalha real. Na prática o personagem ainda está deslocando naquele
> slot e preparando seu ataque, na iminência de atacar."*

Vale igual para **cait**, **arremetida** (1 slot) e **investida** (2+ slots).

Decisão registrada: **não modelar as variações internas do cait** (atacar antes/durante/
depois). Quem quer controlar a sequência usa duas actions separadas.

#### ❌ Descartado: duas resoluções com aresta de dependência

Uma versão anterior desta seção dizia *"duas resoluções, com aresta de dependência"* e
*"não é no tempo da mais lenta"*: cada metade resolveria no seu próprio tempo, com outras
actions podendo cair entre elas. **Está descartado**, por decisão do dono do produto:

> *"eu tinha conversado a respeito de não ter problema uma investida poder ocorrer com um delay
> entre o movimento e o ataque... mas essa solução é ruim, então é melhor que ocorra no pior
> tempo de action mesmo."*

A complexidade técnica não se pagava — duas resoluções de uma action só significam dois turnos
carregando a mesma `Action`, e a tabela `actions` é chaveada pelo UUID da action. O ganho de
fidelidade era pequeno perto disso.

### Action enviada no meio do round

Uma action enviada durante a rodada **entra na fila com a actionSpeed que ela rolou**, mesmo
que esse valor seja maior que o de actions que **já foram resolvidas** naquele round. O
sistema **não** tenta reordenar retroativamente.

> *"Eu nunca tinha conseguido amarrar isso... acho que o ideal é ignorar e simplesmente
> enfileirar a action dele com a actionSpeed que ele obteve mesmo. Pelo que definimos sobre o
> mestre antecipar uma action, também não teria problema ficar na ordem 'errada'."*

Consistente com o `pull_action`, que já quebra a ordem por decisão do mestre.

❌ **Descartado:** o desenho antigo previa *"se o mestre abrir qualquer action do próximo
turno, as do turno atual são movidas para o próximo"*. Isso **nunca chegou ao código** e fica
descartado — o receio que o motivava foi resolvido aceitando que a ordem do round não é
garantia forte. **O histórico não necessariamente terá as actionSpeeds em ordem, e tudo bem.**

### Movimentos empilhados (2026-11-06, D3–D6)

Spec `docs/superpowers/specs/2026-11-06-stacked-moves-design.md`. Os movimentos de
um mesmo personagem respeitam a ordem de chegada. Isso inclui as imitações.
A origem do próximo deslocamento e o cancelamento em cascata seguem apenas
os movimentos que deslocam a peça.

- **Empilhar (D3).** Em `MatchSession.EnqueueAction`, `stackOnChainTail` liga os
  movimentos reais de um personagem. O novo recebe em `Move.StackedOn` o id do último
  em ordem de chegada (`MoveChainTail`) e `Move.From` = o `Position` dela (cópia). Sem movimento
  pendente antes, `From` fica a casa da peça, que a Room pôs. Só movimentos (puros ou combinados);
  uma action sem `Move` não empilha nem quebra a cadeia; um movimento que já abriu não é mais fim de
  cadeia. A Room faz a checagem de parede do enqueue a partir do mesmo fim de cadeia, na mesma seção
  crítica (`enqueueRefusalLocked`, sob `r.mu` de escrita com o `Execute`).
- **Bloqueado (D4).** `Action.IsBlockedIn(pending)` consulta os movimentos
  anteriores do mesmo ator na fila em ordem de chegada. Se um movimento de 14
  veio antes da finta de ataque com movimento 12/16, o 14 abre primeiro. A
  imitação também segura um movimento posterior. `RoundScheduler.best` (logo `SelectNext`, `AnyEligible` e
  `ProjectRound`) pula os bloqueados — na projeção, "pendente" é o que a simulação ainda não
  escolheu, então um anterior adiado adia o empilhado e um anterior escolhido o libera; o Free
  (`PriorityQueue.ExtractMax`/`Peek`) também. `PullAction` de um bloqueado responde
  `ErrStackedOnPending` antes de fechar turno ou congelar preço. **Sem penalidade nova:** aberto o
  primeiro, o segundo é chaveado com a velocidade dele já em `acted` (`BarEconomy.Key`) — o atraso é
  o preço que o primeiro paga. `ProvisionalPrices` conta o bloqueado como qualquer pendente.
- **Cancelar (D5).** `CancelAction` devolve a pedida e depois `stackedAfter` (as dependentes,
  transitivas, em ordem de cadeia); cada uma sai por `dropFromQueue` (fila + `discardEdits`); a marca
  da troca é uma só. A Room grava uma linha de `cancelled_actions` e manda um `action_cancelled` por
  action (`holdCancelledActionsLocked`/`announceCancelled`), depois um `bars_updated`.
- **Reação (D6).** `BestPendingFor` só considera os desbloqueados (fallback: qualquer pendente na
  barra). `consumePendingFor` escolhe tudo antes de tirar qualquer coisa da fila, em duas passadas
  de `RoundScheduler.BestPendingWhere` (bloqueado sempre medido contra a fila inteira): primeiro o
  melhor desbloqueado em cada barra que a reação cobra; depois, só nas barras vazias, o fallback,
  que pula o que está empilhado (transitivamente) num já escolhido por ela — um bloqueado cujo
  anterior ela não consumiu ainda vale (repelir sobre puro → combinado consome o combinado). Então,
  para cada consumido com dependentes: se a reação vai para o mesmo `Position` (`samePlace`, o
  teste de `sameMoveAsQueued`), o primeiro dependente passa a apontar para o `StackedOn` do
  consumido e todos ficam poupados; senão caem pela cascata do D5 (nunca um poupado nem um
  consumido) e voltam em `AttachReactionWithCancels` — a Room grava e anuncia como no cancelamento
  (`cancelledBy` = quem reagiu). A reação gasta um movimento da cadeia; a cascata não marca a
  Desvantagem de troca. O re-apontamento não é anunciado: o cliente lê um `stackedOn` cujo alvo
  não está pendente como "não empilhado".
- **Wire.** `move.stackedOn` (actionwire, omitempty) chega ao mestre e ao dono; `ProjectAction` o tira
  de terceiros. Gravado com a action (`actioncodec`, chave `stackedOn`, `omitzero`).
- **Deslocamento relativo.** Depois de empilhar, `captureMove` fixa o vetor de cada trecho em
  passos entre centros vizinhos (lado do quadrado ou raio do hexágono × √3). `RebaseMoves`
  projeta a fila a partir da peça atual, inclusive após arrasto, fuga ou troca de mapa. Na abertura
  `ProjectMove` parte da casa real e a sala revalida o caminho. A conversão usa
  `SlotCenterToLocal` e `LocalToSlot` na grade normalizada, sem rotação ou inclinação da tela.
  Trocas sucessivas nunca acumulam arredondamento. Sem peça ou sem destino válido não se move.
  A projeção no fio está em [pending_moves](../api/match-combat-ws.md#pending_moves-servidor--mestre-e-dono).

### Encerrar o turno com reactions pendentes

O mestre **nunca fica travado**. Se encerrar com reactions enviadas mas não abertas, elas
**entram no cálculo normalmente** — o jogador não é punido mecanicamente — mas perdem o
momento de narrar.

Requisito de interface: o sistema **confirma com uma mensagem explicando o que vai
acontecer** antes de encerrar nessa situação.

### Requisito de front — rascunho da action

Para o padrão "mando o movimento, espero, depois mando o ataque" ser usável, o front
**precisa preservar o rascunho** da configuração:

- Ao fechar a bottom sheet, a habilidade/arma selecionada **mantém** a configuração deixada,
  incluindo o alvo.
- Trocar de alvo ou de habilidade dentro da bottom sheet **migra** a configuração para o novo
  alvo/habilidade, em vez de resetar.

O alvo é escolhido clicando no personagem no campo — é isso que abre a bottom sheet. Alvo e
habilidade são ambos **configuração da action**.

### Movimento: como a velocidade nasce e se acumula

> Escrito para **não precisar ser explicado de novo**. Quando a fatia de movimento for
> implementada, referencie esta seção.

#### `Velocity` é um vetor; `Speed` é o escalar dentro dele

Já existe em código, e foi preparado exatamente para isto:

```go
// internal/domain/match/entity/action/velocity.go
type Velocity struct {
    Speed         float64 // o escalar — a velocidade de deslocamento
    DirectionPlan float64 // ângulo no plano (graus)
    DirectionAlt  float64 // ângulo vertical (graus) — saltos, voo
}
```

`CharacterStatus` carrega esse vetor. Os **dois ângulos** existem porque o movimento não é só
no plano: saltos e voo usam o vertical.

⚠️ **Não confundir com a perícia.** `action.Velocity` (este vetor) está **correto**. O que
está errado é `enum.Velocity`, uma `SkillName` — ver a nota de renomeação abaixo.

#### Todo movimento começa como Shift ou Dash

| | Perícia | Rola? |
|---|---|---|
| **Shift** — deslocamento controlado | `Brake` | não — valor passivo |
| **Dash** — arrancada | `Accelerate` | sim |

#### As transições não são simétricas

- **Shift → Dash**: basta enviar a próxima move action como Dash. O personagem acelera. Sem
  teste.
- **Dash → Shift**: exige um **teste de Brake**, e **o sistema o insere automaticamente** —
  o jogador não pede. Vale igual para **mudar de direção durante uma corrida**.

O motivo é físico: sair da inércia é uma escolha; interrompê-la ou desviá-la é uma disputa
contra a própria velocidade que você já carrega.

#### `Charge` acumula na `Speed`

O personagem pode **continuar acelerando**. Isso usa a perícia `Charge`, que **acumula na
velocidade** — a `Speed` sobe acima do que a perícia base entregaria numa arrancada só.

#### ⭐ Depois que o movimento começou, quem manda é a `Speed`

Este é o ponto que muda a implementação:

> Assim que o personagem está em movimento, a velocidade da move action **deixa de ser o
> teste de `Accelerate` ou `Brake`** e passa a ser **o resultado produzido pela aceleração —
> a própria `Speed` com que ele se desloca.**

Ou seja, há dois regimes:

| Momento | O que alimenta a velocidade da move action |
|---|---|
| **Iniciando o movimento** | o teste — `Accelerate` (dash) ou `Brake` passivo (shift) |
| **Já em movimento** | a **`Speed`** acumulada em `CharacterStatus.Velocity` |

E é por isso que `Charge` importa: ele empurra a `Speed`, e a `Speed` é o que passa a contar.

> ❓ O dono do produto escreveu "actionSpeed" ao descrever isto. Registrado como a velocidade
> da **move action** — a barra de movimento —, porque todo o contexto é deslocamento.
> Corrigir em uma linha se a intenção era a barra de ação.

#### ✅ Renomeação feita: `enum.Velocity` → `Quickness` (Fase 3)

Sob Agilidade existem **`Accelerate`, `Brake` e `Quickness`** — começar um movimento, interrompê-lo,
e o jogo de pés que move o personagem dentro do slot. A terceira se chamava `Velocity`, o que a
nomeava por uma grandeza em vez de pelo que ela testa, e colidia com `action.Velocity`, o vetor
de movimento, que é outra coisa e **continua como está**.

Alcance do que foi renomeado: o enum e seu valor serializado (`"Velocity"` → `"Quickness"`), 12
ocorrências em `character_class_factory.go`, o modelo e as queries do gateway
(`VelocityExp` → `QuicknessExp`, coluna `velocity_exp` → `quickness_exp` via
`migrations/20260818000000_rename_velocity_to_quickness.sql`), e as três chaves `velocity` no
front, que lê o nome serializado em minúscula — PR próprio no repo React.

### Escala das duas barras

`moveSpeed` e `actionSpeed` estão **na mesma escala** — ambas são `perícia + 2 D10`. A frase
do desenho sobre "quantos slots o personagem percorre" significa *por espaço de tempo*: mais
moveSpeed = mais rápido = mais slots ao longo dos turnos. **Distância é derivada; a barra é
tempo.** Logo o relógio único compara valor com valor, sem conversão.

⚠️ **Dois custos diferentes, não confundir:**

| Custo | O que é | Subtraído de |
|---|---|---|
| `ActionBarCoast` | menor velocidade da barra que alcança o piso | da **barra** |
| `actionCoast` | vem do **Peso Excedente** (carga além do peso do personagem) | da **actionSpeed** da própria action |

A actionSpeed final ainda soma `moveSpeed` em arremetida/investida, e sofre cálculo
trigonométrico sobre o vetor `targetSpeed` quando o alvo está em movimento.

Sem saldo anterior, uma primeira ação com o dobro do preço deixa saldo para outra.

**Cada barra tem o seu próprio preço**, calculado separadamente — mas as duas correm num
relógio só. Decidido; não reabrir.

## Ciclo de uma action

```
enviada → validada → dados sorteados → enfileirada por actionSpeed
   → mestre abre (fecha o turno anterior)
   → mecânica pública, resultado só para o mestre; dono narra
   → alvos reagem
   → mestre abre cada reaction, uma por vez; dono narra
   → colisão recalculada a cada reaction
   → mestre encerra o turno → resultado aplicado e publicado
   → turno vai para o histórico
```

- **Não há confirmação de action.** Abrir vale como aval; editar recalcula e reavisa.
- **Depois do round 0 não existe fase de coleta.** A fila é permanentemente viva.
- **Só o mestre é notificado** de que alguém enfileirou uma action. A fila é secreta; a barra
  e a ordem são públicas.

### Resolução com vários alvos é uma cadeia

A colisão **não** é `f(action, reactions[])`. O estado do ataque sai alterado de cada
resolução e entra na próxima:

```
ataque₀ → resolve(alvo A) → ataque₁ → resolve(alvo B) → ataque₂ → …
```

As reactions chegam ao mestre ordenadas por actionSpeed, mas **ele abre na ordem que quiser —
e isso muda o resultado**. Não é preferência de ritmo: é a única ordem que o motor consegue
calcular, e é poder de jogo que a interface precisa tornar visível.

`ProjectResolution` lê os resultados na ordem dessa cadeia. `ReactionStopsAttack` em um
alvo alcançado identifica quem repeliu. `AttackStopped` marca os alvos seguintes.
`Viewer.SawAttackerAtOpen` guarda a percepção do autor na abertura, antes de cortar
resultados de reações ocultas. A percepção de quem repeliu vem de `HiddenReactions`
pelo `ReactionID`, mesmo quando a ficha estava Escondida ao entrar na mira.
Quando o leitor não percebe o atacante nem quem o repeliu, os alvos seguintes saem da cópia dele,
inclusive seus golpes e fugas. A lista gravada conserva a ordem, e o histórico recupera
`AttackerID` da ação do turno. A regra de percepção está no [contrato do combate](../api/match-combat-ws.md#6-resolution_updated-tem-dois-eixos).

## Reações

**Passiva é grátis; ativa custa a action.**

| Situação | Efeito |
|---|---|
| Esquiva por reflexo, defesa padrão | passivas, sem custo. Ordem: esquiva → (se falhar) defesa |
| Reação ativa **sem** action enfileirada | a reaction **é** a action |
| Reação ativa **com** action enfileirada | **Desvantagem**: rola de novo, vale a pior das duas velocidades |
| Reação ativa de quem **cancelou** uma action nesta rodada (Race) | **Desvantagem**, igual à troca: `swapMarks` marca o personagem com o id da rodada; `swapBias` lê `-1` até a rodada fechar. Marca + consumo = uma Desvantagem só |
| Action declarada por quem cancelou nesta rodada (Race) | `EnqueueAction` deriva `actionSpeed`/`moveSpeed` com `systemBias -1`; acerto, esquiva, defesa e dano não são lidos pelo viés |

⚠️ Na conversão action→reaction **não há média** — há Desvantagem. Média é para múltiplas
actions no round; Desvantagem é para *trocar* o que se ia fazer.

**Três desfechos do lado do alvo:**

| Situação | Motor |
|---|---|
| Não envia nada (ou estoura o timer) | aplica os padrões |
| Envia "não fazer nada" | recebe o ataque **cru**, sem esquiva nem defesa |
| Envia reaction | colide |

**Escapar abre mão da defesa padrão** — falhou, toma dano cheio. Só o **escape defensivo**
mantém a rede de segurança.

**Custo por barra:**

| Reação | actionSpeed | moveSpeed |
|---|---|---|
| Esquiva por reflexo, defesa padrão | — | — |
| **Escape padrão** / escape defensivo | ✔ | ✔ |
| **Escape fechado** | — | ✔ |
| **Esquiva fechada** | — | — |
| **Repelir** | ✔ | — |

É aqui que as variantes fechadas se pagam: feitas no instante exato, sem abrir guarda, elas
devolvem a barra de ação.

⚠️ **Condicionado à postura — quando postura existir.** O desconto do escape fechado
(consumir só a barra de movimento) passará a exigir **postura evasiva**. Enquanto a regra de
posturas não existir, o desconto **vale sem essa condição**.

### A escada de resultados

O patamar de **10** é o padrão do sistema, mas **não é universal**. A razão é de design:
*"deve ser mais fácil aparar do que acertar o alvo — este sistema já é muito punitivo."*

No repelir, a margem é o total de Repelir menos o acerto do ataque. Quem empata ou
supera o acerto interrompe o golpe. Falta de 1 a 9 apara e conserva a transmissão reduzida ao próximo
alvo. Nos dois casos o dano local é zero. Falta de 10 ou mais deixa o golpe entrar inteiro,
sem modificador. O patamar negativo continua respeitando `MatchRules.LadderStep`.

Em round disputado, depois de repelir ou aparar, calcule
`saldo = margem + velocidade de quem repele − velocidade do atacante`.
Use a velocidade de ação atual de cada lado, inclusive edições. A chave da fila, a média,
o movimento e a velocidade do golpe carregado não entram. Saldo positivo vira bônus com
`MadeWith` e `ScopeOnly`, negativo vira penalidade com `ScopeAnyone`, zero não gera entrada.
Exemplo com velocidades 21 contra 24 e acerto 20, um repelir 25 dá +2 e um 22 dá −1.
O fechamento grava uma vez e refaz a ordem antes de escolher a próxima ação.

**O bônus do repelir e a penalidade do aparar são de `actionSpeed`, nunca de acerto.**

⚠️ **Isso vale para o acúmulo do duelo, não é lei global do sistema.** Uma versão anterior
generalizava para "todo bônus acumulado é de actionSpeed" — **falso**. Existem outras reservas
com outra natureza; a da esquiva fechada é de esquiva. Cada modificador diz o que modifica.

Disso emerge a mecânica de
duelo sem ninguém programar duelo: dois personagens que se enfrentam aceleram um contra o
outro e passam a trocar golpes mais rápido que o resto da batalha.

### Até quando vale um modificador do duelo

Regra do dono e da PO (2026-12-19; a regra de jogo está em
[`reacoes.md`](../../game/combate/reacoes.md), "Até quando valem"). O bônus do repelir, a
penalidade do aparar e a reserva da esquiva fechada são **do personagem que os ganhou** e são
mecânicas do **fluxo disputado**: valem até o próximo ato dele que os gasta, ou até o fluxo parar
para ele. Os três nascem `match.LifetimeNextOwnAct` (`next_own_act`). Não há relógio nem contagem
de turnos da partida: quem os tira são as operações do `ModifierLedger`, chamadas pela sessão.

**O ato do dono (`ModifierLedger.Act`).** Cada ação ou reação dele vira um `match.OwnAct`
(`match.OwnActOf(a, speedTargets(a))`, `internal/domain/match/own_act.go`): se cobra a barra de
ação, se é **neutra** (`default`, `dodge`, `closedDodge`, `nothing`) e o **golpe** dela
(`Strike`: um ataque, com `Attack.Weapon` e os alvos; um repelir, com `Repel.Weapon` e o autor do
ataque repelido). `Act` decide entrada por entrada:

- **O bônus do repelir é um bônus de fluxo** (dono, 2026-12-19): nasce com `Modifier.MadeWith`
  (`resolveRepel` guarda a arma declarada). É **usado** só por um golpe contra o
  repelido (`Against.AppliesToAny`) com a mesma arma. `MadeWith.Same` trata `nil` e `Fist` como
  mãos nuas. O bônus é **mantido** pela finta ou por um ato neutro (ambos marcam "agiu")
  e **perdido** por qualquer outro — sai do
  ledger sem entrar no livro gasto, então nunca conta no ato que o perdeu. Vários bônus são
  classificados um a um. `MadeWith` é o ponto de extensão das habilidades (o bônus seguir a
  habilidade antes da arma): hoje só tem a arma.
- **A penalidade e a reserva** seguem como antes: gastas pelo ato que cobra a barra de ação; o que
  não cobra só marca "agiu".

A ação age quando o mestre a abre (`OpenNextAction`/`PullAction`, logo depois de a ação abrir); a
reação, quando é anexada (`AttachReactionWithChain`, logo depois de
`deriveSpeeds`/`chargeReactionBars` — a velocidade dela já os leu). Cancelar ou adiar uma ação
não conta como agir. Se a ação gerou crédito de espera, `SpendWaitingSpeed` já consumiu o
ajuste de velocidade aplicável, sem gastar a reserva da esquiva. A ação da fila que uma reação
consome sai junto com a reação, que é o ato
(um `closedEscape` que consome "andar + atacar o repelido" perde o bônus). O ato **continua lendo
o que usou**:
a sessão guarda o livro gasto por id do ato (`MatchSession.spent`, limpo no fechamento do turno), e
`deriveSpeeds` e o resolvedor (`ResolveInput.ActLedgers`, por id de reação) o leem no lugar do
livro vivo — uma fuga padrão contra um terceiro gasta a reserva e ainda esquiva com ela.

**Contra quem.** A velocidade de uma ação é lida contra **o conjunto** dos alvos
(`RollInput.AgainstIDs`; `Scope.AppliesToAny`); numa reação, mais o autor da ação a que ela
responde. O bônus (`ScopeOnly(repelido)`) conta se o repelido está entre eles — um ataque em área
que o inclui conta — e o golpe é com a arma dele. A penalidade (`ScopeAnyone`) conta sempre. A
reserva (`ScopeAllBut(atacante)`) segue lida em toda esquiva contra quem não é aquele atacante,
reação padrão e esquivas livres inclusive (R1, confirmado pelo dono).

**Uma ação na fila** lê `ModifierLedger.ViewFor(OwnActOf(a, …))` (em `ledgerFor`): o ledger vivo
sem os bônus de fluxo que ela não usaria. Só a que vai usar o bônus o carrega na velocidade.

**A reação padrão sentada** pelo sistema não passa por `Act`: não mexe em nada e não conta como
agir.

**Na fila, a tempo.** O bônus nasce no fechamento do turno (`applyResolution`, com
`AddEarned(m, turnos do round)`), e a sessão re-deriva **na hora** a velocidade das ações dele que
estão na fila; gastar e sumir também re-derivam. A ação que um status tirou da fila e o desfazer
devolve segue a mesma regra: se os modificadores do duelo do personagem mudaram entre a saída e o
desfazer, ou outro status dele mudou, ela volta re-derivada — nunca com um bônus que ele já gastou (`rederiveIfReadingMoved`; ver
`status-effects.md`). O agendador lê a velocidade na escolha, então a
ordem e o porteiro mudam com ela: é isso que deixa o personagem agir num turno em que não agiria.
Por isso `OpenNextAction` e `PullAction` **fecham o turno antes de escolher** (e de medir o preço
provisório): antes, a escolha vinha primeiro e o bônus nascido no fechamento chegava tarde.

**Sumir quando o fluxo para (`CloseRaceRound`).** No fim de um round **disputado**, some o que ele
não usou se ele **podia agir** e **não agiu nem reagiu** depois de ganhar, por qualquer motivo
(status incluído). "Podia agir" é lido na **barra de ação** (R2, confirmado pelo dono): não podia
se tinha ação na fila que o porteiro recusa, ou se já agiu no round e o troco ficou abaixo do
preço; senão podia (`couldActAtRoundClose`, com o mesmo porteiro do `SelectNext`:
`RoundScheduler.Admits`). O round em que ganhou só conta se **pelo menos um turno abriu depois** (R3,
confirmado pelo dono): quem ganha no último turno, que fecha o round no mesmo `open_next_action`, não teve
janela. O que fica zera a marca e conta o round seguinte do começo.

**Sumir de vez (`DropOwnAct`).** Fim da batalha (`SetRoundMode` de `Race` para `Free`), troca de
cena e fim da partida (`dropDuelModifiers`). A fila é re-derivada **antes** de trocar o regime, para
as velocidades guardarem os dados que já caíram (depois, viraria o valor passivo do livre).

**O mestre vê.** Todo comando que faz nascer, gastar ou sumir (`open_next_action`, `pull_action`,
`close_turn`, `attach_reaction`, `change_round_mode`, `change_scene`) re-descreve ao mestre, em
`action_queued`, só as ações da fila cuja descrição mudou (a sessão junta quem mudou em
`TakeLedgerChanged`/`TurnTransition.LedgerChanged`; a sala compara com o retrato de antes do
comando, o mesmo caminho dos efeitos de status), antes do `bars_updated` que o comando já manda.

**Round livre.** Os modificadores do duelo só nascem no disputado. Na esquiva fechada e no
escape fechado, `dodgeAndReserve` ainda compara Reflexo e Evasão no Livre. Um turno
encerrado no Livre não ganha reserva se a mesa entrar no Disputado depois.

**O regime vale até o fechamento do turno.** Com turno aberto, `SetRoundMode` devolve
`ErrModeChangeWithOpenTurn` nos dois sentidos. A recusa mantém a prévia, sem outro
`resolution_updated`. Com Reflexo 18 e Evasão 13, a prévia e o fechamento dão a mesma
reserva, zero no Livre ou 5 no Disputado.

O fim de um round livre zera a janela do round (`ResetRoundWindow`). Trocar de `Free` para
`Race` no meio do round mantém essa janela.

**Reinício do servidor:** perde-os, como perde as barras e a fila (nada disso é gravado). O
`expiresAt` dos payouts gravados em `turns.resolution` é só registro do histórico.

### O tipo da reação é declarado, não inferido

`Action.Bars()` deriva o custo de **quais componentes estão preenchidos**. Isso resolve as
actions — mover, agir, ou os dois — e **não consegue expressar o catálogo de reações**:

| Reação | Componentes | `Bars()` responde | Deveria responder |
|---|---|---|---|
| Escape padrão | `Dodge{Scape}` + `Move` | `[action, move]` | `[action, move]` ✔ |
| Escape defensivo | `Dodge{Scape}` + `Move` | `[action, move]` | `[action, move]` ✔ |
| Escape fechado | `Dodge{Scape}` + `Move` | `[action, move]` | `[move]` ❌ |
| Esquiva fechada | `Dodge{Close}` | `[action]` | **vazio** ❌ |
| Repelir | não existe campo | `[action]`, por vazio | `[action]` — por acidente |
| Não fazer nada | nada | `[action]` | **vazio** ❌ |

Os três escapes têm **exatamente a mesma forma** e custos diferentes. Nenhuma inferência sobre
campos preenchidos separa os três, porque a informação que falta não está na forma — está na
**intenção do jogador**. E intenção se declara.

**Decisão: a reação carrega o seu tipo.**

```go
type ReactionKind string

const (
    ReactNothing      ReactionKind = "nothing"       // recusa até as passivas
    ReactDodge        ReactionKind = "dodge"         // esquiva ativa — arriscar a rolagem
    ReactClosedDodge  ReactionKind = "closedDodge"   // esquiva fechada
    ReactEscape       ReactionKind = "escape"        // escape padrão
    ReactEscapeGuard  ReactionKind = "escapeGuard"   // escape defensivo
    ReactClosedEscape ReactionKind = "closedEscape"  // escape fechado
    ReactRepel        ReactionKind = "repel"         // repelir
)
```

`Action` ganha o campo. **Não é uma struct aninhada** e não é o discriminador de "isto é uma
reação": esse já existe e é o `ReactToID`, que é `uuid.Nil` numa action. A regra de validação
é o par — `ReactToID != Nil` exige `ReactionKind != ""`, e o contrário.

Repelir ganha o componente que lhe falta, no mesmo formato da defesa:

```go
type Repel struct {
    Weapon *enum.WeaponName
    RollCheck
}
```

**O custo sai do tipo, não da forma:**

```go
func (k ReactionKind) Bars() []Bar {
    switch k {
    case ReactRepel:                    return []Bar{BarAction}
    case ReactClosedEscape:             return []Bar{BarMove}
    case ReactEscape, ReactEscapeGuard: return []Bar{BarAction, BarMove}
    default:                            return nil   // nothing, dodge, closedDodge
    }
}
```

E `Action.Bars()` ganha uma primeira porta: se há `ReactionKind`, é ela quem responde.

⚠️ **A invariante "`Bars()` nunca é vazio" passa a valer só para actions agendadas.** Ela
existia porque o escalonador precisa precificar toda action por alguma barra — e reação
**não é agendada**: não entra na `activeQueue`, não é aberta por `OpenNextAction`. Vazio é a
resposta *correta* para uma reação grátis. Nenhum caller quebra: os quatro do
`RoundScheduler` só veem a fila, e o `recordActed` itera o slice — iterar vazio é no-op.

**As passivas são `ReactDefault`** (dono do produto, 2026-10-12; até então não tinham tipo:
eram o que o motor aplicava quando nada chegava). Quando o turno abre, a sessão **senta** uma
reação `default` para cada personagem que o ataque nomeia — esquiva por reflexo, depois a defesa
padrão, as duas passivas —, e ela é uma reação de verdade: o mestre a edita, pode dar a palavra
a ela, o histórico a grava. O que o alvo mandar a substitui. `ReactNothing` continua existindo
porque **recusar as passivas é um envio**: "não fiz nada" é uma escolha, que nunca precisa ser
aberta (não tem o que narrar) — mas pode, para o mestre posicioná-la na cadeia. Ver "A reação
padrão" mais abaixo.

**`enum.DodgeCategory` é absorvida.** Ela é hoje `{Evasive, Close, Scape}`, sem nenhum
consumidor além do passthrough em `action_mapper.go`. É o mesmo eixo do `ReactionKind`, só que
estritamente menos expressivo: `Scape` sozinho cobre os **três** escapes, que é exatamente a
distinção que falta. Mapa da absorção — `Evasive → ReactDodge`, `Close → ReactClosedDodge`,
`Scape → ReactEscape`; os outros dois escapes são novos. `Dodge` fica só com o `RollCheck`.

> Manter as duas seria estado redundante que pode discordar de si mesmo. Estado assim sempre
> discorda, mais cedo ou mais tarde.

### O custo da reação na economia de barra

Quatro perguntas, porque a reação não passa pela fila e a economia inteira foi escrita para
quem passa.

#### (a) Que velocidade a reação registra

`AttachReaction` roda `rollActionDice` mas **não** roda `deriveSpeeds`: a reação rola dados e
nunca vira número. Para as grátis, correto. Para as que cobram barra, não — `ResourceBar.Speeds`
é a lista das velocidades que **agiram**, e é ela que a média divide pela contagem. Uma reação
que cobra o preço sem registrar velocidade faria o personagem pagar por uma ação a mais do que
a média enxerga.

**Decisão:** reação que cobra barra passa por `deriveSpeeds` como qualquer action e registra a
velocidade em cada barra que ela cobra. Para repelir, a sessão seleciona a pendente
da barra de ação antes de descartar edições e corrente. Conserva os dados e a condição de
velocidade, recalcula o viés de troca e os modificadores para o oponente e arma atuais.
Só completa dados faltantes. Sem pendente, usa Ligeireza. Um movimento puro fica na fila. Reação grátis não deriva nada
e não registra nada.

#### (b) O porteiro NÃO se aplica à reação

Os dois porteiros decidem **quem age dentro do round** — é escalonamento. Reação não é
escalonada: ela acontece agora, em resposta, ou não acontece nunca. Não há "próximo round" para
onde ela role.

**Decisão: reação nunca é negada por falta de saldo.** Ela debita a barra e o personagem começa
o round seguinte mais atrás. É a mesma regra da segunda ação — *"a ação acontece de qualquer
jeito; o que a rolagem decide não é **se** você age, e sim quanto isso vai te custar depois"* —
e evita a pior experiência possível de mesa: o sistema informar que você não tem permissão para
se defender.

> Derivada de uma regra já dada, não dada diretamente. Se estiver errada, o lugar de corrigir
> é aqui.

#### (c) Cobra-se no attach, não no open

Action cobra no **open** porque uma action que nunca alcança o preço rola para o round seguinte
intacta — o `Speeds` precisa significar "agiu de verdade". Reação não tem para onde rolar:
ela existe dentro do turno em que foi anexada, e só.

**Decisão: debita no attach.** Três razões que apontam para o mesmo lugar:

1. É o momento em que a reação vira real — `AttachReaction` já chama `ResolveTurn` ali, e a
   colisão é calculada ali.
2. O princípio já está escrito: *"o cálculo é feito no momento que a action/reaction chega"*.
3. Abrir uma reação é um evento de **narração**. Narrar não pode mexer em número.

Consequência que fecha certo com a Fase 5: reação anexada e **nunca aberta** já pagou. É o
comportamento que o diálogo de encerramento pressupõe — *ela entra no cálculo, mas perde o
momento de narrar*.

#### (d) A reação consome a action pendente da barra que ela cobra

*"Reagir ativamente consome a ação que você tinha na fila"* — e consome mesmo: sai da
`activeQueue`. Se ficasse, o personagem reagiria **e** ainda agiria, e a Desvantagem viraria
punição pura, sem troca.

**Qual, se houver várias:** a que **abriria primeiro para aquele personagem naquela barra** —
a de melhor chave. É a que teve o momento gasto. O escalonador já sabe ordenar; a escolha não
inventa critério novo.

| Reação | Consome |
|---|---|
| Repelir | a próxima pendente na barra de **ação** |
| Escape fechado | a próxima pendente na barra de **movimento** |
| Escape padrão / defensivo | a próxima pendente **em cada** barra (ação combinada conta uma vez, e vai) |
| Esquiva fechada, esquiva, não fazer nada, passivas | **nada** — é o desconto se pagando |

A lista do que foi consumido fica na própria reação (`Action.ConsumedActionIDs`) e chega ao dono
e ao mestre em `reaction_attached`, na reconexão (`ownReactions`) e no histórico
(`actions.consumed_action_ids`). Um segundo attach do mesmo personagem na mesma ação é recusado
(`ErrReactorAlreadyReacted`).

Com movimentos empilhados, a consumida é a **cabeça** da cadeia, e o que estava empilhado nela
sobrevive ou cai conforme o destino da reação — ver *Movimentos empilhados* (D6).

Se não havia pendente, a reação **vira** a sua ação, sem Desvantagem. Se havia, a Desvantagem
entra pelo `RollInput` (§ *Onde mora o viés de uma rolagem só*) — e note que Desvantagem é
**modo de rolagem**, não `Amount`: um nível de Desvantagem é um dado extra que o teste lê (o par
mantido são os menores), não um número que se subtrai.

#### Repelir que falha por 10 ou mais

O escape abre mão explicitamente da rede de segurança. Repelir é a reação mais difícil e mais
recompensadora do catálogo, e o degrau do aparar já entrega **dano zero** numa faixa em que a
defesa entregaria dano reduzido.

**Decisão: repelir também abre mão das passivas.** Se as passivas ainda valessem, o último
degrau da escada quase nunca morderia — a defesa amaciaria toda falha grande, e a escada
deixaria de ser uma escolha de risco. Você comprometeu a arma com o golpe que vinha; não está
também se abaixando.

> Também derivada, e a mais discutível das quatro. É uma regra de jogo, não de código.

#### O timer de reação não precisa de relógio na Fase 4

O padrão é **desligado**, e o comportamento no estouro é exatamente o de um caminho que já
existe: o mestre encerra o turno sem reação anexada, e o motor aplica os padrões.

**Decisão: a Fase 4 guarda o número na regra de partida e não implementa relógio nenhum.** Com
o timer desligado, **encerrar o turno *é* o estouro**. A contagem visível é do front (Fase 6);
se um dia o servidor precisar forçar, ele força chamando o mesmo encerramento.

### O que a Fase 4 precisa consertar em código já escrito

| Onde | O quê |
|---|---|
| `match.Scope` | só tem `end_of_turn` / `end_of_round`. Um bônus criado no turno N com `end_of_turn` morre no fim do **próprio** N — e o bônus do repelir vale **no próximo turno**. Falta o degrau. (Hoje: `next_own_act`, até o próximo ato do dono — ver "Até quando vale um modificador do duelo".) |
| `CharacterStatus.ExpireModifiers` | **não tem caller nenhum**. Nada expira hoje. Precisa ser ligado no fechamento de turno e de round. |
| `Modifier` | ganha `Applies Dimension`, e `AgainstID *uuid.UUID` vira `Against Scope` com três formas — todos / apenas X / **todos menos X** (§ *Modificadores*). |
| `RollInput.Ledger` (comentário) | ainda afirma que o acumulado *"is always an actionSpeed adjustment, never a hit adjustment"*. Era a invariante generalizada demais. Quem decide a dimensão passa a ser `Modifier.Applies`, não o caller. |

### A edição do mestre

**A action editada É a action.** O mestre não constrói uma versão paralela que alguém precise
mesclar na leitura: o valor dele entra na própria action, e todo consumidor — resolução,
projeção, histórico — lê um lugar só.

Isso não é decisão nova: é a que o código já tinha tomado. `RollCondition` mora em
`RollContext`, dentro do `RollCheck`, dentro da `Action`. O viés do mestre sempre entrou na
action.

⚠️ **O preço desse modelo:** o valor original é destruído no objeto vivo. *"O que o jogador
mandou"* deixa de ser algo que se lê e passa a ser algo que se **reconstrói**, aplicando de
trás para frente a tabela dos valores deslocados (abaixo).

#### `MasterAction` não é sobreposição — é a ação do mestre

Ela existe porque **o mestre também age**, em dois níveis: dentro de uma action de jogador
(alvos, perícias, velocidade) e **acima da batalha**, no que só ele conduz. O segundo nível
ainda não está escrito, e é ele que impede `MasterAction` de ser um caso particular de
`Action`.

> `buildMasterAction` (`action_mapper.go`) mapeia só parte dela — `Attack` cai em `TODO`, e de
> `Move` só a posição (é o arrastar do mestre, não movimento de jogo). É o **mapper** que está
> incompleto, não a entidade.

#### A corrente de testes

Cada teste da [corrente](../api/match-skill-tests.md#161-o-envio) é um `skilltest.Check`.
O jogador declara os testes em `tests` e pode ordenar os passos da ação em `chain`.

| De onde vem a CD | Quando |
|---|---|
| o resultado do adversário, por subtração direta | teste direto contra personagem — acerto × esquiva, dano × defesa |
| **o mestre, à mão** | dificuldade de uma manobra — se o personagem consegue mesmo o mortal que descreveu |
| o efeito Preso por coisa | ao tentar sair, o teste herda a CD e o modo de exibição do efeito, inclusive `explicit`, no instante em que a corrente acontece |
| a carga escolhida + 10 | teste de Carga com pontos no golpe carregado |
| sem CD | ao tratar um status ou enquanto a dificuldade estiver em branco. Se o Preso por coisa ainda estiver sem CD na hora da tentativa, o personagem continua preso |

**A margem atravessa.** Em geral, a sobra vira bônus no teste seguinte e a falta vira
penalidade. Sem CD, o teste não passa margem nem derruba a corrente. Se faltarem **10 ou mais**,
os passos seguintes não acontecem. O mestre pode ajustar a margem ou deixar a corrente
seguir. No golpe carregado, faltar 10 ou mais na Carga abre a Guarda, mas o golpe sai.

> A mesma **forma** aparece em três lugares — o saldo atravessa rounds, o dano atravessa alvos
> na cadeia, a margem atravessa testes. É uma semelhança útil de notar e **não é uma regra**:
> o *como* difere em cada escala, e generalizar faria o documento decidir casos que ele não
> tem por que decidir.
>
> ⚠️ Uma versão anterior desta seção promoveu isso a "a ideia central do sistema". Errado, e
> pelo mesmo motivo do erro do "bônus acumulado é sempre de actionSpeed": semelhança de forma
> não é lei. Concretamente: uma corrente de testes bem-sucedida **não** atravessa para o round
> seguinte, porque ela não tem relação nenhuma com a velocidade com que o personagem age — o
> ciclo dela fecha dentro do turno.

**Em código desde a fase 2 dos testes de perícia** (2026-12). O teste da corrente **não** é uma
`action.Skill`: é um `skilltest.Check` guardado na **sessão**, por id de ação (`skilltest` importa
`action`, então `action` não pode importá-lo). `Action.Skills` segue como estava (a `Evasion` das
fechadas e o `skills` do `edit_action`) e **não entra na corrente**; `deriveSkills` e o que diz o
parágrafo sobre "nenhum desfecho lê o total" continuam valendo para ele. A corrente decide o desfecho
por um resumo sem fio que a ação carrega, `action.ChainEffect`:

| Campo | Quem lê | O que faz |
|---|---|---|
| `Tests` | `Bars()` (`chargesActionBar`) | quantos testes a corrente tem; um teste sozinho é uma ação e gasta a barra de ação (na fila acompanha as edições do mestre; no turno aberto fica como foi cobrada) |
| `Bonus` | `TurnResolver` (acerto, `Bonus` do `HitRoll`) e `reaction_collision.go` (esquiva ou repelir) | a margem que chega ao ataque ou à reação |
| `Skipped` | `TurnResolver` (o golpe não rola) e `ResolveReaction` | o ataque não acontece; na reação, o golpe **pega** sem esquiva nem repelir, com a Defesa do corpo ainda disponível, rolada se houver Guarda aberta |
| `MoveSkipped`, `InteractSkipped` | a sala, ao abrir o turno | a peça não anda; a interação não acontece |

Quem calcula é `skilltest.Chain.Walk` (puro, sem dado): percorre os passos, passa a margem de teste em
teste, marca `Breaks` quando falta 10 ou mais (ou pela marca do mestre) e marca `skipped` o que vem
depois. O ataque usa a margem e não passa nada; errar o golpe não derruba a corrente. Detalhes e as
decisões T1–T15 em [`skill-tests.md`](skill-tests.md#fase-2--a-corrente-t1t15). A Guarda aberta que a
queda põe entra pelo caminho de status comum, na abertura da ação.

**O que sobra de uma corrente bem-sucedida também segue em aberto, de propósito** (a margem só
passa de teste em teste **dentro** da ação; nada atravessa para o round seguinte). Por
enquanto fica a cargo do mestre: ele concede vantagem no próximo teste do jogador, ou numa
reação que está por vir, e se vê se um padrão automático é sequer necessário. Definir um
default antes de saber disso seria escrever regra por simetria.

#### Perícia removida: dados vivem na memória, nunca no banco

Enquanto o turno está aberto, os dados de uma perícia removida ficam guardados — senão tirar e
recolocar seria re-rolagem grátis. Quando o turno fecha, eles vão para a **tabela de valores
sobrepostos**, junto com todo o resto que o mestre atropelou. Uma perícia removida é um valor
descartado como qualquer outro.

Vale o mesmo para um teste da **corrente** (`matchsession/chain_dice.go`): `remove_chain_test` guarda
os dados dele e `add_chain_test` com o mesmo assunto, na mesma ação ou reação, os devolve.
Vale também quando é a reação padrão que sai do turno, por troca de alvo ou por um status, e quando
o mestre tinha trocado a perícia antes de tirar o teste: qualquer assunto que ele teve o traz de volta.
O turno que fecha e a ação que sai os descartam.

⚠️ **O que eles não podem fazer é entrar no histórico da action.** Um teste que não aconteceu
apareceria como se tivesse acontecido, e o histórico é superfície de jogo, não log. Guardado
sim, exibido não — e são coisas diferentes que moram em tabelas diferentes.

Acrescentar perícia, ao contrário, **rola dados novos** — e isso não fere *"o mestre nunca
re-rola o dado de um jogador"*: não é re-rolagem, é a primeira rolagem de um teste que não
existia.

#### A edição muda o desfecho, nunca a economia

Barras cobradas, `Speeds` registradas e ordem já jogada não se refazem — mesmo quando a edição
mudaria o que `Bars()` responde (`chargesActionBar()` lê `len(a.Skills) > 0`). A economia é
artefato **público e sequencial**: `bars_updated` já foi ao ar. Refazer o preço reordenaria o
que já foi jogado.

#### Os valores deslocados

O que a auditoria guarda **não é a edição** — é o **valor que a edição descartou**. A action
já carrega o valor novo; guardar os dois seria duplicação que diverge.

Duas origens, um sobrescritor:

| O valor deslocado veio de | Quem sobrescreveu |
|---|---|
| cálculo do sistema | o mestre |
| envio do jogador | o mestre |

**Uma linha por campo, guardando o ORIGINAL — não uma linha por edição.** O propósito da
tabela é não perder *o que o jogador enviou e o que o sistema calculou*; os valores
intermediários do mestre não são nenhum dos dois, e o atual está na action.

Disso caem duas propriedades boas:

- **Reverter sai de graça.** O mestre edita por engano e edita de volta: o valor atual volta a
  ser o original, nada foi deslocado, e **nenhuma linha é escrita**. Com uma linha por edição,
  um erro e o conserto deixariam dois registros de ruído — exatamente o "sujar o histórico"
  que a perícia removida já ensinou a evitar.
- **Não precisa de verbo de confirmação.** A captura acontece na primeira sobreposição e é
  **gravada no fechamento do turno**, na mesma transação do `PersistTurnClose`. Enquanto o
  turno está aberto o mestre edita e desedita à vontade; o que sobra é o que se grava.

Identidade em coluna (qual action, qual campo, quando, qual mestre); o valor deslocado em
`JSONB`, porque o formato varia de verdade — um inteiro, uma lista de perícias, um conjunto de
alvos — e ninguém vai consultar dentro dele.

**A tabela chama `overridden_action_values`.** `SystemData` foi reprovado por um motivo
concreto: um nome genérico não consegue **recusar** nada, e vira depósito. Este recusa — não dá
para pôr estado de parede em `overridden_action_values` sem que o nome fique visivelmente
falso.

Por que `overridden` e não `edited`: *edit* nomeia o ato do mestre, e não é o ato que está
guardado ali — é **o que o ato atropelou**. E por que não `discarded`: descartado descreve o
valor sozinho, enquanto sobreposto carrega a relação que interessa — **existe um valor que
tomou o lugar dele**, e ele está na linha correspondente de `actions`. É essa relação que
permite reconstruir o original lendo de trás para frente.

> Efeito colateral bom: o nome mata um campo. O critério de pronto pedia `Source: master`, mas
> se só o mestre sobrepõe, `Source` não tem o que discriminar. O viés que o *sistema* aplica já
> é um `Modifier` no ledger e nunca foi sobreposição.

#### O que cada condição move, e onde ela mora

Fase 8 (spec `2026-10-09-combat-phase-8-regency-back-design.md`): a resolução passou a ler **toda
condição que o `edit_action` aceita e que muda um desfecho**. O contrato
(`match-combat-ws.md`, `edit_action`) tem a tabela completa; em resumo:

| Rolagem | Lida por | Observação |
|---|---|---|
| `hit` | `TurnResolver` | um golpe só, vale para todos os alvos |
| `damage` | `TurnResolver.rawDamage` | só o `modifier` (soma ao bruto, piso zero); `bias` é recusado na borda |
| `dodge`, `repel` | `deriveReflex`, `resolveRepel` | rolada; passiva na reação `default` |
| `defense` | `ResolveReaction` | a defesa **padrão**, passiva |
| `skillName: "Evasion"` | `deriveEvasion` | rolada; entra na esquiva fechada e na reserva |
| `moveSpeed` de fuga | `deriveSpeeds` | rolada no Dash, passiva no Shift; decide `movePassed` |
| `speed` | saldo do repelir | a edição altera a comparação, sem reabrir a média paga |
| `feint` ou `speed` na finta | teste único de Finta | velocidade, Visão, brecha e próxima ação |
| `moveSpeed` da ação, outras perícias | — | aceitas e guardadas; **não mudam o desfecho** |
| testes da corrente (`edit_chain_test`, não `edit_action`) | `skilltest.Chain.Walk` → `ChainEffect` | mudam o desfecho pela margem e pelo patamar do 10; ver "A corrente de testes" |

`speed` mexeria na economia, que não se refaz (acima); o `moveSpeed` da própria ação já gastou o
movimento na abertura. Nenhum desfecho lê o
total das perícias de `Action.Skills` (derivado; o teste da corrente é outra coisa, ver "A corrente de testes"). A tela do mestre esconde o que
não muda nada, mas o motor guarda tudo — a regra pode crescer sem mudar o wire.

**`DefaultDefense`, e não `Defense`.** A defesa padrão é passiva e não tem componente na ação
da reação; `Defense` é o componente que um jogador pode *declarar*, que o resolvedor nunca lê e
que **vai ao wire da action** — uma reação que de repente carregasse um `Defense` diria à mesa que
o mestre mexeu na defesa dela antes de o turno fechar. `Action.DefaultDefense` (`*RollCheck`) é um
portador **que nenhum wire mapeia**, criado por `resolveRollCheck` na **primeira edição** de
`field: "defense"` numa reação cujo tipo guarda a defesa padrão (`ReactionKind.KeepsDefault`:
`default`, `dodge`, `closedDodge`, `escapeGuard`). Em qualquer outra ação, `defense` continua
nomeando o `Defense` declarado. Um alvo que **não reagiu** tem a reação `default` que a sessão
sentou para ele — é nela que a condição da esquiva e da defesa passivas mora. Um viés na defesa
padrão a torna rolada, e o portador guarda o dado que caiu (zerar a condição não apaga um
portador que já tem dado: o dado tem de sobreviver a um novo viés).

**A perícia do dano comum.** Sempre a **Força** (`enum.Force`): `actorDamageSkill` lê a Força do
atacante direto da ficha, e o `Damage.SkillName` que o jogador manda é descartado. Não há campo na
`Attack` nem edição do mestre: a troca (`edit_action.damageSkill`, inclusive `"None"` = só a arma)
foi removida em 2026-11-27, e um `edit_action` que ainda a mande é recusado (`invalid_payload`).
Uma futura seção de edição mais complexa do mestre pode reintroduzir tirar a perícia do dano; arma
de fogo só com o dano da arma virá com os tipos de dano (`TODO(armas)` em `actorDamageSkill`).
Linhas antigas de `overridden_action_values` com o campo `damageSkill` e `actions.attack` com a
chave `DamageSkill` ficam no banco e são ignoradas na leitura. A resolução diz qual mediu
(`TurnResolution.DamageSkill`, `Force` no golpe comum e `Grab` no agarrão).

**Condição zerada é sem condição.** O wire não consegue mandar `nil`; o mais perto que o mestre
chega é `{bias: 0, modifier: 0, description: ""}`. `ApplyMasterAction` trata a condição zerada
como `nil`: grava `Context.Condition = nil` e compara com o original (que, quando o jogador não
mandou condição, é `nil`). É isso que faz "cancelar é editar de volta" valer para a condição —
sem isso a captura ficaria, e o fechamento gravaria uma linha dizendo que o mestre mudou um teste
que ele já tinha devolvido.

**A reserva da esquiva fechada lê a condição** (spec D4). A reserva é a diferença das leituras, e
a condição é parte da leitura: `deriveReflex` e `deriveEvasion` aplicam a condição do mestre
**antes** de o saldo virar reserva. Uma condição na `Evasion` ou no reflexo move, portanto, a
esquiva e o que ela banca contra quem vem de fora do duelo.

**O que o mestre vê depois de recarregar.** `TurnResolution.Conditions` (`turnConditions`, em
`turn_conditions.go`) lista as condições em vigor — uma por rolagem, ação e reações — lidas da
própria action ("a action editada É a action"; não há segunda cópia). Só com o turno aberto, só
para o mestre (`ProjectResolution` a zera para os demais, e o payload liquidado não a tem).

#### A reação padrão (dono do produto, 2026-10-12)

`MatchSession.seatDefaultReactions` roda quando o turno abre (`OpenNextAction`, `PullAction`) e
de novo quando o mestre edita os alvos da ação do turno: todo personagem que o ataque nomeia e
não tem reação ganha uma `default` (`newDefaultReaction`: um `Dodge` em `Reflex` e nada mais — ou, com efeitos de status, a variante que `seatedReactionFor` decide, ver a regra abaixo);
uma **sentada** cujo personagem o ataque deixou de nomear sai, com as edições. O `Turn` sabe
quais são sentadas (`Seat`, `IsSeated`, `SeatedFor`, `ReplaceSeated`, `Unseat`).
Os dados da Defesa padrão ficam no turno por alvo (`Turn.DefaultDefenseRef`).
Se a reação muda, a Defesa pode voltar a valer depois de uma troca de alvo,
da queda da corrente de fuga ou do fim de um bloqueio por status.
`drawShortDice` desconta os dados já tirados antes de completar o que falta,
por exemplo se o viés aumentar. As condições da reação retirada por troca
de alvo ficam de fora. Outro turno começa sem essas tentativas.
Nenhum dado cai ao sentar: a esquiva da `default` é passiva (`rollActionDice` a pula), e só rola se o mestre
puser viés.

- **A resposta substitui.** `AttachReaction` não recusa por causa da sentada: a reação que chegou
  entra, a sentada sai (`ReplaceSeated`), e o lugar dela na ordem de abertura passa para a nova
  (o personagem continua com a palavra, só respondeu diferente). As edições do mestre na sentada
  somem — era outra leitura.
- **Declarar `default` herda.** É a mesma leitura: `inheritSeated` move o `RollCheck` da esquiva
  (dados e condição), o `DefaultDefense` e as capturas para a reação que chegou. Nada rola de
  novo.
- **Não segura o fechamento.** `Turn.AwaitingTheFloor` (o que o `close_turn` pede para confirmar)
  deixa de fora a sentada e o `nothing` (`ReactionKind.AwaitsNarration`); uma `default` declarada
  entra. As duas continuam abríveis: abrir também posiciona na cadeia.
- **A sentada segue os status** (efeitos de status, 2026-11-17). Em vez de sempre a `default`
  inteira, `seatedReactionFor` senta: a `default` com **só as passivas que os status permitem**
  (`WithoutReflexDodge` quando a esquiva está fora; `WithoutDefaultDefense` quando a defesa está
  fora; o resolvedor pula a passiva marcada) ou **`nothing`** quando o personagem não pode reagir
  (Atônito, Atordoado, Inconsciente) ou perdeu as duas passivas. A cada mudança de status do
  personagem, `DropRefusedByStatus` reassenta a que não foi aberta (e, quando o status sai, ela
  volta inteira). Os dois sinalizadores não são persistidos: o histórico mostra uma `default`
  simples. Ver [`status-effects.md`](status-effects.md).
- **Não é resposta do dono.** `match_full_state.ownReactions` não lista a sentada: o cliente que
  reconecta ainda oferece os botões de reação.

#### A edição na fila (dono do produto, 2026-10-12)

`ApplyMasterAction` aceita o ID de uma ação **na fila** (`editTarget`), com ou sem turno aberto.
A edição pousa na própria ação ("a action editada É a action"); as capturas ficam em
`s.overrides` pelo ID dela até o fechamento do turno dela (`TakeOverridesFor`), e uma edição de
`speed`/`moveSpeed` re-deriva a velocidade e **reordena a fila** — o escalonador calcula a chave
na hora de escolher (a fila não é um heap). `targetIds` e `skills` são recusados
(`ErrQueuedEditUnsupported`): os dois chegam ao dono antes do fechamento (o `ownQueue` no corte
`Declaration`, o `turn_opened` no `Opened`). Liberar é projetar a **declaração** (os originais das
capturas) nessas duas superfícies; a edição em si já funciona.

Uma ação que sai da fila sem abrir — cancelada (`CancelAction`) ou consumida por uma reação
(`consumePendingFor`) — leva as edições: `discardEdits` escreve de volta o original de cada
captura (`restoreOriginal`, pelas mesmas chaves de `captureOverride`), descarta as capturas e
re-deriva a velocidade. O `cancelled_actions` grava a ação como o dono a declarou.

O mestre vê o que editou no `action_queued` (`Conditions`; `DamageSkill` identifica o tipo de dano), reenviado a cada
edição; o dono não vê nada. A ordem é pública como sempre.

### Os fluxos, e quais confirmações existem de verdade

O fluxo principal não é um: são seis, e eles foram descobertos aos poucos porque *"enviar
action"* não fecha sozinho — não dá para especificar o envio sem dizer o que acontece quando
aquilo aterrissa, e o que aterrissa é uma colisão.

| Fluxo | Estado |
|---|---|
| Enviar action | ✅ Fases 1–3 |
| Abrir action | ✅ Fases 2–3 |
| Enviar reaction | ✅ Fase 4 |
| Abrir reaction | ✅ Fase 4 |
| Fechar o turno | implícito hoje; explícito na Fase 5 |
| Confirmar | ⬇ |

**Confirmar não é um fluxo — é consequência de um ramo.** Se o mestre não editou nada, não há
o que confirmar, e um verbo de confirmação seria cerimônia vazia em todo turno normal.

**Decisão: não existe verbo de confirmação para edição.** O mestre edita, a resolução recalcula
na hora (`Derive`, sem re-sortear), ele edita de novo se quiser, e **passar o bastão é a
confirmação** — abrir a próxima action, abrir a próxima reaction, fechar o turno. Não há como
seguir em frente e continuar deliberando ao mesmo tempo. Isso só funciona porque a action
editada **é** a action: não existe versão pendente esperando aprovação.

O que um verbo de confirmação daria de real seria **cancelar**. E isso a captura-do-original dá
sem verbo nenhum: editar de volta ao valor original apaga a captura, e nada é gravado. Cancelar
vira "editar de volta", que é a mesma operação que o mestre já tem na mão.

⚠️ **Não confundir com a outra confirmação.** `close_turn` recusando quando há reactions
anexadas e não abertas é coisa diferente: ela não tem nada a ver com edição, e sim com alguém
perder o momento de narrar. Essa existe mesmo quando o mestre não editou nada.

## Visibilidade

- Mecânica da action (alvos, arma, perícia) é **pública** ao abrir; o **cálculo é só do
  mestre** até o turno encerrar.
- **Nem todo campo é público, inclusive no histórico.** Uma esquiva fechada não pode revelar
  que embutiu um teste de Evasão — o adversário precisa **deduzir dos números**.
  O Action History é uma **superfície de jogo com visibilidade por campo**, não um log.
- Exceção do percept: no **início de batalha**, só vê os alvos quem percebeu (Percepção vs.
  Furtividade). Quem não viu não recebe os updates daquela action. Bloqueado — os
  subatributos mentais ainda não existem.

### A política: público por omissão, deny-list explícita, mesa inteira

As duas metades vêm de regras que já existiam: **o dano é público, o HP não**, e *"o
adversário precisa deduzir dos números"*. Deduzir exige ver os números — então a omissão é
mostrar, e o que se esconde é lista fechada.

**Três classes de destinatário, não quatro:** mestre (vê tudo), **dono** da action ou reaction
(vê tudo o que é dele), e todo o resto (vê tudo menos a deny-list). **O alvo não é classe
privilegiada**. Na finta, passar no teste de percepção dá acesso à declaração.

| Oculto de terceiros | Por quê |
|---|---|
| HP | o dano é público, o HP não |
| `Feint` | Até a liquidação, só mestre, autor e alvo que percebeu conhecem o blefe. |
| `Trigger` | idem, até disparar |
| a entrada de `Evasion` na esquiva fechada, e a reserva que ela gera | o adversário deduz |
| **o próprio `ReactionKind`, nas variantes fechadas** | ⬇ |

⚠️ **O rótulo é o vazamento.** Se `closedDodge` chega público, ninguém precisa deduzir nada: o
rótulo já contou que havia Evasão embutida. Uma esquiva fechada chega aos terceiros
**indistinguível de uma esquiva**; um escape fechado, de um escape.

A dedução continua possível, que é o ponto: `bars_updated` mostra à mesa o que já abriu, e o escape fechado cobra
**uma** barra enquanto o padrão cobra duas. Quem olha a barra percebe. **Deduzir da barra é
legítimo; ser informado não é** — a política inteira cabe nessa frase.

### As barras são por destinatário

`bars_updated` não é mais broadcast: `MatchSession.BarsView(isMaster)` (`matchsession/bars_view.go`)
monta a visão de cada papel e `Room.broadcastBars` a envia pela pista direta.

- **Mestre:** tudo, ao vivo — preços provisórios, velocidades abertas, pendentes (na ordem
  projetada) e adiadas por personagem, e a `order`.
- **Jogador** (todo personagem, o próprio incluso): só preços congelados e velocidades
  **públicas**; campos do mestre omitidos e `order: []`. Ação pendente é segredo do mestre e
  nenhum dado rolado chega ao jogador antes de a ação abrir.
- **Velocidade de reação:** a economia usa toda velocidade, mas a projeção do jogador filtra a
  da reação até ela ser aberta ou o turno fechar.
- O jogador só recebe o retrato quando a visão dele mudou; um update vazio contaria que algo
  secreto aconteceu. O `seq` sobe por retrato e é igual em todas as cópias, então o do jogador
  pode saltar.

Contrato: [`bars_updated`](../api/match-combat-ws.md#bars_updated).

## Configuração de partida

Requisito explícito: a estrutura precisa comportar regras configuráveis **desde já**, com
padrões embutidos. Motivação: *"a comunidade não gosta de alguma coisa, então eu
flexibilizo."* Contrapeso: *"não gostaria de um código super complexo para isso."*

**Recomendação:** os **números** viram configuração (patamar de 10, conjunto de dados, valor
médio derivado, timer de reação). A **forma da escada** — quantos degraus
existem e o que cada um faz — fica em código, porque mudá-la muda o jogo.

| Regra | Padrão do MVP |
|---|---|
| Conjunto de dados | 2 D10 somados (D20 alternativo) |
| Valor médio | **derivado do conjunto** — 11 para 2 D10, 10 para D20 |
| ~~Teto do carry-over~~ | **não configurável** — é sempre o preço do round |
| Timer de reação | desligado |
| Reação padrão na omissão | ligada |
| `fog_mode` | `explored` |

> **Fase 1:** `MatchRules` existe como value object, com os padrões da tabela acima,
> recebido por parâmetro. Persistência, REST e o desbloqueio do `fog_mode` em `room.go`
> são fatia própria — `MatchRules.FogMode` é ponteiro, e a resolução é
> `partida ?? mapa ?? explored` em `MatchRules.ResolveFogMode`.

## O que a Fase 2 fixou no motor

### Sorteio uma vez, no lugar certo

Os dados caem em **`MatchSession.rollActionDice`**, chamado por `EnqueueAction` e por
`AttachReaction` — ou seja, no instante em que a action ou a reaction chega — e ficam em
`action.RollCheck.Attempts` (`RollAttempts{Primary, Extra}`, movido do pacote `service`
para `action` para que um `RollCheck` possa carregá-lo). Desde a fase 2 a chegada só rola o
**conjunto** (`Primary`); os extras de vantagem/desvantagem caem quando um viés os pede (`TopUp`).
A linha gravada antes guardava `Primary`/`Secondary`: o `Secondary` é ignorado na leitura.

A consequência é a propriedade que sustenta as fases seguintes: **`TurnResolver.Resolve` é
uma função pura do turno.** Ele deriva, nunca rola. Recalcular a colisão a cada reaction
(Fase 4) e a cada edição do mestre (Fase 5) sai de graça e sem re-sortear nada.

Um `RollCheck` cujos dados já caíram é deixado em paz, então chamar o sorteio duas vezes é
inofensivo.

⚠️ **Duas famílias de rolagem.** O teste usa `MatchRules.DiceSet` (2 D10). O **dano usa os
dados da própria arma** (`item.Weapon`, Espada = D10 + D4) e vai só em `Primary` — dano não
tem vantagem. Sem arma = `enum.Fist`, que é uma entrada real do catálogo.

### `RollSource` — o seam determinístico

`RollCalculator.Roll(rules, src)` e `RollCalculator.RollDice(sides, src)` recebem de onde vem
a face do dado. `nil` = `DiceRoller{}` (produção, crypto/rand); um teste passa uma fonte
roteirizada. `MatchSession.SetRollSource` existe só para os testes.

Sem isso, os critérios de pronto das Fases 3 e 4 — que citam números exatos — dependeriam de
sorte.

### A colisão, na ordem das regras

1. **Acerto** — teste ativo do atacante, derivado dos dados que já caíram. O `ModifierLedger`
   entra como `nil` aqui: a diferença acumulada do duelo modifica `actionSpeed`, não o acerto.
2. **Esquiva por reflexo** — passiva (`Reflexo + valor médio`), grátis, automática.
3. **Defesa** — só se a esquiva falhar, com CD igual ao acerto menos 10.
4. **Dano** — `RawDamage` (dados da arma + dano fixo + a perícia Forçar do atacante; sem
   arma, `enum.Fist`; a margem do acerto **não** entra), menos o que `ApplicableDefense`
   tira — só se o alvo defendeu. Com vários alvos, o que passa adiante é o de
   [A cadeia em área](#a-cadeia-em-área--o-que-passa-de-um-alvo-para-o-outro). Regra de jogo
   em [`acoes.md` § Dano](../../game/combate/acoes.md#dano).

**Empate favorece o defensor** nos dois testes, como na tabela do repelir, onde cair
exatamente na CD já é linha de defensor.

### O dano que volta ao atacante

`ApplicableDefense` só reduz o dano depois de uma Defesa bem-sucedida. Contra punho
(arma ausente ou `Fist`), desconta o total da Defesa. Arma contra arma continua com
bloqueio completo e mãos nuas contra arma continuam sem redução enquanto faltar o tipo de dano.

`DefenseOutcome.Split` separa o que entra no alvo do excedente. Só há devolução com contato
do punho. Esquiva, aparo, repelir e golpe já parado ficam de fora. `ReturnDamage` divide o
excedente por dois no acerto crítico, arredondando para baixo, ou dobra no erro crítico.
A Defesa rolada de quem bateu reduz esse valor até zero. Um status que bloqueia a Defesa
deixa passar tudo. O retorno termina aí. A redução do golpe que segue usa `ReduceSpread`.

`ResolveTurn` completa os dados enquanto surgem novos testes. Uma esquiva que falha ao
receber dados pode liberar a Defesa do alvo na passagem seguinte. Para cada devolução positiva usa `DiceRef.ReturnSource` e os dados guardados no
turno pelo ID do alvo, mesmo que a ordem das reações mude. Por fim deriva uma Tenacidade
contra a soma líquida positiva se o atacante sobreviver. A prévia guarda `CharacterResult.Returned` por origem e
`TurnResolution.Return` para o atacante. O fechamento aplica essa soma uma vez e grava os
dois campos opcionais no JSON da resolução. Turnos antigos continuam legíveis.

### Dry-run: calcula sempre, aplica uma vez

`TurnResolution` carrega `CharacterResults` com o dano **projetado** — nada tocou ficha
nenhuma. A aplicação de verdade acontece em `MatchSession.closeOpenTurn`, no fechamento
implícito que `OpenNextAction`/`PullAction` já faziam, e devolve `[]DamagedCharacter`. O use
case não grava nada: a `Room` copia as barras das fichas atingidas sob `r.mu`
(`TurnCloseData.StatusBars`) e o `PersistTurnClose` as grava com
`sheet.Repository.UpdateStatusBars` **na transação do turno** — um comando do mestre, uma
transação (dono do produto, 2026-10-02).

### Serialização: `r.mu` atravessa o `Execute`

`MatchSession` não tem lock próprio — `room.go` é a única serialização. As rotas
`enqueue_action`, `attach_reaction`, `open_next_action` e `pull_action` **soltavam o
`RLock` antes de chamar o use case**, então só o ponteiro da sessão estava protegido, não o
que o use case fazia com ela. Um jogador enfileirando corria com o mestre abrindo, na mesma
`PriorityQueue`.

A Fase 2 passou a segurar o **write lock durante o `Execute`** nas quatro rotas. Ficou mais
grave com esta fase porque essas rotas passaram a sortear dados, resolver o turno e escrever
HP em ficha. Provado pelo `TestE2E_AttackAgainstACharacterProducesDamage` sob `-race`.

`cancel_action` (2026-10-10) tira uma action da mesma `PriorityQueue` e segue a mesma regra: write lock durante o `Execute`.

### `actorID` é o `sheetUUID`

`Action.actorID` deixou de ser o jogador autenticado e passou a ser o **personagem** que age —
o mesmo ID que a peça do tabuleiro carrega como `CharacterID` e o mesmo que um `TargetID`
carrega. `ActionPayload.actorId` é obrigatório no wire. A autorização continua por jogador:
`EnqueueAction` verifica `charToPlayer[actorCharID] == playerUUID`.

## O que a Fase 3 fixou no motor

### A chave não mora na action

`PriorityQueue` deixou de ser heap — `entity/action/priority_queue.go` agora é uma lista
simples, em ordem de inserção. A razão é estrutural, não de gosto: a chave de uma ação
pendente,

```
carry + média(velocidades até n) − (n−1) × preço
```

é estado do **personagem**, não da action, e se move toda vez que esse personagem manda outra
ação — a média do round desliza sob ela. Um heap não sabe re-chavear um item que já guarda;
continuaria devolvendo uma ordem obsoleta, em silêncio. Por isso a chave passa a ser calculada
**na hora da seleção**, por `service.RoundScheduler` (`round_scheduler.go`,
`Priority`/`keyOnBar`) — nunca guardada. Com 4 a 6 personagens numa mesa, varrer a lista custa
menos que manter o heap, e `ExtractByID` já varria linearmente desde sempre.

### Os dois porteiros em código

`service.BarEconomy.IsEligible` (`bar_economy.go`) é literalmente os dois porteiros da seção
"Quem pode agir" acima: primeira ação do personagem no round mede a **barra** contra o preço
(`carry + rolagem ≥ preço`); segunda em diante mede o **troco** das que já agiram
(`Balance(...) ≥ preço`). `BarEconomy.Key` é a chave — ordena, nunca decide se a ação
acontece. Os dois vivem separados no código exatamente como vivem separados na regra: nada
chama `Key` para decidir elegibilidade, nem `IsEligible` para decidir ordem.

### Onde o preço mora

`Round.prices` (`entity/round/round.go`) substituiu o antigo campo único `coast` por um mapa
`action.Bar → int`, um preço por barra. `RoundScheduler.FreezeAt` o congela na primeira
seleção que enxerga trabalho pendente **naquela barra** — não no round inteiro — e
`Round.FreezePrice` é idempotente: a primeira chamada vence, toda chamada seguinte é
ignorada. Uma barra ausente do mapa ainda não precificou; é também a leitura constante de um
round `Free`, que não tem preço nenhum.

### `Speeds` são as que agiram

`MatchSession.recordActed` grava a velocidade de uma ação em cada barra que ela cobrou, mas só
quando a ação **abre** (dentro de `OpenNextAction`/`PullAction`) — nunca quando ela chega à
fila — e **só em `Race`**. `Free` não congela preço nenhum, então uma velocidade gravada em `Free`
sobreviveria à troca de regime e faria `IsEligible` ler o personagem como quem "já agiu",
negando a **primeira** ação dele no round disputado. O porteiro fica dentro do próprio
`recordActed`, fechando para os dois chamadores de uma vez. No fim do round, `settleBars` acerta o saldo só da barra que
precificou, mas zera as velocidades **das duas**: a fuga fechada cobra a barra de movimento sem dar
preço a ela, e a velocidade que sobrasse leria o personagem como quem "já agiu" no round seguinte.
A cena nova começa outro round sem fechar o anterior, e **as barras se mantêm** (dono, 2026-12-23):
`carryBars` leva para o saldo a sobra ou a dívida de quem já agiu, limpa só as velocidades gastas e não
mexe no saldo de quem não agiu.
`deriveSpeeds`, chamado por `EnqueueAction`, só calcula o número da velocidade; não o
registra em `ResourceBar.Speeds`. Essa separação é o que compra a regra "action atrasada ainda
age inteira": uma ação que nunca alcançou o preço nunca entrou em `acted`, então não há nada
para desfazer quando ela rola para o round seguinte — ela simplesmente carrega o valor que já
tinha.

### A média não trunca

`BarEconomy.Mean` — uma função, sem `math.Floor` nem divisão inteira — devolve
`float64(soma)/float64(n)` e guarda a fração. Truncar seria escolher uma política de
arredondamento que a regra nunca pediu, e o erro se acumularia round a round pelo carry; o
exemplo canônico continua fechando em número inteiro exato porque os números do exemplo foram
escolhidos para isso, não porque o código arredonda.

### A ação combinada é UMA action, na prática

O desenho já registrado em "Ações compostas" acima chegou ao código sem desvio: `action.Bars()`
(`entity/action/bar.go`) devolve as duas barras quando a action carrega `Move` e algo que cobra
a barra de ação; `SpeedOn(bar)` devolve a velocidade certa para cada uma, sem re-rolar nada; e
`RoundScheduler.Priority` agenda pelo `min` das duas chaves, gatilhando o porteiro **das duas
barras** — não só uma. O mestre abre uma vez, é um turno só, e a versão descartada com duas
resoluções e aresta de dependência entre metades não foi construída: a modelagem inteira
pressupõe uma `Action`, e não haveria onde pendurar uma segunda resolução sem duas entradas na
fila — o que a tabela `actions`, chaveada pelo UUID da action, não comporta de graça.

### `Race` é alcançável

`ChangeRoundModeUC` (`application/match/change_round_mode.go`) troca o regime do round ativo
via `MatchSession.SetRoundMode` → `Round.SetMode`, restrito ao mestre (`ErrNotMatchMaster`
para qualquer outro chamador). O mestre pode trocar no meio do round, **entre turnos**. As
ações do Livre não gastam as barras. Ao entrar no Disputado, cada barra mantém
os gastos e o preço que já congelou nesse round. A próxima seleção fixa os
preços que ainda faltam. **Iniciativa continua de fora**: é a regra de jogo que
normalmente forçaria `Race`, e fica para uma fatia futura; esta fase só entrega o regime em
si, ligável pelo mestre.

### O round fecha sozinho

O predicado é `RoundScheduler.AnyEligible` — sua negação, não "as barras acabarem": o round
acaba quando nenhuma ação na fila consegue mais pagar o preço. Quando nenhuma ação pendente passa
no porteiro que lhe cabe, `MatchSession.OpenNextAction` marca `TurnTransition.NoActionCanPay =
true` em vez de abrir algo, e é aí que `CloseRoundUC` finalmente ganha um chamador: o caminho de
auto-fechamento em `application/match/open_next_action.go` o executa na hora, loga e segue
adiante se falhar — a mesa não pode ficar sem o bastão por causa de uma falha de fechamento.
`CloseRoundUC` só mexe na memória (liquida as barras, expira os modificadores de fim de round,
abre o round seguinte); quem grava é o `room.go`, depois de soltar `r.mu`: o fim do round e a
linha do seguinte vão **juntos** na transação do turno que o mesmo comando fechou
(`TurnCloseData.NextRound`), ou numa só deles (`PersistRoundClose`) se nenhum turno fechou — um
comando do mestre, uma transação (dono do produto, 2026-10-02). `bars_updated` e `round_closed`
saem de `room.go` nessa mesma passada, depois da gravação.

> Nomenclatura: até 2026-10-02 esse campo se chamava `RoundExhausted` e o texto falava em
> "exaustão". O nome estava errado — o round acaba porque nenhuma ação na fila consegue mais
> pagar o preço; exaustão vai ser uma mecânica de verdade (dono do produto) — e saiu.

O que o `CloseRound` liquida em memória **não é durável** em lugar nenhum: o saldo que cruza para
o round seguinte e os modificadores do round vivem só na sessão (um reinício zera as barras —
perdido, não divergente). Por isso não há nada além das duas linhas de round para pôr na
transação.

Num round disputado sem nenhum turno (`ScheduleInput.Unstarted`), `best` tenta primeiro com o
portão. Se ninguém consegue pagar, a segunda passagem só permite abrir em dívida
quem tiver velocidade de pelo menos 1 em cada barra cobrada. A chave pode ser negativa.
O movimento empilhado e a continuação de uma finta ainda na fila seguem bloqueados.
A projeção desliga a marca depois da
primeira ação, então a prévia e a execução coincidem.

⚠️ **`ProjectOrder` e `SelectNext` compartilham a pontuação inteira, não só o desempate.** Os
dois passam pelo mesmo `RoundScheduler.best` — a chave é `Priority`. No empate, a continuação de uma
finta passa na frente. Nos demais empates vale quem entrou primeiro.

E `ProjectOrder` **simula o round para a frente**: escolhe o melhor, registra numa cópia do
estado das barras que ele abriu, tira da lista e repete. Pontuar tudo de uma vez contra o mesmo
`acted` só acerta a **primeira** posição — a segunda ação pendente de um personagem seria
chaveada como se a primeira não tivesse aberto. No exemplo canônico (preço 11; p2 pendente em 23
e 17, p1 em 20, p3 em 11) a passada única publica p2 → p1 → p2 → p3, e a mesa joga
p2 → p1 → p3 → p2, porque a chave da segunda de p2 cai para `média(23,17) − 11 = 9` assim que a
primeira abre. Nada real é mutado: a fila entrega cópia e o estado das barras é lido por um
overlay que morre com a chamada, então `RoundScheduler{}` continua valendo como zero value.

### A ordem projetada é do mestre; o resto da barra, do que já abriu

`bars_updated` (`BarsUpdatedPayload`, `internal/app/game/message.go`) é projetado por
destinatário (ver "As barras são por destinatário", acima). Carrega `seq`, os preços, o saldo e as
velocidades de cada personagem em ambas as barras e, para o mestre, a ordem projetada
(`MatchSession.ProjectedOrder`/`RoundScheduler.ProjectOrder`) — quem age a seguir e em qual
barra. **Nada que identifique a ação em si** entra no payload: sem ID de ação, arma, alvo ou
perícia. "A fila é secreta" vale também para a ordem e para toda velocidade ainda não aberta: o
jogador só enxerga o que o mestre já abriu.

### Um gotcha de teste: `rollActionDice` rola quase tudo, mas não é uniforme

`MatchSession.rollActionDice` sorteia, na chegada, todo teste que a action carrega — mas
**quantos dados caem depende do regime do round e da categoria de movimento**, não é "tudo,
sempre":

- **`Speed` (actionSpeed) só rola em `Race`, e só numa action que cobra a barra de ação.** Em `Free` ela é passiva — não há disputa sobre
  quem age primeiro, então não há o que rolar — e nenhum dado cai para ela
  (`match_session.go:590-594`). Um teste em `Free` que reserva uma face para a velocidade
  sorteia uma a mais do que o código consome, e todo número depois dela sai deslocado.
- **`Feint` é o dado da própria velocidade.** Existe só em `Race`, no lugar da Ligeireza. A finta
  que imita um ataque rola também o acerto falso, mas não o dano.
- **Cada `Skill`, `Move.Charge`, `Defense`, `Dodge`, `Attack.Hit`, `Attack.Charge` e
  o dano da arma** (a outra família de rolagem — os dados da própria arma, só `Primary`, sem
  vantagem) rolam **sempre que o campo correspondente existe na action**, em qualquer regime —
  nenhum deles depende de `Race`/`Free` nem de categoria de movimento. Uma action sem
  `Defense`, por exemplo, não sorteia nada por `Defense`; uma que o carrega, sorteia sempre.
- **`Move.Speed` rola sempre, exceto em `Shift`** e na finta que imita só movimento — decidido
  por `Move.Category`, não pelo round: `Dash` rola, `Shift` toma o valor passivo. A finta que imita
  ataque com movimento rola uma velocidade falsa (`Action.FakesMoveSpeed`), que só a mesa lê.

Um teste com fonte de dados roteirizada precisa contar exatamente esses sorteios, na ordem
certa, para o regime e a categoria de movimento da action em questão; foi achado instrumentando
a fonte depois que um teste passou com um número que só batia por coincidência. Do outro lado,
um teste **passivo não pode consumir dado nenhum** — um sorteio fantasma é inofensivo em
produção e venenoso em teste: drena a fonte roteirizada e desloca todo número que vem depois. É
por isso que tanto `Speed` em `Free` quanto `Move.Speed` em `Shift` pulam o sorteio — ambas são
passivas por definição, e testá-las mesmo assim quebraria qualquer script de dados a partir
dali.

⚠️ **Esta lista é da Fase 3 e não cobre reações — está incompleta hoje.** Na Fase 3, `Repel`
não tinha ramo nenhum em `rollActionDice`: repelir nunca sorteava dado. A Fase 4 fechou essa
lacuna (era um defeito, não uma omissão de design — ver "Repelir nunca rolava" abaixo) e
`Repel` entra no sorteio como `Defense`/`Dodge`. A lista completa, com a aritmética exata de
quantas faces cada peça consome, está em "Quantos dados cada reação consome", na seção da
Fase 4.

## O que a Fase 4 fixou no motor

### O tipo mora em `action.ReactionKind`, e `Bars()` responde pelo tipo

`entity/action/reaction_kind.go` traz os sete valores do catálogo (`nothing`, `dodge`,
`closedDodge`, `escape`, `escapeGuard`, `closedEscape`, `repel`), exatamente como fechado em
"O tipo da reação é declarado, não inferido" acima. `ReactionKind.Bars()` responde o custo
lendo o **tipo declarado**, não a forma do payload — é a decisão registrada ali chegando ao
código.

`Bars()` **pode devolver vazio**, e só para reações. A invariante antiga ("`Bars()` nunca é
vazio") continua valendo para `Action.Bars()`, porque o escalonador precisa precificar toda
action que agenda — e reação **não é agendada**: não entra na `activeQueue`, não é escolhida
por `RoundScheduler`. Vazio é a resposta correta para `nothing`, `dodge` e `closedDodge`, que
não cobram bar nenhuma. Nenhum caller quebra: os quatro métodos de `RoundScheduler` só veem a
fila, e `recordActed`/`chargeReactionBars` iteram o slice que `Bars()` devolve — iterar vazio é
no-op.

`ReactionKind.RequiredComponents()` e `Displaces()` vivem ao lado de `Bars()` no mesmo tipo,
não duplicadas em outro lugar: um kind sabe sozinho do que precisa para ser bem-formado e se
desloca ou não.

### `action.Repel` chega, `enum.DodgeCategory` sai

`Repel` (`entity/action/repel.go`) tem a mesma forma de `Defense` — arma e teste — porque é o
mesmo gesto lido contra uma escada diferente. A arma importa duas vezes: é com o que se repele,
e num quase-acerto (aparar) a defesa dela é o que reduz o golpe que segue para o próximo alvo.

`enum.DodgeCategory` foi **removida** — checado: nenhuma referência sobra no código. Era o
mesmo eixo do `ReactionKind`, só que estritamente menos expressivo (`Scape` sozinho não
distinguia os três escapes), e mantê-la ao lado seria estado redundante capaz de discordar de
si mesmo.

### A fronteira recusa reação sem o componente que o tipo exige

`action_mapper.go` lê `ReactionKind.RequiredComponents()` e confere cada componente contra o
que o payload realmente carregou — `dodge` exige `Dodge`, `repel` exige `Repel`, os escapes
exigem `Dodge` **e** `Move` (via `Displaces()`). Faltando um, o WS devolve erro
(`"reaction %q must carry a dodge"` etc.) **antes** de a reação chegar ao domínio.

Isso substitui o que a Fase 4 herdava: uma reação malformada não é mais derivada contra um
`RollCheck` vazio — o que silenciosamente virava o pior resultado possível para quem a mandou
(`Total = 0`, pior que a passiva que substituía, ou `RungFailure` garantido num repelir). Era
um bug de cliente disfarçado de resultado de jogo; agora é um erro de WS, no mesmo padrão que
uma categoria de movimento não suportada já usava.

### `service.ResolveReaction` — as sete linhas do catálogo, e a escada do repelir

`reaction_collision.go` deriva as sete reações, pura como tudo desde a Fase 2 — todo dado já
caiu na chegada (attach), `ResolveReaction` só lê `RollCheck.Attempts`. `ReactNothing` recusa
até as passivas e retorna cedo. `ReactRepel` vai para `resolveRepel`, que lê a escada de margem
que a Fase 2 escreveu como função pura e nunca ligou — é aqui que ela liga. As outras cinco
passam por `dodgeAndReserve`: reflexo sempre, Evasão só nas variantes fechadas, com o pior dos
dois contando como "a esquiva" e a diferença virando reserva.

### O escape: esquiva **e** movimento, e a peça só no fechamento (B13)

Um escape é uma esquiva que se move, e o movimento é um **teste próprio contra a mesma CD** — o
acerto do atacante. Para todo `ReactionKind` com `Displaces()` (`escape`, `escapeGuard`,
`closedEscape`), `ResolveReaction` lê:

- `dodgePassed = Dodge.Total >= HitTotal`;
- `movePassed = Move != nil && Move.FinalSpeed >= HitTotal` — o `FinalSpeed` já é o `Accelerate`
  rolado no `Dash` e o `Brake` passivo no `Shift` (`deriveSpeeds`);
- **`Avoided = Escaped = dodgePassed && movePassed`.**

Não escapou → o golpe é lido como se o alvo tivesse ficado: o `escapeGuard` cai para a defesa
(`KeepsDefault`), os outros tomam o golpe inteiro. O veredito viaja em
`ReactionOutcome.Escape` e `CharacterResult.Escape` (`service.EscapeResult{MovePassed,
DodgePassed, Escaped, Landing}`), `nil` fora dos escapes.

**Onde a peça de um escape que falhou vai parar não é regra do motor** — é do desenho da
colisão, que não existe. Até existir, é o **mestre** quem decide, pelo `edit_action`
(`escapeLanding`): a escolha fica no `Turn` (`SetEscapeLanding`/`ClearEscapeLanding`, por
`reactionId`), validada por `MatchSession.SetEscapeLanding` (só reação do turno aberto com
`Displaces()`, posição dentro da grade), e o `TurnResolver` a copia para
`CharacterResult.Escape.Landing` **só enquanto o escape falha** — a escolha é permanente com o
turno aberto, mas um escape que passa vai ao destino, qualquer que seja ela.
`ResolveReaction` nunca preenche `Landing`.

**Nenhum escape desloca na abertura da reação** — qualquer um pode falhar. No fechamento, pelos
três verbos que fecham, `Room.applyClosedEscapes` lê o `cr.Escape` da resolução liquidada (uma
fonte só para "escapou") e aplica: `Escaped` → destino; senão `Landing` → onde o mestre
escolheu; senão a peça fica. O veredito é persistido com a resolução (`turns.resolution`) e
volta no histórico REST.

> **Regra conhecida, não implementada:** o movimento **soma** à esquiva, o que torna escapar
> mais fácil que esquivar parado. Quando a colisão existir, a soma entra em `Dodge.Total`
> antes das duas comparações (há um `TODO(collision)` no ponto exato, em
> `reaction_collision.go`).

> **A condição do mestre chega a todo resolvedor** (Fase 8). `deriveReflex`, `deriveEvasion`,
> `resolveRepel` e a defesa padrão leem a `Condition` da rolagem correspondente; o `moveSpeed`
> da fuga chega por `deriveSpeeds`, na sessão. (Antes da Fase 8, só `hit`, `speed` e `moveSpeed`
> chegavam: uma condição em `dodge`, `defense` ou `repel` era aceita, gravava o override e não
> mudava o resultado.) Ver "O que cada condição move, e onde ela mora", na edição do mestre.

### A cadeia: `ChainState`, `Reduce`, e a ordem de abertura do mestre

Com vários alvos a colisão não é `f(action, reactions[])` — é uma caminhada:
`ataque₀ → resolve(alvo A) → ataque₁ → resolve(alvo B) → …`. `service.ChainState` (`Residual`,
`Stopped`) é o que uma resolução deixa para a próxima, e `Reduce` aplica o desfecho de um alvo
sobre o golpe que segue: esquivou não gasta nada; repeliu para tudo; defendeu subtrai a defesa
da arma que defendeu; acertou subtrai a armadura do alvo. Parado não é cancelado — quem vem
depois de um repel bem-sucedido ainda resolve e ainda narra, só não pode mais ser atingido.

`Reduce` checa **`Defended` antes de `Avoided`**, de propósito: um quase-acerto no repelir
(`RungNearMiss`) é os dois ao mesmo tempo — dano zero para quem aparou **e** conta como
defendido para quem vem depois, porque é a arma de quem aparou que reduz o golpe adiante. Checar
`Avoided` primeiro deixaria o golpe seguir inteiro e a defesa da arma nunca faria o único
trabalho que lhe cabe nessa linha.

`buildChainOrder` é a ordem da caminhada em si: primeiro toda reação **aberta**, na ordem em
que **o mestre abriu**, depois quem sobrou, na ordem em que o ataque nomeou os alvos — **cada um
com a reação anexada a ele, aberta ou não** (corrigido em 2026-10-12: até então quem sobrava
entrava sem reação, com as passivas, mesmo que tivesse mandado uma e ela já tivesse cobrado as
barras — o contrário do que "Encerrar o turno com reactions pendentes" sempre disse).
`Turn.reactions` é ordenado por **attach**, que não é a ordem de abertura — um alvo pode
anexar muito antes de o mestre chegar nele — e andar pela ordem de anexação em vez da ordem de
abertura destruiria a única coisa que esta fase entrega: que a ordem em que o mestre abre muda
o resultado. `Turn.OpenReaction` é idempotente por ID de reação, não por ator, então
`buildChainOrder` guarda um `covered` por ator dentro do próprio loop — sem ele, um segundo
`open_reaction` idempotente do mesmo ator produziria um segundo `chainStep` para o mesmo alvo:
um `CharacterResult` a mais, dano aplicado duas vezes, payout duplicado no fechamento.

⚠️ **Não existe regra rígida aqui — só o default por tipo de reação.** `Reduce` é comentado
explicitamente como a tabela padrão; o mestre pode sobrepor a qualquer momento, e essa
superfície de override (`SystemData`) é da Fase 5. Não a construa aqui.

### Cobrança no attach, nunca no open, nunca negada por saldo

`AttachReaction` roda `rollActionDice` na chegada. Se a reação **não** é grátis
(`!r.ReactionKind.IsFree()`), ela consome a action pendente, deriva a velocidade com o viés de
Desvantagem quando havia algo para trocar, e cobra a barra — tudo ali, não na abertura.
`chargeReactionBars` só grava em `Race` (pela mesma razão que `recordActed`: uma barra que
nunca precificou não tem o que cobrar), e nunca checa saldo antes de debitar: **reação nunca é
recusada por falta de barra**, ela só deixa o personagem mais atrasado no round seguinte. É a
mesma regra já dada para a segunda ação — o que a rolagem decide não é *se* você age, é *quanto
isso custa depois*.

⚠️ **Em aberto para o dono do produto — sem teste que cubra hoje.** Quando um personagem tem
**os dois** pendentes ao mesmo tempo — uma ação combinada (`Move`+`Attack`, uma `Action` só,
ocupando as duas barras) **e** uma move action separada — e reage com um escape (que cobra as
duas barras), `consumePendingFor` varre bar por bar, independentemente: para `BarAction` acha
e extrai a combinada; para `BarMove`, com a combinada já fora da fila, acha e extrai a move
separada que sobrou. Pelo código, isso consome **as duas**, não só a combinada — o que não é o
que a frase "ação combinada conta uma vez, e vai" (na seção "Reações" acima) parece prometer.
Essa frase é um parêntese, não uma regra escrita, e nenhum teste força esse cenário. **Pergunta
para o dono do produto:** o escape deveria consumir só a combinada, deixando a move separada na
fila? Até essa resposta existir, o comportamento é o que o código faz, não o que a frase supõe.

### `match.Modifier` diz o quê, contra quem, e por quanto tempo

Três campos novos substituem o que a Fase 1 tinha: `Applies Dimension` diz **o quê** —
`DimActionSpeed` (a reserva de duelo) ou `DimDodge` (a reserva da esquiva fechada), a mesma
distinção que fechou o "conflito no Bias" registrado no fim da seção "Reações" acima. `Against
Scope` diz **contra quem**, com três formas — `ScopeAnyone`, `ScopeOnly(id)`,
`ScopeAllBut(id)` — porque um ponteiro nulo-ou-um-alvo não consegue expressar "todo mundo menos
o duelista atual", que é exatamente a reserva da esquiva fechada. `ExpiresAt Lifetime` diz **por
quanto tempo**: `EndOfTurn`, `EndOfRound` e, para os três modificadores do duelo,
`LifetimeNextOwnAct` — até a próxima ação ou reação de quem os ganhou, ou até o fluxo disputado parar
para ele (ver "Até quando vale um modificador do duelo"). A Fase 4 tinha posto ali um
`LifetimeNextTurn` (demoção em `AdvanceTurn`: vivo até o fechamento do turno seguinte **da
partida**, de quem fosse); a correção de 2026-12-19 o trocou, porque o bônus quase nunca alcançava
a ação do próprio personagem. `AdvanceTurn` segue ligado no fechamento do turno e só descarta
`EndOfTurn`; `Expire(EndOfRound)` segue em `CloseRound`.

### `open_reaction` / `reaction_opened`, e o `PendingReactions` que os liga

`open_reaction` é master-only, abre uma reação por ID e devolve `reaction_opened`
(`TurnID`, `ReactionID` e, desde a Fase 7, a própria `Reaction`) à mesa inteira — público
porque de quem é a vez de narrar, e com o quê, é público. A reação vai **cortada por
destinatário** pela mesma regra do `turn_opened` (`reactionWireLocked` → `turnActionWireLocked`:
mestre `Full`, o resto `ProjectAction` + `Opened`, `move.position` pelo portão de fog da peça
do reator), por isso pela pista direta, antes do `resolution_updated` recomputado. O cálculo da
colisão (`CharacterResults`, dano projetado) continua só do mestre, em `resolution_updated`,
enquanto o turno está aberto. Contrato: `match-combat-ws.md` § `reaction_opened`.

`TurnResolution.PendingReactions` é o que fecha o ciclo: cada reação **anexada e ainda não
aberta** (a padrão sentada e o `nothing` inclusive), com
`ReactionID`, `ActorID`, `Kind` e `Seated` (a padrão que a sessão sentou e o alvo ainda não
respondeu). Sem ela, `open_reaction` era inalcançável a partir de um cliente de verdade —
nenhuma mensagem publicava o ID de uma reação antes de ela ser aberta. Desde 2026-10-12 a
reação não aberta **está** na caminhada (`CharacterResult.ReactionID`, com `ReactionOpened`
falso), depois de todas as abertas; esta lista é o que deixa o mestre escolher a **ordem**, que é
o poder que abrir carrega.

### Repelir nunca rolava — a reação mais difícil era a pior escolha possível

`rollActionDice` tinha ramo para `Speed`, `Feint`, cada `Skill`, `Move.Speed`, `Move.Charge`,
`Defense`, `Dodge`, `Attack.Hit`, `Attack.Charge` e o dano da arma — e nenhum para `Repel`.
`Repel.RollCheck.Attempts` ficava no zero value para sempre, `RollCalculator.Derive` totalizava
`perícia + 0` toda vez, a margem contra qualquer acerto real saía profundamente negativa, e
`ClimbLadder` sempre devolvia `RungFailure` — que é justamente o degrau que **também** abre mão
das passivas. Repelir não era só fraco: era estritamente a pior escolha possível, sempre, e três
dos quatro degraus da escada (`RungGreatSuccess`, `RungSuccess`, `RungNearMiss`) eram
inalcançáveis em produção, embora a escada em si estivesse correta desde a Fase 2. Nenhum teste
pegava isso porque todo teste de repelir existente anexava a reação sem componente `Repel` —
correto para o que aqueles testes checavam (contabilidade de barra), não a rolagem.

**Corrigido**: `rollActionDice` ganhou `if a.Repel != nil { test(&a.Repel.RollCheck) } }`, ao
lado do ramo de `Dodge` a que pertence.

### A reserva da esquiva fechada era escrita e nunca lida

`dodgeAndReserve` sempre bancou a reserva (`Dimension: DimDodge`, `Against:
ScopeAllBut(atacante)`) no ledger do alvo — mas `reaction_collision.go` nunca lia `in.Ledger`
de volta, e `resolveCharacterStep` nunca preenchia `ReactionInput.Ledger`. A mecânica inteira
descrita em "A escada de resultados" acima — a reserva de quem esquivou fechado valendo contra
quem vem de fora do duelo — não fazia nada.

**Corrigido**: `ResolveInput` ganhou `Statuses map[uuid.UUID]*match.CharacterStatus`
(read-only), `MatchSession.ResolveTurn` passa `s.statuses`, e `resolveCharacterStep` lê
`in.Statuses[step.targetID]` para popular `ReactionInput.Ledger`. `deriveReflex` **e**
`deriveEvasion` agora leem essa reserva — as duas, porque as variantes fechadas contam o pior
dos dois testes como "a esquiva", e a reserva precisa alcançar qualquer um dos dois que acabe
sendo esse.

### Armadura reduz zero

`ChainState.Reduce` subtrai `armour` da linha "acertou" — mas não existe entidade de armadura
no código, nem campo de ficha para ela, então `turn_resolver.go` declara `const armour = 0` e é
isso que entra na conta hoje. A linha está codificada porque a **forma** é o que importa,
exatamente como `ApplicableDefense` já codifica as linhas de tipo de dano que ainda não sabe
ler. Não construa um modelo de armadura para preencher isto — é trabalho de uma fase futura.

### Quantos dados cada reação consome

Como a Fase 3 fez para actions, mas para reações — a próxima pessoa escrevendo um teste
roteirizado precisa exatamente disto, ou vai achar por instrumentação como esta fase achou.

⚠️ **A armadilha real não é "quais campos rolam" — é quantos dados cada teste consome.** Desde a
fase 2 (spec §16.4 item 28), `RollCalculator.Roll` (chamado por `rollActionDice`, para **todo**
teste do conjunto de dados da partida — `MatchRules.DiceSet`, 2 D10) rola **só o conjunto**
(`Primary`, 2 dados no 2D10, 1 no D20). Antes rolava dois conjuntos (`Primary` + `Secondary`) e um
teste 2D10 consumia **quatro** faces; **não é mais assim**. Os dados extras só caem quando um viés
os pede, **um por nível** (e, num passivo, o conjunto também cai nessa hora), então um roteiro de
teste que não usa viés consome **metade** do que consumia. Só o dano da arma (`RollCalculator
.RollDice`, chamado à parte, fora do laço de `test()`) rola o conjunto da arma — 2 dados para uma
Espada (D10+D4) — sem vantagem, porque dano não tem.

Por reação (os nomes das perícias são derivados no `buildAction`; o payload não decide nenhum), sem
viés, em 2D10:

| `ReactionKind` | O que rola | Faces (teste 2D10 = 2) |
|---|---|---|
| `nothing` | nada — recusa até as passivas | 0 |
| `dodge` | `Dodge` (Reflexo) | 2 |
| `closedDodge` | `Dodge` (Reflexo) + a perícia `Evasion` em `Skills` | 4 |
| `escape` / `escapeGuard` | `Dodge` (Reflexo) + `Move.Speed` se a categoria não for `Shift` | 2, ou 4 se `Move.Category == Dash` |
| `closedEscape` | `Dodge` (Reflexo) + `Evasion` em `Skills` + `Move.Speed` se não for `Shift` | 4, ou 6 se `Dash` |
| `repel` | `Repel` | 2 |

**Com viés**, cada teste lido com N níveis líquidos pede N dados a mais (e um passivo lido com viés
pede o conjunto **mais** N: 2+N no 2D10), na primeira vez que o viés o pede e uma vez só. Um status
que força a defesa padrão a ser rolada (Guarda aberta) faz o conjunto dela cair quando a resolução a
lê. Um teste em **falha automática** não rola nem pede nada.

Um alvo que não anexa nem abre reação nenhuma (silêncio, ou `nothing`) não consome dado algum —
`resolveCharacterStep` aplica a passiva sem tocar a fonte de dados.

**Exemplo real** (`TestE2E_AreaAttackWithThreeTargetsReactingDifferently`): ataque de Espada
contra três alvos, A repele. O plano original previa 6 faces (`6,4,7,3,7,4`); o consumo real é
**10** com a regra antiga (dois conjuntos por teste); com a da fase 2 é **6**: `Attack.Hit` (2D10,
2 faces) + dano da Espada (D10+D4, 2 faces, conjunto único) + o `Repel` de A (2D10, 2 faces) = 6.
B (`nothing`) e C (silêncio) não consomem nada.

### O caminho de escrita estava quebrado desde a Fase 2

`actions.actor_uuid` referenciava `users(uuid)`. Mas o `actorID` virou o **sheetUUID** na Fase
2, e a FK nunca acompanhou: **todo** `PersistTurnClose` de uma partida real falhava com
`23503`, e `room.go` loga e segue. Nada de partida nenhuma foi persistido desde então.

O teste de integração passava porque **ele mesmo** passava um user UUID como ator — testava a
semântica antiga. É o gotcha durável desta seção: um teste que constrói o dado errado não
prova nada, e não há como notar isso olhando só se ele está verde.

| O que estava errado | O que passou a valer |
|---|---|
| FK de `actor_uuid` → `users` | → `character_sheets` (`NOT VALID`, porque as linhas antigas não são legíveis por ninguém) |
| Reações nunca escritas | `PersistTurnClose` grava a action **e** `t.GetReactions()`, nessa ordem — `react_to_uuid` aponta para a action, na mesma transação |
| `ReactionKind` e `Repel` sem coluna | colunas `reaction_kind` e `repel` |
| `deriveActionType` inferia tipo de reação pela forma | reação nunca é classificada por forma: `type = "reaction"`, e `reaction_kind` diz qual |

A FK apontar para `character_sheets` é também o que permite persistir turno de **NPC** — uma
ficha sem `player_uuid`. Com a FK em `users`, isso era impossível por construção, e teria
mordido o rostering de NPC bem depois, longe daqui.

⚠️ **O resultado do turno continua não sendo persistido** — nem dano, nem margem, nem
desfecho, só a declaração. E recalcular depois é impossível: o ledger daquele instante não
existe mais. O Action History da Fase 5 precisa disso, e é **decisão de forma dela**, não
consertável aqui.

## O que a Fase 5 fixou no motor

### `CloseOpenTurn` é o único jeito de fechar um turno

`MatchSession.CloseTurn` pulava `closeOpenTurn`: encerrava o turno sem resolvê-lo, sem aplicar
dano e sem avançar ledger nenhum, e não reportava erro fazendo isso — um comedor silencioso de
dano. Foi apagado e substituído por `CloseOpenTurn`, que passa pelo mesmo caminho privado que
`OpenNextAction`/`PullAction` já usavam para fechar o turno anterior. Não sobrou um segundo
jeito de fechar turno que esqueça de resolver.

### A recusa é do servidor; `confirm: true` é a resposta

`close_turn` não é um comando cego. `CloseTurnUC` olha `Turn.UnopenedReactions()` — reações
anexadas que o mestre nunca deu a palavra — e recusa fechar enquanto sobrar alguma, devolvendo
`close_turn_refused` com a lista de quem ficou de fora. O mestre decide se aquilo importa e
reenvia com `{"confirm": true}`; não existe um segundo cálculo de "tem certeza?" no cliente,
porque o servidor já fez a única pergunta que precisa ser feita.

### A projeção tem DOIS eixos — tempo e classe — e moram no mesmo lugar

`Room.publishResolution` decide o eixo TEMPO: enquanto `!res.IsSettled`, só o mestre recebe
`resolution_updated` — o cálculo é dele até o turno fechar, isso não mudou desde a Fase 2.
Só uma resolução **assentada** (`IsSettled == true`, turno com `finishedAt`) é candidata a
chegar à mesa inteira. Quando chega, `service.ProjectResolution`/`service.ProjectAction`
decidem o eixo CLASSE — mestre, dono, ou todo o resto — pela mesma política de três guichês
(`Viewer.SeesAllOf`). O Action History (`GET /matches/{uuid}/history`) reusa as MESMAS duas
funções para projetar o histórico já assentado por destinatário; não existe um segundo filtro
duplicado no caminho REST.

### O rótulo é o vazamento

`publicKind` rebaixa `closedDodge`→`dodge` e `closedEscape`→`escape` para quem não é dono nem
mestre — o NOME já contava que havia uma Evasion embutida, então o nome é a coisa que se
esconde, não o número. Um espectador deduzir a partir de `bars_updated` (uma esquiva fechada
cobra uma barra onde a padrão cobra duas) é legítimo — a dedução exige trabalho e os números já
são públicos por design. Ser avisado de graça pelo rótulo não é a mesma coisa.

### `turns.resolution` guarda a resolução ASSENTADA

`PersistTurnClose` grava a resolução settled em `turns.resolution` (nullable — um turno nunca
resolvido fica `NULL`). O formato é um `resolutionRecord` explícito, não `json.Marshal` direto
em `service.TurnResolution`: `battle.Blow` não exporta campo nenhum (serializaria como `{}`,
um buraco silencioso, e por doc próprio não carrega números mesmo) e `match.Scope` mantém
`kind`/`id` privados (um `Payout.Against` se perderia do mesmo jeito calado). Ser explícito
corta nos dois sentidos: toda omissão — `Blows`, `ReactionResults` (branch ainda não
implementado no `Resolve`, um stub gravado pareceria assentado sem ser) e `PendingReactions`
(estado transitório do mestre, não um desfecho) — é escolhida e documentada no próprio record,
não um acidente de reflection.

### A edição pousa na action; `Derive` é o chamador que `RollAttempts` sempre teve

`ApplyMasterAction` edita a action AO VIVO — não existe uma versão paralela para mesclar na
leitura, porque a action editada JÁ É a action. O preço é que o original se perde no objeto
vivo, e é exatamente por isso que a captura de override existe (próxima seção). A edição nunca
re-rola dado: `RollCalculator.Derive` lê os dados que `RollAttempts` guarda desde que a action
chegou, e reler várias vezes — uma por edição do mestre — nunca é um re-sorteio. Um viés que cresce
tira só os dados que faltam, uma vez (`TopUp`, no comando que o leu — ver *Rolagem*). A
economia também não se mexe: barras cobradas, `Speed`s registrados e a ordem já jogada ficam
como estavam — `bars_updated` já estava no ar desde antes da edição existir, e refazer o preço
reordenaria o que já foi jogado.

### Skills removidas estacionam seus dados; `overridden_action_values` guarda o ORIGINAL

Duas peças, uma tabela. `applySkillEdit` já resolvia o problema mais estreito antes desta fase
— uma skill removida e depois readicionada lê os MESMOS dados de volta, em vez de rolar de
novo — guardando-os num mapa em memória enquanto a skill está fora. A Fase 5 generaliza a ideia
para o mestre: `captureOverride` grava, na tabela `overridden_action_values`, o valor que um
edit está prestes a DESLOCAR — nunca a edição em si — **uma linha por campo**, não uma por
edição. Duas propriedades caem disso de graça: reverter é de graça (editar de volta ao original
apaga a linha, `TestOverrideCapture/editing_back_to_the_original_erases_the_capture`,
`internal/application/match`) e um erro seguido do conserto não deixa ruído nenhum para trás.
`TakeOverridesFor` drena as duas listas — overrides e dados-estacionados — no fechamento do
turno, sob o mesmo `r.mu.Lock()` que já protegia o resto do `persistClosedTurn`.

### Antecipação e fechamento

`MatchSession.pullAction` valida a existência e as dependências sob a trava da sala antes de
`closeOpenTurn`. A recusa não produz transição, gravação ou anúncio de barras. O fechamento
válido pode retirar a pendente. Nesse caso, `Closed` sem `Opened` é sucesso, com os descartes do
status. Caso contrário a prioridade e os preços já consideram os modificadores do duelo que
acabou e ainda incluem a ação escolhida.

### `action_queued` fecha o buraco do `pull_action`

`pull_action` sempre existiu, mas era inalcançável por um cliente real: nada nunca disse ao
mestre o ID de uma action que acabou de entrar na fila. `action_queued` (master-only, como o
resto da fila — `TestActionQueuedReachesOnlyTheMaster`) fecha esse buraco: o mestre aprende o
ID pelo `enqueue_action` de qualquer jogador e pode usá-lo de volta em `pull_action` para abrir
aquela ação específica fora de ordem.

### Um turno fechado não pode mais ser descartado quando o próximo falha em abrir

`OpenNextActionUC`/`PullActionUC` fechavam o turno anterior (aplicando o dano, já persistido em
memória) e SÓ DEPOIS tentavam abrir o próximo — mas devolviam `return nil, err` em qualquer
erro de abertura, descartando o resultado inteiro, turno fechado incluído. Não era uma corrida:
era determinístico contra uma fila vazia no reopen. Os dois use cases agora devolvem a metade
fechada junto do erro sempre que `tr.Closed != nil`, e `room.go` processa esse fechamento
(persiste, publica a resolução, transmite as barras) antes de reportar o erro ao mestre, em vez
de depois.

### A edição do mestre parou de apagar a desvantagem de troca de uma reação

`ApplyMasterAction` re-derivava velocidades com um `systemBias` fixo em 0 — então editar
qualquer condição não relacionada numa reação que já havia deslocado uma action na fila
(`systemBias -1`, imposto por `AttachReaction`) achatava essa desvantagem de volta a neutro em
silêncio, sem que nada a jusante pudesse notar a deriva antes de `persist_turn_close.go` gravar
a velocidade corrompida no banco. `Action.SystemBias` agora guarda o bias: `deriveSpeeds` grava
o valor que acabou de aplicar, e `ApplyMasterAction` re-deriva com esse valor guardado em vez
de um literal 0. Nenhum ponto de chamada consegue mais aplicar um bias sem registrá-lo, porque
`deriveSpeeds` é o único lugar que escreve `SystemBias`.

### `ORDER BY` do histórico precisou de `t.uuid` como desempate

`insertAction` grava o mesmo timestamp como `created_at` e `finished_at` da action de um turno
e de cada uma de suas reactions, então dois turnos do mesmo round empatando em `finished_at` é
a norma, não uma borda — e sem `t.uuid` como desempate, as linhas podiam intercalar e uma
reaction de um turno ser lida como a action própria de outro. `FindMatchHistory` agora ordena
por `t.finished_at, t.uuid`. **Dito com honestidade**: o teste de cobertura
(`TestFindMatchHistoryDoesNotInterleaveTurnsThatTieOnFinishedAt`) não reproduz de forma
confiável a falha pré-fix neste ambiente Postgres — a correção é correta pela semântica do SQL
(um `ORDER BY` sem desempate não garante ordem estável entre linhas empatadas), não por um RED
observado.

### `action.Option` é uma interface selada

A primeira tentativa de fechar a janela de mutação de ID (`Action.ReconstructID`, um método
exportado que qualquer chamador podia invocar num ponteiro vivo — `MatchSession.PendingActions()`
e `Turn.ActionRef()` distribuem esses ponteiros) trocou um método exportado por uma closure
exportada (`WithReconstructedID` devolvendo `func(*Action)`): **relocou** a janela em vez de
fechá-la — qualquer pacote importando `action` podia obter a closure e invocá-la direto num
`*Action` vivo, sem passar por `NewAction`. `Option` virou uma interface cujo único método,
`apply`, não é exportado. Pela especificação da linguagem, um nome de método não exportado só é
o MESMO método entre dois tipos quando ambos são declarados no mesmo pacote — então nenhum tipo
fora de `action` implementa `Option`, e nenhum chamador fora de `action` escreve `opt.apply(x)`
mesmo tendo um valor `Option` legítimo em mãos. O acesso a campo do Go é léxico: ele restringe
ONDE o código que toca um campo privado pode ser ESCRITO, não onde o valor resultante pode ser
CHAMADO — é essa distinção que a primeira tentativa errou.

Editar `Action.Skills` altera a lista legada. O total de cada entrada (`RollCheck.Result`)
inclui a condição do mestre e os efeitos de status. Para alterar a
[corrente de testes](#a-corrente-de-testes), use os [comandos da corrente](../api/match-skill-tests.md#164-os-quatro-comandos-do-mestre).

## Pendências estruturais

| Item | Situação |
|---|---|
| `RollCalculator` | ✅ Fase 1 — `Roll` sorteia o conjunto uma vez (a fase 2 trocou o `Secondary` pelos extras de viés, `TopUp`), `Derive` recalcula quantas vezes o mestre editar. ✅ Fase 2 — a `MatchSession` o chama na chegada da action, e ganhou o seam `RollSource` |
| `TurnResolver` — ramo `character` | ✅ Fase 2 — acerto, esquiva por reflexo e defesa passivas, dano e `CharacterResult` |
| `CharacterStatus` | ✅ Fase 1 — `ResourceBar` (duas barras), `ModifierLedger`, `Stance` reservado |
| `battle.Blow` | ✅ Fase 2 — construtor e acessores; `defense` virou ponteiro (nil = defesa passiva) |
| `action.Initiative` | órfão; `ChangeMode` ignora o parâmetro |
| `buildAction` | ✅ Fase 2 — mapeia o payload inteiro, com a fronteira `string → enum.SkillName` e `→ enum.WeaponName` |
| Tabela `SystemData` | ✅ Fase 5 — nome real `overridden_action_values`: uma linha por campo deslocado, guardando o ORIGINAL; reverter ao valor original apaga a linha |
| Onde mora a diferença acumulada | ✅ Fase 1 — `ModifierLedger` no `CharacterStatus`, com `AgainstID`, `ExpiresAt` e `Source` |
| Conflito no `Bias` | ✅ Fase 1 — `RollCondition.Bias` é do mestre; o viés do sistema é um `Modifier` de `Source: system`, e o `RollCalculator` soma os dois em `Derive` |
| Tela de enviar action | **não existe no front** — Fase 6 |
| Escada de margem | ✅ Fase 2 — `service.ClimbLadder` como função pura, sem reação ligada nela. ✅ Fase 4 — `resolveRepel` liga o repelir; sucesso, aparo e falha decidem contato. O saldo considera também as velocidades |
| Aplicação do dano na ficha | ✅ Fase 2 — dry-run em toda resolução, aplicado uma vez no fechamento do turno e persistido via `UpdateStatusBars`, na transação do turno (`PersistTurnClose`) |
| `PriorityQueue` | ✅ Fase 3 — deixou de ser heap; virou lista simples, chave calculada em `RoundScheduler` na hora da seleção |
| `BarEconomy` / `RoundScheduler` | ✅ Fase 3 — preço por barra, média sem truncar, porteiro duplo (`IsEligible`), chave (`Key`), carry-over com teto (`CloseBalance`), projeção da ordem (`ProjectOrder`) |
| Fechamento do round | ✅ Fase 3 — `RoundScheduler.AnyEligible` nega, `OpenNextActionUC` chama `CloseRoundUC` (primeiro chamador que ele ganha), `room.go` grava o fim do round com o seguinte (na transação do turno, ou numa só deles) e emite `round_closed` |
| `RoundMode.Race` | ✅ Fase 3 — alcançável via `ChangeRoundModeUC`/`change_round_mode`, master only. Iniciativa continua fora — `action.Initiative` segue órfão |
| `bars_updated` | ✅ Fase 3 — broadcast com `seq`, preços, saldos/velocidades por personagem e a ordem projetada; nada que identifique a action |
| `ReactionKind` | ✅ Fase 4 — sete valores declarados no envio, `Bars()`/`RequiredComponents()`/`Displaces()` no próprio tipo; `enum.DodgeCategory` removida |
| `service.ResolveReaction` | ✅ Fase 4 — as sete linhas do catálogo, pura, mais a escada do repelir ligada |
| Cadeia com vários alvos | ✅ Fase 4 — `ChainState.Reduce`/`buildChainOrder`, andando por reação aberta na ordem do mestre, depois pelos alvos restantes. Override do mestre é Fase 5 |
| Custo da reação | ✅ Fase 4 — cobrado no attach, nunca no open, nunca negado por saldo; `match.Modifier` ganhou `Applies`/`Against`/`ExpiresAt` (hoje `next_own_act` nos três do duelo — ver "Até quando vale um modificador do duelo") |
| `open_reaction` | ✅ Fase 4 — `open_reaction`/`reaction_opened`, e `PendingReactions` em `resolution_updated` (master-only) fecha o ciclo — sem isso o ID de uma reação anexada era inalcançável por um cliente real |
| Persistência do turno | ✅ Fase 4 (fix) — FK de `actor_uuid` para `character_sheets`, reações gravadas com a action, colunas `reaction_kind`/`repel`. ✅ Fase 5 — o resultado assentado também é persistido, em `turns.resolution` |
| Action History (leitura) | ✅ Fase 5 — `GET /matches/{uuid}/history` lê a árvore Scene→Round→Turn→Action, projetada por destinatário com `service.ProjectAction`/`ProjectResolution`, as mesmas funções da difusão ao vivo |
| Armadura | reduz zero — não existe entidade nem campo de ficha; a linha está codificada em `ChainState.Reduce`, o valor não. Fase futura |

## Agarrão e esmagamento

`Attack.GrabHitSkill` valida o modo e fixa o acerto sem proficiência. A sessão
valida o alvo antes de gastar a barra e repete a validação na edição. No agarrão
a corrente só modifica o acerto. Uma reação de alvo anterior que já estava aberta
não acrescenta outro alvo. `buildChainOrder` restringe o percurso aos alvos
atuais de qualquer ataque antes de calcular dano, devolução ou transmissão.
O agarrão não consome os dados de dano do Punho.

`ResolveReaction` decide o contato, sem derivar a Defesa comum. Em Repelir, margem
de −1 a −9 apara. Em −10 o ataque já alcança o alvo, inclusive no golpe comum.
`resolveGrabStep` pede os dados de Agarrar, da resistência ativa e, se necessário,
da Defesa do corpo. Cada conjunto mora em `Turn` por alvo e finalidade, menos o de
Agarrar, que é um só por turno: é a rolagem de quem ataca, e trocar o alvo não a refaz. A sessão
só completa os dados pedidos, inclusive após veto, troca de reação e reconexão.
Os dados que a defesa e o reflexo da reação padrão rolam por viés também moram em `Turn`
por alvo (`DefaultDefenseRef`, `DefaultDodgeRef`): trocar a reação e voltar não os rola de novo.

`ResolveGrab` compara os totais. No empate há vitória sem dano. Apenas a diferença
positiva pede Defesa, inclusive se o alvo escolheu não reagir. `defenseBlocked`
confere também `CannotReact`. Se o teste que derrubou a reação compromete o corpo, a prévia
já considera a Guarda aberta. Uma queda mental por si só preserva a Defesa passiva. Em golpes comuns,
`deriveDefaultDefense` também confere o bloqueio por status se a reação caiu.
Isso inclui a fuga, que normalmente dispensa essa Defesa. O crítico do acerto
dobra o resultado depois da Defesa. O esmagamento segue o fluxo de Vida, morte e
Tenacidade e nunca gera devolução. `GrabOutcome.Held` registra a disputa e
`ApplyRestraint` prevê o vínculo. O fechamento aplica a previsão vigente.

A migração reversível `20261223000001_grab_resistance.sql` guarda em
`actions.grab_resistance` a escolha da reação. O ataque guarda o modo e o veto em
seu JSON. A resolução guarda a disputa e o histórico lê registros antigos sem
agarrão. O WS e o histórico usam `skilltestwire.GrabOf` depois do corte por leitor.

## Soltar um personagem

`Action.ReleaseEffectID` identifica o Preso escolhido. `TypeName()` devolve
`release` e o banco conserva o ID em `actions.release_effect_id`.
`validateRelease` verifica a visibilidade do efeito e exige que o ator seja
quem o segura. O comando ocupa uma ação comum da fila, sem alvo separado,
reação de soltura, teste ou outra parte da ação. A edição não pode acrescentar
alvo ou perícia e `AddChainTest` recusa testes nessa ação.

Na abertura, `happenOpenedAction` consulta `heldByActor` novamente. Se o
vínculo se perdeu, a ação continua cobrada. Se ainda existe, a sessão remove
o efeito, recalcula o personagem vivo e entrega a mudança à sala pelo
[fluxo das saídas de status](status-effects.md#remoção-do-vínculo).
`ProjectAction` retira o UUID do efeito para terceiros, inclusive no histórico.

A tentativa do preso ou de um aliado usa a [corrente contra o Preso](skill-tests.md#disputa-para-sair-do-preso).
Ela não volta a resolver o ataque do agarrão nem produz esmagamento.
Exemplo de declaração no [contrato WS](../api/match-combat-ws.md#soltar).

## Golpe carregado

A [corrente de Carga](skill-tests.md#golpe-carregado) entrega `ChainEffect`.
`QueueDelay` vale a carga inteira na barra de ação e zero na de movimento.
`RoundScheduler.keyOnBar` desconta o atraso depois da média. `OrderSpeed` usa
a mesma redução na fila livre. Mesmo após mudar o modo no meio do round,
a projeção e a escolha de ação consumida pela reação ignoram o preço congelado,
as velocidades anteriores e o saldo no modo livre. A menor chave das duas barras ordena a ação
composta. A elegibilidade, a velocidade usada para pagar e o saldo não mudam.

`TurnResolver.rawDamage` soma `ChargeBonus` uma vez, antes da Defesa e do
crítico do acerto. `Bonus` já inclui a penalidade de acerto. A velocidade do
golpe é `Speed.Result + ChargeBonus` e não alimenta a chave da fila.


## Contra-ataque no turno original

`MatchSession.HasCounterattackOpening` combina a queda corporal de uma corrente já
acontecida, o ataque suprimido e a Guarda vigente. O teste é o que caiu, mesmo quando
o mestre altera apenas a perícia. A Carga com falta de 10 abre a Guarda, mas por si
só preserva o golpe. A margem do repelir não cria uma queda.

`canSeeStrikeLocked` verifica a visão do dono da ficha que responde antes de medir
alcance na oferta e em `StrikeReach`. A perda de visão suspende o golpe. Para projetar
identidades, `applySightRecord` usa os registros da abertura, inclusive quando o comando
já abriu outro turno. A visão atual da peça continua regendo o mapa.

`PreparedStrike` lê a pendente pela mesma seleção usada no envio. A sala instala
`StrikeReach` ao iniciar e reidratar a sessão. A consulta roda sob a trava da sala e
lê o mapa a cada validação. Guardar apenas a distância que chegou no envio deixaria
a reconversão usar posições antigas depois de mover uma peça ou editar uma parede. As peças precisam
existir e o caminho deve estar livre. Arma corpo a corpo exige distância de até uma casa
pela grade atual. Arma à distância usa a classificação compartilhada com a Carga.

O envio copia a configuração antes de descartar a pendente. `matchesStrike` usa
`MadeWith.Same` para comparar as armas. Alternar entre punho omitido e explícito
preserva a intenção, os dados, os ajustes e a Carga. Cada declaração mantém sua forma
original, e o agarrão continua recusando qualquer arma explícita. A sessão mantém as leituras
de ataque e repelir por id da reação. Edição ou reposicionamento pode converter, suspender
ou reativar o golpe. A seleção da pendente, o débito e os dados já sorteados sobrevivem.
A Carga às pressas usa a corrente da reação com um nível de desvantagem e sem atraso de fila.

### Defesas independentes no mesmo turno

`Turn` mantém a reação por personagem e por golpe. `ReactToID` aponta para a
ação original ou para o contra-ataque. Uma reação padrão substituída conserva
o lugar na ordem de abertura. Se uma edição suspender o golpe ou convertê-lo
de volta em repelir, suas respostas ficam inativas e podem voltar com os
mesmos dados. A queda da corrente de um contra-ataque encerra esse ramo,
mesmo que também deixe o personagem de Guarda aberta.

`TurnResolver` calcula os contra-ataques mesmo quando a corrente pulou o
ataque inicial. Cada elemento de `TurnResolution.Counterattacks` identifica
o golpe e seu autor. O resultado contém a resposta do atacante original,
acerto, Defesa e dano desse golpe. Um soco pode ter seu próprio retorno.
O mestre determina a ordem dos golpes que abre. Os demais vêm depois, por
ordem de chegada. Abrir uma resposta antes de outra não troca essa ordem.

A Tenacidade é por golpe que causou dano. O fechamento considera a soma da
perda de Vida por ficha antes de aplicar a morte. A sala percorre
`AllCharacterResults` para aplicar o pouso do escape e registrar quem viu o
destino. Há no máximo um deslocamento de escape do atacante original.

### Surpresa por golpe

A sala usa a trava da sessão para marcar a abertura do corpo a corpo de um
Escondido. Mesmo um efeito manual pode ganhar a primeira CD na chegada da peça.
`MarkSurprisePending` impede respostas antecipadas durante a gravação do turno
anterior e o deslocamento. A [trava `masterTurnMu`](../websocket.md#arquitetura)
serializa as três mudanças de turno e o encerramento da partida com os outros
comandos do mestre, inclusive ao substituir a conexão.
Os comandos dos jogadores podem continuar, assim como os ajustes simultâneos
de relógio e barra fora da transição.
`SetSurprised(parentID, actorID, failed)` termina a espera de cada alvo, inclusive em
caso de sucesso. A chave distingue cada golpe pelo próprio ID, inclusive quando
`parentID` é um contra-ataque de PJ ou NPC. A leitura vale para o turno aberto.

Uma reação pode herdar a abertura da padrão ou virar um contra-ataque depois
de uma edição. `drainChainHappeningLocked` confere os contra-ataques abertos
e `turnWrites.perceivedStrikes` registra cada golpe uma vez. Reabrir, suspender
ou retomar o mesmo golpe preserva a surpresa. Uma reação que nunca abriu
continua sendo lida no fechamento. `closeHiddenAttacks` guarda a decisão
e a rolagem dos contra-ataques ainda não abertos antes de aplicar o dano.
Assim o próprio Atordoado causado pelo golpe não muda a leitura. A sala usa
essa rolagem na entrega e gravação sem reativar restrições de um turno encerrado.

[Cada alvo rola em segredo](skill-tests.md#percepção-por-ficha). Com `keep`,
um sucesso soma o jogador à tentativa em vigor antes de decidir se o atacante
está à vista e de oferecer o contra-ataque. A peça oculta pelo mestre impede
contra-atacar mesmo entre fichas do mesmo jogador. O servidor fixa as mensagens
de abertura de cada reação sob a trava da sala e as enfileira antes de publicar
a resolução recalculada. A troca da padrão transfere os leitores antes de montar
a primeira corrente da substituta.

A ação principal guarda em `openingAmbush` a CD, o ID da tentativa de
Furtividade, a observação e as fichas já incluídas. Depois de validar toda a
edição, `ApplyMasterAction` resolve os alvos inéditos antes de montar as defesas.
Uma inclusão repetida, inclusive após remoção, preserva o primeiro resultado.
O contra-ataque tem alvo fixo e não substitui esse registro. O fechamento o
descarta junto com as restrições de surpresa.

Sob a mesma trava, a sala recolhe `TakeAmbushUpdate`, substitui a observação
pelo ID e registra os novos leitores desse golpe. Com `keep`, só a tentativa
original ainda vigente pode ganhar leitores. A visão do trajeto, das reações
já abertas e das ações anteriores continua a de cada abertura.

Na troca de turno, `pendingSight` adia a publicação da ação de quem está
Escondido ou tenta se esconder. O cliente pode reconectar durante a gravação
anterior. A corrente e a identidade só saem com os leitores da abertura.
A sala fixa a visão do movimento na chegada, antes da eventual exposição
pelo golpe, e a visão do ator e dos alvos depois dela.

`ReactionChoices` cruza a falha com os status da ficha. Só cabe `default`, se restar
alguma passiva. `AttachReactionWithChain` confere também os componentes e recusa
testes ativos antes de ler a fila, cobrar ou rolar. A restauração de uma reação
cancelada por status passa pela mesma restrição. A consulta de alcance e a oferta
de golpe preparado ignoram o alvo surpreendido.

`SetHiddenAttackPolicy` aceita uma decisão do mestre para um ataque na fila ou
contra-ataque ainda fechado. A escolha sai da lista ativa com a ação cancelada ou consumida.
O cancelamento por status conserva a decisão entre as edições do mestre. Desfazer e devolver
o mesmo ataque restaura a escolha antes da abertura, inclusive para um golpe corpo a corpo.
`HiddenAttackPolicy` ainda atende o anúncio do último fechamento para os golpes
que ninguém abriu. `HiddenAttackPolicies` omite essas escolhas encerradas e entrega
uma cópia apenas para a [reconexão do mestre](../api/match-combat-ws.md#set_hidden_attack_policy).
A decisão fica na memória da sessão.

## Finta, leitura e brecha

Em `Race`, `feint` declara a imitação com um outro personagem como alvo.
`Action.HasRealMove()` indica se há deslocamento da peça e cobrança de movimento.
A ordem na fila inclui também os movimentos imitados. A Finta substitui a
Ligeireza. As edições de `speed` e
`feint` ajustam o mesmo teste. Para comparar com a esquiva ou o repelir, use o acerto
falso independente. A colisão calcula a reação e os modificadores. Ela termina antes
do dano, do retorno, do Agarrar e da Tenacidade. A reação pode deslocar uma peça de
verdade. Um contra-ataque usa a resolução normal de ataque.

### O que muda depois de uma edição

`MatchSession.FeintAgainst` devolve a diferença e a Guarda daquele confronto. A
prévia substitui a leitura do último turno encerrado ao consultar o mesmo autor.
A cada edição a sessão parte da última finta já encerrada, sem acumular as
prévias. O total da Finta é a CD do teste do alvo. Uma margem de Visão de +12
corresponde a −12 para a sequência. O empate fecha a brecha. Com a Visão anulada
o alvo erra automaticamente e a sequência recebe zero.

O alvo que percebeu mantém a leitura. Se o mestre trocar o alvo e voltar a ele,
a sessão recupera o mesmo teste, os dados e os leitores. O campo de leitura
privilegiada não concede ao antigo alvo acesso ao teste do novo. Um repelir
enviado antes da percepção conserva a cobrança. Pode virar contra-ataque e
voltar a valer quando a oportunidade deixa de existir. Quando nenhum dos dois cabe
e o golpe do autor está de pé (`fallsToDefault`), a mesma reação vira a padrão, ou
`nothing`, conforme os status, com o custo preservado e os componentes do golpe
guardados em `reactionStrike`. Só fica suspensa a resposta sem golpe a receber:
a brecha continua, mas falta alcance ou permissão, ou o alvo saiu da ação. No
fechamento, `dropIdleDefenses` tira a defesa sentada que ficou suspensa.

O repelir contra um golpe que está de pé não participa desse vaivém
(`standingRepel`). Um status que o recuse segue a regra de qualquer reação: a
fechada dá lugar à padrão, com a Defesa do corpo, e a aberta fica como está. A
aberta continua valendo mesmo se o golpe cai e volta. Vale o que os status
permitiam no instante da abertura (`freeAtOpening`): abrir um golpe que um status
já tinha suspendido não o libera.

`HasCounterattackOpeningFor` distingue a Guarda pública da finta em que o alvo
venceu por pelo menos 10. Só uma imitação de ataque abre nova oportunidade.
Uma falta de 9 depois da falta de 12 mantém a Guarda particular, sem oferecer
outro golpe. A limitação da defesa existe só contra aquele alvo e não soma
desvantagem à de uma Guarda pública simultânea. Não há um segundo status na ficha.

### Como a fila resolve a continuação

A sessão registra a primeira declaração posterior de cada ator pelo id. Antes da
abertura, o vínculo impede a sucessora de ultrapassar a finta. Uma ação que já
estava na fila antes da finta nunca herda a margem. A abertura fixa a prioridade
de partida e a edição do mestre pode mudar a velocidade usada na comparação.
O intervalo depois de `close_turn` aceita uma sucessora enquanto ninguém abriu
a próxima ação. Um turno de terceiro durante o atraso não rompe um vínculo já feito.

`ScheduleInput` fornece os vínculos ao `RoundScheduler`. A escolha, a previsão do
mestre e a consulta à fila para reagir usam a mesma prioridade. Na simulação,
a Visão passiva permite prever a próxima diferença. Se a leitura precisar de
uma rolagem, o valor só fica conhecido na abertura. Simular não sorteia dados.
A simulação também precisa acompanhar os modificadores já gastos. Por exemplo,
uma Finta de 27 com penalidade de 3 abre em 24. O golpe de 31 espera 7 e
entra em 17. Descontar 3 também do golpe o faria passar indevidamente à
frente de quem tem 19. O bônus positivo do repelir continua disponível para o
golpe compatível.

- Compare a Finta à velocidade final da sucessora. Use a menor das duas
  velocidades quando houver ação e movimento. Tire a falta positiva da
  prioridade de partida. Subtraia o atraso de Carga uma vez. O vínculo vence
  em empate. Uma continuação pode gastar ação sem saldo. O movimento ainda
  exige condição para agir.
- Prioridade zero ou negativa transfere a espera para o round seguinte.
  O excedente reduz a nova prioridade uma única vez. `FeintLink.Landing` faz essa
  conta com a velocidade de agora, e `Excess` a limita à soma das faltas e da Carga
  (`Owed` traz as dos elos anteriores), sem recontar a dívida da barra. Depois da virada (`Late`) só o excedente passa,
  tenha a sucessora chegado antes ou depois dela. Uma prioridade positiva coube no
  round que fechou e não desconta nada. Um segundo round vazio não refaz a conta. Velocidade para a média,
  preço e prioridade para abrir continuam sendo grandezas distintas.
- Uma nova Finta recebe a diferença no seu próprio teste e substitui o valor que
  passará ao elo seguinte. Um ataque simples contra o alvo usa a diferença no
  acerto. Na composta, some a diferença a cada velocidade, sem repetir no
  acerto. O movimento puro aproveita a ordem acelerada e guarda só a diferença.
- A sequência termina no consumo, na perda da sucessora ou da oportunidade,
  na interrupção por status ou por outro gasto de ação, e nas pausas do duelo.
  Uma reação paga pode encerrar a sequência sem retirar a Guarda particular
  da defesa daquele golpe em curso. A interrupção por status fica suspensa
  (`suspendedFeints`) até a próxima abertura ou o fechamento do turno. Se o mestre
  desfaz o status nesse intervalo, a continuação volta com a mesma vez e a mesma
  margem (`RestoreCancelledByStatus`, ou `ResumeFeint` quando ela ainda não tinha
  sido declarada). Uma reação que gasta a barra de ação encerra também a suspensa. Trocar de cena ou encerrar a batalha
  ou a partida limpa a sequência. O estado transitório não persiste no banco.

### O que o jogador vê até descobrir a finta

A sessão avança as contas de `barAccounts` ao fixar preços, abrir ações e
fechar rounds. Em cada conta, `readerSchedule` fornece ao agendador os saldos,
os ajustes, os vínculos e a fila que aquele leitor conhece. Uma finta ainda
secreta se comporta como a ação imitada. Há uma exceção no crédito da
espera. Se ela imita um ataque simples ou combinado, `WaitBehindStrike`
tira a sucessora vinculada da disputa pelo crédito de ação. O leitor
vê a velocidade do golpe que abrirá, inclusive os ajustes aparentes.
Uma imitação só de movimento deixa o ataque seguinte disputar o crédito
de ação. O preço e o portão continuam usando a fila projetada.

A forma aparente determina quais ajustes incidem. O ataque contra quem o
personagem repeliu, com a mesma arma, recebe o bônus uma única vez. Uma
combinada recebe a diferença da finta anterior nas duas velocidades. A leitura
conserva os dados, a perícia e as condições de cada teste. Para movimento
puro imitado vale o teste de Finta, inclusive em `Shift`. Na combinada o
movimento tem seu próprio teste. Uma edição posterior preserva os preços
e pode mudar a velocidade que limita o crédito.

Uma retirada privada da fila preserva o preço já congelado e o saldo já
mostrado. Isso vale no cancelamento, no consumo por uma reação fechada e
na retirada por status. Se o mestre desfizer o status, a mesma ação pode
voltar e se revelar. Só uma pendente na fila no fechamento limita a espera.

O fim da batalha encerra as sequências e os modificadores do duelo. A
retirada das fintas pendentes preserva a leitura do preço congelado até
o fim do round, inclusive no regime Livre. Na troca de cena, `carryBars`
transfere o saldo de cada leitor com o teto do preço que ele via. Só os atos
já abertos entram nessa conta. A interrupção não concede crédito de espera.

Depois da revelação, a vantagem que o alvo concedeu é conhecida. Cada
conta calcula a prioridade da abertura e o atraso trazido dos elos anteriores
com seus próprios saldos. O portão dessa conta determina quando a margem e
os ajustes vencem. A conta escolhe a pendente antes de vencer o elo.
Se ele vencer, `closeReaderBars` recalcula a velocidade dessa mesma
pendente sem a margem, antes de gastar o ajuste da espera. Assim uma
combinada de 8/8 que perde +6 com preço 14 e saldo de ação 1 dá saldo
de ação 9, como na liquidação real. Uma passiva que o leitor desconhece não pode escolher
a próxima pendente, prolongar a margem nem mudar o preço seguinte.

Com uma imitação, a sessão avança as duas leituras, com e sem ela. Quando
há sobreposição, guarda o ponto de partida e os fatos comuns de cada
`barStep` desde a segunda imitação. Se uma finta entra na conta pela
primeira vez ao abrir, as duas leituras partem do saldo atual e aplicam
só esse passo. O passo continua guardado para a revelação das anteriores.

Quando a finta já figurava na conta, `replayBars` recalcula o trecho de
sobreposição e mantém as demais ocultas. Se resta uma só, `compactBars`
reconstitui a alternativa revelada dela antes de liberar os passos. Sem
imitações pendentes, os passos também saem. O espaço cresce com os
passos guardados e com a fila, sem enumerar subconjuntos de fintas.

Durante o turno, `ProjectOpenAction` aplica o corte de `ProjectAction` e
mostra os totais aparentes a quem ainda não reconheceu a finta. A sessão
mantém os pagamentos do instante da abertura. Na conta da imitação,
`ModifierLedger.Act` separa os ajustes que o golpe usou ao abrir. Uma edição
do alvo só pode reaplicar esses ajustes. A Finta real conserva o bônus do
repelir. `PlayerBarsView` escolhe a conta já calculada conforme a Visão,
tanto no envio ao vivo quanto na reconexão. Ler as barras não percorre
rodadas passadas. As contas são transitórias. A prévia do mestre e a
escolha da próxima ação usam a barra real.

A sala envia a lista de Guardas particulares por destinatário, na reconexão e
quando a lista muda. A liquidação identifica a finta pelo id da ação. O histórico
grava também o acerto de cada confronto, para preservar a diferença aplicada
só contra um dos alvos do golpe real. Consulte [o contrato de combate](../api/match-combat-ws.md#quem-descobre-a-finta)
para os cortes da declaração, das reações e da resolução.


### Abertura e chegada de quem se esconde

`applyMove` renova Furtividade na posição final, antes de distribuir a nova posição,
inclusive no pouso de uma fuga frustrada. A escrita usa o turno da fuga mesmo quando
`pull_action` já abriu o seguinte. Um empurrão identifica-se por `move.forced` na ação
do mestre. A continuação de uma mesma corrida deve conservar a tentativa. A fila
do personagem nunca recebe a indicação de empurrão.

A abertura do ataque corpo a corpo lê a CD vigente antes de retirar o efeito.
`MarkSurprisePending` impede a entrada de uma reação entre o fechamento anterior
e o processamento da abertura. Mesmo se o ataque cair na corrente, a comparação
decide a resposta permitida à brecha. `transitionChainsLocked` resolve o contra-ataque
que acontece no fechamento e fixa os leitores das reações não abertas antes de projetar
as correntes. Abrir uma reação e depois fechar o turno não repete a comparação.
