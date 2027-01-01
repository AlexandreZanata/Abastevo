import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {ApiError}=await load('api');
const {Maintenance, planCommand, amounts}=await load('maintenance');
const org=uuid(1), asset=uuid(2), requester=uuid(3), id=uuid(4), op=uuid(5);
const plan='maint.plan.manage', manage='maint.workorder.manage', review='maint.workorder.review', fleet='fleet.asset.read';
const auth={accountId:uuid(11),organization:{id:org,name:'Empresa A',membershipId:requester},permissions:[plan,manage,review,fleet]};
const finance={...auth,organization:{...auth.organization,membershipId:uuid(6)},permissions:[review]};
const vehicle={id:asset,name:'Ativo',state:'ACTIVE',kind:'VEHICLE',revision:1,usage_basis:'DISTANCE',category:{id:uuid(10),label:'Leve'},
  plate:'',fleet_number:'F',serial_number:'',unit_id:uuid(7),expected_consumption:[],tanks:[],data_mode:'SYNTHETIC'};
const row={id,number:5,asset_id:asset,description:'Freios',state:'REQUESTED',revision:1,kind:'CORRECTIVE',requester_membership_id:requester,tolerance_percent:10,
  arithmetic_mismatch:false,parts_cents:0,service_cents:0,discount_cents:0,hold_open:false};
