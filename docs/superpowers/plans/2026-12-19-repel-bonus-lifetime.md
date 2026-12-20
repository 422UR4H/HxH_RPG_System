# Repel bonus / parry penalty / closed-dodge reserve lifetime — implementation plan

Branch `fix/repel-bonus-lifetime` (back only). No migration. Wire changes only in the value of
`expiresAt`.

## Spec (owner + PO, 2026-12-19) — the binding authority

The rule, as the owner wrote it (PT, verbatim in substance):

- The repel bonus (cleared by 10 or more), the parry penalty (missed by less than 10) and the
  closed-dodge reserve belong to the character who earned them. **They are mechanics of the
  disputed flow: they only hold while the flow does not stop.**
- They last until his **next action or reaction**, in the same round or the next. The first
  action or reaction of his spends them.
- The bonus only counts if that action or reaction is against the repelled opponent. The
  penalty counts against anyone. (The reserve keeps its scope: everyone except the duel
  attacker.)
- Being speed, the bonus can make the character act in a turn he would not have acted in. That
  must work (his pending action carries the bonus while it waits in the queue).

Answers:

1. The closed-dodge reserve follows the same rule as the bonus and the penalty.
2. They vanish when:
   a. his first action or reaction spends them (items 3–6);
   b. the flow stops for him: at the end of a **disputed** (Race) round in which he **could act**
      and did **not** act nor react, for any reason (including a status that prevents him). The
      round in which he earned them only counts if he could still act after earning. "Could act"
      is defined by the bar mechanics (see Rulings R2/R3);
   c. the battle ends (Race → Free), the scene changes, or the match ends.
3. What does not use action speed neither spends nor uses the bonus or the penalty: the pure
   move and the free reactions. But an action or reaction he sent **counts as "acted"** for 2b.
   The default reaction seated by the system neither spends nor counts as acting.
4. Moment of spending: an action spends when the master **opens** it; a reaction, when it is
   **sent** (attached). A cancelled or postponed action does not spend (the cancel cost in Race
   stays the same). An action consumed by a reaction counts as spent by the reaction. While it
   waits in the queue, the action already carries the bonus.
5. An action with several targets, among them the repelled opponent, gets the bonus.
6. Accumulated ones: the first action or reaction spends all of them; the bonus counts against
   whom it aims, plus the penalties.
7. Does not survive a server restart in this PR (registered as known, with the bars and queue).

## Rulings (the controller's, to be confirmed by the owner — written into the PR)

- **R1 — the reserve keeps being read by every dodge reading** against an attacker other than
  the one it was earned against (default seated reaction and free dodges included), exactly as
  today. Item 3's "does not use" names the bonus and the penalty (action-speed modifiers); the
  reserve is a dodge modifier, and a reserve no free dodge could read would do nothing. It is
  **spent** like the others (first act that uses action speed) and dropped by 2b/2c.
- **R2 — "could act" is measured on the ACTION bar only.** The move bar is almost always open
  (nobody prices it), so counting it would make the 2b exception never apply. At the close of a
  Race round, character X "could act" iff:
  - X has a pending action charging the action bar → it is **could act** iff the scheduler's gate
    admits it (`IsEligible`, same reading `SelectNext` uses, including combined actions);
  - else, X already has speeds on the action bar this round and the bar is priced →
    `Balance(carry, acted, price) >= price` (the second-action gate);
  - else (nothing acted on the action bar, or the bar never priced) → could act.
- **R3 — "after earning" needs a window.** A modifier earned at the close of the round's last
  turn (the round closes in the same `open_next_action`) gave him no moment to act. So the
  earning round counts only if **at least one turn opened in the round after the modifier was
  earned** AND he could act (R2). For the following rounds the same test applies from the round
  start (at least one turn opened in the round, and he could act).
- **R4 — modifiers earned in a Free round** are born as today (status quo; no rule says
  otherwise). They live until his first act that uses action speed, or 2c. 2b only runs at the
  close of a Race round.

## Global constraints

- Code identifiers in English; comments, docs, error and log messages in Portuguese.
- TDD: write the failing test first, watch it fail, then implement. Standard `testing`,
  table-driven where it fits, external test packages (`package foo_test`) as the existing files
  around do.
- Comments are the owner's markers: never delete one outside the task's scope; a comment the
  change makes wrong is corrected in the same commit (say why in the commit message).
