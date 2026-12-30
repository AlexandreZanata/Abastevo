import type { LiveItem, ReplayData, ReplayPointItem, RouteWaypoint } from './operations.js';
import type { MapGeofenceShape } from './mapport.js';

export interface Point { latE7: number; lonE7: number }
export function validPoint(p: Point) {
  return Number.isSafeInteger(p.latE7) && Number.isSafeInteger(p.lonE7) &&
    Math.abs(p.latE7) <= 900000000 && Math.abs(p.lonE7) <= 1800000000;
}
const degree = Math.PI / 1.8e9, earth = 6371008.8;
function metres(a: Point, b: Point) {
  const h = Math.sin((a.latE7-b.latE7)*degree/2)**2 +
    Math.cos(a.latE7*degree)*Math.cos(b.latE7*degree)*Math.sin((a.lonE7-b.lonE7)*degree/2)**2;
  return 2*earth*Math.asin(Math.min(1,Math.sqrt(h)));
}
function cross(a: Point, b: Point, c: Point) {
  return (b.lonE7-a.lonE7)*(c.latE7-a.latE7) - (c.lonE7-a.lonE7)*(b.latE7-a.latE7);
}
function overlaps(a: number, b: number, c: number, d: number) {
  return Math.max(a,b) >= Math.min(c,d) && Math.max(c,d) >= Math.min(a,b);
}
export function validBoundary(v: Point[]) {
  if (v.length < 3 || v.length > 100 || !v.every(validPoint) ||
      new Set(v.map(p=>p.latE7+':'+p.lonE7)).size !== v.length) return false;
  let twice = 0;
  for (let i=0;i<v.length;i++) {
    const a=v[i], b=v[(i+1)%v.length];
    twice += cross(v[0],a,b);
    for (let j=i+2;j<v.length;j++) {
      if (i===0 && j===v.length-1) continue;
      const c=v[j], d=v[(j+1)%v.length];
      if (overlaps(a.latE7,b.latE7,c.latE7,d.latE7) && overlaps(a.lonE7,b.lonE7,c.lonE7,d.lonE7) &&
          cross(a,b,c)*cross(a,b,d)<=0 && cross(c,d,a)*cross(c,d,b)<=0) return false;
    }
  }
  return Math.abs(twice*Math.cos(v[0].latE7*degree)*(earth*degree)**2) >= 1;
}

function reliable(p: ReplayPointItem | LiveItem): p is (ReplayPointItem | LiveItem) & Point & {accuracyM:number} {
  return !p.coarse && p.accuracyM !== null && Number.isSafeInteger(p.accuracyM) && p.accuracyM >= 0 && p.accuracyM <= 50 &&
    p.latE7 != null && p.lonE7 != null && validPoint({latE7:p.latE7,lonE7:p.lonE7}) && !!p.collectedAt && Number.isFinite(Date.parse(p.collectedAt));
}
function current(p: LiveItem): p is LiveItem & Point & {accuracyM:number} {
  return p.freshness==='CURRENT' && p.tripState==='IN_PROGRESS' && p.sessionState==='RECORDING' && reliable(p);
}

