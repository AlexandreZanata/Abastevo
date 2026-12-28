import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { OperationsController } = await load('operations');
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
