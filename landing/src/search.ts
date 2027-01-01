/**
 * Abastevo portal static search enhancement.
 *
 * Essential navigation stays in HTML. This module loads small immutable,
 * release-addressed files (an index of cities and fuels, a station prefix
 * shard, one city, one fuel or the official-records list), filters public
 * fields and renders text nodes only. It never calls the Abastevo API, the
 * ANP API or a database, and never downloads a national all-stations file.
 */

export const SEARCH_SCHEMA = 'abastevo-search-v1';
export const INDEX_SCHEMA = 'abastevo-search-index-v1';
export const PREFIX_SCHEMA = 'abastevo-search-prefix-v1';
export const PRICES_SCHEMA = 'abastevo-search-prices-v1';
export const FISCAL_SCHEMA = 'abastevo-search-fiscal-v1';
export const PARTS_SCHEMA = 'abastevo-search-parts-v1';
export const MAX_QUERY = 80;
export const MAX_RESULTS = 50;
export const MAX_TABLE_ROWS = 100;
/** Stations listed before the visitor asks for the rest. */
export const INITIAL_RESULTS = 5;
const MAX_SUGGESTIONS = 8;

export const UF_NAMES: Record<string, string> = {
  AC: 'Acre', AL: 'Alagoas', AP: 'Amapá', AM: 'Amazonas', BA: 'Bahia', CE: 'Ceará',
  DF: 'Distrito Federal', ES: 'Espírito Santo', GO: 'Goiás', MA: 'Maranhão',
  MT: 'Mato Grosso', MS: 'Mato Grosso do Sul', MG: 'Minas Gerais', PA: 'Pará',
  PB: 'Paraíba', PR: 'Paraná', PE: 'Pernambuco', PI: 'Piauí', RJ: 'Rio de Janeiro',
  RN: 'Rio Grande do Norte', RS: 'Rio Grande do Sul', RO: 'Rondônia', RR: 'Roraima',
  SC: 'Santa Catarina', SP: 'São Paulo', SE: 'Sergipe', TO: 'Tocantins',
};
const VALID_UFS = new Set(Object.keys(UF_NAMES));

export interface SearchStation {
  i: string;
  n: string;
  ln?: string;
  s: string;
  a?: string;
  c?: string;
  m?: string;
  mn?: string;
  u?: string;
  st?: string;
  sl?: string;
  p?: Record<string, number>;
  f?: number;
}

export interface SearchShard {
  schema: string;
  release: string;
  uf: string;
  municipio?: string;
  count: number;
  stations: SearchStation[];
}

export interface SearchMunicipality { m: string; n: string; s: string; u: string; k: number }
export interface SearchFuel { code: string; label: string; unit: string; count: number }

export interface SearchIndex {
  schema: string;
  release: string;
  prefix_length: number;
  stopwords: string[];
  fiscal: boolean;
  fuels: SearchFuel[];
  municipalities: SearchMunicipality[];
}

export interface PrefixShard { schema: string; release: string; key: string; count: number; stations: SearchStation[] }

export interface PriceRow { i: string; n: string; ln?: string; c?: string; m?: string; mn?: string; u?: string; v: number; d?: string; lowWeeks?: number }
export interface PriceShard { schema: string; release: string; fuel: string; label: string; unit: string; count: number; rows: PriceRow[] }

export interface FiscalRow { p?: string; due?: string; r: string; c: string; st: string; a?: string; d?: string; i?: string; n?: string; ln?: string; m?: string; mn?: string; u?: string }
export interface FiscalShard { schema: string; release: string; count: number; records: FiscalRow[] }

export type SearchScope =
  | { kind: 'uf'; uf: string; label: string }
  | { kind: 'city'; code: string; uf: string; label: string };

export interface SearchRuntime {
  document?: Document;
  fetch?: typeof fetch;
  /** Query string used to prefill, e.g. `?uf=SP&q=alfa` or `?m=3550308`. */
  search?: string;
  /** Navigation hook (tests); defaults to location.assign. */
  navigate?: (href: string) => void;
  /** Sharing hook (tests); defaults to navigator. */
  share?: ShareTarget;
}

/** The parts of Navigator the share button uses. */
export interface ShareTarget {
  share?: (data: { title: string; text?: string; url: string }) => Promise<void>;
  clipboard?: { writeText: (text: string) => Promise<void> };
}

/** Reads a landing hand-off (`uf`, `q`); an unknown UF prefills nothing. */
export function readSearchHandoff(search: string): { uf: string; query: string } | null {
  const params = new URLSearchParams(search);
  const uf = (params.get('uf') ?? '').trim().toUpperCase();
  if (!VALID_UFS.has(uf)) return null;
  return { uf, query: (params.get('q') ?? '').slice(0, MAX_QUERY) };
}

export function normalizeSearchText(value: string): string {
  return value
    .normalize('NFD')
    .replace(/[̀-ͯ]/g, '')
    .replace(/[\u0000-\u001f\u007f]/g, '')
    .toLowerCase()
    .replace(/\s+/g, ' ')
    .trim()
    .slice(0, MAX_QUERY);
}

export function searchTokens(value: string): string[] {
  return normalizeSearchText(value).split(/[^a-z0-9]+/).filter(Boolean);
}

export function normalizeCNPJQuery(value: string): string {
  return value
    .toUpperCase()
    .replace(/[.\-/\s]/g, '')
    .replace(/[^0-9A-Z]/g, '')
    .slice(0, 14);
}

export function isCNPJQuery(value: string): boolean {
  const raw = value.trim();
  const normalized = normalizeCNPJQuery(raw);
  if (normalized.length < 3) return false;
  if (/[./-]/.test(raw) && /^\d/.test(normalized)) return true;
  if (/^\d{3,14}$/.test(normalized)) return true;
  // Alphanumeric CNPJ: 12 base characters plus 2 numeric check digits, typed
  // as one token (a 14-letter name like "Auto Posto Shell" is not one).
  return !/\s/.test(raw) && /^[0-9A-Z]{12}\d{2}$/.test(normalized) && /[A-Z]/.test(normalized) && /\d/.test(normalized.slice(0, 12));
}

export function formatCNPJ(value?: string, missing = 'CNPJ não informado'): string {
  const clean = (value ?? '').toUpperCase().replace(/[^0-9A-Z]/g, '');
  if (clean.length !== 14) return value || missing;
  return `${clean.slice(0, 2)}.${clean.slice(2, 5)}.${clean.slice(5, 8)}/${clean.slice(8, 12)}-${clean.slice(12)}`;
}

const UNIT_LABELS: Record<string, string> = { L: 'litro', M3: 'm³', KG_13: 'botijão 13 kg' };

/** Formats exact milli-BRL like the portal pages: R$ 6,349 (three decimals). */
export function formatMilliBRL(milli: number): string {
  const whole = Math.floor(milli / 1000);
  const frac = String(milli % 1000).padStart(3, '0');
  return `R$ ${String(whole).replace(/\B(?=(\d{3})+(?!\d))/g, '.')},${frac}`;
}

export function unitLabel(unit: string): string {
  return UNIT_LABELS[unit] ?? unit;
}

export function formatDateBR(value?: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value ?? '');
  return match ? `${match[3]}/${match[2]}/${match[1]}` : '';
}

/** True when every query token occurs in the normalized name, or the CNPJ starts with the query digits. */
export function matchesStation(name: string, searchName: string | undefined, cnpj: string | undefined, query: string): boolean {
  if (isCNPJQuery(query)) return (cnpj ?? '').startsWith(normalizeCNPJQuery(query));
  const tokens = searchTokens(query);
  if (tokens.length === 0) return true;
  const haystack = searchName || normalizeSearchText(name);
  return tokens.every((token) => haystack.includes(token));
}

export function inScope(row: { m?: string; u?: string }, scope: SearchScope | null): boolean {
  if (!scope) return true;
  if (scope.kind === 'uf') return row.u === scope.uf;
  return row.m === scope.code;
}

/** Picks the prefix shard for a national name/CNPJ query, or null if the query is too generic. */
export function prefixKeyFor(query: string, index: Pick<SearchIndex, 'prefix_length' | 'stopwords'>): string | null {
  const length = index.prefix_length;
  if (isCNPJQuery(query)) {
    const digits = normalizeCNPJQuery(query);
    return digits.length >= length ? `c-${digits.slice(0, length).toLowerCase()}` : null;
  }
  const stop = new Set(index.stopwords);
  let best = '';
  for (const token of searchTokens(query)) {
    if (token.length < length || stop.has(token) || /^\d+$/.test(token)) continue;
    if (token.length > best.length) best = token;
  }
  return best ? `n-${best.slice(0, length)}` : null;
}

/** Matches stations of a loaded shard; keeps the old regional API for city filters. */
export function findMatches(
  shard: { stations: SearchStation[] },
  query: string,
  city = '',
  limit = MAX_RESULTS,
): SearchStation[] {
  const nameQuery = normalizeSearchText(query);
  const cnpjQuery = normalizeCNPJQuery(query);
  if (nameQuery.length < 2 && cnpjQuery.length < 3) return [];
  return filterStations(shard.stations, query, city ? { kind: 'city', code: city, uf: '', label: '' } : null, limit);
}

export function filterStations(stations: SearchStation[], query: string, scope: SearchScope | null, limit = MAX_RESULTS): SearchStation[] {
  const matches = stations.filter((station) => inScope(station, scope) && matchesStation(station.n, station.s, station.c, query));
  matches.sort((a, b) => a.n.localeCompare(b.n, 'pt-BR') || a.i.localeCompare(b.i));
  return matches.slice(0, Math.min(Math.max(limit, 1), MAX_RESULTS * 4));
}

interface PortalSearchLocale {
  code: 'en' | 'es';
  copy: Record<string, string>;
  number(count: number): string;
  stations(count: number): string;
  price(amount: number): string;
}

export interface PlaceSuggestion { scope: SearchScope; label: string; detail: string }

