# Testes de perícia — Fase 3 (back), PR 2: o que roda sozinho — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a saída automática dos status (perda de Vida por round com barra e reserva, a Cura de quem
sangra desacordado, as recuperações com a sobra), o atordoamento depois do dano, tratar e sair do
Preso pelo teste da ação, e o mesmo fora da batalha pelo relógio da história (salto com prévia,
recuo com devolução, tempo real com pausa antes da morte). Só o back, com o contrato.

**Architecture:** uma marca por partida, **"cobrado até"** (tempo da história), mora no relógio.
Cada segundo da história além dela é **um round de status** (1 round = 1 s, regra do relógio): o
round disputado contado que fecha cobra 1; um avanço do relógio cobra os segundos do salto; o tempo
real cobra segundo a segundo. Um motor puro na sessão (`ChargeTo`) simula round a round com dados de
verdade, na ordem da L4, e devolve um resultado (Vida perdida, efeitos mudados, testes automáticos,
mortes); a sala o aplica, anuncia e grava pela regra da casa. Cada cobrança vira uma linha do livro
de cobranças (`status_ticks`), que é o que a devolução do recuo lê (e o caminho aberto para voltar
no tempo no futuro).

**Tech Stack:** Go 1.23, pgx, goose, WebSocket (`internal/app/game`).

**Fontes:** página viva `docs/game/combate/efeitos-de-status.md` (em conflito, vale; nada da seção
"Em construção"); por quê: spec dos testes `2026-12-06-skill-tests-design.pt-br.md` §10 e spec de
status `2026-11-15-status-effects-design.pt-br.md` §6, §10 ("Tempo fora do round"); as respostas do
PO às lacunas L1–L11 (2026-12-19, abaixo); plano do PR 1 `2026-12-13-skill-tests-phase-3.md` (D1–D8).

**Branch:** `feat/skill-tests-phase3-pr2`, empilhada em `feat/skill-tests-phase3` (PR 1, #127, não
mergeado). Worktree `.worktrees/skill-tests-phase3-pr2`. O PR abre com base no `feat/skill-tests-phase3`.

## Respostas do PO (2026-12-19)

- **L1, L3, L4, L5, L6, L7, L9:** aceitas as recomendações do plano do PR 1:
  - L1: tratar e sair do Preso pelo teste da corrente, com um campo "contra o status";
  - L3: a morte pela perda por round entra direto, como a do golpe;
  - L4: no começo do round, primeiro a perda de Vida, depois a Cura de quem sangra desacordado,
    depois as recuperações; um status aplicado no meio do round conta a partir do round seguinte;
  - L5: Vida abaixo de 0 pela perda por round fica fora (sem Vitalidade nem Cura do §7);
  - L6: reaplicar soma no Sangrando, Queimando, Envenenado (intensidade) e Atordoado (pontos),
    venha do mestre, da falha de um teste ou do atordoamento depois do dano; os outros continuam
    recusados;
  - L7: a recuperação da saída 2 (sentido, Debilitado) rola o teste que o mestre escolhe ao aplicar,
    padrão Tenacidade;
  - L9: o atordoamento depois do dano vale para o golpe e para o dano da falha de um teste, **não**
    para a perda por round.
- **L2 (recuar o relógio), regra do dono:** ao recuar, o sistema pergunta ao mestre se devolve a
  Vida perdida no trecho recuado. Devolveu → avançar de novo cobra de novo. Não devolveu → avançar de
  novo só cobra além do ponto mais adiantado já cobrado (o mesmo tempo nunca é cobrado duas vezes).
  Desenhar sem fechar o caminho para habilidades de voltar no tempo (não existem hoje).
