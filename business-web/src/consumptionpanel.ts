import { fuelReview } from './financepanel.js';
import { type CompanyTransport } from './api.js';
import { Consumption, type Month, REASON, type Vehicle } from './consumption.js';
import { consumptionRate, count, dateTime, distance, duration, money, product, quantity } from './format.js';
import { controls } from './privatepanel.js';

type Figure = Vehicle['totals'][number] | Consumption['state']['spans'][number];
const usage = (v: Figure): string => v.basis === 'HOURS' ? duration(v.usage) : distance(v.usage);
const reading = (hours: boolean, value: number): string => hours ? duration(value) : distance(value);
// Ratios come from the sums (BR-FUEL-032).
const rate = (v: Figure, per100?: boolean): string => {
  const hours = v.basis === 'HOURS', cost = Math.round(v.cost * (hours ? 3600 : 1000) / v.usage);
  return `${consumptionRate(v.usage, v.quantity, hours, per100)} · ${money(cost)}/${hours ? 'h' : 'km'}`;
};
// A line of a sheet may have no hour. Then only its day is known.
const when = (at: string, day: string): string => day ? day.split('-').reverse().join('/') : dateTime(at);
const plural = (n: number, one: string, many: string): string => `${count(n)} ${n === 1 ? one : many}`;

export function mountConsumption(doc: Document, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, panel, title, heading, retry, update } = controls(doc, 'consumption');
  title.textContent = 'Consumo por veículo';
  button(heading, 'load', 'Consultar consumo', () => search());
  make(panel, 'p', '', 'O consumo é medido entre dois tanques cheios aprovados, com a leitura do medidor. Um abastecimento parcial entra na soma. Quando falta um dado, a tela mostra o motivo em vez de um número estimado. O histórico importado segue as mesmas regras e aparece separado do que a empresa registrou.', 'field-help');
  const filters = form(panel, 'filter'), fields = area(filters, 'field-grid');
  const start = input(fields, 'start', 'Tanque cheio a partir de', 'date', false);
  const end = input(fields, 'end', 'Tanque cheio até', 'date', false);
  button(area(filters, 'state-actions'), 'search', 'Filtrar período');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const analyze = fuelReview(rows, id => { void c.open(id); });
  const more = button(panel, 'more', 'Mais veículos', () => { void c.list(c.state.period, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail'); detail.hidden = true;
  const costs = make(panel, 'section', 'months', '', 'employee-detail'); costs.hidden = true;
  let last: Consumption['state']['authority'] = null, listed: unknown = null, shown: unknown = null, summed: unknown = null;

  function search() { void c.list({ start: start.value, end: end.value }); }
  function waiting({ since, sinceDay, fuelings, reason }: Vehicle['waiting']): string {
    const why = reason ? REASON[reason] : '', full = when(since, sinceDay);
    if (!since) return why ? `Ainda sem início de medição: ${why}.` : '';
    if (!fuelings) return `Último tanque cheio em ${full}.`;
    return `${plural(fuelings, 'abastecimento', 'abastecimentos')} desde o tanque cheio de ${full}.` + (why ? ` O próximo intervalo ficará sem consumo: ${why}.` : '');
  }
  function vehicle(v: Vehicle) {
    const row = make(rows, 'li'), name = [v.name, v.identifier].filter(Boolean).join(' · ');
    make(row, 'strong', '', name);
    for (const t of v.totals) {
      const missing = t.insufficient ? `${plural(t.insufficient, 'intervalo', 'intervalos')} sem dados suficientes` : '';
      make(row, 'p', '', (t.imported ? 'Histórico importado, ' : '') + `${product(t.product)}: ` + (t.spans
        ? `${rate(t, last?.consumptionPer100)} · ${usage(t)} com ${quantity(t.quantity, 'L')} em ${plural(t.spans, 'intervalo', 'intervalos')}${missing && ` · mais ${missing}`}` : missing));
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
      make(row, 'strong', '', `${when(s.opened, s.openedDay)} a ${when(s.closed, s.closedDay)} · ${product(s.product)}${s.imported ? ' · histórico importado' : ''}`);
      make(row, 'p', '', s.reason ? `Sem consumo: ${REASON[s.reason]}.`
        : `${rate(s, state.authority?.consumptionPer100)} · ${usage(s)} com ${quantity(s.quantity, 'L')} e ${money(s.cost)} em ${plural(s.fuelings, 'abastecimento', 'abastecimentos')}`);
      make(row, 'p', '', `Medidor de ${reading(hours, s.from)} a ${reading(hours, s.to)}`, 'field-help');
      for (const a of s.allocations) {
        if (a.status === 'ALLOCATED') make(row, 'p', '', `Viagem ${a.tripId} — ${a.label}: ${usage({ ...s, usage: a.usage })} · ${quantity(a.quantity, 'L')} · ${money(a.cost)}`, 'field-help');
        else make(row, 'p', '', `Viagem ${a.tripId} — sem dados suficientes: ${(REASON as Record<string, string>)[a.reason] ?? a.reason}`, 'field-help');
      }
      if (s.unassigned) {
        const a = s.unassigned;
        make(row, 'p', '', `Sem viagem atribuída — ${a.label}: ${usage({ ...s, usage: a.usage })} · ${quantity(a.quantity, 'L')} · ${money(a.cost)}`, 'field-help');
      }
    }
    caption.focus();
  }
  // Two amounts side by side. What was declared is never added to what was approved.
  function months(state: Consumption['state']) {
    costs.replaceChildren(); costs.hidden = !state.months.length;
    if (!state.months.length) return;
    const of = state.vehicles.find(v => v.id === state.opened);
    const caption = make(costs, 'h3', 'months-heading', 'Custo de combustível por mês' + (of ? ' de ' + of.name : ''));
    costs.setAttribute('aria-labelledby', caption.id);
    make(costs, 'p', '', 'O valor aprovado vem dos registros revisados. O importado é o que a empresa informou em planilha. Os dois ficam separados.', 'field-help');
    const list = make(costs, 'ul', 'months-list', '', 'record-list');
    for (const m of state.months) {
      const row = make(list, 'li'); make(row, 'strong', '', m.month.split('-').reverse().join('/'));
      const amounts = make(row, 'dl', '', '', 'record-fields');
      const pair = (label: string, cents: Month['approved'], n: number) => { if (n) { make(amounts, 'dt', '', label); make(amounts, 'dd', '', `${money(cents)} em ${plural(n, 'abastecimento', 'abastecimentos')}`); } };
      pair('Aprovado', m.approved, m.approvedCount); pair('Importado', m.imported, m.importedCount);
    }
    if (state.older) make(costs, 'p', '', 'Há meses anteriores. Use o período para consultá-los.', 'field-help');
  }
  function draw(state: Consumption['state']) {
    if (last !== state.authority) { last = state.authority; filters.reset(); }
    if (listed !== state.vehicles) { listed = state.vehicles; rows.replaceChildren(); state.vehicles.forEach(vehicle); }
    if (summed !== state.months) { summed = state.months; months(state); }
    if (shown !== state.spans) { shown = state.spans; spans(state); }
    rows.hidden = !state.vehicles.length; more.hidden = !state.cursor;
    analyze(state);
    update(state, c.retryable);
  }
  const c = new Consumption(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filters.onsubmit = e => { e.preventDefault(); search(); };
  return c;
}
