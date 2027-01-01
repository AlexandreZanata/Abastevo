import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { OperationsApi, OperationsController } = await load('operations');
const { ApiError } = await load('api');

function authority(perms) {
  return {
    accountId: '00000000-0000-4000-8000-000000000010',
    organization: { id: '00000000-0000-4000-8000-000000000001', name: 'Org', membershipId: '00000000-0000-4000-8000-000000000020' },
    permissions: perms,
  };
}

test('EMP-ROUTE-010: OperationsController swaps PanelMapPort adapter without touching map logic', async () => {
  const rendered = [];
  const fakeSource = {
    async listLive() {
      return {
        items: [{
          tripId: '00000000-0000-4000-8000-000000000100', sessionId: 's1', sessionState: 'SUSPENDED', tripState: 'PAUSED',
          statusNote: 'viagem pausada', unitId: '', unitName: 'Matriz', assetLabel: 'FROTA-10', driverName: 'Maria',
          freshness: 'STALE', latE7: -235505200, lonE7: -466333080, accuracyM: 12, coarse: true,
          collectedAt: '2026-11-18T10:00:00Z', receivedAt: '2026-11-18T10:01:00Z', lastCommunicationAt: '2026-11-18T10:01:00Z', revision: 4,
        }],
        alerts: [],
        maxRevision: 4,
      };
    },
    async readReplay(_orgId, tripId) {
      return {
        tripId, tripState: 'COMPLETED', rawExpired: false, trimmedCount: 0, quality: 'INSUFFICIENT', distanceM: null,
        points: [{ collectedAt: '2026-11-18T10:00:00Z', receivedAt: '2026-11-18T10:01:00Z', latE7: -235505200, lonE7: -466333080, accuracyM: 10, speedCmS: 0, coarse: false }],
        simplifiedLines: [], gaps: [], logbook: [{ kind: 'TRIP_STARTED', occurredAt: '2026-11-18T09:00:00Z', summary: 'Início' }],
      };
    },
    async listGeofences() { return { geofences: [], events: [], alerts: [] }; },
    async createGeofence() {},
    async readRoutePlan() { return { plan: null }; },
    async saveRoutePlan() { throw new Error('unused'); },
  };

  const spyAdapterA = { mode: 'CANVAS', render(_c, scene) { rendered.push(scene); }, clear() {} };
  const spyAdapterB = { mode: 'CANVAS', render(_c, scene) { rendered.push({ alt: true, scene }); }, clear() {} };
  const ctrl = new OperationsController(fakeSource, () => {}, undefined, spyAdapterA);
  ctrl.select(authority(['gps.location.read_live', 'gps.track.read']));
  await ctrl.refresh(false);
  assert.equal(ctrl.activeAdapter(), spyAdapterA);
  assert.equal(ctrl.scene().markers[0].statusNote, 'viagem pausada');
  assert.equal(ctrl.scene().markers[0].coarse, true);

  ctrl.setMapAdapter(spyAdapterB);
  assert.equal(ctrl.activeAdapter(), spyAdapterB);

  ctrl.toggleViewMode();
  assert.equal(ctrl.activeAdapter().mode, 'LIST');
  ctrl.toggleViewMode();
  assert.equal(ctrl.activeAdapter(), spyAdapterB);

  await ctrl.openReplay('00000000-0000-4000-8000-000000000100');
  assert.equal(ctrl.scene().trackParts.length, 0);
  assert.match(ctrl.state.message, /Dados insuficientes/);
});

const empty = { items: [], alerts: [], maxRevision: 0 };
const geofences = { geofences: [], events: [], alerts: [] };

const activeFix = {
  trip_id: '00000000-0000-4000-8000-000000000100', session_id: '00000000-0000-4000-8000-000000000101',
  asset_id: '00000000-0000-4000-8000-000000000102', unit_id: '00000000-0000-4000-8000-000000000103',
  trip_state: 'IN_PROGRESS', session_state: 'RECORDING', source: 'PHONE', freshness: 'CURRENT',
  lat_e7: 100, lon_e7: 200, coarse: false, accuracy_m: 8, speed_cm_s: 1250, bearing_deg: 270,
  collected_at: '2026-11-18T10:00:00.123456Z', received_at: '2026-11-18T10:00:01Z',
  last_communication_at: '2026-11-18T10:00:01Z', revision: 1,
};

test('live motion is bounded, never guessed and only shown on current precise recordings', async () => {
  for (const [patch, speed, bearing] of [
    [{}, 1250, 270], [{ speed_cm_s: 0, bearing_deg: 0 }, 0, 0], [{ speed_cm_s: 100000, bearing_deg: 359 }, 100000, 359],
    [{ speed_cm_s: 100001, bearing_deg: 360 }, null, null], [{ speed_cm_s: -1, bearing_deg: -1 }, null, null],
    [{ speed_cm_s: '12', bearing_deg: 1.2 }, null, null], [{ speed_cm_s: null }, null, 270],
    [{ bearing_deg: null }, 1250, null], [{ freshness: 'STALE' }, null, null], [{ freshness: 'NO_SIGNAL' }, null, null],
    [{ session_state: 'SUSPENDED' }, null, null], [{ trip_state: 'PAUSED' }, null, null], [{ coarse: true }, null, null],
    [{ accuracy_m: 50 }, 1250, 270], [{ accuracy_m: 51 }, null, null], [{ accuracy_m: null }, null, null],
    [{ collected_at: null }, null, null], [{ lat_e7: null, lon_e7: null }, null, null],
  ]) {
    const source = new OperationsApi({ async privatePost() { return { items: [{ ...activeFix, ...patch }], max_revision: 1 }; } });
    const ctrl = new OperationsController(source, () => {});
    ctrl.select(authority(['gps.location.read_live']));
    await ctrl.refresh();
    const [marker] = ctrl.scene().markers;
    assert.deepEqual([marker.speedCmS, marker.bearingDeg], [speed, bearing], JSON.stringify(patch));
  }
});