const mode={data_mode:'SYNTHETIC'}, order=v=>({...mode,work_orders:[v]});
const quoted={...row,state:'QUOTED',revision:2,selected_quote_cents:1001,selector_membership_id:requester};
const quotedAck={...mode,replayed:false,result:{work_order_id:id,revision:2,state:'QUOTED'}};
// Supplier names are a separate read that only helps to choose: it is kept
// apart from the orders and plans each case counts.
const shop={supplier_id:uuid(40),name:'Oficina Central',kinds:['WORKSHOP'],archived:false},old={...shop,supplier_id:uuid(41),name:'Antiga',archived:true};
function fixture(handler,who=auth,named=()=>({...mode,items:[shop,old],next_cursor:''})){
 const calls=[],lost=[],names=[];
 const c=new Maintenance({async privatePost(p,b,s){
  if(p.endsWith('/fleet/suppliers/names/list')){names.push(p);return named();}
  calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost,names};
}
const planInput={name:'Troca de óleo',baseline:'2026-02-28',date:'2026-03-10',distance:'10000',leadKm:'1000',baseKm:'10000',km:'19500,345',
  hours:'100',leadHours:'5',baseHours:'0',hoursNow:'2,5',months:'6',leadDays:'3',rebase:'ACTUAL',blocking:'yes'};
test('BUC-EMP-296 preventive plan triggers use calendar days, exact metres and seconds',()=>{
 const v=planCommand(planInput);
 assert.deepEqual(v,{name:'Troca de óleo',baseline_day:'2026-02-28',eval_day:'2026-03-10',distance_interval_m:10000000,distance_lead_m:1000000,
   baseline_odometer_m:10000000,current_odometer_m:19500345,hour_interval_s:360000,hour_lead_s:18000,baseline_hour_s:0,current_hour_s:9000,
   time_interval_months:6,time_lead_days:3,rebase_rule:'ACTUAL',blocking:true});
 for(const bad of [{baseline:'2026-02-29'},{distance:''},{leadKm:'10001'},{km:'12,00001'},{rebase:'BAD'},{months:'121'},{leadDays:''},{hoursNow:'-1'}])
   assert.throws(()=>planCommand({...planInput,...bad}),{kind:'invalid'});
});
test('only the current authorized fleet selection can create an order, with a server-confirmed revision',async()=>{
 const {c,calls}=fixture(p=>{
  if(p.endsWith('assets/list'))return {items:[vehicle],next_cursor:''};
  if(p.endsWith('/save'))return {...mode,replayed:false,result:{work_order_id:id,number:5,state:'REQUESTED',revision:1}};
  return order(row);
 });
 const fields={kind:'CORRECTIVE',description:' Freios ',tolerance:'10'};
 await c.create(asset,fields,op);assert.equal(calls.length,0);
 await c.vehicles();await c.create(uuid(888),fields,op);assert.equal(calls.length,1);
 await c.create(asset,fields,op);
 assert.deepEqual(calls[1].slice(0,2),['/v1/orgs/'+org+'/maintenance/work-orders/save',{schema_version:1,operation_id:op,action:'CREATE',
   asset_id:asset,kind:'CORRECTIVE',description:'Freios',tolerance_percent:10}]);
 assert.equal(c.state.orders[0].id,id);
 c.select(finance);await c.vehicles();await c.list('orders');await c.list('plans');await c.create(asset,fields,op);
 assert.equal(calls.length,3);assert.equal(c.state.vehicles.length,0);
});
test('a missing meter refuses the plan; recompute sends the reading window only for the exact selected occurrence',async()=>{
 const occ=uuid(31);
 const v={id,asset_id:asset,name:'Óleo',state:'ACTIVE',occurrence_id:occ,occurrence_revision:4,occurrence_state:'DUE',due_odometer_m:20000000,blocking:true,revision:1,rebase_rule:'ACTUAL'};
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('assets/list'))return {items:[vehicle],next_cursor:''};
  if(b.action==='SAVE')throw new ApiError('invalid','METER_REQUIRED');
  if(b.action==='RECOMPUTE')return {...mode,replayed:false,result:{occurrence_id:occ,state:'DUE'}};
  return {...mode,plans:[v]};
 });
 await c.vehicles();await c.addPlan(asset,planInput,op);assert.match(c.state.message,/medidor/);
 await c.list('plans');const selected=c.state.plans[0];
 const fields={date:'2026-03-10',km:'19500',windowDay:'2026-03-01',windowKm:'19000'};
 await c.occurrence({...selected},'RECOMPUTE',fields,op);assert.equal(calls.length,3);
 await c.occurrence(selected,'RECOMPUTE',fields,op);assert.equal(calls[3][1].window_start_odom,19000000);
 assert.equal(calls[3][1].current_odometer_m,19500000);assert.equal(calls[3][1].plan_id,id);
 assert.equal(calls[3][1].revision,4);assert.equal(calls[3][1].occurrence_id,occ);
 assert.ok(!('service_meter_id' in calls[3][1]));
});
// BR-MAINT-008, BR-MAINT-009: what the server could not measure and an order
// whose service was recalculated reach the screen; another word does not.
test('a plan without readings and a recalculated order are shown as the server says',async()=>{
 const v={id,asset_id:asset,name:'Óleo',state:'ACTIVE',occurrence_id:uuid(31),occurrence_revision:4,occurrence_state:'DUE',due_odometer_m:20000000,blocking:true,revision:1};
 const plans=async extra=>{const {c}=fixture(()=>({...mode,plans:[{...v,...extra}],compliance_items:[]}));await c.list('plans');return c.state.plans;};
 assert.deepEqual((await plans({})).map(p=>[p.unknown,p.silent]),[[[],false]]);
 assert.deepEqual((await plans({insufficient_triggers:['DISTANCE'],missing_reading:true})).map(p=>[p.unknown,p.silent]),[[['DISTANCE'],true]]);
 for(const bad of [{insufficient_triggers:['FUEL']},{insufficient_triggers:'DISTANCE'},{missing_reading:'yes'}])assert.equal((await plans(bad)).length,0);
 const {c}=fixture(()=>order({...row,occurrence_recalculated:true}));await c.list('orders');assert.equal(c.state.orders[0].recalculated,true);
});
test('BR-MAINT-021 every quote of an order is read, with exactly one under approval',async()=>{
 const given=[{revision:3,selected:true,total_cents:65000,supplier_id:shop.supplier_id,valid_until:'2026-04-01',recorded_at:'2026-03-01T12:00:00Z'},{revision:2,selected:false,total_cents:70000}];
 const read=async quotes=>{const {c}=fixture(()=>order({...quoted,revision:3,quotes}));await c.list('orders');return c.state.orders;};
 assert.deepEqual((await read(given))[0].quotes.map(q=>[q.revision,q.selected,q.total,q.until]),[[3,true,65000,'2026-04-01'],[2,false,70000,undefined]]);
 for(const bad of [[given[0],given[0]],[given[1]],[{...given[0],total_cents:-1}],'x'])assert.equal((await read(bad)).length,0);
 const {c}=fixture(()=>order(quoted));await c.list('orders');assert.deepEqual(c.state.orders[0].quotes,[]);
});
test('automatic forecasts bind the exact meter, readings and active service occurrence',async()=>{
 const v={id,asset_id:asset,name:'Óleo',state:'ACTIVE',occurrence_id:uuid(31),occurrence_revision:4,occurrence_state:'DUE',due_odometer_m:20000000,blocking:true,revision:1,rebase_rule:'ACTUAL'};
 const {c,calls}=fixture((p,b)=>b.action?{...mode,replayed:false,result:{occurrence_id:v.occurrence_id,state:'DUE'}}:{...mode,plans:[v]});
 await c.list('plans');
 const fields={date:'2026-03-10',km:'19500',windowDay:'2026-03-01',windowKm:'19000'};
 await c.occurrence(c.state.plans[0],'RECOMPUTE',fields,op,{meterId:uuid(40),revision:0});
 assert.equal(calls.length,1);
 await c.occurrence(c.state.plans[0],'RECOMPUTE',fields,op,{meterId:uuid(40),revision:8});
 assert.equal(calls[1][1].service_meter_id,uuid(40));
 assert.equal(calls[1][1].reading_revision,8);
 assert.equal(calls[1][1].occurrence_id,uuid(31));
 assert.equal(calls[1][1].revision,4);
});
test('BUC-EMP-297 separate reviewer, mandatory reason and revision, no forged fields or self approval',async()=>{
 const {c,calls}=fixture(()=>order(quoted));
 await c.list('review');await c.change(c.state.orders[0],'APPROVE',{approved:'10,01'},op);assert.equal(calls.length,1);
 const f=fixture((p,b)=>p.endsWith('/list')?order(quoted):{...mode,replayed:false,work_order:{...quoted,revision:3,quote_required:true,reason:b.reason}},finance);
 await f.c.list('review');const selected=f.c.state.orders[0];
 for(const action of ['APPROVE_DIRECT','RETURN','REJECT','COMPLETE','START','QUOTE'])
  await f.c.change(selected,action,{reason:' '},op);
 assert.equal(f.calls.length,1);
 await f.c.change(selected,'RETURN',{reason:'Rever orçamento',paid:'32',asset_id:uuid(910)},op);
 assert.deepEqual(f.calls[1].slice(0,2),['/v1/orgs/'+org+'/maintenance/work-orders/review/decide',{schema_version:1,operation_id:op,
    decision:'RETURN',work_order_id:id,revision:2,reason:'Rever orçamento'}]);
 assert.equal(f.calls[2][0],'/v1/orgs/'+org+'/maintenance/work-orders/review/list');
 for(const state of ['IN_EXECUTION','COMPLETED','CLOSED','APPROVED','CANCELLED']){
  const f=fixture(()=>order({...quoted,state}),finance);await f.c.list('review');await f.c.change(f.c.state.orders[0],'REJECT',{reason:'Recusa'},op);
  assert.equal(f.calls.length,1);
 }
});
test('only a different reviewer can approve the exact quote and a return requires reselection',async()=>{
 for(const v of [row,{...quoted,selector_membership_id:undefined},{...quoted,quote_required:true},{...quoted,selector_membership_id:finance.organization.membershipId}]){
  const f=fixture(()=>order(v),finance);await f.c.list('review');await f.c.change(f.c.state.orders[0],'APPROVE',{approved:'30'},op);
  assert.equal(f.calls.length,1);
 }
 const approved={...quoted,state:'APPROVED',approved_cents:1001,revision:3};
 let writes=0;
 const {c,calls}=fixture(p=>p.endsWith('list')?writes++?{...mode,work_orders:[]}:order(quoted):{...mode,replayed:false,work_order:approved},finance);
 await c.list('review');await c.change(c.state.orders[0],'APPROVE',{approved:'9999'},op);
 assert.equal(calls[1][1].approved_cents,1001);assert.equal(c.state.orders.length,0);assert.match(c.state.message,/aprovação/i);
});
test('BR-MAINT-022: a quote above the limit waits for another person, and who approved it does not approve again',async()=>{
 const waits=(given,open)=>({...quoted,approvals:{required:2,given:given.map(reason=>({recorded_at:'2026-03-10T12:00:00.123456Z',reason,warning_notes:{}})),open_to_you:open}});
 let given=[];
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('list'))return order(waits(given,!given.length));
  given=[b.reason??''];return {...mode,replayed:false,work_order:waits(given,false)};
 },finance);
 await c.list('review');
 assert.deepEqual(c.actions(c.state.orders[0]),['APPROVE','RETURN','REJECT']);
 await c.change(c.state.orders[0],'APPROVE',{reason:'x'.repeat(281)},op);assert.equal(calls.length,1);
 await c.change(c.state.orders[0],'APPROVE',{reason:'Conferido'},op);
 assert.match(c.state.message,/outra pessoa/);assert.equal(c.state.orders[0].state,'QUOTED');
 assert.deepEqual(c.actions(c.state.orders[0]),['RETURN','REJECT']);
 const before=calls.length;await c.change(c.state.orders[0],'APPROVE',{},op);assert.equal(calls.length,before);
 for(const wrong of [{...waits([],true),state:'APPROVED',approved_cents:1001},{...quoted,approvals:{required:1,given:[],open_to_you:true}},{...quoted,approvals:{required:2,given:['a','b'],open_to_you:true}}]){
  const f=fixture(()=>order(wrong),finance);await f.c.list('review');assert.equal(f.c.state.orders.length,0);
 }
});
test('execute lines in exact milli, discount and cents; an open hold prevents closing',async()=>{
 const lines=[{kind:'PART',quantity:'1,5',price:'10,01'},{kind:'SERVICE',quantity:'1',price:'2.00'}];
 const body=amounts({lines,discount:'0,02',paid:'17,00'});
 assert.deepEqual(body,{lines:[{kind:'PART',quantity_milli:1500,unit_price_milli:10010},{kind:'SERVICE',quantity_milli:1000,unit_price_milli:2000}],discount_cents:2,paid_cents:1700});
 for(const bad of [{paid:'1.001'},{discount:'-1'},{lines:[]},{lines:[{kind:'PART',quantity:'0',price:'10'}]}])
  assert.throws(()=>amounts({lines,paid:'17,01',...bad}),{kind:'invalid'});
 const held={...quoted,state:'COMPLETED',hold_open:true,revision:6,paid_cents:1700};
 const {c,calls}=fixture(p=>p.endsWith('/list')?order(held):{...mode,replayed:false,result:{work_order_id:id,hold_open:false,revision:7}});
 await c.list('orders');const selected=c.state.orders[0];await c.change(selected,'CLOSE',{},op);assert.equal(calls.length,1);
 await c.change(selected,'RELEASE_HOLD',{},op);
 assert.equal(calls[1][1].revision,6);assert.equal(calls[1][1].action,'RELEASE_HOLD');
 assert.equal(c.state.orders.length,0,'stale refresh is not a confirmation');
});
test('the vehicle is handed over and returned with the moment and the meter',async()=>{
 const at='2027-01-02T12:00:00.000Z';
 const start=fixture(p=>p.endsWith('/list')?order(quoted):{...mode,replayed:false,result:{work_order_id:id,hold_open:true,revision:3}});
 await start.c.list('orders');
 assert.ok(start.c.actions(start.c.state.orders[0]).includes('START_HOLD'));
 await start.c.change(start.c.state.orders[0],'START_HOLD',{at,km:'10'},op);
 assert.deepEqual(start.calls[1][1],{schema_version:1,operation_id:op,work_order_id:id,revision:2,action:'START_HOLD',occurred_at:at});
 const held={...quoted,state:'COMPLETED',hold_open:true,revision:6,paid_cents:1700};
 const back=async fields=>{
  const f=fixture(p=>p.endsWith('/list')?order(held):{...mode,replayed:false,result:{work_order_id:id,hold_open:false,revision:7}});
  await f.c.list('orders');
  assert.ok(!f.c.actions(f.c.state.orders[0]).includes('START_HOLD'));
  await f.c.change(f.c.state.orders[0],'RELEASE_HOLD',fields,op);
  return f;
 };
 const read=(await back({at,km:'120034,5',hours:'2,5'})).calls[1][1];
 assert.deepEqual([read.occurred_at,read.reading_odometer_m,read.reading_hour_s,read.missing_reading_reason],[at,120034500,9000,undefined]);
 const unread=(await back({unread:' Painel apagado '})).calls[1][1];
 assert.deepEqual([unread.occurred_at,unread.reading_odometer_m,unread.missing_reading_reason],[undefined,undefined,'Painel apagado']);
 for(const bad of [{at:'ontem'},{km:'dez'},{km:'10',unread:'Painel apagado'}]){
  const f=await back(bad);assert.equal(f.calls.length,1);assert.match(f.c.state.message,/leitura/);
 }
 const refused=fixture(p=>{if(p.endsWith('/list'))return order(held);throw new ApiError('invalid','READING_REQUIRED');});
 await refused.c.list('orders');await refused.c.change(refused.c.state.orders[0],'RELEASE_HOLD',{},op);
 assert.match(refused.c.state.message,/leitura do medidor/);
});
test('lost acknowledgement keeps the exact quote payload; a late response cannot cross organizations',async()=>{
 let writes=0;
 const {c,calls}=fixture(p=>{if(p.endsWith('list'))return order(writes?quoted:row);if(!writes++)throw new ApiError('unavailable');return quotedAck});
 await c.list('orders');await c.change(c.state.orders[0],'QUOTE',{quote:'10,01',until:'2026-11-30'},op);
 assert.ok(c.retryable);await c.retry();assert.deepEqual(calls[1][1],calls[2][1]);assert.equal(calls[1][1].selected_quote_cents,1001);
 assert.equal(c.state.orders[0].revision,2);
 const wait=deferred(),f=fixture(()=>wait.promise);
 const pending=f.c.list('orders');f.c.select(finance);wait.resolve(order(quoted));await pending;
 assert.equal(f.c.state.orders.length,0);assert.ok(f.calls[0][2].aborted);
});
test('an order names a supplier in use, keeps an archived one and works without the names',async()=>{
 const answer=(p,b)=>p.endsWith('assets/list')?{items:[vehicle],next_cursor:''}:b.action==='QUOTE'?quotedAck:p.endsWith('/save')?{...mode,replayed:false,result:{work_order_id:id,number:5,state:'REQUESTED',revision:1}}:order({...row,supplier_id:old.supplier_id});
 const fields={kind:'CORRECTIVE',description:'Freios',tolerance:'10'};
 const {c,calls,names}=fixture(answer);
 await c.vehicles();assert.equal(names.length,1);
 for(const supplier of [old.supplier_id,uuid(77),'oficina'])await c.create(asset,{...fields,supplier},op);
 assert.equal(calls.length,1);
 await c.create(asset,{...fields,supplier:shop.supplier_id},op);assert.equal(calls[1][1].supplier_id,shop.supplier_id);
 assert.equal(c.state.orders[0].supplier,old.supplier_id);
 for(const [supplier,sent] of [[old.supplier_id,[]],['',[undefined]],[shop.supplier_id,[shop.supplier_id]]]){
  const one=fixture(answer);await one.c.list('orders');await one.c.change(one.c.state.orders[0],'QUOTE',{quote:'10',supplier},op);
  assert.deepEqual(one.calls.filter(v=>v[1].action==='QUOTE').map(v=>v[1].supplier_id),sent);
 }
 const down=fixture(answer,auth,()=>{throw new ApiError('unavailable');});
 await down.c.vehicles();await down.c.create(asset,fields,op);assert.equal(down.c.state.orders.length,1);assert.equal(down.c.state.suppliers.length,0);
 const reviewer=fixture(()=>order(quoted),finance);await reviewer.c.list('review');assert.equal(reviewer.names.length,0);
 const ended=fixture(answer,auth,()=>{throw new ApiError('unauthenticated');});await ended.c.vehicles();assert.equal(ended.lost.length,1);
});

