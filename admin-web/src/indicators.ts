// Owner report: site, store, growth, regions, subscriptions and health.

import { errorMessage, isUnauthorized, type AdminApi, type OwnerOverview, type UsageReport } from './api.js';
import { node } from './dom.js';

export const INDICATORS_PATH = '/admin/indicators/';
type Day = OwnerOverview['days'][number] & { accounts_created?: number };
const number = new Intl.NumberFormat('pt-BR');
const stamp = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short', timeZone: 'America/Sao_Paulo' });
const pageNames = new Map([
  ['home', 'Início'], ['prices', 'Preços'], ['guide', 'Guias'], ['pauta', 'Pauta'], ['other', 'Outras páginas'],
]);
const regionNames = new Map([['unknown', 'Sem identificação'], ['other', 'Outros estados']]);
const values = ['visits', 'clicks', 'installs', 'new', 'total', 'paid', 'prices', 'pauta', 'checkouts', 'editions',
  'db', 'schema', 'pool', 'pending', 'failed', 'survey', 'errors', 'coverage'];
const sections = ['updated', 'error', 'regions', 'daily', 'pages', 'chart', 'start', 'end', 'range'];

function element<T extends HTMLElement = HTMLElement>(name: string): T {
  return node<T>('indicators-' + name);
}
function display(value: number | null | undefined): string {
  return typeof value === 'number' && Number.isFinite(value) ? number.format(value) : '—';
}
function output(name: string, value: string | number): void {
  element(name).textContent = typeof value === 'string' ? value : display(value);
}
function dateLabel(date: string): string {
  return date ? date.split('-').reverse().join('/') : '—';
}
function row(container: string, label: string, ...counts: (number | string | null | undefined)[]): void {
  const tr = document.createElement('tr');
  const th = document.createElement('th');
  th.setAttribute('scope', 'row');
  th.textContent = label;
  tr.appendChild(th);
  for (const count of counts) {
    const td = document.createElement('td');
    td.textContent = typeof count === 'string' ? count : display(count);
    tr.appendChild(td);
  }
  element(container).appendChild(tr);
}

export class IndicatorsView {
  private ticket = 0;
  private series: Day[] = [];

  constructor(private readonly api: AdminApi) {
    element('days').addEventListener('change', () => void this.load());
    element('metric').addEventListener('change', () => this.chart());
    element('form').addEventListener('submit', event => {
      event.preventDefault();
      void this.load();
    });
  }

  leave(): void {
    ++this.ticket;
    this.series = [];
    for (const key of values) {
      output(key, '—');
      element(key).className = '';
    }
    for (const key of sections) output(key, '');
  }

  reset(): void {
    element<HTMLSelectElement>('days').value = '30';
    element<HTMLSelectElement>('metric').value = 'visits';
  }

  async load(): Promise<void> {
    this.leave();
    const ticket = this.ticket;
    const select = element<HTMLSelectElement>('days');
    const days = [7, 30, 90, 400].includes(Number(select.value)) ? Number(select.value) : 30;
    select.value = String(days);
    output('updated', 'Atualizando indicadores…');
    const [report, usage] = await Promise.allSettled([this.api.ownerOverview(days), this.api.usage(days)]);
    if (ticket !== this.ticket || window.location.pathname !== INDICATORS_PATH) return;
    output('updated', '');
    try {
      if (report.status === 'rejected') throw report.reason;
      if (usage.status === 'rejected') output('error', 'Cadastros, consultas de preços e assinaturas do app indisponíveis.');
      this.render(report.value, usage.status === 'fulfilled' ? usage.value : null);
    } catch (error) {
      this.leave();
      if (!isUnauthorized(error)) output('error', errorMessage(error));
    }
  }

