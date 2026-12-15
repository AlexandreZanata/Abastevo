import { type Authority } from './model.js';
import { OperationsController, type OperationsSource, type ReplayData, type OperationsState } from './operations.js';
import { dateTime, degreesToE7, distance, duration, moment, speed } from './format.js';

const ALERTS: Record<string, string> = { STALE_TRACKER: 'Posição sem atualização', LONG_STOP: 'Parada prolongada', GEOFENCE: 'Cerca geográfica' };
const DIARY: Record<string, string> = { TRIP_STARTED: 'Viagem iniciada', TRIP_PAUSE: 'Viagem pausada', TRIP_RESUME: 'Viagem retomada', TRIP_CANCEL: 'Viagem cancelada',
  TRIP_FINISHED: 'Viagem encerrada', NOTE: 'Anotação', STOP: 'Parada', ARRIVAL: 'Chegada', DEPARTURE: 'Saída' };
/** One diary line: the event's own name, and the person's words when there are any. */
export function diaryLine(event: { kind: string; occurredAt: string; summary: string }): string {
  const words = event.kind.startsWith('TRIP_') ? '' : event.summary.trim();
  return [moment(event.occurredAt), DIARY[event.kind] ?? 'Evento da viagem', words].filter(Boolean).join(' · ');
}
export function trackSummary(replay: ReplayData): string {
  if (replay.quality === 'INSUFFICIENT') return 'Dados insuficientes; exibindo somente o diário da viagem.';
  const travelled = 'Distância pelas posições: ' + (replay.distanceM === null ? 'não calculada' : distance(replay.distanceM));
  if (replay.rawExpired && replay.simplifiedLines.length) return 'Pontos brutos expirados; exibindo geometria simplificada e resumo. ' + travelled + '.';
  if (!replay.points.length && !replay.simplifiedLines.length) return 'Nenhuma posição disponível para esta viagem; exibindo somente o diário.';
  return `${replay.points.length} ponto(s) carregado(s) · ${travelled}`;
}
const FENCE_EVENTS: Record<string, string> = { ENTER: 'entrada', EXIT: 'saída', DWELL: 'permanência' };
const FENCE_KINDS: Record<string, string> = { CIRCLE: 'Circular', POLYGON: 'Poligonal' };
export function alertLine(a: { kind: string; tripId: string; eventKind: string; observedAt: string; durationSeconds: number; thresholdSeconds: number }): string {
  const kind = ALERTS[a.kind] ?? 'Alerta operacional';
  const event = a.kind === 'GEOFENCE' && FENCE_EVENTS[a.eventKind] ? ` (${FENCE_EVENTS[a.eventKind]})` : '';
  return `${kind}${event} · viagem ${a.tripId.slice(0, 8)} · observado em ${dateTime(a.observedAt)} · duração ${duration(a.durationSeconds)} (limite ${duration(a.thresholdSeconds)})`;
}

