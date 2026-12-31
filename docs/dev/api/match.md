# Match API

Para preparar a entrada na mesa, consulte [POST /matches/{uuid}/session](match-session.md).

## POST /matches — Criar partida

**Auth:** JWT (master da campanha)

### Request

```json
{
  "campaignUuid": "uuid-v4",
  "title": "Greed Island - Session 1",
  "briefInitialDescription": "Os heróis chegam à ilha (máx 255 caracteres)",
  "description": "Descrição completa apenas para o mestre",
  "isPublic": true,
  "gameScheduledAt": "2026-06-15T19:30:00Z",
  "storyStartAt": "2026-06-15",
  "storyStartTime": "08:30"
}
```

| Campo | Regra |
|---|---|
| `title` | obrigatório, 5–32 caracteres (não bytes) |
| `briefInitialDescription` | ≤ 255 caracteres (não bytes) |
| `gameScheduledAt` | instante real em RFC 3339 (o front envia em UTC, com `Z`), futuro, ≤ +1 ano |
| `storyStartAt` | YYYY-MM-DD, dentro da janela da campanha |
| `storyStartTime` | opcional; `"HH:MM"` ou `"HH:MM:SS"` (horário da história em que a partida começa). Ausente ou `""` = sem horário |
| `isPublic` | default `true` |

### Respostas

| Status | Situação |
|---|---|
| 201 | Partida criada, retorna `{ "match": MatchResponse }` |
| 400 | Body malformado |
| 401 | Sem JWT |
| 403 | Usuário não é o mestre da campanha |
| 404 | Campanha não encontrada |
| 422 | Validação (título fora do tamanho, datas fora da janela, `storyStartTime` inválido: detail `"Horário inicial da história inválido. Use HH:MM ou HH:MM:SS."`, etc.) |
| 500 | Erro interno |

---

## GET /matches/{uuid} — Obter partida

**Auth:** JWT obrigatório

### Visibilidade

- **Mestre da partida:** sempre vê.
- **Partida pública:** qualquer usuário autenticado vê.
- **Partida privada:** apenas participantes (jogadores com personagem na campanha) veem; demais recebem 403.

### Response 200

```json
{
  "match": {
    "uuid": "...",
    "masterUuid": "...",
    "campaignUuid": "...",
    "title": "Greed Island - Session 1",
    "briefInitialDescription": "...",
    "briefFinalDescription": null,
    "description": "...",
    "isPublic": true,
    "gameScheduledAt": "2026-06-15T19:30:00Z",
    "gameStartAt": null,
    "storyStartAt": "2026-06-15",
    "storyEndAt": null,
    "storyStartTime": "08:30:00",
    "gameEndAt": null,
    "createdAt": "...",
    "updatedAt": "..."
  }
}
```

### Erros

| Status | Situação |
|---|---|
| 200 | Partida retornada |
| 400 | UUID inválido |
| 403 | Partida privada e usuário não é mestre nem participante |
| 404 | Partida não encontrada |
| 500 | Erro interno |

---

## PATCH /matches/{uuid} — Editar partida

**Auth:** JWT (apenas o mestre)

**Pré-condição:** `game_start_at IS NULL` e partida não encerrada (`gameEndAt` vazio,
`Match.IsFinished()`). Após `StartMatch` ou encerramento, qualquer PATCH retorna 422.

### Request — todos os campos opcionais

```json
{
  "title": "Novo título",
  "briefInitialDescription": "Novo brief",
  "description": "Nova descrição",
  "isPublic": false,
  "gameScheduledAt": "2026-07-20T19:30:00Z",
  "storyStartAt": "2026-07-20",
  "storyStartTime": "22:00"
}
```

| Campo | Regra (se enviado) |
|---|---|
| `title` | 5–32 caracteres (não bytes) |
| `briefInitialDescription` | ≤ 255 caracteres (não bytes) |
| `gameScheduledAt` | instante real em RFC 3339 (o front envia em UTC, com `Z`), futuro, ≤ +1 ano |
| `storyStartAt` | YYYY-MM-DD, dentro da janela da campanha |
| `storyStartTime` | `"HH:MM"` ou `"HH:MM:SS"`; `""` limpa o horário; recusado após a partida iniciada (como `storyStartAt`) |

**Ausente × vazio:** campo ausente mantém o valor atual; string vazia (`""`)
grava vazio, ou seja, limpa o campo. Vale para `briefInitialDescription` e
`description`. Para limpar, o cliente deve enviar `""` explicitamente.

`campaignUuid` é imutável — não enviar.

Body vazio (`{}`) é no-op idempotente, retorna 200 com a partida atual.

### Response 200

Mesmo formato de `GET /matches/{uuid}` — partida com campos atualizados.

`storyStartTime` e `gameEndAt` (RFC 3339, `null`/omitido enquanto a partida não
foi encerrada) também aparecem nas respostas de criação, edição e `GET /matches/{uuid}`.
`storyStartTime` sai sempre como `"HH:MM:SS"` e é omitido quando não há horário.
`storyEndTime` (`"HH:MM:SS"`, hora do fim **na história**) sai só em partida encerrada (`GET` e `PATCH`).
Os resumos de partida (`GET /matches`, públicas, inscrições, participantes) trazem `gameEndAt`.
O relógio da história e o fim da partida: [`match-clock.md`](match-clock.md).
Partida encerrada = `gameEndAt` preenchido (`Match.IsFinished()`); `storyEndAt` é outro conceito.

### Erros

| Status | Situação |
|---|---|
| 200 | Atualizado (ou no-op) |
| 400 | Body malformado |
| 401 | Sem JWT |
| 403 | Usuário não é o mestre |
| 404 | Partida ou campanha não encontrada |
| 422 | Validação (tamanho, data fora de janela) **ou** partida já iniciada/encerrada |
| 500 | Erro interno |

