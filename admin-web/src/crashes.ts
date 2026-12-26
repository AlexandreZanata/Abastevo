import { ApiError, errorMessage, type AdminApi } from './api.js';
import { node } from './dom.js';

export const CRASHES_PATH = '/admin/crashes/';

export class CrashView {
  private ticket = 0;

  constructor(private readonly api: AdminApi) {}

  clear(): void {
    this.ticket++;
    node('crash-results').textContent = '';
  }

  async load(): Promise<void> {
    const ticket = ++this.ticket;
    const results = node('crash-results');
    results.textContent = 'Carregando…';
    try {
      const { groups } = await this.api.crashes();
      if (ticket !== this.ticket) return;
      results.textContent = groups.map(({ count, report, signature }) => [
        `${count} × Abastevo ${report.version} · Android API ${report.android} · ${report.model} · ${report.screen}`,
        `Grupo ${signature.slice(0, 12)}`,
        ...report.frames,
      ].join('\n')).join('\n\n') || 'Nenhum travamento informado.';
    } catch (error) {
      if (ticket !== this.ticket) return;
      results.textContent = error instanceof ApiError && error.status === 404
        ? 'Recebimento de relatórios desativado.' : errorMessage(error);
    }
  }
}
