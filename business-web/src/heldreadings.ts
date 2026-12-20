import { type CompanyTransport } from './api.js';
import { KINDS, MeterSession, readingData } from './meters.js';
import { isDataMode, type Authority, isUuid, record, validOrganization } from './model.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';

export const HELD = { OPEN: 'Aguardando decisão', EXPIRED_UNRESOLVED: 'Prazo vencido, sem decisão', RESOLVED_ACCEPTED: 'Aceita', RESOLVED_REFUSED: 'Recusada' };
// The deadline escalates an item and never closes it: it can be resolved late.
export const undecided = (state: keyof typeof HELD): boolean => state === 'OPEN' || state === 'EXPIRED_UNRESOLVED';
export const CAUSES = { PERMISSION_CHANGED: 'Mudança de permissão', ASSET_UNAVAILABLE: 'Veículo indisponível',
  ACCESS_ENDED_BEFORE_RECEIPT: 'Vínculo encerrado antes do recebimento', ORG_SUSPENDED_GRACE: 'Empresa suspensa', PLAN_CHANGED: 'Mudança de plano' };
const route = 'sync/reviews/meter-readings/';
type Key = { id: string; operation: string; digest: string };
export function resolution(raw: unknown, key: Key) {
  const v = record(raw);
  check(v.schema_version === 1 && v.review_item_id === key.id && v.operation_id === key.operation && v.payload_digest === key.digest &&
    v.review_revision === 2 && isUuid(v.resolution_id) && instant(v.resolved_at) && validReason(v.reason, v.outcome === 'REFUSED') &&
    (v.outcome === 'ACCEPTED' ? positive(v.entity_revision) : v.outcome === 'REFUSED' && v.entity_revision === null));
  return { id: v.resolution_id, outcome: v.outcome, reason: v.reason, at: v.resolved_at };
}
export function parseHeld(raw: unknown, authority: Authority) {
  const v = record(raw), fact = record(v.fact);
  check(isUuid(v.review_item_id) && isUuid(v.operation_id) && fact.operation_id === v.operation_id &&
    typeof v.payload_digest === 'string' && /^sha256:[a-f0-9]{64}$/.test(v.payload_digest) &&
    isUuid(v.author_membership_id) && isUuid(v.author_account_id) && isUuid(v.author_employee_id) && isUuid(v.enrollment_id) &&
    instant(v.received_at) && instant(v.expires_at) && Date.parse(v.received_at) < Date.parse(v.expires_at) &&
    known(HELD, v.state) && known(CAUSES, v.code) && known(KINDS, fact.kind) && isUuid(fact.asset_id) && isUuid(fact.meter_id) &&
    isUuid(fact.segment_id) && isUuid(fact.reading_id) && fact.origin === 'STANDALONE' && fact.method === 'TYPED');
  const key = { id: v.review_item_id, operation: v.operation_id, digest: v.payload_digest };
  const answer = v.resolution === null ? null : resolution(v.resolution, key);
  check(answer ? v.revision === 2 && v.state === 'RESOLVED_' + answer.outcome && Date.parse(answer.at) >= Date.parse(v.received_at) :
    v.revision === 1 && (v.state === 'OPEN' || v.state === 'EXPIRED_UNRESOLVED'));
  // The server also checks employee merges. Do not retain account or enrollment identifiers.
  return { ...key, ...readingData(fact, fact.kind), asset: fact.asset_id, meter: fact.meter_id, kind: fact.kind, author: v.author_membership_id,
    own: v.author_account_id === authority.accountId || v.author_membership_id === authority.organization.membershipId, state: v.state,
    received: v.received_at, expires: v.expires_at, resolution: answer, revision: answer ? 2 : 1, code: v.code };
}
type Held = ReturnType<typeof parseHeld>;
interface View {
  authority: Authority | null; phase: 'closed' | 'idle' | 'loading' | 'failed' | 'ready'; items: Held[]; cursor: string; filter: string;
  detail: Held | null; message: string;
}
export class HeldReadings extends MeterSession<View> {
  constructor(api: CompanyTransport, draw: () => void, lost: (message: string) => void) {
    super(api, draw, lost, () => ({ phase: 'closed', authority: null, items: [], cursor: '', filter: 'OPEN', detail: null, message: '' }));
  }
  select(authority?: Authority) {
    this.clear();
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization) && authority.permissions?.includes('meter.reading.correct')) {
      this.show({ authority, phase: 'idle' });
    }
  }
  async list(filter = 'OPEN', next = false) {
    const { authority, cursor } = this.state;
    if (this.locked || !authority || filter && !known(HELD, filter) || next && (!cursor || filter !== this.state.filter)) return;
    this.show({ detail: null, items: [], filter, cursor: '' });
    await this.run(async (org, signal) => {
      const result = await this.api.privatePost('/v1/orgs/' + org + '/' + route + 'list',
        { limit: 20, ...(filter && { state: filter }), ...(next && { cursor }) }, signal);
      if (signal.aborted) return;
      check(Array.isArray(result.items) && result.items.length <= 20 && typeof result.next_cursor === 'string' &&
        result.next_cursor.length <= 8192 && (!next || result.next_cursor !== cursor));
      const items = result.items.map(item => parseHeld(item, authority));
      check(new Set(items.map(i => i.id)).size === items.length && (!filter || items.every(i => i.state === filter)));
      this.show({ items, cursor: result.next_cursor, phase: 'ready', message: items.length ? '' : 'Nenhuma leitura neste filtro.' });
    });
  }
  async open(id: string, message = '') {
    const { authority, items, filter } = this.state;
    const item = items.find(i => i.id === id) ?? (this.state.detail?.id === id ? this.state.detail : null);
    if (this.locked || !item || !authority) return;
    this.show({ detail: null });
    await this.run(async (org, signal) => {
      const raw = await this.api.privatePost('/v1/orgs/' + org + '/' + route + id + '/read', {}, signal);
      if (signal.aborted) return;
      const detail = parseHeld(raw, authority);
      check(detail.id === id && detail.operation === item.operation && detail.digest === item.digest &&
        detail.asset === item.asset && detail.meter === item.meter && detail.author === item.author &&
        detail.kind === item.kind && detail.value === item.value && detail.at === item.at);
      const rows = items.map(i => i.id === id ? detail : i).filter(i => !filter || i.state === filter);
      this.show({ detail, phase: 'ready', items: rows, message });
    });
  }
  async resolve(decision: 'ACCEPT' | 'REFUSE', reason: string) {
    const item = this.state.detail;
    if (this.locked || !item || !undecided(item.state) || item.own || decision !== 'ACCEPT' && decision !== 'REFUSE') return;
    if (!validReason(reason, decision === 'REFUSE')) { this.show({ message: 'Confira o motivo. Para recusar, informe até 280 caracteres.' }); return; }
    await this.write(route + item.id + '/resolve', { revision: item.revision, decision, reason }, (raw, operation) => {
      const answer = resolution(raw.resolution, item);
      check(isDataMode(raw.data_mode) && answer.id === operation && answer.reason === reason &&
        answer.outcome === (decision === 'ACCEPT' ? 'ACCEPTED' : 'REFUSED'));
      return decision === 'ACCEPT' ? 'Leitura aceita pelo servidor. Atualize o histórico do medidor.' : 'Recusa registrada pelo servidor.';
    }, message => this.open(item.id, message));
  }
}
