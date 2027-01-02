# Game Server — Lobby WebSocket Protocol

**Status:** In progress
**Server port:** 8081
**URL:** `ws://localhost:8081/ws?match_uuid=<uuid>&token=<jwt>&nickname=<name>`

## New Messages (Task 1: Lobby lifecycle)

### Server → Client

#### `lobby_closed`

Broadcast to all clients when the master cancels the lobby (via `cancel_lobby`).

```json
{ "type": "lobby_closed", "payload": "{}" }
```

#### `lobby_not_open`

Sent to a participant who tries to connect before the master has opened the lobby.

```json
{ "type": "lobby_not_open", "payload": "{}" }
```

The server immediately follows with a WebSocket close frame (code 4001, reason: "lobby not open") and closes the connection.

> **4001 e 4002 são terminais.** O cliente não reconecta em nenhum dos dois. 4001 = lobby não aberto; **4002 = partida encerrada** (ver abaixo).

**Partida encerrada (`match_ended` + 4002).** Quem conecta (lobby ou mesa, mestre ou jogador inscrito) a uma partida já encerrada recebe `match_ended` e o close frame com código **4002**, motivo `"match ended"`, logo depois do upgrade — nenhuma sala é criada. O cliente não deve reconectar. Ver [`match-clock.md`](match-clock.md#match_ended).

A player gets the exact same message if the room closed in the narrow gap between the
server checking it exists and actually registering the connection (B7, spec §4.6,
`Room.Register` returning `ErrRoomClosed` instead of hanging on a dead room) — from the
player's side there is no way to tell a room that never opened from one that just closed;
either way the lobby only reopens when the master reconnects. The master never sees this:
on the same race it transparently retries against a freshly (re)created room.

**Partida encerrada durante a conexão.** O fim pode ser gravado depois da primeira
consulta, antes mesmo de o servidor procurar a sala. O servidor relê o fim antes de
criar outra sala para o mestre ou de recusar a entrada de um jogador sem sala.
Se a partida terminou, ambos recebem `match_ended` e fechamento **4002**. O mesmo
vale para quem chega à sala já encerrada enquanto ela ainda atende registros.

#### Falha ao retomar a partida

Se o servidor não conseguir reler o fim depois do upgrade, confirmar o início ou
recuperar a sessão e suas permissões, o mestre recebe `error` com código `game_error` e a
mensagem “Não foi possível carregar a partida. Tente entrar de novo.” O socket
fecha com **1013** (`try again later`). O mestre pode tentar entrar de novo.
Nenhum estado de sala ou mapa é enviado nessa conexão.

Um jogador que chega durante a inicialização aguarda o resultado, inclusive
quando o mestre já está conectado e enviou [`start_match`](#start_match).
Se a sala não abriu, recebe `lobby_not_open` e 4001. A recusa acontece antes
de substituir uma conexão anterior da mesma conta. Se a partida acabou, vale
`match_ended` e 4002.

#### `connection_replaced`

The same account (master or player) opening a second connection — a second tab, a reload
whose old tab did not close in time — makes the **last** connection win (B4, spec §4.6). The
OLD connection gets:

```json
{ "type": "error", "payload": { "code": "connection_replaced", "message": "Sua conta entrou de novo em outro lugar." } }
```

and the server closes it right after. The lobby itself is untouched — the new connection
keeps whatever seat the account had. Full contract (who receives it, what the client should
do about it) in [`match-combat-ws.md`](match-combat-ws.md#connection_replaced), since the
same `register` path is shared by the lobby and a live match.

#### `board_unavailable`

Ao entrar em uma sala que ainda não conseguiu carregar o tabuleiro, o mestre ou
jogador recebe `error` com o código `board_unavailable` logo depois de `room_state`.
A conexão continua aberta. Reconectar tenta a leitura de novo. Ver
[`match-combat-ws.md`](match-combat-ws.md#board_unavailable).

### Client → Server

#### `start_match`

O mestre inicia a partida. Se falhar a gravação do início e dos participantes,
o lobby continua aberto. Depois da confirmação, a sala aguarda o mapa ativo,
a sessão e as permissões de cada jogador antes de anunciar a partida. Com mapa,
também precisa ler a exploração de cada jogador, inclusive a que veio por
[herança](match-maps.md). Uma leitura sem descobertas é válida. Uma partida
sem mapa pode começar normalmente.

Se falhar uma dessas etapas obrigatórias, o mestre recebe `error` com código
`forbidden` **no mesmo socket, que continua aberto**. Ele pode repetir
`start_match` ou [entrar de novo](#falha-ao-retomar-a-partida). A operação
aproveita o início e o elenco já gravados. Enquanto falta a sessão, ninguém
recebe o mapa do lobby, e os comandos de lobby não podem alterar o tabuleiro,
cancelar a partida ou mudar o elenco.

No sucesso, quem estava no lobby recebe `match_started`, `map_full_state` e
`bars_updated` nessa ordem, com a visão de cada destinatário. Quem entra na
partida já pronta recebe os retratos de reconexão. Repetir `start_match`
com a partida em andamento continua retornando `forbidden`.

#### `cancel_lobby`

Sent by the master to cancel the open lobby. Broadcasts `lobby_closed` to all connected clients and stops the room.

```json
{ "type": "cancel_lobby", "payload": "{}" }
```

Error if sender is not the master or room is not in lobby state:

```json
{ "type": "error", "payload": "{\"code\":\"forbidden\",\"message\":\"...\"}" }
```

#### O tabuleiro é do servidor (B14, spec §4.3 "Quem carrega")

O game server carrega o tabuleiro sozinho — do banco (`match_boards`, a linha salva da
partida; ou, se a partida nunca salvou uma, um retrato do mapa anexado a ela), não do
cliente:

- **quando a sala nasce** — o primeiro cliente (sempre o mestre, único caminho que cria a
  `Room`) a se conectar dispara a leitura;
- **enquanto a partida ainda é lobby**, **a cada conexão do mestre** —
  reconectar (aba nova, F5) recarrega, o que cobre uma edição do mapa antes do primeiro
  movimento;
- **ao confirmar ou recuperar o início**, a sala recarrega o mapa ativo,
  mesmo que já tenha carregado o anexo do lobby;
- **se a sala foi recriada para uma partida em andamento**, o servidor carrega
  o tabuleiro ao abri-la. Uma reconexão do mestre preserva o tabuleiro em uso.
- **se a última carga falhou e a sala está sem tabuleiro**, qualquer conexão
  pode repetir a leitura no lobby aberto ou com a sessão pronta. Uma conexão
  que ainda não consegue carregar o tabuleiro recebe
  `board_unavailable`. Só uma leitura bem-sucedida reenvia `map_full_state`
  aos demais. Com sessão ativa, a tentativa do mestre também reenvia
  `match_full_state` mesmo se a leitura falhar. A do jogador não reenvia
  esse retrato. Um tabuleiro instalado nunca é recarregado por jogador.

Quando há tabuleiro, tanto na entrada quanto na troca de conexão, o
[mapa](maps.md#map_full_state) chega depois de `room_state` e, com sessão
ativa, antes de [`match_full_state`](match-combat-ws.md#match_full_state).
O mestre vê o tabuleiro completo. Na partida, cada jogador recebe o recorte
da sua visão. Os avisos de movimento posteriores à captura chegam depois
desses retratos.

#### `piece_moved` / `piece_removed` são só do lobby (B14)

Quem move ou remove uma peça pelo socket, e o que o servidor valida, mudou de "o cliente
decide" para o servidor ser a autoridade — inclusive recusando os dois verbos por completo
fora do lobby. Contrato completo (tabela mestre/jogador × lobby/partida, payloads, mensagens
de erro) em [`match-maps.md`](match-maps.md#websocket-piece_moved--piece_removed-client--server).

Se um comando da conexão anterior mover ou remover uma peça depois
da captura do primeiro mapa, a nova conexão recebe outro `map_full_state`.
Esse mapa inclui também a edição que a própria conexão nova fizer antes
do envio. A conta de origem continua sem eco dos comandos.

Quando o mestre reconecta e a sala já recarregou o tabuleiro, cada jogador
que permaneceu no lobby recebe um novo mapa. Se ele arrastar a própria
peça durante a captura desse mapa, o reenvio já mostra a posição nova.
Os demais participantes recebem o aviso do arrasto.

Se o jogador já recebeu o arrasto para a coluna 3, o primeiro mapa do
mestre e o reenvio ao jogador mantêm a coluna 3, mesmo que o banco ainda
mostre a 2. Uma peça removida também continua fora. Vale a edição mais
recente da sala para o [mesmo anexo](match-maps.md#o-tabuleiro-da-partida).
Trocar ou remover o anexo por HTTP continua valendo na recarga.

#### `map_state_sync` (obsoleto desde B14)

**Não escreve mais nada no tabuleiro.** O servidor aceita a mensagem e **ignora o
payload inteiro** — `pieces`, `walls` e `grid` não têm efeito algum — e responde **só ao
remetente** (deve ser o mestre; `forbidden` para qualquer outro) com o `map_full_state`
**atual do servidor**, não o que o payload carregava. Mantido só para o front que ainda
manda esse sync não quebrar; será removido do contrato quando a Fase 13 tirar o envio do
front.

```json
{ "type": "map_state_sync", "payload": { "pieces": [], "walls": [], "grid": null } }
```

Antes de B14 este verbo era como o mestre semeava o tabuleiro em memória do servidor — o
servidor não lia o mapa do banco, e derivava a linha de visão de cada jogador a partir do
que chegava aqui. A seção anterior descreve como o servidor faz isso agora, sozinho.

O servidor recusa a sincronização do mestre com `forbidden` enquanto aguarda
a recuperação do início. Para um jogador, a recusa continua sendo `forbidden`
com a mensagem “Só o mestre pode fazer isso.”

```json
{ "type": "error", "payload": "{\"code\":\"forbidden\",\"message\":\"...\"}" }
```

#### Paredes que o jogador recebe em `map_full_state`

Uma parede é enviada quando qualquer trecho dela está na linha de visão do jogador — o
teste amostra ao longo do segmento e desloca cada amostra em direção ao observador. Isso é
necessário porque uma parede que **bloqueia** a visão fica exatamente sobre a borda do
polígono de visibilidade: testar o ponto médio pela regra de contenção responde "não
visível", e a parede some da tela do jogador justamente quando ele mais precisa dela (para
abrir uma porta, arrombar, atacar). Paredes atrás de outra continuam ocultas.

Em modo `explored`, toda parede que passou nesse teste é gravada na **memória** do
jogador e continua a ser enviada mesmo depois que ele sai da linha de visão. A memória
registra a parede observada (por id), não a região do mapa: um modelo por célula gerava
falso negativo (parede vista cujo centro de célula nunca entrou no polígono era
esquecida) e falso positivo (trecho ocluído numa célula iluminada era lembrado). Em modo
`live` a parede some ao sair da visão. Nos dois modos, quem vê uma
[porta secreta aberta](maps.md#máscara-de-porta-secreta-não-revelada) durante
a partida continua reconhecendo a porta mesmo depois que ela fecha.
No lobby, os jogadores não descobrem portas.

Ao reabrir uma partida em andamento, se só a leitura da exploração falhar,
a sala mantém o mapa e a visão atual. O jogador segue vendo as paredes
descobertas desde a reabertura. A próxima conexão de mestre ou jogador tenta
recuperar as anteriores. Quem já está na mesa e recupera paredes ou portas
descobertas recebe outro `map_full_state`, sem reiniciar o combate.
O mestre já vê o mapa completo.

**O teste que revela é o teste que grava** (desenho aprovado em 2026-08-05; por que foi decidido: `docs/superpowers/specs/2026-08-05-tactical-map-wall-memory-design.md`): `FilterMapState` e `SeenWalls` usam a
mesma função `wallInLOS`, no mesmo pacote (`internal/domain/match/service/`), então não há
caminho em que uma parede apareça para o jogador sem entrar na memória.
`TestSeenWallsAgreesWithFilterMapState` quebra se alguém mexer num lado e esquecer o outro. A
memória é da parede **inteira**: quem viu uma ponta de um vão longo lembra dele todo (aceito; uma
máscara por trecho seria evolução futura).

O servidor **não** envia dado de memória ao cliente. O cliente desenha todas as paredes
que recebeu e usa o polígono de visibilidade para decidir o brilho de cada pixel: nítido
dentro da linha de visão, esmaecido fora dela.

### Mapa depois da abertura

O anexo do lobby determina a abertura. O mestre pode iniciar sem mapa e escolher o primeiro durante a partida. Depois do início, o servidor carrega o retrato ativo e a revisão persistida, inclusive ao reabrir a sala. Consulte [troca de mapa](match-maps-live.md) e [continuidade entre partidas](match-maps.md).
