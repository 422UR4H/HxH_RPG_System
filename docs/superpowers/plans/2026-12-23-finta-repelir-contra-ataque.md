# Repelir, contra-ataque e finta no back — Plano de implementação

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** resolver o saldo de velocidade do repelir, a resposta a um ataque que caiu e a sequência de fintas, com contrato para o front e histórico da mesa.

**Architecture:** a MatchSession valida, guarda os dados e controla fila, barras e duração. O domínio calcula cada golpe com suas próprias respostas. A Room projeta o que cada participante pode saber e grava o turno no fechamento.

**Tech Stack:** Go 1.25.7, testing, WebSocket, Huma, pgx, PostgreSQL e goose.

**Spec:** [despacho integral](../specs/2026-12-23-finta-repelir-contra-ataque-despacho.md). Valem [Testes](../../game/testes.md), [Reações](../../game/combate/reacoes.md) e [Barra de Ação](../../game/combate/barra-de-acao.md). Consultar também [Ações](../../game/combate/acoes.md), [status](../../game/combate/efeitos-de-status.md), [dados](../../game/dados.md) e [armas](../../game/armas.md).

**Respostas da PO em 23/12.** Planejamento sobre `origin/main` em `6ec6ac26` (#143 e #144 incluídos), worktree `.worktrees/finta-repelir-contra-ataque`, branch `feat/finta-repelir-contra-ataque`. L1–L17 aprovadas pelo dono e pela PO em 23/12, com os ajustes de Carga, bônus e alvo único incorporados abaixo.

## Corte em PRs

| PR | Entrega verificável | Dependência |
|---|---|---|
| 1 · Repelir (T1–T2, L1–L2) | Ação consumida fornece a velocidade. Dano continua pela margem bruta. Saldo assinado muda a fila e aparece na liquidação. | Base do #144 |
| 2 · Guarda e contra-ataque (T3–T6, L3–L8) | Queda corporal, conversão do golpe nos dois sentidos, múltiplos contra-ataques e respectivas defesas no turno original. | Mesma seleção, velocidade e cobrança do PR 1 |
| 3 · Finta (T7–T10, L9–L17) | Ação falsa, percepção, Guarda por alvo, sequência com atraso e efeito real. | Colisão do PR 1 e respostas do PR 2 |

PRs sequenciais. Incluir o plano no primeiro. Usar branches `feat/contra-ataque` e `feat/finta` na worktree isolada para os seguintes, sobre a base que já contém o anterior. Se pendente, apontar o PR para a branch anterior e declarar a dependência. Nunca fazer merge nem trocar o checkout principal.

## Decisões do dono e da PO

### PR 1

**L1. Como aplicar a desvantagem de troca sem rolar outra velocidade?** A regra manda herdar a velocidade até quando a ação consumida era outra. A troca hoje pesa só na velocidade. **Decisão.** Conservar os dados da ação e a condição do mestre, aplicar no máximo uma desvantagem de troca/cancelamento, completando só o dado extra que faltar. Reavaliar bônus pela arma e oponente da reação, uma vez. Se consumiu outra finta, conservar a base de Finta daquela velocidade. Um movimento puro não ocupa a barra de ação, então fica na fila e o repelir usa Ligeireza.

**L2. Qual velocidade vale depois de uma edição ou em round livre?** A barra registra a velocidade ao agir, mas o mestre ainda pode editar a velocidade aberta. No livre, a Ligeireza comum é passiva e o texto novo diz “rola”. **Decisão.** Comparar os totais atuais de velocidade de ação, incluindo modificadores, até liquidar. Manter a média já paga. Ignorar chave da fila, atraso, movimento e velocidade do golpe carregado. No livre, seguir a Ligeireza comum passiva sem viés e não gerar saldo de duelo.

### PR 2

**L3. Quais testes comprometem o corpo?** Para Debilitado, percepção é física. Para a queda, olhar o terreno é o exemplo de exceção. O que fazer com Tato, Cura e atributos? **Decisão.** Usar o teste que efetivamente derrubou a corrente, inclusive na reação. Contar ataques, reações, atributos físicos e perícias físicas, exceto Visão, Audição, Olfato, Paladar e Tato em toque ou preempção. Contar equilíbrio e Cura pela regra física. Excluir mentais, espirituais e finta de movimento. Uma falha comum no acerto ou no repelir não cria uma nova queda. Em reação derrubada por percepção, a Defesa continua passiva se não houver outra causa para rolar.

**L4. O que acontece ao editar a queda?** A conversão de repelir enviado em contra-ataque está fechada. Falta o inverso, inclusive se o mestre já abriu a resposta. **Decisão.** Exigir que a queda corporal tenha suprimido o ataque e a Guarda ainda esteja aberta. Respeitar “derruba” forçado ou desligado. Se o ataque voltar, voltar a repelir quando permitido. Se o ataque continuar suprimido sem brecha, ou a conversão for ilegal, suspender o golpe e avisar mestre e dono. Preservar custos, dados, respostas e efeitos já realizados, desativar consequências pendentes e reativá-las só se a situação voltar. Nunca inventar um ataque no lugar de outra reação.

**L5. O que significa manter a configuração do golpe?** Repelir hoje só traz arma e teste. Um ataque pode ter vários alvos, movimento, Carga, Agarrar e testes. **Decisão.** Converter o golpe comum da mesma arma, só contra o autor, mantendo a perícia de acerto, dano e ajustes compatíveis. Conservar os dados do golpe original se já caíram. Sem ataque prévio, usar o ataque normal da arma e rolar acerto e dano uma vez quando necessários. Manter os testes da própria reação antes do acerto. Não executar movimento, outros alvos ou efeitos da ação consumida. Exceção do dono: manter a Carga do golpe enfileirado contra quem caiu, inclusive via repelir convertido. Carga às pressas tem uma desvantagem, mesmo passiva passa a rolada. Não aplicar atraso de fila. Tratar Agarrar, finta e troca de arma como troca de intenção.

**L6. Como aferir alcance quando faltam posições ou há obstáculos?** **Decisão.** Usar a posição após o movimento que de fato ocorreu, mesma casa ou vizinha para corpo a corpo, inclusive armas longas. Para distância, exigir trajetória livre sem inventar alcance em metros. Com parede bloqueadora ou sem posição comprovável, não oferecer o golpe. Conferir ao enviar e ao converter. Sem alcance, L4 vale para o repelir já pago.

**L7. Quando o atacante responde e quantos escapes cabem?** **Decisão.** Abrir a escolha quando o mestre abrir cada contra-ataque, com Defesa rolada já prevista se o turno fechar antes. Uma resposta por golpe, custos independentes. Permitir apenas um deslocamento de escape no turno, mantendo as outras defesas. Sem esquiva por reflexo, inclusive na fechada que a exige. Preservar Evasão no escape fechado e desvantagem nos dois testes de escape. Se a corrente do próprio contra-ataque cair, ele falha e pode abrir a Guarda, sem iniciar outra rodada de contra-ataques. Se ambos erraram, a barra decide quem se recupera primeiro.

**L8. Dois contra-ataques geram uma ou duas Tenacidades?** **Decisão.** Uma por golpe que causou dano, com Defesa, retorno de Punho e crítico próprios. Processar pela ordem de abertura, depois pela de chegada dos não abertos, sem usar status produzidos no fechamento para mudar testes já feitos. Somar perda de Vida por ficha e aplicar morte uma vez. Distinguir do retorno de vários alvos de um único soco, cuja Tenacidade já é única.

### PR 3

**L9. Quanto custa imitar movimento e quem é o alvo?** **Decisão.** Exigir exatamente um personagem nomeado, inclusive no movimento falso. Só a barra de ação paga a Finta. Não deslocar a peça, empilhar trajetos, cobrar movimento nem gerar acerto sem ataque. Na imitação com ataque, o acerto falso é independente. No primeiro corte aceitar ataque comum, ataque comum com movimento ou movimento, sem Agarrar, Carga, interação, testes adicionais com efeito real ou reação de finta. Restringir ao disputado. Não disparar iniciativa nem mudar o regime.

**L10. Quem percebe ainda pode ganhar bônus ao repelir?** **Decisão.** Só permitir repelir enquanto enganado. Quem percebe pode deixar passar, e só contra-ataca na brecha de ataque. Se a percepção mudar depois do envio, manter os custos. Converter no caso de brecha e, sem ela, conservar a resolução de quem reagiu enganado. O crítico falso não dobra dano nem produz retorno. A finta mantém o bônus do repelir sem gastá-lo ou incorporá-lo à velocidade. O golpe de verdade usa o bônus contra o repelido com a mesma arma, ou o perde pela regra normal. A penalidade geral continua valendo.

**L11. Que margem usar com Visão anulada e no empate?** **Decisão.** Na falha automática considerar o alvo enganado sem criar margem numérica fictícia, com zero para o próximo elo. No empate o alvo percebe, a margem é zero e fecha uma brecha anterior. Quem já percebeu continua sabendo mesmo se o mestre editar o teste. Recalcular a margem e a brecha pela última leitura válida.

**L12. Qual ação é a seguinte se há várias na fila?** **Decisão.** Vincular a primeira declaração posterior do mesmo ator, inclusive já enfileirada antes da abertura da finta. Impedir ultrapassagem da finta pela vinculada. Aceitar até a próxima abertura efetiva, inclusive após fechar explicitamente. Se cancelada ou consumida, desfazer o vínculo sem promover uma terceira por acidente. Sem sucessora no prazo, expirar a sequência. Uma ação anterior à finta não ganha o benefício.

**L13. Como medir o atraso e atravessar o round?** **Decisão.** Partir da prioridade efetiva em que a finta abriu e subtrair por elo a falta positiva da Finta contra a velocidade final da sucessora. Usar a menor das duas velocidades na composta, a de movimento no movimento puro. Empate favorece a sequência. Exemplo com prioridade 24 e Finta 24, outra Finta 28 entra em 20, golpe 31 entra em 17. Um terceiro com 19 age entre os dois últimos. Ignorar o requisito de saldo de ação para a continuação, pagar a média e o preço normais, preservar restrições de movimento. Se a prioridade chegar a zero ou menos, levar o atraso excedente ao round seguinte, descontando-o da nova prioridade uma vez. Descontar o atraso próprio da Carga uma vez à parte.

**L14. O que quebra a sequência durante o atraso?** **Decisão.** Que a mera vez de terceiro não quebre nada. Encerrar se a sucessora sair da fila, o ator ficar impedido de continuar ou fizer outra ação ou reação ativa que gaste ação. Uma reação neutra ou a mera tentativa de contra-atacar não desfaz a sequência. Para pausas, seguir os critérios do duelo, inclusive a chance real de agir e o round de aquisição. Troca de cena, fim da batalha e fim da partida limpam tudo.

**L15. Quantos alvos pode ter uma finta?** Um único personagem nesta versão. Recusar mais de um com mensagem em português em validação isolada. Documentar que o front impede marcar Finta com vários alvos. Manter uma margem e uma brecha por autor, vinculadas ao alvo escolhido.

**L16. Ataque com movimento recebe também acerto?** **Decisão.** Somar a diferença integral às duas velocidades da composta, uma vez em cada, sem bônus adicional no acerto. Ataque simples recebe só acerto. Movimento puro usa a vez acelerada e guarda a margem, positiva ou negativa, para o próximo golpe, sem acelerar de novo. Ação real sem ataque nem movimento encerra sem benefício. Ataque contra terceiro descarta a margem e o contra-ataque interrompe como em L14.

**L17. Até onde vale a Guarda privada e quem a conhece?** **Decisão.** Restringir suas limitações aos golpes daquele alvo contra quem fintou. Só alvo e mestre recebem a indicação. Em −12 seguido de −9, manter a Guarda, sem renovar a oportunidade de contra-atacar. Nova oportunidade só em outra finta de ataque com falta de pelo menos 10. Finta de movimento nunca abre brecha, mas resultado não negativo fecha a anterior. Encerrar também no consumo ou interrupção da sequência. Não tocar na Guarda pública simultânea. No fechamento revelar a finta a quem viu a ação, sem divulgar a Guarda privada ou as Visões dos outros.

## Global Constraints

- Após as respostas, registrar as regras nas páginas vivas do respectivo PR. Preservar o despacho e os specs aprovados. Código e nomes de testes em inglês, comentários, mensagens e docs em português. DTOs camelCase e erros com `errtext`.
- Fora do escopo ficam front, Stamina, finta do basquete, percepção da Guarda aberta na fase 5, crítico perceptível e redesenho da ordem das partes. Preservar as discussões sobre armas e habilidades. Manter o TODO do painel do front e a parte futura da ação composta.
- Antes de cada caminho, rodar `python3 codex-scope.py` na raiz do projeto. Usar TDD e `superpowers:subagent-driven-development`, passando documentos por caminho absoluto, dando estimativa ao despachar tarefas longas e revisando especificação e qualidade em cada tarefa.
- Cada tarefa abaixo começa com testes em pacote externo. Executar o comando indicado primeiro para comprovar a falha esperada e depois para comprovar o verde. Antes de cada commit em internal, rodar `go vet -tags=integration ./internal/gateway/pg/...`. Em alterações de gateway, também `go test -tags=integration -p 1 ./internal/gateway/pg/...` em banco de teste. Adicionar arquivos pelo nome.
- Ações e respostas usam UUID da ficha, autorização usa o jogador ou o mestre do NPC. Validar tudo antes de consumir, rolar ou cobrar. Somente a sessão completa dados faltantes, sob trava de escrita. Resolver e projetar são operações puras. Respeitar dados guardados em remoção, substituição, edição e reabertura.
- Os diretórios abaixo são relativos à raiz do back. Nas tarefas, D = `internal/domain/match`, S = `internal/domain/match/matchsession`, G = `internal/app/game`, P = `internal/gateway/pg/round`. Testes novos ficam junto do arquivo indicado.

## Decisões técnicas durante a implementação

- PR 2. A sala instala uma consulta de alcance na sessão e a executa sob a mesma trava do envio. Uma cópia da distância no caso de uso ficaria desatualizada quando o mestre movesse uma peça ou editasse uma parede.
- PR 2. Para responder a um autor Escondido, o dono usa a referência da própria reação padrão. Isso preserva a escolha sem identificar o golpe oculto. A sala enfileira os retratos e seus avisos sob a mesma trava para impedir inversão na reconexão.
- PR 3. A troca para livre encerra as fintas pendentes sem penalidade e conserva as demais declarações. Aplicar L9 só na entrada deixaria o mestre abrir uma finta fora do fluxo disputado. Uma imitação já aberta continua sem dano e perde a sequência no fim da batalha.
- PR 3. O cancelamento por fim de batalha identifica em `cancelledBy` o mestre que pediu a transição. O registro pede um responsável e o servidor não impõe o custo de uma troca voluntária. Para prever a ordem antes de um teste de Visão que ainda exige dados, use diferença zero. Recalcule ao abrir, sem antecipar a rolagem.
- PR 3. Durante o turno aberto, a velocidade projetada para terceiros informa o total, sem os dados nem o valor da perícia. A mesma forma nas ações reais impede identificar o blefe pela ausência de campos. Mestre e dono conservam os detalhes. A liquidação revela a finta aberta. Um repelir ou contra-ataque pode ter consumido uma declaração que nunca abriu. Para proteger a fila, terceiros recebem só o nome público e o total da velocidade dessas duas reações até no histórico.
- PR 3. Projetar as barras da imitação de movimento até a descoberta ou liquidação, inclusive na reconexão. Sem isso, a cobrança verdadeira na barra de ação denunciaria o movimento falso. Manter o débito da sessão intacto.

## Review Focus

1. A ação com movimento empilhado perde edições ao sair da fila. Capturar a velocidade antes da remoção e cancelar a cascata uma vez (T1).
2. A queda muda de física para mental sem deixar de ser queda. Remover só a Guarda devida a essa origem (T3).
3. Um mestre muda a CD duas vezes depois da defesa. Preservar identidade, dados e custo, sem dano duplicado (T4–T5).
4. Dois alvos do mesmo golpe respondem. Isolar defesas e impedir que o histórico entregue um participante oculto (T5–T6).
5. Ocultar só o campo feint deixaria a perícia de velocidade denunciar a finta. Conferir abertura, atualização, reconexão e histórico por leitor (T10).

## PR 1 · Repelir

### Task 1 — Herdar a velocidade (L1–L2)

- [ ] Em S/reaction_swap_test.go e S/duel_modifiers_test.go, escrever `TestRepelSpeed`. Conferir 21 herdado sem novo par, sem pendente com Ligeireza, movimento puro preservado, combinado com edição e cascata, troca com cancelamento prévio, +7 sobre 18 dando 25 uma vez, troca de arma e round livre.
- [ ] Rodar `go test ./internal/domain/match/matchsession -run TestRepelSpeed`. Hoje o segundo par cai antes da seleção.
- [ ] Em S/match_session.go extrair `pendingFor(r *action.Action) []*action.Action` da seleção de consumePendingFor, preservando BestPendingWhere e ordem das barras. Usar a mesma seleção para sugestão, captura e consumo. Guardar cópia independente do teste antes de dropFromQueue limpar condições e corrente. Em G/action_mapper.go e rollActionDice impedir sorteio substituto. Derivar no contexto da reação, via S/duel_modifiers.go, preservando a origem da velocidade e cobrando uma vez no envio.
- [ ] Repetir o teste, rodar `go test ./internal/domain/match/... ./internal/app/game` e conferir a contagem de dados e a média pública após abertura.
- [ ] Commit `fix(match): preserva a velocidade da ação consumida pelo repelir`.

### Task 2 — Separar contato e saldo (L2)

- [ ] Em D/service/reaction_collision_test.go criar `TestRepelBalance`. Acerto 20, velocidades 24 e 21, testes 25, 23, 22, 14 dão +2, 0, −1, −9. Margens −9 e −10 distinguem aparo e golpe inteiro. Testar ainda empate, margem ≥10, aparo com saldo positivo e golpe que entra apesar de grande vantagem de velocidade. Em G/reaction_attached_e2e_test.go provar que só a liquidação muda a próxima ação.
- [ ] Rodar `go test ./internal/domain/match/service ./internal/app/game -run Repel`. O motor antigo omite +2.
- [ ] Passar `AttackerSpeed int` em ReactionInput a partir de D/service/turn_resolver.go. Em D/service/reaction_collision.go manter acerto, bloqueio, transmissão e contato de Agarrar. Para sucesso ou aparo calcular `Repel.Total - HitTotal - (AttackerSpeed - Reaction.Speed.Result)`. Positivo gera ScopeOnly com MadeWith, negativo ScopeAnyone, zero não grava. Preservar LifetimeNextOwnAct e aplicação única no fechamento. Em D/service/margin_ladder.go retirar a dependência do patamar positivo para o novo repelir, sem reinterpretar great_success no histórico antigo. Usar o modificador assinado como fonte do saldo.
- [ ] Repetir o comando e conferir em P/round_integration_test.go o ciclo PersistTurnClose → FindMatchHistory com saldo e compatibilidade de leitura. Executar a verificação de PR abaixo.
- [ ] Commit `feat(match): calcula o saldo do repelir pela perda de velocidade`.

## PR 2 · Guarda e contra-ataque

### Task 3 — Separar queda e Guarda (L3–L4)

- [ ] Criar `TestBodyCommitment` em internal/domain/skilltest/chain_test.go e S/chain_guard_test.go. Tabelar L3, −9/−10, override, reordenação, queda após o golpe, Guarda manual, duas correntes sobre a mesma ficha, Carga −10 com ataque mantido e reação mental derrubada contra soco e esmagamento.
- [ ] Rodar `go test ./internal/domain/skilltest ./internal/domain/match/... -run 'BodyCommitment|ChainGuard'`. Hoje toda quebra abre a Guarda.
- [ ] Em internal/domain/skilltest/subject.go criar `(Subject) CommitsBody() bool`. Em chain.go conservar BrokenAt e FinalSkipped independentes. Em S/chain_happen.go sincronizar as causas da Guarda por ficha e corrente, respeitando retirada manual. Em D/service/reaction_collision.go aplicar Defesa conforme status real, inclusive bloqueio, ao cair uma reação. Conferir o mesmo caminho no esmagamento.
- [ ] Repetir o comando e testar mudança de perícia sem mudança da CD. Verificar que a peça já deslocada permanece.
- [ ] Commit `fix(skilltest): distingue queda da corrente e compromisso corporal`.

### Task 4 — Oferecer e converter o golpe (L4–L6)

- [ ] Criar `TestCounterattackChoice` em S/counterattack_test.go e G/counterattack_e2e_test.go. Tabelar alvo, terceiro, autor, NPC, status, alcance em duas grades, obstáculo, ataque que saiu apesar da Carga, fila vazia, mesma intenção e troca. Testar repelir já aberto → contra-ataque → repelir → contra-ataque. Conferir id, testes, ajustes, custo e dados. Incluir a Carga às pressas de L5, passiva e rolada, direta e via conversão. Recusa tardia deixa fila e barras intactas.
- [ ] Rodar `go test ./internal/domain/match/... ./internal/app/game -run CounterattackChoice`. Hoje a opção inexiste.
- [ ] Em D/entity/action/reaction_kind.go e type_name.go declarar `ReactCounterattack` com valor `counterattack`, ataque obrigatório e só BarAction. Em G/action_mapper.go validar componentes. Em D/own_act.go, S/status_effects.go e S/match_session.go tratá-lo como ataque contra o autor, com seleção de T1 e regra de intenção L5.
- [ ] Criar S/counterattack.go com `(s *MatchSession) CounterattackAvailable(actorID, parentID uuid.UUID, reachable bool) bool`. Exigir alvo da ação original, ataque suprimido pela queda corporal com Guarda ou brecha privada de T8, e permissões do ator. Em G/counterattack.go construir os fatos de alcance com SlotDistance, posições e paredes sob trava. Compartilhar a classificação de armas de S/charged_strike.go. Levar fatos pelo caso de uso internal/application/match/attach_reaction.go. Revalidar antes de cobrar. Guardar por id os componentes alternativos do golpe e reconciliar após edição de corrente, alvo, status ou posição segundo L4.
- [ ] Repetir o comando e conferir recusa de repelir quando substituído e preservação das demais escolhas legais.
- [ ] Commit `feat(match): oferece e converte o contra-ataque por alvo`.

### Task 5 — Defender e liquidar no mesmo turno (L7–L8)

- [ ] Criar `TestCounterattackDefense` em D/entity/turn/turn_test.go, D/service/counterattack_test.go e S/counterattack_test.go. Dois alvos contra-atacam, o ator responde separadamente, um id duplicado ou de outro turno falha. Cobrir Defesa rolada automática, Defesa bloqueada, nada, escape, reação proibida, teste da reação que cai, retorno, morte e fechamento sem abertura.
- [ ] Rodar `go test ./internal/domain/match/... -run CounterattackDefense`. Hoje a resposta ao segundo nível é recusada.
- [ ] Em D/entity/turn/turn.go acrescentar `SeatedForParent(actorID, parentID uuid.UUID) *action.Action`. Indexar resposta por par e dados condicionais por golpe e ficha. Validar o mesmo pai em D/service/round_orchestrator.go e S/match_session.go. Sentar padrão por contra-ataque, substituir só a correspondente. Impedir ciclos e terceiro nível.
- [ ] Em D/service/attack_chain.go filtrar por ReactToID. Em D/service/turn_resolver.go e novo D/service/counterattack.go gerar `TurnResolution.Counterattacks []CounterattackResult` com id do golpe, autor, resposta e CharacterResult por golpe, mesmo com raiz pulada. Reusar cálculo de acerto, margem da reação, dano, crítico, retorno e Tenacidade. Em S/dice.go e S/match_session.go completar faltas pelo pai e liquidar uma vez. Em G/room.go aplicar o pouso só no fechamento.
- [ ] Repetir o comando e testar as três saídas close_turn, open_next_action e pull_action, inclusive bloqueio por narração pendente e reedição da raiz.
- [ ] Commit `feat(match): resolve as defesas dos contra-ataques no turno original`.

### Task 6 — Contrato e gravação (L4–L8)

- [ ] Criar `TestCounterattackRoundTrip` em G/counterattack_e2e_test.go, P/round_integration_test.go e internal/app/api/match/get_match_history_test.go. Comparar mestre, dono, terceiro e Escondido. Reconectar antes e depois da inversão, gravar pai e filhas e reler pelo handler real.
- [ ] Rodar `go test ./internal/app/game ./internal/app/api/match -run CounterattackRoundTrip` e `go test -tags=integration ./internal/gateway/pg/round -run CounterattackRoundTrip`. Esperar ausência das novas projeções.
- [ ] Em G/message.go, G/room.go e G/counterattack.go enviar `reactionOptions[]` por destinatário na abertura e em match_full_state. Para mudanças posteriores enviar retrato substitutivo `reaction_options_updated` com turnId e lista inclusive vazia. Por ficha e reactToId informar tipos legais, restrição de alcance e configuração pronta de attack ou repel nos dois sentidos, sem dados, totais ou fila de terceiros. Identificar reações já convertidas pelo mesmo reactionId. Usar attach_reaction também na resposta filha. Em G/reaction_configuring.go validar o pai correto.
- [ ] Em D/service/projection.go, internal/app/wire/actionwire/from.go, internal/application/match/get_match_history.go e no handler projetar pai visível, respostas e resultado. Em P/persist_turn_close.go inserir pais antes de filhas, ordenar reconstrução em P/find_match_history.go por vínculo e ampliar P/resolution_record.go. Reusar react_to_uuid e JSON da resolução, que já acomodam o vínculo e evitam outra tabela. Ler registros sem o novo campo.
- [ ] Repetir os dois comandos e executar a verificação de PR.
- [ ] Commit `feat(game): projeta opções e registra respostas por golpe`.

## PR 3 · Finta

### Task 7 — Declarar uma ação inteiramente falsa (L9–L10)

- [ ] Criar `TestFeintAction` em S/feint_test.go e D/service/feint_test.go. Contar um teste de Finta e um acerto falso independente quando há golpe. Incluir crítico, erro crítico, Lento, viés da troca e edição. Com Finta 30, acerto falso 26 e repelir 34, comparar a reação com 26 e descontar a diferença de velocidades sobre 8. Verificar barras e movimento real da fuga, zero dano, retorno, Preso, Tenacidade e dano a paredes.
- [ ] Rodar `go test ./internal/domain/match/... -run FeintAction`. Hoje a velocidade é Ligeireza e o golpe pode ferir.
- [ ] Em G/action_mapper.go e S/match_session.go usar o marcador feint existente como declaração única. Normalizar a seleção de Finta no painel pelo contrato, sem duplicar teste na corrente. Validar L9 e L15, distinguir teste avulso e testar a preservação do bônus de L10. Em D/entity/action/bar.go, D/own_act.go e S/chain_happen.go usar o mesmo RollCheck como fonte de Finta e velocidade. Tratar edições de speed e feint como uma leitura. Preservar os dados do acerto falso e ignorar dano desde o sorteio.
- [ ] Em D/service/turn_resolver.go separar colisão falsa de dano real antes de calcular dano bruto. Conservar os custos e ganhos de reações reais. Em G/room.go impedir applyOpenedMove e efeitos no mapa do movimento imitado. Evitar captura e empilhamento em S/match_session.go.
- [ ] Repetir o comando e verificar a média com uma finta e um golpe de verdade.
- [ ] Commit `feat(match): resolve a finta como ação sem efeitos do golpe imitado`.

### Task 8 — Percepção e brecha por oponente (L10–L11, L15, L17)

- [ ] Em S/feint_test.go criar `TestFeintExposure`. Em casos separados, Finta 30 contra Visão 24 ou 42 dá +6 ou −12. Só há brecha no segundo caso. Cobrir −10, −9, zero, visão anulada, troca de perícia, ataque → movimento, Guarda pública concorrente e edição após resposta.
- [ ] Rodar `go test ./internal/domain/match/matchsession -run FeintExposure`. Hoje apenas se registra quem percebeu.
- [ ] Criar S/feint.go com `FeintEdge{Margin int, Exposed bool}` por ator, atrelada a um único alvo, e `(s *MatchSession) FeintAgainst(actorID, targetID uuid.UUID) (FeintEdge, bool)`. Em S/chain_happen.go e S/chain_master.go recalcular a partir da entrada original a cada edição, sem acumular prévias. Fixar o resultado ao fechar. Reusar Visão passiva, leitores adquiridos e edição do mestre. Tratar entrada e remoção de alvo sem rerrolar.
- [ ] Em S/counterattack.go e S/status_effects.go consultar a exposição só no confronto pertinente. Aplicar restrições da Guarda uma vez, inclusive quando coexistir a pública. Evitar criar um status público, evento ou cancelamento global que denuncie o alvo. Reconciliar respostas pela regra de T4.
- [ ] Repetir o teste e confirmar que a leitura repetida não muda margem nem dados.
- [ ] Commit `feat(match): acompanha a leitura da finta por oponente`.

### Task 9 — Encadear, ordenar e gastar a margem (L12–L16)

- [ ] Em D/service/round_scheduler_test.go e S/feint_test.go escrever `TestFeintSequence`. Cobrir o exemplo 24 → 20 → 17 de L13, empate, saldo insuficiente, passagem de round, cadeia longa, atraso com Carga, fechamento sem abertura, chegada tardia, ação já pendente, cancelamento, consumo, interrupção e escolha manual. Demonstrar +4 seguido de +3 dando +3, movimento puro guardando −9, composta recebendo +3 em cada velocidade e troca de alvo descartando a margem.
- [ ] Rodar `go test ./internal/domain/match/... -run FeintSequence`. Hoje escolhe pela chave normal.
- [ ] Em S/feint.go manter por ator origem, ordem de chegada, sucessora, prioridade e margens. Atualizar em S/match_session.go ao enviar, remover, fechar e abrir, inclusive no intervalo após close_turn. Em S/duel_modifiers.go compartilhar os critérios de parada e rederivar a fila antes de escolher. Preservar a declaração, expirar ao perder a janela e separar espera de margem de preferência na fila.
- [ ] Em D/service/round_scheduler.go estender ScheduleInput com o vínculo calculado pela sessão. Usar uma única decisão em SelectNext, AnyEligible, Admits, BestPendingWhere e projeção simulada. Aplicar L13 após a economia normal, mantendo preços e débito por abertura. Evitar dupla subtração e fila sem saída ao atravessar rounds. Em D/entity/action/chain_effect.go e D/service/turn_resolver.go carregar a margem separada do bônus comum. Aplicar por alvo no acerto, ou integral em cada velocidade da composta, ou no teste da próxima finta. Recalcular sempre dos dados originais.
- [ ] Repetir o comando e comparar a ordem prevista pelo mestre à sequência real. Testar cena, fim de batalha, fim da partida e round sem chance de agir.
- [ ] Commit `feat(match): ordena a sequência e aplica a última margem da finta`.

### Task 10 — Projeção, liquidação e histórico (L9–L17)

- [ ] Criar `TestFeintAudience` em G/feint_e2e_test.go, P/round_integration_test.go e internal/app/api/match/get_match_history_test.go. Comparar o JSON de mestre, autor, alvo enganado, alvo que percebeu, terceiro e leitor sem visão. Testar troca de Visão, reconexão, contra-ataque privado e fechamento.
- [ ] Rodar `go test ./internal/app/game ./internal/app/api/match -run FeintAudience` e `go test -tags=integration ./internal/gateway/pg/round -run FeintAudience`. Conferir a falha de sigilo ou de revelação.
- [ ] Em D/service/projection.go, internal/app/wire/actionwire/from.go, G/chain.go, G/message.go e G/room.go projetar a imitação como ação comum para quem não percebeu. Proteger tipo, skillName, condições, passos, opções, dados e identificadores. Manter o total público da velocidade de ataque sem rotular Finta. Na imitação de movimento puro apresentar só a velocidade de movimento. Preservar feint_perceived e a leitura adquirida. Incluir a revelação explícita por actionId na liquidação para quem vê a ação, pois hoje a resolução não carrega feint.
- [ ] Em P/resolution_record.go, internal/gateway/pg/skilltest/chain.go e internal/app/api/match/get_match_history.go preservar vínculo e resultado liquidado com os cortes de leitor, CD oculta e Escondido. Não reconstruir margens a partir da ficha atual. Preservar histórico antigo. Fila, janela e estado transitório seguem a vida da sessão.
- [ ] Repetir os dois comandos e executar a verificação de PR.
- [ ] Commit `feat(game): protege a finta e revela o blefe no fechamento`.

## Verificação e entrega de cada PR

- [ ] Atualizar em paralelo os documentos vivos. Em todos, `docs/dev/match/combat-engine.md`, `docs/dev/api/match-combat-ws.md`, `docs/dev/api/match-history.md`, `docs/documentation-map.yaml` e avisos obsoletos de AGENTS.md. Conferir impacto por caminho, registrar cobertura, lacunas e justificativas.
- [ ] PR 1 cobre saldo, escada, velocidade e exemplo em combate/reacoes.md. PR 2 cobre disponibilidade, conversões, payloads prontos, resposta filha, regras de Guarda e Defesa em testes.md, combate/reacoes.md e combate/efeitos-de-status.md. PR 3 cobre janela, exemplos de fila, imitação, leitura e sigilo em testes.md, combate/acoes.md, combate/reacoes.md e combate/barra-de-acao.md. Caminhos de jogo sob docs/game. Nos PRs 2 e 3 atualizar também `docs/dev/match/skill-tests.md`, `docs/dev/api/match-skill-tests.md` e os documentos de status afetados. Corrigir generalizações antigas, remover só TODOs cumpridos e explicar no commit.
- [ ] Após editar docs/game rodar `go test ./internal/application/rules/`. Rodar `go test ./...`, vet e integração indicados acima. Revisar o diff e o contrato por destinatário. Resultado esperado em todos os comandos de teste é PASS, sem nova falha.
- [ ] Provar em partida local com `go run ./cmd/devseed`, API e game da worktree, mestre e dois jogadores. PR 1 mede fila antes e depois do repelir. PR 2 edita CD após repelir, abre contra-ataque e resposta e confere Vida. PR 3 encadeia duas fintas, testa brecha privada e compara a vez do golpe com a prévia. Usar WS diretamente para verbos ainda sem painel, reconectar e comparar com GET de histórico via curl. Conferir os três fechamentos.
- [ ] Abrir PR explicitando evidências e o que faltou testar. Se restar validação manual, respeitar a proibição de trocar o checkout principal ao preparar o ambiente. Conferir primeiro se `./dev-checkout.sh` pode operar na worktree sem afetar outras sessões. Nunca fazer merge.
