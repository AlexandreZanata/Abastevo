import { ApiError, type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';

const LIFECYCLE = 'org.lifecycle.manage', TRANSFER = 'org.ownership.transfer', SETTINGS = 'org.settings.manage', TEAM = 'idn.employee.read';
export const COMPANY = { PENDING_SETUP: 'Configuração pendente', ACTIVE: 'Ativa', SUSPENDED: 'Suspensa', ARCHIVED: 'Arquivada' };
// Trips and agreements stop a closure; the others are only shown.
export const OPEN = { trips: 'Viagens em andamento', agreements: 'Acordos com postos em vigor', reviews: 'Registros em revisão', held_operations: 'Registros retidos na sincronização', open_payables: 'Contas a pagar em aberto', station_authorities: 'Autorizações de postos', active_grants: 'Acessos de consolidação ativos' };
export const TRANSFERS = { PENDING: 'Aguardando resposta', ACCEPTED: 'Aceita', CANCELLED: 'Cancelada', DECLINED: 'Recusada', EXPIRED: 'Vencida' };
export type Step = 'ARCHIVE' | 'RESTORE' | 'REQUEST_CLOSURE' | 'CANCEL_CLOSURE';
export interface Status { state: keyof typeof COMPANY; revision: number; closes: string; open: Record<keyof typeof OPEN, number> }
export interface Transfer { id: string; from: string; to: string; steps: boolean; state: keyof typeof TRANSFERS; until: string }
interface State { read: boolean; status: Status | null; transfer: Transfer | null; members: { id: string; name: string }[]; next: string; saved: string }
const initial = (): State => ({ read: false, status: null, transfer: null, members: [], next: '', saved: '' });
const count = (v: unknown): v is number => v === 0 || positive(v);

export function parseStatus(raw: unknown): Status {
  const v = record(raw), open = record(v.open_items), keys = Object.keys(OPEN) as (keyof typeof OPEN)[];
  check(known(COMPANY, v.state) && positive(v.revision) && (v.closes_at === null || instant(v.closes_at)) && keys.every(k => count(open[k])));
  return { state: v.state, revision: v.revision, closes: v.closes_at === null ? '' : v.closes_at, open: Object.fromEntries(keys.map(k => [k, open[k]])) as Status['open'] };
}
export function parseTransfer(raw: unknown, org: string): Transfer {
  const v = record(raw);
  check(isUuid(v.transfer_id) && v.org_id === org && isUuid(v.initiator_membership_id) && isUuid(v.target_membership_id) && v.initiator_membership_id !== v.target_membership_id &&
    typeof v.step_down_to_admin === 'boolean' && known(TRANSFERS, v.state) && instant(v.expires_at) && isDataMode(v.data_mode));
  return { id: v.transfer_id, from: v.initiator_membership_id, to: v.target_membership_id, steps: v.step_down_to_admin, state: v.state, until: v.expires_at };
}

// UC-ORG-08/09: close, reopen and hand over a company. Only its owner closes it,
// and only the two people named in a transfer ever see it.
export class Ownership extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Ownership['state']) => void, lost: (message: string) => void, private readonly changed: () => void) {
    super(api, render, lost, [LIFECYCLE, TRANSFER, SETTINGS, TEAM], initial);
  }
  get me(): string { return this.state.authority?.organization.membershipId ?? ''; }
  get owner(): boolean { return this.has(LIFECYCLE); }
  get proposes(): boolean { return this.active && this.has(TRANSFER) && this.has(SETTINGS) && this.state.read && this.state.transfer?.state !== 'PENDING'; }
  get answers(): 'accept' | 'decline' | 'cancel' | '' {
    const { transfer } = this.state;
    if (transfer?.state !== 'PENDING') return '';
    if (transfer.from === this.me) return 'cancel';
    return transfer.to === this.me ? this.active ? 'accept' : 'decline' : '';
  }
  can(step: Step): boolean {
    const { status } = this.state;
    if (!this.owner || !status) return false;
    if (step === 'CANCEL_CLOSURE') return status.closes !== '';
    if (status.closes) return false;
    if (step === 'RESTORE') return status.state === 'ARCHIVED';
    return step === 'ARCHIVE' ? ['ACTIVE', 'SUSPENDED'].includes(status.state) : status.state !== 'PENDING_SETUP';
  }
  protected override refused(error: ApiError): string {
    if (error.code === 'ORG_HAS_OPEN_OPERATIONS') {
      const fiscal = error.fields.includes('fiscal_subscription');
      const work = !fiscal || error.fields.some(field => field === 'trips' || field === 'agreements');
      return (work ? 'Encerre as viagens em andamento e os acordos em vigor' + (fiscal ? ' e cancele' : '') : 'Cancele') +
        (fiscal ? ' a assinatura do Abastevo Fiscal' : '') + ' antes de arquivar ou encerrar a empresa.';
    }
    if (error.code === 'OWNER_REQUIRES_PERSONAL_ACCOUNT') return 'A nova pessoa proprietária precisa ter uma conta pessoal ativa ligada à empresa.';
    if (error.code === 'TRANSFER_PENDING') return 'Já existe uma transferência aguardando resposta. Consulte de novo.';
    if (error.code === 'LAST_OWNER') return 'A empresa precisa manter ao menos uma pessoa proprietária.';
    return super.refused(error);
  }
  protected override kept(error: ApiError): Partial<State> {
    if (error.kind !== 'invalid' && !['ORG_HAS_OPEN_OPERATIONS', 'OWNER_REQUIRES_PERSONAL_ACCOUNT'].includes(error.code)) return {};
    const { authority: _authority, busy: _busy, message: _message, ...shown } = this.state;
    return shown;
  }
  async #read(base: string, signal: AbortSignal): Promise<Pick<State, 'read' | 'status' | 'transfer'>> {
    const org = this.state.authority!.organization.id;
    const status = this.owner ? parseStatus(await this.api.privatePost(base + 'lifecycle/open-items', {}, signal)) : null;
    let transfer: Transfer | null = null;
    try { transfer = parseTransfer(await this.api.privatePost(base + 'ownership-transfer/read', {}, signal), org); } catch (error) {
      if (!(error instanceof ApiError) || error.code !== 'NOT_FOUND') throw error;
    }
    return { read: true, status, transfer };
  }
  async load(): Promise<void> {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const found = await this.#read(base, signal);
      return { ...initial(), ...found, message: found.status || found.transfer ? '' : 'Nenhuma transferência aguarda sua resposta.' };
    });
  }
  async findMembers(): Promise<void> {
    const { members, next } = this.state;
    if (this.locked || !this.proposes || members.length && !next) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'settings/responsibility-members/list', { limit: 100, ...(next && { after_membership_id: next }) }, signal);
      check(raw.membership_id === this.me && Array.isArray(raw.members) && raw.members.length <= 100 && (raw.next_after_membership_id === '' || isUuid(raw.next_after_membership_id) && raw.next_after_membership_id !== next));
      const more = raw.members.map(value => {
        const v = record(value); check(isUuid(v.membership_id) && typeof v.display_name === 'string' && v.display_name.length <= 200);
        return { id: v.membership_id, name: v.display_name || 'Cadastro sem nome' };
      }).filter(v => v.id !== this.me);
      const all = [...members, ...more];
      return { members: all, next: raw.next_after_membership_id, message: all.length ? '' : 'Nenhuma outra pessoa tem acesso a esta empresa.' };
    });
  }
  async change(step: Step, confirmation: string, days: number, operation: string): Promise<void> {
    const { status, authority } = this.state;
    if (this.locked || !status || !authority || !this.can(step) || !isUuid(operation)) return;
    const closing = step === 'REQUEST_CLOSURE';
    if (closing && (confirmation !== authority.organization.name || !Number.isInteger(days) || days < 7 || days > 90)) {
      this.message('Digite o nome da empresa exatamente como aparece e um prazo de 7 a 90 dias.'); return;
    }
    const body = { schema_version: 1, operation_id: operation, revision: status.revision, action: step, ...(closing && { confirmation, closure_days: days }) };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'lifecycle/change', body, signal);
      const next = parseStatus(raw); check(typeof raw.replayed === 'boolean' && next.revision > status.revision);
      received();
      return { status: next, saved: operation, message: { ARCHIVE: 'Empresa arquivada. O histórico foi mantido.', RESTORE: 'Empresa reaberta.', REQUEST_CLOSURE: 'Encerramento agendado. Você pode cancelar até a data.', CANCEL_CLOSURE: 'Encerramento cancelado. A empresa continua arquivada.' }[step] };
    }, true);
    if (this.state.saved === operation) this.changed();
  }
  async propose(target: string, steps: boolean, operation: string): Promise<void> {
    if (this.locked || !this.proposes || !isUuid(operation) || !this.state.members.some(v => v.id === target)) return;
    const org = this.state.authority!.organization.id;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'ownership-transfer/propose', { schema_version: 1, operation_id: operation, target_membership_id: target, step_down_to_admin: steps }, signal);
      const transfer = parseTransfer(raw.transfer, org); check(transfer.to === target && transfer.from === this.me);
      received();
      return { transfer, saved: operation, message: 'Transferência proposta. Ela vale por 7 dias e só muda algo quando a outra pessoa aceitar.' };
    }, true);
  }
  async answer(accept: boolean, operation: string): Promise<void> {
    const { transfer, authority } = this.state;
    if (this.locked || !transfer || !authority || !this.answers || accept && this.answers !== 'accept' || !isUuid(operation)) return;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'ownership-transfer/' + (accept ? 'accept' : 'cancel'), { schema_version: 1, transfer_id: transfer.id, operation_id: operation }, signal);
      const next = parseTransfer(raw.transfer, authority.organization.id); check(next.id === transfer.id && next.state !== 'PENDING');
      received();
      return { transfer: next, saved: operation, message: accept ? 'Você agora é proprietário desta empresa.' : transfer.from === this.me ? 'Transferência cancelada.' : 'Transferência recusada. Nada mudou na empresa.' };
    }, true);
    if (accept && this.state.saved === operation) this.changed();
  }
}
