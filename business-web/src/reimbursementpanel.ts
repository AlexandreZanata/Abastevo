import { claimReview } from './financepanel.js';
import { type CompanyTransport } from './api.js';
import { CATEGORY } from './budgets.js';
import { dayField } from './companyday.js';
import { cents } from './expensereviews.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';
import { MEANS, Reimbursements, SITUATION } from './reimbursements.js';

const date = (value: string) => value.split('-').reverse().join('/');
const local = (value: string) => value.padStart(3, '0').replace(/(\d{2})$/, ',$1');

export function mountReimbursements(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'reimbursements');
  title.textContent = 'Reembolsos';
  const actions = area(heading, 'state-actions');
  const load = button(actions, 'load', 'Reembolsos em aberto', () => { void c.list(false, false); });
  const all = button(actions, 'all', 'Todos os reembolsos', () => { void c.list(false, true); });
  const mine = button(actions, 'mine', 'Meus reembolsos', () => { void c.list(true, true); });
  make(panel, 'p', 'help', 'Uma despesa ou um abastecimento aprovado que o funcionário pagou entra aqui sozinho. O Abastevo só registra o pagamento: nenhum dinheiro sai por aqui, e o custo da empresa não muda.', 'field-help');
  const total = make(panel, 'p', 'total');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const analyze = claimReview(rows, id => { void c.open(id); });
  const next = button(panel, 'next', 'Mais reembolsos', () => { void c.list(c.state.mine, c.state.history, true); });
  const detail = area(panel); detail.id = 'reimbursements-detail';
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const facts = make(detail, 'dl', 'facts', '', 'record-fields');
  const entries = make(detail, 'ol', 'entries', '', 'record-list');
  const pay = form(detail, 'pay');
  make(pay, 'h4', '', 'Registrar pagamento feito');
  const grid = area(pay, 'field-grid');
  const amount = input(grid, 'amount', 'Valor pago (R$)'); amount.inputMode = 'decimal';
  const paidOn = input(grid, 'day', 'Data do pagamento', 'date');
  const method = select(grid, 'method', 'Meio', { '': 'Selecione o meio', ...MEANS });
  const note = input(grid, 'note', 'Observação (opcional)', 'text', false); note.maxLength = 280;
  button(pay, 'save', 'Registrar pagamento');
  const back = form(detail, 'reverse');
  make(back, 'h4', '', 'Estornar um pagamento registrado por engano');
  const fields = area(back, 'field-grid');
  const entry = select(fields, 'entry', 'Pagamento', {});
  const reason = input(fields, 'reason', 'Motivo do estorno'); reason.maxLength = 280;
  button(back, 'undo', 'Registrar estorno');
  let shown: Reimbursements['state']['detail'] = null;
  const paymentDay = dayField(paidOn, () => c.today, () => ({ first: shown?.day ?? '', early: 'A despesa é de ' + date(shown?.day ?? '') + '. O pagamento não pode ter data anterior.' }));

  function draw(state: Reimbursements['state']) {
    load.hidden = all.hidden = !c.canRecord; mine.hidden = !c.canReadOwn;
    total.textContent = state.total && state.records ? (state.mine ? 'A receber: ' : 'A reembolsar: ') + money(state.total) + ' em ' + state.records + (state.records === 1 ? ' registro.' : ' registros.') : '';
    total.hidden = !total.textContent;
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const item of state.items) {
      const li = make(rows, 'li');
      make(li, 'strong', '', (state.mine ? '' : item.employee + ' · ') + CATEGORY[item.category] + ' · ' + money(item.due === '0' ? item.paid : item.due));
      make(li, 'p', '', date(item.day) + ' · ' + SITUATION[item.state] + (item.left === '0' ? '' : ' · falta ' + money(item.left)));
      if (!state.mine) button(li, '', 'Ver pagamentos', () => { void c.open(item.id); }).setAttribute('aria-label', 'Ver pagamentos de ' + item.employee + ', ' + CATEGORY[item.category] + ', ' + date(item.day));
    }
    const current = state.detail, changed = current !== shown;
    shown = current; detail.hidden = !current;
    if (changed) {
      facts.replaceChildren(); entries.replaceChildren(); pay.reset(); back.reset();
      if (current) {
        name.textContent = current.employee + ' · ' + CATEGORY[current.category] + ' · ' + date(current.day);
        for (const [label, value] of [['Situação', SITUATION[current.state]], ['Parte da empresa', money(current.due)], ['Pago', money(current.paid)], ['Falta pagar', money(current.left)]]) {
          make(facts, 'dt', '', label); make(facts, 'dd', '', value);
        }
        for (const e of current.entries) {
          make(entries, 'li', '', [e.payment ? 'Pagamento' : 'Estorno', money(e.amount), e.means, date(e.day), e.note, 'registrado em ' + dateTime(e.at)].filter(Boolean).join(' · '));
        }
        entry.replaceChildren();
        make(entry, 'option', '', 'Selecione o pagamento').value = '';
        for (const e of current.entries.filter(e => e.open)) make(entry, 'option', '', money(e.amount) + ' · ' + e.means + ' · ' + date(e.day)).value = e.id;
        amount.value = local(current.left); paymentDay.offer('');
      }
    }
    pay.hidden = !current || !c.active || current.left === '0';
    back.hidden = !current || !c.active || !current.entries.some(e => e.open);
    analyze(state);
    update(state, c.retryable);
    if (changed && current) name.focus();
    paymentDay.refuse(c.refusedDay);
  }
  const c = new Reimbursements(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  pay.onsubmit = e => {
    e.preventDefault();
    const { authority, detail: current } = c.state, value = cents(amount.value);
    if (!authority || !current || c.locked) return;
    if (value !== null && !browser.confirm('Registrar o pagamento de ' + money(value) + ' a ' + current.employee + ' em ' + authority.organization.name + '?\n' +
      method.selectedOptions[0].text + ' · ' + date(paidOn.value) + '\nO Abastevo não envia dinheiro: confirme só se o pagamento já foi feito.')) return;
    void c.pay({ amount: amount.value, day: paidOn.value, method: method.value, note: note.value.trim() }, browser.crypto.randomUUID());
  };
  back.onsubmit = e => {
    e.preventDefault();
    const { authority, detail: current } = c.state, chosen = current?.entries.find(x => x.id === entry.value);
    if (!authority || !current || !chosen || c.locked) return;
    if (!browser.confirm('Estornar o pagamento de ' + money(chosen.amount) + ' a ' + current.employee + ' em ' + authority.organization.name + '?\nOs dois registros ficam no histórico.')) return;
    void c.reverse(chosen.id, reason.value.trim(), browser.crypto.randomUUID());
  };
  return c;
}
