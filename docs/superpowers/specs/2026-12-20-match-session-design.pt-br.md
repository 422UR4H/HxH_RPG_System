# Continuidade da autenticação ao entrar na mesa

## Objetivo

Mestre e jogadores devem poder jogar por até 48 horas após entrar na partida sem perder o acesso por vencimento normal do login. Uma partida pode atravessar quantas sessões de jogo o grupo quiser. O prazo da autenticação não encerra a partida.

## Entrada e retomada

A passagem do lobby para a mesa e o botão de entrar em uma partida em andamento levam à mesma rota de jogo. Verificar a sessão nessa rota antes de conectar o WebSocket da mesa. Abrir o lobby não renova nada. Se o login vencer na espera, pedir login ao entrar e devolver a pessoa à mesa após autenticar e verificar o acesso.

O login com senha vale sete dias. O limite absoluto é nove dias desde esse login. Na entrada, o servidor verifica se a partida começou, continua aberta e o usuário autenticado é o mestre ou um jogador autorizado. Para uma nova entrada, usar o relógio do servidor e aplicar as regras em ordem.

1. Credencial inválida ou vencida exige login. A entrada sem permissão nunca concede extensão.
2. Com pelo menos 48 horas restantes, manter a credencial.
3. Com menos de 48 horas, se couberem 48 horas completas até o limite absoluto, renovar até 48 horas após a entrada.
4. Se não couberem, pedir login antes de uma nova sessão de jogo e preservar o destino.

Uma reconexão de rede ou recarga da mesma mesa na mesma aba durante a janela já concedida continua com a credencial válida. Guardar na aba a referência à entrada, vinculada à sessão, conta e partida, com o fim da janela. Descartar ao sair da mesa pelo aplicativo, trocar de conta ou encerrar a sessão. Essa referência só evita repetir a preparação da entrada. Nunca substitui validação de acesso nem permite estender prazos. Reabrir outro dia em uma nova aba ou após sair da mesa conta como nova entrada.

Exemplo decisivo. Faltam duas horas para completar sete dias. A entrada estende a validade até o dia 8 e 22 horas após o login. Recarregar a aba após 25 horas preserva as 23 horas restantes. Sair e voltar como nova entrada nesse momento exige senha.

## Limites técnicos

O servidor preserva a identidade e a origem do login em toda renovação, inclusive se o token anterior for reapresentado. Para os tokens atuais de sete dias sem origem explícita, usar o vencimento assinado menos sete dias. Uma extensão nunca vira o início de um novo prazo de nove dias. Uma credencial copiada ainda pode ser usada enquanto válida. O teto limita a extensão possível a dois dias além da validade original.

Persistir a sessão renovada antes de publicá-la no cache e no navegador. Tratar entradas simultâneas e tentativas repetidas sem multiplicar extensões. Uma resposta antiga não pode substituir o login atual. Manter a mesma autorização no HTTP e na conexão da mesa. Falhas temporárias devem permitir tentar novamente. Ficam fora da mudança a revogação geral de sessões, a revisão da duração de sockets já abertos e um sistema completo de refresh tokens.

## Alternativas e verificação

Manter sete dias fixos deixa a mesa semanal exposta. Antecipar o pedido de senha evita qualquer extensão, mas interrompe a entrada. A renovação limitada foi a opção escolhida para reduzir essa interrupção. Renovar no lobby também cobriria quem apenas abriu a sala.

Cobrir os dois papéis, as duas entradas, lobby sem jogo, limites exatos de 48 horas e nove dias, login vencido, falta de acesso, partida encerrada, recarga, reconexão, nova entrada, concorrência e reinício do servidor. Conferir o uso da credencial renovada no histórico e no WebSocket.
