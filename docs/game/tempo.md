# O Relógio da História

Toda partida tem um **relógio da história**: o horário que é *dentro do mundo do jogo*, com data e
hora até o segundo. Ele nunca é o horário do mundo real. É o mestre quem o controla; os jogadores
só o veem — e **toda mudança que o mestre faz nele aparece para a mesa**, nunca passa batida.

## Como a partida começa

- Ao criar a partida, o mestre pode informar a **hora de início** na história, ao lado da data.
- Quando a partida começa, o relógio nasce nessa data e hora, **parado**.
- Se o mestre não informou a hora, ele precisa dizê-la assim que entra na mesa (a data é a da
  partida). Até lá os jogadores veem "Hora a definir" e o mestre não consegue abrir ações, trocar
  de cena ou de regime, nem encerrar a partida. Os jogadores continuam podendo declarar ações.

## Nunca voltar antes do que já aconteceu

O relógio **não pode voltar** para antes de:

- a última ação que de fato aconteceu (o limite sobe quando um turno **abre** e quando fecha);
- a última troca de cena;
- a última troca de regime (livre ou disputado);
- o início da partida e cada round disputado.

O mestre vê, no painel, qual é o limite e por quê. Tempo real correndo não sobe o limite: o mestre
pode voltar o tempo que deixou correr, até o limite.

## Mexendo no relógio

O mestre pode **avançar ou recuar** o relógio por um valor ("+1 hora", "−15 minutos") ou **ir direto
a um horário**. Funciona com o relógio parado ou correndo.

Avançar **mais de 2 dias** de uma vez pede confirmação, porque os personagens perdem os dias de
treino desse período.

## Tempo real

Em cenas de conversa e exploração, o mestre pode **ligar o tempo real**: o relógio passa a correr
junto com o relógio do mundo, um segundo da história por segundo real.

