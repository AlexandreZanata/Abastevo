import { type Authority, may, partial } from './model.js';
import { reviewBox, intervalLabel } from './dispatchreview.js';
import { missionChip } from './overview.js';
import { AVAILABILITY, counted, dateTime } from './format.js';
import { type BoardState, type Mission, type MissionSource, type MissionState, type LoadKind, MissionBoardController, READINESS, MAX_COMPARED, missionCollisions, sharedDepartures, repeatDraft, visibleMissions, bookedWindow, missionStateLabel } from './missions.js';

// EMP-TRIP-022 DOM for the mission board (SCR-TRIP-03) and the vehicle agenda
// list view (SCR-FLEET-06, EDR-306). Every label is fixed pt-BR copy over the
// server's own vocabulary; unknown values are never echoed as status.
const CAUSES: Record<string, string> = { LIFECYCLE: 'Situação do cadastro do ativo', ACTIVE_USE: 'Viagem em andamento', MAINTENANCE_HOLD: 'Manutenção', BLOCK: 'Bloqueio', RESERVATION: 'Reserva', CHECKLIST_RUN: 'Checklist bloqueante', INCIDENT_REPORT: 'Ocorrência que impede o uso', MAINTENANCE_OVERDUE: 'Manutenção preventiva vencida' };
const MISSING: Record<string, string> = { ACTIVE_USE: 'viagens em andamento', MAINTENANCE_HOLD: 'manutenções', CHECKLIST_RUN: 'checklists bloqueantes' };
const RESERVATIONS: Record<string, string> = { REQUESTED: 'Solicitada', CONFIRMED: 'Confirmada', FULFILLED: 'Utilizada', CANCELLED: 'Cancelada', NO_SHOW: 'Não utilizada', EXPIRED: 'Expirada' };
const BLOCKS: Record<string, string> = { ADMINISTRATIVE: 'Administrativo', SAFETY: 'Segurança', DOCUMENT: 'Documentação', INVESTIGATION: 'Apuração', LENT_OUT: 'Emprestado' };
const WARNINGS: Record<string, string> = { ASSET_UNAVAILABLE: 'a pessoa designada não poderia iniciar com este veículo no início planejado', ASSET_BUSY: 'o veículo estará ocupado no início planejado' };
const LOADS: Record<LoadKind, string> = { NONE: 'Sem carga', CARGO: 'Carga', PASSENGERS: 'Passageiros' };
const PLAN: MissionState[] = ['DRAFT', 'PLANNED', 'ASSIGNED', 'DECLINED'];
const ASSIGN: MissionState[] = ['DRAFT', 'PLANNED', 'ASSIGNED', 'ACCEPTED', 'DECLINED'];
const VEHICLE: MissionState[] = ['PLANNED', 'ASSIGNED', 'ACCEPTED', 'DECLINED'];

