import { ApiError, type CompanyTransport, type Failure } from './api.js';
import { cpf } from './fiscalgoods.js';
import { SORRISO, cnpj, code, line } from './fiscalpreview.js';
import { type Authority, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';
import { type SupplierName, supplierNames } from './suppliers.js';

const ACCESS = 'fiscal.ledger.manage';
export const ROLES = {CUSTOMER:'Cliente', SUPPLIER:'Fornecedor', BOTH:'Cliente e fornecedor'};
// indIEDest of the goods layout 4.00.
export const INDICATORS = {'9':'Não contribuinte do ICMS', '1':'Contribuinte do ICMS', '2':'Contribuinte isento de inscrição'};
const FIELDS = ['role','name','document','ie_indicator','state_registration','street','street_number','complement','district',
  'postal_code','municipality_code','supplier_id'] as const;
export type Party = Record<typeof FIELDS[number], string>;
// The fields that the server refuses for a company in a pilot (B-BR-FIS-232).
export const PRIVATE = ['document','state_registration','street','street_number','complement','district','postal_code'] as const;
export const blank = (): Party => ({role:'CUSTOMER',name:'',document:'',ie_indicator:'9',state_registration:'',street:'',
  street_number:'',complement:'',district:'',postal_code:'',municipality_code:'',supplier_id:''});

export const documentKind = (value: string) => cpf(value) ? 'CPF' : cnpj(value) ? 'CNPJ' : '';
const STATES = '11 12 13 14 15 16 17 21 22 23 24 25 26 27 28 29 31 32 33 35 41 42 43 50 51 52 53'.split(' ');
const city = (value: string) => /^[0-9]{7}$/.test(value) && STATES.includes(value.slice(0,2));
const text = (value: string, least: number, most: number) => [...value].length >= least && !!line(value,most,true);
export const supplies = (role: string) => role === 'SUPPLIER' || role === 'BOTH';
export const buys = (role: string) => role === 'CUSTOMER' || role === 'BOTH';

// The same shape as the server (B-BR-FIS-230), one sentence for each field.
export function problems(p: Party): Partial<Party> {
  const found: Partial<Party> = {}, latin = ' caracteres latinos, sem espaços nas extremidades.';
  const fail = (key: keyof Party, wrong: boolean, message: string) => { if (wrong) found[key] = message; };
  fail('role',!known(ROLES,p.role),'Escolha um tipo de cadastro.');
  fail('name',!text(p.name,2,160),'Use de 2 a 160' + latin);
  fail('document',!!p.document && !documentKind(p.document),'Confira os dígitos do CPF ou CNPJ. Use letras maiúsculas e nenhuma pontuação.');
  fail('ie_indicator',!known(INDICATORS,p.ie_indicator),'Escolha a situação no ICMS.');
  const registered = /^[0-9]{2,14}$/.test(p.state_registration);
  fail('state_registration',p.ie_indicator === '1' ? !registered : p.ie_indicator === '2' ? !!p.state_registration : !!p.state_registration && !registered,
    p.ie_indicator === '2' ? 'Um contribuinte isento não informa a inscrição.' : 'Informe de 2 a 14 números.');
  const address = ['street','street_number','district','postal_code','complement'] as const;
  if (address.some(key => p[key])) {
    fail('street',!text(p.street,2,60),'Informe o endereço completo. Use de 2 a 60' + latin);
    fail('street_number',!text(p.street_number,1,60),'Informe o número, ou S/N. Use até 60' + latin);
    fail('district',!text(p.district,2,60),'Informe o bairro. Use de 2 a 60' + latin);
    fail('postal_code',!code(p.postal_code,8),'Informe os oito números do CEP.');
    fail('complement',!!p.complement && !text(p.complement,1,60),'Use até 60' + latin);
    fail('municipality_code',!p.municipality_code,'Informe o município do endereço.');
  }
  fail('municipality_code',!!p.municipality_code && !city(p.municipality_code),'Informe os sete números do código do IBGE.');
  fail('supplier_id',!!p.supplier_id && !(isUuid(p.supplier_id) && supplies(p.role)),'O vínculo vale somente para um fornecedor.');
  return found;
}

const revision = (value: unknown) => { check(positive(value)); return value; };
function row(raw: unknown) {
  const r = record(raw), {document_kind:kind, document_masked:masked, municipality_code:place} = r;
  // A complete CPF never belongs in a list (B-BR-FIS-235).
  check(Object.keys(r).length === 7 && isUuid(r.party_id) && known(ROLES,r.role) && typeof r.name === 'string' && text(r.name,2,160) &&
    typeof masked === 'string' && (kind === '' ? masked === '' : kind === 'CNPJ' ? cnpj(masked) :
      kind === 'CPF' && /^\*{3}\.\*{3}\.\*{3}-[0-9]{2}$/.test(masked)) &&
    typeof place === 'string' && (place === '' || city(place)));
  return {id:r.party_id, revision:revision(r.revision), role:r.role, name:r.name, document:masked, city:place};
}
export type PartyRow = ReturnType<typeof row>;
export interface PartyList { items: PartyRow[]; next: string; role: string; search: string }

function parseList(raw: Record<string, unknown>, held: PartyList | null, role: string, search: string): PartyList {
  const next = raw.next_cursor;
  check(Object.keys(raw).length === 3 && Array.isArray(raw.items) && raw.items.length <= 50 && typeof next === 'string' &&
    next.length <= 8192 && raw.more === !!next && (!next || raw.items.length > 0 && next !== held?.next));
  const items = [...held?.items ?? [], ...raw.items.map(row)];
  check(new Set(items.map(item => item.id)).size === items.length);
  return {items, next, role, search};
}

function parseParty(raw: unknown): Party {
  const r = record(raw);
  check(Object.keys(r).length === FIELDS.length && FIELDS.every(key => typeof r[key] === 'string'));
  const party = Object.fromEntries(FIELDS.map(key => [key,r[key]])) as Party;
  check(!Object.keys(problems(party)).length);
  return party;
}
// One revision. An erased party keeps only its identity.
function parseView(raw: unknown, frozen = false) {
  const r = record(raw), party = r.state === 'ACTIVE' ? parseParty(r.party) : null;
  check(Object.keys(r).length === 4 + Number(!frozen) + Number(!!party) && isUuid(r.party_id) &&
    (party || r.state === 'ERASED') && r.document_kind === (party ? documentKind(party.document) : ''));
  if (!frozen) check(instant(r.recorded_at));
  return {id:r.party_id, revision:revision(r.revision), at:frozen ? '' : String(r.recorded_at), party};
}
export type PartyView = ReturnType<typeof parseView>;

const goodsOrService = (value: unknown): value is '55' | '65' | 'NFSE' => value === '55' || value === '65' || value === 'NFSE';
export function parseDraftParty(raw: unknown, draft: string) {
  const r = record(raw), {choice, model} = r, frozen = Object.hasOwn(r,'frozen') ? parseView(r.frozen,true) : null;
  check(Object.keys(r).length === 4 + Number(!!frozen) && r.draft_id === draft && goodsOrService(model) &&
    typeof r.reserved === 'boolean' && (choice === 0 ? !frozen : positive(choice)));
  return {draft, model, choice:Number(choice), reserved:r.reserved, frozen};
}
export type DraftParty = ReturnType<typeof parseDraftParty>;
export async function draftParty(api: CompanyTransport, base: string, signal: AbortSignal, draft: string) {
  return parseDraftParty(await api.privatePost(base + 'fiscal/parties/draft',{draft_id:draft},signal),draft);
}

// The service variants admit a CPF and a buyer elsewhere (B-BR-FIS-265 and 266).
export function buyerGap(model: DraftParty['model'], p: Party): string {
  if (model === '65') return '';
  const kind = documentKind(p.document);
  if (model === '55') {
    if (kind !== 'CNPJ') return 'A prévia aceita somente um destinatário com CNPJ.';
    if (!p.street || p.municipality_code !== SORRISO) return 'A prévia aceita somente um endereço completo em Sorriso (MT).';
  } else {
    if (!kind) return 'A prévia exige um CPF ou CNPJ válido do tomador.';
    if (!p.street || !city(p.municipality_code)) return 'A prévia exige um endereço completo do tomador.';
  }
  if (p.complement) return 'A prévia ainda não tem campo para o complemento do endereço.';
  return model === '55' && p.ie_indicator !== '9' ? 'A prévia da NF-e aceita somente um não contribuinte do ICMS.' : '';
}
// What a preview form shows after the user asks for the buyer of the draft.
export function buyerNote(source: DraftParty): string {
  if (!source.frozen) return 'Este rascunho ainda não tem um cliente escolhido.';
  const {party} = source.frozen;
  if (!party) return 'Os dados do cliente escolhido foram apagados. Escolha outro ou retire a escolha.';
  return buyerGap(source.model,party) || (source.model === '65' && !party.document ? 'O cliente escolhido não tem CPF nem CNPJ.'
    : 'Dados do cliente escolhido preenchidos. Confira antes de continuar.');
}

// B-BR-FIS-234. Only the choice disagrees, so nothing typed becomes stale.
export class BuyerRefused extends ApiError {
  constructor(kind: Failure, readonly erased: boolean) { super(kind); }
  get explanation() {
    return this.erased ? 'Os dados do cliente escolhido para este rascunho foram apagados. Escolha outro ou retire a escolha em “Clientes e fornecedores”.'
      : 'O destinatário é diferente do cliente escolhido para este rascunho. Preencha com os dados do cliente ou mude a escolha em “Clientes e fornecedores”.';
  }
}
export function buyerRefusal(error: unknown): BuyerRefused | null {
  const reason = error instanceof ApiError && error.reasons.buyer;
  return reason === 'DIFFERS_FROM_PARTY' || reason === 'PARTY_ERASED' ? new BuyerRefused('invalid',reason === 'PARTY_ERASED') : null;
}

// A complete document searches exactly. Other text is a part of the name.
export function searchText(value: string): string {
  const plain = value.replace(/[.\-/\s]/g,'').toUpperCase();
  if (!plain) return '';
  if (documentKind(plain)) return plain;
  const name = value.trim();
  if (/^[0-9]{11,}$/.test(plain) || !text(name,2,60)) throw new ApiError('invalid');
  return name;
}

const REFUSALS: Record<string, string> = {
  PARTY_DOCUMENT_TAKEN: 'Outro cadastro ativo já usa este CPF ou CNPJ. Pesquise pelo número. Um cadastro pode ser cliente e fornecedor.',
  DRAFT_RESERVED: 'Este rascunho já está em uso por um documento. O cliente dele não pode mais mudar.',
  ENTITLEMENT_REQUIRED: 'A assinatura atual permite consultar e apagar cadastros, mas não alterar.',
  NOT_FOUND: 'Cadastro ou rascunho indisponível. Pesquise de novo ou atualize os dados do Fiscal.',
  CONFLICT: 'Esse registro mudou. Pesquise de novo e confira a situação atual antes de continuar.',
};
interface State {
  list: PartyList | null; open: PartyView | null; draft: DraftParty | null; suppliers: SupplierName[] | null;
}
const initial = (): State => ({list:null, open:null, draft:null, suppliers:null});

// Its own request lifetime, so that a typed ledger entry and a typed party
// never discard each other. The company panel selects and clears both.
export class Parties extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Parties['state']) => void, lost: (message: string) => void,
    private readonly entitled: () => boolean) {
    super(api, render, lost, [ACCESS], initial);
  }
  follow(authority: Authority | null) {
    if (authority !== this.state.authority) this.select(authority ?? undefined);
  }
  get pilot() { return this.state.authority?.organization.dataMode === 'PILOT'; }
  get usable() { return !this.locked && this.active && this.whole(ACCESS); }
  get writable() { return this.usable && this.entitled(); }
  get holds() { return Object.values({...this.state, authority:null, busy:null}).some(Boolean); }
  // An unconfirmed command stays, because only its own retry is safe.
  release() { if (this.state.authority && !this.locked && this.holds) this.select(this.state.authority); }
  closeRecord() { if (this.usable) { this.state.open = null; this.message(''); } }
  closeDraft() { if (this.usable) { this.state.draft = null; this.message(''); } }
  create() {
    if (!this.writable) return;
    this.state.open = {id:'', revision:0, at:'', party:blank()};
    this.message('');
  }
  protected override refused(error: ApiError): string {
    if (error.reasons.supplier_id) return 'O fornecedor vinculado está arquivado ou tem outro CPF ou CNPJ. Confira os dois cadastros.';
    return REFUSALS[error.code] ?? super.refused(error);
  }
  // A refused value does not make the rest stale. Keep it for the correction.
  protected override kept(error: ApiError): Partial<State> {
    return error.kind === 'invalid' || error.kind === 'limited' || error.code === 'PARTY_DOCUMENT_TAKEN' ? this.state : {};
  }
  private async page(base: string, signal: AbortSignal, role: string, search: string, held: PartyList | null = null) {
    const raw = await this.api.privatePost(base + 'fiscal/parties/list',
      {...(role && {role}), ...(search && {search}), ...(held && {cursor:held.next})},signal);
    return parseList(raw,held,role,search);
  }
  async find(role: string, typed: string) {
    if (!this.usable) return;
    let search: string;
    try { search = searchText(typed); }
    catch { this.message('Pesquise por 2 a 60 letras do nome ou pelo CPF ou CNPJ completo. Confira os dígitos.'); return; }
    await this.run(async (base, signal) => {
      const list = await this.page(base,signal,role === 'CUSTOMER' || role === 'SUPPLIER' ? role : '',search);
      return {list, message:list.items.length ? '' : 'Nenhum cadastro ativo encontrado.'};
    });
  }
  async more() {
    const {list} = this.state;
    if (!this.usable || !list?.next) return;
    await this.run(async (base, signal) => ({list:await this.page(base,signal,list.role,list.search,list), message:''}));
  }
  private async view(base: string, signal: AbortSignal, id: string) {
    const view = parseView(await this.api.privatePost(base + 'fiscal/parties/read',{party_id:id},signal));
    check(view.id === id);
    return view;
  }
  async read(id: string) {
    if (!this.usable || !this.state.list?.items.some(item => item.id === id)) return;
    this.state.open = null;
    await this.run(async (base, signal) => ({open:await this.view(base,signal,id), message:''}));
  }
  async loadSuppliers() {
    if (!this.usable || !this.state.open) return;
    const {id} = this.state.authority!.organization;
    await this.run(async (_, signal) => {
      try { return {suppliers:(await supplierNames(this.api,id,signal)).filter(item => !item.archived), message:''}; }
      catch (error) {
        if (error instanceof ApiError && ['fresh','unauthenticated','cancelled'].includes(error.kind)) throw error;
        return {message:'Não foi possível consultar os fornecedores da frota. O cadastro pode ser salvo sem o vínculo.'};
      }
    });
  }
  async openDraft(draft: string) {
    if (!this.usable) return;
    this.state.draft = null;
    await this.run(async (base, signal) => ({draft:await draftParty(this.api,base,signal,draft), message:''}));
  }
  // A lost answer repeats the identical command. An answered one never does.
  private async command(action: 'save' | 'erase' | 'choose', operation: string, fields: object, after: (base: string, signal: AbortSignal) =>
    Promise<Partial<State> & {message: string}>) {
    const body = {schema_version:1, operation_id:operation, ...fields};
    await this.run(async (base, signal, received) => {
      const receipt = await this.api.privatePost(base + 'fiscal/parties/' + action,body,signal);
      check(Object.keys(receipt).length === 2 && receipt.operation_id === operation && typeof receipt.replayed === 'boolean');
      received();
      return signal.aborted ? {message:''} : after(base,signal);
    },true);
  }
  private async refreshed(base: string, signal: AbortSignal) {
    const {list} = this.state;
    return list && await this.page(base,signal,list.role,list.search);
  }
  async save(party: Party, ids: {operation: string; nonce: string; party: string}, confirm: (party: Party) => boolean) {
    const {open} = this.state;
    if (!this.writable || !open?.party || !isUuid(ids.operation) || !isUuid(ids.nonce) || !isUuid(ids.party)) return;
    if (Object.keys(problems(party)).length || this.pilot && PRIVATE.some(key => party[key])) {
      this.message('Confira os campos indicados antes de salvar.');
      return;
    }
    const target = open.id || ids.party;
    if (!confirm(party) || this.state.open !== open) return;
    await this.command('save',ids.operation,{privacy_nonce:ids.nonce, party_id:target, expected_revision:open.revision, party:{...party}},
      async (base, signal) => {
        const current = await this.view(base,signal,target);
        const message = current.revision === open.revision + 1 ? 'Cadastro salvo. Documentos anteriores não mudaram.'
          : 'Cadastro salvo. Já existe uma revisão posterior. Confira os dados atuais.';
        return {open:current, list:await this.refreshed(base,signal), message};
      });
  }
  async erase(operation: string, confirm: (party: Party) => boolean) {
    const {open, draft} = this.state;
    if (!this.usable || !open?.id || !open.party || !isUuid(operation) || !confirm(open.party) || this.state.open !== open) return;
    await this.command('erase',operation,{party_id:open.id, expected_revision:open.revision}, async (base, signal) => ({
      open:null, list:await this.refreshed(base,signal), draft:draft && await draftParty(this.api,base,signal,draft.draft),
      message:'Dados apagados. Ficam somente o identificador, as datas e quem registrou.',
    }));
  }
  async choose(item: PartyRow | null, operation: string, confirm: () => boolean) {
    const {draft} = this.state;
    if (!this.writable || !draft || draft.reserved || !isUuid(operation) || (item ? !buys(item.role) : !draft.frozen) ||
      !confirm() || this.state.draft !== draft) return;
    await this.command('choose',operation,{draft_id:draft.draft, expected_choice:draft.choice,
      ...(item && {party_id:item.id, party_revision:item.revision})}, async (base, signal) => ({
      draft:await draftParty(this.api,base,signal,draft.draft),
      message:item ? 'Cliente guardado no rascunho com a revisão atual.' : 'O rascunho ficou sem cliente escolhido.',
    }));
  }
}
