# Relógio da história — desenho

Contrato do fio: [`../api/match-clock.md`](../api/match-clock.md). Regra de jogo:
[`../../game/tempo.md`](../../game/tempo.md). Por que foi decidido:
`docs/superpowers/specs/2026-11-08-story-clock-design.md` (e `.pt-br.md`).

## Onde o relógio vive

- **Domínio:** `internal/domain/match/entity/clock/` (`Clock`, `Snapshot`, `Pause`, `LimitReason`,
  `PauseReason`, `LongSkip`, `RoundEquivalents`, `FormatStory`/`ParseStory`). Puro: o tempo real
  entra como argumento (`real time.Time`), nada lê `time.Now`. O `Clock` guarda `storyAt` e, rodando,
  `runningSince`; o valor corrente é `storyAt + (real − runningSince)` em segundos inteiros.
- **Sessão:** `MatchSession` é a dona (`Clock()`, `ClockSnapshot`, `SceneCloseMinimum`,
  `PlanEndMatch`/`EndMatchAt`). `ChangeScene`, `SetRoundMode`, `OpenNextAction`/`PullAction` e o
  fechamento de round movem o relógio; todos validam **antes** de mutar (uma recusa não deixa rastro).
- **Casos de uso:** `application/match/clock_commands.go` (`ClockCommandsUC`: confere o mestre,
  delega; a única regra daqui é `ErrClockPlayInRace`), `combat_summary.go` (`BuildCombatSummary`,
  sem I/O) e `init_match_session.go` (`loadOrCreateClock`).
