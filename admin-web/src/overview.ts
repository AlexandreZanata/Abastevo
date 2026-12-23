// First screen: the work waiting for this person (BUC-BO-07).

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, clear, node } from './dom.js';

export const OVERVIEW_PATH = '/admin/overview/';
const AREAS: Record<string, [label: string, path: string]> = {
  moderation: ['Denúncias para analisar', '/admin/moderation/'],
  'station-claims': ['Pedidos de posto com documento', '/admin/stations/'],
  'coin-reviews': ['Visitas com moedas para analisar', '/admin/coins/'],
  pilots: ['Empresas aguardando liberação', '/admin/pilots/'],
  'forum-comments': ['Comentários do fórum para revisar', '/admin/forum/'],
  contributors: ['Contribuidores para conferir', '/admin/contributors/'],
};

export class OverviewView {
  private generation = 0;

  constructor(private readonly api: AdminApi, private readonly go: (path: string) => void) {}

  leave(): void {
    ++this.generation;
    clear(node('overview-list'));
    node('overview-status').textContent = '';
    node('overview-error').textContent = '';
  }

  async load(): Promise<void> {
    const ticket = ++this.generation;
    node('overview-status').textContent = 'Carregando…';
    try {
      const { items } = await this.api.read<{ items: { area: string; count: number }[] }>('/v1/admin/overview');
      if (ticket !== this.generation) return;
      const list = node('overview-list');
      clear(list);
      const waiting = items.filter((item) => item.count > 0 && item.area in AREAS);
      for (const item of waiting) {
        const [text, path] = AREAS[item.area] ?? ['', ''];
        button(add(list, 'li'), `${text}: ${item.count}`, () => this.go(path));
      }
      node('overview-status').textContent = waiting.length === 0 ? 'Nada pendente nas suas áreas.' : '';
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('overview-status').textContent = '';
      if (!isUnauthorized(failure)) node('overview-error').textContent = errorMessage(failure);
    }
  }
}