test('fleet maintenance refreshes the exact vehicle and rejects a stale company, inactive or substituted vehicle', async () => {
  for (const received of [vehicle, {...vehicle,state:'INACTIVE'}, {...vehicle,id:uuid(81)}]) {
    const {c,calls} = fixture(path => path.endsWith('/read') ? received : {...mode,plans:[]});
    await c.fromFleet({...auth}, asset, 'oil');
    assert.equal(calls.length,0);
    await c.fromFleet(auth,asset,'oil');
    assert.equal(calls[0][0],'/v1/orgs/'+org+'/fleet/assets/'+asset+'/read');
    assert.equal(c.state.focus?.asset === asset,received === vehicle);
    assert.ok(calls.every(([,body])=>!body.operation_id));
  }
  const {c,calls} = fixture(()=>vehicle,finance); await c.fromFleet(finance,asset,'oil');
  assert.equal(calls.length,0);
});

test('workshop calendar separates projected dates, keeps dates local and excludes inactive or closed occurrences',async()=>{
 const {serviceCalendar}=await load('maintenance');
 const v={active:true,name:'Troca',state:'UPCOMING',blocking:false};
 const plans=[{...v,id:'A',due:'2027-01-02',projected:'2026-12-31'}, {...v,id:'B',due:'2027-01-02',blocking:true,state:'OVERDUE'},
  {...v,id:'C',active:false},{...v,id:'D',state:'DONE'},{...v,id:'E',state:'SKIPPED'},{...v,id:'F',metres:3000},{...v,id:'G',projected:'2026-12-30'}];
 const slots=month=>serviceCalendar(plans,month).map(s=>[s.day,s.kind,s.plan.id]);
 assert.deepEqual(slots(''),[['2026-12-30','estimate','G'],['2026-12-31','estimate','A'],['2027-01-02','due','B'],['2027-01-02','due','A'],['','undated','F']]);
 assert.deepEqual(slots('2027-01'),[['2027-01-02','due','B'],['2027-01-02','due','A']]);
 assert.deepEqual(slots('undated'),[['','undated','F']]);
});

