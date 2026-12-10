# Dados

> Dados do System X System.

## Tipos de Dados

O sistema utiliza 7 tipos de dados poliédricos:

| Dado | Lados | Uso Comum |
|------|-------|-----------|
| D4   | 4     | Dano menor, efeitos leves |
| D6   | 6     | Dano básico, ataques desarmados |
| D8   | 8     | Dano médio, armas leves |
| D10  | 10    | Dano forte, armas intermediárias |
| D12  | 12    | Dano pesado, armas de grande impacto |
| D20  | 20    | Testes gerais (regra alternativa de partida) |
| D100 | 100   | Probabilidades especiais, tabelas de evento |

## Testes

Sempre que seu personagem tenta algo cujo sucesso não é garantido — acertar um golpe, executar uma acrobacia, agir mais rápido que o adversário — o sistema faz um **teste**.

### A rolagem padrão: 2 D10

Um teste rola **dois D10 e soma os resultados**. O total vai de 2 a 20, mas os valores do meio são muito mais prováveis que os extremos: você tende a rolar perto de 11, e resultados muito altos ou muito baixos são raros. Isso torna a perícia do seu personagem mais decisiva que a sorte.

Ao resultado dos dados soma-se o valor do personagem no que está sendo testado.

### Crítico e erro crítico

O que define um crítico **não é o total**, e sim os dados que valem no teste:

| Situação | Como acontece |
|----------|---------------|
| **Crítico** | Todos os dados que valem saem na **face mais alta** (ambos **10** nos 2 D10) |
| **Erro crítico** | Todos os dados que valem saem **1** |

Ou seja: somar 20 só é possível com dois dez, e somar 2 só com dois uns — mas a leitura é sempre feita nos dados individuais, não na soma.

**O que o crítico faz.** Vale para **qualquer** teste:

- **Crítico:** o resultado do teste — os dados, o valor do personagem e **tudo o que foi somado a ele** — é **dobrado**.
- **Erro crítico:** esse mesmo resultado é **dividido por dois**, arredondando para baixo.
- **Acerto crítico num ataque:** além disso, o **dano final** que cada alvo sofre (depois de toda defesa e redução) é **dobrado** — e o dano numa parede também. Dano zero continua zero.

Um teste que **falha automaticamente** (por exemplo, por um sentido anulado) não rola dado e não tem crítico.

### Classe de Dificuldade (CD)

Alguns testes têm uma **CD** definida pelo mestre: o número que o resultado precisa alcançar para o teste ter sucesso. Quanto maior a CD, mais difícil a tarefa.

**Atingir a CD é passar.** Se o resultado for **igual** à CD, o teste passou. Para a narração, esse empate é um **sucesso custoso**: deu certo, mas não foi fácil — o mestre pode descrever um passo arriscado, um esforço no limite, um detalhe que quase escapou. Mas é sucesso: ninguém sofre a falha por isso. A diferença entre o resultado e a CD é a **margem**: sobrou ou faltou quanto. Como o mestre mostra (ou esconde) a CD e a margem para você, e o que acontece quando o teste falha, está em [Testes pedidos pelo mestre](testes.md).

Disputas **entre dois personagens** têm regras de empate próprias: no ataque contra uma esquiva ou uma defesa, o empate favorece quem se defende (o golpe não pega).

### Vantagem e desvantagem

Sob certas condições, um teste é feito **com vantagem** ou **com desvantagem**:

- **Vantagem** — cada nível de vantagem acrescenta **um dado a mais** à rolagem, e valem os **melhores** dados (a mesma quantidade de uma rolagem normal: dois nos 2 D10).
- **Desvantagem** — cada nível acrescenta um dado a mais, e valem os **piores**.

Vantagens e desvantagens se acumulam, nível a nível, e **uma cancela a outra**: duas vantagens e uma desvantagem sobram em uma vantagem. Quando o personagem tem um **ajuste em número** (um bônus ou uma penalidade), ele é somado ao resultado e não conta como nível. Há um limite de 10 níveis por teste. Um dado que já caiu **nunca é rolado de novo**: se a vantagem aumenta, só os dados que faltam são rolados.

Quando o que pesa no teste é um **status** do personagem (ferido, com a visão anulada, sem
equilíbrio…), **um mesmo status pesa uma vez só num teste**, mesmo que alcance mais de uma coisa
que o teste é; status diferentes somam. Com a visão anulada, o repelir — que é ataque e defesa ao
mesmo tempo — sofre uma desvantagem, não duas ([Do que cada ação é
feita](combate/reacoes.md#do-que-cada-ação-é-feita)).

Um exemplo de desvantagem em combate: **trocar uma ação que você já havia declarado**. Mudar de ideia no meio da batalha custa caro — não compensa abandonar uma ação para tentar outra que exija muitos testes.

### Regra alternativa: D20

Uma partida pode adotar o **D20** no lugar dos 2 D10 para os testes. A diferença é a distribuição: com D20 todos os resultados são igualmente prováveis, o que torna a partida mais imprevisível e a sorte mais decisiva. O padrão do sistema continua sendo 2 D10.

## Mecânica de Rolagem

### Geração de Resultado

Ao rolar um dado, o sistema gera um número aleatório entre 1 e o número de lados do dado. O resultado fica registrado até a próxima rolagem. Um resultado zero significa que o dado ainda não foi rolado.

### Combinação de Dados

Armas e ações utilizam múltiplos dados combinados. O resultado final é a **soma de todos os dados** na rolagem.

**Exemplo:** Uma Espada usa D10 + D4. Ao atacar, rola-se ambos e soma-se os resultados.

## Dados por Arma

Cada arma possui um conjunto específico de dados que representa seu potencial de dano variável. Armas mais pesadas e complexas tendem a usar mais dados e/ou dados maiores.

Exemplos:
- **Adaga:** D8 — ataque rápido, dano consistente
- **Espada Longa:** D12 + D10 + D4 — alto potencial, variável
- **Martelo de Guerra:** 2 D12 + D6 — devastador

Consulte o documento de [Armas](armas.md) para a lista completa.

## 🎲 Curiosidade: Aleatoriedade Verdadeira

O System X System utiliza um gerador de números aleatórios **criptograficamente seguro** — o mesmo tipo de tecnologia usada em sistemas bancários e de segurança digital. Isso significa que cada rolagem produz resultados **verdadeiramente aleatórios**: sem padrões, sem sequências previsíveis, sem possibilidade de manipulação.

Em cenários extremamente raros (praticamente impossíveis em condições normais), o sistema possui uma camada de segurança que recorre a um gerador pseudo-aleatório como alternativa. Na prática, isso quase nunca acontece.

**Por que você clica para rolar.** Quando o mestre pede um teste ao seu personagem, é **você** quem aperta o botão de rolar. Os dados do sistema usam aleatoriedade **real**, não uma sequência calculada — e o clique é o que faz o dado **passar pela mão do jogador**. O sorteio é do sistema (não é você quem escolhe o número), mas a rolagem é sua: acontece quando você decide e você vê o resultado na hora, do mesmo jeito que o mestre. Os personagens do mestre (NPCs) são rolados pelo próprio sistema, sem clique.

**Por que isso importa para você, jogador?** Fairness total. Nenhum jogador é favorecido ou prejudicado por padrões ocultos nos dados. Cada rolagem é independente e genuinamente imprevisível — exatamente como dados reais bem balanceados, mas com a garantia matemática de um sistema digital.

---

> **🔧 Para Desenvolvedores**
>
> Implementação técnica: [`docs/dev/weapons-dice.md`](../dev/weapons-dice.md)
> Código-fonte: `internal/domain/entity/die/`
