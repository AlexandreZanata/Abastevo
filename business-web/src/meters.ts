import { ApiError, type CompanyTransport } from './api.js';
import { type Asset, type Meter } from './fleet.js';
import { isDataMode, type Authority, isUuid, record, may, validOrganization } from './model.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';
import { reading } from './tripreviews.js';

export const KINDS = { ODOMETER: 'Hodômetro', HOUR_METER: 'Horímetro' };
export const ORIGINS = { TRIP_START: 'Início de viagem', TRIP_END: 'Fim de viagem', HANDOVER: 'Troca de condutor', FUELING: 'Abastecimento',
  CHECKLIST: 'Inspeção', MAINTENANCE: 'Manutenção', STANDALONE: 'Avulsa', IMPORT: 'Importação', METER_INSTALLATION: 'Instalação', METER_REMOVAL: 'Remoção' };
export const METHODS = { TYPED: 'Digitada', TYPED_WITH_PHOTO: 'Digitada com foto', IMPORTED: 'Importada', INTEGRATION: 'Integração' };
export const STATES = { VALID: 'Válida', SUSPECT: 'Suspeita', VOIDED: 'Anulada' };
export const FLAGS = { READING_BELOW_PREVIOUS: 'Abaixo da leitura anterior', READING_ABOVE_NEXT: 'Acima da leitura seguinte',
  IMPLAUSIBLE_RATE: 'Variação incomum', FUTURE_INSTANT: 'Horário no futuro', POSSIBLE_ROLLOVER: 'Possível virada do medidor' };
