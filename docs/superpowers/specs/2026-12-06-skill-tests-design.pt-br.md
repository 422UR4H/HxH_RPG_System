# Testes de perícia e atributo — design de produto

> Spec de produto, saído do brainstorm de 2026-11-15 a 2026-12-06 (dono do produto + Claude como PO).
> Fonte completa das decisões, com quem decidiu cada uma e os exemplos: `2026-11-15-testes-brainstorm-notas.md`
> (mesma pasta; as referências "P1"…"P25" são as perguntas de lá). Em conflito, **este documento
> vale**.
> Marcação: **[dono]** = decidido pelo dono; **[Claude]** = decisão de Claude, aprovada pelo dono em
> 2026-12-07 (§15).
> Versão EN: `2026-12-06-skill-tests-design.md` (as duas entram no mesmo commit).
> Depende do spec de efeitos de status (`2026-11-15-status-effects-design.pt-br.md`) e o altera em
> alguns pontos (§14).

## 1. Intenção

Hoje o motor de batalha rola acerto, esquiva, defesa e dano, e os status existem, mas **nenhum
teste de perícia acontece**: o mestre não pede um teste pelo sistema, o jogador não junta uma perícia
à ação, ninguém resiste a um status nem se recupera sozinho, e o dano por round não existe. Este
spec cria os **testes**: o que o mestre pede, o que o jogador envia, como a margem de um teste passa
para o seguinte, e como cada status se sai por teste.

Linhas mestras herdadas, no mesmo nível: **realidade** e **cânon** (spec de status §1).

## 2. Palavras deste spec

- **CD (Classe de Dificuldade):** o número que o teste precisa atingir.
- **Margem:** o quanto o resultado passou da CD (**sobra**) ou ficou abaixo dela (**falta**).
- **Corrente:** a sequência de testes de uma ação ou reação (movimento, perícia, ataque…), em que a
  margem de um passa ao seguinte.
- **Teste passivo:** usa o **valor base**, sem dado. **Teste rolado:** usa os dados.
- **Patamar do 10:** falta de **10 ou mais** — a falha grave que derruba a corrente.
- **Intensidade e reserva:** o número de um status de dano por round e o que sobra na barra dele
  entre um round e outro (§10.1).

## 3. Regras gerais

### 3.1 Rolagem (herdado do spec de status)

2 D10 somados; vantagem e desvantagem acumulam (+1 D10 por nível, ficam os 2 melhores ou piores),
cancelam-se uma a uma; números somam. Crítico e erro crítico só em teste. Só rola quando pode falhar.
Quem escolhe a perícia é o jogador, na mecânica; a narração tem de refletir; o mestre penaliza, anula
ou troca. Pendentes e dados são segredo do mestre até ele abrir.

### 3.2 Atingir a CD é passar; o empate depende do caso

- **Contra uma CD: atingiu, passou** [dono]. Para a narração, empate é **sucesso custoso**: passou,
  mas não foi fácil (vai para as docs de jogo).
- **Entre dois personagens, o empate depende do caso** [dono]. Os casos decididos:
  | Caso | Empate |
  |---|---|
  | Acerto × esquiva ou defesa (motor de hoje) | vitória do alvo: o golpe não pega |
  | Disputa do agarrar (Agarrar × Forçar ou Deslizar), ao agarrar e ao tentar sair | vitória de quem agarra: o alvo fica (ou continua) Preso e tenta de novo no round seguinte |
  | Percepção × Furtividade | a Furtividade já rolada funciona como CD: quem a atinge percebe |
- Observação para o dono, não regra: nos casos decididos o empate **não muda a situação** (o golpe
  não pega, o preso continua preso). [Claude]
- Disputas sem CD, como a da ordem dos turnos, ficam fora deste spec.

### 3.3 Passivo e ativo [dono]

- **Todo teste passivo usa o valor base, sem dado.** Só rola dado quando o personagem **faz algo
  ativamente**.
- **Passivo é, sobretudo, o teste rolado sem o personagem saber**: a percepção automática (§10.4), a
  esquiva por reflexo e a defesa padrão. Sem definição estrita; ajusta-se caso a caso.
- **Resistir e recuperar continuam rolando dado**: recuperação a cada round, aguentar atordoamento,
  fogo e veneno, ficar consciente, a Cura de quem sangra desacordado. É o corpo lutando; a incerteza
  faz parte da cena.
- Vale a regra que já existe: o viés do mestre num teste passivo o torna rolado.

### 3.4 Quem produz o número é trocável [dono]

O caso padrão é: o jogador clica para rolar (fora de ação), o sistema rola (NPCs e testes dentro da
ação). Haverá no futuro **dado físico** e uma **configuração da partida** para o jogador rolar também
os testes que hoje o sistema rola. **Não construir agora; não fechar a porta**: o desenho técnico deve
deixar trocável quem produz o número (sistema, clique do jogador, dado digitado), inclusive com a
partida rolando.

Para as docs de jogo [dono]: o jogador clica porque os dados do sistema usam **aleatoriedade real**,
não um gerador pseudoaleatório; o clique "passa pela mão do jogador".

### 3.5 A CD [dono]

Em todo lugar em que o mestre dá uma CD:
- **Digita**, ou toca num **botão de CD rápida**. Régua inicial do dono (os personagens deste jogo
  são fortes): **10** super fácil · **15** fácil · **20** moderado · **25** difícil · **30** muito
  difícil · **40** extremamente difícil. A régua é relativa ao nível (para o Kuroro, 40 é fácil em
  muita coisa); será enriquecida quando houver fichas de nível alto.
