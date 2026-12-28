import { ApiError, type CompanyTransport } from './api.js';
import { EmployeeAccessApi, type Invitation, type Page } from './employees.js';
import { FleetApi, type Asset } from './fleet.js';
import { MissionBoardApi, byStart, missionStateLabel, openMission, type Mission } from './missions.js';
import { may, partial, type Authority } from './model.js';
import { dateTime } from './format.js';

export function overviewSources(authority?: Authority) {
  if (authority?.organization.state !== 'ACTIVE') return null;
  const fleet = may(authority, 'fleet.asset.read'), missions = may(authority, 'trip.mission.manage');
  const invites = !!authority.permissions?.includes('idn.invitation.manage') && authority.permissions.includes('idn.employee.read');
  const limited = partial(authority, 'fleet.asset.read') || partial(authority, 'trip.mission.manage');
  return fleet || missions || invites ? { fleet, missions, invites, limited } : null;
}

// JRN-01: absence of a permission is not a zero. Only a complete view of
// all three sources can support a recommendation about the first mission.
export function onboarding(invites: Page<Invitation> | null, assets: Page<Asset> | null, missions: Page<Mission> | null, limited = false) {
  const accepted = invites?.items.filter(i => i.state === 'ACCEPTED');
  const drivers = accepted?.filter(i => i.grants.some(g => g.role === 'DRIVER'));
  const active = assets?.items.filter(a => a.state === 'ACTIVE' && a.kind !== 'IMPLEMENT');
  const completed = missions?.items.filter(m => m.state === 'COMPLETED').length ?? null;
  const open = missions?.items.filter(openMission);
  const agenda = open?.sort(byStart).slice(0, 3) ?? [];
  const partial = Boolean(invites?.nextCursor || assets?.nextCursor || missions?.nextCursor);
  let target = '', action = '';
  if (partial) action = 'Consulte as listas completas antes de planejar a próxima missão.';
  else if (open?.length) { target = 'missions-title'; action = 'Acompanhar missões em aberto'; }
  else if (limited || !invites || !assets || !missions) {
    if (missions) { target = 'missions-title'; action = 'Consultar missões'; }
    else if (assets) { target = 'fleet-title'; action = 'Consultar frota'; }
    else if (invites) { target = 'employees-title'; action = 'Conferir equipe e convites'; }
  } else if (!drivers?.length && !completed) { target = 'employees-title'; action = 'Conferir equipe e convites de motoristas'; }
  else if (!active?.length) { target = 'fleet-title'; action = 'Preparar um veículo da frota'; }
  else { target = 'missions-title'; action = completed ? 'Consultar missões' : 'Planejar a primeira missão'; }
  return { partial, target, action, accepted: accepted?.length ?? null, active: active?.length ?? null, completed, open: open?.length ?? null, agenda };
}