test('a delayed fix cannot rewind a live session, advance stale motion or cross a scope change', async () => {
  let item = activeFix;
  const source = new OperationsApi({ async privatePost() { return { items: item ? [item] : [], max_revision: item?.revision ?? 0 }; } });
  const ctrl = new OperationsController(source, () => {});
  ctrl.select(authority(['gps.location.read_live']));
  const read = async () => { await ctrl.refresh(true); return ctrl.scene().markers[0]; };
  const first = await read();
  item = { ...activeFix, lat_e7: 80, lon_e7: 90, collected_at: '2026-11-18T10:00:00.123455Z', source: 'VEHICLE_GPS',
    accuracy_m: 20, last_communication_at: '2026-11-18T10:10:00Z', freshness: 'STALE', revision: 2 };
  assert.deepEqual(await read(), { ...first, lastCommunicationAt: item.last_communication_at, freshness: 'STALE', speedCmS: null, bearingDeg: null });
  item = { ...activeFix, lat_e7: 150, collected_at: '2026-11-18T10:10:00Z', revision: 3 };
  assert.equal((await read()).latE7, 150);
  for (const change of [{ session_id: activeFix.unit_id }, { asset_id: activeFix.session_id }, { unit_id: '' }, { coarse: true },
    { lat_e7: null, lon_e7: null, collected_at: null, freshness: 'NO_SIGNAL' }]) {
    item = activeFix;
    ctrl.select(authority(['gps.location.read_live']));
    await read();
    item = { ...activeFix, revision: 2, lat_e7: 10, collected_at: '2026-11-18T09:59:00Z', ...change };
    assert.equal((await read()).latE7, item.lat_e7);
  }
  item = null;
  assert.equal(await read(), undefined);
});

test('a new session or a withdrawn fix clears the previous selection and its track', async () => {
  const trip = activeFix.trip_id;
  for (const patch of [{ session_id: activeFix.unit_id }, { lat_e7: null, lon_e7: null, collected_at: null }]) {
    let item = activeFix;
    const ctrl = new OperationsController(new OperationsApi({ async privatePost(path) {
      return path.endsWith('/track/replay') ? { trip_id: trip, points: [activeFix] } : { items: [item], max_revision: 1 };
    } }), () => {});
    ctrl.select(authority(['gps.location.read_live', 'gps.track.read']));
    await ctrl.refresh(); await ctrl.openReplay(trip);
    assert.equal(ctrl.state.replay.points.length, 1);
    item = { ...activeFix, ...patch };
    await ctrl.refresh(true);
    assert.equal(ctrl.state.replay, null);
    assert.equal(ctrl.state.selectedTripId, '');
  }
});

test('an unprocessed replay orders fixes by collection and breaks on pauses and intervals over 180 s', async () => {
  const at = seconds => new Date(seconds * 1000).toISOString();
  const data = {
    trip_id: activeFix.trip_id, summary: null,
    session: { transitions: [{ state: 'SUSPENDED', occurred_at: at(190) }, { state: 'RECORDING', occurred_at: at(193) }] },
    points: [0, 180, 200, 391, 210, 392].map(t => ({ ...activeFix, collected_at: at(t), lat_e7: t })),
  };
  const ctrl = new OperationsController(new OperationsApi({ async privatePost() { return data; } }), () => {});
  ctrl.select(authority(['gps.track.read']));
  const loadTrip = () => ctrl.openReplay(data.trip_id);
  await loadTrip();
  assert.equal(ctrl.state.replay.distanceM, null);
  assert.equal(ctrl.state.replay.quality, '');
  assert.deepEqual(ctrl.scene().trackParts.map(part => part.points.map(pt => pt.latE7)), [[0, 180], [200, 210], [391, 392]]);
  data.raw_expired = true;
  data.simplified_lines = [[[0, 200], [180, 200]]];
  await loadTrip();
  assert.deepEqual(ctrl.state.replay.points, []);
  assert.equal(ctrl.scene().trackParts[0].dashed, true);
  data.raw_expired = false;
  data.summary = { quality: 'INSUFFICIENT' };
  await loadTrip();
  assert.deepEqual(ctrl.state.replay.points, []);
  assert.deepEqual(ctrl.scene().trackParts, []);
});

test('an unanswered operation is never shown as "no alert"; the background poll stays silent', async () => {
  const seen = []; let fail = true;
  const ctrl = new OperationsController({ async listLive() { if (fail) throw new ApiError('unavailable'); return empty; } }, state => seen.push(state.phase + (state.confirmed ? '+' : '-')));
  ctrl.select(authority(['gps.location.read_live']));
  await ctrl.refresh(); assert.equal(ctrl.state.confirmed, false); assert.equal(ctrl.state.phase, 'failed');
  fail = false; await ctrl.refresh(); assert.equal(ctrl.state.confirmed, true);
  seen.length = 0; const said = ctrl.state.message;
  await ctrl.refresh(true); assert.deepEqual(seen, ['ready+']); assert.equal(ctrl.state.message, said);
});

