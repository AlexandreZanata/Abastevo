import { caseHeading, caseLabels, mountCases } from './alertcases.js';
import { mapTools } from './maptools.js';
import { type Authority } from './model.js';
import { missingReasons, OperationsController, type OperationsSource, type ReplayData, type OperationsState } from './operations.js';
import { count, dateTime, degreesToE7, distance, duration, moment, speed } from './format.js';
import { declarationText } from './delivery.js';

const DIARY: Record<string, string> = { TRIP_STARTED: 'Viagem iniciada', TRIP_PAUSE: 'Viagem pausada', TRIP_RESUME: 'Viagem retomada', TRIP_CANCEL: 'Viagem cancelada',
  TRIP_FINISHED: 'Viagem encerrada', NOTE: 'Anotação', STOP: 'Parada', ARRIVAL: 'Chegada', DEPARTURE: 'Saída' };
/** One diary line: the event's own name, and the person's words when there are any. */
export function diaryLine(event: { kind: string; occurredAt: string; summary: string }): string {
  const words = event.kind.startsWith('TRIP_') ? '' : declarationText(event) || event.summary.trim();
  return [moment(event.occurredAt), DIARY[event.kind] ?? 'Evento da viagem', words].filter(Boolean).join(' · ');
}
export function trackSummary(replay: ReplayData): string {
  if (replay.quality === 'INSUFFICIENT') return 'Dados insuficientes; exibindo somente o diário da viagem.';
  const travelled = 'Distância pelas posições: ' + (replay.distanceM === null ? 'não calculada' : distance(replay.distanceM));
  if (replay.rawExpired && replay.simplifiedLines.length) return 'Pontos brutos expirados; exibindo geometria simplificada e resumo. ' + travelled + '.';
  if (!replay.points.length && !replay.simplifiedLines.length) return 'Nenhuma posição disponível para esta viagem; exibindo somente o diário.';
  if (replay.omittedCount) {
    return `Viagem longa: ${count(replay.points.length)} de ${count(replay.points.length + replay.omittedCount)} posições exibidas. ` +
      `Um pico curto de velocidade ou uma passagem rápida pode não aparecer. ${travelled}.`;
  }
  return `${replay.points.length} ponto(s) carregado(s) · ${travelled}`;
}
const FENCE_EVENTS: Record<string, string> = { ENTER: 'entrada', EXIT: 'saída', DWELL: 'permanência' };
const FENCE_KINDS: Record<string, string> = { CIRCLE: 'Circular', POLYGON: 'Poligonal' };
export function alertLine(a: { kind: string; tripId: string; eventKind: string; observedAt: string; durationSeconds: number; thresholdSeconds: number }): string {
  const event = a.kind === 'GEOFENCE' && FENCE_EVENTS[a.eventKind] ? ` (${FENCE_EVENTS[a.eventKind]})` : '';
  return `${caseHeading(a.kind,a.tripId,event)} · observado em ${dateTime(a.observedAt)} · duração ${duration(a.durationSeconds)} (limite ${duration(a.thresholdSeconds)})`;
}

