import { AlertCases, caseLabels } from './alertcases.js';
import { validBoundary, validPoint, type Point } from './fieldops.js';
import { ApiError, type CompanyTransport } from './api.js';
import { type Authority, record, isUuid, may } from './model.js';
import { CanvasPanelMapAdapter, ListFallbackMapAdapter, type MapGeofenceShape, type MapLiveMarker, type PanelMapPort, type PanelMapScene } from './mapport.js';

function opsErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.kind === 'limited' || err.retryAfter > 0) return 'Consultas temporariamente limitadas. Aguarde a próxima atualização.';
    if (err.code === 'ROUTE_POINT_LIMIT') return 'Limite de pontos excedido (máximo de 100 paradas intermediárias).';
    if (err.code === 'GEOFENCE_INVALID_GEOMETRY') return 'Geometria de cerca geográfica inválida.';
    if (err.code === 'CONFLICT') return 'O registro foi alterado por outra operação. Atualize e tente novamente.';
    if (err.code === 'FRESH_AUTH_REQUIRED') return 'Confirmação recente de acesso necessária para esta alteração.';
    return 'Não foi possível concluir a operação solicitada.';
  }
  return err instanceof Error ? err.message : 'Falha na operação solicitada.';
}

export interface LiveItem {
  assetId?: string;
  source?: 'PHONE' | 'VEHICLE_GPS';
  tripId: string;
  sessionId: string;
  sessionState: string;
  tripState: string;
  statusNote: string;
  unitId: string;
  unitName: string;
  assetLabel: string;
  driverName: string;
  freshness: 'CURRENT' | 'STALE' | 'NO_SIGNAL';
  latE7: number | null;
  lonE7: number | null;
  accuracyM: number | null;
  speedCmS?: number | null;
  bearingDeg?: number | null;
  coarse: boolean;
  collectedAt: string | null;
  receivedAt: string | null;
  lastCommunicationAt: string | null;
  revision: number;
}

export interface AlertItem {
  caseStatus?: keyof typeof caseLabels;
  id: string;
  kind: string;
  tripId: string;
  geofenceId: string;
  eventKind: string;
  anchorAt: string;
  observedAt: string;
  durationSeconds: number;
  thresholdSeconds: number;
}

export interface ReplayPointItem {
  collectedAt: string;
  receivedAt: string;
  latE7: number;
  lonE7: number;
  accuracyM: number;
  speedCmS: number | null;
  coarse: boolean;
}

export interface ReplayData {
  replayRevision?: number;
  metadataRevision?: string;
  tripId: string;
  tripState: string;
  rawExpired: boolean;
  trimmedCount: number;
  // Points of a very long trip that the server left out of this answer.
  omittedCount?: number;
  quality: string;
  distanceM: number | null;
  points: ReplayPointItem[];
  interruptions?: string[];
  simplifiedLines: Array<Array<{ latE7: number; lonE7: number }>>;
  gaps: Array<{ from: string; to: string; reason: string; detectedBy: string }>;
  logbook: Array<{ kind: string; occurredAt: string; summary: string }>;
}

import {validSchedule,type Delivery,type Truck,type Restriction} from './delivery.js';
export interface RouteWaypoint {
  delivery?:Delivery; truck?:Truck; restriction?:Restriction;
  sequence:number; label:string; source:string; lat_e7:number; lon_e7:number;
  note?:string; station_id?:string; place_id?:string;
}
export type Options = Record<'avoid_toll'|'avoid_motorway'|'avoid_unpaved'|'avoid_ferry',boolean>;
export interface Itinerary {
  ownerId: string; ownerKind: 'TRIP'|'MISSION'; revision: number|null;
  waypoints: RouteWaypoint[]; options: Options; heavyAssetNotice: boolean; plannedDistanceM: number|null;
}
export interface RoutePlanData extends Itinerary {
  inheritedBy?:string;
  id?:string;
  createdAt?:string;
  revision: number;
  plannedDistanceSource: 'MANUAL'|'ENGINE'|null;
}
export function validStops(points: RouteWaypoint[]) {
  return points.length>=2 && points.length<=102 &&
    validSchedule(points) &&
    points.every(p=>p && typeof p.label==='string' && p.label.trim() && [...p.label.trim()].length<=160 &&
      validPoint({latE7:p.lat_e7,lonE7:p.lon_e7}) &&
      (!p.note || typeof p.note==='string' && [...p.note].length<=280) &&
      (p.source==='COORDINATES' || p.source==='OFFLINE_MAP_SEARCH' ||
        p.source==='STATION_CATALOG' && isUuid(p.station_id) || p.source==='ORGANIZATION_PLACE' && isUuid(p.place_id)));
}
function parsePlan(raw:unknown,ownerKind:Itinerary['ownerKind'],ownerId:string):RoutePlanData {
  const p=record(raw), o=record(p.options), src=p.planned_distance_source??null;
  const waypoints=p.waypoints as RouteWaypoint[];
  if (p.owner_id!==ownerId || p.owner_kind!==ownerKind || !Number.isSafeInteger(p.revision) || Number(p.revision)<1 ||
      !Array.isArray(waypoints) || !validStops(waypoints) || waypoints.some((v,i)=>v.sequence!==i+1) ||
      typeof p.heavy_asset_notice!=='boolean' || typeof o.avoid_toll!=='boolean' || typeof o.avoid_ferry!=='boolean' ||
      typeof o.avoid_motorway!=='boolean' || typeof o.avoid_unpaved!=='boolean' ||
      (p.planned_distance_m==null ? src!==null : src!=='MANUAL' && src!=='ENGINE' || !measurement(p.planned_distance_m,100_000_000)))
    throw new ApiError('unavailable');
  return {id:isUuid(p.id)?p.id:undefined,createdAt:typeof p.created_at==='string'?p.created_at:undefined,ownerKind,ownerId,waypoints,revision:Number(p.revision),options:{avoid_toll:o.avoid_toll,
    avoid_ferry:o.avoid_ferry,avoid_motorway:o.avoid_motorway,avoid_unpaved:o.avoid_unpaved},
    plannedDistanceM:asNum(p.planned_distance_m),plannedDistanceSource:src as RoutePlanData['plannedDistanceSource'],
    heavyAssetNotice:p.heavy_asset_notice};
}

interface FenceEvent {
  id: string;
  tripId: string;
  geofenceName: string;
  eventKind: string;
  fixAt: string;
  detectedAt: string;
  lateSuppressed: boolean;
}

