# Maps API

## POST /campaigns/{campaign_id}/maps — Criar mapa

**Auth:** JWT (master da campanha)

### Request

```json
{
  "name": "Floresta do Norte",
  "description": "Área densa ao norte da cidade, cheia de armadilhas",
  "grid": { "kind": "square", "cols": 25, "rows": 25, "cellSize": 64, "skewRatio": 1.0, "rotation": 0, "color": "#ffffff", "opacity": 0.5, "lineStyle": "solid" },
  "bg": null,
  "pieces": []
}
```

| Campo | Regra |
|---|---|
| `name` | obrigatório, mín. 3 caracteres (code points; emoji simples conta 1), **não aceita emoji** |
| `description` | opcional |
| `grid` | opcional; usa grid padrão 25×25 64px se omitido |
| `bg` | opcional |
| `pieces` | opcional; lista de peças iniciais (geralmente `[]` na criação) |

### Respostas

| Status | Situação |
|---|---|
| 201 | Mapa criado, retorna `{ "map": MapResponse }` |
| 400 | Body malformado |
| 401 | Sem JWT |
| 403 | Usuário não é o master da campanha |
| 404 | Campanha não encontrada |
| 422 | `name` com menos de 3 caracteres ou com emoji (`O nome do mapa não pode ter emoji.`), `cellSize ≤ 0`, `cols/rows ≤ 0`, `skewRatio ∉ [0,1]` |
| 500 | Erro interno |

---

## GET /campaigns/{campaign_id}/maps — Listar mapas da campanha

**Auth:** JWT (master da campanha)

### Response 200

```json
{
  "maps": [
    {
      "id": "uuid",
      "campaignId": "uuid",
      "name": "Floresta do Norte",
      "description": "Área densa ao norte da cidade, cheia de armadilhas",
      "grid": {
        "kind": "square",
        "cols": 25,
        "rows": 25,
        "cellSize": 64,
        "skewRatio": 1.0,
        "rotation": 0,
        "color": "#ffffff",
        "opacity": 0.5,
        "lineStyle": "solid"
      },
      "bg": null,
      "pieces": [],
      "walls": [],
      "decorations": [],
      "items": [],
      "createdAt": "2026-05-31T00:00:00Z",
      "updatedAt": "2026-05-31T00:00:00Z"
    }
  ]
}
```

### Erros

| Status | Situação |
|---|---|
| 200 | Lista (pode ser vazia) |
| 401 | Sem JWT |
| 403 | Usuário não é o master da campanha |
| 404 | Campanha não encontrada |
| 500 | Erro interno |

---

## GET /maps/{id} — Obter mapa

**Auth:** JWT do mestre da campanha ou de jogador com inscrição aceita em uma partida que tenha este mapa anexado ou ativo. A visita anterior sem vínculo inicial não dá acesso ao nome pelo cadastro.

### Resposta 200 do jogador

```json
{ "map": { "name": "Floresta do Norte" } }
```

O jogador recebe só o nome. O lobby e a mesa usam o tabuleiro enviado pelo servidor de jogo por `map_full_state` no WebSocket, inclusive para a grade e o fundo.

### Resposta 200 do mestre

```json
{
  "map": {
    "id": "uuid",
    "campaignId": "uuid",
    "name": "Floresta do Norte",
    "description": "Área densa ao norte da cidade, cheia de armadilhas",
    "grid": {
      "kind": "square",
      "cols": 25,
      "rows": 25,
      "cellSize": 64,
      "skewRatio": 1.0,
      "rotation": 0,
      "color": "#ffffff",
      "opacity": 0.5,
      "lineStyle": "solid"
    },
    "bg": null,
    "pieces": [],
    "walls": [],
    "decorations": [],
    "items": [],
    "createdAt": "2026-05-31T00:00:00Z",
    "updatedAt": "2026-05-31T00:00:00Z"
  }
}
```

### Erros

| Status | Situação |
|---|---|
| 401 | Sem JWT |
| 404 | Mapa inexistente ou sem acesso (`Mapa não encontrado.`). Inscrição pendente, recusada ou aceita apenas em partida sem esse mapa não dá acesso. |
| 500 | Erro interno |

---

## PUT /maps/{id} — Atualizar mapa

