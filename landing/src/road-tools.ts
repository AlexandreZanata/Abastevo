/**
 * Road-cost calculators (docs/product/road-costs.md): city-to-city distance
 * and tolls for the trip calculator, the freight floor and the official
 * consumption picker. Only the chosen route and freight options go to
 * /v1/road-costs; every typed value keeps working when that request fails.
 */

import { decimalText, fill, loadList, make, moneyText, plain, readRoadStrings, setupCombobox, within, type Combobox, type Dict, type Option, type RoadStrings } from './road-lib.js';
import { forgetVehicleEconomy, parseDecimal, setVehicleEconomy } from './tools.js';

export interface Toll {
  name: string;
  kind: string;
  road: string | null;
  uf: string | null;
  car: number | null;
  moto: number | null;
  axle: number | null;
  car_weekend?: number | null;
  moto_weekend?: number | null;
  axle_weekend?: number | null;
  price_status: string;
  by_distance: boolean;
}

export interface Trip {
  distance_m: number;
  duration_s: number;
  roads: string[];
  tolls: Toll[];
}

export type FreightCells = Record<string, Record<string, Record<string, [ccd: number, cc: number]>>>;
export interface FreightFloor { act: string; effective_from: string; tables: FreightCells }

export interface FreightInput {
  from?: string;
  to?: string;
  distanceKm?: number;
  axles: number;
  cargo: string;
  combination: boolean;
  highPerformance: boolean;
  emptyReturn: boolean;
  dieselPriceMilli?: number;
  dieselKmLTenths?: number;
}

export interface FreightResult {
  act: string;
  effective_from: string;
  table: string;
  axles: number;
  axles_used: number;
  distance_m: number;
  displacement: number;
  loading: number;
  empty_return: number;
  floor: number;
  toll: number;
  toll_unknown: number;
  toll_return?: number | null;
  toll_return_unknown?: number | null;
  total: number;
  trip: Trip | null;
}

// ---------------------------------------------------------------------------
// Rules (B-BR-ROAD-04 and 06), pure and in integer centavos.

/** Charge of one toll for a vehicle class, or null when nobody published it. */
export function tollCharge(toll: Toll, vehicle: string, weekend = false): number | null {
  const base = (key: 'car' | 'moto' | 'axle'): number | null => (weekend ? toll[`${key}_weekend`] : null) ?? toll[key] ?? null;
  const commercial = /^COMMERCIAL_([2-9])$/.exec(vehicle);
  if (commercial) {
    const axle = base('axle');
    return axle === null ? null : axle * Number(commercial[1]);
  }
  if (vehicle === 'MOTORCYCLE') return base('moto');
  const car = base('car');
  if (car === null || vehicle === 'CAR') return car;
  if (vehicle === 'CAR_TRAILER_3_AXLES') return Math.floor((car * 3 + 1) / 2);
  return vehicle === 'CAR_TRAILER_4_AXLES' ? car * 2 : null;
}

export interface TollSummary { total: number; weekend: number; priced: number; unknown: number; unconfirmed: number; byDistance: number; freeFlow: number }

export function summarizeTolls(tolls: readonly Toll[], vehicle: string): TollSummary {
  const summary: TollSummary = { total: 0, weekend: 0, priced: 0, unknown: 0, unconfirmed: 0, byDistance: 0, freeFlow: 0 };
  for (const toll of tolls) {
    if (toll.kind === 'FREE_FLOW') summary.freeFlow += 1;
    if (toll.by_distance) {
      summary.byDistance += 1;
      continue;
    }
    const charge = tollCharge(toll, vehicle);
    if (charge === null) {
      summary.unknown += 1;
      continue;
    }
    summary.priced += 1;
    summary.total += charge;
    summary.weekend += tollCharge(toll, vehicle, true) ?? charge;
    if (toll.price_status === 'UNCONFIRMED') summary.unconfirmed += 1;
  }
  return summary;
}

const halfUp = (numerator: number, denominator: number): number => Number((BigInt(numerator) * 2n + BigInt(denominator)) / (BigInt(denominator) * 2n));

