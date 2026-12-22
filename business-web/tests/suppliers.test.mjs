import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {ApiError}=await load('api');
const {Suppliers,supplierNames,supplierLabel}=await load('suppliers');
const org=uuid(1),id=uuid(2),operation=uuid(3),station=uuid(6);
const auth={accountId:uuid(4),organization:{id:org,name:'Empresa A',membershipId:uuid(5)},permissions:['fleet.supplier.manage']};
const root='/v1/orgs/'+org+'/fleet/suppliers/',mode={data_mode:'SYNTHETIC'};
const row={supplier_id:id,revision:3,kinds:['WORKSHOP'],name:'Oficina Central',document_kind:'CPF',document:'***.***.***-25',contact:'Balcão',updated_at:'2026-12-22T10:00:00Z'};
const page=(...items)=>({...mode,items,next_cursor:''});
const ack=(supplier=id)=>({...mode,supplier_id:supplier,replayed:false});
const input={kinds:['WORKSHOP'],name:' Oficina Central ',legalName:'',document:'529.982.247-25',municipality:'',state:'',contact:'',station:''};
function fixture(handler=p=>p.endsWith('list')?page(row):ack(p.endsWith('create')?operation:id),who=auth,find=()=>({station_id:station,display_name:'POSTO NORTE',cnpj_normalized:'12ABC34501DE35'})){
 const calls=[],lost=[],found=[];
 const c=new Suppliers({async privatePost(p,b,s){calls.push([p,b]);return handler(p,b,s);},async publicStation(v){found.push(v);return find(v);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost,found};
}
test('the registry is offered only with its permission and sends the filters it shows',async()=>{
 const {c,calls}=fixture();
 c.select({...auth,permissions:['fleet.asset.read']});await c.list();assert.equal(c.state.authority,null);assert.equal(calls.length,0);
 c.select(auth);await c.list();assert.deepEqual(calls[0],[root+'list',{limit:20}]);
 await c.list({archived:false,kind:'WORKSHOP',text:'  ofi '});assert.deepEqual(calls[1][1],{limit:20,kind:'WORKSHOP',text:'ofi'});
 await c.list({archived:false,kind:'BANK',text:''});await c.list({archived:false,kind:'',text:'x'.repeat(121)});assert.equal(calls.length,2);
 assert.equal(c.state.items[0].document,'***.***.***-25');
});
test('a whole CPF, unknown kinds, duplicates and a wrong archive state fail closed',async()=>{
 for(const bad of [{document:'52998224725'},{document:'12ABC34501DE35'},{document_kind:undefined},{kinds:[]},{kinds:['BANK']},{kinds:['STATION','STATION']},
   {name:''},{state:'XX'},{revision:0},{archived_at:'2026-12-22T10:00:00Z'},{station_id:'posto'}]){
  const {c}=fixture(()=>page({...row,...bad}));await c.list();assert.equal(c.state.items.length,0,JSON.stringify(bad));
 }
 const {c}=fixture(()=>page(row,row));await c.list();assert.equal(c.state.items.length,0);
 const other=fixture(()=>page({...row,document_kind:'CNPJ',document:'12ABC34501DE35'}));await other.c.list();assert.equal(other.c.state.items.length,1);
});
test('creating normalizes the document, leaves empty fields out and reads the page back',async()=>{
 const {c,calls}=fixture();await c.save(null,input,operation);
 assert.deepEqual(calls[0],[root+'create',{schema_version:1,operation_id:operation,kinds:['WORKSHOP'],name:'Oficina Central',document:'52998224725'}]);
 assert.deepEqual(calls[1],[root+'list',{limit:20}]);assert.equal(c.state.saved,1);
 await c.save(null,{...input,document:'',station:''},operation);assert.ok(!('document' in calls[2][1]));
 for(const bad of [{name:' '},{kinds:[]},{kinds:['BANK']},{document:'123'},{state:'ZZ'},{station},{kinds:['STATION'],station:'posto'}])await c.save(null,{...input,...bad},operation);
 assert.equal(calls.length,4);assert.match(c.state.message,/Confira/);
});
test('an edit keeps a document that was not touched and removes one that was emptied',async()=>{
 const {c,calls}=fixture();await c.list();
 const {document,...untouched}=input;
 await c.save(c.state.items[0],untouched,operation);assert.equal(calls[1][0],root+id+'/update');assert.ok(!('document' in calls[1][1]));assert.equal(calls[1][1].revision,3);
 await c.save(c.state.items[0],{...input,document:''},operation);assert.equal(calls[3][1].document,'');
 await c.save({...c.state.items[0]},input,operation);assert.equal(calls.length,5,'a record that left the screen is not sent');
});
test('a pilot company never sends a document or a contact',async()=>{
 const {c,calls}=fixture(undefined,{...auth,organization:{...auth.organization,dataMode:'PILOT'}});
 await c.save(null,{...input,contact:'Recado'},operation);
 assert.deepEqual(Object.keys(calls[0][1]).sort(),['kinds','name','operation_id','schema_version']);
});
test('a taken document keeps the page; a changed record clears it',async()=>{
 let code='SUPPLIER_DOCUMENT_TAKEN';
 const {c}=fixture(p=>{if(p.endsWith('list'))return page(row);throw new ApiError('conflict',code);});
 await c.list();await c.save(null,input,operation);assert.match(c.state.message,/já tem este documento/);assert.equal(c.state.items.length,1);assert.equal(c.state.saved,0);
 code='CONFLICT';await c.archive(c.state.items[0],operation);assert.equal(c.state.items.length,0);
});
test('a lost answer repeats the same operation and an archived supplier is not archived again',async()=>{
 let fail=true;
 const {c,calls}=fixture(p=>{if(p.endsWith('list'))return page(row);if(fail){fail=false;throw new ApiError('unavailable');}return ack();});
 await c.list();await c.archive(c.state.items[0],operation);assert.ok(c.retryable);
 await c.list();assert.equal(calls.length,2);
 await c.retry();assert.deepEqual(calls[1],calls[2]);assert.equal(c.state.saved,1);
 const old=fixture(()=>page({...row,archived_at:'2026-12-22T10:00:00Z'}));
 await old.c.list({archived:true,kind:'',text:''});await old.c.archive(old.c.state.items[0],operation);assert.equal(old.calls.length,1);
});
test('a station is found by its CNPJ, and a missing one does not stop the registration',async()=>{
 const {c,found}=fixture();await c.station('123');assert.equal(found.length,0);
 await c.station('12.abc.345/01de-35');assert.deepEqual(found,['12ABC34501DE35']);assert.deepEqual([c.state.station.id,c.state.station.name],[station,'POSTO NORTE']);
 const none=fixture(undefined,auth,()=>{throw new ApiError('denied');});await none.c.station('12ABC34501DE35');
 assert.equal(none.c.state.station,null);assert.match(none.c.state.message,/pode seguir/);assert.ok(!none.c.retryable);
});
test('changing the company discards a late answer',async()=>{
 const late=deferred(),{c}=fixture(()=>late.promise);const wait=c.list();c.select();late.resolve(page(row));await wait;
 assert.equal(c.state.items.length,0);assert.equal(c.state.authority,null);
});
test('names follow every page, carry no document and mark the archived ones',async()=>{
 const seen=[],api={async privatePost(p,b){seen.push(b);assert.equal(p,root+'names/list');return b.cursor?{...mode,items:[{supplier_id:uuid(9),name:'Antiga',kinds:['OTHER'],archived:true}],next_cursor:''}:{...mode,items:[{supplier_id:id,name:'Oficina',kinds:['WORKSHOP'],archived:false}],next_cursor:'n'};}};
 const names=await supplierNames(api,org,new AbortController().signal);
 assert.deepEqual(seen,[{limit:100},{limit:100,cursor:'n'}]);assert.equal(supplierLabel(names,id),'Oficina');assert.equal(supplierLabel(names,uuid(9)),'Antiga (arquivado)');
 assert.equal(supplierLabel(names,uuid(33)),'Fornecedor não consultado');
 await assert.rejects(supplierNames({async privatePost(){return {...mode,items:[],next_cursor:'n'};}},org,new AbortController().signal));
});
