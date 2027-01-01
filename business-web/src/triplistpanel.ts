import { type CompanyTransport } from './api.js';
import { intervalLabel, reviewBox } from './dispatchreview.js';
import { shares } from './expensereviewpanel.js';
import { CATEGORIES } from './expensereviews.js';
import { dateTime, money, product, quantity } from './format.js';
import type { tripPurchases } from './fuelreviews.js';
import { STATES as FUEL_STATES } from './fuelreviewpanel.js';
import { formatMeter } from './meters.js';
import { controls } from './privatepanel.js';
import { REVIEW, STEP } from './reviewqueue.js';
import { ANALYSIS, ENDED, EVERY, FACT, pauseTimeline, turnarounds, received, TripList, type TripRecord } from './triplist.js';
import { MISSING, OPERATION } from './tripreviews.js';

const date = (value: string) => value ? value.split('-').reverse().join('/') : 'Data contábil pendente';
function used({ usage, approved }: TripRecord): string {
  if (!usage.kind) return 'Sem medição — ' + MISSING[usage.reason];
  return formatMeter(usage.kind, usage.distance) + (usage.kind === 'ODOMETER' ? ' pelo hodômetro' : ' pelo horímetro') + (approved ? '' : ' · ainda não aprovado');
}
// Each opener belongs to the review section, which has the decision.
export interface TripLinks { trip: (id: string) => void; held: () => void; fuel: (id: string) => void; expense: (id: string) => void }

export function purchaseLines(groups: ReturnType<typeof tripPurchases>): string[] {
  const units = { L: 'L', M3: 'm³', KWH: 'kWh' };
  return groups.map(v => {
    const milli = BigInt(v.quantity);
    const fraction = String(milli % 1000n).padStart(3, '0').replace(/0+$/, '');
    const amount = (milli / 1000n).toLocaleString('pt-BR') + (fraction ? ',' + fraction : '');
    return [product(v.product), amount + ' ' + units[v.unit as keyof typeof units], money(v.paid_centavos),
      v.count + (v.count === 1 ? ' compra' : ' compras')].join(' · ');
  });
}

