import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const {load,cleanup}=compile();const {CompanyController,unavailableMemberships}=await load('controller');const {ApiError}=await load('api');process.on('exit',cleanup);
const a={id:uuid(2),membershipId:uuid(3),name:'Empresa A sintética'}, b={id:uuid(4),membershipId:uuid(5),name:'Empresa B sintética'};
const org=id=>({kind:'organization',id});
function fixture(source){
 const session={authenticated:true,deadline:Date.now()+3600_000,async read(){if(!this.authenticated)throw new ApiError('unauthenticated');return {accountId:uuid(1)};},async signIn(){this.authenticated=true;return {accountId:uuid(1)};},forget(){this.authenticated=false;},async signOut(){this.forget();}};
 const states=[];const authority=source??{async list(){return {accountId:uuid(1),organizations:[a,b]};},async authorize(accountId,id){return {accountId,organization:id===a.id?a:b};}};
 const quiet=[];const controller=new CompanyController(session,authority,(state,unchanged)=>{states.push(structuredClone(state));quiet.push(unchanged===true);});
 return {controller,session,states,quiet,source:authority};
}
test('deep links and picker require current account-bound memberships and authority; empty/unavailable differ',async()=>{
 const f=fixture();await f.controller.navigate(org(a.id));assert.equal(f.controller.state.selected.id,a.id);
 await f.controller.navigate(org(uuid(9)));assert.equal(f.controller.state.phase,'denied');assert.equal(f.controller.state.selected,null);
 f.source.list=async()=>({accountId:uuid(1),organizations:[]});await f.controller.navigate({kind:'overview'});assert.equal(f.controller.state.phase,'empty');
 const absent=fixture(unavailableMemberships);await absent.controller.navigate({kind:'overview'});assert.equal(absent.controller.state.phase,'unavailable');
 for(const authority of [{accountId:uuid(9),organization:a},{accountId:uuid(1),organization:b},{accountId:uuid(1),organization:{...a,membershipId:uuid(9)}}]){
  const g=fixture();g.source.authorize=async()=>authority;await g.controller.navigate(org(a.id));assert.equal(g.controller.state.phase,'denied');assert.equal(g.controller.state.selected,null);
 }
});
test('switch clears prior content synchronously; late responses cannot overwrite the new organization',async()=>{
 const f=fixture();await f.controller.navigate(org(a.id));
 const late=deferred();let oldSignal;
 f.source.authorize=async(accountId,id,signal)=>{if(id===a.id){oldSignal=signal;return late.promise;}return {accountId,organization:b};};
 const old=f.controller.navigate(org(a.id));await new Promise(setImmediate);
 const next=f.controller.navigate(org(b.id));assert.equal(f.controller.state.selected,null);assert.deepEqual(f.controller.state.organizations,[]);
 await next;assert.equal(oldSignal.aborted,true);assert.equal(f.controller.state.selected.id,b.id);
 late.resolve({accountId:uuid(1),organization:a});await old;assert.equal(f.controller.state.selected.id,b.id);
});
test('logout, session denial and stale loads leave no private scope; logout failures stay honest',async()=>{
 const f=fixture();const late=deferred();f.source.list=()=>late.promise;
 const loading=f.controller.navigate(org(a.id));await new Promise(setImmediate);
 f.session.signOut=async()=>{f.session.forget();throw new Error('PRIVATE-OUTPUT');};
 await f.controller.signOut();assert.equal(f.controller.state.phase,'signed-out');assert.match(f.controller.state.message,/não pôde ser confirmada/);
 late.resolve({accountId:uuid(1),organizations:[a]});await loading;assert.equal(f.controller.state.selected,null);assert.deepEqual(f.controller.state.organizations,[]);
 const g=fixture();g.session.read=async()=>{throw new ApiError('unauthenticated');};await g.controller.navigate(org(a.id));assert.equal(g.controller.state.phase,'signed-out');assert.equal(g.session.authenticated,false);
 const h=fixture();h.source.authorize=async()=>{throw new ApiError('denied');};await h.controller.navigate(org(a.id));assert.equal(h.controller.state.phase,'denied');assert.equal(h.controller.state.selected,null);
});
test('navigation during logout cannot cancel the server logout or hide its failure from the request',async()=>{
 const f=fixture();await f.controller.navigate(org(a.id));
 const pending=deferred();let received='unset';
 f.session.signOut=async signal=>{received=signal;f.session.forget();await pending.promise;};
 const out=f.controller.signOut();await new Promise(setImmediate);
 await f.controller.navigate({kind:'overview'});f.controller.reset();
 assert.equal(received,undefined);pending.resolve();await out;
 assert.equal(f.controller.state.phase,'signed-out');assert.equal(f.session.authenticated,false);
});
test('a tab-return recheck keeps the current view, renders unchanged answers as unchanged and still clears refusals',async()=>{
 const f=fixture();await f.controller.navigate(org(a.id));let seen=f.states.length;
 await f.controller.revalidate(org(a.id));
 assert.deepEqual(f.states.slice(seen).map(s=>s.phase),['ready']);assert.deepEqual(f.quiet.slice(seen),[true]);
 const pending=deferred();f.source.authorize=async()=>pending.promise;seen=f.states.length;
 const recheck=f.controller.revalidate(org(a.id));await new Promise(setImmediate);
 assert.equal(f.states.length,seen);assert.equal(f.controller.state.selected.id,a.id);
 pending.resolve({accountId:uuid(1),organization:{...a,name:'Empresa A renomeada'}});await recheck;
 assert.equal(f.quiet.at(-1),false);assert.equal(f.controller.state.selected.name,'Empresa A renomeada');
 f.source.authorize=async()=>{throw new ApiError('denied');};await f.controller.revalidate(org(a.id));
 assert.equal(f.controller.state.phase,'denied');assert.equal(f.controller.state.selected,null);assert.equal(f.quiet.at(-1),false);
 const late=deferred();f.source.authorize=async(accountId,id)=>id===a.id?late.promise:{accountId,organization:b};
 const stale=f.controller.revalidate(org(a.id));await new Promise(setImmediate);
 await f.controller.navigate(org(b.id));late.resolve({accountId:uuid(1),organization:a});await stale;
 assert.equal(f.controller.state.selected.id,b.id);
 const absent=fixture(unavailableMemberships);await absent.controller.navigate({kind:'overview'});seen=absent.states.length;
 await absent.controller.revalidate({kind:'overview'});
 assert.deepEqual(absent.states.slice(seen).map(s=>s.phase),['unavailable']);assert.deepEqual(absent.quiet.slice(seen),[true]);
 absent.session.forget();await absent.controller.revalidate({kind:'overview'});assert.equal(absent.controller.state.phase,'signed-out');
});
test('a stale account proof at sign-in asks for a new sign-in instead of a key correction',async()=>{
 const f=fixture();f.session.forget();f.session.signIn=async()=>{throw new ApiError('fresh');};
 await f.controller.signIn('key',{kind:'overview'});
 assert.equal(f.controller.state.phase,'signed-out');assert.equal(f.controller.state.message,'Sua confirmação de acesso expirou. Entre novamente.');
});
test('an authentication refusal clears the current membership directory port',async()=>{
 let clears=0;let valid=true;
 const accountId=uuid(1),organization={id:uuid(2),membershipId:uuid(3),name:'Synthetic organization'};
 const session={authenticated:true,deadline:Date.now()+3600000,async read(){if(!valid)throw new ApiError('unauthenticated');return {accountId};},forget(){this.authenticated=false;}};
 const source={async list(){return {accountId,organizations:[organization]};},async authorize(){return {accountId,organization};},clear(){clears++;}};
 const controller=new CompanyController(session,source,()=>{});await controller.navigate({kind:'organization',id:organization.id});assert.equal(controller.state.phase,'ready');valid=false;await controller.revalidate({kind:'organization',id:organization.id});assert.equal(controller.state.phase,'signed-out');assert.equal(clears,1);
});
test('isolated setup confirms session before bypassing operational discovery without creating authority',async()=>{
 const f=fixture({async list(){throw new Error('Operational discovery must not admit setup');},async authorize(){throw new Error('No fabricated operational authority');}});
 await f.controller.navigate({kind:'setup',id:a.id});assert.equal(f.controller.state.phase,'setup');assert.equal(f.controller.state.setupAccountId,uuid(1));assert.equal(f.controller.state.authority,undefined);
 f.session.forget();await f.controller.navigate({kind:'create'});assert.equal(f.controller.state.phase,'signed-out');
});
test('the suspended notice follows the directory and disappears with the session',async()=>{
 const f=fixture();f.source.list=async()=>({accountId:uuid(1),organizations:[],suspended:['Empresa C sintética']});
 await f.controller.navigate({kind:'overview'});assert.equal(f.controller.state.phase,'empty');assert.deepEqual(f.controller.state.suspended,['Empresa C sintética']);
 f.source.list=async()=>({accountId:uuid(1),organizations:[a]});await f.controller.navigate({kind:'overview'});assert.equal(f.controller.state.suspended,undefined);
 f.source.list=async()=>({accountId:uuid(1),organizations:[a],suspended:['Empresa C sintética']});await f.controller.navigate(org(a.id));assert.deepEqual(f.controller.state.suspended,['Empresa C sintética']);
 f.controller.reset();assert.equal(f.controller.state.suspended,undefined);
});
test('each sign-in refusal says what happened and only a refused key asks for another key',async()=>{
 const detail=(retryAfter,noAnswer=false)=>['',[],null,{retryAfter,noAnswer}];
 for(const [error,message,refused] of [
  [new ApiError('unauthenticated','account.key-invalid'),/Nenhuma conta usa essa chave/,true],
  [new ApiError('denied','account.account-suspended'),/suspensa. Fale com o suporte/,false],
  [new ApiError('denied','account.account-deleted'),/excluída/,false],
  [new ApiError('limited','account.session-budget-exhausted'),/aparelhos demais. Saia da conta em um deles/,false],
  [new ApiError('limited',...detail(125)),/Espere 3 minutos/,false],
  [new ApiError('limited',...detail(30)),/Espere um minuto/,false],
  [new ApiError('unavailable'),/fora do ar/,false],
  [new ApiError('unavailable',...detail(0,true)),/Sem resposta do servidor/,false],
  [new ApiError('unauthenticated'),/data e a hora do aparelho/,false],
  [new ApiError('denied'),/Não foi possível entrar/,false],
  [new Error('PRIVATE'),/fora do ar/,false],
 ]){
  const f=fixture();f.session.forget();f.session.signIn=async()=>{throw error;};await f.controller.signIn('key',{kind:'overview'});
  assert.match(f.controller.state.message,message);assert.doesNotMatch(f.controller.state.message,/account\.|PRIVATE/);assert.equal(f.controller.keyRefused,refused);
  f.controller.reset();assert.equal(f.controller.keyRefused,false);
 }
});
