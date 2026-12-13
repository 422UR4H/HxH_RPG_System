# Testes de perícia/atributo — notas do brainstorm (rascunho)

> Rascunho vivo, iniciado em 2026-11-15, logo depois do spec de efeitos de status
> (`2026-11-15-status-effects-design.pt-br.md`, PR #110). Mesmo método: Claude como PO, uma
> pergunta por mensagem com palpite, toda resposta registrada aqui na hora. Não commitar como está.

## ▶ RETOMADA (leia primeiro)

- **2026-12-06: partes 1 e 2 FECHADAS (P1–P25). Spec escrito:** `2026-12-06-skill-tests-design.pt-br.md`
  (mesma pasta), **aprovado pelo dono em 2026-12-07**, com a versão EN. Em conflito, o spec vale.
  O que está abaixo é histórico.

- **Ordem combinada:** parte 1 — o teste que o mestre pede (em lote e individual); parte 2 — a
  corrente de testes de uma action. Estimativa dada ao dono: parte 1 ≈ 15–20 perguntas; parte 2 ≈
  20–30. Sem pressa; fechar bem fechado.
- P1 fechada (o jogador clica; vê o resultado na hora; pode pedir outra perícia).
- P2 fechada (aceita / nega / troca por terceira; dados rolados no clique).
- P3 fechada (4 modos de visibilidade do teste; granularidade por jogador entra, no fim).
- P4 fechada (graus caso a caso; escala de 4 faixas na percepção, mestre decide).
- P5 fechada em 2026-11-19 (status e dano na falha; o mestre marca se o dano pode ser defendido).
- **P6 em andamento (2026-12-05):** modelo da barra dos status de dano por round decidido pelo dono
  (ver "P6" em Decidido); faltam as subperguntas (como a saída desconta, intensidade zerada,
  padrão, Congelando).
- Estimativa dada ao dono em 2026-12-05: faltam ≈ 35–45 perguntas (parte 1 ≈ 12–18, parte 2 ≈
  20–30), sem contar o refinamento do movimento.
- **Antes:** P6 — como se sai de cada status, começando pelo Queimando em pontos (escala
  de 10 do dono). Retomada em 2026-12-05; leitura de Claude: Paralisado/Atônito/Atordoado têm **um**
  valor só (a reserva de saída; o efeito é inteiro), o Preso por coisa ganharia um (a dificuldade),
  e "dois valores" talvez nem vire regra.

## Herdado do spec de status (já decidido — não reabrir)

- Linhas mestras: realidade e cânon, no mesmo nível.
- Rolagem: 2 D10; vantagem/desvantagem **acumulam**, +1 D10 por nível, ficam os 2 melhores/piores;
  cancelam-se uma a uma; números somam. Crítico/erro crítico só de teste; regra em `MatchRules`.
- Só rola quando pode falhar.
- Quem escolhe a perícia é o jogador, na mecânica; a narração tem de refletir; o mestre penaliza,
  anula ou ajusta antes da colisão.
- Card do teste: `Tenacidade 12 contra 20 - Atordoado: 8`. Visibilidade do teste = a do status.
- Pendentes e dados são segredo do mestre até ele abrir.
- Resiliência e demais mentais: teste de atributo (sem perícia). Tato: o pedido diz a face.

## Ficou para este spec (vindo do de status)

- Saídas por ação: soltar-se do Preso (Forçar / Deslizar / action livre contra o Agarrar ou a
  dificuldade da coisa), primeiros socorros (Legerity / Precisão / Forçar; cada dezena tira 1 do
  sangramento), reanimar (contra a barra de afogamento), apagar o fogo, levantar-se.
- Resistência a um status quando a fonte é o mestre (ele dá a dificuldade).
- Furtividade × percepção (Escondido), por observador.
- Dano negativo volta para o atacante; direção preferida: tratar como golpe (Defesa reduz,
  Tenacidade decide o atordoamento). Erro crítico dobra o que volta; acerto crítico reduz à metade.
- Empilhar testes: o mestre acrescenta testes à pilha de um teste. **Só acrescenta, não muda a
  ordem** (dono, 2026-11-15). Incrementar depois; não impedir. ⚠️ **Substituído em 2026-12-05 (P17):** o mestre reordena,
  acrescenta e remove depois de abrir a ação.
- Criatividade e Adaptabilidade como teste de atributo mental dentro da corrente: o mestre dá uma
  CD base (10, 15 ou 20) e falhar prejudica o resultado final.
- Golpe carregado e investida (perícia Carga); queda (pouso com Acrobacia).
- Ideia de configuração futura com dados reais: cada rolagem custa caro.

## Vindo da implementação dos status (dono, 2026-11-19 — spec de status §16.2 e §17)

- **A maioria dos status virá de testes**, muitos das **colisões entre a ação e as reações**: um
  turno aplica status em vários momentos e em vários alvos. Testes **fora de batalha** também
  aplicam status. Os manuais do mestre continuam.
- **O teste tem de preencher a causa** de cada status que aplicar: a ação ou a reação específica do
  turno, mais a identificação do próprio teste (o mesmo campo que o mestre preenche à mão hoje).
  Nunca inferir pela "última reação aberta".
- **Nada fica oculto para sempre:** o mestre revela quando quiser, inclusive depois da partida, e a
  revelação **vale para os testes ocultos** (o teste secreto, a percepção contra Escondido). A
  revelação vale para todos e cobre o que aconteceu até aquele instante.
- **Ampliar quem percebe NÃO revela o passado:** só o comando do mestre revela. O teste de
  percepção poderá fazer um jogador perceber o Escondido daqui para frente, sem revelar o que ele
  fez antes.

- **Face do Tato num teste declarado numa action** (spec de status §16.4, item 38): hoje conta
  como toque, provisório. Na parte 2 (corrente de testes), decidir como a action diz a face.

## Pendências vindas do front (dono, 2026-11-25)

- **Intensidade "não definida"** (pergunta 3 do PD; lacuna L7): **aceito** — Paralisado, Atônito e
  Atordoado sem intensidade **não se recuperam sozinhos** (seguem bloqueando, duram até o mestre
  definir ou tirar); os de vida (Sangrando, Queimando, Congelando, Envenenado) **começam em 1 por
  round**, não "não definidos".
- **Lento — EM ABERTO:** o dono questiona se o "quão lento" deve sair da intensidade; "nem sempre
  precisa ser assim". Não fechar "Lento sem penalidade = desvantagem" (era palpite de Claude).
- **Dois valores por status — EM ABERTO, importante** (dono): muitos status precisarão de **dois
  números**: um ligado ao **teste para escapar/sair** do status e outro à **intensidade** dele.
  Nem todos têm os dois; alguns têm (o Lento pode ser um; os de dano por round podem ser afetados).
  Exemplos para discutir: Queimando (HP por round + dificuldade de apagar), Preso (dificuldade de
  soltar-se), Paralisado/Atônito/Atordoado (hoje um número faz os dois papéis). Resolver aqui, junto
  com as saídas por ação. Muda a forma dos parâmetros dos status no back.
- **Queimando e Congelando numa escala de 10** (ideia do dono, 2026-12-05, ainda em desenho): a
  cada 10 pontos no status, perde 1 de HP por round (ex.: Queimando 25 → 2 por round). Destrinchar
  junto com os dois valores.

## Para o refinamento do movimento (dono, 2026-12-04, vindo da F3 do front)

- **"No ar" com a altura como número**: o número do status diz quão alto o personagem está (melhor
  que o `z` da peça). Hoje o `airborne` não tem parâmetro; conversa com a queda (fator de altura).
- **Carregar personagens**: um carrega um ou mais (corpo, desacordado, paralisado…), na mesma casa;
  altura só nos ombros, num salto sobre outro etc.
- **A pilha se abre ao tocar** para escolher a peça (ou as peças) numa casa com várias.
- **Lento vai para o refinamento do movimento** (dono, 2026-12-05). Direção do dono, a fechar no
  fim: o número do Lento **sai direto do teste que gera a barra de `moveSpeed`** do movimento usado
  (andar com Accelerate → reduz o teste de Accelerate; shift → reduz o de Breake). Combina testes e
  movimento; "não parece complexo". Até lá fica como está no back (`penalty`).
- **O dono está repensando o movimento** (2026-12-05): escapar com salto, ou com o próprio dash,
  deve poder levar o personagem a **mais casas**. Ainda em desenho; por isso os **testes vêm antes**
  do movimento.

## Decidido

### P1 — fluxo do teste pedido pelo mestre (dono, 2026-11-15)
1. O mestre monta o pedido: personagens (um, vários, todos), perícia/atributo (no Tato, a face),
   dificuldade e, se quiser, o status que a falha aplica. **Viés e modificador ele põe ANTES de
   enviar.**
2. **O jogador aperta um botão para rolar** (padrão). Será **configuração da partida/campanha**
   (a alternativa é o sistema rolar sozinho).
3. **Clicou, já vê o resultado final**: o servidor rola e devolve para ele e para o mestre. Se o
   teste for **público**, aparece na mesa para todos. "Depois de enviar, os jogadores clicam e aí
   já foi."
4. **O jogador pode "pedir" outra perícia/atributo** no próprio momento de rolar. Aí depende de o
   **mestre aceitar ou negar** para ver o resultado.
5. **NPCs: o sistema rola sozinho**; o mestre não clica em nada.
- **Dados físicos (futuro, a prever no desenho):** haverá regras de rolagem presencial; o mestre
  define quais rolagens são do sistema e quais são de dado físico — inclusive se os testes em lote
  são físicos e, nesse caso, se os dos NPCs ele rola ou o sistema rola. Ele quer poder **mudar a
  configuração com a partida rolando** (automatizar o que trava; pedir dado físico para dar
  emoção). O fluxo não deve mudar muito. Ainda indefinido quem digita os valores (provavelmente os
  jogadores; o mestre edita antes de fechar o turno). **Construir o caso padrão já pensando que
  "quem produz o número" é trocável.**

### P2 — pedido de troca de perícia (dono, 2026-11-15: "palpite perfeito")
- O servidor **rola os dados no clique**, mesmo com a troca pendente, e guarda sem mostrar ao
  jogador (ninguém pede a troca depois de ver o resultado).
- O mestre **aceita, nega ou põe uma terceira perícia/atributo** (acréscimo do dono).
- Aceita (ou troca por uma terceira): os mesmos dados valem com o valor de teste da perícia que
  ficou; ao decidir, o mestre pode ajustar dificuldade e viés (viés acrescenta/retira dado, como já
  ocorre no teste passivo).
- Nega: os mesmos dados valem com a perícia original; o jogador não clica de novo.
- Só aquele jogador espera; o resto do lote segue.
- O pedido é só a perícia, sem texto; a justificativa vem na narração.

### P3 — o que o jogador vê do teste (dono, 2026-11-15)
Quatro modos, escolhidos pelo mestre no pedido:
1. **Dificuldade explícita já no pedido** — o jogador a vê **antes** de clicar (acréscimo do dono).
2. **Dificuldade só depois da rolagem** (padrão proposto por Claude; aceito).
3. **Dificuldade escondida** — vê o próprio resultado e "passou/falhou", sem o número.
4. **Teste secreto** — o mestre rola pelo personagem; o jogador não participa. Caso mais extremo
   (dono): **o jogador nem sabe que houve teste**; só o mestre vê. É o da **percepção contra
   Escondido**: se falham, não ficam sabendo de nada.
- **Graus de sucesso na percepção** (dono): saber que **existe alguém** à espreita (parado ou
  seguindo) → saber **mais ou menos a direção** → saber a **localização exata**.
- **Granularidade por jogador** (quem percebeu vê, os outros não): o dono está "quase certo" de que
  deve ser implementada de uma vez; aceita deixar **para o final**. Recomendação de Claude: entra no
  escopo, como última fase — sem ela a percepção por personagem não tem efeito. ⚠️ **Enriquece o
  spec de status** (§5.3 Escondido, §9): atualizar lá ao fechar a parte 1.
- **Para as docs de jogo (dono, importante):** o jogador clica para rolar porque os dados do sistema
  usam **aleatoriedade real**, não um gerador pseudoaleatório; o clique "passa pela mão do
  jogador" e por isso faz diferença. Deixar isso explícito na doc de testes/dados.

### P4 — graus de sucesso e de falha (dono, 2026-11-15)
- **Caso a caso, sem faixas gerais** (palpite de Claude, aceito "pelo menos nesse início"): todo
  teste mostra a **margem** (sobra/falta) ao mestre; o jogador a vê conforme o modo do teste. Só os
  testes com regra própria usam a margem sozinhos (atordoamento, queda, percepção × escondido). No
  futuro pode vir uma regra mais padronizada.
- **Percepção contra Escondido — escala do dono**, pela sobra sobre a Furtividade:
  | Sobra | O que percebe |
  |---|---|
  | 0 a 4 | que existe alguém à espreita |
  | 5 a 9 | uma noção da direção |
  | 10 a 14 | noção mais precisa da direção e da distância |
  | 15 ou mais | exatamente onde está |
  O sistema **sugere** o grau; **o mestre toma a decisão final** (exibe ou não, dá a noção que
  quiser). Valores padrão, ajustáveis.

### P5 — o que a falha num teste pedido causa (dono, 2026-11-19: "análise perfeita")
- **Na falha, um ou mais status** (opcional), com os campos de cada um (Caído; Queimando 2; Visão
  anulada). Sem nada marcado, o teste só informa e o mestre narra.
- **Na falha, dano** (opcional; valor ou dados), para armadilha, desabamento, explosão. Entra como
  **golpe que pegou**: defesa reduz → dano final sai do HP → teste de atordoamento (Tenacidade).
- **O mestre marca no pedido se aquele dano pode ser defendido** — numa explosão ou desabamento,
  "defender" é discutível (dono: "a melhor decisão").
- **"Metade no sucesso"**: marca opcional (quem se joga a tempo leva parte do estrago).
- Sucesso que aplica status: fora; o mestre aplica na mão.

### P6 — status de dano por round: intensidade e barra (dono, 2026-12-05)
- **Categoria "dano por round"** (o dono chama de DPS): Sangrando, Queimando, Envenenado — e
  Congelando, salvo o que a conversa dele com o Asfixiando decidir (pergunta 5 do front). **A
  categoria inteira segue a mesma regra.**
- O número do status é a **intensidade**. A cada round a intensidade **entra numa barra**; **cada
  10 na barra = 1 de HP perdido**; o que sobra fica de **reserva** para o round seguinte (a mesma
  ideia de acúmulo que o jogo já usa na reserva dos turnos).
- A intensidade **sobe** quando o status é aplicado de novo (soma) e **desce** quando alguém o
  trata (apagar o fogo, socorro). A barra guarda só a reserva.
- Exemplo do dono (Queimando):
  | Round | Intensidade | Barra (reserva + intensidade) | HP perdido | Reserva |
  |---|---|---|---|---|
  | 1 | 9 | 0 + 9 = 9 | 0 | 9 |
  | 2 | 9 | 9 + 9 = 18 | 1 | 8 |
  | 3 | 9 + 5 = 14 | 8 + 14 = 22 | 2 | 2 |
  | 4 | apagou parte: 14 → 8 | 2 + 8 = 10 | 1 | 0 |
- **Onde aparece:** no mesmo lugar da barra de afogamento (o Asfixiando). Com mais de um status
  da categoria, as barras **se empilham no mesmo tamanho de uma só**, sem distorcer.
- Substitui o "dano por round começa em 1" e o "cada dezena tira 1 do sangramento" (de HP por
  round para intensidade); muda o `hpPerRound` do back.

- **P6.1 — quanto o tratamento tira** [dono aprovou a recomendação de Claude, 2026-12-05]: o
  **resultado inteiro da rolagem** sai da intensidade, sem dificuldade. Ex.: Queimando 30, o aliado
  joga água e rola 18 → sobra 12. É o "cada dezena tira 1" do Sangrando, agora em intensidade.
  Confirmado: o dano é **por round**.
- **P6.2 — intensidade zerada** [dono, 2026-12-05]: o status **sai na hora**. A reserva da barra
  funciona como **decimal** (décimos de 1 HP): é **arredondada para o inteiro mais próximo** e faz
  um **último desconto** na vida. Como a reserva vai de 0 a 9, o resultado é −1 de HP ou nada:
  0–4 → nada; 5–9 → −1 (o 5 sobe: leitura de Claude, arredondamento comum).
- **P6.3 — intensidade na aplicação manual** [dono, 2026-12-05]: **o mestre define o valor**. O campo
  vem **preenchido com 10** (= 1 de HP por round, o ritmo de hoje) e **aparece aberto logo de
  cara** na tela de aplicar, para ele mudar se quiser (não escondido atrás de um "mais opções").
  Aplicado por teste: a intensidade vem do teste (a decidir na parte 2).
- **P6.4 — "Tirar" do mestre** [dono aprovou a recomendação de Claude, 2026-12-05]: tirar na mão
  **não** dá o último desconto (é correção ou narração). Para o desconto, o mestre **zera a
  intensidade pela edição**, e vale a regra da P6.2. ⚠️ Back: a edição precisa aceitar intensidade
  **0** nesses status (hoje o mínimo é 1), e 0 = sai com o último desconto.
- **P6.5 — Envenenado não enfraquece sozinho** [dono, 2026-12-05]: depende de cada veneno. Uma
  cobra brava mata se não houver tratamento; outro veneno pode baixar a intensidade com o tempo.
  Isso é do **veneno** (Itens/Habilidades, ainda longe). Por ora: sai por tratamento, antídoto ou
  edição do mestre. Mesmo padrão para o Queimando que "apaga sozinho": narração, mão do mestre.
- **P6.6 — perícias para apagar o fogo** [dono aprovou a recomendação de Claude, 2026-12-05]: o
  jogador escolhe, a tela sugere, o mestre ajusta.
  | Jeito | Perícia | Quem faz |
  |---|---|---|
  | Rolar no chão | Acrobacia | só o próprio; **fica Caído** depois |
  | Abafar (pano, mãos, terra) | Legerity | o próprio ou um aliado |
  | Jogar água | Precisão | um aliado |
  Muita água à mão = bônus do mestre (como o kit médico). **Do lado do mestre** [dono]: opção de
  **tirar a perícia e rolar só o dado puro** nesses tratamentos; do lado do jogador fica como está.
  (Pedido para estes casos; não promover a regra de todo teste sem o dono.)
- **Conversão, sem pergunta** [Claude]: o inconsciente que sangra segue rolando **Cura** a cada
  round, e agora o resultado sai da intensidade (P6.1). Sangrando por cair abaixo de 0 começa em
  **10** (era 1 por round). Mesmo comportamento de antes.
- **Para a parte 2:** tratar (apagar, socorrer) é **ação declarada**, como sair do Preso; em que
  ponto do turno e se gasta a ação de quem trata, decidir na corrente de testes.
- **Quem vê a barra** [Claude, 2026-12-05]: quem vê o status vê a barra e a reserva (mesma regra do
  número na F3). Fora da batalha, a barra segue a resolução em lote do relógio (spec de status §10),
  com a prévia ao mestre antes de confirmar o avanço.

### P7 — Preso por uma coisa (dono, 2026-12-05: "sua leitura é boa")
- O mestre dá a **dificuldade da coisa** ao aplicar. Soltar-se é **passa ou falha, de uma vez**, sem
  reserva; falhou, tenta de novo na próxima ação. Mesmo jeito do Preso por alguém (disputa contra o
  Agarrar).
- **Dificuldade rolada** [dono — vale para **todo lugar em que o mestre digita uma dificuldade**, não
  só aqui]: o mestre pode **rolar dados** em vez de digitar. Padrão: **o dado da mesa** (2 D10 na
  regra de hoje; numa mesa que rola D20, D20 — o dado vira configuração da mesa). Uma opção abre a
  escolha de **outros dados** que ele quiser rolar.
- **Fogo** [dono]: pode aumentar ou diminuir, mas **fica estável até alguém fazer algo** (o mestre ou
  um tratamento). Confirma a P6.5.
- **P7.1 — dificuldade rolada vale uma vez** [dono: "sua leitura é perfeita", 2026-12-05]: rola ao
  aplicar o status e o número fica para todas as tentativas, até o mestre editar (a coisa não muda a
  cada puxão). Com alguém segurando, a disputa contra o Agarrar se repete a cada tentativa.
- **Dificuldade pública por escolha do mestre** [dono, 2026-12-05]: o mestre pode deixar a
  dificuldade **pública** independentemente do resto. É o modo 1 da P3 ("dificuldade explícita"),
  escolhido **ao aplicar o status** e válido para todas as tentativas; os outros modos da P3 também
  servem. Padrão: o da P3 (dificuldade mostrada depois da rolagem). ⚠️ Este número **não** segue a
  regra da F3 ("quem vê o status vê o número"): é dificuldade de saída, e segue a escolha do mestre.
- **P7.2 — quem segura sai de cena** [dono aprovou a recomendação de Claude, 2026-12-05]: se quem
  segura fica Atordoado, cai, morre ou se afasta, o sistema **avisa o mestre**, e a opção padrão do
  aviso é **soltar** (o dono: continuar preso só em cenários bem específicos). O Preso por alguém
  **guarda quem segura** (como o Controlado guarda quem controla); a tela de aplicar ganha "Preso por:
  personagem ou coisa". Soltar de propósito é ação de quem segura, sem teste.

### P8 — sentido que se recupera (dono aprovou a recomendação de Claude, 2026-12-05)
- Na saída 2 dos sentidos (o corpo se recupera: clarão, estouro, areia), igual ao Atordoado: o que
  faltou no teste de entrada vira **pontos de recuperação**; a cada round o sistema rola a perícia
  da origem e desconta; zerou, o sentido **volta inteiro**. Ex.: clarão 20, Tenacidade 12 → Visão
  anulada com 8 pontos; rolou 10 no round seguinte → voltou.
- **É o caso real dos "dois valores"**: o tamanho do prejuízo (desvantagem e/ou penalidade) + os
  pontos para sair. Só na saída 2; as saídas 1 (a causa) e 3 (tratamento) não têm número de saída.
- **Debilitado** usa as mesmas três saídas → mesma regra.
- Aplicação manual: o mestre escolhe a saída; na 2, digita os pontos ou deixa "não definida" (não
  se recupera sozinho até ele definir — a regra que já vale para Paralisado/Atônito/Atordoado).

### P9 — o número da Furtividade (dono: "perfeito!", 2026-12-05)
- Rola **ao se esconder** e **de novo a cada movimento** do escondido; vale sempre o **mais
  recente**. Ex.: atrás do caixote, 22; esgueirou-se até a coluna, rolou 14 → mais fácil de
  perceber. Número é segredo do mestre; o jogador do escondido vê o próprio resultado (P1).
- **"Esconder-se mais"** [dono]: enquanto Escondido, o jogador **pode pedir outro teste de
  Furtividade** a qualquer momento, mesmo parado. O novo resultado substitui o anterior — pode
  piorar e acabar revelando ("fazer besteira").

### P10 — quando os outros percebem o escondido (dono, 2026-12-05)
- **Automático, toda vez que o escondido rola Furtividade** (esconder, mover, "esconder-se mais"):
  para cada personagem que poderia notá-lo (visão daquela casa ou perto o bastante para ouvir), em
  segredo, comparado com a Furtividade; o mestre recebe a sugestão da escala da P4. **É teste
  passivo: usa o valor base, sem dado** [dono]. (Vale a regra que já existe: viés do mestre num
  passivo o torna rolado.)
- **Procurar de propósito** (o jogador declara, ou o mestre pede): **aí rola o dado** [dono]. Também
  em segredo; quem falha não fica sabendo de nada.
- Não rola a cada round (seriam rolagens secretas demais sem nada a dizer).
- **Perícia:** padrão **Visão**; o mestre ajusta. **Botão do mestre** [dono]: preenche, para cada
  personagem que pode perceber, a **perícia de percepção mais forte dele**.
- **REGRA GERAL — teste passivo usa o valor base** [dono, 2026-12-05: "fechado"]: **todo** teste
  passivo usa o valor base, sem dado. Só rola dado quando o personagem **faz algo ativamente**.

### P11 — o lote enquanto o mestre espera (dono, 2026-12-05: "quase perfeita")
- Lista do lote com o estado de cada um: **aguardando** · **rolou** (com o resultado) · **pediu
  troca** (Aceitar · Negar · Trocar, P2). NPCs já aparecem como "rolou".
- **Fechar o teste: duas opções do mestre** [dono] (no lugar do "Rolar por ele" de Claude):
  1. **rolar por todos que faltam e fechar** — sem penalizar;
  2. **fechar sem rolar por quem não rolou** — penaliza quem não rolou.
  Nomes curtos e explícitos (proposta de Claude em discussão, ver P11.1).
- **Sem tempo-limite automático** agora. **Futuro** [dono]: uma configuração de tempo-limite, que
  servirá também para as reações.
- **Cancelar o lote: fora por ora** [dono]. Pode vir no "Desfazer", que o dono ainda vai implementar.
- **P11.1 — como fechar o lote** [dono, 2026-12-05] (substitui os dois botões): uma **checkbox
  "Rolar por quem falta"** + o botão **"Concluir"**. Marcada: o servidor rola por quem falta e
  fecha, sem penalizar. Desmarcada: fecha e quem não rolou **falha** (com o que a falha aplica, P5;
  o card mostra "não rolou" no lugar do resultado). **Vem marcada por padrão** (padrão = não
  penalizar). **O sistema grava a escolha do mestre**: a próxima abre como ele concluiu a última,
  até ele mudar. Onde grava [Claude]: por mestre (usuário), em todas as partidas dele — é estilo de
  mesa, não da partida.

### P12 — o que é "passivo" (dono, 2026-12-05: "gostei da sua leitura")
- **Resistir e recuperar continuam rolando dado** (recuperação a cada round, aguentar atordoamento/
  fogo/veneno, ficar consciente, Cura de quem sangra desacordado): é o corpo lutando, a incerteza
  faz parte da cena.
- **Passivo = sobretudo o teste rolado sem o personagem saber** (a percepção automática da P10; a
  defesa padrão e a esquiva por reflexo, que o jogo já chama de passivas). **Sem definição
  estrita** [dono]: ajusta-se caso a caso depois.
- O dono questionou a recuperação **fora da batalha** pelo valor médio (spec de status §10, "Tempo
  fora do round", marcada **[Claude — revisar]**, nunca revista): ver P12.1.
- **P12.1 — recuperação fora da batalha rola dado** [dono aprovou a recomendação de Claude,
  2026-12-05]: quando o relógio pula, o sistema **simula round a round com dados de verdade** até o
  status sair ou o tempo acabar (são poucas rolagens: para quando os pontos zeram). Mesma regra
  dentro e fora da batalha. **Substitui** no spec de status §10, "Tempo fora do round" (PT e EN),
  a linha "Recuperação … usa o valor médio da rolagem por segundo … Sem rolagem" — aplicar na
  arrumação dos docs (o checkout principal do back está em `fix/private-campaign-member-access`,
  branch de outra sessão; não editar arquivo versionado ali).
- O dono lê que, na prática, o mestre não pulará tempo com testes em andamento (pula pouco ou
  termina os testes antes). O aviso antes do salto (spec §10: quem perderia HP, morreria ou cairia
  inconsciente) **está no spec mas ainda não existe no código** (o relógio não olha os status hoje;
  dano por round também não existe ainda). Com ele, o mestre cancela o salto ou segue sabendo da
  consequência.

### P13 — empate (dono, 2026-12-05)
- **Atingiu a CD, passou.** CD = **Classe de Dificuldade**: atingir é sucesso. Quem faz o teste vence
  o empate, contra uma CD ou contra a rolagem de outro (Preso: Forçar 18 × Agarrar 18 → solta).
  Igual ao combate (esquiva ≥ acerto) e à P4 (sobra 0 percebe).
- **Leitura para a narração** [dono]: empate é **sucesso custoso** — passou, mas não foi fácil. Vai
  para as **docs de jogo da partida** (que o site ainda não exibe em lugar nenhum).
- **Fora daqui:** disputas sem CD, como a dos turnos. O dono ainda não pensou nelas; não interferem
  nos testes agora.

### P14 — lote: valor para todos, ajuste por personagem (dono, 2026-12-05: "perfeito", era o desenho dele)
- CD, viés e modificador: o mestre põe **um valor para todos** (se quiser) e **ajusta por
  personagem** na lista do lote (se quiser). Ex.: explosão CD 15 em Acrobacia; o Gon colado na
  bomba, CD 20; o Killua atrás da pilastra, vantagem.
- O status e o dano da falha (P5) seguem a mesma regra.
- O modo de mostrar a dificuldade (P3) é **um só para o lote** [Claude].

### P15 — o jogador envia testes pelo painel de ação (dono, 2026-12-05)
- **Não existe botão "Pedir teste".** No **painel de ação** (bottom sheet), o jogador **arrasta para
  cima** e aparecem outras opções abaixo; entre elas, **os testes** que ele pode escolher.
  Selecionar: **tocar** marca/desmarca; **tocar e segurar** seleciona mais de um. O **"Enviar"** é o
  mesmo do envio de ação.
- **Ação + teste numa ação só.** Ex.: salto mortal sobre o alvo e golpe de espada → seleciona o
  **movimento**, o **ataque** e a perícia **Acrobacia**, e envia tudo junto. Ou só um teste (ex.:
  Furtividade). Vai para as **docs de jogo**, com exemplo.
- **Sempre passa pelo mestre** — inclusive "esconder-se mais" (P9) e "procurar" (P10): os jogadores
  não saem rolando sozinhos. Contra o que comparar vem **pré-configurado** ao mestre sempre que
  possível, mas a decisão é dele (subjetividade e narrativa da campanha).
- **Entra na fila** como qualquer ação, pela `actionSpeed`; o mestre pode abri-la antes, como já
  pode hoje. Isso responde "pedir um teste gasta a ação?": **é ação (ou parte de uma)**.
- **Dados rolados no instante em que o jogador envia** (como na P2). Se o mestre nega, negou.
- **O mestre** ajusta o que quiser na ação da fila. Hoje **o mestre não cancela ação de jogador**
  (`cancel_action`: cada um cancela só o que declarou; contrato WS). Por isso [dono]: o mestre
  **cancela/remove/nega só o teste** — numa ação com teste, tira o teste e a ação segue; num teste
  sozinho, negar o tira da fila [leitura de Claude].
- Descartado: o "lote de um só" de Claude (o dono não entendeu; não faz falta).
- **Adendo** [dono, 2026-12-05]: além de negar, o mestre pode **alterar o teste** enviado pelo
  jogador (perícia, CD, viés…), conforme a narração e o contexto. É a P2 (aceitar / negar / trocar
  por uma terceira) estendida ao teste enviado pelo painel.

## Parte 2 — a corrente de testes de uma ação

### P16 — o teste dentro de uma ação (dono, 2026-12-05: "sua leitura é muito boa")
- **A margem passa para o teste seguinte da mesma ação.** Passou: a sobra vira **bônus** no seguinte
  (Acrobacia CD 15, tirou 20 → ataque +5). Falhou: a falta vira **penalidade** (tirou 11 → −4).
- **CD:** em geral **o mestre dá**. A do **salto** será **calculada pelo sistema**, pelo número de
  casas que o personagem tenta percorrer — refinar no **movimento**.
- **Falha que derruba a corrente** [dono]:
  - se a falha leva o mestre a aplicar algo como **Caído**, o **ataque também falha** sozinho;
  - o sistema **falha o resto da corrente automaticamente** quando a falta é **10 ou mais**;
  - o personagem **pode levar dano** por isso, sobretudo quando "cai".
- O que a narração ganha além do número (chegar às costas, pegar desprevenido) é do mestre.
- **Botões de CD rápida** [dono, 2026-12-05]: o mestre clica em vez de digitar. Régua inicial do dono
  (personagens deste jogo são fortes): **10** super fácil · **15** fácil · **20** moderado · **25**
  difícil · **30** muito difícil · **40** extremamente difícil. É relativa ao nível: para o Kuroro,
  40 é fácil em muitas coisas; talvez 80 seja difícil para ele. **Enriquecer depois**, quando houver
  fichas de nível alto para medir a régua.

### P16.1 — a corrente que falha sozinha (dono aprovou as recomendações de Claude, 2026-12-05)
- **O que veio antes vale; o que vinha depois não acontece** (o salto falhou por 12 → o ataque nem
  rola; um movimento anterior ao salto aconteceu).
- **O sistema sugere a consequência, o mestre confirma** (ex.: "Caído + dano de queda"; aceita,
  ajusta ou tira).
- **Dano de queda** [dono]: a **mesma regra de queda** do spec de status (§ "Queda": fator de altura
  + o que faltou no pouso − Defesa; pouso com **Acrobacia**; sem chance de reagir, altura − Defesa).
  Não é defendido como golpe. Valor e onde a peça cai: refinamento do movimento. Em aberto para o
  movimento [Claude]: o próprio teste de salto que falhou serve de pouso, ou rola outro?
- **A ação conta como usada.**
- **Guarda aberta** [dono]: nesses casos de falha o personagem **fica com Guarda aberta**. A regra da
  Guarda aberta é a do spec de status (§5.4): sem esquiva por reflexo, sem repelir, defesa só
  rolada, escapa com desvantagem — **não** é vantagem para o atacante.
- **Guarda aberta + percepção** [dono, 2026-12-05]: quem está com Guarda aberta tem **desvantagem em
  qualquer teste de percepção**. ⚠️ Acrescentar ao spec de status (§5.4 e a tabela da Guarda aberta)
  na arrumação dos docs.

### P16.2 — o salto que falha (dono, 2026-12-05 — "o que acha desse desenho?"; Claude: coerente)
- **Salto como deslocamento numa superfície, falhou no salto:** **não necessariamente cai**. O salto
  deu certo; faltou velocidade para chegar à outra casa naquele turno/round → fica **No ar**
  (exposto) por mais tempo. Cai só se o mestre quiser. Ficar no ar é perigoso: vários oponentes, um
  escondido, armas de longo alcance. (Já batia com o spec de status: "No ar perdura quando o teste
  de salto falha e ele não chega à casa alvo no turno".)
- **Salto sobre um precipício, falhou:** outro cenário (a queda do precipício).
- **Salto mortal (Acrobacia):** a falha é **na Acrobacia**. Pelo **patamar do 10**: falhou por **10
  ou mais → cai**. Dano pela regra de queda (a Defesa reduz). Falhou por menos de 10: só a
  penalidade que passa ao ataque (P16).

### P17 — a ordem da corrente (dono, 2026-12-05 — "de suma importância"; refinar mais, com o movimento)
- **Problema que o dono já estava resolvendo, agora maior.** Existem **duas barras**, `moveSpeed` e
  `actionSpeed`. Numa ação de ataque combinada com movimento, o jogador pode:
  - deixar cada um resolver na vez da sua barra (o mais rápido primeiro);
  - atacar primeiro e mover depois, ou o contrário;
  - atacar **no meio** do movimento. Com 1 casa só, o "meio" não existe (ataca da primeira ou da
    última, a adjacente: 2 opções). Com **dash ou salto** de várias casas, pode atacar de **qualquer
    casa** do percurso.
  - E agora entra o **teste de perícia** na mesma corrente.
- **Ideias do dono, em aberto:** rever a existência de **duas barras de speed**; ou fazer o **início
  de alguns movimentos** (dash e salto — o salto é um movimento do tipo dash), que começam com
  **Accelerate**, **partirem da barra de `actionSpeed`**. Notas do dono sobre os testes de movimento:
  Accelerate é teste **rolado** (não usa valor base); mover com **Brake** usa o **valor base**;
  **Deslizar** não usa valor base, é rolado. **Gravar tudo: refinar com o dono** (junto do movimento).
- **Por ora, em alto nível** (ou só no back, sem a jornada do front): o **jogador ordena como
  preferir**. O **padrão** é a ordem em que ele toca, mas o **encadeamento tem de ficar explícito**
  para ele poder **reordenar**. Opções do jogador: a velocidade natural das barras; agir só depois
  de atacar; atacar antes de agir; e onde entra o teste de perícia.
- **Mortal + ataque "durante" o mortal:** pelo critério "**o que começou a acontecer primeiro**", a
  ordem colapsa em **movimento → teste → ataque**.
- **O mestre reordena** [dono] — **muda a regra de 2026-11-15** ("só acrescenta, não muda a ordem"):
  depois de **abrir a ação** (o momento em que o jogador narra e o mestre pode ler a combinação de
  outro jeito), o mestre **muda a ordem como quiser**, **acrescenta testes onde quiser** e **remove
  testes**.
- **O mestre prevê o resultado** (os dados são dele antes de abrir) e pode **acrescentar um teste
  por causa de uma falha ou de um sucesso previsto**. Ex.: há um oponente escondido que ninguém viu;
  o personagem salta muito bem e acerta a Acrobacia → o mestre pede **percepção**, porque girar no
  ar deu a ele uma perspectiva nova.
- **O mestre interfere no meio da corrente** [dono]: pode **tirar as "pendências"** que o personagem
  pagaria por errar um teste no meio do caminho, ou **acrescentar a penalidade** que o sistema não
  pôs por não ser o comportamento padrão da regra.
- **Precipício** [dono, 2026-12-05]: o padrão do sistema num salto que falha é ficar No ar por mais
  tempo; a queda num vazio é do mestre. Mas **já existe a parede do tipo "terreno"**, que pode
  indicar precipício: se o personagem salta sobre um terreno, o sistema **já deixa isso explícito ao
  mestre**. Evoluir no futuro.

### P18 — teste acrescentado no meio da corrente (dono, 2026-12-05: "perfeito")
- Dentro de uma ação, **o sistema rola na hora em que o mestre acrescenta** (o jogador já agiu ao
  enviar; esperar o clique travaria a mesa). Resultado é segredo do mestre até abrir; o jogador vê
  conforme o modo da P3 (a percepção pode ser secreta). Fora de uma ação, segue a P1 (o jogador
  clica).
- **Futuro** [dono]: o jogador poderá rolar também esses testes, talvez por **configuração da
  partida**. ⚠️ **Para o tech lead e o implementador:** desenhar de modo que isso entre depois sem
  refazer — é o mesmo princípio da P1 ("quem produz o número é trocável": sistema, clique do
  jogador, dado físico). Não construir agora; só não fechar a porta.

### P19 — o dano que volta (dono, 2026-12-05: "perfeito")
- Fecha a direção de 2026-11-15: o que volta é **um golpe no atacante** — **Defesa reduz**, depois
  **Tenacidade** decide o atordoamento sobre o que recebeu. **As duas roladas** (o corpo aguentando
  o tranco, como as resistências da P12). Ex.: soco de 20 em defesa 50 → voltam 30; Defesa 22 →
  recebe 8; Tenacidade contra 8. Crítico: erro crítico no acerto dobra o que volta; acerto crítico
  reduz à metade (já decidido).
- Status no membro que bateu (Lesionado, dormente): **do mestre**; o sistema não sugere.
- **Ataque de longe NÃO sofre o dano que volta** [dono — explicitar no spec]: arma ou habilidade de
  alcance. O dono tem um card no board para **refinar as armas**: elas ganharão a categoria
  **corpo a corpo / à distância**, e as à distância não sofrem o rebote. Algumas corpo a corpo
  (espadas, talvez) podem também não sofrer — a estudar; talvez o dano vá **para a própria arma**
  (dano no gume). Refinar no card das armas.

### P20 — a face do Tato numa ação (dono, 2026-12-05) — fecha o item 38 do spec de status
- O jogador escolhe **Tato** e vai sempre **toque**; **sem seletor de face** para o jogador. O
  **mestre muda** a face, se quiser.
- Por quê [dono]: o jogador dificilmente pede um teste de equilíbrio ou de preempção do nada; esses
  são mais "passivos" (o sistema ou o mestre os dispara). Tatear para achar algo é um pedido natural.

### P21 — golpe carregado (dono, 2026-12-05: "concordo com tudo", com ajustes)
- **Carga entra na corrente antes do ataque.** A sobra vai para o **dano** e para a **velocidade do
  golpe** — **não** para o acerto (precisão). Falhou: a falta vira penalidade.
- **Falhou por 10 ou mais** [dono]: "sair sem força nenhuma é ruim" → **lesão**, ou um **teste para
  não ficar Lesionado** (ver P21.1).
- **Duas velocidades** [dono]:
  - a velocidade **"de" ação** (a posição na fila) **cai**: carregar demora, a ação sai mais tarde;
  - a velocidade **"da" ação** (a do golpe quando é desferido) **sobe**. Não aumenta precisão nem o
    acerto em si; o golpe é mais rápido.
  - O código já separa as duas: "a velocidade que rolou e a posição na fila deixaram de ser a mesma
    coisa" (`docs/dev/match/combat-engine.md`, chave da fila = média − (n−1) × preço; duas ações do
    mesmo personagem no round). Confirmado por Claude, 2026-12-05.
- **O jogador escolhe quanto carregar**: troca velocidade **na fila** por **dano** e velocidade **no
  golpe**.
- **Para enriquecer no fim** [dono]: perder posição na fila faz perder acerto por um lado, mas o
  golpe mais rápido devolve acerto por outro. Registrado; o cenário mínimo já fica destravado sem
  isso.
- **Investida** (Carga + momentum correndo): refinamento do **movimento**.
- **P21.1 — Carga falhou por 10 ou mais** [dono aprovou a recomendação de Claude, 2026-12-05: "perfeito"]:
  **teste de Tenacidade contra o que faltou** na Carga (faltou 13 → CD 13). Falhou → **Lesionado
  (machucado)**, padrão **no domínio do ataque** (lesão ao atacar); o mestre troca o domínio ou a
  perícia. O golpe sai com a penalidade no dano.

### P22 — agarrar (em refinamento, dono 2026-12-06)
- Perícias de Força: **Force / Grab / Charge** (Forçar / Agarrar / Carga). **Grab é para agarrar.**
  A **ação de agarrar** = o personagem escolhe o alvo e toca na perícia **Agarrar**.
- Acerto hoje: **Precisão (Accuracy) + a proficiência da arma**; o motor já aceita outra perícia no
  acerto ("Accuracy ou a perícia da ação", `deriveHit` em `turn_resolver.go`).
- **Qual perícia no "acerto" do agarrar** — dúvida do dono: Precisão, `actionSpeed` (funciona como
  velocidade de ataque) ou Rapidez (Quickness: velocidade corporal, mudanças de postura). Ver P22.1.
- **Contra esquiva ou repelir**, não contra defesa [dono]: a defesa não serve para muita coisa
  contra um agarrão.
- **A disputa pode continuar depois** [dono] (as tentativas de sair do Preso).
- **Esmagamento** [dono]: tudo o que o Agarrar passar do teste do alvo (o Forçar) **vira dano**. Não
  existe "escolher bater" no agarrar (descarta o item 4 de Claude). Reduz com Tenacidade ou Defesa?
  Ver P22.1.
- **Ataque + Agarrar marcados juntos** = vai da narração: puxar o braço, a roupa, o cabelo, ou a
  própria arma de alguém para atacá-lo. Esse agarrar é com **Precisão** [dono]. O mestre edita
  essas coisas para esses cenários.
- ⚠️ **P13 — correção de Claude (2026-12-06), a confirmar com o dono.** A síntese "quem faz o teste
  vence o empate" estava errada para disputas: o motor já diz **"empate favorece o defensor"**
  (acerto × esquiva e × defesa; `combat-engine.md`, "A colisão, na ordem das regras"). Síntese
  proposta: **contra uma CD, atingiu = passou; entre dois personagens, o empate fica com quem recebe
  a ação.** Muda o exemplo do Preso (Forçar 18 × Agarrar 18 → **continua preso**) e o empate do
  agarrar (→ **não agarra**). A percepção da P4 não muda: a Furtividade já rolada funciona como CD.
- **P13 revisto pelo dono (2026-12-06): "vai depender do caso".**
  - **Sair do agarrão, empate:** **novo teste no próximo round** → na prática favorece quem agarra
    (quem tenta se livrar não teve força superior). Claude: faz sentido.
  - **Furtividade:** quem **bate a CD** (a Furtividade) **vê o alvo**. Mantido.
  - Observação de Claude (não é lei; o dono decide caso a caso): nos três casos o empate **não muda
    nada** — o golpe não pega (motor), o agarrão não prende, o preso continua preso.
- **P22.1 — fechada** [dono, 2026-12-06: "de resto concordo com tudo"]:
  - **Padrões do sistema:** **só Agarrar → acerto com Rapidez** (Quickness); **ataque + Agarrar →
    acerto com Precisão** (agarrar uma parte: braço, roupa, cabelo, arma). O mestre altera conforme
    a narração.
  - Reação do alvo: **esquiva ou repelir** (defesa não para agarrão; na reação padrão, só a esquiva
    por reflexo vale).
  - **Esmagamento:** o que o Agarrar passou do teste do alvo vira dano → **Defesa reduz** →
    **Tenacidade** decide o atordoamento (a ordem de todo dano; igual à P19). Ex.: Agarrar 30 ×
    Forçar 18 → 12; Defesa 7 → recebe 5; Tenacidade contra 5.
- **Empate mantido assim por ora** [dono, 2026-12-06]. Esclarecimento pedido pelo dono — o agarrar
  tem **dois empates**, e os dois terminam em "não agarrou": (1) no **acerto** (Rapidez/Precisão ×
  esquiva/repelir) o golpe não pega, pela regra do motor; (2) na **disputa** (Agarrar × Forçar/
  Deslizar) o agarrão não prende. Escrever assim nas docs.

### P23 — a reação também leva teste (dono, 2026-12-06: "a reação é basicamente uma ação")
- No painel da reação o alvo marca perícias (ex.: **Acrobacia**) junto com a esquiva ou o repelir;
  a sobra/falta passa à reação (P16). O mestre muda, acrescenta ou tira testes, como na ação.
- **Abrir o painel** [dono]: o **repelir** já abre o painel direto (para dizer "como" repele); em
  qualquer reação, **segurar o botão** abre o painel para configurar a reação e acrescentar testes.
  (O dono não sabe se hoje já funciona assim — **o tech lead confere** no front.)
- **Aviso ao mestre** [dono]: quando o alvo **abre o painel para configurar** a reação, o mestre
  recebe um card **"X está configurando a reação"**; quando ele envia, o **mesmo card** é enriquecido
  com a reação enviada.
- **Falhar a reação por 10 ou mais** [dono, sobre o exemplo do Killua com 4 na Acrobacia CD 15]:
  falhou a reação → **leva o dano de cara**, e vale o resto (cai, Guarda aberta). "Ele se foderia."
- **Correção do dono ao empate do agarrar (2026-12-06):** o item (2) acima está **errado** — **não
  escrever "o agarrão não prende" nas docs**. Na disputa, o empate **favorece quem agarra**: o alvo
  continua tendo de disputar para sair, então na prática **está agarrado** (Preso) e tenta de novo
  no próximo round. Fica: (1) **acerto empatado → o golpe não pega** (empate do alvo, regra do
  motor); (2) **disputa empatada → fica Preso** (empate de quem agarra), na entrada e na saída.

### P24 — quem vê os testes da corrente (dono, 2026-12-06: "perfeito")
- **Seguem a regra da ação**: antes de abrir, **só o mestre** vê (nem quem enviou — senão cancelaria
  ao ver um dado ruim); depois de abrir, a mesa vê junto com o resto da ação; o mestre pode marcar
  um teste como **secreto** (P3). A reação segue a mesma regra.
- Por quê [dono]: **um teste de perícia dentro de uma ação É a ação.** (Fora de ação, o teste pedido
  segue a P1: o jogador clica e vê.)
- **Frases das docs de jogo** [dono, 2026-12-06]: frases como "o empate é do alvo" são
  "desumanizadas", ruins para o jogador. Usar: **"o empate é vitória do alvo"** (acerto) e **"o
  empate é vitória de quem agarra"** (disputa). E: **"um teste de perícia dentro de uma ação compõe a
  ação, ou seja, faz parte dela"** (no lugar de "é a ação").

### P25 — cada jogador vê o que o próprio personagem percebeu (dono, 2026-12-06: "deve entrar")
- **Entra nesta leva**, como a última fase (com as barras de Vida/Stamina para outros jogadores, spec
  de status item 24).
- Quem percebeu algo que os outros não sabem **não precisa avisar**: só ele tem a informação.
- **Mestre:** um **botão para mostrar a todos os jogadores de uma vez**, e a opção de **habilitar à
  mão para personagens/jogadores escolhidos** (quando o personagem conta só a um ou outro). Leitura
  do dono, "não ao pé da letra": informação que só um ou outro sabe é como um estado inconsistente
  que se resolve num clique; na prática os jogadores anunciam uns aos outros, e o mestre exibe.
- Isto é **"quem vê daqui para frente"** (ampliar a lista). Revelar **o passado** segue só por
  comando do mestre (spec de status item 14).
- **Revelar o histórico por jogador** (hoje é para todos): o dono não vê dificuldade, já que a
  granularidade entra. Ver a resposta de Claude de 2026-12-06 (P25.1).
- **P25.1 — revelar o histórico segue para todos** [dono, 2026-12-06]: não entra revelar por jogador.
  **Quem passa a ver ("daqui para frente") vê no histórico o que aconteceu a partir de então**; o
  que veio antes só aparece quando o mestre revela (para todos). Bate com a regra que já existe (vê o
  evento quem estava vendo o personagem naquele instante; spec de status item 14).
- ⚠️ **Banco de dados — instrução do dono ao tech lead (2026-12-06), "melhor desenho para tudo"**:
  a granularidade por jogador tende a **crescer muito** e, mal desenhada, vira problema difícil de
  resolver depois (o dono já viveu isso no trabalho). Desenhar uma solução de ponta, **não
  negligenciar a base**. Direção do dono: **tabela de relacionamento** (o que × quem vê/viu), com os
  índices certos. Depois que algo é **revelado a todos**, vira público e os registros por jogador
  daquilo deixam de importar (podem ser compactados/apagados). Revisar à luz disso o que já existe
  em lista dentro da linha (ex.: `actions.hidden_from`, a lista de visibilidade dos efeitos) — a
  decisão de forma é do tech lead, com o porquê no plano.

---

## Parte 3 — para refinar (ideias do dono ao ler o PR #123, 2026-12-12)

Ainda não são regra; ficam aqui para a conversa de refinamento. Até lá, o comportamento do #123 fica
como está.

### R1. A reação que vira ataque quando a corrente do atacante cai (G1 do #123)

Hoje: quando a corrente do atacante cai (falha de 10 ou mais) e o ataque não acontece, os alvos
ainda podem reagir, pagando barra, contra um golpe que não houve. O mestre pode desligar a queda, e
aí o ataque volta.

Ideias do dono (brutas, a desenhar):
- **Regra nova:** o alvo pode **transformar a reação num ataque** contra quem falhou. O atacante
  abriu a guarda (Guarda aberta).
- Esse ataque continua sendo **a reação**, "empilhada" na ação que falhou. O **dono do turno**
  continua sendo quem disparou a ação.
- Só se o alvo quiser, e se for possível (a conversar).
- **Nome:** "contra-ataque"? "ataque de oportunidade"? O dono não tem certeza.
- **Casos:**
  - A esquiva padrão não consome barra: daqui o alvo poderia desferir qualquer ataque a partir da
    falha.
  - No repelir, a configuração já montada viraria o ataque.
  - O jogador pode trocar e tentar outra coisa, com desvantagem, por exemplo.
  - O mestre pode acrescentar um teste para o alvo poder mudar a configuração do ataque, em vez de
    usar a que já estava montada.
- Pode entrar numa fase já desenhada ou numa fase à parte.

### R2. Secreto, oculto e semi-oculto (pergunta 2 do #123)

Hoje: quem vê o personagem mas não lê nenhum teste recebe a corrente só com as partes da ação. Isso
conta que houve testes, mesmo quando o único é secreto. Fica assim por enquanto [dono].

Ideia do dono:
- **Secreto:** nem aparece que um teste foi rolado.
- **Oculto:** aparece que um teste foi rolado, mas sem os detalhes.
- Talvez um **semi-oculto**, que mostra parte do resultado. Observação da PO: o modo 3 da §4.3
  ("dificuldade escondida": vê o resultado e passou/falhou, sem a CD) já é uma forma disso.

### R3. Congelando (conversa de 2026-12-12)

Mora na página viva dos status, [`docs/game/combate/efeitos-de-status.md`](../../game/combate/efeitos-de-status.md),
em "Em construção". A partir de agora, as conversas sobre os status são registradas lá.
