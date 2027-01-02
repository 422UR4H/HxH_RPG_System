# Match / Motor de Combate — Protocolo WebSocket

**Status:** Fase 5 implementada (back). Este documento é o **contrato de handoff para a
Fase 6 do front** — foi escrito conferindo cada payload contra a struct em
`internal/app/game/message.go`, e os exemplos JSON abaixo foram **gerados serializando
essas structs**, não transcritos de memória.

**Servidor:** `cmd/game/` · **URL:** `ws://localhost:8081/ws?match_uuid=<uuid>&token=<jwt>&nickname=<name>`

`nickname` é **opcional**, ao contrário do que a URL acima sugere. Vazio ou ausente, o
servidor usa os 8 primeiros caracteres do UUID do usuário autenticado
(`HandleWebSocket` em `handler.go`) — não é um erro tratado, é o fallback real. Isto era
erro do contrato, não do servidor: corrigido aqui.

> ### ⚠️ Nenhum cliente real leu este contrato ainda
>
> Os exemplos de payload aqui foram **conferidos contra as structs de
> `internal/app/game/message.go`** — gerados serializando-as, não escritos de memória — e o
> despacho foi lido em `room.go`. Mas **nenhum byte deste documento passou por um cliente**:
> a Fase 6 do front é o primeiro leitor real, e construir um verificador antes dela seria
> construir o cliente duas vezes.
>
> **Se você achar uma divergência, o bug é do CONTRATO.** Corrija este arquivo — não contorne
> indo ler o Go e seguindo em frente. Um documento que a primeira pessoa aprendeu a não
> confiar deixa de ser contrato e vira decoração, e a próxima pessoa paga de novo o custo que
> ele existe para evitar. Se a divergência for do servidor, o conserto é lá, mas o registro
> vem para cá do mesmo jeito.

Este arquivo cobre as mensagens de **partida e combate**. As de lobby estão em
[`game-lobby.md`](game-lobby.md); as de mapa, peça, parede e fog em
[`maps.md`](maps.md) e [`match-maps.md`](match-maps.md). As regras de jogo por trás dos
números estão em [`../match/combat-engine.md`](../match/combat-engine.md) e
[`../../game/combate/reacoes.md`](../../game/combate/reacoes.md); os fluxos desenhados, em
[`../match/flows/03-fluxo-de-acao.md`](../match/flows/03-fluxo-de-acao.md).

---

## 1. O envelope

Toda mensagem, nos dois sentidos, é um `Message`:

```json
{
  "type": "turn_closed",
  "payload": { "turnId": "5555…" },
  "senderId": "00000000-0000-0000-0000-000000000000",
  "timestamp": "2026-09-20T16:44:00Z"
}
```

| Campo | Observação |
|---|---|
| `type` | Discriminador. Um `type` desconhecido devolve `error` com código `unknown_type`. |
| `payload` | **Objeto JSON**, não string. (`Payload` é `json.RawMessage`.) |
| `senderId` | `00000000-…` em toda mensagem **de servidor**. No sentido cliente→servidor o campo é **ignorado**: a identidade vem do JWT do handshake, nunca do corpo. |
| `timestamp` | Preenchido pelo servidor. Ignorado no que chega do cliente. |

**Regras do wire que valem para tudo abaixo:**

- **camelCase dos dois lados.** Sem conversão no front.
- **`omitempty` não funciona em UUID nem em array de tamanho fixo.** `uuid.UUID` é
  `[16]byte` e `encoding/json` nunca elide um array. Na prática:
  - `reactToId` **sempre aparece** num `enqueue_action` de ação comum, com o valor
    `"00000000-0000-0000-0000-000000000000"`. Esse zero é o sentinela de "não é reação" em
    todo o código — não é um bug de serialização, e o front deve tratá-lo como ausência.
  - `move.from` **não é mais afetado por isso** (B6, spec §4.3 "B5, B6 e B10"): virou
    `*[3]int`, e `omitempty` funciona normalmente em ponteiro. Ausente = o ator não tinha
    peça no tabuleiro — não "zero não enviado".
- **O servidor nunca confia no cliente para** qual barra a ação paga (`speed.bar` é
  descartado), qual perícia mede a velocidade (é `Feint` na finta e `Legerity` nas demais ações que cobram a barra de ação), a perícia de velocidade
  de um movimento (vem da categoria), **qual perícia mede o acerto de um ataque (por padrão,
  `Accuracy`, ou `Quickness` no agarrão simples)** ou os dados. **Os dados caem no servidor**, no instante em que a ação é
  aceita, e nunca são rolados de novo.

## 2. Quem é quem

| Termo | O que é |
|---|---|
| **Jogador / mestre** | `User` autenticado. É quem a conexão WS identifica. |
| **Personagem** | `character_sheets.uuid`. É a **entidade de combate**, e é o que vai em `actorId` e em `targetId`. |
| Ponte | Uma pessoa dirige vários personagens. O servidor checa que o personagem de `actorId` pertence a quem enviou. |