- Ou **rola** a CD: padrão **o dado da mesa** (2 D10 hoje; numa mesa que rola D20, D20 — o dado da
  mesa vira configuração), com uma opção que abre a escolha de **outros dados**.
- **CD rolada vale uma vez**: rola quando o mestre a define, e o número fica até ele editar. O número
  rolado é segredo do mestre, como os outros dados.

### 3.6 A margem

Todo teste mostra a margem ao mestre; o jogador a vê conforme o modo do teste (§4.3). Graus de
sucesso e de falha são **caso a caso**, sem faixas gerais; só os testes com regra própria usam a
margem sozinhos (atordoamento, queda, percepção × Escondido, a corrente da §5). [dono]

## 4. O teste que o mestre pede (fora de uma ação)

### 4.1 O pedido [dono]

O mestre monta: personagens (um, vários, todos), perícia ou atributo, CD (§3.5), viés e modificador,
o modo de mostrar a dificuldade (§4.3) e, se quiser, o que a falha causa (§4.5). Viés e modificador
entram **antes** de enviar.

- **Lote:** um valor para todos (se o mestre quiser) e **ajuste por personagem** na lista do lote:
  CD, viés, modificador, status e dano da falha. Ex.: explosão, Acrobacia CD 15; o Gon colado na
  bomba, CD 20; o Killua atrás da pilastra, vantagem.
- O modo de mostrar a dificuldade é **um só para o lote**. [Claude]
- Tato: o pedido diz a face (toque, equilíbrio, preempção).

### 4.2 Rolar [dono]

- **O jogador aperta um botão para rolar** e **já vê o resultado**: o servidor rola e devolve a ele e
  ao mestre. Teste público aparece na mesa para todos.
- **NPCs: o sistema rola sozinho**; o mestre não clica.
- **Pedido de troca:** no momento de rolar, o jogador pode pedir outra perícia ou atributo (só a
  perícia, sem texto). O servidor **rola no clique** e guarda sem mostrar. O mestre **aceita, nega ou
  põe uma terceira**; aceita ou troca: os mesmos dados valem com o valor da perícia que ficou, e o
  mestre pode ajustar CD e viés ao decidir; nega: os mesmos dados com a perícia original. Só aquele
  jogador espera; o resto do lote segue.

### 4.3 O que o jogador vê — quatro modos [dono]

1. **Dificuldade explícita**: vê a CD antes de clicar.
2. **Dificuldade depois da rolagem** (padrão).
3. **Dificuldade escondida**: vê o próprio resultado e "passou/falhou", sem o número.
4. **Teste secreto**: o jogador nem sabe que houve teste; só o mestre vê (ex.: percepção contra
   Escondido — quem falha não fica sabendo de nada).

### 4.4 Percepção contra Escondido — a escala [dono]

Pela sobra sobre a Furtividade: **0–4** sabe que existe alguém à espreita · **5–9** uma noção da
direção · **10–14** noção mais precisa de direção e distância · **15+** exatamente onde está. O
sistema **sugere** o grau; **o mestre decide** o que mostra. Valores padrão, ajustáveis.

### 4.5 O que a falha causa [dono]

- **Um ou mais status** (opcional), com os campos de cada um. Sem nada marcado, o teste só informa.
- **Dano** (opcional; valor ou dados), para armadilha, desabamento, explosão. Entra como golpe que
  pegou: a defesa reduz → sai do HP → teste de atordoamento (Tenacidade). **O mestre marca se esse
  dano pode ser defendido.**
- **"Metade no sucesso"**: marca opcional.
- Sucesso que aplica status: fora; o mestre aplica na mão.

### 4.6 O lote enquanto o mestre espera [dono]

- Lista do lote com o estado de cada um: **aguardando** · **rolou** (com o resultado) · **pediu
  troca** (Aceitar · Negar · Trocar). NPCs já aparecem como "rolou".
- Para fechar: uma checkbox **"Rolar por quem falta"** e o botão **"Concluir"**.
  - Marcada: o servidor rola por quem falta e fecha, sem penalizar.
  - Desmarcada: fecha, e quem não rolou **falha** (com o que a falha causa); o card mostra "não rolou".
  - **Vem marcada por padrão.** O sistema **grava a escolha do mestre**: a próxima abre como ele
    concluiu a última. Gravada **por mestre (usuário), em todas as partidas dele**. [Claude]
- Sem tempo-limite automático agora. Futuro: uma configuração de tempo-limite, que servirá também
  para as reações.
- Cancelar o lote: fora; pode vir com o "Desfazer" geral, futuro.

## 5. Testes dentro da ação — a corrente

### 5.1 O jogador envia pelo painel de ação [dono]

- Não existe botão "Pedir teste". No **painel de ação**, o jogador **arrasta para cima** e aparecem
  outras opções; entre elas, **os testes**. **Tocar** marca e desmarca; **tocar e segurar** seleciona
  mais de um. O **"Enviar"** é o mesmo da ação.
- **Ação e teste numa ação só.** Ex.: salto mortal sobre o alvo com golpe de espada → o jogador
  seleciona o **movimento**, o **ataque** e **Acrobacia**, e envia tudo junto. Ou só um teste (ex.:
  Furtividade).
- **Sempre passa pelo mestre**, inclusive esconder-se de novo e procurar: os jogadores não saem
  rolando sozinhos. Contra o que comparar vem **pré-configurado** sempre que possível; a decisão é do
  mestre (subjetividade e narrativa da campanha).
- **Entra na fila** pela `actionSpeed`, como qualquer ação; o mestre pode abri-la antes, como já pode.
  Um teste sozinho **é uma ação**.
