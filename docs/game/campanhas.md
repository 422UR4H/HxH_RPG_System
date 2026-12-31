# Campanhas

Uma **Campanha** é uma série de partidas conectadas por uma narrativa contínua, conduzida por um mestre. Representa a "mesa de RPG" no sentido mais amplo.

## Estrutura

| Campo | Descrição |
|-------|-----------|
| Nome | Nome da campanha (5–32 caracteres) |
| Descrição Breve Inicial | Resumo para listagem (máx. 255 caracteres) |
| Descrição | Texto completo da proposta da campanha |
| É Pública | Se outros jogadores podem visualizar a campanha |
| Link de Chamada | Link para a sala de voz/vídeo (Discord, Meet, etc.) |
| Início da História | Data ficcional onde a narrativa começa |
| Data Atual da História | Onde a narrativa está atualmente (opcional) |
| Fim da História | Quando a narrativa encerra (opcional, preenchido ao finalizar) |

## Regras

- O nome deve ter entre 5 e 32 caracteres
- A descrição breve não pode exceder 255 caracteres
- A data de início da história não pode ser vazia
- Um mestre pode ter no máximo **10 campanhas** ativas
- Se vinculada a um cenário, o cenário deve existir

## Visibilidade

- **Pública**: qualquer jogador logado pode visualizar, e ela aparece na lista de campanhas
  públicas para quem procura onde jogar (a lista não mostra as campanhas do próprio jogador e vem
  ordenada pela próxima partida que você pode ver). Se há uma partida privada no dia 5 e
  uma pública no dia 6, quem tem ficha aceita nessa campanha vê o dia 5, mesmo sem se
  inscrever na partida. Quem ainda não tem ficha aceita vê o dia 6. Se não houver nenhuma
  partida futura visível para você, a campanha aparece no fim da lista, sem data.
- **Privada**: só o mestre e os jogadores com ficha aceita nela a veem. "Privada" só a tira da
  lista pública; quem participa continua vendo e jogando

A página da campanha mostra os personagens dos jogadores. Só o mestre vê os NPCs nessa lista.
Quem já tem ficha aceita vê até as [partidas privadas](partidas.md#visibilidade), mesmo antes de se inscrever nelas.

## Editar e excluir

- Só o mestre edita. Uma campanha encerrada não se edita mais.
- Enquanto nenhuma partida dela começou, tudo se edita. Depois que a primeira partida começa,
  **nome** e **início da história** ficam travados; descrições, visibilidade e link de chamada
  continuam livres.
- A **data atual da história** nunca volta para trás nem fica antes do início da história. Ela
  também avança sozinha quando uma partida é encerrada (ver [O Relógio da História](tempo.md)).
- Só o mestre exclui, e só enquanto nenhuma partida da campanha começou. Excluir leva junto as
  partidas não começadas e as submissões de fichas pendentes. As fichas aceitas ficam livres
  para participar de outra campanha.

## Submissão de Fichas

Jogadores submetem fichas de personagem para participar de uma campanha. O mestre pode aceitar ou rejeitar cada submissão:

1. Jogador cria ficha de personagem
2. Jogador submete a ficha para a campanha desejada
3. Mestre aceita ou rejeita
4. Se aceita, a ficha fica vinculada à campanha

### Restrições de Submissão
- O jogador deve ser dono da ficha
- A ficha não pode estar já submetida em outra campanha
- O mestre não pode submeter sua própria ficha à sua campanha

### Editar e excluir a ficha
- Enquanto a ficha está **livre** (sem campanha e sem submissão pendente), o dono a edita por
  inteiro ou a exclui.
- Depois de submetida ou aceita, o dono só troca avatar, capa e a descrição; a ficha não pode
  mais ser excluída. O hexágono de Nen também fica bloqueado.

## Hierarquia

```
Campanha
├── Fichas de Personagem (aceitas)
├── Fichas Pendentes (aguardando aprovação)
└── Partidas
```

## Em construção

### Consolidação de Ficha (dono, 2026-12-19)

Uma regra que ainda vai existir: um momento de **consolidar a ficha**, em que o jogador decide o
hexágono Nen. Ele escolhe quais categorias quer habilitar ou desabilitar antes de tirar a sua
categoria Nen na sorte, incluindo o local exato no hexágono, ou já escolhe direto a categoria.

- O hexágono só se mexe nesse momento.
- Ainda não existe: está para ser construída.

---

> **🔧 Para Desenvolvedores**
>
> Implementação técnica: [`docs/dev/campaigns-scenarios.md`](../dev/campaigns-scenarios.md)
> Código-fonte: `internal/domain/entity/campaign/`
