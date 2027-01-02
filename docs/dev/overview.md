# Architecture Overview

## PostgreSQL local e CI

O Compose e a integração usam a imagem `postgres:19`. O volume local
`postgres19` fica em `/var/lib/postgresql`. A versão do cliente instalado no
sistema pode ser diferente. Confira o servidor com
`docker compose exec db psql -U postgres -c 'SHOW server_version'`.

**Antes de trocar a versão principal**, interrompa as gravações e faça um backup
dos bancos que deseja manter. O volume novo começa vazio. Restaure os dados
antes de rodar as migrações do projeto e mantenha o volume antigo até conferir a
restauração. Consulte o [guia de atualização do PostgreSQL](https://www.postgresql.org/docs/19/upgrading.html).

## Layer Diagram

```
┌─────────────────────────────────────────────────┐
│                  cmd/ (entry points)            │
│         api/main.go    game/main.go             │
└────────────────────┬────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────┐
│               internal/app/ (presentation)      │
│         api/ (REST handlers)                    │
│         game/ (WebSocket handlers)              │
└────────────────────┬────────────────────────────┘
                     │
┌────────────────────▼────────────────────────────┐
│         internal/application/ (use cases)       │
│  one package per feature: character_sheet/,     │
│  match/, campaign/, auth/, enrollment/ ...      │
│  fetch → call the domain → persist; no RPG rules│
└────────┬───────────────────────────┬────────────┘
         │                           │
┌────────▼────────────┐   ┌─────────▼────────────┐
│  internal/domain/   │   │   internal/gateway/   │
│ entity/ (shared:    │   │  pg/ (repos, pgx)     │
│  sheet, enum, die…) │   │  r2/ (uploads)        │
│ match/ (bounded     │   │                       │
│  context: entity/,  │   │  implements the       │
│  service/,          │   │  application/'s       │
│  matchsession/)     │   │  repository interfaces│
│ pure, no I/O        │   │                       │
└─────────────────────┘   └───────────────────────┘
```

## Package Dependency Rules

Dependencies only flow down: an entity never imports a service, a service never imports a use
case, a use case never imports a handler (match domain architecture, 2026-05-11; why: spec
`docs/superpowers/specs/2026-05-11-match-domain-architecture-design.md`).

1. `domain/` (entities and domain services) imports nothing from `application/`, `app/` or `gateway/`
2. `application/` (use cases) imports `domain/` and declares its repository interfaces
   (`i_repository.go`); it knows no HTTP, WebSocket or JSON, so it is testable with mocks alone.
   Os casos de uso e os gateways compartilham os erros dos contratos em
   `internal/domain/repository`. A aplicação não importa o gateway.
3. `gateway/` implements those interfaces; `gateway/pg/model` is imported by `gateway/` alone
   (see `AGENTS.md`, "Code Conventions")
4. `app/` (delivery: `api/` REST, `game/` WebSocket) calls use cases; it holds no game rules
5. `cmd/` wires everything together (dependency injection)

## Experience Cascade Pattern

The core mechanic is XP flowing upward through the entity hierarchy:

```
Skill.CascadeUpgradeTrigger(values)
  → Attribute.CascadeUpgrade(values)
    → Ability.CascadeUpgrade(values)
      → CharacterExp.CascadeUpgrade(values)
```

Each layer:
1. Increases its own exp (`exp.IncreasePoints(values.GetExp())`)
2. Calls the next layer's `CascadeUpgrade`
3. Records its state in the `UpgradeCascade` struct (level, exp, test values)

The `UpgradeCascade` struct acts as a collector, accumulating cascade data for all entities touched during an XP grant. This data is returned to the caller for display/logging.

### Status Bar Upgrade

After any XP cascade, `status.Manager.Upgrade()` is called to recalculate HP/SP/AP based on new levels:

```
HP = HP_BASE(20) + int(float64(vitality.GetLevel() + resistance.GetValue()) × physicals.GetBonus())
SP = SP_COEF(10) × int(float64(energy.GetLevel() + resistance.GetValue()) × physicals.GetBonus())
AP = int(AP_COEF(10) × float64(mop.GetLevel() + conscience.GetLevel()) × float64(int(spirituals.GetBonus())))
```

## Domain Services and the Match Session

- `internal/domain/match/service/` — stateless structs that apply the RPG rules (`RoundOrchestrator`,
  `TurnResolver`, `RollCalculator`, …): receive entities, return results; no I/O, no state.
- `internal/domain/match/matchsession/` — `MatchSession`, the in-memory state of a running match
  (current round, action queue, sheet cache); lives in the WebSocket `Room` and calls the services.
  See `.github/instructions/game-server.instructions.md`.
- `internal/domain/match/entity/` — pure state (`round/`, `turn/`, `scene/`, `action/`, …), only
  methods on their own state.

`character_sheet/` stays in `internal/domain/entity/` (stable and fully tested; moving it is
deferred), as do the shared `enum/` and `die/`.

## Key Design Decisions

### Interfaces
- Go implicit interfaces: defined where consumed, not where implemented
- `ICascadeUpgrade` and `ITriggerCascadeExp` are the cascade entry points
- `IGameAttribute`, `IDistributableAttribute`, `ISkill`, `IProficiency` define access patterns

### Value Semantics
- Most entities are value types stored in maps
- Known bug: map[key]Struct returns a copy — mutations on that copy don't persist
- Future fix: use pointer maps (`map[key]*Struct`) for mutable entities

### Factory Pattern
- `CharacterSheetFactory` builds the full entity graph from config coefficients
- Constructs all attributes, skills, abilities, principles, status bars
- Applies character class bonuses via `Wrap()`

## Entry Points

### REST API (`cmd/api/main.go`)
- Character CRUD
- Campaign management
- User authentication

### WebSocket Game Server (`cmd/game/main.go`)
- Real-time match/combat flow via WebSocket
- Hub/Room/Client architecture (one room per match)
- [Estados da sala](websocket.md#máquina-de-estados) com início recuperável entre o lobby e a partida
- Round/Turn orchestration and Action/Reaction dispatching (`MatchSession`, see
  `match/combat-engine.md`)

### Match Runtime Concepts

A running match organizes into:
- **Scenes** — categorized as `roleplay` or `battle` (for history/readability only)
- **Rounds** (`Round`) — a cycle of actions inside a scene, mode `Free` (no time pressure) or
  `Race` (speed priority queue)
- **Turns** (`Turn`) — one character's action + the reactions to it

Code hierarchy: `Match → Scene → Round → Turn → (Action + Reactions)`. Scene category does NOT
determine the round mode; the mode is set per round. See `docs/game/cenas-e-turnos.md` for details.

## Dev Documentation Index

Detailed technical documentation for each subsystem (PT-BR with English code references):

### Character Sheet (`internal/domain/entity/character_sheet/`)

| Document | Covers |
|----------|--------|
| [`experience.md`](character-sheet/experience.md) | ExpTable, CharacterExp, cascade flow, XP coefficients |
| [`abilities-attributes.md`](character-sheet/abilities-attributes.md) | Abilities, PrimaryAttribute, MiddleAttribute, SpiritualAttribute, Talent |
| [`skills-proficiencies.md`](character-sheet/skills-proficiencies.md) | CommonSkill, JointSkill, Proficiency, JointProficiency, Managers |
| [`spiritual.md`](character-sheet/spiritual.md) | NenPrinciple, NenCategory, Hexagon, Hatsu, PrinciplesManager |
| [`status.md`](character-sheet/status.md) | StatusBars (HP/SP/AP), formulas, upgrade mechanics |
| [`factory.md`](character-sheet/factory.md) | CharacterSheetFactory, class application, validation |

### Items & Dice (`internal/domain/entity/`)

| Document | Covers |
|----------|--------|
| [`weapons-dice.md`](weapons-dice.md) | Weapon properties, dice system, damage calculation |

### Auth & Sessions

| Document | Covers |
|----------|--------|
| [`auth.md`](auth.md) | User registration, login, JWT, session management |

### Campaigns & Scenarios (`internal/domain/entity/campaign/`, `scenario/`)

| Document | Covers |
|----------|--------|
| [`campaigns-scenarios.md`](campaigns-scenarios.md) | Campaign lifecycle, Scenario, Submission flow |
| [`enrollment.md`](enrollment.md) | Match enrollment, character sheet validation |

### Match Runtime (`internal/domain/match/`)

| Document | Covers |
|----------|--------|
| [`match/scenes.md`](match/scenes.md) | Scene entity, categories (roleplay/battle), lifecycle |
| [`match/turns-rounds.md`](match/turns-rounds.md) | Turn/Round engines, free vs race modes, semantic refactoring |
| [`match/actions.md`](match/actions.md) | Action structure, PriorityQueue, Attack, RollContext |

### WebSocket Game Server (`internal/app/game/`)

| Document | Covers |
|----------|--------|
| [`websocket.md`](websocket.md) | Hub/Room/Client architecture, message protocol, state machine |