test('saving a geofence reloads the panel and a late answer never reaches another company', async () => {
  let saved = 0; const gate = deferred();
  const ctrl = new OperationsController({ async createGeofence() { saved++; }, async listGeofences() { return geofences; }, readReplay() { return gate.promise; } }, () => {});
  ctrl.select(authority(['gps.geofence.manage', 'gps.track.read']));
  await ctrl.saveCircle('00000000-0000-4000-8000-000000000030', 'Pátio', 1, 1, 100);
  assert.equal(saved, 1); assert.equal(ctrl.state.phase, 'ready');
  const late = ctrl.openReplay('00000000-0000-4000-8000-000000000100');
  const next = authority(['gps.track.read']); next.organization.id = '00000000-0000-4000-8000-000000000002';
  ctrl.select(next); gate.resolve({ tripId: 'late', points: [], simplifiedLines: [], gaps: [], logbook: [], quality: 'INSUFFICIENT' }); await late;
  assert.equal(ctrl.state.replay, null); assert.equal(ctrl.state.phase, 'idle');
});

test('a fence saved while the panel waits after a lost answer is read again at once', async () => {
  let lost = true;
  const ctrl = new OperationsController({ async createGeofence() {
    if (lost) { lost = false; throw new ApiError('unavailable', '', [], null, { noAnswer: true }); }
  }, async listGeofences() { return geofences; } }, () => {});
  ctrl.select(authority(['gps.geofence.manage']));
  const save = () => ctrl.saveCircle('00000000-0000-4000-8000-000000000030', 'Pátio', 1, 1, 100);
  await save(); assert.equal(ctrl.state.phase, 'failed');
  await save(); assert.equal(ctrl.state.phase, 'ready'); assert.equal(ctrl.state.confirmed, true);
});

const { diaryLine, trackSummary } = await load('operationspanel');
const REPLAY = { tripId: 't', tripState: 'FINISHED', rawExpired: false, trimmedCount: 0, quality: 'GOOD', distanceM: 12500, points: [{}, {}], simplifiedLines: [], gaps: [], logbook: [] };

test('the trip diary names each event and keeps server command codes out', () => {
  const line = (kind, summary) => diaryLine({ kind, summary, occurredAt: '2026-11-18T09:00:00Z' });
  assert.match(line('TRIP_PAUSE', 'Transição PAUSE'), / · Viagem pausada$/);
  assert.match(line('NOTE', 'Pneu trocado'), / · Anotação · Pneu trocado$/);
  assert.match(line('STOP', ''), / · Parada$/);
  assert.match(line('SOMETHING_NEW', ''), / · Evento da viagem$/);
});

test('a trip summary never reports positions that do not exist', () => {
  assert.match(trackSummary(REPLAY), /2 ponto\(s\).*12,5 km/);
  assert.match(trackSummary({ ...REPLAY, quality: '', distanceM: null, points: [] }), /Nenhuma posição disponível/);
  assert.match(trackSummary({ ...REPLAY, rawExpired: true, points: [] }), /Nenhuma posição disponível/);
  assert.match(trackSummary({ ...REPLAY, rawExpired: true, points: [], simplifiedLines: [[{ latE7: 0, lonE7: 0 }]] }), /Pontos brutos expirados.*12,5 km/);
  assert.match(trackSummary({ ...REPLAY, quality: 'INSUFFICIENT' }), /Dados insuficientes/);
});

test('a long trip says how many positions were left out, and an older answer needs no such count', async () => {
  const tripId = '00000000-0000-4000-8000-000000000100';
  const answer = extra => ({ trip_id: tripId, summary: { quality: 'PRECISE', distance_m: 12500 }, points: [activeFix, activeFix], ...extra });
  const read = extra => new OperationsApi({ async privatePost() { return answer(extra); } }).readReplay('', tripId);
  const long = await read({ omitted_count: 36003 });
  assert.equal(long.omittedCount, 36003);
  assert.match(trackSummary(long), /^Viagem longa: 2 de 36\.005 posições exibidas\..*velocidade.*12,5 km\.$/);
  for (const extra of [{}, { omitted_count: 0 }, { omitted_count: -1 }, { omitted_count: '9' }]) {
    const track = await read(extra);
    assert.equal(track.omittedCount, 0);
    assert.doesNotMatch(trackSummary(track), /longa/);
  }
});

test('a review keeps its instant when a longer trip is answered with fewer points', async () => {
  const tripId = '00000000-0000-4000-8000-000000000123';
  let revision = 1, step = 3;
  const controller = new OperationsController({
    async listLive() { return { ...empty, items: [{ tripId, latE7: 1, lonE7: 1, revision }] }; },
    async readReplay() { return { ...REPLAY, tripId, points: Array.from({ length: 60 / step }, (_, i) => ({ collectedAt: new Date(i * step * 1000).toISOString(), latE7: i, lonE7: 0 })) }; },
  }, () => {});
  controller.select(authority(['gps.location.read_live', 'gps.track.read']));
  await controller.refresh(); await controller.openReplay(tripId);
  controller.setReplayCursor(9);
  revision++; step = 6; await controller.refresh(true);
  // 27 s is no longer in the answer: the point before it stays selected.
  assert.equal(controller.state.replay.points[controller.state.replayCursorIndex].collectedAt, new Date(24_000).toISOString());
});

test('live scope never grants replay, expired positions vanish and a refusal clears precise locations', async () => {
  let history = 0, pass = 0;
  const tripId = '00000000-0000-4000-8000-000000000100';
  const ctrl = new OperationsController({
    async listLive() {
      if (++pass === 4) throw new ApiError('denied');
      return { ...empty, items: pass === 2 ? [] : [{ tripId, assetLabel: 'A', latE7: 123, lonE7: 456, revision: pass }], maxRevision: pass };
    },
    async readReplay() { history++; return REPLAY; },
  }, () => {});
  ctrl.select(authority(['gps.location.read_live']));
  await ctrl.refresh(); await ctrl.openReplay(tripId);
  assert.equal(history, 0);
  await ctrl.refresh(true); assert.equal(ctrl.scene().markers.length, 0);
  await ctrl.refresh(true); assert.equal(ctrl.scene().markers.length, 1);
  await ctrl.refresh(true); assert.equal(ctrl.scene().markers.length, 0);
});

