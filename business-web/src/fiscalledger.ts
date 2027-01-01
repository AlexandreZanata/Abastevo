import { ApiError } from './api.js';
import { adjusted, correctionFacts, quantityReturn, stockQuantity } from './fiscalcorrection.js';
import type { StockItem } from './fiscalstock.js';
import { integer, monthPattern, occurredInput, occurrence, signedCents, tally, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, instant, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

// The names, the replies and the commands of the ledger. The panel state is in fiscal.ts.
export const ACTIONS = { PURCHASE: 'Compra', SALE: 'Venda de mercadoria', SERVICE: 'Prestação de serviço', WITHDRAWAL: 'Retirada para consumo', COUNT: 'Contagem física', EXPENSE: 'Despesa avulsa',
  OPENING: 'Saldo inicial de estoque', OPENING_RECEIVABLE: 'Conta a receber anterior', OPENING_PAYABLE: 'Conta a pagar anterior' };
// An amount with no merchandise.
export const directKind = (kind: unknown) => kind === 'EXPENSE' || kind === 'SERVICE' || kind === 'OPENING_RECEIVABLE' || kind === 'OPENING_PAYABLE';
// Offered only while another establishment can receive the stock.
export const COMMANDS = { ...ACTIONS, TRANSFER: 'Transferência entre estabelecimentos' };
export const KINDS = { ...COMMANDS, RETURN: 'Devolução de venda', REVERSAL: 'Estorno', CORRECTION: 'Correção de compra',
  CUSTOMER_RETURN: 'Devolução do cliente', SUPPLIER_RETURN: 'Devolução ao fornecedor' };
export const EXPENSE_CATEGORIES = {
  RENT:'Aluguel', UTILITIES:'Água, luz e outros serviços essenciais', PAYROLL:'Folha de pagamento', TAXES:'Tributos',
  SERVICES:'Serviços contratados', MAINTENANCE:'Manutenção', TRANSPORT:'Transporte', OTHER:'Outras despesas',
};
export const EXPENSE_BUCKETS = {...EXPENSE_CATEGORIES, UNCLASSIFIED:'Sem categoria', STOCK_CONSUMPTION:'Retiradas para consumo'};
export const MODELS = { '55': 'NF-e · modelo 55', '65': 'NFC-e · modelo 65', NFSE: 'NFS-e · serviços' };
export const UNITS = { UN: 'Unidade', KG: 'Quilograma', L: 'Litro', M: 'Metro' };
export const PLANS = { STARTER: 'Starter', BUSINESS: 'Business', SCALE: 'Scale' };
export const STATES = { DISABLED: 'Beta sem cobrança', UNPAID: 'Sem assinatura ativa', ACTIVE: 'Assinatura ativa', GRACE: 'Renovação em confirmação', REVIEW: 'Assinatura em análise', ENDED: 'Assinatura encerrada' };

export function item(raw: unknown) {
  const r = record(raw);
  const quantity = integer(r.quantity_milli, 1_000_000_000), value = integer(r.value_centavos);
  const revision = integer(r.revision, Number.MAX_SAFE_INTEGER);
  check(revision > 0 && validCode(r.sku) && known(UNITS, r.unit) && quantity >= 0 && value >= 0 && (quantity > 0 || value === 0));
  return { sku: r.sku, unit: r.unit, quantity, value, revision };
}

// A stock card row does not name the transfer it belongs to.
export function entry(raw: unknown, card = false) {
  const r = record(raw);
  const quantity = integer(r.quantity_delta_milli, 1_000_000_000), value = integer(r.value_delta_centavos);
  const cost = integer(r.cost_centavos), revenue = integer(r.revenue_centavos);
  const expense = integer(r.expense_centavos), adjustment = integer(r.adjustment_centavos);
  const opening = Object.hasOwn(r,'opening_centavos') ? integer(r.opening_centavos) : 0;
  check(isUuid(r.operation_id) && known(KINDS, r.kind) && instant(r.recorded_at) && typeof r.original_id === 'string' &&
    (r.kind === 'REVERSAL' || r.kind === 'RETURN'
      ? isUuid(r.original_id) && r.original_id !== r.operation_id : r.original_id === ''));
  const {corrects, returned, acquired} = correctionFacts(r);
  const document = r.document_id, line = r.line_number;
  check(document === undefined && line === undefined || !card && isUuid(document) && r.kind === 'SALE' &&
    !r.corrected && typeof line === 'number' && Number.isInteger(line) && line >= 1 && line <= 20 &&
    (line === 1) === (document === r.operation_id));
  const transfer = r.transfer_id;
  check(transfer === undefined ? card || r.kind !== 'TRANSFER' : !card && isUuid(transfer) && (r.kind === 'TRANSFER' || r.kind === 'REVERSAL'));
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
  // One side of a move at cost. Quantity and value have the same sign and nothing reaches the result.
  const moved = !direct && !!quantity && (!value || value > 0 === quantity > 0) && !revenue && !cost && !expense && !adjustment;
  check(!opening || owed);
  if (r.kind === 'CUSTOMER_RETURN') check(!!corrects && !r.corrected && quantity > 0 && value >= 0 &&
    revenue <= 0 && cost === -value && !expense && !adjustment);
  else if (r.kind === 'SUPPLIER_RETURN') check(!!corrects && !r.corrected && quantity < 0 && value <= 0 &&
    adjustment - value >= 0 && adjustment - value <= 1_000_000_000_000 && !revenue && !cost && !expense);
  else if (corrects) check(shapes.CORRECTION && !transfer);
  else if (transfer || r.kind === 'TRANSFER') check(moved);
  else if (r.kind === 'REVERSAL') check(direct ? shapes.EXPENSE || shapes.SERVICE || owed : card && moved || Object.values(shapes).some(Boolean));
  else if (r.kind === 'RETURN') check(direct ? shapes.SERVICE : sale);
  else check(shapes[r.kind]);
  return { id: r.operation_id, kind: r.kind, original: r.original_id, at: r.recorded_at,
    ...(document && {document,line}), corrected: r.corrected === true, occurred: occurrence(r), draftModel, expenseCategory, corrects, returned, acquired, transfer,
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
  const document = r.document_id;
  check(document === undefined || document === r.sale_id && r.model !== 'NFSE');
  return { id: r.operation_id, sale: r.sale_id, model: r.model, at: r.recorded_at, ...(document && {document}) };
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
  const items = page(v.items, item), entries = page(v.entries, row => entry(row)), drafts = page(v.drafts, draft);
  const next = v.next_cursor;
  check(typeof next === 'string' && next.length <= 2048 && !!next === v.more &&
    (!next || !cursors.includes(next) && items.length + entries.length + drafts.length > 0));
  const units = new Map(items.map(i => [i.sku, i.unit]));
  const ids = new Set([...entries, ...drafts].map(e => e.id));
  const originals = new Map(entries.map(e => [e.id, e]));
  const lines = new Set<string>();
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
    if (e.document) {
      const key = e.document + '/' + e.line;
      check(!lines.has(key) && (!originals.has(e.document) || originals.get(e.document)?.document === e.document));
      check(!e.returned || !prepared.has(e.document));
      lines.add(key);
    }
    if (e.original) {
      check(!corrected.has(e.original) && !prepared.has(e.original));
      const source = originals.get(e.original);
      if (source) {
        check(!source.original && !source.document && !source.returned && !quantityReturn(source.kind) && !source.transfer === !e.transfer && (e.kind === 'REVERSAL' || source.kind === 'SALE' || source.kind === 'SERVICE') &&
          source.sku === e.sku && source.unit === e.unit && source.quantity === -e.quantity &&
          source.value === -e.value && source.revenue === -e.revenue && source.cost === -e.cost &&
          source.expense === -e.expense && source.adjustment === -e.adjustment && source.opening === -e.opening);
        source.corrected = true;
      }
      corrected.add(e.original);
    }
    if (e.corrects) {
      const source = originals.get(e.corrects);
      if (quantityReturn(e.kind)) check(!prepared.has(e.corrects) && !source?.corrected);
      if (source) check(source.kind === (e.kind === 'CUSTOMER_RETURN' ? 'SALE' : 'PURCHASE') &&
        source.sku === e.sku && source.unit === e.unit && source.acquired && (!quantityReturn(e.kind) || source.returned));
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
      check(source.document === d.document && !source.corrected && !source.returned && known(allowedModels(source.kind), d.model) && (!source.draftModel || source.draftModel === d.model));
      source.draftModel = d.model;
    }
  }
  const open = entries.filter(e => !e.original && !e.document && !e.corrected && !e.returned && !quantityReturn(e.kind) && !adjusted(e));
  const sales = open.filter(e => (e.kind === 'SALE' || e.kind === 'SERVICE') && !e.draftModel);
  return { items, entries, drafts, more: v.more, next, partial: v.more || cursors.length > 0, totals, open, sales,
    state: b.state, plan: b.plan, write: b.can_write && (b.state === 'ACTIVE' || b.state === 'GRACE' || b.state === 'DISABLED'),
    resume, checkout: owner && b.sales && (b.state === 'UNPAID' || b.state === 'ENDED'),
    portal: owner ? stripeLink(b.portal_url, 'portal') : '' };
}

export type Overview = ReturnType<typeof parseOverview>;
export type StockLookup = {sku:string; item:StockItem | null};
export interface FiscalInput {
  kind: string; sku?: string; unit?: string; quantity?: string; amount?: string; initial?: boolean; expenseCategory?: string; occurred?: string; destination?: string;
}

// The exact result supplements one overview page without changing its totals or cursor.
export function currentItem(view: Overview, sku: string, lookup: StockLookup | null) {
  return view.items.find(i => i.sku === sku) ?? (lookup?.sku === sku ? lookup.item ?? undefined : undefined);
}

// The server also requires every movement in the old unit to be reversed.
export function unitOpen(item: StockItem, kind: string) { return (kind === 'PURCHASE' || kind === 'OPENING') && !item.quantity && !item.value; }

export function entryInput(input: FiscalInput, view: Overview, lookup: StockLookup | null = null) {
  const {kind, sku, unit, expenseCategory} = input;
  if (!known(COMMANDS, kind) || input.initial && kind !== 'COUNT' || kind !== 'TRANSFER' && input.destination) throw new ApiError('invalid');
  if (expenseCategory !== undefined && (kind !== 'EXPENSE' || !known(EXPENSE_CATEGORIES,expenseCategory))) throw new ApiError('invalid');
  const when = occurredInput(input.occurred);
  const amount = input.amount?.trim() ? scaledStock(input.amount, 2) : undefined;
  if (amount === 0) throw new ApiError('invalid');
  if (directKind(kind)) {
    if (!amount || sku || unit || input.quantity) throw new ApiError('invalid');
    return {kind, amount_centavos: amount, ...(expenseCategory ? {expense_category:expenseCategory} : {}), ...when};
  }
  if (!validCode(sku) || !known(UNITS, unit)) throw new ApiError('invalid');
  const quantity = stockQuantity(input.quantity ?? '');
  const current = currentItem(view, sku, lookup);
  if (kind === 'TRANSFER') {
    // The revision names the balance the person saw. Absence on a page proves none.
    if (!current || current.unit !== unit || !quantity || amount || !isUuid(input.destination)) throw new ApiError('invalid');
    if (quantity > current.quantity) throw new ApiError('conflict', 'STOCK_INSUFFICIENT');
    return {kind, destination_id: input.destination, sku, quantity_milli: quantity, expected_revision: current.revision, ...when};
  }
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
