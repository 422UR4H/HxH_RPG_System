# Campaign API

## GET /campaigns/{uuid} — Detalhar campanha

**Auth:** JWT

### Regra de acesso

Passa quem satisfaz **qualquer** uma:

1. é o master da campanha;
2. a campanha é pública;
3. tem uma ficha **aceita** na campanha (mesmo predicado das leituras de partida,
   `ExistsSheetInCampaign`; submissão pendente não conta).

"Privada" só tira a campanha da listagem pública; quem participa dela continua vendo e interagindo.
A projeção segue o papel: master recebe a visão completa (inclui `pendingSheets`); qualquer outro
recebe a visão de jogador (fichas em resumo público + `myPendingSheet`, sem `pendingSheets`).

### Respostas

| Status | Situação |
|---|---|
| 200 | Acesso permitido (ver regra acima) |
| 400 | UUID inválido no path |
| 401 | Sem JWT |
| 403 | Campanha privada e o usuário não é master nem tem ficha na campanha |
| 404 | Campanha não encontrada |
| 500 | Erro interno |

## GET /public/campaigns — Campanhas públicas de outros mestres

**Auth:** JWT

Lista as campanhas públicas de outros mestres. Para cada campanha, o servidor escolhe
a próxima partida futura que o leitor pode ver e ordena a lista por esse horário.
Uma partida privada só entra nessa escolha para quem tem ficha aceita na campanha,
mesmo sem inscrição na partida. Uma submissão pendente não basta.

Se nenhuma partida futura for visível, a campanha aparece no fim da lista e o campo
`nextGameScheduledAt` é omitido. Uma partida privada invisível também não influencia
a posição da campanha.

### Response 200

```json
{
  "campaigns": [
    {
      "uuid": "...",
      "name": "...",
      "briefInitialDescription": "...",
      "isPublic": true,
      "callLink": "...",
      "storyStartAt": "...",
      "storyCurrentAt": "...",
      "createdAt": "...",
      "updatedAt": "...",
      "nextGameScheduledAt": "2026-07-20T19:30:00Z"
    }
  ]
}
```

Mesmo resumo de `GET /campaigns`, mais `nextGameScheduledAt` (omitido quando não há partida
futura). `briefFinalDescription` e `storyEndAt` só aparecem quando preenchidos. Formatos das datas
(`list_public_upcoming_campaigns.go`): `storyStartAt`, `storyCurrentAt` e `storyEndAt` em
`YYYY-MM-DD`; `createdAt`/`updatedAt` no formato HTTP (RFC 1123, `http.TimeFormat`);
`nextGameScheduledAt` em RFC 3339. Lista vazia = `[]`.

| Status | Situação |
|---|---|
| 200 | Lista (pode ser vazia) |
| 401 | Sem JWT |
| 500 | Erro interno |

## DELETE /campaigns/{uuid} — Deletar campanha

**Auth:** JWT (master da campanha)

### Path Parameters

| Parâmetro | Tipo | Descrição |
|---|---|---|
| `uuid` | UUID v4 | UUID da campanha a deletar |

### Request

Sem body.

### Respostas

| Status | Situação |
|---|---|
| 204 | Campanha deletada com sucesso. Partidas não-iniciadas e submissions cascadeiam. |
| 400 | UUID inválido no path |
| 401 | Sem JWT |
| 403 | Usuário não é o master da campanha |
| 404 | Campanha não encontrada |
| 422 | Campanha possui ao menos uma partida que já foi iniciada (`game_start_at IS NOT NULL`) |
| 500 | Erro interno |

### Notas

- A deleção é atômica: se qualquer partida associada tiver `game_start_at != null`, a query não deleta e retorna 422.
- A exclusão remove as partidas não iniciadas e as submissões pendentes. As fichas aceitas permanecem no banco com `campaign_uuid = NULL` na mesma transação (`ON DELETE SET NULL`).
- O check de `game_start_at IS NOT NULL` é feito diretamente no SQL (`NOT EXISTS` subquery), garantindo atomicidade contra race conditions onde uma partida pode iniciar entre a verificação de ownership e a deleção.

## Limites de texto (POST e PATCH /campaigns)

Os limites contam **caracteres** (code points Unicode), não bytes — "Missão" vale 6, não 7 —
porque as colunas são `VARCHAR(n)`, que o Postgres também conta em caracteres.

| Campo | Regra |
|---|---|
| `name` | 5–32 caracteres |
| `briefInitialDescription` | ≤ 255 caracteres |
| `callLink` | ≤ 255 caracteres |