- After each task: `go build ./... && go vet ./... && go vet -tags=integration ./internal/gateway/pg/...`
  and the touched packages' tests. Commit by file name (`git add <files>`), never `git add -A`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- The new lifetime value is exactly `next_own_act` (Go: `match.LifetimeNextOwnAct`).
  `LifetimeNextTurn` (`next_turn`) is removed from the code; old persisted payouts may still
  carry the string `next_turn` and must keep reading back (the gateway casts the string).
- Do not touch `docs/` (the controller writes the docs), except the plan's own test notes if any.

---

### Task 1: Domain — the ledger learns "until his next own act"

**Files:** `internal/domain/match/modifier.go`, `internal/domain/match/character_status.go`,
`internal/domain/match/service/reaction_collision.go`, `internal/domain/match/service/roll_calculator.go`,
their `_test.go` files; any test that names `LifetimeNextTurn`/`AdvanceTurn` and stops compiling
(`internal/app/game/resolution_payload_test.go`, `internal/app/api/match/get_match_history_test.go`,
`internal/domain/match/service/projection_test.go`, `matchsession/match_session_test.go`) gets the
minimal change to compile with `LifetimeNextOwnAct` — behaviour tests of the session are Task 2.

1. `Lifetime`: replace `LifetimeNextTurn` with `LifetimeNextOwnAct Lifetime = "next_own_act"`.
   Rewrite the `Lifetime` doc comment: the duel modifiers (repel bonus, parry penalty, closed-dodge
   reserve) last until the owner's next act that uses action speed, or until the disputed flow
   stops for him; implemented by the ledger's spend/round-close/drop operations below, never by a
   clock nor by the match's turn count.
2. `ModifierLedger` keeps per-entry lifecycle state privately (e.g. `entries []ledgerEntry` with
   the `Modifier`, `actedSince bool`, `turnsAtEarn int`). `All()` still returns `[]Modifier`.
   - `Add(m Modifier)` unchanged in signature (entries added with zero state).
   - `AddEarned(m Modifier, turnsInRound int)` — records the round's turn count at the moment of
     earning (R3). `Add` is `AddEarned(m, 0)`.
   - `SpendOwnAct() ModifierLedger` — removes every `LifetimeNextOwnAct` entry and returns them as
     a new ledger (the spending act keeps reading them, Task 2). Other lifetimes untouched.
   - `MarkActed()` — sets `actedSince` on every `LifetimeNextOwnAct` entry (a free act, item 3).
   - `CloseRaceRound(couldAct bool, turnsInRound int) (dropped bool)` — for every
     `LifetimeNextOwnAct` entry: drop it if `!actedSince && couldAct && turnsInRound > turnsAtEarn`
     (2b + R3); a kept entry resets `actedSince=false`, `turnsAtEarn=0` (the next round counts
     from its start). Returns whether anything was dropped.
   - `DropOwnAct() (dropped bool)` — removes every `LifetimeNextOwnAct` entry (2c).
   - `HasOwnAct() bool` — whether any such entry is live (the session uses it to skip work).
   - `AdvanceTurn` loses its `NextTurn` demotion; it now only drops `LifetimeEndOfTurn` entries
     (nothing creates those today; keep it, it is wired). Update its comment and the session's
     `advanceLedgers` comment accordingly (Task 2 touches the session; here only the ledger).
   - `TotalAmount`/`TotalBias` read against **a set of targets**: signature
     `(dim Dimension, against []uuid.UUID)`; `nil`/empty = nobody in particular.
     `Scope.AppliesToAny(targets []uuid.UUID) bool`: Only(id) → id ∈ targets; AllBut(id) → empty
     targets or some target ≠ id; Anyone → true. Keep `AppliesTo(*uuid.UUID)` only if still used.
   - `CharacterStatus` gets thin wrappers if useful (`SpendOwnAct`, `MarkActed`, …) — optional.
