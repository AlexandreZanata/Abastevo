import { isUuid, may, record } from './model.js';
import { supplierNames, type SupplierName } from './suppliers.js';
import { cents } from './expensereviews.js';
import { thousandths } from './fleet.js';
import { check, day, decided, instant, known, parseApprovals, partialAck, pending, positive, RESULT, REVIEW, ReceiptQueue, STEP, validReason, parseMatches, parseReceipts } from './reviewqueue.js';

export const WARNING = {
  ARITHMETIC_MISMATCH: 'O total informado diverge do cálculo pela quantidade e pelo preço unitário',
  PRODUCT_NOT_ACCEPTED: 'O produto não consta entre os aceitos pelo veículo',
  OVER_CAPACITY: 'A quantidade passa da capacidade do tanque do veículo, já com a tolerância',
  LATE_ENTRY: 'O registro chegou muitos dias depois do abastecimento',
};
// The approver of a correction also answers for a fueling that looks like it.
export const AMENDMENT_WARNING = { ...WARNING, SIMILAR_FUELING: 'Os novos valores se parecem com os de outro abastecimento do veículo' };
export const AMENDMENT = { PENDING: 'Aguardando decisão', APPROVED: 'Aprovada', REFUSED: 'Recusada', WITHDRAWN: 'Retirada' };
const UNITS = { DIESEL_S10: 'L', DIESEL_S500: 'L', ETHANOL: 'L', GASOLINE_REGULAR: 'L', GASOLINE_ADDITIVED: 'L', GASOLINE_PREMIUM_GRADE: 'L',
  ARLA_32: 'L', CNG: 'M3', ELECTRICITY: 'KWH' };
const amount = (v: unknown, max: number): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v) && Number(v) <= max;
export const FILL = { FULL: 'Completo', PARTIAL: 'Parcial', UNKNOWN: 'Não informado' };
export const PAYER = { COMPANY: 'Empresa', EMPLOYEE: 'Funcionário' };
export const PAYMENT = { CASH: 'Dinheiro', PIX: 'Pix', DEBIT_CARD: 'Cartão de débito', CREDIT_CARD: 'Cartão de crédito', FUEL_CARD: 'Cartão combustível',
  SUPPLIER_ACCOUNT: 'Conta no fornecedor', AGREEMENT_VOUCHER: 'Autorização de convênio', INTERNAL_STOCK: 'Estoque interno', OTHER: 'Outra forma' };
export const FUEL_STEP = { ...STEP, CANCEL: 'Cancelamento', VOID: 'Anulação', AMEND: 'Correção aprovada' };
const STATES = { ...REVIEW, CANCELLED: 'Cancelado', VOIDED: 'Anulado' };
function values(v: Record<string, unknown>, attachments: ReturnType<typeof parseReceipts>) {
  check(positive(v.revision) && known(FILL, v.fill) && amount(v.quantity, 1_000_000_000) && v.quantity !== '0' &&
    amount(v.paid_centavos, 1_000_000_000_000) && (v.reading_needs_check === undefined || typeof v.reading_needs_check === 'boolean'));
  // A previously stored document can be replaced or removed after review.
  // The attachment list governs current download eligibility.
  const document = attachments.findIndex(a => a.id === v.receipt_document_id &&
    (a.storage === 'STORED' || a.storage === 'REPLACED' || a.storage === 'DELETED' || a.storage === 'QUARANTINED')) + 1;
  check(v.receipt_document_id === undefined || document > 0);
  return { version: v.revision, quantity: v.quantity, paid: v.paid_centavos, fill: v.fill, document, checkReading: v.reading_needs_check === true };
}
type Values = ReturnType<typeof values>;
function equal(a: Values, b: Values) {
  return a.version === b.version && a.quantity === b.quantity && a.paid === b.paid && a.fill === b.fill && a.document === b.document;
}
// BR-FUEL-038. Totals are server aggregates over all authorized pages.
// A single fueling has smaller limits than a sum for the whole trip.
export function tripPurchases(raw: unknown) {
  check(Array.isArray(raw) && raw.length <= Object.keys(UNITS).length);
  const groups = raw.map(value => {
    const v = record(value);
    check(known(UNITS, v.product) && UNITS[v.product] === v.unit && positive(v.count) &&
      typeof v.quantity === 'string' && /^[1-9]\d{0,18}$/.test(v.quantity) &&
      typeof v.paid_centavos === 'string' && /^(0|[1-9]\d{0,18})$/.test(v.paid_centavos));
    return { product: v.product, unit: UNITS[v.product], quantity: v.quantity, paid_centavos: v.paid_centavos, count: v.count };
  });
  check(new Set(groups.map(v => v.product)).size === groups.length);
  return groups;
}