/** States and cities whose names start with (first) or contain the query. */
export function placeSuggestions(query: string, municipalities: SearchMunicipality[], within: SearchScope | null, limit = MAX_SUGGESTIONS, locale?: PortalSearchLocale): PlaceSuggestion[] {
  const q = normalizeSearchText(query);
  if (q.length < 2) return [];
  const out: PlaceSuggestion[] = [];
  if (!within) {
    for (const [uf, name] of Object.entries(UF_NAMES)) {
      const normalized = normalizeSearchText(name);
      if (normalized.startsWith(q) || q === uf.toLowerCase()) {
        out.push({ scope: { kind: 'uf', uf, label: `${name} (${uf})` }, label: `${name} (${uf})`, detail: locale?.copy.state ?? 'Estado' });
      }
    }
  }
  const cities = municipalities
    .filter((city) => (!within || city.u === within.uf) && city.s.includes(q))
    .sort((a, b) => Number(b.s.startsWith(q)) - Number(a.s.startsWith(q)) || b.k - a.k || a.n.localeCompare(b.n, 'pt-BR'));
  for (const city of cities) {
    if (out.length >= limit) break;
    const label = `${city.n}/${city.u}`;
    out.push({
      scope: { kind: 'city', code: city.m, uf: city.u, label },
      label,
      detail: locale?.stations(city.k) ?? `${city.k} ${city.k === 1 ? 'posto' : 'postos'}`,
    });
  }
  return out.slice(0, limit);
}

const stationNameOrder = new Intl.Collator('pt-BR');

export function filterPrices(rows: PriceRow[], query: string, scope: SearchScope | null, order: 'asc' | 'desc'): PriceRow[] {
  const matches = rows.filter((row) => inScope(row, scope) &&
    (!query || matchesStation(`${row.n} ${row.ln ?? ""}`, undefined, row.c, query)));
  matches.sort((a, b) => (order === 'asc' ? a.v - b.v : b.v - a.v) || stationNameOrder.compare(a.n, b.n) || a.i.localeCompare(b.i));
  return matches;
}

export function filterFiscal(records: FiscalRow[], query: string, scope: SearchScope | null): FiscalRow[] {
  return records.filter((row) => inScope(row, scope) && matchesStation(`${row.n ?? ''} ${row.ln ?? ''}`, undefined, row.c, query));
}

function checkRelease(value: unknown, schema: string, release: string): Record<string, unknown> {
  if (!value || typeof value !== 'object') throw new Error('shard-invalid');
  const record = value as Record<string, unknown>;
  if (record.schema !== schema || record.release !== release) throw new Error('shard-version');
  return record;
}

export function validateShard(value: unknown, release: string): SearchShard {
  const shard = checkRelease(value, SEARCH_SCHEMA, release);
  if (typeof shard.uf !== 'string' || !Array.isArray(shard.stations)) throw new Error('shard-version');
  return shard as unknown as SearchShard;
}

async function fetchJSON(url: string, fetcher: typeof fetch, release: string, signal?: AbortSignal): Promise<unknown> {
  const options: RequestInit = { credentials: 'omit', cache: 'force-cache', signal };
  const response = await fetcher(url, options);
  if (!response.ok) throw new Error('shard-missing');
  const value = await response.json();
  if (!value || value.schema !== PARTS_SCHEMA) return value;
  const fields: Record<string, string> = {
    [SEARCH_SCHEMA]: 'stations', [PREFIX_SCHEMA]: 'stations', [INDEX_SCHEMA]: 'municipalities',
    [PRICES_SCHEMA]: 'rows', [FISCAL_SCHEMA]: 'records',
  };
  const { header, parts, array, count } = value;
  if (value.release !== release || !header || header.release !== release || fields[header.schema] !== array ||
      !array || Object.hasOwn(header, array) || !Number.isInteger(count) || count < 1 || count > 100000 ||
      (Object.hasOwn(header, 'count') && header.count !== count) || !Array.isArray(parts) || !parts.length || parts.length > 4096 ||
      Object.keys(value).some(key => !['schema', 'release', 'header', 'parts', 'array', 'count'].includes(key))) {
    throw new Error('shard-parts-invalid');
  }
  const rows: unknown[] = [];
  const seen = new Set<string>();
  let totalBytes = 0;
  for (const part of parts) {
    if (!part || !/^parts\/[a-f0-9]{16}-[0-9]{6}\.json$/.test(part.file) || seen.has(part.file) ||
        !/^[a-f0-9]{64}$/.test(part.sha256) || !Number.isInteger(part.rows) || part.rows < 1 ||
        part.rows > count || Object.keys(part).some(key => !['file', 'sha256', 'rows'].includes(key))) {
      throw new Error('shard-parts-invalid');
    }
    seen.add(part.file);
    const response = await fetcher(url.slice(0, url.lastIndexOf('/') + 1) + part.file, options);
    if (!response.ok) throw new Error('shard-part-missing');
    const text = await response.text();
    const bytes = new TextEncoder().encode(text);
    totalBytes += bytes.byteLength;
    if (bytes.byteLength > 384 * 1024 || totalBytes > 64 * 1024 * 1024) throw new Error('shard-parts-budget');
    const digest = await globalThis.crypto.subtle.digest('SHA-256', bytes);
    const hash = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('');
    if (hash !== part.sha256) throw new Error('shard-parts-hash');
    const chunk: unknown = JSON.parse(text);
    if (!Array.isArray(chunk) || chunk.length !== part.rows || rows.length + chunk.length > count) throw new Error('shard-parts-count');
    rows.push(...chunk);
  }
  if (rows.length !== count) throw new Error('shard-parts-count');
  return { ...header, [array]: rows };
}

function joinBase(base: string): string {
  return base.endsWith('/') ? base : `${base}/`;
}

export async function loadShard(
  uf: string,
  release: string,
  base: string,
  fetcher: typeof fetch = fetch,
  signal?: AbortSignal,
): Promise<SearchShard> {
  if (uf !== 'sem-uf' && !VALID_UFS.has(uf)) throw new Error('shard-uf');
  if (!/^[A-Za-z0-9_-]{1,64}$/.test(release)) throw new Error('shard-release');
  return validateShard(await fetchJSON(`${joinBase(base)}${release}/${uf}.json`, fetcher, release, signal), release);
}

/** Loads and caches the release's search files; every path is validated before fetching. */
export class SearchStore {
  private readonly cache = new Map<string, Promise<unknown>>();

  constructor(private readonly base: string, private readonly release: string, private readonly fetcher: typeof fetch) {
    if (!/^[A-Za-z0-9_-]{1,64}$/.test(release)) throw new Error('shard-release');
  }

  private load<T>(path: string, check: (value: unknown) => T): Promise<T> {
    const key = `${joinBase(this.base)}${this.release}/${path}`;
    let pending = this.cache.get(key) as Promise<T> | undefined;
    if (!pending) {
      pending = fetchJSON(key, this.fetcher, this.release).then(check);
      pending.catch(() => this.cache.delete(key));
      this.cache.set(key, pending);
    }
    return pending;
  }

  index(): Promise<SearchIndex> {
    return this.load('indice.json', (value) => {
      const index = checkRelease(value, INDEX_SCHEMA, this.release);
      if (!Array.isArray(index.municipalities) || !Array.isArray(index.stopwords) || !Array.isArray(index.fuels)) throw new Error('shard-version');
      return index as unknown as SearchIndex;
    });
  }

  prefix(key: string): Promise<PrefixShard> {
    if (!/^(n-[a-z0-9]{3}|c-[0-9a-z]{3})$/.test(key)) return Promise.reject(new Error('shard-key'));
    return this.load(`p/${key}.json`, (value) => {
      const shard = checkRelease(value, PREFIX_SCHEMA, this.release);
      if (shard.key !== key || !Array.isArray(shard.stations)) throw new Error('shard-version');
      return shard as unknown as PrefixShard;
    }).catch((error: Error) => {
      if (error.message === 'shard-missing') return { schema: PREFIX_SCHEMA, release: this.release, key, count: 0, stations: [] };
      throw error;
    });
  }

  city(code: string): Promise<SearchShard> {
    if (!/^\d{7}$/.test(code)) return Promise.reject(new Error('shard-city'));
    return this.load(`m/${code}.json`, (value) => {
      const shard = validateShard(value, this.release);
      if (shard.municipio !== code) throw new Error('shard-version');
      return shard;
    });
  }

  uf(uf: string): Promise<SearchShard> {
    if (!VALID_UFS.has(uf)) return Promise.reject(new Error('shard-uf'));
    return this.load(`${uf}.json`, (value) => validateShard(value, this.release));
  }

  prices(fuel: string): Promise<PriceShard> {
    if (!/^[A-Z0-9_]{2,32}$/.test(fuel)) return Promise.reject(new Error('shard-fuel'));
    return this.load(`precos/${fuel}.json`, (value) => {
      const shard = checkRelease(value, PRICES_SCHEMA, this.release);
      if (shard.fuel !== fuel || !Array.isArray(shard.rows)) throw new Error('shard-version');
      if (shard.rows.some((row: PriceRow) => row.lowWeeks !== undefined &&
          (fuel !== 'GASOLINE_REGULAR' || shard.unit !== 'L' || !Number.isInteger(row.lowWeeks) ||
           row.lowWeeks < 0 || row.lowWeeks > 5))) throw new Error('shard-frequency');
      return shard as unknown as PriceShard;
    });
  }

  fiscal(): Promise<FiscalShard> {
    return this.load('fiscalizacao.json', (value) => {
      const shard = checkRelease(value, FISCAL_SCHEMA, this.release);
      if (!Array.isArray(shard.records)) throw new Error('shard-version');
      return shard as unknown as FiscalShard;
    });
  }
}

function plural(value: number, singular: string, pluralForm: string): string {
  return value === 1 ? singular : pluralForm;
}

function place(row: { mn?: string; u?: string }): string {
  return [row.mn, row.u].filter((value): value is string => Boolean(value)).join('/');
}

interface FinderOptions {
  fixedArea?: SearchScope | null;
  stations: boolean;
  locale?: PortalSearchLocale;
  onChange: () => void;
  onPickStation?: (station: SearchStation) => void;
}

interface Finder {
  scope(): SearchScope | null;
  query(): string;
  setScope(scope: SearchScope | null): void;
  setQuery(value: string): void;
  /** Drops the open and the pending suggestions. */
  dismiss(): void;
}

