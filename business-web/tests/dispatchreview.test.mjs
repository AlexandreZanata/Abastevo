import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { People, renewalList } = await load('people');
const { endingRoles, roleImpact } = await load('roles');

const identity = { accountId: uuid(20), organization: { id: uuid(21), name: 'A', membershipId: uuid(22), dataMode: 'SYNTHETIC' }, permissions: ['idn.employee.read'] };
const person = n => ({id:uuid(n), display_name:'Pessoa ' + n, registration_number:'', work_email:'', work_phone:'', job_title:'', home_unit_id:'',
  state:'ACTIVE', access_state:'NONE', identity_revision:1, profile_revision:1, merged_into:''});
function driver(id) {
  return {employee_id:id, data_mode:'SYNTHETIC', revision:1, recorded:true, control_enabled:true, licence_categories:['B'],
    licence_expiry_day:'2026-12-31', evaluated_day:'2026-12-31', eligibility:'ELIGIBLE'};
}
async function review(who = identity, reply = driver) {
  const asked = [];
  const panel = new People({async privatePost(path, body, signal) {
    if (path.endsWith('/employees/list')) return {items:Array.from({length:11},(_,i)=>person(i+1)), next_cursor:'next'};
    assert.equal(path.endsWith('/driver-profile/read'),true); assert.deepEqual(body,{});
    asked.push(path.split('/').at(-3));
    return reply(asked.at(-1),signal);
  }},()=>{},()=>{});
  panel.select(who); await panel.list();
  return {panel, asked};
}
test('11. A manager explicitly chooses up to ten active people. No categories or background profile reads', async () => {
  const {panel,asked}=await review();
  assert.equal(panel.state.items.length,11); assert.deepEqual(asked,[]);
  for (const ids of [[],[uuid(1),uuid(1)],[uuid(93)],panel.state.items.map(a=>a.id)]) await panel.reviewLicences(ids);
  assert.deepEqual(asked,[]);
  await panel.reviewLicences([uuid(2),uuid(1)]);
  assert.deepEqual(asked,[uuid(2),uuid(1)]);
  assert.equal(panel.state.renewals.length,2);
  assert.equal(JSON.stringify(panel.state.renewals).includes('categories'),false);
  await panel.list();
  assert.equal(panel.state.renewals.length,0);
});
test('11. Renewal horizon starts at each driver’s evaluated day. Missing categories never confer eligibility', () => {
  const entry = (id,expiry,status,day='2026-12-31') => ({id,expiry,status,day});
  const cases=[entry('a','2027-01-30','ELIGIBLE'),entry('b','2027-01-31','ELIGIBLE'),entry('c','2026-12-31','ELIGIBLE'),
    entry('d','2026-12-31','EXPIRED','2027-01-01'),entry('e','2027-02-10','NOT_INFORMED'),entry('f','','NOT_INFORMED')];
  const rows=renewalList(cases,30);
  assert.deepEqual(rows.map(r=>r.id),['d','c','a','e','f']);
  assert.deepEqual(rows.map(r=>r.days),[-1,0,30,null,null]);
  assert.deepEqual(renewalList(cases,0).map(r=>r.id),['d','c','e','f']);
});
test('11. Pilot or unit-only viewers cannot scan. A disabled control or revocation drops every row', async () => {
  for (const who of [{...identity, organization:{...identity.organization,dataMode:'PILOT'}},{...identity,permissions:[],scoped:['idn.employee.read']}]) {
    const {panel,asked}=await review(who);
    await panel.reviewLicences([uuid(1)]);assert.deepEqual(asked,[]);
  }
  for (const stop of [()=>{throw new ApiError('denied');},id=>({...driver(id),control_enabled:false,licence_categories:[],licence_expiry_day:'',eligibility:'NOT_INFORMED'})]) {
    const {panel,asked}=await review(identity,id=>id===uuid(2)?stop(id):driver(id));
    await panel.reviewLicences([uuid(1),uuid(2),uuid(3)]);
    assert.deepEqual(asked,[uuid(1),uuid(2)]);assert.deepEqual(panel.state.renewals,[]);
  }
  const held=deferred();
  const {panel,asked}=await review(identity,()=>held.promise);
  const task=panel.reviewLicences([uuid(2),uuid(3)]);
  panel.clear();held.resolve(driver(uuid(2)));await task;
  assert.deepEqual(asked,[uuid(2)]);assert.deepEqual(panel.state.renewals,[]);
});
const at='2027-01-01T00:00:00Z', now=Date.parse(at);
const grant=(id,over={})=>({id,role:'A',scope:'UNIT',target:'north',memberId:'1',from:'2026-10-10T00:00:00Z',until:'2027-01-31T00:00:00Z',ended:'',...over});
test('12. Renewal queue orders live grants by expiry and omits inactive, open or future grants',()=>{
  const items=[grant(1),grant(2,{until:at}),grant(3,{ended:at}),grant(4,{from:'2027-01-05T00:00:00Z'}),
    grant(5,{until:''}),grant(6,{until:'2027-01-02T10:00:00Z'}),grant(7,{until:'2027-01-31T00:00:01Z'})];
  assert.deepEqual(endingRoles(items,30,now).map(x=>x.id),[6,1]);
});
test('13. Impact simulation compares activities at exact member, scope, target and channel. No permission is inferred',()=>{
  const guide={A:{assigned:['view','edit'],own:['own']},B:{assigned:['view','own'],own:['edit']},C:{assigned:['edit'],own:['own']}};
  const a=grant(1);
  const rows=[a,grant(2,{role:'B'}), ...[{target:'south'},{scope:'TEAM'},{memberId:'2'},{ended:at},{until:at}].map((x,i)=>grant(i+3,{role:'C',...x}))];
  assert.deepEqual(roleImpact(a,rows,guide,now),{assigned:['edit'],own:['own'],overlap:1});
  assert.equal(roleImpact(a,rows,{},now),null);
  assert.equal(roleImpact(a,rows,guide,Date.parse(a.until)),null);
});

