import type { Street, StreetLayer } from './streets.js';
import { paintStreets, vehicle } from './streetpaint.js';
import type { ReferenceShape } from './geolayer.js';
import { dateTime } from './format.js';

export interface MapLiveMarker {
  bearingDeg?: number | null;
  speedCmS?: number | null;
  source?: 'PHONE' | 'VEHICLE_GPS';
  tripId: string;
  label: string;
  freshness: 'CURRENT' | 'STALE' | 'NO_SIGNAL';
  coarse: boolean;
  latE7: number | null;
  lonE7: number | null;
  accuracyM: number | null;
  collectedAt: string | null;
  lastCommunicationAt: string | null;
  statusNote: string | null;
}

export interface MapGeofenceShape {
  id: string;
  name: string;
  kind: 'CIRCLE' | 'POLYGON';
  centerLatE7: number | null;
  centerLonE7: number | null;
  radiusM: number | null;
  vertices: Array<{ latE7: number; lonE7: number }>;
  enabled: boolean;
  revision?: number;
  unitId?: string;
  onEnter?: boolean;
  onExit?: boolean;
  dwell?: number;
  recipients?: string[];
}

export interface MapTrackPart {
  points: Array<{ latE7: number; lonE7: number }>;
  dashed?: boolean;
}

export interface PanelMapScene {
  markers: MapLiveMarker[];
  zoom?: number;
  reference?: ReferenceShape[];
  streets?: StreetLayer;
  expanded?: boolean;
  history?: boolean;
  playedPoints?: number;
  onFence?: (g: MapGeofenceShape) => void;
  zoomBy?: (factor:number,offsetX:number,offsetY:number) => void;
  pan?: { x: number; y: number; move(dx: number, dy: number): void };
  focus?: { latE7: number; lonE7: number };
  pick?: (lat: number, lon: number) => void;
  draft?: MapGeofenceShape;
  pickHint?: string;
  pins?: Array<{latE7:number;lonE7:number;label:string}>;
  canReplay?: boolean;
  geofences: MapGeofenceShape[];
  trackParts: MapTrackPart[];
  selectedTripId: string;
  cursorPoint: { latE7: number; lonE7: number; coarse?:boolean; accuracyM?:number } | null;
}

export interface PanelMapPort {
  readonly mode: 'CANVAS' | 'LIST';
  render(container: HTMLElement, scene: PanelMapScene, onSelectTrip: (tripId: string) => void): void;
  clear(container: HTMLElement): void;
}

function textEl(doc: Document, tag: 'p' | 'ul' | 'li' | 'button' | 'span' | 'canvas', text = ''): HTMLElement {
  const n = doc.createElement(tag);
  if (text !== '') n.textContent = text;
  return n;
}

const FRESH_COPY: Record<string, string> = {
  CURRENT: 'Atualizada',
  STALE: 'Defasada',
  NO_SIGNAL: 'Sem sinal recente',
};

export class ListFallbackMapAdapter implements PanelMapPort {
  readonly mode = 'LIST' as const;
  render(container: HTMLElement, scene: PanelMapScene, onSelectTrip: (tripId: string) => void): void {
    const doc = container.ownerDocument;
    const items: HTMLElement[] = [];
    const list = textEl(doc, 'ul') as HTMLUListElement;
    list.className = 'record-list';
    list.setAttribute('aria-label', 'Operações ao vivo em lista');
    if (scene.markers.length === 0) {
      list.append(textEl(doc, 'li', 'Nenhuma operação ativa no escopo selecionado.'));
    }
    for (const m of scene.markers) {
      const li = doc.createElement('li');
      const precision = m.coarse ? 'Área aproximada' : (m.accuracyM !== null ? `Precisão ${m.accuracyM} m` : 'Sem coordenada');
      const note = m.statusNote ? ` · ${m.statusNote}` : '';
      const source = m.source === 'VEHICLE_GPS' ? ' · GPS veicular' : m.source === 'PHONE' ? ' · App do motorista' : '';
      const summary = `${m.label}${source} · ${FRESH_COPY[m.freshness] ?? 'Atualização não confirmada'}${note} · ${precision} · Coleta: ${m.collectedAt ? dateTime(m.collectedAt) : 'não recebida'} · Comunicação: ${m.lastCommunicationAt ? dateTime(m.lastCommunicationAt) : 'não recebida'}`;
      li.append(textEl(doc, 'p', summary));
      const btn = textEl(doc, 'button', m.tripId === scene.selectedTripId ? 'Viagem selecionada' : scene.canReplay ? 'Abrir viagem' : 'Localizar no mapa') as HTMLButtonElement;
      btn.type = 'button';
      btn.className = 'button-quiet';
      btn.addEventListener('click', () => onSelectTrip(m.tripId));
      li.append(btn);
      list.append(li);
    }
    items.push(list);
    if (scene.geofences.length > 0) {
      items.push(textEl(doc, 'p', `Cercas no mapa: ${scene.geofences.map(g => `${g.name} (${g.kind === 'CIRCLE' ? 'círculo' : 'polígono'})`).join(', ')}`));
    }
    container.replaceChildren(...items);
  }
  clear(container: HTMLElement): void { container.replaceChildren(); }
}