test('workshop pages bind the same filter, reach row 201 and stop at the last page',async()=>{
 const rows=Array.from({length:201},(_,i)=>({...row,id:uuid(300+i),number:201-i,created_at:'2026-11-03T12:00:00Z'}));
 const filters={state:'REQUESTED',asset_id:asset,period_start:'2026-11-01',period_end:'2026-11-30',supplier_id:shop.supplier_id};
 const {c,calls}=fixture((_,b)=>({...mode,work_orders:b.cursor?[rows[200]]:rows.slice(0,200),next_cursor:b.cursor?'':'older'}));
 await c.list('orders',filters);
 assert.deepEqual(calls[0][1],filters);
 await c.moreOrders();
 assert.deepEqual(calls[1][1],{...filters,cursor:'older'});
 assert.equal(c.state.orders.length,201);
 assert.equal(c.state.orders.at(-1).number,1);
 await c.moreOrders();
 assert.equal(calls.length,2);
});

test('a quote on page two can leave its filter and is confirmed independently by exact order',async()=>{
 const first=Array.from({length:200},(_,i)=>({...row,id:uuid(300+i),number:210-i}));
 const filter={state:'REQUESTED',asset_id:asset};
 for(const lookup of [order(quoted),order(row),order({...quoted,id:uuid(600)}),{...mode,work_orders:[quoted,first[0]]}]){
  let written=false;
  const {c,calls}=fixture((p,b)=>{
   if(p.endsWith('/save')){written=true;return quotedAck;}
   if(b.work_order_id)return lookup;
   if(b.cursor)return order(row);
   return {...mode,work_orders:first,next_cursor:written?'':'older'};
  });
  await c.list('orders',filter);
  await c.moreOrders();
  await c.change(c.state.orders[200],'QUOTE',{quote:'10,01'},op);
  assert.deepEqual(calls.slice(3).map(v=>v[1]),[filter,{work_order_id:id}]);
  assert.equal(c.retryable,false,'a confirmed receipt cannot be submitted again');
  if(lookup.work_orders.length===1 && lookup.work_orders[0]===quoted){
   assert.match(c.state.message,/Ordem atualizada/);
   assert.deepEqual(c.state.history,filter);
   assert.equal(c.state.orders.length,200);
   assert.equal(c.state.orders.some(v=>v.id===id),false,'an updated quote is no longer requested');
  }else assert.doesNotMatch(c.state.message,/Ordem atualizada/);
 }
});

