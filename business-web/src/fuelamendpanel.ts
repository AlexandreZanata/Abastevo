import { dateTime, money, quantity } from './format.js';
import { approvalsHelp, type reviewElements } from './reviewqueue.js';
import { AMENDMENT, AMENDMENT_WARNING, FILL, type Fuel, type FuelReviews } from './fuelreviews.js';

// The form starts from the values in effect, written without a float.
const decimal = (units: string, places: number): string => {
  const text = units.padStart(places + 1, '0'), fraction = text.slice(-places);
  return text.slice(0, -places) + (/^0+$/.test(fraction) ? '' : ',' + fraction);
};
// The corrections of an approved fueling (B-BR-EMP-760..765). Built here
// because the page itself is at its size limit.
export function mountFuelAmendments(doc: Document, browser: Window, controller: () => FuelReviews, { el, node }: ReturnType<typeof reviewElements>): (fuel: Fuel | null) => void {
  const box = (tag: 'div' | 'section', ...children: HTMLElement[]) => { const item = doc.createElement(tag); item.append(...children); return item; };
  const help = (id: string, text = '') => { const item = node('p', text); item.id = 'fuels-' + id; item.className = 'field-help'; return item; };
  const button = (text: string, primary: boolean) => { const item = node('button', text); item.type = 'button'; item.className = primary ? 'button-primary' : 'button-quiet'; return item; };
  const field = <T extends HTMLInputElement | HTMLSelectElement>(id: string, text: string, control: T, describedBy = 'fuels-status') => {
    const label = node('label', text);
    control.id = label.htmlFor = 'fuels-' + id; control.setAttribute('aria-describedby', describedBy);
    return { control, cell: box('div', label, control) };
  };
  const text = (id: string, label: string, describedBy?: string) => field(id, label, doc.createElement('input'), describedBy);
  const choice = (id: string, label: string, options: [string, string][]) => {
    const built = field(id, label, doc.createElement('select'));
    built.control.append(...options.map(([value, name]) => { const item = node('option', name); item.value = value; return item; }));
    built.control.required = true;
    return built;
  };
  const form = (id: string, legend: string, submit: string, ...children: HTMLElement[]) => {
    const item = doc.createElement('form'), set = doc.createElement('fieldset'), send = button(submit, true);
    item.id = 'fuels-' + id; item.autocomplete = 'off'; send.type = 'submit';
    set.append(node('legend', legend), ...children, send); item.append(set);
    return item;
  };
  const grid = (...cells: HTMLElement[]) => { const item = box('div', ...cells); item.className = 'field-grid'; return item; };

  const title = node('h4', 'Correções do abastecimento'), facts = doc.createElement('dl'), alike = doc.createElement('ul'), approvals = help('amend-approvals'),
    withdraw = button('Retirar proposta', false), past = doc.createElement('ul'), pastTitle = node('h5', 'Correções já decididas');
  title.id = 'fuels-amend-title'; facts.id = 'fuels-amend-fields'; facts.className = 'record-fields';
  alike.id = 'fuels-amend-similar'; past.id = 'fuels-amend-past'; alike.className = past.className = 'record-list'; withdraw.id = 'fuels-amend-withdraw';
  alike.setAttribute('aria-label', 'Abastecimentos parecidos com a correção'); pastTitle.id = 'fuels-amend-past-title'; past.setAttribute('aria-labelledby', pastTitle.id);
  const action = choice('amend-action', 'Decisão sobre a correção', [['', 'Escolha uma ação'], ['APPROVE', 'Aprovar a correção'], ['REFUSE', 'Recusar a correção']]);
  const why = text('amend-reason', 'Motivo da decisão', 'fuels-amend-reason-help fuels-status'), notes = box('div');
  why.cell.append(help('amend-reason-help', 'Até 280 caracteres. Obrigatório para recusar.')); notes.id = 'fuels-amend-notes';
  const decision = form('amend-decision', 'Decidir sobre a correção', 'Registrar decisão', approvals, grid(action.cell, why.cell, notes));
  const volume = text('amend-quantity', 'Quantidade correta'), paid = text('amend-paid', 'Valor pago correto, em reais', 'fuels-amend-paid-help fuels-status'),
    fill = choice('amend-fill', 'Como ficou o tanque', Object.entries(FILL)), reason = text('amend-why', 'Motivo da correção');
  paid.cell.append(help('amend-paid-help'));
  for (const { control } of [volume, paid]) { control.inputMode = 'decimal'; control.maxLength = 15; }
  for (const { control } of [why, reason]) control.maxLength = 560;
  for (const { control } of [volume, paid, reason]) control.required = true;
  const propose = form('amend-propose', 'Propor correção deste abastecimento aprovado', 'Propor correção',
    help('amend-help', 'Os valores aprovados continuam valendo até outra pessoa aprovar a correção. Se o veículo, o combustível, a data ou quem pagou estiver errado, anule o registro.'),
    grid(volume.cell, paid.cell, fill.cell, reason.cell));
  const section = box('section', title, facts, alike, withdraw, decision, propose, pastTitle, past);
  section.id = 'fuels-amend'; section.setAttribute('aria-labelledby', title.id); section.hidden = true;
  el('void').before(section);

  function actionFields(): void {
    const approve = action.control.value === 'APPROVE';
    notes.hidden = !approve;
    for (const note of notes.querySelectorAll('input')) note.required = approve;
    why.control.required = action.control.value === 'REFUSE';
  }
  // The approvals given before the last one, with what each person wrote.
  const steps = (change: Fuel['amendments'][number]) => (change.approvals?.given ?? []).map((step, i) => [(i + 1) + 'ª aprovação em ' + dateTime(step.at), step.reason,
    ...step.notes.map(([code, note]) => AMENDMENT_WARNING[code as keyof typeof AMENDMENT_WARNING] + ' — ' + note)].filter(Boolean).join(' · '));
  let shown = '';
  function draw(fuel: Fuel | null): void {
    const open = fuel?.amendments.find(a => a.state === 'PENDING'), key = fuel ? [fuel.id, fuel.revision, open?.id, open?.approvals?.given.length, fuel.amendments.length, fuel.amendable].join(':') : '';
    section.hidden = !fuel || !fuel.amendable && !fuel.amendments.length;
    if (!fuel) { shown = ''; for (const list of [facts, alike, past, notes]) list.replaceChildren(); return; }
    decision.hidden = !open || open.mine; withdraw.hidden = !open?.mine; propose.hidden = !fuel.amendable;
    paid.control.readOnly = fuel.amountLocked;
    for (const control of alike.querySelectorAll('button')) control.disabled = controller().locked;
    action.control.options[1].disabled = open?.approvals?.open === false;
    if (key === shown) return;
    shown = key;
    for (const item of [decision, propose]) item.reset();
    const from = (before: string, after: string) => before === after ? 'Continua ' + before : 'De ' + before + ' para ' + after;
    const rows: [string, string][] = open ? [['Situação', open.mine ? 'Proposta por você em ' + dateTime(open.at) + '. Outra pessoa decide.' : 'Proposta em ' + dateTime(open.at) + '. ' + AMENDMENT.PENDING + '.'],
      ['Quantidade', from(quantity(fuel.quantity, fuel.unit), quantity(open.quantity, fuel.unit))], ['Valor pago', from(money(fuel.paid), money(open.paid))], ['Tanque', from(FILL[fuel.fill], FILL[open.fill])],
      ['Motivo', open.reason], ['Alertas', open.warnings.map(code => AMENDMENT_WARNING[code]).join('. ') || 'Nenhum'],
      ...(open.approvals ? [['Aprovações', [open.approvals.given.length + ' de ' + open.approvals.required, ...steps(open)].join('. ')]] as [string, string][] : [])] : [];
    facts.replaceChildren(...rows.flatMap(([name, value]) => [node('dt', name), node('dd', value)]));
    alike.replaceChildren(...(open?.similar ?? []).map(other => {
      const item = doc.createElement('li'), show = button('Abrir este abastecimento', false);
      show.addEventListener('click', () => { void controller().open(other.id); });
      item.append(node('p', [dateTime(other.at), quantity(other.quantity, other.unit), money(other.paid)].join(' · ')), show);
      return item;
    }));
    approvals.textContent = open ? approvalsHelp(open.approvals) : ''; approvals.hidden = !approvals.textContent;
    pastTitle.hidden = !fuel.amendments.some(a => a !== open);
    notes.replaceChildren(...(open?.warnings ?? []).map(code => text('amend-note-' + code, 'Justificativa — ' + AMENDMENT_WARNING[code]).cell));
    for (const note of notes.querySelectorAll('input')) note.maxLength = 560;
    past.replaceChildren(...fuel.amendments.filter(a => a !== open).map(a => {
      const item = node('li', [dateTime(a.at), quantity(a.quantity, fuel.unit), money(a.paid), 'Tanque: ' + FILL[a.fill], a.reason].join(' · '));
      item.append(...steps(a).map(line => node('p', line)), node('p', AMENDMENT[a.state] + ' em ' + dateTime(a.decidedAt) + (a.decision ? ' — ' + a.decision : '')));
      return item;
    }));
    volume.control.value = decimal(fuel.quantity, 3); paid.control.value = decimal(fuel.paid, 2); fill.control.value = fuel.fill;
    el('amend-paid-help').textContent = fuel.amountLocked ? 'Este valor já foi conferido com a fatura do cartão e não pode mudar.' : 'Informe só números e vírgula, sem ponto de milhar.';
    actionFields();
  }
  action.control.addEventListener('change', actionFields);
  propose.addEventListener('submit', event => {
    event.preventDefault();
    if (!controller().locked) void controller().proposeAmendment(volume.control.value, paid.control.value, fill.control.value, reason.control.value);
  });
  withdraw.addEventListener('click', () => {
    if (!controller().locked && browser.confirm('Retirar a sua proposta? Os valores aprovados continuam valendo.')) void controller().withdrawAmendment();
  });
  decision.addEventListener('submit', event => {
    event.preventDefault();
    const { authority, detail: fuel } = controller().state, open = fuel?.amendments.find(a => a.state === 'PENDING'), chosen = action.control.value;
    if (controller().locked || !authority || !fuel || !open || chosen !== 'APPROVE' && chosen !== 'REFUSE') return;
    if (!browser.confirm((chosen === 'APPROVE' ? 'Aprovar a correção de ' + money(fuel.paid) + ' para ' + money(open.paid) : 'Recusar a correção do abastecimento de ' + money(fuel.paid)) + ' na empresa ' + authority.organization.name + '? A decisão ficará no histórico.')) return;
    void controller().decideAmendment(chosen, why.control.value, Object.fromEntries(open.warnings.map(code => [code, doc.querySelector<HTMLInputElement>('#fuels-amend-note-' + code)!.value])));
  });
  return draw;
}
