import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';

const read = (file) => fs.readFileSync(new URL('../content/' + file, import.meta.url), 'utf8');
const pages = {
  'pt-BR': 'paginas/ia.md',
  en: 'translations/en/paginas/ai.md',
  es: 'translations/es/paginas/ia.md',
};

test('AI guide translations preserve setup links, numbers, permission names and the separate fleet estimate', () => {
  const fields = (source) => {
    const body = source.split('\n---\n')[1];
    return {
      links: [...body.matchAll(/\]\((https:\/\/[^)]+)\)/g)].map(([, url]) => url).sort(),
      numbers: body.match(/\d+/g),
      identifiers: [...body.matchAll(/`([^`]+)`/g)].map(([, code]) => code).sort(),
    };
  };
  const pt = read(pages['pt-BR']);
  for (const [code, file] of Object.entries(pages)) {
    const source = read(file);
    for (const term of ['Plugins', 'Connect', 'Reconnect', 'Gerenciar conta', 'Google', 'prepare_fleet_budget', 'DIESEL_S10']) {
      assert.ok(source.includes(term), code + ' ' + term);
    }
    assert.deepEqual(fields(source), fields(pt), code);
    if (code !== 'pt-BR') {
      assert.match(source, /translationStatus: reviewed\nreviewedBy: AI review \(Codex\)\nreviewedAt: \d{4}-\d{2}-\d{2}/);
      assert.ok(source.includes('sourceRevision: ' + pt.match(/dateModified: (\S+)/)[1]));
    }
  }
});

test('price-only access keeps the budget optional, with an estimate in chat and no CSV', () => {
  for (const [code, phrases] of Object.entries({
    'pt-BR': ['“sim”', 'sem salvar', 'estimativa'],
    en: ['“yes”', 'without saving', 'estimate'],
    es: ['«sí»', 'sin guardar', 'estimación'],
  })) {
    const note = read(pages[code]).split('\n## ').find(section => section.includes('**Reconnect**'));
    for (const phrase of ['**Connect**', '**Refresh tools**', 'Permitir também que o chat prepare orçamentos para minha revisão', 'budget.prepare', 'CSV', ...phrases]) {
      assert.ok(note?.includes(phrase), code + ' ' + phrase);
    }
  }
});

test('the chat notice describes the three additional inputs without changing the app privacy article', () => {
  for (const [code, fields] of Object.entries({
    'pt-BR': ['distância', 'viagens', 'km/L'], en: ['distance', 'trips', 'km/L'], es: ['distancia', 'viajes', 'km/L'],
  })) {
    const { budget } = JSON.parse(read('i18n/' + code + '.json')).chatPrivacy;
    for (const field of fields) assert.ok(budget.includes(field), code + ' ' + field);
  }
});

test('screen callouts stay inside the real capture and every locale describes the visible action', async () => {
  const { validateCapture } = await import('../scripts/content/ai-guide.mjs');
  const copy = { title: 'Connect', instruction: 'Select Connect.', alt: 'Connect' };
  const shot = {
    file: '01.webp', width: 1200, height: 680, sha256: 'f'.repeat(64),
    boxes: [[15.5, 12, 24, 7]], 'pt-BR': copy, en: copy, es: copy,
  };
  assert.doesNotThrow(() => validateCapture(shot));
  for (const boxes of [[], [[-1, 0, 1, 1]], [[98, 10, 4, 10]], [[1, 95, 7, 8]], [[0, 0, 1, 0]], [[10, '2', 5, 5]]]) {
    assert.throws(() => validateCapture({ ...shot, boxes }), /box/);
  }
  for (const change of [{ file: '../01.webp' }, { sha256: '' }, { width: 0 }, { es: { ...copy, alt: '' } }]) {
    assert.throws(() => validateCapture({ ...shot, ...change }), /capture/);
  }
});

test('only reviewed provider and shared captures ship, with the same destinations and numbers in every language', () => {
  const guides = JSON.parse(read('tutorials/ai-clients.json'));
  const files = new Set();
  const facts = ({ instruction }) => instruction.match(/https:\/\/[\w./]*[\w/]|\d+/g);
  for (const [name, steps] of Object.entries(guides)) {
    for (const step of steps) {
      files.add((step.shared ? 'abastevo' : name) + '/' + step.file);
      for (const code of ['en', 'es']) assert.deepEqual(facts(step[code]), facts(step['pt-BR']), name + ' ' + code);
    }
  }
  const approved = fs.globSync('**/*.*', { cwd: new URL('../static/assets/ia/', import.meta.url) });
  assert.deepEqual(approved.sort(), [...files].sort());
});
