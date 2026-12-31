// The cases of contracts/lean/Abastevo/Rules/BackofficeDefense.lean against the
// real words of the page (B-BR-BO-82).
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { compileApp } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const NOW = '2026-12-25T12:00:00Z';
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const cases = (model) => {
  const stored = path.join(root, '..', 'contracts', 'testdata', 'lean', `${model}.json`);
  const file = JSON.parse(fs.readFileSync(stored, 'utf8'));
  assert.equal(file.model, model);
  assert.ok(file.cases.length > 0);
  return file.cases;
};

// Reads the sentence back: who confirmed, who stayed in another mode and who gave no news.
function said(text, { SERVERS, MODES }) {
  const out = { answers: text !== '', confirmed: [], stayed: [], silent: [] };
  const code = (name) => Object.keys(SERVERS).find((server) => SERVERS[server] === name);
  const servers = (names) => (names === 'Nenhum servidor' ? [] : names.split(' e ').map(code));
  for (const sentence of text === '' ? [] : text.replace(/\.$/, '').split('. ')) {
    const [, names, what] = /^([^:]+): (.+)$/.exec(sentence) ?? [];
    const mode = MODES.find(([, name]) => what === `ficou em “${name}”`);
    if (/^confirmado às \d\d:\d\d$/.test(what)) out.confirmed.push(...servers(names));
    else if (mode !== undefined) out.stayed.push([servers(names)[0], mode[0]]);
    else if (what === 'sem notícias, não confirmou') out.silent.push(...servers(names));
    else assert.fail(`a sentence that the contract does not know: ${sentence}`);
  }
  return out;
}

test('B-BR-BO-82: the page says what each server confirmed, and nothing before', async () => {
  const words = await import(pathToFileURL(path.join(app.outDir, 'defensewords.js')).href);
  for (const { in: order, out } of cases("backoffice/defence-confirmation")) {
    const text = words.followed({ now: NOW, servers: order.servers }, order.mode, order.revision);
    assert.deepEqual(said(text, words), out, `${JSON.stringify(order)}: ${text}`);
  }
});
