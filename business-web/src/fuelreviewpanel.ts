import { type CompanyTransport, type ContentTransport } from './api.js';
import { dateTime, money, product, quantity } from './format.js';
import { type Decision, reviewElements } from './reviewqueue.js';
import { FILL, FUEL_STEP, FuelReviews, PAYER, PAYMENT, WARNING } from './fuelreviews.js';

const dayLabel = (day: string): string => day ? day.split('-').reverse().join('/') : 'Data contábil pendente';
const STATES = { SUBMITTED: 'Aguardando análise', IN_REVIEW: 'Em análise', APPROVED: 'Aprovado', RETURNED: 'Devolvido para correção', REJECTED: 'Rejeitado', CANCELLED: 'Cancelado' };
export function mountFuelReviews(doc: Document, browser: Window, api: CompanyTransport & ContentTransport, sessionLost: (message: string) => void) {
  const { el, node, input, select, render, bind, fields, attachments } = reviewElements(doc, 'fuels');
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
  function draw(): void {
    const { detail: fuel, history, vehicle, listedAt } = controller.state;
    const changed = render(controller, item => 'Abastecimento · ' + dayLabel(item.day) + ' · ' +
      product(item.product) + ' · ' + quantity(item.quantity, item.unit) + ' · ' + money(item.paid) + ' · ' + STATES[item.review],
    history ? 'Nenhum abastecimento nesta página.' : 'Nenhum abastecimento pendente nesta página. Consulte também os já analisados.');
    if (listedAt) el('stamp').prepend(history ? 'Todos os abastecimentos. ' : 'Somente pendências. ');
    attachments(controller, browser);
    if (!fuel) { el('notes').replaceChildren(); return; }
    el('heading').textContent = product(fuel.product) + ' · ' + money(fuel.paid) + ' · versão ' + fuel.version;
    fields([['Viagem', fuel.linked ? 'Vínculo confirmado' : 'Sem vínculo confirmado'], ['Data contábil', dayLabel(fuel.day)], ['Veículo', vehicle || 'Referência ' + fuel.asset.slice(-8)],
      ['Quantidade', quantity(fuel.quantity, fuel.unit)], ['Valor pago', money(fuel.paid)],
      ...(fuel.payment ? [['Quem pagou', PAYER[fuel.payment.payer] + ' · ' + PAYMENT[fuel.payment.method]] as [string, string]] : []), ['Tanque', FILL[fuel.fill]],
      ...(fuel.checkReading ? [['Hodômetro', 'Confira a leitura no histórico de medições do veículo.'] as [string, string]] : []), ['Sincronização', 'Recebido pelo servidor'],
      ['Análise', STATES[fuel.review]], ['Alertas', fuel.warnings.map(code => WARNING[code]).join('. ') || 'Nenhum informado'],
      ['Duplicidade', fuel.duplicate ? 'Possível duplicidade. A aprovação está bloqueada até a verificação.' : 'Sem suspeita pendente']]);
    for (const entry of fuel.history) {
      const li = node('li', [dateTime(entry.at), FUEL_STEP[entry.kind], 'Versão ' + entry.version, entry.reason, entry.tank === null ? '' :
        entry.tank ? 'Combustível entrou no tanque' : 'Combustível não entrou no tanque'].filter(Boolean).join(' · '));
      if (entry.kind === 'SUBMIT' || entry.kind === 'RESUBMIT') {
        li.append(node('p', [quantity(entry.quantity, fuel.unit), money(entry.paid), 'Tanque: ' + FILL[entry.fill],
          entry.document ? 'Comprovante ' + entry.document : ''].filter(Boolean).join(' · ')));
      }
      for (const code of fuel.warnings) if (entry.notes[code]) li.append(node('p', WARNING[code] + ' — ' + entry.notes[code]));
      el('history').append(li);
    }
    el('begin').hidden = !fuel.day || fuel.review !== 'SUBMITTED';
    el('decision').hidden = !fuel.day || fuel.review !== 'IN_REVIEW';
    el<HTMLOptionElement>('approve').disabled = fuel.duplicate;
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
  }
  bind(controller);
  el('all').addEventListener('click', () => { void controller.list(false, true); });
  el('begin').addEventListener('click', () => { void controller.decide('OPEN', ''); });
  decision.addEventListener('change', actionFields);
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
  return controller;
}