test('odometer estimate uses the confirmed segment window and recomputes on correction',async()=>{
 const {serviceEstimate}=await load('maintenance');
 const raw={start_day:'2026-10-01',end_day:'2026-10-11',from_m:'1000000',to_m:'1500000'};
 assert.equal(serviceEstimate(raw,2000000).due,'2026-10-21');
 assert.equal(serviceEstimate({...raw,from_m:'1250000'},2000000).due,'2026-10-31');
 assert.equal(serviceEstimate({...raw,end_day:'2026-10-08'},2000000).elapsed,7);
 assert.equal(serviceEstimate({...raw,end_day:'2026-10-31'},2000000).elapsed,30);
 for(const v of [undefined,{...raw,from_m:'1500000'},{...raw,end_day:raw.start_day},{...raw,from_m:'2000000'},
                 {...raw,end_day:'2026-10-07'},{...raw,end_day:'2026-11-01'}])
   assert.equal(serviceEstimate(v,2000000),null);
});

test('only managers can follow and move a tyre, and a transfer refreshes its complete usage',async()=>{
 const history={enabled:true,serial_number:'ABC',component_id:uuid(90),state:'INSTALLED',position:'L1',asset_id:uuid(50),distance_m:150000,cost_cents:1500,revision:1,
 events:[{position:'L1',asset_id:uuid(50),work_order_id:uuid(51),kind:'INSTALL',cost_cents:1500,at:'2026-01-01T00:00:00Z'}]};
 const {c,calls}=fixture((p,b)=>b.tyre_serial?{...mode,tyre:history}:b.tyre?{...mode,replayed:false,result:{work_order_id:id,component_id:history.component_id,revision:2}}:order(row));
 await c.list('orders');
 await c.tyre('ABC');
 assert.equal(c.state.tyre.distance_m,150000);
 await c.moveTyre(id,'TRANSFER','L2','19,99',op);
 assert.deepEqual(calls[2][1].tyre,{kind:'TRANSFER',cost_cents:1999});
 assert.equal(calls[2][1].revision,1);
 assert.equal(calls[3][1].tyre_serial,'ABC');
 c.select(finance);
 assert.equal(c.state.tyre,undefined);
 await c.tyre('ABC');assert.equal(calls.length,4);
});

