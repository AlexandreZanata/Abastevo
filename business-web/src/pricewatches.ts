import { ApiError, type CompanyTransport } from './api.js';
import { DataApi, type Dataset } from './data.js';
import { FUELS } from './exports.js';
import { isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check } from './reviewqueue.js';

// B-BR-EMP-841 (EMP-DATA-005): one member follows one approved series and fuel.
// The server compares the official periods once a day and sends the notice.
const ROOT = 'data/watchlists/', MANAGE = 'data.key.manage', PAGES = 10;
export interface Watch { id: string; dataset: string; fuel: string; active: boolean }
export interface WatchChoice { dataset: string; fuel: string }
interface State { watches: Watch[] | null; datasets: Dataset[]; more: boolean }

const revision = (v: unknown): v is string => typeof v === 'string' && /^[1-9]\d{0,18}$/.test(v);
export function parseWatch(raw: unknown): Watch {
  const v = record(raw);
  check(isUuid(v.id) && typeof v.dataset === 'string' && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(v.dataset) && v.dataset.length <= 64 &&
    typeof v.fuel === 'string' && /^[A-Z][A-Z0-9_]{0,47}$/.test(v.fuel) && typeof v.active === 'boolean' &&
    revision(v.baseline_revision) && revision(v.last_observed_revision) && BigInt(v.last_observed_revision) >= BigInt(v.baseline_revision));
  return { id: v.id, dataset: v.dataset, fuel: v.fuel, active: v.active };
}

export class PriceWatches extends CompanyPanel<State> {
  readonly #data: DataApi;
  constructor(api: CompanyTransport, render: (state: PriceWatches['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], () => ({ watches: null, datasets: [], more: false }));
    this.#data = new DataApi(api);
  }
  protected override refused(error: ApiError): string {
    if (error.code === 'NOT_FOUND' && !this.state.watches) return 'O acompanhamento de séries não está disponível para esta empresa.';
    if (error.code === 'ENTITLEMENT_REQUIRED') return 'O plano atual da empresa não inclui os dados regionais.';
    if (error.code === 'NOT_FOUND') return 'Essa série não tem amostra oficial desse combustível no seu acesso atual. Escolha outro combustível.';
    if (error.code === 'CONFLICT') return 'Você já acompanha esse combustível nessa série, ou o acompanhamento mudou. Consulte de novo.';
    return super.refused(error);
  }
  protected override kept(error: ApiError): Partial<State> {
    const { watches, datasets, more } = this.state;
    return error.code === 'NOT_FOUND' || error.code === 'CONFLICT' ? { watches, datasets, more } : {};
  }
  // The series come from the same approved list that the Data section shows.
  async #read(org: string, base: string, signal: AbortSignal): Promise<State> {
    const watches: Watch[] = [], datasets: Dataset[] = [];
    let cursor = '', page = 0;
    do {
      const view = await this.api.privatePost(base + ROOT + 'list', { limit: 100, ...(cursor && { cursor }) }, signal);
      check(Array.isArray(view.watchlists) && view.watchlists.length <= 100 && typeof view.next_cursor === 'string' && view.next_cursor.length <= 2048);
      watches.push(...(view.watchlists as unknown[]).map(parseWatch).filter(w => w.active));
      cursor = view.next_cursor as string;
    } while (cursor && ++page < PAGES);
    const more = cursor !== '';
    if (this.has('data.usage.read')) {
      cursor = ''; page = 0;
      do {
        const usage = await this.#data.usage(org, cursor, signal);
        if (usage.enabled) datasets.push(...usage.datasets);
        cursor = usage.cursor;
      } while (cursor && ++page < PAGES);
    }
    return { watches, datasets, more };
  }
  async load() {
    if (this.locked) return;
    const org = this.state.authority!.organization.id;
    await this.run(async (base, signal) => {
      const read = await this.#read(org, base, signal);
      return { ...read, message: read.watches!.length ? 'Séries acompanhadas consultadas.' : 'Você ainda não acompanha nenhuma série.' };
    });
  }
  async #change(path: string, body: object, id: string, active: boolean, message: string) {
    const org = this.state.authority!.organization.id;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + path, body, signal);
      const watch = parseWatch(ack.watchlist);
      check(typeof ack.replayed === 'boolean' && watch.id === id && watch.active === active);
      received(); check(!signal.aborted);
      return { ...await this.#read(org, base, signal), message };
    }, true);
  }
  async follow(choice: WatchChoice, operation: string) {
    const { watches, datasets } = this.state, series = datasets.find(d => d.key === choice.dataset);
    if (this.locked || !this.active || !watches || !isUuid(operation)) return;
    if (!series || !Object.hasOwn(FUELS, choice.fuel)) { this.message('Escolha uma série e um combustível.'); return; }
    if (watches.some(w => w.dataset === choice.dataset && w.fuel === choice.fuel)) { this.message('Você já acompanha esse combustível nessa série.'); return; }
    await this.#change('create', { schema_version: 1, operation_id: operation, dataset: series.key, fuel: choice.fuel, baseline_revision: series.revision },
      operation, true, 'Acompanhamento criado. Quando o preço médio oficial mudar, o aviso chega em “Avisos”.');
  }
  async stop(id: string, operation: string) {
    if (this.locked || !this.active || !this.state.watches?.some(w => w.id === id) || !isUuid(operation)) return;
    await this.#change(id + '/disable', { schema_version: 1, operation_id: operation }, id, false, 'Você deixou de acompanhar essa série.');
  }
}
