// First screen: the work waiting for this person (BUC-BO-07), what was done
// last and, for the owner, the month at a glance.

import { auditActor, auditName } from './audit.js';
import { errorMessage, isUnauthorized, type AdminApi, type OwnerOverview } from './api.js';
import { add, button, clear, menuCount, node, when } from './dom.js';
import { MODULES_API, MODULES_PATH, troubled, unwatched, type ModuleHealth } from './modules.js';

export const OVERVIEW_PATH = '/admin/overview/';
const AREAS: Record<string, [label: string, path: string]> = {
  moderation: ['Denúncias para analisar', '/admin/moderation/'],
  helpdesk: ['Chamados aguardando resposta', '/admin/helpdesk/'],
  'station-claims': ['Pedidos de posto com documento', '/admin/stations/'],
  'coin-reviews': ['Visitas com moedas para analisar', '/admin/coins/'],
  'forum-comments': ['Comentários do fórum para revisar', '/admin/forum/'],
  'forum-topics': ['Tópicos do fórum para revisar', '/admin/forum/'],
  'forum-agenda': ['Posts agendados que precisam de você', '/admin/agenda/'],
  contributors: ['Contribuidores para conferir', '/admin/contributors/'],
  defense: ['Incidentes de defesa abertos', '/admin/defense/'],
  pilots: ['Empresas aguardando liberação', '/admin/pilots/'],
};
// Somebody has to look at these; nothing is decided about them here.
const WATCH: typeof AREAS = {
  sources: ['Fontes de dados que precisam de você', '/admin/sources/'],
};
interface Waiting { area: string; count: number; due?: number; unavailable?: boolean }
const VALUES = ['visits', 'clicks', 'installs', 'coverage', 'new', 'db', 'failed', 'survey', 'errors', 'modules'];
const number = new Intl.NumberFormat('pt-BR');
// The numbers of the menu. The one of Fórum has two kinds of work.
const BADGES = Object.keys(AREAS).filter((area) => area !== 'forum-topics');

function badge(area: string, items: Waiting[]): void {
  const parts = items.filter((item) => item.area === area || (area === 'forum-comments' && item.area === 'forum-topics'));
  // A number that the server could not count stays as it was.
  if (!parts.some((item) => item.unavailable)) menuCount(area, parts.reduce((total, item) => total + item.count, 0));
}

const day = (date: string): string => date.split('-').reverse().slice(0, 2).join('/');

export class OverviewView {
  private generation = 0;

  constructor(
    private readonly api: AdminApi,
    private readonly go: (path: string) => void,
    private readonly allows: (permission: string) => boolean,
    private readonly opens: (path: string) => boolean,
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
    for (const id of ['overview-list', 'overview-watch', 'overview-audit', 'overview-chart']) clear(node(id));
    node('overview-watch-part').hidden = true;
    for (const id of ['lead', 'status', 'error', 'audit-error', 'month-error', 'start', 'peak', 'end']) node(`overview-${id}`).textContent = '';
    for (const id of VALUES) node(`overview-${id}`).textContent = '—';
  }

  // The counts of the menu stay between pages and leave with the session.
  signOut(): void {
    this.leave();
    for (const area of BADGES) menuCount(area, 0);
  }

  async load(): Promise<void> {
    this.leave();
    const audit = this.allows('audit.read');
    const owner = this.allows('owner');
    node('overview-actions').hidden = !audit;
    for (const id of ['overview-month', 'overview-visits-day', 'overview-health']) node(id).hidden = !owner;
    const ticket = this.generation;
    await Promise.all([this.work(ticket), audit ? this.actions(ticket) : undefined, ...(owner ? [this.month(ticket), this.modules(ticket)] : [])]);
  }

  private async work(ticket: number): Promise<void> {
    node('overview-status').textContent = 'Carregando…';
    try {
      const { items } = await this.api.read<{ items: Waiting[] }>('/v1/admin/overview');
      if (ticket !== this.generation) return;
      for (const area of BADGES) badge(area, items);
      const unread: string[] = [];
      const waiting = this.lines('overview-list', AREAS, items, unread);
      this.lines('overview-watch', WATCH, items, unread);
      this.watched();
      const today = new Date().toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' });
      const lead = waiting === 0 ? (unread.length > 0 ? 'Não foi possível contar tudo.' : 'Nada espera uma decisão sua.') : waiting === 1 ? '1 item espera uma decisão.' : `${number.format(waiting)} itens esperam uma decisão.`;
      node('overview-lead').textContent = `${today.charAt(0).toUpperCase()}${today.slice(1)}. ${lead}`;
      node('overview-status').textContent = unread.length > 0 ? `Não foi possível contar: ${unread.join(', ')}.` : waiting === 0 ? 'Nada pendente nas suas áreas.' : '';
    } catch (failure) {
      this.fail(ticket, 'overview-error', failure);
      if (ticket === this.generation) node('overview-status').textContent = '';
    }
  }

  // Writes what waits in these areas and gives the total. One that the server
  // could not count goes to `unread` instead of being taken for empty.
  private lines(id: string, areas: typeof AREAS, items: Waiting[], unread: string[]): number {
    let total = 0;
    for (const [area, [label, path]] of Object.entries(areas)) {
      const { count, due = 0, unavailable = false } = items.find((item) => item.area === area) ?? { count: 0 };
      if (!this.opens(path)) continue;
      if (unavailable) unread.push(label);
      if (unavailable || count === 0) continue;
      total += count;
      const text = this.line(id, label, path, count);
      if (due > 0) add(text, 'span', `${number.format(due)} ${due === 1 ? 'vence' : 'vencem'} em menos de 6 horas`, { class: 'portal-chip', 'data-tone': 'wait' });
    }
    return total;
  }

  private line(id: string, label: string, path: string, count: number): HTMLElement {
    const open = button(add(node(id), 'li'), '', () => this.go(path), '');
    add(open, 'strong', String(count));
    return add(open, 'span', label);
  }

  private watched(): void {
    node('overview-watch-part').hidden = node('overview-watch').children.length === 0;
  }

  // Of the owner only. A number that is old or did not come stays unknown, and the
  // page of the modules says why (B-BR-BO-118).
  private async modules(ticket: number): Promise<void> {
    try {
      const health = await this.api.read<ModuleHealth>(MODULES_API);
      if (ticket !== this.generation || unwatched(health)) return;
      const count = troubled(health).length;
      this.put('modules', number.format(count));
      if (count > 0) this.line('overview-watch', 'Módulos com problema', MODULES_PATH, count);
      this.watched();
    } catch {
      // Unknown, as said above.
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
    else if (!isUnauthorized(usage.reason)) node('overview-month-error').textContent = `Cadastros: ${errorMessage(usage.reason)}`;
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
    const { items } = await api.read<{ items: Waiting[] }>('/v1/admin/overview');
    if (same()) badge(area, items);
  } catch {
    // What was decided stays decided; the first screen counts again when it opens.
  }
}
