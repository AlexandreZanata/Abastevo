import { type ApiError, type CompanyTransport } from './api.js';
import { CATEGORIES } from './expensereviews.js';
import { type Authority, isUuid, may, record } from './model.js';
import { CompanyPanel, RecordPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';

const ROOT = 'expense-categories/', LONGEST = 60;
const label = (v: unknown): v is string => typeof v === 'string' && v !== '' && [...v].length <= LONGEST;
const refusal = (error: ApiError) => error.code === 'VALIDATION_FAILED' && error.fields.includes('name');

// B-BR-EMP-810: the name as the server keeps it, or '' when it is not one.
export function categoryName(raw: string): string {
  const name = raw.trim().replace(/\s+/g, ' ');
  return label(name) && !/[\p{Cc}\p{Cf}]/u.test(name) ? name.normalize('NFC') : '';
}

export function parseCategories(raw: unknown) {
  const v = record(raw);
  check(Array.isArray(v.items) && v.items.length <= 200 && positive(v.limit));
  const items = v.items.map(value => {
    const c = record(value);
    check(isUuid(c.category_id) && positive(c.category_version) && known(CATEGORIES, c.category) && label(c.name) && (c.state === 'ACTIVE' || c.state === 'RETIRED') && instant(c.changed_at));
    return { id: c.category_id, version: c.category_version, category: c.category, name: c.name, active: c.state === 'ACTIVE', at: c.changed_at };
  });
  check(new Set(items.map(c => c.id)).size === items.length);
  return { items, limit: v.limit };
}
export type Category = ReturnType<typeof parseCategories>['items'][number];
interface Catalogue { items: Category[] | null; limit: number; editing: Category | null }

export class ExpenseCategories extends CompanyPanel<Catalogue> {
  constructor(api: CompanyTransport, render: (state: ExpenseCategories['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, ['org.settings.manage'], () => ({ items: null, limit: 0, editing: null }));
  }
  get full(): boolean { return this.state.items !== null && this.state.items.filter(c => c.active).length >= this.state.limit; }
  protected refused(error: ApiError): string {
    return refusal(error) ? 'Já existe uma categoria ativa com este nome.' : super.refused(error);
  }
  // A refused name changes nothing, so it stays for a correction.
  protected kept(error: ApiError): Partial<Catalogue> {
    const { items, limit, editing } = this.state;
    return error.kind === 'invalid' ? { items, limit, editing } : {};
  }
  async #read(base: string, signal: AbortSignal) { return { ...parseCategories(await this.api.privatePost(base + ROOT + 'list', {}, signal)), editing: null }; }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const next = await this.#read(base, signal);
      return { ...next, message: next.items.some(c => c.active) ? 'Categorias da empresa consultadas.' : 'A empresa usa só as categorias fixas.' };
    });
  }
  edit(id: string) {
    if (this.locked) return;
    this.state.editing = this.state.items?.find(c => c.id === id && c.active) ?? null; this.message('');
  }
  async save(raw: string, category: string, operation: string) {
    const { items, editing } = this.state, name = categoryName(raw);
    if (this.locked || !this.active || !items) return;
    if (!name) { this.message('Informe um nome de até ' + LONGEST + ' caracteres.'); return; }
    if (editing) {
      if (name === editing.name) { this.message('O nome é o que já está em uso.'); return; }
      await this.#send({ action: 'RENAME', category_id: editing.id, category_version: editing.version, name }, editing.version, operation, 'Nome salvo. As despesas anteriores continuam com o nome antigo.');
      return;
    }
    if (!known(CATEGORIES, category)) { this.message('Selecione a categoria fixa.'); return; }
    if (this.full) return;
    await this.#send({ action: 'CREATE', category, name }, 0, operation, 'Categoria criada. Quem analisa as despesas já pode escolher.');
  }
  async retire(id: string, operation: string) {
    const item = this.state.items?.find(c => c.id === id && c.active);
    if (this.locked || !this.active || !item) return;
    await this.#send({ action: 'RETIRE', category_id: item.id, category_version: item.version }, item.version, operation, 'Categoria encerrada. As despesas que já a usam não mudaram.');
  }
  async #send(change: Record<string, unknown>, version: number, operation: string, message: string) {
    if (!isUuid(operation)) return;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + 'save', { schema_version: 1, operation_id: operation, ...change }, signal);
      check(typeof ack.replayed === 'boolean' && ack.category_id === (change.category_id ?? operation) && ack.category_version === version + 1);
      received(); check(!signal.aborted);
      return { ...await this.#read(base, signal), message };
    }, true);
  }
}