- **Os dados rolam no instante em que o jogador envia.**
- O mestre **altera** o teste (perícia, CD, viés…), **remove** ou **nega**. Hoje o mestre não cancela
  ação de jogador (`cancel_action`); por isso ele mexe **no teste**: numa ação com teste, tira o
  teste e a ação segue; num teste sozinho, negar o tira da fila. [dono; o "tira da fila" é Claude]

### 5.2 A margem passa adiante [dono]

- A sobra de um teste vira **bônus** no teste seguinte da mesma corrente; a falta vira
  **penalidade**. Ex.: Acrobacia CD 15, tirou 20 → ataque +5; tirou 11 → ataque −4.
- A CD, em geral, **é o mestre que dá**. A do salto será calculada pelo sistema (refinamento do
  movimento).
- O que a narração ganha além do número (chegar às costas, pegar desprevenido) é do mestre.
- **Criatividade e Adaptabilidade** entram como qualquer teste da corrente (teste de atributo
  mental): o mestre dá a CD e a falta vira penalidade no seguinte. [Claude]

### 5.3 O patamar do 10: a corrente que falha sozinha [dono]

- Falta de **10 ou mais** num teste da corrente → **o resto da corrente falha sozinho**: o que veio
  antes vale; o que vinha depois **não acontece** (não rola). Ex.: o salto mortal falhou por 12 → o
  ataque nem rola; um movimento anterior ao salto aconteceu.
- **O sistema sugere a consequência, o mestre confirma** (ex.: "Caído + dano de queda"; aceita,
  ajusta ou tira).
- O personagem **fica com Guarda aberta**.
- **A ação conta como usada.**
- Se a falha leva o mestre a aplicar algo como **Caído**, o ataque também falha.
- **Na reação**, falhar assim é falhar a reação: o personagem **leva o dano de cara**, além do resto.

### 5.4 A ordem da corrente — provisória até o movimento [dono]

- O **padrão** é a ordem em que o jogador toca, mas o **encadeamento fica explícito** na tela para ele
  **reordenar**. As escolhas dele: deixar cada parte na vez da sua barra (o mais rápido primeiro),
  atacar antes de mover, mover antes de atacar, e onde entra o teste de perícia.
- Quando uma parte acontece "durante" outra (atacar durante o mortal), vale **o que começou a
  acontecer primeiro**: movimento → teste → ataque.
- **Em aberto, com o movimento** (o dono está redesenhando): as duas barras (`moveSpeed` e
  `actionSpeed`), atacar de qualquer casa do percurso de um dash ou salto, e talvez o início do dash e
  do salto (com Accelerate) partir da barra de `actionSpeed`. Este spec não fecha isso; o desenho
  técnico da corrente **não deve depender** de existirem duas barras.

### 5.5 O mestre na corrente [dono]

Depois de **abrir a ação** (quando o jogador narra), o mestre:
- **muda a ordem** como quiser, **acrescenta testes** onde quiser e **remove testes**;
- vê o resultado previsto (os dados são dele) e pode **acrescentar um teste por causa de uma falha ou
  de um sucesso previsto**. Ex.: um oponente escondido que ninguém viu; o personagem salta e acerta a
  Acrobacia → o mestre pede percepção, porque girar no ar deu uma perspectiva nova;
- **tira as consequências** que o personagem pagaria por errar um teste no meio do caminho, ou
  **acrescenta a penalidade** que o sistema não pôs por não ser o padrão da regra.

Substitui a regra de 2026-11-15 ("o mestre só acrescenta, não muda a ordem").

**Teste acrescentado pelo mestre dentro de uma ação: o sistema rola na hora.** O jogador já agiu ao
enviar; esperar um clique travaria a mesa. Fora de uma ação vale a §4.2 (o jogador clica). [dono]

### 5.6 Quem vê os testes da corrente [dono]

**Seguem a regra da ação**: antes de abrir, **só o mestre** vê — nem quem enviou (senão cancelaria
ao ver um dado ruim); depois de abrir, a mesa vê junto com o resto da ação; o mestre pode marcar um
teste como **secreto** (§4.3). Por quê: um teste de perícia dentro de uma ação **compõe a ação, ou
seja, faz parte dela**.

### 5.7 A reação também leva teste [dono]

- A reação funciona como a ação: no painel da reação o alvo marca perícias (ex.: Acrobacia) junto da
  esquiva ou do repelir; a margem passa à reação (§5.2); o patamar do 10 vale (§5.3); o mestre muda,
  acrescenta e tira.
- **Abrir o painel:** o repelir já abre o painel direto (para dizer como repele); em qualquer reação,
  **segurar o botão** abre o painel para configurá-la. O tech lead confere o que já existe no front.
- **Aviso ao mestre:** quando o alvo abre o painel para configurar a reação, o mestre recebe um card
  **"X está configurando a reação"**; quando ele envia, o **mesmo card** ganha a reação enviada.

## 6. Salto e queda [dono]

- **Salto como deslocamento numa superfície, falhou no salto:** não cai necessariamente; faltou
  velocidade para chegar à casa naquele turno → fica **No ar** por mais tempo (exposto a vários
  oponentes, a um escondido, a armas de longo alcance). Cai só se o mestre quiser. É o padrão do
  sistema.
- **Salto sobre um precipício, falhou:** a queda num vazio é do mestre (o mapa não sabe o que há
  embaixo). Mas **se o personagem salta sobre uma parede do tipo "terreno"**, o sistema **avisa o
  mestre** de que pode haver precipício.
- **Salto mortal:** a falha é **na Acrobacia**. Falta de 10 ou mais → **cai**; menos de 10 → só a
  penalidade que passa ao ataque.
