import { type CompanyTransport, type ContentTransport } from './api.js';
import { dateTime, money } from './format.js';
import { type Decision, type Review, REVIEW, reviewElements, STEP } from './reviewqueue.js';
import { CATEGORIES, cents, ExpenseReviews, LISTED, PAYERS } from './expensereviews.js';

const local = (value: string) => value.padStart(3, '0').replace(/(\d{2})$/, ',$1');
const date = (value: string) => value.split('-').reverse().join('/');
// Before the approval the company's share is a value under review, never a cost.
export const share = (review: Review) => review === 'APPROVED' ? 'Parte da empresa' : review === 'REJECTED' ? 'Parte da empresa não aprovada' : 'Parte da empresa em análise';
export function mountExpenseReviewPanel(doc: Document, browser: Window, api: CompanyTransport & ContentTransport, sessionLost: (message: string) => void) {
  const { el, node, input, select, render, bind, fields, attachments, approvals } = reviewElements(doc, 'expenses');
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
  let filtered = '';
  choices('category', CATEGORIES);
  choices('payer', PAYERS);
  function draw() {
    const { detail, history, vehicle, listedAt } = controller.state;
    const mine = controller.mine;
    const label = mine ? history ? 'Minhas despesas' : 'Minhas devoluções' :
      !history ? 'Despesas para analisar' : 'Histórico da empresa' + (controller.wanted && ' — ' + REVIEW[controller.wanted as keyof typeof REVIEW]);
    const changed = render(controller, item => [date(item.day), CATEGORIES[item.category], money(item.paid),
      share(item.review) + ' ' + money(item.company), REVIEW[item.review]].join(' · '),
    mine && !history ? 'Você não tem despesas devolvidas para corrigir.' : 'Nenhuma despesa encontrada nesta consulta.');
    el('load').hidden = el('all').hidden = !controller.canReview;
    el('mine').hidden = el('submitted').hidden = !controller.canReadOwn;
    states.hidden = !controller.canReview;
    if (changed || filtered !== controller.wanted) pick.value = filtered = controller.wanted;
    if (listedAt) el('stamp').prepend(label + '. ');
    attachments(controller, browser);
    el('request').textContent = '';
    el('begin').hidden = mine || detail?.review !== 'SUBMITTED';
    el('decision').hidden = mine || detail?.review !== 'IN_REVIEW';
    el('correction').hidden = !controller.canCorrect;
    if (changed) { input('reason').required = false; invalidAmount = false; }
    if (!detail) return;
    el('heading').textContent = CATEGORIES[detail.category] + ' · ' + money(detail.paid) + ' · versão ' + detail.version;
    fields([['Viagem', detail.linked ? 'Vínculo confirmado' : 'Sem vínculo confirmado'], ['Data contábil', date(detail.day)], ['Veículo', vehicle || 'Referência ' + detail.asset.slice(-8)],
      ['Quem pagou', PAYERS[detail.payer]], ['Valor pago', money(detail.paid)], [share(detail.review), money(detail.company)],
      ['Análise', REVIEW[detail.review]], ['Sincronização', 'Recebida pelo servidor']]);
    for (const entry of detail.history) {
      const li = node('li', [dateTime(entry.at), STEP[entry.kind], 'Versão ' + entry.version, entry.reason].filter(Boolean).join(' · '));
      if (entry.kind === 'SUBMIT' || entry.kind === 'RESUBMIT') {
        li.append(node('p', [CATEGORIES[entry.category], PAYERS[entry.payer], 'Pago ' + money(entry.paid),
          'Parte da empresa ' + money(entry.company)].join(' · ')));
      }
      el('history').append(li);
    }
    approvals(detail.approvals, detail.history);
    if (controller.canCorrect) {
      el('request').textContent = 'Motivo da devolução — ' + detail.history.at(-1)!.reason;
      if (changed) {
        select('category').value = detail.category; select('payer').value = detail.payer;
        input('paid').value = local(detail.paid); input('share').value = local(detail.company);
      }
    }
    if (changed) el('heading').focus();
  }
  bind(controller, () => { void controller.switchTo(false, false); });
  el('all').addEventListener('click', () => { void controller.switchTo(false, true); });
  states.addEventListener('submit', event => { event.preventDefault(); void controller.switchTo(false, true, pick.value); });
  el('mine').addEventListener('click', () => { void controller.switchTo(true, false); });
  el('submitted').addEventListener('click', () => { void controller.switchTo(true, true); });
  el('begin').addEventListener('click', () => { void controller.decide('OPEN', ''); });
  decision.addEventListener('change', () => { input('reason').required = decision.value === 'REJECT' || decision.value === 'RETURN'; });
  el('decision').addEventListener('submit', event => {
    event.preventDefault();
    const { detail, authority } = controller.state;
    if (!detail || !authority || controller.locked || controller.mine || !decision.value) return;
    const action = decision.selectedOptions[0].text;
    if (browser.confirm(action + ' a despesa de ' + money(detail.paid) + ' na empresa ' + authority.organization.name + '?\n' +
      CATEGORIES[detail.category] + ' · versão ' + detail.version + ' · parte da empresa ' + money(detail.company) +
      '\nA decisão ficará registrada no histórico.')) void controller.decide(decision.value as Decision, input('reason').value);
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
