---
applyTo: "docs/**"
---

# Documentation Workflow

## Structure

| Directory | Purpose | Audience | Language |
|-----------|---------|----------|----------|
| `docs/game/` | Game rules (RPG rulebook content) | Players & Masters | PT-BR |
| `docs/dev/` | Technical flows, design rationale | Developers | PT-BR |
| `docs/superpowers/specs/` | Feature design specs (record, see below) | Developers | EN + PT-BR |
| `docs/superpowers/plans/` | Implementation plans (record, see below) | Developers | EN |

**Key rule:** `docs/game/` = ONLY game rules (zero code refs, printable as rulebook). Technical details → `docs/dev/`.

## Living docs vs historical record (owner, 2026-12-13)

- **Living** (always current, updated in the same PR or conversation that changes them):
  `docs/game/` (rules), `docs/dev/` (implementation), `docs/dev/api/` (contracts).
- **Historical record, by definition:** everything in `docs/superpowers/` — specs, plans,
  brainstorm notes, dispatch prompts. A spec is written and edited while it is being designed; once
  approved, it is a record of what was decided and why. **Do not annotate specs as historical**: this
  rule already says so. In any conflict, the living doc wins.
- **New decisions go to the living docs**, never back into an approved spec: game rules to
  `docs/game/`, technical answers to `docs/dev/` and the contracts, and the PR description.
- **A living doc points to living docs.** It cites a spec only as "why it was decided".
- **Rules under discussion with the owner** live in the living rules page, in a final section
  "Em construção" (e.g. `docs/game/combate/efeitos-de-status.md`). That section is the only
  non-final content allowed in `docs/game/`; when a conversation closes, its rule moves up into the
  page body. Dev TODOs stay in the `🔧 Para Desenvolvedores` footer.

## Conventions

- **Game docs:** PT-BR, player-friendly language (no thechnical jargon for devs)
- **Dev docs:** PT-BR prose with English code references (type names, methods, paths)
- **Developer footers:** Game docs include `> 🔧 Para Desenvolvedores` footer linking to dev docs
- **Players read part of `docs/game/` on the site**: the sheet chapters listed in
  `internal/application/rules/chapters.go` (sheet rules panel, `GET /rules/character-sheet`,
  embedded by `docs/embed.go`; `combate/` is not served yet). The footer is stripped before
  serving; anything developer-facing (`internal/`, `docs/dev` paths) must live in the footer, or
  the guard test in `internal/application/rules/chapters_test.go` fails. The pages not served yet
  follow the same rule. No `.go` file inside `docs/game/` (the embed
  lives in `docs/embed.go`), and `.dockerignore` must keep re-including `docs/game`. Contract:
  `docs/dev/api/rules.md`. (tech lead, 2026-11-11)
- **`docs/game/` is tracked normally.** (An older note here claimed it needed `git add -f`; that
  was wrong — the `/game` pattern in `.gitignore` is root-anchored and only matches the game
  binary, never `docs/game/`.)
- **Specs:** EN + PT-BR versions (`.pt-br.md` suffix) committed together

## Maintenance Workflow

**Rule:** Every PR changing code in `internal/` or `cmd/` MUST verify whether docs need updating.

**Source of truth:** `docs/documentation-map.yaml` maps code paths → affected docs.

### Process (before finishing a branch)

1. Run `check_documentation_impact` tool (or manually diff against map)
2. Classify: `covered` ✅ | `missing` ⚠️ | `unmapped` 🔍
3. Update affected docs or justify skipping in PR description

### When to Update Game Docs

Update if change affects **player-visible behavior:** new mechanics, changed formulas, new character options, modified combat flow.

Skip for: refactoring, performance, gateway changes, test additions.

### When to Update Dev Docs

Update if change affects **developer understanding:** new packages/entities, changed patterns/flows, modified interfaces, new integration patterns.

Skip for: bug fixes (no design change), test additions, dependency bumps.

### Skip Justification Examples

- "Pure refactor — no behavioral change"
- "Test-only change"
- "Bug fix — docs already describe correct behavior"
