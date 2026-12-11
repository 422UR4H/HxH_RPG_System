# Testes de perícia e atributo — Fase 2 (back) — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a corrente de testes na ação e na reação — o jogador envia testes junto da ação (ou só um
teste, que é uma ação), os dados caem no envio, a margem passa ao passo seguinte, o patamar do 10
derruba o resto; o mestre altera, remove, nega, reordena e acrescenta; a finta é vista pelo alvo que
passa no teste contra ela; o card "X está configurando a reação". Só o back, com o contrato.

**Architecture:** o teste da corrente é o mesmo `skilltest.Check` da fase 1 (D1), de origem `action`,
`reaction` ou `feint`, preso à ação por id. A ordem e a margem são um algoritmo puro
(`skilltest.Chain.Walk`); a sessão guarda as correntes vivas e escreve na ação um resumo
(`action.ChainEffect`) que o `TurnResolver` lê (bônus no acerto/esquiva/repelir, ataque que não
acontece, reação que falha). A corrente "acontece" quando o mestre abre a ação (ou a reação): aí a
Guarda aberta entra, os leitores são fixados e a mesa passa a ver.

**Tech Stack:** Go 1.23, pgx, goose, WebSocket (`internal/app/game`), Huma (REST do histórico).

**Spec:** `docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` — §5 inteira, §16 ("Finta
numa ação") e **§17** (respostas M1–M9 deste plano). Fora: §6–§11, §13.
**Branch:** `feat/skill-tests-phase2` (do `main` em 6487b1a6). O PR #122 (causa do cancelamento) está
aberto: **a Tarefa 10 espera por ele** (ver lá); se ele entrar antes de qualquer tarefa, rebasear.

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Leitura; lacunas M1–M9 → spec §17 (respondidas 2026-12-10) | feito |
| 1. Domínio: `Check` estendido, `Chain`, `Walk`, `ChainEffect`, `ViewFor` | pendente |
| 2. Resolvedor: margem no acerto/esquiva/repelir, ataque e reação que caem | pendente |
| 3. Sessão (a): a corrente chega com a ação e a reação, rola, anda, segue a ação | pendente |
| 4. Sessão (b): o mestre edita, remove/nega, acrescenta, reordena | pendente |
| 5. Sessão (c): a corrente acontece — abertura, Guarda aberta, movimento, finta | pendente |
| 6. Banco: migração, gateway da corrente, fechamento de turno | pendente |
| 7. Sala (a): fio de entrada, `action_chain_updated`, leitores, abertura, gravação | pendente |
| 8. Sala (b): comandos do mestre + caso de uso | pendente |
| 9. Sala (c): finta na projeção; card "configurando a reação" | pendente |
| 10. Negar com causa (depois do #122) | pendente |
| 11. Histórico (REST): corrente, finta, `granted_at` | pendente |
| 12. Docs: contrato, histórico, combate, dev, jogo, mapa, AGENTS | pendente |
| 13. Verificação final, smoke, PR, dev-checkout | pendente |

## Global Constraints

- Código (identificadores, títulos de teste) em **inglês**; comentários, mensagens ao usuário e docs
  em **português**. `error.message` é frase em português (`errtext.Sentence`/`errtext.Wrap`), nunca
  `err.Error()` (`internal/app/game/error_text.go`).
- Wire em **camelCase**, tags manuais.
- **Os dados caem uma vez**: no envio da ação/reação, ou na hora em que o mestre acrescenta o teste.
  Nada re-rola (D2 da fase 1; `RollAttempts`, `TopUp`). Trocar perícia, CD ou viés lê os mesmos dados.
- **A corrente não pode depender de existirem duas barras** (spec §5.4, §17.9): ela é uma lista
  explícita de passos.
- **Antes de abrir, só o mestre vê o resultado de um teste da corrente** — nem o dono (spec §5.6).
- Cadeia de travas: `persistMu` → `r.mu`. A sessão não tem trava; quem chama segura `r.mu`.
  "Todo comando que muda um viés resolve sob a trava de escrita".
- Regra da casa de gravação: dentro de turno aberto, nada é durável antes do fechamento.
- Ao commitar, adicionar arquivos **pelo nome**. `go vet ./...` e `go vet -tags integration ./...`
  antes de cada commit que toca `internal/`.
- Comentários e TODOs do dono não se apagam; o que a mudança torna falso é corrigido no mesmo commit.
- Testes: `testing` padrão, table-driven, pacote `_test`. Gateway com teste de integração
  (`go test -tags=integration -p 1 ./internal/gateway/pg/...`).

## Review Focus

1. **Vazamento antes de abrir:** o dono da ação recebe `action_enqueued`/`ownQueue`/`match_full_state`
   com a corrente **declarada** (passos, assuntos, ids) e **nunca** dados, total, margem nem "derruba".
   Teste na Tarefa 7.
2. **Teste sem CD no meio da corrente:** mostra o total, zera o que passa adiante e não derruba; dar a
   CD depois de abrir recalcula o ataque. Testes nas Tarefas 1 e 4.
3. **Mudança do mestre depois de abrir:** a peça não volta nem anda (§17.3d), mas a Guarda aberta
   acompanha a marca "derruba" (entra/sai) — e só a que a corrente pôs. Teste na Tarefa 5.
4. **Reação que cai numa fuga ou num repelir:** o golpe pega e a defesa padrão **rolada** reduz,
   mesmo sendo um tipo que normalmente abre mão da defesa (§17.3e). Teste na Tarefa 2.
5. **Ação cancelada, consumida por reação, derrubada por status ou negada:** a corrente some com ela
   (sessão e memória), sem sobrar em `match_full_state`. Teste na Tarefa 3.

## Decisões do tech lead (vão para "Decisões tomadas" no PR)

- **T1. O teste da corrente é `skilltest.Check`, não `action.Skill`.** D1 da fase 1 já previa isso; o
  `Check` tem assunto (perícia **ou** atributo, face do Tato), modos, leitores com `granted_at`,
  `Producer`. `Action.Skills` fica como está (a Evasion das fechadas, que o servidor põe, e o `skills`
  do `edit_action`) e **não entra na corrente**; o `skills[]` do jogador continua aceito como antes e o
  contrato o marca como legado. Por quê: duas representações do mesmo teste divergiriam.
- **T2. `action` não pode importar `skilltest`** (ciclo: `skilltest` importa `action`). A corrente
  mora na sessão, por id de ação; a ação carrega só `ChainEffect` (o que o resolvedor precisa), sem
  fio, como `DefaultDefense`.
- **T3. `Walk` é puro e roda a cada mudança** (chegada, edição, status, abertura, fechamento). Antes
  de a corrente acontecer o resultado é a previsão do mestre (§5.5).
- **T4. Passos:** `move`, `attack`, `interact` e `test` (ação); só `test` + o passo final `reaction`
  (reação, testes sempre antes — §17.1d). `interact` é como o movimento: não dá nem recebe margem e
  não acontece se a corrente caiu antes. A finta não é passo (§17.7c).
- **T5. Ordem padrão** quando a ação não manda `chain`: movimento → testes (na ordem enviada) →
  ataque → interação (spec §5.4, "o que começou a acontecer primeiro").
- **T6. Teste depois da queda** fica `skipped` (estado novo): os dados que caíram no envio ficam
  guardados (o mestre pode desligar a marca e ele volta a valer), mas ninguém o vê como acontecido.
- **T7. `Producer`:** teste enviado por PJ = `player` (o envio é o ato do jogador, §5.1); de NPC,
  acrescentado pelo mestre e o da finta = `system`.
- **T8. Reação fechada:** a margem entra no reflexo **e** na Evasion (a esquiva é o pior dos dois;
  entrar só num não chegaria à esquiva). A reserva (diferença dos dois) não muda.
- **T9. A Guarda aberta segue a marca "derruba" depois que a corrente aconteceu:** entra quando a
  corrente cai, sai se o mestre desliga a marca (§17.3c). A corrente só tira a Guarda aberta que ela
  mesma pôs; se o personagem já a tinha, nada entra nem sai.
- **T10. Os dados da finta caem no envio** (como todo dado, §5.1); o teste do alvo contra ela
  (Visão passiva, CD = total da Finta) nasce na abertura, um por alvo personagem. Passou → o dono do
  alvo vira leitor do teste dele e vê a `feint` da ação. A linha nunca é tirada (quem viu, viu); um
  alvo que passa a passar depois de uma edição do mestre ganha a linha nessa hora. O desenho deixa o
  teste do alvo (com margem) pronto para, no futuro, pesar no golpe ou na reação.
- **T11. Acrescentar e reordenar só no turno aberto** (§5.5: "depois de abrir"); editar e remover a
  qualquer momento (§5.1). Remover o único teste de uma ação só de teste **na fila** = negar (sai da
  fila, nada volta, §17.5).
- **T12. Gravação:** os testes da corrente vão com o fechamento do turno, como a ação (a fila nunca é
  gravada; um reinício a perde inteira, corrente junto). Testes de ação cancelada ou negada não são
  gravados (a ação cancelada vai a `cancelled_actions`, sem a corrente).
- **T13. Histórico lê `granted_at`:** um leitor conta só se `granted_at <= resolvedAt` do teste (o
  instante em que ele aconteceu). Fecha a pendência da fase 1 e é o "o passado só com revelação" (§11).
- **T14. O card "configurando"** mora na sala (presença de UI, não é estado de jogo): não é gravado.
- **T15. Limite:** até 10 testes por corrente (`skill_test_invalid`).

---

## Mapa de arquivos

| Peça | Arquivo |
|---|---|
| Domínio: `Check` (campos novos), `Chain`, `Step`, `Walk`, `ViewFor` | `internal/domain/skilltest/check.go`, `chain.go` (novo), `view.go`, `batch.go` (clone) |
| Resumo na ação | `internal/domain/match/entity/action/chain_effect.go` (novo), `action.go`, `bar.go` |
| Resolvedor | `internal/domain/match/service/roll_calculator.go`, `turn_resolver.go`, `reaction_collision.go` |
| Sessão | `internal/domain/match/matchsession/chain.go`, `chain_master.go`, `chain_happen.go` (novos), `match_session.go`, `error.go` |
| Caso de uso | `internal/application/match/chain_tests.go` (novo) |
| Banco | `migrations/20261210000000_skill_test_chains.sql`, `internal/gateway/pg/skilltest/` (`chain.go` novo, `codec.go`), `internal/gateway/pg/round/persist_turn_close.go`, `internal/application/match/i_repository.go` |
| Fio | `internal/app/wire/skilltestwire/chain.go` (novo), `internal/app/game/message.go` |
| Sala | `internal/app/game/chain.go`, `chain_commands.go`, `reaction_configuring.go` (novos), `room.go`, `turn_writes.go`, `action_mapper.go`, `skill_tests.go` |
| Histórico | `internal/application/match/get_match_history.go`, `internal/app/api/match/get_match_history.go` |

---

### Task 1: Domínio — `Check` estendido, `Chain`, `Walk`, `ChainEffect`, `ViewFor`

**Files:**
- Modify: `internal/domain/skilltest/check.go`, `view.go`, `batch.go`
- Create: `internal/domain/skilltest/chain.go`, `chain_test.go`
- Create: `internal/domain/match/entity/action/chain_effect.go`; Modify: `action.go`, `bar.go`
- Test: `internal/domain/skilltest/chain_test.go`, `view_test.go`, `internal/domain/match/entity/action/bar_test.go`

**Interfaces:**
- Produces (skilltest):
  ```go
  const (
      OriginAction   OriginKind = "action"
      OriginReaction OriginKind = "reaction"
      OriginFeint    OriginKind = "feint"   // o teste do alvo contra a finta
  )
  // Origin ganha ActionID uuid.UUID (a ação/reação dona; Nil num lote).
  const StateSkipped State = "skipped" // veio depois da queda da corrente: não aconteceu
  // Check ganha:
  //   NoDifficulty bool        // o mestre ainda não deu a CD (§17.2)
  //   Display      DisplayMode // só fora de lote (no lote vale Batch.Display)
  //   Public       bool        // só fora de lote
  //   Bonus        int         // a margem que chegou a este teste (entra no total)
  //   BreaksOverride *bool     // a marca do mestre; nil = automático
  //   Breaks       bool        // resultado: este teste derrubou a corrente (Walk escreve)
  type StepKind string
  const (StepMove, StepAttack, StepInteract, StepTest, StepReaction StepKind = "move", "attack", "interact", "test", "reaction")
  type Step struct { Kind StepKind; TestID uuid.UUID } // TestID só em StepTest
  type Chain struct {
      ActionID, ActorID uuid.UUID
      Origin   OriginKind // OriginAction ou OriginReaction
      Steps    []Step
      Tests    []*Check   // os testes dos passos, qualquer ordem; Test(id) acha
      FeintChecks []*Check // um por alvo personagem, nascem na abertura (Tarefa 5)
      HappenedAt *time.Time // quando a corrente aconteceu (abertura / fechamento)
      GuardEffectID *uuid.UUID // a Guarda aberta que a corrente pôs (T9)
  }
  func (c *Chain) Test(id uuid.UUID) *Check
  func (c *Chain) Clone() Chain
  type ChainResult struct {
      FinalBonus   int  // margem que chega ao ataque (ação) ou à esquiva/repelir (reação)
      FinalSkipped bool // ataque (ação) / esquiva-repelir (reação) não acontece
      MoveSkipped, InteractSkipped bool
      BrokenAt     uuid.UUID // teste que derrubou; Nil = nenhum
  }
  // Derive devolve o resultado do teste com o bônus somado ao modificador.
  type DeriveFunc func(c *Check, bonus int) service.RollOutcome
  func (c *Chain) Walk(derive DeriveFunc, now time.Time) ChainResult
  // Passed e Margin: NoDifficulty → (false) e (0,false). StateSkipped não tem desfecho.
  ```
- Produces (action):
  ```go
  // ChainEffect é o que a corrente decide para o resolvedor; nenhum fio o mapeia.
  type ChainEffect struct {
      Tests        int  // quantos testes a corrente tem (a barra de ação, Bars)
      Bonus        int  // ChainResult.FinalBonus
      Skipped      bool // ChainResult.FinalSkipped
      MoveSkipped, InteractSkipped bool
  }
  // Action ganha o campo Chain ChainEffect.
  ```

**O algoritmo de `Walk`** (decide regra; o implementador segue exatamente):

```text
carry := 0; broken := false
para cada passo, na ordem:
  test:
    se broken: test.State = skipped; test.Outcome = nil; test.Breaks = false; continue
    out := derive(test, carry); test.Bonus = carry; test.Outcome = &out; test.State = rolled
    test.ResolvedAt = now só se ainda nil E HappenedAt != nil  (antes de acontecer é previsão)
    se test.NoDifficulty: carry = 0; test.Breaks = false; continue      (§17.2)
    m := out.Total - CD
    test.Breaks = *BreaksOverride se não nil, senão m <= -10              (§5.3, §17.3c)
    se test.Breaks: broken = true; BrokenAt = test.ID; carry = 0; continue
    carry = m                                                             (§5.2: falta também passa)
  move:     MoveSkipped = broken          (carry passa por cima, §17.1a)
  interact: InteractSkipped = broken      (T4)
  attack:   FinalSkipped = broken; FinalBonus = carry (se !broken); carry = 0  (§17.1b)
  reaction: FinalSkipped = broken; FinalBonus = carry (se !broken)            (§17.1c)
```

Um teste `rolled` sem `Outcome` nunca existe: o `Walk` sempre escreve. Um teste de lote (fase 1) nunca
passa pelo `Walk`.

- [ ] **Step 1: testes que falham** em `chain_test.go` (table-driven, `DeriveFunc` falso que devolve
  `Total = base[test.ID] + bonus`):
  - `TestWalkMarginPassesToAttack`: [test(CD 15, base 20), attack] → `FinalBonus 5`, test.Bonus 0.
  - `TestWalkShortfallIsPenalty`: [test(CD 15, base 11), attack] → `FinalBonus -4`.
  - `TestWalkMarginSkipsMove`: [test(CD 15, base 20), move, attack] → `FinalBonus 5`, `MoveSkipped false`.
  - `TestWalkMarginAccumulates`: [t1(CD 15, base 20), t2(CD 20, base 18), attack] → t2.Bonus 5,
    t2 total 23, `FinalBonus 3`.
  - `TestWalkTenOrMoreBreaks`: [move, t1(CD 15, base 5), attack, interact] → t1.Breaks, `BrokenAt t1`,
    `MoveSkipped false`, `FinalSkipped true`, `InteractSkipped true`.
  - `TestWalkBreakSkipsLaterTests`: [t1 quebra, t2] → t2.State `skipped`, t2.Outcome nil.
  - `TestWalkNineShortDoesNotBreak`: falta 9 → não quebra, `FinalBonus -9`.
  - `TestWalkOverrideOff`: falta 12 com `BreaksOverride=false` → não quebra, `FinalBonus -12`.
  - `TestWalkOverrideOn`: falta 3 com `BreaksOverride=true` → quebra.
  - `TestWalkNoDifficulty`: [t1(CD 15, base 20), t2(NoDifficulty), attack] → t2.Bonus 5, `FinalBonus 0`, t2.Breaks false.
  - `TestWalkReactionFinal`: origem reaction, [t1(CD 15, base 18), reaction] → `FinalBonus 3`; quebrando → `FinalSkipped`.
  - `TestWalkAttackConsumesMargin`: [t1(+5), attack, t2(CD 10, base 10)] → t2.Bonus 0.
  - `TestWalkResolvedAtOnlyAfterHappened`: `HappenedAt` nil → `ResolvedAt` nil; com `HappenedAt` → `now`.
  - `TestChainCloneIsDeep`: mudar o clone não muda o original (Steps, Tests, Outcome, FeintChecks).
- [ ] **Step 2:** rodar `go test ./internal/domain/skilltest/ -run 'Walk|ChainClone'` → FAIL (não compila).
- [ ] **Step 3:** implementar `chain.go`, campos do `Check`, `Passed`/`Margin` com `NoDifficulty` e
  `StateSkipped`; `clone` copia os campos novos (`BreaksOverride` profundo).
- [ ] **Step 4:** `ViewFor` — testes em `view_test.go`: `TestViewForNoDifficulty` (rolled sem CD:
  `Total` sim, `Difficulty`/`Margin`/`Passed` ausentes); `TestViewForSkipped` (só id, personagem,
  assunto, `state: skipped`). Implementar. `DisplayExplicit` nunca chega aqui para corrente (a
  validação recusa, Tarefa 3).
- [ ] **Step 5:** `ChainEffect` + `bar.go`: `chargesActionBar` ganha `|| a.Chain.Tests > 0`.
  Teste `TestBarsMoveWithChainTestChargesActionBar` em `bar_test.go`: `Move` (Dash) +
  `Chain.Tests 1` → `[BarAction, BarMove]`; só `Chain.Tests 1` → `[BarAction]`.
- [ ] **Step 6:** `go test ./internal/domain/...` PASS; `go vet ./...`.
- [ ] **Step 7:** commit `feat(skilltest): chain walk, chain checks and the action's chain effect`.

---

### Task 2: Resolvedor — a margem e as quedas

**Files:**
- Modify: `internal/domain/match/service/roll_calculator.go` (`RollInput.Bonus`), `turn_resolver.go`, `reaction_collision.go`
- Modify: `internal/domain/match/matchsession/match_session.go` (`resolveRollCheck`, só o caso de `FieldDefense` abaixo)
- Test: `internal/domain/match/service/chain_resolve_test.go` (novo)

**Interfaces:**
- Consumes: `action.ChainEffect` (Tarefa 1).
- Produces: `RollInput.Bonus int` — soma ao modificador líquido (aparece em `RollOutcome.Modifier`,
  entra no total antes do crítico, como o modificador do mestre).

Regras:
- **Acerto:** `deriveHit` passa `Bonus: a.Chain.Bonus`. `a.Chain.Skipped` → **nenhum passo de
  personagem e nenhum golpe em parede** (o ataque não acontece); `res.ActionResult` fica zero.
- **Interação:** `a.Chain.InteractSkipped` → nenhum `WallResult` de interação.
- **Reação** (`ResolveReaction`, `in.Reaction.Chain`):
  - `Bonus` entra no reflexo (`deriveReflex`), na Evasion (`deriveEvasion`, T8) e no Repelir
    (`resolveRepel`).
  - `Skipped` → a reação **falhou**: sem esquiva, sem repelir, sem fuga (`Escape` nil, `Avoided`
    false); vai à **defesa padrão rolada, para qualquer tipo** (inclusive repel e escapes, que
    normalmente abrem mão dela), lida com `StatusRoll.RolledOnly = true` (§17.3e). `ReactNothing`
    continua sem nada. `WithoutDefaultDefense` continua valendo (um status que tirou a defesa).
  - A falta de dados dessa defesa vai pelo endereço `FieldDefense` da reação. **`resolveRollCheck`
    precisa criar o `DefaultDefense` também numa reação que não o mantém quando `Chain.Skipped`**
    — hoje ele só o cria em `KeepsDefault`. Conferir o ramo e ajustar.

- [ ] **Step 1: testes que falham** em `chain_resolve_test.go` (fichas e dados fixos, no estilo de
  `turn_resolver_test.go`):
  - `TestChainBonusAddsToHit`: o mesmo turno com `Chain.Bonus 5` → `Hit.Total` +5 e
    `Hit.Modifier` +5 em relação ao sem bônus.
  - `TestChainSkippedAttackDoesNotLand`: `Chain.Skipped` → `CharacterResults` vazio, `Blows` vazio.
  - `TestChainSkippedInteractChangesNoWall`.
  - `TestReactionChainBonusAddsToDodge` (dodge), `...ToRepel` (repel), `...ToClosedDodgeBothRolls`
    (closedDodge: reflexo e Evasion +bônus, reserva igual).
  - `TestReactionChainSkippedFallsToRolledDefense`, um subteste por tipo `dodge`, `escape`,
    `closedEscape`, `repel`: `Avoided false`, `Escape nil`, `Defense` lida com dados (não passiva);
    sem dados → `DiceShort` com `FieldDefense`.
  - `TestReactionChainSkippedNothingStaysNothing`.
- [ ] **Step 2:** rodar `go test ./internal/domain/match/service/ -run Chain` → FAIL.
- [ ] **Step 3:** implementar. Os comentários `TODO(collision)` e `TODO(finta)` ficam.
- [ ] **Step 4:** `go test ./internal/domain/...` PASS (os testes antigos não mudam: `ChainEffect`
  zero = comportamento de hoje). `go vet ./...`.
- [ ] **Step 5:** commit `feat(combat): chain margin on hit, dodge and repel; chain falls skip the blow or fail the reaction`.

---

### Task 3: Sessão (a) — a corrente chega, rola, anda e segue a ação

**Files:**
- Create: `internal/domain/match/matchsession/chain.go`, `chain_test.go`
- Modify: `match_session.go` (`EnqueueAction`, `AttachReactionWithCancels`, `dropFromQueue`,
  `consumePendingFor`, `rederiveForStatus`, `resolveOnce`, os caminhos que tiram ação da fila ou
  reação do turno), `error.go`

**Interfaces:**
- Consumes: Tarefa 1 (`Chain`, `Walk`, `ChainEffect`), fase 1 (`deriveSkillTest`, `skillTestReading`,
  `validSkillTestSubject`).
- Produces:
  ```go
  // ChainSpec é a corrente como o jogador a manda (o mapper da sala a monta).
  type ChainSpec struct {
      Steps []ChainStepSpec // vazio = ordem padrão (T5)
      Tests []skilltest.Subject // reação: os testes, na ordem; ação: os sujeitos referidos por Steps
  }
  type ChainStepSpec struct { Kind skilltest.StepKind; Test int } // Test = índice em Tests (só StepTest)
  func (s *MatchSession) EnqueueActionWithChain(playerUUID uuid.UUID, a *action.Action, spec *ChainSpec) error
  func (s *MatchSession) AttachReactionWithChain(playerUUID uuid.UUID, r *action.Action, spec *ChainSpec) (*service.TurnResolution, []*action.Action, error)
  func (s *MatchSession) Chain(actionID uuid.UUID) *skilltest.Chain // nil = sem corrente
  func (s *MatchSession) Chains() []*skilltest.Chain // vivas, fila + turno aberto, ordem estável (chegada)
  func (s *MatchSession) walkChain(actionID uuid.UUID) // anda e escreve ChainEffect na ação viva
  var ErrChainInvalid = errors.New("chain invalid") // sentinel; frases via errtext.Wrap
  ```
  `EnqueueAction`/`AttachReactionWithCancels` antigos continuam (chamam os novos com `nil`).

Regras:
- **Validação (antes de mudar ou rolar qualquer coisa; tudo ou nada):** ação → `Steps` tem, uma vez
  cada, `move` se `a.Move`, `attack` se `a.Attack`, `interact` se `a.Interact`, e todo teste uma vez;
  nada a mais. Reação → só `Tests` (`Steps` vazio; a sessão monta `[test…, reaction]`). 0–10 testes.
  Assunto válido (`validSkillTestSubject`). Uma ação sem nada (nem componente nem teste) segue a
  recusa que já existe. Frases (`skill_test_invalid` na sala):
  `Uma corrente aceita até 10 testes.` · `A ordem da corrente não bate com a ação.` ·
  `A reação não tem ordem: os testes vêm antes dela.`
- **Criar:** um `Check` por teste: `Origin{Kind: action|reaction, ActionID}`, `CharacterID` = ator,
  `NoDifficulty: true`, `Display: afterRoll`, `Public: skilltest.PublicByDefault(subject, nil)`,
  `Producer` pela T7 (`s.isNPCCharacter`), **dados rolados agora** (`calc.Roll(s.rules,
  s.rollSource)`, só `Primary`). O jogador não escolhe a face: Tato vai sempre **toque** e uma face
  enviada é ignorada (§9.2); só o mestre a troca (Tarefa 4).
- `a.Chain.Tests = len(tests)` **antes** de cobrar barras (Bars).
- **Andar:** `walkChain` deriva cada teste como a fase 1 (`skillTestReading` + status do ator + bônus
  no modificador) e copia `ChainResult` para `a.Chain` (Tests preservado). Chamado: na chegada; em
  `rederiveForStatus` do ator; antes de todo `ResolveTurn`/`PeekTurnResolution` (as ações e reações do
  turno). Nenhum caminho de leitura rola dado (o `Walk` só deriva).
- **Seguir a ação:** a corrente sai da sessão quando a ação sai sem chegar a um fechamento — cancelada
  (`CancelAction`), consumida por reação (`consumePendingFor`), derrubada por status/morte
  (`DropRefusedByStatus*`), reação trocada/substituída/desentada (`ReplaceSeated`, `Unseat`). O
  caminho comum é `dropEdits(id)`: acrescentar `delete(s.chains, id)` ali e conferir que todos passam
  por ele. A **restauração** de status (`restoreCancelledActions`) devolve a ação **sem** corrente (ela
  já foi esquecida) — documentar.
- O fechamento do turno **não** apaga a corrente (a sala a lê para gravar, Tarefa 7);
  `ForgetClosedChains(turnID)` apaga as do turno fechado depois da gravação ser montada.

- [ ] **Step 1: testes que falham** em `chain_test.go` (sessão de teste do pacote, `RollSource`
  roteirizado):
  - `TestEnqueueWithChainRollsTestsOnArrival`: dados caem uma vez; `Producer player` (PJ) e
    `system` (NPC do mestre).
  - `TestEnqueueWithChainDefaultOrder`: sem `Steps` → move, testes, attack, interact.
  - `TestEnqueueWithChainRefusesMismatch` (passo `attack` sem `Attack`; `move` faltando; teste
    repetido; 11 testes) → `ErrChainInvalid`, fila e `RollSource` intactos.
  - `TestTestOnlyActionChargesActionBar` e `TestMoveWithTestChargesBothBars`.
  - `TestAttachReactionWithChainPutsTestsBeforeReaction` (passos `[test, test, reaction]`) e
    `...RefusesSteps`.
  - `TestChainWalkWritesChainEffect`: com CD dada (via campo direto no teste), `a.Chain.Bonus` certo.
  - `TestChainRederivesOnStatusChange`: um status que dá desvantagem ao ator muda o total sem rolar
    dado novo além do `TopUp`.
  - `TestChainDroppedWith{Cancel,Consume,StatusDrop,Unseat}`: `Chain(id) == nil` depois.
- [ ] **Step 2:** rodar `go test ./internal/domain/match/matchsession/ -run Chain` → FAIL.
- [ ] **Step 3:** implementar.
- [ ] **Step 4:** `go test ./internal/domain/... ./internal/application/...` PASS; `go vet ./...`.
- [ ] **Step 5:** commit `feat(session): chains arrive with actions and reactions, roll once and follow the action`.

---

### Task 4: Sessão (b) — o mestre edita, remove/nega, acrescenta, reordena

**Files:**
- Create: `internal/domain/match/matchsession/chain_master.go`, `chain_master_test.go`
- Modify: `error.go`

**Interfaces:**
- Consumes: Tarefa 3.
- Produces:
  ```go
  type ChainTestEdit struct {
      Subject    *skilltest.Subject
      Difficulty *skilltest.Difficulty // value ou dice (dados da CD rolam uma vez, agora)
      Bias, Modifier *int
      Display    *skilltest.DisplayMode // afterRoll | hidden | secret (explicit recusado)
      Public     *bool
      Breaks     *BreaksMark            // auto | yes | no
  }
  type BreaksMark string // "auto", "yes", "no"
  func (s *MatchSession) EditChainTest(testID uuid.UUID, e ChainTestEdit) (*skilltest.Chain, error)
  // Remove o teste. denied != nil quando era o único teste de uma ação só de teste NA FILA:
  // a ação saiu da fila (nada volta, §17.5) e volta aqui para a sala gravar como negada.
  func (s *MatchSession) RemoveChainTest(testID uuid.UUID) (ch *skilltest.Chain, denied *action.Action, err error)
  // Só no turno aberto (a ação dele ou uma reação dele). position: índice em Steps onde entra
  // (reação: entre os testes, antes do passo reaction). O sistema rola agora.
  func (s *MatchSession) AddChainTest(actionID uuid.UUID, subject skilltest.Subject, position int, e ChainTestEdit) (*skilltest.Chain, *skilltest.Check, error)
  // Só no turno aberto. order = todos os passos atuais, cada um uma vez (ação); reação: só os testes.
  func (s *MatchSession) ReorderChain(actionID uuid.UUID, order []skilltest.Step) (*skilltest.Chain, error)
  var ErrChainTestNotFound = errors.New("chain test not found")
  var ErrChainNotOpen = errors.New("chain is not on the open turn")
  ```
  Também aceita, em `EditChainTest`, o teste do alvo contra a finta (`FeintChecks`): só `Subject`,
  `Bias`, `Modifier` (a CD é a finta). Outro campo nele → `skill_test_invalid`.

Regras:
- Toda mudança: valida tudo antes de mudar; `walkChain` depois; trocar assunto/viés **não** re-rola
  (os mesmos dados, `TopUp` se o viés cresce). Dar `Difficulty` limpa `NoDifficulty`.
- Remover um teste **depois** de a corrente acontecer: sai da corrente, e o `Walk` recalcula (a
  Guarda aberta acompanha — Tarefa 5).
- Remover o único teste de ação só de teste **no turno aberto**: sai; a ação fica (já aconteceu).
- `AddChainTest` com `ErrChainNotOpen` fora do turno aberto; `Producer system`; o teste já nasce com
  `ResolvedAt` se a corrente já aconteceu.
- Frases (`skill_test_invalid` na sala): `O teste da corrente não mostra a CD antes da rolagem.`
  (explicit) · `A ordem da corrente não bate com a ação.` · `No teste contra a finta, só a perícia, o
  viés e o modificador mudam.` · `ErrChainNotOpen` → `Só dá para acrescentar ou reordenar depois de
  abrir a ação.` · `ErrChainTestNotFound` → `Esse teste não existe mais.`

- [ ] **Step 1: testes que falham** em `chain_master_test.go`:
  - `TestEditChainTestGivesDifficultyAndRecomputes` (sem CD → CD 15 → `a.Chain.Bonus` muda).
  - `TestEditChainTestSwapSubjectKeepsDice`.
  - `TestEditChainTestBreaksMark` (yes/no/auto).
  - `TestEditChainTestRefusesExplicit`.
  - `TestRemoveChainTestKeepsAction`; `TestRemoveOnlyTestOfQueuedTestOnlyActionDenies` (saiu da fila,
    barras não voltam, `denied` devolvido); `TestRemoveOnlyTestOnOpenTurnKeepsAction`.
  - `TestAddChainTestOnlyOnOpenTurn` (fila → `ErrChainNotOpen`); `TestAddChainTestRollsNow`
    (`Producer system`, dados caem uma vez).
  - `TestReorderChain` (move depois do teste quebrado → `MoveSkipped`); `TestReorderRefusesMissingStep`.
  - `TestEditFeintCheckOnlySubjectBiasModifier`.
- [ ] **Step 2–4:** FAIL → implementar → PASS (`go test ./internal/domain/...`), `go vet ./...`.
- [ ] **Step 5:** commit `feat(session): master edits, removes, denies, adds and reorders chain tests`.

---

### Task 5: Sessão (c) — a corrente acontece: abertura, Guarda aberta, movimento, finta

**Files:**
- Create: `internal/domain/match/matchsession/chain_happen.go`, `chain_happen_test.go`
- Modify: `match_session.go` (`OpenNextAction`, `PullAction`, `OpenReaction`, `closeOpenTurn`), `TurnTransition` (onde está definido)

**Interfaces:**
- Consumes: Tarefas 1–4; `statuseffect.Apply`/remoção da sessão (o caminho de `DeathBySystem` em
  `death.go` é o modelo: devolve `statuseffect.Write` com `Event`).
- Produces:
  ```go
  // ChainHappening é o que a corrente fez ao acontecer ou ao mudar depois: as gravações de
  // status (a Guarda aberta posta ou tirada) e as correntes que a sala deve anunciar.
  type ChainHappening struct {
      Writes  []statuseffect.Write
      Chains  []uuid.UUID // ids de ação cujas correntes acabaram de acontecer (a sala fixa leitores)
      Feints  []uuid.UUID // ids de teste contra a finta que passaram agora (a sala concede a linha)
  }
  // TurnTransition ganha OpenedChain ChainHappening (a ação aberta) e ClosedChains ChainHappening
  // (as reações não abertas que aconteceram no fechamento).
  func (s *MatchSession) OpenReactionWithChain(reactionID uuid.UUID) (*action.Action, *service.TurnResolution, ChainHappening, error)
  // syncChainGuard: depois de um Walk numa corrente que já aconteceu, põe/tira a Guarda aberta (T9).
  func (s *MatchSession) syncChainGuard(ch *skilltest.Chain, now time.Time) []statuseffect.Write
  // Os comandos da Tarefa 4 passam a devolver também []statuseffect.Write (a guarda que mudou) e
  // os ids de teste de finta que passaram: mudar a assinatura para devolver ChainHappening.
  ```

Regras:
- **Ação abre** (`OpenNextAction`, `PullAction`): `HappenedAt = now`; `Walk`; se quebrou →
  `syncChainGuard` aplica `KindOpenGuard` (status já presente → nada, `GuardEffectID` nil);
  `TurnTransition.OpenedChain`. **Feint:** se `a.Feint != nil` e a ação tem alvos personagem, um
  `Check` por alvo: `OriginFeint`, `ActionID`, `CharacterID` = alvo, `Subject{Skill: Vision}`,
  `Difficulty.Value` = total da finta, **passivo** (valor base, sem dado; um viés o torna rolado como
  em todo passivo), `Display: secret`, `Producer system`, resolvido agora. O total da finta: derivar
  `a.Feint` como as velocidades (`deriveCheck`, `SkillName: Feint`, status do domínio **ataque**,
  como manda o `TODO(finta)` em `deriveHit` — o TODO sai porque fica feito). Passou → id em `Feints`.
  A cada `walkChain` depois, a CD do teste da finta acompanha o total da finta; quem passa a passar
  entra em `Feints`.
- **O movimento:** `a.Chain.MoveSkipped` na abertura → a sala **não** anda a peça (Tarefa 7). Depois
  da abertura, mudar a corrente **não** anda nem volta a peça (§17.3d).
- **Reação abre** (`OpenReactionWithChain`): idem para a corrente da reação.
- **Fechamento** (`closeOpenTurn`): toda reação do turno com corrente que ainda não aconteceu →
  acontece agora (antes da resolução final), em `ClosedChains`.
- **Depois de acontecer:** todo comando da Tarefa 4 e todo `rederiveForStatus` que anda uma corrente
  já acontecida chama `syncChainGuard`: quebrada e sem guarda posta → põe; não quebrada e com a guarda
  que ela pôs → tira (o efeito aplicado no mesmo turno é desfeito pelo caminho que já existe para
  "remover um efeito aplicado no mesmo turno": sem gravação). A guarda tirada por outro caminho (o
  mestre com `remove_status_effect`) → `GuardEffectID = nil` e a corrente não a repõe.
- Reação que falhou (`FinalSkipped`) leva a Guarda aberta como a ação (§5.7, §17.3e).

- [ ] **Step 1: testes que falham** em `chain_happen_test.go`:
  - `TestOpenActionWithBrokenChainAppliesOpenGuard` (writes com `ChangeApplied`, `GuardEffectID`).
  - `TestOpenActionBrokenBeforeMoveSkipsMove` (`a.Chain.MoveSkipped`), e `...AfterMoveKeepsMove`.
  - `TestOpenActionAlreadyOpenGuardAddsNothing`.
  - `TestUnmarkBreaksAfterOpenRemovesChainGuard`; `TestMarkBreaksAfterOpenAddsGuard`.
  - `TestMasterRemovedGuardIsNotRestored`.
  - `TestChainBeforeOpeningAppliesNothing` (falta de 12 na fila: nenhum status).
  - `TestOpenReactionWithBrokenChain` e `TestCloseTurnHappensUnopenedReactionChains`.
  - `TestFeintChecksBornOnOpen` (um por alvo personagem; passivo; CD = total da finta; parede não);
    `TestFeintCheckFollowsFeintEdit` (o mestre edita a condição da finta → CD muda; quem passa a
    passar aparece em `Feints`).
- [ ] **Step 2–4:** FAIL → implementar → PASS (`go test ./internal/domain/... ./internal/application/...`).
- [ ] **Step 5:** commit `feat(session): chains happen on open — open guard, skipped move, feint checks`.

---

### Task 6: Banco — migração, gateway da corrente, fechamento de turno

**Files:**
- Create: `migrations/20261210000000_skill_test_chains.sql`
- Create: `internal/gateway/pg/skilltest/chain.go`; Modify: `codec.go`, `repository.go`, `skilltest_integration_test.go`
- Modify: `internal/application/match/i_repository.go` (`TurnCloseData.Chains`), `internal/gateway/pg/round/persist_turn_close.go`
- Modify: `internal/gateway/pg/actioncodec/actioncodec.go` só se precisar (ver abaixo)

**Interfaces:**
- Consumes: `skilltest.Chain` (Tarefa 1).
- Produces:
  ```go
  // TurnCloseData ganha: Chains []skilltest.Chain — as correntes do turno (ação + reações), com
  // os testes de finta; gravadas na transação do turno, DEPOIS das linhas de actions.
  func WriteChains(ctx context.Context, tx pgx.Tx, matchUUID uuid.UUID, chains []skilltest.Chain) error
  func (r *Repository) ListChainsForMatch(ctx context.Context, matchUUID uuid.UUID) (map[uuid.UUID]skilltest.Chain, error) // por id de ação
  ```

Migração (Up e Down):
```sql
ALTER TABLE skill_tests ALTER COLUMN batch_uuid DROP NOT NULL;
ALTER TABLE skill_tests ADD COLUMN origin_kind VARCHAR(16) NOT NULL DEFAULT 'request';
ALTER TABLE skill_tests ADD COLUMN action_uuid UUID REFERENCES actions(uuid) ON DELETE CASCADE;
ALTER TABLE skill_tests ADD CONSTRAINT skill_tests_container CHECK (
  (origin_kind = 'request' AND batch_uuid IS NOT NULL AND action_uuid IS NULL) OR
  (origin_kind <> 'request' AND batch_uuid IS NULL AND action_uuid IS NOT NULL));
CREATE INDEX idx_skill_tests_action ON skill_tests(action_uuid) WHERE action_uuid IS NOT NULL;
ALTER TABLE actions ADD COLUMN chain JSONB; -- os passos [{kind, testId?}], NULL = sem corrente
```
(Down desfaz na ordem inversa; apaga antes as linhas de corrente para o `NOT NULL` voltar.)
`ordinal` de um teste de corrente = índice dele em `Chain.Tests`; a ordem real vem de `actions.chain`.
O `body` do teste ganha `display`, `public`, `bonus`, `breaksOverride`, `breaks`, `noDifficulty`
(`omitempty`; um teste de lote antigo lê os zeros). Um teste de finta: `origin_kind = 'feint'`.
`HappenedAt`/`GuardEffectID` não são gravados (só vivem no turno).

- [ ] **Step 1: teste de integração que falha** em `skilltest_integration_test.go`,
  `TestChainsRoundTrip`: gravar (via `round.PersistTurnClose` com `Chains`) uma ação com corrente
  [move, test(sem CD), test(CD 15, breaks override yes), attack] + um teste de finta com um leitor
  → `ListChainsForMatch` devolve passos na ordem, campos novos, leitores com `granted_at`.
  `TestChainCheckConstraint`: um `skill_tests` de corrente sem `action_uuid` é recusado pelo banco.
- [ ] **Step 2:** `go test -tags=integration ./internal/gateway/pg/skilltest/` → FAIL.
- [ ] **Step 3:** migração, codec, `WriteChains` (upsert por `uuid`, leitores com `ON CONFLICT DO
  NOTHING`), `ListChainsForMatch`, gravação no `PersistTurnClose` depois das `actions`. `LoadOpen` e
  `ListForMatch` dos lotes continuam só com `batch_uuid IS NOT NULL`.
- [ ] **Step 4:** `go test -tags=integration -p 1 ./internal/gateway/pg/...` PASS; `go vet -tags integration ./...`.
- [ ] **Step 5:** commit `feat(db): chain tests stored with their action (nullable batch, origin, actions.chain)`.

---

### Task 7: Sala (a) — fio de entrada, `action_chain_updated`, leitores, abertura, gravação

**Files:**
- Modify: `internal/app/game/message.go`, `action_mapper.go`, `room.go`, `turn_writes.go`, `skill_tests.go`
- Create: `internal/app/game/chain.go`, `internal/app/wire/skilltestwire/chain.go`
- Test: `internal/app/game/chain_e2e_test.go` (novo, no estilo dos `*_e2e_test.go` de status/testes)

**Interfaces:**
- Consumes: Tarefas 3, 5, 6.
- Produces (fio):
  ```go
  // ActionPayload ganha:
  Chain []ChainStepPayload        `json:"chain,omitempty"` // ação: a ordem (ausente = padrão)
  Tests []SkillTestSubjectPayload `json:"tests,omitempty"` // ação e reação: os testes, na ordem do toque
  type ChainStepPayload struct { Kind string `json:"kind"`; Test *int `json:"test,omitempty"` } // test = índice em tests
  // Servidor → cliente:
  const MsgTypeActionChainUpdated = "action_chain_updated"
  type ActionChainUpdatedPayload struct {
      ActionID uuid.UUID `json:"actionId"`
      TurnID   *uuid.UUID `json:"turnId,omitempty"` // presente quando a ação/reação está no turno aberto
      Chain    skilltestwire.Chain `json:"chain"`
  }
  // skilltestwire.Chain: { origin, actorId, steps: [{kind, testId?}], tests: [MasterCheck|PlayerCheck],
  //   feintChecks?: [...] (só mestre), happened: bool, effect?: {bonus, skipped, moveSkipped, interactSkipped} (só mestre) }
  // MasterCheck/PlayerCheck: os da fase 1 + display, public (mestre), bonus, breaks, breaksOverride (mestre),
  //   noDifficulty. Num PlayerCheck vale ViewFor (Tarefa 1).
  // match_full_state ganha chains: [ActionChainUpdatedPayload...] (sempre lista).
  ```
- Produces (sala): `grantChainViewersLocked(ch *skilltest.Chain, now time.Time)` — a regra da fase 1
  (`grantSkillTestViewersLocked`) por teste: `secret` → nenhum; `Public false` → o dono (PJ);
  `Public true` → dono + quem `seesCharacterLocked(ator)` agora. **Refatorar** a fase 1 para as duas
  usarem a mesma função por teste.

Regras:
- **Quem recebe `action_chain_updated`:** o mestre, **sempre** (toda mudança, inclusive na fila,
  com o resultado previsto); cada jogador só **depois de a corrente acontecer**, e só com os testes
  de que é leitor (`ViewFor`, `Display` do teste). Passos e ids vão a todo jogador que percebe o ator
  depois de acontecer (os passos compõem a ação). Antes de acontecer, o **dono** recebe só a
  declaração (passos, ids, assuntos) no `action_enqueued`/`ownQueue`/`reaction_attached` — campo
  `chain` na forma `skilltestwire.Chain` com `tests` só `{id, subject}` (helper `DeclaredChain`).
- **Ordem na abertura:** `piece_moved` (se o movimento não caiu) → `turn_opened` → `action_chain_updated`
  → `status_effects_updated` (a Guarda aberta) → `resolution_updated`. Na reação: depois de
  `reaction_opened`.
- **Movimento:** `announceOpenedTurn` não chama `applyOpenedMove` quando `a.Chain.MoveSkipped`.
- **Status:** os `Writes` de `ChainHappening` passam pelo caminho que os status já usam
  (`holdStatusEffectWritesLocked` + anúncio), sempre com turno aberto.
- **Gravação:** `persistClosedTurn` copia as correntes do turno (`session.Chains()` filtrado pelo
  turno, `Clone`) para `TurnCloseData.Chains` e, depois de montar, `ForgetClosedChains`. Os leitores
  de cada teste vão junto.
- Reconexão: `match_full_state.chains` com a mesma projeção.

- [ ] **Step 1: testes que falham** em `chain_e2e_test.go` (sala real, clientes falsos, como os
  e2e existentes):
  - `TestEnqueueWithChainOwnerSeesDeclarationOnly` (Review Focus 1).
  - `TestMasterGetsChainUpdatedOnEnqueue`.
  - `TestChainHappensOnOpenPlayersSeeIt` (público ligado: outro jogador vê; Visão: só dono).
  - `TestSecretChainTestReachesNoPlayer`.
  - `TestBrokenChainBeforeMoveDoesNotMovePiece`.
  - `TestBrokenChainAppliesOpenGuardOnOpen` (ordem das mensagens).
  - `TestChainPersistedWithTurnClose` (repositório falso recebe `Chains` com leitores).
  - `TestFullStateCarriesChains` (mestre: fila + turno; jogador: só os acontecidos).
- [ ] **Step 2–4:** FAIL → implementar → PASS (`go test ./internal/app/...`), `go vet ./...` e com tags.
- [ ] **Step 5:** commit `feat(game): chains on the wire — declaration, happening, viewers and the close`.

---

### Task 8: Sala (b) — comandos do mestre + caso de uso

**Files:**
- Create: `internal/application/match/chain_tests.go` (+ `_test.go`), `internal/app/game/chain_commands.go` (+ `chain_commands_e2e_test.go`)
- Modify: `message.go`, `room.go` (despacho)

**Interfaces:**
- Consumes: Tarefas 4, 5, 7.
- Produces (fio, cliente → servidor, **só o mestre**; `forbidden` com `Só o mestre mexe na corrente.`):
  ```text
  edit_chain_test   { testId, subject?, difficulty?, bias?, modifier?, displayMode?, public?, breaks? ("auto"|"yes"|"no") }
  remove_chain_test { testId }
  add_chain_test    { actionId, subject, position, difficulty?, bias?, modifier?, displayMode?, public? }
  reorder_chain     { actionId, order: [{kind, testId?}] }
  ```
  Resposta: `action_chain_updated` (projetado), depois os status da guarda; com turno aberto,
  `resolution_updated` ao mestre (o resolvedor lê `ChainEffect`). `remove_chain_test` que nega:
  `action_cancelled` ao mestre e ao dono (o registro "negado" é da Tarefa 10; aqui grava como um
  cancelamento pelo mestre, `cancelledBy` = mestre).
- `ChainTestsUC` (sem I/O, como `SkillTestsUC`): valida o fio, chama a sessão, devolve
  `ChainChange{Chain *skilltest.Chain; Happening matchsession.ChainHappening; Denied *action.Action}`.
- Leitores de um teste acrescentado depois de a corrente acontecer: concedidos na hora
  (`grantChainViewersLocked` só para os testes novos). Mudar `public`/`displayMode` depois de
  acontecer **não** tira nem dá linhas (a regra da fase 1: quem vê é fixado quando passa a ver); o
  `displayMode` muda o corte (`ViewFor`).
- Erros: `invalid_payload` (fio), `skill_test_invalid` (frases da Tarefa 4), `skill_test_not_found`,
  `forbidden`, `match_not_started`, `match_already_ended`.

- [ ] **Step 1: testes que falham:** UC (`TestChainTestsUCRefusesPlayer`, mapeamento de erros) e e2e
  (`TestEditChainTestGivesDifficultyUpdatesResolution`, `TestAddChainTestOnOpenTurnRollsAndShows`,
  `TestRemoveOnlyTestDeniesQueuedAction`, `TestReorderChainAfterOpen`, `TestPlayerCannotEditChain`).
- [ ] **Step 2–4:** FAIL → implementar → PASS; `go vet`.
- [ ] **Step 5:** commit `feat(game): master edits, adds, removes and reorders chain tests`.

---

### Task 9: Sala (c) — finta na projeção; card "configurando a reação"

**Files:**
- Modify: `internal/domain/match/service/projection.go` (+ `projection_test.go`), `internal/app/game/room.go` (`viewerFor`)
- Create: `internal/app/game/reaction_configuring.go` (+ `reaction_configuring_e2e_test.go`)
- Modify: `message.go`

**Interfaces:**
- Produces:
  ```go
  // service.Viewer ganha: PerceivedFeints map[uuid.UUID]bool // ações cuja finta este leitor percebeu
  // ProjectAction: com o turno aberto, a feint vai a quem SeesAllOf OU PerceivedFeints[a.GetID()].
  ```
  ```text
  cliente → servidor (o dono de um alvo personagem da ação aberta; o mestre pelo NPC):
    configuring_reaction { actorId, configuring: bool }
  servidor → mestre:
    reaction_configuring { turnId, actorId, configuring: bool }
  match_full_state (só mestre): configuringReactions: [{ turnId, actorId }] (sempre lista)
  ```
- `viewerFor` preenche `PerceivedFeints` com as ações do turno aberto em que o leitor é leitor de um
  teste de finta que passou.

Regras do card (§5.7, §17.8):
- `configuring: true` de quem não é alvo da ação aberta, ou sem turno → `game_error`
  (`Só quem é alvo da ação aberta pode reagir a ela.`, a frase que já existe).
- Some (`configuring: false` ao mestre) quando: o jogador manda `false`; a conexão dele cai. Some **sem
  mensagem** quando a reação chega (`reaction_attached` já diz ao mestre) e quando o turno fecha
  (`turn_closed`). **Não segura** o `close_turn`.
- Repetir `true` não reenvia nada.

Entrega da finta percebida: a `turn_opened` já saiu sem ela e a finta não é da corrente, então o dono
do alvo que passou recebe uma mensagem própria, **`feint_perceived`** `{ turnId, actionId, targetId,
feint: { skillName }, test: PlayerCheck }` (o teste dele contra a finta; o `test` segue `ViewFor` com
modo `afterRoll`, porque o leitor só existe quando passou). Sai logo depois do `action_chain_updated`
da abertura (ou na hora em que uma edição do mestre o faz passar). Reconexão: o `turn_opened`/
`openTurn` do `match_full_state` já vem com a `feint` para ele (pelo `PerceivedFeints`).

- [ ] **Step 1: testes que falham:** `TestProjectActionFeintForPerceiver` (projection), e2e
  `TestTargetWhoPassesSeesFeint`, `TestTargetWhoFailsSeesNoFeint`, `TestFeintPublicAfterClose`,
  `TestConfiguringCardReachesMaster`, `TestConfiguringCardClearsOnDisconnect`,
  `TestConfiguringCardDoesNotBlockClose`, `TestConfiguringRefusedForNonTarget`.
- [ ] **Step 2–4:** FAIL → implementar → PASS; `go vet`.
- [ ] **Step 5:** commit `feat(game): perceived feints and the configuring-reaction card`.

---

### Task 10: Negar com causa (depois do #122)

**Pré-condição:** `gh pr view 122 --json state`. Se **MERGED**: `git fetch && git rebase origin/main`
e seguir. Se **aberto**: seguir **sem** depender dele (coluna própria abaixo) e anotar no PR o conflito
previsto. Não esperar.

**Files:**
- Create: `migrations/20261210000001_cancelled_actions_denied.sql` (`ALTER TABLE cancelled_actions ADD COLUMN denied BOOLEAN NOT NULL DEFAULT false`)
- Modify: `internal/domain/cancelledaction/record.go`, `internal/gateway/pg/cancelledaction/repository.go` (+ integração), o registro na sala (`cancelled_action_record.go` se o #122 entrou; senão onde o `cancel_action` monta o registro), `internal/application/match/get_match_history.go` + `internal/app/api/match/get_match_history.go`
- Test: integração do gateway; e2e `TestDeniedActionRecordedAsDenied`; histórico `TestHistoryShowsDenied`.

Regras: a ação negada é gravada em `cancelled_actions` com `cancelled_by` = mestre e `denied = true`
(fora de turno na hora; com turno aberto no fechamento, a regra do `cancel_action`). `action_cancelled`
ganha `denied: true` (mestre e dono). Histórico (`actionCancelled`): `denied: true`.

- [ ] Steps: teste que falha → implementar → integração `-p 1` + `go test ./...` → commit
  `feat: denied chain test-only actions are recorded as denied`.

---

### Task 11: Histórico (REST) — corrente, finta, `granted_at`

**Files:**
- Modify: `internal/application/match/get_match_history.go` (+ testes), `internal/app/api/match/get_match_history.go` (+ testes humatest)

**Interfaces:**
- Consumes: `ListChainsForMatch` (Tarefa 6), `skilltestwire.Chain` (Tarefa 7).
- Produces: em `turns[].action` e em cada reação do turno, `chain` (a mesma forma do
  `action_chain_updated`, projetada para o leitor), e a `feint` da ação visível ao alvo que a
  percebeu (o turno do histórico está sempre fechado: a regra de hoje já a mostra a todos que veem a
  ação — confirmar, e então só a corrente é nova).
- **`granted_at` (T13):** uma função só, `skilltest.SeesInHistory(c *Check, player uuid.UUID) bool`
  = existe linha do jogador com `GrantedAt <= ResolvedAt` (teste sem `ResolvedAt`: `GrantedAt <=
  agora`). `skillTestBatchFor` (fase 1) passa a usá-la também.

- [ ] Steps: testes que falham (`TestHistoryChainProjectedPerViewer`, `TestHistoryLateViewerDoesNotSeePast`,
  `TestHistorySecretChainTestMasterOnly`) → implementar → PASS → commit
  `feat(history): chains in the turn history; viewers count from granted_at`.

---

### Task 12: Docs

**Files:**
- `docs/dev/api/match-skill-tests.md` — seções novas: "A corrente" (envio, passos, ordem padrão, o que
  o jogador vê antes/depois, `action_chain_updated`, os quatro comandos do mestre, a finta, o card,
  erros, ordem das mensagens, reconexão, gravação); tirar de "O que ainda não existe" o que entrou.
- `docs/dev/api/match-combat-ws.md` — `enqueue_action`/`attach_reaction` com `chain`/`tests`;
  `skills[]` marcado legado; §10: tirar a lacuna "a corrente não é executada"; `match_full_state`
  (`chains`, `configuringReactions`); `action_cancelled.denied`.
- `docs/dev/api/match-history.md` — `chain` nas ações e reações; `denied`; `granted_at`.
- `docs/dev/match/skill-tests.md` — "Fase 2": T1–T15, o `Walk`, a tabela "O que as fases seguintes
  herdam" atualizada (armazenamento fora de lote **feito**; pendência do `granted_at` **fechada**).
- `docs/dev/match/combat-engine.md` — "A corrente de testes": tirar o "⛔ Nada disso está em código",
  descrever o que existe e apontar para `skill-tests.md`; a tabela "O que cada condição move" (o
  `ChainEffect`).
- `docs/game/testes.md` — a corrente para quem joga (exemplo do salto mortal com espada; patamar do
  10; o empate da regra; "um teste de perícia dentro de uma ação compõe a ação, ou seja, faz parte
  dela"; a finta). `docs/game/combate/reacoes.md` — a reação com teste e "leva o golpe, a defesa do
  corpo ainda reduz".
- `docs/documentation-map.yaml` — os arquivos novos (`chain*.go`, `reaction_configuring.go`,
  `skilltestwire/chain.go`, migrações) → os docs acima.
- `AGENTS.md` — "Testes de perícia — fase 2" em Known Issues (o que é deliberado: finta só decide
  quem vê, `skills[]` legado, fila perde a corrente no reinício, ordem por barra fora).
- `.github/instructions/domain-map.instructions.md` — linha do `skilltest`.

- [ ] Commit `docs: skill tests phase 2 — chain contract, history, engine and game docs`.

---

### Task 13: Verificação final, smoke, PR (o orquestrador)

- [ ] `go build ./... && go vet ./... && go vet -tags integration ./... && go vet -tags smoke ./...`
- [ ] `go test ./...` e `go test -tags=integration -p 1 ./internal/gateway/pg/...`
- [ ] `golangci-lint run` (sem teto).
- [ ] Revisão do branch inteiro (requesting-code-review), correções.
- [ ] Smoke WS real (`go run ./cmd/devseed`, `docs/dev/seed.md`; `make migrate-up` antes): jogador
  envia ataque + Acrobacia; mestre dá CD, abre; falta de 10+ → Guarda aberta, ataque não acontece;
  reação com teste; finta percebida; card configurando. Contas seed (nunca derrubar a aba do dono).
- [ ] PR com "O que verifiquei / o que não consegui", "Decisões tomadas" (T1–T15), link do spec e
  plano; commitar junto o spec (§17, PT e EN).
- [ ] `./dev-checkout.sh feat/skill-tests-phase2` se sobrou algo não verificado.
