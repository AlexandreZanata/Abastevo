import test from 'node:test';
import assert from 'node:assert/strict';
import {compile,uuid,deferred} from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CheckPanelController}=await load('checks');

// The checklist panel (B-BR-EMP-509, 510), over a source that answers when the test says.
const company=n=>({accountId:uuid(1),organization:{id:uuid(n),membershipId:uuid(n+1),name:'Synthetic'},permissions:[],invitationGrants:[],invitationValidityDays:7});
const run={id:uuid(30),assetId:uuid(20),outcome:'BLOCKING',revision:1};
const report={id:uuid(40),assetId:uuid(20),state:'REPORTED',revision:1,blocksUse:true,history:[],attachments:[]};
const page=items=>({items,nextCursor:''});
async function panel(edit={}){
 const c=new CheckPanelController({runs:async()=>page([run]),reports:async()=>page([report]),assets:async()=>page([]),
  run:async()=>run,report:async()=>report,availability:async()=>({availability:'BLOCKED'}),...edit},()=>{});
 c.open(company(2));await c.load();return c;
}

test('a record that answers after a change of company, or after a sign-out, is thrown away',async()=>{
 // The source ignores the cancellation, so only the panel can refuse the late answer.
 for(const [kind,open,id] of [['run','openRun',run.id],['report','openReport',report.id]])for(const leave of [c=>c.open(company(4)),c=>c.clear()]){
  const late=deferred();const c=await panel({[kind]:()=>late.promise});
  const pending=c[open](id);leave(c);
  const shown=structuredClone(c.state);
  late.resolve(kind==='run'?run:report);await pending;
  assert.deepEqual(structuredClone(c.state),shown,`${kind}: the late record changed the panel`);
  assert.equal(c.state[kind],null);
 }
});

test('a release needs a reason of 1 to 500 characters, and nothing is sent without one',async()=>{
 const sent=[];const c=await panel({release:async(_org,_id,body)=>{sent.push(body.reason);}});
 for(const [reason,goes] of [['',false],['   ',false],['x',true],['x'.repeat(500),true],['x'.repeat(501),false]]){
  await c.openRun(run.id);const before=sent.length;await c.release(reason);
  assert.equal(sent.length-before,goes?1:0,`${reason.length} characters`);
 }
});
