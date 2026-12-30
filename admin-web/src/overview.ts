// First screen: the work waiting for this person (BUC-BO-07), what was done
// last and, for the owner, the month at a glance.

import { auditActor, auditName } from './audit.js';
import { errorMessage, isUnauthorized, type AdminApi, type OwnerOverview } from './api.js';
import { add, clear, menuCount, node, when } from './dom.js';

export const OVERVIEW_PATH = '/admin/overview/';
const AREAS: Record<string, [label: string, path: string]> = {
  moderation: ['Denúncias para analisar', '/admin/moderation/'],
  helpdesk: ['Chamados aguardando resposta', '/admin/helpdesk/'],
  'station-claims': ['Pedidos de posto com documento', '/admin/stations/'],
  'coin-reviews': ['Visitas com moedas para analisar', '/admin/coins/'],
  'forum-comments': ['Comentários do fórum para revisar', '/admin/forum/'],
  'forum-agenda': ['Posts agendados que precisam de você', '/admin/agenda/'],
  contributors: ['Contribuidores para conferir', '/admin/contributors/'],
  defense: ['Incidentes de defesa abertos', '/admin/defense/'],
  pilots: ['Empresas aguardando liberação', '/admin/pilots/'],
};
const VALUES = ['visits', 'clicks', 'installs', 'coverage', 'new', 'db', 'failed', 'survey', 'errors'];
const number = new Intl.NumberFormat('pt-BR');
const day = (date: string): string => date.split('-').reverse().slice(0, 2).join('/');

export class OverviewView {
  private generation = 0;

  constructor(
    private readonly api: AdminApi,
    private readonly go: (path: string) => void,
    private readonly allows: (permission: string) => boolean,
  ) {
    for (const [id, path] of [['overview-audit-link', '/admin/audit/'], ['overview-indicators-link', '/admin/indicators/']] as const) {
      node(id).addEventListener('click', (event) => {
        event.preventDefault();
        this.go(path);
      });
    }
  }

  leave(): void {
    ++this.generation;
    for (const id of ['overview-list', 'overview-audit', 'overview-chart']) clear(node(id));
    for (const id of ['lead', 'status', 'error', 'audit-error', 'month-error', 'start', 'peak', 'end']) node(`overview-${id}`).textContent = '';
    for (const id of VALUES) node(`overview-${id}`).textContent = '—';
  }

  // The counts of the menu stay between pages and leave with the session.
  signOut(): void {
    this.leave();
    for (const area of Object.keys(AREAS)) menuCount(area, 0);
  }

  async load(): Promise<void> {
    this.leave();
    const audit = this.allows('audit.read');
    const owner = this.allows('owner');
    node('overview-actions').hidden = !audit;
    for (const id of ['overview-month', 'overview-visits-day', 'overview-health']) node(id).hidden = !owner;
    const ticket = this.generation;
    await Promise.all([this.work(ticket), audit ? this.actions(ticket) : undefined, owner ? this.month(ticket) : undefined]);
  }

  private async work(ticket: number): Promise<void> {
    node('overview-status').textContent = 'Carregando…';
    try {
      const { items } = await this.api.read<{ items: { area: string; count: number; due?: number }[] }>('/v1/admin/overview');
      if (ticket !== this.generation) return;
      const areas = new Map(items.map((item) => [item.area, item]));
      const list = node('overview-list');
      let waiting = 0;
      for (const [area, [label, path]] of Object.entries(AREAS)) {
        const { count, due = 0 } = areas.get(area) ?? { count: 0 };
        menuCount(area, count);
        if (count === 0) continue;
        waiting += count;
        const open = add<HTMLButtonElement>(add(list, 'li'), 'button', '', { type: 'button' });
        add(open, 'strong', String(count));
        const text = add(open, 'span', label);
        if (due > 0) add(text, 'span', `${number.format(due)} ${due === 1 ? 'vence' : 'vencem'} em menos de 6 horas`, { class: 'portal-chip', 'data-tone': 'wait' });
        open.addEventListener('click', () => this.go(path));
      }
      const today = new Date().toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' });
      const lead = waiting === 0 ? 'Nada espera uma decisão sua.' : waiting === 1 ? '1 item espera uma decisão.' : `${number.format(waiting)} itens esperam uma decisão.`;
      node('overview-lead').textContent = `${today.charAt(0).toUpperCase()}${today.slice(1)}. ${lead}`;
      node('overview-status').textContent = waiting === 0 ? 'Nada pendente nas suas áreas.' : '';
    } catch (failure) {
      this.fail(ticket, 'overview-error', failure);
      if (ticket === this.generation) node('overview-status').textContent = '';
    }
  }

