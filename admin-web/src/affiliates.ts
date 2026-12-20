import {
  ApiError, errorMessage, isUnauthorized, type AdminApi, type Affiliate, type AffiliateRow,
} from './api.js';
import { isUuid, reasonError } from './validators.js';

export const AFFILIATES_PATH = '/admin/affiliates/';
const currency = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' });
const rate = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2 });
const codePattern = /^[a-zA-Z0-9][a-zA-Z0-9-]{2,22}[a-zA-Z0-9]$/;

function field<T extends HTMLElement = HTMLInputElement>(id: string): T {
  const element = document.getElementById('affiliate-' + id);
  if (!element) throw new Error('missing affiliate control');
  return element as T;
}

function basisPoints(value: string): number {
  const match = /^(\d{1,3})(?:[.,](\d{1,2}))?$/.exec(value.trim());
  if (!match) return 0;
  const parsed = Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0'));
  return parsed > 10000 ? 0 : parsed;
}

export class AffiliateView {
  private generation = 0;
  private next = '';
  private enabled = false;
  private revision = 0;
  private saving = false;
  private retry: { body: string; id: string } | null = null;

  constructor(private readonly api: AdminApi) {
    field('refresh').addEventListener('click', () => void this.load());
    field('first').addEventListener('click', () => void this.load());
    field('next').addEventListener('click', () => void this.load(this.next));
    field('environment').addEventListener('change', () => void this.load());
    field('clear').addEventListener('click', () => this.edit());
    field('form').addEventListener('submit', event => {
      event.preventDefault();
      void this.save();
    });
  }

  leave(): void {
    ++this.generation;
    this.next = '';
    this.enabled = false;
    this.saving = false;
    this.edit();
    field('status').textContent = '';
    field('error').textContent = '';
    field('rows').textContent = '';
    for (const key of ['first', 'next', 'form', 'empty', 'table']) field(key).hidden = true;
  }

  async load(after = '', message = ''): Promise<void> {
    this.leave();
    const ticket = this.generation;
    const live = field('environment').value !== 'test';
    field('status').textContent = 'Consultando indicações…';
    try {
      const data = await this.api.affiliates(live, after);
      if (ticket !== this.generation) return;
      if (data.live !== live) throw new Error('wrong billing environment');
      this.next = data.next;
      this.enabled = data.enabled === true;
      field('status').textContent = this.enabled
        ? message || 'Programa ativo. Confira as indicações por código ou cookie autorizado.'
        : 'Programa desativado. Novas indicações, cookies e comissões estão suspensos. O histórico permanece disponível.';
      field('form').hidden = !this.enabled;
      field('table').hidden = data.items.length === 0;
      field('empty').hidden = data.items.length > 0;
      field('next').hidden = this.next === '';
      field('first').hidden = after === '';
      for (const item of data.items) this.row(item);
    } catch (error) {
      if (ticket !== this.generation) return;
      this.leave();
      if (!isUnauthorized(error)) field('error').textContent = errorMessage(error);
    }
  }

  private row(item: AffiliateRow): void {
    const row = document.createElement('tr');
    for (const value of [item.code, item.active ? 'Ativo' : 'Pausado', rate.format(item.bps / 100) + '%',
      String(item.via_code), String(item.via_cookie), String(item.invoices), currency.format(item.gross / 100),
      currency.format(item.refunded / 100), currency.format(item.commission / 100)]) {
      const cell = document.createElement(row.firstChild ? 'td' : 'th');
      if (!row.firstChild) cell.setAttribute('scope', 'row');
      cell.textContent = value;
      row.appendChild(cell);
    }
    const action = document.createElement('td');
    if (this.enabled) {
      const edit = document.createElement('button');
      edit.type = 'button';
      edit.className = 'admin-secondary';
      edit.textContent = 'Editar';
      edit.setAttribute('aria-label', 'Editar ' + item.code);
      edit.addEventListener('click', () => {
        if (this.saving) return;
        this.edit(item);
        field('rate').focus?.();
      });
      action.appendChild(edit);
    } else {
      action.textContent = 'Somente leitura';
    }
    row.appendChild(action);
    field('rows').appendChild(row);
  }

  private edit(item?: Affiliate): void {
    this.retry = null;
    this.revision = item?.revision ?? 0;
    field('heading').textContent = item ? 'Editar ' + item.code : 'Novo afiliado';
    field('code').value = item?.code ?? '';
    field('owner').value = item?.partner_id ?? '';
    field('code').readOnly = field('owner').readOnly = Boolean(item);
    field('rate').value = item ? rate.format(item.bps / 100) : '';
    field('active').checked = item?.active ?? false;
    field('share').hidden = !item?.active;
    field('link').value = item?.active ? 'https://abastevo.com.br/pauta/?ref=' + encodeURIComponent(item.code) : '';
    field('reason').value = '';
    field('form-error').textContent = '';
    field('save').disabled = field('clear').disabled = this.saving;
  }

  private async save(): Promise<void> {
    if (!this.enabled || this.saving) return;
    const reason = field('reason').value.trim();
    const raw = field('code').value.trim();
    const partner = field('owner').value.trim().toLowerCase();
    const bps = basisPoints(field('rate').value);
    const problem = !isUuid(partner) ? 'Informe o ID da conta no formato UUID.'
      : !codePattern.test(raw) ? 'Use de 4 a 24 letras, números ou hífens internos.'
      : !bps ? 'Informe uma taxa de 0,01 a 100 com até duas casas decimais.' : reasonError(reason);
    field('form-error').textContent = problem ?? '';
    if (problem) return;
    const body = {
      code: raw.toUpperCase(), partner_id: partner, bps, active: field('active').checked,
      revision: this.revision, reason,
    };
    const state = body.active ? 'ativar indicações' : 'pausar indicações';
    if (!window.confirm('Salvar ' + body.code + ' com comissão de ' + rate.format(bps / 100) + '% e ' + state + '?')) return;
    const ticket = this.generation;
    this.saving = true;
    field('save').disabled = field('clear').disabled = true;
    try {
      const serialized = JSON.stringify(body);
      if (this.retry?.body !== serialized) this.retry = { body: serialized, id: crypto.randomUUID() };
      const saved = await this.api.saveAffiliate(body, this.retry.id);
      if (ticket === this.generation) await this.load('', 'Cadastro salvo para ' + saved.code + '.');
    } catch (error) {
      if (ticket !== this.generation || isUnauthorized(error)) return;
      field('form-error').textContent = error instanceof ApiError && error.status === 409
        ? 'Confira se a conta está ativa e se já existe um código vinculado. Atualize a lista antes de editar novamente.'
        : errorMessage(error);
    } finally {
      if (ticket === this.generation) {
        this.saving = false;
        field('save').disabled = field('clear').disabled = false;
      }
    }
  }
}
