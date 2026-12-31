import { type CompanyTransport } from './api.js';
import { dayText } from './companyday.js';
import { BUCKETS, type Figures, FiscalAccountant, type Side } from './fiscalaccountant.js';
import { count, dateTime, exactMoney } from './format.js';
import { controls } from './privatepanel.js';

const monthText = (month: string) => month.slice(5) + '/' + month.slice(0, 4);
const cutoffText = (at: string) => at ? 'Lançamentos registrados até ' + dateTime(at) + '.' : 'Nenhum lançamento registrado até agora.';

export function mountFiscalAccountant(doc: Document, api: CompanyTransport, lost: (message: string) => void) {
  const { make, area, form, button, input, panel, title, retry, update } = controls(doc, 'fiscalaccountant');
  title.textContent = 'Resultado e saldos';
  make(panel, 'p', '', 'O resultado e os saldos abrangem toda a empresa, mesmo quando um estabelecimento está selecionado no Fiscal. São valores gerenciais, antes de qualquer imposto. Não são apuração de tributos nem demonstração contábil. Os arquivos ficam em Relatórios e exportações, conforme o seu cargo, com os lançamentos até o momento de cada pedido.', 'field-help');
  const fields = (parent: HTMLElement, values: Record<string, string>) => {
    const list = make(parent, 'dl', '', '', 'record-fields');
    for (const [name, value] of Object.entries(values)) {
      make(list, 'dt', '', name); make(list, 'dd', '', value);
    }
  };
  const lines = (v: Figures) => ({
    'Receita bruta de vendas e serviços': exactMoney(v.gross_revenue), 'Devoluções': exactMoney(-v.returned), 'Vendas e serviços estornados': exactMoney(-v.reversed),
    'Receita líquida': exactMoney(v.revenue), 'Custo das mercadorias vendidas': exactMoney(-v.cost), 'Lucro bruto': exactMoney(v.gross_profit),
    'Despesas e retiradas para consumo': exactMoney(-v.expense), 'Ajustes de inventário e de compras': exactMoney(v.adjustment),
    'Resultado gerencial': exactMoney(v.result), 'Lançamentos': count(v.entries),
  });

  const statement = area(panel);
  make(statement, 'h3', '', 'Resultado do período');
  const search = form(statement, 'income', 'inline-form');
  const month = (id: string, label: string) => {
    const field = input(search, id, label, 'month');
    field.min = '2000-01'; field.max = '2099-12'; field.placeholder = 'AAAA-MM';
    return field;
  };
  const from = month('from', 'Primeiro mês'), to = month('to', 'Último mês');
  button(search, 'income-load', 'Consultar resultado');
  make(statement, 'p', '', 'Até 12 meses. O mês é o da data informada no lançamento. Sem data, vale o dia do registro. Uma devolução ou um estorno entra no mês da própria data. Juros, descontos, tarifas e saldos baixados sem pagamento não entram neste resultado. Consulte-os em Recebimentos e pagamentos.', 'field-help');
  const income = area(statement);
  income.id = 'fiscalaccountant-statement';

  const open = area(panel);
  make(open, 'h3', '', 'Saldos em aberto por vencimento');
  make(open, 'p', '', 'Tudo o que ainda está em aberto, de qualquer mês. A idade conta dias corridos no calendário da empresa.', 'field-help');
  button(open, 'ageing-load', 'Consultar saldos', () => { void c.balances(); });
  const balances = area(open);
  balances.id = 'fiscalaccountant-balances';

  function showIncome(state: FiscalAccountant['state']) {
    income.replaceChildren();
    if (!state.income) return;
    const { months, total, asOf } = state.income;
    make(income, 'h4', '', 'Total de ' + monthText(state.income.from) + (months.length > 1 ? ' a ' + monthText(state.income.to) : ''));
    fields(income, lines(total));
    make(income, 'p', 'income-cutoff', cutoffText(asOf), 'field-help');
    if (months.length === 1) return;
    for (const m of months) {
      const row = make(income, 'details');
      make(row, 'summary', '', monthText(m.month) + ' · Resultado ' + exactMoney(m.result));
      fields(row, lines(m));
    }
  }
  function showSide(name: string, side: Side) {
    make(balances, 'h4', '', name + ' · ' + exactMoney(side.total));
    fields(balances, Object.fromEntries(side.buckets.map(b => [BUCKETS[b.bucket],
      exactMoney(b.amount) + (b.parts ? ' · ' + count(b.parts) + (b.parts === 1 ? ' parcela ou conta' : ' parcelas ou contas') : '')])));
  }
  function showBalances(state: FiscalAccountant['state']) {
    balances.replaceChildren();
    if (!state.ageing) return;
    showSide('A receber', state.ageing.receivable);
    showSide('A pagar', state.ageing.payable);
    make(balances, 'p', 'ageing-cutoff', 'Idade em ' + dayText(state.ageing.today) + '. ' + cutoffText(state.ageing.asOf), 'field-help');
  }
  let shown: { income: unknown; ageing: unknown } = { income: null, ageing: null };
  const c = new FiscalAccountant(api, state => {
    if (!state.authority) search.reset();
    open.hidden = !c.cash;
    if (shown.income !== state.income) showIncome(state);
    if (shown.ageing !== state.ageing) showBalances(state);
    shown = { income: state.income, ageing: state.ageing };
    hide();
    update(state, c.retryable);
  }, lost);
  // The months on screen are the months of the figures.
  function hide() {
    const v = c.state.income;
    income.hidden = !v || v.from !== from.value || v.to !== to.value;
  }
  from.oninput = to.oninput = hide;
  search.onsubmit = event => { event.preventDefault(); void c.statement(from.value, to.value); };
  retry.onclick = () => { void c.retry(); };
  return c;
}