/** The ANTT floor for a typed distance, from the tables published with the page. */
export function freightFloor(data: FreightFloor, input: FreightInput): FreightResult | null {
  const table = input.combination ? (input.highPerformance ? 'C' : 'A') : (input.highPerformance ? 'D' : 'B');
  const row = data.tables[table]?.[input.cargo];
  if (!row || input.distanceKm === undefined) return null;
  const columns = Object.keys(row).map(Number).sort((a, b) => a - b);
  const used = columns.filter((axles) => axles <= input.axles).at(-1) ?? columns[0];
  const cell = used === undefined ? undefined : row[String(used)];
  if (used === undefined || !cell) return null;
  const meters = Math.max(1, Math.round(input.distanceKm * 1000));
  const displacement = halfUp(meters * cell[0], 100000);
  const emptyReturn = input.emptyReturn ? halfUp(meters * cell[0] * 92, 10000000) : 0;
  const floor = displacement + cell[1] + emptyReturn;
  return {
    act: data.act, effective_from: data.effective_from, table, axles: input.axles, axles_used: used, distance_m: meters,
    displacement, loading: cell[1], empty_return: emptyReturn, floor, toll: 0, toll_unknown: 0, total: floor, trip: null,
  };
}

/** The server answers cities and whole kilometres. */
export const serverReads = (input: FreightInput): boolean => input.distanceKm === undefined || Number.isInteger(input.distanceKm);

/** Route, cargo and axles. The diesel values stay in the browser. */
export function freightQuery(input: FreightInput): string {
  const query = new URLSearchParams();
  if (input.from && input.to) {
    query.set('from', input.from);
    query.set('to', input.to);
  } else if (input.distanceKm !== undefined) {
    query.set('distance_km', String(input.distanceKm));
  }
  query.set('axles', String(input.axles));
  query.set('cargo', input.cargo);
  query.set('combination', String(input.combination));
  query.set('high_performance', String(input.highPerformance));
  query.set('empty_return', String(input.emptyReturn));
  return query.toString();
}

/** Diesel of the kilometres driven: information, never part of the floor. */
export function dieselCost(meters: number, input: FreightInput): number | null {
  if (!input.dieselPriceMilli || !input.dieselKmLTenths) return null;
  return halfUp(meters * input.dieselPriceMilli, 1000 * input.dieselKmLTenths);
}

// ---------------------------------------------------------------------------
// Browser side.

/** The server answered, and the request itself has no result. */
class NoResultError extends Error {
  constructor(readonly status: number) { super(String(status)); }
}

async function getJson<T>(path: string): Promise<T> {
  const response = await fetch(path, { credentials: 'same-origin', headers: { Accept: 'application/json' }, signal: within(16) });
  if (response.status === 400 || response.status === 404 || response.status === 422) throw new NoResultError(response.status);
  if (!response.ok) throw new Error(String(response.status));
  return await response.json() as T;
}

/** Share a pending GET within one form. Every later submission reads afresh. */
function calculatorReads<T>() {
  const pending = new Map<string, Promise<T>>();
  return (path: string): Promise<T> => {
    const current = pending.get(path);
    if (current) return current;
    const request = getJson<T>(path).finally(() => pending.delete(path));
    pending.set(path, request);
    return request;
  };
}

interface City extends Option { ibge: string }

/** Cities the server can route between, so none is offered that has no road. */
const loadCities = async (): Promise<City[]> => (await loadList<{ cities: [string, string, string][] }>('/v1/road-costs/cities')).cities
  .map(([ibge, name, uf]) => ({ ibge, label: `${name}, ${uf}`, text: `${plain(name)} ${uf.toLowerCase()}` }));

type Say = (key: string, vars?: Record<string, string | number>) => string;

/** Looks up `group.key` in the calculators' strings. */
function speaker(strings: RoadStrings, group: string): Say {
  const source = (strings['tools'] as Dict | undefined)?.[group] as Dict | undefined;
  return (key, vars) => fill(String(source?.[key] ?? ''), vars);
}

function showError(root: HTMLElement, name: string, message: string): void {
  const error = root.querySelector<HTMLElement>(`[data-error-for="${name}"]`);
  const input = error ? root.querySelector<HTMLElement>(`[aria-describedby~="${error.id}"]`) : null;
  if (error) {
    error.textContent = message;
    error.hidden = message === '';
  }
  if (message) input?.setAttribute('aria-invalid', 'true');
  else input?.removeAttribute('aria-invalid');
}

