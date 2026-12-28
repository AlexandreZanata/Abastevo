import type { Street, StreetKind } from './streets.js';

type XY = [number,number];
type Road = { name: string; points: XY[] };
const widths = {service:3,street:6,secondary:9,primary:11,motorway:13};
const priority = ['motorway','primary','secondary','street','service'] as const;

// All layers share the canvas projection. No snapping, routing or lookups.
export function paintStreets(ctx: CanvasRenderingContext2D, rows: Street[], project: (lat:number, lon:number)=>XY,
                             width:number, height:number, scale:number, font:string, dark:boolean) {
  const bg = dark ? '#19232e' : '#ebeee9';
  const areas = dark ? {park:'#213e36',water:'#234662',building:'#303c49'} :
    {park:'#cce5c7',water:'#b1d9ee',building:'#dbdfdc'};
  const layers = new Map<StreetKind,Road[]>();
  for (const [kind,name,coords] of rows) {
    if (scale < .23 && (kind === 'building' || kind === 'service') || scale < .075 && kind === 'street') continue;
    const points: XY[] = [];
    let left = Infinity, top = Infinity, right = -Infinity, bottom = -Infinity;
    for (let i = 0; i < coords.length; i += 2) {
      const xy = project(coords[i], coords[i+1]); points.push(xy);
      left = Math.min(left,xy[0]); right = Math.max(right,xy[0]);
      top = Math.min(top,xy[1]); bottom = Math.max(bottom,xy[1]);
    }
    if (left > width+10 || right < -10 || top > height+10 || bottom < -10) continue;
    const group = layers.get(kind) ?? [];
    group.push({name,points}); layers.set(kind,group);
  }
  ctx.save();
  ctx.fillStyle = bg; ctx.fillRect(0,0,width,height);
  ctx.lineCap = ctx.lineJoin = 'round';
  function line(points: XY[]) {
    ctx.moveTo(...points[0]);
    for (let i=1; i<points.length; i++) ctx.lineTo(...points[i]);
  }
  for (const kind of ['park','water','building'] as const) {
    ctx.fillStyle = areas[kind];
    for (const road of layers.get(kind) ?? []) {
      ctx.beginPath(); line(road.points); ctx.closePath(); ctx.fill();
    }
  }
  // At state and country scale a full-width street casing would obscure
  // most of the network. Keep a fine, contrasting centreline instead.
  const wide = scale < .018;
  const density = Math.min(1.8,Math.max(wide ? .057 : .18,Math.sqrt(scale * 2.1)));
  for (const casing of [true,false]) for (const kind of [...priority].reverse()) {
    const roads = layers.get(kind);
    if (!roads || wide && casing) continue;
    const major = kind === 'primary' || kind === 'motorway';
    ctx.strokeStyle = wide ? (dark ? '#bfa47e' : '#be9b61') : casing ? (dark ? '#131d28':'#cbd1d1') :
      major ? (dark ? '#876545':'#ffe3a6') : (dark ? '#475669':'#ffffff');
    ctx.lineWidth = widths[kind]*density + (casing ? 1.6 : 0);
    ctx.beginPath(); for (const {points} of roads) line(points); ctx.stroke();
  }
  // Road names sit along the carrier line. Favour the larger roads; keep
  // neighbouring text apart even when many streets meet at an intersection.
  const used = new Set<string>(), labels: number[][] = [];
  ctx.textAlign = 'center'; ctx.textBaseline = 'middle';
  ctx.fillStyle = dark ? '#f4f7fa':'#47515b'; ctx.strokeStyle = dark ? '#182738':'#ffffff'; ctx.lineWidth = 3;
  for (const kind of priority) {
    if (kind === 'service' || scale < .17 && kind === 'street') continue;
    ctx.font = (kind === 'street' ? '500 11px ':'600 12px ') + font;
    for (const {name,points} of layers.get(kind) ?? []) {
      if (!name || used.has(name) || labels.length > 55) continue;
      const span = ctx.measureText(name).width;
      let anchor: number[] | undefined, best = -1;
      // OSM often splits one street into short segments at a junction.
      for (let i=1; i<points.length; i++) {
        const [a,b]=points[i-1], [c,d]=points[i], dx=c-a, dy=d-b;
        const length = Math.hypot(dx,dy);
        if (length < 10) continue;
        const angle = Math.atan2(dx < 0 ? -dy:dy, Math.abs(dx));
        const w = 10 + Math.abs(Math.cos(angle))*span/2, h = 10 + Math.abs(Math.sin(angle))*span/2;
        const t = Math.min(.8,Math.max(.2, ((width/2-a)*dx + (height/2-b)*dy)/(length*length)));
        const x=a+t*dx, y=b+t*dy;
        if (x<w+3 || x>width-w-3 || y<h+5 || y>height-h-26 ||
            labels.some(([cx,cy,cw,ch])=>Math.abs(cx-x)<cw+w+8 && Math.abs(cy-y)<ch+h+6)) continue;
        if (length>best) { anchor=[x,y,w,h,angle]; best=length; }
      }
      if (!anchor || best < span * .22) continue;
      const [x,y,,,angle]=anchor; used.add(name); labels.push(anchor);
      ctx.save(); ctx.translate(x,y); ctx.rotate(angle);
      ctx.strokeText(name,0,0); ctx.fillText(name,0,0); ctx.restore();
    }
  }
  ctx.restore();
}

export function vehicle(ctx: CanvasRenderingContext2D, x:number, y:number, color:string, selected:boolean,
                        bearing:number|null|undefined, current:boolean) {
  ctx.save(); ctx.translate(x,y);
  const r = selected ? 16 : 12;
  if (selected) {
    ctx.globalAlpha = .19; ctx.fillStyle = color;
    ctx.beginPath(); ctx.arc(0,0,r+7,0,2*Math.PI); ctx.fill(); ctx.globalAlpha = 1;
  }
  ctx.shadowColor = '#06172650'; ctx.shadowBlur = 5; ctx.shadowOffsetY = 2;
  ctx.fillStyle=color; ctx.strokeStyle='#fff'; ctx.lineWidth=2;
  ctx.beginPath(); ctx.arc(0,0,r,0,2*Math.PI); ctx.fill(); ctx.stroke();
  ctx.shadowColor = 'transparent';
  ctx.fillStyle='#fff';
  if (bearing != null) {
    ctx.rotate(bearing*Math.PI/180);
    ctx.beginPath(); ctx.moveTo(0,-r*.72); ctx.lineTo(r*.58,r*.57);
    ctx.lineTo(0,r*.3); ctx.lineTo(-r*.58,r*.57); ctx.closePath(); ctx.fill();
  } else if (current) {
    ctx.beginPath(); ctx.roundRect(-7,-5,9,8,1); ctx.fill();
    ctx.beginPath(); ctx.moveTo(3,-3); ctx.lineTo(6,-3); ctx.lineTo(8,0); ctx.lineTo(8,3); ctx.lineTo(3,3); ctx.fill();
    for (const wheel of [-4,5]) { ctx.beginPath(); ctx.arc(wheel,4.6,1.6,0,Math.PI*2); ctx.fill(); }
  } else {
    ctx.beginPath(); ctx.arc(0,0,6,0,2*Math.PI); ctx.moveTo(0,-3); ctx.lineTo(0,0); ctx.lineTo(3,1); ctx.stroke();
  }
  ctx.restore();
}
