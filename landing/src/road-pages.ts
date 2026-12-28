/**
 * Searches of the road-cost data pages. The complete lists are in the HTML
 * (or one link away); this module only narrows them, on the visitor's device.
 */

import { decimalText, fill, loadList, make, moneyText, plain, readRoadStrings, type Dict, type RoadStrings } from './road-lib.js';

// Rows of /assets/road-{tolls,vehicles,oils}.json, in the
// order written by searchIndexes() in scripts/content/road-data.mjs.
export type TollRow = [name: string, freeFlow: 0 | 1, operator: string, road: string, uf: string,
  car: number | null, moto: number | null, axle: number | null, status: number, byDistance: 0 | 1];
export type VehicleRow = [brand: string, name: string, engine: string, fuel: string,
  ethanolCity: number | null, ethanolHighway: number | null, gasolineCity: number | null, gasolineHighway: number | null, brandSlug: string];

export type OilRow = [brand: string, holder: string, samples: number, nonconforming: number, lastYear: number];

const STATUSES = ['OFFICIAL', 'COMMUNITY', 'UNCONFIRMED', 'UNKNOWN'];
const MAX_RESULTS = 40;
// Below this, a rate says more about chance than about the product (B-BR-ROAD-10).
const MIN_SAMPLES_FOR_RATE = 5;

/** Rows that have every typed word, in their original order. */
export function searchRows<T extends readonly unknown[]>(
  rows: readonly T[], query: string, textOf: (row: T) => string, index?: WeakMap<T, string>,
): T[] {
  const words = plain(query).split(/\s+/).filter(Boolean);
  return words.length === 0 ? [] : rows.filter((row) => {
    let text = index?.get(row);
    if (text === undefined) {
      text = plain(textOf(row));
      index?.set(row, text);
    }
    return words.every((word) => text.includes(word));
  });
}

type Cell = string | { text: string; detail?: string; href?: string };

function word(strings: RoadStrings, group: string, key: string): string {
  return String((strings[group] as Dict | undefined)?.[key] ?? '');
}

export function tollCells(row: TollRow, strings: RoadStrings): Cell[] {
  const [name, freeFlow, operator, road, uf, car, moto, axle, status, byDistance] = row;
  const price = (value: number | null): string => (value === null ? word(strings, 'price', 'none')
    : value === 0 ? word(strings, 'price', 'free') : moneyText(value, strings.decimal));
  return [
    { text: name, detail: [road && uf ? `${road} (${uf})` : road || uf, freeFlow ? word(strings, 'kind', 'FREE_FLOW') : '', operator].filter(Boolean).join(' · ') },
    ...(byDistance ? ['—', '—', '—'] : [price(car), price(moto), price(axle)]),
    word(strings, 'status', byDistance ? 'BY_DISTANCE' : STATUSES[status] ?? 'UNKNOWN'),
  ];
}

export function vehicleCells(row: VehicleRow, strings: RoadStrings): Cell[] {
  const [brand, name, engine, fuel, ethanolCity, ethanolHighway, gasolineCity, gasolineHighway, slug] = row;
  const tenths = (value: number | null): string => (value === null ? '—' : decimalText(value / 10, 1, strings.decimal));
  const pair = (a: number | null, b: number | null): string => (a === null && b === null ? '—' : `${tenths(a)} / ${tenths(b)}`);
  const parity = (ethanol: number | null, gasoline: number | null): string | null => (ethanol && gasoline ? `${decimalText((ethanol / gasoline) * 100, 1, strings.decimal)}%` : null);
  const ratios = [parity(ethanolCity, gasolineCity), parity(ethanolHighway, gasolineHighway)];
  return [
    { text: `${brand} ${name}`, detail: engine, href: `/consumo-de-carros/${slug}/` },
    word(strings, 'fuel', fuel),
    pair(ethanolCity, ethanolHighway),
    pair(gasolineCity, gasolineHighway),
    ratios.every(Boolean) ? ratios.join(' / ') : '—',
  ];
}

export function oilCells([brand, holder, samples, nonconforming, lastYear]: OilRow, strings: RoadStrings): Cell[] {
  const rate = samples >= MIN_SAMPLES_FOR_RATE ? `${decimalText((nonconforming / samples) * 100, 1, strings.decimal)}%` : String(strings['fewSamples'] ?? '');
  return [{ text: brand, detail: holder }, String(samples), String(nonconforming), rate, String(lastYear)];
}

