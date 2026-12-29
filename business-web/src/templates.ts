import { ApiError, type CompanyTransport } from './api.js';
import { FleetApi } from './fleet.js';
import { isDataMode, type Authority, isUuid, record, may, validOrganization } from './model.js';
import { check, instant, known, positive } from './reviewqueue.js';

export const CONTEXTS = { DEPARTURE: 'Saída', RETURN: 'Retorno', AD_HOC: 'Avulso' };
export const TARGETS = { ORGANIZATION: 'Toda a empresa', ASSETS: 'Veículos e equipamentos selecionados', CATEGORIES: 'Categorias selecionadas' };
export const MODES = { BLOCK: 'Bloquear', WARN: 'Alertar' };
export const MATCHES = { ASSET: 'Veículo ou equipamento', CATEGORY: 'Categoria', ORGANIZATION: 'Padrão da empresa', NONE: 'Sem modelo aplicável' };
export const STATES = { ACTIVE: 'Ativo', ARCHIVED: 'Arquivado' };
type Json = Record<string, unknown>;
type Action = 'create' | 'publish' | 'policy' | 'archive';
const text = (v: unknown, max: number): v is string =>
  typeof v === 'string' && v.trim() !== '' && !/[\p{Cc}\p{Cs}]/u.test(v) && [...v].length <= max;

function parseItems(raw: unknown, positioned: boolean) {
  check(Array.isArray(raw) && raw.length > 0 && raw.length <= 40);
  return raw.map((value, i) => {
    const v = record(value);
    check((!positioned || v.position === i + 1) && text(v.label, 120) && typeof v.critical === 'boolean' &&
      typeof v.optional === 'boolean' && typeof v.photo_on_not_ok === 'boolean' && !(v.optional && v.critical));
    return { label: v.label, critical: v.critical, optional: v.optional, photo_on_not_ok: v.photo_on_not_ok };
  });
}
export type Item = ReturnType<typeof parseItems>[number];
export function definition(raw: unknown, positioned = false) {
  const v = record(raw);
  check(text(v.name, 80) && known(TARGETS, v.target_kind) && Array.isArray(v.target_ids) && v.target_ids.every(isUuid) &&
    new Set(v.target_ids).size === v.target_ids.length && (v.target_kind === 'ORGANIZATION' ? v.target_ids.length === 0 :
      v.target_ids.length >= 1 && v.target_ids.length <= 100));
  return { name: v.name, target_kind: v.target_kind, target_ids: [...v.target_ids].sort(), items: parseItems(v.items, positioned) };
}
export function policy(raw: unknown) {
  const v = record(raw);
  check(known(MODES, v.mode) && positive(v.validity_seconds) && v.validity_seconds >= 3600 && v.validity_seconds <= 259200);
  return { mode: v.mode, validity_seconds: v.validity_seconds };
}
function parsePolicy(raw: unknown) {
  const v = record(raw);
  check(positive(v.revision) && instant(v.effective_at));
  return { ...policy(raw), revision: v.revision, effective_at: v.effective_at };
}
function head(v: Json) {
  check(isUuid(v.template_id) && known(CONTEXTS, v.context) && known(STATES, v.state) && instant(v.created_at) && positive(v.revision) &&
    positive(v.version) && positive(v.policy_revision) && (v.state === 'ARCHIVED' ? instant(v.archived_at) : v.archived_at === undefined) &&
    v.revision === v.version + v.policy_revision - (v.state === 'ACTIVE' ? 1 : 0));
  return { id: v.template_id, context: v.context, state: v.state, revision: v.revision, version: v.version,
    policy_revision: v.policy_revision, archived: typeof v.archived_at === 'string' ? v.archived_at : '' };
}
function summary(value: unknown) {
  const v = record(value);
  check(text(v.name, 80) && known(TARGETS, v.target_kind));
  return { ...head(v), name: v.name, target_kind: v.target_kind };
}
export function parseTemplate(raw: Json, id: string, version?: number) {
  const current = head(raw), v = record(raw.selected_version), rule = parsePolicy(raw.policy);
  check(isDataMode(raw.data_mode) && current.id === id && positive(v.version) && v.version === (version ?? current.version) &&
    v.version <= current.version && instant(v.published_at) && rule.revision === current.policy_revision);
  return { ...current, policy: rule, selected_version: { ...definition(v, true), version: v.version, published_at: v.published_at } };
}
function applicable(v: Json, asset: string, context: keyof typeof CONTEXTS) {
  check(v.asset_id === asset && v.context === context && known(MATCHES, v.match) && isDataMode(v.data_mode) &&
    v.required === (v.match !== 'NONE') && instant(v.evaluated_at));
  const result = { asset, context, match: v.match, evaluated: v.evaluated_at };
  if (!v.required) {
    check(v.template == null && v.policy == null);
    return { ...result, required: false as const };
  }
  const t = record(v.template);
  check(isUuid(t.template_id) && text(t.name, 80) && positive(t.version) && instant(t.published_at) && t.target_ids === undefined);
  return { ...result, required: true as const, name: t.name, version: t.version, items: parseItems(t.items, true), policy: parsePolicy(v.policy) };
}
type Asset = { pinned?: boolean; id: string; name: string; category: string; categoryName: string; eligible: boolean };
interface View {
  phase: 'closed' | 'idle' | 'loading' | 'failed' | 'ready'; authority: Authority | null;
  items: ReturnType<typeof summary>[]; cursor: string; message: string; detail: ReturnType<typeof parseTemplate> | null;
  assets: Asset[]; nextAsset: string; directoryLoaded: boolean; match: ReturnType<typeof applicable> | null;
}
const initial = (): View => ({ phase: 'closed', authority: null, items: [], cursor: '', detail: null, message: '',
  assets: [], nextAsset: '', directoryLoaded: false, match: null });
