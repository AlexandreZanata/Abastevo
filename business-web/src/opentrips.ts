import { type ApiError, type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known, positive, validReason } from './reviewqueue.js';

export const OPERATIONAL = { IN_PROGRESS: 'Em andamento', PAUSED: 'Pausada' };
const MEMBERSHIP = { ACTIVE: '', SUSPENDED: 'acesso suspenso', ENDED: 'acesso encerrado' };
const STALE = 30 * 60 * 60 * 1000, CLOSE = 'trip.trip.close_for_other';
const label = (v: unknown, limit: number): v is string => typeof v === 'string' && [...v].length <= limit;

function trip(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.trip_id) && isUuid(v.asset_id) && isUuid(v.author_membership_id) && isUuid(v.responsible_membership_id) && instant(v.started_at) &&
    day(v.reporting_day) && known(OPERATIONAL, v.operational_state) && positive(v.revision) && known(MEMBERSHIP, v.author_membership_state) &&
    label(v.asset_label, 400) && v.asset_label && label(v.responsible_name, 200));
  // Only the starter's membership state is known. After a handover it says
  // nothing about the person who drives now.
  const access = v.author_membership_id === v.responsible_membership_id ? MEMBERSHIP[v.author_membership_state] : '';
  return { id: v.trip_id, vehicle: v.asset_label, member: v.responsible_membership_id, driver: v.responsible_name || 'Motorista sem nome no cadastro',
    started: v.started_at, state: v.operational_state, revision: v.revision, access };
}
function receiver(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.membership_id) && label(v.display_name, 200) && label(v.registration_number, 64));
  return { id: v.membership_id, name: [v.display_name || 'Sem nome no cadastro', v.registration_number].filter(Boolean).join(' · ') };
}
export type Trip = ReturnType<typeof trip>;
interface State { trips: Trip[]; cursor: string; checked: number; trip: Trip | null; people: ReturnType<typeof receiver>[] | null; more: string }
const initial = (): State => ({ trips: [], cursor: '', checked: 0, trip: null, people: null, more: '' });

export class OpenTrips extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: OpenTrips['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [CLOSE], initial);
  }
  // JRN-07: a trip running for 30 hours deserves a check with the driver.
  late(item: Trip): boolean { return this.state.checked - Date.parse(item.started) > STALE; }
  own(item: Trip): boolean { return item.member === this.state.authority?.organization.membershipId; }
  protected refused(error: ApiError): string {
    if (error.code === 'SELF_APPROVAL') return 'Você participa desta viagem. Outra pessoa autorizada precisa registrar a mudança.';
    if (error.code === 'VALIDATION_FAILED') return 'A pessoa escolhida não pode receber esta viagem agora. Consulte a lista novamente.';
    return super.refused(error);
  }
  async #read(base: string, signal: AbortSignal, cursor = ''): Promise<Partial<State>> {
    const raw = await this.api.privatePost(base + 'trips/open/list', { limit: 20, ...(cursor && { cursor }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && label(raw.next_cursor, 8192) &&
      (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const trips = [...(cursor ? this.state.trips : []), ...raw.items.map(trip)];
    check(new Set(trips.map(item => item.id)).size === trips.length);
    return { trips, cursor: raw.next_cursor, checked: Date.now(), trip: null, people: null, more: '' };
  }
  async list(append = false) {
    const { cursor } = this.state;
    if (this.locked || append && !cursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, signal, append ? cursor : '');
      return { ...page, message: page.trips!.length ? 'Viagens consultadas. Da mais antiga para a mais recente.' : 'Nenhuma viagem em andamento.' };
    });
  }
  open(id: string) {
    const item = this.state.trips.find(v => v.id === id);
    if (this.locked || !item) return;
    Object.assign(this.state, { trip: item, people: null, more: '' });
    this.message(this.own(item) ? 'Você é responsável por esta viagem. Encerre-a no aplicativo ou peça a outra pessoa autorizada.' : '');
  }
  // Some pages may hold only people who cannot drive this vehicle now.
  async receivers(append = false) {
    const { trip: item, people, more } = this.state;
    if (this.locked || !item || this.own(item) || append && !more) return;
    await this.run(async (base, signal) => {
      const found = append ? [...people ?? []] : [];
      let cursor = append ? more : '';
      for (let page = 0; page < 5; page++) {
        const raw = await this.api.privatePost(base + 'trips/' + item.id + '/handover/receivers/list', { limit: 50, ...(cursor && { cursor }) }, signal);
        check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 50 && label(raw.next_cursor, 8192) &&
          (!raw.next_cursor || raw.next_cursor !== cursor));
        found.push(...raw.items.map(receiver)); cursor = raw.next_cursor;
        if (!cursor || raw.items.length) break;
      }
      check(new Set(found.map(v => v.id)).size === found.length);
      return { people: found, more: cursor, message: found.length ? 'Escolha quem recebe a viagem.' :
        'Ninguém pode receber esta viagem agora. Atribua o veículo a outro motorista com acesso ativo.' };
    });
  }
  async #command(tail: 'close' | 'handover', fields: object, valid: (ack: Record<string, unknown>) => boolean, done: string) {
    const { trip: item } = this.state;
    if (this.locked || !this.active || !item || this.own(item)) return;
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), revision: item.revision, ...fields };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'trips/' + item.id + '/' + tail, body, signal);
      check(isDataMode(ack.data_mode) && ack.trip_id === item.id && ack.revision === item.revision + 1 && typeof ack.replayed === 'boolean' && valid(ack));
      received(); check(!signal.aborted);
      return { ...await this.#read(base, signal), message: done };
    }, true);
  }
  async close(reason: string, missing: string) {
    if (!validReason(reason) || !validReason(missing)) { this.message('Informe os dois motivos, com até 280 caracteres cada.'); return; }
    await this.#command('close', { reason, missing_reading_reason: missing }, ack => ack.operational_state === 'COMPLETED' && ack.final_reading === null,
      'Viagem encerrada sem leitura final. A distância não foi medida.');
  }
  async handOver(member: string, reason: string) {
    if (!this.state.people?.some(v => v.id === member) || !validReason(reason)) { this.message('Escolha quem recebe a viagem e informe o motivo, com até 280 caracteres.'); return; }
    await this.#command('handover', { receiver_membership_id: member, reason }, ack => record(ack.handover).to_membership_id === member,
      'Responsável alterado. A pessoa verá a viagem no aplicativo na próxima sincronização.');
  }
}
