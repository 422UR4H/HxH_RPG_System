# Servidor WebSocket (Game Server)

## Arquitetura

Três camadas concorrentes: **Hub → Room → Client**.

```
Hub (1)
 └─ Room (por partida)
     ├─ Client (jogador 1)
     ├─ Client (jogador 2)
     └─ ...
```

- **Hub** — gerencia salas em `map[uuid.UUID]*Room` protegido por `sync.RWMutex`. `GetOrCreateRoom` cria a sala (recebendo UCs de domínio) e inicia sua goroutine (`go room.Run()`). `Stop()` encerra todas as salas.
- **Room** — event loop baseado em `select` com canais: `broadcast`, `register`, `unregister`, `stop`. Cada sala roda em sua própria goroutine. Recebe toda dependência externa num struct só, `RoomDeps` (`room_deps.go`: `StartMatchUC`, `KickPlayerUC`, carga e gravação do tabuleiro etc.); campo `nil` = capacidade ausente. Ver `.github/instructions/game-server.instructions.md`.
- **Client** — encapsula `gorilla/websocket.Conn` com duas goroutines: `ReadPump` (lê mensagens do WS e delega a `room.handleClientMessage`) e `WritePump` (escreve do canal `send` e envia pings). **Ninguém fecha `send`:** encerrar uma conexão (desconexão, troca de conexão, expulsão, fim de partida) é `Close()`/`CloseWith()`, que fecham o `done`; a `WritePump` esvazia a fila e só então escreve o quadro de fechamento. Fechar `send` derrubaria o processo (`send on closed channel`) se outra goroutine estivesse enviando naquele instante.

Constantes do Client:

| Constante        | Valor   |
|------------------|---------|
| `writeWait`      | 10s     |
| `pongWait`       | 60s     |
| `pingPeriod`     | 54s     |
| `maxMessageSize` | 1 MiB   |

`maxMessageSize` era 4096 B e derrubava o mestre no meio do envio de um mapa real (~5,8 KB);
ver [fog-of-war-postmortem.md](fog-of-war-postmortem.md), causa 4.

