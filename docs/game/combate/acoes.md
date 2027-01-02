# Ações em Combate

> Ações e prioridade em combate do System X System.

## Visão Geral

Durante o combate, cada personagem declara uma **Ação** que será resolvida de acordo com sua velocidade. Ações mais rápidas são processadas primeiro através de uma **Fila de Prioridade**.

## Estrutura de uma Ação

Uma ação é composta por:

| Componente | Descrição |
|------------|-----------|
| Ator | Personagem que realiza a ação |
| Alvo(s) | Um ou mais personagens afetados |
| Reação a | Referência à ação que provocou esta reação |
| Velocidade | Determina prioridade de resolução |
| Perícias | Perícias utilizadas na ação |
| Gatilho | Condição que pode ativar a ação automaticamente |
| Finta | Marca a ação inteira como finta: tudo nela é falso (ver [A finta](../testes.md#a-finta)) |
| Movimento | Deslocamento do personagem |
| Ataque | Componente ofensivo |
| Defesa | Componente defensivo |
| Esquiva | Componente de evasão |

Cada ação também é feita de uma ou mais destas quatro coisas — **ataque**, **defesa**,
**esquiva** e **movimento** — e é isso que decide o que pesa nela e o que a impede. A tabela
completa (e por que o repelir é ataque **e** defesa) está em [Reações › Do que cada ação é
feita](reacoes.md#do-que-cada-ação-é-feita).

## Fintar

No round disputado, escolha um personagem e finja um ataque comum, um movimento ou
os dois juntos. O teste de Finta dá a velocidade. Você paga a barra de ação uma vez.
A peça fica no lugar e a barra de movimento fica livre. Se imitar um ataque, role um
acerto separado. Quem cair no blefe reage a esse acerto e paga pela reação que fizer.

Declare o golpe de verdade em outra ação. Para aproveitar a sequência, envie essa
ação antes que o mestre abra a próxima. Veja [A finta](../testes.md#a-finta).

## Velocidade da Ação

A velocidade determina a **ordem de resolução** das ações no round. Composta por:
- **Barra** — valor base de velocidade
- **Rolagem de Verificação** — resultado da rolagem de velocidade

A fila usa o resultado final, os saldos das barras e os atrasos aplicáveis.

## Fila de Prioridade

O sistema usa uma fila de prioridade ordenada por velocidade para resolver as ações:

- A ação elegível de **maior prioridade** vem primeiro
- Ações são adicionadas à fila mantendo a ordenação
- Ao abrir uma ação, o mestre a tira da fila
- É possível consultar a próxima ação sem removê-la
- Uma ação específica pode ser cancelada e removida da fila

**Quem cancela o quê** (dono, 2026-10-10). Cada um cancela só o que declarou: o jogador, as ações
dos personagens dele; o mestre, as dos NPCs. O mestre não cancela a ação de um jogador. Só se
cancela a ação que ainda espera na fila: a que já começou é o turno, e a que uma reação já gastou
saiu da fila. Nada volta à barra, porque a ação na fila ainda não pagou nada. No round disputado, cancelar
tem um custo, o mesmo de trocar de ação (ver [Reações](reacoes.md#se-você-já-tinha-declarado-uma-ação));
no round livre, não.
A ação cancelada fica no histórico da partida, e só o mestre e quem a declarou a veem (dono,
2026-11-20).

### Fluxo de um Round

1. Os jogadores declaram suas ações — **a qualquer momento**, inclusive durante o turno dos
   outros. Só o **round 0** tem um momento reservado para isso.
2. O sistema calcula a [velocidade da ação](barra-de-acao.md#velocidade-da-ação) na declaração e a põe na fila.
3. O mestre **abre** a ação do topo da fila — o que fecha o turno anterior.
4. Todos veem a mecânica da ação (alvos, arma, perícia); só o mestre vê o resultado. É a vez
   do dono narrar.
5. Os alvos podem reagir. Cada reação é aberta pelo mestre, e seu dono narra.
6. O mestre encerra o turno, e o resultado aparece para todos.

> A fila **nunca esvazia por si só** — ela é permanentemente viva. Quem não declarou nada
> apenas não age naquele round.

Detalhes da economia do round em [Barra de Ação](barra-de-acao.md); catálogo completo de
respostas em [Reações](reacoes.md).

### Vários movimentos na fila

Um personagem pode declarar mais de um movimento antes de o primeiro acontecer. Eles formam uma
sequência:

- **O segundo movimento parte de onde o primeiro termina** — não de onde o personagem está agora.
  Uma parede no caminho é medida a partir desse ponto.
- **O segundo sempre acontece depois do primeiro**, mesmo que tenha rolado mais rápido. Ele espera
  o primeiro acontecer e só então entra na vez, já com o custo do primeiro contado na barra; não
  há penalidade além disso.
  Se o primeiro fica para o próximo round, o segundo fica junto. O mestre também não pode
  antecipar o segundo antes do primeiro.
- **Cancelar o primeiro cancela os que vêm depois dele.** Cancelar um do meio leva só os que vêm
  depois; os anteriores continuam.
- **Uma reação de fuga gasta o primeiro movimento da sequência.** Se a fuga vai para o mesmo lugar
  para onde esse primeiro movimento ia, o resto da sequência continua de pé, agora a partir dali. Se
  vai para outro lugar, os movimentos que vinham depois são cancelados.
- **Repelir também cancela os empilhados na ação que gasta.** O repelir gasta uma ação sua; se ela
  é uma ação com movimento junto (ataque + movimento), os movimentos que vinham depois dela são
  cancelados, porque o repelir não vai a lugar nenhum. A mesa avisa antes de você confirmar.

Isso vale só para movimentos (sozinhos ou junto com um ataque). Um ataque ou uma interação
declarados no meio não entram na sequência nem a interrompem.

### Se o mapa ou a posição mudar

**Ao declarar uma fuga, escolha uma casa dentro da grade.** Se a casa já estiver fora,
a fuga é recusada antes de qualquer teste. Você não gasta Stamina nem paga nas barras.
Os movimentos na fila continuam disponíveis e você pode escolher outra casa.

Cada trecho da fila mantém a direção e o deslocamento declarados. Se você pediu três casas à direita
e depois duas para baixo, a peça faz esses passos a partir de onde estiver quando chegar a vez
de cada movimento. Ao mudar entre quadrados e hexágonos, o destino é aproximado para uma casa
da nova grade. A troca preserva a fila, as rolagens e os custos.

Se faltar a peça, o destino ficar fora do mapa ou uma parede bloquear a passagem, o personagem
fica onde está. O restante da ação, como um ataque, segue as regras normais.

Por exemplo, você está na última coluna do mapa e tenta fugir uma casa à direita.
A fuga é recusada sem custo. Agora imagine que você tinha espaço e colocou um passo à
direita na fila. Se o mestre levar sua peça até a última coluna antes da sua vez, você
fica ali e paga pelo movimento.

## A corrente de testes

Uma ação pode juntar várias perícias. *"Dou um mortal por cima dele e corto com a espada
enquanto caio"* são duas perícias além do ataque: Acrobacia e o golpe. **Cada perícia é um
teste**, e eles acontecem em corrente, um alimentando o próximo.

### De onde vem a dificuldade

| Tipo de teste | Quem define a CD |
|---|---|
| Direto contra outro personagem — acerto × esquiva, dano × defesa | **o adversário**: a CD é o resultado dele, e a conta é subtração direta |
| Tudo o mais — se você consegue mesmo dar o mortal que descreveu | **o mestre**, na hora, a olho |

Isso é de propósito. O mestre é quem está lendo a cena; ele decide o que aquele mortal exige
naquele chão, naquele momento, com aquele inimigo em cima.

### O resultado atravessa

**O que sobra de um teste entra no próximo.** Passou com folga, a folga ajuda o golpe
seguinte. Ficou negativo, o negativo pode ser descontado do próximo. Sua ação não é uma lista
de testes independentes — é uma sequência em que você vai ganhando ou perdendo terreno.

### Quando a corrente morre

Se **faltarem 10 ou mais** em um teste da corrente, o que veio antes vale e o que viria depois
não acontece. A ação conta como usada, e a Guarda fica aberta quando o teste que caiu compromete o
corpo ([o patamar do 10](../testes.md#o-patamar-do-10-quando-o-resto-falha-sozinho)). O mestre pode mudar se o teste
derruba a corrente e decidir outras consequências, como queda e dano.

O [golpe carregado](../testes.md#golpe-carregado) tem uma exceção nesse patamar.
Se a própria Carga falhar por 10 ou mais, a Guarda abre e o golpe ainda sai. O sistema aplica essa
regra quando o ataque abre.

## Ataque

Um ataque contém:
- **Arma** — opcional, determina dados de dano
- **Acerto** — rolagem para determinar se acerta
- **Dano** — rolagem de dano se acertou
- **Carga** — teste opcional para o golpe carregado corpo a corpo
- **Velocidade Relativa** — diferença de velocidade entre ator e alvo (bônus/penalidade)

### Agarrar

Escolha um alvo. Para [agarrar](../testes.md#agarrar), use Rapidez no acerto.
Para pegar uma parte específica, use Precisão. Um único acerto dá lugar à disputa.
Só o esmagamento pode causar dano, sem os dados da arma ou do Punho. Quem vence
ou empata a disputa prende o alvo se ele sobreviver. O mestre pode vetar o novo
Preso sem anular o dano.

### Dano

- **O dano rola os dados da arma**, não os 2 D10 dos testes: os dados da arma, mais o dano fixo
  dela, mais a perícia **Forçar** do atacante. Sem arma, vale o **Punho**. Ninguém escolhe a
  perícia do dano: é a arma que dá o dano. Os dados de cada arma estão em [Armas](../armas.md).
- **A margem do acerto não entra no dano** (dono, 2026-08-16): *"esse sistema já é muito
  punitivo"*. É o único lugar do sistema em que a margem não atravessa, e é de propósito;
  somar a margem ao dano pode ser estudado depois dos testes de mesa.
- **A defesa só tira dano se o alvo conseguir defender.** Não é redução automática.
- **O dano é calculado durante o turno, para o mestre ver, e aplicado uma vez só, quando o
  turno fecha.**
- **O dano é público; a vida, não.** Quando o turno fecha, todos veem o dano; os pontos de vida
  de um personagem só o mestre e o jogador dele veem.

### O dano que volta

Se o mestre tirar um alvo do golpe e voltar a incluí-lo no mesmo turno, a Defesa
conserva os dados que já caíram. Eles também valem se a Defesa voltar a
ser usada depois de uma troca de reação ou de um bloqueio por status.
As condições que o mestre pôs na reação padrão
retirada saem com ela. Em outro turno, a Defesa rola de novo quando a regra pedir.

Contra um **soco**, se a Defesa alcançar o acerto menos 10, desconte do dano o **total da
Defesa**. Se a defesa falhar, o alvo recebe o dano inteiro. Se a defesa passar e empatar com
o dano, ninguém se machuca. Se superar o dano, a diferença volta contra quem bateu.

- O **crítico no acerto** reduz essa diferença à metade, arredondada para baixo. O **erro
  crítico no acerto** dobra a diferença. Aplique isso antes da Defesa de quem bateu.
- Quem bateu **rola Defesa** e desconta o resultado do que voltou. Se não puder defender,
  recebe tudo. Não há nova esquiva, e o que sobrar dessa Defesa não volta outra vez.
- Se vários alvos devolverem dano, use o dano que chegou a cada um. Quem bateu rola uma Defesa
  para cada devolução e faz **um único teste de Tenacidade** contra a soma do que perdeu de Vida,
  se perdeu Vida e sobreviveu. A devolução não diminui o golpe que segue para o próximo alvo.

**Exemplo.** Um soco de 20 encontra uma Defesa bem-sucedida de 50. Voltam 30. Quem bateu rola
22 de Defesa, perde 8 de Vida e testa [Tenacidade contra 8](efeitos-de-status.md#atordoado-depois-do-dano).
Se a Tenacidade der 6, fica Atordoado com 2 pontos.

A regra vale para o Punho, inclusive no soco carregado. Esquivar, aparar e repelir não devolvem
dano. Também ficam de fora armas, golpes à distância, esmagamento, paredes e dano sem atacante.
O mestre decide se houve lesão.

### Ataque em vários alvos

Um golpe com vários alvos não se resolve de uma vez: **é uma cadeia**. O mestre abre um alvo por
vez, cada um diz como reagiu, e o que sobra do golpe passa para o próximo (dono, 2026-08-14):

| O alvo… | O que chega no próximo |
|---|---|
| esquivou | o golpe inteiro — desviar não gasta o golpe |
| repeliu | nada — o golpe para ali (quem vem depois ainda reage, mas não é mais atingido) |
| defendeu | o golpe, menos a defesa da arma com que ele defendeu |
| foi atingido | o golpe, menos a armadura dele |

⏳ Hoje nada disso diminui o golpe: a armadura ainda não existe, e toda arma tem defesa 0. Quem
defende ou é atingido passa o golpe inteiro adiante.

**Quem fica sabendo que o golpe parou** (dono, 2026-12-30). Quando um alvo
[Escondido](efeitos-de-status.md#presença) repele, o golpe para ali, e os alvos seguintes não são
atingidos. Cada jogador fica sabendo disso conforme o que percebe:

| O jogador percebe… | O que ele vê |
|---|---|
| quem repeliu | tudo, como em qualquer golpe |
| só o atacante | que o golpe parou antes de chegar, sem saber o que o parou |
| nenhum dos dois | nada: para ele, o golpe não saiu do esconderijo, e os alvos seguintes não foram mirados |

A linha do meio é uma pista, como a da [porta secreta](paredes.md#tipos-de-parede): quem vê o golpe
parar no ar sabe que há algo ali. A última vale também para o próprio alvo seguinte, que não fica
sabendo que foi mirado. Quando o mestre revela o atacante ou quem repeliu, o jogador passa a ver o
que esse personagem permite.

**Exemplo.** Uvogin golpeia Kurapika e Leorio, nessa ordem. Kurapika está Escondido para Leorio e
repele, e o golpe para antes de Leorio.
- Se Leorio vê Uvogin, ele vê o golpe parar a um passo dele, sem saber por quê.
- Se Uvogin também está Escondido para Leorio, Leorio não fica sabendo de nada.

**A ordem em que o mestre abre as reações muda o resultado.** As reações chegam a ele na ordem
da velocidade, mas ele abre na ordem que quiser — e isso é decisão de jogo, não de ritmo.

## Contexto de Rolagem

Cada componente de ação que envolve aleatoriedade possui um contexto de rolagem:
- **Dados** — lista de dados a serem rolados
- **Condição** — modificadores ou condições especiais
- **Resultado** — soma de todos os dados rolados

O resultado é calculado como a **soma dos resultados de todos os dados** no contexto.

## Partida

Uma **Partida** representa uma sessão de jogo completa:
- Pertence a uma **Campanha**
- É conduzida por um **Mestre**
- Contém **Cenas** em sequência
- Registra **Eventos de Jogo**
- Possui datas de início da narrativa e do jogo

## Eventos de Jogo

Eventos que ocorrem durante uma partida:

| Categoria | Descrição |
|-----------|-----------|
| Mudança de Data | Avanço do tempo narrativo |
| Morte | Falecimento de um personagem |
| Notícia | Informação que afeta o cenário |
| Ação Desfeita | Reversão de uma ação (ctrl+z) |
| Outro | Eventos diversos |

Cada evento registra:
- **Categorias** — pode ter múltiplas (padrão: "Outro")
- **Título** — descrição curta
- **Descrição** — detalhes opcionais
- **Mudança de Data** — nova data narrativa (opcional)
- **Momento** — registro de quando ocorreu

## Quando a mesa muda de mapa

O mestre pode trocar o mapa em Livre ou Disputado depois de fechar o turno. Todos passam juntos para o novo ambiente e o relógio automático pausa. A cena continua até o mestre decidir mudá-la. Os personagens conservam recursos, efeitos e ações na fila.

Na primeira visita durante a partida, o mestre coloca as peças. Ao voltar, a mesa encontra as peças e as paredes como ficaram, e cada jogador conserva o que já explorou ali. Quem está sem peça continua na partida.

Na preparação de outra partida da campanha, o mestre pode continuar do último mapa ativo. A nova partida recebe uma cópia dos ambientes visitados com a exploração de cada jogador. Depois disso, cada partida segue de forma independente.

---

> **🔧 Para Desenvolvedores**
>
> Implementação técnica: [`docs/dev/match/actions.md`](../../dev/match/actions.md)
> Código-fonte: `internal/domain/entity/match/`
