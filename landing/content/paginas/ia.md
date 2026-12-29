---
title: Como conectar seu chat de IA ao Abastevo
headline: Preços da ANP no seu chat
description: As conexões estão em teste. Só a consulta de preços da ANP no ChatGPT foi verificada, com uma conta de teste. Gemini e Claude ainda não estão abertos ao público.
slug: ia
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-29
---

## Antes de conectar

**Já entra com Google?** O painel ainda exige a chave do Abastevo. No Android, abra **Perfil**, toque em **Gerenciar conta** e procure **Chave da sua conta**. Toque no ícone de olho (**Mostrar**) e desbloqueie o aparelho quando solicitado. Se a chave não estiver salva neste aparelho, use a cópia que guardou dessa mesma conta.

A janela de autorização pede a chave da conta Abastevo. Digite-a somente em **https://www.abastevo.com.br**. Nunca a envie na conversa. Você não precisa informar a senha do Google nem uma chave de API do provedor de IA.

## Como autorizar

1. No ChatGPT, abra **Plugins**, selecione **Abastevo** e use **Connect** na ficha do app. Se essa opção não aparecer, confira se a integração está disponível para a sua conta. Gemini e Claude seguem os passos específicos acima.
2. Na janela do Abastevo, verifique o domínio e entre. Confira o nome do chat e o endereço de retorno. Se você não iniciou o pedido, escolha **Recusar**.
3. Para consultar preços, mantenha apenas `prices.read`. Para também preparar um orçamento, marque a permissão adicional `budget.prepare` se o chat a solicitar. Ela começa desmarcada.
4. Selecione **Autorizar** e volte à conversa. O acesso termina em até 10 minutos a partir da entrada no Abastevo.

**Só aparece a consulta?** No ChatGPT, mesmo após usar **Connect**, **Refresh tools** em **Settings** ou **Reconnect**, o acesso pode continuar limitado a preços. Na janela do Abastevo, procure a opção **Permitir também que o chat prepare orçamentos para minha revisão** (`budget.prepare`). Dizer “sim” no chat não libera o orçamento.

Se essa opção não aparecer, peça só uma estimativa na conversa.

> Use a média publicada pela ANP para estimar o gasto com 80 litros de gasolina comum em SP. Mostre a conta aqui, sem salvar um pedido no Abastevo nem gerar CSV.

## O que pedir

**Consultar preços**

> Qual foi a média da gasolina comum em SP na última pesquisa da ANP? Mostre o período e o tamanho da amostra.

A ferramenta `anp_weekly_price` consulta uma unidade da federação e um combustível por vez. Aceita gasolina comum, etanol, diesel S10 ou diesel S500. A média semanal é uma referência da amostra. O valor na bomba pode mudar. A consulta não mistura preços da comunidade.

**Preparar um orçamento com a permissão adicional**

> Prepare um orçamento de 80 litros de gasolina comum por mês em SP. Deixe o arquivo para eu revisar.

A ferramenta `prepare_fuel_budget` aceita de 1 a 1000 litros inteiros. Com uma média fictícia de R$ 6,29 por litro, 80 litros custariam R$ 503,20. A conta usa a média sem arredondar e só arredonda o total para centavos.

**Estimar o combustível de uma frota**

> Minha frota faz 900 viagens por mês em SP, de 120 km cada, com rendimento médio de 3 km/L. Estime o gasto com diesel S10.

Quando disponível na conexão, a ferramenta `prepare_fleet_budget` usa a média semanal da ANP para o estado e o combustível (`DIESEL_S10` neste exemplo). Informe a distância total de cada viagem, incluindo a volta quando houver, e o número de viagens de toda a frota. O exemplo soma 108.000 km e 36.000 litros por mês. Pedágios, salários, frete e taxas ficam fora da estimativa. Não envie placas ou trajetos.

## Revisar e baixar

Abra **Orçamentos** no painel do Abastevo. Se necessário, entre novamente na mesma conta e selecione **Atualizar**. Confira o chat, a semana, o estado, o combustível, os litros e o total. Para uma frota, confira também a distância, o número de viagens e o rendimento.

- **Confirmar e baixar CSV** gera uma única vez a planilha com a amostra, a média, o volume e o total em centavos. Só você recebe o arquivo. Para ler a média em reais por litro, divida o numerador pelo denominador e depois por 1000.
- **Recusar** descarta o pedido. Responder “sim” na conversa não confirma nada. O orçamento não faz uma compra, pagamento ou publicação.

**Acompanhar a decisão**

> Meu orçamento de 80 litros já foi confirmado?

Com o recibo do pedido, o mesmo chat pode usar `fuel_budget_status` para consultar se a revisão está pendente, confirmada ou recusada. O chat recebe a decisão. O recibo não permite aprovar nem baixar o arquivo. Ele perde a validade quando a conexão termina. Evite enviá-lo a outras pessoas.

## Compatibilidade por cliente

**Teste técnico separado.** Em um ambiente isolado, os adaptadores do [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), da [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) e do [Google Gen AI](https://googleapis.github.io/js-genai/) consultaram preços fictícios, prepararam orçamentos e verificaram decisões. Esse ensaio usou clientes MCP de 2025 e 2026 sem enviar mensagens a um modelo.

O painel está em português. O MCP permite ao chat chamar ferramentas. O OAuth concede acesso temporário. A disponibilidade depende da conta e da organização.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. Só a consulta de preços foi verificada, em uma conta de teste, junto com a conexão e a revogação do acesso. Preparar orçamentos pelo ChatGPT ainda não foi verificado. A presença do plugin em outras contas depende da configuração.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. O app personalizado com OAuth é privado do titular. A configuração no [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) exige a conferência do endereço de retorno. Um cadastro privado não libera o app para outras pessoas.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. Na organização observada, somente o proprietário podia adicionar o conector. Se ele configurar **Your own OAuth client**, deve usar o identificador cadastrado e deixar o segredo em branco no caso de um cliente público.

Para configurar um cliente compartilhado, consulte **Conectar um chat** no painel. Use o endereço terminado em `/mcp` e o identificador público somente se o cliente estiver cadastrado. Clientes privados recebem as instruções separadamente.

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

Se a conexão permite apenas consultar preços, não há pedido para revisar. Se concedeu a permissão adicional, confira a conta e atualize o painel. Só cabe um pedido por conexão de cada vez. Pedidos repetidos são recusados. Se o serviço reiniciar, reconecte o chat e faça um novo pedido.

### A cópia ou a conexão falhou

Se **Copiar endereço** ou **Copiar identificador** não funcionar, selecione o texto público e copie manualmente. Se a lista falhar, escolha **Recarregar lista**. Após uma interrupção ao confirmar, verifique os downloads antes de repetir o pedido. A confirmação não gera uma segunda cópia.
