# Match NPCs API

Rostering de NPCs por partida: o mestre põe e tira fichas de NPC (`playerUuid == null`,
`masterUuid` preenchido) da lista de participantes (`match_participants`), sem depender de
inscrição/aceite como um jogador.

## POST /matches/{uuid}/npcs — Adicionar NPC à partida

**Auth:** JWT (apenas o mestre da partida)

### Request

```json
{
  "characterSheetUuid": "uuid-v4"
}
```

| Campo | Regra |
|---|---|
| `uuid` (path) | UUID da partida |
| `characterSheetUuid` | obrigatório; deve ser uma ficha NPC (`playerUuid == null`) pertencente ao mestre da partida **ou** à campanha da partida |

### Response 201

```json
{
  "participant": {
    "uuid": "...",
    "matchUuid": "...",
    "characterSheetUuid": "...",
    "joinedAt": "2026-09-20T19:30:00Z"
  }
}
```

### Respostas

| Status | Situação |
|---|---|
| 201 | NPC adicionado ao roster, retorna `{ "participant": MatchNPCResponse }` |
| 400 | Body malformado ou `uuid` de partida inválido |
| 401 | Sem JWT |
| 403 | Usuário autenticado não é o mestre da partida (`ErrNotMatchMaster`) |
| 404 | Partida não encontrada (`ErrMatchNotFound`) **ou** ficha de personagem não encontrada (`ErrCharacterSheetNotFound`) |
| 422 | `characterSheetUuid` ausente/schema inválido, **ou** validação de domínio: ficha não é NPC (`ErrSheetNotNPC`), ficha não pertence ao mestre nem à campanha (`ErrSheetNotOwnedByMaster`), partida já encerrada (`ErrMatchAlreadyFinished`), NPC já está na partida (`ErrNPCAlreadyInMatch`) |
| 500 | Erro interno |

A autorização do requisitante é checada **antes** de ler a ficha: se o usuário não é o
mestre da partida, a resposta é 403 mesmo que a ficha informada não exista — o endpoint não
vaza se a ficha de outra pessoa existe ou não.

---

## DELETE /matches/{uuid}/npcs/{sheet_uuid} — Remover NPC da partida

**Auth:** JWT (apenas o mestre da partida)

### Request

Sem body. Path params apenas.

| Campo | Regra |
|---|---|
| `uuid` (path) | UUID da partida |
| `sheet_uuid` (path) | UUID da ficha de personagem do NPC a remover |

### Response

`204 No Content`, sem body.

### Respostas

| Status | Situação |
|---|---|
| 204 | NPC removido do roster |
| 400 | `uuid` de partida ou `sheet_uuid` inválido |
| 401 | Sem JWT |
| 403 | Usuário autenticado não é o mestre da partida (`ErrNotMatchMaster`) |
| 404 | Partida não encontrada (`ErrMatchNotFound`) **ou** NPC não está na partida (`ErrNPCNotInMatch`) |
| 500 | Erro interno |

Ao contrário do POST, o handler de remoção **não** tem um caso 422: `RemoveMatchNPCUC` só
devolve `ErrMatchNotFound`, `ErrNotMatchMaster` e `ErrNPCNotInMatch`, então o `switch` do
handler foi enxugado para mapear só esses três — não existe branch 422 vivo aqui, mesmo que
a rota declare 422 na lista de erros do Huma. Também não há guarda de partida já encerrada:
tirar um NPC de uma partida encerrada é inofensivo e recusar isso só atrapalharia limpeza.

---

## O que este endpoint não faz

Este POST sozinho não coloca o NPC numa partida **já em andamento**. A `MatchSession` — o
estado vivo de combate, com `CharacterStatus`, barras e fog — mora na memória do processo do
game server (`cmd/game`, :8081); este endpoint REST roda no `cmd/api` (:5000), um processo
separado, sem pool nem memória compartilhada com o game server. Sozinho, o POST só grava
`match_participants`; o NPC entra na sessão viva quando a sala renasce — `Room.StartMatch` ou
o caminho de rehidratação — e `InitMatchSessionUC` recarrega o roster do zero, trazendo o NPC
junto com seu `CharacterStatus` e as duas barras.

**O caminho para o meio da partida é o verbo de WS `add_npc`** (ver
[`match-combat-ws.md`](match-combat-ws.md) §4), enviado pelo mestre direto ao game server.
Ele roda o MESMO `AddMatchNPCUC` deste endpoint e, havendo sessão viva, injeta a ficha nela em
seguida. Um NPC posto por este POST enquanto a partida já está em andamento fica só no banco
até o mestre reenviar `add_npc` pelo WS: o verbo tolera a "duplicata" que o banco reportaria
(o NPC já está em `match_participants`, `ErrNPCAlreadyInMatch`) e sincroniza a sessão mesmo
assim — é assim que o REST-no-meio-da-partida se resolve.