  private render(report: OwnerOverview, usage: UsageReport | null): void {
    const accounts = new Map(usage?.days.map(day => [day.day, day.accounts_created]));
    this.series = report.days.map(day => ({ ...day, accounts_created: accounts.get(day.day) }))
      .sort((a, b) => b.day.localeCompare(a.day));
    const sum = (field: 'visits' | 'play_clicks' | 'checkouts' | 'editions' | 'requests' | 'errors_5xx') =>
      this.series.reduce((total, day) => total + day[field], 0);
    output('updated', 'Atualizado em ' + stamp.format(new Date(report.generated_at)) + ' · Brasília');
    output('total', report.accounts_total);
    output('pauta', report.pauta_active);
    if (usage) {
      output('paid', usage.active_paid_accounts);
      output('new', usage.days.reduce((total, day) => total + day.accounts_created, 0));
      output('prices', usage.days.reduce((total, day) => total + day.price_reads, 0));
    }
    if (this.series.length) {
      output('visits', sum('visits'));
      output('clicks', sum('play_clicks'));
      output('checkouts', sum('checkouts'));
      output('editions', sum('editions'));
      output('errors', display(sum('errors_5xx')) + ' em ' + display(sum('requests')) + ' requisições');
    }
    const installs = this.series.flatMap(day => typeof day.play_installs === 'number' ? [day.play_installs] : []);
    if (installs.length) output('installs', installs.reduce((total, n) => total + n, 0));
    const coverage = installs.length ? `Play · ${installs.length} de ${this.series.length} dias` : 'Sem dados da Play no período';
    output('coverage', coverage + (report.play_last_day ? ' · Último dado em ' + dateLabel(report.play_last_day) : ''));
    for (const day of this.series) {
      row('daily', dateLabel(day.day), day.visits, day.play_clicks, day.play_installs, day.accounts_created,
        day.requests, day.errors_5xx, day.checkouts, day.editions);
    }
    for (const page of report.pages ?? []) row('pages', pageNames.get(page.page) ?? 'Outras páginas', page.visits, page.play_clicks);
    for (const entry of report.regions ?? []) {
      const value = (n: number) => !regionNames.has(entry.region) && n < 5 ? '0–4' : n;
      row('regions', regionNames.get(entry.region) ?? entry.region, value(entry.visits), value(entry.accounts), value(entry.requests));
    }
    if (!report.pages?.length) row('pages', 'Sem registros', null, null);
    if (!report.regions?.length) row('regions', 'Sem registros', null, null, null);
    const h = report.health;
    output('db', h.database ? 'Disponível' : 'Indisponível');
    output('schema', h.schema ? 'Atualizada' : 'Divergente');
    output('pool', display(h.pool_busy) + ' de ' + display(h.pool_total));
    output('pending', h.pending_jobs);
    output('failed', h.failed_jobs);
    output('survey', dateLabel(h.survey_end));
    for (const [key, ok] of [['db', h.database], ['schema', h.schema], ['failed', h.failed_jobs === 0]] as const) {
      element(key).className = ok ? 'indicators-ok' : 'indicators-warning';
    }
    this.chart();
  }

  private chart(): void {
    const key = element<HTMLSelectElement>('metric').value;
    const points = [...this.series].reverse().map(day => {
      const value = key === 'play_clicks' || key === 'play_installs' || key === 'accounts_created' ||
        key === 'requests' || key === 'errors_5xx' ? day[key] : day.visits;
      return { date: dateLabel(day.day), value };
    });
    output('chart', '');
    const measured = points.flatMap(p => typeof p.value === 'number' ? [p.value] : []);
    const peak = Math.max(0, ...measured);
    const high = points.find(p => p.value === peak);
    output('range', high ? `Maior volume diário de ${display(peak)} em ${high.date}` : 'Sem medições neste período.');
    output('start', points[0]?.date ?? '');
    output('end', points.at(-1)?.date ?? '');
    for (const p of points) {
      const bar = document.createElement('progress');
      bar.max = peak || 1;
      bar.value = p.value ?? 0;
      if (p.value == null) bar.className = 'indicators-missing';
      bar.title = p.date + ' · ' + display(p.value);
      element('chart').appendChild(bar);
    }
  }
}
