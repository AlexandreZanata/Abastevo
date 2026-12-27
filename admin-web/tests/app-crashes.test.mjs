import test, {after, before} from 'node:test';
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {compileApp, jsonResponse, settle} from './support/fake-dom.mjs';

let app;
before(() => { app = compileApp(fileURLToPath(new URL('..', import.meta.url))); });
after(() => app.cleanup());

async function open(permissions, status) {
  const seen = [];
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        const session = {key_fingerprint: 'fixture', expires_at: '2027-01-01T00:00:00Z', owner: false, permissions};
        return jsonResponse(200, init.method === 'POST' ? {...session, csrf_token: 'fixture-session'} : session);
      }
      seen.push(input);
      return jsonResponse(status, {groups: [{signature: 'a'.repeat(64), count: 3,
        report: {version: '3.1.0', android: 35, model: 'Sample', screen: 'home', frames: ['app.Map.open:11']}}]});
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/crashes/');
  await settle();
  return {page, seen};
}

test('crash groups require their own permission and show counts and frames', async () => {
  const denied = await open(['usage.read'], 200);
  assert.equal(denied.seen.includes('/v1/admin/crashes'), false);
  const {page, seen} = await open(['crashes.read'], 200);
  assert.equal(seen.includes('/v1/admin/crashes'), true);
  assert.equal(page.byId('view-crashes').hidden, false);
  assert.match(page.byId('crash-results').textContent, /3 × .*3.1.0/);
  assert.match(page.byId('crash-results').textContent, /app.Map.open:11/);
});

test('disabled crash collection shows no reports', async () => {
  const {page} = await open(['crashes.read'], 404);
  assert.match(page.byId('crash-results').textContent, /desativado/);
});