type LabelBox = [number, number, number, number];

// Move only the label. Keep the fix and the hit target at the observed point.
// A crowded map can omit a caption; the full name is always in the roster.
export function placeMapLabel(width: number, height: number, x: number, y: number, w: number,
                              occupied: LabelBox[]): [number, number] | undefined {
  const top = Math.max(3, Math.min(height - 28, y - 13));
  const middle = Math.max(4, Math.min(width - w - 4, x - w / 2));
  const choices: [number, number][] = [[x + 22, top], [x - w - 22, top], [middle, y - 47], [middle, y + 22]];
  return choices.find(([left, upper]) =>
    left >= 4 && left + w <= width - 4 && upper >= 3 && upper + 25 <= height - 3 &&
    !occupied.some(([a,b,c,d]) => left < a+c+2 && left+w+2 > a && upper < b+d+2 && upper+27 > b));
}

export class CanvasPanelMapAdapter implements PanelMapPort {
  readonly mode = 'CANVAS' as const;
  private backdrops = new WeakMap<Street[], { key:string; canvas:HTMLCanvasElement }>();
  private readonly hitBoxes: Array<{ tripId: string; x: number; y: number }> = [];
  private readonly fallback = new ListFallbackMapAdapter();

  render(container: HTMLElement, scene: PanelMapScene, onSelectTrip: (tripId: string) => void): void {
    const doc = container.ownerDocument;
    const view = doc.defaultView;
    const canvas = doc.createElement('canvas');
    // Draw in CSS pixels on a backing store sized to the host and the screen
    // density, so the map stays sharp and its labels keep their real size.
    const width = Math.max(240, Math.round((container.clientWidth || 760) - 2));
    const height = scene.expanded ? Math.max(365, Math.min(860, Math.round((view?.innerHeight ?? 800) * .68))) :
      Math.round(Math.min(600, Math.max(370, width * .67)));
    const ratio = Math.min(3, Math.max(1, view?.devicePixelRatio || 1));
    canvas.width = Math.round(width * ratio);
    canvas.height = Math.round(height * ratio);
    canvas.className = 'ops-canvas';
    canvas.setAttribute('role', 'img');
    canvas.setAttribute('aria-label', 'Mapa operacional de posições ao vivo, trajetos e cercas geográficas');
    let ctx: CanvasRenderingContext2D | null = null;
    try { ctx = canvas.getContext('2d'); } catch { ctx = null; }
    if (!ctx) {
      this.fallback.render(container, scene, onSelectTrip);
      return;
    }
    ctx.scale(ratio, ratio);
    // The panel theme gives every colour, so the map follows light and dark.
    let style: CSSStyleDeclaration | undefined;
    try { style = view?.getComputedStyle(container); } catch { style = undefined; }
    const family = style?.fontFamily || 'sans-serif';
    const color = (name: string, fallback: string): string => style?.getPropertyValue(name).trim() || fallback;
    const ink = color('--ink', '#0b1849'), line = color('--line', '#dde3ee'), page = color('--page', '#f5f7fb');
    const blue = color('--ops-zone', '#2b59c3'), green = color('--ops-route', '#15803d'), amber = color('--ops-stale', '#b45309'), muted = color('--text-muted', '#64748b');
    const area = (value: string): void => { ctx!.save(); ctx!.globalAlpha = 0.14; ctx!.fillStyle = value; ctx!.fill(); ctx!.restore(); };

    const fences = scene.draft ? [...scene.geofences, scene.draft] : scene.geofences;
    // Local equidistant scale. Use one metre-to-pixel ratio on both axes
    // and include the real radius rather than painting a fixed-size circle.
    const points: { lat: number; lon: number; r: number }[] = [];
    const include = (lat: number, lon: number, r = 0) => points.push({ lat, lon, r });
    for (const m of scene.markers) if (m.latE7 != null && m.lonE7 != null &&
      (!scene.selectedTripId || m.tripId === scene.selectedTripId)) include(m.latE7, m.lonE7);
    for (const part of scene.trackParts) for (const p of part.points) include(p.latE7, p.lonE7);
    // A remote branch or depot must not compress the selected route.
    if (!points.length || !scene.selectedTripId) for (const g of fences) {
      if (g.centerLatE7 !== null && g.centerLonE7 !== null) include(g.centerLatE7, g.centerLonE7, g.radiusM ?? 0);
      for (const v of g.vertices) include(v.latE7, v.lonE7);
    }
    if (!points.length) for(const p of scene.pins??[]) include(p.latE7,p.lonE7);
    if (!points.length) for (const feature of scene.reference ?? []) {
      for (const ring of feature.rings) for (const p of ring) include(p.latE7, p.lonE7);
    }
    if (!points.length) {
      const place = scene.streets?.center();
      if (place) include(place.latE7,place.lonE7);
    }
    const initial = points[0], focus = scene.focus;
    const anchorLat = focus?.latE7 ?? initial?.lat ?? 0;
    const dy = 111195 / 1e7, dx = dy * Math.max(.01, Math.cos(anchorLat * Math.PI / 1.8e9));
    let north = -Infinity, south = Infinity, east = -Infinity, west = Infinity;
    for (const p of points) {
      north = Math.max(north, p.lat * dy + p.r); south = Math.min(south, p.lat * dy - p.r);
      east = Math.max(east, p.lon * dx + p.r); west = Math.min(west, p.lon * dx - p.r);
    }
    const centerX = focus ? focus.lonE7 * dx : initial ? (east + west) / 2 : 0;
    const centerY = focus ? focus.latE7 * dy : initial ? (north + south) / 2 : 0;
    const scale = (scene.zoom ?? 1) * (focus ? Math.min(width, height) / 2000 :
      Math.min((width - 84) / Math.max(900, east - west), (height - 92) / Math.max(900, north - south)));
    const midX = centerX - (scene.pan?.x ?? 0) / scale, midY = centerY + (scene.pan?.y ?? 0) / scale;
    const proj = (lat: number, lon: number): [number, number] => [
      (lon * dx - midX) * scale + width / 2, (midY - lat * dy) * scale + height / 2,
    ];
    ctx.fillStyle = color('--surface', page);
    ctx.fillRect(0, 0, width, height);
    ctx.strokeStyle = line;
    ctx.lineWidth = 1;
    for (let x = width / 2 % 48; x < width; x += 48) {
      ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, height); ctx.stroke();
    }
    for (let y = height / 2 % 48; y < height; y += 48) {
      ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(width, y); ctx.stroke();
    }
    const roads = initial && scene.streets?.at({
      south: (midY - height/2/scale)/dy, north: (midY + height/2/scale)/dy,
      west: (midX - width/2/scale)/dx, east: (midX + width/2/scale)/dx,
    });
    if (roads?.length) {
      // Reuse only the public background during replay, never a private overlay.
      const dark = view?.matchMedia('(prefers-color-scheme: dark)').matches ?? false;
      const key = [width,height,midX,midY,scale,dx,ratio,family,dark].join(':');
      let cached = this.backdrops.get(roads);
      if (cached?.key !== key) {
        const base = doc.createElement('canvas');
        base.width = canvas.width; base.height = canvas.height;
        const target = base.getContext('2d');
        if (target) {
          target.scale(ratio,ratio);
          paintStreets(target,roads,proj,width,height,scale,family,dark);
          cached = {key,canvas:base}; this.backdrops.set(roads,cached);
        }
      }
      if (cached?.key === key) ctx.drawImage(cached.canvas,0,0,width,height);
    }
    const occupied: LabelBox[] = [[width-55, 5, 50, 144], [8, height-46, 136, 39]];
    const vehicles = [];
    for (const m of scene.markers) {
      if (scene.history || m.latE7 === null || m.lonE7 === null) continue;
      const [x, y] = proj(m.latE7, m.lonE7);
      if (x < -20 || x > width+20 || y < -20 || y > height+20) continue;
      occupied.push([x-18, y-18, 36, 36]);
      vehicles.push({ m, x, y });
    }
    // Draw the selected vehicle last so it stays visible at shared stops.
    const selected = vehicles.findIndex(({m}) => m.tripId === scene.selectedTripId);
    if (selected >= 0) vehicles.push(...vehicles.splice(selected, 1));
    const zones: Array<{shape:MapGeofenceShape; path:Path2D}> = [];
    if (scene.reference?.length) {
      ctx.save();
      ctx.lineJoin = 'round';
      for (const feature of scene.reference) {
        ctx.beginPath();
        for (const ring of feature.rings) {
          ring.forEach((p, i) => {
            const [x, y] = proj(p.latE7, p.lonE7);
            if (!i) ctx!.moveTo(x, y); else ctx!.lineTo(x, y);
          });
          if (feature.area) ctx.closePath();
        }
        ctx.strokeStyle = muted; ctx.lineWidth = feature.area ? 1 : 8;
        ctx.globalAlpha = .4; ctx.stroke(); ctx.globalAlpha = 1;
        if (feature.area) {
          ctx.fillStyle = line; ctx.fill('evenodd');
        } else {
          ctx.strokeStyle = page; ctx.lineWidth = 6; ctx.stroke();
        }
      }
      ctx.restore();
    }
    function caption(text: string, x: number, y: number, strong: boolean) {
      if (!ctx || x < 0 || x > width || y < 0 || y > height) return;
      ctx.font = (strong ? '650 13px ' : '500 12px ') + family;
      const w = Math.min(width - 20, ctx.measureText(text).width + 18);
      const place = placeMapLabel(width, height, x, y, w, occupied);
      if (!place) return;
      const [left, top] = place;
      occupied.push([left, top, w, 25]);
      ctx.fillStyle = strong ? ink : page; ctx.beginPath(); ctx.roundRect(left, top, w, 25, 7); ctx.fill();
      ctx.fillStyle = strong ? page : ink; ctx.fillText(text, left + 9, top + 17, w - 18);
    }

