import test from 'node:test';
import assert from 'node:assert/strict';
import {compile, uuid, deferred} from './support.mjs';
const {load, cleanup} = compile();
process.on('exit', cleanup);
const {FleetApi, FleetCommands, thousandths, nextStep, meterOf} = await load('fleet');
const {ApiError} = await load('api');
const org = uuid(1), id = uuid(2), driver = uuid(3), op = uuid(4);
const asset = {id, kind:'VEHICLE', state:'DRAFT', revision:1, name:'Synthetic 1', fleet_number:'V1', plate:'', serial_number:'',
 usage_basis:'DISTANCE', unit_id:uuid(5), category:{id:uuid(6),label:'Truck'}, tanks:[{role:'MAIN',capacity_milli:'120000',unit:'L',products:['DIESEL_S10']}],expected_consumption:[],data_mode:'SYNTHETIC'};
const page = value => ({items:[value], next_cursor:''});
const api = callback => new FleetApi({privatePost:callback});
test('B-BR-EMP-131 and UC-FLEET-01 preserve exact metres and millilitres, never round or guess a separator', () => {
 for (const [input,output] of [['0','0'],['50,050','50050'],['0.001','1'],['1000000000','1000000000000']]) assert.equal(thousandths(input),output);
 for (const bad of ['','-1','1e3','NaN','1.000,50','5,0001','1000000000.001']) assert.throws(()=>thousandths(bad));
});
test('SCR-FLEET-01 list uses scoped cursors, refuses malformed results and mismatched detail', async()=>{
 let args;
 const source=api((...call)=>{args=call;return page(asset)});
 assert.equal((await source.assets(org,'DRAFT','next')).items[0].id,id);
 assert.equal(args[0],'/v1/orgs/'+org+'/fleet/assets/list');
 assert.deepEqual(args[1],{limit:20,state:'DRAFT',cursor:'next'});
 // B-BR-EMP-702: the server searches the whole fleet, not the loaded page.
 await source.assets(org,'','',undefined,undefined,'abc-1d');
 assert.deepEqual(args[1],{limit:20,search:'abc-1d'});
 await assert.rejects(api(()=>asset).detail(org,uuid(99)));
 for (const bad of [{id:org,state:'unknown'},{revision:0},{kind:'unknown'},{tanks:[{capacity_milli:12}]},{unit_id:'bad'}])
  await assert.rejects(api(()=>page({...asset,...bad})).assets(org,'',''));
 await assert.rejects(api(()=>({items:[asset,asset],next_cursor:''})).assets(org,'',''));
 await assert.rejects(source.assets('../','',''));
});
test('BUC-EMP-124 assignment confirmation must match asset and number of chosen employees', async()=>{
 const req={type:'assign',asset:id,kind:'PRIMARY',people:[driver],replace:false,reason:''};
 const ack = {asset_id:id, assignment_ids:[uuid(9)], data_mode:'SYNTHETIC',replayed:false};
 let call;
 const source=api((...args)=>{call=args;return ack});
 await source.send(org,req,op);
 assert.equal(call[0],'/v1/orgs/'+org+'/fleet/assets/'+id+'/assignments/create');
 assert.deepEqual(call[1],{operation_id:op,schema_version:1,kind:'PRIMARY',employee_ids:[driver]});
 for (const bad of [{asset_id:org},{assignment_ids:[]},{assignment_ids:[id,driver]}])
  await assert.rejects(api(()=>({...ack,...bad})).send(org,req,op));
 await assert.rejects(source.send(org,{...req,people:[driver,driver]},op));
});
test('unknown meter outcome reuses exact intent and opening evidence, conflict clears retry, switching drops stale reply', async()=>{
 const calls=[], wait=deferred();
 const commands=new FleetCommands(api((path,body)=>{
  calls.push(structuredClone(body));
  if (calls.length===1) throw new ApiError('unavailable');
  if (calls.length===2) throw new ApiError('conflict','CONFLICT');
  return wait.promise;
 }));
 commands.select(org);
 const request={type:'meter',asset:id,revision:7,kind:'HOUR_METER',value:'50550',reading:uuid(10),instant:'2026-11-10T12:00:00.000Z',zone:'America/Cuiaba',offset:-14400};
 await assert.rejects(commands.submit(request));
 request.value='99';
 assert.equal(commands.pending,true);
 await assert.rejects(commands.submit(request));
 await assert.rejects(commands.retry(),e=>e.kind==='conflict');
 assert.equal(commands.pending,false);
 assert.equal(calls.length,2);
 assert.deepEqual(calls[0],calls[1]);
 assert.equal(calls[0].opening_value,'50550');
 assert.deepEqual([calls[0].kind,calls[0].label],['HOUR_METER','Horímetro']);
 assert.equal(calls[0].revision,7);
 const old=commands.submit(request);
 commands.select(uuid(7));
 wait.resolve({asset_id:id,revision:8,meter_id:uuid(8),segment_id:uuid(9),opening_reading_id:uuid(10),replayed:true,data_mode:'SYNTHETIC'});
 await assert.rejects(old,e=>e.kind==='cancelled');
 assert.equal(commands.pending,false);
});
test('first mission guidance follows confirmed data only and never claims approval',()=>{
 assert.equal(nextStep(asset,[],[]),'meter');
 assert.equal(nextStep(asset,[{kind:'ODOMETER'}],[]),'activate');
 assert.equal(nextStep({...asset,state:'ACTIVE'},[],[{state:'ENDED'}]),'assign');
 assert.equal(nextStep({...asset,state:'ACTIVE'},[],[{state:'ACTIVE'}]),'mission');
 assert.equal(nextStep({...asset,state:'ARCHIVED'},[],[]),null);
 const machine={...asset,kind:'MACHINE',usage_basis:'HOURS'};
 assert.equal(meterOf(machine),'HOUR_METER');
 assert.equal(nextStep(machine,[{kind:'ODOMETER'}],[]),'meter');
 assert.equal(nextStep(machine,[{kind:'HOUR_METER',removed_at:'2026-12-01T00:00:00Z'}],[]),'meter');
 assert.equal(nextStep(machine,[{kind:'HOUR_METER'}],[]),'activate');
 assert.equal(nextStep({...machine,tanks:[]},[{kind:'HOUR_METER'}],[]),'edit');
 const implement={...asset,kind:'IMPLEMENT',tanks:[]};
 assert.equal(nextStep(implement,[],[]),'activate');
 assert.equal(nextStep({...implement,unit_id:''},[],[]),'edit');
 assert.equal(nextStep({...implement,state:'ACTIVE'},[],[]),null);
});

