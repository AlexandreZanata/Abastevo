import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred, json, uuid } from './support.mjs';
const {load,cleanup}=compile(); process.on('exit',cleanup);
const {ApiError,CompanyApi}=await load('api');
const {Connections,HEADER,amounts}=await load('connections');
const org=uuid(1), id=uuid(2), approval=uuid(3), account=uuid(4), op=uuid(5);
const manage='integ.connection.manage', run='import.batch.run', review='fuel.fueling.review';
const authority={accountId:uuid(9),organization:{id:org,membershipId:uuid(10),name:'Empresa A'},permissions:[manage,run,review]};
const other={...authority,organization:{id:uuid(11),membershipId:uuid(12),name:'Empresa B'}};
const base='/v1/orgs/'+org+'/integrations/connections/', card=id+'/fuel-card/';
const at='2026-11-01T18:00:00Z';
const connection={id,label:'Conta de teste',kind:'FUEL_CARD_STATEMENT',provider:'synthetic-card',state:'ACTIVE',revision:2,changed_at:at,approval_current:true};
const list=(row=connection)=>({connections:[row],next_cursor:''});
const csv=HEADER+'\n'+uuid(6)+',,'+at+',BRL,31900\n'+uuid(7)+','+uuid(8)+','+at+',BRL,650\n';
const file=new Blob([csv]);
const rows=[{row:1,paid_centavos:31900,status:'REVIEW_REQUIRED'},{row:2,paid_centavos:650,status:'LINKED'}];
const preview={rows,preview_token:'opaque_preview-1',replayed:false};
function fixture(handler,permissions=authority.permissions){
 const calls=[],lost=[];
 const courier={privatePost(path,b,signal){calls.push([path,structuredClone(b),signal]);return handler(path.slice(base.length),b,signal);}};
 const c=new Connections(courier,()=>{},message=>lost.push(message));
 c.select({...authority,permissions});
 return {c,calls,lost};
}
test('company POST paths admit only the six connection actions and three tracker actions, never vendor, public or accounting transports',async()=>{
 const sent=[];
 const api=new CompanyApi(async(path)=>{
  if(path.endsWith('/session/read'))return json({},401);
  if(path.endsWith('/keys/login'))return json({account:{account_id:account},session:{family_id:uuid(65),access_token:'exchange'}});
  if(path.endsWith('/session/login'))return json({account_id:account,authenticated_at:at,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  sent.push(path);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','configure',id+'/activate',id+'/disable',card+'preview',card+'confirm'])await api.privatePost(base+suffix,{});
 for(const suffix of ['approvals','configure/','list?all','id/activate',id+'/delete',id+'/webhook',id+'/accounting/'+op,card+'preview/',card+'import',card+'preview?key=bad'])await assert.rejects(api.privatePost(base+suffix,{}),{kind:'denied'});
 await assert.rejects(api.privatePost('/v1/integrations/orgs/'+org+'/connections/'+id+'/accounting/'+op,{}),{kind:'denied'});
 const track='/v1/orgs/'+org+'/integrations/trackers/';
 for(const suffix of ['list','save','quality'])await api.privatePost(track+suffix,{});
 for(const suffix of ['delete','list/','ingest','save?provider=test',id+'/read'])await assert.rejects(api.privatePost(track+suffix,{}),{kind:'denied'});
 assert.equal(sent.length,9);
});
test('only the current reviewed CSV mapping leaves the browser; no card numbers, currency conversions, duplicate candidates or rounding',()=>{
 assert.deepEqual(amounts(csv),[31900,650]);
 assert.deepEqual(amounts(csv.replaceAll('\n','\r\n').replace('BRL','"BRL"')),[31900,650]);
 for(const invalid of [csv.replace('BRL','USD'),csv.replace(uuid(6),'1234567890123456'),csv.replace('31900','319.00'),
   csv.replace('31900','0001'),csv.replace('31900','0'),csv.replace('31900','1000000000001'),csv.replace(at,'2026-02-31T18:00:00Z'),
   csv.replace(at,'2026-10-31T18:00:00.000Z'),csv.replace(uuid(6),uuid(7)),csv.replace(',,',','+uuid(8)+','),
   csv.replace('currency','card_number'),HEADER+'\n',csv+' '.repeat(65536)])assert.throws(()=>amounts(invalid),{kind:'invalid'});
});
test('only an existing scoped approval can configure; lifecycle changes pin IDs and displayed revisions, including retries',async()=>{
 const configured={...connection,state:'CONFIGURED',revision:1};
 let n=0;
 const {c,calls}=fixture((p,b)=>{
   if(p==='configure'&&!n++)throw new ApiError('unavailable');
   if(p==='configure')return {connection:configured,replayed:true};
   return {connection:p.endsWith('/activate')?connection:{...connection,state:'DISABLED',revision:3},replayed:false};
 });
 await c.configure(approval,1,connection.label,id);
 assert.ok(c.retryable);await c.configure(approval,1,'other',op);await c.retry();assert.equal(c.retryable,false);
 const request={schema_version:1,operation_id:id,label:connection.label,approval_id:approval,approval_revision:1};
 assert.deepEqual(calls.map(x=>x.slice(0,2)),Array(2).fill([base+'configure',request]));
 await c.set(id,'activate',op);await c.set(id,'activate',uuid(19));await c.set(id,'disable',uuid(18));
 assert.deepEqual(calls.slice(2).map(x=>x[1]),[{schema_version:1,operation_id:op,revision:1},{schema_version:1,operation_id:uuid(18),revision:2}]);
 assert.equal(c.state.items[0].state,'DISABLED');assert.ok(!JSON.stringify(c.state).includes(approval));
});
test('withdrawn, disabled, unregistered or restricted connectors never authorize a statement; removal stays possible',async()=>{
 for(const patch of [{approval_current:false},{state:'DISABLED'},{state:'DEGRADED'},{kind:'TELEMATICS'},{kind:'FISCAL_LOOKUP',state:'CONFIGURED'}]){
  const {c,calls}=fixture(()=>list({...connection,...patch})); await c.list();await c.preview(id,account,file,op);assert.equal(calls.length,1);
  if(!c.state.items[0].current||patch.kind==='FISCAL_LOOKUP'){await c.set(id,'activate',op);assert.equal(calls.length,1);}
 }
 for(const permissions of [[],[run],[review],[manage],[manage,run],[manage,review]]){
  const {c,calls}=fixture(()=>list(),permissions);await c.list();await c.preview(id,account,file,op);
  assert.equal(calls.length,permissions.includes(manage)?1:0);
 }
 const {c,calls}=fixture(()=>preview,[run,review]);
 await c.list();await c.configure(approval,1,'n',op);await c.preview(id,account,file,op);assert.equal(calls.length,1);
 const denied=fixture(()=>list({...connection,approval_current:false}));await denied.c.list();
 assert.ok(denied.c.permits(denied.c.state.items[0],'disable'));
});
test('private preview and explicit confirmation bind the exact file, source and outcomes. Unknown acknowledgements retain the same operation',async()=>{
 let attempt=0;
 const {c,calls}=fixture(p=>{
   if(p==='list')return list();
   if(p.endsWith('/preview'))return preview;
   if(!attempt++)throw new ApiError('unavailable');
   return {rows,replayed:true};
 });
 await c.list();await c.confirm();await c.preview(id,account,file,op);
 assert.equal(c.state.phase,'preview');assert.equal(c.state.rows.length,2);assert.equal(calls.length,2);
 for(const value of [preview.preview_token,csv,account,uuid(6)])assert.ok(!JSON.stringify(c.state).includes(value));
 await c.list();await c.set(id,'disable',uuid(99));assert.equal(calls.length,2);
 await c.confirm();assert.ok(c.retryable);await c.retry();await c.confirm();
 const request={schema_version:1,operation_id:op,source_account_id:account,csv};
 assert.deepEqual(calls.slice(1).map(v=>v.slice(0,2)),[[base+card+'preview',request],...Array(2).fill([base+card+'confirm',{...request,preview_token:preview.preview_token}])]);
 assert.equal(c.state.phase,'confirmed'); c.discard();assert.equal(c.state.rows.length,0);
});
test('hidden fields, mismatched responses, invalid UTF-8 and tampering never become actionable previews',async()=>{
 const bad=fixture(()=>list({...connection,credential_ref:uuid(39)}));await bad.c.list();assert.equal(bad.c.state.items.length,0);
 for(const response of [{...preview,preview_token:'https://invalid.invalid'},{...preview,rows:rows.slice(0,1)},
  {...preview,rows:[{...rows[0],paid_centavos:1},rows[1]]},{...preview,rows:[{...rows[0],status:'APPROVED'},rows[1]]}]){
  const {c,calls}=fixture(()=>response,[run,review]);await c.preview(id,account,file,op);await c.confirm();
  assert.equal(calls.length,1);assert.equal(c.state.rows.length,0);
 }
 const {c,calls}=fixture(()=>preview,[run,review]);
 for(const file of [new Blob([new Uint8Array([255,255])]),new Blob(['x'.repeat(65537)]),new Blob(['invalid data'])])await c.preview(id,account,file,op);
 assert.equal(calls.length,0);
});
test('scope cancellation fences file reads, previews and confirmations; refusals clear proof and metadata',async()=>{
 for(const stage of ['input','preview','confirm']){
  const wait=deferred();
  const {c,calls}=fixture(path=>stage==='preview'||path.endsWith('/confirm')?wait.promise:preview,[run,review]);
  const input=stage==='input'?{size:1,arrayBuffer:()=>wait.promise}:file;
  let pending=c.preview(id,account,input,op);
  if(stage==='confirm'){await pending;pending=c.confirm();}
  if(stage==='preview')await new Promise(resolve=>setImmediate(resolve));
  c.select(other);wait.resolve(stage==='input'?await file.arrayBuffer():stage==='preview'?preview:{rows,replayed:false});
  await pending;await c.confirm();assert.equal(c.state.rows.length,0);assert.equal(c.state.authority.organization.id,other.organization.id);
  assert.equal(calls.length,stage==='input'?0:stage==='preview'?1:2);
 }
 for(const kind of ['conflict','denied','invalid','fresh']){
  const {c,calls,lost}=fixture(path=>{if(path.endsWith('/confirm'))throw new ApiError(kind);return preview;},[run,review]);
  await c.preview(id,account,file,op);await c.confirm();await c.confirm();
  assert.equal(c.retryable,false);assert.equal(calls.length,2);assert.equal(c.state.rows.length,0);assert.equal(lost.length,kind==='fresh'?1:0);
 }
});

const fleetPath='/v1/orgs/'+org+'/fleet/assets/list',gpsPath='/v1/orgs/'+org+'/integrations/trackers/';
const read='fleet.asset.read';
const vehicle=i=>({id:uuid(i),name:'Veículo '+i,kind:'VEHICLE',state:'ACTIVE',revision:1,data_mode:'SYNTHETIC',
 unit_id:uuid(42),category:{id:uuid(11),label:'Caminhão'},fleet_number:'F-'+i,plate:'',serial_number:'',usage_basis:'KM',tanks:[],expected_consumption:[]});
const details={asset_id:uuid(56),provider:'gps-teste',label:'Rastreador CD',device_code:'GPS_56-01',expected_seconds:15};
const gps={...connection,id:uuid(61),label:'Telemetria CD',provider:details.provider,kind:'TELEMATICS',revision:3};
const tracker={...details,id:uuid(51),revision:1,asset_label:'Veículo 56',changed_at:at,last_received_at:null,connection:gps};
const listTrackers=(items=[tracker],cursor='')=>({trackers:items,next_cursor:cursor});
function tracking(handler,permissions=[manage,read]){
 const calls=[];
 const c=new Connections({privatePost(path,body,signal){
  calls.push({path,body:structuredClone(body),signal});
  if(path===fleetPath)return {items:[vehicle(56),vehicle(57)],next_cursor:''};
  return handler(path,body,signal);
 }},()=>{},()=>{});
 c.select({...authority,permissions});
 return {c,calls};
}
test('vehicle coverage only reports an uncovered vehicle after the last tracker page and only with both company permissions',async()=>{
 for(const permissions of [[],[manage],[read]]){
  const {c,calls}=tracking(()=>listTrackers(),permissions);
  c.select({...authority,permissions,scoped:[manage,read]});
  await c.loadTrackers(); await c.saveTracker(details,uuid(99));
  assert.equal(calls.length,0);
 }
 const {coverage}=await load('trackers');
 const {c,calls}=tracking((_p,b)=>b.cursor?listTrackers([]):listTrackers([tracker],'next'));
 await c.loadTrackers();
 assert.deepEqual(calls.find(r=>r.path===fleetPath).body,{state:'ACTIVE',kind:'VEHICLE',limit:20});
 assert.deepEqual(coverage(c.state.board).map(row=>row.state),['covered','unknown']);
 await c.loadTrackers('trackers');
 assert.equal(calls.at(-1).body.cursor,'next');
 assert.deepEqual(coverage(c.state.board).map(row=>row.state),['covered','missing']);
 for(const connection of [null,{...gps,state:'DISABLED'},{...gps,approval_current:false}]){
  const f=tracking(()=>listTrackers([{...tracker,connection}]));
  await f.c.loadTrackers();
  assert.equal(coverage(f.c.state.board)[0].state,'pending');
 }
});
test('tracker saves use the selected active vehicle, pin the reviewed identity on edit and reuse the exact command after silence',async()=>{
 let attempt=0;
 const {c,calls}=tracking((p,b)=>{
  if(p===gpsPath+'list') return listTrackers([]);
  assert.equal(p,gpsPath+'save');
  if(!attempt++)throw new ApiError('unavailable');
  return {tracker:b.tracker_id?{...tracker,expected_seconds:30,revision:2}:tracker,replayed:!b.tracker_id};
 });
 await c.loadTrackers();
 for(const patch of [{device_code:'A/key'},{provider:'in valid'},{expected_seconds:2},{expected_seconds:3601},{expected_seconds:5.5},
  {asset_id:uuid(66)},{label:'á'.repeat(51)}]){
  await c.saveTracker({...details,...patch},uuid(51));
 }
 assert.equal(calls.length,2);
 await c.saveTracker(details,uuid(51));assert.ok(c.retryable);
 await c.saveTracker(details,uuid(55));await c.retry();
 assert.deepEqual(calls.slice(2).map(r=>r.body),Array(2).fill({...details,schema_version:1,operation_id:uuid(51)}));
 const before=c.state.board.items[0];
 for(const patch of [{asset_id:uuid(57)},{device_code:'other'},{provider:'other'}]){
  await c.saveTracker({...details,...patch},uuid(52),before);
 }
 await c.saveTracker({...details,expected_seconds:30},uuid(52),before);
 assert.equal(calls.length,5);
 assert.deepEqual(calls.at(-1).body,{...details,expected_seconds:30,tracker_id:tracker.id,revision:1,schema_version:1,operation_id:uuid(52)});
 await c.saveTracker(details,uuid(53),before);
 assert.equal(calls.length,5);
 assert.equal(c.state.board.items[0].expected_seconds,30);
});
test('one scoped receipt probe never converts silence or a clock mismatch into an online claim',async()=>{
 const {reception}=await load('trackers');
 const {c,calls}=tracking((_path,b)=>listTrackers([b.asset_id?{...tracker,last_received_at:at}:tracker]));
 await c.loadTrackers();
 assert.equal(reception(c.state.board.items[0],Date.parse(at)),'never');
 await c.probeTracker(c.state.board.items[0]);
 assert.deepEqual(calls.at(-1).body,{asset_id:tracker.asset_id,limit:1});
 const fix=c.state.board.items[0];
 const after=(ms,row=fix)=>reception(row,Date.parse(at)+ms);
 // The delivery, the answer and a computer clock a few seconds off are no fault of the device.
 for(const [seconds,limit] of [[3,16000],[15,40000]]){
  assert.equal(after(limit,{...fix,expected_seconds:seconds}),'recent');
  assert.equal(after(limit+1,{...fix,expected_seconds:seconds}),'late');
 }
 assert.equal(after(-30000),'recent');
 assert.equal(after(-30001),'clock');
 assert.equal(reception({...fix,connection:null},Date.parse(at)),'inactive');
 assert.equal(reception({...fix,connection:{...fix.connection,current:false}},Date.parse(at)),'inactive');
});
test('tracker details reject unrequested references and identity drift and never survive context loss',async()=>{
 for(const patch of [{credential_ref:uuid(991)},{device_code:'bad key'},{expected_seconds:0},{last_received_at:'not an instant'},
  {connection:{...gps,provider:'other'}},{connection:{...gps,kind:'FISCAL_LOOKUP'}}]){
  const {c}=tracking(()=>listTrackers([{...tracker,...patch}])); await c.loadTrackers();
  assert.equal(c.state.board,null);
 }
 for(const action of ['stale','denied','invalid']){
  const wait=deferred();
  const {c}=tracking((_p,b)=>b.asset_id?wait.promise:listTrackers());
  await c.loadTrackers();
  const pending=c.probeTracker(c.state.board.items[0]);
  if(action==='stale'){c.select(other);wait.resolve(listTrackers());}
  if(action==='denied')wait.reject(new ApiError('denied'));
  if(action==='invalid')wait.resolve(listTrackers([{...tracker,id:uuid(67)}]));
  await pending;
  assert.equal(c.state.board,null);
 }
});
test('activation from a tracker checks the connection revision and updates both incident and coverage views',async()=>{
 const pending={...gps,state:'CONFIGURED',revision:2};
 const {c,calls}=tracking(p=>p===base+'list'?list(pending):p===gpsPath+'list'?listTrackers([{...tracker,connection:pending}]):{connection:gps,replayed:false});
 await c.list();await c.loadTrackers();
 await c.set(gps.id,'activate',uuid(33));
 assert.equal(calls.at(-1).path,base+gps.id+'/activate');
 assert.equal(calls.at(-1).body.revision,2);
 assert.equal(c.state.items[0].state,'ACTIVE');
 assert.equal(c.state.board.items[0].connection.state,'ACTIVE');
});
test('provider response queue puts expired approvals and degraded channels first, with accent insensitive local filtering',async()=>{
 const {incidents}=await load('trackers');
 const {c}=fixture(()=>list());
 await c.list();
 const active=c.state.items[0];
 const rows=[active,{...active,id:uuid(222),state:'DEGRADED',label:'Filial São Paulo'},{...active,id:uuid(223),current:false,provider:'outro'}];
 assert.deepEqual(incidents(rows,'','','attention').map(v=>v.id),[uuid(223),uuid(222)]);
 assert.deepEqual(incidents(rows,'sao',active.provider,'').map(v=>v.id),[uuid(222)]);
 assert.deepEqual(incidents(rows,'','outro','').map(v=>v.id),[uuid(223)]);
});

test('replacement requires a current disabled connection, explicit intent, different equipment and both revisions',async()=>{
 const changed={...details,device_code:'GPS-56-02'};
 const disabled={...gps,state:'DISABLED'};
 const replacement={...tracker,...changed,id:uuid(77),connection:disabled};
 for(const connection of [null,gps,{...disabled,approval_current:false},disabled]){
  const {c,calls}=tracking(p=>p===gpsPath+'list'?listTrackers([{...tracker,connection}]):{tracker:replacement,replayed:false});
  await c.loadTrackers();
  const before=c.state.board.items[0];
  await c.saveTracker(changed,uuid(77),undefined,true);
  await c.saveTracker(details,uuid(77),before,true);
  await c.saveTracker({...changed,asset_id:uuid(57)},uuid(77),before,true);
  await c.saveTracker({...changed,provider:'other'},uuid(77),before,true);
  if(connection)await c.saveTracker(changed,uuid(77),before);
  assert.equal(calls.length,2);
  await c.saveTracker(changed,uuid(77),before,true);
  if(connection!==disabled){assert.equal(calls.length,2);continue;}
  assert.deepEqual(calls.at(-1).body,{...changed,schema_version:1,operation_id:uuid(77),tracker_id:tracker.id,revision:1,
   replace_connection_revision:disabled.revision});
  assert.deepEqual(c.state.board.items.map(t=>t.id),[uuid(77)]);
  assert.equal(c.state.board.items[0].connection.state,'DISABLED');
 }
});
test('replaying an acknowledged write after another manager changed the tracker requests a fresh inventory',async()=>{
 const {c}=tracking(p=>p===gpsPath+'list'?listTrackers([]):{tracker:{...tracker,label:'Mais recente',revision:2},replayed:true});
 await c.loadTrackers();await c.saveTracker(details,tracker.id);
 assert.equal(c.retryable,false);
 assert.equal(c.state.board,null);
 assert.match(c.state.message,/cadastro já mudou/i);
});

test('a newly saved device may reappear after the inventory cursor without hiding another vehicle',async()=>{
 const existing={...tracker,id:uuid(20),asset_id:uuid(57),asset_label:'Veículo 57',connection:null,device_code:'OLD'};
 const {c}=tracking((p,b)=>p===gpsPath+'save'?{tracker,replayed:false}:
  b.cursor?listTrackers([tracker]):listTrackers([existing],'more'));
 await c.loadTrackers(); await c.saveTracker(details,tracker.id);
 assert.equal(c.state.board.items.length,2);
 await c.loadTrackers('trackers');
 assert.deepEqual(c.state.board.items.map(t=>t.id).sort(),[existing.id,tracker.id]);
 assert.equal(c.state.board.cursor,'');
});

test('switching to PILOT clears tracker data and blocks tracker requests without removing general connections',async()=>{
 const {c,calls}=tracking(path=>path===base+'list'?list():listTrackers());
 await c.loadTrackers();
 const tracker=c.state.board.items[0];
 const pilot={...c.state.authority,organization:{...authority.organization,dataMode:'PILOT'}};
 c.select(pilot);
 assert.equal(c.state.board,null);
 const count=calls.length;
 await c.loadTrackers();await c.probeTracker(tracker);await c.saveTracker(details,uuid(78),tracker);
 await c.list();
 assert.deepEqual(calls.slice(count).map(v=>v.path),[base+'list']);
 assert.equal(c.hardware,false);
 assert.equal(c.manage,true);
 assert.equal(c.state.items[0].id,id);
 c.select({...pilot,organization:{...pilot.organization,dataMode:'SYNTHETIC'}});
 assert.equal(c.hardware,true);
});

test('quality compares one period across trackers, rejects invented coverage, and clears the sample after a scope change',async()=>{
 const end=Date.parse('2026-09-01T12:00:00Z');
 const row={tracker_id:tracker.id,asset_id:details.asset_id,asset_label:tracker.asset_label,provider:tracker.provider,expected:10,
  received:8,missing:2,samples:13,sufficient:true,coverage_permille:800,mean_delay_ms:965,peak_delay_ms:1200};
 const call=patch=>tracking((p,b)=>p===gpsPath+'list'?listTrackers():{items:[{...row,...patch}]});
 const {c,calls}=call({});
 await c.loadTrackers();
 await c.compareQuality([uuid(100)],8,end);await c.compareQuality([row.asset_id,row.asset_id],8,end);
 await c.compareQuality([row.asset_id],169,end);
 assert.equal(calls.length,2);
 await c.compareQuality([row.asset_id],8,end);
 assert.equal(calls.at(-1).path,gpsPath+'quality');
 assert.deepEqual(calls.at(-1).body,{asset_ids:[row.asset_id],starts_at:'2026-09-01T04:00:00.000Z',ends_at:'2026-09-01T12:00:00.000Z'});
 assert.deepEqual(c.state.board.quality.rows,[row]);c.clear();assert.equal(c.state.board,null);
 for (const patch of [{received:11},{asset_id:uuid(99)},{coverage_permille:802},{peak_delay_ms:-2},{sufficient:false},{lat_e7:10}]){
  const {c}=call(patch);await c.loadTrackers();await c.compareQuality([row.asset_id],8,end);assert.equal(c.state.board,null);
 }
});

test('a reception probe or a registry page cannot restore an old signal comparison', async () => {
 for (const action of ['probe','page']) {
  const {c}=tracking((p,b)=>p===gpsPath+'quality'?{items:[]}:
   b.cursor?listTrackers([]):listTrackers([tracker],b.asset_id?'':'continue'));
  await c.loadTrackers();
  await c.compareQuality([tracker.asset_id],8);
  assert.ok(c.state.board.quality);
  if(action==='probe') await c.probeTracker(c.state.board.items[0]);
  else await c.loadTrackers('trackers');
  assert.equal(c.state.board.quality,undefined);
  assert.equal(c.state.board.items[0].id,tracker.id);
 }
});

test('signal filter changes cancel late results without clearing the roster or weakening access checks', async () => {
 for (const outcome of ['late','unavailable','denied','switch']) {
  const wait=deferred();
  let requests=0;
  const {c,calls}=tracking(p=>p===gpsPath+'list'?listTrackers():++requests===1?wait.promise:{items:[]});
  await c.loadTrackers();
  const pending=c.compareQuality([tracker.asset_id],8);
  const signal=calls.at(-1).signal;
  if(outcome==='switch') c.select({...other,permissions:[manage,read]});
  else c.clearQuality();
  if(outcome==='late'||outcome==='switch') wait.resolve({items:[]});
  else wait.reject(new ApiError(outcome));
  await pending;
  assert.equal(signal.aborted,true);
  assert.equal(c.locked,false);
  if(outcome==='switch'||outcome==='denied'){
   assert.equal(c.state.board,null);
   if(outcome==='switch') assert.equal(c.state.authority.organization.id,other.organization.id);
   continue;
  }
  assert.equal(c.state.board.quality,undefined);
  assert.equal(c.state.board.items.length,1);
  await c.compareQuality([tracker.asset_id],1);
  assert.ok(c.state.board.quality);
  c.clearQuality();
  assert.equal(c.state.board.quality,undefined);
 }
});