/** Combobox over one text input: suggests states, cities and (optionally) stations. */
function setupFinder(root: Element, doc: Document, store: SearchStore, options: FinderOptions): Finder | null {
  const input = root.querySelector<HTMLInputElement>('[data-finder-input]');
  const list = root.querySelector<HTMLElement>('[data-finder-suggestions]');
  const chip = root.querySelector<HTMLElement>('[data-finder-scope]');
  if (!input || !list || !chip) return null;
  let scope: SearchScope | null = null;
  let items: Array<{ label: string; detail: string; pick: () => void }> = [];
  let active = -1;
  let ticket = 0;
  let debounce: ReturnType<typeof setTimeout> | undefined;

  const close = (): void => {
    ++ticket;
    items = [];
    list.hidden = true;
    list.replaceChildren();
    input.setAttribute('aria-expanded', 'false');
    active = -1;
  };
  const highlight = (): void => {
    list.children && Array.from(list.children).forEach((child, index) => {
      (child as HTMLElement).className = index === active ? 'suggestion active' : 'suggestion';
      (child as HTMLElement).setAttribute('aria-selected', index === active ? 'true' : 'false');
    });
  };
  const renderChip = (): void => {
    chip.replaceChildren();
    chip.hidden = scope === null;
    if (!scope) return;
    const text = doc.createElement('span');
    const label = scope.kind === 'uf' ? options.locale?.copy.state ?? 'Estado' : options.locale?.copy.city ?? 'Cidade';
    text.textContent = `${label}: ${scope.label}`;
    const clear = doc.createElement('button');
    clear.type = 'button';
    clear.className = 'chip-clear';
    clear.textContent = options.locale?.copy.remove ?? 'Remover filtro';
    clear.addEventListener('click', () => {
      api.setScope(null);
      options.onChange();
    });
    chip.append(text, clear);
  };
  const show = (): void => {
    list.replaceChildren();
    items.forEach((item, index) => {
      const option = doc.createElement('li');
      option.className = 'suggestion';
      option.setAttribute('role', 'option');
      option.setAttribute('aria-selected', 'false');
      const label = doc.createElement('span');
      label.textContent = item.label;
      const detail = doc.createElement('span');
      detail.className = 'muted';
      detail.textContent = ` — ${item.detail}`;
      option.append(label, detail);
      option.addEventListener('mousedown', (event: Event) => {
        event.preventDefault();
        active = index;
        item.pick();
      });
      list.append(option);
    });
    list.hidden = items.length === 0;
    input.setAttribute('aria-expanded', items.length ? 'true' : 'false');
  };
  const suggest = async (): Promise<void> => {
    const id = ++ticket;
    const value = input.value;
    let index: SearchIndex;
    try {
      index = await store.index();
    } catch {
      return;
    }
    const next: typeof items = placeSuggestions(value, index.municipalities, options.fixedArea ?? (scope?.kind === 'city' ? null : scope), MAX_SUGGESTIONS, options.locale)
      .filter(() => !(scope && scope.kind === 'city'))
      .map((suggestion) => ({
        label: suggestion.label,
        detail: suggestion.detail,
        pick: () => {
          api.setScope(suggestion.scope);
          api.setQuery('');
          close();
          options.onChange();
        },
      }));
    if (options.stations && options.onPickStation) {
      const key = prefixKeyFor(value, index);
      if (key) {
        try {
          const shard = await store.prefix(key);
          if (id !== ticket) return;
          for (const station of filterStations(shard.stations, value, scope, MAX_SUGGESTIONS)) {
            if (next.length >= MAX_SUGGESTIONS * 2) break;
            next.push({
              label: station.n,
              detail: [formatCNPJ(station.c, options.locale?.copy.cnpjMissing), station.a || place(station)].filter(Boolean).join(' · '),
              pick: () => options.onPickStation?.(station),
            });
          }
        } catch {
          // Suggestions are best-effort; results still render below.
        }
      }
    }
    if (id !== ticket) return;
    items = next;
    active = -1;
    show();
  };

  input.addEventListener('input', () => {
    ++ticket;
    if (debounce) clearTimeout(debounce);
    debounce = setTimeout(() => {
      void suggest();
      options.onChange();
    }, 120);
  });
  input.addEventListener('keydown', (event: Event) => {
    const key = (event as KeyboardEvent).key;
    if (key === 'ArrowDown' && items.length) {
      event.preventDefault();
      active = (active + 1) % items.length;
      highlight();
    } else if (key === 'ArrowUp' && items.length) {
      event.preventDefault();
      active = (active - 1 + items.length) % items.length;
      highlight();
    } else if (key === 'Enter') {
      event.preventDefault();
      if (active >= 0 && items[active] && !list.hidden) items[active].pick();
      else {
        close();
        options.onChange();
      }
    } else if (key === 'Escape') {
      if (!list.hidden) event.preventDefault();
      clearTimeout(debounce);
      close();
    }
  });
  // The delay lets a click on a suggestion land; focus that came back keeps the list.
  input.addEventListener('blur', () => setTimeout(() => { if (doc.activeElement !== input) close(); }, 150));

  const api: Finder = {
    scope: () => scope,
    query: () => input.value,
    setScope: (value) => {
      scope = value;
      renderChip();
    },
    setQuery: (value) => {
      input.value = value.slice(0, MAX_QUERY);
    },
    dismiss: () => {
      clearTimeout(debounce);
      close();
    },
  };
  renderChip();
  return api;
}

function appendLegalName(doc: Document, parent: HTMLElement, primary: string, legal?: string): void {
  if (!legal?.trim() || normalizeSearchText(legal) === normalizeSearchText(primary)) return;
  const line = doc.createElement('small');
  line.className = 'station-legal-name muted';
  line.textContent = legal;
  parent.append(line);
}

function searchText(locale: PortalSearchLocale | undefined, key: string, fallback: string, fields: Record<string, string> = {}): string {
  return interpolate(locale?.copy[key] ?? fallback, fields);
}

function searchArea(locale: PortalSearchLocale | undefined, scope: SearchScope | null): string {
  return scope ? searchText(locale, 'area', 'em {place}', { place: scope.label }) : locale?.copy.country ?? 'no Brasil';
}

const stationIDPattern = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const recordIDPattern = /^[0-9a-f]{24}$/;

function resultHref(prefix: string | undefined, id: string, fallback: string, idPattern: RegExp): string {
  // Localized route prefixes are supplied by the generator. Accept only
  // locale paths and validated shard identifiers before using a prefix.
  const localized = prefix && /^\/(?:en|es)(?:\/[a-z-]+){1,2}\/$/.test(prefix) && idPattern.test(id);
  return (localized ? prefix : fallback) + encodeURIComponent(id) + '/';
}

const PRICE_UNITS: Record<string, string> = { L: '/L', M3: '/m³', KG_13: '/13 kg' };
const MONTHS_PT = ['jan.', 'fev.', 'mar.', 'abr.', 'mai.', 'jun.', 'jul.', 'ago.', 'set.', 'out.', 'nov.', 'dez.'];

/** Two decimals, or three when the source price carries a tenth of a cent. */
export function formatShelfPrice(milli: number): string {
  const full = formatMilliBRL(milli);
  return milli % 10 === 0 ? full.slice(0, -1) : full;
}

function collectionDay(value: string | undefined, locale: PortalSearchLocale | undefined): string {
  if (locale) return localizedCollectionDate(value, locale);
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value ?? '');
  return match ? `${Number(match[3])} ${MONTHS_PT[Number(match[2]) - 1] ?? match[2]} ${match[1]}` : '';
}

function cityState(station: SearchStation): string {
  return [station.mn, station.u].filter(Boolean).join(', ');
}

interface StationRow {
  locale?: PortalSearchLocale;
  prefix?: string;
  /** Set once the fuel's price file is loaded. */
  price?: { row?: PriceRow; unit: string };
  inCity: boolean;
  showCNPJ: boolean;
  showAddress: boolean;
}

function appendFrequency(doc: Document, parent: HTMLElement, href: string, weeks?: number, locale?: PortalSearchLocale): void {
  if (weeks === undefined) return;
  const line = doc.createElement('small');
  line.className = 'frequency-link';
  const link = doc.createElement('a');
  link.href = href + '#anp-history';
  link.textContent = searchText(locale, 'frequency', 'Gasolina comum pelo menos 1% abaixo da mediana em {count} de 5 semanas',
    { count: locale?.number(weeks) ?? String(weeks) });
  line.append(link);
  parent.append(line);
}

function stationItem(doc: Document, station: SearchStation, row: StationRow): HTMLElement {
  const { locale } = row;
  const item = doc.createElement('li');
  item.className = 'station-row';
  const link = doc.createElement('a');
  link.href = resultHref(row.prefix, station.i, '/postos/', stationIDPattern);
  link.textContent = station.n;
  item.append(link);
  appendLegalName(doc, item, station.n, station.ln);
  const meta = doc.createElement('span');
  meta.className = 'muted row-meta';
  const where = row.inCity && !row.showAddress ? cityState(station) || station.a : station.a || cityState(station);
  const date = collectionDay(row.price?.row?.d, locale);
  const parts = [where ?? '', row.showAddress && where !== station.a ? localAddress(station.a) : '',
    date ? searchText(locale, 'collected', 'Coleta em {date}', { date }) : '',
    row.showCNPJ ? formatCNPJ(station.c, locale?.copy.cnpjMissing) : ''];
  if (!row.price) {
    const fuels = station.p ? Object.keys(station.p).length : station.f ?? 0;
    parts.push(fuels
      ? searchText(locale, fuels === 1 ? 'fuelOne' : 'fuelMany',
          '{count} ' + plural(fuels, 'combustível com preço', 'combustíveis com preço'),
          { count: locale?.number(fuels) ?? String(fuels) })
      : searchText(locale, 'noPrice', 'sem preço nesta pesquisa'));
  }
  meta.textContent = parts.filter(Boolean).join(' · ');
  appendFrequency(doc, meta, link.href, row.price?.row?.lowWeeks, locale);
  item.append(meta);
  const price = doc.createElement('span');
  price.className = 'row-price';
  if (row.price?.row) {
    price.textContent = locale?.price(row.price.row.v) ?? formatShelfPrice(row.price.row.v);
    const unit = doc.createElement('small');
    unit.textContent = PRICE_UNITS[row.price.unit] ?? '';
    price.append(unit);
  } else if (row.price) {
    price.className = 'row-price none';
    price.textContent = searchText(locale, 'noPrice', 'sem preço nesta pesquisa');
  }
  item.append(price);
  return item;
}

/** Priced stations by price, then the others; ties keep the name order. */
function sortByPrice(stations: SearchStation[], prices: Map<string, PriceRow>, order: string): SearchStation[] {
  if (order === 'name' || prices.size === 0) return stations;
  const sign = order === 'desc' ? -1 : 1;
  return [...stations].sort((a, b) => {
    const x = prices.get(a.i)?.v;
    const y = prices.get(b.i)?.v;
    if (x === undefined || y === undefined) return Number(x === undefined) - Number(y === undefined);
    return sign * (x - y);
  });
}

