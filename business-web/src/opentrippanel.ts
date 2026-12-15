import { type CompanyTransport } from './api.js';
import { dateTime, duration } from './format.js';
import { OpenTrips, OPERATIONAL, type Trip } from './opentrips.js';
import { controls } from './privatepanel.js';

export function mountOpenTrips(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'running');
  title.textContent = 'Viagens em andamento';
  button(heading, 'load', 'Consultar viagens', () => { void c.list(); });
  make(panel, 'p', '', 'Encerre pela gestão uma viagem que ficou aberta ou transfira a responsabilidade numa troca de turno.', 'field-help');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais viagens', () => { void c.list(true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  detail.setAttribute('aria-labelledby', 'running-heading');
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const fields = make(detail, 'dl', 'fields', '', 'record-fields');
  const actions = area(detail);

  const transfer = form(actions, 'transfer');
  const handing = make(transfer, 'fieldset'); make(handing, 'legend', '', 'Transferir responsável');
  make(handing, 'p', '', 'A viagem continua a mesma. O novo responsável encerra e envia; o histórico mantém os dois nomes.', 'field-help');
  const find = button(handing, 'find', 'Consultar quem pode receber', () => { void c.receivers(); });
  const choice = area(handing, 'field-grid');
  const person = select(choice, 'person', 'Quem recebe a viagem', {});
  const why = input(choice, 'why', 'Motivo da transferência'); why.maxLength = 560;
  const more = button(handing, 'more', 'Mais pessoas', () => { void c.receivers(true); });
  const send = button(handing, 'send', 'Transferir viagem');

  const finish = form(actions, 'finish');
  const closing = make(finish, 'fieldset'); make(closing, 'legend', '', 'Encerrar pela gestão');
  make(closing, 'p', '', 'O encerramento fica sem leitura final e sem distância medida. Não pode ser desfeito.', 'field-help');
  const grid = area(closing, 'field-grid');
  const reason = input(grid, 'reason', 'Motivo do encerramento'); reason.maxLength = 560;
  const missing = input(grid, 'missing', 'Por que não há leitura final'); missing.maxLength = 560;
  button(closing, 'close', 'Encerrar viagem');

  let shown: Trip | null = null, offered: OpenTrips['state']['people'] = null;
  function draw(state: OpenTrips['state']) {
    const { trip, people } = state;
    rows.replaceChildren(); rows.hidden = !state.trips.length; next.hidden = !state.cursor;
    for (const item of state.trips) {
      const row = make(rows, 'li');
      make(row, 'strong', '', item.vehicle);
      make(row, 'p', '', item.driver + (item.access && ' (' + item.access + ')') + ' · ' + OPERATIONAL[item.state] + ' · desde ' + dateTime(item.started));
      if (c.late(item)) make(row, 'p', '', 'Aberta há ' + duration((state.checked - Date.parse(item.started)) / 1000) + '. Confirme com o motorista.', 'setup-notice');
      button(row, '', 'Abrir viagem', () => { c.open(item.id); }).setAttribute('aria-label', 'Abrir viagem · ' + item.vehicle + ' · ' + item.driver);
    }
    const changed = shown !== trip; shown = trip;
    if (changed) { transfer.reset(); finish.reset(); }
    detail.hidden = !trip; fields.replaceChildren();
    if (trip) {
      name.textContent = trip.vehicle;
      for (const [term, value] of [['Responsável', trip.driver], ['Situação', OPERATIONAL[trip.state]], ['Início', dateTime(trip.started)],
        ['Aberta há', duration((state.checked - Date.parse(trip.started)) / 1000)]]) {
        make(fields, 'dt', '', term); make(fields, 'dd', '', value);
      }
    }
    actions.hidden = !trip || !c.active || c.own(trip);
    if (offered !== people) {
      const prior = person.value; offered = people;
      options(person, { '': 'Selecione uma pessoa', ...Object.fromEntries((people ?? []).map(v => [v.id, v.name])) });
      if (people?.some(v => v.id === prior)) person.value = prior;
    }
    choice.hidden = send.hidden = !people?.length; more.hidden = !state.more; find.hidden = !!people?.length;
    update(state, c.retryable);
    if (changed && trip) name.focus();
  }
  const c = new OpenTrips(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  transfer.onsubmit = e => {
    e.preventDefault();
    const { authority, trip } = c.state;
    if (!authority || !trip || c.locked || !person.value) return;
    if (browser.confirm('Transferir a viagem de ' + trip.vehicle + ' em ' + authority.organization.name + '?\nDe ' + trip.driver + ' para ' +
      person.selectedOptions[0].text + '\nMotivo: ' + why.value)) void c.handOver(person.value, why.value);
  };
  finish.onsubmit = e => {
    e.preventDefault();
    const { authority, trip } = c.state;
    if (!authority || !trip || c.locked) return;
    if (browser.confirm('Encerrar a viagem de ' + trip.vehicle + ' em ' + authority.organization.name + ' sem leitura final?\nResponsável: ' + trip.driver +
      '\nMotivo: ' + reason.value + '\nEssa ação não pode ser desfeita.')) void c.close(reason.value, missing.value);
  };
  return c;
}
