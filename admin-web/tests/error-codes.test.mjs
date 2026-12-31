// B-BR-BO-116: every code that an administrative route answers has a text.
import fs from 'node:fs';
import path from 'node:path';
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { compileApp } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const backend = path.join(root, '..', 'backend', 'internal');
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const load = (file) => import(pathToFileURL(path.join(app.outDir, file)).href);
const code = (name) => fs.readFileSync(path.join(backend, name), 'utf8');

// Written in parts, or by a layer around every route.
const COMPOSED = [
  ...['invalid', 'not-found', 'conflict', 'too-large', 'unavailable'].map((reason) => `helpdesk.${reason}`),
  'request.timeout', 'request.overloaded',
  // The one public route that the panel reads (Consultar posto).
  'station.bad-id', 'station.unavailable',
];
// Of the same shape, and not a code: names of downloaded files.
const OTHER = ['documento.pdf', 'foto.jpg'];

function handlers() {
  const folders = [
    ...fs.readdirSync(path.join(backend, 'modules')).map((name) => `modules/${name}/adapters/http`),
    'platform/backoffice',
  ].filter((folder) => fs.existsSync(path.join(backend, folder)));
  const files = folders.flatMap((folder) => fs.readdirSync(path.join(backend, folder))
    .filter((name) => name.endsWith('.go') && !name.endsWith('_test.go')).map((name) => `${folder}/${name}`));
  // What the handlers of the contributors share is in a file without a route.
  return [...files.filter((file) => file.startsWith('platform/') || code(file).includes('/v1/admin')), 'modules/contributor/adapters/http/common.go'];
}

test('every code of the administrative routes has a text of its own', async () => {
  const { errorMessage, ApiError } = await load('api.js');
  const { AUDIT_ACTIONS } = await load('audit.js');
  const permissions = [...code('modules/admin/domain/permission.go').matchAll(/Permission = "([^"]+)"/g)].map(([, name]) => name);
  const others = new Set([...permissions, ...AUDIT_ACTIONS.map(([action]) => action), ...OTHER]);
  const found = handlers().flatMap((file) => [...code(file).matchAll(/"([a-z][a-z-]*\.[a-z][a-z-]*)"/g)].map(([, name]) => name));
  const codes = [...new Set([...found, ...COMPOSED])].filter((name) => !others.has(name)).sort();
  assert.ok(codes.length > 60, `only ${codes.length} codes were found`);
  const unknown = errorMessage(new ApiError(500, 'a.b', '')).replace('a.b', '');
  const said = (name) => errorMessage(new ApiError(500, name, '')).replace(name, '');
  assert.deepEqual(codes.filter((name) => said(name) === unknown), []);
  assert.deepEqual(codes.map(said).filter((text) => /\b(claim|csrf|grant|tier|token)\b/i.test(text)), [], 'the person reads no internal word');
});