/** Share the preparation of one public option list, including pending work.
 * Keep only the successful index, never the input or its matches. */
function prepareOptions<T>(load: () => Promise<T[]>): () => Promise<T[]> {
  let index: Promise<T[]> | undefined;
  return () => index ??= load().catch(error => {
    index = undefined;
    throw error;
  });
}

function combos(root: HTMLElement, onChange: () => void, onFail: () => void): Combobox<City>[] {
  const options = prepareOptions(loadCities);
  return Array.from(root.querySelectorAll<HTMLElement>('[data-road-combo]'))
    .map((element) => setupCombobox(element, options, onChange, onFail))
    .filter((combo) => combo !== null);
}

/** Origin and destination, or null after showing what is missing. */
function chosenRoute(root: HTMLElement, cities: Combobox<City>[], say: Say): [City, City] | null {
  const names = ['origem', 'destino'];
  const values = cities.map((combo) => combo.value());
  names.forEach((name, index) => showError(root, name, values[index] ? '' : say('chooseCity')));
  const [from, to] = values;
  if (from && to && from.ibge === to.ibge) {
    showError(root, 'destino', say('sameCity'));
    cities[1]?.input.focus();
    return null;
  }
  if (!from || !to) {
    cities[from ? 1 : 0]?.input.focus();
    return null;
  }
  return [from, to];
}

const kmText = (meters: number, decimal: string): string => decimalText(meters / 1000, 1, decimal).replace(/[.,]0$/, '');

/** The tolls of a route in driving order, each with its price or the reason it has none. */
function tollList(doc: Document, tolls: readonly Toll[], vehicle: string, strings: RoadStrings, say: Say): HTMLElement {
  const list = make(doc, 'ol', 'road-tolls');
  list.append(...tolls.map((toll) => {
    const item = make(doc, 'li');
    const charge = toll.by_distance ? null : tollCharge(toll, vehicle);
    const price = toll.by_distance ? say('byDistance') : charge === null ? say('unknownPrice') : charge === 0 ? say('noCharge') : moneyText(charge, strings.decimal);
    const name = make(doc, 'span', '', toll.name);
    const detail = [toll.road ? `${toll.road} (${toll.uf})` : toll.uf ?? '', toll.kind === 'FREE_FLOW' ? say('freeFlowTag') : '', charge !== null && toll.price_status === 'UNCONFIRMED' ? say('unconfirmedTag') : ''];
    name.append(make(doc, 'small', '', detail.filter(Boolean).join(' · ')));
    item.append(name, make(doc, 'span', 'road-toll-price', price));
    return item;
  }));
  return list;
}

/** Tolls of the empty return, outside the total, and how many it leaves out. */
export function returnNotes(data: Pick<FreightResult, 'toll_return' | 'toll_return_unknown'>, decimal: string, say: Say): string[] {
  const missing = data.toll_return_unknown ?? 0;
  return [
    data.toll_return ? say('returnTolls', { value: moneyText(data.toll_return, decimal) }) : '',
    missing > 0 ? say(missing === 1 ? 'returnUnknownOne' : 'returnUnknownMany', { count: missing }) : '',
  ].filter(Boolean);
}

function tollNotes(summary: TollSummary, vehicle: string, tolls: readonly Toll[], strings: RoadStrings, say: Say): string[] {
  const many = (key: string, value: number): string => say(value === 1 ? `${key}One` : `${key}Many`, { count: value });
  const notes: string[] = [];
  if (summary.unknown > 0) notes.push(many('unknown', summary.unknown));
  if (summary.unconfirmed > 0) notes.push(many('unconfirmed', summary.unconfirmed));
  if (summary.byDistance > 0) notes.push(many('distance', summary.byDistance));
  if (summary.weekend !== summary.total) notes.push(say('weekend', { price: moneyText(summary.weekend, strings.decimal) }));
  if (summary.freeFlow > 0) notes.push(say('freeFlow', { days: String(strings['dueDays'] ?? 30) }));
  return tolls.length > 0 && vehicle ? notes : [];
}

/** Fills a field of the calculator below and lets it recompute. */
function setField(form: HTMLFormElement, name: string, value: string): void {
  const field = form.elements.namedItem(name);
  if (!(field instanceof HTMLInputElement)) return;
  field.value = value;
  field.dispatchEvent(new Event('input', { bubbles: true }));
}