test('followed trip refreshes without drawing across a missing interval or retaining another trip', async () => {
  const tripId = '00000000-0000-4000-8000-000000000100';
  let reads = 0;
  const ctrl = new OperationsController({
    async listLive() { return { ...empty, items: [{ tripId, sessionState: 'RECORDING', tripState: 'IN_PROGRESS', revision: reads + 1 }] }; },
    async readReplay() { reads++; return { ...REPLAY, tripId, points: [1, 2, 6, 7].map(n => ({ collectedAt: new Date(n * 1000).toISOString(), latE7: n, lonE7: n })),
      gaps: [{ from: new Date(3000).toISOString(), to: new Date(5000).toISOString() }] }; },
  }, () => {});
  ctrl.select(authority(['gps.location.read_live', 'gps.track.read']));
  await ctrl.refresh(); await ctrl.openReplay(tripId); await ctrl.refresh(true);
  assert.equal(reads, 2);
  assert.deepEqual(ctrl.scene().trackParts.map(p => p.points.length), [2, 2]);
  await ctrl.openReplay('00000000-0000-4000-8000-000000000200');
  assert.equal(ctrl.state.replay, null);
});

test('only fence managers can pause a fence, preserving the reviewed polygon, recipients and revision', async () => {
  const fence = { id: '00000000-0000-4000-8000-000000000123', kind: 'POLYGON', name: 'Base', enabled: true, revision: 4, onEnter: true, onExit: false,
    dwell: 300, recipients: ['00000000-0000-4000-8000-000000000234'], vertices: [{latE7:0,lonE7:0},{latE7:30,lonE7:10},{latE7:10,lonE7:30}] };
  const writes = [];
  const ctrl = new OperationsController({async listGeofences() {return {...geofences,geofences:[fence]};},
    async changeGeofence(_org,id,body){writes.push({id,body});}}, () => {});
  ctrl.select(authority(['gps.geofence.manage'])); await ctrl.refresh();
  const op = '00000000-0000-4000-8000-000000000345';
  await ctrl.toggleFence(op, {...fence, revision: 1});
  await ctrl.toggleFence(op, fence);
  ctrl.select(authority(['gps.track.read'])); await ctrl.toggleFence(op, fence);
  assert.equal(writes.length, 1);
  assert.deepEqual(writes[0].body.recipients, fence.recipients);
  assert.equal(writes[0].body.revision, 4);
  assert.equal(writes[0].body.enabled, false);
  assert.equal(writes[0].body.vertices.length, 3);
});

test('reference map accepts bounded local GeoJSON in lon/lat order without following links', async () => {
  const { readReference } = await load('geolayer');
  const line = [[-46.501, -23.402], [-46.5, -23.4]];
  const fixture = (type, coordinates) => JSON.stringify({type:'FeatureCollection', features: [
    {type:'Feature', properties:{ name:' Via de teste ', href:'https://invalid.example' }, geometry: {type, coordinates}},
  ]});
  const [road] = readReference(fixture('LineString', line));
  assert.equal(road.name, 'Via de teste');
  assert.equal(road.rings[0][0].lonE7, -465010000);
  assert.equal(road.rings[0][0].latE7, -234020000);
  assert.equal(readReference(fixture('MultiLineString', [line, line])).length, 2);
  const ring = [...line, [-46.52, -23.38], line[0]];
  assert.ok(readReference(fixture('Polygon', [ring]))[0].area);
  for (const data of ['{}', fixture('LineString', [[3,95],[4,8]]), fixture('Polygon',[line]),
    fixture('Point', [0,0]), fixture('LineString', Array(25001).fill([0,0])), fixture('LineString', [line[0],['1',2]])]) {
    assert.throws(() => readReference(data));
  }
});

test('a radius edit preserves recipients, unit and pause state, and refuses stale revisions', async () => {
  const id = '00000000-0000-4000-8000-000000000123';
  const fence = {id, kind:'CIRCLE', name:'Pátio', enabled:false, revision:4, onEnter:true, onExit:false,
    dwell:300, unitId:id, recipients:[id], centerLatE7:1, centerLonE7:2, radiusM:200, vertices:[] };
  const writes = [];
  const ctrl = new OperationsController({async listGeofences(){return {...geofences, geofences:[{...fence}]};},
    async changeGeofence(_org,target,body){writes.push({target,body});}}, () => {});
  ctrl.select(authority(['gps.geofence.manage'])); await ctrl.refresh();
  const edit = (from) => ctrl.saveCircle(id,'Pátio',1,2,350,true,false,600,from);
  await edit({...fence, revision:3});
  assert.equal(writes.length,0);
  await edit(fence);
  assert.equal(writes.length,1);
  const {target,body} = writes[0];
  assert.equal(target,id); assert.equal(body.unit_id,id); assert.deepEqual(body.recipients,[id]);
  assert.equal(body.revision,4); assert.equal(body.enabled,false); assert.equal(body.radius_m,350);
});

