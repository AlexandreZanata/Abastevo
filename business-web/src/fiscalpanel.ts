import { type CompanyTransport } from './api.js';
import { ACTIONS, COMMANDS, EXPENSE_BUCKETS, EXPENSE_CATEGORIES, type ExpenseAmounts, Fiscal, type FiscalEntry,
  KINDS, directKind, MODELS, PLANS, STATES, UNITS, allowedModels, otherModel, unitOpen } from './fiscal.js';
import { companyDay, dayField, dayText } from './companyday.js';
import { count, dateTime, exactMoney, money, quantity } from './format.js';
import { mountCommercial } from './fiscalcommercialpanel.js';
import { mountFiscalCash } from './fiscalcashpanel.js';
import { mountFiscalClients } from './fiscalclientpanel.js';
import { DOCUMENTS, LIMITS } from './fiscalclients.js';
import { mountFiscalJournal } from './fiscaljournalpanel.js';
import { mountFiscalParties } from './fiscalpartypanel.js';
import { mountFiscalReview } from './fiscalreviewpanel.js';
import { mountFiscalSites } from './fiscalsitepanel.js';
import { mountFiscalStock } from './fiscalstockpanel.js';
import { correctable, adjusted, quantityReturn, returnable } from './fiscalcorrection.js';
import { mountFiscalCorrection } from './fiscalcorrectionpanel.js';
import type { StockItem } from './fiscalstock.js';
import { mountFiscalProduct } from './fiscalproductpanel.js';
import { controls } from './privatepanel.js';
import { known } from './reviewqueue.js';

function balance(item: StockItem): string {
  return quantity(item.quantity, item.unit) + ' · ' + money(item.value) + ' · revisão ' + item.revision;
}

function describe(e: FiscalEntry): string {
  const fields = [KINDS[e.kind], e.transfer && (e.quantity > 0 ? 'Entrada' : 'Saída'), e.sku, e.unit && quantity(e.quantity, e.unit)];
  if (e.kind === 'EXPENSE') fields.push(EXPENSE_BUCKETS[e.expenseCategory ?? 'UNCLASSIFIED']);
  if (e.value) fields.push('Estoque ' + money(e.value));
  if (e.kind === 'SUPPLIER_RETURN') fields.push('Crédito do fornecedor ' + money(e.adjustment - e.value));
  if (e.revenue || e.kind === 'CUSTOMER_RETURN') fields.push('Receita ' + money(e.revenue));
  if (e.cost || e.kind === 'CUSTOMER_RETURN') fields.push('Custo da venda ' + money(e.cost));
  if (e.expense) fields.push('Despesa ' + money(e.expense));
  if (e.adjustment) fields.push('Variação ' + money(e.adjustment));
  if (e.occurred) fields.push('Aconteceu em ' + dayText(e.occurred));
  if (e.opening) fields.push('Saldo anterior ao uso ' + money(e.opening));
  return fields.filter(Boolean).join(' · ');
}

