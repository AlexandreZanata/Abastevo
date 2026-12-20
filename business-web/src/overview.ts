import {ApiError, type CompanyTransport} from './api.js';
import {EmployeeAccessApi, type Invitation, type Page} from './employees.js';
import {FleetApi, type Asset} from './fleet.js';
import {MissionBoardApi, missionStateLabel, type Mission} from './missions.js';
import {type Authority} from './model.js';
import {dateTime} from './format.js';

// JRN-01: summarize one bounded page per permitted source. Never advertise
// a total, infer an approval, or claim no work exists when a cursor remains.
export function onboarding(invites:Page<Invitation>, assets:Page<Asset>, missions:Page<Mission>) {
  const accepted = invites.items.filter(i=>i.state === 'ACCEPTED');
  const drivers = accepted.filter(i=>i.grants.some(g=>g.role === 'DRIVER'));
  const active = assets.items.filter(a=>a.state === 'ACTIVE' && a.kind !== 'IMPLEMENT');
  const completed = missions.items.filter(m=>m.state === 'COMPLETED').length;
  const open = missions.items.filter(m=>!['COMPLETED','CANCELLED'].includes(m.state));
  const agenda = open.sort((a,b)=>Date.parse(a.startsAt)-Date.parse(b.startsAt) || a.id.localeCompare(b.id)).slice(0,3);
  const partial = Boolean(invites.nextCursor || assets.nextCursor || missions.nextCursor);
  let target = '', action = '';
  if (partial) action = 'Consulte as listas completas antes de planejar a próxima missão.';
  else if (open.length) { target = 'missions-title'; action = 'Acompanhar missões em aberto'; }
  else if (!drivers.length && !completed) { target = 'employees-title'; action = 'Conferir equipe e convites de motoristas'; }
  else if (!active.length) { target = 'fleet-title'; action = 'Preparar um veículo da frota'; }
  else { target = 'missions-title'; action = completed ? 'Consultar missões' : 'Planejar a primeira missão'; }
  return {partial,target,action,accepted:accepted.length,active:active.length,completed,open:open.length,agenda};
}
export function mountOverview(doc:Document, api:CompanyTransport, lost:(message:string)=>void, openMission:(id:string)=>void) {
  const load = doc.getElementById('overview-load') as HTMLButtonElement;
  const next = doc.getElementById('overview-next') as HTMLButtonElement;
  const status = doc.getElementById('overview-status')!;
  const summary = doc.getElementById('overview-summary')!;
  const box = doc.getElementById('overview-progress')!;
  const agenda = doc.getElementById('overview-agenda')!;
  agenda.setAttribute('aria-label','Missões em aberto por horário de início');
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  let scope = new AbortController(), org = '';
  function clear() {
    scope.abort(); scope = new AbortController(); org = '';
    box.hidden = true; load.disabled = false; next.hidden = true; next.onclick = null;
    load.className = 'button-primary';
    load.textContent = 'Conferir próximos passos'; next.textContent = '';
    summary.replaceChildren(); agenda.replaceChildren(); status.textContent = ''; box.setAttribute('aria-busy','false');
  }
  function select(authority?:Authority) {
    clear();
    if (!authority || authority.organization.state !== 'ACTIVE' ||
        !['idn.invitation.manage','fleet.asset.read','trip.mission.manage'].every(p=>authority.permissions?.includes(p))) return;
    org = authority.organization.id; box.hidden = false;
  }
  load.onclick = async () => {
    if (!org || load.disabled) return;
    const signal = scope.signal;
    load.disabled = true; next.hidden = true; summary.replaceChildren(); agenda.replaceChildren();
    box.setAttribute('aria-busy','true');
    load.textContent = 'Consultando…';
    status.textContent = 'Consultando convites, frota e missões…';
    try {
      const [invites,assets,missions] = await Promise.all([
        new EmployeeAccessApi(api).invitations(org,'','',signal),
        new FleetApi(api).assets(org,'','',signal),
        new MissionBoardApi(api).missions(org,'',signal),
      ]);
      if (signal.aborted) return;
      const info = onboarding(invites,assets,missions);
      for (const [title,value] of [['Convites aceitos',info.accepted],['Veículos e máquinas ativos',info.active],['Missões abertas',info.open],['Missões concluídas',info.completed]]) {
        const item = doc.createElement('div'), label = doc.createElement('dt'), count = doc.createElement('dd');
        label.textContent = String(title); count.textContent = String(value);
        item.append(label,count); summary.append(item);
      }
      for (const mission of info.agenda) {
        const item = doc.createElement('li'), details = doc.createElement('div'), title = doc.createElement('strong');
        const when = doc.createElement('span'), open = doc.createElement('button');
        title.textContent = mission.title;
        when.textContent = dateTime(mission.startsAt)+' · '+missionStateLabel(mission);
        open.type = 'button'; open.className = 'button-quiet'; open.textContent = 'Ver missão';
        open.setAttribute('aria-label','Ver missão '+mission.title);
        open.onclick = () => { if (!signal.aborted && item.isConnected) openMission(mission.id); };
        details.append(title,when); item.append(details,open); agenda.append(item);
      }
      const basis = info.partial ? 'Apenas a primeira página de cada lista. '+info.action+' ' : '';
      const limit = info.open > info.agenda.length ? 'Exibindo as três primeiras missões abertas por horário de início. ' : '';
      status.textContent = basis+limit+'Consulta em '+dateTime(new Date().toISOString())+' ('+zone+'). Um convite aceito não garante acesso atual.';
      next.hidden = !info.target;
      load.className = info.target ? 'button-quiet' : 'button-primary';
      next.textContent = info.action;
      next.onclick = () => {
        const heading = doc.getElementById(info.target);
        if (heading && !signal.aborted && !heading.closest('[hidden]')) {
          heading.focus({preventScroll:true}); heading.scrollIntoView({block:'start'});
        }
      };
      load.textContent = 'Atualizar resumo';
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && ['fresh','unauthenticated'].includes(e.kind)) {
        clear(); lost('Sua sessão expirou. Entre novamente.'); return;
      }
      load.className = 'button-primary';
      load.textContent = 'Tentar novamente';
      status.textContent = e instanceof ApiError && e.kind === 'denied' ? 'Não foi possível confirmar seu acesso ao resumo.' :
        'Não foi possível atualizar o resumo. Confira a conexão e tente novamente.';
    } finally {
      if (!signal.aborted) { load.disabled = false; box.setAttribute('aria-busy','false'); }
    }
  };
  return {clear,select};
}
