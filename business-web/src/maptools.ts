import { validBoundary, type Point } from './fieldops.js';
import { pointsEditor, type Pick } from './mappoints.js';
import { dispatchDesk } from './dispatch.js';
import { routeBuilder } from './itinerary.js';
import { mapDeck } from './mapdeck.js';
import { maxBytes, readReference, type ReferenceShape } from './geolayer.js';
import { moment, degreesToE7 } from './format.js';
import { type MapGeofenceShape } from './mapport.js';
import { type OperationsController } from './operations.js';

const activity = { CURRENT: 'Atualizada', STALE: 'Defasada', NO_SIGNAL: 'Sem sinal' };
const fold = (s: string) => s.toLowerCase().normalize('NFD').replace(/\p{Mark}/gu, '');

export function mapTools(doc: Document, browser: Window, controller: OperationsController) {
  function find<T extends HTMLElement = HTMLElement>(key: string) { return doc.getElementById('ops-' + key) as T; }
  const host = find('map-host'), panel = find('panel'), geo = find<HTMLFormElement>('geofence-form');
  const input = (id: string) => find<HTMLInputElement>('fence-' + id);
  function make<K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, text = '', style = '') {
    const n = doc.createElement(tag); n.textContent = text; n.className = style; parent.append(n); return n;
  }
  function button(parent: HTMLElement, name: string, action: () => void, id = '') {
    const n = make(parent, 'button', name, 'button-quiet');
    n.type = 'button'; if (id) n.id = 'ops-' + id; n.onclick = action; return n;
  }
  const bar = make(panel, 'div', '', 'ops-overview'), main = make(panel, 'div', '', 'ops-board');
  host.before(bar, main);
  const options = make(bar, 'details', '', 'ops-filters'), summary = make(options, 'summary', 'Filtrar viagens');
  const compact = browser.matchMedia('(max-width: 720px)');
  function adapt() { options.open = !compact.matches; }
  adapt(); compact.addEventListener('change', adapt);
  const filters = make(options, 'div', '', 'field-grid');
  const search = make(make(filters, 'label', 'Veículo, motorista ou unidade'), 'input');
  search.id = 'ops-search'; search.type = 'search'; search.maxLength = 200; search.autocomplete = 'off';
  const status = make(make(filters, 'label', 'Sinal de localização'), 'select');
  status.id = 'ops-freshness';
  for (const [id, label] of Object.entries({ '': 'Todas as posições', ...activity })) make(status, 'option', label).value = id;
  const counts = make(bar, 'div', '', 'ops-stats'), stamp = make(bar, 'p', '', 'field-help');
  const map = make(main, 'div', '', 'ops-map'), tools = make(map, 'div', '', 'state-actions');
  map.append(host);
  const layer = make(map, 'details', '', 'ops-layer');
  make(layer, 'summary', 'Vias e áreas da empresa');
  make(layer, 'p', 'Abra um GeoJSON de linhas ou polígonos (WGS84, até 2 MB). O arquivo fica só nesta página.', 'field-help');
  const file = make(make(layer, 'label', 'Mapa de referência'), 'input');
  file.type = 'file'; file.id = 'ops-reference'; file.accept = '.geojson,.json';
  const notice = make(layer, 'p', '', 'field-help');
  notice.setAttribute('role', 'status');
  let reference: ReferenceShape[] = [], selection = 0;
  const clearLayer = button(layer, 'Remover referência', () => { forget(); drawMap(); });
  clearLayer.hidden = true;
  function forget() {
    ++selection; reference = []; file.value = notice.textContent = ''; clearLayer.hidden = true;
  }
  file.onchange = async () => {
    const local = file.files?.[0], request = ++selection;
    if (!local) return;
    file.value = '';
    try {
      if (local.size > maxBytes) throw new Error();
      const raw = await local.text();
      if (request !== selection) return;
      reference = readReference(raw);
      clearLayer.hidden = false;
      notice.textContent = 'Referências no mapa ' + reference.length + ' · Somente neste navegador';
      drawMap();
    } catch {
      if (request === selection) notice.textContent = 'Não foi possível abrir. Confira o formato, até 1.000 linhas ou áreas e 25.000 pontos.';
    }
  };
  const select = make(main, 'div', '', 'ops-side'), info = make(select, 'h3'), list = make(select, 'ul', '', 'ops-fleet');
  list.setAttribute('aria-label', 'Viagens monitoradas');
  const more = button(bar, 'Carregar mais viagens', () => void controller.more(), 'more');
  select.prepend(options);
  select.append(more);
  const formTools = make(geo, 'div', '', 'state-actions');
  geo.querySelector('button')!.before(formTools);
  function check(label: string) {
    const n = make(formTools, 'label', label, 'check-label'), box = doc.createElement('input');
    box.type = 'checkbox'; box.defaultChecked = true; n.prepend(box); return box;
  }
  const foldout = geo.closest('details')!, legend = foldout.querySelector('summary')!;
  const submit = geo.querySelector<HTMLButtonElement>('button[type=submit]')!;
  let editing: MapGeofenceShape | undefined;
  const cancel = button(formTools, 'Cancelar edição', () => { resetForm(); draw(); legend.focus(); });
  cancel.hidden = true;
  function resetForm() {
    editing = undefined; picking = false; pending=undefined; vertices.clear(); shape.disabled=false;
    geo.reset(); geometry(); dwell.setCustomValidity(''); foldout.open = false;
    cancel.hidden = true; legend.textContent = 'Nova cerca'; submit.textContent = 'Criar cerca';
  }
  const enter = check('Avisar na entrada'), leave = check('Avisar na saída');
  const dwell = make(make(formTools, 'label', 'Permanência em minutos (0 desativa)'), 'input');
  dwell.type = 'number'; dwell.min = '0'; dwell.max = '1440'; dwell.step = 'any'; dwell.defaultValue = '0'; dwell.id = 'ops-dwell';
  let zoom = 1, picking = false, focus: { latE7: number; lonE7: number } | undefined;
  let owner = controller.state.authority;
  const pan = { x: 0, y: 0, move(dx: number, dy: number) { deck.disengage(); pan.x += dx; pan.y += dy; drawMap(); } };
  function resetPosition() { pan.x = pan.y = 0; focus = undefined; zoom = 1; }
  function magnify(amount: number, x=0, y=0) {
    const next = Math.min(64,Math.max(.008,zoom*amount));
    pan.x = (pan.x-x)*next/zoom+x; pan.y = (pan.y-y)*next/zoom+y;
    zoom = next; drawMap();
  }
  const minus = button(tools, 'Afastar', () => { magnify(.5); }, 'zoom-out');
  const plus = button(tools, 'Aproximar', () => { magnify(2); }, 'zoom-in');
  button(tools, 'Ver frota', () => { resetPosition(); status.value = search.value = ''; controller.unfollow(); }, 'fit');
  let pending:{hint:string; done:(p:Point)=>void}|undefined;
  const arm:Pick=(hint,done)=>{
    if (controller.state.viewMode==='LIST') controller.toggleViewMode();
    pending={hint,done};picking=false;deck.disengage();drawMap();
    host.scrollIntoView({block:'center'}); cancelPick.focus({preventScroll:true});
  };
  const pick = button(tools, 'Nova cerca', () => {
    if (shape.value==='POLYGON' && foldout.open) { find('vertex-mark').click();return; }
    pending=undefined;picking = !picking; drawMap();
  }, 'pick');
  const deck = mapDeck(doc,browser,controller,main,host,layer,drawMap,resetPosition,focusFence);
  const zoomPad = make(map,'div','','ops-zoom');
  for (const [b,label] of [[plus,'+'],[minus,'−']] as const) {
    b.title=b.textContent!; b.setAttribute('aria-label',b.title); b.textContent=label; zoomPad.append(b);
  }
  const layerBar = map.querySelector<HTMLElement>('.ops-layers')!;
  layerBar.append(find('fit'),pick);
  const cancelPick=button(layerBar,'Cancelar marcação',()=>{pending=undefined;drawMap();},'pick-cancel');
  const desk=dispatchDesk(doc,find('alerts'),controller,{
    pick:arm,select:id=>{status.value=search.value='';follow(id);host.scrollIntoView({block:'center'});},
    review:index=>{
      const p=controller.state.replay?.points[index];if(!p) return;
      if (controller.state.viewMode==='LIST') controller.toggleViewMode();
      deck.review();resetPosition();focus=p;controller.setReplayCursor(index);host.scrollIntoView({block:'center'});
    },
    center:p=>{deck.disengage();resetPosition();focus=p;drawMap();host.scrollIntoView({block:'center'});},redraw:drawMap
  });
  const builder=routeBuilder(doc,browser,controller,arm,drawMap);
  const analysis=button(layerBar,'Analisar',()=>{
    desk.section.open=true;desk.update();desk.section.scrollIntoView({block:'center'});find('analysis').focus({preventScroll:true});
  },'analyze');
  const shapeWrap=make(geo,'div'), shapeLabel=make(shapeWrap,'label','Formato da cerca'), shape=make(shapeWrap,'select');
  shapeLabel.htmlFor=shape.id='ops-fence-kind';
  make(shape,'option','Circular').value='CIRCLE';make(shape,'option','Poligonal').value='POLYGON';
  geo.querySelector('.field-grid')!.prepend(shapeWrap);
  const vertices=pointsEditor(doc,geo,'vertex',arm,()=>{geometry();drawMap();});
  formTools.before(vertices.box);
  const boundary=make(vertices.box,'p','','field-help');boundary.setAttribute('role','status');
  function polygon() {
    const points=vertices.points();
    return points.every((p):p is Point=>!!p) && validBoundary(points)?points:undefined;
  }
  function geometry() {
    const poly=shape.value==='POLYGON';
    vertices.box.hidden=!poly;
    for(const id of ['lat','lon','radius']) input(id).parentElement!.hidden=input(id).disabled=poly;
    if (poly) boundary.textContent=polygon()?'Contorno válido. Confira a prévia no mapa.':
      'Marque de 3 a 100 vértices em ordem, sem cruzamentos nem repetições.';
    submit.disabled=poly && !polygon();
    preview.disabled=!draft();
  }
  shape.onchange=()=>{pending=undefined;picking=false;geometry();drawMap();};
  tools.remove();
  const preview = button(formTools, 'Ver no mapa', () => {
    const shape = draft();
    if (!shape) { geo.reportValidity(); return; }
    focusFence(shape);
  });
  geometry();
  const filter = () => controller.state.liveItems.filter(v => (!status.value || status.value === v.freshness) &&
    fold([v.driverName, v.unitName, v.assetLabel].join(' ')).includes(fold(search.value.trim())));
  function draft(): MapGeofenceShape | undefined {
    if (shape.value==='POLYGON' && foldout.open) {
      const points=polygon();
      if (!points) return;
      return {id:'',kind:'POLYGON',name:input('name').value||'Prévia',centerLatE7:null,
        centerLonE7:null,radiusM:null,vertices:points,enabled:true};
    }
    if (!geo.closest('details')?.open || !input('lat').value || !input('lon').value ||
      !['lat','lon','radius'].every(k => input(k).validity.valid && input(k).value)) return;
    return { id: '', kind: 'CIRCLE', name: input('name').value || 'Prévia', centerLatE7: degreesToE7(input('lat').value),
      centerLonE7: degreesToE7(input('lon').value), radiusM: Number(input('radius').value), vertices: [], enabled: true };
  }
  function focusFence(g: MapGeofenceShape) {
    if (controller.state.viewMode === 'LIST') controller.toggleViewMode();
    resetPosition();
    deck.showZone();
    let radius = g.radiusM;
    if (g.centerLatE7 !== null && g.centerLonE7 !== null) {
      focus = {latE7:g.centerLatE7,lonE7:g.centerLonE7};
    } else if (g.vertices.length) {
      const lat = g.vertices.map(v=>v.latE7), lon = g.vertices.map(v=>v.lonE7);
      const south=Math.min(...lat), north=Math.max(...lat), west=Math.min(...lon), east=Math.max(...lon);
      focus = {latE7:(north+south)/2,lonE7:(west+east)/2};
      radius = Math.max(north-south,(east-west)*Math.cos(focus.latE7*Math.PI/1.8e9))*111195/2e7;
    }
    zoom = radius ? Math.max(.008, Math.min(10, 700 / radius)) : 1;
    drawMap(); pick.focus();
  }
  function follow(id: string) {
    const item = controller.state.liveItems.find(v => v.tripId === id);
    if (!item || controller.state.phase === 'loading') return;
    if (controller.state.viewMode === 'LIST') controller.toggleViewMode();
    resetPosition();
    if (compact.matches) { options.open = false; host.scrollIntoView({block:'center'}); }
    void controller.openReplay(id);
  }
  function drawMap() {
    const state = controller.state, scene = controller.scene();
    const ids = new Set(filter().map(v => v.tripId));
    scene.markers = scene.markers.filter(v => ids.has(v.tripId));
    const selected = scene.markers.find(m => m.tripId === state.selectedTripId);
    if (selected && state.viewMode === 'MAP' && !focus) {
      // Keep neighbours in view without including them in the camera bounds.
      scene.markers = [...scene.markers.filter(m=>m!==selected),selected];
      if (!scene.trackParts.length && selected.latE7 !== null && selected.lonE7 !== null) {
        scene.focus = { latE7: selected.latE7, lonE7: selected.lonE7 };
      }
    }
    if (focus) scene.focus = focus;
    scene.zoom = zoom;
    scene.pan = pan;
    scene.zoomBy = magnify;
    scene.reference = reference;
    scene.draft = draft();
    scene.pins=builder.pinsForMap();
    if (foldout.open && !vertices.box.hidden) {
      for(const [i,p] of vertices.points().entries()) if (p) scene.pins.push({...p,label:'V'+(i+1)});
    }
    const target=desk.target();
    if (target) scene.pins.push({...target,label:'+'});
    if (pending) {
      scene.pickHint=pending.hint;
      const request=pending;
      scene.pick=(latE7,lonE7)=>{
        if (pending!==request) return;
        pending=undefined;request.done({latE7,lonE7});drawMap();
      };
    }
    cancelPick.hidden=!pending;
    analysis.hidden=desk.section.hidden || !!pending;
    if (picking) scene.pick = (lat, lon) => {
      input('lat').value = (lat / 1e7).toFixed(7); input('lon').value = (lon / 1e7).toFixed(7);
      picking = false; geo.closest('details')!.open = true; drawMap(); input('name').focus();
    };
    // Local editing may use the map without requesting or confirming live positions.
    const hasContent = !!(state.confirmed || state.replay || scene.draft || scene.pick || scene.pins.length);
    deck.draw(scene, hasContent);
    zoomPad.hidden = state.viewMode!=='MAP' || !hasContent;
    minus.disabled = zoom <= .008; plus.disabled = zoom >= 64;
    pick.hidden = !!pending || !state.authority?.permissions?.includes('gps.geofence.manage') ||
      (!scene.markers.some(v => v.latE7 !== null) && !scene.geofences.length && !scene.trackParts.length && !scene.draft && !reference.length && !scene.streets?.center());
    pick.setAttribute('aria-pressed', String(picking));
    pick.textContent = foldout.open && shape.value==='POLYGON' ? 'Marcar vértice' : picking ? 'Cancelar marcação' : editing ? 'Mover centro' : 'Nova cerca';
    if (picking) pick.title = 'Toque no mapa para marcar o centro da cerca';
    else pick.title = 'Marcar o centro da cerca no mapa';
    host.classList.toggle('ops-picking', picking || !!pending);
    layer.hidden = !hasContent;
    if (!hasContent) {
      host.replaceChildren(); make(host, 'p', state.phase === 'failed' ? 'Posições indisponíveis. Atualize para tentar novamente.' : 'Atualize para consultar as posições autorizadas.', 'field-help');
    } else controller.activeAdapter().render(host, scene, follow);
  }
  function draw() {
    const state = controller.state, live = state.authority?.permissions?.includes('gps.location.read_live');
    const switched = owner !== state.authority;
    if (switched || state.phase === 'failed') {
      forget(); layer.open = false;
      owner = state.authority; resetPosition();
      // A temporary failure keeps what was typed; a refusal does not.
      if (switched || controller.refused) {
        resetForm(); search.value = status.value = '';
        desk.clear();builder.clear();
      }
    }
    if (state.viewMode==='LIST') { pending=undefined;picking=false; }
    desk.update();
    builder.update(points=>{
      if (state.viewMode==='LIST') controller.toggleViewMode();
      focusFence({id:'',name:'',kind:'POLYGON',vertices:points,radiusM:null,centerLatE7:null,centerLonE7:null,enabled:true});
      host.scrollIntoView({block:'center'});
    });
    if (!state.selectedTripId && !state.confirmed) resetPosition();
    const items = filter(), byMap = state.viewMode === 'MAP';
    if (state.selectedTripId && state.phase==='ready' && state.liveItems.some(t=>t.tripId===state.selectedTripId) &&
        !items.some(t=>t.tripId===state.selectedTripId)) {
      resetPosition(); controller.unfollow(); return;
    }
    options.hidden = counts.hidden = !live;
    summary.textContent = ['Filtrar viagens', search.value.trim(), status.value ? status.selectedOptions[0].text : ''].filter(Boolean).join(' · '); tools.hidden = !byMap; select.hidden = !byMap || !live;
    if (byMap && options.parentElement!==select) select.prepend(options);
    if (!byMap && options.parentElement!==bar) bar.prepend(options);
    if (more.parentElement!==(byMap?select:bar)) (byMap?select:bar).append(more);
    main.classList.toggle('ops-wide', select.hidden);
    counts.replaceChildren();
    if (state.confirmed) for (const [key, label] of Object.entries(activity)) {
      const n = make(counts, 'div'); n.dataset.fresh = key;
      make(n, 'strong', String(state.liveItems.filter(i => i.freshness === key).length));
      make(n, 'span', label);
    }
    stamp.hidden = !live || !state.updated;
    stamp.textContent = state.updated ? 'Consulta às ' + new Date(state.updated).toLocaleTimeString('pt-BR') +
      (byMap && (!state.partial || state.selectedTripId) ? ' · ' + (state.partial ? 'Veículo' : 'Posições') + ' a cada 3 s' : '') +
      ' · Frota a cada 15 s' + (state.partial ? ' · Há mais viagens.' : '') : '';
    more.hidden = !state.partial;
    const old = doc.activeElement instanceof HTMLElement && list.contains(doc.activeElement) ? doc.activeElement.dataset.trip : '';
    const scroll = list.scrollTop;
    list.replaceChildren(); info.textContent = 'Viagens' + (state.confirmed ? ' · ' + items.length : '');
    if (!items.length && state.confirmed) make(list, 'li', state.liveItems.length ? 'Nenhuma viagem com esses filtros.' : 'Nenhuma posição no alcance atual.');
    for (const v of items) {
      const row = make(list, 'li');
      const n = button(row, '', () => follow(v.tripId));
      n.dataset.trip = v.tripId; n.setAttribute('aria-pressed', String(v.tripId === state.selectedTripId));
      n.dataset.fresh = v.freshness;
      make(n, 'strong', v.assetLabel || 'Viagem ' + v.tripId.slice(-8));
      make(n, 'span', [v.driverName, v.unitName].filter(Boolean).join(' · '));
      make(n, 'span', activity[v.freshness] + (v.statusNote ? ' · ' + v.statusNote : ''), 'ops-signal');
      make(n, 'small', [v.source === 'VEHICLE_GPS' ? 'GPS veicular' : v.source === 'PHONE' ? 'App do motorista' : '',
        v.coarse ? 'Aproximada' : v.accuracyM === null ? '' : '± ' + v.accuracyM + ' m', v.collectedAt ? moment(v.collectedAt) : 'Sem coleta'].filter(Boolean).join(' · '));
      if (v.tripId === state.selectedTripId && v.receivedAt) make(n, 'small', 'Recebida em ' + moment(v.receivedAt));
      if (old === v.tripId) n.focus({ preventScroll: true });
    }
    list.scrollTop = scroll;
    preview.disabled = !draft();
    drawMap();
  }
  const changed = () => { resetPosition(); if (controller.state.selectedTripId) controller.unfollow(); else draw(); };
  search.oninput = status.onchange = changed;
  geo.oninput = () => { dwell.setCustomValidity(''); geometry(); drawMap(); };
  geo.closest('details')!.ontoggle = () => { if (controller.state.authority) drawMap(); };
  return { draw, drawMap, focusFence, button,polygon,
    locateTrip(id: string) {
      search.value = status.value = '';
      follow(id);
      host.scrollIntoView({ block:'center' });
      host.tabIndex = -1; host.focus({ preventScroll:true });
    },
    edit(g: MapGeofenceShape) {
      editing = g; cancel.hidden = false; foldout.open = true;
      pending=undefined;picking=false;shape.value=g.kind;shape.disabled=true;vertices.set(g.vertices);
      legend.textContent = 'Editar cerca · ' + g.name; submit.textContent = 'Salvar alterações';
      input('name').value = g.name;
      input('lat').value = ((g.centerLatE7 ?? 0) / 1e7).toFixed(7);
      input('lon').value = ((g.centerLonE7 ?? 0) / 1e7).toFixed(7);
      input('radius').value = String(g.radiusM);
      enter.checked = !!g.onEnter; leave.checked = !!g.onExit;
      dwell.setCustomValidity(''); dwell.value = String((g.dwell ?? 0) / 60);
      geometry(); drawMap(); input('name').focus();
    },
    editing: () => editing,
    resetFilters() { search.value = status.value = ''; resetPosition(); },
    events() {
      const seconds = Math.round(Number(dwell.value) * 60);
      if (seconds && seconds < 60) {
        dwell.setCustomValidity('Informe pelo menos um minuto ou zero para desativar.'); dwell.reportValidity(); return;
      }
      if (!seconds && !enter.checked && !leave.checked) {
        dwell.setCustomValidity('Selecione entrada, saída ou um tempo de permanência.'); dwell.reportValidity(); return;
      }
      return [enter.checked, leave.checked, seconds] as const;
    },
    reset() { resetForm(); resetPosition(); draw(); },
  };
}
