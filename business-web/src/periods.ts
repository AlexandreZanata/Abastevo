import { ApiError, type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, positive, validReason } from './reviewqueue.js';

export const STATES = { OPEN: 'Aberto', LOCKED: 'Fechado', REOPENED: 'Reaberto' };
export const STEPS = { LOCK: 'Fechamento', REOPEN: 'Reabertura', RELOCK: 'Novo fechamento' };
const CLOSE = 'fin.period.close', REOPEN = 'fin.period.reopen', ROOT = 'finance/periods/';
const validMonth = (v: unknown): v is string => typeof v === 'string' && /^(?!0000)\d{4}-(?:0[1-9]|1[0-2])$/.test(v);
const state = (revision: number): keyof typeof STATES => revision === 1 ? 'OPEN' : revision % 2 === 0 ? 'LOCKED' : 'REOPENED';
const kind = (revision: number): keyof typeof STEPS => revision === 2 ? 'LOCK' : revision % 2 ? 'REOPEN' : 'RELOCK';
function next(month: string) {
  const [year, n] = month.split('-').map(Number);
  return String(n === 12 ? year + 1 : year).padStart(4, '0') + '-' + String(n === 12 ? 1 : n + 1).padStart(2, '0') + '-01';
}
function head(raw: unknown) {
  const v = record(raw);
  check(v.time_basis === 'REPORTING_DAY' && isDataMode(v.data_mode) && validMonth(v.period) &&
    v.start_day === v.period + '-01' && v.end_day === next(v.period) && positive(v.revision) &&
    v.state === state(v.revision) && (v.state === 'OPEN' ? v.period_id === null : isUuid(v.period_id)));
  return { month: v.period, id: v.period_id, revision: v.revision, state: state(v.revision) };
}
function detail(raw: Record<string, unknown>, month: string) {
  const current = head(raw);
  check(current.month === month && Array.isArray(raw.history) && raw.history.length === current.revision - 1);
  const history = raw.history.map((value, i) => {
    const row = record(value), revision = i + 2;
    const event = kind(revision), reopening = event === 'REOPEN';
    check(row.kind === event && row.revision === revision && row.from_state === state(revision - 1) &&
      row.to_state === state(revision) && row.authority === (reopening ? REOPEN : CLOSE) &&
      typeof row.reason === 'string' && (reopening ? validReason(row.reason) : row.reason === '') &&
      isUuid(row.operation_id) && isUuid(row.actor_membership_id) && isUuid(row.actor_account_id) && instant(row.recorded_at));
    return { event, revision, operation: row.operation_id, actor: row.actor_account_id, member: row.actor_membership_id, reason: row.reason, at: row.recorded_at };
  });
  check(new Set(history.map(h => h.operation)).size === history.length);
  return { ...current, history };
}
interface PeriodState {
  items: ReturnType<typeof head>[]; cursor: string; filter: string; detail: ReturnType<typeof detail> | null;
}
export class Periods extends CompanyPanel<PeriodState> {
  constructor(api: CompanyTransport, render: (state: Periods['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [CLOSE], () => ({ items: [], cursor: '', filter: '', detail: null }));
  }
  get canChange(): boolean {
    const { detail } = this.state;
    return !!detail && this.active && this.has(detail.state === 'LOCKED' ? REOPEN : CLOSE);
  }
  async list(filter = '', append = false): Promise<void> {
    const { items, cursor } = this.state;
    if (this.locked || !['','LOCKED','REOPENED'].includes(filter) || append && (!cursor || filter !== this.state.filter)) return;
    await this.run(async (base, signal) => {
      const body = { limit: 20, ...(filter && { state: filter }), ...(append && { cursor }) };
      const raw = await this.api.privatePost(base + ROOT + 'list', body, signal);
      check(Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' && /^[a-zA-Z0-9_-]{0,2048}$/.test(raw.next_cursor));
      const rows = [...(append ? items : []), ...raw.items.map(head)];
      check(rows.every(v => v.state !== 'OPEN' && (!filter || v.state === filter)) && new Set(rows.map(v => v.month)).size === rows.length);
      return { items: rows, cursor: raw.next_cursor, filter, detail: null, message: rows.length ? 'Períodos consultados.' : 'Nenhum fechamento encontrado para este filtro.' };
    });
  }
  async next(): Promise<void> { await this.list(this.state.filter, true); }
  async read(month: string): Promise<void> {
    if (this.locked) return;
    if (!validMonth(month)) { this.message('Confira o mês e o ano.'); return; }
    await this.run(async (base, signal) => {
      const value = detail(await this.api.privatePost(base + ROOT + month + '/read', {}, signal), month);
      return { detail: value, message: 'Situação confirmada pelo servidor.' };
    });
  }
  async change(reason: string, operation: string): Promise<void> {
    const selected = this.state.detail;
    if (!selected || this.locked || !this.canChange || !isUuid(operation)) return;
    const reopening = selected.state === 'LOCKED';
    if (reopening ? !validReason(reason) : reason !== '') {
      this.message('Informe o motivo da reabertura em até 280 caracteres.'); return;
    }
    const body = { schema_version: 1, operation_id: operation, revision: selected.revision, ...(reopening ? { reason } : {}) };
    const month = selected.month, revision = selected.revision + 1;
    await this.run(async (base, signal, received) => {
      const path = base + ROOT + month + '/';
      let conflict = false, periodID = selected.id;
      try {
        const ack = await this.api.privatePost(path + (reopening ? 'reopen' : 'close'), body, signal);
        check(ack.period === month && isUuid(ack.period_id) && (!periodID || periodID === ack.period_id) &&
          isDataMode(ack.data_mode) && typeof ack.replayed === 'boolean' && ack.revision === revision &&
          ack.kind === kind(revision) && ack.state === state(revision) && instant(ack.recorded_at));
        periodID = ack.period_id;
      } catch (error) {
        if (!(error instanceof ApiError) || error.kind !== 'conflict') throw error;
        conflict = true;
      }
      received(); check(!signal.aborted);
      const current = detail(await this.api.privatePost(path + 'read', {}, signal), month);
      check(conflict || current.id === periodID && current.history[revision - 2]?.operation === operation);
      return { detail: current, items: [], cursor: '', message: conflict ? 'O período mudou. Confira a situação atual antes de continuar.' :
        reopening ? 'Reabertura confirmada no histórico.' : STEPS[kind(revision)] + ' confirmado no histórico.' };
    }, true);
  }
}
