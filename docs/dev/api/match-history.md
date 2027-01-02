# Match History API

## GET /matches/{uuid}/history — Histórico de ações da partida

**Auth:** JWT obrigatório

### Visibilidade

Mesma regra de acesso de `GET /matches/{uuid}/participants` (quem pode abrir; o conteúdo da lista de participantes para o jogador, sem NPC, é outro assunto):

- **Mestre da partida:** sempre vê.
- **Partida pública:** qualquer usuário autenticado vê.
- **Partida privada:** apenas participantes (jogadores com personagem na campanha) veem;
  demais recebem 403.

Dentro da resposta, porém, **cada campo tem sua própria visibilidade** — ver a seção
"A resposta já vem projetada" abaixo. Isso é ortogonal à autorização do endpoint: passar
na autorização só dá acesso ao histórico *como este usuário pode vê-lo*, nunca ao histórico
bruto.

### Response 200

Estrutura aninhada Scene → Round → Turn → Action, o mesmo formato que o domínio já
organiza internamente (`docs/dev/match/combat-engine.md`), sem achatamento: o front
renderiza os cards de ação dentro do escopo de cada cena. Cada round carrega também
`events` — o que aconteceu nele que **não é turno** — e cada turno, `masterActions`. Ver
"O que não é turno" abaixo.

```json
{
  "scenes": [
    {
      "uuid": "a0a0...",
      "category": "roleplay",
      "briefDesc": "Taverna",
      "createdAt": "2026-08-20T13:40:00Z",
      "finishedAt": "2026-08-20T13:59:00Z",
      "rounds": [
        {
          "uuid": "0f0f...",
          "mode": "Free",
          "createdAt": "2026-08-20T13:40:00Z",
          "finishedAt": "2026-08-20T13:59:00Z",
          "turns": [],
          "events": []
        }
      ]
    },
    {
      "uuid": "b3f1...",
      "category": "battle",
      "briefDesc": "Emboscada na floresta",
      "createdAt": "2026-08-20T14:00:00Z",
      "finishedAt": "2026-08-20T14:40:00Z",
      "rounds": [
        {
          "uuid": "1a2b...",
          "mode": "Race",
          "createdAt": "2026-08-20T14:00:05Z",
          "finishedAt": "2026-08-20T14:12:00Z",
          "events": [
            {
              "uuid": "e1e1...",
              "kind": "roundModeChanged",
              "createdAt": "2026-08-20T14:00:20Z",
              "payload": { "from": "Free", "to": "Race" }
            },
            {
              "uuid": "ma02...",
              "kind": "masterAction",
              "createdAt": "2026-08-20T14:02:10Z",
              "masterAction": {
                "uuid": "ma02...",
                "kind": "movePiece",
                "happenedAt": "2026-08-20T14:02:10Z",
                "content": { "characterId": "char-gon...", "pieceId": "piece-gon", "from": [4, 4, 0], "to": [6, 4, 0] }
              }
            }
          ],
          "turns": [
            {
              "uuid": "9c9c...",
              "createdAt": "2026-08-20T14:01:00Z",
              "finishedAt": "2026-08-20T14:01:30Z",
              "statusEffects": [],
              "masterActions": [
                {
                  "uuid": "ma01...",
                  "kind": "wallInteract",
                  "turnId": "9c9c...",
                  "happenedAt": "2026-08-20T14:01:10Z",
                  "content": { "wallIds": ["wall-3"], "interact": "open" }
                }
              ],
              "action": {
                "uuid": "aa11...",
                "actorId": "char-gon...",
                "targetId": ["char-hisoka..."],
                "reactionKind": "",
                "skills": [
                  { "skillName": "Legerity", "rollCheck": { "skillName": "Legerity", "skillValue": 14, "attempts": { "primary": [6, 8] }, "result": 14 } }
                ],
                "speed": { "bar": 1, "rollCheck": { "skillName": "Legerity", "skillValue": 14, "attempts": { "primary": [6, 8] }, "result": 14 } },
                "move": {
                  "category": "Dash",
                  "from": [1, 1, 0],
                  "position": [4, 4, 0],
                  "speed": { "skillName": "Legerity", "skillValue": 4, "attempts": { "primary": [2, 5] }, "result": 13 },
                  "charge": { "skillName": "Legerity", "skillValue": 4, "attempts": { "primary": [1] }, "result": 6 },
                  "finalSpeed": 9
                },
                "attack": {
                  "weapon": "Fist",
                  "hit": { "skillName": "Legerity", "skillValue": 14, "attempts": { "primary": [6, 8] }, "result": 20 },
                  "damage": { "skillName": "Force", "skillValue": 10, "attempts": { "primary": [4] }, "result": 10 },
                  "relativeVelocity": 0
                }
              },
              "reactions": [
                {
                  "uuid": "bb22...",
                  "openedAt": "2026-08-20T14:01:12.250000Z",
                  "actorId": "char-hisoka...",
                  "reactToId": "aa11...",
                  "reactionKind": "dodge",
                  "systemBias": -1,
                  "skills": [
                    { "skillName": "Legerity", "rollCheck": { "skillName": "Legerity", "skillValue": 12, "attempts": { "primary": [5, 5] }, "result": 12 } }
                  ],
                  "speed": { "bar": 1, "rollCheck": { "skillName": "Legerity", "skillValue": 12, "attempts": { "primary": [5, 5] }, "result": 12 } },
                  "dodge": {
                    "rollCheck": { "skillName": "Legerity", "skillValue": 12, "attempts": { "primary": [5, 5] }, "result": 12 }
                  }
                }
              ],
              "resolution": {
                "isSettled": true,
                "damageSkill": "Force",
                "action": { "skillName": "Legerity", "skillValue": 14, "diceRolled": [6, 8], "total": 20, "isCritical": false, "isCriticalFailure": false },
                "targets": [
                  {
                    "targetId": "char-hisoka...",
                    "avoided": false,
                    "defended": false,
                    "dodgeTotal": 12,
                    "defenseTotal": 0,
                    "rawDamage": 10,
                    "defenseApplied": 0,
                    "projectedDamage": 10,
                    "reaction": {
                      "kind": "dodge",
                      "total": 12,
                      "reactionId": "bb22...",
                      "stopsAttack": false
                    }
                  }
                ],
                "errors": [
                  {
                    "subject": "char-desconhecido...",
                    "kind": "unknown_target",
                    "detail": "action target is neither a character nor a wall segment"
                  }
                ]
              }
            }
          ]
        }
      ]
    }
  ]
}
```

O exemplo mostra uma cena **sem turno** (a primeira: começou e terminou sem que um turno
fechasse nela — aparece mesmo assim, com `turns: []`), e uma master action de cada lugar:
a de parede dentro do turno em que foi aplicada, a de peça fora de turno, em `events`.

Notas sobre `scenes[]` e `rounds[]`:

- `category` é `battle` ou `roleplay`; `mode` é `Free` ou `Race` — valores de enum do
  domínio, como estão.
- **Cena e round aparecem desde que nascem**, não só quando o primeiro turno fecha neles
  (B15): são gravados no `start_match` (ou na reidratação depois de um reinício), no
  `change_scene` e quando um round acaba — nenhuma ação na fila consegue mais pagar o preço — e
  outro nasce (o fim de um e o nascimento do outro vão juntos, na mesma transação). Uma cena em
  que se só conversou, um round que fechou sem turno — aparecem, com `turns: []`.
  A sala grava a cena e o primeiro round na mesma transação. Uma interrupção
  entre as duas escritas não deixa uma cena incompleta no histórico.
- `mode` do round é o **último** regime em que ele esteve. Por onde ele passou, e quando, está
  nos `events` (`roundModeChanged`).
- `finishedAt` ausente = round/cena ainda aberto.
- **Todo instante deste endpoint é RFC3339Nano do instante real** — o instante pode ter casas
  decimais (microssegundos), e um instante sem fração sai sem elas (`createdAt`/`finishedAt` de
  `scenes[]`/`rounds[]`/`turns[]`, `openedAt` de reação, `happenedAt` de master action e de
  evento de status, `createdAt` de evento). Compare instantes como tempo, nunca como string. O
  sufixo `Z` nos exemplos acima é literal (UTC), não um rótulo colado em cima da hora local de
  quem fechou o turno. Até 2026-10-02, `scenes`/`rounds`/`turns` eram `TIMESTAMP` sem fuso no
  banco: o Go escrevia a hora local do processo, e o driver lia de volta rotulando UTC — um
  turno fechado às 11:57 em -03:00 saía como `"...11:57:33Z"`, três horas antes do instante
  real, dessincronizado de `masterActions[].happenedAt`/`events[].createdAt` (já
  `TIMESTAMPTZ`) na MESMA resposta. Migração `20261002000000` corrigiu as três tabelas para
  `TIMESTAMPTZ`; nenhuma mudança foi necessária do lado do Go (que já escrevia `time.Time`
  com fuso — `time.Now()` — ver `gateway-conventions.instructions.md`).

Notas sobre os campos de `action`/`reactions`:

- `skills`, `move`, `attack`, `defense`, `dodge`, `repel`, `interact` só aparecem quando a
  action de fato os carrega — ausentes (não `null`), do contrário.
- `move.from` é a origem efetiva do trecho no tabuleiro vigente na execução — nunca o
  que o cliente declarou em `move.from` do payload de `enqueue_action`, que o servidor sempre
  descarta (B6, spec §4.3 "B5, B6 e B10"). Ausente quando o ator não tinha peça no tabuleiro.
  Convenção de coordenada, igual em `move.position`: `[a, b, z]`, `(a, b) = (col, row)` numa
  grade quadrada ou `(q, r)` axial numa hexagonal; `z` não é lido pelo servidor. Uma reação
  (em `reactions[]`) nunca tem `move.from` — o campo não é derivado para o lado da reação.
