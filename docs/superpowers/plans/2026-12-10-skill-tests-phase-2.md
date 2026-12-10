# Testes de perícia e atributo — Fase 2 (back) — Plano

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a corrente de testes na ação e na reação: o jogador envia testes junto da ação (ou só um
teste, que é uma ação), os dados caem no envio, a margem passa ao teste seguinte, o patamar do 10
derruba o resto, o mestre altera, remove, nega, reordena e acrescenta; a finta com visibilidade pelo
resultado do alvo; o card "X está configurando a reação". Só o back, com o contrato para o front.

**Spec:** `docs/superpowers/specs/2026-12-06-skill-tests-design.pt-br.md` — §5 inteira e a §16
("Finta numa ação"). Fora: §6–§11 e §13.
**Branch:** `feat/skill-tests-phase2` (do `main` em 6487b1a6, depois do #121). O PR #122 (causa do
cancelamento por status) está aberto: se for mergeado antes, rebasear.

## Progresso

| Tarefa | Estado |
|---|---|
| 0. Leitura do spec, dos contratos e do motor; lacunas (M1–M9) levadas à sessão de PO | **aguardando respostas** (2026-12-10) |
| 1+. Desenho e tarefas | escritos depois das respostas |

**Para retomar:** quando a §17 do spec (ou equivalente) trouxer as respostas de M1–M9, escrever o
desenho e as tarefas aqui, a partir do que a fase 1 deixou (abaixo), e seguir com
subagent-driven-development.

## O que a fase 1 deixou (ponto de partida)

- `docs/dev/match/skill-tests.md` (D1–D11) e `docs/dev/api/match-skill-tests.md`.
- `skilltest.Check` com `Origin` e `Producer`; a margem entra como parcela do modificador no `Derive`;
  o patamar é `Margin() <= -10`.
- `skill_tests.batch_uuid` é `NOT NULL` e `findSkillTest` só procura dentro dos lotes: a corrente
  precisa de migração (lote nulo + coluna de origem) e de outra procura.
- O histórico ignora `skill_test_viewers.granted_at`: a finta precisa que ele o leia.
- No motor: `Action.Skills []Skill` já existe, é rolado na chegada e derivado
  (`MatchSession.deriveSkills`), mas nenhum desfecho o lê; `Action.Feint` existe e não tem
  resolução; `Bars()` de uma reação vem do `ReactionKind` (testes não mudam o custo); uma ação sem
  movimento com `Skills` cobra a barra de ação (um teste sozinho já é uma ação).
- No front (conferido, spec §12): tocar em **Repelir** já abre a caixa de configuração
  (`useReactionControls.ts`, `quick`), e **segurar** qualquer botão de reação abre a configuração
  (`ReactionButtons.tsx`, `createHoldTracker`). Os dois gestos já existem.

## Lacunas levadas à sessão de PO (M1–M9)

Cada uma com a recomendação do tech lead. Nada abaixo foi decidido: a implementação espera as
respostas.

**M1. Quem passa e quem recebe a margem, quando o passo não é um teste com CD.**
- (a) **Movimento.** Na ação ele não tem CD (o `moveSpeed` da própria ação não é comparado a nada).
  *Rec.:* o movimento não dá nem recebe margem; a margem do teste anterior passa por cima dele e
  chega ao próximo teste. Quando o salto tiver CD (refinamento do movimento), ele vira teste.
- (b) **Ataque como origem.** O acerto é comparado com a reação de cada alvo (uma margem por alvo).
  *Rec.:* o ataque **consome** a margem que recebe e não passa nada adiante; um teste depois do
  ataque começa do zero. O ataque também não derruba a corrente (errar o golpe é errar o golpe).
- (c) **Na reação, que rolagem recebe a margem.** *Rec.:* a da reação: a esquiva (Reflexo) nas
  esquivas e nas fugas, o Repelir no repelir. Não a defesa padrão que fica atrás da esquiva, nem o
  movimento da fuga (refinamento do movimento).
- (d) **Ordem na reação.** *Rec.:* os testes vêm sempre **antes** da esquiva/repelir (a reação é o
  último passo); o jogador e o mestre ordenam só os testes entre si.

