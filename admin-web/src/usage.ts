// Usage funnel view (B-BR-USAGE-04): request counts per Brasília day,
// never people. Rendered with textContent and createElement only.

import { errorMessage, isUnauthorized, type AdminApi, type UsageReport } from './api.js';

export const USAGE_PATH = '/admin/usage/';
const WINDOWS = [7, 30, 90, 400];
const DEFAULT_DAYS = 30;
const COUNT_FORMAT = new Intl.NumberFormat('pt-BR');

function node<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (found === null) throw new Error(`missing element #${id}`);
  return found as T;
}

function brazilianDate(day: string): string {
  const [year, month, date] = day.split('-');
  return `${date}/${month}/${year}`;
}

export class UsageView {
  private generation = 0;

  constructor(private readonly api: AdminApi) {
    node<HTMLSelectElement>('usage-days').addEventListener('change', () => void this.load());
    node<HTMLFormElement>('usage-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.load();
    });
  }

  leave(): void {
    ++this.generation;
    this.render(null);
    for (const id of ['usage-status', 'usage-error']) node(id).textContent = '';
  }

  reset(): void {
    node<HTMLSelectElement>('usage-days').value = String(DEFAULT_DAYS);
  }

  async load(): Promise<void> {
    const ticket = ++this.generation;
    const select = node<HTMLSelectElement>('usage-days');
    const chosen = Number(select.value);
    const days = WINDOWS.includes(chosen) ? chosen : DEFAULT_DAYS;
    select.value = String(days);
    const error = node('usage-error');
    const status = node('usage-status');
    error.textContent = '';
    status.textContent = 'Carregando…';
    try {
      const report = await this.api.usage(days);
      // A late answer never paints over another route.
      if (ticket === this.generation && window.location.pathname === USAGE_PATH) this.render(report);
    } catch (failure) {
      if (ticket !== this.generation) return;
      this.render(null);
      if (!isUnauthorized(failure)) error.textContent = errorMessage(failure);
    } finally {
      if (ticket === this.generation) status.textContent = '';
    }
  }

  private render(report: UsageReport | null): void {
    const rows = node('usage-rows');
    while (rows.firstChild) rows.removeChild(rows.firstChild);
    node('usage-paid').textContent = report === null ? '—' : COUNT_FORMAT.format(report.active_paid_accounts);
    for (const day of report?.days ?? []) {
      const row = document.createElement('tr');
      const counts = [day.price_reads, day.premium_status_checks, day.premium_catalog_reads, day.purchase_verifications, day.accounts_created];
      [brazilianDate(day.day), ...counts.map((n) => COUNT_FORMAT.format(n))].forEach((text, index) => {
        const cell = document.createElement(index === 0 ? 'th' : 'td');
        if (index === 0) cell.setAttribute('scope', 'row');
        cell.textContent = text;
        row.appendChild(cell);
      });
      rows.appendChild(row);
    }
  }
}
