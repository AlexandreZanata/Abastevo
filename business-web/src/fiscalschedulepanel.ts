import { type Fiscal, KINDS } from './fiscal.js';
import { type Position } from './fiscalcash.js';
import { DUE_STATES, MAX_LINES, type Agenda, type Terms, type Proposal, amountText, monthlySchedule, plannable } from './fiscalschedule.js';
import { count, exactMoney, money } from './format.js';
import type { controls } from './privatepanel.js';
import { day } from './reviewqueue.js';
import { scaledStock } from './stock.js';

type UI = ReturnType<typeof controls>;
const calendar = (iso: string) => iso.split('-').reverse().join('/');
const dateLabel = (date: string) => date ? calendar(date) : 'Sem data';

export function mountFiscalAgenda(ui: UI, host: HTMLElement, c: Fiscal) {
  const {make,area,button} = ui;
  const section = make(host,'div','agenda');
  const heading = make(section,'h3','agenda-title');
  heading.tabIndex = -1;
  const today = make(section,'p','agenda-today','','field-help');
  const figures = make(section,'div','agenda-summary','','field-grid');
  const income = area(figures), expense = area(figures);
  make(income,'span','','A receber');
  const receivable = make(income,'strong','agenda-receivable');
  make(expense,'span','','A pagar');
  const payable = make(expense,'strong','agenda-payable');
  make(section,'p','','Saldos em aberto em todas as páginas. Incluem contas lançadas em outros meses. Atualize a consulta para ver novos pagamentos.','field-help');
  const page = make(section,'h4','agenda-page');
  const items = make(section,'ul','agenda-items','','record-list');
  const actions = area(section,'state-actions');
  const first = button(actions,'agenda-first','Voltar à primeira página',() => {
    if (c.state.agenda) void c.cashAgenda(c.state.agenda.period);
  });
  const next = button(actions,'agenda-next','Próxima página',() => {
    if (c.state.agenda) void c.cashAgenda(c.state.agenda.period,true);
  });

  function draw(agenda: Agenda) {
    const label = agenda.period === 'OVERDUE' ? 'Em atraso' : agenda.period === 'UNDATED' ? 'Sem vencimento' :
      'Vencimentos de ' + calendar(agenda.period);
    heading.textContent = 'Agenda · ' + label;
    today.textContent = 'Hoje na empresa · ' + calendar(agenda.today) + ' · Datas de vencimento no calendário da empresa.';
    receivable.textContent = exactMoney(agenda.receivable);
    payable.textContent = exactMoney(agenda.payable);
    page.textContent = 'Obrigações em aberto · página ' + count(agenda.cursors.length+1);
    first.hidden = !agenda.cursors.length;
    next.hidden = !agenda.next;
    if (!agenda.items.length) make(items,'li','','Nenhum saldo em aberto nesta consulta.');
    for (const line of agenda.items) {
      const row = make(items,'li');
      const due = area(row);
      const state = make(due,'strong','',DUE_STATES[line.state]);
      if (line.state === 'OVERDUE') state.className = 'fiscal-past-due';
      make(due,'p','',dateLabel(line.date));
      const source = area(row);
      make(source,'strong','',[KINDS[line.kind],line.sku].filter(Boolean).join(' · '));
      make(source,'p','',[(line.number ? 'Parcela ' + line.number : 'Conta'),line.id.slice(-8)].join(' · '));
      const value = (line.direction === 'IN' ? 'A receber' : 'A pagar') + ' · ' + money(line.balance);
      make(row,'strong','',value);
      const open = button(row,'','Ver conta',() => {
        if (row.isConnected && c.state.agenda === agenda) void c.cashOpen(line.id);
      });
      open.setAttribute('aria-label',['Ver conta',KINDS[line.kind],dateLabel(line.date),value,line.id.slice(-8)].join(' · '));
    }
  }

  let last: Agenda | null = null;
  function render(state: Fiscal['state']) {
    section.hidden = !state.agenda || !!state.history;
    if (last === state.agenda && state.authority) return;
    items.replaceChildren();
    heading.textContent = today.textContent = page.textContent = receivable.textContent = payable.textContent = '';
    if (state.agenda) {
      draw(state.agenda);
      if (!state.history) heading.focus();
    }
    last = state.agenda;
  }
  return {render,heading};
}