- `move.stackedOn` (uuid, opcional, 2026-11-06) — a action em que este movimento estava
  [empilhado](match-combat-ws.md#movimentos-empilhados) quando foi enfileirado; ausente quando não
  estava. **Só para o mestre e o dono do ator** (`service.ProjectAction` corta para os outros).
- `consumedActionIds` — só numa reação cobrada que consumiu algo (uma action pendente por barra
  que o tipo cobra). **Só para o mestre e o dono do reator**; o resto recebe a reação sem a
  chave. O front reconcilia as actions declaradas por ele: uma action nomeada ali foi
  **consumida**, não perdida.
- `move.from` e `move.position` da **action do turno** chegam a cada leitor **como ele os viu
  ao vivo** (decisão do dono do produto, 2026-10-01) — ver "O movimento como foi visto ao
  vivo" abaixo. `move.category` chega sempre. Na finta, as coordenadas
  representam o movimento anunciado, com a origem e o corte de visão da
  abertura. A peça não percorreu esse trecho.
- `trigger` é omitido por completo quando o viewer não é dono nem mestre; quando presente, é
  um objeto vazio (o domínio ainda não tem campos em `action.Trigger`).
- `stealth: true` registra a intenção de usar Furtividade, inclusive junto de
  um movimento. Só o mestre e o dono do ator recebem o campo. Revelar o
  Escondido de quem agiu não mostra a tentativa a terceiros.
- `search` registra o sentido usado para procurar (`Vision`, `Hearing`, `Smell`
  ou `Tact` para Tato preempção). Quem vê a ação vê o sentido, mesmo quando
  ninguém podia ser encontrado. O campo não indica alvo, quantidade de
  candidatos, CD nem resultado. Sem a respectiva intenção, os campos
  `stealth` e `search` são omitidos, inclusive nas ações antigas.
  Em `actionCancelled`, o mestre e o dono recebem a declaração cancelada.
- `feint` é o teste de Finta. Cada turno deste histórico já fechou.
  Quem vê a ação descobre a imitação, mesmo se caiu no blefe. Nos turnos
  novos, `resolution.feintActionId` identifica a ação imitada. Nos registros
  anteriores, a marca na ação continua válida. O acerto do
  ataque imitado serviu para a reação. Ele não feriu ninguém. As reações e
  o eventual contra-ataque são reais e têm seus próprios resultados.
  A ação seguinte, se houver, ocupa outro turno. Leia o resultado gravado.
  Não recalcule a margem pela ficha atual nem reaplique o atraso.
- `reactToId` só aparece em uma reaction (uma action raiz não reage a nada).
- `systemBias` é o viés que o **próprio motor** impôs: `0` numa ação comum, `-1` numa reação
  que deslocou uma ação enfileirada (trocar o que você ia fazer custa Desvantagem). Vai para
  **todo** viewer, pela mesma razão que `attempts` vai (item abaixo): o viés é **público por
  omissão**. Se todos os dados (conjunto e extras) e o `result` já viajam, QUAIS dados o motor leu
  já é dedutível — esconder o campo só obrigaria o cliente à álgebra que este repo evita de
  propósito (ver `CharacterResult.ReactionTotal`). Omitido quando é `0`, que é a esmagadora
  maioria das actions.
- `RollCheck.Context` (que carrega `RollCondition`, a vantagem/desvantagem que o **mestre**
  aplicou via `edit_action`) **continua interno** e não aparece em superfície nenhuma — nem
  aqui, nem no WebSocket. Não é o mesmo caso de `systemBias`: a intervenção do mestre já tem
  superfície própria, em `overridden_action_values`, que registra o valor ANTERIOR junto com
  quem trocou e quando. O que o cliente vê aqui são os números já resolvidos
  (`actionwire.RollCheck.result`, os totais em `resolution`).
- `systemBias` **agora tem equivalente no WebSocket** (desde B2, design spec §4.2) —
  `turn_opened.action.systemBias` e `match_full_state.openTurn.action.systemBias` carregam o
  mesmo valor. Antes de B2 isso era verdade por falta de superfície: `ActionPayload` só existe
  no sentido cliente→servidor, e `action_queued` (B1) — a primeira superfície a carregar a
  ação inteira — é master-only, então nunca precisou do argumento "já é dedutível" (o mestre
  já era dono de tudo). B2 é a primeira vez que esse argumento passa a valer para quem NÃO é
  mestre: `actionwire.Action.SystemBias` **não é cortado por nível** (ver
  `internal/app/wire/actionwire`), então sobrevive ao corte de `Opened` igual sobrevive ao
  `Full` do mestre — e o motivo é o mesmo de sempre, público por omissão. `master_action_enqueued`
  continua sem `ActionPayload` nem `systemBias` — o viés só existe em ações e reações de
  jogador (`buildAction`), nunca em `buildMasterAction`. Ver
  [`match-combat-ws.md`](match-combat-ws.md).
- `actionwire.RollCheck.attempts` (`primary` e, quando existirem, `extra` — os dados extras de
  vantagem/desvantagem, um por nível; **substitui o antigo `secondary`**, e uma linha gravada com
  `secondary` lê sem extras) normalmente inclui as tentativas completas. Na
  velocidade de um repelir ou contra-ataque, só mestre e dono recebem o detalhe.
  Para terceiros, o servidor informa `Legerity` e o total. O golpe pode ter
  consumido uma finta ainda secreta na fila. No WebSocket,
  `resolution_updated` informa em `diceRolled` só os dados mantidos.
  Regra dos dados em [`match-combat-ws.md`](match-combat-ws.md#o-teste-de-dados-vantagem-desvantagem-e-crítico).
- `actionwire.RollCheck.result` agora também existe em `skills[].rollCheck` (o total derivado com
  condição e status), com o mesmo corte de números dos demais testes.

Notas sobre `resolution`:

- **`criticalDamage` e `dies` por alvo** vêm em `targets[]` e em `counterattacks[].result` desde a
  finta. `criticalDamage` vai a quem vê o alvo; `dies`, só ao mestre. O `autoFailed` do teste de
  acerto continua só no `resolution_updated` do WebSocket (fica gravado, mas o `GET` não o expõe). `isCritical`/`isCriticalFailure`/`total` do acerto e o `projectedDamage` (dano final, já
  dobrado num crítico) seguem valendo. Quem precisar de "morreu" no histórico lê o evento de status
  `dead` ([`statusEffects`](#efeitos-de-status-no-histórico--kind-statuseffect-e-turnsstatuseffects)).
- `damageSkill` é a perícia que mediu o dano: `Force` no golpe comum e `Grab` no agarrão. Pública, como `rawDamage`. **Ausente** em turno sem ataque e em turnos gravados
  antes da Fase 8. Turnos antigos, de quando o mestre podia trocar a perícia, podem dizer `Grab`
  ou `"None"` (só a arma): o histórico devolve o que foi gravado. Antes de 2026-11-27 a perícia de Força se chamava `Push` (e `Carry` a de carga); a migração `20261127000000_rename_strength_skills` renomeou os valores gravados, então um turno antigo que dizia `Push` hoje diz `Force`.
- `walls[]` — `{ wallId, kind, effectiveDamage, failure? }`: o que o turno fez a cada parede que
  mirou (`kind` `attack`: o dano depois da resistência; `interact`: `failure` quando nada mudou —
  `locked`, `noRoll`, `notApplicable`). Sem `hp`: a vida da parede mora nas tabelas do mapa, não no
  turno. **Ausente** sem parede e em turnos gravados antes deste campo.
  Quem desconhecia uma porta secreta recebe o resultado de uma parede comum,
  com o mesmo id e dano. Para esse leitor, abrir, fechar ou alternar produz
  `notApplicable`, inclusive se a porta estava trancada. Examinar e arrombar
  mantêm `noRoll`. O mestre e os leitores da porta recebem o resultado real.
  Cada interação considera quem conhecia a porta ou a viu abrir naquele
  instante, mesmo que o alvo seguinte mude a visão no mesmo turno.
  O golpe considera quem a conhecia no fechamento. Descobrir ou revelar depois
  não reescreve esses resultados. Para uma porta ainda secreta em registros
  antigos sem leitores, todos os jogadores recebem o resultado de parede.
- `action.margin` é **omitido** para o leitor que não percebe algum alvo Escondido do ataque (`total - margin` entregaria a esquiva dele, e a presença da margem diz que havia um só alvo); o mestre e quem percebe o alvo a mantêm. Igual ao `resolution_updated`.
- `hiddenTargetsHit` é a contagem anônima de golpes que acertaram um alvo Escondido que este
  leitor não percebe (ver "Ações de quem estava Escondido"). Ausente quando nenhum.
- `conditions` **não existe no histórico.** As condições do mestre em vigor só viajam no
  `resolution_updated` do turno aberto (e no `match_full_state`), para o mestre; gravadas,
  elas ficam dentro da própria ação (tabela `actions`), não numa segunda cópia em
  `turns.resolution`.

Notas sobre `resolution.targets[]`:

- `hitTotal` é o acerto efetivo contra o alvo quando a diferença de Finta
  alterou só o confronto dele. O acerto comum continua em `resolution.action.total`.
  A CD oculta pode impedir a leitura do número. Registros anteriores sem o campo
  continuam válidos.

- `avoided` vale `true` também quando um aparo anterior na corrente já tinha parado o golpe; `attackStopped`
  (`true`, ausente quando `false`) diz que foi isso. Mesma semântica do `resolution_updated`. Registros
  antigos, de antes do campo, leem ausente. Se o atacante estava Escondido para o leitor, o turno
  inteiro continua ausente até que a revelação cubra a abertura. Revelar só quem repeliu mantém
  esse corte. Com o atacante visível, o resultado do alvo seguinte que o leitor percebe inclui
  `attackStopped`, mesmo que quem repeliu continue oculto. Se o atacante também era alvo e reagiu
  Escondido, essa reação sai e o leitor conserva o que viu do ataque. O resultado de quem
  repeliu volta quando o leitor pode identificá-lo como alvo e como reator.
- `payouts` é o que a reação **daquele alvo rendeu**: o bônus ou a penalidade do aparar, a
  reserva da esquiva ou do escape fechado. A reserva só nasce no round disputado. O histórico
  preserva o que foi gravado nos turnos anteriores à correção. Sem modificador o campo é omitido.
  Um payout é um modificador acumulado no personagem, escrito na ficha no fechamento do
  turno; `againstKind` (`anyone` · `only` · `all_but`) é o ponto dele — diz **quem** pode
  contá-lo — e `againstId` é o personagem em que os dois últimos se apoiam (zero UUID em
  `anyone`, que é o que esse caso significa). `amount` é ajuste plano; `bias` é
  vantagem/desvantagem nos dados (−1/0/+1), moeda diferente que não se soma ao total.
- `payouts` **está sujeito à projeção**, e por uma condição só: a mesma que rebaixa o rótulo.
  A reserva da esquiva fechada é a outra metade daquele segredo — o tamanho da esquiva não
  gasta diz quanta Evasão foi embutida — então sai junto com o nome. **A penalidade do aparar
  não sai:** nasce `againstKind: "anyone"`, um aparo nunca é rebaixado, e
  [`reacoes.md`](../../game/combate/reacoes.md) diz que *"vale contra todo mundo — qualquer um
  pode aproveitar"*. Quem pode aproveitar precisa conseguir ler.
- `applies`, `source`, `againstKind`, `expiresAt` e `reaction.rung` são **snake_case**: são
  valores de enum do domínio serializados como estão, não tags de struct. `expiresAt` dos payouts
  do duelo é `next_own_act`; um turno gravado antes de 2026-12-19 traz `next_turn` (a regra
  antiga), que o histórico devolve como foi gravado — ver `match-combat-ws.md`.
- `escape` é o veredito de uma **fuga** (`escape`, `escapeGuard`, `closedEscape`) — **ausente**
  em todo alvo que não fugiu. Mesma forma do `targets[].escape` do `resolution_updated` do
  WebSocket ([`match-combat-ws.md`](match-combat-ws.md#resolution_updated)):

  ```json
  "escape": { "escaped": false, "movePassed": false, "dodgePassed": true, "awaitsMaster": false, "landing": [7, 6, 0] }
  ```

  `escaped` = `movePassed` **e** `dodgePassed`, os dois contra o acerto do atacante. É o que
  diz, depois, por que uma peça andou ou não: escapou → foi ao destino da fuga; falhou com
  `landing` → foi para onde o mestre escolheu; falhou sem `landing` (`awaitsMaster: true`, que
  num turno fechado se lê "ficou") → não saiu do lugar. `landing` (`[col, row, z]`) só aparece
  numa fuga que falhou. Persistido com a resolução do turno
  (`internal/gateway/pg/round/resolution_record.go`); turnos gravados antes deste campo não o
  trazem. Para quem não é mestre nem dono do personagem que fugiu, `landing` só vem se ele
  viu a peça pousar ao vivo — ver "O movimento como foi visto ao vivo" abaixo; sem ele,
  `awaitsMaster` continua `false` (o mestre escolheu; só não se diz onde).

- `errors` só aparece quando o motor **não conseguiu** calcular parte da colisão, o que é
  raro — então a presença dela é o sinal. **Não é mensagem de erro:** o request não falhou e
  o turno não falhou; os números ao lado são reais e falta um pedaço da colisão neles.
  `kind` é o discriminador estável (`unknown_target` · `missing_sheet` · `no_attack`),
  `subject` é o UUID que o motor não resolveu, e `detail` é prosa para humano — não parseie.
  Um `missing_sheet` quer dizer que um alvo **não produziu entrada em `targets`**: é
  exatamente o silêncio que este campo existe para quebrar, e é por isso que ele está aqui e
  não só no WebSocket. O caminho ao vivo é efêmero — "o mestre recebe pelo WS" pressupõe
  mestre conectado e olhando naquele instante; o histórico existe porque isso não se pode
  pressupor. Ver `internal/gateway/pg/round/resolution_record.go`, que persiste as faltas
  pela mesma razão.

### Nome e avatar dos personagens — `characters`

Objeto de topo, **sempre presente** (`{}` quando o histórico está vazio), `id → cartão`:

```json
"characters": {
  "11111111-...": { "nickName": "Gon", "avatarUrl": "https://..." },
  "22222222-...": { "nickName": "Guarda" }
}
```

`avatarUrl` é omitido quando o personagem não tem avatar. As chaves são os ids de personagem
referenciados em campos de personagem na árvore **deste leitor** (`scenes` e `observations`), depois da projeção.
Um UUID que só aparece em texto livre ou num campo omitido não gera card.
O histórico protege `controllerId` e `holderId` inclusive em eventos manuais.
O mestre e o dono do personagem referenciado podem identificá-lo. Para os demais,
vale a percepção no instante do evento ou uma revelação que cubra o Escondido
da referência. Se o registro antigo não tem prova de percepção nem identifica
o Escondido, a referência só aparece para terceiros com a revelação do próprio evento.

Já a **CD do Preso**
segue no histórico o mesmo corte da sala: o jogador só recebe `difficulty: { value }` no modo
`explicit`, nunca os dados nem o modo ([`match-status-effects.md`](match-status-effects.md#preso-restrained)).

### O que não é turno — `rounds[].events` e `turns[].masterActions`

Três tipos de coisa acontecem dentro de um round sem serem o turno de alguém (e há mais dois que
também vão a `rounds[].events` quando não pertencem a um turno: os efeitos de status e os testes de
perícia, descritos nas suas seções):

- **`roundModeChanged`** — o mestre trocou o regime do round entre turnos. O servidor grava o
  evento em `match_events` na hora da troca ([`change_round_mode`](match-combat-ws.md#change_round_mode)).
  Repetir o regime ou receber a recusa por turno aberto não gera evento. **Público**, como o próprio regime.
- **master action** — tudo o que o mestre aplicou pelo `enqueue_master_action` e foi aceito:
  arrastar, pôr e tirar peça (`movePiece`, `placePiece`, `removePiece`), interagir com uma
  parede e revelá-la (`wallInteract`, `revealWall`), e as genéricas que só se penduram no
  turno aberto (`turnNote`). Gravadas em `master_actions`, tabela própria (spec §4.8): **sem
  turno aberto, no instante** em que são aplicadas; **com turno aberto, no fechamento desse
  turno**, na mesma transação que grava o turno e o tabuleiro (decisão do dono do produto,
  2026-10-01). O
  registro é montado no instante — quem viu o quê, o `turnId`, `happenedAt` são os daquele
  momento —; só a gravação espera o turno.
- **`actionCancelled`** — quem declarou uma ação a tirou da fila antes de ela abrir
  (`cancel_action`, `match-combat-ws.md`). Gravada em `cancelled_actions` pela mesma regra das
  master actions: sem turno aberto, no instante; com turno aberto, no fechamento dele (e um
  reinício no meio do turno a perde junto com o turno). Vai **sempre** em `rounds[].events` —
  mesmo cancelada com um turno aberto, ela nunca foi daquele turno. Só o mestre e o
  dono do ator a recebem. O fim da batalha também cancela as fintas pendentes.
  Nessa transição, o registro identifica o mestre que pediu a mudança de regime.
  Não há penalidade de troca. Ver “A ação cancelada” abaixo.

**`edit_action` não é master action** e não aparece em lugar nenhum desta resposta: a edição
do mestre continua registrada só em `overridden_action_values` (o valor que ela deslocou), e
o histórico mostra a action já editada, que **é** a action. Um turno editado tem
`masterActions: []`.

**Onde uma master action entra:**

| A master action foi aplicada… | Aparece em |
|---|---|
| com o turno aberto | `turns[].masterActions` daquele turno — **só depois que o turno fecha e é gravado**; antes disso ela não está em lugar nenhum desta resposta |
| sem turno aberto (o arrastar entre turnos é o caso comum) | `rounds[].events`, `kind: "masterAction"` |
| com um turno que **não foi gravado** (um reinício com o turno aberto o perde) | **lugar nenhum** — ela some com o turno, e o tabuleiro salvo também volta ao último fechamento |

Um GET feito com o turno aberto ainda não tem o turno na árvore (ele só é gravado ao fechar) e
também não tem as master actions feitas dentro dele: elas são gravadas **junto** com o turno, e
aparecem dentro dele na primeira leitura depois do fechamento. Ao vivo a mesa já as recebeu; o
histórico é o que ficou durável.

Tudo o que acontece dentro de um turno aberto fica durável junto com o fechamento dele, ou não
fica: um reinício no meio do turno perde o turno inteiro — o movimento da abertura e as master
actions do mestre dentro dele — e o tabuleiro salvo continua o do último fechamento, então o
histórico nunca mostra o efeito de um turno que ele não tem. **Linhas antigas:** master actions
gravadas antes dessa decisão podem ter um `turnId` cujo turno nunca foi gravado (eram gravadas
no instante, com turno aberto ou não); o histórico as mostra em `rounds[].events`, com o
`turnId`, apontando um turno que não existe na árvore.

**Eventos de relógio** (relógio da história, [`match-clock.md`](match-clock.md)) também vão em
`rounds[].events`, públicos: `clockStarted` (`payload: {"at"}`), `clockAdjusted`
(`payload: {"from","to","deltaSeconds"}` — ajustes seguidos até 10 s entre si são **uma linha só**,
atualizada no lugar: `from` do início, `to` e `deltaSeconds` acumulados, `uuid` e `createdAt` do primeiro)
e `clockRealTime` (`payload: {"from","to","elapsedSeconds","reason"}`, gravado ao pausar; `reason` ∈
`manual` · `roundMode` · `scene` · `masterLeft` · `end`). Instantes dentro do `payload` são **naïve**
(`"2006-01-02T15:04:05"`, sem fuso — nunca `new Date`). `createdAt` do evento é instante real.

Campos novos fora dos eventos: `scenes[].briefFinalDescription`, `scenes[].storyStartedAt`,
`scenes[].storyFinishedAt` (naïve), `rounds[].counted` e `rounds[].drained` (bool, sempre presentes) e
`rounds[].turns[].storyAt` (naïve, o relógio quando o turno abriu; omitido se nulo).

**Formato de `events[]`** — em ordem de tempo, os `kind` intercalados:

| Campo | |
|---|---|
| `uuid` | do evento (`roundModeChanged`), da master action (`masterAction`) ou da ação cancelada (`actionCancelled` — o id que a ação tinha na fila) |
| `kind` | `"roundModeChanged"` \| `"masterAction"` \| `"actionCancelled"` \| `"statusEffect"` \| `"skillTestBatch"` \| `"clockStarted"` \| `"clockAdjusted"` \| `"clockRealTime"` \| `"statusTick"` ([fase 3, PR 2](#mudanças-da-fase-3-pr-2)) |
| `createdAt` | quando aconteceu (em `actionCancelled`, quando foi cancelada) |
| `payload` | em `roundModeChanged`: `{ "from": "Free", "to": "Race" }`; nos três de relógio, como acima |
| `masterAction` | só em `masterAction`: o mesmo objeto de `turns[].masterActions[]` |
| `actorId` | só em `actionCancelled`: a ficha do personagem que agiria |
| `statusEffect` | só em `statusEffect`: o evento de efeito de status ([seção abaixo](#efeitos-de-status-no-histórico--kind-statuseffect-e-turnsstatuseffects)); `uuid` = o do evento |
| `action` | só em `actionCancelled`: a ação como estava na fila, no formato de `turns[].action` cortado por leitor (tabela abaixo). A entrada inteira só vai ao mestre e ao dono do personagem |
| `byStatus` | só em `actionCancelled`: `true` quando um status tirou a ação da fila (aplicado/editado pelo mestre, ou o Morto no fechamento) — ao mestre e ao dono, mesmo sem `blockedBy`. **Ausente** num `cancel_action` de quem declarou |
| `blockedBy` | só em `actionCancelled` com `byStatus`: os tipos de status (valores do fio, ex. `"stunned"`) que derrubaram a ação, **que este leitor vê** — o mestre todos, o dono os que via no instante. **Ausente** quando o dono não via nenhum |
| `denied` | só em `actionCancelled`: `true` quando o mestre negou uma ação só de teste (tirou o único teste dela da fila) — ao mestre e ao dono. Nunca vem com `byStatus`; **ausente** nos demais cancelamentos. O `action_cancelled` ao vivo leva o mesmo `denied: true` |

**Formato de uma master action** (`turns[].masterActions[]` e `events[].masterAction`):

| Campo | |
|---|---|
| `uuid` | |
| `kind` | `movePiece` · `placePiece` · `removePiece` · `wallInteract` · `revealWall` · `turnNote` |
| `turnId` | o turno aberto quando foi aplicada; **ausente** fora de turno |
| `happenedAt` | quando foi aplicada |
| `content` | o que ela fez — peça: `{ characterId, pieceId, from?, to? }` (`from` ausente num `placePiece`, `to` ausente num `removePiece`); parede: `{ wallIds, interact }` (só as paredes que de fato mudaram — um `wallInteract` traz sempre **uma** parede: um lote do mestre vira uma master action por parede, cada uma com quem viu aquela parede, para que ver uma porta comum não entregue no histórico o id de uma porta secreta não revelada do mesmo lote; um `revealWall` traz todas as reveladas, que vão a todos); `turnNote`: o payload do `enqueue_master_action` como o mestre o mandou |

`events` e `masterActions` são **sempre listas** — `[]` quando não há nada — nunca `null`.
Dentro de cada uma, a ordem do array é a ordem do tempo; dois instantes iguais (até o
microssegundo) são desempatados pela ordem do array.

**Projeção — cada leitor vê a master action como a viu ao vivo.** No instante da aplicação o
servidor já decide, jogador a jogador, o que cada um recebe (o portão de fog do
`piece_moved`, a parede que muda às vistas ou não). Essa mesma decisão é gravada com a
master action, para **todo jogador da sessão**, conectado ou não — o que conta é o fog dele
naquele instante —, e o histórico devolve a cada um exatamente aquilo:

| O jogador, ao vivo, … | No histórico ele vê |
|---|---|
| recebeu a master action (o `piece_moved`, a parede mudando, a remoção) | a master action inteira |
| recebeu só o `piece_removed` — viu a peça sair e não viu para onde | a master action **sem o destino** (`content.to` ausente) |
| não recebeu nada | **nada** — a entrada não existe para ele, nem dentro do turno nem em `events` |

O mestre vê todas, inteiras. Revelar parede vai a todos ao vivo, então vai a todos aqui.
Uma interação direta do mestre com porta secreta sem revelação pública chega
a quem já a descobriu e a quem a vê abrir. A sala grava os leitores de cada
ocorrência da parede no lote pelo critério de [`wall_state_changed`](maps.md#wall_state_changed).
`turnNote` não chega à mesa ao vivo (pendura-se no turno e não emite nada), então é só do
mestre. **O registro de quem viu o quê nunca sai no wire** — para ninguém, nem para o mestre:
é como a projeção é decidida, não dado de mesa.

**A ação cancelada — `kind: "actionCancelled"`** (spec 2026-10-10 §8.1 P8; decisão do dono do
produto em 2026-11-20: "ações canceladas devem ser mostradas apenas para o dono e para o mestre,
mas não para outros jogadores"). Só quem a pode ler recebe a entrada; para qualquer outro jogador
ela **não existe** — nem o `actorId`. O Escondido do ator não entra na regra: o mestre e o dono
enxergam através dele, então a entrada vai a eles Escondido ou não, e para os demais já não vai
nunca (não há revelação que a abra).

| Leitor | Recebe |
|---|---|
| mestre | `actorId` + `action` inteira (o corte do resto do histórico: dados, totais e velocidades) |
| dono do personagem | `actorId` + `action` no corte da própria fila (`ownQueue` do `match_full_state`): alvos, arma, movimento, **nomes** das perícias, `reactionKind`, `systemBias` — **sem números**: sem dados, sem totais, sem velocidade |
| qualquer outro | **nenhuma entrada** em `events[]` |

```json
{
  "uuid": "33333333-3333-4333-8333-333333333333",
  "kind": "actionCancelled",
  "createdAt": "2026-10-10T10:00:07Z",
  "actorId": "5a0e3b52-7f4c-4c8e-9d2a-1b6f0c9e8a71",
  "action": { "uuid": "33333333-3333-4333-8333-333333333333", "actorId": "5a0e3b52-7f4c-4c8e-9d2a-1b6f0c9e8a71", "...": "o mesmo formato de turns[].action" }
}
```

Para o front: toda entrada `actionCancelled` que chega traz `action` — "Fulano cancelou:
<descrição da ação>". O NPC é do mestre, então só o mestre vê o que ele cancelou.

**A causa — `byStatus` e `blockedBy`** (plano 2026-12-09). Quando um status tira a ação da fila, o
registro grava a causa no instante (`cancelled_actions.blocked_by` / `blocked_by_owner`), cortada
pela mesma regra do `action_cancelled` ao vivo
([`match-status-effects.md`](match-status-effects.md#action_cancelled-disparado-por-status)):

| Leitor | `byStatus` | `blockedBy` |
|---|---|---|
| mestre | `true` | todos os tipos que derrubaram a ação |
| dono do personagem | `true` | só os tipos que **ele via no instante** do cancelamento; ausente se não via nenhum |

- A causa é **a do instante**: um status revelado depois não muda o que o dono lê aqui.
- `cancel_action` (o jogador ou o mestre tirando a própria ação): nem `byStatus` nem `blockedBy`.
- Para o front: com `blockedBy`, "Cancelada por X e Y: <ação>"; com `byStatus` sem `blockedBy`,
  "Cancelada por um status: <ação>"; sem `byStatus`, "Fulano cancelou: <ação>".
- Linhas gravadas antes desta mudança não têm causa: saem como `cancel_action`.

```json
{
  "uuid": "33333333-3333-4333-8333-333333333333",
  "kind": "actionCancelled",
  "createdAt": "2026-12-09T10:00:07Z",
  "actorId": "5a0e3b52-7f4c-4c8e-9d2a-1b6f0c9e8a71",
  "action": { "...": "como acima" },
  "byStatus": true,
  "blockedBy": ["stunned"]
}
```

### O movimento como foi visto ao vivo — `move.from`, `move.position`, `escape.landing`

Vale para o `move` da action, o `move` de cada reação em `reactions[]` e o `escape.landing`.

Onde uma peça estava e para onde foi é a mesma notícia que o relay ao vivo (`piece_moved` /
`piece_removed`) dá ou nega pelo fog de cada jogador. O histórico não a dá a quem a mesa não
deu (decisão do dono do produto, 2026-10-01). O fog na hora da leitura não é o fog daquele
momento, então **nada é recalculado**: no instante em que o movimento é mostrado ao vivo, o
servidor grava, para **todo jogador da sessão** (conectado ou não), o veredito do mesmo portão
que decidiu o que ele recebeu — o do `turn_opened` (origem = a casa da peça na abertura) para
o movimento da action, o do `resolution_updated` liquidado para onde a peça de uma fuga parou
(o pouso de uma fuga que falhou, ou o destino de uma que escapou) — e o histórico projeta por
ele:

| O jogador, ao vivo, … | `move` da action no histórico | `escape.landing` |
|---|---|---|
| viu o destino | `from` e `position` | presente |
| viu só a peça sair (o `move` do `turn_opened` trouxe só `from`) | `from`, sem `position` | — |
| não viu nada (fog, peça `visible: false`, ator sem peça) | só `category` | ausente |

**Reações.** A reação vai à mesa ao vivo na abertura (`reaction_opened`), e o que cada jogador
viu do destino nela é gravado com o turno (em `action_move_viewers`, na **linha da reação**). Então, em
`reactions[]`, o `move.position` (uma reação nunca tem `move.from`) vem para quem não é mestre
nem dono do personagem que reagiu se ele **viu o destino na abertura** **ou** **viu a peça
chegar** (fuga que escapou: o `piece_moved` dela no fechamento). Por isso o destino de uma fuga
que **falhou** aparece a quem o viu na abertura — o que a mesa mostrou, o histórico mostra. Quem
não viu em nenhum dos dois momentos só recebe a `category` (e, numa fuga que falhou, onde ela
caiu vem em `escape.landing`). Reação nunca aberta, ou linha antiga: só `category`.
`move.category` vem sempre.

O mestre e o dono do ator (do personagem que fugiu, para `landing` e para o `move` da reação)
veem tudo, sempre — não há veredito gravado para eles. Os vereditos são gravados com o fechamento do turno, na
transação dele (`action_move_viewers` para ação e reação, `turn_landing_viewers` para pousos), e **nunca saem no wire** — para ninguém, nem para o mestre.

**Linhas antigas falham fechado.** Um turno gravado antes desses vereditos existirem mostra a quem não é mestre nem dono só a `category` do
movimento — da action e das reações — e nenhum `landing`: na dúvida, não se entrega o que
talvez não tenha sido visto.

### Efeitos de status no histórico — `kind: "statusEffect"` e `turns[].statusEffects`

Toda aplicação, edição e remoção de um efeito de status ([`match-status-effects.md`](match-status-effects.md))
vira um evento. Onde ele entra:

| A mudança foi feita… | Aparece em |
|---|---|
| com um turno aberto, e esse turno está na árvore | `turns[].statusEffects` daquele turno — **só depois que o turno fecha e é gravado**, como as master actions |
| sem turno aberto | `rounds[].events`, `kind: "statusEffect"` |
| com um turno que não foi gravado (reinício) ou que este leitor não vê (ver "Ações de quem estava Escondido") | `rounds[].events` quando o evento não depende de uma ação escondida; do contrário, não aparece |

**A morte** (`kind: "dead"`, `change: "applied"`) entra em `turns[].statusEffects` do turno que **fechou** com o dano que matou, com `actionId` = a ação desse turno (a causa), gravada na transação do próprio fechamento; é pública, então o leitor a vê pelas regras de visibilidade de todo status público. Desfazê-la é um evento `removed` comum (o HP com que a ficha volta não consta do histórico REST; está em `character_hp_changed`).

`turns[].statusEffects` é **sempre lista** (`[]`, nunca `null`), na ordem de `happenedAt`. Em
`rounds[].events` o evento entra na ordem do tempo, entre os outros `kind`.

```json
{
  "uuid": "e5e5...",
  "change": "applied",
  "characterId": "char-gon...",
  "turnId": "9c9c...",
  "actionId": "bb22...",
  "happenedAt": "2026-11-18T14:01:20.123456Z",
  "statusEffect": {
    "id": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
    "kind": "hidden",
    "visibility": { "mode": "players", "playerIds": [] },
    "public": false
  },
  "revealed": false
}
```

Dentro de `rounds[].events` o item é `{ uuid, kind: "statusEffect", createdAt, statusEffect: <o objeto acima> }`
(`createdAt` = `happenedAt`). Campos do objeto:

| Campo | |
|---|---|
| `uuid` | do evento (não do efeito) |
| `change` | `applied` · `edited` · `removed` |
| `characterId` | a ficha do personagem que tem o efeito |
| `turnId` | o turno aberto no instante; ausente fora de turno |
| `actionId` | **a causa**: a action (ou reação) do turno a que a mudança pertence — o mestre a informa no `actionId` de `apply_status_effect`/`edit_status_effect`/`remove_status_effect` ou a troca com `relink_status_effect`. Ausente = a mudança é do turno (ou do round) como um todo; o front a ordena pelo `happenedAt`. Só aparece quando nomeia uma action/reação gravada do próprio turno (uma reação sentada que foi substituída depois não é âncora: o evento volta a ser do turno) |
| `happenedAt` | instante real, **RFC3339Nano** (microssegundos) |
| `statusEffect` | o efeito **como ficou** (numa remoção, como era), na mesma forma do `status_effects_updated` ([`match-status-effects.md`](match-status-effects.md#8-status_effects_updated)); `visibility` e `public` só vão ao mestre |
| `revealed` | **só do mestre**: `true` quando uma revelação **do próprio efeito** cobre este evento; omitido para os jogadores |

**Quem vê um evento — a regra, em palavras:**

- O **mestre** vê todos, sempre.
- Um **jogador** vê o evento quando as duas coisas valem:
  1. ele **enxergava o personagem** no instante da mudança — logo antes ou logo depois dela, a
     sala grava isso (`status_event_viewers.granted_at`) — **ou** estava de fora só por um Escondido
     que o mestre já revelou (cobrindo o instante); **e**
  2. a **última lista** do efeito (a mais recente, em qualquer partida) inclui o jogador. Assim,
     quem passa a ser listado hoje vê o passado que já enxergava; quem sai da lista deixa de ver
     o efeito inteiro. O ícone de Escondido usa a lista do instante da mudança.
     Passar a perceber ou deixar de perceber alguém depois não altera os eventos antigos.
- **Ou** uma revelação do efeito (próxima seção) cobre o evento: então todos o veem.
- Um evento preso (`actionId`) a uma ação que o leitor não vê some junto com ela.
- Falha fechada: um efeito aplicado antes deste recurso (sem eventos) não tem "última lista" e
  não aparece para jogador algum.
- **Lacuna conhecida:** um evento fora de turno num round que nunca virou linha (reinício antes
  de a linha do round ser garantida) não tem onde ficar na árvore e sai do histórico, com log.

### Furtividade e percepção no histórico — `observations`

A lista na raiz inclui também ocorrências fora de turno. A ordem segue `at` e,
nos empates, a ordem de gravação. A chave só aparece se o leitor tiver ao menos
uma ocorrência para ver. A permissão de enxergar a peça ou o ícone Escondido e
a revelação pública de um efeito não liberam as comparações.

| Leitor | Conteúdo de cada item |
|---|---|
| Mestre | `id`, `kind`, `at`, `actorId`, `readings` e, quando houver, `turnId`, `actionId`, `effectId` e `stealth` |
| Dono da ficha | Apenas a própria Furtividade rolada, com `kind: "stealth"`, `at`, `actorId` e `stealth` |
| Demais leitores | Nenhuma ocorrência dessa ficha, mesmo quem percebeu o personagem |

O mestre distingue `stealth` (quem se esconde), `search` (quem procura) e
`ambush` (quem ataca) por `kind`. Cada entrada de `readings` carrega `targetId`,
`grade` e `check` no formato do teste completo do mestre. Uma busca sem
comparações traz `readings: []`. A busca e a emboscada ficam restritas ao mestre
inclusive quando foi o próprio jogador que as iniciou. As concessões de
percepção ficam fora da resposta.

A Furtividade do mestre traz `id`, `characterId`, `subject`, `state`, `producer`,
`bias`, `modifier` e, quando houver, `outcome`, `resolvedAt` e `autoFailedBy`.
O total define a CD para os observadores. A própria Furtividade não tem CD,
margem ou comparação de sucesso. Escondido manual sem rolagem aparece para
o mestre sem `stealth`. Uma falha automática antes de nascer o efeito fica
registrada sem `effectId`.

O contra-ataque que substitui uma reação padrão já aberta pode produzir uma
`ambush` nesse instante. O `actionId` é o da substituta. Reabrir o mesmo golpe
preserva a única ocorrência. Quando um ataque expõe o autor após uma aproximação
oculta, a ação pode identificar o atacante sem mostrar o movimento anterior.
O mesmo vale para quem passou na surpresa com `keep`. A concessão preserva os
leitores das ações e dos ícones anteriores. O mestre recebe os dados da surpresa
em `readings[].check.outcome` com `passive: false`, inclusive os dados extras
quando houver. Uma falha automática dispensa dados. Comparações antigas
preservam a modalidade e o resultado que tinham quando ocorreram.

Acrescentar um alvo depois de abrir o golpe completa a mesma `ambush`.
O histórico do mestre mantém uma leitura por ficha, mesmo se um alvo saiu
e voltou. Com `keep`, o jogador que passou na primeira inclusão pode reconhecer
o autor desse golpe se a Furtividade original ainda valia na inclusão. Isso
não revela a aproximação oculta, outra ação ou uma tentativa posterior.

Um evento ligado a um golpe oculto permanece protegido também durante uma
consulta simultânea ao fechamento. Se o evento ainda não entrou na leitura,
ele poderá aparecer em uma consulta seguinte conforme os leitores do golpe.

O dono recebe `stealth` no formato de teste do jogador, com o resultado em
`total`, sem identificadores de alvo, ação, turno ou efeito. Em falha automática
recebe `autoFailed: true` e `autoFailedBy: []`, pois a ocorrência não registra
quais causas ele podia ver naquele instante. Nenhum cartão de personagem é
criado a partir de uma comparação omitida.

### Corrente de testes — `turns[].action.chain` e `turns[].reactions[].chain` (fase 2)

Chave **opcional** `chain` na ação e em cada reação do turno: ausente quando a ação/reação não tem
corrente gravada **ou** o leitor não tem nada a ver com ela. A forma é a do `chain` do
[`action_chain_updated`](match-skill-tests.md#162-action_chain_updated) (`origin`, `actorId`, `steps`,
`tests`, `feintChecks` só do mestre, `happened: true`); contrato completo em
[`match-skill-tests.md` §16](match-skill-tests.md#16-a-corrente--testes-dentro-da-ação-e-da-reação).
Toda corrente do histórico já aconteceu, inclusive quando um passo foi pulado.
O campo `happened` vale `true` para o mestre e para os jogadores que recebem a corrente.

| Leitor | O que vê |
|---|---|
| **Mestre** | todos os testes (`MasterCheck`), os testes contra a finta (`feintChecks`) e `steps`. **Sem `effect`**: o efeito da corrente na ação não é gravado, então o histórico do mestre não o tem (ao vivo ele vem no `action_chain_updated`) |
| **Jogador** | só os testes de que é leitor **desde antes de o teste acontecer** (`granted_at <= resolvedAt`, `skilltest.SeesInHistory`: o passado só com revelação), cortados por `ViewFor` e pelo `display` do teste; teste secreto nunca vai a jogador. Os `steps` só levam o passo `test` dos testes que ele lê (o de um teste que ele não lê não vem). `bonus`/`breaks` só nos testes em que ele vê a margem. `autoFailedBy` sai sempre `[]`. Quem a sala fez leitor de um teste da corrente ganha a linha no instante do próprio teste, então o vê no histórico |
| **Jogador que não lê nenhum teste mas percebe o ator** | `chain` com `steps` só das partes da ação (sem passo `test`) e **`tests: []`** |
| **Quem não percebe o ator nem lê teste** | sem `chain` |

Detalhes:

- A corrente de uma ação **cancelada ou negada** não é gravada (só o `actionCancelled`; ver `denied`
  acima).
- **A finta** de um turno fechado já é mostrada a todos os que veem a ação; o `feintChecks` (testes dos
  alvos contra ela) é só do mestre.
- Um teste `skipped` (veio depois da queda) chega como esqueleto (`state: "skipped"`, sem total). Ele
  também tem `resolvedAt` (o instante em que a corrente o pulou), e a regra do `granted_at` vale como para
  os outros.
- Um turno que não foi gravado (reinício) não tem corrente.

### Testes de perícia no histórico — `kind: "skillTestBatch"` e `turns[].skillTestBatches`

Cada lote de testes de perícia que o mestre pediu ([`match-skill-tests.md`](match-skill-tests.md);
desenho em [`../match/skill-tests.md`](../match/skill-tests.md)) entra no histórico **como ficou**, aberto
ou concluído (um lote aberto traz o estado de agora e não tem `concludedAt`). Onde ele entra:

| O pedido foi feito… | Aparece em |
|---|---|
| com um turno aberto, e esse turno está na árvore | `turns[].skillTestBatches` daquele turno — **só depois que o turno fecha e é gravado** (o lote nasce na transação do fechamento, como as master actions) |
| sem turno aberto | `rounds[].events`, `kind: "skillTestBatch"` |
| com um turno que este leitor não vê (ator Escondido) ou que não foi gravado (reinício) | `rounds[].events`; o lote **não some**, quem tem direito a ele o vê |

`turns[].skillTestBatches` é **sempre lista** (`[]`, nunca `null`), na ordem do pedido (`createdAt`).
Em `rounds[].events`, o evento entra na ordem do tempo, entre os outros `kind`, com
`createdAt` = o `createdAt` do lote:

```json
{
  "uuid": "55555555-5555-4555-8555-555555555555",
  "kind": "skillTestBatch",
  "createdAt": "2026-12-08T15:00:00.123456Z",
  "skillTestBatch": { }
}
```

`uuid` é o id do **lote**. `skillTestBatch` é **exatamente o `batch` do
[`skill_test_batch_updated`](match-skill-tests.md#5-skill_test_batch_updated)** (os mesmos nomes e tipos),
e cada item de `turns[].skillTestBatches` tem essa mesma forma (sem o envelope):

- **Mestre:** o lote inteiro (`MasterBatch`): `public`, `passive`, `rollMissing`, a CD, o viés, o que a
  falha causa, o `outcome`, `consequence`, `autoFailedBy`… — **inclusive os testes secretos**.
- **Jogador** (`PlayerBatch`): só os testes de que ele **é leitor** (a lista de quem vê fixada no pedido —
  [`match-skill-tests.md` §7](match-skill-tests.md#7-quem-vê-o-teste-e-a-marca-público)), cada um cortado
  pelo **mesmo** `ViewFor` do ao vivo, segundo o modo do lote
  ([§6](match-skill-tests.md#6-o-que-o-jogador-vê-em-cada-modo)). **Campo ausente = ele não vê.** No modo
  `hidden` nunca há `difficulty` nem `margin`; o modo `secret` **nunca** chega a jogador; com troca pendente
  nem o dono vê o resultado, e só o dono vê o `swapTo`. **Um lote em que o jogador não lê teste nenhum não
  existe para ele** (não vem uma entrada vazia).
- **`autoFailedBy` do jogador é sempre `[]`** quando o teste falhou automaticamente: o histórico não sabe
  quais efeitos ele via no instante do teste, então a falha fechada é "um status que você não conhece"
  (no WS a sala filtra pelos efeitos vistos naquele momento).
- Quem não é da partida, ou um jogador que não lê nada, recebe `skillTestBatches: []` e nenhum evento.

**O histórico lê `granted_at`** (fase 2, T13): um leitor só conta se `skill_test_viewers.granted_at <=
resolvedAt` do teste (`skilltest.SeesInHistory`, a regra única de lotes e de correntes). Lotes da fase 1
nascem com todos os leitores no pedido, então o resultado deles não mudou. Ver
[`../match/skill-tests.md`](../match/skill-tests.md).

### Ações de quem estava Escondido

Na reconexão e na liquidação ao vivo valem os mesmos instantes de identificação.
O alvo acrescentado depois da abertura tem seu próprio instante de inclusão.
Liberar a peça agora não identifica uma ação antiga. A revelação pública só muda o histórico.

Com o efeito **Escondido** ([`match-status-effects.md`](match-status-effects.md#hidden-escondido)),
o personagem some da mesa para quem não está na lista dele. O histórico respeita o que cada
leitor viu ao vivo. O servidor grava, na abertura do turno
(`action_concealments`, ver abaixo), para cada personagem Escondido — ator e alvos — o efeito e
**quem o percebia** (a lista dele naquele instante), e na da reação, quando ela abre. É uma
**lista de permissão**: um leitor que não está nela não o percebia — inclusive quem nem era
jogador da sessão naquele instante (um leitor de fora numa partida pública, um membro da campanha
não inscrito na partida, um jogador inscrito depois). Para um leitor que não percebia o
personagem:

- **Ator escondido** → o **turno inteiro não existe** para esse leitor: nem `action`, nem
  `reactions`, nem `resolution`. As master actions e os eventos de status desse turno que **não**
  dependem da ação (sem `actionId`) caem para `rounds[].events`, onde o leitor os vê pelas regras
  de cada um; os presos à ação escondida somem com ela. Os que caem **continuam com o `turnId`**
  (de propósito): o front **não pode assumir que esse turno existe** na árvore deste leitor.
- **Reator escondido** → aquela **reação é descartada** (e o resultado dele sai da resolução).
  Se o mestre abriu a reação padrão e o jogador a substituiu, o registro
  continua sendo o da abertura original. Vale também na defesa de um contra-ataque.
- **Alvo escondido** → o id sai de `action.targetId` e o `targets[]` dele (com golpes e fuga) sai
  da resolução. Se o golpe **acertou** esse alvo (não esquivou, aparou nem foi barrado antes na
  cadeia), `resolution.hiddenTargetsHit` conta quantos: **só o número**, sem id, valor, reação ou
  posição — o front mostra "Desconhecido 1..N". Golpe que não acertou não deixa rastro (a mesa
  não pode saber que havia alguém ali). **Ausente** = nenhum; o mestre e o dono do alvo nunca o
  recebem. Depois da revelação o alvo volta com o resultado real e a contagem cai. Mesmo campo
  do `resolution_updated` ([`match-combat-ws.md`](match-combat-ws.md#resolution_updated)).
- **Nada do que foi visto ao vivo se esconde depois.** Quem viu o personagem agir não perde isso
  porque ele ficou Escondido em seguida.
- **Ampliar a lista do Escondido não revela o passado.** Só a revelação do mestre
  (`POST …/reveal`, abaixo) faz isso; depois dela o turno, a reação e o alvo reaparecem, e os
  eventos dos outros status continuam sujeitos às próprias listas. Os testes secretos continuam privados. Um Escondido revelado cobre o
  que aconteceu **até** o instante da revelação — ações posteriores do mesmo Escondido seguem
  escondidas até a próxima revelação.
- Uma linha que não pôde ser lida esconde o personagem de todo leitor que não é o dono nem o
  mestre (falha fechada), e nenhuma revelação a cobre. O dono e o mestre sempre veem.
- O **instante** que decide é o da abertura real (`createdAt` do turno; `openedAt` da reação).
  Uma reação nunca aberta vale o instante do fechamento.

Sem registro em `action_concealments`, o personagem não sofre esse corte.
Uma restrição sem leitores em `action_viewers` só permite o mestre e o dono
até a revelação. Para alvos tardios vale a primeira inclusão. Esses registros
nunca saem no wire.

**Só para o mestre:** `turns[].concealedBy` (lista de uuids, omitida quando vazia) são os efeitos
Escondido que **ainda** escondem algo daquele turno de alguém (com a lista de permissão, todo
Escondido gravado esconde de alguém — no mínimo de quem não era da sessão) — o front oferece "revelar" para
cada um. Some de lá conforme as revelações cobrem o turno.

**Instantes reais.** `turns[].createdAt` agora é a **abertura real do turno** (antes era o
fechamento); linhas gravadas antes desta mudança mantêm o horário de fechamento. Cada reação traz
`openedAt` (RFC3339Nano): quando o mestre a abriu; ausente numa reação que nunca abriu (e em
linhas antigas). É um campo só do histórico — o fio do WS não muda.

### A resposta já vem projetada — não filtre no cliente

**Este é o ponto central deste endpoint.** O Action History é uma superfície de jogo com
visibilidade por campo, não um log — a mesma política que `resolution_updated` já aplica no
WebSocket (ver `docs/dev/match/combat-engine.md#visibilidade`), rodada aqui pelas MESMAS
funções (`service.ProjectAction`, `service.ProjectResolution`) — as master actions por
`masteraction.Record.ProjectFor` e o onde do movimento pelos vereditos gravados ao vivo
(seções acima).

Isso significa, na prática:

- **O mesmo turno retorna JSON diferente para viewers diferentes.** O mestre vê tudo; o
  dono de uma action ou reaction vê tudo que é seu; qualquer outro participante vê tudo
  **menos** a deny-list. Não existe uma "verdade única" que o front possa cachear e
  reutilizar entre usuários.
- **Percepção da finta.** Durante o turno aberto o alvo precisa perceber a
  finta para conhecê-la. Depois da liquidação ela fica visível a quem pode
  ver a ação. A lista de testes contra ela continua restrita ao mestre.
- **A esquiva fechada chega a terceiros indistinguível de uma esquiva comum.**
  `reactionKind: "closedDodge"` vira `"dodge"` (e `"closedEscape"` vira `"escape"`) para
  quem não é dono nem mestre — o rótulo é o vazamento; ver a nota em
  `internal/domain/match/service/projection.go`. A entrada de `Evasion` em `skills`
  desaparece junto, pela mesma razão.
- **Os números continuam públicos.** Dano, dados rolados, totais — nada disso é escondido,
  porque a dedução ("o adversário deduz dos números") depende deles estarem lá.
- **Dois campos de `resolution` são MASTER-ONLY**, e não por classe de dono: saem para todo
  mundo que não seja o mestre, inclusive do dono do personagem em questão.
  - `pendingReactions` — reações anexadas e ainda não abertas. É a lista de tarefas do
    mestre, não estado de mesa.
  - `errors` — as faltas do **motor** ao calcular aquele turno (ver abaixo). São diagnóstico
    sobre a engine, não fato sobre a ficção, e o mestre é o único que pode fazer algo a
    respeito.

**Gravado inteiro, escondido na leitura.** O banco guarda a verdade, não a projeção: o
`reaction_kind` verdadeiro, a `Evasion`, a finta, o `move` inteiro, o `consumed_action_ids`, a
resolução liquidada com o `landing`, o `content` das master actions. Os vereditos de fog
(`action_move_viewers`, `turn_landing_viewers`, `master_action_viewers`) ficam **ao lado** do dado, nunca no lugar dele, e a
projeção só acontece aqui, na leitura, a partir de um `Viewer`. Regra para toda gravação nova:
nada que uma projeção esconde pode ser descartado ao gravar. Isso deixa aberta a direção do dono
(2026-10-05): **ao fim da partida, quem participou poderá ver o histórico inteiro**. Ainda não
existe; quando vier, é um ramo na leitura, sem migração. Quem conta como "participou", se o que é
só do mestre também se revela e se vale para o WS ainda serão decididos. Por que foi decidido:
`docs/superpowers/specs/2026-10-05-combat-phase-7-reactions-back-design.md` §4.6.1.

**Não implemente um segundo filtro no front.** O servidor já entrega exatamente o que este
usuário pode ver; uma filtragem client-side redundante só cria uma segunda cópia da
deny-list para divergir da primeira da próxima vez que ela mudar.

### Erros

| Status | Situação |
|---|---|
| 200 | Histórico retornado (`{ "scenes": [] }` para uma partida que nunca começou; uma partida começada tem ao menos a cena e o round em que começou) |
| 400 | UUID inválido |
| 401 | Sem JWT |
| 403 | Partida privada e usuário não é mestre nem participante |
| 404 | Partida não encontrada |
| 500 | Erro interno |

## POST /matches/{matchUuid}/status-effects/{effectUuid}/reveal — Revelar o que um efeito escondeu

**Auth:** JWT obrigatório. **Só o mestre da partida.**

Torna visível **a todos os jogadores**, no histórico, o que o efeito escondeu até este instante:
para um Escondido, as ações do personagem (turno, reação, alvo) e os eventos de status dele que o
Escondido ocultou, respeitando a lista de cada outro efeito. Para os demais efeitos, revela os eventos do próprio efeito. `effectUuid` é o
`statusEffect.id` que os eventos do histórico carregam (o `concealedBy` de um turno é um id de
Escondido).

Semântica:

- **Para todos** (por enquanto; revelar a um jogador só é futuro).
- **Cobre o que aconteceu até o instante da chamada.** O que vier depois do efeito continuar
  escondido pede outra revelação. O instante da revelação é o relógio do servidor da API, e o
  dos eventos o do servidor do jogo: uns milissegundos de diferença entre os dois podem deixar
  descoberto um evento carimbado logo depois do clique (outra revelação o cobre).
- **Cada chamada é uma revelação nova** (insere uma linha em `status_effect_reveals`); repetir
  não dá erro e a mais recente vale. O histórico lê a última por efeito, inclusive entre partidas.
  A gravação marca os registros cobertos como públicos e descarta só os leitores redundantes.
  Vale também para gravações atrasadas. A âncora do evento continua sujeita à própria
  visibilidade, e a revelação não abre testes nem outra referência ainda oculta.
- Funciona **durante e depois** da partida.
- **Não há push no WebSocket**: o front relê `GET /matches/{uuid}/history`.
- Remover um Escondido, editar sua lista ou o efeito sair de cena **não revela nada** sozinho; só
  este comando.

```bash
curl -i -X POST \
  -H "Authorization: Bearer $TOKEN_MESTRE" \
  "http://localhost:5000/matches/$MATCH/status-effects/$EFFECT/reveal"
# HTTP/1.1 204 No Content

# depois, o leitor vê o turno que antes não existia:
curl -s -H "Authorization: Bearer $TOKEN_JOGADOR" \
  "http://localhost:5000/matches/$MATCH/history" | jq '.scenes[].rounds[].turns | length'
```

| Status | Situação |
|---|---|
| 204 | Revelado |
| 400 | UUID inválido |
| 401 | Sem JWT |
| 403 | Quem chama não é o mestre da partida (`detail`: `Só o mestre da partida pode revelar.`) |
| 404 | Partida não encontrada (`detail`: `Partida não encontrada.`), **ou o efeito não é revelável nesta partida**: não tem evento de status em partida alguma (inclusive um efeito aplicado antes do histórico de status existir: ele não pode ser revelado) ou a ficha dele não participa desta partida. Um Escondido aplicado em **outra** partida e ainda ativo nesta é revelável aqui — é ele que o `concealedBy` desta nomeia. `uuid.Nil` é sempre 404 (`detail`: `Esse efeito não está mais no personagem.`) |
| 500 | Erro interno (`detail`: `Não foi possível revelar agora.`) |

### Entrada em um mapa

O evento de round `mapEntered` é público. A abertura com mapa registra uma
entrada, inclusive quando o mestre reconecta e conclui um início pendente
na mesma sala. Uma reconexão comum ou a recriação da sala não gera outra
entrada. Cada [troca confirmada](match-maps-live.md) registra outra, mesmo
antes do primeiro turno. O nome vem da campanha no instante da visita e
permanece no histórico após uma renomeação. `storyAt` é omitido sem relógio
definido. Se a cena também mudou, a entrada pertence ao novo round, no horário
de chegada.

```json
{"uuid":"7065e855-f1a8-4a25-a0c1-213f30d2e845","kind":"mapEntered","createdAt":"2026-12-21T18:00:00Z","payload":{"mapUuid":"ab166fef-d06b-4075-a0ac-8a19ca541be8","name":"Ponte","storyAt":"2000-01-02T14:00:00"}}
```

## Mudanças da fase 3, PR 2

Resumo para o front (2026-12-19; contrato escrito antes do código): a **cobrança dos status** (cada round
de status, salto do relógio ou segundo de tempo real em que algo aconteceu) e os **testes automáticos**
entram no `GET /matches/{uuid}/history`. Regras do fio em
[`match-status-effects.md`](match-status-effects.md#mudanças-da-fase-3-pr-2),
[`match-skill-tests.md`](match-skill-tests.md#mudanças-da-fase-3-pr-2) e
[`match-clock.md`](match-clock.md#mudanças-da-fase-3-pr-2).

### `kind: "statusTick"` — uma cobrança

Vai **sempre** em `rounds[].events`, no round corrente quando a cobrança aconteceu (o do round disputado
que fechou, no caso dele), na ordem do tempo entre os outros `kind`:

```json
{
  "uuid": "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
  "kind": "statusTick",
  "createdAt": "2026-12-19T15:02:00.123456Z",
  "statusTick": {
    "cause": "clock",
    "from": "2000-01-01T08:30:00",
    "to": "2000-01-01T08:40:00",
    "characters": [
      { "characterId": "22222222-2222-4222-8222-222222222222", "hpLost": 6, "died": false }
    ],
    "tests": [ ],
    "refundedAt": "2026-12-19T15:05:10.000000Z"
  }
}
```

| Campo | Notas |
|---|---|
| `uuid` | da cobrança (a linha do livro de cobranças); é o `tickId` dos eventos de status que ela causou |
| `createdAt` | instante real em que foi cobrada |
| `cause` | `round` · `clock` · `realTime` |
| `from`, `to` | naïve (`"2006-01-02T15:04:05"`, nunca `new Date`): o trecho da história cobrado. No round e no tempo real o trecho é normalmente 1 s; pode ser mais quando a cobrança atrasou |
| `characters[]` | **só o mestre e o dono**: um item por personagem que perdeu Vida ou morreu ali. O mestre recebe todos; o jogador, **só os personagens dele**. Sempre lista |
| `.hpLost` | Vida perdida na cobrança (a soma dos segundos) |
| `.died` | morreu nessa cobrança (o Morto entrou por ela) |
| `tests[]` | os testes automáticos da cobrança, **como o leitor os lê** (a forma de [`automatic_tests`](match-skill-tests.md#automatic_tests)): o mestre todos; o jogador os de que é leitor, pela regra do `granted_at`. Sempre lista |
| `refundedAt` | instante real em que o mestre **devolveu** a Vida dessa cobrança ao recuar o relógio; ausente = não devolvida. Vai a quem recebe o evento |

**Quem recebe o evento:** o mestre, sempre. O jogador, só quando sobra algo para ele (um personagem dele em
`characters`, um teste que ele lê ou uma mudança visível do Congelando); senão, a cobrança não existe para ele.

**Devolução parcial.** Um recuo do relógio que corta uma cobrança no meio (o `to` do recuo cai dentro do
trecho dela) devolve a cobrança **inteira**: ela continua no histórico, com `refundedAt`, o `hpLost` completo
de cada personagem e os testes dela (que continuam valendo: a intensidade, os pontos e os efeitos que saíram
ficam como estão). A parte que fica (o trecho até o `to` do recuo) vira uma **cobrança nova**, com outro
`uuid`, sem testes, carimbada no mesmo instante da original (`createdAt` igual), então aparece no mesmo lugar
da ordem; uma parte que não tirou Vida de ninguém não vira cobrança. A Vida perdida de fato é a soma de
`hpLost` das cobranças **sem** `refundedAt`.

### Congelando e a cobrança

Cada mudança automática do frio leva o `tickId` da cobrança original. Um salto pode produzir
vários eventos `edited` do mesmo `freezing`, um por ponto e outro pelo tempo parcial restante.
O retrato em [`params.cold`](match-status-effects.md#barra-de-frio) guarda o degrau correspondente.
As entradas, alterações e saídas dos efeitos dos degraus seguem a visibilidade de cada efeito.
Os testes ficam em `statusTick.tests`, na ordem em que ocorreram. Um aquecimento pode ter
`characters: []` e `tests: []`. Uma morte pelo frio pode ter `hpLost: 0` e `died: true`.
Devolver Vida mantém o vínculo original e os efeitos do frio.

### Eventos de status causados por uma cobrança — `tickId`

O evento `statusEffect` ([acima](#efeitos-de-status-no-histórico--kind-statuseffect-e-turnsstatuseffects))
ganha **`tickId`**: o `uuid` do `statusTick` que o causou (a Cura ou a recuperação desceu a intensidade ou os
pontos → `edited`; o efeito zerou → `removed`; a perda matou → `applied` do `dead`). Ausente nos eventos que
não vêm de uma cobrança. Esses eventos não têm `actionId` e seguem a regra de visibilidade de todo evento de
status. Uma mudança só da `reserve` não grava evento. Entram em `rounds[].events` (a cobrança do round
disputado e a do relógio acontecem fora de turno).

A **soma ao reaplicar** (Sangrando, Queimando, Envenenado, Atordoado) grava `edited`; a **corrente contra um
status** grava `edited` (tratou) ou `removed` (zerou, ou saiu do Preso), com o `actionId` da ação ou da
reação dona do teste. **Editar para intensidade 0** grava um `removed`.

### O atordoamento pelo dano

| Origem | Onde |
|---|---|
| o golpe | **`turns[].automaticTests`** do turno que fechou: lista (sempre lista, `[]` sem teste), cada item na forma de [`automatic_tests`](match-skill-tests.md#automatic_tests) (`cause: "hit"`), como o leitor o lê; e `stun` no alvo da `resolution` (o mestre com o `outcome`; o jogador que lê o teste — a regra de [`automatic_tests`](match-skill-tests.md#automatic_tests): a lista do Atordoado resultante ou, quando passou, quem veria um Atordoado público — com a forma cortada `{ total, finalDamage, failed, points }`; o corte do liquidado — [`match-combat-ws.md`](match-combat-ws.md#mudanças-da-fase-3-pr-2)) |
| a falha de um teste | **`automaticTests`** do lote (`skillTestBatch.automaticTests` e os itens de `turns[].skillTestBatches`): **sempre lista** (`[]` sem teste); `cause: "skillTest"`. **É o único campo do lote que o `skill_test_batch_updated` ao vivo não tem** (ao vivo, o teste chega em `automatic_tests`) |

O Atordoado que ele põe ou soma entra como evento `statusEffect` (`applied` ou `edited`) com o `actionId` da
ação do turno (no golpe) ou sem `actionId` (na falha de um teste).

Um jogador que lê o atordoamento da falha mas nenhum teste do lote (um lote secreto para ele) recebe o lote
com `tests: []` e o teste em `automaticTests` (ao vivo, o `automatic_tests` já lhe deu o `batchId`). Um turno
que some para o leitor (o ator Escondido para ele) leva junto os testes do golpe dele, até o mestre revelar
o Escondido.

### Corrente contra um status

Os testes da corrente (`turns[].action.chain`, `turns[].reactions[].chain`) levam **`against`** (o id do
efeito) a todo leitor do teste, como ao vivo.

### Relógio

`clockRealTime.reason` ganha `dying` e `awaitingMaster`
([`match-clock.md`](match-clock.md#pausereason--valores-novos)), **projetado por leitor**: o mestre lê
`dying`; o jogador lê `awaitingMaster` no lugar dele (só o `announce_dying` conta à mesa que alguém está
morrendo). O formato de `events[]` ganha o `kind`
`"statusTick"` e o campo `statusTick` (só nele).

### Dano que volta ao atacante

A resolução do turno inclui os campos opcionais `targets[].returned` e `return`
[com o mesmo corte do WS](match-combat-ws.md#o-dano-que-volta). A Defesa de cada
retorno fica no resultado do respectivo alvo. A Tenacidade do atacante fica em
`turns[].automaticTests` com causa `hit`, vinculada à ação. Só quem lê esse teste
recebe `return.stun`. O Atordoado do retorno não recalcula os testes do golpe
que acabou de acertar. Turnos antigos continuam sem os campos novos.

Se o atacante também constar entre os alvos e receber retorno líquido positivo,
a ficha perde Vida uma vez. O teste único em `return.stun` considera o dano direto
mais o retorno. Cada parcela continua no seu campo, `targets[].projectedDamage`
e `return.final`, respectivamente.

## Agarrão

O ataque conserva `attack.grab` e a reação ativa conserva `grabResistance` mesmo
se não houver contato. Em `turns[].resolution.targets[].grab`, os campos seguem
[o resultado do agarrão no WS](match-combat-ws.md#resultado-do-agarrão).
O Preso automático aparece nos eventos de status do turno. A ação de quem está
Escondido para o leitor leva o evento junto até a revelação. Cada evento, automático
ou manual, preserva os leitores de `holderId` mesmo se ficar sem ação em
`round.events`. Vale o mesmo para `controllerId`. Turnos sem agarrão omitem os novos campos.

Quando o mestre troca o alvo no turno aberto, o registro da ação inclui a
visibilidade do novo alvo no instante em que ele entrou na mira. A primeira
leitura do personagem é preservada se ele voltar à lista. Uma revelação anterior
à inclusão do novo alvo não libera seus dados.

## Saída do agarrão e soltura

A tentativa de sair aparece em `turns[].action.chain.tests[]`, com `against`
e o [campo `hold` da disputa](match-skill-tests.md#sair-de-um-agarrão).
O histórico usa os leitores da oposição fixados na hora. Ver quem segurava
mais tarde não revela retroativamente sua rolagem. Sem registro dessa permissão,
a CD da disputa é oculta, e vale a mesma [regra da CD oculta](match-skill-tests.md#a-cd-oculta-na-corrente)
da sala, para qualquer teste da corrente. Quando a falta oculta chega ao golpe ou à
reação, `resolution` vem [sem os totais](match-combat-ws.md#total-que-levou-uma-penalidade-oculta)
que a levaram (campos ausentes). Os dados, os sinais de crítico,
`action.attack.hit.attempts` e o dano final ficam.
O empate que manteve o Preso fica em `hold.tiedAtSettlement: true`.
Sem edição posterior, o teste mostra `passed: false` e `margin: 0`. Uma edição
pode mudar os dois valores calculados, preservando o empate original e seu
bloqueio. Não há dano nem remoção nesse caso.

Na [soltura voluntária](match-combat-ws.md#soltar), apenas o mestre e o dono
do ator recebem `action.releaseEffectId`. Não há teste da disputa. Em ambas
as formas de saída, quando o Preso sai, o evento de status `removed` leva o
`actionId` da ação que o removeu e segue a visibilidade dos eventos de status.
O jogador só recebe `statusEffect.params.holderId` nessa remoção se viu
quem segurava naquele instante. O evento conserva essa informação mesmo
que o mestre apague o teste da corrente. O mestre sempre recebe o UUID.

## Golpe carregado

O histórico conserva em `turns[].action.chain.tests[]` os
[campos do golpe carregado](match-skill-tests.md#golpe-carregado) com o
mesmo corte de leitura da sala. A velocidade registrada é a do golpe no
fechamento. Uma abertura da Guarda causada pela Carga usa o evento normal
de status do turno. Registros sem pontos continuam sem esses campos.


## Repelir liquidado (23/12/2026)

Leia o saldo assinado de velocidade nos `payouts` gravados, conforme o
[contrato de combate](match-combat-ws.md#repelir-e-velocidade-de-ação-23122026).
O registro preserva a velocidade da reação e os ids consumidos conforme a projeção do leitor.
Em resultados antigos, mantenha `great_success` e os valores originais, sem recalcular pelo
critério novo. Um aparo recente pode dar bônus e um sucesso pode deixar penalidade.

## Contra-ataques e respostas do mesmo turno

O turno continua pertencendo ao autor da ação. Em `turns[].reactions[]`,
ligue cada reação ao golpe pelo `reactToId`, quando visível. Ele pode apontar
para a ação inicial ou para outra reação de tipo `counterattack`. A mesma ficha
pode defender-se de dois golpes no mesmo turno. Agrupe pelo id do golpe e
use o id da resposta para encontrar a declaração. Uma resposta suspensa não
aplica seus efeitos pendentes. Uma conversão conserva o id da reação.

A lista `turns[].resolution.counterattacks[]` registra os golpes na ordem em
que foram resolvidos. Pode haver contra-ataques mesmo com `targets` vazio.
Cada item identifica o golpe em `actionId`, o seu autor em `actorId`, a
resposta do atacante original e o dano recebido em `result`, e o eventual
retorno do soco em `return`. A Defesa e a Tenacidade pertencem a esse golpe.
`result.hitTotal` respeita a CD oculta. O campo `dies` é só do mestre.
`suspended: true` identifica uma reação suspensa que alguém enviou. A defesa padrão
que o servidor pôs diante de um contra-ataque que não aconteceu não vai ao histórico.
A exceção é a que o mestre abriu com testes, porque a mesa viu a rolagem.
Um golpe pago que perdeu a causa pode aparecer com `reactionKind` `default` ou
`nothing`, com a velocidade e os ids consumidos cortados como nos golpes.
Leia os números gravados mesmo se a ficha tiver mudado desde o fechamento.

Cada reação usa os leitores da sua abertura. Se um NPC Escondido na mira
apareceu ao contra-atacar e o jogador pôde ver a defesa, o histórico traz o
contra-ataque e o eventual retorno sem repor o NPC em `action.targetId`.
Uma revelação que cubra só a mira devolve esse alvo sem expor um contra-ataque
posterior que continuou oculto. A revelação não muda os leitores da Tenacidade.

Os cortes de visibilidade valem para cada vínculo, inclusive para um
contra-ataque oculto e a defesa de quem o recebeu. O histórico não reconstrói
as opções do painel. Registros anteriores sem a lista continuam válidos.
