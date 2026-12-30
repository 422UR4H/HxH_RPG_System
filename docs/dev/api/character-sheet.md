# Character Sheet API

> Todos os corpos de request/response usam **camelCase**. Todas as respostas de
> objeto único (`create`, `get`, `update`) vêm envelopadas em
> `{ "characterSheet": {...} }`; a listagem vem envelopada em
> `{ "characterSheets": [...] }`. Rotas registradas em
> `internal/app/api/sheet/routes.go` e `internal/app/api/submission/routes.go`.

## POST /charactersheets — Criar ficha

**Auth:** JWT obrigatório

### Request

```json
{
  "campaignUuid": "uuid | null",
  "profile": {
    "nickname": "Gon",
    "fullname": "Gon Freecss",
    "alignment": "Chaotic-Good",
    "description": "Descrição longa opcional",
    "briefDescription": "Máx 255 caracteres",
    "birthday": "0000-05-15T00:00:00Z",
    "age": 12
  },
  "characterClass": "Hunter",
  "skillsExps": { "Vitality": 3 },
  "proficienciesExps": { "Sword": 2 },
  "attributePoints": { "Resistance": 2, "Agility": 1, "Judgment": 1 }
}
```

- `campaignUuid`: opcional.
  - `null`/ausente → a ficha é criada **livre**, pertencente ao usuário autenticado (`playerUuid` na resposta).
  - presente → a ficha é criada **diretamente vinculada a uma campanha**, pertencente ao mestre autenticado (`masterUuid` na resposta); o back-end valida que o usuário é de fato o mestre daquela campanha e que a campanha existe. `campaign.ErrNotCampaignOwner` e `campaign.ErrCampaignNotFound` são ambos construídos via `domain.NewValidationError` (`internal/application/campaign/error.go`) e o handler (`internal/app/api/sheet/create_character_sheet.go`) não tem `case` explícito para nenhum dos dois — caem no `case errors.Is(err, domain.ErrValidation)`, resultando em **`422`, não `403`** (ver tabela de respostas).
- `profile`: objeto `ProfileRequest` (ver validações abaixo). `avatarUrl`/`coverUrl` também podem ser enviados aqui (opcionais), embora normalmente sejam setados depois via `PATCH /charactersheets/{uuid}/profile`.
- `characterClass`: nome de uma classe válida (ex.: `Hunter`, `Swordsman`, `Ninja`...).
- `skillsExps`: `map[string]int`. Chave deve bater **exatamente** (case-sensitive) com um `SkillName` conhecido (ex.: `Vitality`, `Accuracy`, `Focus`). Valor é EXP a aplicar na skill na criação.
- `proficienciesExps`: `map[string]int`. Chave é um nome de arma (`WeaponName`, ex.: `Sword`, `Dagger`, `Bow`). **Quirk verificado no código:** o back-end força a primeira letra da chave para maiúscula antes de resolver o enum (`strings.ToUpper(k[:1]) + k[1:]`) — então `"sword"` e `"Sword"` funcionam igual, mas `skillsExps` **não** tem esse tratamento (precisa vir exatamente como o enum).
- `attributePoints`: opcional, `map[string]int`. Chave é um `AttributeName`; nome que não existe no enum → `400`. Valores `<= 0` são silenciosamente ignorados. Mapa ausente ou vazio: nada é validado e os primários ficam em 0. Com pontos (`ApplyInitialAttributePoints`, ver `docs/dev/character-sheet/abilities-attributes.md` §7):
  - só **primários** físicos (`Resistance`, `Agility`, `Flexibility`, `Sense`) e mentais (`Resilience`, `Adaptability`, `Judgment`, `Creativity`). Secundário (`Strength`, `Celerity`, `Dexterity`, `Constitution`) ou espiritual (`Flame`, `Conscience`) → `422`;
  - a soma dos físicos tem de ser **igual** ao nível de `Physicals`, e a dos mentais **igual** ao de `Mentals` (níveis já com a experiência da classe; o front os lê do preview). Qualquer diferença → `422` (`invalid distribution points`).
- A criação não recebe `categories` nem `initialHexValue`. A consolidação para definir o Nen ainda está em construção.

**Sobre `profile.birthday`:**
- Obrigatório (`Validate()` rejeita `time.Time` zero).
- Formato RFC3339.
- O front-end envia com ano `0000` (ex.: `"0000-05-15T00:00:00Z"`).
- O back-end sobrescreve o ano para `0` internamente (`time.Date(0, mês, dia, ...)`); o campo real relevante nesta etapa é dia e mês.
- O ano de nascimento definitivo é calculado e preenchido no aceite da ficha (ver `POST /submissions/{sheet_uuid}/accept`).

