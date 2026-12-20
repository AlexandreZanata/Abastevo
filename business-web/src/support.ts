import { type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, known } from './reviewqueue.js';

export const STATUS = { REQUESTED: 'Aguardando decisão', APPROVED: 'Autorizado', ACTIVE: 'Consultado pelo suporte',
  DENIED: 'Recusado', ENDED: 'Encerrado pela empresa', EXPIRED: 'Prazo encerrado' };
export const ACTION = { APPROVE: 'Autorizar consulta', DENY: 'Recusar pedido', END: 'Encerrar acesso' };
type Decision = keyof typeof ACTION;
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const instant = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?Z$/.test(v) && Number.isFinite(Date.parse(v));

function session(raw: unknown) {
  const v = record(raw), state = v.state;
  check(isUuid(v.request_id) && instant(v.expires_at) && known(STATUS, state) && count(v.views) && count(v.revision));
  const pending = state === 'REQUESTED' || state === 'EXPIRED' && v.revision === 1;
  const granted = !pending && state !== 'DENIED';
  check(v.revision === (pending ? 1 : state === 'ENDED' ? 3 : 2) &&
    (granted ? isUuid(v.batch_id) : v.batch_id === undefined) &&
    (state === 'ACTIVE' ? v.views > 0 : (state === 'EXPIRED' || state === 'ENDED') && granted || v.views === 0));
  return { id: v.request_id, revision: v.revision, state, views: v.views, expires: v.expires_at, batch: isUuid(v.batch_id) ? v.batch_id : '' };
}
function batch(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.batch_id) && count(v.total) && count(v.unmatched) && v.unmatched > 0 && v.total >= v.unmatched && instant(v.confirmed_at));
  return { id: v.batch_id, total: v.total, unmatched: v.unmatched, at: v.confirmed_at };
}
interface Page { items: ReturnType<typeof session>[]; batches: ReturnType<typeof batch>[] }
export class Support extends CompanyPanel<Page> {
  constructor(api: CompanyTransport, render: (state: Support['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, ['back.support.approve'], () => ({ items: [], batches: [] }));
  }
  async #read(base: string, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + 'support/list', {}, signal);
    check(isDataMode(raw.data_mode) && raw.category === 'FUEL_CARD_IMPORT' && raw.duration_minutes === 120 &&
      Array.isArray(raw.items) && Array.isArray(raw.batches) && raw.items.length <= 100 && raw.batches.length <= 100);
    const items = raw.items.map(session), batches = raw.batches.map(batch);
    check(new Set(items.map(i => i.id)).size === items.length && new Set(batches.map(i => i.id)).size === batches.length);
    return { items, batches };
  }
  async list() {
    if (this.locked || !this.active) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, signal);
      return { ...page, message: page.items.length ? 'Pedidos atualizados.' : 'Nenhum pedido de suporte.' };
    });
  }
  async decide(id: string, decision: Decision, operation: string, batch?: string) {
    const current = this.state.items.find(i => i.id === id);
    if (!current || this.locked || !this.active || !known(ACTION, decision) || !isUuid(operation) ||
      (decision === 'END' ? !['APPROVED', 'ACTIVE'].includes(current.state) : current.state !== 'REQUESTED') ||
      (decision === 'APPROVE' ? !this.state.batches.some(b => b.id === batch) : batch !== undefined)) return;
    const body = { schema_version: 1, operation_id: operation, request_id: id, decision, revision: current.revision, ...(batch && { batch_id: batch }) };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'support/decide', body, signal);
      check(isDataMode(ack.data_mode) && ack.request_id === id && ack.decision === decision &&
        ack.revision === current.revision + 1 && typeof ack.replayed === 'boolean');
      received();
      return { ...await this.#read(base, signal), message: 'Decisão registrada. Confira o estado atual do pedido.' };
    }, true);
  }
}