test('BR-MAINT-012 does not offer a date more than 3650 days after the last reading',async()=>{
 const {serviceEstimate}=await load('maintenance');
 const raw={start_day:'2026-10-01',end_day:'2026-10-11',from_m:'9000',to_m:'10000'};
 assert.equal(serviceEstimate(raw,375000).due,'2036-10-08');
 assert.equal(serviceEstimate(raw,375001),null);
});

test('a replacement meter estimates from service distance left, never the previous dial',async()=>{
 const at='2026-10-09T10:00:00Z',meter={id:uuid(70),asset_id:asset,label:'Painel',kind:'ODOMETER'};
 const latest={id:uuid(71),value:'600000',state:'VALID',occurred_at:at,received_at:at,entry_zone:'UTC',
  device_offset_seconds:0,origin:'METER_INSTALLATION',author_membership_id:uuid(9),operation_id:uuid(10),
  method:'TYPED',capture:{kind:'WEB_SESSION',id:uuid(11)}};
 const window={start_day:'2026-10-01',end_day:'2026-10-09',from_m:'0',to_m:'600000',revision:1};
 const plan={id,asset_id:asset,name:'Óleo',state:'ACTIVE',occurrence_id:uuid(31),occurrence_revision:4,occurrence_state:'OVERDUE',
  due_odometer_m:194000000,blocking:true,revision:1,rebase_rule:'SCHEDULED'};
 async function estimate(fields){
  const {c}=fixture(p=>{
   if(p.endsWith('/meters/list'))return {...mode,items:[meter],next_cursor:''};
   if(p.endsWith('/latest'))return {...mode,...meter,unit:'m',installed_at:at,segments:1,opening_reading_id:latest.id,segment_id:uuid(72),latest,service_window:window};
   return {...mode,plans:[{...plan,...fields}]};
  });
  await c.list('plans');
  assert.equal(c.state.plans.length,1);
  return c.estimate(c.state.plans[0]);
 }
 assert.equal((await estimate({remaining_m:-100000})).overdue,true);
 assert.equal((await estimate({remaining_m:75000})).due,'2026-10-10');
 assert.equal(await estimate({insufficient_triggers:['DISTANCE']}),null);
 assert.equal((await estimate({due_odometer_m:675000})).due,'2026-10-10');
});