export function mountOverview(doc: Document, api: CompanyTransport, lost: (message: string) => void, inspect: (id: string) => void, openSection: (title: string) => void) {
  const load = doc.getElementById('overview-load') as HTMLButtonElement;
  const next = doc.getElementById('overview-next') as HTMLButtonElement;
  const status = doc.getElementById('overview-status')!;
  const summary = doc.getElementById('overview-summary')!;
  const box = doc.getElementById('overview-progress')!;
  const agenda = doc.getElementById('overview-agenda')!;
  const title = doc.getElementById('overview-title')!;
  const heading = doc.getElementById('overview-agenda-title')!;
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  let scope = new AbortController(), org = '', sources: ReturnType<typeof overviewSources> = null;
  function reset() {
    next.hidden = heading.hidden = true;
    next.onclick = null;
    load.className = 'button-primary';
    next.textContent = status.textContent = heading.textContent = '';
    summary.replaceChildren();
    agenda.replaceChildren();
  }
  function clear() {
    scope.abort();
    scope = new AbortController();
    org = '';
    sources = null;
    box.hidden = true;
    load.disabled = false;
    load.textContent = 'Conferir próximos passos';
    title.textContent = 'Resumo da operação';
    box.setAttribute('aria-busy', 'false');
    reset();
  }
  function select(authority?: Authority) {
    clear();
    sources = overviewSources(authority);
    if (!authority || !sources) return;
    org = authority.organization.id;
    box.hidden = false;
    if (sources.limited) title.textContent = 'Resumo do seu alcance';
    status.textContent = 'Consulte ' + [sources.invites && 'convites', sources.fleet && 'frota', sources.missions && 'missões']
      .filter(Boolean).join(' · ') + '. As contagens cobrem a primeira página de cada lista.';
  }
  load.onclick = async () => {
    if (!org || !sources || load.disabled) return;
    const signal = scope.signal;
    load.disabled = true;
    reset();
    box.setAttribute('aria-busy', 'true');
    load.textContent = 'Consultando…';
    status.textContent = 'Consultando os registros disponíveis para você…';
    try {
      const [invites, assets, missions] = await Promise.all([
        sources.invites ? new EmployeeAccessApi(api).invitations(org, '', '', signal) : null,
        sources.fleet ? new FleetApi(api).assets(org, '', '', signal) : null,
        sources.missions ? new MissionBoardApi(api).missions(org, '', signal) : null,
      ]);
      if (signal.aborted) return;
      const info = onboarding(invites, assets, missions, sources.limited);
      for (const [label, value] of [['Convites aceitos', info.accepted], ['Veículos e máquinas ativos', info.active],
        ['Missões abertas', info.open], ['Missões concluídas', info.completed]] as const) {
        if (value === null) continue;
        const item = doc.createElement('div'), term = doc.createElement('dt'), count = doc.createElement('dd');
        term.textContent = label;
        count.textContent = String(value);
        item.append(term, count);
        summary.append(item);
      }
      heading.hidden = !missions;
      heading.textContent = info.agenda.length ? 'Missões abertas por início' : 'Nenhuma missão aberta nesta consulta';
      for (const mission of info.agenda) {
        const item = doc.createElement('li'), details = doc.createElement('div'), title = doc.createElement('strong');
        const when = doc.createElement('span'), open = doc.createElement('button');
        const asset = assets?.items.find(v => v.id === mission.assetId);
        title.textContent = mission.title;
        when.textContent = [dateTime(mission.startsAt), asset?.name, asset?.fleet_number].filter(Boolean).join(' · ');
        open.type = 'button';
        open.className = 'button-quiet';
        open.textContent = 'Ver missão';
        open.setAttribute('aria-label', 'Ver missão ' + mission.title);
        open.onclick = () => { if (!signal.aborted && item.isConnected) inspect(mission.id); };
        details.append(title, when);
        item.append(details, missionChip(doc, mission), open);
        agenda.append(item);
      }
      const basis = info.partial ? 'Apenas a primeira página de cada lista. ' : '';
      const limit = info.open && info.open > info.agenda.length ? 'Mostrando as três primeiras missões abertas. ' : '';
      status.textContent = basis + limit + 'Consulta em ' + dateTime(new Date().toISOString()) + ' (' + zone + ').' +
        (invites ? ' Um convite aceito não garante acesso atual.' : '');
      next.hidden = !info.target;
      load.className = info.target ? 'button-quiet' : 'button-primary';
      next.textContent = info.action;
      next.onclick = () => { if (!signal.aborted) openSection(info.target); };
      load.textContent = 'Atualizar resumo';
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && ['fresh', 'unauthenticated'].includes(e.kind)) {
        clear(); lost('Sua sessão expirou. Entre novamente.'); return;
      }
      load.textContent = 'Tentar novamente';
      status.textContent = e instanceof ApiError && e.kind === 'denied' ? 'Não foi possível confirmar seu acesso ao resumo. Atualize seus acessos.' :
        'Não foi possível atualizar o resumo. Confira a conexão e tente novamente.';
    } finally {
      if (!signal.aborted) { load.disabled = false; box.setAttribute('aria-busy', 'false'); }
    }
  };
  return { clear, select };
}

export function missionChip(doc: Document, mission: Mission) {
  const chip = doc.createElement('span');
  chip.className = 'portal-chip';
  chip.textContent = missionStateLabel(mission);
  if (['DECLINED', 'ASSIGNED'].includes(mission.state)) chip.dataset.tone = 'wait';
  if (['ACCEPTED', 'COMPLETED'].includes(mission.state)) chip.dataset.tone = 'ok';
  return chip;
}
