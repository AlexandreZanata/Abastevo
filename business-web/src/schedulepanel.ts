import { type CompanyTransport } from './api.js';
import { FORMATS } from './exports.js';
import { dateTime, moment } from './format.js';
import { controls } from './privatepanel.js';
import { ACTIONS, CADENCES, MAX_RECIPIENTS, PAUSES, STATES, Schedules, type Schedule } from './schedules.js';
import { known } from './reviewqueue.js';

const reportName = (kind: string): string => known(FORMATS, kind) ? FORMATS[kind][0] : 'Relatório antigo';
const cadenceName = (cadence: string): string => known(CADENCES, cadence) ? CADENCES[cadence] : 'Frequência não reconhecida';
/** The schedules live inside Exports, so the host is that section. */
export function mountSchedules(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, select, options, panel, title, heading, retry, update } =
    controls(doc, 'schedules', doc.getElementById('exports-panel')!, 'h3');
  panel.className = 'employee-detail';
  title.textContent = 'Envio agendado de relatórios';
  button(area(heading, 'state-actions'), 'load', 'Consultar agendamentos', () => { void c.load(); });
  make(panel, 'p', 'help', 'O resumo cobre a última semana ou o último mês completos; o diário de viagens e o extrato levam os registros mais recentes. O horário é o da empresa. Cada destinatário baixa o próprio arquivo aqui em até 24 horas.', 'field-help');
  const list = make(panel, 'ul', 'list', '', 'record-list');
  list.setAttribute('aria-label', 'Agendamentos');
  const create = form(panel, 'create'), grid = area(create, 'field-grid');
  const kind = select(grid, 'kind', 'Relatório agendado', {}), cadence = select(grid, 'cadence', 'Frequência', CADENCES);
  const people = make(create, 'fieldset', 'people');
  make(people, 'legend', '', 'Destinatários (até ' + MAX_RECIPIENTS + ')');
  const boxes = area(people);
  button(create, 'save', 'Agendar relatório');

  let drawn = '';
  const chosen = () => [...boxes.querySelectorAll<HTMLInputElement>('input:checked')].map(box => box.value);
  const name = (id: string): string => {
    if (id === c.state.authority?.organization.membershipId) return 'Você';
    const found = c.state.candidates.find(person => person.id === id);
    return found ? found.name || 'Pessoa sem nome cadastrado (final ' + id.slice(-4) + ')' : 'Pessoa sem acesso atual';
  };
  // Only who may receive the chosen report is offered.
  function offer() {
    const eligible = c.state.candidates.filter(person => person.kinds.includes(kind.value));
    const key = kind.value + ' ' + eligible.map(person => person.id).join();
    if (key === drawn) return;
    drawn = key;
    const kept = new Set(chosen());
    boxes.replaceChildren();
    for (const person of eligible) {
      const label = make(boxes, 'label', '', '', 'check-label'), box = make(label, 'input');
      box.type = 'checkbox'; box.value = person.id; box.checked = kept.has(person.id);
      label.append(' ' + name(person.id));
    }
    if (!eligible.length) make(boxes, 'p', '', kind.value ? 'Ninguém tem acesso a esse relatório.' : 'Escolha o relatório para ver quem pode receber.', 'field-help');
  }
  function row(schedule: Schedule) {
    const item = make(list, 'li'), text = area(item), report = reportName(schedule.kind);
    make(text, 'strong', '', report);
    make(text, 'p', '', cadenceName(schedule.cadence) + ' · ' + STATES[schedule.state]);
    make(text, 'p', '', 'Responsável: ' + name(schedule.owner) + '. Destinatários: ' + (schedule.recipients.map(name).join(', ') || 'nenhum') + '.');
    if (schedule.state === 'PAUSED' && known(PAUSES, schedule.reason)) make(text, 'p', '', PAUSES[schedule.reason]);
    if (schedule.state === 'ACTIVE') make(text, 'p', '', schedule.next ? 'Próximo envio: ' + dateTime(schedule.next) : 'Aguarda a confirmação de quem é responsável.');
    if (schedule.last) make(text, 'p', '', 'Última execução: ' + moment(schedule.last));
    for (const action of c.actions(schedule)) {
      const label = action === 'RESUME' && schedule.state === 'ACTIVE' ? 'Confirmar' : ACTIONS[action];
      const act = button(item, action.toLowerCase() + '-' + schedule.id, label, () => {
        if (!c.locked && browser.confirm(label + ' o envio de ' + report + '?')) void c.change(schedule.id, action, browser.crypto.randomUUID());
      });
      act.setAttribute('aria-label', `${label} o envio de ${report}, ${cadenceName(schedule.cadence)}`);
    }
  }
  const c = new Schedules(api, state => {
    const { schedules, enabled } = state, kinds = c.kinds(), picked = kind.value;
    if (!state.authority) { create.reset(); drawn = ''; boxes.replaceChildren(); }
    options(kind, { '': 'Escolha o relatório', ...Object.fromEntries(kinds) });
    kind.value = kinds.some(([key]) => key === picked) ? picked : '';
    create.hidden = !schedules || !enabled || !c.active || !kinds.length;
    list.replaceChildren();
    for (const schedule of schedules ?? []) row(schedule);
    offer();
    update(state, c.retryable);
  }, lost);
  kind.onchange = offer;
  retry.onclick = () => { void c.retry(); };
  create.onsubmit = event => {
    event.preventDefault();
    if (c.locked || !create.reportValidity()) return;
    const choice = { kind: kind.value, cadence: cadence.value, recipients: chosen() };
    if (!choice.recipients.length || browser.confirm('Agendar ' + reportName(choice.kind) + ' para ' + choice.recipients.length + ' destinatário(s)?')) {
      void c.create(choice, browser.crypto.randomUUID());
    }
  };
  return c;
}