interface AlertWindow {
  alerts: AlertItem[];
  alertRevision?: string;
}
interface AlertQuery {
  previous?: AlertWindow;
  skipAlerts?: boolean;
}
interface PositionQuery extends AlertQuery {
  after?: string;
  watch?: LiveItem[];
}
interface PositionPage extends AlertWindow {
  items: LiveItem[];
  maxRevision: number;
  nextTripId?: string;
  removed?: string[];
}
export const missingReasons = {
  NOT_STARTED: 'Gravação não iniciada', PERMISSION_DENIED: 'Permissão de localização negada',
  NOTIFICATION_BLOCKED: 'Notificação bloqueada', TRIP_PAUSED: 'Gravação pausada durante a viagem',
  LONG_STATIONARY: 'Pausa automática por imobilidade', PERMISSION_REVOKED: 'Permissão de localização retirada',
  PROCESS_STOPPED: 'Aplicativo interrompido', DEVICE_RESTARTED: 'Dispositivo reiniciado',
  STOPPED_BY_DRIVER: 'Gravação parada pelo motorista', OWNER_CHANGED: 'Responsável alterado',
  DEVICE_REVOKED: 'Dispositivo desvinculado', MEMBERSHIP_ENDED: 'Vínculo encerrado',
};
interface WithoutTrackingPage {
  items: { tripId: string; assetLabel: string; unitLabel: string; reason: keyof typeof missingReasons }[];
  nextTripId: string;
}

export interface OperationsSource {
  listWithoutTracking?(org: string, after: string, signal?: AbortSignal): Promise<WithoutTrackingPage>;
  cases?: AlertCases;
  readLive?(orgId: string, tripId: string): Promise<LiveItem>;
  listLive(orgId: string, sinceRevision: number, query?: PositionQuery): Promise<PositionPage>;
  readReplay(orgId: string, tripId: string, previous?: ReplayData, signal?: AbortSignal): Promise<ReplayData>;
  listGeofences(orgId: string, query?: AlertQuery): Promise<AlertWindow & { geofences: MapGeofenceShape[]; events: FenceEvent[] }>;
  createGeofence(orgId: string, payload: Record<string, unknown>): Promise<void>;
  changeGeofence(orgId: string, id: string, payload: Record<string, unknown>): Promise<void>;
  readRoutePlan(orgId: string, ownerKind: 'MISSION' | 'TRIP', ownerId: string): Promise<{ plan: RoutePlanData | null; missionId?:string }>;
  saveRoutePlan(orgId: string, payload: Record<string, unknown>): Promise<{ plan: RoutePlanData }>;
}

export interface OperationsState {
  phase: 'closed' | 'idle' | 'loading' | 'ready' | 'failed';
  message: string;
  authority: Authority | null;
  viewMode: 'MAP' | 'LIST';
  liveItems: LiveItem[];
  alerts: AlertItem[];
  alertRevision?: string;
  geofences: MapGeofenceShape[];
  geofenceEvents: FenceEvent[];
  selectedTripId: string;
  replay: ReplayData | null;
  replayCursorIndex: number;
  reviewing?: boolean;
  routePlan: RoutePlanData | null;
  maxRevision: number;
  updated?: number;
  partial?: boolean;
  // True only after the server answered the current company and scope.
  confirmed: boolean;
}

function asNum(v: unknown): number | null { return typeof v === 'number' && Number.isFinite(v) ? v : null; }
function asStr(v: unknown): string { return typeof v === 'string' ? v : ''; }
function measurement(value: unknown, max: number): number | null {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 && value <= max ? value : null;
}

// Go sends UTC RFC3339Nano. Date.parse alone truncates sub-millisecond fixes.
function elapsedMs(end: string, start: string): number {
  const tail = (s: string) => Number((/\.(\d{4,9})Z$/.exec(s)?.[1] ?? '').slice(3).padEnd(6, '0'));
  return Date.parse(end) - Date.parse(start) + (tail(end) - tail(start)) / 1e6;
}

function sameScope(a: LiveItem, b: LiveItem): boolean {
  return a.tripId === b.tripId && a.sessionId === b.sessionId && a.assetId === b.assetId && a.unitId === b.unitId;
}

// A newer revision can acknowledge a delayed batch. Preserve only a fix that
// remains visible at the same precision in this response and this session.
function latestFix(previous: LiveItem | undefined, item: LiveItem): LiveItem {
  if (!previous || !item.sessionId || !sameScope(previous, item) || previous.coarse !== item.coarse ||
      previous.latE7 == null || item.latE7 == null || !previous.collectedAt || !item.collectedAt ||
      !(elapsedMs(item.collectedAt, previous.collectedAt) < 0)) return item;
  return { ...item, source: previous.source, latE7: previous.latE7, lonE7: previous.lonE7, accuracyM: previous.accuracyM,
    collectedAt: previous.collectedAt, receivedAt: previous.receivedAt,
    speedCmS: previous.speedCmS, bearingDeg: previous.bearingDeg,
    freshness: item.freshness === 'CURRENT' || previous.freshness === 'NO_SIGNAL' ? previous.freshness : item.freshness };
}

function liveMotion(item: LiveItem) {
  const active = item.freshness === 'CURRENT' && item.sessionState === 'RECORDING' && item.tripState === 'IN_PROGRESS' &&
    !item.coarse && measurement(item.accuracyM, 50) !== null && item.latE7 != null && item.lonE7 != null &&
    item.collectedAt && Number.isFinite(Date.parse(item.collectedAt));
  return { speedCmS: active ? item.speedCmS ?? null : null, bearingDeg: active ? item.bearingDeg ?? null : null };
}

function degree(value: unknown, max: number): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || Math.abs(value) > max * 1e7) throw new ApiError('unavailable');
  return value;
}
function parseLiveItem(row:unknown, sinceRevision: number): LiveItem {
  const r = record(row);
  const fr = asStr(r.freshness);
  if (!isUuid(r.trip_id) || !Number.isSafeInteger(r.revision) || Number(r.revision) <= sinceRevision ||
     (r.lat_e7 == null) !== (r.lon_e7 == null)) throw new ApiError('unavailable');
  const source: LiveItem['source'] = r.source === 'VEHICLE_GPS' || r.source === 'PHONE' ? r.source : undefined;
  return {
    assetId: isUuid(r.asset_id) ? r.asset_id : undefined, tripId: asStr(r.trip_id), sessionId: asStr(r.session_id), sessionState: asStr(r.session_state),
    tripState: asStr(r.trip_state), unitId: asStr(r.unit_id),
    statusNote: r.session_state === 'SUSPENDED' && r.trip_state === 'IN_PROGRESS' ? 'rastreamento suspenso' : asStr(r.status_note),
    unitName: asStr(r.unit_name), assetLabel: asStr(r.asset_label), driverName: asStr(r.driver_name),
    freshness: (fr === 'CURRENT' || fr === 'STALE' ? fr : 'NO_SIGNAL') as LiveItem['freshness'],
    source, latE7: r.lat_e7 == null ? null : degree(r.lat_e7, 90), lonE7: r.lon_e7 == null ? null : degree(r.lon_e7, 180), accuracyM: measurement(r.accuracy_m, 10_000),
    speedCmS: measurement(r.speed_cm_s, 100_000), bearingDeg: measurement(r.bearing_deg, 359), coarse: r.coarse === true,
    collectedAt: typeof r.collected_at === 'string' ? r.collected_at : null,
    receivedAt: typeof r.received_at === 'string' ? r.received_at : null,
    lastCommunicationAt: typeof r.last_communication_at === 'string' ? r.last_communication_at : null,
    revision: asNum(r.revision) ?? 0,
  };
}