export function parseChoice(raw: unknown, id: string) {
  const v = record(raw);
  check(v.expense_id === id && positive(v.sequence) && known(CATEGORIES, v.category) && Array.isArray(v.choices) && v.choice_revision === v.choices.length && Array.isArray(v.options) && v.options.length <= 100);
  const last = v.choices.length, fixed = v.category;
  const choices = v.choices.map((value, index) => {
    const c = record(value), removed = c.category_id === undefined;
    check(c.choice_revision === index + 1 && known(CATEGORIES, c.category) && instant(c.recorded_at) && typeof c.in_effect === 'boolean' &&
      (removed ? c.category_version === undefined && c.name === undefined : isUuid(c.category_id) && positive(c.category_version) && label(c.name)) &&
      (!c.in_effect || index + 1 === last && !removed && c.category === fixed));
    return { id: (c.category_id ?? '') as string, version: (c.category_version ?? 0) as number, name: (c.name ?? '') as string, category: c.category, at: c.recorded_at, current: c.in_effect };
  });
  const options = v.options.map(value => {
    const o = record(value);
    check(isUuid(o.category_id) && positive(o.category_version) && label(o.name));
    return { id: o.category_id, version: o.category_version, name: o.name };
  });
  check(new Set(options.map(o => o.id)).size === options.length);
  return { sequence: v.sequence, revision: last, category: fixed, choices, options, current: choices.find(c => c.current) ?? null };
}
interface Choice { view: ReturnType<typeof parseChoice> | null }

// B-BR-EMP-812: the company category of one expense, for who reviews it.
export class ExpenseCategory extends RecordPanel<Choice> {
  constructor(api: CompanyTransport, render: (state: ExpenseCategory['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, ['exp.expense.review'], () => ({ view: null }));
  }
  protected follows(authority: Authority) { return may(authority, 'exp.expense.review'); }
  async #read(base: string, signal: AbortSignal) { return parseChoice(await this.api.privatePost(base + 'expenses/' + this.id + '/category/read', {}, signal), this.id); }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => ({ view: await this.#read(base, signal), message: 'Categoria consultada.' }));
  }
  // An empty id takes the category off the expense.
  async save(id: string, operation: string) {
    const { view } = this.state, option = view?.options.find(o => o.id === id);
    if (this.locked || !this.active || !view || !isUuid(operation) || id && !option || !id && !view.current) return;
    if (option && option.id === view.current?.id && option.version === view.current.version) { this.message('A despesa já está nesta categoria.'); return; }
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'expenses/' + this.id + '/category/set', { schema_version: 1, operation_id: operation, revision: view.sequence, choice_revision: view.revision,
        ...(option ? { category_id: option.id, category_version: option.version } : { category_id: 'NONE' }) }, signal);
      check(typeof ack.replayed === 'boolean' && ack.choice_revision === view.revision + 1);
      received(); check(!signal.aborted);
      const next = await this.#read(base, signal);
      check(next.revision > view.revision);
      return { view: next, message: option ? 'Categoria salva. Relatórios e orçamentos continuam pela categoria fixa.' : 'Categoria retirada. A despesa fica só com a categoria fixa.' };
    }, true);
  }
}
