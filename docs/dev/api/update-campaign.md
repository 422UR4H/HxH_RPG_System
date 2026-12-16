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

**`storyCurrentAt` non-regression (both modes):** if the campaign already has a `storyCurrentAt` value, the new value must be ≥ the current one. If the current value is null, any value ≥ `storyStartAt` is accepted. The new `storyCurrentAt` is checked against the **stored** `storyStartAt` (`update_campaign.go`); changing only `storyStartAt` is not checked against the stored `storyCurrentAt`, so that pair can still end up inverted (a code gap, not a rule). (The code checks both rules regardless of mode — `internal/application/campaign/update_campaign.go`; the 2026-05-28 spec had "free" in free mode, the code won.) Ending a match also advances it, never backwards (`docs/game/tempo.md`).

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
| 422 | `storyCurrentAt` earlier than `storyStartAt` |
| 422 | Validation error (name length, brief desc length, call link length) |
| 422 | Invalid date format |
| 500 | Unexpected server error |