function alertQuery(query: AlertQuery) {
  if (query.skipAlerts) return { skip_alerts: true };
  const previous = query.previous;
  return previous?.alertRevision ? {
    alert_revision: previous.alertRevision, known_alert_ids: previous.alerts.map(a => a.id),
  } : {};
}
function parseAlerts(raw: Record<string,unknown>, query: AlertQuery): AlertWindow {
  if (query.skipAlerts) return { alerts: [] };
  const previous = query.previous;
  const alertRevision = asStr(raw.alert_revision);
  if (alertRevision && !/^[a-f0-9]{64}$/.test(alertRevision)) throw new ApiError('unavailable');
  if (raw.alerts_unchanged === true) {
    if (!previous || !alertRevision || alertRevision !== previous.alertRevision) throw new ApiError('unavailable');
    return { alerts: previous.alerts, alertRevision };
  }
  const alerts = (Array.isArray(raw.alerts) ? raw.alerts : []).map(row => {
    const r = record(row);
    return {
      id: asStr(r.id), kind: asStr(r.kind), tripId: asStr(r.trip_id), geofenceId: asStr(r.geofence_id),
      eventKind: asStr(r.event_kind), anchorAt: asStr(r.anchor_at), observedAt: asStr(r.observed_at),
      durationSeconds: asNum(r.duration_seconds) ?? 0, thresholdSeconds: asNum(r.threshold_seconds) ?? 0,
    };
  });
  if (!alertRevision) return { alerts };
  const ids = raw.alert_ids;
  if (!Array.isArray(ids) || ids.length > 100 || !ids.every(isUuid) || new Set(ids).size !== ids.length) throw new ApiError('unavailable');
  const entries = new Map([...(previous?.alerts ?? []), ...alerts].map(alert => [alert.id,alert]));
  return { alertRevision, alerts: ids.map(id => {
    const item = entries.get(id);
    if (!item) throw new ApiError('unavailable');
    const status = record(raw.case_statuses)[id] ?? 'OPEN';
    if (typeof status !== 'string' || !Object.hasOwn(caseLabels,status)) throw new ApiError('unavailable');
    return { ...item, caseStatus:status as keyof typeof caseLabels };
  }) };
}

// Keep sub-millisecond fixes distinct. A later delivery for the same
// instant supersedes the earlier value. Ordered appends avoid a full sort.
function mergeReplay(previous: ReplayPointItem[], incoming: ReplayPointItem[]): ReplayPointItem[] {
  if (!incoming.length) return previous;
  if (!previous.length) return incoming;
  if (elapsedMs(incoming[0].collectedAt, previous[previous.length-1].collectedAt)>0) return previous.concat(incoming);
  const result: ReplayPointItem[] = [];
  let index = 0;
  for (const point of incoming) {
    while (index < previous.length && elapsedMs(previous[index].collectedAt, point.collectedAt)<0) result.push(previous[index++]);
    if (index < previous.length && elapsedMs(previous[index].collectedAt, point.collectedAt)===0) index++;
    result.push(point);
  }
  return result.concat(previous.slice(index));
}

export class OperationsApi implements OperationsSource {
  readonly cases: AlertCases;
  constructor(private readonly api: CompanyTransport) { this.cases = new AlertCases(api); }

  async readLive(orgId: string, tripId: string) {
    const item = parseLiveItem(await this.api.privatePost(`/v1/orgs/${orgId}/trips/${tripId}/location/live/read`, {}),0);
    if (item.tripId !== tripId) throw new ApiError('unavailable');
    return item;
  }

  async listWithoutTracking(org: string, after: string, signal?: AbortSignal): Promise<WithoutTrackingPage> {
    if (after && !isUuid(after)) throw new ApiError('unavailable');
    const raw = record(await this.api.privatePost(`/v1/orgs/${org}/tracking/live/list`, {
      without_tracking: true, page_after: after, limit: 20, skip_alerts: true,
    }, signal));
    if (!Array.isArray(raw.items) || raw.items.length > 20) throw new ApiError('unavailable');
    let previous = after;
    const items = raw.items.map(value => {
      const row = record(value);
      if (Object.keys(row).length !== 4 || !isUuid(row.trip_id) || row.trip_id <= previous ||
          typeof row.asset_label !== 'string' || typeof row.unit_label !== 'string' ||
          typeof row.reason !== 'string' || !Object.hasOwn(missingReasons, row.reason)) throw new ApiError('unavailable');
      previous = row.trip_id;
      return { tripId: row.trip_id, assetLabel: row.asset_label, unitLabel: row.unit_label, reason: row.reason as keyof typeof missingReasons };
    });
    const next = raw.next_trip_id;
    if (next !== '' && (!items.length || next !== previous)) throw new ApiError('unavailable');
    return { items, nextTripId: next };
  }

  async listLive(orgId: string, sinceRevision: number, query: PositionQuery = {}): Promise<PositionPage> {
    const watch = query.watch?.map(item => ({ trip_id:item.tripId, revision:item.revision }));
    const raw = record(await this.api.privatePost(`/v1/orgs/${orgId}/tracking/live/list`, {
      since_revision: sinceRevision, limit: 100, ...alertQuery(query),
      ...(watch ? { watch } : query.after !== undefined ? { page_after:query.after } : {}),
    }));
    if (!Array.isArray(raw.items) || raw.items.length > 100 || !Number.isSafeInteger(raw.max_revision)) throw new ApiError('unavailable');
    const items = raw.items.map(row => parseLiveItem(row,watch ? 0 : sinceRevision));
    const removed = raw.removed_trip_ids ?? [];
    if (!Array.isArray(removed) || !removed.every(isUuid)) throw new ApiError('unavailable');
    const keys = [...items.map(i=>i.tripId), ...removed];
    const known = new Set(watch?.map(i=>i.trip_id));
    if (new Set(keys).size !== keys.length || watch && keys.some(id=>!known.has(id))) throw new ApiError('unavailable');
    const next = raw.next_trip_id;
    if (next !== undefined && next !== '' && (!isUuid(next) || query.after && next <= query.after)) throw new ApiError('unavailable');
    return { items, removed, nextTripId: typeof next === 'string' ? next : undefined,
      ...parseAlerts(raw,query), maxRevision: Number(raw.max_revision) };
  }

