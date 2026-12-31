// Builds the three public examples from the embedded edition, without network.
//   node tools/market-reports/demo.mjs --output build/market-reports/exemplos
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { parseArgs } from 'node:util';
import { loadBrand } from './dev/brand.mjs';
import { EDITION, openEdition } from './dev/edition.mjs';
import { renderIndex } from './dev/index-page.mjs';
import { filesIn, publish, write, writeManifest } from './dev/package.mjs';
import { createReport } from './report.mjs';

export const EXAMPLES = [
  { folder: 'norte-de-mt', title: 'Três cidades do norte de Mato Grosso',
    cities: [['Sorriso', 'MT'], ['Sinop', 'MT'], ['Lucas do Rio Verde', 'MT']] },
  { folder: 'manaus-cuiaba', title: 'Duas capitais',
    cities: [['Manaus', 'AM'], ['Cuiabá', 'MT']] },
  // A capital, a homonym, a fall in twelve months and the longest name.
  { folder: 'cinco-ufs', title: 'Cinco cidades de cinco UFs',
    cities: [['Curitiba', 'PR'], ['Feira de Santana', 'BA'], ['Santa Luzia', 'MG'], ['Porto União', 'SC'], ['Vila Bela da Santíssima Trindade', 'MT']] },
];

/** @param {{ html: string, pdf: string }[]} jobs @param {string} date @param {AbortSignal} aborted @returns {Promise<void>} */
function print(jobs, date, aborted) {
  return new Promise((resolve, reject) => {
    aborted.throwIfAborted();
    const child = spawn(process.env.PYTHON ?? 'python3', ['-B', path.join(import.meta.dirname, 'dev/print.py')], { stdio: ['pipe', 'inherit', 'inherit'] });
    // The printer closes its browser on SIGTERM. Wait for that, but not forever.
    let limit = /** @type {NodeJS.Timeout | undefined} */ (undefined);
    const stop = () => { child.kill(); limit = setTimeout(() => child.kill('SIGKILL'), 15_000); };
    const kill = () => child.kill('SIGKILL');
    const cleanup = () => {
      clearTimeout(limit);
      aborted.removeEventListener('abort', stop);
      process.off('exit', kill);
    };
    aborted.addEventListener('abort', stop, { once: true });
    process.once('exit', kill);
    child.on('error', (error) => { cleanup(); reject(error); });
    child.on('exit', (code, signal) => {
      cleanup();
      if (code === 0) resolve();
      else reject(new Error(`PDF printing failed (${signal ?? code}).`));
    });
    child.stdin.on('error', () => {});
    child.stdin.end(JSON.stringify({ date, jobs }));
  });
}

/** @param {string} output @param {string} [directory] */
export async function buildExamples(output, directory = EDITION) {
  const edition = openEdition(directory);
  const brand = loadBrand();
  return publish(output, async (stage, aborted) => {
    const examples = EXAMPLES.map(({ folder, title, cities }) => {
      const reply = edition.compare(cities.map(([name, uf]) => ({ name, uf })));
      return { folder, title, ...createReport(reply, { brand, edition: edition.reference, folder: 'planilhas', pdf: 'relatorio.pdf' }) };
    });
    for (const { folder, html, files } of examples) {
      write(stage, `${folder}/relatorio.html`, html);
      for (const { name, content } of files) write(stage, `${folder}/planilhas/${name}`, content);
    }
    await print(examples.map(({ folder }) => ({
      html: path.join(stage, folder, 'relatorio.html'), pdf: path.join(stage, folder, 'relatorio.pdf'),
    })), edition.reference.reviewed, aborted);
    const edicao = { sha256: edition.reference.sha256, revisada_em: edition.reference.reviewed };
    for (const { folder, subject } of examples) {
      writeManifest(path.join(stage, folder), {
        relatorio: 'Abastevo Mercado, comparação de frotas', competencia: subject.month, mes_base: subject.baseMonth,
        municipios: subject.cities.map(({ id, name, uf }) => ({ codigo_ibge: id, municipio: name, uf })), fontes: subject.sources, edicao,
      });
    }
    write(stage, 'index.html', renderIndex(examples, brand));
    writeManifest(stage, { relatorio: 'Abastevo Mercado, exemplos de comparação', competencia: examples[0].subject.month, edicao });
  }, [directory]);
}

// A link in the path must not turn the command into a silent success.
if (process.argv[1] && fs.realpathSync(process.argv[1]) === import.meta.filename) {
  try {
    const { values } = parseArgs({ options: { output: { type: 'string' }, edition: { type: 'string' } } });
    if (!values.output) throw new Error('Use --output with a new directory, such as build/market-reports/exemplos.');
    process.umask(0o077);
    const started = performance.now();
    const place = await buildExamples(values.output, values.edition);
    const files = filesIn(place);
    console.log(`${files.length} files in ${((performance.now() - started) / 1000).toFixed(1)} s\n${path.join(place, 'index.html')}`);
  } catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = error instanceof Error && 'exitCode' in error ? Number(error.exitCode) : 1;
  }
}
