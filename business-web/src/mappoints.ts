import { degreesToE7 } from './format.js';
import { validPoint, type Point } from './fieldops.js';
import type { RouteWaypoint } from './operations.js';

export interface Pick {
  (hint:string, done:(p:Point)=>void):void;
}
export function mapControls(doc:Document) {
  function make<K extends keyof HTMLElementTagNameMap>(parent:HTMLElement, tag:K, text='', style='') {
    const el=doc.createElement(tag); el.textContent=text; el.className=style; parent.append(el); return el;
  }
  function button(parent:HTMLElement, text:string, action:()=>void, id='') {
    const el=make(parent,'button',text,'button-quiet');
    el.type='button'; el.onclick=action; if (id) el.id='ops-'+id;
    return el;
  }
  function field(parent:HTMLElement,label:string,id:string,kind='text') {
    const wrap=make(parent,'div'), title=make(wrap,'label',label), input=make(wrap,'input');
    title.htmlFor=input.id='ops-'+id; input.type=kind; input.autocomplete='off'; return input;
  }
  function coordinate(parent:HTMLElement, label:string, id:string, limit:number) {
    const el=field(parent,label,id,'number'); el.step='any'; el.min=String(-limit); el.max=String(limit);return el;
  }
  return {make,button,field,coordinate};
}
export function readPair(lat:HTMLInputElement,lon:HTMLInputElement) {
  if (!lat.value || !lon.value || !lat.validity.valid || !lon.validity.valid) return;
  const p={latE7:degreesToE7(lat.value),lonE7:degreesToE7(lon.value)};
  return validPoint(p)?p:undefined;
}
export function setPair(lat:HTMLInputElement,lon:HTMLInputElement,p:Point) {
  lat.value=(p.latE7/1e7).toFixed(7); lon.value=(p.lonE7/1e7).toFixed(7);
}
export function waypoint(sequence:number, label:string, p:Point, previous?:RouteWaypoint):RouteWaypoint {
  const original=previous && previous.lat_e7===p.latE7 && previous.lon_e7===p.lonE7;
  return { ...(original ? previous : {source:'COORDINATES',note:previous?.note}),
    sequence,label:label.trim(),lat_e7:p.latE7,lon_e7:p.lonE7 };
}

// Edits keep the original fields alive so an incomplete keyboard entry is
// neither rounded nor lost when the map receives a new fix.
export function pointsEditor(doc:Document, host:HTMLElement, kind:'vertex'|'stop', pick:Pick, changed:()=>void) {
  const {make,button,field,coordinate}=mapControls(doc);
  const box=make(host,'div','','ops-points'), header=make(box,'div','','state-actions');
  const list=make(box,'ol','','ops-sequence');
  const vertex=kind==='vertex', title=vertex?'Vértice':'Parada';
  const count=make(header,'strong');
  let serial=0;
  type Row={li:HTMLLIElement;name?:HTMLInputElement;lat:HTMLInputElement;lon:HTMLInputElement;original?:RouteWaypoint;
    number:HTMLElement;up:HTMLButtonElement;down:HTMLButtonElement};
  const rows:Row[]=[];
  const add=button(header,vertex?'Adicionar vértice':'Adicionar parada',()=>append(undefined,true),kind+'-add');
  const mark=button(header,vertex?'Marcar vértice no mapa':'Marcar parada no mapa',()=>{
    pick(vertex?'Marque o próximo vértice da cerca.':'Marque a próxima parada do roteiro.',p=>{
      if (rows.length>=100 || box.hidden) return;
      const row=append(); setPair(row.lat,row.lon,p); changed();
      (row.name??mark).focus();
    });
  },kind+'-mark');
  function refresh() {
    count.textContent=rows.length+(vertex?' de 100 vértices':' de 100 paradas');
    add.disabled=mark.disabled=rows.length>=100;
    rows.forEach((r,i)=>{
      r.number.textContent=title+' '+(i+1);
      r.up.disabled=i===0; r.down.disabled=i===rows.length-1;
      for (const b of r.li.querySelectorAll('button')) b.setAttribute('aria-label',b.textContent+' · '+r.number.textContent);
    });
  }
  function append(original?:RouteWaypoint, focus=false) {
    const id=kind+'-'+(++serial);
    const li=make(list,'li'), number=make(li,'strong'), grid=make(li,'div','','field-grid');
    const name=vertex?undefined:field(grid,'Nome da parada',id+'-name');
    if (name) { name.maxLength=160;name.required=true;name.value=original?.label??''; }
    const lat=coordinate(grid,'Latitude',id+'-lat',90),lon=coordinate(grid,'Longitude',id+'-lon',180);
    lat.required=lon.required=true;
    if (original) setPair(lat,lon,{latE7:original.lat_e7,lonE7:original.lon_e7});
    const actions=make(li,'div','','state-actions');
    function move(dir:number) {
      const index=rows.indexOf(row);
      if (!rows[index+dir]) return;
      rows.splice(index,1);rows.splice(index+dir,0,row);
      list.replaceChildren(...rows.map(r=>r.li));refresh();(name??lat).focus();changed();
    }
    const up=button(actions,'Subir',()=>move(-1)), down=button(actions,'Descer',()=>move(1));
    const row:Row={li,name,lat,lon,number,original,up,down};
    const replace=button(actions,'Ajustar no mapa',()=>pick('Escolha a nova posição.',p=>{
      if (li.isConnected) {setPair(lat,lon,p);changed();replace.focus();}
    }));
    button(actions,'Remover',()=>{
      li.remove();rows.splice(rows.indexOf(row),1);refresh();add.focus();changed();
    });
    rows.push(row);refresh();
    if (focus) { (name??lat).focus(); changed(); }
    return row;
  }
  function clear(){rows.length=0;list.replaceChildren();refresh();}
  refresh();
  return {box,clear,
    set(points:Point[]){clear();for(const p of points) {const row=append();setPair(row.lat,row.lon,p);}},
    load(stops:RouteWaypoint[]){clear();for(const stop of stops) append(stop);},
    points(){return rows.map(r=>readPair(r.lat,r.lon));},
    stops(){return rows.map((r,i)=>{const p=readPair(r.lat,r.lon);return p && waypoint(i+2,r.name?.value??'',p,r.original);});},
  };
}
