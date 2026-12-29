import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid, deferred } from './support.mjs';

const {load, cleanup} = compile();
process.on('exit', cleanup);
const {Fiscal} = await load('fiscal');
const {ApiError} = await load('api');
const actor = {accountId:uuid(1),organization:{id:uuid(2),membershipId:uuid(3),name:'Empresa'},permissions:['fiscal.ledger.manage']};
const sale = uuid(4), draft = uuid(5), at = '2026-12-20T23:00:00Z';
const row = {operation_id:sale, kind:'SERVICE', sku:'', unit:'', original_id:'', recorded_at:at, quantity_delta_milli:0,
  value_delta_centavos:0, cost_centavos:0, revenue_centavos:2300, expense_centavos:0, adjustment_centavos:0, draft_model:'NFSE'};
const doc = {operation_id:draft, sale_id:sale, model:'NFSE', recorded_at:at};
const view = {items:[], entries:[row], drafts:[doc], more:false, next_cursor:'',
  billing:{state:'UNPAID', plan:'', can_write:false, sales:false, portal_url:''}};
const input = {draft_id:draft, competence:'2026-11-01', regime:'SIMPLES_ME_EPP', provider_city:'5107925', service_city:'5107925', service_code:'010101'};
const tail = ['VERIFY_CLASSIFICATION','VERIFY_TAX_RULES','VERIFY_CREDENTIALS'];
const result = {draft_id:draft, sale_id:sale, amount_centavos:2300, issuance:'BLOCKED', review_day:'2027-02-28', findings:['NATIONAL_REVIEW',...tail]};

async function fixture(answer = () => result, overview = view, user = actor) {
  const calls = [], lost = [];
  const c = new Fiscal({async privatePost(path, body, signal) {
    if (path.endsWith('/overview/read')) return overview;
    calls.push({path,body,signal});
    return answer();
  }}, () => {}, msg => lost.push(msg), () => assert.fail('no navigation'));
  c.select(user);
  await c.load();
  return {c,calls,lost};
}

test('an explicit review requires an open service draft and whole company permission but no write grant', async () => {
  const {c,calls} = await fixture(() => result, {...view,entries:[]});
  assert.equal(c.writable,false);
  await c.review(input);
  assert.equal(calls.length,1);
  assert.equal(calls[0].path,'/v1/orgs/'+uuid(2)+'/fiscal/drafts/review');
  assert.deepEqual(calls[0].body,input);
  assert.deepEqual(c.state.review,{draft,day:result.review_day,amount:2300,findings:result.findings});
  c.discardReview();
  assert.equal(c.state.review,null);
  for (const [page,user] of [
    [{...view,drafts:[],entries:[]}], [{...view,entries:[],drafts:[{...doc,model:'55'}]}],
    [view,{...actor,permissions:[],scoped:actor.permissions}], [view,{...actor,permissions:['subs.plan.manage']}],
  ]) {
    const f = await fixture(undefined,page,user);
    await f.c.review(input);
    assert.equal(f.calls.length,0);
    assert.equal(f.c.state.review,null);
  }
});

test('never submits missing, inferred, extra or malformed values, including invalid leap days and zero codes', async () => {
  const {c,calls} = await fixture();
  await c.review(input);
  for (const patch of [
    ...Object.keys(input).map(key => ({[key]:''})),
    {draft_id:uuid(6)},{draft_id:draft.toUpperCase()},{amount_centavos:1},{sale_id:sale},{operation_id:uuid(8)},{extra:'x'},
    {competence:'0000-01-01'},{competence:'2026-02-29'},{competence:'2100-02-29'},{competence:'2026-11-01T00:00:00Z'},
    {competence:'1999-12-31'},{competence:'2100-01-01'},
    {regime:'SIMPLES'},{regime:'toString'},{provider_city:'0000000'},{service_city:'0000000'},{provider_city:'510792'},
    {service_city:'51079250'},{provider_city:' 5107925'},{service_city:5107925},{service_code:'000000'},
    {service_code:111111},{service_code:' 10101'},{service_code:'01010a'},{service_code:'０１０１０１'},
  ]) {
    await c.review({...input,...patch});
    assert.equal(c.state.review,null);
    assert.equal(calls.length,1);
  }
});