test('a review stays on the last selected phone fix when the live marker and track advance', async () => {
  const tripId = '00000000-0000-4000-8000-000000000123';
  let revision = 1;
  const controller = new OperationsController({
    async listLive() { return {...empty,items:[{tripId,latE7:800,lonE7:400,revision}]}; },
    async readReplay() { return {...REPLAY,tripId,points:Array.from({length:revision+1},(_,i)=>({
      collectedAt:new Date(i*1000).toISOString(),latE7:i,lonE7:0,accuracyM:100,coarse:true
    }))}; },
  },()=>{});
  controller.select(authority(['gps.location.read_live','gps.track.read']));
  await controller.refresh();await controller.openReplay(tripId);
  controller.setReplayCursor(1);revision++;await controller.refresh(true);
  assert.equal(controller.state.replayCursorIndex,1);
  assert.equal(controller.scene().cursorPoint.coarse,true);
  assert.equal(controller.scene().cursorPoint.accuracyM,100);
  controller.setReplayCursor(2,false);revision++;await controller.refresh(true);
  assert.equal(controller.state.replayCursorIndex,3);
});

test('visible map reads only GPS changes between full snapshots and clears removed trips on reconciliation',async()=>{
 const calls=[]; let denied=false;
 const source=new OperationsApi({async privatePost(path,body){
   calls.push(body.since_revision);
   if(denied) throw new ApiError('denied');
   if(calls.length===1)return {items:[activeFix,{...activeFix,trip_id:activeFix.unit_id,revision:2}],max_revision:2};
   if(calls.length===2)return {items:[{...activeFix,source:'VEHICLE_GPS',lat_e7:220,revision:3,collected_at:'2026-11-18T10:00:10Z'}],max_revision:3};
   return {items:[],max_revision:0};
 }});
 const ctrl=new OperationsController(source,()=>{});
 ctrl.select(authority(['gps.location.read_live']));
 await ctrl.poll();
 await ctrl.poll();
 assert.equal(ctrl.scene().markers.length,2);
 assert.equal(ctrl.scene().markers[0].latE7,220);
 assert.equal(ctrl.scene().markers[0].source,'VEHICLE_GPS');
 await ctrl.poll();
 assert.deepEqual(calls,[0,2,3]);assert.equal(ctrl.state.maxRevision,3);
 await ctrl.poll(true);assert.equal(ctrl.scene().markers.length,0);
 denied=true;await ctrl.poll(true);await ctrl.poll(true);
 assert.equal(ctrl.state.phase,'failed');assert.equal(calls.length,5);
});
test('live polling respects Retry-After and never sends a delta under a new organization',async()=>{
 const calls=[];
 const ctrl=new OperationsController({async listLive(org,cursor){
   calls.push(cursor);
   if(calls.length===2)throw new ApiError('limited','',[],null,{retryAfter:90});
   return {...empty,maxRevision:48};
 }},()=>{});
 ctrl.select(authority(['gps.location.read_live']));await ctrl.poll();
 await ctrl.poll();await ctrl.poll(true);await ctrl.refresh();assert.deepEqual(calls,[0,48]);
 ctrl.clear();ctrl.select(authority(['gps.location.read_live']));await ctrl.poll();
 assert.deepEqual(calls,[0,48,0]);
});
test('a fence saved while the server asks for a pause is told as saved and nothing is read before the deadline', async t => {
  let now = Date.now(), lists = 0, creates = 0;
  t.mock.method(Date, 'now', () => now); t.mock.method(Math, 'random', () => 0);
  const ctrl = new OperationsController({ async listLive() {
    if (++lists === 1) throw new ApiError('limited', '', [], null, { retryAfter: 90 });
    return empty;
  }, async createGeofence() { creates++; }, async listGeofences() { return geofences; } }, () => {});
  ctrl.select(authority(['gps.geofence.manage', 'gps.location.read_live']));
  await ctrl.refresh(); assert.equal(ctrl.state.phase, 'failed');
  await ctrl.saveCircle('00000000-0000-4000-8000-000000000030', 'Pátio', 1, 1, 100);
  assert.deepEqual([creates, lists], [1, 1]);
  assert.equal(ctrl.state.phase, 'ready'); assert.equal(ctrl.state.confirmed, false);
  assert.match(ctrl.state.message, /^Cerca salva\./);
  now += 89_000; await ctrl.refresh(); assert.equal(lists, 1);
  now += 1_000; await ctrl.refresh(); assert.equal(lists, 2); assert.equal(ctrl.state.confirmed, true);
});

test('a selected trip crossing the first page boundary stays visible only after a fresh individual read',async()=>{
 const first=activeFix.trip_id, reads=[]; let pass=0, refuse=false;
 const api=new OperationsApi({async privatePost(path,body) {
   if(path.endsWith('/tracking/live/list')){
     const items=Array.from({length:100},(_,i)=>({...activeFix,
       trip_id: first.slice(0,-3)+String(100+i+pass),revision:i+pass+1}));
     return {items,alerts:[],max_revision:100+pass++};
   }
   assert.ok(path.endsWith('/trips/'+first+'/location/live/read'));
   reads.push(body);
   if(refuse)throw new ApiError('denied');
   return {...activeFix,source:'VEHICLE_GPS',revision:120,lat_e7:900,collected_at:'2026-11-18T10:01:00Z'};
 }});
 const ctrl=new OperationsController(api,()=>{});
 ctrl.select(authority(['gps.location.read_live']));
 await ctrl.poll();await ctrl.openReplay(first);await ctrl.poll();
 assert.equal(ctrl.scene().markers[0].latE7,900);
 await ctrl.poll(true);
 assert.equal(ctrl.state.selectedTripId,first);
 assert.equal(ctrl.scene().markers.find(i=>i.tripId===first).source,'VEHICLE_GPS');
 assert.deepEqual(reads,[{},{}]);
 refuse=true;await ctrl.poll();
 assert.equal(ctrl.state.liveItems.length,0);assert.equal(ctrl.state.selectedTripId,'');
});
test('unchanged GPS deltas preserve map focus without rebuilding the fleet',async()=>{
 let count=0, renders=0;
 const ctrl=new OperationsController({async listLive(){
   return count++ ? empty : {...empty,items:[{tripId:'t',revision:1}],maxRevision:1};
 }},()=>{renders++});
 ctrl.select(authority(['gps.location.read_live']));await ctrl.poll();
 const before=renders;await ctrl.poll();
 assert.equal(renders,before);
});

