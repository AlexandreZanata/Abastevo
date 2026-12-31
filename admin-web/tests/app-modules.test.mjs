import path from 'node:path';
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const route = '/admin/modules/';
let app;
before(() => { app = compileApp(fileURLToPath(new URL('..', import.meta.url))); });
after(() => app.cleanup());

async function openModules(answer, who = { owner: true, permissions: [] }) {
  const asked = [];
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        const session = { key_fingerprint: 'fixture', expires_at: '2026-12-30T20:00:00Z', ...who };
        return jsonResponse(200, init.method === 'POST' ? { ...session, csrf_token: 'fixture-session' } : session);
      }
      if (input === '/v1/admin/module-health') asked.push(init.method);
      return answer(input);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(route);
  await settle();
  return { page, asked };
}
const cells = (page, id) => page.byId(id).children.map((row) => row.children.map((cell) => cell.textContent));
const healthy = (module, label, more = {}) => ({ module, label, level: 'HEALTHY', declared: true, answered: 0, failed: 0, refused: 0, slow: 0, signals: [], ...more });
const overview = (more = {}) => ({ looked_at: new Date(Date.now() - 60e3).toISOString(), modules: [], incidents: [], ...more });

test('the open problems come in words, the worst first, and the closed ones apart', async () => {
  const { page, asked } = await openModules(() => jsonResponse(200, overview({
    modules: [
      healthy('forum', 'Fórum', { answered: 1200 }),
      healthy('payments', 'Pagamentos por cartão e Pix', { level: 'BROKEN', answered: 40, failed: 3, slow: 1 }),
      healthy('company-trips', 'Viagens das empresas', { level: 'DEGRADED', signals: [
        { signal: 'positions-past-retention', level: 'DEGRADED', look: 'UNKNOWN', detail: 'code=timeout', looked_at: '2026-12-30T12:00:00Z' },
      ] }),
    ],
    incidents: [
      { module: 'company-trips', label: 'Viagens das empresas', signal: 'positions-past-retention', says: 'Posições passaram do prazo.', level: 'DEGRADED', detail: 'rows=2', revision: 'abc', opened_at: '2026-12-30T10:00:00Z', closed_at: null },
      { module: 'payments', label: 'Pagamentos por cartão e Pix', signal: 'http', level: 'BROKEN', detail: 'failed=3', revision: '0123456789abcdef', opened_at: '2026-12-30T11:00:00Z', closed_at: null },
      { module: 'forum', label: 'Fórum', signal: 'late', says: 'Um texto não saiu.', level: 'DEGRADED', detail: 'rows=1', revision: '', opened_at: '2026-12-29T10:00:00Z', closed_at: '2026-12-29T11:00:00Z' },
    ],
  })));
  assert.deepEqual(asked, ['GET']);
  assert.equal(page.byId('view-modules').hidden, false);
  assert.match(page.byId('modules-status').textContent, /^2 problemas abertos\. Última olhada: /);
  const open = cells(page, 'modules-open');
  assert.deepEqual(open.map(([module, state, says]) => [module, state, says]), [
    ['Pagamentos por cartão e Pix', 'Quebrado', 'Pedidos a este módulo falham ou demoram demais.'],
    ['Viagens das empresas', 'Com falha', 'Posições passaram do prazo.'],
  ]);
  assert.match(open[0][3], /failed=3/);
  assert.match(open[0][3], /0123456789ab$/);
  assert.deepEqual(cells(page, 'modules-closed').map(([module, , says]) => [module, says]), [['Fórum', 'Um texto não saiu.']]);
  assert.deepEqual(cells(page, 'modules-rows'), [
    ['Pagamentos por cartão e Pix', 'Quebrado', '40', '3', '1', '0'],
    ['Viagens das empresas', 'Com falha', '0', '0', '0', '1'],
    ['Fórum', 'Em ordem', '1.200', '0', '0', '0'],
  ]);
});

test('a watch that stopped or never looked is said, and never passes as good news', async () => {
  const never = await openModules(() => jsonResponse(200, overview({ looked_at: null, modules: [healthy('forum', 'Fórum')] })));
  assert.match(never.page.byId('modules-status').textContent, /Ninguém olhou os módulos ainda/);
  assert.doesNotMatch(never.page.byId('modules-status').textContent, /Nenhum problema/);
  const stopped = await openModules(() => jsonResponse(200, overview({ looked_at: '2026-12-01T10:00:00Z' })));
  assert.match(stopped.page.byId('modules-status').textContent, /A vigilância parou/);
  const good = await openModules(() => jsonResponse(200, overview()));
  assert.match(good.page.byId('modules-status').textContent, /^Nenhum problema aberto\./);
  assert.equal(good.page.byId('modules-open-table').hidden, true);
});

test('only the owner opens the page, and a failure shows no old table', async () => {
  const denied = await openModules(() => jsonResponse(200, overview()), { owner: false, permissions: ['usage.read'] });
  assert.deepEqual(denied.asked, []);
  assert.equal(denied.page.byId('view-modules').hidden, true);
  const failed = await openModules(() => jsonResponse(503, { code: 'unavailable' }));
  assert.notEqual(failed.page.byId('modules-error').textContent, '');
  assert.equal(failed.page.byId('modules-status').textContent, '');
  assert.deepEqual(cells(failed.page, 'modules-rows'), []);
});
