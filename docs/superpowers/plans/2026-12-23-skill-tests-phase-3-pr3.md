# Testes de perícia — fase 3, PR 3 — Plano da barra de frio

> Para agentes executores, usar Superpowers `executing-plans` ou `subagent-driven-development` e acompanhar as etapas com as caixas abaixo.

**Objetivo** — Cobrar o Congelando pelo tempo da história, da exposição ao aquecimento ou à morte, sem tirar Vida.

**Arquitetura** — O domínio de status calcula os intervalos. A sessão simula os degraus em ordem cronológica e aplica uma única vez a cobrança do PR 2. A sala guarda os resultados junto da marca do relógio, dos eventos e dos testes.

**Tecnologias** — Go 1.25, testing, WebSocket, Huma, PostgreSQL e goose.

**Referências** — [Card e rodapé](../../game/combate/efeitos-de-status.md#sobrevivência), [relógio](../../game/tempo.md#os-status-e-o-relógio), [spec, §§10, 13 e 16](../specs/2026-12-06-skill-tests-design.pt-br.md), [plano anterior](2026-12-19-skill-tests-phase-3-pr2.md) e [AGENTS.md](../../../AGENTS.md). Prevalece o card de 19/12 sobre a antiga família da Vida.

## Restrições gerais

**Resposta da PO em 22/12/2026** — L1 a L8 aprovadas integralmente. Em L7 o recuo pergunta só pela Vida. Gravar cada mudança automática da barra e dos degraus, cada entrada e saída de status e cada teste com o mesmo `tickId` da cobrança, inclusive dentro de um salto. O retorno integral do relógio junto com o Desfazer fica para outra sessão.

- Só o back, em worktree própria de main. Sem merge, sem trocar a branch principal. A fase 4 segue em paralelo.
- Identificadores e nomes de teste em inglês. Comentários, textos de interface e documentação em português. Contrato em camelCase.
- Reusar `charged_through`, `status_ticks`, `OriginAutomatic`, `SimulateCharge`, `ApplyCharge` e `WriteChargeTx`. Preservar a transação de cada comando, o reenvio de gravações pendentes e a ordem das travas do PR 2.
- TDD por tarefa, em pacote externo. Rodar o teste novo, conferir a falha esperada, implementar o mínimo, repetir até passar e refatorar. Atualizar o contrato junto da mudança correspondente.

## Decisões aprovadas pela PO

| ID | Lacuna e exemplo | Decisão |
|---|---|---|
| L1 | O card distingue a Tenacidade de entrada da do degrau 1. Qual é a CD inicial, quem pede e quando começa a barra? | O mestre pede Tenacidade com CD escolhida por ele pelo fluxo de testes existente. Na falha entra Congelando com barra 0. Aplicar diretamente significa que a entrada já foi resolvida. A primeira subida testa o degrau 1 contra 1. |
| L2 | O mestre pode aplicar já aquecendo. Com quanto frio e quais degraus? | Permitir informar barra e degrau iniciais ao aplicar. Exigir barra positiva ao começar aquecendo. Padrão no frio de 0 e 0. Nunca deduzir o degrau do valor da barra. |
| L3 | Ao trocar de intensidade ou direção, o que acontece ao intervalo incompleto e aos pontos já descidos? | Reiniciar o intervalo quando mudar o ritmo ou a direção. Manter a barra e o degrau. Ao voltar ao frio, zerar o progresso parcial de saída. Exemplo, descer 4, subir 1 e descer 1 ainda não tira um degrau. |
| L4 | Uma falha na primeira subida seguida de aquecimento zera a barra em uma descida. O que sai antes de completar cinco? | Ao zerar ou retirar Congelando à mão, retirar todos os efeitos restantes causados pelo frio. Lento e Tato saem juntos. Caído segue independente. |
| L5 | Como tratar efeitos iguais de outra causa, inclusive Tato já afetado só no equilíbrio, ou editados pelo mestre? | Manter uma entrada por chave e distinguir as causas. Aplicar apenas a contribuição ausente do frio, com um nível e sem penalidade. Preservar as demais faces, níveis e saídas. Remoção manual de um efeito do degrau vale até nova entrada nesse degrau. |
| L6 | Quem já estava inconsciente por outra causa conta as 30 subidas? E se aquecer por menos de cinco pontos ou o mestre desfizer a morte? | Contar só a partir da subida seguinte à chegada ao degrau 5, mesmo se já havia Inconsciente. Pausar ao aquecer, zerar ao sair do degrau ou desfazer a morte. Não acordar quem continua inconsciente por outra causa. |
| L7 | Em que ordem o frio entra no segundo com Cura e recuperações? Um salto pode matar sem perder Vida. Deve pedir confirmação? | Processar o frio depois das recuperações. Manter morte direta na rodada, pedir prévia também para salto letal por frio e pausar um segundo antes em tempo real. Manter o recuo do PR 2 restrito à Vida, inclusive em saltos mistos. |
| L8 | O contrato antigo aceita intensidade 10 por padrão. Como retomar personagens já congelando sem equivalência com a escala nova? | Migrar os ativos e as consequências pendentes para nível 1, barra e degrau 0, sem cobrança retroativa. Preservar os eventos históricos. Exigir escolha explícita em novos pedidos. |

## Foco da revisão

1. Um salto e vários avanços equivalentes produzem a mesma sequência de testes.
2. Reiniciar a sala no segundo 29 do frio extremo preserva o próximo ponto.
3. O aquecimento preserva efeitos de outra origem.
4. Confirmar uma prévia conserva os dados e uma morte por frio mantém a Vida.
5. Ver Inconsciente ou Morto não revela a terceiros a barra nem os testes escondidos.

## Tarefa 1 — Parâmetros e intervalos

- [x] Em `internal/domain/statuseffect/freezing_test.go`, escrever `TestFreezingInterval` com 600, 240, 120, 60 e 30 segundos no frio, 600, 240 e 120 aquecendo e intervalo próprio de Nen de 17 s. Em cada caso conferir o segundo anterior, o limite e o resto. Testar combinações inválidas e L1–L3.
- [x] Rodar `go test ./internal/domain/statuseffect -run Freezing` e confirmar a falha.
- [x] Criar `freezing.go` com a conta pura do intervalo. Ajustar `effect.go`, `normalize.go` e `piece.go` para guardar situação, progresso, degrau e contadores fora da perda de Vida. Separar parâmetros do mestre e estado calculado em `internal/app/wire/statuswire/` e `docs/dev/api/match-status-effects.md`.
- [x] Repetir o teste, conferir que passa e registrar o commit.

## Tarefa 2 — Escada na sessão

- [x] Em `internal/domain/match/matchsession/freezing_test.go`, escrever `TestFreezingCharge` com sucesso no primeiro ponto e cinco falhas seguintes. Esperar CDs 1 a 6, Tenacidade duas vezes, Energia, Resiliência, Força de Vontade e Vitalidade. Conferir vieses acumulados, toque isolado, Caído, 29 e 30 subidas posteriores sem rolar, Vida intacta e parada ao morrer.
- [x] Cobrir L4–L7, salto versus avanços separados e o exemplo do card em teste independente. Com barra 30 no degrau 5, Aquecido acorda em 20 minutos e zera em 120, sem testes.
- [x] Rodar `go test ./internal/domain/match/matchsession -run Freezing` e conferir a falha.
- [x] Integrar `freezing.go` ao laço de `charge.go`, às regras de unicidade de `statuseffect/set.go` e à morte de `death.go`. Usar testes automáticos com desfecho contra a barra após o incremento. Preservar leitores por teste e registrar a causa da morte.
- [x] Repetir até passar, atualizar `docs/dev/api/match-skill-tests.md` e registrar o commit.

## Tarefa 3 — Persistência e retomada

- [x] Criar `TestFreezingRoundTrip` em `internal/gateway/pg/clock/freezing_test.go`. Recarregar após 29 s, avançar 1 s e esperar um ponto e um teste. Cobrir falha transacional, repetição, L8 e recuo misto sem ressuscitar por engano.
- [x] Rodar `go test -tags=integration -p 1 ./internal/gateway/pg/... -run Freezing` e verificar a falha.
- [x] Acrescentar migração goose posterior à última de main em `migrations/`. Ajustar `internal/gateway/pg/{clock,statuseffect,statustick,skilltest}/` e `internal/domain/statustick/` conforme o estado aprovado. Persistir também frações de intervalo sem criar eventos visíveis por segundo.
- [x] Repetir a integração, verificar rollback e registrar o commit.

## Tarefa 4 — Sala, histórico e entrega

- [x] Em `internal/app/game/freezing_test.go` e `internal/app/api/match/freezing_test.go`, cobrir rodada, salto, cena, mapa, pausa, retomada, reconexão e histórico via handler real. Conferir projeções de mestre, dono e terceiro, confirmação sem nova rolagem e ausência de cobrança no encerramento.
- [x] Rodar `go test ./internal/app/game ./internal/app/api/match -run Freezing` e conferir a falha.
- [x] Ajustar `internal/app/game/{charge,clock,status_effects}.go` e `internal/application/match/history*.go`. Atualizar em `docs/dev/api/` os contratos `match-clock.md`, `match-history.md` e `match-combat-ws.md`. Repetir até passar.
- [x] Atualizar o card, a família Sobrevivência, as setas, o tempo e o TODO específico em `docs/game/combate/efeitos-de-status.md`, além de `docs/game/tempo.md`, `docs/dev/match/{status-effects,clock,skill-tests}.md` e `AGENTS.md`. Conferir `docs/documentation-map.yaml`.
- [x] Rodar `go test ./...`, integração PostgreSQL e `go vet ./...` também com tags integration e smoke. Validar o fluxo real WS e o histórico HTTP. Registrar o commit e abrir PR com evidências e limitações, sem merge.

## Registro da execução

As tarefas foram integradas em um commit de funcionalidade e uma correção de revisão, pois
o motor, a sala e a persistência compartilham as mesmas estruturas. Os testes de PostgreSQL
e histórico foram reunidos nas suítes existentes. O rebase em `bc185f20` incorporou o PR #138.

A revisão identificou duas regressões. Os testes agora conferem a ordem da recuperação do
Tato antes de uma nova entrada por frio e a preservação da cobrança feita durante um turno
aberto. A integração confirmou que o fechamento pode gravar apenas o evento anterior sem
sobrescrever o estado atual. O teste de falha no encerramento passou a aguardar a conexão do
dono antes de conferir a Vida recebida.

Passaram 66 pacotes de testes Go, 22 de integração PostgreSQL e as três variantes de vet.
O fluxo WebSocket e o histórico via Huma foram validados com os repositórios simulados.
A persistência foi verificada em banco isolado.
