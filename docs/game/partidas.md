# Partidas

Uma **Partida** é uma sessão de jogo individual dentro de uma campanha. Representa um encontro específico onde os jogadores se reúnem para jogar.

## Estrutura

| Campo | Descrição |
|-------|-----------|
| Título | Nome da partida (5–32 caracteres) |
| Descrição Breve Inicial | Resumo do que acontecerá (máx. 255 caracteres) |
| Descrição | Contexto narrativo completo para os jogadores |
| É Pública | Se a partida aparece nas listagens públicas |
| Início do Jogo (real) | Data e hora real de quando a sessão acontecerá |
| Início da História | Data ficcional onde esta sessão se passa |
| Hora na História (opcional) | Hora ficcional em que a sessão começa; se ficar vazia, o mestre a informa ao começar (ver [O Relógio da História](tempo.md)) |

## Regras de Criação

- O título deve ter entre 5 e 32 caracteres
- A descrição breve não pode exceder 255 caracteres
- O **início do jogo** (data real) não pode ser no passado
- O **início do jogo** não pode ser mais que 1 ano no futuro
- Apenas o mestre da campanha pode criar partidas nela
- O **início da história** deve ser após o início da história da campanha
- Se a campanha tem data de fim, o início da história deve ser antes dela

## Editar, excluir e encerrar

- Só o mestre edita a partida, e só **antes de ela começar**; depois de começar (ou de encerrada),
  nada mais se edita. A campanha da partida nunca muda.
- Só o mestre exclui, e também só antes de começar; as inscrições vão junto.
- Só o mestre encerra, de dentro da mesa, e não dá para desfazer. Regras do encerramento em
  [O Relógio da História](tempo.md#encerrando-a-partida).

## Inscrição de Personagens

Após a ficha ser aceita na campanha, o jogador pode inscrevê-la em partidas específicas:

1. A ficha deve pertencer ao jogador que solicita
2. A ficha não pode estar já inscrita nesta partida
3. A partida deve pertencer à mesma campanha onde a ficha foi aceita

### Aprovação pelo Mestre

A inscrição começa com status **pendente**. O mestre da campanha deve **aceitar** ou **rejeitar** cada inscrição:

- **Aceita** → o personagem participará da partida
- **Rejeitada** → o personagem não participará (pode ser revertido pelo mestre)
- **Pendente** → aguardando decisão do mestre

O mestre pode mudar a decisão a qualquer momento antes do início da partida. Apenas personagens com inscrição **aceita** entram no lobby da partida. Quando a partida começa, as inscrições ainda pendentes são rejeitadas e as aceitas viram os participantes da partida.

O mestre também pode **expulsar** um jogador do lobby, antes de a partida começar, rejeitando automaticamente sua inscrição. Depois que a partida começa, ninguém mais expulsa.

Depois que a partida começa, as inscrições ficam travadas: não dá mais para se inscrever, aceitar nem rejeitar.

### Restrições
- A ficha deve estar aceita na campanha da partida
- Não é possível ter mais de uma inscrição ativa (pendente ou aceita) na mesma partida

## Partidas Públicas Futuras

A plataforma oferece uma listagem de partidas públicas futuras (upcoming). Esta lista mostra partidas:
- Marcadas como públicas
- Com data de início do jogo posterior ao momento atual
- De qualquer campanha (para descoberta por novos jogadores)

## Hierarquia Interna (durante o jogo)

```
Partida
├── Cenas — roleplay ou battle
│   └── Rounds — livre ou disputado
│       └── Turnos — ação de um personagem
│           └── Ações e Reações
└── Eventos de Jogo
```

A categorização de cenas (roleplay vs battle) serve para classificação e
leitura histórica. O modo do round (livre vs disputado) é independente da
categoria da cena — embora o esperado seja roleplay/livre e battle/disputado, o
mestre pode configurar diferente.

Ver `docs/game/cenas-e-turnos.md` para detalhes completos.

## Execução em Tempo Real

Quando uma partida é iniciada pelo mestre, todos os participantes (mestre e
jogadores inscritos) se conectam em tempo real ao servidor de jogo. O fluxo:

1. O mestre abre o **lobby** da partida ao entrar nele, e os jogadores entram depois. Antes de
   o mestre abrir, o jogador é avisado de que o lobby não está aberto. O mestre pode **cancelar** o
   lobby, e todos saem. Não há número mínimo de jogadores nem aviso de "pronto": quem decide a
   hora de começar é o mestre.
2. Mestre clica **"Iniciar Partida"** → todos recebem o evento
3. A partida roda em tempo real com troca de mensagens bidirecionais
4. Cenas, rounds, turnos e ações são transmitidos pela conexão em tempo real

## Visibilidade

- **Pública**: qualquer jogador pode visualizar
- **Privada**: só o mestre e os jogadores com ficha aceita na campanha a veem

## Em construção

### O histórico revelado no fim da partida

Direção do dono (2026-10-05): quando a partida acaba, quem participou dela passa a ver o
histórico **inteiro**, inclusive o que ficou escondido durante o jogo. Ainda não existe: hoje
cada um continua vendo, depois do fim, só o que via durante a partida. Falta decidir:

1. Quem conta como participante: só quem teve personagem inscrito, ou também quem assistiu?
2. O que é só do mestre (o cálculo, as condições que ele pôs, as ações canceladas dos outros)
   também se revela, ou só o que foi escondido pela visão e pelo Escondido?
3. A revelação chega também pela conexão ao vivo, ou só ao abrir o histórico de novo?

---

> **🔧 Para Desenvolvedores**
>
> Implementação técnica: [`docs/dev/enrollment.md`](../dev/enrollment.md) · [`docs/dev/match/`](../dev/match/)
> Código-fonte: `internal/domain/entity/match/`