**M2. Teste sem CD.** O jogador não sabe a CD; quem a dá é o mestre. *Rec.:* o jogador não manda CD
(o `skills[].difficulty` que vier é ignorado); enquanto o mestre não dá a CD, o teste mostra só o
total, não passa margem e não derruba a corrente; o mestre pode dar a CD antes ou depois de abrir.

**M3. O patamar do 10 — quando e como pesa.**
- (a) **Quando.** Os dados caem no envio, mas o resultado é segredo até abrir. *Rec.:* a corrente
  "acontece" na **abertura** da ação: ali o sistema lê o patamar, aplica a Guarda aberta (ao vivo,
  gravada no fechamento, pela regra da casa) e não executa o que vem depois (o movimento seguinte
  não anda, o ataque não rola).
- (b) **"O sistema sugere a consequência."** Sem salto e queda nesta fase, não há o que sugerir além
  da Guarda aberta. *Rec.:* na fase 2 o sistema aplica só a Guarda aberta; Caído e dano o mestre
  aplica à mão, pelos comandos de status que já existem. Sem tela de "confirmar sugestão" agora.
- (c) **"Tirar as consequências", "acrescentar a penalidade" e "o mestre aplica Caído → o ataque
  falha".** O sistema não tem como saber que o Caído veio de um teste. *Rec.:* uma marca do mestre
  em cada teste da corrente, **"derruba a corrente"**: o sistema a liga sozinho na falta de 10 ou
  mais; o mestre a desliga (a corrente segue e a Guarda aberta sai) ou a liga num teste que falhou
  por menos (o caso do Caído: o resto falha).
- (d) **Mudança depois de abrir que mexe num movimento já feito** (o mestre põe antes do movimento um
  teste que derruba, ou desliga a marca que o tinha impedido). *Rec.:* a peça não volta nem anda
  sozinha; o mestre a arrasta (o arrasto que já existe). O ataque, resolvido no fechamento, segue a
  corrente como ela estiver.
- (e) **Reação: "leva o dano de cara".** *Rec.:* o golpe pega como se não houvesse reação, **sem
  esquiva e sem defesa** (nem a padrão, nem a rolada da Guarda aberta); e vale a Guarda aberta.
  Confirmar se a defesa some mesmo.

**M4. Quem vê os testes da corrente: os modos e a marca "Público".** §5.6 manda seguir a ação; a
§16 L1 tem a tabela de "Público" (perceber vem desligada, para não entregar que há algo a
perceber). Um "Procurar" (Visão) enviado como ação seria visto pela mesa inteira.
*Rec.:* depois de abrir, o teste segue a ação; **a tabela do "Público" vale também na corrente**
(desligada = só o mestre e o dono veem o teste, a ação continua visível); o mestre pode pôr o teste
em "escondido" (total e passou/falhou, sem a CD) ou "secreto" (só ele). O "explícito" não existe na
corrente (ninguém vê nada antes de abrir).

**M5. Negar um teste enviado sozinho: a barra volta?** *Rec.:* não volta, como no `cancel_action`
(cancelar nunca devolve nada); vai para as ações canceladas com a causa "negado pelo mestre".

**M6. Teste na reação e o custo.** Hoje quem decide o custo de uma reação é o tipo dela (a esquiva
é livre). *Rec.:* acrescentar um teste não muda o custo (esquiva + Acrobacia continua livre, sem
gastar a ação da fila).

**M7. A finta.**
- (a) **Que teste o alvo faz contra a finta, passivo ou rolado?** *Rec.:* Visão **passiva** (valor
  base: o alvo não sabe que vem uma finta), contra o total da Finta como CD (atingiu, percebeu); o
  mestre troca a perícia.
- (b) **O que a finta faz no golpe.** Hoje nada. *Rec.:* nesta fase, **só a visibilidade** (a §16
  só fala dela); o efeito no acerto/reação fica para depois.
- (c) **A finta está na corrente** (passa margem ao ataque)? *Rec.:* não; é rolada à parte e só
  decide quem vê.

**M8. O card "X está configurando a reação".** *Rec.:* (a) fechar o painel sem enviar faz o card
sumir; (b) o card **não segura** o fechamento do turno (só avisa o mestre).

**M9. A ordem "cada parte na vez da sua barra" (§5.4).** Ela depende das duas barras, que o spec
manda não pressupor. *Rec.:* fica fora da fase 2; a corrente é sempre uma lista explícita (a ordem
do toque, reordenável).
