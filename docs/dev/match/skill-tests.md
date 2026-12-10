# Testes de perícia — desenho (fase 1)

Contrato do fio: [`../api/match-skill-tests.md`](../api/match-skill-tests.md). Histórico REST:
[`../api/match-history.md`](../api/match-history.md#testes-de-perícia-no-histórico--kind-skilltestbatch-e-turnsskilltestbatches).
Regras para quem joga: [`../../game/testes.md`](../../game/testes.md). Spec de produto:
`docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` (§3, §4 e §16); plano:
`docs/superpowers/plans/2026-12-08-skill-tests-phase-1.md`.

A fase 1 entrega **a base do teste**: o mestre pede um lote, cada jogador rola o seu, o mestre decide a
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

Os quatro passam por `runSkillTestChange` (`skill_tests.go` da sala): tudo sob `r.mu`, a gravação e o
envio fora dela. **A sessão não tem trava própria**; cadeia: `persistMu` → `r.mu` (nada novo segura
`clockPersistMu`).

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
visibilidade por jogador "tende a crescer muito"; uma lista dentro da linha (`actions.hidden_from`, as
listas JSON dos status) não é consultável por jogador, não tem chave estrangeira nem índice. A tabela
**não amarra quem vê ao instante do pedido**: uma linha pode ser concedida depois, com o próprio
`granted_at`.

Nesta fase as linhas **nascem no pedido** (`grantSkillTestViewersLocked`): secreto → nenhuma;
"Público" desligado → o dono do personagem (PJ); ligado → o dono e cada jogador que **enxerga o
personagem naquele instante** (`seesCharacterLocked`: névoa + Escondido). O mestre nunca é linha. Os leitores são tomados **depois da consequência do próprio pedido** (a falha dos testes que o sistema resolveu ali já valeu): se ela põe um Escondido, a visão já é a de depois.

**Para as fases seguintes:**

- **Finta (fase 2, spec §16):** o alvo só vê a finta de um ataque se **passa** no teste contra ela. É uma
  linha concedida **depois** do resultado, com o próprio `granted_at` — e é por isso que a tabela não
  fixa o instante do pedido.
- **Fase 5:** cria as tabelas irmãs para **ações e eventos de status**, no mesmo formato, e migra
  `actions.hidden_from` e as listas JSON. A tabela é **específica dos testes** de propósito: uma tabela
  genérica ("qualquer coisa × quem vê") perderia a chave estrangeira.
- **Fica de fora:** revelar a todos (e compactar as linhas depois de revelado) não existe para testes.

> **Pendência conhecida — o histórico ignora `granted_at` hoje.** `skillTestBatchFor`
> (`get_match_history.go`) só pergunta "este jogador está nos leitores do teste?". Enquanto toda linha
> nasce no pedido, isso é exato. **A fase 2 (finta) precisa ler `granted_at`** para que um leitor que
> ganhou a linha depois só veja do instante dele em diante (spec §11: "o passado só aparece quando o
> mestre revela"); sem isso, a finta mostraria ao alvo, no histórico, o que ele não viu ao vivo.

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

`statuseffect.ErrAlreadyApplied` vira `consequence.skipped`; o resto da falha vale e o lote segue. O
card do mestre diz qual foi pulado. **Por quê:** a falha é um fato da cena, e um status repetido não pode
anular o dano nem os outros status. A **soma** de intensidade/pontos na reaplicação é regra da fase 3
(spec §10.1).

### D7 — A defesa que reduz o dano da falha subtrai o total dela

`final = max(0, bruto − total da defesa passiva)` (spec §8, §9.1, L4), a defesa passiva lida como a
**defesa padrão** (Defesa + valor base do conjunto; **Guarda aberta obriga a rolar**; um status que tira a
defesa padrão leva o bruto inteiro). Só quando `defendable`. **Por quê:** é a regra que o dono decidiu
(L4) e que a defesa padrão da reação já lê. **Para as fases seguintes:** o golpe de combate de hoje usa
**outra forma** (`ApplicableDefense`); **reconciliar as duas é da fase 4** (o dano que volta), onde a
defesa que supera o dano devolve o excedente.

### D8 — Morte pelo dano da falha

HP abaixo do mínimo da barra aplica o **Morto na hora** (com turno aberto, ao vivo e gravado no
fechamento), pelo **mesmo caminho de status** (`DeathBySystem`; a fila do morto cai por
`dropRefusedByStatusLocked`). **Por quê:** é o que o fechamento de turno já faz com o dano de combate; a
armadilha não pode ter regra de morte própria. O **atordoamento** depois do dano (teste de Tenacidade
contra o dano final) **não existe no motor, nem para o golpe**: chega na fase 3, para o golpe e para a
armadilha ao mesmo tempo.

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

Não é concluído (nem rola por quem falta). `end_match` grava os retratos pendentes
(`MatchEndData.SkillTests`) e só. **Por quê:** concluir rolaria dados e aplicaria falhas depois que a mesa
parou; o histórico mostra o lote aberto como estava.

## Gravação

A **regra da casa** (a mesma dos status e das master actions):

- **Fora de turno**, grava **na hora**, antes de avisar, **numa transação só** com os status e as barras
  de HP que o comando mudou (`flushSkillTests`, `SkillTestRepo.Write`): um comando, uma transação.
- **Com turno aberto**, o lote vale **ao vivo** e vai em `turnWrites.skillTests`, gravado no fechamento
  (`TurnCloseData.SkillTests`, na transação do turno). Reiniciar no meio do turno o perde, de propósito.
- Uma gravação que falha **se cura na próxima** que dá certo (`unwrittenSkillTests`, o retrato de maior
  `Version`); o `end_match` também leva os pendentes.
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
| 2 — corrente, reação, finta | `Check` com `Origin` (`OriginAction`/`OriginReaction`); a margem como parcela do modificador no `Derive`; `Producer = system` para o teste que o mestre acrescenta na ação; `skill_test_viewers` com `granted_at` para a **finta** | a lista ordenada de `Check`s por ação; `Margin() <= -10`; **ler `granted_at` no histórico** (pendência acima); a ordem da corrente (§5.4) |
| 3 — testes automáticos, saídas dos status | `Check` com `Producer = system`, `OriginAutomatic`; a consequência (status + dano) do `SkillTestsUC.settle`; o atordoamento depois do dano (L3) | o gatilho dos testes (resistência, equilíbrio, Recuperação); a soma de intensidade na reaplicação (D6) |
| 4 — agarrar, carregado, dano que volta | o dano da falha e a defesa passiva (D7) | reconciliar com `ApplicableDefense` |
| 5 — percepção por jogador | `skill_test_viewers` (a base do "quem vê daqui para frente"); a tabela irmã para ações e eventos de status | a escala de percepção (§4.4), o botão do mestre, as barras para outros jogadores |
| armazenamento do teste fora de lote (fase 2 em diante) | o domínio já cumpre D1 (`Origin`, `Producer`) | hoje `skill_tests.batch_uuid` é `NOT NULL`, o corpo guarda `originBatchId` e `findSkillTest` só procura **dentro dos lotes**: a corrente (testes de ação/reação, sem lote) vai precisar de uma migração (lote nulo + coluna de origem) e de outra procura |
| futuro — dado físico/digitado, tempo-limite | `Producer`; `Attempts` independente do `RollSource` | a configuração da partida |