As [regras de percepção da partida](api/match-skill-tests.md#regras-de-percepção)
voltam ao mestre em `match_full_state.perceptionRules`. A sala grava a troca pelo
`RoomDeps.PerceptionRulesRepo` antes de confirmar em `perception_rules_updated`.

A decisão sobre um golpe fica na sessão. Só o mestre recebe
[`hidden_attack_policy_updated`](api/match-combat-ws.md#set_hidden_attack_policy)
e o mapa `match_full_state.hiddenAttackPolicies`. A trava da sala ordena o comando
e a abertura para impedir a alteração de um golpe já aberto.

A [Furtividade e a busca](api/match-skill-tests.md#furtividade-e-busca) entram por
`enqueue_action`. O mestre usa `request_search`, `edit_stealth` e `set_perception_viewers`.
O servidor separa `perception_updated` por leitor e recompõe `match_full_state.observations`
na entrada. A posição e as barras passam pelos filtros normais da sala. Na
surpresa com `keep`, o sucesso atualiza a lista da tentativa para o mestre.
A reação abre antes da nova resolução, inclusive quando a percepção muda o alcance.

Na retomada, `Hub.lockEntry` reserva só a partida que está entrando. Se precisar
criar uma sala, o servidor relê o fim antes de reconstruir a sessão. A partida
pode ter terminado desde a leitura anterior ao upgrade. Nesse caso o mestre
recebe `match_ended` e fechamento 4002. Falha ao reler o fim ou recuperar
suas permissões [fecha a conexão do mestre com 1013](api/game-lobby.md#falha-ao-retomar-a-partida).
O desligamento cancela as leituras pendentes.

Com a sessão pronta, a nova conexão do mestre pode receber o estado enquanto a anterior
conclui um comando. A sala toma `masterTurnMu` para escrita em `open_next_action`, `pull_action`,
`close_turn` e [`end_match`](api/match-clock.md#end_match). Os outros comandos do
mestre tomam a mesma trava para leitura. Assim o fim espera inclusive a
[inscrição do NPC](api/match-combat-ws.md#add_npc) e, ao pôr uma peça, a conclusão
da ação do mestre. A trava vem antes de `transitionMu` e das
[travas de gravação](match/clock.md#cadeia-de-trava-e-latência). Ao obtê-la, a sala
confere `client.done` e descarta comandos de uma conexão que já fechou.

Ao esvaziar, `Room.Run` só fecha a sala se `masterTurnMu.TryLock` conseguir a
trava. Enquanto um comando da conexão substituída ainda a segura, a sala
continua atendendo registros e envios. Toda `ReadPump` que executa um comando
já agendou o `unregister` para a saída. Ao sair, ela faz a sala conferir de
novo se está vazia, mesmo quando a conta já trocou de conexão. Essa espera
não se aplica ao desligamento pelo Hub.

## Máquina de Estados

```
Lobby → Starting (interno) → Playing → Closed
```

- **Lobby** → **Starting** quando a gravação do início e do elenco é confirmada
  ou a resposta do `COMMIT` se perde. Uma falha anterior ao `COMMIT` mantém
  o lobby aberto.
- **Starting** → **Lobby** se a [conferência do início](match/flows/04-estado-e-persistencia.md)
  mostrar que a transação foi desfeita. Se a leitura falhar, `startUnconfirmed`
  permanece ativo sob `transitionMu`. A repetição e a reconexão do mestre
  tentam a leitura de novo antes de liberar o mapa.
- **Starting** → **Playing** quando `resumeStart` instala a sessão, o mapa ativo
  e os filtros. O estado interno `roomStateStarting` nunca sai em `room_state`.
  Se falhar a recarga do mapa, `Init` ou a leitura da exploração, o mestre pode repetir
  [`start_match`](api/game-lobby.md#start_match) ou reconectar. Ambos retomam
  a preparação da sessão a partir do início gravado.
- **Playing** → **Closed** quando a sala fica sem clientes e sem comandos do mestre em curso, quando o `end_match` é gravado (`match_ended` e fechamento 4002) ou via `Hub.Stop()`.
- Só a conexão do **mestre** cria a sala (abre o lobby). O jogador que conecta sem sala recebe `lobby_not_open` + close 4001; o mestre pode cancelar o lobby (`cancel_lobby` → `lobby_closed`). Contrato: [`api/game-lobby.md`](api/game-lobby.md).

O início e a retomada de uma sala sem sessão tomam `transitionMu` para escrita.
O registro em `Run` e os comandos comuns aguardam com a trava de leitura. Assim,
só uma chamada a `Init` consulta o par de cena e round por vez. A trava de escrita
cobre também a gravação do par e os envios iniciais. O I/O fica fora de `r.mu`.
Ao registrar, a sala confere se o início continua pendente antes de substituir um
socket da mesma conta ou enviar o mapa. Ver o
[ciclo da partida](match/flows/02-ciclo-de-vida-da-partida.md).

Com a sessão já restaurada, uma falha só na leitura da exploração mantém
o mapa disponível. A próxima conexão tenta [completar a memória](api/game-lobby.md#paredes-que-o-jogador-recebe-em-map_full_state)
sem recarregar o tabuleiro. `fogRetry` captura a sessão, o mapa e a revisão.
Uma goroutine lê a exploração no banco e devolve o resultado a `Run`.
Enquanto aguarda, `Run` distribui o chat e atende entradas e saídas,
inclusive a [pausa imediata se o mestre sair](match/clock.md#mestre-sai).

Cada conta aguarda a consulta em um único lugar na fila, fora de `clients`.
Uma aba nova substitui a anterior, mesmo na fila. Assim, a saída da aba
substituída não remove a nova nem pausa o relógio. Um registro pendente
mantém a sala aberta mesmo quando sai o último cliente de `clients`.
A `ReadPump` já lê o WebSocket enquanto a conta espera, inclusive para
responder a pings e enviar `unregister` no fechamento remoto. Quando não
resta nenhuma conexão ativa ou pendente, a sala cancela a consulta.
A saída da última aba da conta limpa as últimas barras, efeitos, guardas
e opções de reação enviados a ela. Se a conta for do mestre, a sala também
apaga a peça que ele observava. A saída de uma aba substituída preserva
os dados da conexão atual.

Se chegarem comandos antes dos retratos, `holdCommands` guarda os quadros
dessa conexão até `roomReady`. A fila usa os limites de transporte de 256
quadros (`cap(send)`) e 1 MiB no total (`maxMessageSize`). Quando o próximo
quadro ultrapassa um dos limites, `Run` conclui só esse registro com a
exploração parcial disponível. A consulta segue em andamento. Assim que a
sala enfileira os retratos, a conexão executa os comandos na ordem, incluindo
o quadro que disparou a entrada. Uma aba substituída antes dos retratos
perde seus comandos pendentes.

Com a fila cheia, a `ReadPump` ainda pode ler o fechamento. Se o próximo
quadro trouxer outro comando, ela aguarda a execução dos comandos pendentes
e processa esse quadro antes de voltar a ler o WebSocket.

A trava `closeMu` ordena a saída observada pelo servidor e a liberação por
`SetRoom`. Se a `ReadPump` sinalizar a saída antes de `SetRoom`, ela fecha
`fogWait.left` e `holdCommands` descarta a fila.
Se `SetRoom` vier primeiro, a conexão executa os comandos autorizados antes
de enviar `unregister`. É ao processar esse sinal que a sala pausa o relógio
pela saída do mestre, sem retroagir ao fechamento da aba no navegador.

Ao retomar os registros, `Run` verifica se a conexão continua aberta e
retoma `transitionMu` para leitura. Para incorporar as descobertas, toma
`mapPublishMu` para escrita, confere a sessão, o mapa e a revisão e enfileira
os mapas dos jogadores afetados que **já estavam conectados**. Quem aguardava
recebe os retratos atuais. Se a partida terminou durante a consulta, recebe
`match_ended` e o fechamento 4002. A parada do hub cancela a leitura pendente.
Se a leitura já teve sucesso, a sala conclui os registros aceitos antes de parar.

A sala toma `mapPublishMu` para leitura ao enviar avisos de peça, parede
ou visão e ao enviar o mapa ao dono da peça. Se a peça de um jogador já
conectado se mover durante a recuperação, o último mapa dele inclui a
posição nova e as paredes recuperadas. A gravação do movimento fica fora
dessa trava, por isso a sala pode atender à parada do Hub enquanto a
gravação termina.

A entrega inicial de quem entra segue a ordem normal do registro.
Um aviso de movimento pode chegar antes do primeiro mapa, que ainda
mostra a posição no instante da captura.

Se a carga do próprio mapa falhar, vale
[`board_unavailable`](api/match-combat-ws.md#board_unavailable).

O chat independe do mapa. A `ReadPump` de cada remetente aguarda uma vaga
em `broadcast` sem tomar `transitionMu` e preserva a ordem das mensagens.
Assim `Run` pode concluir um registro, entregar os retratos e voltar a
distribuir a fila às conexões que estiverem na sala. Se `Run` sair, o
fechamento de `done` libera o chat que ainda aguardava uma vaga.

Fechar o lobby ou encerrar a partida pode coincidir com a parada do hub. Todas essas
chamadas a `Room.Stop` fecham o canal `stop` uma única vez (`sync.Once`). O pedido
de parada retorna sem esperar a saída da sala. Só `Room.Run` fecha `done`, ao sair.

As tabelas abaixo são o núcleo original do protocolo. As mensagens do lobby, do mapa e da mesa
estão nos contratos: [`api/game-lobby.md`](api/game-lobby.md), [`api/maps.md`](api/maps.md)
(névoa e paredes), [`api/match-maps.md`](api/match-maps.md) e
[`api/match-combat-ws.md`](api/match-combat-ws.md).

## Protocolo de Mensagens

Struct base:

```go
type Message struct {
    Type      MessageType
    Payload   json.RawMessage
    SenderID  uuid.UUID
    Timestamp time.Time
}
```

### Server → Client

| Tipo             | Payload                | Quando                                  |
|------------------|------------------------|-----------------------------------------|
| `room_state`     | `RoomStatePayload`     | Ao conectar (estado completo)           |
| `player_joined`  | `PlayerPayload`        | Novo jogador entra                      |
| `player_left`    | `PlayerPayload`        | Jogador sai                             |
| `player_kicked`  | `PlayerKickedPayload`  | Mestre expulsa jogador do lobby         |
| `match_started`  | —                      | Mestre inicia a partida                 |
| `chat_message`   | `ChatPayload`          | Mensagem de chat                        |
| `error`          | `ErrorPayload`         | Erro (code + message)                   |

### Client → Server

| Tipo           | Descrição                            |
|----------------|--------------------------------------|
| `start_match`  | Mestre solicita início               |
| `kick_player`  | Mestre expulsa jogador               |
| `chat`         | Mensagem de chat                     |

Payloads auxiliares:
- `ErrorPayload { Code, Message string }`
- `PlayerPayload { UUID, Nickname }`
- `RoomStatePayload { MatchUUID, State, Players []PlayerInfo }`
- `PlayerInfo { UUID, Nickname, IsMaster, IsOnline }`
- `ChatPayload { Message string }`
- `KickPlayerPayload { PlayerUUID uuid.UUID }` — enviado pelo mestre
- `PlayerKickedPayload { UUID, Nickname, Reason }` — broadcast para todos

## Ciclo de Vida da Conexão

`Handler.HandleWebSocket` executa:

1. **Autenticação** — token via query param (`?token=`) ou header (`Authorization: Bearer`). O log de acesso do servidor de jogo omite a query inteira para preservar o token e o apelido. Proxies que registrem URLs precisam do mesmo cuidado.
2. **Parse** — extrai `match_uuid` do query param.
3. **Autorização** — verifica se é mestre (`GetMatchMaster`) ou jogador com inscrição **aceita** (`EnrollmentChecker`; `IsPlayerEnrolledInMatch` filtra `status = 'accepted'`).
4. **Upgrade** — HTTP → WebSocket via gorilla upgrader.

Falhas antes do upgrade respondem em HTTP, nunca pelo socket: token inválido → 401;
`match_uuid` ausente ou malformado → 400; partida inexistente → 404 (qualquer erro de `GetMatchMaster` vira 404, inclusive falha de banco); nem mestre nem inscrito
aceito → 403; falha ao ler o fim da partida → 500. Depois do upgrade, recusas viram mensagem +
quadro de fechamento (`lobby_not_open`/4001, `match_ended`/4002).

**Quem mandou é a conexão, não o payload.** O JWT é validado **uma vez**, no handshake; a
conexão segue viva mesmo depois que o token expira. O navegador [prepara a sessão por HTTP](api/match-session.md) antes de conectar a mesa. O lobby não renova o login. Toda
autorização usa o `userUUID` do `Client`; `senderId` e `timestamp` de uma mensagem são sempre
carimbados pelo servidor (`NewServerMessage`/`NewClientMessage`), e os do cliente são ignorados.
**Reconexão** é uma conexão nova na mesma sala: recebe o estado atual (`room_state`,
`map_full_state` e, com a partida iniciada, `match_full_state`), sem replay de mensagens perdidas.
As [barras compartilhadas](api/match-status-effects.md#set_vital_viewers) voltam
conforme a permissão da partida e a visão atual. A configuração só vai ao mestre.

Se o mapa falhou ao carregar, a sala aguarda a recuperação da visão antes de
atualizar barras compartilhadas. Se a Furtividade da ação ainda está sendo
resolvida, a conexão recebe a abertura pelo fluxo normal, depois que a sala
fixar [quem a percebeu](api/match-combat-ws.md).
5. **Client** — cria `Client` com `userUUID`, `nickname`, `conn`, canal `send`.
6. **Registro** — registra client na Room (canal `register`).
7. **Goroutines** — inicia `go ReadPump()` e `go WritePump()`.

```go
// TODO: IN PRODUCTION, IMPLEMENT ORIGIN CHECKING (in upgrader.CheckOrigin)
```

Dependências do handler:
- `MatchRepository` — busca dados da partida e mestre.
- `EnrollmentChecker` — verifica inscrição do jogador.
- `RoomDeps` — repassado à sala (inclui `IStartMatch` e `IKickPlayer`, abaixo).

Servidor (`Server`) usa chi router com duas rotas:
- `GET /ws` — HandleWebSocket
- `GET /health` — health check

Timeouts: Read=15s, Write=15s, Idle=60s.

## Integração com Domínio

A Room delega operações de negócio a use cases de domínio via interfaces locais:

```go
type IStartMatch interface {
    Start(ctx context.Context, matchUUID uuid.UUID, masterUUID uuid.UUID) error
}
type IKickPlayer interface {
    Kick(ctx context.Context, matchUUID uuid.UUID, playerUUID uuid.UUID, masterUUID uuid.UUID) error
}
```

- **StartMatch** verifica se o remetente é o mestre. Só chama `StartMatchUC.Start`
  no lobby. Um início já confirmado segue direto para `resumeStart`.
- **KickPlayer**: Valida permissão de mestre, chama `KickPlayerUC.Kick` que rejeita o enrollment no banco, depois desconecta o client e envia `player_kicked` para todos.

Depois do registro, as goroutines da sala não dependem do contexto HTTP.
O contexto de `StartMatch` é cancelado por `Room.Stop`, inclusive com um registro
à espera de `transitionMu`. A desconexão do mestre por si só deixa o comando
terminar. A retomada durante a conexão usa o contexto reservado por `Hub.lockEntry`,
inclusive ao gravar a cena e o round em uma sala recriada. Assim a parada pode
interromper a gravação antes mesmo de o Hub publicar a sala.

## Referências de Código

| Arquivo           | Responsabilidade                                |
|-------------------|-------------------------------------------------|
| `game/hub.go`     | `Hub` (gerencia salas, mutex, stop)             |
| `game/room.go`    | `Room` (event loop, estados, StartMatch)        |
| `game/client.go`  | `Client` (ReadPump, WritePump, ping/pong)       |
| `game/message.go` | `Message`, tipos de payload, MessageType        |
| `game/handler.go` | `HandleWebSocket` (auth, upgrade, registro)     |
| `game/server.go`  | `Server` (chi router, timeouts, health check)   |
