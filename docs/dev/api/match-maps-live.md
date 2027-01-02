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

Antes de guardar o mapa de saída, a sala tenta gravar permissões de Furtividade
e mudanças de Escondido que ficaram pendentes. Se a falha persistir, responde
`game_error` antes de cobrar o relógio e conserva o mapa e a revisão atuais.

O sucesso e a reconexão usam `map_full_state`. O payload contém `mapUuid` (ausente sem mapa), `mapRevision` numérica (começa em zero, cresce a cada troca), e, apenas para o mestre, `visitedMapUuids` (UUIDs dos retratos, incluindo o atual quando existe). Uma sala sem mapa começa na revisão zero. Substitua todo o tabuleiro, inclusive listas vazias, névoa e fundo nulo. Descarte revisões anteriores. Os comandos espaciais da mesa levam `mapRevision` no envelope, obrigatório depois da primeira troca. O vínculo REST de abertura não acompanha a mudança.

Uma falha na leitura da exploração ao reabrir a sala preserva o mapa, a
revisão e os IDs visitados. Mesmo após voltar ao mapa inicial, um comando
espacial sem revisão ou com revisão antiga recebe `stale_map`. Se o mestre
trocar de mapa antes de recuperar a exploração, a troca acrescenta as
descobertas ao retrato de saída e consulta a memória própria do destino.

A primeira entrada por troca usa grade, fundo e paredes do cadastro sem peças. A revisita restaura o retrato e a exploração individual. O relógio para na confirmação. A troca simples conserva cena, round e recursos. O histórico recebe `mapEntered` na chegada.

## Persistência

`matches.active_map_uuid` é o mapa vigente. A troca aumenta `map_revision` com verificação da origem e da revisão esperada. Em `match_boards` a chave é o par partida e mapa. `player_memories` separa também por jogador. A migração 20261221174500 remove retratos e memórias legados sem anexo correspondente e recusa a reversão depois de uma troca. Faça backup antes de migrar.

Na sala, `transitionMu` deixa comandos comuns compartilharem a leitura. A troca de mapa,
o [início e sua retomada](game-lobby.md#start_match) tomam a trava para escrita.
Depois de consultar a exploração, o registro retoma a leitura de `transitionMu`.
Se houve uma troca, a sala descarta o resultado da revisão anterior.
A [publicação das paredes recuperadas](../websocket.md#máquina-de-estados)
usa `mapPublishMu` sem aguardar a gravação de um movimento.

Na troca, a ordem interna é `clockPersistMu`, `persistMu`, `mu`. A sala prepara a pausa, o par cena e round e os eventos. A transação guarda ambos os retratos, a exploração de saída, o ponteiro ativo, o relógio, os fins de round pendentes, a cena e os eventos. A exploração do destino já gravada permanece lá. Só depois do commit a sala troca o estado em memória e recalcula a visão. Um reinício ainda perde a fila e o turno aberto. O fechamento do turno continua sendo o ponto de gravação das alterações durante o turno.

Cada mapa conserva as [portas secretas descobertas](match-maps.md#o-tabuleiro-da-partida)
por jogador. Se o destino reutilizar o id de uma parede, nem a descoberta
nem a confirmação de abertura de uma ação do NPC se transferem para ele.

## Mudanças da fase 3, PR 2

Resumo para o front (2026-12-22): a troca de mapa que **move o relógio** cobra os status do trecho, como o
[`change_scene`](match-clock.md#mudanças-da-fase-3-pr-2) e o `adjust_clock`/`set_clock` (regra do dono:
todo salto do relógio da história cobra os status). O trecho vai da marca "cobrado até" à hora em que a
troca deixa o relógio: com cena nova, o segundo do round contado e o `storyAt`; sem cena, o `storyAt`.
É **uma** cobrança `clock` (`statusTick` no histórico), no round ativo antes da troca (o que fecha, com
cena nova).

**Campos novos do payload** (os mesmos do `change_scene`, opcionais):

| Campo | Tipo | Notas |
|---|---|---|
| `confirmPreview` | uuid | confirma a [prévia](match-clock.md#avançar-a-prévia-clock_jump_preview): o `previewId` do último `clock_jump_preview`. Mande **o mesmo comando** (mesmo `mapUuid`, `expectedRevision`, `category`, `storyAt`, `confirmLongSkip`) com ele |
| `refundHp` | bool | aceito e **ignorado**: a troca de mapa nunca recua o relógio (o mínimo é o agora; um `storyAt` atrás dele é `clock_below_limit`), então nunca há a [pergunta do recuo](match-clock.md#recuar-a-pergunta-clock_rewind_question) |

**Ao prever perda de Vida ou morte por frio**, o servidor manda `clock_jump_preview` só ao mestre.
A troca aguarda confirmação, mesmo com `hpLost: 0` se `dies` for `true`. Com o tempo real ligado, ele pausa com `awaitingMaster`
(`clock_changed` à mesa), como no `adjust_clock`. O mestre reenvia o mesmo `change_map` com
`confirmPreview`; a troca acontece e aplica **a mesma** simulação.

**Sem perda de Vida nem morte por frio**, a troca acontece direto, com a cobrança.

**Ordem das mensagens no sucesso:** `map_full_state` → a cobrança (`character_hp_changed` →
`action_cancelled` → `status_effects_updated` → `automatic_tests`, como em
[`match-status-effects.md`](match-status-effects.md#mudanças-da-fase-3-pr-2)) → `scene_changed` (com cena
nova) → `clock_changed` (pausa, depois o salto).

A troca preserva a [configuração das barras](match-status-effects.md#set_vital_viewers).
Quem volta a enxergar uma ficha compartilhada recebe os valores atuais em
`character_vitals_updated`.

**Erros novos** (`error` com `sentType: "change_map"`):

| `code` | `message` | Quando |
|---|---|---|
| `clock_preview_stale` | `A situação mudou desde a prévia. Peça o salto de novo.` | `confirmPreview` de uma prévia que ficou velha (mudou efeito, Vida, relógio, ou houve outra troca de mapa), de outro destino (outro `mapUuid`, outro horário) ou de outro comando (`adjust_clock`, `set_clock`, `change_scene`) |
| `invalid_payload` | `Essa prévia não existe mais. Peça o salto de novo.` | `confirmPreview` que não é a prévia de agora (nunca existiu, foi trocada ou já foi usada) |

Uma troca de mapa também deixa velha a prévia de **outro** comando pendente: um `adjust_clock` com
`confirmPreview` de uma prévia anterior à troca recebe `clock_preview_stale`.

**Persistência.** A cobrança (efeitos e eventos com `tickId`, fichas, livro, testes automáticos,
canceladas — e o que uma gravação anterior deixou pendente) vai **na transação da troca**
(`MapChangeData.Charge`, antes do relógio, que leva a marca). Se a gravação falhar, o mestre recebe
`game_error` e a troca não acontece, mas a cobrança já foi aplicada: a mesa a recebe e ela fica pendente
para a próxima gravação, como a de um comando de relógio cujo Save falha.
