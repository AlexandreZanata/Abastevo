import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { supplySample, replenish, ownership, referenceRate } = await load('fleetplanning');

const tank = {id:uuid(1),state:'ACTIVE',unit:'L',product:'DIESEL_S10'};
const raw = {data_mode:'SYNTHETIC',replenishment:{tank_id:uuid(1),product:'DIESEL_S10',unit:'L',as_of:'2026-12-21T10:00:00Z',
  days:30,dispenses:231,dispensed_milli:300000,balance_milli:120000,capacity_milli:500000}};

test('coverage uses the exact recent dispense rate, delay and reserve, including more than 200 records',()=>{
  const basis = supplySample(raw,tank);
  const plan = replenish(basis,{reserve:'20',lead:'2',delay:'1'});
  assert.equal(plan.usable,100000);
  assert.equal(plan.days,10);
  assert.equal(plan.orderAt,'2026-12-28T10:00:00.000Z');
  assert.equal(plan.orderLevel,50000);
  assert.equal(plan.shortfall,0);
  const late = replenish(basis,{reserve:'20',lead:'2',delay:'11'});
  assert.equal(late.shortfall,30000);
  assert.equal(late.orderAt,'2026-12-21T10:00:00.000Z');
  const adjusted = replenish({...basis,balance:80000},{reserve:'20',lead:'2',delay:'1'});
  assert.equal(adjusted.days,6);
  assert.equal(adjusted.orderAt,'2026-12-24T10:00:00.000Z');
});

test('no history never yields an invented order date or daily usage',()=>{
  const basis = supplySample({...raw,replenishment:{...raw.replenishment,dispenses:0,dispensed_milli:0}},tank);
  assert.equal(replenish(basis,{reserve:'1',lead:'1',delay:'0'}).orderAt,null);
  const manual = replenish(basis,{reserve:'20',lead:'1',delay:'0',daily:'25'});
  assert.equal(manual.days,4);
  assert.equal(manual.manual,true);
  for(const change of [{tank_id:uuid(3)},{unit:'M3'},{days:0},{dispenses:0},{dispensed_milli:-1},{as_of:'na'}])
    assert.throws(()=>supplySample({...raw,replenishment:{...raw.replenishment,...change}},tank));
  for(const change of [{reserve:'-1'},{reserve:'501'},{delay:'-1'},{lead:'3.5'},{daily:'0'}])
    assert.throws(()=>replenish(basis,{reserve:'1',lead:'1',delay:'0',...change}));
});

test('the same planned use compares two vehicles without adding recorded expenses or doubling depreciation',()=>{
  const term={months:'24',kmPerMonth:'1000'};
  const own={kind:'KEEP',rate:'1,50',value:'45000',residual:'33000',rent:''};
  const keep=ownership(term,own);
  assert.deepEqual(keep,{km:24000n,operating:3600000n,loss:1200000n,lease:0n,total:4800000n,monthly:200000n,perKm:200n});
  const purchase=ownership(term,{...own,kind:'BUY',rate:'1,00',value:'80000',residual:'60000'});
  assert.equal(purchase.total,4400000n);
  const lease=ownership(term,{...own,kind:'LEASE',rent:'1250',rate:'1,00'});
  assert.equal(lease.loss,0n);
  assert.equal(lease.lease,3000000n);
  assert.equal(lease.total,5400000n);
  const covered=ownership(term,{...own,kind:'LEASE',rent:'1250',rate:'1,50',included:'0,50'});
  assert.equal(covered.total,lease.total);
  assert.throws(()=>ownership(term,{...own,kind:'LEASE',rent:'1250',rate:'1,00',included:'1,01'}));
  for(const change of [{kind:'INVALID'},{residual:'46000'},{rate:''},{kind:'LEASE',rent:'-1'}])
    assert.throws(()=>ownership(term,{...own,...change}));
  assert.throws(()=>ownership({...term,kmPerMonth:'0'},own));
});

test('only matched operating windows can supply the editable operating reference',()=>{
  const rate={indicatorId:'IND-009',unit:'centavos/km',status:'COMPUTED',displayValue:'137',approvedCount:1};
  assert.equal(referenceRate([rate]),'1,37');
  for(const change of [{indicatorId:'IND-008'},{unit:'centavos/h'},{status:'INSUFFICIENT_DATA'},{displayValue:'-1'},{approvedCount:0}])
    assert.equal(referenceRate([{...rate,...change}]),'');
});
