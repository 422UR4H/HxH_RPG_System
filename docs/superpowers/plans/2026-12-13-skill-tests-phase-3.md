# Testes de perícia — Fase 3 (back): as saídas dos status e o pacote de 2026-12-13 — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a fase 3 do spec dos testes (§10: as saídas dos status, o atordoamento depois do dano, o
tempo fora do round) e o pacote de status de 2026-12-13 (níveis de desvantagem, o Lento novo, "traz
junto"). Só o back, com o contrato.

**Architecture:** dois PRs no back.
- **PR 1 (este plano, Tarefas 1–6):** o pacote B e o Preso. Muda só a **forma** dos efeitos e o que
  pesa nas rolagens: `disadvantage` vira número de níveis (1–10), o Lento passa a pesar nos testes de
  Agilidade e Celeridade, o `apply_status_effect` aceita não trazer o Caído, o Preso guarda "por
  personagem" (quem segura) ou "por coisa" (a CD fixa, com o modo de mostrar), e a intensidade
  substitui o `hpPerRound` (só o número; nada é descontado ainda). Nenhum relógio, nenhum round novo.
- **PR 2 (esboço no fim, Tarefas 7+):** o que roda sozinho — dano por round com barra e reserva,
  recuperações, atordoamento depois do dano, o tempo fora do round. **Espera as respostas das
  lacunas L1–L11** (fim deste plano): não começa antes.

**Tech Stack:** Go 1.23, pgx, goose, WebSocket (`internal/app/game`).

**Fonte das regras:** a página viva `docs/game/combate/efeitos-de-status.md` (em conflito, ela vale;
nada da seção "Em construção"). Por quê: `docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md`
§10, §12, §16 (L3) e `2026-11-15-status-effects-design.pt-br.md` §5.3, §6, §7, §10.

**Branch:** `feat/skill-tests-phase3` (de `main` em 49728f14), worktree `.worktrees/skill-tests-phase3`.

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Leitura; lacunas L1–L11 listadas ao dono | feito |
| 1. Contrato do PR 1 (docs/dev/api) + push | feito (2ff92862) |
| 2. Domínio: níveis, Lento, intensidade, Preso, "traz junto" | feito (bacf8488) |
| 3. Banco: migração dos parâmetros gravados + gateway | feito (94a8bc70) |
| 4. Fio, sessão e caso de uso: CD rolada, quem segura, corte do jogador, `bringAlong` | feito (52dfa971) |
| 5. Sala: `releaseSuggested` (o aviso "Soltar") | feito (9052892b) |
| 6. Docs vivos, verificação, PR 1 | docs feitos; verificação e PR em curso |
| 7+. PR 2 (esboço) | espera L1–L11 |

## Global Constraints

- Código (identificadores, títulos de teste) em **inglês**; comentários, mensagens ao usuário e docs
  em **português**. `error.message` é frase em português (`errtext.Wrap`), nunca `err.Error()`.
- Wire em **camelCase**, tags manuais. Contrato é a fonte da verdade para o front: se o código
  divergir, conserte um dos dois no mesmo commit.
- **Os dados caem uma vez**: a CD rolada do Preso rola quando o mestre a define (aplicar ou editar
  com `dice`) e fica até ele editar (spec §3.5).
- Cadeia de travas: `persistMu` → `r.mu`. A sessão não tem trava; quem chama segura `r.mu`.
- Ao commitar, adicionar arquivos **pelo nome**. `go vet ./...` e `go vet -tags integration ./...`
  antes de cada commit que toca `internal/`.
- Comentários e TODOs do dono não se apagam; o que a mudança torna falso é corrigido no mesmo commit.
- Testes: `testing` padrão, table-driven, pacote `_test`. Gateway com teste de integração
  (`go test -tags=integration -p 1 ./internal/gateway/pg/...`; local: `set -a && . ./.env && set +a
  && export TEST_DATABASE_URL="postgres://$PG_DB_USER:$PG_DB_PASS@localhost:5432/hxh_rpg_test?sslmode=disable"`).
- Fora do PR 1: o **Lesionado** continua com 1 nível (lacuna L8); o Congelando não tira Vida; nada
  roda por round.

## Review Focus

1. **Dado gravado no formato antigo:** um efeito, um evento de histórico ou uma falha de teste
   gravados com `hpPerRound`, `disadvantage: true` ou o `penalty` do Lento voltam corretos depois da
   migração (Sangrando 1 → intensidade 10; `true` → 1 nível; Lento → 1 nível, sem penalidade).
   Teste de integração na Tarefa 3.
2. **A CD do Preso vaza:** o jogador recebe `difficulty` **só** no modo `explicit`, nunca os dados
   (`dice`/`rolled`), nunca o `difficultyDisplayMode`; o histórico (REST) faz o mesmo corte. Teste na
   Tarefa 4.
3. **Quem segura escondido:** um jogador para quem quem segura está Escondido não recebe
   `holderId` (como o `controllerId`). Teste na Tarefa 4.
4. **Nível alto vira dado:** um Debilitado com 3 níveis põe 3 níveis de viés (3 dados a mais) e
   cancela com vantagens, um a um; o teto de 10 continua valendo. Teste na Tarefa 2.
5. **O Lento no lugar certo:** pesa em Rapidez, Aceleração, Freio, Ligeireza, Repelir, Finta e nos
   testes de atributo Agilidade/Celeridade; **não** pesa em Reflexo, Precisão, Furtividade, Acrobacia.
   Teste na Tarefa 2.

## Decisões do tech lead (vão para "Decisões tomadas" no PR)

- **D1. `disadvantage` vira inteiro de 0 a 10** no fio e no banco (era `bool`). Por quê: os níveis
  são o mesmo campo; dois campos (`disadvantage` + `levels`) divergiriam. O front ainda manda `bool`
  até o PR dele: `true` é recusado (`invalid_payload`). Projeto pré-produção; o front começa
  2026-12-14 lendo este contrato.
- **D2. O Lento migra para `disadvantage: 1`** (o `penalty` antigo não tem equivalente em níveis; o
  padrão é 1). O Lento não aceita mais `penalty`.
- **D3. `intensity` substitui `hpPerRound`** nos quatro da família (inclusive o Congelando, que a
  página viva já descreve com intensidade) e a migração multiplica por 10 (mesmo ritmo: 1 de Vida por
  round = 10). Padrão 10, mínimo 1 neste PR; o 0 (sair com o último desconto) chega no PR 2.
- **D4. Preso:** `by` = `"character"` | `"thing"`, padrão `"thing"` (os Presos gravados antes viram
  "por coisa"). Por personagem: `holderId` obrigatório, personagem da sessão, não o próprio preso.
  Por coisa: `difficulty` opcional (ausente = não definida, como os pontos) no formato do pedido de
  teste (`{value}` ou `{dice}`), e `difficultyDisplayMode` = `explicit` | `afterRoll` | `hidden`,
  padrão `afterRoll` (o `secret` dos testes não serve a um status que a mesa vê).
- **D5. A CD do Preso para o jogador:** só no modo `explicit`, só `{ value }`. Os modos `afterRoll` e
  `hidden` dependem da tentativa de sair, que é a lacuna L1; até lá o jogador não vê a CD.
- **D6. O aviso "Soltar" é um campo do efeito, não uma mensagem:** `releaseSuggested` (só o mestre)
  lista o que aconteceu com quem segura: `stunned` (Atordoado ou Inconsciente), `prone`, `dead`,
  `movedAway`. Chega em `status_effects_updated` quando muda e vem no `match_full_state`. Por quê:
  um aviso solto se perde na reconexão; como campo, a tela do mestre o reencontra, e a transição de
  vazio para cheio é o gatilho do aviso. O sistema nunca solta sozinho.
- **D7. "Se afasta" = a peça de quem segura deixa de estar numa casa vizinha da do preso.** Sem
  tabuleiro ou sem peça de um dos dois, não há `movedAway`. (A conferir pelo dono no PR.)
- **D8. "Traz junto" no fio:** `bringAlong`, um mapa `tipo → bool` no `apply_status_effect` (e no
  status da falha de um teste, que tem o mesmo formato). Ausente = traz tudo. A chave tem de ser algo
  que esse tipo traz (hoje só `unconscious → prone`); outra chave = `status_effect_invalid`.

---

## Mapa de arquivos (PR 1)

| Peça | Arquivo |
|---|---|
| Domínio | `internal/domain/statuseffect/effect.go`, `normalize.go`, `piece.go`, `roll_effect.go`, `set.go`, `difficulty.go` (novo) |
| Banco | `migrations/20261213000000_status_params_levels.sql` (novo), `internal/gateway/pg/statuseffect/repository.go`, `events.go`, `internal/gateway/pg/skilltest/codec.go` |
| Fio | `internal/app/wire/statuswire/effect.go`, `internal/app/wire/skilltestwire/skilltestwire.go`, `internal/app/game/message.go` |
| Sessão e caso de uso | `internal/domain/match/matchsession/status_effects.go`, `skill_tests.go`; `internal/application/match/status_effects.go`, `skill_tests.go` |
| Sala | `internal/app/game/status_effects.go`, `sight.go` |
| Docs | `docs/dev/api/match-status-effects.md`, `match-skill-tests.md`, `match-history.md`; `docs/dev/match/status-effects.md`; `docs/game/combate/efeitos-de-status.md`; `AGENTS.md`; `docs/documentation-map.yaml` |

---

### Task 1: Contrato do PR 1 (o orquestrador)

**Files:** `docs/dev/api/match-status-effects.md` (§1, §4, §5 `apply_status_effect`, §6 "O que pesa",
§8 exemplos e campos, §10), `docs/dev/api/match-skill-tests.md` (§9: o status da falha aceita
`bringAlong`; a CD rolada do Preso rola quando a falha vale).

- [ ] Escrever o contrato com D1–D8, marcando no topo "fase 3, PR 1".
- [ ] Commit + push da branch (o front lê a partir de 2026-12-14).

### Task 2: Domínio

**Files:** `internal/domain/statuseffect/{effect,normalize,piece,roll_effect,set}.go`, `difficulty.go`
(novo) e os testes de cada um.

**Interfaces (Produces):**
- `Params`: `Disadvantage int` (era `bool`); `Intensity int` (era `HPPerRound`); `RestrainedBy Restraint`;
  `HolderID *uuid.UUID`; `Difficulty *Difficulty`; `DisplayMode DifficultyDisplay`.
- `ParamsInput`: `Disadvantage *int`; `Intensity *int`; `RestrainedBy Restraint`; `HolderID *uuid.UUID`;
  `Difficulty *DifficultyInput`; `DisplayMode DifficultyDisplay`.
- `type Restraint string` — `RestraintCharacter = "character"`, `RestraintThing = "thing"`; `ParseRestraint`.
- `type DifficultyDisplay string` — `DisplayExplicit = "explicit"`, `DisplayAfterRoll = "afterRoll"`,
  `DisplayHidden = "hidden"`; `ParseDifficultyDisplay`.
- `type Difficulty struct { Value int; Dice []int /* lados */; Rolled []int }` (`difficulty.go`).
- `type DifficultyInput struct { Value *int; Dice []int }` + `func (in DifficultyInput) Roll(roll func(sides int) int) (Difficulty, error)`:
  `Value` **ou** `Dice` (os dois, ou nenhum → `ErrInvalidParams` "Escolha a CD por número ou por
  dados, não os dois." / "Informe a CD."); `Value` 0–999; `Dice` com lados em {4,6,8,10,12,20}, 1–10
  dados; rolado = soma. `Normalize` **não** rola: recebe `ParamsInput.Difficulty` já resolvido em
  `ParamsInput.RolledDifficulty *Difficulty` (ver abaixo) — o domínio fica puro.
  - Para isso: `ParamsInput.RolledDifficulty *Difficulty` é preenchido por quem tem dados (a sessão,
    Tarefa 4) a partir de `ParamsInput.Difficulty`; `Normalize` recusa `Difficulty != nil` sem
    `RolledDifficulty` (erro de programação → `ErrInvalidParams` "A CD não foi rolada.").
- `Draft.BringAlong map[Kind]bool` (nil = padrão: traz tudo).
- `func AttributeOfSkill(s enum.SkillName) enum.AttributeName` (em `roll_effect.go`; Quickness,
  Accelerate, Brake → Agility; Legerity, Repel, Feint → Celerity; os demais pelos grupos de
  `enum/skill_name.go`; "" → "").
- `Scope.Attributes []enum.AttributeName` (novo escopo); `Scope.MoveSpeed` sai (só o Lento o usava;
  `Test.MoveSpeed` fica).

**Regras de `Normalize`:**

| `kind` | aceita | padrão / faixa |
|---|---|---|
| `sense` prejudicado, `weakened` | `disadvantage`, `penalty` (+ `faces` no Tato) | `disadvantage` padrão **1**, faixa 0–10; `penalty` ≥ 0; ao menos um > 0 ("Deixe ao menos um nível de desvantagem ou informe uma penalidade.") |
| `sense` anulado | — | recusa `disadvantage`/`penalty` como hoje |
| `slowed` | `disadvantage` | padrão **1**, faixa 1–10; `penalty` recusado ("Esse efeito não tem penalidade.") |
| `bleeding` `burning` `freezing` `poisoned` | `intensity` | padrão **10**, ≥ 1 ("A intensidade precisa ser 1 ou mais.") |
| `restrained` | `by`, `holderId`, `difficulty`, `difficultyDisplayMode` | `by` padrão `thing`; `character` exige `holderId` e recusa `difficulty`/`difficultyDisplayMode`; `thing` recusa `holderId`; `difficultyDisplayMode` padrão `afterRoll` (só com `thing`) |

Fora da faixa 0–10: "A desvantagem vai de 0 a 10 níveis." (ou 1–10 no Lento: "O Lento vai de 1 a 10
níveis."). `holderId` igual ao próprio personagem é validado no `Apply`/`Edit` (o `Normalize` não
conhece o personagem): "Um personagem não segura a si mesmo." Rótulos novos em `fieldLabel`/
`foreignLabel` (`intensity`: "a intensidade"/"tem intensidade"; `by`: "o tipo de Preso"/"tem tipo de
Preso"; `holderId`: "quem segura"/"tem quem segura"; `difficulty`: "a CD"/"tem CD";
`difficultyDisplayMode`: "como a CD aparece"/"tem modo de mostrar a CD").

**Peças:** `penaltyPiece` usa `p.Disadvantage` como níveis (some `disadvantageLevels`). Lento:
`Piece{Kind: PieceTestPenalty, Scope: Scope{Attributes: {Agility, Celerity}}, Disadvantage: p.Disadvantage}`.
Família da Vida: `PieceLosesHP` com `Intensity` (renomear o campo da peça). Visão anulada e Tato
anulado continuam com 1 nível fixo. `RollEffectOf`: o escopo `Attributes` alcança o teste quando
`AttributeOfSkill(t.Skill)` (ou `t.Attribute`, no teste de atributo) está na lista.

**"Traz junto" (`set.go`):** `Apply` só acrescenta o Caído se `d.BringAlong[KindProne]` não for
`false`; uma chave que o tipo não traz → `ErrInvalidParams` "Esse efeito não traz <nome>." (`Draft.Validate`
ou no próprio `Apply`, antes de tudo). Expor `func BringsAlong(k Kind) []Kind` (hoje: `unconscious` →
`[prone]`) — o fio e os docs leem dela.

- [ ] **Testes (falham primeiro):** `TestNormalize` ganha os casos da tabela acima (padrões, faixas,
  campos estranhos ao tipo, `true` não existe mais); `TestRollEffectOf_Levels` (Debilitado físico com
  3 níveis no Acrobatics → `Bias -3`; sentido prejudicado com 2 níveis e penalidade 1 → `Bias -2,
  Penalty -1`); `TestRollEffectOf_Slowed` (tabela: Quickness, Accelerate, Brake, Legerity, Repel,
  Feint, atributo Agility, atributo Celerity → `Bias -1` com 1 nível e `-4` com 4; Reflex, Accuracy,
  Stealth, Acrobatics, Evasion → 0); `TestApply_BringAlong` (`{prone:false}` → só o Inconsciente;
  ausente → os dois; `{prone:true}` → os dois; `{stunned:false}` no Inconsciente → erro; `bringAlong`
  num `prone` → erro); `TestApply_RestrainedHolderSelf`; `TestDifficultyInputRoll` (soma, lados
  inválidos, os dois juntos, nenhum).
- [ ] Implementar; `go test ./internal/domain/statuseffect/...` passa.
- [ ] Corrigir os chamadores que quebram (`go build ./...`, `go vet ./...`) só no que é renomeação
  (`HPPerRound` → `Intensity`, `Disadvantage` bool → int); a semântica nova do fio é da Tarefa 4.
- [ ] Commit.

### Task 3: Banco — migração dos parâmetros gravados e gateway

**Files:** `migrations/20261213000000_status_params_levels.sql` (novo);
`internal/gateway/pg/statuseffect/repository.go` (`paramsRow`, `encodeParams`, `decodeParams`),
`events.go` (o retrato do evento usa o mesmo `paramsRow`); `internal/gateway/pg/skilltest/codec.go`
(`paramsBody` dos status da falha: mesmos campos novos, `bringAlong` no status).

**Interfaces:** `paramsRow` ganha `Intensity int "intensity"`, `Disadvantage int "disadvantage"`,
`By string "by"`, `HolderID *uuid.UUID "holderId"`, `Difficulty *difficultyRow "difficulty"`
(`{value, dice, rolled}`), `DisplayMode string "difficultyDisplayMode"`; some `HPPerRound`. Ao ler, `by`
vazio num `restrained` = `thing`.

**Migração** (Up e Down, em SQL puro sobre JSONB, nas **três** formas gravadas: `character_status_effects.params`,
`status_effect_events.snapshot -> 'params'` e os status da falha dentro de `skill_test_batches.body` /
`skill_tests.body` — o implementador confere com `grep` o caminho exato de cada JSON e se há outro):
- `hpPerRound: n` → `intensity: n*10`;
- `disadvantage: true` → `1`; `disadvantage: false` → chave removida;
- `slowed` com `penalty` → `{"disadvantage": 1}`.
- Down: o inverso (`intensity` → `hpPerRound` = `max(1, intensity/10)`; níveis ≥ 1 → `true`; Lento →
  `{"penalty": 1}`).

- [ ] **Teste de integração (falha primeiro):** `TestStatusParamsMigration` em
  `internal/gateway/pg/statuseffect/statuseffect_integration_test.go`: grava linhas no formato antigo
  por SQL cru (efeito, evento, lote de teste com falha), roda o `Up` desta migração (o helper do pgtest
  já migra tudo; o teste grava com `goose` na versão anterior, ou insere depois e aplica o SQL da
  migração — o implementador escolhe a forma que o `pgtest` permite e registra no commit) e lê pelos
  repositórios: Sangrando 1 → `Intensity 10`; sentido `true` → `Disadvantage 1`; Lento → 1 nível, sem
  penalidade; Preso `{}` → `RestrainedBy thing`. Ida e volta do formato novo (Preso por coisa com CD
  rolada, por personagem com `holderId`).
- [ ] Implementar; `go test -tags=integration -p 1 ./internal/gateway/pg/...` passa.
- [ ] Commit.

### Task 4: Fio, sessão e caso de uso

**Files:** `internal/app/wire/statuswire/effect.go` (entrada e saída), `internal/app/wire/skilltestwire/skilltestwire.go`
(status da falha), `internal/app/game/message.go` (`bringAlong` no payload de apply),
`internal/domain/match/matchsession/status_effects.go` e `skill_tests.go`, `internal/application/match/status_effects.go`,
`internal/app/game/status_effects.go` (projeção), histórico (`get_match_history` usa `statuswire`).

**Interfaces:**
- Fio de entrada (`statuswire.Params`): `disadvantage *int`, `intensity *int`, `by string`,
  `holderId *uuid`, `difficulty *{ value *int, dice []int }`, `difficultyDisplayMode string`. `hpPerRound`
  some (um front velho que o mande recebe `invalid_payload`: campo desconhecido → conferir se o decoder
  recusa campos desconhecidos; se não recusa, `hpPerRound` é ignorado e o padrão 10 vale — registrar
  qual dos dois no contrato).
- Fio de saída: `difficulty` do mestre = `{ value, dice?, rolled? }`; do jogador = `{ value }` só com
  `explicit`; `difficultyDisplayMode` e `releaseSuggested` só ao mestre; `holderId` cortado para o
  jogador que não percebe quem segura (o mesmo corte do `controllerId`, `statusSubjectLocked`/
  `hiddenFromLocked`).
- Sessão: `func (s *MatchSession) rollStatusDifficulty(in *statuseffect.ParamsInput) error` — se
  `in.Difficulty != nil`, rola pelo mesmo `RollSource` da CD do pedido de teste (`RequestSkillTests`) e
  preenche `in.RolledDifficulty`. Chamado em toda entrada que cria ou edita parâmetros: aplicar, editar
  e o status da falha de um teste (quando a falha vale).
- `holderId`: personagem da sessão (mesma validação do `controllerId`: "Quem segura precisa estar na
  partida.").

- [ ] **Testes (falham primeiro):** e2e da sala em `internal/app/game/status_effects_e2e_test.go`:
  `TestApplyRestrainedThingRolledDifficulty` (o mestre manda `{dice:[10,10]}`, recebe `value` = soma e
  `rolled`; editar com `{value: 18}` troca; editar sem `difficulty` a deixa não definida);
  `TestRestrainedDifficultyPlayerCut` (tabela: `explicit` → jogador recebe `{value}`; `afterRoll` e
  `hidden` → sem `difficulty`; nunca `dice`/`rolled`/`difficultyDisplayMode`);
  `TestRestrainedHolderHiddenFromPlayer` (quem segura Escondido para o jogador → sem `holderId`);
  `TestApplyUnconsciousWithoutProne` (`bringAlong: {prone:false}` → só o Inconsciente em
  `status_effects_updated`); `TestSkillTestFailureBringAlong` (a falha com Inconsciente e
  `bringAlong:{prone:false}` não põe o Caído); `TestDisadvantageBoolRefused` (`disadvantage: true` →
  `invalid_payload`). Caso de uso: `TestApplyRestrainedUnknownHolder` → `status_effect_invalid`.
  Histórico: o corte da CD do Preso vale no `GET /history` (um caso em `get_match_history_status_test.go`).
- [ ] Implementar; `go test ./...` passa.
- [ ] Commit.

### Task 5: Sala — `releaseSuggested` (o aviso "Soltar")

**Files:** `internal/app/game/status_effects.go` (projeção do mestre), `sight.go` (reacerto depois de
movimento), testes e2e.

**Interfaces:** `func releaseReasonsLocked(e statuseffect.Effect) []string` (sala, sob `r.mu`): para
um `restrained` com `by: character`, lê os efeitos de quem segura (`stunned` ou `unconscious` →
`"stunned"`; `prone` → `"prone"`; `dead` → `"dead"`) e as peças (D7 → `"movedAway"`), na ordem
`stunned, prone, dead, movedAway`. Vai em `statuswire.Effect.ReleaseSuggested []string`
(`json:"releaseSuggested,omitempty"`), só na projeção do mestre.

O efeito do **preso** muda de projeção quando **outro** personagem (quem segura) muda de status ou de
lugar: depois de toda mudança de status e de todo movimento de peça, a sala refaz a projeção do mestre
dos presos cujo `holderId` é o personagem que mudou (o dedupe de `statusViews` impede o envio repetido).
O implementador acha o ponto único (provavelmente `syncStatusViews`/`syncSight` + `announceStatusChange`)
e registra qual no commit.

- [ ] **Testes (falham primeiro):** e2e `TestReleaseSuggestedOnHolderStunned` (o mestre aplica
  Atordoado em quem segura → recebe `status_effects_updated` do **preso** com `releaseSuggested:
  ["stunned"]`; o jogador dono do preso não recebe o campo); `…OnHolderDead` (pela morte no fechamento
  do turno); `…OnHolderMovedAway` (o mestre arrasta a peça de quem segura para longe → `["movedAway"]`;
  de volta para a casa vizinha → o campo some); `…InFullState` (reconexão do mestre traz o campo).
- [ ] Implementar; `go test ./internal/app/game/...` passa.
- [ ] Commit.

### Task 6: Docs vivos, verificação e PR 1 (o orquestrador)

- [ ] `docs/game/combate/efeitos-de-status.md`: tirar o ⏳ do que o PR 1 entrega (níveis de
  Debilitado, sentido e Lento; "traz junto"; o Preso guarda a CD e quem segura; o aviso "Soltar"); o
  Lesionado segue com 1 nível até L8; TODOs do rodapé atualizados (sem apagar os do dono que seguem
  valendo).
- [ ] `docs/dev/match/status-effects.md` (níveis, escopo de atributo do Lento, Preso, `releaseSuggested`,
  migração), `match-history.md` (corte da CD no histórico), `AGENTS.md` (uma linha da fase 3, PR 1),
  `docs/documentation-map.yaml` (a migração nova).
- [ ] Verificação: `go vet ./...`, `go vet -tags integration ./...`, `go vet -tags smoke ./...`,
  `go test ./...`, `go test -tags=integration -p 1 ./internal/gateway/pg/...`, `golangci-lint cache
  clean && golangci-lint run --max-same-issues 0 --max-issues-per-linter 0`. Smoke da migração numa
  cópia do banco de dev (memória: `pg_dump` via docker).
- [ ] Smoke WS na mesa do devseed: aplicar Preso por coisa com CD rolada, Inconsciente sem Caído, Lento
  com 2 níveis e ver o `status_effects_updated` do mestre e do jogador.
- [ ] PR 1 com "Verificado / Não verificado", decisões D1–D8 e as lacunas L1–L11; `./dev-checkout.sh`
  se sobrar algo não verificado.

---

## PR 2 — esboço (espera L1–L11)

O que entra (página viva + spec dos testes §10): a intensidade com **barra e reserva** (cada 10 = 1
de Vida; o 0 sai com o último desconto; "tirar" não dá desconto); a **Cura do inconsciente que
sangra** a cada round; a **recuperação** do Atordoado, Paralisado, Atônito e da saída 2 de sentido e
Debilitado (pontos, teste a cada round, a sobra como bônus); o **atordoamento depois do dano**
(Tenacidade contra o dano final, no golpe e no dano da falha de um teste, na prévia do mestre); o
**tempo fora do round** (o salto do relógio simula round a round com dados de verdade, com o aviso ao
mestre antes de confirmar; o relógio correndo pausa antes de alguém morrer); o `TODO` do Congelando
apontando para "Em construção". Os testes automáticos são `skilltest.Check` com `Producer = system` e
`OriginAutomatic` (D1 da fase 1), gravados pela regra da casa, com os leitores do status.

Tarefas a detalhar depois das respostas: domínio da barra e da recuperação (puro); o tique do round
na sessão (`CloseRound`) e no relógio (`adjust_clock`, `set_clock`, `change_scene`, tempo real); a
prévia e a confirmação do salto; o atordoamento na `TurnResolution`; o fio dos testes automáticos;
histórico; docs.

## Lacunas de regra (L1–L11) — para a sessão do PO

Cada uma com a recomendação do tech lead. **O PR 2 não começa antes das respostas.**

- **L1. Tratar e sair do Preso pelo teste da ação.** O sistema liga o teste ao status (o resultado do
  tratar sai sozinho da intensidade; a CD do Preso entra sozinha no teste de sair e passar tira o
  Preso)? Isso entra na fase 3? *Recomendação:* entra, com um campo "contra o status" no teste da
  corrente; sem isso a CD guardada só serve de lembrete ao mestre.
- **L2. Recuar o relógio.** Recuar não devolve Vida nem desfaz testes; avançar de novo só cobra o
  tempo além do ponto mais adiantado já cobrado? *Recomendação:* sim, as duas coisas.
- **L3. A morte pela perda de Vida por round, na batalha,** entra direto (como a do golpe no
  fechamento do turno, o mestre desfaz depois) ou espera o mestre confirmar? *Recomendação:* direto.
- **L4. A ordem no começo do round:** primeiro a perda de Vida, depois a Cura de quem sangra
  desacordado, depois as recuperações; um status aplicado no meio do round só conta a partir do
  round seguinte? *Recomendação:* sim.
- **L5. Vida abaixo de 0 pela perda por round** (Vitalidade → Inconsciente; Cura → Sangrando, spec de
  status §7) fica fora desta fase, como hoje para o golpe? Então o aviso do salto mostra Vida perdida e
  quem morre, mas não "quem cai inconsciente". *Recomendação:* fora; o §7 inteiro numa fase própria.
- **L6. Reaplicar um status que o personagem já tem.** Hoje é recusado e o mestre edita. A página
  viva diz que a intensidade soma e que um atordoamento novo soma nos pontos. *Recomendação:* soma no
  Sangrando, Queimando, Envenenado e Atordoado, venha do mestre, da falha de um teste ou do
  atordoamento depois do dano; os outros continuam recusados.
- **L7. A saída 2 aplicada à mão** (sentido e Debilitado): qual teste rola a recuperação?
  *Recomendação:* o mestre escolhe a perícia ou o atributo ao aplicar; padrão Tenacidade.
- **L8. Lesionado machucado:** os níveis são um número para o status inteiro ou um por parte
  marcada? *Recomendação:* um para o status (vale em todas as partes machucadas). Até a resposta, o
  PR 1 deixa o Lesionado com 1 nível.
- **L9. O atordoamento depois do dano** vale para o golpe e para o dano da falha de um teste, mas
  **não** para a perda de Vida por round? *Recomendação:* sim.
- **L10. A sobra da recuperação vira bônus** na velocidade da primeira ação seguinte (metade em cada
  barra, na combinada). Fora da batalha (salto do relógio, turno livre) ela se perde?
  *Recomendação:* sim, só vale no turno disputado.
- **L11. O relógio correndo em tempo real:** a Vida cai e os testes rolam segundo a segundo, ao vivo,
  e o relógio pausa **1 segundo** antes da perda que mataria? *Recomendação:* sim, 1 segundo.
