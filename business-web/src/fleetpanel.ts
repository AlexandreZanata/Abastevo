import {ApiError, type CompanyTransport} from './api.js';
import {EmployeeAccessApi, type Employee, type Page} from './employees.js';
import {reviewBox} from './dispatchreview.js';
import {driverWindow, tankPlan, FleetApi, FleetCommands, STATES, KINDS, PERIODS, ROLES, thousandths, nextStep, meterOf,
  type Asset, type Assignment, type Unit, type Action, type Meter} from './fleet.js';
import {AVAILABILITY, PRODUCTS, counted, dateTime, instant, product, quantity} from './format.js';
import {mountHeldReadings} from './heldpanel.js';
import {mountMeterPanel} from './meterpanel.js';
import {baseValue} from './meters.js';
import {MissionBoardApi} from './missions.js';
import {may, partial, type Authority} from './model.js';

async function directory<T>(read:(cursor:string)=>Promise<Page<T>>, signal:AbortSignal) {
  const items:T[] = [];
  let cursor = '';
  for (let i = 0; i < 50; i++) {
    const page = await read(cursor);
    signal.throwIfAborted();
    items.push(...page.items);
    if (!page.nextCursor) return items;
    if (page.nextCursor === cursor) break;
    cursor = page.nextCursor;
  }
  throw new ApiError('unavailable');
}

