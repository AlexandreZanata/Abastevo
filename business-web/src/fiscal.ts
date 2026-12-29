import { ApiError, type CompanyTransport } from './api.js';
import { type Authority, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known } from './reviewqueue.js';
import { type CashHistory, type CashInput, type CashPage, type Comparison, type Proof, type StatementLine,
  type MovementInput, type MovementFilters, type MovementPage, movementFilters, parseMovements, sameFilters,
  cashCommand, parseCash, parseComparison, parseHistory, selectedLines } from './fiscalcash.js';
import { type Agenda, type Proposal, type Terms, parseAgenda, parseTerms, scheduleCommand, validPeriod, verifyAgenda } from './fiscalschedule.js';
import { CLIENT_LIMIT, type Client, type ClientList, type ClientReview, type GrantInput, grantInput, parseClients, publicFingerprint } from './fiscalclients.js';
import { occurredInput, occurrence, integer, monthPattern, signedCents, tally, validCode } from './fiscalvalues.js';
import { type ReviewInput, parseReview, reviewRequest } from './fiscalreview.js';
import { type CodeList, codeQuery, parseCodes } from './fiscalcodes.js';
import { type Preview, type PreviewInput, companies, establishments, parsePreview, previewRequest } from './fiscalpreview.js';
import { type Product, type ProductInput, type ProductSelection, parseProduct, productProfile, productSelection, verifySavedProduct } from './fiscalproducts.js';
import { type GoodsInput, eligible, goodsRequest, parseGoods, validIssuer } from './fiscalgoods.js';
import { type StockItem, type StockPage, StockTrace } from './fiscalstock.js';
import { type CorrectionInput, adjusted, correctable, correctionFacts, correctionInput, sameStock } from './fiscalcorrection.js';
import { scaledStock } from './stock.js';

const ACCESS = 'fiscal.ledger.manage';
export const ACTIONS = { PURCHASE: 'Compra', SALE: 'Venda de mercadoria', SERVICE: 'Prestação de serviço', WITHDRAWAL: 'Retirada para consumo', COUNT: 'Contagem física', EXPENSE: 'Despesa avulsa',
  OPENING: 'Saldo inicial de estoque', OPENING_RECEIVABLE: 'Conta a receber anterior', OPENING_PAYABLE: 'Conta a pagar anterior' };
// An amount with no merchandise.
export const directKind = (kind: unknown) => kind === 'EXPENSE' || kind === 'SERVICE' || kind === 'OPENING_RECEIVABLE' || kind === 'OPENING_PAYABLE';
export const KINDS = { ...ACTIONS, RETURN: 'Devolução de venda', REVERSAL: 'Estorno', CORRECTION: 'Correção de compra' };
export const EXPENSE_CATEGORIES = {
  RENT:'Aluguel', UTILITIES:'Água, luz e outros serviços essenciais', PAYROLL:'Folha de pagamento', TAXES:'Tributos',
  SERVICES:'Serviços contratados', MAINTENANCE:'Manutenção', TRANSPORT:'Transporte', OTHER:'Outras despesas',
};
export const EXPENSE_BUCKETS = {...EXPENSE_CATEGORIES, UNCLASSIFIED:'Sem categoria', STOCK_CONSUMPTION:'Retiradas para consumo'};
export const MODELS = { '55': 'NF-e · modelo 55', '65': 'NFC-e · modelo 65', NFSE: 'NFS-e · serviços' };
export const UNITS = { UN: 'Unidade', KG: 'Quilograma', L: 'Litro', M: 'Metro' };
export const PLANS = { STARTER: 'Starter', BUSINESS: 'Business', SCALE: 'Scale' };
export const STATES = { DISABLED: 'Beta sem cobrança', UNPAID: 'Sem assinatura ativa', ACTIVE: 'Assinatura ativa', GRACE: 'Renovação em confirmação', REVIEW: 'Assinatura em análise', ENDED: 'Assinatura encerrada' };

function item(raw: unknown) {
  const r = record(raw);
  const quantity = integer(r.quantity_milli, 1_000_000_000), value = integer(r.value_centavos);
  const revision = integer(r.revision, Number.MAX_SAFE_INTEGER);
  check(revision > 0 && validCode(r.sku) && known(UNITS, r.unit) && quantity >= 0 && value >= 0 && (quantity > 0 || value === 0));
  return { sku: r.sku, unit: r.unit, quantity, value, revision };
}

function entry(raw: unknown) {
  const r = record(raw);
  const quantity = integer(r.quantity_delta_milli, 1_000_000_000), value = integer(r.value_delta_centavos);
  const cost = integer(r.cost_centavos), revenue = integer(r.revenue_centavos);
  const expense = integer(r.expense_centavos), adjustment = integer(r.adjustment_centavos);
  const opening = Object.hasOwn(r,'opening_centavos') ? integer(r.opening_centavos) : 0;
  check(isUuid(r.operation_id) && known(KINDS, r.kind) && instant(r.recorded_at) && typeof r.original_id === 'string' &&
    (r.kind === 'REVERSAL' || r.kind === 'RETURN'
      ? isUuid(r.original_id) && r.original_id !== r.operation_id : r.original_id === ''));
  const {corrects, acquired} = correctionFacts(r);
  const draftModel = r.draft_model;
  const expenseCategory = r.expense_category;
  check(expenseCategory === undefined || r.kind === 'EXPENSE' && known(EXPENSE_CATEGORIES,expenseCategory));
  check(r.corrected === undefined || r.corrected === true && !r.original_id);
  check(draftModel === undefined || known(MODELS, draftModel) && known(allowedModels(r.kind), draftModel));
  const direct = directKind(r.kind) || !!r.original_id && r.sku === '';
  check(direct ? r.sku === '' && r.unit === '' : validCode(r.sku) && known(UNITS, r.unit));
  // A reversal negates exactly one original shape. Its source may be on a different page.
  const sign = r.original_id ? -1 : 1;
  const sale = quantity*sign < 0 && revenue*sign > 0 && cost*sign >= 0 && cost === -value && !expense && !adjustment;
  const received = quantity*sign > 0 && value*sign > 0 && !revenue && !cost && !expense && !adjustment;
  const owed = direct && !quantity && !value && opening*sign > 0 && !revenue && !cost && !expense && !adjustment;
  const shapes = {
    PURCHASE: received, OPENING: received, OPENING_RECEIVABLE: owed, OPENING_PAYABLE: owed,
    SALE: sale,
    SERVICE: direct && !quantity && !value && revenue*sign > 0 && !cost && !expense && !adjustment,
    WITHDRAWAL: quantity*sign < 0 && expense*sign >= 0 && expense === -value && !revenue && !cost && !adjustment,
    COUNT: value === adjustment && !expense && !cost && !revenue &&
      (quantity*sign > 0 ? value*sign > 0 : quantity === 0 ? value === 0 : value*sign <= 0),
    EXPENSE: direct && !quantity && !value && expense*sign > 0 && !revenue && !cost && !adjustment,
    CORRECTION: !!corrects && !direct && !revenue && !cost && !expense && (!!quantity || value !== adjustment),
  };
  check(!opening || owed);
  if (corrects) check(shapes.CORRECTION);
  else if (r.kind === 'REVERSAL') check(direct ? shapes.EXPENSE || shapes.SERVICE || owed : Object.values(shapes).some(Boolean));
  else if (r.kind === 'RETURN') check(direct ? shapes.SERVICE : sale);
  else check(shapes[r.kind]);
  return { id: r.operation_id, kind: r.kind, original: r.original_id, at: r.recorded_at,
    corrected: r.corrected === true, occurred: occurrence(r), draftModel, expenseCategory, corrects, acquired,
    sku: r.sku as string, unit: r.unit as string, quantity, value, revenue, cost, expense, adjustment, opening };
}
export type FiscalEntry = ReturnType<typeof entry>;