---

## DELETE /matches/{uuid} — Excluir partida

**Auth:** JWT (apenas o mestre da partida)

O mestre pode excluir uma partida enquanto `game_start_at IS NULL`, inclusive depois de adicionar NPCs.
Se a partida já começou, a API retorna 422 e mantém todos os vínculos.

As chaves estrangeiras `enrollments.match_uuid` e `match_participants.match_uuid` usam
`ON DELETE CASCADE`. A exclusão mantém as fichas e o vínculo de cada uma com a campanha.

### Response

| Status | Situação |
|---|---|
| 204 | Partida, inscrições e vínculos de participantes excluídos |
| 400 | UUID inválido |
| 401 | Sem JWT |
| 403 | Usuário não é o mestre da partida |
| 404 | Partida não encontrada |
| 422 | Partida já iniciada (`game_start_at IS NOT NULL`) |
| 500 | Erro interno |

---

## GET /matches — Listar partidas do mestre

**Auth:** JWT obrigatório

Retorna todas as partidas em que o usuário é mestre, ordenadas por `storyStartAt` ASC.

### Response 200

```json
{
  "matches": [
    {
      "uuid": "...",
      "campaignUuid": "...",
      "title": "...",
      "briefInitialDescription": "...",
      "briefFinalDescription": null,
      "isPublic": true,
      "gameScheduledAt": "...",
      "gameStartAt": null,
      "storyStartAt": "...",
      "storyEndAt": null,
      "createdAt": "...",
      "updatedAt": "..."
    }
  ]
}
```

### Erros

| Status | Situação |
|---|---|
| 200 | Lista (pode ser vazia) |
| 400 | Token inválido |
| 401 | Sem JWT |
| 500 | Erro interno |

---

## GET /public/matches — Partidas públicas futuras

**Auth:** JWT obrigatório

Retorna partidas públicas com `game_scheduled_at > now()`, ordenadas
ASC, **excluindo** as do próprio mestre autenticado.

### Response 200

Mesmo formato de `GET /matches`.

### Erros

| Status | Situação |
|---|---|
| 200 | Lista (pode ser vazia) |
| 401 | Sem JWT |
| 500 | Erro interno |

---

## GET /matches/{uuid}/enrollments — Inscrições

**Auth:** JWT obrigatório

Visibilidade por linha:

- **Mestre da partida:** vê resumo privado de cada ficha inscrita.
- **Dono da ficha inscrita:** vê o resumo privado da própria; demais linhas, resumo base.
- **Outros:** apenas resumo base de todas as fichas.

### Response 200

```json
{
  "enrollments": [
    {
      "uuid": "...",
      "status": "pending | accepted | rejected",
      "createdAt": "...",
      "characterSheet": {
        "uuid": "...",
        "playerUuid": "...",
        "masterUuid": "...",
        "campaignUuid": "...",
        "nickName": "Gon",
        "avatarUrl": "...",
        "coverUrl": "...",
        "storyStartAt": "...",
        "storyCurrentAt": "...",
        "deadAt": null,
        "createdAt": "...",
        "updatedAt": "...",
        "private": { }
      },
      "player": { "uuid": "...", "nick": "..." }
    }
  ]
}
```

`characterSheet.private` é sempre enviado, mas vem `null` para quem não vê o resumo privado da ficha (regra de visibilidade acima).

### Erros

| Status | Situação |
|---|---|
| 200 | Lista de enrollments |
| 403 | Partida privada e o usuário não é o mestre nem tem ficha na campanha |
| 404 | Partida não encontrada |
| 500 | Erro interno |

---

## GET /matches/{uuid}/participants — Participantes

**Auth:** JWT obrigatório

Lista personagens que entraram na partida (snapshot a partir de `StartMatch`).

**Quem recebe o quê (durante e depois da partida):** o mestre recebe todos os personagens; o
jogador recebe todos os personagens de jogador e **nenhum NPC**. Os NPCs chegam ao jogador na
mesa pelo WebSocket (`npc_cards`), não por esta rota.

### Response 200

```json
{
  "participants": [
    {
      "uuid": "...",
      "joinedAt": "...",
      "leftAt": null,
      "characterSheet": {
        "uuid": "...",
        "playerUuid": "...",
        "masterUuid": "...",
        "campaignUuid": "...",
        "nickName": "Killua",
        "avatarUrl": "...",
        "coverUrl": "...",
        "storyStartAt": "...",
        "storyCurrentAt": "...",
        "deadAt": null,
        "createdAt": "...",
        "updatedAt": "...",
        "private": { }
      }
    }
  ]
}
```

`characterSheet.private` é enviado ao mestre da partida (em todas as fichas, incluindo NPCs) e
ao jogador dono da ficha (na própria ficha apenas). Para os demais jogadores (outro jogador) vem
`null`. O jogador nunca vê ficha de NPC nesta lista.

### Erros

| Status | Situação |
|---|---|
| 200 | Lista (pode ser vazia) |
| 403 | Partida privada e o usuário não é o mestre nem tem ficha na campanha |
| 404 | Partida não encontrada |
| 500 | Erro interno |

## Fuso horário

`gameScheduledAt` e `gameStartAt` são instantes reais em RFC 3339. O front envia
`gameScheduledAt` em UTC com `Z`; as respostas voltam sempre em UTC (`Z`). Os processos
`cmd/api`, `cmd/game` e `cmd/devseed` fixam `time.Local = time.UTC` na partida, porque as
colunas são `TIMESTAMP` (sem fuso) e o relógio de parede gravado precisa ser o UTC.
