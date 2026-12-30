import { type CompanyTransport, type ContentTransport } from './api.js';
import { dateTime, money, product, quantity } from './format.js';
import { type Decision, type OpenCost, reviewElements } from './reviewqueue.js';
import { mountFuelAmendments } from './fuelamendpanel.js';
import { mountOverrun } from './overrunpanel.js';
import { AMENDMENT_WARNING, FILL, FUEL_STEP, type Fuel, FuelReviews, PAYER, PAYMENT, WARNING } from './fuelreviews.js';

const dayLabel = (day: string): string => day ? day.split('-').reverse().join('/') : 'Data contábil pendente';
export const STATES = { SUBMITTED: 'Aguardando análise', IN_REVIEW: 'Em análise', APPROVED: 'Aprovado', RETURNED: 'Devolvido para correção', REJECTED: 'Rejeitado', CANCELLED: 'Cancelado', VOIDED: 'Anulado' };
export function mountFuelReviews(doc: Document, browser: Window, api: CompanyTransport & ContentTransport, sessionLost: (message: string) => void, openCost?: OpenCost) {
  const elements = reviewElements(doc, 'fuels'), { el, node, input, select, render, bind, fields, attachments, approvals } = elements;
  const controller = new FuelReviews(api, draw, sessionLost);
  const decision = select('action');
  function actionFields(): void {
    const approve = decision.value === 'APPROVE', reject = decision.value === 'REJECT';
    el('tank-field').hidden = !reject;
    select('tank').required = reject;
    input('reason').required = reject || decision.value === 'RETURN';
    el('notes').hidden = !approve;
    for (const text of el('notes').querySelectorAll('input')) text.required = approve;
  }
  function drawSimilar(fuel: Fuel): void {
    el('similar').replaceChildren(...fuel.duplicates.map((pair, index) => {
      const item = node('li', [dateTime(pair.at), quantity(pair.quantity, pair.unit), money(pair.paid), STATES[pair.review]].join(' · '));
      const open = node('button', 'Abrir este abastecimento');
      open.type = 'button'; open.className = 'button-quiet';
      open.addEventListener('click', () => { void controller.open(pair.id); });
      if (pair.decided) { item.append(node('p', 'Os dois são válidos — ' + pair.reason), open); return item; }
      const form = doc.createElement('form'), label = node('label', 'Por que os dois são válidos?'), reason = doc.createElement('input'), keep = node('button', 'Manter os dois');
      reason.id = label.htmlFor = 'fuels-similar-reason-' + index;
      reason.maxLength = 560; reason.required = true; reason.setAttribute('aria-describedby', 'fuels-status');
      form.autocomplete = 'off'; keep.className = 'button-primary'; keep.type = 'submit';
      form.append(label, reason, keep);
      form.addEventListener('submit', event => {
        event.preventDefault();
        if (!controller.locked && browser.confirm('Manter este abastecimento e o de ' + dateTime(pair.at) + ' como válidos? A decisão ficará no histórico.')) {
          void controller.keepBoth(pair.id, reason.value);
        }
      });
      item.append(open, form);
      return item;
    }));
  }
  // Built here because the page itself is at its size limit.
  const place = doc.createElement('section'), placeTitle = node('h4', 'Local do abastecimento'), choose = node('button', 'Escolher fornecedor'),
    link = doc.createElement('form'), linkLabel = node('label', 'Fornecedor da empresa'), linkTo = doc.createElement('select'), save = node('button', 'Salvar ligação');
  place.id = 'fuels-place'; placeTitle.id = 'fuels-place-title'; place.setAttribute('aria-labelledby', placeTitle.id);
  choose.id = 'fuels-place-choose'; choose.type = 'button'; choose.className = 'button-quiet';
  link.id = 'fuels-place-form'; link.autocomplete = 'off'; save.type = 'submit'; save.className = 'button-primary';
  linkTo.id = linkLabel.htmlFor = 'fuels-place-supplier'; linkTo.setAttribute('aria-describedby', 'fuels-status');
  const grid = node('div', ''), cell = node('div', '');
  grid.className = 'field-grid'; cell.append(linkLabel, linkTo); grid.append(cell); link.append(grid, save);
  const help = node('p', 'O texto informado pelo motorista não muda. A ligação diz qual fornecedor cadastrado é este local.');
  help.className = 'field-help';
  place.append(placeTitle, help, choose, link);
  el('similar-section').before(place);
  let offered: unknown = null;
  function drawPlace(fuel: Fuel): void {
    const { suppliers } = controller;
    place.hidden = !controller.linkable;
    choose.hidden = suppliers !== null; link.hidden = !suppliers?.length;
    if (offered === suppliers && !link.hidden && linkTo.dataset.fueling === fuel.id + ':' + fuel.place?.revision) return;
    offered = suppliers; linkTo.dataset.fueling = fuel.id + ':' + fuel.place?.revision;
    const option = (value: string, text: string) => { const item = node('option', text); item.value = value; return item; };
    linkTo.required = !fuel.place?.supplier;
    linkTo.replaceChildren(option('', fuel.place?.supplier ? 'Nenhum: remover a ligação' : 'Escolha um fornecedor'), ...(suppliers ?? []).map(v => option(v.id, v.name)));
    linkTo.value = suppliers?.some(v => v.id === fuel.place?.supplier) ? fuel.place!.supplier : '';
  }
  const drawAmendments = mountFuelAmendments(doc, browser, () => controller, elements);
  const drawOverrun = mountOverrun(doc, browser, 'fuels', () => controller, elements, 'decision', 'amend-decision');
  function draw(): void {
    const { detail: fuel, history, vehicle, listedAt } = controller.state;
    const changed = render(controller, item => 'Abastecimento · ' + dayLabel(item.day) + ' · ' +
      product(item.product) + ' · ' + quantity(item.quantity, item.unit) + ' · ' + money(item.paid) + ' · ' + STATES[item.review] + (item.waiting ? ' · Correção aguardando decisão' : ''),
    history ? 'Nenhum abastecimento nesta página.' : 'Nenhum abastecimento pendente nesta página. Consulte também os já analisados.');
    if (listedAt) el('stamp').prepend(history ? 'Todos os abastecimentos. ' : 'Somente pendências. ');
    attachments(controller, browser, openCost);
    if (!fuel) { drawAmendments(null); drawOverrun(); el('notes').replaceChildren(); el('similar').replaceChildren(); linkTo.replaceChildren(); offered = null; return; }
    el('heading').textContent = product(fuel.product) + ' · ' + money(fuel.paid) + ' · versão ' + fuel.version;
    fields([['Viagem', fuel.linked ? 'Vínculo confirmado' : 'Sem vínculo confirmado'], ['Data contábil', dayLabel(fuel.day)], ['Veículo', vehicle || 'Referência ' + fuel.asset.slice(-8)],
      ['Quantidade', quantity(fuel.quantity, fuel.unit)], ['Valor pago', money(fuel.paid)],
      ...(fuel.payment ? [['Quem pagou', PAYER[fuel.payment.payer] + ' · ' + PAYMENT[fuel.payment.method]] as [string, string]] : []), ['Tanque', FILL[fuel.fill]],
      ...(fuel.tank ? [['Tanque informado', String(fuel.tank.number)]] as [string, string][] : []),
      ...(fuel.tank?.reason ? [['Justificativa para revisão', fuel.tank.reason]] as [string, string][] : []),
      ...(fuel.place ? [['Local informado', fuel.place.typed || 'Não informado'], ['Fornecedor ligado', fuel.place.name || 'Nenhum']] as [string, string][] : []),
      ...(fuel.checkReading ? [['Hodômetro', 'Confira a leitura no histórico de medições do veículo.'] as [string, string]] : []), ['Sincronização', 'Recebido pelo servidor'],
      ['Análise', STATES[fuel.review]], ['Alertas', fuel.warnings.map(code => WARNING[code]).join('. ') || 'Nenhum informado'],
      ['Duplicidade', fuel.duplicate ? 'Há abastecimento parecido. ' + (fuel.review === 'APPROVED' ? 'Decida se os dois são válidos.' : 'A aprovação depende da sua decisão.') : 'Sem suspeita pendente']]);
    for (const entry of fuel.history) {
      const li = node('li', [dateTime(entry.at), FUEL_STEP[entry.kind], 'Versão ' + entry.version, entry.reason, entry.tank === null ? '' :
        entry.tank ? 'Combustível entrou no tanque' : 'Combustível não entrou no tanque'].filter(Boolean).join(' · '));
      if (entry.kind === 'SUBMIT' || entry.kind === 'RESUBMIT' || entry.kind === 'AMEND') {
        li.append(node('p', [quantity(entry.quantity, fuel.unit), money(entry.paid), 'Tanque: ' + FILL[entry.fill],
          entry.document ? 'Comprovante ' + entry.document : ''].filter(Boolean).join(' · ')));
      }
      for (const [code, note] of Object.entries(entry.notes)) li.append(node('p', AMENDMENT_WARNING[code as keyof typeof AMENDMENT_WARNING] + ' — ' + note));
      el('history').append(li);
    }
    drawPlace(fuel);
    drawAmendments(fuel);
    approvals(fuel.approvals, fuel.history, WARNING);
    el('similar-section').hidden = fuel.duplicates.length === 0;
    if (changed) drawSimilar(fuel);
    for (const control of el('similar').querySelectorAll('button')) control.disabled = controller.locked;
    el('begin').hidden = !fuel.day || fuel.review !== 'SUBMITTED';
    el('decision').hidden = !fuel.day || fuel.review !== 'IN_REVIEW';
    el('void').hidden = !fuel.day || !fuel.voidable;
    if (fuel.duplicate) el<HTMLOptionElement>('approve').disabled = true;
    if (changed) {
      el('notes').replaceChildren();
      for (const code of fuel.warnings) {
        const label = node('label', 'Justificativa — ' + WARNING[code]);
        const text = doc.createElement('input');
        text.id = 'fuels-note-' + code; text.maxLength = 560; text.setAttribute('aria-describedby', 'fuels-status');
        label.htmlFor = text.id; el('notes').append(label, text);
      }
      actionFields();
      el('heading').focus();
    }
    drawOverrun();
  }
  bind(controller);
  el('all').addEventListener('click', () => { void controller.list(false, true); });
  el('begin').addEventListener('click', () => { void controller.decide('OPEN', ''); });
  decision.addEventListener('change', actionFields);
  choose.addEventListener('click', () => { void controller.chooseSupplier().then(() => { if (!link.hidden) linkTo.focus(); }); });
  link.addEventListener('submit', event => { event.preventDefault(); void controller.linkPlace(linkTo.value); });
  el('decision').addEventListener('submit', e => {
    e.preventDefault();
    const { authority, detail } = controller.state;
    if (controller.locked || !authority || !detail || !decision.value) return;
    const action = decision.selectedOptions[0].textContent;
    if (!browser.confirm(action + ' o abastecimento de ' + money(detail.paid) + ' na empresa ' + authority.organization.name +
      ' (versão ' + detail.version + ')? A decisão ficará no histórico.')) return;
    const notes = Object.fromEntries(detail.warnings.map(code => [code, input('note-' + code).value]));
    const tank = select('tank').value;
    void controller.decide(decision.value as Decision, input('reason').value, notes, tank ? tank === 'yes' : undefined);
  });
  el('void').addEventListener('submit', e => {
    e.preventDefault();
    const { authority, detail } = controller.state, tank = select('void-tank').value;
    if (controller.locked || !authority || !detail) return;
    if (browser.confirm('Anular o abastecimento aprovado de ' + money(detail.paid) + ' na empresa ' + authority.organization.name +
      '? Ele sai dos custos e não volta a ser aprovado.')) void controller.voidApproved(input('void-reason').value, tank ? tank === 'yes' : undefined);
  });
  return controller;
}
