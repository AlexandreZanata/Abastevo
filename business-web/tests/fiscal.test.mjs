import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid, deferred, json } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { Fiscal, parseOverview, parseReport, entryInput, stripeLink } = await load('fiscal');
const { ApiError, CompanyApi } = await load('api');
const access = 'fiscal.ledger.manage', billing = 'subs.plan.manage';
const org = uuid(1), sale = uuid(9), operation = uuid(8), base = '/v1/orgs/' + org + '/fiscal/';
const who = (...permissions) => ({ accountId: uuid(2), organization: { id: org, name: 'Empresa A', membershipId: uuid(3) }, permissions });
const clock = '2026-12-20T15:00:00Z';
const sku = 'OLEO-01';
const line = { operation_id: sale, kind: 'SALE', sku, unit: 'L', recorded_at: clock, original_id: '',
  quantity_delta_milli: -1500, value_delta_centavos: -975, cost_centavos: 975, revenue_centavos: 1200, expense_centavos: 0, adjustment_centavos: 0 };
const correction = { ...line, operation_id: uuid(10), kind: 'RETURN', original_id: sale,
  quantity_delta_milli: 1500, value_delta_centavos: 975, revenue_centavos: -1200, cost_centavos: -975 };
const draft = { operation_id: uuid(11), sale_id: sale, model: '55', recorded_at: clock };
const view = { items: [{ sku, unit: 'L', quantity_milli: 1875, value_centavos: 986, revision: 7 }], entries: [line],
  billing: { state: 'DISABLED', can_write: true, sales: false, plan: '', portal_url: '' }, drafts: [], more: false, next_cursor: '' };
const offered = { ...view, billing: { ...view.billing, state: 'UNPAID', can_write: false, sales: true } };
const pending = { ...view, billing: { ...offered.billing, sales: false, plan: 'BUSINESS', resume_operation_id: operation } };
const checkout = 'https://buy.stripe.com/test_ABC123?client_reference_id=test_opaque-23';
const portal = 'https://billing.stripe.com/p/login/test_XYZ123';
const purchase = { kind: 'PURCHASE', sku, unit: 'L', quantity: '1,234', amount: '90,01' };
const accepted = { operation_id: operation, replayed: false };

function fixture(overview = view, answer = () => accepted, user = who(access)) {
  const calls = [], redirects = [], lost = [];
  const c = new Fiscal({ async privatePost(path, body, signal) {
    calls.push({ path, body, signal });
    if (path.endsWith('/overview/read')) return typeof overview === 'function' ? overview(body, signal) : overview;
    return answer(path, body, signal);
  } }, () => {}, msg => lost.push(msg), link => redirects.push(link));
  c.select(user);
  return { c, calls, redirects, lost };
}

test('company transport allows only the thirty-nine exact private routes', async () => {
  const calls = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
    if (p.endsWith('/session/login')) return json({account_id:uuid(3),authenticated_at:clock,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
    calls.push(p);
    return json({});
  });
  await api.signIn('synthetic');
  for (const path of ['overview/read','establishments/read','establishments/default','stock/read','stock/history','report/read','journal/read','entries/post','drafts/create','drafts/review','drafts/preview','drafts/goods-preview','products/read','products/save','codes/search','parties/list','parties/read','parties/save','parties/erase','parties/draft','parties/choose','checkout/start','cash/read','cash/movements','cash/history','cash/record','cash/agenda','cash/terms','cash/schedule','cash/compare','cash/reconcile','clients/list','clients/grant','clients/revoke','archive/list','archive/open','archive/hold','accountant/income','accountant/ageing']) await api.privatePost(base + path, {});
  for (const path of ['','establishments','establishments/read/','establishments/default?id=1','establishments/change','stock','stock/read/','stock/read/extra','stock/read?sku=A','stock/history/','stock/history?sku=A','stock/adjust','issue','journal','journal/read/','journal/read?state=SENT','journal/issue','report','report/read?month=2026-01','entries/post/','../subscriptions/plan/read','checkout','cash','cash/start','cash/read?reference=bad','cash/movements/','cash/movements?month=2027-01','cash/movements/list','cash/record/','cash/history/more','cash/agenda?period=OVERDUE','cash/terms/','cash/schedule/edit','cash/compare?reference=bad','cash/reconcile/','cash/reconcile/post','clients','clients/list?key','clients/access','clients/revoke/','clients/grant/extra','drafts/create?a=1','drafts/review?draft_id=1','drafts/review/','drafts/preview?draft_id=1','drafts/preview/','drafts/sign','drafts/issue','drafts/goods-preview/','drafts/goods-preview?sku=ABC','drafts/goods-preview/sign','codes','codes/search/','codes/search?query=motor','codes/select','parties','parties/read/','parties/save?x=1','parties/export','products','products/issue','products/read?sku=ABC','products/save/','products/other/save','entries/post/extra','archive','archive/list/','archive/open?id=1','archive/hold/extra','archive/delete','accountant','accountant/income?month=2026-12','accountant/ageing/','accountant/export']) {
    await assert.rejects(api.privatePost(base + path, {}), {kind: 'denied'});
  }
  assert.equal(calls.length, 39);
});

