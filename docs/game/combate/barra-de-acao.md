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

Cada ação que você envia rola a sua própria **velocidade de ação**. É ela que define sua
posição na fila.

**Um movimento puro de verdade não rola velocidade de ação**: ele vale pela sua própria velocidade de
movimento. Uma ação que ataca, usa uma habilidade, defende ou esquiva rola a velocidade de ação
normalmente, e uma ação que move e ataca ao mesmo tempo vale pela **menor** das duas. O round
livre segue a mesma regra: abre primeiro quem tem a maior velocidade.

**Seu personagem só tem uma velocidade por round.** Se ele agir mais de uma vez, a velocidade
do round é a **média** de todas as ações que ele fez.

No [golpe carregado](../testes.md#golpe-carregado), a carga inteira sai da
prioridade da ação depois da média, antes da comparação com o movimento.
No round livre, ela sai da prioridade simples. O atraso não muda o preço,
o saldo nem a possibilidade de agir. A velocidade do golpe fica registrada
à parte.

## O preço de agir

Todo mundo paga o mesmo por ação. O preço é **a menor velocidade que alcança
o [piso do preço](#o-piso-do-preço)**.

Quem começa sem saldo e tem a velocidade exata do preço age uma vez e termina no zero.
Quem tem mais velocidade pode ficar com troco e agir de novo.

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

### O piso do preço

O piso é **um quarto da maior velocidade do round**, arredondado para cima, e nunca menos que **1**
(dono, 2026-12-31). Ele não é o preço: ele diz **quem entra na conta do preço**. Quem rolou abaixo
do piso não puxa o preço para baixo. O preço é a menor velocidade entre os que ficaram no piso ou
acima dele. Vale nas duas barras, a de ação e a de movimento.

Sem o piso, um personagem muito lento (Lento, Debilitado) puxaria o preço para baixo, e o round se
esticaria em dezenas de ações enquanto todos esperam por ele. Com o piso, a luta dos outros fica
exatamente como seria sem ele, e o lento espera, juntando a própria velocidade, até alcançar o preço.

**Exemplo.** A tem velocidade 1; B, 10; C, 12; D, 13. O piso é 4 (13 ÷ 4 = 3,25, arredondado para
4). A fica fora da conta, e o preço é 10, a menor entre B, C e D. B, C e D agem uma vez por round,
como agiriam sem A. A junta 1 por round e age a cada 10 rounds: continua 10 vezes mais lento que B,
como deve ser.

### Quando ninguém consegue pagar

Às vezes um round começa e todos os que declararam estão em dívida: nenhuma ação cabe no preço. Então
**a de maior prioridade abre mesmo assim, e a dívida segue** (PO, 2026-12-24). A ação acontece de
qualquer jeito, só não é grátis. Isso vale só para a primeira ação do round. Depois dela, quem não
consegue pagar espera o próximo.

**Exemplo.** Só o Gon e o Killua têm ação na fila. O Gon deve 40 e tirou 14; o Killua deve 50 e tirou
20. A ação do Gon fica em −26 e a do Killua em −30. O Gon age, e continua devendo.

**A exceção nunca abre a ação de quem está travado** (dono, 2026-12-30): quem tem velocidade abaixo
de 1 naquela barra fica de fora, e a vez passa ao próximo. Se só sobrarem travados, nenhuma ação
abre. Vale nas duas barras.

## O que sobra atravessa o round

O que sobrar na sua barra vai para o próximo round, como crédito ou como dívida. Trocar de cena ou de mapa no meio do round também não zera a barra.

**Existe um teto: você nunca carrega mais que o preço daquele round.** Quando sua barra chega
a esse valor, continuar parado já não rende tempo extra.

### Ficar parado é legítimo

Se você não agir, carrega o preço do round, ou a sua própria velocidade, se ela for menor (PO, 2026-12-30). Isso é de propósito: em batalha, muitas vezes o
certo é **parar e ler a luta** — analisar o contexto, esperar uma brecha, montar a estratégia.

Quem fica parado começa o round seguinte um pouco mais rápido. É uma troca justa: **você
trocou uma ação por tempo**. E é uma vantagem que dura um round só — quem age também chega ao
teto depois de alguns rounds.

O personagem lento junta a própria velocidade a cada round, tenha escolhido ficar parado
ou só esperado o saldo. Quem fica parado de propósito não ganha mais tempo que a própria
velocidade. Por exemplo, se o preço é 12 e a sua velocidade é 11, você junta 11.

Quem não declarou nada no round não rolou velocidade. Para ele, vale a velocidade passiva da
ficha, com os status (PO, 2026-12-30). Ela serve só para esse limite e não entra no preço, que
continua vindo de quem declarou.

**O bônus e a penalidade de uma vez só entram uma vez** (dono, 2026-12-30). O bônus do repelir e a
penalidade do aparar valem para a próxima ação. Se ela espera na fila, eles entram na barra só no
primeiro round; nos seguintes, a barra junta a velocidade da ação sem eles. Exemplo: o Leorio aparou
e ficou com −14; ele rola 10 para o próximo ataque, e o preço é 12. A barra fica em −4 no primeiro
round, 6 no segundo (−4 + 10) e 16 no terceiro, quando ele age. Se o −14 entrasse todo round, ele
afundaria em −4, −8, −12 e nunca agiria.

**Se há mais de uma ação na fila**, o bônus só entra na espera que o usa. Por exemplo, com
preço 20, você tem um golpe de velocidade 5 contra Z e outro de 1 contra Y, com +3 por ter
repelido Y. A barra junta 5 e o bônus fica guardado. Se o golpe contra Z abrir primeiro, você
perde o bônus por atacar outra pessoa. Se cancelar esse golpe, a próxima espera pelo golpe
contra Y soma 4. A seguinte soma 1, com os mesmos dados.

**Velocidade abaixo de 1 não afunda a barra** (dono, 2026-12-30). Se um status que dura, ou um
ajuste do mestre na ação (PO, 2026-12-30), deixa a velocidade em 0 ou abaixo (o Hisoka tem 11 e está Debilitado com −15: fica com −4), a barra não
perde nada por round: ela fica onde está. Ele não junta tempo enquanto a causa durar, e só age se
a barra já tiver o bastante: o Hisoka que guardou 12 parado antes do Debilitado age uma vez com
eles, fica com 0 (o status não afunda a barra nem ao pagar) e depois espera (dono, 2026-12-30).
Quando o status sai, ela volta a subir. Vale nas duas barras.

Se o status já deixou a velocidade em −4 e o aparar ainda cobra 14, a primeira espera tira
14 da barra. A parte que vem do status vale zero já nessa espera. Nos rounds seguintes a
barra fica em −14 até o status sair, se ela começou em zero.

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

Se a ação continuar na fila até o fim do round e você não tiver agido nessa barra, a
velocidade que rolou vale no lugar da passiva para calcular quanto você leva. O preço
já definido continua o mesmo. Se a barra ainda não tinha preço, sua declaração entra
na conta deste round. A regra vale separadamente para ação e movimento.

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
a primeira ação do round ser aberta, ele já vê o **preço provisório** com o filtro do piso.
Esse preço vale se a fila continuar igual. O saldo que ele vê em cada barra já considera
só a **próxima** ação a abrir; as que vêm depois só pesam quando chegar a vez delas.

**O jogador** vê, no que mandou, só o card da própria ação — **sem número**. Ninguém vê as ações
dos outros, e nem o jogador vê a velocidade que rolou, até o mestre **abrir** aquela ação.
Quando o mestre abre uma ação, as barras se movem para todos: a velocidade dela passa a contar,
e o saldo de quem agiu muda de uma vez, às vezes dando um salto. A velocidade de uma reação
funciona do mesmo jeito: só aparece quando o mestre a abre (ou quando o turno termina).

O **preço do round** aparece para todos quando o mestre abre a primeira ação do round. Numa
mesa pequena dá para deduzir algo dele antes — por exemplo, que o preço é a velocidade da sua
própria ação pendente — e isso é aceito.

> Enquanto o round ainda está em andamento, o card da ação pendente esconde a rolagem.

**A barra pode mostrar quem é lento, mas não a velocidade de quem está parado** (dono,
2026-12-30). Na batalha, os personagens veem o que os outros fazem: perceber que alguém se move ou
age devagar é legítimo, e até importante. Por isso, depois do primeiro round, a barra de quem espera
a ação abrir pode subir pela velocidade de ação que ele rolou, e qualquer um pode deduzir que ela é
lenta. O próprio dono também, e cancelar uma ação porque ela está lenta demais é legítimo. Também é
legítimo ver que alguém está parado. O que a barra não pode entregar é a **velocidade de quem está
parado**, que vem da ficha. Para o mestre e para o dono do personagem, ela mostra o valor real. Para
os outros, a barra de quem está parado sobe até o preço do round, como a de qualquer um que fica
parado sem pressa (PO, 2026-12-30).

**O seu saldo segue o preço que você vê** (PO, 2027-01-02). Às vezes um segredo de outro
personagem muda o preço do round: uma finta que você não percebeu, a velocidade de quem está parado.
Aí o preço que você vê é diferente do real, e o saldo que você vê do seu próprio personagem é
contado com esse mesmo preço. Por alguns rounds, ele pode ficar alguns pontos diferente do real.
Mostrar o saldo real entregaria o segredo, porque o preço sai dessa conta. O mestre usa sempre a
conta real.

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