  async readReplay(orgId: string, tripId: string, previous?: ReplayData, signal?: AbortSignal): Promise<ReplayData> {
    const base = previous?.tripId === tripId && !previous.rawExpired ? previous.replayRevision : 0;
    const raw = record(await this.api.privatePost(`/v1/orgs/${orgId}/trips/${tripId}/track/replay`,
      base ? { since_revision:base, metadata_revision:previous?.metadataRevision } : {}, signal));
    signal?.throwIfAborted();
    if (raw.trip_id !== tripId) throw new ApiError('unavailable');
    const delta = raw.base_revision !== undefined && raw.base_revision !== 0;
    const replayRevision = measurement(raw.replay_revision, Number.MAX_SAFE_INTEGER) ?? 0;
    const metadataRevision = asStr(raw.metadata_revision);
    if (delta && (!previous || !base || raw.base_revision !== base || replayRevision < base ||
        !Array.isArray(raw.points) || raw.metadata_unchanged === true && previous.metadataRevision !== metadataRevision)) {
      if (base) return this.readReplay(orgId,tripId,undefined,signal);
      throw new ApiError('unavailable');
    }
    // An active trip can already have a track before its summary exists.
    const sm = record(raw.summary);
    const allowed = sm.quality !== 'INSUFFICIENT';
    const points = (allowed && !raw.raw_expired && Array.isArray(raw.points) ? raw.points : []).map(pt => {
      const p = record(pt);
      return {
        collectedAt: asStr(p.collected_at), receivedAt: asStr(p.received_at),
        latE7: degree(p.lat_e7, 90), lonE7: degree(p.lon_e7, 180),
        accuracyM: measurement(p.accuracy_m,10_000) ?? NaN, speedCmS: measurement(p.speed_cm_s, 100_000), coarse: p.coarse === true,
      };
    }).sort((a, b) => elapsedMs(a.collectedAt, b.collectedAt));
    const merged = delta && previous && allowed && !raw.raw_expired ? mergeReplay(previous.points,points) : points;
    // An update answers only for its own points, so the earlier omissions stay.
    const omittedCount = (measurement(raw.omitted_count, Number.MAX_SAFE_INTEGER) ?? 0) + (delta && previous?.omittedCount || 0);
    if (delta && previous && raw.metadata_unchanged === true && allowed && !raw.raw_expired) {
      return { ...previous, replayRevision, omittedCount, points:merged };
    }
    const transitions = record(raw.session).transitions;
    const interruptions = (Array.isArray(transitions) ? transitions : []).map(record)
      .filter(t => t.state === 'SUSPENDED' || t.state === 'INTERRUPTED').map(t => asStr(t.occurred_at));
    const lines = (allowed && Array.isArray(raw.simplified_lines) ? raw.simplified_lines : []).map(part =>
      (Array.isArray(part) ? part : []).map(xy => ({ latE7: degree(xy?.[0], 90), lonE7: degree(xy?.[1], 180) })),
    );
    const gaps = (Array.isArray(raw.gaps) ? raw.gaps : []).map(g => {
      const r = record(g);
      return { from: asStr(r.from), to: asStr(r.to), reason: asStr(r.reason), detectedBy: asStr(r.detected_by) };
    });
    const logbook = (Array.isArray(raw.logbook) ? raw.logbook : []).map(l => {
      const r = record(l);
      return { kind: asStr(r.kind), occurredAt: asStr(r.occurred_at), summary: asStr(r.summary) };
    });
    return {
      tripId: asStr(raw.trip_id), tripState: asStr(raw.trip_state),
      rawExpired: raw.raw_expired === true, trimmedCount: asNum(raw.trimmed_count) ?? 0,
      omittedCount,
      quality: asStr(sm.quality), distanceM: asNum(sm.distance_m),
      replayRevision, metadataRevision, points:merged, interruptions, simplifiedLines: lines, gaps, logbook,
    };
  }

  async listGeofences(orgId: string, query: AlertQuery = {}) {
    const raw = record(await this.api.privatePost(`/v1/orgs/${orgId}/tracking/geofences/list`, alertQuery(query)));
    const geofences: MapGeofenceShape[] = (Array.isArray(raw.geofences) ? raw.geofences : []).map(item => {
      const r = record(item);
      if (!isUuid(r.id) || !Number.isSafeInteger(r.revision) || !Array.isArray(r.recipients) || !r.recipients.every(isUuid) ||
          typeof r.on_enter !== 'boolean' || typeof r.on_exit !== 'boolean' || typeof r.enabled !== 'boolean' ||
          !Number.isSafeInteger(r.dwell_seconds) || r.unit_id != null && !isUuid(r.unit_id) ||
          (r.kind !== 'POLYGON' && r.kind !== 'CIRCLE')) throw new ApiError('unavailable');
      return {
        revision: Number(r.revision), unitId: asStr(r.unit_id), onEnter: r.on_enter, onExit: r.on_exit, dwell: Number(r.dwell_seconds), recipients: r.recipients,
        id: r.id, name: asStr(r.name), kind: r.kind === 'POLYGON' ? 'POLYGON' : 'CIRCLE',
        centerLatE7: asNum(r.center_lat_e7), centerLonE7: asNum(r.center_lon_e7), radiusM: asNum(r.radius_m),
        vertices: (Array.isArray(r.vertices) ? r.vertices : []).map(v => ({ latE7: degree(record(v).lat_e7, 90), lonE7: degree(record(v).lon_e7, 180) })),
        enabled: r.enabled === true,
      };
    });
    const events = (Array.isArray(raw.events) ? raw.events : []).map(item => {
      const r = record(item);
      return {
        id: asStr(r.id), tripId: isUuid(r.trip_id) ? r.trip_id : '', geofenceName: asStr(r.geofence_name), eventKind: asStr(r.event_kind),
        fixAt: asStr(r.fix_at), detectedAt: asStr(r.detected_at), lateSuppressed: r.late_suppressed === true,
      };
    });
    return { geofences, events, ...parseAlerts(raw,query) };
  }

  async createGeofence(orgId: string, payload: Record<string, unknown>): Promise<void> {
    await this.api.privatePost(`/v1/orgs/${orgId}/tracking/geofences/create`, payload);
  }

  async changeGeofence(orgId: string, id: string, payload: Record<string, unknown>): Promise<void> {
    if (!isUuid(id)) throw new ApiError('denied');
    const raw = await this.api.privatePost(`/v1/orgs/${orgId}/tracking/geofences/${id}/change`, payload);
    const fence = record(raw.geofence);
    if (fence.id !== id || fence.enabled !== payload.enabled || fence.revision !== Number(payload.revision) + 1) throw new ApiError('unavailable');
  }

  async readRoutePlan(orgId: string, ownerKind: 'MISSION' | 'TRIP', ownerId: string): Promise<{ plan: RoutePlanData | null; missionId?:string }> {
    const raw = record(await this.api.privatePost(`/v1/orgs/${orgId}/routes/plans/read`, { owner_kind: ownerKind, owner_id: ownerId }));
    if (raw.owner_kind!==ownerKind || raw.owner_id!==ownerId || !('plan' in raw)) throw new ApiError('unavailable');
    if (raw.linked_mission_id!==undefined) {
      if (ownerKind!=='TRIP'||raw.plan!==null||!isUuid(raw.linked_mission_id)) throw new ApiError('unavailable');
      return {plan:null,missionId:raw.linked_mission_id};
    }
    return {plan:raw.plan===null ? null : parsePlan(raw.plan,ownerKind,ownerId)};
  }