const tripKey = n => '10000000-0000-4000-8000-' + String(n).padStart(12, '0');
const digest = n => String(n).repeat(64);
test('reconciliation refreshes replay metadata and rechecks track access even with a stationary live revision', async t => {
  let now = Date.now(), denied = false;
  t.mock.method(Date, 'now', () => now);
  const trip = activeFix.trip_id, reads = [];
  const ctrl = new OperationsController(new OperationsApi({ async privatePost(path, body) {
    if (path.endsWith('/tracking/live/list')) return {
      items: body.watch ? [] : [activeFix], max_revision: 1, next_trip_id: '',
      alerts: [], alert_revision: digest(1), alert_ids: [],
    };
    reads.push(body);
    if (denied) throw new ApiError('denied');
    return { trip_id: trip, replay_revision: 5, metadata_revision: digest(reads.length),
      base_revision: body.since_revision ?? 0, points: reads.length === 1 ? [activeFix] : [],
      logbook: reads.length === 1 ? [] : [{ kind: 'NOTE', occurred_at: activeFix.collected_at, summary: 'Updated' }] };
  } }), () => {});
  ctrl.select(authority(['gps.location.read_live', 'gps.track.read']));
  await ctrl.poll(); await ctrl.openReplay(trip);
  now += 3_000; await ctrl.poll();
  assert.deepEqual(reads, [{}]);
  now += 12_000; await ctrl.poll();
  assert.deepEqual(reads[1], { since_revision: 5, metadata_revision: digest(1) });
  assert.equal(ctrl.state.replay.logbook[0].summary, 'Updated');
  assert.equal(ctrl.state.replay.points.length, 1);
  denied = true;
  await ctrl.refresh();
  assert.deepEqual(reads[2], { since_revision: 5, metadata_revision: digest(2) });
  assert.equal(ctrl.state.replay, null);
  assert.equal(ctrl.state.selectedTripId, '');
  assert.equal(ctrl.scene().trackParts.length, 0);
  assert.equal(ctrl.state.phase, 'failed');
  await ctrl.poll(true);
  assert.equal(reads.length, 3);
});

test('historical trips outside the roster expire on reconciliation, including scoped track-only access', async t => {
  let now = Date.now();
  t.mock.method(Date, 'now', () => now);
  for (const live of [false, true]) {
    let reads = 0, roster = 0;
    const ctrl = new OperationsController({
      async listLive() { roster++; return { ...empty, nextTripId: '' }; },
      async readReplay(_org, tripId) {
        if (++reads > 1) throw new ApiError('denied');
        return { ...REPLAY, tripId };
      },
    }, () => {});
    ctrl.select({ ...authority(live ? ['gps.location.read_live'] : []), scoped: ['gps.track.read'] });
    await ctrl.poll(); await ctrl.openReplay(activeFix.trip_id);
    now += 14_999; await ctrl.poll();
    assert.equal(reads, 1);
    assert.ok(ctrl.state.replay);
    now++; await ctrl.poll();
    assert.equal(reads, 2);
    assert.equal(ctrl.state.replay, null);
    assert.equal(ctrl.state.selectedTripId, '');
    if (!live) assert.equal(roster, 0);
  }
});

test('a late replay update cannot render or start a repair read after a company or profile switch', async () => {
  for (const sameCompany of [false, true]) {
    const gate = deferred(), calls = [];
    const trip = activeFix.trip_id;
    const ctrl = new OperationsController(new OperationsApi({ async privatePost(path, body, signal) {
      calls.push({ path, body, signal });
      if (calls.length === 2) return gate.promise;
      return { trip_id: trip, replay_revision: 5, metadata_revision: digest(1), points: [activeFix] };
    } }), () => {});
    ctrl.select(authority(['gps.track.read']));
    await ctrl.openReplay(trip);
    const pending = ctrl.poll(true);
    assert.equal(calls.length, 2);
    const next = authority(['gps.location.read_live']);
    if (!sameCompany) next.organization.id = tripKey(2);
    ctrl.select(next);
    // One reply has valid continuity. The other would trigger a full read.
    gate.resolve({ trip_id: trip, base_revision: sameCompany ? 5 : 3, replay_revision: 6, points: [activeFix] });
    await pending;
    assert.equal(calls[1].signal.aborted, true);
    assert.equal(calls.length, 2);
    assert.equal(ctrl.state.authority, next);
    assert.equal(ctrl.state.phase, 'idle');
    assert.equal(ctrl.state.replay, null);
    assert.equal(ctrl.scene().trackParts.length, 0);
  }
});