- **Sala:** `internal/app/game/clock.go`, `clock_charge.go` (prévia, devolução e tick),
  `clock_elapsed.go` (acerto do tempo real) e `end_match.go`. A sala segura `r.mu` para
  mudar a sessão e **grava fora dele**. `clockPersistMu` ordena retrato e escrita. Desde a fase 3 dos testes, PR 2, o `persistClock` segura a cadeia inteira,
  `clockPersistMu` → `persistMu` → `r.mu`, como o `end_match` (ver
  [Cadeia de trava](#cadeia-de-trava-e-latência)).
- **Gateway:** `internal/gateway/pg/clock/` (`match_clocks`, upsert de retrato). O fim da partida
  vive em `internal/gateway/pg/round/persist_match_end.go` (`PersistMatchEnd`, `ReadMatchEnd`) —
  **no pacote `round` de propósito, para evitar ciclo de import**: precisa do upsert do par
  cena/round (`ensureSceneAndRound`) e recebe tipos de `application/match`, que já importa
  `gateway/pg/match`.

## Tempo ingênuo

`TIMESTAMP`/`DATE` no banco, `time.Time` em UTC tratado como relógo de parede no Go, string
`"2006-01-02T15:04:05"` no fio. O parse recusa fração, `Z` e offset. O front nunca passa isso por
`Date` (gotcha nº 1; ver contrato §1).

## Transações

Regra da casa: **um comando do mestre, uma transação**, e nada que acontece dentro de um turno
aberto é gravado antes do fechamento dele.

- O relógio vai na transação do fechamento de turno/round (`TurnCloseData`, `PersistRoundClose`) e
  do `change_scene` (`CloseSceneAndRound` recebe o retrato do relógio).
- Os comandos de relógio têm a sua: `ClockRepo.Save` grava retrato + evento juntos (e, desde a fase
  3, PR 2, a cobrança dos status que o comando causou: ver
  [A cobrança dos status](#a-cobrança-dos-status-fase-3-dos-testes-pr-2)). O retrato é um upsert,
  então uma gravação que falha é curada pela próxima; o evento perdido fica no log.
- **Exceção à regra do turno aberto:** um comando de relógio com turno aberto grava a cobrança dele
  **na hora**, na transação do próprio comando, não no fechamento do turno (abaixo).
- `match_events` exige `scene_uuid`/`round_uuid`: o evento de relógio garante antes as linhas do
  par ativo (`ensureSceneAndRoundRows`); a pausa da troca de cena pertence ao par que estava
  rodando (`pendingClockEvent.pair`).
- **`change_map`** calcula a pausa e as alterações opcionais em cópias
  (`MatchSession.PlanMapChange`). O fechamento explícito usa o mesmo cálculo de
  `change_scene` (`planSceneChange`). Sem troca de cena, a sessão preserva o limite e o round.
  A sala grava o retrato e a chegada antes de chamar `ApplyMapChange`. A aplicação usa o
  horário já calculado e só descarta os modificadores de duelo se houve troca de cena. Desde a
  fase 3 dos testes (PR 2), a cobrança dos status do trecho vai na mesma transação
  (`MapChangeData.Charge`; ver [A cobrança dos status](#a-cobrança-dos-status-fase-3-dos-testes-pr-2)).
- **`end_match`** (`PersistMatchEnd`, uma transação): campos de fim da partida
  (`game_end_at`, `story_end_at`, `brief_final_description`; recusa partida já encerrada), fins de
  round ainda não gravados + cena/round ativos fechados, relógio parado no instante final,
  `clockRealTime` da pausa, as barras de HP ainda não gravadas (`MatchEndData.StatusBars`: o fim é a última escrita da partida), `campaigns.story_current_at` e `story_current_at` das fichas
  participantes (ambos com `GREATEST`, nunca regridem). A sala **grava antes de aplicar** o fim na
  sessão. `PlanEndMatch` calcula sem mutar e `EndMatchAt` aplica no mesmo instante real.
  A sala então envia `match_ended` e fecha toda conexão com 4002 (`"match ended"`).
  Uma partida encerrada recusa qualquer conexão nova (`ReadMatchEnd` no handler,
  antes de criar sala). Se a gravação falha, a partida continua e vale a
  [pausa pela saída do mestre](#mestre-sai), se houve.

## Fusão de ajustes

`adjust_clock`/`set_clock` guardam em `Room.lastAdjust` a marca do último `clockAdjusted`
gravado (uuid do evento, instante real, `from` da sequência, soma dos deltas). Um ajuste até
`clockMergeWindow` (10 s) depois do anterior atualiza o **payload** da mesma linha de
`match_events` (`ClockEvent.MergeInto`) em vez de inserir; `deltaSeconds` soma os deltas **pedidos**
(o tempo real entre os cliques não entra). Qualquer outro evento de relógio, turno, cena, regime,
master action registrada (`recordMasterAction`) ou cancelamento (`holdCancelledActionsLocked`)
chama `clearClockMergeLocked`, que também incrementa `mergeGen`: um ajuste cuja gravação terminou
depois de um fechamento não reabre a janela. Gravação que falhou também zera a marca (não se funde
em linha inexistente).

## Checkpoint e reinício

Com o relógio rodando, o `Run` da sala tem um ticker (`defaultClockCheckpointEvery` = 60 s) que
chama `checkpointClock` — gravação assíncrona, sem evento nem mensagem. Se o servidor cai, a sala
que renasce (`loadOrCreateClock`) encontra `running_since` no banco e **pausa em `running_since`**
(o instante do checkpoint, cujo `story_at` já é o valor naquele momento) com motivo `restart`;
perde no máximo um intervalo, nunca soma o tempo parado.

A sala coleta o retrato e a geração (`clockWriteGen`) na goroutine de `Run`.
Outra goroutine chama `writeClockCheckpoint`. Se a geração mudou enquanto
esperava `clockPersistMu`, a sala descarta o retrato. A chamada a
`clockSnapshotForWriteLocked` avança a geração ao preparar os dados, inclusive
para `PersistTurnClose`, `PersistRoundClose` e `CloseSceneAndRound`.
Para um fechamento que não toma `clockPersistMu`, ainda existe uma janela
entre a comparação e o fim do `Save`.

No encerramento da partida, `matchEndDataLocked` avança a geração **antes** de
`PersistMatchEnd`. Um checkpoint coletado durante a transação já tem essa mesma
geração e pode trazer o relógio rodando. Depois de obter `clockPersistMu` e
`persistMu`, a sala confere sob `r.mu` se o fim foi confirmado (`endedMsg`)
ou aplicado à sessão (`IsEnded`). Em qualquer dos casos descarta o retrato,
preservando o horário final e a pausa. Se a gravação do fim falhar, um
checkpoint ainda atual pode ser gravado normalmente.

**Primeira cena.** Ela nasce antes de o relógio ter horário; `MatchSession.StampSceneStartIfUnset`
carimba o `story_started_at` da cena ativa quando o relógio fica definido — na criação da sessão
(`InitMatchSessionUC`, cena nova ou reidratada sem início) e no `set_clock_start`, cujo
`clockStarted` garante o par (o upsert com `COALESCE` preenche a linha).

## Mestre sai

`unregister` → se a conexão removida é a do mestre → `pauseClockMasterLeft` (pausa imediata, grava
`clockRealTime`, manda `clock_changed` direto às conexões que restam, sem passar pelo canal
`broadcast` que o próprio `Run` drena). `removeClient` devolve `false` para uma conexão
**substituída** pela mesma conta, que portanto não pausa nada.

Se a conexão nova também sair durante a gravação do fim, a sessão pausa o tempo real
na saída. Quem volta já vê o relógio parado. `Run` guarda o instante da saída em
`pauseOnEndFailure` para continuar atendendo conexões enquanto `end_match` detém as
travas de gravação.

- Em caso de sucesso, a transação já gravou a pausa `end`. A sala restaura o relógio
  usado no plano antes de chamar `EndMatchAt`. Assim a saída posterior não aumenta
  o mínimo exigido para o encerramento já gravado.
- Em caso de falha, `end_match` retoma o relógio do plano e cobra até a saída.
  A espera pela resposta do banco fica de fora. Depois de liberar `persistMu` e
  `clockPersistMu`, ainda sob a trava dos comandos do mestre, grava e anuncia
  a pausa `masterLeft` ou a pausa antes da morte, se for o caso. Se ninguém
  voltou, a sala só fecha depois dessa tentativa de gravação.

## Duas pistas e o `seq`

A difusão por `broadcastInOrder` e a entrega direta, usada na pausa antes da morte, não têm
ordem entre si. Tanto `clockChangedData` quanto `announceDyingPause` incrementam `clockSeq` e
tiram o retrato na **mesma** seção crítica. Assim o `seq` ordena os retratos. O contador
parte de `time.Now().UnixMicro()` ao nascer a sala, para nunca recuar entre salas da mesma partida
(abaixo de 2^53, exato em JS).

## Hiato e conversão

`rounds.counted` (abriu turno no disputado) e `rounds.drained` (fechou com a fila vazia) são fatos;
quem decide o hiato é `BuildCombatSummary`, olhando o round seguinte com turno. A conversão para
status é `clock.RoundEquivalents(from, to)` (= segundos); a cobrança em si está abaixo.

## A cobrança dos status (fase 3 dos testes, PR 2)

Contrato: [`../api/match-clock.md`](../api/match-clock.md#mudanças-da-fase-3-pr-2). Regra de jogo:
[`../../game/tempo.md`](../../game/tempo.md#os-status-e-o-relógio). O motor (a conta por segundo, o
livro de cobranças, a devolução) está em [`status-effects.md`](status-effects.md#fase-3-dos-testes-pr-2-o-que-roda-sozinho);
aqui, o que é do relógio. Plano: `docs/superpowers/plans/2026-12-19-skill-tests-phase-3-pr2.md` (E1–E8).

### A marca "cobrado até"

`Clock.ChargedThrough()` (domínio `clock`): o último segundo da história já cobrado. Mora **no retrato
do relógio** (`Snapshot.ChargedThrough`, coluna `match_clocks.charged_through`), então toda gravação do
relógio a leva. Nasce no instante inicial (`Start`); um retrato antigo sem ela reidrata com o
`StoryAt`. `MarkCharged` só avança e `RewindCharged` só recua (os dois truncam ao segundo, no-op sem
horário). A marca **não é limitada** pelo `Now` nem pelo limite: quem decide é o motor. Cada segundo
depois dela é um round de status; o trecho cobrado é `(From, To]`.

### Os caminhos

| Caminho | Onde | Cobra |
|---|---|---|
| round disputado contado que fecha | `MatchSession.CloseRoundWithCharge` (via `CloseRoundUC`) | o segundo do round, `cause: round`; sem prévia |
| `adjust_clock` / `set_clock` para a frente | `handleClockMove` (`clock_charge.go`) | o salto, `cause: clock`; prévia se alguém perde Vida ou morre de frio |
| `change_scene` | `sceneChargeLocked` + `IChangeScene.Simulate`/`Execute` (`SimulateSceneChange`/`ChangeSceneWithCharge`) | **uma** cobrança `clock` com o segundo do round contado **e** o salto até `storyAt`, ligada ao round que fecha |
| `change_map` | `mapChargeLocked` (`change_map.go`) + `SimulateMapChange`/`PlanMapChangeWithCharge` | **uma** cobrança `clock` até a hora em que a troca deixa o relógio (com cena nova, o segundo do round contado e o `storyAt`; sem, o `storyAt`), ligada ao round ativo antes da troca; prévia se alguém perde Vida ou morre de frio; nunca recua |
| tempo real | `chargeElapsedLocked` pelo tick (`RealTimeChargeEvery`, 1 s) ou pelo comando | até o agora, `cause: realTime`, parando antes da morte |
| `end_match` | — | **nada**: o salto final não cobra |

O `ChangeScene` e o `CloseRound` sem cobrança não têm mais chamador de produção.

**O plano antes da cobrança (troca de cena e de mapa).** As duas trocas são um plano sem mutação
(`planSceneChange`/`PlanMapChange` → `MapChangePlan`, com o retrato do relógio) mais `ApplyMapChange`,
que troca o relógio da sessão por esse retrato. A cobrança entra entre os dois (`applyPlanCharge`): o
plano vem **antes** dela — valida tudo antes de mutar, e o round antigo lê `drained` antes de uma morte
da cobrança esvaziar a fila — e a marca que ela sobe é copiada para o retrato do plano; sem isso, o
`ApplyMapChange` a recuaria e o trecho seria cobrado de novo. `checkPlanCharge` confere que a cobrança é a
do destino do plano (`To` = a hora em que a troca deixa o relógio). O `ApplyMapChange` sobe a versão dos
status: uma prévia feita antes de uma troca de mapa fica velha (`clock_preview_stale`).

**Troca de mapa: gravar antes de aplicar.** O `change_map` grava antes de mexer na sessão (a troca não
acontece se a gravação falha), mas a cobrança precisa ser aplicada para ser gravada. Por isso
`PlanMapChangeWithCharge` muta a sessão (só a cobrança) já decidido a gravar, e a cobrança entra nas
pendências da sala (`recordChargeLocked`) e vai inteira na transação da troca
(`pendingClockChargeWritesLocked` → `MapChangeData.Charge` → `pgclock.WriteChargeTx`, antes do
`UpsertTx` do relógio; as linhas da cena e do round, e os fins pendentes, são garantidas antes na mesma
transação, então a cobrança sempre pode ir). Se a gravação falha, a troca não acontece, mas a cobrança
fica aplicada e pendente (anunciada à mesa; o próximo gravador a leva), como a de um comando de relógio
cujo `Save` falha. O tick do tempo real segura `transitionMu` (leitura) e espera a troca: um segundo
cobrado entre o plano e o `ApplyMapChange` subiria a marca da sessão por baixo do retrato, que a
recuaria.

**Recusas primeiro.** `ClockCommandsUC.PlanAdjust`/`PlanSet` (`clock.PlanMove`) validam como o
`Set`/`Adjust` sem mover; as recusas de antes (`clock_below_limit`, `clock_long_skip_unconfirmed`)
vêm antes da prévia ou da pergunta. Um `confirmPreview` que não é a prévia de agora é
`invalid_payload` antes de tudo.

### A prévia do salto

Sem `confirmPreview`, o avanço chama `SimulateCharge(to, clock, false)`. Com `ChargePlan.NeedsPreview()`
(perda de Vida ou morte pelo frio), a sala guarda o plano (`clockPreview`, um por vez: o novo troca
o anterior; o `previewId` é um uuid próprio, não o da cobrança), manda `clock_jump_preview` só ao
mestre e **não move** o relógio. Sem esses dois gatilhos, aplica na hora. A confirmação válida
aplica o plano guardado com os mesmos dados. Outro comando, outro destino (inclusive outro
`map:<mapUuid>`) ou `ErrChargePlanStale` gera `clock_preview_stale`. A recusa mantém o id.
Pedir uma prévia nova troca o id e rola de novo.

**A origem do salto e a marca.** `previewLocked` chama `ChargePlan.HoldAt` com a hora da história
no instante da pausa. `ChargePlan.From` continua sendo a marca de cobrança que aparece em `from`.
Se o relógio recua de 00:00:10 para 00:00:05 sem devolver Vida, a prévia anterior vence.
Uma nova prévia para 00:00:20 parte de 00:00:05 e cobra apenas os dez segundos além da marca.
A sala chama `Invalidate` após um ajuste bem-sucedido para que voltar a 00:00:10 não restaure
a prévia antiga. Se um avanço virou recuo, `handleClockMove`
recusa a confirmação antes de chamar `rewindLocked`, inclusive com `refundHp`.

**Tempo real.** A prévia ou pergunta pausa o relógio com `awaitingMaster`. Se o mestre der play,
`planStale` compara a hora da história com a origem guardada antes de aplicar a cobrança. Essa
conferência vale entre ticks, quando ainda podem coincidir a marca e a versão dos status.
O tempo real passado com o relógio parado não altera a origem.

A [pausa antes da morte](#tempo-real-e-a-pausa-antes-da-morte) pode devolver o relógio à hora
da prévia se o próximo segundo for fatal. A marca e a versão dos status podem continuar iguais.
Por isso, `chargeElapsedLocked` chama `Invalidate` na pausa, mesmo sem tentativa de confirmação
entre o play e o tick. O id continua conhecido e o mestre precisa pedir outra prévia.

Na troca de cena, `SimulateSceneChange` lê o `now` da sessão e a pausa usa o instante do acerto da sala.
Se o segundo virar entre as leituras ou durante a confirmação, o mestre pode receber
`clock_preview_stale` e pedir de novo.

### O recuo e a devolução

`RefundPreview(to)` vazio → só move. Com Vida a devolver e `refundHp` ausente → `clock_rewind_question`
só ao mestre, sem mover. `true` → `Refund(to, now)` e move; `false` → só move (a marca fica, e
`SimulateCharge` até um ponto ≤ marca devolve nil: nunca cobra duas vezes). Um `refundHp` presente é a
resposta, sem pergunta. A sala (`recordRefundLocked`) carimba a saída do Morto (evento `removed`, sem
turno), marca as fichas e põe no pendente da cobrança as linhas devolvidas (`Refunded`/`RefundedAt`; o
`RefundedAt` das pendências é o da primeira devolução não gravada) e a linha nova da parte que fica.
Anúncio: `character_hp_changed` positivo e `status_effects_updated`. O desenho da devolução que
atravessa o `to`: [`status-effects.md`](status-effects.md#a-devolução).

### Tempo real e a pausa antes da morte

Com o relógio rodando, o tick e os comandos usam `chargeElapsedLocked` sob
`r.mu`. A sala chama `SimulateCharge(agora, realTime, stopBeforeDeath=true)` e
`ApplyCharge` antes de pausar ou mudar os efeitos. O plano vazio também avança
a marca. Quem chegar depois só cobra os segundos inteiros além dela.

Se o tick passar em +0,6 s e o mestre aplicar Sangrando 10 em +1,1 s, a sala
fecha 01 ainda sem o efeito. O tick de +1,6 s não desconta Vida. Em 02, a
ficha perde 1. Se já sangrava e o mestre tirou o efeito em +1,1 s, perde 1
em 01 e nada em 02. Ao editar a intensidade, o valor anterior vale até 01.

- A pausa manual, a saída do mestre e a entrada no Disputado usam o mesmo
  instante para acertar e parar. A pausa grava a cobrança junto com o relógio.
- Em um salto, recuo ou troca de cena ou mapa, o tempo real vencido já conta
  quando a sala calcula a prévia ou a devolução. Abandonar a decisão deixa
  esse trecho cobrado. O salto confirmado cobra só o restante.
- Aplicação, edição, remoção, entrada de NPC com efeitos, consequência de
  lote e tratamento em corrente também passam pelo acerto. Com o relógio
  parado, vale a cobrança já prevista para o comando ou para o fim do round.
- Para status, lotes e acréscimo de teste contra um efeito, se houver segundos
  vencidos, `chargeBeforeChangeLocked` confere o pedido antes do acerto.
  Um lote inexistente, por exemplo, devolve o erro ao remetente e deixa o
  segundo para o próximo tick. O caso de uso ainda lê o estado após a
  cobrança, que pode encerrar um efeito ou alterar a corrente.
- Um turno encerrado ainda tem `CurrentTurnID`. A sala confere
  `HasOpenTurn` antes de cobrar pelo fechamento. Sem turno aberto nem ação
  na fila, `open_next_action` no Livre também deixa o segundo para o tick.
  Para abrir uma reação com corrente, a sala usa `ValidateOpenReaction`.
  O ID da ação principal do turno não identifica uma reação.
- Se o acerto chegar à pausa antes da morte, o ajuste usa a hora parada como
  origem. O mestre ainda recebe a prévia para avançar ou a pergunta para
  devolver Vida, se couber. O salto final de `end_match` continua sem cobrança.

O tick roda numa goroutine com guarda atômica e volta na hora enquanto
`Room.ending` (sob `r.mu`, posto pelo `end_match` antes de soltar
`r.mu` para gravar, limpo se a gravação falha) estiver ligado; o `handleClockMove` responde
`match_already_ended` no mesmo caso. Se o `end_match` toma a vez entre a cobrança de um tick e o
anúncio dela, o tick decide **depois do desfecho do fim**: ele segura `clockPersistMu` (que o
`end_match` segura do "encerrando" até o `match_ended` ou a falha) para conferir `endingOrEnded` e
mandar os avisos. Se o fim foi gravado, a cobrança foi com ele e o tick não anuncia nada.
Se falhou, o tick anuncia a Vida e, se ainda vigente, a pausa. Um `persistClock` que esperou o
`end_match` nas travas não grava o relógio de uma partida encerrada.

Com `StoppedBeforeDeath`: `Clock.PauseAt(dying, segundo anterior)` (pausa no segundo pedido mesmo se o
tick chegou atrasado; nunca adianta, nunca desce do limite), `dyingWarning{ids: plan.Dying(), at}`,
`clock_changed` com o motivo projetado (`dying` ao mestre, `awaitingMaster` aos jogadores; um retrato
e um `seq` só, na pista direta), `dying_warning` só ao mestre e `match_full_state.dyingWarning`
enquanto o aviso dura. O `play_clock` seguinte transforma o aviso em `deathAllowedAt`.
O tick ou comando que alcançar aquele segundo cobra sem parar e a morte entra.
Se já houver outros segundos vencidos, a proteção volta a valer para eles.
Por exemplo, se duas fichas morreriam em 30 e 31, o primeiro aviso para o
relógio em 29. Depois do ▶, mesmo que o próximo tick já alcance 31, só a
primeira ficha morre. A sala pausa em 30 e avisa o mestre sobre a segunda.
Ajuste, set e trocas de cena ou mapa limpam os dois.

Cada pausa cria um novo `dyingWarning`. O tick e os comandos guardam em `elapsedCharge`
a referência ao aviso daquela pausa. Em `announceDyingPause`, a sala compara essa referência
com a vigente sob `r.mu` e mantém a trava até enfileirar as mensagens diretas, sem esperar
pela escrita no socket. Se o mestre já retomou o relógio, o aviso antigo perde a vez antes
de consumir um `seq`. Isso vale mesmo se a mesa já parou de novo pela mesma ficha no mesmo
segundo. As consequências da cobrança saem antes dessa conferência.

O evento `clockRealTime` grava
`reason: dying`. O histórico o corta para `awaitingMaster` ao jogador.
`announce_dying` (`handleAnnounceDying`) manda `character_dying` a cada jogador que vê o personagem
(`seesCharacterLocked`), não grava nada.

**A morte imprevisível (aceita).** A morte pelo **último desconto** do Sangrando depois da Cura daquele
segundo depende do dado do próprio segundo: o motor só a vê rolando. Ela entra **na hora**, mesmo no
tempo real, sem a pausa. É rara (o Inconsciente que sangra, com a reserva de 5 a 9, zerando a
intensidade com a própria Cura e ficando abaixo do mínimo com o −1).

**A sobra (L10).** A sala só passa `ChargeClock`/`ChargeRealTime` ao motor nesses caminhos; a sobra
fica só com o `round`.

### Gravação

- **Salto, recuo, troca de cena e troca de mapa:** a cobrança grava na transação do próprio comando,
  **antes** das mensagens (`persistClock` → `ClockRepo.Save(..., RoundCloseWrites)`; na troca de cena,
  `closeSceneWithCharge` → `CloseSceneAndRound(..., w)`, sob `persistMu`, depois do par fechado e
  antes do relógio; na troca de mapa, `PersistMapChange` com `MapChangeData.Charge`, depois das linhas
  de cena e round e antes do relógio). `pgclock.WriteChargeTx` usa
  `pgskilltest.Repository.Write` dentro da transação do comando. Grava os efeitos,
  as barras, os [lotes pendentes](skill-tests.md#gravação) e o livro com as
  devoluções, os testes automáticos e as canceladas. Depois, a sala anuncia a
  cobrança (`announceCharge`) e o `clock_changed`.
- **Recuo com devolução pendente.** Se o `Save` falhar e o próximo comando
  mudar um status, uma barra ou um lote fora de turno, `flushSkillTestsLocked` confere
  `unwrittenAutomatic.Refunded` ao copiar as pendências. Com devolução, usa
  `ClockRepo.Save` com o retrato do mesmo instante e sem recriar o evento perdido.
  Sem devolução, a escrita de lote continua usando `GREATEST` para só subir a marca.
  Se faltar o gravador do relógio ou se a marca já incluir a cobrança de um
  round que ainda está em `turnWrites.chargeAuto`, a unidade inteira aguarda
  o próximo gravador capaz de levá-la, inclusive o próprio fechamento.
- **Exemplo de recarga.** Em `TestLiveRewindRecovery`, Sangrando 10 reduz a
  Vida de 53 para 43 em dez segundos. Ao voltar ao segundo 5 com devolução,
  a primeira recuperação grava o relógio e a marca em 5, Vida 48 e uma única
  cobrança ativa dos segundos 1 a 5. Avançar até 10 depois de reabrir a sala
  cobra os segundos 6 a 10 e deixa a Vida em 43. Sem devolução, a marca
  permanece em 10 e a Vida em 43 durante todo o retorno.
- **Com turno aberto (decisão deliberada).** O comando de relógio grava a cobrança **na hora**, não no
  fechamento do turno — uma exceção à regra "nada antes do fechamento". Por quê: a marca mora no
  retrato do relógio, que o comando grava; separar marca e livro seria pior. O comando leva **tudo o
  que está pendente como unidade** (a cobrança, os lotes, os efeitos, o livro e as fichas
  de uma gravação que falhou) **menos o que é só do turno** (`pendingClockChargeWritesLocked`): as fichas cujo HP
  pendente é de dentro do turno (`turnSheets`, marcadas por `markTurnSheetsUnwrittenLocked`: a remoção
  do Morto no turno, o dano de uma corrente no fechamento) ficam para o fechamento, e os efeitos e
  eventos do turno moram no `turnWrites`, assim como os lotes do turno.
  Se o fechamento de A falhar, a próxima cobrança em outra ficha leva
  as barras copiadas para A, mesmo que B já tenha mudado a Vida. Os eventos da
  cobrança e da devolução **não levam `TurnID`** (`statusInstant.noTurn`: só round e `TickID`): a
  cobrança não é do turno, e o turno pode nunca virar linha. `unwrittenStatusEffects` vai inteiro (a
  ordem de prefixo pede).
- **Pendência anterior ao turno.** `markSheetsUnwrittenLocked` guarda uma
  cópia das barras. Se o turno mudar a mesma ficha, `pendingSheet.prior`
  conserva a marca anterior. Ao cobrar outra ficha, o relógio recupera
  essa cópia e deixa a mudança do turno para o fechamento. Ver o
  [exemplo com Stamina e tratamento](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos).
- **Mesma ficha, cobrança e Vida do turno (aceito).** Se uma ficha leva uma cobrança do relógio e uma
  mudança de Vida dentro do turno aberto, o `Save` do relógio grava a barra **atual** dela, com a Vida
  do turno junto: a barra é um retrato da ficha e não se separa. Raro; a Vida do turno é gravada antes.
  Se o fechamento anterior ainda espera para gravar, ele
  [respeita a cobrança mais recente](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos).
  Depois que esse fechamento quita uma pendência antiga da ficha, a Vida
  perdida no novo turno espera o fechamento dele, salvo nova cobrança na
  mesma ficha. Isso vale para o tratamento e para a rolagem do jogador.
- **Tempo real, a cadência.** Um segundo em que algo aconteceu (Vida, efeito, teste, morte) grava **na
  hora**, pelo `persistClock`, relógio e cobrança numa transação; a pausa `dying` grava o
  `clockRealTime` dela junto. A marca **sozinha** (segundos sem nada) vai com o checkpoint de 60 s: um
  reinício perde no máximo segundos em que nada foi cobrado, e nenhuma linha do livro. Um checkpoint
  com cobrança pendente (uma gravação que falhou) passa pelo `persistClock` e a leva junto.
- **A marca nunca vai à frente do livro.** Em `persistClock`, a sala decide se há cobrança
  pendente (`!unwrittenAutomatic.Empty()`) e copia o relógio e a cobrança sob a mesma
  leitura de `r.mu`. Se um segundo de Sangrando 10 já foi cobrado quando o
  `play_clock` tira a cópia, o primeiro `Save` leva a marca nova, o desconto de 1 de
  Vida e o lançamento juntos. Se o tick cobra depois da cópia, o comando grava a
  marca anterior e o tick grava o desconto com a nova. A pausa pela saída do
  mestre segue a mesma regra. Efeitos soltos sem cobrança seguem com o `flushStatusEffects`.
- **Espera pelas linhas do round.** As ações canceladas pela cobrança referenciam o
  round. A sala prepara as linhas com `chargeRoundRowsReady` fora de `r.mu` e confere
  de novo na hora da cópia (`chargeNeedsRoundRowsLocked`). Se a escrita falhou ou
  o round virou e ainda faltam linhas, o relógio e a cobrança ficam juntos para
  a próxima gravação. O evento daquele comando se perde, como numa falha do `Save`.
  Ao recuperar fins de round pendentes, `ensureSceneAndRoundRows` grava sem relógio
  se houver cobrança pendente. Com um fim anterior pendente, `closeSceneWithCharge`
  também grava sem relógio (`clk=nil`) e deixa a cobrança para o próximo gravador.
- A prévia **não** é gravada: um reinício a perde.

### Cadeia de trava e latência

`persistClock`, `flushSkillTests` e `flushStatusEffects` seguem a ordem
`clockPersistMu` → `persistMu` → `r.mu`, a mesma do `end_match` e do `change_map`.
A sala solta `r.mu` antes de gravar. A troca de mapa, o [início da partida e sua retomada](../websocket.md#máquina-de-estados)
tomam antes `transitionMu` para escrita. Os outros comandos de jogo e o tick do tempo real tomam
`transitionMu` para leitura. `closeSceneWithCharge` segura `persistMu` →
`r.mu`. A prévia do `change_map` sai depois de soltar `clockPersistMu`/`persistMu`
(`deliverClockOutcome` grava a pausa do tempo real pelo `persistClock`, que as toma de novo). Não há deadlock: nada que segura `persistMu` toma
`clockPersistMu`, e nenhum chamador de `persistClock`/`announceClockPause` segura `persistMu`.

**M-2 (latência, aceita).** `finishClockMove` e `pauseClockMasterLeft` (pelo `persistClock`) agora
esperam o `persistMu` atrás de um fechamento de turno, de um flush de status ou de um save de
tabuleiro em andamento: o `clock_changed` de um comando de relógio ou da pausa do mestre que saiu pode
chegar **uma gravação de banco depois**.

### Reinício

O livro em memória renasce com a sala: `InitMatchSessionUC.WithStatusTicks` + `adoptCharges`
(`ListAfter(limite do relógio)` → `LoadCharges`; antes do limite o relógio não volta, então nada a
devolver ali). Uma falha só vai ao log. A prévia e o aviso de morte se perdem (o relógio volta parado).
