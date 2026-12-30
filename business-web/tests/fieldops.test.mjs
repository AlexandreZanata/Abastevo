import test from 'node:test';
import assert from 'node:assert/strict';
import {compile,uuid,deferred} from './support.mjs';
const {load,cleanup}=compile();
process.on('exit',cleanup);
const {validBoundary,occupancy,dispatch,episodes,progress,above}=await load('fieldops');
const {OperationsController,OperationsApi}=await load('operations');
const point=(latE7,lonE7)=>({latE7,lonE7});
const vertices=[point(0,0),point(0,100000),point(100000,100000),point(100000,0)];
const polygon={id:uuid(8),revision:2,name:'Base',kind:'POLYGON',unitId:uuid(5),vertices, enabled:false,recipients:[uuid(6)]};
const at=t=>new Date(Date.UTC(2026,4,20,12,0,t)).toISOString();
const sample=(n,more={})=>({...point(50000,50000),accuracyM:10,coarse:false,speedCmS:0,collectedAt:at(n),...more});
const live=(id,more={})=>({...sample(10),sessionState:'RECORDING',tripState:'IN_PROGRESS',freshness:'CURRENT',unitId:uuid(5),tripId:uuid(id),...more});
const replay={points:[0,30,60,90,120].map(t=>sample(t)),tripId:uuid(3),gaps:[],quality:'PRECISE'};
const wp=(n,lat,lon)=>({sequence:n,label:'Ponto '+n,source:'COORDINATES',lat_e7:lat,lon_e7:lon});
const stops=[wp(1,0,0),wp(2,50000,50000),wp(3,100000,100000)];
const owner=(n=1)=>({organization:{id:uuid(n)},permissions:['gps.geofence.manage','route.plan.manage']});
test('yard outlines reject bow ties, duplicates, degenerate area and unbounded coordinates',()=>{
 assert.ok(validBoundary(vertices));
 for(const points of [[vertices[0],vertices[2],vertices[1],vertices[3]],vertices.slice(2),[...vertices,vertices[0]],
   [point(0,0),point(1,1),point(2,0)],[point(1,4),point(2,5),point(3,6)], [...vertices,point(1,3e9)]]) assert.equal(validBoundary(points),false);
});
test('yard inventory never claims crossing at an uncertain edge, across units, or on stale signals',()=>{
 const items=[live(1),live(2,{lonE7:25}),live(3,{lonE7:-12000}),live(4,{coarse:true}),live(5,{freshness:'STALE'}),live(6,{unitId:uuid(44)})];
 const zone={...polygon,enabled:true};
 const q=occupancy(zone,items);
 assert.deepEqual(q.inside.map(v=>v.tripId),[uuid(1)]);
 assert.equal(q.unknown,3);assert.equal(q.outside,1);
 assert.equal(occupancy({...zone,kind:'CIRCLE',centerLatE7:50000,centerLonE7:50000,radiusM:555},items).unknown,3);
 assert.equal(occupancy(polygon,items),null);
});
test('proximity and operational speed are limited to precise active positions, never stale or paused',()=>{
 const good=live(1,{speedCmS:2500}), slow=live(2,{lonE7:40000});
 const bad=[{accuracyM:51},{accuracyM:null},{latE7:null},{coarse:true},{freshness:'STALE'},{sessionState:'SUSPENDED'},{tripState:'PAUSED'},{collectedAt:''}].map((m,i)=>({...good,...m,tripId:uuid(i+3)}));
 const result=dispatch([slow,...bad,good],point(50000,50000));
 assert.deepEqual(result.map(n=>n.metres),[0,111]);
 assert.equal(above(good,90),false);assert.equal(above(good,89),true);
 assert.equal(bad.some(n=>above(n,45)),false);
});
test('stationary intervals never bridge suspensions, gaps, missing speed or distant samples',()=>{
 assert.equal(episodes(replay,60,null).stops[0].seconds,120);
 for(const change of [{gaps:[{from:at(45),to:at(75)}]}, {interruptions:[at(50)]},
  ...[{coarse:true},{speedCmS:null},{speedCmS:44},{accuracyM:51},{lonE7:600000}].map(m=>({points:replay.points.map((p,i)=>i===2?{...p,...m}:p)}))]){
   assert.equal(episodes({...replay,...change},90,null).stops.length,0);
 }
 const events=episodes({...replay,points:[0,3,6,9,12].map((t,i)=>sample(t,{speedCmS:[0,3000,3500,0,3000][i]}))},60,90);
 assert.deepEqual(events.fast.map(n=>[n.start,n.end,n.peak]),[[1,2,3500],[4,4,3000]]);
 assert.equal(episodes({...replay,rawExpired:true},60,20).stops.length,0);
});
test('waypoint evidence respects uncertainty and order and never asserts delivery',()=>{
 const track={...replay,points:[sample(1,vertices[0]),sample(2,vertices[2]),sample(3)]};
 assert.deepEqual(progress(stops,track,75).map(p=>p.status),['near','near','earlier']);
 assert.deepEqual(progress(stops,{...track,points:[sample(1,{coarse:true})]},75).map(p=>p.status),['unknown','unknown','unknown']);
 assert.deepEqual(progress(stops,{...track,points:[sample(1,{lonE7:56500})]},75).map(p=>p.status),['absent','uncertain','absent']);
});
test('editing a polygon preserves unit, pause and recipients and rejects a stale revision',async()=>{
 let saved;
 const controller=new OperationsController({async changeGeofence(org,id,body){saved={org,id,body};},async listGeofences(){return {geofences:[polygon],events:[],alerts:[]};}},()=>{});
 controller.select(owner());await controller.refresh();
 await controller.savePolygon(uuid(9),'Base Norte',vertices,true,false,120,polygon);
 assert.deepEqual(saved.body.vertices,vertices.map(({latE7,lonE7})=>({lat_e7:latE7,lon_e7:lonE7})));
 assert.equal(saved.body.unit_id,polygon.unitId);assert.equal(saved.body.enabled,false);assert.deepEqual(saved.body.recipients,polygon.recipients);
 saved=null;
 await controller.savePolygon(uuid(10),'Base Norte',vertices,true,false,120,{...polygon,revision:1});
 assert.equal(saved,null);
});
test('multi-stop plan preserves revision and choices, refuses duplicates and ignores late cross-company reads',async()=>{
 const gate=deferred();let saved;
 const plan={ownerId:uuid(3),ownerKind:'TRIP',revision:2,waypoints:stops};
 const controller=new OperationsController({async readRoutePlan(){return gate.promise;},async saveRoutePlan(org,body){saved=body;return {plan};}},()=>{});
 controller.select(owner());
 const command={ownerKind:'TRIP',ownerId:uuid(3),waypoints:stops,revision:1,plannedDistanceM:1430,options:{avoid_toll:true,avoid_unpaved:false,avoid_motorway:false,avoid_ferry:false},heavyAssetNotice:true};
 await controller.saveItinerary(uuid(6),command);
 assert.equal(saved.revision,1);assert.ok(saved.options.avoid_toll&&saved.heavy_asset_notice);assert.equal(saved.waypoints.length,3);
 assert.equal(saved.planned_distance_source,'MANUAL');
 await controller.saveItinerary(uuid(8),{...command,revision:null,plannedDistanceM:null});
 for(const key of ['revision','planned_distance_m','planned_distance_source'])assert.equal(Object.hasOwn(saved,key),false,key);
 saved=null;await controller.saveItinerary(uuid(7),{...command,waypoints:[stops[0],stops[0]]});assert.equal(saved,null);
 const later=controller.loadItinerary('TRIP',uuid(3));controller.select(owner(2));gate.resolve({plan});await later;
 assert.equal(controller.state.routePlan,null);
});
test('route response must match the requested trip, revision and validated coordinates',async()=>{
 const options={avoid_toll:false,avoid_motorway:false,avoid_unpaved:false,avoid_ferry:false};
 const plan={revision:1,owner_id:uuid(3),owner_kind:'TRIP',waypoints:stops,options,heavy_asset_notice:false};
 const read=more=>new OperationsApi({privatePost:async()=>({owner_id:uuid(3),owner_kind:'TRIP',plan:{...plan,...more}})}).readRoutePlan(uuid(1),'TRIP',uuid(3));
 assert.equal((await read({})).plan.ownerId,uuid(3));
 for(const m of [{owner_id:uuid(2)},{revision:0},{options:{}},{waypoints:[...stops,wp(4,90e8,80)]}])await assert.rejects(read(m));
});
