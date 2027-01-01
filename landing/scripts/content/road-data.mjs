// Road-cost snapshot (docs/product/road-costs.md): reads the reviewed files of
// backend/internal/modules/roadcost/snapshot at build time and derives what the
// pages show. Read-only: a missing or malformed file fails the build, and a
// value nobody published stays null until the page says so.

import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { STATES } from './data.mjs';

export class RoadDataError extends Error {}

const DATE_RE = /^\d{4}-\d{2}-\d{2}$/;
const UFS = STATES.map(({ uf }) => uf.toUpperCase());
const PRICE_FIELDS = ['car', 'moto', 'axle', 'car_weekend', 'moto_weekend', 'axle_weekend'];
const CONSUMPTION_FIELDS = ['ethanol_city', 'ethanol_highway', 'gasoline_city', 'gasoline_highway'];
export const PRICE_STATUSES = ['OFFICIAL', 'COMMUNITY', 'UNCONFIRMED', 'UNKNOWN'];

// Order and codes of the ANTT table (Resolution 5.867/2020, Annex II).
export const CARGO_TYPES = [
  'SOLID_BULK', 'LIQUID_BULK', 'REFRIGERATED', 'CONTAINER', 'GENERAL', 'NEO_BULK',
  'DANGEROUS_SOLID_BULK', 'DANGEROUS_LIQUID_BULK', 'DANGEROUS_REFRIGERATED',
  'DANGEROUS_CONTAINER', 'DANGEROUS_GENERAL', 'PRESSURIZED_BULK',
];

const OTHER_ROADS_SLUG = 'outras-vias';

const FILES = {
  tolls: ['tolls.json', 'abastevo.road-tolls-v1'],
  operators: ['operators.json', 'abastevo.road-operators-v1'],
  vehicles: ['vehicles.json', 'abastevo.fuel-economy-v1'],
  energy: ['energy.json', 'abastevo.home-energy-v1'],
  motorOils: ['motor-oils.json', 'abastevo.motor-oils-v1'],
  freight: ['freight-floor.json', 'abastevo.freight-floor-v1'],
};

/** The snapshot sits beside the API that serves it. */
export function defaultRoadsDir(root) {
  return path.join(root, '..', 'backend', 'internal', 'modules', 'roadcost', 'snapshot');
}