    for (const g of fences) {
      const fence = g === scene.draft ? amber : g.enabled ? blue : muted;
      ctx.strokeStyle = fence; ctx.setLineDash(g.enabled && g !== scene.draft ? [] : [7, 5]);
      ctx.lineWidth = 1.5;
      if (g.kind === 'CIRCLE' && g.centerLatE7 !== null && g.centerLonE7 !== null) {
        const [cx, cy] = proj(g.centerLatE7, g.centerLonE7);
        const r = (g.radiusM ?? 0) * scale;
        ctx.beginPath(); ctx.arc(cx, cy, r, 0, Math.PI * 2); area(fence); ctx.stroke();
        const path = new Path2D(); path.arc(cx,cy,r,0,Math.PI*2);
        if (g !== scene.draft) zones.push({shape:g,path});
        caption(g.name, cx, cy - r, false);
      } else if (g.kind === 'POLYGON' && g.vertices.length >= 3) {
        const path = new Path2D();
        ctx.beginPath();
        g.vertices.forEach((v, idx) => {
          const [vx, vy] = proj(v.latE7, v.lonE7);
          if (idx === 0) { ctx!.moveTo(vx, vy); path.moveTo(vx,vy); }
          else { ctx!.lineTo(vx, vy); path.lineTo(vx,vy); }
        });
        ctx.closePath(); area(fence); ctx.stroke(); path.closePath(); zones.push({shape:g,path});
        caption(g.name, ...proj(g.vertices[0].latE7, g.vertices[0].lonE7), false);
      }
    }
    ctx.setLineDash([]);
    ctx.lineJoin = 'round'; ctx.lineCap = 'round';
    let remaining = scene.playedPoints ?? Infinity;
    for (const part of scene.trackParts) {
      const count = Math.min(remaining,part.points.length);
      remaining = Math.max(0, remaining-count);
      if (part.points.length < 2) continue;
      ctx.strokeStyle = page;
      ctx.lineWidth = 8;
      ctx.setLineDash(part.dashed ? [7, 6] : []);
      ctx.beginPath();
      part.points.forEach((p, idx) => {
        const [x, y] = proj(p.latE7, p.lonE7);
        if (idx === 0) ctx!.moveTo(x, y); else ctx!.lineTo(x, y);
      });
      ctx.stroke();
      ctx.lineWidth = 4.5;
      ctx.strokeStyle = part.dashed ? amber : green;
      if (count < part.points.length) {
        ctx.save(); ctx.globalAlpha = .32; ctx.stroke(); ctx.restore();
        ctx.beginPath();
        for (let j = 0; j < count; j++) {
          const p=part.points[j], [x,y]=proj(p.latE7,p.lonE7);
          if (!j) ctx.moveTo(x,y); else ctx.lineTo(x,y);
        }
      }
      ctx.stroke();
    }
    const from = scene.trackParts[0]?.points[0];
    if (from && !scene.trackParts[0].dashed) {
      const [x,y] = proj(from.latE7,from.lonE7);
      ctx.setLineDash([]); ctx.fillStyle = green; ctx.strokeStyle=page; ctx.lineWidth=2;
      ctx.beginPath(); ctx.roundRect(x-6,y-6,12,12,3); ctx.fill(); ctx.stroke();
      caption('Início',x,y,false);
    }