export function mountTripList(doc: Document, api: CompanyTransport, lost: (message: string) => void, links: TripLinks) {
  const { make, form, area, button, input, select, panel, title, retry, update } = controls(doc, 'triplist');
  doc.getElementById('trips-panel')!.before(panel);
  title.textContent = 'Viagens da empresa';
  make(panel, 'p', '', 'Consulte todas as viagens: em andamento, encerradas e canceladas. Horários no fuso do navegador (' + Intl.DateTimeFormat().resolvedOptions().timeZone + ').', 'field-help');
  const query = form(panel, 'query'), grid = area(query, 'field-grid');
  const operation = select(grid, 'operation', 'Situação da viagem', { '': 'Todas', ...OPERATION }, false);
  const review = select(grid, 'review', 'Análise', { '': 'Todas', ...ANALYSIS }, false);
  const from = input(grid, 'from', 'Do dia', 'date', false), to = input(grid, 'to', 'Até o dia', 'date', false);
  const search = input(grid, 'search', 'Veículo ou responsável', 'text', false); search.maxLength = 80;
  const actions = area(query, 'inline-form');
  button(actions, 'load', 'Consultar viagens');
  button(actions, 'reset', 'Limpar filtros', () => { query.reset(); void c.list(EVERY); });
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Viagens mais antigas', () => { void c.list(c.state.filter, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  detail.setAttribute('aria-labelledby', 'triplist-heading');
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const fields = make(detail, 'dl', 'fields', '', 'record-fields');
  const open = area(detail, 'inline-form');
  const analyse = button(open, 'analyse', 'Abrir na análise de viagens', () => { const { trip } = c.state; if (trip) links.trip(trip.id); });
  const held = button(open, 'held', 'Ver registros retidos', () => { links.held(); });
  const pace = reviewBox(rows, 'triplist-turnaround', 'Intervalos entre viagens do mesmo veículo',
    'Compare a próxima saída com o fim mais recente nas páginas da última consulta, sem cancelamentos. Horários registrados podem mudar com a sincronização.');
  const gap = pace.select('minutes', 'Sinalizar saídas', { all: 'Com menos de 30 minutos', overlap: 'Antes do fim da anterior', quick: 'Com menos de 15 minutos', short: 'Com menos de 1 hora' });
  function transitions() {
    const { items, cursor } = c.state;
    pace.box.inert = c.locked;
    if (!pace.show(items.length > 0) || !pace.box.open) return;
    const rows = turnarounds(items, ({ overlap: 0, quick: 15, all: 30, short: 60 })[gap.value] ?? 30);
    pace.status.textContent = (rows.length ? 'Intervalos a conferir: ' + rows.length + '.' : 'Nenhum intervalo com este filtro.') +
      (cursor ? ' Há mais viagens para consultar.' : '');
    for (const row of rows) {
      const title = row.next.vehicle + ' · ' + (row.gap < 0 ? 'Saiu ' + intervalLabel(-row.gap) + ' antes do fim anterior' : intervalLabel(row.gap) + ' de intervalo');
      const li = pace.row(title, 'Fim em ' + dateTime(row.previous.ended!) + ' · Nova saída em ' + dateTime(row.next.started));
      const buttons = pace.child(li, 'div', '', 'state-actions');
      pace.action(buttons, 'Abrir anterior', () => { void c.open(row.previous.id); }, title);
      pace.action(buttons, 'Abrir seguinte', () => { void c.open(row.next.id); }, title);
    }
  }
  gap.onchange = pace.box.ontoggle = transitions;
  const timelineTitle = make(detail, 'h4', 'timeline-title', 'Linha do tempo');
  const breaks = reviewBox(timelineTitle, 'triplist-breaks', 'Tempo em pausa e fora de pausa',
    'Apenas pausas e retomadas explícitas entram na conta. O restante inclui paradas e outras atividades. Consulte a linha do tempo antes de avaliar a viagem.');
  function durations(trip: TripRecord | null) {
    if (!breaks.show(trip?.operation === 'COMPLETED') || !trip) return;
    const result = pauseTimeline(trip);
    if (!result) {
      breaks.status.textContent = trip.held ? 'Há registros retidos. Confira os registros antes de calcular as pausas.' :
        trip.truncated ? 'A linha do tempo está incompleta. Não foi possível calcular as pausas.' :
          'Confira a sequência de fatos. Não foi possível confirmar os horários de início, fim e retomadas.';
      return;
    }
    breaks.status.textContent = 'Duração total: ' + intervalLabel(result.elapsed) + ' · Em pausa: ' + intervalLabel(result.paused) +
      ' · Fora de pausa: ' + intervalLabel(result.elapsed - result.paused) + (result.segments.length ? '' : ' · Nenhuma pausa registrada.');
    for (const segment of result.segments) {
      breaks.row(intervalLabel(Date.parse(segment.to) - Date.parse(segment.from)), 'De ' + dateTime(segment.from) + ' até ' + dateTime(segment.to));
    }
  }
  const timeline = make(detail, 'ol', 'timeline', '', 'record-list'); timeline.setAttribute('aria-labelledby', 'triplist-timeline-title');
  const partial = make(detail, 'p', 'partial', 'Só os 150 primeiros fatos aparecem aqui.', 'field-help');
  make(detail, 'h4', 'history-title', 'Histórico da análise');
  const history = make(detail, 'ol', 'history', '', 'record-list'); history.setAttribute('aria-labelledby', 'triplist-history-title');
  make(detail, 'h4', 'costs-title', 'Abastecimentos e despesas da viagem');
  const costs = make(detail, 'ul', 'costs', '', 'record-list'); costs.setAttribute('aria-labelledby', 'triplist-costs-title');

  function cost(line: string, action: string, go: () => void) {
    const li = make(costs, 'li'); make(li, 'p', '', line);
    button(li, '', action, go).setAttribute('aria-label', action + ' · ' + line);
  }
  function drawCosts({ fuels, expenses }: TripList['state']) {
    if (fuels.state === 'ready') {
      if (fuels.purchases?.length) {
        const summary = make(costs, 'li');
        make(summary, 'strong', '', 'Comprado durante a viagem');
        make(summary, 'p', '', 'Somente compras aprovadas no seu acesso, em todas as páginas. Esses valores não medem o consumo nem entram no rateio da viagem.', 'field-help');
        for (const line of purchaseLines(fuels.purchases)) make(summary, 'p', '', line);
      } else if (fuels.purchases && fuels.items.length) {
        make(costs, 'li', '', 'Nenhuma compra aprovada nesta viagem no seu acesso.');
      }
      for (const v of fuels.items) cost(['Abastecimento', date(v.day), product(v.product), quantity(v.quantity, v.unit), money(v.paid), FUEL_STATES[v.review as keyof typeof FUEL_STATES]].join(' · '),
        'Abrir abastecimento', () => { links.fuel(v.id); });
      if (!fuels.items.length) make(costs, 'li', '', 'Nenhum abastecimento ligado a esta viagem na sua consulta.');
      if (fuels.more) make(costs, 'li', '', 'Há mais abastecimentos desta viagem. Aqui aparecem os 20 primeiros.');
    } else make(costs, 'li', '', fuels.state === 'failed' ? 'Não foi possível consultar os abastecimentos. Abra a viagem novamente.' : 'Os abastecimentos aparecem para quem analisa abastecimentos.');
    if (expenses.state === 'ready') {
      for (const v of expenses.items) cost(['Despesa', date(v.day), CATEGORIES[v.category], money(v.paid), ...shares(v).map(pair => pair.join(' ')), REVIEW[v.review as keyof typeof REVIEW]].join(' · '),
        'Abrir despesa', () => { links.expense(v.id); });
      if (!expenses.items.length) make(costs, 'li', '', 'Nenhuma despesa ligada a esta viagem na sua consulta.');
      if (expenses.more) make(costs, 'li', '', 'Há mais despesas desta viagem. Aqui aparecem as 20 primeiras.');
    } else make(costs, 'li', '', expenses.state === 'failed' ? 'Não foi possível consultar as despesas. Abra a viagem novamente.' : 'As despesas aparecem para quem analisa despesas.');
  }
  let shown: TripRecord | null = null, filled = EVERY;
  function draw(state: TripList['state']) {
    const { trip } = state;
    // Typed filters stay until the company, the session or the filters change.
    if (!state.authority) query.reset();
    if (filled !== state.filter) {
      filled = state.filter;
      operation.value = filled.operation; review.value = filled.review; from.value = filled.from; to.value = filled.to; search.value = filled.search;
    }
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const v of state.items) {
      const li = make(rows, 'li');
      if (v.id === trip?.id) li.setAttribute('aria-current', 'true');
      make(li, 'strong', '', v.vehicle);
      make(li, 'p', '', v.driver + ' · de ' + dateTime(v.started) + (v.ended ? ' até ' + dateTime(v.ended) : ' · ainda aberta'));
      make(li, 'p', '', 'Situação: ' + OPERATION[v.operation]);
      make(li, 'p', '', 'Sincronização: ' + received(v.held));
      make(li, 'p', '', 'Análise: ' + ANALYSIS[v.review]);
      button(li, '', 'Abrir viagem', () => { void c.open(v.id); }).setAttribute('aria-label', 'Abrir viagem · ' + v.vehicle + ' · ' + v.driver + ' · ' + dateTime(v.started));
    }
    const changed = shown !== trip; shown = trip;
    detail.hidden = !trip;
    for (const list of [fields, timeline, history, costs]) list.replaceChildren();
    if (!trip) name.textContent = '';
    else {
      name.textContent = trip.vehicle + ' · ' + dateTime(trip.started);
      for (const [term, value] of [['Responsável', trip.driver], ['Situação da viagem', OPERATION[trip.operation]], ['Sincronização', received(trip.held, dateTime(trip.received))],
        ['Análise', ANALYSIS[trip.review]], ['Início', dateTime(trip.started)],
        ['Fim', trip.by && trip.ended ? ENDED[trip.by] + ' em ' + dateTime(trip.ended) + (trip.closed ? ' · ' + trip.closed.reason : '') : 'Ainda aberta'], ['Dia da viagem', date(trip.day)],
        ...(state.implements.length ? [['Equipamentos acoplados no início', state.implements.join(', ')]] : []),
        ['Leitura inicial', trip.start], ['Leitura final', trip.final], ['Uso medido', used(trip)]]) {
        make(fields, 'dt', '', term); make(fields, 'dd', '', value);
      }
      for (const f of trip.timeline) {
        const late = dateTime(f.received) === dateTime(f.at) ? '' : 'Recebido em ' + dateTime(f.received);
        make(timeline, 'li', '', [dateTime(f.at), FACT[f.kind], f.who, f.reason, late].filter(Boolean).join(' · '));
      }
      for (const e of trip.history) {
        make(history, 'li', '', [dateTime(e.at), STEP[e.kind], 'Revisão ' + e.revision, e.actor === state.authority?.organization.membershipId ? 'Você' : '', e.reason].filter(Boolean).join(' · '));
      }
      if (!trip.history.length) make(history, 'li', '', 'O motorista ainda não enviou a viagem para análise.');
      drawCosts(state);
    }
    transitions(); durations(trip);
    partial.hidden = !trip?.truncated;
    analyse.hidden = !trip?.history.length || !c.has('trip.trip.review');
    held.hidden = !trip?.held || !c.has('trip.trip.review');
    update(state, c.retryable);
    if (changed && trip) name.focus();
  }
  const c = new TripList(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  query.onsubmit = e => {
    e.preventDefault();
    void c.list({ operation: operation.value, review: review.value, from: from.value, to: to.value, search: search.value });
  };
  return c;
}
