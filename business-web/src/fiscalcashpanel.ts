import { CASH_AUTHORITY, type Fiscal, KINDS } from './fiscal.js';
import { mountFiscalBatch } from './fiscalbatchpanel.js';
import { canReverse, type CashEvent, type CashHistory, type CashInput, type CashPage, DIRECTIONS, EVENTS, METHODS,
  type Position, POSITIONS, statementCandidates, statementLimit } from './fiscalcash.js';
import { mountFiscalAgenda, mountFiscalTerms } from './fiscalschedulepanel.js';
import { count, dateTime, exactMoney, money } from './format.js';
import type { controls } from './privatepanel.js';

function source(i: Position) {
  return [KINDS[i.kind], i.sku, dateTime(i.at), i.id.slice(-8)].filter(Boolean).join(' · ');
}

function balance(i: Position) {
  if (!i.balance) return POSITIONS[i.state];
  const title = i.state === 'OVERPAID' ? (i.direction === 'IN' ? 'Devolução a receber' : 'Devolução a pagar')
    : i.direction === 'IN' ? 'A receber' : 'A pagar';
  return title + ' · ' + money(i.balance);
}

function transaction(e: CashEvent) {
  return [EVENTS[e.kind], DIRECTIONS[e.direction], money(e.amount), METHODS[e.method], dateTime(e.at), e.id.slice(-8)].join(' · ');
}

