# Match / Testes de perícia — Protocolo WebSocket

**Status:** implementado (back, fases 1 e 2 dos testes de perícia; a fase 2, a corrente, está na
[§16](#16-a-corrente--testes-dentro-da-ação-e-da-reação); a fase 3, PR 2 — a corrente contra um status, os
testes automáticos e o Atordoado pelo dano —, em [Mudanças da fase 3, PR 2](#mudanças-da-fase-3-pr-2), contrato
escrito antes do código; o "Metade no sucesso" saiu em 2026-12-22: [Mudanças de
2026-12-22](#mudanças-de-2026-12-22-sem-metade-no-sucesso)). Contrato de handoff para o
front. Cada nome, campo, valor de enum, código de erro e frase abaixo foi conferido contra
`internal/app/game/message.go`, `internal/app/game/skill_tests.go`, `internal/app/wire/skilltestwire/`,
`internal/domain/skilltest/`, `internal/domain/match/matchsession/skill_tests.go` (+ `error.go`),
`internal/application/match/skill_tests.go` e `internal/application/match/get_match_history.go`; a corrente
(§16): `internal/app/game/chain.go`, `chain_commands.go`, `reaction_configuring.go`,
`internal/app/wire/skilltestwire/chain.go`, `internal/domain/skilltest/chain.go` e
`internal/domain/match/matchsession/chain*.go`.
**Se achar divergência, o bug é do contrato**: corrija este arquivo.

Complementa [`match-combat-ws.md`](match-combat-ws.md) (envelope, `error`, `match_full_state`,
`character_hp_changed`) e [`match-status-effects.md`](match-status-effects.md) (o que a falha aplica). O
desenho e o porquê estão em [`../match/skill-tests.md`](../match/skill-tests.md); as regras para quem
joga, em [`../../game/testes.md`](../../game/testes.md); o spec de produto, em
`docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` (§3, §4 e §16).

**Servidor:** `cmd/game/` · mesmo socket e mesmo envelope de `match-combat-ws.md` §1. O histórico (REST)
está em [§15](#15-histórico).

---

## 1. O que é um teste, para o front

O **mestre pede um lote** de testes: uma perícia **ou** um atributo, para um ou mais personagens
(PJ e NPC), com a CD (a dificuldade), um viés e um modificador, o modo de mostrar a dificuldade e, se
quiser, **o que a falha causa** (status e/ou dano). Cada personagem do lote vira **um teste**. O
**jogador aperta um botão para rolar** o teste do seu personagem e já vê o resultado; o NPC é rolado
pelo sistema no pedido. Quando o mestre **conclui** o lote, quem não rolou é rolado pelo sistema ou
falha, conforme ele escolheu.

Pontos que o front não pode errar:

- **Quem rola o dado é o servidor.** O front nunca manda dado, total nem resultado: manda só
  `roll_skill_test` (o clique). Rolou uma vez, nunca de novo — um segundo clique é recusado e os dados
  não mudam.
- **O jogador nunca vê o que o modo do teste esconde** — nem no `skill_test_batch_updated`, nem no
  `match_full_state`, nem no histórico. **Campo ausente = o leitor não o vê**; nunca deduza um valor
  ausente ([§6](#6-o-que-o-jogador-vê-em-cada-modo)).
- **Quem vê o teste é decidido no pedido** e não muda depois ([§7](#7-quem-vê-o-teste-e-a-marca-público)):
  um jogador que passa a enxergar o personagem depois do pedido não passa a ver o teste.
- **Atingir a CD é passar** (`total >= CD`); o empate é sucesso (a narração o chama de "sucesso
  custoso"). A margem é `total − CD`.
- A falha **pesa na hora** do resultado (status, dano, morte): o servidor aplica e avisa pelas
  mensagens de status e de HP que já existem ([§9](#9-o-que-a-falha-causa)).

A **corrente** (testes dentro da ação e da reação) é outro fluxo, descrito na
[§16](#16-a-corrente--testes-dentro-da-ação-e-da-reação). O que **não** existe: [§13](#13-o-que-ainda-não-existe).

## 2. Índice

**Cliente → servidor**

| Mensagem | Quem envia | O que faz |
|---|---|---|
| [`request_skill_test`](#request_skill_test) | **só o mestre** (`forbidden` para os demais) | cria um lote de testes |
| [`roll_skill_test`](#roll_skill_test) | **o dono do personagem do teste** | rola o teste que aguarda; opcionalmente já pede a troca de perícia |
| [`decide_skill_test_swap`](#decide_skill_test_swap) | só o mestre | aceita, nega ou troca a perícia que o jogador pediu |
| [`conclude_skill_test_batch`](#conclude_skill_test_batch) | só o mestre | fecha o lote (rola ou não por quem falta) |
| [`enqueue_action` / `attach_reaction`](#161-o-envio) com `tests` e `chain` | o dono do personagem | manda os testes junto da ação ou da reação (§16) |
| [`edit_chain_test`, `remove_chain_test`, `add_chain_test`, `reorder_chain`](#164-os-quatro-comandos-do-mestre) | só o mestre | mexe na corrente (§16) |
| [`configuring_reaction`](#167-o-card-configurando-a-reação) | o dono de um alvo da ação aberta | liga/desliga o card (§16) |

**Servidor → cliente**

| Mensagem | Destino |
|---|---|
| [`skill_test_batch_updated`](#5-skill_test_batch_updated) | **por destinatário**: o mestre sempre, com o lote inteiro; cada jogador só se lê algum teste do lote, e só com os testes que lê |
| `match_full_state.skillTestBatches`, `.skillTestRollMissing`, `.skillTestPrivateByDefault` | quem conecta/reconecta — [§10](#10-reconexão--match_full_state) |
| [`action_chain_updated`](#162-action_chain_updated), [`feint_perceived`](#166-a-finta), [`reaction_configuring`](#167-o-card-configurando-a-reação), `match_full_state.chains`/`.configuringReactions` | a corrente (§16) |
| [`character_hp_changed`](match-combat-ws.md#character_hp_changed), [`status_effects_updated`](match-status-effects.md#8-status_effects_updated), `action_cancelled` | o que a falha causou — mensagens que já existem, na ordem de [§11](#11-ordem-das-mensagens) |

Todo comando **sem sessão viva** (partida em lobby) responde `match_not_started`, e toda mensagem numa
partida encerrada responde `match_already_ended`.

## 3. Valores (enums)

Todos os valores do fio são camelCase em inglês; **os nomes em português são do front**. O servidor
nunca manda o nome em português (só dentro das frases de erro).

### `displayMode` — o que o jogador vê da dificuldade

| Valor | Spec §4.3 | O que significa |
|---|---|---|
| `explicit` | modo 1 | o jogador vê a CD **antes** de clicar |
| `afterRoll` | modo 2 (**padrão**: `displayMode` ausente no pedido) | a CD aparece **depois** da rolagem |
| `hidden` | modo 3 | o jogador vê o próprio total e passou/falhou, **sem a CD e sem a margem** |
| `secret` | modo 4 | o jogador **nem sabe** que houve teste; só o mestre vê. **O sistema rola por ele no pedido**, como o de um NPC (`rolled`, `producer: "system"`, a falha pesa na hora): não há mão de jogador a esperar |

Valor desconhecido no pedido → `skill_test_invalid` (`Esse modo de mostrar o teste não existe.`).

### `state` — onde o teste está

| Valor | Significa |
|---|---|
| `awaiting` | aguardando o clique do dono |
| `swapRequested` | o dono rolou e pediu outra perícia/atributo; **espera a decisão do mestre** |
| `skipped` | **só na corrente** ([§16](#16-a-corrente--testes-dentro-da-ação-e-da-reação)): veio depois da queda e **não aconteceu**; sem total, sem passou/falhou. Os dados ficam guardados; se o mestre desligar a queda, volta a `rolled` |
| `rolled` | tem resultado (rolou pelo clique, pelo sistema, passivo ou falha automática) |
| `notRolled` | o mestre concluiu sem rolar por quem faltava, ou a ficha saiu da partida; **sem dados, sem total** — vale como falha |

### `producer` — quem produziu os dados

`system` (NPC, teste de PJ no modo `secret`, "rolar por quem falta", teste passivo, falha automática) ou `player` (o clique do
dono; também `player` enquanto `swapRequested`). Ausente enquanto `awaiting` e em `notRolled` (inclusive no teste que estava em `swapRequested` e saiu sem desfecho porque a ficha deixou a partida: o servidor limpa o `producer` ali). Existe para o futuro dado digitado/físico: o front só o exibe.

### `decision` (de `decide_skill_test_swap`)

`accept` · `deny` · `replace`.

### Assunto (`subject`)

Exatamente **um** de `skill` ou `attribute`, com o **nome do enum do back** (maiúscula inicial,
inglês; os mesmos de `skills[].skillName` da ficha). `face` só com a perícia `Tact`.

| Campo | Valores |
|---|---|
| `skill` | `Vitality`, `Energy`, `Defense`, `Force`, `Grab`, `Charge`, `Quickness`, `Accelerate`, `Brake`, `Legerity`, `Repel`, `Feint`, `Acrobatics`, `Evasion`, `Sneak`, `Reflex`, `Accuracy`, `Stealth`, `Vision`, `Hearing`, `Smell`, `Tact`, `Taste`, `Heal`, `Breath`, `Tenacity`, `Focus`, `WillPower`, `SelfKnowledge`, `Coa`, `Mop`, `Aop` |
| `attribute` | `Resistance`, `Strength`, `Agility`, `Celerity`, `Flexibility`, `Dexterity`, `Sense`, `Constitution`, `Resilience`, `Adaptability`, `Judgment`, `Creativity`, `Flame`, `Conscience` |
| `face` | `touch` · `balance` · `preemption`; só com `skill: "Tact"`; ausente em `Tact` = `touch` |

O servidor devolve o assunto no mesmo formato, omitindo o que não se aplica
(`{ "attribute": "Resilience" }`).

### Dados (`dice`)

Listas de **lados**: `4`, `6`, `8`, `10`, `12`, `20` (D4…D20), de 1 a 20 dados. Qualquer combinação.
Os rótulos de CD rápida (10/15/20/25/30/40) são do front: o servidor recebe só o número.

## 4. Cliente → servidor

### `request_skill_test`

**Quem:** só o mestre (`forbidden`, `Só o mestre pode pedir um teste.`). **Quando:** a qualquer momento
fora de uma ação, com ou sem turno aberto; **não gasta barra nem entra na fila**. O pedido é **tudo
ou nada**: validado inteiro antes de mudar ou rolar qualquer coisa; um pedido recusado não deixa lote.

```json
{
  "type": "request_skill_test",
  "payload": {
    "displayMode": "afterRoll",
    "public": true,
    "passive": false,
    "subject": { "skill": "Acrobatics" },
    "difficulty": { "value": 15 },
    "bias": 0,
    "modifier": 0,
    "failure": {
      "statuses": [ { "kind": "prone", "params": {} } ],
      "damage": { "value": 2, "dice": [6], "defendable": true }
    },
    "characters": [
      { "characterId": "11111111-1111-4111-8111-111111111111" },
      { "characterId": "22222222-2222-4222-8222-222222222222", "difficulty": { "value": 20 } },
      { "characterId": "33333333-3333-4333-8333-333333333333", "bias": 1 }
    ]
  }
}
```

| Campo | Tipo | Obrigatório | Notas |
|---|---|---|---|
| `displayMode` | string | não | [§3](#displaymode--o-que-o-jogador-vê-da-dificuldade); ausente (ou `""`) = `afterRoll`. **Um só para o lote.** |
| `public` | bool | não | a marca "Público" ([§7](#7-quem-vê-o-teste-e-a-marca-público)). **Ausente = o servidor calcula o padrão** (tabela da §16 L1); presente vale como veio. **Do lote.** Ignorada em `secret`. |
| `passive` | bool | não | padrão `false`. `true` = o teste **não rola**: lê o valor base (sem dado) e **resolve no pedido, sem clique**. Um viés (`bias` ≠ 0, ou o de um status) o torna rolado, como em qualquer teste passivo. O modo `secret` **não** liga isto sozinho (procurar de propósito, em segredo, rola dado). **Do lote.** |
| `subject` | objeto | **sim** | [§3](#assunto-subject). **A perícia/atributo é do lote** (não há ajuste por personagem). |
| `difficulty` | objeto | sim, **no lote ou em cada personagem** | `{ "value": int }` (CD digitada, 0–999) **ou** `{ "dice": [..] }` (CD rolada pelo sistema **uma vez** no pedido; o número fica até a troca). Os dois juntos, ou `{}` → `invalid_payload`. É o "valor para todos"; um personagem sem `difficulty` próprio usa este. |
| `bias` | int | não | viés do mestre, em **níveis**: `+1` vantagem, `-1` desvantagem, acumulam (um nível = um dado extra; o motor limita a ±10). Padrão 0. |
| `modifier` | int | não | número somado (ou subtraído) ao total. Padrão 0. |
| `failure` | objeto | não | o que a falha causa. Ausente = o teste só informa. |
| `failure.statuses` | lista | não | cada item é o `apply_status_effect` **sem** `characterIds` e sem `actionId`: `{ kind, sense?, aptitude?, params, alias?, visibility? }` ([`match-status-effects.md` §4–§5](match-status-effects.md#4-parâmetros-por-tipo)). Cada item é validado **no pedido**, com as mesmas regras do `apply_status_effect`. **`kind: "dead"` é recusado** (`O Morto entra só pela regra.`). |
| `failure.damage` | objeto | não | o dano da falha. |
| `failure.damage.value` | int | um dos dois | dano **fixo**, ≥ 0. |
| `failure.damage.dice` | int[] | um dos dois | dados do dano; **rolados uma vez no pedido** (é a mesma explosão para todos que usam este dano). Pode vir com `value`: **bruto = `value` + soma dos dados**. Sem `value` e sem `dice` → `invalid_payload`. |
| `failure.damage.defendable` | bool | não | `true` = a **Defesa passiva** do personagem reduz o dano ([§9](#9-o-que-a-falha-causa)). Padrão `false`. |
| ~~`failure.damage.halfOnSuccess`~~ | | | **saiu** (2026-12-22): quem passa não leva dano. Se vier, é **ignorado** (sem erro). Ver [Mudanças de 2026-12-22](#mudanças-de-2026-12-22-sem-metade-no-sucesso). |
| `characters` | lista | **sim** | ao menos um. Cada item é `{ characterId, difficulty?, bias?, modifier?, failure? }`. `characterId` é o id de **ficha** (o mesmo das peças e de `bars.characters`), sem repetição. |
| `characters[].difficulty` / `.bias` / `.modifier` / `.failure` | | não | o **ajuste por personagem**: cada campo dito **troca o do lote, inteiro** (um `failure` do personagem troca status **e** dano do lote; para tirar a falha de um personagem, mande `failure: {}`). O `bias` do personagem **troca** o do lote (não soma). Os campos não ditos herdam do lote. |

**O que o servidor faz no pedido:**

1. Cria o lote e **um teste por personagem**, na ordem de `characters`, todos `awaiting`.
2. Rola a CD e o dano de dados (uma vez para o lote; um ajuste com dados próprios rola os seus).
3. **Resolve na hora, sem clique** (`state: "rolled"`, `producer: "system"`): o **NPC** (o sistema rola),
   **todo personagem, se o modo é `secret`** (o jogador não recebe o teste nem o `testId`, então não
   há clique a esperar: o sistema rola por ele, sem ele saber), o teste de lote **passivo**, e quem tem **falha automática** por status (sentido anulado, Inconsciente,
   Atordoado… — o dado não é rolado e `autoFailed` vem `true`). A falha desses testes já **pesa** no
   mesmo comando.
4. Fixa **quem vê** cada teste ([§7](#7-quem-vê-o-teste-e-a-marca-público)).
5. Grava ([§12](#12-quando-é-gravado)) e responde com [`skill_test_batch_updated`](#5-skill_test_batch_updated).

Cada status da falha (a do lote e a de cada personagem) passa, no pedido, pela **mesma conferência do
`apply_status_effect`**: `params.controllerId` precisa ser um personagem da partida e
`visibility.playerIds` só jogadores dela (nunca o mestre). A recusa é a mesma (`status_effect_invalid`,
com a mesma frase) e **nada é criado** (nem dado gasto).

**Dispara:** `skill_test_batch_updated` (o mestre primeiro) e, se a falha automática/NPC causou algo,
as mensagens de [§11](#11-ordem-das-mensagens).

**Erros:** ver [§14](#14-catálogo-de-erros) — `forbidden`, `invalid_payload`, `skill_test_invalid`,
`status_effect_invalid`, `unknown_character`, `match_not_started`, `match_already_ended`, `game_error`.

### `roll_skill_test`

**Quem:** o **dono do personagem** do teste (a sessão confere; o mestre não rola por jogador — para isso
existe "Rolar por quem falta" em [`conclude_skill_test_batch`](#conclude_skill_test_batch)).

```json
{
  "type": "roll_skill_test",
  "payload": { "testId": "44444444-4444-4444-8444-444444444444" }
}
```

Com pedido de troca (o jogador quer testar outra perícia/atributo — **só o assunto, sem texto**):

```json
{
  "type": "roll_skill_test",
  "payload": {
    "testId": "44444444-4444-4444-8444-444444444444",
    "swapTo": { "skill": "Reflex" }
  }
}
```

| Campo | Tipo | Obrigatório | Notas |
|---|---|---|---|
| `testId` | uuid | sim | o `tests[].id` do lote. Ausente ou nulo → `invalid_payload`. |
| `swapTo` | `subject` | não | [§3](#assunto-subject). **Presente = o jogador pede a troca**: os dados caem **agora** (para a perícia atual) e o servidor guarda **sem mostrar**; o teste vai a `swapRequested` e espera o mestre ([`decide_skill_test_swap`](#decide_skill_test_swap)). Ausente = o teste resolve no clique. |

**Só aquele jogador espera**: o resto do lote segue (os outros testes podem ser rolados enquanto a
troca está pendente).

**Rolou uma vez, nunca de novo.** O segundo `roll_skill_test` do mesmo teste → `skill_test_state`
(`Esse teste já foi rolado.`) e **os dados não mudam** (clique duplo e reenvio são seguros; o front deve
desabilitar o botão ao enviar).

**Dispara:** `skill_test_batch_updated` para o mestre e para **todo leitor de algum teste do lote**
(cada um com a projeção dele); depois, se a falha pesou, as mensagens de [§11](#11-ordem-das-mensagens).
Com `swapRequested` nada pesa ainda.

**Erros:** `invalid_payload`, `skill_test_invalid` (`swapTo` malformado), `forbidden` (não é o dono),
`skill_test_not_found`, `skill_test_state`, `unknown_character`, `match_not_started`,
`match_already_ended`.

### `decide_skill_test_swap`

**Quem:** só o mestre (`forbidden`, `Só o mestre decide a troca.`). Só vale para um teste em
`swapRequested`. **O teste resolve aqui**: o dono (e quem mais lê o teste) só agora vê o resultado.

```json
{
  "type": "decide_skill_test_swap",
  "payload": {
    "testId": "44444444-4444-4444-8444-444444444444",
    "decision": "replace",
    "subject": { "attribute": "Resilience" },
    "difficulty": { "value": 18 },
    "bias": 1
  }
}
```

| Campo | Tipo | Obrigatório | Notas |
|---|---|---|---|
| `testId` | uuid | sim | ausente/nulo → `invalid_payload` |
| `decision` | string | sim | `accept` lê a perícia que o jogador pediu; `deny` lê a original; `replace` lê `subject` (uma terceira). Qualquer outro valor → `skill_test_invalid` (`Essa decisão não existe.`). |
| `subject` | `subject` | **só em `replace`** | em `accept`/`deny` é ignorado. `replace` sem ele → `skill_test_invalid` (`Escolha a perícia ou o atributo.`). |
| `difficulty` | `{value}` ou `{dice}` | não | em `accept`/`replace`, **troca a CD do teste** (dados rolam uma vez, agora). Em `deny` é **ignorada** (mas, se malformada — os dois juntos ou `{}` — é recusada com `invalid_payload`: o fio é sempre validado). |
| `bias` | int | não | em `accept`/`replace`, **troca o viés** do teste. Em `deny`, ignorado. |

**Os dados são os que já caíram no clique** (nenhuma decisão re-rola): o total sai do valor da perícia
que ficou + esses dados + o modificador. O assunto que **vale** passa a ser o de `subject` do teste (em
`accept` e `replace` o assunto do teste muda; em `deny` fica o original; `swapTo` some).

**Dispara:** `skill_test_batch_updated` ao **mestre e aos leitores daquele teste** (os leitores dos
outros testes do lote **não** recebem), depois o que a falha causou ([§11](#11-ordem-das-mensagens)).

**Erros:** `forbidden`, `invalid_payload`, `skill_test_invalid`, `skill_test_not_found`,
`skill_test_state` (`Não há troca pedida nesse teste.` — inclusive decidir duas vezes),
`unknown_character`, `match_not_started`, `match_already_ended`.

### `conclude_skill_test_batch`

**Quem:** só o mestre (`forbidden`, `Só o mestre conclui o lote.`).

```json
{
  "type": "conclude_skill_test_batch",
  "payload": { "batchId": "55555555-5555-4555-8555-555555555555", "rollMissing": true }
}
```

| Campo | Tipo | Obrigatório | Notas |
|---|---|---|---|
| `batchId` | uuid | sim | o `batch.id`. Ausente/nulo → `invalid_payload`. |
| `rollMissing` | bool | **sim** | a checkbox "Rolar por quem falta". Ausente → `invalid_payload`. |

**O que o servidor faz, teste a teste, nos que ainda não têm desfecho:**

| Estado do teste | `rollMissing: true` | `rollMissing: false` |
|---|---|---|
| `awaiting` | rola pelo sistema → `rolled`, `producer: "system"` | `notRolled`, **falha** (leva o que a falha causa) |
| `swapRequested` | **conta como `deny`**: os dados que já caíram, a perícia original → `rolled` | idem (**troca pendente = negada** nos dois casos) |
| **qualquer um sem desfecho** cuja ficha **saiu da partida** (NPC removido) | `notRolled`, **sem consequência** (não há ficha); vale antes das linhas acima | idem |

`notRolled` carrega `passed: false`; a falha pesa como a de quem rolou e falhou. Os testes que já
tinham desfecho ficam como estão. O lote ganha `concludedAt` e `rollMissing` (a escolha do mestre).

**A escolha vira a preferência do mestre**, gravada **por usuário, em todas as partidas dele**: o
próximo `match_full_state` do mestre traz `skillTestRollMissing` com ela ([§10](#10-reconexão--match_full_state)).
O padrão, sem escolha gravada, é `true`. Se a gravação falhar, o conclude **vale mesmo assim** (a
preferência fica só na sala; vai para o log).

**Depois de concluído** o lote **sai do `match_full_state`** e some da memória da sala: um segundo
`conclude_skill_test_batch` dele, ou um `roll_skill_test`/`decide_skill_test_swap` de um teste dele,
responde `skill_test_not_found`. Concluído continua no [histórico](#15-histórico).

**Dispara:** `skill_test_batch_updated` ao mestre e a todo leitor (com `concludedAt`), depois o que as
falhas causaram ([§11](#11-ordem-das-mensagens)).

**Erros:** `forbidden`, `invalid_payload`, `skill_test_not_found`, `match_not_started`,
`match_already_ended`, `game_error`.

## 5. `skill_test_batch_updated`

**Direção:** servidor → cliente. **Destino:** por destinatário, em **pista direta**; o **mestre
primeiro**, depois cada jogador **conectado** que lê algum teste. Quem não lê teste algum do lote
(inclusive todos, no modo `secret`) **não recebe nada**.

```json
{ "type": "skill_test_batch_updated", "payload": { "batch": { } } }
```

**É o lote INTEIRO como o destinatário o vê**: **substitua** o lote de mesmo `id`, nunca acrescente
nem mescle. Mudou um teste, o lote todo vem de novo. Um lote novo = um `id` que o front ainda não tem.
A forma de `batch` depende de quem recebe: o mestre recebe `MasterBatch`; o jogador, `PlayerBatch`. Os
dois vêm no **mesmo `type`**; diferencie pelo papel do usuário (o mestre nunca recebe `PlayerBatch`).

### Visão do mestre

```json
{
  "type": "skill_test_batch_updated",
  "payload": {
    "batch": {
      "id": "55555555-5555-4555-8555-555555555555",
      "displayMode": "afterRoll",
      "public": true,
      "passive": false,
      "createdAt": "2026-12-08T15:00:00.123456Z",
      "tests": [
        {
          "id": "44444444-4444-4444-8444-444444444444",
          "characterId": "11111111-1111-4111-8111-111111111111",
          "subject": { "skill": "Acrobatics" },
          "state": "rolled",
          "producer": "player",
          "difficulty": { "value": 15 },
          "bias": 0,
          "modifier": 0,
          "failure": {
            "statuses": [ { "kind": "prone", "params": {} } ],
            "damage": { "value": 8, "dice": [6], "rolled": [6], "defendable": true }
          },
          "outcome": {
            "skillValue": 3, "dice": [4, 6], "rolled": [4, 6], "diceTotal": 10,
            "bias": 0, "modifier": 0, "passive": false, "total": 13,
            "critical": false, "criticalFailure": false, "autoFailed": false
          },
          "passed": false,
          "margin": -2,
          "consequence": {
            "applied": ["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"],
            "damage": {
              "raw": 14, "defense": 13, "final": 1, "newHp": 49,
              "defenseRoll": {
                "skillValue": 2, "dice": [], "diceTotal": 11, "bias": 0, "modifier": 0,
                "passive": true, "total": 13, "critical": false, "criticalFailure": false, "autoFailed": false
              }
            }
          },
          "resolvedAt": "2026-12-08T15:00:41.654321Z"
        },
        {
          "id": "66666666-6666-4666-8666-666666666666",
          "characterId": "33333333-3333-4333-8333-333333333333",
          "subject": { "skill": "Acrobatics" },
          "state": "awaiting",
          "difficulty": { "value": 15 },
          "bias": 1,
          "modifier": 0,
          "failure": {
            "statuses": [ { "kind": "prone", "params": {} } ],
            "damage": { "value": 8, "dice": [6], "rolled": [6], "defendable": true }
          }
        }
      ]
    }
  }
}
```

| Campo | Tipo | Notas |
|---|---|---|
| `batch.id` | uuid | |
| `batch.displayMode` | string | [§3](#displaymode--o-que-o-jogador-vê-da-dificuldade) |
| `batch.public` | bool | a marca "Público" **já resolvida** (o padrão calculado, se o pedido não a trouxe) |
| `batch.passive` | bool | |
| `batch.createdAt` | string | RFC 3339 com microssegundos (pode ir para `new Date`) |
| `batch.concludedAt` | string | ausente = aberto |
| `batch.rollMissing` | bool | só em lote concluído: como o mestre concluiu |
| `batch.tests[]` | lista | na ordem de `characters` do pedido; **sempre lista** |
| `.id`, `.characterId` | uuid | `characterId` = ficha |
| `.subject` | `subject` | **o que vale agora** (muda numa troca aceita/trocada) |
| `.state`, `.producer` | string | [§3](#state--onde-o-teste-está); `producer` ausente enquanto `awaiting` |
| `.difficulty.value` | int | **a CD valendo** (numa CD rolada, a soma dos dados) |
| `.difficulty.dice` / `.rolled` | int[] | só numa CD rolada: os lados e as faces que caíram (segredo do mestre) |
| `.bias`, `.modifier` | int | o que o **mestre** pediu para este teste (o viés de status entra só em `outcome.bias`) |
| `.failure` | objeto | o que a falha causa **para este personagem**, como pedido; ausente = nada |
| `.failure.statuses[]` | lista | o formato do pedido (`{ kind, sense?, aptitude?, params, alias?, visibility? }`) |
| `.failure.damage` | objeto | `value` = a parte **fixa** (sempre presente; 0 num dano só de dados); `dice` = lados; `rolled` = as faces que caíram no pedido; `defendable`. **Bruto = `value` + soma de `rolled`.** |
| `.swapTo` | `subject` | só em `swapRequested`: a perícia que o jogador pediu |
| `.outcome` | objeto | só em `rolled`: a rolagem inteira (abaixo) |
| `.passed` | bool | em `rolled` e `notRolled` (`notRolled` = `false`) |
| `.margin` | int | só em `rolled`: `total − CD` (**negativo = faltou**) |
| `.autoFailedBy` | string[] | só quando `outcome.autoFailed`: os `kind` de status que causaram a falha automática (**todos**, para o mestre) |
| `.consequence` | objeto | o que a falha **de fato** causou ([§9](#9-o-que-a-falha-causa)); ausente = nada causado |
| `.resolvedAt` | string | RFC 3339 |

`outcome` (a mesma forma da rolagem do motor, em `skillValue`/`dice`/…):

| Campo | Notas |
|---|---|
| `skillValue` | o valor do personagem na perícia/atributo |
| `dice` | os dados **que valem** (ficam os 2 melhores/piores com vantagem/desvantagem); `[]` num teste passivo ou falha automática |
| `rolled` | **todos** os dados que caíram (inclui os extras do viés); ausente sem dados |
| `diceTotal` | a soma de `dice` (num teste passivo, o valor base do conjunto: 11 no 2D10) |
| `bias`, `modifier` | o **viés líquido** (mestre + status, limitado a ±10) e o modificador **líquido** (mestre + penalidade de status) que pesaram |
| `passive` | o teste leu o valor base, sem rolar |
| `total` | **o número que se compara à CD** (já com crítico: dobrado; erro crítico: metade para baixo) |
| `critical`, `criticalFailure` | o crítico é lido nos dados (ver [`docs/game/dados.md`](../../game/dados.md)) |
| `autoFailed` | falhou sozinho (`total` 0, sem dados, sem crítico) |

### Visão do jogador

```json
{
  "type": "skill_test_batch_updated",
  "payload": {
    "batch": {
      "id": "55555555-5555-4555-8555-555555555555",
      "displayMode": "afterRoll",
      "createdAt": "2026-12-08T15:00:00.123456Z",
      "tests": [
        {
          "id": "44444444-4444-4444-8444-444444444444",
          "characterId": "11111111-1111-4111-8111-111111111111",
          "subject": { "skill": "Acrobatics" },
          "state": "rolled",
          "producer": "player",
          "difficulty": 15,
          "total": 13,
          "dice": [4, 6],
          "passed": false,
          "margin": -2
        }
      ]
    }
  }
}
```

| Campo | Tipo | Notas |
|---|---|---|
| `batch.id`, `.displayMode`, `.createdAt`, `.concludedAt?` | | como no mestre; **não** existem `public`, `passive`, `rollMissing` |
| `batch.tests[]` | lista | **só os testes de que ele é leitor** ([§7](#7-quem-vê-o-teste-e-a-marca-público)); na ordem do lote; sempre lista (e o lote só chega se sobrou algum) |
| `.id`, `.characterId`, `.subject`, `.state` | | como no mestre. **Atenção:** `subject` é o que vale agora; com troca pendente continua o original |
| `.producer` | string | `system` · `player`; ausente se não há |
| `.difficulty` | **int** | a CD (só o número, **sem** dados). **Ausente = ele não a vê** |
| `.total` | int | o `outcome.total`. Ausente = não vê (ou o teste não rolou) |
| `.dice` | int[] | os dados que valem. Ausente também num teste passivo ou falha automática (sem dados) |
| `.critical`, `.criticalFailure`, `.autoFailed` | bool | só vêm quando `true` |
| `.autoFailedBy` | string[] | só com `autoFailed: true`: os `kind` de status causadores **que este jogador vê** naquele instante (a mesma regra de visibilidade dos status). **`[]` = "um status que você não conhece"** — mostre algo como "falhou automaticamente por um efeito desconhecido", nunca nomeie. |
| `.passed` | bool | **ausente** enquanto não há desfecho |
| `.margin` | int | `total − CD`; nunca no modo `hidden` |
| `.swapTo` | `subject` | **só o dono**, e só em `swapRequested` |

O jogador **nunca** recebe: `outcome` (`skillValue`, viés e modificador líquidos), `bias`, `modifier`,
`failure`, `consequence`, `rolled`, os dados da CD, `public`, `passive` e `rollMissing`.

## 6. O que o jogador vê em cada modo

Valem para o **leitor** do teste (o dono do personagem ou quem o enxerga com "Público" ligado). O modo
`secret` não entra: **nenhum jogador recebe nada**.

| Estado do teste | `explicit` | `afterRoll` | `hidden` |
|---|---|---|---|
| `awaiting` | `difficulty` | só `id`, `characterId`, `subject`, `state` | só `id`, `characterId`, `subject`, `state` |
| `swapRequested` | `state` (+ `producer: "player"`) e `difficulty`; **o dono** também `swapTo` | só `state` (+ `producer: "player"`); **o dono** também `swapTo` | idem |
| `rolled` | `difficulty`, `total`, `dice`, `passed`, `margin` (+ `critical`/`criticalFailure`/`autoFailed`/`autoFailedBy` quando valem) | idem (a CD aparece agora) | `total`, `dice`, `passed` (+ flags), **sem** `difficulty`, **sem** `margin` |
| `notRolled` | `difficulty`, `passed: false` | `difficulty`, `passed: false` | `passed: false` |

Resumo por campo:

- **`difficulty`** (a CD): `explicit` desde o pedido; `afterRoll` quando o teste tem desfecho
  (`rolled` **ou** `notRolled`); `hidden` **nunca**.
- **`total`** e **`dice`**: em qualquer modo, só em `rolled`.
- **`passed`**: em qualquer modo, com desfecho (`rolled`, `notRolled`).
- **`margin`** (`total − CD`): `explicit` e `afterRoll`, só em `rolled`; `hidden` **nunca**. No modo
  `hidden`, nenhum campo deixa deduzir a CD (nem `difficulty`, nem `margin`).
- **Com troca pendente** (`swapRequested`) **nem o próprio dono vê o resultado**, em modo nenhum. A CD
  não é resultado: em `explicit` ela **segue** na mensagem (inclusive na recarga e no histórico), porque
  o jogador a vê desde o pedido; nos outros modos não vai. Só o dono recebe `swapTo`.
- Em `explicit`, **a CD pode mudar na decisão da troca** (o mestre pode ajustá-la): a que vale é a da
  mensagem do desfecho.

## 7. Quem vê o teste e a marca "Público"

No lote, a lista de leitores de cada teste é **fixada no pedido** e nunca recalculada. O mestre **sempre** vê tudo
e **não entra** na lista (não é linha). Para os jogadores:

| Situação | Quem lê cada teste |
|---|---|
| `displayMode: "secret"` | **ninguém** (só o mestre) |
| `public: false` | **o dono do personagem** (PJ). NPC não tem jogador: só o mestre |
| `public: true` | o dono **e cada jogador da partida que enxerga o personagem naquele instante** (conectado ou não): a regra de visão que já vale para o resto da mesa — névoa e Escondido |

**"Quem enxerga naquele instante"** é o do **pedido**: depois dele, um jogador que passa a enxergar
(sai o Escondido, a peça entra na visão) **não** passa a ver o teste, e quem deixa de enxergar continua
a ver o que já era dele.

**O padrão de `public` quando o pedido não a traz** (`skilltest.PublicByDefault`, o servidor decide):

1. Se a falha aplica **qualquer** status que **não** é público por padrão (a coluna "Padrão de quem vê"
   de [`match-status-effects.md` §3](match-status-effects.md#kind): `paralyzed`, `stupefied`, `injured`,
   `slowed`, `sense`, `weakened`, `bleeding`, `freezing`, `poisoned`, `compelled`, `controlled`,
   `hidden`) → **desligada** (o teste entregaria o status). A `visibility` posta no item **não** entra
   nesta conta, só o `kind`.
2. Senão, pelo assunto, a tabela abaixo; **tudo o que não está nela vem ligada**.

| Vem **desligada** por padrão | |
|---|---|
| perícias | `Vision`, `Hearing`, `Smell`, `Taste`, `SelfKnowledge` |
| perícia `Tact` | só nas faces `touch` e `preemption` (`Tact` sem `face` conta como `touch`); `balance` vem ligada |
| atributos | `Resilience`, `Adaptability`, `Judgment`, `Creativity` |

(`Stealth`/Furtividade, `Feint`/Finta e o resto: ligadas.) Presente no pedido, `public` vale como veio.

**A tabela vem no `match_full_state` do mestre** (`skillTestPrivateByDefault`, [§10](#10-reconexão--match_full_state))
para a tela mostrar o padrão ao montar o pedido — mas **o front não precisa decidir**: mande `public`
só se o mestre mexeu na marca; o servidor calcula o resto (e o padrão depende também dos status da falha,
que a tabela não cobre — por isso o `batch.public` devolvido é a verdade).

## 8. Os fluxos

**Pedido → clique → resultado.**

1. Mestre: `request_skill_test`. Todos os leitores (e o mestre) recebem o lote; NPC, passivo e falha
   automática já vêm `rolled`.
2. Cada jogador: `roll_skill_test { testId }`. Todos os leitores de algum teste do lote recebem o lote
   de novo.
3. Mestre: `conclude_skill_test_batch`.

**Troca de perícia.**

1. Jogador: `roll_skill_test { testId, swapTo }` → o teste fica `swapRequested`. Mestre e dono recebem o
   lote (o dono vê só `state` e o `swapTo` dele, sem resultado; o mestre vê `state: "swapRequested"` e
   `swapTo`, **sem `outcome`**: os dados já caíram, mas o servidor só mostra o resultado quando o teste
   resolve). Os outros leitores veem o teste só como `swapRequested` (e, em `explicit`, com a CD).
2. Mestre: `decide_skill_test_swap { decision }`. O teste resolve **com os mesmos dados**; só agora o
   dono vê o resultado.
3. Se o mestre concluir o lote antes de decidir, a troca conta como **negada**.

**Concluir.** Ver a tabela de [`conclude_skill_test_batch`](#conclude_skill_test_batch).

## 9. O que a falha causa

Quando um teste **resolve** (no clique, na decisão da troca, na conclusão, ou no pedido para NPC/
passivo/falha automática), o servidor aplica a falha **na hora**, no mesmo comando:

- **Falhou** (`passed: false`, inclusive `notRolled` e falha automática): leva os **status** e o
  **dano inteiro**.
- **Passou**: não leva **nada** — nem status, nem dano, nem o Atordoado que viria do dano (dono,
  2026-12-22).
- Sucesso que aplica status: não existe (o mestre aplica na mão).

**Status da falha.** Aplicados como o `apply_status_effect` os aplicaria (Inconsciente traz Caído; o
`applied` lista os dois). Cada status da falha tem o formato do `apply_status_effect` sem
`characterIds` nem `actionId`, **inclusive `bringAlong`** (`{"prone": false}` no Inconsciente não traz
o Caído) e os parâmetros da fase 3 ([`match-status-effects.md` §4](match-status-effects.md#4-parâmetros-por-tipo)).
Um Preso por coisa com a CD em dados (`difficulty: {"dice": […]}`) rola a CD **quando a falha vale**,
uma vez por personagem que falhou. **Um status que o personagem já tem é pulado, sem erro** (fica o que já está; o
resto da falha vale e o lote segue); o `kind` pulado vai em `consequence.skipped` (ex.: `"skipped": ["prone"]`, **e não** em `applied`, que fica ausente se nada novo entrou) — **só o mestre** vê.
**Quem segura não testa.** Um Preso por personagem (`by: "character"`) na falha não pode ter como
`holderId` um dos personagens do lote: o `request_skill_test` é recusado (`status_effect_invalid`, `Quem
segura não pode estar entre os que testam.`), antes de algum dado cair. Se ainda assim chegar à falha um
Preso em que o personagem seguraria a si mesmo, ele é **pulado** para esse personagem (`skipped`), como o
status que ele já tem; o lote nunca é abortado. (A corrente não tem falha: a regra é só do pedido.)

**Dano.** `final = max(0, raw − defense)`. Quando há teste de Defesa, `defenseRoll.total` registra
o resultado e `defense = max(0, defenseRoll.total)` dá o desconto. Por exemplo, com Defesa base 11,
penalidade 14 e dano bruto 5, `defenseRoll.total` é −3, `defense` é 0 e `final` é 5.
A defesa só conta se `defendable` é `true`: é a
**Defesa passiva** (o valor base do conjunto + a perícia Defesa, a mesma da defesa padrão); a **Guarda
aberta obriga a rolar**, e os dados caem ali, uma vez (`consequence.damage.defenseRoll`); um status que
tira a defesa padrão leva o bruto inteiro. Sem `defendable`, `defense` é 0. O HP desce pelo mesmo
caminho do dano de turno. Contra um soco, o mesmo total reduz o dano quando a defesa teve
sucesso. Dano de teste não tem atacante e nunca gera [dano que volta](match-combat-ws.md#o-dano-que-volta).

**Morte.** HP abaixo do mínimo da barra aplica o **Morto** (`dead`) **na hora** (`consequence.died`),
pelo mesmo caminho de um status; a fila do morto cai como no fechamento de turno.

`consequence` (só o **mestre**): `applied` (ids dos efeitos aplicados), `skipped` (kinds pulados),
`damage` (`raw`, `defense`, `final`, `newHp`, `defenseRoll?`), `died`. Ausente = nada foi causado (passou,
falha sem nada, ou a ficha saiu da partida). O jogador não recebe `consequence`: vê o efeito
pelas mensagens que já existem (`status_effects_updated`, `character_hp_changed`) e **só** se elas o
alcançam (HP é do mestre e do dono; status segue a lista de quem vê).

**Os efeitos do personagem pesam** no teste como em qualquer rolagem (viés, penalidade e **falha
automática**); `outcome.bias`/`modifier` já trazem a soma deles com o que o mestre pediu.

## 10. Reconexão — `match_full_state`

`match_full_state` ([`match-combat-ws.md`](match-combat-ws.md#match_full_state)) inclui os campos abaixo.

| Campo | Para quem | Notas |
|---|---|---|
| `skillTestBatches` | todos | **sempre presente** (`[]` sem nenhum; nunca ausente nem `null`). Só os lotes **abertos** (não concluídos), na ordem de criação, **projetados como no `skill_test_batch_updated`**: o mestre, cada lote inteiro (`MasterBatch`); o jogador, só os lotes em que lê algum teste, com só esses testes (`PlayerBatch`). Lote `secret` **nunca** vai a jogador. |
| `perceptionRules` | **só o mestre** | [Regras de percepção da partida](#regras-de-percepção) e sentidos por ficha. |
| `skillTestRollMissing` | **só o mestre** | a preferência de "Rolar por quem falta" (a checkbox já nasce assim). `true` se ele nunca escolheu, ou se a leitura falhou. Ausente para o jogador. |
| `skillTestPrivateByDefault` | **só o mestre** | a tabela de [§7](#7-quem-vê-o-teste-e-a-marca-público): `{ "skills": ["Vision", "Hearing", "Smell", "Taste", "SelfKnowledge"], "attributes": ["Resilience", "Adaptability", "Judgment", "Creativity"], "tactFaces": ["touch", "preemption"] }`. Ausente para o jogador. |

Ao receber o `match_full_state`, **substitua** os lotes abertos que o front tinha pelos de
`skillTestBatches`. Um teste `awaiting` continua aguardando o clique depois de reconectar (os dados
caem no clique, não antes). Um lote concluído não vem (use o histórico). O `match_full_state` só sai com
**sessão viva** (não existe no lobby).

## 11. Ordem das mensagens

Num mesmo comando, o servidor manda **primeiro** o `skill_test_batch_updated` (o mestre antes dos
jogadores) e **depois** o que a falha causou, nesta ordem:

1. `skill_test_batch_updated`
2. [`character_hp_changed`](match-combat-ws.md#character_hp_changed) (quem vê a barra de Vida)
3. `action_cancelled` (as ações da fila que um status ou o Morto tirou), com `action_queued` e
   `bars_updated` se a fila mudou, e o `resolution_updated` do turno aberto se uma reação foi refeita
4. (se a falha aplicou um Escondido) a peça e as barras de quem ganhou ou perdeu a visão
5. [`status_effects_updated`](match-status-effects.md#8-status_effects_updated) (por destinatário)

Quando há gravação (fora de turno), ela termina **antes** de qualquer mensagem sair.

## 12. Quando é gravado

A **regra da casa**, a mesma dos status: **fora de turno**, grava **na hora** (antes de avisar, numa
transação só com os status e as barras de HP que o comando mudou); com **turno aberto**, o lote vale
**ao vivo** mas só fica durável **com o fechamento do turno**, na transação dele — um reinício no
meio do turno o perde, junto com o turno. Uma gravação que falha **não derruba a mesa**: continua
pendente e vai na próxima (outra mudança de teste ou status, próximo fechamento de turno ou o
`end_match`).

- Cada mudança grava o **retrato inteiro do lote**; um retrato velho nunca sobrescreve um novo.
- **Reinício do servidor:** o lote gravado fora de turno e **ainda aberto** volta quando a sessão
  nasce, **com os dados já caídos** (o clique não re-rola nada). Um lote criado com turno aberto que não
  fechou some com o turno.
  Por exemplo, com o relógio parado e um lote gravado fora de turno, o
  mestre fecha A e abre B no mesmo comando. O jogador rola em B enquanto
  a sala ainda grava A. Se o servidor reiniciar depois de gravar A e antes
  de fechar B, o teste volta a `awaiting` e a ficha recupera a Vida que A deixou.
- **Fim da partida com lote aberto:** o lote fica como está (**não** é concluído); o `end_match` grava
  os pendentes.
- Os leitores (quem vê cada teste) são gravados com o lote, com o instante em que cada um passou a ver.

## Furtividade e busca

Veja a [regra de mesa](../../game/testes.md#perceber-quem-se-esconde).
O servidor resolve as tentativas na abertura da ação. O jogador envia `enqueue_action`
com `actorId`, os campos normais de velocidade e uma das opções abaixo.

| Intenção | Campo extra | Custo |
|---|---|---|
| Esconder-se parado | `"stealth": true` | Uma ação |
| Esconder-se ao andar | `"stealth": true` e `move` | Só movimento |
| Procurar | `"search": "Hearing"` | Uma ação a cada pedido |

Não envie alvo, ataque, finta, reação nem outros testes. A busca aceita `Vision`,
`Hearing`, `Smell` e `Tact` (preempção). Quem percebe o autor da ação de busca vê
`search`. Nenhum jogador recebe o resultado, mesmo quem procurou. O campo `stealth`
só segue para mestre e dono. A fila do mestre e a do próprio jogador mantêm a intenção
declarada. Os dados de Furtividade só saem quando a tentativa acontece.

Em `stealth` com `move`, o destino precisa mudar a casa da peça. Se já há
deslocamentos na fila, a origem é a última casa planejada. Repetir essa casa
gera `skill_test_invalid` antes da cobrança, mesmo alterando apenas a altura.
Para tentar de novo parado, omita `move`. Se a peça sair do mapa ou o movimento
não a deslocar na abertura, a Furtividade anterior e seus leitores continuam valendo.

A falha de carga do mapa impede as comparações. Nesse caso, aguarde a recuperação
antes de repetir a tentativa ou a busca, inclusive por `request_search`.
Veja [mapa indisponível](match-combat-ws.md#board_unavailable).

### Comandos do mestre

| Comando | Conteúdo de `payload` | Efeito |
|---|---|---|
| `request_search` | `characterId`, `sense` | Busca direta pela ficha com o sentido escolhido. |
| `edit_stealth` | `attemptId`, `bias`, `modifier` | Substitui a condição da tentativa. Campos numéricos ausentes valem zero. O viés vai de −10 a 10. |
| `set_perception_viewers` | `attemptId`, `visibility` | Substitui a lista da tentativa vigente. O mestre e o dono continuam com acesso. |

Exemplo de liberação a um jogador que vê por duas fichas. Envie o UUID do jogador uma vez.

```json
{
  "type": "set_perception_viewers",
  "payload": {
    "attemptId": "3022d99b-4968-4d9a-aea2-53e7742c0e64",
    "visibility": {
      "mode": "players",
      "playerIds": ["df54633d-a0de-4b1c-9768-668d965f321b"]
    }
  }
}
```

Em `players`, envie a lista completa. Acrescente os escolhidos que já podiam ver
para mantê-los. Uma lista vazia, `owner` ou `default` deixa só o mestre e o dono.
`public` inclui quem entrar depois. Uma nova tentativa invalida o identificador anterior,
mesmo que o efeito continue com o mesmo `effectId`. Um id superado, um jogador de
fora, o mestre na lista ou uma duplicação geram recusa sem mudar a seleção.
O mestre pode corrigir a tentativa do turno aberto e o empurrão feito entre turnos.
A edição usa a perícia e os efeitos de status do instante da tentativa e conserva
as permissões. Alterar o viés pode pedir dados extras. A comparação por observador
usa o resultado, o sentido, o ajuste de distância e parede e os cortes originais.

Fechar o turno encerra a edição mesmo se a gravação precisar de nova tentativa.
Editar uma Furtividade vigente de turno já encerrado gera `game_error`.
Em uma falha automática do observador, `grade` continua `none` mesmo se a nova
dificuldade chegar a zero ou ficar negativa.

### `perception_updated`

O mestre recebe `id` (o `attemptId` da ocorrência), `actorId`, `at`, `kind` e
`readings`. `actionId`, `turnId` e `effectId` aparecem quando existem. Cada leitura
traz `targetId` do escondido, `check` do observador e `grade` segundo os
[cortes da partida](#regras-de-percepção). As comparações são secretas, inclusive
quando o sentido encontrou o lugar exato.

| `kind` | Autor | Detalhes |
|---|---|---|
| `stealth` | Quem se escondeu | `stealth` traz o teste sem CD própria. `visibility` é a seleção atual. |
| `search` | Quem procurou | `readings` pode ser `[]`. Uma rolagem vale contra todas as dificuldades elegíveis. |
| `ambush` | Quem atacou | Um teste secreto rolado pelo servidor para cada ficha alvo do corpo a corpo com CD vigente. |

O dono recebe a própria Furtividade com `id`, `actorId`, `kind`, `at` e `stealth`
na projeção de jogador. Sem comparações, seleção ou dados de outros personagens.
A troca de leitores só confirma a nova lista ao mestre. Os demais recebem as
mudanças de peça e ícone a que tiverem direito. Na volta, `match_full_state.observations`
repõe as tentativas vigentes e, para o mestre, as buscas e emboscadas do turno
aberto. A chave vazia é omitida. Veja o [histórico de observações](match-history.md#furtividade-e-percepção-no-histórico--observations).

## Regras de percepção

`set_perception_rules` é exclusivo do mestre depois do início da partida. O conteúdo
substitui a configuração inteira. A resposta `perception_rules_updated` leva o mesmo
objeto só ao mestre. Na reconexão, use `match_full_state.perceptionRules` do mestre.
O campo fica ausente para jogadores.

```json
{
  "cuts": [5, 10, 15],
  "steps": [2, 3, 4, 6],
  "walls": [10, 5, 10],
  "senses": {}
}
```

O exemplo mostra os padrões. Os quatro campos são obrigatórios. O mestre pode
acrescentar `"bestForAll": true` com `"senses": {}`. Esse atalho preenche `best` para
todas as fichas presentes, inclusive NPCs. A resposta traz o mapa preenchido. Quem
entrar depois usa o padrão até o mestre alterar. Se a ficha não vê a casa, a comparação
sempre escolhe o melhor sentido restante, mesmo que haja outra preferência declarada.

| Campo | Regra |
|---|---|
| `cuts` | Três inteiros positivos estritamente crescentes. Zero é fixo e não é enviado. |
| `steps` | Acréscimos por duplicação da distância em casas, na ordem Visão, Audição, Olfato e Tato na preempção. |
| `walls` | Acréscimos únicos para Audição, Olfato e preempção. Parede bloqueia Visão. |
| `senses` | Objeto com UUID de ficha da partida como chave e `Vision`, `Hearing`, `Smell`, `Tact` ou `best` como valor. `best` escolhe o melhor para cada comparação. Ausência da ficha restaura Visão. |

Os ajustes são inteiros não negativos. Todos os números cabem em inteiro de 32 bits com sinal.
A recusa preserva o conjunto anterior. Os códigos são `forbidden` para jogador,
`match_not_started` antes da sessão, `match_already_ended` após o fim, `invalid_payload`
para formato ou comprimento errado, `unknown_character` para ficha fora da sessão,
`skill_test_invalid` para valores inválidos e `game_error` quando a gravação falha.

A [escala de percepção](../../game/testes.md#perceber-quem-se-esconde) sugere ao mestre
`none`, `presence`, `direction`, `distance` ou `exact`. A falha automática produz
`none`. Nenhum grau concede acesso por conta própria.

Na surpresa de um ataque corpo a corpo, o servidor rola por alvo sem solicitar
`roll_skill_test`. Em `ambush`, cada `readings[].check` usa `producer: "system"` e
`outcome.passive: false`. Leia `rolled`, `dice`, `bias`, `critical` e `criticalFailure`
como nos demais testes rolados. Com Guarda aberta, por exemplo, 9, 7 e 8 deixam
7 e 8. Em falha automática, `autoFailed` é verdadeiro e não há dados lançados.
A percepção habitual em `stealth` continua passiva.

O sucesso, inclusive empate, permite as [reações cabíveis](match-combat-ws.md#attach_reaction).
Com [`keep`](match-combat-ws.md#set_hidden_attack_policy), o jogador do alvo
ganha a liberação da tentativa vigente. Se houver novos leitores, o mestre recebe
primeiro um `perception_updated` de tipo `stealth` com o mesmo `id` e a nova
`visibility`, depois o de tipo `ambush` do golpe. Atualize a lista por `id`.
O dono do atacante não recebe outra cópia por essa concessão. Nem o alvo recebe
o resultado do teste. As permissões de outros jogadores permanecem iguais.
Um NPC não acrescenta o mestre à lista. Uma lista pública continua pública.

Se [`edit_action`](match-combat-ws.md#edit_action) acrescentar alvos à surpresa,
o mestre recebe a `ambush` completa com os mesmos `id`, `actionId` e `at`. Substitua
a ocorrência pelo `id`. A lista `readings` conserva as comparações anteriores e
inclui as novas, uma por ficha, mesmo quando o mestre volta a retirar um alvo.
O `check.resolvedAt` de cada alvo corresponde à abertura. A rolagem dispensa
clique e só há atualização de `stealth` se a tentativa original ganhar leitores.

## 13. O que ainda não existe

Para o front não procurar. **Nada disto está no fio** (a corrente, a reação com teste e o card "configurando" entraram na fase 2: [§16](#16-a-corrente--testes-dentro-da-ação-e-da-reação)):

- **Testes que o sistema pede sozinho** de resistência ao entrar num status e de
  equilíbrio do Tato. A Recuperação, a Cura de quem sangra desacordado e o atordoamento
  depois do dano já usam [testes automáticos](#automatic_tests).
- **"Cada parte na vez da sua barra"** na corrente (spec §17.9) e o salto com CD calculada pelo sistema:
  dependem do redesenho do movimento.
- **Dado digitado / dado físico** e a configuração "o jogador rola os testes que o sistema rola": futuro
  (`producer` já deixa a porta aberta).
- **Editar um pedido já enviado**: só dá para mexer num teste ao **decidir uma troca** (CD e viés).
  Também **não existe cancelar o lote**, nem **tempo-limite** automático (o lote espera o "Concluir"),
  nem "Desfazer".
- **Revelar um teste a todos** depois (a "revelação" dos status): não existe para testes.
- **`autoFailedBy` no histórico** do jogador vem sempre `[]` ([§15](#15-histórico)).

## 14. Catálogo de erros

Todos chegam em `error` (só a quem enviou): `{ "code", "message" }`. O texto de `message` é **uma frase em
português escrita para a tela**; o front só deve depender do `code`. Os textos abaixo são os exatos.

| `code` | `message` | Quando |
|---|---|---|
| `forbidden` | `Só o mestre pode pedir um teste.` | `request_skill_test` de jogador |
| `forbidden` | `Só o mestre decide a troca.` | `decide_skill_test_swap` de jogador |
| `forbidden` | `Só o mestre conclui o lote.` | `conclude_skill_test_batch` de jogador |
| `forbidden` | `Esse teste não é do seu personagem.` | `roll_skill_test` de quem não é o dono do personagem do teste |
| `match_not_started` | `A partida ainda não começou.` | qualquer um dos quatro, em lobby |
| `match_already_ended` | `A partida já terminou.` | qualquer mensagem numa partida encerrada |
| `invalid_payload` | `Não entendi o pedido de teste.` | `request_skill_test` com `payload` que não é JSON da forma |
| `invalid_payload` | `Não entendi a rolagem do teste.` | `roll_skill_test` malformado, ou `testId` ausente/nulo |
| `invalid_payload` | `Não entendi a decisão da troca.` | `decide_skill_test_swap` malformado, ou `testId` ausente/nulo |
| `invalid_payload` | `Não entendi a conclusão do lote.` | `conclude_skill_test_batch` malformado, `batchId` ausente/nulo ou **`rollMissing` ausente** |
| `invalid_payload` | `Escolha a CD por número ou por dados, não os dois.` | `difficulty` com `value` e `dice` (pedido, ajuste, decisão) |
| `invalid_payload` | `Escolha a CD do teste.` | `difficulty: {}` (nem `value` nem `dice`) |
| `invalid_payload` | `Escolha o dano da falha.` | `failure.damage` sem `value` e sem `dice` |
| `invalid_payload` | `Esse sentido não existe.` · `Essa aptidão não existe.` · outras frases do status (enum desconhecido em `params`, `visibility.mode` inválido…) | item de `failure.statuses` malformado — as frases e gatilhos são os de [`match-status-effects.md` §13](match-status-effects.md#13-catálogo-de-erros-desta-feature) |
| `skill_test_invalid` | `Escolha uma perícia ou um atributo para o teste.` | `subject` sem `skill` nem `attribute` |
| `skill_test_invalid` | `Escolha uma perícia ou um atributo, não os dois.` | `subject` com os dois |
| `skill_test_invalid` | `Essa perícia não existe.` · `Esse atributo não existe.` | nome fora do enum ([§3](#assunto-subject)) |
| `skill_test_invalid` | `A face só existe no teste de Tato.` · `Essa face do Tato não existe.` | `face` com outra perícia, ou valor fora de `touch`/`balance`/`preemption` |
| `skill_test_invalid` | `Esse modo de mostrar o teste não existe.` | `displayMode` desconhecido |
| `skill_test_invalid` | `Escolha ao menos um personagem.` | `characters` vazio |
| `skill_test_invalid` | `Um personagem foi escolhido duas vezes.` | `characterId` repetido |
| `skill_test_invalid` | `Escolha a CD do teste.` | nem o lote nem o personagem trazem `difficulty` (**o mesmo texto de `invalid_payload` para `{}`, com outro `code`**) |
| `skill_test_invalid` | `A CD precisa ficar entre 0 e 999.` | `difficulty.value` fora de 0–999 |
| `skill_test_invalid` | `Escolha entre 1 e 20 dados.` · `Esse dado não existe.` | `dice` (CD ou dano) vazio/acima de 20, ou lado fora de 4/6/8/10/12/20 |
| `skill_test_invalid` | `O dano precisa ser 0 ou mais.` | `failure.damage.value` negativo |
| `skill_test_invalid` | `O Morto entra só pela regra.` | `failure.statuses[].kind: "dead"` (**`skill_test_invalid`, não `status_effect_invalid`**) |
| `skill_test_invalid` | `Escolha a perícia ou o atributo.` | `decision: "replace"` sem `subject` |
| `skill_test_invalid` | `Essa decisão não existe.` | `decision` fora de `accept`/`deny`/`replace` |
| `status_effect_invalid` | frase em português do status | item de `failure.statuses` com `kind` desconhecido ou parâmetros inválidos — [`match-status-effects.md` §13](match-status-effects.md#13-catálogo-de-erros-desta-feature) |
| `status_effect_invalid` | `Quem segura não pode estar entre os que testam.` | `failure.statuses[]` com Preso `by: "character"` cujo `holderId` é um dos `characters` do lote ([§9](#9-o-que-a-falha-causa)) |
| `unknown_character` | `Esse personagem não está na partida.` | `characterId` que não é ficha da sessão; ou o personagem do teste já saiu da partida (rolar, decidir troca) |
| `skill_test_not_found` | `Esse teste não existe mais.` | teste ou lote que não está na partida: id desconhecido **ou lote já concluído** (sai da memória na conclusão) |
| `skill_test_state` | `Esse teste já foi rolado.` | `roll_skill_test` de um teste que não está `awaiting` (clique duplo, reenvio; também um NPC, que já nasceu `rolled`) |
| `skill_test_state` | `Esse teste já foi concluído.` | o lote foi concluído e ainda está na memória (na prática a conclusão o tira: espere `skill_test_not_found`) |
| `skill_test_state` | `Não há troca pedida nesse teste.` | `decide_skill_test_swap` num teste que não está em `swapRequested` (inclusive decidir duas vezes) |
| `game_error` | `Os testes não estão disponíveis nesta partida.` | servidor sem o caso de uso |
| `game_error` | `Não foi possível fazer isso com o teste.` | qualquer outra falha (o motivo vai para o log) |

**Validação em duas etapas:** o fio (`invalid_payload`) é conferido antes de olhar a sessão, e a
sessão confere o conteúdo (`skill_test_invalid`) **antes de mudar ou rolar qualquer coisa**: um pedido
recusado não gasta dado nenhum e não deixa lote.

## 15. Histórico

`GET /matches/{uuid}/history` ([`match-history.md`](match-history.md#testes-de-perícia-no-histórico--kind-skilltestbatch-e-turnsskilltestbatches))
traz os lotes, abertos e concluídos, na **mesma forma** de `batch` deste contrato (`MasterBatch` para o
mestre, `PlayerBatch` para o jogador), em `turns[].skillTestBatches` (pedido com turno aberto) ou em
`rounds[].events` com `kind: "skillTestBatch"` (pedido fora de turno). Diferenças para o WS: o
`autoFailedBy` do jogador sai **sempre `[]`**; e o histórico **lê o instante em que cada leitor passou a
ver** (`granted_at <= resolvedAt`, fase 2). A corrente tem o seu `chain` no histórico
([§16.12](#1612-histórico)).

## 16. A corrente — testes dentro da ação e da reação

**Fase 2** (spec §5 e §17). O jogador marca testes de perícia no painel de ação **junto** do movimento,
do ataque ou da interação e envia tudo numa ação só; ou envia **só testes** (um teste sozinho **é uma
ação**: entra na fila pela `actionSpeed` e gasta a barra de ação). A reação leva testes do mesmo jeito.
A lista ordenada dos passos e dos testes é a **corrente** (`chain`).

Pontos que o front não pode errar:

- **Os dados caem no envio.** O servidor rola todos os testes da corrente no instante do envio; o front
  nunca manda dado nem CD. O jogador **não manda CD**: quem dá a CD é o mestre.
- **Antes de a ação abrir só o mestre vê os testes.** Nem o dono: ele recebe a **declaração** (passos,
  ids e assuntos), nunca dado, total, margem nem "derruba" (spec §5.6). A corrente **acontece quando o
  mestre abre a ação** (`open_next_action`, `pull_action`) ou a reação (`open_reaction`), ou quando o turno
  fecha sem ter sido aberta; só aí a mesa a vê.
- **Campo ausente = o leitor não o vê** (a regra da fase 1 vale: [§1](#1-o-que-é-um-teste-para-o-front)).
- Um teste da corrente é um `skill_test` como os do lote (mesmos `subject`, `dice`, [§3](#3-valores-enums)),
  mas **sem lote**: `origin` na corrente é `action` ou `reaction`.

### 16.1 O envio

`enqueue_action` e `attach_reaction` ([`match-combat-ws.md`](match-combat-ws.md)) ganharam dois campos no
`ActionPayload`:

| Campo | Tipo | Notas |
|---|---|---|
| `tests` | `subject[]` | os testes, **na ordem do toque**; cada item é um `subject` ([§3](#assunto-subject)): `skill` **ou** `attribute`, `face` só com `Tact`. Ausente = nenhum |
| `chain` | passo[] | a ordem. Cada passo: `{ "kind": "move" \| "attack" \| "interact" \| "test", "test": <índice em tests> }` (`test` só no passo `test`). **Ausente = a ordem padrão**: movimento, testes na ordem enviada, ataque, interação |

Regras (todas recusam com `skill_test_invalid`, **antes de rolar ou mudar qualquer coisa**: dados e fila
intactos):

- até **10 testes manuais** entre a declaração e os acréscimos do mestre, sem contar rolagens automáticas (`Uma corrente aceita até 10 testes.`).
  Na reação, somam-se os testes manuais da reação padrão aos que o jogador envia.
  Se o total passar de dez, a recusa mantém a reação anterior, os dados, a fila e as barras.
- a `chain` traz **cada componente da ação uma vez** (só os que a ação tem) e **cada teste uma vez**, sem nada
  a mais (`A ordem da corrente não bate com a ação.`); um passo `test` sem índice, ou fora do alcance, é a
  mesma recusa;
- **na reação não há ordem**: mandar `chain` numa reação é recusado (`A reação não tem ordem: os testes
  vêm antes dela.`); a ordem é sempre os testes, depois o passo final `reaction`;
- assunto inválido: as frases da fase 1 ([§14](#14-catálogo-de-erros)).

**`skills[]` é legado.** O `skills[]` que o jogador mandava continua aceito como antes (a `Evasion` das
esquivas fechadas e o `edit_action` ainda o usam), mas **não faz parte da corrente**: use `tests`.

**Exemplo** (salto mortal com golpe de espada; ataque, movimento e Acrobacia, atacando depois do teste):

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "move": { "...": "..." },
    "attack": { "...": "..." },
    "tests": [ { "skill": "Acrobatics" } ],
    "chain": [ { "kind": "move" }, { "kind": "test", "test": 0 }, { "kind": "attack" } ]
  }
}
```

O ack para o dono (`action_enqueued`) e o da reação (`reaction_attached`) trazem `chain`
(**a declaração**, sem dados):

```json
{
  "type": "action_enqueued",
  "payload": {
    "actionId": "22222222-2222-4222-8222-222222222222",
    "chain": {
      "origin": "action",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "steps": [ { "kind": "move" }, { "kind": "test", "testId": "44444444-4444-4444-8444-444444444444" }, { "kind": "attack" } ],
      "tests": [ { "id": "44444444-4444-4444-8444-444444444444", "subject": { "skill": "Acrobatics" } } ],
      "happened": false
    }
  }
}
```

`chain` some sem corrente. `ownQueue[]` e `ownReactions[]` do `match_full_state` carregam a mesma
declaração **enquanto a corrente não aconteceu**; depois dela, a corrente vem em `chains` ([§16.8](#168-reconexão)).
**A declaração é a do envio, fixada na chegada**: o que o mestre muda, acrescenta, tira ou reordena antes de a
corrente acontecer **nunca aparece nela** (nem no ack, nem no `match_full_state`). Sem teste declarado pelo
jogador (a corrente é só do mestre), `chain` some. Se o mestre retirar o último
teste de um ataque ainda na fila, a reconexão do dono preserva o teste original,
inclusive `chargePoints`. Se o mestre substituir o último teste de uma reação ainda
fechada, o dono também recebe a declaração original.

### 16.2 `action_chain_updated`

**Direção:** servidor → cliente, **por destinatário**. É a **corrente inteira** da ação ou da reação
`actionId` como o destinatário a vê: **substitua** a de mesmo `actionId`.

```json
{
  "type": "action_chain_updated",
  "payload": {
    "actionId": "22222222-2222-4222-8222-222222222222",
    "turnId": "33333333-3333-4333-8333-333333333333",
    "chain": { }
  }
}
```

`turnId` só vem quando a ação/reação está no turno aberto. `chain` é o objeto `Chain`:

| Campo | Tipo | Notas |
|---|---|---|
| `origin` | string | `action` · `reaction` |
| `actorId` | uuid | o personagem que age |
| `steps[]` | lista | `{ kind, testId? }`; `kind` = `move` · `attack` · `interact` · `test` · `reaction` (o passo final da reação). `testId` só no `test`. Sempre lista |
| `tests[]` | lista | `MasterCheck` (mestre), `PlayerCheck` (jogador) ou `DeclaredTest` (declaração ao dono). Sempre lista |
| `feintChecks[]` | lista | **só o mestre**: os testes dos alvos contra a finta ([§16.6](#166-a-finta)); ausente sem finta |
| `happened` | bool | `false` = ainda não aconteceu (previsão do mestre ou declaração) |
| `effect` | objeto | **só o mestre**: `{ bonus, skipped, moveSkipped, interactSkipped }`, o que a corrente decidiu para a ação |

**Quem recebe o quê**

- **Mestre**: sempre, **desde o envio** (`action_chain_updated` depois do `action_queued`/ack) e a cada
  mudança. `tests[]` = `MasterCheck`: o `MasterTest` da [§5](#visão-do-mestre) (`subject`, `state`,
  `difficulty`, `outcome`, `passed`, `margin`…) mais `display`, `public`, `bonus` (a margem que chegou),
  `breaks` (derruba a corrente), `breaksOverride` (a marca do mestre, ausente = automática) e
  `noDifficulty` (sem CD; **omitido quando `false`**, nos dois cortes — `MasterCheck` e `PlayerCheck`). Antes
  de acontecer é a **previsão**.
- **Dono, antes de a corrente acontecer**: só a declaração no ack ou, se a ação ou
  reação voltar por desfazer um status, em [`action_restored.chain` ou
  `reaction_restored.chain`](match-status-effects.md#action_restored). O mestre recebe
  a prévia em `action_chain_updated` também na restauração. Se só sobrou a
  declaração do dono porque o mestre removeu todos os testes, essa prévia
  fica ausente, como em `match_full_state.chains`.
- **Jogador, depois de acontecer**: recebe se **lê algum teste** da corrente **ou percebe o ator**. Os
  `steps` vão a quem percebe o ator ou lê algum teste; `tests[]` só tem os testes de que ele é leitor
  ([§7](#7-quem-vê-o-teste-e-a-marca-público): a regra do "Público" e da visão do personagem), cada um cortado por
  `ViewFor` e pelo `display` do teste. **`steps` só leva os passos `test` dos testes que ele lê**: o passo de
  um teste que ele não lê (secreto, só do dono, fora da visão) **não vem** — o jogador nem sabe que houve
  aquele teste (spec §4.3). **Quem percebe o ator mas não lê nenhum teste recebe `steps` só com as partes da
  ação (`move`/`attack`/`interact`/`reaction`) e `tests: []`**. A mesma regra vale no `match_full_state`
  (`chains`) e no histórico.
- `PlayerCheck` = o teste do jogador da [§5](#visão-do-jogador) mais `display` e `noDifficulty`; um teste
  `skipped` chega só como esqueleto (`state: "skipped"`, sem total nem dados).
- **`bonus`, `breaks`, `difficulty` e `margin` seguem a [regra da CD oculta](#a-cd-oculta-na-corrente)** (dono,
  2026-12-23). Ficam ausentes também em `secret` (o teste nem chega), na troca pedida e no teste que não rolou.
  Ausente = não sei; um `0` ou `false` explícito é verdade.
- **Teste secreto** (`display: "secret"`): nenhum jogador o recebe (como na fase 1).

#### A CD oculta na corrente

A regra vale para qualquer CD que o jogador não possa ver. Isso inclui os modos
`hidden` e `secret`, testes fora da sua lista de leitura e a oposição do Preso
(por coisa ou por personagem) sem permissão de leitura. O corte vale para
**todo jogador**, inclusive o dono do personagem, no `action_chain_updated`,
no `match_full_state` e no histórico. O mestre recebe tudo.

| Como foi o teste de CD oculta | O que o leitor recebe |
|---|---|
| **Passou** | Tudo: `difficulty`, `margin`, `breaks` e o `bonus` do teste seguinte. Deduzir a CD depois de superá-la é legítimo |
| **Falhou por menos de 10** | `total`, `dice` e `passed` do próprio teste, sem `difficulty`, `margin` nem `breaks`. A falta que segue adiante também some (abaixo) |
| **Falhou por 10 ou mais** | O mesmo, com `breaks: true`. A corrente quebrou e não há conta a esconder |

Enquanto a falta oculta segue adiante, **cada teste que a leva** vem sem `total`, `margin`, `bonus`, `breaks` e
sem o cálculo da Carga (`chargeShortfall`, `chargeBonus`, `strikeSpeed`). Se ela chega ao golpe ou à reação,
somem os totais deles em [`resolution_updated`](match-combat-ws.md#total-que-levou-uma-penalidade-oculta) e no
histórico. **Os dados, os sinais de crítico, `passed` e o dano final sempre ficam.** Sem o total, não dá para
refazer a conta, salvo pelo efeito visível que o total causa (o dano de uma Carga, a intensidade que um
tratamento descontou). O front não mostra penalidade nenhuma nesse caso.

A margem de um teste que recebeu a falta já a carrega, então a cadeia continua escondida mesmo se esse teste
passar ou se o leitor vir a CD dele. Ela só termina quando:

- um teste sem CD a recebe (o próprio teste ainda vem sem `total`);
- a corrente quebra (o teste que quebrou recebeu a falta, então vem sem `total`, só com `breaks: true`);
- a Carga passa (ela não manda falta ao golpe).

Ela **passa por cima** de uma tentativa de sair que ficou sem disputa (`hold.unavailable` do mestre).
O modo `hidden` de um [pedido do mestre](#visão-do-jogador) não muda: ali não há corrente, nada
permite deduzir a CD, e ela segue escondida mesmo para quem passou.

**`effect` e o movimento pulado.** Só o mestre recebe `effect`. Quando a corrente pulou o movimento **na
abertura**, o `turn_opened` e o `openTurn` do `match_full_state` **do jogador** (o dono incluído) **vêm sem
`move`**; o do **mestre** mantém `move`, e ele lê `effect.moveSkipped` (e `interactSkipped`, `skipped` para o
ataque/reação). **O servidor não manda `piece_moved`** nesse caso e a peça fica onde está. Vale o que a
corrente decidiu **na abertura**: se depois o mestre desliga a queda ou reordena e o movimento deixa de ser
pulado, o jogador continua sem `move` — a peça não andou e nada a move sozinho (spec §17.3d): o mestre a
arrasta.

**A forma "sumida" (gone).** Quando o mestre mexe e o jogador **deixa de ter o que ler** (tirou o último
teste que ele lia, escondeu-o, ou a corrente saiu da sessão), quem **lia algum teste da corrente antes
da mudança** recebe o **mesmo** `action_chain_updated`, agora com os testes que ainda pode ler, e com
`tests: []` quando não sobra nenhum — e com `steps: []` também se a corrente saiu da sessão ou ele não
percebe o ator. **Substitua e esvazie**: o front não deve manter o teste que sumiu. Os destinatários são
todo jogador que tinha uma linha de leitor em **qualquer** teste da corrente antes da mudança (inclusive o
teste tirado) mais os que a recebem agora.

### 16.3 Quando a corrente acontece

Ao abrir a ação (ou a reação) o servidor **faz a corrente acontecer**: percorre os passos em ordem, passa a
margem de teste em teste, e **para** onde a corrente cai.

- **A margem passa**: a sobra de um teste vira bônus no seguinte; a falta, penalidade (spec §5.2). O
  movimento e a interação **sem teste** não dão nem recebem margem; o **ataque** usa a que recebe e não
  passa nada (errar o golpe não derruba); na reação a margem vai para a **esquiva** (nas esquivas e fugas)
  ou o **Repelir**, não para a defesa padrão nem para o movimento da fuga.
- **Teste sem CD** (`noDifficulty`): mostra só o total, não passa margem e não derruba.
- **Patamar do 10**: faltar 10 ou mais **derruba** a corrente (`breaks: true`, sozinho no modo automático).
  O que vem depois **não acontece**: testes ficam `skipped`, e `effect.skipped`/`moveSkipped`/`interactSkipped`
  dizem o que a ação perdeu. A ação conta como usada. Só a queda que compromete o corpo abre a Guarda.
  Caído e dano continuam a cargo do mestre. **Na reação**, cair é falhar a reação: o golpe **pega** sem esquiva nem
  repelir. Se disponível, a Defesa do corpo continua passiva na queda mental, salvo se a
  Guarda estiver aberta ou outra condição pedir dados.
  A queda de uma fuga também respeita o bloqueio da Defesa por Paralisado.
- **A marca `breaks`** é do mestre: `breaksOverride` `true`/`false` liga/desliga (`edit_chain_test.breaks`
  `yes`/`no`; `auto` volta ao automático). O servidor considera a marca e a natureza do teste. Uma troca de perícia
  pode fechar a Guarda sem recuperar o golpe. Uma Guarda anterior ou sustentada por outra
  corrente é preservada. Quem anuncia é o `status_effects_updated` de sempre.
- Os testes que **o mestre acrescenta** têm `producer: "system"`; o de PJ no envio é `player`.
- **Teste na reação sentada.** Se o mestre acrescentou testes à reação padrão sentada e o alvo depois declara a
  reação dele, os testes do mestre **seguem para a reação declarada** (mesmos dados, depois dos testes do
  jogador e antes do passo `reaction`). O mestre recebe o `action_chain_updated` da reação nova e o da sentada
  **vazio** (quem lia algum teste dela recebe a forma "sumida"). A declaração do dono não muda.
  Se a reação já estava aberta, os testes novos acontecem na substituição,
  inclusive se a padrão ainda não tinha corrente. Os efeitos já aplicados ficam como estão.

Os testes da corrente **não gastam barra por si**: a barra de ação é a da ação (um teste sozinho gasta a de
ação). **Acrescentar um teste no turno aberto não muda a barra já cobrada na abertura**; na fila, tirar ou
mudar testes acompanha a conta.

### 16.4 Os quatro comandos do mestre

Todos **só o mestre** (`forbidden`: `Só o mestre mexe na corrente.`, checado **antes** de ler o payload).
`edit_chain_test` e `remove_chain_test` valem a qualquer momento (fila ou turno aberto);
`add_chain_test` e `reorder_chain` **só no turno aberto** (§5.5: "depois de abrir"). Cada um valida tudo
antes de mudar ou rolar; o resultado vem nas mensagens da [§16.9](#169-a-ordem-das-mensagens), não num ack.

| Mensagem | Payload | O que faz |
|---|---|---|
| `edit_chain_test` | `{ testId, subject?, difficulty?, bias?, modifier?, displayMode?, public?, breaks? }` | o que vier muda, o que faltar fica. `difficulty` = `{ value }` ou `{ dice }` (nunca os dois; CD de dados rola **uma vez**); dar CD limpa o "sem CD". `displayMode` = `afterRoll` · `hidden` · `secret` (**não existe `explicit`**: ninguém vê nada antes de a ação abrir). `breaks` = `auto` · `yes` · `no`. Trocar `subject`/viés **não re-rola** os dados que já caíram |
| `remove_chain_test` | `{ testId }` | tira o teste e a ação segue. Se era o **único** teste de uma ação **só de teste na fila**, a ação é **negada** (§16.5) |
| `add_chain_test` | `{ actionId, subject, position, difficulty?, bias?, modifier?, displayMode?, public? }` | acrescenta um teste na posição `position` (índice do passo) de uma ação **ou reação do turno aberto**. **O sistema rola na hora** (`producer: "system"`); o mesmo `subject` tirado antes desta ação volta com os dados que já tinha. Numa ação/reação sem corrente, ela nasce com a ordem padrão. Passo da reação: antes do passo `reaction` |
| `reorder_chain` | `{ actionId, order: [{ kind, testId? }] }` | a ordem nova. **Ação**: todos os passos atuais, uma vez cada. **Reação**: só os testes (o passo `reaction` não vai; mandá-lo é recusado) |

Detalhes que valem para os quatro:

- Tirar o **último** teste de uma corrente a descarta (e tira a Guarda aberta que ela pôs). O mestre recebe a
  corrente vazia; os jogadores que a liam, a forma "sumida" ([§16.2](#162-action_chain_updated)).
- Editar o teste contra a **finta** só aceita `subject`, `bias` e `modifier`; o teste da finta **não
  pode ser removido**.
- **A economia não se refaz**: uma edição no turno aberto muda o desfecho, nunca as barras já cobradas.
- O servidor [define os leitores](#7-quem-vê-o-teste-e-a-marca-público) **uma vez por teste**,
  quando a corrente acontece. Se o mestre acrescenta um teste depois, a lista dele é definida
  na inclusão. Mudar `public` ou `displayMode` depois não altera a lista de leitores.
- `Vision` e `Hearing` são privados **por padrão na criação**. Se o mestre muda só o
  `subject` de um teste público para uma dessas perícias, `public` continua `true`.
  Quem já lia o teste vê a nova perícia. Quem passou a enxergar o personagem depois
  da fixação dos leitores fica de fora.

### 16.5 Negar

**`remove_chain_test` do único teste de uma ação só de teste que ainda está na fila = negar.** A ação sai da
fila, **a barra não volta** (o "negado é negado", spec §17.5; diferente do cancelar, não põe a desvantagem de
"cancelou" no jogador) e vai a `cancelled_actions` com `denied: true`. O mestre e o dono recebem:

```json
{ "type": "action_cancelled", "payload": { "actionId": "22222222-2222-4222-8222-222222222222", "denied": true } }
```

`denied` nunca vem junto de `byStatus` e é omitido no `cancel_action` comum. Em seguida vem o `bars_updated`
público. Com o **turno aberto** a ação não é negada: o teste sai e a ação segue. No histórico:
[`match-history.md`](match-history.md) (`denied`).

### 16.6 A finta

Em round disputado, envie a imitação com `feint: { "skillName": "Feint" }` na
ação. Se o jogador marcar a perícia Finta para fingir o golpe, use esse único
campo. Não acrescente outro teste a `tests`. Uma rolagem avulsa continua sendo
um teste avulso. **O front deve impedir marcar Finta com mais de um alvo
selecionado.** Exija exatamente um personagem, inclusive no movimento falso.
Veja [o envio completo](match-combat-ws.md#finta).

O teste de Finta é a velocidade. Na abertura, o alvo enfrenta esse total com
Visão passiva. O mestre encontra o teste em `feintChecks` e pode editar
`subject`, `bias` e `modifier`. O empate já dá a leitura. Quando a Visão falha
automaticamente, o alvo é enganado e a próxima ação recebe zero de diferença.

O alvo que vê o autor e passa na abertura vê a marca em `turn_opened`.
Se passar depois de uma edição, recebe `feint_perceived` se viu o autor
na abertura, mesmo que ele tenha ficado Escondido depois. Quem recebeu
`actorHidden` continua sem o aviso se passar a ver o autor. A Guarda
em `feint_guards_updated` acompanha a visão atual e só identifica o par.

Se o alvo perceber a imitação de movimento por edição, as
[barras](match-combat-ws.md#bars_updated) passam a mostrar a cobrança real, só na
ação. Essa atualização independe de `feint_perceived` e preserva o sigilo do
turno que abriu com `actorHidden`.

O acesso adquirido permanece até o fim. A diferença e a oportunidade de
contra-atacar seguem o resultado atual. Um alvo enganado vê o movimento ou
o golpe imitado. Na liquidação, todos os que veem a ação descobrem o blefe.

```json
{
  "type": "feint_perceived",
  "payload": {
    "turnId": "33333333-3333-4333-8333-333333333333",
    "actionId": "22222222-2222-4222-8222-222222222222",
    "targetId": "55555555-5555-4555-8555-555555555555",
    "feint": { "skillName": "Feint" },
    "test": { "id": "...", "subject": { "skill": "Vision" }, "state": "rolled", "display": "secret", "total": 14, "difficulty": 12, "passed": true, "margin": 2 }
  }
}
```

`test` é o [teste do jogador](#162-action_chain_updated). O aviso é exclusivo
do dono que percebeu a finta. O teste pode conservar `display: "secret"` na
declaração. Esse aviso usa o corte de `afterRoll`, que inclui a CD em
`test.difficulty`. A CD é o total da Finta. O mestre acompanha a leitura em
`action_chain_updated`, inclusive se uma edição alterar a CD. Na reconexão
o jogador recupera a marca pela ação em `match_full_state`.

A diferença para a sequência é **Finta menos Visão**. O sinal é o inverso
da margem da Visão. Com Finta 30 e Visão 24, a próxima ação recebe +6.
Com Visão 42, recebe −12. Se o blefe incluía um ataque, o segundo caso permite
contra-atacar, sujeito ao alcance e às restrições da ficha. Para decidir o
que oferecer, use [as opções do servidor](match-combat-ws.md#reaction_options_updated).

### 16.7 O card "configurando a reação"

Presença de UI, **não é estado de jogo**: mora na sala, **não é gravado** e **não segura o `close_turn`**.

- `configuring_reaction` (cliente → servidor): `{ actorId, reactToId?, configuring }`.
  Use a referência da opção para cada golpe. Omitir `reactToId` seleciona a ação original.
  Quem pode ligar: **o dono de um alvo da ação ou de um contra-ataque aberto** (o mestre, pelo NPC). Outro, ou
  sem turno aberto, recebe `game_error` (`Só quem é alvo da ação aberta pode reagir a ela.` — a frase de
  `ErrReactorNotTargeted`); `invalid_payload` (`Não entendi o pedido do card de reação.`) se o `actorId`
  faltar. Repetir `true` não reenvia; `false` de quem não tem card não manda nada.
- `reaction_configuring` (servidor → **só o mestre**): `{ turnId, actorId, reactToId, configuring }`. O card **some** se o
  jogador manda `false`, se **desconecta**, se **envia a reação** (a reação enviada chega pelo
  `reaction_attached`/`reaction_opened` de sempre) e quando o turno fecha.

### 16.8 Reconexão

`match_full_state` ganha:

| Campo | Para quem | Notas |
|---|---|---|
| `chains` | todos | **sempre lista**. Cada item é um `action_chain_updated` (`actionId`, `turnId?`, `chain`) **projetado para quem conecta**: o mestre, todas (fila e turno); o jogador, **só as que já aconteceram** e cujo ator ele percebe ou cujo teste lê (a mesma forma, com `tests: []` quando só percebe). Ao receber, **substitua** as correntes que o front tinha |
| `configuringReactions` | **só o mestre** | lista `{ turnId, actorId, reactToId }` dos cards ligados **do turno atual**; ausente para o jogador |

O alvo que já tinha visto a finta a recebe pela projeção da ação (`feint`) — mesmo que uma edição do mestre
tenha feito o teste dele falhar depois (quem viu, viu).

### 16.9 A ordem das mensagens

O `action_chain_updated` é anunciado pelo **mesmo caminho** em tudo o que faz uma corrente acontecer ou
mudar; o mestre sempre antes dos jogadores. A posição relativa ao resto:

| Comando | Ordem |
|---|---|
| `enqueue_action` | `action_enqueued` (ao dono, com a declaração) · `action_queued` (mestre) · `action_chain_updated` (mestre) |
| `attach_reaction` | `reaction_attached` (dono e mestre) · `action_chain_updated` (prévia ao mestre ou, se a reação já estava aberta, resultado ao mestre e aos leitores antes de uma edição posterior) |
| `open_next_action` / `pull_action` | `piece_moved` (se a corrente não pulou o movimento) · `turn_opened` · `action_chain_updated` · `status_effects_updated` (a Guarda aberta) · `resolution_updated` |
| `open_reaction` | `reaction_opened` · `action_chain_updated` · (status) · `resolution_updated` |
| `edit_action` | `action_edited` · `action_chain_updated` · (status) · resolução |
| `close_turn` / abertura que fecha | o `action_chain_updated` de quem aconteceu no fechamento · (status) · `turn_closed` |
| `edit_chain_test` e os outros três | `action_chain_updated` (mestre, depois os jogadores) · (status da Guarda) · `resolution_updated` no turno aberto, ou `action_queued` re-descrevendo a ação na fila |
| `remove_chain_test` que nega | `action_cancelled` (`denied: true`) · `bars_updated` · (a forma "sumida" a quem a lia) |
| um teste rolado ou o tempo real que muda uma corrente já acontecida | as mensagens do lote ou da cobrança · `action_chain_updated` · (status da Guarda) |
| status aplicado/removido que muda uma corrente já acontecida | o fluxo de status de sempre, e o `action_chain_updated` de quem teve o total ou a marca mexidos |

O último `action_chain_updated` de uma corrente é sempre a leitura mais nova. Quando dois comandos se
cruzam, a mesma leitura pode chegar duas vezes seguidas; cada mensagem substitui a anterior inteira.

O `feint_perceived` sai logo depois das mensagens da corrente que o causaram. A gravação, quando há
(fora de turno), termina **antes** de qualquer mensagem sair.

### 16.10 Quando é gravado

Os testes da corrente **moram na sessão**; vão ao banco **com o fechamento do turno**, na transação dele
(`PersistTurnClose`), junto com a ação e as reações **daquele turno**. A fila **nunca é gravada**: **um
reinício perde as correntes das ações ainda na fila** (e o turno aberto inteiro), como já perde a fila — é a
regra da casa. Ação cancelada ou negada não grava os testes (vai só a `cancelled_actions`). **Não** são
gravados: `happened`, a Guarda que a corrente pôs e a marca "já caiu" — depois de um reinício uma corrente
gravada volta sem eles (mas o turno que a tem já fechou).

### 16.11 Erros

Chegam em `error` como os da [§14](#14-catálogo-de-erros). Os que a corrente acrescenta:

| `code` | `message` | Quando |
|---|---|---|
| `forbidden` | `Só o mestre mexe na corrente.` | os quatro comandos do mestre, por jogador |
| `invalid_payload` | `Não entendi a edição do teste da corrente.` · `Não entendi o pedido para tirar o teste da corrente.` · `Não entendi o pedido para acrescentar o teste à corrente.` · `Não entendi o pedido para reordenar a corrente.` | payload malformado, ou `testId` ausente/nulo |
| `invalid_payload` | `Um passo de teste precisa dizer qual é o teste.` · `Esse passo da corrente não existe.` | `reorder_chain` com passo `test` sem `testId`, ou `kind` desconhecido |
| `skill_test_invalid` | `Uma corrente aceita até 10 testes.` | `tests` com mais de 10, ou `add_chain_test` na 11ª |
| `skill_test_invalid` | `A ordem da corrente não bate com a ação.` | `chain`/`order` que não usa cada componente e cada teste uma vez; posição inválida no `add_chain_test` |
| `skill_test_invalid` | `A reação não tem ordem: os testes vêm antes dela.` | `chain` num `attach_reaction` |
| `skill_test_invalid` | `A corrente de testes não está certa.` | a base das recusas da corrente |
| `skill_test_invalid` | `O teste da corrente não mostra a CD antes da rolagem.` | `edit_chain_test`/`add_chain_test` com `displayMode: "explicit"` |
| `skill_test_invalid` | `Esse modo de mostrar o teste não existe.` · `Essa marca de queda não existe.` | `displayMode` ou `breaks` desconhecido |
| `skill_test_invalid` | `Só dá para acrescentar ou reordenar depois de abrir a ação.` | `add_chain_test`/`reorder_chain` com a ação ainda na **fila** (`ErrChainNotOpen`). **Atenção:** é `skill_test_invalid`, não `skill_test_state` |
| `skill_test_not_found` | `Esse teste não existe mais.` | `testId` que não está em corrente alguma (`ErrChainTestNotFound`) |
| `skill_test_not_found` | `Essa ação não está no turno aberto.` | `add_chain_test`/`reorder_chain` com `actionId` que não está no turno aberto (`ErrActionNotOnTurn`) |
| `skill_test_invalid` | (a frase da recusa) | editar a finta além de `subject`/`bias`/`modifier`; **tirar** o teste da finta é `skill_test_not_found` |
| `game_error` | `Só quem é alvo da ação aberta pode reagir a ela.` | `configuring_reaction` de quem não é alvo da ação aberta |
| `invalid_payload` | `Não entendi o pedido do card de reação.` | `configuring_reaction` sem `actorId` |
| `match_not_started` | `A partida ainda não começou.` | `configuring_reaction` antes de a partida começar |
| `game_error` | `Os testes não estão disponíveis nesta partida.` | servidor sem o caso de uso |

O resto (`match_not_started`, `match_already_ended`, `unknown_character`, os da CD) é o da [§14](#14-catálogo-de-erros).

### 16.12 Histórico

`GET /matches/{uuid}/history` traz a corrente em `chain` de cada ação e reação; ver
[`match-history.md`](match-history.md). O jogador lê o que a regra de `granted_at` deixa (o passado só com
revelação); o **mestre** recebe os testes **sem `effect`**, porque o `effect` não é gravado.

## Mudanças da fase 3, PR 2

Resumo para o front (2026-12-19). Três coisas: **a corrente contra um status** (tratar e sair do Preso),
**os testes automáticos** (`automatic_tests`) e o que muda no lote (a soma ao reaplicar e o Atordoado
pelo dano). O resto da fase 3, PR 2 (a cobrança por round, o relógio) está em
[`match-status-effects.md`](match-status-effects.md#mudanças-da-fase-3-pr-2) e
[`match-clock.md`](match-clock.md#mudanças-da-fase-3-pr-2).

### A corrente contra um status (`against`)

Um teste da corrente pode dizer **contra qual efeito de status** ele é: `against: <id do efeito>`.

| Onde | Como |
|---|---|
| `enqueue_action` / `attach_reaction` | cada item de `tests` aceita `against` ao lado do assunto: `{ "skill": "Legerity", "against": "<effectId>" }` |
| `add_chain_test` | campo `against` no payload |
| `edit_chain_test` | **não** muda o `against` (tire o teste e acrescente outro) |

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "tests": [ { "skill": "Force", "against": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" } ]
  }
}
```

O efeito pode ser de **qualquer personagem da sessão** (um aliado trata o outro). O assunto é livre: o
mestre lê se a perícia combina com a narração (primeiros socorros com Ligeireza, Precisão ou Forçar;
rolar no chão com Acrobacia…).

| Contra | O que o teste faz | CD |
|---|---|---|
| Sangrando, Queimando, Envenenado (**tratar**) | o total **sai da `intensity`**; zerou, o efeito sai (com o último desconto: `reserve` 5–9 → −1 de Vida) | **sem CD** (`noDifficulty: true`): não passa margem e não derruba |
| Preso **por personagem** ([sair de um agarrão](#sair-de-um-agarrão)) | só sai com `total > CD` | novo total de Agarrar de quem segura, apenas em ação |
| Preso **por coisa** (**sair**) | passou (`total >= CD`) → o Preso sai | A CD **guardada no efeito quando a corrente acontece** segue o modo `difficultyDisplayMode` para quem via o efeito nesse instante. CD não definida nesse instante = teste **sem CD**, e o Preso fica. Passa margem e derruba como todo teste com CD |

O **Preso por coisa** e o teste para sair têm leitores próprios. Para ver a CD na
corrente, o jogador precisa ler o teste, estar na lista do efeito e enxergar a
ficha presa quando a tentativa acontece. Isso vale inclusive se um aliado fizer o teste.
Para esses leitores, `explicit` e `afterRoll` mostram a CD no teste resolvido.
Para os outros leitores do teste, e no modo `hidden`, vale a [regra da CD oculta](#a-cd-oculta-na-corrente).
Uma remoção ou mudança de visibilidade posterior preserva essa leitura.

Quando o mestre acrescenta o teste a uma reação já aberta e suspensa, a
tentativa de sair do Preso espera a **retomada**. Nesse momento, a sala relê
a CD no efeito.

- Se a corrente já aconteceu, a sala define os leitores do teste na inclusão
  e os da CD na retomada. Envia `action_chain_updated` na retomada se há uma
  CD em `explicit` ou `afterRoll` para mostrar ou se a releitura mudou o valor,
  o modo de exibição ou a presença da CD. Assim, mesmo sem mudança na Guarda,
  o jogador recebe o resultado atualizado se o mestre retirou a CD ou a tornou oculta.
- Se a corrente nasceu durante a suspensão, a sala define as duas listas na
  retomada e envia o `action_chain_updated` de abertura da corrente.

A reconexão e o histórico preservam essa leitura.

Por exemplo, se Forçar público dá 16 contra CD 20 visível só ao dono do Preso,
um terceiro que lê o teste recebe `against`, `dice`, `total: 16` e `passed: false`.
Ficam de fora `difficulty`, `margin`, `breaks` e os totais que permitiriam calcular
a falta de 4. Se o total for 20, o teste passa e a CD pode ser deduzida.

- **Quando pesa:** **uma vez**, quando a corrente acontece (o mestre abre a ação ou a reação, ou o turno
  fecha sem ela ter sido aberta). Mudar a corrente depois (editar, tirar, desligar a queda) **não desfaz**:
  o mestre edita o status. Um teste `skipped` (veio depois da queda) não pesa.
- **Rolar no chão** (Acrobacia contra um Queimando) não põe o Caído: o mestre põe.
- **Mensagens:** as de sempre — `status_effects_updated` (a intensidade nova, ou a lista sem o efeito),
  `character_hp_changed` se o último desconto tirou Vida. O evento do histórico (`edited` ou `removed`)
  leva o `actionId` da ação ou da reação dona do teste.
- **Gravação do tratamento.** A remoção e o último desconto pertencem ao turno
  em que a corrente acontece. Se a reação acontece só no fechamento e o
  último desconto mata o aliado, [o histórico](match-history.md) registra
  o cancelamento no round desse turno, mesmo que a fila esvazie e o round acabe.
  Se o mestre abre a ação ao
  [fechar o turno anterior](match-combat-ws.md#reinício-recarga-queda),
  o tratamento aparece na hora e fica para o fechamento do novo turno.
- **Na volta:** o teste projetado leva **`against`** (o id do efeito) a **todo leitor dele** — no
  `MasterCheck`, no `PlayerCheck`, na declaração ao dono (`DeclaredTest`), no `match_full_state.chains` e no
  histórico. Ausente = o teste não é contra efeito nenhum. O front mostra o efeito se o tem na lista do
  personagem; se não o tem, mostra "contra um efeito" e nunca o deduz.

**Recusas** (todas antes de rolar ou mudar qualquer coisa, como as da corrente). **Precedência:**
`Esse efeito não existe.` (não existe, ou o remetente não o vê) é checada **antes** de qualquer frase que
dependa do tipo do efeito; uma resposta pelo tipo revelaria um efeito invisível.

| `code` | `message` | Quando |
|---|---|---|
| `skill_test_invalid` | `Esse efeito não existe.` | o efeito não está na sessão; ou o jogador que envia **não o vê** agora (lista e visão, como no `status_effects_updated`) — a mesma frase, para não dizer que ele existe |
| `skill_test_invalid` | `Soltar exige uma ação própria, sem teste.` | quem segura tentou disputar contra si mesmo |
| `skill_test_invalid` | `Cada tentativa de sair do agarrão custa uma ação.` | segunda tentativa na mesma ação ou inclusão em movimento aberto que só pagou barra de movimento |
| `skill_test_invalid` | `Sair do agarrão exige uma ação.` | tentativa de sair de um Preso por personagem em reação |
| `skill_test_invalid` | `O empate só permite outra tentativa no próximo round.` | nova tentativa contra o mesmo vínculo no round **disputado** em que houve empate |
| `skill_test_invalid` | `Esse teste não age sobre esse efeito.` | contra qualquer outro tipo (o Congelando inclusive) |
| `skill_test_invalid` | `Esse teste não tem CD: ele trata o efeito.` | `edit_chain_test` / `add_chain_test` com `difficulty` num teste de **tratar** (contra Sangrando, Queimando, Envenenado): a CD não existe |
| `skill_test_invalid` | `A CD de sair do Preso vem do efeito.` | `edit_chain_test` / `add_chain_test` com `difficulty` ou `displayMode` num teste de **sair** do Preso. A coisa fornece a CD e o modo. No agarrão, a disputa determina a CD |
| `invalid_payload` | a frase do envio de sempre | `against` que não é uuid |

### O status da falha de um teste soma

No lote (`failure.statuses`), um Sangrando, Queimando, Envenenado ou Atordoado que o personagem **já tem**
não é mais pulado: **soma** no existente (a regra de
[`match-status-effects.md`](match-status-effects.md#reaplicar-soma)). O id do efeito somado entra em
`consequence.applied` (e não em `skipped`). Os outros tipos que ele já tem continuam pulados.

### O Atordoado pelo dano

Quando um dano chega à Vida, o alvo rola **Tenacidade** contra o **dano final** (CD = o dano final). Falhou
(`total < dano final`) → **Atordoado** com `points` = dano final − total, somando no Atordoado que ele já tem.
Vale em dois lugares; **não** vale para a perda por round.

| Origem | Quando rola | Onde o mestre o vê antes | Quando pesa |
|---|---|---|---|
| o golpe (`cause: "hit"`) | uma vez por (turno, alvo), na **primeira** resolução em que o alvo tem dano final > 0; depois só se **relê** contra o dano final novo (os dados não caem de novo) | `resolution_updated.targets[].stun` ([`match-combat-ws.md`](match-combat-ws.md#mudanças-da-fase-3-pr-2)) | no fechamento do turno, depois do dano; quem morreu no golpe não fica Atordoado |
| a falha de um teste com dano (`cause: "skillTest"`) | logo depois do dano da falha | — (cai na hora) | na hora, depois do dano |

O teste chega como teste automático (abaixo). Dano final 0 = sem teste.

### `automatic_tests`

**Direção:** servidor → cliente. **Destino:** por leitor, em **pista direta**: o **mestre** sempre, com
todos; cada jogador **conectado** só com os testes de que é leitor. Quem não lê nenhum teste daquela leva
não recebe nada. Uma mensagem por **leva**: uma cobrança (um round de status, um salto, um segundo de tempo
real), um fechamento de turno (o atordoamento do golpe) ou uma falha de teste.

Um teste automático é rolado **pelo sistema** (`producer: "system"`, `state: "rolled"`), na hora, uma vez.
**Não existe comando** sobre ele: o mestre não edita, não tira, não rola de novo.

| Teste | Assunto | Contra (`against`) | CD |
|---|---|---|---|
| Subida da [barra de frio](match-status-effects.md#barra-de-frio) antes do degrau 5 | Na ordem, `skill` Tenacity, Energy, `attribute` Resilience, `skill` WillPower e Vitality | o `freezing` | valor atualizado da barra. A falha avança um degrau. |
| Cura de quem sangra desacordado | `{ "skill": "Heal" }` | o Sangrando | sem CD: o total sai da `intensity` |
| recuperação do Atordoado, do Paralisado | `{ "skill": "Tenacity" }` | o efeito | sem CD: o total sai dos `points` |
| recuperação do Atônito | `{ "attribute": "Resilience" }` | o efeito | sem CD |
| recuperação do sentido e do Debilitado (`exit: "recovery"`) | o `recoveryTest` do efeito | o efeito | sem CD |
| atordoamento pelo dano | `{ "skill": "Tenacity" }` | o Atordoado que ele criou ou somou; **ausente** quando passou | o dano final |

**Visão do mestre:**

```json
{
  "type": "automatic_tests",
  "payload": {
    "tests": [
      {
        "id": "77777777-7777-4777-8777-777777777777",
        "characterId": "11111111-1111-4111-8111-111111111111",
        "subject": { "skill": "Tenacity" },
        "state": "rolled",
        "producer": "system",
        "difficulty": { "value": 20 },
        "bias": 0,
        "modifier": 0,
        "outcome": {
          "skillValue": 4, "dice": [3, 5], "rolled": [3, 5], "diceTotal": 8,
          "bias": 0, "modifier": 0, "passive": false, "total": 12,
          "critical": false, "criticalFailure": false, "autoFailed": false
        },
        "passed": false,
        "margin": -8,
        "resolvedAt": "2026-12-19T15:00:41.654321Z",
        "display": "afterRoll",
        "origin": "automatic",
        "cause": "hit",
        "turnId": "33333333-3333-4333-8333-333333333333",
        "against": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
      }
    ]
  }
}
```

Card: "Tenacidade 12 contra 20 · Atordoado: 8".

**Visão do jogador** (uma recuperação, que zerou os pontos no round disputado):

```json
{
  "type": "automatic_tests",
  "payload": {
    "tests": [
      {
        "id": "88888888-8888-4888-8888-888888888888",
        "characterId": "11111111-1111-4111-8111-111111111111",
        "subject": { "skill": "Tenacity" },
        "state": "rolled",
        "producer": "system",
        "total": 14,
        "dice": [6, 8],
        "display": "afterRoll",
        "noDifficulty": true,
        "origin": "automatic",
        "cause": "round",
        "against": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
        "leftover": 5
      }
    ]
  }
}
```

Cada item é o teste como o leitor o lê — o **`MasterTest`** ([§5](#visão-do-mestre)) para o mestre, o
**`PlayerTest`** ([§5](#visão-do-jogador)) para o jogador, cortado pelo mesmo `ViewFor` — mais:

| Campo | Notas |
|---|---|
| `display` | sempre `afterRoll` |
| `noDifficulty` | `true` num teste sem CD (Cura e recuperações); omitido quando `false`. Sem CD não há `passed` nem `margin`; no mestre, `difficulty` vem `{ "value": 0 }` e não vale |
| `origin` | sempre `"automatic"` |
| `cause` | `round` · `clock` · `realTime` (a cobrança: round disputado, salto do relógio, tempo real) · `hit` (o golpe) · `skillTest` (a falha de um teste) |
| `against` | o efeito que pediu o teste ([tabela acima](#automatic_tests)) |
| `turnId` | só com `cause: "hit"`: o turno que fechou |
| `batchId` | só com `cause: "skillTest"`: o lote do teste que falhou |
| `leftover` | a **sobra**: quanto o teste que zerou os `points` passou deles. Só quando ela **vale** (cobrança do round disputado, `cause: "round"`); no salto e no tempo real ela se perde e o campo não vem. Vai a todo leitor do teste (quem lê o teste vê o status e os pontos dele). Vira bônus na velocidade do próximo ato que cobra barra ([`match-status-effects.md`](match-status-effects.md#o-round-de-status)) |

**Quem lê** (fixado no instante, uma vez, como os da corrente):

- **Cura e recuperações:** quem **vê o status** naquele instante — a lista dele e a visão (névoa,
  Escondido), a mesma regra do `status_effects_updated`. O dono **só se está na lista** (um status escondido
  do dono não lhe manda o teste). O de um NPC com status só do mestre não chega a jogador nenhum.
- **Atordoamento pelo dano:** quem vê o **Atordoado resultante** naquele instante — a lista dele e a visão.
  Um Atordoado novo é público por padrão (todos os que enxergam o personagem, o dono inclusive). Quando a
  falha **soma** num Atordoado que já existe, a lista **dele** decide (o dono só se estiver nela). Quando o
  teste passa (não há Atordoado), quem veria um Atordoado público: o dono e quem enxerga o personagem. A CD
  (o dano final) vai a todo leitor: os `points` do Atordoado já a contam (`points` + total).

**Ordem:** o `automatic_tests` de uma leva vem **depois** das mensagens que ela causou na mesma pista
(`character_hp_changed` → `action_cancelled` → `status_effects_updated` → `automatic_tests`). No fechamento
do turno, antes do `turn_closed`. Na falha de um teste, depois do `skill_test_batch_updated` do lote.

**Reconexão:** `automatic_tests` não volta no `match_full_state` (o front relê o histórico).

**Histórico:** os testes de uma cobrança ficam no evento `statusTick`; o atordoamento do golpe, em
`turns[].automaticTests`; o da falha de um teste, em `automaticTests` do lote — ver
[`match-history.md`](match-history.md#mudanças-da-fase-3-pr-2). O jogador os lê pela regra do `granted_at`.

---

## Mudanças de 2026-12-22: sem "Metade no sucesso"

Resumo para o front (2026-12-22). Regra do dono: **quem passa no teste não leva dano nenhum.**

- `failure.damage.halfOnSuccess` **saiu** do `request_skill_test` (do lote e do ajuste por personagem).
  Um pedido que ainda o mande **é aceito** e a chave é **ignorada** (sem erro): o teste que passa não
  leva dano.
- `failure.damage.halfOnSuccess` **saiu** do `skill_test_batch_updated`, do `match_full_state` e do
  histórico (`GET /history`): o dano da falha é `{ value, dice?, rolled?, defendable }`.
- Um teste que passa nunca tem `consequence` e nunca causa `character_hp_changed` nem o Atordoado pelo
  dano.
- A migração `20261223000000` tirou a chave dos testes gravados; não há volta (o `down` não a restaura).

## Disputa inicial de Agarrar

O contato de [um agarrão](match-combat-ws.md#agarrar) abre uma disputa dentro
da resolução. Não cria lote, etapa da corrente nem margem transferível. Um teste
avulso de `Grab` continua sendo só um teste. A Tenacidade do esmagamento usa
`cause: "hit"` e o ID do ataque.

## Sair de um agarrão

O preso ou um aliado usa `enqueue_action` com um teste `against` apontando
para o UUID do Preso, como no [exemplo de Forçar](#a-corrente-contra-um-status-against).
O mestre avalia a perícia narrada. Na abertura, quem segura rola Agarrar de novo
sem custo de barra. Se não puder agir ou usar o ataque, sua resistência vale zero.
A disputa não causa dano. Quem prefere largar alguém usa [Soltar](match-combat-ws.md#soltar).

A CD do teste é o total da oposição. A margem segue a regra da corrente, inclusive
na queda. Contra Agarrar 18, obter 17 mantém o Preso e passa −1, obter 18 mantém
o Preso e passa zero, obter 19 solta e passa +1. No empate, `passed` vale `false`
mesmo com `margin: 0`. Contra uma coisa de CD 18, obter 18 já solta.

Cada tentativa custa uma ação. Só cabe uma por ação, mesmo que o mestre
remova o teste após a disputa. Agarrar é uma rolagem automática e não ocupa
uma das dez vagas de testes manuais. Após empate **no fluxo disputado**, todos precisam
esperar o próximo round para disputar o mesmo vínculo. No round livre o empate não
trava ninguém, e a trava acaba junto com a batalha. Uma ação já na fila continua
cobrada se o vínculo sumiu, mudou de mãos ou ficou bloqueado pelo empate.
Nesse caso não há nova oposição nem remoção, e a margem do teste anterior
passa por cima da tentativa até o teste seguinte. Um teste pulado também não disputa.
Se uma edição ou mudança de status alterar o resultado, `action_chain_updated`
leva a nova leitura a cada destinatário no seu corte, mesmo sem mudança de Guarda.
A releitura não refaz a oposição nem desfaz a remoção.

### Campo `hold` no teste

Revelar um efeito no histórico não concede acesso ao teste, à finta ou aos
dados privados de `hold`. Os leitores de `hold` são registrados separadamente.

- O mestre recebe `holderId` e, resolvida a disputa, `grab` com o resultado
  completo de Agarrar. `unavailable: true` indica que a oposição não ocorreu.
- Um jogador recebe `holderId` e `grabTotal`, sem dados, se lê o teste, está na lista de
  quem vê o Preso, quem segurava não estava **Escondido** para ele quando os leitores
  foram fixados e ele vê a CD. A névoa não conta, como no `holderId` do próprio status.
  Nos dois formatos, `tiedAtSettlement: true` registra o empate quando a disputa
  aconteceu. Se o mestre editar depois, `passed` e `margin` refletem o cálculo
  editado. O bloqueio da nova tentativa continua. Indicadores ausentes valem falso.
- Sem acesso à oposição, a CD da disputa é uma CD oculta e segue a
  [regra geral](#a-cd-oculta-na-corrente). Se a saída passou, o leitor recebe `difficulty`,
  `margin` e tudo o que vem depois, só sem `hold`: quem segurava continua em segredo. Se
  falhou por menos de 10, some a falta e os totais que a levam, inclusive o do
  golpe. Empatar conta como falhar. A declaração ao dono só identifica o efeito por `against`.

Trecho de um teste visto por quem pode ler a disputa empatada no WS ou no histórico.

```json
{
  "against": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
  "total": 18, "difficulty": 18, "passed": false, "margin": 0,
  "hold": {
    "holderId": "22222222-2222-4222-8222-222222222222",
    "grabTotal": 18, "tiedAtSettlement": true
  }
}
```

## Golpe carregado

Em `enqueue_action`, o jogador pelo seu personagem ou o mestre pelo NPC declara
`tests[].chargePoints` junto de `skill: "Charge"`. Exemplo de ataque com o punho.

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "targetId": ["22222222-2222-4222-8222-222222222222"],
    "attack": {"hit": {}, "damage": {}},
    "tests": [{"skill": "Charge", "chargePoints": 20}]
  }
}
```

É um inteiro de 1 até o valor de Carga da ficha, com as penalidades numéricas
dos status, mais 10. O servidor fixa a CD em `chargePoints + 10`. Se a perícia
sozinha alcançar a CD, o teste passa sem dados. A margem anterior entra no
total, com piso na CD nesse caso. O ajuste explícito do mestre vem depois desse
piso. Quando há rolagem, a margem negativa entra inteira. A Carga é o último teste antes do ataque. Movimento e interação sem teste
podem ficar no meio. Sem pontos, `Charge` é uma perícia comum. O campo antigo
`attack.charge` não ativa o golpe carregado.

O mestre também pode usar `add_chain_test` com `subject: {"skill":"Charge"}`,
`chargePoints`, `actionId` e `position`. Para trocar a quantidade, remova o
teste e acrescente outro. O mestre pode ajustar o modificador, o viés e a
visibilidade. A ordem deve continuar válida. Uma mudança após a abertura
preserva a posição já usada e as barras pagas.

### Leitura do resultado

O dono recebe só a quantidade na declaração original, além dos dados usuais
de identificação. Em `action_chain_updated`, `match_full_state` e no histórico
o mestre recebe a quantidade e, no teste realizado, os três valores calculados.
O jogador só recebe a quantidade se vir a CD do teste, e o cálculo se vir
a margem ([regra da CD oculta](#a-cd-oculta-na-corrente)). Um teste secreto não aparece para o jogador.

| Campo do teste | Exemplo | Significado |
|---|---:|---|
| `chargePoints` | 20 | Atraso na chave de ação da fila |
| `chargeShortfall` | 4 | Falta para alcançar a CD 30 com total 26, descontada do acerto |
| `chargeBonus` | 16 | Acréscimo ao dano bruto e à velocidade do golpe |
| `strikeSpeed` | 38 | Velocidade de ação 22 mais o acréscimo |

O bônus é a quantidade menos a falta, com piso zero. A sobra não aumenta o
bônus nem o acerto. A partir de 10 de falta, a Guarda abre com `breaks: false`
e o golpe sai. Uma quebra anterior pula a Carga e o ataque. Não há valores
calculados nesse caso. O atraso declarado continua valendo.

### Recusas do golpe carregado

Todas usam `skill_test_invalid`. As validações gerais da corrente continuam valendo.

| Mensagem | Motivo |
|---|---|
| `A carga exige um ataque corpo a corpo sem agarrão ou carga antiga.` | Sem ataque, reação, arma à distância, agarrão ou `attack.charge` |
| `Só cabe uma carga por ataque.` | Duas quantidades na mesma corrente |
| `A carga deve ser o último teste antes do ataque.` | Outro teste entre a Carga e o ataque ou Carga depois dele |
| `Declare a carga em um teste de Carga sem efeito de status como alvo.` | Outra perícia ou combinação com `against` |
| `Escolha uma carga de 1 até o valor de Carga mais 10.` | Pontos fora da faixa |
| `A carga declarada fixa a perícia, a CD e a regra de queda.` | Alterar esses campos ou enviar `chargePoints` por `edit_chain_test` |


## Carga às pressas no contra-ataque (23/12/2026)

A Carga de um golpe pendente contra quem caiu acompanha a conversão em
`counterattack`, inclusive se o primeiro envio foi `repel`. O cliente envia o ataque,
sem redeclarar `chargePoints` na reação. O servidor incorpora a Carga depois dos
testes da reação, conserva a CD e os dados existentes e aplica um nível de desvantagem.
A Carga antes garantida passa a rolada. A cobrança da barra é a da reação e a Carga
não atrasa a resposta. Se voltar a repelir, a Carga sai dos passos ativos.

A Carga preparada ocupa uma das dez vagas de testes manuais, mesmo enquanto o
repelir a mantém em reserva. O limite vale no envio e em `add_chain_test`.
Quando a reação herda a abertura da padrão, a Carga acontece nessa hora. Um
tratamento que o mestre acrescentar enquanto o golpe estiver suspenso aguarda
a reativação. Tratamentos já aplicados continuam valendo uma única vez.
