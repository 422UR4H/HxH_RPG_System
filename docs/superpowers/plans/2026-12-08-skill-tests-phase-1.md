# Testes de perícia e atributo — Fase 1 (back) — Plano

> **Estado: RASCUNHO, bloqueado nas lacunas L1–L10 (fim deste arquivo).** As tarefas só serão
> escritas depois que a sessão de PO responder e o spec for corrigido. O desenho técnico abaixo não
> depende das respostas, salvo onde marcado.
>
> **For agentic workers:** REQUIRED SUB-SKILL: superpowers:subagent-driven-development.

**Spec:** `docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` (§3, §4; fora: §4.4,
§5–§11). Depende de `2026-11-15-status-effects-design.pt-br.md`.
**Branch:** `feat/skill-tests-phase1` (do `main` depois do #120).

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Rascunho do desenho + lacunas | feito (este commit) |
| 1…N | aguardando as respostas do PO |

## Desenho técnico

### O teste é uma entidade; o que o contém é que varia

Pacote novo de domínio `internal/domain/skilltest/` (puro, sem I/O, como `statuseffect`).

- **`Check`** — um teste de um personagem: `ID`, `CharacterID`, o que é testado (`Subject`:
  perícia **ou** atributo, e a face no Tato), a `Difficulty`, a `action.RollCondition` do mestre
  (viés + modificador), `Passive`, os dados (`action.RollAttempts`), **quem produziu os dados**
  (`Producer`), o estado e o desfecho derivado (`service.RollOutcome`, margem = `Total − CD`).
- **`Origin`** — de onde o teste vem. Fase 1: `OriginRequest` (o lote do mestre, `BatchID`).
  Fase 2: `OriginAction`/`OriginReaction` (o id da action e a posição na corrente). Fase 3/5:
  `OriginAutomatic` (o efeito de status ou a percepção que o disparou). Só o primeiro é construído
  agora; o tipo é fechado (enum) para as próximas fases acrescentarem um valor, não uma entidade.
- **`Batch`** — o pedido do mestre: os `Check`s, o modo de mostrar (um só para o lote, §4.1), o que
  a falha causa por personagem, e o fechamento (`Concluir` + "Rolar por quem falta").

**Por que serve às próximas fases:**

- **Corrente (§5) e reação (§5.7):** a corrente é uma lista ordenada de `Check`s com a mesma origem
  (a action ou a reação). A margem que passa adiante é um número que entra no `Derive` do próximo
  (mais uma parcela do modificador, como o ledger já é), e o patamar do 10 é `Margin() <= -10`.
  Nada disso precisa de duas barras de speed (§5.4): a ordem é a da lista, não a da barra.
- **Testes que o sistema rola (§10):** o mesmo `Check`, com `Producer = system` e
  `OriginAutomatic`. O teste de atordoamento, a recuperação por round e a percepção automática são
  `Check`s sem lote.
- **Quem produz o número é trocável (§3.4):** os dados ficam no `Check` (`RollAttempts`) qualquer
  que seja a fonte. `service.RollSource` já é o ponto de troca do sorteio; o `Producer` registra
  quem produziu (`system`, `playerClick`; `typed` fica reservado para o dado físico). Trocar a
  fonte com a partida rolando = mudar quem preenche `Attempts`, sem mexer no `Derive`.
- **Visibilidade por jogador (§11, §12):** ver "Banco" abaixo.

### Banco (§12: "melhor desenho para tudo")

- `skill_test_batches` — o lote: partida, cena/round/turno do instante, modo de mostrar, valor
  para todos (CD, viés, modificador, consequência), `roll_missing` usado no fechamento,
  `created_at`, `concluded_at`.
- `skill_tests` — um `Check` por linha: `batch_uuid` (NULL nas origens futuras), `action_uuid` e
  `chain_index` **não** entram agora (a fase 2 os acrescenta numa migração dela; a forma da tabela
  não os impede), ficha, assunto, CD (valor, origem: digitada/rápida/rolada, dados da CD),
  viés, modificador, passivo, dados (`JSONB`), produtor, estado, troca pedida/decidida, total,
  margem, consequência aplicada.
- **`skill_test_viewers`** — a tabela de relacionamento "o quê × quem vê": `(test_uuid,
  player_uuid)` como chave, `match_uuid`, `granted_at` (o "quem vê **daqui para frente**" do §11:
  o leitor vê o que aconteceu a partir de `granted_at`). Índices: PK `(test_uuid, player_uuid)` e
  `(match_uuid, player_uuid)` (a leitura do histórico de um jogador). Um teste **público** marca
  `skill_tests.public = true` e não tem linhas aqui (a compactação do §12: revelado a todos, os
  registros por jogador deixam de importar e são apagados).
- **As listas dentro da linha** (`actions.hidden_from`, `character_status_effects.audience`,
  `status_effect_events.views/hidden_from`) **não mudam na fase 1**. A fase 5 (percepção por
  jogador) as migra para a mesma forma de relacionamento. **Decisão:** a tabela nasce como
  `skill_test_viewers`, específica dos testes. Uma tabela genérica
  ("qualquer coisa × quem vê") sem chave estrangeira real perderia a integridade que o banco dá de
  graça; a fase 5 cria a irmã para ações e eventos de status, com o mesmo formato e os mesmos
  índices. O formato é o que se padroniza, não a tabela.
- **Preferência do mestre** (§4.6, "Rolar por quem falta" lembrado por mestre, em todas as
  partidas): `user_preferences(user_uuid PK → users, skill_test_roll_missing BOOL NOT NULL DEFAULT
  true, updated_at)`. Tabela própria em vez de coluna em `users`: preferências de mesa vão crescer
  (tempo-limite, dado físico) e não são dado de autenticação.

### Quando grava

A regra da casa: fora de turno, na hora; dentro de um turno aberto, ao vivo e durável no
fechamento (`turnWrites`, `TurnCloseData`), falha cura na próxima gravação. O lote segue a mesma
regra a cada mudança (criado, rolou, troca decidida, concluído).

### Fio (rascunho; o contrato final sai com as tarefas)

Contrato novo: `docs/dev/api/match-skill-tests.md` (registrado em `documentation-map.yaml`).

- Mestre → servidor: `request_skill_test` (o lote), `decide_skill_test_swap` (aceitar / negar /
  trocar, com CD e viés), `conclude_skill_test_batch` (`rollMissing`).
- Jogador → servidor: `roll_skill_test` (com `swapTo` opcional: só a perícia, sem texto).
- Servidor → cliente, **por destinatário**: `skill_test_requested`, `skill_test_updated`,
  `skill_test_batch_concluded`; `match_full_state.skillTests` na reconexão; o histórico ganha os
  testes (`match-history.md`).
- O modo de mostrar corta o que o jogador recebe: CD antes (modo 1), CD depois (2), só
  passou/falhou (3), nada (4).

## Lacunas no spec (a sessão de PO responde; o spec é corrigido)

Cada uma com a recomendação do tech lead. Nenhuma foi decidida aqui.

- **L1 — Teste público (§4.2) × os quatro modos (§4.3).** "Teste público aparece na mesa para
  todos", mas o spec não diz quem decide se um teste é público, nem quem vê nos modos 1–3 quando
  não é. *Rec.:* o pedido ganha a marca **"Público"**, desligada por padrão. Desligada: só o mestre
  e o dono do personagem veem. Ligada: a mesa toda vê o resultado, cortado pelo mesmo modo. O modo
  4 (secreto) ignora a marca.
- **L2 — Quando a falha pesa.** Na hora em que o resultado sai, ou só no "Concluir"? *Rec.:* na
  hora, como os testes automáticos do spec de status (§5.1: "fora de turno, entra na hora; o
  mestre desfaz"). Exceções: a troca pendente pesa quando o mestre decide, e "não rolou" pesa no
  "Concluir". Dentro de um turno aberto: vale ao vivo, durável no fechamento (regra da casa).
- **L3 — Dano da falha e o teste de atordoamento.** O §4.5 manda o dano seguir a ordem de um golpe,
  que termina no teste de atordoamento (Tenacidade contra o dano final → Atordoado). **Esse teste
  não existe no motor hoje, nem para o golpe de combate** (spec de status §6.2, item 4; os testes
  automáticos ficaram de fora das fases de status). *Rec.:* a fase 1 faz o dano até o HP (e a
  morte, pela regra que já existe); o teste de atordoamento chega junto dos outros testes que o
  sistema rola (fase 3), para o golpe de combate e para o dano da falha ao mesmo tempo. Fazer só
  aqui deixaria a armadilha atordoar e a espada não.
- **L4 — A defesa que reduz o dano da falha.** Passiva (o valor base, como a defesa padrão) ou
  rolada? *Rec.:* passiva, como a defesa padrão; a Guarda aberta a faz rolada (regra que já
  existe).
- **L5 — Dano em dados: uma rolagem ou uma por personagem?** E a "metade no sucesso": metade de quê,
  e como arredonda? *Rec.:* uma rolagem para o lote (é a mesma explosão); o ajuste por personagem
  pode trocar o dano (valor ou uma rolagem própria). Metade do dano bruto, **arredondada para
  baixo** (como o erro crítico), antes da defesa.
- **L6 — Passivo ou rolado no pedido.** O §3.3 diz que passivo é "sobretudo o teste rolado sem o
  personagem saber". Um teste secreto (modo 4) é passivo? O pedido tem a escolha? *Rec.:* o pedido
  ganha a marca **"Passivo"**, desligada por padrão (o pedido é o personagem reagindo: rola). O
  mestre liga quando o personagem não sabe do teste. Viés num passivo o torna rolado (regra que já
  existe).
- **L7 — "Concluir" com uma troca pendente.** *Rec.:* conta como **Negar** (os dados já caíram; vale
  a perícia original), com a checkbox marcada ou não.
- **L8 — Falha automática por status** (Inconsciente, Atordoado, sentido anulado). O personagem
  falha sem rolar (total 0). O jogador ainda precisa clicar? *Rec.:* não; o sistema resolve na hora,
  como o NPC, e o card mostra "falhou automaticamente". O que a falha causa pesa normalmente.
- **L9 — A CD rolada no lote e os "outros dados".** *Rec.:* o "valor para todos" rola uma vez; o
  ajuste por personagem tem CD própria (digitada, rápida ou rolada à parte). "Outros dados" =
  qualquer combinação dos dados que o sistema já conhece (D4, D6, D8, D10, D12, D20), com
  quantidade.
- **L10 — Editar o pedido depois de enviar.** O §4.1 põe viés e modificador "antes de enviar", e o
  §3.5 fala de "até ele editar" a CD rolada. *Rec.:* na fase 1 o mestre só mexe no teste ao decidir
  uma troca (§4.2); o "até ele editar" é do Preso por coisa (fase 3).

**Leituras minhas, a confirmar junto (não as trato como lacuna):** o pedido vale a qualquer momento
fora de uma ação, em roleplay e em batalha, com ou sem turno aberto; rolar não gasta barra nem entra
na fila; um lote com turno aberto aparece no histórico daquele turno, como as master actions.
