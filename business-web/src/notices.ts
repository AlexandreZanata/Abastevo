import { ApiError, type CompanyTransport } from './api.js';
import { REASONS } from './company.js';
import { isDataMode, type Authority, isUuid, record, validOrganization } from './model.js';
import { PASSED } from './delegations.js';
import { check, day, instant, known } from './reviewqueue.js';

const closure = 'org.lifecycle.closure_requested';
const suspension = 'org.lifecycle.suspension_changed';
const locked = 'idn.invitation.locked';
const market = 'data.watch.changed';
const findings = 'find.finding.raised';
const reimbursed = 'exp.reimbursement.changed';
const advanced = 'exp.advance.changed';
const delegated = 'auth.delegation.changed';
const decided = 'appr.record.decided';
const overdue = 'find.finding.overdue';
const held = 'fleet.tenure.ended';
const ready = 'rpt.report.ready';
const paused = 'rpt.schedule.paused';
const skipped = 'rpt.schedule.skipped';
const complete = 'rpt.full_export.requested';
const serviceOverdue = 'maint.service.overdue';
const readingMissing = 'maint.reading.missing';
const KINDS = { [closure]: 'Encerramento da empresa', [suspension]: 'Suspensão da empresa', [locked]: 'Convites cancelados por códigos errados', [market]: 'Variações de preços da ANP', [findings]: 'Achados para conferir', [reimbursed]: 'Reembolsos de despesas que você pagou', [advanced]: 'Adiantamentos que você recebeu', [delegated]: 'Substituições temporárias', [decided]: 'Registros devolvidos ou recusados', [overdue]: 'Achados sem responsável', [held]: 'Término previsto de veículos de terceiros', [ready]: 'Relatórios agendados prontos', [paused]: 'Agendamentos de relatório pausados', [skipped]: 'Relatórios agendados não entregues', [complete]: 'Exportação completa da empresa', [serviceOverdue]: 'Manutenções preventivas vencidas', [readingMissing]: 'Veículos sem leitura do medidor' };
const MANDATORY: string[] = [closure, suspension, locked, delegated, complete];
const REPORTS = { PERIOD_SUMMARY: 'Resumo do período', TRIP_LOGBOOK: 'Diário de viagens', FUELING_STATEMENT: 'Extrato de abastecimentos' };
const ADVANCE = {
  GIVEN: 'A empresa registrou um adiantamento entregue a você.', SETTLEMENT: 'A empresa acertou uma despesa sua com um adiantamento.',
  RETURN: 'A empresa registrou a devolução de um adiantamento seu.', REVERSAL: 'A empresa estornou um registro de um adiantamento seu.',
};
const RECORDS = { FUELING: 'Um abastecimento seu foi ', EXPENSE: 'Uma despesa sua foi ', TRIP: 'Uma viagem sua foi ' };
const localDay = (day: string) => day.split('-').reverse().join('/');

// A newer server may send a kind added after this page was loaded.
const NEWER = /^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$/;
const RELOAD = 'Este aviso é de um tipo que esta tela ainda não mostra. Recarregue a página para ler.';

