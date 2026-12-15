import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { type Decision, pending, REVIEW, reviewElements, STEP } from './reviewqueue.js';
import { canAmend, MISSING, OPERATION, TripReviews, type Trip } from './tripreviews.js';

const units = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 3 });
function measure(raw: string, kind: string | null): string {
  const n = Number(raw);
  if (kind === 'ODOMETER') return units.format(n / 1000) + ' km';
  if (kind === 'HOUR_METER') return Math.floor(n / 3600) + ' h ' + Math.floor(n / 60) % 60 + ' min ' + n % 60 + ' s';
  return 'Unidade não informada';
}
function usage(value: Trip['effective']): string {
  if (!value) return 'Aguardando uma revisão aprovada';
  return value.kind ? measure(value.distance, value.kind) + (value.kind === 'ODOMETER' ? ' pelo hodômetro' : ' pelo horímetro')
    : 'Sem medição — ' + MISSING[value.reason];
}
export function mountTripReviews(doc: Document, browser: Window, api: CompanyTransport, sessionLost: (message: string) => void, showTrack?: (trip: string) => void) {
  const { el, node, input, select, render, bind, fields } = reviewElements(doc, 'trips');
  const controller = new TripReviews(api, draw, sessionLost);
  const decision = select('action');
  function draw(): void {
    const { detail: trip, authority, vehicle, driver } = controller.state;
    const changed = render(controller, item => 'Viagem de ' + item.day.split('-').reverse().join('/') +
      ' · veículo ' + item.asset.slice(-8) + ' · enviada em ' + dateTime(item.submitted) + ' · ' + REVIEW[item.review] +
      ' · revisão ' + item.revision, 'Nenhuma viagem nesta página. Atualize a fila depois que o motorista enviar a viagem.');
    el('amendments').replaceChildren();
    if (!trip) return;
    el('track').hidden = !showTrack || !authority?.permissions?.includes('gps.track.read');
    el('heading').textContent = 'Viagem de ' + dateTime(trip.started) + ' · revisão ' + trip.revision;
    fields([['Veículo', vehicle || 'Referência ' + trip.asset.slice(-8)], ['Motorista', driver || 'Referência ' + trip.driver.slice(-8)],
      ['Código da viagem', trip.id], ['Operação', OPERATION[trip.operational]], ['Sincronização', 'Recebida pelo servidor'],
      ['Análise', REVIEW[trip.review]], ['Início', dateTime(trip.started)], ['Término', trip.closure ? 'Encerrada pela supervisão em ' +
        dateTime(trip.closure.at) + ' · ' + trip.closure.reason + ' · Leitura ausente — ' + trip.closure.missing : dateTime(trip.finished ?? '', 'Sem término informado')],
      ['Revisão em vigor', trip.effective ? String(trip.effective.revision) : 'Nenhuma aprovada'], ['Uso medido', usage(trip.effective)]]);
    for (const entry of trip.history) {
      el('history').append(node('li', [dateTime(entry.at), STEP[entry.kind], 'Revisão ' + entry.revision,
        entry.actor === authority?.organization.membershipId ? 'Você' : 'Membro ' + entry.actor.slice(-8), entry.reason].filter(Boolean).join(' · ')));
    }
    if (!trip.history.length) el('history').append(node('li', 'O motorista ainda não enviou a viagem para análise.'));
    el('amendments-title').hidden = !trip.amendments.length;
    for (const change of trip.amendments) {
      const kind = change.usage.kind ?? trip.effective?.kind ?? null;
      const item = node('li', 'Revisão ' + change.revision + ' · ' + REVIEW[change.review] + ' · ' + usage(change.usage));
      for (const [label, value] of [['Inicial', change.start], ['Final', change.end]] as const) {
        if (value) item.append(node('p', label + ' — ' + measure(value.from, kind) + ' → ' + measure(value.to, kind)));
      }
      el('amendments').append(item);
    }
    const mine = trip.history.some(e => e.revision === trip.revision && (e.kind === 'SUBMIT' || e.kind === 'RESUBMIT' || e.kind === 'AMEND') && e.actor === authority?.organization.membershipId);
    el('decision').hidden = !pending(trip.review) || mine;
    el('independent').hidden = !pending(trip.review) || !mine;
    el('amend').hidden = !canAmend(authority, trip);
    if (changed) {
      input('reason').required = false;
      if (trip.effective?.kind) select('kind').value = trip.effective.kind;
      el('heading').focus();
    }
  }
  bind(controller);
  el('track').addEventListener('click', () => { const trip = controller.state.detail; if (trip) showTrack?.(trip.id); });
  el('search').addEventListener('submit', e => { e.preventDefault(); void controller.open(input('code').value.trim()); });
  decision.addEventListener('change', () => { input('reason').required = decision.value !== 'APPROVE'; });
  el('decision').addEventListener('submit', e => {
    e.preventDefault();
    const { authority, detail } = controller.state;
    if (controller.locked || !authority || !detail || !decision.value) return;
    const action = decision.selectedOptions[0].textContent;
    if (browser.confirm(action + ' a viagem de ' + dateTime(detail.started) + ' na empresa ' + authority.organization.name +
      ' (revisão ' + detail.revision + ')? A decisão ficará no histórico.')) void controller.decide(decision.value as Decision, input('reason').value);
  });
  el('amend').addEventListener('submit', e => {
    e.preventDefault();
    const { authority, detail } = controller.state;
    if (controller.locked || !authority || !detail) return;
    if (browser.confirm('Enviar a correção da viagem de ' + dateTime(detail.started) + ' na empresa ' + authority.organization.name +
      ' (revisão ' + detail.revision + ') para análise independente?')) {
      void controller.amend(select('kind').value, input('start').value, input('end').value, input('amend-reason').value);
    }
  });
  return controller;
}