export function mountFleet(doc:Document, browser:Window, api:CompanyTransport, lost:(message:string)=>void, plan:(id:string)=>void,
  agenda:(owner:Authority,id:string)=>void, service?:(owner:Authority,id:string,kind:'checklist'|'oil'|'inspection'|'orders'|'map',meter?:Meter)=>void) {
  const el = <T extends HTMLElement = HTMLElement>(id:string) => doc.getElementById('fleet-'+id) as T;
  const options = doc.createElement('div');
  options.className = 'state-actions'; options.id = 'fleet-services'; el('mission').after(options);
  const input = (id:string) => el<HTMLInputElement>(id);
  const select = (id:string) => el<HTMLSelectElement>(id);
  const form = (id:string) => el<HTMLFormElement>(id);
  const node = <K extends keyof HTMLElementTagNameMap>(tag:K, text:string) => {
    const n = doc.createElement(tag); n.textContent = text; return n;
  };
  const button = (title:string, action:()=>void) => {
    const b = node('button',title); b.type = 'button'; b.className = 'button-quiet'; b.onclick = action; return b;
  };
  const option = (value:string, label:string) => {
    const n = node('option',label); n.value = value; return n;
  };
  const error = (field:string, message:string) => {
    const item = input(field);
    item.setCustomValidity(message);
    item.setAttribute('aria-invalid','true');
    el('field-error').textContent = message;
    item.reportValidity();
  };
  const held = mountHeldReadings(doc,browser,api,lost);
  const history = mountMeterPanel(doc,browser,api,lost,(id,message)=>open(id,false,message));
  const source = new FleetApi(api), commands = new FleetCommands(source), board = new MissionBoardApi(api), employees = new EmployeeAccessApi(api);
  const root = el('panel'), controls = el<HTMLFieldSetElement>('controls');
  const can = (p:string) => may(authority,p), whole = (p:string) => can(p) && !partial(authority,p);
  let authority:Authority|undefined, scope = new AbortController(), busy = false;
  let assets:Asset[] = [], units:Unit[] = [], people:Employee[] = [], current:Asset|undefined, editing:Asset|undefined;
  let keepTanks = false, cursor = '', filter = '', sought = '', retryRead:(()=>Promise<void>)|undefined;
  let kind:Asset['kind']|undefined, listed = '';
  const labels = ['GASOLINE_REGULAR','GASOLINE_ADDITIVED','GASOLINE_PREMIUM_GRADE','ETHANOL','DIESEL_S10','DIESEL_S500'];
  for (const key of labels) select('product').append(option(key,PRODUCTS[key]));
  const status = (message:string) => { el('status').textContent = message; };
  function updateControls() {
    controls.disabled = busy || commands.pending;
    el<HTMLButtonElement>('load').disabled = controls.disabled;
    root.setAttribute('aria-busy',String(busy));
    el('retry').hidden = busy || !commands.pending && !retryRead;
    el('retry').textContent = commands.pending ? 'Reenviar a mesma operação' : 'Consultar novamente';
  }
  function resetFields() {
    for (const n of root.querySelectorAll<HTMLInputElement>('input,select')) {
      n.setCustomValidity(''); n.removeAttribute('aria-invalid');
    }
    el('field-error').textContent = '';
  }
  function clear() {
    history.clear(); held.clear(); resetProjections();
    scope.abort(); scope = new AbortController(); commands.select('');
    authority = undefined; busy = false; current = editing = undefined; retryRead = undefined;
    assets = []; units = []; people = []; cursor = filter = sought = listed = ''; kind = undefined;
    for (const f of root.querySelectorAll('form')) f.reset();
    resetFields(); input('search').value = '';
    for (const id of ['list','fields','driver','unit','assigned','heading','next','count','form-title']) el(id).replaceChildren();
    for (const id of ['controls','unit-form','form','detail','new','unit-add','more','clear']) el(id).hidden = true;
    root.hidden = true; status(''); updateControls();
  }
  function selectCompany(next?:Authority) {
    clear();
    if (!next) return;
    held.select(next);
    if (!may(next,'fleet.asset.read') && !may(next,'meter.reading.correct')) return;
    authority = next; commands.select(next.organization.id); root.hidden = false;
    const pilot = next.organization.dataMode === 'PILOT';
    input('plate').parentElement!.hidden = input('serial').parentElement!.hidden = pilot;
    input('number').required = pilot;
    input('search').placeholder = pilot ? 'Identificador ou número de frota' : 'Nome, placa ou número de frota';
    el('mode').textContent = pilot ? 'Use apenas códigos internos da frota.' : 'Ambiente de testes. Use apenas dados fictícios.';
    el('identity-help').textContent = pilot ? 'Identifique o veículo pelo número interno de frota.' : 'Informe pelo menos um identificador. A placa deve ter sete letras ou números.';
    controls.hidden = el('load').hidden = !can('fleet.asset.read');
    el('load').textContent = 'Consultar frota';
    status(can('fleet.asset.read') ? 'Consulte toda a frota ou filtre para localizar um cadastro.' : 'Seu acesso permite conferir as leituras retidas.');
  }
  async function run(work:(org:string, signal:AbortSignal)=>Promise<void>, isWrite=false) {
    if (!authority || busy || !can('fleet.asset.read') || !isWrite && commands.pending) return;
    const signal = scope.signal;
    if (isWrite) coverage.clear();
    busy = true; retryRead = undefined; updateControls();
    status(isWrite ? 'Aguardando confirmação do servidor…' : 'Consultando a empresa…');
    try {
      await work(authority.organization.id,signal);
    } catch (e) {
      if (signal.aborted) return;
      const problem = e instanceof ApiError ? e : new ApiError('unavailable');
      if (['fresh','unauthenticated'].includes(problem.kind)) { clear(); lost('Sua sessão expirou. Entre novamente.'); return; }
      if (problem.kind === 'denied') {
        clear(); root.hidden = false; el('load').hidden = true;
        status('Acesso à frota indisponível. Atualize seus acessos para continuar.'); return;
      }
      if (commands.pending) status('Sem confirmação. Reenvie a mesma operação para evitar duplicidade.');
      else if (problem.code === 'ASSET_IDENTIFIER_TAKEN') {
        status('Já existe um veículo com esse identificador.');
        if (authority?.organization.dataMode === 'PILOT') error('number','Este número de frota já está em uso.');
        else error(input('number').value ? 'number' : 'plate','Confira a placa e o número de frota. O identificador já está em uso.');
      } else if (problem.code === 'ASSIGNMENT_OVERLAP') {
        el('replace-label').hidden = false;
        status('Já existe um condutor principal nesse período. Confira o vínculo antes de substituí-lo.');
      } else if (problem.kind === 'conflict') {
        status('Outra alteração foi registrada. Consulte o veículo novamente e confira os dados antes de salvar.');
        if (current) retryRead = () => open(current!.id, true);
      } else if (problem.kind === 'invalid' && problem.fields.includes('unit_id')) {
        status('O cadastro não foi salvo.'); error('unit','Escolha uma unidade ativa da empresa.');
      } else if (problem.kind === 'invalid' && problem.fields.includes('tanks') && !el('tank').hidden) {
        status('O cadastro não foi salvo.'); error('capacity','Confira o combustível e a capacidade do tanque principal.');
      } else if (problem.kind === 'invalid' && problem.fields.includes('meters')) {
        status('Falta a leitura inicial do medidor para ativar.');
      } else if (problem.kind === 'invalid') {
        status('Confira a unidade, os identificadores, o combustível, a leitura e as datas informadas.');
      } else {
        status('Não foi possível consultar os dados. Confira a conexão e tente novamente.');
        if (!isWrite) retryRead = () => run(work);
      }
    } finally {
      if (!signal.aborted) { busy = false; updateControls(); }
    }
  }
  const capacity = reviewBox(el('list'), 'fleet-volumes', 'Planejar capacidade por combustível',
    'Tanques cadastrados nos veículos e máquinas ativos das páginas consultadas. Cada tanque flex conta uma vez. A capacidade nominal não informa nível atual nem volume a comprar.');
  const fuel = capacity.select('fuel', 'Produto compatível', { '': 'Todos os produtos' });
  const coverage = reviewBox(el('list'), 'fleet-coverage', 'Conferir vínculos de condutores por turno',
    'Escolha até 10 veículos ou máquinas ativos. A consulta verifica períodos de vínculo e não confirma disponibilidade nem autorização para dirigir.');
  const length = coverage.select('hours', 'Período a partir de agora', {8:'8 horas',12:'12 horas',24:'24 horas',168:'7 dias'});
  const choices = node('div','');
  choices.className = 'capacity-select'; choices.id = 'fleet-coverage-choices';
  coverage.actions.before(choices);
  const picked = new Set<string>();
  let generation = 0;
  function forgetCoverage() {
    generation++; coverage.clear();
    coverage.status.textContent = picked.size + ' de 10 selecionados.' + (cursor ? ' A lista tem mais páginas.' : '');
  }
  length.onchange = forgetCoverage;
  const assetName = (asset: Asset) => [asset.name,asset.fleet_number,asset.plate].filter(Boolean).join(' · ');
  function amounts(volumes: Map<string,bigint>): string {
    return Array.from(volumes, ([unit,value]) => quantity(value,unit)).join(' · ');
  }
  function drawVolumes() {
    capacity.clear();
    if (!capacity.box.open || capacity.box.hidden) return;
    const plan = tankPlan(assets, fuel.value);
    capacity.status.textContent = (plan.items.length ? amounts(plan.totals) + ' · ' + counted(plan.items.length,'cadastro compatível','cadastros compatíveis') + '.' :
      'Nenhum tanque compatível nas páginas consultadas.') + (plan.unknown ? ' Sem tanque informado em ' + counted(plan.unknown,'cadastro','cadastros') + '.' : '') +
      (cursor ? ' Há mais páginas.' : '');
    for (const {asset,volumes} of plan.items) {
      const row = capacity.row(assetName(asset), amounts(volumes));
      capacity.action(row,'Ver tanques',() => void open(asset.id),assetName(asset));
    }
  }
  fuel.onchange = capacity.box.ontoggle = drawVolumes;
  function resetProjections() {
    generation++;
    coverage.show(false); capacity.show(false); choices.replaceChildren(); picked.clear();
    fuel.replaceChildren(option('','Todos os produtos'));
  }
  function projections(changed: boolean) {
    resetProjections();
    if (changed || !listed || !can('fleet.asset.read')) return;
    const main = assets.filter(asset => asset.state === 'ACTIVE' && asset.kind !== 'IMPLEMENT');
    if (!main.length) return;
    const available = new Set(main.flatMap(a=>a.tanks.flatMap(t=>t.products)));
    for (const key of Object.keys(PRODUCTS)) if (available.has(key)) fuel.append(option(key,product(key)));
    capacity.show(true); coverage.show(true);
    for (const asset of main) {
      const line = node('label',''), box = node('input','');
      box.type = 'checkbox'; line.append(box,node('span',assetName(asset))); choices.append(line);
      box.onchange = () => {
        if (box.checked && picked.size >= 10) {
          box.checked = false; coverage.status.textContent = 'Desmarque um veículo antes de escolher outro.'; return;
        }
        if (box.checked) picked.add(asset.id); else picked.delete(asset.id);
        forgetCoverage();
      };
    }
    forgetCoverage();
  }
  const inspect = coverage.action(coverage.actions, 'Consultar cobertura', () => {
    const selected = assets.filter(a=>picked.has(a.id) && a.state === 'ACTIVE' && a.kind !== 'IMPLEMENT');
    if (!selected.length || selected.length !== picked.size || selected.length > 10) {
      coverage.status.textContent = 'Escolha ao menos um veículo ou máquina.'; return;
    }
    const request = ++generation;
    void run(async (org,signal) => {
      if (request !== generation) return;
      coverage.clear();
      const start = Date.now(), end = start + Number(length.value)*3_600_000;
      const results = [];
      for (const asset of selected) {
        const entries: Assignment[] = [];
        let after = '';
        for (let page=0; page<5; page++) {
          signal.throwIfAborted();
          const reply = await source.assignments(org, asset.id, after, signal);
          signal.throwIfAborted();
          entries.push(...reply.items); after = reply.nextCursor;
          if (!after) break;
        }
        const partial = !!after || new Set(entries.map(a=>a.assignment_id)).size !== entries.length;
        results.push({asset, window:driverWindow(entries,start,end,partial)});
      }
      if (request !== generation) return;
      coverage.status.textContent = dateTime(new Date(start).toISOString()) + ' até ' + dateTime(new Date(end).toISOString()) +
        ' · Com lacunas de vínculo em ' + results.filter(v=>v.window?.gaps.length).length +
        ' · Sem confirmação em ' + results.filter(v=>!v.window).length;
      for (const {asset,window} of results) {
        const row = coverage.row(assetName(asset), !window ? 'Consulta incompleta. Confira o cadastro.' :
          !window.gaps.length ? 'Todo o período com vínculo · ' + counted(window.coveredBy,'vínculo','vínculos') :
          'Sem vínculo de ' + window.gaps.map(g=>dateTime(g.start)+' até '+dateTime(g.end)).join(' · '));
        coverage.action(row,'Ver condutores',() => void open(asset.id),assetName(asset));
      }
      status('Vínculos consultados.');
    });
  });
  inspect.id = 'fleet-coverage-read';
  function displayList() {
    const list = el('list');
    list.replaceChildren();
    const unitNames = new Map(units.map(unit => [unit.id, unit.name]));
    for (const asset of assets) {
      const label = [asset.name, asset.fleet_number, asset.plate].filter(Boolean).join(' · ');
      const row = node('li',''), details = node('span',''), chip = node('span',STATES[asset.state]);
      chip.className = 'portal-chip';
      if (asset.state === 'ACTIVE') chip.dataset.tone = 'ok';
      if (asset.state === 'DRAFT') chip.dataset.tone = 'wait';
      const subtitle = [KINDS[asset.kind], asset.category.label, unitNames.get(asset.unit_id)].filter(Boolean).join(' · ');
      details.append(node('strong',label),node('small',subtitle));
      const openRow = button('',()=>void open(asset.id));
      openRow.className = '';
      openRow.setAttribute('aria-label','Abrir '+label+' · '+subtitle+' · '+STATES[asset.state]);
      openRow.append(details,chip);
      if (current?.id === asset.id && !el('detail').hidden) row.setAttribute('aria-current','true');
      row.append(openRow);
      list.append(row);
    }
    if (!assets.length && listed) {
      list.append(node('li',sought || filter || kind ? 'Nenhum resultado nesta consulta.' :
        partial(authority,'fleet.asset.read') ? 'Nenhum veículo na parte da empresa que você acompanha.' : 'Nenhum veículo cadastrado.'));
    }
    filterChanged();
  }
  function filterChanged() {
    const search = input('search').value.trim(), state = select('state').value, type = select('type-filter').value;
    el('clear').hidden = !(search || state || type || sought || filter || kind);
    const changed = search !== sought || state !== filter || type !== (kind ?? '');
    projections(changed);
    el('more').hidden = changed || !cursor;
    if (changed && listed) {
      el('count').textContent = 'Filtros alterados. Use “Filtrar frota” para atualizar a lista.';
      return;
    }
    el('count').textContent = listed && assets.length ? assets.length + (assets.length === 1 ? ' cadastro carregado' : ' cadastros carregados') +
      (cursor ? ' · Há mais resultados' : '') + ' · Consulta em ' + listed : '';
  }
  async function load(more=false) {
    const state = more ? filter : select('state').value, search = more ? sought : input('search').value.trim();
    const type = more ? kind : (select('type-filter').value || undefined) as Asset['kind']|undefined;
    await run(async (org,signal) => {
      if (!more) {
        history.clear();
        current = undefined;
        el('detail').hidden = true;
        assets = []; cursor = listed = ''; resetProjections();
        el('list').replaceChildren(); el('count').textContent = '';
        el('more').hidden = true;
      }
      const page = await source.assets(org,state,more ? cursor : '',signal,type,search);
      signal.throwIfAborted();
      if (whole('org.settings.read') && !more) {
        const fresh = await directory(c=>source.units(org,c,signal),signal);
        signal.throwIfAborted(); units = fresh;
      }
      const seen = new Set(assets.map(a=>a.id));
      assets = more ? [...assets,...page.items.filter(x=>!seen.has(x.id))] : page.items;
      cursor = page.nextCursor; filter = state; sought = search; kind = type;
      listed = dateTime(new Date().toISOString());
      el('load').textContent = 'Atualizar frota';
      el('new').hidden = !whole('fleet.asset.manage') || !units.length;
      el('unit-add').hidden = !can('org.structure.manage');
      displayList();
      status(!assets.length && !filter && !sought && !kind && !el('new').hidden ? 'Cadastre o primeiro veículo para planejar uma missão.' :
        whole('fleet.asset.manage') && !units.length ? 'É preciso ter acesso a uma unidade ativa para cadastrar um veículo.' :
        assets.length ? '' : 'Confira os filtros ou consulte toda a frota.');
    });
  }
  function setUnits(selected:string) {
    select('unit').replaceChildren(option('','Selecione uma unidade'), ...units.map(u=>option(u.id,[u.name,u.code].filter(Boolean).join(' · '))));
    // A member of one part of the company keeps the unit without listing the others.
    if (selected && !units.some(u=>u.id===selected)) select('unit').append(option(selected,'Unidade atual'));
    select('unit').value = selected || (units.length === 1 ? units[0].id : '');
  }
  // An implement has no tank and no meter; a machine usually counts hours.
  function shape() {
    const implement = select('type').value === 'IMPLEMENT';
    el('tank').hidden = keepTanks || implement; el('keep-tanks').hidden = !keepTanks || implement;
    input('capacity').disabled = select('product').disabled = keepTanks || implement;
    select('basis').parentElement!.hidden = implement;
  }
  function editor(asset?:Asset) {
    history.clear();
    editing = asset;
    resetFields(); form('form').reset();
    el('form').hidden = false; el('detail').hidden = true;
    el('form-title').textContent = asset ? 'Editar '+asset.name : 'Novo cadastro na frota';
    el('save').textContent = asset ? 'Salvar alterações' : 'Salvar rascunho';
    setUnits(asset?.unit_id ?? '');
    select('unit').disabled = Boolean(asset && asset.state !== 'DRAFT');
    // The kind is fixed once the record has operations, so only a draft offers it.
    select('type').value = asset?.kind ?? 'VEHICLE'; select('type').disabled = Boolean(asset && asset.state !== 'DRAFT');
    select('basis').value = asset?.usage_basis ?? 'DISTANCE';
    input('name').value = asset?.name ?? ''; input('category').value = asset?.category.label ?? '';
    input('number').value = asset?.fleet_number ?? ''; input('plate').value = asset?.plate ?? '';
    input('serial').value = asset?.serial_number ?? '';
    const tank = asset?.tanks[0];
    const keep = Boolean(asset && tank && (asset.tanks.length !== 1 || tank.role !== 'MAIN' ||
      tank.products.length !== 1 || !labels.includes(tank.products[0]) || tank.unit !== 'L'));
    keepTanks = keep; shape();
    if (tank && !keep) {
      input('capacity').value = String(Number(tank.capacity_milli)/1000).replace('.',',');
      select('product').value = tank.products[0];
    }
    el('form-title').focus();
  }
  function driverOptions() {
    const multi = select('kind').value !== 'PRIMARY';
    select('driver').multiple = multi;
    select('driver').replaceChildren(...people.filter(p=>p.state === 'ACTIVE').map(p=>
      option(p.id,[p.displayName || 'Sem nome',p.registrationNumber,p.accessState === 'ACTIVE' ? 'Acesso ativo' : 'Sem acesso ativo'].filter(Boolean).join(' · '))));
    if (!multi) { select('driver').prepend(option('','Selecione um condutor')); select('driver').value = ''; }
    input('until').required = select('kind').value === 'TEMPORARY';
    el('replace-label').hidden = multi || el('assigned').dataset.primary !== 'yes'; input('replace').checked = false;
  }
  function displayAssignments(asset:Asset, list:Assignment[]) {
    const box = el('assigned'); box.replaceChildren();
    box.dataset.primary = list.some(a=>a.kind === 'PRIMARY' && a.state === 'ACTIVE') ? 'yes' : 'no';
    for (const a of list) {
      const person = people.find(p=>p.id===a.employee_id);
      const label = person?.displayName || 'Condutor cadastrado';
      const row = node('li',[label,ROLES[a.kind],PERIODS[a.state],dateTime(a.valid_from),a.valid_to ? 'até '+dateTime(a.valid_to) : ''].filter(Boolean).join(' · '));
      if (can('fleet.asset.assign') && a.state !== 'ENDED') {
        row.append(button('Encerrar vínculo de '+label,()=>{
          if (browser.confirm('Encerrar o vínculo de '+label+' com '+asset.name+'? A viagem em andamento será preservada.'))
            void save({type:'end',asset:asset.id,assignment:a.assignment_id,reason:''});
        }));
      }
      box.append(row);
    }
    if (!list.length) box.append(node('li','Nenhum vínculo registrado.'));
    form('assign').reset(); driverOptions();
    el('assign').hidden = !can('fleet.asset.assign') || !people.length || !['ACTIVE','INACTIVE'].includes(asset.state);
  }
  async function open(id:string, preserve=false, message='') {
    await run(async (org,signal)=>{
      history.clear();
      const [asset,meters,assigned,staff,now] = await Promise.all([
        source.detail(org,id,signal),
        directory(c=>source.meters(org,id,c,signal),signal),
        directory(c=>source.assignments(org,id,c,signal),signal),
        can('idn.employee.read') ? directory(c=>employees.employees(org,'ACTIVE',c,signal),signal) : [],
        board.availability(org,id,signal),
      ]);
      signal.throwIfAborted();
      current = asset; people = staff;
      // Opening a row keeps the order, filters and the user's place in the list.
      if ((filter && asset.state !== filter) || (kind && asset.kind !== kind)) assets = assets.filter(x=>x.id!==id);
      else if (assets.some(x=>x.id===id)) assets = assets.map(x=>x.id===id ? asset : x);
      else if (!sought && listed) assets = [asset,...assets];
      const step = nextStep(asset,meters,assigned), manage = can('fleet.asset.manage');
      if (preserve && editing?.id === id) {
        // The user decides whether to reapply the form after seeing the current revision.
        if (browser.confirm('A revisão atual é '+asset.revision+' ('+asset.name+'). Manter os campos digitados para conferir antes de salvar?')) {
          editing = asset;
          status('Confira as alterações antes de salvar sobre a revisão atual.');
          return;
        }
      }
      el('form').hidden = true; editing = undefined;
      el('detail').hidden = false; el('heading').textContent = asset.name;
      displayList();
      const rows = [
        ['Situação',STATES[asset.state]+' · Revisão '+asset.revision],
        ['Disponibilidade agora',(AVAILABILITY[now.availability] ?? 'Não confirmada')+(now.missing.length ? ' (consulta incompleta)' : '')],
        ['Tipo',KINDS[asset.kind] + (asset.kind === 'IMPLEMENT' ? '' : asset.usage_basis === 'HOURS' ? ' · uso medido em horas' : ' · uso medido em quilômetros')],
        ['Categoria',asset.category.label],
        ['Identificadores',[asset.fleet_number,asset.plate,asset.serial_number].filter(Boolean).join(' · ')],
        ['Unidade',units.find(u=>u.id===asset.unit_id)?.name || (asset.unit_id ? 'Vinculada' : 'Pendente')],
        ...(asset.kind === 'IMPLEMENT' ? [] : [['Tanques',asset.tanks.map(t=>t.products.map(product).join(' / ')+' · '+quantity(t.capacity_milli,t.unit)).join(' • ') || 'Nenhum tanque registrado']]),
        ['Medidores',meters.map(m=>m.label+(m.removed_at ? ' (removido)' : ' (em uso)')).join(' · ') || 'Nenhum medidor em uso'],
      ];
      el('fields').replaceChildren(...rows.flatMap(([key,value])=>[node('dt',key),node('dd',value)]));
      el('edit').hidden = !manage || !units.length && asset.state === 'DRAFT' || !['DRAFT','ACTIVE','INACTIVE'].includes(asset.state);
      el('meter-form').hidden = step !== 'meter' || !manage;
      const hours = meterOf(asset) === 'HOUR_METER';
      el('meter-label').textContent = hours ? 'Horímetro atual em horas' : 'Hodômetro atual em quilômetros';
      el('meter-help').textContent = (hours ? 'Use horas com decimais, como 1250,5, ou horas e minutos, como 1250:30.' : 'Use até três casas decimais, sem separador de milhar.') +
        ' A leitura será registrada com a hora e o fuso deste dispositivo.';
      el('activate').hidden = step !== 'activate' || !manage;
      el('mission').hidden = step !== 'mission' || !whole('trip.mission.manage');
      options.replaceChildren();
      if (service && asset.state === 'ACTIVE' && authority) {
        const owner = authority, meter = meters.find(v => v.kind === 'ODOMETER' && !v.removed_at);
        const actions = [
          ['checklist','Checklist de saída',true],
          ['inspection','Programar revisão',can('maint.plan.manage')],
          ['oil','Troca de óleo',asset.kind !== 'IMPLEMENT' && can('maint.plan.manage')],
          ['orders','Ordens de serviço',can('maint.workorder.manage')],
          ['map','Ver no mapa',whole('gps.location.read_live')],
        ] as const;
        for (const [kind,title,visible] of actions) if (visible) {
          const n = doc.createElement('button'); n.type = 'button'; n.id = 'fleet-service-' + kind;
          n.className = 'button-quiet'; n.textContent = title;
          n.onclick = () => { if (owner === authority && asset === current) service(owner, id, kind, meter); };
          options.append(n);
        }
      }
      options.hidden = !options.childElementCount;
      history.open(authority!,asset,meters);
      displayAssignments(asset,assigned);
      el('next').hidden = !step || (!manage && ['edit','meter','activate'].includes(step)) ||
        step === 'assign' && !can('fleet.asset.assign');
      const copy = {
        edit:'Complete a unidade e o tanque no cadastro para continuar.',
        meter:meterOf(asset) === 'HOUR_METER' ? 'Registre o horímetro antes de ativar.' : 'Registre o hodômetro antes de ativar o veículo.',
        activate:asset.kind === 'IMPLEMENT' ? 'Ative o implemento para poder engatá-lo.' : 'Ative o veículo para liberar o vínculo de condutores.',
        assign:people.some(p=>p.accessState==='ACTIVE') ? 'Vincule um condutor com acesso ativo para preparar a missão.' : 'Convide um motorista na seção Funcionários e convites. Após o aceite, atualize a frota.',
        mission:'Há um vínculo em vigor. A elegibilidade do condutor e a disponibilidade do veículo serão conferidas na missão.',
      };
      el('next').textContent = step ? copy[step] : '';
      status(message || 'Cadastro atualizado pelo servidor.');
      el('heading').focus();
    });
  }
  async function save(action?:Action) {
    let confirmed:{id:string; action:Action}|undefined;
    const signal = scope.signal;
    await run(async ()=>{
      confirmed = action ? await commands.submit(action) : await commands.retry();
    },true);
    if (signal.aborted || !confirmed) return;
    const {id,action:sent} = confirmed;
    if (sent.type === 'unit') {
      form('unit-form').reset(); el('unit-form').hidden = true;
      await load();
      if (!signal.aborted && units.some(u=>u.id===id)) {
        if (!el('form').hidden && !select('unit').disabled) setUnits(id);
        status('Unidade cadastrada.');
      }
      return;
    }
    if (sent.type === 'create' || sent.type === 'change') {
      el('form').hidden = true; form('form').reset(); editing = undefined;
    }
    if (sent.type === 'meter') form('meter-form').reset();
    el('detail').hidden = true;
    const copy = {create:'Rascunho salvo.',change:'Cadastro salvo.',meter:'Leitura inicial registrada.',
      activate:current?.kind === 'VEHICLE' ? 'Veículo ativado.' : 'Cadastro ativado.',assign:'Vínculo confirmado.',end:'Vínculo encerrado.'};
    await open(id,false,copy[sent.type]);
    if (!signal.aborted && retryRead) status(copy[sent.type]+' Consulte novamente para atualizar a tela.');
  }
  root.addEventListener('input', resetFields);
  el('load').onclick = () => void load();
  el('more').onclick = () => void load(true);
  el('retry').onclick = () => { if (commands.pending) void save(); else void retryRead?.(); };
  form('filter').onsubmit = event => { event.preventDefault(); void load(); };
  form('filter').oninput = () => {
    // An edited query is a new read, so its retry must not replay the previous filters.
    if (retryRead && !commands.pending) {
      retryRead = undefined;
      updateControls();
      status('Use “Filtrar frota” para consultar os novos filtros.');
    }
    filterChanged();
  };
  form('filter').onchange = filterChanged;
  el('clear').onclick = async () => {
    form('filter').reset(); el('clear').hidden = true;
    const signal = scope.signal;
    await load();
    if (!signal.aborted) input('search').focus();
  };
  el('back').onclick = () => (el('list').querySelector<HTMLButtonElement>('[aria-current] button') ?? input('search')).focus();
  el('agenda').onclick = () => { if (authority && current && !controls.disabled) agenda(authority,current.id); };
  el('new').onclick = () => editor();
  el('edit').onclick = () => { if (current) editor(current); };
  el('unit-add').onclick = () => { el('unit-form').hidden = false; input('unit-name').focus(); };
  form('unit-form').onsubmit = event => {
    event.preventDefault();
    void save({type:'unit',name:input('unit-name').value,code:input('unit-code').value});
  };
  form('form').onsubmit = event => {
    event.preventDefault();
    const pilot = authority?.organization.dataMode === 'PILOT';
    const fleet_number = input('number').value, plate = pilot ? '' : input('plate').value, serial_number = pilot ? '' : input('serial').value;
    if (pilot && !fleet_number.trim()) return error('number','Informe o número interno de frota.');
    if (![fleet_number,plate,serial_number].some(x=>x.trim())) return error('number','Informe o número de frota, a placa ou o número de série.');
    if (plate && !/^[a-zA-Z0-9]{7}$/.test(plate.replace(/[ -]/g,''))) return error('plate','Use sete letras ou números na placa.');
    const category = input('category').value;
    if (!category.trim()) return error('category','Informe a categoria.');
    const kind = select('type').value as Asset['kind'];
    let tanks: Pick<Asset['tanks'][number],'role'|'capacity_milli'|'products'>[];
    if (kind === 'IMPLEMENT') tanks = [];
    else if (keepTanks) tanks = editing!.tanks.map(({role,capacity_milli,products})=>({role,capacity_milli,products}));
    else {
      try {
        const capacity_milli = thousandths(input('capacity').value);
        if (capacity_milli === '0') throw new ApiError('invalid');
        tanks = [{role:'MAIN',capacity_milli,products:[select('product').value]}];
      } catch { return error('capacity','Informe uma capacidade positiva com até três casas decimais.'); }
    }
    const profile = {
      kind, name:input('name').value, fleet_number, plate, serial_number,
      usage_basis:select('basis').value, unit_id:select('unit').value,
      category:category === editing?.category.label ? {existing_id:editing.category.id} : {new_label:category},
      tanks, expected_consumption:(editing?.expected_consumption ?? []).map(({product,basis,value,source,date})=>({product,basis,value,source,date})),
    };
    void save(editing ? {type:'change',asset:editing.id,revision:editing.revision,profile} : {type:'create',profile});
  };
  form('meter-form').onsubmit = event => {
    event.preventDefault();
    if (!current) return;
    const now = new Date();
    try {
      const kind = meterOf(current), value = kind === 'HOUR_METER' ? baseValue(kind,input('meter').value) : thousandths(input('meter').value);
      void save({type:'meter',asset:current.id,revision:current.revision,kind,value,reading:crypto.randomUUID(),
        instant:now.toISOString(),zone:Intl.DateTimeFormat().resolvedOptions().timeZone,offset:-now.getTimezoneOffset()*60});
    } catch { error('meter',meterOf(current) === 'HOUR_METER' ? 'Informe as horas, como 1250,5 ou 1250:30.' : 'Informe a leitura sem separador de milhar e com até três casas decimais.'); }
  };
  el('activate').onclick = () => {
    if (current) void save({type:'activate',asset:current.id,revision:current.revision});
  };
  select('kind').onchange = driverOptions;
  select('type').onchange = () => { select('basis').value = select('type').value === 'MACHINE' ? 'HOURS' : 'DISTANCE'; shape(); };
  form('assign').onsubmit = event => {
    event.preventDefault();
    if (!current) return;
    const ids = Array.from(select('driver').selectedOptions,o=>o.value);
    if (!ids.length || ids.length > 100) return error('driver','Escolha de uma a cem pessoas.');
    const replace = input('replace').checked;
    if (replace && !browser.confirm('Substituir o condutor principal de '+current.name+' a partir de agora?')) return;
    void save({type:'assign',asset:current.id,people:ids,kind:select('kind').value as Assignment['kind'],replace,
      reason:input('reason').value,until:instant(input('until').value)});
  };
  el('mission').onclick = () => { if (current) plan(current.id); };
  return {select:selectCompany,clear,held};
}