// Render only registered local templates. Neither current producer issues
// links. A returned link must never become a navigation or confer access.
function notice(raw: unknown) {
  const v = record(raw), params = record(v.params);
  check(isUuid(v.id) && typeof v.kind === 'string' && v.kind.length <= 64 && NEWER.test(v.kind) && instant(v.created_at) &&
    (v.read_at === null || instant(v.read_at) && Date.parse(v.read_at) >= Date.parse(v.created_at)));
  // B-BR-EMP-856: nothing an unknown notice carries is rendered or followed.
  if (!known(KINDS, v.kind)) return { id: v.id, kind: v.kind, title: 'Aviso', text: RELOAD, created: v.created_at, read: v.read_at };
  check(v.template === v.kind && v.link_path === null);
  let text: string;
  if (v.kind === closure) {
    check(day(params.closes_on) && Object.keys(params).length === 1);
    text = 'Foi solicitado o encerramento da empresa para ' + localDay(params.closes_on) + '.';
  } else if (v.kind === suspension) {
    check(Object.keys(params).length === 2 && (params.change === 'SUSPENDED' || params.change === 'REACTIVATED') && known(REASONS, params.reason));
    text = params.change === 'SUSPENDED' ? 'O Abastevo suspendeu a empresa por ' + REASONS[params.reason] + '. Você pode consultar os registros permitidos.' :
      'Terminou a suspensão da empresa por ' + REASONS[params.reason] + '.';
  } else if (v.kind === locked) {
    check(Object.keys(params).length === 0);
    text = 'Um convite que você enviou foi cancelado depois de cinco códigos errados. Se a pessoa ainda precisa de acesso, envie outro convite.';
  } else if (v.kind === findings) {
    const raised = params.count;
    check(Object.keys(params).length === 1 && typeof raised === 'string' && /^[1-9]\d{0,8}$/.test(raised));
    text = raised === '1' ? 'Há 1 novo achado para conferir em Achados operacionais.' : 'Há ' + raised + ' novos achados para conferir em Achados operacionais.';
  } else if (v.kind === overdue) {
    const waiting = params.count;
    check(Object.keys(params).length === 1 && typeof waiting === 'string' && /^[1-9]\d{0,8}$/.test(waiting));
    text = waiting + (waiting === '1' ? ' achado está' : ' achados estão') + ' há 15 dias ou mais sem responsável. Confira em Achados operacionais.';
  } else if (v.kind === held) {
    const reached = params.count;
    check(Object.keys(params).length === 1 && typeof reached === 'string' && /^[1-9]\d{0,8}$/.test(reached));
    text = reached + (reached === '1' ? ' veículo ou equipamento de terceiros chegou' : ' veículos ou equipamentos de terceiros chegaram') +
      ' ao término previsto. Confira a posse em Veículos.';
  } else if (v.kind === serviceOverdue || v.kind === readingMissing) {
    const services = params.count;
    check(Object.keys(params).length === 1 && typeof services === 'string' && /^[1-9]\d{0,8}$/.test(services));
    text = v.kind === serviceOverdue ? (services === '1' ? '1 manutenção preventiva venceu.' : services + ' manutenções preventivas venceram.') + ' Confira em Manutenção.' :
      (services === '1' ? '1 plano de manutenção depende' : services + ' planos de manutenção dependem') + ' de um veículo sem leitura do medidor além do prazo da empresa. Confira em Manutenção.';
  } else if (v.kind === ready || v.kind === paused) {
    check(Object.keys(params).length === 1 && known(REPORTS, params.report));
    text = v.kind === ready ? 'O relatório agendado ' + REPORTS[params.report] + ' está pronto. Baixe em Exportações em até 24 horas.' :
      'O agendamento de ' + REPORTS[params.report] + ' foi pausado porque o responsável perdeu o acesso. Confira em Exportações.';
  } else if (v.kind === skipped) {
    const left = params.count;
    check(Object.keys(params).length === 1 && typeof left === 'string' && /^[1-9]\d{0,8}$/.test(left));
    text = (left === '1' ? 'Um destinatário ficou' : left + ' destinatários ficaram') + ' sem o relatório agendado. Confira o agendamento em Exportações.';
  } else if (v.kind === complete) {
    check(Object.keys(params).length === 0);
    text = 'Foi pedida a exportação completa dos registros da empresa. Se você não esperava por isso, confira quem pediu em Pesquisar auditoria.';
  } else if (v.kind === reimbursed) {
    check(Object.keys(params).length === 1 && (params.change === 'PAYMENT' || params.change === 'REVERSAL'));
    text = params.change === 'PAYMENT' ? 'A empresa registrou um reembolso para você. Confira em Reembolsos.' :
      'A empresa estornou o registro de um reembolso seu. Confira em Reembolsos.';
  } else if (v.kind === advanced) {
    check(Object.keys(params).length === 1 && known(ADVANCE, params.change));
    text = ADVANCE[params.change] + ' Confira em Adiantamentos.';
  } else if (v.kind === decided) {
    check(Object.keys(params).length === 2 && known(RECORDS, params.record) && (params.outcome === 'RETURNED' || params.outcome === 'REJECTED'));
    text = RECORDS[params.record] + (params.outcome === 'RETURNED' ? 'devolvid' : 'recusad') + (params.record === 'FUELING' ? 'o' : 'a') +
      (params.outcome === 'RETURNED' ? '. Leia o motivo no registro, corrija e envie de novo.' : '. O motivo está no registro.');
  } else if (v.kind === delegated) {
    check(Object.keys(params).length === 2 && (params.change === 'GIVEN' || params.change === 'ENDED') && known(PASSED, params.role));
    const role = PASSED[params.role].split(' — ')[0];
    text = params.change === 'GIVEN' ? 'Você recebeu por tempo limitado a função ' + role + '. Atualize o painel para ver as novas telas.' :
      'Uma substituição na função ' + role + ' foi encerrada antes do prazo.';
  } else {
    check(Object.keys(params).length === 3 && day(params.survey_end) && params.source === 'ANP' &&
      (params.change === 'INCREASE' || params.change === 'DECREASE'));
    text = 'O preço monitorado teve ' + (params.change === 'INCREASE' ? 'alta' : 'queda') +
      ' no levantamento da ANP encerrado em ' + localDay(params.survey_end) + '.';
  }
  return { id: v.id, kind: v.kind, title: KINDS[v.kind], text, created: v.created_at, read: v.read_at };
}
// A kind this page cannot name gets no choice until the next reload.
const offered = (raw: unknown) => { const kind = record(raw).kind; return typeof kind !== 'string' || !NEWER.test(kind) || known(KINDS, kind); };
function preference(raw: unknown) {
  const v = record(raw);
  check(known(KINDS, v.kind) && v.mandatory === MANDATORY.includes(v.kind) && typeof v.muted === 'boolean' &&
    !(v.mandatory && v.muted) && typeof v.revision === 'number' && Number.isSafeInteger(v.revision) && v.revision >= 0);
  return { kind: v.kind, title: KINDS[v.kind], mandatory: v.mandatory, muted: v.muted, revision: v.revision };
}
type Notice = ReturnType<typeof notice>;
type Preference = ReturnType<typeof preference>;
type Json = Record<string, unknown>;
type Operation = (base: string, signal: AbortSignal) => Promise<Partial<State>>;
interface State {
  authority: Authority | null; busy: boolean; message: string; unread: boolean;
  items: Notice[]; cursor: string; preferences: Preference[];
  // The unread number of the menu; empty shows nothing (B-BR-EMP-855).
  waiting: string;
}
const fresh = (): State => ({ authority: null, busy: false, message: '', unread: true, items: [], cursor: '', preferences: [], waiting: '' });
function receipt(v: Json, id: string) {
  check(isDataMode(v.data_mode) && v.operation_id === id && typeof v.replayed === 'boolean');
}