export function mountOperationsPanel(doc: Document, browser: Window, source: OperationsSource, sessionLost?: (message: string) => void): { select(authority?: Authority): void; clear(): void; locate(owner: Authority, asset: string): Promise<void>; showTrack(trip: string): Promise<void> } {
  const el = <T extends HTMLElement>(id: string): T => {
    const node = doc.getElementById(id);
    if (!node) throw new Error('Operations panel is incomplete');
    return node as T;
  };
  let pollTimer = 0;
  const controller = new OperationsController(source, render, sessionLost);
  const cases = mountCases(el('ops-alert-list'),browser,source.cases,()=>void controller.refresh(true),sessionLost);
  const tools = mapTools(doc, browser, controller);
  const txt = (tag: 'li' | 'p' | 'button', value: string): HTMLElement => { const n = doc.createElement(tag); n.textContent = value; return n; };

  const gaps = doc.createElement('section');
  gaps.hidden = true;
  gaps.setAttribute('aria-label', 'Viagens sem rastreamento');
  const controls = doc.createElement('div'); controls.className = 'state-actions';
  const gapStatus = txt('p', ''); gapStatus.setAttribute('role', 'status');
  const missing = doc.createElement('ul');
  let after = '', snapshot = 0;
  const loadMissing = tools.button(controls, 'Viagens sem rastreamento', () => void showMissing(''));
  const next = tools.button(controls, 'Próxima página', () => void showMissing(after));
  next.hidden = true;
  gaps.append(controls, gapStatus, missing);
  el('ops-alerts').append(gaps);

  function clearMissing() {
    next.hidden = true; loadMissing.disabled = false; after = ''; snapshot = 0;
    missing.replaceChildren(); gapStatus.textContent = '';
  }
  async function showMissing(cursor: string) {
    clearMissing();
    loadMissing.disabled = true; gapStatus.textContent = 'Consultando viagens em andamento…';
    try {
      const page = await controller.withoutTracking(cursor);
      if (!page) return;
      loadMissing.disabled = false;
      after = page.nextTripId; next.hidden = !after;
      snapshot = Date.now();
      gapStatus.textContent = page.items.length
        ? 'Consulta de ' + dateTime(new Date(snapshot).toISOString()) + ' · Viagens com localização esperada'
        : 'Nenhuma viagem sem rastreamento nesta consulta.';
      for (const item of page.items) {
        const row = txt('li', [item.assetLabel, item.unitLabel, 'Viagem ' + item.tripId.slice(-8)].filter(Boolean).join(' · '));
        row.append(txt('p', 'Sem rastreamento · ' + missingReasons[item.reason]));
        missing.append(row);
      }
    } catch {
      clearMissing(); gapStatus.textContent = 'Não foi possível consultar as viagens. Tente novamente.';
    }
  }

  // The status is read aloud when it is written, so the same text is not written again by a poll.
  function say(text: string) { if (el('ops-status').textContent !== text) el('ops-status').textContent = text; }

  function stopPolling(): void { browser.clearTimeout(pollTimer); pollTimer = 0; }
  function visible() { return !doc.hidden && el('ops-panel').getClientRects().length > 0; }
  function startPolling(): void {
    stopPolling();
    const schedule = () => {
      const timer = browser.setTimeout(async () => {
        const started = Date.now();
        if (visible()) await controller.poll();
        if (timer === pollTimer) scheduleAfter(started);
      }, delay);
      pollTimer = timer;
    };
    let delay = 3_000;
    const scheduleAfter = (started: number) => {
      const regular = Math.max(0, 3_000 - (Date.now() - started));
      delay = controller.nextPollDelay(regular);
      schedule();
    };
    schedule();
  }
  let wasVisible = false;
  function resume() {
    const active = visible() && controller.state.phase !== 'closed';
    if (active && !wasVisible) void controller.poll(true);
    wasVisible = active;
  }
  doc.addEventListener('visibilitychange',resume);

  function render(state: OperationsState): void {
    const root = el('ops-panel');
    root.hidden = state.phase === 'closed';
    gaps.hidden = !state.confirmed || !source.listWithoutTracking || !state.authority?.permissions?.includes('gps.location.read_live');
    if (gaps.hidden || snapshot && Date.now() - snapshot >= 60_000) clearMissing();
    cases.select(state.confirmed ? state.authority : null);
    tools.draw();
    // A refresh can move the selected vehicle out of the active filter.
    if (controller.state !== state) return;
    if (state.phase === 'closed') {
      stopPolling(); controller.activeAdapter().clear(el('ops-map-host'));
      for (const id of ['status','geofence-list','alert-list','replay-logbook','replay-title','replay-summary','replay-cursor-readout']) el('ops-' + id).replaceChildren();
      return;
    }
    root.setAttribute('aria-busy', String(state.phase === 'loading'));
    say(state.message);
    el('ops-toggle-view').textContent = state.viewMode === 'MAP' ? 'Ver como lista' : 'Ver no mapa';
    el<HTMLButtonElement>('ops-load').disabled = state.phase === 'loading';

    const alertList = el('ops-alert-list'); alertList.replaceChildren();
    // "Nothing active" is only said after the server answered.
    const pending = state.confirmed ? '' : state.phase === 'failed' ? 'Não foi possível confirmar agora.' : 'Aguardando a consulta ao servidor.';
    const can = (key: string): boolean => state.authority?.permissions?.includes(key) === true;
    el('ops-alerts').hidden = !can('gps.location.read_live') && !can('gps.geofence.manage');
    el('ops-geofences').hidden = !can('gps.geofence.manage');
    el('ops-route-plan').hidden = !can('route.plan.manage');
    const trips = new Map(state.liveItems.map(v => [v.tripId, v]));
    function linkTrip(row: HTMLElement, id: string) {
      const trip = trips.get(id);
      if (!trip) return;
      const label = [trip.assetLabel, trip.driverName].filter(Boolean).join(' · ') || 'Viagem ' + id.slice(-8);
      tools.button(row, 'Localizar ' + label, () => tools.locateTrip(id)).disabled = state.phase === 'loading';
    }
    if (state.alerts.length === 0) alertList.append(txt('li', pending || 'Nenhum alerta operacional ativo.'));
    for (const a of state.alerts) {
      const row = txt('li', alertLine(a));
      linkTrip(row, a.tripId);
      if (a.caseStatus) row.append(txt('p',caseLabels[a.caseStatus]));
      if (can('gps.geofence.manage') && source.cases) tools.button(row,'Atendimento',()=>cases.open(a.id));
      alertList.append(row);
    }

    const fenceList = el('ops-geofence-list'); fenceList.replaceChildren();
    if (state.geofences.length === 0) fenceList.append(txt('li', pending || 'Nenhuma cerca cadastrada.'));
    for (const g of state.geofences) {
      const row = txt('li', ''), actions = doc.createElement('div'); actions.className = 'state-actions';
      const title = doc.createElement('strong'); title.textContent = g.name;
      row.append(title, txt('p', [FENCE_KINDS[g.kind], g.enabled ? 'Ativa' : 'Inativa', g.radiusM ? g.radiusM + ' m' : '',
        g.onEnter ? 'Entrada' : '', g.onExit ? 'Saída' : '', g.dwell ? 'Permanência de ' + duration(g.dwell) : ''].filter(Boolean).join(' · ')), actions);
      tools.button(actions, 'Ver cerca no mapa', () => tools.focusFence(g));
      tools.button(actions, 'Editar cerca', () => tools.edit(g)).disabled = state.phase === 'loading';
      const action = g.enabled ? 'Pausar cerca' : 'Reativar cerca';
      tools.button(actions, action, () => {
        if (browser.confirm(action + ' “' + g.name + '”?')) void controller.toggleFence(browser.crypto.randomUUID(), g);
      }).disabled = state.phase === 'loading';
      fenceList.append(row);
    }
    for (const event of state.geofenceEvents) {
      const row = txt('li', [event.geofenceName, FENCE_EVENTS[event.eventKind] ?? 'Evento', moment(event.fixAt),
        event.lateSuppressed ? 'Recebido com atraso, sem alerta' : ''].filter(Boolean).join(' · '));
      row.className = 'ops-event';
      linkTrip(row, event.tripId);
      fenceList.append(row);
    }

    const replayCard = el('ops-replay-detail');
    replayCard.hidden = state.replay === null;
    if (!state.replay) {
      for (const id of ['logbook','title','summary','cursor-readout']) el('ops-replay-' + id).replaceChildren();
    }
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
      if (controller.state.phase !== 'closed' && controller.state.viewMode === 'MAP') tools.drawMap();
    });
  });
  const visibility = new ResizeObserver(() => {
    resume();
    if (controller.state.phase !== 'closed' && el('ops-panel').getClientRects().length) tools.drawMap();
  });
  visibility.observe(el('ops-panel'));
  el('ops-load').addEventListener('click', () => { void controller.refresh(false); });
  el('ops-toggle-view').addEventListener('click', () => { controller.toggleViewMode(); });
  el('ops-replay-cursor').addEventListener('input', () => { controller.setReplayCursor(Number(el<HTMLInputElement>('ops-replay-cursor').value) || 0); });
  // The same fence sent again keeps its id: a lost answer never creates it twice.
  let sent: { owner: Authority; content: string; id: string } | null = null;
  el('ops-geofence-form').addEventListener('submit', ev => {
    ev.preventDefault();
    const lat = degreesToE7(el<HTMLInputElement>('ops-fence-lat').value), lon = degreesToE7(el<HTMLInputElement>('ops-fence-lon').value);
    const poly=el<HTMLSelectElement>('ops-fence-kind').value==='POLYGON', points=tools.polygon();
    if (poly && !points) return;
    if (!poly && (!Number.isSafeInteger(lat) || !Number.isSafeInteger(lon))) { el<HTMLInputElement>('ops-fence-lat').focus(); return; }
    const events = tools.events(), owner = controller.state.authority;
    if (!events || !owner || controller.state.phase === 'loading') return;
    const editing = tools.editing();
    if (editing && !controller.state.geofences.some(g => g.id === editing.id && g.revision === editing.revision)) {
      say(controller.state.confirmed ? 'A cerca mudou. Abra a versão atual antes de editar.' :
        'Não foi possível conferir a cerca agora. O que você digitou foi mantido. Tente salvar de novo em instantes.');
      return;
    }
    const name=el<HTMLInputElement>('ops-fence-name').value.trim();
    const radius=Number(el<HTMLInputElement>('ops-fence-radius').value);
    const content=JSON.stringify([editing?.id,editing?.revision,name,poly ? points : [lat,lon,radius],events]);
    if (sent?.owner !== owner || sent.content !== content) sent = { owner, content, id: browser.crypto.randomUUID() };
    const save=poly ? controller.savePolygon(sent.id,name,points!,...events,editing) :
      controller.saveCircle(sent.id,name,lat,lon,radius,...events,editing);
    void save.then(() => {
      if (controller.state.authority !== owner || controller.state.phase !== 'ready') return;
      sent = null; tools.reset();
    });
  });
  return {
    select(authority?: Authority): void {
      wasVisible=false; controller.select(authority);
      if (controller.state.authority) { startPolling(); resume(); } else stopPolling();
    },
    clear(): void { stopPolling(); controller.clear(); },
    async locate(owner: Authority, asset: string) {
      if (owner !== controller.state.authority || !owner.permissions?.includes('gps.location.read_live')) return;
      controller.unfollow();
      tools.resetFilters();
      await controller.refresh();
      if (owner !== controller.state.authority || !controller.state.confirmed) return;
      const row = controller.state.liveItems.filter(v => v.assetId === asset).sort((a,b) => b.revision - a.revision)[0];
      if (row) await controller.openReplay(row.tripId);
      else el('ops-status').textContent = 'Sem posição deste veículo nas páginas consultadas. O motorista precisa iniciar a viagem e o rastreamento.';
    },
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