    ctx.setLineDash([]);
    for (const p of scene.pins??[]) {
      const [x,y]=proj(p.latE7,p.lonE7);
      ctx.save();ctx.fillStyle=blue;ctx.strokeStyle=page;ctx.lineWidth=2;
      ctx.beginPath();ctx.arc(x,y,13,0,2*Math.PI);ctx.fill();ctx.stroke();
      ctx.font='700 12px '+family;ctx.textAlign='center';ctx.fillStyle=page;
      ctx.fillText(p.label,x,y+4,23);ctx.restore();
    }
    this.hitBoxes.length = 0;
    for (const {m, x, y} of vehicles) {
      this.hitBoxes.push({ tripId: m.tripId, x, y });
      ctx.save();
      if (scene.selectedTripId && m.tripId !== scene.selectedTripId) ctx.globalAlpha = .78;
      const hue = m.freshness === 'CURRENT' ? green : m.freshness === 'STALE' ? amber : muted;
      ctx.fillStyle = hue; ctx.strokeStyle = page; ctx.lineWidth = 2.5;
      if (m.coarse) {
        ctx.beginPath(); ctx.arc(x, y, Math.max(17, (m.accuracyM || 0) * scale), 0, Math.PI * 2);
        area(hue); ctx.strokeStyle=hue; ctx.setLineDash([4,4]); ctx.stroke();
      } else vehicle(ctx, x, y, hue, m.tripId === scene.selectedTripId, m.bearingDeg, m.freshness === 'CURRENT');
      caption(m.label, x, y, m.tripId === scene.selectedTripId);
      ctx.restore();
    }
    for (const feature of scene.reference ?? []) {
      const ring = feature.rings[0];
      const p = ring[Math.floor(ring.length / 2)];
      if (feature.name) caption(feature.name, ...proj(p.latE7, p.lonE7), false);
    }
    if (initial) {
      const span = 10 ** Math.floor(Math.log10(110 / scale));
      const metres = [5, 2, 1].map(n => span * n).find(n => n * scale < 112) ?? span;
      ctx.fillStyle = page; ctx.beginPath(); ctx.roundRect(9,height-45,Math.max(80,metres*scale+20),36,6); ctx.fill();
      ctx.beginPath(); ctx.roundRect(width-50,8,41,26,6); ctx.fill();
      ctx.fillStyle = ink; ctx.fillRect(18, height - 19, metres * scale, 2);
      ctx.font = '600 12px ' + family;
      ctx.fillText(metres >= 1000 ? metres / 1000 + ' km' : metres + ' m', 18, height - 26);
      ctx.fillText('N ↑', width - 42, 26);
    }

