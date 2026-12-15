import { type CompanyTransport } from './api.js';
import { moment } from './format.js';
import { controls } from './privatepanel.js';
import { Periods, STATES, STEPS } from './periods.js';

const display = (month: string) => month.split('-').reverse().join('/');
export function mountPeriods(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, area, form, button, input, select, panel, title, retry, update } = controls(doc, 'periods');
  title.textContent = 'Períodos financeiros';
  make(panel, 'p', '', 'O fechamento protege os lançamentos de toda a empresa pelo mês contábil. Consulte um mês para ver se está aberto ou procure fechamentos anteriores.', 'field-help');
  const search = area(panel, 'field-grid');
  const read = form(search, 'lookup');
  const month = input(read, 'month', 'Mês contábil', 'month');
  month.min = '0001-01'; month.max = '9999-12';
  button(read, 'read', 'Consultar mês');
  const past = form(search, 'records');
  const filter = select(past, 'filter', 'Fechamentos anteriores', { '': 'Todos', LOCKED: 'Fechados', REOPENED: 'Reabertos' }, false);
  button(past, 'load', 'Listar períodos');
  const list = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Ver mais períodos', () => { void c.next(); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  const heading = make(detail, 'h3', 'summary'); heading.tabIndex = -1;
  detail.setAttribute('aria-labelledby', heading.id);
  const history = make(detail, 'ol', 'history', '', 'record-list');
  const command = form(detail, 'command');
  const reason = input(command, 'reason', 'Motivo da reabertura (até 280 caracteres)');
  reason.spellcheck = false;
  const submit = button(command, 'change', '');
  const hint = make(detail, 'p', '', 'Para alterar este período, é preciso ter a permissão correspondente e ter confirmado sua identidade recentemente.', 'field-help');
  let displayed: Periods['state']['detail'] = null;
  function refresh() {
    detail.hidden = !displayed || month.value !== displayed.month;
    next.hidden = !c.state.cursor || filter.value !== c.state.filter;
    list.hidden = !c.state.items.length || filter.value !== c.state.filter;
  }
  function draw(state: Periods['state']) {
    const value = state.detail;
    if (!state.authority) { read.reset(); past.reset(); }
    if (displayed !== value) {
      reason.value = ''; displayed = value;
      heading.textContent = ''; history.replaceChildren();
      if (value) {
        month.value = value.month;
        heading.textContent = display(value.month) + ' · ' + STATES[value.state] + ' · Revisão ' + value.revision;
        for (const row of value.history) {
          const item = make(history, 'li');
          make(item, 'strong', '', STEPS[row.event] + ' · ' + moment(row.at));
          if (row.reason) make(item, 'p', '', row.reason);
          const actor = make(item, 'details');
          make(actor, 'summary', '', 'Responsável pela revisão ' + row.revision);
          make(actor, 'p', '', 'Conta ' + row.actor + ' · Vínculo ' + row.member);
          make(actor, 'p', '', 'Permissão de ' + (row.event === 'REOPEN' ? 'reabertura' : 'fechamento') + ' · Operação ' + row.operation);
        }
        const reopening = value.state === 'LOCKED';
        command.hidden = !c.canChange; hint.hidden = c.canChange;
        reason.parentElement!.hidden = !reopening; reason.required = reopening;
        submit.textContent = reopening ? 'Reabrir período' : value.state === 'OPEN' ? 'Fechar período' : 'Fechar novamente';
      }
    }
    list.replaceChildren();
    for (const item of state.items) {
      button(make(list, 'li'), '', display(item.month) + ' · ' + STATES[item.state], () => { void c.read(item.month); });
    }
    update(state, c.retryable); refresh();
  }
  const c = new Periods(api, draw, lost);
  read.onsubmit = e => { e.preventDefault(); void c.read(month.value); };
  past.onsubmit = e => { e.preventDefault(); void c.list(filter.value); };
  filter.onchange = month.oninput = refresh;
  command.onsubmit = e => {
    e.preventDefault();
    const { authority, detail: value } = c.state;
    if (!authority || c.locked || !value || value.month !== month.value || !c.canChange) return;
    if (browser.confirm(submit.textContent + ' de ' + display(value.month) + ' para toda a empresa ' + authority.organization.name + '?')) {
      void c.change(value.state === 'LOCKED' ? reason.value : '', browser.crypto.randomUUID());
    }
  };
  retry.onclick = () => { void c.retry(); };
  return c;
}