export const ACTIONS = { SUPERSEDE: 'Corrigir leitura', VOID: 'Anular leitura', CONFIRM: 'Confirmar leitura', CONFIRM_ROLLOVER: 'Confirmar virada do medidor' };
export const CLOSURES = { RESET: 'reinício do medidor', REPLACE: 'troca do medidor', ROLLOVER: 'virada do medidor' };
const CAPTURE = { WEB_SESSION: 'Painel da empresa', ENROLLED_DEVICE: 'Dispositivo cadastrado' };
type Kind = keyof typeof KINDS;
type Decision = keyof typeof ACTIONS;
type Json = Record<string, unknown>;
type Target = Pick<Asset, 'id' | 'name'>;
const max = { ODOMETER: 1_000_000_000_000, HOUR_METER: 3_600_000_000 };
const units = { ODOMETER: 'm', HOUR_METER: 's' };
const count = (v: unknown, limit: number): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v) && Number(v) <= limit;
const revision = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 && v <= 1_000_000;
export function baseValue(kind: Kind, input: string): string {
  if (kind === 'HOUR_METER' && input.includes(':')) {
    const parts = /^(\d{1,7}):([0-5]\d)(?::([0-5]\d))?$/.exec(input.trim());
    check(parts);
    const seconds = Number(parts[1]) * 3600 + Number(parts[2]) * 60 + Number(parts[3] ?? 0);
    check(seconds <= max[kind]); return String(seconds);
  }
  return reading(kind, input).value;
}
const km = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 3 });
export function formatMeter(kind: Kind, value: string) {
  const n = Number(value);
  return kind === 'ODOMETER' ? km.format(n / 1000) + ' km' : Math.floor(n / 3600) + ' h ' + Math.floor(n / 60) % 60 + ' min ' + n % 60 + ' s';
}
export function readingData(v: Json, kind: Kind) {
  check(known(KINDS, kind) && count(v.value, max[kind]) && instant(v.occurred_at) && known(ORIGINS, v.origin) &&
    known(METHODS, v.method) && validReason(v.entry_zone) && typeof v.device_offset_seconds === 'number' &&
    Number.isSafeInteger(v.device_offset_seconds) && Math.abs(v.device_offset_seconds) <= 86400);
  return { value: v.value, at: v.occurred_at, origin: v.origin, method: v.method, zone: v.entry_zone, offset: v.device_offset_seconds };
}
function source(v: Json, kind: Kind) {
  const capture = record(v.capture);
  check(isUuid(v.id) && isUuid(v.author_membership_id) && isUuid(capture.id) && known(CAPTURE, capture.kind) && instant(v.received_at));
  // Keep the capture channel, never retain a session ID or a device identifier.
  return { ...readingData(v, kind), id: v.id, author: v.author_membership_id, channel: CAPTURE[capture.kind], received: v.received_at };
}
function status(v: Json) {
  check(revision(v.revision) && known(STATES, v.state) && Array.isArray(v.flags));
  const flags = v.flags.map(flag => { check(known(FLAGS, flag)); return flag; });
  check(new Set(flags).size === flags.length && (v.state !== 'SUSPECT' || flags.length));
  return { revision: v.revision, state: v.state, flags };
}
// The period of the meter in which a reading counts. A reset, a replacement or
// a rollover closes it, with the value recorded then when it is known.
function period(raw: unknown, kind: Kind) {
  if (raw === undefined) return null;
  const v = record(raw);
  check(isUuid(v.id) && instant(v.opened_at));
  if (v.closed_at === null) { check(v.change === null && v.closing_value === null); return { id: v.id, from: v.opened_at, closed: null }; }
  check(instant(v.closed_at) && known(CLOSURES, v.change) && (v.closing_value === null || count(v.closing_value, max[kind] + 1)));
  return { id: v.id, from: v.opened_at, closed: { at: v.closed_at, change: v.change, value: v.closing_value } };
}
export function parseReading(raw: unknown, kind: Kind, queue = false) {
  const v = record(raw);
  check(known(STATES, v.recorded_state) && typeof v.retroactive === 'boolean' && (v.reason === null || validReason(v.reason)) &&
    (v.superseded_by === null || isUuid(v.superseded_by)) && (v.supersedes === null || isUuid(v.supersedes)));
  const near = (raw: unknown) => {
    if (raw === null) return null;
    const n = record(raw);
    check(isUuid(n.id) && n.id !== v.id && count(n.value, max[kind]) && instant(n.occurred_at));
    return { id: n.id, value: n.value, at: n.occurred_at };
  };
  const previous = near(v.previous_valid), next = near(v.next_valid);
  check(!queue || v.previous_reading_id === (previous?.id ?? null) && v.next_reading_id === (next?.id ?? null));
  return { ...source(v, kind), ...status(v), original: v.recorded_state, reason: v.reason, retroactive: v.retroactive,
    replacement: v.superseded_by, replaces: v.supersedes, previous, next, period: period(v.segment, kind) };
}
export function latest(raw: Json, asset: string, meter: Meter) {
  check(isDataMode(raw.data_mode) && raw.id === meter.id && raw.asset_id === asset && isUuid(raw.segment_id) &&
    known(KINDS, raw.kind) && raw.kind === meter.kind && raw.unit === units[raw.kind] && validReason(raw.label) &&
    instant(raw.installed_at) && (raw.removed_at === undefined || instant(raw.removed_at)) &&
    (raw.modulus === undefined || count(raw.modulus, max[raw.kind] + 1) && raw.modulus !== '0'));
  const current = raw.latest === undefined ? null : record(raw.latest);
  if (current) check(current.state === 'VALID');
  check(isUuid(raw.opening_reading_id) && positive(raw.segments) && raw.segments <= 1_000_000);
  return { id: meter.id, kind: raw.kind, label: raw.label, segment: raw.segment_id, installed: raw.installed_at, removed: raw.removed_at,
    anchor: raw.opening_reading_id, segments: raw.segments, modulus: raw.modulus, current: current ? source(current, raw.kind) : null };
}
type Row = ReturnType<typeof parseReading>;
// What a decision does to the use between the neighbours, in the meter's own
// unit. A value that does not fit between them says so before it is sent.
export function effect(item: Row, meter: Latest, decision: Decision | '', text: string): string {
  const { previous, next } = item, end = next ? null : item.period?.closed?.value, use = (a: string, b: string) => formatMeter(meter.kind, String(Number(b) - Number(a)));
  if (!decision) return '';
  if (decision === 'CONFIRM_ROLLOVER') return 'O medidor voltou a zero depois da leitura anterior.';
  let value = item.value;
  if (decision === 'VOID') return previous && next ? 'Sem esta leitura, o uso entre a anterior e a seguinte é ' + use(previous.value, next.value) + '.' : 'Sem esta leitura, este trecho fica sem uso calculado.';
  if (decision === 'SUPERSEDE') try { value = baseValue(meter.kind, text); } catch { return text.trim() ? 'Confira o valor da leitura.' : ''; }
  if (previous && Number(value) < Number(previous.value)) return 'Este valor fica abaixo da leitura anterior e continuará suspeito.';
  if (next && Number(value) > Number(next.value)) return 'Este valor fica acima da leitura seguinte e continuará suspeito.';
  if (end && Number(value) > Number(end)) return 'Este valor fica acima do valor registrado no encerramento do período e continuará suspeito.';
  return ['Uso calculado', previous && use(previous.value, value) + ' desde a anterior', next && use(value, next.value) + ' até a seguinte', end && use(value, end) + ' até o encerramento'].filter(Boolean).join(' · ') + '.';
}
type Latest = ReturnType<typeof latest>;
export function choices(item: Row, meter: Latest): Decision[] {
  const closed = item.period?.closed, end = item.next?.value ?? closed?.value, value = Number(item.value);
  // The stored alerts may be older than the end of the period.
  const outside = closed && (item.previous && value < Number(item.previous.value) || end && value > Number(end));
  // What was valid when its period closed is not decided again.
  if ((closed ? item.state !== 'SUSPECT' : meter.removed) || item.id === meter.anchor || item.state === 'VOIDED' || item.replacement ||
      item.origin === 'METER_INSTALLATION' || item.origin === 'METER_REMOVAL' || item.revision >= 1_000_000) return [];
  const result: Decision[] = ['SUPERSEDE', 'VOID'];
  if (item.state === 'SUSPECT') {
    if (!outside && item.flags.every(f => f === 'IMPLAUSIBLE_RATE' || f === 'FUTURE_INSTANT')) result.push('CONFIRM');
    if (item.flags.includes('POSSIBLE_ROLLOVER') && meter.modulus && !item.next && !closed) result.push('CONFIRM_ROLLOVER');
  }
  return result;
}

