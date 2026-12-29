import { type ApiError, type CompanyTransport } from './api.js';
import { reveal, showProblem } from './forms.js';
import { type Authority } from './model.js';
import { CompanyPanel, type PanelState, type Work } from './privatepanel.js';

// B-BR-EMP-846: the day of a payment, of an advance and of a return belongs to
// the calendar of the company. The device may already be in the next day.
export function companyDay(zone = '', now = new Date()): string {
  // An older server names no zone; the day of the device is then the best offer.
  const timeZone = knownZone(zone) ? zone : undefined;
  const parts = new Intl.DateTimeFormat('en-US', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(now);
  return ['year', 'month', 'day'].map(type => parts.find(part => part.type === type)!.value).join('-');
}
export function knownZone(zone: unknown): zone is string {
  if (typeof zone !== 'string' || !zone || zone.length > 128) return false;
  try { new Intl.DateTimeFormat('en', { timeZone: zone }); return true; } catch { return false; }
}
export const dayText = (day: string): string => day.split('-').reverse().join('/');
export function dayProblem(value: string, first: string, today: string, early: string): string {
  if (!value) return 'Informe a data, com dia, mês e ano.';
  if (value > today) return 'Na empresa ainda é dia ' + dayText(today) + '. Escolha essa data ou uma anterior.';
  return value < first ? early : '';
}

type Refusal = '' | 'AFTER_TODAY' | 'TOO_EARLY';
const FIELDS = ['given_on', 'returned_on', 'paid_on'];
export abstract class DatedPanel<T extends object> extends CompanyPanel<T> {
  refusedDay: Refusal = '';
  constructor(api: CompanyTransport, render: (state: PanelState<T>) => void, lost: (message: string) => void, access: string[], initial: () => T,
    private readonly now: () => Date = () => new Date()) {
    super(api, render, lost, access, initial);
  }
  get today(): string { return companyDay(this.state.authority?.timeZone, this.now()); }
  override select(authority?: Authority): void { this.refusedDay = ''; super.select(authority); }
  protected override run(work: Work<T>, command = false): Promise<void> { this.refusedDay = ''; return super.run(work, command); }
  protected override refused(error: ApiError): string {
    return this.refusedDay ? 'Nada foi registrado. Corrija a data, como diz o aviso embaixo dela.' : super.refused(error);
  }
  // Refused data changed nothing on the server, so what was typed stays.
  // Anything else must be read again.
  protected override kept(error: ApiError): Partial<T> {
    if (error.kind !== 'invalid') return {};
    const reason = error.reasons[FIELDS.find(field => error.fields.includes(field)) ?? ''];
    this.refusedDay = reason === 'AFTER_TODAY' || reason === 'TOO_EARLY' ? reason : '';
    return this.state;
  }
}

// Ties one date control to the calendar of the company. The limits are renewed
// whenever the form is used, because it may stay open past midnight.
export function dayField(field: HTMLInputElement, today: () => string, limits: () => { first: string; early: string }) {
  const renew = () => { field.min = limits().first; field.max = today(); };
  let told = '';
  field.form!.addEventListener('focusin', renew);
  field.addEventListener('input', () => showProblem(field, ''));
  field.addEventListener('invalid', event => {
    event.preventDefault();
    showProblem(field, dayProblem(field.value, limits().first, today(), limits().early)); reveal(field);
  });
  return {
    offer(value: string) { renew(); field.value = value; showProblem(field, ''); },
    // The server refused a day that this device accepts: its clock is wrong.
    refuse(reason: Refusal) {
      if (reason === told) return;
      told = reason;
      showProblem(field, reason === 'AFTER_TODAY' ? 'Na empresa ainda não é dia ' + dayText(field.value) + '. Escolha uma data anterior e confira a data e a hora deste aparelho.' : reason && limits().early);
      if (reason) reveal(field);
    },
  };
}
