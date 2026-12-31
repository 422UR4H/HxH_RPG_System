---
applyTo: "internal/**"
---

# Domain Map

| Concept | Path |
|---------|------|
| Character Sheet | `internal/domain/entity/character_sheet/` |
| Experience System | `internal/domain/entity/character_sheet/experience/` |
| Abilities | `internal/domain/entity/character_sheet/ability/` |
| Attributes | `internal/domain/entity/character_sheet/attribute/` |
| Skills (Perícias) | `internal/domain/entity/character_sheet/skill/` |
| Proficiencies | `internal/domain/entity/character_sheet/proficiency/` |
| Spiritual/Nen | `internal/domain/entity/character_sheet/spiritual/` |
| Status Bars | `internal/domain/entity/character_sheet/status/` |
| Sheet (integration) | `internal/domain/entity/character_sheet/sheet/` |
| Character Classes | `internal/domain/entity/character_class/` |
| Match Bounded Context | `internal/domain/match/` |
| Match Entities | `internal/domain/match/entity/` |
| Match Domain Services | `internal/domain/match/service/` |
| Campaign | `internal/domain/entity/campaign/` |
| Scenario | `internal/domain/entity/scenario/` |
| User | `internal/domain/entity/user/` |
| Status Effects (efeitos de status) | `internal/domain/statuseffect/` |
| Skill Tests (testes de perícia e de atributo) | `internal/domain/skilltest/` |
| Enums | `internal/domain/entity/enum/` |
| Dice | `internal/domain/entity/die/` |
| Items | `internal/domain/entity/item/` |

## Current State

- ✅ `character_sheet/` — Stable, fully tested
- ✅ `domain/match/` — Bounded context: entities + domain services. Combat engine phases 1–2 complete: `RollCalculator` (+ `RollSource` seam), `MatchRules`, `ModifierLedger`, `TurnResolver` character branch, `ClimbLadder`, damage
- ✅ `domain/match/entity/round/` — Round entity with UUID id and createdAt; ReconstructRound for DB hydration
- ✅ `domain/match/entity/scene/` — Scene entity with UUID id, Close(), GetID(); ReconstructScene for DB hydration
- ✅ `domain/match/matchsession/` — In-memory match state: MatchSession, persistence flags, NewMatchSessionWithState; rolls an action's dice on arrival, resolves turns and applies damage on turn close (`TurnTransition`)
- ✅ `gateway/` — PostgreSQL repositories (fully implemented)
- ✅ `gateway/pg/round/` — PersistTurnClose (atomic: turn, HP, master actions, board, and a round's end + successor), PersistRoundClose (a round's end + successor, atomic), EnsureSceneAndRound, FindActiveSession, CloseSceneAndRound, **PersistMatchEnd** (`persist_match_end.go`, in `round` to avoid an import cycle; ONE transaction: match end fields, scene/round close, clock, `clockRealTime` event, campaign and participant sheets' `story_current_at`, unwritten sheet bars) and ReadMatchEnd
- ✅ `domain/match/entity/clock/` + `gateway/pg/clock/` — Story clock (naive story time, limit, pause reasons, 1 round = 1 s); `match_clocks` retrato + evento numa transação. Ver `docs/dev/match/clock.md`, contrato em `docs/dev/api/match-clock.md`
- ✅ `domain/statuseffect/` — Efeitos de status: 21 tipos (com `dead`), parâmetros normalizados por tipo, peças, `Summary` (bloqueios), `Listed` (quem vê); `gateway/pg/statuseffect/` (`character_status_effects`); sessão, caso de uso e sala ligados; as peças de rolagem (penalidade, desvantagem, falha automática, só rolada) são lidas por `RollEffectOf` desde a fase 2. O motor da sessão (`matchsession/charge.go`) cobra a perda de Vida e as recuperações por segundo de história, com registro em `domain/statustick/`. Só o sistema aplica Morto (`dead`), inclusive no fechamento do turno, no dano de teste ou na cobrança. PR 2: `statuseffect.Event`/`ResolveListing`/`VisibleInHistory` (o domínio importa `domain/masteraction` só pelo `View`), `action_concealments` e `action_viewers` (lista de permissão `statuseffect.HiddenFrom`: efeito + quem percebia; sem restrição na ausência do registro pai, nunca no wire), revelações em `status_effect_reveals`, `Turn.GetOpenedAt`/`actions.opened_at`; forma do fio em `app/wire/statuswire`. Ver `docs/dev/match/status-effects.md`, contrato em `docs/dev/api/match-status-effects.md`, histórico em `docs/dev/api/match-history.md`
- ✅ `domain/skilltest/` — Testes de perícia: `Check` (um teste, com `Origin`/`Producer`), `Batch` (o pedido do mestre), assunto, modos de mostrar, CD, falha (status + dano), `ViewFor` (o corte por modo) e a tabela do "Público" (`PublicByDefault`); sem I/O. Lotes na `MatchSession` (`matchsession/skill_tests.go`), caso de uso em `application/match/skill_tests.go`, gravação em `gateway/pg/skilltest/` (`skill_test_batches`, `skill_tests`, `skill_test_viewers`) e `gateway/pg/userpref/`; forma do fio em `app/wire/skilltestwire/`. **Fase 2 (a corrente):** `Chain`/`Step`/`Walk` (puro; a margem passa, patamar do 10), `SeesInHistory`/`ProjectChainFor`; a corrente mora na `MatchSession` (`matchsession/chain.go`, `chain_master.go`, `chain_happen.go`), a ação só carrega `action.ChainEffect`; sala em `app/game/chain*.go` e `reaction_configuring.go`; `WriteChains` em `gateway/pg/skilltest/chain.go` (migrações `20261212000000`/`…01`). **Testes automáticos** (`OriginAutomatic`) de Cura, recuperação e Tenacidade após o dano em `matchsession/charge.go` e `stun.go`. Tratamento e saída do Preso por teste da corrente em `matchsession/chain_against.go`. Ainda faltam os testes automáticos de resistência na entrada e de equilíbrio do Tato. Ver `docs/dev/match/skill-tests.md`, contrato em `docs/dev/api/match-skill-tests.md`
- ✅ `app/api/` — HTTP handlers (unit tested with humatest)
- ✅ `app/game/` — WebSocket game server (Hub/Room/Client pattern); ChangeScene and EnqueueMasterAction messages; PersistTurnClose on turn close
- ✅ `application/` — Use cases migrated from domain/ (all features); ChangeSceneUC, EnqueueMasterActionUC added
