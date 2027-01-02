# Paredes, Portas e Obstáculos

As paredes do mapa tático são alvos válidos para ações de jogadores. Toda ação de interação com paredes entra na **fila de prioridade** e é aberta pelo mestre — respeitando a ordem de iniciativa.

## Tipos de Parede

| Tipo | Descrição |
|---|---|
| `wall` / `terrain` | Parede sólida ou terreno. Pode ser atacada (se tiver HP). |
| `door` | Porta. Pode ser aberta, fechada ou atacada. |
| `window` | Janela. Comporta-se como porta para fins de ação. |
| `secret_door` | Porta secreta. Para os jogadores, é uma **parede comum** até ser descoberta: mesma vida, mesmo material, e pode ser atacada como parede. Descoberta, é uma porta como as outras (abrir, fechar, trancar, arrombar). Ver [Porta secreta](#porta-secreta). |

## Ações Disponíveis por Tipo

| Tipo de parede | Ações visíveis para o jogador |
|---|---|
| `wall` / `terrain` | "Atacar" (se `maxHp > 0` e não destruída) |
| `door` (fechada, destrancada) | "Abrir", "Atacar" |
| `door` (trancada) | "Arrombar fechadura", "Atacar" |
| `window` | "Abrir", "Atacar" |

## Alcance

Para **abrir, fechar ou arrombar**, o personagem precisa estar **encostado** na parede: numa das
casas que tocam nela, de qualquer um dos lados. Se está longe, a própria ação pode incluir o
movimento até lá (ação combinada). Sem estar encostado, a ação é recusada.

**Atacar** uma parede não exige estar encostado — um ataque a distância continua valendo.

Uma habilidade que permita agir numa parede de longe passa pela mão do mestre.

## Tranca

- Um personagem **não abre** uma porta ou janela trancada: a tentativa não muda nada.
- **Fechar** funciona sempre, trancada ou não.
- **Arrombar fechadura** não gera um teste automático. Você pode incluir um
  [teste na ação](../testes.md#testes-dentro-da-ação--a-corrente). O mestre decide se a tentativa
  deu certo e, em caso de sucesso, destranca a passagem.
- O **mestre** abre e fecha qualquer passagem, trancada ou não, e **tranca e destranca** portas
  e janelas.

## Porta secreta

- **O mestre revela** a porta para todos de uma vez, com a própria mão.
- **Um NPC pode abri-la** [dono, 2026-12-29]. Quem age pelo NPC é o mestre, e o sistema o avisa
  antes que nenhum jogador conhece aquela porta. Se ele segue em frente, quem enxerga a porta naquele
  instante descobre que ela existe e que o NPC a abriu. Quem não a enxerga (pela névoa, por estar em
  outra sala) não descobre nada.
  - Se o NPC a deixa **aberta**, quem passar a enxergá-la depois a vê aberta e a descobre.
  - Se o NPC a **fecha** antes de alguém mais a ver, ela continua secreta para quem não viu.
  - Quem descobriu continua sabendo, mesmo depois de ela fechar, e pode abri-la como qualquer porta.
  - **Exemplo:** o guarda foge por uma passagem secreta. O Gon, na mesma sala, vê a parede se abrir.
    O Killua, no corredor, não vê nada; se o guarda fecha a passagem, para o Killua ali continua
    sendo parede.
- **Atacar uma porta secreta não descoberta** dá o mesmo resultado de uma parede comum
  [dono, 2026-12-30]: para o jogador, ela é parede. O golpe não entrega a porta. Para descobri-la,
  o jogador investiga, e o mestre decide.

## A mão do mestre

Sem NPC escolhido, o mestre toca em **qualquer** parede e vê a vida dela (ou que é indestrutível,
ou que está destruída). Ele abre, fecha, tranca, destranca, revela porta secreta e **destrói**
paredes na hora — uma ou várias de uma vez (um terremoto). Destruir não é ataque: a parede
indestrutível também cai. Com um NPC escolhido, o mestre age só através do NPC.

## Parede destruída

Vira entulho: não bloqueia movimento nem visão, e não aceita mais nenhuma ação (abrir, fechar,
arrombar, atacar).

## Movimento

Uma ação de movimento não atravessa parede. O movimento vai em linha reta do meio da casa de onde parte
até o meio da casa de destino; se essa linha cruza uma parede de pé, a ação é recusada já na
declaração.

- **Deixam passar:** porta ou janela **aberta** e parede **destruída** (entulho).
- **Terreno** (borda de penhasco) barra só quem vem de um dos lados.
- Vale também para o personagem não jogador que o mestre move por uma ação. O mestre, arrumando
  o tabuleiro pela mão dele, não é barrado.
- A parede é conferida quando a ação é declarada. Se a peça sai do lugar antes de a ação
  acontecer, ela não é conferida de novo.
- O **escape** (a reação de fugir para outra casa) também não atravessa parede.
  A conferência vale para o destino declarado e, se o escape falhar, para a casa de queda
  escolhida pelo mestre.

## Visão

O jogador vê do tabuleiro só o que os personagens dele veem; o mestre vê tudo (e pode ver pelos
olhos de um personagem — ver [O mestre](o-mestre.md#ver-pelos-olhos-de-um-personagem)).

- **No lobby não há névoa:** o jogador vê o tabuleiro inteiro para se posicionar, menos as peças
  que o mestre escondeu; porta secreta continua parecendo parede comum. A névoa começa quando a
  partida começa.
- **Bloqueiam a visão:** parede, porta e janela **fechadas**, e porta secreta.
- **Deixam ver através:** porta ou janela **aberta** e parede **destruída**.
- **Terreno** (borda de penhasco) bloqueia só de um lado — o movimento e a visão.
- **O jogador lembra das paredes que já viu.** Fora da visão, elas continuam na tela,
  esmaecidas. Lembra da parede inteira, mesmo que tenha visto só uma ponta dela. Peças não são
  lembradas: um personagem fora da visão some da tela.
- Existe um modo "ao vivo", em que nada é lembrado: a parede some ao sair da visão. Hoje toda
  partida usa o modo que lembra; escolher o modo será uma **configuração da partida**, feita pelo
  mestre (dono, 2026-08-06), e ainda não existe.

## Quando o dano cai

O dano de um ataque numa parede cai no **fechamento** do turno, junto com o dano nos personagens.
Enquanto o turno está aberto, o mestre vê no cálculo quanto cada parede vai perder. Uma parede
indestrutível pode estar entre os alvos de um golpe em área — ela só não recebe dano.

## Resistência e Dano

Cada parede tem:
- **HP** — pontos de vida atuais
- **HP Máximo** — `0` significa indestrutível
- **Resistência** — subtrai do dano bruto do ataque

Ao desenhar a parede, o mestre escolhe o material, que dá a vida e a resistência iniciais:

| Material | HP | Resistência |
|---|---|---|
| Pedra | 100 | 5 |
| Madeira | 40 | 2 |
| Ferro | 500 | 15 |
| Mágico | 80 | 0 |

Fórmula: `dano efetivo = max(0, dano bruto − resistência)`

Se o dano bruto não ultrapassar a resistência, a parede não é danificada. O excesso retorna como **dano rebote** para o atacante (apenas ataques corpo-a-corpo — regra completa em implementação futura). ⏳ O sistema ainda não faz:
hoje o golpe que não passa da resistência só deixa a parede inteira; o atacante não leva nada.

> 🔧 Para Desenvolvedores: `docs/dev/match/turns-rounds.md` — fluxo de Action + TurnResolver.
>
> - TODO (dano rebote): prometido acima, não aplicado; o golpe na parede não devolve dano.
> - Como a parede aparece na tela (intacta, danificada, destruída, indestrutível) é regra do front:
>   `System_X_System_React/docs/dev/tactical-map/`.