export function roadSlug(value) {
  return String(value)
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

const isText = (value) => typeof value === 'string' && value.trim() !== '';
const isCents = (value) => value === null || (Number.isInteger(value) && value >= 0);
const isHttps = (value) => typeof value === 'string' && /^https:\/\/[^\s"'<>]+$/.test(value);

function validate(data) {
  const errors = [];
  const check = (ok, message) => { if (!ok) errors.push(message); };
  const list = (value, where) => {
    check(Array.isArray(value), `${where} must be an array`);
    return Array.isArray(value) ? value : [];
  };
  const unique = (items, where) => {
    const seen = new Set();
    for (const { id } of items) {
      check(isText(id), `${where}: missing id`);
      check(!seen.has(id), `${where}: duplicate id ${id}`);
      seen.add(id);
    }
  };

  const tolls = list(data.tolls.tolls, 'tolls.tolls');
  check(DATE_RE.test(data.tolls.generated_on), 'tolls.generated_on must be a date');
  check(data.tolls.license === 'ODbL-1.0', 'tolls.license must be ODbL-1.0');
  check(isText(data.tolls.attribution), 'tolls.attribution is required');
  unique(tolls, 'tolls');
  for (const toll of tolls) {
    const where = `toll ${toll.id}`;
    check(isText(toll.name), `${where}: missing name`);
    check(toll.road === null || isText(toll.road), `${where}: road must be a name or null`);
    check(toll.uf === null || UFS.includes(toll.uf), `${where}: invalid uf`);
    check(['PLAZA', 'FREE_FLOW'].includes(toll.kind), `${where}: invalid kind`);
    check(PRICE_STATUSES.includes(toll.price_status), `${where}: invalid price_status`);
    for (const field of PRICE_FIELDS) check(isCents(toll[field] ?? null), `${where}: ${field} must be integer centavos or null`);
    check(toll.price_date === null || toll.price_date === undefined || DATE_RE.test(toll.price_date), `${where}: invalid price_date`);
    if (toll.price_status === 'OFFICIAL') check(isText(toll.price_source), `${where}: an official price needs its source`);
  }

  const operators = list(data.operators.operators, 'operators.operators');
  check(DATE_RE.test(data.operators.generated_on), 'operators.generated_on must be a date');
  check(Number.isInteger(data.operators.free_flow_due_days), 'operators.free_flow_due_days must be an integer');
  unique(operators, 'operators');
  for (const operator of operators) {
    const where = `operator ${operator.id}`;
    check(isText(operator.name), `${where}: missing name`);
    for (const field of ['site', 'payment_url', 'source_url']) {
      check(operator[field] === null || operator[field] === undefined || isHttps(operator[field]), `${where}: ${field} must be an https URL or null`);
    }
    list(operator.roads, `${where}.roads`);
    list(operator.ufs, `${where}.ufs`);
  }
  list(data.operators.bases, 'operators.bases');
  for (const entry of list(data.operators.emergency, 'operators.emergency')) {
    check(isText(entry.name) && /^\d{3,}$/.test(entry.number || ''), 'operators.emergency entries need a name and a number');
  }

  check(isText(data.vehicles.edition), 'vehicles.edition is required');
  check(isHttps(data.vehicles.source_url), 'vehicles.source_url must be an https URL');
  const vehicles = list(data.vehicles.vehicles, 'vehicles.vehicles');
  unique(vehicles, 'vehicles');
  for (const vehicle of vehicles) {
    check(isText(vehicle.brand) && isText(vehicle.model), `vehicle ${vehicle.id}: missing brand or model`);
    // A row without its category has every other column shifted by one.
    check(isText(vehicle.category), `vehicle ${vehicle.id}: missing category`);
    for (const field of CONSUMPTION_FIELDS) check(isCents(vehicle[field] ?? null), `vehicle ${vehicle.id}: ${field} must be tenths of km/l or null`);
  }

  const distributors = list(data.energy.distributors, 'energy.distributors');
  unique(distributors, 'energy');
  check(isHttps(data.energy.source_url), 'energy.source_url must be an https URL');
  check(isHttps(data.motorOils.source_url), 'motorOils.source_url must be an https URL');
  check(Number.isInteger(data.motorOils.window_from), 'motorOils.window_from must be a year');
  check(isText(data.energy.flag?.name) && Number.isInteger(data.energy.flag?.surcharge_e4), 'energy.flag needs a name and a surcharge');
  for (const item of distributors) {
    check(isText(item.name) && Number.isInteger(item.kwh_e4) && item.kwh_e4 > 0, `distributor ${item.id}: needs a name and a tariff`);
    check(DATE_RE.test(item.valid_from), `distributor ${item.id}: invalid valid_from`);
  }

  for (const year of list(data.motorOils.years, 'motorOils.years')) {
    check(Number.isInteger(year.samples) && Number.isInteger(year.nonconforming) && year.nonconforming <= year.samples, `motor oil year ${year.year}: invalid counts`);
  }
  for (const brand of list(data.motorOils.brands, 'motorOils.brands')) {
    check(isText(brand.brand) && brand.samples > 0 && brand.nonconforming <= brand.samples, `motor oil brand ${brand.brand}: invalid counts`);
  }
  list(data.motorOils.recent_nonconforming, 'motorOils.recent_nonconforming');

  check(isText(data.freight.act) && DATE_RE.test(data.freight.effective_from), 'freight needs its act and effective date');
  check(isHttps(data.freight.source_url), 'freight.source_url must be an https URL');
  const tables = list(data.freight.tables, 'freight.tables');
  check(tables.map((table) => table.code).join('') === 'ABCD', 'freight.tables must be A, B, C and D');
  for (const table of tables) {
    for (const row of list(table.rows, `freight table ${table.code}`)) {
      check(CARGO_TYPES.includes(row.cargo), `freight table ${table.code}: unknown cargo ${row.cargo}`);
      for (const [axles, cell] of Object.entries(row.axles || {})) {
        check(/^[2-9]$/.test(axles) && Number.isInteger(cell.ccd_e4) && Number.isInteger(cell.cc), `freight table ${table.code} ${row.cargo}: invalid cell ${axles}`);
      }
    }
  }

  return errors;
}

/** Tolls of one road, in the order a driver meets them along its main axis. */
function alongRoad(tolls) {
  const span = (key) => Math.max(...tolls.map((toll) => toll[key] ?? 0)) - Math.min(...tolls.map((toll) => toll[key] ?? 0));
  const [key, sign] = span('lat') >= span('lon') ? ['lat', -1] : ['lon', 1];
  return [...tolls].sort((a, b) => sign * ((a[key] ?? 0) - (b[key] ?? 0)) || a.id.localeCompare(b.id));
}

function groupBy(items, keyOf) {
  const groups = new Map();
  for (const item of items) {
    const key = keyOf(item);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(item);
  }
  return groups;
}

const naturally = (a, b) => a.localeCompare(b, 'pt-BR', { numeric: true, sensitivity: 'base' });

/** Loads and validates the snapshot. Throws RoadDataError listing every problem. */
export function loadRoadData(dir, now = new Date()) {
  const data = {};
  const raw = {};
  const errors = [];
  for (const [key, [file, format]] of Object.entries(FILES)) {
    try {
      raw[key] = fs.readFileSync(path.join(dir, file), 'utf8');
      data[key] = JSON.parse(raw[key]);
      if (data[key].format !== format) errors.push(`${file}: format must be ${format}, got ${data[key].format}`);
    } catch (err) {
      errors.push(`${file}: ${err.message}`);
    }
  }
  if (errors.length === 0) errors.push(...validate(data));
  if (errors.length > 0) throw new RoadDataError(`Road snapshot ${dir} is invalid:\n  - ${errors.slice(0, 40).join('\n  - ')}`);

  const manifest = path.join(dir, 'manifest.json');
  const name = 'energy-next.json';
  const expected = fs.existsSync(manifest) && JSON.parse(fs.readFileSync(manifest, 'utf8')).files?.[name];
  if (expected) {
    const body = fs.readFileSync(path.join(dir, name));
    if (createHash('sha256').update(body).digest('hex') !== expected.sha256) throw new RoadDataError('Energy flag digest mismatch');
    const { month, name: color, surcharge_e4: cost } = JSON.parse(body);
    const date = new Date(data.energy.flag.month + '-01T03:00:00Z');
    date.setUTCMonth(date.getUTCMonth() + 1);
    if (!Number.isFinite(date.getTime()) || date.toISOString().slice(0, 7) !== month ||
        !isText(color) || !Number.isSafeInteger(cost) || cost < 0) throw new RoadDataError('Invalid next energy flag');
    if (now >= date) {
      data.energy.flag = {month, name: color, surcharge_e4: cost};
      raw.energy = JSON.stringify(data.energy);
    }
  }

  const { tolls } = data.tolls;
  // A charge on a road without a reference stays in its state, under `road: null`;
  // one whose state nobody identified is only in the search and the open data.
  const placed = tolls.filter((toll) => toll.uf !== null);
  // ANTT is a source of a state when the file has a plaza of its list, a price of
  // its table or a toll of a concession in that table, which also says when a
  // plaza has no price (B-BR-LH12-07). The map is a source of every state.
  const listedByAntt = (toll) => toll.price_source === 'ANTT' || toll.id.startsWith('antt-');
  const concessions = new Set(tolls.filter((toll) => listedByAntt(toll) && toll.operator_id).map((toll) => toll.operator_id));
  const naturalRoad = (a, b) => (a.road === null) - (b.road === null) || naturally(a.road, b.road);
  const states = [...groupBy(placed, (toll) => toll.uf)].map(([uf, items]) => ({
    uf,
    antt: items.some((toll) => listedByAntt(toll) || concessions.has(toll.operator_id)),
    tolls: items,
    roads: [...groupBy(items, (toll) => toll.road)]
      .map(([road, members]) => ({ road, slug: road === null ? OTHER_ROADS_SLUG : roadSlug(road), tolls: alongRoad(members) }))
      .sort(naturalRoad),
  })).sort((a, b) => UFS.indexOf(a.uf) - UFS.indexOf(b.uf));
  const roads = [...groupBy(placed.filter((toll) => toll.road !== null), (toll) => toll.road)]
    .map(([road, items]) => ({ road, slug: roadSlug(road), count: items.length, ufs: [...new Set(items.map((toll) => toll.uf))].sort() }))
    .sort((a, b) => naturally(a.road, b.road));
  const brands = [...groupBy(data.vehicles.vehicles, (vehicle) => brandName(vehicle.brand))]
    .map(([name, vehicles]) => ({
      name,
      slug: roadSlug(name),
      vehicles: [...vehicles].sort((a, b) => naturally(`${a.model} ${a.version || ''}`, `${b.model} ${b.version || ''}`) || a.id.localeCompare(b.id)),
    }))
    .sort((a, b) => naturally(a.name, b.name));
  const slugs = new Set();
  for (const { slug, name } of brands) {
    if (!slug || slugs.has(slug)) throw new RoadDataError(`vehicles: brand "${name}" has no slug of its own`);
    slugs.add(slug);
  }
  return {
    ...data,
    raw,
    generatedOn: [data.tolls.generated_on, data.operators.generated_on].sort().at(-1),
    states,
    withoutState: tolls.length - placed.length,
    roads,
    brands,
  };
}

// Inmetro prints every brand in capitals, and Volkswagen as "VW". The pages show
// the name each brand uses; one that is not listed is only recased.
const BRAND_NAMES = new Map([
  ['VW', 'Volkswagen'], ['CITROEN', 'Citroën'], ['MCLAREN', 'McLaren'], ['CAOA CHERY', 'CAOA Chery'], ['CAOA CHANGAN', 'CAOA Changan'],
  ...['BAIC', 'BMW', 'BYD', 'GAC', 'GWM', 'JAC', 'MG', 'MINI', 'RAM'].map((name) => [name, name]),
]);

export function brandName(name) {
  if (BRAND_NAMES.has(name)) return BRAND_NAMES.get(name);
  return name === name.toUpperCase() ? name.toLowerCase().replace(/(^|[\s-])\p{L}/gu, (start) => start.toUpperCase()) : name;
}

/** Model and version as one name; Inmetro often repeats the model in the version. */
export function carName({ model, version }) {
  if (!version) return model;
  return version.toUpperCase().startsWith(model.toUpperCase()) ? version : `${model} ${version}`;
}

/** km/l ratio of ethanol to gasoline (B-BR-ROAD-07), or null without both. */
export function ethanolParity(vehicle, use) {
  const ethanol = vehicle[`ethanol_${use}`];
  const gasoline = vehicle[`gasoline_${use}`];
  return ethanol > 0 && gasoline > 0 ? ethanol / gasoline : null;
}

// ---------------------------------------------------------------------------
// Files the browser and the public download read.

const csvCell = (value) => {
  const text = value === null || value === undefined ? '' : String(value);
  return /[",\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
};

const TOLL_COLUMNS = [
  'id', 'name', 'kind', 'operator', 'road', 'uf', 'lat', 'lon', ...PRICE_FIELDS,
  'price_source', 'price_date', 'price_status', 'by_distance',
];

/** The toll base as a table: one row per toll, prices in centavos. */
export function tollsCsv(data) {
  const rows = data.tolls.tolls.map((toll) => TOLL_COLUMNS.map((column) => csvCell(toll[column])).join(','));
  return `${[TOLL_COLUMNS.join(','), ...rows].join('\n')}\n`;
}

/** Compact lists for the searches in the pages; each is loaded on demand. */
export function searchIndexes(data) {
  return {
    'road-tolls.json': data.tolls.tolls.map((toll) => [
      toll.name, toll.kind === 'FREE_FLOW' ? 1 : 0, toll.operator || '', toll.road || '', toll.uf || '',
      toll.car ?? null, toll.moto ?? null, toll.axle ?? null, PRICE_STATUSES.indexOf(toll.price_status), toll.by_distance ? 1 : 0,
    ]),
    'road-vehicles.json': data.brands.flatMap((brand) => brand.vehicles.map((vehicle) => [
      brand.name, carName(vehicle), [vehicle.engine, vehicle.transmission].filter(Boolean).join(' '),
      vehicle.fuel, ...CONSUMPTION_FIELDS.map((field) => vehicle[field] ?? null), brand.slug,
    ])),
    'road-oils.json': data.motorOils.brands.map((item) => [item.brand, item.holder || '', item.samples, item.nonconforming, item.last_year]),
    'road-freight.json': {
      act: data.freight.act,
      effective_from: data.freight.effective_from,
      tables: Object.fromEntries(data.freight.tables.map((table) => [table.code, Object.fromEntries(table.rows.map((row) => [
        row.cargo, Object.fromEntries(Object.entries(row.axles).map(([axles, cell]) => [axles, [cell.ccd_e4, cell.cc]])),
      ]))])),
    },
  };
}
