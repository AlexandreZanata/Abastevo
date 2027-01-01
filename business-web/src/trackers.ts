import type { Connection } from './connections.js';
import type { Asset } from './fleet.js';
import { type Authority, isUuid, record } from './model.js';
import { check, instant, positive } from './reviewqueue.js';

export interface TrackerConfig {
  label: string; asset_id: string; provider: string; device_code: string; expected_seconds: number;
}
export interface Tracker extends TrackerConfig {
  binding_token?: string; id: string; revision: number; asset_label: string; changed_at: string;
  last_received_at: string | null; connection: Connection | null; checked: number;
}
export type Vehicle = Pick<Asset, 'id' | 'name' | 'plate' | 'fleet_number'>;
export interface Board {
  quality?: { starts_at: string; ends_at: string; rows: ReturnType<typeof signalRows> };
  items: Tracker[]; cursor: string; vehicles: Vehicle[]; nextVehicles: string;
}

export function trackerAccess(authority?: Authority | null): boolean {
  return authority?.organization.dataMode !== 'PILOT' && !!authority?.permissions?.includes('integ.connection.manage') &&
    authority.permissions.includes('fleet.asset.read');
}

export function validLabel(value: unknown): value is string {
  return typeof value === 'string' && value !== '' && value.trim() === value &&
    new TextEncoder().encode(value).length <= 100 && !/[\p{Cc}\p{Cs}]/u.test(value);
}
export function validProvider(value: unknown): value is string {
  return typeof value === 'string' && value.length <= 64 && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(value);
}
function config(value: unknown): value is TrackerConfig {
  const v = record(value);
  return validLabel(v.label) && validProvider(v.provider) && isUuid(v.asset_id) &&
    typeof v.device_code === 'string' && /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(v.device_code) &&
    positive(v.expected_seconds) && v.expected_seconds >= 3 && v.expected_seconds <= 3600;
}
export function trackerRow(raw: unknown, parseConnection: (input: unknown) => Connection): Tracker {
  const v = record(raw);
  const token = v.binding_token;
  check(token === undefined || typeof token === 'string' && /^[a-f0-9]{64}$/.test(token));
  check(Object.keys(v).length === (token ? 12 : 11) && config(v) && isUuid(v.id) && positive(v.revision) &&
    typeof v.asset_label === 'string' && v.asset_label.trim() && instant(v.changed_at) &&
    (v.last_received_at === null || instant(v.last_received_at)));
  const connection = v.connection === null ? null : parseConnection(v.connection);
  check(!connection || connection.kind === 'TELEMATICS' && connection.provider === v.provider);
  check(!token || !connection?.current);
  return { ...(token && { binding_token: token }), id: v.id, label: v.label, revision: v.revision, asset_id: v.asset_id, asset_label: v.asset_label,
    device_code: v.device_code, provider: v.provider, expected_seconds: v.expected_seconds, connection,
    changed_at: v.changed_at, last_received_at: v.last_received_at, checked: Date.now() };
}
export function sameBinding(a: TrackerConfig, b: TrackerConfig) {
  return a.asset_id === b.asset_id && a.device_code === b.device_code && a.provider === b.provider;
}
export const canReplace = (t: Tracker | undefined) => t?.connection?.current && t.connection.state === 'DISABLED';
export function trackerIssue(board: Board, draft: TrackerConfig, editing?: Tracker, replace = false) {
  if (!config(draft) || Object.keys(draft).length !== 5) {
    return 'Confira o nome, os códigos do provedor e do aparelho e o intervalo de 3 a 3.600 segundos.';
  }
  if (editing && !board.items.includes(editing)) return 'O cadastro mudou. Abra a versão atual antes de editar.';
  if (replace) {
    if (!editing || !canReplace(editing) || editing.asset_id !== draft.asset_id || editing.provider !== draft.provider) {
      return 'A troca exige aprovação vigente, conexão desativada e o mesmo veículo e provedor.';
    }
    if (editing.device_code === draft.device_code) return 'Informe o código do novo aparelho.';
  } else if (editing?.connection && !sameBinding(draft, editing)) return 'O vínculo aprovado protege o veículo e os códigos.';
  if (draft.asset_id !== editing?.asset_id && !board.vehicles.some(v => v.id === draft.asset_id)) {
    return 'Escolha um veículo ativo da lista.';
  }
  if (board.items.some(t => t !== editing && (t.asset_id === draft.asset_id ||
      t.provider === draft.provider && t.device_code === draft.device_code))) {
    return 'O veículo ou o código neste provedor já tem cadastro. Edite o rastreador existente.';
  }
  return '';
}
export function uniqueTrackers(rows: Tracker[]) {
  const connections = rows.flatMap(t => t.connection ? [t.connection.id] : []);
  check(new Set(rows.map(t => t.id)).size === rows.length && new Set(rows.map(t => t.asset_id)).size === rows.length &&
    new Set(rows.map(t => t.provider + '/' + t.device_code)).size === rows.length &&
    new Set(connections).size === connections.length);
  return rows;
}
const active = (t: Tracker) => t.connection?.current && t.connection.state === 'ACTIVE';

