# Barra de Ação e o Round Dinâmico

> Como o sistema decide quem age, quando, e quantas vezes.

## O problema que isso resolve

Em RPG de mesa, boa parte do tempo é gasto **esperando**. Espera o mestre lembrar de quem é a
vez, espera o jogador decidir o que fazer, espera alguém somar dados.

Aqui não existe fase de espera. **Você declara sua ação a qualquer momento**, o sistema
calcula em paralelo, e o mestre vai abrindo as ações na ordem certa. Enquanto um jogador
narra, os outros já estão montando o que vão fazer.

## Dois regimes: livre e disputado

Nem toda cena é uma batalha. O sistema tem dois regimes, e o mestre decide quando virar de um
para o outro.

### Round livre

É o regime da exploração. Você move sua peça, abre uma porta, investiga um canto, pega um
item do chão — **sem o mestre ter que aprovar cada gesto**. Ninguém está disputando quem age
primeiro, porque não há luta acontecendo.

Mas não é liberdade sem limite: **a partir da terceira ação do seu personagem, a ação vai
para a fila** e o mestre libera, ou não. ⏳ O sistema ainda não faz: hoje, também no round livre,
toda ação espera o mestre abrir.

Isso não existe só para conter quem quer mexer a peça sem parar. Se vários jogadores querem
agir ao mesmo tempo, é aí que o mestre percebe — e pode **virar para o round disputado** para
que haja ordem, mesmo fora de uma batalha.

> **Atacar não conta nessa contagem.** Qualquer ação ofensiva dispara iniciativa e já está
> saindo do round livre por conta própria.

No round livre o deslocamento normalmente é o **Shift**, que não rola dado.

### Round disputado

É o regime da batalha, e é dele que trata o resto deste documento: velocidade rolada, preço
de round, barra que se esvazia, ordem que muda. Tudo o que vem abaixo vale quando o round
está disputado.

**O regime só muda com o turno fechado** (dono, 2026-12-30). Com um turno aberto, o mestre fecha o
turno antes de trocar entre livre e disputado. Trocar no meio do round pode; no meio do turno, não.

## Round 0 — o único momento de calma

No começo da batalha todo mundo declara sua primeira ação. Esse é o **round 0**: o único
round em que ninguém está narrando ainda.

**Depois dele, nunca mais existe um momento reservado para declarar.** Você monta suas
próximas ações **durante os turnos dos outros**. A ideia é estar sempre com a próxima ação
já engatilhada.

Se você não declarar nada, seu personagem simplesmente não age naquele round. Não é um
castigo — às vezes é a jogada certa. Mas é uma escolha.

## Velocidade da ação

No round disputado, você rola a **velocidade de ação** ao declarar. Se a batalha
terminar enquanto a ação espera na fila, **os dados que você rolou continuam valendo**
no round livre. Os ajustes de duelo acabam com a batalha. Os status e os ajustes
do mestre que afetam a velocidade continuam contando.

Por exemplo, você tirou 2 e 2 e tem Ligeireza 0. Com o bônus de +7 por repelir,
sua velocidade é 11. Ao terminar a batalha, o bônus sai e a velocidade cai para 4.
Se o mestre somar +1 ao acerto, a ação ainda abre com velocidade 4.