export function mountFiscalTerms(ui: UI, parent: HTMLElement, browser: Window, c: Fiscal,
  source: (item: Position) => string, onEdit: (editing: boolean) => void) {
  const {make, area, form, input, button} = ui;
  const section = make(parent,'div','terms');
  const heading = make(section,'h4','terms-title');
  heading.tabIndex = -1;
  const date = make(section,'p','terms-today','','field-help');
  const notice = make(section,'p','terms-note');
  const list = make(section,'ol','terms-lines','','record-list');
  const buttons = area(section,'state-actions');
  const edit = button(buttons,'terms-edit','Definir vencimentos',() => {
    const terms = c.state.terms;
    if (!terms || !plannable(terms.item) || !c.cashAccess || !c.writable) return;
    editing(true);
    first.value = terms.lines[0]?.date ?? '';
    size.value = String(terms.lines.length || 1);
    build(terms.lines.map(i => ({date:i.date,amount:amountText(i.amount)})));
    editorTitle.focus();
  });
  const remove = button(buttons,'terms-remove','Remover vencimentos',() => {
    if (!buttons.hidden && !remove.hidden) save(null);
  });
  const editor = make(section,'div','schedule-editor');
  const editorTitle = make(editor,'h4','schedule-title','Planejar vencimentos');
  editorTitle.tabIndex = -1;
  make(editor,'p','','Distribua o valor original, incluindo o que já foi pago. O saldo será recalculado a partir das parcelas mais antigas.','field-help');
  const generator = form(editor,'schedule-generator','inline-form');
  const first = input(generator,'schedule-first','Primeiro vencimento','date');
  first.min = '2000-01-01';
  first.max = '2099-12-31';
  const size = input(generator,'schedule-count','Parcelas (1 a 60)','number');
  size.min = '1';
  size.max = String(MAX_LINES);
  size.step = '1';
  button(generator,'schedule-generate','Gerar parcelas');
  make(editor,'p','','Cada mês usa o dia do primeiro vencimento ou o último dia disponível. Por exemplo, 31/01, 28/02 e 31/03. Os centavos restantes vão para as primeiras parcelas. Gerar novamente substitui esta proposta.','field-help');
  const feedback = make(editor,'p','schedule-feedback','','field-help');
  feedback.setAttribute('role','status');
  const review = form(editor,'schedule-review');
  const lines = make(review,'div','schedule-lines');
  const difference = make(review,'p','schedule-difference');
  difference.setAttribute('role','status');
  const explanation = make(review,'p','schedule-explanation','','field-help');
  make(review,'p','','Confira todas as datas e valores. Salvar cria uma nova revisão. Os registros anteriores são preservados e nenhum valor é movimentado.','field-help');
  const saveButton = button(review,'schedule-save','Salvar vencimentos');
  button(editor,'schedule-cancel','Cancelar edição',() => { editing(false); edit.focus(); });
  let generatedDate = '', generatedSize = '';
  const fields: {date: HTMLInputElement; amount: HTMLInputElement}[] = [];

  function editing(enabled: boolean) {
    generator.reset();
    review.reset();
    lines.replaceChildren();
    fields.length = 0;
    generatedDate = generatedSize = '';
    feedback.textContent = difference.textContent = explanation.textContent = '';
    editor.hidden = !enabled;
    list.hidden = enabled;
    buttons.hidden = enabled || !c.state.view?.write || !c.state.terms || !plannable(c.state.terms.item);
    onEdit(enabled);
  }

  function save(proposal: Proposal[] | null) {
    const terms = c.state.terms;
    if (!terms || !c.cashAccess || !c.writable) return;
    void c.cashSchedule(proposal,browser.crypto.randomUUID(),command => {
      const {item} = terms, lines = command.installments;
      const label = proposal === null ? 'Remover os vencimentos? O saldo em aberto ficará sem vencimento.' :
        terms.lines.length ? 'Substituir o plano de vencimentos?' : 'Confirmar os vencimentos?';
      const dates = lines.length ? [lines.length === 1 ? '1 parcela' : count(lines.length) + ' parcelas',
        calendar(lines[0].due_date),lines.length > 1 && calendar(lines[lines.length-1].due_date)].filter(Boolean).join(' · ') : '';
      return browser.confirm([c.state.authority?.organization.name,source(item),label,dates,
        'Total ' + money(item.due) + ' · Já pago ' + money(item.paid) + ' · Saldo ' + money(item.balance),
        'Revisão da conta ' + item.revision + ' · Revisão do plano ' + terms.revision,
        'Nenhum dinheiro será movimentado.'].filter(Boolean).join('\n'));
    });
  }

  function preview() {
    const terms = c.state.terms;
    if (!terms || !fields.length) return false;
    let total = 0, previous = '', datesOK = true, different = fields.length !== terms.lines.length;
    for (const [index,row] of fields.entries()) {
      const value = row.date.value;
      if (!day(value) || value < first.min || value > first.max || value <= previous) datesOK = false;
      previous = value;
      let amount = 0;
      try { amount = scaledStock(row.amount.value,2); } catch { /* Display a local error without echoing the field. */ }
      if (amount <= 0) {
        difference.textContent = 'Informe valores positivos com até duas casas decimais.';
        explanation.textContent = '';
        return false;
      }
      total += amount;
      if (terms.lines[index]?.amount !== amount || terms.lines[index]?.date !== value) different = true;
    }
    const missing = terms.item.due - total;
    difference.textContent = 'Soma ' + money(total) + ' · ' + (missing === 0 ? 'Total conferido' :
      (missing > 0 ? 'Faltam ' : 'Excede em ') + money(Math.abs(missing)));
    explanation.textContent = !datesOK ? 'Informe datas válidas de 2000 a 2099 em ordem crescente, sem repetir dias.' :
      !different ? 'O plano continua igual ao registrado. Edite uma data ou um valor antes de salvar.' :
      'Valor devido ' + money(terms.item.due) + ' · Já pago ' + money(terms.item.paid) + ' · Saldo ' + money(terms.item.balance);
    return !missing && datesOK && different;
  }

  function build(proposal: Proposal[]) {
    lines.replaceChildren();
    fields.length = 0;
    review.hidden = !proposal.length;
    generatedDate = first.value;
    generatedSize = size.value;
    for (const [index,line] of proposal.entries()) {
      const row = area(lines,'field-grid');
      const number = String(index+1);
      const date = input(row,'schedule-date-'+number,'Vencimento da parcela '+number,'date');
      date.min = first.min;
      date.max = first.max;
      date.value = line.date;
      const amount = input(row,'schedule-amount-'+number,'Valor da parcela '+number+' (R$)');
      amount.inputMode = 'decimal';
      amount.value = line.amount;
      fields.push({date,amount});
    }
    preview();
  }
  function ready() {
    if (!fields.length) return false;
    const changed = generatedDate !== first.value || generatedSize !== size.value;
    feedback.textContent = changed ? 'Gere novamente para aplicar os novos dados ou restaure os anteriores para manter esta proposta.' :
      'Revise cada vencimento e ajuste os valores, se necessário.';
    return !changed;
  }
  generator.oninput = ready;
  generator.onsubmit = event => {
    event.preventDefault();
    const terms = c.state.terms;
    if (editor.hidden || !terms || !c.writable || !c.cashAccess) return;
    try {
      const proposals = monthlySchedule(terms.item.due,first.value,size.value);
      build(proposals);
      ready();
      fields[0].date.focus();
    } catch {
      feedback.textContent = 'Confira a data e a quantidade. Cada parcela precisa ter ao menos um centavo e vencer até 31/12/2099.';
    }
  };
  review.oninput = preview;
  review.onsubmit = event => {
    event.preventDefault();
    if (editor.hidden || review.hidden) return;
    if (!ready()) { first.focus(); return; }
    if (preview()) save(fields.map(row=>({date:row.date.value,amount:row.amount.value})));
  };

  function draw(terms: Terms) {
    const {item} = terms;
    heading.textContent = 'Vencimentos · revisão ' + terms.revision;
    date.textContent = 'Hoje na empresa · ' + calendar(terms.today);
    notice.textContent = item.state === 'OVERPAID' ? 'As parcelas foram canceladas. A devolução em aberto aparece na agenda sem vencimento.' :
      !terms.lines.length ? item.balance ? terms.revision && item.due !== item.face ?
        'A compra foi corrigida e o plano anterior deixou de valer. Defina os vencimentos do valor atual.' : 'Conta sem vencimento definido.' : 'Conta encerrada sem vencimentos.' :
      !item.due ? 'O lançamento foi corrigido. As parcelas foram canceladas.' :
      'As baixas cobrem primeiro a parcela mais antiga em aberto. Estornos podem reabrir parcelas.';
    edit.textContent = terms.lines.length ? 'Editar vencimentos' : 'Definir vencimentos';
    remove.hidden = !terms.lines.length;
    saveButton.textContent = terms.lines.length ? 'Substituir plano' : 'Salvar vencimentos';
    for (const line of terms.lines) {
      const row = make(list,'li');
      const info = area(row);
      const label = make(info,'strong','',DUE_STATES[line.state]);
      if (line.state === 'OVERDUE') label.className = 'fiscal-past-due';
      make(info,'p','',line.number + 'ª parcela · ' + calendar(line.date));
      make(row,'span','','Valor ' + money(line.amount));
      make(row,'span','','Pago ' + money(line.paid));
      make(row,'strong','','Saldo ' + money(line.balance));
    }
  }

  let previous: Terms | null = null;
  return function renderTerms(state: Fiscal['state']) {
    section.hidden = !state.terms;
    if (previous === state.terms && state.authority) return;
    editing(false);
    list.replaceChildren();
    heading.textContent = date.textContent = notice.textContent = '';
    if (state.terms) draw(state.terms);
    previous = state.terms;
  };
}
