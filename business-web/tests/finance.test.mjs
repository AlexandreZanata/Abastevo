import test from 'node:test';
import assert from 'node:assert/strict';
import { compile } from './support.mjs';
const {load,cleanup}=compile();
process.on('exit',cleanup);
const {cashPlan, repeated, settlements, aging, pressure, simulate, benchmarks, missingData} = await load('finance');
const bill=(id,due,left='501',supplierId='a',document='D50',state='OPEN')=>({id,due,left,supplierId,document,state});
test('cash horizons are inclusive, use remaining cents only and do not bury undated bills',()=>{
 const d='2026-11-20', until='2026-11-22', late=bill(1,'2026-11-19','9007199254740993');
 const r=cashPlan([late,late,bill(2,d),bill(3,until),bill(4,'2026-12-01'),bill(5,''),bill(6,d,'0')],d,until);
 assert.deepEqual(r.groups.map(g=>g.bills.map(v=>v.id)),[[1],[2],[3],[4],[5]]);
 assert.equal(r.needed,9007199254741995n);
 assert.equal(cashPlan([],d,'2026-02-30'),null);
 assert.equal(cashPlan([],d,'2026-11-01'),null);
});
test('duplicate documents require independent records of one supplier, including settled invoices',()=>{
 const b=bill(2,'','0','a',' D50 ','SETTLED');
 assert.deepEqual(repeated([bill(1,''),b,b,bill(3,'','1','b'),bill(4,'','1','a','D50','CANCELLED'),
    bill(5,'','1','a',''),bill(6,'','1','a','  ')]).map(group=>group.map(v=>v.id)),[[1,2]]);
});
test('reimbursements are allocated by employee identity even for homonyms and partial payments',()=>{
 const a={id:'a',employeeId:'11',employee:'Maíra',left:'300',day:'2026-07-12'};
 const rows=settlements([a,{...a,id:'b',employeeId:'22'},{...a,id:'c',left:'21'},{...a,id:'d',left:'0'}]);
 assert.deepEqual(rows.map(g=>[g.items.length,g.total]),[[2,321n],[1,300n]]);
});
test('open advances use company calendar days including leap day, never infer a due date',()=>{
 const a={id:'a',day:'2024-02-28',open:'300'};
 assert.deepEqual(aging([a,{...a,id:'b',day:'2024-03-01'},{...a,id:'c',open:'0'}],'2024-03-01',2),[{item:a,days:2}]);
 assert.equal(aging([],a.day,0),null);
 assert.equal(aging([],a.day,1.5),null);
});
test('budget pressure separates existing shortfalls from pending exposure, excluding exact cover',()=>{
 const l={id:'a',available:'-1',pending:'1'};
 assert.deepEqual(pressure([{...l,id:'b',available:'0'},l,{...l,id:'c',available:'1'}]).map(x=>[x.line.id,x.after]),[['a',-2n],['b',-1n]]);
});
test('a proposed expense applies independently to selected limits without netting headroom',()=>{
 const rows=[{id:'a',available:'900',pending:'350'},{id:'b',available:'90',pending:'0'}];
 const calc=simulate(rows,new Set(['a','b']),'6,00');
 assert.deepEqual(calc.map(x=>[x.after,x.withPending]),[[300n,-50n],[-510n,-510n]]);
 for (const v of ['0','0,123','-3','1e3','']) assert.equal(simulate(rows,new Set(['a']),v),null);
 assert.equal(simulate(rows,new Set(['missing']),'1,00'),null);
 assert.equal(simulate(rows,new Set([]),'1,00'),null);
});
const valid={basis:'DISTANCE',product:'GASOLINE',imported:false,spans:1,insufficient:0,usage:20000,quantity:2000,cost:1200};
const v=(id,totals,waiting={fuelings:0})=>({id,totals,waiting});
test('compare weighted tank intervals without mixing fuels, hours, imports or unsupported measures',()=>{
 const a=v(1,[valid,{...valid,imported:true},{...valid,basis:'HOURS'},{...valid,product:'DIESEL'}]);
 const b=v(2,[{...valid,usage:12000,quantity:1000}]);
 const groups=benchmarks([a,b,a,v(3,[{...valid,spans:0,insufficient:1}])]);
 assert.equal(groups.length,4);
 const g=groups.find(x=>x.members.length===2);
 assert.deepEqual([g.usage,g.quantity,g.cost],[32000n,3000n,2400n]);
 assert.deepEqual(g.members.map(x=>x.vehicle.id),[1,2]);
});
test('data quality distinguishes incomplete intervals and open tank chains',()=>{
 const a=v(1,[{...valid,insufficient:2}]), b=v(2,[],{fuelings:3}), c=v(3,[],{fuelings:0,reason:'NO_METER'});
 assert.deepEqual(missingData([a,b,c,v(4,[valid])]).map(x=>[x.vehicle.id,x.incomplete]),[[1,2],[2,0],[3,0]]);
});
