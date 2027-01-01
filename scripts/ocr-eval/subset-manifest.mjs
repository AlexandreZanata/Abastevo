import { readFileSync, writeFileSync } from 'node:fs';

const [input, split, output] = process.argv.slice(2);
if (!input || !output || !['development', 'held-out'].includes(split)) {
    throw new Error('Usage: node subset-manifest.mjs MANIFEST development|held-out OUTPUT');
}
const { summary, samples, ...header } = JSON.parse(readFileSync(input, 'utf8'));
const selected = samples.filter((sample) => sample.split === split);
if (!selected.length || selected.length !== summary[split === 'development' ? 'development' : 'held_out']) {
    throw new Error(`Sample count for ${split} disagrees with the manifest summary`);
}
writeFileSync(output, `${JSON.stringify({ ...header, split, samples: selected }, null, 2)}\n`, { flag: 'wx' });
