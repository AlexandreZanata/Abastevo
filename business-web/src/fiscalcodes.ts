import type { Fiscal } from './fiscal.js';
import { record } from './model.js';
import type { controls } from './privatepanel.js';
import { check, known } from './reviewqueue.js';

// B-BR-FIS-269. A search only lists candidates. No code here picks one,
// fills a field or says which candidate fits the service.
const TABLES = {NATIONAL_SERVICE:'Serviço · tributação nacional', NBS:'NBS', IBGE_CITY:'Município · IBGE'};
const SIZES = {NATIONAL_SERVICE:6, NBS:9, IBGE_CITY:7};
type Table = keyof typeof TABLES;
export interface CodeQuery { table: Table; query: string }
export interface CodeList { edition: string; more: boolean; items: {code: string; label: string}[] }

export function codeQuery(table: string, text: string): CodeQuery {
  const query = text.trim(), length = [...query].length;
  if (!known(TABLES, table) || length < 2 || length > 80 || /[\p{Cc}\p{Cs}]/u.test(query)) throw new Error('Invalid search');
  return {table, query};
}

export function parseCodes(raw: unknown, asked: CodeQuery): CodeList {
  const r = record(raw), {table, edition, candidates, more} = r;
  check(Object.keys(r).length === 6 && table === asked.table && r.currency === 'UNCONFIRMED' && typeof more === 'boolean' &&
    typeof edition === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(edition) && typeof r.source_sha256 === 'string' && /^[0-9a-f]{64}$/.test(r.source_sha256) &&
    Array.isArray(candidates) && candidates.length <= 20 && (!more || candidates.length === 20));
  let last = '';
  const items = (candidates as unknown[]).map(value => {
    const v = record(value), {code, label} = v;
    check(Object.keys(v).length === 2 && typeof code === 'string' && /^\d+$/.test(code) && code.length === SIZES[asked.table] &&
      code > last && typeof label === 'string' && !!label && label.length <= 512);
    last = code as string;
    return {code: code as string, label: label as string};
  });
  return {edition: edition as string, more: more as boolean, items};
}

export function mountFiscalCodes(ui: ReturnType<typeof controls>, host: HTMLElement, c: Fiscal) {
  const {make, area, form, input, select, button} = ui;
  const box = make(host, 'details', 'codes');
  make(box, 'summary', '', 'Consultar códigos');
  make(box, 'p', '', 'Procure por palavras ou pelo começo do código. A lista mostra candidatos, em ordem de código, e não indica qual serve. Confirme com o responsável fiscal e digite o código no campo.', 'field-help');
  const fields = form(box, 'codes-form');
  const grid = area(fields, 'field-grid');
  const table = select(grid, 'codes-table', 'Tabela', TABLES);
  const query = input(grid, 'codes-query', 'Palavras ou começo do código');
  query.minLength = 2;
  query.maxLength = 80;
  button(area(fields, 'state-actions'), 'codes-submit', 'Procurar candidatos');
  const found = make(box, 'p', 'codes-found');
  found.setAttribute('role', 'status');
  const list = make(box, 'ul', 'codes-list');
  const source = make(box, 'p', 'codes-source', '', 'field-help');
  let shown: CodeList | null = null;
  fields.oninput = fields.onchange = () => { c.clearCodes(); render(); };
  fields.onsubmit = event => {
    event.preventDefault();
    if (box.open) void c.searchCodes(table.value, query.value);
  };
  function render() {
    const codes = c.state.codes;
    if (codes === shown) return;
    shown = codes;
    list.replaceChildren();
    found.textContent = !codes ? '' : !codes.items.length ? 'Nenhum candidato nesta cópia da tabela.'
      : codes.more ? 'Primeiros 20 candidatos. Refine a busca para ver os outros.'
      : codes.items.length === 1 ? '1 candidato. Confirme se ele serve.' : codes.items.length + ' candidatos.';
    source.textContent = codes ? 'Cópia de ' + codes.edition.split('-').reverse().join('/') + '. Ninguém conferiu se ela ainda é a tabela em vigor.' : '';
    for (const {code, label} of codes?.items ?? []) {
      const row = make(list, 'li');
      make(row, 'strong', '', code);
      row.append(' · ' + label);
    }
  }
  function reset() {
    fields.reset();
    box.open = false;
    c.clearCodes();
    render();
  }
  return {render, reset};
}