function setupTrip(form: HTMLFormElement, strings: RoadStrings): void {
  const panel = form.closest<HTMLElement>('[data-tool-panel]');
  const target = panel?.querySelector<HTMLFormElement>('form[data-tool="custo-de-viagem"]');
  const result = form.querySelector<HTMLElement>('[data-road-result]');
  const button = form.querySelector<HTMLButtonElement>('button[type="submit"]');
  const vehicle = form.elements.namedItem('veiculo') as HTMLSelectElement | null;
  const returning = target?.elements.namedItem('ida_e_volta') as HTMLInputElement | null;
  if (!target || !result || !button || !vehicle) return;
  const say = speaker(strings, 'trip');
  const doc = form.ownerDocument;
  let route: [City, City] | null = null;
  const readTrip = calculatorReads<Trip>();
  let trips: Trip[] = [];
  let turn = 0;

  const message = (text: string): void => { result.replaceChildren(...(text ? [make(doc, 'p', 'road-message', text)] : [])); };
  const paint = (): void => {
    if (trips.length === 0) return;
    const tolls = trips.flatMap((trip) => trip.tolls);
    const summary = summarizeTolls(tolls, vehicle.value);
    const meters = trips.reduce((sum, trip) => sum + trip.distance_m, 0);
    const roads = [...new Set(trips.flatMap((trip) => trip.roads))].slice(0, 6).join(', ');
    const headline = tolls.length === 0 ? say('none')
      : say(tolls.length === 1 ? 'foundOne' : 'foundMany', { count: tolls.length, price: moneyText(summary.total, strings.decimal) });
    const nodes = [
      make(doc, 'p', 'road-total', headline),
      make(doc, 'p', 'road-message', say(roads ? 'distanceBy' : 'distance', { km: kmText(meters, strings.decimal), roads })),
      ...tollNotes(summary, vehicle.value, tolls, strings, say).map((note) => make(doc, 'p', 'road-note', note)),
    ];
    if (tolls.length > 0) {
      const details = make(doc, 'details');
      details.append(make(doc, 'summary', '', say('seeTolls')));
      trips.forEach((trip, index) => {
        if (trips.length > 1) details.append(make(doc, 'p', 'road-leg', say(index === 0 ? 'outbound' : 'return')));
        details.append(tollList(doc, trip.tolls, vehicle.value, strings, say));
      });
      nodes.push(details);
    }
    nodes.push(make(doc, 'p', 'road-message', say('filled')));
    result.replaceChildren(...nodes);
    // The calculator doubles the distance itself; tolls are the real sum.
    setField(target, 'distancia', kmText(meters / trips.length, strings.decimal));
    setField(target, 'pedagio', decimalText(summary.total / 100, 2, strings.decimal));
  };
  const load = async (): Promise<void> => {
    if (!route) return;
    const mine = ++turn;
    const [from, to] = route;
    const legs: [City, City][] = returning?.checked ? [[from, to], [to, from]] : [[from, to]];
    // Vehicle changes can only reprice a complete set of current legs.
    trips = [];
    button.disabled = true;
    message(say('loading'));
    try {
      const loaded = await Promise.all(legs.map(([a, b]) => readTrip(`/v1/road-costs/trip?from=${a.ibge}&to=${b.ibge}`)));
      if (mine !== turn) return;
      trips = loaded;
      paint();
    } catch (error) {
      if (mine !== turn) return;
      trips = [];
      message(say(error instanceof NoResultError ? 'noRoute' : 'failed'));
    } finally {
      if (mine === turn) button.disabled = false;
    }
  };
  const forget = (): void => {
    turn += 1;
    trips = [];
    route = null;
    button.disabled = false;
    message('');
  };
  const cities = combos(form, () => { if (route) forget(); }, () => message(say('failed')));
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    route = chosenRoute(form, cities, say);
    if (route) void load();
  });
  vehicle.addEventListener('change', paint);
  returning?.addEventListener('change', () => { if (route) void load(); });
  panel?.querySelector('[data-tool-clear]')?.addEventListener('click', () => {
    for (const city of cities) city.clear();
    form.reset();
    for (const name of ['origem', 'destino']) showError(form, name, '');
    forget();
  });
  form.hidden = false;
  form.inert = false;
}

