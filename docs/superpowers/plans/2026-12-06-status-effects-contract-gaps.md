# Status effects — contract gaps (L2, L3, L5, L7, L8, participants) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the status-effect contract gaps the front's F4/F5 wait on, and stop handing players the NPCs they do not see.

**Architecture:** Each gap is a narrow change along an existing path (domain `statuseffect` → use case `application/match` → room `app/game` → wire). The NPC secrecy is two pieces: the REST participant list drops NPCs for players, and a per-connection card ledger on the WS `Client` sends an `npc_cards` message right before the first message of that connection that names an NPC (never one that is Escondido for the player). The REST history gains a `characters` dictionary derived from the ids its already-projected tree contains.

**Tech Stack:** Go 1.23, standard `testing`, huma (`humatest`), gorilla websocket e2e harness already in `internal/app/game/*_e2e_test.go`, PostgreSQL integration tests (`-tags=integration`).

**Spec:** `docs/superpowers/specs/2026-11-15-status-effects-design.pt-br.md` (§16 overrides the rest); gaps L2–L8 in `/home/azzurah/Documentos/HxH_RPG_Environment_Project/System_X_System_Project/System_X_System_React/docs/superpowers/specs/2026-11-22-status-effects-front-prompt-po.md` ("Lacunas de contrato"). Contract: `docs/dev/api/match-status-effects.md`, `match-combat-ws.md`, `match.md`, `match-history.md`.

## Owner decisions (2026-12-06) — the rules this plan implements