export function allowedModels(kind: keyof typeof KINDS): Record<string, string> {
  if (kind === 'SERVICE') return { NFSE: MODELS.NFSE };
  if (kind === 'SALE') return { '55': MODELS['55'], '65': MODELS['65'] };
  return {};
}

// Only goods have two models. A service draft has nothing to change to.
export function otherModel(model: keyof typeof MODELS) {
  return model === '55' ? '65' : model === '65' ? '55' : null;
}

function draft(raw: unknown) {
  const r = record(raw);
  check(isUuid(r.operation_id) && isUuid(r.sale_id) && known(MODELS, r.model) && instant(r.recorded_at));
  return { id: r.operation_id, sale: r.sale_id, model: r.model, at: r.recorded_at };
}

// Beta accepts only provider-hosted test pages, with no user-supplied destinations.
export function stripeLink(value: unknown, kind: 'checkout' | 'portal'): string {
  if (typeof value !== 'string' || value.length > 512) return '';
  try {
    const url = new URL(value);
    if (url.protocol !== 'https:' || url.href !== value || url.username || url.password || value.includes('#')) return '';
    if (kind === 'portal') return url.host === 'billing.stripe.com' && !value.includes('?') &&
      /^\/p\/login\/test_[A-Za-z0-9_-]+$/.test(url.pathname) ? value : '';
    return url.host === 'buy.stripe.com' && /^\/test_[A-Za-z0-9_-]+$/.test(url.pathname) &&
      /^\?client_reference_id=[A-Za-z0-9_-]{1,200}$/.test(url.search) ? value : '';
  } catch { return ''; }
}

function page<T>(rows: unknown, decode: (r: unknown) => T): T[] {
  check(Array.isArray(rows) && rows.length <= 100);
  return rows.map(decode);
}
export function parseOverview(raw: unknown, owner = false, cursors: readonly string[] = []) {
  const v = record(raw), b = record(v.billing);
  check(typeof v.more === 'boolean' && known(STATES, b.state) && (b.plan === '' || known(PLANS, b.plan)) &&
    typeof b.sales === 'boolean' && typeof b.can_write === 'boolean' && typeof b.portal_url === 'string');
  const items = page(v.items, item), entries = page(v.entries, entry), drafts = page(v.drafts, draft);
  const next = v.next_cursor;
  check(typeof next === 'string' && next.length <= 2048 && !!next === v.more &&
    (!next || !cursors.includes(next) && items.length + entries.length + drafts.length > 0));
  const units = new Map(items.map(i => [i.sku, i.unit]));
  const ids = new Set([...entries, ...drafts].map(e => e.id));
  const originals = new Map(entries.map(e => [e.id, e]));
  const corrected = new Set<string>(), prepared = new Set(drafts.map(d => d.sale));
  check(units.size === items.length && ids.size === entries.length + drafts.length && prepared.size === drafts.length);
  let resume = '';
  if (Object.hasOwn(b, 'resume_operation_id')) {
    const id = b.resume_operation_id;
    check(isUuid(id) && !ids.has(id) && !prepared.has(id) && !entries.some(e => e.original === id) && known(PLANS, b.plan) &&
      !b.sales && !b.can_write && (b.state === 'UNPAID' || b.state === 'ENDED'));
    if (owner) resume = id;
  }
  // At most 100 values of 10^12 centavos each, below Number.MAX_SAFE_INTEGER.
  const totals = { stock: items.reduce((sum, i) => sum + i.value, 0), revenue: 0, service: 0, cost: 0, expense: 0, adjustment: 0 };
  for (const e of entries) {
    // Movements in an earlier unit are only history: undone, or the undoing.
    check(!units.has(e.sku) || units.get(e.sku) === e.unit || e.corrected || e.kind === 'REVERSAL');
    if (e.original) {
      check(!corrected.has(e.original) && !prepared.has(e.original));
      const source = originals.get(e.original);
      if (source) {
        check(!source.original && (e.kind === 'REVERSAL' || source.kind === 'SALE' || source.kind === 'SERVICE') &&
          source.sku === e.sku && source.unit === e.unit && source.quantity === -e.quantity &&
          source.value === -e.value && source.revenue === -e.revenue && source.cost === -e.cost &&
          source.expense === -e.expense && source.adjustment === -e.adjustment && source.opening === -e.opening);
        source.corrected = true;
      }
      corrected.add(e.original);
    }
    if (e.corrects) {
      const purchase = originals.get(e.corrects);
      if (purchase) check(purchase.kind === 'PURCHASE' && purchase.sku === e.sku && purchase.unit === e.unit && purchase.acquired);
    }
    totals.revenue += e.revenue;
    if (!e.sku) totals.service += e.revenue;
    totals.cost += e.cost;
    totals.expense += e.expense;
    totals.adjustment += e.adjustment;
  }
  for (const d of drafts) {
    // No draft can stand in for a sale, even when the journal row is off-page.
    check(!prepared.has(d.id));
    const source = originals.get(d.sale);
    if (source) {
      check(!source.corrected && known(allowedModels(source.kind), d.model) && (!source.draftModel || source.draftModel === d.model));
      source.draftModel = d.model;
    }
  }
  const open = entries.filter(e => !e.original && !e.corrected && !adjusted(e));
  const sales = open.filter(e => (e.kind === 'SALE' || e.kind === 'SERVICE') && !e.draftModel);
  return { items, entries, drafts, more: v.more, next, partial: v.more || cursors.length > 0, totals, open, sales,
    state: b.state, plan: b.plan, write: b.can_write && (b.state === 'ACTIVE' || b.state === 'GRACE' || b.state === 'DISABLED'),
    resume, checkout: owner && b.sales && (b.state === 'UNPAID' || b.state === 'ENDED'),
    portal: owner ? stripeLink(b.portal_url, 'portal') : '' };
}

type Overview = ReturnType<typeof parseOverview>;
type StockLookup = {sku:string; item:StockItem | null};
export interface FiscalInput {
  kind: string; sku?: string; unit?: string; quantity?: string; amount?: string; initial?: boolean; expenseCategory?: string; occurred?: string;
}

// The exact result supplements one overview page without changing its totals or cursor.
function currentItem(view: Overview, sku: string, lookup: StockLookup | null) {
  return view.items.find(i => i.sku === sku) ?? (lookup?.sku === sku ? lookup.item ?? undefined : undefined);
}

// The server also requires every movement in the old unit to be reversed.
export function unitOpen(item: StockItem, kind: string) { return (kind === 'PURCHASE' || kind === 'OPENING') && !item.quantity && !item.value; }