export function fuelRow(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.fueling_id) && isUuid(v.asset_id) && (v.reporting_day === '' || day(v.reporting_day)) && known(UNITS, v.product) &&
    typeof v.unit === 'string' && v.unit === UNITS[v.product] && amount(v.quantity, 1_000_000_000) && v.quantity !== '0' &&
    amount(v.paid_centavos, 1_000_000_000_000) && known(STATES, v.state) && v.state !== 'DRAFT' && positive(v.sequence) &&
    (v.amendment_pending === undefined || v.amendment_pending === false || v.amendment_pending === true && v.state === 'APPROVED'));
  // The fueling endpoint names the append-only sequence as the command revision.
  return { id: v.fueling_id, asset: v.asset_id, day: v.reporting_day, product: v.product, unit: v.unit, quantity: v.quantity, paid: v.paid_centavos,
    review: v.state, revision: v.sequence, waiting: v.amendment_pending === true };
}
// Servers before this field return no list; the suspicion still blocks approval.
function similar(raw: unknown, id: string, unit: string) {
  if (raw === undefined) return [];
  check(Array.isArray(raw) && raw.length <= 20);
  const pairs = raw.map(value => {
    const p = record(value);
    check(isUuid(p.fueling_id) && p.fueling_id !== id && positive(p.revision) && instant(p.occurred_at) && known(STATES, p.state) && p.state !== 'DRAFT' &&
      amount(p.quantity, 1_000_000_000) && p.quantity !== '0' && amount(p.paid_centavos, 1_000_000_000_000) &&
      typeof p.decided === 'boolean' && (p.decided ? validReason(p.reason) : p.reason === ''));
    return { id: p.fueling_id, version: p.revision, at: p.occurred_at, quantity: p.quantity, unit, paid: p.paid_centavos, review: p.state,
      decided: p.decided, reason: p.reason };
  });
  check(new Set(pairs.map(p => p.id)).size === pairs.length);
  return pairs;
}
// The proposed corrections, the last one first. Only the first may be open.
function proposals(raw: unknown, item: Item) {
  if (raw === undefined) return [];
  check(Array.isArray(raw));
  const list = raw.map((value, i) => {
    const a = record(value), open = a.state === 'PENDING';
    check(isUuid(a.amendment_id) && known(AMENDMENT, a.state) && positive(a.sequence) && a.sequence <= item.revision && (!open || i === 0 && a.sequence === item.revision && item.review === 'APPROVED') &&
      amount(a.quantity, 1_000_000_000) && a.quantity !== '0' && amount(a.paid_centavos, 1_000_000_000_000) && known(FILL, a.fill) && validReason(a.reason) && instant(a.recorded_at) &&
      typeof a.mine === 'boolean' && validReason(a.decision_reason, a.state === 'REFUSED') && (open ? a.decided_at === undefined : instant(a.decided_at)) && Array.isArray(a.warnings));
    const warnings = a.warnings.map(code => { check(open && known(AMENDMENT_WARNING, code)); return code; }), alike = similar(a.similar, item.id, item.unit);
    check(new Set(warnings).size === warnings.length && warnings.includes('SIMILAR_FUELING') === alike.length > 0);
    return { id: a.amendment_id, state: a.state, quantity: a.quantity, paid: a.paid_centavos, fill: a.fill, reason: a.reason, at: a.recorded_at, mine: a.mine,
      decision: a.decision_reason, decidedAt: open ? '' : a.decided_at as string, warnings, similar: alike, approvals: parseApprovals(a.approvals, open ? 'SUBMITTED' : 'APPROVED', AMENDMENT_WARNING) };
  });
  check(new Set(list.map(a => a.id)).size === list.length);
  return list;
}
export function parseFuel(raw: unknown, id: string) {
  const v = record(raw), item = fuelRow(v);
  check(item.id === id && typeof v.suspected_duplicate === 'boolean' && Array.isArray(v.history) && v.history.length === item.revision &&
    Array.isArray(v.warnings));
  const warnings = v.warnings.map(code => { check(known(WARNING, code)); return code; });
  check(new Set(warnings).size === warnings.length);
  const attachments = parseReceipts(v.attachments);
  // Pre-correction servers only expose one version, without values in history.
  const legacy = v.revision === undefined;
  if (legacy) check(v.fill === undefined && v.receipt_document_id === undefined && v.reading_needs_check === undefined);
  const latest: Values = legacy ? { version: 1, quantity: item.quantity, paid: item.paid, fill: 'UNKNOWN', document: 0, checkReading: false } : values(v, attachments);
  let previous: Values | null = null, state: keyof typeof STATES = 'DRAFT', version = 1;
  const history = v.history.map((value, i) => {
    const e = record(value);
    check(e.sequence === i + 1 && known(FUEL_STEP, e.kind) && instant(e.recorded_at) &&
      validReason(e.reason, e.kind === 'RETURN' || e.kind === 'REJECT' || e.kind === 'VOID') &&
      (e.kind === 'REJECT' || e.kind === 'VOID' ? typeof e.fuel_entered_tank === 'boolean' : e.fuel_entered_tank === null) &&
      typeof e.warning_notes === 'object' && e.warning_notes !== null && !Array.isArray(e.warning_notes));
    if (legacy) check(e.revision === undefined && e.fill === undefined && e.quantity === undefined && e.paid_centavos === undefined &&
      e.receipt_document_id === undefined && e.reading_needs_check === undefined && e.kind !== 'CANCEL' && e.kind !== 'RESUBMIT');
    const snapshot = legacy ? latest : values(e, attachments);
    if (e.kind === 'SUBMIT' || e.kind === 'RESUBMIT') {
      check(state === (e.kind === 'SUBMIT' ? 'DRAFT' : 'RETURNED') && e.reason === '');
      if (e.kind === 'RESUBMIT') version++;
      state = 'SUBMITTED';
    } else if (e.kind === 'AMEND') {
      // An approved correction is the next version; the receipt stays.
      check(previous && state === 'APPROVED' && snapshot.document === previous.document);
      version++;
    } else {
      check(previous && equal(previous, snapshot));
      if (e.kind === 'CANCEL') {
        check(state === 'SUBMITTED' || state === 'RETURNED');
        state = 'CANCELLED';
      } else if (e.kind === 'VOID') {
        check(state === 'APPROVED');
        state = 'VOIDED';
      } else {
        check(known(RESULT, e.kind) && (state === 'SUBMITTED' ? e.kind === 'OPEN' && e.reason === '' : state === 'IN_REVIEW' && e.kind !== 'OPEN'));
        state = RESULT[e.kind];
      }
    }
    check(snapshot.version === version && e.state === state);
    previous = snapshot;
    const notes: Record<string, string> = {};
    for (const [code, text] of Object.entries(record(e.warning_notes))) {
      check((e.kind === 'APPROVE' ? known(WARNING, code) : e.kind === 'AMEND' && known(AMENDMENT_WARNING, code)) && validReason(text));
      notes[code] = text;
    }
    return { ...snapshot, kind: e.kind, state, at: e.recorded_at, reason: e.reason, notes, tank: e.fuel_entered_tank as boolean | null };
  });
  const current = history.at(-1);
  check(current && current.state === item.review && equal(current, latest) && current.checkReading === latest.checkReading);
  check(v.linked_to_trip === undefined || typeof v.linked_to_trip === 'boolean');
  // Servers before this field return neither value.
  check((v.payer === undefined) === (v.payment_method === undefined) && (v.payer === undefined || known(PAYER, v.payer)) &&
    (v.payment_method === undefined || known(PAYMENT, v.payment_method)));
  // Servers before this field offer no void.
  check(v.voidable === undefined || typeof v.voidable === 'boolean' && (!v.voidable || item.review === 'APPROVED' && !item.waiting));
  check(v.tank_number === undefined || positive(v.tank_number) && v.tank_number <= 256);
  check(v.tank_reason === undefined || v.tank_number !== undefined && validReason(v.tank_reason, true));
  const tank = v.tank_number === undefined ? null : { number: v.tank_number as number, reason: (v.tank_reason ?? '') as string };
  const payment = known(PAYER, v.payer) && known(PAYMENT, v.payment_method) ? { payer: v.payer, method: v.payment_method } : null;
  const duplicates = similar(v.duplicates, id, item.unit);
  check(v.suspected_duplicate || duplicates.every(p => p.decided));
  // Servers before these fields know no corrections.
  check((v.amendments === undefined) === (v.amount_locked === undefined) && (v.amount_locked === undefined || typeof v.amount_locked === 'boolean'));
  const amendments = proposals(v.amendments, item);
  check(item.waiting === amendments.some(a => a.state === 'PENDING'));
  return { ...item, ...latest, tank, amendments, amendable: v.amendments !== undefined && v.voidable === true, amountLocked: v.amount_locked === true, approvals: parseApprovals(v.approvals, item.review, WARNING), place: place(v.place, v.place_linkable), voidable: v.voidable === true, duplicates, payment, linked: v.linked_to_trip === true, history, warnings, duplicate: v.suspected_duplicate, matches: parseMatches(v.receipt_matches, id), attachments };
}
// Servers before this field say nothing about the place.
function place(raw: unknown, linkable: unknown) {
  if (raw === undefined) { check(linkable === undefined); return null; }
  const v = record(raw);
  const revision = v.link_revision === 0 ? 0 : v.link_revision;
  check(typeof v.typed_name === 'string' && v.typed_name.length <= 8192 && typeof linkable === 'boolean' && (revision === 0 || positive(revision)) &&
    (v.supplier_id === undefined ? v.supplier_name === undefined : revision !== 0 && isUuid(v.supplier_id) && typeof v.supplier_name === 'string' && v.supplier_name !== '' && v.supplier_name.length <= 240));
  return { typed: v.typed_name, revision, supplier: typeof v.supplier_id === 'string' ? v.supplier_id : '',
    name: typeof v.supplier_name === 'string' ? v.supplier_name : '', linkable };
}
export type Fuel = ReturnType<typeof parseFuel>;
type Item = ReturnType<typeof fuelRow>;

