import { ApiError, type CompanyTransport } from './api.js';
import { type Authority, isUuid } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, known } from './reviewqueue.js';
import { type CashHistory, type CashInput, type CashPage, type Comparison, type Proof, type StatementLine,
  type MovementInput, type MovementFilters, type MovementPage, movementFilters, parseMovements, sameFilters,
  cashCommand, parseCash, parseComparison, parseHistory, selectedLines } from './fiscalcash.js';
import { type Agenda, type Proposal, type Terms, parseAgenda, parseTerms, scheduleCommand, validPeriod, verifyAgenda } from './fiscalschedule.js';
import { CLIENT_LIMIT, type Client, type ClientList, type ClientReview, type GrantInput, grantInput, parseClients, publicFingerprint } from './fiscalclients.js';
import { type FiscalInput, type Overview, type StockLookup, PLANS, allowedModels, currentItem, entry, entryInput, item, otherModel, parseOverview, parseReport, stripeLink } from './fiscalledger.js';
import { type Settlement, type SettlementInput, settlement } from './fiscalsettlement.js';
import { type CommercialInput, type CommercialReview, commercialInput } from './fiscalcommercial.js';
import { type Journal, parseJournal } from './fiscaljournal.js';
import { monthPattern, validCode } from './fiscalvalues.js';
import { type ReviewInput, parseReview, reviewRequest } from './fiscalreview.js';
import { type CodeList, codeQuery, parseCodes } from './fiscalcodes.js';
import { type Preview, type PreviewInput, companies, establishments, parsePreview, previewRequest, rtcMissing } from './fiscalpreview.js';
import { type Product, type ProductInput, type ProductSelection, parseProduct, readProducts, productProfile, productSelection, verifySavedProduct } from './fiscalproducts.js';
import { type GoodsInput, eligible, goodsRequest, parseGoods, validIssuer } from './fiscalgoods.js';
import { BuyerRefused, buyerRefusal, draftParty } from './fiscalparties.js';
import { type StockItem, type StockPage, StockTrace } from './fiscalstock.js';
import { type CorrectionInput, type ReturnInput, correctable, correctionInput, returnable, returnInput, sameStock } from './fiscalcorrection.js';
import { COMPANY, RANGES, type Site, type Sites, destinations, grantSites, parseSites, pick, unnamed } from './fiscalsites.js';
import { scaledStock } from './stock.js';

