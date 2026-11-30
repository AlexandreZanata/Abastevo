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
export function authorizationLine(a: AuthorizationItem): string {
  return [`${product(a.product)} · ${AUTHORIZATION_STATES[a.derivedState] ?? AUTHORIZATION_STATES[a.state] ?? 'Situação não confirmada'}`,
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
  function section(state: AgreementsState, key: AgreementsSection, listId: string, empty: string, lines: string[]): void {
    const list = el(listId);
    list.replaceChildren();
    if (state.failed.includes(key)) list.append(txt('li', 'Não foi possível consultar esta seção agora.'));
    else if (!state.loaded.includes(key)) list.append(txt('li', 'Aguardando a consulta ao servidor.'));
    else if (lines.length === 0) list.append(txt('li', empty));
    else for (const line of lines) list.append(txt('li', line));
  }

  function render(state: AgreementsState): void {
    const root = el('agreements-panel');
    root.hidden = state.phase === 'closed' && state.message === '';
    el('agreements-status').textContent = state.message;
    const open = state.phase !== 'closed';
    el('agreements-body').hidden = !open;
    el('agreements-refresh-button').hidden = !open;
    if (!open) return;
    root.setAttribute('aria-busy', String(state.phase === 'loading'));
    const access = agreementsAccess(state.authority);
    el('agreements-section').hidden = !access.manage;
    el('redemptions-section').hidden = !access.manage;
    el('authorizations-section').hidden = !access.issue;
    section(state, 'agreements', 'agreements-list', 'Nenhum convênio registrado para a empresa.', state.agreements.map(agreementLine));
    section(state, 'authorizations', 'authorizations-list', 'Nenhuma autorização de abastecimento emitida.', state.authorizations.map(authorizationLine));
    section(state, 'redemptions', 'redemptions-list', 'Nenhum resgate confirmado pelos postos conveniados.', state.redemptions.map(redemptionLine));

    const codeNote = el('authorization-code-note');
    codeNote.replaceChildren();
    if (state.lastCode) {
      codeNote.append(txt('p', 'Código único da autorização emitida — copie agora, ele não será exibido novamente.'));
      codeNote.append(txt('p', state.lastCode));
    }
    for (const control of root.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>('button,input,select')) control.disabled = state.phase === 'loading';
  }

  el('agreement-propose-button').addEventListener('click', () => {
    const auth = controller.state.authority;
    const price = toMilli(el<HTMLInputElement>('agreement-price-input').value);
    if (!auth || !el<HTMLFormElement>('agreement-propose-form').reportValidity() || !Number.isSafeInteger(price) || price <= 0) return;
    void controller.propose(
      auth.organization.id,
      el<HTMLInputElement>('agreement-station-input').value.trim(),
      el<HTMLInputElement>('agreement-label-input').value.trim() || 'Frota parceira',
      instant(el<HTMLInputElement>('agreement-from-input').value),
      instant(el<HTMLInputElement>('agreement-until-input').value),
      [{ product: el<HTMLSelectElement>('agreement-product-input').value, unit: 'L', priceMilliBrl: price }],
    );
  });
  el('agreement-suspend-button').addEventListener('click', () => {
    const auth = controller.state.authority;
    const agreement = controller.state.agreements.find((a) => a.state === 'ACTIVE');
    if (!auth || !agreement) return;
    void controller.apply(auth.organization.id, agreement.id, 'SUSPEND', agreement.revision, 'Revisão contratual em andamento');
  });
  el('agreement-end-button').addEventListener('click', () => {
    const auth = controller.state.authority;
    const agreement = controller.state.agreements.find((a) => a.state === 'ACTIVE' || a.state === 'SUSPENDED');
    if (!auth || !agreement) return;
    void controller.apply(auth.organization.id, agreement.id, 'END', agreement.revision, 'Encerramento acordado entre as partes');
  });
  el('authorization-issue-button').addEventListener('click', () => {
    const auth = controller.state.authority;
    const agreement = controller.state.agreements.find((a) => a.state === 'ACTIVE');
    const volume = toMilli(el<HTMLInputElement>('authorization-quantity-input').value);
    const total = toCentavos(el<HTMLInputElement>('authorization-total-input').value);
    if (!auth || !agreement || !el<HTMLFormElement>('authorization-issue-form').reportValidity() || !Number.isSafeInteger(volume) || volume <= 0 || !Number.isSafeInteger(total) || total <= 0) return;
    void controller.issue(
      auth.organization.id,
      agreement.id,
      el<HTMLInputElement>('authorization-employee-input').value.trim(),
      el<HTMLSelectElement>('authorization-product-input').value,
      'L',
      volume,
      total,
      instant(el<HTMLInputElement>('authorization-until-input').value),
    );
  });
  el('authorization-cancel-button').addEventListener('click', () => {
    const auth = controller.state.authority;
    const authorization = controller.state.authorizations.find((a) => a.derivedState === 'ISSUED');
    if (!auth || !authorization) return;
    void controller.cancel(auth.organization.id, authorization.id, 'Cancelamento pela empresa');
  });
  el('agreements-refresh-button').addEventListener('click', () => void controller.refresh());

  function clear(): void {
    identity = '';
    controller.clear();
    for (const id of ['agreement-propose-form', 'authorization-issue-form']) el<HTMLFormElement>(id).reset();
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
