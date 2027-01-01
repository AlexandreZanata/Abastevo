import { mountMaintenanceExpiries } from './maintenanceexpiries.js';
import { type CompanyTransport } from './api.js';
import { dateTime, instant, money } from './format.js';
import { controls } from './privatepanel.js';
import { Maintenance, serviceCalendar, workshopOffer, PART_UNITS, stockLine, COMPONENT_KINDS, TYRE_EVENTS, TYRE_STATES, ACTIONS, DUE, KINDS, LINES, NEW_KINDS, OCCURRENCES, USES, STATES, TABS, type Fields, type OrderFields } from './maintenance.js';
import { KIND, supplierLabel } from './suppliers.js';
import { approvalsHelp } from './reviewqueue.js';

type State = Maintenance['state'];
const date = (iso: string) => iso.split('-').reverse().join('/');
const assetLabel = (v: State['vehicles'][number]) => [v.name, v.fleet_number, v.plate || v.serial_number].filter(Boolean).join(' · ');
const tabs = { plans: 'Planos preventivos', orders: 'Ordens de serviço', review: 'Revisar orçamentos' };
const yesNo = { no: 'Não', yes: 'Sim' };
export function mountMaintenance(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const ui=controls(doc,'maintenance');
  const { make, area, form, button, input, select, options, panel, title, status, retry, update } = ui;
  title.textContent = 'Manutenção da frota';
  const tools = area(panel, 'state-actions');
  const menu = (Object.keys(tabs) as Array<keyof typeof tabs>).map(key =>
    ({ key, control: button(tools, key, tabs[key], () => { void c.list(key); }) }));
  const fleet = button(tools, 'load', 'Consultar frota ativa', () => { void c.vehicles(); });
  const more = button(tools, 'more', 'Mais veículos', () => { void c.vehicles(true); });
  const add = area(panel);
  const asset = select(add, 'asset', 'Veículo, máquina ou implemento', {});
  const hints = make(add, 'p', 'next', '', 'field-help');
  const plan = make(add, 'details', 'new-plan');
  make(plan, 'summary', '', 'Criar plano preventivo');
  const createPlan = form(plan, 'plan-form'), main = area(createPlan, 'field-grid');
  const name = input(main, 'name', 'Nome do plano'); name.maxLength = 160;
  const presets = area(createPlan, 'state-actions');
  for (const title of ['Troca de óleo', 'Revisão periódica', 'Troca de filtros', 'Rodízio de pneus']) {
    button(presets, '', title, () => { name.value = title; baseline.focus(); });
  }
  main.before(presets);
  const baseline = input(main, 'baseline', 'Data de referência', 'date');
  const dateAt = input(main, 'date', 'Data da avaliação', 'date');
  const rebase = select(main, 'rebase', 'Próximo intervalo do medidor', { ACTUAL: 'A partir da leitura realizada', SCHEDULED: 'A partir da leitura prevista' });
  const blocking = select(main, 'blocking', 'Bloquear o uso quando vencido', yesNo);
  make(createPlan, 'p', '', 'Escolha ao menos um critério. Para distância ou horas, informe o intervalo, o aviso e as duas leituras de um medidor em serviço.', 'field-help');
  const criteria: Record<string, HTMLInputElement> = {};
  for (const [legend, labels] of [
    ['Calendário', { months: 'Intervalo em meses', days: 'Intervalo em dias adicionais', leadDays: 'Avisar com quantos dias de antecedência' }],
    ['Odômetro', { distance: 'Intervalo (km)', leadKm: 'Avisar antes (km)', baseKm: 'Leitura de referência (km)', km: 'Leitura atual (km)' }],
    ['Horímetro', { hours: 'Intervalo (h)', leadHours: 'Avisar antes (h)', baseHours: 'Leitura de referência (h)', hoursNow: 'Leitura atual (h)' }],
  ] as const) {
    const group = make(createPlan, 'fieldset'); make(group, 'legend', '', legend);
    const grid = area(group, 'field-grid');
    for (const [id, text] of Object.entries(labels)) {
      const field = input(grid, id, text, 'text', false); field.inputMode = 'decimal'; criteria[id] = field;
    }
  }
  const preview = make(createPlan, 'p', 'forecast', '', 'field-help');
  preview.setAttribute('role', 'status');
  const project = () => {
    preview.textContent = '';
    if (!criteria.baseKm.value || !criteria.distance.value) return;
    const values = [criteria.baseKm.value, criteria.distance.value, criteria.km.value].map(v =>
      /^\d{1,9}([.,]\d{1,3})?$/.test(v) ? Math.round(Number(v.replace(',', '.')) * 1000) : NaN);
    const due = values[0] + values[1], left = due - values[2];
    if (!Number.isFinite(due) || values[1] <= 0) return;
    const km = (n: number) => (n / 1000).toLocaleString('pt-BR') + ' km';
    preview.textContent = 'Previsão pelo hodômetro · ' + km(due) + (Number.isFinite(left) ? left > 0 ? ' · Faltam ' + km(left) :
      left === 0 ? ' · Leitura atingida' : ' · Ultrapassada em ' + km(-left) : '') + '. O calendário ou o horímetro podem antecipar o serviço.';
  };
  createPlan.oninput = project;
  button(createPlan, 'save', 'Salvar plano preventivo');
  const order = make(add, 'details', 'new-order');
  make(order, 'summary', '', 'Abrir ordem de serviço');
  const create = form(order, 'order-form'), fields = area(create, 'field-grid');
  const kind = select(fields, 'kind', 'Tipo de manutenção', NEW_KINDS);
  const description = input(fields, 'description', 'Descrição do serviço'); description.maxLength = 1000;
  const tolerance = input(fields, 'tolerance', 'Tolerância sobre o valor aprovado (%)', 'number');
  tolerance.min = '0'; tolerance.max = '100'; tolerance.defaultValue = '10';
  const supplier = select(fields, 'supplier', 'Fornecedor (opcional)', {}, false);
  const invoice = select(fields, 'invoice', 'Exigir nota fiscal no fechamento', yesNo);
  button(create, 'create', 'Abrir ordem de serviço');
  const caption = make(panel, 'h3', 'caption');
  const hint = make(panel, 'p', '', '', 'field-help');
  const calendar = make(panel, 'details', 'calendar');
  make(calendar, 'summary', '', 'Calendário de manutenção');
  make(calendar, 'p', '', 'As previsões usam as leituras disponíveis. Um plano pode aparecer na previsão e na data de vencimento. O servidor confirma a situação.', 'field-help');
  const filters = area(calendar, 'field-grid');
  const period = select(filters, 'period', 'Período da oficina', {}, false);
  const priority = select(filters, 'priority', 'Prioridade', {
    '': 'Todos os planos ativos', urgent: 'Vencidos ou vencendo', blocking: 'Com bloqueio após vencimento',
  }, false);
  const tally = make(calendar, 'p', 'tally', '', 'ops-result');
  tally.setAttribute('role','status');
  const days = area(calendar, 'workshop-days');
  const nextDays = button(calendar, 'more-days', 'Mostrar mais datas', () => { calendarLimit += 12; schedule(false); });
  let calendarLimit = 12;
  period.onchange = priority.onchange = () => { calendarLimit = 12; schedule(false); };
  const parts = make(panel, 'details', 'parts');
  make(parts, 'summary', '', 'Peças em estoque');
  make(parts, 'p', '', 'Consulte o código da peça para conferir o saldo ou registrar uma entrada. A baixa acontece ao concluir o serviço.', 'field-help');
  const findPart = form(parts, 'find-part', 'inline-form'), partCode = input(findPart, 'part-code', 'Código da peça');
  partCode.maxLength = 64;
  button(findPart, 'search-part', 'Consultar peça');
  const balance = area(parts);
  balance.setAttribute('aria-live', 'polite');
  findPart.onsubmit = event => { event.preventDefault(); void c.part(partCode.value); };
  partCode.oninput = () => { balance.hidden = partCode.value.trim() !== c.state.part?.code; };
  const quantityLabel = (milli:number, unit:string) =>
    (milli/1000).toLocaleString('pt-BR', {maximumFractionDigits:3})+' '+unit;
  let priorPart: State['part'];
  function drawPart(state:State) {
    parts.hidden = state.tab !== 'orders' || !c.has(TABS.orders) || state.authority?.organization.dataMode==='PILOT';
    if (!state.authority) {parts.open=false;partCode.value='';}
    if (state.authority && priorPart === state.part) return;
    balance.replaceChildren();
    const item = priorPart = state.part;
    if (!item) return;
    partCode.value = item.code;
    balance.hidden = false;
    if (!item.enabled) {
      make(balance,'p','','O estoque é opcional. A entrada de uma peça não cria despesa. A ordem usa o custo médio da peça quando o serviço é concluído.');
      if (c.active) button(balance,'enable-parts','Ativar estoque de peças',()=>{
        if (ask('Ativar o estoque de peças')) void c.part(item.code,{action:'ENABLE_PARTS',operation_id:browser.crypto.randomUUID()});
      });
      return;
    }
    make(balance,'h3','',item.code+' · '+(item.name||'Primeira entrada'));
    if (item.revision) {
      const unit = PART_UNITS[item.unit as keyof typeof PART_UNITS];
      make(balance,'p','','Saldo de '+quantityLabel(item.quantity,unit)+' · '+money(item.value)+' em estoque','ops-result');
      if(item.quantity) make(balance,'p','','Custo médio por '+unit+' · '+money(Math.round(item.value*1000/item.quantity))+' (aproximado)','field-help');
    }
    if (!c.active) return;
    const receive = form(balance,'receive-part'), grid=area(receive,'field-grid');
    const name = item.revision ? null : input(grid,'part-name','Nome da peça');
    if(name) name.maxLength = 160;
    const unit = item.revision ? null : select(grid,'part-unit','Unidade da quantidade',PART_UNITS);
    const quantity = input(grid,'part-quantity','Quantidade recebida');
    const value = input(grid,'part-value','Valor total da entrada (R$)');
    quantity.inputMode=value.inputMode='decimal';
    button(receive,'save-part','Registrar entrada');
    button(balance,'disable-parts','Desativar estoque de peças',()=>{
      if(ask('Desativar o estoque de peças e preservar os saldos da empresa'))void c.part(item.code,{
        action:'DISABLE_PARTS',operation_id:browser.crypto.randomUUID()});
    });
    receive.onsubmit = event => {
      event.preventDefault();
      if (item===c.state.part && partCode.value.trim()===item.code &&
          ask('Receber '+quantity.value+' de '+item.code+' por R$ '+value.value)) {
        void c.receivePart({quantity:quantity.value,amount:value.value,name:name?.value,unit:unit?.value},browser.crypto.randomUUID());
      }
    };
  }
  const drawExpiries=mountMaintenanceExpiries(ui,browser,()=>c,ask,assetLabel);
  // Tyres and serialized components share the search and movement flow.
  // Distinct histories keep a search in one section out of the other.
  function trackedPanel(key:'tyre'|'component') {
    const tyre=key==='tyre', item=tyre?'pneu':'componente', plural=tyre?'pneus':'componentes';
    const region=make(panel,'details',key+'s');
    make(region,'summary','',tyre?'Pneus · histórico e custo por km':'Componentes · baterias e peças identificadas');
    const find=form(region,'find-'+key,'inline-form');
    const serial=input(find,tyre?'serial':'component-serial','Identificação do '+item);
    serial.maxLength=120;
    button(find,'search-'+key,'Consultar ou cadastrar '+item);
    find.onsubmit=e=>{e.preventDefault();if(serial.value.trim())void c[key](serial.value);};
    const info=area(region);
    info.setAttribute('aria-live','polite');
    const normalized=()=>serial.value.trim().replace(/\s+/g,' ').toUpperCase();
    serial.oninput=()=>{info.hidden=normalized()!==c.state[key]?.serial;};
    let prior:State['tyre'];
    return (state:State)=>{
      region.hidden=state.tab!=='orders'||!c.has(TABS.orders)||state.authority?.organization.dataMode==='PILOT';
      if(!state.authority){region.open=false;serial.value='';}
      if(state.authority&&prior===state[key]&&priorOrders===state.orders&&calendarVehicles===state.vehicles)return;
      info.replaceChildren();
      const h=prior=state[key];
      if(!h)return;
      serial.value=h.serial;
      info.hidden=false;
      const action=(h.enabled?'Desativar':'Ativar')+' controle de '+plural;
      const switchControl=()=>{
        if(c.active)button(area(info,'state-actions'),(h.enabled?'disable-':'enable-')+key+'s',action,()=>{
          if(ask(action+(h.enabled?' e preservar o histórico da empresa':'')))void c[key](h.serial,{
            action:(h.enabled?'DISABLE_':'ENABLE_')+(tyre?'TYRES':'COMPONENTS'),operation_id:browser.crypto.randomUUID()});
        });
      };
      if(!h.enabled){
        make(info,'p','','Ative o histórico por '+item+' para registrar movimentações nas ordens da empresa. Os custos aqui são analíticos e não criam despesas.');
        switchControl();return;
      }
      const kind=h.type&&h.type!=='TYRE'?COMPONENT_KINDS[h.type]:'';
      make(info,'h3','',[h.serial,kind,h.state?TYRE_STATES[h.state]:'Primeira instalação',h.position].filter(Boolean).join(' · '));
      const label=(asset:string)=>state.vehicles.some(v=>v.id===asset)?assetName(asset):'Ativo · '+asset.slice(-8);
      if(h.events.length){
        const km=h.distance_m===undefined?null:h.distance_m/1000;
        const hours=h.usage_s===undefined?null:h.usage_s/3600;
        const cost=(n:number)=> (h.cost/100/n).toLocaleString('pt-BR',{style:'currency',currency:'BRL',maximumFractionDigits:4});
        make(info,'p','',[money(h.cost),km===null&&hours===null?'Leituras insuficientes':'',
          km===null?'':km.toLocaleString('pt-BR')+' km',km?cost(km)+'/km':'',
          hours===null?'':hours.toLocaleString('pt-BR')+' h',hours?cost(hours)+'/h':''].filter(Boolean).join(' · '),'ops-result');
        const log=make(info,'ol','','','record-list');
        for(const e of h.events.slice().reverse()){
          const work=state.orders.find(v=>v.id===e.work);
          make(log,'li','',[dateTime(e.at),e.kind==='ROTATE'&&!tyre?'Mudar posição':TYRE_EVENTS[e.kind],label(e.asset),e.position,
            work?'OS nº '+work.number:'OS · '+e.work.slice(-8),money(e.cost)].filter(Boolean).join(' · '));
        }
      }
      if(!c.active||h.state==='SCRAPPED'){switchControl();return;}
      const move=form(info,'move-'+key),grid=area(move,'field-grid');
      const type=!tyre&&!h.type?select(grid,'component-kind','Tipo de componente',COMPONENT_KINDS):null;
      const kinds=h.state==='INSTALLED'?['ROTATE','TRANSFER','REMOVE']:h.state?['INSTALL',...(tyre?['RETREAD']:[]),'SCRAP']:['INSTALL'];
      const events=tyre?TYRE_EVENTS:{...TYRE_EVENTS,ROTATE:'Mudar posição'};
      const event=select(grid,tyre?'movement':'component-movement','Movimentação',Object.fromEntries(Object.entries(events).filter(([k])=>kinds.includes(k))));
      const work=select(grid,key+'-order','Ordem de serviço e veículo',{});
      const slot=input(grid,tyre?'position':'component-position','Nova posição no veículo');slot.maxLength=64;
      const cost=input(grid,key+'-cost','Custo desta movimentação (R$)');cost.inputMode='decimal';cost.value='0,00';
      const note=make(move,'p','','','field-help');
      const submit=button(move,'save-'+key,'Registrar movimentação');
      const refresh=()=>{
        slot.required=['ROTATE','TRANSFER','INSTALL'].includes(event.value);
        slot.parentElement!.hidden=!slot.required;
        const eligible=state.orders.filter(v=>!['CLOSED','REJECTED','CANCELLED'].includes(v.state)&&
          (event.value==='INSTALL'||(event.value==='TRANSFER'?v.asset!==h.asset:v.asset===h.asset)));
        options(work,{'':'Selecione a ordem',...Object.fromEntries(eligible.map(v=>[v.id,'OS nº '+v.number+' · '+label(v.asset)+' · '+v.description]))});
        work.value='';
        submit.hidden=!eligible.length;
        note.textContent=eligible.length?'O custo entra apenas na análise do '+item+'. O lançamento financeiro permanece na ordem.':
          'Nenhuma ordem compatível nesta consulta. Abra uma ordem ou ajuste os filtros abaixo.';
      };
      event.onchange=refresh;refresh();
      move.onsubmit=e=>{
        e.preventDefault();
        if(!work.value||normalized()!==h.serial||!ask('Registrar a movimentação do '+item+' '+h.serial))return;
        if(tyre)void c.moveTyre(work.value,event.value,slot.value,cost.value,browser.crypto.randomUUID());
        else void c.moveComponent(work.value,h.type??type!.value,event.value,slot.value,cost.value,browser.crypto.randomUUID());
      };
      switchControl();
    };
  }
  const drawTyre=trackedPanel('tyre'),drawComponent=trackedPanel('component');
  const history = form(panel,'order-history');
  const orderFilters = area(history,'field-grid');
  const assetFilter = select(orderFilters,'filter-asset','Veículo ou equipamento',{'':'Todos os ativos'},false);
  const shopFilter = select(orderFilters,'filter-shop','Fornecedor',{'':'Todos os fornecedores'},false);
  const stateFilter = select(orderFilters,'filter-state','Situação da ordem',{'':'Todas as situações',...STATES},false);
  const startFilter = input(orderFilters,'filter-start','Aberta a partir de','date',false);
  const endFilter = input(orderFilters,'filter-end','Aberta até','date',false);
  startFilter.oninput = () => { endFilter.min = startFilter.value; };
  endFilter.oninput = () => { startFilter.max = endFilter.value; };
  const filterActions=area(history,'state-actions');
  button(filterActions,'filter','Filtrar ordens');
  button(filterActions,'clear-filter','Limpar filtros',()=>{
    if (c.state.tab) void c.list(c.state.tab);
  });
  history.onsubmit = event => {
    event.preventDefault();
    const params = {asset_id:assetFilter.value,supplier_id:shopFilter.value,state:stateFilter.value,period_start:startFilter.value,period_end:endFilter.value};
    if (c.state.tab) void c.list(c.state.tab,Object.fromEntries(Object.entries(params).filter(([,v])=>v)));
  };
  const records = make(panel, 'ul', 'list', '', 'record-list');
  const older = button(panel,'older','Carregar ordens anteriores',()=>void c.moreOrders());
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  function ask(text: string) {
    return !c.locked && browser.confirm(text + ' na empresa ' + c.state.authority!.organization.name + '?');
  }
  const assetName = (id: string) => {
    const v = c.state.vehicles.find(item => item.id === id);
    return v ? assetLabel(v) : 'Veículo fora da lista consultada';
  };
  function schedule(refresh: boolean) {
    const { tab, plans, focus, authority } = c.state;
    days.replaceChildren(); tally.textContent = '';
    calendar.hidden = !authority || tab !== 'plans' || !plans.length;
    if (calendar.hidden) {
      period.replaceChildren(); priority.value = ''; calendar.open = false;
      return;
    }
    const slots = serviceCalendar(plans.filter(p => !focus || p.asset === focus.asset));
    if (refresh) {
      calendarLimit = 12;
      const chosen = period.value;
      const months = new Map(slots.map(({ day }) => [
        day.slice(0, 7) || 'undated', day ? day.slice(5, 7) + '/' + day.slice(0, 4) : 'Sem data',
      ]));
      options(period, { '': 'Todas as datas', ...Object.fromEntries(months) });
      period.value = months.has(chosen) ? chosen : '';
    }
    const rows = slots.filter(({ day, plan }) =>
      (!period.value || period.value === (day.slice(0, 7) || 'undated')) &&
      (!priority.value || (priority.value === 'blocking' ? plan.blocking : ['DUE', 'OVERDUE'].includes(plan.state))));
    const selected = [...new Set(rows.map(s => s.plan))];
    tally.textContent = selected.length ? selected.length + (selected.length === 1 ? ' plano · ' : ' planos · ') +
      selected.filter(p => p.state === 'OVERDUE').length + ' em atraso · ' +
      selected.filter(p => p.blocking).length + ' com regra de bloqueio · ' +
      rows.filter(s => s.kind === 'undated').length + ' sem data' : 'Nenhum plano ativo neste filtro.';
    let last = '', count = 0, list: HTMLUListElement | undefined;
    for (const { day, plan, kind } of rows) {
      if (!list || day !== last) {
        if (++count > calendarLimit) break;
        const group = make(days, 'section');
        make(group, 'h4', '', day ? date(day) : 'Sem data · conferir leituras');
        list = make(group, 'ul', '', '', 'ops-matches');
        last = day;
      }
      const item = make(list, 'li'), info = area(item);
      const label = { due: 'Vencimento', estimate: 'Previsão', undated: 'Sem data' }[kind];
      make(info, 'strong', '', plan.name);
      make(info, 'small', '', assetName(plan.asset));
      make(info, 'small', '', [label, DUE[plan.state], plan.blocking ? 'Bloqueia após vencimento' : ''].filter(Boolean).join(' · '));
      button(item, '', 'Abrir plano', () => editPlan(plan)).setAttribute('aria-label', 'Abrir plano · ' + plan.name + ' · ' + assetName(plan.asset));
    }
    nextDays.hidden = count <= calendarLimit;
  }
  // Shops and parts come first; any other registered supplier can be chosen.
  const offered = () => {
    const names = c.state.suppliers.filter(v => !v.archived), first = names.filter(v => v.kinds.includes('WORKSHOP') || v.kinds.includes('PARTS'));
    return Object.fromEntries([['', 'Não informado'], ...[...first, ...names.filter(v => !first.includes(v))].map(v => [v.id, v.name + ' · ' + v.kinds.map(k => KIND[k]).join(', ')])]);
  };
  function newItem() {
    plan.hidden = !asset.value || !c.has(TABS.plans);
    order.hidden = !asset.value || !c.has(TABS.orders);
  }
  function resetForms() { createPlan.reset(); create.reset(); hints.textContent = preview.textContent = ''; plan.open = order.open = false; }
  asset.onchange = () => { resetForms(); newItem(); };
  create.onsubmit = e => {
    e.preventDefault();
    if (!asset.value || !ask('Abrir ordem para ' + assetName(asset.value))) return;
    void c.create(asset.value, { kind: kind.value, description: description.value, tolerance: tolerance.value, supplier: supplier.value, invoice: c.state.authority?.organization.dataMode === 'PILOT' ? 'no' : invoice.value }, browser.crypto.randomUUID());
  };
  createPlan.onsubmit = e => {
    e.preventDefault();
    if (!asset.value || !ask('Criar plano para ' + assetName(asset.value))) return;
    const data: Fields = { name: name.value, baseline: baseline.value, date: dateAt.value, blocking: blocking.value, rebase: rebase.value };
    for (const [key, field] of Object.entries(criteria)) data[key] = field.value;
    void c.addPlan(asset.value, data, browser.crypto.randomUUID());
  };
  function start(title: string) {
    detail.replaceChildren(); detail.hidden = false;
    const heading = make(detail, 'h3', 'heading', title); heading.tabIndex = -1;
    detail.setAttribute('aria-labelledby', heading.id); heading.focus(); return heading;
  }
  function editPlan(v: State['plans'][number]) {
    if (c.locked || !c.state.plans.includes(v)) return;
    start(v.name + ' · ' + DUE[v.state]);
    make(detail, 'p', '', assetName(v.asset) + (v.blocking ? ' · Bloqueio após vencimento' : ''));
    if (v.due) make(detail, 'p', '', 'Prazo por data em ' + date(v.due));
    if (v.metres !== undefined) make(detail, 'p', '', 'Odômetro previsto em ' + (v.metres / 1000).toLocaleString('pt-BR') + ' km');
    if (v.seconds !== undefined) make(detail, 'p', '', 'Horímetro previsto em ' + (v.seconds / 3600).toLocaleString('pt-BR') + ' h');
    if (v.projected) make(detail, 'p', '', 'Estimativa de vencimento pelo uso em ' + date(v.projected));
    for (const use of v.unknown) make(detail, 'p', '', 'Faltam dados sobre ' + USES[use] + ': nenhuma leitura válida depois do último serviço. Os outros critérios decidem.');
    if (v.silent) make(detail, 'p', '', 'O veículo está sem leitura do medidor além do prazo da empresa.');
    if (!c.active || !v.active) return;
    const actions = form(detail, 'occurrence'), grid = area(actions, 'field-grid');
    const action = select(grid, 'step', 'Ação no plano', OCCURRENCES);
    const current = input(grid, 'evaluation', 'Data da avaliação ou do serviço', 'date');
    const km = v.metres === undefined ? null : input(grid, 'odometer', 'Leitura atual (km)');
    const hours = v.seconds === undefined ? null : input(grid, 'meter', 'Leitura atual (h)');
    const projection = area(actions, 'field-grid');
    const windowDay = input(projection, 'window-day', 'Para projetar, informe a data de uma leitura feita de 7 a 30 dias antes', 'date', false);
    const windowKm = input(projection, 'window-km', 'Leitura anterior (km)', 'text', false);
    let auto:Awaited<ReturnType<typeof c.estimate>>=null;
    let filled = false;
    const decimal=(value:number)=>String(value).replace('.',',');
    const fillForecast=()=>{
      if (!auto || !km || action.value!=='RECOMPUTE' || current.value || km.value || windowKm.value || windowDay.value) return;
      current.value=auto.end; windowDay.value=auto.start;
      km.value=decimal(auto.to); windowKm.value=decimal(auto.from);
      filled = true;
    };
    if (km && c.has('fleet.asset.read')) {
      const estimate = make(projection,'p','estimate','Consultando o hodômetro em serviço…','field-help');
      estimate.setAttribute('role','status');
      void c.estimate(v).then(base=>{
        if (!estimate.isConnected) return;
        if (!base) {
          estimate.textContent = 'Para estimar, são necessárias duas leituras válidas com uso positivo no mesmo medidor, separadas por 7 a 30 dias. Você pode informar as leituras manualmente.';
          return;
        }
        const rate = base.daily.toLocaleString('pt-BR',{maximumFractionDigits:2});
        const earlier = v.due && v.due < base.due && !base.overdue ? ' O prazo por data chega antes.' : '';
        estimate.textContent = [base.overdue ? 'Quilometragem prevista já atingida' : 'Previsão atual por distância em '+date(base.due),
          date(base.start)+' a '+date(base.end)+' · '+rate+' km/dia',
          'Estimativa com duas leituras em '+base.elapsed+' dias. A data varia com o uso do veículo.'+earlier].join(' · ');
        if(v.occurrenceRevision){auto=base;fillForecast();}
      });
    }
    const reason = input(actions, 'skip-reason', 'Motivo da dispensa'); reason.maxLength = 500;
    const submit = button(area(actions, 'state-actions'), 'run', '');
    const choose = () => {
      // A forecast observation is never proof of a completed or skipped service.
      if (filled && auto && km && action.value!=='RECOMPUTE') {
        filled = false;
        if(current.value===auto.end)current.value='';
        if(km.value===decimal(auto.to))km.value='';
        if(windowDay.value===auto.start)windowDay.value='';
        if(windowKm.value===decimal(auto.from))windowKm.value='';
      } else fillForecast();
      projection.hidden = !km || action.value !== 'RECOMPUTE';
      reason.parentElement!.hidden = action.value !== 'SKIP_OCCURRENCE'; reason.required = !reason.parentElement!.hidden;
      submit.textContent = action.selectedOptions[0].text;
    };
    action.onchange = choose; choose();
    actions.onsubmit = e => {
      e.preventDefault();
      if (!ask(submit.textContent + ' para o plano ' + v.name)) return;
      const confirmed=auto && action.value==='RECOMPUTE' && current.value===auto.end && km?.value===decimal(auto.to) &&
        windowDay.value===auto.start && windowKm.value===decimal(auto.from) ? auto : undefined;
      void c.occurrence(v, action.value as keyof typeof OCCURRENCES, { date: current.value, km: km?.value, hoursNow: hours?.value,
        windowDay: windowDay.value, windowKm: windowKm.value, reason: reason.value }, browser.crypto.randomUUID(),confirmed);
    };
  }
  function execution(parent: HTMLElement) {
    const group = area(parent);
    const entries = new Map<HTMLElement, () => Fields>();
    let index = 0;
    const add = () => {
      const row = make(group, 'fieldset'); const id = 'line-' + ++index;
      make(row, 'legend', '', 'Item ' + index);
      const grid = area(row, 'field-grid');
      const type = select(grid, id + '-kind', 'Tipo do item', LINES);
      const quantity = input(grid, id + '-quantity', 'Quantidade');
      const price = input(grid, id + '-price', 'Valor unitário (R$)');
      quantity.inputMode = price.inputMode = 'decimal';
      type.onchange = () => {
        const labor = type.value === 'LABOR';
        quantity.labels![0].textContent = labor ? 'Horas de trabalho' : 'Quantidade';
        price.labels![0].textContent = labor ? 'Valor por hora (R$)' : 'Valor unitário (R$)';
      };
      entries.set(row, () => ({ kind: type.value, quantity: quantity.value, price: price.value }));
      button(row, '', 'Remover item', () => { row.remove(); entries.delete(row); });
    };
    add(); button(parent, 'add-line', 'Adicionar item', add);
    if (c.state.authority?.organization.dataMode !== 'PILOT') {
      button(parent,'add-stock-part','Usar peça consultada',()=>{
        const part=c.state.part;
        if(!part?.enabled || !part.quantity || part.code!==partCode.value.trim()) {
          parts.open=true;partCode.focus();
          status.textContent='Consulte uma peça com estoque e depois escolha “Usar peça consultada” na ordem.';
          return;
        }
        const row=make(group,'fieldset'),id='line-'+ ++index;
        const unit=PART_UNITS[part.unit as keyof typeof PART_UNITS];
        make(row,'legend','',part.code+' · '+part.name);
        const qty=input(row,id+'-quantity','Quantidade do estoque ('+unit+')');
        qty.inputMode='decimal';
        const preview=make(row,'p','','','field-help');
        preview.setAttribute('aria-live','polite');
        const read=()=>({kind:'STOCK',code:part.code,unit:part.unit,available:String(part.quantity),value:String(part.value),quantity:qty.value});
        const show=()=>{
          const available='Disponível · '+quantityLabel(part.quantity,unit);
          try {
            const charge=stockLine(read()).line_total_cents;
            preview.textContent=available+' · Custo desta peça na ordem: '+money(charge)+'. Inclua esse valor uma única vez no total pago.';
            qty.setCustomValidity('');
          } catch {
            const error='Confira a quantidade e o saldo da peça.';
            preview.textContent=available+(qty.value?' · '+error:'');
            qty.setCustomValidity(qty.value?error:'');
          }
        };
        qty.oninput=show;show();
        entries.set(row,read);
        button(row,'','Remover peça da ordem',()=>{row.remove();entries.delete(row);});
        qty.focus();
      });
      make(parent,'p','','Para usar uma peça da empresa, consulte o código em “Peças em estoque” e adicione a quantidade uma vez por código.', 'field-help');
    }
    const grid = area(parent, 'field-grid');
    const discount = input(grid, 'discount', 'Desconto (R$)', 'text', false);
    const paid = input(grid, 'paid', 'Total pago (R$)');
    return () => ({ lines: [...entries.values()].map(entry => entry()), discount: discount.value, paid: paid.value });
  }
  // moment asks when the step happened and, for a completion or a return, what
  // the meter showed.
  function moment(parent: HTMLElement, metered: boolean): () => OrderFields {
    const grid = area(parent, 'field-grid');
    const at = input(grid, 'step-at', 'Quando aconteceu (vazio: agora)', 'datetime-local', false);
    if (!metered) return () => ({ at: instant(at.value) });
    const km = input(grid, 'step-km', 'Hodômetro (km)', 'text', false), hours = input(grid, 'step-hours', 'Horímetro (h)', 'text', false);
    km.inputMode = hours.inputMode = 'decimal';
    const unread = input(grid, 'step-unread', 'Sem leitura? Informe o motivo', 'text', false);
    unread.maxLength = 200; unread.spellcheck = false;
    return () => ({ at: instant(at.value), km: km.value.trim(), hours: hours.value.trim(), unread: unread.value.trim() });
  }
  function quoteEditor(extra: HTMLElement, v: State['orders'][number]) {
    const count=select(extra,'bid-count','Propostas recebidas',{'1':'Uma proposta','2':'Comparar duas','3':'Comparar três','4':'Comparar quatro','5':'Comparar cinco','6':'Comparar seis'});
    const single=area(extra,'field-grid');
    const quote=input(single,'quote','Valor do orçamento (R$)');
    const until=input(single,'until','Validade (opcional)','date',false);
    const names=offered(),chosen=select(single,'quote-supplier','Fornecedor do orçamento',names,false);
    if(v.supplier && Object.hasOwn(names,v.supplier)) chosen.value=v.supplier;
    else if(v.supplier) chosen.options[0].textContent='Manter o fornecedor da ordem';
    const multi=area(extra);
    const grid=area(multi,'field-grid offer-grid');
    const winner=select(multi,'selected-bid','Proposta escolhida',{},false);
    const reason=input(multi,'bid-reason','Justificativa da escolha','text',false);
    reason.maxLength=500;
    const bids=Array.from({length:6},(_,i)=>{
      const group=make(grid,'fieldset');
      const prefix='bid-'+(i+1)+'-';
      make(group,'legend','','Proposta '+(i+1));
      const supplier=select(group,prefix+'supplier','Fornecedor',{...names,'':'Escolha uma oficina'},false);
      const parts=input(group,prefix+'parts','Peças incluídas','text',false);
      const partsCost=input(group,prefix+'parts-cost','Peças (R$)','text',false);
      const service=input(group,prefix+'service','Serviços incluídos','text',false);
      const serviceCost=input(group,prefix+'labor','Mão de obra (R$)','text',false);
      const days=input(group,prefix+'days','Prazo (dias)','number',false);
      const warranty=input(group,prefix+'warranty','Garantia (dias)','number',false);
      const end=input(group,prefix+'end','Validade','date',false);
      days.min=warranty.min='0'; parts.maxLength=service.maxLength=500;
      const total=make(group,'p','','','field-help'); total.setAttribute('aria-live','polite');
      const read=()=>({supplier:supplier.value,parts:parts.value,partsCost:partsCost.value,service:service.value,
        serviceCost:serviceCost.value,until:end.value,days:days.value,warranty:warranty.value});
      group.oninput=()=>{
        try {
          const offer=workshopOffer(read());
          total.textContent=[money(offer.parts_cents+offer.labor_cents),!offer.parts && 'Sem peças',!offer.service && 'Sem serviços'].filter(Boolean).join(' · ');
        } catch {total.textContent='Preencha os itens, prazos, fornecedor e validade.';}
      };
      return {group,read,supplier,days,warranty,end};
    });
    const update=()=>{
      const n=Number(count.value), compare=n>1;
      single.hidden=compare; multi.hidden=!compare;
      quote.required=!compare; winner.required=reason.required=compare;
      options(winner,Object.fromEntries([['','Escolha uma proposta'],...bids.slice(0,n).map((_,i)=>[String(i+1),'Proposta '+(i+1)])]));
      bids.forEach((v,i)=>{
        v.group.hidden=!compare||i>=n;
        v.supplier.required=v.days.required=v.warranty.required=v.end.required=!v.group.hidden;
      });
    };
    count.onchange=update; update();
    return ():OrderFields=>multi.hidden?{quote:quote.value,until:until.value,supplier:chosen.value}:
      {bids:bids.slice(0,Number(count.value)).map(b=>b.read()),choice:Number(winner.value)-1,reason:reason.value.trim()};
  }
  let submittedOrder = '';
  function editOrder(v: State['orders'][number]) {
    if (c.locked || !c.state.orders.includes(v)) return;
    start('OS nº ' + v.number + ' · ' + STATES[v.state] + ' · Revisão ' + v.revision);
    make(detail, 'p', '', assetName(v.asset) + ' · ' + KINDS[v.kind] + ' · ' + v.description);
    make(detail, 'p', '', 'Tolerância de ' + v.tolerance + '%' + (v.required ? ' · Nota fiscal obrigatória' : '') + (v.invoice ? ' · Nota vinculada' : ''));
    if (v.supplier) make(detail, 'p', '', 'Fornecedor · ' + supplierLabel(c.state.suppliers, v.supplier));
    if(v.comparison) {
      const history=make(detail,'details');
      make(history,'summary','','Comparação das propostas · revisão '+v.comparison.revision);
      const cards=area(history,'field-grid');
      for(const bid of v.comparison.offers) {
        const item=area(cards,'delivery-card');
        make(item,'strong','',(bid.supplier_id===v.comparison.selected?'Escolhida · ':'')+supplierLabel(c.state.suppliers,bid.supplier_id));
        make(item,'p','',money(bid.parts_cents+bid.labor_cents)+' · até '+date(bid.valid_until));
        make(item,'p','',bid.parts?'Peças · '+bid.parts+' · '+money(bid.parts_cents):'Sem peças');
        make(item,'p','',bid.service?'Mão de obra · '+bid.service+' · '+money(bid.labor_cents):'Sem serviços');
        make(item,'p','',bid.days+' dias · garantia de '+bid.warranty_days+' dias');
      }
      make(history,'p','','Critério da escolha · '+v.comparison.reason);
    }
    if (v.quotes.length > 1) {
      const given = make(detail, 'details');
      make(given, 'summary', '', 'Cotações guardadas · ' + v.quotes.length);
      const list = make(given, 'ul');
      for (const q of v.quotes) make(list, 'li', '', [q.selected ? 'Escolhida' : 'Anterior', money(q.total), q.supplier && supplierLabel(c.state.suppliers, q.supplier),
        q.until && 'válida até ' + date(q.until), q.at && 'registrada em ' + dateTime(q.at)].filter(Boolean).join(' · '));
    }
    if (v.hold) make(detail, 'strong', '', 'Veículo indisponível para uso.');
    if (v.recalculated) make(detail, 'p', '', 'Ocorrência recalculada: depois desta ordem, uma leitura mudou o vencimento da manutenção preventiva.');
    if (v.reason) make(detail, 'p', '', 'Motivo registrado · ' + v.reason);
    if (v.quote !== undefined) make(detail, 'p', '', 'Orçamento de ' + money(v.quote) + (v.until ? ' · Válido até ' + date(v.until) : ''));
    if (v.state === 'QUOTED' && (!v.selector || v.quoteRequired)) make(detail, 'p', '', 'Registre uma nova cotação para permitir a aprovação.');
    if (v.approvals && !v.quoteRequired) make(detail, 'p', '', approvalsHelp(v.approvals));
    if (v.approved !== undefined) make(detail, 'p', '', 'Valor aprovado de ' + money(v.approved));
    if(v.components.length){
      make(detail,'h4','','Movimentações de componentes');
      make(detail,'p','','Histórico de uso. Os custos desta lista não são somados à nota da oficina.','field-help');
      const log=make(detail,'ol','','','record-list');
      for(const line of v.components)make(log,'li','',[line.type,line.serial,
        line.kind==='ROTATE'&&line.type!=='Pneu'?'Mudar posição':TYRE_EVENTS[line.kind],line.position,
        dateTime(line.at),money(line.cost)].filter(Boolean).join(' · '));
    }
    for (const line of v.issued) {
      make(detail,'p','','Estoque · '+line.code+' · '+quantityLabel(line.quantity,line.unit)+' · '+money(line.cost));
    }
    if (v.issued.length && v.state==='IN_EXECUTION') {
      make(detail,'p','','As peças baixadas anteriormente continuam na ordem. Informe apenas as novas retiradas e confira o total pago.', 'field-help');
    }
    if (v.paid !== undefined) {
      make(detail, 'p', '', 'Peças ' + money(v.parts) + ' · Serviços ' + money(v.service) + ' · Desconto ' + money(v.discount) + ' · Total pago ' + money(v.paid));
      if (v.mismatch) make(detail, 'strong', '', 'O total pago diverge dos itens após o desconto.');
    }
    const allowed = c.actions(v);
    if (!allowed.length) {
      if (c.state.tab === 'review' && (v.state === 'QUOTED' || v.state === 'REQUESTED')) make(detail, 'p', '', 'A decisão cabe a uma pessoa autorizada que não tenha solicitado o serviço nem escolhido a cotação.');
      return;
    }
    const actions = form(detail, 'command');
    const action = select(actions, 'action', 'Próxima ação', Object.fromEntries(allowed.map(k => [k, ACTIONS[k]])));
    const extra = area(actions), submit = button(area(actions, 'state-actions'), 'apply', '');
    let collect: () => OrderFields;
    const choose = () => {
      const key = action.value; extra.replaceChildren(); collect = () => ({});
      submit.textContent = action.selectedOptions[0].text;
      if (key === 'QUOTE') {
        collect=quoteEditor(extra,v);
      } else if (key === 'CANCEL' || key === 'REJECT' || key === 'RETURN' || key === 'APPROVE') {
        const reason = input(extra, 'reason', key === 'APPROVE' ? 'Observação (opcional)' : 'Motivo da decisão', 'text', key !== 'APPROVE');
        reason.maxLength = key === 'APPROVE' ? 280 : 500; reason.spellcheck = false;
        if (key === 'APPROVE') submit.textContent += ' ' + money(v.quote);
        collect = () => ({ reason: reason.value });
      } else if (key === 'COMPLETE' || key === 'CLOSE') {
        const lines = key === 'COMPLETE' ? execution(extra) : () => ({});
        const document = v.invoice || c.state.authority?.organization.dataMode === 'PILOT' ? null : input(extra, 'document', 'ID da nota fiscal que você já enviou à empresa', 'text', key === 'CLOSE' && !!v.required);
        if (key === 'CLOSE') submit.textContent += ' de ' + money(v.paid);
        const step = key === 'COMPLETE' ? moment(extra, true) : () => ({});
        collect = () => ({ ...lines(), ...step(), invoice: document?.value.trim() });
      } else if (key === 'START' || key === 'START_HOLD' || key === 'RELEASE_HOLD') {
        make(extra, 'p', '', key === 'RELEASE_HOLD' ? 'O veículo volta a ficar disponível a partir deste momento.'
          : key === 'START' ? 'O início do serviço deixará o veículo indisponível até a liberação.' : 'O veículo fica indisponível a partir da entrega, mesmo antes do início do serviço.');
        collect = moment(extra, key === 'RELEASE_HOLD');
      }
    };
    action.onchange = choose; choose();
    actions.onsubmit = e => {
      e.preventDefault();
      if (!ask(submit.textContent + ' para a OS nº ' + v.number)) return;
      submittedOrder = v.id;
      void c.change(v, action.value as keyof typeof ACTIONS, collect(), browser.crypto.randomUUID());
    };
  }
  let priorFocus: State['focus'];
  let priorOrders: State['orders'] = [], priorVehicles: State['vehicles'] = [], priorSuppliers: unknown = null;
  let calendarVehicles: State['vehicles'] = [];
  function draw(state: State) {
    for (const { key, control } of menu) control.hidden = !c.has(TABS[key]);
    fleet.hidden = !c.has('fleet.asset.read'); more.hidden = !state.cursor;
    const pilot = state.authority?.organization.dataMode === 'PILOT';
    invoice.parentElement!.hidden = pilot;
    if (pilot) invoice.value = 'no';
    if (!state.authority || priorVehicles !== state.vehicles) {
      const selected = priorVehicles.every((v, i) => state.vehicles[i] === v) ? asset.value : '';
      if (!selected) resetForms();
      options(asset, { '': 'Selecione um veículo', ...Object.fromEntries(state.vehicles.map(v => [v.id, assetLabel(v)])) });
      asset.value = selected;
      priorVehicles = state.vehicles;
    }
    if (priorSuppliers !== state.suppliers) {
      const chosen = supplier.value, names = offered(); priorSuppliers = state.suppliers;
      options(supplier, names); supplier.value = Object.hasOwn(names, chosen) ? chosen : '';
    }
    drawPart(state);
    drawTyre(state);
    drawComponent(state);
    drawExpiries(state);
    older.hidden = !state.older;
    history.hidden = !state.authority || !state.tab || state.tab==='plans';
    if (!state.authority || priorOrders !== state.orders || calendarVehicles !== state.vehicles) {
      const current = state.history;
      const available = new Map(state.orders.map(v=>[v.asset,'Ativo · '+v.asset.slice(-8)]));
      for (const item of state.vehicles) available.set(item.id,assetLabel(item));
      if (current.asset_id && !available.has(current.asset_id)) available.set(current.asset_id,'Ativo · '+current.asset_id.slice(-8));
      options(assetFilter,{'':'Todos os ativos',...Object.fromEntries(available)});
      options(shopFilter,{'':'Todos os fornecedores',...Object.fromEntries(state.suppliers.map(v=>[v.id,v.name+(v.archived?' · Arquivado':'')]))});
      assetFilter.value=current.asset_id??''; shopFilter.value=current.supplier_id??''; stateFilter.value=current.state??'';
      startFilter.value=endFilter.min=current.period_start??''; endFilter.value=startFilter.max=current.period_end??'';
    }
    add.hidden = !state.vehicles.length || !c.active || !(c.has(TABS.plans) || c.has(TABS.orders)); newItem();
    const focus = state.focus;
    if (!state.authority || priorOrders !== state.orders || priorFocus !== focus || state.vehicles !== calendarVehicles) {
      calendarVehicles = state.vehicles; schedule(true);
    }
    if (!state.authority || priorOrders !== state.orders || priorFocus !== focus) {
      resetForms(); records.replaceChildren(); detail.replaceChildren(); detail.hidden = true;
      caption.hidden = !state.tab; caption.textContent = state.tab ? tabs[state.tab] : '';
      hint.hidden = !state.orders.length; hint.textContent = hint.hidden ? '' : state.orders.length + ' ordens consultadas' + (state.older ? ' · há mais registros.' : ' · fim da consulta.');
      const relevant = (v: { asset: string }) => !focus || v.asset === focus.asset;
      const plans = state.plans.filter(relevant);
      for (const v of plans) {
        const row = make(records, 'li');
        button(row, '', v.name + ' · ' + DUE[v.state] + ' · ' + assetName(v.asset), () => editPlan(v));
        const facts = [v.due ? date(v.due) : '', v.metres === undefined ? '' : (v.metres / 1000).toLocaleString('pt-BR') + ' km',
          v.seconds === undefined ? '' : (v.seconds / 3600).toLocaleString('pt-BR') + ' h', v.blocking ? 'Bloqueia o uso quando vencida' : ''].filter(Boolean);
        if (facts.length) make(row, 'p', '', facts.join(' · '), 'field-help');
      }
      for (const v of state.orders.filter(relevant)) {
        const row = make(records,'li');
        button(row, '', 'OS nº ' + v.number + ' · ' + STATES[v.state] + ' · ' + v.description, () => editOrder(v));
        if (v.created) make(row,'p','',[dateTime(v.created),assetName(v.asset),v.supplier && supplierLabel(state.suppliers,v.supplier)].filter(Boolean).join(' · '),'field-help');
      }
      records.hidden = !records.childElementCount; priorOrders = state.orders;
      if (focus) {
        asset.value = focus.asset; newItem();
        hints.textContent = [focus.odometer ? 'Última leitura válida · ' + focus.odometer.km + ' km em ' + dateTime(focus.odometer.at) : '',
          state.tab === 'plans' ? plans.length + ' plano(s) para este veículo. ' + plans.filter(v => v.active && ['OVERDUE','DUE'].includes(v.state)).length +
            ' vencendo ou em atraso. Confira o plano de manutenção do fabricante para definir o intervalo.' :
            records.childElementCount + ' ordem(ns) deste veículo entre as últimas consultadas.'].filter(Boolean).join(' · ');
        if (priorFocus !== focus) {
          plan.open = focus.service !== 'orders'; order.open = !plan.open;
          if (plan.open) {
            name.value = focus.service === 'oil' ? 'Troca de óleo' : 'Revisão periódica';
            criteria.km.value = focus.odometer?.km ?? '';
          }
        }
      }
      priorFocus = focus;
    }
    update(state, c.retryable);
    if (!state.busy && !c.retryable && submittedOrder) {
      // When a filtered or older row disappears, its editor no longer owns
      // a focusable control. Return to the confirmation above the first page.
      if (state.authority && !state.orders.some(v => v.id === submittedOrder)) {
        status.tabIndex = -1;
        status.focus();
      }
      submittedOrder = '';
    }
  }
  const c = new Maintenance(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  return c;
}
