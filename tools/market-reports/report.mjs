// Entry of the presentation library. It performs no I/O, so the same modules
// run in Node and in the browser that already holds the authorized reply.
import { analyze } from './lib/analysis.mjs';
import { readComparison } from './lib/contract.mjs';
import { dictionary, sheets, writeSheet } from './lib/csv.mjs';
import { renderDocument } from './lib/document.mjs';

export { ReportError } from './lib/contract.mjs';

/**
 * @param {unknown} reply body of a successful POST /v1/market/pro/compare
 * @param {{ brand: import('./lib/document.mjs').Brand, edition?: import('./lib/document.mjs').Edition, folder?: string, pdf?: string }} options
 *   `folder` and `pdf` are the relative places of the files linked by the preview.
 * @throws {import('./lib/contract.mjs').ReportError} when the reply is inconsistent
 */
export function createReport(reply, { brand, edition, folder, pdf }) {
  const analysis = analyze(readComparison(reply));
  const tables = sheets(analysis);
  const files = [...tables, dictionary(tables)].map((sheet) => ({ name: sheet.name, title: sheet.title, content: writeSheet(sheet) }));
  const downloads = [
    ...(pdf ? [{ href: pdf, label: 'Relatório em PDF' }] : []),
    ...(folder ? files.map(({ name, title }) => ({ href: `${folder}/${name}`, label: `${title} (CSV)` })) : []),
  ];
  return {
    html: renderDocument(analysis, { brand, edition, downloads }),
    files,
    subject: {
      month: analysis.month, baseMonth: analysis.baseMonth,
      cities: analysis.cities.map(({ id, name, uf }) => ({ id, name, uf })),
      sources: [...new Set(analysis.cities.flatMap((city) => [city.source, city.modelSource]))],
    },
  };
}
