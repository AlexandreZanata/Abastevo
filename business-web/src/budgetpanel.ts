import { budgetReview } from './financepanel.js';
import { type CompanyTransport } from './api.js';
import { Budgets, CATEGORY, DIMENSION, KIND } from './budgets.js';
import { cents } from './expensereviews.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';

const date = (value: string) => value.split('-').reverse().join('/');
const local = (value: string) => value === '0' ? '' : value.padStart(3, '0').replace(/(\d{2})$/, ',$1');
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
  // B-BR-EMP-790: whether an approval may pass a limit, and by how much.
  const above = make(panel, 'details', 'overrun');
  make(above, 'summary', '', 'Gastos acima do limite');
  make(above, 'p', '', 'Por padrão, um gasto que passa do limite não é aprovado. A empresa pode permitir a aprovação como exceção, com um motivo, por quem analisa o gasto e cuida do orçamento de toda a empresa. O limite não muda.', 'field-help');
  button(above, 'overrun-load', 'Consultar regra', () => { void c.loadRule(); });
  const now = make(above, 'p', 'overrun-now'), change = form(above, 'overrun-form'), pair = area(change, 'field-grid');
  const allow = select(pair, 'overrun-allow', 'Aprovação acima do limite', { no: 'Não permitir', yes: 'Permitir como exceção' });
  const most = input(pair, 'overrun-maximum', 'Máximo acima de cada limite (R$)', 'text', false);
  most.inputMode = 'decimal'; most.maxLength = 14; most.placeholder = 'Sem máximo'; most.setAttribute('aria-describedby', 'budgets-overrun-note budgets-status');
  const note = make(change, 'p', 'overrun-note', 'Em branco, não há máximo. O máximo conta tudo o que já passou do mesmo limite, e não só o gasto em análise.', 'field-help');
  button(change, 'overrun-save', 'Salvar regra');
  const readAt = make(panel, 'p', 'read-at', '', 'field-help');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const analyze = budgetReview(rows);
  const next = button(panel, 'next', 'Mais limites', () => { void c.list(true); });
  let created = '', seen: unknown = null, ruled: Budgets['state']['rule'] = null;
  let last: Budgets['state']['authority'] = null, previous: Budgets['state']['choices'] = [];
  function draw(state: Budgets['state']) {
    const { authority, choices } = state;
    if (last !== authority) {
      create.reset(); add.open = above.open = false; last = authority;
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
    above.hidden = !c.whole('budg.budget.manage'); now.hidden = !state.rule; change.hidden = !state.rule || !c.active;
    if (ruled !== state.rule) {
      ruled = state.rule;
      allow.value = ruled?.allowed ? 'yes' : 'no'; most.value = local(ruled?.maximum ?? '0');
      now.textContent = !ruled ? '' : [!ruled.allowed ? 'Hoje nenhum gasto passa do limite.' : ruled.maximum === '0' ? 'Hoje uma exceção pode passar do limite, sem máximo.' : 'Hoje uma exceção pode deixar cada limite até ' + money(ruled.maximum) + ' acima.',
        ruled.at && 'Última mudança em ' + dateTime(ruled.at) + '.'].filter(Boolean).join(' ');
    }
    most.parentElement!.hidden = note.hidden = allow.value !== 'yes';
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
      if (line.exceptions) {
        const passed = state.passed?.line === line.id ? state.passed : null;
        make(row, 'p', '', line.exceptions === 1 ? 'Uma aprovação passou deste limite como exceção.' : line.exceptions + ' aprovações passaram deste limite como exceção.');
        if (!passed || passed.cursor) button(row, '', passed ? 'Mais exceções' : 'Ver exceções', () => { void c.exceptions(line.id, !!passed); });
        if (passed) {
          const items = make(row, 'ul', '', '', 'record-list'); items.setAttribute('aria-label', 'Exceções deste limite');
          for (const item of passed.items) {
            const entry = make(items, 'li');
            make(entry, 'p', '', dateTime(item.at) + ' · ' + KIND[item.kind] + ' · Referência ' + item.record.slice(-8));
            make(entry, 'p', '', 'O limite ficou ' + money(item.over) + ' acima. Motivo: ' + item.reason);
          }
        }
      }
      if (line.target && !name && c.dimensions.includes(line.dimension)) {
        const current = state.dimension === line.dimension;
        if (!current || state.more) button(row, '', current ? 'Consultar mais destinos' : 'Consultar nomes', () => { void c.choose(line.dimension, current); });
      }
    }
    if (state.created && state.created !== created) { limit.value = ''; add.open = false; }
    created = state.created;
    analyze(state);
    update(state, c.retryable);
    submit.disabled ||= specific && !choices.length;
  }
  const c = new Budgets(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  dimension.onchange = () => { void c.choose(dimension.value as keyof typeof DIMENSION); };
  allow.onchange = () => { most.parentElement!.hidden = note.hidden = allow.value !== 'yes'; };
  change.onsubmit = e => {
    e.preventDefault();
    const { authority } = c.state, allowed = allow.value === 'yes';
    if (authority && !c.locked && c.active && browser.confirm((allowed ? 'Permitir aprovações acima do limite em ' : 'Não permitir aprovações acima do limite em ') + authority.organization.name + '?\nA regra vale já para a próxima aprovação.')) {
      void c.saveRule(allowed, most.value, browser.crypto.randomUUID());
    }
  };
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
