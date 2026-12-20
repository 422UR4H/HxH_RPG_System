# PATCH /campaigns/{uuid}

Update a campaign's editable fields. Two runtime modes apply based on whether
any match in the campaign has been started (`game_start_at IS NOT NULL`).

## Auth
JWT required (`Authorization: Bearer <token>`). Only the campaign's master may call this endpoint.

## Path Parameters
| Param | Type | Description |
|-------|------|-------------|
| uuid  | UUID | Campaign UUID |

## Request Body (all fields optional)

```json
{
  "name": "string (5-32 chars)",
  "briefInitialDescription": "string (max 255)",
  "description": "string",
  "isPublic": true,
  "callLink": "string (max 255)",
  "storyStartAt": "YYYY-MM-DD",
  "storyCurrentAt": "ISO 8601 (e.g. 2026-07-20T10:00:00Z)"
}
```

Empty body is a valid noop (returns current state).

**Absent vs. empty:** an absent field keeps the current value; an empty string
(`""`) is written as empty, i.e. clears the field. This applies to
`briefInitialDescription`, `description` and `callLink`. Clients that want to
clear a text field must send `""` explicitly (omitting it changes nothing).

## Field Availability by Mode

| Field | Free (no match started) | Restricted (match started) |
|-------|------------------------|---------------------------|
| `name` | ✅ editable | ❌ locked |
| `storyStartAt` | ✅ editable | ❌ locked |
| `storyCurrentAt` | ✅ never earlier than the current value nor than `storyStartAt` | ✅ same |
| `briefInitialDescription` | ✅ | ✅ |
| `description` | ✅ | ✅ |
| `isPublic` | ✅ | ✅ |
| `callLink` | ✅ | ✅ |

**Datas da história nos dois modos.** O servidor combina os campos enviados com os
valores gravados dos campos omitidos. A data atual, quando definida, deve ser igual
ou posterior ao início e nunca pode retroceder. Por exemplo, com a data atual em
`2026-07-20T10:00:00Z`, enviar apenas `{"storyStartAt":"2026-07-21"}` resulta em
422. Em modo livre, enviar também `"storyCurrentAt":"2026-07-21T00:00:00Z"` no
mesmo pedido é válido. Encerrar uma partida também pode avançar a data atual
(ver [O Relógio da História](../../game/tempo.md)).

## Success Response `200 OK`

```json
{
  "campaign": {
    "uuid": "uuid",
    "masterUuid": "uuid",
    "name": "string",
    "briefInitialDescription": "string",
    "description": "string",
    "isPublic": true,
    "callLink": "string",
    "storyStartAt": "YYYY-MM-DD",
    "storyCurrentAt": "ISO 8601 | omitted if null",
    "updatedAt": "RFC 1123"
  }
}
```

## Error Responses

| Status | Condition |
|--------|-----------|
| 403 | Caller is not the campaign master |
| 404 | Campaign not found |
| 422 | Campaign has ended (storyEndAt set) |
| 422 | `name` or `storyStartAt` sent after match has started |
| 422 | `storyCurrentAt` would go back in time |
| 422 | A data atual da história não pode ser anterior à data de início. |
| 422 | Validation error (name length, brief desc length, call link length) |
| 422 | Invalid date format |
| 500 | Unexpected server error |
