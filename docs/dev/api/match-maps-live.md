# Troca de mapa durante a partida

No WebSocket autenticado da mesa, apenas o mestre da partida iniciada e ainda em andamento envia `change_map`. Exemplo de troca simples na primeira revisão.

```json
{"type":"change_map","payload":{"mapUuid":"ab166fef-d06b-4075-a0ac-8a19ca541be8","expectedRevision":0}}
```

Em Livre, o mesmo comando admite os campos opcionais de `change_scene` no próprio payload. Só envie as descrições ao escolher categoria. Só envie `storyAt` se houver avanço explícito. A confirmação de salto longo segue [o relógio](match-clock.md).

```json
{"type":"change_map","payload":{"mapUuid":"ab166fef-d06b-4075-a0ac-8a19ca541be8","expectedRevision":2,"category":"battle","briefInitialDescription":"A ponte","briefFinalDescription":"Travessia","storyAt":"2000-01-02T14:00:00","confirmLongSkip":true}}
```

O servidor revalida a campanha, a revisão, o turno fechado, o regime e o horário. Disputado permite somente a troca simples. A fila pode ter ações. Não repetir automaticamente. Falhas chegam em `error` com `sentType: "change_map"`, `code` e `message` para exibição. Códigos incluem `forbidden`, `invalid_payload`, `match_not_started`, `match_already_ended`, `stale_map`, `invalid_map`, `game_error` e os do relógio.

O sucesso e a reconexão usam `map_full_state`. O payload contém `mapUuid` (ausente sem mapa), `mapRevision` numérica (começa em zero, cresce a cada troca), e, apenas para o mestre, `visitedMapUuids` (UUIDs dos retratos, incluindo o atual quando existe). Uma sala sem mapa começa na revisão zero. Substitua todo o tabuleiro, inclusive listas vazias, névoa e fundo nulo. Descarte revisões anteriores. Os comandos espaciais da mesa levam `mapRevision` no envelope, obrigatório depois da primeira troca. O vínculo REST de abertura não acompanha a mudança.

A primeira entrada por troca usa grade, fundo e paredes do cadastro sem peças. A revisita restaura o retrato e a exploração individual. O relógio para na confirmação. A troca simples conserva cena, round e recursos. O histórico recebe `mapEntered` na chegada.

## Persistência

`matches.active_map_uuid` é o mapa vigente. A troca aumenta `map_revision` com verificação da origem e da revisão esperada. Em `match_boards` a chave é o par partida e mapa. `player_memories` separa também por jogador. A migração 20261221174500 remove retratos e memórias legados sem anexo correspondente e recusa a reversão depois de uma troca. Faça backup antes de migrar.

Na sala, `transitionMu` deixa comandos comuns compartilharem a leitura e reserva a escrita para a troca. A ordem interna é `clockPersistMu`, `persistMu`, `mu`. A sala prepara a pausa, o par cena e round e os eventos. A transação guarda ambos os retratos, a exploração de saída, o ponteiro ativo, o relógio, os fins de round pendentes, a cena e os eventos. A exploração do destino já gravada permanece lá. Só depois do commit a sala troca o estado em memória e recalcula a visão. Um reinício ainda perde a fila e o turno aberto. O fechamento do turno continua sendo o ponto de gravação das alterações durante o turno.
