import {ApiError, type CompanyTransport} from './api.js';
import {EmployeeAccessApi, type Invitation, type Page} from './employees.js';
import {FleetApi, type Asset} from './fleet.js';
import {MissionBoardApi, type Mission} from './missions.js';
import {type Authority} from './model.js';
import {dateTime} from './format.js';

// JRN-01: summarize one bounded page per permitted source. Never advertise
// a total, infer an approval, or claim no work exists when a cursor remains.
export function onboarding(invites:Page<Invitation>, assets:Page<Asset>, missions:Page<Mission>) {
  const accepted = invites.items.filter(i=>i.state === 'ACCEPTED');
  const drivers = accepted.filter(i=>i.grants.some(g=>g.role === 'DRIVER'));
  const active = assets.items.filter(a=>a.state === 'ACTIVE' && a.kind !== 'IMPLEMENT');
  const completed = missions.items.filter(m=>m.state === 'COMPLETED').length;
  const pending = missions.items.some(m=>!['COMPLETED','CANCELLED'].includes(m.state));
  const partial = Boolean(invites.nextCursor || assets.nextCursor || missions.nextCursor);
  let target = '', action = '';
  if (partial) action = 'Consulte as listas completas antes de planejar a próxima missão.';
  else if (pending) { target = 'missions-title'; action = 'Acompanhar missões em aberto'; }
  else if (!drivers.length && !completed) { target = 'employees-title'; action = 'Conferir equipe e convites de motoristas'; }
  else if (!active.length) { target = 'fleet-title'; action = 'Preparar um veículo da frota'; }
  else { target = 'missions-title'; action = completed ? 'Consultar missões' : 'Planejar a primeira missão'; }
  return {partial,target,action,accepted:accepted.length,active:active.length,completed};
}
export function mountOverview(doc:Document, api:CompanyTransport, lost:(message:string)=>void) {
  const load = doc.getElementById('overview-load') as HTMLButtonElement;
  const next = doc.getElementById('overview-next') as HTMLButtonElement;
  const status = doc.getElementById('overview-status')!;
  const summary = doc.getElementById('overview-summary')!;
  const box = doc.getElementById('overview-progress')!;
  let scope = new AbortController(), org = '';
  function clear() {
    scope.abort(); scope = new AbortController(); org = '';
    box.hidden = true; load.disabled = false; next.hidden = true; next.onclick = null;
    load.className = 'button-primary';
    load.textContent = 'Conferir próximos passos'; next.textContent = '';
    summary.replaceChildren(); status.textContent = '';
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
    load.disabled = true; next.hidden = true; summary.replaceChildren();
    status.textContent = 'Consultando convites, frota e missões…';
    try {
      const [invites,assets,missions] = await Promise.all([
        new EmployeeAccessApi(api).invitations(org,'','',signal),
        new FleetApi(api).assets(org,'','',signal),
        new MissionBoardApi(api).missions(org,'',signal),
      ]);
      if (signal.aborted) return;
      const info = onboarding(invites,assets,missions);
      for (const [title,value] of [['Convites aceitos',info.accepted],['Veículos e máquinas ativos',info.active],['Missões concluídas',info.completed]]) {
        const item = doc.createElement('div'), label = doc.createElement('dt'), count = doc.createElement('dd');
        label.textContent = String(title); count.textContent = String(value);
        item.append(label,count); summary.append(item);
      }
      status.textContent = info.partial ? 'Apenas a primeira página de cada lista. '+info.action :
        'Dados consultados em '+dateTime(new Date().toISOString())+'. Um convite aceito não garante acesso atual.';
      next.hidden = !info.target;
      load.className = info.target ? 'button-quiet' : 'button-primary';
      next.textContent = info.action;
      next.onclick = () => { doc.getElementById(info.target)?.focus(); };
      load.textContent = 'Atualizar resumo';
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && ['fresh','unauthenticated'].includes(e.kind)) {
        clear(); lost('Sua sessão expirou. Entre novamente.'); return;
      }
      load.className = 'button-primary';
      status.textContent = e instanceof ApiError && e.kind === 'denied' ? 'Não foi possível confirmar seu acesso ao resumo.' :
        'Não foi possível atualizar o resumo. Confira a conexão e tente novamente.';
    } finally {
      if (!signal.aborted) load.disabled = false;
    }
  };
  return {clear,select};
}
