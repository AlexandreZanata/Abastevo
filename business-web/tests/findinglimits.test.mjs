import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {FindingLimits,parseLimits}=await load('findinglimits');
const org=uuid(1),operation=uuid(3),root='/v1/orgs/'+org+'/intelligence/settings/';
const auth=(state='ACTIVE',...permissions)=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:uuid(6),state},permissions:permissions.length?permissions:['org.settings.manage']});
const ranges={duplicate_window_minutes:[5,1440],max_speed_kmh:[80,200],tank_tolerance_percent:[0,20],outlier_threshold_percent:[10,50],doc_quantity_tolerance_percent:[0,5],doc_date_tolerance_days:[0,7],price_threshold_percent:[1,30],price_min_diff_cents:[0,50000],late_entry_days:[0,90],min_sample_intervals:[2,10],missing_reading_days:[7,90]};
const values={duplicate_window_minutes:30,max_speed_kmh:150,tank_tolerance_percent:5,outlier_threshold_percent:20,doc_quantity_tolerance_percent:1,doc_date_tolerance_days:1,price_threshold_percent:5,price_min_diff_cents:1000,late_entry_days:7,min_sample_intervals:3,missing_reading_days:30};
const settings=(patch={})=>({data_mode:'SYNTHETIC',settings:{revision:0,reference_source:'COMMUNITY',enabled_types:['FT-001','FT-002','FT-003','FT-004','FT-005'],...values,
  limits:Object.fromEntries(Object.entries(ranges).map(([k,[min,max]])=>[k,{min,max}])),...patch}});
