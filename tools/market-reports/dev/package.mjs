// Complete package or nothing (B-BR-MREP-09).
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { EDITION } from './edition.mjs';

const SIGNALS = /** @type {const} */ (['SIGINT', 'SIGTERM', 'SIGHUP']);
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

/** Nearest checkout or worktree that holds a path. @param {string} place @returns {string | null} */
function checkout(place) {
  for (let at = place; ; at = path.dirname(at)) {
    // A worktree has a file and a checkout has a directory with a HEAD.
    const mark = fs.statSync(path.join(at, '.git'), { throwIfNoEntry: false });
    if (mark?.isFile() || (mark && fs.existsSync(path.join(at, '.git/HEAD')))) return at;
    if (at === path.dirname(at)) return null;
  }
}

/** @param {string} target @param {string[]} inputs */
export function checkTarget(target, inputs) {
  if (fs.lstatSync(target, { throwIfNoEntry: false })) throw new Error('The output already exists. Choose a new directory.');
  const place = real(target);
  if (inputs.some((input) => inside(place, fs.realpathSync(input)))) throw new Error('The output cannot be inside the input edition.');
  // The partial directory sits beside the target, so `build` itself is refused.
  const root = checkout(place);
  if (root && !inside(path.dirname(place), path.join(root, 'build'))) throw new Error('Inside a repository, reports can only go below the ignored build/ directory.');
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
    const tipo = TYPES[path.extname(caminho)];
    if (!tipo) throw new Error(`Unsupported output type: ${caminho}`);
    return { caminho, tipo, bytes: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') };
  });
  write(directory, MANIFEST, `${JSON.stringify({ versao: 1, ...about, arquivos }, null, 2)}\n`);
}

/**
 * Builds beside the target and renames once. A failure or a signal removes the
 * partial directory, after `build` has stopped what it started.
 * @param {string} target
 * @param {(stage: string, aborted: AbortSignal) => Promise<void>} build
 * @param {string[]} [inputs] directories the package must never touch
 */
export async function publish(target, build, inputs = []) {
  const place = path.resolve(target);
  const protectedInputs = [EDITION, ...inputs];
  checkTarget(place, protectedInputs);
  fs.mkdirSync(path.dirname(place), { recursive: true, mode: 0o700 });
  const stage = fs.mkdtempSync(path.join(path.dirname(place), `.${path.basename(place)}.parcial-`));
  const discard = () => fs.rmSync(stage, { recursive: true, force: true });
  const controller = new AbortController();
  /** @param {'SIGINT' | 'SIGTERM' | 'SIGHUP'} name */
  const stop = (name) => {
    const exitCode = 128 + os.constants.signals[name];
    if (controller.signal.aborted) { discard(); process.exit(exitCode); }
    controller.abort(Object.assign(new Error(`Interrupted by ${name}.`), { exitCode }));
  };
  for (const name of SIGNALS) process.on(name, stop);
  try {
    await build(stage, controller.signal);
    controller.signal.throwIfAborted();
    if (!fs.existsSync(path.join(stage, MANIFEST))) throw new Error('The package has no manifest.');
    // rename(2) refuses a target that gained files in the meantime.
    checkTarget(place, protectedInputs);
    fs.renameSync(stage, place);
  } catch (error) {
    discard();
    throw controller.signal.aborted ? controller.signal.reason : error;
  } finally {
    for (const name of SIGNALS) process.off(name, stop);
  }
  return place;
}
