import { type CompanyTransport } from './api.js';
import { Consumption, REASON, type Vehicle } from './consumption.js';
import { consumptionRate, count, dateTime, distance, duration, money, product, quantity } from './format.js';
import { controls } from './privatepanel.js';

type Figure = Vehicle['totals'][number] | Consumption['state']['spans'][number];
const usage = (v: Figure): string => v.basis === 'HOURS' ? duration(v.usage) : distance(v.usage);
const reading = (hours: boolean, value: number): string => hours ? duration(value) : distance(value);
// Ratios come from the sums (BR-FUEL-032).
const rate = (v: Figure): string => {
  const hours = v.basis === 'HOURS', cost = Math.round(v.cost * (hours ? 3600 : 1000) / v.usage);
  return `${consumptionRate(v.usage, v.quantity, hours)} · ${money(cost)}/${hours ? 'h' : 'km'}`;
};
const plural = (n: number, one: string, many: string): string => `${count(n)} ${n === 1 ? one : many}`;

export function mountConsumption(doc: Document, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, panel, title, heading, retry, update } = controls(doc, 'consumption');
  title.textContent = 'Consumo por veículo';
  button(heading, 'load', 'Consultar consumo', () => search());
  make(panel, 'p', '', 'O consumo é medido entre dois tanques cheios aprovados, com a leitura do medidor. Um abastecimento parcial entra na soma. Quando falta um dado, a tela mostra o motivo em vez de um número estimado.', 'field-help');
  const filters = form(panel, 'filter'), fields = area(filters, 'field-grid');
  const start = input(fields, 'start', 'Tanque cheio a partir de', 'date', false);
  const end = input(fields, 'end', 'Tanque cheio até', 'date', false);
  button(area(filters, 'state-actions'), 'search', 'Filtrar período');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const more = button(panel, 'more', 'Mais veículos', () => { void c.list(c.state.period, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail'); detail.hidden = true;
  let last: Consumption['state']['authority'] = null, listed: unknown = null, shown: unknown = null;

  function search() { void c.list({ start: start.value, end: end.value }); }
  function waiting({ since, fuelings, reason }: Vehicle['waiting']): string {
    const why = reason ? REASON[reason] : '';
    if (!since) return why ? `Ainda sem início de medição: ${why}.` : '';
    if (!fuelings) return `Último tanque cheio em ${dateTime(since)}.`;
    return `${plural(fuelings, 'abastecimento', 'abastecimentos')} desde o tanque cheio de ${dateTime(since)}.` + (why ? ` O próximo intervalo ficará sem consumo: ${why}.` : '');
  }
  function vehicle(v: Vehicle) {
    const row = make(rows, 'li'), name = [v.name, v.identifier].filter(Boolean).join(' · ');
    make(row, 'strong', '', name);
    for (const t of v.totals) {
      const missing = t.insufficient ? `${plural(t.insufficient, 'intervalo', 'intervalos')} sem dados suficientes` : '';
      make(row, 'p', '', `${product(t.product)}: ` + (t.spans
        ? `${rate(t)} · ${usage(t)} com ${quantity(t.quantity, 'L')} em ${plural(t.spans, 'intervalo', 'intervalos')}${missing && ` · mais ${missing}`}` : missing));
    }
    const note = waiting(v.waiting);
    if (note) make(row, 'p', '', note, 'field-help');
    if (v.totals.length) button(area(row, 'state-actions'), '', 'Ver intervalos', () => { void c.open(v.id); }).setAttribute('aria-label', 'Ver intervalos de ' + name);
  }
  function spans(state: Consumption['state']) {
    detail.replaceChildren(); detail.hidden = !state.opened;
    const v = state.vehicles.find(item => item.id === state.opened);
    if (!v) return;
    const caption = make(detail, 'h3', 'heading', 'Intervalos de ' + v.name); caption.tabIndex = -1;
    detail.setAttribute('aria-labelledby', caption.id);
    const list = make(detail, 'ul', 'spans', '', 'record-list');
    for (const s of state.spans) {
      const row = make(list, 'li'), hours = s.basis === 'HOURS';
      make(row, 'strong', '', `${dateTime(s.opened)} a ${dateTime(s.closed)} · ${product(s.product)}`);
      make(row, 'p', '', s.reason ? `Sem consumo: ${REASON[s.reason]}.`
        : `${rate(s)} · ${usage(s)} com ${quantity(s.quantity, 'L')} e ${money(s.cost)} em ${plural(s.fuelings, 'abastecimento', 'abastecimentos')}`);
      make(row, 'p', '', `Medidor de ${reading(hours, s.from)} a ${reading(hours, s.to)}`, 'field-help');
    }
    caption.focus();
  }
  function draw(state: Consumption['state']) {
    if (last !== state.authority) { last = state.authority; filters.reset(); }
    if (listed !== state.vehicles) { listed = state.vehicles; rows.replaceChildren(); state.vehicles.forEach(vehicle); }
    if (shown !== state.spans) { shown = state.spans; spans(state); }
    rows.hidden = !state.vehicles.length; more.hidden = !state.cursor;
    update(state, c.retryable);
  }
  const c = new Consumption(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filters.onsubmit = e => { e.preventDefault(); search(); };
  return c;
}
