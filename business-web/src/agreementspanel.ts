import { type Authority } from './model.js';
import { AgreementsController, agreementsAccess, type AgreementItem, type AgreementsSection, type AgreementsSource, type AgreementsState, type AuthorizationItem, type RedemptionItem } from './agreements.js';
import { dateTime, instant, money, pricePerUnit, product, quantity, toCentavos, toMilli } from './format.js';

// Fixed pt-BR copy over the server's vocabulary; unknown codes are never echoed.
const AGREEMENT_STATES: Record<string, string> = { PROPOSED: 'Proposto, aguardando o posto', ACTIVE: 'Ativo', SUSPENDED: 'Suspenso', ENDED: 'Encerrado', DECLINED: 'Recusado pelo posto', EXPIRED: 'Vencido' };
const AUTHORIZATION_STATES: Record<string, string> = { ISSUED: 'Emitida', REDEEMED: 'Utilizada', CANCELLED: 'Cancelada', LOCKED: 'Bloqueada por tentativas inválidas', EXPIRED: 'Vencida' };

export function agreementLine(a: AgreementItem): string {
  const state = AGREEMENT_STATES[a.derivedState] ?? AGREEMENT_STATES[a.state] ?? 'Situação não confirmada';
  const terms = a.terms.map(t => `${product(t.product)} a ${pricePerUnit(t.priceMilliBrl, t.unit)}`).join('; ');
  return [a.orgLabel || 'Convênio', state, terms, `vigência de ${dateTime(a.validFrom)} a ${dateTime(a.validUntil)}`, a.conditions].filter(Boolean).join(' · ');
}
export function authorizationLine(a: AuthorizationItem, employee = '', agreement = ''): string {
  return [employee, agreement, `${product(a.product)} · ${AUTHORIZATION_STATES[a.derivedState] ?? AUTHORIZATION_STATES[a.state] ?? 'Situação não confirmada'}`,
    `até ${quantity(a.maxQuantityMilli, a.unit)} e ${money(a.maxCentavos)}`, `válida até ${dateTime(a.validUntil)}`,
    a.failedAttempts > 0 ? `${a.failedAttempts} tentativa(s) inválida(s)` : ''].filter(Boolean).join(' · ');
}
export function redemptionLine(r: RedemptionItem): string {
  return `${product(r.product)} · ${quantity(r.quantityMilli, r.unit)} a ${pricePerUnit(r.priceMilliBrl, r.unit)} · total ${money(r.totalCentavos)} · confirmado em ${dateTime(r.confirmedAt)}`;
}