  async saveRoutePlan(orgId:string, payload:Record<string,unknown>) {
    const raw=record(await this.api.privatePost(`/v1/orgs/${orgId}/routes/plans/save`,payload));
    const plan=parsePlan(raw.plan,payload.owner_kind as Itinerary['ownerKind'],String(payload.owner_id));
    if (plan.revision!==Number(payload.revision??0)+1) throw new ApiError('unavailable');
    return {plan};
  }
}

// A server deadline is a floor. Jitter applies only after a failure and
// spreads clients across an increasing window capped at one minute.
export function reconnectDelay(attempt:number, retryAfter:number, random = Math.random()): number {
  const window = Math.min(30_000, 3_000 * (2 ** Math.min(4, Math.max(0, attempt-1))));
  return Math.max(window, retryAfter * 1000) + Math.floor(window * random);
}

export class OperationsController {
  state: OperationsState = {
    phase: 'closed', message: '', authority: null, viewMode: 'MAP',
    liveItems: [], alerts: [], geofences: [], geofenceEvents: [],
    selectedTripId: '', replay: null, replayCursorIndex: 0, routePlan: null, maxRevision: 0, confirmed: false,
  };
  private generation = 0;
  private replayRequest?: AbortController;
  private missingRequest?: AbortController;

  // A separate, audited snapshot. It never creates a map marker or changes the live cursor.
  async withoutTracking(after: string): Promise<WithoutTrackingPage | undefined> {
    const owner = this.state.authority;
    if (!owner?.permissions?.includes('gps.location.read_live') || !this.state.confirmed || !this.source.listWithoutTracking) return;
    this.missingRequest?.abort();
    const request = this.missingRequest = new AbortController();
    try {
      const result = await this.source.listWithoutTracking(owner.organization.id, after, request.signal);
      if (this.state.authority === owner && !request.signal.aborted && this.state.confirmed) return result;
    } catch (err) {
      if (request.signal.aborted || this.state.authority !== owner) return;
      if (err instanceof ApiError && ['denied', 'unauthenticated', 'fresh'].includes(err.kind)) {
        this.generation++; this.polling = false;
        this.#failed(err); this.onRender(this.state);
      } else throw err;
    }
  }
  private polling = false;
  private pages = 1;
  private snapshotAt = 0;
  private retryAt = 0;
  private limitedUntil = 0; // The part of the wait that the server asked for.
  private attempts = 0;
  private nextTripId?: string;
  nextPollDelay(regular = 3_000) {
    const remaining = Math.max(this.retryAt, this.limitedUntil) - Date.now();
    return remaining > 0 ? remaining : regular;
  }
  private paused = false;
  /** The server refused this person: nothing is asked again until the company is chosen anew. */
  get refused() { return this.paused; }
  private mapAdapter: PanelMapPort;
  private readonly fallbackAdapter = new ListFallbackMapAdapter();

  private readReplay(org: string, trip: string, previous?: ReplayData) {
    this.replayRequest?.abort();
    this.replayRequest = new AbortController();
    return this.source.readReplay(org, trip, previous, this.replayRequest.signal);
  }

  constructor(
    private readonly source: OperationsSource,
    private readonly onRender: (s: OperationsState) => void,
    private readonly sessionLost?: (message: string) => void,
    initialAdapter: PanelMapPort = new CanvasPanelMapAdapter(),
  ) {
    this.mapAdapter = initialAdapter;
  }

  setMapAdapter(adapter: PanelMapPort): void {
    this.mapAdapter = adapter;
    this.state.viewMode = adapter.mode === 'LIST' ? 'LIST' : 'MAP';
    this.onRender(this.state);
  }

  activeAdapter(): PanelMapPort {
    return this.state.viewMode === 'LIST' ? this.fallbackAdapter : this.mapAdapter;
  }

  scene(): PanelMapScene {
    const markers: MapLiveMarker[] = this.state.liveItems.map(it => ({
      tripId: it.tripId, source: it.source,
      ...liveMotion(it),
      label: this.state.viewMode === 'LIST' ? [it.assetLabel, it.driverName, it.unitName].filter(Boolean).join(' · ') : it.assetLabel || it.driverName || it.tripId.slice(0, 8),
      freshness: it.freshness,
      coarse: it.coarse,
      latE7: it.latE7,
      lonE7: it.lonE7,
      accuracyM: it.accuracyM,
      collectedAt: it.collectedAt,
      lastCommunicationAt: it.lastCommunicationAt,
      statusNote: it.statusNote || null,
    }));
    const trackParts: PanelMapScene['trackParts'] = [];
    let cursorPoint: PanelMapScene['cursorPoint'] = null;
    if (this.state.replay) {
      if (this.state.replay.points.length > 0 && this.state.replay.quality !== 'INSUFFICIENT') {
        // A live session may still lack processed gaps. Split on pauses and
        // intervals above the BR-GPS-024 limit as well as reported gaps.
        let segment: ReplayPointItem[] = [];
        const breaks = this.state.replay.gaps.map(g => [Date.parse(g.from), Date.parse(g.to)]);
        for (const at of this.state.replay.interruptions ?? []) breaks.push([Date.parse(at), Date.parse(at)]);
        breaks.sort((a, b) => a[0] - b[0]);
        let index = 0;
        for (const p of this.state.replay.points) {
          const prev = segment.at(-1);
          const interval = prev ? elapsedMs(p.collectedAt, prev.collectedAt) : 0;
          while (prev && index < breaks.length && breaks[index][1] <= Date.parse(prev.collectedAt)) index++;
          if (prev && (p.coarse !== prev.coarse || !(interval > 0 && interval <= 180_000) ||
              index < breaks.length && breaks[index][0] < Date.parse(p.collectedAt))) {
            trackParts.push({ points: segment, dashed: prev.coarse }); segment = [];
          }
          segment.push(p);
        }
        if (segment.length) trackParts.push({ points: segment, dashed: segment[0].coarse });
        const pt = this.state.replay.points[Math.min(this.state.replayCursorIndex, this.state.replay.points.length - 1)];
        if (pt) cursorPoint = { latE7: pt.latE7, lonE7: pt.lonE7, coarse:pt.coarse, accuracyM:pt.accuracyM };
      } else if (this.state.replay.simplifiedLines.length > 0 && this.state.replay.quality !== 'INSUFFICIENT') {
        for (const part of this.state.replay.simplifiedLines) trackParts.push({ points: part, dashed: true });
      }
    }
    return {
      markers, canReplay: may(this.state.authority, 'gps.track.read'),
      geofences: this.state.geofences,
      trackParts,
      selectedTripId: this.state.selectedTripId,
      cursorPoint,
    };
  }

