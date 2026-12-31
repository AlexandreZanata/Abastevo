// The cases of contracts/lean/Abastevo/Rules/RestPanel.lean against the page
// that shows which modules work (BO-118), as a person reads it.
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const NOW = Date.parse('2026-12-25T12:00:00Z');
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

const SAYS = [
  [/^Ninguém olhou os módulos ainda\./, 'never'], [/^Ninguém olha os módulos há mais de 20 minutos\./, 'old'],
  [/^\d+ módulos? (tem|têm) problema\./, 'problems'], [/^Nenhum problema encontrado\./, 'nothing found'], [/^Tudo funciona\./, 'works'],
];

test('BO-118: the page lists each problem, the worst first, and calls only a fresh and complete look good', async (t) => {
  // The limit is exact to the millisecond, so the clock stands still.
  t.mock.timers.enable({ apis: ['Date'], now: NOW });
  let health = { looked_at: null, modules: [], incidents: [] };
  const page = await app.mount({
    home: false,
    background: [],
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        const expires_at = new Date(NOW + 36e6).toISOString();
        return jsonResponse(200, init.method === 'POST' ? { csrf_token: 'fixture-session', expires_at }
          : { key_fingerprint: 'fixture', expires_at, owner: true, member_name: '', permissions: [] });
      }
      if (input === '/v1/admin/module-health') return jsonResponse(200, health);
      return jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/modules/');
  await settle();
  for (const { in: look, out } of cases("rest/module-page")) {
    const looked_at = look.age === null ? null : new Date(NOW - look.age).toISOString();
    health = {
      looked_at,
      incidents: [],
      modules: look.modules.map(({ level, silent }, i) => ({
        module: `m${i}`, label: String(i), declared: true, answered: 0, failed: 0, refused: 0, slow: 0, level,
        signals: Array.from({ length: silent }, (_, n) => ({ signal: `s${n}`, level: 'HEALTHY', look: 'UNKNOWN', detail: '', looked_at: new Date(NOW).toISOString() })),
      })),
    };
    page.byId('modules-refresh').dispatch('click');
    await settle();
    const status = page.byId('modules-status').textContent;
    const says = SAYS.filter(([sentence]) => sentence.test(status)).map(([, name]) => name).join();
    const problems = page.byId('modules-problems').children.map((row) => Number(row.querySelector('strong').textContent));
    assert.deepEqual({ says, problems }, out, `${JSON.stringify(look)}: ${status}`);
  }
});
