import test from 'node:test';
import assert from 'node:assert/strict';
import {compile,uuid} from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CurrentMemberships,orgNotice}=await load('company');
const {onboarding}=await load('overview');
const company={id:uuid(1),membership_id:uuid(2),name:'Synthetic'};
async function context(fields){
 const source=new CurrentMemberships({privatePost:async()=>({account_id:uuid(3),organizations:[{...company,...fields}],next_after_org_id:''})});
 return (await source.list(uuid(3),new AbortController().signal)).organizations[0];
}
test('B-BR-EMP-171 marks read-only organizations with plain reasons and refuses unknown lifecycle data',async()=>{
 const suspension=await context({state:'SUSPENDED',suspension_reason:'TERMS'});
 assert.match(orgNotice(suspension),/suspensa.*termos/i);
 assert.match(orgNotice(await context({state:'ARCHIVED',suspension_reason:''})),/arquivada/i);
 assert.match(orgNotice(await context({state:'PENDING_SETUP',suspension_reason:''})),/configuração/i);
 assert.equal(orgNotice(await context({state:'ACTIVE',suspension_reason:''})),'');
 for (const item of [{state:'CLOSED'},{state:'SUSPENDED'},{state:'UNKNOWN'},{state:'ACTIVE',suspension_reason:'SECURITY'},
   {state:'ARCHIVED',suspension_reason:'unknown'},{suspension_reason:'TERMS'}]) await assert.rejects(context(item));
});
test('JRN-01 suggests one next step using only confirmed records, never guesses from incomplete pages',()=>{
 const empty={items:[],nextCursor:''}, one=data=>({items:[data],nextCursor:''});
 const invites=one({state:'ACCEPTED',grants:[{role:'DRIVER'}]});
 const vehicle=one({state:'ACTIVE',kind:'VEHICLE'});
 assert.equal(onboarding(empty,empty,empty).target,'employees-title');
 assert.equal(onboarding(one({state:'EXPIRED',grants:[]}),empty,empty).target,'employees-title');
 assert.equal(onboarding(invites,empty,empty).target,'fleet-title');
 assert.equal(onboarding(invites,vehicle,empty).target,'missions-title');
 assert.equal(onboarding(invites,vehicle,one({state:'COMPLETED'})).completed,1);
 const partial=onboarding({...invites,nextCursor:'more'},vehicle,empty);
 assert.equal(partial.partial,true);
 assert.equal(partial.target,'');
 assert.equal(onboarding(one({state:'ACCEPTED',grants:[{role:'ADMIN'}]}),vehicle,empty).target,'employees-title');
});
