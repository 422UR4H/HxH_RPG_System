# Cenas

Uma **cena** é um trecho da história da partida. Sua categoria
(`enum.SceneCategory`) pode ser `Roleplay` ou `Battle`. Dentro dela, o **round**
é o ciclo livre ou disputado e o **turno** reúne uma ação e as reações a ela.
Uma cena de batalha, por exemplo, começa com um round livre. O mestre pode
passá-lo para disputado sem trocar de cena.

## Estado da sessão

Em `internal/domain/match/matchsession/match_session.go`, `NewMatchSession`
cria uma cena `Roleplay` com descrição vazia e um round `Free`.
`NewMatchSessionWithState` recebe a cena e o round recuperados da persistência.
A sessão expõe os dois por `GetActiveScene()` e `GetActiveRound()`.

A entidade em `entity/scene/scene.go` guarda UUID, categoria, descrições e
horários. Embora ela ofereça `AddTurn` e `GetTurns`, o fluxo da sessão registra
os turnos no round ativo. Para percorrer os turnos do ciclo em memória, use
[`Round.Turns()`](turns-rounds.md).

| Informação | Como ler |
| --- | --- |
| Início e fim reais | `GetCreatedAt()` e `GetFinishedAt()`. A cena está aberta enquanto `GetFinishedAt()` for `nil`. |
| Início e fim na história | `GetStoryStartedAt()` e `GetStoryFinishedAt()`. A primeira cena pode nascer antes de o relógio ter hora. `StampSceneStartIfUnset` registra o início quando a hora estiver disponível. |
| Resumos | `BriefInitialDescription` descreve a abertura. `BriefFinalDescription` é opcional mesmo numa cena encerrada. |

## Troca de cena

O mestre envia `change_scene`. A categoria e a descrição inicial são da **nova**
cena. O resumo final e a hora de término se referem à **anterior**.
`ChangeSceneUC` verifica se o autor é o mestre e delega a `MatchSession.ChangeScene`.

Antes de alterar a sessão, o domínio exige relógio definido e nenhum turno aberto.
Se o mestre informar a hora de fim, ela deve respeitar `SceneCloseMinimum()`
e a confirmação de salto longo do [relógio](clock.md). O resumo final aceita
até 255 caracteres depois de aparar os espaços nas pontas. Vazio vira `nil`.

Com a troca validada, a sessão segue esta ordem.

1. Remove os modificadores do fluxo disputado e recalcula as ações afetadas
   ainda no regime anterior. A fila é preservada.
2. Pausa o tempo real, soma um segundo se algum turno abriu em modo disputado
   e ajusta a hora para o fim informado, se houver. Fecha o round e a cena
   e atualiza o limite do relógio.
3. Registra o resumo final e o horário da história na cena encerrada. A nova
   cena começa nesse mesmo instante da história, com a categoria solicitada
   e um novo round livre.
4. Marca a nova cena e o novo round como ainda não persistidos. O retorno
   traz a cena e o round **encerrados**, além da eventual pausa do relógio.

No fim da partida, `EndMatchAt` também fecha cena e round, sem abrir sucessores.
A sessão recusa o fim da partida em uma cena `Battle` (`ErrMatchInBattle`).
Mudar só o regime do round para livre mantém essa categoria.

Consulte o [contrato do relógio](../api/match-clock.md#change_scene-campos-novos)
para os campos de fechamento e o [contrato de combate](../api/match-combat-ws.md#scene_changed)
para o evento de troca.
