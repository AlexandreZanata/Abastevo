import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred, json, uuid } from './support.mjs';
const {load, cleanup}=compile();
process.on('exit', cleanup);
const {ApiError, CompanyApi}=await load('api');
const {Inbox}=await load('notices');
const account=uuid(1), org=uuid(2), member=uuid(3), id=uuid(4), op=uuid(5);
const auth={accountId:account,organization:{id:org,membershipId:member,name:'Vitória'}};
const other={...auth,organization:{id:uuid(80),membershipId:uuid(81),name:'Outra'}};
const root='/v1/orgs/'+org+'/memberships/'+member+'/';
const notices='notifications/self/', preferences='notification-preferences/self/';
const mode={data_mode:'SYNTHETIC'}, at='2026-11-01T18:00:00Z';
const required='org.lifecycle.closure_requested', optional='data.watch.changed';
const first={id,kind:required,template:required,created_at:at,read_at:null,link_path:null,params:{closes_on:'2026-12-01'}};
const second={...first,id:uuid(7),kind:optional,template:optional,params:{source:'ANP',change:'DECREASE',survey_end:'2026-10-31'}};
const page=(notices=[first],next_cursor='')=>({...mode,notices,next_cursor});
const mandatory={kind:required,mandatory:true,muted:false,revision:0};
const preference={kind:optional,mandatory:false,muted:false,revision:0};
const prefs=(values=[mandatory,preference])=>({...mode,preferences:values});
const fixture=(handler,selected=auth)=>{
 const calls=[],lost=[];
 const api={privatePost(path,body,signal){calls.push([path,structuredClone(body),signal]);return handler(path.slice(root.length),body,signal);}};
 const box=new Inbox(api,()=>{},v=>lost.push(v));box.select(selected);
 return {box,calls,lost};
};
test('only the five private own-member inbox and preference endpoints are admitted',async()=>{
 const calls=[];
 const api=new CompanyApi(async (path,init)=>{
   if(path.endsWith('/session/read'))return json({},401);
   if(path.endsWith('/keys/login'))return json({account:{account_id:account},session:{family_id:uuid(50),access_token:'exchange'}});
   if(path.endsWith('/session/login'))return json({account_id:account,authenticated_at:at,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'a'.repeat(64)});
   calls.push(path);return json({});
 });
 await api.signIn('synthetic');
 for(const route of [notices+'list',notices+'count',notices+id+'/read',preferences+'read',preferences+'update']) await api.privatePost(root+route,{});
 for(const route of ['notifications/list','notifications/admin/list',notices+'read',notices+'count/',notices+'list?filter=all',notices+'bad/read',notices+id+'/delete',
   preferences+'list',preferences+'update/',preferences+'../read'])await assert.rejects(api.privatePost(root+route,{}),{kind:'denied'});
 assert.equal(calls.length,5);
});
test('selected member only, no unrelated role hint, bound unread pagination and receipt before removing the item',async()=>{
 const wait=deferred();
 const {box,calls}=fixture((path,b)=>path===notices+'list'?(b.cursor?page([second]):page([first],'cursor_1')):wait.promise);
 await box.list(true); await box.next();
 assert.equal(box.state.items.length,2);assert.match(box.state.items[0].text,/01\/12\/2026/);assert.match(box.state.items[1].text,/queda/);
 assert.deepEqual(calls.slice(0,2).map(c=>c.slice(0,2)),[[root+notices+'list',{unread_only:true,limit:20}],[root+notices+'list',{unread_only:true,limit:20,cursor:'cursor_1'}]]);
 await box.mark(uuid(61),op);
 const pending=box.mark(id,op);
 await box.mark(id,uuid(62));assert.equal(box.state.items.length,2);assert.equal(calls.length,3);
 assert.deepEqual(calls[2].slice(0,2),[root+notices+id+'/read',{schema_version:1,operation_id:op}]);
 wait.resolve({...mode,operation_id:op,replayed:false,notice:{...first,read_at:at}});await pending;
 assert.deepEqual(box.state.items.map(v=>v.id),[second.id]);
 box.select({...auth,organization:{...auth.organization,membershipId:'invalid'}});await box.list();assert.equal(calls.length,3);
});
test('new findings show only their number and refuse any other shape',async()=>{
 const kind='find.finding.raised',raised=count=>({...first,kind,template:kind,params:{count}});
 for(const [n,text] of [['1',/1 novo achado para/],['12',/12 novos achados/]]){
  const {box}=fixture(()=>page([raised(n)]));await box.list();assert.match(box.state.items[0].text,text);
 }
 for(const bad of ['0','-1','1e3','<b>',7]){const {box}=fixture(()=>page([raised(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
test('a reimbursement notice names the change without an amount or another shape',async()=>{
 const kind='exp.reimbursement.changed',changed=params=>({...first,kind,template:kind,params});
 for(const [change,text] of [['PAYMENT',/registrou um reembolso/],['REVERSAL',/estornou/]]){
  const {box}=fixture(()=>page([changed({change})]));await box.list();assert.match(box.state.items[0].text,text);assert.doesNotMatch(box.state.items[0].text,/R\$|[0-9]/);
 }
 for(const bad of [{},{change:'OTHER'},{change:'PAYMENT',amount:'1'}]){const {box}=fixture(()=>page([changed(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
test('an advance notice names the change without an amount or another shape',async()=>{
 const kind='exp.advance.changed',changed=params=>({...first,kind,template:kind,params});
 for(const [change,text] of [['GIVEN',/entregue a você/],['SETTLEMENT',/acertou uma despesa/],['RETURN',/devolução/],['REVERSAL',/estornou/]]){
  const {box}=fixture(()=>page([changed({change})]));await box.list();assert.match(box.state.items[0].text,text);assert.doesNotMatch(box.state.items[0].text,/R\$|[0-9]/);
 }
 for(const bad of [{},{change:'PAYMENT'},{change:'GIVEN',amount:'1'}]){const {box}=fixture(()=>page([changed(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
test('a decision notice names the record and the outcome without the reason or another shape',async()=>{
 const kind='appr.record.decided',changed=params=>({...first,kind,template:kind,params});
 for(const [record,outcome,text] of [['FUELING','RETURNED',/^Um abastecimento seu foi devolvido\. .*corrija/],['EXPENSE','REJECTED',/^Uma despesa sua foi recusada\. /],['TRIP','RETURNED',/^Uma viagem sua foi devolvida\. /]]){
  const {box}=fixture(()=>page([changed({record,outcome})]));await box.list();assert.match(box.state.items[0].text,text);assert.doesNotMatch(box.state.items[0].text,/R\$|[0-9]/);
 }
 for(const bad of [{record:'TRIP'},{record:'OTHER',outcome:'RETURNED'},{record:'TRIP',outcome:'APPROVED'},{record:'TRIP',outcome:'RETURNED',reason:'Foto'}]){const {box}=fixture(()=>page([changed(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
test('a delegation notice names the role and the change, never a person',async()=>{
 const kind='auth.delegation.changed',changed=params=>({...first,kind,template:kind,params});
 for(const [change,text] of [['GIVEN',/recebeu por tempo limitado a função Supervisor\. /],['ENDED',/função Supervisor foi encerrada/]]){
  const {box}=fixture(()=>page([changed({change,role:'SUPERVISOR'})]));await box.list();assert.match(box.state.items[0].text,text);
 }
 for(const bad of [{change:'GIVEN'},{change:'OTHER',role:'SUPERVISOR'},{change:'GIVEN',role:'OWNER'},{change:'GIVEN',role:'SUPERVISOR',name:'Ana'}]){const {box}=fixture(()=>page([changed(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
test('the initial preference omits revision and the next update carries it; mandatory alerts cannot be muted',async()=>{
 const {box,calls}=fixture((path,b)=>path===preferences+'read'?prefs():({...mode,operation_id:b.operation_id,replayed:false,
   preference:{...preference,revision:(b.revision??0)+1,muted:b.muted}}));
 await box.preferences();await box.change(required,op);await box.change('invented',op);assert.equal(calls.length,1);
 await box.change(optional,op);await box.change(optional,uuid(8));
 assert.deepEqual(calls.slice(1).map(c=>c.slice(0,2)),[
   [root+preferences+'update',{schema_version:1,operation_id:op,kind:optional,muted:true}],
   [root+preferences+'update',{schema_version:1,operation_id:uuid(8),kind:optional,muted:false,revision:1}]]);
 assert.equal(box.state.preferences[1].revision,2);
});
test('ambiguous writes reuse the operation once; a replay re-reads the current preference, conflict clears stale options',async()=>{
 let options=prefs(), attempt=0;
 const {box,calls}=fixture((path,b)=>{
  if(path===preferences+'read')return options;
  if(++attempt===1)throw new ApiError('unavailable');
  if(attempt===2)return {...mode,operation_id:b.operation_id,replayed:true,preference:{...preference,revision:1,muted:true}};
  throw new ApiError('conflict');
 });
 await box.preferences();await box.change(optional,op);assert.ok(box.retryable);await box.change(optional,uuid(99));
 options=prefs([{...preference,revision:2}]);
 await box.retry();assert.equal(box.retryable,false);assert.deepEqual(calls[1][1],calls[2][1]);assert.equal(box.state.preferences[0].revision,2);
 await box.change(optional,uuid(20));assert.equal(box.retryable,false);assert.equal(box.state.preferences.length,0);assert.match(box.state.message,/novamente/);
});
test('untrusted templates, links, malformed parameters, mandatory flag substitution and mismatched receipts fail closed',async()=>{
 for(const patch of [{link_path:'https://invalid.invalid/'},{link_path:'/empresas/organizacoes/'+other.organization.id+'/'},{template:'other.text'},
   {params:{closes_on:'2026-02-31'}},{params:{...first.params,secret:'private'}},{read_at:at}]){
   const {box}=fixture(()=>page([{...first,...patch}]));await box.list(true);assert.equal(box.state.items.length,0);
 }
 for(const bad of [{...mandatory,mandatory:false},{...mandatory,muted:true},{...preference,revision:-1}]){
  const {box}=fixture(()=>prefs([bad]));await box.preferences();assert.equal(box.state.preferences.length,0);
 }
 const {box}=fixture(path=>path===notices+'list'?page():({...mode,operation_id:uuid(38),replayed:false,notice:{...first,read_at:at}}));
 await box.list();await box.mark(id,op);assert.ok(box.retryable);assert.equal(box.state.items[0].read,null);
});
test('scope replacement aborts reads and commands, permission loss purges private state and a fresh refusal resets the shell',async()=>{
 for(const action of ['mark','preferences','list']){
  const wait=deferred(); const {box,calls}=fixture(path=>action==='mark'&&path===notices+'list'?page():wait.promise);
  if(action==='mark')await box.list();
  const pending=action==='mark'?box.mark(id,op):box[action]();
  box.select(other);assert.equal(calls.at(-1)[2].aborted,true);
  wait.resolve(action==='list'?page():action==='preferences'?prefs():{...mode,notice:{...first,read_at:at},operation_id:op,replayed:false});
  await pending;assert.equal(box.state.items.length+box.state.preferences.length,0);assert.equal(box.state.authority.organization.id,other.organization.id);
 }
 for(const refusal of ['denied','fresh','unauthenticated']){
  const {box,lost}=fixture(path=>{if(path===notices+'list')return page();throw new ApiError(refusal);});
  await box.list();await box.preferences();assert.equal(box.state.items.length,0);assert.equal(box.retryable,false);
  assert.equal(lost.length,refusal==='denied'?0:1);
 }
});
// B-BR-EMP-852: the overdue findings are one notice with only their number.
test('overdue findings say how many wait without a responsible person',async()=>{
 const kind='find.finding.overdue',overdue=params=>({...first,kind,template:kind,params});
 for(const [count,text] of [['1',/^1 achado está há 15 dias ou mais sem responsável/],['500',/^500 achados estão há 15 dias/]]){
  const {box}=fixture(()=>page([overdue({count})]));await box.list();assert.match(box.state.items[0].text,text);
 }
 for(const bad of [{},{count:'0'},{count:'1',record:'x'}]){const {box}=fixture(()=>page([overdue(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
// B-BR-EMP-684, BR-FLEET-013: only the number of assets, never which or whose.
test('a reached expected end says how many assets held from others',async()=>{
 const kind='fleet.tenure.ended',ended=params=>({...first,kind,template:kind,params});
 for(const [count,text] of [['1',/^1 veículo ou equipamento de terceiros chegou ao término previsto/],['12',/^12 veículos ou equipamentos de terceiros chegaram/]]){
  const {box}=fixture(()=>page([ended({count})]));await box.list();assert.match(box.state.items[0].text,text);
 }
 for(const bad of [{},{count:'0'},{count:'1',supplier:'x'}]){const {box}=fixture(()=>page([ended(bad)]));await box.list();assert.equal(box.state.items.length,0);}
});
// BR-MAINT-013, BR-MAINT-009: how many services began to need attention.
test('overdue services and silent meters say how many and where to look',async()=>{
 for(const [kind,count,text] of [['maint.service.overdue','1',/^1 manutenção preventiva venceu\. Confira em Manutenção/],['maint.service.overdue','7',/^7 manutenções preventivas venceram/],
  ['maint.reading.missing','1',/^1 plano de manutenção depende .*prazo da empresa/],['maint.reading.missing','3',/^3 planos de manutenção dependem/]]){
  const {box}=fixture(()=>page([{...first,kind,template:kind,params:{count}}]));await box.list();assert.match(box.state.items[0].text,text);
 }
 for(const bad of [{},{count:'0'},{count:'1',record:'x'}]){const kind='maint.service.overdue';const {box}=fixture(()=>page([{...first,kind,template:kind,params:bad}]));await box.list();assert.equal(box.state.items.length,0);}
});
// B-BR-EMP-856.
test('a kind this panel does not know keeps the rest of the inbox, is never a link and has no preference',async()=>{
 const newer={...first,id:uuid(9),kind:'rpt.schedule.ready',template:'rpt.schedule.ready',params:{secret:'private'},link_path:'https://invalid.invalid/'};
 const {box}=fixture((path,b)=>{
  if(path===notices+'list')return page([newer,first]);
  if(path===preferences+'read')return prefs([mandatory,{kind:newer.kind,mandatory:false,muted:false,revision:0},preference]);
  return {...mode,operation_id:b.operation_id,replayed:false,notice:{...newer,read_at:at}};
 });
 await box.list();await box.preferences();
 assert.equal(box.state.items.length,2);assert.equal(box.state.items[0].title,'Aviso');assert.match(box.state.items[0].text,/Recarregue a página/);
 assert.doesNotMatch(JSON.stringify(box.state.items[0]),/private|invalid\.invalid/);
 assert.deepEqual(box.state.preferences.map(p=>p.kind),[required,optional]);
 await box.mark(newer.id,op);assert.deepEqual(box.state.items.map(v=>v.id),[id]);
 for(const bad of [{kind:'<b>',template:'<b>'},{kind:7},{id:'x'},{created_at:'yesterday'},{read_at:'never'}]){
  const {box}=fixture(()=>page([{...newer,...bad}]));await box.list();assert.equal(box.state.items.length,0);
 }
});
// B-BR-EMP-854, B-BR-EMP-855.
test('the unread count is read on its own route and any failure or odd shape shows nothing',async()=>{
 let answer={...mode,unread:3,more:false};
 const {box,calls,lost}=fixture(()=>{if(answer instanceof Error)throw answer;return answer;});
 await box.count();assert.equal(box.state.waiting,'3');
 assert.deepEqual(calls[0].slice(0,2),[root+notices+'count',{}]);
 answer={...mode,unread:99,more:true};await box.count();assert.equal(box.state.waiting,'99+');
 for(const bad of [{...mode,unread:0,more:false},{...mode,unread:100,more:false},{...mode,unread:5,more:true},{...mode,unread:-1,more:false},{...mode,unread:'3',more:false},{unread:3,more:false},
   new ApiError('unavailable'),new ApiError('denied'),new ApiError('limited')]){
  answer={...mode,unread:2,more:false};await box.count();assert.equal(box.state.waiting,'2');
  answer=bad;await box.count();assert.equal(box.state.waiting,'');
 }
 assert.equal(lost.length,0);assert.equal(box.state.message,'');
 answer=new ApiError('unauthenticated');await box.count();assert.equal(lost.length,1);
});
test('a count of another company or an older request never reaches the menu',async()=>{
 const waits=[deferred(),deferred(),deferred()];let n=0;
 const {box}=fixture(()=>waits[n++].promise);
 const old=box.count(),current=box.count();
 waits[1].resolve({...mode,unread:1,more:false});await current;
 waits[0].resolve({...mode,unread:7,more:false});await old;assert.equal(box.state.waiting,'1');
 const pending=box.count();box.select(other);assert.equal(box.state.waiting,'');
 waits[2].resolve({...mode,unread:8,more:false});await pending;assert.equal(box.state.waiting,'');
});

// B-BR-EMP-859, 860: a schedule tells with a report code or a number.
test('report schedules say which report is ready, paused or skipped',async()=>{
 const of=(kind,params)=>({...first,kind,template:kind,params});
 const said=async(kind,params)=>{const {box}=fixture(()=>page([of(kind,params)]));await box.list();return box.state.items[0]?.text;};
 assert.equal(await said('rpt.report.ready',{report:'TRIP_LOGBOOK'}),'O relatório agendado Diário de viagens está pronto. Baixe em Exportações em até 24 horas.');
 assert.equal(await said('rpt.schedule.paused',{report:'PERIOD_SUMMARY'}),'O agendamento de Resumo do período foi pausado porque o responsável perdeu o acesso. Confira em Exportações.');
 assert.equal(await said('rpt.schedule.skipped',{count:'1'}),'Um destinatário ficou sem o relatório agendado. Confira o agendamento em Exportações.');
 assert.match(await said('rpt.schedule.skipped',{count:'3'}),/^3 destinatários ficaram sem/);
 for(const [kind,bad] of [['rpt.report.ready',{}],['rpt.report.ready',{report:'OTHER'}],['rpt.schedule.paused',{report:'TRIP_LOGBOOK',x:'1'}],['rpt.schedule.skipped',{count:'0'}]])
  assert.equal(await said(kind,bad),undefined);
});

// B-BR-EMP-867: the owners hear about a request for the complete export.
test('a request for the complete export tells its owner and carries no value',async()=>{
 const of=params=>({...first,kind:'rpt.full_export.requested',template:'rpt.full_export.requested',params});
 const {box}=fixture(()=>page([of({})]));await box.list();
 assert.equal(box.state.items[0].title,'Exportação completa da empresa');
 assert.match(box.state.items[0].text,/^Foi pedida a exportação completa dos registros da empresa\./);
 const bad=fixture(()=>page([of({by:'x'})])).box;await bad.list();assert.equal(bad.state.items[0],undefined);
 // It is mandatory: listed with the others and never offered to be muted.
 const kind={kind:'rpt.full_export.requested',mandatory:true,muted:false,revision:0};
 const listed=fixture(()=>prefs([kind,mandatory,preference])).box;await listed.preferences();
 assert.deepEqual(listed.state.preferences.map(p=>[p.kind,p.mandatory]),[[kind.kind,true],[required,true],[optional,false]]);
 const substituted=fixture(()=>prefs([{...kind,mandatory:false}])).box;await substituted.preferences();assert.equal(substituted.state.preferences.length,0);
});

// BR-ORG-029 and BR-IDN-011: both are mandatory and say only what the server sent.
test('the owners read a suspension and its reason, and the issuer reads that an invitation ended',async()=>{
 const suspended='org.lifecycle.suspension_changed', locked='idn.invitation.locked';
 const read=async(kind,params)=>{const {box}=fixture(()=>page([{...first,kind,template:kind,params}]));await box.list();return box.state.items[0];};
 assert.deepEqual((({title,text})=>[title,text])(await read(suspended,{change:'SUSPENDED',reason:'BILLING'})),
  ['Suspensão da empresa','O Abastevo suspendeu a empresa por situação da cobrança. Você pode consultar os registros permitidos.']);
 assert.equal((await read(suspended,{change:'REACTIVATED',reason:'LEGAL'})).text,'Terminou a suspensão da empresa por exigência legal.');
 assert.match((await read(locked,{})).text,/^Um convite que você enviou foi cancelado depois de cinco códigos errados\./);
 for(const [kind,params] of [[suspended,{}],[suspended,{change:'SUSPENDED'}],[suspended,{change:'SUSPENDED',reason:'OTHER'}],[suspended,{change:'CLOSED',reason:'BILLING'}],
  [suspended,{change:'SUSPENDED',reason:'BILLING',note:'x'}],[locked,{person:'x'}]])assert.equal(await read(kind,params),undefined);
 const listed=fixture(()=>prefs([locked,suspended].map(kind=>({kind,mandatory:true,muted:false,revision:0})))).box;await listed.preferences();
 assert.deepEqual(listed.state.preferences.map(p=>p.title),['Convites cancelados por códigos errados','Suspensão da empresa']);
 const muted=fixture(()=>prefs([{kind:locked,mandatory:false,muted:true,revision:1}])).box;await muted.preferences();assert.equal(muted.state.preferences.length,0);
});