- **L2.** A refusal by a status the player cannot see reads `Você não pode <o que> devido a um status desconhecido.` (e.g. `Você não pode atacar devido a um status desconhecido.`). With at least one visible status, today's form stays (`<nick> não pode <o que> porque está <estado>.`, naming only the visible ones).
- **L3.** `status_effect_exists` in a batch says WHICH characters already have the effect, as a field.
- **L5.** New visibility mode `"owner"` = the master + the owner of each character that receives it (on an NPC: only the master). Valid for every kind, public-by-default ones included.
- **L7.** `points` becomes optional for `paralyzed`, `stupefied`, `stunned`. Absent = "não definida": the status does not recover by itself and keeps blocking until the master defines it or removes it. Edit can define it later.
- **L8.** `action_cancelled` caused by a status carries the cause (the kind), only for a recipient who sees that status.
- **Participants (REST).** A player receives every PLAYER character (name, avatar, owner — no status) and no NPC; the master receives all. Valid during and after the match.
- **NPC card (WS).** Name, avatar, owner — NPCs only. Sent the first time the player sees the NPC, on reconnection, and before a message that names it (open turn, open reaction, result). Never to a player who does not perceive an Escondido NPC (it stays "Desconhecido", spec item 20). The card does not put the NPC on the player's list (the front's list stays own + seen in bars).
- **History.** `GET /history` carries name and avatar of the characters of the events that reader can already see.
- **Self-control is allowed** (Shalnark's pin on himself): `controlled` with `controllerId == target` is valid. Someone already controlled cannot be controlled by another: for the master that stays the `status_effect_exists` refusal (one `controlled` per character). Future, not this PR: a PLAYER trying to control someone already controlled must not get an error-looking answer; who acts for a controlled character (the player or the master, the master editing) comes with the control mechanics.

## Decisions this plan makes (go into the PR's "Decisões tomadas")

1. L3: the field is a list, `error.characterIds` (every character of the batch that already has the `(kind, variant)`), omitted on every other error. The message text is unchanged. Any other refusal (invalid controller, unknown character…) still wins and stops at the first one.
2. L5: stored as a flag (`Audience.Owner`), not resolved into a player list at apply time — the master's edit screen reads `mode: "owner"` back. Wire mode `"owner"`; `playerIds` with it is `invalid_payload` (existing rule). `public` is `false` for it. History resolves it like the default rule: PC → `[owner]`, NPC → `[]`.
3. L7: internally `Params.Points == 0` means "não definida" (an explicit value is still ≥ 1; `0` or negative sent explicitly is refused with `Os pontos do efeito precisam ser 1 ou mais.`). On the wire `points` is omitted when undefined. Because `edit_status_effect.params` replaces the whole set, an edit that omits `points` now leaves it undefined instead of being refused.
4. L8: field `blockedBy: string[]` on `action_cancelled` (kinds, wire values), filtered per recipient with `statuseffect.Listed` (master: all). Omitted when the recipient sees none, and on a `cancel_action`. A stacked move cancelled together with its base carries the base's kinds. Same field on the death path (`dead`).
5. NPC card: new message `npc_cards` `{ cards: [{ characterId, nickName, avatarUrl?, masterUuid }] }`. Only players receive it; the master never does. The ledger lives on the `Client` (one per connection, so a reconnection starts empty) and is checked inside `Client.SendMessage` on the marshaled bytes: any NPC id present, not yet sent on this connection and not Escondido for the player → the card is enqueued right before the message, under the ledger's own mutex (never `r.mu`). This covers every message that names an NPC, now and in the future, with the order guaranteed (same channel). The room refreshes each player ledger's catalog (NPC cards) and hidden set under `r.mu` (lock order `r.mu` → ledger mutex).
6. History: `characters` is an object `id → { nickName, avatarUrl? }`, always present (`{}` when empty), containing every match participant whose id appears anywhere in the already-projected `scenes` of this reader (computed on the marshaled tree, like the WS ledger).
7. **Controller of a `controlled` (owner decision, 2026-12-06).** A player who does not perceive the controller (an Escondido character for him) gets the `controlled` effect WITHOUT `params.controllerId` on the WS (`status_effects_updated`, `match_full_state.statusEffects`), and no card. The front then says only "Você está sendo controlado."; with the id (and the name from a card or the participant list), "Você está sendo controlado por Fulano." (front copy, not the server's). The REST history still carries the id and, through `characters`, the name: known pending item, with an explicit `TODO(status-history)` in the history projection and a line in the PR.

## Global Constraints

- Code identifiers and test names in English; comments, user-facing text and error messages in Portuguese.
- `error.message` is one Portuguese sentence built with `errtext.Sentence`/`errtext.Wrap`.
- Wire format camelCase.
- Never hold `r.mu` while calling something that takes `r.mu`; lock chain stays `persistMu` → `r.mu`; the new ledger mutex is a leaf (taken last, never takes anything).
- After each task: `go vet ./...` and `go vet -tags=integration ./internal/gateway/pg/...`; run the touched packages' tests. Before the PR: `go test ./...`, `go test -tags=integration -p 1 ./internal/gateway/pg/...`, `golangci-lint run` with no cap.
- Contract edits go in the same task as the code they describe. Do not delete other people's comments/TODOs.

## Review Focus

1. A batch where one character already has the effect and another gets a `controllerId` that is not in the match: the controller error is returned (no `characterIds`). Test in Task 3.
2. `edit_status_effect` of a `paralyzed` sending `params` without `points`: accepted, `points` disappears from the wire. Test in Task 1.
3. A `controlled` whose controller is an NPC Escondido for the controlled PC's owner: that owner's copy has no `controllerId` and no `npc_cards` arrives. Test in Task 8.
4. Reconnection: the new connection receives the NPC card again before the first message naming it. Test in Task 8.
5. A stacked move dropped with its base carries the base's `blockedBy`. Test in Task 5.

---

### Task 1: L7 — optional intensity (`points`)

**Files:**
- Modify: `internal/domain/statuseffect/normalize.go` (paralyzed/stupefied/stunned branches), `internal/domain/statuseffect/piece.go` (comment on the recovery piece), `internal/app/wire/statuswire/effect.go` (`paramsOf`)
- Test: `internal/domain/statuseffect/normalize_test.go`, `internal/app/wire/statuswire/effect_test.go`, one case in `internal/app/game/status_effects_e2e_test.go`
- Docs: `docs/dev/api/match-status-effects.md` §1 last paragraph, §4 table rows of the three kinds, §10 first bullets, §13 examples

**Interfaces:** Produces `Params.Points == 0` ⇔ undefined (read by Task 9 docs only).

- [ ] **Step 1: Failing tests.** `TestNormalizePointsOptional` table: for each of `KindParalyzed`, `KindStupefied`, `KindStunned`: `Points: nil` → no error, `p.Points == 0`; `Points: ptr(3)` → `3`; `Points: ptr(0)` and `ptr(-1)` → `errors.Is(err, ErrInvalidParams)` and `err.Error() == "Os pontos do efeito precisam ser 1 ou mais."`. Paralyzed with nil points still defaults `Domains` to the four. `statuswire` test: a `paralyzed` with `Points: 0` marshals `params` without the `points` key; with `5` it has `"points":5`. E2E (`TestStatusEffectEditWithoutPointsLeavesUndefined`): apply `stunned` without `points` → master's `status_effects_updated` has no `points`; edit with `params: {}` → accepted; edit with `params: {"points": 2}` → `points: 2`.
- [ ] **Step 2:** Run `go test ./internal/domain/statuseffect/ ./internal/app/wire/statuswire/ -run 'Points' -v` → FAIL.
- [ ] **Step 3: Implement** `optionalPositive(v *int) (int, error)` in `normalize.go` (nil → 0; < 1 → `errtext.Wrap(ErrInvalidParams, "Os pontos do efeito precisam ser 1 ou mais.")`) and use it in the three branches. `paramsOf`: `out.Points` only when `p.Points > 0`. In `piece.go`, next to `tenacityRecovery`/the Resilience recovery, a comment: `Points 0 = intensidade não definida: não se recupera sozinho (a Recuperação, quando existir, pula).`
- [ ] **Step 4:** Run the same tests + `go test ./internal/domain/statuseffect/... ./internal/app/game/ -run StatusEffect` → PASS (fix existing tests that asserted `Informe os pontos do efeito.` for a missing `points`).
- [ ] **Step 5: Contract.** §4: `points` "não" obrigatório nos três, "ausente = **não definida**: o status não se recupera sozinho e segue bloqueando até o mestre definir (edit) ou tirar; presente ≥ 1". Note under the `edit_status_effect.params` warning that omitting `points` leaves it undefined. §8 output: `points` absent = não definida. §13: replace `Informe os pontos do efeito.` example by `Os pontos do efeito precisam ser 1 ou mais.`.
- [ ] **Step 6: Commit** `feat(status): intensidade opcional em Paralisado, Atônito e Atordoado (L7)`.

### Task 2: L5 — visibility mode `"owner"`

**Files:**
- Modify: `internal/domain/statuseffect/audience.go` (`Audience.Owner`, `Validate`, `Listed`), `internal/domain/statuseffect/event.go` (`ResolveListing`), `internal/domain/statuseffect/effect.go` (`cloneAudience` keeps the flag — check), `internal/gateway/pg/statuseffect/repository.go` (`audienceRow.Owner`, encode/decode), `internal/app/game/status_effects.go` (`audienceOf`), `internal/app/wire/statuswire/effect.go` (`VisibilityOf`), `internal/application/match/status_effects.go` (`checkAudience` — nothing to check for Owner)
- Test: `audience_test.go`, `event_test.go`, `statuswire/effect_test.go`, `internal/gateway/pg/statuseffect/*_integration_test.go`, `internal/app/game/visibility_e2e_test.go`
- Docs: `match-status-effects.md` §5 (`visibility` row), §7 table + rule, §8 `.visibility`/`.public` rows

**Interfaces:** Produces `statuseffect.Audience{Owner bool}`; wire `{"mode":"owner"}`.

- [ ] **Step 1: Failing tests.** `TestListedOwnerMode`: Audience `{Owner: true}` on a public-by-default kind (`prone`): PC subject → owner `true`, other player `false`, master `true`; NPC subject → every player `false`. `TestAudienceValidateOwner`: `{Owner, Everyone}` and `{Owner, Players: [x]}` → `ErrInvalidAudience`. `TestResolveListingOwner`: PC → `Players: [owner]`; NPC → `Players: []`. statuswire: `VisibilityOf(&Audience{Owner:true}) == Visibility{Mode:"owner"}`. Integration: an effect saved with `{Owner:true}` reads back `{Owner:true}` (and `Players` nil). E2E `TestApplyStatusEffectOwnerVisibility`: batch `characterIds: [pcA (owner P1), pcB (owner P2), npc]`, `kind: "prone"`, `visibility: {"mode":"owner"}` on a board-less match → P1 receives only pcA's list with the effect, P2 only pcB's, nobody but the master sees it on the NPC; master's copy has `visibility: {"mode":"owner"}` and `public: false`. `{"mode":"owner","playerIds":[…]}` → `invalid_payload`.
- [ ] **Step 2:** Run them → FAIL.
- [ ] **Step 3: Implement.** `Listed`: `if e.Audience.Owner { return !s.IsNPC && v.UserID == s.OwnerID }` before the Everyone/Players check. `ResolveListing`: Owner → NPC `[]`, PC `[s.OwnerID]`. Gateway: `audienceRow{Owner bool \`json:"owner,omitempty"\`}`; encode Owner as `{"owner":true}` (no players); decode `owner` → `&Audience{Owner:true}`. `audienceOf`: `case "owner": return &statuseffect.Audience{Owner: true}, nil`. `VisibilityOf`: `case a.Owner: Visibility{Mode: "owner"}`.
- [ ] **Step 4:** Run tests (+ `go test -tags=integration ./internal/gateway/pg/statuseffect/...`) → PASS.
- [ ] **Step 5: Contract.** §7 table gets the `owner` row ("o mestre + o dono de cada personagem que recebe; num NPC, só o mestre; vale para qualquer tipo, os públicos inclusive"); §5 `visibility` row mentions it; §8 `.public` = `false` for `owner`.
- [ ] **Step 6: Commit** `feat(status): visibilidade "mestre e alvo" num lote (L5)`.

### Task 3: L3 — `status_effect_exists` names the characters

**Files:**
- Modify: `internal/application/match/status_effects.go` (`Apply` loop + new error type), `internal/app/game/message.go` (`ErrorPayload.CharacterIDs`), `internal/app/game/status_effects.go` (`refuseStatusEffect`)
- Test: `internal/application/match/status_effects_test.go`, `internal/app/game/status_effects_e2e_test.go`
- Docs: `match-status-effects.md` §5 errors table + §13; `match-combat-ws.md` §1 `error` payload (new optional field)

**Interfaces:** Produces `appmatch.StatusEffectExistsError{CharacterIDs []uuid.UUID; Cause error}` (`Error()` = `Cause.Error()`, `Unwrap()` = `Cause`, so `errors.Is(err, statuseffect.ErrAlreadyApplied)` holds); `ErrorPayload{Code, Message string; CharacterIDs []uuid.UUID \`json:"characterIds,omitempty"\`}`.

- [ ] **Step 1: Failing tests.** UC: batch `[a, b, c]` where `a` and `c` already have `paralyzed` → `errors.As(err, &e)`, `e.CharacterIDs == [a, c]` (batch order), nothing applied to `b`. UC (Review Focus 1): kind `controlled`, `a` already has it, `controllerId` is a random uuid not in the session → the error is `status_effect_invalid` (`O controlador precisa ser um personagem da partida.`), NOT a `StatusEffectExistsError`. E2E: `error` payload `{"code":"status_effect_exists","message":"O personagem já está paralisado.","characterIds":[a,c]}`; any other error has no `characterIds` key.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.** In `Apply`'s per-character loop, an `ErrAlreadyApplied` from `statuseffect.Apply` appends the id (keeping the first error as `Cause`) and continues; any other error returns at once. After the loop, a non-empty list returns `&StatusEffectExistsError{…}`. `refuseStatusEffect` builds the `ErrorPayload` with `CharacterIDs` when `errors.As` finds it.
- [ ] **Step 4:** Run → PASS.
- [ ] **Step 5: Contract** (§5 errors: `status_effect_exists` — "`characterIds`: todos os personagens do lote que já têm o `(kind, variante)`"; `match-combat-ws.md` error envelope gains the optional field, only on this code).
- [ ] **Step 6: Commit** `feat(status): status_effect_exists diz quais personagens já têm o efeito (L3)`.

### Task 4: L2 — refusal by an unknown status

**Files:**
- Modify: `internal/domain/match/matchsession/status_effects.go` (`StatusBlockError.Message`)
- Test: `internal/domain/match/matchsession/*status*_test.go` (where `Message` is tested), `internal/app/game/status_block_e2e_test.go`
- Docs: `match-status-effects.md` §6 `blocked_by_status` + §13 row

- [ ] **Step 1: Failing tests.** `Message(nil)` with `What: "atacar"` → `Você não pode atacar devido a um status desconhecido.`; `Message([]Kind{KindParalyzed})` unchanged (`Gon não pode atacar porque está paralisado.`); `Sentence(nil)` unchanged (only `restore_refused` uses it, always with every kind). E2E: owner blocked by a `paralyzed` with `visibility: {"mode":"players","playerIds":[]}` → `message == "Você não pode atacar devido a um status desconhecido."`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** In `Message`, `len(visible) == 0` → `fmt.Sprintf("Você não pode %s devido a um status desconhecido.", e.What)`; update its doc comment (the sender of an `enqueue_action`/`attach_reaction` is always the owner or the master, and the master sees every kind). **Step 4:** Run → PASS.
- [ ] **Step 5: Contract** §6/§13: the two forms. **Step 6: Commit** `feat(status): recusa por status desconhecido fala com o jogador (L2)`.

### Task 5: L8 — `action_cancelled.blockedBy`

**Files:**
- Modify: `internal/domain/match/matchsession/status_effects.go` (`StatusDrop.Kinds`, set in `DropRefusedByStatusWithReactions`), `internal/app/game/message.go` (`ActionCancelledPayload.BlockedBy`), `internal/app/game/status_effects.go` (`cancelledNotice`, `dropRefusedByStatusLocked`, `recordDeathsLocked`, `announceStatusCancelled`)
- Test: matchsession unit test for `Kinds`; `internal/app/game/status_effects_e2e_test.go` / `death_e2e_test.go`
- Docs: `match-status-effects.md` §2 index row, §6 "`action_cancelled` disparado por status", §6 Morto ordering note

**Interfaces:** Produces `StatusDrop.Kinds []statuseffect.Kind` (exported); `ActionCancelledPayload{ActionID uuid.UUID; BlockedBy []string \`json:"blockedBy,omitempty"\`}`; `cancelledNotice{id, owner uuid.UUID; master, ownerKinds []string}`.

- [ ] **Step 1: Failing tests.** Session: a queued attack dropped by `paralyzed` on `attack` → `drops[0].Kinds == [paralyzed]`; a move stacked on a base dropped by `restrained` (Review Focus 5) → the stacked drop's `Kinds` equal the base's. E2E: `stunned` public applied to P1's PC with a queued action → P1's `action_cancelled` has `blockedBy: ["stunned"]`, master's too; the same with `visibility: {"mode":"players","playerIds":[]}` → P1's has no `blockedBy` key, master's has it; `cancel_action` → no key. Death path: master's `action_cancelled` has `blockedBy: ["dead"]`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement.** In `DropRefusedByStatusWithReactions`, keep `statusBlock(sum, a).kinds` per base and give each stacked child its base's kinds. In the room, build each notice under `r.mu` with `master` = all kinds as strings and `ownerKinds` = the kinds `statuseffect.Listed` lets the owner see (`statusSubjectLocked`, owner viewer, the character's current effects); `announceStatusCancelled` sends `BlockedBy: n.master` to the master and `BlockedBy: n.ownerKinds` to the owner (nil → key omitted).
- [ ] **Step 4:** Run → PASS. **Step 5: Contract.** **Step 6: Commit** `feat(status): action_cancelled diz o status que derrubou a ação (L8)`.

### Task 6: REST participants — players get no NPC

**Files:**
- Modify: `internal/application/match/get_match_participants.go`
- Test: `internal/application/match/get_match_participants_test.go` (create if absent), `internal/app/api/match/*participants*_test.go` (humatest)
- Docs: `docs/dev/api/match.md` (participants section), `match-status-effects.md` §10 (remove the "Esconder o NPC no REST" bullet; point to `npc_cards`)

- [ ] **Step 1: Failing tests.** Participants `[pc1 (PlayerUUID=p1), pc2 (PlayerUUID=p2), npc (PlayerUUID nil, MasterUUID set)]`: master → 3; p1 → `[pc1, pc2]` (pc2 with `private: null`); a public-match outsider → `[pc1, pc2]`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** In `Get`, for `!viewerIsMaster`, keep only `p.Sheet.PlayerUUID != nil` (comment: o NPC é segredo do mestre; o jogador recebe o card dele pelo WS, `npc_cards`). **Step 4:** Run → PASS.
- [ ] **Step 5: Contract** `match.md`: "jogador: todos os personagens de jogador, nenhum NPC (durante e depois da partida); mestre: todos. Os NPCs chegam ao jogador na mesa pelo WS (`npc_cards`)". **Step 6: Commit** `feat(match): lista de participantes do jogador sem NPC`.

### Task 7: REST history — `characters`

**Files:**
- Modify: `internal/application/match/get_match_history.go` (result carries the participant cards), `internal/app/api/match/get_match_history.go` (body field + derivation)
- Test: `internal/app/api/match/get_match_history_test.go` (+ regenerate the golden in `get_match_history_golden_test.go` if it compares the whole body)
- Docs: `docs/dev/api/match-history.md`

**Interfaces:** `GetMatchHistoryResult.Characters map[uuid.UUID]HistoryCharacter` with `HistoryCharacter{NickName string; AvatarURL *string}` (from `matchRepo.ListParticipantsByMatchUUID`, every participant); body `Characters map[uuid.UUID]HistoryCharacterResponse \`json:"characters"\``, `HistoryCharacterResponse{NickName string \`json:"nickName"\`; AvatarURL *string \`json:"avatarUrl,omitempty"\`}`.

- [ ] **Step 1: Failing tests.** History with a turn whose actor is `pc1` targeting `npc`, and an Escondido-target turn whose target is cut for the player: player's body `characters` has `pc1` and `npc` only where their ids appear in his `scenes`; an NPC only present in the cut target does not appear; master's has every id present in his tree; empty history → `"characters": {}`.
- [ ] **Step 2:** Run → FAIL.
- [ ] **Step 3: Implement** `historyCharacters(scenes []HistorySceneResponse, cards map[uuid.UUID]matchUC.HistoryCharacter) map[uuid.UUID]HistoryCharacterResponse`: marshal `scenes`, keep each card whose `id.String()` is contained in the bytes. Doc comment: derives from what the projected tree already names; it filters nothing of the tree.
- [ ] **Step 4:** Run → PASS. **Step 5: Contract** `match-history.md` (top-level `characters`). **Step 6: Commit** `feat(history): nome e avatar dos personagens que o leitor vê no histórico`.

### Task 8: WS `npc_cards` — the per-connection NPC card ledger

**Files:**
- Create: `internal/app/game/npc_cards.go` (ledger + room refresh), `internal/app/game/npc_cards_e2e_test.go`
- Modify: `internal/app/game/client.go` (`npcCards` field; `SendMessage` consults it), `internal/app/game/message.go` (`MsgTypeNPCCards`, payloads), `internal/app/game/room.go` (refresh at register, at both `r.session = session` sites, in `add_npc` before any relay), `internal/app/game/status_effects.go` (refresh in `settleStatusChangeLocked` when `change.HiddenChanged`)
- Docs: `match-combat-ws.md` (new message section + index), `match-status-effects.md` §4 `controlled` note (controllerId omitted to whoever does not perceive the controller) and §11 (`npc_added` paragraph: how players learn NPC cards), `docs/documentation-map.yaml` (map `internal/app/game/npc_cards.go` → `match-combat-ws.md`, `match-status-effects.md`)

**Interfaces:**
- `MsgTypeNPCCards MessageType = "npc_cards"`; `NPCCardPayload{CharacterID uuid.UUID \`json:"characterId"\`; NickName string \`json:"nickName"\`; AvatarURL *string \`json:"avatarUrl,omitempty"\`; MasterUUID uuid.UUID \`json:"masterUuid"\`}`; `NPCCardsPayload{Cards []NPCCardPayload \`json:"cards"\`}`.
- `type npcCardLedger struct { mu sync.Mutex; catalog map[uuid.UUID]NPCCardPayload; hidden map[uuid.UUID]bool; sent map[uuid.UUID]bool }`; `func (l *npcCardLedger) reset(catalog map[uuid.UUID]NPCCardPayload, hidden map[uuid.UUID]bool)` (keeps `sent`); `func (l *npcCardLedger) sendWith(data []byte, enqueue func([]byte))` — under `l.mu`: collect catalog ids contained in `data`, not in `sent`, not `hidden`; if any, marshal one `npc_cards` (cards sorted by id), mark sent, `enqueue(card)`; then `enqueue(data)`.
- `func (r *Room) refreshNPCCardsLocked()` (caller holds `r.mu`): catalog = every character of the session whose `charToPlayer` is the master (nick from the sheet profile, `AvatarURL` from the profile, `MasterUUID = r.masterUUID`); for each connected non-master client, `hidden` = `{npc: r.hiddenFromLocked(pid, npc)}`; calls `c.npcCards.reset(…)`. The master's client has `npcCards == nil`.

- [ ] **Step 1: Failing e2e tests** (`npc_cards_e2e_test.go`, using the existing harness/fixtures with an NPC on the board):
  - `TestNPCCardBeforeFirstSight`: the NPC's piece enters P1's sight → P1 receives `npc_cards` with that NPC immediately before the first message containing its id (`piece_moved` or `bars_updated`); a second message naming it brings no new card; the master never receives `npc_cards`.
  - `TestNPCCardBeforeTurnOpened`: a board match where the NPC is out of P1's fog and attacks P1's PC → `npc_cards` arrives right before `turn_opened`.
  - `TestNPCCardNeverForHidden`: NPC with `hidden` (list without P1) attacking P1 → P1's `turn_opened` is reduced and P1 never receives `npc_cards`; the master removes `hidden` and the NPC is in sight → the card arrives before the next message naming it.
  - `TestControlledHidesUnperceivedController` (Review Focus 3): P1's PC gets `controlled` (default visibility: owner sees) with `controllerId` = an NPC Escondido for P1 → P1's `status_effects_updated` has the effect with `params: {}` (no `controllerId`) and no `npc_cards` arrives; the master's copy keeps `controllerId`; when the master removes the NPC's `hidden`, P1 receives the list again with `controllerId` (the list differs, so `syncStatusViews` sends it) and the card before it.
  - `TestNPCCardOnReconnect` (Review Focus 4): P1 sees the NPC (card received), reconnects → the new connection gets `npc_cards` again before the first message naming it (`map_full_state` or `match_full_state`).
  - `TestNPCCardLiveAddNPC`: `add_npc` of an NPC placed in P1's sight → card before the first message naming it.
- [ ] **Step 2:** Run `go test ./internal/app/game/ -run NPCCard -v` → FAIL.
- [ ] **Step 3a: Controller cut.** In `projectStatusEffectsLocked` (`status_effects.go`), for a non-master recipient, a `controlled` whose `ControllerID` is a character `r.hiddenFromLocked(pid, controller)` goes out with `Params.ControllerID = nil` (comment: o jogador que não percebe o controlador só sabe que está sendo controlado). Because the status cache compares the projected list, a change of the controller's Escondido must re-sync: make `syncStatusViews` run for the controlled characters too when a `hidden` changes (simplest: the HiddenChanged path already calls `syncSight` → `syncStatusSight`, which walks every character with effects — confirm and test). In the history projection of a status event (`internal/application/match/get_match_history.go`, where the effect is put on the wire for a reader), add `// TODO(status-history): o controlador Escondido para o leitor ainda sai em controllerId (e o nome em characters); cortar como no WS (decisão do dono 2026-12-06).`
- [ ] **Step 3b: Implement** the ledger (with a unit test `TestNPCCardLedgerSendWith`: unknown id → only data; known id → card then data; hidden → only data; second call → only data; `reset` keeps `sent`), `Client.SendMessage` using `sendWith` when `c.npcCards != nil` (the enqueue func is the current non-blocking select; a full buffer drops and logs as today), the new client created for a non-master gets a fresh ledger on register before it is stored in `r.clients`, and the refresh calls listed above.
- [ ] **Step 4:** Run → PASS; `go test ./internal/app/game/` whole package → PASS (no other message changes shape).
- [ ] **Step 5: Contract.** `match-combat-ws.md` `npc_cards`: destino (só jogador), quando chega (antes da primeira mensagem desta conexão que cita o NPC: peça, barras, status, turno, reação, resultado, estado completo), nunca para quem não percebe um Escondido, não põe o NPC na lista, a reconexão recomeça. `match-status-effects.md` §11.
- [ ] **Step 6: Commit** `feat(game): card do NPC ao jogador pelo WS (npc_cards)`.

### Task 9: Self-control allowed

**Files:** Modify `internal/application/match/status_effects.go` (`checkController`: drop the `*controller == target` refusal). Test `internal/application/match/status_effects_test.go` (+ fix any test asserting the old message). Docs: `match-status-effects.md` §4 (`controllerId`: "personagem da sessão; pode ser o próprio alvo — controlar a si mesmo"), §5 and §13 (remove `O controlador não pode ser o próprio personagem.`).

- [ ] **Step 1: Failing test** `TestApplyControlledSelf`: `controlled` on `a` with `controllerId == a` → applied, wire `params.controllerId == a`. A second `controlled` on `a` (any controller) → `status_effect_exists`.
- [ ] **Step 2:** Run → FAIL. **Step 3:** Remove the check (comment: controlar a si mesmo é permitido — decisão do dono 2026-12-06). **Step 4:** Run → PASS. **Step 5:** Contract. **Step 6: Commit** `feat(status): personagem pode controlar a si mesmo`.

### Task 10: Docs closing

**Files:** `docs/superpowers/specs/2026-11-15-status-effects-design.pt-br.md` and `.md` (new §16.9 "Do dono — 2026-12-06 (lacunas de contrato)" with the owner decisions above, and §16.10 "De quem implementou" with "Decisions this plan makes" 1–7), `docs/dev/match/status-effects.md` (owner mode, undefined points, `blockedBy`, NPC cards — short), `AGENTS.md` (status-effects Known Issues paragraph: one sentence on `npc_cards` + REST participants without NPCs for players), `docs/documentation-map.yaml` (any path touched and unmapped), `match-status-effects.md` header status line.

- [ ] **Step 1:** Write them; run `grep -n "por causa de um efeito\|Informe os pontos\|Esconder o NPC" docs/` → only historical mentions remain.
- [ ] **Step 2: Commit** `docs(status): decisões das lacunas de contrato (§16.9)` — add files by name.