export function mountOperationsPanel(doc: Document, browser: Window, source: OperationsSource, sessionLost?: (message: string) => void): { select(authority?: Authority): void; clear(): void; showTrack(trip: string): Promise<void> } {
  const el = <T extends HTMLElement>(id: string): T => {
    const node = doc.getElementById(id);
    if (!node) throw new Error('Operations panel is incomplete');
    return node as T;
  };
  let pollTimer = 0;
  const controller = new OperationsController(source, render, sessionLost);
  const txt = (tag: 'li' | 'p' | 'button', value: string): HTMLElement => { const n = doc.createElement(tag); n.textContent = value; return n; };

  function stopPolling(): void { browser.clearInterval(pollTimer); pollTimer = 0; }
  function startPolling(): void {
    stopPolling();
    pollTimer = browser.setInterval(() => {
      if (controller.state.authority && controller.state.phase !== 'closed' && controller.state.authority.permissions?.includes('gps.location.read_live')) {
        void controller.refresh(true);
      }
    }, 15_000);
  }

  function render(state: OperationsState): void {
    const root = el('ops-panel');
    root.hidden = state.phase === 'closed';
    if (state.phase === 'closed') { stopPolling(); controller.activeAdapter().clear(el('ops-map-host')); return; }
    root.setAttribute('aria-busy', String(state.phase === 'loading'));
    el('ops-status').textContent = state.message;
    el('ops-toggle-view').textContent = state.viewMode === 'MAP' ? 'Ver como lista' : 'Ver no mapa';
    controller.activeAdapter().render(el('ops-map-host'), controller.scene(), tripId => { void controller.openReplay(tripId); });

    const alertList = el('ops-alert-list'); alertList.replaceChildren();
    // "Nothing active" is only said after the server answered.
    const pending = state.confirmed ? '' : state.phase === 'failed' ? 'Não foi possível confirmar agora.' : 'Aguardando a consulta ao servidor.';
    const can = (key: string): boolean => state.authority?.permissions?.includes(key) === true;
    el('ops-alerts').hidden = !can('gps.location.read_live') && !can('gps.geofence.manage');
    el('ops-geofences').hidden = !can('gps.geofence.manage');
    el('ops-route-plan').hidden = !can('route.plan.manage');
    if (state.alerts.length === 0) alertList.append(txt('li', pending || 'Nenhum alerta operacional ativo.'));
    for (const a of state.alerts) {
      alertList.append(txt('li', alertLine(a)));
    }

    const fenceList = el('ops-geofence-list'); fenceList.replaceChildren();
    if (state.geofences.length === 0) fenceList.append(txt('li', pending || 'Nenhuma cerca cadastrada.'));
    for (const g of state.geofences) {
      fenceList.append(txt('li', `${g.name} · ${FENCE_KINDS[g.kind] ?? 'Cerca'} · ${g.enabled ? 'Ativa' : 'Inativa'}`));
    }

    const replayCard = el('ops-replay-detail');
    replayCard.hidden = state.replay === null;
    if (state.replay) {
      el('ops-replay-title').textContent = 'Trajeto e diário da viagem ' + state.replay.tripId.slice(0, 8);
      el('ops-replay-summary').textContent = trackSummary(state.replay);
      el('ops-replay-timeline').hidden = state.replay.points.length === 0;
      const cursorInput = el<HTMLInputElement>('ops-replay-cursor');
      cursorInput.max = String(Math.max(0, state.replay.points.length - 1));
      cursorInput.value = String(state.replayCursorIndex);
      const pt = state.replay.points[state.replayCursorIndex];
      el('ops-replay-cursor-readout').textContent = pt
        ? `Coletado: ${moment(pt.collectedAt)} · Recebido: ${moment(pt.receivedAt)} · Precisão: ${distance(pt.accuracyM)} · Velocidade: ${pt.speedCmS === null ? 'não informada' : speed(pt.speedCmS)}`
        : 'Sem ponto selecionado.';
      const logList = el('ops-replay-logbook'); logList.replaceChildren();
      for (const gap of state.replay.gaps) logList.append(txt('li', `${moment(gap.from)} a ${moment(gap.to)} · Sem posições neste intervalo`));
      for (const ev of state.replay.logbook) logList.append(txt('li', diaryLine(ev)));
    }
  }

  // The canvas backing store follows the host width; redraw once per frame on resize.
  let resizeFrame = 0;
  browser.addEventListener('resize', () => {
    if (resizeFrame !== 0 || controller.state.phase === 'closed' || controller.state.viewMode !== 'MAP') return;
    resizeFrame = browser.requestAnimationFrame(() => {
      resizeFrame = 0;
      if (controller.state.phase !== 'closed' && controller.state.viewMode === 'MAP') controller.activeAdapter().render(el('ops-map-host'), controller.scene(), tripId => { void controller.openReplay(tripId); });
    });
  });
  el('ops-load').addEventListener('click', () => { void controller.refresh(false); });
  el('ops-toggle-view').addEventListener('click', () => { controller.toggleViewMode(); });
  el('ops-replay-cursor').addEventListener('input', () => { controller.setReplayCursor(Number(el<HTMLInputElement>('ops-replay-cursor').value) || 0); });
  el('ops-geofence-form').addEventListener('submit', ev => {
    ev.preventDefault();
    const id = browser.crypto.randomUUID();
    const lat = degreesToE7(el<HTMLInputElement>('ops-fence-lat').value), lon = degreesToE7(el<HTMLInputElement>('ops-fence-lon').value);
    if (!Number.isSafeInteger(lat) || !Number.isSafeInteger(lon)) { el<HTMLInputElement>('ops-fence-lat').focus(); return; }
    void controller.createCircleGeofence(id, el<HTMLInputElement>('ops-fence-name').value.trim(), lat, lon, Number(el<HTMLInputElement>('ops-fence-radius').value));
  });
  el('ops-route-form').addEventListener('submit', ev => {
    ev.preventDefault();
    const id = browser.crypto.randomUUID();
    const dist = el<HTMLInputElement>('ops-route-distance').value.trim();
    const rev = el<HTMLInputElement>('ops-route-revision').value.trim();
    const [olat, olon, dlat, dlon] = ['ops-route-olat', 'ops-route-olon', 'ops-route-dlat', 'ops-route-dlon'].map(field => degreesToE7(el<HTMLInputElement>(field).value));
    if (![olat, olon, dlat, dlon].every(Number.isSafeInteger)) { el<HTMLInputElement>('ops-route-olat').focus(); return; }
    void controller.saveManualRoute(id, el<HTMLSelectElement>('ops-route-kind').value === 'MISSION' ? 'MISSION' : 'TRIP',
      el<HTMLInputElement>('ops-route-owner').value.trim(),
      el<HTMLInputElement>('ops-route-origin').value.trim(), olat, olon,
      el<HTMLInputElement>('ops-route-dest').value.trim(), dlat, dlon,
      dist ? Number(dist) : null, rev ? Number(rev) : null);
  });

  return {
    select(authority?: Authority): void { controller.select(authority); if (authority) startPolling(); else stopPolling(); },
    clear(): void { stopPolling(); controller.clear(); },
    // Any trip can be opened here, also a finished one that left the live list.
    async showTrack(trip: string): Promise<void> {
      const owner = controller.state.authority;
      if (!owner) return;
      await controller.openReplay(trip);
      if (controller.state.authority !== owner) return;
      const target = el(controller.state.replay ? 'ops-replay-title' : 'ops-status');
      target.tabIndex = -1; target.focus({ preventScroll: true }); target.scrollIntoView({ block: 'center' });
    },
  };
}
