# Campanhas & Cenários

Documentação técnica dos fluxos de Campaign e Scenario — foco em decisões de design,
regras de validação e pontos não óbvios que o código-fonte sozinho não deixa claro.

---

## 1. Hierarquia de Entidades

A relação entre as entidades segue uma hierarquia de três níveis:

```
Scenario (template de mundo/universo)
  └── Campaign (história dentro de um cenário)
        └── Match (sessão de jogo dentro de uma campanha)
```

**Scenario → Campaign:** `Campaign` referencia o cenário via `ScenarioUUID *uuid.UUID`
(ponteiro — o vínculo é opcional hoje). Na direção inversa, `Scenario` carrega um slice
`Campaigns []*campaign.Summary` para listagem.

**Campaign → Match:** `Campaign` carrega `Matches []match.Summary`. Matches pertencem
a uma única campanha; a referência inversa é resolvida no repositório via
`GetMatchCampaignUUID`.

**Ponto de atenção:** O campo `ScenarioUUID` é `*uuid.UUID` na entidade `Campaign`,
mas no `Summary` é `uuid.UUID` (valor, não ponteiro). Isso significa que o Summary
assume que toda campanha listada já possui cenário associado — ou que um UUID zero
é aceitável na view de lista. Qualquer migração futura que torne o vínculo obrigatório
deve considerar essa divergência de tipos.

---

## 2. Regras de Validação

### CreateCampaign

| Campo                     | Regra                      | Erro                      |
|---------------------------|----------------------------|---------------------------|
| `Name`                    | `len >= 5`                 | `ErrMinNameLength`        |
| `Name`                    | `len <= 32`                | `ErrMaxNameLength`        |
| `StoryStartAt`            | não pode ser zero-value    | `ErrInvalidStartDate`     |
| `BriefInitialDescription` | `len <= 255`               | `ErrMaxBriefDescLength`   |
| Quantidade de campanhas   | `< 10` por master          | `ErrMaxCampaignsLimit`    |
| `ScenarioUUID` (opcional) | deve existir no repositório| `ErrScenarioNotFound`     |

> **⚠️ BUG DOCUMENTADO:** A mensagem de `ErrMaxBriefDescLength` em `error.go` diz
> *"cannot exceed 64 characters"*, porém o código em `create_campaign.go` valida
> `len(input.BriefInitialDescription) > 255`. A validação real é **255 caracteres**;
> a mensagem de erro está incorreta.

A validação de `ScenarioUUID` só ocorre quando o ponteiro não é `nil`. Um comentário
no código indica que *"currently campaigns do not belong to scenarios, but this will
change soon"* — ou seja, o vínculo deve se tornar obrigatório em versão futura.

### CreateScenario

| Campo              | Regra                              | Erro                            |
|--------------------|------------------------------------|---------------------------------|
| `Name`             | `len >= 5`                         | `ErrMinNameLength`              |
| `Name`             | `len <= 32`                        | `ErrMaxNameLength`              |
| `BriefDescription` | `len <= 64`                        | `ErrMaxBriefDescLength`         |
| `Name`             | único (via `ExistsScenarioWithName`) | `ErrScenarioNameAlreadyExists` |

Note que o limite de `BriefDescription` é **64** para Scenario e **255** para Campaign
(no código real). Isso é intencional — cenários têm descrições mais curtas na listagem.

---

## 3. Modelo de Visibilidade e Acesso

### Campaign

- **GetCampaign:** passa o master, qualquer usuário autenticado se a campanha é pública, ou
  quem tem ficha **aceita** nela (`ExistsSheetInCampaign`). Caso contrário,
  `auth.ErrInsufficientPermissions`. Regra completa e projeção por papel:
  [`api/campaign.md`](api/campaign.md).

- **ListCampaigns:** `ListCampaignsByMasterUUID` filtra exclusivamente pelo UUID do
  master.

- **ListPublicUpcomingCampaigns** (`GET /public/campaigns`): campanhas públicas de **outros**
  mestres. Antes do `DISTINCT ON`, a consulta restringe as partidas futuras às públicas
  ou às de campanhas em que o leitor tem ficha aceita. Vale o vínculo da ficha com a
  campanha, como em `ExistsSheetInCampaign`. A ordenação por horário usa
  `ASC NULLS LAST` e deixa no fim quem não tem partida futura visível. O "agora" vem do UC
  (`time.Now()`), nunca `NOW()` no SQL. Índice `idx_matches_campaign_uuid_game_scheduled_at`.
  Contrato: [`api/campaign.md`](api/campaign.md).

### Scenario

