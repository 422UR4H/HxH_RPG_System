# Testes de perícia e atributo — Fase 1 (back) — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** o mestre pede um teste de perícia ou atributo a um ou mais personagens (o lote), os
jogadores clicam para rolar, os NPCs rolam sozinhos, a falha aplica status e dano, e o mestre
conclui o lote. Só o back, com o contrato para o front.

**Architecture:** pacote de domínio novo `internal/domain/skilltest` (o teste é uma entidade; o lote
é o que o contém nesta fase). A `MatchSession` guarda os lotes abertos e rola; o caso de uso
`SkillTestsUC` aplica o que a falha causa, devolvendo uma `StatusEffectChange` que a sala assenta
pelo caminho que os status já usam. Três tabelas novas (lote, teste, "teste × quem vê") e uma de
preferências do usuário.

**Tech Stack:** Go 1.23, pgx, goose, WebSocket (`internal/app/game`), Huma (REST do histórico).

**Spec:** `docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` — §3, §4 (menos §4.4) e
as respostas da **§16** (L1–L10). Depende de `2026-11-15-status-effects-design.pt-br.md`.
**Branch:** `feat/skill-tests-phase1` (do `main` depois do #120).

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Desenho + lacunas (L1–L10 respondidas na §16 do spec) | feito |
| 1. Domínio `skilltest` + leitura de status por atributo e face | feito (dfb581eb) |
| 2. Sessão: lotes, rolagem, troca, conclusão, dano e morte | feito (9103441a, c93c6995) |
| 3. Caso de uso `SkillTestsUC`: guarda e o que a falha causa | feito (2be07591) |
| 4. Banco: migração, gateways, fechamento de turno e fim de partida | feito (67e13799) |
| 5. Sala (a): pedir, rolar, projeção, gravação | feito (272b10d7) |
| 6. Sala (b): troca, concluir, preferência, reconexão, carga ao nascer | feito (f87139e0) |
| 7. Histórico (REST) | feito (0ba028cf) |
| 8. Docs: contrato, histórico, dev, jogo, mapa | feito (00023212) |
| 9. Verificação final, smoke, PR | feito (revisão final + correções 0cdfec30, ccf50071; smoke WS real) |

## Global Constraints

- Código (identificadores, títulos de teste) em **inglês**; comentários, mensagens ao usuário e docs
  em **português**. `error.message` é uma frase em português (`errtext.Sentence`/`errtext.Wrap`),
  nunca `err.Error()` (ver `internal/app/game/error_text.go`).
- Wire em **camelCase**.
- Testes: `testing` padrão, table-driven, pacote `_test`. Gateway com `//go:build integration` e
  `pgtest`. Depois de cada tarefa: `go vet ./... && go vet -tags=integration ./... && go vet -tags smoke ./...`.
- A sessão não tem trava própria: todo acesso sob `r.mu` (escrita nos comandos que rolam).
- **Rolou uma vez, nunca de novo** (`RollAttempts`, `TopUp`): nenhum caminho re-sorteia dados de um
  teste que já caiu.
- **Regra da casa de gravação:** fora de turno, grava na hora; com turno aberto, vale ao vivo e
  grava no fechamento (`turnWrites` → `TurnCloseData`); falha cura na próxima gravação.
- **Um comando, uma transação:** os status, as barras e o lote que um comando mudou vão na mesma
  transação.
- Ao commitar, adicione arquivos **pelo nome**.
- Valores do spec: CD rápida 10/15/20/25/30/40 é do front (o back recebe o número); dados aceitos
  na CD e no dano: **D4, D6, D8, D10, D12, D20**; "metade no sucesso" = metade do dano bruto,
  **arredondada para baixo**, antes da defesa; patamar do 10 não se aplica nesta fase.

## Review Focus

1. **Vazamento por modo e por visibilidade.** Um jogador nunca recebe um teste secreto (modo 4)
   nem um teste que não é dele quando "Público" está desligado — nem no `skill_test_batch_updated`,
   nem no `match_full_state`, nem no histórico. No modo 3, nenhum campo deixa deduzir a CD (nem
   `difficulty`, nem `margin`). Com troca pendente, nem o próprio jogador vê o resultado. → testes
   na Tarefa 1 (`TestViewFor`), na 5 (e2e) e na 7 (histórico).
2. **Clique duplo / reenvio.** O segundo `roll_skill_test` do mesmo teste é recusado e os dados não
   mudam; rolar depois de concluir é recusado. → Tarefa 2.
3. **Falha que aplica status que o personagem já tem.** Não é erro: aquele status é pulado (fica o
   que já está), o resto da consequência vale e o lote segue. → Tarefa 3.
4. **Personagem que sai da partida com teste aberto** (NPC removido). Rolar por quem falta e
   concluir não quebram: o teste dele fica "não rolou", sem consequência (não há ficha). → Tarefa 2.
5. **Reinício do servidor.** Um lote gravado fora de turno volta aberto quando a sessão nasce, com
   os dados já caídos; um lote criado com turno aberto que não fechou some com o turno. → Tarefas 4 e 6.

## Decisões do tech lead (vão para "Decisões tomadas" no PR)

- **D1 — O teste é uma entidade; o lote é só o primeiro contêiner.** `skilltest.Check` tem
  `Origin` (`OriginRequest` agora). A corrente (fase 2) é uma lista ordenada de `Check`s de origem
  `OriginAction`/`OriginReaction`; a margem que passa adiante é mais uma parcela do modificador no
  `Derive`, e o patamar do 10 é `Margin() <= -10`. Nada depende de duas barras de speed. Os testes
  que o sistema rola (fase 3, §10) são `Check`s com `Producer = system` e `OriginAutomatic`.
- **D2 — Quem produz o número é trocável (§3.4).** Os dados ficam no `Check` (`RollAttempts`)
  qualquer que seja a fonte, e `Producer` registra quem os produziu (`system`, `player`). O dado
  digitado (futuro) é outro valor de `Producer` que preenche `Attempts` sem passar pelo
  `RollSource`; o `Derive` não muda.
- **D3 — Visibilidade por jogador em tabela de relacionamento (§12).** `skill_test_viewers
  (test_uuid, player_uuid, match_uuid, granted_at)`, PK `(test_uuid, player_uuid)`, índice
  `(match_uuid, player_uuid)`. `granted_at` é o "quem vê daqui para frente" (§11). **A finta da
  fase 2** (o alvo vê a finta só se passar no teste contra ela, §16) é uma linha concedida depois,
  com o próprio `granted_at`: a tabela não amarra quem vê ao instante do pedido. Nesta fase as
  linhas nascem no pedido: secreto → nenhuma; "Público" desligado → o dono do personagem (PJ);
  ligado → o dono e cada jogador que **enxerga o personagem naquele instante**
  (`seesCharacterLocked`: névoa + Escondido). A tabela é específica dos testes: uma tabela genérica
  ("qualquer coisa × quem vê") perderia a chave estrangeira. A fase 5 cria as irmãs para ações e
  eventos de status, no mesmo formato, e migra `actions.hidden_from` e as listas JSON. Revelar a
  todos (e a compactação das linhas) não existe para testes nesta fase.
- **D4 — O lote vive na sessão e grava como retrato.** Cada mudança gera o retrato inteiro do lote
  (`Version` sobe a cada mudança); a gravação é upsert. A cura de uma gravação que falhou guarda
  só o retrato mais novo por lote (maior `Version`).
- **D5 — Teste passivo, NPC e falha automática resolvem no pedido** (sem clique): o passivo não
  rola (§3.3, L6), o NPC rola pelo sistema (§4.2), a falha automática não rola (L8).
- **D6 — Status da falha que o personagem já tem:** pulado, sem erro; o card do mestre diz qual foi
  pulado. A soma de intensidade/pontos na reaplicação é regra da fase 3.
- **D7 — A defesa que reduz o dano da falha subtrai o total dela** (spec §8, §9.1, L4): dano final =
  `max(0, bruto − total da defesa passiva)`, a defesa passiva lida como a defesa padrão (Defesa +
  valor base; Guarda aberta obriga a rolar). O golpe de combate de hoje usa outra forma
  (`ApplicableDefense`); reconciliar as duas é da fase 4 (dano que volta).
- **D8 — Morte pelo dano da falha:** HP abaixo do mínimo da barra aplica o Morto **na hora** (com
  turno aberto, ao vivo e gravado no fechamento), pelo mesmo caminho de status (a fila do morto cai
  por `dropRefusedByStatusLocked`).
- **D9 — "Público" e "Passivo" são do lote**, como o modo de mostrar (§4.1). O padrão de "Público"
  é calculado no servidor quando o pedido não o traz (tabela da §16, num lugar só:
  `skilltest.PublicByDefault`); o mestre recebe a tabela no `match_full_state` para mostrar o
  padrão.
- **D10 — A perícia é do lote**; o ajuste por personagem cobre CD, viés, modificador e o que a
  falha causa (§4.1).
- **D11 — Fim de partida com lote aberto:** o lote fica como está (não é concluído).

---

### Task 1: Domínio `skilltest` + leitura de status por atributo e face

**Files:**
- Create: `internal/domain/skilltest/{subject.go,check.go,batch.go,defaults.go,view.go,error.go}`
- Create: `internal/domain/skilltest/{subject_test.go,defaults_test.go,view_test.go,batch_test.go}`
- Modify: `internal/domain/statuseffect/roll_effect.go` (+ `roll_effect_test.go`)

**Interfaces:**
- Produces (pacote `skilltest`, importa `enum`, `statuseffect`, `match/entity/action`, `match/service`):
  ```go
  type Subject struct {
      Skill     enum.SkillName         // "" num teste de atributo
      Attribute enum.AttributeName     // "" num teste de perícia
      Face      statuseffect.TouchFace // só com Skill == enum.Tact; "" = toque
  }
  func ParseSubject(skill, attribute, face string) (Subject, error) // exatamente um dos dois; face só no Tato
  func (s Subject) Name() string                                    // o nome do enum (RollInput.SkillName)
  func (s Subject) StatusTest() statuseffect.Test                   // {Skill, Attribute, Face}

  type DisplayMode string // DisplayExplicit "explicit" | DisplayAfterRoll "afterRoll" (padrão) | DisplayHidden "hidden" | DisplaySecret "secret"
  func ParseDisplayMode(string) (DisplayMode, error) // "" → DisplayAfterRoll

  type Difficulty struct {
      Value  int
      Dice   []enum.DieSides // não vazio = CD rolada
      Rolled []int           // as faces que caíram (só na rolada)
  }
  type Damage struct {
      Fixed         int
      Dice          []enum.DieSides
      Rolled        []int
      Defendable    bool
      HalfOnSuccess bool
  }
  func (d Damage) Raw() int // Fixed + soma de Rolled
  type Failure struct {
      Statuses []statuseffect.Draft
      Damage   *Damage
  }
  type Producer string // ProducerSystem "system" | ProducerPlayer "player"
  type State string    // StateAwaiting "awaiting" | StateRolled "rolled" | StateSwapRequested "swapRequested" | StateNotRolled "notRolled"
  type OriginKind string // OriginRequest "request" (as fases 2/3 acrescentam action, reaction, automatic)
  type Origin struct { Kind OriginKind; BatchID uuid.UUID }

  type Viewer struct { PlayerID uuid.UUID; GrantedAt time.Time }
  type DamageResult struct { Raw, Defense, Final, NewHP int; DefenseRoll *service.RollOutcome }
  type Consequence struct {
      Applied []uuid.UUID          // ids dos efeitos aplicados
      Skipped []statuseffect.Kind  // já estavam no personagem (D6)
      Damage  *DamageResult
      Died    bool
  }
  type Check struct {
      ID, CharacterID uuid.UUID
      Origin          Origin
      Subject         Subject
      Difficulty      Difficulty
      Condition       action.RollCondition // viés + modificador do mestre
      Failure         Failure
      Attempts        action.RollAttempts
      Producer        Producer
      State           State
      SwapTo          *Subject            // pedido do jogador (só perícia ou atributo)
      Outcome         *service.RollOutcome // nil até resolver
      AutoFailKinds   []statuseffect.Kind  // quem causou a falha automática
      Consequence     *Consequence
      Viewers         []Viewer
      ResolvedAt      *time.Time
  }
  func (c *Check) Resolved() bool       // StateRolled || StateNotRolled
  func (c *Check) Passed() bool         // StateRolled && Outcome.Total >= Difficulty.Value (atingiu, passou)
  func (c *Check) Margin() (int, bool)  // Total − CD; false se não resolvido ou não rolou

  type Batch struct {
      ID, MatchID, MasterID uuid.UUID
      SceneID, RoundID      uuid.UUID
      TurnID                *uuid.UUID // turno aberto no pedido (o histórico o põe nele)
      Display               DisplayMode
      Public, Passive       bool
      Checks                []*Check
      CreatedAt             time.Time
      ConcludedAt           *time.Time
      RollMissing           *bool  // como foi concluído
      Version               int    // sobe a cada mudança (D4)
  }
  func (b *Batch) Check(id uuid.UUID) *Check
  func (b *Batch) Concluded() bool
  func (b *Batch) Clone() Batch // cópia profunda (retrato para gravar fora da trava)

  // defaults.go — a tabela da §16 (L1), num lugar só.
  func PublicByDefault(s Subject, failureKinds []statuseffect.Kind) bool
  type PrivateSubjects struct { Skills []enum.SkillName; Attributes []enum.AttributeName; TactFaces []statuseffect.TouchFace }
  func PrivateByDefault() PrivateSubjects

  // view.go — o corte por modo, para quem NÃO é o mestre (o mestre recebe o Check inteiro).
  type CheckView struct {
      ID, CharacterID uuid.UUID
      Subject         Subject
      State           State
      Producer        Producer
      Difficulty      *int
      Total           *int
      Dice            []int
      Critical, CriticalFailure, AutoFailed bool
      Passed          *bool
      Margin          *int
      SwapTo          *Subject // só o dono
      AutoFailKinds   []statuseffect.Kind // a sala filtra pelo que o leitor vê (L8)
  }
  func ViewFor(c *Check, mode DisplayMode, isOwner bool) (CheckView, bool) // false = o leitor não recebe este teste
  ```
- Produces (`statuseffect`): `Test` ganha `Attribute enum.AttributeName` e `Face TouchFace`;
  `func AptitudeOfAttribute(a enum.AttributeName) Aptitude`.

- [ ] **Step 1: testes que falham** — `TestParseSubject` (perícia; atributo; os dois → erro; nenhum
  → erro; face fora do Tato → erro; face desconhecida → erro; Tato sem face → `Face ""`);
  `TestPublicByDefault` (casos da §16: `Vision`/`Hearing`/`Smell`/`Taste` → false; `Tact` face
  `touch` e `preemption` → false, `balance` → true; `SelfKnowledge` → false; atributo mental
  `Resilience`/`Adaptability`/`Judgment`/`Creativity` → false; `Stealth`, `Feint`, `Acrobatics`,
  `Strength` (atributo), `Conscience` → true; `Acrobatics` com falha `[KindPoisoned]` → false;
  com `[KindProne]` → true); `TestViewFor` (tabela: secreto → `false`; troca pendente → só
  `State`/`SwapTo`(dono), sem `Total`/`Passed`/`Difficulty`; explícito aguardando → `Difficulty`
  presente, `Total` nil; depois da rolagem aguardando → `Difficulty` nil; depois da rolagem
  resolvido → `Difficulty`, `Total`, `Passed`, `Margin`; escondido resolvido → `Total` e `Passed`
  presentes, `Difficulty` e `Margin` nil; não-dono nunca recebe `SwapTo`); `TestCheckPassed` (CD
  15, total 15 → passou; 14 → não; `StateNotRolled` → não); `TestDamageRaw`; em `statuseffect`,
  `TestRollEffectOf` ganha: Fraqueza física pesa no atributo `Strength`; Fraqueza mental pesa em
  `Creativity` e não em `Strength`; Tato no equilíbrio pesa num teste `Tact`/`balance` e **não** num
  `Tact` sem face (que continua lido como toque — os chamadores de hoje não mudam).
- [ ] **Step 2:** `go test ./internal/domain/skilltest/ ./internal/domain/statuseffect/` → FAIL.
- [ ] **Step 3: implementar.** `RollEffectOf`: aptidão = `AptitudeOfSkill(t.Skill)` ou, sem perícia,
  `AptitudeOfAttribute(t.Attribute)`; `senseReaches` compara a face do escopo com `t.Face`
  (`""` = toque). Atributos: físicos (`Resistance`…`Constitution`) → físico; mentais → mental;
  `Flame`/`Conscience` → espiritual.
- [ ] **Step 4:** testes passam; `go vet ./...`.
- [ ] **Step 5: Commit** — `feat(skilltest): add the skill test domain and attribute/face status reads`.

### Task 2: Sessão — lotes, rolagem, troca, conclusão, dano e morte

**Files:**
- Create: `internal/domain/match/matchsession/skill_tests.go`, `skill_tests_test.go`
- Modify: `internal/domain/match/matchsession/match_session.go` (campo `skillTests map[uuid.UUID]*skilltest.Batch` nos dois construtores), `death.go`

**Interfaces:**
- Consumes: Task 1.
- Produces (todos sob `r.mu` do chamador; `now` já truncado em µs):
  ```go
  // Entrada do pedido (o fio monta; o UC valida o mestre).
  type SkillTestSpec struct {
      Difficulty *skilltest.Difficulty // Value OU Dice (a sessão rola Dice uma vez)
      Bias, Modifier *int
      Failure *skilltest.Failure       // Damage.Dice é rolado uma vez aqui
  }
  type SkillTestRequest struct {
      Subject    skilltest.Subject
      Display    skilltest.DisplayMode
      Public     *bool // nil = skilltest.PublicByDefault(Subject, todos os kinds de falha do lote)
      Passive    bool
      Shared     SkillTestSpec
      Characters []SkillTestCharacter // {CharacterID uuid.UUID; Override SkillTestSpec}
  }
  func (s *MatchSession) RequestSkillTests(masterUUID uuid.UUID, req SkillTestRequest, now time.Time) (*skilltest.Batch, []*skilltest.Check, error)
  func (s *MatchSession) RollSkillTest(playerUUID, testID uuid.UUID, swapTo *skilltest.Subject, now time.Time) (*skilltest.Batch, *skilltest.Check, error)
  type SwapDecision struct {
      Kind       string // "accept" | "deny" | "replace"
      Subject    *skilltest.Subject    // só em replace
      Difficulty *skilltest.Difficulty // opcional, em accept/replace
      Bias       *int                  // opcional, em accept/replace
  }
  func (s *MatchSession) DecideSkillTestSwap(testID uuid.UUID, d SwapDecision, now time.Time) (*skilltest.Batch, *skilltest.Check, error)
  func (s *MatchSession) ConcludeSkillTestBatch(batchID uuid.UUID, rollMissing bool, now time.Time) (*skilltest.Batch, []*skilltest.Check, error)
  func (s *MatchSession) SkillTestBatches() []*skilltest.Batch            // abertos, na ordem de criação
  func (s *MatchSession) LoadSkillTestBatches(bs []*skilltest.Batch)      // reidratação
  func (s *MatchSession) ForgetConcludedSkillTests()                      // tira os concluídos da memória depois de gravados
  // Dano da falha (D7) e morte (D8):
  func (s *MatchSession) DamageFromSkillTest(charID uuid.UUID, raw int, defendable bool) (skilltest.DamageResult, *DamagedCharacter, error)
  func (s *MatchSession) DeathBySystem(charID uuid.UUID, now time.Time) (statuseffect.Write, bool) // o Morto se o HP ficou abaixo do mínimo e ainda não está morto; marca everDead; NÃO mexe na fila
  ```
  Os `[]*skilltest.Check` devolvidos são os que **resolveram neste comando** (o UC aplica o que a
  falha causa só a eles). Um teste com troca pendente resolve no `DecideSkillTestSwap`.
  Erros novos em `matchsession/error.go`, todos frases (`errtext`): `ErrSkillTestNotFound`
  ("Esse teste não existe mais."), `ErrSkillTestNotYours` ("Esse teste não é do seu personagem."),
  `ErrSkillTestAlreadyRolled` ("Esse teste já foi rolado."), `ErrSkillTestConcluded` ("Esse teste já
  foi concluído."), `ErrSkillTestNoSwap` ("Não há troca pedida nesse teste."), `ErrSkillTestInvalid`
  (base das recusas de pedido; mensagens: "Escolha ao menos um personagem.", "Um personagem foi
  escolhido duas vezes.", "Escolha a CD do teste.", "A CD precisa ficar entre 0 e 999.", "Esse dado
  não existe.", "Escolha entre 1 e 20 dados.", "O dano precisa ser 0 ou mais.", "O Morto entra só
  pela regra.", "Escolha a perícia ou o atributo."). Cada `Draft` da falha é validado no pedido
  pelo mesmo `statuseffect.Apply` (sobre um conjunto vazio, descartando o resultado), para a recusa
  vir no envio e não no clique; o erro de status sobe como está (o fio o traduz como
  `status_effect_invalid`).

- [ ] **Step 1: testes que falham** (`skill_tests_test.go`, `RollSource` roteirizado):
  - `TestRequestSkillTests_SharedAndOverride` — 3 personagens, CD 15 para todos e CD 20 no segundo;
    `Version == 1`; cada `Check` em `StateAwaiting`, `Producer` vazio, `Attempts` vazios.
  - `TestRequestSkillTests_RolledDifficultyOnce` — CD rolada `[D10, D10]` com fonte `4, 6` → todos
    os testes com `Value 10`, `Rolled [4 6]`; um override rolado tira os próprios dados.
  - `TestRequestSkillTests_DamageDiceOnce` — dano `[D6, D6]` rolado uma vez para o lote.
  - `TestRequestSkillTests_NPCRollsAtOnce` — NPC: `StateRolled`, `ProducerSystem`, devolvido como
    resolvido; PJ fica aguardando.
  - `TestRequestSkillTests_PassiveResolvesWithoutDice` — passivo, total = valor + 11, sem dados;
    com viés +1 rola (regra que já existe).
  - `TestRequestSkillTests_AutoFail` — Inconsciente: `AutoFailed`, total 0, `AutoFailKinds`
    contém `unconscious`, resolvido sem clique.
  - `TestRequestSkillTests_PublicDefault` — `Public nil` + `Vision` → false; + `Acrobatics` → true;
    `Public` explícito vence.
  - `TestRequestSkillTests_Refusals` — personagem desconhecido (`ErrCharSheetNotFound`), repetido,
    sem CD, dado inválido, `dead` na falha.
  - `TestRollSkillTest` — o dono rola: `ProducerPlayer`, `StateRolled`, total = dados + valor da
    perícia; outro jogador → `ErrSkillTestNotYours`; segunda vez → `ErrSkillTestAlreadyRolled` e
    `Attempts` iguais; depois de concluir → `ErrSkillTestConcluded`; `Version` sobe.
  - `TestRollSkillTest_AttributeValue` — teste de atributo lê `GetValueForTestOfAttribute`.
  - `TestRollSkillTest_SwapRequested` — com `swapTo`: dados caem, `StateSwapRequested`,
    `Outcome` nil, não devolvido como resolvido.
  - `TestDecideSkillTestSwap` — accept: mesmos dados, valor da perícia pedida; deny: mesmos dados,
    perícia original; replace: terceira perícia; `Difficulty`/`Bias` ajustados valem; sem troca
    pendente → `ErrSkillTestNoSwap`.
  - `TestConcludeSkillTestBatch` — `rollMissing=true`: quem aguardava rola (`ProducerSystem`),
    resolvido, `RollMissing=true`; `false`: quem aguardava → `StateNotRolled`; troca pendente →
    Negar nos dois casos (L7); concluir duas vezes → `ErrSkillTestConcluded`.
  - `TestConcludeSkillTestBatch_RemovedCharacter` — ficha que saiu da sessão: `StateNotRolled`, sem
    erro.
  - `TestDamageFromSkillTest` — bruto 20, Defesa com valor 3 → defesa 14 (3 + 11), final 6, HP
    desce 6; `defendable=false` → final 20; Guarda aberta → a defesa rola (fonte roteirizada).
  - `TestDeathBySystem` — HP abaixo do mínimo → `Write` com `KindDead` e `ChangeApplied`; já morto
    → false; HP no mínimo → false.
- [ ] **Step 2:** `go test ./internal/domain/match/matchsession/ -run 'SkillTest|DeathBySystem'` → FAIL.
- [ ] **Step 3: implementar.** A leitura do teste reusa `deriveCheck` com um `action.RollCheck`
  emprestado (os `Attempts` do `Check`), `RollInput{SkillName: Subject.Name(), SkillValue,
  Passive: batch.Passive, Condition, Status: StatusRollOf(efeitos, Subject.StatusTest())}`; a
  falta (`Short`) tira os dados uma vez, como hoje. `applyDeaths` passa a usar `DeathBySystem` para
  cada ficha e continua tirando a fila ele mesmo (refactor, sem mudar comportamento:
  `death_test.go` passa como está). `DamageFromSkillTest` usa o caminho de `applyDamage`.
- [ ] **Step 4:** pacote inteiro verde (`go test ./internal/domain/match/...`); `go vet ./...`.
- [ ] **Step 5: Commit** — `feat(matchsession): hold, roll, swap and conclude skill test batches`.

### Task 3: Caso de uso `SkillTestsUC` — guarda e o que a falha causa

**Files:**
- Create: `internal/application/match/skill_tests.go`, `skill_tests_test.go`

**Interfaces:**
- Consumes: Task 2; `StatusEffectChange`, `HPChange`, `ErrNotMatchMaster`, o `guard` de `status_effects.go`.
- Produces:
  ```go
  type SkillTestChange struct {
      Batch  skilltest.Batch     // retrato (Clone) depois do comando
      Status StatusEffectChange  // status aplicados, HP movido, Mortos — a sala assenta como os status
  }
  type ISkillTests interface {
      Request(s *matchsession.MatchSession, masterUUID, callerUUID uuid.UUID, req matchsession.SkillTestRequest, now time.Time) (SkillTestChange, error)
      Roll(s *matchsession.MatchSession, callerUUID, testID uuid.UUID, swapTo *skilltest.Subject, now time.Time) (SkillTestChange, error)
      DecideSwap(s *matchsession.MatchSession, masterUUID, callerUUID, testID uuid.UUID, d matchsession.SwapDecision, now time.Time) (SkillTestChange, error)
      Conclude(s *matchsession.MatchSession, masterUUID, callerUUID, batchID uuid.UUID, rollMissing bool, now time.Time) (SkillTestChange, error)
  }
  func NewSkillTestsUC() *SkillTestsUC
  ```
  Para cada teste resolvido no comando: falhou → cada `Draft` da falha por `statuseffect.Apply`
  (`ErrAlreadyApplied` → `Consequence.Skipped`, D6; os efeitos novos vão em `Status.Writes` com
  `ChangeApplied`, `HiddenChanged` como no `Apply` de status) e o dano por
  `DamageFromSkillTest` (→ `Status.HP`); passou com `HalfOnSuccess` → metade do bruto (`raw/2`,
  inteiro ≥ 0) pela mesma defesa; HP abaixo do mínimo → `DeathBySystem` (→ `Status.Writes`,
  `Consequence.Died`). `StateNotRolled` conta como falha. Grava a `Consequence` no `Check` e sobe
  `Version`.
- [ ] **Step 1: testes que falham** — `TestSkillTestsUC_RequestGuard` (não mestre → `ErrNotMatchMaster`;
  partida encerrada → `ErrMatchEnded`); `TestSkillTestsUC_FailureAppliesStatusesAndDamage`
  (Caído + dano 8 sem defesa: efeito na sessão, `Status.HP` com Delta −8, `Consequence` preenchida);
  `TestSkillTestsUC_AlreadyHasStatus` (já Caído: `Skipped [prone]`, dano ainda vale, sem erro);
  `TestSkillTestsUC_HalfOnSuccess` (bruto 9, passou → 4 antes da defesa);
  `TestSkillTestsUC_DeathOnFailure` (dano leva abaixo do mínimo → `dead` em `Status.Writes`);
  `TestSkillTestsUC_NotRolledFails` (concluir sem rolar aplica a falha);
  `TestSkillTestsUC_SwapPendingNoConsequence` (troca pendente: nada aplicado até a decisão).
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** `go test ./internal/application/match/` verde; vet.
- [ ] **Step 5: Commit** — `feat(match): apply what a failed skill test causes`.

### Task 4: Banco — migração, gateways, fechamento de turno e fim de partida

**Files:**
- Create: `migrations/20261208000000_skill_tests.sql`
- Create: `internal/gateway/pg/skilltest/{repository.go,codec.go,skilltest_integration_test.go}`
- Create: `internal/gateway/pg/userpref/{repository.go,userpref_integration_test.go}`
- Modify: `internal/application/match/i_repository.go` (`TurnCloseData.SkillTests`, `MatchEndData.SkillTests`), `internal/gateway/pg/round/persist_turn_close.go`, `persist_match_end.go` (+ testes de integração deles)

**Interfaces:**
- Migração (Up e Down; comentários em português, como as de status):
  - `skill_test_batches(uuid PK, match_uuid FK matches ON DELETE CASCADE, scene_uuid, round_uuid, turn_uuid NULL — sem FK, como status_effect_events —, version INT, concluded_at NULL, body JSONB NOT NULL, created_at)`, índice `(match_uuid, created_at)`, parcial `(match_uuid) WHERE concluded_at IS NULL`.
  - `skill_tests(uuid PK, batch_uuid FK skill_test_batches ON DELETE CASCADE, match_uuid, character_sheet_uuid FK character_sheets ON DELETE CASCADE, state VARCHAR(16), body JSONB NOT NULL)`, índice `(batch_uuid)`.
  - `skill_test_viewers(test_uuid FK skill_tests ON DELETE CASCADE, player_uuid FK users ON DELETE CASCADE, match_uuid, granted_at TIMESTAMPTZ, PRIMARY KEY (test_uuid, player_uuid))`, índice `(match_uuid, player_uuid)`.
  - `user_preferences(user_uuid PK FK users ON DELETE CASCADE, skill_test_roll_missing BOOLEAN NOT NULL DEFAULT TRUE, updated_at TIMESTAMPTZ NOT NULL)`.
- Produces:
  ```go
  // pgskilltest
  func NewRepository(q Querier) *Repository // aceita pool ou pgx.Tx (como pgstatuseffect)
  func (r *Repository) Write(ctx context.Context, batches []skilltest.Batch, ops []statuseffect.Write, bars []appmatch.SheetStatusBars) error
  //   UMA transação: os status e as barras (pgstatuseffect.NewRepository(tx).Write) e depois cada
  //   lote (upsert por uuid só se version maior que a gravada; testes upsert; viewers ON CONFLICT DO NOTHING).
  func (r *Repository) LoadOpen(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Batch, error)
  func (r *Repository) ListForMatch(ctx context.Context, matchUUID uuid.UUID) ([]skilltest.Batch, error) // com viewers; para o histórico
  // pguserpref
  func (r *Repository) SkillTestRollMissing(ctx context.Context, userUUID uuid.UUID) (bool, error) // sem linha → true
  func (r *Repository) SetSkillTestRollMissing(ctx context.Context, userUUID uuid.UUID, v bool) error
  ```
  `body` é o lote/teste inteiro num formato de armazenamento do gateway (`codec.go`, structs com
  tags json próprias; nunca o tipo de domínio direto). Uma ficha apagada no meio: o teste é pulado
  sem falhar o lote (como os eventos de status).
- [ ] **Step 1: testes de integração que falham** — `TestSkillTestRepository`: "write and load open"
  (ida e volta preserva dados, CD rolada, falha, consequência, viewers); "older version does not
  overwrite"; "concluded is not open"; "statuses and batch in one transaction" (um status inválido
  desfaz o lote); "deleted sheet is skipped". `TestUserPreferences`: "default true", "set and read".
  `PersistTurnClose`/`PersistMatchEnd`: "writes skill test batches in the transaction".
- [ ] **Step 2:** `go test -tags=integration ./internal/gateway/pg/skilltest/ ./internal/gateway/pg/userpref/` → FAIL.
- [ ] **Step 3:** implementar. **Step 4:** `go test -tags=integration -p 1 ./internal/gateway/pg/...` verde; vet com as três tags.
- [ ] **Step 5: Commit** — `feat(gateway): persist skill test batches, viewers and the roll-missing preference`.

### Task 5: Sala (a) — pedir, rolar, projeção, gravação

**Files:**
- Create: `internal/app/game/skill_tests.go`, `skill_tests_e2e_test.go`
- Modify: `message.go` (tipos e payloads), `room.go` (roteamento: 4 `case`), `room_deps.go` (`SkillTestsUC appmatch.ISkillTests`, `SkillTestRepo`, `UserPrefRepo`), `turn_writes.go` (`skillTests map[uuid.UUID]skilltest.Batch`), `history_record.go`/`persistClosedTurn` (drena para `TurnCloseData.SkillTests`; falha → volta para pendentes), `unwritten.go`, `cmd/game/` (ligar as dependências)

**Interfaces:**
- Fio (camelCase):
  - `request_skill_test` (mestre): `{displayMode?, public?, passive?, subject:{skill?|attribute?, face?}, difficulty:{value?|dice?:[4,6,…]}, bias?, modifier?, failure?:{statuses?:[<payload do apply_status_effect sem characterIds/actionId>], damage?:{value?|dice?, defendable, halfOnSuccess}}, characters:[{characterId, difficulty?, bias?, modifier?, failure?}]}`.
  - `roll_skill_test` (jogador dono): `{testId, swapTo?:{skill?|attribute?, face?}}`.
  - `skill_test_batch_updated` (servidor → por destinatário): `{batch:{id, displayMode, createdAt, concludedAt?, tests:[…]}}`; o mestre recebe também `public`, `passive`, `rollMissing?` e, por teste, `difficulty` (com `dice`/`rolled`), `bias`, `modifier`, `failure`, `consequence`, `swapTo`, `outcome` completo; o jogador recebe `CheckView` (`ViewFor`), com `autoFailedBy` filtrado pelos efeitos que ele vê (`statuseffect.Listed`; vazio = "status desconhecido", L8). Quem não vê nenhum teste do lote não recebe nada.
- Produces: `func (r *Room) runSkillTestChange(client *Client, op func(*matchsession.MatchSession, time.Time) (appmatch.SkillTestChange, error))` — sob `r.mu`: `statusBeforeLocked`, o UC, os viewers dos testes novos (D3, só no pedido), `settleStatusChangeLocked(…, statusUndo{allowed: false})`, `holdSkillTestWriteLocked(batch)` (turno aberto → `turnWrites.skillTests[id]`; fora → `unwrittenSkillTests[id]`, maior `Version` vence); sem a trava: `flushSkillTests()` (UMA chamada `SkillTestRepo.Write` com os lotes pendentes + `unwrittenStatusEffects` + barras de `unwrittenSheets`, descartando o prefixo copiado como `flushStatusEffects`), `announceStatusChange`, e o `skill_test_batch_updated` a cada destinatário pela pista direta (mestre primeiro). Erros pelo `skillTestErrorCode`: `forbidden`, `match_not_started`, `match_already_ended`, `invalid_payload`, `unknown_character`, `skill_test_invalid`, `skill_test_not_found`, `skill_test_state` (já rolado / concluído / sem troca), `game_error`.
- [ ] **Step 1: e2e que falham** (padrão de `status_effects_e2e_test.go`, `RollSource` roteirizado):
  `TestE2E_SkillTestRequestReachesOwnerAndViewers` (público: o dono e quem enxerga recebem; quem
  não enxerga, não); `…_PrivateOnlyOwner`; `…_SecretOnlyMaster`; `…_PlayerRollsAndSeesResult`
  (modo depois da rolagem: CD só depois); `…_HiddenModeNeverSendsDifficulty` (procura `difficulty`
  e `margin` no JSON cru); `…_NotYourTest` (`forbidden`); `…_DoubleRollRefused`
  (`skill_test_state`); `…_FailureAppliesStatusAndHP` (`status_effects_updated` e
  `character_hp_changed` chegam); `…_AutoFailHidesUnseenCause` (o Escondido/sentido que o jogador
  não vê não aparece em `autoFailedBy`); `…_WrittenOutOfTurn` (repo falso recebe o lote, os status
  e as barras numa chamada); `…_HeldInOpenTurn` (nada gravado até o fechamento;
  `TurnCloseData.SkillTests` traz o lote); `…_PlayerCannotRequest` (`forbidden`).
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** `go test ./internal/app/game/ -run SkillTest -race` e o pacote inteiro verdes; vet.
- [ ] **Step 5: Commit** — `feat(game): request and roll skill tests over WS`.

### Task 6: Sala (b) — troca, concluir, preferência, reconexão, carga ao nascer

**Files:**
- Modify: `internal/app/game/skill_tests.go`, `message.go`, `room.go`, `skill_tests_e2e_test.go`, `internal/application/match/init_match_session.go` (+ teste), `end_match.go` (`MatchEndData.SkillTests` com os pendentes)

**Interfaces:**
- Fio:
  - `decide_skill_test_swap` (mestre): `{testId, decision:"accept"|"deny"|"replace", subject?, difficulty?:{value?|dice?}, bias?}`.
  - `conclude_skill_test_batch` (mestre): `{batchId, rollMissing}` — grava a preferência
    (`UserPrefRepo.SetSkillTestRollMissing`, fora da trava; falha só loga) e responde o lote concluído.
  - `match_full_state` ganha `skillTestBatches` (os abertos, projetados como no
    `skill_test_batch_updated`) e, **só para o mestre**, `skillTestRollMissing` (a preferência; lida
    no registro do mestre, padrão `true` sem repositório) e `skillTestPrivateByDefault`
    (`{skills, attributes, tactFaces}` de `skilltest.PrivateByDefault()`).
- `InitMatchSessionUC` carrega `LoadOpen` e chama `session.LoadSkillTestBatches` (uma falha de
  leitura não impede a partida: loga). Lotes concluídos e gravados saem da memória
  (`ForgetConcludedSkillTests`, depois do flush ou do fechamento que os gravou).
- [ ] **Step 1: e2e que falham** — `TestE2E_SkillTestSwapAccept/Deny/Replace` (o jogador só vê o
  resultado depois da decisão; o resto do lote segue); `…_ConcludeRollMissing`;
  `…_ConcludeWithoutRolling` (`notRolled` + falha aplicada); `…_ConcludeSavesPreference` e
  `…_MasterFullStateCarriesPreference`; `…_ReconnectGetsOpenBatches` (o jogador reconectado recebe
  só o que vê); `TestInitMatchSession_LoadsOpenSkillTests`; `TestE2E_EndMatchWritesPendingSkillTests`.
- [ ] **Step 2:** FAIL. **Step 3:** implementar. **Step 4:** pacote `game` com `-race` e `application/match` verdes; vet.
- [ ] **Step 5: Commit** — `feat(game): swap, conclude and reload skill test batches`.

### Task 7: Histórico (REST)

**Files:**
- Modify: `internal/application/match/get_match_history.go` (+ `get_match_history_skill_tests_test.go`), o handler/DTO do histórico em `internal/app/api/` (+ teste humatest), `cmd/api/` (ligar `WithSkillTests`)

**Interfaces:**
- Consumes: `pgskilltest.ListForMatch`.
- Produces: `func (uc *GetMatchHistoryUC) WithSkillTests(l ISkillTestLister) *GetMatchHistoryUC`;
  o lote entra em `turns[].skillTestBatches` quando `TurnID` é de um turno gravado, senão em
  `rounds[].events` com `kind: "skillTestBatch"`, na ordem de `createdAt`. Projeção por leitor:
  mestre tudo; jogador só os testes em que está em `Viewers`, cortados por `ViewFor`; lote sem
  teste visível some para ele. Mesmo formato de teste do fio WS.
- [ ] **Step 1: testes que falham** — mestre vê tudo; dono vê o seu teste privado; outro jogador
  não; secreto só o mestre; modo escondido sem `difficulty`/`margin`; lote com turno aberto aparece
  no turno; handler serializa em camelCase.
- [ ] **Step 2–4:** FAIL → implementar → verde (`go test ./internal/application/match/ ./internal/app/api/...`); vet.
- [ ] **Step 5: Commit** — `feat(history): show skill test batches per reader`.

### Task 8: Docs

**Files:**
- Create: `docs/dev/api/match-skill-tests.md` (contrato: índice, cada mensagem com campos/obrigatório/notas, quem vê por modo e por "Público", exemplos JSON, catálogo de erros com as frases, quando grava, reconexão, o que ainda não existe — corrente, saídas, atordoamento, percepção), `docs/dev/match/skill-tests.md` (desenho: D1–D11, por que serve às fases 2–5)
- Modify: `docs/dev/api/match-history.md` (seção dos lotes), `docs/dev/api/match-combat-ws.md` (`match_full_state`), `docs/game/dados.md` (empate contra CD = sucesso custoso; o clique e a aleatoriedade real, §3.2/§3.4) e uma página de jogo dos testes pedidos pelo mestre (`docs/game/testes.md`, sem referência a código, com o rodapé `🔧 Para Desenvolvedores`), `docs/documentation-map.yaml` (os pacotes novos → docs), `AGENTS.md` (Known Issues: uma linha dos testes, fase 1, com o que fica de fora de propósito), `.github/instructions/domain-map.instructions.md` (linha do `skilltest`)
- [ ] **Step 1:** escrever conferindo cada nome, campo e código contra o código (o contrato é a fonte do front: divergência é bug do contrato).
- [ ] **Step 2: Commit** — `docs: skill tests phase 1 contract, design and game rules`.

### Task 9: Verificação final, smoke, PR (o orquestrador)

- [ ] `go test ./...`, `go test -tags=integration -p 1 ./internal/gateway/pg/...`, `golangci-lint run` (sem teto), vet com as três tags.
- [ ] `make migrate-up` no banco de dev; `go run ./cmd/devseed`; subir API e game; smoke WS com o
  mestre e um jogador (`docs/dev/seed.md`): pedir (público, NPC + PJ), rolar, trocar, concluir sem
  rolar, conferir o banco (`skill_test_*`, `user_preferences`) e o `GET /history` dos dois.
- [ ] Revisão final do branch inteiro (subagente revisor, somente leitura).
- [ ] PR com "Decisões tomadas" (D1–D11 + as da implementação), o que foi verificado e o que não;
  commitar junto os dois arquivos do spec (§16) pelo nome; `./dev-checkout.sh` se sobrar algo não
  verificado.