// B-BR-SEO-73. Addresses stay separate from the national prefix search.
const addressAliases = new Map(Object.entries({
  av: 'avenida', rod: 'rodovia', r: 'rua', estr: 'estrada', est: 'estrada', tv: 'travessa', trav: 'travessa',
  dr: 'doutor', dra: 'doutora', pres: 'presidente', gov: 'governador', prof: 'professor', dep: 'deputado',
  mal: 'marechal', cel: 'coronel', sen: 'senador', gen: 'general', jd: 'jardim', vl: 'vila', pq: 'parque',
  sta: 'santa', sto: 'santo', q: 'quadra', qd: 'quadra', lt: 'lote',
}));
const addressConnectors = new Set(['da', 'de', 'do', 'dos', 'das', 'e', 'sn', 'numero']);

// The city is already selected. The trailing postal code may have
// lost its initial zero in the source spreadsheet.
function localAddress(line?: string): string {
  if (typeof line !== 'string') return '';
  return line.replace(/(?:^| · )[^·]+\/[a-z]{2}$/i, '').replace(/(?:^| · )\d{4,5}[- ]?\d{3}$/, '');
}

function addressTerms(text: string): string[] {
  return text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
    .replace(/\bs[\s/]*n\b/g, ' ')
    .replace(/\b([a-z]{2})(\d{1,4})\b/g, '$1 $2')
    .split(/[^a-z0-9]+/)
    .filter((term) => term && !addressConnectors.has(term))
    .map((term) => addressAliases.get(term) ?? term.replace(/^0+(?=\d+$)/, ''));
}

function oneAddressEdit(a: string, b: string): boolean {
  if (Math.abs(a.length - b.length) > 1 || !/^[a-z]{4,}$/.test(b)) return false;
  if (a.length > b.length) [a, b] = [b, a];
  let i = 0;
  while (i < a.length && a[i] === b[i]) i++;
  if (a.length < b.length) return a.slice(i) === b.slice(i + 1);
  if (i === a.length) return false;
  return a.slice(i + 1) === b.slice(i + 1) ||
    (a[i] === b[i + 1] && a[i + 1] === b[i] && a.slice(i + 2) === b.slice(i + 2));
}

export function matchAddresses(stations: SearchStation[], input: string): { matches: SearchStation[]; suggestion: string } {
  const query = input.slice(0, MAX_QUERY).trim();
  if (!query) return { matches: stations, suggestion: '' };
  const terms = addressTerms(query);
  const matches: SearchStation[] = [];
  if (!terms.some((word) => word.length >= 2)) return { matches, suggestion: '' };

  const suggestions = new Set<string>();
  for (const station of stations) {
    const words = addressTerms(localAddress(station.a));
    if (!words.length) continue;
    const missing = terms.filter((term) => !words.includes(term));
    if (!missing.length) {
      matches.push(station);
      continue;
    }
    if (matches.length || suggestions.size > 1 || missing.length !== 1 || !/^[a-z]{5,}$/.test(missing[0])) continue;
    for (const word of words) {
      if (terms.includes(word) || !oneAddressEdit(missing[0], word)) continue;
      // Keep the visitor's other words, punctuation and numeric spelling.
      const corrected = query.replace(/[\p{L}\p{M}\d]+/gu, (part) =>
        normalizeSearchText(part) === missing[0] ? word : part);
      if (corrected !== query && corrected.length <= MAX_QUERY) suggestions.add(corrected);
    }
  }
  const suggestion = !matches.length && suggestions.size === 1 ? Array.from(suggestions)[0] : '';
  return { matches, suggestion };
}

function setupConsultar(form: HTMLElement, doc: Document, store: SearchStore, runtime: SearchRuntime): void {
  const status = form.querySelector<HTMLElement>('[data-finder-status]');
  const results = form.querySelector<HTMLElement>('[data-finder-results]');
  if (!status || !results) return;
  const head = form.querySelector<HTMLElement>('[data-finder-head]');
  const heading = form.querySelector<HTMLElement>('[data-finder-title]');
  const counter = form.querySelector<HTMLElement>('[data-finder-count]');
  const fuel = form.querySelector<HTMLSelectElement>('[data-finder-fuel]');
  const order = form.querySelector<HTMLSelectElement>('[data-finder-order]');
  const showAll = form.querySelector<HTMLButtonElement>('[data-finder-all]');
  const clear = form.querySelector<HTMLButtonElement>('[data-finder-clear]');
  const hint = form.querySelector<HTMLElement>('[data-address-hint]');
  const controls = form.querySelector<HTMLElement>('[data-address-controls]');
  const address = form.querySelector<HTMLInputElement>('[data-address-input]');
  const suggest = form.querySelector<HTMLButtonElement>('[data-address-suggest]');
  let addressCity = '';
  let suggestion = '';
  const navigate = runtime.navigate ?? ((href: string) => location.assign(href));
  const locale = portalSearchLocale(form);
  const prefix = locale ? form.dataset.stationPrefix : undefined;
  let ticket = 0;
  let expanded = false;
  let view: { matches: SearchStation[]; cap: number; scope: SearchScope | null; query: string } | null = null;
  let prices = new Map<string, PriceRow>();
  let priced = '';
  let unit = '';
  const finder = setupFinder(form, doc, store, {
    stations: true,
    locale,
    onChange: () => void render(),
    onPickStation: (station) => navigate(resultHref(prefix, station.i, '/postos/', stationIDPattern)),
  });
  if (!finder) return;

  const say = (text: string, quiet = false): void => {
    status.textContent = text;
    status.className = quiet ? 'search-label' : '';
  };
  const setAddressCity = (city: string): void => {
    if (controls) controls.hidden = !city;
    if (hint) hint.hidden = Boolean(city);
    if (city === addressCity) return;
    addressCity = city;
    if (address) address.value = '';
    suggestion = '';
    if (suggest) suggest.hidden = true;
  };
  setAddressCity('');
  const reset = (): void => {
    setAddressCity('');
    view = null;
    if (head) head.hidden = true;
    if (showAll) showAll.hidden = true;
  };
  const syncClear = (): void => {
    if (clear) clear.hidden = !finder.query() && !finder.scope();
  };
  const loadPrices = async (): Promise<void> => {
    const code = fuel?.value ?? '';
    if (!code || code === priced) return;
    try {
      const shard = await store.prices(code);
      if (fuel?.value !== code) return;
      prices = new Map(shard.rows.map((row) => [row.i, row]));
      priced = code;
      unit = shard.unit;
    } catch {
      // Without the price file the stations are still listed.
      prices = new Map();
      priced = '';
    }
  };

  const paint = (): void => {
    if (!view) return;
    const { cap, scope, query } = view;
    const filter = scope?.kind === 'city' ? address?.value.trim() ?? '' : '';
    const result = matchAddresses(view.matches, filter);
    const matches = result.matches;
    suggestion = result.suggestion;
    if (suggest) {
      suggest.hidden = !suggestion;
      suggest.textContent = suggestion
        ? searchText(locale, 'addressSuggestion', 'Buscar por “{address}”', { address: suggestion })
        : '';
    }
    const sorted = sortByPrice(matches, prices, order?.value ?? 'name');
    const shown = sorted.slice(0, showAll && !expanded ? Math.min(INITIAL_RESULTS, cap) : cap);
    const names = new Map<string, number>();
    for (const station of shown) names.set(station.n, (names.get(station.n) ?? 0) + 1);
    results.replaceChildren(...shown.map((station) => stationItem(doc, station, {
      locale, prefix,
      price: priced ? { row: prices.get(station.i), unit } : undefined,
      inCity: scope?.kind === 'city', showCNPJ: isCNPJQuery(query), showAddress: Boolean(filter) || (names.get(station.n) ?? 0) > 1,
    })));
    const total = matches.length;
    const number = (value: number): string => locale?.number(value) ?? String(value);
    const area = searchArea(locale, scope);
    if (head) head.hidden = total === 0;
    if (showAll) {
      showAll.hidden = shown.length >= Math.min(total, cap);
      showAll.textContent = searchText(locale, 'showAll', 'Ver os {count} postos', { count: number(Math.min(total, cap)) });
      const arrow = doc.createElement('span');
      arrow.className = 'ico ico-arrow';
      arrow.setAttribute('aria-hidden', 'true');
      showAll.append(arrow);
    }
    if (total === 0) {
      const empty = doc.createElement('li');
      empty.textContent = filter
        ? searchText(locale, 'addressEmpty', 'Nenhum posto encontrado com esse endereço. Confira o número ou tente só o nome da rua.')
        : searchText(locale, 'emptyItem', 'Nenhum posto encontrado.');
      results.append(empty);
      say(filter ? [empty.textContent, suggest?.textContent].filter(Boolean).join(' ')
        : searchText(locale, 'empty', 'Nenhum posto encontrado {area}.', { area }), Boolean(head));
      return;
    }
    if (heading) {
      heading.textContent = scope
        ? searchText(locale, 'title', 'Postos em {place}', { place: scope.label })
        : searchText(locale, 'titleSearch', 'Resultados para “{query}”', { query: query.trim() });
    }
    if (counter) {
      counter.textContent = priced
        ? searchText(locale, 'inSample', '{count} na amostra', { count: number(matches.filter((station) => prices.has(station.i)).length) })
        : '';
    }
    if (total > cap) {
      say(searchText(locale, 'some', 'Mostrando {shown} de {total} postos {area}. Refine pelo nome ou CNPJ.',
        { shown: number(shown.length), total: number(total), area }));
    } else {
      say(searchText(locale, total === 1 ? 'one' : 'many',
        '{total} ' + plural(total, 'posto encontrado', 'postos encontrados') + ' {area}.', { total: number(total), area }), Boolean(head));
    }
  };

  const show = async (id: number, matches: SearchStation[], cap: number, scope: SearchScope | null, query: string): Promise<void> => {
    if (fuel?.value && fuel.value !== priced) {
      await loadPrices();
      if (id !== ticket) return;
    }
    setAddressCity(scope?.kind === 'city' ? scope.code : '');
    view = { matches, cap, scope, query };
    expanded = false;
    paint();
  };

  const render = async (): Promise<void> => {
    const id = ++ticket;
    const scope = finder.scope();
    const query = finder.query();
    if (addressCity && (scope?.kind !== 'city' || scope.code !== addressCity)) reset();
    syncClear();
    try {
      if (scope && scope.kind === 'city') {
        say(searchText(locale, 'loading', 'Carregando postos de {place}...', { place: scope.label }));
        const shard = await store.city(scope.code);
        if (id !== ticket) return;
        // Apply both filters to the full city before sorting by price or limiting the list.
        const all = shard.stations.filter((station) => inScope(station, scope) &&
          matchesStation(station.n, station.s, station.c, query));
        all.sort((a, b) => stationNameOrder.compare(a.n, b.n) || a.i.localeCompare(b.i));
        await show(id, all, MAX_TABLE_ROWS, scope, query);
        return;
      }
      if (scope && scope.kind === 'uf' && searchTokens(query).length === 0 && !isCNPJQuery(query)) {
        const index = await store.index();
        if (id !== ticket) return;
        const cities = index.municipalities.filter((city) => city.u === scope.uf).sort((a, b) => b.k - a.k).slice(0, 24);
        reset();
        results.replaceChildren(...cities.map((city) => {
          const item = doc.createElement('li');
          const button = doc.createElement('button');
          button.type = 'button';
          button.className = 'link-button';
          button.textContent = `${city.n} — ${locale?.stations(city.k) ?? `${city.k} ${plural(city.k, 'posto', 'postos')}`}`;
          button.addEventListener('click', () => {
            finder.setScope({ kind: 'city', code: city.m, uf: city.u, label: `${city.n}/${city.u}` });
            void render();
          });
          item.append(button);
          return item;
        }));
        say(searchText(locale, 'pickCity', 'Escolha uma cidade de {place} ou digite o nome do posto.', { place: scope.label }));
        return;
      }
      if (scope && scope.kind === 'uf') {
        say(searchText(locale, 'loading', 'Carregando postos de {place}...', { place: scope.label }));
        const shard = await store.uf(scope.uf);
        if (id !== ticket) return;
        const all = filterStations(shard.stations, query, null, shard.stations.length || 1);
        await show(id, all, MAX_RESULTS, scope, query);
        return;
      }
      if (normalizeSearchText(query).length === 0) {
        reset();
        results.replaceChildren();
        say(searchText(locale, 'enterQuery', 'Digite o nome do posto, parte do CNPJ, uma cidade ou um estado.'));
        return;
      }
      const index = await store.index();
      const key = prefixKeyFor(query, index);
      if (!key) {
        reset();
        results.replaceChildren();
        say(searchText(locale, 'shortQuery', 'Digite ao menos 3 letras de um termo do nome (ex.: Shell, Ipiranga) ou 3 dígitos do CNPJ, ou escolha uma cidade.'));
        return;
      }
      say(searchText(locale, 'searching', 'Buscando em todo o Brasil...'));
      const shard = await store.prefix(key);
      if (id !== ticket) return;
      const all = filterStations(shard.stations, query, null, shard.stations.length || 1);
      await show(id, all, MAX_RESULTS, null, query);
    } catch (error) {
      if (id !== ticket) return;
      if ((error as { name?: string }).name === 'AbortError') return;
      reset();
      results.replaceChildren();
      say(searchText(locale, 'unavailable', 'Índice de busca indisponível. Use a navegação por estado abaixo.'));
    }
  };

  address?.addEventListener('input', () => {
    expanded = false;
    paint();
  });
  suggest?.addEventListener('click', () => {
    if (!address || !addressCity || !suggestion) return;
    address.value = suggestion;
    expanded = false;
    paint();
    address.focus();
  });

  form.addEventListener('submit', (event: Event) => {
    event.preventDefault();
    void render();
  });
  form.addEventListener('input', syncClear);
  clear?.addEventListener('click', () => {
    ticket++;
    finder.setScope(null);
    finder.setQuery('');
    finder.dismiss();
    reset();
    results.replaceChildren();
    say('');
    syncClear();
    form.querySelector<HTMLInputElement>('[data-finder-input]')?.focus();
  });
  fuel?.addEventListener('change', () => {
    const selected = view;
    void loadPrices().then(() => { if (view === selected) paint(); });
  });
  order?.addEventListener('change', paint);
  showAll?.addEventListener('click', () => {
    expanded = true;
    paint();
  });

  const search = runtime.search ?? (typeof location === 'undefined' ? '' : location.search);
  const handoff = readSearchHandoff(search);
  const params = new URLSearchParams(search);
  const city = params.get('m') ?? '';
  if (handoff) {
    finder.setScope({ kind: 'uf', uf: handoff.uf, label: `${UF_NAMES[handoff.uf]} (${handoff.uf})` });
    finder.setQuery(handoff.query);
    void render();
  } else if (/^\d{7}$/.test(city)) {
    void store.index().then((index) => {
      const match = index.municipalities.find((item) => item.m === city);
      if (!match) return;
      finder.setScope({ kind: 'city', code: match.m, uf: match.u, label: `${match.n}/${match.u}` });
      finder.setQuery((params.get('q') ?? '').slice(0, MAX_QUERY));
      void render();
    }, () => undefined);
  } else if (params.get('q')) {
    finder.setQuery((params.get('q') ?? '').slice(0, MAX_QUERY));
    void render();
  }
}

