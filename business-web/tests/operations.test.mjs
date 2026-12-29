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
