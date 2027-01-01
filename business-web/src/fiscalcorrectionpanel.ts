import type { Fiscal, FiscalEntry } from './fiscal.js';
import { companyDay, dayField, dayText } from './companyday.js';
import type { StockItem } from './fiscalstock.js';
import { acquiredNow, remaining } from './fiscalcorrection.js';
import { dateTime, money, quantity } from './format.js';
import type { controls } from './privatepanel.js';

const decimal = (value: number, digits: number) => {
  const text = String(value).padStart(digits + 1, '0');
  // Plain “100” reads as units. “100,000” can be taken for a hundred thousand.
  const fraction = digits === 3 ? text.slice(-3).replace(/0+$/, '') : text.slice(-digits);
  return text.slice(0, -digits) + (fraction && ',' + fraction);
};
const signed = (value: number, text: string) => (value > 0 ? '+' : '') + text;

export function mountFiscalCorrection(ui: ReturnType<typeof controls>, c: Fiscal, host: HTMLDetailsElement, browser: Window) {
  const {make, form, area, button, input} = ui;
  const box = form(host, 'correction');
  const title = make(box, 'h3', 'correction-title', 'Corrigir compra');
  title.tabIndex = -1;
  box.setAttribute('aria-labelledby', title.id);
  const facts = make(box, 'p', 'correction-facts');
  const grid = area(box, 'field-grid');
  const amount = input(grid, 'correction-quantity', 'Quantidade correta');
  const total = input(grid, 'correction-amount', 'Valor total correto (R$)');
  amount.inputMode = total.inputMode = 'decimal';
  const help = make(box, 'p', 'correction-help', 'Informe como a compra deveria ter sido registrada. Se ela não aconteceu, informe zero nos dois campos. ' +
    'A compra original e as vendas não mudam. A diferença dos itens que já saíram aparece como variação de inventário, e a conta a pagar passa ao valor correto.', 'field-help');
  amount.setAttribute('aria-describedby', help.id);
  total.setAttribute('aria-describedby', help.id);
  const actions = area(box, 'state-actions');
  button(actions, 'correction-save', 'Registrar correção');
  button(actions, 'correction-cancel', 'Cancelar correção', () => {
    const from = trigger;
    close();
    from?.focus();
  });
  const returns = form(host, 'return');
  const heading = make(returns, 'h3', 'return-title');
  heading.tabIndex = -1;
  returns.setAttribute('aria-labelledby', heading.id);
  const detail = make(returns, 'p', 'return-facts');
  const why = make(returns, 'p', 'return-help', '', 'field-help');
  const controls = area(returns, 'field-grid');
  const units = input(controls, 'return-quantity', 'Quantidade a devolver');
  units.inputMode = 'decimal';
  units.setAttribute('aria-describedby', detail.id + ' ' + why.id);
  const day = input(controls, 'return-occurred', 'Data da devolução (opcional)', 'date', false);
  const calendar = dayField(day, () => companyDay(c.state.authority?.timeZone), () => ({ first:'2000-01-01', early:'Confira a data da devolução.' }));
  const timing = make(returns, 'p', 'return-day', 'Em branco, vale o dia de hoje na empresa. O registro não transfere dinheiro nem emite uma nota.', 'field-help');
  day.setAttribute('aria-describedby', timing.id);
  const buttons = area(returns, 'state-actions');
  button(buttons, 'return-save', 'Registrar devolução');
  button(buttons, 'return-cancel', 'Cancelar', () => {
    const from = trigger;
    close();
    from?.focus();
  });
  let reviewed: StockItem | null = null;
  let source: FiscalEntry | null = null;
  let trigger: HTMLButtonElement | null = null;
  function close() {
    source = trigger = reviewed = null;
    returns.hidden = true;
    returns.reset();
    detail.textContent = why.textContent = heading.textContent = '';
    box.hidden = true;
    box.reset();
    facts.textContent = '';
  }
  close();

  function offer(row: HTMLElement, entry: FiscalEntry) {
    const action = button(row, '', 'Corrigir compra', () => { void open(entry, action); });
    action.setAttribute('aria-label', 'Corrigir compra de ' + entry.sku + ' de ' + dateTime(entry.at));
    action.setAttribute('aria-controls', box.id);
  }
  function offerReturn(row: HTMLElement, entry: FiscalEntry) {
    const label = entry.kind === 'SALE' ? 'Devolução do cliente' : 'Devolução ao fornecedor';
    const action = button(row, '', label, () => { void open(entry, action, label); });
    action.setAttribute('aria-label', label + ' · ' + entry.sku + ' · ' + dateTime(entry.at) + ' · ' + entry.id.slice(-8));
    action.setAttribute('aria-controls', returns.id);
  }
  async function open(entry: FiscalEntry, action: HTMLButtonElement, label = '') {
    const {view} = c.state;
    if (!c.writable || !view) return;
    // The item can be on another page. Read its exact revision first.
    if (!c.stockCurrent(entry.sku)) await c.stockFind(entry.sku);
    const item = c.stockCurrent(entry.sku);
    if (c.state.view !== view || !c.writable || !item) return;
    close();
    source = entry;
    trigger = action;
    if (label) {
      reviewed = item;
      const left = remaining(entry);
      heading.textContent = label;
      detail.textContent = [entry.sku, dateTime(entry.at), 'Restam ' + quantity(left.quantity, entry.unit) + ' por ' + money(left.value),
        'Em estoque ' + quantity(item.quantity, item.unit), 'Revisão ' + item.revision].join(' · ');
      why.textContent = entry.kind === 'SALE'
        ? 'Informe quanto voltou ao estoque. A venda e o valor a receber serão reduzidos. O rascunho da venda deixará de valer.'
        : 'Informe quanto saiu do estoque. O crédito reduz o valor a pagar. A diferença para o custo médio aparece como variação de inventário.';
      calendar.offer('');
      returns.hidden = false;
      heading.focus();
      return;
    }
    const now = acquiredNow(entry);
    facts.textContent = entry.sku + ' · ' + dateTime(entry.at) + ' · Em vigor ' + quantity(now.quantity, entry.unit) + ' por ' + money(now.value) +
      ' · Estoque atual ' + quantity(item.quantity, item.unit);
    amount.value = decimal(now.quantity, 3);
    total.value = decimal(now.value, 2);
    box.hidden = false;
    title.focus();
  }
  box.onsubmit = event => {
    event.preventDefault();
    const entry = source;
    if (!entry || !c.writable) return;
    void c.amend({id:entry.id, quantity:amount.value, amount:total.value}, browser.crypto.randomUUID(), fields =>
      browser.confirm((c.state.authority?.organization.name ?? '') + '\nCorrigir a compra de ' + entry.sku + ' de ' + dateTime(entry.at) +
        '\nDiferença de quantidade: ' + signed(fields.quantity_delta_milli, quantity(fields.quantity_delta_milli, entry.unit)) +
        '\nDiferença de valor: ' + signed(fields.value_delta_centavos, money(fields.value_delta_centavos)) +
        '\nO histórico será preservado. Confirmar a correção?'));
  };
  returns.onsubmit = event => {
    event.preventDefault();
    const entry = source;
    if (!entry || !c.writable || !reviewed || reviewed !== c.stockCurrent(entry.sku)) return;
    void c.returnGoods({id:entry.id, quantity:units.value, occurred:day.value}, browser.crypto.randomUUID(), fields =>
      browser.confirm([c.place, heading.textContent, detail.textContent, 'Lançamento de origem ' + entry.id,
        'Devolver ' + quantity(fields.quantity_milli, entry.unit) + (fields.occurred_on ? ' em ' + dayText(fields.occurred_on) : ' hoje') + '?',
        'O registro não pode ser estornado. Nenhum dinheiro será transferido.'].join('\n')));
  };
  function render(state: Fiscal['state']) {
    // Any new reading replaces the revision the form was opened with.
    if (source && (!state.view?.entries.includes(source) || reviewed && c.stockCurrent(source.sku) !== reviewed)) close();
    box.dataset.denied = returns.dataset.denied = String(!state.view?.write);
  }
  return {offer, offerReturn, render};
}
