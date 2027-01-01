import { ApiError, type CompanyTransport } from './api.js';
import { CASH_AUTHORITY } from './fiscal.js';
import { keyCount, monthPattern, monthSpan, signedCents, tally } from './fiscalvalues.js';
import { type Authority, record } from './model.js';
import { CompanyPanel, type PanelState } from './privatepanel.js';
import { check, day, instant } from './reviewqueue.js';

export const BUCKETS = { NOT_DUE: 'A vencer (inclui hoje)', DAYS_1_30: 'Vencido há 1 a 30 dias', DAYS_31_60: 'Vencido há 31 a 60 dias',
  DAYS_61_90: 'Vencido há 61 a 90 dias', OVER_90: 'Vencido há mais de 90 dias', UNDATED: 'Sem vencimento válido' };
const LINES = ['gross_revenue', 'returned', 'reversed', 'revenue', 'cost', 'gross_profit', 'expense', 'adjustment', 'result'] as const;
type Line = typeof LINES[number];

// Each figure is proved again here, so that a wrong answer is never on screen.
function figures(raw: unknown, extra: number) {
  const r = record(raw);
  check(keyCount(r, LINES.length + 1 + extra));
  const v = Object.fromEntries(LINES.map(k => [k, signedCents(r[k + '_centavos'])])) as Record<Line, bigint>;
  check(v.gross_revenue >= 0n && v.returned >= 0n && v.reversed >= 0n && v.revenue === v.gross_revenue - v.returned - v.reversed &&
    v.gross_profit === v.revenue - v.cost && v.result === v.gross_profit - v.expense + v.adjustment);
  return { ...v, entries: tally(r.entries) };
}
export type Figures = ReturnType<typeof figures>;

// The epoch says that nothing was recorded yet.
const cutoff = (v: unknown): string => {
  check(instant(v));
  return Date.parse(v as string) ? v as string : '';
};

export function parseIncome(raw: unknown, from: string, to: string) {
  const r = record(raw), span = monthSpan(from, to);
  check(keyCount(r, 5) && span > 0 && r.from === from && r.to === to && Array.isArray(r.months) && r.months.length === span);
  const months = r.months.map((row, i) => {
    const month = record(row).month;
    check(typeof month === 'string' && monthPattern.test(month) && monthSpan(from, month) === i + 1);
    return { month, ...figures(row, 1) };
  });
  const total = figures(r.total, 0);
  for (const k of LINES) check(months.reduce((sum, m) => sum + m[k], 0n) === total[k]);
  check(months.reduce((sum, m) => sum + m.entries, 0) === total.entries);
  return { from, to, asOf: cutoff(r.as_of), months, total };
}
export type Income = ReturnType<typeof parseIncome>;

function side(raw: unknown) {
  const r = record(raw), keys = Object.keys(BUCKETS) as (keyof typeof BUCKETS)[];
  check(keyCount(r, 2) && Array.isArray(r.buckets) && r.buckets.length === keys.length);
  const total = signedCents(r.total_centavos), buckets = r.buckets.map((row, i) => {
    const b = record(row), amount = signedCents(b.amount_centavos), parts = tally(b.parts);
    check(keyCount(b, 3) && b.bucket === keys[i] && amount >= 0n && (amount === 0n) === (parts === 0));
    return { bucket: keys[i]!, amount, parts };
  });
  check(buckets.reduce((sum, b) => sum + b.amount, 0n) === total);
  return { total, buckets };
}
export type Side = ReturnType<typeof side>;

export function parseAgeing(raw: unknown) {
  const r = record(raw);
  check(keyCount(r, 4) && day(r.today));
  return { asOf: cutoff(r.as_of), today: r.today, receivable: side(r.receivable), payable: side(r.payable) };
}
export type Ageing = ReturnType<typeof parseAgeing>;

interface Shown { income: Income | null; ageing: Ageing | null }

// B-BR-FIS-256 to 259. The journal read as an accountant asks for it. Nothing
// here writes, and the same figures leave as files under the exports.
export class FiscalAccountant extends CompanyPanel<Shown> {
  constructor(api: CompanyTransport, render: (state: PanelState<Shown>) => void, lost: (message: string) => void) {
    super(api, render, lost, ['fiscal.ledger.read'], () => ({ income: null, ageing: null }));
  }
  // Only for the whole company, and only where the server announces Fiscal.
  override select(authority?: Authority): void {
    super.select(authority?.features?.includes('fiscal') && authority.permissions?.includes('fiscal.ledger.read') ? authority : undefined);
  }
  get cash(): boolean { return this.whole('fin.payment.record'); }
  protected override refused(error: ApiError): string {
    // The context also names a delegated right, which opens no cash.
    return error.kind === 'denied' && this.#asked === 'ageing' ? 'Acesso aos saldos recusado. ' + CASH_AUTHORITY : super.refused(error);
  }
  // Both reads name their cutoff, so a failed one leaves the other on screen.
  protected override kept(error: ApiError): Partial<Shown> {
    const { income, ageing } = this.state;
    return error.kind === 'unavailable' || error.kind === 'limited' ? { income, ageing } : {};
  }
  #asked: 'income' | 'ageing' = 'income';
  async statement(from: string, to: string): Promise<void> {
    if (this.locked) return;
    if (!monthSpan(from, to)) { this.message('Informe de 1 a 12 meses, entre 01/2000 e 12/2099, do primeiro ao último.'); return; }
    this.#asked = 'income';
    await this.run(async (base, signal) => ({
      income: parseIncome(await this.api.privatePost(base + 'fiscal/accountant/income', { from, to }, signal), from, to), message: '',
    }));
  }
  async balances(): Promise<void> {
    if (this.locked || !this.cash) return;
    this.#asked = 'ageing';
    await this.run(async (base, signal) => ({ ageing: parseAgeing(await this.api.privatePost(base + 'fiscal/accountant/ageing', {}, signal)), message: '' }));
  }
}