// Use the parent panel's existing authority, abort signal, busy state and
// retry lifecycle for both the Fiscal ledger and its cash transactions.
export function mountFiscalCash(ui: ReturnType<typeof controls>, host: HTMLElement, browser: Window, c: Fiscal) {
  const {make, area, form, button, input, select} = ui;
  const box = make(host, 'details', 'cash');
  make(box, 'summary', '', 'Recebimentos e pagamentos').dataset.find =
    'caixa contas a receber contas a pagar recebíveis conciliação extrato em lote planilha CSV baixa parcelas parcelamento vencimentos agenda atraso sem vencimento';
  make(box, 'p', '', 'Registre pagamentos já realizados e confira o extrato manualmente. Nenhum dinheiro será movimentado. Evite repetir despesas da frota ou contas já cadastradas.', 'field-help');
  make(box, 'p', 'cash-access', CASH_AUTHORITY, 'field-help');
  const filter = form(box, 'cash-filter', 'inline-form');
  make(box,'p','cash-help','Consulte o caixa ou a agenda para conferir um extrato em lote. A agenda mostra saldos por vencimento. Abra uma conta para definir parcelas ou registrar uma baixa.','field-help');
  const view = select(filter,'cash-view','Consulta',{ORIGIN:'Caixa por mês de origem',MONTH:'Agenda por vencimento',OVERDUE:'Em atraso',UNDATED:'Sem vencimento'});
  const month = input(filter, 'cash-month', 'Mês dos lançamentos', 'month');
  month.min = '2000-01';
  month.max = '2099-12';
  month.placeholder = 'AAAA-MM';
  const load = button(filter, 'cash-load', 'Consultar caixa');
  function filterType() {
    const dated = view.value === 'MONTH' || view.value === 'ORIGIN';
    month.parentElement!.hidden = !dated;
    month.required = dated;
    month.labels![0].textContent = view.value === 'MONTH' ? 'Mês de vencimento' : 'Mês dos lançamentos';
    load.textContent = view.value === 'ORIGIN' ? 'Consultar caixa' : 'Consultar agenda';
  }
  view.onchange = () => { month.value = ''; filterType(); c.clearCash(); };
  month.oninput = () => c.clearCash();
  filter.onsubmit = event => {
    event.preventDefault();
    if (view.value === 'ORIGIN') void c.cashRead(month.value);
    else void c.cashAgenda(view.value === 'MONTH' ? month.value : view.value);
  };

  const renderBatch = mountFiscalBatch(ui,box,browser,c);
  const result = area(box);
  const balances = area(result);
  const heading = make(balances, 'h3', 'cash-period');
  make(balances, 'p', 'cash-zone', 'Datas e horários seguem o fuso deste dispositivo. Os totais usam o mês da empresa. Na virada do mês, a data exibida pode cair no mês anterior ou seguinte.', 'field-help');
  const totals = area(balances, 'field-grid');
  const status = make(box, 'p', 'cash-status', '', 'field-help');
  const listing = area(result);
  const listTitle = make(listing, 'h4', 'cash-page');
  listTitle.tabIndex = -1;
  const items = make(listing, 'ul', 'cash-items', '', 'record-list');
  const next = button(listing, 'cash-next', 'Próxima página', () => { void c.cashRead(month.value, true); });

  const agenda = mountFiscalAgenda(ui,result,c);
  const detail = make(result, 'div', 'cash-detail');
  const title = make(detail, 'h4', 'cash-title');
  title.tabIndex = -1;
  button(detail, 'cash-back', 'Voltar à lista', () => { c.cashClose(); (c.state.agenda ? agenda.heading : listTitle).focus(); });
  const facts = make(detail, 'dl', 'cash-facts', '', 'record-fields');
  const notice = make(detail, 'p', 'cash-notice', '', 'field-help');

  function fields(list: HTMLElement, rows: Record<string, string>) {
    list.replaceChildren();
    for (const [label, value] of Object.entries(rows)) {
      make(list, 'dt', '', label);
      make(list, 'dd', '', value);
    }
  }

  function drawMonth(page: CashPage) {
    heading.textContent = 'Caixa de ' + page.month.slice(5) + '/' + page.month.slice(0, 4) + ' · mês da empresa';
    const position = area(totals), movements = area(totals);
    make(position, 'h4', '', 'Saldos dos lançamentos do mês');
    fields(make(position, 'dl', 'cash-summary', '', 'record-fields'), {
      'A receber':exactMoney(page.receivable), 'A pagar':exactMoney(page.payable), 'A conferir':count(page.unmatched),
    });
    make(movements, 'h4', '', 'Movimentos registrados no mês');
    fields(make(movements, 'dl', 'cash-flows', '', 'record-fields'), {
      'Entradas':exactMoney(page.inflow), 'Saídas':exactMoney(page.outflow), 'Fluxo líquido':exactMoney(page.net),
    });
    make(position, 'p', '', 'Posição atual de todas as páginas, com devoluções pendentes.', 'field-help');
    make(movements, 'p', '', 'Inclui baixas de outros meses e estornos em sentido contrário.', 'field-help');
    listTitle.textContent = 'Contas do Fiscal · página ' + count(page.cursors.length + 1);
    next.hidden = !page.next;
    for (const i of page.items) {
      const row = make(items, 'li');
      const info = area(row);
      make(info, 'strong', '', source(i));
      make(info, 'p', '', ['Original ' + money(i.face), POSITIONS[i.state], i.unmatched && count(i.unmatched) + ' a conferir'].filter(Boolean).join(' · '));
      const amount = area(row);
      make(amount, 'strong', '', balance(i));
      const open = button(amount, '', 'Ver conta', () => { if (open.isConnected) void c.cashOpen(i.id); });
      open.setAttribute('aria-label', 'Ver conta de ' + source(i));
    }
    if (!page.items.length) make(items, 'li', '', 'Nenhuma venda, compra ou despesa avulsa com origem neste mês.');
  }

  function reference(parent: HTMLElement, id: string) {
    const field = input(parent, id, 'Referência fictícia');
    field.autocomplete = 'off';
    field.spellcheck = false;
    field.setAttribute('autocorrect', 'off');
    field.minLength = 6;
    field.maxLength = 64;
    field.pattern = '[A-Z0-9][A-Z0-9_\\-]{5,63}';
    field.setAttribute('aria-describedby', 'fiscal-cash-privacy');
    field.title = 'Use de 6 a 64 letras maiúsculas, números, traços ou sublinhados. Comece com uma letra ou um número.';
    return field;
  }

  const scheduleHost = area(detail);
  const movements = area(detail);
  const renderTerms = mountFiscalTerms(ui,scheduleHost,browser,c,source,editing => { movements.hidden = editing; });
  const privacy = make(movements, 'p', 'cash-privacy', 'Use apenas códigos fictícios com 6 a 64 caracteres. Comece com uma letra maiúscula ou um número. Use A a Z, números, traço ou sublinhado. Não informe nomes, chaves Pix nem dados bancários. Cada baixa ou devolução exige um código único, mesmo após estorno.', 'field-help');
  const payment = form(movements, 'cash-payment');
  const paymentTitle = make(payment, 'h4');
  const grid = area(payment, 'field-grid');
  const amount = input(grid, 'cash-amount', 'Valor observado (R$)');
  amount.inputMode = 'decimal';
  const method = select(grid, 'cash-method', 'Meio de pagamento', {'':'Selecione o meio', ...METHODS});
  const ref = reference(grid, 'cash-reference');
  const submit = button(payment, 'cash-post', 'Confirmar baixa');

  const historyTitle = make(movements, 'h4', 'cash-history-title');
  historyTitle.tabIndex = -1;
  const events = make(movements, 'ol', 'cash-events', '', 'record-list');
  const navigation = area(movements, 'state-actions');
  const first = button(navigation, 'cash-latest', 'Ver mais recentes', () => {
    if (c.state.history) void c.cashOpen(c.state.history.item.id);
  });
  const older = button(navigation, 'cash-older', 'Movimentos anteriores', () => {
    if (c.state.history) void c.cashOpen(c.state.history.item.id, true);
  });

  const check = form(movements, 'cash-check');
  const checkTitle = make(check, 'h4');
  checkTitle.tabIndex = -1;
  make(check, 'p', '', 'Confira a linha do extrato em uma fonte independente. Digite os dados ou selecione uma linha do CSV fictício. Confira a referência antes de confirmar. A conferência é manual e não confirma a liquidação pelo banco.', 'field-help');
  const sheet = make(check, 'details');
  make(sheet, 'summary', '', 'Conferir com uma planilha CSV');
  make(sheet, 'p', '', 'Use dados fictícios em UTF-8, até 500 linhas e 64 KB. Use ENTRADA ou SAIDA e informe o valor em centavos. O arquivo fica neste dispositivo. Somente os dados que você confirmar serão enviados.', 'field-help');
  make(sheet, 'code', '', 'referencia;sentido;valor_centavos');
  make(sheet, 'p', '', 'Exemplo de linha para R$ 25,00');
  make(sheet, 'code', '', 'TEST-123;ENTRADA;2500');
  const statement = input(sheet, 'cash-statement', 'Extrato fictício (CSV)', 'file', false);
  statement.accept = '.csv,text/csv';
  const fileStatus = make(sheet, 'p', 'cash-file-status', '', 'field-help');
  fileStatus.setAttribute('role','status');
  const choices = area(sheet);
  const line = select(choices, 'cash-line', 'Linha com mesmo valor e sentido', {}, false);
  const checkGrid = area(check, 'field-grid');
  const checkAmount = input(checkGrid, 'cash-check-amount', 'Valor no extrato (R$)');
  checkAmount.inputMode = 'decimal';
  const direction = select(checkGrid, 'cash-direction', 'Sentido no extrato', {'':'Escolha o sentido', ...DIRECTIONS});
  const checkRef = reference(checkGrid, 'cash-check-reference');
  const actions = area(check, 'state-actions');
  button(actions, 'cash-match', 'Confirmar conferência');
  button(actions, 'cash-cancel', 'Cancelar', () => { stopCheck(); historyTitle.focus(); });
  let selected: CashEvent | null = null;

  let readVersion = 0;
  let candidates: ReturnType<typeof statementCandidates> = [];
  function clearStatement() {
    readVersion++;
    candidates = [];
    statement.value = fileStatus.textContent = '';
    line.replaceChildren();
    choices.hidden = true;
  }
  function setEvidence(reference = '') {
    checkRef.value = reference;
    direction.value = selected && reference ? selected.direction : '';
    checkAmount.value = selected && reference ? String(Math.floor(selected.amount / 100)) + ',' +
      String(selected.amount % 100).padStart(2,'0') : '';
  }
  statement.onchange = async () => {
    const file = statement.files?.[0], event = selected;
    clearStatement();
    setEvidence();
    if (!event || !file || !c.writable || !c.cashAccess) return;
    const version = readVersion;
    try {
      if (file.size > statementLimit) throw new Error();
      const bytes = await file.arrayBuffer();
      if (version !== readVersion || selected !== event || !c.writable || !c.cashAccess) return;
      candidates = statementCandidates(new Uint8Array(bytes), event);
      make(line, 'option', '', 'Selecione a linha').value = '';
      for (const row of candidates) {
        make(line, 'option', '', 'Linha ' + row.line + ' · final ' + row.reference.slice(-4)).value = String(row.line);
      }
      choices.hidden = candidates.length === 0;
      fileStatus.textContent = !candidates.length ? 'Nenhuma linha com o mesmo valor e sentido.'
        : candidates.length === 1 ? '1 linha compatível. Confira a referência.'
        : count(candidates.length) + ' linhas compatíveis. Confira a referência.';
    } catch {
      if (version === readVersion) fileStatus.textContent = 'Arquivo inválido. Confira o modelo, os limites e as referências repetidas.';
    }
  };
  line.onchange = () => setEvidence(candidates.find(row => String(row.line) === line.value)?.reference);
  checkGrid.oninput = clearStatement;

  function stopCheck() {
    clearStatement();
    sheet.open = false;
    selected = null;
    check.reset();
    check.hidden = true;
    checkTitle.textContent = '';
  }

  function record(input: CashInput, event?: CashEvent) {
    const item = c.state.history?.item;
    if (!item || !c.writable || !c.cashAccess) return;
    void c.cashRecord(input, browser.crypto.randomUUID(), command => {
      const action = input.kind === 'REVERSE' ? 'Estornar o registro inteiro e invalidar a conferência vinculada?'
        : input.kind === 'MATCH' ? 'Confirmar que conferiu esta linha no extrato?'
        : 'Confirmar que o movimento já ocorreu fora do Abastevo?';
      const summary = 'method' in command ?
        [EVENTS[input.kind], DIRECTIONS[item.direction], money(command.amount_centavos), METHODS[command.method]].join(' · ')
        : event && transaction(event);
      if (!summary) return false;
      const accepted = browser.confirm([c.state.authority?.organization.name, source(item),
        balance(item) + ' · revisão ' + item.revision, summary, action, 'Nenhum dinheiro será movimentado.'].join('\n'));
      if (accepted) {
        ref.value = '';
        stopCheck();
      }
      return accepted;
    });
  }

  payment.onsubmit = e => {
    e.preventDefault();
    const item = c.state.history?.item;
    if (!item?.balance || payment.hidden) return;
    record({kind:item.state === 'OVERPAID' ? 'REFUND' : 'SETTLE', amount:amount.value, method:method.value, reference:ref.value});
  };
  check.onsubmit = e => {
    e.preventDefault();
    if (selected && !check.hidden) record({kind:'MATCH', original:selected.id, direction:direction.value,
      reference:checkRef.value, amount:checkAmount.value}, selected);
  };

  function drawHistory(history: CashHistory, write: boolean) {
    const i = history.item;
    title.textContent = source(i);
    fields(facts, {
      'Situação':balance(i), 'Valor original':money(i.face), 'Devido':money(i.due), 'Baixas líquidas':money(i.paid),
      'Movimentos a conferir':count(i.unmatched), 'Revisão':String(i.revision), 'Lançamento':i.id,
    });
    const refund = i.state === 'OVERPAID';
    notice.textContent = !write ? 'Somente consulta. Consulte a situação da assinatura do Fiscal.'
      : refund ? 'A venda ou despesa foi corrigida. Anote apenas uma devolução já realizada até o valor excedente.'
      : 'Aceita baixa parcial ou integral. O lançamento entra no período atual da empresa.';
    notice.hidden = write && !i.balance;
    payment.hidden = !write || !i.balance;
    privacy.hidden = !write;
    paymentTitle.textContent = refund ? 'Registrar devolução' : i.direction === 'IN' ? 'Registrar recebimento' : 'Registrar pagamento';
    submit.textContent = refund ? 'Confirmar devolução' : 'Confirmar baixa';
    historyTitle.textContent = 'Histórico da conta · página ' + count(history.cursors.length + 1);
    older.hidden = !history.next;
    first.hidden = !history.cursors.length;
    for (const event of history.events) {
      const row = make(events, 'li');
      make(row, 'strong', '', transaction(event));
      make(row, 'p', '', event.original ? 'Origem ' + event.original + (event.kind === 'MATCH' ? ' · Sem efeito no caixa' : '')
        : event.reversed ? 'Estornado' : event.matched ? 'Conferido manualmente' : 'A conferir');
      if (!write || event.original || event.reversed) continue;
      if (!event.matched) button(row, '', 'Conferir no extrato', () => {
        if (!row.isConnected || !c.writable) return;
        stopCheck();
        selected = event;
        checkTitle.textContent = 'Conferir · ' + transaction(event);
        check.hidden = false;
        checkTitle.focus();
      });
      if (canReverse(i,event)) button(row, '', 'Estornar registro', () => {
        if (row.isConnected) record({kind:'REVERSE', original:event.id}, event);
      });
    }
    if (!history.events.length) make(events, 'li', '', 'Nenhuma movimentação registrada para esta conta.');
  }

  let previous: CashPage | null = null, last: CashHistory | null = null;
  return function renderCash(state: Fiscal['state']) {
    box.hidden = !c.cashAccess;
    box.dataset.denied = String(!c.whole('fin.payment.record') || state.cashBlocked);
    if (!state.authority || state.cashBlocked) {
      box.open = false;
      filter.reset();
      filterType();
    }
    const {cash, history} = state;
    result.hidden = !cash && !state.agenda;
    balances.hidden = !cash;
    listing.hidden = !cash || !!history;
    detail.hidden = !history;
    status.textContent = (cash || state.agenda) && !state.busy ? state.message : '';
    renderBatch(state);
    agenda.render(state);
    renderTerms(state);
    if (cash !== previous) {
      totals.replaceChildren();
      items.replaceChildren();
      heading.textContent = listTitle.textContent = '';
      if (cash) drawMonth(cash);
      previous = cash;
    }
    if (history !== last || !state.authority) {
      payment.reset();
      stopCheck();
      events.replaceChildren();
      facts.replaceChildren();
      title.textContent = notice.textContent = historyTitle.textContent = paymentTitle.textContent = '';
      if (history) {
        drawHistory(history, !!state.view?.write);
        if (box.open) (history.cursors.length ? historyTitle : title).focus();
      }
      last = history;
    }
  };
}
