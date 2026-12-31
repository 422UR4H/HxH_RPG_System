# 05 — O que ainda está oco

> Auditoria do código na Fase 5. Cada item foi verificado no arquivo, não lembrado.
>
> **Atualizado em 2026-09-20:** os cinco bugs abertos foram fechados, e o desempate
> `t.uuid` deixou de ser "correto por semântica, não verificado por teste". O que segue
> em aberto são as regras escritas que o código ainda não executa, e o que está fora do
> motor por fase. O contrato WebSocket do combate agora vive em
> [`../../api/match-combat-ws.md`](../../api/match-combat-ws.md).
>
> **Atualizado em 2026-09-21 (backend-prep-front-combat):** três buracos que bloqueavam a
> Fase 6 do front — nenhuma mensagem movia a peça no tabuleiro, quem entrava/reconectava no
> meio de um combate não tinha snapshot nenhum, e `action_enqueued` chegava vazio — foram
> fechados. Nenhum dos três estava nomeado nesta lista (nasceram de uma auditoria do front,
> não deste inventário); a lista deles, e as três lacunas NOVAS que este trabalho descobriu
> (uma reação de escape não move a peça, a semântica de `Z` em `piece_moved` está em aberto,
> a colisão contra parede — compartilhar slot, bloquear, quebrar — ainda não foi desenhada),
> estão em
> [`../../api/match-combat-ws.md`](../../api/match-combat-ws.md) §10. O catálogo de combate
> por personagem (`GET /charactersheets/{uuid}/combat-catalogue`) também nasceu desta rodada
> — ver [`../../api/character-sheet.md`](../../api/character-sheet.md).

## Bugs que estavam abertos — fechados em 2026-09-20

> **Os cinco desta seção foram fechados.** Ficam registrados porque o *porquê* de cada
> conserto é a parte que não está no diff — e porque cada um deles nomeia uma classe de
> defeito que este motor produz com facilidade.

### ~~A penalidade do aparar está escondida de quem pode aproveitar~~ — fechado

`ProjectResolution` zerava `Payouts` inteiro para terceiros, pela razão certa: a **reserva da
esquiva fechada** revela quanta Evasão foi embutida. Mas o mesmo campo carrega a **penalidade
do aparar**, que nasce `Against: ScopeAnyone()` — e `reacoes.md` é explícito: *"a penalidade de
quem aparou vale contra todo mundo — qualquer um pode aproveitar"*.

O discriminador certo já existia: esconder `Payouts` **só quando o rótulo foi rebaixado** —
a mesma condição que já demota o kind. A reserva é segredo porque a fechada é segredo;
repelir é público e declarado. É isso que o código faz agora.

> Ainda **não há campo de `payouts` no wire**, nos dois caminhos. O conserto é de domínio e de
> persistência; expor o número é decisão de contrato, não descuido de mapeamento.

### ~~`Interact` e `SystemBias` não são persistidos~~ — fechado

`migrations/20260920000000_actions_interact_and_system_bias.sql` acrescenta as duas colunas;
`insertAction` grava, `decodeActionRow` lê de volta, e `deriveActionType` passou a conhecer
`Interact` — **antes de** a linha de `skills`, porque um arrombamento carrega os dois e o que
ele *é* é uma interação.

`Interact` já tinha campo de saída no histórico REST (`ActionResponse.Interact`), que vivia
sempre nulo por falta da coluna; agora funciona. **`SystemBias` continua sem superfície**, e
de propósito: `match-history.md` registra que ele e `RollCheck.Context` são internos do
motor. Persistir sem expor é o estado consistente — o dado deixou de ser *perdido*, e
mostrá-lo é uma decisão de contrato a tomar à parte.

### ~~`ReactionResults` é stub com o campo trocado~~ — **apagado**

Das duas saídas — implementar ou apagar — foi apagar.

Tudo que uma `ReactionResult` poderia carregar já é reportado pelo único caminho que sabe
qual rolagem cada tipo de reação lê: o tipo, o total, o ID próprio, a escada e o veredito de
parada de uma reação **aberta** caem no `CharacterResult` do alvo que a enviou
(`ReactionKind`, `ReactionTotal`, `ReactionID`, `Ladder`, `ReactionStopsAttack`); uma
**anexada e não aberta** é nomeada em `PendingReactions`. Uma segunda lista, chaveada de
outro jeito, seria uma verdade paralela para manter em sincronia com aquelas — e sem leitor.

### ~~Dois erros engolidos em silêncio~~ — fechados

`TurnResolution.Errors` é a superfície que os dois `TODO`s pediam. As faltas são do **motor**,
nunca desfechos de jogo — uma esquiva que falhou não é erro; um alvo que o motor não
classifica é.

