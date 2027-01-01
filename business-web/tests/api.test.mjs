import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json, deferred } from './support.mjs';
const { load, cleanup }=compile(); const { CompanyApi, ApiError }=await load('api'); process.on('exit',cleanup);
const csrf='abv_company_csrf_'+'a'.repeat(64);
const now=Date.parse('2026-11-11T18:00:00Z');
const view=(id=uuid(1))=>({account_id:id,authenticated_at:new Date(now).toISOString(),expires_at:new Date(now+8*3600_000).toISOString()});
const proof={account:{account_id:uuid(1)},session:{family_id:uuid(2),access_token:'synthetic-access',refresh_token:'NEVER-RETAIN'}};
const probe=(path,init)=>path.endsWith('/session/read')&&init.headers['X-CSRF']===undefined;
function fixture(handler,plane=()=>json({error:{code:'UNAUTHENTICATED'}},401)){
 const calls=[]; let clock=now;
 const api=new CompanyApi(async(path,init)=>{calls.push({path,init});if(probe(path,init))return plane();return handler?handler(path,init,calls):json(path.endsWith('/keys/login')?proof:path.endsWith('/logout')?{logged_out:true}:{...view(),csrf_token:csrf});},()=>clock);
 return {api,calls,advance:ms=>clock+=ms};
}
test('fresh account exchange and every private request use fixed same-origin/no-store transport; proof is not retained',async()=>{
 const {api,calls}=fixture();
 await api.signIn('synthetic-account-key'); await api.read(); await api.signOut();
 assert.deepEqual(calls.map(c=>c.path),['/v1/org-access/session/read','/v1/accounts/keys/login','/v1/org-access/session/login','/v1/org-access/session/read','/v1/org-access/session/logout']);
 assert.deepEqual(JSON.parse(calls[0].init.body),{});assert.equal(calls[0].init.headers['X-CSRF'],undefined);
 assert.equal(calls[4].init.keepalive,true);
 for(const {init}of calls){assert.equal(init.method,'POST');assert.equal(init.credentials,'same-origin');assert.equal(init.cache,'no-store');assert.equal(init.redirect,'error');assert.equal(init.referrerPolicy,'no-referrer');assert.ok(init.signal instanceof AbortSignal);assert.equal(init.headers.Authorization,undefined);}
 // A company_web family is single-use, never refreshes and leaves the account session budget once exchanged.
 assert.deepEqual(JSON.parse(calls[1].init.body),{account_key:'synthetic-account-key',purpose:'company_web'});
 assert.deepEqual(JSON.parse(calls[2].init.body),{family_id:uuid(2),access_token:'synthetic-access'});
 assert.deepEqual(JSON.parse(calls[3].init.body),{});assert.equal(calls[3].init.headers['X-CSRF'],csrf);
 assert.equal(calls[1].init.headers['X-CSRF'],undefined);assert.equal(calls[2].init.headers['X-CSRF'],undefined);
 assert.equal(api.authenticated,false);assert.equal(JSON.stringify(api).includes('NEVER-RETAIN'),false);assert.equal(JSON.stringify(api).includes(csrf),false);
});
test('cookie account substitution, auth/CSRF refusal, expired timing and cache-policy drift clear or deny access',async()=>{
 for(const result of [()=>json(view(uuid(8))),()=>json({},401),()=>json({},403)]){
  const f=fixture((path)=>path.endsWith('/keys/login')?json(proof):path.endsWith('/read')?result():json({...view(),csrf_token:csrf}));
  await f.api.signIn('key');await assert.rejects(f.api.read());assert.equal(f.api.authenticated,false);
 }
 for(const response of [()=>new Response(JSON.stringify({...view(),csrf_token:csrf}),{headers:{'Content-Type':'application/json'}}),()=>json({...view(),csrf_token:'admin-token'}),()=>json({...view(),expires_at:new Date(now).toISOString(),csrf_token:csrf}),()=>json({text:'x'.repeat(65*1024)})]){
  const f=fixture(path=>path.endsWith('/keys/login')?json(proof):response());
  await assert.rejects(f.api.signIn('key'));assert.equal(f.api.authenticated,false);
 }
 const f=fixture();await f.api.signIn('key');f.advance(30*60_000);await assert.rejects(f.api.read(),e=>e.kind==='unauthenticated');assert.equal(f.calls.length,3);
});
test('late login cannot restore a forgotten session and failed logout never claims confirmation',async()=>{
 const pending=deferred();
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.endsWith('/logout')?Promise.reject(new Error('PRIVATE-NETWORK')):pending.promise);
 const login=f.api.signIn('key');await new Promise(setImmediate);f.api.forget();pending.resolve(json({...view(),csrf_token:csrf}));
 await assert.rejects(login,e=>e.kind==='cancelled');assert.equal(f.api.authenticated,false);
 const g=fixture(path=>path.endsWith('/keys/login')?json(proof):path.endsWith('/logout')?json({},503):json({...view(),csrf_token:csrf}));
 await g.api.signIn('key');await assert.rejects(g.api.signOut(),e=>e instanceof ApiError&&e.kind==='unavailable');assert.equal(g.api.authenticated,false);
});
test('an unavailable company plane never receives the account key or creates an account session',async()=>{
 for(const plane of [()=>json({error:{code:'NOT_FOUND'}},404),()=>json({},503),()=>json({...view(),csrf_token:csrf}),()=>Promise.reject(new Error('PRIVATE-NETWORK'))]){
  const f=fixture(undefined,plane);
  await assert.rejects(f.api.signIn('synthetic-account-key'),e=>e instanceof ApiError&&e.kind==='unavailable');
  assert.deepEqual(f.calls.map(c=>c.path),['/v1/org-access/session/read']);
  assert.equal(JSON.stringify(f.calls).includes('synthetic-account-key'),false);assert.equal(f.api.authenticated,false);
 }
 const g=fixture(undefined,()=>json({error:{code:'FORBIDDEN'}},403));await g.api.signIn('key');assert.equal(g.api.authenticated,true);
});
test('requests stay cancellable and bounded where AbortSignal.any is missing',async()=>{
 const any=AbortSignal.any;
 try{
  delete AbortSignal.any;
  const f=fixture();await f.api.signIn('key');assert.equal(f.api.authenticated,true);
  const outer=new AbortController();const seen=deferred();
  const g=fixture(async(path,init)=>{seen.resolve(init.signal);return new Promise((_,no)=>init.signal.addEventListener('abort',()=>no(init.signal.reason)));});
  const login=g.api.signIn('key',outer.signal);const signal=await seen.promise;assert.equal(signal.aborted,false);
  outer.abort();assert.equal(signal.aborted,true);await assert.rejects(login,e=>e.kind==='cancelled');
 }finally{AbortSignal.any=any;}
});
test('a fresh-authentication refusal stays distinct from an invalid key and from bounded unreadable errors',async()=>{
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):json({error:{code:'FRESH_AUTH_REQUIRED',message:'Organization request unavailable or refused'}},401));
 await assert.rejects(f.api.signIn('key'),e=>e instanceof ApiError&&e.kind==='fresh');assert.equal(f.api.authenticated,false);
 for(const refusal of [()=>json({error:{code:'UNAUTHENTICATED'}},401),()=>new Response('not json',{status:401}),()=>json({error:{code:'FRESH_AUTH_REQUIRED',padding:'x'.repeat(65*1024)}},401)]){
  const g=fixture(path=>path.endsWith('/keys/login')?json(proof):refusal());
  await assert.rejects(g.api.signIn('key'),e=>e instanceof ApiError&&e.kind==='unauthenticated');assert.equal(g.api.authenticated,false);
 }
});
test('business requests require a live memory-only company session, strict paths and epoch fencing',async()=>{
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({items:[],next_cursor:''}));
 await assert.rejects(f.api.privatePost('/v1/org-access/contexts/list',{}),e=>e.kind==='unauthenticated');await f.api.signIn('key');
 const before=f.calls.length;for(const path of ['/v1/admin/accounts/read','/v1/org-access/contexts/list?code=private','/v1/orgs/../../employees/list'])await assert.rejects(f.api.privatePost(path,{}),e=>e.kind==='denied');assert.equal(f.calls.length,before);
 await f.api.privatePost('/v1/org-access/contexts/list',{});const call=f.calls.at(-1);assert.equal(call.init.headers['X-CSRF'],csrf);assert.equal(call.init.cache,'no-store');
 const late=deferred();const g=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):late.promise);await g.api.signIn('key');const pending=g.api.privatePost('/v1/org-access/contexts/list',{});g.api.forget();late.resolve(json({items:[]}));await assert.rejects(pending,e=>e.kind==='cancelled');
});
test('the company transport admits only the scoped plan overview from billing', async () => {
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({plans:[]}));
 await f.api.signIn('key');
 const base=`/v1/orgs/${uuid(2)}/subscriptions/plan/`;
 assert.deepEqual(await f.api.privatePost(base+'read',{}),{plans:[]});
 for(const suffix of ['change','read?organization_id=foreign']) await assert.rejects(f.api.privatePost(base+suffix,{}),error=>error.kind==='denied');
});
test('dense tracking, itinerary and workshop replies have separate byte ceilings only on success', async () => {
 const base = `/v1/orgs/${uuid(2)}/`, trip = `trips/${uuid(3)}/`;
 let respond;
 const { api, calls } = fixture(path => path.endsWith('/keys/login') ? json(proof) :
   path.includes('/session/') ? json({...view(), csrf_token: csrf}) : respond());
 await api.signIn('key');
 const unavailable = error => error instanceof ApiError && error.kind === 'unavailable';
 for (const [route, kib] of [['tracking/live/list', 512], ['tracking/geofences/list', 2048], [trip+'track/replay', 4096],
                             ['routes/plans/read', 512], ['routes/plans/save', 512],
                             ['maintenance/work-orders/list', 4096], ['maintenance/work-orders/review/list', 4096]]) {
  const read = () => api.privatePost(base + route, {});
  const length = kib * 1024 - Buffer.byteLength(JSON.stringify({payload: ''}));
  respond = () => json({payload: 'a'.repeat(length)});
  assert.equal((await read()).payload.length, length);
  assert.equal(calls.at(-1).init.headers['X-CSRF'], csrf);
  // Same character count, one extra UTF-8 byte.
  respond = () => json({payload: 'á' + 'a'.repeat(length-1)});
  await assert.rejects(read(), unavailable);
  respond = () => json({error: {code: 'FORBIDDEN', padding: 'a'.repeat(65536)}}, 403);
  await assert.rejects(read(), error => error.kind === 'denied' && error.code === '');
  respond = () => new Response('{}', {headers: {'Content-Type': 'application/json'}});
  await assert.rejects(read(), unavailable);
 }
 respond = () => json({payload: 'x'.repeat(65536)});
 for (const route of ['tracking/geofences/create', 'tracking/policy/read', trip+'location/live/read', 'trips/list',
                      'maintenance/work-orders/save', 'maintenance/work-orders/review/decide', 'maintenance/plans/list']) {
  await assert.rejects(api.privatePost(base+route, {}), unavailable);
 }
 const count = calls.length;
 await assert.rejects(api.privatePost(base+trip+'track/replay?extra=1', {}), error => error.kind === 'denied');
 assert.equal(calls.length, count);
});
test('concealed missing membership on a private company request is a definitive denial',async()=>{
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({error:{code:'NOT_FOUND'}},404));await f.api.signIn('key');await assert.rejects(f.api.privatePost(`/v1/orgs/${uuid(2)}/employees/list`,{}),e=>e.kind==='denied');
});
test('organization setup routes are allowlisted and only registered refusal codes and field keys reach UI',async()=>{
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({ok:true}));await f.api.signIn('key');
 for(const path of ['/v1/org-access/organizations/create','/v1/org-access/organizations/setups/list',`/v1/orgs/${uuid(2)}/settings/read`,`/v1/orgs/${uuid(2)}/settings/change`,`/v1/orgs/${uuid(2)}/settings/history`,`/v1/orgs/${uuid(2)}/settings/revision/read`,`/v1/orgs/${uuid(2)}/settings/responsibility-members/list`,`/v1/orgs/${uuid(2)}/organization/activate`])await f.api.privatePost(path,{});
 for(const path of ['/v1/org-access/organizations/setups/list?account=private',`/v1/orgs/${uuid(2)}/settings/unsafe`,`/v1/orgs/${uuid(2)}/organization/configure`])await assert.rejects(f.api.privatePost(path,{}),e=>e.kind==='denied');
 const g=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({error:{code:'ORG_SETUP_INCOMPLETE',message:'PRIVATE',details:[{field:'name',code:'REQUIRED'},{field:'PRIVATE-IDENTITY',code:'PRIVATE'}]}},409));await g.api.signIn('key');await assert.rejects(g.api.privatePost(`/v1/orgs/${uuid(2)}/organization/activate`,{}),e=>e.code==='ORG_SETUP_INCOMPLETE'&&e.fields.join(',')==='name'&&!JSON.stringify(e).includes('PRIVATE'));
 assert.equal(new ApiError('invalid','PRIVATE-CODE',['PRIVATE-IDENTITY']).code,'');
});
test('sign-in refusals keep their registered account code, the wait and the difference between silence and an outage',async()=>{
 const refusal=(code,status,headers={})=>()=>new Response(JSON.stringify({error:{code,message:'PRIVATE'}}),{status,headers:{'Content-Type':'application/json',...headers}});
 const attempt=async(login,plane)=>{const f=fixture(login,plane);try{await f.api.signIn('key');}catch(e){assert.equal(f.api.authenticated,false);assert.equal(JSON.stringify(e).includes('PRIVATE'),false);return e;}assert.fail('Sign-in was not refused');};
 for(const [code,status,kind] of [['account.key-invalid',401,'unauthenticated'],['account.account-suspended',403,'denied'],['account.account-deleted',410,'denied']]){
  const e=await attempt(refusal(code,status));assert.deepEqual([e.kind,e.code],[kind,code]);
 }
 const budget=await attempt(refusal('account.session-budget-exhausted',429,{'Retry-After':'60'}));assert.deepEqual([budget.kind,budget.code,budget.retryAfter],['limited','account.session-budget-exhausted',60]);
 const rate=await attempt(refusal('account.client-rate-limited',429,{'Retry-After':'125'}));assert.deepEqual([rate.kind,rate.code,rate.retryAfter],['limited','',125]);
 const edge=await attempt(()=>new Response('<html>',{status:429,headers:{'Retry-After':'Wed, 21 Oct 2026 07:28:00 GMT'}}));assert.deepEqual([edge.kind,edge.retryAfter],['limited',0]);
 const probed=await attempt(undefined,()=>new Response('',{status:429,headers:{'Retry-After':'30'}}));assert.deepEqual([probed.kind,probed.retryAfter],['limited',30]);
 const down=await attempt(refusal('account.unavailable',503));assert.deepEqual([down.kind,down.noAnswer],['unavailable',false]);
 const garbled=await attempt(()=>new Response('not json',{status:200,headers:{'Content-Type':'application/json','Cache-Control':'no-store'}}));assert.deepEqual([garbled.kind,garbled.noAnswer],['unavailable',false]);
 for(const e of [await attempt(()=>Promise.reject(new TypeError('PRIVATE'))),await attempt(undefined,()=>Promise.reject(new TypeError('PRIVATE')))])assert.deepEqual([e.kind,e.noAnswer],['unavailable',true]);
});
test('the three requests of a sign-in share one limit that reads as silence, never as a cancellation',async()=>{
 const timeout=AbortSignal.timeout;const limits=[];const shared=new AbortController();
 try{
  AbortSignal.timeout=ms=>{limits.push(ms);return limits.length===1?shared.signal:new AbortController().signal;};
  const f=fixture((path,init)=>path.endsWith('/keys/login')?json(proof):new Promise((_,no)=>init.signal.addEventListener('abort',()=>no(init.signal.reason))));
  const login=f.api.signIn('key');while(f.calls.length<3)await new Promise(setImmediate);
  assert.ok(limits[0]<30_000);assert.equal(limits.filter(ms=>ms===limits[0]).length,1);
  shared.abort(new DOMException('late','TimeoutError'));
  await assert.rejects(login,e=>e.kind==='unavailable'&&e.noAnswer===true);assert.equal(f.api.authenticated,false);
 }finally{AbortSignal.timeout=timeout;}
});
test('only the content of an export has two minutes, and every other request keeps ten seconds',async()=>{
 const org=uuid(2),id=uuid(3),base=`/v1/orgs/${org}/reports/exports/`,file={export_id:id,content_base64:'JVBERg=='};
 const timeout=AbortSignal.timeout;const limits=[];const sent=[];
 try{
  AbortSignal.timeout=ms=>{limits.push(ms);return new AbortController().signal;};
  const f=fixture(path=>{sent.push([path,limits.at(-1)]);return json(path.endsWith('/keys/login')?proof:path.endsWith('/access')?{export_id:id,capability:'opaque',expires_at:view().expires_at}:path.endsWith('/content')?file:{...view(),csrf_token:csrf});});
  await f.api.signIn('key');sent.length=0;
  assert.deepEqual(await f.api.privateExport(org,id,new AbortController().signal),file);
  await f.api.privatePost(base+id+'/read',{});await f.api.privateContent(`/v1/orgs/${org}/documents/${id}/content/read`,{});await f.api.read();
  assert.deepEqual(sent,[[base+id+'/access',10_000],[base+id+'/content',120_000],[base+id+'/read',10_000],[`/v1/orgs/${org}/documents/${id}/content/read`,10_000],['/v1/org-access/session/read',10_000]]);
 }finally{AbortSignal.timeout=timeout;}
});
test('only registered range codes of known fields reach the text beside a setting',async()=>{
 const f=fixture(path=>path.endsWith('/keys/login')?json(proof):path.includes('/session/')?json({...view(),csrf_token:csrf}):json({error:{code:'VALIDATION_FAILED',details:[{field:'policies.intake_window_days',code:'RANGE_0_60'},{field:'reason',code:'PRIVATE'},{field:'PRIVATE',code:'RANGE_1_3'}]}},422));
 await f.api.signIn('key');await assert.rejects(f.api.privatePost(`/v1/orgs/${uuid(2)}/settings/change`,{}),e=>{assert.deepEqual({...e.reasons},{'policies.intake_window_days':'RANGE_0_60'});assert.deepEqual([...e.fields],['policies.intake_window_days','reason']);return e.kind==='invalid';});
});
