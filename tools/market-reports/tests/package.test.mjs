import assert from 'node:assert/strict';
import { spawn, spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { once } from 'node:events';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { setTimeout as wait } from 'node:timers/promises';
import { EDITION } from '../dev/edition.mjs';
import { filesIn, MANIFEST, publish, write, writeManifest } from '../dev/package.mjs';

const DEMO = path.resolve(import.meta.dirname, '../demo.mjs');
const ROOT = path.resolve(import.meta.dirname, '../../..');

function folder(t) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'market-report-'));
  t.after(() => { fs.chmodSync(directory, 0o700); fs.rmSync(directory, { recursive: true }); });
  return directory;
}
const complete = async (stage) => { write(stage, 'a/b.csv', 'x'); writeManifest(stage, { nome: 'teste' }); };

test('publishes a private package with a verified manifest', async (t) => {
  const target = path.join(folder(t), 'novo/pacote');
  await publish(target, complete);
  assert.deepEqual(filesIn(target), ['a/b.csv', MANIFEST]);
  const { arquivos, nome } = JSON.parse(fs.readFileSync(path.join(target, MANIFEST), 'utf8'));
  assert.deepEqual([nome, arquivos], ['teste', [{ caminho: 'a/b.csv', tipo: 'text/csv', bytes: 1, sha256: createHash('sha256').update('x').digest('hex') }]]);
  assert.equal(fs.statSync(target).mode & 0o077, 0);
  assert.equal(fs.statSync(path.join(target, 'a/b.csv')).mode & 0o077, 0);
  assert.deepEqual(fs.readdirSync(path.dirname(target)), ['pacote']);
});

test('leaves nothing behind when a step fails', async (t) => {
  const directory = folder(t);
  const target = path.join(directory, 'pacote');
  await assert.rejects(publish(target, async (stage) => { await complete(stage); throw new Error('disk full'); }), /disk full/);
  await assert.rejects(publish(target, async (stage) => { write(stage, 'a.csv', 'x'); }), /no manifest/);
  await assert.rejects(publish(target, async (stage) => { write(stage, 'a.csv', ''); writeManifest(stage, {}); }), /Empty output/);
  await assert.rejects(publish(target, async (stage) => { write(stage, 'a.txt', 'x'); writeManifest(stage, {}); }), /Unsupported output type/);
  await assert.rejects(publish(target, async (stage) => { write(stage, 'a.csv', 'x'); write(stage, 'a.csv', 'y'); }), /EEXIST/);
  assert.deepEqual(fs.readdirSync(directory), []);
  fs.chmodSync(directory, 0o500);
  await assert.rejects(publish(target, complete), /EACCES/);
});

test('never overwrites, even when the target appears during the build', async (t) => {
  const directory = folder(t);
  const target = path.join(directory, 'pacote');
  fs.writeFileSync(target, 'mine');
  await assert.rejects(publish(target, complete), /already exists/);
  assert.equal(fs.readFileSync(target, 'utf8'), 'mine');
  fs.rmSync(target);
  fs.symlinkSync(path.join(directory, 'ausente'), target);
  await assert.rejects(publish(target, complete), /already exists/);
  fs.rmSync(target);
  await assert.rejects(publish(target, async (stage) => { await complete(stage); write(target, 'outro.txt', 'mine'); }), /already exists/);
  assert.deepEqual([fs.readdirSync(directory), fs.readdirSync(target)], [['pacote'], ['outro.txt']]);
});

test('keeps reports out of the edition and of tracked directories', async (t) => {
  const link = path.join(folder(t), 'atalho');
  fs.symlinkSync(EDITION, link);
  for (const place of [EDITION, path.join(EDITION, 'x'), path.join(link, 'x'), path.join(ROOT, 'tools/market-reports/x'), path.join(ROOT, 'x'), path.join(ROOT, 'build/../docs/x'), path.join(ROOT, 'build')]) {
    await assert.rejects(publish(place, complete), /already exists|input edition|ignored build/, place);
  }
  assert.ok(!fs.existsSync(path.join(EDITION, 'x')));
});

test('recognizes any checkout and any edition it was given', async (t) => {
  const other = folder(t);
  fs.writeFileSync(path.join(other, '.git'), 'gitdir: elsewhere');
  for (const place of ['docs/x', 'build', 'x']) await assert.rejects(publish(path.join(other, place), complete), /ignored build/, place);
  assert.deepEqual(fs.readdirSync(other), ['.git']);
  await publish(path.join(other, 'build/x'), complete);
  const plain = folder(t);
  fs.mkdirSync(path.join(plain, '.git'));
  await publish(path.join(plain, 'x'), complete);
  fs.writeFileSync(path.join(plain, '.git/HEAD'), 'ref: refs/heads/main');
  await assert.rejects(publish(path.join(plain, 'y'), complete), /ignored build/);
  const input = folder(t);
  await assert.rejects(publish(path.join(input, 'x'), complete, [input]), /input edition/);
  assert.deepEqual(fs.readdirSync(input), []);
  const edition = folder(t);
  for (const name of filesIn(EDITION)) fs.copyFileSync(path.join(EDITION, name), path.join(edition, name));
  const before = fs.readdirSync(edition);
  const run = spawnSync(process.execPath, [DEMO, '--edition', edition, '--output', path.join(edition, 'x')], { env: { ...process.env, PYTHON: 'false' }, encoding: 'utf8' });
  assert.match(run.stderr, /input edition/);
  assert.deepEqual(fs.readdirSync(edition), before);
});

test('the command fails cleanly when printing fails', (t) => {
  const directory = folder(t);
  const run = spawnSync(process.execPath, [DEMO, '--output', path.join(directory, 'pacote')], { env: { ...process.env, PYTHON: 'false' }, encoding: 'utf8' });
  assert.equal(run.status, 1);
  assert.match(run.stderr, /PDF printing failed/);
  assert.deepEqual(fs.readdirSync(directory), []);
  assert.equal(spawnSync(process.execPath, [DEMO]).status, 1);
});

test('the command also runs through a link to the repository', (t) => {
  const link = path.join(folder(t), 'atalho');
  fs.symlinkSync(ROOT, link);
  const run = spawnSync(process.execPath, [path.join(link, 'tools/market-reports/demo.mjs')], { encoding: 'utf8' });
  assert.deepEqual([run.status, /--output/.test(run.stderr)], [1, true]);
});

for (const signal of ['SIGINT', 'SIGTERM', 'SIGHUP']) {
  test(`${signal} waits for the printer to stop and removes the partial package`, async (t) => {
    const directory = folder(t);
    const printer = path.join(directory, 'printer.sh');
    // Like the real one, it needs a moment to close what it opened.
    fs.writeFileSync(printer, `#!/bin/sh\ntrap 'sleep 0.3; echo closed > "${directory}/closed"; exit 143' TERM\necho ready > "${directory}/ready"\nwhile :; do sleep 0.1; done\n`, { mode: 0o700 });
    const run = spawn(process.execPath, [DEMO, '--output', path.join(directory, 'pacote')], { env: { ...process.env, PYTHON: printer }, stdio: 'ignore' });
    for (let i = 0; i < 600 && !fs.existsSync(path.join(directory, 'ready')); i++) await wait(50);
    assert.ok(fs.readdirSync(directory).some((name) => name.startsWith('.pacote.parcial-')));
    run.kill(signal);
    assert.deepEqual(await once(run, 'exit'), [128 + os.constants.signals[signal], null]);
    assert.deepEqual(fs.readdirSync(directory).sort(), ['closed', 'printer.sh', 'ready']);
  });
}