**Outras validações de `profile` (`CharacterProfile.Validate()`):**
- `nickname`: 3–10 caracteres (não bytes); **não aceita emoji** (`ErrNicknameHasEmoji`, 422).
- `fullname`: 6–32 caracteres (não bytes); **não aceita emoji** (`ErrFullNameHasEmoji`, 422).
- `briefDescription`: máx. 255 caracteres (não bytes); emoji é aceito.
- Os limites contam code points (como o `VARCHAR` do Postgres). Emoji simples (😀) conta 1; compostos contam mais (bandeira = 2, tom de pele = 2, família com ZWJ = 5).
- `age`: `>= 0`.
- `alignment`: opcional; se enviado, deve seguir o formato `"<Eixo1>-<Eixo2>"` com `Eixo1 ∈ {Lawful, Neutral, Chaotic}` e `Eixo2 ∈ {Good, Neutral, Evil}` (ex.: `"Chaotic-Good"`).

### Response 201

Envelope `{ "characterSheet": {...} }` — ver shape completo em [Shape de `characterSheet`](#shape-de-charactersheet) abaixo.

### Respostas

| Status | Situação |
|--------|----------|
| 201 | Ficha criada com sucesso |
| 400 | UUID da campanha inválido, enum inválido (classe/skill/proficiência/atributo) |
| 409 | Nickname já existe |
| 404 | Classe de personagem não encontrada |
| 403 | Limite de fichas atingido (jogador) |
| 422 | Perfil inválido (birthday ausente, nickname/fullname fora do tamanho ou com emoji, alignment mal formatado, etc.) / `attributePoints` inválido (atributo não primário, ou soma ≠ nível de `Physicals`/`Mentals`) / usuário não é o mestre da campanha informada (`campaign.ErrNotCampaignOwner`) / campanha não encontrada (`campaign.ErrCampaignNotFound`) — ambos caem no fallback `domain.ErrValidation` do handler |

---

## POST /submissions/charactersheets/submit — Submeter ficha

**Auth:** JWT (player dono da ficha)

**Request:**
```json
{
  "sheetUuid": "uuid-v4",
  "campaignUuid": "uuid-v4"
}
```

### Respostas

| Status | Situação |
|--------|----------|
| 201 | Ficha submetida com sucesso |
| 403 | Usuário não é dono da ficha / mestre não pode submeter a própria ficha |
| 404 | Ficha ou campanha não encontrada |
| 409 | Ficha já submetida / nick já existe nesta campanha (aceito ou pendente) |

---

## POST /submissions/{sheet_uuid}/accept — Aceitar ficha

**Auth:** JWT (mestre da campanha)

Valida unicidade de nick na campanha (aceitos + submissions pendentes) antes de aceitar. Sem corpo de request.

Calcula e persiste o ano de nascimento (`CalcBirthYear` em `internal/application/submission/accept_sheet_submission.go`):

```
ref = campaign.storyCurrentAt ?? campaign.storyStartAt
birthYear = ref.year - age
se (birthday.month, birthday.day) > (ref.month, ref.day) [comparação lexicográfica]: birthYear -= 1
```

### Respostas

| Status | Situação |
|--------|----------|
| 200 | Ficha aceita com o ano correto em `birthday` |
| 403 | Usuário não é o mestre da campanha |
| 404 | Submissão ou campanha não encontrada |
| 409 | Nick já existe nesta campanha (outro personagem aceito ou pendente) |

---

## POST /submissions/{sheet_uuid}/reject — Rejeitar submissão

**Auth:** JWT (mestre da campanha)

Sem corpo de request.

### Respostas

| Status | Situação |
|--------|----------|
| 204 | Submissão rejeitada, sem corpo na resposta |
| 403 | Usuário não é o mestre da campanha |
| 404 | Submissão ou campanha não encontrada |

---

## POST /upload/presigned-url

**Auth:** Bearer JWT obrigatório

**Request:**
```json
{
  "fileType": "avatar",
  "sheetUuid": "uuid-v4"
}
```

- `fileType`: `"avatar"` | `"cover"` | `"map_bg"`.
- Para `"avatar"`/`"cover"`: exige `sheetUuid`.
- Para `"map_bg"`: exige `mapUuid` no lugar de `sheetUuid` (usado pelo domínio de mapas — fora do escopo deste documento, ver doc de mapas).

**Response 200:**
```json
{
  "uploadUrl": "https://...r2.cloudflarestorage.com/...",
  "publicUrl": "https://pub.r2.dev/avatar/uuid.webp"
}
```

A chave do objeto no R2 usa um UUID novo gerado no servidor (não o UUID da ficha), para garantir cache-busting no CDN a cada upload.

**Erros:**
- `400` - `sheetUuid`/`mapUuid` ausente ou inválido para o `fileType` informado
- `422` - `fileType` inválido
- `401` - Unauthorized
- `500` - Internal Server Error

---

## GET /charactersheets/{uuid}

**Auth:** Bearer JWT obrigatório

### Parâmetros de Query

- `include` (opcional): lista separada por vírgula. Se contiver `submission`, adiciona campo `submission` à resposta.

### Response 200

Envelope `{ "characterSheet": {...} }`.

<a id="shape-de-charactersheet"></a>
### Shape de `characterSheet`

```json
{
  "uuid": "...",
  "playerUuid": "...",
  "masterUuid": null,
  "campaignUuid": null,
  "submission": null,

  "characterClass": "Hunter",
  "categoryName": "",
  "profile": {
    "nickname": "Gon",
    "fullname": "Gon Freecss",
    "alignment": "Chaotic-Good",
    "description": "Descrição longa opcional",
    "briefDescription": "Máx 255 caracteres",
    "avatarUrl": "https://pub.r2.dev/avatar/uuid.webp",
    "coverUrl": "https://pub.r2.dev/cover/uuid.webp",
    "birthday": "0000-05-15T00:00:00Z",
    "age": 12
  },

  "characterExp": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "points": 0 },
  "talent": { "level": 0, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100 },
  "nenHexValue": null,

  "abilities": {
    "Physicals": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "bonus": 0 }
  },
  "physicalAttributes": {
    "Strength": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "points": 10, "value": 5, "power": 1 }
  },
  "mentalAttributes": {
    "Resilience": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "points": 0, "value": 0, "power": 0 }
  },
  "spiritualAttributes": {
    "Flame": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "power": 0 }
  },
  "physicalSkills": {
    "Vitality": { "level": 1, "exp": 3, "currExp": 3, "nextLvlBaseExp": 100, "value": 1 }
  },
  "mentalSkills": {},
  "spiritualSkills": {
    "Focus": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "value": 0 }
  },
  "principles": {
    "Ten": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "value": 0 }
  },
  "categories": {
    "Reinforcement": { "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100, "value": 0, "percent": 0 }
  },
  "commonProficiencies": {
    "Sword": { "level": 1, "exp": 2, "currExp": 2, "nextLvlBaseExp": 100 }
  },
  "jointProficiencies": {
    "<jointProficiencyName>": {
      "level": 1, "exp": 0, "currExp": 0, "nextLvlBaseExp": 100,
      "weapons": ["Sword", "Longsword"]
    }
  },
  "status": {
    "health": { "min": 0, "current": 20, "max": 20 },
    "stamina": { "min": 0, "current": 20, "max": 20 },
    "aura": { "min": 0, "current": 20, "max": 20 }
  }
}
```

Notas sobre o shape:
- `playerUuid` **xor** `masterUuid` fica presente (`omitempty`) conforme a origem da ficha — ver seção de criação acima.
- `campaignUuid` só aparece quando a ficha está vinculada a uma campanha.
- `nenHexValue` só aparece quando o hexágono de Nen da ficha já tem valor definido (`*int`, `omitempty`).
- As chaves de `abilities`/`physicalAttributes`/`mentalAttributes`/`spiritualAttributes`/`physicalSkills`/`mentalSkills`/`spiritualSkills`/`principles`/`categories`/`commonProficiencies` são os nomes reais dos enums (`AbilityName`, `AttributeName`, `SkillName`, `PrincipleName`, `CategoryName`, `WeaponName`), com a capitalização exata dos enums Go.
- `status` usa chaves em minúsculo (`health`, `stamina`, `aura` — via `strings.ToLower`), diferente de todos os outros mapas acima.
- A ficha completa pode trazer `status.aura` para cálculo antes do despertar. A barra só fica disponível quando `spiritualAttributes.Conscience.level` atinge 1. Na mesa, [o servidor já filtra as barras disponíveis](match-status-effects.md#barras-da-ficha-no-mapa).
- `status.health.min` é **negativo** e por ficha: `−⌊10 + nível de Vitality + valor de Resistance + bônus dos Físicos⌋` (ex.: `-40`). O HP pode descer até aí; **abaixo** dele o personagem morre na partida (status `dead`, ver [`match-status-effects.md`](match-status-effects.md#morto-dead)). `current` pode, portanto, ser negativo, e um golpe grande o deixa no valor exato (−40 continua −40). `stamina` e `aura` seguem com `min: 0`. O `min` vem da barra gravada: uma ficha gravada antes desta regra pode mostrar `min: 0` até a próxima gravação das barras. O front deve desenhar a barra com `[min, max]`, não com `[0, max]`.
- Toda entrada de "experiência" (abilities, atributos, skills, principles, categories, proficiências) compartilha o mesmo bloco base `{ level, exp, currExp, nextLvlBaseExp }`, cada tipo adicionando campos próprios (`bonus`, `points`/`value`/`power`, `percent`, `weapons`).
- A chave de `jointProficiencies` é um nome de grupo livre (string, não vinculado a um enum fixo) definido no domínio de proficiências conjuntas — não fabricamos um valor real aqui; consulte `internal/domain/entity/character_sheet/proficiency/proficiency_manager.go` para a lógica de criação desses grupos.

Quando `include=submission` é enviado e existe submissão pendente:

```json
{
  "...": "campos anteriores",
  "submission": {
    "campaignUuid": "...",
    "createdAt": "2026-05-17T12:00:00Z"
  }
}
```

ou `"submission": null` se nenhuma submissão está pendente.

### Erros

| Status | Situação |
|--------|----------|
| 200 | Ficha retornada (com ou sem submission) |
| 400 | UUID inválido |
| 403 | Acesso negado (não é o dono) |
| 404 | Ficha não encontrada |
| 500 | Internal Server Error |

---

## GET /charactersheets/{uuid}/combat-catalogue — Catálogo de combate da ficha

**Auth:** Bearer JWT obrigatório

Devolve o que **este personagem** sabe atacar com — não o catálogo do sistema. É a lista de
proficiências dele (`GetCommonProficiencies()`) mais o golpe corporal (`Fist`), sempre
presente mesmo sem proficiência treinada (nível `0`). Quando existir inventário isto vira "o
que ele carrega"; proficiência é hoje a melhor aproximação.

**Autorização reusa `IGetCharacterSheet`** — quem pode ler a ficha lê o catálogo dela; não há
uma terceira política de visibilidade para este endpoint.

Existe para a Fase 6 do front nunca mais precisar inventar um nome de perícia ou arma na mão
— foi assim que nasceu `combat_strength`, um identificador que não corresponde a nada no
domínio (nem `enum.SkillName`, nem `enum.WeaponName`); ver `docs/superpowers/specs/2026-09-20-backend-prep-front-combat-design.md`
§11. Este endpoint não conserta `combat_strength` no front — só dá ao front, dali em diante,
onde buscar os nomes reais.

### Response 200

```json
{
  "weapons": [
    { "name": "Fist", "dice": [6, 6, 4], "flatDamage": 0, "defenseBonus": 0, "proficiencyLevel": 0 },
    { "name": "Sword", "dice": [10, 4], "flatDamage": 2, "defenseBonus": 0, "proficiencyLevel": 4 }
  ],
  "skills": ["Vitality", "Energy", "Defense", "Force", "Grab", "Charge", "..."]
}
```

(`dice`/`flatDamage`/`defenseBonus` de `Fist` e `Sword` acima são os valores reais do
catálogo padrão em `weapons_factory.go`, não placeholders.)

| Campo | Notas |
|---|---|
| `weapons[]` | Uma entrada por arma que o personagem sabe empunhar, **mais `Fist`, sempre**. `Fist` nunca duplica: se a ficha já tem proficiência nele, o nível real substitui o `0` semeado por padrão — uma regra só, não duas. |
| `weapons[].dice`, `.flatDamage`, `.defenseBonus` | Lidos do catálogo de armas (`item.WeaponsManager`), não recalculados no front — a bottom sheet precisa mostrar o que a arma faz **antes** do jogador escolher, e duplicar esta tabela no front é como as duas pontas começam a divergir. |
| `weapons[].proficiencyLevel` | Nível de proficiência **desta ficha** na arma. |
| `weapons` | Ordem **estável**: itera `enum.GetAllWeaponNames()`, não o mapa de proficiências — um mapa Go embaralha a ordem a cada request, e a lista trocando de ordem faz a bottom sheet "dançar". |
| `skills` | O **vocabulário** que o wire do combate aceita (`enum.AllSkillNames()`), não um menu — a Fase 6 não desenha seletor de perícia porque a corrente de testes ainda não é executada pelo motor (ver `docs/dev/match/flows/05-lacunas.md`). Existe só para o front nunca mais inventar uma string. |

Uma proficiência numa arma que o catálogo não reconhece é pulada da lista (com log de aviso
no servidor) em vez de derrubar a resposta inteira — falta de dado, não falta de request.

### Erros

| Status | Situação |
|--------|----------|
| 200 | Catálogo retornado |
| 400 | UUID inválido |
| 403 | Acesso negado (mesma regra de `GET /charactersheets/{uuid}`) |
| 404 | Ficha não encontrada |
| 500 | Internal Server Error |

---

## GET /charactersheets — Listar fichas do usuário

**Auth:** Bearer JWT obrigatório

Retorna as fichas do jogador autenticado, no shape de summary privado (ver [Shapes de summary](#shapes-de-summary)).

### Response 200

```json
{
  "characterSheets": [
    {
      "uuid": "...",
      "playerUuid": "...",
      "nickName": "Gon",
      "avatarUrl": "https://pub.r2.dev/avatar/uuid.webp",
      "createdAt": "2026-05-17T12:00:00Z",
      "updatedAt": "2026-05-17T12:00:00Z",
      "fullName": "Gon Freecss",
      "alignment": "Chaotic-Good",
      "characterClass": "Hunter",
      "birthday": "0000-05-15",
      "categoryName": "",
      "level": 1,
      "points": 0,
      "currExp": 0,
      "nextLvlBaseExp": 100,
      "talentLvl": 0,
      "physicalsLvl": 1,
      "mentalsLvl": 1,
      "spiritualsLvl": 1,
      "skillsLvl": 1,
      "stamina": { "min": 0, "current": 20, "max": 20 },
      "health": { "min": 0, "current": 20, "max": 20 }
    }
  ]
}
```

### Erros

| Status | Situação |
|--------|----------|
| 200 | Lista retornada (vazia se não houver fichas) |
| 400 | Bad Request |
| 401 | Unauthorized |
| 500 | Internal Server Error |

---

## POST /charactersheets/{uuid}/nen-hexagon/{method}

O dono usa JWT e envia a requisição sem corpo. `increase` avança uma posição e
`decrease` recua uma. Cada chamada bem-sucedida move o hexágono de novo.
A ficha de jogador precisa estar livre. O mestre pode editar seus NPCs.

### Response 200

Ao aumentar de 599 para 0, a resposta é

```json
{
  "currentHexValue": 0,
  "categoryName": "Reinforcement",
  "percentList": {
    "Reinforcement": 100,
    "Transmutation": 80,
    "Materialization": 60,
    "Specialization": 0,
    "Manipulation": 60,
    "Emission": 80
  }
}
```

### Erros

| Status | Situação |
|--------|----------|
| 400 | UUID inválido |
| 401 | JWT ausente ou inválido |
| 404 | Ficha não encontrada |
| 422 | Submissão pendente ou aceita, mesmo sem hexágono iniciado. O `detail` é “Não é possível alterar o hexágono de Nen de uma ficha submetida ou aceita.” |
| 422 | Hexágono ainda não iniciado em ficha editável ou método inválido |
| 500 | Falha interna |

---

## PATCH /charactersheets/{uuid}

**Auth:** Bearer JWT (apenas o dono da ficha)

O jogador pode editar sua ficha quando ela está livre, sem campanha e sem submissão.
O mestre pode editar seu NPC na campanha. A edição mantém o vínculo da ficha.

### Request

**Mesmo formato exato que `POST /charactersheets`** — o handler reutiliza o mesmo `CreateCharacterSheetRequestBody` (verificado em `internal/app/api/sheet/update_character_sheet.go`: `Body CreateCharacterSheetRequestBody`). Isso inclui `campaignUuid`, `profile`, `characterClass`, `skillsExps`, `proficienciesExps` e `attributePoints` — todos com as mesmas regras de validação do create.

**Exceção: `campaignUuid` é ignorado no update.** `UpdateCharacterSheetUC.UpdateCharacterSheet` (`internal/application/character_sheet/update_character_sheet.go`) nunca lê `input.CampaignUUID` — a ficha atualizada é reconstruída com `rel.CampaignUUID`, obtido do registro existente no banco (`rel, err := uc.repo.GetCharacterSheetRelationshipUUIDs(...)`, ~linha 83). Ou seja, qualquer valor de `campaignUuid` enviado no corpo do PATCH é silenciosamente descartado — **PATCH não move uma ficha entre campanhas**.

```json
{
  "campaignUuid": null,
  "profile": {
    "nickname": "Gon",
    "fullname": "Gon Freecss",
    "alignment": "Chaotic-Good",
    "description": "Descrição longa opcional",
    "briefDescription": "Máx 255 caracteres",
    "birthday": "0000-05-15T00:00:00Z",
    "age": 12
  },
  "characterClass": "Hunter",
  "skillsExps": {},
  "proficienciesExps": {},
  "attributePoints": {}
}
```

### Response 200

Retorna a ficha atualizada em `{ "characterSheet": {...} }` (mesmo formato de `GET /charactersheets/{uuid}`, sem `submission`).
Uma alteração de apelido conserva a Vida, a Stamina e a Aura atuais. A resposta inclui
os gastos já gravados quando a edição atualiza a ficha. Veja [edição da ficha](../character-sheet/status.md#edição-da-ficha).

### Erros

| Status | Situação |
|--------|----------|
| 200 | Ficha atualizada |
| 400 | UUID ou dados inválidos |
| 403 | Acesso negado (não é o dono) |
| 404 | Ficha ou classe de personagem não encontrada / campanha não encontrada |
| 422 | Ficha de jogador em campanha ou com submissão (`ErrCharacterSheetNotFreeToManage`), ou perfil inválido |
| 500 | Internal Server Error |

---

## DELETE /charactersheets/{uuid}

**Auth:** Bearer JWT (apenas o dono da ficha)

**Pré-condição:** Ficha deve estar livre (sem campanha e sem submissão pendente). Caso contrário, retorna `422 ErrCharacterSheetNotFreeToManage`.

### Response 204

Ficha deletada com sucesso. Nenhum corpo na resposta.

### Erros

| Status | Situação |
|--------|----------|
| 204 | Ficha deletada |
| 400 | UUID inválido |
| 403 | Acesso negado (não é o dono) |
| 404 | Ficha não encontrada |
| 422 | Ficha não está livre para deletar (está em campanha ou com submissão pendente) |
| 500 | Internal Server Error |

---

## PATCH /charactersheets/{uuid}/profile

**Auth:** Bearer JWT (apenas o dono da ficha)

**Request:**
```json
{
  "avatarUrl": "https://...",
  "coverUrl": "https://...",
  "briefDescription": "Máx 255 caracteres"
}
```

> **Partial update de verdade.** O repositório
> (`internal/gateway/pg/sheet/update_character_sheet_profile.go`) usa
> `COALESCE($1, cp.avatar_url)` / `COALESCE($2, cp.cover_url)` /
> `COALESCE($3, cp.brief_description)` no `UPDATE`. Como os três campos do
> request body são ponteiros (`*string`), Go não distingue "campo omitido" de
> "campo enviado como `null`" no *unmarshal* — ambos chegam `nil` no handler —
> então **omitir um campo (ou o front-end enviar `undefined`, que
> `JSON.stringify` remove do body) deixa a coluna correspondente intacta no
> banco.** Envie `{ "avatarUrl": "..." }` sozinho e `coverUrl` /
> `briefDescription` continuam como estavam.
>
> **Limitação conhecida:** não existe hoje forma de **limpar** um campo
> (mandar `null` explicitamente não zera mais a coluna — vira sinônimo de
> "não mexe"). Isso é aceitável enquanto não existir UI de "remover avatar"
> ou similar; se um dia existir, este endpoint vai precisar de um sentinela
> (ex.: string vazia) ou de um endpoint dedicado para clear.

**Response:** 204 No Content

**Erros:**
- `400` - Bad Request (UUID inválido)
- `401` - Unauthorized
- `404` - ficha não encontrada ou não pertence ao usuário
- `422` - `briefDescription` com mais de 255 caracteres (mesmo limite de `profile.briefDescription` no create/update)
- `500` - Internal Server Error

---

## GET /classes — Listar classes de personagem

**Auth:** Bearer JWT obrigatório

Lista as classes disponíveis, cada uma com a ficha-modelo (EXP inicial que a
classe concede) e a distribuição permitida. As classes são montadas na
inicialização da API com `BuildClassSheet` (ficha completa; ver
`docs/dev/character-sheet/factory.md`).

### Response 200

```json
{
  "characterClasses": [
    {
      "profile": {
        "name": "Monk",
        "alignment": "Lawful-Good",
        "description": "...",
        "briefDescription": "..."
      },
      "abilities": {
        "Physicals": { "level": 2, "exp": 40, "currExp": 10, "nextLvlBaseExp": 60, "bonus": 0.2 }
      },
      "attributes": {
        "Resistance": { "level": 1, "exp": 12, "currExp": 12, "nextLvlBaseExp": 20, "points": 0, "power": 1 },
        "Flame":      { "level": 1, "exp": 8,  "currExp": 8,  "nextLvlBaseExp": 14, "points": 0, "power": 1 }
      },
      "skills": {
        "Vitality": { "level": 1, "exp": 5, "currExp": 5, "nextLvlBaseExp": 10, "value": 3 },
        "Focus":    { "level": 1, "exp": 8, "currExp": 8, "nextLvlBaseExp": 10, "value": 2 }
      },
      "jointSkills": {},
      "proficiencies": { "Sword": { "level": 1, "exp": 3, "currExp": 3, "nextLvlBaseExp": 8 } },
      "jointProficiencies": [
        { "name": "Weapons", "level": 1, "exp": 3, "currExp": 3, "nextLvlBaseExp": 8 }
      ],
      "indicatedCategories": ["Reinforcement", "Emission"],
      "distribution": {
        "skillPoints": [210, 127],
        "proficiencyPoints": [{ "level": 5, "exp": 210 }],
        "skillsAllowed": ["Vitality"],
        "proficienciesAllowed": ["Sword"]
      },
      "definition": {
        "skillsExps": { "Vitality": 210, "Focus": 127 },
        "attributesExps": { "Resilience": 127 },
        "proficienciesExps": { "Sword": 127 },
        "jointProficiencies": [{ "name": "Weapons", "weapons": ["Sword", "Katana"] }],
        "jointProfExps": { "Weapons": 328 }
      }
    }
  ]
}
```

(Os números do exemplo são ilustrativos.)

- As chaves de `abilities`, `attributes` e `skills` são os **nomes do enum Go**
  (`Physicals`, `Resistance`, `Vitality`...), com a capitalização exata — não camelCase.
- Uma entrada só aparece quando tem **EXP > 0**; classes sem EXP numa entrada a omitem.
- Atributos espirituais (`Flame`, `Conscience`) e perícias espirituais
  (`Focus`, `WillPower`, `SelfKnowledge`, `Coa`, `Mop`, `Aop`) podem aparecer,
  assim como a ability `Spirituals`, quando a classe concede EXP espiritual.
  Atributos espirituais não têm pontos distribuíveis: `points` é sempre `0`.
- `distribution` é omitido quando a classe não tem distribuição.
- `indicatedCategories` lista todas as categorias Nen quando a classe não indica nenhuma.
- `jointProficiencies` (a ficha-modelo calculada) vem ordenado por `name`.
- `definition` são os **dados brutos** com que a classe monta uma ficha
  (`ClassDefinitionResponse`, espelho dos campos de `cc.CharacterClass`); os
  campos acima são o **resultado** dessa montagem. Existe para o motor de prévia
  do front repetir a montagem a cada escolha do jogador — ver
  `docs/dev/character-sheet/factory.md` ("Paridade com o front"). Chaves são os
  nomes do enum Go, sem filtro de EXP > 0; `jointProficiencies` vem ordenado por
  `name`. `JointSkills` não é exposto: nenhuma classe usa (o teste de paridade
  falha se alguma passar a usar).

### Erros

| Status | Quando |
|--------|--------|
| 401 | Sem token / token inválido |
| 500 | Erro interno |

---

## GET /classes/{name} — Detalhar classe de personagem

**Auth:** Bearer JWT obrigatório

`name` é o nome da classe no enum (ex.: `Hunter`, `Swordsman`, `Monk`).

### Response 200

Mesmo shape de cada item de `characterClasses` acima, **mas envelopado em
`{ "characterClass": {...} }`** (objeto único, não lista). Tudo é camelCase como
no `GET /classes` (mesmas regras de chaves do enum, EXP > 0 e atributos/perícias espirituais).

### Erros

| Status | Quando |
|--------|--------|
| 401 | Sem token / token inválido |
| 404 | Nome de classe inválido ou inexistente |
| 500 | Ficha da classe não encontrada no mapa em memória / erro interno |

---

<a id="shapes-de-summary"></a>
## Shapes de summary

Os endpoints que retornam listas/summaries de fichas (`GET /charactersheets`,
`GET /campaigns/{uuid}`, enrollments e participants de partida — ver
`internal/app/api/campaign/campaign_response.go`,
`internal/app/api/match/list_match_enrollments.go` e
`internal/app/api/match/get_match_participants.go`) usam os tipos definidos
em `internal/app/api/sheet/character_sheet_sumary_response.go`:

### `CharacterBaseSummaryResponse` (campos públicos, comuns a todos os summaries)

```json
{
  "uuid": "...",
  "playerUuid": "...",
  "masterUuid": null,
  "campaignUuid": null,
  "nickName": "Gon",
  "avatarUrl": "https://pub.r2.dev/avatar/uuid.webp",
  "coverUrl": "https://pub.r2.dev/cover/uuid.webp",
  "storyStartAt": "2026-01-01",
  "storyCurrentAt": "2026-03-10",
  "deadAt": null,
  "createdAt": "2026-05-17T12:00:00Z",
  "updatedAt": "2026-05-17T12:00:00Z"
}
```

Note que a chave é **`nickName`** (N maiúsculo) aqui, diferente de `nickname`
usado em `profile` no shape completo da ficha — são DTOs diferentes,
verificados separadamente no código. `avatarUrl`, `coverUrl`, `playerUuid`,
`masterUuid`, `campaignUuid`, `storyStartAt`, `storyCurrentAt` e `deadAt` são
todos `omitempty` — ausentes quando não aplicável (ex.: personagem sem
imagem, ficha ainda sem campanha, campanha sem data de história corrente).

**`deadAt` e a morte na partida.** `deadAt` é a marca de que a ficha morreu. Quem a escreve é só o
**fim da partida** (`end_match`): quem terminou a partida com o status `dead` ganha o instante real
do fim; uma ficha que **já** tinha `deadAt` mantém a data anterior; quem teve a morte **desfeita**
pelo mestre durante a partida tem o `deadAt` **limpo** no mesmo instante. Enquanto a partida corre,
`deadAt` não muda — o que diz "morto" é o status `dead` na partida
([`match-status-effects.md`](match-status-effects.md#morto-dead)).

### `CharacterPrivateOnlyResponse` (campos privados — dono da ficha / mestre da partida)

```json
{
  "fullName": "Gon Freecss",
  "alignment": "Chaotic-Good",
  "characterClass": "Hunter",
  "birthday": "0000-05-15",
  "categoryName": "",
  "currHexValue": null,
  "level": 3,
  "points": 2,
  "currExp": 450,
  "nextLvlBaseExp": 800,
  "talentLvl": 1,
  "physicalsLvl": 2,
  "mentalsLvl": 1,
  "spiritualsLvl": 1,
  "skillsLvl": 2,
  "stamina": { "min": 0, "current": 18, "max": 20 },
  "health": { "min": -25, "current": 20, "max": 20 }
}
```

- `CharacterPrivateSummaryResponse` = `CharacterBaseSummaryResponse` + `CharacterPrivateOnlyResponse` (embutidos, achatados no JSON) — é o shape usado hoje por `GET /charactersheets`.
- `CharacterPublicSummaryResponse` = apenas `CharacterBaseSummaryResponse`.
- `CharacterSheetWithVisibilityResponse` = `CharacterBaseSummaryResponse` + campo `"private"` (opcional, `*CharacterPrivateOnlyResponse`) — usado onde a visibilidade dos campos privados depende de quem está pedindo (ex.: participantes de partida).

### `currExp` / `nextLvlBaseExp` nos summaries

Os summaries privados incluem `currExp` e `nextLvlBaseExp` para alimentar a
barra de EXP nas telas de listagem.

#### Fonte dos dados

| Contexto | Fonte |
|----------|-------|
| Ficha completa (`GET /charactersheets/{uuid}`) | `characterExp.currExp` / `characterExp.nextLvlBaseExp`, calculados pelo domínio (`GetCurrentExp()`/`GetNextLvlBaseExp()`) após rebuild completo da ficha. **Esta é a fonte da verdade.** |
| Summary de lista (`GET /charactersheets`, campanhas, enrollments, participants) | derivados de `charExp` (coluna desnormalizada em `character_sheets`) via `deriveCurrExp`/`deriveNxtLvlBaseExp` + `charExpTable` — apenas para exibição. `level` também é recalculado a partir de `charExp` (não do `Level` armazenado), para evitar inconsistência entre os dois. |

#### Por que desnormalizar?

O `charExp` real é o acúmulo de todas as cascatas de XP (skills → atributos →
habilidades → personagem). Computar esse valor a partir do zero exigiria
restaurar a ficha inteira para cada item da lista. A coluna `char_exp` (no
banco) armazena esse valor já computado no momento do create/update da ficha.

**Regra:** Nunca use os campos derivados de `char_exp` nos summaries para
lógica de jogo. Qualquer operação que dependa de XP correto deve usar o shape
completo da ficha (`characterExp` em `GET /charactersheets/{uuid}`).
