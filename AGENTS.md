# System X System — Agent Guide

## Project Overview

Go 1.25 backend for a Hunter × Hunter tabletop RPG. Module: `github.com/422UR4H/HxH_RPG_System`. PostgreSQL (goose migrations). Entry points: REST API (`cmd/api/`) and WebSocket game server (`cmd/game/`).

## Architecture

```
internal/
├── app/         ← Delivery: HTTP handlers (api/) + WebSocket server (game/)
├── application/ ← Use Cases: orchestrate domain + I/O (one package per feature)
├── domain/      ← Domain: entities + domain services (pure, no I/O)
│   ├── match/   ← Match bounded context (entity/, service/, matchsession/)
│   └── entity/  ← Shared entities (character_sheet/, enum/, die/, ...)
├── gateway/     ← Infrastructure: PostgreSQL repositories
└── config/      ← Configuration loading
```

Dependency: entity ← domain ← app, entity ← gateway. Entities never import outer layers.

## Code Conventions

- **Comments and TODOs are the owner's markers.** Never delete one outside the scope of your task —
  sessions used to wipe other people's TODOs. What your change makes contradictory (a comment that
  now describes the code wrongly) must be corrected or removed in the same change, saying why in
  the commit.
- Go idiomatic: implicit interfaces, short var names, error wrapping `%w`
- **User vs Player vs Master:** `User` = generic auth entity. Use `Player`/`Master` for role-specific contexts.
- **Domain Services:** stateless structs in `domain/match/service/` — receive entities, apply RPG rules, return results. No I/O, no state.
- **Use Cases:** in `application/<feature>/` — orchestrate domain + gateway. No RPG rules.
- **`internal/gateway/pg/model` is the gateway's own** (table models): only `gateway/` imports it.
  A read projection both sides need lives in the entity package (e.g. `character_sheet.Summary`),
  and a repository interface in `application/` speaks domain entities — the gateway maps
  (2026-05-04; why: spec `2026-05-04-layer-isolation-pg-model-design.md`).
- XP cascade: skill → attribute → ability → character (`CascadeUpgrade`/`CascadeUpgradeTrigger`)
- DDD-lite: value objects, entities, domain services, use cases, repository interfaces

## Testing

- Standard `testing` only, no frameworks. Table-driven with `t.Run()`.
- External test packages: `package foo_test`
- Mocks: hand-written, function fields, no mock framework. Handlers: `mocks_test.go` per handler
  package (mocks of the use cases). Use cases: repository mocks in `internal/application/testutil/`
  (`XxxFn` fields, e.g. `CreateScenarioFn`).
- Handlers are tested through Huma with `humatest` (validation and routing as in production);
  auth is injected in the context (`auth.UserIDKey`), the middleware has its own tests.
- Create documentation alongside tests during all development work
- **Every feature must have integration tests** (not just unit tests)
- TDD strategy per layer: see `integration-tests.instructions.md` (loaded for `internal/**`)
- `go vet ./...`/`go test ./...` don't see build-tag-gated files (`smoke`, `integration`, 12 files);
  broad wire-format/struct-tag migrations should also run `go vet -tags smoke ./...` and
  `go vet -tags integration ./...` (or the test equivalent) to catch drift there.

## Git Workflow

- **Always PRs** — never merge directly to `main`
- Branch: `feat/`, `fix/`, `docs/`, `refactor/`
- Specs EN + PT-BR versions in same commit

## Agent Model Strategy

Pick the cheapest model that will get the task right.

| Role | Model |
|------|-------|
| Orchestration/Planning | Opus (main) |
| Heavy / multi-file integration (e.g. rewiring a large delivery file) | Opus |
| Code with logic, branching, integration, or "match the real code shapes" judgment | Sonnet 4.6 |
| Well-specified boilerplate (data structs, enums, WS message types/payloads, repo stubs, mechanical edits where the plan gives complete code) | Haiku 4.5 |
| Code Review / Critique | Sonnet 4.6+ |
| Exploration / read-only / commands | Haiku 4.5 |

Haiku is preferred for well-specified boilerplate — it is fast, cheap, and reliable when
the spec is complete. Escalate to Sonnet the moment a task needs branching logic, multi-file
integration, correctness reasoning, or adapting to real code shapes. Use Opus for planning
and heavy integration. When genuinely unsure between Haiku and Sonnet, prefer Sonnet.

## Commands

**Prefer CI over local runs** (saves tokens). Local only for TDD iteration or debugging.

```bash
# CI (default):
gh run list --workflow=ci.yml --limit=1   # check status
gh run view <run-id> --log-failed         # failure logs

# Local (when needed):
go test ./...                                         # all tests
go test -tags=integration ./internal/gateway/pg/...   # integration tests
make build / make dev-api / make dev-game   # dev-* usa air (hot reload); run-dev sem hot reload
make migrate-up / migrate-down / migrate-create name=X
go run ./cmd/devseed   # mesa de teste local: mestre + 2 jogadores com senha conhecida (docs/dev/seed.md)
```