function cell(doc: Document, text: string, className = ''): HTMLElement {
  const td = doc.createElement('td');
  td.textContent = text;
  if (className) td.className = className;
  return td;
}

function interpolate(template: string, fields: Record<string, string>): string {
  return template.replace(/\{([a-z]+)\}/g, (match, key: string) => fields[key] ?? match);
}

function portalSearchLocale(section: HTMLElement): PortalSearchLocale | undefined {
  const code = section.dataset.locale;
  if (code !== 'en' && code !== 'es') return;
  const messages = section.dataset.portalCopy;
  if (!messages) return;
  const copy = JSON.parse(messages) as Record<string, string>;
  const numbers = new Intl.NumberFormat(code);
  const amount = new Intl.NumberFormat(code, { minimumFractionDigits: 2, maximumFractionDigits: 3 });
  return {
    code, copy,
    number: (count) => numbers.format(count),
    stations: (count) => `${numbers.format(count)} ${count === 1 ? copy.station : copy.stations}`,
    price: (milli) => 'R$ ' + amount.format(milli / 1000),
  };
}

const englishCollectionDate = new Intl.DateTimeFormat('en', {
  year: 'numeric', month: 'short', day: 'numeric', timeZone: 'UTC',
});

function localizedCollectionDate(value: string | undefined, locale: PortalSearchLocale | undefined): string {
  const date = formatDateBR(value);
  if (locale?.code !== 'en' || !date) return date;
  const instant = new Date(value + 'T00:00:00Z');
  return Number.isNaN(instant.getTime()) ? '' : englishCollectionDate.format(instant);
}

function priceStatus(
  locale: PortalSearchLocale,
  fuel: string,
  unit: string,
  count: number,
  descending: boolean,
  scope: SearchScope | null,
): string {
  const copy = locale.copy;
  const area = scope ? interpolate(copy.area, { place: scope.label }) : copy.country;
  if (count === 0) return interpolate(copy.empty, { fuel, area });
  const limit = count > MAX_TABLE_ROWS ? interpolate(copy.limit, { count: String(MAX_TABLE_ROWS) }) : '';
  return interpolate(copy.results, {
    fuel, unit, area, limit, count: locale.stations(count),
    order: descending ? copy.descending : copy.ascending,
  });
}

function setupPrices(section: HTMLElement, doc: Document, store: SearchStore): void {
  const fuel = section.querySelector<HTMLSelectElement>('[data-prices-fuel]');
  const order = section.querySelector<HTMLSelectElement>('[data-prices-order]');
  const status = section.querySelector<HTMLElement>('[data-prices-status]');
  const table = section.querySelector<HTMLElement>('[data-prices-table]');
  const body = section.querySelector<HTMLElement>('[data-prices-body]');
  if (!fuel || !order || !status || !table || !body) return;
  const results = section.querySelector<HTMLElement>('[data-prices-results]');
  const showRows = (available: boolean): void => {
    table.hidden = !available;
    section.dataset.pricesState = available ? 'ready' : 'empty';
    if (results) {
      results.tabIndex = available ? 0 : -1;
      results.scrollTop = 0;
    }
  };
  let ticket = 0;
  const locale = portalSearchLocale(section);
  const uf = section.dataset.uf;
  const fixedArea: SearchScope | null = uf && VALID_UFS.has(uf) ? { kind: 'uf', uf, label: UF_NAMES[uf] } : null;
  const finder = setupFinder(section, doc, store, { stations: false, locale, fixedArea, onChange: () => void render() });
  if (!finder) return;

  const render = async (): Promise<void> => {
    const id = ++ticket;
    if (!fuel.value) return;
    section.dataset.pricesState = 'loading';
    status.textContent = locale?.copy.loading ?? 'Carregando preços...';
    try {
      const shard = await store.prices(fuel.value);
      if (id !== ticket) return;
      const descending = order.value === 'desc';
      const rows = filterPrices(shard.rows, finder.query(), finder.scope() ?? fixedArea, descending ? 'desc' : 'asc');
      body.replaceChildren(...rows.slice(0, MAX_TABLE_ROWS).map((row) => {
        const tr = doc.createElement('tr');
        const name = doc.createElement('td');
        const link = doc.createElement('a');
        link.href = resultHref(locale ? section.dataset.stationPrefix : undefined, row.i, '/postos/', stationIDPattern);
        link.textContent = row.n;
        name.append(link);
        appendLegalName(doc, name, row.n, row.ln);
        appendFrequency(doc, name, link.href, row.lowWeeks, locale);
        tr.append(name, cell(doc, place(row) || '—'), cell(doc, locale?.price(row.v) ?? formatMilliBRL(row.v), 'num'), cell(doc, localizedCollectionDate(row.d, locale) || '—'));
        return tr;
      }));
      showRows(rows.length > 0);
      if (locale) {
        const option = fuel.selectedOptions.item(0);
        const label = option?.dataset.fuelLabel ?? shard.label;
        const unit = option?.dataset.fuelUnit ?? unitLabel(shard.unit);
        status.textContent = priceStatus(locale, label, unit, rows.length, descending, finder.scope() ?? fixedArea);
        return;
      }
      const where = finder.scope() ? ` em ${finder.scope()?.label}` : fixedArea ? ' ' + (section.dataset.place ?? 'em ' + fixedArea.uf) : ' no Brasil';
      status.textContent = rows.length === 0
        ? `Nenhum preço de ${shard.label} encontrado${where}.`
        : `${shard.label} por ${unitLabel(shard.unit)}${where}: ${rows.length} ${plural(rows.length, 'posto', 'postos')}, ${order.value === 'desc' ? 'maior' : 'menor'} preço primeiro${rows.length > MAX_TABLE_ROWS ? ` (mostrando ${MAX_TABLE_ROWS})` : ''}.`;
    } catch {
      if (id !== ticket) return;
      showRows(false);
      status.textContent = locale?.copy.unavailable ?? 'Preços indisponíveis nesta publicação.';
    }
  };
  if (fixedArea) section.addEventListener('pick-city', (event) => {
    const city = (event as CustomEvent<SearchScope>).detail;
    if (!fixedArea || city?.kind !== 'city' || city.uf !== fixedArea.uf) return;
    finder.dismiss();
    finder.setQuery('');
    finder.setScope(city);
    void render();
  });
  fuel.addEventListener('change', () => void render());
  order.addEventListener('change', () => void render());
  void render();
}

