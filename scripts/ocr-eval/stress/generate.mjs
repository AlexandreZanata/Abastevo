import { createHash } from 'node:crypto';
import { execFileSync, spawn } from 'node:child_process';
import {
    mkdirSync,
    mkdtempSync,
    readFileSync,
    renameSync,
    rmSync,
    statSync,
    writeFileSync,
} from 'node:fs';
import { availableParallelism, tmpdir } from 'node:os';
import { basename, dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const root = resolve(here, '..');
const families = [
    { id: 'narrow-column', split: 'development', aspect: 0.57 },
    { id: 'slim-led', split: 'development', aspect: 2.35 },
    { id: 'angled-price-strip', split: 'held-out', aspect: 0.72 },
    { id: 'stacked-window-board', split: 'held-out', aspect: 1.05 },
];
const fuels = [
    ['GASOLINE_REGULAR', 'GASOLINA COMUM', 5410, 6270],
    ['GASOLINE_PREMIUM', 'GASOLINA ADITIVADA', 5680, 6590],
    ['GASOLINE_PREMIUM_GRADE', 'GASOLINA PODIUM', 6720, 7940],
    ['ETHANOL', 'ETANOL', 3190, 4590],
    ['DIESEL_S10', 'DIESEL S10', 5520, 6820],
    ['DIESEL_S500', 'DIESEL S500', 5310, 6490],
    ['CNG', 'GNV', 3790, 5120],
];
const services = ['LAVAGEM', 'ÓLEO MOTOR', 'CALIBRAGEM', 'ÁGUA DESMINERALIZADA'];
const payments = ['SOMENTE PIX', 'DINHEIRO OU PIX', 'PREÇO NO DÉBITO'];
const renderFamilies = {
    'narrow-column': 'receipt-roll',
    'slim-led': 'digital-marquee',
    'angled-price-strip': 'roadside-blade',
    'stacked-window-board': 'totem-dual-zone',
};
const fonts = ['DejaVu Sans', 'DejaVu Sans Mono', 'Lato', 'Liberation Sans'];
const digest = (value) => createHash('sha256').update(value).digest('hex');

function formatAmount(milliBRL, separator = ',', digits = 3) {
    const fraction = digits === 2
        ? Math.floor((milliBRL % 1000) / 10)
        : milliBRL % 1000;
    return `${Math.floor(milliBRL / 1000)}${separator}${String(fraction).padStart(digits, '0')}`;
}

function makeRandom(seed) {
    let state = Number.parseInt(seed.slice(0, 8), 16) >>> 0;
    return (limit) => {
        state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
        return state % limit;
    };
}

function shuffled(random, values) {
    const result = [...values];
    for (let index = result.length - 1; index > 0; index--) {
        const other = random(index + 1);
        [result[index], result[other]] = [result[other], result[index]];
    }
    return result;
}

function nonOfferRows(random, scenario, separator) {
    const count = 2 + random(3);
    if (scenario === 'service-list') {
        return services.slice(0, count).map((label) => ({
            label,
            display: formatAmount(2500 + random(8990), separator),
            amount: null,
            disposition: 'non-offer',
        }));
    }

    const productLabels = shuffled(random, fuels).slice(0, count).map(([, label]) => label);
    if (scenario === 'closed-board') {
        return productLabels.map((label) => ({
            label,
            display: formatAmount(2500 + random(8990), separator),
            amount: null,
            disposition: 'non-offer',
        }));
    }
    if (scenario === 'tax-notice') {
        const taxLabels = ['ICMS GASOLINA', 'ICMS ETANOL', 'ICMS DIESEL', 'ICMS GNV'];
        return taxLabels.slice(0, count).map((label) => ({
            label,
            display: `${formatAmount(2500 + random(10000), separator, 2)}%`,
            amount: null,
            disposition: 'non-offer',
        }));
    }
    return productLabels.map((label) => ({
        label: `${label} VOLUME`,
        display: `${formatAmount(2500 + random(8990), separator)} L`,
        amount: null,
        disposition: 'non-offer',
    }));
}

function boardAt(family, variant) {
    const id = `stress-${family.id}-${String(variant + 1).padStart(3, '0')}`;
    const seed = digest(`abastevo-ocr-stress-2027/${family.split}/${id}`);
    const random = makeRandom(seed);
    const negative = variant % 5 === 4;
    const width = family.aspect < 1 ? 660 + random(120) : 1100 + random(120);
    const height = Math.round(width / family.aspect);
    const digits = variant % 3 === 0 ? 2 : 3;
    const separator = variant % 4 === 0 ? '.' : ',';
    let rows;
    let scenario;
    let condition = '';

    if (negative) {
        scenario = ['service-list', 'closed-board', 'tax-notice', 'volume-only'][random(4)];
        rows = nonOfferRows(random, scenario, separator);
    } else {
        scenario = ['current-prices', 'payment-condition', 'tight-column', 'decimal-decoy'][variant % 4];
        const products = shuffled(random, fuels);
        const count = 2 + random(scenario === 'decimal-decoy' ? 3 : 4);
        rows = products.slice(0, count).map(([fuel, label, low, high], index) => {
            const generated = low + random(high - low + 1);
            const milliBRL = digits === 2 ? Math.round(generated / 10) * 10 : generated;
            const visibleLabel = variant % 7 === 2 && index === 0
                ? label.toLocaleLowerCase('pt-BR')
                : label;
            return {
                fuel,
                label: visibleLabel,
                amount: milliBRL,
                display: formatAmount(milliBRL, separator, digits),
                disposition: 'offer',
            };
        });
        if (scenario === 'payment-condition') condition = payments[random(payments.length)];
        if (scenario === 'decimal-decoy') {
            rows.push({
                label: 'TOTAL DA COMPRA',
                display: formatAmount(1000 + random(8999), separator),
                amount: null,
                disposition: 'non-offer',
            });
        }
    }

    const negativeTitles = {
        'service-list': 'TABELA DE SERVIÇOS',
        'closed-board': 'COTAÇÃO ENCERRADA',
        'tax-notice': 'COMPOSIÇÃO TRIBUTÁRIA',
        'volume-only': 'VOLUME MEDIDO',
    };
    return {
        id,
        seed,
        file: `${id}.jpg`,
        family: family.id,
        split: family.split,
        width,
        height,
        rows,
        scenario,
        condition,
        title: negativeTitles[scenario] ?? ['PREÇOS NA BOMBA', 'COMBUSTÍVEIS', 'PREÇO POR LITRO'][random(3)],
        subtitle: variant % 9 === 0 || scenario === 'payment-condition'
            ? 'VALORES EM R$'
            : '',
        footer: negative ? 'CONSULTE O ATENDENTE' : '',
        palette: random(10),
        labelFont: fonts[random(fonts.length)],
        amountFont: fonts[random(fonts.length)],
        fontStyle: random(4),
        angle: Number(((random(2) ? 1 : -1) * (0.5 + random(90) / 10)).toFixed(2)),
        shear: Number(((random(2) ? 1 : -1) * random(50) / 1000).toFixed(3)),
        quality: 56 + random(8),
        displayMode: family.id === 'slim-led' ? 'segments' : 'type',
        currency: family.id !== 'slim-led' && variant % 6 === 0,
        legibility: variant % 4 === 0 ? 'stress' : 'clear',
    };
}

function rendererInput(board) {
    return [
        board.file,
        renderFamilies[board.family],
        board.width,
        board.height,
        board.palette,
        board.labelFont,
        board.amountFont,
        board.fontStyle,
        board.angle,
        board.shear,
        board.quality,
        board.displayMode,
        Number(board.currency),
        board.title,
        board.subtitle,
        board.condition,
        board.footer,
        board.legibility,
        board.rows.length,
        ...board.rows.flatMap((row) => [row.label, row.display]),
    ].join('\t');
}

function renderBatch(binary, images, boards) {
    return new Promise((resolve, reject) => {
        const child = spawn(binary, [images], { stdio: ['pipe', 'pipe', 'inherit'] });
        const chunks = [];
        child.stdout.setEncoding('utf8');
        child.stdout.on('data', (chunk) => chunks.push(chunk));
        child.once('error', reject);
        child.once('close', (code) => {
            if (code === 0) resolve(chunks.join('').trimEnd().split('\n'));
            else reject(new Error(`Renderer exited with ${code}`));
        });
        child.stdin.end(`${boards.map(rendererInput).join('\n')}\n`);
    });
}

function sampleFrom(board, metrics, images) {
    const [file, rasterHash, minimumLabel, minimumAmount, minimumHint, contrast, phash, dhash, ...boxFields] = metrics.split('\t');
    if (file !== board.file || boxFields.length !== board.rows.length * 2) {
        throw new Error(`Invalid renderer metrics for ${board.id}`);
    }
    const bounds = boxFields.map((field) => field.split(',').map(Number));
    const offers = board.rows.filter((row) => row.disposition === 'offer');
    return {
        id: board.id,
        file,
        sha256: digest(readFileSync(join(images, file))),
        raster_sha256: rasterHash,
        phash,
        dhash,
        class: offers.length ? 'offers' : 'hard-negative',
        split: board.split,
        family: board.family,
        seed: board.seed,
        scenario: board.scenario,
        locale: 'pt-BR',
        tags: [board.split, board.family, board.scenario, board.legibility, board.displayMode],
        expected_rows: offers.map((row) => ({ fuel: row.fuel, milli_brl: row.amount })),
        manual_prices: [],
        conditional_required: Boolean(board.condition),
        payment_hint: board.condition || null,
        visible_context: { title: board.title, subtitle: board.subtitle, footer: board.footer },
        visual_rows: board.rows.map((row, index) => ({
            label: row.label,
            display: board.currency && /^[0-9.,]+$/u.test(row.display)
                ? `R$ ${row.display}`
                : row.display,
            disposition: row.disposition,
            milli_brl: row.amount,
            label_bounds: bounds[index * 2],
            amount_bounds: bounds[index * 2 + 1],
        })),
        image: {
            width: board.width,
            height: board.height,
            bytes: statSync(join(images, file)).size,
            min_label_ink_height_px: Number(minimumLabel),
            min_amount_ink_height_px: Number(minimumAmount),
            min_hint_ink_height_px: Number(minimumHint) || null,
            min_row_contrast_ratio: Number(contrast),
            angle_degrees: board.angle,
            x_shear: board.shear,
            palette: board.palette,
        },
    };
}

function makeManifest(samples) {
    const inSplit = (split) => samples.filter((sample) => sample.split === split);
    return {
        schema_version: 1,
        corpus: 'brazilian-fuel-price-boards-stress-v1',
        purpose: 'synthetic OCR stress evaluation',
        preview: false,
        provenance: {
            method: 'Deterministic procedural vector signage rendered locally with Pango/Cairo and libjpeg',
            training_data: false,
            human_or_station_data: false,
            seed_namespaces: {
                development: 'abastevo-ocr-stress-2027/development',
                'held-out': 'abastevo-ocr-stress-2027/held-out',
            },
        },
        summary: {
            images: samples.length,
            image_bytes: samples.reduce((total, sample) => total + sample.image.bytes, 0),
            development: inSplit('development').length,
            held_out: inSplit('held-out').length,
            negative: samples.filter((sample) => sample.class === 'hard-negative').length,
        },
        samples,
    };
}

async function main() {
    const args = process.argv.slice(2);
    let output = join(root, 'corpus', 'stress');
    while (args.length) {
        const option = args.shift();
        if (option === '--output' && args[0]) output = resolve(args.shift());
        else throw new Error(`Usage: node generate.mjs [--output DIR] (invalid option ${option})`);
    }

    const boards = families.flatMap((family) =>
        Array.from({ length: 40 }, (_, variant) => boardAt(family, variant)));
    const packageFlags = process.env.OCR_EVAL_RENDER_FLAGS?.trim()
        ?? execFileSync(
            'pkg-config',
            ['--cflags', '--libs', 'pangocairo', 'libjpeg'],
            { encoding: 'utf8' },
        ).trim();
    const flags = packageFlags.split(/\s+/u);
    mkdirSync(dirname(output), { recursive: true });
    const temporary = mkdtempSync(join(dirname(output), `.${basename(output)}-`));
    const build = mkdtempSync(join(tmpdir(), 'abastevo-ocr-stress-'));

    try {
        const binary = join(build, 'render-board');
        execFileSync(process.env.CXX ?? 'c++', [
            '-std=c++20', '-O2', '-Wall', '-Wextra', '-Werror',
            join(root, 'render-board.cpp'), '-o', binary, ...flags,
        ], { stdio: 'inherit' });

        const images = join(temporary, 'images');
        mkdirSync(images);
        const workerCount = Math.min(availableParallelism(), 4);
        const batchSize = Math.ceil(boards.length / workerCount);
        const batches = Array.from({ length: workerCount }, (_, index) =>
            boards.slice(index * batchSize, (index + 1) * batchSize));
        const metrics = (await Promise.all(
            batches.map((batch) => renderBatch(binary, images, batch)),
        )).flat();
        if (metrics.length !== boards.length) throw new Error('Renderer lost fixtures');

        const samples = boards.map((board, index) =>
            sampleFrom(board, metrics[index], images));
        writeFileSync(join(temporary, 'manifest.json'), `${JSON.stringify(makeManifest(samples), null, 2)}\n`);
        renameSync(temporary, output);
        console.log(`Generated ${samples.length} JPEGs at ${output}`);
    } finally {
        rmSync(temporary, { recursive: true, force: true });
        rmSync(build, { recursive: true, force: true });
    }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
    main().catch((error) => {
        console.error(error);
        process.exitCode = 1;
    });
}

export { boardAt, families, rendererInput };
