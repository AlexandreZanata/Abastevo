import { billReview } from './financepanel.js';
import { type CompanyTransport } from './api.js';
import { dayField } from './companyday.js';
import { cents } from './expensereviews.js';
import { dateTime, money } from './format.js';
import { type Cost, PAID_BY, Payables, SHOWN, type Shown, SITUATION, sum } from './payables.js';
import { controls } from './privatepanel.js';

const date = (value: string) => value.split('-').reverse().join('/');
const local = (value: string) => value.padStart(3, '0').replace(/(\d{2})$/, ',$1');
const many = (n: number, one: string, more: string) => n + ' ' + (n === 1 ? one : more);

export function mountPayables(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, options, select, panel, title, heading, retry, update } = controls(doc, 'payables');
  title.textContent = 'Contas a pagar';
  const actions = area(heading, 'state-actions');
  button(actions, 'load', 'Contas em aberto', () => { void c.list(false); });
  button(actions, 'all', 'Todas as contas', () => { void c.list(true); });
  const start = button(actions, 'start', 'Registrar conta', () => { void c.start(); });
  make(panel, 'p', 'help', 'Uma conta reúne despesas já aprovadas que a empresa ainda deve a um fornecedor. O custo já foi contado quando a despesa foi aprovada: registrar a conta ou o pagamento não muda nenhum total de custos. O Abastevo só anota: nenhum dinheiro sai por aqui e o fornecedor não é avisado.', 'field-help');
  const total = make(panel, 'p', 'total');
  const filter = area(panel, 'field-grid');
  const only = select(filter, 'only', 'Mostrar contas de', {}, false);

  const creating = form(panel, 'create');
  make(creating, 'h3', '', 'Registrar uma conta a pagar');
  const grid = area(creating, 'field-grid');
  const supplier = select(grid, 'supplier', 'Fornecedor', {});
  const shown = select(grid, 'shown', 'Despesas mostradas', SHOWN);
  const document = input(grid, 'document', 'Número da nota ou fatura (opcional)', 'text', false); document.maxLength = 60;
  const due = input(grid, 'due', 'Vencimento (opcional)', 'date', false); due.min = '2000-01-01'; due.max = '2099-12-31';
  const choice = make(creating, 'fieldset', 'costs');
  make(choice, 'legend', '', 'Despesas aprovadas que entram nesta conta');
  const mark = button(choice, 'mark', 'Marcar as mostradas', () => { for (const box of boxes()) box.checked = true; count(); });
  const costs = make(choice, 'ul', 'costs-list', '', 'record-list');
  const more = button(creating, 'more', 'Mais despesas', () => { void c.start(c.state.shown, supplier.value, true); });
  const chosenSum = make(creating, 'p', 'sum'); chosenSum.setAttribute('role', 'status');
  const other = make(creating, 'p', 'other', '', 'field-help'); other.setAttribute('role', 'status');
  button(creating, 'save', 'Registrar conta');

  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const analyze = billReview(rows, id => { void c.open(id); });
  const next = button(panel, 'next', 'Mais contas', () => { void c.list(c.state.history, c.state.supplier, true); });
  const detail = area(panel); detail.id = 'payables-detail';
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const facts = make(detail, 'dl', 'facts', '', 'record-fields');
  const notice = make(detail, 'p', 'notice', '', 'field-help');
  make(detail, 'h4', '', 'Despesas desta conta');
  const lines = make(detail, 'ul', 'lines', '', 'record-list');
  make(detail, 'h4', '', 'Histórico desta conta');
  const entries = make(detail, 'ol', 'entries', '', 'record-list');

  const pay = form(detail, 'pay');
  make(pay, 'h4', '', 'Anotar um pagamento que já foi feito');
  const paying = area(pay, 'field-grid');
  const amount = input(paying, 'amount', 'Valor pago (R$)'); amount.inputMode = 'decimal';
  const paidOn = input(paying, 'day', 'Data do pagamento', 'date');
  const method = select(paying, 'method', 'Meio', { '': 'Selecione o meio', ...PAID_BY });
  const note = input(paying, 'note', 'Observação (opcional)', 'text', false); note.maxLength = 280;
  button(pay, 'pay-save', 'Anotar pagamento');
  const back = form(detail, 'reverse');
  make(back, 'h4', '', 'Estornar um pagamento anotado por engano');
  const undoing = area(back, 'field-grid');
  const entry = select(undoing, 'entry', 'Pagamento', {});
  const reason = input(undoing, 'reason', 'Motivo do estorno'); reason.maxLength = 280;
  button(back, 'undo', 'Registrar estorno');
  const stop = form(detail, 'cancel');
  make(stop, 'h4', '', 'Cancelar esta conta');
  make(stop, 'p', '', 'Use quando a conta foi registrada por engano. As despesas continuam aprovadas e podem entrar em outra conta.', 'field-help');
  const why = input(area(stop, 'field-grid'), 'why', 'Motivo do cancelamento'); why.maxLength = 280;
  button(stop, 'cancel-save', 'Cancelar conta');
  let current: Payables['state']['detail'] = null, listed: Cost[] = [], offered = false;
  const paymentDay = dayField(paidOn, () => c.today, () => ({ first: current?.first ?? '', early: 'A despesa mais antiga desta conta é de ' + date(current?.first ?? '') + '. O pagamento não pode ter data anterior.' }));

  const boxes = () => [...costs.querySelectorAll<HTMLInputElement>('input')];
  const picked = () => { const ids = new Set(boxes().filter(box => box.checked).map(box => box.value)); return listed.filter(cost => ids.has(cost.id)); };
  // The amount follows the marks. A supplier other than the linked one is
  // allowed, and the person sees the difference before recording it.
  function count() {
    const marked = picked(), linked = [...new Set(marked.filter(cost => cost.supplierId && supplier.value && cost.supplierId !== supplier.value).map(cost => cost.supplier))];
    chosenSum.textContent = marked.length ? many(marked.length, 'despesa marcada', 'despesas marcadas') + ' · a empresa deve ' + money(sum(marked.map(cost => cost.amount))) : 'Nenhuma despesa marcada.';
    other.textContent = linked.length ? 'Há abastecimento ligado a outro fornecedor: ' + linked.join(', ') + '. Confira se a conta é mesmo de ' + (supplier.selectedOptions[0]?.text ?? '') + '.' : '';
    other.hidden = !other.textContent;
  }
  const about = (cost: Cost) => cost.category + ' de ' + date(cost.day);
  function drawCosts(state: Payables['state']) {
    const kept = new Set(picked().map(cost => cost.id));
    listed = state.costs; costs.replaceChildren();
    for (const cost of listed) {
      const label = make(make(costs, 'li'), 'label', '', '', 'check-label'), box = make(label, 'input');
      box.type = 'checkbox'; box.value = cost.id; box.checked = kept.has(cost.id);
      label.append(' ' + [about(cost), money(cost.amount), cost.declared && 'forma declarada: ' + cost.declared, cost.supplier && 'ligado a ' + cost.supplier].filter(Boolean).join(' · '));
      // The supplier that the company linked to the fueling is proposed once.
      box.onchange = () => { if (box.checked && !supplier.value && state.suppliers.some(s => s.id === cost.supplierId)) supplier.value = cost.supplierId; count(); };
    }
    choice.hidden = !listed.length; more.hidden = !state.more; mark.hidden = listed.length < 2;
  }
  function drawDetail(item: NonNullable<Payables['state']['detail']>) {
    name.textContent = 'Conta de ' + item.supplier + (item.document && ' · ' + item.document);
    const values: [string, string][] = [['Situação', SITUATION[item.state] + (item.late ? ', vencida' : '')], ['Vencimento', item.due ? date(item.due) : 'Não informado'],
      ['Valor da conta', money(item.owed)], ['Pagamentos anotados', money(item.paid)], ['Falta pagar', money(item.left)]];
    if (item.over !== '0') values.push(['Pago acima do devido', money(item.over)]);
    if (item.supplierOpen !== item.left) values.push(['Em aberto com este fornecedor, somando todas as contas', money(item.supplierOpen)]);
    for (const [label, value] of values) { make(facts, 'dt', '', label); make(facts, 'dd', '', value); }
    notice.textContent = item.state === 'OVERPAID' ? 'O valor aprovado das despesas diminuiu depois do pagamento. Se o fornecedor devolveu a diferença, estorne o pagamento e anote o valor certo.' :
      item.state === 'NOTHING' ? 'As despesas desta conta deixaram de ser aprovadas antes de qualquer pagamento. Não há nada a pagar.' : '';
    notice.hidden = !notice.textContent;
    for (const line of item.lines) {
      make(lines, 'li', '', [about(line), line.amount === '0' ? 'não é mais devida' : money(line.amount), line.linked && 'o abastecimento está ligado a ' + line.linked].filter(Boolean).join(' · '));
    }
    for (const e of item.entries) make(entries, 'li', '', [e.title, e.amount && money(e.amount), e.method, e.day && date(e.day), e.note, 'anotado em ' + dateTime(e.at)].filter(Boolean).join(' · '));
    options(entry, { '': 'Selecione o pagamento', ...Object.fromEntries(item.entries.filter(e => e.open).map(e => [e.id, [money(e.amount), e.method, date(e.day)].join(' · ')])) });
    amount.value = local(item.left); paymentDay.offer(c.today);
  }
  function draw(state: Payables['state']) {
    start.hidden = !c.active;
    total.textContent = state.records ? 'A empresa ainda deve ' + money(state.total) + (state.supplier ? ' a este fornecedor' : '') + ' em ' + many(state.records, 'conta', 'contas') +
      (state.lateRecords ? '. Vencido: ' + money(state.late) + ' em ' + many(state.lateRecords, 'conta', 'contas') : '') + '.' : '';
    total.hidden = !total.textContent;
    // A supplier out of use keeps its payables, so the list can still name it.
    const known = new Map([...state.items.map(item => [item.supplierId, item.supplier] as const), ...state.suppliers.map(s => [s.id, s.name] as const)]);
    options(only, { '': 'Todos os fornecedores', ...Object.fromEntries(known) }); only.value = state.supplier;
    filter.hidden = !known.size;

    creating.hidden = !state.creating;
    if (state.creating) {
      const kept = supplier.value;
      if (!offered) { creating.reset(); costs.replaceChildren(); listed = []; }
      options(supplier, { '': 'Selecione o fornecedor', ...Object.fromEntries(state.suppliers.map(s => [s.id, s.name])) });
      supplier.value = offered && state.suppliers.some(s => s.id === kept) ? kept : '';
      shown.value = state.shown;
      if (state.costs !== listed) drawCosts(state);
      count();
    }
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const item of state.items) {
      const li = make(rows, 'li');
      make(li, 'strong', '', item.supplier + (item.document && ' · ' + item.document));
      make(li, 'p', '', [SITUATION[item.state], item.left === '0' ? '' : 'falta pagar ' + money(item.left) + (item.paid === '0' ? '' : ' de ' + money(item.owed)), item.over === '0' ? '' : money(item.over) + ' a mais',
        item.due && item.left !== '0' ? (item.late ? 'venceu em ' : 'vence em ') + date(item.due) : '', many(item.expenses, 'despesa', 'despesas')].filter(Boolean).join(' · '));
      button(li, '', 'Ver conta', () => { void c.open(item.id); }).setAttribute('aria-label', ['Ver conta de ' + item.supplier, item.document, item.left === '0' ? SITUATION[item.state] : 'falta pagar ' + money(item.left)].filter(Boolean).join(', '));
    }
    const changed = state.detail !== current;
    current = state.detail; detail.hidden = !current;
    if (changed) {
      for (const list of [facts, lines, entries]) list.replaceChildren();
      for (const f of [pay, back, stop]) f.reset();
      if (current) drawDetail(current);
    }
    pay.hidden = !current || !c.active || current.left === '0';
    back.hidden = !current || !c.active || !current.entries.some(e => e.open);
    stop.hidden = !c.cancellable;
    analyze(state, c.today);
    update(state, c.retryable);
    if (changed && current) name.focus();
    else if (state.creating && !offered) supplier.focus();
    offered = state.creating;
    paymentDay.refuse(c.refusedDay);
  }
  const c = new Payables(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  const company = () => c.state.authority?.organization.name ?? '';
  const text = (el: HTMLSelectElement) => el.selectedOptions[0]?.text ?? '';
  only.onchange = () => { void c.list(c.state.history, only.value); };
  supplier.onchange = () => { if (shown.value === 'SUPPLIER' && supplier.value) void c.start('SUPPLIER', supplier.value); else count(); };
  shown.onchange = () => { void c.start(shown.value as Shown, supplier.value); };
  creating.onsubmit = e => {
    e.preventDefault();
    const marked = picked();
    if (c.locked) return;
    if (supplier.value && marked.length && !browser.confirm('Registrar que ' + company() + ' deve ' + money(sum(marked.map(cost => cost.amount))) + ' a ' + text(supplier) + '?\n' +
      many(marked.length, 'despesa', 'despesas') + (due.value && ' · vence em ' + date(due.value)) + '\nIsto não paga o fornecedor e não muda o custo da empresa.')) return;
    void c.record({ supplier: supplier.value, document: document.value.trim(), due: due.value, costs: marked.map(cost => cost.id) }, browser.crypto.randomUUID());
  };
  pay.onsubmit = e => {
    e.preventDefault();
    const { detail: item } = c.state, value = cents(amount.value);
    if (!item || c.locked) return;
    if (value !== null && method.value && !browser.confirm('Anotar o pagamento de ' + money(value) + ' a ' + item.supplier + ' em ' + company() + '?\n' + text(method) + ' · ' + date(paidOn.value) +
      '\nO Abastevo não envia dinheiro: confirme só se o pagamento já foi feito.')) return;
    void c.pay({ amount: amount.value, day: paidOn.value, method: method.value, note: note.value.trim() }, browser.crypto.randomUUID());
  };
  back.onsubmit = e => {
    e.preventDefault();
    const { detail: item } = c.state, chosen = item?.entries.find(x => x.id === entry.value);
    if (!item || !chosen || c.locked) return;
    if (!browser.confirm('Estornar o pagamento de ' + money(chosen.amount) + ' a ' + item.supplier + ' em ' + company() + '?\nO valor volta a ficar em aberto e os dois registros ficam no histórico.')) return;
    void c.reverse(chosen.id, reason.value.trim(), browser.crypto.randomUUID());
  };
  stop.onsubmit = e => {
    e.preventDefault();
    const { detail: item } = c.state;
    if (!item || c.locked) return;
    if (!browser.confirm('Cancelar a conta de ' + item.supplier + ' em ' + company() + '?\nAs despesas continuam aprovadas e a conta fica no histórico.')) return;
    void c.cancel(why.value.trim(), browser.crypto.randomUUID());
  };
  return c;
}
