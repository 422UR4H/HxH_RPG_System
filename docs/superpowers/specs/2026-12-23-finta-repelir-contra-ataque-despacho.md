# Despacho: o código da finta, do repelir sem patamar e do contra-ataque (PO, 2026-12-23)

As regras foram fechadas pelo dono em 2026-12-22/23 e estão nas páginas vivas (PR #144). **O código
ainda segue as regras antigas.** Esta sessão implementa no back (Go). O front vem depois, em outra
sessão, a partir dos contratos que você atualizar.

## Leia antes (regras vivas)

Leia na sua worktree, criada de `origin/main` depois do merge do #143 e do #144. Se o #144 ainda não
estiver no main, leia nestes caminhos absolutos (worktree da PO, branch `docs/finta-refinement`):

- `/home/azzurah/Documentos/HxH_RPG_Environment_Project/System_X_System_Project/System_X_System/.worktrees/po-status-docs/docs/game/testes.md`:
  "A finta" e "O patamar do 10"; no rodapé 🔧, os TODOs da finta, da Guarda aberta da corrente e da
  ação composta.
- `/home/azzurah/Documentos/HxH_RPG_Environment_Project/System_X_System_Project/System_X_System/.worktrees/po-status-docs/docs/game/combate/reacoes.md`:
  "Repelir" (o bônus e a penalidade) e "Contra-atacar"; no rodapé 🔧, os TODOs do bônus do repelir,
  do contra-ataque e do painel do front.
- `/home/azzurah/Documentos/HxH_RPG_Environment_Project/System_X_System_Project/System_X_System/.worktrees/po-status-docs/docs/game/combate/barra-de-acao.md`:
  a economia da barra (a finta paga como qualquer ação; a média do round).

A regra viva vale sobre qualquer spec antigo de `docs/superpowers/`.

## Escopo

1. **O repelir sem o patamar do 10** (`reacoes.md`, "Repelir"). O dano segue o teste contra o acerto.
   O bônus ou a penalidade é a diferença menos a perda de velocidade. A velocidade de quem repele é a
   da ação que o repelir consumiu da fila (sem rolar outra); sem ação na fila, rola Ligeireza. O golpe
   que entra não dá penalidade.
2. **A Guarda aberta da corrente só quando o corpo se compromete**, e **o contra-ataque**
   (`testes.md`, "O patamar do 10"; `reacoes.md`, "Contra-atacar"). O contra-ataque é uma reação nova.
   O atacante reage a ele com as limitações da Guarda aberta, o que hoje não existe (uma reação a uma
   reação).
3. **A finta** (`testes.md`, "A finta"). Ela vira uma ação própria. A velocidade dela é o teste de
   Finta, e ela rola um acerto falso. A ação seguinte entra logo depois, com o atraso. A diferença
   contra a Visão vai para o golpe de verdade. Ela tem a corrente de fintas e a falha por 10 ou mais.

**Fora deste trabalho:** a Guarda aberta na percepção (entra com a fase 5), o front, a Stamina, a
"finta do basquete" e o crítico perceptível pelo alvo.

## Como trabalhar

1. Crie uma worktree e uma branch `feat/` a partir de `origin/main`. **Não troque a branch do
   checkout principal** (outras sessões o usam) e não mexa nas worktrees de outras sessões.
2. **Escreva o plano primeiro**, em `docs/superpowers/plans/2026-12-23-…`, com estas duas partes:
   - **O corte em PRs.** Sugestão: 1, 2 e 3 nesta ordem, um PR cada. O contra-ataque depende da troca
     repelir ↔ ataque, e a finta é o maior dos três.
   - **As lacunas de regra** (L1, L2…), cada uma com a sua recomendação.

   **Pare e devolva as lacunas ao dono antes de escrever código.** Ele as leva à PO. As decisões
   técnicas são suas, com o porquê no plano.
3. Implemente com TDD e `superpowers:subagent-driven-development`. Atualize os docs vivos no mesmo PR:
   - tire os TODOs dos rodapés que ficarem feitos;
   - atualize `docs/dev/` e os contratos (`match-combat-ws.md`, `match-skill-tests.md`,
     `match-history.md`, conforme couber);
   - atualize `docs/documentation-map.yaml`.

   O contrato precisa dizer ao front o que ele vai precisar: quando a opção de contra-atacar aparece,
   e a configuração do golpe pronta ao transformar um repelir em ataque e vice-versa.
4. **Entrega:** siga o CLAUDE.md da raiz do projeto (o ritual de prova).
   - Prove numa partida real com `go run ./cmd/devseed`.
   - Abra o PR dizendo o que verificou e o que não conseguiu.
   - Rode `./dev-checkout.sh` se sobrar algo para o dono validar.
   - **Nunca faça merge.** Adicione os arquivos pelo nome.
   - Código em inglês; comentários, mensagens ao usuário e docs em português.
   - Depois de editar `docs/game`, rode `go test ./internal/application/rules/`.
5. Dê uma estimativa de tempo ao despachar subagentes longos.

## Pistas no código (confira, podem ter mudado)

- `action_mapper.go`: toda ação que cobra a barra de ação recebe `Speed` rolada com Legerity. O
  repelir rola duas vezes (`Repel.RollCheck` e a velocidade).
- `turn_resolver.go`: `TODO(finta)`; `feint_perceived` (hoje a finta só decide quem a vê).
- `matchsession/duel_modifiers.go`, `ModifierLedger.Act`, `match.OwnActOf` (`own_act.go`): o bônus do
  repelir, o seu uso e a sua perda.
- `keepsQueuedIntent` / `sameBlowAsQueued`: o ataque da fila que vira repelir sem desvantagem. O
  contra-ataque é o caminho inverso.
- `skilltest.Chain` / `Walk`: a corrente, a queda por 10 ou mais e a Guarda posta pela corrente.