- **Dano de queda:** a regra que já existe no spec de status ("Queda": fator de altura + o que faltou
  no pouso − Defesa; pouso com Acrobacia). Não é defendido como golpe. Quanto vale e onde a peça cai:
  refinamento do movimento (inclusive se o teste de salto que falhou serve de pouso).

## 7. Golpe carregado [dono]

- **Carga** entra na corrente antes do ataque. A sobra vai para o **dano** e para a **velocidade do
  golpe** — não para o acerto. A falta vira penalidade.
- **Duas velocidades:** a velocidade **de** ação (a posição na fila) **cai**, porque carregar demora;
  a velocidade **da** ação (a do golpe quando sai) **sobe**. O motor já separa as duas: a velocidade
  que rolou e a posição na fila não são a mesma coisa (`docs/dev/match/combat-engine.md`).
- **O jogador escolhe quanto carregar**, trocando velocidade na fila por dano e velocidade no golpe.
- **Falta de 10 ou mais:** teste de **Tenacidade contra o que faltou** (faltou 13 → CD 13); falhou →
  **Lesionado (machucado) no domínio do ataque** (o mestre troca o domínio ou a perícia). O golpe sai
  com a penalidade.
- Para enriquecer depois: perder posição na fila tira acerto por um lado, mas o golpe mais rápido o
  devolve por outro.
- A **investida** (Carga + o impulso da corrida) fica para o refinamento do movimento.

## 8. Agarrar [dono]

- Perícias de Força: **Forçar (Force), Agarrar (Grab), Carga (Charge)**. A ação de agarrar: o
  personagem escolhe o alvo e toca em **Agarrar**.
- **Acerto:** só Agarrar → **Rapidez** (Quickness); ataque + Agarrar → **Precisão** (agarrar uma
  parte: braço, roupa, cabelo, a arma de alguém). O mestre troca conforme a narração. O motor já
  aceita outra perícia no acerto.
- **Reação do alvo: esquiva ou repelir**; a defesa não para um agarrão (na reação padrão, só a
  esquiva por reflexo vale). Empate: vitória do alvo.
- **Pegou: disputa** — Agarrar de quem agarra contra **Forçar ou Deslizar** do alvo (ele escolhe).
  Venceu (ou empatou): o alvo fica **Preso por quem agarrou**, sozinho no cálculo do mestre, que pode
  tirar antes de fechar o turno. A disputa continua nas tentativas de sair (§10.2).
- **Esmagamento:** o que o Agarrar passou do teste do alvo **vira dano** → a **Defesa reduz** → a
  **Tenacidade** decide o atordoamento (a ordem de todo dano). Ex.: Agarrar 30 × Forçar 18 → 12;
  Defesa 7 → recebe 5; Tenacidade contra 5. Não existe "escolher bater" no agarrar.

## 9. O dano que volta e o Tato

### 9.1 O dano que volta [dono]

Quando a defesa supera o dano, o excedente **volta para quem bateu**, como **um golpe nele**: a
**Defesa reduz** (rolada) e a **Tenacidade** (rolada) decide o atordoamento sobre o que recebeu. Ex.:
soco de 20 em defesa 50 → voltam 30; Defesa 22 → recebe 8; Tenacidade contra 8. Erro crítico no
acerto **dobra** o que volta; acerto crítico **reduz à metade**. Status no membro que bateu
(Lesionado, dormente) é do mestre; o sistema não sugere.

**Ataque de longe não sofre o dano que volta** (arma ou habilidade de alcance). As armas ganharão a
categoria corpo a corpo / à distância (card das armas, no board do dono); algumas corpo a corpo
(espadas, talvez) podem também não sofrer, ou o dano pode ir para a própria arma — a estudar lá.

### 9.2 A face do Tato numa ação [dono]

O jogador escolhe **Tato** e vai sempre **toque**, sem seletor; **o mestre muda a face** se quiser.
Equilíbrio e preempção são mais passivos (o sistema ou o mestre os dispara). Fecha o item 38 do spec
de status.

## 10. Como se sai de cada status

### 10.1 Dano por round: intensidade e barra [dono]

Vale para a categoria inteira — **Sangrando, Queimando, Envenenado** e **Congelando** (salvo o que a
conversa do Congelando com o Asfixiando decidir, §13).

- O número do status é a **intensidade**. A cada round ela entra numa **barra**; **cada 10 na barra =
  1 de HP perdido**; o que sobra fica de **reserva** para o round seguinte.
  | Round | Intensidade | Barra (reserva + intensidade) | HP perdido | Reserva |
  |---|---|---|---|---|
  | 1 | 9 | 0 + 9 = 9 | 0 | 9 |
  | 2 | 9 | 9 + 9 = 18 | 1 | 8 |
  | 3 | 9 + 5 = 14 | 8 + 14 = 22 | 2 | 2 |
  | 4 | tratado: 14 → 8 | 2 + 8 = 10 | 1 | 0 |
- A intensidade **soma** quando o status é aplicado de novo e **desce** quando alguém trata. Fica
  estável até alguém fazer algo; enfraquecer sozinho é de cada veneno ou fonte (Itens/Habilidades,
  futuro) — por ora, mão do mestre.
- **Tratar:** o **resultado inteiro da rolagem** sai da intensidade, sem CD. Ex.: Queimando 30, o
  aliado joga água e rola 18 → sobra 12.
- **Intensidade zerada:** o status **sai na hora**; a reserva vale como décimos de 1 HP, é
  **arredondada para o inteiro mais próximo** e faz um **último desconto** (0–4 → nada; 5–9 → −1; o 5
  sobe [Claude]).