export function mountFiscal(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void,
  open: (target: 'payables' | 'expenses') => void) {
  const ui = controls(doc, 'fiscal');
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = ui;
  title.textContent = 'Fiscal (beta)';
  const refresh = button(heading, 'load', 'Consultar dados', () => { void c.load(); });
  make(panel, 'p', 'beta', 'Beta em Sorriso (MT) · Use dados fictícios. A emissão de notas e a cobrança real estão desativadas.', 'field-help');
  const sites = make(panel, 'div', 'sites');
  const monthly = make(panel, 'details', 'monthly');
  make(monthly, 'summary', '', 'Relatório mensal do Fiscal');
  make(monthly, 'p', '', 'Considera apenas este módulo, no mês da empresa. Inclui todas as páginas. O resultado gerencial não apura impostos nem representa o saldo em caixa.', 'field-help');
  const reportForm = form(monthly, 'report', 'inline-form');
  const month = input(reportForm, 'month', 'Mês de referência', 'month');
  month.min = '2000-01';
  month.max = '2099-12';
  month.placeholder = 'AAAA-MM';
  button(reportForm, 'report-load', 'Consultar mês');
  const monthHeading = make(monthly, 'h3', 'report-title');
  const monthResults = make(monthly, 'dl', 'report-values', '', 'record-fields');
  monthResults.setAttribute('aria-labelledby', monthHeading.id);
  const breakdown = make(monthly, 'section', 'expense-breakdown');
  const expenseTitle = make(breakdown, 'h4', 'expense-title', 'Despesas por categoria');
  breakdown.setAttribute('aria-labelledby', expenseTitle.id);
  make(breakdown, 'p', '', 'O líquido já está no resultado do mês. Cada estorno reduz a despesa da categoria original no mês em que foi registrado.', 'field-help');
  const expenseRows = make(breakdown, 'ul', 'expense-rows', '', 'record-list');
  const expenseEmpty = make(breakdown, 'p', 'expense-empty', 'Nenhuma despesa, retirada ou estorno de despesa neste mês.');
  const expenseTotals = make(breakdown, 'div', 'expense-totals');
  const c = new Fiscal(api, render, lost, url => browser.location.assign(url));
  const renderSites = mountFiscalSites(ui, sites, browser, c);
  const renderClients = mountFiscalClients(ui, browser, c);
  const content = area(panel);
  const pagination = area(content, 'state-actions');
  const previousPage = button(pagination, 'previous', 'Anterior', () => { void c.previous(); });
  const pageNumber = make(pagination, 'strong', 'page-number');
  const nextPage = button(pagination, 'next', 'Próxima', () => { void c.next(); });
  const coverage = make(content, 'h3', 'coverage');
  const totals = make(content, 'dl', 'summary');

  const renderCash = mountFiscalCash(ui, content, browser, c);
  const create = form(content, 'create');
  make(create, 'h3', '', 'Novo lançamento');
  const grid = area(create, 'field-grid');
  const kind = select(grid, 'kind', 'Operação', ACTIONS);
  const category = select(grid, 'expense-category', 'Categoria da despesa (opcional)',
    {'':EXPENSE_BUCKETS.UNCLASSIFIED,...EXPENSE_CATEGORIES}, false);
  const destination = select(grid, 'destination', 'Estabelecimento de destino', {});
  const sku = input(grid, 'sku', 'Código do produto (SKU)');
  sku.maxLength = 40;
  sku.pattern = '[A-Z0-9][A-Z0-9_.\\-]{0,39}';
  sku.placeholder = 'Ex. FILTRO-01';
  const countTools = make(grid, 'div', 'count-lookup');
  const find = button(countTools, 'count-find', 'Buscar saldo', () => { void locate(sku); });
  const available = make(countTools, 'p', 'available', '', 'field-help');
  available.setAttribute('role', 'status');
  const countCard = area(countTools);
  find.setAttribute('aria-controls', available.id);
  sku.setAttribute('aria-describedby', available.id);
  const initialLabel = make(grid, 'label', '', '', 'check-label');
  const initial = make(initialLabel, 'input', 'initial');
  initial.type = 'checkbox';
  initialLabel.append(' Confirmo que este código é novo e quero registrar a contagem inicial.');
  initial.setAttribute('aria-describedby', available.id);
  const unit = select(grid, 'unit', 'Unidade do produto', UNITS);
  const unitHelp = make(unit.parentElement!, 'p', 'unit-help', 'O saldo está zerado. A unidade só pode mudar se todos os lançamentos deste produto foram estornados.', 'field-help');
  unit.setAttribute('aria-describedby', unitHelp.id);
  const volume = input(grid, 'quantity', 'Quantidade');
  volume.setAttribute('aria-describedby', available.id);
  const amount = input(grid, 'amount', 'Valor total (R$)');
  volume.inputMode = amount.inputMode = 'decimal';
  volume.placeholder = 'Ex. 1,250';
  amount.placeholder = 'Ex. 49,90';
  const occurred = input(grid, 'occurred', 'Data em que aconteceu (opcional)', 'date', false);
  dayField(occurred, () => companyDay(c.state.authority?.timeZone), () => ({ first: '2000-01-01', early: 'Esta data é antiga demais. Confira o ano.' }));
  const occurredHelp = make(occurred.parentElement!, 'p', 'occurred-help', 'Em branco, vale a data de hoje. A data define o mês do relatório. O estoque segue a ordem dos registros: se o fato é anterior à última contagem, informe a data.', 'field-help');
  occurred.setAttribute('aria-describedby', occurredHelp.id);
  const hint = make(create, 'p', 'help', '', 'field-help');
  category.setAttribute('aria-describedby',hint.id);
  button(create, 'post', 'Registrar lançamento');

  const renderCommercial = mountCommercial(ui,content,browser,c);
  const stock = make(content, 'details', 'inventory');
  const stockTitle = make(stock, 'summary');
  const search = form(stock, 'stock-search', 'inline-form');
  const code = input(search, 'stock-sku', 'Buscar em todo o estoque pelo SKU exato', 'search');
  code.maxLength = sku.maxLength;
  code.pattern = sku.pattern;
  code.placeholder = sku.placeholder;
  const searchButton = button(search, 'stock-find', 'Buscar produto');
  const status = make(stock, 'p', 'stock-status', '', 'field-help');
  status.tabIndex = -1;
  status.setAttribute('role', 'status');
  const found = make(stock, 'div', 'stock-found');
  found.hidden = true;
  found.tabIndex = -1;
  code.setAttribute('aria-describedby', status.id);
  searchButton.setAttribute('aria-controls', status.id+' '+found.id);
  const products = make(stock, 'ul', 'items', '', 'record-list');
  const documents = make(content, 'details', 'documents');
  const draftsTitle = make(documents, 'summary');
  make(documents, 'p', '', 'SEM VALOR FISCAL. O rascunho guarda a venda e o modelo para revisão. Nenhum número é reservado ou enviado ao fisco.', 'field-help');
  const prepare = form(documents, 'prepare');
  const fields = area(prepare, 'field-grid');
  const sale = select(fields, 'sale', 'Venda registrada', {});
  const model = select(fields, 'model', 'Modelo para revisão', {});
  function selectModel() {
    const entry = c.state.view?.sales.find(e => e.id === sale.value);
    options(model, { '': 'Selecione o modelo', ...(entry ? allowedModels(entry.kind) : {}) });
    model.disabled = c.locked || !entry;
  }
  sale.onchange = selectModel;
  button(prepare, 'draft', 'Salvar rascunho');
  const noSale = make(documents, 'p', 'no-sale', 'Nenhuma venda disponível para um novo rascunho nesta consulta.');
  const drafts = make(documents, 'ul', 'drafts', '', 'record-list');
  const renderJournal = mountFiscalJournal(ui, documents, c);
  const review = mountFiscalReview(ui, documents, c);
  const card = mountFiscalStock(ui, c, stock, review.discard);
  const product = mountFiscalProduct(ui, c, stock, documents, () => browser.crypto.randomUUID(), review.discard);
  const parties = mountFiscalParties(ui, content, browser, api, lost, c);
  const history = make(content, 'details', 'history');
  const historyTitle = make(history, 'summary');
  const correction = mountFiscalCorrection(ui, c, history, browser);
  const entries = make(history, 'ol', 'entries', '', 'record-list');

  const billing = area(content, 'fiscal-subscription');
  make(billing, 'h3', '', 'Assinatura do Fiscal');
  const state = make(billing, 'p', 'billing');
  const plans = area(billing, 'fiscal-offers');
  const portal = button(billing, 'portal', 'Gerenciar assinatura de teste na Stripe', () => {
    const link = c.state.view?.portal;
    if (c.owner && !c.locked && link) browser.location.assign(link);
  });
  const related = area(panel, 'state-actions');
  const expenses = button(related, 'expenses', 'Consultar despesas', () => open('expenses'));
  const payables = button(related, 'payables', 'Contas a pagar', () => open('payables'));

  const company = () => c.state.authority?.organization.name ?? '';
  const operation = () => browser.crypto.randomUUID();
  retry.onclick = () => { void c.retry(); };
  let previous: Fiscal['state']['view'] = null;
  let offered: StockItem | undefined;
  let measured: StockItem | undefined;
  let shown: Fiscal['state']['lookup'] = null;
  new MutationObserver(() => {
    if (!panel.hasAttribute('data-off')) return;
    search.reset();
    c.clearLookup();
    c.closeStock();
  }).observe(panel,{attributes:true,attributeFilter:['data-off']});
  for (const field of [sku,code]) {
    field.spellcheck = false;
    field.autocapitalize = 'characters';
    field.oninput = () => {
      // Fold only ASCII letters. A different identifier must not be manufactured from Unicode.
      field.value = field.value.replace(/[a-z]/g, char => char.toUpperCase());
      if (field === sku) initial.checked = false;
      if (field.value !== c.state.lookup?.sku) c.clearLookup();
      adjust();
    };
  }
  sku.onkeydown = event => {
    if (kind.value !== 'COUNT' && kind.value !== 'TRANSFER' || event.key !== 'Enter') return;
    event.preventDefault();
    if (!event.isComposing && !event.repeat) void locate(sku);
  };
  search.onsubmit = event => { event.preventDefault(); void locate(code); };

  async function locate(field: HTMLInputElement) {
    const {view,authority} = c.state;
    if (!view || c.locked || !field.reportValidity()) return;
    if (field === sku) initial.checked = false;
    await c.stockFind(field.value);
    if (!authority || c.state.authority !== authority || panel.hasAttribute('data-off')) return;
    if (!c.state.view) { ui.status.tabIndex = -1; ui.status.focus(); return; }
    const result = c.state.lookup;
    if (view !== c.state.view || !result || result.sku !== field.value) return;
    if (field === code) (result.item ? found : status).focus();
    else (result.item ? volume : sku).focus();
  }

  function startCount(item: StockItem) {
    if (!c.writable || c.stockCurrent(item.sku) !== item) return;
    if (kind.value !== 'COUNT' || sku.value !== item.sku) {
      if ((sku.value || volume.value || amount.value || initial.checked) &&
        !browser.confirm(c.place + '\nDescartar os dados do lançamento em edição e iniciar a contagem de ' + item.sku + '?')) return;
      create.reset();
      kind.value = 'COUNT';
      sku.value = item.sku;
    }
    adjust();
    volume.focus();
  }

  function showLookup(result: Fiscal['state']['lookup']) {
    if (shown === result) return;
    shown = result;
    found.replaceChildren();
    const match = result?.sku === code.value ? result : null;
    found.hidden = !match?.item;
    status.textContent = !match ? '' : match.item ? 'Produto localizado' : c.state.sites ? 'Produto não encontrado neste estabelecimento. Confira o SKU.' : 'Produto não encontrado nesta empresa. Confira o SKU.';
    if (!match?.item) return;
    const item = match.item;
    make(found, 'strong', '', item.sku);
    make(found, 'span', '', balance(item));
    card.offer(found, item);
    if (c.state.view?.write) button(found, 'stock-count', 'Contar estoque', () => startCount(item));
  }
  reportForm.onsubmit = event => { event.preventDefault(); void c.report(month.value); };
  month.oninput = () => showReport(null);

  function expenseAmounts(host: HTMLElement, label: string, values: ExpenseAmounts) {
    make(host, 'strong', '', label);
    const metrics = make(host, 'dl');
    for (const [name,value] of Object.entries({Bruto:values.charges, Estornos:values.reversed, Líquido:values.net})) {
      const column = area(metrics);
      make(column, 'dt', '', name);
      make(column, 'dd', '', exactMoney(value));
    }
  }

  function showReport(report: Fiscal['state']['report']) {
    monthHeading.hidden = monthResults.hidden = !report || report.month !== month.value;
    monthHeading.textContent = '';
    monthResults.replaceChildren();
    breakdown.hidden = true;
    expenseRows.replaceChildren();
    expenseTotals.replaceChildren();
    if (!report || monthResults.hidden) return;
    monthHeading.textContent = 'Mês completo · ' + report.month.slice(5) + '/' + report.month.slice(0, 4) + (c.rangeName && ' · ' + c.rangeName);
    const values = {
      'Receita de mercadorias e serviços': exactMoney(report.revenue),
      'Custo das mercadorias vendidas': exactMoney(report.cost),
      'Despesas e retiradas para consumo': exactMoney(report.expense),
      'Variação de inventário': exactMoney(report.adjustment),
      'Resultado gerencial após ajustes': exactMoney(report.result),
      'Lançamentos': count(report.entries),
      'Vendas originais de mercadorias e serviços': count(report.sales),
      'Rascunhos criados no mês ainda em aberto': count(report.drafts),
    };
    for (const [name, value] of Object.entries(values)) {
      make(monthResults, 'dt', '', name);
      make(monthResults, 'dd', '', value);
    }
    if (!report.expenses) return;
    breakdown.hidden = false;
    expenseEmpty.hidden = report.expenses.rows.length > 0;
    for (const row of report.expenses.rows) {
      const li = make(expenseRows, 'li');
      li.dataset.category = row.category;
      expenseAmounts(li, EXPENSE_BUCKETS[row.category], row);
    }
    expenseAmounts(expenseTotals, 'Total do mês', report.expenses.totals);
  }

  function adjust() {
    const direct = directKind(kind.value), before = kind.value.startsWith('OPENING'), counting = kind.value === 'COUNT', moving = kind.value === 'TRANSFER', consumption = kind.value === 'WITHDRAWAL' || moving;
    category.parentElement!.hidden = kind.value !== 'EXPENSE';
    category.disabled = c.locked || kind.value !== 'EXPENSE';
    if (kind.value !== 'EXPENSE') category.value = '';
    for (const field of [sku, unit, volume]) {
      field.parentElement!.hidden = direct;
      field.disabled = c.locked || direct;
    }
    destination.parentElement!.hidden = !moving;
    destination.disabled = c.locked || !moving;
    const current = c.stockCurrent(sku.value);
    const absent = (counting || moving) && !!sku.value && !current;
    const missing = counting && !!sku.value && !current;
    const free = !!current && unitOpen(current, kind.value);
    if (current && (current !== measured || !free)) unit.value = current.unit;
    measured = current;
    const showCard = counting ? current : undefined;
    if (offered !== showCard) {
      offered = showCard;
      countCard.replaceChildren();
      if (offered) card.offer(countCard,offered,true);
    }
    countTools.hidden = direct || !counting && !moving && !current;
    find.hidden = !counting && !moving;
    find.disabled = c.locked || find.hidden;
    initialLabel.hidden = !missing;
    initial.required = missing;
    initial.disabled = c.locked || !missing;
    if (!missing) initial.checked = false;
    available.hidden = direct || !current && !absent;
    available.textContent = current ? 'Saldo consultado · ' + balance(current)
      : !absent ? '' : moving ? c.state.lookup?.sku === sku.value ? 'Este estabelecimento não tem este produto. Confira o SKU.' : 'Produto ausente nesta página. Use “Buscar saldo” antes de transferir.'
      : c.state.lookup?.sku === sku.value ? 'Produto não encontrado nesta empresa. Confira o SKU antes da contagem inicial.'
      : 'Produto ausente nesta página. Antes de confirmar um cadastro novo, localize o produto com “Buscar saldo”.';
    unit.disabled = c.locked || direct || moving || !!current && !free;
    unitHelp.hidden = !free;
    amount.parentElement!.hidden = consumption;
    amount.disabled = c.locked || consumption;
    amount.required = !counting && !consumption;
    volume.labels![0].textContent = counting ? 'Quantidade total contada' : 'Quantidade';
    amount.labels![0].textContent = counting ? 'Valor apenas do excedente (R$)' : 'Valor total (R$)';
    hint.textContent = kind.value === 'SERVICE' ? 'Informe o preço do serviço. O estoque não muda. Depois, você pode preparar um rascunho de NFS-e.'
      : before && direct ? 'Registre um valor que já existia antes do uso do Fiscal. Ele não entra no resultado. Depois, registre a baixa em “Recebimentos e pagamentos”.'
      : before ? 'Informe a quantidade e o custo total do que já estava em estoque. Use apenas antes do primeiro movimento do produto. O resultado e as contas a pagar não mudam.'
      : direct ? 'Inclua somente despesas ainda não registradas nas despesas da frota ou nas contas a pagar. A categoria é gerencial. Para corrigi-la, estorne a despesa e registre-a novamente.'
      : counting ? 'Informe o saldo medido, inclusive zero. Preencha o valor somente se o saldo aumentou. A contagem é comparada com o saldo atual, por isso a data não pode ser anterior ao último lançamento do produto.'
      : moving ? 'O produto sai pelo custo médio deste estabelecimento e entra no destino com o mesmo valor. O resultado e o caixa não mudam. Este registro não emite nota. Confirme com o contador qual documento acompanha a mercadoria.'
      : consumption ? 'O custo da retirada será calculado pelo custo médio do estoque.'
      : kind.value === 'SALE' ? 'Informe o total da venda. O custo dos itens sai do estoque pelo custo médio.'
      : 'Use o custo total de aquisição. A compra aumenta o estoque sem duplicar a despesa.';
  }
  kind.onchange = adjust;
  create.onsubmit = event => {
    event.preventDefault();
    const view = c.state.view;
    if (!view || !c.writable || !known(COMMANDS, kind.value)) return;
    const measure = unit.value;
    const fields = { kind: kind.value, ...(sku.disabled ? {} : { sku: sku.value, unit: unit.value, quantity: volume.value }),
      ...(!category.disabled && category.value ? {expenseCategory:category.value} : {}), ...(destination.disabled ? {} : {destination:destination.value}),
      ...(amount.disabled ? {} : { amount: amount.value }), occurred: occurred.value, ...(initial.checked && !initial.disabled ? {initial: true} : {}) };
    void c.post(fields, operation(), parsed => {
      const receiver = 'destination_id' in parsed && c.destinations.find(i => i.id === parsed.destination_id);
      const facts = [COMMANDS[parsed.kind], receiver && 'para ' + receiver.label, parsed.kind === 'EXPENSE' && EXPENSE_BUCKETS[parsed.expense_category ?? 'UNCLASSIFIED'],
        fields.sku, 'quantity_milli' in parsed && quantity(parsed.quantity_milli, measure),
        'amount_centavos' in parsed && parsed.amount_centavos && money(parsed.amount_centavos), parsed.occurred_on && 'aconteceu em ' + dayText(parsed.occurred_on)].filter(Boolean).join(' · ');
      const basis = parsed.kind !== 'COUNT' && parsed.kind !== 'TRANSFER' ? '' : 'expected_revision' in parsed && parsed.expected_revision === 0
        ? 'Contagem inicial · revisão 0\n' : available.textContent + '\n';
      return browser.confirm(c.place + '\n' + basis + facts + '\nConfirmar este lançamento?');
    });
  };
  prepare.onsubmit = event => {
    event.preventDefault();
    const chosen = c.state.view?.sales.find(e => e.id === sale.value);
    if (chosen && known(MODELS, model.value) && browser.confirm(c.place + '\n' + describe(chosen) +
      '\nSalvar rascunho de ' + MODELS[model.value] + ' SEM VALOR FISCAL?')) void c.draft(chosen.id, model.value, operation());
  };

  function correct(e: FiscalEntry, action: 'REVERSAL' | 'RETURN') {
    const warning = e.transfer ? 'Estornar a transferência nos dois estabelecimentos? Se algum deles já movimentou o produto, registre uma transferência de volta.'
      : action === 'REVERSAL' ? 'Estornar todo o lançamento?' : e.kind === 'SERVICE'
      ? 'Registrar a devolução integral do serviço? Nenhum dinheiro será transferido.' : 'Devolver toda a venda e repor o estoque?';
    if (browser.confirm(c.place + '\n' + dateTime(e.at) + ' · ' + describe(e) + '\n' + warning +
        '\nO histórico será preservado. Um rascunho ligado à venda deixará de valer.')) void c.correct(action, e.id, operation());
  }
  function populate(v: Fiscal['state']['view']) {
    totals.replaceChildren();
    products.replaceChildren();
    entries.replaceChildren();
    drafts.replaceChildren();
    plans.replaceChildren();
    sale.replaceChildren();
    const receivers = c.destinations;
    options(kind, receivers.length ? COMMANDS : ACTIONS);
    options(destination, {'':'Selecione o destino', ...Object.fromEntries(receivers.map(i => [i.id,i.label]))});
    create.reset();
    search.reset();
    model.replaceChildren();
    state.textContent = coverage.textContent = stockTitle.textContent = draftsTitle.textContent = historyTitle.textContent = '';
    if (!v) {
      stock.open = history.open = documents.open = false;
      return;
    }
    coverage.textContent = v.partial ? 'Valores apenas desta página' : 'Resumo dos lançamentos';
    const t = v.totals;
    const indicators = { 'Receita de vendas': t.revenue, 'Venda de mercadorias': t.revenue - t.service,
      'Receita de serviços': t.service, 'Despesas': t.expense, 'Valor em estoque': t.stock,
      'Custo das mercadorias vendidas': t.cost, 'Margem bruta de mercadorias': t.revenue - t.service - t.cost,
      'Variação de inventário': t.adjustment };
    for (const [name, value] of Object.entries(indicators)) {
      const item = area(totals);
      make(item, 'dt', '', name);
      make(item, 'dd', '', money(value));
    }
    stockTitle.textContent = 'Estoque por produto (' + v.items.length + (v.partial ? ' nesta página)' : ')');
    for (const i of v.items) {
      const li = make(products, 'li');
      make(li, 'strong', '', i.sku);
      make(li, 'span', '', balance(i));
      card.offer(li,i);
      product.offer(li,i);
    }
    if (!v.items.length) make(products, 'li', '', v.partial ? 'Nenhum produto nesta página.' : 'Registre uma compra para iniciar o estoque.');
    draftsTitle.textContent = 'Rascunhos de notas (' + v.drafts.length + ') · SEM VALOR FISCAL';
    options(sale, { '': 'Selecione a venda', ...Object.fromEntries(v.sales.map(e =>
      [e.id, dateTime(e.at) + ' · ' + (e.sku || 'Serviço') + ' · ' + money(e.revenue) + ' · ' + e.id.slice(-8)])) });
    selectModel();
    noSale.hidden = !v.write || v.sales.length > 0;
    prepare.hidden = !v.write || !v.sales.length;
    for (const d of v.drafts) {
      const li = make(drafts, 'li');
      make(li, 'strong', '', MODELS[d.model] + ' · SEM VALOR FISCAL');
      make(li, 'p', '', dateTime(d.at) + (d.document ? ' · Documento comercial ' : ' · Venda ') + d.sale);
      review.offer(li, d);
      product.offer(li,d);
      parties.offer(li,d);
      const model = v.write && !d.document && otherModel(d.model);
      if (model) button(li, '', 'Trocar para ' + MODELS[model], () => {
        if (browser.confirm(c.place + '\n' + dateTime(d.at) + ' · Venda ' + d.sale + '\nTrocar o rascunho de ' + MODELS[d.model] + ' para ' + MODELS[model] +
          '?\nO rascunho atual sai da lista e continua no histórico. SEM VALOR FISCAL.')) void c.replaceDraft(d.id, operation());
      });
    }
    historyTitle.textContent = 'Histórico de lançamentos (' + v.entries.length + ')';
    const openIDs = new Set(v.open.map(e => e.id));
    for (const e of v.entries) {
      const li = make(entries, 'li');
      make(li, 'strong', '', describe(e));
      make(li, 'p', '', dateTime(e.at) + ' · ' + e.id + (e.original ? ' · Origem ' + e.original : '') + (e.corrects ? (quantityReturn(e.kind) ? ' · Origem ' : ' · Compra corrigida ') + e.corrects : '') +
        (e.transfer ? ' · Transferência ' + e.transfer : ''), 'field-help');
      if (e.document) make(li, 'p', '', 'Documento comercial ' + e.document + ' · Item ' + e.line, 'field-help');
      if (e.corrected) make(li, 'p', '', 'Lançamento já corrigido.', 'field-help');
      if (e.returned && e.kind === 'CORRECTION') make(li, 'p', '', 'A compra já teve devolução ao fornecedor.', 'field-help');
      if (e.acquired && !e.corrected) make(li, 'p', '', (e.returned ? 'Saldo após devolução ' : adjusted(e) ? 'Compra corrigida para ' : 'Correções desfeitas. Compra em ') +
        quantity(e.acquired.quantity, e.unit) + ' · ' + money(e.acquired.value), 'field-help');
      if (e.draftModel) {
        const status = e.document ? 'Rascunho original' : e.corrected || e.returned ? 'Rascunho histórico' : 'Rascunho já preparado';
        make(li, 'p', '', status + ' · ' + MODELS[e.draftModel] + ' · SEM VALOR FISCAL', 'field-help');
      }
      const reversible = v.write && !e.document && openIDs.has(e.id), fixable = v.write && correctable(e);
      const canReturn = v.write && returnable(e);
      if (!reversible && !fixable && !canReturn) continue;
      const actions = area(li, 'state-actions');
      if (fixable) correction.offer(actions, e);
      if (canReturn) correction.offerReturn(actions, e);
      if (reversible) {
        if (e.kind === 'SALE' || e.kind === 'SERVICE') {
          button(actions, '', e.kind === 'SERVICE' ? 'Registrar devolução de serviço' : 'Devolver venda', () => correct(e, 'RETURN'));
        }
        button(actions, '', 'Estornar lançamento', () => correct(e, 'REVERSAL'));
      }
    }
    if (!v.entries.length) make(entries, 'li', '', v.partial ? 'Nenhum lançamento nesta página.' : 'Nenhum lançamento registrado.');
    if (v.resume) {
      make(state, 'span', '', 'Pagamento de teste pendente', 'portal-chip').dataset.tone = 'wait';
      state.append('Somente consulta');
    } else {
      state.textContent = [STATES[v.state], known(PLANS, v.plan) && PLANS[v.plan], !v.write && 'Somente consulta'].filter(Boolean).join(' · ');
    }
    portal.hidden = !v.portal;
    plans.hidden = !v.checkout && !v.resume;
    if (v.checkout || v.resume) {
      const offers = { STARTER: '299,90', BUSINESS: '599,90', SCALE: '1.599,90' };
      for (const [plan, price] of Object.entries(offers)) {
        if (!known(PLANS, plan) || v.resume && plan !== v.plan) continue;
        const box = area(plans);
        const description = area(box);
        // The server enforces both. No document of the beta has fiscal value.
        const calls = count(LIMITS[plan]) + ' chamadas assinadas da API por mês';
        const documents = 'Até ' + count(DOCUMENTS[plan]) + ' documentos de teste por mês, sem valor fiscal';
        const offer = calls + ' · R$ ' + price + '/mês\n' + documents;
        make(description, 'strong', '', PLANS[plan]);
        make(description, 'span', '', calls);
        make(description, 'span', '', documents);
        const monthlyPrice = make(box, 'p', '', 'R$ ' + price);
        make(monthlyPrice, 'span', '', '/mês');
        if (v.resume) {
          const resume = button(box, 'checkout-resume', 'Retomar pagamento de teste', () => {
            if (c.state.view !== v) return;
            void c.resumeCheckout(selected => selected === plan && browser.confirm(company() + '\n' + PLANS[plan] +
              ' · ' + offer + '\nRetomar o mesmo pagamento na Stripe, sem cobrança real?'));
          });
          resume.className = 'button-primary';
          make(box, 'small', '', 'Se já concluiu o teste, use “Atualizar dados” para conferir a assinatura.');
          continue;
        }
        button(box, 'checkout-' + plan, 'Simular ' + PLANS[plan] + ' na Stripe', () => {
          if (c.state.view !== v || c.locked || !c.owner) return;
          const confirmed = browser.confirm(company() + '\n' + PLANS[plan] + ' · ' + offer + '\nAbrir o teste da Stripe sem cobrança real?');
          if (confirmed && c.state.view === v) void c.checkout(plan, operation());
        });
      }
    }
  }
  function render(s: Fiscal['state']) {
    if (!s.authority) {
      monthly.open = false;
      reportForm.reset();
    }
    showReport(s.report);
    content.hidden = !s.view;
    pagination.hidden = !s.view?.partial;
    previousPage.hidden = s.cursors.length === 0;
    nextPage.hidden = !s.view?.more;
    pageNumber.textContent = s.view ? 'Página ' + (s.cursors.length + 1) : '';
    panel.setAttribute('aria-busy', String(s.busy));
    create.hidden = !s.view?.write;
    refresh.textContent = s.view ? 'Atualizar dados' : 'Consultar dados';
    expenses.hidden = !c.has('exp.expense.review') && !c.whole('exp.expense.read');
    payables.hidden = !c.whole('fin.payment.record');
    expenses.dataset.denied = String(expenses.hidden);
    payables.dataset.denied = String(payables.hidden);
    portal.dataset.denied = String(!c.owner);
    create.dataset.denied = prepare.dataset.denied = String(!!s.view && !s.view.write);
    related.hidden = expenses.hidden && payables.hidden;
    if (previous !== s.view || !s.authority) {
      populate(s.view);
      previous = s.view;
    }
    renderSites(s);
    renderCommercial(s);
    renderClients(s);
    renderJournal(s);
    const cancelMovements = renderCash(s);
    showLookup(s.lookup);
    update(s, c.retryable);
    cancelMovements.disabled = !c.movementLoading;
    review.render(s);
    card.render(s);
    correction.render(s);
    product.render(s);
    parties.render(s);
    model.disabled = c.locked || !sale.value;
    adjust();
  }
  return c;
}
