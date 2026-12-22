import { type ApiError, type CompanyTransport } from './api.js';
import { AgreementsApi, type AgreementsTransport } from './agreements.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';

const ROOT = 'fleet/suppliers/', MANAGE = 'fleet.supplier.manage';
export const KIND = { WORKSHOP: 'Oficina', PARTS: 'Peças', STATION: 'Posto', LESSOR: 'Locadora', INSURER: 'Seguradora', OTHER: 'Outro' };
export type Kind = keyof typeof KIND;
export const STATES = ['AC','AL','AM','AP','BA','CE','DF','ES','GO','MA','MG','MS','MT','PA','PB','PE','PI','PR','RJ','RN','RO','RR','RS','SC','SE','SP','TO'];
export interface SupplierFields {
  kinds: string[]; name: string; legalName: string; municipality: string; state: string; station: string;
  // Absent where the company mode does not store them, or when a masked
  // document was not touched.
  document?: string; contact?: string;
}
const text = (v: unknown, limit: number): v is string => typeof v === 'string' && v.trim() !== '' && !/[\p{Cc}\p{Cs}]/u.test(v) && [...v].length <= limit;
const optional = (v: unknown, limit: number) => v === undefined || text(v, limit);
const kindsOf = (v: unknown): v is Kind[] => Array.isArray(v) && v.length > 0 && new Set(v).size === v.length && v.every(k => known(KIND, k));

function parse(raw: unknown, archived: boolean) {
  const v = record(raw);
  check(isUuid(v.supplier_id) && positive(v.revision) && kindsOf(v.kinds) && text(v.name, 120) && optional(v.legal_name, 160) &&
    optional(v.municipality, 120) && optional(v.contact, 160) && optional(v.station_name, 400) &&
    (v.state === undefined || STATES.includes(String(v.state))) && (v.station_id === undefined || isUuid(v.station_id)) &&
    (v.document_kind === undefined ? v.document === undefined : typeof v.document === 'string' &&
      (v.document_kind === 'CNPJ' ? /^[A-Z0-9]{12}\d{2}$/ : /^\*{3}\.\*{3}\.\*{3}-\d{2}$/).test(v.document)) &&
    instant(v.updated_at) && (archived ? instant(v.archived_at) : v.archived_at === undefined));
  const field = (value: unknown) => typeof value === 'string' ? value : '';
  return { id: v.supplier_id, revision: v.revision, kinds: v.kinds, name: v.name, legalName: field(v.legal_name), document: field(v.document),
    documentKind: field(v.document_kind), municipality: field(v.municipality), state: field(v.state), contact: field(v.contact),
    station: field(v.station_id), stationName: field(v.station_name), archivedAt: field(v.archived_at) };
}
export type Supplier = ReturnType<typeof parse>;
export interface SupplierName { id: string; name: string; kinds: Kind[]; archived: boolean }

