import { above, dispatch, episodes, occupancy, progress, type Point } from './fieldops.js';
import { mapControls, readPair, setPair, type Pick } from './mappoints.js';
import { type LiveItem, type OperationsController } from './operations.js';
import { counted, distance, duration, moment, speed } from './format.js';
import { deliveryBoard,assessLeg } from './delivery.js';
import { may } from './model.js';

interface Actions {
  pick:Pick;
  select:(trip:string)=>void;
  review:(index:number)=>void;
  redraw:()=>void;
  center:(p:Point)=>void;
}
export function dispatchDesk(doc:Document, before:HTMLElement, controller:OperationsController, actions:Actions) {
  const {make,coordinate,field,button}=mapControls(doc);
  const section=doc.createElement('details');
  before.before(section);section.className='ops-desk';section.id='ops-desk';
  make(section,'summary','Despacho e análise de viagens');
  const mapControlsRow=make(section,'div','','field-grid');
  const wrap=make(mapControlsRow,'div'), label=make(wrap,'label','Consulta'), mode=make(wrap,'select');
  label.htmlFor=mode.id='ops-analysis';
  const types={near:'Atendimento mais próximo',yard:'Ocupação de pátio',speed:'Velocidade acima da referência',
    stop:'Paradas observadas',visits:'Passagens pelo roteiro'};
  for (const [key,name] of Object.entries(types)) make(mode,'option',name).value=key;
  const lat=coordinate(mapControlsRow,'Latitude da ocorrência','call-lat',90);
  const lon=coordinate(mapControlsRow,'Longitude da ocorrência','call-lon',180);
  const zone=make(mapControlsRow,'div'), zoneName=make(zone,'label','Cerca ativa'), area=make(zone,'select');
  zoneName.htmlFor=area.id='ops-area';
  function amount(label:string,id:string,max:number,value='') {
    const n=field(mapControlsRow,label,id,'number');n.min='1';n.max=String(max);n.step='1';n.value=value;
    return n;
  }
  const threshold=amount('Referência da consulta (km/h)','speed-reference',360);
  const minutes=amount('Parada de pelo menos (min)','minimum',1440,'5');
  const radius=amount('Raio por parada (m)','pass-radius',50000,'100');
  const row=make(section,'div','','state-actions');
  const mark=button(row,'Marcar ocorrência no mapa',()=>actions.pick('Marque o local do atendimento.',p=>{
    setPair(lat,lon,p);update();actions.center(p);
  }),'call');
  const target=button(row,'Ver ocorrência',()=>{const p=readPair(lat,lon);if (p) actions.center(p);});
  const plan=button(row,'Carregar roteiro da viagem',async()=>{
    const id=controller.state.selectedTripId;
    if (!id) return;
    await controller.loadVisitPlan(id);
    update();
  },'visit-read');
  const help=make(section,'p','','field-help'), note=make(section,'p','','ops-result');
  note.setAttribute('role','status');
  const list=make(section,'ul','','ops-matches');
  const more=button(section,'Mostrar mais resultados',()=>{ limit+=10;update(); });
  let limit=10, allowed:string[]=[];
  function clear() {
    section.open=false;mode.value='near';lat.value=lon.value=threshold.value='';
    radius.value='100';minutes.value='5';area.replaceChildren();list.replaceChildren();
    help.textContent=note.textContent='';limit=10;
  }
  function update() {
    const s=controller.state, can=(name:string)=>s.authority?.permissions?.includes(name);
    const live=!!can('gps.location.read_live'), history=may(s.authority,'gps.track.read');
    const enabled=[live,live && !!can('gps.geofence.manage'),live || history,history,history && !!can('route.plan.manage')];
    allowed=Object.keys(types).filter((_,i)=>enabled[i]);
    section.hidden=!allowed.length || !s.confirmed && !s.replay;
    for (const opt of mode.options) opt.disabled=opt.hidden=!allowed.includes(opt.value);
    if (!allowed.includes(mode.value)) mode.value=allowed[0]??'';
    const choice=mode.value;
    const near=choice==='near', yards=choice==='yard', fast=choice==='speed', visits=choice==='visits';
    lat.parentElement!.hidden=lon.parentElement!.hidden=mark.hidden=target.hidden=!near;
    minutes.parentElement!.hidden=choice!=='stop';threshold.parentElement!.hidden=!fast;
    zone.hidden=!yards;radius.parentElement!.hidden=plan.hidden=!visits;
    plan.disabled=!s.selectedTripId || s.phase==='loading';
    const focused=doc.activeElement instanceof HTMLElement && list.contains(doc.activeElement) ? doc.activeElement.dataset.match : null;
    // The background poll also comes here. Writing the same result again would announce it again.
    const announce=(text:string)=>{if (note.textContent!==text) note.textContent=text;};
    list.replaceChildren();more.hidden=true;help.textContent='';
    if (section.hidden || !section.open) {announce('');return;}
    const count=(text:string)=>announce(text+(s.partial && (near || yards || fast)?' · Somente páginas carregadas.':''));
    const part=s.replay?.omittedCount?' · Viagem longa: parte das posições ficou fora desta análise.':'';
    let matches=0;
    function entry(title:string,info:string,go?:()=>void,key='') {
      if (matches++>=limit) {more.hidden=false;return;}
      const li=make(list,'li'), group=make(li,'div');
      make(group,'strong',title);make(group,'small',info);
      if (go) {
        const n=button(li,'Ver no mapa',go);n.setAttribute('aria-label','Ver no mapa · '+title);n.dataset.match=key;
        if (key && key===focused) n.focus({preventScroll:true});
      }
    }
    function vehicle(p:LiveItem,detail='') {
      entry([p.assetLabel || 'Viagem '+p.tripId.slice(-8),detail].filter(Boolean).join(' · '),
        [p.driverName,p.unitName,p.source==='VEHICLE_GPS'?'GPS veicular':p.source==='PHONE'?'App':'',
        'Atualizada',moment(p.collectedAt??''),'± '+distance(p.accuracyM),'Comunicação '+moment(p.lastCommunicationAt??'')].filter(Boolean).join(' · '),
        ()=>actions.select(p.tripId),p.tripId);
    }
    if (near) {
      const p=readPair(lat,lon);target.disabled=!p;
      help.textContent='Distância em linha reta até a ocorrência. Confira disponibilidade e acesso viário antes do despacho.';
      if (!p) {count('Marque o local no mapa ou preencha as duas coordenadas.');return;}
      const ranked=dispatch(s.liveItems,p);
      count(ranked.length+' com sinal preciso e atual · '+(s.liveItems.length-ranked.length)+' sem posição elegível');
      for(const r of ranked) vehicle(r.item,distance(r.metres));
    } else if (yards) {
      const zones=s.geofences.filter(g=>g.enabled), previous=area.value;
      if (zones.length!==area.length || zones.some((g,i)=>area.options[i].value!==g.id || area.options[i].textContent!==g.name)) {
        area.replaceChildren();for(const g of zones) make(area,'option',g.name).value=g.id;
        if(zones.some(g=>g.id===previous)) area.value=previous;
      }
      const fence=zones.find(g=>g.id===area.value);
      const result=fence && occupancy(fence,s.liveItems);
      help.textContent='Posições atuais na unidade da cerca. Sinal incerto ou precisão que alcança a borda fica sem confirmação. Os eventos oficiais continuam no servidor.';
      if (!result) {count('Nenhuma cerca ativa disponível para a consulta.');return;}
      count(result.inside.length+' dentro · '+result.outside+' fora · '+result.unknown+' sem confirmação');
      for (const item of result.inside) vehicle(item);
    } else if (visits) {
      help.textContent='Proximidade observada no trajeto do app. Não confirma entrega nem registra chegada. A viagem pode ter começado com outra revisão.';
      const itinerary=s.routePlan;
      if(!itinerary || !s.replay || !s.selectedTripId || (itinerary.ownerKind==='TRIP'?itinerary.ownerId:itinerary.inheritedBy)!==s.selectedTripId) {
        count(!s.replay?'Selecione uma viagem com histórico.':'Carregue o roteiro desta viagem. '+s.message);return;
      }
      if (!radius.value || !radius.validity.valid) {count('Use um raio entre 1 e 50.000 metros.');return;}
      const evidence=progress(itinerary.waypoints,s.replay,radius.valueAsNumber);
      const status={near:'Passagem na sequência',earlier:'Ponto anterior ou já usado',unknown:'Sem dados precisos',
        absent:'Sem registro no raio',uncertain:'Precisão inconclusiva'};
      const schedule=deliveryBoard(itinerary,s.replay.logbook);
      const now=s.liveItems.find(v=>v.tripId===s.selectedTripId);
      const position=!now?.collectedAt?'Sem posição ao vivo':now.freshness==='CURRENT'&&Date.now()-Date.parse(now.collectedAt)<60000?'Posição atual':'Posição defasada';
      help.textContent='Chegada manual e passagem por GPS são independentes. Previsão de atendimento pelas janelas, deslocamentos e registros da viagem. '+position+'.';
      if(schedule.unverified)help.textContent+=' Há registros no diário sem correspondência de data ou parada. Confira o horário da publicação e o do aparelho.';
      count((itinerary.inheritedBy?'Roteiro da missão · ':'')+'Revisão '+itinerary.revision+' · '+(schedule.ack?'Confirmada pelo motorista':'Sem confirmação desta revisão')+' · '+evidence.filter(v=>v.status==='near').length+' de '+counted(evidence.length,'ponto','pontos')+' na sequência'+part);
      for(const [i,v] of evidence.entries()) {
        const sample=s.replay.points[v.index];
        const p=itinerary.waypoints[i],d=p.delivery,visit=schedule.stops[i];
        const action=visit.action==='SKIP'?'Parada pulada':visit.action==='ARRIVAL'?'Chegada manual':'';
        const details=[action && action+' · '+moment(visit.at!),d && 'Janela de '+moment(d.window_start)+' a '+moment(d.window_end),
          visit.eta&&!action && 'Previsão '+moment(visit.eta),visit.insufficient && 'Sem previsão · falta o tempo de uma etapa anterior',visit.late && 'Após a janela',d&&d.service_minutes+' min de atendimento',
          i>0 && itinerary.heavyAssetNotice && assessLeg(itinerary.waypoints[0].truck,p.restriction),
          'GPS · '+status[v.status]+(sample?' · '+moment(sample.collectedAt):'')].filter(Boolean);
        entry((i+1)+'. '+p.label+(d?' · '+d.reference:''),details.join(' · '),
          sample?()=>actions.review(v.index):undefined,'point-'+i);
      }
    } else {
      help.textContent=fast?'Referência desta consulta. Não indica infração. O histórico usa velocidades registradas no app.':
        'Pontos precisos a até 50 m do início da parada, com velocidade informada de zero. Não indica motor ligado. Falhas e pausas dividem o intervalo.';
      const field=fast?threshold:minutes;
      if(!field.value || !field.validity.valid) {count(fast?'Informe uma referência entre 1 e 360 km/h.':'Informe de 1 a 1.440 minutos.');return;}
      let msg='';
      if (fast && live) {
        const rows=s.liveItems.filter(p=>above(p,threshold.valueAsNumber));
        msg=rows.length+' acima da referência agora. ';
        for (const item of rows) vehicle(item,speed(item.speedCmS));
      }
      const track=s.replay;
      if (!history) {count(msg);return;}
      if(!track) {count(msg+'Selecione uma viagem para revisar o histórico.');return;}
      if (!track.points.some(p=>!p.coarse && p.accuracyM<=50 && p.speedCmS!==null)) {count(msg+'Sem velocidades precisas no trajeto.');return;}
      const analysis=episodes(track,minutes.valueAsNumber*60,fast?threshold.valueAsNumber:null);
      const entries=fast?analysis.fast:analysis.stops;
      count(msg+(fast?counted(entries.length,'episódio','episódios')+' no trajeto':
        counted(entries.length,'parada','paradas')+' · '+duration(entries.reduce((sum,e)=>sum+e.seconds,0))+' observados')+part);
      for (const e of entries) {
        const start=moment(track.points[e.start].collectedAt);
        entry(fast?'Pico de '+speed(e.peak):'Parada de '+duration(e.seconds),
          start+(e.end===e.start?' · Coleta única':' até '+moment(track.points[e.end].collectedAt)),
          ()=>actions.review(e.start),'sample-'+start);
      }
    }
  }
  section.ontoggle=()=>{update();actions.redraw();};
  mapControlsRow.oninput=()=>{limit=10;update();actions.redraw();};
  return {clear, update, section, target:()=>section.open && !section.hidden && mode.value==='near'?readPair(lat,lon):undefined};
}