export * from './fiscalledger.js';
const ACCESS = 'fiscal.ledger.manage';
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
  agenda: Agenda | null; terms: Terms | null; clients: ClientList | null; journal: Journal | null;
  review: ReturnType<typeof parseReview> | null;
  reviewInput: ReviewInput | null; preview: Preview | null; codes: CodeList | null;
  productSelection: ProductSelection | null; product: Product | null;
  goods: Preview | null; productEdited: boolean;
  sites: Sites | null; site: string; range: string;
}
const REFUSALS: Record<string, string> = {
  STOCK_INSUFFICIENT: 'Estoque insuficiente. Atualize e confira a quantidade disponível.',
  STOCK_PRODUCT_MISMATCH: 'Este produto está em outra unidade. Ela só muda com o saldo zerado e todos os lançamentos estornados.',
  STOCK_CHANGED: 'Este produto teve outro lançamento ou uma contagem depois. Atualize os dados e confira a ordem dos registros.',
  OPENING_UNAVAILABLE: 'O saldo inicial vem antes dos outros lançamentos. Atualize os dados e confira o que já foi registrado.',
  DRAFT_RESERVED: 'Este rascunho já está em uso por um documento e não pode ser trocado.',
  BANK_REFERENCE_IN_USE: 'Esta referência já está em outro movimento. Confira a referência, o meio e o total da transação.',
  ESTABLISHMENT_REQUIRED: 'A empresa tem mais de um estabelecimento. Consulte os dados e escolha em qual deles trabalhar.',
  ESTABLISHMENT_DEFAULT_REQUIRED: 'Falta escolher o estabelecimento padrão, que fica com os lançamentos antigos. Consulte os dados para escolher.',
  ESTABLISHMENT_CLOSED: 'Este estabelecimento saiu do cadastro da empresa. Ele não recebe compras, vendas, despesas, saldos iniciais nem transferências.',
  ESTABLISHMENT_PAIR_REFUSED: 'O estoque só passa entre estabelecimentos com a mesma raiz de CNPJ. Confira o destino.',
};
// B-BR-FIS-145. Each kind of record has its own first possible day.
function earlyDay(kind: unknown) {
  if (kind === 'COUNT') return 'A data da contagem não pode ser anterior ao último lançamento do produto.';
  if (kind === 'CUSTOMER_RETURN' || kind === 'SUPPLIER_RETURN') return 'A devolução não pode ser anterior ao lançamento de origem nem à última contagem do produto.';
  const moved = kind === 'TRANSFER';
  if (!moved && kind !== 'PURCHASE' && kind !== 'SALE' && kind !== 'WITHDRAWAL' && kind !== 'COMMERCIAL') return 'A data não pode ser anterior ao registro de origem.';
  return 'Este produto tem uma contagem ou um saldo inicial com data posterior' + (moved ? ' na origem ou no destino' : '') + ', que já inclui o que aconteceu antes. ' +
    'Se for contagem, estorne, lance o fato e conte de novo. ' +
    'Se for saldo inicial, estorne e registre outro com a data e a quantidade de antes do fato. ' +
    'Se não puder estornar, lance com a data desse registro ou uma posterior e conte o produto de novo.';
}
export class Fiscal extends CompanyPanel<State> {
  // The kind of the last record sent, to explain its refusal.
  private sent: unknown = '';
  private lookupGeneration = 0;
  private batchGeneration = 0;
  private moving: AbortController | null = null;
  private reviewGeneration = 0;
  private codeGeneration = 0;
  private readonly previewGeneration = {preview:0,goods:0};
  constructor(api: CompanyTransport, render: (state: Fiscal['state']) => void, lost: (message: string) => void,
    private readonly navigate: (link: string) => void) {
    super(api, render, lost, [ACCESS], () => ({view: null, cursors: [], report: null, cash: null, movements:null, history: null, agenda: null, terms: null, comparison:null, cashBlocked: false, clients: null, journal: null,
      review: null, reviewInput: null, preview: null, codes: null, productSelection: null, product: null, productEdited:false, goods:null, lookup:null, stockItem:null, stock:null, sites:null, site:'', range:''}));
  }
  override select(authority?: Authority) {
    super.select(authority?.permissions?.includes(ACCESS) && (authority.organization.state ?? 'ACTIVE') === 'ACTIVE' ? authority : undefined);
  }
  get owner() { return this.whole('subs.plan.manage'); }
  get writable() { return !this.locked && this.active && this.whole(ACCESS) && this.state.view?.write; }

  // The establishment travels only after the server asked for one. A company with
  // a single place keeps the requests it always had (B-BR-FIS-202).
  private get here() { return this.state.site ? {establishment_id:this.state.site} : {}; }
  private get across() { return this.state.site ? {establishment_id:this.state.range || this.state.site} : {}; }
  get destinations(): Site[] { return destinations(this.state.sites, this.state.site); }
  // Empty while the company has one establishment.
  get siteName(): string { return this.state.sites?.items.find(i => i.id === this.state.site)?.label ?? ''; }
  // What the report and the cash add up.
  get rangeName(): string { return this.state.range ? 'toda a empresa' : this.siteName; }
  // Where a new record goes, for the question before it.
  get place(): string { return [this.state.authority?.organization.name, this.siteName].filter(Boolean).join(' · '); }

