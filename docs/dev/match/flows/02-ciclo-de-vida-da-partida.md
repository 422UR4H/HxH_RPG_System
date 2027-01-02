# 02 — Ciclo de vida da partida

## Estados

```mermaid
stateDiagram-v2
    [*] --> Criada: POST /matches (CreateMatchUC)
    Criada --> Lobby: mestre abre o lobby (WS connect)
    Lobby --> Iniciando: início confirmado ou resposta perdida
    Iniciando --> Lobby: gravação desfeita
    Iniciando --> Iniciando: nova tentativa do mestre
    Iniciando --> EmAndamento: mapa e sessão prontos
    Lobby --> Cancelada: MsgTypeCancelLobby
    EmAndamento --> EmAndamento: cenas / rounds / turnos
    EmAndamento --> [*]: end_match confirmado
```

No lobby, a sala aceita `piece_moved` e `piece_removed`. Ao perder a resposta
do banco, a sala [confere se o início foi gravado](04-estado-e-persistencia.md).
Até obter o resultado e, se a partida começou, recuperar a sessão com os
filtros de visão e as permissões, a sala suspende o envio do tabuleiro. O estado
**Iniciando** é interno. O [contrato do lobby](../../api/game-lobby.md#start_match)
descreve o que cada conexão recebe.

## `start_match`: a fábrica da sessão

```mermaid
sequenceDiagram
    autonumber
    participant M as Cliente (mestre)
    participant R as Room
    participant SUC as StartMatchUC
    participant IUC as InitMatchSessionUC
    participant Repo as IRepository / IRoundRepository / ICharSheetLoader
    participant DB as Postgres
    participant S as MatchSession

    M->>R: start_match
    opt ainda no lobby
        R->>SUC: Start(ctx, matchUUID, userUUID)
        SUC->>Repo: StartMatch
        Repo->>DB: grava início, inscrições e participantes
    end
    opt resultado da gravação pendente
        R->>DB: espera a transação e confere game_start_at
    end
    Note over R: Só prossegue com início confirmado
    R->>DB: recarrega o mapa ativo e salva o tabuleiro, se houver
    R->>IUC: Init(ctx, matchUUID)
    IUC->>Repo: ListParticipantsByMatchUUID
    loop cada participante, inclusive NPC
        IUC->>Repo: GetCharacterSheetByUUID(sheet.UUID)
    end
    IUC->>Repo: relógio, efeitos de status e permissões das barras
    IUC->>Repo: FindActiveSession(matchUUID)
    alt existe cena/round aberto no DB (retomada)
        Repo-->>IUC: *ActiveSessionData
        IUC->>S: NewMatchSessionWithState(...ReconstructScene, ReconstructRound)
        Note over S: scenePersisted = roundPersisted = true
    else partida nova
        IUC->>S: NewMatchSession(...)
        Note over S: cena Roleplay vazia + round Free<br/>scenePersisted = roundPersisted = false
    end
    IUC-->>R: *MatchSession
    opt há mapa ativo
        R->>DB: lê a exploração dos jogadores neste mapa
    end
    R->>S: SyncMapState(walls, grid)
    R->>S: SetPieceSource(r)
    R->>S: SetMapUUID(mapUUID)
    R->>S: SyncPlayerMemories(mems, fog.FogModeExplored)
    R->>S: RecomputeVisibility por jogador
    R->>Repo: EnsureSceneAndRound se o par for novo
    R-->>M: match_started, map_full_state e bars_updated por destinatário
```

Se o servidor não conseguir ler o mapa, criar a sessão ou recuperar a exploração,
o mestre pode repetir o comando ou reconectar. A sala evita uma segunda transação de início.
A [trava da transição](../../websocket.md#máquina-de-estados) também impede que
uma reconexão consulte o par ativo vazio enquanto o primeiro início ainda o
está criando. Se a sala já fechou, a próxima recupera a partida do banco.

- **`charSheets` (e `statuses`) é chaveado por `sheetUUID`, não por `playerUUID`.** As
  **peças do tabuleiro carregam o `sheetUUID`** como `CharacterID`, e é por esse eixo que a
  ficha e o estado de combate vivo são buscados. `participants` continua chaveado por
  `playerUUID` (autorização é por jogador); o mapa auxiliar `charToPlayer[sheetUUID] =
  playerUUID` é a ponte entre os dois eixos toda vez que o fluxo cruza tabuleiro ↔ jogador.
- **A sessão nasce com uma cena e um round já abertos.** Não existe estado "sem cena".
  Cena inicial: `enum.Roleplay` com descrição vazia; round inicial: `enum.Free`.

## Cena → Round → Turno: a hierarquia viva

```mermaid
flowchart TB
    S["Scene<br/>category · briefInitialDescription<br/>turns[] · createdAt · finishedAt"]
    R["Round<br/>mode (Free|Race)<br/>turns[] · events[] · createdAt · finishedAt"]
    T["Turn<br/>action (1, imutável)<br/>reactions[] · masterActions[]<br/>finishedAt"]
    A["Action (a do ator)"]
    RE["Action (reações)"]
    MA["MasterAction (intervenções do mestre)"]

    S --> R
    R --> T
    T --> A
    T --> RE
    T --> MA
```

A sessão mantém **exatamente um** `activeScene` e **exatamente um** `activeRound`.
O "turno atual" é sempre `activeRound.CurrentTurn()` — o último da fatia. Não há índice
nem ponteiro separado: `HasOpenTurn()` é `CurrentTurn() != nil && finishedAt == nil`.

## `change_scene`

```mermaid
sequenceDiagram
    participant M as Mestre
    participant R as Room
    participant UC as ChangeSceneUC
    participant S as MatchSession
    participant DB as Postgres

    M->>R: change_scene {category, briefInitialDescription}
    R->>UC: Execute(ctx, session, masterUUID, callerUUID, cat, desc)
    UC->>UC: callerUUID == masterUUID? senão ErrNotMatchMaster
    UC->>S: ChangeScene(cat, desc)
    alt activeRound.HasOpenTurn()
        S-->>UC: ErrRoundHasOpenTurn
    else
        S->>S: fecha activeRound e activeScene (now)
        S->>S: activeScene = NewScene(cat, desc)<br/>activeRound = NewRound(enum.Free)
        S->>S: scenePersisted = roundPersisted = false
        S-->>UC: (oldScene, oldRound)
    end
    R->>DB: CloseSceneAndRound(oldScene.ID, oldRound.ID, now) — só se já estavam persistidos
    R-->>M: scene_changed (broadcast)
```

Note que a cena nova **sempre volta para `Free`**, mesmo que a anterior estivesse em `Race`.

## `close_round`

`CloseRoundUC` fecha o round atual e **abre um novo já preservando o `mode`**
(`round.NewRound(mode)`), marcando `roundPersisted = false`. Não grava nada (2026-10-02): o
`Room` grava o fim do round e a linha do seguinte **juntos** — na transação do turno que o mesmo
`open_next_action` fechou (`TurnCloseData.NextRound`), ou, se nenhum fechou, numa transação só
deles (`IRoundRepository.PersistRoundClose`). Erro de persistência é logado dizendo o que se
perdeu e engolido — a partida em memória segue em frente.
