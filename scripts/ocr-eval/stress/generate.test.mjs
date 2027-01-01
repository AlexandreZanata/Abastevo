import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';
import { boardAt, families, rendererInput } from './generate.mjs';

const output = process.env.OCR_STRESS_DIR ?? fileURLToPath(new URL('../corpus/stress/', import.meta.url));
const digest = (value) => createHash('sha256').update(value).digest('hex');
const boards = families.flatMap((family) =>
    Array.from({ length: 40 }, (_, index) => boardAt(family, index)));

test('stress catalog is deterministic, unique and split by whole layout families', () => {
    assert.equal(boards.length, 160);
    assert.equal(new Set(boards.map((board) => board.id)).size, 160);
    assert.equal(new Set(boards.map((board) => board.seed)).size, 160);
    assert.ok(boards.every((board) =>
        board.seed === digest(`abastevo-ocr-stress-2027/${board.split}/${board.id}`)));
    assert.equal(boards.filter((board) => board.split === 'development').length, 80);
    assert.equal(boards.filter((board) => board.split === 'held-out').length, 80);
    for (const family of families) {
        const members = boards.filter((board) => board.family === family.id);
        assert.equal(members.length, 40);
        assert.equal(members.filter((board) =>
            board.rows.every((row) => row.disposition === 'non-offer')).length, 8);
    }
});

test('visible prices encode the exact milli-BRL value in the answer key', () => {
    let hasZeroHundredth = false;
    for (const board of boards) {
        for (const row of board.rows.filter((item) => item.disposition === 'offer')) {
            const [whole, fraction] = row.display.split(/[.,]/u);
            const visibleMilliBRL = Number(whole) * 1000 + Number(fraction.padEnd(3, '0'));
            assert.equal(row.amount, visibleMilliBRL, `${board.id}: ${row.display}`);
            if (fraction.length === 2 && fraction.endsWith('0')) hasZeroHundredth = true;
        }
    }
    assert.ok(hasZeroHundredth, 'fixture should exercise prices with a trailing zero');
});

test('renderer receives subtitle and payment condition in the declared field slots', () => {
    const board = boards.find((item) => item.scenario === 'payment-condition' && item.subtitle);
    assert.ok(board);
    const fields = rendererInput(board).split('\t');
    assert.equal(fields[13], board.title);
    assert.equal(fields[14], board.subtitle);
    assert.equal(fields[15], board.condition);
    assert.equal(fields[16], board.footer);
    assert.equal(fields[17], board.legibility);
    assert.equal(Number(fields[18]), board.rows.length);
});

test('rendered manifest has scorer-compatible annotations and exact file membership', () => {
    const corpus = JSON.parse(readFileSync(join(output, 'manifest.json'), 'utf8'));
    assert.equal(corpus.schema_version, 1);
    assert.equal(corpus.summary.images, 160);
    assert.equal(corpus.summary.development, 80);
    assert.equal(corpus.summary.held_out, 80);
    assert.equal(corpus.summary.negative, 32);
    assert.deepEqual(
        readdirSync(join(output, 'images')).sort(),
        corpus.samples.map((sample) => sample.file).sort(),
    );
    const maps = new Set();
    for (const [index, sample] of corpus.samples.entries()) {
        const board = boards[index];
        assert.equal(sample.file, board.file);
        assert.equal(sample.family, board.family);
        assert.equal(sample.split, board.split);
        assert.deepEqual(sample.expected_rows, board.rows.filter(row => row.fuel)
            .map(row => ({ fuel: row.fuel, milli_brl: row.amount })));
        assert.equal(sample.payment_hint, board.condition || null);
        assert.deepEqual(sample.visual_rows.map(row => row.display), board.rows.map(row =>
            board.currency && /^[0-9.,]+$/u.test(row.display) ? 'R$ ' + row.display : row.display));
        if (sample.expected_rows.length) {
            const key = sample.expected_rows.map(row => row.fuel + '/' + row.milli_brl).sort().join('|');
            assert.ok(!maps.has(key), sample.id);
            maps.add(key);
        }
        assert.match(sample.sha256, /^[a-f0-9]{64}$/u);
        assert.equal(
            sample.sha256,
            digest(readFileSync(join(output, 'images', sample.file))),
        );
        assert.ok(Array.isArray(sample.expected_rows));
        assert.equal(sample.conditional_required, Boolean(sample.payment_hint));
        assert.ok(sample.visual_rows.length >= 2 && sample.visual_rows.length <= 5);
        if (sample.class === 'hard-negative') assert.equal(sample.expected_rows.length, 0);
    }
});