3. `RollInput`: add `AgainstIDs []uuid.UUID` — "whom the roll is against when it is against a set
   (an action's targets); when non-nil it wins over AgainstID". `Derive` builds the set from
   `AgainstIDs` or from `AgainstID` (`nil` → empty set).
4. `reaction_collision.go`: the three payouts (`:234` closed-dodge reserve, `:373` great-success
   bonus, `:387` near-miss penalty) use `LifetimeNextOwnAct`; fix the comments that say "next turn"
   (`dodgeAndReserve` doc: "for whoever comes at this target next turn" → until the target's next
   own act / while the flow does not stop).
5. Tests (domain, written first):
   - ledger: `SpendOwnAct` returns and removes only own-act entries, keeps end-of-round ones;
     `MarkActed` + `CloseRaceRound` keep acted entries and reset them; `CloseRaceRound(couldAct=false)`
     keeps; `couldAct=true` with `turnsInRound == turnsAtEarn` keeps (R3) and with `>` drops;
     a kept entry earned in the previous round drops at the next close if no act and could act and
     ≥1 turn; `DropOwnAct`; `AdvanceTurn` no longer touches own-act entries.
   - scope set: Only(Y) applies to `[Z, Y]`, not to `[Z]`, not to nil; AllBut(A) applies to
     `[B]`, not to `[A]`, applies to nil; Anyone always.
   - `Derive` with `AgainstIDs` containing the repelled opponent among others reads the bonus.
   - `resolveRepel`/`dodgeAndReserve` payouts carry `LifetimeNextOwnAct`.

### Task 2: Session — spend on the act, carry while queued, the queue sees it in time

**Files:** `internal/domain/match/matchsession/match_session.go` (+ new small file
`matchsession/duel_modifiers.go` for the helpers if it reads better), `service/turn_resolver.go`
(ledger override input), tests in `matchsession/` (new `duel_modifiers_test.go`).

1. **Who the act aims at** (item 5/6): helper `speedTargets(a)` = `a.TargetID`, plus, for a
   reaction (`ReactToID != uuid.Nil`), the actor of the action it reacts to (the open turn's
   action; look it up via the open turn when `ReactToID` matches). `deriveSpeeds` passes this set
   as `RollInput.AgainstIDs` for the action speed (replace the "exactly one target" rule and its
   comment, which item 5 overrules).
2. **Spent ledgers**: session field `spent map[uuid.UUID]*match.ModifierLedger` keyed by the act's
   id (action or reaction). `ledgerFor(a)` = `spent[a.ID]` if present, else the actor's live
   ledger. `deriveSpeeds` uses `ledgerFor(a)` (so a re-derive of an open action/reaction keeps what
   it spent and never reads what was earned after).
3. **Spend at open** (item 4): in `OpenNextAction` (both Race and Free branches) and `PullAction`,
   right after the action opens (after `recordActed`), call `spendOwnAct(opened action)`:
   - if the action charges the action bar (`ChargesActionBar()`): `spent[id] = status.Ledger.SpendOwnAct()`
     (only when non-empty), then re-derive the actor's other pending actions' speeds;
   - else (pure move, move-only): `status.Ledger.MarkActed()`.
4. **Spend at attach** (item 4): in `AttachReactionWithChain`, after `deriveSpeeds`/`chargeReactionBars`
   (the reaction's own speed already read the modifiers), call the same `spendOwnAct(r)`:
   charging reactions spend (and re-derive the actor's pending actions — the consumed one is
   already gone); free and move-only reactions `MarkActed()`. A **player/master-declared**
   `default` reaction counts as acted (`MarkActed`); the **seated** default (`seatDefaultReactions`)
   does nothing.
5. **The resolver reads the spending reaction's ledger** (R1 + item 6): `service.ResolveInput`
   gains `ActLedgers map[uuid.UUID]*match.ModifierLedger` (keyed by reaction id, read-only);
   `resolveCharacterStep` uses `ActLedgers[step.reaction.ID]` when present, else
   `Statuses[target].Ledger`. `resolveOnce` passes `s.spent`.
6. **Born at close, carried in the queue in time**: `applyResolution` adds payouts with
   `AddEarned(m, s.activeRound.TurnCount())` and collects the characters whose ledger changed;
   `closeOpenTurn` re-derives those characters' **queued** actions' speeds (speed only: a new
   helper `rederiveQueuedSpeeds(charID)` — `deriveSpeeds(a, a.SystemBias)` for each queued action
   of the actor; no chains, no skills, no dice beyond `deriveCheck`'s own top-up). `closeOpenTurn`
   clears `s.spent` after the closed turn's final resolution (no queued action ever holds an
   entry).
7. **Order of operations in `OpenNextAction` (Race branch) and `PullAction`:** today
   `ProvisionalPrices`/`SelectNext` run **before** `closeOpenTurn`, so a bonus born in the closing
   turn cannot change who opens next. Move `closeOpenTurn()` first, then compute `prov` and
   `SelectNext` (the death re-select becomes unnecessary: remove it and its comment). The
   provisional price is still measured before `PullAction` removes the chosen action, which is
   what the existing comment requires — keep that guarantee and rewrite the comment.
8. `TurnTransition` gains `LedgerChanged []uuid.UUID` (characters whose duel modifiers were born,
   spent or dropped in the command, deduplicated) so the room can re-describe their queued actions
   (Task 4). Fill it in open/pull/close-turn paths. `AttachReaction*` returns it too (add a session
   accessor `TakeLedgerChanged() []uuid.UUID` if changing the attach signatures is too invasive —
   implementer's call, document it).
9. Tests (session, written first) — use the existing test helpers in `matchsession/` to build a
   Race round with real sheets and a deterministic `RollSource`:
   - X repels Y with a great success while X has an attack on Y queued: after `close_turn`/open-next,
     X's queued action speed includes the bonus, and it **opens before** an action it would have
     opened after without the bonus (the "act in a turn he would not act" case).
   - the bonus survives turns of other characters and a round change (2b not met), and is gone
     after X's attack opens (X's next queued action no longer carries it).
   - bonus vs Y does not count on an action against Z, and is still spent by it.
   - an area action whose targets include Y gets the bonus.
   - parry penalty counts on an action against anyone, then is spent.
   - a pure move of X neither spends nor uses (bonus still live after it opens).
   - a free reaction (dodge) neither spends nor uses; a repel reaction against Y spends and its
     own speed carries the bonus; the seated default reaction does not spend.
   - an action consumed by a reaction: the reaction spends.
   - a cancelled queued action does not spend.
   - the closed-dodge reserve: still read by a dodge against a third party in a later turn (any
     turn, until X acts with action speed); spent by X's attack; a reaction that spends it (escape
     padrão vs a third party) still reads it in its own resolution.

### Task 3: Session — the flow stops (2b) and the battle ends (2c)

**Files:** `matchsession/match_session.go` (`CloseRound`, `SetRoundMode`, `ChangeScene`,
`EndMatchAt`), `service/round_scheduler.go` (export a one-action gate if needed, e.g.
`RoundScheduler.Admits(in ScheduleInput, a *action.Action) bool` built on the private `keyOf`), tests.

1. `CloseRound`: **before** `settleBars`, when the closing round is `Race`, for each character
   with `HasOwnAct()`: compute `couldAct` (R2) and call
   `status.Ledger.CloseRaceRound(couldAct, s.activeRound.TurnCount())`; collect the changed ones
   and re-derive their queued speeds (after the new round exists, so the price-less new round reads
   them). Expose the changed set (e.g. `CloseRound` keeps its signature and the session records
   them for `TakeLedgerChanged`, or a new return value — implementer's call, consistent with Task 2).
2. `SetRoundMode`: on `Race → Free` (the battle ends), `DropOwnAct()` for every character; re-derive
   queued speeds of the changed ones; record them.
3. `ChangeScene` and `EndMatchAt`: `DropOwnAct()` for every character (EndMatch discards the queue
   already; ChangeScene keeps it → re-derive).
4. Tests (written first):
   - X earns a bonus, a later turn opens, X could act (balance ≥ price, nothing pending) and does
     nothing → at round close the bonus is gone.
   - same, but X made a pure move after earning → kept; at the next round's close, still nothing →
     dropped.
   - X earns at the close of the round's last turn (round closes in the same open-next) → kept (R3).
   - X has a pending action on the action bar that the gate refuses at round close → kept (could not act).
   - X already acted and the leftover is below the price → kept (could not act).
   - X prevented by a status (e.g. can't act) but the bar allowed → dropped.
   - Free round close never drops; Race → Free drops; scene change drops.

### Task 4: Room — the master sees the new speeds

**Files:** `internal/app/game/` (the handlers of `open_next_action`, `pull_action`, `close_turn`,
`attach_reaction`, `change_round_mode`, `change_scene`, and the round-close path), tests in
`internal/app/game/`.

The status-effect path already does this: snapshot the master's queue view before
(`queuedSnapshotLocked`), and after the change send `action_queued` to the master for every queued
action whose re-description changed (`requeuedByStatusLocked`), then `bars_updated`. Generalize that
helper (rename it to something not status-specific, keep the status caller working) and call it for
the characters in `LedgerChanged`/`TakeLedgerChanged` after each command above, in the same order
the status path uses (action_queued to the master, then bars if not already broadcast by the
command). Do not send anything new to players. Tests: a WS test where a repel great success makes
the master receive `action_queued` for the repeller's queued action with the new speed after the
turn closes.

### Task 5: Docs (controller)

`docs/dev/match/combat-engine.md` (the repel ladder, the reserve, "match.Modifier diz o quê…",
the turn/round close and the order-of-operations note), `docs/dev/api/match-combat-ws.md` and
`docs/dev/api/match-history.md` (`expiresAt`: `next_own_act`; `next_turn` only on turns written
before), `docs/game/combate/reacoes.md` (rule per the answers, remove ⏳ and the footer TODO),
`AGENTS.md` known issue (restart loses the modifiers with the bars and queue).