export function entryInput(input: FiscalInput, view: Overview, lookup: StockLookup | null = null) {
  const {kind, sku, unit, expenseCategory} = input;
  if (!known(ACTIONS, kind) || input.initial && kind !== 'COUNT') throw new ApiError('invalid');
  if (expenseCategory !== undefined && (kind !== 'EXPENSE' || !known(EXPENSE_CATEGORIES,expenseCategory))) throw new ApiError('invalid');
  const when = occurredInput(input.occurred);
  const amount = input.amount?.trim() ? scaledStock(input.amount, 2) : undefined;
  if (amount === 0) throw new ApiError('invalid');
  if (directKind(kind)) {
    if (!amount || sku || unit || input.quantity) throw new ApiError('invalid');
    return {kind, amount_centavos: amount, ...(expenseCategory ? {expense_category:expenseCategory} : {}), ...when};
  }
  if (!validCode(sku) || !known(UNITS, unit)) throw new ApiError('invalid');
  const quantity = scaledStock(input.quantity ?? '', 3);
  const current = currentItem(view, sku, lookup);
  if (current && (current.unit !== unit || kind === 'OPENING') && !unitOpen(current, kind) || quantity === 0 && kind !== 'COUNT') throw new ApiError('invalid');
  if (kind === 'COUNT') {
    // Absence on a page never establishes a zero balance.
    if (current ? input.initial : input.initial !== true) throw new ApiError('invalid');
    if ((quantity > (current?.quantity ?? 0)) !== !!amount) throw new ApiError('invalid');
  } else if ((kind === 'WITHDRAWAL') === !!amount) throw new ApiError('invalid');
  return {kind, sku, unit, quantity_milli: quantity, ...(amount ? {amount_centavos: amount} : {}),
    ...(kind === 'COUNT' ? {expected_revision: current?.revision ?? 0} : {}), ...when};
}

export type ExpenseAmounts = {charges:bigint; reversed:bigint; net:bigint};
function expenseBreakdown(raw: unknown, expense: bigint, entries: number) {
  check(Array.isArray(raw) && raw.length <= Object.keys(EXPENSE_BUCKETS).length && raw.length <= entries);
  const totals: ExpenseAmounts = {charges:0n,reversed:0n,net:0n};
  let previous = '';
  const rows = raw.map(value => {
    const r = record(value), category = r.category;
    check(Object.keys(r).length === 4 && known(EXPENSE_BUCKETS,category) && category > previous);
    previous = category;
    const charges = signedCents(r.charges_centavos), reversed = signedCents(r.reversed_centavos), net = signedCents(r.net_centavos);
    check(charges >= 0n && reversed >= 0n && net === charges - reversed);
    // A withdrawal can have no carrying cost, unlike a direct expense.
    check(category === 'STOCK_CONSUMPTION' || charges > 0n || reversed > 0n);
    totals.charges += charges;
    totals.reversed += reversed;
    totals.net += net;
    return {category,charges,reversed,net};
  });
  check(totals.net === expense);
  return {rows,totals};
}

export function parseReport(raw: unknown, month: string, includeExpenses = false) {
  const r = record(raw);
  check(monthPattern.test(month) && r.month === month);
  const revenue = signedCents(r.revenue_centavos), cost = signedCents(r.cost_centavos);
  const expense = signedCents(r.expense_centavos), adjustment = signedCents(r.adjustment_centavos);
  const result = signedCents(r.result_centavos);
  const entries = tally(r.entries), sales = tally(r.sales), drafts = tally(r.open_drafts);
  check(result === revenue - cost - expense + adjustment && sales <= entries);
  const expenses = includeExpenses || Object.hasOwn(r,'expense_breakdown') ? expenseBreakdown(r.expense_breakdown,expense,entries) : null;
  return { month, revenue, cost, expense, adjustment, result, entries, sales, drafts, expenses };
}

export const CASH_AUTHORITY = 'Somente o titular ou quem tem o cargo Financeiro atribuído diretamente para toda a empresa pode acessar o caixa. Uma delegação temporária não dá esse acesso.';
class CashForbidden extends ApiError {}
class ClientConflict extends ApiError {}
class CodeFailure extends ApiError {}
class ReviewFailure extends ApiError {}
class PreviewFailure extends ApiError {}
class GoodsFailure extends ApiError {}
class ProductConflict extends ApiError {}
class ProductMissing extends ApiError {
  constructor(readonly afterSave: 'draft' | 'sku' | null = null) { super('denied','NOT_FOUND'); }
}

type PreviewKind = 'preview' | 'goods';
interface State {
  lookup: StockLookup | null; stockItem: StockItem | null; stock: StockPage | null;
  view: Overview | null; cursors: string[]; report: ReturnType<typeof parseReport> | null;
  cash: CashPage | null; movements: MovementPage | null; history: CashHistory | null; cashBlocked: boolean; comparison: Comparison | null;
  agenda: Agenda | null; terms: Terms | null; clients: ClientList | null;
  review: ReturnType<typeof parseReview> | null;
  reviewInput: ReviewInput | null; preview: Preview | null; codes: CodeList | null;
  productSelection: ProductSelection | null; product: Product | null;
  goods: Preview | null; productEdited: boolean;
}
const REFUSALS: Record<string, string> = {
  STOCK_INSUFFICIENT: 'Estoque insuficiente. Atualize e confira a quantidade disponível.',
  STOCK_PRODUCT_MISMATCH: 'Este produto está em outra unidade. Ela só muda com o saldo zerado e todos os lançamentos estornados.',
  STOCK_CHANGED: 'Este produto teve outro lançamento. Atualize os dados e confira a ordem dos registros.',
  OPENING_UNAVAILABLE: 'O saldo inicial vem antes dos outros lançamentos. Atualize os dados e confira o que já foi registrado.',
  DRAFT_RESERVED: 'Este rascunho já está em uso por um documento e não pode ser trocado.',
  BANK_REFERENCE_IN_USE: 'Esta referência já está em outro movimento. Confira a referência, o meio e o total da transação.',
};
export class Fiscal extends CompanyPanel<State> {
  private lookupGeneration = 0;
  private batchGeneration = 0;
  private moving: AbortController | null = null;
  private reviewGeneration = 0;
  private codeGeneration = 0;
  private readonly previewGeneration = {preview:0,goods:0};
  constructor(api: CompanyTransport, render: (state: Fiscal['state']) => void, lost: (message: string) => void,
    private readonly navigate: (link: string) => void) {
    super(api, render, lost, [ACCESS], () => ({view: null, cursors: [], report: null, cash: null, movements:null, history: null, agenda: null, terms: null, comparison:null, cashBlocked: false, clients: null,
      review: null, reviewInput: null, preview: null, codes: null, productSelection: null, product: null, productEdited:false, goods:null, lookup:null, stockItem:null, stock:null}));
  }
  override select(authority?: Authority) {
    super.select(authority?.permissions?.includes(ACCESS) && (authority.organization.state ?? 'ACTIVE') === 'ACTIVE' ? authority : undefined);
  }
  get owner() { return this.whole('subs.plan.manage'); }
  get writable() { return !this.locked && this.active && this.whole(ACCESS) && this.state.view?.write; }