## Scoped Instructions

Context-specific content lives in `.github/instructions/` (loaded only when relevant):
- `domain-map.instructions.md` — entity paths and current state (when working on `internal/`)
- `docs-workflow.instructions.md` — documentation maintenance rules (when working on `docs/`)
- `glossary.instructions.md` — EN↔PT-BR terminology (when working on `docs/game/`)
- `integration-tests.instructions.md` — test patterns, helpers, DB setup (when working on `internal/gateway/pg/`)
- `gateway-conventions.instructions.md` — SQL/repository patterns (when working on `internal/gateway/`)
- `game-server.instructions.md` — MatchSession, Room/Client/Hub pattern, message routing (when working on `internal/app/game/`)

## Sheet assembly is mirrored in the front

The front (HxH_RPG_Environment_React, `src/features/sheet/engine/`) re-runs the sheet
assembly in TypeScript for the live preview on create/edit. The back stays the source of
truth. Any change to formulas, coefficients, cascades, classes or `AssembleCharacterSheet`
makes `TestSheetParityFixtures` fail until you regenerate
(`go test ./internal/app/api/sheet/ -run TestSheetParityFixtures -update`); then sync the
front (`npm run sync:sheet-fixtures`) and fix its engine if its parity test fails. See
`docs/dev/character-sheet/factory.md` ("Paridade com o front").

## Known Issues

**Motor de batalha — Fases 1 a 5 do motor implementadas**; as fases 6 a 8 do combate no front
(fechamento, reações, regência) trouxeram os pacotes de back descritos abaixo. Ver `docs/dev/match/combat-engine.md`; o que ainda está oco, em
`docs/dev/match/flows/05-lacunas.md` (por que foi decidido:
`docs/superpowers/specs/2026-08-16-combat-engine-design.md`).
Uma coisa parece lacuna e é **deliberada**:

- O **cálculo** do turno aberto é do mestre: `resolution_updated` vai só a ele até o turno
  fechar; liquidado, vai à mesa projetado por destinatário (dois eixos, tempo × classe — ver
  `docs/dev/api/match-combat-ws.md` §6).

**HP ao vivo existe** desde a dívida P2 (documento mestre do front, §4.10): o fechamento de turno — pelos três verbos — emite
`character_hp_changed` com o HP aplicado, o máximo da barra e a variação.
O ajuste de Vida usa a mesma mensagem (`broadcastHpChanges` em `room.go`).
`vitalAccessLocked` protege esse aviso, `match_full_state.vitals` e
`character_vitals_updated`. Mestre e dono veem tudo. Um terceiro precisa de
`set_vital_viewers` e de visão. Ele recebe Vida e Stamina ou Vida e Aura.
Ver `docs/dev/api/match-status-effects.md` e `docs/dev/api/match-combat-ws.md` §5.

**Cancelar ação existe** (spec 2026-10-10): `cancel_action` tira da fila uma ação ainda não aberta; quem declarou cancela (o NPC é do mestre); nada é devolvido, e a cancelada é gravada em `cancelled_actions` pela regra das master actions (com turno aberto, no fechamento dele). Ver `docs/dev/api/match-combat-ws.md`.

**Deferred to Phase 4 (reações):**
- Reaction visibility — **feito** (Fase 7, pacote de back): a reação vai à mesa projetada em `reaction_opened` e na reconexão; o cálculo continua do mestre até o fechamento.
- Initiative handling in `ChangeMode`
- `Turn.createdAt` — **feito** (status-effects PR 2, Task 15b): a sessão carimba a abertura real do turno (`Turn.GetOpenedAt`, relógio da sala, µs) e de cada reação (`actions.opened_at`, NULL = nunca aberta); `turns.created_at` é a abertura. Linhas gravadas antes ficam com o `finished_at` como `created_at`.
- No Attack mapping in `buildMasterAction` — decided, not pending (spec 2026-09-27 §2, B9): the master attacks through an NPC with `enqueue_action`; `enqueue_master_action` refuses an `attack` key outright. A master attack as an environment effect (a trap) is future work. Move maps only `position` — it is the master's drag (spec 2026-09-27 §4.3)