test('stable roster keeps watching every loaded vehicle during paging and expires missing trips', async () => {
  for (const size of [101,1000]) {
    let moving=false, expired=false, denied=false, pages=0, watches=0, alertChecks=0;
    const fleet=Array.from({length:size},(_,i)=>({...activeFix,trip_id:tripKey(i+1),revision:i+1}));
    const api=new OperationsApi({async privatePost(path,body) {
      if(denied) throw new ApiError('denied');
      if(!body.skip_alerts)alertChecks++;
      if(path.endsWith('/geofences/list')){
        assert.equal(body.skip_alerts,true); return {geofences:[],events:[],alerts:[]};
      }
      const alerts = body.skip_alerts ? {} : {alerts:[],alert_revision:digest(1),alert_ids:[]};
      if(body.watch){
        watches++;
        assert.ok(body.watch.length<=100);
        const items=body.watch.flatMap(({trip_id,revision})=>{
          if(expired && trip_id===tripKey(1))return [];
          return moving ? [{...activeFix,trip_id,revision:revision+size,lat_e7:201,collected_at:'2026-11-18T10:01:00Z'}] : [];
        });
        return {...alerts,items,max_revision:size*2,removed_trip_ids:expired && body.watch.some(it=>it.trip_id===tripKey(1))?[tripKey(1)]:[],next_trip_id:''};
      }
      pages++;
      const start=body.page_after ? fleet.findIndex(it=>it.trip_id===body.page_after)+1 : 0;
      const items=fleet.slice(start,start+100);
      return {...alerts,items,max_revision:size,next_trip_id:start+100<size?items.at(-1).trip_id:'',removed_trip_ids:[]};
    }});
    const ctrl=new OperationsController(api,()=>{});
    ctrl.select(authority(['gps.location.read_live','gps.geofence.manage']));
    await ctrl.poll();
    assert.equal(ctrl.state.partial,true);
    moving=true;
    await ctrl.poll();
    assert.equal(ctrl.state.liveItems.filter(it=>it.latE7===201).length,100);
    const checksBeforePaging = alertChecks;
    while(ctrl.state.partial && pages<100)await ctrl.more();
    assert.equal(alertChecks,checksBeforePaging);
    assert.equal(pages,Math.ceil(size/100));
    assert.equal(ctrl.state.liveItems.length,size);
    const count=alertChecks, checks=watches;
    expired=true;await ctrl.poll();
    assert.equal(alertChecks,count+1);
    assert.equal(watches-checks,Math.ceil(size/100));
    assert.equal(ctrl.state.liveItems.length,size-1);
    assert.ok(ctrl.state.liveItems.every(it=>it.latE7===201 && it.tripId!==tripKey(1)));
    denied=true;await ctrl.poll();
    assert.equal(ctrl.state.liveItems.length,0);
  }
});

test('immutable alert windows keep unchanged facts and reconcile closures and reappearances by id',async()=>{
  let step=0; const a=tripKey(1),b=tripKey(2);
  const windows=[[a],[a],[b,a],[b],[a,b]];
  const api=new OperationsApi({async privatePost(_path,body){
    const ids=windows[step];
    const known=body.known_alert_ids??[];
    if(step)assert.deepEqual(known,windows[step-1]);
    const unchanged=step===1;
    const response={items:[{...activeFix,revision:step+1}],max_revision:step+1,next_trip_id:'',removed_trip_ids:[],
      alert_revision:digest(unchanged?1:step+1),alerts_unchanged:unchanged,alert_ids:unchanged?[]:ids,
      alerts:ids.filter(id=>!known.includes(id)).map(id=>({id,kind:'STALE_TRACKER',trip_id:activeFix.trip_id}))};
    step++;return response;
  }});
  const ctrl=new OperationsController(api,()=>{});
  ctrl.select(authority(['gps.location.read_live']));
  for(const ids of windows){await ctrl.poll();assert.deepEqual(ctrl.state.alerts.map(a=>a.id),ids);}
});

test('replay merges six hours plus late fixes, replaces gaps, and falls back on cursor loss',async()=>{
  const trip=activeFix.trip_id;
  const point=n=>({...activeFix,collected_at:new Date(1_800_000_000_000+3000*n).toISOString()});
  const initial=Array.from({length:7200},(_,i)=>point(i));
  const sent=[];
  const response=(patch={})=>({trip_id:trip,base_revision:0,replay_revision:91,metadata_revision:digest(1),omitted_count:5,points:initial,...patch});
  const api=new OperationsApi({async privatePost(_path,body){
    sent.push(body);
    switch(sent.length){
      case 1:return response();
      case 2:return response({base_revision:91,replay_revision:92,metadata_unchanged:true,points:[point(7200),point(4.5)]});
      case 3:return response({base_revision:92,replay_revision:93,metadata_revision:digest(2),points:[],gaps:[{from:point(3).collected_at,to:point(6).collected_at}]});
      case 4:return response({base_revision:90,replay_revision:94,points:[point(7202)]});
      default:return response({raw_expired:true,points:[],replay_revision:0});
    }
  }});
  let track=await api.readReplay('org',trip);
  track=await api.readReplay('org',trip,track);
  assert.equal(sent[1].since_revision,91);
  assert.equal(sent[1].metadata_revision,digest(1));
  assert.equal(track.points.length,7202);
  assert.equal(track.omittedCount,10,'an update adds the points that it left out');
  assert.equal(track.points[5].collectedAt,point(4.5).collected_at);
  assert.equal(track.points.at(-1).collectedAt,point(7200).collected_at);
  track=await api.readReplay('org',trip,track);
  assert.equal(track.gaps.length,1);
  assert.equal(track.points.length,7202);
  assert.equal(track.omittedCount,15);
  track=await api.readReplay('org',trip,track);
  assert.deepEqual(sent[4],{});
  assert.equal(track.rawExpired,true);assert.equal(track.points.length,0);assert.equal(track.omittedCount,5);
});

