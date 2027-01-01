import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { gzipSync } from 'node:zlib';
import { EDITION, openEdition } from '../dev/edition.mjs';
import { createReport } from '../report.mjs';
import { loadBrand } from '../dev/brand.mjs';
import { city } from './fixture.mjs';

const sha = (bytes) => createHash('sha256').update(bytes).digest('hex');

/** Writes a small synthetic edition and returns its directory. */
function edition(t, { change = () => {}, bytes = (value) => value, digest = (value) => value } = {}) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'market-edition-'));
  t.after(() => fs.rmSync(directory, { recursive: true }));
  const places = { BR: { id: 'BR', uf: 'BR', name: 'Brasil', total: 9 }, 5100001: city(), 1300002: city({ id: '1300002', uf: 'AM' }), 1300003: city({ id: '1300003', uf: 'AM' }) };
  const source = (kind, total = 9) => ({ kind, month: '2026-10', total, rejected: 0, sha256: 'a'.repeat(64), url: 'https://www.gov.br/transportes/x' });
  const metadata = { version: 1, geographyRules: 'fleet-v1', month: '2026-10', reviewed: '2026-12-30', areas: 4, total: 9, sources: [source('city'), source('state'), source('models', 12), source('models-control', 12)] };
  const manifest = structuredClone(metadata);
  change({ manifest, metadata, places });
  const payload = bytes(gzipSync(JSON.stringify({ metadata, places })));
  fs.writeFileSync(path.join(directory, `${sha(payload)}.json.gz`), payload);
  fs.writeFileSync(path.join(directory, 'manifest.json'), JSON.stringify({ ...manifest, sha256: digest(sha(payload)) }));
  return directory;
}

test('returns only the requested cities, in the order asked', (t) => {
  const { compare } = openEdition(edition(t));
  const reply = compare([{ name: 'Alfa', uf: 'MT' }]);
  assert.deepEqual([reply.month, reply.rows.map((row) => row.id)], ['2026-10', ['5100001']]);
  assert.throws(() => compare([{ name: 'Alfa', uf: 'AM' }]), /2 matches/);
  assert.throws(() => compare([{ name: 'alfa', uf: 'MT' }]), /0 matches/);
  assert.throws(() => compare([{ name: 'Brasil', uf: 'BR' }]), /0 matches/);
});

test('refuses a damaged or unexpected edition', (t) => {
  const refuse = (options, message) => assert.throws(() => openEdition(edition(t, options)), message);
  refuse({ digest: () => 'b'.repeat(64) }, /ENOENT/);
  refuse({ digest: () => '../../x' }, /invalid digest/);
  refuse({ bytes: (value) => value.subarray(0, -20) }, /unexpected end of file/);
  refuse({ change: ({ manifest }) => { manifest.version = 2; } }, /version/);
  refuse({ change: ({ manifest }) => { manifest.month = '2026-13'; } }, /competence/);
  refuse({ change: ({ manifest }) => { manifest.reviewed = '2026-09-01'; } }, /competence/);
  refuse({ change: ({ manifest }) => { manifest.reviewed = '2026-02-31'; } }, /competence/);
  refuse({ change: ({ manifest }) => { manifest.sources[0].url = 'https://www.gov.br.evil.test/x'; } }, /source/);
  refuse({ change: ({ manifest }) => { manifest.sources[0].url = 'https://user@www.gov.br/transportes/x'; } }, /source/);
  refuse({ change: ({ manifest }) => { manifest.sources[0].url = 'https://www.gov.br:8443/transportes/x'; } }, /source/);
  refuse({ change: ({ manifest }) => { manifest.sources[0].month = '2026-09'; } }, /city source/);
  refuse({ change: ({ manifest }) => { manifest.sources[1].total = 8; } }, /state source/);
  refuse({ change: ({ manifest }) => { manifest.geographyRules = 'fleet-v2'; } }, /version/);
  refuse({ change: ({ manifest }) => { manifest.sources[0].rejected = 1; } }, /source/);
  refuse({ change: ({ manifest }) => { manifest.sources[2].month = '2024-01'; } }, /models source/);
  refuse({ change: ({ manifest }) => { manifest.sources.splice(2, 2); } }, /models source/);
  refuse({ change: ({ manifest }) => { manifest.sources[3].total = 11; } }, /models-control source/);
  refuse({ change: ({ metadata }) => { metadata.reviewed = '2026-12-31'; } }, /metadata/);
  refuse({ change: ({ places }) => { delete places[1300003]; } }, /metadata/);
  refuse({ change: ({ places }) => { places.BR.total = 8; } }, /metadata/);
});

test('refuses one changed byte', (t) => {
  const directory = edition(t);
  const file = path.join(directory, fs.readdirSync(directory).find((name) => name.endsWith('.gz')));
  const bytes = fs.readFileSync(file);
  bytes[bytes.length >> 1] ^= 1;
  fs.writeFileSync(file, bytes);
  assert.throws(() => openEdition(directory), /digest mismatch/);
});

test('reads the embedded edition without changing it', () => {
  const before = fs.readdirSync(EDITION).map((name) => [name, sha(fs.readFileSync(path.join(EDITION, name)))]);
  const { compare, reference } = openEdition();
  const wanted = [{ name: 'Sorriso', uf: 'MT' }, { name: 'Sinop', uf: 'MT' }, { name: 'Lucas do Rio Verde', uf: 'MT' }];
  const reply = compare(wanted);
  // Published on the public Mercado pages of this edition.
  assert.deepEqual(reply.rows.map((row) => [row.id, row.total, row.annual.delta]), [['5107925', 113481, 5590], ['5107909', 191985, 10711], ['5105259', 78078, 3706]]);
  const { subject, html } = createReport(reply, { brand: loadBrand(), edition: reference });
  assert.deepEqual([subject.month, subject.baseMonth], ['2026-10', '2025-10']);
  assert.ok(html.includes(reference.sha256));
  assert.deepEqual(fs.readdirSync(EDITION).map((name) => [name, sha(fs.readFileSync(path.join(EDITION, name)))]), before);
});