// This is an uncertainty-aware snapshot. Only the server creates crossing events.
function boundaryDistance(p: Point, g: MapGeofenceShape) {
  if (g.kind==='CIRCLE') {
    if (g.centerLatE7==null || g.centerLonE7==null || !g.radiusM) return NaN;
    return g.radiusM-metres(p,{latE7:g.centerLatE7,lonE7:g.centerLonE7});
  }
  const k=degree*earth, dx=k*Math.cos(p.latE7*degree);
  let nearest=Infinity, inside=false;
  for (let i=0;i<g.vertices.length;i++) {
    const a=g.vertices[i], b=g.vertices[(i+1)%g.vertices.length];
    const x=(a.lonE7-p.lonE7)*dx, y=(a.latE7-p.latE7)*k;
    const u=(b.lonE7-a.lonE7)*dx, v=(b.latE7-a.latE7)*k;
    const t=Math.max(0,Math.min(1,-(x*u+y*v)/(u*u+v*v)));
    nearest=Math.min(nearest,Math.hypot(x+t*u,y+t*v));
    if ((a.latE7>p.latE7)!==(b.latE7>p.latE7) && x-y*u/v>0) inside=!inside;
  }
  return inside ? nearest : -nearest;
}
export function occupancy(g: MapGeofenceShape, rows: LiveItem[]) {
  if (!g.enabled || g.kind==='POLYGON' && !validBoundary(g.vertices)) return null;
  const inside: LiveItem[]=[];
  let outside=0, unknown=0;
  for (const p of rows) {
    if (g.unitId && p.unitId!==g.unitId) continue;
    if (!current(p)) { unknown++; continue; }
    const d=boundaryDistance(p,g);
    if (d>p.accuracyM) inside.push(p);
    else if (d < -p.accuracyM) outside++;
    else unknown++;
  }
  return {inside, outside, unknown};
}
export function dispatch(rows: LiveItem[], target: Point) {
  if (!validPoint(target)) return [];
  return rows.filter(current).map(item=>({item,metres:Math.round(metres(item,target))})).sort((a,b)=>a.metres-b.metres);
}
function exceeds(cm: number | null | undefined, limit: number | null) {
  return limit!=null && limit>0 && cm!=null && cm*36>limit*1000;
}
export function above(p: LiveItem, limit: number) { return current(p) && exceeds(p.speedCmS,limit); }

export interface Interval { start:number; end:number; seconds:number; peak:number }
function track(r: ReplayData) { return r.rawExpired || r.quality==='INSUFFICIENT' ? [] : r.points; }
export function episodes(replay: ReplayData, minimum: number, limit: number | null) {
  const stops: Interval[]=[], fast: Interval[]=[], pts=track(replay);
  const cuts = [...replay.gaps.map(g=>[Date.parse(g.from),Date.parse(g.to)]),
    ...(replay.interruptions??[]).map(t=>[Date.parse(t),Date.parse(t)])].sort((a,b)=>a[0]-b[0]);
  let index=0, stop: Interval|undefined, rush: Interval|undefined, last=NaN;
  function finish() {
    if (stop && stop.seconds>=minimum) stops.push(stop);
    stop=undefined;
  }
  for (let i=0;i<pts.length;i++) {
    const p=pts[i], now=Date.parse(p.collectedAt);
    while (index<cuts.length && cuts[index][1]<=last) index++;
    if (!(now>last && now-last<=180000) || index<cuts.length && cuts[index][0]<now) { finish(); rush=undefined; }
    last=now;
    if (!reliable(p) || p.speedCmS==null) { finish(); rush=undefined; continue; }
    if (p.speedCmS!==0 || stop && metres(pts[stop.start],p)>50) finish();
    if (p.speedCmS===0) {
      stop ??= {start:i,end:i,seconds:0,peak:0};
      stop.end=i; stop.seconds=Math.floor((now-Date.parse(pts[stop.start].collectedAt))/1000);
    }
    if (exceeds(p.speedCmS,limit)) {
      if (!rush) { rush={start:i,end:i,seconds:0,peak:0}; fast.push(rush); }
      rush.end=i; rush.peak=Math.max(rush.peak,p.speedCmS);
      rush.seconds=Math.floor((now-Date.parse(pts[rush.start].collectedAt))/1000);
    } else rush=undefined;
  }
  finish();
  return {stops,fast};
}

// A single observation cannot satisfy two consecutive stops. Never turn
// proximity to a planned point into a driver's declaration of arrival.
export function progress(stops: RouteWaypoint[], replay: ReplayData, radius: number) {
  const points=track(replay);
  const precise=points.map((p,i)=>({p,i})).filter(({p})=>reliable(p));
  let cursor=-1;
  return stops.map(stop=>{
    const target={latE7:stop.lat_e7,lonE7:stop.lon_e7};
    let earlier=-1, uncertain=false;
    for (const {p,i} of precise) {
      const d=metres(target,p);
      if (d+p.accuracyM<=radius) {
        if (i<=cursor) { earlier=i; continue; }
        cursor=i;
        return {status:'near',index:i} as const;
      }
      if (d<=radius+p.accuracyM) uncertain=true;
    }
    if (earlier>=0) return {status:'earlier',index:earlier} as const;
    return {status:precise.length ? uncertain?'uncertain':'absent':'unknown',index:-1} as const;
  });
}
