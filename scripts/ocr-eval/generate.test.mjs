import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';
import { catalog, compareSplits, copiesPerFamily, families, verifySamples } from './generate.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const directory = process.env.OCR_EVAL_CORPUS ?? join(here, 'corpus');

function parseVisibleAmount(display) {
    if (display === '—') return null;
    const numeric = display.replace(/^R\$ /u, '').replace(/(?: L|%)$/u, '').replace(',', '.');
    assert.match(numeric, /^\d+\.\d{2,3}$/u);
    return Math.round(Number(numeric) * 1000);
}

test('catalog is deterministic and holds whole families and namespaces apart', () => {
    const boards = catalog();
    assert.deepEqual(boards, catalog());
    assert.equal(boards.length, 1296);
    const splitFamilies = new Map(families.map(({ id, heldOut }) => [id, heldOut ? 'held-out' : 'development']));
    const seeds = new Set();
    for (const board of boards) {
        const seedNamespace = board.split === 'development' ? 'board-eval-v2-dev/v1' : 'board-eval-v2-holdout/v1';
        assert.equal(board.split, splitFamilies.get(board.family));
        assert.equal(board.seed, createHash('sha256').update(`${seedNamespace}/${board.id}`).digest('hex'));
        assert.ok(!seeds.has(board.seed));
        seeds.add(board.seed);
    }
    for (const family of families) {
        const cases = boards.filter((board) => board.family === family.id);
        assert.equal(cases.length, copiesPerFamily);
        assert.equal(cases.filter((board) => board.class === 'offers').length, 96);
        assert.deepEqual(new Set(cases.filter((board) => board.class === 'hard-negative').map((board) => board.scenario)), new Set([
            'service-menu', 'historical-quote', 'tax-breakdown', 'quality-report', 'volume-reading', 'unavailable-products',
        ]));
        assert.equal(new Set(cases.filter((board) => board.condition).map((board) => board.condition)).size, 8);
        assert.deepEqual(new Set(cases.filter((board) => board.class === 'offers').map((board) => board.rows.filter((row) => row.disposition === 'offer').length)), new Set([2, 3, 4, 5]));
        assert.ok(cases.some((board) => board.legibility === 'clear'));
        assert.ok(cases.some((board) => board.legibility === 'stress'));
    }
});

test('visible prices, withdrawn prices and warnings map to the independent annotations', () => {
    for (const board of catalog()) {
        const offers = board.rows.filter(({ disposition }) => disposition === 'offer');
        const manual = board.rows.filter(({ disposition }) => disposition === 'manual');
        assert.equal(Boolean(board.condition), board.scenario === 'payment');
        assert.equal(manual.length > 0, board.scenario === 'manual-grade');
        assert.equal(offers.length > 0, board.class === 'offers');
        assert.equal(new Set(offers.map(({ fuel }) => fuel)).size, offers.length);
        for (const row of board.rows) {
            assert.equal(parseVisibleAmount(row.display), row.amount);
            assert.equal(Boolean(row.fuel), row.disposition === 'offer');
        }
        for (const row of offers) assert.ok(row.amount >= 2000 && row.amount < 10_000);
        for (const row of manual) assert.match(row.label, /^diesel s-50$/iu);
    }
});

test('perceptual screening checks both image fingerprints across the split boundary', () => {
    const samples = [
        { id: 'a', split: 'development', phash: '482a0b00e23d6a15', dhash: 'abcd0000dcba1234' },
        { id: 'b', split: 'held-out', phash: '482a0b00e23d6a12', dhash: 'abcd0000dcba1233' },
        { id: 'c', split: 'held-out', phash: '482a0b00e23d6a12', dhash: 'ffffffffffffffff' },
        { id: 'd', split: 'development', phash: '482a0b00e23d6a15', dhash: 'abcd0000dcba1234' },
    ];
    const result = compareSplits(samples);
    assert.equal(result.compared_pairs, 4);
    assert.equal(result.minimum_phash_distance, 3);
    assert.equal(result.candidate_pairs, 4);
    assert.equal(result.near_duplicates, 2);
    assert.ok(result.close_pairs.every(({ held_out }) => held_out === 'b' || held_out === 'c'));
});

// Parse just the header to verify dimensions and the absence of source EXIF.
// The renderer has no way to import image metadata from an external source.
function jpegDimensions(bytes) {
    assert.equal(bytes.readUInt16BE(0), 0xffd8);
    let dimensions;
    let offset = 2;
    while (offset < bytes.length) {
        assert.equal(bytes[offset], 0xff);
        const marker = bytes[offset + 1];
        if (marker === 0xda) break;
        assert.notEqual(marker, 0xe1);
        if (marker === 0xc0 || marker === 0xc2) {
            dimensions = [bytes.readUInt16BE(offset + 7), bytes.readUInt16BE(offset + 5)];
        }
        offset += 2 + bytes.readUInt16BE(offset + 2);
    }
    assert.ok(dimensions);
    assert.equal(bytes.readUInt16BE(bytes.length - 2), 0xffd9);
    return dimensions;
}

test('published bytes, geometry and labels agree with the frozen corpus manifest', () => {
    const { samples, summary, schema_version, preview } = JSON.parse(readFileSync(join(directory, 'manifest.json'), 'utf8'));
    assert.equal(schema_version, 1);
    verifySamples(samples, { preview });
    const source = catalog({ preview });
    assert.equal(summary.images, samples.length);
    assert.equal(summary.image_bytes, samples.reduce((sum, sample) => sum + sample.image.bytes, 0));
    assert.equal(summary.readability.clipped_text_items, 0);
    assert.deepEqual(summary.perceptual_duplicates, compareSplits(samples));
    assert.deepEqual(readdirSync(join(directory, 'images')).sort(), samples.map(({ file }) => file).sort());
    assert.equal(samples.filter(({ split }) => split === 'held-out').length, summary.held_out);
    assert.equal(samples.filter(({ split }) => split === 'development').length, summary.development);
    for (const [index, sample] of samples.entries()) {
        const board = source[index];
        const bytes = readFileSync(join(directory, 'images', sample.file));
        assert.equal(sample.seed, board.seed);
        assert.equal(sample.payment_hint, board.condition || null);
        assert.equal(bytes.length, sample.image.bytes);
        assert.equal(createHash('sha256').update(bytes).digest('hex'), sample.sha256);
        assert.deepEqual(jpegDimensions(bytes), [board.width, board.height]);
        assert.deepEqual(sample.expected_rows, board.rows.filter(({ disposition }) => disposition === 'offer').map(({ fuel, amount }) => ({ fuel, milli_brl: amount })));
        assert.deepEqual(sample.manual_prices, board.rows.filter(({ disposition }) => disposition === 'manual').map(({ amount }) => amount));
        for (const [rowIndex, truth] of sample.visual_rows.entries()) {
            assert.equal(truth.label, board.rows[rowIndex].label);
            assert.equal(parseVisibleAmount(truth.display), board.rows[rowIndex].amount);
        }
    }
    assert.match(readFileSync(join(directory, 'LICENSE.txt'), 'utf8'), /LicenseRef-Abastevo-Visible-Attribution-1\.0/u);
});
