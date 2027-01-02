# Match / Efeitos de status — Protocolo WebSocket

**Status:** implementado (back, PR 1; rolagens e morte na fase 2; lacunas de contrato de 2026-12-06: recusa por status desconhecido, `characterIds` em `status_effect_exists`, modo `owner`, pontos opcionais, `blockedBy`, `npc_cards`, participantes sem NPC para o jogador e autocontrole; **fase 3 dos testes, PR 1 (2026-12-13):** níveis de desvantagem, o Lento novo, a intensidade, o Preso por personagem ou por coisa, `bringAlong` e `releaseSuggested` — ver [Mudanças da fase 3, PR 1](#mudanças-da-fase-3-pr-1); **fase 3, PR 2 (2026-12-19, contrato escrito antes do código):** a cobrança por round e pelo relógio, `reserve`, a saída do sentido e do Debilitado, os níveis do Lesionado, reaplicar soma, intensidade 0 na edição, o Atordoado pelo dano e a corrente contra um status — ver [Mudanças da fase 3, PR 2](#mudanças-da-fase-3-pr-2)). Contrato de handoff para o front. Cada nome, campo e código
abaixo foi conferido contra `internal/app/game/message.go`, `status_effects.go`, `vitals.go`, `sight.go`,
`internal/domain/statuseffect/` e os testes e2e (`status_effects_e2e_test.go`, `vitals_e2e_test.go`,
`sight_e2e_test.go`, `status_block_e2e_test.go`). **Se achar divergência, o bug é do contrato**:
corrija este arquivo.

Complementa [`match-combat-ws.md`](match-combat-ws.md) (envelope, `error`, `match_full_state`,
`action_queued`, `npc_added`). O desenho e o porquê estão em
[`../match/status-effects.md`](../match/status-effects.md); o spec, em
`docs/superpowers/specs/2026-11-15-status-effects-design.pt-br.md`.

**Servidor:** `cmd/game/` · mesmo socket e mesmo envelope de `match-combat-ws.md` §1.

---

## 1. O que é um efeito de status, para o front

Um **efeito** é uma condição que o mestre põe num personagem da partida (PJ ou NPC): Paralisado,
Preso, Escondido… Cada efeito tem um `id`, um `kind` (tipo), parâmetros próprios do tipo, um
apelido opcional e uma **lista de quem o vê**. O mestre aplica, edita e remove efeitos. O sistema também resolve
as consequências dos testes e as cobranças do relógio, incluindo a [barra de frio](#barra-de-frio).
Só a regra aplica **Morto** (`dead`). O mestre pode desfazer a morte ([§6](#morto-dead)).

O que o servidor **faz** com um efeito já nesta fase:

- **Bloqueia**: o personagem não pode declarar certas ações nem certas reações
  (`blocked_by_status`, [§6](#6-o-que-um-efeito-bloqueia)); a fila e as reações pendentes dele
  são refeitas quando o efeito entra.
- **Avisa o mestre** (`statusNotes` em `action_queued`): domínio inutilizado e conduta imposta.
- **Esconde** (`hidden`): o personagem some do mapa, das barras e dos status de quem não o
  percebeu ([§7](#7-quem-vê-o-quê-lista-e-visão)).

- **Pesa nas rolagens** (fase 2): vantagem/desvantagem, penalidade e falha automática entram nos
  testes que o servidor deriva (acerto, reações, velocidades, `skills[]`) — [§6](#o-que-pesa-nas-rolagens).
- **Mata** (fase 2): o HP abaixo do mínimo da barra, no fechamento do turno, aplica o `dead`
  ([§6](#morto-dead)).

Desde a fase 3, PR 2, também **cobra** a cada round de status: perda de Vida pela intensidade, a Cura
de quem sangra desacordado e as recuperações pelos pontos, com testes automáticos — ver
[Mudanças da fase 3, PR 2](#mudanças-da-fase-3-pr-2).
`points` (a intensidade de Paralisado, Atônito e Atordoado) é **opcional**: ausente = não definida,
o status não se recupera sozinho e segue bloqueando até o mestre definir (edit) ou tirar.
Lista completa em [§10](#10-o-que-ainda-não-existe).

## 2. Índice

**Cliente → servidor — todas são só do mestre** (`forbidden` para os demais)

| Mensagem | O que faz |
|---|---|
| [`set_vital_viewers`](#set_vital_viewers) | define quem acompanha as barras de uma ficha ou de todos os PJs |
| [`adjust_status_bar`](#adjust_status_bar) | retira, soma ou define Vida, Stamina ou Aura na ficha |
| [`apply_status_effect`](#apply_status_effect) | aplica um efeito a um ou mais personagens (tudo ou nada) |
| [`edit_status_effect`](#edit_status_effect) | troca parâmetros, apelido e/ou lista de quem vê de um efeito |
| [`remove_status_effect`](#remove_status_effect) | tira um efeito (aplicado no mesmo turno aberto: desfaz); no `dead`, aceita `hp` |
| [`relink_status_effect`](#relink_status_effect) | troca a âncora (`actionId`) das mudanças de um efeito no turno aberto |

**Servidor → cliente**

| Mensagem | Destino |
|---|---|
| [`character_vitals_updated`](#character_vitals_updated) e [`match_full_state.vitals`](#barras-da-ficha-no-mapa) | mestre, dono e terceiros com permissão e visão |
| [`vital_viewers_updated`](#set_vital_viewers) e `match_full_state.vitalViewers` | só o mestre |
| [`status_effects_updated`](#8-status_effects_updated) | **por destinatário**: o mestre sempre; cada jogador só dos personagens que enxerga e só do que a lista dele inclui |
| `match_full_state.statusEffects` | quem conecta/reconecta — ver [§9](#9-reconexão) |
| [`action_queued.statusNotes`](#statusnotes-em-action_queued) | só o mestre |
| [`action_cancelled`](#action_cancelled-disparado-por-status) | o mestre + o dono da ação, quando um status derruba uma ação da fila; leva `blockedBy` (o status que derrubou, filtrado por quem vê) |
| [`action_restored`](#action_restored) | o mestre + o dono da ação, quando o desfazer no turno a devolve à fila |
| [`reaction_restored`](#reaction_restored) | o mestre (+ o dono do reator, se a reação é dele — não sentada — e ele via o efeito), quando o desfazer no turno devolve uma reação trocada |
| [`error` `blocked_by_status`](#blocked_by_status) | quem tentou agir ou reagir |

Também mudaram (detalhe em `match-combat-ws.md`): `npc_added` agora vai **só ao mestre**;
`bars_updated` e `match_full_state.bars` agora são **por jogador** (só os personagens que ele
enxerga); `resolution_updated.pendingReactions[].kind` pode ser `"nothing"` com `seated: true`.

Todo comando do mestre **sem sessão viva** (partida em lobby) responde `match_not_started`.

## 3. Valores (enums)

Todos os valores do fio são camelCase em inglês. **Os nomes em português são do front**; o
servidor nunca os manda como valor — só dentro do texto das recusas (`blocked_by_status`,
`restore_refused`), que é para mostrar, não para ler.

### `kind`

| `kind` | Nome na mesa (PT) | Padrão de quem vê (sem lista) |
|---|---|---|
| `paralyzed` | Paralisado | escondido |
| `stupefied` | Atônito | escondido |
| `stunned` | Atordoado | **público** |
| `unconscious` | Inconsciente | **público** |
| `restrained` | Preso | **público** |
| `injured` | Lesionado | escondido |
| `slowed` | Lento | escondido |
| `sense` | Sentido afetado (ver `sense`) | escondido |
| `weakened` | Debilitado (ver `aptitude`) | escondido |
| `bleeding` | Sangrando | escondido |
| `burning` | Queimando | **público** |
| `freezing` | Congelando | escondido |
| `poisoned` | Envenenado | escondido |
| `asphyxiating` | Asfixiando | **público** |
| `prone` | Caído | **público** |
| `airborne` | No ar | **público** |
| `openGuard` | Guarda aberta | **público** |
| `compelled` | Compelido | escondido |
| `controlled` | Controlado | escondido |
| `hidden` | Escondido | escondido (é a presença do personagem — ver [§7](#hidden-escondido)) |
| `dead` | Morto | **público** (contém o Inconsciente; só a regra o aplica — ver [§6](#morto-dead)) |

### Variantes

| Campo | Valores | Nomes na mesa (PT) |
|---|---|---|
| `sense` (só com `kind: "sense"`) | `vision` · `hearing` · `smell` · `tact` · `taste` | Visão · Audição · Olfato · Tato · Paladar |
| `aptitude` (só com `kind: "weakened"`) | `physical` · `mental` · `spiritual` | **Corpo debilitado** · **Mente debilitada** · **Espírito debilitado** |
| `params.level` (sentido) | `impaired` · `nullified` | Visão **prejudicada** / **anulada** (e o mesmo para os outros sentidos: "Audição prejudicada", "Olfato anulado"…) |
| `params.faces[]` (Tato) | `touch` · `balance` · `preemption` | toque · equilíbrio · preempção |
| `domains[]`, `injuries` (chaves) | `attack` · `defense` · `movement` · `dodge` | ataque · defesa · movimento · esquiva |
| `injuries` (valores) | `hurt` · `disabled` | machucado (desvantagem) · inutilizado |

`kind` e variante são a **identidade** do efeito: um personagem tem no máximo um efeito por
`(kind, variante)` — um por sentido, um por aptidão. [Reaplicar soma](#reaplicar-soma) em `bleeding`,
`burning`, `poisoned` e `stunned`. Nos demais tipos, reaplicar dá `status_effect_exists`.

### Sugestões de apelido (copy do front)

O apelido (`alias`) é texto livre, até 60 caracteres, mostrado à mesa junto do status. Tem peso
narrativo, não mecânico: o servidor não o interpreta. Sugestões por status (spec §8), para o
front oferecer:

> Visão — Cego, Ofuscado · Audição — Surdo, Zumbido · Tato
> (equilíbrio) — Tonto, Vertigem · Tato (toque) — Dormente · Corpo debilitado — Enjoado, Febril,
> Fraco · Mente debilitada — Abalado, Confuso · Espírito debilitado — Aura abalada, Desanimado · Paralisado — Em choque,
> Travado · Atônito — Em pânico, Horrorizado · Preso — Agarrado, Amarrado, Soterrado, Pendurado ·
> Compelido — Amedrontado, Hipnotizado, Em fúria (sem "Enfeitiçado": não há feitiço no mundo
> hunter) · Escondido — Furtivo, Emboscado · Guarda aberta — Desprevenido, Surpreso ·
> Queimando — Em chamas · Asfixiando — Afogando, Estrangulado · Lesionado — livre ("braço quebrado").

Não há endpoint de catálogo: nomes em português e sugestões vivem no front.

## 4. Parâmetros por tipo

`params` é um objeto; **só os campos do tipo entram**. Um campo que o tipo não tem, mesmo com
valor neutro, é recusado (`status_effect_invalid`). Na resposta (`status_effects_updated`,
`match_full_state`) o servidor devolve só os campos do tipo, **com os padrões já aplicados**.

| `kind` | Campos de `params` | Obrigatório? | Padrão / regra |
|---|---|---|---|
| `paralyzed` | `domains` (lista), `points` (int) | não | `domains` vazio/ausente = **os quatro**; subconjunto permitido; sem repetição; sai sempre na ordem `attack, defense, movement, dodge`. `points`: ausente = **não definida** (o status não se recupera sozinho e segue bloqueando até o mestre definir via edit ou tirar); presente ≥ 1. |
| `stupefied` | `points` | não | ausente = **não definida** (não se recupera sozinho; segue bloqueando até o mestre definir via edit ou tirar); presente ≥ 1 |
| `stunned` | `points` | não | ausente = **não definida** (não se recupera sozinho; segue bloqueando até o mestre definir via edit ou tirar); presente ≥ 1 |
| `injured` | `injuries` (mapa `domínio → hurt\|disabled`), `injuryLevels` | `injuries` sim | ao menos um domínio. `disabled` pesa no mínimo 3 níveis e avisa o mestre. `injuryLevels` (níveis por parte): [fase 3, PR 2](#parâmetros-novos-e-mudados) |
| `slowed` | `disadvantage` (int, níveis) | não | padrão **1**; de 1 a 10. **Não aceita mais `penalty`** |
| `sense` | `level`, `disadvantage`, `penalty`, `faces`, `exit`, `points`, `recoveryTest` | `level` sim; `faces` só no Tato | veja abaixo; a saída: [fase 3, PR 2](#a-saída-do-sentido-e-do-debilitado-exit) |
| `weakened` | `disadvantage`, `penalty`, `exit`, `points`, `recoveryTest` | — | veja abaixo; a saída: [fase 3, PR 2](#a-saída-do-sentido-e-do-debilitado-exit) |
| `freezing` | `intensity`, `cold` | sim | Escolher frio de 1 a 5, Nen ou aquecimento. Ver [barra de frio](#barra-de-frio). |
| `bleeding` `burning` `poisoned` | `intensity` (int), `reserve` (só leitura) | não | padrão **10**; ≥ 1 (na edição, ≥ 0, ver [fase 3, PR 2](#editar-para-intensidade-0-e-tirar)). Substitui o `hpPerRound` (que valia 1 por padrão): 10 de intensidade = 1 de Vida por round |
| `restrained` | `by`, `holderId`, `difficulty`, `difficultyDisplayMode` | `holderId` só com `by: "character"` | veja [Preso](#preso-restrained) abaixo |
| `compelled` | `conduct` (texto), `irresistible` (bool) | `conduct` sim | `conduct` 1–255 caracteres depois de aparado; `irresistible` padrão `false` |
| `controlled` | `controllerId` (uuid) | não | se vier: personagem **da sessão**; pode ser o próprio alvo — controlar a si mesmo |
| `unconscious` `prone` `airborne` `openGuard` `asphyxiating` `hidden` `dead` | — (nenhum) | — | enviar `params: {}`; qualquer campo é recusado |

**`sense`.** O envio exige `sense` no corpo do comando (não em `params`).

- `level: "impaired"` (prejudicado): `disadvantage` (**níveis**, inteiro de 0 a 10, padrão **1**) e
  `penalty` (≥ 0, padrão 0). Ao menos um dos dois precisa valer algo: `disadvantage: 0` com
  `penalty` 0/ausente é recusado.
- `level: "nullified"` (anulado): **nenhum dos dois pode ser enviado — nem `0`**.
  Um sentido anulado recusa `disadvantage`/`penalty` mesmo quando mandados "neutros": omita-os.
  Na saída também não vêm.
- `faces`: **só com `sense: "tact"`**, obrigatório, subconjunto não vazio de
  `touch`/`balance`/`preemption`, sem repetição, sai na ordem `touch, balance, preemption`. Em
  outro sentido, `faces` é recusado.

**`weakened`.** O envio exige `aptitude`. `disadvantage` (níveis, 0 a 10, padrão **1**) e
`penalty` (≥ 0): ao menos um dos dois precisa valer algo. Não existe "debilitado anulado".

**Níveis de desvantagem (`disadvantage`).** Desde a fase 3 é um **inteiro**: quantos níveis de
desvantagem o status dá, de 1 a 10 (o limite de um teste); cada nível é um dado a mais
([§6](#o-que-pesa-nas-rolagens)). Vale para o sentido prejudicado, o Debilitado e o Lento; nos dois
primeiros, `0` = só a penalidade. **`true`/`false` não existem mais**: um `bool` é recusado com
`invalid_payload`. O **Lesionado** usa [`injuryLevels` por parte](#parâmetros-novos-e-mudados).

### Preso (`restrained`)

| Campo | Tipo | Regra |
|---|---|---|
| `by` | `"character"` \| `"thing"` | **preso por** um personagem (um agarrão) ou por uma coisa (rede, escombros, fios, correntes). Padrão `"thing"`. Os Presos aplicados antes da fase 3 voltam como `"thing"`, sem CD. |
| `holderId` | uuid | **quem segura**. Obrigatório com `by: "character"`, recusado com `"thing"`. Personagem **da sessão** (PJ ou NPC) e **não** o próprio preso. |
| `difficulty` | entrada: `{ "value": int }` **ou** `{ "dice": [lados…] }` | **a CD da coisa** (só com `"thing"`; recusada com `"character"`). Opcional: ausente = **não definida** (o mestre a dá depois, editando). `value` de 0 a 999; `dice` com 1 a 10 dados de lados 4, 6, 8, 10, 12 ou 20 — o servidor **rola uma vez**, na hora em que o mestre a define (aplicar ou editar), e o número fica até ele editar. Os dois juntos, ou `{}`, são recusados. Mesmo formato da CD do pedido de teste ([`match-skill-tests.md`](match-skill-tests.md#request_skill_test)). |
| `difficultyDisplayMode` | `"explicit"` \| `"afterRoll"` \| `"hidden"` | **quem vê a CD** (só com `"thing"`). Padrão `"afterRoll"`. A CD **não** segue a regra "quem vê o status vê o número": ver abaixo. |

**A CD não desce com as tentativas.** Ela é fixa; o que a muda é o mundo (alguém cortando a corda,
alguém somando força), e por enquanto só o mestre, editando. Na edição, `params` substitui o
conjunto inteiro (como em todo efeito): reenvie `{ "value": <a CD de agora> }` para mantê-la;
`{ "dice": […] }` rola de novo; sem `difficulty`, ela volta a não definida.

**Na saída**, o **mestre** recebe `difficulty: { value, dice?, rolled? }` (`dice` = os lados e
`rolled` = as faces que caíram, só numa CD rolada — segredo do mestre) e `difficultyDisplayMode`.
O **jogador** recebe só `difficulty: { value }`, e **só** no modo `"explicit"`; nos modos
`"afterRoll"` e `"hidden"` ele não recebe a CD (no `"afterRoll"`, a CD aparece no teste da tentativa de
sair, depois da rolagem — o teste da corrente contra o Preso, `against`, desde a
[fase 3, PR 2](match-skill-tests.md#a-corrente-contra-um-status-against)), e nunca recebe `dice`, `rolled` nem `difficultyDisplayMode`.
O histórico (`GET /history`) faz o mesmo corte.

**Quem segura escondido não sai**, como o controlador: para um jogador que não percebe quem segura
(Escondido para ele), o Preso chega **sem `holderId`**. O mestre sempre o recebe. No [histórico](match-history.md#saída-do-agarrão-e-soltura),
os eventos automáticos e manuais omitem `holderId` para quem não percebia
quem segurava no instante da mudança, salvo o próprio dono ou revelação que
cubra essa referência. A mesma proteção vale para `controllerId` e para os cards.

**O aviso "Soltar"** é o campo `releaseSuggested` do efeito (só o mestre) — ver
[§8](#8-status_effects_updated).

**Sobre `controlled`:** `controllerId` aponta um personagem (de jogador ou NPC); a UI para
escolher quem controla é do front.

**O controlador que o jogador não percebe não sai** (decisão do dono, 2026-12-06): para um
jogador para quem o controlador está Escondido, o `controlled` chega **sem `params.controllerId`**
(`params: {}`) em `status_effects_updated` e em `match_full_state.statusEffects` — ele só sabe
que está sendo controlado ("Você está sendo controlado."). Quando passa a perceber o controlador
(o Escondido sai ou a lista o inclui), a lista chega de novo, com o `controllerId`, e o
[`npc_cards`](match-combat-ws.md#npc_cards) do controlador NPC vem antes dela; com o id e o nome,
"Você está sendo controlado por Fulano." O mestre sempre recebe o `controllerId`. O histórico
(`GET /history`) aplica a percepção do instante da mudança, conforme `match-history.md`.

**Sobre os padrões de `params` na entrada de edição:** `edit_status_effect.params` **substitui o
conjunto inteiro** (não é um merge) e é normalizado do mesmo jeito: reenvie os campos
obrigatórios.

**Campos desconhecidos são ignorados**, não recusados: um `hpPerRound` mandado por um front antigo
não chega a lugar nenhum e a intensidade fica no padrão (10).

## 5. Cliente → servidor

### `apply_status_effect`

**Quem:** só o mestre. Aplica **o mesmo efeito** a um ou mais personagens. **Tudo ou nada**: se
qualquer personagem recusa, nenhum recebe.

```json
{
  "type": "apply_status_effect",
  "payload": {
    "characterIds": ["22222222-2222-4222-8222-222222222222"],
    "kind": "paralyzed",
    "params": { "domains": ["movement", "dodge"], "points": 5 },
    "alias": "Em choque",
    "visibility": { "mode": "players", "playerIds": ["99999999-9999-4999-8999-999999999999"] }
  }
}
```

| Campo | Tipo | Obrigatório | Notas |
|---|---|---|---|
| `characterIds` | uuid[] | sim | ids de **ficha** (`CharacterID`, o mesmo das peças e de `bars.characters`). Não vazio, sem repetição, sem uuid nulo. |
| `kind` | string | sim | [§3](#kind). Desconhecido → `status_effect_invalid`. |
| `sense` | string | só em `sense` | [§3](#variantes). Em outro `kind`, recusado. |
| `aptitude` | string | só em `weakened` | idem |
| `params` | objeto | sim (pode ser `{}`) | [§4](#4-parâmetros-por-tipo) |
| `alias` | string | não | até 60 caracteres depois de aparado. `""` limpa o apelido. Na [soma](#reaplicar-soma), omitir mantém o de cada personagem. |
| `visibility` | objeto | não | se ausente, usa o padrão do tipo na criação e mantém a lista de cada personagem na [soma](#reaplicar-soma). `{"mode":"owner"}` inclui o mestre e o dono do personagem. Ver [§7](#visibilidade-lista-de-quem-vê). |
| `actionId` | uuid | não | a action a que esta mudança pertence, no histórico: a **ação do turno aberto** ou **uma reação dele** (anexada, aberta ou sentada). Ausente = do turno (ou do round) como um todo. Sem turno aberto, ou um id que não é dele → `status_effect_invalid`. Os três comandos aceitam o mesmo campo. |
| `bringAlong` | objeto `kind → bool` | não | o que este status **traz junto** ("traz junto", abaixo). Ausente = traz tudo. `{"prone": false}` = não trazer o Caído. Só valem chaves que esse `kind` traz (hoje só `unconscious` traz `prone`); qualquer outra → `status_effect_invalid` (`Esse efeito não traz <estado>.`; uma chave que não é tipo nenhum sai como `Esse efeito não existe.`). |

**Traz junto — Inconsciente traz Caído.** Aplicar `unconscious` num personagem que ainda
não tem `prone` aplica também um `prone` (parâmetros, apelido e lista padrão), **a não ser que o
mestre mande `bringAlong: {"prone": false}`** (a tela mostra "o Caído vem junto", já marcado, e o
mestre desmarca). O mestre pode também remover o Caído depois e manter só o Inconsciente (remover
um não remove o outro). Os dois chegam em `status_effects_updated`; nenhuma mensagem separada
anuncia o segundo.

**O que mais acontece** ([§6](#6-o-que-um-efeito-bloqueia)): cada ação pendente do personagem que
o conjunto novo recusa sai da fila (`action_cancelled`); uma reação **não aberta** que ele não
pode mais dar é refeita.

**Dispara:** [`status_effects_updated`](#8-status_effects_updated) para quem vê.

**Erros:**

| `code` | Quando |
|---|---|
| `forbidden` | quem enviou não é o mestre |
| `match_not_started` | lobby, sem sessão |
| `match_already_ended` | partida encerrada |
| `invalid_payload` | JSON do `payload` malformado; `characterIds` vazio, com id nulo ou repetido; `sense`, `aptitude`, `level`, `faces[]`, `domains[]`, `injuries` (domínio ou nível) desconhecidos; `visibility.mode` desconhecido; **`visibility.playerIds` com `mode` diferente de `"players"`** |
| `unknown_character` | um id não é ficha da sessão |
| `status_effect_invalid` | `kind` desconhecido; **`kind: "dead"`** (`O Morto entra só pela regra.`); parâmetro ausente, fora da faixa ou **estranho ao tipo**; `sense` anulado com `disadvantage`/`penalty` (mesmo `false`/`0`); `controllerId` fora da partida; `alias` longo; `visibility.playerIds` com o mestre, alguém fora da partida, repetido ou uuid nulo; `actionId` sem turno aberto ou fora dele |
| `status_effect_exists` | um ou mais personagens já têm o `(kind, variante)` e o tipo não [soma](#reaplicar-soma). O `error` traz **`characterIds`**: todos os personagens do lote que já têm o `(kind, variante)`, na ordem do lote (a frase não muda). Qualquer outra recusa (controlador inválido, personagem desconhecido…) vence e para na primeira; o `error` dela não traz `characterIds` |
| `game_error` | `"status effects are not available"` (servidor sem o caso de uso) e qualquer outra falha |

### `edit_status_effect`

**Quem:** só o mestre. Edita um efeito **existente**; o `kind`, o `sense` e o `aptitude` não
mudam (remova e aplique outro).

```json
{
  "type": "edit_status_effect",
  "payload": {
    "statusEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
    "params": { "domains": ["movement", "dodge"], "points": 3 },
    "alias": "",
    "visibility": { "mode": "default" }
  }
}
```

| Campo | Notas |
|---|---|
| `statusEffectId` | obrigatório (uuid não nulo; o servidor acha o personagem sozinho) |
| `params` | **ausente = intocado; presente = substitui todos** (normalizado como na aplicação: reenvie o que é obrigatório). ⚠️ Campos com padrão voltam ao padrão se omitidos: um `paralyzed` editado só com `points` volta a travar os **quatro** domínios; por isso o exemplo reenvia `domains`. Omitir `points` também o deixa **não definido** (não é recusado). |
| `alias` | ausente = intocado; `""` limpa |
| `visibility` | ausente = intocada; `{"mode":"default"}` volta ao padrão do tipo |
| `actionId` | opcional; mesma regra de `apply_status_effect` |

**Dispara:** `status_effects_updated` (lista inteira nova) para quem vê. Editar a lista de um
`hidden` re-avalia a peça, as barras e os status ([§7](#hidden-escondido)). Edição também refaz
a fila e as reações pendentes pelas mesmas regras da aplicação ([§6](#6-o-que-um-efeito-bloqueia)).

**Erros:** os de `apply_status_effect` que se aplicam, mais `status_effect_not_found` (nenhum
efeito com esse id).

### `remove_status_effect`

```json
{ "type": "remove_status_effect", "payload": { "statusEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" } }
```

`actionId` é opcional, com a mesma regra de `apply_status_effect`. `hp` (int, opcional) só vale
ao tirar o **Morto** — ver [Desfazer a morte](#desfazer-a-morte-remove_status_effect-com-hp), abaixo.
`restoreCancelledActions`
(bool, opcional, ausente = `false`) pede que o que o efeito tirou volte — as ações da fila que ele
cancelou **e** as reações não abertas que ele trocou no turno — só vale no desfazer no turno
(abaixo).

```json
{ "type": "remove_status_effect", "payload": { "statusEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "restoreCancelledActions": true } }
```

**Dispara:** `status_effects_updated` com a lista sem o efeito (vazia se era o único). Remover
nunca recusa nada novo; reações sentadas como `nothing` por causa do efeito **voltam à padrão
inteira**.

**Desfazer no turno.** Remover, com o turno aberto, um efeito **aplicado nesse mesmo turno**
desfaz a aplicação enquanto ela estiver pendente. Nesse caso nada desse efeito é gravado no fechamento (nem a aplicação, nem edições, nem
evento `removed` no histórico). Ao vivo é uma remoção como as outras. As ações da fila que o
efeito já derrubou **continuam canceladas** (e as reações que ele trocou continuam trocadas), a
não ser que o mestre peça a volta delas.
Se o relógio já cobrou esse efeito durante o turno, o evento original fica no histórico e a
remoção é gravada no fechamento. Isso vale inclusive para a fração de um intervalo de frio.
Qualquer outra remoção (efeito de antes do turno, ou sem turno aberto) é uma remoção normal,
gravada (com o turno aberto, no fechamento dele). Depois do fechamento não há volta.

**Devolver as ações (`restoreCancelledActions: true`).** Só no desfazer no turno: as ações que
**este** efeito tirou da fila neste turno (as que o mestre vê em `cancelledActionIds`, [§8](#8-status_effects_updated))
voltam **para o mesmo lugar da fila** (a ordem de chegada delas, que desempata a fila: empates
incluídos, contra as que chegaram antes e depois — também depois do cancelamento), com o **mesmo
id**, os mesmos dados já rolados, as **edições do mestre** que o cancelamento tinha descartado
(condições; `damageSkill` só existe em linhas antigas, de quando o mestre podia trocar a perícia do dano (Fase 8 até 2026-11-27); hoje é ignorada) e as **velocidades exatamente como estavam no instante antes do
cancelamento** — a editada pelo mestre inclusive. Não são derivadas de novo: um turno que fechou
desde o enqueue pode ter mudado os modificadores do personagem, e a ação voltaria noutro lugar.
A exceção é o que mudou **entre o cancelamento e o desfazer**: se outro status do personagem entrou,
saiu ou foi editado, ou se um modificador do duelo dele mudou, a velocidade é refeita com os mesmos dados. O servidor **revalida** cada uma contra o estado
de agora e recusa, com motivo, a que não cabe mais: outro status ainda a recusa; uma ação com
esse id já está na fila; o personagem saiu da partida; a cadeia de movimentos não está como
estava no cancelamento — um movimento que se apoiava numa base ainda na fila volta só se essa
base continua na fila e é o fim da cadeia; um que era cabeça (de fato, ou porque a base já
tinha saído da fila antes do status, aberta ou consumida) volta só se o personagem não tem outro
movimento pendente. Nunca volta meia cadeia. Uma devolvida some do registro de canceladas:
**nada dela é gravado** em `cancelled_actions` no fechamento.

Quando a recusa é porque **outro status aplicado neste mesmo turno** ainda a recusa, a ação passa
para o `cancelledActionIds` desse outro efeito: desfazer os dois a devolve, em qualquer ordem. Um
movimento empilhado numa base recusada assim segue a base (passa para o mesmo efeito), e a cadeia
volta inteira.
Recusada por um status de antes do turno, ela fica cancelada; a mensagem nomeia o tipo que
recusa.

**A vez depois de uma finta.** Um status que cancela a continuação, ou que impede o autor de agir,
interrompe a sequência da [finta](match-combat-ws.md#finta). Com a flag, ela volta junto: a mesma
vez, a mesma margem e a mesma Guarda particular. Vale também quando nenhuma ação foi cancelada, porque
a continuação ainda não tinha sido declarada. Nesse caso `cancelledActionIds` vem vazio; envie a flag
ao desfazer um status posto por engano em quem está com uma finta aberta. A sequência não volta se
outro turno abriu, se a batalha acabou ou se o autor gastou a barra de ação numa reação.

Fora da janela do desfazer (efeito de antes do turno, sem turno aberto, depois do fechamento) a
flag é **ignorada** sem erro: não há o que devolver. Sem a flag, as ações continuam canceladas e
o registro de devolução do efeito é descartado.

**Devolver as reações trocadas (o mesmo `restoreCancelledActions: true`).** Uma reação **não
aberta** do personagem que **este** efeito tirou do turno aberto ([§6](#o-que-o-efeito-refaz-nas-pendências),
item 2 — as que o mestre vê em `swappedReactionIds`, [§8](#8-status_effects_updated)) volta
**exatamente como estava**: o **mesmo id** (`reactionId`), os mesmos dados já rolados, as mesmas
velocidades e `consumedActionIds`, o mesmo lugar entre as reações do turno, sentada ou não, com a
escolha de pouso e as edições do mestre — nunca rolada de novo. Ela entra no lugar da sentada que
está lá (padrão ou `nothing`), que sai; a âncora (`actionId`) que tinha seguido a reação para a
sentada **volta com ela**. O servidor **revalida** e recusa, com motivo: o turno dela não é mais
o aberto; o reator saiu da partida ou não é mais alvo da ação do turno; outro status ainda a
recusa; o reator **mandou outra reação** depois (a nova fica: é a última palavra dele); o mestre
já **abriu** a reação que ficou no lugar. Recusada por outro status aplicado neste mesmo turno, ela
passa para o `swappedReactionIds` dele, como as ações. **A barra:** a reação cobrou na chegada e o
status nunca devolveu essa cobrança; com a mesma reação de volta, a barra volta a ser coerente.
Recusada (ou sem a flag), a reação fica fora do turno e a cobrança fica.

**Dispara (devolvidas)**, por ação, na ordem da fila: [`action_restored`](#action_restored) ao
**mestre** e ao **dono** (ação de NPC: só ao mestre), e, ao mestre, logo depois, o `action_queued`
de sempre (a entrada na fila, com `statusNotes`). Se houver corrente, o mestre
recebe a prévia em `action_chain_updated` após `action_queued`. Depois, `bars_updated` e, se o personagem tem
reação no turno aberto, `resolution_updated` ao mestre. **Não** vem `action_enqueued`: ele é o
ack de um envio do cliente, casado pela ordem dos envios, e um ack sem pedido cairia no envio
errado. Por reação devolvida: [`reaction_restored`](#reaction_restored), a prévia em
`action_chain_updated` para o mestre se houver corrente e o `resolution_updated`
do mestre (a reação pendente volta a ser ela, `seated: false` se era do jogador).

#### Desfazer a morte (`remove_status_effect` com `hp`)

Remover o `dead` é o **desfazer do mestre** (o Morto não tem saída própria: nada o tira sozinho).
O personagem volta com o HP que o mestre disser:

```json
{ "type": "remove_status_effect", "payload": { "statusEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "hp": 5 } }
```

| `hp` | Resultado |
|---|---|
| ausente | o HP volta ao **mínimo** da barra (o máximo negativo, ex.: −40) **só se estiver abaixo dele**; senão fica como está. Nunca rebaixa. |
| inteiro | o HP vira esse valor, que precisa estar em `[mínimo, máximo]` da barra de vida do personagem. Igual ao HP de agora: não é mudança (nada gravado nem avisado). |

- **Só no `dead`.** `hp` em qualquer outro tipo é `status_effect_invalid`.
- **Dispara**, além do `status_effects_updated` da remoção, um
  [`character_hp_changed`](match-combat-ws.md#character_hp_changed) a quem vê a barra **quando o
  HP mudou**, com `hpChange` **positivo** (`HP de agora − HP de antes`: voltar de −40 para 5 manda
  `hpChange: 45`). Com um turno aberto, o `resolution_updated` do mestre é refeito (`dies` depende do
  HP).
- **Gravação.** Fora de turno, o HP é gravado **na mesma transação** da remoção do status. Dentro de um
  turno aberto, vai junto do fechamento dele, como qualquer ficha que o fechamento escreve. Uma
  gravação que falha deixa as duas coisas (status e HP) pendentes juntas.
- **A marca de morte da ficha** (`deadAt`, em [`character-sheet.md`](character-sheet.md)) **não** é
  tocada aqui: só o fim da partida a põe ou a limpa ([§6](#morto-dead)).

**Erros** (todos `status_effect_invalid`, só o mestre vê): `Só a remoção do Morto aceita HP.`;
`O HP precisa ficar entre <mínimo> e <máximo>.`; `Esta ficha não tem barra de vida.` (defensivo:
uma ficha real sempre tem).

### `action_restored`

**Direção:** servidor → cliente. **Destino:** o mestre e o dono da ação (NPC: só o mestre).

```json
{ "type": "action_restored", "payload": {
  "actionId": "33333333-3333-4333-8333-333333333333",
  "action": { "uuid": "33333333-3333-4333-8333-333333333333", "actorId": "…", "targetId": ["…"], "speed": { "bar": 0, "rollCheck": { "skillName": "Legerity" } }, "attack": { "weapon": "Sword", "hit": { "skillName": "Accuracy" } } },
  "beforeActionId": "44444444-4444-4444-8444-444444444444"
} }
```

| Campo | |
|---|---|
| `actionId` | o **mesmo** id de antes do cancelamento (o do `action_cancelled`) |
| `action` | a ação como o destinatário a vê: o mestre em `Full` (como `action_queued.action`), o dono no corte do `ownQueue` (`Declaration`: sem dados nem velocidades) |
| `chain` | só ao dono, se declarou corrente. Igual a `ownQueue[].chain`, sem resultados nem edições do mestre |
| `beforeActionId` | omitido = ela vai para o fim; senão, a ação **que o destinatário já conhece na fila** (o mestre: qualquer uma; o dono: as dele) diante da qual ela voltou — o lugar dela, que desempata a fila. As outras devolvidas do mesmo comando não contam (ainda não chegaram) |

As devolvidas de um comando chegam **na ordem da fila**; o cliente põe cada uma de volta na
fila/`ownQueue` diante de `beforeActionId` (ou no fim), uma a uma, e todas caem no lugar. Para o mestre, o `action_queued`
que vem logo depois tem o mesmo `actionId` e só a redescreve (substitui no lugar).
Se havia uma escolha explícita sobre Escondido, segue também
[`hidden_attack_policy_updated`](match-combat-ws.md#set_hidden_attack_policy) só para o mestre.
O jogador nunca recebe essa edição.

### `reaction_restored`

**Direção:** servidor → cliente. **Destino:** o mestre; e o dono do reator **só quando a reação é
uma que ele mandou e o efeito desfeito era visível a ele** (a troca também só chegou a ele por
esse efeito — um efeito que ele não via não é anunciado pela volta da reação). Uma reação
**sentada** pela sessão que volta (a padrão que o status tinha trocado por `nothing`) vai **só ao
mestre**: ela nunca está em `ownReactions` (não é resposta que o dono deu). Reação de NPC: só o
mestre. A mesa nunca recebe.

```json
{ "type": "reaction_restored", "payload": {
  "turnId": "11111111-1111-4111-8111-111111111111",
  "reactionId": "55555555-5555-4555-8555-555555555555",
  "actorId": "66666666-6666-4666-8666-666666666666",
  "reactionKind": "dodge",
  "consumedActionIds": [],
  "replacedReactionId": "77777777-7777-4777-8777-777777777777"
} }
```

| Campo | |
|---|---|
| `turnId` | o turno aberto |
| `reactToId` | o golpe ao qual essa reação responde, quando visível |
| `reactionId` | o **mesmo** id de antes da troca (o do `reaction_attached` dela) |
| `actorId` | o reator (ficha) |
| `reactionKind` | o tipo verdadeiro (como em `ownReactions[]`) |
| `consumedActionIds` | sempre lista: o que ela consumiu na chegada (nada é consumido de novo) |
| `chain` | só ao dono que recebe a restauração, se declarou corrente. Igual a `ownReactions[].chain`, sem resultados nem edições do mestre |
| `replacedReactionId` | **só o mestre**: a sentada que saiu do lugar dela |

**Não é `reaction_attached`.** O front casa o `reaction_attached` com o envio pendente
(`status === "sending"`) do mesmo personagem e golpe; um sem pedido cairia num envio em andamento. Ao
receber `reaction_restored`, o cliente do dono põe (ou mantém) a entrada em `ownReactions` com
esse `reactionId` e a declaração `chain`, quando presente, como `attached`; o do mestre só registra (a fonte do que está pendente é o
`resolution_updated` que vem logo depois). Mesma forma de `ownReactions[]` (sem `opened`: uma
devolvida nunca foi aberta).

**Dispara (recusadas)**, por ação ou reação, **só ao mestre**: `error` com
`code: "restore_refused"` e a mensagem `A ação não voltou: <motivo>.` (ex.: `A ação não voltou: Gon não pode agir porque está atordoado.`) ou `A reação não voltou: <motivo>.` (ex.: `A reação não voltou: Gon mandou outra reação depois.`). O motivo é uma oração sem ponto final. A ação
recusada continua cancelada (gravada no fechamento); a reação recusada continua fora do turno.

**Erros:** `forbidden` · `match_not_started` · `match_already_ended` · `invalid_payload`
(`statusEffectId` ausente ou nulo) · `status_effect_not_found` · `status_effect_invalid` (`actionId`
sem turno aberto ou fora dele).

### `relink_status_effect`

```json
{ "type": "relink_status_effect", "payload": { "statusEffectId": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "actionId": "33333333-3333-4333-8333-333333333333" } }
```

Só o mestre, só com turno aberto. Troca a âncora de **toda** mudança desse efeito ainda pendente
no turno aberto: `actionId` = a ação do turno ou uma reação dele; `null` (ou ausente) = a
mudança é do turno, sem âncora. Depois do fechamento o histórico é definitivo.

A âncora também **segue sozinha**: quando a reação sentada de um personagem é substituída pela
que ele mandou (ou refeita por um status), o que estava preso à sentada passa para a nova; quando
a sentada sai sem substituta (o mestre trocou os alvos), passa para a ação do turno.

**Dispara:** `status_effects_updated` do personagem **ao mestre**, com o `turnActionId` novo
(ver [§8](#8-status_effects_updated)) — sempre, mesmo sem mudança.

**Erros:** `forbidden` · `match_not_started` · `invalid_payload` (`statusEffectId` ausente ou
nulo) · `status_effect_invalid` (sem turno aberto; `actionId` que não é do turno aberto) ·
`status_effect_not_found` (o efeito não tem mudança neste turno).

## 6. O que um efeito bloqueia

Um efeito é composto de peças. Valem estas (as demais só são guardadas — [§10](#10-o-que-ainda-não-existe)). As peças que **pesam em dados** estão em [O que pesa nas rolagens](#o-que-pesa-nas-rolagens), logo abaixo dos bloqueios:

| Peça | Vem de | Efeito |
|---|---|---|
| não age | `stupefied`, `stunned`, `unconscious`, `dead` | recusa toda ação não-reação |
| não reage | `stupefied`, `stunned`, `unconscious`, `dead` | recusa toda reação, menos `nothing` |
| domínio inutilizado | `paralyzed` (os `domains`), `stunned`/`unconscious`/`dead` (os quatro) | recusa ação/reação que usa o domínio |
| sem deslocamento | `restrained`, `paralyzed` com `movement`, `stunned`/`unconscious`/`dead` | recusa a ação de mover e as fugas |
| reação proibida | `restrained` (escape); `airborne` (esquiva por reflexo, escape); `openGuard` (esquiva por reflexo, repelir) | recusa a reação |
| aviso de domínio | `injured` com `disabled` | **não bloqueia**; vira `statusNotes` |
| conduta | `compelled` | **não bloqueia**; vira `statusNotes` |

`controlled`, `slowed`, `sense`, `weakened`, `prone`, `hidden` e os de dano por round **não
bloqueiam nada** aqui (Caído e a perda de reações são de peso em dado, abaixo). O `dead` bloqueia
**exatamente como o `unconscious`**: contém-no.

**Ações** (`enqueue_action`): componentes `attack`/`feint` usam o domínio `attack`; `defense`,
`defense`; `dodge`, `dodge`; `move`, `movement`. `interact` e ação só de perícia só são
recusados por "não age".

**Reações** (`attach_reaction`, ou `enqueue_action` com `reactToId`), por `reactionKind`:

| Tipo | Precisa livre | Observação |
|---|---|---|
| `nothing` | — | **sempre permitida** |
| `default` | esquiva por reflexo (domínio esquiva) **ou** defesa padrão (domínio defesa) | recusada só se **as duas** estão fora (ou "não reage"); com uma fora é aceita e a outra roda sozinha |
| `dodge` | esquiva por reflexo | |
| `closedDodge` | esquiva por reflexo + evasão | |
| `escape`, `escapeGuard` | movimento **e** esquiva; sem "sem deslocamento" | |
| `closedEscape` | movimento e esquiva + evasão; sem "sem deslocamento" | |
| `repel` | repelir: domínio ataque **e** domínio defesa | travar qualquer um dos dois recusa (a mensagem nomeia o travado: "não pode atacar" / "não pode defender"). O repelir está nos dois porque é atacar o ataque, e porque o golpe que você ia dar contra quem te ataca pode virar o repelir sem penalidade |

Quando a defesa está inutilizada ou proibida, uma reação `dodge`/`closedDodge`/`escapeGuard`
também perde a defesa padrão de reserva. Isso não aparece no fio.

### O que pesa nas rolagens

Fase 2: os efeitos entram nos testes que o **servidor** deriva, somados à condição do mestre e ao
viés do sistema (a troca de reação). **O front não calcula nada disto**: lê os números prontos
(`total`, `attempts`, `autoFailed` — [`match-combat-ws.md`](match-combat-ws.md)). A tabela diz o
que cada efeito faz a qual teste, para a UI poder explicar:

| Efeito | O que faz |
|---|---|
| `injured` (`hurt` ou `disabled`) | `hurt` pesa os níveis guardados da parte, `disabled` pesa pelo menos 3. Vale em **todo** teste do domínio ferido (o repelir é teste de ataque **e** de defesa). |
| `slowed` | `disadvantage` níveis em **todo** teste de **Agilidade** (Rapidez, Aceleração, Freio) e de **Celeridade** (Ligeireza, Repelir, Finta), inclusive os testes de atributo Agilidade e Celeridade. Na prática: a velocidade de ação (Ligeireza), a de movimento (Aceleração no dash, Freio no shift — inclusive a de uma fuga), o repelir e a finta. **Não** pesa em Destreza (Reflexo, Precisão, Furtividade). |
| `sense` **prejudicado** | a `disadvantage` (os níveis) e a `penalty` nos testes da perícia do sentido. No Tato pesa a face do teste. Sem face, vale `touch`. |
| `sense` **anulado** | **falha automática** nos testes da perícia do sentido (não rola, `total` 0, `autoFailed`). A **Visão** anulada põe também 1 desvantagem no acerto, na defesa e na esquiva. |
| `sense` Tato com a face `balance` | os níveis/penalidade (anulado: 1 desvantagem) pesam em **todo** teste de ataque, defesa, esquiva e movimento. Não há teste de equilíbrio automático ([§10](#10-o-que-ainda-não-existe)). |
| `weakened` | `disadvantage` (os níveis) e `penalty` em **toda** perícia da aptidão: acerto, esquiva por reflexo, evasão, defesa, repelir, velocidade de ação, de movimento e `skills[]`. As perícias do conjunto espiritual (Focus, WillPower, SelfKnowledge, Coa, Mop, Aop) são espirituais; **toda outra perícia é física**; não há perícia mental. |
| `stunned`, `unconscious`, `dead` | falha automática em **todo** teste de perícia de sentido (os cinco). |
| `prone` | 1 desvantagem na esquiva por reflexo e no repelir, e nos **dois** testes (reflexo e movimento) dos três escapes. **Provisório** (TODO até o redesenho do movimento: a regra por tipo de escape — "rolar" talvez sem penalidade — é só um ponto possível desse desenho, não regra). |
| `openGuard` | **sem** esquiva por reflexo e **sem** repelir (proibidos); a defesa padrão passa a ser **só rolada** (nunca passiva); 1 desvantagem nos dois testes dos três escapes. Também dá uma desvantagem em `Vision`, `Hearing`, `Smell` e `Tact` com `preemption` ou `balance`, inclusive ao reconhecer uma finta. `Taste`, `touch` e Tato sem face ficam de fora. |

**Um status pesa uma vez só no mesmo teste.** O repelir é **um teste só** em dois domínios
(ataque e defesa) e recebe o que pesa em cada um; mas um efeito que alcança os dois (a Visão
anulada, o Tato no equilíbrio, um `injured` no ataque e na defesa) pesa **uma vez**, pela parte
mais forte — a Visão anulada dá 1 desvantagem no repelir, não 2. Efeitos diferentes somam (Visão
anulada + ataque machucado de nível 1 = 2). Num teste de um domínio só nada muda. O teste de Finta recebe
os efeitos de ataque e os de sua perícia uma vez. Seu total já é a velocidade da ação.
Aplique os efeitos do acerto falso na própria rolagem dele.

Como entram: cada nível de desvantagem é **um nível** de viés, que se soma aos do mestre e do sistema (cada
nível cancela um do sinal oposto; teto de 10). A penalidade soma ao modificador. A falha
automática vence tudo: não há dado nem crítico. O dado de um teste **nunca é rolado de novo**; um
viés que cresce tira só os dados que faltam, uma vez ([`match-combat-ws.md`](match-combat-ws.md#o-teste-de-dados-vantagem-desvantagem-e-crítico)).

**Mudar um efeito re-deriva** as velocidades das ações **na fila** do personagem (uma penalidade nova
pode reordená-la), pelo mesmo caminho de uma velocidade editada: o mestre recebe de novo o
`action_queued` de cada ação da fila cuja descrição mudou (velocidade, `skills[]`, `statusNotes`), e
todos recebem `bars_updated`. Com o turno aberto, o cálculo do
mestre (`resolution_updated`) é refeito.

O total derivado do legado `skills[]` (`rollCheck.result`, com condição e status)
não entra na [corrente de testes](match-skill-tests.md#161-o-envio), que usa `tests` e `chain`.

O [round de status](#o-round-de-status) cobra a perda de Vida e as recuperações.
Os [testes automáticos](match-skill-tests.md#automatic_tests) incluem os de recuperação
e o de Tenacidade após o dano. Fadiga, Asfixia e Nen continuam [fora](#10-o-que-ainda-não-existe).

### Morto (`dead`)

O personagem **morre** quando o HP, depois do dano que o fechamento do turno **de fato aplicou**,
fica **abaixo do mínimo da barra de vida** (um além do máximo negativo; ficar **no** mínimo é vivo).
O mínimo é negativo e por ficha: `−⌊10 + nível de Vitality + valor de Resistance + bônus dos
Físicos⌋` (ver `status.health.min` em [`character-sheet.md`](character-sheet.md)). Um golpe grande
deixa o HP no valor exato (−40 continua −40; o HP não é cortado no mínimo).

- **Quem aplica** — O sistema pode aplicar o Morto numa cobrança, inclusive na 30ª subida após
  atingir o quinto degrau do Congelando. Nesse caso não há perda de Vida pelo frio. O evento
  aponta para a cobrança por `tickId`. Para o dano do golpe, a aplicação ocorre no fechamento do turno (`close_turn`, `open_next_action`,
  `pull_action`). Com o turno **aberto**, o mestre só vê no cálculo (`targets[].dies`, só dele —
  [`match-combat-ws.md`](match-combat-ws.md#resolution_updated)); **nada é aplicado antes do
  fechamento**. `apply_status_effect` com `kind: "dead"` é recusado (`status_effect_invalid`,
  `O Morto entra só pela regra.`).
- **O que é:** `kind: "dead"`, **público** por padrão (a mesa o vê pela névoa como qualquer
  público), sem parâmetros, sem apelido. **Contém o Inconsciente** (bloqueia e falha igual), mas
  **não** traz o Caído. Não tem saída própria.
- **Ordem no fechamento:** `character_hp_changed` (o HP que matou) → `action_cancelled` das ações
  que o Morto tirou da fila (cada uma com `blockedBy: ["dead"]` ao mestre; ao dono só se ele vê o
  `dead`, que é público por padrão) → `status_effects_updated` com o `dead` (a quem vê o
  personagem) → `turn_closed`. O evento de histórico do `dead` é gravado na transação do turno que o causou,
  com esse turno como causa (`actionId`).
- **Desfazer:** o mestre remove o `dead` ([`remove_status_effect` com `hp`](#desfazer-a-morte-remove_status_effect-com-hp)).
- **A ficha só é marcada no fim da partida:** `deadAt` (em `character-sheet.md`) recebe o instante
  real do fim; uma ficha que já tinha `deadAt` mantém a data anterior; quem teve a morte desfeita
  tem `deadAt` limpo no mesmo instante. Dentro da partida, o que diz "morto" é o status.
  Por exemplo, um NPC morreu em A e o mestre removeu o Morto em B. Se todos saírem depois
  de gravada a remoção e voltarem, encerrar B com o NPC vivo limpa a data de A.

### `blocked_by_status`

`error` com `code: "blocked_by_status"` (envelope de `match-combat-ws.md` §1 / `error`), só para
quem enviou. Não muda nada na fila, nas barras nem nos dados.

```json
{ "type": "error", "payload": { "code": "blocked_by_status", "message": "Combatant não pode atacar porque está paralisado." } }
```

`message` tem a forma `<nick> não pode <o que> porque está <estado>.` "O que" é um de `agir`,
`reagir`, `reagir com a reação padrão`, `se deslocar`, `atacar`, `defender`, `se mover`, `esquivar`,
`esquivar por reflexo`, `usar a evasão`, `usar a defesa padrão`, `repelir`, `escapar`. **O estado
nomeia só os `kind`s que o remetente pode ver**, em forma de estado (`paralisado`, `atônito`,
`com a guarda aberta`…; vários: `preso, lento e caído`), nunca pelo valor do fio: o mestre vê
todos; um jogador, os que a lista dele inclui. Se nenhum é visível a ele (só pode ser o dono),
a mensagem fala com ele: `Você não pode <o que> devido a um status desconhecido.` — o "o que"
continua dito. Não parseie a mensagem; mostre-a.

Sai de `enqueue_action`, `attach_reaction` e `enqueue_action` com `reactToId`.

### O que o efeito refaz nas pendências

Ao aplicar ou editar (e, para as sentadas, ao remover), na mesma operação:

1. Cada ação **pendente** do personagem que o conjunto novo recusa sai da fila, junto dos
   [movimentos empilhados](match-combat-ws.md#movimentos-empilhados) sobre ela. Cada uma é gravada como cancelada **pelo mestre**
   (mesma tabela e regra do `cancel_action`: com turno aberto, no fechamento dele).
2. Uma reação **ainda não aberta** do personagem no turno aberto que ele não pode mais dar é
   trocada pela reação padrão sentada (só as passivas permitidas) ou por `nothing` (quando nenhuma
   passiva resta ou ele não pode reagir). O que já foi **aberto** fica. A trocada só volta pelo
   desfazer no turno com `restoreCancelledActions` ([`remove_status_effect`](#remove_status_effect)).
3. A reação trocada **não manda mensagem extra ao dono dela**: se o efeito é visível a ele,
   ele o ganha por `status_effects_updated`; se é escondido, **não é anunciado de propósito**
   (spec §9: o status privado pesa sem o jogador saber por quê).
4. O **mestre** recebe um `resolution_updated` novo (as reações pendentes mudaram) —
   `pendingReactions[].kind` pode agora ser `"nothing"`, com `seated: true`. `pendingReactions`
   continua **master-only**, mesmo num payload liquidado.

### `action_cancelled` disparado por status

Mesma mensagem do `cancel_action` (`{ "actionId": … }`), **um por ação** derrubada. Vai ao **mestre
e ao dono da ação** (ação de NPC: só ao mestre) — **nenhum outro jogador a recebe** —, seguido de
`bars_updated`. Chegando, o cliente tira a ação de `ownQueue`/fila como em qualquer cancelamento.

Quando o cancelamento vem de um status, a mensagem leva também **`blockedBy: string[]`**: os tipos
(valores do fio, ex. `"stunned"`) dos status que recusaram a ação.

- **Por destinatário:** o mestre recebe todos; o dono recebe só os que ele vê (mesma regra de
  quem lista o efeito em `status_effects_updated`). Se não vê nenhum, a chave **não vai** no fio.
- Um movimento empilhado que cai junto com a base leva os tipos da base.
- Ausente no `cancel_action` (cancelamento de quem declarou).
- Mesmo campo no caminho da morte (`["dead"]`).

E leva **`byStatus: true`** — ao mestre e ao dono, **mesmo quando o `blockedBy` do dono não vai**
(ele não vê o status): é como o front diz "Cancelada por um status". Ausente no `cancel_action`.
A mesma causa fica gravada com a cancelada e volta no `GET /history`
([`match-history.md`](match-history.md), "A ação cancelada").

```json
{ "type": "action_cancelled", "payload": { "actionId": "33333333-3333-4333-8333-333333333333", "blockedBy": ["stunned"], "byStatus": true } }
```

Dono que não vê o status:

```json
{ "type": "action_cancelled", "payload": { "actionId": "33333333-3333-4333-8333-333333333333", "byStatus": true } }
```

### `statusNotes` em `action_queued`

`action_queued` (e a mesma entrada em `match_full_state.queue`) ganha **`statusNotes`**, **só para
o mestre** — jogador nunca recebe a chave. Ausente quando não há nenhuma.

```json
{
  "type": "action_queued",
  "payload": {
    "actionId": "33333333-3333-4333-8333-333333333333",
    "actorId": "11111111-1111-4111-8111-111111111111",
    "bars": ["action"],
    "action": { "uuid": "33333333-3333-4333-8333-333333333333", "actorId": "11111111-1111-4111-8111-111111111111" },
    "statusNotes": [
      { "kind": "injured", "domain": "attack" },
      { "kind": "compelled", "conduct": "fugir do fogo", "irresistible": true }
    ]
  }
}
```

| Campo | Notas |
|---|---|
| `kind` | o tipo que originou a nota |
| `domain` | `attack`/`defense`/`movement`/`dodge`: aviso de **domínio inutilizado** (Lesionado `disabled`). Só vem quando a ação **usa** esse domínio. |
| `conduct`, `irresistible` | conduta imposta (Compelido); **sempre** vem, qualquer que seja a ação. `irresistible` ausente = `false`. |

(`action` abreviado acima; a forma inteira está em `match-combat-ws.md`.)

**`statusNotes` é um retrato do momento em que a ação entrou na fila** (e de `match_full_state`,
que o recalcula na conexão). O servidor **não reenvia** a nota quando um status muda depois: um
`status_effects_updated` posterior não altera o `action_queued` já mostrado. O front deriva as notas
**atuais** dos status (o mestre recebe todos) e usa `statusNotes` só como o valor daquele instante.

## 7. Quem vê o quê: lista e visão

Duas camadas **somadas**: a **lista** (quem o efeito deixa ver) e a **visão** (se o jogador
enxerga o personagem agora, pela névoa).

### Visibilidade (lista de quem vê)

`visibility` (na entrada, de `apply`/`edit`; na saída, **só ao mestre**):

| `mode` | `playerIds` | Significado |
|---|---|---|
| `default` | — | padrão do tipo (a tabela do [§3](#kind)) |
| `public` | — | todos os jogadores |
| `owner` | — | o mestre + o dono de cada personagem que recebe; num NPC, só o mestre; vale para qualquer tipo, os públicos inclusive. Guardado como flag (não vira lista de jogadores): a edição lê `owner` de volta |
| `players` | lista de ids de **usuário** de jogadores da partida | só esses; **`[]` = só o mestre** |

`playerIds` com `mode` diferente de `players` (`owner` inclusive) é `invalid_payload`. O mestre sempre vê tudo e
não entra em `playerIds` (recusado).

**Regra do padrão** (sem lista, `mode: "default"`): kind **público** → todos. Kind
**escondido** → o mestre e o **dono**, num PJ; **só o mestre**, num NPC. (A configuração de mesa
`PlayerStatusEffectsPublic`, que abriria os escondidos de um PJ a todos, existe no servidor com padrão
`false` e **ainda não há como mudá-la pelo fio**: tratar como sempre `false`.) Quando há lista (`public`/`players`), **o dono só vê se
estiver nela** — o dono não entra implicitamente.

Na saída (só ao mestre), `visibility.playerIds` **ausente com `mode: "players"` = lista vazia (só o mestre)**.

Jogadores **nunca veem a lista**: `visibility` e `public` só chegam ao mestre; não há `updatedAt`
no fio.

### Visão (névoa)

Um jogador só recebe os efeitos de um personagem enquanto **enxerga** esse personagem. O dono e
o mestre sempre. Regras (decisão do dono 4):

- **Partida sem tabuleiro:** não há névoa, todos veem.
- **Com tabuleiro:** o personagem precisa ter peça, e o centro da peça dentro da visão do jogador.
  Personagem **sem peça** num tabuleiro não é visto pelos outros.
- **Ao sair da visão, o servidor não manda nada.** O jogador **fica com o último estado que
  viu** (não existe "deixou de ver"). Mudanças enquanto está fora **não chegam**.
- **Ao voltar à visão**, se a lista mudou, o servidor manda um `status_effects_updated`
  com a lista atual completa depois do `piece_moved` que repõe a peça. Se uma porta
  abriu ou uma parede caiu, a peça reaparece no
  [`map_full_state`](maps.md#visibility_updated) antes das barras e da lista.
- Se o jogador viu um NPC Caído e o mestre removeu esse único efeito na névoa,
  o jogador recebe `"statusEffects": []` uma vez quando volta a ver o NPC.
  O mesmo vale se o efeito ficou restrito ao mestre. Quem nunca recebeu uma lista
  desse NPC na conexão atual não recebe aviso vazio nem o identificador do efeito.

As barras seguem a mesma visão ([§11](#11-barras-e-npc_added-mudaram)).

### `hidden` (Escondido)

`hidden` tira o **personagem do mapa, das barras e dos status** de quem **não está na lista dele**
(a lista é "quem o percebeu"). Os dois mecanismos se somam; Escondido vale **com ou sem
tabuleiro**. O dono e o mestre nunca ficam escondidos.

Quando o `hidden` entra, sai ou tem a lista trocada, o servidor manda, nesta ordem:

1. a quem perdeu a peça: `piece_removed`; a quem a ganhou: `piece_moved` (mensagem do servidor);
2. `bars_updated` com o personagem entrando/saindo da lista de cada jogador;
3. `status_effects_updated` aos que ganham/perdem.

Enquanto Escondido, o personagem **não aparece** no `map_full_state` nem em
`match_full_state.bars`/`statusEffects` de quem não o percebe, e `piece_moved` dele não chega a
essa pessoa. As **ações** dele durante o Escondido chegam reduzidas (`turn_opened`/`reaction_opened`/`openTurn` com `actorHidden`, alvo cortado; ver [`match-combat-ws.md`](match-combat-ws.md#ator-escondido-a-mensagem-reduzida)) e o histórico respeita o que cada um viu ([§14](#14-histórico)).

### Ordem entre pistas e NPC ao vivo

`npc_added` vai ao mestre pela pista direta (`sendToMaster`) e o `syncSight`, que manda barras e
status, roda logo depois na mesma goroutine e na mesma pista: **o mestre sempre recebe
`npc_added` antes** dos status do NPC inscrito ao vivo (`add_npc`). Ainda assim, guardar os status
por `characterId` é o jeito mais simples de consumir. Já um `status_effects_updated` pode chegar
antes do `match_full_state` mais antigo na reconexão; a próxima mudança acerta.

## 8. `status_effects_updated`

**Direção:** servidor → cliente. **Destino:** por destinatário, só quem enxerga o personagem e só
com a lista que ele vê; o mestre sempre.

```json
{
  "type": "status_effects_updated",
  "payload": {
    "characterId": "22222222-2222-4222-8222-222222222222",
    "statusEffects": [
      {
        "id": "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        "kind": "paralyzed",
        "params": { "domains": ["movement", "dodge"], "points": 5 },
        "alias": "Em choque",
        "appliedAt": "2026-11-17T14:03:22.123456Z",
        "visibility": { "mode": "players", "playerIds": ["99999999-9999-4999-8999-999999999999"] },
        "public": false
      }
    ]
  }
}
```

`params.points` (Paralisado, Atônito, Atordoado) **ausente = não definida**: o status não se
recupera sozinho e segue bloqueando até o mestre definir (edit) ou tirar.

**`turnActionId`** (só o mestre, omitido quando não há): a âncora da última mudança desse efeito
ainda pendente no turno aberto — a ação ou a reação a que ela pertence. Chega quando muda
(`apply`/`edit`/`remove` com `actionId`, a âncora que segue a reação, `relink_status_effect`), some
quando o turno fecha (um `status_effects_updated` ao mestre sem ela) e vem no `match_full_state`.
Ordem no fechamento: esse `status_effects_updated` do mestre chega **antes** do
`character_hp_changed` e do `turn_closed`, na mesma pista direta.
Os jogadores nunca a recebem; veem a âncora no histórico, depois do fechamento.

**`cancelledActionIds`** (só o mestre, mesmo corte do `turnActionId`, omitido quando não há): os
ids das ações da fila que **esse** efeito tirou no turno aberto e que um `remove_status_effect`
com `restoreCancelledActions` ainda pode devolver ([§5](#remove_status_effect)). Só aparece num
efeito **aplicado neste turno** (a janela do desfazer); some quando o turno fecha (o mesmo
`status_effects_updated` ao mestre que tira o `turnActionId`) e vem no `match_full_state` do
mestre. É o gatilho do front para perguntar "devolver?" ao remover o efeito. Uma ação que voltou
sai da lista; uma que o desfazer de outro efeito não pôde devolver porque **este** a recusa
entra nela. Os jogadores nunca o recebem.

**`swappedReactionIds`** (só o mestre, o mesmo corte e o mesmo ciclo do `cancelledActionIds`): os
ids das reações não abertas que **esse** efeito tirou do turno aberto (a sentada entrou no lugar)
e que o mesmo `restoreCancelledActions` ainda pode devolver. Também é gatilho do "devolver?".

**É a lista INTEIRA** do personagem como o destinatário a vê: **substitua**, nunca acrescente. **Nunca
`null`**: `[]` = ele não vê mais nenhum. O servidor só manda quando a lista **difere** da última
que ele enviou àquele destinatário.

O jogador pode receber [`onlyYou`](#exclusividade-de-um-efeito). A mudança desse aviso já basta para reenviar a lista. Exemplo de um efeito público visto pelo jogador, sem `visibility` nem `public`.

```json
{
  "type": "status_effects_updated",
  "payload": {
    "characterId": "22222222-2222-4222-8222-222222222222",
    "statusEffects": [
      { "id": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "kind": "prone", "params": {}, "appliedAt": "2026-11-17T14:03:22.123456Z" }
    ]
  }
}
```

| Campo | Tipo | Notas |
|---|---|---|
| `characterId` | uuid | ficha |
| `statusEffects[].id` | uuid | o `statusEffectId` de edit/remove |
| `.kind` | string | [§3](#kind) |
| `.sense` / `.aptitude` | string | só em `sense`/`weakened`; ausentes nos demais |
| `.params` | objeto | [§4](#4-parâmetros-por-tipo); sempre presente (`{}` sem parâmetros) |
| `.alias` | string | ausente = sem apelido |
| `.appliedAt` | string | instante **real** RFC 3339 (pode ir para `new Date`) |
| `.visibility` | objeto | **só o mestre**: `{ mode, playerIds? }` |
| `.releaseSuggested` | string[] | **só o mestre**, só num `restrained` com `by: "character"`; ausente quando vazio. Ver abaixo |
| `.public` | bool | **só o mestre**: `true` se o efeito está **listado para todo jogador** (modo `public`, padrão do tipo público, ou a regra de mesa); `players: [x]` e `owner` dão `false`. A visão (névoa) ainda se aplica a cada jogador por cima; é a "visão à parte" para o mestre mostrar um selo "público" |

Exemplo de `params` por tipo na saída:

```json
{ "kind": "sense", "sense": "tact", "params": { "level": "impaired", "disadvantage": 1, "penalty": 0, "faces": ["balance"] } }
{ "kind": "sense", "sense": "vision", "params": { "level": "nullified" } }
{ "kind": "weakened", "aptitude": "physical", "params": { "disadvantage": 1, "penalty": 2 } }
{ "kind": "injured", "params": { "injuries": { "attack": "disabled", "dodge": "hurt" }, "injuryLevels": { "attack": 1, "dodge": 1 } } }
{ "kind": "bleeding", "params": { "intensity": 10 } }
{ "kind": "slowed", "params": { "disadvantage": 2 } }
{ "kind": "restrained", "params": { "by": "thing", "difficulty": { "value": 17, "dice": [10, 10], "rolled": [9, 8] }, "difficultyDisplayMode": "afterRoll" } }
{ "kind": "restrained", "params": { "by": "character", "holderId": "55555555-5555-4555-8555-555555555555" }, "releaseSuggested": ["stunned"] }
{ "kind": "compelled", "params": { "conduct": "fugir do fogo", "irresistible": false } }
{ "kind": "controlled", "params": { "controllerId": "55555555-5555-4555-8555-555555555555" } }
```

Numa edição de lista (de `hidden` para `public`, por exemplo) quem **ganha** o efeito recebe a
lista nova; quem o **perde** recebe a lista sem ele (talvez `[]`).

### `releaseSuggested` — o aviso "Soltar"

Num Preso **por personagem**, o mestre recebe no próprio efeito o que aconteceu com **quem segura**
que sugere soltar o preso, na ordem abaixo (pode ter mais de um):

| Valor | Quando |
|---|---|
| `stunned` | quem segura está Atordoado ou Inconsciente |
| `prone` | quem segura está Caído |
| `dead` | quem segura está Morto |
| `movedAway` | a peça de quem segura **não está numa casa vizinha** da peça do preso (na grade quadrada a diagonal conta como vizinha, 8 casas; na hexagonal, as 6). Sem tabuleiro, ou sem peça de um dos dois, nunca aparece |

Quando muda (quem segura caiu, levantou, se afastou, voltou), o mestre recebe um
`status_effects_updated` **do preso** com a lista nova (o campo some quando esvazia). A tela trata a
passagem de vazio para cheio como o aviso. A opção padrão **"Soltar"** do mestre envia
`remove_status_effect` do Preso. O aviso por si só mantém o vínculo. Vem no `match_full_state` do
mestre, então o aviso sobrevive à reconexão. Os jogadores nunca recebem o campo.

## 9. Reconexão

`match_full_state` ganha **`statusEffects`**: mapa `characterId → lista` (cada lista no formato
acima, já projetada para este destinatário), **só** dos personagens que ele enxerga agora e que
têm algo visível a ele. Ausente (`omitempty`) quando não há nenhum; **personagem com lista vazia
não entra** (ausente e `[]` querem dizer o mesmo aqui). O servidor guarda o que mandou, então
um `status_effects_updated` igual ao do `match_full_state` não é repetido.

```json
{
  "type": "match_full_state",
  "payload": {
    "roundMode": "Race",
    "statusEffects": {
      "22222222-2222-4222-8222-222222222222": [
        { "id": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "kind": "prone", "params": {}, "appliedAt": "2026-11-17T14:03:22.123456Z" }
      ]
    }
  }
}
```

(Abreviado: só o campo novo.) Os efeitos persistem entre sessões e reinícios; ver
[§12](#12-quando-é-gravado).

**Corrida conhecida:** como o `match_full_state` sai por uma pista e o `status_effects_updated`
por outra, uma mudança que acontece exatamente durante a reconexão pode chegar antes do estado
completo; o `statusEffects` mais antigo fica na tela até a próxima mudança do personagem.

## Barras da ficha no mapa

`match_full_state.vitals` traz um mapa de `characterId` para as barras atuais da sessão, mesmo
durante um turno ainda sem gravação. Substitua o mapa anterior na reconexão. O mestre vê todas
as barras, e o jogador sempre vê as de suas fichas. Terceiros recebem apenas as fichas compartilhadas
que enxergam agora, com `hp` e `sp` ou, quando liberada, `aura` no lugar de `sp`.
O mapa vazio é omitido. Ao entrar um NPC, o mestre recebe também `character_vitals_updated`.

Nos dois eventos, `aura` só aparece a partir do nível 1 do Nen da Consciência (`Conscience`).
Uma barra liberada continua presente com `current: 0`. Use as barras do evento para montar
o mapa e o popover, pois a ficha completa por REST inclui também os valores de cálculo.

### `set_vital_viewers`

Só o mestre, com a partida ativa. O comando substitui a escolha para uma ficha.

```json
{
  "type": "set_vital_viewers",
  "payload": {
    "characterId": "7a77eef9-ec59-4a77-bbf2-1b95bc9265fd",
    "visibility": {
      "mode": "players",
      "playerIds": ["99999999-9999-4999-8999-999999999999"]
    }
  }
}
```

| `visibility.mode` | Quem recebe além do mestre e do dono |
|---|---|
| `players` | Os jogadores em `playerIds`, lista não vazia de UUIDs de usuário da partida, inclusive desconectados |
| `public` | Todos os jogadores, inclusive futuros. Omita `playerIds` |
| `owner` | Ninguém. Omita `playerIds`. No NPC fica só o mestre |

O atalho recebe apenas o booleano `allPcs`. Ele substitui as escolhas de todos os PJs,
inclusive para quem entrar depois. `true` compartilha com todos e `false` devolve ao
mestre e ao dono. Uma escolha individual posterior prevalece. Os NPCs são configurados
um a um e preservam suas escolhas.

Envie exatamente uma das duas formas. Misturar `allPcs` com `characterId` ou
`visibility` gera `invalid_payload`, inclusive com UUID zerado ou campo nulo.
A recusa mantém a configuração anterior.

```json
{ "type": "set_vital_viewers", "payload": { "allPcs": true } }
```

A configuração dura a partida, inclusive através de cena, mapa, reconexão e reinício.
No sucesso só o mestre recebe `vital_viewers_updated`. Substitua a configuração inteira
pelo `payload`, também presente em `match_full_state.vitalViewers` do mestre.
`characters` contém apenas escolhas individuais, inclusive as exceções ao atalho.

```json
{
  "type": "vital_viewers_updated",
  "payload": {
    "allPcs": true,
    "characters": { "7a77eef9-ec59-4a77-bbf2-1b95bc9265fd": { "mode": "owner" } }
  }
}
```

Erros voltam só ao remetente. `forbidden` para o jogador, `match_not_started` antes de iniciar
e `match_already_ended` após encerrar. `invalid_payload` recusa o pedido inteiro se misturar
atalho e ficha, pedir todos os NPCs, faltar a ficha ou a seleção, usar modo desconhecido
ou nomear jogador repetido, nulo, de fora da partida ou o mestre. Em falha de gravação,
`game_error` mantém a configuração anterior.

### `adjust_status_bar`

Na partida ativa, só o mestre ajusta a ficha de um participante. Não custa ação.

```json
{
  "type": "adjust_status_bar",
  "payload": {
    "characterId": "7a77eef9-ec59-4a77-bbf2-1b95bc9265fd",
    "resource": "hp",
    "operation": "subtract",
    "value": 10,
    "expectedCurrent": 72,
    "requestId": "ajuste-7"
  }
}
```

- `resource` aceita `hp`, `sp` ou `aura`. Tentar ajustar Aura antes da liberação resulta em
  `invalid_status_bar`. Em `add` e `subtract`, `value` é um inteiro positivo.
  Em `set` é o novo valor inteiro. O resultado precisa mudar e ficar entre `min` e `max` da ficha,
  inclusive. Vida admite valores negativos. Para o Morto voltar, use `remove_status_effect` com
  `hp`, pois o ajuste de Vida fica bloqueado.
- `expectedCurrent` é o valor inteiro visto na prévia. A sala compara e aplica sob a mesma
  trava. Uma repetição imediata encontra outro valor e falha. `requestId` é uma string opcional
  para correlacionar resposta e pedido, sem deduplicação. Depois de reconectar, leia o estado
  atual antes de repetir.
- A recusa chega apenas ao remetente em `error`, com `sentType: "adjust_status_bar"`, `requestId`
  quando informado, `message` e `code`. Códigos possíveis incluem `forbidden`, `invalid_payload`,
  `match_not_started`, `match_already_ended`, `invalid_status_bar` (participante, recurso, operação,
  limites ou Morto) e `stale_status_bar` (prévia desatualizada). Neste último caso o mestre
  recebe as barras atuais sem `requestId` para refazer a prévia.

Exemplo de recusa de uma prévia que usava um valor antigo.

```json
{
  "type": "error",
  "payload": {
    "sentType": "adjust_status_bar",
    "requestId": "ajuste-7",
    "code": "stale_status_bar",
    "message": "O valor da barra mudou. Confira a prévia e tente de novo."
  }
}
```

### `character_vitals_updated`

O mestre e o dono recebem o resultado completo. Só a resposta ao mestre ecoa `requestId`.
Um terceiro autorizado recebe a pilha visível inteira ao ganhar acesso, ao recuperar
a visão e ao ajustar uma das barras que vê. O ajuste de Stamina de quem já tem Aura
não gera aviso para terceiros. Em ajustes de Stamina e Aura, `change` traz a variação
aplicada, por exemplo `{"resource":"sp","delta":-5}` ou `{"resource":"aura","delta":2}`.
Para Vida, leia [`character_hp_changed`](match-combat-ws.md#character_hp_changed).

A névoa, a peça oculta ou ausente do tabuleiro e o Escondido impedem novas leituras.
Sem tabuleiro vale o Escondido. Conserve o último valor durante a perda de visão.
A volta traz os valores atuais sem repetir as variações perdidas. A revogação remove
imediatamente as barras de quem já as recebeu nessa conexão, inclusive fora de visão.
Ao receber `revoked: true`, apague a entrada inteira. A revogação de uma ficha que
nunca apareceu para o jogador fica silenciosa.

```json
{
  "type": "character_vitals_updated",
  "payload": { "characterId": "7a77eef9-ec59-4a77-bbf2-1b95bc9265fd", "vitals": {}, "revoked": true }
}
```

Compartilhar barras não altera os efeitos, as barras do round (`bars_updated`),
o acesso REST à ficha ou o histórico.

O exemplo mostra uma ficha com o Nen da Consciência liberado.

```json
{
  "type": "character_vitals_updated",
  "payload": {
    "characterId": "7a77eef9-ec59-4a77-bbf2-1b95bc9265fd",
    "vitals": {
      "hp": { "min": -20, "current": 62, "max": 100 },
      "sp": { "min": 0, "current": 45, "max": 50 },
      "aura": { "min": 0, "current": 72, "max": 80 }
    },
    "requestId": "ajuste-7"
  }
}
```

Cada recurso ausente na ficha é omitido. A confirmação traz os valores atuais no envio,
inclusive se uma rolagem tiver alterado a ficha durante a gravação. Ajustar Vida também emite
`character_hp_changed`. Se uma segunda mudança já substituiu o valor antes do envio, só a
mudança atual gera esse aviso de Vida.
Dano no fechamento e volta do Morto continuam usando essa mensagem de Vida. Fora de turno a
sala tenta gravar imediatamente. Durante o turno grava no fechamento. Como nos efeitos, a
confirmação vale para a sessão e uma falha de gravação fica pendente para a próxima tentativa.

### Exclusividade de um efeito

No `status_effects_updated` e no `match_full_state.statusEffects`, um jogador recebe
`onlyYou: true` se for o único jogador da lista efetiva do efeito, inclusive em outra ficha.
A névoa ainda filtra quem recebe o efeito, sem transformar uma lista compartilhada em exclusiva.
Nos demais casos a chave é omitida. A lista e o campo `public` continuam exclusivos do mestre.

Se o mestre libera um NPC Escondido só para Ana, ela recebe `onlyYou: true`.
O mestre fica fora da contagem. Se ele escolhe só Ana para ver um PJ Escondido
de outro jogador, há dois casos.

- **Lista manual de Escondido** (`visibility.mode: "players"`). Entre os jogadores,
  só Ana recebe o efeito, com `onlyYou: true`. O dono vê o personagem, mas só vê o efeito se
  estiver na [lista](#visibilidade-lista-de-quem-vê).
- **[Tentativa de Furtividade vigente](#leitores-de-escondido-e-empurrão)**.
  A lista efetiva inclui também o dono do PJ. Ele e Ana recebem o efeito sem `onlyYou`.

## 10. O que ainda não existe

Para o front não procurar. **Nada disto está no fio**:

- **Testes automáticos de entrada e de equilíbrio do Tato.** O mestre pede a Tenacidade de
  entrada do Congelando. O sistema assume os testes das subidas da barra.
- **Asfixia** e Fadiga: `asphyxiating` existe como rótulo, sem mecânica.
- **Escapes e movimento**: a desvantagem do Caído e da Guarda aberta nos dois testes dos três
  escapes é **provisória** (TODO até o redesenho do movimento).
- **Aplicar o `dead` à mão**: recusado de propósito; o Morto entra só pela regra e o mestre pode
  desfazer a morte ([§6](#morto-dead)).
- **Morte e névoa**: o `dead` é público e segue a névoa como todo status público; a mesa não recebe
  nenhum aviso próprio ("quem morreu") além do status e do HP para quem vê a barra.
- **"Não usa habilidades"** (Atônito/Atordoado/Paralisado): espera o Nen (TODO).
- **Revelar a um jogador só**: a revelação do histórico é **para todos** (ver [§14](#14-histórico)); por jogador é futuro.
- **Push no WebSocket depois de uma revelação**: não existe; o front relê o histórico.
- **Endpoint de catálogo** de efeitos: não existe; nomes e sugestões são do front.
- **Configuração de mesa** `PlayerStatusEffectsPublic`: sem comando para ligar.
- A [Guarda aberta sai no fim da batalha](#fim-da-batalha-guarda-aberta-sai).
  Um efeito também sai quando a cobrança ou o tratamento o zera. O Preso pode
  sair por teste da corrente ou por [Soltar](match-combat-ws.md#soltar).
  Nenhum efeito sai só pela troca de cena ou pelo fim de round.

### Fim da batalha: Guarda aberta sai

"Fim da batalha" é o mestre trocar o round de **disputado para livre**
([`change_round_mode`](match-combat-ws.md#change_round_mode) com `mode: "Free"` vindo de `Race`).
A troca só é aceita entre turnos. Se o mestre tentar terminar a batalha com um turno aberto,
o servidor recusa o pedido e todas as Guardas abertas continuam valendo. Só a transição
`Race → Free` remove **todo `openGuard`** da mesa.

- **O que o front recebe.** Depois do [`round_mode_changed`](match-combat-ws.md#round_mode_changed)
  (e do `bars_updated` da troca), um `status_effects_updated` por personagem que perdeu a Guarda
  aberta, **por destinatário** como qualquer outro ([§8](#8-status_effects_updated)): o mestre sempre,
  os jogadores só se enxergam o personagem e a Guarda aberta estava na lista deles. Os outros efeitos
  do personagem continuam na lista. As mensagens viajam em pistas diferentes (o `round_mode_changed`
  pela de broadcast, a lista pela direta): **não há garantia de ordem** entre elas — o cliente não
  pode depender de uma vir antes da outra.
- **Sem desfazer.** Nada volta à fila. Não há `action_restored`, `reaction_restored` nem
  `restore_refused`. O mestre pode receber `action_queued` se a descrição de uma ação pendente
  mudar. Como o turno já fechou, a troca não envia `resolution_updated`.
- **Histórico.** Cada Guarda aberta removida gera um evento `removed` sem `actionId` nem `turnId`.
- **[Gravação](#12-quando-é-gravado).** Se o mestre aplicar Guarda aberta durante o turno, o
  fechamento grava a aplicação. Ao passar para `Free`, o servidor grava a remoção à parte, antes
  do `status_effects_updated`.

## 11. Barras e `npc_added` mudaram

- **`bars_updated` e `match_full_state.bars` são por jogador.** A lista `characters` de um jogador
  traz só os personagens que **ele é dono ou enxerga** (mesma visão do [§7](#visão-névoa)); o
  mestre recebe todos. Um personagem que sai da visão **some** da lista dele no `bars_updated`
  seguinte; ao voltar, reaparece. O servidor não manda `bars_updated` a quem a vista não mudou.
- **`npc_added` vai só ao mestre.** Um NPC chega aos jogadores como qualquer peça: pela névoa
  (`piece_moved`/`map_full_state`) e, se enxergado, por `bars_updated`. Jogadores nunca recebem
  `npc_added` (nem no lobby).
- **Nome e avatar do NPC chegam por [`npc_cards`](match-combat-ws.md#npc_cards).** O jogador
  recebe o card (nome, avatar, dono) de um NPC logo antes da primeira mensagem da conexão que o
  cita, uma vez por conexão (a reconexão recomeça) — nunca de um NPC Escondido que ele não
  percebe. O card não põe o NPC na lista do jogador.

## 12. Quando é gravado

Os efeitos persistem na tabela `character_status_effects` e voltam quando a sala nasce, ao iniciar a
partida (e, no NPC inscrito ao vivo, ao inscrevê-lo).

- **Fora de turno**: a mudança é gravada **na hora**, antes do `status_effects_updated`.
- **Dentro de um turno aberto**: a mudança vale **ao vivo** (bloqueios, mensagens, tudo) mas só
  fica **durável com o fechamento do turno**, na transação dele. Reiniciar o servidor no meio do
  turno perde o que foi feito nele (a regra da casa: nada dentro do turno é gravado antes de
  fechar).
- Uma gravação que falha **não derruba a mesa**: continua pendente e vai junto da próxima gravação
  que dá certo (próxima mudança de status fora de turno, próximo fechamento de turno ou o
  `end_match`).

Uma ficha viva em duas salas (a mesma ficha em duas partidas ao mesmo tempo) guarda duas
memórias: a última gravação ganha no banco.

**Os eventos do histórico vão nas mesmas gravações.** Cada mudança carrega o seu evento
(`status_effect_events`), carimbado pela sala no instante: fora de turno é gravado **na hora**,
junto do efeito; dentro de um turno, **com o fechamento**, na transação dele; uma gravação que
falha se cura junto com o efeito (o evento volta com os mesmos ids, e uma ficha ou partida
apagada no meio só o descarta, sem falhar o lote). Desfazer no turno (§5, `remove_status_effect`)
não grava evento algum.

## 13. Catálogo de erros desta feature

| `code` | Mensagens | Quando |
|---|---|---|
| `forbidden` | `Só o mestre pode fazer isso.` | os quatro comandos, por jogador |
| `match_not_started` | `A partida ainda não começou.` | lobby |
| `match_already_ended` | `A partida já terminou.` | partida encerrada |
| `invalid_payload` | frase em português que diz o que está errado (ex.: `Escolha ao menos um personagem.`) | ver [§5](#apply_status_effect) |
| `unknown_character` | `Esse personagem não está na partida.` | id de ficha fora da sessão |
| `status_effect_invalid` | frase em português (ex.: `O Morto entra só pela regra.`, `A desvantagem vai de 0 a 10 níveis.`, `O Lento vai de 1 a 10 níveis.`, `A intensidade precisa ser 1 ou mais.`, `Um personagem não segura a si mesmo.`, `Quem segura precisa estar na partida.`, `Informe quem segura o personagem.`, `Um Preso por uma coisa não tem quem segura.`, `Um Preso por personagem não tem CD.`, `Um Preso por personagem não tem modo de mostrar a CD.`, `Esse tipo de Preso não existe.`, `Esse modo de mostrar a CD não existe.`, `Escolha a CD por número ou por dados, não os dois.`, `Informe a CD.`, `A CD vai de 0 a 999.`, `A CD rola de 1 a 10 dados.`, `Os dados da CD têm 4, 6, 8, 10, 12 ou 20 lados.`, `Deixe ao menos um nível de desvantagem ou informe uma penalidade.`, `Esse efeito não tem penalidade.` (o Lento; o mesmo molde `Esse efeito não <tem campo>.` vale para `intensidade`, `CD`, `quem segura`, `tipo de Preso`, `modo de mostrar a CD`), `Esse efeito não traz Caído.`, `Só a remoção do Morto aceita HP.`, `O HP precisa ficar entre -40 e 55.`, `Esta ficha não tem barra de vida.`, `Os pontos do efeito precisam ser 1 ou mais.`, `Esse efeito não tem pontos.`, `Esse efeito não existe.`, `Um jogador foi escolhido duas vezes.`, `Para escolher jogadores, marque a opção de jogadores específicos.`, `Escolha a ação do turno aberto ou uma reação dela.`, `Só dá para mudar a ligação do efeito com um turno aberto.`) | parâmetro/lista inválidos; `actionId` sem turno aberto ou fora dele (`relink` inclusive) |
| `status_effect_exists` | `O personagem já está <estado>.` (ex.: `O personagem já está paralisado.`; sentido/aptidão: `O personagem já está com a visão afetada.`) | repetição de `(kind, variante)`; o `error` traz `characterIds` (todos do lote que já têm), único código com esse campo |
| `status_effect_not_found` | `Esse efeito não está mais no personagem.` (relink: `Esse efeito não tem mudança neste turno.`) | edit/remove de id desconhecido; `relink` de efeito sem mudança neste turno |
| `blocked_by_status` | `<nick> não pode <o que> porque está <estado>.`; sem nenhum status visível ao remetente: `Você não pode <o que> devido a um status desconhecido.` | `enqueue_action`, `attach_reaction` |
| `restore_refused` | `A ação não voltou: <motivo>.` ou `A reação não voltou: <motivo>.` | `remove_status_effect` com `restoreCancelledActions`, uma por ação ou reação recusada, só ao mestre |
| `game_error` | `Não foi possível fazer essa mudança de status.` | qualquer outra falha |

## 14. Histórico

O histórico (REST) registra a aplicação, a edição e a remoção de cada efeito, como cada leitor
pode vê-las, e esconde as ações de quem estava Escondido de quem não o percebia. O contrato
inteiro — formato do evento, `actionId` (a causa), regra de visibilidade, "Ações de quem estava
Escondido" e o endpoint do mestre `POST /matches/{matchUuid}/status-effects/{effectUuid}/reveal`
— está em [`match-history.md`](match-history.md#efeitos-de-status-no-histórico--kind-statuseffect-e-turnsstatuseffects).
O ícone de Escondido conserva a lista do instante do evento. Para os outros efeitos
vale a última lista. Revelar um efeito não torna públicos os testes secretos.

Do lado do fio WS: `actionId` nos três comandos, `relink_status_effect`, `turnActionId` e
`cancelledActionIds`/`swappedReactionIds` (só o mestre) e o desfazer no turno (com a devolução
das ações e das reações trocadas), em §5 e §8.

## Mudanças da fase 3, PR 1

Resumo para o front (2026-12-13). Tudo acima já está escrito na forma nova.

| Antes | Agora |
|---|---|
| `disadvantage: true \| false` (sentido prejudicado, Debilitado) | `disadvantage: 0–10` (níveis; padrão 1). `bool` é recusado (`invalid_payload`) |
| `slowed.params.penalty` (penalidade na velocidade de movimento) | `slowed.params.disadvantage` (níveis, 1–10, padrão 1) em todo teste de Agilidade e Celeridade; `penalty` é recusado |
| `hpPerRound` (padrão 1) | `intensity` (padrão 10; 10 = 1 de Vida por round). Os efeitos gravados foram convertidos (×10) |
| `restrained` sem parâmetros | `by`, `holderId`, `difficulty`, `difficultyDisplayMode` ([Preso](#preso-restrained)) |
| Inconsciente sempre traz o Caído | `bringAlong: {"prone": false}` no `apply_status_effect` (e no status da falha de um teste) |
| — | `releaseSuggested` (só o mestre) no Preso por personagem |

Os dados gravados (efeitos, eventos do histórico, status das falhas de teste) foram migrados para a
forma nova: o front nunca recebe a forma antiga, nem no histórico.

## Mudanças da fase 3, PR 2

Resumo para o front (2026-12-19): **o que roda sozinho**. Regras na página viva
[`../../game/combate/efeitos-de-status.md`](../../game/combate/efeitos-de-status.md); o porquê, no plano
`docs/superpowers/plans/2026-12-19-skill-tests-phase-3-pr2.md` (decisões E1–E15). O **Congelando**
(`freezing`) usa a [barra de frio](#barra-de-frio) e nunca desconta Vida.

| Antes | Agora |
|---|---|
| `intensity` e `points` guardados, sem efeito | **cobrados**: a perda de Vida, a Cura de quem sangra desacordado e as recuperações rodam a cada round de status (abaixo) |
| — | `reserve` (só leitura) no Sangrando, Queimando e Envenenado |
| sentido e Debilitado sem saída | `exit`, `points` e `recoveryTest` ([abaixo](#a-saída-do-sentido-e-do-debilitado-exit)) |
| Lesionado com 1 nível por parte | `injuryLevels` (níveis por parte marcada) |
| `edit_status_effect` recusava `intensity: 0` | aceita no Sangrando, Queimando e Envenenado: o efeito sai, com o último desconto |
| reaplicar o que o personagem já tem = `status_effect_exists` | no Sangrando, Queimando, Envenenado e Atordoado **soma** no existente (evento `edited`) |
| — | o Atordoado pelo dano (Tenacidade contra o dano final), no golpe e na falha de um teste |
| tratar e sair do Preso lidos pelo mestre | um teste da corrente **contra o efeito** (`against`) — ver [`match-skill-tests.md`](match-skill-tests.md#mudanças-da-fase-3-pr-2) |

### O round de status

1 round de status = **1 segundo da história** (a regra do relógio). O servidor guarda uma marca por
partida, **"cobrado até"**, e cobra cada segundo depois dela **uma vez só**:

| Caminho | Quanto cobra | Detalhe |
|---|---|---|
| round disputado (`Race`) contado que fecha | 1 | no mesmo instante do `clock_changed` `kind: "round"`; sem prévia (a morte entra direto) |
| salto do relógio (`adjust_clock`, `set_clock`, `change_scene.storyAt`) | os segundos do salto | com perda de Vida, **prévia** antes ([`match-clock.md`](match-clock.md#mudanças-da-fase-3-pr-2)) |
| tempo real (relógio rodando) | segundo a segundo | pausa 1 segundo antes da perda que mataria |

**Quem é cobrado:** quem tem algum efeito que cobra e **não está Morto**. O `end_match` **não** cobra o
salto final. Um efeito aplicado agora só conta a partir do **próximo** segundo: um Sangrando aplicado com
o round disputado aberto não cobra no fechamento do turno, só no fechamento do round.

**Por segundo, por personagem, nesta ordem:**

1. **Perda de Vida** — para cada Sangrando, Queimando e Envenenado: barra = `reserve` + `intensity`;
   Vida perdida = barra ÷ 10 (para baixo); a nova `reserve` = o resto (0–9). Vida abaixo do mínimo da
   barra = **Morto** na hora, como no golpe. Vida abaixo de 0 por aqui **não** pede Vitalidade nem Cura.
2. **Cura de quem sangra desacordado** — o Inconsciente com Sangrando rola **Cura** (`Heal`); o total sai da `intensity` do Sangrando.
3. **Recuperações** — com `points` ≥ 1: Atordoado e Paralisado rolam **Tenacidade**, Atônito rola
   **Resiliência**, sentido e Debilitado com `exit: "recovery"` rolam o `recoveryTest`. O total sai dos
   `points`.
4. **Congelando** — a [barra de frio](#barra-de-frio) anda depois das recuperações.

Nos três primeiros passos, `intensity` ou `points` ≤ 0 = **o efeito sai**. A intensidade zerada faz o **último desconto**: `reserve`
de 5 a 9 tira mais 1 de Vida (de 0 a 4, nada). `points` ausente (não definidos) = não se recupera sozinho.
Quem morre num segundo para ali: não rola nada depois. Os testes desses passos são **testes automáticos**
([`automatic_tests`](match-skill-tests.md#automatic_tests)); os dados caem uma vez, no instante da cobrança.

**A sobra** (quanto o teste que zerou os `points` passou deles) vira bônus na velocidade do **próximo ato**
do personagem que cobra alguma barra (ação ou reação; metade em cada barra numa ação combinada, para baixo)
**só na cobrança do round disputado**; no tempo real e no salto do relógio ela se perde. Ela vive como os
modificadores do duelo: as ações dele na fila já a mostram (`action_queued` ao mestre quando o round
fecha) até o primeiro ato gastá-la, e ela se perde quando o fluxo para (o round volta a livre, troca de
cena, fim da partida, round disputado em que ele podia agir e não agiu). O bônus entra no total da velocidade, sem campo próprio no fio; o teste mostra a
sobra em `leftover`.

**O que o front recebe numa cobrança** (só o que mudou; as mensagens de sempre):

| Mensagem | Para quem | Quando |
|---|---|---|
| [`character_hp_changed`](match-combat-ws.md#character_hp_changed) | quem vê a barra | Vida perdida (uma por personagem por cobrança, com o total perdido nela) |
| `action_cancelled` (`byStatus`) | o mestre e o dono da ação | quem morreu perde a fila, como no fechamento do turno |
| [`status_effects_updated`](#8-status_effects_updated) | por destinatário, como sempre | `intensity`, `points` ou `reserve` mudaram, um efeito saiu, o Morto entrou |
| [`automatic_tests`](match-skill-tests.md#automatic_tests) | por leitor | os testes da cobrança |
| `action_queued` | o mestre | uma ação da fila mudou de velocidade (a sobra, uma recuperação que tirou um bloqueio) |
| `resolution_updated` | o mestre | com turno aberto, a cobrança tocou alguém dele (Vida, status, a reação de quem morreu trocada pela sentada) |

Ordem, na pista direta de cada destinatário: `character_hp_changed` → `action_cancelled` →
`status_effects_updated` → `automatic_tests`. A gravação termina **antes** da primeira mensagem. A do
round disputado vai na transação do comando que fechou o round. A do salto do relógio, da troca de cena e
do tempo real é gravada **na hora, mesmo com turno aberto** (a marca "cobrado até" mora no retrato do
relógio; ver [`match-clock.md`](match-clock.md#mudanças-da-fase-3-pr-2)), com eventos sem `turnId`. Sem garantia de ordem contra o `clock_changed` e o `round_closed`, que vão pela pista
de broadcast.

### Parâmetros novos e mudados

| `kind` | Campo | Entrada | Saída |
|---|---|---|---|
| `bleeding` `burning` `poisoned` | `reserve` (int, 0–9) | **ignorado** (só leitura; a edição mantém a reserva que o efeito tem) | **sempre presente** (`0` inclusive), a quem vê o status. O `freezing` não tem |
| `bleeding` `burning` `poisoned` | `intensity` | aplicar: ≥ 1, padrão 10 (igual); **editar: ≥ 0** — `0` tira o efeito, com o último desconto | ≥ 1 (um efeito com 0 já saiu) |
| `sense` `weakened` | `exit`, `points`, `recoveryTest` | [abaixo](#a-saída-do-sentido-e-do-debilitado-exit) | idem |
| `injured` | `injuryLevels` (mapa parte → int) | opcional; só as partes marcadas em `injuries`; cada uma de 1 a 10; parte ausente = 1 | **sempre presente**, com **todas** as partes marcadas (o padrão 1 já posto) |

```json
{ "kind": "bleeding", "params": { "intensity": 13, "reserve": 7 } }
{ "kind": "injured", "params": { "injuries": { "attack": "hurt", "movement": "disabled" }, "injuryLevels": { "attack": 1, "movement": 3 } } }
{ "kind": "sense", "sense": "vision", "params": { "level": "impaired", "disadvantage": 1, "penalty": 0, "exit": "recovery", "points": 12, "recoveryTest": { "skill": "Tenacity" } } }
{ "kind": "weakened", "aptitude": "mental", "params": { "disadvantage": 2, "penalty": 0, "exit": "cause" } }
```

**Lesionado.** `injuryLevels` guarda os níveis do machucado, inclusive em partes `disabled`.
Cada teste da parte recebe esses níveis de desvantagem em `hurt` e `max(3, níveis guardados)` em
`disabled`. O aviso ao mestre continua em `statusNotes`. A tela só pede o número em `hurt`.
Ao substituir `params` na edição, reenvie os níveis guardados mesmo quando a parte passar a
`disabled`. Por exemplo, 5 continua pesando 5. Sem nível enviado, a parte guarda 1 e, se
inutilizada, pesa 3.

#### A saída do sentido e do Debilitado (`exit`)

| Campo | Valores | Regra |
|---|---|---|
| `exit` | `cause` (padrão) · `recovery` · `treatment` | as três saídas da página viva: enquanto a causa durar, até o corpo se recuperar, até ser tratado. Os sentidos e Debilitados gravados antes voltam como `cause` |
| `points` | int ≥ 1 | **só com `recovery`**; ausente = não definidos (não se recupera sozinho até o mestre definir) |
| `recoveryTest` | um `subject` ([`match-skill-tests.md` §3](match-skill-tests.md#assunto-subject)): `{ "skill": … }` **ou** `{ "attribute": … }`, `face` só com `Tact` | **só com `recovery`**; ausente = `{ "skill": "Tenacity" }`. Na saída de um `recovery` vem sempre (com o padrão posto) |

Só o `recovery` desconta sozinho. `cause` e `treatment` saem pelo mestre (tirar o efeito).

### Reaplicar soma

Em **Sangrando, Queimando e Envenenado**, `apply_status_effect` soma a `intensity` e mantém a
`reserve`. Em **Atordoado**, soma os `points`. O efeito mantém o mesmo `id`. Em um lote, cada
personagem que já tem o efeito recebe a soma e os demais recebem um efeito novo, tudo ou nada.

Na soma do mestre, `alias` e `visibility` seguem as mesmas regras de [`edit_status_effect`](#edit_status_effect).
Cada campo enviado substitui o anterior. Omitir um campo preserva o valor **de cada personagem**.
Use `"alias": ""` para limpar e `"visibility": {"mode":"default"}` para voltar ao padrão do tipo.
Na soma automática por falha de teste ou atordoamento depois do dano, só o número muda.

- **Atordoado sem pontos.** Pontos ausentes contam como 0 na soma. Se o mestre mudar só o apelido
  ou a visibilidade, a edição vale. Sem mudança, não há evento nem mensagem.
- **Histórico.** A soma grava um único evento `edited` com o apelido e a lista resultantes e o
  `actionId` do pedido, se houver.
- **Mensagem.** Quem enxerga o personagem e ganha ou perde acesso recebe `status_effects_updated`
  com a nova lista de efeitos visíveis, inclusive `[]` se perdeu o último.
- Os outros tipos seguem recusando com `status_effect_exists`.

### Editar para intensidade 0 e tirar

- `edit_status_effect` com `intensity: 0` num Sangrando, Queimando ou Envenenado tira o efeito **com o
  último desconto** (`reserve` 5–9 → −1 de Vida). Grava **um** evento `removed`, com o efeito como ficou
  (`intensity: 0`). Se houve desconto: `character_hp_changed` (quem vê a barra) antes do
  `status_effects_updated`; se ele matou, o Morto entra como no fechamento do turno.
- `intensity: 0` no `apply_status_effect` e no `freezing` continua recusado
  (`A intensidade precisa ser 1 ou mais.`).
- `remove_status_effect` **não** dá desconto.

### O que a cobrança grava no histórico

Cada cobrança vira um evento `statusTick` ([`match-history.md`](match-history.md#mudanças-da-fase-3-pr-2)).
Os efeitos que ela mexe também ganham eventos `statusEffect`, **sem `actionId`** e com **`tickId`** (o
`uuid` do `statusTick` que os causou):

| O que a cobrança fez | Evento |
|---|---|
| `intensity` ou `points` desceram (Cura, recuperação) | `edited` |
| só a `reserve` mudou | **nenhum** (a reserva muda a cada segundo; o `statusTick` já conta a Vida perdida) |
| o efeito saiu (zerou) | `removed` |
| o Morto entrou | `applied` (`dead`) |

### Erros novos

| `code` | Mensagem | Quando |
|---|---|---|
| `status_effect_invalid` | `Essa saída não existe.` | `exit` desconhecido |
| `status_effect_invalid` | `Só a saída por recuperação tem pontos.` | `points` com `exit` ausente, `cause` ou `treatment` |
| `status_effect_invalid` | `Só a saída por recuperação tem teste.` | `recoveryTest` sem `exit: "recovery"` |
| `status_effect_invalid` | `Esse teste de recuperação não existe.` | `recoveryTest` sem `skill` nem `attribute`, com os dois, com nome desconhecido ou `face` fora do `Tact` |
| `status_effect_invalid` | `Só as partes marcadas têm níveis.` | chave de `injuryLevels` que não está em `injuries` (ou que não é parte) |
| `status_effect_invalid` | `Os níveis da lesão vão de 1 a 10.` | valor de `injuryLevels` fora da faixa |
| `status_effect_invalid` | `A intensidade precisa ser 0 ou mais.` | `edit_status_effect` com `intensity` negativa no Sangrando, Queimando ou Envenenado |

## Atordoado pelo dano que volta

Ao fechar um turno com devolução de dano, o atacante vivo testa Tenacidade uma vez
contra a soma positiva recebida. O teste usa `cause: "hit"` e o ID da ação original.
O resultado aparece em `return.stun` para os leitores do teste. O Atordoado acumula
os pontos da falha e retira ações incompatíveis da fila pelas mesmas regras do golpe.
Ver [a resolução do combate](match-combat-ws.md).

## Preso pelo agarrão

O fechamento pode aplicar `restrained` com `params.by: "character"` e
`params.holderId` igual ao UUID da ficha de quem agarrou, sem CD. O evento
pertence ao turno e segue a visibilidade de quem segura. No WS, quem não percebe
o personagem não recebe seu identificador. O mestre pode vetar a previsão em
[`edit_action`](match-combat-ws.md#agarrar). O veto não remove um Preso anterior.

### Como o vínculo termina

- O preso ou um aliado declara [um teste contra o efeito](match-skill-tests.md#sair-de-um-agarrão).
  A oposição de quem segura pertence ao teste. O status continua sem CD.
  Um empate mantém o vínculo e, no fluxo disputado, impede novas tentativas contra ele até o próximo round.
- Quem segura pode escolher [Soltar](match-combat-ws.md#soltar) mesmo sem
  `releaseSuggested`. O mestre continua podendo remover o efeito diretamente.

Ao sair por ação, o Preso some de `status_effects_updated` e o evento
`removed` identifica a ação. A abertura revalida o vínculo. Uma ação que
perdeu seu vínculo enquanto aguardava na fila não remove outro.

## Barra de frio

Na fase 3, PR 3, `freezing` usa o tempo da história. A entrada por Tenacidade é um pedido do
mestre com CD à escolha dele e Congelando como consequência da falha. Aplicar diretamente
pressupõe que a entrada já foi resolvida. Em ambos os casos, escolha um ritmo em `params`.

| Situação | Exemplo de `params` na aplicação | Segundos por ponto |
|---|---|---|
| No frio | `{"intensity":5}` | 600, 240, 120, 60 ou 30 nos níveis 1 a 5 |
| Nen | `{"cold":{"mode":"cold","intervalSeconds":17}}` | intervalo inteiro positivo escolhido pelo mestre |
| Abrigado | `{"cold":{"mode":"sheltered","bar":3}}` | 600 |
| Aquecido | `{"cold":{"mode":"warmed","bar":30,"step":5}}` | 240 |
| Tratado | `{"cold":{"mode":"treated","bar":8,"step":2}}` | 120 |

- `cold.mode` assume `cold` quando omitido. No frio, envie exatamente um de `intensity` e
  `cold.intervalSeconds`. Ao aquecer, omita ambos. Combinações inválidas dão `status_effect_invalid`.
- Na aplicação, `cold.bar` é um inteiro ≥ 0 e `cold.step` um inteiro de 0 a 5. O padrão de ambos é
  zero. O mestre pode informar um sem o outro. Começar aquecendo exige barra positiva.
- Em `edit_status_effect`, envie o ritmo completo quando trocar `params`. A edição mantém a barra
  e o degrau atuais, mesmo se o pedido trouxer outros valores. Mudar a duração ou a direção
  reinicia o intervalo. Voltar ao frio zera as descidas parciais.
- O servidor ignora os três contadores na entrada. Na saída, `cold.elapsed` são segundos já
  corridos no intervalo, `cold.descents` são as descidas acumuladas para retirar um degrau e
  `cold.unconsciousRises` são as subidas após a chegada ao degrau 5.

Exemplo de `params` do efeito ativo a um segundo da primeira subida no frio extremo.

```json
{
  "intensity": 5,
  "cold": {
    "mode": "cold",
    "bar": 0,
    "step": 0,
    "elapsed": 29,
    "descents": 0,
    "unconsciousRises": 0
  }
}
```

Cada subida testa a perícia do próximo degrau contra a nova barra. A primeira é Tenacidade
contra 1. No degrau 5, a 30ª subida posterior causa morte sem teste e sem descontar Vida.
Aquecer pausa essa contagem. Sair do degrau ou desfazer a morte a zera.

A cada cinco descidas sai um degrau, em ordem inversa. Zerar a barra ou remover Congelando
retira de uma vez o que ainda veio do frio. Outras causas e Caído ficam. O toque dormente
acrescentado ao Tato de outra causa pesa apenas um nível de desvantagem, independentemente
da penalidade ou anulação das outras faces. Ver a [escada completa](../../game/combate/efeitos-de-status.md#sobrevivência).

O efeito é visível por padrão ao mestre e ao dono. Ver Inconsciente ou Morto por si só não revela
a barra. Os vínculos internos de causa ficam fora do fio. Efeitos ativos e consequências pendentes
anteriores à mudança retomam no nível 1, barra e degrau zero. Eventos antigos preservam a
intensidade histórica e podem não ter `cold`.

## Guarda aberta por falha da Carga

Uma falta de 10 ou mais no [golpe carregado](match-skill-tests.md#golpe-carregado)
pode aplicar `openGuard` na abertura mesmo com `breaks: false`. A corrente
não duplica nem remove uma Guarda aberta que já existia. Essa falha não
gera teste de Tenacidade nem Lesionado. O dano efetivo do golpe segue
as regras comuns de atordoamento.


## Guarda aberta pela corrente (23/12/2026)

Uma queda em teste corporal pode produzir `openGuard` em `status_effects_updated`.
A queda em percepção interrompe a corrente sem abrir a Guarda. Uma Carga com falta de 10
abre a Guarda e preserva o golpe. A retirada de uma causa respeita outras correntes e
o efeito preexistente. Para saber se cabe contra-atacar, consulte as opções do
[contrato de combate](match-combat-ws.md). Ter o status, sozinho, não decide.


### Leitores de Escondido e empurrão

O mestre pode aplicar `hidden` sem CD e escolher `visibility` no efeito. Quando há uma
tentativa vigente, use [`set_perception_viewers`](match-skill-tests.md#comandos-do-mestre)
com o id dela. `edit_status_effect.visibility` para esse efeito é recusado. A concessão
vale para a peça e o ícone. Outros efeitos, Vida, Stamina e Aura continuam com suas
próprias regras de acesso. Retirar o efeito no turno da Furtividade não desfaz a
observação nem a proteção do registro original.

No corpo a corpo com [`keep`](match-combat-ws.md#set_hidden_attack_policy), a
percepção bem-sucedida acrescenta o jogador à lista dessa tentativa na abertura.
A lista de `hidden` e o ícone seguem a mesma regra de uma liberação do mestre.
Se uma fuga tirar a peça de vista no fechamento, o servidor respeita o mapa da
chegada ao enviar os avisos de mudança de visibilidade.

Em `enqueue_master_action`, `move.forced: true` identifica um empurrão de peça já
presente. O destino em `move.position` é absoluto. Trocar de casa gera Furtividade
com `bias: -1` em quem estava Escondido. A correção pelo mestre usa `edit_stealth`.
Sem `forced`, mover a peça por esse comando é um ajuste de posição. O campo não
cabe na declaração de movimento de personagem.