export function mountMissionBoard(doc: Document, browser: Window, source: MissionSource, sessionLost?: (message: string) => void): { select(authority?: Authority): void; clear(): void; inspect(id: string): Promise<void>; planFor(id: string): Promise<void> } {
  const el = <T extends HTMLElement>(id: string): T => { const node = doc.getElementById(id); if (!node) throw new Error('Mission board is incomplete'); return node as T; };
  const input = (id: string): HTMLInputElement => el<HTMLInputElement>(id);
  const select = (id: string): HTMLSelectElement => el<HTMLSelectElement>(id);
  let identity = '', shown = '', focused = '', lastPhase = '';
  const controller = new MissionBoardController(source, render, sessionLost);
  // The draft is cleared only after the server acknowledged the new mission.
  controller.created = () => { el<HTMLFormElement>('mission-create-form').reset(); };
  const zone = (() => { try { return Intl.DateTimeFormat().resolvedOptions().timeZone; } catch { return 'UTC'; } })();
  const when = dateTime;
  const node = <K extends keyof HTMLElementTagNameMap>(tag: K, value: string): HTMLElementTagNameMap[K] => { const item = doc.createElement(tag); item.textContent = value; return item; };
  const option = (value: string, label: string): HTMLOptionElement => { const item = node('option', label); item.value = value; return item; };
  // Built here because the page document is at its size budget.
  const reserve = node('form', ''), reserved = node('p', ''), booking = node('fieldset', ''), purpose = node('input', ''), purposeLabel = node('label', 'Finalidade da reserva');
  const reserveHelp = node('p', 'Pede o veículo da missão para o horário planejado. O pedido só vale depois que um responsável o confirmar em “Situação e agenda dos veículos”; até lá, o veículo continua livre para outras reservas.');
  const reserveSubmit = node('button', 'Pedir reserva');
  reserve.id = 'mission-reserve-form'; reserve.autocomplete = 'off'; reserved.id = 'mission-reserved'; reserved.className = reserveHelp.className = 'field-help';
  purpose.id = purposeLabel.htmlFor = 'reserve-purpose'; purpose.maxLength = 280; purpose.required = true; reserveHelp.id = 'reserve-help'; purpose.setAttribute('aria-describedby', 'reserve-help');
  reserveSubmit.id = 'mission-reserve-submit'; reserveSubmit.type = 'submit'; reserveSubmit.className = 'button-quiet';
  booking.append(node('legend', 'Reserva do veículo'), purposeLabel, purpose, reserveHelp, reserveSubmit); reserve.append(booking);
  el('mission-cancel-form').before(reserved, reserve);
  const qualifications=node('details',''),assess=node('button','Conferir qualificações e substitutos');
  const rules=node('form',''),category=node('select',''),courses=node('input',''),requirementHelp=node('p','');
  const matches=node('ul',''),qualificationStatus=node('p',''),saveRule=node('button','Salvar requisitos e conferir');
  qualifications.id='mission-qualifications';qualifications.append(node('summary','Qualificações da missão'));
  assess.type='button';assess.id='mission-assess';assess.className='button-quiet';
  assess.onclick=()=>{void controller.checkQualifications();};
  const criteria=node('div','');criteria.className='field-grid';
  const ruleField=(name:string,title:string,item:HTMLInputElement|HTMLSelectElement)=>{
    const group=node('div',''),label=node('label',title);
    label.htmlFor=item.id='mission-'+name;group.append(label,item);criteria.append(group);
  };
  category.append(option('','Sem categoria exigida'));
  for(const name of ['ACC','A','B','C','D','E'])category.append(option(name,name));
  ruleField('category','Categoria de CNH exigida pela empresa',category);
  courses.maxLength=329;courses.autocomplete='off';
  ruleField('courses','Códigos das capacitações, separados por vírgula',courses);
  requirementHelp.className='field-help';qualificationStatus.setAttribute('role','status');
  saveRule.type='submit';saveRule.className='button-quiet';saveRule.id='mission-save-requirements';
  rules.append(requirementHelp,criteria,node('p','Use os mesmos códigos registrados em Pessoas. Deixe ambos os campos em branco para remover as exigências.'),saveRule);
  rules.onsubmit=e=>{
    e.preventDefault();
    if(!controller.state.requirement||!browser.confirm('Aplicar estes requisitos a todas as missões deste veículo ou equipamento com o mesmo tipo de carga?'))return;
    void controller.checkQualifications({category:category.value,courses:courses.value.trim()?courses.value.split(',').map(v=>v.trim().toUpperCase()):[],operation:browser.crypto.randomUUID()});
  };
  matches.className='record-list';
  qualifications.append(node('p','Confere a validade durante toda a missão. A orientação complementa a decisão de quem faz a escala.'),assess,qualificationStatus,rules,matches);
  el('mission-assign-form').before(qualifications);
  let shownRule:BoardState['requirement'];
  function readiness(state:BoardState) {
    const {selected,requirement:r,authority}=state;
    qualifications.hidden=!selected?.assetId||!ASSIGN.includes(selected.state)||authority?.organization.dataMode!=='SYNTHETIC'||
      !authority.permissions?.includes('maint.plan.manage')||!authority.permissions?.includes('trip.mission.manage');
    qualifications.inert=controller.pendingWrite||state.stale;
    matches.replaceChildren();rules.hidden=!r?.enabled;qualificationStatus.textContent='';
    if(!r||qualifications.hidden||!selected){
      shownRule=undefined;rules.reset();requirementHelp.textContent='';
      if(qualifications.hidden)qualifications.open=false;
      return;
    }
    if(!r.enabled){qualificationStatus.textContent='O controle de habilitação está desligado. Confira as configurações em Pessoas.';return;}
    if(shownRule!==r){category.value=r.category;courses.value=r.courses.join(', ');shownRule=r;}
    requirementHelp.textContent=[assetLabel(r.asset_id),{CARGO:'Carga',PASSENGERS:'Passageiros',NONE:'Sem carga'}[r.load_kind],
      'Regras da empresa para este ativo e tipo de transporte. A categoria é conferida exatamente como cadastrada.'].join(' · ');
    const rows=state.assignees.slice().sort((a,b)=>Number(b.readiness==='QUALIFIED')-Number(a.readiness==='QUALIFIED'));
    const eligible=rows.filter(a=>a.id!==selected.assigneeId&&a.readiness==='QUALIFIED');
    qualificationStatus.textContent=eligible.length+' substituto(s) com requisitos atendidos nesta consulta.'+(state.assigneeCursor?' Há mais pessoas disponíveis.':'');
    for(const person of rows){
      const item=node('li','');
      item.append(node('strong',personLabel(state,person.id)),node('p',person.readiness?READINESS[person.readiness]:'Sem avaliação'));
      if(person.id===selected.assigneeId)item.append(node('span','Já na escala'));
      else if(person.readiness==='QUALIFIED'){
        const choose=node('button','Selecionar para a escala');choose.type='button';choose.className='button-quiet';
        choose.onclick=()=>{const field=select('assign-employee');field.value=person.id;field.focus();};
        item.append(choose);
      }
      matches.append(item);
    }
  }
  let vehiclesById = new Map<string, string>();
  function assetLabel(id: string): string {
    if (!id) return 'Sem veículo';
    return vehiclesById.get(id) ?? 'Veículo vinculado (fora da lista de veículos ativos)';
  }
  const filters = el<HTMLFormElement>('mission-filters'), search = input('mission-search'), day = input('mission-day');
  const situation = select('mission-filter-state'), sort = select('mission-sort');
  for (const [value, label] of Object.entries({
    '': 'Todas', OPEN: 'Em aberto', DRAFT: 'Rascunho', PLANNED: 'Planejada', ASSIGNED: 'Aguardando resposta',
    ACCEPTED: 'Aceita', DECLINED: 'Recusada', IN_PROGRESS: 'Em andamento', COMPLETED: 'Concluída', CANCELLED: 'Cancelada',
  })) situation.append(option(value, label));
  const list = el('mission-list'), count = el('mission-count');
  const collisions = reviewBox(filters, 'mission-collisions', 'Conferir conflitos de escala',
    'Compara os horários das missões abertas nas páginas consultadas, antes dos filtros abaixo. Mostra um exemplo por saída e recurso. Não confirma reservas.');
  const resource = collisions.select('resource', 'Conflito de', { '': 'Pessoa ou veículo', person: 'Pessoa designada', asset: 'Veículo' });
  const departures = reviewBox(filters, 'mission-departures', 'Combinar saídas para o mesmo destino',
    'Compare saídas futuras das páginas consultadas com a mesma unidade, destino informado e tipo de carga. Confirme o endereço, as vagas e a rota antes de decidir.');
  const margin = departures.select('minutes', 'Diferença máxima entre partidas', { 15: '15 minutos', 30: '30 minutos', 60: '1 hora', 120: '2 horas' });
  const inspect = (id: string) => { focused = ''; void controller.select(id); };
  function showDispatch() {
    const state = controller.state, enabled = !!state.authority && !!state.listedAt && state.missions.length > 0;
    const more = state.cursor ? ' Há mais missões disponíveis.' : '';
    if (collisions.show(enabled) && collisions.box.open) {
      const conflicts = missionCollisions(state.missions).filter(item => !resource.value || resource.value === item.reason);
      collisions.status.textContent = counted(conflicts.length, 'conflito', 'conflitos') + ' de horário nas páginas consultadas.' + more;
      for (const {first, second, reason, duration} of conflicts) {
        const title = reason === 'person' ? 'Mesma pessoa' : assetLabel(second.assetId);
        const row = collisions.row(title + ' · ' + intervalLabel(duration) + ' em comum',
          first.title + ' e ' + second.title + ' · Sobreposição a partir de ' + when(second.startsAt));
        for (const item of [first,second]) collisions.action(row, 'Revisar ' + item.title, () => inspect(item.id),
          when(item.startsAt) + ' · ' + assetLabel(item.assetId));
      }
    }
    if (departures.show(enabled) && departures.box.open) {
      const groups = sharedDepartures(state.missions, Number(margin.value));
      departures.status.textContent = counted(groups.length, 'grupo', 'grupos') + ' para conferir.' + more;
      for (const {items, passengers} of groups) {
        const plan = items[0].plan!;
        const load = passengers ? counted(passengers, 'passageiro previsto', 'passageiros previstos') : plan.load === 'CARGO' ? 'Com carga' : 'Sem carga informada';
        const row = departures.row(plan.destinationText || 'Mesma unidade de destino', items.length + ' saídas · ' + load);
        for (const m of items) {
          departures.child(row, 'p', when(m.startsAt) + ' · ' + assetLabel(m.assetId) +
            (m.plan?.load === 'PASSENGERS' ? ' · ' + counted(m.plan.passengers, 'passageiro', 'passageiros') : ''));
          departures.action(row, 'Conferir ' + m.title, () => inspect(m.id), when(m.startsAt));
        }
      }
    }
    for (const panel of [collisions, departures]) panel.box.inert = state.phase === 'loading' || controller.pendingWrite;
  }
  resource.onchange = margin.onchange = showDispatch;
  for (const panel of [collisions, departures]) panel.box.ontoggle = () => { if (panel.box.open) showDispatch(); };

  const copy = reviewBox(el('mission-warning'), 'mission-again', 'Repetir missão em outra data',
    'Reaproveita título, duração e veículo ativo no formulário de nova missão. Cada missão pede seu próprio planejamento, condutor, aceite e reserva.');
  const wrap = copy.child(copy.controls, 'div');
  copy.child(wrap, 'label', 'Nova saída · ' + zone).htmlFor = 'mission-again-start';
  const departure = copy.child(wrap, 'input');
  departure.id = 'mission-again-start'; departure.type = 'datetime-local';
  const localInput = (iso: string) => {
    const date = new Date(iso);
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0,16);
  };
  const prepare = copy.action(copy.actions, 'Preparar nova missão', () => {
    const { selected, assets, authority, stale } = controller.state;
    if (!selected || !assets || stale || controller.pendingWrite || !authority?.permissions?.includes('trip.mission.manage')) return;
    const draft = repeatDraft(selected, departure.value, assets);
    if (!draft || Date.parse(draft.startsAt) <= Date.now() || localInput(draft.startsAt) !== departure.value) {
      copy.status.textContent = 'Escolha um horário futuro válido para a saída.'; departure.focus(); return;
    }
    if (['mission-title','mission-start','mission-end'].some(k => input(k).value) || select('mission-vehicle').value) {
      if (!browser.confirm('Substituir os campos já preenchidos em Nova missão?')) return;
    }
    const exact = localInput(draft.endsAt);
    input('mission-title').value = draft.title;
    select('mission-vehicle').value = draft.assetId;
    input('mission-start').value = departure.value;
    // Do not round sub-minute durations or change the instant on a DST fold.
    input('mission-end').value = local(exact) === draft.endsAt ? exact : '';
    input('mission-end').setCustomValidity('');
    el<HTMLDetailsElement>('mission-create').open = true;
    el('mission-zone').textContent = 'Confira os dados antes de criar a missão. Horários em ' + zone + '.' +
      (!input('mission-end').value ? ' Confira e informe o fim. O horário original não cabe no campo de minutos.' : '') +
      (!draft.assetId ? ' Escolha um veículo ativo.' : '');
    input('mission-title').focus();
  });
  prepare.id = 'mission-again-prepare';
  function displayList(state: BoardState) {
    list.replaceChildren();
    count.textContent = '';
    filters.hidden = !state.listedAt;
    el('mission-clear').hidden = true;
    if (!state.listedAt) {
      filters.reset();
      return;
    }
    const matches = visibleMissions(state.missions, vehiclesById, {
      text: search.value, day: day.value, state: situation.value, sort: sort.value,
    });
    el('mission-clear').hidden = !(search.value || day.value || situation.value || sort.value);
    const more = state.cursor ? ' Use “Mais missões” para incluir a próxima página.' : '';
    const unit = state.missions.length === 1 ? ' missão carregada.' : ' missões carregadas.';
    count.textContent = matches.length + ' de ' + state.missions.length + unit + more;
    if (!matches.length) {
      const empty = state.missions.length || state.cursor ? 'Nenhum resultado nesta consulta. Ajuste os filtros.' :
        partial(state.authority, 'trip.mission.manage') ? 'Nenhuma missão no seu alcance.' :
        state.assets?.length ? 'Nenhuma missão. Abra “Nova missão” para planejar a primeira.' : 'Nenhuma missão nesta consulta.';
      list.append(node('li', empty));
    }
    for (const m of matches) {
      const item = node('li', ''), open = node('button', 'Abrir missão');
      open.setAttribute('aria-label', 'Abrir ' + m.title);
      open.type = 'button';
      open.className = 'button-quiet';
      open.onclick = () => { focused = ''; void controller.select(m.id); };
      if (state.selected?.id === m.id) item.setAttribute('aria-current', 'true');
      const summary = node('div', '');
      summary.append(node('strong', m.title), node('p', when(m.startsAt) + ' até ' + when(m.endsAt)),
        node('p', assetLabel(m.assetId) + ' · Revisão ' + m.revision));
      item.append(summary, missionChip(doc, m), open);
      list.append(item);
    }
  }
  filters.onsubmit = event => { event.preventDefault(); displayList(controller.state); };
  // A text field also fires change on blur. Rebuilding the list then would
  // remove the pressed button before the browser could dispatch its click.
  search.oninput = day.oninput = () => displayList(controller.state);
  situation.onchange = sort.onchange = () => displayList(controller.state);
  el('mission-clear').onclick = () => { filters.reset(); displayList(controller.state); search.focus(); };
  el('mission-back').onclick = () => (list.querySelector<HTMLButtonElement>('[aria-current] button') ?? search).focus();
  function personLabel(state: BoardState, id: string): string {
    if (!id) return 'Ninguém designado';
    const person = state.assignees.find(a => a.id === id);
    return person ? `${person.name || 'Cadastro sem perfil'} · Matrícula ${person.registration || 'não informada'}` : 'Pessoa designada (não está entre as pessoas elegíveis consultadas agora)';
  }
  function fields(state: BoardState, m: Mission): [string, string][] {
    const plan = m.plan, centre = plan?.costCentreId ? state.costCentres?.find(c => c.id === plan.costCentreId) : undefined;
    const rows: [string, string][] = [['Situação', missionStateLabel(m)], ['Revisão', String(m.revision)], ['Início planejado', when(m.startsAt)], ['Fim planejado', when(m.endsAt)], ['Veículo', assetLabel(m.assetId)], ['Pessoa designada', personLabel(state, m.assigneeId)]];
    if (m.answer === 'DECLINE') rows.push(['Motivo da recusa', m.answerReason || 'Não informado']);
    rows.push(['Destino', plan ? plan.destinationText || 'Unidade da empresa vinculada' : 'Não planejado'], ['Motivo', plan?.reason || 'Não planejado'],
      ['Centro de custo', !plan?.costCentreId ? 'Não informado' : centre ? `${centre.name} (${centre.code})` : 'Centro de custo vinculado'],
      ['Carga', !plan ? 'Não planejada' : plan.load === 'CARGO' ? `Carga · ${plan.cargo}` : plan.load === 'PASSENGERS' ? `${plan.passengers} passageiro(s)` : LOADS[plan.load]]);
    return rows;
  }
  function overlaps(m: Mission, from: string, to: string): boolean { return Date.parse(from) < Date.parse(m.endsAt) && Date.parse(to || '9999-12-31T00:00:00Z') > Date.parse(m.startsAt); }
  function agenda(state: BoardState): void {
    const value = state.agenda, mission = state.selected;
    el('mission-agenda').hidden = value === null;
    for (const id of ['agenda-causes', 'agenda-reservations', 'agenda-blocks']) el(id).replaceChildren();
    if (!value) { el('agenda-availability').textContent = ''; el('agenda-note').textContent = ''; return; }
    el('agenda-title').textContent = `Agenda do veículo — ${assetLabel(value.assetId)}`;
    el('agenda-availability').textContent = `Disponibilidade agora: ${AVAILABILITY[value.availability.availability] ?? 'Não confirmada'} (avaliada em ${when(value.availability.evaluatedAt)}).`;
    for (const cause of value.availability.causes) el('agenda-causes').append(node('li', `${CAUSES[cause.kind] ?? 'Outro motivo'}: ${AVAILABILITY[cause.availability] ?? 'Não confirmada'}${cause.from ? ` · de ${when(cause.from)}` : ''}${cause.to ? ` até ${when(cause.to)}` : ''}${cause.reasonKind ? ` · ${BLOCKS[cause.reasonKind] ?? 'Bloqueio'}` : ''}`));
    if (value.reservations.length === 0) el('agenda-reservations').append(node('li', 'Nenhuma reserva registrada.'));
    for (const r of value.reservations) el('agenda-reservations').append(node('li', `${RESERVATIONS[r.state] ?? 'Situação registrada'} · ${when(r.startsAt)} até ${when(r.endsAt)}${mission && overlaps(mission, r.startsAt, r.endsAt) ? ' · coincide com o horário da missão' : ''}`));
    if (value.blocks.length === 0) el('agenda-blocks').append(node('li', 'Nenhum bloqueio registrado.'));
    for (const b of value.blocks) el('agenda-blocks').append(node('li', `${BLOCKS[b.reasonKind] ?? 'Bloqueio'} · desde ${when(b.validFrom)}${b.validTo ? ` até ${when(b.validTo)}` : ' sem data de fim'}${b.removedAt ? ` · removido em ${when(b.removedAt)}` : ''}${mission && !b.removedAt && overlaps(mission, b.validFrom, b.validTo) ? ' · coincide com o horário da missão' : ''}`));
    const missing = value.availability.missing.map(s => MISSING[s] ?? 'outra fonte');
    el('agenda-note').textContent = [missing.length ? `Fontes ainda não consultadas pelo servidor: ${missing.join(', ')}.` : '', value.more ? 'Há mais registros do que os exibidos aqui.' : ''].filter(Boolean).join(' ');
  }
  const capacity = el<HTMLDetailsElement>('mission-capacity'), picks = el('capacity-assets');
  const filter = input('capacity-search'), picked = new Set<string>();
  const results = el('capacity-result'), status = el('capacity-status');
  let offered: BoardState['assets'] = null;
  el('capacity-help').textContent = `Marque até ${MAX_COMPARED} veículos da lista consultada. Horários em ${zone}. Comparar agendas não faz reservas.`;
  function filterAssets() {
    const term = filter.value.trim().toLocaleLowerCase('pt-BR');
    let visible = 0;
    for (const item of picks.querySelectorAll('label')) {
      const field = item.querySelector('input')!;
      item.hidden = !field.checked && !assetLabel(field.value).toLocaleLowerCase('pt-BR').includes(term);
      if (!item.hidden) visible++;
    }
    el('capacity-total').textContent = picked.size + ' de ' + MAX_COMPARED + ' selecionados · ' + visible + ' de ' + (offered?.length ?? 0) + ' na lista';
  }
  function dropComparison() { results.replaceChildren(); status.textContent = ''; }
  function resetPicks() {
    picked.clear(); filter.value = '';
    for (const field of picks.querySelectorAll('input')) field.checked = false;
    filterAssets(); dropComparison();
  }
  filter.oninput = filterAssets;
  el('capacity-reset').onclick = resetPicks;
  input('capacity-from').oninput = input('capacity-to').oninput = dropComparison;
  el('capacity-form').onsubmit = event => {
    event.preventDefault();
    if (!picked.size) { status.textContent = 'Marque pelo menos um veículo para comparar.'; return; }
    void controller.compare([...picked], local(input('capacity-from').value), local(input('capacity-to').value));
  };
  function showComparison(state: BoardState) {
    capacity.hidden = !state.assets?.length;
    if (state.assets !== offered) {
      offered = state.assets; picks.replaceChildren(); resetPicks();
      if (!offered) {
        capacity.open = false;
        input('capacity-from').value = input('capacity-to').value = '';
      }
      for (const { id } of offered ?? []) {
        const label = node('label', ''), field = node('input', '');
        field.type = 'checkbox'; field.value = id;
        label.append(field, node('span', assetLabel(id))); picks.append(label);
        field.onchange = () => {
          if (field.checked && picked.size >= MAX_COMPARED) {
            field.checked = false; status.textContent = 'Desmarque um veículo antes de escolher outro.'; return;
          }
          if (field.checked) picked.add(id); else picked.delete(id);
          dropComparison(); filterAssets();
        };
      }
      filterAssets();
    }
    dropComparison();
    const compare = state.comparison;
    if (!compare || compare.from !== local(input('capacity-from').value) || compare.to !== local(input('capacity-to').value) ||
        compare.rows.length !== picked.size || compare.rows.some(row => !picked.has(row.asset))) return;
    status.textContent = when(compare.from) + ' até ' + when(compare.to) + ' · Consulta em ' + when(compare.at);
    for (const { asset, agenda, counts } of compare.rows) {
      const row = node('li', ''), info = node('div', '');
      info.append(node('strong', assetLabel(asset))); row.append(info); results.append(row);
      if (!agenda || !counts) { info.append(node('p', 'Agenda indisponível. Consulte novamente.')); continue; }
      const { reservations, blocks, requests, workshop, partial } = counts;
      const facts = [workshop ? 'Na oficina, sem volta registrada' : '', reservations ? reservations === 1 ? '1 reserva confirmada' : reservations + ' reservas confirmadas' : '', blocks ? blocks === 1 ? '1 bloqueio' : blocks + ' bloqueios' : '',
        requests ? requests === 1 ? '1 pedido pendente' : requests + ' pedidos pendentes' : ''].filter(Boolean);
      info.append(node('p', (facts.join(' · ') || (partial ? 'Sem confirmação' : 'Sem conflito nas agendas consultadas')) +
        (partial ? ' · Consulta parcial' : '')));
      const availability = agenda.availability;
      info.append(node('small', 'Agora · ' + (AVAILABILITY[availability.availability] ?? 'Não confirmado') + ' · ' + when(availability.evaluatedAt)));
      if (availability.missing.length) info.append(node('small', 'Sem confirmação de ' + availability.missing.map(m => MISSING[m] ?? 'outra fonte').join(', ')));
      if (agenda.more) info.append(node('small', 'Há registros além da primeira página.'));
      const detail = node('details', ''), open = node('summary', 'Ver agenda');
      open.setAttribute('aria-label', 'Ver agenda · ' + assetLabel(asset));
      detail.append(open); row.append(detail);
      const items = node('ul', '');
      for (const r of agenda.reservations) items.append(node('li', 'Reserva · ' + (RESERVATIONS[r.state] ?? 'Situação registrada') + ' · ' + when(r.startsAt) + ' até ' + when(r.endsAt)));
      for (const b of agenda.blocks) items.append(node('li', (BLOCKS[b.reasonKind] ?? 'Bloqueio') + ' · ' + when(b.validFrom) +
        (b.validTo ? ' até ' + when(b.validTo) : ' sem data de fim') + (b.removedAt ? ' · removido em ' + when(b.removedAt) : '')));
      if (!items.childElementCount) items.append(node('li', 'Nenhuma reserva ou bloqueio nesta consulta.'));
      detail.append(items);
    }
  }
  function render(state: BoardState): void {
    const root = el('mission-board'), busy = state.phase === 'loading', detail = state.selected;
    root.hidden = state.phase === 'closed';
    root.setAttribute('aria-busy', String(busy));
    el('mission-status').textContent = busy ? 'Consultando o servidor…' : state.message;
    el('mission-retry').hidden = state.phase !== 'failed' || !controller.retryable;
    el('missions-load').textContent = state.listedAt ? 'Atualizar missões' : 'Consultar missões';
    el('mission-listed-at').textContent = state.listedAt ? `Lista consultada em ${when(state.listedAt)}. Horários no fuso deste navegador (${zone}).` : '';
    vehiclesById = new Map(state.assets?.map(a => [a.id, [a.name, a.fleetNumber, a.plate].filter(Boolean).join(' · ')]));
    displayList(state);
    showComparison(state);
    showDispatch();
    const repeatable = !!detail && !!state.assets?.length && !state.stale && !controller.pendingWrite &&
      !!state.authority?.permissions?.includes('trip.mission.manage');
    if (!copy.show(repeatable) || detail?.id + ':' + detail?.revision !== shown) departure.value = '';
    el('missions-next').hidden = state.cursor === '';
    el('mission-create').hidden = !state.listedAt || state.assets === null || partial(state.authority, 'trip.mission.manage');
    el('mission-zone').textContent = `Informe os horários no fuso deste navegador (${zone}).`;
    const vehicles = select('mission-vehicle'), chosen = vehicles.value; vehicles.replaceChildren(option('', 'Selecione um veículo'));
    for (const a of state.assets ?? []) vehicles.append(option(a.id, assetLabel(a.id)));
    vehicles.value = chosen;
    el('mission-detail').hidden = detail === null;
    const values = el('mission-fields'); values.replaceChildren();
    if (detail) {
      el('mission-detail-title').textContent = detail.title;
      for (const [name, value] of fields(state, detail)) values.append(node('dt', name), node('dd', value));
      el('mission-read-at').textContent = `Situação consultada no servidor em ${when(state.readAt)}.${state.stale ? ' Esta situação pode estar desatualizada; atualize a missão.' : ''}${state.conflict ? ' Uma alteração concorrente foi encontrada; estes são os dados atuais.' : ''}`;
      // An availability warning is shown only when the vehicle is not available.
      const warning = state.warning !== null && state.warning.availability !== 'AVAILABLE' ? state.warning : null;
      el('mission-warning').hidden = warning === null;
      el('mission-warning').textContent = warning ? `Aviso de disponibilidade: ${WARNINGS[warning.code] ?? 'o veículo pode não estar disponível'} (${AVAILABILITY[warning.availability] ?? 'situação não confirmada'}). A designação foi registrada; nada foi reservado ou bloqueado.` : '';
      const key = detail.id + ':' + detail.revision, changed = key !== shown;
      if (changed) {
        shown = key;
        input('plan-destination').value = detail.plan?.destinationText ?? ''; input('plan-reason').value = detail.plan?.reason ?? '';
        select('plan-load').value = detail.plan?.load ?? 'NONE'; input('plan-cargo').value = detail.plan?.cargo ?? ''; input('plan-passengers').value = detail.plan?.passengers ? String(detail.plan.passengers) : '';
        for (const id of ['vehicle-reason', 'cancel-reason']) input(id).value = '';
        purpose.value = '';
      }
      // Focus moves once per opened mission, after its reads settle.
      if (!busy && detail.id !== focused) {
        focused = detail.id;
        const heading = el('mission-detail-title');
        heading.focus({ preventScroll: true });
        heading.scrollIntoView({ block: 'start' }); }
      // A new server revision resets the draft; otherwise the choice is kept.
      const centres = select('plan-cost-centre'), centre = changed ? detail.plan?.costCentreId ?? '' : centres.value;
      centres.replaceChildren(option('', 'Sem centro de custo'));
      for (const c of state.costCentres ?? []) centres.append(option(c.id, `${c.name} (${c.code})`));
      centres.value = state.costCentres?.some(c => c.id === centre) ? centre : '';
      el('plan-cost-help').textContent = state.costCentres === null ? 'Sua conta não pode consultar os centros de custo; o planejamento será salvo sem centro de custo.' : 'Escolha o cliente, contrato ou projeto, se houver.';
      const people = select('assign-employee'), person = people.value; people.replaceChildren(option('', state.assignees.some(a => a.id !== detail.assigneeId) ? 'Selecione uma pessoa elegível' : 'Nenhuma pessoa elegível nesta consulta'));
      for (const a of state.assignees) if (a.id !== detail.assigneeId) people.append(option(a.id, personLabel(state, a.id)+(a.readiness?' · '+READINESS[a.readiness]:'')));
      people.value = state.assignees.some(a => a.id === person) ? person : '';
      el('assignees-next').hidden = state.assigneeCursor === '';
      const swap = select('vehicle-asset'), next = swap.value; swap.replaceChildren(option('', 'Selecione o novo veículo'));
      for (const a of state.assets ?? []) if (a.id !== detail.assetId) swap.append(option(a.id, assetLabel(a.id)));
      swap.value = state.assets?.some(a => a.id === next) ? next : '';
      el('mission-plan-form').hidden = !PLAN.includes(detail.state);
      el('mission-assign-form').hidden = !ASSIGN.includes(detail.state);
      el('mission-vehicle-form').hidden = !VEHICLE.includes(detail.state) || state.assets === null;
      const booked = bookedWindow(detail, state.agenda), upcoming = Date.parse(detail.startsAt) > Date.now();
      reserve.hidden = !VEHICLE.includes(detail.state) || !detail.assetId || !upcoming || booked !== null;
      reserved.hidden = booked === null || !VEHICLE.includes(detail.state);
      reserved.textContent = booked === null ? '' : booked.state === 'CONFIRMED' ? 'O veículo está reservado para o horário desta missão.' : 'A reserva do veículo para o horário desta missão foi pedida e ainda não foi confirmada.';
      el('mission-cancel-form').hidden = !ASSIGN.includes(detail.state);
    } else {
      shown = focused = '';
      for (const id of ['mission-detail-title', 'mission-read-at', 'mission-warning', 'assign-employee', 'vehicle-asset', 'plan-cost-centre', 'agenda-title']) el(id).replaceChildren();
      if (!state.authority) {
        for (const form of root.querySelectorAll('form')) form.reset();
        el<HTMLDetailsElement>('mission-create').open = false;
        purpose.value = '';
      }
    }
    readiness(state);
    agenda(state);
    for (const control of root.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>('button,input,select')) control.disabled = busy || state.authority === null;
    capacity.inert = controller.pendingWrite;
    if (state.phase === 'denied' && lastPhase !== 'denied') el('missions-title').focus({ preventScroll: true });
    lastPhase = state.phase;
  }
  const local = (value: string): string => { const at = new Date(value); return Number.isFinite(at.getTime()) ? at.toISOString() : ''; };
  el('missions-load').addEventListener('click', () => { void controller.load(); });
  el('missions-next').addEventListener('click', () => { void controller.more(); });
  el('mission-retry').addEventListener('click', () => { void controller.retry(); });
  el('mission-reload').addEventListener('click', () => { void controller.reload(); });
  el('assignees-next').addEventListener('click', () => { void controller.moreAssignees(); });
  el('vehicle-preview').addEventListener('click', () => { if (select('vehicle-asset').value) void controller.agendaFor(select('vehicle-asset').value); });
  el('mission-create-form').addEventListener('submit', event => {
    event.preventDefault();
    const start = local(input('mission-start').value), end = local(input('mission-end').value);
    input('mission-end').setCustomValidity(start && end && end <= start ? 'O fim deve ser depois do início.' : '');
    if (!el<HTMLFormElement>('mission-create-form').reportValidity()) return;
    void controller.create({ title: input('mission-title').value.trim(), startsAt: start, endsAt: end, assetId: select('mission-vehicle').value });
  });
  el('mission-end').addEventListener('input', () => input('mission-end').setCustomValidity(''));
  el('mission-plan-form').addEventListener('submit', event => {
    event.preventDefault();
    const load = select('plan-load').value as LoadKind;
    input('plan-cargo').required = load === 'CARGO'; input('plan-passengers').required = load === 'PASSENGERS';
    if (!el<HTMLFormElement>('mission-plan-form').reportValidity()) return;
    void controller.plan({ destination: input('plan-destination').value.trim(), reason: input('plan-reason').value.trim(), costCentreId: select('plan-cost-centre').value, load, cargo: input('plan-cargo').value.trim(), passengers: Number(input('plan-passengers').value) });
  });
  el('mission-assign-form').addEventListener('submit', event => { event.preventDefault(); const id = select('assign-employee').value; if (!id) { select('assign-employee').focus(); return; } void controller.assign(id); });
  el('mission-vehicle-form').addEventListener('submit', event => {
    event.preventDefault();
    if (!select('vehicle-asset').value) { select('vehicle-asset').focus(); return; }
    if (!el<HTMLFormElement>('mission-vehicle-form').reportValidity()) return;
    void controller.changeVehicle(select('vehicle-asset').value, input('vehicle-reason').value.trim());
  });
  reserve.addEventListener('submit', event => {
    event.preventDefault();
    purpose.value = purpose.value.trim();
    if (reserve.reportValidity()) void controller.reserve(purpose.value);
  });
  el('mission-cancel-form').addEventListener('submit', event => {
    event.preventDefault();
    const mission = controller.state.selected;
    if (!mission || !el<HTMLFormElement>('mission-cancel-form').reportValidity()) return;
    if (browser.confirm(`Cancelar a missão "${mission.title}"? A pessoa designada deixa de ter esta missão e a decisão fica no histórico.`)) void controller.cancel(input('cancel-reason').value.trim());
  });
  function clear(): void {
    identity = ''; shown = ''; focused = ''; controller.clear();
    for (const id of ['mission-create-form', 'mission-plan-form', 'mission-vehicle-form', 'mission-cancel-form']) el<HTMLFormElement>(id).reset();
    reserve.reset();
  }
  return {
    clear,
    async inspect(id: string): Promise<void> {
      const owner = controller.state.authority;
      el('missions-title').focus();
      if (!owner || controller.pendingWrite || controller.state.phase === 'loading') return;
      await controller.load();
      if (controller.state.authority !== owner || controller.state.phase !== 'ready' || controller.pendingWrite) return;
      await controller.select(id);
      if (controller.state.authority === owner && controller.state.selected?.id === id) {
        el('mission-detail-title').focus({ preventScroll: true });
        el('mission-detail-title').scrollIntoView({ block: 'start' });
      }
    },
    async planFor(id: string): Promise<void> {
      if (controller.pendingWrite || controller.state.phase === 'loading') {
        el('mission-status').focus();
        return;
      }
      const owner = controller.state.authority;
      if (!owner) return;
      await controller.load(id);
      if (controller.state.authority !== owner) return;
      if (controller.state.phase !== 'ready' || !controller.state.assets?.some(a => a.id === id)) {
        el('missions-title').focus();
        return;
      }
      el<HTMLDetailsElement>('mission-create').open = true;
      select('mission-vehicle').value = id;
      input('mission-title').focus();
    },
    select(authority?: Authority): void {
      if (!authority || !may(authority, 'trip.mission.manage')) { clear(); return; }
      const next = JSON.stringify(authority);
      if (identity === next) return;
      clear(); identity = next; controller.open(authority);
    },
  };
}