  private async actions(ticket: number): Promise<void> {
    try {
      const { items } = await this.api.listAudit('', '', '');
      if (ticket !== this.generation) return;
      for (const event of items.slice(0, 5)) {
        const row = add(node('overview-audit'), 'li');
        add(row, 'time', when(event.at), { datetime: event.at });
        add(row, 'strong', auditName(event.action));
        add(row, 'span', auditActor(event));
      }
      if (items.length === 0) add(node('overview-audit'), 'li', 'Nenhuma ação registrada.');
    } catch (failure) {
      this.fail(ticket, 'overview-audit-error', failure);
    }
  }

  private async month(ticket: number): Promise<void> {
    const [report, usage] = await Promise.allSettled([this.api.ownerOverview(30), this.api.usage(30)]);
    if (ticket !== this.generation) return;
    if (usage.status === 'fulfilled') this.put('new', number.format(usage.value.days.reduce((total, entry) => total + entry.accounts_created, 0)));
    if (report.status === 'rejected') {
      this.fail(ticket, 'overview-month-error', report.reason);
      return;
    }
    this.report(report.value);
  }

  private report(report: OwnerOverview): void {
    const { health } = report;
    const days = [...report.days].sort((a, b) => a.day.localeCompare(b.day));
    const sum = (field: 'visits' | 'play_clicks' | 'errors_5xx'): string => number.format(days.reduce((total, entry) => total + entry[field], 0));
    const installs = days.flatMap((entry) => (entry.play_installs === null ? [] : [entry.play_installs]));
    if (days.length > 0) {
      this.put('visits', sum('visits'));
      this.put('clicks', sum('play_clicks'));
      this.put('errors', sum('errors_5xx'));
    }
    if (installs.length > 0) this.put('installs', number.format(installs.reduce((total, count) => total + count, 0)));
    this.put('coverage', installs.length > 0 ? `Play, ${installs.length} de ${days.length} dias` : 'Sem dados da Play no período');
    this.put('db', health.database ? 'Disponível' : 'Indisponível');
    this.put('failed', number.format(health.failed_jobs));
    this.put('survey', health.survey_end === '' ? '—' : health.survey_end.split('-').reverse().join('/'));
    const peak = days.reduce((top, entry) => (entry.visits > top.visits ? entry : top), { day: '', visits: 0 });
    for (const entry of days) {
      const bar = add<HTMLProgressElement>(node('overview-chart'), 'progress', '', entry.day === peak.day ? { class: 'admin-peak' } : {});
      bar.max = peak.visits || 1;
      bar.value = entry.visits;
      bar.title = `${day(entry.day)}: ${number.format(entry.visits)} visitas`;
    }
    this.put('start', day(days[0]?.day ?? ''));
    this.put('end', day(days.at(-1)?.day ?? ''));
    this.put('peak', peak.day === '' ? 'Sem medições no período' : `Maior dia: ${day(peak.day)}, ${number.format(peak.visits)} visitas`);
  }

  private put(name: string, value: string): void {
    node(`overview-${name}`).textContent = value;
  }

  private fail(ticket: number, id: string, failure: unknown): void {
    if (ticket === this.generation && !isUnauthorized(failure)) node(id).textContent = errorMessage(failure);
  }
}

// After a decision: the menu number of one area, as the server counts it now.
export async function recount(api: AdminApi, area: string): Promise<void> {
  if (!api.hasSession()) return;
  const same = api.thisSession();
  try {
    const { items } = await api.read<{ items: { area: string; count: number }[] }>('/v1/admin/overview');
    if (same()) menuCount(area, items.find((item) => item.area === area)?.count ?? 0);
  } catch {
    // What was decided stays decided; the first screen counts again when it opens.
  }
}
