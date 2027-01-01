import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { compile, uuid, json, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { Reports, FORMATS, parameters } = await load('exports');

const account = uuid(1), org = uuid(2), id = uuid(3), op = uuid(4);
const authority = {accountId:account, organization:{id:org,name:'Empresa A',membershipId:uuid(5)}, permissions:['rpt.export.run','fleet.asset.read','audit.event.read']};
const other = {...authority, organization:{id:uuid(77),name:'Empresa B',membershipId:uuid(78)}};
const root = '/v1/orgs/'+org+'/reports/exports/';
const at = '2026-11-01T00:00:00Z', expires = '2099-11-08T00:00:00Z', kind = 'fleet.asset_list.csv';
const sha = value => createHash('sha256').update(value).digest('hex');
const digest = (tenant, fields = {}) => sha(JSON.stringify(['orgexport.parameters.v1',tenant,kind,JSON.stringify(fields)]));
const bytes = Buffer.from([80,75,3,4,13,10,0,255]);
const file = {export_id:id,media_type:'application/zip',sha256:sha(bytes),row_count:3,byte_count:bytes.length};
const content = {...file,content_base64:bytes.toString('base64')};
const access = {export_id:id,capability:'opaque_binding-1',expires_at:expires};
const ready = {...file,kind,state:'READY',requested_at:at,as_of:at,ready_at:at,expires_at:expires,failed_at:null,expired_at:null,
  failure_code:null,attempts:1,max_attempts:3,data_mode:'SYNTHETIC',parameters:{},parameters_digest:digest(org)};
const queued = {...ready,state:'QUEUED',attempts:0,ready_at:null,expires_at:null,sha256:null,row_count:null,byte_count:null,media_type:null};
const page = (job = ready) => ({items:[job],next_cursor:''});
const audit = {id:uuid(8),category:'AUDIT',actor_id:account,target_type:'export',target_id:id,action:'export.requested',occurred_at:at};
const events = {events:[audit],data_mode:'SYNTHETIC'};
const fixture = (handler = async()=>page(), get = async()=>content, member = authority) => {
  const calls = [], saved = [], lost = [];
  const api = {authenticated:true,privatePost:async(...args)=>{calls.push(args);return handler(...args);},
    privateExport:async(...args)=>{calls.push(args);return get(...args);}};
  const r = new Reports(api,()=>{},message=>lost.push(message),(blob,name)=>saved.push({blob,name}));
  r.select(member);
  return {r,calls,saved,lost,api};
};
async function signed(handler) {
  const calls = [], csrf = 'abv_company_csrf_'+'a'.repeat(64);
  const api = new CompanyApi(async(path, init)=>{
    if(path.endsWith('/session/read')) return json({},401);
    if(path.endsWith('/keys/login')) return json({account:{account_id:account},session:{family_id:uuid(7),access_token:'exchange'}});
    if(path.endsWith('/session/login')) return json({account_id:account,authenticated_at:at,expires_at:expires,csrf_token:csrf});
    calls.push({path,init});
    return handler(path,init);
  });
  await api.signIn('synthetic');
  return {api,calls,csrf};
}
test('only explicit report paths are reachable, with a fresh same-session grant in the body only', async()=>{
  const {api,calls,csrf} = await signed(path=>json(path.endsWith('/access')?access:content));
  for(const suffix of ['list','request',id+'/read']) await api.privatePost(root+suffix,{});
  for(const suffix of ['list?all','request/','../request',id+'/read/',id+'/access',id+'/content',id+'/url','not-an-id/read']) {
    await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
    await assert.rejects(api.privateContent(root+suffix,{}),{kind:'denied'});
  }
  await assert.rejects(api.privateExport(org,'../'+id,new AbortController().signal),{kind:'denied'});
  assert.equal(calls.length,3);
  const data = await api.privateExport(org,id,new AbortController().signal);
  assert.deepEqual(data,content);
  assert.deepEqual(calls.slice(-2).map(x=>x.path),[root+id+'/access',root+id+'/content']);
  assert.deepEqual(calls.slice(-2).map(x=>JSON.parse(x.init.body)),[{}, {capability:access.capability}]);
  for(const {init,path} of calls){
    assert.equal(init.credentials,'same-origin'); assert.equal(init.cache,'no-store'); assert.equal(init.redirect,'error');
    assert.equal(init.headers['X-CSRF'],csrf); assert.equal(init.method,'POST'); assert.ok(!path.includes(access.capability));
  }
});
test('swapped grants, returned links, expired capabilities, foreign files and a replaced session cannot cross requests',async()=>{
  for(const patch of [{export_id:uuid(90)},{org_id:other.organization.id},{url:'https://invalid.invalid/'},{capability:'https://invalid.invalid/'},
    {capability:'a'.repeat(2049)},{expires_at:'2000-01-01T00:00:00Z'}]){
    const {api,calls}=await signed(()=>json({...access,...patch}));
    await assert.rejects(api.privateExport(org,id,new AbortController().signal));
    assert.equal(calls.length,1);
  }
  for(const patch of [{export_id:uuid(90)},{organization_id:other.organization.id},{href:'https://invalid.invalid/'}]){
    const {api}=await signed(path=>json(path.endsWith('/access')?access:{...content,...patch}));
    await assert.rejects(api.privateExport(org,id,new AbortController().signal));
  }
  for(const end of ['forget','abort']){
    const control=new AbortController(), wait=deferred();
    const {api,calls}=await signed(()=>wait.promise);
    const pending=api.privateExport(org,id,control.signal);
    if(end==='forget') api.forget(); else control.abort();
    wait.resolve(json(access)); await assert.rejects(pending); assert.equal(calls.length,1);
  }
});
test('BR-RPT-007 the accounting table states its basis and is saved with its manifest', async()=>{
  const member={...authority,permissions:['rpt.export.run','exp.expense.read']};
  const kind='fin.accounting_competence.csv', parameters={basis:'COMPETENCE',layout_version:1,period_end:'2026-11-30',period_start:'2026-11-01'};
  const parameters_digest=sha(JSON.stringify(['orgexport.parameters.v1',org,kind,JSON.stringify(parameters)]));
  const plain={...ready,kind,parameters,parameters_digest,media_type:'text/csv'};
  const manifest={schema:'orgexport.accounting.v1',kind,export_id:id,organization_id:org,organization_name:'Empresa A',organization_time_zone:'America/Cuiaba',
    requester_membership_id:uuid(5),as_of:at,generated_at:'2026-11-01T00:00:02Z',filters:parameters,review_basis:'APPROVED_ONLY',review_basis_label:'somente aprovados',
    row_count:3,files:[{name:'accounting_competence.csv',rows:3,bytes:bytes.length,sha256:sha(bytes)}]};
  const open=async job=>{const f=fixture(path=>path.endsWith('/list')?page(job):job,undefined,member);await f.r.list();await f.r.read(id);return f;};
  const {r,saved,calls}=await open({...plain,manifest}), asked=calls.length;
  assert.deepEqual([r.state.job.manifest.basis,r.state.job.manifest.zone,r.state.job.manifest.generated],['somente aprovados','America/Cuiaba','2026-11-01T00:00:02Z']);
  r.saveManifest();
  assert.equal(calls.length,asked);
  assert.equal(saved[0].name,'abastevo-2026-11-01-competencia-manifesto.json');
  assert.deepEqual(JSON.parse(await saved[0].blob.text()),manifest);
  // An earlier server sends none, and the table can still be downloaded.
  const before=await open(plain); before.r.saveManifest();
  assert.equal(before.r.state.job.manifest,null);assert.equal(before.saved.length,0);assert.equal(before.r.downloadable,true);
  // A manifest about another file, company, period or format is not believed.
  for(const wrong of [{export_id:uuid(9)},{organization_id:uuid(77)},{row_count:4},{files:[{...manifest.files[0],sha256:'0'.repeat(64)}]},{files:[]},
    {filters:{...parameters,period_end:'2026-10-31'}},{schema:'orgexport.list.v1'},{as_of:'2026-11-02T00:00:00Z'},{review_basis_label:''}]){
    const f=await open({...plain,manifest:{...manifest,...wrong}});
    assert.equal(f.r.state.job,null,JSON.stringify(wrong));
  }
  assert.equal((await open({...queued,kind,parameters,parameters_digest,manifest})).r.state.job,null);
});
test('B-BR-FIS-256 all four accountant downloads identify the whole company in the ZIP name', async()=>{
  const member={...authority,features:['fiscal'],permissions:['rpt.export.run','fin.payment.record','fiscal.ledger.read']};
  const names=new Set();
  for(const kind of ['fiscal.entries.csv','fiscal.income_statement.csv','fiscal.open_balance.csv','fiscal.cash.csv']){
    const parameters=kind==='fiscal.open_balance.csv'?{}:{from:'2026-11',to:'2026-12'};
    const parameters_digest=sha(JSON.stringify(['orgexport.parameters.v1',org,kind,JSON.stringify(parameters)]));
    const job={...ready,kind,parameters,parameters_digest};
    const {r,saved}=fixture(path=>path.endsWith('/list')?page(job):job,undefined,member);
    await r.list();await r.read(id);await r.download();
    assert.equal(saved.length,1,kind);
    assert.match(saved[0].name,/-empresa-inteira\.zip$/);
    names.add(saved[0].name);
  }
  assert.equal(names.size,4);
});

test('formats require their own explicit read hints, strict filters and explicit accounting periods',async()=>{
  assert.equal(Object.keys(FORMATS).length,15);
  const {r,calls}=fixture();
  assert.deepEqual(parameters(kind,{kind:'VEHICLE',state:'ACTIVE'}),{kind:'VEHICLE',state:'ACTIVE'});
  assert.deepEqual(parameters('fin.accounting_cash.csv',{period_start:'2026-12-01',period_end:'2026-12-31'}),
    {period_start:'2026-12-01',period_end:'2026-12-31',basis:'CASH',layout_version:1});
  assert.deepEqual(parameters('rpt.period_summary.pdf',{include_pending:'yes'}),{include_pending:true});
  assert.deepEqual(parameters('data.market_comparison.json',{baseline:'base-1',baseline_revision:'1',reference:'base-1',reference_revision:'2',fuel:'ETHANOL'}),
    {baseline:{dataset:'base-1',revision:1},reference:{dataset:'base-1',revision:2},fuel:'ETHANOL'});
  for(const [name,fields] of [[kind,{state:'EXPIRED'}],[kind,{other:'all'}],['fin.accounting_cash.csv',{}],
    ['fin.accounting_competence.csv',{period_start:'2026-11-31',period_end:'2026-12-01'}],
    ['rpt.period_summary.pdf',{period_start:'2026-12-02',period_end:'2026-12-01'}],
    ['fleet.meter_reading_list.csv',{occurred_from:at,occurred_to:at}],['data.market_comparison.json',{baseline:'a',reference:'a',baseline_revision:'2',reference_revision:'2',fuel:'ETHANOL'}]]){
    assert.throws(()=>parameters(name,fields),{kind:'invalid'});
  }
  await r.request('fin.accounting_cash.csv',{},op); await r.request('rpt.trip_logbook.pdf',{},op);
  r.select({...authority,permissions:['fleet.asset.read']}); await r.request(kind,{},op); await r.list(); await r.audit({limit:'25'});
  r.select({...authority,permissions:undefined}); await r.list(); await r.audit({limit:'25'});
  assert.equal(calls.length,0);
});
test('a timed out request is retried with the original operation only, and no second in-flight request',async()=>{
  const wait=deferred();let attempt=0;
  const {r,calls}=fixture(()=>++attempt===1?wait.promise:{export:queued,replayed:true});
  const submit=r.request(kind,{},op); await r.request(kind,{},uuid(39));
  wait.reject(new ApiError('unavailable')); await submit;
  assert.equal(r.retryable,true); await r.request(kind,{},uuid(40)); await r.retry();
  assert.deepEqual(calls.map(x=>x.slice(0,2)),Array(2).fill([root+'request',{schema_version:1,operation_id:op,kind,parameters:{}}]));
  assert.equal(r.retryable,false); assert.equal(r.state.job.state,'QUEUED'); await r.download();assert.equal(calls.length,2);
});
test('requester reads pin the job, cursor, filters and exact bytes, including organization-bound parameter digest',async()=>{
  const {r,calls,saved}=fixture((path,b)=>path.endsWith('/list')?(b.cursor?page({...ready,export_id:uuid(88)}):{...page(),next_cursor:'cursor-A'}):ready);
  await r.list('READY'); await r.next(); assert.equal(r.state.jobs.length,2);
  assert.deepEqual(calls.map(x=>x[1]),[{limit:10,state:'READY'},{limit:10,state:'READY',cursor:'cursor-A'}]);
  await r.read(uuid(82)); assert.equal(calls.length,2);
  await r.read(id); await r.download();
  assert.equal(calls[2][0],root+id+'/read'); assert.deepEqual(calls[3].slice(0,2),[org,id]);
  assert.equal(saved.length,1);assert.match(saved[0].name,/\.zip$/);assert.equal(saved[0].blob.type,file.media_type);
  assert.deepEqual(Buffer.from(await saved[0].blob.arrayBuffer()),bytes);
  for(const patch of [{parameters_digest:digest(other.organization.id)},{parameters:{state:'ACTIVE'}},{kind:'constructor'},{byte_count:16*1024*1024+1},
    {row_count:500001},{media_type:'text/html'},{url:'https://invalid.invalid/'},{expires_at:at},{state:'QUEUED'}]){
    const bad=fixture(()=>page({...ready,...patch})); await bad.r.list();assert.equal(bad.r.state.jobs.length,0);
  }
});
test('wrong media type, swapped bytes, invalid length, noncanonical payloads or stale contexts never save a file',async()=>{
  for(const patch of [{export_id:uuid(55)},{sha256:'0'.repeat(64)},{media_type:'text/html'},{row_count:4},{byte_count:10},
    {content_base64:Buffer.alloc(bytes.length).toString('base64')},{content_base64:'!!!!'},{content_base64:content.content_base64+'\n'}]){
    const {r,saved}=fixture(p=>p.endsWith('/list')?page():ready,()=>({...content,...patch}));
    await r.list();await r.read(id);await r.download(); assert.equal(saved.length,0);
  }
  for(const step of ['list','read','download']){
    const wait=deferred();
    const {r,saved}=fixture(p=>p.endsWith('/list')?step==='list'?wait.promise:page():step==='read'?wait.promise:ready,()=>wait.promise);
    if(step!=='list')await r.list();if(step==='download')await r.read(id);
    const pending=step==='list'?r.list():step==='read'?r.read(id):r.download();
    r.select(other);wait.resolve(step==='list'?page():step==='read'?ready:content);await pending;
    assert.equal(saved.length,0);assert.equal(r.state.job,null);assert.equal(r.state.jobs.length,0);assert.equal(r.state.authority.organization.id,other.organization.id);
  }
});
test('server refusals are explicit, fresh proof resets the session and audit results respect exact filters',async()=>{
  const {r,calls}=fixture(()=>events);
  const query={actor_id:account,action:audit.action,target_type:'export',target_id:id,limit:'50'};
  await r.audit(query);assert.equal(r.state.events.length,1);
  assert.deepEqual(calls[0].slice(0,2),['/v1/orgs/'+org+'/audit/events/list',{...query,limit:50}]);
  await r.audit({...query,target_id:uuid(72)});assert.equal(r.state.events.length,0);
  await r.audit({...query,actor_id:'invalid'});assert.equal(calls.length,2);
  for(const kind of ['denied','fresh','unauthenticated']){
    const denied=fixture(()=>{throw new ApiError(kind)});
    await denied.r.list();assert.equal(denied.r.retryable,false);
    if(kind==='denied') assert.match(denied.r.state.message,/acesso/i);
    else {assert.equal(denied.r.state.authority,null);assert.equal(denied.lost.length,1);}
  }
});

test('queue saturation, expired downloads and the two bounds of the audit window stay distinct',async()=>{
  for (const [status,code,kind] of [[429,'EXPORT_QUEUE_FULL','limited'],[410,'EXPORT_EXPIRED','conflict']]){
    const {api}=await signed(()=>json({error:{code}},status));
    await assert.rejects(api.privateExport(org,id,new AbortController().signal),{kind,code});
    assert.equal(api.authenticated,true);
  }
  const query={category:'AUDIT',limit:'25',recorded_from:at,recorded_before:'2026-11-02T00:00:00Z'};
  const {r,calls}=fixture(()=>events);
  await r.audit(query); assert.equal(r.state.events.length,1);
  await r.audit({...query,recorded_from:'2026-10-31T00:00:00Z',recorded_before:at});assert.equal(r.state.events.length,0);
  await r.audit({...query,category:'SENSITIVE_ACCESS'}); assert.equal(r.state.events.length,0);
  await r.audit({...query,category:'OTHER'}); await r.audit({...query,recorded_before:at});
  await r.audit({...query,limit:'200'}); assert.equal(calls.length,3);
});
test('a valid large export may exceed the regular JSON limit only on the audited content read',async()=>{
  const large=Buffer.alloc(256*1024,97);
  const payload={...content,content_base64:large.toString('base64'),sha256:sha(large),byte_count:large.length};
  const {api}=await signed(path=>json(path.endsWith('/access')?access:payload));
  await assert.rejects(api.privatePost(root+id+'/read',{}),{kind:'unavailable'});
  const got=await api.privateExport(org,id,new AbortController().signal);
  assert.equal(got.sha256,payload.sha256);
});
test('a package above the limit does not suggest filters, which its format refuses',async()=>{
  const failed=(kind,parameters={})=>({...queued,kind,state:'FAILED',attempts:1,failed_at:at,failure_code:'EXPORT_TOO_LARGE',parameters,
    parameters_digest:sha(JSON.stringify(['orgexport.parameters.v1',org,kind,JSON.stringify(parameters)]))});
  assert.throws(()=>parameters('org.full_export.zip',{period_start:'2026-11-01',period_end:'2026-11-30'}),{kind:'invalid'});
  const {r}=fixture(()=>({items:[failed('org.full_export.zip'),{...failed('fleet.meter_reading_list.csv'),export_id:uuid(91)}],next_cursor:''}));
  await r.list(); assert.equal(r.state.jobs.length,2);
  const [whole,readings]=r.state.jobs.map(job=>job.failure);
  assert.match(whole,/excedeu o limite/); assert.doesNotMatch(whole,/reduza|use filtros/i);
  assert.match(readings,/use filtros/);
});

test('the complete export is offered only with both permissions, and an auditor keeps the search alone', async()=>{
  const kind='org.full_export.zip', only=(...permissions)=>({...authority,permissions});
  for(const [permissions,offered] of [
    [['rpt.export.run','audit.event.read','org.settings.manage'],true], [['rpt.export.run','audit.event.read'],false],
    [['rpt.export.run','org.settings.manage'],false], [['audit.event.read','org.settings.manage'],false],
  ]) {
    const {r,calls}=fixture(undefined,undefined,only(...permissions));
    assert.equal(r.allowed(kind),offered,permissions.join());
    await r.request(kind,{},op); assert.equal(calls.length,offered?1:0,permissions.join());
  }
  const {r,calls}=fixture(async()=>events,undefined,only('audit.event.read'));
  assert.deepEqual([r.exports,r.audits,Object.keys(FORMATS).filter(k=>r.allowed(k))],[false,true,[]]);
  await r.list(''); assert.equal(calls.length,0);
  await r.audit({limit:'25'}); assert.equal(calls.length,1); assert.equal(r.state.events.length,1);
});

test('the search says who acted, also when nobody of the company did and with an API that does not tell',async()=>{
  const shown=async fields=>{const {r}=fixture(()=>({...events,events:[{...audit,...fields}]}));await r.audit({limit:'25'});return r.state.events[0]&&[r.state.events[0].who,r.state.events[0].actor];};
  for(const [fields,who] of [
    [{actor_kind:'PERSON',actor_name:'Maria da Frota'},'Maria da Frota'],
    [{actor_kind:'PERSON'},'Nome indisponível'], [{actor_kind:'AUTOMATIC'},'Sistema, sem ação de uma pessoa'], [{actor_kind:'PLATFORM'},'Equipe do Abastevo'],
    // Neither an earlier API nor a later kind empties the search.
    [{},''], [{actor_kind:'LATER'},''],
    // A name never stands for somebody who did not act.
    [{actor_kind:'AUTOMATIC',actor_name:'Maria da Frota'},'Sistema, sem ação de uma pessoa'], [{actor_name:'Maria da Frota'},''],
  ]) assert.deepEqual(await shown(fields),[who,account],JSON.stringify(fields));
  // The register takes a name of invisible characters only: one of them must not close the search.
  for(const actor_name of ['\uFEFF','\u200B\u2060']) assert.deepEqual(await shown({actor_kind:'PERSON',actor_name}),['Nome indisponível',account],JSON.stringify(actor_name));
  for(const actor_name of ['',' ',7,'x'.repeat(201),null]) assert.equal(await shown({actor_kind:'PERSON',actor_name}),undefined,String(actor_name));
  const {r,calls}=fixture(()=>events);
  await r.audit({limit:'25',actor_name:'Maria'}); assert.equal(calls.length,0);
});

test('only ready or expired PDF jobs may display a canonical issuance serial, with no invented proof for legacy jobs',async()=>{
 const kind='rpt.trip_logbook.pdf', serial='a1'.repeat(16);
 const pdf={...ready,kind,media_type:'application/pdf',parameters_digest:sha(JSON.stringify(['orgexport.parameters.v1',org,kind,'{}']))};
 for (const item of [pdf,{...pdf,report_serial:serial}]) {
  const {r}=fixture(()=>page(item));await r.list();
  assert.equal(r.state.jobs[0].serial,item.report_serial??'');
  r.clear();assert.equal(r.state.jobs.length,0);
 }
 for (const item of [{...pdf,report_serial:'../x'},{...ready,report_serial:serial},{...queued,report_serial:serial}]) {
  const {r}=fixture(()=>page(item));await r.list();assert.equal(r.state.jobs.length,0);
 }
});

test('request an indexed period or one numbered volume, never combine the two',()=>{
  for(const kind of ['rpt.trip_logbook.pdf','rpt.fueling_statement.pdf']){
    const period = {period_start:'2026-12-01',period_end:'2026-12-10', asset_id:id};
    assert.deepEqual(parameters(kind,period),period);
    assert.deepEqual(parameters(kind,{index_id:id,volume:'10'}),{index_id:id,volume:10});
    for(const fields of [{period_end:period.period_end},{asset_id:id},{index_id:id,volume:'0'},{...period,index_id:id,volume:'1'}])
      assert.throws(()=>parameters(kind,fields));
  }
});

test('BR-RPT-001 a new inline CSV has a bound manifest and downloads without polling', async()=>{
  const member={...authority,permissions:['rpt.export.run','exp.expense.read']};
  const fields={period_start:'2026-11-01',period_end:'2026-11-30'};
  for (const [kind,basis,name] of [['fin.accounting_competence.csv','COMPETENCE','competencia'],['fin.accounting_cash.csv','CASH','caixa']]) {
    const params={basis,layout_version:1,period_end:fields.period_end,period_start:fields.period_start};
    const parameters_digest=sha(JSON.stringify(['orgexport.parameters.v1',org,kind,JSON.stringify(params)]));
    const data=Buffer.from('key,amount\r\n1,40\r\n');
    const csv={export_id:id,media_type:'text/csv',sha256:sha(data),row_count:1,byte_count:data.length};
    const manifest={schema:'orgexport.accounting.v1',kind,export_id:id,organization_id:org,organization_time_zone:'America/Cuiaba',
      as_of:at,generated_at:at,filters:params,review_basis_label:'aprovados',row_count:1,
      files:[{name:kind.slice(4),rows:1,bytes:data.length,sha256:sha(data)}]};
    const job={...ready,...csv,kind,parameters:params,parameters_digest,manifest};
    const fresh=async response=>{
      const f=fixture(()=>({export:response,replayed:false}),async()=>({...csv,content_base64:data.toString('base64')}),member);
      await f.r.request(kind,fields,op);
      return f;
    };
    const {r,calls,saved}=await fresh(job);
    assert.equal(r.downloadable,true);
    assert.match(r.state.message,/pronto/i);
    assert.equal(calls.length,1);
    await r.download();
    assert.equal(calls.length,2);
    assert.equal(saved[0].name,'abastevo-2026-11-01-'+name+'.csv');
    assert.equal(await saved[0].blob.text(),data.toString());
    for (const patch of [{manifest:undefined},{manifest:{...manifest,organization_id:uuid(17)}}]) {
      const f=await fresh({...job,...patch});
      assert.equal(f.r.state.job,null);
      assert.equal(f.r.downloadable,false);
    }
  }
  const f=fixture(()=>({export:ready,replayed:false}));
  await f.r.request(kind,{},op);
  assert.equal(f.r.state.job,null);
});