export class FuelReviews extends ReceiptQueue<Item, Fuel> {
  protected readonly permission = 'fuel.fueling.review';
  protected readonly resource = 'fuelings';
  protected parseRow = fuelRow;
  protected parseDetail = parseFuel;
  // The names are read only when the person asks to choose one.
  suppliers: SupplierName[] | null = null;
  clear(): void { this.suppliers = null; super.clear(); }
  get linkable(): boolean { return this.state.detail?.place?.linkable === true && may(this.state.authority, 'fleet.asset.read'); }
  async chooseSupplier(): Promise<void> {
    if (this.locked || !this.linkable) return;
    await this.run(async (org, signal) => {
      const names = (await supplierNames(this.api, org, signal)).filter(v => !v.archived);
      if (signal.aborted) return;
      const other = (v: SupplierName) => Number(!v.kinds.includes('STATION'));
      this.suppliers = names.sort((a, b) => other(a) - other(b));
      this.show({ phase: 'ready', message: names.length ? '' : 'Nenhum fornecedor em uso. Cadastre um na seção de fornecedores.' });
    });
  }
  async linkPlace(supplier: string): Promise<void> {
    const { detail } = this.state, at = detail?.place;
    if (this.locked || !this.linkable || !at || supplier === at.supplier) return;
    if (supplier && !this.suppliers?.some(v => v.id === supplier)) return;
    await this.send('place/link', { link_revision: at.revision, supplier_id: supplier }, ack => ack.fueling_id === detail.id && ack.link_revision === at.revision + 1,
      supplier ? 'Local ligado ao fornecedor.' : 'Ligação removida. O histórico continua guardado.');
  }
  protected refresh(item: Item, detail: Fuel): Item {
    return { ...super.refresh(item, detail), quantity: detail.quantity, paid: detail.paid, waiting: detail.waiting };
  }
  // An approved fueling waits again while a correction is open (B-BR-EMP-765).
  protected relevant(item: Item): boolean { return pending(item.review) || item.waiting; }
  async decide(decision: keyof typeof RESULT, reason: string, notes: Record<string, string> = {}, tank?: boolean): Promise<void> {
    const { detail } = this.state;
    if (this.locked || !detail?.day || !known(RESULT, decision) || (decision === 'OPEN' ? detail.review !== 'SUBMITTED' : detail.review !== 'IN_REVIEW')) return;
    if (!validReason(reason, decision === 'RETURN' || decision === 'REJECT') || decision === 'OPEN' && reason !== '') {
      this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return;
    }
    const fields: Record<string, unknown> = { decision, reason };
    if (decision === 'REJECT') {
      if (typeof tank !== 'boolean') { this.show({ message: 'Informe se o combustível entrou no tanque.' }); return; }
      fields.fuel_entered_tank = tank;
    }
    if (decision === 'APPROVE') {
      if (detail.duplicate) { this.show({ message: 'Decida sobre os abastecimentos parecidos antes de aprovar.' }); return; }
      if (detail.warnings.some(code => !validReason(notes[code]))) {
        this.show({ message: 'Justifique cada alerta em uma linha de até 280 caracteres.' }); return;
      }
      fields.warning_notes = Object.fromEntries(detail.warnings.map(code => [code, notes[code]]));
    }
    await this.send('review/decide', fields, ack => ack.sequence === detail.revision + 1 && ack.state === RESULT[decision] || decision === 'APPROVE' && partialAck(ack, detail.revision),
      decision === 'OPEN' ? 'Análise iniciada. Confira os dados antes de decidir.' : decided);
  }
  // B-BR-EMP-651. Keeps both records; each one is still reviewed on its own.
  async keepBoth(other: string, reason: string): Promise<void> {
    const { detail } = this.state, pair = detail?.duplicates.find(p => p.id === other && !p.decided);
    if (this.locked || !detail || !pair) return;
    if (!validReason(reason)) { this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return; }
    await this.send('review/keep-both', { other_fueling_id: other, other_revision: pair.version, reason },
      ack => ack.sequence === detail.revision && ack.state === detail.review, 'Os dois abastecimentos foram mantidos como válidos.');
  }
  // B-BR-EMP-653. The record stays in the history and leaves every total.
  async voidApproved(reason: string, tank?: boolean): Promise<void> {
    const { detail } = this.state;
    if (this.locked || !detail?.voidable) return;
    if (!validReason(reason)) { this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return; }
    if (typeof tank !== 'boolean') { this.show({ message: 'Informe se o combustível entrou no tanque.' }); return; }
    await this.send('void', { reason, fuel_entered_tank: tank }, ack => ack.sequence === detail.revision + 1 && ack.state === 'VOIDED',
      'Abastecimento anulado. Ele saiu dos custos e continua no histórico.');
  }
  // B-BR-EMP-760. The approved values stay in effect until another person agrees.
  async proposeAmendment(quantity: string, paid: string, fill: string, reason: string): Promise<void> {
    const { detail } = this.state;
    if (this.locked || !detail?.amendable) return;
    const volume = thousandth(quantity), value = cents(paid);
    if (!volume || !value) { this.show({ message: 'Informe a quantidade com até três casas decimais e o valor com até duas.' }); return; }
    if (!known(FILL, fill)) { this.show({ message: 'Informe como ficou o tanque.' }); return; }
    if (detail.amountLocked && value !== detail.paid) { this.show({ message: 'O valor pago já foi conferido com a fatura do cartão e não pode mudar.' }); return; }
    if (volume === detail.quantity && value === detail.paid && fill === detail.fill) { this.show({ message: 'Mude a quantidade, o valor ou o tanque para propor uma correção.' }); return; }
    if (!validReason(reason)) { this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return; }
    await this.send('amendments/propose', { quantity: volume, paid_centavos: value, fill, reason }, ack => isUuid(ack.amendment_id) && kept(ack, detail.revision, 'PENDING'),
      'Correção proposta. Os valores aprovados continuam valendo até outra pessoa decidir.');
  }
  // B-BR-EMP-762. The proposal is named, so a newer one is never decided by mistake.
  async decideAmendment(decision: 'APPROVE' | 'REFUSE', reason: string, notes: Record<string, string> = {}): Promise<void> {
    const { detail } = this.state, open = detail?.amendments.find(a => a.state === 'PENDING'), approve = decision === 'APPROVE';
    if (this.locked || !detail || !open || open.mine) return;
    if (!validReason(reason, !approve)) { this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return; }
    if (approve && open.warnings.some(code => !validReason(notes[code]))) { this.show({ message: 'Justifique cada alerta em uma linha de até 280 caracteres.' }); return; }
    await this.send('amendments/decide', { amendment_id: open.id, decision, reason, ...(approve && { warning_notes: Object.fromEntries(open.warnings.map(code => [code, notes[code]])) }) },
      ack => ack.amendment_id === open.id && (!approve ? kept(ack, detail.revision, 'REFUSED') : kept(ack, detail.revision + 1, 'APPROVED') ||
        kept(ack, detail.revision, 'PENDING') && (ack.approval_step === 1 || ack.approval_step === 2)),
      ack => !approve ? 'Correção recusada. Os valores aprovados continuam valendo.' : ack.approval_step ? decided(ack) : 'Correção aprovada. Os custos e indicadores usam os novos valores.');
  }
  async withdrawAmendment(): Promise<void> {
    const { detail } = this.state, open = detail?.amendments.find(a => a.state === 'PENDING');
    if (this.locked || !detail || !open?.mine) return;
    await this.send('amendments/withdraw', { amendment_id: open.id }, ack => ack.amendment_id === open.id && kept(ack, detail.revision, 'WITHDRAWN'),
      'Proposta retirada. Os valores aprovados continuam valendo.');
  }
}
const kept = (ack: Record<string, unknown>, sequence: number, state: keyof typeof AMENDMENT): boolean => ack.sequence === sequence && ack.state === 'APPROVED' && ack.amendment_state === state;
function thousandth(text: string): string | null {
  try {
    const value = thousandths(text);
    return amount(value, 1_000_000_000) && value !== '0' ? value : null;
  } catch { return null; }
}
