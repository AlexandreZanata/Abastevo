import type { Fiscal, FiscalEntry } from './fiscal.js';
import { acquiredNow } from './fiscalcorrection.js';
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
  let source: FiscalEntry | null = null;
  let trigger: HTMLButtonElement | null = null;
  function close() {
    source = trigger = null;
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
  async function open(entry: FiscalEntry, action: HTMLButtonElement) {
    const {view} = c.state;
    if (!c.writable || !view) return;
    // The item can be on another page. Read its exact revision first.
    if (!c.stockCurrent(entry.sku)) await c.stockFind(entry.sku);
    const item = c.stockCurrent(entry.sku);
    if (c.state.view !== view || !c.writable || !item) return;
    source = entry;
    trigger = action;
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
  function render(state: Fiscal['state']) {
    // Any new reading replaces the revision the form was opened with.
    if (source && !state.view?.entries.includes(source)) close();
    box.dataset.denied = String(!state.view?.write);
  }
  return {offer, render};
}