> **NPC é do mestre.** `indexParticipants` mapeia toda ficha de NPC (`player_uuid == null`,
> `master_uuid` preenchido) para o `master_uuid` dela em `charToPlayer` — o mesmo mapa que
> autoriza jogadores comuns, só que a chave que bate é a do mestre. `enqueue_action` com
> `actorId` = a ficha do NPC passa pela mesma checagem `charToPlayer[actorId] == playerUUID`
> de sempre, e quem casa é o mestre. Vale tanto para o NPC que já estava no roster quando a
> sessão nasceu (`InitMatchSessionUC`) quanto para o que entrou depois, ao vivo, por
> [`add_npc`](#add_npc) — os dois caem no mesmo `charToPlayer`, pelo mesmo mecanismo (Decisão
> 6 do plano). **Ficha de jogador continua negada ao mestre:** o dono ali é o jogador, e isso
> não muda por quem enviou a mensagem.
>
> O mesmo vale para [`attach_reaction`](#attach_reaction): o mestre reage **pelo NPC** que é
> alvo, pela mesma checagem `charToPlayer`. A ficha de jogador continua negada a ele.

## 3. Índice

**Cliente → servidor**

| Mensagem | Quem pode enviar |
|---|---|
| [`enqueue_action`](#enqueue_action) | jogador (pelo próprio personagem) |
| [`attach_reaction`](#attach_reaction) | jogador **alvo** da ação aberta, pelo próprio personagem; o mestre, pelo NPC alvo |
| [`open_next_action`](#open_next_action) | mestre |
| [`pull_action`](#pull_action) | mestre |
| [`cancel_action`](#cancel_action) | jogador (as ações do próprio personagem); o mestre (as dos NPCs) |
| [`open_reaction`](#open_reaction) | mestre |
| [`edit_action`](#edit_action) | mestre |
| `edit_chain_test` · `remove_chain_test` · `add_chain_test` · `reorder_chain` | mestre — ver [`match-skill-tests.md` §16.4](match-skill-tests.md#164-os-quatro-comandos-do-mestre) |
| `configuring_reaction` | dono de um alvo da ação aberta — ver [`match-skill-tests.md` §16.7](match-skill-tests.md#167-o-card-configurando-a-reação) |
| [`close_turn`](#close_turn) | mestre |
| [`change_round_mode`](#change_round_mode) | mestre |
| [`change_scene`](#change_scene) | mestre |
| [`enqueue_master_action`](#enqueue_master_action) | mestre |
| [`add_npc`](#add_npc) | mestre |
| [`adjust_status_bar`](match-status-effects.md#adjust_status_bar) | mestre |
| [`set_vital_viewers`](match-status-effects.md#set_vital_viewers) | mestre |
| `apply_status_effect`, `edit_status_effect`, `remove_status_effect` | mestre — ver [`match-status-effects.md`](match-status-effects.md) |
| [`set_hidden_attack_policy`](#set_hidden_attack_policy) | mestre, antes de abrir o ataque ou contra-ataque |
| `request_search` | mestre, procura diretamente com uma ficha e um sentido |
| `edit_stealth` | mestre, ajusta a condição da tentativa vigente |
| `set_perception_viewers` | mestre, substitui os leitores da tentativa |
| `set_perception_rules` | mestre, [regras de percepção da partida](match-skill-tests.md#regras-de-percepção) |
| `request_skill_test`, `decide_skill_test_swap`, `conclude_skill_test_batch` (mestre) · `roll_skill_test` (o dono do personagem do teste) | testes de perícia — ver [`match-skill-tests.md`](match-skill-tests.md) |
| `set_clock_start`, `adjust_clock`, `set_clock`, `play_clock`, `pause_clock`, `get_combat_summary`, `end_match` | mestre — ver [`match-clock.md`](match-clock.md) |

**Servidor → cliente**

| Mensagem | Destino |
|---|---|
| [`action_enqueued`](#action_enqueued) | só quem enviou |
| [`action_restored`](match-status-effects.md#action_restored) | o mestre + o dono da ação que o desfazer de um status devolveu à fila (`{ actionId, action, beforeActionId?, chain? }`, cada um no seu corte) |
| [`feint_guards_updated`](#feint_guards_updated) | mestre e dono do alvo que percebeu a brecha particular, só na mudança |
| [`reaction_options_updated`](#reaction_options_updated) | mestre e donos das fichas, lista das opções no turno |
| [`reaction_restored`](match-status-effects.md#reaction_restored) | o mestre (+ o dono do reator, se a reação é dele — não sentada — e ele via o efeito desfeito) quando o desfazer de um status devolve ao turno a reação não aberta que ele trocou (`{ turnId, reactionId, actorId, reactionKind, consumedActionIds, replacedReactionId?, chain? }`); não é `reaction_attached` |
| [`action_queued`](#action_queued) | **só o mestre** (com `statusNotes`) |
| [`action_cancelled`](#action_cancelled) | **o mestre + quem pediu**; também o dono da ação que um status derrubou ou da finta encerrada no fim da batalha |
| [`bars_updated`](#bars_updated) | **por destinatário** — o mestre recebe tudo; o jogador, só os personagens que é dono ou enxerga, e só o que o mestre já abriu |
| [`turn_opened`](#turn_opened) | mesa inteira |
| [`reaction_attached`](#reaction_attached) | quem reagiu **+ mestre** |
| [`reaction_opened`](#reaction_opened) | mesa inteira (projetado por destinatário) |
| [`resolution_updated`](#resolution_updated) | **mestre, ou mesa projetada** — ver §5 |
| [`action_edited`](#action_edited) | só o mestre |
| [`close_turn_refused`](#close_turn_refused) | só o mestre |
| [`turn_closed`](#turn_closed) | mesa inteira |
| [`vital_viewers_updated`](match-status-effects.md#set_vital_viewers) | só o mestre |
| [`character_vitals_updated`](match-status-effects.md#character_vitals_updated) | mestre, dono e terceiros com permissão e visão. A revogação chega mesmo fora da visão |
| [`character_hp_changed`](#character_hp_changed) | quem vê a barra de Vida |
| [`round_closed`](#round_closed) | mesa inteira |
| [`round_mode_changed`](#round_mode_changed) | mesa inteira |
| [`scene_changed`](#scene_changed) | mesa inteira |
| [`master_action_enqueued`](#master_action_enqueued) | o mestre (eco inteiro) e cada jogador (sem os alvos que ele não vê: Escondido ou fora da visão); **só o mestre** nas ações de peça |
| [`master_action_recorded`](#master_action_recorded) | o mestre + quem pode ler o registro no histórico |
| [`npc_added`](#npc_added) | **só o mestre** |
| [`npc_cards`](#npc_cards) | **só jogador** (nunca o mestre), por conexão |
| `status_effects_updated` | por destinatário (mestre sempre; jogador só o que vê) — ver [`match-status-effects.md`](match-status-effects.md) |
| `action_chain_updated` · `feint_perceived` · `reaction_configuring` | a corrente de testes (fase 2): por destinatário / dono do alvo / só o mestre — ver [`match-skill-tests.md` §16](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação) |
| [`hidden_attack_policy_updated`](#set_hidden_attack_policy) | apenas o mestre, decisão para um golpe |
| `perception_updated` | [leitura privada do mestre ou a própria Furtividade](match-skill-tests.md#perception_updated) |
| `perception_rules_updated` | apenas o mestre, [configuração inteira](match-skill-tests.md#regras-de-percepção) |
| `skill_test_batch_updated` | por destinatário (mestre sempre, lote inteiro; jogador só os testes que lê) — ver [`match-skill-tests.md`](match-skill-tests.md) |
| `clock_changed` · `combat_summary` · `match_ended` | relógio da história, resumo do combate e fim da partida — ver [`match-clock.md`](match-clock.md) |
| [`match_full_state`](#match_full_state) | quem conecta/reconecta, enquanto há sessão viva |
| [`piece_moved`](#piece_moved-servidor) (também servidor) | fog-gated, por destinatário |
| [`error`](#error) | só quem enviou |
| [`connection_replaced`](#connection_replaced) | a conexão antiga, quando a mesma conta conecta de novo |
| [`board_unavailable`](#board_unavailable) | quem conecta, quando o tabuleiro da partida não carregou |

---

## 4. Cliente → servidor

### `enqueue_action`

**Direção:** cliente → servidor. **Quem:** qualquer jogador, pelo personagem que é dele.
Não é master-only — mas o servidor checa a posse do personagem.

Põe uma ação na fila. **Não abre turno nenhum**: quando ela abre é decisão do mestre
(`open_next_action` / `pull_action`). A fila é secreta; a barra e a ordem são públicas.

Se `reactToId` for não-zero, a mensagem é roteada internamente como
[`attach_reaction`](#attach_reaction) — mesmo payload, mesmas regras.

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "reactToId": "00000000-0000-0000-0000-000000000000",
    "targetId": ["22222222-2222-4222-8222-222222222222"],
    "skills": [ { "skillName": "Accuracy", "difficulty": 15 } ],
    "speed": { "bar": 1, "rollCheck": { "skillName": "Legerity" } },
    "move": {
      "category": "Dash",
      "from": [4, 4, 0],
      "position": [6, 4, 0],
      "speed": { "skillName": "Accelerate" },
      "charge": { "skillName": "Energy" }
    },
    "attack": {
      "weapon": "Sword",
      "hit": { "skillName": "Accuracy" },
      "damage": { "skillName": "Force" },
      "charge": { "skillName": "Energy" }
    },
    "defense": { "weapon": "Sword", "rollCheck": { "skillName": "Defense" } },
    "dodge": { "category": "Dash", "rollCheck": { "skillName": "Reflex" } },
    "interact": { "kind": "open" }
  }
}
```

O exemplo reúne os campos de várias ações para consulta.
Para declarar uma finta, use [o exemplo próprio](#finta).

| Campo | Notas |
|---|---|
| `actorId` | **Obrigatório.** UUID da **ficha**, não do jogador. |
| `targetId` | Lista, apesar do nome no singular. Alvos podem ser personagens **ou paredes** (`wall_segment`). |
| `skills[]` | **Legado.** Continua aceito (a `Evasion` das esquivas fechadas e o `edit_action` ainda o usam), mas **não faz parte da corrente de testes** e nenhum desfecho o lê. Teste de perícia dentro da ação vai em `tests`. |
| `skills[].difficulty` | CD proposta pelo cliente; **legado** (ver `skills[]`). Nenhuma margem atravessa por aqui. |
| `tests` | **Fase 2.** Os testes da corrente, na ordem do toque: lista de `subject` (`skill` **ou** `attribute`, `face` só no `Tact`). Os dados caem no envio. Contrato: [`match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação`](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação). |
| `chain` | **Fase 2.** A ordem dos passos (`{ kind: move\|attack\|interact\|test, test: <índice> }`); ausente = movimento, testes, ataque, interação. Recusada na reação. Até 10 testes; erro `skill_test_invalid`. O ack `action_enqueued` traz a declaração (`chain`). |
| `speed` | **Descartado.** `bar` é derivado do conteúdo por `Action.Bars()`; a perícia é `Feint` na finta e `Legerity` nas demais ações que cobram a barra de ação (`bars` contém `action`). Numa ação que **não** a cobra (movimento puro, `closedEscape`) o `speed` sai **vazio** — `rollCheck.skillName` `""`, sem tentativas, `result` 0 — e a velocidade dela é o `move.speed`. No regime Free a fila abre pela velocidade das barras da ação (a menor das duas numa ação combinada). `edit_action` no campo `speed` de uma ação assim dá `ErrConditionTargetMissing`. |
| `stealth` | `true` para tentar Furtividade pela fila. Pode vir com `move`. Somente o mestre e o dono leem a intenção. |
| `search` | `Vision`, `Hearing`, `Smell` ou `Tact` em uma ação de busca sem alvo. Quem vê o autor sabe que procurou. O resultado é secreto. Consulte [Furtividade e busca](match-skill-tests.md#furtividade-e-busca). |
| `move.category` | Só **`Dash`** e `Shift` são aceitos. `Back`, `Roll`, `Slide`, `Jump`, `FlatJump` são **recusados** — a fatia de movimento é que vai exercê-los. |
| `move.from` | **Ignorado** (B6, spec §4.3 "B5, B6 e B10"). O servidor é dono do tabuleiro: a origem que ele checa é a **posição da PRÓPRIA peça do ator**, lida do board no instante do enfileiramento — nunca o que o payload manda aqui. Sem peça no tabuleiro, não há origem e não há checagem nenhuma. **Movimento empilhado** (2026-11-06, D3): se o personagem já tem um movimento na fila, a origem é o **destino do último deles** — ver [Movimentos empilhados](#movimentos-empilhados) logo abaixo. |
| `move.position` | Convenção de coordenada, igual em `move.from`: `[a, b, z]`, com `(a, b) = (col, row)` numa grade quadrada ou `(q, r)` axial numa hexagonal. `z` **não é lido** pelo servidor (ver a nota de `Z` mais abaixo, em `piece_moved`). |
| `interact.kind` | `open` · `close` · `toggle` · `lockpick` · `examine`. Qualquer outro valor é `invalid_action` — `reveal`, `lock`, `unlock` e `destroy` são **do mestre**, por [`enqueue_master_action`](#enqueue_master_action). Ver [Interagir com parede](#interagir-com-parede-alcance-e-tranca) logo abaixo. |
| `dodge.category` | **Descartado pelo mapper** — o campo existe no payload e nada o lê. Só `dodge.rollCheck` importa. |
| `attack.weapon`, `defense.weapon` | Nome do catálogo (`enum.WeaponName`). Ausente = desarmado. |
| `attack.hit.skillName` | **O servidor usa `Accuracy` ou, no agarrão simples, `Quickness`.** O que o payload mandar é **validado** (nome desconhecido é recusado na fronteira, como sempre foi) e depois **substituído** — o jogador escolhe arma e alvo, nunca a perícia que lê o acerto. O front **não precisa mandar** nome de perícia aqui; mandar um não muda nada. A arma escolhida entra pela **proficiência**, não pela perícia — ver abaixo. |
| `attack.damage.skillName` | **Descartado.** No ataque comum, o dano soma a **`Force`** do atacante, lido direto da ficha (`TurnResolver.actorDamageSkill`) — nunca a perícia que o payload manda. O campo continua **validado quando não-vazio** (`buildRollCheck` só chama `SkillNameFrom` se a string não for `""`, então `"damage": {}` passa em branco) mas não decide mais nada, o mesmo estado de `speed`. A perícia do dano comum é sempre a Força; o mestre não a troca mais. Este campo continua sendo o do jogador, descartado. |

#### Movimentos empilhados

(Spec `2026-11-06-stacked-moves-design.md`, D3–D6.) Os movimentos de um
personagem aguardam os anteriores da fila, inclusive quando o movimento
anterior ou o seguinte é imitado. Se o personagem declara um movimento de
14 e depois uma finta de ataque com movimento 12/16, o 14 abre primeiro.

Os movimentos reais do personagem também formam uma cadeia de deslocamentos.
Cada trecho parte do destino do último movimento real ainda na fila. A
imitação não fornece uma posição de partida nem cria cancelamento em cascata.

- `move.stackedOn` (nas superfícies de saída — `action_queued`, `match_full_state.queue` e
  `ownQueue`, `turn_opened` do mestre e do dono) = o `actionId` dela. Ausente num movimento não
  empilhado. **Terceiros nunca o recebem** (`service.ProjectAction` o tira, como
  `consumedActionIds`).
- `move.from` = o `move.position` dela, **não** a casa da peça. A checagem de parede do enqueue
  (`move_blocked`) parte daí: a parede que conta é a entre o fim da cadeia e o novo destino, não a
  entre a peça e o novo destino. Sem peça no tabuleiro continua sem checagem.
- Só movimentos se empilham (puros ou combinados com ataque). Uma ação sem `move` nunca se
  empilha nem recebe empilhamento, e não quebra a cadeia. Um movimento que já **abriu** não é mais
  fim de cadeia: o próximo parte da peça.
- **Ordem:** um movimento empilhado num que ainda está na fila **não é candidato** — não abre em
  `open_next_action` (Race e Free), não entra na ordem projetada do `bars_updated` antes dele e é
  recusado pelo [`pull_action`](#pull_action) (`Abra antes o movimento de que este depende.`). Se o anterior
  fica para a rodada seguinte, o empilhado fica junto. Não há penalidade nova: quando o primeiro
  abre, o segundo é chaveado com essa velocidade já gasta (a regra de toda segunda ação da rodada).
- **Cancelar** o anterior cancela os empilhados nele ([`cancel_action`](#cancel_action)).
- Uma **reação** consome a cabeça da cadeia, não o empilhado — ver
  [`attach_reaction`](#attach_reaction).
- Na fila, cada trecho guarda o deslocamento entre os centros da origem e do destino declarados.
  O servidor reprojeta a cadeia quando a peça muda de casa ou de [mapa](match-maps-live.md).
  A cada abertura ele parte da posição real e confere a passagem novamente. Sem peça, sem vetor,
  fora da grade ou com parede fechada, não há `piece_moved`. O ataque combinado e os custos seguem
  as regras normais. O próximo trecho parte da casa em que a peça ficou.
- **`stackedOn` pode ficar velho no cliente.** Nenhuma mensagem avisa quando o anterior sai da fila
  (abriu, foi consumido, ou a reação o re-apontou — D6): `action_queued`/`ownQueue` já entregues
  guardam o `stackedOn` de quando chegaram. **Um `stackedOn` cujo alvo não está mais pendente vale
  "não empilhado"** — o movimento é a cabeça da cadeia. O cliente decide pela fila que tem, não pelo
  campo sozinho. A ordem entre movimentos continua valendo mesmo sem
  `stackedOn` quando uma imitação está na frente.

##### `pending_moves` (servidor → mestre e dono)

Após uma declaração de movimento, uma [troca de mapa](match-maps-live.md) ou um deslocamento
que afete a fila, o servidor atualiza as prévias. O mestre recebe todos os movimentos pendentes
e cada jogador recebe apenas os seus. Quem não tem movimentos a ver não recebe o evento.

```json
{"type":"pending_moves","payload":{"mapRevision":2,"moves":[
  {"actionId":"11111111-1111-4111-8111-111111111111","actorId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","category":"Dash","from":[20,20,0],"position":[23,20,0]},
  {"actionId":"22222222-2222-4222-8222-222222222222","actorId":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","category":"Shift","from":[23,20,0],"position":[23,22,0]}
]}}
```

Use apenas a revisão do mapa ativo. Atualize as coordenadas por `actionId`, na ordem de
declaração, sem reenviar ou recriar a ação. Sem `position`, retire a prévia até a próxima projeção.
Na reconexão, os mesmos destinos atualizados vêm em `queue` ou `ownQueue` do `match_full_state`.
Os trechos do exemplo foram declarados de (5,5) a (8,5) e de (8,5) a (8,7), antes de a peça ir
para (20,20). A conversão entre grades usa a distância local em passos entre centros vizinhos.
A célula que contém a ponta do vetor na grade de chegada é a aproximação escolhida. Assim,
duas casas para baixo na quadrada viram aproximadamente (−1,+2) em coordenadas hexagonais axiais.

**Como o acerto é montado.** No ataque comum a perícia é `Accuracy` e a arma entra pela
**proficiência**: o acerto soma o `proficiencyLevel` que o personagem tem **com a arma que
está empunhando** — o mesmo número que o
[catálogo de combate](character-sheet.md) publica por arma. Sem arma (`attack.weapon` ausente),
a proficiência lida é a de **`Fist`**, porque o golpe corporal é uma arma do catálogo como
qualquer outra. Quem não tem proficiência nenhuma com aquela arma soma **zero** — não existe
penalidade de arma destreinada; se um dia existir, é regra nova, não este caminho.

É o espelho do dano, que já funcionava assim: o dano rola os dados **da arma** e soma a `Force`
do atacante; o acerto rola o conjunto da partida sobre `Accuracy` e soma a **proficiência**
daquela arma.

#### Interagir com parede: alcance e tranca

Um personagem só põe a mão numa parede (`interact` com uma parede em `targetId`) se **encosta**
nela: a casa onde a ação o deixa — o `move.position` da própria ação, ou a casa da peça quando
não há `move` — tem de ser uma das casas que tocam o segmento. Sem isso: `out_of_reach`, e nada
é enfileirado. Sem peça no tabuleiro também é `out_of_reach`. A regra é a de
`mapservice.WallContactSlots`, a mesma do front (`wallContactSlots`): o segmento é amostrado no
espaço **local** da grade (o de `p1/p2`), olhando um quarto de célula para cada lado; numa
parede sobre a aresta da grade, são as casas dos dois lados dela, sem as que só tocam a ponta.

- **Ataque não exige alcance.** Um ataque a distância é um ataque a distância; só a interação
  exige encostar. Alcançar uma parede de longe por uma habilidade é coisa do mestre, pela mão
  dele (`enqueue_master_action`).
- **Alvo personagem** não passa por esta checagem — ela só olha os `targetId` que são paredes.
- A checagem é no enfileiramento, como o `move_blocked`. Se a peça for movida depois (fuga, arrasto
  do mestre) antes de o turno abrir, a ação não é checada de novo.

A sala só confere o trajeto e o alcance de uma ação para o dono da ficha ou
para o mestre pelo NPC. Tentar enviar por outra ficha produz a recusa de autoria
independentemente das paredes e da posição da peça.

**Tranca.** `open` (e `toggle` que abriria) de um **personagem** numa passagem **trancada** não
abre: o turno resolve sem mudar a parede — sem `wall_state_changed`. Não é recusado no
enfileiramento de propósito: quem tenta abrir descobre que está trancada **tentando**. `close`
fecha sempre, trancada ou não. A mão do mestre ignora a tranca.

**`lockpick` e `examine` não mudam nada ainda**: exigem um teste de perícia: o jogador pode mandá-lo junto em `tests`
([corrente](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação)), mas o **sucesso da
interação** continua sendo julgado pelo mestre (nenhuma regra liga o teste ao desfecho da parede). A ação é declarada e
aparece para o mestre; quando ele julga que deu certo, destranca pela mão dele (`unlock`).

`open`/`close`/`toggle` só valem para **passagem** em pé (`door`, `window`, `secret_door`, não
destruída); numa parede comum ou terreno o turno resolve sem mudar nada. Uma parede
**destruída** é entulho: não bloqueia movimento (`move_blocked` a ignora), não bloqueia visão
(o fog já a ignorava), e nenhuma ação a atinge.

**Dispara:** [`action_enqueued`](#action_enqueued) para quem enviou,
[`action_queued`](#action_queued) **só para o mestre**, e
[`bars_updated`](#bars_updated) **por destinatário** — o mestre o recebe na hora; o jogador,
em geral, nada (a ação pendente é segredo do mestre).

**Erros**

| `code` | Quando |
|---|---|
| `invalid_payload` | `"Não entendi o pedido da ação."` — JSON não casa com a struct. |
| `invalid_action` | `"a reaction needs both reactToId and reactionKind; an action needs neither"` — os dois viajam juntos ou nenhum. |
| `invalid_action` | `"Escolha o personagem que age."` |
| `invalid_action` | Erro do mapper: perícia desconhecida, arma desconhecida, `move category "X" is not supported yet`. |
| `invalid_action` | `interact kind "X" is not a character action` — `lock`, `unlock`, `reveal` ou um valor desconhecido. |
| `match_not_started` | `"A partida ainda não começou."` — sessão ainda não existe. |
| `move_blocked` | `"Uma parede bloqueia o movimento."` — o caminho em linha reta entre os **centros** da casa da peça (num [movimento empilhado](#movimentos-empilhados), do destino do anterior da cadeia) e de `move.position`, medido no espaço **local** da grade (o das paredes), cruza uma parede com `move` e fechada. |
| `out_of_reach` | `"wall <id> is out of reach: the actor must stand next to it"` · `"the actor has no piece on the board to reach the wall from"` — `interact` numa parede que a casa final do ator não toca (ver acima). |
| `game_error` | `Você não participa desta partida.` · `Essa ação não é sua.` · `Só é possível fintar no round disputado.` · `Escolha um único outro personagem para fintar.` · `A finta só pode imitar um ataque comum, um movimento ou os dois juntos.`. |

A tabela está na ordem em que as checagens rodam: o primeiro erro encontrado é o que volta. Desde
2026-11-06 o `interact kind` recusado (`invalid_action`) vem **antes** do `move_blocked`; parede e
alcance (`move_blocked` → `out_of_reach`) são checados juntos com o enfileiramento, na mesma seção
crítica, e só então a posse (`game_error`).

### Finta

Só no round disputado (`Race`). **O front deve impedir marcar Finta quando houver
mais de um alvo selecionado.** Mantenha exatamente um personagem como alvo enquanto
a opção estiver marcada, inclusive se o jogador imitar só movimento. O servidor
valida o alvo na edição do turno aberto. Uma tentativa com dois alvos recebe
`game_error` com a mensagem “Escolha um único outro personagem para fintar.”
Fintar não inicia o round disputado.

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "targetId": ["22222222-2222-4222-8222-222222222222"],
    "feint": { "skillName": "Feint" },
    "attack": {
      "weapon": "Sword",
      "hit": { "skillName": "Accuracy" },
      "damage": { "skillName": "Force" }
    }
  }
}
```

- O marcador `feint` vale para a ação inteira. Ao selecionar Finta para simular uma
  ação, envie esse campo uma vez. Mantenha `tests` e `skills` fora da declaração.
  Pedir um teste avulso da perícia não declara uma finta.
- Use `attack`, `move` ou os dois. Sem Agarrar, Carga, interação ou reação de finta.
  A peça fica onde estava. O movimento imitado respeita a
  [ordem dos movimentos](#movimentos-empilhados) e cobra só a barra de ação
  na conta real. A velocidade é o teste de Finta. Um ataque tem acerto falso separado,
  sem dano. O alvo enganado pode reagir ao acerto e paga pela reação.
  Omita `attack.spread`, reservado ao Agarrar.
- Quando a imitação é só de movimento, o alvo serve para o teste de Visão.
  Não há golpe ao qual reagir. O servidor recusa até `nothing` com a mesma
  resposta que daria a quem tenta reagir a um movimento sem alvo.
- Envie a continuação em outro `enqueue_action` do mesmo personagem, antes da
  próxima abertura. Ela pode ser outra finta. A primeira declaração posterior já
  enfileirada vale. `close_turn` sozinho mantém a oportunidade. Se essa declaração
  sair da fila, a terceira não toma seu lugar.
- O servidor calcula a diferença, o atraso e a ordem. Não inclua a margem em
  `conditions` nem desconte o atraso do saldo no cliente. Use a
  [leitura de Visão](match-skill-tests.md#166-a-finta) e as
  [opções de reação](#reaction_options_updated) recebidas.

### `set_hidden_attack_policy`

O mestre decide se o ataque ou contra-ataque tira Escondido. Envie antes de abrir
o golpe, com o ID da ação na fila ou da reação que contra-ataca.

```json
{
  "type": "set_hidden_attack_policy",
  "payload": {
    "actionId": "44444444-4444-4444-8444-444444444444",
    "policy": "keep"
  }
}
```

`keep` mantém Escondido e `remove` o retira. A cadeia vazia `""` remove a decisão
e restaura o padrão da arma. Por padrão o alcance à distância mantém o efeito e
o corpo a corpo o retira. Com CD vigente, o corpo a corpo testa cada alvo mesmo
se o mestre escolher `keep`. Sem CD o mestre arbitra.

Na abertura o sistema rola a surpresa por alvo. Com `keep`, o jogador de quem
passou vê o atacante e o ícone até a próxima Furtividade, respeitadas a névoa e
a ocultação manual. Se houver brecha, alcance e visão, o contra-ataque fica
disponível já nesse golpe. O trajeto anterior continua oculto. O mestre recebe
a lista atualizada no [aviso da tentativa](match-skill-tests.md#perception_updated).
O jogador recebe as mudanças de mapa e opções, sem pedido de rolagem.
Fora do golpe a percepção habitual continua passiva.

A confirmação `hidden_attack_policy_updated` repete o conteúdo somente para
o mestre. `match_full_state.hiddenAttackPolicies` recompõe as escolhas da sessão
na reconexão. Remova a escolha da interface ao cancelar, consumir ou encerrar a ação.

Se o mestre desfizer o status e [devolver a mesma ação](match-status-effects.md#action_restored),
a decisão explícita (`keep` ou `remove`) volta com as outras edições. Só o mestre recebe
`hidden_attack_policy_updated` depois de `action_restored` e `action_queued`, com o mesmo
`actionId`. Por exemplo, o golpe de espada devolvido com `keep` mantém o atacante Escondido.
Uma ação recusada ou descartada não volta à lista. Outro golpe começa pela regra da arma.
Recriar a sala perde as escolhas.

| Código | Quando |
|---|---|
| `forbidden` | Jogador tentou decidir, inclusive pelo próprio personagem. |
| `invalid_payload` | Falta a escolha, o objeto é inválido ou o UUID é ausente, nulo ou inválido. |
| `game_error` | Escolha desconhecida ou golpe inexistente, incompatível ou já aberto. |
| `match_not_started`, `match_already_ended` | Fora da partida ativa. |

### `attach_reaction`

Cliente → servidor. Pode reagir o dono de um personagem alvo, ou o mestre pelo NPC.
O campo `reactToId` identifica a ação aberta ou um contra-ataque aberto contra esse
personagem. Há uma resposta por par de ficha e golpe. Espectadores não reagem.

Anexa uma reação ao turno aberto. **Anexar não é narrar** — a reação entra no cálculo na
hora, aberta ou não, mas só ganha a palavra quando o mestre manda [`open_reaction`](#open_reaction).

> **A reação padrão (2026-10-12).** Quando o turno abre, o servidor **senta** para cada
> personagem que o ataque nomeia uma reação `default` — esquiva por reflexo e, se falhar, a
> defesa padrão, as duas no valor base dos dados. Ela é uma reação de verdade: entra no cálculo,
> o mestre a edita como qualquer outra, pode dar a palavra a ela e o histórico a grava. O que o
> alvo mandar **a substitui** (o `attach_reaction` não é recusado por ela). Mandar `default`
> explicitamente mantém o registro sentado — os mesmos dados e as edições do mestre, nada rola de
> novo — sob o ID da reação que chegou. Um alvo que o mestre tira de `targetIds` perde a sentada;
> um que entra ganha uma. A Defesa sob Guarda aberta usa dados já na prévia.
>
> Se o mestre já abriu a reação padrão, a substituta continua aberta e a
> velocidade que ela gastar já aparece na barra pública de quem vê o reator.
> O registro de quem viu a reação abrir acompanha a troca de id, inclusive
> na defesa de um contra-ataque.

Quando a substituta já aberta é um contra-ataque corpo a corpo de alguém
Escondido com CD, o mestre recebe um único `perception_updated` de tipo `ambush`
com o ID do contra-ataque. Repetir `open_reaction` preserva a surpresa e os
dados da primeira abertura, inclusive com `policy: "keep"`. Se o golpe só
acontecer no fechamento, a percepção precede o dano do próprio golpe.

A substituta de uma reação já aberta conserva os leitores do primeiro anúncio,
mesmo com a entrega em andamento. Quem só passou a ver depois não recebe
a corrente dessa reação. Quem perdeu a visão conserva a identificação da
reação e não recebe os novos testes que a visão atual lhe oculta.

**Surpresa.** Para o alvo surpreendido, `reactionOptions[].kinds` contém só
`["default"]`, ou `[]` se nem as passivas estiverem disponíveis. Pode deixar a
reação padrão que o servidor já colocou. A confirmação explícita só leva a
esquiva por Reflexo, sem testes adicionais. Outra reação, inclusive `nothing`,
recebe `game_error` antes de rolar ou cobrar. A restrição vale apenas para
esse par de ficha e golpe, inclusive em um contra-ataque. O jogador não recebe
o resultado da percepção, o grau sugerido nem a decisão do mestre.

**Responder ao contra-ataque.** Quando o mestre abre o contra-ataque, o atacante
original pode substituir a resposta padrão desse golpe. Reutilize `attach_reaction`
com o id do contra-ataque em `reactToId`. Por exemplo, para abrir mão da Defesa,

```json
{
  "type": "attach_reaction",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "reactToId": "44444444-4444-4444-8444-444444444444",
    "reactionKind": "nothing"
  }
}
```

Com a Guarda aberta, o reflexo e o repelir ficam bloqueados, inclusive a esquiva
fechada que exige reflexo. A Defesa vale rolada, se permitida, mesmo ao fechar o
turno antes de abrir o golpe. O escape tem desvantagem nos dois testes. O fechado
mantém Evasão. Cabe um só deslocamento de escape no turno para esse personagem.
As demais respostas continuam independentes. A corrente de um contra-ataque
pode cair, mas ninguém responde com outro contra-ataque.

O payload é o mesmo `ActionPayload`, com `reactToId` e `reactionKind` obrigatórios.

**Testes na reação (fase 2).** `tests` marca perícias junto da reação (os dados caem no envio); a margem
passa à esquiva, ao repelir ou ao golpe do contra-ataque. O patamar do 10 faz a reação falhar (o golpe pega, a defesa do corpo ainda
reduz) e **o custo da reação não muda**. `chain` é **recusado** numa reação (a ordem é sempre testes,
depois a reação). O ack `reaction_attached` traz `chain` (a declaração). Contrato completo:
[`match-skill-tests.md` §16](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação).

```json
{
  "type": "attach_reaction",
  "payload": {
    "actorId": "22222222-2222-4222-8222-222222222222",
    "reactToId": "33333333-3333-4333-8333-333333333333",
    "reactionKind": "closedDodge",
    "dodge": {}
  }
}
```

```json
{
  "type": "attach_reaction",
  "payload": {
    "actorId": "22222222-2222-4222-8222-222222222222",
    "reactToId": "33333333-3333-4333-8333-333333333333",
    "reactionKind": "repel",
    "repel": { "weapon": "Sword" }
  }
}
```

**`reactionKind` é declarado, nunca inferido.** As três fugas têm exatamente a mesma forma
— uma esquiva e um movimento — e custam três coisas diferentes; nenhuma inspeção do payload
as separa, porque o que as separa é a intenção do jogador.

| `reactionKind` | Componentes obrigatórios | Barras que cobra | Categoria de `move` exigida |
|---|---|---|---|
| `nothing` | — | nenhuma | — |
| `default` | `dodge` | nenhuma | — |
| `dodge` | `dodge` | nenhuma | — |
| `closedDodge` | `dodge` (+ `Evasion`, acrescentada pelo servidor) | nenhuma | — |
| `escape` | `dodge` + `move` | `action` + `move` | **Dash** |
| `escapeGuard` | `dodge` + `move` | `action` + `move` | **Dash** |
| `closedEscape` | `dodge` + `move` (+ `Evasion`, acrescentada pelo servidor) | `move` | **Shift** |
| `repel` | `repel` | `action` | — |
| `counterattack` | `attack` | `action` | só contra o autor da ação que caiu |

**As perícias da reação são derivadas pelo servidor.** `dodge.rollCheck.skillName` é sempre
`Reflex`, `repel.rollCheck.skillName` é sempre `Repel`, e `closedDodge`/`closedEscape` ganham a
entrada `{ "skillName": "Evasion" }` em `skills` quando ela falta (uma entrada `Evasion` já
presente não é duplicada). O que o payload mandar nesses campos é validado — nome de perícia
desconhecido continua recusado com `invalid_action` — e substituído: o mesmo estado do
`attack.hit` no ataque comum, que usa `Accuracy`. O front não escreve nome de perícia nenhum para reagir.

Payload mínimo de cada tipo, além de `actorId`, `reactToId` e `reactionKind`:

| `reactionKind` | Payload mínimo |
|---|---|
| `nothing` | — |
| `default`, `dodge`, `closedDodge` | `dodge: {}` |
| `escape`, `escapeGuard` | `dodge: {}`, `move: {category: "Dash", position}` |
| `closedEscape` | `dodge: {}`, `move: {category: "Shift", position}` |
| `repel` | `repel: {}` ou `repel: {weapon}` |
| `counterattack` | `attack: {}` ou `attack: {weapon}` |

**Contra-ataque.** O alvo de um ataque interrompido por uma queda corporal com
Guarda aberta pode responder com um ataque comum no mesmo turno. A falta de 10
da Carga sozinha deixa o golpe sair. O servidor confere peças, obstáculos e arma
no envio e nas conversões. Para corpo a corpo as peças precisam ocupar a mesma
casa ou casas vizinhas, mesmo com arma longa. Para distância basta a trajetória
livre. Se faltar posição, o golpe fica indisponível. A posição usada já inclui o
movimento que realmente aconteceu.

```json
{
  "type": "attach_reaction",
  "payload": {
    "actorId": "22222222-2222-4222-8222-222222222222",
    "reactToId": "33333333-3333-4333-8333-333333333333",
    "reactionKind": "counterattack",
    "attack": { "weapon": "Sword" }
  }
}
```

Contra um Agarrar interrompido, envie também `grabResistance` no topo do
payload (`Force` ou `Sneak`). Assim, se o mestre recuperar o agarrão, o
repelir convertido já terá a resistência escolhida.

O servidor determina o destino pelo autor da ação. Se enviar `targetId`, informe
só esse autor. Omita movimento, interação, Agarrar e distribuição de dano. A Carga
vem do golpe preparado na fila. Não envie a Carga de novo. O servidor a põe no fim
dos testes da reação, com uma desvantagem, sem atraso. Ela sai da corrente quando
o golpe volta a repelir e retorna com os mesmos dados quando ele volta a ser ataque.

**A categoria de `move` das três fugas é validada no SERVIDOR, não sugerida.**
`ReactionKind.RequiredMoveCategory()` (`reaction_kind.go`) fixa o par; `action_mapper.go`
recusa o resto — um `move.category` diferente do exigido devolve `invalid_action` com
`reaction "X" must move with Dash, not Shift` (ou o par correspondente). O discriminador é
**fechado × aberto**, não defensivo × padrão: durante o `Dash` o personagem está "no ar" e
não consegue esquivar — exatamente o que a fechada existe para não fazer, e por isso ela
pisa com `Shift`, que `Brake` mede.

**Um `move` fora das três fugas também é recusado — checagem de presença, não de categoria.**
`ReactionKind.Displaces()` (`reaction_kind.go`) é o único lugar que sabe quais `reactionKind`
deslocam; `action_mapper.go` a consulta para recusar um `move` anexado a `dodge`, `closedDodge`
ou `nothing` com `reaction "X" must not carry a move`, **antes** de a reação ser anexada ao
turno. Sem essa checagem um cliente podia mandar uma esquiva **livre** carregando um `move` e
o servidor não recusava nada — o `move` ficava inerte no `Action` até alguém lê-lo e deslocar
a peça de uma reação que não custa nada. O fechamento do turno, único momento em que uma fuga
desloca, também não depende só da recusa do mapper: ele lê o veredito `escape` da resolução, e
esse veredito só existe para os `reactionKind` com `Displaces()`.

Uma reação **livre** (as que não cobram barra) não consome a ação que o personagem tinha na
fila e não rola em Desvantagem. Uma reação **cobrada** consome a ação enfileirada daquele
personagem em cada barra que cobra — e, se consumiu algo, a troca custa **Desvantagem**
(`SystemBias = -1`). **Exceção (2026-10-11, versão simples, vai ser enriquecida):** uma fuga para
**a mesma casa** (col, row) do movimento que estava na fila não é troca — se toda ação consumida é
um movimento puro (sem ataque nem interação) para aquele destino, ela é consumida mas a reação
**não** rola com Desvantagem (`sameMoveAsQueued` em `match_session.go`). **Golpe preparado.** Use a mesma arma contra o autor. No repelir,
vale o ataque puro que mirava somente esse atacante. No contra-ataque, basta o ataque
incluir esse atacante. A reação aproveita apenas o golpe, com a Carga se houver. Agarrar,
finta e mudança de arma são troca de intenção. O mestre pode pôr Desvantagem mesmo assim, como em qualquer rolagem. Cancelar
antes na rodada continua marcando a Desvantagem. Por barra que cobra, a ação consumida é a de **melhor chave** naquela barra
(`BestPendingFor`, a mesma escolha do escalonador); uma ação combinada, que está nas duas
barras, sai uma vez só. Os IDs consumidos vão ao dono e ao mestre em
[`reaction_attached`](#reaction_attached).

**A reação gasta o primeiro movimento da cadeia** (2026-11-06, D6). Um
[movimento empilhado](#movimentos-empilhados) num que ainda está na fila não é candidato: a
reação consome a cabeça da cadeia, mesmo que o empilhado tenha chave melhor. A escolha é feita
**inteira antes** de qualquer coisa sair da fila:

1. em cada barra que a reação cobra, o melhor pendente **desbloqueado**;
2. só nas barras que ficaram vazias, o fallback de sempre (qualquer pendente na barra) — que
   **nunca** pega um movimento empilhado, direta ou transitivamente, numa ação consumida por esta
   mesma reação. Um bloqueado cujo anterior a reação **não** consumiu ainda vale: um `repel` (só
   barra de ação) sobre uma cadeia movimento puro → movimento+ataque consome o combinado, e o que
   estiver empilhado nele segue a regra abaixo; o movimento puro fica.

Depois de consumir uma ação que tem movimentos empilhados:

- se a reação **vai para onde o consumido ia** (`move.position` igual por (col, row) — o teste de
  `sameMoveAsQueued`), os empilhados **sobrevivem**: o primeiro deles passa a apontar para o
  `stackedOn` do consumido (quase sempre nenhum — ele vira a cabeça). E a reação gasta **um**
  movimento da cadeia: um escape, que cobra as duas barras, não consome também o empilhado que
  sobreviveu, nem um combinado empilhado na cabeça pela barra de ação. Um sobrevivente nunca é
  cancelado;
- senão os empilhados são **cancelados**, pelo caminho do [`cancel_action`](#cancel_action):
  saem da fila, perdem as edições, são gravados em `cancelled_actions` (`cancelledBy` = quem
  reagiu; com o turno aberto, gravados no fechamento dele) e cada um ganha o seu
  [`action_cancelled`](#action_cancelled), ao mestre e a quem reagiu. Nenhuma penalidade além da
  Desvantagem da troca de hoje — a cascata não marca o personagem.

**Dispara:** [`reaction_attached`](#reaction_attached) (a quem reagiu e ao mestre; uma cópia só
quando quem reagiu é o mestre), então um [`action_cancelled`](#action_cancelled) por movimento
empilhado que caiu em cascata (D6, acima; nenhum na maioria das reações), depois
[`resolution_updated`](#resolution_updated) **só para o
mestre** — o turno está aberto, logo `isSettled: false`. A reação aparece em
`targets[].reaction` (com `opened: false`) e em `pendingReactions`. Por fim, um
[`bars_updated`](#bars_updated) **por destinatário**: o anexar cobra as barras, então o mestre
recebe o retrato novo; o jogador não recebe nada, porque a velocidade da reação **fica fora da
visão dele** até ela ser aberta (ou o turno fechar). **Não há broadcast**: a mesa não é avisada
de que alguém reagiu.

**Erros**

| `code` | Quando |
|---|---|
| `invalid_payload` | `"Não entendi o pedido da ação."` |
| `invalid_action` | `"reaction requires react_to_id"` |
| `invalid_action` | `"a reaction needs both reactToId and reactionKind; an action needs neither"` |
| `invalid_action` | `"Escolha o personagem que age."` |
| `invalid_action` | `reaction "X" must carry a dodge` / `a move` / `a repel`; `reaction kind "X" is not in the catalogue`; `reaction "X" must move with Y, not Z` (categoria de `move` errada — ver a matriz acima); `reaction "X" must not carry a move` (`move` presente numa reação que **não** desloca — `dodge`, `closedDodge` ou `nothing` — checagem de presença, distinta da de categoria acima). |
| `invalid_action` | `O contra-ataque exige só um ataque comum.` · `Só o contra-ataque leva um ataque.` |
| `match_not_started` | Sessão inexistente. |
| `move_blocked` | O caminho da peça até `move.position` cruza uma parede que bloqueia movimento. A recusa ocorre antes de rolar, cobrar barras ou substituir a reação padrão. Vale também para `enqueue_action` com `reactToId`. |
| `game_error` | `Esse personagem não é seu.` · `Não há turno neste round.` · `O turno já fechou, então não dá para reagir.` · `Só quem é alvo da ação aberta pode reagir a ela.` · `Essa reação não é para a ação atual.` · `Essa reação não está disponível para este golpe.` · `Não é possível contra-atacar agora.` · `Só é possível contra-atacar o autor da ação.` · `A finta só pode ser declarada como ação.` · `Esse personagem já reagiu à ação aberta.` (segundo `attach_reaction` do mesmo personagem para o mesmo `reactToId`, de qualquer tipo, aberta ou não — a reação padrão sentada não conta, ela é substituída. Recusado antes de rolar ou cobrar: a fila e as barras não mudam). |

### `open_next_action`

**Direção:** cliente → servidor. **Quem:** **só o mestre.** Qualquer outro recebe
`error` com `code: "forbidden"` e mensagem `Só o mestre pode fazer isso.`.

Sem payload (o que vier é ignorado):

```json
{ "type": "open_next_action", "payload": {} }
```

Fecha o turno sob a batuta (se houver), aplica o dano dele, e abre o próximo. Em **Race** o
escalonador escolhe (ele conhece as barras e o portão de elegibilidade); em **Free** sai a
ação de **maior velocidade rolada** — sem preço, média nem carry-over, a velocidade É a
ordem. Em empate de prioridade no disputado, a continuação de uma finta
vem primeiro. Nos demais empates vale a ordem de chegada.

**Dispara, nesta ordem:**

1. [`bars_updated`](#bars_updated) — por destinatário.
2. Se um turno fechou: persistência + [`turn_closed`](#turn_closed) — mesa — +
   [`resolution_updated`](#resolution_updated) **settled e projetado** do turno que acabou
   (é essa a resolução cujo dano foi aplicado de verdade).
3. Se nenhuma ação na fila consegue mais pagar o preço, a rodada acaba:
   [`round_closed`](#round_closed) — mesa — e **para por aí**. O fim da rodada e a rodada que
   nasce no lugar dela são gravados **antes** do aviso, na mesma transação do turno que este
   comando fechou (ou numa só deles, se nenhum turno fechou) — um comando do mestre, uma
   transação. **Uma rodada em que nenhum turno abriu não acaba**: sem turno aberto, sem turno
   fechando agora e `bars_updated.roundTurns == 0`, o comando é recusado com `game_error`
   `Ainda não há turno aberto neste round.` e nenhum turno abre (o mestre não roda o
   relógio de rodada vazia em rodada vazia). A recusa vale com a fila vazia ou se só
   restarem ações travadas. Na primeira abertura, se ninguém puder pagar, o servidor
   segue a ordem de prioridade e pula as ações com velocidade real abaixo de 1 em
   qualquer barra cobrada. A primeira que passar abre em dívida. O movimento imitado
   pela finta não cobra barra. Quem tiver saldo suficiente já pode abrir normalmente. O preço da barra **não** congela nessa recusa (ele só congela
   quando uma ação abre); o `bars_updated` do passo 1 sai mesmo assim, só que sem preço novo.
4. Senão: [`turn_opened`](#turn_opened) — mesa — e
   [`resolution_updated`](#resolution_updated) **master-only** do turno recém-aberto
   (`isSettled: false`).

> O passo 2 acontece **antes** do erro ser reportado, mesmo quando o `open` falha: um turno
> que já fechou e já aplicou dano precisa chegar à mesa de qualquer jeito. O passo 1 também sai
> em toda falha: um comando que falha ainda pode ter fechado o turno anterior. O preço, porém, só
> congela quando uma ação de fato abre. Se a visão do jogador não
> mudou, ele não recebe nada (ver "Entrega ao jogador" em [`bars_updated`](#bars_updated)).

**Erros:** `forbidden` · `match_not_started` · `game_error` (`A fila de ações está vazia.`,
`Essa ação não está mais na fila.`, `Ainda não há turno aberto neste round.`).

> O use case também recusa um chamador que não é o mestre (`user is not the match master`),
> mas por esta porta isso é inalcançável: `room.go` já recusou antes, com `forbidden`. Vale
> para toda mensagem master-only abaixo.

### `pull_action`

Se a finta que antecede a ação ainda estiver na fila, a tentativa de antecipar a
sucessora é recusada com “Abra primeiro a finta que antecede esta ação.” O turno
atual continua aberto. Depois que a finta abrir, o mestre pode antecipar a
continuação. A prévia de ordem usa a Visão passiva disponível. Quando a Visão
exigir dados ainda não rolados, a prévia assume diferença zero até a abertura.
Uma edição de Finta ou de Visão pode atualizar `action_queued` e `bars_updated`.

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

Abre uma ação específica **fora de ordem**. Antecipar é prerrogativa do mestre: diferente de
`open_next_action`, isto **não passa pelo portão de elegibilidade** do escalonador.

```json
{ "type": "pull_action", "payload": { "actionId": "33333333-3333-4333-8333-333333333333" } }
```

> **`actionId` só pode ser aprendido por [`action_queued`](#action_queued)**, que é
> master-only. Não existe outra superfície que nomeie o ID de uma ação enfileirada — a fila
> é secreta. Um ID que o cliente não consegue aprender é uma operação que o cliente não
> consegue invocar; `action_queued` existe exatamente para fechar esse buraco.

**Dispara** os passos 1, 2 e 4 de `open_next_action` no sucesso. Uma recusa envia apenas
`error` ao solicitante. Se o fechamento válido cancelar a própria ação (morte, atordoamento
ou Preso), há cancelamento e fechamento sem erro nem abertura. Espere nova ordem do mestre.
Só uma abertura congela o preço.
**Nunca** fecha a rodada — `round_closed` só sai de `open_next_action`.

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para antecipar a ação."`) ·
`match_not_started` · `game_error` (`Essa ação não está mais na fila.`) · `game_error`
(`Abra antes o movimento de que este depende.`).

> **`Abra antes o movimento de que este depende.`** (2026-11-06, D4): a ação é um
> [movimento empilhado](#movimentos-empilhados) num movimento do mesmo personagem que ainda está
> na fila. O segundo movimento nunca acontece antes do primeiro — puxe o primeiro. A recusa vem
> **antes de tudo**: o turno aberto não fecha, nenhum preço congela, a fila não muda.

> O `game_error` `Essa ação não está mais na fila.` também ocorre quando o dono da ação a
> [cancelou](#cancel_action) no meio-tempo; o mestre fica sabendo por
> [`action_cancelled`](#action_cancelled).

### `cancel_action`

**Direção:** cliente → servidor. **Quem:** qualquer cliente da partida; a autorização é **por
ação**: cada um cancela só o que declarou — o jogador as ações dos personagens dele, o mestre as
dos NPCs (o mesmo critério de [`enqueue_action`](#enqueue_action)). O mestre cancelar a ação de
um jogador **não existe**.

Tira da fila uma ação **ainda pendente**, antes de abrir.

```json
{ "type": "cancel_action", "payload": { "actionId": "33333333-3333-4333-8333-333333333333" } }
```

O `actionId` é o que o cliente já conhece: o jogador, pelo [`action_enqueued`](#action_enqueued)
(ou pelo `match_full_state.ownQueue`); o mestre, pelo [`action_queued`](#action_queued) (ou pelo
`match_full_state.queue`).

**Dispara, nesta ordem:** [`action_cancelled`](#action_cancelled) (o mestre, depois quem pediu)
→ [`bars_updated`](#bars_updated) (por destinatário; o mestre já sem a ação na ordem projetada).

**Cancelar um movimento cancela o que está empilhado nele** (2026-11-06, D5): os
[movimentos empilhados](#movimentos-empilhados) depois dele saem junto, transitivamente. Cancelar o
do meio de três leva o terceiro e deixa o primeiro. Cada um passa pelo caminho de sempre — sai da
fila, perde as edições do mestre, é gravado em `cancelled_actions` (`cancelledBy` = quem pediu o
primeiro) — e ganha o **seu** `action_cancelled`, ao mestre e a quem pediu, **em ordem de cadeia**
(o pedido primeiro); depois **um** `bars_updated`. A Desvantagem de troca é uma marca só, do mesmo
personagem. O front avisa antes de confirmar quais movimentos vão junto.

**Só ação ainda na fila.** A ação que já abriu é o turno — não se cancela. Uma ação consumida por
uma reação já saiu da fila — também não.

**A ação cancelada fica registrada** (tabela `cancelled_actions`, não `actions` — ela nunca teve
turno): a ação inteira como estava na fila, quem cancelou, a cena, a rodada e o turno aberto no
instante (nenhum, se não havia). O `GET /history` só a entrega ao mestre e ao dono do ator,
Escondido ou não; ver `match-history.md`. **Quando grava** é a regra das master actions: sem turno aberto,
na hora; com turno aberto, junto com o fechamento desse turno, na mesma transação — um reinício no
meio do turno a perde com o turno, de propósito. Nada disso vai ao wire agora.

**Nada é devolvido, nada fecha:**
- A fila vive só em memória; a ação só vira linha em `actions` quando o turno dela fecha.
- A velocidade só é cobrada quando a ação abre, então uma ação na fila ainda não pagou nada:
  **nada é devolvido nas barras**. Um preço da rodada que já foi congelado **continua congelado**
  (a mesma regra de uma ação mais lenta que chega depois do congelamento).
- Cancelar **não fecha a rodada** — só `open_next_action` fecha (`round_closed`).

**Cancelar marca o personagem com a Desvantagem de troca, até o fim da rodada** (só no regime
`Race`; em `Free` ninguém é marcado e uma marca feita em `Race` é ignorada enquanto o regime for `Free`, voltando a valer se o mestre retornar a `Race` na mesma rodada). Cancelar é trocar de ação: dali em
diante, na mesma rodada, tudo que ele declarar ([`enqueue_action`](#enqueue_action)) e toda reação
dele que cobra barra (repelir, os três escapes) deriva a velocidade com Desvantagem
(`systemBias: -1`, o mesmo campo que a troca de uma reação já grava): o `actionSpeed` (quando a ação o tem), o
`moveSpeed` quando a ação ou a reação move. **Não piora** o acerto, a esquiva, a defesa nem o
dano. Não acumula: marca e consumo numa mesma reação são uma Desvantagem só; esquiva, esquiva
fechada e "não fazer nada" não rolam velocidade e seguem sem custo. As ações que ele já tinha na
fila não são re-derivadas, e a marca morre com a rodada. O perdão é do mestre, pelas alavancas de
sempre (`pull_action`, deixar acontecer).

**Erros:**

| `code` | Quando |
|---|---|
| `invalid_payload` (`"Não entendi o pedido para cancelar a ação."`) | payload não parseia, ou `actionId` ausente/nulo |
| `match_not_started` | sala sem sessão |
| `game_error` (`Essa ação não está mais na fila.`) | a ação não está na fila: já abriu, foi consumida por uma reação, já foi cancelada, ou nunca existiu |
| `game_error` (`Essa ação não é sua.`) | a ação é de um personagem que não é de quem pediu |
| `game_error` (`Você não participa desta partida.`) | quem pediu não participa da partida — **inclui o mestre pedindo a ação de um jogador** (o mestre não é participante; é a mesma resposta que `enqueue_action` daria) |

A ordem de checagem é "existe na fila" → "é de quem pediu". Um id que não está na fila responde
`Essa ação não está mais na fila.` para qualquer um: não vaza a existência da ação de outro (a fila é
secreta). Uma ação de outro personagem que **está** na fila responde o erro de autorização.

### `open_reaction`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

Passa o microfone para uma reação já anexada — a padrão sentada inclusive: um personagem pode
esquivar de muitos jeitos, e se isso merece a palavra é decisão do mestre. **A ordem em que o
mestre abre as reações é poder de mestre e muda o resultado**: a cadeia anda primeiro pelas
abertas, na ordem em que ele abriu, e depois pelos demais alvos, na ordem de `targetId`, **cada
um com a reação anexada a ele, aberta ou não** (corrigido em 2026-10-12: até então uma reação
não aberta era ignorada e o alvo levava as passivas, embora ela já tivesse cobrado as barras).

A ordem dos contra-ataques é a de abertura dos golpes, seguida pela de chegada
dos que o mestre não abriu. A ordem das defesas não troca a dos golpes.

**`nothing` nunca precisa ser aberto.** "Não fiz nada" não tem narração — a mesa já vê na
resolução —, então ele entra na cadeia sem ser aberto e não segura o
[`close_turn`](#close_turn). Mas **pode** ser aberto, como qualquer reação: abrir é também onde
ele colide, e posicioná-lo (antes de um aparo, por exemplo, para o golpe pegá-lo cheio) é a
ferramenta do mestre para controlar o tempo dessa escolha.

```json
{ "type": "open_reaction", "payload": { "reactionId": "44444444-4444-4444-8444-444444444444" } }
```

> **`reactionId` vem de `resolution_updated.pendingReactions[].reactionId`** (master-only),
> ou de `close_turn_refused.pendingReactions[]`. Uma reação já aberta aparece em
> `targets[].reaction.reactionId`. No contra-ataque, veja também
> `counterattacks[].actionId` e `counterattacks[].result.reaction.reactionId`.

Abrir **não cobra nada**: as barras foram debitadas no *attach*, justamente para que narrar
não mova número.

**Dispara:** [`reaction_opened`](#reaction_opened) à **mesa**, **projetado por destinatário**
(de quem é a vez de narrar, e com o quê, é público; os números não), [`resolution_updated`](#resolution_updated) **master-only** (o cálculo continua
sendo do mestre — o turno ainda está aberto) e [`bars_updated`](#bars_updated) **por
destinatário**: abrir torna pública a velocidade da reação, então a barra do jogador passa a
incluí-la (o saldo dele pode pular — ver o contrato). **Nunca** um
[`piece_moved`](#piece_moved-servidor): abrir uma fuga mostra a intenção, e a peça dela só anda
no fechamento do turno — ver abaixo.

#### Uma fuga só escapa se a esquiva E o movimento passarem — e a peça espera o fechamento

As três fugas (`escape`, `escapeGuard`, `closedEscape`) são as únicas reações com `Move` —
[`attach_reaction`](#attach_reaction) recusa qualquer outro `reactionKind` que tente carregar
um. **Toda reação tem uma CD, e ela é a ação que está sendo movida contra quem reage: o teste
de acerto do atacante** — o mesmo número contra o qual todo teste defensivo do turno já é
lido, e que chega ao mestre como `action.total` em
[`resolution_updated`](#resolution_updated). **Nada é rolado a mais para isso:** o acerto já
existe, e o lado de quem foge é a esquiva e a velocidade que já foram derivadas quando a reação
chegou.

Uma fuga é uma esquiva que se move, e o movimento é um teste **próprio** contra a MESMA CD. A
regra é **uma só**, para as três fugas e para as duas categorias:

- **esquiva passa** quando `reaction.total` `>=` acerto do atacante;
- **movimento passa** quando a velocidade derivada do movimento — o `Accelerate` rolado no
  `Dash`, o `Brake` lido passivo no `Shift` — `>=` acerto do atacante;
- **escapou** = **as duas** passaram. Só então o golpe não pega (`avoided: true`). Falhar em
  qualquer uma é não escapar, e o golpe é lido como se o alvo tivesse ficado: o `escapeGuard`
  ainda cai para a defesa; `escape` e `closedEscape` tomam o golpe inteiro.

O veredito viaja em [`resolution_updated`](#resolution_updated), em `targets[].escape`
(`escaped`, `movePassed`, `dodgePassed`, `awaitsMaster`, `landing`) — master-only enquanto o
turno está aberto, como o resto da resolução; projetado para todos depois que fecha.

**Como qualquer fuga pode falhar, nenhuma desloca na abertura** — nem a de `Shift`, que antes
pisava ali por não rolar nada. `open_reaction` mostra a intenção; a peça anda no
**fechamento do turno**, igual pelos três verbos que fecham (ver [`close_turn`](#close_turn)):

| No fechamento, a fuga... | A peça |
|---|---|
| **escapou** | vai ao **destino** pedido (`move.position`) |
| **falhou**, e o mestre escolheu onde ela caiu ([`edit_action`](#edit_action) `escapeLanding`) | vai para **onde o mestre escolheu** |
| **falhou**, sem escolha | **fica** onde estava |

Onde uma fuga que falhou vai parar **ainda não é regra do motor** — é parte do desenho da
colisão, que não existe. Até existir, quem decide é o mestre, como parte de resolver o turno
(não é um arrasto). O servidor não inventa posição intermediária.

> **Regra conhecida, ainda não implementada:** o movimento **soma** à esquiva, o que torna
> escapar mais fácil que esquivar parado. Entra com o desenho da colisão, antes das duas
> comparações acima.

O fechamento lê o veredito `escape` da própria resolução, que só existe para os `reactionKind`
com `Displaces()` — uma segunda checagem, redundante com a recusa do `attach_reaction`, para o
caso de um `Move` chegar a outra reação por qualquer outro caminho.

- **Um ator sem peça no tabuleiro é no-op silencioso**, como no lado da ação: nada é emitido,
  nenhum erro sai.
- **`Z` e o `Kind` do slot** (quadrado/hex) são **preservados**, pela mesma razão documentada em
  [`piece_moved`](#piece_moved-servidor) para o movimento de ação — no destino e na queda
  escolhida pelo mestre. É o mesmo `applyMove` da ação do turno, não um segundo caminho.
- O servidor confere a parede quando recebe o destino da fuga ou a queda escolhida pelo
  mestre. O fechamento aplica o resultado sem repetir a conferência.

⚠️ **O movimento de uma AÇÃO não mudou.** Uma ação não tem CD vindo contra ela; a peça dela
desloca **na abertura do turno**, qualquer que seja a categoria — a posição não pode esperar,
porque as reações seguintes dependem de onde a peça está.

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para abrir a reação."`) ·
`match_not_started` · `game_error` (`Não há turno neste round.`,
`O turno já fechou, então não dá para reagir.`, `Essa reação não está no turno atual.`).

### `edit_action`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

Edita a ação do turno aberto, uma das reações dela (a padrão sentada inclusive, aberta ou não),
ou **uma ação que ainda está na fila** (2026-10-12; ver abaixo). Toda seção é opcional e
independente — mande só o que muda.

- **`skills` e `targetIds` substituem a lista inteira**: não há merge parcial, porque o wire não
  tem identidade por entrada. A Evasão obrigatória de `closedDodge` e `closedEscape`
  permanece mesmo com `skills: []`. Uma perícia mantida conserva seus dados e a condição
  anterior, salvo edição explícita em `conditions`. Se o nome se repetir, vale a primeira ocorrência.
- **A ação editada é a ação** (PO, 2026-12-14): alvos editados no turno aberto mudam a ação viva,
  e o jogador que recarrega já os recebe no `openTurn.action` do `match_full_state`, antes do
  fechamento. Uma reação aberta de um alvo removido fica no registro, mas não
  participa do golpe, da transmissão do dano nem do retorno. Se a reação padrão
  sair e o alvo voltar no mesmo turno, a nova padrão reaproveita os dados de
  Defesa do alvo e descarta as condições da reação retirada. Na fila, o
  servidor recusa `targetIds` numa ação ainda não aberta.
- **Surpresa ao trocar os alvos.** Se o golpe abriu com teste de surpresa,
  cada ficha nova em `targetIds` testa uma vez contra a Furtividade da abertura,
  inclusive se o golpe já retirou Escondido. O mestre recebe o
  [relatório atualizado](match-skill-tests.md#perception_updated) e o jogador
  recebe as opções de reação. Com `keep`, o sucesso só libera o atacante se a
  tentativa original ainda estiver vigente. Reordenar, retirar ou recolocar
  uma ficha já testada conserva a leitura e não concede a permissão de novo.
- **`conditions` se aplica por rolagem.** Cada entrada nomeia uma rolagem (`field` ou
  `skillName`) e substitui a condição **daquela** rolagem; as rolagens que não aparecem ficam
  como estão.
- **Uma entrada zerada limpa.** `bias`, `modifier` e `description` ausentes ou zero/vazios
  (`{ "field": "hit" }`) devolvem a rolagem a "sem condição" — e, se a edição anterior tinha sido
  capturada, apagam a captura: é assim que o mestre **cancela** uma edição. Não há verbo de
  confirmação nem de cancelamento.

```json
{
  "type": "edit_action",
  "payload": {
    "actionId": "33333333-3333-4333-8333-333333333333",
    "conditions": [
      { "field": "hit", "bias": -1, "modifier": -2, "description": "escuridao" },
      { "skillName": "Accuracy", "bias": 1 }
    ],
    "skills": [ { "skillName": "Accuracy", "difficulty": 15 } ],
    "targetIds": ["22222222-2222-4222-8222-222222222222"]
  }
}
```

| Campo | Notas |
|---|---|
| `actionId` | Ausente ou zero = **a ação própria do turno**. Senão, o ID de uma reação anexada ou de uma ação na fila (`action_queued.actionId`). |
| `conditions[].field` | `speed` · `hit` · `damage` · `dodge` · `defense` · `repel` · `feint` · `moveSpeed`. |
| `conditions[].skillName` | **Alternativa** a `field`, nomeando uma entrada de `skills`. Mandar os dois é erro. |
| `bias` | **Níveis** de vantagem (positivo) ou desvantagem (negativo) nos dados, inteiro; teto técnico de 10 níveis por teste (acima disso lê como 10). Cada nível acrescenta **um dado**; **não** é somado ao total — ver [O teste de dados](#o-teste-de-dados-vantagem-desvantagem-e-crítico). O que vale é o viés **líquido**: o do mestre, o do sistema (troca de reação), o do ledger e o dos efeitos de status somam e se cancelam nível a nível. **Recusado no dano** (`field: "damage"`): o dano rola um conjunto só de dados, não há o que escolher — `game_error` `O dano não aceita vantagem nem desvantagem.`. O `modifier` no dano soma ao dano bruto (piso zero) e vale para toda a cadeia de alvos. |
| `modifier` | Ajuste plano no total. |
| `damageSkill` | **Removido (2026-11-27).** O tipo de ataque determina a perícia do dano. Um `edit_action` que ainda mande a chave é **recusado inteiro** (`error` `invalid_payload`, `A perícia que mede o dano não pode ser trocada.`) — nada do resto do payload é aplicado. Para ler qual perícia mediu, use `resolution_updated.damageSkill` / `action_queued.damageSkill` (somente leitura). |
| `escapeLanding.position` | Onde a peça de uma **fuga que falhar** vai parar — ver abaixo. `null` limpa. |

> **O que cada rolagem muda com o turno aberto.**
>
> | `field` / `skillName` | Onde | Muda o desfecho? | Leitura |
> |---|---|---|---|
> | `hit` | a ação | sim — o golpe é um só, vale para todos os alvos | rolada |
> | `damage` | a ação | sim — só o `modifier` (soma ao dano bruto, piso zero, vale para a cadeia); `bias` é recusado | — |
> | `dodge` | reação de esquiva/fuga | sim | rolada |
> | `dodge` | reação `default` | sim — é a esquiva por reflexo | **passiva** |
> | `defense` | reação `default`, `dodge`, `closedDodge`, `escapeGuard` | sim — é a **defesa padrão** atrás da reação | **passiva** |
> | `repel` | reação `repel` | sim | rolada |
> | `defense` | a ação própria | **não** — é o componente `Defense` que o jogador declarou, e a resolução nunca o lê; aceito e guardado, não muda nada (sem `Defense` declarado: recusado, `Esse teste não existe nessa ação.`) | — |
> | `defense` | reação `escape`, `closedEscape`, `repel`, `nothing` | — | recusado, `Esse teste não existe nessa ação.`: a reação desiste da defesa padrão, a menos que tenha declarado um `Defense` |
> | `moveSpeed` | reação de fuga | sim — decide se a fuga escapa | rolada no `escape`/`escapeGuard` (Dash); **passiva** no `closedEscape` (Shift) |
> | `skillName: "Evasion"` | reação fechada | sim — entra na esquiva fechada e na reserva | rolada |
> | `speed` | qualquer | sim para o saldo do repelir, preservando a média paga | passiva fora do regime Race |
> | `moveSpeed` | a ação | **não** — a peça já andou na abertura, e nada testa contra o movimento de uma ação | — |
> | `feint` | a finta | **sim**, mesmo teste de `speed` | velocidade e leitura do alvo |
> | outro `skillName` | qualquer | **não** — edita o legado `skills[]`. Para mudar um teste da corrente, use [`edit_chain_test`](match-skill-tests.md#164-os-quatro-comandos-do-mestre) | — |
>
> Tudo é aceito e guardado — a regra pode crescer; a tela é que esconde o que não muda nada.
>
> **Viés numa leitura passiva a torna rolada.** Uma leitura passiva usa o valor base do conjunto
> de dados (11 no 2D10). Quando o viés **líquido** não é zero — o do mestre, o do sistema, o do
> ledger ou o de um efeito de status —, ela passa a ser rolada: cai o conjunto **mais um dado por
> nível**, o par mantido (vantagem: os 2 melhores; desvantagem: os 2 piores) é comparado com o valor
> base, e a vantagem fica com o **melhor dos dois**, a desvantagem com o **pior** (empate fica com a
> base). Os dados caem **na primeira vez** que um viés os pede e nunca mais: tirar e repor o viés lê
> os mesmos dados; um viés que cresce tira só os que faltam. Na resolução, a leitura segue
> `passive`, e `dice` traz os dados que caíram. Vale para toda leitura passiva: a esquiva e a
> defesa da reação `default`, a defesa padrão atrás das outras, o `moveSpeed` do `closedEscape`
> (Shift) e a `speed` fora do Race. Um efeito que deixa a defesa padrão **só rolada** (Guarda
> aberta) a faz rolar mesmo sem viés.

**`escapeLanding` — a queda da fuga que falha é do mestre.** O motor não tem regra para onde
uma fuga que falhou vai parar (ver [`open_reaction`](#open_reaction)); o mestre decide, por esta
mesma superfície de edição. `actionId` nomeia a **reação de fuga**:

```json
{ "type": "edit_action", "payload": { "actionId": "44444444-4444-4444-8444-444444444444", "escapeLanding": { "position": [5, 2, 0] } } }
```

```json
{ "type": "edit_action", "payload": { "actionId": "44444444-4444-4444-8444-444444444444", "escapeLanding": { "position": null } } }
```

- `position` é uma posição de grade, na mesma forma de `move.position` (`[col, row, z]`; em
  hex, axial `[q, r, z]`). O `z` não muda a altura da peça, como em todo `piece_moved`.
  **`null` limpa** a escolha (chave ausente dentro de `escapeLanding` vale o mesmo): a fuga que
  falhar volta a ficar onde estava.
- Vale só para uma **reação de fuga do turno aberto** (`escape`, `escapeGuard`,
  `closedEscape`) — anexada, aberta ou não — e para uma posição **dentro da grade** (quando o
  tabuleiro tem dimensões; em hex, a coluna é `q + floor(r/2)`, como no front).
- Se o caminho da peça até `escapeLanding.position` cruzar uma parede que bloqueia movimento,
  o mestre recebe `move_blocked`. A edição inteira é recusada e a escolha anterior permanece.
  Limpar a escolha com `null` dispensa a conferência.
- Pode ser escolhida **a qualquer momento com o turno aberto**, esteja a fuga passando ou
  falhando agora: ela pode passar a falhar (ou a passar) quando o mestre abre outras reações ou
  edita uma leitura. **Só é usada se, no fechamento, a fuga falhou** — uma fuga que escapa vai
  ao destino, qualquer que seja a escolha guardada, e a resolução só mostra `landing` enquanto a
  fuga está falhando.
- É uma seção como as outras: pode vir **sozinha** ou junto de `conditions`/`skills`/`targetIds`,
  e aí valem as duas. **Tudo é validado antes de qualquer mutação**: uma `escapeLanding` recusada
  não deixa a condição do mesmo payload aplicada.
- Volta [`action_edited`](#action_edited) e o [`resolution_updated`](#resolution_updated)
  recomputado, com `targets[].escape.landing` preenchido (e `awaitsMaster: false`).

A edição **não re-rola nada**. Os dados já caíram; `bias` só muda **quantos** deles o teste lê — a
única exceção é um viés que cresce e pede dados que ainda não caíram (a primeira vez numa leitura
passiva, ou um nível a mais): só os que faltam são tirados, uma vez, e ficam. Quem tira os dados é
sempre o servidor, **dentro do comando que mudou o viés** (a edição, a abertura do turno, a mudança de
efeito de status), nunca numa leitura.

**Editar uma ação na fila.** Com `actionId` de uma ação que está na fila (com ou sem turno
aberto), a edição pousa nela e vai junto quando ela abrir: as capturas ficam guardadas até o
fechamento do turno dela. Vale `conditions`; **`targetIds` e `skills` são
recusados** (`game_error` `Uma ação na fila só aceita mudar as condições.`), porque
os dois chegam ao dono antes do fechamento (o corte `Declaration` do `ownQueue` leva os alvos e
os nomes das perícias, e o `turn_opened` leva a ação no corte `Opened`). **Editar a `speed` (ou o
`moveSpeed`) reordena a fila**: o escalonador lê a velocidade na hora de escolher. Numa rodada
Race, o preço que já congelou não se mexe — uma velocidade editada abaixo dele fica para a
próxima rodada, a mesma regra de uma ação lenta que chega depois do congelamento. **O dono não vê
edição nenhuma**: o `ownQueue` não leva número nem condição. A ordem é do mestre (o jogador recebe `order: []`) —
`bars_updated` (do mestre) mostra a chave mudando, não o porquê. Se a ação **sair sem abrir** — cancelada
pelo dono ou consumida por uma reação —, as edições saem com ela: os originais são restaurados
(o `cancelled_actions` grava a ação como o dono a declarou) e as capturas são descartadas.
Toda condição é **validada antes de qualquer mutação** — uma edição que falha no meio não
deixa `targetIds` ou `skills` já alterados.

**Dispara:** [`action_edited`](#action_edited) **só para o mestre** e
[`resolution_updated`](#resolution_updated) recomputado. Numa ação **na fila**: `action_edited`
(com `turnId` zero), o [`action_queued`](#action_queued) que a redescreve ao mestre — com
`conditions` — e [`bars_updated`](#bars_updated) (por destinatário); nenhum
`resolution_updated`.

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para editar a ação."`) ·
`invalid_action` (`condition field "X" is not recognized`, perícia desconhecida) ·
`match_not_started` · `game_error` (`Não há turno ativo neste round.`,
`Essa ação não está no turno aberto.`,
`Esse teste não existe nessa ação.`,
`Escolha o campo ou a perícia do teste, não os dois.`,
`O pouso só vale para uma fuga no turno aberto.`,
`Esse pouso fica fora do mapa.`, `O dano não aceita vantagem nem desvantagem.`,
`Essa ação não tem ataque, então não há dano para medir.`,
`Uma ação na fila só aceita mudar as condições.`).

### O teste de dados: vantagem, desvantagem e crítico

Regras da fase 2 (spec §16.4 itens 28–32). O servidor lê tudo isto; o front só mostra os números.

**Dados.** O conjunto da partida (2D10 ou D20) cai **uma vez**, quando a ação ou a reação
chega. Cada **nível** de vantagem ou desvantagem acrescenta **um dado extra** do mesmo tipo
(`attempts.extra`, na ordem em que caíram). O resultado **mantém** o tamanho do conjunto: com
vantagem, os maiores do monte; com desvantagem, os menores (no D20, um dado). Os níveis de todas as
origens somam e **se cancelam um a um**. Os números **somam**: a penalidade de um efeito e o
`modifier` do mestre vão ao total, não aos dados. Um teste **passivo** com N níveis rola 2+N dados
(no 2D10) e compara o par mantido com o valor base. O teto é de 10 níveis por teste.

**Forma no fio** (`rollCheck`, em `action_queued`, `turn_opened`, `reaction_opened`, `match_full_state`):

```json
{ "skillName": "Accuracy", "skillValue": 14, "attempts": { "primary": [6, 8], "extra": [9] }, "result": 23 }
```

| Campo | O que é |
|---|---|
| `attempts.primary` | o conjunto, rolado uma vez. |
| `attempts.extra` | os extras de vantagem/desvantagem (**substitui o antigo `secondary`**, que não existe mais; linhas gravadas antes leem sem extras). Ausente = nenhum caiu. Pode ter **mais** dados do que o viés atual lê: um viés que baixa só deixa de ler os últimos. |
| `result` | o total derivado: dados mantidos + `skillValue` + modificadores, **já com o crítico**. Presente nas velocidades **e agora também em `skills[].rollCheck`** (com condição do mestre e efeitos de status, no chegar e a cada edição/mudança de status). Nada lê o `skills[].result` para decidir desfecho ainda. Segue o corte de números do nível (`Full` apenas): o jogador não o vê enquanto o turno está aberto, como os demais números. |

**Crítico.** Lido **nos dados mantidos** (todos na face máxima = crítico; todos em 1 = falha
crítica), em **qualquer** teste que rola dados (não nos passivos que ficaram na base). O total vira
`(dados + valor do teste + todo número somado) × 2` no crítico e esse mesmo valor `÷ 2` (piso
verdadeiro, inclusive nos negativos) na falha crítica. `isCritical`/`isCriticalFailure` e o `total`
já vêm com a regra aplicada: **não reaplique**. Um acerto **crítico** dobra também o **dano final**
de cada alvo (depois de toda redução; zero continua zero) e o dano a uma parede
([`criticalDamage`](#resolution_updated), `walls[].effectiveDamage`).

**Falha automática.** Um efeito de status (sentido anulado, Atordoado, Inconsciente, Morto)
faz o teste falhar **sem rolar**: `total` 0, sem dados, sem crítico, `autoFailed: true`
([`resolution_updated`](#resolution_updated) `action.autoFailed`).

### `close_turn`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

Encerra o turno aberto de propósito, **sem abrir o próximo**. É o que torna "fechado e nada
aberto" um estado em que o mestre pode ficar.

```json
{ "type": "close_turn", "payload": {} }
```

```json
{ "type": "close_turn", "payload": { "confirm": true } }
```

**O diálogo de confirmação é do SERVIDOR.** Se existir alguma reação **que um jogador mandou e
não foi aberta**, um `close_turn` sem `confirm` **não fecha nada** e devolve
[`close_turn_refused`](#close_turn_refused) com a lista de quem ficou sem narrar. O retry é
a **mesma mensagem com `confirm: true`**.

> O que se confirma não é o cálculo — a reação não aberta entra na colisão de qualquer jeito
> — é o **momento de narrar**, que ela vai perder. Um cliente que manda `confirm: true`
> sempre não burla nada: sem pendência, não há o que confirmar.
>
> **Não seguram o fechamento:** a reação padrão **sentada** (ninguém a mandou, ninguém espera
> para narrá-la — o mestre ainda pode abri-la) e o `nothing` (não tem o que narrar). Uma `default`
> que o jogador **declarou** segura, como qualquer reação mandada.

Fechar um turno **não fecha a rodada**. Só `open_next_action` detecta que nenhuma ação na fila
consegue mais pagar o preço — o que acaba a rodada.

**Dispara** (no caminho que de fato fecha):

1. [`piece_moved`](#piece_moved-servidor), **um por fuga cuja peça sai do lugar** — a que
   escapou, ou a que falhou com queda escolhida pelo mestre. Ver abaixo.
2. Persistência do turno (ação, reações, overrides, resolução liquidada).
3. [`turn_closed`](#turn_closed) — mesa.
4. [`resolution_updated`](#resolution_updated) **settled e projetado por destinatário**.
5. [`bars_updated`](#bars_updated) — por destinatário.

#### O fechamento é onde a peça de toda fuga é decidida

Nenhuma fuga deslocou na abertura (ver [`open_reaction`](#open_reaction)). É aqui que o
servidor aplica o veredito da resolução liquidada — o mesmo `targets[].escape` que a mesa lê:

- **escapou** (esquiva e movimento `>=` acerto) → sai um
  [`piece_moved`](#piece_moved-servidor) para o slot pedido;
- **falhou, com [`escapeLanding`](#edit_action)** → sai um `piece_moved` para onde o mestre
  escolheu;
- **falhou, sem escolha** (`awaitsMaster: true`) → **nada sai**. A peça fica onde estava.

O `piece_moved` tem o mesmo gate de campo de visão e sai **antes** do
[`turn_closed`](#turn_closed) — a mesa não pode ver o turno acabar com a peça no slot velho.

⚠️ **Os três verbos que fecham um turno decidem isso igual.** `close_turn` é o explícito;
[`open_next_action`](#open_next_action) e [`pull_action`](#pull_action) também fecham o turno
aberto a caminho de abrir o próximo, e **os três** aplicam o desfecho das fugas. Um escape
cujo resultado dependesse de qual verbo o mestre usou seria bug, não regra. (Nesses dois o
`piece_moved` sai antes da persistência e antes do [`turn_opened`](#turn_opened) do próximo
turno, e o [`turn_closed`](#turn_closed) sai igual ao do `close_turn` — pela mesma razão.)

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para fechar o turno."`) ·
`match_not_started` · `game_error` (`Não há turno aberto para fechar.`).

### `change_round_mode`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

```json
{ "type": "change_round_mode", "payload": { "mode": "Race" } }
```

`mode` ∈ `Free` | `Race`. **Free** não tem preço, média nem carry-over: a velocidade rolada
é a ordem e nada tranca. **Race** é o regime com economia de barras.

O mestre pode trocar de regime no meio do round, **só entre turnos**. Com turno aberto, até
repetir o regime atual é recusado. Só o mestre recebe o erro. O turno e a prévia continuam como
estavam, sem `resolution_updated`, mudança de barras, alteração no relógio ou evento no histórico.

**Front.** Desabilite o botão de trocar regime enquanto houver turno aberto. Acompanhe
[`turn_opened`](#turn_opened) e [`turn_closed`](#turn_closed). `open_next_action` e `pull_action`
podem fechar um turno e abrir outro no mesmo comando. Na reconexão, confira também
[`match_full_state.openTurn`](#match_full_state).

O regime que a mesa recebe de volta é **lido da sessão**, não ecoado do pedido.

**Dispara:** [`round_mode_changed`](#round_mode_changed) (mesa) e
[`bars_updated`](#bars_updated) (por destinatário).

**Fim da batalha.** De `Race` para `Free` (só essa transição), o servidor tira toda Guarda aberta
(`openGuard`) da mesa e manda o `status_effects_updated` de cada personagem que a perdeu, por
destinatário (pista direta). Não há garantia de ordem entre o `round_mode_changed` (pista de
difusão) e o `status_effects_updated` (pista direta). O servidor grava a saída fora de turno,
sem desfazer as consequências da Guarda aberta. Ver
[match-status-effects.md, "Fim da batalha"](match-status-effects.md#fim-da-batalha-guarda-aberta-sai).

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para trocar o regime do round."`) ·
`match_not_started` · [`clock_not_set`](match-clock.md#6-catálogo-de-erros) · `game_error`
(`Feche o turno aberto antes de trocar o regime do round.` ou `O modo do round deve ser livre ou corrida.`).

### `change_scene`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

```json
{
  "type": "change_scene",
  "payload": { "category": "battle", "briefInitialDescription": "Arena" }
}
```

⚠️ **`category` é minúscula.** `enum.SceneCategory` vale `"battle"` ou `"roleplay"`.
**O servidor valida**: `enum.SceneCategoryFrom` compara a string contra a lista exata do enum
(`internal/domain/entity/enum/scene_category.go`), no mesmo padrão de `SkillNameFrom`/
`WeaponNameFrom` — comparação exata, sem normalização de caixa. Mandar `"Battle"` devolve
`invalid_action` em vez de criar uma cena cuja categoria não bate com nenhum dos dois valores.
(`roundMode`, ao contrário, é capitalizado: `"Free"`/`"Race"`.)

Fecha cena e rodada correntes e abre uma cena nova com a primeira rodada dentro. **A primeira
rodada da cena nova nasce sempre no regime `Free`** (`MatchSession.ChangeScene` →
`round.NewRound(enum.Free)`), qualquer que fosse o regime da anterior, e **nenhum
`round_mode_changed` é enviado** por isso: ao receber `scene_changed`, o cliente volta o regime
para `Free` por conta própria.

**Dispara:** [`scene_changed`](#scene_changed) — mesa — e [`bars_updated`](#bars_updated) — por
destinatário: a rodada nova não tem preço nem turno. Os dois viajam em pistas diferentes, sem
ordem garantida entre eles.

**Campos novos (relógio da história):** `briefFinalDescription?`, `storyAt?` (naïve) e
`confirmLongSkip?` — semântica, ordem das mensagens (`scene_changed` → `clock_changed` pause →
`clock_changed` scene) e erros em [`match-clock.md`](match-clock.md#change_scene-campos-novos).

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para trocar de cena."`; também
`briefFinalDescription` > 255 e `storyAt` malformado) ·
`invalid_action` (`"Valor inválido para categoria de cena."` — `category` fora de
`"battle"`/`"roleplay"`) · `match_not_started` · `clock_not_set` · `clock_below_limit` ·
`clock_long_skip_unconfirmed` ·
`game_error` (`Feche o turno aberto antes de encerrar o round.`).

### `enqueue_master_action`

`move.forced` identifica o [empurrão](match-status-effects.md#leitores-de-escondido-e-empurrão).
Quem perde a peça de vista recebe `piece_removed`. A sala fixa a nova lista antes de
enviar o destino do movimento, inclusive quando uma fuga frustrada muda a casa no fechamento.

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

```json
{
  "type": "enqueue_master_action",
  "payload": {
    "targetIds": ["22222222-2222-4222-8222-222222222222"],
    "skills": [ { "skillName": "Accuracy" } ],
    "actionSpeed": { "skillName": "Legerity" }
  }
}
```

Os campos são `targetIds`, `skills`, `actionSpeed`, `move`, `remove`, `interact`. **Não há
`attack`** (B9, spec §2, decisão fechada com o dono do produto): o mestre ataca pelo NPC, com
[`enqueue_action`](#enqueue_action) — um `attack` aqui é recusado, sempre, com `invalid_action`
`"O mestre ataca por meio de um NPC."`, decidido a partir do JSON bruto
antes de qualquer outro caminho abaixo (um cliente que ainda manda essa chave não pode ser
ignorado em silêncio). Um "ataque do mestre" só faria sentido como efeito de ambiente — uma
armadilha —, o que é **futuro**, não pendência. **Quais dos campos restantes vêm decide o
caminho** (lista abaixo) — em especial, `move` ou `remove` fazem dela uma ação de peça, antes
de qualquer `interact`.

As duas formas **de peça** (spec §4.3, "Master action de peça" — B14 e o `move` de B9):

```json
{ "type": "enqueue_master_action", "payload": { "targetIds": ["<sheetUuid>"], "move": { "position": [3, 4, 0] } } }
{ "type": "enqueue_master_action", "payload": { "targetIds": ["<sheetUuid>"], "remove": {} } }
```

Esta mensagem tem **quatro destinos possíveis**, decididos nesta ordem:

0. **`move` ou `remove`** → ação de **peça**, só com partida em andamento (no lobby o mestre
   usa `piece_moved`/`piece_removed`, ver [`match-maps.md`](match-maps.md)). `targetIds` tem
   **exatamente um** id: o **personagem** (UUID da ficha). **Aplica na hora, com ou sem turno
   aberto**; com turno aberto, a ação também é pendurada nele. Três casos:
   - **Arrastar** — o personagem tem peça: ela vai para `move.position` (`[col, row, z]`, ou
     `[q, r, z]` em grade hex), mantendo a forma do slot e o `z` que já tinha (ver a nota de
     `Z` em [`piece_moved`](#piece_moved-servidor)). `move.category`, `speed`, `charge` e
     `from` são **ignorados**: o arrastar não é movimento de jogo, não rola nem cobra barra.
   - **Pôr** — o personagem não tem peça: ganha uma nova (`pieceId` novo, forma do slot pela
     grade, `visible: true`, `z` 0). Se é **NPC do mestre** que ainda não participa, é
     inscrito na partida antes — o mesmo caminho de [`add_npc`](#add_npc): o mestre recebe
     [`npc_added`](#npc_added); os jogadores veem a peça pela névoa e o NPC em `bars_updated` se o enxergam. Se é personagem de **jogador** que
     não participa → `error` `not_participant`, nada é criado.
   - **Tirar** (`remove`) — a peça sai do tabuleiro. Só isso: não desinscreve, não mata, não
     apaga histórico; o personagem continua nas barras. O dono da peça (jogador) recebe um
     `map_full_state` com a linha de visão refeita — a peça era um dos pontos de onde ele via.

   Sai `piece_moved` (arrastar, pôr) ou `piece_removed` (tirar) com a projeção de fog de
   [`piece_moved`](#piece_moved-servidor) **para todos, inclusive o mestre** — a tela dele
   espera essa confirmação; o `senderId` vem zero (autor servidor). Depois, o mestre recebe
   [`master_action_enqueued`](#master_action_enqueued) — **só ele**: o eco carrega a posição,
   e para peça oculta isso vazaria para a mesa. O tabuleiro é salvo — na hora sem turno
   aberto; **com turno aberto, só no fechamento dele** (ver abaixo).
1. **`interact.kind == "reveal"` com `targetIds`** → revela portas secretas. As paredes
   viram `revealed` na sessão e o `WallSegment` real é transmitido à mesa
   (`wall_revealed`, ver [`maps.md`](maps.md)). **Retorna sem ack nenhum**, exceto pelo
   `unknown_wall` abaixo.
2. **Qualquer outro `interact` com `targetIds`** → interação com parede, resolvida em
   memória. A mão do mestre: `open`/`close`/`toggle` ignoram a tranca; **`lock` e `unlock`**
   trancam e destrancam **porta, janela e porta secreta** (em outro tipo de parede, nada muda);
   **`destroy`** derruba **qualquer** parede ainda em pé — a indestrutível também (um terremoto,
   não um ataque): `hp` 0, `destroyed`, sem resistência nem rebote. A destruição sai como
   `wall_hp_changed` (com o gate de linha de visão dele), não `wall_state_changed`. Parede já
   destruída não aceita nada. Sem alcance: o mestre não está no tabuleiro. `wall_state_changed` (por jogador, com gate de linha de visão; uma porta secreta
   não revelada vai **só para o mestre**) + recálculo de `visibility_updated`. Também
   **retorna sem ack**. Um `targetId` que EXISTE no tabuleiro mas cujo `interact.kind` não se
   aplica a ele (`lockpick`/`examine` — exigem rolagem, ainda não implementado) é ignorado em
   silêncio; um `targetId` que o servidor não conhece de jeito nenhum responde `unknown_wall`
   (última defesa, spec §4.3) — em ambos os casos o resto do lote em `targetIds` continua
   sendo processado.
3. **Nenhum dos anteriores** → enfileira a ação do mestre no turno aberto e responde
   [`master_action_enqueued`](#master_action_enqueued): o mestre recebe o eco inteiro; cada jogador
   recebe o eco sem os alvos que não vê, Escondidos para ele ou fora da visão — a mesma regra de
   `bars_updated` e da lista de status (`targetIds` pode vir `[]`).

**Toda master action aceita é gravada e aparece no histórico como cada jogador a viu** (spec
§4.8; ver [`match-history.md`](match-history.md)). **Quando** ela vira registro depende do
turno (decisão do dono do produto, 2026-10-01):

- **sem turno aberto** — gravada no instante em que é aplicada, e o tabuleiro salvo junto;
- **com turno aberto** — o registro é montado no instante (o que cada jogador viu, o `turnId`,
  a hora), mas só é **gravado no fechamento do turno**, na mesma transação do turno
  ([`close_turn`](#close_turn), [`open_next_action`](#open_next_action) ou
  [`pull_action`](#pull_action) — os três). O tabuleiro idem: com turno aberto, nem a master
  action de peça nem a interação/revelação de parede o salvam; o fechamento o grava, com elas
  dentro, **na mesma transação** do turno e das master actions. Tudo o que acontece dentro de
  um turno aberto fica durável junto com o fechamento dele, ou não fica: um reinício no meio
  do turno perde o turno **inteiro** — o movimento da abertura e as master actions do mestre
  dentro dele (ver [§9](#reinício-recarga-queda), que lista também as exceções). As ações do
  caminho 3 só existem com turno aberto, então são sempre gravadas no fechamento.

Ao vivo nada muda: a mesa recebe tudo na hora, com ou sem turno. O servidor grava, jogador a jogador da sessão
(conectado ou não), a mesma decisão de fog que tomou ao vivo: quem recebeu `piece_moved` (ou
a parede mudando, a remoção, a revelação) vê a ação inteira; quem só recebeu o
`piece_removed` de um arrasto a vê **sem o destino**; quem não recebeu nada não a vê. As
ações do caminho 3 não chegam à mesa como ação, então ficam só para o mestre. Uma master
action **recusada** não é gravada, e [`edit_action`](#edit_action) **não** é master action
(fica em `overridden_action_values`, como sempre).

**Erros:** `forbidden` · `invalid_payload` (`"Não entendi o pedido para executar a ação do mestre."`) ·
`invalid_action` (`"O mestre ataca por meio de um NPC."` — chave `attack`
presente, checado antes de tudo abaixo e independente de partida em andamento) ·
`match_not_started` (**caminhos 0 e 3** — os caminhos de parede retornam antes dessa
checagem) · `invalid_action` (**caminho 0**: `targetIds` sem exatamente um id; `move` e
`remove` juntos; `remove` de personagem sem peça — `"character has no piece"`; **pôr**
quando um segundo socket do mestre acabou de criar a peça entre a leitura de posse e a
gravação — `"character already has a piece"`, a mesma seção crítica que a leitura de
`applyMove` deixa como indecisa) ·
`not_participant` (**caminho 0**, pôr personagem de jogador que não participa) · os erros de
[`add_npc`](#add_npc) (**caminho 0**, pôr NPC que ainda não participa: `forbidden`,
`not_found`, `invalid_npc`, `npc_already_in_match`) · `unknown_wall` (**caminhos 1 e 2** —
um `targetId` de parede que o servidor não conhece; desde B14, quem carrega o tabuleiro é o
próprio servidor, então "não conhece" agora também cobre uma partida sem tabuleiro nenhum) ·
`game_error`.

### `add_npc`

**Direção:** cliente → servidor. **Quem:** **só o mestre** (`forbidden` para os demais).

```json
{
  "type": "add_npc",
  "payload": { "characterSheetUuid": "44444444-4444-4444-8444-444444444444" }
}
```

`characterSheetUuid` é o MESMO nome de campo do REST
(`POST /matches/{uuid}/npcs`, ver [`match-npcs.md`](match-npcs.md)) — o front manda a mesma
chave nos dois caminhos.

**Convive com o REST, não o substitui.** REST monta o roster ANTES de existir sala —
preparação de campanha, sem jogo em andamento. Este verbo é para o MEIO da partida: o game
server já tem o pool do Postgres, então roda o **mesmo** `AddMatchNPCUC` que o REST usa
(mesmas guardas, mesma escrita em `match_participants`) e, se houver sessão viva, injeta a
ficha nela em seguida — um ato só do ponto de vista do mestre, não uma chamada HTTP ao
endpoint REST seguida de uma injeção manual que o front poderia esquecer.

**Com sessão viva:** a ficha entra em `charSheets`, `statuses` e `charToPlayer` (dono =
mestre) da `MatchSession` corrente — o mestre pode enfileirar uma ação pelo NPC no mesmo
segundo (ver §2). O servidor responde [`npc_added`](#npc_added) e emite um `bars_updated`
NOVO (`seq` maior) que já lista o NPC — **não** `match_full_state` (ver
[`npc_added`](#npc_added) em §5). **Ordem garantida ao mestre:** `npc_added` sai por
`sendToMaster` (pista direta) e o `syncSight` que manda `bars_updated` e `status_effects_updated`
roda logo depois, na mesma goroutine e na mesma pista — o mestre recebe `npc_added` primeiro.
Para os jogadores nada disso é `npc_added`: o NPC chega pela névoa e por `bars_updated`.

**Inscrição durante o encerramento.** A sala conclui um comando antes de executar o
outro, mesmo se o mestre trocar de conexão, a sala ficar vazia e ele voltar com o
primeiro comando ainda em curso. Isso vale tanto para `add_npc` quanto para
[pôr a peça](#enqueue_master_action) de um NPC que ainda não participa.

- Se a inscrição começar primeiro, o [encerramento](match-clock.md#end_match) espera o
  comando inteiro. Se o NPC entrar, o fim já considera a remoção de Morto dessa partida.
- Se o encerramento começar primeiro e for gravado, o mestre recebe
  [`match_ended`](match-clock.md#match_ended) e o socket fecha com **4002**. A inscrição
  pendente não cria vínculo nem peça e não emite `npc_added`.
- Se a gravação do fim falhar, a partida continua e a sala processa a inscrição pendente
  da conexão ativa.

**Falha ao ler os status do NPC.** Se falhar a leitura dos efeitos da ficha ou das remoções
de Morto dessa ficha na partida, o NPC não entra na sessão. Só o mestre recebe `error` com
`game_error` e "Não foi possível carregar os status do NPC. Tente de novo." O servidor não
envia `npc_added`. Reenviar `add_npc` repete a leitura. Assim um NPC guardado como Escondido
nunca entra visível.

**Sem sessão viva (partida ainda no lobby):** só a escrita no banco acontece. `npc_added`
ainda sai, só para o mestre, mas não há barras para publicar — nenhum `bars_updated` é emitido. O
NPC entra em jogo quando a sala nascer: `InitMatchSessionUC` o carrega do banco junto com o
resto do roster.

**A duplicata que este verbo recusa é da SESSÃO, não do banco.** Todas as guardas de
`AddMatchNPCUC` (mestre da partida, partida não encerrada, ficha existe, é NPC,
elegibilidade) rodam ANTES do INSERT que devolveria `ErrNPCAlreadyInMatch`. Por isso o verbo
WS **não trata esse erro do banco como falha**: "já está no banco" quer dizer "passou em
tudo, só a sessão está atrasada" — exatamente o caso de quem pôs o NPC pelo REST no meio da
partida e precisa que a sala viva alcance o banco. O verbo segue e injeta do mesmo jeito.
Quem recusa é a SESSÃO, quando o NPC já está nela (`statuses[sheetUUID]` já existe) — aí o
mestre recebe `npc_already_in_match` e nenhum `npc_added` sai.

> ⚠️ **Na virada lobby→partida, QUALQUER ack de `add_npc` pode enganar — em dois sentidos
> opostos.** `StartMatch` chama `InitMatchSessionUC.Init` (lê `match_participants` do banco,
> SEM segurar `r.mu`) e só depois toma `r.mu.Lock()` para publicar `r.session`. Isso abre uma
> janela onde a leitura do roster e a escrita do `add_npc` podem se intercalar dos dois jeitos:
>
> - **Falso `npc_already_in_match`.** A partida começa e o `Init` já leu a linha nova ANTES de
>   a sessão publicada pegar o lock que a injeção de `add_npc` também disputa. O mestre recebe
>   `npc_already_in_match` sem nunca ter recebido `npc_added` para aquele NPC — mas o NPC ESTÁ
>   na sessão, carregado pelo próprio `Init`. O estado está correto; só o ack é que engana.
> - **Falso `npc_added` (o espelho).** O `Init` lê o roster ANTES do INSERT do `add_npc`
>   confirmar, e o braço `add_npc` pega `r.mu.Lock()` ANTES de `StartMatch` publicar `r.session`
>   — nesse instante `r.session` ainda é `nil`, então o braço aplica a semântica de lobby: grava
>   no banco, responde `npc_added`, sem `bars_updated` nenhum (parece o caminho feliz do §3 da
>   Decisão 3). Mas a sessão que nasce um instante depois foi montada a partir de uma leitura
>   ANTERIOR ao INSERT — ela nasce SEM o NPC, apesar do ack de sucesso.
>
> As duas corridas exigem DOIS sockets de mestre concorrentes (uma segunda aba, ou uma
> reconexão que se sobrepõe à sessão anterior) — um único socket processa suas próprias
> mensagens em ordem, então não colide consigo mesmo. **O front deve tratar QUALQUER ack de
> `add_npc` na virada lobby→partida como não-definitivo, e reenviar `add_npc` é sempre
> seguro:** a duplicata do banco é tolerada (Decisão 2) e a duplicata da sessão responde
> `npc_already_in_match` — que, pelo caso acima, significa "o NPC está na partida" nos dois
> sentidos em que pode aparecer.

**O mesmo caminho serve o "pôr" da master action de peça** ([`enqueue_master_action`](#enqueue_master_action)
com `move` para um NPC que ainda não participa, spec §4.3 B11): mesma inscrição, mesmo
`npc_added`, mesmo `bars_updated`, mesmos erros — e só depois a peça é criada.

**Erros:** `forbidden` (`"Só o mestre pode fazer isso."`) · `invalid_payload`
(`"Não entendi o pedido para pôr o NPC na partida."` — `characterSheetUuid` ausente/zero, ou payload que não é um
objeto) · `not_found` · `invalid_npc` · `npc_already_in_match` · `game_error` (catálogo
completo em §7).

---

## 5. Servidor → cliente

### `action_enqueued`

**Direção:** servidor → cliente. **Destino:** **só quem enviou** o `enqueue_action`.

```json
{ "type": "action_enqueued", "payload": { "actionId": "33333333-3333-4333-8333-333333333333" } }
```

Com testes (`tests`) o payload ganha `chain`: **a declaração** (`origin`, `actorId`, `steps`, `tests[{id,
subject}]`, `happened: false`) — sem dado, total nem margem. Ver [`match-skill-tests.md` §16.1](match-skill-tests.md#161-o-envio).

**Deixou de ser `{}`.** Nomeia a MESMA ação que `action_queued` acabou de nomear para o
mestre. Sem o ID, o navegador de quem enviou não tinha como se referir ao que acabou de
mandar: não cancelava ([`cancel_action`](#cancel_action)), não destacava na barra geral, não sabia que a próxima a abrir era
dela. É o mesmo buraco que `PendingReactions` fechou para o mestre — um ID que o cliente
não aprende é uma operação que ele não consegue invocar.

Continua sem dizer nada sobre o **conteúdo** da ação (arma, alvo, perícia) e continua sem
ser notícia para a mesa — isso é `action_queued`, master-only, logo abaixo.

**Disparado por:** `enqueue_action` aceito — e só por ele: é casado pela ordem dos envios do
cliente. Uma ação que volta à fila pelo desfazer de um status chega em
[`action_restored`](match-status-effects.md#action_restored), nunca aqui.

### `action_queued`

**Direção:** servidor → cliente. **Destino:** **SÓ O MESTRE.** Se o mestre não estiver
conectado, a mensagem simplesmente não é entregue a ninguém.

```json
{
  "type": "action_queued",
  "payload": {
    "actionId": "33333333-3333-4333-8333-333333333333",
    "actorId": "11111111-1111-4111-8111-111111111111",
    "bars": ["action", "move"],
    "action": {
      "uuid": "33333333-3333-4333-8333-333333333333",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "targetId": ["22222222-2222-4222-8222-222222222222"],
      "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 } },
      "move": {
        "category": "Dash",
        "from": [4, 4, 0],
        "position": [6, 4, 0],
        "speed": { "skillName": "Accelerate", "skillValue": 0, "attempts": { "primary": [5, 7] }, "result": 12 },
        "finalSpeed": 12
      },
      "attack": {
        "weapon": "Sword",
        "hit": { "skillName": "Accuracy", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 },
        "damage": { "skillName": "Force", "skillValue": 0, "attempts": { "primary": [4] }, "result": 4 },
        "relativeVelocity": 0
      }
    }
  }
}
```

**`action.move.from` é a posição da PEÇA do ator no tabuleiro** (B6, spec §4.3 "B5, B6 e B10"),
nunca o que o payload de `enqueue_action` mandou em `move.from` — por isso o exemplo mostra
`[4, 4, 0]` mesmo que o cliente tivesse mandado outra coisa. **Ausente** (nenhuma chave
`from`) quando o ator não tem peça no tabuleiro.

**`action.move.stackedOn`** (uuid, opcional, 2026-11-06 D3): num
[movimento empilhado](#movimentos-empilhados), o `actionId` do movimento anterior da cadeia — e
então `move.from` é o destino dele, não a peça. Ausente num movimento não empilhado. O mesmo campo
vai em `match_full_state.queue`/`ownQueue` e no `turn_opened` do mestre e do dono; terceiros nunca
o recebem.

**`statusNotes` (efeitos de status):** anotações dos status do ator que valem para esta ação —
`[{ kind, domain?, conduct?, irresistible? }]`: o aviso de um domínio inutilizado que a ação usa
(Lesionado `disabled`) e toda conduta imposta (Compelido). **Só o mestre** (esta mensagem já é
só dele; `match_full_state.queue` leva o mesmo campo). Ausente sem nenhuma. Formato e exemplo em
[`match-status-effects.md`](match-status-effects.md#statusnotes-em-action_queued).

**É master-only porque a fila é secreta** (`combat-engine.md` § *A ordem projetada é do mestre*: "a
fila é secreta"; o `bars_updated` do jogador não carrega a ordem nem velocidade não aberta). Um jogador que aprendesse o que está
pendente leria as intenções da mesa no wire.

**E é o jeito de aprender o `actionId` que [`pull_action`](#pull_action) exige, no instante do
enfileiramento.** Sem esta mensagem, `pull_action` é inalcançável a partir de um cliente real
para o que acabou de entrar na fila.

**`action` carrega a declaração inteira** (design spec §4.2, B1) — arma, alvo, perícias,
dados, totais, ambas velocidades. É o mesmo formato do histórico REST
([`match-history.md`](match-history.md)), no **nível cheio**
(`actionwire.Full`; ver [`internal/app/wire/actionwire`](../../../internal/app/wire/actionwire)).
Isso é seguro exatamente porque esta superfície já era master-only: o mestre já veria estes
mesmos números na abertura do turno — `action` só antecipa essa visibilidade para o instante
do enfileiramento, não a estende a ninguém novo. `bars` (`action` e/ou `move`) continua
dedutível da ordem pública em `bars_updated`; `action` é o que passou a não ser mais
redundante com ela.

**`conditions` (2026-10-12) e `damageSkill`** — `conditions` é o que o mestre editou nela na fila
([`edit_action`](#edit_action)): `conditions` no mesmo formato de `resolution_updated.conditions`
(ausente sem condição nenhuma — o `actionwire` nunca leva a condição do mestre, então esta é a
única superfície onde ela aparece antes do turno), e `damageSkill` a perícia que mede o dano
(somente leitura; ausente sem ataque; `"Force"` no golpe comum e `"Grab"` no agarrão).

**Disparado por:** `enqueue_action` aceito, logo após o ack de quem enviou — e de novo depois de
um `edit_action` naquela ação na fila. **Um `action_queued` com um `actionId` que o cliente já tem
é uma atualização: substitui a entrada, nunca acrescenta outra.**

**Também quando um modificador do duelo muda a velocidade dela** (2026-12-19): o bônus do repelir,
a penalidade do aparar e a reserva da esquiva fechada nascem ao fechar um turno disputado.
A ação ou reação que usa velocidade de ação pode gastá-los. A primeira espera que usa
o bônus ou a penalidade também gasta o ajuste. A reserva da esquiva não se gasta esperando.
O fim do fluxo disputado para o personagem também encerra esses modificadores
([`combat-engine.md`](../match/combat-engine.md), "Até quando vale um
modificador do duelo"). Cada um desses comandos (`open_next_action`, `pull_action`, `close_turn`,
`attach_reaction`, `change_round_mode`, `change_scene`) re-descreve ao mestre **só** as ações da
fila cuja descrição mudou — podendo chegar **antes** do `turn_closed`/`turn_opened` do mesmo
comando —, seguidas do `bars_updated` que o comando já manda. O jogador não recebe nada novo.

> **Esta mensagem dispara no instante do enfileiramento (e a cada edição)** — um mestre que estava
> desconectado nesse momento não a recebe depois. [`match_full_state`.`queue`](#match_full_state)
> é a versão do MESMO fato que **sobrevive à reconexão**: um payload `action_queued` inteiro
> por ação ainda pendente, na ordem de inserção da fila. Ver a seção de `match_full_state`.

### `action_cancelled`

**Direção:** servidor → cliente. **Destino:** **o mestre e quem pediu** o
[`cancel_action`](#cancel_action) (quando quem pediu não é o mestre). Um mestre que cancela a
ação de um NPC recebe **uma só**.

```json
{ "type": "action_cancelled", "payload": { "actionId": "33333333-3333-4333-8333-333333333333" } }
```

**Nunca broadcast:** a fila é secreta — a mesa só vê a ordem pública mudar, pelo
[`bars_updated`](#bars_updated) que vem logo depois. O mestre é avisado na hora porque é ele quem
decide o que abre a seguir.

**Fim da batalha.** Quando a mesa sai do disputado, o mestre e o dono recebem
um `action_cancelled` por finta ainda na fila. Retire a declaração pelo id.
O aviso não leva `byStatus`. A saída não dá desvantagem por troca. O servidor
preserva as demais declarações e encerra a sequência.

**Também por um status** (ver [`match-status-effects.md`](match-status-effects.md#action_cancelled-disparado-por-status)):
quando `apply_status_effect`/`edit_status_effect` faz o personagem não poder mais declarar uma ação que já
estava na fila, ela sai e o servidor manda este mesmo `action_cancelled` **ao mestre e ao dono da
ação** (ação de NPC: só ao mestre), seguido de `bars_updated`. Fica registrada como cancelada
**pelo mestre**. Esse caso leva `blockedBy` (os status que derrubaram a ação, filtrados por quem
vê; ausente no `cancel_action`) e `byStatus: true` (ausente no `cancel_action`) — ver o link acima.

**Negada pelo mestre (fase 2).** Quando o mestre tira o único teste de uma ação só de teste que está na
fila (`remove_chain_test`), o mesmo `action_cancelled` sai ao mestre e ao dono com **`denied: true`**
(nunca junto de `byStatus`; omitido no `cancel_action`). **A barra não volta.** Ver
[`match-skill-tests.md` §16.5](match-skill-tests.md#165-negar).

**Disparado por:** `cancel_action` aceito — **um por ação** cancelada: a pedida e cada
[movimento empilhado](#movimentos-empilhados) que caiu com ela, em ordem de cadeia, todos antes do
`bars_updated`. E por [`attach_reaction`](#attach_reaction), um por movimento empilhado que a
reação cancelou em cascata (ao mestre e a quem reagiu), depois do `reaction_attached`. Cada um
dispara **uma vez**; quem reconecta depois acha a fila já sem a ação em `match_full_state.queue`
(mestre) e `.ownQueue` (jogador).

### `feint_guards_updated`

Uma finta de ataque que perde por 10 ou mais abre a Guarda de quem fintou
contra aquele alvo. A indicação é privada. O mestre e o dono do alvo recebem
o retrato a seguir, respeitada a visibilidade dos personagens.

```json
{
  "type": "feint_guards_updated",
  "payload": {
    "feintGuards": [{
      "actorId": "11111111-1111-4111-8111-111111111111",
      "targetId": "22222222-2222-4222-8222-222222222222"
    }]
  }
}
```

- `actorId` é quem ficou exposto e `targetId` é quem enxerga a brecha.
  Mostre a indicação no confronto entre os dois. Não crie um status público.
  A Guarda pública simultânea tem seu próprio prazo.
- Substitua a lista pela recebida. Uma lista vazia limpa as indicações.
  Na reconexão, use `match_full_state.feintGuards`, tomando a ausência como lista
  vazia. A brecha pode durar entre turnos. Não a limpe em todo `turn_closed`.
- Uma brecha existente não basta para oferecer um novo contra-ataque. Por exemplo,
  −12 seguido de −9 mantém a brecha. Só a primeira finta deu a oportunidade.
  Leia as escolhas de [`reactionOptions`](#reaction_options_updated).

### `reaction_options_updated`

A fonte das escolhas do painel é `reactionOptions`. Leia a lista na abertura e em
`match_full_state`. A mensagem `reaction_options_updated` substitui a lista inteira
do `turnId`, inclusive por `[]`. Limpe-a no fechamento. Ignore atualizações de
outro turno. O mestre acompanha todas as fichas. Cada jogador recebe as suas.

Neste exemplo, o mestre editou a CD e o repelir já enviado virou um contra-ataque carregado.

```json
{
  "type": "reaction_options_updated",
  "payload": {
    "turnId": "11111111-1111-4111-8111-111111111111",
    "reactionOptions": [{
      "actorId": "22222222-2222-4222-8222-222222222222",
      "reactToId": "33333333-3333-4333-8333-333333333333",
      "kinds": [],
      "reactionId": "44444444-4444-4444-8444-444444444444",
      "reactionKind": "counterattack",
      "meleeReachable": true,
      "rangedReachable": true,
      "attack": { "weapon": "Sword", "hit": { "skillName": "Accuracy" }, "damage": { "skillName": "Force" } },
      "repel": { "weapon": "Sword", "rollCheck": { "skillName": "Repel" } },
      "chargePoints": 1
    }]
  }
}
```

| Campo | Como usar |
|---|---|
| `actorId`, `reactToId` | Identificam a ficha que responde e o golpe. Copie os dois no envio. Uma ficha pode ter várias escolhas no turno, uma por golpe. |
| `kinds` | Ofereça só os tipos listados. Quando uma queda corporal impede o golpe e abre a Guarda, `counterattack` ocupa o lugar de `repel` se houver alcance e o status permitir. |
| `meleeReachable`, `rangedReachable` | Quando presentes, filtre a arma por alcance. Sem visão da peça (Escondido, oculta no mapa ou fora da visão), faltam os dois campos e a opção de contra-ataque. Não oferecer armas para esse golpe. O envio direto falha com `game_error` antes de medir o alcance. Um golpe pago pode ficar `suspended` e voltar sem nova cobrança. |
| `attack`, `repel` | Configuração para abrir o painel já preenchido. Copie apenas o componente do tipo escolhido. A mera presença do componente não autoriza o envio. |
| `chargePoints` | Mostre a Carga preparada. A transferência é automática. |
| `grabResistance` | Ao responder ativamente a um Agarrar, peça a escolha de Forçar ou Deslizar e envie uma das opções. |
| `reactionId`, `reactionKind`, `suspended` | Atualize a reação já enviada pelo mesmo id. A conversão nos dois sentidos é automática. Quando a brecha acaba e nem o repelir cabe, o mesmo id passa a `default` (ou `nothing`, se o personagem não pode reagir) e pode voltar ao golpe. Se suspensa, aguarde nova atualização. Não reenvie nem debite a barra outra vez. |

A peça com `visible: false` fica fora da oferta e do envio de contra-ataque
mesmo quando um jogador possui as duas fichas. Receber a própria ficha não
autoriza deduzir a posição de uma peça oculta.

Quando o atacante está Escondido para o jogador, o `turn_opened` reduzido
continua com `turnId` e `actorHidden`. As opções chegam à parte, sem as armas
preparadas nem os indicadores de alcance. Trate o `reactToId` da opção como
uma referência opaca à reação padrão da própria ficha. Ela permite responder ao golpe sem entregar o id da ação
oculta. Não tente identificar o atacante por essa referência. Nos demais avisos,
o servidor omite o vínculo que revelaria o atacante.

### `reaction_attached`

**Direção:** servidor → cliente. **Destino:** quem reagiu **+ o mestre** — uma cópia só quando
o mestre é quem reagiu.

Responde um [`attach_reaction`](#attach_reaction) aceito — e só ele: o front o casa com o envio
pendente do mesmo personagem. Uma reação que volta ao turno pelo desfazer de um status chega em
[`reaction_restored`](match-status-effects.md#reaction_restored), nunca aqui.

```json
{ "type": "reaction_attached", "payload": { "turnId": "5555…", "reactionId": "4444…", "actorId": "2222…", "consumedActionIds": ["3333…"] } }
```

| Campo | Tipo | Significado |
|---|---|---|
| `turnId` | uuid | O turno aberto a que a reação foi anexada. |
| `reactToId` | uuid | Golpe a que responde, quando visível. |
| `reactionId` | uuid | O ID da reação — o que [`open_reaction`](#open_reaction) pede de volta e o que `ownReactions` indexa. |
| `actorId` | uuid | O personagem que reagiu (o NPC, quando o mestre reage por ele). |
| `consumedActionIds` | uuid[] | As ações da fila que uma reação cobrada consumiu. |

**Destino:** quem reagiu **e** o mestre. O mestre recebe o `reactToId` real.
A confirmação do jogador omite esse campo quando ele não vê o golpe. Quando quem
reagiu é o mestre (reação de NPC), ele recebe **uma** cópia só. **A mesa não recebe nada**: que
alguém reagiu não é notícia de mesa até o mestre abrir a reação.

**`consumedActionIds` é sempre lista:** `[]` numa reação livre ou numa cobrada que não achou
nada na fila — nunca `null`, nunca ausente.

**Uso:** o front tira a ação consumida da lista de declaradas (dono) e da fila (mestre); ela
**não** foi perdida — ver a regra de reconciliação em [`match_full_state`](#match_full_state).

**Disparado por:** `attach_reaction` aceito, **antes** do `resolution_updated` do mesmo attach
(mesma goroutine).

### `bars_updated`

**Direção:** servidor → cliente. **Destino:** **por destinatário** — cada cliente recebe a SUA
visão, montada pelo servidor na pista direta (`dispatchPerPlayer`, a mesma de
[`turn_opened`](#turn_opened)). Só o mestre recebe as velocidades na fila. **A lista `characters` é por jogador** (efeitos de status, 2026-11-17): o jogador recebe só os personagens que **é dono ou enxerga agora** (mesma visão da névoa e do Escondido de [`match-status-effects.md`](match-status-effects.md#7-quem-vê-o-quê-lista-e-visão)); o mestre, todos. Um personagem que sai da vista some da lista dele no `bars_updated` seguinte, e reaparece ao voltar; quem a vista não mudou não recebe nada. O **mestre** vê a visão viva inteira (cada envio, na hora); o **jogador** — para todo
personagem, o próprio incluso — recebe os preços congelados, as velocidades públicas,
a ordem vazia e o saldo visível para ele.

A imitação vale **desde a fila** para quem ainda não reconheceu a finta.
O preço congelado conta a ação imitada mesmo quando outro personagem abre
primeiro. Se o golpe seguinte estiver ligado a uma finta de ataque, simples
ou combinada, a espera na barra de ação usa a velocidade que a finta mostra.
Depois de outro personagem abrir a 40, uma finta de 12 seguida de um golpe
de 14 dá `actionCarry` 12 e abre a 12. Com dois ataques reais, o saldo
e a abertura são 14. O vínculo não muda o preço visto pelo jogador.
Um movimento imitado espera o anterior do mesmo personagem e faz
o seguinte esperar. Com preço 12 nas duas barras e saldo inicial zero, a
finta de movimento 8 deixa `actionCarry` em 12 e `moveCarry` em 8.

Cada leitor vê os ajustes que a ação imitada usaria. Se um ataque de 8
recebe +3 de repelir, a primeira espera usa 11. A próxima usa 8. Se abrir
sem esperar, a barra e o ataque imitado mostram 11 na abertura, enquanto
o mestre e o dono veem a Finta de 8 com o bônus ainda disponível. Na
combinada, o movimento tem seu próprio teste e também recebe a diferença
da finta anterior. As listas de velocidades só mostram o ato depois da abertura.

Trocar o alvo de um ataque aberto preserva o preço e o pagamento. O total
do ataque só pode incluir o bônus de repelir que ele usou na abertura.
Se o golpe abriu contra outro adversário, redirecioná-lo ao repelido
não recupera o bônus. Se abriu com o bônus, trocou de alvo e voltou ao
repelido, o total volta a incluí-lo. Vale também para a imitação na reconexão.

Cancelar a pendente ou usá-la numa reação fechada é privado. A mesa conserva
os preços congelados e os saldos já vistos, inclusive na reconexão. A retirada
por si só não envia `bars_updated` aos demais. Na espera seguinte, só as
declarações que ainda estiverem na fila podem limitar o crédito.

O fim da batalha também retira as fintas pendentes em sigilo. Mudar para
Livre mantém os preços e os saldos que cada leitor via, mesmo na volta a
Disputado no mesmo round. Trocar de cena abre um round sem preços. Nas
barras em que o personagem agiu, cada leitor vê o saldo calculado com o
preço que via, limitado a esse preço. Nas demais, o saldo anterior permanece
sem crédito pela espera interrompida.

Mestre e dono conhecem a finta. Quem a percebe passa a ver a cobrança real
só em ação. Na liquidação, a conta da imitação sai também para os demais,
preservando o sigilo da passiva e das outras fintas. No exemplo, o terceiro
volta a ver os saldos de 8 e 12. Vale em `match_full_state.bars` e ao vivo.
Use o último retrato com o maior `seq`. Não tente reconstruir os custos a
partir dos retratos anteriores.

**Exemplo — visão do MESTRE** (round disputado, nenhuma ação aberta ainda: preço só provisório.
Na fila: `1111…`, com carry −1,5, mandou uma ação em 11; `2222…`, com carry 0, mandou duas, em 15
e em 9. Cada número segue as regras — o teste `TestRoundScheduler_ContractBarsExample` os fixa):

- **Preço provisório 9:** a menor velocidade na fila, **a adiada inclusa**. O piso de 4 não altera o preço.
- **`2222…`:** a de 15 é a primeira dela — portão `0 + 15 = 15 ≥ 9`, chave `15`. A de 9 é a
  segunda, e o portão dela é o que a primeira deixa: `15 − 9 = 6 < 9` → **adiada**.
  Saldo ao vivo `0 + 15 − 1 × 9 = 6` (a adiada não conta).
- **`1111…`:** portão `−1,5 + 11 = 9,5 ≥ 9` → pendente, chave `9,5` (a chave de uma primeira ação
  é `carry + velocidade`). Saldo ao vivo `−1,5 + 11 − 1 × 9 = 0,5`.
- **Ordem:** `2222…` (15), depois `1111…` (9,5).
- **Só a próxima pendente conta no saldo.** Se `2222…` tivesse duas pendentes que cabem, `[15, 14]`
  (preço 11), o saldo seria `0 + 15 − 1 × 11 = 4`, com a de 15 apenas; a de 14 só pesa quando
  for a próxima (depois que a de 15 abrir, ela passa a `acted`).

```json
{
  "type": "bars_updated",
  "payload": {
    "seq": 7,
    "prices": {},
    "provisionalPrices": { "action": 9 },
    "characters": [
      {
        "characterId": "11111111-1111-4111-8111-111111111111",
        "actionCarry": -1.5,
        "moveCarry": 0,
        "actionBalance": 0.5,
        "moveBalance": 0,
        "actionSpeeds": [],
        "moveSpeeds": [],
        "pendingActionSpeeds": [11]
      },
      {
        "characterId": "22222222-2222-4222-8222-222222222222",
        "actionCarry": 0,
        "moveCarry": 0,
        "actionBalance": 6,
        "moveBalance": 0,
        "actionSpeeds": [],
        "moveSpeeds": [],
        "pendingActionSpeeds": [15],
        "deferredActionSpeeds": [9]
      }
    ],
    "order": [
      { "actorId": "22222222-2222-4222-8222-222222222222", "bars": ["action"], "key": 15 },
      { "actorId": "11111111-1111-4111-8111-111111111111", "bars": ["action"], "key": 9.5 }
    ],
    "roundTurns": 0
  }
}
```

**Exemplo — visão do JOGADOR no mesmo instante** (nada foi aberto: nenhum preço congelou, e as
pendentes e a adiada não existem para ele; o saldo é o próprio carry, que é público):

```json
{
  "type": "bars_updated",
  "payload": {
    "seq": 7,
    "prices": {},
    "characters": [
      {
        "characterId": "11111111-1111-4111-8111-111111111111",
        "actionCarry": -1.5,
        "moveCarry": 0,
        "actionBalance": -1.5,
        "moveBalance": 0,
        "actionSpeeds": [],
        "moveSpeeds": []
      },
      {
        "characterId": "22222222-2222-4222-8222-222222222222",
        "actionCarry": 0,
        "moveCarry": 0,
        "actionBalance": 0,
        "moveBalance": 0,
        "actionSpeeds": [],
        "moveSpeeds": []
      }
    ],
    "order": [],
    "roundTurns": 0
  }
}
```

Na prática o jogador nem receberia este exemplo: a visão dele não mudou com esses envios (ver
"Entrega ao jogador"). Ele serve para mostrar a forma.

**Campos do nível de cima**

| Campo | Mestre | Jogador | Notas |
|---|---|---|---|
| `seq` | sim | sim | **Ordena os snapshots, e o cliente PRECISA usar.** Isto é estado completo: **guarde o maior `seq` aplicado e DESCARTE qualquer coisa menor.** É o mesmo número nas cópias de um mesmo retrato, sobe uma vez por retrato. **O `seq` que o jogador vê pode pular** (ver "Entrega ao jogador"). |
| `prices` | sim | sim | Preço **congelado** da rodada por barra (`"action"`, `"move"`). Barra que ainda não congelou **está ausente do mapa**. Público (o jogador o vê quando o mestre abre a primeira ação da rodada). |
| `provisionalPrices` | sim | **omitido** | Em cada barra **ainda não congelada**, a menor velocidade pendente que alcança o piso `max(1, ⌈maior ÷ 4⌉)` daquela barra. Se todas forem zero ou negativas, o preço fica em 1. Só no regime disputado. **Omitido (`omitempty`) quando vazio**. |
| `characters` | sim | sim | Todo personagem em combate (NPCs inclusos), **ordenado por `characterId`** — a ordem é estável entre atualizações. Nunca `null`. |
| `order` | sim | **sempre `[]`** | Projeção de quem age em seguida, **maior `key` primeiro**. Carrega quem e em qual barra, e **nada que identifique a ação**. Para o jogador a chave seria o canal por onde a velocidade rolada vazaria, por isso ele recebe vazio (nunca `null`, nunca ausente). |
| `roundTurns` | sim | sim | Quantos turnos abriram na rodada atual. `0` = nada aconteceu ainda: `open_next_action` não encerra essa rodada. |

**Campos de `characters[]`**

| Campo | Mestre | Jogador |
|---|---|---|
| `characterId` | sim | sim |
| `actionCarry` / `moveCarry` | sim | sim |
| `actionBalance` / `moveBalance` | saldo vivo com as velocidades abertas **e só a próxima pendente** (a primeira da ordem projetada) | saldo vivo só com as velocidades **públicas** |
| `actionSpeeds` / `moveSpeeds` | todas as que agiram, em ordem | só as públicas, em ordem |
| `pendingActionSpeeds` / `pendingMoveSpeeds` | na fila e abrem nesta rodada, na ordem projetada | **omitido** |
| `deferredActionSpeeds` / `deferredMoveSpeeds` | na fila e não cabem nesta rodada | **omitido** |

- `actionCarry` / `moveCarry` (novos): o que atravessou da rodada anterior, crédito ou dívida.
  **Fracionário**, não arredondado.
- ⚠️ **`actionBalance` / `moveBalance` MUDARAM de sentido.** Antes eram o carry (congelado a
  rodada inteira). Agora são o **saldo ao vivo, sem teto**: `carry + média(velocidades) −
  n × preço`, recalculado a cada alteração. O carry está nos campos novos. Sem preço naquela
  barra (nem congelado, nem provisório para o mestre), o saldo ao vivo é o próprio carry. Ex.:
  um personagem sozinho com 23 e preço 11 → `+12`; com a segunda ação em 17 → `−2`. O teto só
  vale no fechamento da rodada, não aqui. Fracionário. Para o **mestre**, o saldo é o da barra
  depois que a PRÓXIMA ação pagar: `acted ++ pending[0]`, nunca todas as pendentes (as de trás
  só entram quando forem a próxima). No exemplo acima, `[23, 17]` pendentes e preço 11 dão
  `+12`, não `−2`. O jogador não tem pendentes: o dele segue só com as públicas.
- `actionSpeeds` e `moveSpeeds` guardam as contribuições para a média das ações e reações
  que já agiram. Uma ação combinada aparece nas duas barras. Uma entrada 0 paga um preço
  e conta na média. Sem entradas, a lista é `[]`. As listas de pendentes e adiadas seguem
  a mesma conta, inclusive na imitação de movimento.
- `pending*` / `deferred*`: **só do mestre.** São `omitempty` — **ausentes quando vazios**,
  inclusive para o mestre; para o jogador, sempre ausentes. Leia ausência como lista vazia. Toda
  ação da fila que a projeção abre neste round é pendente; as que sobram são adiadas. Uma ação
  combinada passa nos dois portões ou em nenhum: é pendente nas duas barras ou adiada nas duas.
- **Velocidade de reação.** A velocidade de uma reação **fica fora** de `actionSpeeds` /
  `moveSpeeds` e do saldo do jogador até a reação ser **aberta** ([`open_reaction`](#open_reaction))
  ou o turno fechar (a resolução assentada vai à mesa — vale também para a reação nunca aberta,
  depois do `close_turn_refused` e `confirm: true`). A reação do próprio jogador segue a mesma
  regra da ação dele. Reação gratuita (`nothing`, a `default` sentada) não grava velocidade. O
  mestre vê a velocidade da reação já no `attach_reaction`.
- **O saldo do jogador pode pular.** Velocidade escondida fica fora do número dele até ficar
  pública; o pulo quando ela fica pública é esperado, não bug.
- **Saldo após o fechamento.** Quem não agiu numa barra com preço recebe o menor entre o preço e
  sua velocidade, até o teto de um preço. Conta a velocidade da próxima pendente, mesmo que
  declarada no meio do round. Sem pendente, vale a passiva com os status atuais. A passiva
  não muda o preço nem adiciona campos à mensagem. A lista de velocidades pendentes continua
  exclusiva do mestre.
- **Quem declarou e esperou.** Depois do fechamento, cada leitor recebe o crédito da
  próxima pendente segundo os saldos que vê nas duas barras. Uma combinada disputa
  com uma simples pela menor das duas chaves. Cada conta acompanha o uso e a
  expiração do ajuste de velocidade, inclusive quando uma finta muda o preço
  visto pelo leitor. Depois de reconhecer a finta, a conta conserva a prioridade
  e o atraso calculados com os saldos daquele leitor. A expiração da margem
  também depende desses saldos. Se ela vencer, a pendente escolhida dá crédito
  com a velocidade sem a margem. Com preço 12 e saldo anterior 0, uma pendente de
  velocidade 6 deixa `actionCarry` e `actionBalance` em 6. O dono pode deduzir a velocidade
  e cancelar a ação. As velocidades da fila continuam ausentes para jogadores.
- **Saldo do próprio personagem.** Se um segredo alheio muda o preço que o jogador vê,
  até o saldo da ficha dele usa esse preço, ao vivo e em `match_full_state.bars`.
  Por exemplo, com preço visível 16 e real 17, quem alcança o teto vê 16 de crédito
  e o mestre usa 17. Mostrar 17 ao jogador revelaria o preço oculto.
- **Quem ficou sem declarar.** A conta do dono usa a passiva da ficha com o preço que ele vê.
  O mestre usa a passiva e o preço reais. Para os demais, a barra
  soma um preço ao saldo que eles viam, com o mesmo teto. Com preço 12, saldo 0 e passiva 11,
  eles veem 12 e o dono vê 11. Vale por barra, para PJs e NPCs, ao vivo e na reconexão.
  Cada leitor acompanha os créditos e débitos seguintes a partir do saldo que via. Assim,
  uma ação posterior ou a troca de cena não expõe a passiva do round anterior. O portão
  e a ordem sempre usam o saldo real.
- **Velocidade abaixo de 1.** Um status ou ajuste do mestre que leve a velocidade a zero ou menos
  dá crédito zero. A parte negativa causada por ele também vale zero para pagar.
  Com 12 guardados, preço 12 e velocidade −4 por Debilitado, a ação abre com chave 8,
  registra 0 na barra e deixa saldo 0. Os totais da ação ou do movimento e a chave
  de ordem mantêm a velocidade real. Vale nas duas barras e na reconexão.
  O ajuste de velocidade do repelir ou do aparar entra uma única vez na espera
  e pode gerar dívida no primeiro round. Com −4 de velocidade por status e −14 do aparar,
  a barra perde 14 uma vez. Os rounds seguintes usam os mesmos dados sem esse ajuste.
- **Chaves de `order` antes da primeira abertura.** Enquanto o preço da barra não congelou, a
  chave e o portão usam o **preço provisório** calculado com as declarações daquela barra.
  Assim a ordem publicada ao mestre é a que será jogada se nada mais chegar. Uma declaração
  posterior preserva o preço de cada barra já congelada. `key` é fracionária e **não arredondada** (arredondar é
  exibição, do cliente).

**Entrega ao jogador**

- O jogador recebe `bars_updated` **só quando a visão dele mudou** (qualquer campo, exceto
  `seq`); o mestre recebe **todo** retrato. Um `bars_updated` vazio diria ao jogador que algo
  secreto acabou de acontecer (por exemplo, um envio do mestre ou de outro jogador). Consequência:
  **o `seq` do jogador pode saltar** — o cliente continua só descartando valores menores que o
  maior já aplicado, nunca esperando `seq + 1`.
- `bars_updated` viaja na **pista direta por destinatário**: não há garantia de ordem entre ele e
  mensagens da pista de broadcast como [`round_mode_changed`](#round_mode_changed). O cliente não pode
  depender de uma vir antes da outra. (`npc_added` também vai pela pista direta, só ao mestre, e
  chega antes do `bars_updated` que lista o NPC.)
- [`match_full_state.bars`](#match_full_state) é a mesma visão, montada para quem conecta.

**Disparado por:** qualquer coisa que mova as barras — `start_match` (um `bars_updated` assim
que a sessão nasce), `enqueue_action`, [`cancel_action`](#cancel_action), `open_next_action` e
`pull_action` (somente no sucesso da antecipação), [`attach_reaction`](#attach_reaction)
aceito, [`open_reaction`](#open_reaction), [`edit_action`](#edit_action), `close_turn`,
`change_round_mode`, [`change_scene`](#change_scene) e [`add_npc`](#add_npc) com sessão viva.

### `turn_opened`

O servidor envia uma cópia por cliente. Os exemplos a seguir mostram a mesma
finta de ataque ao mestre, ao dono e a quem não a percebeu. Omitimos
[`reactionOptions`](#reaction_options_updated) para destacar a ação.

```json
{
  "type": "turn_opened",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "actorId": "11111111-1111-4111-8111-111111111111",
    "actionId": "33333333-3333-4333-8333-333333333333",
    "actionType": "",
    "action": {
      "uuid": "33333333-3333-4333-8333-333333333333",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "targetId": ["22222222-2222-4222-8222-222222222222"],
      "speed": { "bar": 0, "rollCheck": { "skillName": "Feint", "skillValue": 6, "attempts": { "primary": [3, 5] }, "result": 14 } },
      "feint": { "skillName": "Feint", "skillValue": 6, "attempts": { "primary": [3, 5] }, "result": 14 },
      "attack": {
        "weapon": "Sword",
        "hit": { "skillName": "Accuracy", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 },
        "damage": { "skillName": "Force", "skillValue": 0, "attempts": {}, "result": 0 },
        "relativeVelocity": 0
      }
    }
  }
}
```

**O exemplo acima é o que o MESTRE vê** (`actionwire.Full` — ver
[`internal/app/wire/actionwire`](../../../internal/app/wire/actionwire)).

**Dono do ator.** O nível `actionwire.Opened` conserva a velocidade e o nome de
Finta. As parcelas de acerto e dano ficam fora da declaração aberta.

```json
{
  "type": "turn_opened",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "actorId": "11111111-1111-4111-8111-111111111111",
    "actionId": "33333333-3333-4333-8333-333333333333",
    "actionType": "",
    "action": {
      "uuid": "33333333-3333-4333-8333-333333333333",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "targetId": ["22222222-2222-4222-8222-222222222222"],
      "speed": { "bar": 0, "rollCheck": { "skillName": "Feint", "skillValue": 6, "attempts": { "primary": [3, 5] }, "result": 14 } },
      "feint": { "skillName": "Feint" },
      "attack": {
        "weapon": "Sword",
        "hit": { "skillName": "Accuracy" },
        "damage": { "skillName": "Force" },
        "relativeVelocity": 0
      }
    }
  }
}
```

**Alvo enganado ou terceiro.** A imitação tem a aparência do golpe de verdade.
No turno aberto, use `speed.rollCheck.result` para exibir a velocidade. Para esse
leitor, tanto nos golpes reais quanto nos imitados, os dados e o valor de perícia
ficam fora da velocidade. A mesma regra vale na reconexão.
No movimento puro imitado, o servidor omite `targetId`, deixa
`speed.rollCheck` com `skillName` vazio e `result` zero e informa a velocidade
em `move.speed.result` e `move.finalSpeed`. Na ação combinada, ataque e
movimento têm totais próprios, com os ajustes da declaração que esse leitor
vê em [`bars_updated`](#bars_updated). Aguarde `piece_moved` para mover a peça.

```json
{
  "type": "turn_opened",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "actorId": "11111111-1111-4111-8111-111111111111",
    "actionId": "33333333-3333-4333-8333-333333333333",
    "actionType": "",
    "action": {
      "uuid": "33333333-3333-4333-8333-333333333333",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "targetId": ["22222222-2222-4222-8222-222222222222"],
      "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "result": 14 } },
      "attack": {
        "weapon": "Sword",
        "hit": { "skillName": "Accuracy" },
        "damage": { "skillName": "Force" },
        "relativeVelocity": 0
      }
    }
  }
}
```

| Campo | O que é |
|---|---|
| `turnId` | O turno que abriu. É ele que aparece em [`turn_closed`](#turn_closed) e em [`resolution_updated`](#resolution_updated). |
| `actorId` | UUID da ficha de quem age — o mesmo ID que a peça do tabuleiro carrega. |
| `actionId` | **A ação que este turno abriu.** É o **mesmo** ID que [`action_enqueued`](#action_enqueued) devolveu a quem enfileirou e que [`action_queued`](#action_queued) deu ao mestre: é o que liga as três mensagens. |
| `action` | **A mecânica pública da ação, cortada por destinatário** (B2, design spec §4.1/§4.2). Ver a tabela de cortes abaixo. |

> **Para que serve `actionId`:** `actorId` sozinho é ambíguo assim que um personagem tem
> **duas** ações na fila — os dois `turn_opened` saem idênticos e nada no wire diz qual
> delas abriu. Com o `actionId`, o cliente casa o turno com a ação que ele próprio
> enfileirou (ou, no mestre, com a linha da fila que ele antecipou por
> [`pull_action`](#pull_action)).
>
> **A fila continua secreta.** O `actionId` só vira público aqui, quando a ação **saiu** da
> fila e virou turno aberto — cuja existência já era pública pelo próprio `turn_opened`.
> Nada é dito sobre o que continua pendente, e as operações que tomam um `actionId`
> ([`pull_action`](#pull_action)) seguem sendo só do mestre.

> ⚠️ **`actionType` é sempre `""` hoje.** O campo existe na struct e `room.go` nunca o
> preenche, no único call site que emite `turn_opened` (`announceOpenedTurn`, onde
> `open_next_action` e `pull_action` desembocam). O front **não deve** ramificar por ele.

#### O corte de `action` (design spec §4.1)

`action` nunca sai no nível `Declaration` aqui — só existem dois destinatários possíveis para
esta mensagem, e nenhum deles é "alguém que só viu a própria declaração sem rolar nada":

| Campo | Mestre (`actionwire.Full`) | Todo mundo mais, inclusive o dono do ator (`actionwire.Opened`) |
|---|---|---|
| Alvos, arma, `move.category`, nomes das perícias, `reactionKind`, `interact`, `spread`, `relativeVelocity`, `systemBias` | ✔ | ✔ |
| `move.from` (origem) e `move.position` (destino) | ✔ | ✔ para o **dono**; para os outros, **só o que a fog da peça deixa ver** — ver [abaixo](#onde-a-peça-vai-movefrom-e-moveposition-seguem-a-fog) |
| `move.stackedOn` ([movimento empilhado](#movimentos-empilhados)) | ✔ | ✔ para o **dono**; **nunca** para os outros (`service.ProjectAction`) |
| `speed.rollCheck` (actionSpeed) e `move.speed`/`move.finalSpeed` (moveSpeed) — as duas linhas de "velocidade" do spec | ✔ números | Dono recebe a rolagem. Para terceiros, nome e total, sem `skillValue` nem `attempts`. Em movimento puro imitado, só a velocidade de movimento informa o total. |
| Dados, `skillValue` e `result` de `attack.hit`, `attack.damage`, `attack.charge`, `move.charge`, `skills[]`, `defense`, `dodge`, `repel` | ✔ | corta — só `skillName` sobrevive |

**`feint` não está na tabela acima porque não segue só o corte de NÍVEL — segue primeiro o
eixo do TEMPO de `service.ProjectAction`** (a mesma função e a mesma regra que
[`match-history.md`](match-history.md) descreve para o REST, rodando aqui pela primeira vez
no lado do WebSocket):

| Destinatário | `feint` em `turn_opened` (turno ainda ABERTO) |
|---|---|
| Mestre | objeto completo, com números (`actionwire.Full`) |
| **Dono** do ator (`Viewer.SeesAllOf` verdadeiro) | objeto presente, só `skillName` — o dono nunca é o alvo da própria finta, então nada aqui esconde nada DELE |
| **Alvo que percebeu** | recebe a marca na abertura ou `feint_perceived` ao adquirir a leitura |
| Demais leitores | Ausente até a liquidação, quando `resolution_updated.feintActionId` identifica o blefe para quem vê a ação. |

**`trigger` segue a mesma lógica de dois eixos, mas sem o eixo do TEMPO** — é presença-só (o
domínio ainda não tem campos em `action.Trigger`) e o deny-list dele não depende de
`isSettled`:

| Destinatário | `trigger` em `turn_opened` |
|---|---|
| Mestre | `{}` quando a ação tem gatilho |
| **Dono** do ator | `{}` quando a ação tem gatilho — mesma razão da finta: `Viewer.SeesAllOf` |
| Qualquer outro (terceiro/bystander) | **ausente por completo, SEMPRE** — `ProjectAction` zera `Trigger` incondicionalmente para quem não é dono nem mestre, aberto ou fechado; ao contrário da finta, não há revelação depois que o turno fecha |

#### Onde a peça vai: `move.from` e `move.position` seguem a fog

**Decisão do dono do produto (2026-10-01): o movimento não chega a quem não deveria ver a
peça.** `move.from` é a posição REAL da peça no servidor (B6) e `move.position` é onde ela
está agora — copiados para todo mundo, diziam a um jogador onde estava e para onde foi uma
peça que a fog dele (ou `visible: false`) esconde, enquanto o relay ao vivo do MESMO
movimento ([`piece_moved`/`piece_removed`](#piece_moved-também-servidor--cliente-na-abertura-do-turno)) não dizia nada.

Para quem **não é mestre nem dono do ator**, os dois campos passam pelo **mesmo gate** do
relay ao vivo (`pieceMoveView`, com os polígonos de visão em cache daquele jogador, o destino
em `move.position` e o `visible` da peça). **A origem que o gate julga** é a casa em que a peça estava quando o turno
abriu. O servidor grava essa origem em `move.from` ao executar o trecho, inclusive para a
reconexão ([`openTurn`](#match_full_state)). Na imitação, a origem também fica
fixa na abertura. Um arrasto posterior do mestre não reescreve o trecho
fingido. Só o arrasto move a peça de verdade.

| O que o destinatário vê | `move` |
|---|---|
| O destino (o relay mandou `piece_moved`) | inteiro: `category`, `from`, `position` |
| Só a origem (o relay mandou `piece_removed`) | `category` e `from` — **sem `position`** |
| Nenhum dos dois, **ou** a peça é `visible: false`, **ou** o ator não tem peça no tabuleiro (o mestre a tirou depois do enfileiramento: nada anda, o relay não manda nada) | só `category` — **sem `from` nem `position`** |

Mestre e dono do ator recebem o `move` inteiro quando há deslocamento. Um trecho bloqueado ou sem destino válido sai sem coordenadas. `category` fica para todos: **que** o
ator se move é mecânica pública; **onde** não é. Os demais campos de `move` (`speed`,
`finalSpeed`) seguem o corte de nível acima, sem mudança.

**O histórico segue esta mesma regra.** No `turn_opened` ao vivo, o servidor grava o veredito
deste gate para **todo jogador da sessão** (conectado ou não; mestre e dono do ator não são
gravados), com a mesma origem julgada, e o grava com o fechamento do turno
(`action_move_viewers`). O [`GET /history`](match-history.md#o-movimento-como-foi-visto-ao-vivo--movefrom-moveposition-escapelanding)
mostra a cada leitor o `move` da action exatamente como esta tabela o deu a ele ao vivo — nada
é recalculado com o fog da hora da leitura; um turno gravado antes disso falha fechado (só
`category`).

Para um `Dash` de `[4, 4, 0]` a `[6, 4, 0]` (o do exemplo de [`action_queued`](#action_queued)), um terceiro que não enxerga nenhuma das pontas recebe:

```json
"move": {
  "category": "Dash",
  "speed": { "skillName": "Accelerate", "skillValue": 0, "attempts": { "primary": [5, 7] }, "result": 12 },
  "finalSpeed": 12
}
```

e um que via só a origem recebe o mesmo com `"from": [4, 4, 0]` — sem `position`.

> ⚠️ **O front tem que tolerar um `move` sem `from` e sem `position`.** `position` deixou de
> ser sempre presente neste protocolo (no TS: `position?: [number, number, number]`) — e
> também no [histórico REST](match-history.md), onde o `move` da action vem cortado pelo
> veredito gravado ao vivo (ver acima). Para o mestre e o dono do ator ele continua inteiro.

É este evento que abre a janela de reação: quem está em `action.targetId` pode mandar
[`attach_reaction`](#attach_reaction) a partir daqui. **`targetId` agora viaja nesta
mensagem** (dentro de `action`) — antes de B2 este era um gap real do contrato (§10); deixou
de ser.

**Disparado por:** `open_next_action` e `pull_action`.
**Dispara em seguida:** `resolution_updated` master-only do turno aberto.

> ⚠️ **Ordem garantida com `turn_closed` e `resolution_updated` (B2).** `turn_closed` →
> `resolution_updated` (liquidado) → `turn_opened` chegam nessa ordem exata a todo
> destinatário — os três viajam pela pista DIRETA (`dispatchPerPlayer`/`client.SendMessage`),
> nunca por `r.broadcast`, e são enviados pelo MESMO goroutine (o que processa
> `open_next_action`/`pull_action`/`close_turn`). Uma pista só, um remetente só: ordem de
> envio é ordem de chegada.
>
> **`piece_moved` entra na sequência em DOIS pontos possíveis, não um só:** o da fuga (do
> turno que está fechando — a que escapou, ou a que falhou com queda escolhida pelo mestre) sai
> ANTES de `turn_closed`; o da própria ação que está
> abrindo (quando ela tem `move`) sai DEPOIS do `resolution_updated` liquidado e ANTES deste
> `turn_opened` — são dois personagens e dois momentos diferentes, ver a nota equivalente em
> [`turn_closed`](#turn_closed) para o detalhe de onde cada um entra no código.
>
> Antes de B2 só `piece_moved` e `resolution_updated` (settled) estavam na pista direta;
> `turn_closed` e `turn_opened` ainda saíam por `r.broadcast` — nenhum dos dois, `turn_opened`
> incluído — e a ordem entre eles e o resto não era prometida.

#### Identidade na reconexão e na liquidação

A visão da peça agora decide as opções de contra-ataque. A identidade mostrada na ação
fica fixada na abertura, a de cada alvo na primeira inclusão e a de cada resposta na
abertura dela (se nunca abriu, no fechamento). Editar a lista durante o turno não reescreve
esses instantes em `openTurn` ou na liquidação. O vínculo opaco continua válido para
responder ao autor não identificado na abertura.

#### Ator Escondido: a mensagem reduzida

Para quem **não percebe** o ator — ele tem o efeito Escondido e o destinatário está fora da
lista dele (ver [`match-status-effects.md`](match-status-effects.md#7-quem-vê-o-quê-lista-e-visão);
o mestre e o dono do ator sempre percebem) — o `turn_opened` chega **reduzido**: sabe-se que um
turno abriu, e só. `actorId`, `actionId` e `action` **saem da mensagem** (a chave não vem) e
`actorHidden` vem `true`:

```json
{ "type": "turn_opened", "payload": { "turnId": "55555555-5555-4555-8555-555555555555", "actionType": "", "actorHidden": true } }
```

`"actionType": ""` na reduzida é **de propósito**: o tipo da ação também é do ator e não pode
vazar; a chave continua lá (vazia) para o formato da mensagem não mudar.

Numa mensagem normal `actorHidden` não vem, e `actorId`/`actionId`/`action` estão sempre lá.
A identidade do ator fica fixada na abertura. Mesmo com a mensagem reduzida, o alvo
pode responder pelas opções de [`reaction_options_updated`](#reaction_options_updated).
Copie o `actorId` da ficha e o `reactToId` opaco da opção em [`attach_reaction`](#attach_reaction).
A referência só vale para aquela ficha. Quando o servidor aceita a reação, a referência
expira e o [`reaction_attached`](#reaction_attached) do jogador omite o `reactToId` oculto.
Sem resposta, continua valendo a reação padrão.

**Alvo Escondido.** Com o ator visível, um alvo que o destinatário não percebe **sai de
`action.targetId`** (de todo destinatário que não o percebe, o dono do ator incluído) — aqui, no
[`openTurn`](#match_full_state) e no histórico — até o mestre revelá-lo. O resultado dele sai do
`resolution_updated` liquidado (ver [§6](#6-resolution_updated-tem-dois-eixos)).

### `reaction_opened`

**Direção:** servidor → cliente. **Destino:** **mesa inteira**, **uma cópia por destinatário**
— de quem é a vez de narrar, e com o quê, é estado de mesa (Fase 7, item 1; design spec §4.1).
Como `reaction` é **projetada por destinatário**, a mensagem viaja pela **pista direta**
(`dispatchPerPlayer`), um payload construído por cliente, e não por `r.broadcast`.

**O que o MESTRE vê** (`actionwire.Full`) — uma `closedEscape` (`Shift`) de `[6, 6, 0]` para
`[8, 6, 0]`, com o rótulo fechado, a entrada `Evasion` e os números:

```json
{
  "type": "reaction_opened",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "reactionId": "44444444-4444-4444-8444-444444444444",
    "reaction": {
      "uuid": "44444444-4444-4444-8444-444444444444",
      "actorId": "22222222-2222-4222-8222-222222222222",
      "reactToId": "33333333-3333-4333-8333-333333333333",
      "reactionKind": "closedEscape",
      "skills": [
        { "skillName": "Evasion", "rollCheck": { "skillName": "Evasion", "skillValue": 0, "attempts": { "primary": [7, 9] }, "result": 16 } }
      ],
      "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": {}, "result": 11 } },
      "move": {
        "category": "Shift",
        "position": [8, 6, 0],
        "speed": { "skillName": "Brake", "skillValue": 0, "attempts": {}, "result": 11 },
        "finalSpeed": 11
      },
      "dodge": { "rollCheck": { "skillName": "Reflex", "skillValue": 0, "attempts": { "primary": [7, 9] }, "result": 16 } }
    }
  }
}
```

**O que um TERCEIRO vê** (nem mestre nem dono do reator) — a mesma reação, `Opened` depois de
`ProjectAction`: o rótulo rebaixado a `escape`, sem a entrada `Evasion`, sem `consumedActionIds`,
sem os números de `dodge`; as **velocidades ficam** (decisão D1). `move.position` está aqui
**só porque este terceiro vê o destino** — ver o `move` abaixo:

```json
"reaction": {
  "uuid": "44444444-4444-4444-8444-444444444444",
  "actorId": "22222222-2222-4222-8222-222222222222",
  "reactToId": "33333333-3333-4333-8333-333333333333",
  "reactionKind": "escape",
  "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": {}, "result": 11 } },
  "move": {
    "category": "Shift",
    "position": [8, 6, 0],
    "speed": { "skillName": "Brake", "skillValue": 0, "attempts": {}, "result": 11 },
    "finalSpeed": 11
  },
  "dodge": { "rollCheck": { "skillName": "Reflex" } }
}
```

#### O corte de `reaction`

O mesmo de [`turn_opened`](#o-corte-de-action-design-spec-41) — a mesma função
(`turnActionWireLocked`), aplicada à reação:

| Destinatário | `reaction` |
|---|---|
| Mestre | `actionwire.Full` — inteira, com números |
| **Dono** do reator | `actionwire.Opened` depois de `ProjectAction`: `reactionKind` fechado (`closedDodge`/`closedEscape`) e a entrada `Evasion` **ficam**; dados, `skillValue` e `result` de `skills[]`, `dodge`, `defense`, `repel`, `move.charge` saem; velocidades ficam; `consumedActionIds` **fica** (`ProjectAction` o mantém para dono e mestre) |
| Qualquer outro (terceiro) | o mesmo `Opened`, e ainda: `closedDodge`→`dodge`, `closedEscape`→`escape`; a entrada `Evasion` de `skills[]` e `consumedActionIds` **tirados** |

> **O rebaixamento do escape fechado é cosmético.** O rótulo `closedEscape`→`escape` não esconde
> o que a mecânica já mostra: a categoria do deslocamento é fixa por tipo (`closedEscape` move
> com **Shift**, medido pelo Brake; `escape`/`escapeGuard`, com **Dash**, medido pelo
> Accelerate), e `move.category`/`move.speed.skillName` viajam a todos no `reaction_opened`; a
> barra pública também mostra que o escape fechado cobrou só a barra de movimento. É a doutrina
> de sempre — deduzir pela barra pública é legítimo, ser avisado não é: o rótulo não é
> entregue, mas a mecânica permite deduzi-lo. Escondê-lo de verdade exigiria mexer nas barras e
> no corte da categoria, o que não está decidido.

**Velocidade herdada.** Um repelir ou contra-ataque pode consumir da fila
uma finta que nunca chegou a abrir. Para preservar o segredo da declaração,
na abertura da reação e na reconexão os terceiros recebem `Legerity` e o
total da velocidade, sem `skillValue` nem `attempts`. Esse corte vale também
para o [histórico](match-history.md).

#### O `move` da reação: o destino segue a fog

Uma fuga leva um `move`, e o `move.position` dela passa pelo **mesmo portão de fog** do
[`turn_opened`](#onde-a-peça-vai-movefrom-e-moveposition-seguem-a-fog) para quem não é mestre
nem dono do reator. **A origem julgada é a casa da peça do reator na abertura** — ela não anda
ao abrir (a peça de toda fuga espera o fechamento), então é também a casa que uma reconexão lê.

**Uma reação nunca tem `move.from`** (o servidor não o deriva para reação). Por isso o veredito
"só a origem" vira o mesmo que "nenhuma das pontas":

| O que o terceiro vê | `move` da reação |
|---|---|
| O destino | `category`, `position`, velocidades |
| Só a origem, nenhuma das duas, a peça é `visible: false`, ou o reator não tem peça no tabuleiro | `category` e velocidades — **sem `position`** |

Mestre e dono do reator recebem `position` sempre.

> ⚠️ **O front tem que tolerar `reaction.move` sem `position`** — o mesmo `position?` do
> `turn_opened`.

O servidor grava, na abertura, o veredito deste portão para **todo jogador da sessão**
(conectado ou não; mestre e dono do reator não são gravados), e o grava com o fechamento do
turno, na linha da própria reação — para o histórico mostrar a cada leitor o `move` da reação
como ele o viu ao vivo.

> ⚠️ **Ordem garantida:** `reaction_opened` chega ao mestre **antes** do
> [`resolution_updated`](#resolution_updated) recomputado pela abertura — mesma pista (a
> direta), mesmo goroutine. Ordem de envio é ordem de chegada.

**Reator Escondido.** Para quem não percebe o reator (mesma regra do
[ator Escondido](#ator-escondido-a-mensagem-reduzida)), a mensagem chega reduzida:
`reactionId` e `reaction` saem e `actorHidden` vem `true` —
`{ "turnId": "…", "actorHidden": true }`. A reconexão deixa essa reação fora de
`openTurn.reactions`. E quando é o **ator do turno** que o destinatário não percebe, a reação
(visível) chega sem `reaction.reactToId` — o id da action escondida — aqui e em
`openTurn.reactions`.

**O cálculo que a abertura desencadeia continua master-only** — o `resolution_updated` que vem
junto é de turno aberto.

**Disparado por:** `open_reaction`.

### `resolution_updated`

**Direção:** servidor → cliente. **Destino: depende de dois eixos independentes — ver §6.**

> ⚠️ **O último que chega é o mais novo.** Cada `resolution_updated` é o retrato **inteiro** do
> turno, não uma diferença — o cliente substitui o que mostrava. O servidor promete que o
> mestre nunca recebe um cálculo de turno aberto mais velho que o último que já recebeu: um
> cálculo que ficou velho no caminho (ex.: o da abertura, ainda com a reação padrão sentada,
> quando o alvo já anexou outra reação) é **descartado**, não entregue atrasado. O liquidado
> (fim do turno) sai sempre. Não há `seq` no payload: a ordem de chegada basta.

```json
{
  "type": "resolution_updated",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "isSettled": false,
    "damageSkill": "Force",
    "action": {
      "skillName": "Accuracy",
      "skillValue": 14,
      "diceRolled": [6, 8],
      "total": 20,
      "isCritical": false,
      "isCriticalFailure": false,
      "margin": 3
    },
    "targets": [
      {
        "targetId": "22222222-2222-4222-8222-222222222222",
        "avoided": true,
        "defended": true,
        "dodgeTotal": 0,
        "defenseTotal": 0,
        "rawDamage": 0,
        "defenseApplied": 0,
        "projectedDamage": 0,
        "reaction": {
          "kind": "repel",
          "total": 17,
          "reactionId": "44444444-4444-4444-8444-444444444444",
          "rung": "near_miss",
          "margin": -3,
          "difference": 3,
          "stopsAttack": false,
          "opened": true
        },
        "payouts": [
          {
            "amount": -3,
            "bias": 0,
            "applies": "action_speed",
            "source": "system",
            "againstKind": "anyone",
            "againstId": "00000000-0000-0000-0000-000000000000",
            "expiresAt": "next_own_act",
            "reason": "repel: speed penalty"
          }
        ]
      }
    ],
    "pendingReactions": [
      {
        "reactionId": "44444444-4444-4444-8444-444444444444",
        "actorId": "22222222-2222-4222-8222-222222222222",
        "kind": "dodge"
      }
    ],
    "errors": [
      {
        "subject": "22222222-2222-4222-8222-222222222222",
        "kind": "unknown_target",
        "detail": "action target is neither a character nor a wall segment"
      }
    ],
    "conditions": [
      {
        "actionId": "33333333-3333-4333-8333-333333333333",
        "field": "hit",
        "bias": -1,
        "modifier": -2,
        "description": "escuridao"
      }
    ]
  }
}
```

| Campo | Notas |
|---|---|
| `isSettled` | `false` = turno aberto, cálculo provisório, **master-only**. `true` = turno fechado, é **este** o cálculo cujo dano foi aplicado. |
| `action` | O teste de acerto do atacante — **um golpe só**, compartilhado por toda a cadeia. `margin` só existe quando há CD única, isto é, **num ataque de alvo único**; num ataque multi-alvo o campo é **omitido**. **Também é omitido** para o destinatário que não percebe algum alvo Escondido do ataque (D2): como `total - margin` é a esquiva do alvo único, a margem entregaria o Escondido — inclusive o que esquivou, que não pode deixar rastro — e diria que havia um só alvo. O mestre e quem percebe o alvo mantêm a margem; o `total` segue público. |
| `action.diceRolled` | Os dados **mantidos** pelo teste (o conjunto: 2 no 2D10, 1 no D20), depois de vantagem/desvantagem. Os extras que caíram e não foram mantidos não viajam aqui — só em `attempts.extra` da ação. |
| `action.isCritical` / `isCriticalFailure` | O crítico lido nos dados mantidos ([O teste de dados](#o-teste-de-dados-vantagem-desvantagem-e-crítico)); o `total` já vem dobrado ou pela metade. |
| `action.autoFailed` | `true` quando um efeito de status fez o acerto falhar **sem rolar** (`total` 0, `diceRolled` vazio, sem crítico). **Ausente** quando `false`. Só o teste de acerto leva o campo no fio; a reação traz apenas `total`. |
| `targets` | **Na ordem da cadeia**: primeiro os alvos cuja reação foi aberta, na ordem em que o mestre as abriu; depois os demais alvos — com a reação anexada a eles, não aberta (a padrão sentada inclusive) —, na ordem de `action.targetId`. Vale para o payload aberto, o liquidado projetado, o `match_full_state.resolution` e o histórico. É assim que a ordem de abertura — que muda o desfecho — sobrevive à reconexão. Só personagens: parede não entra em `targets`. |
| `targets[].avoided` | O golpe **não acertou este alvo, por qualquer meio**: esquiva, fuga, aparo, ou um aparo anterior que parou a corrente. **Não** é "esquivou" — pergunte a `reaction.kind` se a distinção importa. |
| `targets[].attackStopped` | `true` quando um Repelir anterior interrompeu o golpe antes deste alvo, inclusive se ele escolheu `nothing`. Nesse caso, `avoided` vem `true`. Quem percebe o personagem que repeliu vê o resultado habitual. Quem percebe só o atacante recebe `attackStopped` sem o resultado de quem repeliu. Quem não percebe nenhum dos dois não recebe a entrada do alvo seguinte. Ausente quando `false`. Ver §6. |
| `targets[].projectedDamage` | **Projeção.** O dano deste golpe só muda a Vida no fechamento do turno. É o dano **final** deste alvo: num acerto crítico, já dobrado. |
| `targets[].criticalDamage` | `true` quando o acerto crítico **dobrou** o dano final deste alvo (só se havia dano: 0 continua 0 e o campo fica ausente). Cada alvo dobra o que ele mesmo toma; o resíduo que segue na cadeia não é dobrado. Segue a visibilidade do `projectedDamage` (é um fato sobre o dano). **Ausente** quando `false`. |
| `targets[].dies` | **Só o mestre.** `true` quando, aplicado este dano, o HP do alvo ficaria **abaixo do mínimo** da barra (e ele ainda não está Morto). É **prévia**, por alvo e **não cumulativa** entre os turnos (cada resultado olha o HP atual da ficha); nada é aplicado antes do fechamento. Zerado para todo leitor que não é o mestre, com o turno aberto **ou** liquidado: a mesa sabe da morte pelo status `dead`, através da névoa ([`match-status-effects.md`](match-status-effects.md#morto-dead)). Muda quando o HP muda (inclusive a volta do Morto). **Ausente** quando `false`. |
| `targets[].stun` | O teste de Tenacidade contra o dano final (fase 3, PR 2): só o mestre com o turno aberto; no liquidado, o mestre com o `outcome` e o jogador que lê o teste com a forma cortada. Ver [Mudanças da fase 3, PR 2](#resolution_updatedtargetsstun--o-atordoamento-depois-do-dano). **Ausente** sem dano final. |
| `targets[].reaction` | A reação **deste alvo, aberta ou não** — a `default` que o servidor sentou para quem não respondeu inclusive (2026-10-12). **Ausente** só quando o turno não tem reação nenhuma para o alvo (o servidor senta uma para todo personagem que o ataque nomeia, então isso não acontece ao vivo; resoluções gravadas antes de 2026-10-12 não têm a chave para as passivas) — `omitempty` **omite a chave**, não emite `null`; em TypeScript, `reaction?: ReactionResultPayload`. |
| `reaction.opened` | `true` quando o mestre deu a palavra a ela. Uma não aberta entra no cálculo do mesmo jeito, depois de todas as abertas. |
| `reaction.rung` | `success` para toda margem ≥ 0, `near_miss` para aparo e `failure` quando o golpe entra. Ausente fora de repelir. O histórico antigo também aceita `great_success`. |
| `reaction.margin` / `difference` | `margin` é Repelir menos acerto. `difference` é o módulo da falta no aparo e zero nos demais resultados atuais. Para o saldo assinado, ler `payouts`. |
| `targets[].escape` | O veredito de uma **fuga** (`escape`, `escapeGuard`, `closedEscape`) — **ausente** fora delas. `escaped` = `movePassed` **e** `dodgePassed` (os dois contra o acerto do atacante); só aí `avoided` é `true`. Ver [`open_reaction`](#open_reaction). |
| `escape.awaitsMaster` | `true` = falhou **e** o mestre não escolheu onde a peça cai: no fechamento, ela fica onde está. Num payload liquidado (e no histórico), lê-se "ficou". |
| `escape.landing` | Onde o mestre pôs a peça ([`edit_action`](#edit_action) `escapeLanding`), `[col, row, z]` — **presente só enquanto a fuga falha** e há escolha. Uma fuga que escapa não o mostra, mesmo com escolha guardada: vai ao destino. **No payload liquidado, sujeito à fog** — ausente para quem não é mestre nem dono do personagem e não enxerga a casa onde a peça caiu (ver §6, item 5). |
| `targets[].payouts` | O que a reação **deste alvo rendeu**: o bônus ou a penalidade do aparar, a reserva da esquiva ou do escape fechado. No round livre, a reação fechada usa o menor teste e não gera reserva. Ausente quando não rendeu nada. **Sujeito à projeção** — ver §6. |
| `reaction.stopsAttack` | É a contribuição **deste** aparo, não se alguém antes na corrente já parou o ataque. |
| `reaction.systemBias` | A **Desvantagem que o próprio motor** pôs nas velocidades da reação (`actionSpeed` e, se ela move, `moveSpeed`): `-1` quando ela consumiu uma ação da fila (menos a fuga para o mesmo destino do movimento consumido) ou quem reage cancelou antes nesta rodada (ver [`attach_reaction`](#attach_reaction)). **Ausente** = nenhuma. Acumula com o viés que o mestre der no `edit_action` e com o dos efeitos de status: os níveis **somam e se cancelam** (um `+1` do mestre anula o `-1` do sistema; `+2` deixa uma vantagem líquida de 1 nível). O mesmo valor de `systemBias` da ação ([`reaction_opened`](#reaction_opened)), aqui para o painel não precisar cruzar mensagens. |
| `pendingReactions` | Reações **anexadas e ainda não abertas** — a padrão sentada e o `nothing` inclusive. **Sempre master-only**, mesmo num payload liquidado. É a lista de tarefas do mestre (de quem ainda pode ganhar a palavra), não estado de mesa. A reação não aberta **está** no cálculo (em `targets[].reaction`, com `opened: false`); esta lista é o que deixa o mestre escolher a ordem. |
| `pendingReactions[].reactToId` | Id do golpe que recebe a reação. Vale também na recusa de fechamento. |
| `pendingReactions[].seated` | `true` na reação padrão que o servidor sentou para um alvo que ainda não respondeu — "ainda calado" × "escolheu a padrão". Ausente quando o alvo respondeu. |
| `pendingReactions[].kind` | O tipo da reação. **Com efeitos de status, a sentada segue os status do alvo:** `"default"` (inteira, ou só com as passivas que os status permitem) ou **`"nothing"` com `seated: true`** quando o alvo não pode reagir ou perdeu as duas passivas (esquiva por reflexo e defesa padrão). O front não pode assumir que `seated` implica `default`. |
| `pendingReactions[].arrival` | A ordem em que a reação foi anexada neste turno (`1` = a primeira), contando as já abertas. |
| `pendingReactions[].systemBias` | Como `reaction.systemBias`, para a reação ainda não aberta. |
| `pendingReactions[].speed` | A **chave** da reação: o resultado da velocidade de ação dela — o mesmo número que ordena a fila de ações. **Ausente** numa reação que não rola velocidade (esquiva, esquiva fechada, não fazer nada). A ordem de abrir continua sendo do mestre; isto é o que ele lê para decidir. |
| `walls` | O que o turno fez a **cada parede** que mirou, na ordem de `targetId`. **Ausente** sem parede. Projeção como `targets`: com o turno aberto, só o mestre; fechado, todos — menos uma `secret_door` não revelada, que só o mestre vê. Ver abaixo. |
| `errors` | **Sempre master-only.** Faltas do **motor**, não do jogo — ver abaixo. Ausente numa resolução limpa. |
| `hiddenTargetsHit` | Quantos golpes **acertaram** um alvo Escondido que **este destinatário não percebe** (dono do produto, D2). **Só o número**: nenhum id, valor, reação ou posição — o alvo segue fora de `targets` e de `targetId`. O front mostra "Desconhecido 1..N" a partir da contagem (dois alvos anônimos no mesmo turno = "Desconhecido 1" e "Desconhecido 2"). Um alvo que esquivou, aparou ou foi barrado antes na cadeia **não conta**: a mesa não pode saber que havia alguém ali. **Ausente** (`omitempty`) = nenhum; o mestre e o dono do alvo **nunca** o recebem (percebem o alvo e veem o resultado real). Depois da revelação do mestre o destinatário percebe o alvo: o resultado real volta e a contagem cai. Segue o eixo do TEMPO de `targets` (turno aberto: só o mestre recebe a resolução; assentado: todos). |
| `damageSkill` | A perícia que mediu o dano: `Force` no golpe comum e `Grab` no agarrão (somente leitura). **Ausente** sem ataque. Segue o eixo de `rawDamage`: com o turno aberto, só o mestre; fechado, todos. |
| `conditions` | As condições do mestre **em vigor** no turno aberto: uma entrada por rolagem com condição, no formato de uma entrada de `edit_action.conditions` mais `actionId` (sempre o ID real, inclusive da ação do turno). **Só o mestre, só com turno aberto** — nunca no payload liquidado, nunca no histórico (a condição fica gravada dentro da ação, na tabela `actions`). É o que o editor do mestre mostra depois de recarregar. Ausente = nada editado. `field: "defense"` numa reação é a defesa padrão dela. |

**`walls[]`** — `{ wallId, kind, effectiveDamage, hp, maxHp, destroyed, open, failure? }`:

- `kind: "attack"`: `effectiveDamage` é o dano depois da resistência (zero numa parede
  indestrutível, `maxHp: 0`) **e, num acerto crítico, dobrado** (o rebote não muda). O acerto contra
  uma parede é derivado (e, se o viés o pede, tira os dados que faltam) como o de um personagem —
  com os efeitos de status do atacante e o crítico; `hp` e `destroyed` são a parede **como o fechamento a deixará**.
  **O golpe numa parede cai no fechamento do turno**, junto com o dano nos personagens — por isso
  as edições do mestre no dano (modificador) valem para a parede, e o
  `wall_hp_changed` sai no fechamento (antes: na abertura).
- `kind: "interact"`: a parede **como a abertura a deixou** (a interação continua caindo na
  abertura, com o passo que chega nela). `failure` quando nada mudou: `"locked"` (personagem
  tentou abrir passagem trancada), `"noRoll"` (`lockpick`/`examine`: nenhuma regra liga
  o teste de perícia ao desfecho da parede), `"notApplicable"` (o resto).
- Parede **destruída** não entra: um golpe ou uma interação nela não produz resultado.

**Um `payout` é um modificador acumulado no personagem**, escrito na ficha dele no fechamento
do turno. Os campos:

| Campo | O que é |
|---|---|
| `amount` | Ajuste **plano** no total. |
| `bias` | Vantagem/desvantagem **nos dados** (−1/0/+1). Moeda diferente de `amount`: muda COMO a rolagem é lida, não é um número que se some a ela. |
| `applies` | Que dimensão isso move: `action_speed` ou `dodge`. Há mais de um tipo de reserva no sistema e elas não são intercambiáveis. |
| `source` | `system` ou `master`. |
| `againstKind` | `anyone` · `only` · `all_but`. **É o ponto do payout**: diz QUEM pode contá-lo. |
| `againstId` | O personagem em que `only`/`all_but` se apoiam. **Zero UUID** em `anyone` — que é exatamente o que esse caso significa, não um buraco. |
| `expiresAt` | `next_own_act` · `end_of_turn` · `end_of_round`. Os três payouts do duelo (bônus do repelir, penalidade do aparar, reserva da esquiva fechada) nascem `next_own_act`: podem ser gastos pela ação ou reação do dono que usa velocidade de ação. A primeira espera que aproveita o bônus ou a penalidade gasta esse ajuste e preserva a reserva da esquiva. Os três vencem também quando o fluxo disputado termina para o dono ([`combat-engine.md`](../match/combat-engine.md), "Até quando vale um modificador do duelo"). `next_turn` só aparece em turnos gravados antes de 2026-12-19 (a regra antiga); leia-o como `next_own_act`. Nenhum valor é para cálculo no front: só rótulo. |
| `reason` | Texto para humano. Não parseie. |

> ⚠️ `applies`, `source`, `againstKind` e `expiresAt` são **snake_case**, como `rung`: são
> valores de enum do domínio serializados como estão, não tags de struct.

**`errors` não é mensagem de erro.** A presença de uma entrada não quer dizer que a operação
falhou: o turno resolveu, os números acima são reais, e **um pedaço da colisão está faltando
neles**. `kind` é o discriminador estável; `detail` é prosa para humano e **não deve ser
parseado**.

| `kind` | O que significa |
|---|---|
| `unknown_target` | Um alvo da ação que o motor não conseguiu classificar — nem personagem, nem parede. |
| `missing_sheet` | Um personagem no tabuleiro cuja ficha não chegou ao resolvedor. **Esse alvo não produziu entrada em `targets`.** `subject` nomeia a ficha faltante (pode ser a do **ator**). |
| `no_attack` | Guarda defensiva, inalcançável pelo único call site atual. |

**Disparado por:** `open_next_action`, `pull_action`, `attach_reaction`, `open_reaction`,
`edit_action`, `close_turn`.

### `action_edited`

**Direção:** servidor → cliente. **Destino:** **só o mestre** (é ack de `edit_action`).

```json
{
  "type": "action_edited",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "actionId": "33333333-3333-4333-8333-333333333333"
  }
}
```

Não carrega número nenhum: a resolução recomputada viaja no `resolution_updated` seguinte,
projetada como qualquer outra. Numa edição de ação **na fila**, `turnId` é o UUID zero e o que
segue é o `action_queued` que redescreve a ação (e o `bars_updated`), não uma resolução.

### `close_turn_refused`

**Direção:** servidor → cliente. **Destino:** **só o mestre** — nomeia reações que a mesa
ainda não viu.

```json
{
  "type": "close_turn_refused",
  "payload": {
    "turnId": "55555555-5555-4555-8555-555555555555",
    "pendingReactions": [
      {
        "reactionId": "44444444-4444-4444-8444-444444444444",
        "actorId": "22222222-2222-4222-8222-222222222222",
        "kind": "repel"
      }
    ]
  }
}
```

**Nada foi fechado.** Este payload é o conteúdo do diálogo de confirmação, computado pelo
servidor — o front desenha, o back decide que o diálogo é necessário (e é por isso que o
critério é verificável sem front nenhum).

**O retry é `close_turn` com `confirm: true`.** Ver [`close_turn`](#close_turn).

**Disparado por:** `close_turn` sem `confirm` com reações anexadas e não abertas.

### `turn_closed`

**Direção:** servidor → cliente. **Destino:** **mesa inteira** — que um turno acabou é
estado de mesa, e a mesma mensagem vai para todo mundo (nada aqui é projetado). Desde B2
(design spec §4.2) viaja pela pista DIRETA (`dispatchPerPlayer`), não mais por `r.broadcast`
— ver a ⚠️ de ordem abaixo para o porquê.

```json
{ "type": "turn_closed", "payload": { "turnId": "55555555-5555-4555-8555-555555555555" } }
```

**Os números viajam separado**, no `resolution_updated` projetado que vem em seguida.

**Disparado por:** [`close_turn`](#close_turn), [`open_next_action`](#open_next_action) e
[`pull_action`](#pull_action) — os **três** verbos que fecham um turno.

> **O fechamento implícito emite igual ao explícito.** `open_next_action` e `pull_action`
> fecham o turno aberto a caminho de abrir o próximo, e esse fechamento sai com o mesmo
> `turn_closed`, no mesmo ponto da sequência: depois das fugas e da persistência, **antes**
> do [`turn_opened`](#turn_opened) do turno seguinte. A mesa tem que ver o turno acabar
> antes de ver o próximo começar — qual verbo o mestre usou não muda o que a mesa ouve.

> ⚠️ **A ordem contra `resolution_updated` e `turn_opened` AGORA é promessa (B2).** Antes de
> B2, `turn_closed` E `turn_opened` saíam por `r.broadcast` enquanto `resolution_updated`
> (liquidado) já ia direto para a fila de cada cliente — dois caminhos diferentes, sem ordem
> de **chegada** garantida entre eles, mesmo enfileirando `turn_closed` primeiro no código.
> **Isso mudou:** `turn_closed` e `turn_opened` passaram para a MESMA pista direta que
> `resolution_updated` (settled, quando aplicável) já usava — `turn_opened` NÃO estava nela
> antes de B2, é o próprio B2 que o move para lá — e agora os três, e o `piece_moved` que
> cada um deles pode preceder ou seguir, são enviados pelo MESMO goroutine.
>
> A sequência exata, quando os dois `piece_moved` possíveis acontecem, é `[piece_moved da
> fuga, se a peça dela sair do lugar]` → `turn_closed` → `resolution_updated` (liquidado) →
> `[piece_moved da nova ação, se ela tiver `move`]` → `turn_opened` — são DOIS
> `piece_moved` diferentes, não um só: o da fuga é de um personagem do turno que ACABOU e sai
> antes do fechamento (`applyClosedEscapes`, antes de `persistBoard`); o da nova ação é do
> personagem do turno que ABRE e sai depois da resolução liquidada, dentro de
> `announceOpenedTurn` (`applyOpenedMove`, antes do `dispatchPerPlayer` de `turn_opened`). Uma
> pista, um remetente: ordem de envio é ordem de chegada, para qualquer destinatário — não só
> para quem tem um atalho de posse. Ver a nota equivalente em [`turn_opened`](#turn_opened).

### `character_hp_changed`

O servidor envia ao mestre, ao dono e aos jogadores que têm [permissão para
acompanhar as barras](match-status-effects.md#set_vital_viewers) e enxergam o personagem no envio.

```json
{
  "type": "character_hp_changed",
  "payload": {
    "characterId": "22222222-2222-4222-8222-222222222222",
    "hp": 84,
    "maxHp": 100,
    "hpChange": -16
  }
}
```

| Campo | O que é |
|---|---|
| `characterId` | UUID da ficha — o mesmo ID que a peça do tabuleiro e `bars_updated.characters[].characterId` carregam. |
| `hp` | O valor que a ficha tem **agora** (**pode ser negativo**: a barra de vida desce até o mínimo da ficha, e um golpe grande deixa o valor exato, −40 continua −40), já aplicado. No caso do dano de combate, a gravação entra na transação do turno que o aplicou (se ela falhar, a mensagem sai igual: o dano vale na mesa, mas não sobrevive a um reinício; ver [§9](#reinício-recarga-queda)). |
| `maxHp` | O máximo da mesma barra de vida, para o cliente desenhar a barra sem um round trip REST. |
| `hpChange` | A variação do HP, com o **sinal natural**: `hp − hp de antes`. **Negativo = perdeu** (o exemplo acima: `-16`), **positivo = ganhou** — a volta do Morto de −40 para 5 sai `+45`. É o que deixa uma linha de histórico dizer "−16" ou "+45" sem diffar dois snapshots. |

**É o número APLICADO, não a projeção.** `resolution_updated` carrega o ensaio
(`projectedDamage`) enquanto o turno está aberto. Só o fechamento aplica o dano do turno. Quem
desenha a barra de vida escuta esta mensagem, não aquela.

O [ajuste manual de Vida](match-status-effects.md#adjust_status_bar) também envia
`character_hp_changed` a quem vê a barra. O ajuste vale na hora, inclusive durante um
turno aberto. Nesse caso, a gravação espera o fechamento e a prévia de morte é recalculada.
Se outro pedido já tiver mudado a Vida antes do envio, o aviso desatualizado é descartado.
Use `hp` para atualizar a barra, pois `hpChange` descreve apenas a mudança que gerou o aviso.

Cada leitor recebe uma mensagem por personagem afetado que pode acompanhar.
O mestre recebe uma cópia por ficha, inclusive para NPCs. O acesso às barras
de um NPC é individual e preserva as restrições da ficha por REST. A Vida
de uma parede continua pública para quem a enxerga.

**Disparado por:** [`close_turn`](#close_turn), [`open_next_action`](#open_next_action) e
[`pull_action`](#pull_action) — os **três** verbos que fecham um turno, exatamente como
[`turn_closed`](#turn_closed). Sai **depois** da persistência (ninguém recebe um número que o
banco ainda não tem) e **antes** do `turn_closed` do mesmo fechamento. Quando o dano mata, a ordem é
`character_hp_changed` → `action_cancelled` (as ações da fila que o Morto tirou) →
`status_effects_updated` (o `dead`) → `turn_closed`.

**Também sai de [`remove_status_effect`](match-status-effects.md#desfazer-a-morte-remove_status_effect-com-hp)
do `dead`** com o HP com que o personagem volta (só quando o HP mudou), a quem vê a barra, depois de
tentar gravar. Fora de turno a gravação é a **mesma transação** da remoção; dentro de um turno, vai
com o fechamento. A mesma regra vale para uma ficha cujo fechamento anterior **falhou** ao gravar: a
próxima gravação fora de turno (inclusive uma mudança de status) a leva junto.

> ⚠️ **Não sai quando o dano é zero.** Só o que foi de fato escrito na ficha vira mensagem:
> um ataque esquivado, ou aparado até sobrar nada, fecha o turno sem nenhum
> `character_hp_changed`. Quem quiser saber que houve um ataque que não machucou lê o
> `resolution_updated` liquidado.

### `round_closed`

**Direção:** servidor → cliente. **Destino:** **mesa inteira**.

```json
{ "type": "round_closed", "payload": { "roundMode": "Race" } }
```

A rodada acabou porque **nenhuma ação na fila conseguia mais pagar o preço** — nenhum turno foi
aberto. As ações que ficaram na fila guardam a rolagem que já fizeram e pertencem à próxima
rodada.

**Disparado por:** `open_next_action`, e só ele.

**Já gravado quando chega** (dono do produto, 2026-10-02 — um comando do mestre, uma transação):
o `finishedAt` da rodada que acabou e a linha da rodada que nasceu no lugar dela vão juntos, na
transação do turno que o mesmo `open_next_action` fechou — ou, se ele não fechou turno nenhum,
numa transação só deles. Nunca um sem o outro: o banco nunca fica com duas rodadas abertas na
cena, nem com nenhuma. Se essa gravação falhar, a sala guarda o fim da rodada e o grava, na
mesma transação, com a próxima gravação da rodada seguinte (um fechamento de turno, uma master
action, uma troca de regime, um `change_scene`) — a rodada seguinte nunca nasce aberta ao lado
da anterior ainda aberta no banco. O `change_scene` faz o mesmo com o par antigo quando ele nunca
virou linha ou quando fechá-lo no banco falha: ele vai, fechado, na transação que grava o par
novo.

### `round_mode_changed`

**Direção:** servidor → cliente. **Destino:** **mesa inteira** — o regime é público: todo
mundo precisa saber se as barras estão correndo.

```json
{ "type": "round_mode_changed", "payload": { "mode": "Race" } }
```

**Gravado antes de emitido.** Entre turnos, a troca efetiva já está em `match_events` e em
`rounds.mode` quando esta mensagem sai. Um `GET /history` que comece depois de recebê-la já a
traz. Com turno aberto, a mesa recusa o pedido e não anuncia o regime.

### `scene_changed`

**Direção:** servidor → cliente. **Destino:** **mesa inteira**.

```json
{
  "type": "scene_changed",
  "payload": {
    "sceneId": "55555555-5555-4555-8555-555555555555",
    "category": "battle",
    "briefInitialDescription": "Arena"
  }
}
```

**O regime volta a `Free`.** O round que nasce com a cena nova é sempre `Free`, e o servidor não
manda `round_mode_changed` para isso: ao aplicar `scene_changed`, zere o regime local para `Free`.

**Gravado antes de emitido.** O par antigo (cena e round) já foi fechado e o novo já existe no
banco quando esta mensagem sai (`change_scene` recusa turno aberto). Um `GET /history` que comece
depois de recebê-la já traz a cena nova. Se a gravação falhar, o par fica marcado e vai na
próxima gravação que der certo — o histórico se atrasa, mas não perde a cena.

### `master_action_enqueued`

**Direção:** servidor → cliente. **Destino:** no caminho 3, o mestre recebe o eco inteiro e cada
jogador recebe o eco sem os alvos que não vê, Escondidos para ele ou fora da visão (a mesma regra
de `bars_updated` e da lista de status; o dono do personagem sempre o vê; `targetIds` pode vir `[]`, nunca
`null`). Não é broadcast: sai pela via direta, um payload por destinatário
(decisão do dono, 2026-12-07). **Só o mestre** nas ações de peça (caminho 0) — o eco carrega a posição, e para peça oculta
isso vazaria para a mesa.

**Gravado antes de emitido — fora de turno.** Sem turno aberto, a master action já está em
`master_actions` quando esta mensagem sai, e um `GET /history` que comece depois de recebê-la já
a traz. **Com turno aberto, não:** ela é gravada no fechamento do turno, na mesma transação
dele, e só aparece no histórico depois do `turn_closed`.

No caminho 3 é o eco do `MasterActionPayload` recebido (para o mestre, literal):

```json
{
  "type": "master_action_enqueued",
  "payload": {
    "targetIds": ["22222222-2222-4222-8222-222222222222"],
    "skills": [ { "skillName": "Accuracy" } ],
    "actionSpeed": { "skillName": "Legerity" }
  }
}
```

Nas ações de peça é o que foi **aplicado**: `targetIds` e `move: { "position": [...] }`
(sem `category`/`speed`/`charge`, que são ignorados), ou `remove: {}`.

**Disparado por:** `enqueue_master_action` nos caminhos 0 (peça) e 3 (sem `interact`).

### `master_action_recorded`

**Direção:** servidor → cliente. **Destino:** o mestre e cada jogador que **pode ler** o
registro no histórico (`masteraction.Record.ProjectFor`: quem tem entrada em `master_action_viewers` — quem viu
a ação ao vivo). Mais ninguém: um jogador que não viu nada não fica sabendo que o mestre agiu.

```json
{ "type": "master_action_recorded", "payload": { "kind": "wallInteract" } }
```

Sai **depois** que uma master action **sem turno aberto** virou linha em `master_actions` — é o
sinal para (re)buscar `GET /history`. Existe porque as notícias de tabuleiro
(`wall_state_changed`, `wall_hp_changed`, `piece_moved`, `wall_revealed`) saem **antes** da
gravação: um refetch disparado por elas corria contra o insert e voltava sem a ação. `kind` é o
`masteraction.Kind` (`wallInteract`, `revealWall`, `movePiece`, `placePiece`, `removePiece`);
o cliente não precisa dele para nada além de log.

Com turno aberto não há esta mensagem: a ação é gravada no fechamento, junto do turno, e o
`turn_closed` já é o sinal. Uma falha de gravação também não a emite.

**Disparado por:** `enqueue_master_action`, quando a gravação fora de turno dá certo.

### `npc_added`

**Direção:** servidor → cliente. **Destino:** **SÓ O MESTRE** (decisão do dono, 2026-11-17; antes era a mesa inteira). Jogador nenhum o recebe, nem no lobby. Um NPC chega aos jogadores como qualquer peça: pela névoa (`piece_moved`, `map_full_state`) e, se o jogador o enxerga, em `bars_updated`; os status dele seguem a visão (ver [`match-status-effects.md`](match-status-effects.md#7-quem-vê-o-quê-lista-e-visão)).

```json
{
  "type": "npc_added",
  "payload": { "characterId": "44444444-4444-4444-8444-444444444444" }
}
```

Só o `characterId`. É o ack do MESTRE e o sinal para ELE (re)buscar a ficha por REST — a
mesma forma de [`scene_changed`](#scene_changed) e
[`master_action_enqueued`](#master_action_enqueued): o evento anuncia que algo mudou, não
carrega a coisa que mudou.

⚠️ **Só o mestre consegue buscar essa ficha** (e por isso só ele recebe a mensagem). `GetCharacterSheetUC.GetCharacterSheet`
(`internal/application/character_sheet/get_character_sheet.go:64-119`) só devolve uma ficha
para o `master_uuid` dela, para o `player_uuid` dela, ou para o mestre da campanha — nessa
ordem de checagem. Uma ficha de NPC tem `player_uuid == null`, então um jogador comum que
tentar buscá-la (`GET /charactersheets/{uuid}`) cai em `auth.ErrInsufficientPermissions`
(403), a menos que por acaso seja o mestre da campanha. O (re)fetch por REST que ele sugere só faz sentido para quem tem permissão de
lê-la: o mestre. **Os jogadores aprendem que o NPC existe pela peça que aparece no
tabuleiro, se a enxergam, e pelo `bars_updated.characters` que a vista deles passa a incluir** (que já traz `characterId`, carry e saldo)
— não pela ficha completa, que não é deles para ver. Um NPC fora da vista (ou Escondido) não aparece a ninguém.

Os `bars_updated.characters` dos jogadores listam só os personagens que cada um é dono ou enxerga (ver [`bars_updated`](#bars_updated)); o do mestre, todos.

Com a sessão viva, o mestre recebe `npc_added` e depois
[`character_vitals_updated`](match-status-effects.md#character_vitals_updated).
Na sequência, `syncSight` atualiza barras de ação e efeitos de quem teve mudança de visão.
O `bars_updated` leva um `seq` novo. Um `match_full_state` repetiria o `seq` atual por
contrato (ver a nota de `bars.seq` em [`match_full_state`](#match_full_state), abaixo) —
reenviá-lo aqui deixaria um `bars_updated` atrasado, do MESMO `seq` e sem o NPC, ser aplicado
por cima e apagar o NPC da tela. `bars_updated` é o caminho documentado para "qualquer coisa
que mexe nas barras", e é o único que incrementa `seq`. Mesmo assim `bars_updated.characters` já basta para
desenhar o NPC nas barras, então o front não precisa esperar o `npc_added`.

**Sem sessão viva (lobby), não há `bars_updated` nenhum atrás** — não existem barras para
publicar. `npc_added` ainda sai, como confirmação de que o roster no banco mudou; o NPC só
entra em combate quando a sala nascer (ver [`add_npc`](#add_npc)).

**Disparado por:** [`add_npc`](#add_npc) aceito — com sessão viva ou não.

### `npc_cards`

**Direção:** servidor → cliente. **Destino:** **só jogador**, por conexão. O mestre **nunca** o
recebe (ele tem as fichas por REST e o `npc_added`).

```json
{
  "type": "npc_cards",
  "payload": {
    "cards": [
      {
        "characterId": "44444444-4444-4444-8444-444444444444",
        "nickName": "Uvogin",
        "avatarUrl": "https://…/avatar.png",
        "masterUuid": "11111111-1111-4111-8111-111111111111"
      }
    ]
  }
}
```

O card de um NPC: nome (`nickName` do perfil da ficha), avatar (`avatarUrl`, **omitido** quando a
ficha não tem) e dono (`masterUuid`, o mestre da partida). Só NPCs — personagens de jogador vêm
da lista de participantes por REST. `cards` vem ordenado por `characterId` e tem ao menos um.

**Quando chega:** **logo antes da primeira mensagem desta conexão que cita o NPC** — qualquer
uma: peça (`piece_moved`, `map_full_state`), barras (`bars_updated`), status
(`status_effects_updated`), turno (`turn_opened`), reação (`reaction_opened`), resultado
(`resolution_updated`), estado completo (`match_full_state`), anotação de turno. A ordem é
garantida: o card entra na fila da conexão imediatamente antes da mensagem que o pede, e
mensagem nenhuma se mete entre os dois. Vários NPCs citados pela mesma mensagem vêm num
`npc_cards` só. Cada NPC vai **uma vez por conexão**: a segunda mensagem que o cita não traz
card de novo.

**Nunca para quem não percebe um Escondido.** Um NPC Escondido para o jogador (ver
[`match-status-effects.md`](match-status-effects.md) §7) não ganha card — nem quando uma
mensagem reduzida (`actorHidden`) fala do turno dele: ele continua "Desconhecido". Quando o
Escondido sai (ou a lista passa a incluí-lo), o card chega antes da próxima mensagem que o cita.

**Não põe o NPC na lista.** O card só dá nome e rosto a um id; a lista de personagens do
jogador continua sendo os dele mais os que ele vê nas barras. Guardar o card e usá-lo quando o
id aparecer.

**Reconexão recomeça:** o registro é por conexão. Uma conexão nova recebe os cards de novo, antes
da primeira mensagem que cita cada NPC (em geral o `map_full_state` ou o `match_full_state`).

**Disparado por:** nenhum comando — sai sozinho, antes da mensagem que precisa dele.

### `match_full_state`

**Direção:** servidor → cliente. **Destino:** quem **conecta ou reconecta**, sempre que a
partida já tem sessão viva (combate em andamento). **Não sai** enquanto a partida está só no
lobby — não há combate para sincronizar, e `buildMatchFullStateLocked` devolve `nil`.

`map_full_state` cobre o tabuleiro e só. Quem chegava no meio — ou reconectava, e o hook do
front reconecta até cinco vezes sozinho — ficava sem barras, sem regime, sem cena, sem turno
aberto, sem reações pendentes e, se fosse o mestre, sem a fila de ações, até alguma coisa
mudar por acaso. É essa lacuna que esta mensagem fecha.

```json
{
  "type": "match_full_state",
  "payload": {
    "scene": {
      "sceneId": "66666666-6666-4666-8666-666666666666",
      "category": "battle",
      "briefInitialDescription": "Arena"
    },
    "roundMode": "Race",
    "bars": {
      "seq": 7,
      "prices": { "action": 14, "move": 12 },
      "characters": [
        {
          "characterId": "11111111-1111-4111-8111-111111111111",
          "actionBalance": -2.5,
          "moveBalance": 0,
          "actionSpeeds": [16, 14],
          "moveSpeeds": [12]
        }
      ],
      "order": [
        { "actorId": "22222222-2222-4222-8222-222222222222", "bars": ["action"], "key": 18 }
      ]
    },
    "openTurn": {
      "turnId": "55555555-5555-4555-8555-555555555555",
      "actorId": "11111111-1111-4111-8111-111111111111",
      "actionId": "33333333-3333-4333-8333-333333333333",
      "action": {
        "uuid": "33333333-3333-4333-8333-333333333333",
        "actorId": "11111111-1111-4111-8111-111111111111",
        "targetId": ["22222222-2222-4222-8222-222222222222"],
        "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 } },
        "attack": {
          "weapon": "Sword",
          "hit": { "skillName": "Accuracy", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 },
          "damage": { "skillName": "Force", "skillValue": 0, "attempts": { "primary": [4] }, "result": 4 },
          "relativeVelocity": 0
        }
      },
      "reactions": [
        {
          "uuid": "44444444-4444-4444-8444-444444444444",
          "actorId": "22222222-2222-4222-8222-222222222222",
          "reactToId": "33333333-3333-4333-8333-333333333333",
          "reactionKind": "closedEscape",
          "skills": [
            { "skillName": "Evasion", "rollCheck": { "skillName": "Evasion", "skillValue": 0, "attempts": { "primary": [7, 9] }, "result": 16 } }
          ],
          "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": {}, "result": 11 } },
          "move": {
            "category": "Shift",
            "position": [8, 6, 0],
            "speed": { "skillName": "Brake", "skillValue": 0, "attempts": {}, "result": 11 },
            "finalSpeed": 11
          },
          "dodge": { "rollCheck": { "skillName": "Reflex", "skillValue": 0, "attempts": { "primary": [7, 9] }, "result": 16 } }
        }
      ]
    },
    "resolution": {
      "turnId": "55555555-5555-4555-8555-555555555555",
      "isSettled": false,
      "action": { "skillName": "Accuracy", "skillValue": 14, "diceRolled": [6, 8], "total": 20, "isCritical": false, "isCriticalFailure": false },
      "targets": []
    },
    "queue": [
      {
        "actionId": "33333333-3333-4333-8333-333333333333",
        "actorId": "11111111-1111-4111-8111-111111111111",
        "bars": ["action"],
        "action": {
          "uuid": "33333333-3333-4333-8333-333333333333",
          "actorId": "11111111-1111-4111-8111-111111111111",
          "targetId": ["22222222-2222-4222-8222-222222222222"],
          "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 } },
          "attack": {
            "weapon": "Sword",
            "hit": { "skillName": "Accuracy", "skillValue": 0, "attempts": { "primary": [6, 8] }, "result": 14 },
            "damage": { "skillName": "Force", "skillValue": 0, "attempts": { "primary": [4] }, "result": 4 },
            "relativeVelocity": 0
          }
        }
      }
    ]
  }
}
```

**O exemplo acima é o que o MESTRE vê** (`queue` presente, `ownQueue` ausente). A reação aberta
em `openTurn.reactions` vem `actionwire.Full`, igual ao [`reaction_opened`](#reaction_opened) que o
mestre recebeu ao vivo. `ownReactions` está **ausente** porque o reator (`2222…`) é personagem
de jogador, não NPC do mestre — o mestre só recebe em `ownReactions` as reações dos NPCs dele; o dono do
`2222…`, ao reconectar, a recebe em `ownReactions` (ver a tabela abaixo). Um jogador
que reconecta com a MESMA ação ainda na fila vê o espelho — `queue` ausente, `ownQueue`
presente com a versão em `actionwire.Declaration` da mesma entrada:

```json
{
  "type": "match_full_state",
  "payload": {
    "roundMode": "Race",
    "bars": { "seq": 7, "prices": { "action": 14, "move": 12 }, "characters": [], "order": [] },
    "ownQueue": [
      {
        "actionId": "33333333-3333-4333-8333-333333333333",
        "action": {
          "uuid": "33333333-3333-4333-8333-333333333333",
          "actorId": "11111111-1111-4111-8111-111111111111",
          "targetId": ["22222222-2222-4222-8222-222222222222"],
          "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity" } },
          "attack": { "weapon": "Sword", "hit": { "skillName": "Accuracy" }, "damage": { "skillName": "Force" }, "relativeVelocity": 0 }
        }
      }
    ]
  }
}
```

Note o que sumiu em `ownQueue[0].action` em relação ao `queue[0].action` do mestre:
`skillValue`/`attempts`/`result` de `speed.rollCheck` e de `attack.hit`/`attack.damage` —
Declaration não é Full nem Opened rebaixado, é só a declaração; `weapon` e `targetId`
continuam, porque isso o dono já sabia que declarou.

| Campo | Notas |
|---|---|
| `scene` | O payload de [`scene_changed`](#scene_changed) **inteiro** — `sceneId`/`category`/`briefInitialDescription`, os mesmos nomes, a mesma struct. Não é uma segunda forma para os mesmos três valores. **Ausente** (`omitempty`) quando a partida não tem cena ativa — `Scene *SceneChangedPayload` com `omitempty` **omite a chave inteira**, não emite `null`; em TypeScript o campo é `scene?: SceneChangedPayload`, não `scene: SceneChangedPayload \| null`. Leia `scene === undefined` como "sem cena", não como "cena sem nome". `category` é minúscula (`"battle"`/`"roleplay"`) e é validada contra o enum — ver `change_scene`. |
| `roundMode` | O regime do round ativo — `"Free"` ou `"Race"`, os mesmos valores de [`round_mode_changed`](#round_mode_changed). Vem `""` quando não há round ativo. Público: vai para todo mundo que conecta. |
| `chains` | **Fase 2.** Sempre lista. As correntes de testes como o `action_chain_updated` as projeta para quem conecta (mestre: todas; jogador: só as já acontecidas que percebe/lê). [`match-skill-tests.md` §16.8](match-skill-tests.md#168-reconexão). |
| `configuringReactions` | **Só o mestre** (ausente para o jogador). Os cards "configurando a reação" ligados do turno atual: `{ turnId, actorId }`. |
| `clock` | O estado do relógio da história (`seq`, `storyAt`, `running`, `limitAt`, `limitReason`), o mesmo de `clock_changed.clock`, com o `seq` corrente. **`storyAt: null` = hora não definida** (o mestre recebe o diálogo obrigatório). Tempos naïve, sem fuso — nunca passe por `Date`. Ver [`match-clock.md`](match-clock.md#3-o-estado-do-relógio). Ausente sem sessão. |
| `passiveValue` | O valor base do conjunto de dados — o que um teste passivo lê em vez de rolar (**11** no 2D10, **10** no D20). O editor do mestre o nomeia ao avisar que um viés faz o teste passivo rolar contra ele. Ausente sem sessão. (2026-10-12.) |
| `bars` | O `bars_updated` **inteiro**, reaproveitado — não é uma segunda forma para manter em sincronia com a primeira. **Projetado para este destinatário**: o mestre recebe a visão dele, o jogador a de jogador (ver [`bars_updated`](#bars_updated)) — **e `bars.characters` é por jogador**: só os personagens que ele é dono ou enxerga. |
| `vitals` | [Barras da ficha](match-status-effects.md#barras-da-ficha-no-mapa) em uso na sessão, por personagem. O mestre recebe todas. Cada jogador recebe as suas e as compartilhadas que vê. |
| `vitalViewers` | [Configuração das barras](match-status-effects.md#set_vital_viewers), só para o mestre. |
| `statusEffects` | **Efeitos de status.** Mapa `characterId → lista de efeitos`, a mesma lista do [`status_effects_updated`](match-status-effects.md#8-status_effects_updated), projetada para este destinatário: só personagens que ele enxerga agora e que têm algo visível a ele. Ausente (`omitempty`) quando não há nenhum; personagem com lista vazia não entra. Ver [`match-status-effects.md`](match-status-effects.md#9-reconexão). |
| `skillTestBatches` | **Testes de perícia.** **Sempre presente** (`[]` sem nenhum; nunca ausente nem `null`). Só os lotes **abertos**, na ordem de criação, projetados como no [`skill_test_batch_updated`](match-skill-tests.md#5-skill_test_batch_updated): o mestre recebe cada lote inteiro; o jogador, só os lotes em que lê algum teste e só esses testes (um lote secreto nunca chega a jogador). Substitua os lotes abertos do front por esta lista. Ver [`match-skill-tests.md` §10](match-skill-tests.md#10-reconexão--match_full_state). |
| `hiddenAttackPolicies` | Só o mestre. Objeto opcional de UUID de golpe para `keep` ou `remove`. Ausente quando não há escolhas. |
| `observations` | [Tentativas vigentes por leitor](match-skill-tests.md#perception_updated), omitidas se vazias. |
| `perceptionRules` | **Só o mestre.** [Regras de percepção da partida](match-skill-tests.md#regras-de-percepção) e sentidos por ficha. |
| `skillTestRollMissing` | **Só o mestre** (ausente para o jogador). A preferência dele para a checkbox "Rolar por quem falta" ao concluir um lote; `true` quando ele nunca escolheu. Ver [`match-skill-tests.md` §10](match-skill-tests.md#10-reconexão--match_full_state). |
| `skillTestPrivateByDefault` | **Só o mestre** (ausente para o jogador). A tabela dos assuntos de teste que nascem com "Público" desligado: `{ skills, attributes, tactFaces }`. Ver [`match-skill-tests.md` §7](match-skill-tests.md#7-quem-vê-o-teste-e-a-marca-público). |
| `bars.seq` | ⚠️ **É o contador CORRENTE, não um novo.** O cliente guarda o maior `seq` já aplicado e descarta qualquer coisa menor; estampar um número novo aqui zeraria essa guarda numa reconexão — o primeiro `bars_updated` atrasado a chegar depois seria aplicado por cima de um estado mais novo. É por isso que a proteção do cliente contra snapshot atrasado atravessa a reconexão: o contador nunca reinicia — **nem quando a sala é recriada** (o servidor reiniciou, ou a sala esvaziou e se fechou): uma sala nova começa o contador no relógio, em microssegundos, acima de qualquer `seq` da sala que ela substitui. O número é grande (ordem de 10¹⁵) e cabe exato num `number` do JavaScript. |
| `openTurn` | Ausente (`omitempty`) **para todo destinatário** — jogador ou mestre — quando a mesa está em "fechado e nada aberto", estado em que ela pode legitimamente estar. Quando presente, vai para **todo mundo** que conecta: quem é o ator da vez não é segredo. |
| `openTurn.actionId` / `openTurn.action` | **B2 (design spec §4.2).** Os mesmos dois campos que o [`turn_opened`](#turn_opened) ao vivo já mandou para este mesmo destinatário — `action` projetado pela MESMA regra (mestre vê `actionwire.Full`; todo mundo mais, inclusive o dono, vê `actionwire.Opened` depois do deny-list de `service.ProjectAction`). O exemplo acima é o que o MESTRE vê; um jogador que reconecta recebe o corte de `Opened` aqui, exatamente como no `turn_opened` que perdeu ao cair — **inclusive o gate de fog de `move.from`/`move.position`** (ver [`turn_opened`](#onde-a-peça-vai-movefrom-e-moveposition-seguem-a-fog)), lido da visão dele no momento da reconexão, com `move.from` como origem julgada. Sem `actionId` o cliente não tinha como casar este turno com uma ação da própria fila reconciliada (`ownQueue`, B12). |
| `openTurn.actorHidden` | Para quem não percebe o ator Escondido, o `openTurn` vem reduzido como o [`turn_opened`](#ator-escondido-a-mensagem-reduzida): `turnId` e `actorHidden: true` (sem `actorId`, `actionId` e `action`). `reactions` continua trazendo as reações abertas dos reatores que o destinatário percebe (a vítima visível respondendo ao ator Escondido, por exemplo), sem `reactToId`. Ausente numa mensagem normal. Um alvo Escondido que o destinatário não percebe sai de `openTurn.action.targetId`. |
| `openTurn.reactions` | **Fase 7 (design spec §4.1).** As reações **abertas** do turno aberto, na ordem em que o mestre as abriu — cada uma cortada para este destinatário **exatamente** como o [`reaction_opened`](#reaction_opened) ao vivo a cortou (`reactionWireLocked`, o mesmo código): mestre vê `actionwire.Full`; todo mundo mais, o dono inclusive, `actionwire.Opened` depois de `service.ProjectAction` (rótulo fechado rebaixado, `Evasion` e `consumedActionIds` tirados para um terceiro), com o destino de uma fuga passando pelo gate de fog da peça do reator, julgado da casa em que a peça está agora (nenhuma fuga desloca antes do fechamento). Assim a reconexão mostra à mesa os mesmos balões e fantasmas de fuga, **na mesma ordem** — a ordem muda o resultado. Uma reação anexada e **não** aberta nunca está aqui: ela nunca foi anunciada. A reação aberta de um reator Escondido que o destinatário não percebe também fica de fora (ver `openTurn.actorHidden`). Ausente (`omitempty`) quando nenhuma está aberta. |
| `reactionOptions` | [Escolhas e configurações por golpe](#reaction_options_updated) do turno aberto. Em `ownReactions[]`, use `reactToId` quando visível para associar a resposta ao golpe. |
| `ownReactions` | **Fase 7 (design spec §4.2, decisões D5/D6).** As reações do turno aberto cujo ator pertence a este destinatário (`charToPlayer` — o mestre, pelos NPCs dele), **abertas ou não**, na ordem de chegada: o que o [`reaction_attached`](#reaction_attached) disse ao vivo, para um cliente que reconectou depois dele. Uma entrada é `{ reactionId, actorId, reactionKind, opened, consumedActionIds }`. `opened` diz se o mestre já deu a palavra ("reação enviada, aguardando o mestre" × "é a sua vez de narrar"). `reactionKind` é o **verdadeiro** — o dono vê o próprio (`closedEscape`, não `escape`). `consumedActionIds` são as ações da fila que ela consumiu — **sempre** lista, `[]` numa reação livre; uma declarada nomeada ali foi consumida, não perdida (regra de reconciliação abaixo). A reação padrão **sentada** não entra: não é resposta que o dono deu, e ele ainda pode reagir (uma `default` que ele declarou entra). Ausente (`omitempty`) quando o destinatário não tem nenhuma, ou não há turno aberto — aqui ausente e vazio querem dizer a mesma coisa, diferente de `ownQueue`: nenhuma reconciliação depende de distinguir os dois. |
| `resolution` | O cálculo do turno aberto, **master-only**. Ausente para qualquer outro destinatário, e também ausente para o próprio mestre quando não há turno aberto. Mesmos dois eixos de `resolution_updated` (§6) — aqui só o eixo do TEMPO se manifesta, porque um snapshot de conexão sempre reflete um turno em aberto (`isSettled: false`); não existe um `match_full_state` de turno fechado. Traz `conditions` e `damageSkill` como o `resolution_updated` — é o que faz a edição do mestre sobreviver a recarregar. |
| `queue` | A fila do mestre, **master-only pelo mesmo eixo de `resolution`** — ausente para qualquer outro destinatário. Um payload de [`action_queued`](#action_queued) **inteiro** por ação ainda pendente, na **ordem de inserção** da fila (não confundir com `bars.order`, que carrega a ordem *projetada* de execução — public, sem identidade de ação). Cada entrada carrega `action` **igual, byte a byte**, ao que o `action_queued` daquela ação já mandou ao vivo — as duas vêm de `newActionQueuedPayload` (`room.go`), então não podem divergir. `omitempty`: **ausente** significa fila vazia, não erro. Existe **com ou sem turno aberto** — o estado mais comum de reconectar é justamente "nada aberto ainda, três coisas esperando". É a versão de `action_queued` que **sobrevive à reconexão**; ver a nota na seção de `action_queued`. |
| `ownQueue` | **B12 (design spec §4.2).** O espelho de `queue` para quem NÃO é o mestre: as ações ainda pendentes cujo ator pertence a este destinatário (`charToPlayer`), na mesma ordem de inserção da fila, uma `{ actionId, action }` por entrada, `action` em `actionwire.Declaration` (só o que o dono declarou — arma, alvos, `move.category/from/position`, nomes de perícia; **nenhum** dado, total ou velocidade, nem a de `speed`/`move` — ver a tabela de corte, §4.1 do design spec). Ausente **só para o mestre** — o eixo aqui não é tempo, é CLASSE, o oposto de `queue`. **SEMPRE presente para todo o resto**, mesmo sem nada pendente: vem `[]`, não ausente. É por isso que o tipo em Go é ponteiro (`*[]OwnQueuedActionPayload` com `omitempty`) em vez de slice nua — uma slice nua nula ainda serializa `null`, e o contrato aqui não é "nulo ou a lista", é "ausente (mestre) ou presente, vazia ou não (todo mundo mais)"; em TypeScript isso é `ownQueue?: OwnQueuedActionPayload[]`, e a chave só falta quando o destinatário é o mestre — para qualquer outro `ownQueue` está sempre lá, e `.length === 0` é a resposta "nada seu na fila", não a ausência do campo. Ver a **regra de reconciliação** logo abaixo. |

**Regra de reconciliação (B12).** Uma ação que o cliente ainda guarda como declarada (enviada,
nunca confirmada como aberta ou fechada) é **conhecida pelo servidor** se — e só se — o seu
`actionId` aparece em `ownQueue` **ou** é igual a `openTurn.actionId`. Essas duas fontes juntas
são o universo inteiro do que o servidor ainda tem: uma declarada que não está em nenhuma das
duas foi perdida (reinício — ver §9, linha "Fila") ou nunca chegou a ser aceita. Para essa, o
cliente descarta com um aviso e devolve o rascunho a quem declarou, para reenviar por conta
própria se quiser. **O cliente nunca reenvia sozinho**: um reenvio automático rola os dados de
novo (`EnqueueAction` rola na chegada), então "a mesma ação" reenviada não é mais a mesma ação —
é uma segunda tentativa com números novos, e só a pessoa que declarou decide se quer isso.

Uma declarada cujo `actionId` aparece em `ownReactions[].consumedActionIds` — ou no
`consumedActionIds` de uma reação do [histórico](match-history.md) — **foi consumida** por uma
reação cobrada, não perdida: sai da lista sem o aviso de perda e sem devolver o rascunho. Ao
vivo, o mesmo fato chega em [`reaction_attached`](#reaction_attached).

**Disparado por:** todo `register` (conexão OU reconexão) enquanto há sessão de partida —
logo depois de `room_state` e do `map_full_state` (sempre que a sala tem tabuleiro — mesmo
sem nenhuma peça nem parede, só com grade e fundo: o tabuleiro é o mapa da partida, e sem ele
o cliente não tem o que desenhar), e antes do `player_joined` que avisa os demais da chegada.

Se a próxima ação depende da Furtividade do ator, a reconexão pode cair entre
o fechamento anterior e a definição dos leitores. Nesse intervalo o retrato
omite `openTurn` e a corrente da ação. Aguarde `turn_opened` e, quando couber,
`action_chain_updated`. Se o golpe revelou o ator depois do movimento, o destino
e a origem do trajeto oculto continuam fora de `action.move`. A posição atual da
peça segue as mensagens do mapa.

Quem já estava conectado também recebe `match_full_state` (logo depois do `map_full_state` reenviado) quando a sessão é restaurada depois de um reinício do servidor, e **só no registro do mestre** (é ele que segue a reidratação; a retentativa de carga de um jogador, ver [`board_unavailable`](#board_unavailable), jamais reenvia `match_full_state` aos demais, ou a UI armada de todos seria zerada) — o jogador que chegou antes da reidratação foi recebido sem sessão e, sem isso, ficaria sem ele.

### `piece_moved` (também servidor → cliente, na ABERTURA do turno)

<a id="piece_moved-servidor"></a>

**Direção:** servidor → cliente. **Destino:** fog-gated, por destinatário.

O contrato completo de `piece_moved`/`piece_removed` — shape de `SlotPayload`, o campo `z`
— é do lobby/mapa e vive em [`game-lobby.md`](game-lobby.md) e
[`match-maps.md`](match-maps.md). Até aqui `piece_moved` era só **cliente → servidor**: o
navegador do jogador aplicando localmente um arraste e sincronizando o resto da mesa. O que o
motor de combate acrescenta:

> **`piece_moved`/`piece_removed` enviados pelo CLIENTE são lobby-only desde B14** (spec
> §4.3, "Quem move o quê", Task 4) — com sessão viva, ambos são recusados com `error`
> `forbidden` para mestre **e** jogador, sem excecão: o mestre passa a mover/pôr/tirar peça
> por `enqueue_master_action` (`move`/`remove`), e o jogador só move agindo. Ver o contrato
> completo (quem pode enviar o quê, na lobby, e a validação de posse) em
> [`match-maps.md`](match-maps.md#websocket-piece_moved--piece_removed-client--server). O
> restante desta seção — a tabela de fog, o `senderId`, o `map_full_state` extra do dono — é
> sobre o `piece_moved` **servidor → cliente** que os dois momentos abaixo emitem, o que
> continua acontecendo em pleno combate.

> **O tabuleiro é do servidor desde B14** (spec §4.3, "Quem carrega") — carregado do banco
> quando a sala nasce e, enquanto a partida é lobby, a cada conexão do mestre; depois que
> começa, só no nascimento. `map_state_sync` **não escreve mais nada**: é aceito, ignorado,
> e responde só ao remetente com o `map_full_state` atual — será removido do contrato
> quando a Fase 13 tirar o envio do front. Ver a seção "O tabuleiro é do servidor" em
> [`game-lobby.md`](game-lobby.md) para o detalhe completo.

**Quando o `Move` de uma ação de turno ABRE, o servidor aplica a posição sozinho e emite
`piece_moved` como AUTOR.** Antes, uma ação de mover acontecia no cálculo e a peça nunca
saía do lugar no tabuleiro — o fog nunca recalculava. Agora `applyOpenedMove` escreve a nova
posição na **abertura** do turno, não no fechamento: o dano ainda pode ser editado pelo
mestre depois de aberto, mas as reações que seguem dependem de onde a peça ESTÁ, e não podem
esperar. O caminho reaproveita o mesmo par `piece_moved`/`piece_removed` que o lobby já usa
— não um tipo novo.

**O gate de fog é o mesmo par de sempre — e tem DOIS cortes ANTES dele, nos dois regimes.**
A tabela vale para o que esta seção descreve: uma partida **com sessão viva** (combate em
andamento). O mesmo helper (`relayPieceMove`, `room.go`) serve o lobby, e nele o corte de
remetente e o corte de mestre rodam **primeiro**, antes de qualquer ramo de lobby ou de
combate — é por isso que as duas primeiras linhas da tabela abaixo valem sem exceção. O que
muda no lobby é só o que vem **depois** desses dois cortes: sem sessão viva, o ramo de lobby
devolve a mensagem a todo mundo antes do teste de peça oculta e do teste de campo de visão —
ver a linha da peça oculta.

| Quem | Recebe |
|---|---|
| Quem **enviou** o `piece_moved` (o `senderId` do envelope) | **nada** — mestre ou jogador. O browser dele já desenhou o arrasto; ninguém é ecoado para si mesmo. Este corte vem **antes** de todos os outros, inclusive do corte de mestre. Só não se aplica ao movimento de autor SERVIDOR, que não tem remetente. |
| Mestre (quando não é o remetente) | `piece_moved` — sem gate de fog, mesmo com `visible: false` |
| Jogador, peça marcada `visible: false` (oculta) | **nada**, **em combate.** Com sessão viva `relayPieceMove` corta a peça oculta antes de olhar linha de visão — nem `piece_moved` nem `piece_removed`, mesmo para quem enxergaria o destino a olho nu. **No lobby (sem sessão) é o contrário:** o ramo de lobby devolve a mensagem a todo mundo **antes** do teste de oculta, porque no lobby não há fog nenhum. A regra é do combate, não do protocolo. |
| Jogador, peça visível, enxerga o **destino** | `piece_moved`, com a posição nova |
| Jogador, peça visível, só enxergava a **origem** (a peça "saiu de vista") | `piece_removed`. Uma peça que não estava no tabuleiro antes não tem origem: aí não há metade `piece_removed`, só a metade `piece_moved` para quem enxerga o destino. |
| Jogador, peça visível, não enxergava nem origem nem destino | nada |

O **dono** da peça movida é julgado pela linha de visão **nova**, não pela antiga: o servidor
recomputa a visão dele antes do despacho. Sem isso, uma peça que anda para fora do próprio
campo de visão anterior faria o dono receber `piece_removed` da própria peça.

`senderId` vem **zero** (`00000000-…`) quando o autor é o servidor — nenhum navegador previu
esse movimento, então ninguém é pulado no dispatch. É assim que o cliente distingue "o
servidor moveu isto" (`senderId` zero) de "outro jogador moveu isto" (`senderId` = o UUID de
quem enviou).

O dono do personagem movido recebe, além disso, um `map_full_state` atualizado — a linha de
visão dele mudou, mesmo quando quem moveu a peça não foi ele (o mestre arrastando a peça de
um jogador, ou o motor aplicando um movimento resolvido). Três ressalvas, todas do código:

- **A peça de um NPC é tratada como sem dono, de propósito (Decisão 7).** O dono é resolvido
  a partir do **personagem** (`characterId` → jogador, via `charToPlayer`), e uma ficha de NPC
  TEM dono nesse mapa — o mestre (§2). Mas a visão do mestre não tem fog: ele enxerga o
  tabuleiro inteiro, e `buildMapFullState` já descarta os polígonos quando quem pede é o
  mestre. Recomputar linha de visão, criar uma `PlayerMemory` que ninguém lê e reenviar o
  tabuleiro inteiro a cada arrasto de NPC não mudaria nada que o mestre veja — então
  `relayPieceMove` zera o dono quando ele é o mestre e pula os três: recompute, `PlayerMemory`
  e o `map_full_state` extra. O mestre continua recebendo o `piece_moved` normal pelo ramo
  `isMaster` do despacho. Vale para os caminhos que passam por `relayPieceMove` em combate: o
  movimento de uma ação de turno, a fuga de reação e a master action de peça (abaixo) — nos
  três o autor é o SERVIDOR, não há `senderId` a cortar, e por isso o mestre nunca é suprimido:
  a tela dele espera a confirmação em vez de já ter desenhado o arrasto. **O arrasto do
  CLIENTE em combate não existe mais desde B14** — com sessão viva, mestre e jogador só movem
  peça por `enqueue_action` ou `enqueue_master_action`; `piece_moved`/`piece_removed` vindo do
  cliente só é aceito no lobby, onde o corte de remetente da primeira linha da tabela acima
  continua valendo. Uma peça cujo `characterId` não está na partida também não tem dono, e
  ninguém recebe o extra.
- O dono **offline** tem o cache recalculado mas não recebe nada (ele reconectaria num
  polígono velho).
- Se o recálculo falhar, o `map_full_state` não sai — o `piece_moved` do par acima sai do
  mesmo jeito.

**Também sai pela master action de peça** ([`enqueue_master_action`](#enqueue_master_action)
com `move`/`remove`, caminho 0): o mesmo `relayPieceMove` (e, para tirar, o mesmo gate na
última posição), autor servidor, o mestre incluído no despacho.

**Disparado por** dois momentos, e é o **mesmo** `applyMove` nos dois:

| Momento | Quando |
|---|---|
| Abertura do turno (`open_next_action`, `pull_action`) | a ação que abre tem movimento real. A finta nunca move a peça. **Qualquer categoria** — uma ação não tem CD vindo contra ela, e a posição não pode esperar, porque as reações seguintes dependem de onde a peça está. |
| Fechamento do turno (`close_turn`, e também `open_next_action`/`pull_action`) | uma fuga (qualquer das três, `Dash` ou `Shift`) **escapou** → vai ao destino; **falhou com `escapeLanding`** → vai para onde o mestre escolheu. Falhou sem escolha → nada sai, a peça fica. **A abertura da reação nunca desloca.** |

As regras completas do lado da reação — de onde vem a CD, o que é escapar, e para onde vai a
peça que falha — estão em [`open_reaction`](#open_reaction) e em
[`close_turn`](#close_turn). Um movimento de **ação** que dependesse de teste **pela
categoria** — um salto, um aperto — continua **sem caso alcançável**: `move.category` só aceita
`Dash` e `Shift`, e as outras cinco são recusadas no mapeamento, então não existe código para
esse ramo.

**O pouso em slot ocupado não entra nessa lista**, e antes entrava: um `Dash` para um slot onde
já há peça é **aceito** hoje, e o que acontece é a peça ir para lá e **empilhar**. Nada valida
ocupação em nenhum dos dois momentos — nem na queda que o mestre escolhe. A regra de ocupação ainda
está em aberto. O front deve permitir o empilhamento.

Um ator **sem peça no tabuleiro** não é erro, em nenhum dos dois momentos: não há o que mover,
nada é emitido e nenhuma mensagem de erro sai. O turno abre (ou fecha) normalmente.

⚠️ **A semântica de `Z` está em aberto.** `PieceMovedPayload.Z` é documentado como altura
virtual em metros; `Move.Position[2]` é o índice `z` da grade. São grandezas possivelmente
diferentes, e por isso o servidor **preserva o `Z` que a peça já tinha** em vez de
sobrescrevê-lo com `Move.Position[2]`. Escrever um horizontal sobre um vertical derrubaria
uma peça elevada ao chão a cada passo horizontal cujo `z` de grade for `0`. A pergunta
"`Move.Position[2]` é metro ou índice de grade?" precisa de resposta antes de qualquer
cliente escrever `Z`. Ver §10.

**Paredes.** A sala usa `mapservice.IsPathBlocked` entre os centros das casas no espaço
local da grade (`SlotCenterToLocal`). Sem peça, não há caminho para conferir. A origem vem
do tabuleiro, independentemente do `move.from` enviado pelo cliente.

- Ação de movimento — conferida no enfileiramento. Se houver movimentos empilhados,
  a origem é o último destino da fila do personagem.
- Escape — conferido na declaração, da casa atual da peça até `move.position`, mesmo
  com movimentos na fila. O campo `move.from` da reação continua ausente.
- Queda — conferida em cada `edit_action` que indica uma casa, da posição atual da peça
  até `escapeLanding.position`.

A abertura da ação repete a conferência sobre o vetor projetado da posição real. A fuga mantém a conferência só na declaração ou edição.
O arrasto direto do mestre continua livre.

### `error`

**Direção:** servidor → cliente. **Destino:** **só quem enviou** a mensagem que falhou.

```json
{
  "type": "error",
  "payload": { "code": "forbidden", "message": "Só o mestre pode fazer isso." }
}
```

`characterIds` (`string[]` de uuid) é **opcional** e só vem com `code: "status_effect_exists"`:
todos os personagens do lote que já têm o efeito, na ordem do lote
([`match-status-effects.md` §5](match-status-effects.md#5-cliente--servidor)). Em qualquer outro
`code` a chave não existe.

Catálogo completo em §7.

### `connection_replaced`

**Direção:** servidor → cliente. **Destino:** a conexão ANTIGA — não quem mandou a mensagem
mais recente (B4, spec §4.6). É o único `error` deste protocolo que não é resposta a nada que
o destinatário tenha enviado: a mesma conta (mestre ou jogador) abriu uma segunda conexão —
segunda aba, um F5 cuja aba antiga não fechou a tempo — e o servidor decide pela última.

```json
{
  "type": "error",
  "payload": {
    "code": "connection_replaced",
    "message": "Sua conta entrou de novo em outro lugar."
  }
}
```

O servidor fecha essa conexão imediatamente depois de mandar isto — nenhuma outra mensagem
chega por ela. **O que o cliente faz ao ver este código: nada além de aceitar o fim da
conexão.** Em particular, **não reconectar por conta própria** — existe uma conexão mais nova
da mesma conta em algum lugar (a outra aba, o F5 que já terminou), e essa é a que vale; a
antiga reabrir a sua própria só recriaria o mesmo conflito. A sala continua de pé e a conexão
nova recebe normalmente tudo que se passar dali em diante.

### `board_unavailable`

**Direção:** servidor → cliente. **Destino:** a conexão que está se registrando, logo depois do
`room_state` — no ponto em que o `map_full_state` iria. Como o `connection_replaced`, é um
`error` que não responde a nada que o cliente tenha enviado.

```json
{
  "type": "error",
  "payload": {
    "code": "board_unavailable",
    "message": "Não foi possível carregar o mapa. Entre de novo na partida."
  }
}
```

**Quando vem:** a sala não tem tabuleiro agora (sem `mapUUID`, peça nem parede — inclui um tabuleiro de lobby limpo por desanexar o mapa) e a última tentativa de carregá-lo
(leitura do banco) falhou. Qualquer conexão — mestre ou jogador — dispara uma nova tentativa ao
se registrar; só se ela também falhar a mensagem é enviada. Uma partida sem mapa anexado não é
falha: o carregamento "volta vazio" e nada é enviado. Uma sala que tem tabuleiro agora nunca manda
isto, mesmo que uma recarga posterior (reconexão do mestre no lobby, `start_match`) falhe: ela
segue com o que tem, e uma conexão de jogador jamais recarrega um tabuleiro instalado.

Durante `board_unavailable`, apenas mestre e dono recebem as barras da ficha.
Faltam as posições para comparar percepções. Quando o mapa volta, quem já tinha
permissão e agora enxerga a peça recebe as barras atuais, sem as variações anteriores.

Enquanto faltar o mapa, `board_unavailable` também recusa `request_search`
e, em `enqueue_action`, Furtividade, busca ou golpe corpo a corpo de quem está
Escondido com CD. A fila, as barras e a tentativa vigente ficam intactas.
Quando a sala confirma que a partida não tem mapa, vale a comparação a distância zero.

**A conexão continua aberta**, e o `match_full_state` segue sendo enviado como sempre. Se uma
tentativa disparada por outra conexão der certo depois, quem está conectado recebe o
`map_full_state` normalmente, e ele substitui este estado de falha. Uma tentativa que
falha de novo não manda nada aos demais conectados: o estado de falha deles continua valendo.

**O que o cliente faz:** mostrar que o carregamento do mapa falhou e sugerir recarregar a
página. Recarregar = reconectar, e a reconexão tenta carregar de novo.

---

## 6. `resolution_updated` tem DOIS eixos

Este é o ponto do contrato mais fácil de implementar errado. **Não é um eixo de visibilidade,
são dois, e eles se compõem.**

### Eixo 1 — TEMPO: `isSettled`

| `isSettled` | Quem recebe |
|---|---|
| `false` (turno aberto) | **só o mestre.** Ninguém mais recebe mensagem nenhuma. |
| `true` (turno fechado) | **todo cliente conectado**, um payload por destinatário. |

Enquanto o turno está aberto, o cálculo é do mestre. É por isso que um jogador vê
`turn_opened` e **não** vê `resolution_updated` até o turno fechar.

### Eixo 2 — CLASSE: mestre / dono / resto

Quando `isSettled` é `true`, o servidor projeta **uma cópia por destinatário**. São
**exatamente três classes, não quatro**:

| Classe | Enxerga |
|---|---|
| **Mestre** | Tudo, sem projeção. |
| **Dono** do personagem naquele `targets[]` | A verdade não projetada sobre **o próprio personagem**. |
| **Todo o resto** | A versão rebaixada. |

> Ser alvo por si só não revela a finta. Passar no teste de percepção revela o blefe.

**Escondido (efeitos de status, PR 2).** A resolução liquidada vai a **todo** destinatário, mesmo
a quem não percebe o ator Escondido (dono do produto: todos estão à mesa). O que sai é o **alvo**
Escondido que o destinatário não percebe: o `targets[]` dele (com a fuga) não vem, até o mestre
o revelar. O dono percebe o próprio personagem.

**Golpe interrompido por Repelir.** Para o atacante vale a abertura do turno, mesmo quando ele
também é alvo e reage Escondido. Para quem repeliu vale a abertura da reação ou, se ela não abriu,
o fechamento. Ver o Repelir não revela retroativamente quem estava Escondido ao entrar na mira.

Quem percebe quem repeliu recebe os resultados de todos os alvos que percebe. Quem percebe só o
atacante vê `attackStopped: true` no alvo seguinte que percebe, sem identificar quem parou o golpe.
Para quem não percebe nenhum dos dois, os alvos que o golpe já não alcançaria ficam fora de
`targets`, inclusive quando o leitor é dono de um deles. Saem também o `targetId` dessa entrada,
a fuga e a margem do ataque. Esses alvos não somam em `hiddenTargetsHit`. Uma reação já aberta
pelo mestre continua anunciada. Na reconexão, só o mestre recebe o cálculo do turno aberto.
No histórico, a revelação dá acesso ao que aquele personagem permite, respeitada a visibilidade
do turno inteiro. Ver [histórico da partida](match-history.md).

### O que isso significa na prática

**Dois clientes de jogador recebem payloads DIFERENTES para o MESMO turno, e isso não é bug.**
O `turnId` é o mesmo, o `isSettled` é o mesmo, e `targets[0]` tem conteúdo distinto conforme
quem está lendo. Um front que faça cache de resolução por `turnId` global, compartilhado
entre sessões, está errado por construção — a resolução é **por destinatário**.

O que muda de uma classe para outra, dentro de cada `targets[]` que o destinatário **não**
possui:

1. **`reaction.kind` é rebaixado:**

   | Real | Chega a terceiros como |
   |---|---|
   | `closedDodge` | **`dodge`** |
   | `closedEscape` | **`escape`** |

   **O rótulo é o vazamento.** Se `closedDodge` chegasse público, ninguém precisaria deduzir
   nada — o nome já disse que havia Evasão embutida. Deduzir da barra pública é legítimo (uma
   fuga fechada cobra uma barra onde a padrão cobra duas, e `bars_updated`, uma vez aberta a ação, é público); ser
   avisado não é.

   Para o escape, o rebaixamento `closedEscape`→`escape` é **cosmético**: a categoria do
   movimento é fixa por tipo (§11.4 do documento mestre: `closedEscape` move com Shift,
   medido pelo Brake; `escape`/`escapeGuard`, com Dash, medido pelo Accelerate), e
   `move.category`/`move.speed.skillName` chegam a todos no `reaction_opened`; a barra pública
   também mostra que o escape fechado cobrou só a barra de movimento. O rótulo não é entregue,
   mas a mecânica deixa deduzi-lo — a mesma doutrina acima. Escondê-lo de verdade exigiria
   mudar as barras e o corte da categoria, o que não está decidido.

   Todos os outros tipos — `dodge`, `escape`, `escapeGuard`, `nothing`, `repel` — chegam com
   o nome verdadeiro.

2. **`pendingReactions` some.** Sempre, para todo mundo que não é o mestre.

3. **`errors` some.** Sempre, para todo mundo que não é o mestre.

   O mesmo vale para **`conditions`** (as condições do mestre em vigor): o que o mestre editou, e por quê, é só dele.
   E ela **nem existe** num payload liquidado (`isSettled: true`) — as condições em vigor são do
   turno aberto, e a gravação as guarda dentro da ação, não na resolução. Ou seja: só o mestre,
   só com o turno aberto.

**Os números NÃO somem.** `total`, `diceRolled`, `rawDamage`, `projectedDamage`,
`dodgeTotal`, `defenseTotal`, `rung`, `margin`, `difference` viajam para todo mundo — público
por omissão. "O oponente tem que deduzir pelos números" é impossível sem eles.

#### Total que levou uma penalidade oculta

A exceção (dono, 2026-12-23): quando a falta de um teste de
[CD oculta](match-skill-tests.md#a-cd-oculta-na-corrente) chegou ao golpe ou à reação, o jogador que não vê
aquela CD recebe a resolução sem os números que a entregariam por conta. **O campo vem ausente, nunca `0`**:

| A falta chegou | Somem |
|---|---|
| ao golpe | `action.total`, `action.margin` |
| a uma reação | `reaction.total` e `dodgeTotal` daquele alvo, `action.margin`, e os `payouts` (a reserva da esquiva fechada) |
| a qualquer um dos dois, num **repelir** | também `margin` e `difference` do degrau e os `payouts`; o `rung` fica |

`diceRolled`, `isCritical`, `isCriticalFailure`, `criticalDamage`, `rawDamage`, `defenseTotal`,
`projectedDamage` e o desfecho continuam. O front precisa tratar `action.total`, `reaction.total` e
`dodgeTotal` como opcionais, e não mostra penalidade nenhuma. O mestre sempre recebe tudo.

4. **`payouts` é retido — mas só junto com o rótulo.** Esta é a mesma condição do item 1, não
   uma segunda regra: a reserva da esquiva fechada é a outra metade daquele segredo, porque o
   tamanho da esquiva não gasta diz quanta Evasão foi embutida, então ela sai junto com o
   nome. **A penalidade do aparar não sai.** Ela nasce `againstKind: "anyone"`, um aparo nunca
   é rebaixado, e `reacoes.md` diz que *"vale contra todo mundo — qualquer um pode
   aproveitar"*: quem pode aproveitar precisa conseguir ler.

   Na prática, para um terceiro:

   | Reação | `reaction.kind` | `payouts` |
   |---|---|---|
   | `repel` (near miss) | `repel` | **chega** — saldo positivo ou negativo, se houver |
   | `repel` (success) | `repel` | **chega** — saldo positivo ou negativo, se houver |
   | `closedDodge` | `dodge` | **some** |
   | `closedEscape` | `escape` | **some** |

5. **`escape.landing` segue a fog da peça, não a classe só.** Onde uma fuga falha caiu é a
   mesma notícia que o destino de um movimento (decisão do dono do produto, 2026-10-01): para
   quem não é mestre nem dono do personagem que fugiu, `landing` **some** quando a casa de
   queda está fora da visão dele — ou a peça é `visible: false`, ou não está no tabuleiro —, pelo mesmo gate do relay ao
   vivo (`pieceMoveView`, sem origem). O resto do veredito (`escaped`, `movePassed`,
   `dodgePassed`, `awaitsMaster`) continua chegando: é público depois de liquidado. Note que
   `awaitsMaster: false` com `escaped: false` e sem `landing` quer dizer "o mestre escolheu
   uma queda que você não vê", não "ficou". O veredito deste gate é gravado no fechamento
   para todo jogador da sessão (`turn_landing_viewers`), e
   o [`GET /history`](match-history.md#o-movimento-como-foi-visto-ao-vivo--movefrom-moveposition-escapelanding)
   mostra o `landing` só a quem o viu aqui — linhas antigas, a ninguém além de mestre e dono.
   O mesmo gate, sobre o destino de uma fuga que **escapou** (o `piece_moved` dela), decide
   quem vê no histórico o `move.position` da reação.

### Quem descobre a finta

O mestre e o dono conhecem a declaração. O alvo que percebeu também passa a
conhecê-la. Para os demais, o servidor apresenta a imitação enquanto o turno
está aberto. A mesma regra vale para a reconexão. Na liquidação,
`resolution_updated.feintActionId` identifica a ação falsa para quem a vê.
Marque esse id como finta, inclusive se o jogador não a percebeu durante
o turno. Um turno comum ou uma ação invisível ao leitor não traz esse campo.
A audiência da revelação é a da abertura. Aplicar Escondido depois de
alguém ver a ação não lhe tira esse aviso. Tirar o Escondido durante o
turno não dá o aviso a quem recebeu só `actorHidden` na abertura.
O [histórico](match-history.md) já mostra a ação encerrada.

Em um golpe real contra vários alvos, `action.total` é o acerto comum.
Quando a diferença de Finta alterar o confronto de um deles, leia
`targets[].hitTotal` para esse alvo. O servidor omite o número quando
a CD oculta impedir a leitura. Não deduza o valor por outras parcelas.

`master_action_enqueued` continua sendo a exceção do lado do mestre — projeta
`action.MasterAction`, um tipo sem `Feint`, então nenhuma master action tem finta.

## 7. Catálogo de erros

> **O texto de `message` é uma frase em português, escrita para a tela.** Quando o erro de um comando não é uma frase de mesa (falha de gravação/leitura, algo inesperado), a mensagem é `"Não foi possível fazer isso agora."` e o motivo real vai para o log. O front só deve depender do `code`.

| `code` | Significado | Onde aparece |
|---|---|---|
| `invalid_message` | `"Não entendi a mensagem. Recarregue a página."` — o envelope não parseou. | Qualquer mensagem. |
| `unknown_type` | `"Não reconheço essa operação."` | `type` fora do catálogo. |
| `invalid_payload` | O `payload` não casa com a struct daquele `type`. A mensagem nomeia qual. | Todas. |
| `forbidden` | `"Só o mestre pode fazer isso."` | `open_next_action`, `pull_action`, `open_reaction`, `edit_action`, `close_turn`, `change_round_mode`, `change_scene`, `enqueue_master_action`, `add_npc`, `adjust_status_bar`, `set_vital_viewers`, `apply_status_effect`, `edit_status_effect`, `remove_status_effect`. |
| `forbidden` | `"Durante a partida o mestre move as peças pela ação do mestre."` (mestre) / `"Os jogadores movem pelas ações do personagem."` (jogador) — com sessão viva, os dois papéis são recusados sem excecão (B14, spec §4.3, "Quem move o quê"). No lobby, o jogador ainda pode ser recusado por não ser dono da peça, ela não existir, ou tentar remover (só o mestre remove) — mensagens específicas, ver [`match-maps.md`](match-maps.md#websocket-piece_moved--piece_removed-client--server). | `piece_moved`, `piece_removed`. |
| `match_not_started` | `"A partida ainda não começou."` — a partida não foi iniciada. | Todas as de partida (exceto `add_npc`) — na sala sem sessão, `add_npc` é caminho de sucesso (Decisão 3), não erro. |
| `blocked_by_status` | `"<nick> não pode <o que> porque está <estado>."` — um efeito de status do ator recusa a ação ou a reação (não ataca/defende/esquiva, não age/não reage, sem deslocamento, reação proibida). O estado nomeia só os tipos que o remetente pode ver; senão `"Você não pode <o que> devido a um status desconhecido."`. Nada muda na fila nem nas barras. Ver [`match-status-effects.md`](match-status-effects.md#blocked_by_status). | `enqueue_action`, `attach_reaction`. |
| `invalid_status_bar` · `stale_status_bar` | [Ajustes das barras da ficha](match-status-effects.md#adjust_status_bar). | `adjust_status_bar` |
| `status_effect_invalid` · `status_effect_exists` · `status_effect_not_found` · `unknown_character` · `restore_refused` | Comandos de efeitos de status (`restore_refused`: uma ação ou reação que o desfazer não pôde devolver, só ao mestre) — gatilhos em [`match-status-effects.md` §13](match-status-effects.md#13-catálogo-de-erros-desta-feature). | `apply_status_effect`, `edit_status_effect`, `remove_status_effect`. |
| `skill_test_invalid` · `skill_test_not_found` · `skill_test_state` (e `forbidden`, `invalid_payload`, `unknown_character`, `status_effect_invalid`, `game_error` com frases próprias) | Comandos de testes de perícia — frases e gatilhos em [`match-skill-tests.md` §14](match-skill-tests.md#14-catálogo-de-erros). | `request_skill_test`, `roll_skill_test`, `decide_skill_test_swap`, `conclude_skill_test_batch`. |
| `invalid_action` | Payload bem formado, conteúdo inválido: perícia/arma/categoria de Nen desconhecida, reação sem componente obrigatório, `actorId` ausente, `reactToId`/`reactionKind` desemparelhados, **categoria de cena** fora de `"battle"`/`"roleplay"`; na master action de peça, `targetIds` sem exatamente um id, `move` e `remove` juntos, `remove` de personagem sem peça (`"character has no piece"`), ou **pôr** quando um segundo socket do mestre já criou a peça entre a leitura de posse e a gravação (`"character already has a piece"`). | `enqueue_action`, `attach_reaction`, `edit_action`, `change_scene`, `enqueue_master_action` (peça). |
| `not_participant` | Pôr no tabuleiro o personagem de um **jogador** que não participa da partida — só o NPC do mestre é inscrito ao ser posto (spec §4.3). | `enqueue_master_action` (`move` de personagem sem peça). |
| `move_blocked` | `Uma parede bloqueia o movimento.` | `enqueue_action` com movimento, `attach_reaction` com escape ou `edit_action` com casa de queda. |
| `out_of_reach` | A parede-alvo de um `interact` não encosta na casa onde a ação deixa o ator (ou ele não tem peça). | `enqueue_action` com `interact`. |
| `not_found` | Partida ou ficha de personagem não encontrada — mapeia `ErrMatchNotFound`/`ErrCharacterSheetNotFound` de `AddMatchNPCUC`. | `add_npc`, `enqueue_master_action` (pôr NPC). |
| `invalid_npc` | Ficha não é NPC, não pertence ao mestre nem à campanha, ou a partida já encerrou — mapeia `ErrSheetNotNPC`/`ErrSheetNotOwnedByMaster`/`ErrMatchAlreadyFinished`. | `add_npc`, `enqueue_master_action` (pôr NPC). |
| `npc_already_in_match` | O NPC já está na SESSÃO viva (`ErrCharacterAlreadyInSession`) — **não confundir com a duplicata do banco**, que este verbo tolera de propósito (ver [`add_npc`](#add_npc)). | `add_npc`. |
| `unknown_wall` | `"wall <id> is not on this match's board"` — um `targetId` de parede que o servidor não conhece (B14, spec §4.3, "Última defesa"). O resto do lote em `targetIds` ainda é processado. | `enqueue_master_action` (`interact.kind == "reveal"` e qualquer outro `interact`). |
| `game_error` | O domínio recusou. A `message` é o texto do erro de domínio (tabelas por mensagem em §4). | Todas as de partida. |
| `clock_not_set` · `clock_already_set` · `clock_below_limit` · `clock_long_skip_unconfirmed` · `clock_play_in_race` · `clock_already_running` · `clock_preview_stale` · `match_in_battle` · `match_already_ended` · `not_battle_scene` | Relógio da história, resumo do combate e fim da partida. Gatilho de cada um em [`match-clock.md` §6](match-clock.md#6-catálogo-de-erros). | `open_next_action`, `pull_action`, `change_round_mode`, `change_scene` e os comandos de relógio/`end_match`. |
| `connection_replaced` | `"Sua conta entrou de novo em outro lugar."` — a mesma conta abriu outra conexão; esta é a antiga, e o servidor a fecha a seguir (B4, spec §4.6). Ver [`connection_replaced`](#connection_replaced). | Não é resposta a mensagem nenhuma — dispara no `register`. |

**`error` nunca é broadcast.** Vai só para quem enviou a mensagem que falhou — **exceto
`connection_replaced`**, cujo destinatário não é quem mandou a última mensagem, mas a conexão
que ela está substituindo (ver acima).

## 8. A sequência típica de um turno inteiro

```
JOGADOR A                    SERVIDOR                         MESTRE            JOGADOR B (alvo)
    │                            │                               │                    │
    ├─ enqueue_action ──────────►│                               │                    │
    │◄──── action_enqueued {} ───┤                               │                    │
    │                            ├──── action_queued ───────────►│                    │
    │                            │     {actionId, actorId, bars}  │   (MASTER-ONLY:   │
    │                            │                               │    é aqui que o    │
    │                            │                               │    mestre aprende  │
    │                            │                               │    o actionId)     │
    │◄─────────────── bars_updated (por destinatário) ──────────►│◄──────────────────►│
    │                            │                               │                    │
    │                            │◄──── open_next_action ────────┤                    │
    │                            │         (ou pull_action {actionId})                │
    │◄──── turn_opened {turnId, actorId, actionId} (mesa) ──────►│◄──────────────────►│
    │                            ├──── resolution_updated ──────►│                    │
    │                            │     isSettled:false (MASTER-ONLY)                  │
    │                            │                               │                    │
    │                            │◄────────── attach_reaction ────────────────────────┤
    │                            ├──── reaction_attached ───────►│◄──────────────────►│
    │                            │     {turnId, reactionId, actorId,                  │
    │                            │     consumedActionIds}                             │
    │                            │     (a quem reagiu + mestre)                       │
    │                            ├──── resolution_updated ──────►│                    │
    │                            │     isSettled:false, pendingReactions[]            │
    │                            │                               │                    │
    │                            │◄──── open_reaction ───────────┤                    │
    │                            │      {reactionId de pendingReactions}              │
    │◄─ reaction_opened {turnId, reactionId, reaction} (mesa) ──►│◄──────────────────►│
    │                            │     reaction PROJETADA por destinatário            │
    │                            ├──── resolution_updated ──────►│                    │
    │                            │     isSettled:false (MASTER-ONLY)                  │
    │                            │                               │                    │
    │                            │◄──── edit_action ─────────────┤   (opcional,       │
    │                            ├──── action_edited ───────────►│    N vezes)        │
    │                            ├──── resolution_updated ──────►│                    │
    │                            │                               │                    │
    │                            │◄──── close_turn {} ───────────┤                    │
    │                            ├──── close_turn_refused ──────►│  (SÓ se houver     │
    │                            │     {pendingReactions[]}      │   reação anexada   │
    │                            │      NADA FOI FECHADO         │   e não aberta)    │
    │                            │                               │                    │
    │                            │◄──── close_turn {confirm:true}┤                    │
    │◄─ piece_moved (fog-gated) ─┤  (SÓ fuga que escapou, ou caiu onde o mestre quis) │
    │                            │   ┌─ persiste turno + resolução liquidada          │
    │◄──────────── turn_closed {turnId} (mesa) ─────────────────►│◄──────────────────►│
    │◄── resolution_updated ─────┤                               │                    │
    │    isSettled:TRUE          ├──── resolution_updated ──────►│                    │
    │    PROJETADO p/ A          │     isSettled:TRUE, completo  │                    │
    │                            ├──── resolution_updated ────────────────────────────►
    │                            │     isSettled:TRUE, PROJETADO p/ B (payload ≠ o de A)
    │◄─────────────── bars_updated (por destinatário) ──────────►│◄──────────────────►│
```

**O que muda se o mestre usar `open_next_action` em vez de `close_turn`:** nada no
fechamento — persistência, `turn_closed`, `resolution_updated` liquidado e o `piece_moved`
das fugas cuja peça sai do lugar saem igual, e o `turn_closed` do turno que acabou vem
**antes** do `turn_opened` do próximo. O que muda é o que vem depois: se nenhuma ação na fila
conseguir mais pagar o preço, sai [`round_closed`](#round_closed) e nenhum turno novo abre — e o
fim da rodada vai na transação desse mesmo fechamento.

## 9. Reinício, recarga, queda

<a id="reinício-recarga-queda"></a>

**A regra que todo desenho responde** (tech lead, 2026-09-27): depois de um reinício do servidor,
uma recarga do cliente ou uma queda de conexão, no meio de qualquer coisa, **cliente e servidor
voltam a concordar**, sem ação manual de ninguém. O servidor é a fonte do que descreve a partida
(fila, histórico, posições, turno aberto); o cliente se reconcilia a cada conexão. **Perder estado
pode ser aceitável; divergir, não** — se algo se perde, todo cliente fica sabendo. **Reconciliar
nunca re-sorteia:** o cliente não reenvia sozinho o que o servidor perdeu (por que:
`docs/superpowers/specs/2026-09-20-front-combat-phases.md` §0.2).

O que cada estado da partida faz numa recarga do cliente e num reinício do servidor (desenho:
`docs/superpowers/specs/2026-09-27-combat-closure-back-design.md` §5):

| Estado | Recarregar o cliente / reconectar | Reiniciar o servidor |
|---|---|---|
| Tabuleiro (posições, paredes, fog) | `map_full_state` do servidor (ver [`maps.md`](maps.md#map_full_state)) | **volta** de `match_boards` + `player_memories` (B3) |
| Fila | mestre: `queue`; dono: `ownQueue` (B12) — ambos em [`match_full_state`](#match_full_state) | **perdida** — `ownQueue` volta `[]`; o cliente descarta o rascunho com aviso e devolve para quem declarou. **Ninguém reenvia sozinho** |
| Turno aberto, reações anexadas, master actions feitas dentro dele | `openTurn` em [`match_full_state`](#match_full_state) com `action` e `reactions` (abertas); `ownReactions` com as suas; mestre recebe `resolution` | **perdido inteiro** — o turno só persiste ao FECHAR, e tudo o que aconteceu dentro dele vai junto: a peça da action volta para onde o último fechamento a deixou, as master actions do mestre feitas com o turno aberto (peça, parede, nota) não chegam a ser gravadas (ver abaixo), e as reações e o que elas consumiram vão junto |
| Escolha do mestre para um escape (`escapeLanding`) | vem na `resolution` do mestre | perdida com o turno aberto |
| Barras | [`bars_updated`](#bars_updated) com o `seq` atual | **zeradas** — vivem só em memória: perdidas, nunca divergentes |
| Vida, Stamina e Aura | [`match_full_state.vitals` e `character_vitals_updated`](match-status-effects.md#barras-da-ficha-no-mapa), [`character_hp_changed`](#character_hp_changed) e ficha por REST | Voltam de `character_sheets` com os valores da última gravação bem-sucedida. |
| Histórico | REST ([`match-history.md`](match-history.md)) | REST — nada que já fechou se perde; master actions fora de turno gravadas no instante, as de dentro de um turno com o fechamento dele |
| NPC posto no mapa | — | reinscrito, idempotente, no `Init` da sessão ([`match-npcs.md`](match-npcs.md)); sobrevive mesmo quando o turno em que foi posto se perde |
| Relógio da história | `match_full_state.clock`; rodando, o cliente conta a partir do recebimento | **volta pausado** no último checkpoint (grava a cada 60 s rodando); perde ≤ 1 min, nunca soma o tempo parado. Ver [`match-clock.md` §7](match-clock.md#7-reconexão-reinício-queda) |
| Duas abas (mesma conta conecta de novo) | a última vence — a antiga recebe [`connection_replaced`](#connection_replaced) e é fechada pelo servidor (B4) | — |
| `Register` numa sala que já fechou (`Run` retornou) | não trava — `ErrRoomClosed`; o mestre tenta uma vez mais contra uma sala nova (`GetOrCreateRoom`), o jogador recebe `lobby_not_open` (B7) — **exceto** se a partida acabou nessa janela: jogador **e** mestre recebem `match_ended` + close 4002, sem retry ([`game-lobby.md`](game-lobby.md)) | — |

**Por que o tabuleiro volta e o turno não** (spec §4.3, marcado com ⭐ lá). O tabuleiro é
gravado a cada `start_match`, a cada fechamento de turno (na transação do próprio turno) e —
**entre turnos** — a cada master action de peça e a cada interação/revelação de parede; nunca
na ABERTURA de uma action, nem com um turno aberto. A peça anda no `piece_moved`
que a abertura emite, mas se o servidor cair antes do próximo salvamento, essa gravação nunca
aconteceu: o tabuleiro que volta é o de ANTES da action que estava em curso, e o turno em si —
fila, reações anexadas, a escolha do mestre para um escape — some inteiro.

**Dentro de um turno aberto, nada é salvo antes do fechamento** (decisão do dono do produto,
2026-10-01). Com o turno aberto o tabuleiro já inclui a peça que a abertura moveu, e um
salvamento ali gravaria o efeito de um turno que ainda não existe no banco. Por isso a master
action de peça e a interação/revelação de parede **não** salvam o tabuleiro com turno aberto, e
as master actions feitas nele ficam guardadas em memória até o fechamento, que grava numa
**transação só** o turno, as master actions, o HP que ele aplicou (as barras de cada ficha
atingida, em `character_sheets`), o tabuleiro com o fog de cada jogador e — quando o mesmo
`open_next_action` também acaba a rodada — o fim dela e a rodada seguinte; ou nada disso, se ela
falhar (o tabuleiro e as fichas gravados continuam os do último fechamento; o fim da rodada, que
aconteceu na mesa, ainda é gravado com a seguinte numa transação só deles — e, se também essa
falhar, vai com a próxima gravação da rodada seguinte). Um comando do mestre,
uma transação (dono do produto, 2026-10-02). Se o servidor cair —
ou a sala fechar porque todos saíram, que para a persistência é o mesmo que um reinício — antes
do fechamento, o turno volta inteiro ao último fechamento: a peça da action, o arrasto do
mestre, a porta que ele abriu e as master actions correspondentes somem juntos. O histórico
nunca mostra uma master action de um turno que não foi gravado. Nenhum outro verbo encerra um
turno sem fechá-lo. O servidor recusa `change_scene` e `change_round_mode` com turno aberto.
`kick_player` tira um jogador da mesa e mantém o turno.

**O que fica de fora do "tudo junto"** — gravado na hora mesmo com turno aberto, ou fora da
transação do turno:

- a troca de regime ([`change_round_mode`](#change_round_mode)) acontece entre turnos. O servidor
  grava na hora o evento em `match_events` e o `mode` da linha do round.
- a inscrição de um NPC — por [`add_npc`](#add_npc) ou pelo **pôr** de um NPC que ainda não
  participava — grava `match_participants` na hora; depois de um reinício que perca o turno, o
  NPC continua na partida, sem peça no tabuleiro.

O HP **não** é mais exceção: até 2026-10-02 os casos de uso o gravavam antes e fora da transação
do turno. Se a transação do turno falhar, o dano aplicado continua na ficha em memória — a mesa
já recebeu o [`character_hp_changed`](#character_hp_changed) —, e a sala guarda a ficha como
**não gravada**: o próximo fechamento bem-sucedido, qualquer que seja a ficha que ele atingir,
grava também as barras dela. As gravações de efeitos, testes e ajustes de barra fora de turno
também levam as fichas pendentes. A sala grava só as fichas que alterou para preservar edições
por REST nas demais. Se o servidor reiniciar antes dessa nova tentativa, a ficha volta às barras
da última gravação bem-sucedida.

**O fog memory do jogador volta pelo mesmo caminho.** `player_memories` é gravado junto com o
tabuleiro — no fechamento de turno, dentro da transação do `PersistTurnClose`; entre turnos, no
mesmo `persistBoard` —, então um jogador que reconecta longe de uma parede que já viu antes ainda a
recebe em `map_full_state` — a memória, não a visão atual, é o que decide (ver a seção de
fog em [`maps.md`](maps.md)).

**Por que a fila não volta** (design spec §4.2, "Por que só reconciliar"). As barras que uma
ação enfileirada cobra são cobradas na hora do enfileiramento e vivem só em memória
(`bars_updated`, sem tabela por trás). Uma fila persistida sobre barras zeradas por um
reinício seria um estado que nunca existiu — perder a fila é aceitável; fazê-la divergir do
que as barras mostram não é. Por isso `ownQueue` volta `[]` depois de um reinício, e não uma
versão "recuperada" das ações que estavam pendentes: ver a regra de reconciliação, acima, na
seção de [`match_full_state`](#match_full_state).

## 10. O que este contrato ainda não entrega

Registrado aqui para que a Fase 6 não descubra na integração. Fontes:
[`../match/flows/05-lacunas.md`](../match/flows/05-lacunas.md) e `AGENTS.md` § Known Issues.

| Lacuna | Consequência para o front |
|---|---|
| **`turn_opened.actionType` é sempre `""`** | Não ramifique por ele. |
| **`skills[]` é legado** | `skills[].difficulty` é aceito e persistido, mas **não é a corrente**: nenhuma margem atravessa por ele e nenhum desfecho o lê (a `Evasion` das fechadas é a exceção, por nome). A corrente de testes existe desde a fase 2 e usa `tests`/`chain` ([contrato](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação)). |
| **A corrente da fila se perde no reinício** | Como a fila inteira e o turno aberto: a corrente só é gravada com o fechamento do turno. |
| **`ReboundDamage` nunca é aplicado ao ator** | Viaja no registro do turno, não vira dano. |
| **Armadura reduz zero** | Não existe entidade de armadura. A linha está codificada porque a forma importa. |
| **Remoção de NPC ao vivo não existe** | Tirar um NPC de uma sessão VIVA esbarra em ação dele na fila, turno aberto com ele como ator/alvo, reação pendente — regras que ninguém decidiu ainda. O REST `DELETE /matches/{uuid}/npcs/{sheet_uuid}` (ver [`match-npcs.md`](match-npcs.md)) continua funcionando, mas só vale para a próxima vez que a sala nascer: uma partida em andamento não some com o NPC removido, e não existe verbo de WS equivalente a `add_npc` no sentido contrário. |
| **A semântica de `Z` está em aberto** | `PieceMovedPayload.Z` é altura virtual em metros; `Move.Position[2]` é o índice `z` da grade — grandezas possivelmente diferentes, nunca reconciliadas. Por isso o servidor preserva o `Z` que a peça já tinha em vez de escrever `Move.Position[2]` sobre ele. Bloqueia qualquer cliente que queira escrever elevação até a pergunta "`Move.Position[2]` é metro ou índice de grade?" ser respondida. Vale para todo caminho que aplica movimento (ação de turno e reação, na abertura ou no fechamento) — é o mesmo `applyMove`. |

## Mudanças da fase 3, PR 2

Resumo para o front (2026-12-19; contrato escrito antes do código). O detalhe dos status está em
[`match-status-effects.md`](match-status-effects.md#mudanças-da-fase-3-pr-2); o dos testes automáticos, em
[`match-skill-tests.md`](match-skill-tests.md#mudanças-da-fase-3-pr-2).

### `resolution_updated.targets[].stun` — o atordoamento depois do dano

Cada alvo com **dano final > 0** ganha o teste de **Tenacidade contra o dano final**. Ele é rolado **uma
vez**, na primeira resolução do turno em que o alvo tem dano final > 0, e depois só **relido** contra o dano
final de cada resolução nova (uma edição do mestre no dano muda a comparação, nunca os dados).

Visão do **mestre**:

```json
"stun": {
  "outcome": {
    "skillValue": 4, "dice": [3, 5], "rolled": [3, 5], "diceTotal": 8,
    "bias": 0, "modifier": 0, "passive": false, "total": 12,
    "critical": false, "criticalFailure": false, "autoFailed": false
  },
  "finalDamage": 20,
  "failed": true,
  "points": 8
}
```

Visão do **jogador** (só no liquidado, ver abaixo):

```json
"stun": { "total": 12, "finalDamage": 20, "failed": true, "points": 8 }
```

| Campo | Notas |
|---|---|
| `outcome` | **só o mestre**: a rolagem inteira, com o mesmo nome e a mesma forma do `outcome` do `MasterTest` ([`match-skill-tests.md` §5](match-skill-tests.md#visão-do-mestre)); o número que se compara é `outcome.total`. Por quê: `skillValue`, `bias`, `modifier` e `rolled` são segredos do mestre, e o viés vem dos status do alvo (entregaria um status escondido) |
| `total` | **só o jogador**: o `outcome.total`, sem o resto da rolagem |
| `finalDamage` | a CD: o dano final deste alvo (o `projectedDamage`) |
| `failed` | `total < finalDamage` |
| `points` | só com `failed`: `finalDamage − total`, o que entra (ou soma) no Atordoado |

- **Ausente** quando o dano final é 0 (esquivou, aparou até zerar, golpe sem dano).
- **Turno aberto: só o mestre** (como todo o cálculo aberto). Um alvo com `dies: true` ainda mostra o `stun`
  ao mestre, mas, se ele morrer no fechamento, o Atordoado não entra.
- **Liquidado** (`isSettled: true`): o mestre recebe a forma dele; o jogador recebe a forma cortada **só se
  lê o teste de atordoamento** (a regra de [`automatic_tests`](match-skill-tests.md#automatic_tests): a lista do Atordoado que ele criou
  ou somou, o dono só se estiver nela; quando passou, quem veria um Atordoado público); os outros recebem o alvo sem
  `stun`. Ausente no liquidado de um alvo que morreu no golpe. O histórico faz o mesmo corte (o `outcome` só
  ao mestre).

### O fechamento do turno

No fechamento (pelos três verbos), **depois do dano**: cada alvo vivo que falhou ganha o Atordoado (ou soma
nele). A ordem na pista direta passa a ser:

`character_hp_changed` → `action_cancelled` (o Morto) → `status_effects_updated` (o Morto, o Atordoado) →
[`automatic_tests`](match-skill-tests.md#automatic_tests) (`cause: "hit"`) → `turn_closed` →
`resolution_updated` (liquidado).

Tudo na transação do fechamento (o Atordoado, o evento `applied`/`edited` dele com o `actionId` da ação do
turno, o teste).

### O round disputado que fecha cobra

Um round **contado** que fecha (`open_next_action`, o mesmo do `clock_changed` `kind: "round"`) cobra **um
round de status** de cada personagem com efeito que cobra ([`match-status-effects.md`](match-status-effects.md#o-round-de-status)):
Vida pela intensidade, Cura de quem sangra desacordado, recuperações e, por último, a barra de frio.
**A morte entra direto, sem prévia**, inclusive por frio. O frio por si só não gera
`character_hp_changed`. Os testes de cada subida vão em `automatic_tests` para quem vê o Congelando.
Ver o Inconsciente ou o Morto não dá acesso à barra nem aos testes. A sala grava o progresso do
intervalo, as mudanças dos efeitos e os testes com o mesmo `tickId` da cobrança. As mensagens da cobrança (`character_hp_changed` → `action_cancelled` → `status_effects_updated` →
`automatic_tests` com `cause: "round"`) vêm pela pista direta, **sem ordem garantida** contra o
`round_closed` e o `clock_changed` (pista de broadcast). Gravada na transação do fim do round
(`PersistRoundClose`, ou na do fechamento do turno quando o mesmo comando fecha os dois).

**A sobra** de uma recuperação que zerou os pontos nessa cobrança entra na velocidade do **próximo ato**
daquele personagem que cobra alguma barra (metade em cada barra numa ação combinada, para baixo), sem campo
próprio: ela aparece no total da velocidade. Ela vive como os modificadores do duelo
([Até quando vale um modificador do duelo](../match/combat-engine.md#até-quando-vale-um-modificador-do-duelo)): as ações dele que esperam na fila
já a mostram, re-descritas ao mestre em `action_queued` quando o round fecha, até a primeira abrir (ou uma
reação dele que cobra barra ser enviada) e gastá-la. Perde-se quando o round volta a `Free`, na troca de
cena, no fim da partida e no fim de um round disputado em que ele podia agir e não agiu nem reagiu. O
salto do relógio e o round livre nunca a dão.

### A corrente contra um status

`enqueue_action`, `attach_reaction` e `add_chain_test` aceitam `against` num teste da corrente — ver
[`match-skill-tests.md`](match-skill-tests.md#a-corrente-contra-um-status-against).

### Erros

Os códigos novos são do relógio (`clock_preview_stale`, [`match-clock.md`](match-clock.md#mudanças-da-fase-3-pr-2));
as frases novas de `status_effect_invalid` e `skill_test_invalid` estão nos contratos dos status e dos testes.
## 11. Em construção

### O mestre age por personagem de jogador

A regra (dono, 2026-11-30) e as cinco perguntas em aberto estão na página viva:
[O mestre › Em construção](../../game/combate/o-mestre.md#em-construção). Ainda não implementado:
hoje vale o §2 (ficha de jogador continua negada ao mestre).

Restrição técnica para quando for feito: **não trocar o dono em `charToPlayer`** (névoa, visões e
posse do jogador saem dali). É uma permissão a mais, por personagem e por partida, com o autor da
ação gravado à parte. Por que foi decidido:
`System_X_System_React/docs/superpowers/specs/2026-11-30-master-acts-for-player-prompt.md`.

### Comandos espaciais após uma troca

O cliente conserva a revisão recebida em [map_full_state](match-maps-live.md) e informa `mapRevision` no envelope de `enqueue_action`, `attach_reaction`, `enqueue_master_action`, `edit_action`, `piece_moved`, `piece_removed` e `watch_piece_view`. A ausência equivale à revisão zero. Revisão divergente gera `stale_map` antes de executar o comando. As projeções espaciais seguem pela fila direta, ordenadas em relação ao novo tabuleiro. A projeção de movimentos vem depois do retrato na troca e depois de `match_full_state` na reconexão.

## O dano que volta

Fase 4, PR 1. Sem alteração no envio. Em `resolution_updated`, quando o soco
(`attack.weapon` ausente ou `Fist`) chega ao alvo e a Defesa alcança o acerto menos 10,
`defenseApplied` é o total da Defesa. O excedente volta ao atacante. Acerto crítico
divide o excedente por dois, arredondando para baixo. Erro crítico dobra o excedente.
A Defesa do atacante rola uma vez por alvo que devolveu dano. Bloqueada por status,
vale zero. O dano que sobra não volta de novo.

Trecho da resolução liquidada para o jogador que lê o teste, com um soco de 20 contra
Defesa 50, Defesa do atacante 22 e Tenacidade 6.

```json
{
  "targets": [{
    "rawDamage": 20, "defenseApplied": 50, "projectedDamage": 0,
    "returned": {"raw": 30, "defenseTotal": 22, "final": 8}
  }],
  "return": {
    "actorId": "11111111-1111-4111-8111-111111111111", "final": 8,
    "stun": {"total": 6, "finalDamage": 8, "failed": true, "points": 2}
  }
}
```

- `targets[].returned` só existe com retorno bruto positivo após o crítico, mesmo se
  `final` for zero. O mestre recebe `defense` com o resultado completo no lugar de
  `defenseTotal`. O retorno não muda o residual que chega ao próximo alvo.
- `return` agrega as perdas líquidas do atacante. Só existe quando houve devolução.
  Se o atacante também for um dos `targets`, `return.dies` já conta o golpe e a devolução
  juntos e vale sobre o `targets[].dies` dele.
  `dies` só chega ao mestre quando verdadeiro. Uma Tenacidade contra a soma positiva
  usa a mesma projeção de `targets[].stun` e um teste em `automatic_tests` com
  `cause: "hit"` para o atacante. Se o retorno for letal,
  `return.stun` já fica ausente na prévia e o fechamento não grava Tenacidade.
- Prévia e reconexão durante o turno só mostram o cálculo ao mestre. No fechamento,
  o jogador não recebe o detalhe de um alvo Escondido nem os campos de retorno de
  um atacante que não percebe. Vida continua privada. Sem retorno, os campos novos
  ficam ausentes. Armas, paredes, esquiva, aparo, repelir e golpe já parado não devolvem dano.

Se o atacante também constar entre os alvos e receber retorno líquido positivo,
a ficha perde Vida uma vez. O teste único em `return.stun` considera o dano direto
mais o retorno. Cada parcela continua no seu campo, `targets[].projectedDamage`
e `return.final`, respectivamente.

## Agarrar

Em `enqueue_action`, use `attack.grab` com um único outro personagem em `targetId`.
O modo `simple` usa Rapidez (`Quickness`) e `targeted` usa Precisão (`Accuracy`).
O jogador escolhe o modo. O servidor define a perícia e ignora a indicada em
`hit.skillName` depois de validar o nome. Ataque sem `grab` mantém o comportamento anterior.

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "11111111-1111-4111-8111-111111111111",
    "targetId": ["22222222-2222-4222-8222-222222222222"],
    "attack": {"grab": "simple", "hit": {}}
  }
}
```

- Arma, área, Carga, alvo duplicado, o próprio ator ou parede invalidam o agarrão.
  Sem proficiência, dados de arma ou golpe adicional. `attack.damage` não alimenta a conta.
  `damageSkill` vale `Grab` na fila e na resolução.
- Em `attach_reaction`, a reação ativa precisa de `grabResistance` no topo do payload.
  Aceita `Force` ou `Sneak`. A reação padrão usa Forçar passivo sem dado. `nothing`
  e incapacidade dão zero. Enviar a escolha fora de uma reação ativa ao agarrão é inválido.
- Em `edit_action` do agarrão aberto, o mestre pode enviar `hitSkill` com um nome
  de perícia válido e `vetoRestraint` booleano. `true` veta o novo Preso e `false`
  desfaz o veto. O dano permanece. A troca de alvo em `targetIds` mantém as exigências
  da declaração. Condição sobre `damage` é recusada. A condição `defense` da reação
  vale para o esmagamento mesmo em `nothing`. Se o alvo não pode reagir,
  a Defesa bloqueada vale zero. A prévia de uma reação derrubada já usa
  a Defesa rolada da Guarda aberta.

As recusas chegam em `error`, antes de cobrar a barra.

| Código | Mensagem | Motivo |
|---|---|---|
| `invalid_action` | `Escolha um modo de agarrar válido.` | `grab` diferente de `simple` e `targeted`. |
| `invalid_action` | `O agarrão não aceita arma, carga ou ataque em área.` | Arma, `charge` ou `spread` no ataque. |
| `game_error` | `Escolha um único outro personagem para agarrar.` | Nenhum alvo, mais de um, o próprio ator ou uma parede. |
| `game_error` | `Agarrar exige uma ação.` | `attack.grab` numa reação. |
| `game_error` | `A resistência ao agarrão pertence à reação.` | `grabResistance` no `enqueue_action`. |
| `game_error` | `Escolha Forçar ou Deslizar para resistir ao agarrão.` | Reação ativa ao agarrão sem `grabResistance` válido. |
| `game_error` | `Só uma reação ativa a um agarrão permite escolher a resistência.` | `grabResistance` numa reação passiva ou a outro ataque. |

Exemplo de reação ativa ao agarrão com Deslizar.

```json
{
  "type": "attach_reaction",
  "payload": {
    "actorId": "22222222-2222-4222-8222-222222222222",
    "reactToId": "33333333-3333-4333-8333-333333333333",
    "reactionKind": "dodge",
    "dodge": {"rollCheck": {"skillName": "Reflex"}},
    "grabResistance": "Sneak"
  }
}
```

### Resultado do agarrão

`resolution_updated.targets[].grab` só aparece no agarrão. Sem contato traz
apenas `{"contact":false}`. Com contato informa `contact: true`, `held` quando
quem agarrou venceu ou empatou e `resistanceSkill` quando houve resistência.
Os indicadores opcionais omitidos valem falso.

| Leitor | Dados da disputa |
|---|---|
| Mestre | `grab`, `resistance` e `defense` com os resultados completos. `applyRestraint` prevê o novo Preso, `alreadyRestrained` avisa de vínculo anterior e `vetoed` indica veto. |
| Jogador que vê o resultado | `grabTotal`, `resistanceTotal` e `defenseTotal`, sem dados nem decisões do mestre. |

`rawDamage` é a diferença positiva da disputa. `defenseApplied` desconta a Defesa do
corpo. `projectedDamage` já inclui o crítico do acerto. Uma falha automática do acerto impede a disputa. Um empate na disputa prende com dano
zero. O dano positivo segue o fluxo de `stun` do golpe. O turno aberto e sua
reconexão mostram a prévia só ao mestre. O fechamento emite a resolução por leitor
e atualiza os [status](match-status-effects.md) pela via habitual.

Quando o leitor não percebe quem agarrou, a resolução liquidada preserva o dano público
e omite o bloco `grab` inteiro. A projeção também omite modificadores
que identificariam um personagem Escondido pelo campo `againstId`. Não se envia a resistência que permitiria recompor o
total do oponente. Se o alvo recusar a reação ou estiver incapaz, a resistência zero
faz o dano bruto coincidir com o total do agarrão. O status oculta o `holderId`
para quem não percebe o personagem.

## Soltar

Quem segura pode largar um dos personagens presos com uma ação própria.
O mestre pode declará-la por um NPC. Em `releaseEffectId`, envie o UUID do
efeito `restrained` de quem vai ser solto. Não envie `targetId`.

```json
{
  "type": "enqueue_action",
  "payload": {
    "actorId": "22222222-2222-4222-8222-222222222222",
    "releaseEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
  }
}
```

Soltar consome a barra comum e dispensa a disputa. No round disputado, a
velocidade da ação rola normalmente. A abertura remove apenas esse
Preso se o ator ainda o segura. Se o efeito sumiu ou mudou de mãos, o custo
permanece e nenhum outro vínculo sai. O mestre e o dono do ator podem ver
`releaseEffectId` na ação. Terceiros não recebem esse UUID pela ação.

| Recusa (`skill_test_invalid`) | Motivo |
|---|---|
| `Esse efeito não existe.` | Efeito ausente, invisível ou que o ator não segura. |
| `Soltar exige uma ação própria, sem teste.` | Reação ou combinação com teste, alvo, movimento, ataque ou outra parte da ação. |

Para tentar sair à força ou ajudar um aliado, use [um teste contra o Preso](match-skill-tests.md#sair-de-um-agarrão).
Se a falta dessa disputa chegar ao acerto, quem não vê a oposição recebe a resolução
[sem o total](#total-que-levou-uma-penalidade-oculta), com os dados, o crítico e o dano final.
O mestre também pode [remover o efeito diretamente](match-status-effects.md).

## Golpe carregado

A declaração usa [o teste de Carga com pontos](match-skill-tests.md#golpe-carregado).
A quantidade atrasa a chave de ação na fila. A indicação de velocidade da barra,
o preço e o saldo mantêm o significado anterior. O teste registra `strikeSpeed`
separadamente. A resolução inclui a falta da Carga no acerto e o bônus no
dano bruto, inclusive para o cálculo do dano que volta no punho. A Guarda aberta
por falta de 10 ou mais aparece em `status_effects_updated` na abertura.
Os campos legados `attack.charge` e `move.charge` não declaram pontos.


## Repelir e velocidade de ação (23/12/2026)

`attach_reaction` mantém a forma de `repel`. A velocidade vem da ação identificada em
`consumedActionIds`, se houver, com os mesmos dados e condição do mestre. Troca e cancelamento
juntos pedem no máximo um nível de desvantagem do sistema. A arma e o oponente da reação
determinam o uso do bônus anterior. Sem pendente na barra de ação vale Ligeireza.

O front lê o dano pela resolução e o saldo em `targets[].payouts[]` com `applies: "action_speed"`.
`amount` positivo vale contra o repelido com a mesma arma, negativo vale contra qualquer um.
O saldo vale tanto para sucesso como para aparo. Por exemplo, margem +2 com atraso de 3
gera −1. Saldo zero, golpe que entrou ou regime livre não geram essa entrada. Preserve a
ausência pelo corte de visibilidade. A margem bruta e o rótulo não bastam para inferir saldo.

## Resultado dos contra-ataques

`resolution_updated.counterattacks[]` separa os golpes dirigidos ao atacante
original. O mestre recebe a prévia. Na liquidação, cada leitor recebe o que
pode ver. Uma lista `targets` vazia no golpe original não significa que não
houve dano no turno.

| Campo do item | Significado |
|---|---|
| `actionId` | O `reactionId` do contra-ataque. |
| `actorId` | Ficha de quem contra-atacou. |
| `result` | Resultado contra o atacante original. Segue a forma de um item de `targets`, com a resposta, Defesa, dano e Tenacidade desse golpe. |
| `result.hitTotal` | Acerto do contra-ataque. Omita o número na tela se o servidor o cortou por CD oculta. |
| `return` | Dano que voltou ao autor do soco, quando houver. |

Não some as prévias. O fechamento aplica a perda consolidada de cada ficha.
Para atualizar Vida use `character_hp_changed`. Veja também o
[histórico](match-history.md#contra-ataques-e-respostas-do-mesmo-turno).
