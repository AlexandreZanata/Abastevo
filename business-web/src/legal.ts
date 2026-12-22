import { type ApiError, type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, known, positive } from './reviewqueue.js';

const MANAGE = 'org.legal_entity.manage';
export const DECLARED = { DECLARED: 'Declarados', REVOKED: 'Revogados' };
export const HOLDER = { COMPANY: 'Pessoa jurídica (CNPJ)', NATURAL_PERSON: 'Pessoa física (CPF)' };
export const PLACE = { NOT_INFORMED: 'Não informado', HEAD_OFFICE: 'Matriz', BRANCH: 'Filial' };
export interface Entity { id: string; kind: keyof typeof HOLDER; name: string; identifier: string; state: keyof typeof DECLARED; revision: number }
export interface Place { id: string; cnpj: string; role: keyof typeof PLACE; name: string; city: string; revision: number }
export interface PlaceDraft { cnpj: string; role: string; name: string; city: string }
interface State { filter: Entity['state']; items: Entity[]; cursor: string; item: Entity | null; places: Place[]; morePlaces: string; full: string; saved: string }
const initial = (): State => ({ filter: 'DECLARED', items: [], cursor: '', item: null, places: [], morePlaces: '', full: '', saved: '' });
const line = (v: unknown, limit: number): v is string => typeof v === 'string' && [...v].length <= limit && !/[\p{Cc}\p{Cs}]/u.test(v);
const city = (v: unknown): v is string => typeof v === 'string' && /^([1-9][0-9]{6})?$/.test(v);
export const digits = (v: string): string => v.replace(/[.\/\-\s]/g, '').toUpperCase();
const cnpj = (v: string): boolean => /^[0-9A-Z]{12}[0-9]{2}$/.test(v);

export function parseEntity(raw: unknown): Entity {
  const v = record(raw);
  check(isUuid(v.id) && known(HOLDER, v.kind) && known(DECLARED, v.state) && line(v.legal_name, 120) && line(v.identifier, 32) && positive(v.revision) && isDataMode(v.data_mode));
  return { id: v.id, kind: v.kind, name: v.legal_name, identifier: v.identifier, state: v.state, revision: v.revision };
}
export function parsePlace(raw: unknown, entity: string): Place {
  const v = record(raw);
  check(isUuid(v.id) && v.legal_entity_id === entity && line(v.cnpj, 32) && known(PLACE, v.declared_role) && line(v.trade_name, 120) && city(v.municipality_code) && positive(v.revision));
  return { id: v.id, cnpj: v.cnpj, role: v.declared_role, name: v.trade_name, city: v.municipality_code, revision: v.revision };
}