interface Session {
  phase: 'closed' | 'idle' | 'loading' | 'ready' | 'failed'; authority: Authority | null; message: string;
  // The last command was refused because the record had changed.
  changed?: boolean;
}
type Work = (org: string, signal: AbortSignal) => Promise<void>;
// A retry owns the captured operation and its original scope. A completed
// command can only retry a subsequent read, including after a CAS conflict.
export class MeterSession<S extends Session> {
  state: S;
  #scope = new AbortController();
  #retry: Work | null = null;
  #writing = false;
  constructor(protected readonly api: CompanyTransport, private readonly draw: () => void, private readonly lost: (message: string) => void,
    private readonly initial: () => S) { this.state = initial(); }
  get locked() { return !this.state.authority || this.state.phase === 'loading' || this.#writing; }
  get retryable() { return this.#retry !== null; }
  protected show(patch: Partial<S>) { this.state = { ...this.state, ...patch }; this.draw(); }
  clear() {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null; this.#writing = false;
    this.state = this.initial(); this.draw();
  }
  async retry() { if (this.#retry && this.state.phase === 'failed') await this.run(this.#retry, this.#writing); }
  protected async run(task: Work, writing = false) {
    const { authority } = this.state;
    if (!authority || this.state.phase === 'loading') return;
    const signal = this.#scope.signal;
    this.#retry = null; this.#writing = writing;
    this.state = { ...this.state, phase: 'loading', message: '' }; this.draw();
    try { await task(authority.organization.id, signal); } catch (error) {
      if (signal.aborted) return;
      if (error instanceof ApiError) {
        if (['fresh','unauthenticated','denied'].includes(error.kind)) {
          this.clear(); this.lost('Não foi possível confirmar seu acesso aos medidores. Entre novamente.'); return;
        }
        if (error.kind === 'invalid' || error.kind === 'conflict' || error.kind === 'review') {
          this.#writing = false;
          const message = error.code === 'SELF_APPROVAL' ? 'A leitura deve ser analisada por outra pessoa.' :
            error.code === 'AMENDMENT_REQUIRED' ? 'Este registro já foi aprovado e exige uma retificação antes de alterar a leitura.' :
            'O servidor recusou a alteração. Atualize os dados e confira os campos.';
          this.state = { ...this.state, phase: 'failed', message }; this.draw(); return;
        }
      }
      this.#retry = task;
      this.state = { ...this.state, phase: 'failed', message: writing ? 'Sem confirmação. Tente novamente com a mesma operação.' :
        'Não foi possível atualizar os dados. Consulte novamente.' }; this.draw();
    }
  }
  protected async write(path: string, input: Json, verify: (ack: Json, operation: string) => string, reload: (message: string) => Promise<void>) {
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), ...input };
    this.state = { ...this.state, changed: false };
    await this.run(async (org, signal) => {
      let message = '';
      try {
        const raw = await this.api.privatePost('/v1/orgs/' + org + '/' + path, body, signal);
        if (signal.aborted) return;
        check(typeof raw.replayed === 'boolean'); message = verify(raw, body.operation_id);
      } catch (error) {
        if (!(error instanceof ApiError) || error.kind !== 'conflict' || error.code === 'AMENDMENT_REQUIRED' || error.code === 'SELF_APPROVAL') throw error;
        message = 'O registro mudou. Confira os dados atuais antes de decidir novamente.';
        this.state = { ...this.state, changed: true };
      }
      if (signal.aborted) return;
      this.#writing = false; this.state = { ...this.state, phase: 'idle' };
      await reload(message);
      if (!signal.aborted && this.state.phase === 'failed' && this.#retry) {
        this.state = { ...this.state, message: message + ' ' + this.state.message }; this.draw();
      }
    }, true);
  }
}

export type Change = { change: 'RESET'; at: string; before: string; after: string } |
  { change: 'REPLACE'; at: string; label: string; final: string; unknown: boolean; opening: string; modulus: string };
interface View extends Session {
  asset: Target | null; meters: Meter[]; latest: Latest | null; items: Row[]; filter: string; cursor: string; evaluated: string;
}
const path = (asset: string, meter: string) => 'fleet/assets/' + asset + '/meters/' + meter + '/';
export class Meters extends MeterSession<View> {
  constructor(api: CompanyTransport, draw: () => void, lost: (message: string) => void, private readonly reloadVehicle?: (id: string, message: string) => Promise<void>) {
    super(api, draw, lost, () => ({ phase: 'closed', authority: null, asset: null, meters: [], items: [], latest: null, filter: '', evaluated: '', cursor: '', message: '' }));
  }
  get canCorrect() { return may(this.state.authority, 'meter.reading.correct'); }
  open(authority: Authority, asset: Target, meters: Meter[]) {
    this.clear();
    if (!isUuid(authority.accountId) || !validOrganization(authority.organization) || !may(authority, 'fleet.asset.read') || !isUuid(asset.id) ||
      !meters.length || !meters.every(m => isUuid(m.id) && known(KINDS, m.kind)) || new Set(meters.map(m => m.id)).size !== meters.length) return;
    this.show({ phase: 'idle', authority, asset: { id: asset.id, name: asset.name }, meters: meters.map(m => ({ id: m.id, label: m.label, kind: m.kind, removed_at: m.removed_at })) });
  }
  async list(meterId: string, filter = '', next = false, message = '') {
    const { asset, meters, cursor, latest: current } = this.state;
    const meter = meters.find(m => m.id === meterId);
    const queue = filter === 'QUEUE';
    if (this.locked || !asset || !meter || (queue ? !this.canCorrect : filter && !known(STATES, filter)) ||
        next && (!cursor || meterId !== current?.id || filter !== this.state.filter)) return;
    this.show({ latest: null, items: [], filter, cursor: '', evaluated: '' });
    await this.run(async (org, signal) => {
      const root = '/v1/orgs/' + org + '/' + path(asset.id, meterId);
      // A removed meter has no current value, so its history describes it.
      const head = meter.removed_at ? null : await this.api.privatePost(root + 'latest', {}, signal);
      if (signal.aborted) return;
      const route = queue ? 'readings/suspect/list' : 'readings/list';
      const page = await this.api.privatePost(root + route, { limit: 20, ...(!queue && filter && { state: filter }), ...(next && { cursor }) }, signal);
      if (signal.aborted) return;
      check(isDataMode(page.data_mode) && instant(page.evaluated_at) && Array.isArray(page.items) && page.items.length <= 20 &&
        typeof page.next_cursor === 'string' && page.next_cursor.length <= 8192 && (!next || page.next_cursor !== cursor));
      const data = latest(head ?? record(page.meter), asset.id, meter);
      const items = page.items.map(v => parseReading(v, data.kind, queue));
      check(new Set(items.map(i => i.id)).size === items.length && items.every(i => !filter || i.state === (queue ? 'SUSPECT' : filter)));
      this.show({ phase: 'ready', latest: data, items, filter, message, cursor: page.next_cursor, evaluated: page.evaluated_at });
    });
  }
  async change(input: Change) {
    const { asset, latest: meter } = this.state;
    if (this.locked || !this.canCorrect || !asset || !meter || meter.removed || meter.segments >= 1_000_000) return;
    const body: Json = { revision: meter.segments, change: input.change, kind: meter.kind };
    try {
      const date = new Date(input.at);
      check(Number.isFinite(date.getTime()));
      Object.assign(body, { occurred_at: date.toISOString(), entry_zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
        device_offset_seconds: -date.getTimezoneOffset() * 60 });
      const oldValue = (text: string) => {
        const v = baseValue(meter.kind, text);
        check(!meter.modulus || BigInt(v) < BigInt(meter.modulus));
        return v;
      };
      if (input.change === 'REPLACE') {
        check(validReason(input.label) && Boolean(input.unknown) === !input.final.trim());
        if (input.unknown) body.final_unknown = true;
        else body.final_value = oldValue(input.final);
        body.label = input.label.trim(); body.opening_value = baseValue(meter.kind, input.opening);
        if (input.modulus) {
          const modulus = baseValue(meter.kind, input.modulus);
          check(BigInt(modulus) > BigInt(String(body.opening_value))); body.modulus = modulus;
        }
      } else {
        check(input.change === 'RESET');
        body.before_value = oldValue(input.before); body.after_value = oldValue(input.after);
      }
    } catch {
      this.show({ message: 'Confira o instante e as leituras. Cada valor precisa ficar abaixo do limite do respectivo medidor.' }); return;
    }
    let changedMeter = false;
    await this.write(path(asset.id, meter.id) + 'change', body, raw => {
      const usage = record(raw.implied_usage), swap = input.change === 'REPLACE';
      check(isDataMode(raw.data_mode) && raw.asset_id === asset.id && raw.meter_id === meter.id && raw.change === input.change &&
        raw.closed_segment_id === meter.segment && isUuid(raw.opened_segment_id) && raw.opened_segment_id !== meter.segment &&
        isUuid(raw.opening_reading_id) && positive(raw.segments) && instant(raw.at) && Date.parse(raw.at) === Date.parse(String(body.occurred_at)) &&
        raw.opening_value === (swap ? body.opening_value : body.after_value) &&
        raw.closing_value === (swap ? body.final_value ?? null : body.before_value) &&
        (swap ? isUuid(raw.new_meter_id) && raw.new_meter_id !== meter.id : raw.new_meter_id === null));
      changedMeter = swap;
      const outcome = swap ? 'Troca de medidor registrada.' : 'Reinício do medidor registrado.';
      if (body.final_unknown) {
        check(usage.status === 'INSUFFICIENT_DATA' && usage.reason === 'METER_GAP' && usage.value === null);
        return outcome + ' Dados insuficientes para calcular o uso final.';
      }
      check(usage.status === 'OK' && count(usage.value, max[meter.kind]));
      return outcome + ' Uso calculado de ' + formatMeter(meter.kind, usage.value) + '.';
    }, message => changedMeter && this.reloadVehicle ? this.reloadVehicle(asset.id, message) : this.list(meter.id, '', false, message));
  }
  async decide(id: string, decision: Decision, reason: string, value = '', correctedAt = '') {
    const { asset, latest: meter, items, filter } = this.state;
    const item = items.find(i => i.id === id);
    if (this.locked || !this.canCorrect || !meter || !asset || !item || !choices(item, meter).includes(decision)) return;
    if (!validReason(reason)) { this.show({ message: 'Informe um motivo de até 280 caracteres.' }); return; }
    const body: Json = { decision, reason, revision: item.revision };
    if (decision === 'SUPERSEDE') {
      try {
        const corrected = baseValue(meter.kind, value);
        check(!meter.modulus || Number(corrected) < Number(meter.modulus));
        Object.assign(body, { kind: meter.kind, value: corrected });
        if (correctedAt) {
          const date = new Date(correctedAt);
          check(Number.isFinite(date.getTime()));
          Object.assign(body, { occurred_at: date.toISOString(), entry_zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
            device_offset_seconds: -date.getTimezoneOffset() * 60 });
        }
      } catch { this.show({ message: 'Confira a leitura, a precisão, o limite do medidor e o horário.' }); return; }
    }
    await this.write(path(asset.id, meter.id) + 'readings/' + id + '/decide', body, raw => {
      const target = record(raw.reading), state = status(target);
      check(isDataMode(raw.data_mode) && raw.asset_id === asset.id && raw.meter_id === meter.id && raw.decision === decision &&
        target.reading_id === id && state.revision === item.revision + 1 &&
        state.state === (decision === 'VOID' || decision === 'SUPERSEDE' ? 'VOIDED' : 'VALID') && Array.isArray(raw.reevaluated));
      if (decision === 'SUPERSEDE') {
        const corrected = record(raw.replacement);
        check(isUuid(corrected.reading_id) && corrected.reading_id !== id && status(corrected).state !== 'VOIDED');
        if (corrected.state === 'SUSPECT') return 'Correção registrada. A leitura corrigida ainda tem alertas.';
      } else check(raw.replacement === null);
      if (decision === 'CONFIRM_ROLLOVER') {
        const boundary = record(raw.boundary), usage = record(boundary.implied_usage);
        check(boundary.meter_id === meter.id && boundary.closed_segment_id === meter.segment && count(usage.value, max[meter.kind] + 1));
        return 'Virada confirmada. Uso calculado de ' + formatMeter(meter.kind, usage.value) + '.';
      }
      return 'Decisão registrada. Leituras reavaliadas pelo servidor · ' + raw.reevaluated.length + '.';
    }, message => this.list(meter.id, filter, false, message));
  }
}
