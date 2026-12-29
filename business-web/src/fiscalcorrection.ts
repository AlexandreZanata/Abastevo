import { ApiError } from './api.js';
import type { Fiscal, FiscalEntry } from './fiscal.js';
import type { StockItem } from './fiscalstock.js';
import { integer } from './fiscalvalues.js';
import { isUuid } from './model.js';
import { check } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export type Acquired = {quantity:number; value:number};

// The panel shows 1.500 for one thousand five hundred. Read back as a decimal,
// the same text would record a thousandth of it.
export function stockQuantity(text: string): number {
  if (/^[1-9][0-9]{0,2}\.[0-9]{3}$/.test(text.trim())) throw new ApiError('invalid');
  return scaledStock(text, 3);
}

// B-BR-FIS-130. The link to the purchase and its current state are optional
// facts of the journal row. Any other combination is a broken answer.
export function correctionFacts(r: Record<string, unknown>) {
  const link = r.corrects_id;
  let corrects = '';
  if (link !== undefined || r.kind === 'CORRECTION') {
    check((r.kind === 'CORRECTION' || r.kind === 'REVERSAL') && isUuid(link) && link !== r.operation_id && link !== r.original_id);
    corrects = link;
  }
  if (r.acquired_quantity_milli === undefined && r.acquired_value_centavos === undefined) return {corrects, acquired: null};
  const acquired = {quantity:integer(r.acquired_quantity_milli, 1_000_000_000), value:integer(r.acquired_value_centavos)};
  check(r.kind === 'PURCHASE' && acquired.quantity >= 0 && acquired.value >= 0 && !acquired.quantity === !acquired.value);
  return {corrects, acquired};
}

export const acquiredNow = (e: FiscalEntry): Acquired => e.acquired ?? {quantity:e.quantity, value:e.value};
// The original can be reversed again once every correction was undone.
export const adjusted = (e: FiscalEntry) => !!e.acquired && (e.acquired.quantity !== e.quantity || e.acquired.value !== e.value);
export const correctable = (e: FiscalEntry) => e.kind === 'PURCHASE' && !e.corrected && acquiredNow(e).quantity > 0;

// A new observation must never silently rebase a count already in progress.
// Undone rows can keep an earlier unit (B-BR-FIS-135).
export function sameStock(view: NonNullable<Fiscal['state']['view']>, sku: string, current: StockItem | undefined, found: StockItem | null) {
  if (current && (!found || current.revision !== found.revision || current.unit !== found.unit ||
    current.value !== found.value || current.quantity !== found.quantity)) return false;
  return !view.entries.some(e => e.sku === sku && (!found || e.unit !== found.unit && !e.corrected && e.kind !== 'REVERSAL'));
}

export interface CorrectionInput { id: string; quantity: string; amount: string }
export function correctionInput(source: FiscalEntry, item: StockItem, input: CorrectionInput) {
  const now = acquiredNow(source);
  const quantity = stockQuantity(input.quantity), value = scaledStock(input.amount, 2);
  const fields = {kind:'CORRECTION' as const, corrects_id:source.id, quantity_delta_milli:quantity - now.quantity,
    value_delta_centavos:value - now.value, expected_revision:item.revision,
    expected_acquired_quantity_milli:now.quantity, expected_acquired_value_centavos:now.value};
  if (!correctable(source) || source.id !== input.id || item.sku !== source.sku || item.unit !== source.unit ||
    !quantity !== !value || !fields.quantity_delta_milli && !fields.value_delta_centavos) throw new ApiError('invalid');
  if (item.quantity + fields.quantity_delta_milli < 0) throw new ApiError('conflict', 'STOCK_INSUFFICIENT');
  return fields;
}
