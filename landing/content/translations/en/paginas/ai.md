---
title: How to connect your AI chat to Abastevo
headline: ANP prices in your chat
description: The connections are in testing. Only the ANP price lookup in ChatGPT was verified, with a test account. Gemini and Claude are not open to the public yet.
slug: ai
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-29
translationOf: /ia/
sourceRevision: 2026-12-29
translationStatus: reviewed
reviewedBy: AI review (Codex)
reviewedAt: 2026-12-29
---

## Before you connect

**Already sign in with Google?** The dashboard still requires your Abastevo key. On Android, open **Perfil** (Profile), tap **Gerenciar conta** (Manage account) and look for **Chave da sua conta** (Your account key). Tap the eye icon, **Mostrar** (Show), and unlock your device when prompted. If the key is missing from this device, use the copy you saved for the same account.

The authorization window asks for your Abastevo account key. Enter it only at **https://www.abastevo.com.br**. Never send it in a chat. You do not need to provide your Google password or an AI provider API key.

## Authorize access

1. In ChatGPT, open **Plugins**, select **Abastevo** and choose **Connect** on the app page. If you cannot see this option, check whether your account has access to the integration. For Gemini and Claude, follow the instructions above.
2. In the Abastevo window, check the domain and sign in. Verify the chat name and return address. If you did not start this request, select **Recusar** (Decline).
3. To check prices, keep only `prices.read`. To prepare a budget as well, tick the additional permission `budget.prepare` if the chat requests it. It starts unchecked.
4. Select **Autorizar** (Authorize) and return to your chat. Access ends within 10 minutes of signing in to Abastevo.

**Only seeing the price lookup?** In ChatGPT, access may remain limited to prices even after using **Connect**, **Refresh tools** in **Settings** or **Reconnect**. In the Abastevo window, look for **Permitir também que o chat prepare orçamentos para minha revisão** (allow the chat to prepare budgets for my review, `budget.prepare`). Saying “yes” in chat does not enable budgets.

If the option is missing, ask for an estimate in chat only.

> Use the published ANP average to estimate the cost of 80 litres of regular gasoline in SP. Show the calculation here, without saving a request in Abastevo or generating a CSV.

## What to ask

**Check prices**

> What was the average price of regular gasoline in SP in the latest ANP survey? Include the dates and sample size.

The `anp_weekly_price` tool checks one Brazilian state or federal district and one fuel at a time. Choose regular gasoline, ethanol, S10 diesel or S500 diesel. The weekly mean represents the sample. Pump prices may differ. The lookup excludes community prices.

**Prepare a budget with the additional permission**

> Prepare a monthly budget for 80 litres of regular gasoline in SP. Leave the file for me to review.

The `prepare_fuel_budget` tool accepts 1 to 1000 whole litres. At a fictitious mean of R$ 6.29 per litre, 80 litres would cost R$ 503.20. Only the total is rounded to cents, using the unrounded mean.

**Estimate fuel costs for a fleet**

> My fleet makes 900 trips per month in SP, each covering 120 km, with an average fuel economy of 3 km/L. Estimate the cost of S10 diesel.

When available on your connection, the `prepare_fleet_budget` tool uses the ANP weekly average for the state and fuel (`DIESEL_S10` here). Give the total distance per trip, including the return leg if applicable, and the number of trips across the fleet. This example totals 108,000 km and 36,000 litres per month. The estimate excludes tolls, wages, freight charges and fees. Keep licence plates and routes out of your message.

## Review and download

Open **Orçamentos** in the Abastevo dashboard. Sign back into the same account if needed and select **Atualizar**. Check the chat, week, state, fuel, litres and total. For a fleet, also check the distance, number of trips and fuel economy.

- **Confirmar e baixar CSV** generates the spreadsheet once with the sample, mean, volume and total in cents. Only you receive the file. For the mean in reais per litre, divide the numerator by the denominator and then by 1000.
- **Recusar** discards the request. Saying “yes” in chat has no effect. A budget makes no purchase, payment or publication.

**Follow the decision**

> Has my 80-litre budget been confirmed?

With the receipt from the request, the same chat can use `fuel_budget_status` to check whether review is pending, confirmed or rejected. The chat receives the decision. The receipt cannot approve or download the file. It expires with the connection. Keep it private.

## Client compatibility

**Separate technical test.** In an isolated environment the [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) and [Google Gen AI](https://googleapis.github.io/js-genai/) adapters read fictitious prices, prepared budgets and checked decisions. This test used 2025 and 2026 MCP clients without sending messages to a model.

The dashboard is in Portuguese. MCP lets the chat use tools. OAuth grants temporary access. Availability depends on your account and organization.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. Only the price lookup was verified, on a test account, along with connecting and revoking access. Preparing budgets through ChatGPT has not been verified yet. Whether other accounts see the plugin depends on their settings.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. The custom OAuth app is private to the account holder. Setup in [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) requires checking the return address. Private registration does not grant access to others.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. In the organization we checked, only the owner could add the connector. If the owner sets up **Your own OAuth client**, they should use the registered ID and leave the secret blank for a public client.

For shared client setup, see **Conectar um chat** (Connect a chat) on the dashboard. Use the address ending in `/mcp` and the public ID only if the client is registered. Private clients receive instructions separately.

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

If your connection only permits price lookups, there is no request to review. If you granted the additional permission, check the account and refresh the dashboard. Each connection can have one pending request at a time. Repeated requests are refused. If the service restarts, reconnect your chat and request a new budget.

### Copying or loading failed

If **Copiar endereço** or **Copiar identificador** fails, select and copy the public text manually. If the list fails, choose **Recarregar lista**. After an interrupted confirmation, check your downloads before repeating the request. Confirmation cannot generate a second copy.
