# Match Maps API

## Overview

Anexo de abertura e mapa ativo são independentes. Depois do início, só a [troca por WebSocket](match-maps-live.md) muda o mapa ativo. POST e DELETE continuam bloqueados.

## REST Endpoints

### POST /matches/{match_uuid}/map

Attach a map to a match. Replaces any previously attached map (upsert).

**Attaching a DIFFERENT map than the one currently attached deletes the match's own board**
(`match_boards` row and its `player_memories`, see "O tabuleiro da partida" below) — it was a
portrait of the old map and means nothing on the new one. Attaching the SAME map again leaves
the board untouched. Neither applies before the match's first board save; see "Ciclo de vida".

**Inheriting another match's board (B16).** Optionally, `inheritBoardFromMatchUuid` names a
match whose visited boards (pieces, wall state, and each player's fog) are copied together
with the active board as the opening map instead of a fresh snapshot of `mapUuid` — "uma partida começa de onde outra terminou".
Requirements, checked in this order:
- the source match cannot be **this same match** (`ErrSourceMatchIsTheSameMatch`) —
  inheriting from yourself would have nothing left to copy from;
- the source match must be in the **same campaign** as this one (`ErrSourceMatchNotInCampaign`);
- the source match must actually **have** a board to inherit (`ErrSourceMatchHasNoBoard`);
- that board must already be on **`mapUuid`** — the map this request is attaching
  (`ErrSourceMatchOnAnotherMap`).

When inheritance is requested, the delete-on-different-map rule above does not run — the
inherited board replaces whatever was there instead.

**Auth:** required (JWT Bearer)  
**Role:** match master only

**Request body:**
```json
{
  "mapUuid": "uuid",
  "inheritBoardFromMatchUuid": "uuid"
}
```
`inheritBoardFromMatchUuid` is optional; omit it for a plain attach/re-attach.

**Example — inheriting from a previous session's match:**
```json
POST /matches/8f14e2.../map
{
  "mapUuid": "76987813-409d-4d61-92d7-9d86aaf824c8",
  "inheritBoardFromMatchUuid": "6b4f636c-dc55-4a85-a761-0be84357a54c"
}
```
```json
200 OK
{
  "matchMap": {
    "matchUuid": "8f14e2...",
    "mapUuid": "76987813-409d-4d61-92d7-9d86aaf824c8",
    "attachedAt": "2026-09-30T12:00:00Z"
  }
}
```
The response shape is unchanged — the inherited board is not echoed here; `GET
/matches/{match_uuid}/map` and the game server's own board load (`LoadMatchBoardUC`) are what
surface it.

**Responses:**
| Status | Description |
|--------|-------------|
| 200 | Existe anexo ou mapa ativo |
| 400 | Bad request (invalid UUID) |
| 401 | Unauthenticated |
| 403 | Not the match master |
| 404 | Match or map not found (also the source match of `inheritBoardFromMatchUuid`, when absent) |
| 422 | Match already started, or (B16) the source match is itself, is not in this campaign, has no board to inherit, or is on a different map |
| 500 | Internal server error |

**`detail` strings — Portuguese sentences, stable; the front may key on them.** Every refusal of this route
carries the domain error's message verbatim in `detail` (no prefix). The 422s share one status,
so `detail` is the only way to tell them apart:

| Status | `detail` | When |
|--------|----------|------|
| 422 | `Não dá para trocar o mapa depois que a partida começou.` | the match already started (with or without inheriting) |
| 422 | `A partida de origem não pode ser a própria partida.` | `inheritBoardFromMatchUuid` is this match |
| 422 | `A partida de origem é de outra campanha.` | the source match is in another campaign |
| 422 | `O tabuleiro da partida de origem está em outro mapa.` | the source's board is a portrait of another map |
| 422 | `A partida de origem não tem tabuleiro para herdar.` | the source never saved a board |
| 404 | `Partida não encontrada.` | this match, or the source match, does not exist |
| 404 | `Mapa não encontrado.` | `mapUuid` does not exist |

Changing one of these strings is a contract change: the front's `INHERIT_REFUSALS`
(`MatchPage.tsx`) must change with it.

---

### GET /matches/{match_uuid}/map

Consulta o vínculo inicial (`mapUuid` e `attachedAt`) e o último mapa ativo (`activeMapUuid`). No lobby só há vínculo. A primeira troca numa partida que começou sem mapa devolve apenas `matchUuid` e `activeMapUuid`. O endpoint não entrega tabuleiros, exploração nem lista de visitados.

Exemplo após trocar de mapa numa partida iniciada com anexo.

```json
{"matchMap":{"matchUuid":"8f14e20a-6c71-4b2a-9eae-347ab9931181","mapUuid":"76987813-409d-4d61-92d7-9d86aaf824c8","attachedAt":"2026-12-20T12:00:00Z","activeMapUuid":"ab166fef-d06b-4075-a0ac-8a19ca541be8"}}
```

**Auth:** required (JWT Bearer)

**Responses:**
| Status | Description |
|--------|-------------|
| 200 | Existe anexo ou mapa ativo |
| 204 | Sem anexo nem mapa ativo |
| 400 | Bad request |
| 401 | Unauthenticated |
| 500 | Internal server error |

---

### DELETE /matches/{match_uuid}/map

Detach the map from a match.

**Auth:** required (JWT Bearer)  
**Role:** match master only

**Responses:**
| Status | Description |
|--------|-------------|
| 204 | Map detached |
| 400 | Bad request |
| 401 | Unauthenticated |
| 403 | Not the match master |
| 404 | Match or map not found |
| 422 | Match already started |
| 500 | Internal server error |

---

## O tabuleiro da partida

Desde a Fase 6 de fechamento de combate (spec `2026-09-27-combat-closure-back-design.md`
§4.3), a partida deixou de olhar direto para o mapa da campanha depois que anexa um: ela
ganha o próprio **retrato**, gravado em `match_boards` (uma linha por par `(match_uuid, map_uuid)`, com `match_uuid` como chave
estrangeira para `matches ON DELETE CASCADE`).

**Estrutura da linha:** `match_uuid`, `map_uuid` (de qual mapa ele partiu), `grid`, `bg`
(parte do retrato, como a grade; NULL = sem fundo), `pieces` (mesmo formato de `maps.pieces`), `walls` (as
paredes **inteiras**, com estado — aberta, trancada, HP, destruída, revelada) e
`updated_at`.

**É um retrato, não um diff.** Por isso:
- Editar o mapa da campanha com a partida rolando **não muda nada nela** — o retrato já
  se separou do mapa no instante em que foi salvo. Isso vale para a grade **e** para o
  fundo: trocar ou realinhar a imagem do mapa não mexe na partida em andamento.
- Duas partidas no mesmo mapa **nunca se tocam** — cada uma tem sua própria linha.
- `bg` é parte do retrato: o retrato fresco copia o fundo do mapa por valor e, dali em
  diante, `bg` NULL significa **sem fundo**, sempre congelado — um fundo que o mapa ganhe
  depois não entra na partida. Linhas antigas (em que NULL significava "herda") foram
  preenchidas com o fundo do mapa de origem pela migração
  `20261012000000_match_boards_freeze_bg`.

**Ciclo de vida.** A linha nasce no **primeiro salvamento**. Antes disso, carregar =
devolver um retrato fresco do mapa anexado, sem gravar nada (`LoadMatchBoardUC`, spec
§4.3 "Quem carrega", B14). Anexar **outro** mapa antes do início da partida apaga a linha
velha, os demais retratos herdados e suas memórias. Desanexar também limpa o conjunto.
Reanexar o mesmo mapa sem indicar origem preserva os retratos. O `start_match`
recarrega o tabuleiro antes de gravá-lo, então a partida começa no mapa anexado no
momento do início, mesmo que ele tenha mudado com a sala do lobby aberta. Se o mapa foi
**desanexado** com o lobby aberto, essa recarga (ou a de uma reconexão do mestre) não acha
mapa nenhum e **esvazia** o tabuleiro da sala — peças, paredes, grade, fundo — e manda o
tabuleiro vazio (`map_full_state`) a quem está conectado; uma partida iniciada assim não
grava linha em `match_boards`.

Se a recarga falhar depois de gravar o início, o servidor aguarda a
[retomada pelo mestre](game-lobby.md#start_match). A nova tentativa relê o
mapa ativo e instala o UUID dele antes de calcular a visão e a memória da
névoa. Escritas com o carimbo de anexo do lobby continuam sendo recusadas.

**Herdar de outra partida (B16).** `POST /matches/{match_uuid}/map` aceita
`inheritBoardFromMatchUuid`: em vez de começar de um retrato fresco do mapa, a partida herda
o tabuleiro — posições, estado das paredes e fog — de uma partida de origem **diferente desta
mesma partida**, **da mesma campanha**, que **tem** um tabuleiro para herdar e cujo tabuleiro
já está no **mesmo mapa** sendo anexado (as quatro checagens, nessa ordem, cada uma com seu
erro 422 — `ErrSourceMatchIsTheSameMatch`, `ErrSourceMatchNotInCampaign`,
`ErrSourceMatchHasNoBoard`, `ErrSourceMatchOnAnotherMap`). A checagem de "é a mesma partida"
vem primeiro e sem tocar o banco: herdar de si mesmo apagaria, no meio da cópia, a própria
linha de onde o `INSERT … SELECT` ainda vai ler.

A herança exige que o mapa escolhido seja o último ativo da origem. No lobby vale o anexo com retrato já salvo. A transação trava o destino e revalida a origem, substitui **todos** os retratos do destino e copia apenas as memórias de mapas com retrato, sem copiar o histórico. Uma falha desfaz também a anexação. As partidas continuam independentes.

A cópia expressa da memória inclui as portas secretas que cada jogador
descobriu. Cada um retoma as suas quando a partida começa. Anexar o mesmo
mapa a outra partida sem herança não transfere descobertas.

Durante a partida, a [troca de mapa](match-maps-live.md) grava origem, destino, memórias, relógio, cenas, rounds e eventos numa transação. Só ela avança `matches.map_revision` e altera `matches.active_map_uuid` após o início. Uma gravação comum de outro mapa não altera o ativo. A migração `20261221174500` descarta retratos e memórias órfãos de anexos antigos e recusa downgrade após trocas.

Uma gravação do lobby confere o mapa e o instante do anexo sob a mesma trava da partida. Depois de uma substituição, o lobby antigo não sobrescreve a herança. A tela recebe o novo tabuleiro na reconexão do mestre ou na abertura da partida.

Na [reconexão do mestre](game-lobby.md), o lobby preserva as edições
do mesmo anexo que ainda aguardavam gravação no começo da leitura ou
ocorreram durante a consulta. A sala continua enviando o mapa atualizado
mesmo se a escrita falhou. Uma gravação posterior do tabuleiro no lobby
leva as edições que ainda estão em memória. Se a sala fechar ou a partida
começar antes disso, vale o último retrato disponível no banco. Reanexar
o mesmo mapa também muda o instante do vínculo e permite carregar outro
retrato, inclusive o herdado.

**Quando persiste** (B3, spec §4.3 "Quando persiste"): a cada mudança definitiva do
tabuleiro — o movimento e a remoção de peça no lobby, `start_match` (antes de a sessão de
combate começar), os três verbos que fecham um turno (`close_turn`, `open_next_action`,
`pull_action`) e, **entre turnos**, as master actions de peça (mover/pôr/tirar) e a
interação/revelação de parede pelo mestre. Com um turno aberto nada é salvo antes do
fechamento dele (decisão do dono do produto, 2026-10-01): o fechamento grava o tabuleiro com
tudo o que aconteceu no turno, na mesma transação do turno, e um reinício no meio do turno volta
ao último fechamento — ver
[`match-combat-ws.md`](match-combat-ws.md#reinício-recarga-queda). Fora da troca, dois caminhos escrevem, os
dois serializados por `persistMu`: no fechamento de turno, `Room.persistClosedTurn` (o
tabuleiro e o fog vão na transação do `PersistTurnClose`, com o turno); fora dele,
`Room.persistBoard(reason)`. Uma falha é logada e engolida — a jogada em memória continua
valendo, só a gravação que se perde (mesma política de `persistClosedTurn`).

**Exploração por jogador.** Com a sessão ativa, a sala grava em `player_memories`
as [paredes já vistas](maps.md#map_full_state) por partida, mapa e jogador.
Uma segunda referência, `secret_door`, registra que o jogador viu aquela
passagem aberta. A posição lembrada da parede sozinha não basta.
Remover a peça do mapa mantém a descoberta. Em `match_boards`, a marca
`revealed` da parede continua reservada à revelação para todos. Se a consulta não
encontrar uma linha ou trouxer uma lista vazia, o jogador começa com o que vê
agora. Se a consulta falhar, o [início aguarda nova tentativa](game-lobby.md#start_match).

Ao reabrir uma partida em andamento, se só essa consulta falhar, a sala mantém
o tabuleiro e começa a registrar as descobertas atuais. Cada nova conexão
tenta recuperar as paredes vistas antes da reabertura. Até lá, ao salvar
entre turnos, fechar o turno ou trocar de mapa, a sala acrescenta as
descobertas à memória do jogador naquele mapa. Com a leitura completa,
o salvamento volta a substituir o conjunto.

**Reinício:** ver a tabela em [`match-combat-ws.md`](match-combat-ws.md#reinício-recarga-queda).

## WebSocket: `piece_moved` / `piece_removed` (client → server)

**Direction:** Client → Server, relayed per-recipient (fog-gated once a match has a session —
see [`match-combat-ws.md`](match-combat-ws.md#piece_moved-servidor); no fog in the lobby).
**When:** During the LOBBY phase only, as of B14 (spec §4.3, "Quem move o quê"). This pair used
to be named `lobby_piece_moved` here — the actual wire type has been `piece_moved` for a while;
this section was stale.

**Quem pode enviar o quê, e a validação do servidor:**

| Fase | Quem | `piece_moved` | `piece_removed` |
|---|---|---|---|
| lobby | mestre | qualquer peça | qualquer peça |
| lobby | jogador | só peça **já existente** do **próprio** personagem — não cria uma peça nova mandando um `pieceId` desconhecido, e não pode trocar o `characterId` de uma peça sua para outro | recusado sempre — remover é só do mestre |
| partida (sessão viva) | mestre | recusado — mover/pôr/tirar peça passa a ser `enqueue_master_action` (`move`/`remove`) | recusado, mesmo motivo |
| partida (sessão viva) | jogador | recusado — jogador só move peça agindo (`enqueue_action`) | recusado, mesmo motivo |

A posse do jogador no lobby é lida da ficha (`GetCharacterSheetRelationshipUUIDs`, via
`RoomDeps.SheetOwnership`), não de `charToPlayer` — esse mapa só existe com sessão viva. A
leitura é I/O e roda fora do lock da sala.

**Send payload:**
```json
{
  "type": "piece_moved",
  "payload": {
    "pieceId": "uuid-string",
    "characterId": "uuid-string",
    "slot": {
      "kind": "square",
      "col": 3,
      "row": 5
    },
    "z": 1.5
  }
}
```

Hex slot:
```json
{
  "slot": { "kind": "hex", "q": 2, "r": -1 }
}
```

```json
{ "type": "piece_removed", "payload": { "pieceId": "uuid-string" } }
```

A conta de origem não recebe de volta `piece_moved` nem `piece_removed`.
Só a conexão que enviou o comando já desenhou o resultado. Se o jogador
trocar de conexão durante a consulta de posse, por exemplo, o primeiro
mapa pode mostrar a peça na coluna 2. Quando o servidor aplicar o arrasto
para a coluna 3, enviará à nova conexão outro [mapa](maps.md#map_full_state)
com a posição atual. Se a nova conexão já tiver movido a peça para a
coluna 4 antes do envio, esse segundo mapa mostra a coluna 4. O mesmo
vale para o mestre ao mover ou remover uma peça durante a troca de
conexão. Cada mapa preserva os filtros de quem o recebe.

Quando o mestre reconecta e a recarga do tabuleiro dá certo, a sala
reenvia o mapa aos jogadores que já estavam no lobby. Se a sala capturou
a peça na coluna 2 e o próprio jogador a moveu para a 3 antes do envio,
o mapa dele mostra a coluna 3. O jogador continua sem eco de `piece_moved`.

Se o mestre pedir a remoção de uma peça ausente, os demais participantes
ainda recebem o aviso. A sala dispensa a atualização do mapa do mestre,
pois o tabuleiro ficou igual.

**Relayed to other clients** (same shape, `senderId` is the mover's own UUID — see
[`match-combat-ws.md`](match-combat-ws.md#piece_moved-servidor) for the full per-recipient
table, which is shared with the combat engine's own server-authored moves):
```json
{
  "type": "piece_moved",
  "senderId": "user-uuid",
  "payload": {
    "pieceId": "...",
    "characterId": "...",
    "slot": { "kind": "square", "col": 3, "row": 5 },
    "z": 1.5
  }
}
```

**Notes:**
- `z` (elevation in metres, 0 = ground) is opaque passthrough, same as `slot`: the server
  never computes or defaults it, so the client must send it here if it wants the piece's
  elevation preserved.
- Refused with `error` `forbidden`. During a match, the message is one of
  `"during a match the master moves pieces with enqueue_master_action"` (master) or
  `"Os jogadores movem pelas ações do personagem."` (player) — see the catalogue in
  [`match-combat-ws.md`](match-combat-ws.md#7-catálogo-de-erros). In the lobby, a player's
  disallowed move/removal is also `forbidden`, with a message describing the specific reason
  (piece not owned, piece does not exist yet, or trying to remove at all).
- Server-side piece ownership validation shipped in B14 (Task 4). The client SHOULD still
  restrict drag to allowed pieces for a responsive UI, but the server is now the actual
  authority — this replaces the earlier "no server-side validation, Phase 7+" note.
