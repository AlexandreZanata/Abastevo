---
title: How to connect your AI chat to Abastevo
headline: Fuel prices in your AI chat
description: Look up ANP averages by Brazilian state and plan your monthly fuel budget in litres. Learn how permissions work and review the file before downloading.
slug: ai
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-28
translationOf: /ia/
sourceRevision: 2026-12-28
translationStatus: reviewed
reviewedBy: AI review (Codex)
reviewedAt: 2026-12-28
---

## Before you connect

**Connections with real accounts have not been verified.** We tested the flow locally with fictitious accounts and prices. The demo above runs in this browser and sends no messages. Before you start, ask the operator for the dashboard address and check whether your chat is registered.

On a configured installation you need an Abastevo account with an account key, a current browser and a chat that accepts remote MCP servers with OAuth. MCP lets the chat call tools. OAuth lets you grant temporary access. Abastevo does not ask for an AI API key. Your chat provider may require a plan or administrator approval.

## Authorize access

1. Open the assistant dashboard in a separate tab. Enter your account key **only on Abastevo**. Under **Conectar um chat**, check that the client is listed and copy the server address ending in `/mcp` and the public client ID.
2. In your chat, add an HTTP MCP integration using that address. Choose OAuth. If it requires a secret or the client is missing, stop. The operator needs to configure that access separately.
3. In the Abastevo window, verify the client name and redirect address. If you did not start the request, select **Recusar**.
4. For price lookups, grant only `prices.read`. To prepare a file too, request `budget.prepare` alongside the read permission and tick the additional option. It starts unchecked.
5. Select **Autorizar** and return to your chat. Access ends within 10 minutes of signing in to Abastevo.

## What to ask

**Check prices**

> What was the average price of regular gasoline in SP in the latest ANP survey? Include the dates and sample size.

The `anp_weekly_price` tool checks one Brazilian state or federal district and one fuel at a time. Choose regular gasoline, ethanol, S10 diesel or S500 diesel. The weekly mean represents the sample. Pump prices may differ. The lookup excludes community prices.

**Prepare a budget**

> Prepare a monthly budget for 80 litres of regular gasoline in SP. Leave the file for me to review.

The `prepare_fuel_budget` tool accepts 1 to 1000 whole litres. At a fictitious mean of R$ 6.29 per litre, 80 litres would cost R$ 503.20. Only the total is rounded to cents, using the unrounded mean.

## Review and download

Open **Orçamentos** in the Abastevo dashboard. Sign back into the same account if needed and select **Atualizar**. Check the chat, week, state, fuel, litres and total.

- **Confirmar e baixar CSV** generates the spreadsheet once with the sample, mean, volume and total in cents. Only you receive the file. For the mean in reais per litre, divide the numerator by the denominator and then by 1000.
- **Recusar** discards the request. Saying “yes” in chat has no effect. A budget makes no purchase, payment or publication.

**Follow the decision**

> Has my 80-litre budget been confirmed?

With the receipt from the request, the same chat can use `fuel_budget_status` to check whether review is pending, confirmed or rejected. The chat receives the decision. The receipt cannot approve or download the file. It expires with the connection. Keep it private.

## Client compatibility

**What we tested with official software.** In an isolated environment the [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) and [Google Gen AI](https://googleapis.github.io/js-genai/) adapters read fictitious prices, prepared budgets and checked decisions. We used 2025 and 2026 MCP clients. No messages were sent to a model.

The dashboard is in Portuguese. Check the options available on your account before trying to connect.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. If the settings offer OAuth with a predefined public client, select that option. Verify that the redirect address shown in ChatGPT matches the one under **Conectar um chat** exactly. It may vary by integration.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. In a custom connector, select OAuth and **Your own OAuth client**. Use the registered ID. For a public client, leave the secret field empty. If your organization manages connectors, ask the administrator for approval.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. Google describes custom apps for adults in the United States using English, a personal account and enabled history. Availability in Brazil remains unconfirmed. If the option appears, the operator should check the redirect and authentication method in [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) before registering the client.

**In a terminal.** [Claude Code](https://code.claude.com/docs/en/mcp) and [Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) are separate clients from the apps above. Check each client's registered redirect. For a local redirect, use the fixed port in the registration.

## Technical setup

The operator must enable the service and price lookups, configure HTTPS and register each client in advance with its exact redirect address. Confidential clients require separate setup between the operator and the provider. Never enter a secret on the dashboard or in the conversation. The server uses [MCP over HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) version `2025-11-25` or [per-request discovery](https://modelcontextprotocol.io/specification/2026-07-28/basic/lifecycle) with `2026-07-28` at `/mcp`. See metadata at `/.well-known/oauth-protected-resource/mcp` and `/.well-known/oauth-authorization-server`.

Use the authorization code flow with PKCE `S256`, unique `state` and the full resource address in `resource` at both steps. Verify `state` and the issuer `iss` on return. Exchange the code only once within 60 seconds. The token is valid only for that resource. Listing tools requires authentication. There is no dynamic registration or automatic renewal. Once access expires, authorize a new connection.

## Privacy and revocation

The chat receives tool results, including budget amounts. The provider may keep your conversation under its own policies. Never send keys, access codes, documents, licence plates or precise locations. Tools cannot read your profile, companies or personal history.

Under **Conexões**, choose the chat and **Revogar acesso**. Pending requests for that connection are discarded. Revocation does not erase previous messages or downloaded files. Closing the tab or signing out of a different session does not revoke access.

## Questions and errors

### The connection will not open

Check the address and client ID. If authorization expired or the code was used, start a new connection. After too many attempts, wait one minute.

### No result for the state

A published sample may be missing for the fuel or the source may be unavailable. A missing price does not mean zero.

### I cannot see my budget

Check the account and additional permission. Refresh the dashboard. Each connection can have one pending request at a time. Repeated requests are refused. If the service restarts, reconnect your chat and request a new budget.

### Copying or loading failed

If **Copiar endereço** or **Copiar identificador** fails, select and copy the public text manually. If the list fails, choose **Recarregar lista**. After an interrupted confirmation, check your downloads before repeating the request. Confirmation cannot generate a second copy.