test('BR-MAINT-045 only the manager can see and confirm a stock line at the exact moving average',async()=>{
 const part={enabled:true,part_code:'F-1',part_name:'Filtro',part_unit:'UNIT',quantity_milli:3000,value_centavos:302,revision:2};
 const {c,calls}=fixture((p,b)=>b.part_code?{...mode,part,work_orders:[]}:order({...row,state:'IN_EXECUTION'}));
 await c.list('orders');
 await c.part('F-1');
 assert.deepEqual(calls.at(-1)[1],{part_code:'F-1'});
 const slice={kind:'STOCK',code:'F-1',quantity:'1',unit:'UNIT',available:'3000',value:'302'};
 const payload=amounts({lines:[slice],paid:'1,01'});
 assert.deepEqual(payload.lines,[{kind:'PART',part_code:'F-1',part_unit:'UNIT',quantity_milli:1000,line_total_cents:101}]);
 assert.equal(amounts({lines:[{...slice,quantity:'3'}],paid:'3,02'}).lines[0].line_total_cents,302);
 for (const lines of [[slice,slice],[{...slice,quantity:'3,001'}],[{...slice,unit:'UNKNOWN'}],[{...slice,code:''}]])
  assert.throws(()=>amounts({lines,paid:'1,01'}),{kind:'invalid'});
 c.select(finance);assert.equal(c.state.part,undefined);
 await c.part('F-1');assert.equal(calls.length,2);
});

test('BR-MAINT-045 no receipt retry after acknowledgement, and an empty amount is not a gift',async()=>{
 const part={enabled:true,part_code:'F-1',part_name:'',part_unit:'',quantity_milli:0,value_centavos:0,revision:0};
 let writes=0;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/save')){writes++;return {...mode,replayed:false,result:{part_code:'F-1',quantity_milli:1200,value_centavos:0}};}
  if(writes)throw new ApiError('unavailable');
  return b.part_code?{...mode,part,work_orders:[]}:order(row);
 });
 await c.list('orders');await c.part('F-1');
 const fields={name:'Filtro',unit:'UNIT',quantity:'1,2',amount:''};
 await c.receivePart(fields,op);assert.equal(writes,0);
 await c.receivePart({...fields,amount:'0'},op);assert.equal(writes,1);
 assert.deepEqual(calls.at(-2)[1],{action:'PART_MOVEMENT',operation_id:op,schema_version:1,part_code:'F-1',part_name:'Filtro',
   part_unit:'UNIT',part_delta_milli:1200,part_amount_centavos:0});
 await c.retry();assert.equal(writes,1);assert.equal(c.retryable,false);
});