**Fechamento da Fase 6 — pacote de back (B1–B16, spec 2026-09-27):**
- **O tabuleiro é do servidor.** `match_boards` guarda um retrato por partida (peças, paredes,
  grade, `bg` — `NULL` = sem fundo, congelado como a grade); `player_memories` guarda o fog explorado. A `Room`
  carrega (`loadBoard`) quando nasce e, em lobby, a cada conexão do mestre; qualquer conexão (jogador também) tenta de novo enquanto a sala não tem tabuleiro agora e a última carga falhou, e quem ainda não encontra recebe `board_unavailable` (o jogador só repassa o mapa aos demais se der certo, e nunca o `match_full_state`). Grava em dois
  pontos, os dois serializados por `persistMu`: o fechamento de turno (`persistClosedTurn`, na
  transação do `PersistTurnClose` — ver abaixo) e `persistBoard`, no `start_match` e — entre
  turnos — nas master actions de peça e na interação/revelação de parede. **Dentro de um
  turno aberto nada é gravado antes do fechamento** (dono do produto, 2026-10-01): nem o
  tabuleiro (`persistBoardOutsideTurn`) nem as master actions nem o que cada jogador viu do
  movimento aberto, que a `Room` guarda por turno (`turnWrites`, `turn_writes.go`). O
  fechamento grava turno, master actions, vereditos de movimento/pouso (o `GET /history` mostra
  o `move` como cada um o viu ao vivo) e tabuleiro+fog numa transação só (`PersistTurnClose`;
  os três verbos não chamam `persistBoard`). Um reinício no meio do turno o perde inteiro, de propósito.
  **Um comando do mestre, uma transação** (dono do produto, 2026-10-02): o HP que o fechamento
  aplica também vai nela (`TurnCloseData.StatusBars`, copiado sob `r.mu` em `persistClosedTurn`),
  e, quando o mesmo `open_next_action` acaba o round, o fim dele e o round seguinte
  (`TurnCloseData.NextRound`; sem turno fechado, `PersistRoundClose`, uma transação só deles).
  Os casos de uso de fechamento e o `CloseRoundUC` não fazem I/O nenhum. Uma gravação que falha
  se cura na próxima que dá certo (`internal/app/game/unwritten.go`): fichas e fins de round não
  gravados vão na transação seguinte. Fora disso:
  `change_round_mode` (do round, entre turnos) e inscrição de NPC.
  `map_state_sync` deixou de escrever: é aceito, ignorado, e responde só ao remetente.
  `RoomDeps` (`internal/app/game/room_deps.go`) concentra toda dependência externa da `Room`.
- **Escape = esquiva E movimento.** `Avoided = dodgePassed && movePassed` (spec B13):
  `movePassed` compara `Move.FinalSpeed` ao acerto do atacante; `dodgePassed`, o `Dodge.Total`.
  Falhando qualquer um dos dois, o golpe é lido como se o alvo tivesse ficado. Nenhum escape
  desloca na abertura da reação — só no fechamento, por `applyClosedEscapes`; se falhou, o
  mestre escolhe onde a peça cai pelo `edit_action.escapeLanding`, guardado no `Turn`. Ver
  `docs/dev/match/combat-engine.md` ("O escape: esquiva e movimento").
- **Master actions têm tabela própria (`master_actions`), não `actions`.** O ator de uma master
  action é o mestre (usuário), não um `character_sheets`, e ela acontece fora de turno — as duas
  colunas de `actions` (`actor_uuid` → ficha, `turn_uuid NOT NULL`) teriam que afrouxar e toda
  leitura teria que filtrar um tipo do outro. Gravada no instante em que é aplicada (com turno
  aberto, no fechamento dele, na transação do turno), com a projeção (`master_action_viewers`) do que cada
  jogador viu dela ao vivo. Decisão do dono do produto, spec §4.8.
