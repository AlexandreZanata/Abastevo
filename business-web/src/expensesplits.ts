import { ApiError, type CompanyTransport } from './api.js';
import { type Choice, destinations } from './budgets.js';
import { cents, typed } from './expensereviews.js';
import { type Authority, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive, REVIEW, validReason } from './reviewqueue.js';

export const PLACES = { COST_CENTRE: 'Centros de custo', ASSET: 'Veículos e equipamentos' };
type Places = keyof typeof PLACES;
const DIVISION = { ...PLACES, NONE: '' };
const RIGHT = 'exp.expense.review', MOST = 50;
const amount = (v: unknown): v is string => typeof v === 'string' && /^[1-9]\d{0,12}$/.test(v) && Number(v) <= 1_000_000_000_000;
const text = (v: unknown): v is string => typeof v === 'string' && v.length <= 400;
const named = (place: { name: string; code: string }) => [place.name, place.code].filter(Boolean).join(' · ');
function place(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.id) && text(v.name) && v.name && text(v.code));
  return named({ name: v.name, code: v.code });
}

// B-BR-EMP-801: the centavos left over go to the first places on screen, one
// each. The allocator of the server gives the same parts.
export function equalParts(total: string, count: number): string[] {
  const all = BigInt(total), places = BigInt(count);
  return Array.from({ length: count }, (_, i) => String(all / places + (BigInt(i) < all % places ? 1n : 0n)));
}

export function parseSplit(raw: unknown, id: string) {
  const v = record(raw);
  check(v.expense_id === id && known(REVIEW, v.state) && positive(v.sequence) && Array.isArray(v.versions) && v.split_version === v.versions.length &&
    (v.amount_centavos === undefined || v.state === 'APPROVED' && (v.amount_centavos === '0' || amount(v.amount_centavos))));
  const total = v.amount_centavos ?? '', last = v.versions.length;
  const versions = v.versions.map((value, index) => {
    const s = record(value), dimension = s.dimension;
    check(s.split_version === index + 1 && known(DIVISION, dimension) && amount(s.amount_centavos) && validReason(s.reason) &&
      instant(s.recorded_at) && typeof s.in_effect === 'boolean' && Array.isArray(s.parts));
    const parts = s.parts.map(value => {
      const p = record(value);
      check(isUuid(p.target_id) && text(p.name) && p.name && text(p.code) && amount(p.amount_centavos));
      return { id: p.target_id, name: named({ name: p.name, code: p.code }), amount: p.amount_centavos };
    });
    // Never show parts that do not add up to what was divided.
    check(new Set(parts.map(p => p.id)).size === parts.length && (dimension === 'NONE' ? !parts.length :
      parts.length > 1 && parts.length <= MOST && String(parts.reduce((sum, p) => sum + BigInt(p.amount), 0n)) === s.amount_centavos));
    check(!s.in_effect || index + 1 === last && dimension !== 'NONE' && s.amount_centavos === total);
    return { dimension, amount: s.amount_centavos, reason: s.reason, at: s.recorded_at, current: s.in_effect, parts };
  });
  return { sequence: v.sequence, version: last, total: total as string, vehicle: place(v.asset), centre: v.cost_centre === undefined ? '' : place(v.cost_centre),
    versions, current: versions.find(s => s.current) ?? null };
}
type View = ReturnType<typeof parseSplit>;
// amount is the text of the field, in reais.
interface Part extends Choice { amount: string }
interface State { view: View | null; dimension: Places | ''; choices: Choice[]; more: string; parts: Part[] }

