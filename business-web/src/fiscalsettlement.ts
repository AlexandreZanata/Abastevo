import { ApiError } from './api.js';
import type { CashHistory, CashPage, Position } from './fiscalcash.js';
import { integer, occurredInput } from './fiscalvalues.js';
import { check, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export const METHODS = { PIX:'Pix', CASH:'Dinheiro', CARD:'Cartão', TRANSFER:'Transferência', OTHER:'Outro' };
export const REASONS = { UNCOLLECTIBLE:'Crédito incobrável', FORGIVEN:'Dívida perdoada' };
export const referencePattern = /^[A-Z0-9][A-Z0-9_-]{5,63}$/;
export const payable = (item:Position) => item.balance > 0 && (item.state === 'OPEN' || item.state === 'PARTIAL');
export const reasonFor = (direction:string) => direction === 'IN' ? 'UNCOLLECTIBLE' : 'FORGIVEN';

export interface AllocationLine {id:string; principal:string; interest:string; discount:string; fee:string}
export type SettlementInput = {kind:'ALLOCATE'; direction:string; amount:string; method:string; reference:string;
  lines:AllocationLine[]; occurred?:string} | {kind:'WRITE_OFF'; reason:string; occurred?:string};
interface Parts {principal:number; interest:number; discount:number; fee:number}
type Components = Parts & {reason?:keyof typeof REASONS};
const maximum = 1_000_000_000_000;

// Fees reduce the incoming bank credit and increase the outgoing debit.
// Never add interest or subtract the discount from the principal cleared.
export function bankAmount(direction:string,{principal,interest,discount,fee}:Parts) {
  const bank = principal + interest - discount + (direction === 'IN' ? -fee : fee);
  return principal > 0 && interest >= 0 && discount >= 0 && discount <= principal && fee >= 0 &&
    bank > 0 && bank <= maximum ? bank : 0;
}

export const componentFields = ['principal_centavos','interest_centavos','discount_centavos','fee_centavos'];
export function readComponents(r:Record<string,unknown>, direction:string, amount:number, ceiling:number):Components|null {
  if (!componentFields.some(name => Object.hasOwn(r,name)) && !Object.hasOwn(r,'write_off_reason')) {
    check(r.kind !== 'WRITE_OFF' && amount > 0 && (amount <= ceiling || r.kind === 'MATCH'));
    return null;
  }
  const [principal,interest,discount,fee] = componentFields.map(name => integer(r[name]));
  const parts = {principal,interest,discount,fee};
  check(principal > 0 && principal <= ceiling && (r.kind === 'REVERSE' ? r.direction !== direction : r.direction === direction));
  if (Object.hasOwn(r,'write_off_reason')) {
    const reason = reasonFor(direction);
    check((r.kind === 'WRITE_OFF' || r.kind === 'REVERSE') && r.write_off_reason === reason && r.method === 'OTHER' &&
      !r.matched && !Object.hasOwn(r,'transaction_centavos') && !amount && !interest && !discount && !fee);
    return {...parts,reason};
  }
  check((r.kind === 'SETTLE' || r.kind === 'REVERSE') && amount > 0 && amount === bankAmount(direction,parts));
  return parts;
}

function requireInput(valid:unknown): asserts valid {
  if (!valid) throw new ApiError('invalid');
}

export function settlement(input:SettlementInput, page:CashPage|null, history:CashHistory|null) {
  const occurred = occurredInput(input.occurred);
  if (input.kind === 'WRITE_OFF') {
    const item = history?.item;
    requireInput(item && payable(item) && input.reason === reasonFor(item.direction) &&
      Object.keys(input).every(k => ['kind','reason','occurred'].includes(k)));
    return {kind:input.kind,entry_id:item.id,revision:item.revision,amount_centavos:item.balance,
      write_off_reason:reasonFor(item.direction),...occurred} as const;
  }
  const {direction,lines,method,reference} = input;
  requireInput(input.kind === 'ALLOCATE' && !history && page && lines.length >= 1 && lines.length <= 20 &&
    known(METHODS,method) && typeof reference === 'string' && referencePattern.test(reference) &&
    new Set(lines.map(line => line.id)).size === lines.length);
  const amount = scaledStock(input.amount,2);
  let total = 0;
  const cents = (value:string) => value.trim() ? scaledStock(value,2) : 0;
  const allocations = lines.map(row => {
    const current = page.items.find(i => i.id === row.id);
    const principal = scaledStock(row.principal,2), interest = cents(row.interest), discount = cents(row.discount), fee = cents(row.fee);
    const leg = bankAmount(direction,{principal,interest,discount,fee});
    requireInput(current && payable(current) && current.direction === direction && principal <= current.balance && leg);
    total += leg;
    return {entry_id:current.id,revision:current.revision,principal_centavos:principal,interest_centavos:interest,
      discount_centavos:discount,fee_centavos:fee};
  });
  requireInput(amount === total);
  return {kind:input.kind,revision:allocations[0].revision,direction,method,reference,amount_centavos:amount,allocations,...occurred};
}
export type Settlement = ReturnType<typeof settlement>;
