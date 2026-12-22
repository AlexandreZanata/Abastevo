import { type CompanyTransport } from './api.js';
import { Budgets, CATEGORY, DIMENSION } from './budgets.js';
import { cents } from './expensereviews.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';

const date = (value: string) => value.split('-').reverse().join('/');
export function mountBudgets(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'budgets');
  title.textContent = 'Orçamento da empresa';
  button(heading, 'load', 'Consultar saldos', () => { void c.list(); });
  make(panel, 'p', '', 'O orçamento considera despesas avulsas e abastecimentos. Gastos aprovados e reservas reduzem o saldo. Pendências, ordens de serviço e movimentações de estoque ficam fora desse cálculo.', 'field-help');
  const add = make(panel, 'details', 'new');
  make(add, 'summary', '', 'Cadastrar limite');
  const create = form(add, 'form');
  make(create, 'p', '', 'Para cobrir um mês inteiro, escolha o primeiro dia do mês seguinte como fim. Um limite de R$ 0,00 impede novas aprovações com custo neste alcance.', 'field-help');
  const grid = area(create, 'field-grid');
  const start = input(grid, 'start', 'Primeiro dia incluído', 'date');
  const end = input(grid, 'end', 'Primeiro dia fora do período', 'date');
  const dimension = select(grid, 'dimension', 'Aplicar limite a', {});
  const target = select(grid, 'target', 'Destino do limite', {});
  const more = button(grid, 'more', 'Mais destinos', () => { void c.choose(c.state.dimension, true); });
  const category = select(grid, 'category', 'Categoria', CATEGORY, false);
  const limit = input(grid, 'limit', 'Limite (R$)'); limit.inputMode = 'decimal';
  const submit = button(create, 'save', 'Cadastrar limite');
  const readAt = make(panel, 'p', 'read-at', '', 'field-help');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais limites', () => { void c.list(true); });
  let created = '', seen: unknown = null;
  let last: Budgets['state']['authority'] = null, previous: Budgets['state']['choices'] = [];
  function draw(state: Budgets['state']) {
    const { authority, choices } = state;
    if (last !== authority) {
      create.reset(); add.open = false; last = authority;
      options(dimension, Object.fromEntries(c.dimensions.map(d => [d, DIMENSION[d]])));
    }
    if (previous !== choices) {
      const prior = target.value; previous = choices;
      options(target, { '': 'Selecione uma opção', ...Object.fromEntries(choices.map(item => [item.id, item.name])) });
      if (choices.some(item => item.id === prior)) target.value = prior;
    }
    if (!state.busy) dimension.value = state.dimension;
    const specific = state.dimension !== 'ORGANIZATION';
    target.required = specific; target.parentElement!.hidden = !specific; more.hidden = !state.more;
    add.hidden = !c.active; next.hidden = !state.cursor;
    rows.replaceChildren();
    rows.hidden = !state.lines.length;
    if (seen !== state.lines) { seen = state.lines; readAt.textContent = 'Valores consultados em ' + dateTime(new Date().toISOString()) + '. Consulte de novo antes de decidir um gasto.'; }
    readAt.hidden = !state.lines.length;
    for (const line of state.lines) {
      const row = make(rows, 'li');
      const name = line.dimension === state.dimension ? choices.find(item => item.id === line.target)?.name : '';
      const label = line.target ? name || 'Destino não consultado' : authority?.organization.name;
      make(row, 'strong', '', DIMENSION[line.dimension] + ' · ' + label + ' · ' + CATEGORY[line.category]);
      make(row, 'p', '', 'De ' + date(line.start) + ' até antes de ' + date(line.end));
      make(row, 'strong', '', (line.over ? 'Limite ultrapassado · Saldo ' : 'Disponível ') + money(line.available));
      const summary = make(row, 'dl', '', '', 'record-fields');
      for (const [text, value] of [['Limite', line.limit], ['Aprovado', line.consumed], ['Reservado', line.held], ['Pendente', line.pending]]) {
        make(summary, 'dt', '', text); make(summary, 'dd', '', money(value));
      }
      if (line.target && !name && c.dimensions.includes(line.dimension)) {
        const current = state.dimension === line.dimension;
        if (!current || state.more) button(row, '', current ? 'Consultar mais destinos' : 'Consultar nomes', () => { void c.choose(line.dimension, current); });
      }
    }
    if (state.created && state.created !== created) { limit.value = ''; add.open = false; }
    created = state.created;
    update(state, c.retryable);
    submit.disabled ||= specific && !choices.length;
  }
  const c = new Budgets(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  dimension.onchange = () => { void c.choose(dimension.value as keyof typeof DIMENSION); };
  create.onsubmit = e => {
    e.preventDefault();
    const { authority, dimension: d } = c.state;
    if (!authority || c.locked || d !== dimension.value) return;
    const input = { start: start.value, end: end.value, limit: limit.value, category: category.value,
      ...(d !== 'ORGANIZATION' && { target: target.value }) };
    const value = cents(input.limit);
    const destination = d === 'ORGANIZATION' ? DIMENSION[d] : DIMENSION[d] + ' · ' + target.selectedOptions[0].text;
    if (value !== null && input.start < input.end &&
        !browser.confirm('Cadastrar limite de ' + money(value) + ' em ' + authority.organization.name + '?\n' +
          destination + ' · ' + category.selectedOptions[0].text + '\nDe ' + date(input.start) + ' até antes de ' + date(input.end) + '.')) return;
    void c.create(input, browser.crypto.randomUUID());
  };
  return c;
}