// Every person who can see the fleet can name a supplier. The names carry no
// document and no contact.
export async function supplierNames(api: CompanyTransport, organization: string, signal: AbortSignal): Promise<SupplierName[]> {
  const items: SupplierName[] = [];
  for (let cursor = '', page = 0; page < 20; page++) {
    const raw = await api.privatePost('/v1/orgs/' + organization + '/' + ROOT + 'names/list', { limit: 100, ...(cursor && { cursor }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 100 && typeof raw.next_cursor === 'string' && (!raw.next_cursor || raw.next_cursor !== cursor));
    for (const value of raw.items) {
      const v = record(value);
      check(isUuid(v.supplier_id) && text(v.name, 120) && kindsOf(v.kinds) && typeof v.archived === 'boolean');
      items.push({ id: v.supplier_id, name: v.name, kinds: v.kinds, archived: v.archived });
    }
    cursor = raw.next_cursor;
    if (!cursor) break;
  }
  check(new Set(items.map(v => v.id)).size === items.length);
  return items;
}
export const supplierLabel = (names: SupplierName[], id: string): string => {
  const found = names.find(v => v.id === id);
  return found ? found.name + (found.archived ? ' (arquivado)' : '') : 'Fornecedor não consultado';
};

interface Filter { archived: boolean; kind: string; text: string }
interface State { items: Supplier[]; cursor: string; filter: Filter; station: { id: string; name: string } | null; saved: number }
const initial = (): State => ({ items: [], cursor: '', filter: { archived: false, kind: '', text: '' }, station: null, saved: 0 });
export class Suppliers extends CompanyPanel<State> {
  readonly #stations: AgreementsApi;
  constructor(api: AgreementsTransport, render: (state: Suppliers['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], initial);
    this.#stations = new AgreementsApi(api);
  }
  // Pilot companies do not store documents or contacts of third parties.
  get restricted(): boolean { return this.state.authority?.organization.dataMode === 'PILOT'; }
  protected refused(error: ApiError): string {
    if (error.code === 'SUPPLIER_DOCUMENT_TAKEN') return 'Outro fornecedor em uso já tem este documento. Procure por ele antes de cadastrar.';
    if (error.kind === 'invalid') return 'O servidor recusou os dados. Confira o nome, o tipo, os dígitos do documento e o posto vinculado.';
    return super.refused(error);
  }
  // A refused command says nothing about the page already on screen, except
  // when the record itself changed.
  protected kept(error: ApiError): Partial<State> {
    const { items, cursor, filter, station, saved } = this.state;
    return error.kind === 'conflict' && error.code !== 'SUPPLIER_DOCUMENT_TAKEN' || error.kind === 'denied' ? { filter, saved } : { items, cursor, filter, station, saved };
  }
  async #read(base: string, filter: Filter, signal: AbortSignal, cursor = '') {
    const body = { limit: 20, ...(filter.archived && { archived: true }), ...(filter.kind && { kind: filter.kind }), ...(filter.text && { text: filter.text }), ...(cursor && { cursor }) };
    const raw = await this.api.privatePost(base + ROOT + 'list', body, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' &&
      (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const items = [...(cursor ? this.state.items : []), ...raw.items.map(v => parse(v, filter.archived))];
    check(new Set(items.map(v => v.id)).size === items.length);
    return { items, cursor: raw.next_cursor, filter, station: null };
  }
  async list(filter: Filter = this.state.filter, append = false) {
    const { cursor } = this.state;
    const wanted = { ...filter, text: filter.text.trim() };
    if (this.locked || append && !cursor || wanted.kind && !known(KIND, wanted.kind) || [...wanted.text].length > 120) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, wanted, signal, append ? cursor : '');
      return { ...page, message: page.items.length ? 'Fornecedores consultados.' : wanted.text || wanted.kind ? 'Nenhum fornecedor com este filtro.' :
        wanted.archived ? 'Não há fornecedores arquivados.' : 'Ainda não há fornecedores cadastrados.' };
    });
  }
  // The public catalog finds a station by CNPJ. Nothing is written to it.
  async station(cnpj: string) {
    const wanted = cnpj.toUpperCase().replace(/[.\-/\s]/g, '');
    if (this.locked) return;
    if (!/^[A-Z0-9]{12}\d{2}$/.test(wanted)) { this.message('Informe o CNPJ completo do posto.'); return; }
    let found: State['station'] = null, message = '';
    await this.run(async () => {
      try { found = await this.#stations.findStation(wanted); message = 'Posto encontrado. Confira o nome antes de salvar.'; }
      catch { message = 'Nenhum posto do mapa foi localizado com este CNPJ. O cadastro pode seguir sem o vínculo.'; }
      return { station: found, message };
    });
  }
  #content(v: SupplierFields): Record<string, unknown> | null {
    const document = v.document?.toUpperCase().replace(/[.\-/\s]/g, '');
    const legal = v.legalName.trim(), city = v.municipality.trim(), contact = v.contact?.trim();
    if (!kindsOf(v.kinds) || !text(v.name, 120) || legal && !text(legal, 160) || city && !text(city, 120) || contact && !text(contact, 160) ||
      v.state && !STATES.includes(v.state) || document && !/^(?:\d{11}|[A-Z0-9]{12}\d{2})$/.test(document) ||
      v.station && (!isUuid(v.station) || !v.kinds.includes('STATION'))) return null;
    return { kinds: v.kinds, name: v.name.trim(), ...(legal && { legal_name: legal }), ...(document !== undefined && { document }),
      ...(city && { municipality: city }), ...(v.state && { state: v.state }), ...(contact && { contact }), ...(v.station && { station_id: v.station }) };
  }
  async save(current: Supplier | null, v: SupplierFields, operation: string) {
    if (this.locked || !this.active || !isUuid(operation) || current && !this.state.items.includes(current)) return;
    const { document, contact, ...rest } = v;
    const content = this.#content(this.restricted ? rest : v);
    if (!content) { this.message('Confira o nome, ao menos um tipo e o documento com 11 (CPF) ou 14 caracteres (CNPJ).'); return; }
    if (!current && content.document === '') delete content.document;
    await this.#command(current ? current.id + '/update' : 'create', current?.id ?? operation,
      { schema_version: 1, operation_id: operation, ...(current && { revision: current.revision }), ...content },
      current ? 'Fornecedor atualizado.' : 'Fornecedor cadastrado.');
  }
  async archive(current: Supplier, operation: string) {
    if (this.locked || !this.active || !isUuid(operation) || current.archivedAt || !this.state.items.includes(current)) return;
    await this.#command(current.id + '/archive', current.id, { schema_version: 1, operation_id: operation, revision: current.revision },
      'Fornecedor arquivado. Os registros que já o citam continuam com ele.');
  }
  async #command(path: string, id: string, body: Record<string, unknown>, message: string) {
    const { filter, saved } = this.state;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + path, body, signal);
      check(isDataMode(ack.data_mode) && ack.supplier_id === id && typeof ack.replayed === 'boolean');
      received(); check(!signal.aborted);
      return { ...await this.#read(base, filter, signal), saved: saved + 1, message };
    }, true);
  }
}