test('exact SKU transport sends private data only in JSON and distinguishes a real miss from denial', async () => {
  const requests = [];
  const replies = [json({ error:{code:'NOT_FOUND'} }, 404), json({ error:{code:'NOT_FOUND'} }, 403),
    json({oversize:'x'.repeat(8192)}), json(view.items[0])];
  const api = new CompanyApi(async (path, request) => {
    if (path.endsWith('/session/read')) return json({}, 401);
    if (path.endsWith('/keys/login')) return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
    if (path.endsWith('/session/login')) return json({account_id:uuid(3),authenticated_at:clock,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
    requests.push({path, request});
    return replies.shift();
  });
  await api.signIn('synthetic');
  const read = () => api.privatePost(base+'stock/read',{sku});
  await assert.rejects(read(),{kind:'denied',code:'NOT_FOUND'});
  await assert.rejects(read(),{kind:'denied',code:''});
  await assert.rejects(read(),{kind:'unavailable'});
  assert.deepEqual(await read(),view.items[0]);
  assert.equal(requests.length,4);
  for (const {path,request} of requests) {
    assert.equal(path,base+'stock/read');
    assert.equal(request.method,'POST');
    assert.equal(request.credentials,'same-origin');
    assert.equal(request.redirect,'error');
    assert.equal(request.referrerPolicy,'no-referrer');
    assert.equal(request.cache,'no-store');
    assert.deepEqual(JSON.parse(request.body),{sku});
  }
});

test('ledger accepts exact quantities, money and explicit counts with the surplus value only on increase', () => {
  const v = parseOverview(view);
  assert.deepEqual(entryInput(purchase, v), { kind: 'PURCHASE', sku, unit:'L', quantity_milli:1234, amount_centavos:9001 });
  assert.deepEqual(entryInput({ ...purchase, kind:'COUNT', quantity:'0', amount:'' }, v), {kind:'COUNT', sku, unit:'L', quantity_milli:0, expected_revision:7});
  assert.deepEqual(entryInput({ ...purchase, kind:'COUNT', quantity:'2' }, v), {kind:'COUNT', sku, unit:'L', quantity_milli:2000, amount_centavos:9001, expected_revision:7});
  assert.deepEqual(entryInput({ ...purchase, kind:'WITHDRAWAL', amount:'' }, v), {kind:'WITHDRAWAL', sku, unit:'L', quantity_milli:1234});
  for (const [text, milli] of [['1,500',1500],['1.5',1500],['0.500',500],['1500',1500000],['1500.250',1500250]])
    assert.equal(entryInput({ ...purchase, quantity:text }, v).quantity_milli, milli);
  assert.deepEqual(entryInput({ kind:'EXPENSE', amount:'0,01' }, v), {kind:'EXPENSE', amount_centavos:1});
  for (const patch of [{kind:'ISSUE'}, {sku:'../code'}, {unit:'M3'}, {unit:'KG'}, {quantity:'1,0001'}, {quantity:'1.500'}, {quantity:'12.000'}, {quantity:'999.999'}, {quantity:'0'}, {amount:'3.141'},
    {amount:'1e3'}, {amount:'10000000000.01'}, {kind:'COUNT', quantity:'', amount:''}, {kind:'COUNT', quantity:'2', amount:''},
    {kind:'COUNT', quantity:'1'}, {kind:'WITHDRAWAL'}]) {
    assert.throws(() => entryInput({...purchase, ...patch}, v), {kind:'invalid'});
  }
});

test('counts require an exact reviewed revision or explicit consent for a new SKU', () => {
  const count = {...purchase,kind:'COUNT',quantity:'2'};
  for (const revision of [undefined,null,'7',0,-1,1.1,Number.MAX_SAFE_INTEGER+1]) {
    assert.throws(()=>parseOverview({...view,items:[{...view.items[0],revision}]}),{kind:'unavailable'});
  }
  const max = parseOverview({...view,items:[{...view.items[0],revision:Number.MAX_SAFE_INTEGER}]});
  assert.equal(entryInput(count,max).expected_revision,Number.MAX_SAFE_INTEGER);
  assert.throws(()=>entryInput({...count,initial:true},max),{kind:'invalid'});
  assert.throws(()=>entryInput({...purchase,initial:true},max),{kind:'invalid'});
  const empty = parseOverview({...view,items:[]});
  assert.throws(()=>entryInput(count,empty),{kind:'invalid'});
  assert.throws(()=>entryInput({...count,amount:'',initial:true},empty),{kind:'invalid'});
  assert.deepEqual(entryInput({...count,initial:true},empty),
    {kind:'COUNT',sku,unit:'L',quantity_milli:2000,amount_centavos:9001,expected_revision:0});
});

test('a lost count repeats one revision, a conflict requires a new review and operation', async () => {
  const count = {...purchase,kind:'COUNT',quantity:'0',amount:''};
  let attempt = 0;
  const {c,calls} = fixture(()=>attempt ? {...view,items:[{...view.items[0],revision:8}]} : view, (_,body)=>{
    if (++attempt === 1) throw new ApiError('unavailable');
    if (attempt === 2) throw new ApiError('conflict','CONFLICT');
    return {operation_id:body.operation_id,replayed:false};
  });
  await c.load();
  await c.post(count,operation);
  assert.equal(c.retryable,true);
  await c.retry();
  assert.equal(calls[1].body.expected_revision,7);
  assert.deepEqual(calls[2].body,calls[1].body);
  assert.equal(c.retryable,false);
  assert.equal(c.state.view,null);
  assert.match(c.state.message,/Atualize.*revisão/);
  await c.retry();
  await c.post(count,uuid(50));
  assert.equal(calls.length,3);
  await c.load();
  await c.post(count,uuid(51));
  assert.equal(calls[4].body.expected_revision,8);
  assert.equal(calls[4].body.operation_id,uuid(51));
});

test('read validates ledger signs, one unit, bounded pages, state, correction and draft identity', () => {
  const v = parseOverview({ ...view, entries: [correction, line], more: true, next_cursor: 'cursor-1' });
  assert.equal(v.more, true);
  assert.deepEqual(v.totals, {stock:986, revenue:0, service:0, cost:0, expense:0, adjustment:0});
  for (const patch of [{ more:1 }, {entries:[line,line]}, {entries:[{ ...line, cost_centavos:974 }]},
    {entries:[{ ...line, expense_centavos:999 }]}, {entries:[{ ...correction,revenue_centavos:-1201 },line]}, {entries:[{ ...correction, original_id:'' }]},
    {items:[{...view.items[0], quantity_milli:0}]}, {items:[{ ...view.items[0], unit:'UN' }]},
    {items:Array.from({length:101}, (_, i) => ({...view.items[0], sku:'A'+i}))},
    {billing:{...view.billing, state:'UNKNOWN'}}, {billing:{...view.billing,can_write:'no'}}, {drafts:[{...draft, model:'57'}]}]) {
    assert.throws(() => parseOverview({...view,...patch}), {kind:'unavailable'});
  }
});

test('cutoff facts block duplicate actions across pages without carrying over totals or drafts', async () => {
  const drafted = {...line,operation_id:uuid(90),draft_model:'65'};
  const historical = {...line,corrected:true,draft_model:'55'};
  const corrected = {...line,operation_id:uuid(91),corrected:true};
  const first = {...view,entries:[correction],drafts:[{...draft,sale_id:drafted.operation_id,model:'65'}],more:true,next_cursor:'p2'};
  const second = {...view,items:[],entries:[historical,drafted,corrected]};
  const { c, calls } = fixture(body => body.cursor ? second : first);
  await c.load();
  await c.next();
  assert.deepEqual(c.state.view.sales,[]);
  assert.deepEqual(c.state.view.open.map(e => e.id),[drafted.operation_id]);
  assert.deepEqual(c.state.view.drafts,[]);
  assert.equal(c.state.view.totals.revenue,3600);
  for (const id of [sale,corrected.operation_id]) {
    await c.correct('RETURN',id,operation);
    await c.correct('REVERSAL',id,operation);
    await c.draft(id,'55',operation);
  }
  await c.draft(drafted.operation_id,'55',operation);
  assert.equal(calls.length,2);
  await c.correct('REVERSAL',drafted.operation_id,operation);
  assert.equal(calls[2].body.original_id,drafted.operation_id);
});

test('rejects invalid or inconsistent overview links but honors matching and visible evidence', () => {
  const service = {...line,kind:'SERVICE',sku:'',unit:'',quantity_delta_milli:0,value_delta_centavos:0,cost_centavos:0};
  const historical = {...line,corrected:true,draft_model:'55'};
  for (const patch of [
    ...[false,null,1,'true'].map(corrected => ({entries:[{...line,corrected}]})),
    ...[null,'NFSE','57',55,''].map(draft_model => ({entries:[{...line,draft_model}]})),
    {entries:[{...service,draft_model:'55'}]}, {entries:[{...correction,corrected:true}]},
    {entries:[{...correction,draft_model:'55'}]}, {entries:[historical],drafts:[draft]},
    {entries:[{...line,draft_model:'65'}],drafts:[draft]},
  ]) assert.throws(() => parseOverview({...view,...patch}), {kind:'unavailable'});
  for (const patch of [
    {entries:[{...service,draft_model:'NFSE'}]}, {entries:[historical,correction]},
    {entries:[{...line,draft_model:'55'}],drafts:[draft]}, {entries:[line,correction]}, {drafts:[draft]},
  ]) assert.deepEqual(parseOverview({...view,...patch}).sales,[]);
});

test('whole active authority, explicit write flag and eligible sale are mandatory', async () => {
  for (const actor of [who(billing), {...who(),scoped:[access]}, {...who(access), organization:{...who().organization,state:'SUSPENDED'}}]) {
    const { c, calls } = fixture(view, undefined, actor);
    await c.load();
    assert.equal(c.state.authority, null);
    assert.equal(calls.length, 0);
  }
  for (const data of [offered, {...view,billing:{...view.billing,can_write:false}}, {...view,billing:{...view.billing,state:'REVIEW'}}]) {
    const { c, calls } = fixture(data);
    await c.load();
    await c.post(purchase, operation);
    await c.draft(sale,'55',operation);
    await c.correct('RETURN',sale,operation);
    assert.equal(calls.length, 1);
  }
  for (const data of [{...view,entries:[correction,line]}, {...view,drafts:[draft]}]) {
    const {c,calls} = fixture(data);
    await c.load();
    await c.draft(sale, '55', operation);
    await c.draft(uuid(19),'65',operation);
    await c.draft(sale,'57',operation);
    if (data.entries.length > 1) await c.correct('REVERSAL',sale,operation);
    assert.equal(calls.length, 1);
  }
});

test('corrections and drafts carry only the selected reference, then refresh once', async () => {
  for (const [action, path, fields] of [
    [c=>c.correct('RETURN',sale,operation),'entries/post',{kind:'RETURN',original_id:sale}],
    [c=>c.correct('REVERSAL',sale,operation),'entries/post',{kind:'REVERSAL',original_id:sale}],
    [c=>c.draft(sale,'65',operation),'drafts/create',{model:'65',sale_id:sale}],
  ]) {
    const {c,calls} = fixture();
    await c.load();
    await action(c);
    assert.deepEqual(calls.map(x=>x.path), [base+'overview/read',base+path,base+'overview/read']);
    assert.deepEqual(calls[1].body, {schema_version:1,operation_id:operation,...fields});
  }
});

test('a lost receipt freezes the same operation while an acknowledged command cannot be submitted by retry', async () => {
  let attempt = 0;
  const {c,calls} = fixture(view, () => { if (++attempt === 1) throw new ApiError('unavailable'); return accepted; });
  await c.load();
  const edit = {...purchase};
  await c.post(edit,operation);
  edit.amount = '9';
  await c.post(edit,uuid(22));
  await c.load();
  assert.equal(c.retryable,true);
  await c.retry();
  assert.deepEqual(calls[1].body, {operation_id:operation,schema_version:1,sku,unit:'L',kind:'PURCHASE',quantity_milli:1234,amount_centavos:9001});
  assert.deepEqual(calls[1].body,calls[2].body);
  assert.equal(c.retryable,false);
  let writes = 0;
  const g = fixture(view);
  await g.c.load();
  g.c.api.privatePost = async path => { if(path.endsWith('/read')) throw new ApiError('unavailable'); writes++; return accepted; };
  await g.c.post(purchase,operation);
  await g.c.retry();
  assert.equal(writes,1);
  assert.equal(g.c.state.view,null);
});

test('test Stripe destinations require exact HTTPS origin, opaque reference and path', () => {
  assert.equal(stripeLink(checkout, 'checkout'), checkout);
  assert.equal(stripeLink(portal, 'portal'), portal);
  for (const value of [checkout.replace('https:', 'http:'), checkout.replace('buy.stripe.com', 'buy.stripe.com.evil.test'),
    checkout.replace('buy.', 'bad@buy.'), checkout.replace('.com/', '.com:8080/'), checkout.split('?')[0], checkout+'#x',
    checkout+'&client_reference_id=second', checkout+'&amount=1', portal, 'javascript:alert(0)', checkout.replace('test_ABC123','live')]) {
    assert.equal(stripeLink(value, 'checkout'),'');
  }
  assert.equal(stripeLink(portal+'?next=foo','portal'),'');
});

test('owner-only checkout cannot navigate after an organization switch, an invalid link or an interrupted proof', async () => {
  const owner = who(access,billing);
  for (const [data, user] of [[offered,who(access)],[view,owner],[{...offered,billing:{...offered.billing,state:'ACTIVE'}},owner]]) {
    const {c,calls} = fixture(data,undefined,user);
    await c.load();
    await c.checkout('STARTER',operation);
    assert.equal(calls.length,1);
  }
  const chosen = fixture(offered,()=>({url:checkout}),owner);
  await chosen.c.load();
  await chosen.c.checkout('BUSINESS',operation);
  assert.deepEqual(chosen.calls[1].body,{schema_version:1,operation_id:operation,plan:'BUSINESS'});
  assert.deepEqual(chosen.redirects,[checkout]);
  const late = deferred(), f = fixture(offered,()=>late.promise,owner);
  await f.c.load();
  const work = f.c.checkout('STARTER',operation);
  await f.c.checkout('STARTER',uuid(4));
  f.c.select(who(access));
  late.resolve({url:checkout});
  await work;
  assert.equal(f.calls.length,2);
  assert.equal(f.calls[1].signal.aborted,true);
  assert.deepEqual(f.redirects,[]);
  assert.equal(f.c.state.view,null);
  for(const result of [()=>({url:'https://example.org/'}),()=>{throw new ApiError('fresh');}]) {
    const {c,redirects,lost} = fixture(offered,result,owner);
    await c.load();
    await c.checkout('SCALE',operation);
    assert.deepEqual(redirects,[]);
    assert.equal(c.retryable,false);
    if(lost.length) assert.equal(c.state.authority,null);
  }
});

// B-BR-FIS-112. The server decides the grace. The panel never infers it.
test('renewal grace keeps the write flag of the server and offers no checkout', () => {
  const grace = {...view,billing:{...view.billing,state:'GRACE',plan:'STARTER',can_write:true,sales:false}};
  assert.equal(parseOverview(grace,true).write,true);
  assert.equal(parseOverview(grace,true).checkout,false);
  assert.equal(parseOverview({...grace,billing:{...grace.billing,can_write:false}},true).write,false);
  assert.equal(parseOverview({...grace,billing:{...grace.billing,sales:true}},true).checkout,false);
  assert.throws(()=>parseOverview({...grace,billing:{...grace.billing,resume_operation_id:operation}},true),{kind:'unavailable'});
  assert.throws(()=>parseOverview({...grace,billing:{...grace.billing,state:'ABANDONED'}},true),{kind:'unavailable'});
});

test('checkout resume accepts only a pending plan and keeps the operation private to the owner', () => {
  for (const state of ['UNPAID','ENDED']) {
    const data = {...pending,billing:{...pending.billing,state}};
    const owner = parseOverview(data,true);
    assert.equal(owner.checkout,false);
    assert.equal(owner.resume,operation);
    assert.equal(owner.write,false);
    assert.equal(owner.plan,'BUSINESS');
    assert.equal(JSON.stringify(parseOverview(data)).includes(operation),false);
  }
  for (const patch of [
    {state:'ACTIVE'}, {state:'REVIEW'}, {state:'DISABLED'}, {sales:true}, {can_write:true}, {plan:''},
    ...[null,'',false,42,operation.toUpperCase(),'00000000-0000-0000-0000-000000000000',sale,checkout]
      .map(resume_operation_id => ({resume_operation_id})),
  ]) assert.throws(()=>parseOverview({...pending,billing:{...pending.billing,...patch}},true),{kind:'unavailable'});
  assert.throws(()=>parseOverview({...pending,entries:[{...correction,original_id:operation}]},true),{kind:'unavailable'});
});

test('checkout resume after a reload confirms the original plan and never allocates another operation', async () => {
  const owner = who(access,billing);
  const {c,calls,redirects} = fixture(pending,()=>({url:checkout}),owner);
  await c.load();
  c.clear();
  c.select(owner);
  await c.load();
  await c.checkout('SCALE',uuid(42));
  await c.checkout('BUSINESS',operation);
  await c.resumeCheckout(()=>false);
  assert.equal(calls.length,2);
  assert.deepEqual(redirects,[]);
  await c.resumeCheckout(plan=>plan === 'BUSINESS');
  assert.equal(calls[2].path,base+'checkout/start');
  assert.deepEqual(calls[2].body,{schema_version:1,operation_id:operation,plan:'BUSINESS'});
  assert.deepEqual(redirects,[checkout]);
  assert.equal(JSON.stringify(c.state).includes(operation),false);
  await c.resumeCheckout(()=>true);
  assert.equal(calls.length,3);
  for (const [data,user] of [[pending,who(access)],[offered,owner],[view,owner]]) {
    const other = fixture(data,()=>({url:checkout}),user);
    await other.c.load();
    await other.c.resumeCheckout(()=>assert.fail('unexpected confirmation'));
    assert.equal(other.calls.length,1);
  }
});

test('checkout resume fences stale confirmations, double clicks and late replies after session changes', async () => {
  const owner = who(access,billing);
  const changed = fixture(pending,()=>({url:checkout}),owner);
  await changed.c.load();
  await changed.c.resumeCheckout(()=>{ changed.c.select(owner); return true; });
  assert.equal(changed.calls.length,1);
  for (const next of [owner, who(access), {...owner,organization:{...owner.organization,id:uuid(88)}}]) {
    const late = deferred();
    const {c,calls,redirects} = fixture(pending,()=>late.promise,owner);
    await c.load();
    const work = c.resumeCheckout(()=>true);
    await c.resumeCheckout(()=>assert.fail('duplicate confirmation'));
    c.select(next);
    late.resolve({url:checkout});
    await work;
    assert.equal(calls.length,2);
    assert.equal(calls[1].signal.aborted,true);
    assert.deepEqual(redirects,[]);
    assert.equal(c.state.view,null);
  }
});

test('checkout resume refreshes after conflict or unavailable link and never navigates on stale proof', async () => {
  const owner = who(access,billing);
  const active = {...view,billing:{...view.billing,state:'ACTIVE',plan:'BUSINESS'}};
  for (const answer of [()=>{throw new ApiError('conflict','CONFLICT');},
    ()=>{throw new ApiError('unavailable');},()=>({url:'https://example.org/'})]) {
    let reads = 0;
    const {c,calls,redirects} = fixture(()=>++reads === 1 ? pending : active,answer,owner);
    await c.load();
    await c.resumeCheckout(()=>true);
    assert.deepEqual(calls.map(v=>v.path),[base+'overview/read',base+'checkout/start',base+'overview/read']);
    assert.equal(c.state.view.state,'ACTIVE');
    assert.equal(c.retryable,false);
    assert.equal(JSON.stringify(c.state).includes(operation),false);
    await c.resumeCheckout(()=>assert.fail('attempt after activation'));
    assert.deepEqual(redirects,[]);
  }
  const expired = fixture(pending,()=>{throw new ApiError('fresh');},owner);
  await expired.c.load();
  await expired.c.resumeCheckout(()=>true);
  assert.equal(expired.c.state.authority,null);
  assert.equal(expired.c.state.view,null);
  assert.equal(expired.lost.length,1);
  assert.deepEqual(expired.redirects,[]);
});

test('an interrupted checkout resume requires another confirmation and discards an unsuccessful refresh', async () => {
  const owner = who(access,billing);
  const data = {...pending,billing:{...pending.billing,state:'ENDED',portal_url:portal}};
  let attempts = 0;
  const {c,calls,redirects} = fixture(data,()=>{
    if (++attempts === 1) throw new ApiError('unavailable');
    return {url:checkout};
  },owner);
  await c.load();
  await c.resumeCheckout(()=>true);
  await c.retry();
  await c.resumeCheckout(()=>false);
  assert.equal(attempts,1);
  assert.equal(c.state.view.checkout,false);
  assert.equal(c.state.view.resume,operation);
  assert.equal(c.state.view.portal,portal);
  assert.deepEqual(redirects,[]);
  await c.resumeCheckout(()=>true);
  assert.deepEqual(calls[1].body,calls[3].body);
  assert.deepEqual(redirects,[checkout]);

  let reads = 0;
  const failed = fixture(()=>{
    if (++reads > 1) throw new ApiError('unavailable');
    return pending;
  },()=>{throw new ApiError('conflict','CONFLICT');},owner);
  await failed.c.load();
  await failed.c.resumeCheckout(()=>true);
  assert.equal(failed.c.retryable,false);
  assert.equal(failed.c.state.view,null);
  assert.deepEqual(failed.redirects,[]);
});

test('cancelled confirmation and wrong receipt never create a second operation', async () => {
  const {c,calls} = fixture(view, () => ({...accepted, operation_id:uuid(22)}));
  await c.load();
  await c.post(purchase,operation, () => false);
  assert.equal(calls.length,1);
  await c.post(purchase,operation);
  assert.equal(c.retryable,true);
  assert.equal(calls.length,2);
  c.clear();
  await c.retry();
  assert.equal(calls.length,2);
});

test('portal URL stays private and test-only, even if returned to a ledger-only member', async () => {
  const data = {...view, billing:{...view.billing, state:'ACTIVE',plan:'BUSINESS',portal_url:portal}};
  assert.equal(parseOverview(data).portal,'');
  assert.equal(parseOverview(data,true).portal,portal);
  const changed = {...data,billing:{...data.billing,portal_url:portal.replace('test_','')}};
  assert.equal(parseOverview(changed,true).portal,'');
});

test('service revenue has no inventory effect and permits only a service draft', async () => {
  const id = uuid(37);
  const service = {...line, kind:'SERVICE', operation_id:id, sku:'', unit:'', quantity_delta_milli:0, value_delta_centavos:0, cost_centavos:0};
  const data = {...view, entries:[service,line]};
  const overview = parseOverview(data);
  assert.equal(overview.totals.service,1200);
  assert.equal(overview.totals.revenue,2400);
  assert.equal(overview.totals.cost,975);
  assert.deepEqual(entryInput({kind:'SERVICE',amount:'5,25'},overview), {kind:'SERVICE',amount_centavos:525});
  assert.throws(() => entryInput({kind:'SERVICE',amount:'5,25',sku:'BAD'},overview), {kind:'invalid'});
  assert.throws(() => parseOverview({...data,drafts:[{...draft,sale_id:id}]}), {kind:'unavailable'});
  for (const kind of ['RETURN','REVERSAL']) {
    const back = {...service, kind, original_id:id, operation_id:uuid(38), revenue_centavos:-1200};
    const v = parseOverview({...data, entries:[back,service,line]});
    assert.equal(v.totals.service,0);
    assert.deepEqual(v.sales.map(e => e.id),[sale]);
  }
  const {c,calls} = fixture(data);
  await c.load();
  await c.draft(id,'55',operation);
  await c.draft(id,'65',operation);
  await c.draft(sale,'NFSE',operation);
  assert.equal(calls.length,1);
  await c.draft(id,'NFSE',operation);
  assert.deepEqual(calls[1].body,{schema_version:1,operation_id:operation,sale_id:id,model:'NFSE'});
  await c.correct('RETURN',id,operation);
  assert.deepEqual(calls[3].body,{schema_version:1,operation_id:operation,kind:'RETURN',original_id:id});
});

const firstPage = {...view, more:true, next_cursor:'page-two'};
const lastPage = {...view, items:[],entries:[correction]};
const legacyReport = {month:'2026-12', revenue_centavos:'900719925474099312345',cost_centavos:'900719925474099312343',
  expense_centavos:'7',adjustment_centavos:'-9',result_centavos:'-14',entries:1000000000,sales:5,open_drafts:42};
const expenseRow = (category, charges, reversed = 0n) => ({category, charges_centavos:String(charges),
  reversed_centavos:String(reversed), net_centavos:String(BigInt(charges)-BigInt(reversed))});
const report = {...legacyReport,expense_breakdown:[expenseRow('UNCLASSIFIED',7)]};

test('paging re-reads an opaque cursor, previous page and refresh with page-local totals', async () => {
  const {c,calls} = fixture(b => b.cursor ? lastPage : firstPage);
  await c.load();
  await c.previous();
  assert.equal(calls.length,1);
  await c.next();
  await c.next();
  assert.equal(calls.length,2);
  assert.equal(c.state.view.totals.revenue,-1200);
  assert.equal(c.state.view.partial,true);
  assert.equal(c.state.view.more,false);
  assert.deepEqual(c.state.cursors,['page-two']);
  // An absent SKU on the final page does not imply a starting balance of zero.
  assert.throws(()=>entryInput({...purchase,kind:'COUNT',quantity:'1',amount:''},c.state.view),{kind:'invalid'});
  assert.throws(()=>entryInput({...purchase,kind:'COUNT',quantity:'1'},c.state.view),{kind:'invalid'});
  assert.deepEqual(entryInput({...purchase,kind:'COUNT',quantity:'1',initial:true},c.state.view),
    {kind:'COUNT',sku,unit:'L',quantity_milli:1000,amount_centavos:9001,expected_revision:0});
  await c.previous();
  assert.equal(c.state.view.totals.revenue,1200);
  await c.next();
  await c.load();
  assert.deepEqual(c.state.cursors,[]);
  assert.deepEqual(calls.map(c=>c.body),[{}, {cursor:'page-two'}, {}, {cursor:'page-two'}, {}]);
  assert.ok(calls.every(c=>c.path===base+'overview/read'));
});

test('pagination rejects invalid markers and repeated cursors and ignores late organization replies', async () => {
  for(const patch of [{next_cursor:undefined},{next_cursor:null},{more:true},{next_cursor:'unexpected'},
    {more:true,next_cursor:'x'.repeat(2049)},{more:true,next_cursor:'x',items:[],entries:[]}]) {
    assert.throws(()=>parseOverview({...view,...patch}),{kind:'unavailable'});
  }
  const cycle = fixture(body => body.cursor === 'page-two' ? {...firstPage,next_cursor:'page-three'} : firstPage);
  await cycle.c.load(); await cycle.c.next(); await cycle.c.next();
  assert.equal(cycle.c.state.view,null);
  assert.deepEqual(cycle.c.state.cursors,[]);
  const wait = deferred();
  const {c,calls} = fixture(body => body.cursor ? wait.promise : firstPage);
  await c.load();
  const pending = c.next();
  await c.next();
  c.select(who(access));
  wait.resolve(lastPage);
  await pending;
  assert.equal(calls.length,2);
  assert.equal(calls[1].signal.aborted,true);
  assert.equal(c.state.view,null);
  assert.deepEqual(c.state.cursors,[]);
});

test('monthly report verifies signed exact strings, count integrity, requested month and arithmetic', async () => {
  const result = parseReport(report,report.month);
  assert.equal(result.revenue,900719925474099312345n);
  assert.equal(result.result,-14n);
  assert.equal(result.drafts,42);
  for (const patch of [{month:'2026-11'},{sales:-1},{entries:4},{sales:1.5},{open_drafts:2**54},{cost_centavos:1},
    {revenue_centavos:'009'},{revenue_centavos:'-0'},{adjustment_centavos:'-0.09'},{expense_centavos:'7e0'},
    {result_centavos:'-13'},{result_centavos:'-14.0'},{result_centavos:undefined}]) {
    assert.throws(()=>parseReport({...report,...patch},report.month),{kind:'unavailable'});
  }
  const {c,calls} = fixture(view,()=>report);
  for (const date of ['1999-12','2100-01','2026-00','2026-13','2026-2','01-2026','']) await c.report(date);
  assert.equal(calls.length,0);
  await c.report(report.month);
  assert.equal(calls[0].path,base+'report/read');
  assert.deepEqual(calls[0].body,{month:report.month,include_expenses:true});
  assert.equal(c.state.report.result,-14n);
  await c.report('2020-01');
  assert.equal(c.state.report,null);
});

test('monthly reporting stays independent of pagination and drops stale results on a write or authority loss', async () => {
  const {c} = fixture(b=>b.cursor ? lastPage:firstPage,path=>path.endsWith('/report/read')?report:accepted);
  await c.load();
  await c.report(report.month);
  await c.next();
  assert.equal(c.state.report.result,-14n);
  await c.post(purchase,operation);
  assert.deepEqual(c.state.cursors,[]);
  assert.equal(c.state.report,null);
  const wait = deferred();
  const f = fixture(view,()=>wait.promise);
  const pending = f.c.report(report.month);
  f.c.select(who());
  wait.resolve(report);
  await pending;
  assert.equal(f.c.state.report,null);
  await f.c.report(report.month);
  assert.equal(f.calls.length,1);
});

const categories = ['RENT','UTILITIES','PAYROLL','TAXES','SERVICES','MAINTENANCE','TRANSPORT','OTHER'];
const invalidCategories = ['',null,1,'RENT ','rent','STOCK_CONSUMPTION','UNCLASSIFIED','toString','__proto__','PRIVATE',{}];
const expense = {kind:'EXPENSE',amount:'1,23'};
const expenseLine = {...line,kind:'EXPENSE',sku:'',unit:'',quantity_delta_milli:0,value_delta_centavos:0,
  revenue_centavos:0,cost_centavos:0,expense_centavos:123};

test('B-BR-FIS-045 preserves omission and accepts a management category only on direct expenses',()=>{
  const v = parseOverview(view);
  assert.deepEqual(entryInput(expense,v),{kind:'EXPENSE',amount_centavos:123});
  assert.equal(parseOverview({...view,entries:[expenseLine]}).entries[0].expenseCategory,undefined);
  for (const category of categories) {
    assert.deepEqual(entryInput({...expense,expenseCategory:category},v),
      {kind:'EXPENSE',amount_centavos:123,expense_category:category});
    const result = parseOverview({...view,entries:[{...expenseLine,expense_category:category}]});
    assert.equal(result.entries[0].expenseCategory,category);
    assert.equal(result.totals.expense,123);
  }
  for (const value of invalidCategories) {
    assert.throws(()=>entryInput({...expense,expenseCategory:value},v),{kind:'invalid'});
    assert.throws(()=>parseOverview({...view,entries:[{...expenseLine,expense_category:value}]}),{kind:'unavailable'});
  }
  for (const input of [purchase,{...purchase,kind:'SALE'},{...purchase,kind:'WITHDRAWAL',amount:''},
    {...purchase,kind:'COUNT',amount:''},{kind:'SERVICE',amount:'1'}]) {
    assert.throws(()=>entryInput({...input,expenseCategory:'RENT'},v),{kind:'invalid'});
  }
  const reversed = {...expenseLine,kind:'REVERSAL',original_id:sale,operation_id:uuid(733),expense_centavos:-123};
  const original = {...expenseLine,expense_category:'SERVICES'};
  const corrected = parseOverview({...view,entries:[reversed,original]});
  assert.equal(corrected.totals.expense,0);
  assert.equal(corrected.entries[0].expenseCategory,undefined);
  assert.equal(corrected.entries[1].expenseCategory,'SERVICES');
  assert.equal(corrected.entries[1].corrected,true);
  for (const entry of [line,correction,reversed]) {
    assert.throws(()=>parseOverview({...view,entries:[{...entry,expense_category:'RENT'}]}),{kind:'unavailable'});
  }
});

test('confirmation and retry bind the same expense category, cancellation and reversal cannot rewrite it',async()=>{
  let sent = false;
  const {c,calls} = fixture({...view,entries:[{...expenseLine,expense_category:'RENT'}]},(path,body)=>{
    if (!sent) { sent = true; throw new ApiError('unavailable'); }
    return {operation_id:body.operation_id,replayed:true};
  });
  await c.load();
  const input = {...expense,expenseCategory:'TAXES'};
  await c.post(input,operation,body=>{assert.equal(body.expense_category,'TAXES');return false;});
  await c.post({...expense,expenseCategory:'UNCLASSIFIED'},operation);
  assert.equal(calls.length,1);
  await c.post(input,operation);
  assert.equal(c.retryable,true);
  input.expenseCategory = 'OTHER';
  await c.post(input,operation);
  await c.retry();
  assert.equal(calls[1].path,base+'entries/post');
  assert.deepEqual(calls[1].body,{schema_version:1,operation_id:operation,kind:'EXPENSE',amount_centavos:123,expense_category:'TAXES'});
  assert.deepEqual(calls[2].body,calls[1].body);
  await c.correct('REVERSAL',sale,uuid(989));
  assert.deepEqual(calls[4].body,{schema_version:1,operation_id:uuid(989),kind:'REVERSAL',original_id:sale});
});

test('monthly expense arithmetic preserves large cents, prior-month reversals and zero-cost withdrawals',async()=>{
  const huge = 900719925474099312345n;
  const rows = [expenseRow('RENT',huge,huge-1n),expenseRow('STOCK_CONSUMPTION',0),
    expenseRow('TAXES',0,10),expenseRow('UNCLASSIFIED',2)];
  const negative = {...report,expense_centavos:'-7',result_centavos:'0',expense_breakdown:rows};
  const {c,calls} = fixture(view,()=>negative);
  await c.report(report.month);
  assert.deepEqual(calls[0].body,{month:report.month,include_expenses:true});
  const {expenses} = c.state.report;
  assert.deepEqual(expenses.totals,{charges:huge+2n,reversed:huge+9n,net:-7n});
  assert.deepEqual(expenses.rows[1],{category:'STOCK_CONSUMPTION',charges:0n,reversed:0n,net:0n});
  assert.deepEqual(expenses.rows[2],{category:'TAXES',charges:0n,reversed:10n,net:-10n});
  const all = [...categories,'UNCLASSIFIED','STOCK_CONSUMPTION'].sort();
  const full = {...report,expense_breakdown:all.map((cat,i)=>expenseRow(cat,i===0?8:1,1))};
  assert.deepEqual(parseReport(full,report.month).expenses.rows.map(r=>r.category),all);
  const empty = {...report,entries:0,sales:0,open_drafts:0,revenue_centavos:'0',cost_centavos:'0',expense_centavos:'0',
    adjustment_centavos:'0',result_centavos:'0',expense_breakdown:[]};
  assert.deepEqual(parseReport(empty,report.month).expenses,{rows:[],totals:{charges:0n,reversed:0n,net:0n}});
  assert.equal(parseReport(legacyReport,report.month).expenses,null);
});

test('requested breakdown is mandatory, unique, ordered, strict and reconciled before any rows are shown',async()=>{
  const row = expenseRow('RENT',7);
  const invalid = [null,{},[],[null],[row,expenseRow('RENT',1,1)],
    [expenseRow('UTILITIES',5),expenseRow('OTHER',2)],[expenseRow('PAYROLL',6)],
    [row,expenseRow('UTILITIES',0)],[row,expenseRow('TAXES',-1,-1)],
    ...[{category:'PRIVATE'},{category:'__proto__'},{category:'rent'},{extra:'PRIVATE'},{net_centavos:'8'},
      {net_centavos:7},{reversed_centavos:'-0'},{charges_centavos:'07'},{charges_centavos:7},
      {charges_centavos:'1'.repeat(29)},{reversed_centavos:null},{reversed_centavos:undefined}].map(p=>[{...row,...p}])];
  for (const expense_breakdown of invalid) {
    assert.throws(()=>parseReport({...report,expense_breakdown},report.month),{kind:'unavailable'});
  }
  for (const bad of [legacyReport,{...report,expense_breakdown:[{...row,category:'PRIVATE'}]}]) {
    let current = report;
    const {c} = fixture(view,()=>current);
    await c.report(report.month);
    assert.ok(c.state.report);
    current = bad;
    await c.report(report.month);
    assert.equal(c.state.report,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/PRIVATE/);
  }
});

test('an unacknowledged expense cannot leave a stale monthly result on screen',async()=>{
  const {c} = fixture(view,path=>{
    if (path.endsWith('/report/read')) return report;
    throw new ApiError('unavailable');
  });
  await c.load();
  await c.report(report.month);
  assert.ok(c.state.report);
  await c.post({...expense,expenseCategory:'TRANSPORT'},operation,()=>false);
  assert.ok(c.state.report);
  await c.post({...expense,expenseCategory:'TRANSPORT'},operation);
  assert.equal(c.retryable,true);
  assert.equal(c.state.report,null);
});