    if (scene.cursorPoint && (scene.history || !scene.markers.some(m => m.tripId === scene.selectedTripId))) {
      const [cx, cy] = proj(scene.cursorPoint.latE7, scene.cursorPoint.lonE7);
      if (scene.cursorPoint.coarse) {
        ctx.save(); ctx.beginPath(); ctx.arc(cx,cy,Math.max(17,(scene.cursorPoint.accuracyM??0)*scale),0,Math.PI*2);
        area(blue); ctx.strokeStyle=blue; ctx.setLineDash([4,4]); ctx.stroke(); ctx.restore();
      } else vehicle(ctx,cx,cy,blue,true,null,true);
      caption('Histórico',cx,cy,true);
    }

    let dragged = false;
    const pan = scene.pan;
    if (pan && initial && !scene.pick) {
      canvas.tabIndex = 0;
      canvas.setAttribute('aria-label', 'Mapa da operação. Use as setas para mover ou selecione uma viagem na lista.');
      let start: { x: number; y: number } | undefined;
      canvas.addEventListener('pointerdown', e => {
        if (e.button !== 0 || !e.isPrimary) return;
        dragged = false;
        start = { x: e.clientX, y: e.clientY };
        canvas.setPointerCapture(e.pointerId);
      });
      canvas.addEventListener('pointercancel', () => { start = undefined; });
      canvas.addEventListener('pointerup', e => {
        if (!start || !e.isPrimary) return;
        const dx = e.clientX - start.x, dy = e.clientY - start.y;
        start = undefined;
        if (Math.hypot(dx, dy) > 6) { dragged = true; pan.move(dx, dy); }
      });
      canvas.addEventListener('keydown', e => {
        const arrows: Record<string, [number, number]> = {ArrowUp:[0,60], ArrowDown:[0,-60], ArrowLeft:[60,0], ArrowRight:[-60,0]};
        if (Object.hasOwn(arrows, e.key)) { e.preventDefault(); pan.move(...arrows[e.key]); }
      });
    }
    if (scene.zoomBy) canvas.addEventListener('wheel', ev => {
      if (!ev.ctrlKey && !ev.metaKey) return;
      ev.preventDefault();
      scene.zoomBy!(ev.deltaY < 0 ? 1.25 : .8,ev.offsetX-width/2,ev.offsetY-height/2);
    }, {passive:false});
    canvas.addEventListener('click', ev => {
      if (dragged) return;
      const rect = canvas.getBoundingClientRect();
      const x = ((ev.clientX - rect.left) / Math.max(1, rect.width)) * width;
      const y = ((ev.clientY - rect.top) / Math.max(1, rect.height)) * height;
      if (scene.pick && initial) {
        const lat = Math.round((midY - (y - height / 2) / scale) / dy);
        const lon = Math.round((midX + (x - width / 2) / scale) / dx);
        if (Math.abs(lat) <= 900000000 && Math.abs(lon) <= 1800000000) scene.pick(lat, lon);
        return;
      }
      const nearest = this.hitBoxes.reduce((best,b) => {
        const d = Math.hypot(b.x-x,b.y-y);
        return d <= best.d ? { d, id:b.tripId } : best;
      },{ d:20,id:'' });
      if (nearest.id) { onSelectTrip(nearest.id); return; }
      for (const zone of zones) if (ctx!.isPointInPath(zone.path,x*ratio,y*ratio)) {
        scene.onFence?.(zone.shape); return;
      }
    });

    const note = textEl(doc, 'p', scene.markers.length ? `${scene.markers.length} viagem(ns) no mapa.` : scene.trackParts.length ? 'Trajeto da viagem consultada.' : 'Nenhuma viagem com posição no momento.');
    note.className = 'field-help';
    if (!initial) { container.replaceChildren(note); return; }
    note.className = 'ops-attribution';
    note.textContent = '© OpenStreetMap contributors · ODbL 1.0 · openstreetmap.org/copyright';
    const hadFocus = container.contains(doc.activeElement);
    container.replaceChildren(canvas, note);
    if (hadFocus) canvas.focus({ preventScroll: true });
  }

  clear(container: HTMLElement): void {
    this.hitBoxes.length = 0;
    this.backdrops = new WeakMap();
    container.replaceChildren();
  }
}
