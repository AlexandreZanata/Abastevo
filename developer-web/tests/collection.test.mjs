import assert from 'node:assert/strict';
import test from 'node:test';
import { requestExample } from '../scripts/collection.mjs';

const spec = {
  servers: [{ url: 'https://api.abastevo.com.br' }],
  security: [{ bearerApiKey: [] }],
  components: { parameters: { id: { name: 'id', in: 'path', required: true } } },
};
const route = '/v1/data/stations/{id}';
const operation = {
  parameters: [
    { $ref: '#/components/parameters/id' },
    { name: 'q', in: 'query', required: true },
    { name: 'enabled', in: 'query' },
  ],
  'x-abastevo-example': { id: 'abc-1', q: "A & ação's", enabled: false },
};
const example = (fields, op = {}) => requestExample(spec, route,
  { ...operation, 'x-abastevo-example': fields, ...op });

test('examples resolve path references, preserve false and encode query strings once', () => {
  assert.equal(requestExample(spec, route, operation),
    'https://api.abastevo.com.br/v1/data/stations/abc-1?q=A+%26+a%C3%A7%C3%A3o%27s&enabled=false');
});

test('reject incomplete, ambiguous or credential-bearing downloads', () => {
  const ok = { id: 'abc', q: 'x' };
  for (const fields of [null, [], {}, { id: 'abc' }, { q: 'x' }, { ...ok, q: '' },
    { ...ok, surprise: 1 }, { ...ok, q: {} }, { ...ok, q: null }, { ...ok, q: ['z'] }]) {
    assert.throws(() => example(fields));
  }
  for (const id of ['.', '..', '../x', 'x/y', 'x?z', '{{token}}', '%2e%2e', "a'b"]) {
    assert.throws(() => example({ ...ok, id }));
  }
  assert.throws(() => example(ok, { security: [] }));
  assert.throws(() => example(ok, { security: [{}] }));
  assert.throws(() => example({ ...ok, api_key: 'test' }, {
    parameters: [...operation.parameters, { name: 'api_key', in: 'query' }],
  }));
  assert.throws(() => requestExample({ ...spec, servers: [{ url: 'https://example.org' }] }, route, operation));
  assert.throws(() => requestExample(spec, '/v1/data/../x/{id}', operation));
});
