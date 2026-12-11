# Causa do cancelamento por status no histórico — plano (2026-12-09)

**Origem:** pedido do dono na rodada de ajustes da F4 do front (PR #128 do React). Quando um status
tira uma ação da fila, o histórico deve dizer "Cancelada por atordoamento" (o status), e
"Cancelada por um status" quando o dono da ação não vê aquele status. Hoje o aviso ao vivo
(`action_cancelled.blockedBy`) traz a causa, mas o registro gravado (`cancelled_actions`) não, e o
`GET /history` mostra "Fulano cancelou" depois de recarregar.

**Sem spec separado:** a regra é a do aviso ao vivo, que já existe (`newCancelledNoticeLocked`,
`internal/app/game/status_effects.go`): o mestre recebe todos os tipos que derrubaram a ação; o
dono, só os que ele vê naquele instante (`statuseffect.Listed`).

## Global Constraints

- Código e títulos de teste em inglês; comentários, docs e mensagens de erro em português.
- Go idiomático, `testing` puro, table-driven, pacotes `_test` externos; integração com
  `//go:build integration` e `pgtest`; `go vet ./...` e `go vet -tags integration ./...` antes de
  commitar; `golangci-lint run` antes de concluir.
- Wire em camelCase.
- **Migração:** `migrations/20261211000000_cancelled_actions_blocked_by.sql`. Nasceu como
  `20261207000000`, antes da `20261208000000_skill_tests.sql` do PR #121, para entrar antes dele; o #121
  foi mergeado primeiro (2026-12-10), então a data passou para depois da dele (2026-12-11) — senão o goose
  recusa a migração em banco que já rodou a 1208. Como ela é `IF NOT EXISTS`, um banco que já recebeu a
  1207 (o local, com `-allow-missing`) roda a 1211 sem efeito. Padrão das migrações da casa (BEGIN/COMMIT dentro de
  StatementBegin, `IF NOT EXISTS`, Down que desfaz).
- Gravação segue a regra da casa: o registro é montado no instante, sob `r.mu`, e gravado fora de
  turno na hora ou com o fechamento do turno aberto (nada muda nisso).
- A causa é fixada **no instante do cancelamento**: uma revelação posterior não muda o que o dono
  vê no histórico (mesma escolha de `skill_test_viewers`).

## Task 1 — Gravar e mandar a causa (back)

1. **Migração** `20261211000000_cancelled_actions_blocked_by.sql`: em `cancelled_actions`, duas
   colunas `blocked_by TEXT[]` e `blocked_by_owner TEXT[]`, ambas NULL quando o cancelamento não foi
   por status (cancel_action do próprio jogador/mestre). Comentário no SQL dizendo isso. Down remove.
2. **Domínio** `internal/domain/cancelledaction/record.go`: `Record` ganha a causa, por exemplo
   `Blocked *BlockedBy` com `All []string` (o que o mestre vê: todos os tipos) e `Owner []string`
   (os que o dono via no instante; pode ser vazio). `nil` = não foi status.
3. **Sala** (`internal/app/game/`): os caminhos que cancelam por status passam a causa ao registro:
   - status aplicado/editado (`dropRefusedLocked`/`holdCancelledActionsLocked` em
     `status_effects.go`): a causa é a do `cancelledNotice` (`master` → `All`, `ownerKinds` →
     `Owner`); monte o aviso antes de segurar o registro, ou passe os tipos — sem duplicar a regra
     de `newCancelledNoticeLocked`.
   - morte no fechamento (`recordDeathsLocked` → `holdCancelledActionInLocked`): a causa é
     `dead` (`All`), e `Owner` pela mesma regra de visão.
   - `cancel_action` do jogador/mestre: sem causa (nil), como hoje.
   - **Ao vivo:** `ActionCancelledPayload` ganha `ByStatus bool` (`json:"byStatus,omitempty"`),
     `true` nos avisos de status e de morte, para o mestre e para o dono — inclusive quando
     `blockedBy` do dono sai vazio (é assim que o front diz "Cancelada por um status").
4. **Gateway** `internal/gateway/pg/cancelledaction/repository.go`: Insert e ListByMatch com as duas
   colunas (NULL ↔ nil; array vazio do dono é `{}`, não NULL, quando a causa existe). Teste de
   integração: ida e volta com causa, sem causa, e com `Owner` vazio.
5. **Histórico** (`internal/application/match/get_match_history.go`, `cancelledActionFor`, e o
   tipo `HistoryCancelledAction`; o DTO/handler em `internal/app/api/match/get_match_history.go`):
   `byStatus: true` quando houve causa; `blockedBy`: `All` para o mestre, `Owner` para o dono
   (omitido quando vazio). Atualize o golden (`testdata/history_golden.json`) se existir caso de
   cancelada.
6. **Testes:** unidade no caso de uso do histórico (mestre vê todos; dono vê só os seus; dono com
   lista vazia recebe `byStatus` sem `blockedBy`; cancel_action comum sem nenhum dos dois); e2e da
   sala (`status_block_e2e_test.go` ou vizinho): Atordoado cancela uma ação → `action_cancelled`
   com `byStatus` e o registro com a causa; um status que o dono não vê → `byStatus` sem
   `blockedBy` para ele; morte → `dead`.
7. **Contrato:** `docs/dev/api/match-history.md` (o `actionCancelled` com `byStatus`/`blockedBy`,
   quem vê o quê, que a causa é a do instante) e `docs/dev/api/match-status-effects.md` (ou onde
   `action_cancelled.blockedBy` está documentado: o `byStatus`). Doc de desenho
   `docs/dev/match/status-effects.md`, uma linha. `documentation-map.yaml` se surgir arquivo novo.
   Atualize o trecho do `AGENTS.md`/`domain-map` só se ficar falso.

## Task 2 — Front (React, branch `feat/status-effects-apply-f4`)

Depois do back. Ler `byStatus`/`blockedBy` do `actionCancelled` do histórico; a linha diz
"Cancelada por X e Y: ação" com os tipos, "Cancelada por um status: ação" com `byStatus` sem
tipos; o mapa ao vivo (`cancelCauses`) continua só como ponte até o histórico rebuscar (e passa a
guardar `byStatus`). `ActionCancelledPayload.byStatus?`. Doc `docs/dev/match/status-aplicar.md` e
a decisão 31 das notas atualizadas (a lacuna do back deixa de existir).