const input={values:{duplicate_window_minutes:'10',tank_tolerance_percent:'0',outlier_threshold_percent:'35',late_entry_days:'15',min_sample_intervals:'4',missing_reading_days:'21'},types:['FT-001','FT-004']};
function fixture(handler,who=auth()){
 const calls=[],lost=[];
 const c=new FindingLimits({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
// The guide and the contract each keep their own copy of the limits, and the
// panel refuses an answer without one of them.
test('BR-KPI-016: the guide and the contract have every limit that the panel reads',()=>{
 const script=`import ast,json,sys
tree=ast.parse(open(sys.argv[1]).read())
names={}
exec(compile(ast.Module([n for n in tree.body if isinstance(n,ast.FunctionDef) and n.name=='settings'],[]),'guide','exec'),names)
print(json.dumps(names['settings']()))`;
 const guide=JSON.parse(execFileSync('python3',['-c',script,fileURLToPath(new URL('../scripts/guide_finance.py',import.meta.url))],{encoding:'utf8'}));
 assert.deepEqual(Object.keys(guide.limits).sort(),Object.keys(ranges).sort());
 assert.deepEqual(parseLimits({data_mode:'SYNTHETIC',settings:guide}).ranges,parseLimits(settings()).ranges);
});
test('finding limits use two exact private routes',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['read','save'])await api.privatePost(root+suffix,{});
 for(const suffix of ['','read/','save?x=1','delete'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,2);
});
test('a change keeps every value the panel does not offer and names the revision it read',async()=>{
 let revision=0;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/save')){revision++;return {settings:{},replayed:false,data_mode:'SYNTHETIC'};}
  return settings(revision?{revision,duplicate_window_minutes:10}:{});
 });
 await c.load();assert.match(c.state.message,/limites iniciais/);
 await c.save(input,operation);
 assert.deepEqual(calls[1].slice(0,2),[root+'save',{schema_version:1,operation_id:operation,...values,duplicate_window_minutes:10,tank_tolerance_percent:0,outlier_threshold_percent:35,late_entry_days:15,min_sample_intervals:4,missing_reading_days:21,reference_source:'COMMUNITY',enabled_types:['FT-001','FT-004','FT-005']}]);
 assert.equal(c.state.settings.revision,1);assert.match(c.state.message,/Limites salvos/);
 await c.save(input,uuid(4));assert.equal(calls[3][1].revision,1);
});
test('a value outside the range the server gave is not sent',async()=>{
 const {c,calls}=fixture(()=>settings());
 await c.load();
 for(const wrong of ['4','1441','','10.5','-10','1e2','abc'])await c.save({...input,values:{...input.values,duplicate_window_minutes:wrong}},operation);
 assert.equal(calls.length,1);assert.match(c.state.message,/de 5 a 1440/);
});
test('no check chosen is refused instead of turning every one on',async()=>{
 const {c,calls}=fixture(()=>settings({enabled_types:['FT-001']}));
 await c.load();await c.save({...input,types:[]},operation);
 assert.equal(calls.length,1);assert.match(c.state.message,/pelo menos uma/);
});
test('a stale revision clears the form and never sends the change twice',async()=>{
 const {c,calls}=fixture(p=>{if(p.endsWith('/save'))throw new ApiError('conflict','CONFLICT');return settings({revision:2});});
 await c.load();await c.save(input,operation);
 assert.equal(calls.length,2);assert.equal(c.state.settings,null);assert.match(c.state.message,/mudou/);assert.equal(c.retryable,false);
});
test('an unconfirmed change is retried with the same request',async()=>{
 let tries=0;
 const {c,calls}=fixture(p=>{if(p.endsWith('/save')){if(!tries++)throw new ApiError('unavailable');return {replayed:true};}return settings({revision:tries});});
 await c.load();await c.save(input,operation);assert.equal(c.retryable,true);
 await c.retry();assert.deepEqual(calls[1][1],calls[2][1]);assert.equal(c.state.settings.revision,2);
});
test('only who manages the settings of an active company changes them, and another company drops a late answer',async()=>{
 const reader=fixture(()=>settings(),auth('ACTIVE','org.settings.read'));await reader.c.load();assert.equal(reader.calls.length,0);
 const closed=fixture(()=>settings(),auth('SUSPENDED'));await closed.c.load();await closed.c.save(input,operation);assert.equal(closed.calls.length,1);
 const late=deferred(),moved=fixture(()=>late.promise),read=moved.c.load();
 moved.c.clear();late.resolve(settings());await read;assert.equal(moved.c.state.settings,null);assert.equal(moved.calls[0][2].aborted,true);
});
test('an incomplete or contradictory answer is never shown',()=>{
 assert.equal(parseLimits(settings()).values.max_speed_kmh,150);
 for(const patch of [{revision:-1},{revision:undefined},{duplicate_window_minutes:4},{price_min_diff_cents:'1000'},{enabled_types:['FT-007']},{enabled_types:['FT-001','FT-001']},{reference_source:'OTHER'},{limits:{}}])assert.throws(()=>parseLimits(settings(patch)));
 assert.throws(()=>parseLimits({...settings(),data_mode:'REAL'}));
});
test('a period is checked once, with the two counts the server answered',async()=>{
 const {c,calls}=fixture(p=>p.endsWith('/decide')?{result:{raised_count:1,superseded_count:2},replayed:false,data_mode:'SYNTHETIC'}:settings({revision:1}),auth('ACTIVE','org.settings.manage','find.finding.resolve'));
 await c.load();
 for(const [from,to] of [['','2026-11-20'],['2026-11-21','2026-11-20'],['2025-01-01','2026-11-20'],['2026-02-30','2026-03-01']])await c.detect(from,to,operation);
 assert.equal(calls.length,1);
 await c.detect('2026-11-01','2026-11-20',operation);
 assert.deepEqual(calls[1].slice(0,2),['/v1/orgs/'+org+'/intelligence/findings/decide',{schema_version:1,operation_id:operation,action:'REPROCESS',period_start:'2026-11-01',period_end:'2026-11-20'}]);
 assert.match(c.state.message,/1 achado novo e 2 retirados/);assert.equal(c.state.settings.revision,1);
 const reader=fixture(()=>settings());await reader.c.load();await reader.c.detect('2026-11-01','2026-11-20',operation);assert.equal(reader.calls.length,1);
});