- **A condição do mestre é lida em toda rolagem que a resolução usa** (Fase 8, spec
  2026-10-09): acerto, dano (só o ajuste; viés recusado), esquiva, Evasion das fechadas, aparo,
  defesa padrão (portador `Action.DefaultDefense`, fora do wire) e o `moveSpeed` das fugas.
  `speed` entra no saldo do repelir. Na finta, `feint` e `speed` editam o mesmo teste, que é a CD da Visão do alvo: muda a brecha, a margem e a próxima vez. O `moveSpeed` da própria ação não muda o desfecho do turno aberto. Condição zerada é "sem condição". Ver `docs/dev/match/combat-engine.md` ("A edição do
  mestre").
- **Contra-ataque** (23/12/2026). Consulte a resposta pela ficha e pelo golpe
  (`SeatedForParent`, `ReactToID`). O atacante original pode ter várias no mesmo turno.
  Uma edição pode converter o mesmo golpe de repelir em contra-ataque e de volta.
  Preserve dados, custos e respostas suspensas. Para efeitos por golpe, considere
  também `TurnResolution.Counterattacks`. Ver `docs/dev/match/combat-engine.md`.
- **A reação padrão é uma reação** (dono do produto, 2026-10-12). Ao abrir o turno, a sessão
  senta uma `ReactDefault` (esquiva por reflexo + defesa padrão, passivas) para cada personagem
  que o ataque nomeia (`seatDefaultReactions`); o mestre a edita e pode abri-la, e o que o alvo
  manda a substitui (`Turn.ReplaceSeated`; declarar `default` herda dados e edições). Não segura
  o `close_turn` nem aparece em `ownReactions`. **Reação não aberta entra no cálculo**, depois
  das abertas (`buildChainOrder`); `nothing` nunca precisa ser aberto nem segura o `close_turn`,
  mas o mestre pode abri-lo para posicioná-lo na cadeia. **Viés do mestre num teste passivo o
  torna rolado**, e o da troca do sistema também (P2: vantagem = melhor entre o dado e o valor
  base, desvantagem = pior; o dado cai na primeira leitura com viés — `deriveCheck` nas
  velocidades, `TurnResolution.DiceShort` + `ResolveTurn` nos testes da resolução; o valor base
  vai em `match_full_state.passiveValue`). **Repelir quem o ataque da fila mirava não é troca**
  (`keepsQueuedIntent`: `sameBlowAsQueued`, ao lado do `sameMoveAsQueued` das fugas). **O
  mestre edita ação na fila** (só condições; `targetIds`/`skills` recusados — ver o
  comentário em `ApplyMasterAction`); `speed` editada reordena a fila, e cancelar/consumir
  descarta as edições (`discardEdits`). Spec
  `docs/superpowers/specs/2026-10-12-default-reaction-and-queue-edits-design.md`.

**Relógio da história existe** (spec 2026-11-08): `clock_changed`/`set_clock`/`end_match` etc. Coisas que parecem lacuna e são deliberadas: tempo da história é **ingênuo** (string sem fuso; o front nunca usa `Date`); `clock_changed.kind: "end"` existe na struct mas o servidor não o emite (o fim vai em `match_ended` + fechamento 4002); `pause_clock` com o relógio já parado não responde nada; `get_combat_summary` não exige hora definida. Partida encerrada = `gameEndAt` (`Match.IsFinished()`), não `storyEndAt`. Ver `docs/dev/api/match-clock.md` e `docs/dev/match/clock.md`.

**Efeitos de status — fases 1, 2 e 6** (spec 2026-11-15; planos 2026-11-17 e 2026-11-24). O mestre aplica/edita/remove (`apply_status_effect` etc.), `status_effects_updated` vai por destinatário e a sessão os guarda (a sala decide quando gravar: fora de turno na hora, dentro com o fechamento, falha cura na próxima gravação ou no `end_match`). Coisas que parecem lacuna e são deliberadas: **a fase 2 faz os efeitos pesarem nas rolagens** (`statuseffect.RollEffectOf`: vantagem/desvantagem, penalidade, falha automática, G1, Caído/Guarda aberta; um nível de viés = um dado extra, `RollAttempts{Primary, Extra}`; o crítico mora em `match.MatchRules`; `Derive`/`Resolve` nunca rolam — a sessão completa só os dados que faltam, uma vez, e todo comando que muda um viés resolve sob a trava de escrita) e traz a **morte** (HP abaixo do mínimo da barra → `dead`, aplicado pelo sistema no fechamento do turno, só desfeito pelo mestre com `remove_status_effect.hp`; `dead_at` só no fim da partida); **continuam fora**: teste automático de resistência e de equilíbrio (a Recuperação e o dano por round entraram na fase 3 dos testes, PR 2, mais abaixo), asfixia/Fadiga, "não usa habilidades" (Nen); a desvantagem de escape do Caído/Guarda aberta é **provisória** até o redesenho do movimento; fora do que a fase 3 dos testes (PR 2) tira — o efeito que zera numa cobrança ou num tratamento e o Preso por coisa vencido —, o sistema só remove um efeito sozinho num caso: **a Guarda aberta no fim da batalha** (`change_round_mode` de `Race` para `Free`; não é desfazer; só entre turnos, gravada na hora — `endBattleStatusEffectsLocked`); `skills[].rollCheck.result` é derivado mas nada o lê para desfecho; o jogador **fica com o último estado visto** quando o personagem sai da visão (o servidor não manda "deixou de ver"); `npc_added` e a lista de NPCs vão **só ao mestre** e as barras são **por jogador** (névoa + Escondido); a reação padrão sentada segue os status (`nothing` quando não pode reagir) e seus sinalizadores de passiva não são persistidos; uma ficha viva em duas salas guarda duas memórias (última gravação ganha). **Histórico de status e Escondido (PR 2)** — o que fica de fora de propósito: a revelação do mestre (`POST …/status-effects/{id}/reveal`) é **para todos** (por jogador é futuro) e **não tem push de WS** (o front relê `/history`); um efeito aplicado antes do PR 2 não tem evento e não pode ser revelado (404); desfazer no turno só devolve as ações da fila que o status cancelou e as reações não abertas que ele trocou com `restoreCancelledActions` (revalidadas; ações no mesmo lugar da fila e com as edições do mestre, em `action_restored`, nunca em `action_enqueued`; reações com o mesmo id e lugar, em `reaction_restored`, nunca em `reaction_attached`; recusa vira `restore_refused` ao mestre), e depois do fechamento não há volta; a âncora viva (`turnActionId`) é só do mestre; um jogador que só estava de fora por um Escondido desfeito no turno não vê aquele evento (falha fechada); um evento fora de turno num round que nunca virou linha (reinício antes de garantir a linha) sai do histórico com log; a revelação é carimbada pelo relógio da API e os eventos pelo do jogo (uns ms de diferença podem deixar descoberto um evento logo depois do clique); o registro do Escondido (`action_concealments` e `action_viewers`) é lista de permissão — quem não foi nomeado no instante, inclusive quem não era da sessão, fica de fora até a revelação. Cadeia de trava: `persistMu` → `r.mu`; `end_match`, `change_map` e, desde a fase 3 dos testes (PR 2), `persistClock` seguram `clockPersistMu` → `persistMu` → `r.mu` (nada que segura `persistMu` toma `clockPersistMu`; o `change_map` vem de `transitionMu` para escrita, e os outros comandos e o tick do tempo real o seguram para leitura). O jogador recebe cards de NPC (`npc_cards`: nome, avatar e dono) por um livro por conexão, conferido em `Client.SendMessage`, nunca de um NPC Escondido para ele, e o REST de participantes não lhe dá NPC algum (só o mestre os recebe). Ver `docs/dev/api/match-status-effects.md` e `docs/dev/match/status-effects.md`.

**Testes de perícia — fase 1** (spec 2026-12-06, §16; plano 2026-12-08). O mestre pede um lote (`request_skill_test`), o dono de cada personagem rola o seu (`roll_skill_test`, os dados caem no servidor e **nunca re-rolam**), o mestre decide a troca de perícia (`decide_skill_test_swap`) e conclui (`conclude_skill_test_batch`, "Rolar por quem falta" gravado por mestre); `skill_test_batch_updated` vai por destinatário e o lote mora na sessão, gravado como retrato pela regra da casa (fora de turno na hora, com turno aberto no fechamento, falha cura na próxima). Quem lê cada teste é fixado **no pedido** (`skill_test_viewers`, com `granted_at`), e `skilltest.ViewFor` é o único corte por modo (WS e histórico). A falha aplica status (o que já existe é pulado), dano com a defesa passiva (D7) e a morte pelo mesmo caminho de status. Coisas que parecem lacuna e são **deliberadas**: a corrente na ação e na reação, o patamar do 10 e a finta **entraram na fase 2** (parágrafo seguinte); os testes automáticos, as saídas dos status e o atordoamento depois do dano **entraram na fase 3, PR 2** (abaixo); **continuam fora** dado físico/digitado, tempo-limite, editar um pedido enviado (só a decisão da troca ajusta CD e viés), cancelar o lote e revelar um teste a todos; um lote aberto no fim da partida **não** é concluído (D11); **o histórico lê `granted_at`** (`skilltest.SeesInHistory`, a regra única de lotes e correntes: o leitor conta se `granted_at <= resolvedAt` do teste) e manda `autoFailedBy: []` ao jogador; o teste **secreto** de um PJ é rolado pelo sistema no pedido (o jogador não o recebe, então não há clique). Ver `docs/dev/api/match-skill-tests.md` e `docs/dev/match/skill-tests.md`.

**Testes de perícia — fase 2** (spec 2026-12-06 §5 e §17; plano 2026-12-10, decisões T1–T15). O jogador manda `tests`/`chain` junto da ação ou da reação (`enqueue_action`/`attach_reaction`; os dados caem no envio); o mestre muda, tira, acrescenta e reordena (`edit_chain_test`, `remove_chain_test`, `add_chain_test`, `reorder_chain`); `action_chain_updated` vai por destinatário. A corrente mora na sessão (`skilltest.Chain` + `Walk`, puro), a ação só carrega `action.ChainEffect`, e ela acontece quando o mestre abre a ação. Coisas que parecem lacuna e são **deliberadas**: **a finta** usa o próprio teste como velocidade e um acerto falso independente. A leitura do alvo se conserva (`feint_perceived`). A diferença passa para a sequência, e a Guarda particular da finta fica fora dos status públicos. `skills[]` do `enqueue_action` é **legado** e fora da corrente; **a fila perde a corrente no reinício**, como perde a fila e o turno aberto (a corrente grava com o fechamento do turno; `happened`, a Guarda posta pela corrente e `WasBroken` não são gravados); **"cada parte na vez da sua barra" está fora** (spec §17.9: depende das duas barras; a corrente é uma lista na ordem do toque); o sistema só põe a **Guarda aberta** na queda corporal ou na falta de 10 da Carga (Caído e dano ficam com o mestre); **negar** (tirar o único teste de uma ação só de teste na fila) **não devolve a barra** (`cancelled_actions.denied`); um teste acrescentado no turno aberto **não muda a barra já cobrada**; a **CD oculta** (dono, 2026-12-23) só esconde a falta de um teste que falhou por menos de 10, com os totais que a levam, para todo leitor que não a vê (`ProjectChainFor`, `HidesFinalTotal`; dados, críticos e dano ficam); o `effect` da corrente é **só do mestre** e **não é gravado** (o histórico do mestre não o tem); o movimento que a corrente pulou **na abertura** sai do `turn_opened`/`openTurn` do jogador (o mestre fica com `move` + `effect`; vale o valor da abertura, `Chain.MoveSkippedAtHappen` — a peça não volta nem anda depois); os `steps` do jogador só levam os testes que ele lê (`ProjectChainFor`); a declaração do dono é fixada na chegada (`Chain.Declared`); o card "configurando a reação" não é gravado nem segura o `close_turn`; os leitores de um teste da corrente são fixados uma vez (`ViewersFixed`, em memória); a ordem de reordenar na reação só leva testes. **Conhecido e adiado:** `TakeChainHappening` precisa ser drenado pela sala depois de todo comando que anda a corrente (há o `defer drainChainsAfterCommand`); um perceptor sem linha mantém `steps` velhos se a corrente sai da sessão. Migrações `20261212000000` e `20261212000001`: um banco que aplicou o nome antigo `20261210000000` precisa ser acertado à mão em `goose_db_version`. Ver `docs/dev/api/match-skill-tests.md` §16 e `docs/dev/match/skill-tests.md` ("Fase 2").

**Furtividade e percepção — fase 5.** As tentativas entram pela fila. A sala resolve a percepção por ficha e congela quem viu cada fato. `perception_observations` guarda as comparações privadas e `perception_grants` os leitores escolhidos na partida. A lista do Escondido com CD muda por `set_perception_viewers`. A revelação pública do passado continua separada. Ver `docs/dev/match/skill-tests.md` e `docs/dev/api/match-skill-tests.md`.

**Visibilidade no histórico — fase 5.** As migrações `20261226001100` e `20261226001101` separam os leitores dos dados da ação, do efeito, do evento e do movimento. Escondido preserva a lista do instante, demais status usam a última lista entre partidas. Revelar compacta leituras cobertas, inclusive em gravações atrasadas, sem liberar testes ou âncoras ocultas. Ver `docs/dev/api/match-history.md`.

**Testes de perícia — fase 3, PR 1** (plano 2026-12-13, decisões D1–D8; regras na página viva `docs/game/combate/efeitos-de-status.md`). O pacote de status de 2026-12-13 e o Preso: `disadvantage` é **número de níveis** (0–10, padrão 1; era `bool`) no sentido prejudicado, no Debilitado e no Lento; o **Lento** pesa nos testes de Agilidade e Celeridade (`Scope.Attributes`, `AttributeOfSkill`), não mais na velocidade de movimento por penalidade; `intensity` substitui o `hpPerRound` (×10, padrão 10) nos quatro da família da Vida; o **Preso** é por personagem (`holderId`) ou por coisa (CD fixa `{value}`/`{dice}`, rolada uma vez por `RollStatusDifficulty`, com `difficultyDisplayMode`; o jogador só vê a CD no `explicit`, corte único em `statuswire.ForPlayer`); `bringAlong` deixa o Inconsciente não trazer o Caído; `releaseSuggested` (só o mestre) avisa "Soltar" quando quem segura fica Atordoado/Inconsciente, Caído, Morto ou sai da casa vizinha — o sistema nunca solta. A migração `20261213000000` converteu os parâmetros gravados (efeitos, eventos, status das falhas). Coisas que parecem lacuna e são **deliberadas**: o Lesionado por parte, o que roda por round e a saída do Preso por coisa chegaram no PR 2 (parágrafo seguinte); a fase 5 protege `holderId` e `controllerId` no histórico conforme a percepção no evento. Ver `docs/dev/api/match-status-effects.md` ("Mudanças da fase 3, PR 1") e `docs/dev/match/status-effects.md`.

**Testes de perícia — fase 4, PR 4** (L13–L15). Golpe carregado usa `tests[].chargePoints` em `Charge`, último teste antes do ataque corpo a corpo. O atraso afeta só a fila. A falta reduz acerto e bônus, abre a Guarda a partir de 10 e deixa o golpe sair. O teste sem pontos e o campo antigo `attack.charge` mantêm seu comportamento. Ver `docs/dev/api/match-skill-tests.md` e `docs/dev/match/combat-engine.md`.

**Testes de perícia — fase 4, PR 3** (L9, L11–L12). Para sair, `against` exige superar o novo Agarrar. No empate em round disputado, o mesmo vínculo só admite outra disputa no round seguinte. A ação de soltar usa `releaseEffectId`. Ambas removem o Preso na abertura e gravam no fechamento. Ver `docs/dev/api/match-skill-tests.md` e `docs/dev/match/skill-tests.md`.

**Testes de perícia — fase 4, PR 2** (plano 2026-12-22, L5–L10). O agarrão exige `attack.grab`. A esquiva empatada evita contato, o empate na disputa prende sem dano. Os dados condicionais ficam no turno. Só o esmagamento causa dano. Preso usa `holderId` no fechamento e preserva o vínculo existente. A migração `20261223000001` guarda a resistência da reação. Ver `docs/dev/api/match-combat-ws.md` e `docs/dev/match/combat-engine.md`.

**Testes de perícia — fase 4, PR 1** (plano 2026-12-22, L1–L4). Contra punho, uma Defesa bem-sucedida desconta o total do teste. O excedente volta depois do ajuste pelo crítico. A Defesa do atacante usa dados por alvo em `Turn.ReturnDefense`. A Tenacidade do atacante usa a soma líquida e a causa `hit`. A transmissão ao próximo alvo continua separada. Ver `docs/dev/match/combat-engine.md` e `docs/dev/api/match-combat-ws.md`.

**Testes de perícia — fase 3, PR 2: o que roda sozinho** (plano 2026-12-19, decisões E1–E15 e respostas do PO L1–L11; regras na página viva `docs/game/combate/efeitos-de-status.md`, "O tempo dos status", e em `docs/game/tempo.md`). 1 round de status = 1 s da história; uma marca por partida, **"cobrado até"** (`Clock.ChargedThrough`, no retrato do relógio), faz o mesmo tempo nunca ser cobrado duas vezes. O motor puro da sessão (`matchsession/charge.go`: `SimulateCharge`/`ApplyCharge`, `Refund`) cobra por segundo, na ordem da L4: perda de Vida pela intensidade com **reserva** (Sangrando, Queimando, Envenenado), a Cura de quem sangra desacordado e as recuperações (Atordoado, Paralisado, Atônito, sentido e Debilitado com `exit: recovery`), como **testes automáticos** (`OriginAutomatic`, `automatic_tests`); cada cobrança é uma linha do livro `status_ticks` (`internal/domain/statustick`, `internal/gateway/pg/statustick`). Caminhos: o round disputado contado que fecha (`CloseRoundWithCharge`), o salto do relógio, a troca de cena e a troca de mapa que move o relógio (prévia `clock_jump_preview` com perda de Vida; cada troca é **uma** cobrança `clock`; a do `change_map` vai na transação dele, `MapChangeData.Charge`, e nunca recua), o recuo (`clock_rewind_question`, devolver ou não) e o tempo real (ticker de 1 s, pausa `dying` 1 s antes da morte, `announce_dying`); o `end_match` não cobra. Também: o **atordoamento depois do dano** (`stun.go`; golpe e dano de teste, não a perda por round), **reaplicar soma** (Sangrando, Queimando, Envenenado, Atordoado → `edited`), editar a intensidade para 0 (sai com o último desconto), a saída do sentido/Debilitado (`exit`), o Lesionado por parte (`injuryLevels`) e a **corrente contra um status** (`against`: tratar; sair do Preso por coisa; `chain_against.go`). Uma cobrança é **uma unidade** de gravação (escritas, eventos com `tickId`, fichas, livro, testes, canceladas) levada inteira por todo gravador (`pgclock.WriteChargeTx`). Migrações `20261222000001` (livro, `charged_through`, `skill_tests.tick_uuid`) e `20261222000002` (`status_effect_events.tick_uuid`), renomeadas para ficar depois da `20261221174500` do #136 (o `goose up` sem `-allow-missing` recusa uma migração mais velha que a versão do banco); um banco que aplicou os nomes antigos (`20261219000000_status_ticks` e `20261220000000_status_event_tick`, ou `20261220000001_status_ticks` e `20261220000002_status_event_tick`) precisa ser acertado à mão em `goose_db_version`. Coisas que parecem lacuna e são **deliberadas**: **um comando de relógio grava a cobrança na hora mesmo com turno aberto** (exceção à regra da casa: a marca mora no retrato do relógio), com eventos sem `TurnID`, levando tudo o que está pendente menos o que é só do turno (`turnSheets`); no tempo real, um segundo em que algo aconteceu grava na hora, a marca sozinha vai com o checkpoint de 60 s, e a marca nunca é gravada à frente do livro; a morte pelo último desconto do Sangrando depois da Cura daquele segundo entra na hora, mesmo no tempo real (imprevisível sem rolar); um fechamento de turno que falha perde o teste do atordoamento do golpe (o Atordoado não); cobrança do relógio e Vida do turno na mesma ficha gravam a barra atual; o evento de relógio se perde quando uma cobrança pendente não pode ser gravada; a sobra da recuperação (só no round disputado) se perde num reinício; uma recuperação que falha sozinha trava pelo resto da cobrança; a prévia fica velha se o tempo real anda (o mestre pede de novo); os testes do golpe somem do histórico do jogador com o turno de um ator Escondido para ele, até o mestre revelar; **M-2:** o `clock_changed` de um comando de relógio ou da pausa do mestre que saiu pode chegar uma gravação de banco depois (o `persistClock` espera o `persistMu`). **Continuam fora:** a percepção por jogador (fase 5), Vitalidade/Cura de quem cai abaixo de 0 (a perda por round não as pede, L5). Ver `docs/dev/match/status-effects.md` ("Fase 3 dos testes, PR 2"), `docs/dev/match/clock.md` ("A cobrança dos status"), `docs/dev/match/skill-tests.md` ("Fase 3, PR 2") e os contratos `match-status-effects.md`, `match-clock.md`, `match-skill-tests.md`, `match-history.md`, `match-combat-ws.md` ("Mudanças da fase 3, PR 2").

**Testes de perícia — fase 3, PR 3** (PO, 2026-12-22). O Congelando pertence à Sobrevivência. `matchsession/freezing.go` processa a barra depois das recuperações. Cada mudança automática, inclusive em salto, fica ligada à cobrança por `tickId`. O recuo continua restrito à Vida e preserva a morte pelo frio. A volta integral com o Desfazer é futura. Migração `20261223000004`. Ver `docs/dev/match/status-effects.md` e `docs/dev/api/match-status-effects.md`.

**Repelir (23/12)** usa a velocidade da pendente consumida, com os mesmos dados e condição. O saldo é a margem contra o acerto menos a perda de velocidade de ação, inclusive no aparo. Golpe que entra não gera saldo.

**Modificadores do duelo** (dono e PO, 2026-12-19): o bônus do repelir, a penalidade do aparar e a reserva da esquiva fechada são do personagem que os ganhou (`LifetimeNextOwnAct`, `matchsession/duel_modifiers.go`). A ação ou reação que usa velocidade de ação gasta a penalidade e a reserva. A primeira espera que usa a penalidade ou o bônus do repelir também gasta esse ajuste, preservando a reserva da esquiva. O bônus do repelir lembra a arma (`Modifier.MadeWith`) e é **usado** só por um ataque ou repelir contra o repelido com a mesma arma, **mantido** pela finta e pelas reações neutras (padrão, esquiva, esquiva fechada, não fazer nada) e **perdido** por qualquer outro ato (`ModifierLedger.Act`, `match.OwnActOf`). Todos somem também quando o fluxo disputado para para ele (fim de round disputado em que podia agir e não agiu; fim da batalha, troca de cena, fim da partida). `open_next_action`/`pull_action` **fecham o turno antes de escolher**, para o bônus nascido no fechamento mudar a ordem. **Conhecido:** um reinício do servidor os perde, como perde as barras e a fila (nada disso é gravado). Ver `docs/dev/match/combat-engine.md` ("Até quando vale um modificador do duelo").

**Envios pendentes travam quando a sala para (não corrigido):** os `go func(){ r.broadcast <- … }()` (e `broadcastInOrder`) ainda sem leitor quando o `Run` sai ficam bloqueados para sempre — padrão anterior ao relógio, mais frequente com ele (`clock_changed` em quase todo comando do mestre).

**Pendente de configurações de campanha/partida:**
- `fog_mode` (`live` | `explored`) é persistido em `maps.fog_mode` e honrado por
  `FilterMapState`, mas nenhum endpoint REST o expõe e `room.go` hardcoda `explored`.
  Será uma configuração de **partida**, escolhida pelo mestre (dono, 2026-08-06) — a resolução
  `partida ?? mapa ?? explored` já existe (`MatchRules.ResolveFogMode`, ver
  `docs/dev/match/combat-engine.md`), mas ninguém a chama: persistência e REST da regra são
  fatia própria. **Não remover** `FogMode`: isso eliminaria o modo `live` (regra de jogo em
  `docs/game/combate/paredes.md`, "Visão"). Por que foi decidido: spec do refactor do mapa
  (repo do front), §3.