const { tankPlan, driverWindow } = await load('fleet');
const { missionCollisions, repeatDraft, sharedDepartures } = await load('missions');
const start=Date.parse('2027-03-01T08:00:00Z');
const time=hours=>new Date(start+hours*3_600_000).toISOString();

test('14. Exact multi-fuel capacity by product and unit, one contribution per tank and only active assets',()=>{
  const tank=(capacity_milli,unit,products)=>({capacity_milli,unit,products});
  const rows=[{id:1,state:'ACTIVE', tanks:[tank('25001','L',['ETHANOL','GASOLINE_REGULAR']),tank('8000','M3',['CNG'])]},
    {id:2,state:'ACTIVE', tanks:[tank('20001','L',['ETHANOL']),tank('5000','L',['ETHANOL'])]},
    {id:3,state:'ACTIVE',tanks:[]},{id:4,state:'DRAFT', tanks:[tank('6000','L',['ETHANOL'])]}];
  const all=tankPlan(rows,'');
  assert.deepEqual([...all.totals], [['L',50002n],['M3',8000n]]);
  assert.equal(all.unknown,1);
  const fuel=tankPlan(rows,'GASOLINE_REGULAR');
  assert.deepEqual([...fuel.totals],[['L',25001n]]);
  assert.deepEqual(fuel.items.map(row=>row.asset.id),[1]);
  assert.deepEqual([...tankPlan(rows,'DIESEL_S10').totals],[]);
});
test('15. Future driver coverage merges touching windows and finds initial, nested and final gaps',()=>{
  const interval=(from,to,state='SCHEDULED',kind='PRIMARY')=>({state,kind,valid_from:time(from),valid_to:to===null?undefined:time(to)});
  const coverage = driverWindow([interval(0,null,'ENDED'),interval(1,3),interval(3,4),interval(2,2.5),interval(5,6),interval(8,null)],start,start+8*3600_000,false);
  assert.deepEqual(coverage.gaps.map(g=>[g.start,g.end]),[[time(0),time(1)],[time(4),time(5)],[time(6),time(8)]]);
  const continuous = driverWindow([interval(-1,1,'ACTIVE'),interval(1,null,'SCHEDULED','TEMPORARY')],start,start+8*3600_000,false);
  assert.equal(continuous.gaps.length,0);
  assert.equal(continuous.coveredBy,2);
  assert.equal(driverWindow([],start,start+1000,true),null);
  assert.equal(driverWindow([interval(3,1)],start,start+1000,false),null);
});
const mission=(id,from,to,extra={})=>({id,title:'Rota '+id,unitId:'a',assetId:id,assigneeId:'',state:'PLANNED',startsAt:time(from),endsAt:time(to),...extra});
test('16. A shared driver or vehicle can overlap despite different reservations. A declined person, closed mission or touching slot does not conflict',()=>{
  const rows=[mission('one',0,7,{assigneeId:'x',state:'ACCEPTED'}),mission('two',1,2,{assigneeId:'x',state:'ASSIGNED'}),
    mission('three',3,8,{assetId:'one',assigneeId:'x',state:'DECLINED'}),mission('four',7,9,{assigneeId:'x',state:'ASSIGNED'}),
    mission('five',1,3,{assetId:'one',state:'CANCELLED'}),mission('six',1,3,{assetId:'one',state:'COMPLETED'})];
  const cases=missionCollisions(rows.reverse());
  assert.deepEqual(cases.map(row=>[row.first.id,row.second.id,row.reason,row.duration]),
    [['one','two','person',3600000],['one','three','asset',4*3600000]]);
});
test('17. Reusing a mission retains its duration but no revision, assignment, answer, plan, reservations or unavailable vehicle',()=>{
  const m=mission('one',0,2,{state:'COMPLETED',assigneeId:'driver',plan:{reason:'private'},revision:92,answer:'ACCEPT'});
  assert.deepEqual(repeatDraft(m,time(24),[{id:'one'}]),{title:m.title,assetId:'one',startsAt:time(24),endsAt:time(26)});
  assert.equal(repeatDraft(m,time(24),[]).assetId,'');
  assert.equal(repeatDraft(m,'',[]),null);
  assert.equal(repeatDraft(mission('bad',1,0),time(24),[]),null);
});
test('18. Shared departures match the same origin, exact destination and load type in a bounded interval. They cannot chain into an all-day ride',()=>{
  const ride=(id,from,over={})=>mission(id,from,from+2,{plan:{destinationText:' EsTaÇão  Norte ',destinationUnitId:'',load:'PASSENGERS',passengers:2},...over});
  const rows=[ride('one',1),ride('two',1.5,{plan:{destinationText:'estação norte',load:'PASSENGERS',passengers:4}}),ride('late',2),
    ride('other',1,{unitId:'b'}),ride('moving',1,{state:'IN_PROGRESS'}),ride('done',1,{state:'COMPLETED'}),ride('empty',1,{plan:null}),
    ride('cargo',1,{plan:{destinationText:'estação norte',load:'CARGO'}}),ride('before',-1)];
  const groups=sharedDepartures(rows,30,start);
  assert.equal(groups.length,1);
  assert.deepEqual(groups[0].items.map(m=>m.id),['one','two']);
  assert.equal(groups[0].passengers,6);
});