**Auth:** JWT (master da campanha)

### Request

```json
{
  "name": "Floresta do Norte — Revisado",
  "description": "Nova descrição do mapa",
  "grid": { "kind": "square", "cols": 25, "rows": 25, "cellSize": 64, "skewRatio": 1.0, "rotation": 0, "color": "#ffffff", "opacity": 0.5, "lineStyle": "solid" },
  "bg": null,
  "pieces": [
    { "id": "uuid", "characterId": "uuid", "coord": { "slot": { "kind": "square", "col": 3, "row": 5 }, "z": 0 }, "visible": true }
  ],
  "walls": [
    {
      "id": "uuid",
      "p1": [0, 0],
      "p2": [64, 0],
      "wallType": "wall",
      "material": "stone",
      "move": true,
      "sense": "full",
      "direction": "both",
      "open": false,
      "locked": false,
      "hp": 100,
      "maxHp": 100,
      "resistance": 5,
      "destroyed": false,
      "revealed": false
    }
  ]
}
```

| Campo | Regra (se enviado) |
|---|---|
| `name` | obrigatório, mín. 3 caracteres (code points; emoji simples conta 1), **não aceita emoji** |
| `description` | opcional |
| `grid` | opcional; mantém grid existente se omitido |
| `bg` | opcional; omitir mantém existente, `null` remove o fundo, objeto troca |
| `pieces` | opcional; omitir mantém existente; `[]` remove todas as peças |
| `walls` | opcional; omitir mantém existente; `[]` remove todas as paredes |

### Respostas

| Status | Situação |
|---|---|
| 204 | Mapa atualizado |
| 400 | Body malformado |
| 401 | Sem JWT |
| 403 | Usuário não é o master da campanha |
| 404 | Mapa não encontrado |
| 422 | `name` com menos de 3 caracteres ou com emoji (`O nome do mapa não pode ter emoji.`), `cellSize ≤ 0`, `cols/rows ≤ 0`, `skewRatio ∉ [0,1]`; em `walls`: `p1 = p2`, `wallType` inválido, `hp < 0`, ou ponta fora do contorno LOCAL da grade (`Uma parede está fora da grade do mapa.`; ver nota abaixo) |
| 500 | Erro interno |

> **Limites das paredes.** O contorno é o `GridLocalBounds` da grade, em coordenadas LOCAL (pré-transform). Na grade quadrada vai de 0 a `cols·cellSize` × `rows·cellSize`; num hex as células são centradas nos pontos da grade, então o contorno **começa antes de 0** (a partir de `-hexW/2` em x) — uma parede na borda esquerda de um hex tem x negativo e é válida. A checagem tem tolerância de `1e-6` (`wallBoundsTolerance`) para absorver ruído de ponto flutuante do cálculo feito no front. **Bug conhecido do handler (não é contrato):** hoje `update_map.go` mapeia todo erro que não seja 403/404 para 422, inclusive falha do repositório; esta deveria ser 500, como na tabela acima. Não dependa do 422 para erros de infraestrutura.

---

## DELETE /maps/{id} — Deletar mapa

**Auth:** JWT (master da campanha)

### Request

Sem body.

### Respostas

| Status | Situação |
|---|---|
| 204 | Mapa deletado |
| 401 | Sem JWT |
| 403 | Usuário não é o master da campanha |
| 404 | Mapa não encontrado |
| 409 | Mapa anexado a uma partida ou usado como base de um tabuleiro (`Não é possível excluir um mapa usado em uma partida.`) |
| 500 | Erro interno |

