import type { OperationsController } from './operations.js';
import type { PanelMapScene, MapGeofenceShape } from './mapport.js';
import { streetLayer } from './streets.js';
import { distance, moment, speed } from './format.js';

const signal = {CURRENT:'Atualizada', STALE:'Defasada', NO_SIGNAL:'Sem sinal'};
export function mapDeck(doc: Document, browser: Window, controller: OperationsController,
                        board:HTMLElement, host:HTMLElement, layer:HTMLElement, redraw:()=>void,
                        resetPosition:()=>void, focusFence:(g:MapGeofenceShape)=>void) {
  function node<K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, text='', id='') {
    const n = doc.createElement(tag); if (id) n.id='ops-'+id; n.textContent=text; parent.append(n); return n;
  }
  function action(parent:HTMLElement,id:string,name:string,run:()=>void) {
    const n=node(parent,'button',name,id); n.type='button'; n.className='button-quiet'; n.onclick=run; return n;
  }
  const map=host.parentElement!;
  const bar=node(map,'div'); bar.className='ops-layers'; host.before(bar);
  let roads=true, fences=true, route=true, wide=false, following=false, chosenFence='';
  let playing=0, selected='', owner=controller.state.authority;
  const streets=action(bar,'streets','Ruas',()=>{
    roads= !sourceReady() || !roads;
    if (roads && !sourceReady()) { layer.setAttribute('open',''); input.focus(); }
    redraw();
  });
  const path=action(bar,'path','Trajeto',()=>{route=!route;stop();redraw();});
  const zones=action(bar,'zones','Cercas',()=>{fences=!fences;chosenFence='';redraw();});
  const follow=action(bar,'follow','Seguir veículo',()=>{
    resetPosition(); following=!following; stop();
    if (following) latestFix(); else redraw();
  });
  const expand=action(bar,'expand','Ampliar mapa',()=>{
    wide=!wide; redraw();
    if (wide) bar.scrollIntoView({block:'start'});
  });
  const card=node(map,'div','','live-card'), mode=node(card,'strong','','mode'), details=node(card,'span');
  host.after(card);
  const controls=node(map,'div','','playback'); card.after(controls);
  const play=action(controls,'play','Reproduzir',()=>{
    if (playing) { stop(); redraw(); return; }
    const state=controller.state;
    if (!state.replay || state.replay.points.length<2) return;
    route=true; following=false; resetPosition();
    playing=browser.setInterval(tick,650);
    controller.setReplayCursor(state.replayCursorIndex >= state.replay.points.length-1 ? 0 : state.replayCursorIndex);
  });
  const slider=node(controls,'input','','scrub');
  slider.type='range'; slider.min='0';
  const sliderLabel=node(controls,'label','Percorrer as posições registradas no mapa');
  sliderLabel.htmlFor=slider.id; sliderLabel.className='sr-only';
  slider.oninput=()=>{ stop(); following=false; controller.setReplayCursor(slider.valueAsNumber); };
  const latest=action(controls,'latest','Ao vivo',latestFix);
  function stop() { browser.clearInterval(playing); playing=0; }
  function latestFix() {
    stop(); const state=controller.state;
    if (state.replay?.points.length) controller.setReplayCursor(state.replay.points.length-1,false); else redraw();
  }
  function tick() {
    const state=controller.state;
    const end=(state.replay?.points.length ?? 0)-1;
    if (!playing || doc.hidden || !host.getClientRects().length || state.selectedTripId!==selected ||
        state.viewMode!=='MAP' || state.replayCursorIndex>=end || state.phase!=='ready') {stop();redraw();return;}
    const next = state.replayCursorIndex+1;
    if (next===end) stop();
    controller.setReplayCursor(next);
  }
  doc.addEventListener('visibilitychange',()=>{if (doc.hidden && playing) {stop();redraw();}});
  const original=doc.getElementById('ops-replay-cursor')!;
  original.addEventListener('input',()=>{stop();following=false;});
  const zone=node(map,'div','','zone-card'), zoneLabel=node(zone,'span');
  card.before(zone);
  const inspect=action(zone,'inspect','Enquadrar cerca',()=>{
    const g=controller.state.geofences.find(g=>g.id===chosenFence); if (g) focusFence(g);
  });
  action(zone,'dismiss-zone','Fechar',()=>{chosenFence='';redraw();});
  const notice=node(map,'span','','street-status'); notice.setAttribute('role','status');
  const footer=node(map,'div'); footer.className='ops-key'; controls.after(footer); footer.append(notice);
  node(footer,'span','Trajeto registrado').className='ops-line';
  node(footer,'span','Aproximado').className='ops-line ops-dash';
  const keyZone=node(footer,'span','Cerca virtual'); keyZone.className='ops-line ops-ring';
  const title=layer.querySelector('summary')!; title.textContent='Ruas e áreas da empresa';
  const pack=node(layer,'div'); title.after(pack);
  node(pack,'p','As ruas carregam automaticamente. Para usar outra região, abra um arquivo local (.abmap). Ele fica apenas nesta página.','street-hint');
  const input=node(node(pack,'label','Pacote de ruas'),'input','','street-file');
  input.type='file'; input.accept='.abmap';
  const remove=action(pack,'street-remove','Voltar às ruas automáticas',()=>{}); remove.hidden=true;
  const sourceReady=()=>!remove.hidden || !!doc.querySelector('meta[name="company-streets"]');
  const source=streetLayer(doc,input,notice,redraw,remove);
  const reload=action(pack,'street-reload','Recarregar ruas automáticas',()=>{ roads=true;source.reset();redraw(); });
  const hint=node(map,'p','Toque no mapa para marcar o centro da cerca.'); hint.className='ops-pick-hint'; host.before(hint);
  input.addEventListener('change',()=>{roads=true;redraw();});
  node(layer,'p','Arraste ou use as setas para mover. Ctrl + rolagem ajusta o zoom. A escala é aproximada. A localização pelo app corresponde ao celular. O histórico avança por coletas, sem estimar a posição entre elas.').className='field-help';
  function reset() {
    stop();source.reset();chosenFence=selected='';following=wide=false;roads=fences=route=true;
  }
  return {
    disengage() {following=false;},
    review() { stop();following=false;route=true; },
    showZone() {following=false;fences=true;},
    draw(scene:PanelMapScene, hasContent:boolean) {
      const s=controller.state;
      if (s.authority!==owner || s.phase==='closed' || s.phase==='failed') { reset(); owner=s.authority; }
      if (selected!==s.selectedTripId) {
        selected=s.selectedTripId; stop();following=false;route=true;chosenFence='';
      }
      if (s.viewMode!=='MAP' || !s.replay) stop();
      board.classList.toggle('ops-expanded',wide && s.viewMode==='MAP');
      scene.expanded=wide;
      expand.textContent=wide?'Reduzir':'Ampliar';
      const current=scene.markers.find(m=>m.tripId===selected);
      const pts=s.replay?.points, point=pts?.[s.replayCursorIndex];
      const history=!!point && (!current || s.reviewing===true || !!playing);
      if (history) following=false;
      if (current?.latE7!=null && current.lonE7!=null && following) {
        scene.focus={latE7:current.latE7,lonE7:current.lonE7};
      }
      const visible=hasContent && s.viewMode==='MAP';
      bar.hidden=footer.hidden=!visible;
      hint.hidden=!visible || !scene.pick;
      hint.textContent=scene.pickHint??'Toque no mapa para marcar o centro da cerca.';
      zones.hidden=keyZone.hidden=!s.authority?.permissions?.includes('gps.geofence.manage');
      path.hidden=!s.replay || !scene.trackParts.length;
      follow.hidden=!current || current.latE7==null;
      follow.textContent=following?'Ver percurso':'Seguir';
      if (scene.pick || scene.draft) fences=true;
      for (const [control,active] of [[zones,fences],[path,route],[streets,roads&&sourceReady()],[follow,following],[expand,wide]] as const) {
        control.setAttribute('aria-pressed',String(active));
      }
      if (visible && roads) scene.streets=source;
      notice.hidden=!roads;
      reload.hidden=!remove.hidden;
      if (!fences) scene.geofences=[];
      if (!route) {scene.trackParts=[];scene.cursorPoint=null;}
      scene.history=route && history;
      if (scene.history) scene.playedPoints=s.replayCursorIndex+1;
      scene.onFence=g=>{chosenFence=g.id;redraw();};
      const g=scene.geofences.find(v=>v.id===chosenFence);
      zone.hidden=!visible || !g;
      zoneLabel.textContent=g ? [g.name,g.enabled?'Ativa':'Pausada',g.radiusM ? 'Raio '+distance(g.radiusM):'Polígono',
        g.onEnter?'Entrada':'',g.onExit?'Saída':'',g.dwell ? 'Permanência '+g.dwell/60+' min':''].filter(Boolean).join(' · ') : '';
      inspect.disabled=!g;
      controls.hidden=!visible || !route || !pts || pts.length<2 || !scene.cursorPoint;
      slider.max=String(Math.max(0,(pts?.length??0)-1)); slider.value=String(s.replayCursorIndex);
      slider.setAttribute('aria-valuetext',point?moment(point.collectedAt):'');
      play.textContent=playing?'Pausar':'Reproduzir';
      latest.textContent=current?'Ao vivo':'Fim do trajeto';
      card.hidden=!visible || !current && !(point && route);
      const recorded=route && history && point;
      const fresh=!!current && current.freshness==='CURRENT' && !current.statusNote;
      mode.textContent=recorded ? 'Reprodução' : current ? fresh?'Ao vivo':signal[current.freshness] : '';
      mode.dataset.phase=recorded?'history':fresh?'current':'old';
      details.textContent=recorded ? [current?.label, moment(recorded.collectedAt), recorded.coarse?'Aproximada':'± '+distance(recorded.accuracyM),
        recorded.speedCmS!=null?speed(recorded.speedCmS):'', (s.replayCursorIndex+1)+' de '+pts!.length].filter(Boolean).join(' · ') :
        current ? [current.label,current.speedCmS!=null?speed(current.speedCmS):'',current.source==='VEHICLE_GPS'?'GPS veicular':current.source==='PHONE'?'App':'',
        current.statusNote,current.collectedAt?moment(current.collectedAt):'Sem coleta',current.coarse?'Aproximada':current.accuracyM!=null?'± '+distance(current.accuracyM):'',
        current.lastCommunicationAt?'Comunicação '+moment(current.lastCommunicationAt):''].filter(Boolean).join(' · ') : '';
    },
  };
}