// The short table, static directory and record page refer to the same export.
function enforcementRow(doc: Document, row: FiscalRow): HTMLTableRowElement {
  const tr = doc.createElement('tr');
  const text = <K extends keyof HTMLElementTagNameMap>(tag: K, value: string, css = '') => {
    const entry = doc.createElement(tag);
    entry.className = css;
    entry.textContent = value;
    return entry;
  };
  const linked = row.i && row.n;
  const company = text('td', '', 'company');
  const link = text('a', linked || formatCNPJ(row.c));
  link.href = resultHref(undefined, row.r, '/fiscalizacao/registro/', recordIDPattern);
  company.append(link);
  if (linked && row.ln && row.ln !== row.n) company.append(text('small', row.ln, 'legal'));
  company.append(text('small', linked ? [formatCNPJ(row.c), place(row)].filter(Boolean).join(' · ') : 'Sem vínculo de posto'));
  const situation = text('td', '', 'situation');
  situation.append(text('span', row.st, 'phase'), text('small', 'Processo ' + (row.p || '—')));
  const due = text('td', row.due || '—', 'due');
  due.dataset.label = 'Vencimento';
  const cost = text('td', row.a || '—', 'num cost');
  cost.dataset.label = 'Valor da multa';
  const go = text('td', '', 'go');
  go.append(text('span', '›'));
  go.setAttribute('aria-hidden', 'true');
  tr.append(company, situation, due, cost, go);
  tr.addEventListener('click', event => {
    if (!(event.target as Element).closest('a') && !doc.getSelection()?.toString()) link.click();
  });
  return tr;
}

function setupFiscal(section: HTMLElement, doc: Document, store: SearchStore, runtime: SearchRuntime): void {
  const status = section.querySelector<HTMLElement>('[data-fiscal-status]');
  const results = section.querySelector<HTMLElement>('[data-fiscal-results]');
  const state = section.querySelector<HTMLSelectElement>('[data-fiscal-state]');
  const city = section.querySelector<HTMLSelectElement>('[data-fiscal-city]');
  const clear = section.querySelector<HTMLButtonElement>('[data-fiscal-clear]');
  const more = section.querySelector<HTMLButtonElement>('[data-fiscal-more]');
  const directory = doc.querySelector<HTMLElement>('[data-fiscal-directory]');
  const table = section.querySelector<HTMLElement>('#record-view');
  const filters = section.querySelector<HTMLElement>('#record-tools');
  const phase = section.querySelector<HTMLSelectElement>('#status-filter');
  const prev = section.querySelector<HTMLButtonElement>('#prev');
  const next = section.querySelector<HTMLButtonElement>('#next');
  let page = 0;
  let pages = 1;
  const perPage = 10;
  if (!status || !results) return;
  let ticket = 0;
  let visible = MAX_TABLE_ROWS;
  let selection = '';
  let index: SearchIndex | null = null;
  let interacted = false;
  const locale = portalSearchLocale(section);
  const prefix = locale ? section.dataset.recordPrefix : undefined;
  const finder = setupFinder(section, doc, store, { stations: false, locale, onChange: () => { interacted = true; void render(); } });
  if (!finder) return;

  const option = (value: string, label: string): HTMLOptionElement => {
    const node = doc.createElement('option'); node.value = value; node.textContent = label; return node;
  };
  const syncPlaces = (): void => {
    if (!state || !city || !index) return;
    const scope = finder.scope();
    state.value = scope?.uf ?? '';
    const cities = index.municipalities.filter((row) => row.u === state.value)
      .sort((a,b) => a.n.localeCompare(b.n,'pt-BR'));
    city.replaceChildren(option('', state.value
      ? searchText(locale, 'allCities', 'Todas as cidades')
      : searchText(locale, 'selectState', 'Selecione um estado primeiro')),
      ...cities.map((row) => option(row.m, row.n)));
    city.disabled = !state.value;
    city.value = scope?.kind === 'city' ? scope.code : '';
  };
  const render = async (): Promise<void> => {
    const id = ++ticket;
    const scope = finder.scope();
    const query = finder.query();
    const key = JSON.stringify([scope,query,phase?.value]);
    if (selection !== key) { page = 0; visible = MAX_TABLE_ROWS; selection = key; }
    syncPlaces();
    results.replaceChildren();
    if (more) more.hidden = true;
    status.textContent = searchText(locale, 'loading', 'Carregando registros...');
    try {
      const shard = await store.fiscal();
      if (id !== ticket) return;
      const rows = filterFiscal(shard.records, query, scope);
      if (table && filters && phase && prev && next) {
        if (phase.options.length === 1) {
          const types = [...new Set(shard.records.map(row => row.st))].sort((a, b) => a.localeCompare(b, 'pt-BR'));
          phase.append(...types.map(label => option(label, label)));
        }
        const filtered = phase.value ? rows.filter(row => row.st === phase.value) : rows;
        const total = filtered.length;
        pages = Math.ceil(total / perPage);
        page = Math.max(0, Math.min(page, pages - 1));
        const start = page * perPage;
        const subset = filtered.slice(start, start + perPage);
        results.replaceChildren(...subset.map(row => enforcementRow(doc, row)));
        table.querySelector<HTMLElement>('.table-frame')!.hidden = !total;
        table.querySelector<HTMLElement>('.empty-records')!.hidden = Boolean(total);
        table.querySelector<HTMLElement>('.pager')!.hidden = pages <= 1;
        table.querySelector<HTMLElement>('#page-number')!.textContent = `Página ${page + 1} de ${pages}`;
        prev.disabled = !page;
        next.disabled = page + 1 >= pages;
        const interval = total > perPage ? `Exibindo ${start + 1} a ${start + subset.length} de ` : '';
        status.textContent = interval + total.toLocaleString('pt-BR') + (total === 1 ? ' registro' : ' registros') +
          (scope ? ' com vínculo confirmado em ' + scope.label : '') + '.';
        if (clear) clear.disabled = !query && !scope && !phase.value;
        table.hidden = filters.hidden = false;
        if (directory) directory.hidden = true;
        return;
      }
      if (directory) directory.hidden = true;
      results.replaceChildren(...rows.slice(0, visible).map((row) => {
        const item = doc.createElement('li');
        const link = doc.createElement('a');
        link.href = resultHref(prefix, row.r, '/fiscalizacao/registro/', recordIDPattern);
        link.textContent = row.n || formatCNPJ(row.c);
        item.append(link);
        appendLegalName(doc,item,row.n ?? '',row.ln);
        const meta = doc.createElement('span');
        meta.className = 'muted row-meta';
        const statusLabel = locale?.copy['status.' + row.st.trim().toLowerCase()];
        const publishedStatus = statusLabel && statusLabel !== row.st ? `${statusLabel} (${row.st})` : row.st;
        const isoDate = row.d?.replace(/^(\d{2})\/(\d{2})\/(\d{4})$/, '$3-$2-$1');
        const parts = [publishedStatus, row.a, localizedCollectionDate(isoDate, locale) || row.d, place(row),
          row.n ? formatCNPJ(row.c) : searchText(locale, 'noStation', 'sem posto vinculado')];
        meta.textContent = parts.filter(Boolean).join(' · ');
        item.append(meta);
        return item;
      }));
      if (rows.length === 0) {
        const empty = doc.createElement('li');
        empty.textContent = searchText(locale, 'empty', 'Nenhum registro encontrado neste recorte. Ausência de registro não é certidão negativa.');
        results.append(empty);
      }
      if (more) more.hidden = rows.length <= visible;
      const area = searchArea(locale, scope);
      const limit = rows.length > visible
        ? searchText(locale, 'limit', ' (mostrando {count})', { count: locale?.number(visible) ?? String(visible) })
        : '';
      const note = scope ? ' ' + searchText(locale, 'safeLinks', 'A localização considera apenas vínculos seguros com postos.') : '';
      status.textContent = searchText(locale, rows.length === 1 ? 'one' : 'many',
        '{count} ' + plural(rows.length, 'registro encontrado', 'registros encontrados') + ' {area}{limit}.',
        { count: locale?.number(rows.length) ?? String(rows.length), area, limit }) + note;
    } catch {
      if (id !== ticket) return;
      results.replaceChildren();
      if (directory) directory.hidden = false;
      if (table) table.hidden = true;
      if (filters) filters.hidden = true;
      status.textContent = searchText(locale, 'unavailable', 'Busca de registros indisponível nesta publicação. A lista paginada abaixo continua disponível.');
    }
  };
  const turn = (delta: number) => {
    page = Math.max(0, Math.min(pages - 1, page + delta));
    void render();
    filters?.scrollIntoView({ block: 'start' });
    phase?.focus({ preventScroll: true });
  };
  prev?.addEventListener('click', () => turn(-1));
  next?.addEventListener('click', () => turn(1));
  phase?.addEventListener('change', () => { interacted = true; void render(); });
  section.querySelector<HTMLElement>('[data-fiscal-form]')?.addEventListener('submit', (event: Event) => {
    event.preventDefault();
    finder.dismiss();
    interacted = true;
    page = 0;
    void render();
  });
  state?.addEventListener('change', () => {
    interacted = true;
    finder.setScope(VALID_UFS.has(state.value) ? {kind:'uf',uf:state.value,label:`${UF_NAMES[state.value]} (${state.value})`} : null);
    void render();
  });
  city?.addEventListener('change', () => {
    interacted = true;
    const match = index?.municipalities.find((row) => row.m === city.value && row.u === state?.value);
    if (match) finder.setScope({kind:'city',code:match.m,uf:match.u,label:`${match.n}/${match.u}`});
    else finder.setScope(state && VALID_UFS.has(state.value) ? {kind:'uf',uf:state.value,label:`${UF_NAMES[state.value]} (${state.value})`} : null);
    void render();
  });
  clear?.addEventListener('click', () => {
    interacted = true;
    finder.dismiss();
    finder.setScope(null);
    finder.setQuery('');
    if (phase) phase.value = '';
    void render();
    section.querySelector<HTMLInputElement>('#fiscal-q')?.focus({ preventScroll: true });
  });
  more?.addEventListener('click', () => { visible += MAX_TABLE_ROWS; void render(); });
  if (state) state.disabled = true;
  if (city) city.disabled = true;
  void store.index().then((loaded) => {
    index = loaded;
    if (state) {
      state.replaceChildren(option('', searchText(locale, 'allStates', 'Todos os estados')), ...Object.entries(UF_NAMES)
        .sort((a,b) => a[1].localeCompare(b[1],'pt-BR')).map(([uf,name]) => option(uf,`${name} (${uf})`)));
      state.disabled = false;
    }
    const params = new URLSearchParams(runtime.search ?? (typeof location === 'undefined' ? '' : location.search));
    if (!interacted) {
    const match = index.municipalities.find((row) => row.m === params.get('m'));
    if (match) finder.setScope({kind:'city',code:match.m,uf:match.u,label:`${match.n}/${match.u}`});
    else {
      const uf = params.get('uf')?.toUpperCase() ?? '';
      if (VALID_UFS.has(uf)) finder.setScope({kind:'uf',uf,label:`${UF_NAMES[uf]} (${uf})`});
    }
    finder.setQuery(params.get('q') ?? '');
    }
    void render();
  }, () => { void render(); });
}

