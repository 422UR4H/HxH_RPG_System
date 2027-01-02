# Efeitos de status — desenho

Contrato do fio: [`../api/match-status-effects.md`](../api/match-status-effects.md). Spec:
`docs/superpowers/specs/2026-11-15-status-effects-design.md` (e `.pt-br.md`). Plano:
`docs/superpowers/plans/2026-11-17-status-effects-phase-1.md`.

A fase 1 entregou o **catálogo, o armazenamento, o comando do mestre, a visibilidade e os
bloqueios**. A fase 2 (plano `docs/superpowers/plans/2026-11-24-status-effects-phase-2.md`) fez os
efeitos **pesarem nas rolagens** (vantagem/desvantagem, penalidade, falha automática), pôs o
**crítico** e a **morte** (`dead`) — ver "Rolagens" e "Morte" abaixo e
[`combat-engine.md`](combat-engine.md).

## Mapa de pacotes

| Peça | Onde |
|---|---|
| Domínio puro: tipos, parâmetros, peças, conjunto, quem vê | `internal/domain/statuseffect/` |
| Sessão: guarda e consulta os efeitos de cada ficha; recusas e refazer pendências | `internal/domain/match/matchsession/status_effects.go` (+ `error.go`) |
| Caso de uso (sem I/O): aplicar, editar, remover | `internal/application/match/status_effects.go` (`StatusEffectsUC`, `StatusEffectChange`) |
| Carga ao iniciar a partida | `internal/application/match/init_match_session.go` (`WithStatusEffects`) |
| Gateway | `internal/gateway/pg/statuseffect/` (`ListBySheets`, `Write`); migration `20261117000000_character_status_effects.sql` |
| Sala: comandos, projeção por destinatário, gravação | `internal/app/game/status_effects.go`, `sight.go`, `room.go`, `master_board.go` |
| Fio | `internal/app/game/message.go`; forma compartilhada sala + histórico REST em `internal/app/wire/statuswire/` |
| Histórico: eventos, revelações, âncoras | `domain/statuseffect/event.go`; `gateway/pg/statuseffect/{events,reveals}.go`; `application/match/{get_match_history,reveal_status_effect}.go`; sala: `internal/app/game/status_anchor.go` |
| Contas puras da cobrança (barra, reserva, desconto, recuperação) | `internal/domain/statuseffect/charge.go` |
| Livro de cobranças | domínio `internal/domain/statustick/`; gateway `internal/gateway/pg/statustick/` (`WriteTx`, `ListAfter`, `ListForMatch`); migrations `20261222000001_status_ticks.sql`, `20261222000002_status_event_tick.sql` |
| Motor de cobrança, devolução, sobra | `internal/domain/match/matchsession/charge.go` (+ `CloseRoundWithCharge`/`SimulateSceneChange`/`ChangeSceneWithCharge` em `match_session.go`) |
| Atordoamento depois do dano | `internal/domain/match/matchsession/stun.go`; resolvedor `service/turn_resolver.go` (`StunOutcome`) |
| Corrente contra um status | `internal/domain/match/matchsession/chain_against.go`; sala `internal/app/game/chain.go` (`applyAgainstLocked`) |
| Sala: cobrança, leitores dos automáticos, anúncio | `internal/app/game/charge.go`; pelo relógio, `internal/app/game/clock_charge.go` ([`clock.md`](clock.md#a-cobrança-dos-status-fase-3-dos-testes-pr-2)) |
| Histórico da cobrança e dos automáticos | `internal/application/match/get_match_history_automatic.go` |

O domínio `statuseffect` não importa nada de fora de `domain/entity`, exceto `domain/masteraction` (o `View` das `views` de um evento de histórico, `event.go`).

## As peças e a contenção

Um efeito não carrega regras: **compõe peças** (`Effect.Pieces()`, `piece.go`), as unidades que
o motor lê: `noAct`, `noReact`, `domainLocked`, `domainWarning`, `reactionRestricted`,
`testPenalty`, `autoFail`, `noDisplacement`, `losesHp`, `recovery`, `triggeredTest`, `conduct`,
`control`, `counter`. A **contenção** está no código, não no banco: Atordoado = Paralisado nos
quatro domínios + Atônito + falha de sentidos + Recuperação; Inconsciente herda o que o Atordoado
**faz**, não como ele **termina** (sem Recuperação por Tenacidade); Lesionado `disabled` também
carrega a desvantagem de `hurt` com um mínimo de 3 níveis. Isso fecha a decisão 5 do plano: herda-se o que um status faz,
não como acaba.

**Só as peças que bloqueiam** têm consumidor hoje, e todas passam por **`Summary`**
(`summary.go`, `Summarize`): `CannotAct`, `CannotReact`, `NoDisplacement`, `LockedDomains`,
`ForbiddenReactions` e as `Notes` (aviso de domínio e conduta), cada um com a lista de **quem
causa** (`...By`, usada na mensagem de `blocked_by_status`). A sessão chama `StatusRefusal`
em `EnqueueAction` e `AttachReactionWithCancels`, depois de toda validação existente e antes de rolar
dado, consumir ou cobrar. `losesHp` e `recovery` são lidas, desde a fase 3 dos testes (PR 2), pelo
motor de cobrança (`statuseffect.LosesHP`, `RecoveryOf`; ver
[Fase 3 dos testes, PR 2](#fase-3-dos-testes-pr-2-o-que-roda-sozinho)); `triggeredTest` e `control` são
**declaradas e testadas, e ainda não lidas** pelo motor. `testPenalty`, `autoFail` e as `reactionRestricted` de
**desvantagem** e **só rolada** são lidas, desde a fase 2, por `RollEffectOf` ([Rolagens](#rolagens-fase-2)).

Mapa reação ↔ peça (decisão 9 do plano): `default` = esquiva por reflexo + defesa padrão;
`dodge` = esquiva por reflexo; `closedDodge` = reflexo + evasão; `escape`/`escapeGuard` = fuga;
`closedEscape` = fuga + evasão; `repel` = repelir; `nothing` sempre. Domínios (os conjuntos
do diagrama de ações em `docs/dev/match/flows/_source/fluxos.excalidraw`, dono, 2026-11-25):
esquiva → reflexo, evasão; defesa → defesa padrão; **repelir → ataque E defesa** (`needRepel`:
travar qualquer um dos dois o proíbe, e a recusa nomeia o domínio travado — "não pode atacar" /
"não pode defender"); fuga precisa de movimento **e** esquiva (spec §5.4).

**Por que o repelir está em ataque e defesa (R1).** Duas leituras, juntas: (1) repelir é
**atacar o ataque** — você acerta o golpe do oponente; (2) um ataque já declarado contra quem te
ataca pode virar o repelir, à vontade do jogador e sem penalidade (`keepsQueuedIntent`,
`sameBlowAsQueued`). Mesmo assim o repelir é **um teste só** (Repel), que recebe o que pesa no
ataque e o que pesa na defesa — ver [Rolagens](#rolagens-fase-2), R4.

**A reação padrão não é interseção (R2).** A defesa padrão (conjunto defesa) e a esquiva por
reflexo (conjunto esquiva) são isoladas: cada uma no seu conjunto, cada uma com o seu teste. A
**esquiva defensiva** (esquiva ∩ defesa) é **outra ação**, que ainda não existe no código — não é
a reação padrão.

**G1 (Tato, face equilíbrio):** prejudicado → ataque, defesa, esquiva e movimento recebem a
desvantagem/número do próprio status; anulado → uma desvantagem nesses quatro. Declarado em
`sensePieces` e **aplicado desde a fase 2** (peças `testPenalty` com escopo de domínio). O **teste
de equilíbrio** em si (`triggeredTest`, que derrubaria o personagem) continua sem consumidor.

### A reação padrão sentada segue os status

`seatDefaultReactions` agora senta `seatedReactionFor`: a `default` inteira; a `default` com
uma das passivas tirada (`WithoutReflexDodge` / `WithoutDefaultDefense` na `action.Action`, o
resolvedor as lê: sem reflexo pula a esquiva, sem defesa pula a defesa padrão); ou `nothing`,
quando o personagem não pode reagir ou perdeu as duas passivas. **Esses dois sinalizadores não
são persistidos** (`actioncodec` grava `DefaultDefense`, não eles, e nenhum mapper do fio os lê):
o histórico mostra uma `default` simples. O dano aplicado no fechamento é calculado em memória
**com** os sinalizadores, então está correto.

`DropRefusedByStatus` (a cada mudança de status do personagem, remoções inclusive) tira da fila
o que o conjunto recusa (com os movimentos empilhados, pela mesma cascata do `cancel_action`;
as edições do mestre descartadas; sem marca de troca, porque a decisão é do mestre) e refaz as
reações **não abertas** do turno aberto: sentada de mesmo tipo = só os sinalizadores; sentada de
tipo diferente ou enviada agora recusada = `DropUnopened` e nova sentada. Reação **aberta** nunca
é tocada. Uma reação enviada e substituída mantém o que já gastou (barras, ações consumidas):
nada é devolvido nem registrado.

## Rolagens (fase 2)

**Uma função lê, três chamadores.** `statuseffect.RollEffectOf(effects, Test)` soma as peças de
todos os efeitos que alcançam **um teste** e devolve `RollEffect{Bias, Penalty, AutoFail,
RolledOnly}` (`roll_effect.go`). `service.StatusRollOf` o traduz para `service.StatusRoll`, a
quarta origem de viés de `RollCalculator.Derive` (ao lado do sistema, do mestre e do ledger). Quem
chama: o **resolvedor** (acerto do atacante; reações do alvo — `ResolveInput.Effects`), a
**sessão** (`deriveSpeeds`, `deriveSkills`) e nada mais. `Summarize` continua dono do **bloqueio**
(`forbidden`); `RollEffectOf` **não lê** `forbidden`.

**O `Test` descreve o teste, não como rola:** `{Skill, Domains, Reaction, MoveSpeed}` —
`Domains` são os conjuntos em que o teste está (vazio = não é teste de conjunto; o repelir é o
único em dois, `{attack, defense}`). Quais peças o
alcançam (`scopeReaches`): escopo de **aptidão** (Debilitado) → a aptidão da perícia
(`AptitudeOfSkill`: o conjunto Focus/WillPower/SelfKnowledge/Coa/Mop/Aop é espiritual, qualquer
outra perícia é física, não há mental); escopo de **domínio** (Lesionado, Visão anulada, G1) → um dos
domínios do teste (uma vez por efeito, R4 abaixo); escopo de **sentido** → a perícia do sentido (`SenseOfSkill`; no Tato só a face
**toque** — um teste de Tato declarado numa ação é lido como toque, provisório, spec §16.4 item
38); escopo de **atributo** (Lento, desde a fase 3: `Scope.Attributes` = Agilidade e Celeridade, lido por `AttributeOfSkill` na perícia do teste ou pelo atributo do teste de atributo). `reactionRestricted` com `disadvantage` soma um nível de
viés quando a `Reaction` do teste é a da peça; `rolledOnly` faz a defesa padrão ser rolada.

**Tabela domínio → teste** (decisão 3 do plano, refeita pelos conjuntos do
`fluxos.excalidraw`, 2026-11-25):

| Domínio | Testes |
|---|---|
| ataque | o acerto (`hit`) e o repelir (`repel`) |
| defesa | a defesa padrão e o repelir (`repel`) |
| esquiva | o reflexo (esquiva padrão, `dodge`, `closedDodge` e o reflexo dos escapes) e a evasão |
| movimento | `moveSpeed` (o componente de movimento e o segundo teste dos escapes) |
| — | `actionSpeed` (Legerity) e o dano **não** são testes de domínio |

- **Repelir = ataque ∩ defesa, um teste só (R1).** O `Test` do Repel leva `Domains: {attack,
  defense}` (`resolveRepel`).
- **Escape = movimento ∩ esquiva, dois testes (R3).** Cada teste lê só o seu conjunto: o reflexo
  lê a esquiva; o `moveSpeed`, o movimento. O Caído e a Guarda aberta continuam pesando nos dois
  (são peças de reação, não de conjunto, e são dois status diferentes: somam). O escape defensivo
  (`escapeGuard`) é o mesmo, mais a defesa padrão que ele mantém como rede (que lê a defesa).
- **Um status pesa uma vez só no mesmo teste, pelos conjuntos (R4).** A lista de conjuntos de um
  efeito (Visão anulada: ataque, defesa e esquiva; Tato no equilíbrio: os quatro; Lesionado: um
  por conjunto lesionado) diz **até onde ele alcança**, não **quanto pesa**. `RollEffectOf` junta
  as peças `testPenalty` de escopo de domínio **do mesmo efeito** que alcançam o teste e soma uma
  vez a maior desvantagem e a maior penalidade entre elas. Efeitos diferentes continuam somando;
  as peças de aptidão, sentido, `moveSpeed` e as de reação seguem como antes. Exemplos no Repel:
  Visão anulada → 1 nível, ataque machucado 1 e defesa inutilizada 3 → 3 níveis,
  Visão anulada + ataque machucado 1 → 2 níveis (dois status), Tato no
  equilíbrio com penalidade N → −N uma vez. Num teste de um conjunto só nada muda.
- **Finta.** O teste pertence ao conjunto de ataque. O viés de Lento alcança a
  perícia Finta. A velocidade lê o mesmo teste e o mesmo viés uma única vez.
  A brecha da finta limita a defesa contra o alvo que a percebeu. Ela fica na
  sessão, separada do status público. Quando as duas Guardas estão abertas,
  aplique a restrição uma vez.
- **Percepção.** A peça `testPenalty` com `Scope.Perception` aplica um nível de
  desvantagem da Guarda aberta em Visão, Audição, Olfato e Tato nas faces
  `preemption` e `balance`. Isso alcança lotes, correntes e a Visão passiva contra
  finta. A mesma Guarda não dobra a desvantagem se o teste também for de escape.
  Tato sem face equivale a toque. A publicidade e a queda corporal seguem independentes.

O Debilitado pesa em **todo** teste da aptidão (acerto, reflexo, evasão, defesa, repelir,
`actionSpeed`, `moveSpeed` e `skills[]`). **`skills[]`** ganhou o total derivado
(`RollCheck.Result`, decisão 5): `deriveSkills` o recalcula na chegada, a cada edição do mestre e a
cada mudança de status. A [corrente de testes](skill-tests.md#fase-2--a-corrente-t1t15)
usa seus próprios `skilltest.Check`. Ela não lê esse total de `skills[]`.

**Escapes (provisório).** O Caído e a Guarda aberta põem desvantagem nos **dois** testes de **cada
um** dos três escapes (o reflexo e o `moveSpeed`, ambos com `Reaction: escape`); o Caído também
pesa na esquiva por reflexo e no repelir. É **provisório**, TODO até o redesenho do movimento: que o
Caído "role" sem penalidade é só **um ponto possível** desse desenho, não regra (palavras do dono,
spec §16.4 itens 33 e 37). O Caído **não** bloqueia nada; a Guarda aberta proíbe esquiva por
reflexo e repelir e deixa a defesa padrão só rolada.

**Falha automática.** `autoFail` por sentido (Atordoado, Inconsciente, Morto; sentido anulado) faz
`Derive` devolver `Total 0`, `AutoFailed`, sem dados e sem crítico: **nada é rolado** e o teste não
pede dados.

**Mudou um status → re-deriva.** `MatchSession.rederiveForStatus` (chamado ao fim de
`SetStatusEffects`/`ReplaceStatusEffects`) refaz as velocidades das ações **na fila** do
personagem e das reações dele no turno aberto, além de `skills[]`. A velocidade
do ataque já aberto também acompanha o status para calcular o saldo do repelir.
Aplicar ou tirar Lento pode mudar esse saldo na hora. A velocidade já paga na
barra continua na média original. A fila é reordenada pelo mesmo caminho de
uma velocidade editada. Com turno aberto, a sala republica o cálculo (`turnTouched`).

**Invariante: ler nunca rola, e todo comando que muda o viés resolve sob a trava de escrita.**
`Derive` e `TurnResolver.Resolve` nunca rolam: um teste que pede mais dados do que existem
informa `RollOutcome.Short`/`TurnResolution.DiceShort` e quem **pode** rolar (a sessão: `deriveCheck`,
`ResolveTurn`/`drawShortDice`) tira só os que faltam, **uma vez**. A leitura de somente-leitura
(`PeekTurnResolution`) loga em vez de rolar. Todo comando que muda um viés (edição, abertura,
mudança de status) tem de resolver sob a trava de escrita.

## Fase 3 dos testes, PR 1: níveis, Lento, intensidade, Preso

Plano `docs/superpowers/plans/2026-12-13-skill-tests-phase-3.md` (D1–D8); contrato em
[`../api/match-status-effects.md`](../api/match-status-effects.md#mudanças-da-fase-3-pr-1).

- **Níveis.** `Params.Disadvantage` é `int` (0–10; o Lento 1–10): `penaltyPiece` põe esse número
  como `Piece.Disadvantage`, e `RollEffectOf` o soma ao viés como antes. Visão anulada e Tato anulado
  continuam com 1 nível fixo; o Lesionado ganhou níveis por parte no PR 2 (`InjuryLevels`).
- **Lento.** Uma peça `testPenalty` de escopo `Attributes: {Agility, Celerity}`. Alcança a velocidade
  de ação (Legerity), a de movimento (Accelerate/Brake, inclusive a das fugas), o repelir, a finta e
  os testes de atributo desses dois. O `Scope.MoveSpeed` e o `Test.MoveSpeed` saíram (só o Lento os
  lia).
- **Intensidade.** `Params.Intensity` substitui o `HPPerRound` nos quatro da família da Vida (padrão
  10, ≥ 1). A peça `losesHp` a carrega; o PR 2 a cobra (barra e reserva, abaixo), apenas nos três efeitos que tiram Vida.
- **Preso.** `RestrainedBy` (`character`/`thing`, padrão `thing`), `HolderID` (por personagem; não o
  próprio preso), `Difficulty` (`Value`, `Dice`, `Rolled`) e `DisplayMode` (por coisa). O domínio
  **não rola**: `Normalize` recebe `ParamsInput.RolledDifficulty`, preenchido pela sessão
  (`MatchSession.RollStatusDifficulty`, o mesmo `rollSource` da CD do pedido de teste) só quando a
  CD veio em dados e ainda não foi rolada; `{value}` resolve para si mesmo. Uma vez por comando de
  aplicar; uma por personagem que falhou, no status da falha de um teste. O corte do jogador
  (`difficulty` só no `explicit`, sem dados nem modo; `holderId` fora quando quem segura está
  Escondido para ele, na sala) é um só, `statuswire.ForPlayer`, usado pela sala e pelo histórico.
- **Traz junto.** `Draft.BringAlong` (`kind → bool`, nil = tudo); `BringsAlong(k)` diz o que um tipo
  traz (hoje `unconscious → prone`). Uma chave que o tipo não traz é recusada.
- **Migração** `20261213000000_status_params_levels.sql`: reescreve os parâmetros gravados nas três
  formas (`character_status_effects.params`, `status_effect_events.snapshot->'params'`, os status da
  falha em `skill_tests.body`): `hpPerRound n` → `intensity n×10`, `disadvantage true` → `1`, Lento →
  `{"disadvantage": 1}`. O Down faz o inverso (o Lento volta com `penalty: 1`). O teste
  (`TestStatusParamsMigration`) desce o banco de teste com `pgtest.MigrateTo`.

## Fase 3 dos testes, PR 2: o que roda sozinho

Plano `docs/superpowers/plans/2026-12-19-skill-tests-phase-3-pr2.md` (E1–E15; respostas do PO L1–L11);
regras na página viva [`../../game/combate/efeitos-de-status.md`](../../game/combate/efeitos-de-status.md#o-tempo-dos-status);
contrato em [`../api/match-status-effects.md`](../api/match-status-effects.md#mudanças-da-fase-3-pr-2).
O relógio (prévia, recuo, tempo real) está em [`clock.md`](clock.md#a-cobrança-dos-status-fase-3-dos-testes-pr-2);
os testes automáticos, em [`skill-tests.md`](skill-tests.md#fase-3-pr-2--testes-automáticos-atordoamento-e-a-corrente-contra-um-status).

### Domínio dos status

- **Contas puras** (`charge.go`): `LosesHP(k)` (Sangrando, Queimando, Envenenado; o Congelando fica de
  fora); `ChargeHP(e)` (barra = `Reserve` + `Intensity`, ÷10, o resto
  é a reserva nova); `LastDiscount(reserve)` (5–9 → 1); `Discount(e, total)` (tratar/Cura: ≤ 0 → sai, com
  o último desconto); `Recover(e, total)` (≤ 0 → sai, `leftover` = o que passou); `RecoveryOf(e)` lê a
  peça `PieceRecovery` (fonte única) e só roda com pontos > 0.
- **Reaplicar soma** (`set.go`, `Apply`). Sangrando, Queimando e Envenenado somam intensidade.
  Atordoado soma pontos. O `merged` preserva o id e a reserva do efeito. Na aplicação do mestre,
  `ApplyWithSumFields` recebe os campos a substituir, inclusive ao limpar o apelido
  ou voltar à visibilidade padrão. Cada alvo conserva os campos omitidos. A falha de teste
  (`consequenceOf`) e o atordoamento após dano (`applyStunned`) usam os dois campos só na criação.
  Se o Atordoado não ganhar pontos nem mudar de apelido ou audiência, `merged` é nil e `added`
  fica vazio. A sala não avisa e uma falha registra o tipo em `Skipped`.
  `ApplyWrites` gera um `edited` por soma ou um `applied` por efeito novo. A sala usa o caminho da
  edição (`runStatusEffectChange`) para registrar a lista resultante no próprio evento da soma
  (`stampStatusEventsLocked`) e atualizar a projeção de quem ganhou ou perdeu acesso (`syncStatusViews`).
- **Editar para 0** (`NormalizeEdit`, separado do `Normalize` da criação): intensidade ≥ 0 no Sangrando,
  Queimando e Envenenado. `Edit` devolve `removed = true` e `lastDiscount`; o caso de uso tira a Vida por
  `LoseHPBySystem` (a morte pelo caminho de sempre) e a sala chama `runStatusEffectChange` com
  `statusUndo{allowed: false}`: uma edição para 0 de um efeito aplicado no mesmo turno **não** é desfazer
  (grava o `removed` e dá o desconto).
- **Saída do sentido e do Debilitado:** `Params.Exit` (`cause`/`recovery`/`treatment`; `""` gravado antes
  lê como `cause` por `EffectiveExit`, sem migração), `Points` e `RecoveryTest` (`TestRef`, que ganhou
  `Face` para o Tato) só no `recovery`. Com `recovery`, as peças ganham uma `PieceRecovery` no fim.
- **Lesionado.** `Normalize` guarda os níveis do machucado em `InjuryLevels` para cada parte
  marcada (1–10, padrão 1). `injuredPieces` usa o valor guardado em `hurt`. Em `disabled`, usa o
  maior entre 3 e esse valor e mantém o `PieceDomainWarning`. O mínimo só vale no cálculo.
  A ficha e os eventos conservam o número enviado.

### O motor de cobrança (`matchsession/charge.go`)

A sala [acerta o tempo real](clock.md#tempo-real-e-a-pausa-antes-da-morte)
com o conjunto de efeitos anterior à mudança. Vale para comandos de status,
consequências de testes, tratamento em ação ou reação e entrada de NPC com
efeitos. O acerto e a mudança ocorrem sob a mesma trava da sessão.

Antes de cobrar, a sala valida os alvos, a audiência e os parâmetros da
mudança. Editar os leitores de um Escondido com Furtividade vigente continua
exigindo a própria tentativa. Uma recusa nessa etapa deixa o relógio e a
Vida para o próximo tick. Para conferir uma CD em dados, `ForValidation`
usa uma cópia com faces provisórias. Só a aplicação efetiva gasta a rolagem.

Na edição, `statuseffect.ValidateEdit` confere os parâmetros, o apelido e a
audiência. Só `Edit` lê o progresso atual do Congelando. Com intervalo de 1 s
e barra vazia, um pedido de aquecimento em +1,1 s já encontra o primeiro ponto.
Com intervalo de 2 s, o acerto guarda um segundo parcial e a edição recusa o
aquecimento porque a barra segue vazia. Um apelido inválido impede o acerto
nos dois casos.

- `SimulateCharge(to, cause, stopBeforeDeath) *ChargePlan` simula em **cópias** (efeitos e Vida),
  segundo a segundo, com dados de verdade (`rollSource`); `ApplyCharge(plan, now)` escreve o estado final
  **da própria simulação**: os mesmos testes (mesmos ponteiros), nada re-rola. nil = sem relógio ou
  `to <= marca` (nunca cobra duas vezes); sem ninguém a cobrar, um plano **vazio**, que só anda a marca.
- **Por segundo** (L4): (a) a perda de **todos** (morte abaixo do mínimo, na hora, sem rolar); depois
  (b) a Cura do Inconsciente que sangra (`enum.Heal`, `Discount`; o último desconto pode matar: checado de
  novo, e aí (c) não roda); (c) cada `RecoveryOf` com pontos (`Recover`) e (d) o frio. A fase (a) de todos vem antes de
  qualquer dado: o retrato do `stopBeforeDeath` é tirado antes dela, e nenhum dado é descartado. Total
  negativo conta como 0. O teste lê os status **da simulação** (`deriveSkillTestReading`).
- **Curto-circuito:** quando ninguém vivo rola nada, o resto é conta (perda acumulada ⌊(r + k·i)/10⌋,
  morte por busca binária, os segundos de cada ponto perdido): um salto de 48 h custa um laço por ponto de
  Vida, não por segundo.
- **Falha automática trava o teste (aceito).** Uma Cura ou recuperação cujo resultado é
  `Outcome.AutoFailed` (um sentido anulado, por exemplo) rola **uma vez por cobrança** e é pulada no resto
  dela (`simChar.stalled`); o curto-circuito volta a valer. Um total ≤ 0 por falha crítica ou penalidade
  **não** trava: rola de novo no segundo seguinte.
- **Stale:** `ErrChargePlanStale` quando `statusVersion` mudou (sobe em `ReplaceStatusEffects`,
  `SetStatusEffects`, `applyDamage`, `ApplyCharge`, `Refund`) ou a marca não é mais o `From` do plano.
  Na [prévia do salto](clock.md#a-prévia-do-salto), mudar a hora da história também invalida o plano,
  mesmo se a marca continuar igual.
- **Ordem do `ApplyCharge`:** marca → efeitos → Vida (`applyDamage`, uma linha por personagem com o total)
  → sobra (só `round`) → `applyDeaths` (Morto + fila) → `rederiveForStatus` → linha no livro →
  `ResolvedAt = now` nos testes. O resultado (`ChargeResult`) leva `Writes`, `Damaged`, `Deaths`,
  `DeathDrops`, `Tests` (sem leitores: a sala os fixa) e `StoppedBeforeDeath`.
- **Round disputado:** `CloseRoundWithCharge` cobra depois do `AddRoundSecond` e **antes** de fechar o
  round (a linha leva o id dele; a fila do morto sai antes do próximo round). Um efeito aplicado no meio
  do round só entra no próximo segundo (a marca já está no segundo de agora).
- **Troca de cena:** **uma** cobrança `clock` do trecho todo (o segundo do round + o salto até
  `storyAt`), `SimulateSceneChange` sem mutar e `ChangeSceneWithCharge` conferindo o plano (versão,
  marca, origem da prévia, destino e tipo, com recusa de `nil` se havia algo a cobrar).
  `drained` é lido **antes** da cobrança.

### O livro de cobranças (`statustick`, `status_ticks`)

Uma linha por cobrança (`Charge`: `Cause` round/clock/realTime, `From`/`To` ingênuos, por personagem as
perdas segundo a segundo — só os segundos com perda —, `Died`, `DiedAt`, `ColdDeath`, `DeathEffectID`, `RefundedAt`,
`CreatedAt`; cena e round `NOT NULL`, sem FK: a sessão sempre tem um par ativo quando cobra). A linha é
**imutável** salvo `refunded_at` (`INSERT … ON CONFLICT DO NOTHING`; devolver só marca o que não foi
devolvido). A sessão guarda em memória as linhas depois do limite do relógio (antes dele o relógio não
volta); a poda é preguiçosa (`ApplyCharge`/`RefundPreview`/`Refund`/`LoadCharges`). Na carga,
`ListAfter(limite)`. O histórico lê `ListForMatch` (devolvidas inclusive). O evento de status de uma
cobrança leva `status_effect_events.tick_uuid` (migration `20261222000002`), sem `action_uuid`; só a
reserva mudando não grava evento.

### A devolução

`RefundPreview(to)`/`Refund(to, now)`: soma de volta a Vida das cobranças não devolvidas em (`to`, marca],
tira o Morto que uma delas pôs (`DeathEffectID` ainda presente e `DiedAt > to`), recua a marca para `to`.
Intensidade, pontos, efeitos que saíram e testes ficam. Sem nada a devolver = no-op (marca e versão
intocadas); tudo calculado antes de mutar. **Cobrança que atravessa o `to`:** é devolvida **inteira**
(`Refunded`) e a parte até `to` vira uma **linha nova** (id novo, mesma causa/cena/round, `CreatedAt` da
original, só as perdas ≤ `to`, a morte só se `DiedAt ≤ to`); uma parte que não cobrou ninguém não vira
linha. Os testes da original continuam ligados a ela. Por quê: o livro é imutável, então dividir é
devolver e gravar o que fica.

### A sobra (no `ModifierLedger`, desde o merge do #128)

O `leftover` do teste que zerou os pontos, só na causa `round` (L10), entra no `ModifierLedger` do
personagem (`grantRecoveryLeftover`, `charge.go`) como uma entrada `match.DimBarSpeed`,
`LifetimeNextOwnAct`, `ScopeAnyone` — a mesma vida das mecânicas do fluxo disputado
(`duel_modifiers.go`; ver `combat-engine.md`, "Até quando vale um modificador do duelo"). O
`deriveSpeeds` a lê do ledger do ato (`ledgerFor`: a vista do vivo numa ação na fila, o gasto num ato
que já agiu), reparte por `Action.SplitSpeedBonus` (metade em cada barra numa combinada) e a soma como
`RollInput.Bonus` (`Action.RecoveryBonus` guarda o que a última derivação leu). **Gasta** pelo primeiro
ato do dono que cobra alguma barra (`OwnAct.ChargesBar`; a ação quando abre, a reação quando é enviada);
até lá toda ação dele na fila a mostra. **Cai** como as outras `LifetimeNextOwnAct`: `CloseRaceRound`
(round disputado em que podia agir e não agiu), `DropOwnAct` (Race→Free, troca de cena, fim da partida).
O round fechado re-deriva a fila de quem a ganhou com o round novo de pé (`ChargeResult.Recovered` →
`rederiveChanged`) e a sala re-descreve ao mestre (`action_queued`). **Perdida num reinício (aceito):**
o ledger vive em memória, como a fila.

### Atordoamento depois do dano (`stun.go`)

O dano que volta ao atacante usa o mesmo fluxo. O turno guarda uma Defesa por origem,
mas a Tenacidade usa a soma das perdas líquidas do atacante. Zero dispensa o teste.
Se a soma matar, o fechamento aplica Morto e dispensa o teste automático. Nenhum
Lesionado é gerado pela devolução.

O resolvedor, com `EffectiveDamage > 0`, deriva Tenacidade do alvo contra o dano final (`StunOutcome`;
`Failed` = `AutoFailed` ou total < dano; empate passa; `Points` = dano − total, mín. 1) a partir de
`Turn.StunAttempts(alvo)` (em memória, não gravados) e pede os dados que faltam em `DiceShort`
(`DiceRef.StunTarget`): rolado uma vez, relido contra o dano final de cada resolução. No fechamento,
`applyResolution` → `applyDeaths` → `applyStuns` (mesmo `now`): cada alvo vivo que falhou ganha (ou soma
no) Atordoado (`TurnTransition.Stuns`), a fila que ele recusa sai (`StunDrops`) e um teste automático por
alvo com dano final > 0 (`StunTests`, contêiner = a ação do turno, `Cause "hit"`). Morto no golpe (ou
antes): nem Atordoado nem teste; o `Stun` fica na resolução do mestre. Na falha de um teste,
`StunFromSkillTest` depois do `DamageFromSkillTest` + `DeathBySystem` (contêiner = o lote,
`Cause "skillTest"`), só para quem falhou: quem passa não leva dano (o `HalfOnSuccess` saiu em
2026-12-22, regra do dono), então não rola. `Consequence.Stun` não vai no corpo do lote: é gravado como automático à parte.

### A corrente contra um status (`chain_against.go`)

`ChainSpec.Against` (paralelo a `Tests`) e `CanSee` (o corte da sala: lista + visão; nil = o mestre);
`ChainTestEdit.Against` só no `AddChainTest`. O tratar é `NoDifficulty` (o `Walk` já zera a margem e
ignora "derruba"). A CD de sair do Preso por coisa é **relida quando a corrente acontece**
(`syncEscapeDifficulties`), com o modo do efeito. Todo teste `against` de uma corrente que aconteceu é
marcado `AgainstSettled` (em memória) na hora, pesando ou não: mudar a corrente depois nunca o faz pesar
nem desfaz. Um teste acrescentado pelo mestre a uma corrente que já aconteceu pesa na hora, uma vez. O
efeito pode ser de qualquer personagem, então as gravações vão em `ChainHappening.AgainstWrites` (com
`Change` e `ActionID`), a Vida do último desconto em `AgainstHP`, e a morte por ele tira a fila do morto
(`DeathDrops`, `DeathSwaps`). Se o efeito saiu, mudou de coisa para personagem ou trocou quem segura,
a tentativa anterior não remove o vínculo atual. A sala (`applyAgainstLocked`) carimba e grava pela regra da casa (fora de turno na hora; no
fechamento, com o turno que fechou).
Se o tratamento acontece na abertura seguinte, a sala separa
[a Vida de cada turno](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos)
mesmo quando os dois alteram a mesma ficha. Um teste de lote que tira
mais Vida durante a gravação do turno anterior fica com o tratamento
no novo turno.

### Sala: anúncio e gravação

- **Anúncio** (`charge.go`, `recordChargeLocked`/`announceCharge`): `character_hp_changed` →
  `action_cancelled` → `status_effects_updated` → `automatic_tests`, depois da gravação. Os eventos
  levam `TickID` = a linha do livro, sem `ActionID`, no round da cobrança. No tempo real, um efeito cuja
  reserva muda manda `status_effects_updated` (e grava) a cada segundo: é o contrato.
- **Uma cobrança, uma unidade (ruling).** Escritas, eventos, fichas, linha do livro, testes automáticos e
  as ações que ela cancelou viajam juntos e nunca meio gravados. Sem turno, vão para
  `unwrittenStatusEffects` + `unwrittenSheets` + `unwrittenAutomatic` (`AutomaticWrites`: `MatchID`,
  livro, `Refunded`/`RefundedAt`, testes, `CancelledActions`). A transação de
  `PersistRoundClose`, `PersistTurnClose`, `end_match` (`MatchEndData.Automatic`),
  `persistClock`, `CloseSceneAndRound` e `PersistMapChange` leva a unidade inteira.
  `pgclock.WriteChargeTx` inclui os [lotes de perícia pendentes](skill-tests.md#gravação).
  Fora de turno, se há um lote ou uma cobrança na fila, `flushStatusEffects` delega
  a gravação a `flushSkillTestsLocked`. Depois de `chargeRoundRowsReadyContext`
  garantir as linhas do round das canceladas, a sala usa `SkillTestRepo.Write`
  ou, para [recuperar uma devolução](clock.md#gravação), `ClockRepo.Save`.
  O preparo e a gravação usam o [mesmo prazo](skill-tests.md#gravação).
- **Com o fechamento do turno no mesmo comando**, a cobrança do round vai no `turnWrites` do turno que
  fechou (`chargeStatus`, `chargeDamaged`, `chargeAuto`), depois das escritas do turno e dos
  `automaticTests` dele, na transação do turno; uma falha devolve tudo, inteiro, ao pendente
  (`keepAutomaticUnwrittenLocked`). As canceladas da cobrança **nunca** apontam para um turno
  (`turn_uuid` NULL): a cobrança é do round.
- **Idempotência da cura:** `status_ticks` `ON CONFLICT DO NOTHING`; testes automáticos, upsert;
  `cancelled_actions` `ON CONFLICT (uuid) DO NOTHING`.
- **Pelo relógio:** a exceção do turno aberto, a cadência do tempo real e "a marca nunca à frente do
  livro" estão em [`clock.md`](clock.md#gravação).

### Resíduos aceitos e decisões deliberadas

- **A sobra se perde num reinício** (como a fila).
- **Um teste que falha sozinho trava** pelo resto da cobrança (acima).
- **A prévia fica velha** quando a hora da história muda antes da confirmação. O mestre pede de novo
  ([`clock.md`](clock.md#a-prévia-do-salto)).
- **A morte imprevisível** pelo último desconto depois da Cura entra na hora, mesmo no tempo real
  ([`clock.md`](clock.md#tempo-real-e-a-pausa-antes-da-morte)).
- **Comando de relógio com turno aberto grava a cobrança na hora**, sem `TurnID` nos eventos; **a mesma
  ficha** com cobrança do relógio e Vida do turno grava a barra atual; **o evento de relógio se perde**
  quando uma cobrança pendente não pode ser gravada ([`clock.md`](clock.md#gravação)).
- **Um fechamento de turno que falha perde o teste do atordoamento do golpe** (M-6): a linha da ação não
  existe. O Atordoado em si não se perde (volta ao pendente pelo caminho do Morto), nem a cobrança do round
  fechado no mesmo comando.
- **Os testes do golpe somem do histórico do jogador** junto do turno de um ator Escondido para ele, até
  o mestre revelar ([`skill-tests.md`](skill-tests.md#fase-3-pr-2--testes-automáticos-atordoamento-e-a-corrente-contra-um-status)).

## Congelando na fase 3 dos testes, PR 3

A [regra](../../game/combate/efeitos-de-status.md#sobrevivência) usa o relógio da história.
`statuseffect.ColdState` acompanha os parâmetros do efeito. `AdvanceCold` conserva o tempo
incompleto e `chargeCold` processa cada ponto depois das recuperações. `ColdChildren` também
monta os degraus iniciais na aplicação direta ou na falha de um teste e os limpa na remoção manual.
`ColdSource` identifica a origem dos efeitos. `ColdTouch` limita a contribuição ao toque quando
o Tato já tinha outras faces. Caído continua independente.

Cada transição e o progresso parcial final geram escritas com eventos no mesmo `tickId`.
Quando o relógio cobra um efeito com turno aberto, `preserveTurnEventsLocked` marca os
registros pendentes anteriores da mesma identidade como `EventOnly`. O fechamento mantém
os eventos sem sobrescrever o estado cobrado. Uma remoção posterior grava a exclusão.
O servidor grava na mesma transação os retratos, o livro e os testes automáticos.
`ColdDeath` distingue a morte pelo frio até numa cobrança que também tirou Vida.
`Refund` preserva essa morte e a escada. A volta integral do relógio fica para o Desfazer.

A migração `20261223000004` reinicia no nível 1 os efeitos ativos e as consequências pendentes
do modelo antigo. Eventos históricos preservam a intensidade antiga. Ver o
[contrato da barra de frio](../api/match-status-effects.md#barra-de-frio).

## Barras e efeitos no mapa

`Room.handleAdjustStatusBar` autoriza o mestre. Sob a trava de escrita da sala,
`MatchSession.AdjustStatusBar` compara o valor da prévia e aplica o ajuste nos limites da
ficha. O Morto continua dependendo da remoção do efeito para voltar. Uma mudança de Vida
recalcula a prévia de morte do turno aberto e mantém a mensagem de variação de HP.

`snapshotVitals` e `AdjustStatusBar` consultam `CharacterSheet.AvailableStatusBar`.
A Aura só fica disponível com o Nen da Consciência a partir do nível 1. Antes disso,
a sala omite a barra e recusa o ajuste mesmo que a ficha tenha pontos de Aura gravados.

O ajuste marca a ficha em `unwrittenSheets`. Fora de turno, `flushStatusEffects` grava
as três barras mesmo sem efeitos pendentes. Com turno aberto,
`markTurnSheetsUnwrittenLocked` reserva a mudança para o fechamento.
Ao cobrar outra ficha, o relógio só recupera as barras já pendentes antes
do turno, inclusive as de um [fechamento que falhou](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos).
Uma [cobrança da própria ficha](clock.md#gravação) leva as barras atuais.
Um ajuste de Vida sobe o
`statusVersion`, então uma prévia de salto do relógio pedida antes fica velha
(`clock_preview_stale`). O ajuste nunca mata: ele recusa valores abaixo do mínimo da barra, e o
Morto continua vindo só pelo caminho único da morte. Em caso de falha a ficha continua pendente, inclusive para o fim da partida.
Cada alteração cria uma referência `pendingSheet`. Se uma rolagem do jogador e um ajuste
do mestre mexerem na mesma ficha enquanto o banco grava, só a referência que entrou na
transação pode ser descartada. A mudança mais recente segue para a próxima gravação.

### Compartilhamento por partida

O mestre define a [projeção das barras](../api/match-status-effects.md#set_vital_viewers)
com `set_vital_viewers`. A permissão independe dos efeitos e da percepção. A
`MatchSession.PlanVitalViewers` valida a seleção inteira e monta um retrato novo.
O atalho troca o padrão dos PJs e descarta suas exceções, mantendo as escolhas dos NPCs.
`CanReadVitals` avalia o dono, a escolha individual e o padrão, nessa ordem. O padrão
se aplica também aos PJs futuros porque depende do participante, sem enumerar fichas.

A configuração da partida vale assim que o comando termina, mesmo com turno aberto.
Sob `persistMu` a sala prepara a troca com `r.mu`, solta `r.mu` para gravar e só
depois do sucesso aplica e avisa com `r.mu` de escrita. Uma falha recusa a mudança.
A migração `20261226001500` cria `match_vital_settings` para o padrão, `vital_grants`
para o modo e instante de cada escolha e `vital_grant_viewers` para os jogadores
específicos. O repositório de partida troca o retrato numa transação e lê tudo numa
consulta. `InitMatchSessionUC.WithVitalViewers` restaura a configuração no início e
na reidratação. Um erro de leitura impede a instalação de uma sessão incompleta.

Com `board_unavailable`, `seesCharacterLocked` protege também as barras e os
status de terceiros. Se um jogador recuperar o mapa, `syncSight` atualiza
os demais sem refazer o estado de combate. Com sessão ativa, a tentativa de
carga no registro do mestre reenvia `match_full_state` aos demais, com barras
e status filtrados pela visão disponível. Se a leitura falhar, os demais
recebem o retrato de combate sem um novo `map_full_state`. Uma sala sem
mapa por escolha continua usando visão livre.

`Room.vitalAccessLocked` é o corte único no estado inicial, nos ajustes, na volta à
visão e em `broadcastHpChanges`. Mestre e dono têm acesso integral. Para terceiros,
a sala exige a permissão e `seesCharacterLocked` no envio e troca Stamina por Aura
quando disponível. O enfileiramento é sem bloqueio sob `r.mu`, de forma que um valor
anterior à revogação nunca chega depois dela. `Client.vitalSight` registra só as fichas
compartilhadas já enviadas na conexão. O valor falso preserva a última leitura durante
a perda de visão. `syncVitalSight` envia os valores atuais na volta. A revogação
remove a entrada e avisa mesmo fora da visão, sem citar um NPC desconhecido.

Para efeitos, depois do filtro de visão, a sala consulta a lista efetiva
de `ResolveListing`. Se houver um único jogador nela, a projeção dele inclui `onlyYou`.
Isso vale mesmo que seja um personagem de outro jogador.


## Morte (fase 2)

Decisões do dono: spec §16.4 itens 28–32 e `docs/superpowers/specs/2026-11-15-status-effects-design.pt-br.md`.

- **Mínimo da barra.** `HealthPoints.min = -NegativeMax()`, onde `NegativeMax = ⌊10 + nível de
  Vitality + valor de Resistance + bônus de Físicos⌋` (recalculado em `Upgrade`). `DecreaseAt` não
  tem piso (o HP exato fica: −40 é −40) e `SetCurrent` só limita pelo máximo.
- **Quando morre.** Quando o HP **aplicado** fica **abaixo** do mínimo (um além; no mínimo é vivo).
  É decidido pelo HP **aplicado no fechamento** (`matchsession/death.go`, `applyDeaths`), não pelo
  `Dies` da resolução, que é só a **prévia** do mestre (`dies` em `service/turn_resolver.go`, por
  alvo, não cumulativo, zerado para quem não é mestre em `ProjectResolution`).
- **Fluxo no fechamento** (`close_turn`, `open_next_action`, `pull_action`, os três por
  `closeOpenTurn`): `applyResolution` → `applyDeaths` (aplica o `dead` a cada ficha danificada que
  ficou abaixo do mínimo e ainda não estava morta, e tira da fila o que ela tinha pelo mesmo caminho
  de qualquer status) → `advanceLedgers`. O resultado vai em `TurnTransition.Deaths` (as gravações,
  uma aplicação por morto) e `DeathDrops` (as ações que saíram da fila). `open_next_action` e
  `pull_action` fecham o turno **antes** de escolher (2026-12-19, ver `combat-engine.md`, "Até quando
  vale um modificador do duelo"), então a ação de quem morreu já saiu da fila quando o agendador
  escolhe.
- **Sala.** `recordDeathsLocked` carimba os eventos como os de qualquer mudança, **mas no turno que
  fechou** (e no round dele) e os guarda em `turnWrites.deaths`, que o `persistClosedTurn` leva em
  `TurnCloseData`: o Morto entra **na transação do turno que o causou**. As ações derrubadas são
  registradas como canceladas pelo mestre, também nesse turno. **Ordem dos avisos:**
  `broadcastHpChanges` (HP que matou) → `announceDeaths` (`action_cancelled` das ações derrubadas e a
  lista nova de status de cada morto, por `syncStatusViews`, pela névoa) → `broadcastTurnClosed`.
- **O que o `dead` é.** Peça de `Unconscious` (`Pieces` dos dois são `stunnedPieces(0, false)`),
  `PublicByDefault`, sem parâmetros, sem apelido, **não traz o Caído**, sem saída própria. O caso de
  uso recusa aplicá-lo à mão (`status_effect_invalid`, "O Morto entra só pela regra.").
- **Desfazer.** `StatusEffectsUC.Remove(..., hp *int)`: valida **tudo antes** de mexer na sessão;
  `hp` só no `dead`; padrão = o mínimo, só se o HP estiver abaixo (nunca rebaixa); igual ao HP de
  agora não é mudança. A mudança volta em `StatusEffectChange.HP`. A sala marca a ficha em
  `unwrittenSheets` (`markSheetsUnwrittenLocked`): fora de turno, o `flushStatusEffects` grava as
  barras na **mesma transação** dos efeitos (`StatusEffectRepo.Write(ops, bars)`); dentro de um turno,
  o fechamento as leva como leva qualquer ficha dele. **Efeito colateral intencional:** o flush leva
  **toda** ficha em `unwrittenSheets`, inclusive as de um fechamento que falhou antes — as duas
  coisas (status e HP) ficam pendentes juntas ou vão juntas.
- **Retomada da partida.** Além dos efeitos atuais, `InitMatchSessionUC` pede a
  `ListDeathRemovals` os IDs das fichas participantes com remoção de Morto gravada nessa partida.
  O índice parcial da migração `20261231000012` cobre esses eventos em `status_effect_events`
  (`change = 'removed'` e `snapshot->>'kind' = 'dead'`). A aplicação pode ter ocorrido em outra
  partida. Se a leitura falhar, a sessão não abre. `LoadDeathRemovals` recompõe `everDead`
  sem reaplicar o efeito ou alterar a Vida.
- **A marca da ficha (`dead_at`)** só muda no **fim da partida**. Para quem termina com Morto,
  inclusive quem morreu de novo, `DeadMarks()` indica a morte e `PersistMatchEnd` preserva a
  data anterior ou grava a data do fim. Para quem teve Morto e termina sem ele, a mesma
  transação limpa a marca. As demais fichas ficam como estavam.

## Fim da batalha: a Guarda aberta sai

`change_scene` cria outro round em `Free` (`planSceneChange`) e preserva o `openGuard`
público. Só mudar o regime do mesmo round de `Race` para `Free` dispara a remoção
do fim da batalha. A [brecha particular da finta](../../game/testes.md#a-falha-por-10-ou-mais-numa-finta-de-ataque)
termina com a sequência na troca de cena.

No tratamento de `MsgTypeChangeRoundMode` (`room.go`), a sala remove a Guarda pública
na mesma seção crítica do `Execute` (decisão do dono de 2026-11-27, spec §10).
`endBattleStatusEffectsLocked` (`status_effects.go`) tira o retrato de antes
(`statusBeforeLocked`), chama
`MatchSession.EndBattleStatusEffects` (uma remoção `ChangeRemoved` por `openGuard`, fichas em ordem
estável) e passa a mudança por `settleStatusChangeLocked` com `statusUndo{}` — o mesmo pós-caso-de-uso
do `runStatusEffectChange` do mestre, sem cliente, sem âncora e **sem desfazer**
(`undoInTurnAppliesLocked`/`giveBackLocked` não rodam).

Com o turno aberto, `SetRoundMode` recusa a troca antes de mudar a sessão. Uma Guarda aberta
aplicada nesse turno continua em `turnWrites.statusEffects` até o fechamento gravar a aplicação.
Só então o mestre pode passar para `Free`. Para as remoções do fim da batalha,
`holdStatusEffectWritesLocked` sempre pede gravação imediata, sem identificador de turno ou ação.
Depois de soltar a trava, a sala chama `recordRoundModeChanged`, anuncia `round_mode_changed` e
as barras e chama `announceStatusChange`, que grava as remoções e anuncia pelo `syncStatusViews`.

O `runStatusEffectChange` do mestre é as mesmas três peças: `statusBeforeLocked` → o caso de uso →
`settleStatusChangeLocked` (com `statusUndo{allowed: true, restore}`) → `announceStatusChange`.

## Quem vê (lista) e visão (névoa)

Armazenamento da lista: coluna `audience` JSONB **anulável** (`NULL` = padrão do tipo;
`{"everyone":true}`; `{"players":[…]}`; `{"players":[]}` = só o mestre). `statuseffect.Listed`
é a **única** conta de lista (`audience.go`): o mestre sempre; com lista, só quem está nela
(o dono não entra implicitamente); sem lista, público do tipo → todos, NPC → ninguém, PJ → só o
dono (ou todos, com `MatchRules.PlayerStatusEffectsPublic`).

A **visão** é somada pela sala em `seesCharacterLocked` (`sight.go`): o dono sempre; um
Escondido (`hiddenFromLocked`, que reusa `Listed` com o mesmo `Subject` da projeção —
`statusSubjectLocked` existe para as duas contas nunca divergirem) não é visto por quem está fora
da lista; sem tabuleiro, todos; com tabuleiro, o personagem precisa de peça, a peça não
escondida **para esse jogador** (`pieceHiddenForLocked`: `visible:false` global **ou** Escondido
por jogador, nunca escrito em `Visible`) e o centro dela dentro da visão do jogador.

**Projeção por destinatário** (`projectStatusEffectsLocked`): o mestre vê tudo com `visibility`
e `public`; os demais, o que `Listed` dá, e só se `seesCharacterLocked`. `syncStatusViews` compara
com o que cada um recebeu da última vez (`statusViews`, por jogador e personagem) e manda um
`status_effects_updated` só quando difere; quem não vê o personagem agora não recebe nem tem o
cache tocado (fica com o último estado visto). Lista vazia e sem entrada no cache valem o mesmo
(não há o que apagar).

Se a cobrança e uma corrente mudam a mesma ficha, a projeção já enxerga o
resultado da corrente. `beforeChains` identifica as fichas que a sala vai
anunciar depois de `action_chain_updated`. A cobrança e a retirada de âncoras
no fechamento usam `syncStatusViewsExcept` para aguardar esse anúncio sem
atualizar o cache dessas fichas. Para saber até quando os testes automáticos
esperam, a sala considera todas as fichas da cobrança em `chargeNews.related`.
Essa lista inclui quem perdeu Vida, mudou de status ou rolou, as fichas cujas
âncoras mudaram e quem está Preso a uma delas. A última corrente que atualiza uma
dessas listas envia a leva inteira, depois de conferir o fim da partida.
A gravação e a seleção dos leitores continuam no momento da cobrança.

**`syncSight`** é o ponto de reacerto depois de tudo que pode mudar a visão (peça que andou ou
saiu, parede, NPC que entrou, Escondido que mudou): `broadcastBars` (cada jogador, a vista dele) +
`syncStatusSight`. É adiado no fim de `relayPieceMove`/`relayPieceRemoved` e chamado em
`enrollLiveNPC`. Um Escondido que muda tira antes um retrato de quem vê cada peça
(`pieceSightLocked`), e `relayHiddenChange` manda `piece_removed`/`piece_moved` a quem perdeu ou
ganhou, antes de barras e status.

Barras também são por jogador (`BarsViewFor(isMaster, sees)`; cache de dedupe por jogador) e
`npc_added` vai só ao mestre (decisão 3).

### O aviso "Soltar" (`releaseSuggested`)

Num Preso por personagem (`Params.RestrainedBy == RestraintCharacter`), a projeção do **mestre**
põe no efeito do preso `statuswire.Effect.ReleaseSuggested`, calculado por `releaseReasonsLocked`
(`status_effects.go`) a cada projeção, sem estado guardado: os efeitos de quem segura
(`HolderID`) dão `stunned` (Atordoado ou Inconsciente), `prone` e `dead` — cada um pelo que ele
tem, então o Morto da regra lê só `dead` —, e as peças dão `movedAway` (`movedAwayLocked`: a peça
de quem segura a mais de um passo da do preso por `mapservice.SlotDistance`, o espelho do
`slotDistance` do front — quadrado conta a diagonal, hex é a distância axial; sem tabuleiro ou
sem peça de um dos dois, nunca). Ordem fixa `stunned, prone, dead, movedAway`; vazio = ausente.
O jogador nunca o recebe: `statuswire.ForPlayer` o corta, e o histórico (REST) nunca o põe.

A projeção do preso muda quando **outro** personagem muda, então há dois pontos de reacerto,
ambos apoiados no dedupe de `statusViews` (o jogador, cuja lista não muda, não recebe nada):

- **Status de quem segura** — `syncStatusViews` é o ponto único: antes de projetar, a lista de
  personagens ganha os presos que algum deles segura (`withHeldLocked`). Cobre o comando do
  mestre, a falha de teste de perícia e o fim da batalha (via `announceStatusChange`) e a morte no
  fechamento (`announceDeaths`).
- **Peça de quem segura** — `syncSight` (adiado em `relayPieceMove`/`relayPieceRemoved`: arrasto,
  movimento aberto, fuga fechada, peça removida) já reprojeta todo personagem com efeitos, o preso
  incluído.

O `match_full_state` do mestre usa a mesma projeção, então o aviso sobrevive à reconexão.
O aviso oferece `remove_status_effect` ao mestre. A ação de quem segura segue
[o fluxo de Soltar](combat-engine.md#soltar-um-personagem).

## Quando se grava, e como se cura

Regra da casa (spec §10): **dentro de um turno aberto nada é gravado antes do fechamento.** O
**momento da gravação é decidido pela sala**, não pelo caso de uso (que não faz I/O e só devolve
`StatusEffectChange.Writes`): `holdStatusEffectWritesLocked`.

- Turno aberto: as gravações vão para `turnWrites.statusEffects` e o `persistClosedTurn` as leva
  em `TurnCloseData.StatusEffects`, na transação do turno.
- Fora de turno, com repositório: entram no fim de `unwrittenStatusEffects` e o chamador, já sem
  trava, chama `flushStatusEffects` (**grava antes de avisar**, como as master actions: o aviso
  serve de barreira nos testes).
- Sem repositório de status, a sala ainda guarda os efeitos de uma rolagem
  com o lote. As mudanças avulsas ficam apenas na sessão.

**Cura:** uma gravação que falha continua pendente (`unwrittenStatusEffects`, em `unwritten.go`)
e vai **na frente** da próxima gravação que dá certo: a próxima mudança de status fora de turno,
o próximo fechamento de turno (que também devolve as do turno que falhou, logo depois do prefixo
que copiou: a ordem real) **ou o `end_match`** (`MatchEndData.StatusEffects`, na transação do fim:
`PersistMatchEnd`). Cada gravador descarta **exatamente o prefixo que copiou**. Uma sala que
fecha com gravações pendentes (ou com um turno aberto) registra no log (`logDroppedTurn`).

**A ordem das gravações.** Entre o fechamento em memória e o retrato do `persistClosedTurn`, outro
comando (um segundo socket do mestre, um teste rolado, o tick do tempo real) pode mudar o mesmo
efeito fora de turno. A mudança dele vai antes no banco, então o valor que o turno fechado carrega já
é velho: `holdStatusEffectWritesLocked` e a cobrança chamam `preserveTurnEventsLocked`, que o deixa
só com o evento (`Write.EventOnly`). O último estado é sempre o que fica na ficha.

### Cadeia de trava

O tabuleiro e os fechamentos de turno e de round seguem `persistMu` → `r.mu`.
`flushStatusEffects` e `flushSkillTests` podem recuperar uma devolução com o
[relógio](clock.md#cadeia-de-trava-e-latência), por isso seguem
`clockPersistMu` → `persistMu` → `r.mu`, como `persistClock`, `change_map` e
`end_match`. A sala mantém `persistMu` da cópia ao descarte das pendências.
Quem já tem `persistMu` nunca toma `clockPersistMu`. A sala solta `r.mu`
antes de qualquer I/O ou de chamar `dispatchPerPlayer` (que toma `r.mu`).

## Modo dono, pontos não definidos, `blockedBy` e cards de NPC

Contrato: [`../api/match-status-effects.md`](../api/match-status-effects.md). Spec §16.9/§16.10.

**`owner`** é uma marca em `Audience.Owner`, não uma lista resolvida: `Listed` entende que vale o
dono do personagem (num NPC, ninguém além do mestre). O histórico a resolve como a regra padrão.

**Pontos não definidos:** `Params.Points == 0`. O status não recupera e segue impedindo até o mestre
definir ou remover; no fio, `points` some.

**`blockedBy`** em `action_cancelled` lista os tipos que o destinatário vê (`Listed`); sem nenhum,
o campo some e o leitor não vê a causa (`action_cancelled` não tem mensagem), mas `byStatus: true`
vai a ele e ao mestre. A mesma causa (`statusCauseLocked`, regra única do aviso e do registro) é
gravada em `cancelled_actions.blocked_by`/`blocked_by_owner` e volta no `GET /history`. Já a recusa
`blocked_by_status`, ao enfileirar, usa a frase "devido a um status desconhecido" quando nenhum
dos tipos que bloqueiam é visível a quem tentou.

**Cards de NPC** (`npc_cards`, `npc_cards.go`): o livro mora em cada `Client` de jogador e é
conferido em `SendMessage`, sobre os bytes; o mutex dele é folha (`r.mu` → livro). O mestre nunca
recebe. Um NPC Escondido para o jogador não gera card.

## NPC ao vivo

`enrollLiveNPC` atende ao `add_npc` e à colocação da peça de um NPC ainda fora da sessão.
Antes da entrada, `readLiveNPCStatusEffects` consulta os efeitos da ficha (`ListBySheets`) e
as remoções de Morto dessa ficha na partida (`ListDeathRemovals`). Ambas as leituras ocorrem
sem `r.mu`. Se uma falhar, a sala registra o erro e recusa a entrada.

Depois que `AddNPC` aceita a ficha, a sala chama `ReplaceStatusEffects`, `LoadDeathRemovals` e
`refreshNPCCardsLocked` na mesma seção de escrita. Assim o card do NPC fica protegido de quem
não percebe o Escondido dele, e o [encerramento](#morte-fase-2) reconhece a remoção de Morto
mesmo se o NPC estava fora da lista quando a mesa reabriu. A mesma goroutine envia
`npc_added` pelo `sendToMaster` e depois chama `syncSight`. Pela pista direta, o mestre recebe
`npc_added` **antes** dos efeitos do NPC.

Mesmo que o mestre troque de conexão, a [sala](../websocket.md#arquitetura) mantém
`masterTurnMu` para leitura até o comando inteiro terminar. Se o NPC entrar, o
`end_match` seguinte já encontra a remoção em `DeadMarks` e limpa `dead_at` se a
ficha continuar viva. Se o fim for gravado primeiro, a inscrição pendente nem chega
a escrever em `match_participants`.

## Histórico: eventos, listas, revelações e âncoras

Contrato: [`../api/match-history.md`](../api/match-history.md).

**Gravação.** Cada mudança de status carrega um `statuseffect.Event`. A sala fixa o
instante e os leitores antes de gravar o evento na transação do efeito. As migrações
`20261226001100` e `20261226001101` substituem as listas embutidas por relações.
A implantação requer atualizar API e servidor de jogo junto com o banco. Uma lista
ilegível ou ambígua cancela a migração e identifica a linha. O `Down` guarda em
`snapshot.visibilityV5` as referências e provas que o leitor antigo não consegue
projetar em segurança. A subida as recupera.

As funções temporárias da migração podem ser redefinidas. Assim,
subir, desfazer e subir novamente funciona na mesma conexão PostgreSQL.

| Relação | O que a leitura usa |
|---|---|
| `status_effect_viewers` | Escolhas explícitas da ficha. `character_status_effects.audience_mode` distingue `default`, `everyone`, `owner` e `selected`. O último pode não ter jogadores. |
| `status_event_viewers` | Uma linha por evento e jogador. `granted_at` prova a visão antes ou depois da mudança. `hidden_by` registra o bloqueio. As posições da lista explícita, da resolvida e das referências são independentes. Só estar numa lista não prova visão. |
| `action_concealments` e `action_viewers` | Uma restrição por ação e ficha protegida e uma linha por leitor. A restrição sem leitores mantém apenas mestre e dono. Uma ação pública não cria linhas. |
| `action_move_viewers`, `turn_landing_viewers` e `master_action_viewers` | Vereditos de movimento, pouso e ato do mestre. `full` inclui o destino, `left` conserva apenas a saída. `move_recorded` distingue registro vazio de ausência. |
| `skill_hold_viewers` | Leitores da oposição do Preso. A revelação de status não altera permissões de testes. |

**Leitura.** `VisibleInHistory` libera sempre para o mestre. O jogador precisa ver
a âncora e ter uma revelação que cubra o evento ou combinar a visão no instante com a
lista aplicável. A revelação do Escondido que o bloqueava pode suprir a visão. Para
o ícone de Escondido, vale a lista resolvida na hora. Para outros efeitos,
`LatestListings` lê o maior `seq` entre partidas. Um status privado continua privado.

A consulta de eventos carrega `EventRecord.AnchorStored` quando a ação existe
no turno indicado. Se ela ainda não constava da árvore lida pelo histórico,
a consulta coincidiu com um fechamento e o evento aguarda a próxima leitura.
Uma reação substituída ou um turno não gravado continuam com o tratamento
de evento sem âncora.

O histórico usa a abertura para o ator, a primeira inclusão para cada alvo
(`HiddenRecord.TargetedAt` no alvo tardio) e a abertura ou o fechamento para cada
reação. O mestre e o dono sempre percebem o próprio personagem. Uma permissão só
vale se `granted_at` não superar o instante do fato. A migração usa o próprio fato
como prova. Um recém-chegado não herda acesso. O banco agrupa os leitores por ação
antes de juntar os turnos. As canceladas continuam restritas ao mestre e ao dono.

**Revelações.** O REST verifica se houve evento em qualquer partida e se a ficha
participa desta. O corte é o maior `revealed_at` do efeito entre partidas, inclusive.
Cada gravação toma uma trava consultiva compartilhada por efeito até o fim da
transação. A revelação toma a exclusiva e `compact_visibility` marca os fatos cobertos,
descarta os leitores redundantes e preserva âncoras, listas e referências independentes.
A gravação tardia consulta o corte depois da trava e já insere o fato compacto.
A sala não recebe aviso. O front relê o histórico.

**Âncoras** (`actionId`, a causa; `status_anchor.go` + `matchsession/anchor_moves.go`). Só o mestre
informa, e só uma action/reação do turno aberto. Enquanto o turno está aberto a sala as mantém
sob `r.mu`: **seguem** (reação sentada substituída pela do jogador, ou refeita por status → a nova;
sentada que sai sem substituta → a action do turno); **relink** (`relink_status_effect`) as troca
à mão; o mestre vê a âncora viva em `turnActionId`. **Desfazer** (`remove_status_effect` de um
efeito aplicado neste mesmo turno) apaga todas as gravações e eventos pendentes dele e tira o id
dele das restrições de ações e eventos do turno (`purgeEffectFromTurnLocked`: nas ações, a
entrada do personagem sai inteira); as ações da fila
que ele cancelou continuam canceladas, a não ser que o mestre peça a devolução (abaixo). Depois
do fechamento o histórico é definitivo.

**Devolver o que o status cancelou (D3, dono do produto 2026-11-20).** Quando
`dropRefusedByStatusLocked` tira ações da fila com turno aberto, o turno guarda o **registro do
desfazer** (`turnWrites.statusCancels`): efeito → os `matchsession.StatusDrop` que saíram, em
ordem de remoção, atribuídos a todo efeito do personagem que a mesma mudança aplicou ou editou
(atribuir a mais é seguro: a devolução revalida). O `StatusDrop` é o retrato do instante da
saída, tirado antes de a ação sair: a ordem de chegada dela (`MatchSession.arrivals`, que espelha
a ordem da fila e desempata), as edições do mestre (capturas, dados de perícias retiradas e o
valor editado de cada campo, que o `discardEdits` apaga) e se o movimento se apoiava numa base
ainda na fila, e os valores derivados que a saída recalcula (`derivedSnapshot`: `Speed` inteira,
`Move.Speed`, `Move.FinalSpeed`, `SystemBias`). O registro morre com o turno (fechamento, reinício,
`end_match`): depois dele não há o que devolver nem ponteiro velho. O mestre o vê em
`cancelledActionIds` (só efeito aplicado no turno). No `remove_status_effect`, o registro do
efeito é sempre apagado; só quando `undoInTurnAppliesLocked` desfaz esse efeito **e** veio
`restoreCancelledActions`, `giveBackLocked` chama `MatchSession.RestoreCancelledByStatus` — na
**mesma seção crítica de `r.mu`** da remoção e do desfazer, depois de o status sair da sessão.
A sessão **revalida, nunca repete**: ator na partida; id ainda não na fila (idempotente);
`statusBlock` dos status de agora; a cadeia de movimentos como estava na saída — o que se apoiava
numa base ainda na fila naquele instante volta só se ela continua na fila e é o fim da cadeia; o
que era cabeça (de fato, ou com a base já fora da fila antes do status — aberta, consumida) volta
só sem outro movimento pendente. A distinção é do instante da saída, não do de agora: uma base
cancelada depois da saída e uma que abriu antes dela parecem iguais na fila de agora. Nunca meia
cadeia, nunca garfo. A aceita volta ao mesmo lugar (`insertByArrival` + `PriorityQueue.InsertAt`,
pela ordem de chegada), com as edições do mestre de novo (`reapplyEdits`: valor editado, capturas,
dados retirados e a escolha privada sobre Escondido) e os valores derivados escritos de volta como estavam antes da saída
(`restoreDerived`) — **não** derivados de novo: um turno fechado entre o enqueue e a saída daria
outra velocidade, outro lugar na ordem do Race (o ledger muda no fechamento de um turno, quando o
próprio personagem gasta os modificadores do duelo num ato e quando eles somem — `combat-engine.md`,
"Até quando vale um modificador do duelo"). A exceção são esses modificadores do duelo: a saída
guarda um contador do ator (`StatusDrop.ledgerEpoch`, que `noteLedgerChanged` avança a cada vez que
eles nascem, são usados, gastos, perdidos ou somem), e, se ele mudou até o desfazer, a velocidade
de antes da saída carregaria um bônus já gasto (contaria duas vezes) ou deixaria de fora um que
nasceu. O mesmo vale se **outro** status do ator mudou nesse intervalo (`StatusDrop.reading` guarda
a leitura da saída). Nos dois casos a ação volta re-derivada pelo mesmo caminho das que ficaram na fila
(`rederiveIfReadingMoved` → `deriveSpeeds`, com os mesmos dados, as edições do mestre já de volta e
o viés do sistema com que ela chegou, `SystemBias`). **O desfazer só re-deriva quando o ledger do
duelo do dono (o contador `ledgerEpoch`) ou a leitura dos status dele mudou; senão, mantém os valores
de antes da saída.** Sem
mudança, volta exatamente como saiu; `reseatForStatus` refaz as reações; a recusada volta com motivo em português (`restore_refused`, só ao mestre). Cada
devolvida apaga o seu registro em `turnWrites.cancelledActions` e sai do registro de todo efeito
(`forgetRestored`). Uma recusa por outro status (`RestoreRefusal.BlockedBy`) passa o `StatusDrop`
ao registro de cada efeito desse tipo aplicado no mesmo turno (`passToBlockerLocked`): desfazer
os dois devolve a ação em qualquer ordem. Um empilhado cuja base foi recusada assim na mesma
chamada herda o `BlockedBy` da base e vai junto, depois dela. O cancelamento por status não marca troca (sem
`swapMarks`), então não há marca a desfazer; o fechamento da janela de fusão do relógio que o
cancelamento fez (`clearClockMergeLocked`, em `holdCancelledActionsLocked`) não é desfeito — é
inofensivo: só faz o próximo ajuste do relógio virar um evento próprio. O anúncio é
`action_restored` (mestre em `Full`, dono no corte do `ownQueue`, com `beforeActionId`) e o
`action_queued` do mestre; nunca `action_enqueued`, que é o ack casado pela ordem dos envios do
cliente.

**A reação trocada volta também (revisão final do PR 2).** Uma reação **não aberta** que o status
tirou do turno aberto (`reseatForStatus`: a enviada que o conjunto recusa e a sentada trocada por
outra de tipo diferente) entra no mesmo registro (`statusCancel.reactions`), como
`matchsession.ReactionDrop` — retrato tirado **antes** do `DropUnopened`: o turno, a reação inteira
(cópia; o turno guarda reações por valor e a que saiu não está em lugar nenhum — dados,
velocidades, `ConsumedActionIDs` vêm nela), o lugar entre as reações (`Turn.ReactionIndex`), se era
a sentada, o pouso do mestre e as capturas dele (que o `dropEdits` apaga). Sai em
`DropRefusedByStatusWithReactions` (o `DropRefusedByStatus` de antes é o mesmo sem as reações) e o
mestre o vê em `swappedReactionIds`. Com o mesmo `restoreCancelledActions`, `giveBackLocked` chama,
logo depois do `RestoreCancelledByStatus`, `MatchSession.RestoreSwappedReactions`, que **revalida,
nunca repete**: o turno dela ainda é o aberto; o reator ainda está na partida e ainda é alvo da
ação do turno; nenhuma reação com esse id no turno (idempotente); `statusBlock` dos status de
agora (`ReactionRefusal.BlockedBy`, passado ao outro efeito do turno por
`passReactionToBlockerLocked`, como as ações); o reator não mandou outra reação depois (a dele é a
última palavra) e a sentada que ficou no lugar não foi aberta (o narrado fica). A aceita volta
como estava (`Turn.RestoreUnopened`: mesmo id, mesmo lugar, sentada ou não, pouso; `reapplyEdits`
para as capturas; só as passivas recalculadas), no lugar da sentada que está lá — que sai, com as
edições dela, e passa as âncoras para a devolvida (`noteAnchorMove`, aplicado pelo
`followAnchorsLocked` na mesma seção crítica): a âncora que tinha seguido a reação para a sentada
volta com ela. **A barra fica coerente:** a reação cobrou na chegada (`RecordSecretSpeed`, pelo id
dela) e o status nunca devolveu; com a mesma reação de volta, a cobrança volta a corresponder a
uma reação do turno. A recusada (ou sem o pedido) fica como o status deixou: fora do turno, com a
barra cobrada. O anúncio é `reaction_restored` ao mestre (com `replacedReactionId`) e ao dono só
quando a reação é dele (uma sentada, `RestoredReaction.Seated`, nunca está em `ownReactions`) e o
efeito desfeito era visível a ele (`statuseffect.Listed`: a troca só chegou a ele por esse
efeito, §9); nunca `reaction_attached`, que o front casa com o envio pendente do mesmo personagem
(`status === "sending" && actorId`). A mesa não recebe nada (o `resolution_updated` do turno
aberto é do mestre).

Se a ação ou reação tinha corrente, `ownDeclaredChainLocked` recompõe a
declaração que o dono recebe na restauração, como na reconexão. O mestre
recebe a prévia atual depois de `action_queued` ou `reaction_restored`.
Para a reação, a sala monta essa prévia depois de `ResolveOpenTurn`.

**A regra do ctrl+Z.** O inverso de aplicar um status no turno aberto é o desfazer com
`restoreCancelledActions` (`undoInTurnAppliesLocked` + `giveBackLocked`, que chama
`RestoreCancelledByStatus` para as ações da fila e `RestoreSwappedReactions` para as reações
trocadas). Um futuro ctrl+Z deve chamar este caminho, nunca escrever a sua própria reversão: a
reversão revalida contra o estado de agora, sob `r.mu`, e recusa com motivo o que não cabe mais.
**O que o inverso cobre:** as gravações e eventos pendentes do efeito (nada dele é gravado), o
as restrições dele no turno, as ações da fila que ele cancelou (lugar, edições, velocidades de
antes; o registro de cancelada some), a sequência da finta que ele interrompeu
(`suspendedFeints`, `ResumeFeint`) e as reações não abertas que ele trocou (a mesma reação, as
âncoras de volta; a barra cobrada volta a ser coerente). **O que não cobre:** a janela de fusão do
relógio fechada pelo cancelamento (`clearClockMergeLocked`, inofensivo); o que foi recusado na
revalidação (fica como o status deixou: ação cancelada e gravada no fechamento, reação fora do
turno com a barra cobrada — a cobrança dela, aí, não volta); uma reação que já foi **aberta**
(o status nunca a tira); e nada depois do fechamento do turno.

**Horários reais.** O turno guarda a abertura (`Turn.GetOpenedAt`, relógio da sala, µs):
`turns.created_at` é ela; cada reação ganha `actions.opened_at` (NULL = nunca aberta). A regra de
"escondido" compara a revelação com esses instantes.

## Limitação: uma ficha viva em duas salas

Cada sala guarda os efeitos **na própria sessão** e grava o que mudou nela. Uma mesma ficha viva
em duas partidas ao mesmo tempo tem **duas memórias**: a última gravação ganha no banco, sem
merge. Não é tratado nesta fase.

## O que não está aqui

Testes automáticos de resistência ao entrar e de equilíbrio do Tato, o Inconsciente automático
(Vitalidade e Cura do §7 do spec), asfixia e Fadiga, "não usa habilidades" (Nen), a regra de escape por tipo (provisória, aguarda o redesenho do movimento),
revelar a um jogador só (a revelação é para todos), push de WS depois de revelar e desfazer depois do
fechamento do turno. A Guarda aberta sai no fim da batalha. Um efeito que zera numa cobrança
ou num tratamento também sai. O Preso pode sair por teste ou por soltura. Lista no contrato, §10.

## Preso pelo agarrão

`applyGrab` usa o resultado do turno após Vida, Morto e Atordoado. O alvo vivo
sem vínculo anterior recebe Preso por personagem quando `ApplyRestraint` vale
verdadeiro. A sessão retira da fila o que o status impede antes de selecionar
a próxima ação. `Restraints` e `RestraintDrops` chegam a `recordTurnCloseLocked`
nos três fechamentos. Efeitos e cancelamentos usam a transação do turno. A
incapacidade de quem segura preserva o aviso de soltura da fase 3.

### Remoção do vínculo

`settleAgainstTests` só remove o Preso por personagem se o efeito ainda tiver
o mesmo `HolderID` e o [teste de saída](skill-tests.md#disputa-para-sair-do-preso)
tiver passado. Para uma soltura, `happenOpenedAction` confere que o ator ainda
segura aquele Preso e dispensa a disputa. As duas rotas devolvem uma exclusão
em `ChainHappening.AgainstWrites`, com evento `removed` e o ID da ação.
O mestre pode remover o efeito pelo comando habitual, inclusive quando o
aviso aparece. A incapacidade de quem segura zera sua oposição e preserva
o efeito até a saída ou a soltura.

`stampStatusEventsLocked` fixa a percepção de quem segura ou controla em toda
mudança, inclusive manual, sem considerar a névoa. `HolderViewers` e
`ControllerViewers` distinguem lista vazia de ausência de registro. O id do
Escondido de cada referência decide qual revelação pode liberá-la. Para eventos
antigos sem prova, `statusEventFor` omite essa identidade de terceiros até o
mestre revelar o evento. A remoção independe do teste e sobrevive à perda do
turno. `historyCharacters` só cria cartões para referências de ficha presentes
na resposta já projetada, ignorando texto livre.

## Carga e Guarda aberta

`syncChainGuard` considera tanto uma quebra corporal da corrente quanto
`ChargeShortfall >= 10`. O vínculo `GuardEffectID` permite retirar só a
Guarda que a corrente criou se o mestre corrigir a falta e a última causa sair.
Uma edição de perícia pode mudar essa causa mesmo quando a corrente continua quebrada. O resultado
da Carga não pede Tenacidade nem aplica Lesionado.


### Escondido com Furtividade vigente

O efeito da ficha pode começar à mão. A primeira Furtividade substitui sua lista
manual, mantendo o id do efeito. Cada nova tentativa substitui a CD, os resultados
e os leitores atuais somente na partida dela. O mestre controla a visibilidade pela
[tentativa](../api/match-skill-tests.md#comandos-do-mestre). O ícone passa pela mesma
lista da peça. `status_event_viewers` conserva a audiência original.

Sem tentativa vigente, `PerceivedEffect` preserva a lista manual explícita.
Para ver o efeito, até o dono de PJ precisa constar nela. Com a tentativa vigente,
`PerceivedEffect` inclui o dono do PJ na lista efetiva. O mestre vê todos os NPCs
por função e fica fora da contagem de [`onlyYou`](../api/match-status-effects.md#exclusividade-de-um-efeito).
Com Escondido mantido, o sucesso na [surpresa](combat-engine.md#surpresa-por-golpe)
amplia a mesma lista por jogador. Não há evento de aplicação de status nem
mudança nos leitores antigos. `relayHiddenChange` confere a visão de novo ao
enfileirar uma peça. Uma fuga já pode ter mudado a névoa desde a comparação.

O desfazer de uma aplicação manual continua disponível. Já remover Escondido depois
da Furtividade no mesmo turno registra a saída e mantém o evento inicial. Assim
`undoInTurnAppliesLocked` preserva também a restrição de quem viu a ação abrir.
Uma revelação posterior pode abranger esses registros sem mostrar a percepção.