- Só existe no regime **livre**. No regime **disputado** (corrida de ações) não dá para ligar.
- O relógio **sempre começa parado**; o mestre liga quando quiser.
- Ele **para sozinho** quando: o regime muda, a cena ou o mapa muda, o mestre sai da mesa ou a
  partida termina; e também 1 segundo antes de um status matar alguém, ou quando o mestre precisa
  decidir um salto ou um recuo (ver [Os status e o relógio](#os-status-e-o-relógio)). Se o mestre
  sai e volta, precisa ligar de novo.
- Se o servidor cair com o tempo real ligado, o relógio volta parado no último ponto registrado
  (no máximo 1 minuto antes): o tempo em que nada estava rodando nunca conta.

## Troca de mapa

O relógio continua correndo enquanto o mestre escolhe outro mapa. Quando a troca se confirma,
o relógio para no instante da troca. O mestre pode retomá-lo depois. A cena, o round e as ações
na fila continuam como estavam. É possível trocar de mapa mesmo antes de definir a hora inicial.

Em round livre, se a hora já estiver definida, o mestre também pode começar uma nova cena,
avançar o horário ou fazer as duas coisas na mesma troca. Nesse momento só é possível manter
o horário ou avançar. Se a cena terminar, o mínimo inclui o segundo do round contado. O tempo
que a troca avança cobra os status como qualquer salto do relógio (ver
[Os status e o relógio](#os-status-e-o-relógio)): se alguém perderia Vida ou morreria de frio, o mestre vê antes e a
troca só acontece quando ele confirma. Enquanto ele olha essa conta, o tempo real fica parado.

## Um round, um segundo

Cada **round disputado** em que ao menos uma ação foi aberta **vale 1 segundo** do relógio, somado
quando o round termina. Isso acontece ao vivo, junto com o combate, e o mestre não pode desfazer
esse mínimo. Round em que nenhuma ação foi aberta não conta, e os jogadores não recebem aviso por
round — apenas veem o horário andar.

## Hiatos

Às vezes um round disputado termina porque **todos já agiram e ninguém declarou a próxima
ação**, e a história segue com um novo round. Esse intervalo é um **hiato**: ninguém disputou
ações ali — os personagens podem ter conversado, se reposicionado ou procurado uma brecha.

O jogo não sabe quanto tempo o hiato durou; **o mestre se lembra e soma** esse tempo ao relógio. Ao
encerrar o combate, o mestre vê a lista de hiatos (a última ação antes e a primeira depois de cada
um) para acertar o horário. Um round que termina com ações ainda esperando na fila não é hiato, e
o round que termina quando o mestre troca de cena logo em seguida também não entra na lista.

## Encerrando um combate

Ao **trocar de cena**, o mestre encerra a contagem daquela cena de combate. Ele vê os rounds
contados, os segundos já somados e os hiatos. Informa o **horário exato do fim da cena**, respeitando o mínimo.
Use a hora atual, somando um segundo se o round em andamento conta. Se o limite do relógio for posterior, use o limite.
Pode ainda escrever uma **descrição final** da cena. Trocar de cena de conversa também permite a
descrição final, mas sem resumo de combate.

Trocar de cena, por si só, mantém a
[Guarda aberta](combate/efeitos-de-status.md#guarda-a-posição-em-que-o-personagem-está)
que todos veem. Se a disputa continua na ponte depois de começar na rua, a Guarda
continua aberta. Ela sai sozinha quando o mestre muda o round de **disputado para livre**.
A brecha particular da [finta de ataque](testes.md#a-falha-por-10-ou-mais-numa-finta-de-ataque)
acaba com a sequência, inclusive na troca de cena.

## Encerrando a partida

- Só o mestre encerra, e **não dá para desfazer**.
- Não dá para encerrar com um combate em andamento (troque de cena antes), com uma ação aberta, nem
  sem o relógio ter hora.
- O mestre informa o **horário exato do fim** da partida (obrigatório) e, se quiser, um resumo final.
- Ao encerrar, a data do fim passa a ser a "data atual da história" da **campanha** e de **todas as
  fichas que participaram** (jogadores e NPCs), sem nunca voltar para uma data anterior à que já
  tinham — uma partida jogada fora de ordem não puxa a campanha para trás.
- Todos saem da mesa para a página da partida, que passa a constar como encerrada.

## Os status e o relógio

Os efeitos de status que agem com o tempo (o Sangrando tirando Vida, o Atordoado se recuperando)
contam **1 rodada = 1 segundo** da história, dentro e fora da batalha. O jogo guarda até onde já
cobrou os status, e **o mesmo tempo nunca é cobrado duas vezes**. O que cada status cobra está em
[O tempo dos status](combate/efeitos-de-status.md#o-tempo-dos-status).

- **Rodada disputada:** cada rodada que conta cobra 1 segundo dos status quando termina. A morte
  entra direto, como a do golpe.
- **Avançar o relógio** (um ajuste, ir a um horário, a troca de cena, a troca de mapa que avança o
  horário ou começa uma cena): cobra todos os segundos do salto de uma vez. Se alguém **perderia Vida ou morreria de frio** no salto, o relógio **não anda ainda**: o mestre vê
  antes, só ele, quanto cada personagem perde, com quanta Vida fica, se morre e quais status saem. Os
  dados já caíram nessa conta: confirmando, vale exatamente o que ele viu. Se algo muda antes da
  confirmação (um status, a Vida, o relógio, o mapa), a conta fica velha e o mestre pede o salto de novo, com
  dados novos. Os demais saltos seguem direto.
- **Recuar o relógio** sobre um trecho que já cobrou Vida: o relógio **não volta ainda**. O sistema
  pergunta ao mestre se devolve a Vida perdida nesse trecho, mostrando quanto volta a cada um e quem
  deixaria de estar morto [dono, 2026-12-19].
  - **Devolveu:** a Vida volta, o Morto que essa perda pôs sai, e avançar de novo **cobra de novo**
    (com dados novos). O resto fica como estava: a intensidade, os pontos, os status que já saíram e
    os testes já rolados. As ações e reações que a morte tirou da fila **não voltam**: o jogador
    declara de novo, se quiser [dono, 2026-12-22]. Voltar tudo como era é o papel de um "desfazer",
    que ainda não existe.
  - **Não devolveu:** só o relógio volta. Avançar de novo só cobra **além** do ponto mais adiantado
    que já foi cobrado.
  - Sem Vida perdida, o relógio volta direto. Se **nenhum status cobrou nada** em todo o trecho,
    a contagem recomeça no horário escolhido. Se houve uma recuperação, aumento de reserva ou
    progresso no frio, a contagem continua a partir da marca anterior. O recuo preserva a barra,
    os degraus e a morte pelo frio, mesmo quando o mestre devolve Vida perdida por outra causa.
  - **Exemplo.** O mestre avança um minuto sem que nenhum status cobre e volta ao começo desse
    minuto. Um personagem recebe Sangrando de intensidade 10. Ao fechar o próximo round
    disputado que conta, ele já perde 1 de Vida.
- **Tempo real:** o relógio cobra segundo a segundo. **1 segundo antes** da perda de Vida ou da subida da barra de frio que mataria alguém,
  ele **para sozinho** [dono, 2026-12-19]. Só o mestre fica sabendo quem está morrendo; a mesa vê que
  o relógio parou esperando o mestre. O mestre pode **tornar pública** a mensagem: quem enxerga o
  personagem fica sabendo que ele está morrendo. Se o mestre der play de novo, aquele segundo é
  cobrado e a morte entra.
  - Uma exceção rara: quem sangra desacordado rola Cura a cada segundo, e o próprio resultado pode
    zerar o Sangrando e tirar o último ponto de Vida. Essa morte depende do dado daquele segundo e
    não dá para prever: ela entra na hora, sem a parada.
- Enquanto o mestre olha a conta de um salto ou responde a pergunta de um recuo, o tempo real fica
  parado.
- **Encerrar a partida** não cobra os status até o horário final.

## Limites desta versão

- Não existe voltar no tempo por habilidade de personagem.

---

> **🔧 Para Desenvolvedores**
>
> Contrato do protocolo: [`docs/dev/api/match-clock.md`](../dev/api/match-clock.md) ·
> Desenho e decisões: [`docs/dev/match/clock.md`](../dev/match/clock.md)
> Código-fonte: `internal/domain/match/entity/clock/`
