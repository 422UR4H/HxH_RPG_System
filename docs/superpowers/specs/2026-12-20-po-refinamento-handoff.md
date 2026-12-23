# Passagem da sessão do PO (refinamento das regras) — 2026-12-20

Para quem continuar o refinamento das regras com o dono enquanto a sessão do PO no Claude está sem
limite. Leia tudo antes da primeira resposta.

## Quem é o dono e como conversar

- Brasileiro, não lê inglês, dev back-end júnior. **Responda sempre em português.**
- **Uma pergunta por mensagem, com a sua recomendação.** Mensagens curtas. Explique com exemplos
  concretos (personagens do anime: Gon, Killua, Hisoka, Kuroro) quando ele não entender.
- Quando ele pergunta "faz sentido?", é pergunta genuína: se achar contradição com o que ele já
  decidiu ou com a página, traga. Se fizer sentido, só diga que faz.
- Filtre o óbvio: decida você o que é detalhe técnico ou leitura natural, marque como [Claude] (ou
  [PO]) e traga só o que precisa dele. Marque as decisões dele como [dono, data].
- **Não transforme semelhança de forma em lei do sistema**: o que não está decidido fica a cargo do
  mestre, não se fecha por simetria.
- Vocabulário: **round** é o ciclo (livre ou disputado); **turno** é uma ação com as reações a ela;
  **patamar** é uma faixa com regra em cima (o patamar do 10); **degrau** é de 1 em 1.

## Onde as regras moram (docs vivos)

- Página viva dos status e do que está em conversa:
  `/home/azzurah/Documentos/HxH_RPG_Environment_Project/System_X_System_Project/System_X_System/.worktrees/po-status-docs/docs/game/combate/efeitos-de-status.md`
  - Seção final **"Em construção"**: o que está em conversa (hoje: a Finta, o "?" dos status) e a
    **fila de conversas**. Quando uma conversa fecha, a regra sobe para o corpo da página.
- Outras regras: `docs/game/testes.md` (corrente de testes, finta de hoje), `docs/game/combate/reacoes.md`,
  `acoes.md`, `barra-de-acao.md`, `docs/game/dados.md`, `docs/game/glossario.md`, `docs/game/ficha-de-personagem/`.
- Regra vivo × registro: `docs/superpowers/` é registro (não se edita spec aprovado nem se anota que é
  histórico); decisão nova vai para o doc vivo. Detalhe em
  `.github/instructions/docs-workflow.instructions.md`.
- Histórico completo das conversas (a memória da sessão do PO, só leitura):
  `/home/azzurah/.claude/projects/-home-azzurah-Documentos-HxH-RPG-Environment-Project-System-X-System-Project/memory/project_character_status_brainstorm.md`

## Como registrar

- **Toda resposta do dono vai para o disco na hora**, na página viva, e vira commit.
- Trabalhe **só na worktree** `System_X_System/.worktrees/po-status-docs`, branch
  `docs/status-conduct-label` (PR #125 do back, só docs). **Nunca troque a branch do checkout
  principal** (`System_X_System/`): outras sessões o usam.
- `git add` pelo nome do arquivo. Commit em inglês, terminando com a linha de coautoria. Push na
  mesma branch. **Nunca faça merge**: o dono mergeia.
- Depois de editar `docs/game/`, rode `go test ./internal/application/rules/` (guarda da página).
- Atualize a descrição do PR #125 (`gh pr edit 125 --body ...`) quando a lista do que ele traz mudar.

## Onde a conversa parou: a Finta

O que já foi decidido está na seção "A Finta no golpe" de "Em construção". Resumo:
- A finta é uma **ação inteira**: tudo o que vai numa ação com a Finta marcada é falso; a ação de
  verdade, se houver, é a seguinte.
- Rola contra a **Visão do alvo**. A diferença entra no teste seguinte (corrente: passa a última
  diferença, não soma). Para onde vai a diferença final: ataque → acerto; movimento junto de outra
  coisa → as duas velocidades; só movimento não gasta; a falha também espera e tira do acerto.
- Mecânica do **fluxo disputado** (como o bônus do repelir): some se o fluxo parar.
- **Falha por 10 ou mais numa finta de ataque**: o alvo vê a finta e a Guarda aberta (só ele vê), pode
  contra-atacar; a corrente **não quebra** (se o alvo não fizer nada, o −12 passa adiante).
- A finta de movimento não abre a guarda e não pune o oponente (a "finta do basquete", que pune, vai
  para o redesenho do movimento).

**Perguntas abertas, nesta ordem** (estão em "Falta conversar"):
1. 💬 Quando a guarda da finta fecha. Proposta já feita ao dono: quando uma finta seguinte da
   corrente **passa** (diferença ≥ 0). Aguarda a resposta.
2. A Guarda aberta da corrente comum: confirmar com o dono a leitura do Claude (abre num ataque, numa
   reação ou numa perícia de corpo como Acrobacia; não abre em percepção nem na finta de movimento).
   Muda o código: vira card para o dono.
3. O crítico da finta (o oponente cair, como no crossover) e o erro crítico.
4. As fintas seguidas e o gasto das barras de ação (e a Stamina, futura).

Depois da Finta, a fila: o contra-ataque quando a corrente do atacante cai (liga com a Guarda aberta
da finta); o redesenho do movimento; testes secretos/ocultos/semi-ocultos; ações de quem só está na
névoa; a nova rolagem depois de um reinício; as configurações da partida. Também na fila: o dano
rebote da parede (quanto volta, se a defesa reduz, se aparece no histórico) e o piso da régua do
preço do round (em aberto).

## Estado das outras frentes (para responder se o dono perguntar)

- Back #127 (fase 3 dos testes): PR 1 aberto; o PR 2 está sendo feito com as respostas L1–L11 já
  dadas. Back #128: duração do bônus do repelir. Card A (casos de uso) e card B (fuga × parede e
  reescrever `turns-rounds.md`/`scenes.md`) estão com o dono.
- Pendências do PO para depois: corrigir na página viva as lacunas de status listadas no PR #126
  depois que o #127 mergear (inclui trocar "turno disputado/livre" por "round" no card da Guarda
  aberta); as lacunas de status do front depois do merge do #129; o próximo prompt de front (níveis
  de desvantagem, "traz junto", CD do Preso, "?" do Compelido e do Congelando, rótulo da Conduta,
  textos "turno disputado/livre" → "round").