  private async read(base: string, signal: AbortSignal, cursors: string[] = [], site = this.state.site) {
    const cursor = cursors.at(-1);
    const raw = await this.api.privatePost(base + 'fiscal/overview/read', {...(cursor ? {cursor} : {}), ...(site ? {establishment_id:site} : {})}, signal);
    const view = parseOverview(raw, this.owner, cursors);
    // An overview can reflect a refund or a new term without exposing the
    // term identity. Require a fresh owner read before showing counters again.
    return { ...this.cleared(), view, cursors };
  }
  private cleared() {
    return { view: null, cursors: [], clients:null, journal:null, cash: null, movements:null, history: null, agenda: null, terms: null, comparison:null, review: null, reviewInput: null, preview: null, codes: null,
      productSelection: null, product: null, productEdited:false, goods:null, lookup:null, stockItem:null, stock:null };
  }
  async load() {
    await this.run(async (base, signal) => ({ message: 'Dados atualizados.', ...await this.enter(base, signal), report: null }));
  }
  // Ask for the list only when the company has a choice, and read it again on every refresh.
  private async enter(base: string, signal: AbortSignal, wanted = this.state.site) {
    const alone = {sites:null, site:'', range:''};
    if (!this.state.sites) {
      try { return {...await this.read(base, signal, [], ''), ...alone}; }
      catch (error) { if (signal.aborted || !unnamed(error)) throw error; }
    }
    const sites = parseSites(await this.api.privatePost(base + 'fiscal/establishments/read', {}, signal));
    if (signal.aborted) throw new ApiError('cancelled');
    if (!sites.required) return {...await this.read(base, signal, [], ''), ...alone};
    if (sites.undecided) return {...this.cleared(), sites, site:'', range:'', message:'Falta escolher o estabelecimento padrão.'};
    const site = pick(sites, wanted);
    if (!site) throw new ApiError('denied');
    return {...await this.read(base, signal, [], site), sites, site, range:sites.company && site === this.state.site ? this.state.range : ''};
  }
  async siteOpen(id: string) {
    const {sites, site} = this.state;
    if (this.locked || !this.state.view || id === site || !sites?.items.some(i => i.id === id)) return;
    await this.run(async (base, signal) => ({...await this.read(base, signal, [], id), site:id, range:'', report:null, message:'Estabelecimento trocado.'}));
  }
  siteRange(range: string) {
    if (this.locked || !this.state.site || !known(RANGES, range) || range === COMPANY && !this.state.sites?.company) return;
    this.state.range = range;
    this.state.report = null;
    this.clearCash();
  }
  // Once per company. The server refuses a second choice (B-BR-FIS-201).
  async siteDefault(id: string, operation: string, confirm: (site: Site) => boolean) {
    const {sites} = this.state, chosen = sites?.items.find(i => i.id === id && i.active);
    if (this.locked || !this.active || !sites?.undecided || !sites.company || !chosen || !isUuid(operation) || !confirm(chosen)) return;
    const body = {schema_version:1, operation_id:operation, establishment_id:id};
    await this.run(async (base, signal, received) => {
      const result = await this.api.privatePost(base + 'fiscal/establishments/default', body, signal);
      check(result.operation_id === operation && typeof result.replayed === 'boolean');
      received();
      if (signal.aborted) return {message:''};
      return {message:'Estabelecimento padrão definido.', ...await this.enter(base, signal, id), report:null};
    }, true);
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
      const response = await this.api.privatePost(base + 'fiscal/report/read', { month, include_expenses:true, ...this.across }, signal);
      return { report: parseReport(response, month, true), message: 'Relatório mensal do Fiscal atualizado.' };
    });
  }
  protected override kept(error: ApiError): Partial<State> {
    if (error instanceof BuyerRefused) return this.state;
    // A public table that did not answer says nothing about the rehearsal.
    if (error instanceof CodeFailure && error.kind !== 'denied' && error.kind !== 'conflict') return {...this.state, codes: null};
    // The next refresh reads the list again and drops a place that is gone.
    const {sites, site, range} = this.state;
    return {cashBlocked: this.state.cashBlocked || error instanceof CashForbidden, sites, site, range};
  }
  private get issuer() { return this.state.sites ? ' Use o estabelecimento que registrou a venda.' : ''; }
  protected override refused(error: ApiError): string {
    if (error instanceof BuyerRefused) return error.explanation;
    if (error instanceof GoodsFailure) {
      const reason = error.code === 'NOT_FOUND' ? 'Rascunho, empresa ou estabelecimento indisponível.' : super.refused(error);
      return 'Prévia da mercadoria indisponível. ' + reason + this.issuer + ' Refaça a conferência.';
    }
    if (error instanceof ProductMissing) {
      if (error.afterSave === 'draft') return 'Declaração registrada. Rascunho indisponível. Atualize e consulte o SKU em estoque.';
      if (error.afterSave === 'sku') return 'Declaração registrada. Produto indisponível. Atualize os dados do estoque.';
      return 'Produto ou rascunho indisponível. Atualize os dados do Fiscal e consulte novamente.';
    }
    if (error instanceof ProductConflict) return 'A declaração do produto mudou ou o pedido já foi usado. Consulte os dados e revise o perfil atual antes de salvar.';
    if (error instanceof CodeFailure) return 'Consulta de códigos indisponível. ' + super.refused(error);
    if (error instanceof PreviewFailure) return 'Prévia da DPS indisponível. ' + super.refused(error) + this.issuer + ' Refaça a conferência.';
    if (error instanceof ReviewFailure) {
      const reason = error.code === 'NOT_FOUND' ? 'Rascunho indisponível. Consulte os dados novamente para ver os rascunhos em aberto.'
        : super.refused(error);
      return 'Conferência de NFS-e · SEM VALOR FISCAL. ' + reason;
    }
    if (error instanceof ClientConflict) return 'Atualize a lista de clientes e confira o limite de acessos e a chave pública antes de continuar.';
    if (error instanceof CashForbidden) return 'Acesso ao caixa recusado. ' + CASH_AUTHORITY + ' Consulte os dados do Fiscal novamente ou reabra a empresa se seu cargo mudou.';
    if (error.fields.includes('occurred_on')) return error.reasons.occurred_on === 'TOO_EARLY'
      ? earlyDay(this.sent) : 'Na empresa ainda não chegou esse dia. Confira a data deste aparelho.';
    if (error.code === 'STOCK_CHANGED' && this.sent === 'CORRECTION') return REFUSALS.STOCK_CHANGED +
      ' Se o produto foi contado depois da compra, corrija só o valor ou estorne a contagem primeiro.';
    if (REFUSALS[error.code]) return REFUSALS[error.code];
    if (error.kind === 'conflict' && error.code === 'CONFLICT') {
      return 'Atualize os dados e confira o saldo, a revisão e os registros anteriores antes de confirmar novamente.';
    }
    return super.refused(error);
  }
  private async write(path: 'entries/post' | 'drafts/create', payload: Record<string, unknown>, operation: string) {
    if (!this.writable || !isUuid(operation)) return;
    // A lost reply can still change the expense totals or the open draft count.
    this.state.report = null;
    if (path === 'entries/post') {
      this.state.lookup = null;
      this.closeStock();
    }
    const body = {schema_version: 1, operation_id: operation, ...payload, ...(path === 'entries/post' ? this.here : {})};
    await this.run(async (base, signal, received) => {
      this.sent = payload.kind;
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
    if (input.kind === 'TRANSFER' && !this.destinations.some(i => i.id === input.destination)) { this.message('Escolha o estabelecimento de destino.'); return; }
    try { fields = entryInput(input, view, this.state.lookup); }
    catch (error) {
      this.message(error instanceof ApiError && error.code ? this.refused(error)
        : 'Confira o código, a unidade, a quantidade e o valor. Use vírgula para os decimais e omita os pontos de milhar.');
      return;
    }
    if (!confirm || confirm(fields)) await this.write('entries/post', fields, operation);
  }
  get commercialAccess() {
    return this.state.authority?.organization.dataMode === 'SYNTHETIC' && this.whole('fiscal.document.prepare') &&
      this.whole('fin.payment.record') && this.whole(ACCESS) && this.active && !!this.state.view?.write;
  }
  async commercial(input: CommercialInput, operation:string, confirm:(review:CommercialReview)=>boolean) {
    if (!this.writable || !this.commercialAccess || !isUuid(operation)) return;
    let parsed;
    try { parsed = commercialInput(input); }
    catch { this.message('Confira os produtos, os valores e os pagamentos do documento.'); return; }
    if (confirm(parsed.review)) await this.write('entries/post',parsed.command,operation);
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
    if (!this.writable || !this.cashAccess || !page || this.state.range || !page.balance === (amount === null)) return;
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
        : 'Confira a quantidade e o valor corretos da compra. Use vírgula para os decimais e omita os pontos de milhar. Use zero nos dois campos somente se ela não aconteceu.');
      return;
    }
    if (confirm(fields)) await this.write('entries/post', fields, operation);
  }
  async returnGoods(input: ReturnInput, operation: string, confirm: (fields: ReturnType<typeof returnInput>) => boolean) {
    const source = this.state.view?.entries.find(e => e.id === input.id);
    const item = source && this.stockCurrent(source.sku);
    if (!this.writable || !isUuid(operation) || !source || !item || !returnable(source)) return;
    let fields;
    try { fields = returnInput(source, item, input); }
    catch (error) {
      this.message(error instanceof ApiError && error.code ? this.refused(error)
        : 'Confira a data e a quantidade a devolver. Use vírgula para os decimais e não ultrapasse a quantidade restante.');
      return;
    }
    if (!confirm(fields)) return;
    if (this.state.product?.draft?.sale === (source.document ?? source.id)) this.closeProduct();
    await this.write('entries/post', fields, operation);
  }
  async draft(sale: string, model: string, operation: string) {
    const source = this.state.view?.sales.find(s => s.id === sale);
    if (!source || !known(allowedModels(source.kind), model)) return;
    await this.write('drafts/create', {sale_id:sale, model}, operation);
  }
  async replaceDraft(id: string, operation: string) {
    const draft = this.state.view?.drafts.find(d => d.id === id), model = draft && otherModel(draft.model);
    if (!draft || draft.document || !model || !this.writable || !isUuid(operation)) return;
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
        const raw = await this.api.privatePost(base+'fiscal/stock/read',{sku,...this.here},signal);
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
    await this.stockPage(new StockTrace(view,item,this.here),0);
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
      const stock = await trace.read(this.api,base,signal,index,row => entry(row,true));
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
      const product = await readProducts(parseProduct(raw, selection, view), view, sku => this.lookupProduct(base,signal,{sku}));
      if (signal.aborted || this.state.productSelection !== selection) return {message:''};
      return {product, message:'Perfil fiscal consultado. A emissão continua bloqueada.'};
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
        const current = await readProducts(parseProduct(raw, selection, view), view, sku => this.lookupProduct(base,signal,{sku}));
        if (signal.aborted || this.state.productSelection !== selection) return {message};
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
        throw buyerRefusal(error) ?? (error instanceof ApiError ? new Failure(error.kind, error.code) : new Failure('unavailable'));
      }
    });
  }
  // B-BR-FIS-239. Reads the frozen revision only when the user asks for it.
  async previewBuyer(kind: PreviewKind) {
    const preview = this.state[kind], draft = kind === 'goods' ? this.state.product?.draft?.id : this.state.review?.draft;
    if (!preview?.place || !draft) return;
    await this.previewRead(kind,async (base, signal) => ({...preview, result:null, buyer:await draftParty(this.api,base,signal,draft)}));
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
    const missing = rtcMissing(input, reviewInput.competence);
    if (missing) { this.message(missing); return; }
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
    const raw = await this.cashRequest(base, 'read', {month, ...(cursor ? {cursor} : {}), ...this.across}, signal);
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
    const body = {period, ...(previous ? {cursor:previous.next} : {}), ...this.across};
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
        current.inflow === cash.inflow && current.outflow === cash.outflow && current.unmatched === cash.unmatched &&
        current.financial?.income === cash.financial?.income && current.financial?.expense === cash.financial?.expense);
      return {cash, movements:null, history:null, terms:null, agenda:null, comparison:null, message:'Recebimentos e pagamentos atualizados.'};
    });
  }
  private async movementPage(base:string, signal:AbortSignal, filters:MovementFilters, previous?:MovementPage, step=0) {
    const trail = !previous ? [] : step > 0 ? [...previous.trail,previous.end] : previous.trail.slice(0,-1);
    const cursor = trail.at(-1)?.cursor;
    const body = {...filters, ...(cursor ? {cursor} : {}), ...this.across};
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
      const raw = await this.cashRequest(base,'compare',{lines,...this.across},signal);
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
  async settle(input:SettlementInput, operation:string, consent:(command:Settlement)=>boolean) {
    const {cash,history,terms,site} = this.state;
    const allowed = () => this.writable && this.cashAccess && !this.state.range && !this.state.comparison &&
      this.state.site === site && this.state.cash === cash && this.state.history === history && this.state.terms === terms;
    if (!allowed() || !isUuid(operation) || (history && !terms)) return;
    let command;
    try { command = settlement(input,cash,history); }
    catch { this.message('Confira as contas, o motivo da baixa ou os valores da transação.'); return; }
    if (!consent(command) || !allowed()) return;
    const body = {schema_version:1,operation_id:operation,...command,...this.here};
    if (history) return this.changeCash('record',body);
    if (!cash) return;
    await this.run(async (base,signal,received) => {
      this.sent = command.kind;
      const result = await this.cashRequest(base,'record',body,signal);
      check(result.operation_id === operation && typeof result.replayed === 'boolean');
      received();
      if (signal.aborted) return {message:''};
      return {cash:await this.positions(base,signal,cash.month),comparison:null,message:'Transação registrada. Confira os saldos atualizados.'};
    },true);
  }
  private async changeCash(action: 'record' | 'schedule', body: Record<string,unknown>) {
    const {cash,agenda,movements,history} = this.state;
    if (!history || !cash && !agenda && !movements) return;
    await this.run(async (base, signal, received) => {
      this.sent = body.kind;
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
  // Counts of the private journals (B-BR-FIS-246). A read never changes a document.
  get journalAccess() { return this.active && this.whole(ACCESS) && !!this.state.view && this.state.sites?.company !== false; }
  async journalRead() {
    if (this.locked || !this.journalAccess) return;
    this.state.journal = null;
    await this.run(async (base, signal) => {
      const journal = parseJournal(await this.api.privatePost(base + 'fiscal/journal/read', {}, signal));
      return {journal, message:'Situação dos documentos de teste atualizada.'};
    });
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
      grant = {...grantInput(input), ...grantSites(this.state.sites, input.sites ?? [])};
      fingerprint = await publicFingerprint(grant.public_key);
    } catch {
      if (this.state.clients === page && !this.locked) this.message('Confira a chave pública Ed25519, o prazo de 1 a 90 dias e pelo menos uma permissão.' +
        (this.state.sites ? ' Escolha de um a 20 estabelecimentos.' : ''));
      return;
    }
    if (this.state.clients !== page || this.locked || !this.clientAccess) return;
    if (page.clients.some(v => v.fingerprint === fingerprint)) {
      this.message('Esta chave já aparece na lista. Use uma chave pública diferente para cada integração.');
      return;
    }
    if (!confirm({fingerprint, scopes:[...grant.scopes], days:grant.days, ...(this.state.sites ? {sites:input.sites} : {})}) || this.state.clients !== page) return;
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
