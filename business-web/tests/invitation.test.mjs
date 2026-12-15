import test from 'node:test';
import assert from 'node:assert/strict';
import { compile } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { takeInvitation } = await load('invitation');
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