/** Keeps the current section of the portal navigation in view on narrow screens. */
function revealCurrentSection(doc: Document): void {
  const rail = doc.querySelector<HTMLElement>('.portal-nav-inner');
  const current = rail?.querySelector<HTMLElement>('[aria-current="page"]');
  if (!rail || !current || rail.scrollWidth <= rail.clientWidth) return;
  const offset = current.getBoundingClientRect().left - rail.getBoundingClientRect().left;
  rail.scrollLeft += offset - (rail.clientWidth - current.offsetWidth) / 2;
}

/** A table row with a destination opens it, like the link inside it. */
function setupRowsAndPickers(doc: Document, navigate: (href: string) => void): void {
  doc.addEventListener('click', (event: Event) => {
    const target = event.target as Element | null;
    if (!target?.closest) return;
    for (const picker of Array.from(doc.querySelectorAll<HTMLDetailsElement>('details.picker[open]'))) {
      if (!picker.contains(target)) picker.open = false;
    }
    const href = target.closest('tr[data-href]')?.getAttribute('data-href');
    if (!href || !/^\/(?!\/)/.test(href) || target.closest('a, button, input, select, summary')) return;
    if (doc.defaultView?.getSelection()?.toString()) return;
    navigate(href);
  });
  doc.addEventListener('keydown', (event: Event) => {
    if ((event as KeyboardEvent).key !== 'Escape') return;
    const picker = doc.querySelector<HTMLDetailsElement>('details.picker[open]');
    if (!picker) return;
    picker.open = false;
    picker.querySelector('summary')?.focus();
  });
}

/** The methodology index folds on phones and marks the section being read. */
function setupDocIndex(doc: Document): void {
  const index = doc.querySelector<HTMLDetailsElement>('[data-doc-index]');
  const view = doc.defaultView;
  if (!index || !view) return;
  const narrow = view.matchMedia('(max-width: 59.999rem)');
  const links = Array.from(index.querySelectorAll<HTMLAnchorElement>('a[href^="#"]'));
  const sections = links.map((link) => doc.getElementById(link.hash.slice(1)));
  if (narrow.matches) index.open = false;
  narrow.addEventListener('change', () => { index.open = !narrow.matches; });
  let pending = false;
  const mark = (): void => {
    pending = false;
    const atEnd = view.innerHeight + view.scrollY >= doc.documentElement.scrollHeight - 2;
    let current = 0;
    sections.forEach((section, i) => {
      if (section && (section.getBoundingClientRect().top <= 140 || (atEnd && i === sections.length - 1))) current = i;
    });
    links.forEach((link, i) => {
      if (i === current) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    });
  };
  view.addEventListener('scroll', () => {
    if (pending) return;
    pending = true;
    view.requestAnimationFrame(mark);
  }, { passive: true });
  links.forEach((link) => link.addEventListener('click', () => { if (narrow.matches) index.open = false; }));
  mark();
}

interface ForumEntry { title: string; href: string; meta: string; text: string }

/** Every token of the query, ignoring case and accents. */
export function matchForum<T extends ForumEntry>(entries: T[], query: string): T[] {
  const tokens = searchTokens(query);
  return entries.filter((entry) => tokens.every((token) => entry.text.includes(token)));
}

/** A title, its topic and its publication date stay together when filtering. */
interface Story extends ForumEntry { topic: string; el: HTMLLIElement }
type OlderStory = {
  Title: string; Language: string; Href: string; Topic: string; TopicLabel: string; Date: string;
  Image?: {Src: string; Srcset: string; Alt: string} | null;
};

function setupSections(doc: Document, label: string, icon: Element): void {
  const trail = doc.querySelector('.crumb-row');
  const nav = doc.querySelector('.portal-nav');
  const section = doc.createElement('details');
  if (trail && nav) {
    section.className = 'section-switch';
    const summary = doc.createElement('summary');
    summary.textContent = label;
    summary.append(icon.cloneNode(true));
    const links = nav.cloneNode(true) as HTMLElement;
    links.removeAttribute('id');
    section.append(summary, links);
    trail.append(section);
    doc.addEventListener('click', event => { if (!section.contains(event.target as Node)) section.open = false; });
  }
  doc.addEventListener('keydown', event => {
    if (event.key === 'Escape' && section.open) {
      section.open = false;
      section.querySelector('summary')?.focus();
    }
  });
}