  private async read(base: string, signal: AbortSignal, cursors: string[] = []) {
    const cursor = cursors.at(-1);
    const raw = await this.api.privatePost(base + 'fiscal/overview/read', cursor ? { cursor } : {}, signal);
    const view = parseOverview(raw, this.owner, cursors);
    // An overview can reflect a refund or a new term without exposing the
    // term identity. Require a fresh owner read before showing counters again.
    return { view, cursors, clients:null, cash: null, movements:null, history: null, agenda: null, terms: null, comparison:null, review: null, reviewInput: null, preview: null,
      productSelection: null, product: null, productEdited:false, goods:null, lookup:null, stockItem:null, stock:null };
  }
  async load() {
    await this.run(async (base, signal) => ({ ...await this.read(base, signal), report: null, message: 'Dados atualizados.' }));
  }
  async next() {
    const next = this.state.view?.next;
    if (next) await this.move([...this.state.cursors, next]);
  }
  async previous() {
    if (this.state.cursors.length) await this.move(this.state.cursors.slice(0, -1));
  }
  private async move(cursors: string[]) {
    await this.run(async (base, signal) => ({ ...await this.read(base, signal, cursors),
      message: 'Página ' + (cursors.length + 1) + ' carregada.' }));
  }
  async report(month: string) {
    if (this.locked) return;
    this.state.report = null;
    if (!monthPattern.test(month)) {
      this.message('Escolha um mês entre janeiro de 2000 e dezembro de 2099.');
      return;
    }
    await this.run(async (base, signal) => {
      const response = await this.api.privatePost(base + 'fiscal/report/read', { month, include_expenses:true }, signal);
      return { report: parseReport(response, month, true), message: 'Relatório mensal do Fiscal atualizado.' };
    });
  }
  protected override kept(error: ApiError): Partial<State> {
    // A public table that did not answer says nothing about the rehearsal.
    if (error instanceof CodeFailure && error.kind !== 'denied' && error.kind !== 'conflict') return {...this.state, codes: null};
    return {cashBlocked: this.state.cashBlocked || error instanceof CashForbidden};
  }
  protected override refused(error: ApiError): string {
    if (error instanceof GoodsFailure) {
      const reason = error.code === 'NOT_FOUND' ? 'Rascunho, empresa ou estabelecimento indisponível.' : super.refused(error);
      return 'Prévia da mercadoria indisponível. ' + reason + ' Refaça a conferência.';
    }
    if (error instanceof ProductMissing) {
      if (error.afterSave === 'draft') return 'Declaração registrada. Rascunho indisponível. Atualize e consulte o SKU em estoque.';
      if (error.afterSave === 'sku') return 'Declaração registrada. Produto indisponível. Atualize os dados do estoque.';
      return 'Produto ou rascunho indisponível. Atualize os dados do Fiscal e consulte novamente.';
    }
    if (error instanceof ProductConflict) return 'A declaração do produto mudou ou o pedido já foi usado. Consulte os dados e revise o perfil atual antes de salvar.';
    if (error instanceof CodeFailure) return 'Consulta de códigos indisponível. ' + super.refused(error);
    if (error instanceof PreviewFailure) return 'Prévia da DPS indisponível. ' + super.refused(error) + ' Refaça a conferência.';
    if (error instanceof ReviewFailure) {
      const reason = error.code === 'NOT_FOUND' ? 'Rascunho indisponível. Consulte os dados novamente para ver os rascunhos em aberto.'
        : super.refused(error);
      return 'Conferência de NFS-e · SEM VALOR FISCAL. ' + reason;
    }
    if (error instanceof ClientConflict) return 'Atualize a lista de clientes e confira o limite de acessos e a chave pública antes de continuar.';
    if (error instanceof CashForbidden) return 'Acesso ao caixa recusado. ' + CASH_AUTHORITY + ' Consulte os dados do Fiscal novamente ou reabra a empresa se seu cargo mudou.';
    if (error.fields.includes('occurred_on')) return error.reasons.occurred_on === 'TOO_EARLY'
      ? 'A data não pode ser anterior ao registro de origem nem, em uma contagem, ao último lançamento do produto.' : 'Na empresa ainda não chegou esse dia. Confira a data deste aparelho.';
    if (REFUSALS[error.code]) return REFUSALS[error.code];
    if (error.kind === 'conflict' && error.code === 'CONFLICT') {
      return 'Atualize os dados e confira o saldo, a revisão e os registros anteriores antes de confirmar novamente.';
    }
    return super.refused(error);
  }
  private async write(path: 'entries/post' | 'drafts/create', payload: object, operation: string) {
    if (!this.writable || !isUuid(operation)) return;
    // A lost reply can still change the expense totals or the open draft count.
    this.state.report = null;
    if (path === 'entries/post') {
      this.state.lookup = null;
      this.closeStock();
    }
    const body = {schema_version: 1, operation_id: operation, ...payload};
    await this.run(async (base, signal, received) => {
      const result = await this.api.privatePost(base + 'fiscal/' + path, body, signal);
      check(result.operation_id === operation && typeof result.replayed === 'boolean');
      received();
      if (signal.aborted) return {message:''};
      const message = path === 'entries/post' ? 'Lançamento registrado.' : 'Rascunho salvo. SEM VALOR FISCAL.';
      return {...await this.read(base, signal), report: null, message};
    }, true);
  }
  async post(input: FiscalInput, operation: string, confirm?: (fields: ReturnType<typeof entryInput>) => boolean) {
    const view = this.state.view;
    if (!this.writable || !view) return;
    let fields;
    try { fields = entryInput(input, view, this.state.lookup); }
    catch { this.message('Confira o código, a unidade, a quantidade e o valor. Use vírgula para os decimais e omita os pontos de milhar.'); return; }
    if (!confirm || confirm(fields)) await this.write('entries/post', fields, operation);
  }
  async correct(kind: 'RETURN' | 'REVERSAL', id: string, operation: string) {
    if (!this.writable || !isUuid(operation)) return;
    const original = this.state.view?.open.find(e => e.id === id);
    if (!original || (kind !== 'REVERSAL' && (kind !== 'RETURN' || original.kind !== 'SALE' && original.kind !== 'SERVICE'))) return;
    // The server may void this draft even if the acknowledgement is lost.
    if (this.state.view?.drafts.some(d => d.sale === id && d.id === this.state.review?.draft)) this.discardReview();
    if (this.state.product?.draft?.sale === id) this.closeProduct();
    await this.write('entries/post', {kind, original_id:id}, operation);
  }
  // A null amount undoes the opening shown with the month.
  async openingCash(amount: string | null, operation: string, confirm: (centavos: number) => boolean) {
    const page = this.state.cash;
    if (!this.writable || !this.cashAccess || !page || !page.balance === (amount === null)) return;
    let centavos = page.balance?.opening ?? 0;
    try {
      if (amount !== null) centavos = scaledStock(amount, 2);
      if (!centavos) throw new ApiError('invalid');
    } catch { this.message('Confira o saldo. Use vírgula para os centavos e omita os pontos de milhar.'); return; }
    if (confirm(centavos)) await this.write('entries/post', page.balance ? {kind:'REVERSAL',original_id:page.balance.id}
      : {kind:'OPENING_CASH',amount_centavos:centavos}, operation);
  }
  async amend(input: CorrectionInput, operation: string, confirm: (fields: ReturnType<typeof correctionInput>) => boolean) {
    const source = this.state.view?.entries.find(e => e.id === input.id);
    const item = source && this.stockCurrent(source.sku);
    if (!this.writable || !source || !item || !correctable(source)) return;
    let fields;
    try { fields = correctionInput(source, item, input); }
    catch (error) {
      this.message(error instanceof ApiError && error.code ? this.refused(error)
        : 'Confira a quantidade e o valor corretos da compra. Use zero nos dois campos somente se ela não aconteceu.');
      return;
    }
    if (confirm(fields)) await this.write('entries/post', fields, operation);
  }
  async draft(sale: string, model: string, operation: string) {
    const source = this.state.view?.sales.find(s => s.id === sale);
    if (!source || !known(allowedModels(source.kind), model)) return;
    await this.write('drafts/create', {sale_id:sale, model}, operation);
  }
  async replaceDraft(id: string, operation: string) {
    const draft = this.state.view?.drafts.find(d => d.id === id), model = draft && otherModel(draft.model);
    if (!draft || !model || !this.writable || !isUuid(operation)) return;
    if (this.state.product?.draft?.id === id) this.closeProduct();
    await this.write('drafts/create', {sale_id:draft.sale, model, replaces_id:id}, operation);
  }
  stockCurrent(sku: string) {
    return this.state.view ? currentItem(this.state.view,sku,this.state.lookup) : undefined;
  }
  clearLookup() {
    this.lookupGeneration++;
    const {lookup,stockItem} = this.state;
    if (!lookup) return;
    this.state.lookup = null;
    if (stockItem && stockItem === lookup.item) this.closeStock();
    else this.message(this.retryable ? this.state.message : '');
  }
  async stockFind(sku: string) {
    const view = this.state.view;
    if (!view || this.locked || !this.active || !this.whole(ACCESS) || !validCode(sku)) return;
    const current = this.stockCurrent(sku), generation = ++this.lookupGeneration;
    this.state.lookup = this.state.stockItem = this.state.stock = null;
    await this.run(async (base,signal) => {
      let found: StockItem | null = null;
      try {
        const raw = await this.api.privatePost(base+'fiscal/stock/read',{sku},signal);
        check(Object.keys(raw).length === 5);
        found = item(raw);
        check(found.sku === sku);
      } catch (error) {
        if (!(error instanceof ApiError && error.kind === 'denied' && error.code === 'NOT_FOUND')) throw error;
      }
      if (signal.aborted || generation !== this.lookupGeneration || this.state.view !== view) return {message:''};
      if (!this.active || !this.whole(ACCESS)) throw new ApiError('denied');
      if (!sameStock(view, sku, current, found)) throw new ApiError('conflict','CONFLICT');
      return {lookup:{sku,item:current ?? found},message:''};
    });
  }
  closeStock() {
    if (!this.state.stockItem) return;
    this.state.stockItem = this.state.stock = null;
    this.message(this.retryable ? this.state.message : '');
  }
  async stockOpen(sku: string) {
    const view = this.state.view;
    const item = this.stockCurrent(sku);
    if (!view || !item || this.locked || !this.active || !this.whole(ACCESS)) return;
    this.resetProduct();
    await this.stockPage(new StockTrace(view,item),0);
  }
  async stockOlder() {
    const page = this.state.stock;
    if (page?.more) await this.stockPage(page.trace,page.index+1);
  }
  async stockNewer() {
    const page = this.state.stock;
    if (page && page.index > 0) await this.stockPage(page.trace,page.index-1);
  }
  private async stockPage(trace: StockTrace, index: number) {
    const {item} = trace;
    if (this.locked || !this.active || !this.whole(ACCESS) || this.stockCurrent(item.sku) !== item) return;
    this.state.stockItem = item;
    this.state.stock = null;
    await this.run(async (base,signal) => {
      const stock = await trace.read(this.api,base,signal,index,entry);
      if (signal.aborted || this.state.stockItem !== item) return {message:''};
      if (!this.active || !this.whole(ACCESS)) throw new ApiError('denied');
      return {stock,message:'Extrato do estoque atualizado.'};
    });
  }
  private resetProduct() {
    this.previewGeneration.goods++;
    this.state.goods = null;
    this.state.productEdited = false;
    this.state.productSelection = this.state.product = null;
  }
  closeProduct() {
    this.resetProduct();
    this.message(this.retryable ? this.state.message : '');
  }
  private async lookupProduct(base: string, signal: AbortSignal, selection: ProductSelection, saved = false) {
    try {
      return await this.api.privatePost(base + 'fiscal/products/read', selection, signal);
    } catch (error) {
      if (error instanceof ApiError && error.kind === 'denied' && error.code === 'NOT_FOUND') {
        throw new ProductMissing(saved ? ('draft_id' in selection ? 'draft' : 'sku') : null);
      }
      throw error;
    }
  }
  async productRead(input: ProductSelection) {
    const view = this.state.view;
    if (!view || this.locked || !this.active || !this.whole(ACCESS)) return;
    const selection = productSelection(input, view);
    if (!selection) return;
    this.state.stockItem = this.state.stock = null;
    this.resetProduct();
    this.state.productSelection = selection;
    await this.run(async (base, signal) => {
      const raw = await this.lookupProduct(base, signal, selection);
      if (signal.aborted || this.state.productSelection !== selection) return {message:''};
      return {product:parseProduct(raw, selection, view), message:'Perfil fiscal consultado. A emissão continua bloqueada.'};
    });
  }
  async productSave(input: ProductInput, operation: string) {
    const {view, product, productSelection:selection} = this.state;
    if (!this.writable || !view || !product || !selection || !isUuid(operation)) return;
    let profile;
    try { profile = productProfile(input); }
    catch { this.message('Confira a descrição, os códigos, a origem e a confirmação dos dados do produto.'); return; }
    const body = {schema_version:1, operation_id:operation, sku:product.sku, expected_revision:product.revision, profile};
    this.editProduct();
    await this.run(async (base, signal, received) => {
      try {
        const receipt = await this.api.privatePost(base + 'fiscal/products/save', body, signal);
        check(Object.keys(receipt).length === 2 && receipt.operation_id === operation && typeof receipt.replayed === 'boolean');
        received();
        const message = 'Declaração registrada. A classificação fiscal continua pendente de conferência.';
        if (signal.aborted || this.state.productSelection !== selection) return {message};
        const raw = await this.lookupProduct(base, signal, selection, true);
        if (signal.aborted || this.state.productSelection !== selection) return {message};
        const current = parseProduct(raw, selection, view);
        verifySavedProduct(current, product, profile);
        return {product:current, productEdited:false, goods:null, message:current.revision === product.revision + 1 ? message
          : 'Declaração registrada. Já existe uma revisão posterior. Confira o perfil atual.'};
      } catch (error) {
        if (error instanceof ApiError && error.kind === 'conflict') throw new ProductConflict(error.kind);
        throw error;
      }
    }, true);
  }
  editProduct() {
    if (!this.state.product || this.state.productEdited) return;
    this.state.productEdited = true;
    this.closePreview('goods');
  }
  discardReview() {
    this.reviewGeneration++;
    this.previewGeneration.preview++;
    this.state.preview = this.state.reviewInput = null;
    if (this.state.review) {
      this.state.review = null;
      this.message('');
    }
  }
  async review(input: ReviewInput) {
    const view = this.state.view;
    if (!view || this.locked || !this.active || !this.whole(ACCESS)) return;
    this.discardReview();
    let body;
    try { body = reviewRequest(input); }
    catch { this.message('SEM VALOR FISCAL. Confira a competência entre 2000 e 2099, o regime e os códigos informados.'); return; }
    const draft = view.drafts.find(d => d.id === body.draft_id && d.model === 'NFSE');
    if (!draft) return;
    const visible = view.entries.find(e => e.id === draft.sale);
    const generation = this.reviewGeneration;
    await this.run(async (base, signal) => {
      try {
        const result = await this.api.privatePost(base + 'fiscal/drafts/review', body, signal);
        if (signal.aborted || generation !== this.reviewGeneration) return {message:''};
        const review = parseReview(result, body, draft.sale, visible?.revenue);
        return {review, reviewInput:body, message:'Conferência concluída. Emissão bloqueada. SEM VALOR FISCAL.'};
      } catch (error) {
        throw error instanceof ApiError ? new ReviewFailure(error.kind, error.code) : new ReviewFailure('unavailable');
      }
    });
  }
  clearCodes() {
    this.codeGeneration++;
    this.state.codes = null;
  }
  async searchCodes(table: string, query: string) {
    if (this.locked || !this.state.view) return;
    this.clearCodes();
    const generation = this.codeGeneration;
    let body: ReturnType<typeof codeQuery>;
    try { body = codeQuery(table, query); }
    catch { this.message('Informe de 2 a 80 caracteres para procurar um código.'); return; }
    await this.run(async (base, signal) => {
      try {
        const codes = parseCodes(await this.api.privatePost(base + 'fiscal/codes/search', body, signal), body);
        return {codes: generation === this.codeGeneration ? codes : null, message:''};
      } catch (error) {
        throw error instanceof ApiError ? new CodeFailure(error.kind, error.code) : new CodeFailure('unavailable');
      }
    });
  }
  private get previewAuthority() {
    return this.active && this.whole(ACCESS) && this.whole('org.legal_entity.manage') && this.state.authority?.organization.dataMode === 'SYNTHETIC';
  }
  get goodsAccess(): boolean {
    const {product,productSelection,productEdited,view} = this.state;
    return this.previewAuthority && !productEdited && eligible(product) && !!productSelection && 'draft_id' in productSelection &&
      productSelection.draft_id === product.draft.id && !!view?.drafts.some(d =>
        d.id === product.draft.id && d.sale === product.draft.sale && d.model === product.draft.model);
  }
  get previewAccess(): boolean {
    const {view, reviewInput, review} = this.state;
    return this.previewAuthority &&
      review?.findings[0] === 'NATIONAL_REVIEW' && reviewInput?.draft_id === review.draft && !reviewInput.service_code.startsWith('99') &&
      !!view?.drafts.some(d => d.id === review.draft && d.model === 'NFSE');
  }
  closePreview(kind: PreviewKind = 'preview') {
    this.previewGeneration[kind]++;
    this.state[kind] = null;
    this.message(this.retryable ? this.state.message : '');
  }
  editPreview(kind: PreviewKind = 'preview') {
    this.previewGeneration[kind]++;
    const preview = this.state[kind];
    if (preview && (preview.result || this.state.message)) {
      preview.result = null;
      this.message('');
    }
  }
  private allowedPreview(kind: PreviewKind) { return kind === 'goods' ? this.goodsAccess : this.previewAccess; }
  private async previewRead(kind: PreviewKind, read: (base: string, signal: AbortSignal) => Promise<Preview>) {
    if (!this.allowedPreview(kind) || this.locked) return;
    const generation = ++this.previewGeneration[kind];
    await this.run(async (base, signal) => {
      try {
        const preview = await read(base, signal);
        if (signal.aborted || generation !== this.previewGeneration[kind]) return {message:''};
        if (!this.allowedPreview(kind)) return {[kind]:null, message:''};
        return {[kind]:preview, message:preview.result ? 'Prévia sem assinatura. SEM VALOR FISCAL.' : ''};
      } catch (error) {
        const Failure = kind === 'goods' ? GoodsFailure : PreviewFailure;
        throw error instanceof ApiError ? new Failure(error.kind, error.code) : new Failure('unavailable');
      }
    });
  }
  async previewEntities(append = false, kind: PreviewKind = 'preview') {
    const previous = this.state[kind];
    if (append && !previous?.entities.next) return;
    if (previous && !this.locked) previous.result = null;
    await this.previewRead(kind,async (base, signal) => {
      const entities = await companies(this.api, base, signal, append && previous ? previous.entities : null);
      if (kind === 'goods') entities.items = entities.items.filter(validIssuer);
      return {entities, entity:null, places:null, place:null, result:null};
    });
  }
  async previewPlaces(id: string, append = false, kind: PreviewKind = 'preview') {
    const previous = this.state[kind];
    if (!previous || this.locked || !this.allowedPreview(kind)) return;
    const entity = previous.entities.items.find(item => item.id === id);
    if (append && (!previous.places?.next || id !== previous.entity?.id)) return;
    this.state[kind] = {...previous, entity:entity ?? null, places:null, place:null, result:null};
    if (!entity) { this.message(''); return; }
    await this.previewRead(kind,async (base, signal) => {
      const places = await establishments(this.api, base, signal, entity, append ? previous.places : null);
      return {entities:previous.entities, entity, places, place:null, result:null};
    });
  }
  previewPlace(id: string, kind: PreviewKind = 'preview') {
    const preview = this.state[kind];
    if (!preview || this.locked || !this.allowedPreview(kind)) return;
    preview.place = preview.places?.items.find(item => item.id === id) ?? null;
    preview.result = null;
    this.message('');
  }
  async preparePreview(input: PreviewInput) {
    const {preview, review, reviewInput, view} = this.state;
    const draft = view?.drafts.find(d => d.id === review?.draft);
    if (this.locked || !this.previewAccess || !preview?.entity || !preview.place || !review || !reviewInput || !draft) return;
    const place = preview.place;
    preview.result = null;
    let body;
    try { body = previewRequest(input, reviewInput, draft.sale, review, preview.entity, place); }
    catch {
      this.message('Confira a data local, os códigos, os dígitos do CNPJ ou do CPF, o desconto, a retenção e a confirmação do perfil. Use texto sem espaços nas pontas e limite o pedido a 8 KiB.');
      return;
    }
    await this.previewRead('preview',async (base, signal) => {
      const raw = await this.api.privatePost(base + 'fiscal/drafts/preview', body, signal);
      return {...preview, result:await parsePreview(raw, body, place, review)};
    });
  }
  async prepareGoods(input: GoodsInput) {
    const {goods,product} = this.state;
    if (this.locked || !this.goodsAccess || !goods?.entity || !goods.place || !product) return;
    const {entity,place} = goods;
    goods.result = null;
    let body;
    try { body = goodsRequest(input,product,entity,place); }
    catch {
      this.message('Confira o cenário, o horário de Sorriso, a numeração, a inscrição, os endereços e o documento do consumidor fictícios.');
      return;
    }
    await this.previewRead('goods',async (base,signal) => {
      const raw = await this.api.privatePost(base + 'fiscal/drafts/goods-preview',body,signal);
      return {...goods,result:await parseGoods(raw,body,product,entity,place)};
    });
  }
  get cashAccess() { return !this.state.cashBlocked && this.active && this.whole(ACCESS) && this.whole('fin.payment.record') && !!this.state.view; }
  cashClose() {
    if (this.locked) return;
    this.state.history = this.state.terms = null;
    this.message('');
  }
  get movementLoading() { return !!this.moving; }
  clearCash() {
    if (this.locked && !this.moving) return;
    this.moving?.abort();
    this.state.cash = this.state.movements = this.state.history = this.state.terms = this.state.agenda = this.state.comparison = null;
    this.message('');
  }
  // Permission hints can include delegated rights. The cash endpoint
  // requires both grants directly and can refuse an otherwise valid user.
  private async cashRequest(base: string, action: 'read' | 'movements' | 'history' | 'record' | 'terms' | 'schedule' | 'agenda' | 'compare' | 'reconcile', body: object, signal: AbortSignal) {
    try { return await this.api.privatePost(base + 'fiscal/cash/' + action, body, signal); }
    catch (e) {
      if (e instanceof ApiError && e.kind === 'denied' && e.code === 'FORBIDDEN') throw new CashForbidden('denied', e.code);
      throw e;
    }
  }
  private async positions(base: string, signal: AbortSignal, month: string, cursors: readonly string[] = []) {
    const cursor = cursors.at(-1);
    const raw = await this.cashRequest(base, 'read', {month, ...(cursor ? {cursor} : {})}, signal);
    return parseCash(raw, month, cursors);
  }
  private async transactions(base: string, signal: AbortSignal, id: string, cash: CashPage | null, cursors: readonly string[] = []) {
    const cursor = cursors.at(-1);
    const raw = await this.cashRequest(base, 'history', {entry_id:id, ...(cursor ? {cursor} : {})}, signal);
    const history = parseHistory(raw, id, cursors);
    const listed = cash?.items.find(i => i.id === id);
    if (listed && (listed.revision !== history.item.revision || listed.balance !== history.item.balance ||
      listed.paid !== history.item.paid || listed.kind !== history.item.kind || listed.sku !== history.item.sku ||
      listed.face !== history.item.face || listed.unmatched !== history.item.unmatched)) throw new ApiError('conflict', 'CONFLICT');
    return history;
  }
  private async agendaPage(base: string, signal: AbortSignal, period: string, previous?: Agenda) {
    const body = {period, ...(previous ? {cursor:previous.next} : {})};
    return parseAgenda(await this.cashRequest(base,'agenda',body,signal),period,previous);
  }
  async cashAgenda(period: string, next = false) {
    if (this.locked || !this.cashAccess) return;
    if (!validPeriod(period)) { this.message('Escolha um mês de vencimento, contas em atraso ou sem vencimento.'); return; }
    const previous = this.state.agenda;
    if (next && (!previous?.next || period !== previous.period)) return;
    await this.run(async (base, signal) => {
      const agenda = await this.agendaPage(base,signal,period,next && previous ? previous : undefined);
      return {agenda, cash:null, movements:null, history:null, terms:null, comparison:null, message:'Agenda de vencimentos atualizada.'};
    });
  }
  private async paymentTerms(base: string, signal: AbortSignal, history: CashHistory, agenda: Agenda | null) {
    const raw = await this.cashRequest(base,'terms',{entry_id:history.item.id},signal);
    const terms = parseTerms(raw,history.item);
    if (agenda) verifyAgenda(agenda,terms);
    return terms;
  }
  async cashRead(month: string, next = false) {
    if (this.locked || !this.cashAccess) return;
    if (!monthPattern.test(month)) { this.message('Escolha um mês entre janeiro de 2000 e dezembro de 2099.'); return; }
    const current = this.state.cash;
    if (next && (!current?.next || current.month !== month)) return;
    const cursors = next && current ? [...current.cursors, current.next] : [];
    await this.run(async (base, signal) => {
      const cash = await this.positions(base, signal, month, cursors);
      if (next && current) check(current.receivable === cash.receivable && current.payable === cash.payable &&
        current.inflow === cash.inflow && current.outflow === cash.outflow && current.unmatched === cash.unmatched);
      return {cash, movements:null, history:null, terms:null, agenda:null, comparison:null, message:'Recebimentos e pagamentos atualizados.'};
    });
  }
  private async movementPage(base:string, signal:AbortSignal, filters:MovementFilters, previous?:MovementPage, step=0) {
    const trail = !previous ? [] : step > 0 ? [...previous.trail,previous.end] : previous.trail.slice(0,-1);
    const cursor = trail.at(-1)?.cursor;
    const body = cursor ? {...filters,cursor} : filters;
    check(new TextEncoder().encode(JSON.stringify(body)).length <= 8192);
    const raw = await this.cashRequest(base,'movements',body,signal);
    return parseMovements(raw,filters,trail,previous);
  }
  async cashMovements(input:MovementInput, step:0|1|-1=0) {
    if (this.locked || !this.cashAccess) return;
    let filters;
    try { filters = movementFilters(input); }
    catch { this.message('Confira o mês, a situação, o meio de pagamento e o sentido.'); return; }
    const current = this.state.movements;
    if (step && (!current || !sameFilters(current.filters,filters) ||
      (step > 0 ? !current.end.cursor : !current.trail.length))) return;
    const task = new AbortController();
    this.moving = task;
    await this.run(async (base,signal) => {
      const stop = () => {
        task.abort();
        if (this.moving === task) this.moving = null;
      };
      signal.addEventListener('abort',stop,{once:true});
      try {
        const movements = await this.movementPage(base,task.signal,filters,step && current || undefined,step);
        if (task.signal.aborted) return {message:''};
        if (!this.cashAccess) throw new CashForbidden('denied','FORBIDDEN');
        return {movements,cash:null,history:null,terms:null,agenda:null,comparison:null,message:'Movimentos do mês atualizados.'};
      } catch (e) {
        if (task.signal.aborted) return {message:''};
        throw e;
      } finally {
        signal.removeEventListener('abort',stop);
        if (this.moving === task) this.moving = null;
      }
    });
  }
  async cashOpen(id: string, next = false) {
    const {cash, agenda, movements, history:current} = this.state;
    if (this.locked || !this.cashAccess || !isUuid(id) ||
      !(cash ?? agenda ?? movements)?.items.some(i => i.id === id) && current?.item.id !== id) return;
    if (next && (!current?.next || current.item.id !== id)) return;
    const cursors = next && current ? [...current.cursors, current.next] : [];
    await this.run(async (base, signal) => {
      const history = await this.transactions(base, signal, id, cash, cursors);
      const origin = movements?.items.find(i => i.id === id);
      if (origin && (origin.sku !== history.item.sku || origin.kind !== history.item.kind)) throw new ApiError('conflict','CONFLICT');
      if (next && current?.item.revision !== history.item.revision) throw new ApiError('conflict', 'CONFLICT');
      if (signal.aborted) return {message:''};
      const terms = await this.paymentTerms(base,signal,history,agenda);
      return {history, terms, comparison:null, message:'Histórico e vencimentos atualizados.'};
    });
  }
  cancelComparison() {
    this.batchGeneration++;
    if (this.state.comparison) {
      this.state.comparison = null;
      this.message('');
    }
  }
  async cashCompare(selection: StatementLine[]) {
    const {cash,agenda,movements,history} = this.state;
    if (this.locked || !this.cashAccess || !cash && !agenda && !movements || history || this.state.comparison) return;
    const version = ++this.batchGeneration;
    let lines;
    try { lines = selectedLines(selection); }
    catch { this.message('Escolha de uma a 20 linhas diferentes do extrato.'); return; }
    const rows = lines.map((fields,i) => ({...fields,line:selection[i].line}));
    await this.run(async (base,signal) => {
      const raw = await this.cashRequest(base,'compare',{lines},signal);
      if (signal.aborted || version !== this.batchGeneration) return {message:''};
      const comparison = parseComparison(raw,rows);
      return {comparison,message:'Comparação concluída. Nenhuma conferência foi registrada.'};
    });
  }
  async cashReconcile(selection: number[], operation: string, consent: (proof: Proof) => boolean) {
    const {cash,agenda,movements,history,comparison} = this.state;
    if (!this.writable || !this.cashAccess || !cash && !agenda && !movements || history || !comparison || !isUuid(operation)) return;
    let batch;
    try { batch = comparison.choose(selection); }
    catch { this.message('Selecione as correspondências que você conferiu.'); return; }
    if (!consent(batch.proof) || comparison !== this.state.comparison || !this.writable || !this.cashAccess) return;
    const body = {schema_version:1,operation_id:operation,lines:batch.lines};
    this.state.comparison = null;
    await this.run(async (base,signal,received) => {
      let message = 'Conferências registradas. O saldo e o fluxo de caixa não mudaram.';
      try {
        const receipt = await this.cashRequest(base,'reconcile',body,signal);
        check(Object.keys(receipt).length === 2 && receipt.operation_id === operation && typeof receipt.replayed === 'boolean');
      } catch (error) {
        if (!(error instanceof ApiError && error.kind === 'conflict' && error.code === 'CONFLICT')) throw error;
        message = 'O lote não foi confirmado. Confira a situação atual e compare novamente.';
      }
      // A definitive conflict also ends delivery, even if the refresh fails.
      received();
      if (signal.aborted) return {message:''};
      return {cash:cash && await this.positions(base,signal,cash.month),
        agenda:agenda && await this.agendaPage(base,signal,agenda.period),
        movements:movements && await this.movementPage(base,signal,movements.filters),message};
    },true);
  }
  async cashSchedule(proposal: Proposal[] | null, operation: string, consent: (command: ReturnType<typeof scheduleCommand>) => boolean) {
    const {terms,history} = this.state;
    if (!this.writable || !this.cashAccess || !terms || !history || !isUuid(operation)) return;
    let command;
    try { command = scheduleCommand(proposal,terms); }
    catch {
      this.message('Confira datas em ordem crescente e valores positivos. O total deve igualar o valor original e o plano precisa mudar.');
      return;
    }
    if (!consent(command) || this.state.terms !== terms || !this.writable || !this.cashAccess) return;
    await this.changeCash('schedule',{schema_version:1,operation_id:operation,...command});
  }
  async cashRecord(input: CashInput, operation: string, consent: (command: ReturnType<typeof cashCommand>) => boolean) {
    const {history} = this.state;
    if (!this.writable || !this.cashAccess || !this.state.terms || !history || !isUuid(operation)) return;
    let command;
    try { command = cashCommand(input, history); }
    catch {
      this.message(input.kind === 'MATCH' ? 'Confira o valor, a referência e o sentido da linha do extrato.'
        : 'Confira o saldo disponível, o valor, o meio de pagamento e a referência fictícia.');
      return;
    }
    if (!consent(command) || this.state.history !== history || !this.cashAccess || !this.writable) return;
    await this.changeCash('record',{schema_version:1,operation_id:operation,...command});
  }
  private async changeCash(action: 'record' | 'schedule', body: Record<string,unknown>) {
    const {cash,agenda,movements,history} = this.state;
    if (!history || !cash && !agenda && !movements) return;
    await this.run(async (base, signal, received) => {
      const result = await this.cashRequest(base, action, body, signal);
      check(result.operation_id === body.operation_id && typeof result.replayed === 'boolean');
      received();
      if (signal.aborted) return {message:''};
      const refreshed = cash && action === 'record' ? await this.positions(base,signal,cash.month) : cash;
      const updated = agenda && await this.agendaPage(base,signal,agenda.period);
      const flows = movements && action === 'record' ? await this.movementPage(base,signal,movements.filters) : movements;
      if (signal.aborted) return {message:''};
      const detail = await this.transactions(base,signal,history.item.id,refreshed);
      if (signal.aborted) return {message:''};
      const terms = await this.paymentTerms(base,signal,detail,updated);
      const message = action === 'schedule' ? 'Vencimentos atualizados. Confira as parcelas e os saldos.'
        : 'Registro confirmado. Confira o saldo e o histórico atualizados.';
      return {cash:refreshed,agenda:updated,movements:flows,history:detail,terms,message};
    },true);
  }
  get clientAccess() { return this.active && this.owner && this.whole(ACCESS); }
  private async clientPage(base: string, signal: AbortSignal) {
    const response = await this.api.privatePost(base + 'fiscal/clients/list', {include_activity:true}, signal);
    if (signal.aborted || !this.clientAccess) throw new ApiError('denied');
    return parseClients(response,true);
  }
  async listClients() {
    if (this.locked || !this.clientAccess) return;
    await this.run(async (base, signal) => ({
      clients:await this.clientPage(base, signal), message:'Clientes e consumo da API atualizados.',
    }));
  }
  async grantClient(input: GrantInput, operation: string, confirm: (proof: ClientReview) => boolean) {
    const page = this.state.clients;
    if (this.locked || !this.clientAccess || !page?.enabled || page.clients.length >= CLIENT_LIMIT ||
        !isUuid(operation) || page.clients.some(v => v.id === operation)) return;
    let grant, fingerprint;
    try {
      grant = grantInput(input);
      fingerprint = await publicFingerprint(grant.public_key);
    } catch {
      if (this.state.clients === page && !this.locked) this.message('Confira a chave pública Ed25519, o prazo de 1 a 90 dias e pelo menos uma permissão.');
      return;
    }
    if (this.state.clients !== page || this.locked || !this.clientAccess) return;
    if (page.clients.some(v => v.fingerprint === fingerprint)) {
      this.message('Esta chave já aparece na lista. Use uma chave pública diferente para cada integração.');
      return;
    }
    if (!confirm({fingerprint, scopes:[...grant.scopes], days:grant.days}) || this.state.clients !== page) return;
    await this.changeClient('grant', operation, grant);
  }
  async revokeClient(id: string, operation: string, confirm: (client: Client) => boolean) {
    const page = this.state.clients;
    const selected = page?.clients.find(client => client.id === id);
    if (this.locked || !this.clientAccess || !selected || !isUuid(operation) || operation === id ||
      !confirm(selected) || this.state.clients !== page) return;
    await this.changeClient('revoke', operation, {client_id:id});
  }
  private async changeClient(action: 'grant' | 'revoke', operation: string, fields: ReturnType<typeof grantInput> | {client_id:string}) {
    if (this.locked || !this.clientAccess) return;
    const body = {schema_version:1, operation_id:operation, ...fields};
    await this.run(async (base, signal, received) => {
      let result;
      try {
        result = await this.api.privatePost(base + 'fiscal/clients/' + action, body, signal);
      } catch (error) {
        if (error instanceof ApiError && error.code === 'CONFLICT') throw new ClientConflict('conflict');
        throw error;
      }
      check(result.operation_id === operation && typeof result.replayed === 'boolean');
      received();
      if (signal.aborted) return {message:''};
      const clients = await this.clientPage(base, signal);
      const message = action === 'revoke' ? 'Revogação confirmada. Lista atualizada.'
        : clients.clients.some(v => v.id === operation) ? 'Cliente cadastrado. Copie o ID e teste a integração.'
        : 'Cadastro confirmado. O cliente já não consta na lista atual.';
      return {clients, message};
    }, true);
  }
  async checkout(plan: string, operation: string) {
    const view = this.state.view;
    if (!view?.checkout || !isUuid(operation) || !known(PLANS, plan)) return;
    await this.openCheckout(view, plan, operation);
  }
  async resumeCheckout(confirm: (plan: keyof typeof PLANS) => boolean) {
    const view = this.state.view;
    if (this.locked || !this.owner || !this.active || !view?.resume || !known(PLANS, view.plan)) return;
    const { plan, resume } = view;
    if (confirm(plan)) await this.openCheckout(view, plan, resume);
  }
  private async openCheckout(view: Overview, plan: keyof typeof PLANS, operation: string) {
    if (this.locked || !this.owner || !this.active || this.state.view !== view) return;
    const body = {schema_version:1, operation_id:operation, plan};
    await this.run(async (base, signal, received) => {
      let url = '';
      try {
        const result = await this.api.privatePost(base + 'fiscal/checkout/start', body, signal);
        received();
        url = stripeLink(result.url, 'checkout');
      } catch (error) {
        if (!view.resume || !(error instanceof ApiError) || (error.kind !== 'conflict' && error.kind !== 'unavailable')) throw error;
      }
      if (signal.aborted || !this.owner || !this.active || this.state.view !== view) return {message:''};
      // A reservation already exists. Re-read it instead of pinning the
      // panel to a retry if the link changed, expired or was paid elsewhere.
      if (!url && view.resume) return { ...await this.read(base, signal), report:null,
        message:'Não foi possível retomar o pagamento de teste. Confira a situação atual da assinatura.' };
      if (!url) return {view:null, message:'Link de teste indisponível. Consulte os dados novamente.'};
      this.navigate(url);
      return {view:null, message:'Abrindo o ambiente de testes da Stripe.'};
    }, !view.resume);
  }
}