- **GetScenario:** Apenas o dono (`UserUUID == userUUID`) pode visualizar o cenário.
  Qualquer outro usuário recebe `auth.ErrInsufficientPermissions`. Não existe conceito
  de cenário público no momento.

- **ListScenarios:** `ListScenariosByUserUUID` filtra pelo UUID do dono.

**Observação sobre erros de repositório:** Tanto `GetCampaign` quanto `GetScenario`
traduzem erros de `internal/domain/repository` (`ErrCampaignNotFound` e `ErrScenarioNotFound`)
para os erros dos casos de uso, sem depender do PostgreSQL.

### Exclusão de campanha

Uma partida já iniciada impede a exclusão da campanha. Na transação de
`DeleteCampaign`, o gateway trava primeiro a campanha para impedir novos
vínculos e depois as partidas ainda sem início, em ordem de UUID. O
`DELETE` verifica `game_start_at` em uma nova instrução para enxergar
um início confirmado durante a espera. As partidas já iniciadas ficam
fora da segunda trava porque o encerramento atualiza a partida antes da campanha.

Na [herança de tabuleiro](api/match-maps.md), `AttachMap` protege a chave da
campanha com `FOR KEY SHARE` antes de travar o destino e consultar a origem.
Assim, se a cópia já começou, a exclusão espera na campanha, sem reter a
origem de que a cópia precisa. A trava da chave permite ao encerramento da
origem avançar `story_current_at`, pois a chave da campanha não muda.
Anexar um mapa sem herança continua travando apenas uma partida.

**Implantação da migração `20261230000004`.** A API antiga pode excluir uma
partida que acabou de começar se já encontrar a nova cascata. O script
`scripts/start-api.sh` executa as migrações antes de iniciar a API. Retire
as instâncias antigas de serviço e aguarde o fim das exclusões em andamento
antes de executar o script. Em uma atualização gradual, a proteção do
gateway pode entrar primeiro, ainda com a chave estrangeira anterior.

Ao excluir a campanha, o banco exclui as partidas. Tanto nessa
cascata quanto na exclusão direta da partida, o banco remove as inscrições e os
vínculos dos participantes. Um NPC adicionado antes do início perde o vínculo
com a partida e mantém a ficha.

A chave estrangeira de `character_sheets.campaign_uuid` usa `ON DELETE SET NULL`.
Na mesma transação que exclui a campanha, o banco solta as fichas vinculadas e
mantém seus donos. A migração `20261219000000` também solta fichas que ainda
apontavam para campanhas já excluídas.

---

## 4. Summary Pattern

Ambas as entidades possuem structs `Summary` para views de listagem, mais leves que
a entidade completa:

### Campaign Summary

Exclui os slices pesados que exigem JOINs adicionais:
- `CharacterSheets []model.CharacterSheetSummary` — removido
- `PendingSheets []model.CharacterSheetSummary` — removido
- `Matches []match.Summary` — removido
- `Description string` — mantida apenas `BriefInitialDescription`

Mantém todos os campos de metadados (datas, visibilidade, link).

### Scenario Summary

Exclui:
- `Campaigns []*campaign.Summary` — removido
- `Description string` — removido
- `UserUUID uuid.UUID` — removido (o contexto de listagem já filtra por dono)

Mantém: `UUID`, `Name`, `BriefDescription`, `CreatedAt`, `UpdatedAt`.

Esse padrão reduz a carga no banco (menos JOINs) e no payload HTTP. As queries de
listagem (`ListCampaignsByMasterUUID`, `ListScenariosByUserUUID`) retornam diretamente
slices de `Summary`.

---

## Referências de Código

| Arquivo                                | Responsabilidade                          |
|----------------------------------------|-------------------------------------------|
| `internal/domain/entity/campaign/campaign.go` | Entidade Campaign                   |
| `internal/domain/entity/campaign/summary.go`  | Summary de Campaign                 |
| `internal/domain/entity/scenario/scenario.go` | Entidade Scenario                   |
| `internal/domain/entity/scenario/summary.go`  | Summary de Scenario                 |
| `internal/domain/campaign/create_campaign.go`  | UC de criação de campanha           |
| `internal/domain/campaign/get_campaign.go`     | UC de leitura com controle de acesso|
| `internal/domain/campaign/error.go`            | Erros de domínio de Campaign        |
| `internal/domain/campaign/i_repository.go`     | Interface de repositório Campaign   |
| `internal/domain/scenario/create_scenario.go`  | UC de criação de cenário            |
| `internal/domain/scenario/get_scenario.go`     | UC de leitura com controle de acesso|
| `internal/domain/scenario/i_repository.go`     | Interface de repositório Scenario   |
