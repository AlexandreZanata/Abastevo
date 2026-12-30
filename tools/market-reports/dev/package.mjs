// Complete package or nothing (B-BR-MREP-09).
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { EDITION } from './edition.mjs';

const ROOT = path.resolve(import.meta.dirname, '../../..');
const TYPES = /** @type {Record<string, string>} */ ({ '.html': 'text/html', '.pdf': 'application/pdf', '.csv': 'text/csv', '.json': 'application/json' });
export const MANIFEST = 'manifesto.json';

/** Resolves links in the part of a path that already exists. @param {string} target */
function real(target) {
  let existing = path.resolve(target);
  const rest = [];
  while (!fs.existsSync(existing)) {
    rest.unshift(path.basename(existing));
    existing = path.dirname(existing);
  }
  return path.join(fs.realpathSync(existing), ...rest);
}

/** @param {string} child @param {string} parent */
function inside(child, parent) {
  const relative = path.relative(parent, child);
  return relative === '' || (!relative.startsWith(`..${path.sep}`) && relative !== '..' && !path.isAbsolute(relative));
}

/** @param {string} target @param {string[]} inputs */
export function checkTarget(target, inputs = [EDITION]) {
  if (fs.lstatSync(target, { throwIfNoEntry: false })) throw new Error('The output already exists. Choose a new directory.');
  const place = real(target);
  if (inputs.some((input) => inside(place, fs.realpathSync(input)))) throw new Error('The output cannot be inside the input edition.');
  if (inside(place, ROOT) && !inside(place, path.join(ROOT, 'build'))) throw new Error('Inside the repository only the ignored build/ directory can hold reports.');
}

/** @param {string} directory @param {string} [prefix] @returns {string[]} */
export function filesIn(directory, prefix = '') {
  return fs.readdirSync(path.join(directory, prefix), { withFileTypes: true }).flatMap((entry) => {
    const name = path.posix.join(prefix, entry.name);
    return entry.isDirectory() ? filesIn(directory, name) : [name];
  }).sort();
}

/** @param {string} directory @param {string} name @param {string} content */
export function write(directory, name, content) {
  const file = path.join(directory, name);
  fs.mkdirSync(path.dirname(file), { recursive: true, mode: 0o700 });
  fs.writeFileSync(file, content, { flag: 'wx', mode: 0o600 });
}

/** Lists every file already written. @param {string} directory @param {Record<string, unknown>} about */
export function writeManifest(directory, about) {
  const arquivos = filesIn(directory).map((caminho) => {
    const bytes = fs.readFileSync(path.join(directory, caminho));
    if (bytes.length === 0) throw new Error(`Empty output: ${caminho}`);
    return { caminho, tipo: TYPES[path.extname(caminho)], bytes: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') };
  });
  write(directory, MANIFEST, `${JSON.stringify({ versao: 1, ...about, arquivos }, null, 2)}\n`);
}

/**
 * Builds beside the target and renames once. Any failure or signal removes the
 * partial directory. @param {string} target @param {(stage: string) => Promise<void>} build
 */
export async function publish(target, build) {
  const place = path.resolve(target);
  checkTarget(place);
  fs.mkdirSync(path.dirname(place), { recursive: true, mode: 0o700 });
  const stage = fs.mkdtempSync(path.join(path.dirname(place), `.${path.basename(place)}.parcial-`));
  const discard = () => fs.rmSync(stage, { recursive: true, force: true });
  const stop = () => { discard(); process.exit(130); };
  process.once('SIGINT', stop).once('SIGTERM', stop);
  try {
    await build(stage);
    if (!fs.existsSync(path.join(stage, MANIFEST))) throw new Error('The package has no manifest.');
    // rename(2) refuses a target that gained files in the meantime.
    checkTarget(place);
    fs.renameSync(stage, place);
  } catch (error) {
    discard();
    throw error;
  } finally {
    process.off('SIGINT', stop).off('SIGTERM', stop);
  }
  return place;
}
