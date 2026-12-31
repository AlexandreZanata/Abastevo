// Development only. Reproduces the reply of the authorized comparison from the
// edition embedded in the repository, for the public examples. It returns the
// requested cities and never the catalog.
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { gunzipSync } from 'node:zlib';
import { isCalendarDay } from '../lib/document.mjs';

export const EDITION = path.resolve(import.meta.dirname, '../../../backend/internal/modules/market/snapshot/data');
const LIMIT = 32 << 20;
const HOSTS = new Set(['www.gov.br', 'dados.transportes.gov.br']);

/** @type {(ok: unknown, message: string) => asserts ok} */
function need(ok, message) {
  if (!ok) throw new Error(`Edition refused: ${message}`);
}

/** @param {any} source */
const official = (source) => {
  if (typeof source?.url !== 'string' || !URL.canParse(source.url)) return false;
  const parsed = new URL(source.url);
  return parsed.href === source.url && parsed.protocol === 'https:' && HOSTS.has(parsed.hostname)
    && parsed.username === '' && parsed.port === '' && /^[0-9a-f]{64}$/.test(source.sha256) && source.rejected === 0;
};

/** @param {string} [directory] */
export function openEdition(directory = EDITION) {
  const { sha256, ...meta } = JSON.parse(fs.readFileSync(path.join(directory, 'manifest.json'), 'utf8'));
  need(meta.version === 1 && meta.geographyRules === 'fleet-v1', 'unknown version');
  need(typeof sha256 === 'string' && /^[0-9a-f]{64}$/.test(sha256), 'invalid digest');
  need(/^\d{4}-(?:0[1-9]|1[0-2])$/.test(meta.month) && isCalendarDay(meta.reviewed) && meta.reviewed >= `${meta.month}-01`, 'invalid competence');
  need(Array.isArray(meta.sources) && meta.sources.every(official), 'unofficial or rejected source');
  /** @param {string} kind */
  const current = (kind) => {
    const found = meta.sources.filter((/** @type {any} */ row) => row.kind === kind && row.month === meta.month);
    need(found.length === 1 && Number.isSafeInteger(found[0].total), `one ${kind} source of the month is required`);
    return found[0];
  };
  // RENAVAM is another universe, so its total has its own control file.
  for (const kind of ['city', 'state']) need(current(kind).total === meta.total, `the ${kind} source does not support the total`);
  need(current('models').total === current('models-control').total, 'the models-control source does not support the models');
  const bytes = fs.readFileSync(path.join(directory, `${sha256}.json.gz`));
  need(createHash('sha256').update(bytes).digest('hex') === sha256, 'digest mismatch');
  const { metadata, places } = JSON.parse(gunzipSync(bytes, { maxOutputLength: LIMIT }).toString('utf8'));
  need(isDeepStrictEqual(metadata, meta) && Object.keys(places).length === meta.areas && places.BR?.total === meta.total, 'metadata mismatch');

  /** @param {{ name: string, uf: string }} wanted */
  function resolve({ name, uf }) {
    const found = Object.values(places).filter((place) => /^\d{7}$/.test(place.id) && place.uf === uf && place.name === name);
    need(found.length === 1, `${found.length} matches for ${name} (${uf})`);
    return found[0];
  }
  return {
    reference: { sha256, reviewed: meta.reviewed },
    /** Same shape as the API reply, in the order asked. @param {{ name: string, uf: string }[]} cities */
    compare: (cities) => structuredClone({ month: meta.month, rows: cities.map(resolve) }),
  };
}