const { recurringIssues, waitingReports } = await load('checks');
const { pauseTimeline, turnarounds } = await load('triplist');
test('19. Repeated defects are tied to one vehicle, template, version and numbered item. Each run contributes once',()=>{
  const run=(id,over={})=>({id,assetId:'a',templateId:'first',version:3,issues:[1,3],critical:[3],completedAt:time(id),...over});
  const rows=[run(2,{issues:[3],critical:[]}),run(1),run(1),run(3,{assetId:'b'}),run(4,{templateId:'second'}),run(5,{version:2})];
  const [case1]=recurringIssues(rows,2);
  assert.equal(recurringIssues(rows,2).length,1);
  assert.deepEqual([case1.first.id,case1.last.id,case1.item,case1.count,case1.critical],[1,2,3,2,1]);
  assert.equal(recurringIssues(rows,3).length,0);
});
test('20. Delayed incident follow-up uses the latest update, omits closed cases, and prioritizes reported restrictions',()=>{
  const row=(id,elapsed,state='REPORTED',blocksUse=false)=>({id,updatedAt:time(-elapsed),occurredAt:time(-200),state,blocksUse});
  const rows=[row(1,50),row(2,2),row(3,24,'ACKNOWLEDGED',true),row(4,130,'RESOLVED'),row(5,40,'DISMISSED',true),
    row(6,71,'IN_TREATMENT'),row(7,30,'REPORTED',true),row(8,-50)];
  assert.deepEqual(waitingReports(rows,24,start).map(v=>v.id),[7,3,6,1]);
});
const complete=(id,from,to,over={})=>({id,vehicle:'Van',assetId:'same',started:time(from),ended:time(to),operation:'COMPLETED',by:'FINISH',held:0,...over});
test('21. Only explicit pause and resume pairs in complete chronological trip records are timed',()=>{
  const fact=(kind,at)=>({kind,at:time(at)});
  const timeline=[fact('START',0),fact('STOP',1),fact('DEPARTURE',2),fact('PAUSE',2.5),fact('RESUME',3),fact('PAUSE',4),fact('RESUME',5),fact('FINISH',6)];
  const trip=complete(1,0,6,{timeline});
  const result=pauseTimeline(trip);
  assert.equal(result.elapsed,21600000);assert.equal(result.paused,5400000);
  assert.deepEqual(result.segments,[{from:time(2.5),to:time(3)},{from:time(4),to:time(5)}]);
  for (const over of [{held:1},{truncated:true},{operation:'CANCELLED'},{ended:time(7)},{timeline:timeline.slice(1)},
    {timeline:timeline.filter((_,i)=>i!==3)},{timeline:timeline.filter((_,i)=>i!==6)}, {timeline:timeline.map((e,i)=>i===4?fact('RESUME',5):e)}])
    assert.equal(pauseTimeline({...trip,...over}),null);
});
test('22. Turnaround gaps compare recorded times by asset ID despite renamed assets and flag nested overlaps, never cancelled trips',()=>{
  const rows=[complete(1,0,4),complete(2,2,3),complete(3,4.25,5,{vehicle:'Renamed'}),complete(4,5.5,6),
    complete(5,4.1,6,{assetId:'other'}),complete(6,5.1,7,{operation:'CANCELLED'}),complete(7,6.1,9,{operation:'IN_PROGRESS',ended:null})];
  const result=turnarounds(rows.reverse(),30);
  assert.deepEqual(result.map(r=>[r.previous.id,r.next.id,r.gap]),[[1,2,-7200000],[1,3,900000],[4,7,360000]]);
  assert.deepEqual(turnarounds(rows,15).map(v=>v.next.id),[2,7]);
});