type VehicleRow = [string, string, string, string, number | null, number | null, number | null, number | null, string];
interface Car extends Option { row: VehicleRow }

/** Distance-weighted economy. Litres add across legs, km per litre does not. */
export function tripEconomy(city: number, highway: number, urbanKm: number): number {
  if (urbanKm === 100) return city;
  if (urbanKm === 0) return highway;
  return 100 / (urbanKm / city + (100 - urbanKm) / highway);
}

/** Official consumption of one exact version, copied into the two km/l fields. */
function setupCarPicker(root: HTMLElement, strings: RoadStrings): void {
  const panel = root.closest<HTMLElement>('[data-tool-panel]');
  const form = panel?.querySelector<HTMLFormElement>('form[data-tool="etanol-ou-gasolina"]');
  const use = root.querySelector<HTMLSelectElement>('select');
  const note = root.querySelector<HTMLElement>('[data-road-result]');
  const share = root.querySelector<HTMLElement>('[data-road-share]');
  const range = share?.querySelector<HTMLInputElement>('input');
  const split = share?.querySelector<HTMLOutputElement>('output');
  const ethanol = form?.querySelector<HTMLInputElement>('[name="consumo_etanol"]');
  const gasoline = form?.querySelector<HTMLInputElement>('[name="consumo_gasolina"]');
  if (!form || !use || !note || !share || !range || !split || !ethanol || !gasoline) return;
  const say = speaker(strings, 'car');
  const load = prepareOptions(async (): Promise<Car[]> => (await loadList<VehicleRow[]>(strings.data['vehicles'] ?? ''))
    .filter((row) => [row[4], row[5], row[6], row[7]].every((value) => value))
    .map((row) => ({ row, label: `${row[0]} ${row[1]}`, detail: row[2], text: plain(row.slice(0, 3).join(' ')) })));
  const notify = (): void => { form.dispatchEvent(new Event('input', { bubbles: true })); };
  const apply = (): void => {
    const mixed = use.value === 'mixed';
    const urban = mixed ? range.valueAsNumber : use.value === 'city' ? 100 : 0;
    const car = combo?.value();
    share.hidden = !mixed || !car;
    if (mixed && car) {
      split.value = say('split', { city: urban, road: 100 - urban });
      range.setAttribute('aria-valuetext', split.value);
    }
    if (!car) {
      note.textContent = mixed ? say('choose') : '';
      return;
    }
    const economy = (index: number): number => tripEconomy(Number(car.row[index]) / 10, Number(car.row[index + 1]) / 10, urban);
    setVehicleEconomy(ethanol, economy(4), mixed ? 2 : 1, strings.decimal);
    setVehicleEconomy(gasoline, economy(6), mixed ? 2 : 1, strings.decimal);
    note.textContent = say(mixed ? 'estimate' : 'applied', { edition: String(strings['edition'] ?? '') });
    notify();
  };
  const forget = (): void => {
    forgetVehicleEconomy(ethanol);
    forgetVehicleEconomy(gasoline);
  };
  const combo = setupCombobox(root, load, (value) => {
    if (!value) {
      forget();
      ethanol.value = gasoline.value = '';
      notify();
    }
    apply();
  }, () => { note.textContent = say('failed'); });
  if (!combo) return;
  use.addEventListener('change', apply);
  range.addEventListener('input', apply);
  const detach = (): void => {
    forget();
    combo.clear();
    use.value = 'city';
    range.value = '50';
    apply();
  };
  for (const field of [ethanol, gasoline]) {
    field.addEventListener('input', () => { if (combo.value()) detach(); });
  }
  panel?.querySelector('[data-tool-clear]')?.addEventListener('click', detach);
  root.hidden = false;
}

