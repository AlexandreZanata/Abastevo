import test from 'node:test';
import assert from 'node:assert/strict';
import { compile } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { mountInvitation, takeInvitation } = await load('invitation');
const CODE = 'AIN1.7b0e2a54-0000-4000-8000-000000000901.' + 'A'.repeat(43);
function address(hash, search = '') {
  const replaced = [];
  return { replaced, location: { hash, search, pathname: '/empresas/' }, history: { replaceState: (_, __, url) => replaced.push(url) } };
}

test('a handed-over link gives its code once and leaves the address at once', () => {
  const page = address('#invitation=' + encodeURIComponent(CODE));
  assert.equal(takeInvitation(page), CODE); assert.deepEqual(page.replaced, ['/empresas/']);
});

test('anything that is not an invitation code is dropped and never shown', () => {
  for (const value of ['', 'AIN1.', 'AIN2.' + 'A'.repeat(43), CODE + '<b>', 'A'.repeat(300), '%E0%A4%A', CODE + '%0Aextra', 'AIN1.' + 'A'.repeat(300)]) {
    const page = address('#invitation=' + value); assert.equal(takeInvitation(page), '', value); assert.deepEqual(page.replaced, ['/empresas/']);
  }
  const other = address('#workspace'); assert.equal(takeInvitation(other), ''); assert.deepEqual(other.replaced, []);
});

test('a broken link says so instead of showing nothing, and a whole one replaces the notice', () => {
  const nodes = {};
  const node = id => nodes[id] ??= { hidden: true, value: '', textContent: '', focus() {} };
  const page = { ...address('#invitation=AIN1.short'), listeners: {}, addEventListener(name, run) { this.listeners[name] = run; } };
  mountInvitation({ getElementById: node }, page);
  assert.equal(nodes['invitation-card'].hidden, true); assert.equal(nodes['invitation-code'].value, '');
  assert.match(nodes['invitation-broken'].textContent, /link de convite está incompleto. Peça um novo convite/);
  page.location.hash = '#invitation=' + encodeURIComponent(CODE); page.listeners.hashchange();
  assert.equal(nodes['invitation-broken'].textContent, ''); assert.equal(nodes['invitation-card'].hidden, false); assert.equal(nodes['invitation-code'].value, CODE);
});