No round livre, a velocidade de ação é passiva. Com Ligeireza 0 e dois dados de
dez faces, ela vale 11. Se o round passar a disputado, a mesma ação continua
com 11 na fila, na abertura e na barra. Se você usar a ação para
[repelir](reacoes.md#repelir) no disputado, a reação pede a rolagem de velocidade.
Os dados que já saíram por vantagem ou desvantagem são aproveitados.

Um movimento sozinho usa só a velocidade de movimento. Nos dois regimes,
o Shift usa o valor passivo e o Dash pede rolagem. Se você move e ataca
na mesma ação, a **menor** das duas velocidades decide a ordem.

**Seu personagem só tem uma velocidade por round.** Se ele agir mais de uma vez, a velocidade
do round é a **média** de todas as ações que ele fez.

No [golpe carregado](../testes.md#golpe-carregado), a carga inteira sai da
prioridade da ação depois da média, antes da comparação com o movimento.
No round livre, ela sai da prioridade simples. O atraso não muda o preço,
o saldo nem a possibilidade de agir. A velocidade do golpe fica registrada
à parte.

## O preço de agir

Todo mundo paga o mesmo por ação: **a menor velocidade do round**.

Quem foi o mais lento do round age por último e começa o round seguinte do zero. Quem foi
mais rápido sobra troco — e é esse troco que decide se ele age de novo.

### Um exemplo

Três personagens rolam: **p1 = 20**, **p2 = 23**, **p3 = 11**. O preço do round é **11**, a
menor das três.

| Ordem | Quem | Tinha | Depois de pagar 11 |
|-------|------|-------|--------------------|
| 1º | **p2** | 23 | sobram 12 — e 12 ainda dá para pagar outra ação |
| 2º | **p1** | 20 | sobram 9 — não dá para outra; leva **+9** ao próximo round |
| 3º | **p3** | 11 | sobra 0 — começa o próximo round zerado |
| 4º | **p2** | | age a segunda vez |

### Agir de novo custa depois

Quando p2 percebe que pode agir de novo, ele envia a segunda ação — e ela **rola a própria
velocidade**.

Digamos que role 17. A velocidade de p2 no round vira a média: `(23 + 17) ÷ 2 = 20`. E ele
pagou duas vezes: `20 − 22 = −2`.

**A ação acontece de qualquer jeito.** O que a segunda rolagem decide não é *se* você age, e
sim quanto isso vai te custar depois: p2 agiu duas vezes e começa o próximo round devendo,
enquanto p1 agiu uma vez e começa com +9.

E tem mais: como a média puxou p2 de 12 para 9, ele passa a agir **depois de p3**, que tinha
11. A segunda ação dele atrasou dentro do próprio round.

É isso que impede o mais rápido de dominar a batalha de graça. Agir mais vezes é sempre
possível — só não é grátis.

### Quando ninguém consegue pagar

Às vezes um round começa e todos os que declararam estão em dívida: nenhuma ação cabe no preço. Então
**a de maior prioridade abre mesmo assim, e a dívida segue** (PO, 2026-12-24). A ação acontece de
qualquer jeito, só não é grátis. Isso vale só para a primeira ação do round. Depois dela, quem não
consegue pagar espera o próximo.

**Exemplo.** Só o Gon e o Killua têm ação na fila. O Gon deve 40 e tirou 14; o Killua deve 50 e tirou
20. A ação do Gon fica em −26 e a do Killua em −30. O Gon age, e continua devendo.

## O que sobra atravessa o round

O que sobrar na sua barra vai para o próximo round, como crédito ou como dívida. Trocar de cena ou de mapa no meio do round também não zera a barra.

**Existe um teto: você nunca carrega mais que o preço daquele round.** Isso impede
acumular tempo indefinidamente — ficar parado dois rounds seguidos não rende mais do que
ficar parado um.

### Ficar parado é legítimo

Se você não agir, carrega o piso do round. Isso é de propósito: em batalha, muitas vezes o
certo é **parar e ler a luta** — analisar o contexto, esperar uma brecha, montar a estratégia.

Quem fica parado começa o round seguinte um pouco mais rápido. É uma troca justa: **você
trocou uma ação por tempo**. E é uma vantagem que dura um round só — quem age também chega ao
teto depois de alguns rounds.

## Duas barras, não uma

Seu personagem tem **duas barras separadas**:

| Barra | Cobre |
|-------|-------|
| **Ação** | atacar, usar um item, puxar algo da mochila, usar uma habilidade |
| **Movimento** | shift, dash, salto, rolamento |

Cada uma tem a sua própria velocidade e o seu próprio saldo. Mover não gasta a sua ação, e
agir não gasta o seu movimento.

## Mover e atacar

Como são duas barras, você tem duas formas de fazer as duas coisas — e a escolha entre elas
**é sua**.

### Duas ações separadas

Envie um movimento e um ataque como ações independentes. Cada um entra na sua barra e
acontece quando aquela barra chegar a vez. **A ordem sai do relógio, não da sua intenção.**

É o que você faz quando não se importa com a ordem — quer só fazer o que for mais rápido
primeiro.

Se a ordem **importa**, você controla ela não enfileirando as duas de uma vez: manda o
movimento, espera acontecer, e só então manda o ataque. *"Só quero atacar depois de me
movimentar."*

### Ação combinada

Você também pode amarrar as duas numa ação só. Cada metade continua acontecendo no seu
próprio tempo — o que muda é que **o ataque fica preso ao fim do movimento**.

Se seu personagem é rápido de mão mas ainda não começou a se mover, o ataque **espera** o
movimento acontecer e sai logo em seguida. Se ele já está se deslocando, a peça anda na hora
dela e o golpe sai quando chegar a vez do ataque.

> Não é uma trapaça do sistema: um round é praticamente todo mundo agindo ao mesmo tempo.
> Enquanto a peça se desloca, o personagem já está preparando o golpe — na iminência de
> atacar.

| Ação combinada | O que é |
|----------------|---------|
| **Cait** | Correr se afastando do inimigo e atacá-lo. |
| **Arremetida** | Percorre 1 quadrado e ataca. |
| **Investida** | Percorre 2 ou mais quadrados e ataca. |

### Enviar no meio do round

Você pode mandar uma ação a qualquer momento, e ela **entra na fila com a velocidade que
rolou** — mesmo que essa velocidade seja maior que a de ações que já aconteceram no round. O
sistema não volta atrás para reordenar o que já foi jogado.

> Se você quer recuar e atacar mas **na sua ordem**, não use o cait: mande as duas ações
> separadas. O cait existe justamente para quando tanto faz — ou quando você quer as duas ao
> mesmo tempo.

## A vez depois de uma finta

Cada [finta](../testes.md#a-finta) paga o preço de uma ação. O total do teste de
Finta entra na média, mesmo quando você só finge se mover. A ação seguinte pode
sair sem saldo de ação. Ela também paga o preço e entra na média quando abre.
Um movimento de verdade ainda precisa passar pela barra de movimento.

Compare o total da Finta com a velocidade final da próxima ação. Se faltar,
desconte a falta da prioridade em que a finta abriu. Em uma ação combinada,
compare com a menor velocidade. Um golpe carregado paga também o atraso da Carga
uma vez. Em empate, a continuação tem a vez.

Por exemplo, uma finta de 24 abre em 24. A próxima finta tira 28 e entra em
20, pois faltaram 4. Para um golpe de 31 faltam mais 3. Ele entra em 17 e
alguém com prioridade 19 age antes dele. Quando a prioridade chega a zero
ou menos, o atraso que sobra passa uma vez ao round seguinte. Ele nunca passa da
soma das faltas e da Carga: a dívida com que a finta abriu já está na barra e não
é cobrada de novo no atraso.

Isso vale também se o mestre encerrou o round sem abrir outra ação. Por
exemplo, uma finta de 12 abre em 12 e o golpe de 29 chega depois da virada,
antes da primeira abertura. Faltaram 17. O atraso passou 5 da prioridade
anterior. Se o golpe entraria em 29 no novo round, entra em 24. Já um golpe de
18 perderia só 6 dos 12. Coube no round que acabou, então nada passa e ele entra em 18.

No fim da batalha, as fintas que ainda esperavam na fila saem sem penalidade
por troca. As outras ações continuam na fila, sem a vantagem da sequência.

## Enxergando a barra

**O mestre** vê cada ação assim que ela é enviada — as dos jogadores e as dos NPCs dele — com a
velocidade de cada uma, a ordem em que vão acontecer e o que fica para o próximo round. Antes de
a primeira ação do round ser aberta, ele já vê o **preço provisório**: a menor velocidade
pendente, que é exatamente o preço que vai valer. O saldo que ele vê em cada barra já considera
só a **próxima** ação a abrir; as que vêm depois só pesam quando chegar a vez delas.

**O jogador** vê, no que mandou, só o card da própria ação — **sem número**. Ninguém vê as ações
dos outros, e nem o jogador vê a velocidade que rolou, até o mestre **abrir** aquela ação.
Quando o mestre abre uma ação, as barras se movem para todos: a velocidade dela passa a contar,
e o saldo de quem agiu muda de uma vez, às vezes dando um salto. A velocidade de uma reação
funciona do mesmo jeito: só aparece quando o mestre a abre (ou quando o turno termina).

O **preço do round** aparece para todos quando o mestre abre a primeira ação do round. Numa
mesa pequena dá para deduzir algo dele antes — por exemplo, que o preço é a velocidade da sua
própria ação pendente — e isso é aceito.

> Esconder as ações pendentes impede que alguém cancele uma ação só porque rolou mal.

No round **livre** não há preço nem média, então não há barra para acompanhar.
Se a mesa passar de disputado para livre no meio do round, use a velocidade simples
menos a carga declarada para ordenar os ataques e escolher qual ação o repelir consome.
O saldo anterior não entra nessa conta.

---

> **🔧 Para Desenvolvedores**
>
> Implementação técnica: [`docs/dev/match/combat-engine.md`](../../dev/match/combat-engine.md)
>
> - TODO (trava da 3ª ação no round livre): regra decidida (spec do motor de batalha §5, Fase 3) e ainda não implementada. Nada em `internal/` conta as ações de um personagem no round livre para mandar a terceira à fila.