Um mapa anexado a uma partida, ou base do tabuleiro de uma, **não pode ser apagado**: o banco
recusa (`ON DELETE RESTRICT` em `match_maps.map_uuid` e `match_boards.map_uuid`). Desanexar (`DELETE /matches/{match_uuid}/map`) solta
`match_maps`, mas **não apaga** a linha de `match_boards` (ver
[match-maps.md](match-maps.md#o-tabuleiro-da-partida)): um mapa que já virou tabuleiro de uma
partida continua preso a ela.

---

## MapResponse — Formato do objeto mapa

```json
{
  "id": "uuid",
  "campaignId": "uuid",
  "name": "Floresta do Norte",
  "description": "Área densa ao norte da cidade, cheia de armadilhas",
  "grid": {
    "kind": "square",
    "cols": 25,
    "rows": 25,
    "cellSize": 64,
    "skewRatio": 1.0,
    "rotation": 0,
    "color": "#ffffff",
    "opacity": 0.5,
    "lineStyle": "solid"
  },
  "bg": null,
  "pieces": [],
  "walls": [
    {
      "id": "uuid",
      "p1": [0, 0],
      "p2": [64, 0],
      "wallType": "wall",
      "material": "stone",
      "move": true,
      "sense": "full",
      "direction": "both",
      "open": false,
      "locked": false,
      "hp": 100,
      "maxHp": 100,
      "resistance": 5,
      "destroyed": false,
      "revealed": false
    }
  ],
  "decorations": [],
  "items": [],
  "createdAt": "2026-05-31T00:00:00Z",
  "updatedAt": "2026-05-31T00:00:00Z"
}
```

### Notas gerais

- `POST /campaigns/:id/maps` (criação) aceita `name`, `description`, `grid`, `bg` e `pieces`. `walls`, `decorations` e `items` ficam `[]` na criação.
- `PUT /maps/:id` aceita adicionalmente `walls` como lista de `WallSegment`. `decorations` e `items` ainda não são suportados no request (gerenciados por fases futuras).
- Campos JSONB (`pieces`, `walls`, `decorations`, `items`) têm default `[]`; `bg` tem default `null`.
- Todos os endpoints requerem JWT Bearer token no header `Authorization`.

---

## WallSegment — Formato do segmento de parede

```json
{
  "id": "uuid-string",
  "p1": [0.0, 0.0],
  "p2": [64.0, 0.0],
  "wallType": "wall | door | window | secret_door | terrain",
  "material": "stone | wood | iron | magical",
  "doorSubtype": "basic | double | portcullis | drawbridge",
  "windowSubtype": "basic | barred | shuttered",
  "move": true,
  "sense": "full | sight | none",
  "direction": "both | left | right",
  "open": false,
  "locked": false,
  "hp": 100,
  "maxHp": 100,
  "resistance": 5,
  "destroyed": false,
  "revealed": false
}
```

| Campo | Tipo | Descrição |
|---|---|---|
| `id` | string (UUID) | Identificador único do segmento, gerado pelo frontend via `crypto.randomUUID()` |
| `p1`, `p2` | `[number, number]` | Endpoints em coordenadas LOCAIS da grade (pré-transform); `p1 ≠ p2` |
| `wallType` | enum | Comportamento funcional |
| `material` | enum | Propriedades físicas (HP, resistência, cor) |
| `doorSubtype` | enum? | Subtipo de `door` ou `secret_door`. Ausente na porta mascarada. |
| `windowSubtype` | enum? | Presente apenas quando `wallType = "window"` |
| `move` | bool | Bloqueia movimento físico |
| `sense` | enum | O que bloqueia em termos de percepção |
| `direction` | enum | Direção de bloqueio (both = nos dois sentidos) |
| `open` | bool | Porta, porta secreta ou janela aberta. |
| `locked` | bool | Porta trancada |
| `hp` | int | Pontos de vida atuais (≥ 0) |
| `maxHp` | int | Pontos de vida máximos |
| `resistance` | int | Dano absorvido por ataque |
| `destroyed` | bool | Segmento destruído (visual alterado) |
| `revealed` | bool | No tabuleiro e para o mestre, indica revelação pública. No mapa de cada jogador, indica que ele conhece a porta por revelação ou descoberta. |

### Espaço LOCAL da grade

`p1`/`p2`, `visiblePolygons` e toda a geometria de jogo vivem no espaço LOCAL da grade: o da grade antes de rotação, achatamento e origem. `rotation`/`skewRatio` nunca entram nele; o cliente os aplica só para desenhar.

- **Quadrada:** a célula `(col, row)` ocupa `[col·cellSize, (col+1)·cellSize] × [row·cellSize, (row+1)·cellSize]`; o centro fica em `+cellSize/2` nos dois eixos.
- **Hex:** pointy-top, e `cellSize` é o circunraio (centro → vértice). Os slots são axiais `(q, r)`; o centro é `(cellSize·√3·(q + r/2), 1.5·cellSize·r)`. `cols`/`rows` contam células em offset odd-r, então `col = q + floor(r/2)`.
- **Contorno (`GridLocalBounds`):** quadrada, `[0, cols·cellSize] × [0, rows·cellSize]`. Hex, com `hexW = cellSize·√3`: x vai de `−hexW/2` a `(cols−1)·hexW + hexW/2`, mais `hexW/2` se `rows ≥ 2` (as linhas ímpares deslocam `hexW/2` à direita); y vai de `−cellSize` a `(rows−1)·1.5·cellSize + cellSize`.

A definição executável é o par de goldens `internal/domain/map/service/testdata/grid_geometry_golden.json` (back) e `src/features/tactical-map/utils/__tests__/fixtures/gridGeometryGolden.json` (front), idênticos byte a byte: mude os dois juntos.

### Defaults por tipo (aplicados pelo frontend ao criar o segmento)

Fonte: `newWallAttrs` (front, `src/features/tactical-map/utils/walls.ts`). Todo tipo nasce com
`move: true`, `sense: "full"`, `open: false`, `locked: false`, `destroyed: false`; `direction` é
`"left"` para `terrain` e `"both"` para os outros. O material é o escolhido no editor (começa em
`stone`), e dá `hp`/`maxHp`/`resistance`: `stone` 100/5, `wood` 40/2, `iron` 500/15, `magical`
80/0. O editor não tem controle de `sense`: janela fechada e terreno bloqueiam a visão (o terreno
só de um lado).

`sense: "sight"` e `"full"` bloqueiam a visão do mesmo jeito; a diferença (o som passa em
`sight`) fica reservada para percepção sonora futura. Não bloqueiam a visão: `sense: "none"`,
`open: true` ou `destroyed: true` (`ToLOSWalls`).

### Notas gerais de validação (backend)

- `PUT /maps/:id` aceita `walls` como campo opcional. `null` ou ausente = mantém as paredes existentes. `[]` = remove todas.
- Validações: `p1 ≠ p2`; `wallType` deve ser um dos 5 valores válidos; `hp ≥ 0`.
- O backend não calcula defaults — o frontend envia o objeto completo.

---

## Fog of War / Visibilidade (Fase 10-D)

### `GET /maps/:id` — Filtragem por papel

O mestre recebe o mapa completo, e o jogador com inscrição aceita em uma partida que usa o mapa recebe só o nome. Para os demais, a resposta é 404.

A máscara de porta secreta não revelada e a filtragem por LOS/visibilidade não acontecem
mais na camada REST — são responsabilidade exclusiva do WebSocket, entregues via
`map_full_state` (ver abaixo).

---

### Campo `fog_mode` no mapa

O `TacticalMap` possui o campo `fog_mode`, persistido no banco, que controla o comportamento de exploração durante a partida:

| Valor | Comportamento |
|---|---|
| `"explored"` | Paredes já vistas continuam visíveis (mesmo fora do LOS atual), gravadas na memória do jogador por id de parede. **Default** quando o campo está vazio no banco. |
| `"live"` | Só aparecem paredes na visão atual. A descoberta de uma porta continua valendo quando a parede reaparece. |

O WS informa o modo usado em `map_full_state.fogMode`. A sala ainda usa
`explored` em partida e `live` no lobby, sem ler a configuração do mapa.
O REST `GET /maps/:id` não expõe o campo.

---

### Eventos WebSocket — Fog of War (servidor → cliente)

Todos os payloads usam camelCase. Esses eventos são enviados durante uma partida em andamento (após `start_match`).

---

#### `map_full_state`

Enviado a cada cliente que se conecta sempre que a sala tem tabuleiro — mesmo um tabuleiro sem peça nem parede, só com grade e fundo — ou quando o tabuleiro do lobby acaba de ser limpo (mapa desanexado); re-enviado após operações que alteram o estado do tabuleiro. Cada cliente recebe uma versão filtrada por papel.

**Payload (jogador não-master):**

```json
{
  "pieces": [
    {
      "pieceId": "uuid-string",
      "slot": { "kind": "square", "col": 3, "row": 5 },
      "characterId": "uuid-string",
      "visible": true
    }
  ],
  "walls": [ /* WallSegment[] filtrados e mascarados por LOS + masking de secret_door */ ],
  "visiblePolygons": [
    [ { "x": 0.0, "y": 0.0 }, { "x": 64.0, "y": 0.0 }, { "x": 64.0, "y": 64.0 } ]
  ],
  "fogMode": "explored",
  "grid": { "kind": "square", "cols": 20, "rows": 20, "cellSize": 64, "skewRatio": 1, "rotation": 0, "color": "#000000", "opacity": 0.5, "lineStyle": "solid" },
  "bg": { "url": "https://...", "x": 0, "y": 0, "width": 1280, "height": 1280, "rotation": 0, "opacity": 1 }
}
```

**Payload (master):**

```json
{
  "pieces": [ /* todas as peças, sem filtro */ ],
  "walls": [ /* todas as paredes, sem máscara */ ],
  "fogMode": "explored",
  "grid": { "kind": "square", "cols": 20, "rows": 20, "cellSize": 64, "skewRatio": 1, "rotation": 0, "color": "#000000", "opacity": 0.5, "lineStyle": "solid" },
  "bg": { "url": "https://...", "x": 0, "y": 0, "width": 1280, "height": 1280, "rotation": 0, "opacity": 1 }
}
```

| Campo | Descrição |
|---|---|
| `grid` | A grade do **tabuleiro da partida** (mesmo formato de `grid` no REST). A mesa desenha com esta, não com a do mapa da campanha. Ausente só quando a sala não tem tabuleiro. |
| `bg` | O fundo do **tabuleiro da partida** (mesmo formato de `bg` no REST: `url, x, y, width, height, rotation, opacity`); `null` quando o tabuleiro não tem fundo. Ausente junto com `grid`, quando a sala não tem tabuleiro. A mesa desenha com este, não com o do mapa da campanha. |

Vale para mestre e jogador, na mesa e no lobby: os dois desenham a grade e o fundo daqui, nunca os do mapa da campanha.

> O master não recebe `visiblePolygons` — campo omitido.

| Campo | Tipo | Descrição |
|---|---|---|
| `pieces` | `PieceMovedPayload[]` | Peças visíveis pelo receptor. Para o master, todas. Para jogador, apenas as em LOS ou próprias com `visible=true`. Peças nunca entram na memória do jogador — personagens se movem livremente, então a última posição vista informaria mal. Cada peça inclui `z` (elevação em metros, 0 = chão, omitido quando 0). |
| `walls` | `WallSegment[]` | Na partida, paredes na visão do jogador e, em `explored`, as que já viu. A memória identifica cada parede pelo id. No lobby o jogador recebe todas as paredes. As portas secretas ainda desconhecidas aparecem como `"wall"`. |
| `visiblePolygons` | `[{x,y}][]` | Polígonos de visibilidade atuais do jogador em coordenadas LOCAIS da grade (pré-transform, o mesmo espaço de `p1`/`p2` das paredes); o cliente aplica o transform da grade (rotação, achatamento, origem) a cada vértice para desenhar. Omitido para o master e no lobby (sem partida ativa). O cliente usa este polígono como máscara de stencil: nítido dentro dele, esmaecido fora — não há dado de memória separado no payload. |
| `fogMode` | `string` | `"live"` ou `"explored"`. Sempre presente. No lobby (sem sessão ativa), o valor enviado é `"live"` como placeholder. |

Em partida, uma peça com [ficha fora do elenco](match-npcs.md#enquanto-a-sala-não-confirmou-os-status)
fica só no mapa do mestre até a sala confirmar os status. O filtro também vale
na reconexão e em cada reenvio do mapa.

Ao reabrir uma partida, se faltar a [memória da exploração](game-lobby.md#paredes-que-o-jogador-recebe-em-map_full_state),
`walls` inclui por enquanto as descobertas desde a reabertura. Quando a
leitura se recuperar, outro `map_full_state` inclui também as paredes lembradas.
As peças e os polígonos continuam refletindo a posição atual.

Na [entrada ou reconexão](game-lobby.md), o primeiro mapa conserva as peças,
a visão e as paredes conhecidas no instante da captura. Por exemplo, se
o mestre mover uma peça da coluna 2 para a 3 durante o envio e as duas
posições estiverem à vista, o jogador recebe o mapa com a peça na coluna 2
e depois [`piece_moved`](match-combat-ws.md#piece_moved-servidor) com a coluna 3.
O jogador dono da peça também recebe o mapa da nova posição quando a sala
recalcula a visão dele.

Abrir ou fechar uma porta e derrubar uma parede podem mudar o que o jogador
enxerga. Quem ganha ou perde a visão de uma peça ou parede recebe outro mapa depois de
[`visibility_updated`](#visibility_updated). Substitua as listas de peças e paredes.
Ao fechar a porta, por exemplo, o NPC do outro lado desaparece. No modo
`explored`, a parede que o jogador já viu atrás dele continua na lista.
O mapa preserva o filtro de [Escondido](match-status-effects.md#hidden-escondido).

##### Máscara de porta secreta não revelada

Na partida, o jogador descobre uma porta secreta em pé quando uma peça
dele vê qualquer trecho dela aberta. Vale para a abertura por um NPC,
por outro PJ ou pela mão direta do mestre. Se chegar depois, o jogador
a descobre se ainda estiver aberta. Ver a parede fechada ou lembrar a
parede fora da visão não identifica a passagem. No lobby não há descoberta.

A descoberta pertence ao jogador naquela partida e naquele mapa. A sala
considera a visão das peças mesmo se ele estiver desconectado. Fechar a porta
mantém a descoberta. Na cópia do jogador,
`wallType: "secret_door"` e `revealed: true` passam a acompanhar o estado
real da porta. O tabuleiro do mestre conserva a marca pública anterior.
Só a [revelação do mestre](#wall_revealed) gera `wall_revealed` para todos.

Para quem ainda não conhece a porta, o servidor envia os campos de uma
parede comum.

| Campo | Valor mascarado |
|---|---|
| `wallType` | `"wall"` (em vez de `"secret_door"`) |
| `doorSubtype` | ausente (`null` / omitido) |
| `windowSubtype` | ausente (`null` / omitido) |
| `open` | `false` |
| `locked` | `false` |
| `revealed` | `false` |
| `id`, `p1`, `p2`, `material`, `hp`, `maxHp`, `resistance`, `move`, `sense`, `direction`, `destroyed` | preservados sem alteração |

O servidor de jogo aplica a máscara em `FilterMapState`. O [histórico
REST](match-history.md) usa os leitores gravados na resolução de cada turno.

---

#### `visibility_updated`

Quando uma parede muda, a sala recalcula a visão de todos os participantes,
inclusive de quem está desconectado. Um [teste público](match-skill-tests.md#7-quem-vê-o-teste-e-a-marca-público)
pedido em seguida já usa essa visão para definir seus leitores.

Cada jogador conectado recebe os polígonos depois dos avisos de parede que
lhe couberem (`wall_state_changed`, `wall_hp_changed` ou `wall_revealed`).
A sala envia um único `visibility_updated` com os polígonos finais do lote.
Isso vale tanto para a mão direta do mestre quanto para as interações
aplicadas na abertura do turno.

Quem passou a ver um conjunto diferente de peças ou paredes entre o início
e o fim do lote recebe em seguida um [mapa filtrado](#map_full_state), antes
das atualizações de barras e status. Quem descobriu uma porta ou explorou
uma parede nova também recebe o mapa, mesmo que a visão volte à inicial.
Trancar ou revelar uma porta sem mudar a visão mantém o envio dos polígonos
e dispensa o reenvio do mapa.

O mestre não recebe `visibility_updated`. Quando uma peça de jogador se move,
o dono recebe os polígonos no `map_full_state`.

```json
{
  "visiblePolygons": [
    [ { "x": 0.0, "y": 0.0 }, { "x": 128.0, "y": 0.0 } ]
  ]
}
```

| Campo | Tipo | Descrição |
|---|---|---|
| `visiblePolygons` | `[{x,y}][]` | Novo conjunto completo de polígonos de visibilidade do jogador, em coordenadas LOCAIS da grade (pré-transform, o mesmo espaço de `p1`/`p2` das paredes); o cliente aplica o transform da grade para desenhar. |

---

#### `wall_revealed`

Broadcast para **todos os clientes** quando o master revela uma porta secreta. Após este evento, todos os clientes devem substituir a entrada correspondente em seu estado local pelo `WallSegment` completo e real recebido.

```json
{
  "wall": {
    "id": "uuid-string",
    "p1": [0.0, 0.0],
    "p2": [64.0, 0.0],
    "wallType": "secret_door",
    "material": "wood",
    "doorSubtype": "basic",
    "move": true,
    "sense": "full",
    "direction": "both",
    "open": false,
    "locked": false,
    "hp": 80,
    "maxHp": 80,
    "resistance": 3,
    "destroyed": false,
    "revealed": true
  }
}
```

| Campo | Tipo | Descrição |
|---|---|---|
| `wall` | `WallSegment` | O `WallSegment` completo e real da porta secreta, agora com `revealed=true`. |

> O master aciona a revelação via `enqueue_master_action` com `interact.kind = "reveal"` e `targetIds` contendo o(s) ID(s) da(s) parede(s).

---

### Ponto de vista do mestre

O tabuleiro do mestre não tem fog. Com este par de mensagens o mestre passa a ver o tabuleiro
**pelos olhos de uma peça**: o que ela enxerga agora, de onde está. É a visão da peça, não a
tela de um jogador — sem memória de paredes exploradas e sem a regra de "peça própria por
jogador". Calculado sob demanda (`MatchSession.VisibilityFrom` + `FilterPerspective`), nunca
guardado em cache: o mestre continua sem LOS próprio.

**Auth:** só o mestre. **Requer partida em andamento** (sessão viva).

#### `watch_piece_view` (cliente → servidor)

```json
{ "type": "watch_piece_view", "payload": { "pieceId": "piece-uuid" } }
```

| Campo | Tipo | Descrição |
|---|---|---|
| `pieceId` | `string` | Peça pela qual o mestre quer ver. `""` encerra a observação (sem resposta). |

Com `pieceId` não vazio e válido, o servidor responde na hora com um `piece_view`.

Erros (mensagem `error`, `payload.code`):

| `code` | Quando |
|---|---|
| `forbidden` | Quem enviou não é o mestre (`ErrNotMaster`). A observação do mestre não muda. |
| `invalid_payload` | JSON do payload inválido. |

Casos **silenciosos** (nenhuma resposta — nem `error`, nem `piece_view`; a observação é limpa,
então nenhum `piece_view` segue os próximos movimentos):

| Caso | Por quê |
|---|---|
| Não há partida em andamento (lobby). | Depois de um restart do servidor, o `watch_piece_view` que o front manda ao abrir o socket chega antes de o tabuleiro carregar. O front reenvia o watch a cada `match_full_state`, então um erro aqui não ajudaria em nada — só acenderia o banner de erro do mestre. |
| A peça não está no tabuleiro. | Mesmo motivo. |

**Duração:** a observação vive enquanto durar a conexão do mestre. Um socket novo do mestre
nasce sem observação — o front reenvia `watch_piece_view` ao reconectar, se ainda quiser.
Se a peça observada sai do tabuleiro, a observação acaba em silêncio (nenhum `piece_view`
nem erro depois disso).

#### `piece_view` (servidor → mestre)

```json
{
  "pieceId": "piece-uuid",
  "visiblePolygons": [
    [ { "x": 0.0, "y": 0.0 }, { "x": 192.0, "y": 0.0 }, { "x": 192.0, "y": 192.0 } ]
  ],
  "wallIds": ["wall-uuid-1", "wall-uuid-2"],
  "pieceIds": ["piece-uuid", "other-piece-uuid"]
}
```

| Campo | Tipo | Descrição |
|---|---|---|
| `pieceId` | `string` | A peça observada. |
| `visiblePolygons` | `[{x,y}][]` | Sempre **um** polígono: o campo de visão da peça, em coordenadas LOCAIS da grade (mesmo espaço e formato de `visibility_updated`). |
| `wallIds` | `string[]` | IDs das paredes à vista da peça agora, pelo mesmo teste do `map_full_state` do jogador (`IsWallInSight` — qualquer trecho da parede). Só IDs: o front já tem as paredes. Uma porta secreta **não revelada** à vista entra pelo ID; quem a mascara é o front, pela mesma tabela de [máscara de porta secreta](#máscara-de-porta-secreta-não-revelada). Nunca `null` (`[]` quando vazio). Ordenado. |
| `pieceIds` | `string[]` | IDs das peças à vista. Peças com `visible: false` ficam de fora, **exceto a própria peça observada**, que sempre entra. Nunca `null`. Ordenado. |

**Quando o servidor reenvia** (sempre pela fila direta do mestre). A ordem em relação à
notícia que mudou a visão depende da fila dessa notícia:

- depois de `piece_moved`, `piece_removed` e `map_full_state`, o `piece_view` chega
  **garantidamente depois** — mesma fila direta, mesma goroutine;
- `wall_revealed` e `wall_state_changed` entram na fila direta antes do
  `piece_view` gerado pelo recálculo da visão. A interação do turno ocorre na abertura.

Momentos do reenvio:

- na resposta ao `watch_piece_view`;
- depois de cada `piece_moved`/`piece_removed` (qualquer peça — inclusive NPC, movimento do
  turno, fuga, arrasto do mestre);
- depois de `visibility_updated`, ao fim do lote de interações, da derrubada de
  uma parede ou da revelação de uma porta secreta.
- depois de cada `map_full_state` que reenvia o tabuleiro inteiro (início da partida,
  recarga do tabuleiro).

Pode chegar repetido sem mudança — o front substitui o anterior.

> `piece_view` é outra mensagem: `visibility_updated` continua nunca indo ao master.

---

### Comportamento de eventos existentes com fog of war

#### `wall_hp_changed`

Enviado apenas aos clientes que conseguem **ver** a parede afetada — qualquer trecho dela, pelo mesmo teste que a põe na tela do jogador no `map_full_state` (`IsWallInSight`; ver [game-lobby.md](game-lobby.md#paredes-que-o-jogador-recebe-em-map_full_state)). Antes testava só o ponto médio, que fica **sobre** a borda do polígono de visão de quem está de frente para a parede, e o jogador encarando a parede não recebia a notícia. O master sempre recebe. Sai no **fechamento** do turno que atacou a parede (o golpe cai com o dano nos personagens) e quando o mestre derruba a parede pela mão dele (`interact.kind = "destroy"`). O payload não carrega `wallType`, portanto nunca vaza a identidade de uma porta secreta não revelada para jogadores.

#### `wall_state_changed`

Numa `secret_door` sem revelação pública, recebem o aviso o mestre, os
jogadores que já a descobriram e quem a vê abrir. No lobby, só o mestre.
Uma passagem comum ou revelada pelo mestre continua a avisar todos.

Entre interações do mesmo lote, a sala atualiza a visão. Por exemplo, o
mestre abre uma porta secreta e fecha a porta comum que permitia vê-la.
O jogador que a viu abrir conserva a descoberta. Na ordem inversa, ele só
vê a porta comum fechar. Se a mão do mestre abre e fecha a própria porta
secreta no mesmo lote, quem a viu recebe os dois avisos. Depois chegam os
polígonos finais e o mapa com a porta já conhecida e fechada.

**Vazamento conhecido (adiado):** um jogador que já conhece uma porta fica
sabendo que ela abriu ou fechou mesmo sem estar vendo. A memória guarda só a *existência* da
parede, não o *estado* visto; guardar o estado é evolução futura (o valor de `Seen` em
`PlayerMemory` passaria a carregar o retrato). Por que foi adiado:
`docs/superpowers/specs/2026-08-05-tactical-map-wall-memory-design.md` §6.

---

### Fluxo de reveal de porta secreta

1. Master envia `enqueue_master_action` com `interact.kind = "reveal"` e `targetIds: ["<wall-uuid>"]`.
2. O servidor marca a parede como `revealed = true` na sessão e na sala.
   Revelar a porta retira sua máscara e preserva a geometria. Se a recuperação
   da exploração enviar um `map_full_state` nesse intervalo, o jogador mantém
   os polígonos de visão e as peças que já enxergava.
3. Servidor emite `wall_revealed` (broadcast a todos) com o `WallSegment` completo e real.
4. Servidor recalcula o LOS de cada jogador e emite `visibility_updated` por jogador.
