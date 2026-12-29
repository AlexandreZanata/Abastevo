// Local-only SDK interoperability. The parent browser drives consent and review.
// The only data on stdout are private pipe messages to that browser.
import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { createInterface } from 'node:readline';
import { Client, StreamableHTTPClientTransport, UnauthorizedError } from '@modelcontextprotocol/client';
import { Client as LegacyClient } from '@modelcontextprotocol/sdk/client/index.js';
import { StreamableHTTPClientTransport as LegacyTransport } from '@modelcontextprotocol/sdk/client/streamableHttp.js';
import { mcpTools } from '@anthropic-ai/sdk/helpers/beta/mcp';
import { mcpToTool } from '@google/genai';
import { MCPServerStreamableHttp } from '@openai/agents-core';

const origin = process.argv[2];
assert.match(origin, /^https:\/\/127\.0\.0\.1:\d+$/);
const url = new URL('/mcp', origin);
const redirect = 'https://client.invalid/callback';
const input = createInterface({ input: process.stdin })[Symbol.asyncIterator]();
async function browser(message) {
  process.stdout.write(JSON.stringify(message) + '\n');
  const { value, done } = await input.next();
  assert.equal(done, false);
  return value;
}

const originalFetch = globalThis.fetch;
const seen = new Set();
globalThis.fetch = async (target, options) => {
  const u = new URL(target instanceof Request ? target.url : String(target));
  assert.equal(u.origin, origin);
  seen.add(u.pathname);
  return originalFetch(target, { ...options, redirect: 'error' });
};
const info = { name: 'abastevo-interop', version: '1.0' };
const query = { state: 'SP', fuel: 'GASOLINE_REGULAR' };
const scope = 'prices.read budget.prepare';
let stage;
async function exercise(name, litres) {
  // Independent SDKs have separate JSON-RPC request ID sequences. Give
  // each a fresh authorization, as a real connection would receive.
  stage = name + ' OAuth discovery';
  seen.clear();
  let token, verifier, authorizing, discovery;
  const state = randomBytes(24).toString('hex');
  const provider = {
    redirectUrl: redirect,
    clientMetadata: { redirect_uris: [redirect], token_endpoint_auth_method: 'none', scope },
    clientInformation: () => ({ client_id: 'demo', token_endpoint_auth_method: 'none' }),
    state: () => state,
    discoveryState: () => discovery,
    saveDiscoveryState: value => { discovery = value; },
    saveCodeVerifier: value => { verifier = value; },
    codeVerifier: () => verifier,
    tokens: () => token,
    saveTokens: value => { token = value; },
    redirectToAuthorization: value => { authorizing = value; },
  };
  const options = { versionNegotiation: { mode: 'auto' } };
  const transport = () => new StreamableHTTPClientTransport(url, { authProvider: provider });
  const first = transport();
  await assert.rejects(new Client(info, options).connect(first), UnauthorizedError);
  assert.equal(authorizing.origin, origin);
  assert.equal(authorizing.searchParams.get('resource'), url.href);
  assert.equal(authorizing.searchParams.get('scope'), scope);
  assert.equal(authorizing.searchParams.get('code_challenge_method'), 'S256');
  stage = 'consent and S256 exchange';
  const callback = new URL(await browser({ authorize: authorizing.href }));
  assert.equal(callback.origin + callback.pathname, redirect);
  assert.equal(callback.searchParams.get('state'), state);
  assert.equal(callback.searchParams.get('iss'), origin);
  await first.finishAuth(callback.searchParams);
  await first.close();
  assert.equal(token.scope, scope);
  assert.ok(token.expires_in > 0 && token.expires_in <= 600);
  for (const path of ['/.well-known/oauth-protected-resource/mcp', '/.well-known/oauth-authorization-server', '/token']) {
    assert.ok(seen.has(path));
  }
  stage = 'stateless MCP discovery';
  const client = new Client(info, options);
  await client.connect(transport());
  stage = 'server/discover';
  const discovered = await client.discover();
  assert.ok(discovered.supportedVersions.includes('2026-07-28'));
  stage = 'tools/list';
  const listing = await client.listTools();
  assert.equal(listing.ttlMs, 0);
  assert.equal(listing.cacheScope, 'private');
  const tools = listing.tools;
  assert.deepEqual(tools.map(t => t.name), ['anp_weekly_price', 'prepare_fuel_budget', 'fuel_budget_status', 'prepare_fleet_budget']);
  assert.equal(tools[1]._meta.securitySchemes[0].scopes.join(' '), scope);
  assert.equal(tools[3]._meta.securitySchemes[0].scopes.join(' '), scope);
  assert.equal(tools[3].annotations.readOnlyHint, false);
  assert.equal(tools[3].annotations.idempotentHint, false);
  assert.equal(tools[3].inputSchema.additionalProperties, false);
  const call = (name, args) => client.callTool({ name, arguments: args });
  stage = 'modern price';
  const price = await call('anp_weekly_price', query);
  assert.equal(price.structuredContent.mean_brl_per_litre, '6.290');
  assert.equal(price.structuredContent.quote.observations, 1);
  const requestInit = { headers: { Authorization: 'Bearer ' + token.access_token } };
  stage = '2025 MCP initialization';
  let adapter, invoke;
  if (name === 'OpenAI Agents') {
    adapter = new MCPServerStreamableHttp({ url: url.href, requestInit });
    await adapter.connect();
    assert.equal((await adapter.listTools()).length, 4);
    invoke = (tool, args) => adapter.callTool(tool, args);
  } else {
    adapter = new LegacyClient(info);
    await adapter.connect(new LegacyTransport(url, { requestInit }));
    const legacyTools = (await adapter.listTools()).tools;
    assert.equal(legacyTools.length, 4);
    if (name === 'Anthropic') {
      const anthropic = mcpTools(legacyTools, adapter);
      invoke = (tool, args) => anthropic.find(entry => entry.name === tool).run(args);
    } else {
      const google = mcpToTool(adapter);
      assert.equal((await google.tool()).functionDeclarations.length, 4);
      invoke = (name, args) => google.callTool([{ name, args }]);
    }
  }
  stage = name + ' price';
  assert.ok(JSON.stringify(await invoke('anp_weekly_price', query)).includes('6.290'));
  stage = name + ' budget';
  const prepared = await invoke('prepare_fuel_budget', { ...query, litres });
  const encoded = JSON.stringify(prepared);
  assert.ok(encoded.includes('pending_confirmation') && encoded.includes(String(litres * 629)));
  const receipt = encoded.replaceAll('\\', '').match(/"receipt":"([A-Za-z0-9_-]+)"/)?.[1];
  assert.ok(receipt);
  const status = async () => (await call('fuel_budget_status', { receipt })).structuredContent.status;
  assert.equal(await status(), 'pending_confirmation');
  stage = name + ' signed review';
  const decision = await browser({ litres });
  assert.equal(await status(), decision);
  const result = JSON.stringify(await invoke('fuel_budget_status', { receipt }));
  assert.ok(result.includes(decision) && !result.includes('csv'));
  stage = name + ' aggregate fleet budget';
  const trips = litres;
  const fleet = await invoke('prepare_fleet_budget', { ...query,
    trip_km: 120, trips_per_month: trips, km_per_litre_tenths: 30 });
  const response = JSON.stringify(fleet).replaceAll('\\', '');
  assert.ok(response.includes('pending_confirmation') && response.includes(String(trips * 40 * 629)));
  assert.ok(response.includes('monthly_km') && !response.includes('csv'));
  const fleetReceipt = response.match(/"receipt":"([A-Za-z0-9_-]+)"/)?.[1];
  assert.ok(fleetReceipt);
  const fleetStatus = async () => (await call('fuel_budget_status', { receipt: fleetReceipt })).structuredContent.status;
  assert.equal(await fleetStatus(), 'pending_confirmation');
  stage = name + ' signed fleet review';
  const fleetDecision = await browser({ trips });
  assert.equal(await fleetStatus(), fleetDecision);
  stage = 'revocation';
  await browser({ revoke: true });
  assert.equal((await fetch(url, { method: 'POST', headers: requestInit.headers })).status, 401);
  await Promise.all([client.close(), adapter.close()]);
}

try {
  await exercise('OpenAI Agents', 40);
  await exercise('Anthropic', 80);
  await exercise('Google Gen AI', 120);
  process.stdout.write('{"done":true}\n');
} catch (error) {
  // Tokens, redirects, query parameters and tool arguments never go to the log.
  process.stderr.write('SDK check failed at ' + stage + ' (' + error.name + ')\n');
  process.exitCode = 1;
} finally {
  process.stdin.destroy();
}