function resultTable(doc: Document, caption: string, columns: string[], rows: Cell[][]): HTMLElement {
  const table = make(doc, 'table', 'road-table');
  const header = make(doc, 'tr');
  header.append(...columns.map((column) => {
    const cell = make(doc, 'th', '', column);
    cell.setAttribute('scope', 'col');
    return cell;
  }));
  const head = make(doc, 'thead');
  head.append(header);
  const body = make(doc, 'tbody');
  body.append(...rows.map((cells) => {
    const row = make(doc, 'tr');
    row.append(...cells.map((value, index) => {
      const { text, detail, href } = typeof value === 'string' ? { text: value, detail: '', href: '' } : value;
      const cell = make(doc, index === 0 ? 'th' : 'td');
      if (index === 0) cell.setAttribute('scope', 'row');
      else cell.dataset['label'] = columns[index] ?? '';
      if (href) {
        const link = make(doc, 'a', '', text) as HTMLAnchorElement;
        link.href = href;
        cell.append(link);
      } else {
        cell.append(text);
      }
      if (detail) cell.append(make(doc, 'small', '', detail));
      return cell;
    }));
    return row;
  }));
  table.append(make(doc, 'caption', 'sr-only', caption), head, body);
  return table;
}

function setupSearch(root: HTMLElement, doc: Document, strings: RoadStrings): void {
  const input = root.querySelector<HTMLInputElement>('input');
  const status = root.querySelector<HTMLElement>('[data-road-status]');
  const empty = root.querySelector<HTMLElement>('[data-road-empty]');
  if (!input || !status || !empty) return;
  const say = (key: string, vars?: Record<string, string | number>): void => { status.textContent = key ? fill(word(strings, 'search', key), vars) : ''; };
  const report = (found: number, searching: boolean): void => {
    empty.hidden = !searching || found > 0;
    if (!searching || found === 0) say('');
    else say(found > MAX_RESULTS && root.dataset['roadSearch'] !== 'rows' ? 'many' : 'count', { count: found, shown: MAX_RESULTS });
  };
  root.hidden = false;

  const mode = root.dataset['roadSearch'];
  if (mode === 'rows') {
    // Filter the lists that come after the search box.
    const rows = Array.from(doc.querySelectorAll<HTMLElement>('[data-road-page] [data-row]'))
      .filter((row) => root.compareDocumentPosition(row) & 4)
      .map((row) => {
        const group = row.closest<HTMLElement>('[data-road-group]');
        return { row, group, text: plain(`${group?.querySelector('h2')?.textContent ?? ''} ${row.textContent ?? ''}`) };
      });
    const groups = new Set(rows.map(({ group }) => group).filter((group) => group !== null));
    const update = (): void => {
      const words = plain(input.value).split(/\s+/).filter(Boolean);
      const live = new Set<HTMLElement | null>();
      let found = 0;
      for (const { row, group, text } of rows) {
        row.hidden = !words.every((item) => text.includes(item));
        if (!row.hidden) {
          found += 1;
          live.add(group);
        }
      }
      for (const group of groups) group.hidden = !live.has(group);
      report(found, words.length > 0);
    };
    input.addEventListener('input', update);
    if (input.value) update();
    return;
  }

  const results = root.querySelector<HTMLElement>('[data-road-results]');
  const url = strings.data[mode ?? ''];
  if (!results || !url) return;
  const label = root.querySelector('label')?.textContent ?? '';
  // Each search has one projection of immutable public rows. Do not retain
  // queries or redo the table for earlier keystrokes queued during download.
  const index: WeakMap<readonly unknown[], string> = new WeakMap();
  let turn = 0;
  const render = async <T extends readonly unknown[]>(columns: string[], textOf: (row: T) => string, cells: (row: T) => Cell[]): Promise<void> => {
    const mine = ++turn;
    try {
      const rows = await loadList<T[]>(url);
      if (mine !== turn) return;
      const found = searchRows(rows, input.value, textOf, index);
      results.replaceChildren(...(found.length > 0 ? [resultTable(doc, label, columns, found.slice(0, MAX_RESULTS).map(cells))] : []));
      report(found.length, input.value.trim() !== '');
    } catch {
      if (mine !== turn) return;
      results.replaceChildren();
      empty.hidden = true;
      say('failed');
    }
  };
  const update = (): Promise<void> => {
    if (mode === 'tolls') {
      return render<TollRow>(strings['tolls'] as string[], (row) => `${row[0]} ${row[2]} ${row[3]} ${row[4]}`, (row) => tollCells(row, strings));
    }
    if (mode === 'oils') {
      return render<OilRow>(strings['oils'] as string[], (row) => `${row[0]} ${row[1]}`, (row) => oilCells(row, strings));
    }
    return render<VehicleRow>(strings['vehicles'] as string[], (row) => row.slice(0, 3).join(' '), (row) => vehicleCells(row, strings));
  };
  input.addEventListener('focus', () => { void loadList(url).catch(() => undefined); }, { once: true });
  input.addEventListener('input', () => { void update(); });
  if (input.value) void update();
}

export function setupRoadPage(doc: Document): void {
  const strings = readRoadStrings(doc);
  const page = doc.querySelector('[data-road-page]');
  if (!strings || !page) return;
  for (const root of Array.from(page.querySelectorAll<HTMLElement>('[data-road-search]'))) setupSearch(root, doc, strings);
}

if (typeof document !== 'undefined') setupRoadPage(document);