- **"Tirar" do mestre não dá o último desconto** (é correção ou narração). Para o desconto, ele zera a
  intensidade pela edição — a edição aceita **0** nesses status.
- **Aplicação manual:** o mestre define a intensidade; o campo vem com **10** (1 HP por round, o
  ritmo de hoje) e **aberto logo de cara**.
- **Sangrando por cair abaixo de 0** começa em **10**; o inconsciente que sangra segue rolando **Cura**
  a cada round, e o resultado sai da intensidade. [Claude: conversão, mesmo comportamento de antes]
- **Apagar o fogo** — o jogador escolhe, a tela sugere, o mestre ajusta:
  | Jeito | Perícia | Quem faz |
  |---|---|---|
  | Rolar no chão | Acrobacia | só o próprio; **fica Caído** depois |
  | Abafar (pano, mãos, terra) | Legerity (Ligeireza) | o próprio ou um aliado |
  | Jogar água | Precisão | um aliado |
  Muita água à mão é bônus do mestre. **Do lado do mestre**, nesses tratamentos, há a opção de tirar a
  perícia e rolar **só o dado puro** (não estender a outros testes sem o dono).
- Primeiros socorros (Sangrando): Legerity, Precisão ou Forçar, como já decidido; kit médico é bônus.
- **A barra aparece** onde aparece a barra de afogamento; com mais de uma, elas se empilham **no
  tamanho de uma só**, sem distorcer. **Quem vê o status vê a barra e a reserva.** [Claude]
- Tratar é ação (ou parte de uma), pela §5.

### 10.2 Preso [dono]

- **"Preso por": personagem ou coisa.** Por personagem, o status **guarda quem segura**.
- **Por personagem:** sair é a disputa do agarrar (§8), repetida a cada tentativa. Se quem segura
  fica Atordoado, cai, morre ou se afasta, o sistema **avisa o mestre**, com **"Soltar"** como opção
  padrão. Soltar de propósito é ação de quem segura, sem teste.
- **Por coisa** (rede, escombros, fios): o mestre dá a **CD da coisa** (§3.5; rolada, vale para todas
  as tentativas). Sair é **passa ou falha, de uma vez**; falhou, tenta de novo na próxima ação.
- **Quem vê a CD:** o mestre escolhe o modo ao aplicar (§4.3), inclusive **pública**; padrão:
  depois da rolagem. Esta CD **não** segue a regra da tela "quem vê o status vê o número".

### 10.3 Recuperação

- **Atordoado, Paralisado, Atônito** (herdado): o que faltou no teste de entrada vira **pontos**; a
  cada round o sistema rola e desconta; zerou, sai.
- **Sentidos e Debilitado — a saída 2** (o corpo se recupera: clarão, estouro, areia): a mesma regra.
  Ex.: clarão CD 20, Tenacidade 12 → Visão anulada com 8 pontos; rolou 10 no round seguinte → voltou
  inteira. Aqui o status tem **dois números**: o tamanho do prejuízo (desvantagem e/ou penalidade) e
  os pontos para sair. As saídas 1 (enquanto a causa durar) e 3 (até ser tratado) não têm número de
  saída. Na aplicação manual, o mestre escolhe a saída; na 2, digita os pontos ou deixa "não
  definida" (não se recupera sozinho até ele definir). [dono]
- **Fora da batalha também rola dado** [dono]: quando o relógio da história pula, o sistema simula
  round a round, com dados de verdade, até o status sair ou o tempo acabar (são poucas rolagens: para
  quando os pontos zeram). Substitui o "valor médio, sem rolagem" do spec de status.

### 10.4 Escondido e percepção [dono]

- **Furtividade:** rola ao se esconder e **a cada movimento** do escondido; vale sempre a **mais
  recente**. Enquanto Escondido, o jogador pode **se esconder de novo** a qualquer momento, mesmo
  parado — o novo resultado substitui o anterior, mesmo pior. Tudo isso passa pelo mestre (§5.1): o
  jogador do escondido vê o próprio resultado quando o mestre abre. [Claude: reconcilia P9 com P15/P24]
- **Percepção automática:** toda vez que o escondido rola Furtividade, cada personagem que poderia
  notá-lo (vê aquela casa, ou está perto o bastante para ouvir) faz um teste **passivo** (valor base),
  em **segredo**, contra a Furtividade; o mestre recebe a sugestão da escala (§4.4). Não rola a cada
  round.
- **Procurar de propósito** (o jogador envia, ou o mestre pede): **rola dado**, também em segredo.
- **Perícia:** padrão **Visão**; o mestre troca (no escuro, Audição). Um **botão do mestre** preenche,
  para cada personagem que pode perceber, a **perícia de percepção mais forte** dele.
- **Guarda aberta** dá **desvantagem em qualquer teste de percepção**.

## 11. Cada jogador vê o que o próprio personagem percebeu [dono]

Entra nesta leva, como a **última fase**, junto com as barras de Vida e Stamina para outros jogadores
(spec de status, item 24).

- Quem percebe algo que os outros não sabem **não precisa avisar**: só ele tem a informação.
- O mestre tem um **botão para mostrar a todos os jogadores de uma vez** e pode **liberar para
  jogadores escolhidos** (quando o personagem conta só a um ou outro). Na prática os jogadores contam
  uns aos outros, e o mestre resolve num clique.
- Isso é **"quem vê daqui para frente"**: quem passa a ver vê, ao vivo e no histórico, o que acontece
  **a partir de então**. O **passado** só aparece quando o mestre **revela**, e a revelação continua
  **para todos** (spec de status, item 14).

## 12. Para o tech lead e o implementador