// Never infer a missing device from a partial inventory.
export function coverage(board: Board) {
  const byAsset = new Map(board.items.map(t => [t.asset_id,t]));
  return board.vehicles.map(vehicle => {
    const tracker = byAsset.get(vehicle.id);
    const state = tracker ? active(tracker) ? 'covered' : 'pending' : board.cursor ? 'unknown' : 'missing';
    return { vehicle, tracker, state } as const;
  });
}
// A receipt says how long ago the server accepted a signed batch. It cannot
// establish a location, device uptime or even that a trip is in progress.
// The age joins two clocks and one request, so a healthy device can pass its
// interval by some seconds, and a computer running behind gives a negative age.
const SKEW = 30_000, DELIVERY = 10_000;
export function reception(t: Tracker, now = t.checked) {
  if (!active(t)) return 'inactive';
  if (t.last_received_at === null) return 'never';
  const age = now - Date.parse(t.last_received_at);
  if (age < -SKEW) return 'clock';
  return age <= 2 * t.expected_seconds * 1000 + DELIVERY ? 'recent' : 'late';
}
export const normalize = (v: string) => v.trim().toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');
const priority = (v: Connection) => !v.current ? 0 : v.state === 'DEGRADED' ? 1 : v.state === 'CONFIGURED' ? 2 : 3;
export function incidents(items: Connection[], query: string, provider: string, filter: string) {
  const term = normalize(query);
  return items.filter(c => (!provider || c.provider === provider) && normalize(c.label + ' ' + c.provider).includes(term) &&
    (!filter || (filter === 'attention' ? priority(c) < 2 : filter === 'expired' ? !c.current : c.current && c.state === filter)))
    .sort((a,b) => priority(a) - priority(b));
}

function count(v: unknown): v is number { return v === 0 || positive(v); }
export function signalRows(raw: unknown, assets: string[]) {
  check(Array.isArray(raw));
  const seen = new Set<string>();
  return raw.map(item => {
    const v = record(item);
    check(Object.keys(v).length === 12 && isUuid(v.tracker_id) && !seen.has(v.tracker_id) &&
      isUuid(v.asset_id) && assets.includes(v.asset_id) && typeof v.asset_label === 'string' && v.asset_label.trim() &&
      validProvider(v.provider) && count(v.expected) && count(v.received) && count(v.missing) &&
      v.received + v.missing === v.expected && count(v.samples) && v.samples >= v.received && (!v.samples === !v.received) &&
      v.sufficient === (v.received >= 2) &&
      (v.sufficient ? v.coverage_permille === Math.floor(v.received * 1000 / v.expected) : v.coverage_permille === null) &&
      (v.samples ? count(v.mean_delay_ms) && count(v.peak_delay_ms) && v.mean_delay_ms <= v.peak_delay_ms :
        v.mean_delay_ms === null && v.peak_delay_ms === null));
    seen.add(v.tracker_id);
    return { tracker_id: v.tracker_id, asset_id: v.asset_id, asset_label: v.asset_label, provider: v.provider,
      expected: v.expected, received: v.received, missing: v.missing, samples: v.samples, sufficient: v.sufficient,
      coverage_permille: v.coverage_permille as number | null, mean_delay_ms: v.mean_delay_ms as number | null,
      peak_delay_ms: v.peak_delay_ms as number | null };
  });
}
