# Entrada na mesa

`POST /matches/{uuid}/session` sem corpo, com `Authorization: Bearer <JWT>`. O UUID identifica a partida. O servidor deduz o usuário do token e verifica o mesmo acesso da conexão de jogo. Chamar antes de abrir a mesa de uma partida em andamento, inclusive após o início pelo lobby. Abrir o lobby não chama esta rota.

## Sucesso

HTTP 200 com `Cache-Control: no-store`, o token a usar no HTTP e no WebSocket e o fim da janela de 48 horas em RFC3339. O exemplo usa um valor fictício.

```json
{"token":"jwt-da-sessao","windowEndsAt":"2026-12-22T15:00:00Z"}
```

Com pelo menos 48 horas de validade, o token volta inalterado. Caso contrário, a extensão vale até o fim da janela. Cada nova entrada usa o horário do servidor. Repetir o pedido pode mudar o fim da janela, mas nunca desloca o limite de nove dias desde o login. Uma reconexão ou recarga da mesma mesa na mesma aba dentro da janela reutiliza a credencial válida.

## Falhas

| HTTP | Tratamento |
|---|---|
| 401 | Credencial ausente, inválida ou expirada. Pedir login e preservar o destino. |
| 403 | Usuário sem acesso à mesa. |
| 404 | Partida não encontrada. |
| 409 | Partida ainda não iniciada ou já encerrada. Voltar aos detalhes. |
| 422 | UUID inválido. |
| 428 | As 48 horas ultrapassariam o limite de nove dias. Pedir login e preservar o destino. |
| 500 | Falha interna. Permitir nova tentativa. |

Erros do handler trazem `detail`. O middleware de autenticação usa `error` e `message` para credencial inválida (401) ou falha de consulta (500).
