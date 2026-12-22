import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {ApiError}=await load('api');
const {Consumption}=await load('consumption');
const {consumptionRate}=await load('format');
const org=uuid(1),car=uuid(2),truck=uuid(3),fueling=uuid(6);
const auth={accountId:uuid(4),organization:{id:org,name:'Empresa A',membershipId:uuid(5)},permissions:['kpi.dashboard.read']};
const path='/v1/orgs/'+org+'/intelligence/consumption/read';
const total={product:'DIESEL_S10',basis:'DISTANCE',usage:600000,quantity_milli:60000,cost_centavos:38940,spans:1,insufficient:0};
const vehicle=(id=car,totals=[total],waiting={since:'2026-12-20T10:00:00Z',fuelings:0})=>({asset_id:id,name:'Caminhão',identifier:'ABC1D23',totals,waiting});
const span={basis:'DISTANCE',product:'DIESEL_S10',opened_at:'2026-12-10T10:00:00Z',closed_at:'2026-12-20T10:00:00Z',closed_by_fueling_id:fueling,
 opening_reading:184190000,closing_reading:184790000,usage:600000,quantity_milli:60000,cost_centavos:38940,fuelings:2};
const empty={usage:0,quantity_milli:0,cost_centavos:0};
const answer=(vehicles=[vehicle()],spans=[],next_cursor=null)=>({consumption:{method_version:'fuel-consumption-v1',vehicles,spans,next_cursor},data_mode:'SYNTHETIC'});
function fixture(handler=(b)=>b.asset_id?answer([vehicle()],[span]):answer(),who=auth){
 const calls=[];
 const c=new Consumption({async privatePost(p,b){calls.push([p,b]);return handler(b);}},()=>{},()=>{});
 c.select(who);return {c,calls};
}
test('consumption needs the organization indicator permission and sends only the chosen period',async()=>{
 const {c,calls}=fixture();
 c.select({...auth,permissions:['fleet.asset.read']});await c.list();assert.equal(calls.length,0);
 c.select(auth);await c.list();assert.deepEqual(calls[0],[path,{}]);
 await c.list({start:'2026-12-01',end:'2026-12-31'});assert.deepEqual(calls[1][1],{period_start:'2026-12-01',period_end:'2026-12-31'});
 for(const period of [{start:'2026-12-31',end:'2026-12-01'},{start:'01/12/2026',end:''}]){await c.list(period);assert.match(c.state.message,/Confira as datas/);}
 assert.equal(calls.length,2);
});
test('a vehicle opens its spans and keeps the list',async()=>{
 const {c,calls}=fixture(b=>b.asset_id?answer([vehicle()],[span,{...span,...empty,reason:'PENDING_REVIEW'}]):answer([vehicle(),vehicle(truck,[],{fuelings:1,reason:'NO_FULL_TANK'})]));
 await c.list();await c.open(truck+'x');assert.equal(calls.length,1);
 await c.open(car);assert.deepEqual(calls[1][1],{asset_id:car});
 assert.equal(c.state.opened,car);assert.equal(c.state.vehicles.length,2);assert.deepEqual(c.state.spans.map(s=>s.reason),['','PENDING_REVIEW']);
 await c.list();assert.equal(c.state.opened,'');assert.equal(c.state.spans.length,0);
});
test('pages add vehicles once',async()=>{
 const {c,calls}=fixture(b=>b.cursor?answer([vehicle(truck)]):answer([vehicle()],[],car));
 await c.list();await c.list(c.state.period,true);assert.deepEqual(calls[1][1],{cursor:car});
 assert.deepEqual(c.state.vehicles.map(v=>v.id),[car,truck]);
 await c.list(c.state.period,true);assert.equal(calls.length,2);
 const repeated=fixture(()=>answer([vehicle()],[],car));await repeated.c.list();await repeated.c.list(repeated.c.state.period,true);assert.equal(repeated.c.state.vehicles.length,0);
});
test('a partial or impossible figure is refused, never shown',async()=>{
 for(const bad of [[vehicle(car,[{...total,spans:0,insufficient:1}])],[vehicle(car,[{...total,usage:0}])],[vehicle(car,[{...total,spans:0,insufficient:0}])],
  [vehicle(car,[{...total,basis:'KM'}])],[vehicle(car,[total],{fuelings:2})],[vehicle(car,[total],{fuelings:1,reason:'OTHER'})]]){
  const {c}=fixture(()=>answer(bad));await c.list();assert.equal(c.state.vehicles.length,0,JSON.stringify(bad));
 }
 for(const bad of [{...span,usage:1},{...span,reason:'PENDING_REVIEW'},{...span,...empty},{...span,fuelings:0},{...span,closing_reading:1}]){
  const {c}=fixture(b=>b.asset_id?answer([vehicle()],[bad]):answer());await c.list();await c.open(car);assert.equal(c.state.spans.length,0,JSON.stringify(bad));
 }
 const old=fixture(()=>({...answer(),consumption:{...answer().consumption,method_version:'v0'}}));await old.c.list();assert.equal(old.c.state.vehicles.length,0);
 const down=fixture(()=>{throw new ApiError('denied');});await down.c.list();assert.match(down.c.state.message,/recusou o acesso/);
});
test('rates use the sums and the unit of the meter',()=>{
 assert.equal(consumptionRate(600000,60000,false),'10,00 km/L');assert.equal(consumptionRate(7200,20000,true),'10,00 L/h');
});