function setupForumSearch(doc: Document, fetcher: typeof fetch): void {
  const root = doc.querySelector<HTMLElement>('[data-portal-forum]');
  if (!root) return;
  const get = <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!;
  const query = get<HTMLInputElement>('#find');
  const category = get<HTMLSelectElement>('#category');
  const order = get<HTMLSelectElement>('#order');
  const feed = get<HTMLUListElement>('#feed');
  const heading = get('#list-title');
  const expand = get<HTMLButtonElement>('#expand');
  const reset = get<HTMLButtonElement>('#reset-all');
  const clear = get<HTMLButtonElement>('#clear-query');
  const links = [...root.querySelectorAll<HTMLAnchorElement>('a[data-category]')];
  const initial = heading.textContent;
  const more = expand.firstChild!.textContent;
  const stories: Story[] = [];
  const known = new Set<string>();
  const add = (el: HTMLLIElement) => {
    const href = el.querySelector('a')!.getAttribute('href')!;
    if (known.has(href)) return;
    known.add(href);
    const title = el.querySelector('h3')!.textContent ?? '';
    const meta = el.querySelector('.story-meta')!.textContent ?? '';
    const text = normalizeSearchText(`${title} ${meta}`);
    stories.push({ el, title, href, meta, text, topic: el.dataset.cat! });
  };
  feed.querySelectorAll<HTMLLIElement>('li').forEach(add);
  if (!stories.length) return;

  // Archive files contain only previously published public rows from this build.
  // Reconstruct older results with DOM properties, never markup from the network.
  const append = (record: OlderStory) => {
    const topic = links.find(link => link.dataset.category === record.Topic);
    const categoryURL = topic?.getAttribute('href');
    if (!categoryURL || !record.Href.startsWith(categoryURL) || !/^\/(?!\/)[^\\?#]*\/$/.test(record.Href)
        || record.Href.includes('..') || !record.Title || !record.Date) throw new Error('Invalid publication');
    const el = stories[0].el.cloneNode(true) as HTMLLIElement;
    el.dataset.cat = record.Topic;
    const link = el.querySelector('a')!;
    link.href = record.Href;
    el.querySelector('.story-meta span')!.textContent = record.TopicLabel;
    el.querySelector('time')!.textContent = record.Date;
    const title = el.querySelector('h3')!;
    title.textContent = record.Title;
    title.lang = record.Language;
    const image = el.querySelector('img');
    if (image) {
      const photo = record.Image;
      const valid = (url: string) => /^\/assets\/art\/[\w-]+\.[a-f0-9]{8}\.webp$/.test(url);
      if (photo && valid(photo.Src) && photo.Srcset.split(', ').every(part => valid(part.split(' ')[0]))) {
        image.srcset = photo.Srcset;
        image.src = photo.Src;
        image.alt = photo.Alt;
      } else image.remove();
    }
    add(el);
  };
  let expanded = false;
  let visible = 30;
  const render = () => {
    const term = query.value.trim();
    const active = category.value;
    const filtering = Boolean(term) || active !== 'all';
    const latest = !filtering && order.value === 'new';
    const matches = matchForum(stories, term).filter(s => (!latest || s !== stories[0]) && (active === 'all' || s.topic === active));
    if (order.value === 'old') matches.reverse();
    get('#cover').hidden = !latest;
    clear.hidden = !query.value;
    get('kbd').hidden = !clear.hidden;
    get('.journal-pickers').classList.toggle('specific', active !== 'all');
    for (const link of links) {
      if (link.dataset.category === active) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
    heading.textContent = term ? root.dataset.search! : active !== 'all' ? category.selectedOptions[0].textContent
      : latest ? initial : root.dataset.all!;
    get('.journal-feedback').hidden = !filtering;
    get('#found').textContent = `${matches.length} ${matches.length === 1 ? root.dataset.one : root.dataset.many}`;
    get('.empty').hidden = Boolean(matches.length) || (latest && stories.length === 1);
    feed.hidden = !matches.length;
    const limit = latest && !expanded ? 3 : visible;
    const rows = matches.slice(0, limit).map(s => { s.el.hidden = false; return s.el; });
    feed.replaceChildren(...rows);
    const hasMore = matches.length > limit || pending.length > 0;
    expand.hidden = !hasMore && !expanded;
    expand.firstChild!.textContent = hasMore ? more : root.dataset.less! + ' ';
    expand.setAttribute('aria-expanded', String(expanded));
  };
  const pending = root.dataset.chunks?.split(' ').filter(Boolean) ?? [];
  let loading: Promise<void> | undefined;
  const load = () => {
    if (loading || !pending.length) return;
    loading = (async () => {
      try {
        while (pending.length) {
          const url = pending[0];
          if (!/^\/(?:forum|en\/forum|es\/foro)\/archive-[a-f0-9]{16}\.json$/.test(url)) throw new Error('Invalid archive');
          const response = await fetcher(url, { credentials: 'omit', redirect: 'error' });
          if (!response.ok) throw new Error('Unavailable');
          const batch: OlderStory[] = await response.json();
          if (!Array.isArray(batch) || batch.length > 100) throw new Error('Invalid archive');
          batch.forEach(append);
          pending.shift();
        }
        get('[data-archive-status]').textContent = '';
      } catch {
        get('[data-archive-status]').textContent = root.dataset.partial!;
      } finally {
        loading = undefined;
        render();
      }
    })();
  };
  const update = () => { expanded = false; visible = 30; render(); load(); };
  query.addEventListener('input', update);
  order.addEventListener('change', update);
  category.addEventListener('change', update);
  clear.addEventListener('click', () => { query.value = ''; update(); query.focus(); });
  reset.addEventListener('click', () => { query.value = ''; category.value = 'all'; order.value = 'new'; update(); query.focus(); });
  links.forEach(link => link.addEventListener('click', event => {
    if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    category.value = link.dataset.category!;
    update();
  }));
  expand.addEventListener('click', () => {
    if (expand.firstChild!.textContent === more) {
      if (expanded || query.value.trim() || category.value !== 'all' || order.value !== 'new') visible += 30;
      expanded = true;
      load();
    } else {
      expanded = false;
      visible = 30;
      get('#publicacoes').scrollIntoView();
    }
    render();
  });
  setupSections(doc, root.dataset.sections!, get('.journal-sort svg:last-child'));
  doc.addEventListener('keydown', event => {
    if (event.key !== '/' || event.altKey || event.ctrlKey || event.metaKey ||
        (event.target as Element)?.closest?.('input,textarea,select,[contenteditable]')) return;
    event.preventDefault();
    query.focus();
  });
  get('.journal-find').hidden = false;
  get('.journal-pickers').hidden = false;
  root.classList.add('journal-ready');
  render();
}


/** Behaviour of the section pages that is not a search over data files. */
// The share button ships hidden: without this script there is nothing it can
// do. "Copied" is only said after the clipboard accepted the link.
function setupPostShare(doc: Document, target: ShareTarget | undefined): void {
  const button = doc.querySelector<HTMLButtonElement>('[data-post-share]');
  const status = doc.querySelector<HTMLElement>('[data-post-share-status]');
  if (!button || !status || !target || (!target.share && !target.clipboard)) return;
  button.hidden = false;
  button.addEventListener('click', async () => {
    const view = doc.defaultView;
    const url = button.dataset.url || (view ? `${view.location.origin}${view.location.pathname}` : '');
    const { title = '', text = '' } = button.dataset;
    status.textContent = '';
    if (!url) return;
    if (target.share) {
      try {
        await target.share({ title, ...(text ? { text } : {}), url });
        return;
      } catch (error) {
        // Closing the share sheet is not a failure; anything else falls back.
        if ((error as Error | null)?.name === 'AbortError') return;
      }
    }
    try {
      await target.clipboard!.writeText(url);
      status.textContent = button.dataset.copied ?? '';
    } catch {
      status.textContent = button.dataset.failed ?? '';
    }
  });
}

// B-BR-SEO-72. Work in cents for budgets and thousandths for litre prices.
// No form, storage or request is involved in this comparison.
export function budgetCents(text: string): number | null {
  const match = /^(\d+)(?:[,.](\d{1,2}))?$/.exec(text.trim());
  if (!match) return null;
  const cents = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'));
  return cents > 0 && Number.isSafeInteger(cents * 10) ? cents : null;
}

export function budgetForLitres(prices: readonly number[], litres: number, cents: number) {
  const limit = Math.floor(cents * 10 / litres);
  let count = 0;
  while (count < prices.length && prices[count] <= limit) count++;
  return { limit, count };
}

function setupFuelBudget(doc: Document): void {
  const root = doc.querySelector<HTMLElement>('[data-fuel-budget]');
  if (!root) return;
  const prices = (root.dataset.fuelBudget ?? '').split(',').map(Number);
  const n = prices.length;
  const sum = prices.reduce((a, b) => a + b, 0);
  if (n < 10 || !Number.isSafeInteger(2 * sum + n) ||
      prices.some((price, i) => price <= 0 || !Number.isSafeInteger(price) ||
        !Number.isSafeInteger(price * 1000 + 9) || (i > 0 && price < prices[i - 1]))) return;
  const mean = Math.floor((2 * sum + n) / (2 * n));
  const limit = prices[n - 1 - Math.floor(n / 10)];
  const guide = doc.querySelector<HTMLElement>('[data-budget-guide]');
  const controls = root.querySelector<HTMLElement>('[data-budget-controls]');
  const litresInput = root.querySelector<HTMLInputElement>('[data-litres]');
  const amountInput = root.querySelector<HTMLInputElement>('[data-amount]');
  const examples = root.querySelector<HTMLElement>('[data-budget-examples]');
  const result = root.querySelector<HTMLElement>('[data-budget-check]');
  const error = root.querySelector<HTMLElement>('[data-budget-error]');
  const volume = root.querySelector<HTMLElement>('[data-volume]');
  const meanCost = root.querySelector<HTMLElement>('[data-mean-cost]');
  const meanCount = root.querySelector<HTMLElement>('[data-mean-count]');
  const limitCost = root.querySelector<HTMLElement>('[data-limit-cost]');
  const limitCount = root.querySelector<HTMLElement>('[data-limit-count]');
  if (!controls || !litresInput || !amountInput || !examples || !result || !error ||
      !volume || !meanCost || !meanCount || !limitCost || !limitCount) return;

  const coverage = (count: number): string => `${count} de ${n} postos`;
  const update = (): void => {
    const value = litresInput.value.trim();
    const litres = Number(value);
    const validVolume = /^\d+$/.test(value) && litres >= 1 && litres <= 1000;
    const amount = amountInput.value.trim();
    const cents = budgetCents(amount);
    const invalidAmount = amount !== '' && cents === null;
    litresInput.setAttribute('aria-invalid', String(!validVolume));
    amountInput.setAttribute('aria-invalid', String(invalidAmount));
    error.textContent = !validVolume ? 'Informe de 1 a 1.000 litros inteiros.'
      : invalidAmount ? 'Informe um valor positivo sem separador de milhar, como 250,50.' : '';
    error.hidden = !error.textContent;
    result.textContent = '';
    result.hidden = true;
    if (guide) {
      guide.hidden = true;
      guide.textContent = '';
    }
    examples.hidden = !validVolume;
    if (!validVolume) return;
    volume.textContent = litres + ' L';
    const show = (price: number, cost: HTMLElement, count: HTMLElement): void => {
      // A cent can also cover the next price for small volumes.
      const needed = Math.ceil(price * litres / 10);
      cost.textContent = formatMilliBRL(needed * 10).slice(0, -1);
      count.textContent = coverage(budgetForLitres(prices, litres, needed).count);
    };
    show(mean, meanCost, meanCount);
    show(limit, limitCost, limitCount);
    if (cents !== null) {
      const fit = budgetForLitres(prices, litres, cents);
      const threshold = formatMilliBRL(fit.limit) + '/L';
      result.textContent = `Para ${litres} L, seu orçamento cobria ${coverage(fit.count)} da amostra, até ${threshold}.`;
      if (guide) {
        guide.textContent = fit.count === 0
          ? `Nenhum preço da pesquisa cabia no orçamento para ${litres} L. Seu limite era ${threshold}.`
          : `Para ${litres} L, os preços de até ${threshold} cabiam no seu orçamento.`;
        guide.hidden = false;
      }
      result.hidden = false;
    }
  };
  litresInput.addEventListener('input', update);
  amountInput.addEventListener('input', update);
  update();
  controls.hidden = false;
}

export function setupPortalChrome(runtime: SearchRuntime = {}): void {
  const doc = runtime.document ?? (typeof document === 'undefined' ? undefined : document);
  if (!doc) return;
  const fetcher = runtime.fetch ?? (typeof fetch === 'undefined' ? undefined : fetch);
  revealCurrentSection(doc);
  setupFuelBudget(doc);
  setupRowsAndPickers(doc, runtime.navigate ?? ((href: string) => location.assign(href)));
  setupDocIndex(doc);
  setupPostShare(doc, runtime.share ?? (typeof navigator === 'undefined' ? undefined : (navigator as ShareTarget)));
  const lookup = doc.querySelector('main.lookup');
  if (lookup) {
    const icon = doc.createElement('span');
    icon.className = 'ico ico-chevron-down';
    icon.setAttribute('aria-hidden', 'true');
    setupSections(doc, 'Seções', icon);
  }
  if (fetcher) setupForumSearch(doc, fetcher);
}

/** Wires every search widget present on the page. */
export function setupPortalSearch(runtime: SearchRuntime = {}): void {
  const doc = runtime.document ?? (typeof document === 'undefined' ? undefined : document);
  if (!doc) return;
  const fetcher = runtime.fetch ?? (typeof fetch === 'undefined' ? undefined : fetch);
  if (!fetcher) return;
  const widgets: Array<[string, (root: HTMLElement, store: SearchStore) => void]> = [
    ['[data-portal-finder]', (root, store) => setupConsultar(root, doc, store, runtime)],
    ['[data-portal-prices]', (root, store) => setupPrices(root, doc, store)],
    ['[data-portal-fiscal]', (root, store) => setupFiscal(root, doc, store, runtime)],
  ];
  for (const [selector, setup] of widgets) {
    const root = doc.querySelector<HTMLElement>(selector);
    const release = root?.dataset.release ?? '';
    if (!root || !/^[A-Za-z0-9_-]{1,64}$/.test(release)) continue;
    setup(root, new SearchStore(root.dataset.shardBase || '/dados/busca/', release, fetcher));
  }
}

if (typeof document !== 'undefined') {
  const start = (): void => {
    setupPortalSearch();
    setupPortalChrome();
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
  } else {
    start();
  }
}