test('review checks the complete ordered result at the cutoff and for exceptional profiles and places', async () => {
  for (const [patch,findings] of [
    [{},['NATIONAL_REVIEW']], [{competence:'2026-10-31'},['HISTORICAL_ROUTE']],
    [{competence:'2000-01-01'},['HISTORICAL_ROUTE']], [{competence:'2000-02-29'},['HISTORICAL_ROUTE']],
    [{competence:'2027-02-28'},['NATIONAL_REVIEW']], [{competence:'2028-02-29'},['FUTURE_COMPETENCE']],
    [{competence:'2099-12-31',provider_city:'0000001',regime:'MEI'},['OUTSIDE_SORRISO','OTHER_SERVICE_CITY','FUTURE_COMPETENCE','MEI_REVIEW']],
    [{regime:'UNKNOWN'},['REGIME_UNKNOWN']], [{competence:'2026-10-31',regime:'OTHER'},['OTHER_REGIME']],
    [{service_city:'5103403'},['OTHER_SERVICE_CITY']], [{provider_city:'5103403',service_city:'5103403'},['OUTSIDE_SORRISO']],
  ]) {
    const codes = [...findings,...tail];
    const {c,calls} = await fixture(() => ({...result,findings:codes}));
    await c.review({...input,...patch});
    assert.deepEqual(c.state.review?.findings,codes);
    assert.deepEqual(calls[0].body,{...input,...patch});
  }
});

test('the DPS year constraint does not apply to the server civil day', async () => {
  for (const day of ['1999-12-31','2100-01-01']) {
    const code = day < input.competence ? 'FUTURE_COMPETENCE' : 'NATIONAL_REVIEW';
    const {c} = await fixture(() => ({...result,review_day:day,findings:[code,...tail]}));
    await c.review(input);
    assert.equal(c.state.review?.day,day);
  }
});

test('refuses unbound, extra, inconsistent or permissive responses without retrying or echoing fields', async () => {
  for (const patch of [
    {draft_id:uuid(6)},{sale_id:uuid(6)},{issuance:'AUTHORIZED'},{extra:'unsafe'},{review_day:'2027-02-29'},{review_day:'0000-01-01'},
    {amount_centavos:2301},{amount_centavos:'2300'},{amount_centavos:0},{amount_centavos:0.1},{amount_centavos:1000000000001},
    ...[null,{},[],['NATIONAL_REVIEW'],tail,['UNRECOGNIZED',...tail],['NATIONAL_REVIEW',...tail,...tail],
        ['HISTORICAL_ROUTE',...tail],['NATIONAL_REVIEW',...tail.slice().reverse()]].map(findings=>({findings})),
  ]) {
    const {c,calls} = await fixture(() => ({...result,...patch}));
    await c.review(input);
    assert.equal(c.state.review,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/unsafe|AUTHORIZED|010101/);
    assert.match(c.state.message,/SEM VALOR FISCAL/);
    assert.equal(calls.length,1);
  }
});

test('a review never survives refresh, edits, late replies, company changes or lost authority', async () => {
  const {c} = await fixture();
  await c.review(input);
  assert.ok(c.state.review);
  await c.load();
  assert.equal(c.state.review,null);
  for (const change of [false,true]) {
    const wait = deferred(), f = await fixture(() => wait.promise);
    const pending = f.c.review(input);
    await f.c.review(input);
    if (change) f.c.select({...actor,organization:{...actor.organization,id:uuid(8)}});
    else f.c.discardReview();
    wait.resolve(result);
    await pending;
    assert.equal(f.calls.length,1);
    assert.equal(f.calls[0].signal.aborted,change);
    assert.equal(f.c.state.review,null);
  }
  for (const code of ['FORBIDDEN','NOT_FOUND','FRESH_AUTH_REQUIRED']) {
    const f = await fixture(() => { throw new ApiError(code==='FRESH_AUTH_REQUIRED'?'fresh':'denied',code); });
    await f.c.review(input);
    assert.equal(f.c.state.review,null);
    assert.equal(f.c.state.view,null);
    assert.equal(f.c.retryable,false);
    if (code==='NOT_FOUND') assert.match(f.c.state.message,/Rascunho indisponível/);
    if (code==='FRESH_AUTH_REQUIRED') assert.equal(f.lost.length,1);
  }
});