- **Banco de dados — "melhor desenho para tudo"** [dono]: a visibilidade por jogador tende a
  **crescer muito** e, mal desenhada, vira problema difícil de resolver depois. Desenhar uma solução
  de ponta, com uma **tabela de relacionamento** (o que × quem vê ou viu) e os índices certos. Depois
  que algo é **revelado a todos**, vira público e os registros por jogador daquilo deixam de importar
  (podem ser compactados ou apagados). Revisar, à luz disso, as listas que hoje moram dentro da linha
  (`actions.hidden_from`, a lista de visibilidade dos efeitos). A forma é do tech lead, com o porquê
  no plano.
- **Quem produz o número é trocável** (§3.4): sistema, clique do jogador, dado digitado — sem
  construir as alternativas agora.
- **A corrente não pode depender de existirem duas barras de speed** (§5.4).
- **Contratos que mudam** (`docs/dev/api/match-status-effects.md` §4 e os WS): `hpPerRound` →
  intensidade com reserva (edição aceita 0); Preso ganha "por personagem (quem segura) ou por coisa
  (CD + modo de mostrar)"; sentidos e Debilitado ganham a saída e os pontos de recuperação; a CD
  rolada; os testes do mestre, da ação e da reação; o card "configurando a reação".
- **Conferir no front:** se o repelir já abre o painel direto e se segurar o botão de reação abre o
  painel de configuração.
- **Corte em fases — sugestão** [Claude]: (1) a base do teste — CD, rolagem, modos, o teste que o
  mestre pede e o lote; (2) a corrente na ação e na reação, com a margem e o patamar do 10; (3) as
  saídas dos status — dano por round, Preso, recuperações, inclusive fora da batalha; (4) agarrar,
  golpe carregado e o dano que volta; (5) percepção e Escondido por jogador, com as barras para outros
  jogadores (§11). Front acompanha cada fase do back.

## 13. Fora deste spec

- **Refinamento do movimento:** o Lento (o número sai do teste que gera a barra de `moveSpeed`:
  Accelerate ao andar, Brake no shift); as duas barras e atacar de qualquer casa do percurso; a CD do
  salto pelo número de casas; escapar com salto ou dash levando mais longe; a investida; o pouso
  depois de um salto que falhou; "No ar" com a altura como número; carregar personagens; a pilha de
  peças que se abre ao tocar.
- **Congelando como o Asfixiando** (barra própria que aplica outros status): conversa pedida pelo
  dono, ainda não feita.
- **Armas:** corpo a corpo / à distância e o dano que volta (card do dono).
- **Futuros:** dado físico; o jogador rolar os testes que hoje o sistema rola; tempo-limite (lote e
  reações); "Desfazer" geral; revelar o histórico por jogador; a régua de CD para níveis altos;
  disputas sem CD (a ordem dos turnos); perder posição na fila × golpe mais rápido (§7).

## 14. Mudanças no spec de status (aplicar no mesmo commit deste spec)

1. §10, "Tempo fora do round": recuperação **rola dado**, round a round (§10.3); some o "valor
   médio, sem rolagem".
2. Guarda aberta (§5.4 e a tabela): **desvantagem em qualquer teste de percepção**.
3. Sangrando, Queimando, Congelando, Envenenado: **intensidade com barra e reserva** (§10.1) no
   lugar de "perde N de HP por round"; "cada dezena tira 1 do sangramento" vira "o resultado sai da
   intensidade"; "dano por round começa em 1" vira "intensidade 10".
4. Preso: "por personagem ou por coisa", quem segura, a CD da coisa e o aviso "Soltar" (§10.2).
5. Sentidos e Debilitado, saída 2: pontos de recuperação (§10.3).
6. Item 38 (face do Tato numa ação): fechado pela §9.2.
7. "Empilhar testes, só acrescenta": substituído pela §5.5.
8. Escondido (§5.3 e §9): a percepção e a visibilidade por jogador (§10.4 e §11).
9. "Dano negativo volta para o atacante": fechado pela §9.1, com a exceção do ataque de longe.

## 15. Decisões de Claude neste documento (aprovadas pelo dono em 2026-12-07)

- O modo de mostrar a dificuldade é um só para o lote (§4.1).
- A escolha da checkbox "Rolar por quem falta" é gravada por mestre, em todas as partidas dele (§4.6).
- Num teste enviado sozinho, negar o tira da fila (§5.1).
- Criatividade e Adaptabilidade como qualquer teste da corrente (§5.2).
- O 5 da reserva arredonda para cima (§10.1).
- Sangrando por cair abaixo de 0 começa em 10, e a Cura do inconsciente desconta da intensidade
  (§10.1).
- Quem vê o status vê a barra e a reserva (§10.1).
- O corte em fases (§12).
- A reconciliação entre "o jogador do escondido vê o próprio resultado" (P9, de 2026-12-05) e "tudo
  passa pelo mestre / dados secretos até abrir" (P15 e P24, depois): vale o mais novo — esconder-se
  é uma ação; o jogador vê o resultado quando o mestre abre (§10.4).

## 16. Respostas às lacunas da fase 1 (2026-12-08)

Perguntas do tech lead ao implementar a fase 1 (plano `docs/superpowers/plans/2026-12-08-skill-tests-phase-1.md`,
L1–L10). Valem como parte do spec. **[Claude]** = respondido pela sessão de PO sem levar ao dono,
por seguir direto do spec; o dono pode rever.

