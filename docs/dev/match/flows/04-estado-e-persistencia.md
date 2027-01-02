# 04 — Estado e persistência

## Quem é dono de quê

```mermaid
flowchart TB
    subgraph room["Room (internal/app/game) — dono do lock r.mu"]
        direction TB
        rc["clients[userUUID] *Client<br/>state RoomState · masterUUID"]
        rp["pieces[pieceID] PieceMovedPayload<br/>walls[id] · grid<br/><i>estado de lobby, pré-sessão</i>"]
        rs["session *MatchSession"]
    end

    subgraph sess["MatchSession — estado da partida"]
        direction TB
        s1["activeScene · activeRound · activeQueue"]
        s2["charSheets · statuses · participants · charToPlayer"]
        s3["walls · grid  (cópia sincronizada do Room)"]
        s4["fogMode · memories · visCache"]
        s5["scenePersisted · roundPersisted"]
    end

    DB[("Postgres")]

    rs --> sess
    sess -->|"PiecePositionSource<br/>(posições vêm do Room)"| rp
    room -->|IRoundRepository| DB
    DB -->|InitMatchSessionUC| sess
```

**`MatchSession` não tem lock próprio.** `room.go` é a única serialização: quem tocar na
sessão precisa segurar `r.mu` (leitura ou escrita conforme o caso). Isso está documentado em
`.github/instructions/game-server.instructions.md` e é fácil de violar — todo `Execute` novo
que receber a sessão herda essa obrigação. Quando um golpe ou interação altera uma parede,
a sala atualiza a cópia do tabuleiro e a da sessão sob a mesma trava de escrita. Assim, a
declaração de movimento só pode consultar a parede antes ou depois da alteração completa.
No fechamento, `MatchSession.applyResolution` aplica o dano na sessão antes de calcular
a próxima ação. A sala copia o resultado para o tabuleiro ainda sob a trava de `Execute`
e a libera antes de avisar os clientes e recalcular a visibilidade.

Se `open_next_action` ou `pull_action` fecha um ataque e abre uma interação com a mesma
porta, a interação já considera a Vida restante. Se a porta caiu, não há interação
nem aviso de mudança de estado. Se resistiu, a sala grava primeiro o tabuleiro com o
dano e só então aplica a interação na abertura do próximo turno.

A sessão guarda o resultado de cada interação até o fechamento, inclusive se falhou.
A prévia, a reconexão do mestre e a resolução liquidada mostram o que a abertura fez.
Se o `toggle` abriu a porta e o mestre a fechou depois, o resultado da interação traz
`open: true` e o tabuleiro gravado traz a porta fechada. O golpe continua a ser
recalculado sobre o tabuleiro atual.

Após uma edição, `TurnResolver` percorre os alvos na ordem atual de `targetId`.
Para cada ocorrência de uma parede, lista o ataque se ela ainda estiver de pé.
Em seguida inclui a interação daquela ocorrência na abertura, mesmo que a
parede já tenha caído ou saído do mapa.
As interações dos alvos retirados vêm no fim, na ordem em que aconteceram.
Acrescentar um alvo não executa outra interação. A sessão descarta essa lista
ao fechar o turno, antes de calcular a abertura seguinte.