type Work = (org: string, signal: AbortSignal) => Promise<void>;
export class Templates {
  state = initial();
  #scope = new AbortController();
  #retry: Work | null = null;
  #writing = false;
  constructor(private readonly api: CompanyTransport, private readonly draw: () => void, private readonly lost: (message: string) => void) {}
  get manage() { return this.state.authority?.permissions?.includes('check.template.manage') === true; }
  get readFleet() { return may(this.state.authority, 'fleet.asset.read'); }
  get locked() { return !this.state.authority || this.state.phase === 'loading' || this.#writing; }
  get retryable() { return this.#retry !== null; }
  get editable() {
    const d = this.state.detail;
    return this.manage && d?.state === 'ACTIVE' && d.version === d.selected_version.version;
  }
  #show(patch: Partial<View>) { this.state = { ...this.state, ...patch }; this.draw(); }
  clear() {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null; this.#writing = false;
    this.state = initial(); this.draw();
  }
  select(authority?: Authority) {
    this.clear();
    if (authority && validOrganization(authority.organization) && isUuid(authority.accountId) &&
        ['fleet.asset.read', 'check.template.manage'].some(p => may(authority, p))) this.#show({ authority, phase: 'idle' });
  }
  async retry() { if (this.#retry && this.state.phase === 'failed') await this.#run(this.#retry, this.#writing); }
  async #run(work: Work, write = false) {
    const { authority } = this.state;
    if (!authority || this.state.phase === 'loading') return;
    const signal = this.#scope.signal;
    this.#retry = null; this.#writing = write;
    this.#show({ phase: 'loading', message: '' });
    try { await work(authority.organization.id, signal); } catch (error) {
      if (signal.aborted) return;
      if (error instanceof ApiError) {
        if (['denied','unauthenticated','fresh'].includes(error.kind)) {
          this.clear(); this.lost('Seu acesso aos checklists precisa ser confirmado. Entre novamente.'); return;
        }
        if (['invalid','conflict','review'].includes(error.kind)) {
          this.#writing = false;
          this.#show({ phase: 'failed', message: error.kind === 'conflict' ?
            'Já existe um modelo para essa abrangência ou o registro mudou. Consulte os modelos atuais.' : 'Confira os dados do modelo antes de continuar.' });
          return;
        }
      }
      this.#retry = work;
      this.#show({ phase: 'failed', message: write ? 'Sem confirmação. Reenvie a mesma operação para evitar duplicidade.' :
        'Não foi possível atualizar os dados. Tente novamente.' });
    }
  }
  #post(org: string, path: string, body: Json, signal: AbortSignal) {
    return this.api.privatePost('/v1/orgs/' + org + '/checklists/' + path, body, signal);
  }
  async list(next = false) {
    if (this.locked || !this.manage || next && !this.state.cursor) return;
    const cursor = next ? this.state.cursor : '';
    await this.#run(async (org, signal) => {
      const raw = await this.#post(org, 'templates/list', { limit: 20, ...(cursor && { cursor }) }, signal);
      if (signal.aborted) return;
      check(Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' &&
        raw.next_cursor.length <= 8192 && (!raw.next_cursor || cursor !== raw.next_cursor));
      const items = raw.items.map(summary);
      check(new Set(items.map(x => x.id)).size === items.length);
      this.#show({ phase: 'ready', items, cursor: raw.next_cursor, detail: null, message: items.length ? '' : 'Nenhum modelo cadastrado.' });
    });
  }
  async open(id: string, version?: number, message = '') {
    if (this.locked || !this.manage || !isUuid(id) || version !== undefined && !positive(version)) return;
    this.#show({ detail: null });
    await this.#run(async (org, signal) => {
      const raw = await this.#post(org, 'templates/' + id + '/read', version ? { version } : {}, signal);
      if (signal.aborted) return;
      const detail = parseTemplate(raw, id, version);
      const items = this.state.items.map(row => row.id !== id || detail.version !== detail.selected_version.version ? row :
        { ...row, state: detail.state, revision: detail.revision, version: detail.version, name: detail.selected_version.name,
          policy_revision: detail.policy_revision, target_kind: detail.selected_version.target_kind });
      this.#show({ phase: 'ready', detail, items, message });
    });
  }
  async directory(next = false) {
    if (this.locked || !this.readFleet || next && !this.state.nextAsset) return;
    const cursor = next ? this.state.nextAsset : '';
    await this.#run(async (org, signal) => {
      const page = await new FleetApi(this.api).assets(org, '', cursor, signal);
      if (signal.aborted) return;
      const assets = next ? [...this.state.assets] : [];
      for (const a of page.items) {
        const pinned = assets.findIndex(x => x.id === a.id && x.pinned);
        if (pinned >= 0) assets.splice(pinned, 1);
        check(!assets.some(x => x.id === a.id));
        assets.push({ id: a.id, name: [a.name, a.fleet_number].filter(Boolean).join(' · '), category: a.category.id, categoryName: a.category.label,
          eligible: a.state === 'ACTIVE' || a.state === 'INACTIVE' });
      }
      this.#show({ phase: 'ready', assets, directoryLoaded: true, nextAsset: page.nextCursor, match: null,
        message: assets.length ? '' : 'Nenhum veículo ou equipamento disponível.' });
    });
  }
  async fromFleet(owner: Authority, id: string) {
    if (this.locked || this.state.authority !== owner || !isUuid(id) || !this.readFleet) return;
    this.#show({ match: null });
    await this.#run(async (org, signal) => {
      const a = await new FleetApi(this.api).detail(org, id, signal);
      if (signal.aborted) return;
      check(a.state === 'ACTIVE');
      const raw = await this.#post(org, 'assets/' + id + '/applicable', { context: 'DEPARTURE' }, signal);
      const previous = this.state.assets.find(v => v.id === id);
      const vehicle = { id, pinned: previous?.pinned ?? !previous, name: [a.name, a.fleet_number].filter(Boolean).join(' · '), category: a.category.id,
        categoryName: a.category.label, eligible: true };
      if (!signal.aborted) this.#show({ phase: 'ready', directoryLoaded: true, assets: [vehicle, ...this.state.assets.filter(v => v.id !== id)],
        match: applicable(raw, id, 'DEPARTURE'), message: 'Checklist de saída conferido para o veículo.' });
    });
  }
  async applicable(asset: string, context: string) {
    if (this.locked || !this.readFleet || !known(CONTEXTS, context) || !this.state.assets.some(a => a.id === asset)) return;
    this.#show({ match: null });
    await this.#run(async (org, signal) => {
      const raw = await this.#post(org, 'assets/' + asset + '/applicable', { context }, signal);
      if (!signal.aborted) this.#show({ phase: 'ready', match: applicable(raw, asset, context) });
    });
  }
  async create(context: string, draft: unknown, rule: unknown) {
    if (!known(CONTEXTS, context)) return;
    await this.#write('create', () => ({ context, ...this.#content(draft), policy: policy(rule) }));
  }
  async publish(draft: unknown) { await this.#write('publish', () => this.#content(draft)); }
  async changePolicy(rule: unknown) { await this.#write('policy', () => policy(rule)); }
  async archive() { await this.#write('archive', () => ({})); }
  #content(draft: unknown) {
    const { target_ids, ...value } = definition(draft);
    const prior = this.state.detail?.selected_version;
    check(target_ids.every(id => this.state.assets.some(a => value.target_kind === 'ASSETS' ? a.eligible && a.id === id : a.category === id) ||
      prior && prior.target_kind === value.target_kind && prior.target_ids.includes(id)));
    return { ...value, ...(target_ids.length && { target_ids }) };
  }
  async #write(action: Action, fields: () => Json) {
    const current = action === 'create' ? null : this.state.detail;
    if (this.locked || !this.manage || action !== 'create' && !this.editable) return;
    let content: Json;
    try { content = fields(); } catch {
      this.#show({ message: 'Confira o nome, a abrangência, os itens e a validade de 1 a 72 horas.' }); return;
    }
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), ...(current && { revision: current.revision }), ...content };
    const path = 'templates/' + (current ? current.id + '/' : '') + action;
    await this.#run(async (org, signal) => {
      let target: string;
      let message = { create: 'Modelo criado e publicado.', publish: 'Nova versão publicada.', policy: 'Política atualizada.', archive: 'Modelo arquivado.' }[action];
      try {
        const ack = await this.#post(org, path, body, signal);
        if (signal.aborted) return;
        check(isDataMode(ack.data_mode) && typeof ack.replayed === 'boolean' && isUuid(ack.template_id) &&
          (!current || current.id === ack.template_id) && ack.revision === (current?.revision ?? 0) + 1 &&
          ack.version === (current?.version ?? 1) + Number(action === 'publish') &&
          ack.policy_revision === (current?.policy_revision ?? 1) + Number(action === 'policy') &&
          ack.state === (action === 'archive' ? 'ARCHIVED' : 'ACTIVE'));
        target = ack.template_id;
      } catch (error) {
        if (!current || !(error instanceof ApiError) || error.kind !== 'conflict') throw error;
        target = current.id; message = 'O modelo mudou ou a abrangência já está em uso. Confira a versão atual.';
      }
      if (signal.aborted) return;
      this.#writing = false;
      this.#show({ phase: 'idle', detail: null, match: null });
      await this.open(target, undefined, message);
      if (!signal.aborted && this.state.phase === 'failed' && this.#retry) this.#show({ message: message + ' Tente novamente para atualizar a consulta.' });
    }, true);
  }
}