- **L1. Quem vê o teste — a marca "Público"** [dono; a lista padrão é de Claude, a conferir pelo dono]:
  - O pedido tem a marca **"Público"**. Ligada: vê o teste **quem enxerga o personagem**, pelas
    regras de visibilidade que já existem (névoa, Escondido). Desligada: só o mestre e o dono do
    personagem. O teste secreto (modo 4) ignora a marca.
  - **Por padrão vem ligada**: na mesa, quase sempre todos veem o teste [dono]. Vem **desligada**
    quando o teste tem a ver com algo escondido:
    1. **A falha aplica um status que é escondido por padrão** (Envenenado, Congelando, Paralisado,
       sentido afetado, Debilitado, Compelido…; a lista de "quem vê" do spec de status). Por quê:
       o teste entregaria o status. Ex.: o Gon resistindo a veneno.
    2. **A perícia ou o atributo, pela tabela abaixo.**
  - **Tabela inicial** (fica num lugar só do código, fácil de mudar; o dono confere depois):
    | Desligada por padrão | Por quê |
    |---|---|
    | Visão, Audição, Olfato, Paladar; Tato nas faces toque e preempção | perceber: o resultado entrega se há algo para perceber |
    | Autoconhecimento e os testes de atributo mental | acontecem por dentro; ninguém vê |

    **Furtividade vem ligada** [dono]: o mestre só a pede a quem já está Escondido, para continuar
    escondido; quem não o percebe não enxerga o personagem e, por isso, não vê o teste — a regra do
    Escondido já corta. **Finta vem ligada**: o mestre quase nunca a pede fora de uma ação (ver
    "Finta numa ação", abaixo). Todo o resto vem **ligada**: o esforço se vê de fora (força, agilidade, acrobacia, defesa,
    resistir ao fogo…). Tato no **equilíbrio** vem ligada (a corda bamba se vê). Nen da Consciência
    vem ligada por ora; quem enxerga a aura (Gyo) é assunto da migração do Nen.
  - O mestre liga e desliga a marca à vontade, por pedido.
- **Finta numa ação — para a fase 2** [dono, 2026-12-08]: a Finta vem quase sempre num ataque com
  finta. Ao abrir a ação, **o sistema rola** a Finta. Se o alvo **passa** no teste contra ela, ele vê
  que o ataque tem uma finta; se **não passa**, não vê nada dela, só o ataque. Quando o mestre fecha
  o turno, todos (pela regra de visibilidade) veem que houve uma finta. O desenho da fase 1 não deve
  impedir essa visibilidade, que depende do resultado do alvo.
  TODO para a sessão de PO das configurações da partida: o dono acha que a Finta deve ser rolada
  **sempre pelo sistema**, mesmo quando houver a configuração de o jogador rolar os testes (§3.4).
- **L2. Quando a falha pesa:** **na hora** do resultado, como os testes automáticos do spec de status
  ("fora de turno entra na hora; o mestre desfaz"). Exceções: a troca pendente pesa quando o mestre
  decide; quem não rolou falha no "Concluir". Com turno aberto, vale na hora e é gravado quando o
  turno fecha. [Claude]
- **L3. Atordoamento depois do dano:** o teste de Tenacidade contra o dano final **não existe no
  motor**, nem para o golpe de combate. A fase 1 aplica o dano da falha até o HP (inclusive a morte
  pela regra de hoje). O atordoamento chega **na fase 3**, para o golpe e para a armadilha ao mesmo
  tempo (só aqui, a armadilha atordoaria e a espada não). [Claude; o dono foi informado]
- **L4. A defesa que reduz o dano da falha:** **passiva** (valor base), como a defesa padrão; a Guarda
  aberta obriga a rolar, como já acontece. Só quando o mestre marcou que o dano pode ser defendido.
  [Claude]
- **L5. Dano em dados:** **uma rolagem para o lote** (é a mesma explosão); o ajuste por personagem
  pode trocar o dano. **"Metade no sucesso"** = metade do dano bruto, arredondada para baixo, antes da
  defesa. [Claude]
- **L6. Passivo ou rolado no pedido:** marca **"Passivo"** no pedido, desligada por padrão; o mestre
  liga quando o personagem não sabe do teste. O modo secreto não a liga sozinho (procurar de propósito
  em segredo rola dado). [Claude]
- **L7. "Concluir" com troca pendente:** conta como **Negar** (os dados já caíram; vale a perícia
  original). [Claude]
- **L8. Falha automática por status** (Inconsciente, Atordoado, sentido anulado…): o jogador não
  clica; o sistema resolve na hora e o card mostra "falhou automaticamente". **Se o jogador não vê
  o status que causou**, o card não o nomeia (mesma regra do `blocked_by_status`: "devido a um status
  desconhecido"). [Claude; o dono concordou]
- **L9. CD rolada no lote:** o "valor para todos" rola **uma vez**; o ajuste por personagem pode ter
  CD própria (digitada ou rolada). **"Outros dados"**: qualquer combinação de D4, D6, D8, D10, D12 e
  D20. [Claude]
- **L10. Editar o pedido depois de enviar:** na fase 1, **só ao decidir uma troca**. Editar um teste
  já enviado (e o "Desfazer" geral) fica para depois. O "fica até ele editar" da CD rolada se aplica
  onde houver edição — na prática, o Preso por coisa (fase 3). [Claude]
- **Quando o mestre pede** [dono]: a qualquer momento fora de uma ação, em roleplay e em batalha, com
  ou sem turno aberto. Rolar **não gasta barra nem entra na fila**. Um lote pedido com turno aberto
  aparece no histórico daquele turno.
- **Rolagem secreta é do sistema** [dono, 2026-12-09]: toda rolagem secreta — o teste secreto
  (modo 4) e qualquer "procurar em segredo" — é rolada pelo **servidor**, nunca enviada ao jogador
  para clicar, também quando o personagem é de jogador. Por quê: o jogador nem sabe que houve teste,
  então não há clique. Vale para as fases seguintes.

## 17. Respostas às lacunas da fase 2 (2026-12-10)

Perguntas do tech lead ao planejar a fase 2 (plano `docs/superpowers/plans/2026-12-10-skill-tests-phase-2.md`).
Valem como parte do spec. **[Claude]** = respondido pela sessão de PO sem levar ao dono, por seguir
do spec; o dono pode rever.

- **1. Quem passa e quem recebe a margem** [Claude]:
  - a) **Movimento sem teste** não dá nem recebe margem: ela passa por cima dele até o próximo teste.
    (O salto, quando existir, terá CD: refinamento do movimento.)
  - b) **Ataque:** usa a margem que recebe (no acerto, contra cada alvo) e não passa nada adiante.
    Errar o golpe **não** derruba a corrente.
  - c) **Na reação**, a margem vai para a **esquiva** (nas esquivas e nas fugas) ou para o
    **Repelir**; não vai para a defesa padrão nem para o movimento da fuga.
  - d) **Na reação**, os testes vêm sempre **antes** da esquiva ou do repelir; só a ordem dos testes
    entre si muda.
