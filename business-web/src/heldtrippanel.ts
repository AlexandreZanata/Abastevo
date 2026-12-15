import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { HELD } from './heldreadings.js';
import { FACTS, type HeldTrip, HeldTrips, REASONS, TRIP_STATE } from './heldtrips.js';
import { controls } from './privatepanel.js';

export function mountHeldTrips(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'heldtrips');
  title.textContent = 'Viagens retidas na sincronização';
  button(heading, 'load', 'Consultar registros', () => { void c.list(filter.value); });
  make(panel, 'p', '', 'O aparelho enviou estes registros, mas a situação da empresa já era outra. Nada se perde: alguém decide o que vale.', 'field-help');
  const filter = select(panel, 'filter', 'Situação', { ...HELD, '': 'Todas' }, false);
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais registros', () => { void c.list(c.state.filter, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  detail.setAttribute('aria-labelledby', 'heldtrips-heading');
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const fields = make(detail, 'dl', 'fields', '', 'record-fields');
  const clash = make(detail, 'h4', 'clash', 'Viagens em conflito');
  const trips = make(detail, 'ul', 'trips', '', 'record-list');
  const decide = form(detail, 'decision');
  const box = make(decide, 'fieldset'); make(box, 'legend', '', 'Decidir este registro');
  const help = make(box, 'p', 'help', '', 'field-help');
  const grid = area(box, 'field-grid');
  const action = select(grid, 'action', 'Decisão', {});
  const reason = input(grid, 'reason', 'Motivo', 'text', false); reason.maxLength = 560;
  button(box, 'apply', 'Registrar decisão');
  let shown: HeldTrip | null = null;
  function draw(state: HeldTrips['state']) {
    const { item } = state;
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    if (!state.busy) filter.value = state.filter;
    for (const row of state.items) {
      const li = make(rows, 'li');
      make(li, 'strong', '', FACTS[row.kind] + ' · ' + dateTime(row.at));
      make(li, 'p', '', REASONS[row.code] + ' · ' + HELD[row.state]);
      button(li, '', 'Conferir registro', () => { void c.open(row.id); }).setAttribute('aria-label', 'Conferir registro · ' + FACTS[row.kind] + ' · ' + dateTime(row.at));
    }
    const changed = shown !== item; shown = item;
    detail.hidden = !item; fields.replaceChildren(); trips.replaceChildren();
    clash.hidden = trips.hidden = !item?.trips.length;
    if (item) {
      name.textContent = FACTS[item.kind];
      const list = [['Situação', HELD[item.state]], ['Por que ficou retido', REASONS[item.code]], ['Feito no aparelho em', dateTime(item.at)],
        ['Recebido em', dateTime(item.received)], ['Prazo da decisão', dateTime(item.expires)]];
      if (state.author) list.push(['Registrado por', state.author]);
      if (state.vehicle) list.push(['Veículo', state.vehicle]);
      if (item.reading || item.missing) list.push(['Leitura', item.reading || 'Sem leitura: ' + item.missing]);
      if (item.note) list.push(['Texto do registro', item.note]);
      if (item.resolution) list.push(['Decidido em', dateTime(item.resolution.at)], ['Motivo', item.resolution.reason || 'Sem motivo informado']);
      for (const [term, value] of list) { make(fields, 'dt', '', term); make(fields, 'dd', '', value); }
      for (const trip of item.trips) {
        make(trips, 'li', '', TRIP_STATE[trip.state] + ' · de ' + dateTime(trip.started) + (trip.finished ? ' até ' + dateTime(trip.finished) : ' · ainda aberta'));
      }
      if (changed) {
        decide.reset(); reason.required = false;
        options(action, { '': 'Escolha uma decisão', ...(c.acceptable(item) && { ACCEPT: 'Aceitar e criar a viagem' }), REFUSE: 'Recusar registro' });
        help.textContent = c.acceptable(item) ? 'Aceitar cria a viagem com o horário e a leitura do aparelho. Se o veículo tem outra viagem no mesmo período, encerre-a ou recuse este registro.' :
          'Este tipo de registro não pode ser aplicado depois. Recuse com um motivo; o original continua no histórico.';
      }
      decide.hidden = !c.decidable(item);
    }
    update(state, c.retryable);
    if (changed && item) name.focus();
  }
  const c = new HeldTrips(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filter.onchange = () => { void c.list(filter.value); };
  action.onchange = () => { reason.required = action.value === 'REFUSE'; };
  decide.onsubmit = e => {
    e.preventDefault();
    const { authority, item } = c.state;
    if (!authority || !item || c.locked || action.value !== 'ACCEPT' && action.value !== 'REFUSE') return;
    if (browser.confirm(action.selectedOptions[0].text + ' em ' + authority.organization.name + '?\n' + FACTS[item.kind] + ' · ' + dateTime(item.at) +
      (reason.value && '\nMotivo: ' + reason.value))) void c.resolve(action.value, reason.value);
  };
  return c;
}