// UC-ORG-02: who the company says it is. A declaration is never a verification,
// and a CPF stays masked until someone asks for it, which the audit records.
export class Legal extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Legal['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], initial);
  }
  get writes(): boolean { return this.active && this.has(MANAGE); }
  get edits(): boolean { return this.writes && this.state.item?.state === 'DECLARED'; }
  get houses(): boolean { return this.state.item?.kind === 'COMPANY'; }
  protected override refused(error: ApiError): string {
    if (error.fields.includes('cnpj') || error.fields.includes('identifier')) return 'Confira o número: os dígitos não são válidos ou já foram cadastrados.';
    return super.refused(error);
  }
  protected override kept(error: ApiError): Partial<State> {
    if (error.kind !== 'invalid') return { filter: this.state.filter };
    const { authority: _authority, busy: _busy, message: _message, ...shown } = this.state;
    return shown;
  }
  async #page<V extends { id: string }>(base: string, tail: string, body: object, cursor: string, held: V[], parse: (raw: unknown) => V, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + 'legal-entities/' + tail, { limit: 50, ...body, ...(cursor && { cursor }) }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= 50 && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor));
    const all = [...held, ...raw.items.map(parse)]; check(new Set(all.map(v => v.id)).size === all.length);
    return { all, next: raw.next_cursor };
  }
  async #list(base: string, filter: Entity['state'], signal: AbortSignal) {
    const { all, next } = await this.#page<Entity>(base, 'list', { state: filter }, '', [], parseEntity, signal);
    check(all.every(v => v.state === filter));
    return { filter, items: all, cursor: next };
  }
  #places(base: string, entity: Entity, cursor: string, held: Place[], signal: AbortSignal) {
    if (entity.kind !== 'COMPANY') return Promise.resolve({ all: [] as Place[], next: '' });
    return this.#page<Place>(base, entity.id + '/establishments/list', {}, cursor, held, raw => parsePlace(raw, entity.id), signal);
  }
  async list(filter = this.state.filter, append = false): Promise<void> {
    const { cursor, items } = this.state;
    if (this.locked || !known(DECLARED, filter) || append && (!cursor || filter !== this.state.filter)) return;
    await this.run(async (base, signal) => {
      if (append) { const { all, next } = await this.#page<Entity>(base, 'list', { state: filter }, cursor, items, parseEntity, signal); return { items: all, cursor: next, message: '' }; }
      const found = await this.#list(base, filter, signal);
      return { ...initial(), ...found, message: found.items.length ? '' : 'Nenhum cadastro nesta situação.' };
    });
  }
  async #open(base: string, id: string, signal: AbortSignal) {
    const item = parseEntity(await this.api.privatePost(base + 'legal-entities/' + id + '/read', {}, signal)); check(item.id === id);
    const { all, next } = await this.#places(base, item, '', [], signal);
    return { item, places: all, morePlaces: next, full: '' };
  }
  async open(id: string): Promise<void> {
    if (this.locked || !this.state.items.some(v => v.id === id)) return;
    await this.run(async (base, signal) => ({ ...await this.#open(base, id, signal), message: '' }));
  }
  async nextPlaces(): Promise<void> {
    const { item, places, morePlaces } = this.state;
    if (this.locked || !item || !morePlaces) return;
    await this.run(async (base, signal) => { const { all, next } = await this.#places(base, item, morePlaces, places, signal); return { places: all, morePlaces: next, message: '' }; });
  }
  async reveal(): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || item.kind !== 'NATURAL_PERSON' || !this.edits) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'legal-entities/' + item.id + '/identifier/read', {}, signal);
      check(raw.legal_entity_id === item.id && typeof raw.identifier === 'string' && /^\d{11}$/.test(raw.identifier));
      return { full: raw.identifier, message: 'Esta consulta ao CPF ficou registrada na auditoria.' };
    });
  }
  async #write(tail: string, body: object, operation: string, message: string, id = ''): Promise<void> {
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'legal-entities/' + tail, { schema_version: 1, operation_id: operation, ...body }, signal);
      check(isUuid(raw.legal_entity_id) && (!id || raw.legal_entity_id === id) && isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && ['DECLARED', 'REVOKED', 'REMOVED'].includes(String(raw.state)));
      received();
      const found = await this.#list(base, id && raw.state !== 'DECLARED' ? this.state.filter : 'DECLARED', signal);
      const shown = raw.state === 'DECLARED' ? await this.#open(base, raw.legal_entity_id, signal) : { item: null, places: [], morePlaces: '', full: '' };
      return { ...found, ...shown, saved: operation, message };
    }, true);
  }
  #place(draft: PlaceDraft, wanted: boolean): Record<string, string> | null {
    const trade = draft.name.trim();
    if (!known(PLACE, draft.role) || !line(trade, 120) || !city(draft.city) || wanted && !cnpj(digits(draft.cnpj))) { this.message('Confira o CNPJ, o nome fantasia e o código do município (7 números do IBGE).'); return null; }
    return { ...(wanted && { cnpj: digits(draft.cnpj) }), declared_role: draft.role, trade_name: trade, municipality_code: draft.city };
  }
  async create(kind: string, name: string, number: string, place: PlaceDraft, operation: string): Promise<void> {
    if (this.locked || !this.writes || !isUuid(operation) || !known(HOLDER, kind)) return;
    const identifier = digits(number), legal = name.trim(), person = kind === 'NATURAL_PERSON';
    if (!legal || !line(legal, 120) || !(person ? /^\d{11}$/.test(identifier) : cnpj(identifier))) { this.message('Informe o nome e o número completo do documento.'); return; }
    // The company's own CNPJ is its first establishment.
    const establishment = person ? null : this.#place(place, false);
    if (person || establishment) await this.#write('create', { kind, legal_name: legal, identifier, ...(person ? { purpose: 'VERIFICATION_AND_AGREEMENTS' } : { establishment }) }, operation, 'Cadastro declarado. Isso ainda não é uma verificação.');
  }
  async withdraw(operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.edits || !isUuid(operation)) return;
    await this.#write(item.id + '/withdraw', { revision: item.revision }, operation, 'Declaração retirada.', item.id);
  }
  async addPlace(draft: PlaceDraft, operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.edits || !this.houses || !isUuid(operation)) return;
    const body = this.#place(draft, true);
    if (body) await this.#write(item.id + '/establishments/create', { revision: item.revision, ...body }, operation, 'Estabelecimento cadastrado.', item.id);
  }
  async changePlace(id: string, draft: PlaceDraft, operation: string): Promise<void> {
    const { item, places } = this.state, place = places.find(v => v.id === id);
    if (this.locked || !item || !place || !this.edits || !isUuid(operation)) return;
    const body = this.#place(draft, false);
    if (body) await this.#write(item.id + '/establishments/' + id + '/change', { revision: place.revision, ...body }, operation, 'Estabelecimento atualizado.', item.id);
  }
}
