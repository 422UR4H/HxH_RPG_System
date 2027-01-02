# Testes de perícia — desenho

Contrato do fio: [`../api/match-skill-tests.md`](../api/match-skill-tests.md). Histórico REST:
[`../api/match-history.md`](../api/match-history.md#testes-de-perícia-no-histórico--kind-skilltestbatch-e-turnsskilltestbatches).
Regras para quem joga: [`../../game/testes.md`](../../game/testes.md). Spec de produto:
`docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` (§3, §4 e §16); plano:
`docs/superpowers/plans/2026-12-08-skill-tests-phase-1.md`. A **fase 2** (a corrente, o Walk, a finta
e o histórico) tem a seção [Fase 2](#fase-2--a-corrente-t1t15) e o plano
`docs/superpowers/plans/2026-12-10-skill-tests-phase-2.md` (spec §5 e §17). A **fase 3, PR 2** (os testes
automáticos, o atordoamento depois do dano e a corrente contra um status) tem a seção
[Fase 3, PR 2](#fase-3-pr-2--testes-automáticos-atordoamento-e-a-corrente-contra-um-status).

(Texto da fase 1; a fase 2 entregou a corrente, e a seção própria diz como.) A fase 1 entrega **a base do teste**: o mestre pede um lote, cada jogador rola o seu, o mestre decide a
troca de perícia e conclui; a falha aplica status e dano. **Não** entrega a corrente (fase 2), os
testes automáticos e as saídas dos status (fase 3), agarrar/golpe carregado/dano que volta (fase 4) nem a
percepção por jogador (fase 5). O que esta página decide é **o que as fases seguintes herdam**.

## Mapa de pacotes

| Peça | Onde |
|---|---|
| Domínio puro: `Check`, `Batch`, assunto, modos, CD, falha, `ViewFor`, tabela do "Público" | `internal/domain/skilltest/` |
| Sessão: guarda os lotes, rola os dados, deriva o total, aplica o dano da falha | `internal/domain/match/matchsession/skill_tests.go` (+ `error.go`) |
| Caso de uso (sem I/O): pedir, rolar, decidir a troca, concluir; aplica a consequência | `internal/application/match/skill_tests.go` (`SkillTestsUC`, `SkillTestChange`) |
| Carga ao nascer a sessão | `internal/application/match/init_match_session.go` (`WithSkillTests`) |
| Sala: comandos, leitores, projeção, gravação | `internal/app/game/skill_tests.go`, `room.go`, `turn_writes.go`, `end_match.go` |
| Fio (sala **e** histórico) | `internal/app/wire/skilltestwire/` (a sala usa aliases em `message.go`) |
| Gateway | `internal/gateway/pg/skilltest/` (lotes, testes, leitores), `internal/gateway/pg/userpref/` (a preferência); migration `20261208000000_skill_tests.sql` |
| Histórico | `internal/application/match/get_match_history.go` (`ISkillTestLister`), `internal/app/api/match/get_match_history.go` |

## O fluxo

```text
request_skill_test (mestre)
  r.mu.Lock → SkillTestsUC.Request → session.RequestSkillTests
     valida tudo → rola CD e dano de dados → cria Batch + 1 Check por personagem
     resolve na hora: NPC (sistema rola), lote passivo, falha automática
     grantSkillTestViewersLocked: fixa quem lê cada Check (D3)
  settle: aplica a consequência dos Checks resolvidos (status, dano, morte)
  settleStatusChangeLocked + holdSkillTestWriteLocked (regra da casa de gravação)
  r.mu.Unlock → flushSkillTests → skill_test_batch_updated → announceStatusChange

roll_skill_test (dono)      → Session.RollSkillTest → resolve, ou swapRequested (os dados caem, sem total)
decide_skill_test_swap      → Session.DecideSkillTestSwap → resolve com os MESMOS dados
conclude_skill_test_batch   → Session.ConcludeSkillTestBatch → rola por quem falta, ou notRolled
```

Os quatro passam por `runSkillTestChange` (`skill_tests.go` da sala). Antes da
consequência, a sala [acerta o tempo real](clock.md#tempo-real-e-a-pausa-antes-da-morte)
com os efeitos anteriores. Quando há tempo a cobrar, a sala confere o
pedido antes desse acerto, pelas mesmas verificações da aplicação e da sessão.
`ValidateSkillTestRequest` confere os efeitos da falha, a CD e os alvos do lote.
`PendingSkillTest` confere a rolagem e o dono, `PendingSkillTestSwap` exige uma
troca pendente e `OpenSkillTestBatch` localiza o lote a concluir. Nenhuma
dessas verificações consome dados da sessão.

A sala grava o acerto antes dos envios e separa a gravação do anúncio.
Após `skill_test_batch_updated`, a primeira cobrança anuncia também as
consequências da falha. A projeção já lê a ficha com todos os efeitos.
Assim, o dano da falha precede a lista atualizada e os testes automáticos
de recuperação vêm depois dela, mesmo quando a reserva de Sangrando mudou
na mesma ficha. Ver a [ordem das mensagens](../api/match-skill-tests.md#11-ordem-das-mensagens).

A sessão usa `r.mu` da sala. A gravação e o envio ocorrem fora dela.
`flushSkillTests` e `persistClock` seguem a
[ordem de travas do relógio](clock.md#cadeia-de-trava-e-latência).

## Decisões (D1–D11)

### D1 — O teste é uma entidade; o lote é só o primeiro contêiner

`skilltest.Check` é o teste de **um personagem**, com `Origin` (`OriginRequest` agora). O `Batch` agrupa
os `Check`s de um pedido do mestre e carrega o que é **do lote** (modo de mostrar, "Público", "Passivo",
a perícia).

**Por quê:** o spec (§5) manda a corrente depender só de "uma lista ordenada de testes", e não de existirem
duas barras de speed. **Para as fases seguintes:** a corrente (fase 2) é uma lista ordenada de `Check`s de
origem `OriginAction`/`OriginReaction`; a **margem** que passa ao teste seguinte é mais uma parcela do
modificador no `Derive` (que já soma viés de sistema, do mestre, do ledger e de status), e o **patamar
do 10** é `Margin() <= -10`. Nada disso exige mudar o `Check`. Os testes que o sistema rola sozinho (fase
3, spec §10) são `Check`s com `Producer = system` e `OriginAutomatic`.

### D2 — Quem produz o número é trocável (spec §3.4)

Os dados ficam **no `Check`** (`Attempts`, `action.RollAttempts`), qualquer que seja a fonte, e
`Producer` (`system`, `player`) registra quem os produziu. **Por quê:** o dono quer, no futuro, dado
físico/digitado e "o jogador rola também os testes que o sistema rola", **com a partida rolando**. **Para
as fases seguintes:** o dado digitado é outro valor de `Producer` que preenche `Attempts` **sem passar
pelo `RollSource`**; o `Derive` não muda. Vale também a regra herdada: **rolou uma vez, nunca de novo**
(`RollAttempts`, `TopUp`) — nenhum caminho re-sorteia dados de um teste que já caiu (a troca de
perícia lê os mesmos dados; o clique duplo é recusado).

### D3 — Visibilidade por jogador numa tabela de relacionamento (spec §12)

```sql
skill_test_viewers (test_uuid, player_uuid, match_uuid, granted_at)
  PK (test_uuid, player_uuid)   índice (match_uuid, player_uuid)
```

`granted_at` é o **"quem vê daqui para frente"** do spec §11. **Por quê:** o dono previu que a
visibilidade por jogador "tende a crescer muito"; uma lista dentro da linha não é consultável por jogador, não tem chave estrangeira nem índice. A tabela
**não amarra quem vê ao instante do pedido**: uma linha pode ser concedida depois, com o próprio
`granted_at`.

Nesta fase as linhas **nascem no pedido** (`grantSkillTestViewersLocked`): secreto → nenhuma;
"Público" desligado → o dono do personagem (PJ); ligado → o dono e cada jogador que **enxerga o
personagem naquele instante** (`seesCharacterLocked`: névoa + Escondido). O mestre nunca é linha. Os leitores são tomados **depois da consequência do próprio pedido** (a falha dos testes que o sistema resolveu ali já valeu): se ela põe um Escondido, a visão já é a de depois.

**Para as fases seguintes:**

- **Finta (fase 2, spec §16):** o alvo só vê a finta de um ataque se **passa** no teste contra ela. É uma
  linha concedida **depois** do resultado, com o próprio `granted_at` — e é por isso que a tabela não
  fixa o instante do pedido.
- A fase 5 usa tabelas próprias para os leitores das ações, dos eventos, dos efeitos ativos e
  das disputas. Veja [Histórico de status](status-effects.md#histórico-eventos-listas-revelações-e-âncoras).
  `skill_test_viewers` continua específico de testes e mantém a audiência da finta.
- **Fica de fora:** revelar a todos (e compactar as linhas depois de revelado) não existe para testes.

> **Fechada na fase 2 (T13).** O histórico lê `granted_at`: `skilltest.SeesInHistory` é a regra única,
> de lotes **e** de correntes. Um leitor conta só se `granted_at <= resolvedAt` do teste. O leitor da
> finta, que ganha a linha depois do resultado, só vê do instante dele em diante.

### D4 — O lote vive na sessão e grava como retrato

Cada mudança gera o **retrato inteiro** do lote (`Batch.Version` sobe a cada mudança) e a gravação é
**upsert**, só se a `version` que chega for maior que a gravada: um retrato velho nunca sobrescreve um
novo. **Por quê:** o jogo já grava assim os efeitos de status (retrato + evento) e a cura de uma gravação
que falhou fica simples — guarda só o retrato mais novo de cada lote (`keepNewestSkillTest`). O lote **não**
guarda uma linha de evento por mudança: o histórico mostra o lote como ficou.

### D5 — Teste passivo, NPC, secreto e falha automática resolvem no pedido (sem clique)

O passivo não rola (spec §3.3, L6), o NPC rola pelo sistema (§4.2), a falha automática não rola (L8), e
o teste **secreto** de um PJ é rolado pelo sistema no pedido, como o do NPC (§4.3 modo 4; decisão do
dono na revisão final: o jogador não recebe o teste nem o `testId`, então ninguém poderia clicar, e
deixá-lo `awaiting` o faria falhar por "não rolou" ao concluir sem "rolar por quem falta"). O passivo
continua passivo só quando o mestre o liga: o secreto **não** o liga (L6), então rola dado.
**Por quê:** não há mão de jogador a esperar, e esperar travaria a mesa. **Para as fases seguintes:** o
"teste acrescentado pelo mestre dentro de uma ação" (§5.5) reusa este caminho (o sistema rola na hora).

### D6 — Status da falha que o personagem já tem: pulado, sem erro

Em `internal/application/match/skill_tests.go`, os status da falha entram na sessão antes de
`DamageFromSkillTest`. A Defesa já considera os efeitos da própria falha. Um efeito posterior
preserva o dano calculado, inclusive quando o mestre reconecta e recebe o lote aberto.
`TestE2E_SkillTestFailureAppliesStatusBeforeDamage` compara os dois momentos no WebSocket.

`statuseffect.ErrAlreadyApplied` vira `consequence.skipped`; o resto da falha vale e o lote segue. O
card do mestre diz qual foi pulado. **Por quê:** a falha é um fato da cena, e um status repetido não pode
anular o dano nem os outros status. A **soma** de intensidade/pontos na reaplicação é regra da fase 3
(spec §10.1).

O Preso em que o personagem seguraria a si mesmo (`statuseffect.ErrSelfHolder`) também vira
`skipped`, nunca aborta o acerto depois dos dados. O pedido já o recusa (`checkFailureDrafts`: quem
segura não pode estar entre os que testam); o pulo é a defesa em profundidade.

### D7 — Como a Defesa reduz o dano da falha

Quando o dano é defensável, `DefenseRoll.Total` guarda o total da Defesa e
`Defense = max(0, DefenseRoll.Total)` é o desconto. O dano final é `max(0, bruto − Defense)`.
A Defesa segue a regra da defesa padrão (perícia Defesa + valor base do conjunto). **Guarda aberta
obriga a rolar**. Um status que retira a defesa padrão ou um dano indefensável deixa o desconto em zero.
Na fase 4, PR 1, o soco também desconta o total
da Defesa quando ela vence. Só o soco pode devolver o excedente. A falha de lote permanece
sem atacante. Ver [o cálculo do retorno](combat-engine.md#o-dano-que-volta-ao-atacante).

### D8 — Morte pelo dano da falha

HP abaixo do mínimo da barra aplica o **Morto na hora** (com turno aberto, ao vivo e gravado no
fechamento), pelo **mesmo caminho de status** (`DeathBySystem`; a fila do morto cai por
`dropRefusedByStatusLocked`). **Por quê:** é o que o fechamento de turno já faz com o dano de combate; a
armadilha não pode ter regra de morte própria. Depois do dano, o teste de Tenacidade usa o dano final como CD.
Veja [o atordoamento da falha de um teste](#o-atordoamento-da-falha-de-um-teste).

### D9 — "Público" e "Passivo" são do lote; o padrão de "Público" é calculado no servidor

Como o modo de mostrar (spec §4.1), são **do lote**. O padrão de "Público" (tabela da §16 L1, mais o
"a falha aplica status escondido por padrão") mora **num lugar só**, `skilltest.PublicByDefault` +
`PrivateByDefault`, para o dono poder mudar a tabela sem caçar. **Por quê:** o front não decide regra de
visibilidade; ele só recebe a tabela (`match_full_state.skillTestPrivateByDefault`, só o mestre) para
mostrar o padrão na tela de pedido.

### D10 — A perícia é do lote; o ajuste por personagem cobre CD, viés, modificador e a falha

Spec §4.1. Cada campo do ajuste **troca o do lote, inteiro** (o `failure` de um personagem troca status
**e** dano). **Por quê:** é a forma mais simples de dizer "o Gon, colado na bomba, CD 20". A fase 2 não
precisa de perícia por personagem: a corrente tem a sua lista própria de `Check`s.

### D11 — Fim de partida com lote aberto: o lote fica como está

O fim preserva o lote aberto no histórico. Concluí-lo poderia rolar por quem falta e
aplicar consequências depois que a mesa parou.

O que decide se o clique vale é a ordem em que a sala toma `r.mu` para aplicar a
rolagem ou copiar o estado final.

- Se o jogador rolar primeiro, a sessão já guarda o resultado. O `end_match` leva
  as escritas ainda pendentes de lote, efeitos e Vida na transação do fim
  (`MatchEndData.SkillTests`, `StatusEffects` e `StatusBars`).
- Se o fim já tirou o retrato, `runSkillTestChange` encontra `r.ending` antes
  de rolar, inclusive com `swapTo`. Solta `r.mu`, espera `persistMu` e retoma
  `r.mu` antes de liberar `persistMu`. Com `endedMsg` definido, o comando termina
  sem sortear dados, gravar ou avisar. Se o fim falhou, o clique pode prosseguir.
  Uma nova tentativa de encerrar só verá a rolagem se o jogador retomar `r.mu`
  antes da nova cópia. Se outro encerramento passar à frente, o clique também
  espera o resultado dele.

## Gravação

A **regra da casa** (a mesma dos status e das master actions):

- **Fora de turno**, `flushSkillTests` grava **na hora**, antes de avisar, **numa
  transação só** com os status e as barras de HP que o comando mudou.
  O prazo de **15 segundos** começa quando a sala obtém `persistMu`, a trava
  que o encerramento também precisa tomar. Se uma ação cancelada ainda precisa
  das linhas de cena e round, a sala prepara essas linhas e passa o tempo
  restante a `SkillTestRepo.Write` ou, se houver uma
  [devolução pendente](clock.md#gravação), a `ClockRepo.Save`.
  As duas etapas usam o mesmo contexto.
  Se o preparo falhar, o lote, os efeitos, as barras, a ação cancelada e o fim
  de round continuam pendentes para a próxima gravação, inclusive o `end_match`.
  Se a escrita do lote falhar, a nova tentativa usa a mesma versão do lote, os
  mesmos identificadores de efeitos e eventos e os valores absolutos das barras.
- **Com turno aberto**, o lote vale **ao vivo** e vai em `turnWrites.skillTests`, gravado no fechamento
  (`TurnCloseData.SkillTests`, na transação do turno). Reiniciar no meio do turno o perde, de propósito.
  Na [troca de turno](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos),
  o jogador pode rolar enquanto a sala grava o turno anterior. `SkillTestsUC`
  preserva a Vida lida antes do dano para a sala gravar a rolagem e a perda
  de Vida juntas no fechamento do turno em que o jogador rolou.
- **Entre o fechamento em memória e a gravação**, se não há outro turno aberto,
  `closingSkillTestLocked` confere se o turno que fechou alterou o lote ou
  se os testes dele têm consequências na mesma ficha. Nesses dois casos,
  o novo `roll_skill_test` solta `r.mu` e espera antes de gastar dados.
  `takeTurnWritesLocked` sinaliza pelo canal `skillTestsTaken` quando o
  fechamento já tem `persistMu`. A sala retoma `r.mu` e confere a situação
  de novo. O jogador pode rolar durante a escrita no banco, pois o próximo
  gravador só fará sua cópia depois da confirmação ou da devolução das
  pendências. O prazo de 15 segundos do próprio lote continua contando
  a partir do momento em que seu gravador obtém `persistMu`.
  Uma rolagem em outro lote de uma ficha independente pode seguir desde
  o início, assim como a cobrança do relógio. Se o mesmo comando fechou
  turno e round e há uma devolução pendente, o fechamento grava a rolagem
  independente com a cobrança do round. Assim a marca do relógio acompanha
  o segundo que ele acaba de cobrar.
- **Se a gravação falhar**, a sala mantém o lote, os efeitos e as barras
  pendentes até conseguir gravar o conjunto. A próxima edição de status
  ou de barra usa `flushSkillTestsLocked` se houver lote ou cobrança na
  fila. Se há uma devolução de Vida pendente após um recuo, `ClockRepo.Save`
  pode gravar o lote, os efeitos e as barras junto com o relógio e a marca
  de cobrança, mesmo sem `SkillTestRepo`. Se nenhum gravador disponível puder
  levar tudo, a sala mantém o conjunto pendente. Um novo lote, o fechamento
  do turno ou do round e o `end_match` também recuperam essas mudanças.
  Se falhar o fechamento do turno da rolagem, a recuperação usa as
  [barras copiadas para esse fechamento](flows/04-estado-e-persistencia.md#vida-entre-dois-turnos).
  Em `TestFailedTurnRollRecovery`, a Stamina 109 já estava pendente quando
  a rolagem tirou 2 de Vida. A edição de status ou a cobrança de outra
  ficha grava o lote resolvido, Caído, Vida 28 e Stamina 109 juntos.
- Uma [cobrança do relógio](clock.md#gravação), inclusive na troca de cena
  ou de mapa, leva `RoundCloseWrites.SkillTests` com os efeitos e as barras.
  A sala copia de `unwrittenSkillTests` a maior `Version` pendente por lote.
  A transação inclui os leitores originais. Depois do commit a sala descarta
  as versões já cobertas, o prefixo de efeitos e as marcas das fichas
  confirmadas. As mudanças posteriores à cópia continuam na fila.
- **Reinício:** a sessão, ao nascer, recarrega os lotes **abertos** gravados (`LoadOpen`), com os dados
  já caídos (o clique não re-rola). Um lote criado com turno aberto que não fechou some com o turno.
- **Conhecido e mantido** (dono, 2026-12-10): um lote gravado fora de turno e rolado com turno aberto
  volta como "aguardando" se o servidor reinicia antes do fechamento, e o jogador **rola de novo depois
  de ter visto o resultado**. O dono decidiu manter a regra da casa por ora e repensar depois; a
  alternativa avaliada é gravar o teste sempre na hora, como o relógio da história, junto com o que a
  falha causou.

O lote concluído **sai da memória** na mesma seção crítica da conclusão (`ForgetConcludedSkillTests`;
o retrato dele já está nas gravações pendentes), e o `match_full_state` só lista os abertos.

## A preferência "Rolar por quem falta"

`user_preferences.skill_test_roll_missing` (por **usuário**, vale em todas as partidas do mestre; sem
linha = ligado). A sala a lê **uma vez** no registro do mestre (cache em `skillTestRollMissing`, protegido por
`r.mu`; só a leitura do banco acontece fora dela; erro ou sem repositório = `true`) e a atualiza no `conclude_skill_test_batch`; uma falha ao gravar
só vai ao log.

## Leitura por modo: onde o corte mora

**Um lugar só decide o que o jogador vê de um teste:** `skilltest.ViewFor(check, modo, éDono)`. A sala (WS,
`match_full_state`) e o histórico (REST) chamam o mesmo, e a forma do fio mora em `skilltestwire`, também
única. **Por quê:** duas cópias do corte divergem e vazam. O que a sala acrescenta é só o filtro de
`autoFailedBy` pelos status que aquele jogador vê (`visibleKindsLocked`); o histórico não tem o estado
vivo e manda `[]` (falha fechada).

## O que as fases seguintes herdam

| Fase | O que reusa | O que precisa acrescentar |
|---|---|---|
| 2 — corrente, reação, finta | `Check` com `Origin` (`OriginAction`/`OriginReaction`); a margem como parcela do modificador no `Derive`; `Producer = system` para o teste que o mestre acrescenta na ação; `skill_test_viewers` com `granted_at` para a **finta** | a lista ordenada de `Check`s por ação; `Margin() <= -10`; **ler `granted_at` no histórico** (pendência acima); a ordem da corrente (§5.4) — **feito**, ver Fase 2 |
| 3 — testes automáticos, saídas dos status | `Check` com `Producer = system` e `OriginAutomatic`, as consequências de `SkillTestsUC.settle` e o atordoamento depois do dano (L3) | [Recuperação, Cura e atordoamento](#fase-3-pr-2--testes-automáticos-atordoamento-e-a-corrente-contra-um-status) já rodam, assim como a soma na reaplicação (D6). Faltam os testes automáticos de resistência na entrada e de equilíbrio do Tato. |
| 4 — agarrar, carregado, dano que volta | o dano da falha e a defesa passiva (D7) | PR 1 aplica o total da Defesa contra punho (D7) |
| 5 — percepção por jogador | `skill_test_viewers` (a base do "quem vê daqui para frente"); a tabela irmã para ações e eventos de status | [cálculo e configurações por ficha](#percepção-por-ficha), barras para outros jogadores |
| armazenamento do teste fora de lote | o domínio já cumpria D1 (`Origin`, `Producer`) | **feito** na fase 2: migração `20261212000000` (`batch_uuid` nulo, `origin_kind`, `action_uuid`, `actions.chain`); `findSkillTest` procura também na corrente |
| futuro — dado físico/digitado, tempo-limite | `Producer`; `Attempts` independente do `RollSource` | a configuração da partida |

## Fase 2 — a corrente (T1–T15)

Contrato do fio: [`match-skill-tests.md` §16](../api/match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação).
Spec: §5 e §17. A corrente é a **lista ordenada de passos** de uma ação ou reação, com os testes que o
jogador marcou no painel de ação; a margem de um teste passa ao seguinte e faltar 10 ou mais derruba o
resto.

### Mapa de pacotes (fase 2)

| Peça | Onde |
|---|---|
| `Check` estendido (`Bonus`, `Breaks`, `BreaksOverride`, `NoDifficulty`, `ResolvedAt`, `ViewersFixed`), `Chain`, `Step`, `Walk`, `ChainResult`, estado `skipped` | `internal/domain/skilltest/chain.go`, `check.go` |
| Regra única de leitura no histórico e na sala (`SeesInHistory`, `ProjectChainFor`) | `internal/domain/skilltest/history.go` |
| `action.ChainEffect` (o resumo que o resolvedor lê) | `internal/domain/match/entity/action/chain_effect.go` |
| Sessão: chegada, rolagem e Walk | `matchsession/chain.go` |
| Sessão: comandos do mestre (`EditChainTest`, `RemoveChainTest`, `AddChainTest`, `ReorderChain`) | `matchsession/chain_master.go` |
| Sessão: a corrente acontece na abertura (Guarda aberta, movimento pulado, finta) | `matchsession/chain_happen.go` (`TakeChainHappening`) |
| Caso de uso do mestre (sem I/O) | `internal/application/match/chain_tests.go` (`ChainTestsUC`) |
| Sala: projeção, leitores, anúncio | `internal/app/game/chain.go`, `chain_commands.go`, `reaction_configuring.go` |
| Fio | `internal/app/wire/skilltestwire/chain.go` |
| Gateway | `internal/gateway/pg/skilltest/chain.go` (`WriteChains`, `ListChainsForMatch`); `cancelledaction` ganhou `Denied` |
| Histórico | `internal/application/match/get_match_history.go` (`IChainLister`), `internal/app/api/match/get_match_history.go` |
| Migrações | `20261212000000_skill_test_chains.sql`, `20261212000001_cancelled_actions_denied.sql` |

### Decisões do tech lead (T1–T15)

- **T1.** O teste da corrente é `skilltest.Check`, não `action.Skill`. `Action.Skills` fica como está e
  **não entra na corrente**; o `skills[]` do jogador segue aceito e é **legado**. Duas representações do
  mesmo teste divergiriam.
- **T2.** `action` não importa `skilltest` (ciclo). A corrente mora na sessão, por id de ação; a ação
  carrega só `ChainEffect`.
- **T3.** `Walk` é puro e roda a cada mudança (chegada, edição, status, abertura, fechamento). Antes de a
  corrente acontecer o resultado é a **previsão do mestre**.
- **T4.** Passos: `move`, `attack`, `interact` e `test` (ação); só `test` mais o passo final `reaction`
  (reação). `interact` é como o movimento. A finta não é passo.
- **T5.** Ordem padrão sem `chain`: movimento, testes (na ordem enviada), ataque, interação.
- **T6.** Teste depois da queda fica `skipped`; os dados ficam guardados (o mestre desliga a marca e ele
  volta a valer).
- **T7.** `Producer`: de PJ no envio = `player`; de NPC, acrescentado pelo mestre e o da finta = `system`.
- **T8.** Reação fechada: a margem entra no reflexo **e** na Evasion.
- **T9.** A marca "derruba" suspende o restante. Depois que a corrente acontece, só queda
  corporal ou Carga com falta ≥ 10 pede Guarda. A classificação para a queda é própria,
  pois percepção conta como física para Debilitado. Uma troca de assunto exige reavaliar
  a causa. Preservar uma Guarda manual e a que outra corrente ainda sustenta.
- **T10.** Os dados da finta caem no envio; o teste do alvo (Visão passiva, CD = total da Finta) nasce na
  abertura, um por alvo personagem. Passou, o dono do alvo vira leitor. A linha nunca é tirada.
- **T11.** Acrescentar e reordenar só no turno aberto; editar e remover a qualquer momento. Remover o
  único teste de uma ação só de teste **na fila** = negar.
- **T12.** Os testes da corrente vão **com o fechamento do turno**. A fila nunca é gravada.
  Os status decorrentes do golpe só recalculam correntes ainda na fila ou no turno aberto.
  Depois de copiar os testes, a sala descarta as correntes do próprio turno fechado,
  mesmo que o comando já tenha aberto outro round.
- **T13.** O histórico lê `granted_at`.
- **T14.** O card "configurando" mora na sala e não é gravado.
- **T15.** Até 10 testes manuais por corrente, contando jogador e mestre. Os automáticos ficam fora do limite.

### O `Walk`

`Chain.Walk(derive, now)` não rola nada. Para cada passo, em ordem: um `test` já derrubado vira
`skipped`; senão deriva o total com o bônus que chega (`DeriveFunc`), marca `Breaks` (`margem <= -10`,
ou `BreaksOverride` do mestre) e passa a margem (a falta também passa). Teste **sem CD** (`NoDifficulty`)
zera o que passa e não derruba. `move`/`interact` só leem se a corrente já caiu; `attack` e `reaction`
levam o bônus a `ChainResult.FinalBonus` (e `FinalSkipped`). O resultado vai a `Action.Chain`
(`ChainEffect`).

### Rulings da implementação (deliberados)

- **A ação ou reação restaurada por status volta com a corrente** (mesmos dados, mesma ordem de chegada).
  A sala entrega ao dono a declaração original e ao mestre a prévia atual,
  como em [desfazer um status](../api/match-status-effects.md#action_restored).
- **Mudança de status no turno**. `rederiveForStatus` compara os testes antes
  e depois de percorrer a corrente. Uma diferença anuncia a releitura para
  os leitores, mesmo se a Guarda não mudar. Uma disputa já resolvida conserva
  os dados de quem segurava e a decisão sobre o vínculo.
- **O status que a própria corrente pôs não pesa nela** (`Chain.OwnEffects`, em memória): a Guarda
  aberta da queda e o Morto que uma saída trouxe valem dali em diante, não nos testes que já
  aconteceram. Sem isso, reler a corrente mudaria o teste que os causou.
- **Um teste tirado e recolocado volta com os mesmos dados** (`chain_dice.go`; ver `combat-engine.md`,
  "Perícia removida").
- **A última leitura fica por último na tela** (`app/game/chain_ledger.go`). O
  `action_chain_updated` é montado sob `r.mu` e às vezes sai depois; cada um leva um número, e um
  atrasado é trocado pela leitura mais nova já enviada àquela conexão.
- **O que uma corrente pôs é recolhido antes de soltar `r.mu`** (`drainChainHappeningLocked`), também
  no teste rolado, no tick do tempo real e nos três fechamentos antes do `Execute`: a escrita é do
  turno em que aconteceu. O `drainChainsAfterCommand` é só a rede de segurança.
- **Negar não põe `swapMark`**: a barra não volta, mas negar não pune o jogador como o cancelar.
- **CD oculta na corrente** (dono, 2026-12-23): um corte só, em `ProjectChainFor`. `viewInChain` lê como
  `afterRoll` o teste oculto que **passou**. O que falhou segue escondido, e `Check.passesHiddenShortfall` diz se
  a falta dele segue adiante para aquele leitor: `chainNumbers` tira total, margem e bônus de cada teste que a
  leva, e `HidesFinalTotal` avisa que ela chegou ao golpe ou à reação (`Viewer.HideHitTotal` e
  `HideReactionTotals`, em `ProjectResolution`). A conta é feita por leitor e sobre os passos todos, inclusive
  os que ele não recebe. `TestFailedHiddenDifficultyCannotBeWorkedOut` compara mesas iguais com CDs
  diferentes: campo novo no `PlayerCheck` tem de passar por ele. `ViewFor` (os lotes do mestre) não mudou.
- **O que ainda dá para deduzir**, aceito porque o dono mantém dados e dano final à vista: a ausência do total diz
  que existia uma penalidade; o dono de uma Carga oculta que falhou pode chegar à falta pelo dano; o
  bônus de um repelir cujo valor não veio ainda pesa na próxima velocidade de quem o ganhou; tratar um
  Sangrando, Queimando ou Envenenado logo depois da falha entrega a falta, porque o total desconta a
  intensidade, que é pública, e os dados aparecem (dono, 2026-12-23: "uma ação de
  tratamento deve ser só de tratamento, mas o código não bloqueia porque o jogador precisa ter liberdade
  para ações mirabolantes"); a recusa de uma nova tentativa de sair avisa que a anterior empatou.
- **Forma "sumida" do `action_chain_updated`**: quem leu um teste e já não tem o que ler recebe a mesma
  mensagem com `tests: []` (`steps: []` se a corrente saiu da sessão ou ele não percebe o ator).
- `grantChainViewersLocked` **fixa os leitores uma vez** (`Check.ViewersFixed`), quando a
  corrente acontece ou quando o mestre acrescenta o teste depois. Editar `public` ou
  `displayMode` mais tarde não muda a lista. [Trocar apenas a perícia](../api/match-skill-tests.md#164-os-quatro-comandos-do-mestre)
  também preserva `Check.Public`, inclusive na troca para Visão ou Audição.
- **Um teste acrescentado no turno aberto não muda a barra** já cobrada (`Chain.Tests` fica como na abertura).
- **Negada nunca devolve a barra**; fica em `cancelled_actions` com `denied = true`.
- **O movimento pulado na abertura sai da ação aberta do jogador** (`turn_opened` e `openTurn`,
  `turnActionWireLocked`): o valor é o da abertura (`Chain.MoveSkippedAtHappen`), não o de agora — uma marca
  ou ordem do mestre depois não devolve o `move`, porque a peça não andou (§17.3d). O mestre fica com `move`
  e `effect.moveSkipped`; nenhum `piece_moved` sai.
- **Os passos do jogador só levam os testes que ele lê** (`ProjectChainFor` devolve os `Steps` filtrados; a
  mesma função serve o WS, o `match_full_state` e o histórico): o passo de um teste secreto ou de outro não
  vai (spec §4.3).
- **A declaração do dono é fixada na chegada** (`Chain.Declared`, `Chain.Declare` no `buildChain`): antes de a
  corrente acontecer, o ack e o `ownQueue`/`ownReactions` só a servem; as mudanças do mestre não chegam a ela.
- **Leitores de um teste da corrente ganham `granted_at` no instante do teste** (`chainTestGrantAt`: o
  `ResolvedAt`, que o `Walk` carimba também no teste pulado; sem ele, o `HappenedAt`; nunca depois de agora):
  a sala lê o relógio depois da sessão, e "agora" deixaria o leitor fora do histórico.
- **Os testes do mestre na reação sentada seguem para a reação declarada** (`carrySeatedChain`, ao lado do
  `inheritSeated`): mesmos dados, depois dos testes do jogador; a sentada sai e o mestre recebe a forma
  vazia dela. Se a reação herdou a abertura, `AttachReactionWithChain` faz
  acontecer a corrente nova ou percorre a existente e aplica os testes
  pendentes. `AgainstSettled` impede repetir efeitos já resolvidos.
  Em `handleReaction`, antes de liberar `r.mu`, a sala recolhe as escritas
  do turno e enfileira a confirmação e as correntes nessa ordem. Assim a
  leitura inicial não chega depois de uma edição ou da abertura de outro
  turno. O cliente escreve no socket fora da trava da sessão.
- **A finta percebida fica** (`perceivedFeintsLocked` lê só a linha de leitor): uma edição do mestre que faz
  o teste falhar depois não a tira (T10).
- **O histórico do mestre não tem `effect`**: ele não é gravado.
- **Gravação:** `WriteChains` roda na transação de `PersistTurnClose`, só com a ação e as reações do
  turno; `HappenedAt`, `GuardEffectID` e `WasBroken` não são gravados.
- **Uma fila com corrente perde a corrente no reinício**, como a fila inteira e o turno aberto (regra da casa).

### A finta

A ação declarada com `feint` tem uma só rolagem de Finta, usada como velocidade.
O acerto falso de um ataque é independente. A reação compara seu teste com
esse acerto. Um repelir usa as velocidades para obter seu saldo como de costume.
O golpe imitado não causa dano nem retorno e não dispara Tenacidade.

A Visão do único alvo tem o total da Finta como CD. A leitura adquirida fica
registrada mesmo que o mestre altere a perícia. A diferença atual, com sinal
oposto ao da margem da Visão, alimenta a ação seguinte. Falha automática da
Visão mantém o blefe e não cria diferença numérica. Ver
[regras da sequência](../../game/testes.md#a-finta).

Em `feintsPassedLocked`, o dono do alvo que passou vira leitor do teste
desde `ResolvedAt`, mesmo desconectado ou sem ver o autor. O aviso
`feint_perceived` identifica a ação e usa `viewerFor`, como a reconexão.
Na abertura vale a percepção daquele instante. Se o primeiro sucesso vier
por edição, vale a percepção registrada na abertura. Liberar a peça para
o alvo depois não revela a ação passada. O mestre pode revelá-la no
[histórico](../api/match-history.md#ações-de-quem-estava-escondido).
A Guarda continua seguindo a visão atual do autor.

A sala registra o leitor em `chainNews.feintReaders` antes de filtrar o aviso.
Depois de soltar a trava, `announceChainNews` chama `syncFeintReaderBars` para
entregar ao alvo a mesma visão de barras que ele teria ao reconectar. Se a
imitação de movimento saiu das barras, o alvo recebe um novo `seq` mesmo sem
ação seguinte na fila. Se a visão continua igual, o cache evita repetir o envio.

## Fase 3, PR 2 — testes automáticos, atordoamento e a corrente contra um status

Plano `docs/superpowers/plans/2026-12-19-skill-tests-phase-3-pr2.md` (E9, E10, E12); contrato em
[`../api/match-skill-tests.md`](../api/match-skill-tests.md#mudanças-da-fase-3-pr-2). O motor que rola as
recuperações e a Cura, o atordoamento e o lado do status da corrente contra um status estão em
[`status-effects.md`](status-effects.md#fase-3-dos-testes-pr-2-o-que-roda-sozinho).

### O teste automático

Um `skilltest.Check` com `Origin.Kind = OriginAutomatic`, `Producer = system`, `State = rolled`,
`Against` = o efeito que o pediu (nil no atordoamento que passou), `Cause` (`skilltest.Cause`: `round` ·
`clock` · `realTime` · `hit` · `skillTest`; `CauseOfCharge` traduz a causa da cobrança) e `Leftover` (a
sobra, só na causa `round`). Sem CD (`NoDifficulty`) na Cura e nas recuperações (o total desconta, não
passa nem falha); CD = o dano final no atordoamento. **Não existe comando** sobre ele. Rola uma vez, na
hora (D2 vale: nunca re-rola).

- **Contêiner** (exatamente um, `CHECK skill_tests_container`): a linha do livro (`Origin.TickID`,
  `skill_tests.tick_uuid`, migration `20261222000001`) para a cobrança; a ação do turno (`ActionID`) para
  o golpe; o lote (`BatchID`) para a falha de um teste. Gravado por `pgskilltest.WriteAutomaticTx` /
  `WriteAutomaticWritesTx`, sempre **depois** do contêiner na mesma transação (upsert por uuid, que só
  reescreve uma linha automática: um `Check` de outra origem, ou um uuid já gravado por um lote ou uma
  corrente, é recusado). O leitor de uma finta que passou conta desde o `ResolvedAt` do teste, como os da
  cobrança (`feintsPassedLocked`). As
  leituras de lote e de corrente (`LoadOpen`, `ListForMatch`, `ListChainsForMatch`) excluem
  `origin_kind = 'automatic'`; o histórico lê `ListAutomaticForMatch` (ordenado por contêiner e ordinal:
  quem lê encaixa cada teste no seu contêiner).
- **Leitores (E9, ruling).** `fixAutomaticViewersLocked` (`internal/app/game/charge.go`): a lista e a visão
  do efeito do `against` (procurado primeiro na leva, porque o efeito pode ter saído), o dono **só se
  listado** (o dono de um status só do mestre não vê a recuperação dele: é a intenção); sem `against` (o
  atordoamento que passou), o dono e quem enxerga o personagem (quem veria um Atordoado público). Efeito
  não achado = ninguém (falha fechada). Marca `ViewersFixed`. **`GrantedAt = ResolvedAt`** do teste (e não
  o relógio da sala, que lê depois da sessão: o leitor ficaria fora do `SeesInHistory`).
- **Fio:** `automatic_tests` por leitor, na pista direta, depois das mensagens que a leva causou
  (`AutomaticMasterTest`/`AutomaticPlayerTest` em `skilltestwire`; `autoFailedBy` vazio ao jogador). Não
  volta no `match_full_state`.

### O atordoamento do golpe

- O mestre vê o `stun` em `resolution_updated.targets[]` com o turno aberto; no liquidado, o jogador só o
  recebe se lê o teste (`gateSettledStun`, pelos leitores guardados em `Room.hitStunViewers`, que só
  guarda o **último** turno fechado: hoje não há reenvio de um liquidado antigo). Um alvo que morreu
  **no golpe** não tem `stun` no liquidado: a sala guarda as mortes do fechamento (`hitDeaths[turno]`,
  antes da cobrança do round), para que uma morte pela cobrança do mesmo comando não apague o `stun`.
- `recordHitTestsLocked` fixa os leitores pelo Atordoado resultante e guarda os testes em
  `turnWrites.automaticTests`, gravados no `PersistTurnClose` depois das ações e das correntes.
  `announceTurnCloseTests` manda o `automatic_tests` (com `turnId`) depois das novidades da corrente e
  antes do `turn_closed`, pelos três verbos.
- **Um fechamento de turno que falha perde o teste do golpe (M-6, deliberado):** a linha da ação não
  existe. O Atordoado não se perde (volta ao pendente pelo caminho do Morto).
- O registro da resolução fechada não leva o `Stun`: o histórico o remonta do teste automático
  (`service.NewStunOutcome(outcome, CD)`, a mesma conta da sala).

### O atordoamento da falha de um teste

`consequenceOf` chama `StunFromSkillTest` depois do dano e da morte, só num teste que falhou (quem passa
não leva nada: o `HalfOnSuccess` saiu em 2026-12-22, regra do dono, e `consequenceOf` devolve nil para um
teste que passou); o Atordoado vai em `status.Writes` (a
fila que ele recusa sai por `dropRefusedByStatusLocked`). `fixSkillTestStunViewersLocked` fixa os
leitores no teste vivo e copia para o retrato antes da gravação; `pgskilltest.writeBatch` grava cada
`Consequence.Stun` como automático no lote, na transação do lote (a regra de gravação do próprio lote:
flush, fechamento, `end_match`). `automatic_tests` sai depois do `skill_test_batch_updated` e da lista de
status. Um lote aberto relido do banco perde o `Consequence.Stun` (o codec não o grava); o teste continua
em `ListAutomaticForMatch`.

### A corrente contra um status

O lado do teste: `against` em `DeclaredTest`/`MasterCheck`/`PlayerCheck`/`MasterTest`/`PlayerTest`, a todo
leitor do teste. Recusas (todas antes de rolar, `ErrChainInvalid` → `skill_test_invalid`), com a
precedência "Esse efeito não existe." (não existe ou o remetente não o vê) antes de qualquer frase que
dependa do tipo. Duas frases da edição, escolhidas na implementação e postas no contrato: "Esse teste não
tem CD: ele trata o efeito." e "A CD de sair do Preso vem do efeito." (sem elas, uma CD dada ao tratar o
faria derrubar e passar margem, e uma CD editada no sair seria sobrescrita em silêncio quando a corrente
acontece). `edit_chain_test` não muda o `against`.

Ao acrescentar um teste com `against`, a sala usa `ValidateChainTestAddition`
antes de acertar o tempo real. Um passo em posição inválida deixa a marca
intacta. `AddChainTest` usa o mesmo plano para conferir a corrente e o alvo
que restaram após a cobrança.

A substituição de uma reação padrão já aberta pode resolver o tratamento
na chegada. Antes de cobrar, `ReplacesOpenReactionAgainstStatus` confere
a declaração e usa `planChain` para validar o alvo visível, o tipo de efeito
e o limite de dez testes, incluindo os herdados. `validateStrikeShape`
confere a forma do repelir e do contra-ataque. `validateStrikeTarget`
confere o alvo fixo do contra-ataque. Se o reator mirar a própria ficha,
o segundo vencido fica para o próximo tick.

A execução mantém a ordem das recusas de `validateStrike`, inclusive a
verificação da brecha e do alcance antes do erro de alvo. A sessão volta
a validar a corrente e verifica os impedimentos e a fila com os efeitos
já atualizados.

### No histórico

- Os testes de uma cobrança vão no evento `statusTick` (`statusTickFor`); os do golpe, em
  `turns[].automaticTests` (`projectTurn`), com `stun` remontado no alvo; os da falha, em `automaticTests`
  do lote. O jogador os lê pela regra única (`SeesInHistory` sobre os `Viewers` gravados) e o corte
  `ViewFor(…, DisplayAfterRoll, dono)`. Uma linha do livro sem personagem com perda ou morte e sem teste
  não chega a ninguém, nem ao mestre.
- **Os testes do golpe somem com o turno de um ator Escondido** para o leitor, e o evento do Atordoado
  também (a âncora está escondida), até o mestre revelar o Escondido. Falha fechada aceita (a regra do
  Escondido de sempre); custo: o dono do alvo viu a perda de Vida e o Atordoado ao vivo e não os acha
  depois até a revelação.
- Um lote secreto para o jogador que lê o atordoamento da falha chega com `tests: []` e o teste em
  `automaticTests`.

## Fase 4, PR 2 — Disputa do agarrão

A intenção explícita em `attack.grab` distingue o [agarrão](combat-engine.md#agarrão-e-esmagamento)
de `Grab` avulso. Agarrar recebe os efeitos de ataque, Forçar ou Deslizar recebe
os da perícia. Quem não respondeu usa Forçar passivo sem dados. Quem escolheu
não reagir ou perdeu as reações resiste com zero. Paralisia parcial respeita
os domínios marcados. O esmagamento usa a Defesa do corpo de D7, inclusive
Guarda aberta. A disputa inicial não participa da quebra nem da margem da corrente.

## Disputa para sair do Preso

`againstEffect` verifica a existência e a visibilidade antes de recusar uma
reação ou uma tentativa após empate. Em `aimCheckAt`, o UUID do efeito fica
em `Check.Against` e o de quem segura em `Check.Hold.HolderID`. O teste
aguarda a disputa com `NoDifficulty`. O mestre não edita a CD nem seu modo.

Quando `walkChainOn` alcança o passo na corrente que acontece, `opposeEscape`
confere os dois UUIDs e rola Agarrar com os efeitos do domínio de ataque.
Quem não pode agir ou tem o ataque bloqueado opõe zero. Essa rolagem não
consome barra de quem segura. O total da oposição vira a CD do teste.
`Check.Passed()` exige total **maior** na disputa e aceita igualdade contra
uma coisa. Assim, 18 contra 18 mantém o agarrão e passa margem zero.

`planChain` aceita só uma tentativa por ação. `AddChainTest` exige que o turno
tenha cobrado a barra de ação. `Turn.CanAttemptEscape` considera o custo na abertura,
mesmo que o mestre edite as perícias depois. A tentativa é gasta antes de
revalidar o vínculo e continua gasta se o mestre retirar o teste. A oposição fica em `Hold` e não
consome uma das dez vagas da corrente manual.

`recordEscape` guarda os empates
em `tiedHolds` por efeito e personagem que segura, só no round **disputado**
(dono, 2026-12-23). Até a troca de round ninguém repete a disputa empatada, mesmo com outra
ação já enfileirada. Com turno aberto, `SetRoundMode` recusa a troca e preserva o empate.
Quando a batalha acaba entre turnos, a sessão esquece os empates e a gravação do round livre
limpa `turns.tied_holds`.
A migração `20261223000003` guarda em `turns.tied_holds` os pares de
identificadores dos empates do próprio turno, mesmo se o mestre tirar o teste.
Na retomada, `FindActiveSession` lê só o round ativo. O round seguinte começa
sem esses bloqueios, inclusive numa mudança de cena.

Uma tentativa pendente sem vínculo válido ou bloqueada pelo empate recebe
`Unavailable`, e o `Walk` deixa a margem anterior passar por cima dela.
O passo pulado tampouco rola oposição. `AgainstSettled`
impede repetir a disputa ou reaplicar a [remoção](status-effects.md#remoção-do-vínculo)
quando o mestre edita a corrente.

### Visibilidade da disputa

`grantChainViewersLocked` fixa em `Hold.Viewers` apenas os leitores do teste
que estão na lista do Preso e para quem quem segura não está Escondido
(`hiddenFromLocked`). A névoa não conta, a mesma regra do status. O corpo guarda a oposição.
`skill_hold_viewers` guarda os leitores com o instante da resolução. No legado sem
`resolvedAt` vale a abertura registrada ou, se não houve abertura, o fechamento.
As listas de `failure.statuses[].audience` são instruções para efeitos futuros e
continuam no rascunho. A consequência contém os ids dos efeitos e o resultado do
dano. Revelar um status não concede acesso à disputa nem ao teste.

`ProjectChainFor` usa essa lista no WS, na recarga e no histórico. Fora dela, a CD da
disputa é uma CD oculta como as outras. A sala guarda uma cópia das correntes no
fechamento (`settledChains`) para cortar os totais da resolução depois de
descartar a corrente da sessão.
O mestre continua recebendo os resultados completos. [Campos e exemplo de empate](../api/match-skill-tests.md#sair-de-um-agarrão).

## Congelando na fase 3, PR 3

O mestre pede a Tenacidade de entrada com CD própria e escolhe Congelando como consequência
da falha. Aplicar diretamente pula esse pedido. A partir daí cada subida antes do quinto degrau
gera um teste automático com CD igual à barra atualizada e `against` apontando o efeito.
A sessão lê os modificadores dos degraus anteriores na própria simulação. A confirmação
reutiliza os dados da prévia. Os testes vão na ordem da cobrança, com `Origin.TickID` e
leitores do status. Ver [testes automáticos](../api/match-skill-tests.md#automatic_tests).

## Furtividade, busca e emboscada na persistência

`skilltest.Observation` guarda a ocorrência inteira em `perception_observations`.
`kind` distingue `stealth`, `search` e `ambush`. As referências à partida, à
ficha e, se houver, ao turno e à ação ficam nas colunas. O identificador do
efeito é histórico e continua disponível depois da remoção de Escondido. A
rolagem de Furtividade e cada comparação usam o mesmo formato de teste dos
lotes, dentro de `body`. Assim a busca vazia também tem registro e os testes
automáticos de `skill_tests` conservam a restrição de origem.

`SaveObservations` grava as ocorrências e substitui as concessões de cada
tentativa numa transação. `perception_grants` relaciona a tentativa, a partida,
o jogador e o instante da liberação. `everyone` habilita todos, inclusive quem
entrar depois. Cada nova tentativa tem seu próprio identificador. Editar uma
anterior preserva o turno e a posição original. No fechamento, o mesmo código
grava `TurnCloseData.Observations` após a ação e na transação do turno. Uma
falha em qualquer concessão desfaz a gravação inteira.

`CurrentObservations` seleciona a última Furtividade de cada efeito da
partida pelo instante e, em empate no microssegundo, pela ordem de inserção.
A sessão cruza esses resultados com os efeitos ativos antes de reutilizar os
dados. Escondido manual pode ter concessões sem CD. Se a primeira tentativa
falhou automaticamente, ela permanece no histórico sem efeito e não entra na
carga das tentativas vigentes. A leitura do [histórico](../api/match-history.md#furtividade-e-percepção-no-histórico--observations)
projeta o resultado por destinatário independentemente das concessões.

## Golpe carregado

O [contrato](../api/match-skill-tests.md#golpe-carregado) separa Carga comum
de Carga com pontos. Na sessão, `planCharge` valida a declaração antes dos
dados. `prepareChainCheck` fixa a CD e adia a rolagem para `deriveCharge`.
O valor da ficha com a penalidade dos status determina a dispensa de dados.
Sem dados, a sessão soma a margem recebida ao valor já penalizado, aplica
o piso da CD e só então o modificador do mestre. Com dados, não há esse piso.
O teste reutiliza `Attempts` e completa apenas os dados ausentes.

`Walk` registra a falta real e o bônus com piso zero. Só a falta chega ao
acerto, com sinal negativo. A queda de outro teste ainda pula o golpe.
`syncStrikeSpeed` grava o resumo na ação e a velocidade no teste, inclusive
ao reler a velocidade com a reserva de repelir. O codec guarda o resultado
no corpo JSON do teste, sem migração. A declaração original do dono mantém
apenas a escolha e a identificação do teste. Ao remover o último teste de uma
ação que continua na fila ou de uma reação ainda fechada, a sessão mantém
`Declared` para a reconexão. A corrente sem testes ativos fica fora de `Chains()`
e sai ao acontecer ou quando a ação é descartada.

## Percepção por ficha

`MatchSession.ResolveStealth` deriva um teste ativo sem CD (`NoDifficulty`) com o total
final da Furtividade. `ResolvePerception` recebe a geometria da sala em `PerceptionTarget`.
`CanSee` indica a visão da casa pela ficha, ignorando a ocultação do próprio alvo.
A dificuldade é o total da Furtividade mais o ajuste de parede e
`floor(log2(max(1, casas))) × passo`. A percepção é secreta. A habitual é passiva. A busca e a surpresa são roladas.

`SelectPerception` não rola. Uma escolha explícita da busca precede a preferência do
mestre por ficha. Sem ambas, vale Visão. `best` compara o valor efetivo da perícia
depois de descontar as penalidades e os acréscimos de dificuldade. No empate vence
a menor desvantagem, depois a ordem de `LocatingSenses`. Sem visão da casa, a ficha escolhe o melhor sentido restante mesmo que a
preferência seja outra. O atalho `bestForAll` preenche `best` para as fichas da sessão. Se todos estiverem anulados,
registre a falha automática sem dados. A edição conserva o `Check`, o instante e os dados.
Comparações da mesma busca compartilham `Attempts`. Só os dados extras que faltarem
podem cair. O grau de `PerceptionGrade` é uma sugestão exclusiva do mestre.

Ao editar a Furtividade, `ReviseStealth` reaproveita o valor da perícia e o
modificador de status do resultado anterior (o líquido menos a condição do mestre).
A observação grava no JSON da tentativa o viés dos status **antes** do limite de
dez níveis e os três cortes da escala. Assim a nova condição pode cancelar até
uma desvantagem que já tinha atingido o limite. A sessão só completa os dados
que faltam e aplica a diferença de CD às comparações originais. Observações
antigas guardam apenas o viés líquido limitado e a condição anterior. Na primeira
edição, a sessão recupera deles o viés disponível e adota os cortes vigentes.
Se a CD ficou igual, os graus registrados permanecem iguais.

No corpo a corpo, a [surpresa](combat-engine.md#surpresa-por-golpe) usa
`PerceptionTarget.Active` com o conjunto da partida (2D10), uma rolagem por
ficha distinta, inclusive quando há vários alvos do mesmo jogador. O servidor
rola em segredo. Aplicam-se os dados extras, o crítico e a falha crítica comuns,
sem piso ou teto passivo. Em falha automática não há dados. Sem CD, a arbitragem
fica com o mestre.

`Check.Passed()` decide a reação e a liberação de `keep` independentemente do
grau sugerido. Empate passa. `Ambush` preserva a lista pública ou copia a lista
anterior e soma os jogadores dos alvos bem-sucedidos, sem trocar as datas já
registradas. O mestre e o dono do atacante já têm acesso. A transação do golpe
grava a comparação e a lista da tentativa original juntas. A consulta de
tentativas vigentes usa a ordem original. Uma nova Furtividade reinicia a lista.

Ao [acrescentar um alvo](combat-engine.md#surpresa-por-golpe), a CD base vem
da Furtividade da abertura, mesmo se o golpe tirou Escondido. A primeira
inclusão usa o sentido, os status, a distância e a parede daquela ficha.
O relatório conserva o instante da abertura e todos os testes já feitos.
Só as leituras novas podem conceder acesso. Compare o ID da tentativa, pois
uma nova Furtividade pode reutilizar o mesmo efeito. Uma retirada de permissão
pelo mestre não é desfeita quando outro alvo entra.

A migração `20261226001000` separa os números em `match_perception_rules` e os sentidos
em `match_perception_senses`, com vínculo à ficha participante. O [comando do mestre](../api/match-skill-tests.md#regras-de-percepção)
grava a preferência da partida na hora, independentemente do turno. A sala segura
`persistMu`, solta `r.mu` para gravar e só aplica a configuração após a confirmação.
`InitMatchSessionUC` lê as escolhas na criação e na retomada. Sem registro valem os
padrões. Um erro de leitura interrompe a carga para evitar uma troca silenciosa de regra.


### Tentativas, busca e leitores na sala

`action.Action.Stealth` e `Search` entram no escalonador normal. Sem movimento,
ambos custam a barra de ação. A tentativa com movimento puro conserva a barra de
movimento. As declarações são mutuamente exclusivas e não levam alvos, ataques,
reações ou testes da corrente. A edição posterior respeita os mesmos limites.

A sessão verifica a autoria antes de comparar a casa do destino com `MoveChainTail`
ou, no primeiro trecho, `move.from`. Só mudar a altura não basta. A abertura
confere o deslocamento real novamente, inclusive se a peça já saiu do tabuleiro.

Na abertura, `Room` cruza a posição das duas peças usando `SlotDistance` e o
polígono de `VisibilityFrom` da ficha observadora. O cálculo ignora o próprio
Escondido. Uma partida sem mapa usa distância zero e visão livre. No tabuleiro, sem
as duas peças não há comparação. O jogador vê pelas suas fichas após a decisão do mestre.

`MatchSession.Hide` aplica ou renova Escondido e compara o total com cada ficha,
mesmo desconectada. Cada ocorrência tem identidade própria. A CD e as permissões
atuais só valem para aquele efeito naquela partida. `PerceivedEffect` projeta a
audiência no momento da leitura sem gravá-la na ficha global. `Search` reutiliza
os dados da busca contra todos os escondidos com CD vigente. Uma lista vazia é um
resultado privado válido. A projeção de uma Furtividade para o dono usa `ViewFor`.

`turnWrites.observations` substitui pelo id o retrato de uma tentativa editada
ou liberada. `PersistTurnClose` escreve as observações depois das ações na mesma
transação. Se falhar, a sala retém as tentativas sem as referências que não viraram
linha. A próxima gravação leva a seleção mais recente de cada id. `PersistMatchEnd`
também leva as pendências. Fora de turno, a concessão só entra em memória depois
de gravada. `CurrentObservations` recupera a última Furtividade por efeito daquela
partida. A sessão descarta efeitos inativos e não lança dados na recarga.

A tentativa encerrada que perdeu os vínculos de turno e ação recebe
`TurnNotPersisted` no corpo da observação. Isso preserva a recusa de edição
após reidratar e distingue o caso de um empurrão realizado entre turnos.
Ocorrências antigas sem esses vínculos nem a marca seguem o tratamento legado.

Entre turnos, o empurrão acrescenta uma tentativa às pendências.
`flushPendingObservations` conserva a ordem com `persistMu` e solta a trava da sala
durante a escrita. A gravação do tabuleiro e a troca de mapa tentam recuperar
as pendências. Se ainda faltar gravar a tentativa ou o efeito Escondido, a
posição nova não substitui a antiga no banco. Isso evita reabrir uma posição
nova para leitores antigos após reiniciar.

O contrato de [Furtividade e busca](../api/match-skill-tests.md#furtividade-e-busca)
descreve a lista atual. No [histórico](../api/match-history.md#furtividade-e-percepção-no-histórico--observations)
valem os leitores registrados em cada fato. Uma permissão posterior não altera os fatos anteriores.