  select(authority?: Authority): void {
    this.missingRequest?.abort();
    this.replayRequest?.abort();
    this.generation++; this.polling = false; this.pages = 1;
    this.snapshotAt = this.retryAt = this.limitedUntil = this.attempts = 0; this.paused = false; this.nextTripId = undefined;
    if (!authority || authority.organization.dataMode === 'PILOT') { this.clear(); return; }
    const perms = authority.permissions ?? [];
    const allowed = perms.includes('gps.location.read_live') || may(authority, 'gps.track.read') || perms.includes('gps.geofence.manage') || perms.includes('route.plan.manage');
    if (!allowed) { this.clear(); return; }
    this.state = { ...this.state, phase: 'idle', updated: undefined, alertRevision: undefined, partial: false, authority, message: 'Selecione atualizar para carregar a operação ao vivo.', liveItems: [], alerts: [], geofences: [], geofenceEvents: [], selectedTripId: '', replay: null, routePlan: null, maxRevision: 0, confirmed: false };
    this.onRender(this.state);
  }

  clear(): void {
    this.missingRequest?.abort();
    this.replayRequest?.abort();
    this.generation++; this.polling = false;
    this.state = { phase: 'closed', message: '', authority: null, viewMode: 'MAP', liveItems: [], alerts: [], geofences: [], geofenceEvents: [], selectedTripId: '', replay: null, replayCursorIndex: 0, routePlan: null, maxRevision: 0, confirmed: false };
    this.onRender(this.state);
  }

  toggleViewMode(): void {
    this.state = { ...this.state, viewMode: this.state.viewMode === 'MAP' ? 'LIST' : 'MAP' };
    this.onRender(this.state);
  }

  async more() {
    if (!this.state.partial || this.polling || this.state.phase === 'loading') return;
    this.pages++; await this.refresh(false,false,!!this.nextTripId);
  }

  // Never treat a delta as a full roster. The full pass reconciles expired
  // rows, age transitions and access even when the revision does not change.
  async poll(reconcile = false) {
    const s = this.state;
    if (this.paused || !s.authority) return;
    const live = s.authority.permissions?.includes('gps.location.read_live');
    const due = reconcile || Date.now() - this.snapshotAt >= 15_000;
    if (!live && (!due || !s.replay || !may(s.authority, 'gps.track.read'))) return;
    const changes = !due && s.confirmed;
    if (changes && (s.viewMode !== 'MAP' || s.partial && this.nextTripId === undefined &&
        (!this.source.readLive || !s.liveItems.some(item => item.tripId === s.selectedTripId)))) return;
    await this.refresh(true,changes);
  }

  async refresh(incremental = false, changes = false, append = false): Promise<void> {
    const auth = this.state.authority;
    if (!auth) return;
    const perms = auth.permissions ?? [];
    if (this.state.phase === 'loading' || incremental && this.polling || Date.now() < Math.max(this.retryAt, this.limitedUntil)) return;
    if (!incremental) this.paused = false;
    const started = Date.now();
    const reconcile = !changes && !append;
    const generation = ++this.generation;
    this.polling = true;
    // The background poll stays silent: no busy state and no announcement.
    if (!incremental) {
      this.state = { ...this.state, phase: 'loading', message: 'Atualizando operação ao vivo…' };
      this.onRender(this.state);
    }
    try {
      // Freshness and 24h expiry change even when no new revision arrives.
      // Rebuild only the requested pages and retire disappeared positions.
      const previous = new Map(this.state.liveItems.map(item => [item.tripId, item]));
      const trip = this.state.selectedTripId;
      const all = reconcile ? new Map<string, LiveItem>() : new Map(previous);
      let alerts: AlertItem[] = [], alertRevision: string | undefined;
      let maxRevision = reconcile ? 0 : this.state.maxRevision, partial = false;
      let next = this.nextTripId;
      const live = perms.includes('gps.location.read_live');
      const known = reconcile ? undefined : this.state;
      if (live && changes && next !== undefined && previous.size) {
        // Per-trip revisions survive concurrent commits in a different order
        // and do not change the cursor for loading another roster page.
        const watched = this.state.liveItems;
        let dirty = false;
        partial = this.state.partial === true;
        for (let offset = 0; offset < watched.length; offset += 100) {
          const res = await this.source.listLive(auth.organization.id, maxRevision, {
            watch:watched.slice(offset, offset+100), previous:known, skipAlerts:offset>0,
          });
          if (generation !== this.generation) return;
          if (!offset) { alerts = res.alerts; alertRevision = res.alertRevision; }
          for (const id of res.removed ?? []) dirty = all.delete(id) || dirty;
          for (const item of res.items) {
            if (!previous.has(item.tripId)) throw new ApiError('unavailable');
            all.set(item.tripId,latestFix(previous.get(item.tripId),item));
            dirty = true;
          }
          maxRevision = Math.max(maxRevision,res.maxRevision);
        }
        if (!dirty && alertRevision && alertRevision === this.state.alertRevision) return;
      } else if (changes && this.state.partial) {
        // Compatibility with the original revision-only source.
        if (!this.source.readLive || !previous.has(trip) || !live) return;
        const item = await this.source.readLive(auth.organization.id,trip);
        if (generation !== this.generation) return;
        if (item.tripId !== trip) throw new ApiError('unavailable');
        if (JSON.stringify(item) === JSON.stringify(previous.get(trip))) return;
        all.set(trip,latestFix(previous.get(trip),item));
        partial = true; alerts = this.state.alerts; alertRevision = this.state.alertRevision;
      } else if (live) {
        const count = reconcile ? this.pages : 1;
        let after = append ? next : changes && next === undefined ? undefined : '';
        for (let page = 0; page < count; page++) {
          const res = await this.source.listLive(auth.organization.id, after !== undefined ? 0 : maxRevision,
            { after, previous:known, skipAlerts:append || page>0 });
          if (generation !== this.generation) return;
          if (changes && !res.items.length && JSON.stringify(res.alerts) === JSON.stringify(this.state.alerts) &&
              res.alertRevision === this.state.alertRevision) return;
          for (const item of res.items) {
            if (changes && !all.has(item.tripId) && all.size >= this.pages * 100) { partial = true; continue; }
            all.set(item.tripId, latestFix(all.get(item.tripId) ?? previous.get(item.tripId),item));
          }
          if (append) { alerts = this.state.alerts; alertRevision = this.state.alertRevision; }
          else if (!page) { alerts = res.alerts; alertRevision = res.alertRevision; }
          next = res.nextTripId;
          const nextPage = next !== undefined ? !!next : res.items.length === 100 && res.maxRevision > maxRevision;
          maxRevision = Math.max(maxRevision,res.maxRevision);
          if (!nextPage || page+1 === count) {
            partial ||= nextPage;
            break;
          }
          after = next;
        }
        // A new vehicle can also shift a stable page boundary. Reauthorize a
        // followed trip separately before retaining it across reconciliation.
        if (!changes && partial && previous.has(trip) && !all.has(trip) && this.source.readLive) {
          const item = await this.source.readLive(auth.organization.id,trip);
          if (generation !== this.generation) return;
          if (item.tripId !== trip) throw new ApiError('unavailable');
          all.set(trip,latestFix(previous.get(trip),item));
        }
      }
      const liveItems = Array.from(all.values());
      let geofences = this.state.geofences;
      let geofenceEvents = this.state.geofenceEvents;
      if (reconcile && perms.includes('gps.geofence.manage')) {
        const gRes = await this.source.listGeofences(auth.organization.id,{ skipAlerts:live });
        geofences = gRes.geofences;
        geofenceEvents = gRes.events;
        if (!live) { alerts = gRes.alerts; alertRevision = gRes.alertRevision; }
      }
      if (generation !== this.generation) return;
      const selected = all.get(trip);
      const before = previous.get(trip);
      const withdrawn = before && (!selected || !sameScope(before, selected) || before.latE7 != null && selected.latE7 == null);
      let replay = withdrawn || !may(auth, 'gps.track.read') ? null : this.state.replay;
      // Track authorization, retention and processed summaries can change
      // independently of the live revision, even outside the live roster.
      if (replay && (reconcile || selected && selected.revision !== before?.revision)) {
        replay = await this.readReplay(auth.organization.id, trip, replay);
        if (generation !== this.generation) return;
        if (replay.tripId !== trip) throw new ApiError('unavailable');
      }
      const cursor = this.state.replayCursorIndex, end = Math.max(0, (replay?.points.length ?? 0) - 1);
      const previousTime = this.state.replay?.points[cursor]?.collectedAt;
      // A growing trip can be answered with fewer points. The review then stays
      // on the last one at or before its instant.
      const retained = previousTime && this.state.reviewing && replay ?
        replay.points.filter(point=>elapsedMs(point.collectedAt,previousTime) <= 0).length-1 : -1;
      if (reconcile) this.snapshotAt = started;
      this.nextTripId = next;
      this.retryAt = this.attempts = 0;
      this.state = { ...this.state, phase: 'ready', liveItems, alerts, alertRevision, geofences, geofenceEvents, maxRevision,
        selectedTripId: withdrawn ? '' : trip, replay, updated: Date.now(), partial,
        replayCursorIndex: this.state.reviewing ? (retained >= 0 ? retained : Math.min(cursor,end)) : end,
        message: incremental && this.state.confirmed ? this.state.message : 'Operação ao vivo atualizada.', confirmed: true };
    } catch (err) {
      if (generation !== this.generation) return;
      this.#failed(err);
    } finally {
      if (generation === this.generation) this.polling = false;
    }
    this.onRender(this.state);
  }