export class Inbox {
  state = fresh();
  #scope = new AbortController();
  #retry: Operation | null = null;
  #counts = 0;
  constructor(private readonly api: CompanyTransport, private readonly render: (state: State) => void,
    private readonly lost: (message: string) => void) {}
  get retryable(): boolean { return !!this.#retry; }
  clear(): void {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null;
    this.state = fresh(); this.render(this.state);
  }
  select(authority?: Authority): void {
    this.clear();
    // B-BR-EMP-218 uses an account-bound membership, independent of role
    // permissions. The server verifies it again for every personal action.
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization)) {
      this.state.authority = authority; this.render(this.state);
    }
  }
  async #run(work: Operation, write = false): Promise<void> {
    const { authority, busy } = this.state;
    if (busy || !authority || this.#retry && this.#retry !== work) return;
    const signal = this.#scope.signal;
    const { id, membershipId } = authority.organization;
    this.state.busy = true; this.render(this.state);
    try {
      const patch = await work('/v1/orgs/' + id + '/memberships/' + membershipId + '/', signal);
      if (signal.aborted) return;
      this.#retry = null; Object.assign(this.state, patch);
    } catch (error) {
      if (signal.aborted) return;
      const kind = error instanceof ApiError ? error.kind : 'unavailable';
      if (kind === 'fresh' || kind === 'unauthenticated') {
        this.clear(); this.lost('Sua sessão expirou. Entre novamente.'); return;
      }
      this.#retry = write && kind === 'unavailable' ? work : null;
      if (this.#retry) this.state.message = 'O servidor não confirmou a alteração. Tente novamente com o mesmo pedido.';
      else {
        this.state = { ...fresh(), authority, waiting: this.state.waiting, message: kind === 'denied' ? 'Acesso ao vínculo negado. Atualize seus acessos.' :
          kind === 'conflict' ? 'As preferências mudaram. Consulte novamente antes de alterá-las.' :
          kind === 'limited' ? 'Muitas tentativas. Aguarde um instante.' : 'Não foi possível confirmar as notificações. Consulte novamente.' };
      }
    } finally {
      if (!signal.aborted) { this.state.busy = false; this.render(this.state); }
    }
  }
  // Beside the inbox requests: it never blocks them, and its failure is silent.
  async count(): Promise<void> {
    const { authority } = this.state;
    if (!authority) return;
    const signal = this.#scope.signal, turn = ++this.#counts;
    const { id, membershipId } = authority.organization;
    let waiting = '';
    try {
      const raw = await this.api.privatePost('/v1/orgs/' + id + '/memberships/' + membershipId + '/notifications/self/count', {}, signal);
      const { unread, more } = raw;
      check(isDataMode(raw.data_mode) && typeof unread === 'number' && Number.isInteger(unread) && unread >= 0 && unread <= 99 &&
        typeof more === 'boolean' && (!more || unread === 99));
      waiting = more ? '99+' : unread ? String(unread) : '';
    } catch (error) {
      if (signal.aborted) return;
      if (error instanceof ApiError && (error.kind === 'fresh' || error.kind === 'unauthenticated')) {
        this.clear(); this.lost('Sua sessão expirou. Entre novamente.'); return;
      }
    }
    if (signal.aborted || turn !== this.#counts) return;
    this.state.waiting = waiting; this.render(this.state);
  }
  async retry(): Promise<void> { if (this.#retry) await this.#run(this.#retry, true); }
  async list(unread = true, append = false): Promise<void> {
    const { items, cursor } = this.state;
    if (append && (!cursor || this.state.unread !== unread)) return;
    await this.#run(async (base, signal) => {
      const body = { limit: 20, unread_only: unread, ...(append ? { cursor } : {}) };
      const raw = await this.api.privatePost(base + 'notifications/self/list', body, signal);
      check(isDataMode(raw.data_mode) && Array.isArray(raw.notices) && raw.notices.length <= 20 &&
        typeof raw.next_cursor === 'string' && /^[a-zA-Z0-9_-]{0,2048}$/.test(raw.next_cursor));
      const rows = [...(append ? items : []), ...raw.notices.map(notice)];
      check(new Set(rows.map(n => n.id)).size === rows.length && (!unread || rows.every(n => n.read === null)));
      return { items: rows, cursor: raw.next_cursor, unread, message: rows.length ? 'Notificações atualizadas.' :
        unread ? 'Você não tem notificações por ler.' : 'Nenhuma notificação nesta empresa.' };
    });
  }
  async next(): Promise<void> { await this.list(this.state.unread, true); }
  async mark(id: string, operation: string): Promise<void> {
    const selected = this.state.items.find(n => n.id === id);
    if (!selected || selected.read || !isUuid(operation)) return;
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'notifications/self/' + id + '/read', { schema_version: 1, operation_id: operation }, signal);
      receipt(raw, operation);
      const saved = notice(raw.notice);
      check(saved.id === id && saved.read && saved.kind === selected.kind && saved.created === selected.created && saved.text === selected.text);
      const items = this.state.unread ? this.state.items.filter(n => n.id !== id) : this.state.items.map(n => n.id === id ? saved : n);
      return { items, message: 'Notificação marcada como lida.' };
    }, true);
  }
  async #read(base: string, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + 'notification-preferences/self/read', {}, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.preferences));
    const choices = raw.preferences.filter(offered).map(preference);
    check(new Set(choices.map(p => p.kind)).size === choices.length);
    return choices;
  }
  async preferences(): Promise<void> {
    await this.#run(async (base, signal) => {
      const choices = await this.#read(base, signal);
      return { preferences: choices, message: choices.length ? 'Preferências consultadas.' : 'Nenhuma preferência disponível.' };
    });
  }
  async change(kind: string, operation: string): Promise<void> {
    const selected = this.state.preferences.find(p => p.kind === kind);
    if (!selected || selected.mandatory || !isUuid(operation)) return;
    const { revision, muted } = selected;
    const body = { schema_version: 1, operation_id: operation, kind, muted: !muted, ...(revision ? { revision } : {}) };
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'notification-preferences/self/update', body, signal);
      receipt(raw, operation);
      const saved = preference(raw.preference);
      check(saved.kind === kind && saved.muted === !muted && saved.revision === revision + 1 && !signal.aborted);
      if (raw.replayed) {
        // The receipt proves the command, not the current value in another tab.
        try {
          return { preferences: await this.#read(base, signal), message: 'Pedido confirmado. Preferências atualizadas.' };
        } catch (e) {
          if (e instanceof ApiError && e.kind !== 'unavailable') throw e;
          return { preferences: [], message: 'Pedido confirmado. Consulte as preferências novamente.' };
        }
      }
      return { preferences: this.state.preferences.map(p => p.kind === kind ? saved : p), message: 'Preferência salva nesta empresa.' };
    }, true);
  }
}
