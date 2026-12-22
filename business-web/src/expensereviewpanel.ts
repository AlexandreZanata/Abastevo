import { type CompanyTransport, type ContentTransport } from './api.js';
import { dateTime, money } from './format.js';
import { type Decision, type OpenCost, type Review, REVIEW, reviewElements, STEP } from './reviewqueue.js';
import { mountExpenseCategory } from './expensecategorypanel.js';
import { mountExpenseSplit } from './expensesplitpanel.js';
import { mountOverrun } from './overrunpanel.js';
import { CATEGORIES, ceiling, cents, ExpenseReviews, LISTED, PAYERS, typed } from './expensereviews.js';

const date = (value: string) => value.split('-').reverse().join('/');
// Before the approval the company's share is a value under review, never a cost.
const share = (review: Review) => review === 'APPROVED' ? 'Parte da empresa' : review === 'REJECTED' ? 'Parte da empresa não aprovada' : 'Parte da empresa em análise';
// An approval of less shows both amounts, so that the one sent never reads as the cost.
export const shares = (item: { review: Review; company: string; approved: string }): [string, string][] => item.approved ?
  [['Parte da empresa enviada', money(item.company)], ['Valor aprovado para a empresa', money(item.approved)]] : [[share(item.review), money(item.company)]];
export function mountExpenseReviewPanel(doc: Document, browser: Window, api: CompanyTransport & ContentTransport, sessionLost: (message: string) => void, openCost?: OpenCost) {
  const elements = reviewElements(doc, 'expenses'), { el, node, input, select, render, bind, fields, attachments, approvals } = elements;
  const controller = new ExpenseReviews(api, draw, sessionLost);
  const decision = select('action');
  function choices(id: string, entries: Record<string, string>) {
    for (const [value, label] of Object.entries(entries)) {
      const option = node('option', label); option.value = value; select(id).append(option);
    }
  }
  // The company history can be read one state at a time (B-BR-EMP-708).
  const states = doc.createElement('form'), pick = doc.createElement('select'), apply = node('button', 'Filtrar histórico');
  states.id = 'expenses-states'; states.className = 'inline-form'; states.autocomplete = 'off';
  pick.id = 'expenses-state'; apply.id = 'expenses-filter'; apply.className = 'button-quiet';
  const name = node('label', 'Situação da despesa'); name.htmlFor = pick.id;
  states.append(name, pick, apply); el('intro').after(states);
  choices('state', { '': 'Todas', ...LISTED });
  // What an approval accepts of the company's share, between the decision and its reason (B-BR-EMP-750).
  const part = node('div', ''), label = node('label', 'Valor aprovado para a empresa (R$)'), approved = doc.createElement('input'), limit = node('p', '');
  label.htmlFor = approved.id = 'expenses-approved'; limit.id = 'expenses-approved-help'; limit.className = 'field-help';
  approved.type = 'text'; approved.inputMode = 'decimal'; approved.maxLength = 14;
  approved.setAttribute('aria-describedby', limit.id + ' expenses-status');
  part.append(label, approved, limit); decision.parentElement!.after(part);
  el('reason-help').textContent = 'Até 280 caracteres. Obrigatório para devolver, rejeitar ou aprovar um valor menor.';
  const drawOverrun = mountOverrun(doc, browser, 'expenses', () => controller, elements, 'decision');
  let filtered = '';
  choices('category', CATEGORIES);
  choices('payer', PAYERS);
  const company = mountExpenseCategory(doc, browser, api, sessionLost, el('detail'));
  // Where the approved amount counts, for who reviews the whole company (B-BR-EMP-800).
  const split = mountExpenseSplit(doc, browser, api, sessionLost, el('detail'));
  function draw() {
    const { detail, history, vehicle, listedAt } = controller.state;
    const mine = controller.mine;
    const label = mine ? history ? 'Minhas despesas' : 'Minhas devoluções' :
      !history ? 'Despesas para analisar' : 'Histórico da empresa' + (controller.wanted && ' — ' + REVIEW[controller.wanted as keyof typeof REVIEW]);
    const changed = render(controller, item => [date(item.day), CATEGORIES[item.category], money(item.paid),
      ...shares(item).map(pair => pair.join(' ')), REVIEW[item.review]].join(' · '),
    mine && !history ? 'Você não tem despesas devolvidas para corrigir.' : 'Nenhuma despesa encontrada nesta consulta.');
    el('load').hidden = el('all').hidden = !controller.canReview;
    el('mine').hidden = el('submitted').hidden = !controller.canReadOwn;
    states.hidden = !controller.canReview;
    if (changed || filtered !== controller.wanted) pick.value = filtered = controller.wanted;
    if (listedAt) el('stamp').prepend(label + '. ');
    attachments(controller, browser, openCost);
    el('request').textContent = limit.textContent = '';
    el('begin').hidden = mine || detail?.review !== 'SUBMITTED';
    el('decision').hidden = mine || detail?.review !== 'IN_REVIEW';
    el('correction').hidden = !controller.canCorrect;
    company.follow(mine ? null : detail, controller.state.authority);
    split.follow(!mine && detail?.review === 'APPROVED' ? detail : null, controller.state.authority);
    if (changed) invalidAmount = false;
    if (!detail) { adjust(); drawOverrun(); return; }
    el('heading').textContent = CATEGORIES[detail.category] + ' · ' + money(detail.paid) + ' · versão ' + detail.version;
    fields([['Viagem', detail.linked ? 'Vínculo confirmado' : 'Sem vínculo confirmado'], ['Data contábil', date(detail.day)], ['Veículo', vehicle || 'Referência ' + detail.asset.slice(-8)],
      ['Quem pagou', PAYERS[detail.payer]], ['Valor pago', money(detail.paid)], ...shares(detail),
      ...(detail.approved ? [['Motivo do valor menor', detail.history.at(-1)!.reason] as [string, string]] : []),
      ['Análise', REVIEW[detail.review]], ['Sincronização', 'Recebida pelo servidor']]);
    for (const entry of detail.history) {
      const li = node('li', [dateTime(entry.at), STEP[entry.kind], 'Versão ' + entry.version, entry.reason].filter(Boolean).join(' · '));
      if (entry.kind === 'SUBMIT' || entry.kind === 'RESUBMIT') {
        li.append(node('p', [CATEGORIES[entry.category], PAYERS[entry.payer], 'Pago ' + money(entry.paid),
          'Parte da empresa ' + money(entry.company)].join(' · ')));
      }
      if (entry.approved) li.append(node('p', 'Aprovado ' + money(entry.approved) + ' de ' + money(entry.company) + ' da parte da empresa'));
      el('history').append(li);
    }
    approvals(detail.approvals, detail.history);
    if (detail.review === 'IN_REVIEW') {
      const top = ceiling(detail);
      if (changed) approved.value = typed(top);
      limit.textContent = top === detail.company ? 'Até ' + money(top) + ', a parte enviada. Um valor menor precisa de motivo.' :
        'Até ' + money(top) + ', o menor valor já aprovado. Explique o motivo: quem enviou a despesa lê só o da última aprovação.';
    }
    adjust();
    if (controller.canCorrect) {
      el('request').textContent = 'Motivo da devolução — ' + detail.history.at(-1)!.reason;
      if (changed) {
        select('category').value = detail.category; select('payer').value = detail.payer;
        input('paid').value = typed(detail.paid); input('share').value = typed(detail.company);
      }
    }
    if (changed) el('heading').focus();
    drawOverrun();
  }
  bind(controller, () => { void controller.switchTo(false, false); });
  el('all').addEventListener('click', () => { void controller.switchTo(false, true); });
  states.addEventListener('submit', event => { event.preventDefault(); void controller.switchTo(false, true, pick.value); });
  el('mine').addEventListener('click', () => { void controller.switchTo(true, false); });
  el('submitted').addEventListener('click', () => { void controller.switchTo(true, true); });
  el('begin').addEventListener('click', () => { void controller.decide('OPEN', ''); });
  // Only an approval of an expense with a company share has an amount.
  function adjust() {
    const { detail } = controller.state, amount = decision.value === 'APPROVE' && !!detail && detail.company !== '0', value = cents(approved.value);
    part.hidden = !amount;
    approved.required = amount;
    input('reason').required = decision.value === 'REJECT' || decision.value === 'RETURN' || amount && value !== null && value !== detail!.company;
  }
  decision.addEventListener('change', adjust);
  approved.addEventListener('input', () => {
    if (invalidAmount) { el('status').textContent = ''; invalidAmount = false; }
    adjust();
  });
  el('decision').addEventListener('submit', event => {
    event.preventDefault();
    const { detail, authority } = controller.state;
    if (!detail || !authority || controller.locked || controller.mine || !decision.value) return;
    const action = decision.selectedOptions[0].text, value = approved.required ? cents(approved.value) : '', top = ceiling(detail);
    if (value === null || value === '0' || Number(value) > Number(top)) {
      invalidAmount = true;
      el('status').textContent = value === null ? 'Informe o valor aprovado em reais com até duas casas decimais, sem separador de milhar.' :
        'O valor aprovado precisa ser maior que zero e não pode passar de ' + money(top) + '.';
      approved.focus(); return;
    }
    if (browser.confirm(action + ' a despesa de ' + money(detail.paid) + ' na empresa ' + authority.organization.name + '?\n' +
      CATEGORIES[detail.category] + ' · versão ' + detail.version + ' · parte da empresa ' + money(detail.company) +
      (value && value !== detail.company ? '\nValor aprovado para a empresa: ' + money(value) + '. O restante não será custo da empresa.' : '') +
      '\nA decisão ficará registrada no histórico.')) void controller.decide(decision.value as Decision, input('reason').value, value);
  });
  let invalidAmount = false;
  el('correction').addEventListener('input', () => {
    if (invalidAmount) { el('status').textContent = ''; invalidAmount = false; }
  });
  el('correction').addEventListener('submit', event => {
    event.preventDefault();
    const { detail, authority } = controller.state;
    if (!detail || !authority || controller.locked || !controller.canCorrect) return;
    const paid = cents(input('paid').value), company = cents(input('share').value);
    if (paid === null || company === null || Number(company) > Number(paid)) {
      invalidAmount = true;
      el('status').textContent = paid === null || company === null ? 'Informe os valores em reais com até duas casas decimais, sem separador de milhar.' :
        'A parte da empresa não pode superar o valor pago.';
      input(paid === null ? 'paid' : 'share').focus(); return;
    }
    if (browser.confirm('Reenviar a despesa para análise em ' + authority.organization.name + '?\n' +
      select('category').selectedOptions[0].text + ' · ' + select('payer').selectedOptions[0].text + '\nValor pago ' + money(paid) +
      ' · parte da empresa ' + money(company) + '\nA versão anterior ficará no histórico.')) {
      void controller.resubmit({ category: select('category').value, payer: select('payer').value, paid_centavos: paid, company_centavos: company });
    }
  });
  return controller;
}