export function mountAgreementsPanel(doc: Document, browser: Window, source: AgreementsSource, sessionLost?: (message: string) => void): { select(authority?: Authority): void; clear(): void } {
  const el = <T extends HTMLElement>(id: string): T => {
    const node = doc.getElementById(id);
    if (!node) throw new Error('Agreements panel is incomplete');
    return node as T;
  };
  let identity = '';
  const controller = new AgreementsController(source, render, sessionLost);
  const txt = (tag: 'li' | 'p', value: string): HTMLElement => {
    const n = doc.createElement(tag);
    n.textContent = value;
    return n;
  };
  type Act = { label: string; subject: string; send: (reason: string) => Promise<boolean> };
  // One reason form follows the chosen record; nothing is sent for another one.
  const decision = el<HTMLFormElement>('agreements-decision-form'), reason = el<HTMLTextAreaElement>('agreements-decision-reason');
  let chosen: Act | null = null, opener: HTMLElement | null = null;
  function choose(act: Act | null, from: HTMLElement | null): void {
    chosen = act; decision.hidden = act === null; decision.reset();
    if (!act || !from) { opener?.focus(); opener = null; return; }
    opener = from;
    el('agreements-decision-label').textContent = `${act.label}: ${act.subject}. Motivo`;
    el('agreements-decision-confirm').textContent = act.label;
    from.closest('li')?.append(decision);
    reason.focus();
  }
  function section(state: AgreementsState, key: AgreementsSection, listId: string, empty: string, rows: { line: string; acts: Act[] }[]): void {
    const list = el(listId);
    list.replaceChildren();
    if (state.failed.includes(key)) list.append(txt('li', 'Não foi possível consultar esta seção agora.'));
    else if (!state.loaded.includes(key)) list.append(txt('li', 'Aguardando a consulta ao servidor.'));
    else if (rows.length === 0) list.append(txt('li', empty));
    else for (const row of rows) {
      const item = doc.createElement('li');
      item.append(txt('p', row.line));
      if (row.acts.length > 0) {
        const actions = doc.createElement('div'); actions.className = 'state-actions';
        for (const act of row.acts) {
          const button = doc.createElement('button');
          button.type = 'button'; button.className = 'button-quiet'; button.textContent = act.label;
          button.setAttribute('aria-label', `${act.label}: ${act.subject}`);
          button.addEventListener('click', () => choose(act, button));
          actions.append(button);
        }
        item.append(actions);
      }
      list.append(item);
    }
  }
  function options(id: string, prompt: string, values: [string, string][]): void {
    const select = el<HTMLSelectElement>(id), before = select.value;
    select.replaceChildren(...[['', prompt], ...values].map(([value, label]) => {
      const option = doc.createElement('option');
      option.value = value!; option.textContent = label!;
      return option;
    }));
    if (values.some(([value]) => value === before)) select.value = before;
    else if (values.length === 1) select.value = values[0]![0];
  }
  const usable = (): AgreementItem[] => controller.state.agreements.filter(a => a.usable);
  const negotiated = (): AgreementItem | undefined => usable().find(a => a.id === el<HTMLSelectElement>('authorization-agreement-input').value);
  function products(): void {
    options('authorization-product-input', 'Escolha o produto', (negotiated()?.terms ?? []).map(t => [t.product, `${product(t.product)} a ${pricePerUnit(t.priceMilliBrl, t.unit)}`]));
  }

  function render(state: AgreementsState): void {
    const root = el('agreements-panel');
    root.hidden = state.phase === 'closed' && state.message === '';
    el('agreements-status').textContent = state.message;
    const open = state.phase !== 'closed';
    el('agreements-body').hidden = !open;
    el('agreements-refresh-button').hidden = !open;
    // The form leaves the record before its list is drawn again.
    opener = null; choose(null, null); el('agreements-body').append(decision);
    if (!open) return;
    root.setAttribute('aria-busy', String(state.phase === 'loading'));
    const access = agreementsAccess(state.authority), org = state.authority?.organization.id ?? '';
    el('agreements-section').hidden = !access.manage;
    el('redemptions-section').hidden = !access.manage;
    el('authorizations-section').hidden = !access.issue;
    const party = (a: AgreementItem): string => `convênio de ${dateTime(a.validFrom)} · ${a.terms.map(t => product(t.product)).join(', ')}`;
    const person = new Map(state.employees.map(e => [e.id, e.name]));
    section(state, 'agreements', 'agreements-list', 'Nenhum convênio registrado para a empresa.', state.agreements.map(a => ({
      line: agreementLine(a),
      acts: [
        ...(a.derivedState === 'ACTIVE' ? [{ label: 'Suspender convênio', subject: party(a), send: (why: string) => controller.apply(org, a.id, 'SUSPEND', a.revision, why) }] : []),
        ...(a.derivedState === 'ACTIVE' || a.derivedState === 'SUSPENDED' ? [{ label: 'Encerrar convênio', subject: party(a), send: (why: string) => controller.apply(org, a.id, 'END', a.revision, why) }] : []),
      ],
    })));
    section(state, 'authorizations', 'authorizations-list', 'Nenhuma autorização de abastecimento emitida.', state.authorizations.map(a => {
      const line = authorizationLine(a, person.get(a.employeeId), state.agreements.find(g => g.id === a.agreementId)?.orgLabel);
      return { line, acts: a.derivedState === 'ISSUED' ? [{ label: 'Cancelar autorização', subject: line, send: (why: string) => controller.cancel(org, a.id, why) }] : [] };
    }));
    section(state, 'redemptions', 'redemptions-list', 'Nenhum resgate confirmado pelos postos conveniados.', state.redemptions.map(r => ({ line: redemptionLine(r), acts: [] })));

    el('agreement-station-found').textContent = state.station ? `${state.station.name} · CNPJ ${state.station.cnpj}` : '';
    el('agreement-propose-form').hidden = state.station === null;

    const ready = state.loaded.includes('agreements') && state.loaded.includes('employees');
    const why = !access.sections.includes('employees') ? 'Para emitir, seu acesso precisa incluir os convênios e os funcionários da empresa.' :
      !ready ? '' : usable().length === 0 ? 'A emissão fica disponível quando um posto aceitar um convênio.' :
      state.employees.length === 0 ? 'Cadastre um funcionário antes de emitir uma autorização.' : '';
    el('authorization-unavailable').textContent = why;
    el('authorization-unavailable').hidden = why === '';
    el('authorization-issue-section').hidden = !ready || why !== '';
    options('authorization-agreement-input', 'Escolha o convênio', usable().map(a => [a.id, `${a.orgLabel} · ${party(a)}`]));
    options('authorization-employee-input', 'Escolha o funcionário', state.employees.map(e => [e.id, e.name]));
    products();

    const codeNote = el('authorization-code-note');
    codeNote.replaceChildren();
    if (state.lastCode) {
      codeNote.append(txt('p', 'Código único da autorização emitida. Copie agora: ele não será exibido novamente.'));
      codeNote.append(txt('p', state.lastCode));
    }
    for (const control of root.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>('button,input,select,textarea')) control.disabled = state.phase === 'loading';
  }

  decision.addEventListener('submit', event => {
    event.preventDefault();
    const why = reason.value.trim();
    if (!chosen) return;
    if (!why) { reason.value = ''; decision.reportValidity(); return; }
    void chosen.send(why);
  });
  el('agreements-decision-cancel').addEventListener('click', () => choose(null, null));
  el('agreement-station-form').addEventListener('submit', event => {
    event.preventDefault();
    void controller.find(el<HTMLInputElement>('agreement-cnpj-input').value.toUpperCase().replace(/[^A-Z0-9]/g, ''));
  });
  el('agreement-propose-form').addEventListener('submit', event => {
    event.preventDefault();
    const auth = controller.state.authority, station = controller.state.station;
    const price = toMilli(el<HTMLInputElement>('agreement-price-input').value);
    const from = instant(el<HTMLInputElement>('agreement-from-input').value), until = instant(el<HTMLInputElement>('agreement-until-input').value);
    if (!auth || !station || !Number.isSafeInteger(price) || price <= 0) return;
    const end = el<HTMLInputElement>('agreement-until-input');
    end.setCustomValidity(until > from ? '' : 'Escolha um fim depois do início.');
    if (!end.reportValidity()) return;
    void controller.propose(auth.organization.id, station.id, el<HTMLInputElement>('agreement-label-input').value.trim(), from, until,
      [{ product: el<HTMLSelectElement>('agreement-product-input').value, unit: 'L', priceMilliBrl: price }]).then(done => { if (done) { el<HTMLFormElement>('agreement-station-form').reset(); el<HTMLFormElement>('agreement-propose-form').reset(); } });
  });
  el('agreement-until-input').addEventListener('input', () => el<HTMLInputElement>('agreement-until-input').setCustomValidity(''));
  el('authorization-agreement-input').addEventListener('change', products);
  el('authorization-issue-form').addEventListener('submit', event => {
    event.preventDefault();
    const auth = controller.state.authority, agreement = negotiated();
    const term = agreement?.terms.find(t => t.product === el<HTMLSelectElement>('authorization-product-input').value);
    const volume = toMilli(el<HTMLInputElement>('authorization-quantity-input').value);
    const total = toCentavos(el<HTMLInputElement>('authorization-total-input').value);
    if (!auth || !agreement || !term || !Number.isSafeInteger(volume) || volume <= 0 || !Number.isSafeInteger(total) || total <= 0) return;
    void controller.issue(auth.organization.id, agreement.id, el<HTMLSelectElement>('authorization-employee-input').value, term.product, term.unit, volume, total,
      instant(el<HTMLInputElement>('authorization-until-input').value)).then(done => { if (done) { el<HTMLFormElement>('authorization-issue-form').reset(); products(); } });
  });
  el('agreements-refresh-button').addEventListener('click', () => void controller.refresh());

  function clear(): void {
    identity = '';
    controller.clear();
    for (const id of ['agreement-station-form', 'agreement-propose-form', 'authorization-issue-form']) el<HTMLFormElement>(id).reset();
  }
  return {
    select(authority?: Authority): void {
      if (!authority) { clear(); return; }
      const next = JSON.stringify(authority);
      if (identity === next) return;
      clear(); identity = next; controller.select(authority);
    },
    clear,
  };
}
