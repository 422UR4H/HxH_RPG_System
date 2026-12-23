# Testes de perícia — Fase 4 (back) — Agarrar, golpe carregado e o dano que volta — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** resolver no back o agarrão, o esmagamento, a saída e a soltura, o golpe carregado e o dano que volta a quem bateu. Entregar o contrato e o histórico de cada fatia.

**Architecture:** a sessão guarda os dados, a corrente entrega o resumo à ação e o resolvedor puro calcula a prévia. A saída por teste usa a corrente contra um status da fase 3. O fechamento do turno aplica o que ficou no cálculo e a sala grava e projeta por destinatário.

**Tech Stack:** Go 1.25.7, testing, WebSocket, Huma, PostgreSQL, pgx e goose.

**Spec:** [testes de perícia](../specs/2026-12-06-skill-tests-design.pt-br.md) §§3, 5, 7, 8, 9.1, 10.2, 12, 13, 16 e 17.
Em conflito valem [Testes](../../game/testes.md), [Ações](../../game/combate/acoes.md),
[Reações](../../game/combate/reacoes.md) e [Efeitos de status](../../game/combate/efeitos-de-status.md)
(lido no PR #125, `24a3dea8`, somente leitura). Para as entregas já feitas, ver
[desenho](../../dev/match/skill-tests.md), [contrato de testes](../../dev/api/match-skill-tests.md),
[contrato de status](../../dev/api/match-status-effects.md) e respostas L1–L11 no
[plano do PR 2 da fase 3](2026-12-19-skill-tests-phase-3-pr2.md).

**Branch:** `feat/skill-tests-phase4`, worktree `.worktrees/skill-tests-phase4` do back.
O #127 e o #134 foram integrados. A worktree passou de `89bd2a47` para `origin/main` em `6b98409b` antes da implementação. Após a entrada do #137, o PR 1 foi atualizado sobre `7e229b0b`.

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Leitura, base, plano e lacunas L1–L16 | respostas recebidas em 22/12 |
| 1–2. PR 1 — Defesa e dano que volta | implementado |
| 3–4. PR 2 — Agarrar e esmagamento | implementado |
| 5. PR 3 — Sair e soltar | implementado |
| 6–7. PR 4 — Golpe carregado e Guarda aberta | implementado |
| 8. Contrato, integração, histórico, docs e entrega | PRs 1 a 4 implementados |

O PR 1 entrou no #138. O PR 2 usa `feat/skill-tests-phase4-grab` sobre `bc185f20` na mesma worktree. Registrar as regras aprovadas nas páginas vivas, distinguindo o que o mestre ainda resolve à mão. Preservar os specs aprovados. A remoção da opção de metade no sucesso pertence à fase 3 em paralelo.

## Global Constraints

- Código e títulos de teste em inglês. Comentários, erros e docs em português. Usar `errtext.Wrap` ou `errtext.Sentence`, DTOs camelCase e tags explícitas.
- Round é o ciclo livre ou disputado. Turno é uma ação com suas reações. Patamar é a faixa com regra, como o 10. Degrau é de 1 em 1.
- Dados do jogador no envio, teste acrescentado pelo mestre na hora, automáticos pelo sistema quando necessários. Guardar `RollAttempts`, completar só a falta. Edição, reconexão e fechamento não sorteiam de novo. Falha automática sem dado ou crítico.
- Antes da abertura, dono recebe a declaração original. Cálculo do turno aberto só para o mestre. Respeitar modos, leitores, névoa, Escondido, segredo das fechadas, dano público ao liquidar e Vida só para mestre e dono.
- Sem I/O nas regras. Sessão sob `r.mu`, gravação fora da trava. Ordem `transitionMu` → `clockPersistMu` onde já existe → `persistMu` → `r.mu`. Não misturar a perícia Carga com a cobrança do relógio.
- Fora da fase 4 ficam Finta, contra-ataque, investida, redesenho do movimento, rebote de parede, dano à arma, percepção da fase 5 e regras em construção. Preservar os TODOs do dono e justificar no commit os que ficarem obsoletos.

## Review Focus

1. Defesa alta sem contato não devolve dano. Separar aparar, esquivar, repelir e golpe já parado (T1).
2. Duas devoluções ao mesmo atacante e edição da ordem não trocam os dados nem duplicam Vida, morte ou Atordoado (T2).
3. Empate no acerto evita o contato. Empate na disputa prende. Empate na saída mantém Preso (T3 e T5).
4. Uma troca de quem segura ou um status oculto não permite soltar outra pessoa nem descobrir um personagem escondido (T4, T5 e T8).
5. Carga com falta 9, 10 ou 13 difere de uma quebra anterior. Conferir a Guarda aberta sem Tenacidade nem lesão e preservar a barra já paga (T6 e T7).

---

## Lacunas de regra

### Respostas da PO em 2026-12-22

Aceitas as recomendações L1–L6, L8–L10, L12, L14 e F6. As respostas abaixo já incorporam os ajustes de L7, L11, L13 e L15. A L16 foi retirada.

### Defesa e dano que volta

**L1. Qual Defesa reduz o golpe comum?** Ações exige defender com sucesso. Hoje o motor testa Defesa ≥ acerto − 10, mas `ApplicableDefense` desconta a defesa da arma contra punho (hoje 0), bloqueia arma contra arma e não desconta arma contra mãos nuas sem tipo de dano. A falha de teste já desconta o total da Defesa (D7). Qual conta produz os 30 do §9.1?
**Decisão.** Manter a condição de sucesso. Contra punho, descontar o total do teste de Defesa uma vez. Preservar os dois casos armados e a regra de transmissão ao alvo seguinte. Exemplo com Defesa 15 bem-sucedida contra dano 20 deixa 5. Se falhou, entram 20. Manter a defesa da falha de lote como está.

**L2. Que golpes devolvem?** O §9.1 exclui distância e deixa espadas em estudo. [Armas](../../game/armas.md) distingue arremesso, projéteis e corpo a corpo, inclusive longas. Entra esmagamento? E aparar por pouco?
**Decisão.** Começar pelo punho (implícito ou explícito), inclusive carregado. Sem retorno em esquiva, aparo, repelir, dano sem atacante, esmagamento ou outra devolução. Adiar armas até a regra de contato. Arco e arremesso continuam de fora mesmo sem a marca de arma de fogo.

**L3. Em que ponto entra o crítico e como arredondar?** Se sobram 31 contra quem bateu e a Defesa dele dá 10, um acerto crítico deixa 5 ou 10?
**Decisão.** Modificar o excedente antes da Defesa rolada, metade para baixo ou dobro no erro crítico. Assim 31 vira 15 ou 62 e entram 5 ou 52. Os críticos da Defesa e da Tenacidade seguem a regra normal dos testes. Sem nova esquiva e sem retorno em cadeia.

**L4. E se mais de um alvo devolver dano?** O golpe segue pela ordem das reações. A fase 3 guarda uma Tenacidade por turno e alvo.
**Decisão.** Cada alvo alcançado compara com o dano que chegou a ele. A devolução não muda o que segue. Rolar uma Defesa do atacante por devolução, somar os danos líquidos e testar Tenacidade uma vez contra a soma, como na fase 3. Se um status impedir a Defesa, receber a devolução inteira.

### Agarrar, sair e soltar

**L5. Ataque + Agarrar causa dois danos? Quais alvos e proficiência valem?** O §8 fixa a perícia, mas a narração de pegar a arma pode sugerir um segundo golpe.
**Decisão.** Um personagem por agarrão. Só Agarrar usa Rapidez, ataque + Agarrar usa Precisão para pegar uma parte. Nos dois, um acerto sem proficiência de arma e só dano de esmagamento. Sem ataque adicional, área ou combinação com Carga até regra específica. Mestre pode trocar a perícia do acerto.

**L6. Que reações impedem contato?** Repelir falhando por 1–9 é aparar, com dano zero. Escapes incluem esquiva e movimento.
**Decisão.** Aceitar as variantes de esquiva e escape com seus custos e testes habituais. Repelir com sucesso ou aparar impede contato, falta ≥10 deixa passar. Preservar bônus, reserva e penalidade. Reação derrubada ou “Não fazer nada” deixa passar. Defesa sozinha nunca impede agarrar.

**L7. Como o alvo resiste sem escolha ou sem poder reagir?** Quem escolhe Forçar ou Deslizar quando só há a reação padrão? A disputa custa outra ação?
**Decisão do dono.** Sem reação enviada, manter a reação padrão e usar Forçar passivo, com valor base e sem dado, se houver contato. “Não fazer nada” e incapacidade de reagir (Inconsciente, Atordoado ou Paralisado) dão resistência zero. Quem reage ativamente escolhe Forçar ou Deslizar na reação. A disputa não cobra outra ação.

**L8. Como reduzir o esmagamento?** O §8 exige Defesa depois da disputa, mesmo quando a reação abriu mão da defesa padrão?
**Decisão.** Tratar a redução como resistência do corpo, independente da reação, sem testar contra o acerto novamente. Usar a Defesa passiva de D7, rolada com Guarda aberta, zero se bloqueada. Aplicar o crítico do acerto ao dano final. Crítico de Agarrar só muda o total da disputa. Empate não causa dano.

**L9. O que a disputa faz na corrente?** Uma derrota por 10 derruba o restante? Quais partes do corpo pesam?
**Decisão.** A margem anterior entra no acerto. A disputa inicial é consequência do contato, sem margem passada nem quebra própria. Agarrar usa ataque, resistência usa só a perícia. Na tentativa de sair pela corrente, usar a diferença real contra quem segura, com margem e patamar normais, mas exigir vitória estrita para sair. Empate dá margem zero e mantém Preso.

**L10. E se já existe Preso ou se o mestre tira a previsão?** O status é único. Uma nova disputa pode trocar quem segura? Tirar o Preso também tira o dano?
**Decisão.** Preservar o vínculo existente e avisar o mestre. Manter o esmagamento da disputa vencida, inclusive se o mestre vetar só o novo Preso. Aplicar o vínculo no fechamento apenas se o alvo sobreviveu. Se quem segura ficar incapacitado, manter o aviso “Soltar” da fase 3.

**L11. Como repetir a disputa?** A regra viva permite outra perícia narrada e ajuda de aliado. O §3 manda tentar de novo no round seguinte em empate. Cabem tentativa na reação, várias no mesmo round ou novo esmagamento?
**Decisão.** Ação do preso ou de aliado. Cada tentativa custa uma ação. Repetir enquanto a barra permitir. A PO confirmou que o limite de dez é dos testes manuais. As rolagens automáticas não ocupam vagas. No empate, esperar o próximo round. Novo Agarrar rolado de quem segura, sem gastar barra dele e sem novo dano. Se ele não puder agir, resistência zero e aviso até tentativa ou soltura. Se o vínculo sumiu ou mudou antes de agir, gastar a ação sem remover o novo vínculo.

**L12. Como soltar de propósito?** O §10.2 exige ação sem teste. Pode vir junto com outra ação? E se quem segura tiver vários presos?
**Decisão.** Ação própria na fila, custo de ação comum, solta um vínculo escolhido quando abre. Só quem segura pode declará-la, inclusive NPC pelo mestre. O mestre continua podendo remover o efeito diretamente.

### Golpe carregado

**L13. Quanto se compra e qual é a CD?**

**Decisão do dono.** Carga de 1 até o valor de teste de Carga + 10. Usar nível mais poder do atributo, descontando as penalidades numéricas de status. A CD é a carga escolhida + 10. Passar sem dado quando a perícia sozinha alcançar a CD. Caso contrário, rolar 2 D10 + Carga. Com Carga 46, o limite é 56, até 36 passa sem dado e carregar 50 exige 14 nos dados (CD 60).

A fila perde a carga inteira. No sucesso, dano e velocidade do golpe ganham a carga exata, sem sobra. Na falha, ambos ganham a carga menos a falta, com piso zero, e o acerto perde a falta inteira. Carga escolhida 20, CD 30, resultado 26 dão −20 na fila, +16 no dano e na velocidade do golpe e −4 no acerto.

**L14. Onde pesa cada velocidade?** O motor separa velocidade rolada e chave da fila. O saldo, o preço e a elegibilidade dependem da economia das barras. O que a velocidade do golpe muda hoje?
**Decisão.** Reduzir apenas a chave de ação depois da média, antes de compará-la com a de movimento. Preservar preço, elegibilidade e saldo. Mostrar a velocidade do golpe separada, sem alterar acerto, esquiva ou dano uma segunda vez. No round livre, aplicar o mesmo atraso à chave simples de velocidade, sem criar preço de barra.

**L15. Quando Carga é especial e o que ocorre no patamar do 10?**

**Decisão.** Uma Carga declarada por ataque corpo a corpo. A PO confirmou que é o último teste antes do ataque. Pode haver movimento e interação sem teste entre os dois. Falta ≥10 abre a Guarda e mantém o golpe com os ajustes da L13. Sem Tenacidade e sem Lesionado pela falha de Carga.

**L16. Retirada.** Lesionado automático pelo dano que volta é ideia futura, fora desta entrega.

**Parede.** O rebote de [Resistência e Dano](../../game/combate/paredes.md) fica fora desta fase.

---

## Decisões do tech lead propostas para os PRs

- **F1.** Manter `skilltest.Check` e `Chain.Walk` para a corrente. `action` recebe só valores em `ChainEffect`, evitando ciclo. Identificar a intenção explicitamente. Um teste avulso de Grab ou Charge já é válido e não deve virar ataque. `attack.charge` já aceita um `RollCheck` legado, até com Energy. Não consumir seus dados uma segunda vez nem reinterpretar declarações antigas.
- **F2.** Guardar cada resistência condicional no turno por finalidade, ficha e origem estável, nunca por índice da ordem de abertura. Usar `DiceShort` e o caminho de `drawShortDice`. `PeekTurnResolution` permanece leitura. Distinguir dano do alvo e retorno ao ator sem criar reação falsa.
- **F3.** Um automático ligado à ação usa `OriginAutomatic`, `Producer = system`, `ActionID` e causa específica. Hoje `hitStunsFor` trata qualquer teste recebido como Tenacidade de dano. Filtrar pela causa antes de adicionar testes. Vincular o resultado ao teste por UUID. Nunca deduzir a finalidade só pela ficha ou pelo nome da perícia.
- **F4.** Ampliar os registros existentes da ação, da resolução e dos testes. Testar leitura de JSON antigo com campos ausentes. Verificar restrições SQL antes de ampliar enumeração. Se necessário incluir migração goose reversível, índices para consulta e teste de ida e volta no mesmo PR.
- **F5.** Em cada fatia, escrever primeiro as entradas, saídas, recusas e exemplos do contrato. Validar autorização, intenção, alvos e ordem antes de gastar dado ou barra. Usar `edit_action` para as decisões de cálculo do mestre e os comandos de corrente para seus passos. Uma alteração inválida deixa a previsão anterior intacta.
- **F6.** Visibilidade aprovada pela PO. Os testes da disputa seguem a visibilidade de cada participante e da ação. Não revelar o total de um oponente oculto pela margem. A Defesa do retorno acompanha a resolução do golpe e a Tenacidade segue os leitores da fase 3.

## Mapa de arquivos

Caminhos a partir de `internal/`. Arquivos novos de domínio e de sessão ganham testes irmãos `_test.go`.

| Peça | Arquivos |
|---|---|
| Colisão e dano | `domain/match/service/{damage,reaction_collision,turn_resolver,attack_chain,dice_shortage,projection}.go` |
| Estado da ação e do turno | `domain/match/entity/action/{action,attack,chain_effect,bar}.go`, `domain/match/entity/turn/turn.go` |
| Corrente e testes | `domain/skilltest/{chain,check,history}.go`, `domain/match/matchsession/{chain,chain_master,chain_happen,chain_against}.go` |
| Sessão | `domain/match/matchsession/{match_session,dice,stun,status_effects,duel_modifiers}.go` |
| Entrada e casos de uso | `app/game/{message,action_mapper,chain_commands,room}.go`, `application/match/{enqueue_action,attach_reaction,edit_action,chain_tests}.go` |
| Saída e gravação | `app/game/{chain,charge,status_effects,turn_writes}.go`, `app/wire/actionwire/{action,from}.go`, `app/wire/skilltestwire/{chain,skilltestwire}.go` |
| PostgreSQL | `gateway/pg/actioncodec/actioncodec.go`, `gateway/pg/round/{persist_turn_close,resolution_record,find_match_history}.go`, `gateway/pg/skilltest/{automatic,chain,codec}.go` |
| Histórico | `application/match/{get_match_history,get_match_history_automatic}.go`, `app/api/match/get_match_history.go` |

## Execução

Para cada tarefa, conferir escopos da worktree com `python3 codex-scope.py` na raiz do projeto. Trabalhar a partir da worktree do back. Usar `testing`, pacotes externos, tabelas com `t.Run`, fonte de dados controlada e mocks manuais. Cada comando focado abaixo deve falhar pela expectativa nova, depois passar sem alterar as regras já cobertas. Executar T8 em cada PR, começando pelo contrato.

### Task 1 — PR 1 — Separar redução e excedente (L1–L3)

**Files:** `service/damage.go`, `damage_test.go`, `turn_resolver.go`, `character_collision_test.go`, sob `internal/domain/match/`.
**Interfaces:** consumir `ApplicableDefense(DefenseInput) DefenseOutcome` e o resultado de `ResolveReaction`. Propor `SplitDamage(raw, reduction int) (taken, excess int)` e `ReturnDamage(excess int, hit RollOutcome) int`.

- [x] Escrever `TestSplitDamage` com `(20, 50) → (0, 30)`, `(20, 20) → (0, 0)`, `(20, 15) → (5, 0)`. Em `TestReturnDamage`, cobrir 31 normal, crítico e erro crítico. Em `TestDefenseContact`, cruzar Defesa 11 com acerto 21/22, punho explícito/implícito, arma e distância. Rever aparo, esquiva e golpe parado na suíte de colisão. Confirmar bloqueio integral sem excedente inventado.
- [x] Rodar `go test ./internal/domain/match/service -run 'Test(SplitDamage|ReturnDamage|DefenseContact)'` e observar a falha.
- [x] Aplicar L1–L3 sobre o residual que chegou ao alvo em `DefenseOutcome.Split`. Manter `ReduceSpread` independente. Dobrar só dano final positivo do alvo no acerto crítico. Cobrir a defesa do lote e a parede como regressões.
- [x] Repetir o comando e rodar `go test ./internal/domain/match/...`. Revisar explicitamente cada expectativa antiga afetada por L1.
- [x] Commit local com a conta e os testes.

### Task 2 — PR 1 — Devolver o dano ao ator (L3–L4)

**Files:** mapa de colisão, turno, sessão e saída. Criar `service/returned_damage.go`, `matchsession/returned_damage_test.go` e `internal/app/game/returned_damage_e2e_test.go`.
**Interfaces:** Cada `CharacterResult` carrega `Returned *ReturnedDamage` com o bruto, a Defesa e o dano líquido. `TurnResolution.Return` aponta para `ReturnResult` com ficha do ator, dano somado, previsão de morte e atordoamento. Estender `DiceRef` para a Defesa por origem.

- [x] `TestReturnedDamagePreview` fixa 20 contra 50, retorno 30 por origem, reordenação e Defesa bloqueada. `TestReturnedDamageClose` cobre perda 8, Tenacidade 6, Atordoado de 2 pontos, fila cancelada, morte e retorno absorvido. Zerar e restaurar o retorno preserva os dados e a Vida na prévia. O acúmulo de pontos usa a suíte de Atordoado da fase 3.
- [x] Rodar `go test ./internal/domain/match/... -run TestReturnedDamage` e confirmar a falha.
- [x] Derivar a Defesa rolada com status do atacante. Enviar ao fluxo de dano somente a perda positiva. Integrar `applyResolution`, `applyDeaths` e `applyStuns` em `closeOpenTurn`. O ator não vira alvo adicional da cadeia. Se já constar como alvo, aplicar uma vez o dano somado da ficha e uma única Tenacidade. Sem teste de Tenacidade aplicado a morto, sem retorno do retorno, sem sugerir Lesionado.
- [x] Repetir os testes e provar os três fechamentos em T8. Conferir a retirada da ação incompatível da fila.
- [x] Commit local e T8 para o PR 1.

### Task 3 — PR 2 — Declarar e resolver o agarrão (L5–L9)

**Files:** mapa de entrada, ação e colisão. Criar `service/grab.go`, `service/grab_test.go` e `internal/app/game/grab_e2e_test.go`.
**Interfaces:** propor `attack.grab` com modo simples ou dirigido e `grabResistance` na reação. Internamente usar `enum.Quickness`, `enum.Accuracy`, `enum.Grab`, `enum.Force`, `enum.Sneak`. Produzir `ResolveGrab(grab, resistance, defense int) (held bool, damage int)` após contato.

- [x] `TestGrabContact` cobre empate no acerto, repelir com margens 0, −1, −9 e −10, fuga com um teste falho, Forçar passivo sem resposta, resistência zero na renúncia e na incapacidade, corrente derrubada, Guarda aberta, NPC e alvo incapacitado. `TestResolveGrab` verifica `30/18/7 → true,5`, `18/18/7 → true,0`, `17/18/7 → false,0`.
- [x] Rodar `go test ./internal/domain/match/service ./internal/app/game -run 'Test(Grab|ResolveGrab)'` e confirmar a falha.
- [x] Ajustar o ponto de `action_mapper.go` que hoje força Accuracy. Preservar ataque comum e vetar escolha arbitrária pelo jogador. Validar a troca do mestre. Reusar a colisão sem deixar a Defesa comum impedir contato ou descontar duas vezes. Não somar dados de Punho ou Forçar ao esmagamento.
- [x] Repetir até passar. Verificar com fonte contada que um contato evitado não dispara resistência condicional e que a reação declarada substitui a padrão sem perder testes do mestre.
- [x] Commit local com a declaração e a resolução.

### Task 4 — PR 2 — Prever e aplicar Preso (L7–L10)

**Files:** criar `matchsession/grab.go` e `grab_test.go`. Usar `match_session.go`, `status_effects.go`, `stun.go`, `application/match/edit_action.go` e a saída do mapa.
**Interfaces:** `CharacterResult` recebe `Grab *GrabOutcome` com disputa e previsão. Reusar `statuseffect.ParamsInput` com `RestraintCharacter`, `HolderID` da ficha do ator e sem CD. Propagar `[]statuseffect.Write` e cancelamentos em `TurnTransition`.

- [x] `TestGrabSettlement` verifica veto antes de fechar, troca de alvo, perda do contato após edição, Preso prévio por coisa ou pessoa, morte, efeito único e Tenacidade CD 5. `TestGrabHolderVisibility` cobre quem segura Escondido, leitura do mestre e o vínculo de Preso. O aviso de soltura continua no fluxo da fase 3.
- [x] Rodar `go test ./internal/domain/match/matchsession ./internal/app/game -run TestGrab` e confirmar a falha.
- [x] Aplicar no fechamento o cálculo vigente. Distinguir o veto do mestre de remover um status existente. Reusar bloqueio de movimento e fugas, preservar ações permitidas, rederivar antes da próxima seleção. Manter leitores e evento ancorado à ação.
- [x] Repetir os testes, incluindo reconexão antes e depois do fechamento.
- [x] Commit local e T8 para o PR 2.

### Task 5 — PR 3 — Sair ou soltar (L9, L11–L12)

**Files:** `matchsession/{chain_against,chain_happen,chain_master}.go`, `chain_against_test.go`, `internal/domain/skilltest/check.go`, arquivos de ação e entrada, `internal/app/game/chain_against_e2e_test.go`.
**Interfaces:** ampliar `against` por UUID do efeito. Propor `EscapesHold(total, grab int) bool` e `releaseEffectId` na ação sem teste. Usar `ChainHappening.AgainstWrites` e evento `removed`.

- [x] `TestEscapeHold` compara 17/18/19 contra 18. Só 19 solta. Preso por coisa CD 18 sai com 18. Exercitar aliado, nova tentativa, teste pulado, edição tardia, troca de vínculo e efeito invisível. `TestReleaseHold` recusa terceiro e confirma que só o vínculo escolhido sai, sem dado de disputa.
- [x] Rodar `go test ./internal/domain/match/... ./internal/app/game -run 'Test(EscapeHold|ReleaseHold|ChainAgainst)'` e confirmar a falha.
- [x] Substituir a recusa `againstHeld` mantendo a precedência de “Esse efeito não existe.”. Distinguir disputa de CD fixa na leitura de sucesso, inclusive no histórico. Não falsear a margem somando 1 à CD. Revalidar vínculo ao acontecer e liquidar uma vez com `AgainstSettled`. Permitir nova tentativa se houver barra. No empate, esperar o round seguinte, inclusive se duas ações aguardam na fila. Validar a posse na soltura e não remover uma segunda vez após edição.
- [x] Repetir os testes. Conferir que o efeito ausente e o invisível dão a mesma resposta antes de rolar e que o aviso ao mestre continua funcionando.
- [x] Commit local e T8 para o PR 3.

### Task 6 — PR 4 — Carga na corrente e na fila (L13–L15)

**Files:** `internal/domain/skilltest/{chain,check}.go`, `chain_test.go`, `entity/action/chain_effect.go`, `service/{round_scheduler,turn_resolver}.go`, `round_scheduler_test.go`, mapa de entrada e corrente.
**Interfaces:** propor `tests[].chargePoints` junto de Charge e resumo `ChargePoints, ChargeMargin int` em `action.ChainEffect`. Manter `Walk(derive DeriveFunc, now time.Time) ChainResult` puro. Derivar `StrikeSpeed` à parte de `Speed.Result`.

- [x] `TestChargedStrikeChain` cobre margem anterior, Carga sem intenção especial, teste interposto, duas Cargas, legado, remoção, reordenação e quebra anterior. `TestChargedStrikeOrder` compara fila prevista e efetiva, média da segunda ação, movimento combinado, bônus de repelir, round livre e disputado. Reproduzir L13 com Carga 46 e escolhas 0, 1, 36, 37, 50, 56 e 57. Contar dados na passagem automática, cobrir penalidades numéricas e assegurar que a sobra não dá bônus adicional.
- [x] Rodar `go test ./internal/domain/skilltest ./internal/domain/match/... -run TestChargedStrike` e confirmar a falha.
- [x] Validar a combinação no envio e nas edições. Aplicar a CD e a dispensa de rolagem da L13. Somar ao dano e à velocidade do golpe a carga menos a falta com piso zero. Subtrair do acerto só a falta. Aplicar o atraso no cálculo compartilhado de `RoundScheduler.keyOnBar` segundo L14. Não divulgar a margem secreta pela declaração. Garantir que uma ação restaurada recupere os mesmos dados.
- [x] Repetir os testes e conferir a fila em `open_next_action` e `pull_action`.
- [x] Commit local com a corrente e a velocidade.

### Task 7 — PR 4 — Falha da Carga e Guarda aberta (L13–L15)

**Files:** `internal/domain/skilltest/chain.go`, `internal/domain/match/matchsession/{chain,chain_happen}.go`, testes irmãos e `internal/app/game/chain_e2e_test.go`.
**Interfaces:** distinguir no resultado de `Walk` a abertura da Guarda da interrupção da corrente. Reusar o vínculo `GuardEffectID`.

- [x] Escrever `TestChargedStrikeFailure` com carga 20 e totais 26, 21, 20 e 17 contra 30. Bônus de 16, 11, 10 e 7. Penalidades no acerto de 4, 9, 10 e 13. Apenas os dois últimos abrem Guarda. Verificar piso zero e golpe mantido, sem teste de lesão. Uma quebra anterior continua pulando o ataque.
- [x] Rodar `go test ./internal/domain/... ./internal/app/game -run TestChargedStrikeFailure` e confirmar a falha.
- [x] Aplicar a Guarda à abertura sem pular o golpe. Preservar a Guarda preexistente e os dados ao recalcular.
- [x] Repetir os testes. Verificar a interação entre soco carregado e dano que volta.
- [x] Commit local e T8 para o PR 4.

### Task 8 — Em cada PR — Contrato, projeção, integração, histórico e entrega

**Registro do PR 4.** Base `8cdbfe4c` após o merge do #141. A Carga declarada fica no teste com `chargePoints`, `chargeBonus`, `chargeShortfall` e `strikeSpeed`. A mesa do devseed confirmou falta 10, Guarda aberta e golpe mantido. A reconexão e o histórico dos dois leitores preservaram a velocidade do golpe 22, bônus 0 e falta 10. Sem migração.

**Registro do PR 3.** A ação de soltar usa `releaseEffectId`. A saída por teste usa `against` e guarda a oposição em `hold`. As migrações `20261223000002` e `20261223000003` guardam o vínculo escolhido e os empates do turno. A revisão cobriu retomada do round e troca de cena. Os testes WS cobrem os três fechamentos. Na mesa do devseed, mestre e jogador confirmaram soltura, saída pelo preso e por aliado, edição, reconexão e corte do histórico para quem não via quem segurava.

**Registro do PR 2.** Modos `simple` e `targeted`, escolha de resistência na reação ativa e migração `20261223000001`. A revisão cobriu troca para alvo Escondido, Defesa reeditada, paralisia parcial e visibilidade da disputa. O teste WS com empate cobre os três fechamentos. O de esmagamento confere Vida, Tenacidade, cancelamento, Preso, ordem e reconexão. A mesa do devseed confirmou o veto, a resistência zero, a reconexão e o histórico para dois leitores.

**Registro do PR 1.** WS e REST verificados com mestre e jogador no devseed. O retorno de 45 perdeu 16 na Defesa e descontou 29 de Vida. A Tenacidade 23 deixou 6 pontos de Atordoado. A prévia da reconexão e os históricos por leitor confirmaram o resultado. As caixas abaixo são reutilizadas por fatia.

**Files:** saída, PostgreSQL e histórico do mapa. Testes em `internal/gateway/pg/{round/round_integration_test,skilltest/skilltest_integration_test}.go`, `internal/app/game/history_e2e_test.go` e `internal/application/match/get_match_history_test.go`.
**Interfaces:** `resolution_updated`, `automatic_tests`, `status_effects_updated`, `character_hp_changed`, `match_full_state`, `turns[].automaticTests`, `TurnCloseData` e `PersistTurnClose`.

- [x] Antes do código da fatia, registrar campos, exemplos, autorização, mensagens de recusa, legado e visibilidade em `docs/dev/api/{match-combat-ws,match-skill-tests,match-status-effects,match-history}.md` conforme o impacto. No PR 1 fechar D7. No PR 2 documentar a escolha do alvo e o veto. No PR 3 substituir a recusa do Preso por personagem. No PR 4 distinguir Carga de `attack.charge` legado.
- [x] Escrever casos `TestPhase4TurnClose` e `TestPhase4History` por fatia. Em cada um dos três verbos (`close_turn`, `open_next_action`, `pull_action`), prévia sem mutação de HP, mesmo resultado ao liquidar, uma escrita por consequência, cancelamentos antes da próxima abertura e mensagens na ordem do contrato. Comparar mestre, dono, terceiro, NPC e ator Escondido, incluindo reconexão. Em `hitStunsFor`, identificar a Tenacidade de dano pela causa e pela ficha.
- [x] Observar falha em `go test ./internal/app/... ./internal/application/match -run TestPhase4` e `go test -tags=integration -p 1 ./internal/gateway/pg/... -run TestPhase4`. Usar banco exclusivo de teste com `pgtest.SetupTestDB`, truncar entre subtestes, tempo em microssegundos.
- [x] Estender codecs, `turnWrites` e leitura. Gravar depois das ações na transação do turno. Testar rollback e recuperação de fichas e efeitos pendentes, sem prometer recuperação de testes órfãos de um turno perdido. Reusar `ViewFor`, `ProjectChainFor`, `SeesInHistory`, `GrantedAt = ResolvedAt` e o corte por leitor dos automáticos. Não reemitir automáticos antigos na reconexão. Cobrir a limitação conhecida do histórico de `holderId` sem ampliar a exposição pelos campos novos.
- [x] Repetir os dois comandos até passar. Atualizar `docs/dev/match/{combat-engine,skill-tests,status-effects}.md`, `docs/game/testes.md`, `docs/game/combate/{acoes,reacoes,efeitos-de-status}.md` segundo o impacto. Conciliar o #125 na própria branch. Conferir o diff com `docs/documentation-map.yaml`, registrar os caminhos e revisar as pendências de `AGENTS.md`. Não alterar o checkout do PO.
- [x] Antes de cada commit em `internal/`, executar `go vet ./...` e `go vet -tags=integration ./internal/gateway/pg/...`. Ao tocar gateway rodar a integração completa em série. Usar `git add` pelo nome de cada arquivo, revisar `git diff --cached --check` e fazer commit.
- [x] Antes de cada PR exigir sucesso nos comandos abaixo, dentro da worktree.

```bash
go vet ./...
go vet -tags=smoke ./...
go vet -tags=integration ./...
go test ./...
go test -tags=integration -p 1 ./internal/gateway/pg/...
golangci-lint run --max-same-issues 0 --max-issues-per-linter 0
```

- [x] Provar ao vivo com a mesa do `go run ./cmd/devseed`, API e game. Abrir conexões WS de mestre e jogador, editar, reconectar, fechar e consultar o histórico com curl. Cenários por PR, na ordem, são retorno de soco, empate no agarrão e esmagamento, libertação por aliado e soltura, Carga com falha grave. Se o cenário real exigir engenharia reversa desproporcional, usar a suíte completa e integração no handler real e registrar o motivo.
- [x] Publicar a branch e abrir com `gh pr create --base "$base" --head "$branch"`, indicando decisões, dependências, verificado e não verificado. Empilhar a próxima fatia na anterior se ainda estiver aberta. Após merge pelo responsável, atualizar o PR dependente com `gh pr edit "$pr" --base main` quando a base imediata tiver entrado, conferindo o diff. Nunca fazer merge.
- [x] Se faltar validação, seguir a Entrega da raiz com `./dev-checkout.sh <branch>` somente no handoff, conferindo antes que usa a worktree sem trocar o checkout principal. Se tudo foi verificado ponta a ponta, registrar no PR e dispensar o script.
