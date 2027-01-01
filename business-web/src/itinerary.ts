import { type OperationsController, type RouteWaypoint, type Options, validStops } from './operations.js';
import { mapControls, pointsEditor, readPair, setPair, waypoint, type Pick } from './mappoints.js';
import { isUuid } from './model.js';
import { deliveryEditor } from './deliveryeditor.js';
import { distance } from './format.js';
import type { Point } from './fieldops.js';

export function routeBuilder(doc:Document, browser:Window, controller:OperationsController, pick:Pick, redraw:()=>void) {
  const {make,button}=mapControls(doc);
  const section=doc.getElementById('ops-route-plan') as HTMLDetailsElement;
  const form=doc.getElementById('ops-route-form') as HTMLFormElement;
  const input=(id:string)=>doc.getElementById('ops-route-'+id) as HTMLInputElement;
  const [owner,origin,olat,olon,dest,dlat,dlon,metres,revision]=['owner','origin','olat','olon','dest','dlat','dlon','distance','revision'].map(input);
  const kind=doc.getElementById('ops-route-kind') as HTMLSelectElement;
  const submit=form.querySelector<HTMLButtonElement>('button[type=submit]')!;
  const actions=make(form,'div','','state-actions'), message=make(form,'p','','field-help');
  message.setAttribute('role','status');
  const first=form.querySelector('.field-grid')!, identity=make(form,'div','','field-grid');
  identity.append(kind.parentElement!,owner.parentElement!); first.before(identity,actions,message);
  const routeOptions=make(form,'fieldset','','state-actions');
  make(routeOptions,'legend','Preferências para o cálculo no app');
  function check(label:string) {
    const wrap=make(routeOptions,'label','','check-label'), n=make(wrap,'input');n.type='checkbox';wrap.append(label);return n;
  }
  const choices={avoid_toll:check('Evitar pedágios'),avoid_motorway:check('Evitar rodovias'),
    avoid_ferry:check('Evitar balsas'),avoid_unpaved:check('Evitar vias sem pavimento')};
  const heavy=check('Veículo pesado');
  make(form,'p','O app navega com perfil de carro. Para veículo pesado, confira as restrições de cada trecho antes de enviar.','field-help');
  const stops=pointsEditor(doc,form,'stop',pick,redraw);
  const end=make(form,'div','','field-grid');
  end.append(dest.parentElement!,dlat.parentElement!,dlon.parentElement!,metres.parentElement!,revision.parentElement!);
  first.after(stops.box,end);
  origin.maxLength=dest.maxLength=160;metres.max='100000000';
  const notGiven=metres.placeholder;
  const pins=make(form,'div','','state-actions');
  first.after(pins);
  let original:RouteWaypoint[]=[], savedKey='', selection=0, dirty=false, hadEngineDistance=false;
  const key=()=>kind.value+'/'+owner.value.trim();
  const selected=button(actions,'Usar viagem selecionada',()=>{
    if (!controller.state.selectedTripId || !mayReplace()) return;
    if (key()!=='TRIP/'+controller.state.selectedTripId) { clear(); redraw(); }
    kind.value='TRIP'; owner.value=controller.state.selectedTripId; void load();
  },'route-selected');
  const read=button(actions,'Carregar roteiro',()=>{if(mayReplace()) void load();},'route-read');
  function mayReplace() { return !dirty || browser.confirm('Substituir as alterações deste roteiro pelos dados do servidor?'); }
  function choose(text:string,lat:HTMLInputElement,lon:HTMLInputElement,name:HTMLInputElement) {
    button(pins,text,()=>pick(text+'.',p=>{ setPair(lat,lon,p);dirty=true;redraw();name.focus(); }));
  }
  choose('Marcar origem',olat,olon,origin);
  choose('Marcar destino',dlat,dlon,dest);
  function clear() {
    selection++;original=[];savedKey='';dirty=false;hadEngineDistance=false;form.reset();stops.clear();delivery.load([]);
    message.textContent='Informe o vínculo ou use uma viagem selecionada no mapa.';
  }
  function populate() {
    const plan=controller.state.routePlan;
    savedKey=key();dirty=false;
    // The analysis pane can read a different route while this editor stays open.
    hadEngineDistance=plan?.plannedDistanceSource==='ENGINE';
    original=plan?.waypoints??[];
    const start=original[0], finish=original.at(-1);
    for (const el of [origin,olat,olon,dest,dlat,dlon]) el.value='';
    if(start && finish) {
      origin.value=start.label;dest.value=finish.label;
      setPair(olat,olon,{latE7:start.lat_e7,lonE7:start.lon_e7});
      setPair(dlat,dlon,{latE7:finish.lat_e7,lonE7:finish.lon_e7});
    }
    stops.load(original.slice(1,-1));
    for (const k of Object.keys(choices) as (keyof Options)[]) choices[k].checked=!!plan?.options[k];
    heavy.checked=!!plan?.heavyAssetNotice;delivery.load(original);
    revision.value=plan?String(plan.revision):'';
    metres.value=plan?.plannedDistanceSource==='MANUAL'?String(plan.plannedDistanceM):'';
    message.textContent=controller.state.message+(plan && hadEngineDistance ?
      ' Distância calculada no app: '+distance(plan.plannedDistanceM)+'. Para revisar, informe uma distância manual ou confirme a remoção da estimativa.':'');
    redraw();
  }
  function linked() {
    if (isUuid(owner.value.trim())) return true;
    message.textContent='Informe o ID da missão ou viagem ou escolha um veículo no mapa.';owner.focus(); return false;
  }
  async function load() {
    if (!linked()) return;
    const expected=++selection;
    message.textContent='Carregando roteiro…';
    const ok=await controller.loadItinerary(kind.value==='MISSION'?'MISSION':'TRIP',owner.value.trim());
    if (selection!==expected) return;
    if (ok) populate(); else message.textContent=controller.state.message;
  }
  const middle=()=>stops.stops().filter((p):p is RouteWaypoint=>!!p);
  function draft(){
    const a=readPair(olat,olon), b=readPair(dlat,dlon),via=middle();
    if(!a||!b||stops.points().length!==via.length)return [];
    return [waypoint(1,origin.value,a,original[0]),...via,waypoint(via.length+2,dest.value,b,original.at(-1))];
  }
  const delivery=deliveryEditor(doc,browser,form,heavy,draft,text=>{message.textContent=text;});
  function pinsForMap() {
    if (!section.open || section.hidden) return [];
    const points=[readPair(olat,olon),...stops.points(),readPair(dlat,dlon)];
    return points.flatMap((p,i)=>p?[{...p,label:String(i+1)}]:[]);
  }
  const frame=button(pins,'Ver roteiro no mapa',()=>{
    const points=pinsForMap();if (!points.length) {message.textContent='Informe as coordenadas dos pontos para visualizar.';return;}
    show(points);
  },'route-frame');
  let show:(points:Point[])=>void=()=>{};
  form.append(submit);
  form.addEventListener('input',ev=>{
    if (ev.target===owner || ev.target===kind) {
      if (savedKey && savedKey===key()) return;
      if (savedKey) {
        const id=owner.value, type=kind.value;
        clear();owner.value=id;kind.value=type;
      }
      selection++;revision.value='';savedKey='';original=[];
    }
    else dirty=true;
    redraw();
  });
  stops.box.addEventListener('click',()=>{dirty=true;});
  section.ontoggle=redraw;
  form.onsubmit=async event=>{
    event.preventDefault();
    const a=readPair(olat,olon), b=readPair(dlat,dlon);
    if (!linked() || !a || !b) return;
    const via=middle();
    const waypoints=[waypoint(1,origin.value,a,original[0]),...via,waypoint(via.length+2,dest.value,b,original.at(-1))];
    if(stops.points().length===via.length && !delivery.apply(waypoints))return;
    if (stops.points().length!==via.length || !validStops(waypoints)) {
      message.textContent='Confira os nomes e as coordenadas. Para repetir um endereço, use referências de entrega distintas.';return;
    }
    if (savedKey===key() && hadEngineDistance && !metres.value &&
        !browser.confirm('Salvar a nova revisão sem a distância calculada pelo app?')) return;
    const expected=++selection;
    const ok=await controller.saveItinerary(browser.crypto.randomUUID(),{
      ownerKind:kind.value==='MISSION'?'MISSION':'TRIP',ownerId:owner.value.trim(),waypoints,
      revision:revision.value?Number(revision.value):null,plannedDistanceM:metres.value?Number(metres.value):null,
      options:{avoid_toll:choices.avoid_toll.checked,avoid_motorway:choices.avoid_motorway.checked,
        avoid_ferry:choices.avoid_ferry.checked,avoid_unpaved:choices.avoid_unpaved.checked},heavyAssetNotice:heavy.checked,
    });
    if (selection!==expected) return;
    if (ok) populate();else message.textContent=controller.state.message;
  };
  return {clear,pinsForMap,
    update(onFrame:(points:Point[])=>void){
      show=onFrame;
      const s=controller.state;
      selected.hidden=!s.selectedTripId;
      // A distance of the app is told below the field, so the field does not say that none was given.
      metres.placeholder=hadEngineDistance?'':notGiven;
      for(const el of [selected,read,submit,frame]) el.disabled=s.phase==='loading';
      form.inert=s.phase==='loading';
    },
  };
}
