import { ApiError, type CompanyTransport, type ContentTransport } from './api.js';
import { CheckPanelApi, type ContentFile } from './checks.js';
import { isUuid, record } from './model.js';
import { check, day, instant, known, positive, RESULT, REVIEW, ReviewQueue, STEP, validReason, type QueueState } from './reviewqueue.js';

export const WARNING = {
  ARITHMETIC_MISMATCH: 'O total informado diverge do cálculo pela quantidade e pelo preço unitário',
  PRODUCT_NOT_ACCEPTED: 'O produto não consta entre os aceitos pelo veículo',
};
export const STORAGE = { UPLOADING: 'Envio em andamento', RECEIVED: 'Em verificação', STORED: 'Armazenado', QUARANTINED: 'Retido para verificação',
  FAILED: 'Falha no envio', REPLACED: 'Substituído', DELETED: 'Excluído' };
const UNITS = { DIESEL_S10: 'L', DIESEL_S500: 'L', ETHANOL: 'L', GASOLINE_REGULAR: 'L', GASOLINE_ADDITIVED: 'L', GASOLINE_PREMIUM_GRADE: 'L',
  ARLA_32: 'L', CNG: 'M3', ELECTRICITY: 'KWH' };
const amount = (v: unknown, max: number): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v) && Number(v) <= max;
function row(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.fueling_id) && isUuid(v.asset_id) && (v.reporting_day === '' || day(v.reporting_day)) && known(UNITS, v.product) &&
    typeof v.unit === 'string' && v.unit === UNITS[v.product] && amount(v.quantity, 1_000_000_000) && v.quantity !== '0' &&
    amount(v.paid_centavos, 1_000_000_000_000) && known(REVIEW, v.state) && v.state !== 'DRAFT' && positive(v.sequence));
  // The fueling endpoint names the append-only sequence as the command revision.
  return { id: v.fueling_id, asset: v.asset_id, day: v.reporting_day, product: v.product, unit: v.unit, quantity: v.quantity, paid: v.paid_centavos,
    review: v.state, revision: v.sequence };
}
export function parseFuel(raw: unknown, id: string) {
  const v = record(raw), item = row(v);
  check(item.id === id && typeof v.suspected_duplicate === 'boolean' && Array.isArray(v.history) && v.history.length === item.revision &&
    Array.isArray(v.warnings) && Array.isArray(v.attachments));
  const warnings = v.warnings.map(code => { check(known(WARNING, code)); return code; });
  check(new Set(warnings).size === warnings.length);
  const attachments = v.attachments.map(value => {
    const a = record(value);
    check(isUuid(a.document_id) && known(STORAGE, a.storage_state));
    return { id: a.document_id, storage: a.storage_state };
  });
  check(new Set(attachments.map(a => a.id)).size === attachments.length);
  const history = v.history.map((value, i) => {
    const e = record(value);
    check(e.sequence === i + 1 && known(STEP, e.kind) && (i === 0 ? e.kind === 'SUBMIT' : i === 1 ? e.kind === 'OPEN' :
      i === 2 && known(RESULT, e.kind) && e.kind !== 'OPEN') && e.state === (known(RESULT, e.kind) ? RESULT[e.kind] : 'SUBMITTED') &&
      instant(e.recorded_at) && validReason(e.reason, e.kind === 'RETURN' || e.kind === 'REJECT') &&
      (e.kind === 'REJECT' ? typeof e.fuel_entered_tank === 'boolean' : e.fuel_entered_tank === null) &&
      typeof e.warning_notes === 'object' && e.warning_notes !== null && !Array.isArray(e.warning_notes));
    const notes: Record<string, string> = {};
    for (const [code, text] of Object.entries(record(e.warning_notes))) {
      check(e.kind === 'APPROVE' && known(WARNING, code) && validReason(text));
      notes[code] = text;
    }
    return { kind: e.kind, state: e.state, at: e.recorded_at, reason: e.reason, notes, tank: e.fuel_entered_tank as boolean | null };
  });
  check(history.at(-1)?.state === item.review);
  return { ...item, history, warnings, duplicate: v.suspected_duplicate, attachments };
}
export type Fuel = ReturnType<typeof parseFuel>;
type Item = ReturnType<typeof row>;

export class FuelReviews extends ReviewQueue<Item, Fuel> {
  protected readonly permission = 'fuel.fueling.review';
  protected readonly resource = 'fuelings';
  protected parseRow = row;
  protected parseDetail = parseFuel;
  private readonly documents: CheckPanelApi;
  constructor(api: CompanyTransport & ContentTransport, render: (state: QueueState<Item, Fuel>) => void, sessionLost: (message: string) => void) {
    super(api, render, sessionLost);
    this.documents = new CheckPanelApi(api);
  }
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
      if (detail.duplicate) { this.show({ message: 'Verifique a possível duplicidade antes de aprovar.' }); return; }
      if (detail.warnings.some(code => !validReason(notes[code]))) {
        this.show({ message: 'Justifique cada alerta em uma linha de até 280 caracteres.' }); return;
      }
      fields.warning_notes = Object.fromEntries(detail.warnings.map(code => [code, notes[code]]));
    }
    await this.send('review/decide', fields, ack => ack.sequence === detail.revision + 1 && ack.state === RESULT[decision],
      decision === 'OPEN' ? 'Análise iniciada. Confira os dados antes de decidir.' : 'Decisão registrada no servidor.');
  }
  canDownload(id: string): boolean {
    return this.state.authority?.permissions?.includes('doc.document.view_content') === true &&
      this.state.detail?.attachments.some(a => a.id === id && a.storage === 'STORED') === true;
  }
  async content(id: string): Promise<ContentFile | null> {
    if (this.locked || !this.canDownload(id)) return null;
    let file: ContentFile | null = null;
    await this.run(async (org, signal) => {
      try {
        const result = await this.documents.content(org, id, signal);
        if (signal.aborted || !this.canDownload(id)) return;
        file = result;
        this.show({ phase: 'ready', message: 'Acesso ao comprovante registrado no servidor.' });
      } catch (error) {
        if (signal.aborted) return;
        if (error instanceof ApiError && ['denied', 'fresh', 'unauthenticated'].includes(error.kind)) throw error;
        // Content is never queued for retry. Each new download needs a fresh action.
        this.show({ phase: 'failed', message: 'Não foi possível baixar o comprovante. Solicite o download novamente.' });
      }
    });
    return file;
  }
}