function setupFreight(form: HTMLFormElement, strings: RoadStrings): void {
  const panel = form.closest<HTMLElement>('[data-tool-panel]');
  const result = panel?.querySelector<HTMLElement>('[data-tool-result]');
  const button = form.querySelector<HTMLButtonElement>('button[type="submit"]');
  if (!panel || !result || !button) return;
  const say = speaker(strings, 'freight');
  const tripSay = speaker(strings, 'trip');
  const readFreight = calculatorReads<FreightResult>();
  const doc = form.ownerDocument;
  const { decimal } = strings;
  let turn = 0;

  const field = (name: string): HTMLInputElement => form.elements.namedItem(name) as HTMLInputElement;
  const mode = (): string => (form.elements.namedItem('trajeto') as RadioNodeList).value;
  const message = (text: string): void => { result.replaceChildren(make(doc, 'p', 'result-empty', text)); };
  const stale = (): void => {
    turn += 1;
    button.disabled = false;
    message(say('empty'));
  };
  const cities = combos(form, stale, () => message(say('failed')));

  /** A typed number, null when empty, undefined after showing its error. */
  const number = (name: string, max: number, required: boolean): number | null | undefined => {
    const raw = field(name).value.trim();
    const value = raw === '' ? null : parseDecimal(raw, decimal, name !== 'distancia_km');
    const invalid = raw === '' ? required : value === null || value < 0 || value > max || (value === 0 && name !== 'pedagio_km');
    showError(form, name, invalid ? say(raw === '' ? 'required' : 'invalid', { max: decimalText(max, 0, decimal) }) : '');
    return invalid ? undefined : value;
  };

  const row = (label: string, value: string, className = 'result-row'): HTMLElement => {
    const element = make(doc, 'p', className);
    element.append(make(doc, 'span', 'result-label', label), make(doc, 'span', 'result-figure', value));
    return element;
  };
  const money = (value: number): string => moneyText(value, decimal);
  const option = (name: string): string => (form.elements.namedItem(name) as HTMLSelectElement).selectedOptions[0]?.textContent ?? '';

  const paint = (data: FreightResult, input: FreightInput, typedToll: number | null, route: [City, City] | null, offline: boolean): void => {
    const vehicle = `COMMERCIAL_${input.axles}`;
    const toll = typedToll ?? data.toll;
    const total = data.floor + toll;
    const date = strings.iso ? data.effective_from : data.effective_from.split('-').reverse().join('/');
    const diesel = dieselCost(data.distance_m, input);
    const nodes = [
      make(doc, 'p', 'result-caption', say('total')),
      make(doc, 'p', 'result-value', money(total)),
      make(doc, 'p', 'result-note', say('totalNote')),
      row(say('displacement'), money(data.displacement), 'result-row result-first'),
      row(say('loading'), money(data.loading)),
    ];
    if (data.empty_return > 0) nodes.push(row(say('emptyReturn'), money(data.empty_return)));
    nodes.push(row(say('floor'), money(data.floor), 'result-row result-strong'));
    if (route || typedToll !== null) nodes.push(row(say(typedToll === null ? 'tolls' : 'tollsTyped'), money(toll)));
    nodes.push(row(say('perKm'), money(Math.round(total / (data.distance_m / 1000))), 'result-row result-highlight'));
    if (diesel !== null) nodes.push(row(say('diesel'), money(diesel)), make(doc, 'p', 'road-note', say('dieselNote')));
    nodes.push(...returnNotes(data, decimal, say).map((note) => make(doc, 'p', 'road-note', note)));
    if (!route && typedToll === null) nodes.push(make(doc, 'p', 'road-note', say('noTolls')));
    if (data.trip) {
      const { tolls } = data.trip;
      nodes.push(...tollNotes(summarizeTolls(tolls, vehicle), vehicle, tolls, strings, tripSay).map((note) => make(doc, 'p', 'road-note', note)));
      if (tolls.length > 0) {
        const details = make(doc, 'details');
        details.append(make(doc, 'summary', '', tripSay('seeTolls')), tollList(doc, tolls, vehicle, strings, tripSay));
        nodes.push(details);
      }
    }
    if (offline) nodes.push(make(doc, 'p', 'road-note', say('offline')));
    const facts = make(doc, 'dl', 'road-facts');
    const fact = (label: string, value: string): void => {
      const item = make(doc, 'div');
      item.append(make(doc, 'dt', '', label), make(doc, 'dd', '', value));
      facts.append(item);
    };
    fact(say('factRoute'), route ? `${route[0].label} – ${route[1].label} (${kmText(data.distance_m, decimal)} km)` : `${kmText(data.distance_m, decimal)} km`);
    fact(say('factCargo'), option('carga'));
    fact(say('factAxles'), data.axles_used === data.axles ? String(data.axles) : say('axlesUsed', { axles: data.axles, used: data.axles_used }));
    fact(say('factTable'), say('tableValue', { table: data.table, act: data.act, date }));
    const print = make(doc, 'button', 'road-button road-print', say('print')) as HTMLButtonElement;
    print.type = 'button';
    print.addEventListener('click', () => window.print());
    nodes.push(facts, make(doc, 'p', 'road-note', say('notIncluded')), print);
    result.replaceChildren(...nodes);
  };

  const submit = async (): Promise<void> => {
    const byCity = mode() === 'cidades';
    const route = byCity ? chosenRoute(form, cities, tripSay) : null;
    const distance = byCity ? null : number('distancia_km', 12000, true);
    const typedToll = byCity ? null : number('pedagio_km', 100000, false);
    const price = number('diesel_preco', 30, false);
    const economy = number('diesel_consumo', 60, false);
    if ((byCity && !route) || distance === undefined || typedToll === undefined || price === undefined || economy === undefined) {
      message(say('review'));
      if (!byCity || route) form.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus();
      return;
    }
    const input: FreightInput = {
      from: route?.[0].ibge,
      to: route?.[1].ibge,
      distanceKm: distance ?? undefined,
      axles: Number(field('eixos').value),
      cargo: field('carga').value,
      combination: !field('so_cavalo').checked,
      highPerformance: field('alto_desempenho').checked,
      emptyReturn: field('retorno_vazio').checked,
      dieselPriceMilli: price ? Math.round(price * 1000) : undefined,
      dieselKmLTenths: economy ? Math.round(economy * 10) : undefined,
    };
    const mine = ++turn;
    const toll = typedToll === null ? null : Math.round(typedToll * 100);
    button.disabled = true;
    message(say('loadingResult'));
    // A typed distance needs only the published tables.
    const local = async (offline: boolean): Promise<void> => {
      const data = freightFloor(await loadList<FreightFloor>(strings.data['freight'] ?? ''), input);
      if (mine !== turn) return;
      if (data) paint(data, input, toll, null, offline);
      else message(say('noCell'));
    };
    try {
      if (!serverReads(input)) {
        await local(false);
        return;
      }
      const data = await readFreight(`/v1/road-costs/freight?${freightQuery(input)}`);
      if (mine === turn) paint(data, input, toll, route, false);
    } catch (error) {
      if (mine !== turn) return;
      if (error instanceof NoResultError) message(error.status === 404 ? tripSay('noRoute') : say('noCell'));
      else if (route || !serverReads(input)) message(say('failed'));
      else await local(true).catch(() => { if (mine === turn) message(say('failed')); });
    } finally {
      if (mine === turn) button.disabled = false;
    }
  };

  const showMode = (): void => {
    const current = mode();
    for (const part of Array.from(form.querySelectorAll<HTMLElement>('[data-road-mode]'))) part.hidden = part.dataset['roadMode'] !== current;
  };
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    void submit();
  });
  form.addEventListener('input', () => { showMode(); stale(); });
  form.addEventListener('change', () => { showMode(); stale(); });
  const clear = panel.querySelector<HTMLButtonElement>('[data-tool-clear]');
  if (clear) {
    clear.hidden = false;
    clear.addEventListener('click', () => {
      form.reset();
      for (const city of cities) city.clear();
      for (const error of Array.from(form.querySelectorAll<HTMLElement>('[data-error-for]'))) showError(form, error.dataset['errorFor'] ?? '', '');
      showMode();
      stale();
    });
  }
  panel.querySelector<HTMLElement>('[data-tool-fallback]')?.setAttribute('hidden', '');
  form.hidden = false;
  form.inert = false;
  showMode();
  message(say('empty'));
}

export function setupRoadTools(doc: Document): void {
  const strings = readRoadStrings(doc);
  if (!strings) return;
  for (const form of Array.from(doc.querySelectorAll<HTMLFormElement>('form[data-road-trip]'))) setupTrip(form, strings);
  for (const root of Array.from(doc.querySelectorAll<HTMLElement>('[data-road-car]'))) setupCarPicker(root, strings);
  for (const form of Array.from(doc.querySelectorAll<HTMLFormElement>('form[data-road-freight]'))) setupFreight(form, strings);
}

if (typeof document !== 'undefined') {
  setupRoadTools(document);
  document.addEventListener?.('abastevo:page', () => setupRoadTools(document));
}