- **2. Teste sem CD** [Claude]: o jogador não manda CD. Enquanto o mestre não a der, o teste mostra só
  o total, não passa margem e não derruba a corrente. O mestre dá a CD antes ou depois de abrir.
- **3. Patamar do 10:**
  - a) A corrente **acontece quando o mestre abre a ação**: aí entra a Guarda aberta (gravada quando
    o turno fecha) e o que vem depois não acontece. [Claude]
  - b) Sem salto e queda nesta fase, o sistema aplica **só a Guarda aberta**; Caído e dano ficam com
    o mestre, à mão. [Claude]
  - c) Cada teste tem a marca **"derruba a corrente"**: o sistema a liga sozinho quando falta 10 ou
    mais; o mestre a desliga (tira as consequências, §5.5) ou a liga num teste que falhou por menos
    (o Caído que faz o ataque falhar, §5.3). [Claude]
  - d) Mudança do mestre depois de abrir que afeta um movimento já feito: a peça **não volta nem anda
    sozinha**; o mestre a arrasta. [Claude]
  - e) **"Leva o dano de cara" na reação** [dono, 2026-12-10]: o golpe **pega**, sem esquiva e sem
    repelir, mas a **defesa do corpo ainda reduz** o dano, como em todo golpe que pega (§4.5). Como
    ele já sai da falha com Guarda aberta, essa defesa é **rolada**. Por quê: tirar também a defesa
    faria o mesmo golpe machucar mais só porque ele tentou esquivar.
- **4. Quem vê os testes da corrente** [Claude]: além da regra da ação (§5.6), vale a **tabela do
  "Público"** da §16 (ex.: um "procurar" com Visão: só o mestre e o dono). Modos: os da §4.3 **menos
  o "explícito"**, porque ninguém vê nada antes de o mestre abrir.
- **5. Negar um teste enviado sozinho** [Claude, pelo "negado é negado" do dono, P15]: a barra **não
  volta**, como quando o jogador cancela; a ação vai para as canceladas com a causa "negado pelo
  mestre".
- **6. Teste na reação** [Claude]: não muda o custo da reação (a esquiva com Acrobacia custa o mesmo
  que sem). O teste compõe a reação, como compõe a ação (§5.6).
- **7. Finta** [Claude; provisório]:
  - a) O alvo resiste com **Visão passiva** (valor base), com o total da Finta como CD; o mestre
    troca a perícia.
  - b) Nesta fase a finta **só decide quem a vê**; não muda o golpe.
  - c) A finta fica **fora da corrente**: não passa margem ao ataque.
  - **O que a finta faz no golpe** (o efeito mecânico de enganar o alvo) **ainda não foi decidido**:
    fica para conversar com o dono. O desenho não deve impedir que ela passe a pesar no golpe ou na
    reação do alvo.
- **8. Card "configurando a reação"** [Claude]: some se o jogador fecha o painel sem enviar; só avisa
  o mestre, sem impedir que ele feche o turno.
- **9. "Cada parte na vez da sua barra"** [Claude]: fica fora da fase 2 (depende das duas barras,
  §5.4). A corrente é sempre uma lista explícita, na ordem do toque, que o jogador reordena.

### 17.1 Revisão do PR #123 pelo dono (2026-12-12)

- **Perguntas do PR:** G1 (o alvo ainda reage a um ataque que a corrente derrubou) e "o leitor sem
  teste vê que houve testes" **ficam como estão**. As duas viram conversas de refinamento (notas dos
  testes, "Parte 3": o contra-ataque e os modos secreto, oculto e semi-oculto).
- **Decisões do tech lead aprovadas:**
  - a ação devolvida pelo "Tirar e devolver" volta com a corrente e os mesmos dados;
  - o teste do mestre na reação padrão segue para a reação declarada;
  - negar não põe a marca de troca;
  - a margem chega ao jogador só quando ele vê a margem daquele teste;
  - o movimento pulado não vai para o histórico do jogador;
  - o teste tirado some de quem o via;
  - a migração renomeada.
- **Do dono:** o teste que o mestre pôs na reação padrão continua **dele** depois que o alvo declara a
  reação: o mestre pode tirá-lo. O contrato já permite (`remove_chain_test` vale a qualquer momento);
  o front da fase tem de oferecer.
- **Para o futuro:** as ações de um personagem escondido só pela névoa (não pelo status Escondido)
  aparecem aos jogadores, como já acontece com as ações hoje. Mudar isso é maior e fica nas
  pendências.