| `Kind` | Antes | Agora |
|---|---|---|
| `unknown_target` | `case TargetKindUnknown` vazio | entrada em `Errors` nomeando o alvo |
| `missing_sheet` | `return false` pelado | entrada em `Errors` nomeando a ficha — do **alvo** ou do **ator**, que são casos distintos e agora se distinguem |

`Resolve` continua **total**: sempre devolve uma resolução, e as faltas viajam dentro dela.
Uma colisão com um buraco ainda vale todos os outros números que calculou — a mesma contenção
que `FindMatchHistory` já faz por uma linha ilegível.

`Errors` é **master-only** no wire (`ProjectResolution` o tira de todo mundo mais, como faz
com `PendingReactions`) e **é persistido** em `turns.resolution`: um `missing_sheet` quer
dizer que um alvo não produziu `CharacterResult` nenhum, e um histórico que guardasse o
silêncio leria, um ano depois, como um turno que simplesmente não mirou naquela pessoa.

## Regras escritas que o código não executa

<a id="a-corrente-de-testes--a-maior"></a>

### O que ainda cabe ao mestre na corrente

`skills[]` é legado. A sessão deriva `rollCheck.result`, mas nenhum desfecho usa
esse total. A esquiva e a fuga fechadas usam a entrada `Evasion` pelo nome.

Na [corrente](../../api/match-skill-tests.md#161-o-envio), `tests` declara os testes e
`chain` pode ordenar os passos da ação. Na reação, os testes sempre vêm primeiro.
[`Chain.Walk`](../skill-tests.md#o-walk) passa a margem e aplica o
[patamar do 10](../../../game/testes.md#o-patamar-do-10-quando-o-resto-falha-sozinho).
Se a queda compromete o corpo, o sistema abre a Guarda. O mestre decide se aplica
Caído ou dano de queda.

Em [`lockpick` e `examine`](../../api/match-combat-ws.md#interagir-com-parede-alcance-e-tranca),
o jogador pode incluir um teste na ação. O mestre julga o resultado da interação e,
se o arrombamento deu certo, destranca a passagem.

### `ReboundDamage`

Calculado em `structural_damage.go`, persistido no record, **nunca aplicado ao ator**. Quatro
`TODO`s no mesmo arquivo: aplicar só se for corpo a corpo, subtrair a Defesa do ator, zerar se
for ataque à distância, incluir no broadcast.

### Armadura reduz zero

`ChainState.Reduce` subtrai `armour` — e `turn_resolver.go` declara `const armour = 0`, porque
não existe entidade de armadura nem campo de ficha. **A linha está codificada porque a forma é
o que importa.** Não construa um modelo de armadura para preencher isto.

### `action.Initiative` é órfão

`RoundOrchestrator.ChangeMode` recebe o parâmetro e **ignora**. O assento está reservado para a
regra de jogo que normalmente forçará `Race`; quem troca o regime hoje é o mestre, entre turnos, por
`change_round_mode`.

## Verificação que ficou devendo

| Item | Situação |
|---|---|
| ~~Desempate `t.uuid` na ordenação do histórico~~ | **verificado.** `TestFindMatchHistoryKeepsEachTiedTurnsReactionWithItsOwnTurn` força o empate de `finished_at` com **os dois** turnos carregando reação — e é isso que faltava: com uma reação só, a ordem restante ainda funciona por acaso, que é por que o teste anterior passava dos dois jeitos. Tire `t.uuid` do `ORDER BY` e ele acusa quatro turnos onde há dois |
| Smoke REST ponta a ponta | não existe fixture de seed campanha → cenário → partida → inscrição → início; substituído por três camadas reais mais checagem ao vivo |

## Fora do motor, por fase

| Item | Quando |
|---|---|
| Qualquer tela do fluxo | Fase 6 |
| ~~Rostering de NPC — nada cria um NPC hoje~~ | **resolvido.** PR #73 trouxe o REST (`POST`/`DELETE /matches/{uuid}/npcs`, ver [`../../api/match-npcs.md`](../../api/match-npcs.md)) e o NPC passou a entrar em `charToPlayer` como personagem do mestre. Esta rodada (live-npc-ws) fechou o que sobrava — pôr um NPC no MEIO de uma partida já em andamento — com o verbo de WS `add_npc` (ver [`../../api/match-combat-ws.md`](../../api/match-combat-ws.md) §4). Remoção ao vivo continua fora — nova lacuna em `match-combat-ws.md` §10. |
| Exceção do percept no início de batalha | bloqueada: os subatributos mentais não existem |
| Posturas (condicionam o desconto do escape fechado) | pós-MVP |
| Override do desfecho da cadeia em área | regra de jogo ainda não escrita |
