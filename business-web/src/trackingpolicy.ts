import { type CompanyTransport } from './api.js';
import { dateTime, instant as local } from './format.js';
import { type Authority, isDataMode, record } from './model.js';
import { CompanyPanel, controls } from './privatepanel.js';
import { check, instant, known } from './reviewqueue.js';

const MANAGE = 'org.settings.manage';
export const POLICY = { OFF: 'Desligada: nenhuma localização de viagem', OPTIONAL: 'Opcional: o motorista escolhe em cada viagem', EXPECTED: 'Esperada: a empresa pede a localização da viagem' };
export interface Policy { revision: number; stationaryHours: number; policy: keyof typeof POLICY; notice: string; noticeFrom: string; from: string; now: keyof typeof POLICY }
interface State { current: Policy | null }

function validHours(hours: unknown): hours is number {
  return Number.isSafeInteger(hours) && Number(hours) >= 0 && Number(hours) <= 12;
}

export function parsePolicy(raw: unknown): Policy {
  const v = record(raw), now = record(v.in_force);
  check((v.stationary_hours === undefined || validHours(v.stationary_hours)) && Number.isSafeInteger(v.revision) && Number(v.revision) >= 0 && known(POLICY, v.policy) && known(POLICY, now.policy) && isDataMode(v.data_mode) &&
    (v.notice_version === null || typeof v.notice_version === 'string' && /^[a-z0-9][a-z0-9._-]{0,63}$/.test(v.notice_version)) &&
    [v.notice_in_force_at, v.effective_at].every(at => at === null || instant(at)));
  return { revision: Number(v.revision), stationaryHours: Number(v.stationary_hours ?? 4), policy: v.policy, notice: v.notice_version === null ? '' : String(v.notice_version), noticeFrom: v.notice_in_force_at === null ? '' : String(v.notice_in_force_at), from: v.effective_at === null ? '' : String(v.effective_at), now: now.policy };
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
  async save(policy: string, notice: string, noticeFrom: string, operation: string, stationaryHours?: number): Promise<void> {
    const { current } = this.state;
    if (this.locked || !this.active || !current || !known(POLICY, policy)) return;
    const off = policy === 'OFF';
    if (!off && stationaryHours !== undefined && !validHours(stationaryHours)) {
      this.message('Escolha de 1 a 12 horas ou desative a pausa automática.'); return;
    }
    if (!off && (!/^[a-z0-9][a-z0-9._-]{0,63}$/.test(notice) || !instant(noticeFrom) || Date.parse(noticeFrom) > Date.now())) {
      this.message('Informe a versão do aviso (letras minúsculas, números, ponto, hífen) e uma data em que ele já valia.'); return;
    }
    const body = { schema_version: 1, operation_id: operation, ...(current.revision && { revision: current.revision }), policy, ...(!off && { notice_version: notice, notice_in_force_at: noticeFrom }),
      ...(!off && stationaryHours !== undefined && { stationary_hours: stationaryHours }) };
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
  const limits: Record<string, string> = { 0: 'Desativada', 1: '1 hora' };
  for (let hours = 2; hours <= 12; hours++) limits[hours] = hours + ' horas' + (hours === 4 ? ' (padrão)' : '');
  const stationary = select(grid, 'stationary', 'Pausar a gravação se ficar parado por', limits);
  make(edit, 'p', '', 'Em um raio de 200 metros, o app avisa o motorista e pausa só a gravação. A viagem continua e o motorista pode retomar a gravação. O alerta de parada da empresa é independente.', 'field-help');
  notice.maxLength = 64; button(edit, 'save', 'Salvar regra');
  const needs = () => { for (const el of [notice, from, stationary]) { el.required = policy.value !== 'OFF'; el.parentElement!.hidden = policy.value === 'OFF'; } };
  let shown = -1, localNotice = '';
  const c = new TrackingPolicy(api, state => {
    const { current } = state;
    facts.hidden = !current; edit.hidden = !current || !c.active;
    if (current && current.revision !== shown) {
      shown = current.revision; edit.reset();
      policy.value = current.policy; notice.value = current.notice;
      const date = new Date(current.noticeFrom);
      localNotice = current.noticeFrom ? new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16) : '';
      from.value = localNotice; stationary.value = String(current.stationaryHours);
      needs();
    }
    if (!current) { shown = -1; localNotice = ''; facts.textContent = ''; edit.reset(); }
    if (current) facts.textContent = 'Em vigor: ' + POLICY[current.now] + (current.from ? ' · Desde ' + dateTime(current.from) : '') + (current.notice ? ' · Aviso ' + current.notice : '') +
      (current.policy === 'OFF' ? '' : ' · Pausa automática: ' + limits[current.stationaryHours]);
    update(state, c.retryable);
  }, lost);
  retry.onclick = () => { void c.retry(); }; policy.onchange = needs;
  edit.onsubmit = e => {
    e.preventDefault();
    const current = c.state.current;
    if (!current || c.locked) return;
    // Editing only the guard must preserve the exact instant of the notice, including fractions.
    const at = from.value === localNotice && current.notice === notice.value.trim() ? current.noticeFrom : local(from.value);
    const pause = policy.value === 'OFF' ? '' : ' Pausa automática: ' + limits[stationary.value] + '.';
    if (browser.confirm('Mudar a regra de localização para “' + POLICY[policy.value as keyof typeof POLICY] + '”?' + pause))
      void c.save(policy.value, notice.value.trim(), at, browser.crypto.randomUUID(), Number(stationary.value));
  };
  return c;
}
