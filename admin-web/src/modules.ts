// What each module promises and does not keep (B-BR-MODULE-01 to 10). It only
// reads.

import { errorMessage, isUnauthorized, type AdminApi, type ModuleHealth, type ModuleIncident } from './api.js';
import { add, clear, node, when } from './dom.js';

export const MODULES_PATH = '/admin/modules/';

const LEVELS: Record<string, [label: string, tone: string]> = {
  BROKEN: ['Quebrado', 'wait'],
  DEGRADED: ['Com falha', 'wait'],
  HEALTHY: ['Em ordem', 'ok'],
};
const ORDER = ['BROKEN', 'DEGRADED', 'HEALTHY'];
// What every module answers for; the other sentences come with the answer.
const COMMON: Record<string, string> = {
  http: 'Pedidos a este módulo falham ou demoram demais.',
  jobs: 'Tarefas deste módulo falham ou estão paradas.',
};
// As the alert modules_unwatched.
const STOPPED_MS = 20 * 60e3;
const TABLES = ['modules-open', 'modules-closed', 'modules-rows'];
const number = new Intl.NumberFormat('pt-BR');

function worstFirst<T extends { level: string }>(items: T[]): T[] {
  return [...items].sort((a, b) => ORDER.indexOf(a.level) - ORDER.indexOf(b.level));
}

// An old look never passes as the state of now.
function summary(open: number, looked: string | null): string {
  if (looked === null) return 'Ninguém olhou os módulos ainda. A vigilância pode estar desligada.';
  const parts = [open === 0 ? 'Nenhum problema aberto.' : open === 1 ? '1 problema aberto.' : `${open} problemas abertos.`];
  parts.push(`Última olhada: ${when(looked)}.`);
  if (Date.now() - Date.parse(looked) > STOPPED_MS) parts.push('A vigilância parou, e o estado pode ter mudado desde então.');
  return parts.join(' ');
}

function level(row: HTMLElement, value: string): void {
  const [label, tone] = LEVELS[value] ?? [value, ''];
  add(add(row, 'td'), 'span', label, { class: 'portal-chip', 'data-tone': tone });
}

function incident(table: string, item: ModuleIncident): void {
  const row = add(node(table), 'tr');
  add(row, 'th', item.label, { scope: 'row' });
  level(row, item.level);
  add(row, 'td', item.says ?? COMMON[item.signal] ?? item.signal);
  add(row, 'td', [item.detail, item.revision.slice(0, 12)].filter(Boolean).join(' · '));
  add(row, 'td', when(item.opened_at));
  if (item.closed_at !== null) add(row, 'td', when(item.closed_at));
}

export class ModulesView {
  private generation = 0;

  constructor(private readonly api: AdminApi) {}

  async load(): Promise<void> {
    const ticket = ++this.generation;
    for (const id of TABLES) this.show(id, 0);
    node('modules-error').textContent = '';
    node('modules-status').textContent = 'Carregando…';
    try {
      const view = await this.api.moduleHealth();
      // A late answer never paints over another route.
      if (ticket === this.generation && window.location.pathname === MODULES_PATH) this.render(view);
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('modules-status').textContent = '';
      if (!isUnauthorized(failure)) node('modules-error').textContent = errorMessage(failure);
    }
  }

  private show(id: string, rows: number): void {
    clear(node(id));
    node(`${id}-table`).hidden = rows === 0;
  }

  private render({ looked_at, modules, incidents }: ModuleHealth): void {
    const open = worstFirst(incidents.filter(({ closed_at }) => closed_at === null));
    const closed = incidents.filter(({ closed_at }) => closed_at !== null);
    node('modules-status').textContent = summary(open.length, looked_at);
    this.show('modules-open', open.length);
    this.show('modules-closed', closed.length);
    this.show('modules-rows', modules.length);
    for (const item of open) incident('modules-open', item);
    for (const item of closed) incident('modules-closed', item);
    for (const item of worstFirst(modules)) {
      const row = add(node('modules-rows'), 'tr');
      add(row, 'th', item.label, { scope: 'row' });
      level(row, item.level);
      const blind = item.signals.filter(({ look }) => look === 'UNKNOWN').length;
      for (const count of [item.answered, item.failed, item.slow, blind]) add(row, 'td', number.format(count));
    }
  }
}