Se o mestre reviveu um NPC sem peça e o retirou da lista enquanto a sala estava vazia,
o NPC fica fora da sessão quando a mesa reabre. Se o mestre o reinscrever com `add_npc`,
a sessão recupera também a [remoção de Morto](match-status-effects.md#morto-dead) gravada
nessa partida. Se o NPC continuar fora da sessão, o encerramento preserva a marca da ficha.

**Pôr a peça de um NPC no tabuleiro também o inscreve.** Com a partida em andamento, o mestre
põe uma peça pelo WS (`enqueue_master_action` com `move`, ver
[`match-combat-ws.md`](match-combat-ws.md) §4); se o personagem é NPC dele e ainda não está na
partida, o game server roda o MESMO caminho do `add_npc` — `AddMatchNPCUC`, injeção na sessão,
`npc_added` e [`character_vitals_updated`](match-status-effects.md#character_vitals_updated)
para o mestre e `bars_updated` — e só então cria a peça. Um NPC que já participa só
ganha a peça. Tirar a peça (`remove`) **não** o desinscreve.

Nos dois caminhos pelo WS, se o mestre reconectar e pedir o fim da partida durante a
inscrição, o fim espera o comando inteiro. Se o fim já estiver em curso, a inscrição
[aguarda o resultado](match-combat-ws.md#add_npc).

**Remoção continua só-na-próxima-sala.** O `DELETE` abaixo não tem par ao vivo: tirar um NPC
de uma sessão em andamento esbarra em regras de combate ainda não decididas (ação dele na
fila, turno aberto com ele como ator/alvo, reação pendente) e fica registrado como lacuna em
[`match-combat-ws.md`](match-combat-ws.md) §10.

---

## B11 — peça de NPC no tabuleiro entra sozinha, sem passar por este POST

`InitMatchSessionUC.Init` — que roda tanto no `start_match` quanto na reidratação depois de um
reinício do `cmd/game` — lê o tabuleiro da partida (`match_boards`, spec §4.3) **antes** de
montar a sessão. Para cada peça cujo personagem ainda não é participante, ele chama o MESMO
`AddMatchNPCUC.Add` que este POST usa, com o mestre da partida como requisitante:

- Sucesso ou `ErrNPCAlreadyInMatch` (o NPC já estava no roster, por uma corrida ou por já ter
  passado por este POST ou pelo `add_npc`) → segue normal; a lista de participantes é relida
  depois do laço, então o NPC recém-inscrito já entra na sessão que nasce.
- `ErrSheetNotNPC`, `ErrCharacterSheetNotFound`, `ErrSheetNotOwnedByMaster` → a peça é
  **pulada**, com log. Uma peça de personagem de jogador que nunca foi inscrito (`ErrSheetNotNPC`)
  fica no tabuleiro mas o personagem **não** entra na sessão — o Init nunca aborta por causa de
  uma peça que não devia estar ali.
- Se falhar a leitura auxiliar do tabuleiro ou do mestre para inscrever NPCs, o
  servidor registra o erro e segue. A [recarga do mapa ativo](match-maps.md)
  feita pela sala antes de chamar `Init` no início da partida continua obrigatória.

### Enquanto a sala não confirmou os status

A consulta de status cobre só as fichas do elenco. Se o NPC ficar de fora, a
partida continua e o mestre vê a peça. Os jogadores não a recebem no
[`map_full_state`](maps.md#map_full_state), mesmo dentro do campo de visão.
Se o mestre arrastar ou retirar a peça, os jogadores também ficam sem o
aviso e sem acesso à ação no histórico. A sala conserva o valor de `visible`
no tabuleiro.

A peça identifica a ficha pelo UUID, sem indicar seu dono. A proteção vale para
qualquer UUID de ficha fora do elenco, inclusive o de um personagem de jogador
que não entrou na partida. Peças sem ficha e o [lobby](match-maps.md)
mantêm as regras próprias.

Reconectar à mesma sala ou recarregar o tabuleiro não inscreve a ficha.
O mestre pode usar [`add_npc`](match-combat-ws.md#add_npc) para confirmar o NPC
ao vivo. Se a sala for recriada, `Init` tenta inscrevê-lo de novo. Confirmados os
status, cada jogador só recebe a peça se a enxergar, respeitando inclusive
[Escondido](match-status-effects.md#hidden-escondido).

Se a peça já estava no tabuleiro, a confirmação ao vivo também atualiza a
[perspectiva observada pelo mestre](maps.md#piece_view-servidor--mestre).
Se o movimento de um PJ gerar um novo mapa para o dono, esse mapa chega
antes do aviso da peça do NPC ou já considera a inscrição e a visão do PJ.

### Nova tentativa

**É idempotente.** Chamar `Init` de novo sobre o mesmo estado (uma reidratação, por exemplo)
não gera uma segunda inscrição: a peça do NPC já enrolado aparece na primeira leitura de
participantes, então `Add` nem é chamado de novo. Isso também conserta, sem tocar no banco à
mão, qualquer partida que já exista com uma peça de NPC solta no tabuleiro e nunca inscrita.

Isto fecha, pelo lado do `Init`, o que a seção anterior já descrevia pelo lado do `add_npc`
mid-match e do "pôr" de uma peça pelo master action: as três portas — este POST, o `add_npc`
de WS, e agora o próprio nascimento da sessão — rodam o mesmo `AddMatchNPCUC.Add` e por isso
concordam sobre quem está na partida.
