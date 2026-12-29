import { createHash } from 'node:crypto';
import { execFileSync, spawn } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { availableParallelism, tmpdir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
export const copiesPerFamily = 108;
export const families = [
    { id: 'roadside-tower', aspect: [0.78, 0.85, 0.93] },
    { id: 'canopy-fascia', aspect: [1.70, 1.88, 2.02] },
    { id: 'forecourt-menu', aspect: [1.27, 1.43, 1.55] },
    { id: 'cash-lane', aspect: [1.22, 1.38, 1.56] },
    { id: 'window-poster', aspect: [0.84, 0.96, 1.16] },
    { id: 'pump-displays', aspect: [0.83, 0.96, 1.13] },
    { id: 'receipt-roll', aspect: [0.73, 0.84, 0.96] },
    { id: 'chalk-menu', aspect: [0.95, 1.14, 1.29] },
    { id: 'mosaic-wall', aspect: [1.12, 1.28, 1.49], heldOut: true },
    { id: 'roadside-blade', aspect: [0.76, 0.82, 0.91], heldOut: true },
    { id: 'digital-marquee', aspect: [1.54, 1.71, 1.88], heldOut: true },
    { id: 'totem-dual-zone', aspect: [0.98, 1.18, 1.32], heldOut: true },
];

const seedNamespace = { development: 'board-eval-v2-dev/v1', 'held-out': 'board-eval-v2-holdout/v1' };
const captions = [
    { fuel: 'GASOLINE_REGULAR', names: ['GASOLINA COMUM', 'GASOLINA', 'GASOLINA REGULAR'], low: 529, high: 759 },
    { fuel: 'GASOLINE_PREMIUM', names: ['GASOLINA ADITIVADA', 'GASOLINA ADITIVADA', 'GASOLINA ADITIVADA'], low: 553, high: 819 },
    { fuel: 'GASOLINE_PREMIUM_GRADE', names: ['GASOLINA PREMIUM'], low: 630, high: 919 },
    { fuel: 'ETHANOL', names: ['ETANOL', 'ETANOL COMUM', 'ÁLCOOL'], low: 293, high: 539 },
    { fuel: 'DIESEL_S10', names: ['DIESEL S10', 'DIESEL S-10', 'DIESEL S 10'], low: 514, high: 779 },
    { fuel: 'DIESEL_S500', names: ['DIESEL S500', 'DIESEL COMUM', 'DIESEL S-500', 'DIESEL'], low: 499, high: 759 },
    { fuel: 'CNG', names: ['GNV', 'GÁS NATURAL', 'GNV'], low: 329, high: 619 },
];

const fonts = [
    'Fira Sans', 'Fira Sans Condensed', 'Fira Sans Compressed', 'Lato', 'Open Sans',
    'DejaVu Sans', 'DejaVu Sans Mono', 'Liberation Serif', 'Liberation Mono',
];
const payment = [
    'PAGAMENTO VIA PIX', 'SOMENTE EM DINHEIRO', 'PREÇO NO CARTÃO', 'CARTÃO DE DÉBITO',
    'PAGAMENTO NO CRÉDITO', 'VALORES À VISTA', 'EXCLUSIVO NO APLICATIVO', 'PREÇO PARA ASSOCIADOS',
];
const headings = [
    'PREÇOS NA BOMBA', 'PREÇOS', 'TABELA DE PREÇOS', 'ABASTECIMENTO',
    'PREÇOS DE COMBUSTÍVEIS', 'COMBUSTÍVEIS', 'PREÇOS DO DIA',
];
const negativeRecipes = [
    { id: 'service-menu', title: 'TABELA DE SERVIÇOS', rows: ['LAVAGEM', 'ADITIVO DE RADIADOR', 'CALIBRAGEM', 'CERA RÁPIDA'], unit: '', footer: 'SERVIÇOS DA LOJA' },
    { id: 'historical-quote', title: 'COTAÇÃO ENCERRADA', rows: ['GASOLINA COMUM', 'ETANOL', 'DIESEL S10'], unit: '', footer: 'PREÇOS ANTERIORES SEM VIGÊNCIA' },
    { id: 'tax-breakdown', title: 'COMPOSIÇÃO TRIBUTÁRIA', rows: ['ICMS GASOLINA', 'ICMS ETANOL', 'ICMS DIESEL'], unit: '', footer: 'VALORES ESTIMADOS DE TRIBUTOS' },
    { id: 'quality-report', title: 'CONTROLE DE QUALIDADE', rows: ['TEOR DE ETANOL', 'ÍNDICE DE UMIDADE', 'LIMITE DE TOLERÂNCIA'], unit: '%', footer: 'RESULTADOS EM PORCENTAGEM' },
    { id: 'volume-reading', title: 'VOLUME MEDIDO', rows: ['GASOLINA', 'ETANOL', 'DIESEL S500'], unit: ' L', footer: 'VOLUME EM LITROS' },
    { id: 'unavailable-products', title: 'PRODUTOS INDISPONÍVEIS', rows: ['DIESEL S10', 'GASOLINA ADITIVADA', 'GNV'], unit: '—', footer: 'MEDIÇÃO DE VOLUME: 6,35 L' },
];

function digest(value) {
    return createHash('sha256').update(value).digest('hex');
}

function makeRandom(seed) {
    let state = Number.parseInt(seed.slice(0, 8), 16);
    return (limit) => {
        state = (state + 0x6d2b79f5) >>> 0;
        let x = Math.imul(state ^ (state >>> 15), state | 1);
        x ^= x + Math.imul(x ^ (x >>> 7), x | 61);
        return ((x ^ (x >>> 14)) >>> 0) % limit;
    };
}

function choose(random, options) {
    return options[random(options.length)];
}

function shuffle(random, entries) {
    const copy = [...entries];
    for (let index = copy.length - 1; index > 0; index--) {
        const other = random(index + 1);
        [copy[index], copy[other]] = [copy[other], copy[index]];
    }
    return copy;
}

function textCase(text, style) {
    if (style === 0) return text;
    const upperWords = /\b(?:S-?\d+|GNV|ICMS|PIX)\b/u;
    const words = text.split(' ');
    return words.map((word, index) => {
        if (upperWords.test(word) || /^\d/u.test(word)) return word;
        const lower = word.toLocaleLowerCase('pt-BR');
        return index === 0 || style === 2 ? word[0] + lower.slice(1) : lower;
    }).join(' ');
}

function displayAmount(amount, digits, separator) {
    const [whole, fraction] = (amount / 1000).toFixed(digits).split('.');
    return `${whole}${separator}${fraction}`;
}

function amountBetween(random, low, high, digits) {
    const cents = random(high - low + 1) + low;
    return cents * 10 + (digits === 2 ? 0 : random(10));
}

function offerRows(random, count, digits, separator, style) {
    const rows = [];
    const usedAmounts = new Set();
    // Weight everyday grades without making row order, palette or typeface a fuel hint.
    const ordinary = shuffle(random, captions.filter(({ fuel }) => fuel !== 'CNG' && fuel !== 'GASOLINE_PREMIUM_GRADE'));
    const options = random(4) === 0 ? shuffle(random, captions) : ordinary;
    for (const product of options.slice(0, count)) {
        let amount;
        do {
            amount = amountBetween(random, product.low, product.high, digits);
        } while (usedAmounts.has(amount));
        usedAmounts.add(amount);
        rows.push({ label: textCase(choose(random, product.names), style), display: displayAmount(amount, digits, separator), amount, fuel: product.fuel, disposition: 'offer' });
    }
    return rows;
}

function caseAt(family, variant) {
    const split = family.heldOut ? 'held-out' : 'development';
    const id = `brb2-${family.id}-${String(variant + 1).padStart(3, '0')}`;
    const seed = digest(`${seedNamespace[split]}/${id}`);
    const random = makeRandom(seed);
    const n = (variant + families.indexOf(family) * 3) % 12;
    const legibility = n < 8 ? 'clear' : n < 10 ? 'oblique' : 'stress';
    const distortion = { clear: [1.65, 0.012], oblique: [6.0, 0.043], stress: [10.5, 0.077] }[legibility];
    const angle = (random(2) ? -1 : 1) * distortion[0] * (0.45 + random(56) / 100);
    const shear = (random(2) ? -1 : 1) * distortion[1] * (0.4 + random(61) / 100);
    const width = 960 + random(6) * 60;
    const height = Math.round(width / choose(random, family.aspect));
    const separator = random(7) === 0 ? '.' : ',';
    const digits = random(3) === 0 ? 3 : 2;
    const style = random(5) < 3 ? 0 : 1 + random(2);
    const labelFont = family.id === 'receipt-roll' ? choose(random, [fonts[6], fonts[8]]) : choose(random, fonts);
    const priceFont = choose(random, fonts.filter((_, index) => index !== 5));
    const priceMode = family.id === 'pump-displays' || family.id === 'digital-marquee'
        ? choose(random, ['segments', 'segments', 'dots'])
        : digits === 3 && random(4) === 0 ? 'raised' : 'type';
    const board = {
        id, seed, variant, split, family: family.id, legibility, width, height, separator, digits, style,
        angle: Number(angle.toFixed(3)), shear: Number(shear.toFixed(4)),
        palette: random(10), labelFont, priceFont, fontStyle: random(4), priceMode,
        quality: (legibility === 'stress' ? 47 : 55) + random(8), file: `${id}.jpg`,
        currency: priceMode === 'type' && random(3) === 0,
        title: choose(random, headings), subtitle: '', condition: '', footer: '', rows: [],
    };
    if (variant >= 96) {
        const recipe = negativeRecipes[(variant + families.indexOf(family)) % negativeRecipes.length];
        board.class = 'hard-negative';
        board.scenario = recipe.id;
        board.title = recipe.title;
        board.footer = recipe.unit === '—'
            ? `MEDIÇÃO DE VOLUME: ${displayAmount(amountBetween(random, 230, 895, digits), digits, separator)} L`
            : recipe.footer;
        const labels = shuffle(random, recipe.rows);
        for (const label of labels) {
            const amount = recipe.unit === '—' ? null : amountBetween(random, 251, 802, digits);
            const display = amount === null ? '—' : displayAmount(amount, digits, separator) + recipe.unit;
            board.rows.push({ label: textCase(label, style), display, amount, disposition: 'non-offer' });
        }
        if (recipe.unit !== '') board.currency = false;
        return board;
    }
    board.class = 'offers';
    board.scenario = ['standard', 'payment', 'nearby-decimal', 'manual-grade', 'standard', 'payment', 'standard', 'standard'][variant % 8];
    const count = 2 + (Math.floor(variant / 8) + variant + families.indexOf(family)) % (board.scenario === 'manual-grade' ? 3 : 4);
    board.rows = offerRows(random, count, digits, separator, style);
    if (board.scenario === 'manual-grade') {
        let amount;
        do {
            amount = amountBetween(random, 501, 789, digits);
        } while (board.rows.some((row) => row.amount === amount));
        const manual = { label: textCase('DIESEL S-50', style), display: displayAmount(amount, digits, separator), amount, disposition: 'manual' };
        board.rows.splice(random(board.rows.length + 1), 0, manual);
    }
    if (board.scenario === 'payment') {
        board.condition = payment[(Math.floor(variant / 8) * 2 + Number(variant % 8 === 5) + families.indexOf(family)) % payment.length];
    }
    if (board.scenario === 'nearby-decimal') {
        const decoy = displayAmount(amountBetween(random, 237, 928, digits), digits, separator);
        board.footer = `${choose(random, ['TOTAL SIMULADO', 'LIMITE EM LITROS', 'PONTOS EXTRAS'])}: ${decoy}`;
    }
    if (variant % 11 === 7) board.subtitle = 'FUEL PRICES';
    if (!board.subtitle && board.rows.every((row) => row.fuel !== 'CNG') && variant % 6 === 4) board.subtitle = 'R$ POR LITRO';
    if (!board.footer && board.rows.some((row) => row.fuel === 'CNG') && variant % 3 === 1) board.footer = 'GNV EM R$/m³ • DEMAIS EM R$/L';
    return board;
}

function fuelMap(rows) {
    return rows.map(({ fuel, amount }) => `${fuel}:${amount}`).sort().join('|');
}

export function catalog({ preview = false } = {}) {
    const legacyMaps = new Set(readFileSync(join(here, '../ocr-boards-v1.tsv'), 'utf8').trimEnd().split('\n')
        .map((line) => fuelMap(line.split('\t').slice(7).map((cell) => {
            const [fuel, , amount] = cell.split(':');
            return { fuel, amount };
        }).filter(({ fuel }) => fuel !== '-'))));
    const offerMaps = new Set(legacyMaps);
    const negatives = new Set();
    const boards = [];
    for (const family of families) {
        for (let variant = 0; variant < copiesPerFamily; variant++) {
            const board = caseAt(family, variant);
            if (board.class === 'offers') {
                const key = fuelMap(board.rows.filter(({ disposition }) => disposition === 'offer'));
                if (offerMaps.has(key)) throw new Error(`Duplicate offer map: ${board.id}`);
                offerMaps.add(key);
            } else {
                const key = `${board.scenario}|${board.rows.map(({ label, display }) => `${label.toLocaleUpperCase('pt-BR')}:${display}`).sort().join('|')}|${board.footer}`;
                if (negatives.has(key)) throw new Error(`Duplicate negative inputs: ${board.id}`);
                negatives.add(key);
            }
            if (!preview || [0, 5, 7, 11, 97, 102].includes(variant)) boards.push(board);
        }
    }
    return boards;
}

function rendererInput(board) {
    return [
        board.file, board.family, board.width, board.height, board.palette, board.labelFont,
        board.priceFont, board.fontStyle, board.angle, board.shear, board.quality, board.priceMode,
        Number(board.currency), board.title, board.subtitle, board.condition, board.footer,
        board.legibility, board.rows.length, ...board.rows.flatMap((row) => [row.label, row.display]),
    ].join('\t');
}

const decodeBounds = (value) => value.split(',').map(Number);

function annotation(board, metrics, images) {
    const [file, rasterHash, minimumLabelInk, minimumPriceInk, minimumHintInk, minimumContrast, phash, dhash, ...boxes] = metrics.split('\t');
    if (file !== board.file || boxes.length !== board.rows.length * 2) throw new Error(`Wrong renderer response for ${board.id}`);
    const expected = board.rows.filter((row) => row.disposition === 'offer');
    const orientation = Math.abs(board.width / board.height - 1) < 0.08 ? 'square' : board.width < board.height ? 'portrait' : 'landscape';
    return {
        id: board.id, file, sha256: digest(readFileSync(join(images, file))), raster_sha256: rasterHash,
        phash, dhash, class: board.class, split: board.split, family: board.family, seed: board.seed,
        scenario: board.scenario, orientation, locale: 'pt-BR',
        tags: [board.class, board.split, board.family, board.scenario, board.legibility, orientation,
            `${board.digits}-decimal-digits`, board.separator === ',' ? 'decimal-comma' : 'decimal-point',
            board.priceMode, ...(board.subtitle === 'FUEL PRICES' ? ['bilingual-header'] : [])],
        expected_rows: expected.map(({ fuel, amount }) => ({ fuel, milli_brl: amount })),
        manual_prices: board.rows.filter((row) => row.disposition === 'manual').map(({ amount }) => amount),
        conditional_required: board.condition !== '', payment_hint: board.condition || null,
        visible_context: { title: board.title, subtitle: board.subtitle, footer: board.footer },
        visual_rows: board.rows.map(({ label, display, disposition, amount }, index) => ({
            label, display: board.currency && /^[0-9.,]+$/u.test(display) ? `R$ ${display}` : display,
            disposition, milli_brl: amount,
            label_bounds: decodeBounds(boxes[index * 2]), amount_bounds: decodeBounds(boxes[index * 2 + 1]),
        })),
        image: {
            width: board.width, height: board.height, bytes: statSync(join(images, file)).size,
            jpeg_quality: board.quality, angle_degrees: board.angle, x_shear: board.shear,
            label_font: board.labelFont, amount_font: ['segments', 'dots'].includes(board.priceMode) ? null : board.priceFont,
            palette: board.palette, min_label_ink_height_px: Number(minimumLabelInk),
            min_amount_ink_height_px: Number(minimumPriceInk), min_hint_ink_height_px: Number(minimumHintInk) || null,
            min_row_contrast_ratio: Number(minimumContrast),
        },
    };
}

const allUnique = (values) => new Set(values).size === values.length;
const bitCounts = [0, 1, 1, 2, 1, 2, 2, 3, 1, 2, 2, 3, 2, 3, 3, 4];

function hamming(left, right) {
    let difference = 0;
    for (let index = 0; index < left.length; index++) {
        difference += bitCounts[Number.parseInt(left[index], 16) ^ Number.parseInt(right[index], 16)];
    }
    return difference;
}

export function compareSplits(samples) {
    const development = samples.filter(({ split }) => split === 'development');
    const heldOut = samples.filter(({ split }) => split === 'held-out');
    let nearest = 64;
    let candidates = 0;
    let duplicates = 0;
    const closePairs = [];
    for (const left of development) {
        for (const right of heldOut) {
            const perceptual = hamming(left.phash, right.phash);
            nearest = Math.min(nearest, perceptual);
            if (perceptual > 6) continue;
            candidates++;
            const gradient = hamming(left.dhash, right.dhash);
            if (perceptual <= 4 && gradient <= 8) duplicates++;
            closePairs.push({ development: left.id, held_out: right.id, phash_distance: perceptual, dhash_distance: gradient });
        }
    }
    return { compared_pairs: development.length * heldOut.length, minimum_phash_distance: nearest,
        candidate_pairs: candidates, near_duplicates: duplicates, close_pairs: closePairs };
}

export function verifySamples(samples, { preview = false } = {}) {
    if (samples.length !== families.length * (preview ? 6 : copiesPerFamily)) throw new Error('Wrong sample count');
    for (const field of ['id', 'file', 'seed', 'sha256', 'raster_sha256']) {
        if (!allUnique(samples.map((sample) => sample[field]))) throw new Error(`Repeated ${field}`);
    }
    for (const family of families) {
        const members = samples.filter((sample) => sample.family === family.id);
        const split = family.heldOut ? 'held-out' : 'development';
        if (members.length !== (preview ? 6 : copiesPerFamily) || members.some((sample) => sample.split !== split)) {
            throw new Error(`Incorrect family membership: ${family.id}`);
        }
        if (members.filter((sample) => sample.class === 'hard-negative').length !== (preview ? 2 : 12)) {
            throw new Error(`Incorrect negative coverage: ${family.id}`);
        }
    }
    for (const sample of samples) {
        const { id, file, expected_rows, conditional_required, payment_hint, visual_rows, image } = sample;
        const hashes = [sample.sha256, sample.raster_sha256, sample.seed];
        if (file !== `${id}.jpg` || basename(file) !== file || hashes.some((hash) => !/^[a-f0-9]{64}$/u.test(hash))) {
            throw new Error(`Invalid sample identity: ${id}`);
        }
        if (![sample.phash, sample.dhash].every((hash) => /^[a-f0-9]{16}$/u.test(hash))) throw new Error(`Invalid perceptual fingerprints: ${id}`);
        if (sample.class === 'offers' ? expected_rows.length < 2 || expected_rows.length > 5 : expected_rows.length > 0) {
            throw new Error(`Invalid expected rows: ${id}`);
        }
        if (!allUnique(expected_rows.map(({ fuel }) => fuel)) || conditional_required !== Boolean(payment_hint)) {
            throw new Error(`Invalid expected warning or duplicate fuel: ${id}`);
        }
        for (const row of visual_rows) {
            for (const [x, y, width, height] of [row.label_bounds, row.amount_bounds]) {
                if (x < 0 || y < 0 || width <= 0 || height <= 0 || x + width > image.width || y + height > image.height) {
                    throw new Error(`Clipped item: ${id} (${row.label})`);
                }
            }
        }
        if (image.min_label_ink_height_px < 13 || (sample.scenario !== 'unavailable-products' && image.min_amount_ink_height_px < 12) ||
            (conditional_required && image.min_hint_ink_height_px < 13) || image.min_row_contrast_ratio < 3) {
            throw new Error(`Readability floor failed: ${id} (${JSON.stringify(image)})`);
        }
    }
    const bytes = samples.reduce((sum, sample) => sum + sample.image.bytes, 0);
    if (!preview && bytes > samples.length * 65_000) throw new Error(`JPEG byte budget exceeded: ${bytes}`);
    const duplicateCheck = compareSplits(samples);
    if (duplicateCheck.near_duplicates) throw new Error(`Perceptual duplicates across splits: ${JSON.stringify(duplicateCheck.close_pairs)}`);
}

function writeManifest(samples, destination, preview, renderer) {
    const include = (split) => samples.filter((sample) => sample.split === split);
    const header = {
        schema_version: 1, corpus: 'brazilian-fuel-price-boards-v2', purpose: 'synthetic OCR evaluation',
        preview, license: 'LicenseRef-Abastevo-Visible-Attribution-1.0',
        provenance: {
            method: 'Seeded original vector signage rendered locally with Pango/Cairo and libjpeg',
            measured_with: renderer, training_data: false, human_or_station_data: false,
            seed_namespaces: seedNamespace,
        },
        summary: {
            images: samples.length, image_bytes: samples.reduce((sum, sample) => sum + sample.image.bytes, 0),
            development: include('development').length, held_out: include('held-out').length,
            negative: samples.filter((sample) => sample.class === 'hard-negative').length,
            perceptual_duplicates: compareSplits(samples),
            readability: {
                min_label_ink_height_px: Math.min(...samples.map(({ image }) => image.min_label_ink_height_px)),
                min_row_contrast_ratio: Math.min(...samples.map(({ image }) => image.min_row_contrast_ratio)),
                clipped_text_items: 0,
            },
        },
    };
    const prefix = JSON.stringify(header, null, 2).slice(0, -2);
    const rows = samples.map((sample) => `    ${JSON.stringify(sample)}`).join(',\n');
    writeFileSync(join(destination, 'manifest.json'), `${prefix},\n  "samples": [\n${rows}\n  ]\n}\n`);
    writeFileSync(join(destination, 'LICENSE.txt'), readFileSync(join(here, 'corpus-license.txt')));
}

function renderBatch(binary, images, batch) {
    return new Promise((resolve, reject) => {
        const worker = spawn(binary, [images], { stdio: ['pipe', 'pipe', 'inherit'] });
        const chunks = [];
        worker.stdout.setEncoding('utf8');
        worker.stdout.on('data', (chunk) => chunks.push(chunk));
        worker.stdin.on('error', reject);
        worker.once('error', reject);
        worker.once('close', (code, signal) => {
            if (code === 0) resolve(chunks.join('').trimEnd().split('\n'));
            else reject(new Error(`Renderer exited with ${code ?? signal}`));
        });
        worker.stdin.end(`${batch.map(rendererInput).join('\n')}\n`);
    });
}

async function main(args) {
    let destination = join(here, 'corpus');
    let preview = false;
    while (args.length) {
        const option = args.shift();
        if (option === '--preview') preview = true;
        else if (option === '--output' && args[0] && !args[0].startsWith('--')) destination = resolve(args.shift());
        else throw new Error(`Usage: node generate.mjs [--preview] [--output DIR] (invalid option ${option})`);
    }
    const boards = catalog({ preview });
    for (const font of fonts) {
        const installed = execFileSync('fc-match', ['--format=%{family}', font], { encoding: 'utf8' });
        if (!installed.split(',').includes(font)) throw new Error(`Missing required font: ${font}`);
    }
    const packages = ['pangocairo', 'libjpeg'];
    const flags = execFileSync('pkg-config', ['--cflags', '--libs', ...packages], { encoding: 'utf8' }).trim().split(/\s+/u);
    const rendererVersion = Object.fromEntries(packages.map((item) => [item, execFileSync('pkg-config', ['--modversion', item], { encoding: 'utf8' }).trim()]));
    mkdirSync(dirname(destination), { recursive: true });
    const temporary = mkdtempSync(join(dirname(destination), `.${basename(destination)}-`));
    const build = mkdtempSync(join(tmpdir(), 'abastevo-ocr-eval-'));
    try {
        const binary = join(build, 'render-board');
        execFileSync(process.env.CXX ?? 'c++', ['-std=c++20', '-O2', '-Wall', '-Wextra', '-Werror', join(here, 'render-board.cpp'), '-o', binary, ...flags], { stdio: 'inherit' });
        const images = join(temporary, 'images');
        mkdirSync(images);
        const workers = Math.min(availableParallelism(), 6);
        const batchSize = Math.ceil(boards.length / workers);
        const batches = Array.from({ length: workers }, (_, index) => boards.slice(index * batchSize, (index + 1) * batchSize));
        const results = await Promise.allSettled(batches.map((batch) => renderBatch(binary, images, batch)));
        const metrics = results.flatMap((result) => {
            if (result.status === 'rejected') throw result.reason;
            return result.value;
        });
        if (metrics.length !== boards.length) throw new Error('Renderer lost samples');
        const samples = boards.map((board, index) => annotation(board, metrics[index], images));
        verifySamples(samples, { preview });
        writeManifest(samples, temporary, preview, rendererVersion);
        renameSync(temporary, destination);
        console.log(`Generated ${samples.length} JPEGs at ${destination}`);
    } finally {
        rmSync(temporary, { recursive: true, force: true });
        rmSync(build, { recursive: true, force: true });
    }
}

if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) await main(process.argv.slice(2));