test('500 simultaneous clients spread network retries without violating Retry-After',async()=>{
  const { reconnectDelay }=await load('operations');
  const bins=new Map();
  for(let n=0;n<500;n++){
    const delay=reconnectDelay(1,90,n/500);
    assert.ok(delay>=90000&&delay<=93000);
    const bucket=Math.floor(delay/100);
    bins.set(bucket,(bins.get(bucket)||0)+1);
    assert.ok(reconnectDelay(20,0,n/500)<=60000);
  }
  assert.ok(bins.size>=29);
  assert.ok(Math.max(...bins.values())<20);
});

test('alert case updates keep identity across resolution and reopening and require an owner to resolve', async()=>{
  const { actionsFor, AlertCases, caseHeading }=await load('alertcases');
  const vehicleTrip='1a123456-1234-4567-b123-987654320001';
  assert.equal(caseHeading('LONG_STOP',vehicleTrip),'Parada prolongada · viagem 1a123456');
  assert.equal(caseHeading('UNKNOWN',vehicleTrip),'Alerta operacional · viagem 1a123456');
  const owner=tripKey(4), stranger=tripKey(5);
  const assigned={status:'ASSIGNED',owner_membership_id:owner,due_at:'2026-11-30T11:00:00Z',revision:2};
  assert.deepEqual(actionsFor({status:'OPEN'},stranger),['CLAIM']);
  assert.deepEqual(actionsFor(assigned,stranger),['ESCALATE']);
  assert.ok(actionsFor(assigned,owner).includes('RESOLVE'));
  assert.deepEqual(actionsFor({...assigned,status:'RESOLVED'},stranger),['REOPEN']);
  const wrong={...assigned,alert_id:tripKey(2),action:'CLAIM',actor_membership_id:owner,note:'',recorded_at:'2026-11-30T10:00:00Z'};
  const api=new AlertCases({async privatePost(){return {current:assigned,items:[wrong],next_before_revision:0,next_id:''};}});
  await assert.rejects(api.read(tripKey(100),{alert_id:tripKey(1)}));
});

test('a scheduled poll just before a retry keeps the randomized deadline',async t=>{
  let now=Date.now(),calls=0;
  t.mock.method(Date,'now',()=>now);
  t.mock.method(Math,'random',()=>0.5);
  const ctrl=new OperationsController({async listLive(){
    if (++calls===1) throw new ApiError('unavailable','',[],null,{noAnswer:true});
    return empty;
  }},()=>{});
  ctrl.select(authority(['gps.location.read_live']));await ctrl.poll();
  assert.equal(ctrl.nextPollDelay(),4500);
  now+=3000;await ctrl.poll();
  assert.equal(calls,1);assert.equal(ctrl.nextPollDelay(),1500);
  now+=1500;await ctrl.poll();
  assert.equal(calls,2);assert.equal(ctrl.nextPollDelay(),3000);
});

test('BR-GPS-006: a separate bounded page carries the reason but no coordinates', async () => {
  const org = authority([]).organization.id;
  const item = { trip_id: '00000000-0000-4000-8000-000000000101', asset_label: '01', unit_label: 'Base', reason: 'PERMISSION_DENIED' };
  let result = { items: [item], next_trip_id: '' };
  const api = new OperationsApi({ async privatePost(path, body) {
    assert.equal(path, '/v1/orgs/' + org + '/tracking/live/list');
    assert.deepEqual(body, { without_tracking: true, page_after: '', limit: 20, skip_alerts: true });
    return result;
  } });
  const page = await api.listWithoutTracking(org, '');
  assert.equal(page.items[0].reason, 'PERMISSION_DENIED');
  assert.equal(page.items[0].assetLabel, '01');
  for (const invalid of [[item, item], [{ ...item, lat_e7: 0 }], [{ ...item, reason:'unknown' }]]) {
    result = { items: invalid, next_trip_id: '' };
    await assert.rejects(api.listWithoutTracking(org, ''), ApiError);
  }
});

test('BR-GPS-006: a late supervisor answer cannot cross an organization switch', async () => {
  const pending = deferred(); let calls = 0;
  const c = new OperationsController({
    async listLive() { return { items: [], alerts: [], maxRevision: 0 }; },
    async listWithoutTracking() { calls++; return pending.promise; },
  }, () => {});
  c.select(authority(['gps.track.read']));
  await c.refresh();
  await c.withoutTracking('');
  assert.equal(calls, 0);
  c.select(authority(['gps.location.read_live']));
  await c.refresh();
  const answer = c.withoutTracking('');
  assert.equal(calls, 1);
  c.clear();
  pending.resolve({ items: [{ assetLabel:'private' }], nextTripId: '' });
  assert.equal(await answer, undefined);
});

test('a suspended recording on a live trip does not say the trip itself stopped', async () => {
  let trip = 'IN_PROGRESS';
  const api = new OperationsApi({ async privatePost() {
    return { ...activeFix, trip_state: trip, session_state: 'SUSPENDED', status_note: 'viagem pausada' };
  } });
  const read = () => api.readLive(authority([]).organization.id, activeFix.trip_id);
  assert.equal((await read()).statusNote, 'rastreamento suspenso');
  trip = 'PAUSED';
  assert.equal((await read()).statusNote, 'viagem pausada');
});

test('a refused missing-recording page also clears the earlier live positions', async () => {
  const api = new OperationsApi({ async privatePost(_path, body) {
    if (body.without_tracking) throw new ApiError('denied');
    return { items: [activeFix], max_revision: 1 };
  } });
  const c = new OperationsController(api, () => {});
  c.select(authority(['gps.location.read_live']));
  await c.refresh();
  assert.equal(c.scene().markers.length, 1);
  assert.equal(await c.withoutTracking(''), undefined);
  assert.equal(c.scene().markers.length, 0);
  assert.ok(c.refused);
});