export class ExpenseSplits extends CompanyPanel<State> {
  #id = '';
  #key = '';
  constructor(api: CompanyTransport, render: (state: ExpenseSplits['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [RIGHT], () => ({ view: null, dimension: '', choices: [], more: '', parts: [] }));
  }
  // One approved expense at a time. Another one, or another company, drops what was typed.
  follow(expense: { id: string; revision: number } | null, authority: Authority | null) {
    const wanted = expense && authority?.permissions?.includes(RIGHT) ? expense : null, key = wanted ? wanted.id + ':' + wanted.revision : '';
    if (key === this.#key && (!key || authority === this.state.authority)) { if (key) this.message(this.state.message); return; }
    this.#key = key; this.#id = wanted?.id ?? '';
    this.select(wanted ? authority! : undefined);
  }
  protected refused(error: ApiError): string {
    if (error.code === 'BUDGET_EXCEEDED') return 'Um dos destinos que passam a receber mais ficaria acima do limite do orçamento dele. Ajuste as partes ou consulte o responsável financeiro.';
    if (error.kind === 'invalid') return 'A empresa recusou a divisão. Confira se todos os destinos ainda estão ativos e se as partes somam o valor aprovado.';
    return super.refused(error);
  }
  // These two refusals change nothing, so the parts stay for a correction.
  protected kept(error: ApiError): Partial<State> {
    if (error.code !== 'BUDGET_EXCEEDED' && error.kind !== 'invalid') return {};
    const { view, dimension, choices, more, parts } = this.state;
    return { view, dimension, choices, more, parts };
  }
  async #read(base: string, signal: AbortSignal) {
    const view = parseSplit(await this.api.privatePost(base + 'expenses/' + this.#id + '/split/read', {}, signal), this.#id);
    const dimension: Places | '' = view.current && view.current.dimension !== 'NONE' ? view.current.dimension : '';
    return { view, dimension, choices: [], more: '', parts: (view.current?.parts ?? []).map(p => ({ ...p, amount: typed(p.amount) })) };
  }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => ({ ...await this.#read(base, signal), message: 'Divisão consultada.' }));
  }
  async choose(dimension: Places, append = false) {
    const { authority, choices, more, parts } = this.state, same = dimension === this.state.dimension;
    if (!authority || this.locked || !this.state.view?.total || append && (!more || !same)) return;
    const cursor = append ? more : '';
    await this.run(async (_, signal) => {
      let page, items;
      try {
        page = await destinations(this.api, authority.organization.id, dimension, cursor, signal);
        items = append ? [...choices, ...page.items] : page.items;
        check(new Set(items.map(item => item.id)).size === items.length && (!page.next || page.next !== cursor));
      } catch (error) {
        if (error instanceof ApiError && error.kind !== 'unavailable' && error.kind !== 'limited') throw error;
        return { message: 'Não foi possível consultar os destinos. Tente novamente.' }; // What was typed stays.
      }
      return { dimension, choices: items, more: page.next, parts: same ? parts : [], message: items.length ? 'Inclua os destinos e informe a parte de cada um.' : 'Nenhum destino ativo encontrado.' };
    });
  }
  #edit(parts: Part[], message = '') { this.state.parts = parts; this.message(message); }
  add(id: string) {
    const { choices, parts } = this.state, choice = choices.find(item => item.id === id);
    if (this.locked || !choice || parts.some(p => p.id === id)) return;
    if (parts.length === MOST) { this.message('Uma divisão aceita até ' + MOST + ' destinos.'); return; }
    this.#edit([...parts, { ...choice, amount: '' }]);
  }
  remove(id: string) { if (!this.locked) this.#edit(this.state.parts.filter(p => p.id !== id)); }
  // The field keeps what is typed, so nothing is drawn again.
  type(id: string, value: string) { const part = this.state.parts.find(p => p.id === id); if (part && !this.locked) part.amount = value; }
  level() {
    const { view, parts } = this.state;
    if (this.locked || !view?.total) return;
    if (parts.length < 2 || BigInt(view.total) < BigInt(parts.length)) { this.message('Inclua pelo menos dois destinos, com um centavo ou mais para cada um.'); return; }
    const amounts = equalParts(view.total, parts.length);
    this.#edit(parts.map((p, i) => ({ ...p, amount: typed(amounts[i]) })), 'Partes iguais. Se sobram centavos, eles ficam com os primeiros destinos da lista.');
  }
  // What is still to be given, negative when the parts pass the amount, or null
  // while a field has something that is not an amount.
  get rest(): bigint | null {
    const { view, parts } = this.state;
    if (!view?.total) return null;
    let rest = BigInt(view.total);
    for (const part of parts) {
      const value = part.amount.trim() === '' ? '0' : cents(part.amount);
      if (value === null) return null;
      rest -= BigInt(value);
    }
    return rest;
  }
  // The problem of the parts on screen, or '' when they can be sent.
  problem(reason: string): string {
    const { view, parts } = this.state;
    if (parts.length < 2) return 'Inclua pelo menos dois destinos.';
    if (this.rest === null || parts.some(p => !Number(cents(p.amount)))) return 'Informe a parte de cada destino em reais, maior que zero e sem separador de milhar.';
    if (this.rest !== 0n) return 'As partes precisam somar o valor aprovado.';
    if (!validReason(reason)) return 'Informe o motivo em uma linha de até 280 caracteres.';
    const now = view!.current?.parts ?? [];
    if (now.length === parts.length && parts.every((p, i) => p.id === now[i].id && cents(p.amount) === now[i].amount)) return 'A divisão é a que já está em uso.';
    return '';
  }
  async save(reason: string, operation: string) {
    const { dimension, parts } = this.state;
    if (this.locked || !this.active || !this.state.view?.total || !dimension) return;
    const problem = this.problem(reason);
    if (problem) { this.message(problem); return; }
    await this.#send(dimension, parts.map(p => ({ target_id: p.id, amount_centavos: cents(p.amount)! })), reason, operation, 'Divisão salva. O total da empresa não mudou.');
  }
  async end(reason: string, operation: string) {
    if (this.locked || !this.active || !this.state.view?.current) return;
    if (!validReason(reason)) { this.message('Informe o motivo em uma linha de até 280 caracteres.'); return; }
    await this.#send('NONE', [], reason, operation, 'Divisão desfeita. O valor voltou para o destino registrado na despesa.');
  }
  async #send(dimension: Places | 'NONE', parts: { target_id: string; amount_centavos: string }[], reason: string, operation: string, message: string) {
    const { sequence, version } = this.state.view!;
    if (!isUuid(operation)) return;
    const body = { schema_version: 1, operation_id: operation, revision: sequence, split_version: version, dimension, parts, reason };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'expenses/' + this.#id + '/split/save', body, signal);
      check(typeof ack.replayed === 'boolean' && ack.split_version === version + 1);
      received(); check(!signal.aborted);
      const next = await this.#read(base, signal);
      check(next.view.version > version);
      return { ...next, message };
    }, true);
  }
}
