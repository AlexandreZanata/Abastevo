import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid, deferred } from './support.mjs';

const {load, cleanup} = compile();
process.on('exit', cleanup);
const {Fiscal} = await load('fiscal');
const {ApiError} = await load('api');
const {codeQuery, parseCodes} = await load('fiscalcodes');
const actor = {accountId:uuid(1),organization:{id:uuid(2),membershipId:uuid(3),name:'Empresa'},permissions:['fiscal.ledger.manage']};
const view = {items:[], entries:[], drafts:[], more:false, next_cursor:'',
  billing:{state:'UNPAID', plan:'', can_write:false, sales:false, portal_url:''}};
const row = {code:'140101', label:'Lubrificação e limpeza'};
const reply = {table:'NATIONAL_SERVICE', edition:'2025-10-03', source_sha256:'a'.repeat(64), currency:'UNCONFIRMED', candidates:[row], more:false};
const asked = {table:'NATIONAL_SERVICE', query:'motor'};

async function fixture(answer = () => reply) {
  const calls = [], lost = [];
  const c = new Fiscal({async privatePost(path, body) {
    if (path.endsWith('/overview/read')) return view;
    calls.push({path,body});
    return answer();
  }}, () => {}, msg => lost.push(msg), () => assert.fail('no navigation'));
  c.select(actor);
  await c.load();
  return {c,calls,lost};
}

test('B-BR-FIS-269 lists candidates and touches no other state', async () => {
  const {c,calls} = await fixture(), {view:page} = c.state;
  const review = c.state.review = {draft:uuid(5)};
  await c.searchCodes('NATIONAL_SERVICE',' motor ');
  assert.deepEqual(calls,[{path:'/v1/orgs/'+uuid(2)+'/fiscal/codes/search',body:asked}]);
  // One match is still a list, and nothing in it marks a choice.
  assert.deepEqual(c.state.codes,{edition:'2025-10-03',more:false,items:[row]});
  assert.equal(c.state.review,review);
  assert.equal(c.state.view,page);
  assert.equal(c.state.message,'');
  for (const [table,query] of [['NCM','motor'],['toString','motor'],['NBS','a'],['NBS','   '],['NBS','x'.repeat(81)],['NBS','a\nb'],['NBS','ab\ud800']]) {
    await c.searchCodes(table,query);
    assert.equal(calls.length,1);
    assert.equal(c.state.codes,null);
    assert.equal(c.state.review,review);
  }
  assert.deepEqual(codeQuery('NBS','ç'.repeat(80)),{table:'NBS',query:'ç'.repeat(80)});
});

test('refuses replies that rank, repeat, hide or replace candidates', () => {
  const many = Array.from({length:20},(_,i) => ({code:String(10101+i).padStart(6,'0'),label:'x'}));
  assert.equal(parseCodes({...reply,candidates:many,more:true},asked).items.length,20);
  assert.deepEqual(parseCodes({...reply,candidates:[]},asked).items,[]);
  for (const patch of [{table:'NBS'},{currency:'CURRENT'},{edition:'2025'},{source_sha256:'x'},{more:'no'},{more:true},{selected:'140101'},
    {candidates:null},{candidates:[row,row]},{candidates:[{code:'140102',label:'b'},row]},{candidates:[{...row,score:1}]},
    {candidates:[{code:'14010',label:'x'}]},{candidates:[{code:'140101',label:''}]},{candidates:[...many,{code:'990101',label:'x'}]}]) {
    assert.throws(() => parseCodes({...reply,...patch},asked),JSON.stringify(patch));
  }
});

test('a failed or late search keeps the rehearsal, and a refusal clears it', async () => {
  for (const [error,kept] of [[new ApiError('limited'),true],[new ApiError('unavailable'),true],[new ApiError('invalid'),true],
    [new ApiError('denied','FORBIDDEN'),false],[new ApiError('conflict','CONFLICT'),false]]) {
    const {c} = await fixture(() => { throw error; });
    c.state.review = {draft:uuid(5)};
    await c.searchCodes('NBS','motor');
    assert.equal(!!c.state.review && !!c.state.view,kept,error.kind);
    assert.equal(c.state.codes,null);
    assert.equal(c.state.busy,false);
    assert.match(c.state.message,/^Consulta de códigos indisponível/);
  }
  const wait = deferred(), {c} = await fixture(() => wait.promise);
  const pending = c.searchCodes('NATIONAL_SERVICE','motor');
  c.clearCodes();
  wait.resolve(reply);
  await pending;
  assert.equal(c.state.codes,null);
  const signed = await fixture(() => { throw new ApiError('unauthenticated'); });
  await signed.c.searchCodes('NBS','motor');
  assert.equal(signed.lost.length,1);
  assert.equal(signed.c.state.view,null);
});
