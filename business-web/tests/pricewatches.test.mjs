import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {PriceWatches,parseWatch}=await load('pricewatches');
const org=uuid(1),operation=uuid(3),base='/v1/orgs/'+org+'/data/',root=base+'watchlists/';
const auth=(state='ACTIVE',permissions=['data.key.manage','data.usage.read'])=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:uuid(6),state},permissions});
const watch=(patch={})=>({id:uuid(20),dataset:'market-mt',fuel:'DIESEL_S10',baseline_revision:'1',last_observed_revision:'2',active:true,...patch});
const usage=(patch={})=>({observed_at:'2026-12-22T10:00:00Z',enabled:true,term:{start:'2026-12-01T00:00:00Z',end:'2027-01-01T00:00:00Z',used:'0',ceiling:'5'},
  datasets:[{key:'market-mt',revision:'2',name:'Preços de Mato Grosso',region:'MT',method:'abastevo-metrics-v1',minimum_stations:5}],next_cursor:'',...patch});
const page=(...watchlists)=>({watchlists,next_cursor:''});
function fixture(edit={},who=auth()){
 const calls=[],lost=[];let rows=[watch()];
 const routes={list:()=>page(...rows),usage:()=>usage(),
  create:b=>{const next=watch({id:b.operation_id,fuel:b.fuel,dataset:b.dataset,baseline_revision:b.baseline_revision});rows=[...rows,next];return {watchlist:next,replayed:false};},
  disable:(b,p)=>{const id=p.split('/').at(-2);rows=rows.map(r=>r.id===id?{...r,active:false}:r);return {watchlist:rows.find(r=>r.id===id),replayed:false};},...edit};
 const c=new PriceWatches({async privatePost(p,b,s){calls.push([p,b,s]);return routes[p.endsWith('/usage/read')?'usage':p.split('/').at(-1)](b,p,s);}},()=>{},m=>lost.push(m));
 c.select(who);return {c,calls,lost,writes:()=>calls.filter(([p])=>/(?:create|disable)$/.test(p))};
}
test('watches use three exact private routes',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','create',uuid(20)+'/disable'])await api.privatePost(root+suffix,{});
 for(const suffix of ['',uuid(20),uuid(20)+'/delete','disable','list?x=1'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,3);
});
test('nothing is read before the member asks; only active watches are shown',async()=>{
 const {c,calls}=fixture({list:()=>page(watch(),watch({id:uuid(21),fuel:'ETHANOL',active:false}))});
 assert.equal(calls.length,0);await c.load();
 assert.deepEqual(c.state.watches.map(w=>w.fuel),['DIESEL_S10']);assert.equal(c.state.datasets.length,1);assert.equal(c.state.more,false);
});
test('a series is followed from the listed revision and never twice',async()=>{
 const {c,writes}=fixture();await c.load();
 await c.follow({dataset:'market-mt',fuel:'ETHANOL'},operation);
 assert.deepEqual(writes().map(([p,b])=>[p,b]),[[root+'create',{schema_version:1,operation_id:operation,dataset:'market-mt',fuel:'ETHANOL',baseline_revision:'2'}]]);
 assert.equal(c.state.watches.length,2);assert.match(c.state.message,/Acompanhamento criado/);
 await c.follow({dataset:'market-mt',fuel:'ETHANOL'},uuid(4));assert.match(c.state.message,/já acompanha/);
 for(const wrong of [{dataset:'market-sp',fuel:'ETHANOL'},{dataset:'market-mt',fuel:''},{dataset:'market-mt',fuel:'toString'}])await c.follow(wrong,uuid(4));
 assert.equal(writes().length,1);
});
test('a watch is stopped once and leaves the list',async()=>{
 const {c,writes}=fixture();await c.load();await c.stop(uuid(20),operation);
 assert.deepEqual(writes()[0].slice(0,2),[root+uuid(20)+'/disable',{schema_version:1,operation_id:operation}]);assert.deepEqual(c.state.watches,[]);
 await c.stop(uuid(20),uuid(4));assert.equal(writes().length,1);
});
test('a fuel without a sample keeps the list and asks for another one',async()=>{
 const {c}=fixture({create:()=>{throw new ApiError('denied','NOT_FOUND');}});await c.load();
 await c.follow({dataset:'market-mt',fuel:'CNG'},operation);
 assert.match(c.state.message,/não tem amostra oficial/);assert.equal(c.state.watches.length,1);assert.equal(c.retryable,false);
 const off=fixture({list:()=>{throw new ApiError('denied','NOT_FOUND');}});await off.c.load();
 assert.match(off.c.state.message,/não está disponível/);assert.equal(off.c.state.watches,null);
});
test('an unconfirmed command is repeated with the same request',async()=>{
 let broken=true;const {c,writes}=fixture({create:b=>{if(broken){broken=false;throw new ApiError('unavailable');}return {watchlist:watch({id:b.operation_id,fuel:b.fuel}),replayed:true};}});
 await c.load();await c.follow({dataset:'market-mt',fuel:'ETHANOL'},operation);assert.equal(c.retryable,true);
 await c.retry();assert.equal(c.retryable,false);assert.deepEqual(writes()[0][1],writes()[1][1]);
});
test('another member kind, a suspended company and a late answer send or show nothing',async()=>{
 const none=fixture({},auth('ACTIVE',['data.usage.read']));await none.c.load();assert.equal(none.calls.length,0);assert.equal(none.c.state.authority,null);
 const blind=fixture({},auth('ACTIVE',['data.key.manage']));await blind.c.load();assert.equal(blind.calls.length,1);assert.deepEqual(blind.c.state.datasets,[]);
 const held=fixture({},auth('SUSPENDED'));await held.c.load();await held.c.stop(uuid(20),operation);assert.equal(held.writes().length,0);
 const gate=deferred(),late=fixture({list:()=>gate.promise});const pending=late.c.load();late.c.clear();gate.resolve(page(watch()));await pending;assert.equal(late.c.state.watches,null);
 const lost=fixture({list:()=>{throw new ApiError('fresh');}});await lost.c.load();assert.equal(lost.lost.length,1);
});
test('malformed watches are refused',()=>{
 assert.equal(parseWatch(watch()).fuel,'DIESEL_S10');
 for(const bad of [{id:'x'},{dataset:'Market MT'},{fuel:'diesel'},{active:'true'},{baseline_revision:1},{baseline_revision:'3'},{last_observed_revision:'0'}])assert.throws(()=>parseWatch(watch(bad)));
});
