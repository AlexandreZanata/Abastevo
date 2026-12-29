import { type CompanyTransport } from './api.js';
import { dateTime, instant as local } from './format.js';
import { type Authority, isDataMode, record } from './model.js';
import { CompanyPanel, controls } from './privatepanel.js';
import { check, instant, known } from './reviewqueue.js';

const MANAGE = 'org.settings.manage';
export const POLICY = { OFF: 'Desligada: nenhuma localização de viagem', OPTIONAL: 'Opcional: o motorista escolhe em cada viagem', EXPECTED: 'Esperada: a empresa pede a localização da viagem' };
export interface Policy { revision: number; policy: keyof typeof POLICY; notice: string; noticeFrom: string; from: string; now: keyof typeof POLICY }
interface State { current: Policy | null }

export function parsePolicy(raw: unknown): Policy {
  const v = record(raw), now = record(v.in_force);
  check(Number.isSafeInteger(v.revision) && Number(v.revision) >= 0 && known(POLICY, v.policy) && known(POLICY, now.policy) && isDataMode(v.data_mode) &&
    (v.notice_version === null || typeof v.notice_version === 'string' && /^[a-z0-9][a-z0-9._-]{0,63}$/.test(v.notice_version)) &&
    [v.notice_in_force_at, v.effective_at].every(at => at === null || instant(at)));
  return { revision: Number(v.revision), policy: v.policy, notice: v.notice_version === null ? '' : String(v.notice_version), noticeFrom: v.notice_in_force_at === null ? '' : String(v.notice_in_force_at), from: v.effective_at === null ? '' : String(v.effective_at), now: now.policy };
}

// B-BR-EMP-467/468: location of a trip needs a notice the team already received.
export class TrackingPolicy extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: TrackingPolicy['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], () => ({ current: null }));
  }
  // The server keeps trip location closed to a pilot company.
  override select(authority?: Authority): void { super.select(authority?.organization.dataMode === 'PILOT' ? undefined : authority); }
  async #read(base: string, signal: AbortSignal): Promise<Policy> { return parsePolicy(await this.api.privatePost(base + 'tracking/policy/read', {}, signal)); }
  async load(): Promise<void> {
    if (!this.locked) await this.run(async (base, signal) => ({ current: await this.#read(base, signal), message: '' }));
  }
  async save(policy: string, notice: string, noticeFrom: string, operation: string): Promise<void> {
    const { current } = this.state;
    if (this.locked || !this.active || !current || !known(POLICY, policy)) return;
    const off = policy === 'OFF';
    if (!off && (!/^[a-z0-9][a-z0-9._-]{0,63}$/.test(notice) || !instant(noticeFrom) || Date.parse(noticeFrom) > Date.now())) {
      this.message('Informe a versão do aviso (letras minúsculas, números, ponto, hífen) e uma data em que ele já valia.'); return;
    }
    const body = { schema_version: 1, operation_id: operation, ...(current.revision && { revision: current.revision }), policy, ...(!off && { notice_version: notice, notice_in_force_at: noticeFrom }) };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'tracking/policy/change', body, signal);
      check(raw.policy === policy && Number.isSafeInteger(raw.revision) && Number(raw.revision) > current.revision && typeof raw.replayed === 'boolean');
      received();
      return { current: await this.#read(base, signal), message: 'Regra salva. Viagens já iniciadas continuam com a regra anterior.' };
    }, true);
  }
}

export function mountTrackingPolicy(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'gps');
  title.textContent = 'Regra de localização das viagens';
  button(heading, 'load', 'Consultar regra', () => { void c.load(); });
  make(panel, 'p', '', 'A localização só é registrada durante uma viagem e o motorista sempre vê quando está ligada. Avise a equipe antes de ligar.', 'field-help');
  const facts = make(panel, 'p', 'facts'), edit = form(panel, 'edit'), grid = area(edit, 'field-grid');
  const policy = select(grid, 'policy', 'Nova regra', POLICY), notice = input(grid, 'notice', 'Versão do aviso à equipe'), from = input(grid, 'notice-from', 'O aviso vale desde', 'datetime-local');
  notice.maxLength = 64; button(edit, 'save', 'Salvar regra');
  const needs = () => { for (const el of [notice, from]) { el.required = policy.value !== 'OFF'; el.parentElement!.hidden = policy.value === 'OFF'; } };
  let shown = -1;
  const c = new TrackingPolicy(api, state => {
    const { current } = state;
    facts.hidden = !current; edit.hidden = !current || !c.active;
    if (current && current.revision !== shown) { shown = current.revision; edit.reset(); policy.value = current.policy; notice.value = current.notice; needs(); }
    if (!current) shown = -1;
    if (current) facts.textContent = 'Em vigor: ' + POLICY[current.now] + (current.from ? ' · Desde ' + dateTime(current.from) : '') + (current.notice ? ' · Aviso ' + current.notice : '');
    update(state, c.retryable);
  }, lost);
  retry.onclick = () => { void c.retry(); }; policy.onchange = needs;
  edit.onsubmit = e => {
    e.preventDefault();
    if (!c.locked && browser.confirm('Mudar a regra de localização para “' + POLICY[policy.value as keyof typeof POLICY] + '”?')) void c.save(policy.value, notice.value.trim(), local(from.value), browser.crypto.randomUUID());
  };
  return c;
}