Na reconexão, `Room.buildMapFullState` copia `PlayerMemory.Seen` do jogador sob
`r.mu.RLock()`, na mesma leitura das peças, paredes e polígonos de visão.
A sala solta a trava antes de filtrar e enviar o [`map_full_state`](../../api/game-lobby.md#paredes-que-o-jogador-recebe-em-map_full_state).
Se a peça se move depois da captura, a parede descoberta nesse movimento
só aparece a partir do retrato da nova posição.

## O que sobrevive a um restart

| Estado | Persistido? | Onde |
|---|---|---|
| `Match` (título, datas, público) | ✅ | `matches` |
| `Participant` / enrollment | ✅ | `enrollments` + `character_sheets` |
| `Scene` (id, categoria, descrição, createdAt/finishedAt) | ✅ | via `PersistTurnClose` / `CloseSceneAndRound` |
| `Round` (id, mode, createdAt/finishedAt) | ✅ | nasce linha (`EnsureSceneAndRound`); o fim dele e a linha do seguinte vão juntos — na transação do `PersistTurnClose` quando o mesmo comando fechou um turno (`TurnCloseData.NextRound`), senão no `PersistRoundClose` |
| `Turn` **fechado**, sua `Action` **e suas reactions** | ✅ | `PersistTurnClose` (atômico) |
| `TurnResolution` **liquidada** | ✅ | `turns.resolution` JSONB — a colisão, não só a declaração |
| Valores que o mestre sobrepôs | ✅ | `overridden_action_values`, drenados do `MatchSession` na mesma transação |
| O que cada jogador viu, ao vivo, do movimento da action e do pouso de uma fuga | ✅ | `action_move_viewers` e `turn_landing_viewers`, na mesma transação — o `GET /history` projeta o `move`/`landing` por eles |
| HP após o dano | ✅ | `UpdateStatusBars`, na transação do `PersistTurnClose` (`TurnCloseData.StatusBars`), nos **três** verbos que fecham turno |
| Remoção de Morto já gravada | ✅ | A sessão recupera a remoção em `status_effect_events` da própria partida. [A marca da ficha só muda no encerramento](../status-effects.md#morte-fase-2). |
| `Turn` **aberto** | ❌ | só memória |
| `activeQueue` (ações declaradas, não abertas) | ❌ | **morre com o processo** |
| Atos do mestre | ✅ | `master_actions` e `master_action_viewers`, no fechamento se o turno estiver aberto |
| Percepção no instante da ação e do status | ✅ | [Restrições, leitores e revelações](../status-effects.md#histórico-eventos-listas-revelações-e-âncoras) |
| Dados de perícia removida pelo mestre | ⚠️ | vivem na memória enquanto o turno está aberto; no fechamento vão para `overridden_action_values`, **nunca** para o histórico da action |
| `Action.Interact` e `Action.SystemBias` | ❌ | **sem coluna** — ver `05-lacunas.md` |
| `visCache` (polígonos de LOS) | ❌ | recalculado |
| `PlayerMemory` (névoa `explored`) | ✅ | `player_memories`, por partida, mapa e jogador. A sala carrega a memória com o tabuleiro e grava as descobertas do turno no fechamento. |

> **A resolução persistida é a do fechamento.** Ela é recalculada a cada reaction e a cada
> edição do mestre; a que vale é a que teve o dano aplicado, nunca um dry-run.

> **Falha de persistência é logada e engolida, por desenho.** O turno já fechou em memória e a
> mesa não pode parar. Um teste que queira provar que algo foi gravado tem que olhar o banco,
> não o retorno da operação.
| Peças no tabuleiro | ✅ (lobby) | `match_maps`; em partida o `Room` é a fonte viva |

**Consequência prática:** um restart no meio de um round perde todas as intenções
declaradas. A partida rehidrata na cena/round corretos (`FindActiveSession`), mas com a fila
vazia e sem turno aberto. É aceitável hoje; vira problema quando a fila tiver peso de jogo.

## Leitura do histórico

`cmd/api` usa `round.NewMatchHistory`. A cada [pedido de histórico](../../api/match-history.md#fechamento-durante-a-leitura),
o método `Get` abre uma transação PostgreSQL `REPEATABLE READ` somente de leitura.
A consulta inicial à partida fixa o instantâneo. Todos os repositórios
do `GetMatchHistoryUC` usam essa transação. Isso inclui a participação na
campanha, as fichas, a árvore de turnos, eventos, ações do mestre, canceladas,
status, listas e revelações, correntes, cobranças, lotes, testes automáticos
e observações. O gateway encerra a transação antes de o handler montar o JSON.
Se uma consulta falhar, o handler recebe o erro sem resultado parcial.

`PersistTurnClose` pode concluir enquanto a API lê a árvore e os eventos
em consultas separadas. O pedido em andamento conserva o instantâneo inicial.
Assim, o agrupamento por turno ainda pode encaminhar a `rounds[].events`
uma ação antiga cujo turno nunca foi gravado, sem confundi-la com uma ação
do fechamento em curso.

## Vida entre dois turnos

`open_next_action` e `pull_action` podem fechar A e abrir B no mesmo comando.
Quando o caso de uso retorna, o tratamento na abertura de B já pode ter tirado
Vida da ficha atingida em A. A sessão guarda em `DamagedCharacter.PreviousHP`
o valor lido antes de cada desconto. Se vários testes de B tiraram Vida da
mesma ficha, vale o valor anterior ao primeiro deles para gravar A.

Em `transitionChainsLocked`, a sala inicia `Room.openingSheets` antes de
registrar a corrente de B. Até o banco responder sobre A, a primeira mudança
de Vida de cada ficha em B guarda a Vida e a marca de gravação anteriores.
Mesmo que a corrente não tire Vida, um jogador pode rolar um
[teste de lote](../skill-tests.md#gravação) nesse intervalo. Os próximos
descontos em B renovam a marca da ficha sem perder o primeiro valor.

Sob `persistMu` e `r.mu`, `closedSheetsLocked` copia as pendências anteriores
e o dano de A. O ajuste de Stamina ou Aura em A vai junto, mesmo quando B
mudou a Vida. Uma [cobrança do relógio](../clock.md#gravação) na mesma ficha
retira a entrada dela de `openingSheets`, para o fechamento respeitar a
cobrança mais recente.

A sala solta `r.mu` para gravar e descarta só as marcas que o banco confirmou.
Se A quitou uma pendência anterior, as mudanças de B na mesma ficha esperam
o fechamento de B. `TestTurnCloseKeepsNextTurnRolls` confere as rolagens
antes da cópia e durante a gravação. `TestTreatmentOnTurnChange` confere os
valores na mesa e no PostgreSQL, inclusive após reiniciar a sala.

## As flags de persistência

`scenePersisted` e `roundPersisted` indicam se a cena e o round criados em
memória já têm linhas no banco. No início, a sala tenta gravar o par antes
de anunciar a partida, mesmo que nenhum turno venha a fechar. Se essa escrita
falhar, `PersistTurnClose` pode gravar o par com o turno e a ação.

```mermaid
stateDiagram-v2
    [*] --> NaoPersistido: NewScene/NewRound (ChangeScene, CloseRound)
    NaoPersistido --> Persistido: EnsureSceneAndRound / PersistTurnClose / PersistRoundClose ok → MarkRoundPersisted()
    Persistido --> NaoPersistido: ChangeScene / CloseRound cria os próximos
    Persistido --> [*]: CloseSceneAndRound / fim do round (PersistTurnClose com NextRound, ou PersistRoundClose)
```

`NewMatchSessionWithState` (retomada) nasce com as duas flags em `true`, porque veio do banco.
`NewMatchSession` (partida nova) nasce com as duas em `false`.

## Onde o I/O acontece

O domínio não faz I/O. Os UCs de sessão também não (desde 2026-10-02 nem `CloseRoundUC`, nem os
três de fechamento de turno, que gravavam o HP). Quem escreve no banco durante o jogo é o `Room`,
fora de `r.mu`:

| Gatilho | Chamada | Camada |
|---|---|---|
| turno fecha (`close_turn`, `open_next_action`, `pull_action`) — com o HP aplicado e, se o mesmo comando acabou o round, o fim dele e o round seguinte | `IRoundRepository.PersistTurnClose` (uma transação) | `Room` |
| `change_scene` | `IRoundRepository.CloseSceneAndRound` | `Room` |
| round acaba sem turno fechado no mesmo comando (nenhuma ação na fila consegue mais pagar o preço) | `IRoundRepository.PersistRoundClose` (fim + round seguinte, uma transação) | `Room` |
| `start_match` no lobby | `IRepository.StartMatch` (início e participantes na mesma transação) | `StartMatchUC` |
| início confirmado, inclusive na retomada | `IRoundRepository.EnsureSceneAndRound` (uma transação se o par ainda não estiver gravado) | `Room` |

Uma parada entre os dois comandos `INSERT` desfaz a cena e permite à próxima sala
abrir um único par de cena e round. Os fechamentos de turno, de round, de
cena e de partida e a troca de mapa usam o mesmo gravador dentro das suas
próprias transações.

Se falhar a recarga do tabuleiro, a criação da sessão ou a leitura da
exploração depois de confirmar o início, a [retomada](02-ciclo-de-vida-da-partida.md) preserva o horário e
o elenco. A sala relê o mapa ativo e associa seu UUID à sessão antes de
calcular a visão. Assim o fechamento do turno grava a memória da névoa
no mesmo mapa que recebeu os movimentos.

Ao recriar a sala de uma partida em andamento, `loadBoard` usa o UUID do
mapa ativo para ler a exploração. Uma falha só nessa consulta mantém o mapa
instalado e marca a memória como parcial. O próximo registro consulta apenas
a exploração, sem reter `transitionMu` ou `r.mu`. Depois da consulta, retoma
`transitionMu` para leitura e toma `mapPublishMu` para escrita. Sob `r.mu`,
confere o fim da partida, a sessão, o mapa e a revisão antes de acrescentar
as paredes recuperadas às descobertas de cada jogador. As peças e os
polígonos de visão do turno permanecem como estão. A sala solta `r.mu` e
mantém [a trava de publicação](../../websocket.md#máquina-de-estados) até
enfileirar os mapas dos jogadores afetados que já estavam conectados.

`boardSnapshotLocked` marca cada cópia parcial com `PlayerMemory.Partial`.
A marca acompanha a gravação avulsa, o fechamento do turno e a troca de
mapa, mesmo se a recuperação terminar depois da cópia. Em `player_memories`,
o `ON CONFLICT` acrescenta os pares distintos de tipo e ID à linha da
mesma partida, mapa e jogador. Uma memória completa substitui a lista.
Uma troca instala a memória do destino e encerra a pendência da origem.

Erros de persistência durante o jogo são **logados e ignorados** — a partida em memória é a
autoridade em runtime. É uma escolha consciente (não travar a mesa por causa do banco), mas
significa que divergência memória↔banco passa silenciosa.
