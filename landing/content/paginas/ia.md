---
title: Como conectar seu chat de IA ao Abastevo
headline: Combustível no seu chat de IA
description: Consulte a média da ANP por estado e prepare um orçamento em litros. Entenda as permissões e veja como revisar o arquivo antes de baixar.
slug: ia
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-28
---

## Antes de conectar

**As conexões com contas reais ainda não foram verificadas.** Testamos o fluxo localmente com contas e preços fictícios. A demonstração acima funciona neste navegador e não envia mensagens. Antes de começar, peça ao responsável pela instalação o endereço do painel e confirme se seu chat está cadastrado.

Em uma instalação configurada, você precisa de uma conta com chave do Abastevo, de um navegador atualizado e de um chat que aceite servidores MCP remotos com OAuth. O MCP é o protocolo que permite ao chat chamar ferramentas. O OAuth permite conceder acesso por tempo limitado. O Abastevo não pede uma chave de API de IA. O próprio chat pode exigir um plano ou a liberação de um administrador.

## Como autorizar

1. Abra o painel de assistentes em uma aba separada. Entre com sua chave **somente no Abastevo**. Em **Conectar um chat**, confira se o cliente aparece na lista e copie o endereço do servidor terminado em `/mcp` e o identificador público.
2. No chat, adicione uma integração MCP por HTTP com esse endereço. Escolha OAuth. Se a tela exigir um segredo ou o cliente não estiver na lista, pare. O responsável pela instalação precisa configurar esse acesso separadamente.
3. Na janela do Abastevo, confira o nome do cliente e o endereço de retorno. Se você não iniciou o pedido, selecione **Recusar**.
4. Para consultar, autorize apenas `prices.read`. Se também quiser preparar um arquivo, peça `budget.prepare` junto com a consulta e marque essa opção na autorização. Ela começa desmarcada.
5. Selecione **Autorizar** e volte à conversa. O acesso termina em até 10 minutos a partir da entrada no Abastevo.

## O que pedir

**Consultar preços**

> Qual foi a média da gasolina comum em SP na última pesquisa da ANP? Mostre o período e o tamanho da amostra.

A ferramenta `anp_weekly_price` consulta uma unidade da federação e um combustível por vez. Aceita gasolina comum, etanol, diesel S10 ou diesel S500. A média semanal é uma referência da amostra. O valor na bomba pode mudar. A consulta não mistura preços da comunidade.

**Preparar um orçamento**

> Prepare um orçamento de 80 litros de gasolina comum por mês em SP. Deixe o arquivo para eu revisar.

A ferramenta `prepare_fuel_budget` aceita de 1 a 1000 litros inteiros. Com uma média fictícia de R$ 6,29 por litro, 80 litros custariam R$ 503,20. A conta usa a média sem arredondar e só arredonda o total para centavos.

## Revisar e baixar

Abra **Orçamentos** no painel do Abastevo. Se necessário, entre novamente na mesma conta e selecione **Atualizar**. Confira o chat, a semana, o estado, o combustível, os litros e o total.

- **Confirmar e baixar CSV** gera uma única vez a planilha com a amostra, a média, o volume e o total em centavos. Só você recebe o arquivo. Para ler a média em reais por litro, divida o numerador pelo denominador e depois por 1000.
- **Recusar** descarta o pedido. Responder “sim” na conversa não confirma nada. O orçamento não faz uma compra, pagamento ou publicação.

**Acompanhar a decisão**

> Meu orçamento de 80 litros já foi confirmado?

Com o recibo do pedido, o mesmo chat pode usar `fuel_budget_status` para consultar se a revisão está pendente, confirmada ou recusada. O chat recebe a decisão. O recibo não permite aprovar nem baixar o arquivo. Ele perde a validade quando a conexão termina. Evite enviá-lo a outras pessoas.

## Compatibilidade por cliente