- **L8:** os níveis do Lesionado são **um por parte marcada** (ex.: movimento 3, ataque 1).
- **L10:** a sobra da recuperação só vale no round disputado; no round livre e no salto do relógio
  se perde (a regra do fluxo do bônus do repelir, PR #128).
- **L11:** o relógio correndo pausa **1 segundo** antes da perda que mataria.
- **Congelando:** fechado em 2026-12-19 (barra de frio, escada de degraus; ficha na página viva do
  PR #125). **Fora da perda de Vida do PR 2**; a barra de frio é o PR 3, planejado depois deste.

## Progresso

| Tarefa | Estado |
|---|---|
| 1. Contrato do PR 2 + push | — |
| 2. Domínio dos status: parâmetros novos, soma ao reaplicar, contas da barra e da recuperação | — |
| 3. Relógio + banco: "cobrado até", livro de cobranças, teste automático, gateway | — |
| 4. Sessão: o motor de cobrança (`ChargeTo`), prévia, devolução, sobra | — |
| 5. Atordoamento depois do dano (golpe e falha de teste) | — |
| 6. A corrente contra um status (tratar, sair do Preso) | — |
| 7. Sala, batalha: round que fecha cobra; mensagens e gravação | — |
| 8. Sala, relógio: salto com prévia, recuo com devolução, tempo real | — |
| 9. Histórico (REST) | — |
| 10. Docs vivos, verificação, PR | — |

## Global Constraints

- Código (identificadores, títulos de teste) em **inglês**; comentários, mensagens ao usuário e docs
  em **português**. `error.message` é frase em português (`errtext.Wrap`), nunca `err.Error()`.
- Wire em **camelCase**, tags manuais. O contrato é a fonte da verdade para o front: código e
  contrato divergindo se conserta no mesmo commit.
- **Os dados caem uma vez.** Todo teste automático rola pela `rollSource` da sessão no instante da
  cobrança; uma prévia rola e a confirmação aplica **a mesma** simulação; nada re-rola.
- **O Congelando não cobra nada neste PR** (fica com o `TODO(Congelando)` em `piece.go`; PR 3).
- **O sistema nunca solta o Preso por personagem** nem decide o §7 (Vida abaixo de 0 pela perda por
  round não pede Vitalidade nem Cura).
- Cadeia de travas: `persistMu` → `r.mu` (`clockPersistMu` antes, onde já existe). A sessão não tem
  trava; quem chama segura `r.mu`.
- **Um comando do mestre, uma transação** (regra da casa): o que uma cobrança muda (livro, testes
  automáticos, Vida das fichas, efeitos e seus eventos, a marca do relógio) grava na transação do
  comando que a causou; dentro de um turno aberto, com o fechamento dele; falha cura na próxima
  gravação (`unwritten.go`).
- Ao commitar, adicionar arquivos **pelo nome**. `go vet ./...`, `go vet -tags integration ./...` e
  `go vet -tags smoke ./...` antes de cada commit que toca `internal/`.
- Comentários e TODOs do dono não se apagam; o que a mudança torna falso é corrigido no mesmo commit.
- Testes: `testing` padrão, table-driven, pacote `_test`. Gateway com teste de integração
  (`go test -tags=integration -p 1 ./internal/gateway/pg/...`; local: `set -a && . ./.env && set +a
  && export TEST_DATABASE_URL="postgres://$PG_DB_USER:$PG_DB_PASS@localhost:5432/hxh_rpg_test?sslmode=disable"`).

## Review Focus

1. **O mesmo tempo cobrado duas vezes:** avançar, recuar sem devolver e avançar de novo até o mesmo
   ponto não tira Vida; passar do ponto cobra só o excedente. Teste na Tarefa 4.
2. **Status aplicado no meio do round:** um Sangrando aplicado com o round disputado aberto não
   cobra no fechamento do turno, só no fechamento do round (1 vez). Teste na Tarefa 4.
3. **Prévia diferente da confirmação:** a confirmação aplica os mesmos dados da prévia; uma mudança
   de status, Vida ou relógio entre as duas recusa a confirmação (`clock_preview_stale`). Teste na
   Tarefa 8.
4. **Recuperação e morte de quem já morreu:** um personagem Morto não perde Vida nem rola
   recuperação; quem morre num segundo da simulação para ali. Teste na Tarefa 4.
5. **O teste automático vaza:** o jogador só recebe o teste de recuperação de um status que ele vê
   (a mesma lista do status); o de um NPC com status só do mestre não chega a ninguém. Teste na
   Tarefa 7.

## Decisões do tech lead (vão para "Decisões tomadas" no PR)

- **E1. "Cobrado até" é uma marca da partida, no relógio** (`match_clocks.charged_through`). Nasce
  igual ao instante inicial do relógio. Por quê: uma marca só cobre os três caminhos (round
  disputado, salto, tempo real) e torna "nunca cobrar duas vezes" uma comparação. Efeitos aplicados
  agora entram no próximo segundo (L4: o status do meio do round conta a partir do round seguinte).
  Uma partida nova da mesma ficha começa a cobrar do relógio dela.
- **E2. Quem é cobrado:** quem tem efeito e não está Morto. O fim da partida (`end_match` com hora
  final) **não cobra** o salto final.
- **E3. A cobrança, por segundo e por personagem (L4):** (a) perda de Vida: para cada Sangrando,
  Queimando, Envenenado, barra = reserva + intensidade, Vida perdida = barra ÷ 10, reserva = o resto;
  morte pelo caminho de hoje (`DeathBySystem`), na hora (L3); (b) Inconsciente que sangra rola Cura
  (`enum.Heal`), e o total sai da intensidade; (c) recuperações com pontos > 0 (Atordoado e
  Paralisado: Tenacidade; Atônito: Resiliência; sentido e Debilitado na saída 2: o teste escolhido),
  o total sai dos pontos. Intensidade ou pontos ≤ 0 = o efeito sai; a intensidade zerada faz o
  **último desconto** (reserva 5–9 → −1 de Vida).
- **E4. A sobra da recuperação** (o que passou dos pontos no teste que zerou) vale só na cobrança do
  round disputado (L10): vira um bônus guardado na sessão para a velocidade da **próxima ação** do
  personagem (combinada: metade em cada barra, para baixo), consumido ao entrar na fila e perdido
  quando o fluxo para (round disputado → livre, troca de cena, fim). Fica fora do `ModifierLedger`
  porque o PR #128 reescreve o ciclo de vida dele; `TODO` para juntar ao `LifetimeNextOwnAct` depois
  do merge do #128.
- **E5. O livro de cobranças** (`status_ticks`): uma linha por cobrança (um fechamento de round, um
  salto, um segundo de tempo real em que algo aconteceu), com `cause` (`round` · `clock` ·
  `realTime`), o trecho da história (`from`, `to`), por personagem a Vida perdida segundo a segundo
  (só os segundos com perda) e se morreu ali, e `refunded_at`. A sessão guarda em memória as linhas
  depois do limite do relógio (antes dele o relógio não volta).
- **E6. Recuar (L2):** um recuo para `to` com cobranças não devolvidas em (`to`, marca] **não move**
  o relógio: responde ao mestre `clock_rewind_question` (quem volta com quanta Vida). O mestre manda
  o mesmo comando com `refundHp: true|false`. Devolver: soma de volta a Vida das cobranças daquele
  trecho, tira o Morto que uma delas pôs, marca as linhas (`refunded_at`) e traz a marca para `to`;
  intensidade, pontos, efeitos que saíram e testes rolados ficam como estão. Não devolver: só o
  relógio volta. Recuo sem cobrança no trecho não pergunta.
- **E7. Avançar com perda de Vida pede prévia (spec de status §10):** um avanço do relógio
  (`adjust_clock`, `set_clock`, `change_scene.storyAt`) em que alguém perderia Vida **não move** o
  relógio: simula com dados de verdade e responde ao mestre `clock_jump_preview` (por personagem:
  Vida perdida, Vida final, morre, efeitos que saem). O mestre confirma mandando o mesmo comando com
  `confirmPreview: <previewId>`; a sessão aplica a simulação guardada. Qualquer mudança de efeito,
  Vida ou relógio no meio invalida a prévia (`clock_preview_stale`; pedir de novo rola de novo).
  Avanço sem perda de Vida (só recuperações) aplica direto. O round disputado **não** pede prévia
  (L3).
- **E8. Tempo real (L11):** com o relógio rodando e alguém a cobrar, o `Run` da sala tem um ticker de
  1 s que cobra até o agora. Antes de cobrar o segundo que mataria alguém, o relógio pausa no
  segundo anterior com motivo `dying` e o mestre recebe `dying_warning` (quem). O botão de tornar
  pública a mensagem (spec de status §10) é `announce_dying`: manda `character_dying` a quem vê o
  personagem agora. Dar play de novo cobra o segundo e a morte entra.
- **E9. O teste automático** é um `skilltest.Check` com `Origin.Kind = automatic`,
  `Producer = system`, `Against` = o efeito que o pediu, sem CD (recuperação e Cura descontam o
  total; não passam nem falham), exceto o atordoamento (CD = o dano final). O contêiner: a linha do
  livro (cobrança), a ação do golpe (atordoamento no golpe) ou o lote (atordoamento da falha de um
  teste). Os leitores são os da lista do status no instante (o Atordoado é público), mais o dono;
  chegam em `automatic_tests`. Card: "Tenacidade 12 contra 20 · Atordoado: 8".
- **E10. Atordoamento depois do dano (L9):** um teste de Tenacidade por (turno, alvo) com dano final
  > 0, rolado uma vez na primeira resolução em que ele existe (como o `DiceShort`) e relido contra o
  dano final a cada resolução; aparece no cálculo do mestre (`stun` no resultado do alvo). Falhou
  (total < dano final) → Atordoado com pontos = dano final − total, somando no que já existe (L6).
  Entra no fechamento, depois do dano; quem morreu no golpe não fica Atordoado. A falha de um teste
  com dano faz o mesmo depois do `DamageFromSkillTest`.
- **E11. Reaplicar soma (L6):** `apply_status_effect` (e a falha de um teste, e o atordoamento) num
  Sangrando, Queimando, Envenenado ou Atordoado que o personagem já tem **edita** o existente (soma
  intensidade ou pontos; apelido, quem vê e reserva ficam os do existente) e grava um evento
  `edited`. Os outros tipos seguem `status_effect_exists`.
- **E12. A corrente contra um status (L1):** um teste da corrente pode levar `against: <effectId>`
  (no `enqueue_action`, `attach_reaction`, `add_chain_test`). Aceito contra um Sangrando, Queimando
  ou Envenenado (tratar: o total sai da intensidade, sem CD) ou um Preso **por coisa** (sair: a CD
  é a guardada, o modo de mostrar vem do `difficultyDisplayMode`; passar tira o Preso). Preso por
  personagem é recusado ("Sair do Preso por personagem chega com o agarrar.", fase 4). O efeito
  precisa existir e o jogador precisa vê-lo (senão, "Esse efeito não existe."). O efeito no status
  entra **uma vez**, quando a corrente acontece; mudar a corrente depois não o desfaz (o mestre edita
  o status). Rolar no chão (Acrobacia) não põe o Caído sozinho: o mestre põe.
- **E13. Sentido e Debilitado ganham a saída** (`exit`: `cause` padrão · `recovery` · `treatment`);
  só `recovery` aceita `points` (ausente = não definida, não se recupera sozinho) e `recoveryTest`
  (`{skill}` ou `{attribute}`, padrão `{skill: "tenacity"}`). Os gravados viram `cause` (sem
  migração: ausente = `cause`).
- **E14. Lesionado com níveis por parte (L8):** `injuryLevels` (mapa parte → 1–10), só para as
  partes marcadas; ausente = 1. Chave de parte não marcada = `status_effect_invalid`.
- **E15. A edição aceita intensidade 0** no Sangrando, Queimando e Envenenado (não no Congelando):
  o efeito sai com o último desconto. Tirar (`remove_status_effect`) não dá desconto. A reserva
  (`reserve`, 0–9) vai no fio só para leitura, a quem vê o status.

## Mapa de arquivos

| Peça | Arquivo |
|---|---|
| Domínio dos status | `internal/domain/statuseffect/effect.go`, `normalize.go`, `piece.go`, `set.go`, `charge.go` (novo: contas puras) |
| Relógio | `internal/domain/match/entity/clock/clock.go` |
| Teste automático | `internal/domain/skilltest/check.go`, `view.go` |
| Sessão | `internal/domain/match/matchsession/charge.go` (novo), `match_session.go`, `skill_tests.go`, `chain*.go`, `death.go` |
| Resolução | `internal/domain/match/service/turn_resolver.go`, `internal/domain/match/entity/turn/` |
| Casos de uso | `internal/application/match/status_effects.go`, `skill_tests.go`, `clock_commands.go`, `i_repository.go` |
| Banco | `migrations/20261219000000_status_ticks.sql` (novo), `internal/gateway/pg/statuseffect/`, `internal/gateway/pg/skilltest/`, `internal/gateway/pg/clock/`, `internal/gateway/pg/round/`, `internal/gateway/pg/statustick/` (novo) |
| Fio e sala | `internal/app/wire/statuswire/`, `internal/app/wire/skilltestwire/`, `internal/app/game/message.go`, `clock.go`, `status_effects.go`, `skill_tests.go`, `chain*.go`, `room.go`, `charge.go` (novo) |
| Histórico | `internal/application/match/history*.go`, `internal/app/api/match/` (o que o `GET /history` usa) |
| Docs | `docs/dev/api/match-status-effects.md`, `match-skill-tests.md`, `match-clock.md`, `match-combat-ws.md`, `match-history.md`; `docs/dev/match/status-effects.md`, `clock.md`, `skill-tests.md`; `docs/game/combate/efeitos-de-status.md`, `docs/game/tempo.md`; `AGENTS.md`; `docs/documentation-map.yaml` |

---

### Task 1: Contrato do PR 2

**Files:** `docs/dev/api/match-status-effects.md`, `match-skill-tests.md`, `match-clock.md`,
`match-combat-ws.md`, `match-history.md`.

Uma seção "Mudanças da fase 3, PR 2" em cada contrato tocado, com exemplos JSON, quem recebe e os
erros (frases em português). O fio, decidido aqui:

- **Parâmetros (`params`)**: `reserve` (só leitura, Sangrando/Queimando/Envenenado); `exit`,
  `points`, `recoveryTest` no `sense` e no `weakened` (E13); `injuryLevels` no `injured` (E14);
  `intensity: 0` na edição (E15). A soma ao reaplicar (E11) e o evento `edited` que ela grava.
- **Corrente:** `against` (id do efeito) num teste de `tests[]`/`chain` e no `add_chain_test`; o
  `against` volta no teste projetado (`SkillTestPayload.against`) a quem lê o teste; as recusas (E12).
- **Resolução do mestre** (`resolution_updated`/`turn_closed`): `stun` por alvo (`roll`, `total`,
  `finalDamage`, `failed`, `points`), só do mestre até fechar.
- **`automatic_tests`** (servidor → cliente, por leitor): `{ "tests": [SkillTestPayload] }`, com
  `origin: "automatic"`, `against`, `cause` (`round`·`clock`·`realTime`·`hit`·`skillTest`) e
  `leftover` (a sobra, quando houve, só a quem vê a margem).
- **Relógio:** `confirmPreview` e `refundHp` no `adjust_clock`, `set_clock`, `change_scene`;
  `clock_jump_preview`, `clock_rewind_question`, `dying_warning` (só o mestre); `announce_dying`
  (mestre → servidor, `{ "characterIds": [] }`) e `character_dying` (a quem vê o personagem);
  `reason: "dying"` no `clock_changed` de pausa; erros `clock_preview_stale`, `invalid_payload`
  para `confirmPreview` desconhecido. As mensagens já existentes de uma cobrança: `character_hp_changed`,
  `status_effects_updated`, as mortes como no fechamento do turno.
- **Histórico:** evento `statusTick` (`cause`, `from`, `to`, por personagem `hpLost` só ao mestre
  e ao dono, os testes como o leitor os lê) e os testes automáticos dentro do turno ou do lote.

- [ ] Escrever as seções; conferir os nomes contra as decisões E1–E15.
- [ ] Commit (`docs(api): phase 3 PR 2 contract`) e push.

### Task 2: Domínio dos status

**Files:** `internal/domain/statuseffect/effect.go`, `normalize.go`, `piece.go`, `set.go`,
`charge.go` (novo) e testes.

**Interfaces (produz):**
- `Params`: `Reserve int`, `Exit Exit` (`ExitCause`·`ExitRecovery`·`ExitTreatment`),
  `RecoveryTest TestRef`, `InjuryLevels map[Domain]int`; `ParamsInput` com `Exit`,
  `RecoveryTest *TestRef`, `InjuryLevels map[Domain]int`. `Clone` copia o mapa novo.
- `Normalize`: as regras de E13–E15. A edição precisa aceitar `intensity: 0` (a criação não):
  `NormalizeEdit(k, s, a, in)` ou um parâmetro; escolha uma e use-a no `Edit`.
- `Apply(current, characterID, d, newID, now) (next, added []Effect, merged *Effect, err error)`:
  E11; `merged` é o efeito somado (nil quando nada somou).
- `Edit`: intensidade 0 devolve o efeito **removido** e o último desconto:
  `Edit(...) (next []Effect, edited Effect, removed bool, lastDiscount int, err error)`.
- `piece.go`: Lesionado com `Disadvantage: InjuryLevels[d]` (padrão 1); sentido e Debilitado na
  saída 2 com `PieceRecovery{Test: RecoveryTest, Points}`.
- `charge.go` (contas puras, sem dados):
  - `ChargeHP(e Effect) (hpLost int, next Effect)` — barra = reserva + intensidade;
  - `LastDiscount(reserve int) int` — 0–4 → 0; 5–9 → 1;
  - `Discount(e Effect, total int) (next Effect, gone bool, hpLost int)` — tratar ou Cura: tira o
    total da intensidade; ≤ 0 sai com o último desconto;
  - `Recover(e Effect, total int) (next Effect, gone bool, leftover int)` — tira dos pontos;
    ≤ 0 sai e `leftover` = o que passou;
  - `RecoveryOf(e Effect) (TestRef, bool)` — o teste de recuperação e se ele roda (pontos > 0);
  - `LosesHP(k Kind) bool` — Sangrando, Queimando, Envenenado (o Congelando **não**).

- [ ] Testes (table-driven): a tabela do spec §10.1 (9, 9, 14, tratado 14 → 8: Vida 0, 1, 2, 1;
  reserva 9, 8, 2, 0); último desconto 4 → 0 e 5 → 1; tratar Queimando 30 com 18 → 12; Recover 8
  com 10 → sai, sobra 2; soma ao reaplicar (Sangrando 10 + 10 = 20, Atordoado 5 + 3 = 8, Caído
  recusado); `intensity: 0` na criação recusado e na edição aceito; `injuryLevels` numa parte não
  marcada recusado; `exit: cause` com `points` recusado; Congelando fora de `LosesHP`.
- [ ] Implementar; `go test ./internal/domain/statuseffect/...`; vet; commit.

### Task 3: Relógio + banco

**Files:** `internal/domain/match/entity/clock/clock.go`; `internal/domain/skilltest/check.go`;
`migrations/20261219000000_status_ticks.sql`; `internal/gateway/pg/clock/`,
`internal/gateway/pg/statuseffect/` (codec dos parâmetros), `internal/gateway/pg/skilltest/`,
`internal/gateway/pg/statustick/` (novo); `internal/application/match/i_repository.go`.

**Interfaces (produz):**
- `clock.Clock`: `ChargedThrough() time.Time`, `MarkCharged(to time.Time)` (nunca recua),
  `RewindCharged(to time.Time)` (só a devolução); `Snapshot.ChargedThrough *time.Time`;
  `Reconstruct` sem a marca usa o `StoryAt`.
- `skilltest`: `OriginAutomatic`; `Origin.TickID uuid.UUID`; `Check.Against *uuid.UUID`;
  `Check.Cause string`; `Check.Leftover int`.
- `statustick.Charge` (domínio, em `internal/domain/statuseffect` ou pacote novo
  `internal/domain/statustick`): `ID`, `MatchID`, `SceneID`, `RoundID`, `Cause`, `From`, `To`,
  `Characters []CharacterCharge{CharacterID, Losses []Loss{At time.Time; HP int}, Died bool}`,
  `RefundedAt *time.Time`, `CreatedAt`.
- Gateway: `statustick.Repository.WriteTx(ctx, tx, []Charge, refunded []uuid.UUID)` (dentro da
  transação de quem chama) e `ListAfter(ctx, matchID, after time.Time) ([]Charge, error)`.
- Migração: `match_clocks.charged_through TIMESTAMP NULL`; tabela `status_ticks` (uuid, match,
  scene, round, cause, story_from, story_to, body JSONB, refunded_at, created_at; índice por
  partida e `story_to`); `skill_tests.tick_uuid UUID REFERENCES status_ticks ON DELETE CASCADE`;
  o `CHECK` do contêiner aceita `automatic` com exatamente um de `batch_uuid`, `action_uuid`,
  `tick_uuid`. Down desfaz.
- Codec dos parâmetros dos efeitos e dos eventos: os campos novos; ausente lê como hoje
  (`exit` = `cause`, níveis 1, reserva 0).

- [ ] Integração: retrato do relógio com e sem marca; ida e volta de uma cobrança (com perdas,
  morte, `refunded_at`); um teste automático em cada um dos três contêineres; o `CHECK` recusa
  automático sem contêiner; parâmetros novos de ida e volta.
- [ ] Migração em cópia do banco de dev: Up, Down, Up.
- [ ] Implementar; vet nas três tags; `go test -tags=integration -p 1 ./internal/gateway/pg/...`; commit.

### Task 4: Sessão — o motor de cobrança

**Files:** `internal/domain/match/matchsession/charge.go` (novo), `match_session.go`, `death.go` e
testes.

**Interfaces:**
- Consome: Tarefa 2 (`ChargeHP`, `Discount`, `Recover`, `RecoveryOf`, `LosesHP`), Tarefa 3 (marca
  do relógio, `Charge`, `OriginAutomatic`).
- Produz:
  - `type ChargeCause string` (`round`·`clock`·`realTime`);
  - `type ChargeResult struct { Charge statustick.Charge; Writes []statuseffect.Write;
    Damaged []DamagedCharacter; Deaths []statuseffect.Write; DeathDrops []StatusDrop;
    Tests []*skilltest.Check; StoppedBeforeDeath *time.Time }`;
  - `(s *MatchSession) SimulateCharge(to time.Time, cause ChargeCause, stopBeforeDeath bool) *ChargePlan`
    — roda E3 segundo a segundo de `ChargedThrough()+1s` a `to` **numa cópia** (efeitos, Vida),
    com dados de verdade; `stopBeforeDeath` para no segundo anterior ao que mataria (tempo real);
    o plano guarda a versão do estado (`statusVersion`, incrementada por toda mudança de efeito
    e de Vida) e o resumo por personagem (`ChargePreview`);
  - `(s *MatchSession) ApplyCharge(p *ChargePlan, now time.Time) (*ChargeResult, error)` —
    `ErrChargePlanStale` se a versão mudou; aplica Vida, efeitos, mortes, testes, sobra (só
    `round`), marca do relógio;
  - `(s *MatchSession) RefundPreview(to time.Time) []RefundLine` e
    `(s *MatchSession) Refund(to time.Time, now time.Time) (*RefundResult, error)` (E6);
  - `(s *MatchSession) TakeRecoveryBonus(charID uuid.UUID) int` consumido em `deriveSpeeds` da
    ação que entra na fila; `dropRecoveryBonuses()` em `SetRoundMode` (Race → Free), `ChangeScene`
    e no fim;
  - `CloseRound` (round disputado contado): depois do segundo do relógio, simula e aplica a
    cobrança `round` e devolve o resultado no `*round.Round`… ou num retorno novo
    (`CloseRoundWithCharge() (*round.Round, *ChargeResult, error)`); escolha e mantenha
    `CloseRound` para os chamadores que não querem o resultado.
  - A simulação longa encurta: depois que não há mais Cura nem recuperação rodando e ninguém morre,
    a perda de Vida restante é aritmética (mesma barra), sem laço de milhares de segundos.

- [ ] Testes: Review Focus 1, 2 e 4; a ordem da L4 (perda, depois Cura, depois recuperação, no
  mesmo segundo); a sobra só na causa `round`; a prévia e a aplicação com os mesmos dados (fonte
  de dados de teste); `ErrChargePlanStale` depois de aplicar um efeito; devolução que tira o Morto
  posto por uma cobrança do trecho; salto de 48 h com um Sangrando consciente sem laço longo (o
  teste termina rápido).
- [ ] Implementar; `go test ./internal/domain/...`; vet; commit.

### Task 5: Atordoamento depois do dano

**Files:** `internal/domain/match/service/turn_resolver.go`, `internal/domain/match/entity/turn/`,
`internal/domain/match/matchsession/match_session.go`, `skill_tests.go`;
`internal/application/match/skill_tests.go`; testes.

**Interfaces:**
- `service.StunOutcome { Roll RollOutcome; FinalDamage int; Failed bool; Points int }` e
  `CharacterResult.Stun *StunOutcome` (nil sem dano final).
- O dado do teste fica no turno, um por alvo (`Turn` guarda; mesmo padrão do `DiceShort`/
  `drawShortDice`), rolado na primeira resolução com dano final > 0.
- `closeOpenTurn`: depois de `applyResolution` e `applyDeaths`, os vivos com `Stun.Failed` ganham
  Atordoado (soma, E11), com o teste automático (`cause: hit`, contêiner = a ação do golpe) no
  `TurnTransition`.
- Falha de teste com dano: `consequenceOf` rola Tenacidade contra o `DamageResult.Final` e aplica
  (contêiner = o lote; `cause: skillTest`); o `Consequence` ganha o teste.
- `consequenceOf` passa a **somar** em vez de pular (D6 do PR 1) nos quatro tipos de E11.

- [ ] Testes: dano final 0 não rola; empate passa; o dado não re-rola entre resoluções e o total é
  relido contra o dano editado pelo mestre; morto no golpe não fica Atordoado; Atordoado 5 + falha
  por 3 = 8; falha de teste com dano 12 e Tenacidade 7 → Atordoado 5.
- [ ] Implementar; vet; commit.

### Task 6: A corrente contra um status

**Files:** `internal/domain/match/matchsession/chain.go`, `chain_master.go`, `chain_happen.go`;
`internal/domain/skilltest/chain.go`; testes.

**Interfaces:** `ChainSpec.Against []uuid.UUID` (paralelo a `Tests`; `uuid.Nil` = nenhum) e o
`against` do `add_chain_test`; a validação de E12 (o jogador vê o efeito: a sala passa o corte
dela — `func(effectID uuid.UUID) bool` — para a sessão); na passagem da corrente
(`happenChain`/`happenClosingChains`), cada teste com `Against` resolvido aplica `Discount` ou tira
o Preso que passou, devolvendo as `statuseffect.Write` no `ChainHappening` (com a Vida do último
desconto). Preso por coisa: a CD do teste = `Difficulty.Value`, `Display` mapeado do
`difficultyDisplayMode` (`explicit`→`explicit`, `afterRoll`→`afterRoll`, `hidden`→`hidden`).

- [ ] Testes: tratar Queimando 30 com total 18 → 12; tratar até zerar com reserva 6 → sai e −1 de
  Vida; sair do Preso CD 20 com 20 → sai; com 19 → fica; Preso por personagem recusado; efeito
  invisível ao jogador recusado com "Esse efeito não existe."; mudar a corrente depois não desfaz.
- [ ] Implementar; vet; commit.

### Task 7: Sala, batalha

**Files:** `internal/app/game/charge.go` (novo), `room.go`, `status_effects.go`, `chain*.go`,
`skill_tests.go`, `message.go`; `internal/app/wire/statuswire/`, `skilltestwire/`;
`internal/application/match/i_repository.go`, `close_round.go`, `open_next_action.go`;
`internal/gateway/pg/round/` (a cobrança na transação do fechamento); testes e2e.

- O round disputado que fecha (pelo `open_next_action` ou onde `CloseRound` roda) aplica a
  cobrança `round`; a sala anuncia: `character_hp_changed`, `status_effects_updated`,
  `automatic_tests` (por leitor, E9), as mortes (`recordDeathsLocked`/`announceDeaths`) e as ações
  da fila que a morte ou um status tirou; grava a cobrança, os testes, a Vida, os efeitos e a marca
  na transação do comando (`TurnCloseData`/`PersistRoundClose` ganham os campos).
- O atordoamento do fechamento do turno e da falha de teste: as mesmas mensagens.
- A corrente contra um status: os efeitos mudados saem como as outras mudanças do turno aberto.
- `statuswire`: `reserve`, `exit`, `points`, `recoveryTest`, `injuryLevels`; `skilltestwire`:
  `against`, `cause`, `leftover`, `origin: automatic`; a resolução do mestre: `stun`.

- [ ] E2E: Review Focus 2 e 5; um round disputado com Sangrando 10 tira 1 de Vida e manda
  `character_hp_changed` ao mestre e ao dono; Atordoado 8 sai com Tenacidade 10 e a próxima ação
  tem +2 na velocidade; morte pela perda por round tira a ação da fila; o atordoamento aparece no
  `resolution_updated` só do mestre e vira Atordoado no fechamento.
- [ ] Implementar; vet nas três tags; `go test ./...`; commit.

### Task 8: Sala, relógio

**Files:** `internal/app/game/clock.go`, `charge.go`, `room.go`, `message.go`;
`internal/application/match/clock_commands.go`; `internal/gateway/pg/clock/` (a cobrança na
transação do comando de relógio), `internal/gateway/pg/round/` (`CloseSceneAndRound`); testes e2e.

- `adjust_clock`/`set_clock`/`change_scene` (E6, E7): avanço com perda → `clock_jump_preview`;
  `confirmPreview` aplica; avanço sem perda aplica direto; recuo com cobrança no trecho →
  `clock_rewind_question`; `refundHp` decide. A cobrança grava na transação do comando.
- Tempo real (E8): ticker de 1 s no `Run` enquanto o relógio roda e há quem cobrar; cobra até o
  agora; antes do segundo que mataria pausa com `dying` e manda `dying_warning`; `announce_dying` e
  `character_dying`. A pausa do mestre que sai e a troca de regime seguem como hoje.

- [ ] E2E: Review Focus 1 e 3; salto de 1 h com Sangrando pede prévia e a confirmação aplica a
  mesma Vida; recuo sem devolver e avanço de novo não cobram; recuo devolvendo traz a Vida de volta;
  tempo real (relógio de teste) pausa antes da morte e o `announce_dying` chega a quem vê.
- [ ] Implementar; vet nas três tags; `go test ./...`; commit.

### Task 9: Histórico

**Files:** `internal/application/match/history*.go`, `internal/gateway/pg/…` (o que o histórico
lê), `internal/app/api/match/` e testes.

- Evento `statusTick` (E5) no `GET /history`, cortado por leitor: a Vida perdida só ao mestre e ao
  dono; os testes pelo corte único dos testes (`skilltest.ViewFor`/`SeesInHistory`). Os testes
  automáticos do golpe e da falha de teste dentro do turno e do lote.

- [ ] Testes (humatest e integração do gateway); implementar; vet; commit.

### Task 10: Docs vivos, verificação, PR (o orquestrador)

- [ ] Página viva: as respostas do PO (L1–L11) no corpo; os ⏳ que viraram ✅; o Congelando
  intacto (PR 3). `docs/game/tempo.md`: o salto, o recuo e o tempo real com os status.
- [ ] Docs de dev (`status-effects.md`, `clock.md`, `skill-tests.md`), `AGENTS.md`,
  `documentation-map.yaml`.
- [ ] Revisão final do branch; smoke WS (devseed) e migração em cópia do banco de dev; PR com base
  no `feat/skill-tests-phase3`, dizendo o que foi e o que não foi verificado.