test('one authorized shift query checks ten vehicles and distinguishes gaps from missing visibility',async()=>{
 const ids=Array.from({length:10},(_,i)=>uuid(i+10)),start=Date.parse('2026-10-01T00:00:00Z'),end=start+8*3600000;
 const from=new Date(start).toISOString(),until=new Date(end).toISOString();
 let calls=0;
 const rows=ids.map((asset_id,i)=>({asset_id,window:i===0?null:{covered_by:i===1?0:1,gaps:i===1?[{start:from,end:until}]:[]}}));
 const service=api((path,body)=>{
  calls++;assert.equal(path,'/v1/orgs/'+org+'/fleet/assets/coverage');
  assert.deepEqual(body,{asset_ids:ids,starts_at:from,ends_at:until});return {partial:true,items:rows};
 });
 const result=await service.coverage(org,ids,start,end);
 assert.equal(result.length,10);assert.equal(result[0],null);
 assert.equal(result[1].gaps[0].end,until);assert.equal(result[9].coveredBy,1);
 for(const selection of [[],[...ids,uuid(30)],[ids[0],ids[0]]]) await assert.rejects(service.coverage(org,selection,start,end));
 assert.equal(calls,1);
 for(const reply of [{partial:false,items:rows},{partial:true,items:rows.slice(1)},
  {partial:true,items:[{asset_id:ids[0],window:{covered_by:1,gaps:[{start:from,end:'2026-10-01T00:00:00Z'}]}},...rows.slice(1)]},
  {partial:true,items:rows.toReversed()},{partial:true,items:[{asset_id:ids[0],window:{covered_by:0,gaps:[]}},...rows.slice(1)]}]){
  await assert.rejects(api(()=>reply).coverage(org,ids,start,end));
 }
});