**O que testamos com software oficial.** Em um ambiente isolado, os adaptadores do [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), da [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) e do [Google Gen AI](https://googleapis.github.io/js-genai/) consultaram preços fictícios, prepararam orçamentos e verificaram decisões. Usamos clientes MCP de 2025 e 2026. Nenhuma mensagem foi enviada a um modelo.

O painel está em português. Confira as opções da sua conta antes de tentar conectar.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. Se a configuração oferecer OAuth com cliente público predefinido, selecione essa opção. Confira se o endereço de retorno exibido pelo ChatGPT é idêntico ao que está em **Conectar um chat**. Ele pode variar por integração.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. Em um conector personalizado, escolha OAuth e **Your own OAuth client**. Use o identificador cadastrado. Para um cliente público, deixe o campo de segredo vazio. Se a organização controla os conectores, peça a autorização do administrador.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. O Google descreve apps personalizados para adultos nos Estados Unidos, em inglês, com conta pessoal e histórico ativado. A disponibilidade no Brasil continua sem confirmação. Se a opção aparecer, o responsável deve conferir o retorno e o método de autenticação no [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) antes de cadastrar o cliente.

**No terminal.** [Claude Code](https://code.claude.com/docs/en/mcp) e [Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) são clientes distintos dos aplicativos acima. Confira o retorno cadastrado para cada um. Se o retorno for local, use a porta fixa do cadastro.

## Configuração técnica

O responsável pela instalação precisa habilitar o serviço e a consulta de preços, configurar HTTPS e cadastrar previamente cada cliente com seu endereço de retorno exato. Clientes confidenciais exigem configuração separada entre o operador e o provedor. Nunca informe um segredo no painel ou na conversa. O servidor usa [MCP por HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) na versão `2025-11-25` ou com [descoberta por solicitação](https://modelcontextprotocol.io/specification/2026-07-28/basic/lifecycle) na versão `2026-07-28`, em `/mcp`. Consulte os metadados em `/.well-known/oauth-protected-resource/mcp` e `/.well-known/oauth-authorization-server`.

Use o fluxo de código de autorização com PKCE `S256`, um valor de `state` único e o endereço completo do recurso em `resource` nos dois passos. Valide `state` e o emissor `iss` no retorno. Troque o código uma única vez em até 60 segundos. O token serve apenas para esse recurso. A conexão exige autenticação para listar as ferramentas. Não há cadastro dinâmico nem renovação automática. Ao expirar, autorize uma nova conexão.

## Privacidade e revogação

O chat recebe a resposta das ferramentas, incluindo os valores do orçamento. O provedor pode manter sua conversa conforme as regras dele. Nunca envie chaves, códigos de acesso, documentos, placas ou localização precisa. As ferramentas não leem seu perfil, empresas ou histórico pessoal.

Em **Conexões**, escolha o chat e **Revogar acesso**. Os pedidos abertos dessa conexão são descartados. A revogação não apaga mensagens já enviadas nem arquivos baixados. Fechar a aba ou sair de outra sessão não substitui a revogação.

## Dúvidas e erros

### A conexão não abre

Confira o endereço e o identificador do cliente. Se a autorização terminou ou o código já foi usado, inicie outra conexão. Se houver muitas tentativas, aguarde um minuto.

### Não há resultado para o estado

Pode faltar uma amostra publicada para o combustível ou a fonte pode estar indisponível. Não interprete a ausência como preço zero.

### Não vejo o orçamento

Confira a conta e a permissão adicional. Atualize o painel. Só cabe um pedido por conexão de cada vez. Pedidos repetidos são recusados. Se o serviço reiniciar, reconecte o chat e faça um novo pedido.

### A cópia ou a conexão falhou

Se **Copiar endereço** ou **Copiar identificador** não funcionar, selecione o texto público e copie manualmente. Se a lista falhar, escolha **Recarregar lista**. Após uma interrupção ao confirmar, verifique os downloads antes de repetir o pedido. A confirmação não gera uma segunda cópia.
