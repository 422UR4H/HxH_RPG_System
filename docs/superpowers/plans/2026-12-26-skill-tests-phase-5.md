# Fase 5 dos testes de perícia — plano de implementação do back

> Para agentes executores, usar `superpowers:executing-plans` ou `superpowers:subagent-driven-development` por tarefa. Marcar os passos com `- [ ]` durante a execução.

**Objetivo** — O mestre recebe o resultado de cada observador, decide o que contar e controla quem acompanha o personagem e suas barras. Cada jogador reencontra no histórico somente aquilo a que tem direito.

**Estado** — Respostas da PO incorporadas em 26/12/2026. Os seis cortes foram implementados em pilha. Base `origin/main` em `f6e96430` (#145–#147). Executar os testes de cada corte com as decisões abaixo.

**Arquitetura** — A sessão resolve testes e regras por ficha. A sala fornece geometria, traduz ficha em jogador, registra os leitores no instante do fato e projeta por destinatário. O histórico usa esses registros e as revelações, sem consultar o mapa atual.

**Tecnologia** — Go 1.25, PostgreSQL, goose, pgx, REST/Huma, WebSocket.

**Fontes em ordem de autoridade**

1. [Efeitos de status](../../game/combate/efeitos-de-status.md), [Testes](../../game/testes.md), [Reações](../../game/combate/reacoes.md#contra-atacar), [O mestre](../../game/combate/o-mestre.md) e [Paredes](../../game/combate/paredes.md#visão).
2. [Testes no motor, D3 e fase 5](../../dev/match/skill-tests.md), [Status](../../dev/match/status-effects.md), [Motor](../../dev/match/combat-engine.md). Contratos de [testes](../../dev/api/match-skill-tests.md), [status](../../dev/api/match-status-effects.md), [histórico](../../dev/api/match-history.md) e [combate](../../dev/api/match-combat-ws.md).
3. Motivação nas specs de [testes, §§4.4, 10.4, 11 e 12](../specs/2026-12-06-skill-tests-design.pt-br.md) e [status, §16.3, itens 24–25](../specs/2026-11-15-status-effects-design.pt-br.md). Não editar as specs.

## Restrições gerais

- Só back. Manter a worktree `.worktrees/skill-tests-phase5`, branch inicial `feat/skill-tests-phase5`. Não trocar a branch do checkout principal, nem por script. Nunca fazer merge.
- Ficam de fora o redesenho do movimento, os modos de segredo em discussão e a regra geral das ações de quem só está na névoa. Usar as regras atuais onde bastam. L7, L11 e L13 isolam dependências. Nenhum novo modo geral, nem revelação individual do passado.
- Um teste por ocorrência. A sessão produz dados uma vez, com a fonte de rolagem existente. Recalcular, editar e reconectar nunca sorteiam novamente os mesmos dados. Viés no passivo compara a rolagem ao valor base. Falha automática dispensa dados.
- Código e nomes de teste em inglês. Comentários, erros e documentação em português. Wire em camelCase. Preservar autenticação, travas da sala e a transação do fechamento.

## Foco de revisão

1. A ação pedida saiu antes do comando ou sai em consequência do fechamento. Uma recusa não pode cobrar o turno (PR 1).
2. Parede, distância e posição ausente geram a mesma experiência para quem não vê o atacante, inclusive ao forjar o envio (PR 3).
3. Dois alvos escondidos na mesma ação têm leitores e instantes diferentes. Revelar um não abre o outro (PR 2).
4. Um movimento interrompido, uma edição e uma reconexão não fabricam novas tentativas nem entregam a origem de uma peça oculta (PRs 4–5).
5. Um observador perde a visão enquanto chega um ajuste de barra. Nenhuma atualização posterior entrega dados privados (PR 6).

## Decisões da PO em 26/12/2026 e casos de teste

**L1.** Intenção explícita pela fila e pelas barras, sem exceção. PJ e NPC podem tentar de novo mesmo parados, gastando uma ação de teste. Junto do movimento, uma única Furtividade sem custo adicional.

**L2.** A CD é o total final da Furtividade com ajustes e crítico, sem CD artificial nem margem para a corrente. O pior também substitui o anterior. Falha automática expõe. Edição aberta conserva dados dos observadores e liberações já dadas pelo mestre.

**L3.** Renovar na chegada de cada deslocamento real, inclusive fuga frustrada que moveu a peça e empurrão (um nível de desvantagem na Furtividade, editável). Não renovar por trecho, cauda futura da corrida, movimento pulado, finta, ajuste administrativo, troca de mapa ou repetição do envio.

**L4.** Cada nova Furtividade reinicia as liberações. Mostrar a todos mantém o efeito. Ataque à distância mantém por padrão. Na abertura do corpo a corpo, testar cada alvo passivamente contra a CD vigente com L6 e retirar Escondido para todos. Sucesso permite todas as reações cabíveis, inclusive contra-ataque. Surpresa por falha restringe à reação padrão nesse golpe. Mestre pode manter ou tirar em qualquer caso. Deixar TODO no rodapé para tipos de arma e dano.

**L5.** Manter Escondido manual sem fabricar CD. A CD persiste na partida e não atravessa partidas com a ficha. Sem CD o mestre arbitra até nova Furtividade. A lista manual também recomeça.

**L6.** Testar por ficha, inclusive NPCs e desconectados, exceto o próprio escondido. Uma casa vale um metro. Até uma casa o acréscimo é zero. Multiplicar o piso de log2 das casas por 2/3/4/6 para Visão/Audição/Olfato/Tato preempção. Parede bloqueia Visão e acrescenta respectivamente 10/5/10 aos demais. Sem limite fixo. Ajustes por partida. Sem visão da casa escolher sozinho o melhor sentido restante. Usar a sobra após os ajustes. Testar 0, 1, 2–3, 4–7, 8–15 e 16. Documentar Gon com Olfato 50 contra Killua 45 (2 m CD 49, 4 m CD 53), Tato 40 contra 35 (1 m sobra 5, 2 m CD 41) e Leorio com Visão 40 contra 30 a 16 m (CD 38).

**L7.** Ação repetível de procurar com ficha e sentido, sem id do escondido, ou pedido direto do mestre. Uma rolagem por ficha contra todas as CDs elegíveis pela L6. Quem vê o observador vê a ação. Resultado secreto. Mesma resposta e custo sem candidatos.

**L8.** Visão padrão, troca por ficha e preenchimento do mestre pelo melhor valor efetivo após ajustes, distância e parede, excluindo anulados. Empate por menor desvantagem e depois Visão, Audição, Olfato e Tato preempção. Só esses localizam. Equilíbrio participa da Guarda aberta, toque e Paladar não. Incluir texto do dono em pericias.md após Sentido.

**L9.** Sugestão só ao mestre, inclusive em 15+. Padrão 0/5/10/15, cortes crescentes com zero fixo, guardados por partida. Pista pronta fica para o front.

**L10.** Permissão por jogador através de qualquer ficha sua. NPC com mestre. Somar escolhidos, revogar dali em diante ou mostrar a todos inclusive novos jogadores. Libera o personagem e o ícone Escondido, sem abrir outros status ou barras.

**L11.** Fixar ação na abertura, alvo na primeira inclusão e reação na abertura ou fechamento se nunca abriu, inclusive na reconexão e liquidação. Furtividade da tentativa só ao mestre e ao dono quando abre. Percepção secreta sem revelação de teste pelo endpoint de status.

**L12.** Preservar regra da última lista para status comuns. Percepção não abre passado nem do ícone. Só revelação pública pelo mestre. Proteger holderId e controllerId de escondidos com a percepção no evento. No legado sem prova, ocultar de terceiros até revelação. Não vazar por cards.

**L13.** Exigir visão da peça para contra-atacar. Escondido, névoa e ocultação manual produzem a mesma ausência de oferta e a mesma recusa antes de medir alcance. Suspender golpe já pago sem perder dados nem custo e reavaliar na volta. No corpo a corpo das sombras, quem passou vê o atacante e pode contra-atacar.

**L14.** Id ausente falha sem qualquer efeito. Se o próprio fechamento cancelar a ação válida por morte, atordoamento ou Preso, sucesso com fechamento e cancelamento anunciado, sem abrir substituta nem fechar o round.

**L15.** Dono e mestre veem as barras. Mestre revela por personagem e pode mostrar todos os PJs a todos. NPC individual, todos os NPCs fora. Vida e Stamina juntas, Aura substitui Stamina quando existe na pilha revelada. Mostrar variação a quem vê a barra. Fora da visão guardar último valor. Vida da parede continua para todos.

**L16.** Persistir durante a partida, inclusive reconexão, cena e mapa. Atalho cobre futuros PJs. Revogar apaga imediatamente para quem perdeu, inclusive fora de visão.

## Execução e verificações

A ordem de entrega foi 1 → 3 → 4 → 2 → 6 → 5. A tarefa 3 preservou a interface
dos registros de visibilidade necessária para a 2. A projeção das barras usa a mesma
consulta de visão e pôde anteceder a produção das tentativas. A ordem das migrações
segue a dos PRs. Os nomes de arquivos e testes abaixo são os do planejamento.

| Corte | Branch e entrega |
|---|---|
| 1 | `feat/skill-tests-phase5`, [#148](https://github.com/422UR4H/HxH_RPG_System/pull/148) |
| 3 | `feat/phase5-sight`, [#149](https://github.com/422UR4H/HxH_RPG_System/pull/149) |
| 4 | `feat/phase5-rules`, [#150](https://github.com/422UR4H/HxH_RPG_System/pull/150) |
| 2 | `feat/phase5-viewers`, [#151](https://github.com/422UR4H/HxH_RPG_System/pull/151) |
| 6 | `feat/phase5-vitals`, [#152](https://github.com/422UR4H/HxH_RPG_System/pull/152) |
| 5 | `feat/phase5-perception`, sobre `feat/phase5-vitals` |

Os nomes definitivos são `perception_observations` e `perception_grants` para as
tentativas e as concessões. A intenção também viaja com as ações canceladas.
Os testes de abertura e de fechamento estão em `stealth_e2e_test.go` e
`ambush_e2e_test.go`. Além dos casos da PO, a revisão gerou regressões para
reaplicação do efeito, revogação depois de uma falha de gravação, reação com
corrente fechada sem abertura e remoção de Escondido no turno da tentativa.

Cada PR descreve a mesa exercitada e separa o que foi coberto pelos testes
automatizados. O roteiro de mesa ao fim é a proposta inicial de cenários.
Ficam fora o front, os modos de segredo em discussão, a regra geral das ações na
névoa, a configuração coletiva de NPCs e o redesenho do movimento.

## Desenho do banco proposto

Seguir D3 de `docs/dev/match/skill-tests.md`. Tabelas irmãs mantêm chaves estrangeiras reais e permitem buscar por jogador sem varrer JSON. Um registro por personagem protegido evita copiar toda a mesa para cada ação pública. Uma lista vazia precisa de um registro pai, pois ausência de restrição e ausência de leitores têm significados opostos.

| Relação proposta | Chave e conteúdo |
|---|---|
| `action_concealments` | PK (action_uuid, character_uuid), partida, efeito, instante efetivo, marca de revelação. Abrange ator, alvos e reator. Guardar `targetedAt` para alvo tardio. |
| `action_viewers` | FK para o par acima, PK (action_uuid, character_uuid, player_uuid), match_uuid, granted_at. Nenhuma linha com pai restrito significa só mestre e dono. |
| `status_event_viewers` | PK (event_uuid, player_uuid), match_uuid, granted_at para visão efetiva, campos independentes para lista resolvida, bloqueio por efeito e percepção de referências. Uma linha só de bloqueio não concede acesso. |
| `status_effect_viewers` | PK (effect_uuid, player_uuid) para jogadores explícitos da ficha ativa. Preservar no pai os modos padrão, público, dono e selecionados, inclusive selecionados vazio. |
| `perception_grants` e `vital_grants` | Separar destinatários atuais por partida e sujeito, com instante e modo de concessão. Percepção aponta para a tentativa vigente. Barras apontam para a ficha. O modo todos não exige inserir cada jogador. |

- FK de leitores para `users`, de eventos para `status_effect_events`, das ações para `actions`, de partida para `matches`. Vincular partida e pai na escrita. A ficha ativa não tem partida única. Identificadores históricos de efeito precisam sobreviver à remoção da instância ativa. Não criar cascata que apague história ou transforme restrição em acesso público.
- Índices inversos (match_uuid, player_uuid, id do fato), (player_uuid, effect_uuid) para a ficha global, (effect_uuid, instante) para o corte da revelação e índices nas demais FKs e filtros. Consultar em lote, sem multiplicar ações pelo número de leitores. Verificar planos com `EXPLAIN (ANALYZE, BUFFERS)` em base descartável com muitas ações públicas e poucas protegidas.
- Migrar `actions.hidden_from`, `character_status_effects.audience`, `status_effect_events.listing`, `views`, `hidden_from`, `snapshot.audience` e `snapshot.holderViewers`. Manter os modos, a lista original explícita e a lista resolvida distinguíveis, inclusive ausência versus vazio. Preservar o último evento por `seq`. Usar o instante do fato como prova de acesso legado, sem inventar uma data de concessão anterior. Abortar a migração em dado ambíguo ou ilegível e identificar a linha. Nunca converter erro em público.
- Inventariar separadamente `actions.move_views`, `master_actions.views`, vereditos de pouso e os campos de oposição e consequência em `skilltest/codec.go`. Preservar as projeções parciais de movimento e as instruções de efeitos futuros. Leitores efetivos ainda embutidos devem ganhar relações próprias com o mesmo critério. Não usar um booleano de presença para substituir o que foi visto do trajeto. Manter `skill_test_viewers`, `ViewFor`, `SeesInHistory` e a audiência específica da finta.
- Revelação REST continua pública, pelo último instante do efeito, inclusive entre partidas como hoje, sem push. Marcar como público somente o fato ou personagem coberto, depois apagar seus leitores redundantes na mesma transação. Preservar âncora, outras restrições, última lista usada por outros eventos e bloqueio por outro efeito. Revelar Escondido não revela o conteúdo de outro status privado. Tratar também gravação tardia de turno já coberto, com a mesma regra de corte e compactação idempotente. Testar as duas ordens concorrentes. Não compactar testes secretos.

## Corte em PRs e execução

Ordem proposta para empilhar sobre a base indicada. PR 1 é independente. PR 2 estabelece a persistência. PR 3 usa os registros por jogador. PR 4 introduz as regras de teste. PR 5 liga essas regras à mesa. PR 6 usa a projeção comum. Cada PR deve funcionar isoladamente sobre seu antecessor. Os nomes de novos arquivos e mensagens abaixo são propostas técnicas.

### Task 1 — Antecipação atômica (L14)

- [x] Escrever `TestPullMissingActionKeepsOpenTurn` em `internal/domain/match/matchsession/match_session_test.go` e regressão em `internal/domain/match/service/round_orchestrator_test.go`. Cancelar ou consumir uma pendente, puxar o id e comparar turno, fila, HP, preços, modificadores, dados e relógio. Reproduzir a falha com `go test ./internal/domain/match/... -run Pull`.
- [x] Em `match_session.go`, validar existência, dependências e finta antes de `closeOpenTurn`. Em `round_orchestrator.go`, não fechar antes de garantir extração. Respeitar L14 quando o próprio fechamento eliminar a ação. Calcular preço e prioridade após fechamento válido, antes da extração. Testar morte, atordoamento, Preso e sucesso fora de ordem.
- [x] Em `internal/application/match/pull_action_test.go`, substituir a expectativa de `TestPullActionUC_ClosedTurnSurvivesAPullFailure` por `ErrActionNotFound`, resultado nulo e turno intacto. Preservar `TestE2E_AFailedPullFreezesNoPrice` e `TestDuelModifiers_PullOpensWithTheBonusBornInTheTurnItCloses`. Em `internal/application/match/pull_action.go` e `internal/app/game/room.go`, testar primeiro e retirar a transição parcial junto do erro. No WS, apenas o erro volta ao mestre na recusa. Conferir drenagem de correntes, idade da resolução, relógio, barras, persistência e ausência de anúncios. Exercitar o próximo fechamento real uma única vez em `combat_close_e2e_test.go`.
- [x] Atualizar `match-combat-ws.md` (§pull_action e barras), motor e regra do mestre. Validar e commitar conforme o roteiro final.

### Task 2 — Relações de visibilidade e revelação (L11–L12)

- [x] Antes do SQL, criar casos reais em `internal/gateway/pg/{round/round_integration_test.go,statuseffect/statuseffect_integration_test.go}`. Popular banco descartável na versão anterior, migrar e comparar leituras do mestre, dono, incluído, excluído e recém-chegado. Cobrir lista vazia, dono, todos, alvo tardio, reação nunca aberta, dois efeitos, evento sem âncora visível, edição em outra partida e falha transacional.
- [x] Criar migrações goose em `migrations/` posteriores à última da base. Expandir, preencher e conferir cardinalidades e equivalência antes de remover colunas. Separar remoção se a implantação exigir convivência. Testar ida e volta sem ampliar acesso. Adaptar `round/{persist_turn_close,find_match_history}.go`, `actioncodec/hidden_from.go` e `statuseffect/{repository,events,reveals}.go` conforme o desenho. Usar timestamps Go em µs nas novas escritas.
- [x] Provar `TestRevealCompactsOnlyCoveredSubjects` antes de compactar. Preservar `concealedBy`, alvo incluído depois da revelação, revelação repetida e escrita atrasada. Em `internal/domain/statuseffect/{event,hidden_record}.go` e `internal/application/match/get_match_history.go`, manter o corte temporal, testar referências manuais de L12 e impedir reentrada de ids pelo índice `characters`. Validar REST com `internal/app/api/match/reveal_status_effect_history_test.go`.
- [x] Atualizar D3, status, histórico, contratos e mapa. Rodar integração serial, validar e commitar.

### Task 3 — Abertura, reconexão e contra-ataque (L10–L13)

- [x] Em `internal/app/game/counterattack_hidden_test.go`, comparar mensagens para a mesma brecha com atacante adjacente, distante, atrás de parede e sem posição. Repetir no envio direto, troca de arma, edição, suspensão, reconexão e mudança de visão. Comparar também resposta, barras, ids, configuração preparada e mensagens adicionais. Fazer falhar antes da correção.
- [x] Em `internal/app/game/{sight,counterattack,room,turn_writes,status_anchor}.go`, separar percepção registrada da visão atual da peça. Usar a mesma autorização na oferta e no envio sob a trava, inclusive para a referência opaca. Em `internal/domain/match/matchsession/counterattack.go`, aplicar L13 sem enfraquecer `strikeReach` nem perder respostas pagas. Testar o caminho visível, mestre, dois golpes, finta e conversão repelir ↔ contra-ataque.
- [x] Em `hidden_actor_e2e_test.go` e `status_history_e2e_test.go`, cruzar abertura, edição de alvo, reação trocada e retorno no meio do turno com o histórico. Proteger mapa, cards de NPC, barras de round, status, correntes, margens, movimentos e contagem anônima de acertos. Manter os contratos distintos do turno reduzido ao vivo e do turno omitido no histórico.
- [x] Atualizar motor, contratos de combate e histórico, regra e TODO em `reacoes.md`. Validar e commitar.

### Task 4 — Guarda aberta e cálculo de percepção (L2, L6, L8–L9)

- [x] Escrever `TestOpenGuardPerception` em `internal/domain/statuseffect/roll_effect_test.go`. Esperar viés −1 em Vision, Hearing, Smell e Tact preemption/balance, zero em Tact touch, face vazia e Taste. Em `piece.go` e `roll_effect.go`, aplicar pela regra comum. Cobrir soma, cancelamento, sentido anulado, finta, lote, corrente, escape sem duplicação e passivo com dados reutilizados. Não alterar os critérios de publicidade ou de queda corporal do Tato.
- [x] Em `internal/domain/skilltest/perception_test.go`, testar margens −1, 0, 4, 5, 9, 10, 14 e 15. Em `perception.go`, implementar `PerceptionGrade(margin int, cuts [3]int) Grade`. Resultados em ordem são nenhum, presença, direção, direção e distância mais precisas, localização exata. Testar cortes inválidos, falha automática sem grau, empate e seleção por ficha sem consumir dados.
- [x] Em `internal/domain/match/matchsession/perception.go` com testes próprios, produzir comparações secretas usando `skilltest.Check`, `RollEffectOf` e a fonte existente. Aplicar a tabela e os exemplos L6, as configurações por partida, o texto sobre preempção, Visão padrão, troca e preenchimento por ficha antes de resolver. Testar ausência de candidato e que recalcular não consome dados já produzidos.
- [x] Atualizar `testes.md`, Guarda aberta e TODO, docs de testes e status e seus contratos. Validar e commitar.

### Task 5 — Furtividade, busca e concessões (L1–L12)

- [x] Em `matchsession/{chain_happen,perception}.go` e testes, modelar a tentativa por efeito e ocorrência, o último total e o vínculo das comparações com a tentativa. Provar que somente a abertura efetiva substitui a CD, mesmo pior. Cobrir os dois tipos de ataque, surpresa e intervenção do mestre conforme L4. Testar empurrão com desvantagem, fuga frustrada com movimento, repetição parado, movimento suprimido, fuga, ação combinada, edição e fim do efeito. Bloquear decisão do mestre para tentativa superada.
- [x] Em `internal/application/match/perception.go` e `internal/app/game/{perception,skill_tests,chain,room,message}.go`, testar autorização e entrada antes de ligar a sessão. Calcular candidatos por ficha, sem usar a visão agregada do jogador nem filtrar pela própria invisibilidade que está sendo testada. Integrar com `applyOpenedMove` e `applyClosedEscapes` antes de emitir posições. Nenhuma nova tentativa por round ou reconexão.
- [x] Propor `search` na ação do jogador, pedido do mestre com seleção de sentido, `perception` no estado privado do mestre e `set_perception_viewers` com identificação da tentativa e seleção de jogadores ou todos. Reusar a edição do efeito quando a semântica coincidir. Testar mestre, dono, terceiro e NPC, alvo inexistente, busca vazia e jogador de outra partida. Não enviar sugestão, quantidade de testes, CD ou resultado secreto ao jogador. Entregar a Furtividade ao dono somente na abertura.
- [x] Em `internal/gateway/pg/{skilltest,statuseffect,round}`, testar antes de persistir tentativa, comparações e concessões. Respeitar a restrição de origem de `skill_tests` (automático tem uma âncora entre lote, ação e tick). Para ocorrência independente, criar âncora própria tipada e ajustar a restrição por migração se necessário. Reidratar sem rolar. Testar turno aberto, fora de turno, falha e próxima escrita, fim de partida e desfazer do efeito no turno.
- [x] Em `internal/app/game/perception_e2e_test.go`, verificar escolhido, excluído e todos em WS, retorno e histórico antes/depois de liberar, revogar e revelar. Atualizar os quatro contratos, docs de testes, status, motor, capítulo do mestre, regra de Escondido e rodapés. Validar e commitar.

### Task 6 — Vida e Stamina compartilhadas (L15–L16)

- [x] Em `internal/app/game/vitals_e2e_test.go` e testes da sessão, testar `set_vital_viewers` só do mestre, por ficha ou atalho de PJs. Recusar seleção inválida integralmente. Testar dois PJs, dois NPCs, revogação, zero, HP negativo, Aura desbloqueada e reconexão. Integrar a persistência e reidratação com testes de gateway.
- [x] Em `internal/app/game/{vitals,sight,room,message}.go`, usar uma projeção comum no estado inicial, atualizações e `broadcastHpChanges`. Testar ajuste, dano, recuperação, relógio, mudança de visão durante envio e retorno. Aura substitui SP para terceiros quando existe. Sem requestId ou informação de NPC inacessível. Testar PJ novo, parede e revogação fora da visão. Não confundir com `bars_updated` do round.
- [x] Atualizar contratos de status e combate, docs de status, capítulo do mestre e TODO de barras. Validar e commitar.

## Roteiro obrigatório por tarefa e PR

- [x] Reexecutar `python3 codex-scope.py` na raiz para os caminhos concretos. TDD por camada conforme `.github/instructions/integration-tests.instructions.md`. Para cada caso acima, rodar `go test ./<pacote> -run <Teste>`, observar a falha esperada, implementar o mínimo e repetir até passar. Domínio puro, UCs com mocks manuais, HTTP com humatest e WS com sala real. Gateway desde o primeiro teste com PostgreSQL isolado, tag integration e `pgtest.TruncateAll` por subteste.
- [x] Após tarefa em `internal/`, executar `go vet -tags=integration ./internal/gateway/pg/...`. Após mudança de gateway, executar também a integração completa em série. Conferir `Close` nos testes com errcheck.
- [x] Atualizar `docs/documentation-map.yaml` e os documentos vivos no mesmo PR. Registrar cada borda decidida em `docs/game`, inclusive exemplos e limites. Corrigir comentários e TODOs diretamente superados, preservando os demais. Conferir referências em AGENTS e instruções que ainda descrevem o armazenamento anterior.
- [x] Antes de cada PR, exigir saída zero dos comandos abaixo. Em mudança ampla de wire, incluir `go vet -tags smoke ./...`. Usar banco de teste dedicado, separado da mesa e da outra sessão.

```bash
go vet ./...
go vet -tags integration ./...
go test ./...
golangci-lint run
go test -tags=integration -p 1 ./internal/gateway/pg/...
```

- [x] Jogar pelo back da worktree e relatar as limitações em cada PR conforme [seed](../../dev/seed.md), com API e game em portas livres e base local isolada. Executar `go run ./cmd/devseed` com `-api`, `-ws` e `-suffix` próprios. Conectar mestre e os dois jogadores por WS e consultar REST como os três.

Cenários de referência para a mesa e a automação. O PR 1 repete id cancelado. PR 2 revela um de dois ocultos. PR 3 compara perto, longe e parede. PR 4 verifica Guarda aberta. PR 5 esconde, move, procura, libera a um e a todos, reconecta e revela o passado. PR 6 compartilha PJs e um NPC, altera Vida e Stamina, perde e recupera visão.
- [x] Conferir `git diff --check`, adicionar arquivos por nome, revisar o índice e commitar por entrega testada. Abrir PR contra a base correta com evidências e limitações explícitas. Nunca fazer merge.
