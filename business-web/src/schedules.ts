import { type ApiError, type CompanyTransport } from './api.js';
import { FORMATS } from './exports.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';

// B-BR-EMP-857..859: the three reports that may be sent by schedule. The server
// decides who may; this only offers what it would accept.
const ROOT = 'reports/schedules/', EXPORT = 'rpt.export.run';
export const MAX_RECIPIENTS = 10;
export const KINDS = ['rpt.period_summary.pdf', 'rpt.trip_logbook.pdf', 'rpt.fueling_statement.pdf'] as const;
export const CADENCES = { WEEKLY: 'Semanal (segunda-feira, 6h)', MONTHLY: 'Mensal (dia 1, 6h)' };
export const STATES = { ACTIVE: 'Ativo', PAUSED: 'Pausado', ENDED: 'Encerrado' };
export const PAUSES = {
  OWNER_PAUSED: 'Pausado por uma pessoa autorizada.', OWNER_RIGHTS_LOST: 'O responsável perdeu o acesso necessário.',
  REPORT_KIND_UNSUPPORTED: 'Esse tipo de relatório não pode mais ser agendado.',
};
export const ACTIONS = { RESUME: 'Retomar', PAUSE: 'Pausar', END: 'Encerrar' };
export type Action = keyof typeof ACTIONS;
export interface Schedule { id: string; owner: string; kind: string; cadence: string; recipients: string[]; state: keyof typeof STATES; reason: string; revision: number; next: string; last: string }
export interface Candidate { id: string; name: string; kinds: string[] }
export interface Choice { kind: string; cadence: string; recipients: string[] }
interface State { enabled: boolean; schedules: Schedule[] | null; candidates: Candidate[] }

const text = (v: unknown, max = 64): v is string => typeof v === 'string' && v.length <= max;
const texts = (v: unknown, max: number): v is string[] => Array.isArray(v) && v.length <= max && v.every(x => text(x));
const moment = (v: unknown): v is string => v === '' || instant(v);
export function parseSchedule(raw: unknown): Schedule {
  const v = record(raw), recipients = v.recipient_membership_ids ?? [];
  // A row stored before this feature may name a kind or recipients of its own.
  check(isUuid(v.id) && isUuid(v.owner_membership_id) && text(v.report_kind) && v.report_kind !== '' && text(v.cadence) && texts(recipients, 100) &&
    known(STATES, v.state) && text(v.pause_reason) && positive(v.revision) && moment(v.next_due_at) && moment(v.last_run_at));
  return { id: v.id, owner: v.owner_membership_id, kind: v.report_kind, cadence: v.cadence, recipients, state: v.state, reason: v.pause_reason,
    revision: v.revision, next: v.next_due_at, last: v.last_run_at };
}
export function parseSchedules(raw: unknown): State & { schedules: Schedule[] } {
  const v = record(raw);
  check(isDataMode(v.data_mode) && typeof v.enabled === 'boolean' && Array.isArray(v.schedules) && v.schedules.length <= 100 &&
    Array.isArray(v.candidates) && v.candidates.length <= 100);
  return { enabled: v.enabled, schedules: v.schedules.map(parseSchedule), candidates: v.candidates.map(entry => {
    const c = record(entry);
    check(isUuid(c.membership_id) && text(c.name, 200) && texts(c.report_kinds, KINDS.length));
    return { id: c.membership_id, name: c.name, kinds: c.report_kinds };
  }) };
}

export class Schedules extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Schedules['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [EXPORT], () => ({ enabled: false, schedules: null, candidates: [] }));
  }
  protected override refused(error: ApiError): string {
    if (error.kind === 'invalid') return 'Confira os destinatários: cada um precisa estar ativo e ter acesso ao relatório.';
    if (error.kind === 'conflict') return 'O agendamento mudou ou a empresa já tem 20 agendamentos não encerrados. Consulte de novo.';
    return super.refused(error);
  }
  protected override kept(error: ApiError): Partial<State> {
    const { enabled, schedules, candidates } = this.state;
    return error.kind === 'invalid' || error.kind === 'denied' ? { enabled, schedules, candidates } : {};
  }
  /** The kinds whose data this person reads for the whole company. */
  kinds(): [string, string][] {
    return KINDS.filter(kind => this.whole(EXPORT) && this.whole(FORMATS[kind][1])).map(kind => [kind, FORMATS[kind][0]]);
  }
  mine(schedule: Schedule): boolean { return schedule.owner === this.state.authority?.organization.membershipId; }
  actions(schedule: Schedule): Action[] {
    if (!this.active || schedule.state === 'ENDED') return [];
    // Only the owner resumes; a stored active row without a due instant waits for that too.
    const waiting = schedule.state === 'PAUSED' || !schedule.next;
    const resume = waiting && this.state.enabled && this.mine(schedule) && (KINDS as readonly string[]).includes(schedule.kind);
    return [...(resume ? ['RESUME' as const] : []), ...(schedule.state === 'ACTIVE' ? ['PAUSE' as const] : []), 'END'];
  }
  async #read(base: string, signal: AbortSignal): Promise<State & { schedules: Schedule[] }> {
    return parseSchedules(await this.api.privatePost(base + ROOT + 'list', {}, signal));
  }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const read = await this.#read(base, signal);
      return { ...read, message: !read.enabled ? 'Os agendamentos estão desligados no momento. Nenhum relatório é enviado.'
        : read.schedules.length ? 'Agendamentos consultados.' : 'Nenhum agendamento.' };
    });
  }
  async #save(command: { operation_id: string } & Record<string, unknown>, message: string) {
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + 'save', { schema_version: 1, ...command }, signal);
      parseSchedule(ack.schedule);
      check(typeof ack.replayed === 'boolean' && ack.operation_id === command.operation_id);
      received(); check(!signal.aborted);
      return { ...await this.#read(base, signal), message };
    }, true);
  }
  async create(choice: Choice, operation: string) {
    const { enabled, schedules, candidates } = this.state, { kind, cadence, recipients } = choice;
    if (this.locked || !this.active || !enabled || !schedules || !isUuid(operation)) return;
    if (!this.kinds().some(([key]) => key === kind) || !known(CADENCES, cadence)) { this.message('Escolha o relatório e a frequência.'); return; }
    if (!recipients.length || recipients.length > MAX_RECIPIENTS || new Set(recipients).size !== recipients.length ||
        !recipients.every(id => candidates.some(c => c.id === id && c.kinds.includes(kind)))) {
      this.message('Escolha de 1 a ' + MAX_RECIPIENTS + ' destinatários com acesso a esse relatório.'); return;
    }
    await this.#save({ operation_id: operation, action: 'CREATE', report_kind: kind, cadence, recipient_membership_ids: recipients },
      'Agendamento criado. Cada destinatário é avisado quando o seu arquivo estiver pronto.');
  }
  async change(id: string, action: Action, operation: string) {
    const schedule = this.state.schedules?.find(s => s.id === id);
    if (this.locked || !schedule || !this.actions(schedule).includes(action) || !isUuid(operation)) return;
    await this.#save({ operation_id: operation, action, schedule_id: id, revision: schedule.revision },
      { RESUME: 'Agendamento retomado.', PAUSE: 'Agendamento pausado.', END: 'Agendamento encerrado.' }[action]);
  }
}
