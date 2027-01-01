import {isUuid} from './model.js';
import type {ReplayData, RoutePlanData, RouteWaypoint} from './operations.js';

export type Delivery={reference:string;window_start:string;window_end:string;travel_minutes:number;service_minutes:number};
export type Truck={height_mm:number;gross_kg:number;cargo:'GENERAL'|'HAZARDOUS'|'OVERSIZE'};
export type Restriction={source:string;verified_day:string;max_height_mm?:number;max_weight_kg?:number;cargo_allowed?:boolean};
export function assessLeg(truck?:Truck,r?:Restriction) {
  if(!truck||!r)return 'Sem dados suficientes para o veículo pesado';
  const blocked=[r.max_height_mm && truck.height_mm>r.max_height_mm && 'altura',
    r.max_weight_kg && truck.gross_kg>r.max_weight_kg && 'peso',r.cargo_allowed===false && 'carga'].filter(Boolean);
  if(blocked.length)return 'Incompatível · '+blocked.join(', ');
  const missing=[!r.max_height_mm && 'altura',!r.max_weight_kg && 'peso',r.cargo_allowed===undefined && 'carga'].filter(Boolean);
  return missing.length?'Sem dados de '+missing.join(', '):'Dentro dos limites informados pela empresa';
}
const integer=(v:unknown,max:number,min=0)=>typeof v==='number' && Number.isSafeInteger(v) && v>=min && v<=max;
export function validSchedule(points:RouteWaypoint[]) {
  const truck=points[0]?.truck;
  if(truck && (!integer(truck.height_mm,100000,1)||!integer(truck.gross_kg,10000000,1)||
    !['GENERAL','HAZARDOUS','OVERSIZE'].includes(truck.cargo)))return false;
  const refs=new Set<string>(),seen=new Map<string,boolean>();
  for(const [i,p] of points.entries()){
    if(!p||i>0&&p.truck||i===0&&(p.delivery||p.restriction))return false;
    const key=p.lat_e7+':'+p.lon_e7,d=p.delivery,r=p.restriction;
    if(seen.has(key)&&(!seen.get(key)||!d))return false;
    seen.set(key,!!d);
    if(d){
      if(typeof d.reference!=='string'||!d.reference.trim()||[...d.reference.trim()].length>40||
        !(Date.parse(d.window_end)>Date.parse(d.window_start))||!integer(d.service_minutes,10080)||!integer(d.travel_minutes,10080))return false;
      const ref=d.reference.trim().toUpperCase();
      if(refs.has(ref))return false;
      refs.add(ref);
    }
    if(r&&(!truck||typeof r.source!=='string'||!r.source.trim()||[...r.source].length>120||
      !/^\d{4}-\d{2}-\d{2}$/.test(r.verified_day)||!Number.isFinite(Date.parse(r.verified_day))||
      r.max_height_mm!==undefined&&!integer(r.max_height_mm,100000,1)||r.max_weight_kg!==undefined&&!integer(r.max_weight_kg,10000000,1)||
      r.cargo_allowed!==undefined&&typeof r.cargo_allowed!=='boolean'||!r.max_height_mm&&!r.max_weight_kg&&r.cargo_allowed===undefined||
      assessLeg(truck,r).startsWith('Incompatível')))return false;
  }
  return true;
}
type Diary=ReplayData['logbook'][number];
function declaration(e:Diary){
  const match=/^ROUTE\/([0-9a-f-]{36})\/([1-9]\d*)\/(ACK|(?:ARRIVAL|SKIP)\/(?:[2-9]|[1-9]\d|10[0-2])\/MANUAL)$/.exec(e.summary);
  if(!match||!isUuid(match[1])||!Number.isFinite(Date.parse(e.occurredAt)))return;
  const [action,sequence]=match[3].split('/');
  if((action==='ACK'?'NOTE':action==='SKIP'?'STOP':'ARRIVAL')!==e.kind)return;
  return {id:match[1],revision:Number(match[2]),action,sequence:Number(sequence),at:e.occurredAt};
}
export function declarationText(e:Diary){
  const mark=declaration(e);
  if(!mark)return '';
  return ['Roteiro · revisão '+mark.revision,mark.action==='ACK'?'Declaração de aceite do motorista':
    'Parada '+mark.sequence+(mark.action==='SKIP'?' · Pulada pelo motorista':' · Chegada manual')].join(' · ');
}
// An unobserved arrival is an estimate, anchored at the first window or at
// actual departure. Idle time before the next window absorbs a delay.
export function deliveryBoard(plan:RoutePlanData,log:Diary[]) {
  // Each revision has a new server ID. Device clock anomalies belong in
  // the diary and cannot advance a delivery or acknowledge a later plan.
  const published=Date.parse(plan.createdAt??'');
  const related=log.map(declaration).filter(m=>m&&m.id===plan.id&&m.revision===plan.revision);
  const marks=related.filter(m=>m && Date.parse(m.at)>=published &&
    (m.action==='ACK'||m.sequence<=plan.waypoints.length));
  let ready=Date.parse(log.find(e=>e.kind==='TRIP_STARTED')?.occurredAt??'');
  let missingTravel=false;
  const stops=plan.waypoints.map((p,i)=>{
    const mark=marks.find(m=>m?.sequence===i+1),d=p.delivery,action=mark?.action??'';
    const actual=mark?Date.parse(mark.at):NaN;
    let eta:string|null=null,late=false;
    if(mark)missingTravel=false;
    if(action==='SKIP')ready=actual;
    else if(d && !missingTravel){
      const open=Date.parse(d.window_start);
      const predicted=Number.isFinite(ready)?ready+d.travel_minutes*60000:open;
      const at=mark?actual:Math.max(open,predicted);
      late=at>Date.parse(d.window_end);
      ready=Math.max(open,at)+d.service_minutes*60000;
      eta=new Date(at).toISOString();
    }else if(i){
      ready=actual;
      missingTravel=!mark;
    }
    return {eta,late,action,at:mark?.at,insufficient:!!d && missingTravel};
  });
  return {unverified:related.length!==marks.length,ack:marks.some(m=>m?.action==='ACK'),stops};
}