test('BR-MAINT-043/044 tracked components preserve order identity and distinguish hours from kilometres', async()=>{
 const event={position:'BASE',asset_id:asset,work_order_id:id,kind:'INSTALL',cost_cents:1999,at:'2026-01-01T00:00:00Z'};
 const component={enabled:true,serial_number:'BAT 1',component_kind:'BATTERY',component_id:uuid(72),position:'BASE',asset_id:asset,
  state:'INSTALLED',usage_status:'COMPUTED',usage_s:3600,cost_cents:1999,revision:1,events:[event]};
 const {c,calls}=fixture((p,b)=>b.component_serial?{...mode,component}:b.component_event?
  {...mode,replayed:false,result:{work_order_id:id,component_id:component.component_id,revision:2}}:
  order({...row,component_lines:[{...event,component_kind:'BATTERY',component_id:component.component_id,serial_number:'BAT 1'}]}));
 await c.list('orders');
 assert.equal(c.state.orders[0].components[0].serial,'BAT 1');
 await c.component(' bat   1 ');
 assert.equal(c.state.component.usage_s,3600);
 assert.equal(c.state.component.distance_m,undefined);
 await c.moveComponent(id,'BATTERY','REMOVE','','0,00',op);
 assert.deepEqual(calls[2][1].component_event,{kind:'REMOVE',cost_cents:0});
 assert.equal(calls[2][1].revision,1);
 assert.equal(calls[2][1].component_kind,'BATTERY');
 assert.equal(calls[3][1].component_serial,'BAT 1');
 c.select(finance);
 await c.component('BAT 1');
 assert.equal(c.state.component,undefined);
 assert.equal(calls.length,4);
});
test('BR-MAINT-046 the company can disable tracking and a pilot cannot enable it', async()=>{
 const {c,calls}=fixture((p,b)=>b.action?{...mode,result:{components_enabled:false},replayed:false}:b.component_serial?
  {...mode,component:{enabled:false,serial_number:'B',state:'',position:'',asset_id:'',revision:0,cost_cents:0,events:[]}}:order(row));
 await c.list('orders');
 await c.component('B',{action:'DISABLE_COMPONENTS',operation_id:op});
 assert.equal(c.state.component.enabled,false);
 assert.equal(calls[1][1].action,'DISABLE_COMPONENTS');
 c.select({...auth,organization:{...auth.organization,dataMode:'PILOT'}});
 await c.list('orders');
 const n=calls.length;
 await c.component('B',{action:'ENABLE_COMPONENTS',operation_id:op});
 assert.equal(calls.length,n);
});

test('BR-MAINT-039 the manager configures a document once and chooses the asset for a renewal', async()=>{
 let kinds=[];
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('assets/list'))return {items:[vehicle],next_cursor:''};
  if(b.action==='CONFIGURE_DOCUMENT_KIND'){
   kinds=[{item_kind:'INSPECTION',lead_days:8,blocking:true,enabled:true,revision:1}];
   return {...mode,replayed:false,result:kinds[0]};
  }
  if(b.action==='COMPLIANCE_UPSERT')return {...mode,replayed:false,result:{compliance_item_id:uuid(65),state:'DUE'}};
  if(b.document_kinds)return {...mode,document_kinds:kinds,compliance:[]};
  return {...mode,plans:[]};
 });
 await c.list('plans');
 await c.vehicles();
 await c.documents();
 await c.configureKind('INSPECTION','8',true,0,op);
 assert.equal(c.state.documents.kinds[0].days,8);
 assert.equal(calls.at(-2)[1].blocking,true);
 await c.renew('INSPECTION',asset,'2027-10-03',uuid(66));
 assert.equal(calls.at(-2)[1].subject_id,asset);
 const n=calls.length;
 await c.renew('INSPECTION',uuid(70),'2027-10-03',uuid(67));
 assert.equal(calls.length,n);
 c.select(finance);
 await c.documents();
 assert.equal(c.state.documents,undefined);
});

test('BR-MAINT-041 only incident managers can open a claim for a covered incident',async()=>{
 const report=uuid(31);
 const handler=(p,b)=>{
  if(b.action==='INSURANCE_CLAIM')return {...mode,replayed:false,result:{policy_id:id,claim_state:'OPEN'}};
  if(b.insurance)return {...mode,insurance_enabled:true,policies:[{policy_id:id,policy_number:'Synthetic',insurer_name:'Synthetic',asset_ids:[asset],
   valid_from:'2027-01-01',expiry_day:'2027-11-30',state:'UPCOMING',...(b.include_claims?{incidents:[{incident_report_id:report,day:'2027-01-10',asset_id:asset,claim_state:'NONE'}]}:{})}]};
  return {...mode,plans:[]};
 };
 const {c,calls}=fixture(handler);
 await c.list('plans');await c.insurance();
 assert.equal(c.state.policies.length,1);
 assert.equal(c.state.policies[0].incidents.length,0);
 const n=calls.length;
 await c.claim(id,report,'OPEN','ABC','2027-01-10',op);
 assert.equal(calls.length,n);
 c.select({...auth,permissions:[...auth.permissions,'check.incident.manage']});
 await c.list('plans');await c.insurance();
 assert.equal(calls.at(-1)[1].include_claims,true);
 const before=calls.length;
 await c.claim(id,report,'OPEN','ABC','2027-01-09',op);
 await c.claim(id,uuid(33),'OPEN','ABC','2027-01-10',op);
 assert.equal(calls.length,before);
 await c.claim(id,report,'OPEN','ABC','2027-01-10',op);
 assert.deepEqual(calls.at(-2)[1].insurance_claim,{claim_number:'ABC',opened_on:'2027-01-10'});
});
