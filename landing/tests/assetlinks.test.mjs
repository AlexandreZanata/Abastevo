// B-BR-SHARE-03 / B-BR-SHARE-04: App Links statements for the Android apps.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { validateAssetLinks } from '../scripts/assetlinks.mjs';
import { buildSite } from '../scripts/build.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const committed = fs.readFileSync(path.join(root, 'static', '.well-known', 'assetlinks.json'), 'utf8');
const STAGING_PRINT = '40:65:97:BA:94:A5:BB:53:B1:39:C1:F5:04:9E:CD:51:F0:D9:3B:6B:63:8A:16:F1:59:0C:6E:8A:F5:CA:BD:1B';
// com.abastevo app signing lineage from Play Console > App integrity: current
// classic key, its post-quantum companion and the key used before the upgrade
// (older Android versions still see the latter).
const PLAY_PRINTS = [
  '1E:68:4F:39:CA:BD:8D:4B:C4:23:85:F4:6D:6B:FE:55:ED:22:EF:68:7A:B2:8F:F1:52:D5:01:4A:AF:E1:82:61',
  '88:C6:2E:79:27:A2:F9:0E:30:A2:BF:EA:5D:B2:1B:97:65:9E:D6:03:DF:57:FE:E8:2B:0D:DA:BF:80:6F:4C:CE',
  '24:87:69:EA:0B:C7:03:C5:0B:4C:A8:6B:E4:EA:6D:12:54:82:F2:13:ED:9F:F1:8F:9F:67:9C:A4:80:18:59:E8',
];

const statement = (overrides = {}) => ({
  relation: ['delegate_permission/common.handle_all_urls'],
  target: { namespace: 'android_app', package_name: 'com.anpfuel.app', sha256_cert_fingerprints: [STAGING_PRINT], ...overrides },
});

test('committed assetlinks.json is valid and names the staging release certificate', () => {
  const statements = validateAssetLinks(committed);
  const staging = statements.find((s) => s.target.package_name === 'com.anpfuel.app');
  assert.deepEqual(staging.target.sha256_cert_fingerprints, [STAGING_PRINT]);
});

test('committed assetlinks.json grants the Play app every Play signing certificate', () => {
  const statements = validateAssetLinks(committed);
  const play = statements.filter((s) => s.target.package_name === 'com.abastevo');
  assert.equal(play.length, 1);
  assert.deepEqual(play[0].target.sha256_cert_fingerprints, PLAY_PRINTS);
  assert.equal(statements.length, 2, 'only the Play and staging apps');
});

test('assetlinks validation rejects malformed statements', () => {
  const cases = [
    ['not json', /valid JSON/],
    ['[]', /non-empty array/],
    [JSON.stringify([{ ...statement(), relation: ['delegate_permission/common.get_login_creds'] }]), /handle_all_urls/],
    [JSON.stringify([statement({ package_name: 'com.example.other' })]), /known android_app/],
    [JSON.stringify([statement({ namespace: 'web' })]), /known android_app/],
    [JSON.stringify([statement({ sha256_cert_fingerprints: [STAGING_PRINT.toLowerCase()] })]), /SHA-256/],
    [JSON.stringify([statement({ sha256_cert_fingerprints: [STAGING_PRINT.replaceAll(':', '')] })]), /SHA-256/],
    [JSON.stringify([statement({ sha256_cert_fingerprints: [] })]), /SHA-256/],
  ];
  for (const [text, message] of cases) assert.throws(() => validateAssetLinks(text), message, text);
});

test('the build publishes assetlinks.json unchanged at the site root', () => {
  const tmpOut = path.join(root, '.test-assetlinks-' + Math.random().toString(36).slice(2, 8));
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    assert.equal(fs.readFileSync(path.join(tmpOut, '.well-known', 'assetlinks.json'), 'utf8'), committed);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});