  #failed(err: unknown) {
    this.missingRequest?.abort();
    this.paused = err instanceof ApiError && ['denied','unauthenticated','fresh'].includes(err.kind);
    this.nextTripId = undefined;
    if (err instanceof ApiError && (err.noAnswer || err.retryAfter > 0 || err.kind === 'limited')) {
      const minimum = err.retryAfter || (err.kind === 'limited' ? 15 : 0);
      this.retryAt = Date.now() + reconnectDelay(++this.attempts, minimum);
      if (minimum) this.limitedUntil = this.retryAt;
    }
    this.state = { ...this.state, phase: 'failed', confirmed: false, message: opsErrorMessage(err), liveItems: [], alerts: [], alertRevision:undefined,
      replay: null, geofences: [], geofenceEvents: [], routePlan: null, updated: undefined, partial: false, selectedTripId: '' };
    if (err instanceof ApiError && ['fresh','unauthenticated'].includes(err.kind)) this.sessionLost?.(opsErrorMessage(err));
  }

  unfollow() {
    this.replayRequest?.abort();
    this.generation++; this.polling = false;
    this.state = { ...this.state, selectedTripId: '', replay: null, replayCursorIndex: 0, phase: 'ready', message: 'Visão da frota.' };
    this.onRender(this.state);
  }

  async openReplay(tripId: string): Promise<void> {
    const auth = this.state.authority;
    if (!auth || !isUuid(tripId)) return;
    const permits = may(auth, 'gps.track.read');
    if (!permits && !this.state.liveItems.some(i => i.tripId === tripId)) return;
    const generation = ++this.generation;
    this.polling = false;
    this.state = { ...this.state, selectedTripId: tripId, replay: null, phase: permits ? 'loading' : 'ready',
      message: permits ? 'Carregando trajeto da viagem…' : 'Última posição da viagem. Seu acesso não inclui o histórico.' };
    this.onRender(this.state);
    if (!permits) return;
    try {
      const replay = await this.readReplay(auth.organization.id, tripId);
      if (generation !== this.generation) return;
      if (replay.tripId !== tripId) throw new ApiError('unavailable');
      if (!auth.permissions?.includes('gps.location.read_live')) this.snapshotAt = Date.now();
      this.paused = false;
      let msg = 'Trajeto carregado.';
      if (!replay.points.length && !replay.simplifiedLines.length) msg = 'Diário da viagem carregado. Nenhuma posição disponível.';
      if (replay.quality === 'INSUFFICIENT') msg = 'Dados insuficientes para reconstrução do trajeto. Exibindo apenas o diário.';
      else if (replay.rawExpired && replay.simplifiedLines.length) msg = 'Prazo de retenção de pontos encerrado. Exibindo geometria simplificada e resumo.';
      this.state = { ...this.state, phase: 'ready', replay, reviewing:false, replayCursorIndex: Math.max(0, replay.points.length - 1), message: msg };
    } catch (err) {
      if (generation !== this.generation) return;
      this.#failed(err);
    }
    this.onRender(this.state);
  }

  setReplayCursor(index: number, reviewing = true): void {
    if (!this.state.replay || this.state.replay.points.length === 0) return;
    const bounded = Math.max(0, Math.min(index, this.state.replay.points.length - 1));
    this.state = { ...this.state, reviewing, replayCursorIndex: bounded };
    this.onRender(this.state);
  }

  async saveCircle(operationId: string, name: string, centerLatE7: number, centerLonE7: number, radiusM: number,
    onEnter = true, onExit = true, dwell = 0, editing?: MapGeofenceShape): Promise<void> {
    const previous = editing && this.state.geofences.find(g => g.id === editing.id && g.revision === editing.revision);
    if (editing && (!previous || previous.kind !== 'CIRCLE' || !previous.revision || !isUuid(previous.id))) {
      this.state = { ...this.state, message: 'A cerca mudou. Abra a versão atual antes de editar.' };
      this.onRender(this.state);
      return;
    }
    if (![centerLatE7, centerLonE7, radiusM, dwell].every(Number.isSafeInteger) || Math.abs(centerLatE7) > 900000000 ||
        Math.abs(centerLonE7) > 1800000000 || radiusM < 50 || radiusM > 50000 || !name.trim() || (!onEnter && !onExit && !dwell) ||
        (dwell !== 0 && (dwell < 60 || dwell > 86400))) return;
    await this.#saveFence(operationId, { name, kind: 'CIRCLE', center_lat_e7: centerLatE7, center_lon_e7: centerLonE7,
      radius_m: radiusM, on_enter: onEnter, on_exit: onExit, dwell_seconds: dwell, enabled: previous?.enabled ?? true,
      ...(previous && { revision: previous.revision, recipients: previous.recipients }),
      ...(previous?.unitId && { unit_id: previous.unitId }) }, previous?.id);
  }

  async savePolygon(operationId:string, name:string, vertices:Point[], onEnter:boolean, onExit:boolean,
                    dwell:number, editing?:MapGeofenceShape) {
    const current = this.state.geofences.find(g=>g.id===editing?.id && g.revision===editing?.revision && g.kind==='POLYGON');
    if (editing && !current) {
      this.state={...this.state,message:'A cerca mudou. Abra a versão atual antes de editar.'};
      this.onRender(this.state); return;
    }
    if (!name.trim() || !validBoundary(vertices) || !Number.isSafeInteger(dwell) ||
        dwell!==0 && (dwell<60 || dwell>86400) || !onEnter && !onExit && !dwell) return;
    await this.#saveFence(operationId,{name:name.trim(),kind:'POLYGON',vertices:vertices.map(p=>({lat_e7:p.latE7,lon_e7:p.lonE7})),
      on_enter:onEnter,on_exit:onExit,dwell_seconds:dwell,enabled:current?.enabled??true,
      ...(current && {revision:current.revision,recipients:current.recipients}),...(current?.unitId && {unit_id:current.unitId})},current?.id);
  }

  async toggleFence(operationId: string, fence: MapGeofenceShape) {
    if (!this.state.geofences.includes(fence) || !fence.revision || !isUuid(fence.id)) return;
    await this.#saveFence(operationId, { revision: fence.revision, name: fence.name, kind: fence.kind, enabled: !fence.enabled,
      ...(fence.unitId && { unit_id: fence.unitId }), on_enter: fence.onEnter, on_exit: fence.onExit, dwell_seconds: fence.dwell, recipients: fence.recipients,
      ...(fence.kind === 'CIRCLE' ? { center_lat_e7: fence.centerLatE7, center_lon_e7: fence.centerLonE7, radius_m: fence.radiusM } :
        { vertices: fence.vertices.map(v => ({ lat_e7: v.latE7, lon_e7: v.lonE7 })) }) }, fence.id);
  }

  async #saveFence(operationId: string, fields: Record<string, unknown>, id?: string) {
    const auth = this.state.authority;
    if (!auth?.permissions?.includes('gps.geofence.manage') || this.state.phase === 'loading' || !isUuid(operationId)) return;
    this.generation++; this.polling = false;
    this.state = { ...this.state, phase: 'loading', message: 'Salvando cerca geográfica…' };
    this.onRender(this.state);
    const body = { schema_version: 1, operation_id: operationId, ...fields };
    try {
      if (id) await this.source.changeGeofence(auth.organization.id, id, body);
      else await this.source.createGeofence(auth.organization.id, body);
      if (this.state.authority !== auth) return;
      this.retryAt = this.attempts = 0; // The server answered: the wait after a lost answer is over.
      this.state = { ...this.state, phase: 'idle' };
      await this.refresh(false);
      if (this.state.authority !== auth || this.state.phase !== 'idle') return;
      // The server asked for a pause before the next read: the fence is stored and only the list waits.
      this.state = { ...this.state, phase: 'ready', message: 'Cerca salva. A lista volta na próxima atualização.' };
      this.onRender(this.state);
    } catch (err) {
      if (this.state.authority !== auth) return;
      this.#failed(err);
      this.onRender(this.state);
    }
  }

  async loadItinerary(kind:Itinerary['ownerKind'], id:string) {
    return this.#itinerary(kind,id);
  }
  async loadVisitPlan(id:string) {
    return this.#itinerary('TRIP',id,undefined,true);
  }
  async saveItinerary(operationId:string, plan:Itinerary) {
    if (!isUuid(operationId) || !validStops(plan.waypoints) ||
        plan.revision!==null && (!Number.isSafeInteger(plan.revision) || plan.revision<1) ||
        plan.plannedDistanceM!==null && !measurement(plan.plannedDistanceM,100_000_000)) return false;
    return this.#itinerary(plan.ownerKind,plan.ownerId,{
      schema_version:1, operation_id:operationId, owner_kind:plan.ownerKind, owner_id:plan.ownerId,
      ...(plan.revision!==null && {revision:plan.revision}),
      waypoints:plan.waypoints.map((p,i)=>({...p,sequence:i+1})),options:plan.options,
      ...(plan.plannedDistanceM!==null && {planned_distance_m:plan.plannedDistanceM,planned_distance_source:'MANUAL'}),
      heavy_asset_notice:plan.heavyAssetNotice,
    });
  }
  async #itinerary(kind:Itinerary['ownerKind'], id:string, body?:Record<string,unknown>, visit=false) {
    const auth=this.state.authority;
    if (!auth?.permissions?.includes('route.plan.manage') || !isUuid(id) || this.state.phase==='loading') return false;
    if (body && new TextEncoder().encode(JSON.stringify(body)).byteLength>64*1024) {
      this.state={...this.state,message:'O roteiro ultrapassa 64 KiB. Encurte os nomes e as observações das paradas e tente novamente.'};
      this.onRender(this.state);
      return false;
    }
    const generation=++this.generation;
    this.polling=false;
    this.state={...this.state,phase:'loading',routePlan:null,message:body?'Salvando plano de rota…':'Consultando roteiro…'};
    this.onRender(this.state);
    try {
      const result=body ? await this.source.saveRoutePlan(auth.organization.id,body) :
        await this.source.readRoutePlan(auth.organization.id,kind,id);
      if (generation!==this.generation) return false;
      let {plan}=result;
      if (plan && (plan.ownerId!==id || plan.ownerKind!==kind)) throw new ApiError('unavailable');
      if (visit && !plan && 'missionId' in result && isUuid(result.missionId)) {
        const linked=await this.source.readRoutePlan(auth.organization.id,'MISSION',result.missionId);
        if (generation!==this.generation) return false;
        if (linked.plan) {
          if (linked.plan.ownerKind!=='MISSION'||linked.plan.ownerId!==result.missionId) throw new ApiError('unavailable');
          plan={...linked.plan,inheritedBy:id};
        }
      }
      this.state={...this.state,phase:'ready',routePlan:plan,message:plan ?
        'Plano de rota · revisão '+plan.revision+(body?' salva.':' carregada.'):'Nenhum roteiro salvo para este vínculo.'};
    } catch (err) {
      if (generation!==this.generation) return false;
      if (err instanceof ApiError && ['invalid','conflict'].includes(err.kind)) {
        this.state={...this.state,phase:'ready',message:opsErrorMessage(err)};
      } else this.#failed(err);
      this.onRender(this.state); return false;
    }
    this.onRender(this.state); return true;
  }
}
