// Local brand files of the landing, checked against their own provenance.
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

const ASSETS = path.resolve(import.meta.dirname, '../../../landing/static/assets');
/** @param {string} type @param {Buffer | string} bytes */
const data = (type, bytes) => `data:${type};base64,${Buffer.from(bytes).toString('base64')}`;

/** @returns {import('../lib/document.mjs').Brand} */
export function loadBrand() {
  const provenance = JSON.parse(fs.readFileSync(path.join(ASSETS, 'fonts/provenance.json'), 'utf8'));
  // The Latin subsets cover every Portuguese name and sign the report prints.
  const fonts = ['Manrope', 'Source Sans 3'].map((family) => {
    const font = provenance.fonts.find((/** @type {any} */ entry) => entry.family === family && entry.subset === 'latin');
    const bytes = fs.readFileSync(path.join(ASSETS, 'fonts', path.basename(font.file)));
    if (createHash('sha256').update(bytes).digest('hex') !== font.sha256) throw new Error(`Font differs from its provenance: ${family}`);
    return { family, weight: family === 'Manrope' ? '400 800' : '400 700', data: data('font/woff2', bytes) };
  });
  const notices = provenance.licenses.map((/** @type {any} */ license) =>
    fs.readFileSync(path.join(ASSETS, 'fonts', path.basename(license.file)), 'utf8').split('\n').find((line) => /^Copyright/.test(line))?.trim());
  if (provenance.license !== 'SIL Open Font License 1.1' || notices.some((/** @type {any} */ line) => !line)) throw new Error('Unexpected font license');
  const word = fs.readFileSync(path.join(ASSETS, 'brand/abastevo-wordmark.svg'), 'utf8').replaceAll('#0b1849', '#fff');
  return {
    fonts, word: data('image/svg+xml', word),
    mark: data('image/svg+xml', fs.readFileSync(path.join(ASSETS, 'brand/abastevo-logo.svg'))),
    notice: `Embedded fonts, SIL Open Font License 1.1 (https://openfontlicense.org). ${notices.join(' ')}`,
  };
}
