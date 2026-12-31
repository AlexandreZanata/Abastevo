import { type ApiError, type CompanyTransport } from './api.js';
import { type Authority, isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, known, positive, validReason } from './reviewqueue.js';

const READ = 'idn.employee.read', MANAGE = 'idn.employee.manage', MEMBERSHIP = 'idn.membership.manage', STRUCTURE = 'org.structure.manage', UPKEEP = 'maint.plan.manage';
export const PERSON = { ACTIVE: 'Ativos', INACTIVE: 'Inativos', TERMINATED: 'Desligados' };
export const ACCESS = { NONE: 'Sem acesso ao painel', INVITED: 'Convidado', ACTIVE: 'Com acesso', SUSPENDED: 'Acesso suspenso', UNKNOWN: 'Acesso não confirmado' };
export const LICENCE = { A: 'A', ACC: 'ACC', B: 'B', C: 'C', D: 'D', E: 'E' };
const ELIGIBILITY = { ELIGIBLE: 'CNH válida', EXPIRED: 'CNH vencida', NOT_INFORMED: 'CNH não informada' };
export type PersonState = keyof typeof PERSON;
export interface Licence { control: boolean; recorded: boolean; categories: string[]; expiry: string; status: keyof typeof ELIGIBILITY; day: string; revision: number }
export interface Profile { display_name: string; registration_number: string; work_email: string; work_phone: string; job_title: string; home_unit_id: string }
export interface Person extends Profile { id: string; state: PersonState; access: keyof typeof ACCESS; identity: number; profile: number; merged: string }
export interface Merge { target: Person; source: Person; digest: string; teams: string[]; blocked: boolean }
interface Renewal { id: string; status: Licence['status']; day: string; expiry: string }
export function renewalList(items: Renewal[], days: number) {
  // The API evaluates each home unit's calendar day. Device time would
  // misclassify licences on opposite sides of midnight.
  return items.map(item => ({ ...item, days: item.status === 'NOT_INFORMED' ? null :
    (Date.parse(item.expiry) - Date.parse(item.day)) / 86_400_000 }))
    .filter(row => row.days === null || row.days <= days)
    .sort((a, b) => (a.days ?? Infinity) - (b.days ?? Infinity));
}

interface State { renewals: Renewal[]; filter: PersonState; items: Person[]; cursor: string; item: Person | null; units: { id: string; name: string }[]; matches: Person[]; duplicates: boolean; merge: Merge | null; licence: Licence | null; saved: string }
const initial = (): State => ({ renewals: [], filter: 'ACTIVE', items: [], cursor: '', item: null, units: [], matches: [], duplicates: false, merge: null, licence: null, saved: '' });
const LIMITS: Record<keyof Profile, number> = { display_name: 200, registration_number: 64, work_email: 254, work_phone: 16, job_title: 120, home_unit_id: 36 };
const FIELDS = Object.keys(LIMITS) as (keyof Profile)[];
const line = (v: unknown, limit: number): v is string => typeof v === 'string' && [...v].length <= limit && !/[\p{Cc}\p{Cs}]/u.test(v);
const count = (v: unknown): v is number => v === 0 || positive(v);

export function parsePerson(raw: unknown): Person {
  const v = record(raw), access = v.access_state ?? 'UNKNOWN';
  check(isUuid(v.id) && known(PERSON, v.state) && known(ACCESS, access) && positive(v.identity_revision) && count(v.profile_revision) &&
    FIELDS.every(k => line(v[k], 500)) && (v.home_unit_id === '' || isUuid(v.home_unit_id)) && (v.merged_into === '' || isUuid(v.merged_into)));
  return { id: v.id, state: v.state, access, identity: v.identity_revision, profile: v.profile_revision, merged: v.merged_into,
    ...Object.fromEntries(FIELDS.map(k => [k, v[k]])) as unknown as Profile };
}

// The answer must agree with its own facts: something missing is never shown
// as a valid licence.
export function parseLicence(raw: unknown, id: string): Licence {
  const v = record(raw), categories = v.licence_categories, expiry = v.licence_expiry_day;
  check(v.employee_id === id && isDataMode(v.data_mode) && typeof v.control_enabled === 'boolean' && typeof v.recorded === 'boolean' && count(v.revision) && known(ELIGIBILITY, v.eligibility) && day(v.evaluated_day) &&
    Array.isArray(categories) && categories.every(c => known(LICENCE, c)) && new Set(categories).size === categories.length && (expiry === '' || day(expiry)));
  const informed = categories.length > 0 || expiry !== '';
  check(informed === (v.recorded && v.control_enabled) &&
    v.eligibility === (expiry !== '' && expiry < v.evaluated_day ? 'EXPIRED' : expiry !== '' && categories.length ? 'ELIGIBLE' : 'NOT_INFORMED'));
  return { control: v.control_enabled, recorded: v.recorded, categories: categories as string[], expiry: expiry as string, status: v.eligibility, day: v.evaluated_day, revision: v.revision };
}
const plain = (value: string) => value.split('-').reverse().join('/');
export function licenceText(v: Licence): string {
  if (!v.control) return 'O controle de CNH está desligado.' + (v.recorded ? ' Ainda há dados de CNH guardados desta pessoa.' : ' Nenhum dado de CNH é guardado.');
  const held = v.categories.length ? 'Categorias: ' + v.categories.join(', ') + '.' : '';
  if (v.status === 'NOT_INFORMED') return ['CNH não informada.', held, v.recorded && (v.expiry ? 'Faltam as categorias.' : 'Falta a validade.')].filter(Boolean).join(' ');
  return [ELIGIBILITY[v.status] + (v.status === 'EXPIRED' ? ' em ' : ' até ') + plain(v.expiry) + '.', held || 'Faltam as categorias.', 'Conferida em ' + plain(v.day) + '.'].join(' ');
}

// EMP-IDN: correct a record, reopen a terminated one and join two records of
// the same person. Access is never given or restored here: that is always a
// new invitation.
export class People extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: People['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [READ], initial);
  }
  get edits(): boolean { return this.active && this.has(MANAGE) && !!this.state.item && !this.state.item.merged; }
  get rehires(): boolean { return this.active && this.has(MEMBERSHIP) && this.state.item?.state === 'TERMINATED' && !this.state.item.merged; }
  // A pilot keeps no licence data. New facts need the control on and somebody
  // who still works here; what is stored can always be removed.
  get licensed(): boolean { return this.active && !!this.state.item && this.state.authority?.organization.dataMode !== 'PILOT'; }
  get licences(): boolean { return this.licensed && this.edits && this.state.item!.state !== 'TERMINATED' && !!this.state.licence?.control; }
  get clears(): boolean { return this.licensed && this.has(MANAGE) && !!this.state.licence?.recorded; }
  get controls(): boolean { return this.licensed && this.has(UPKEEP) && !!this.state.licence; }
  // Any loaded record can be the one that stays; the server's likely matches come first.
  get others(): Person[] {
    const { item, matches, items } = this.state;
    return !item ? [] : [...matches, ...items.filter(v => !matches.some(m => m.id === v.id))].filter(v => v.id !== item.id && !v.merged);
  }
  get structured(): boolean { return this.has(STRUCTURE); }
  protected override refused(error: ApiError): string {
    if (error.code === 'DUPLICATE_REVIEW_REQUIRED') return 'Já existe um cadastro parecido. Compare os cadastros abaixo ou marque que são pessoas diferentes e salve de novo.';
    if (error.code === 'CONTROL_DISABLED') return 'O controle de CNH foi desligado. Nada foi salvo.';
    if (error.code === 'MERGE_CONFLICT') return 'Os cadastros mudaram ou os dois têm acesso à empresa. Compare de novo; quem tem acesso ativo precisa ser o cadastro mantido.';
    return super.refused(error);
  }
  protected override kept(error: ApiError): Partial<State> {
    const { authority: _authority, busy: _busy, message: _message, ...shown } = this.state;
    if (error.code === 'DUPLICATE_REVIEW_REQUIRED') return { ...shown, duplicates: true };
    if (error.code === 'MERGE_CONFLICT') return { ...shown, merge: null };
    if (error.code === 'CONTROL_DISABLED') return { ...shown, licence: null, renewals: [] };
    return error.kind === 'invalid' ? shown : { filter: shown.filter };
  }
  async #page(base: string, tail: string, body: object, cursor: string, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + 'employees/' + tail, { limit: 50, ...body, ...(cursor && { cursor }) }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= 50 && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor));
    return { items: raw.items.map(parsePerson), cursor: raw.next_cursor };
  }
  async list(filter = this.state.filter, append = false): Promise<void> {
    const { cursor, items } = this.state;
    if (this.locked || !known(PERSON, filter) || append && (!cursor || filter !== this.state.filter)) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, 'list', { state: filter }, append ? cursor : '', signal), all = [...(append ? items : []), ...page.items];
      check(new Set(all.map(v => v.id)).size === all.length && page.items.every(v => v.state === filter));
      return { ...initial(), filter, units: this.state.units, items: all, cursor: page.cursor, message: all.length ? '' : 'Nenhum funcionário nesta situação.' };
    });
  }
  async #units(base: string, signal: AbortSignal): Promise<State['units']> {
    if (!this.structured || this.state.units.length) return this.state.units;
    const raw = await this.api.privatePost(base + 'units/list', { limit: 100, state: 'ACTIVE' }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= 100);
    return raw.items.map(value => { const v = record(value); check(isUuid(v.id) && line(v.name, 120) && v.name !== ''); return { id: v.id, name: v.name }; });
  }
  async #read(base: string, id: string, signal: AbortSignal) {
    const item = parsePerson(await this.api.privatePost(base + 'employees/' + id + '/read', {}, signal));
    check(item.id === id);
    const units = await this.#units(base, signal);
    const alike = this.has(MANAGE) && item.display_name && !item.merged ? (await this.#page(base, 'matches', { display_name: item.display_name, work_email: item.work_email, work_phone: item.work_phone, exclude_employee_id: id }, '', signal)).items : [];
    return { renewals: [], item, units, matches: alike.filter(v => v.id !== id && !v.merged), duplicates: false, merge: null, licence: null, items: this.state.items.map(v => v.id === id ? item : v).filter(v => v.state === this.state.filter) };
  }
  async fromEmployee(owner: Authority, id: string): Promise<void> {
    if (this.locked || owner !== this.state.authority || !isUuid(id) || !this.has(READ)) return;
    await this.run(async (base, signal) => ({ ...await this.#read(base, id, signal), message: '' }));
  }
  async open(id: string): Promise<void> {
    if (this.locked || ![...this.state.items, ...this.state.matches].some(v => v.id === id)) return;
    await this.run(async (base, signal) => ({ ...await this.#read(base, id, signal), message: '' }));
  }
  async save(profile: Profile, different: boolean, operation: string): Promise<void> {
    const { item, units } = this.state;
    if (this.locked || !item || !this.edits || !isUuid(operation)) return;
    if (!profile.display_name || FIELDS.some(k => !line(profile[k], LIMITS[k]) || profile[k].trim() !== profile[k])) { this.message('Confira os campos. O nome é obrigatório.'); return; }
    if (profile.home_unit_id !== item.home_unit_id && profile.home_unit_id && !units.some(u => u.id === profile.home_unit_id)) return;
    // A record without a profile has no profile revision to name yet.
    const first = item.profile === 0;
    const body = { schema_version: 1, operation_id: operation, revision: first ? item.identity : item.profile, ...profile, ...(different && { allow_possible_duplicate: true }) };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'employees/' + item.id + (first ? '/complete' : '/change'), body, signal);
      check(raw.employee_id === item.id && isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && positive(raw.profile_revision));
      received();
      const contact = !first && (item.work_email !== profile.work_email || item.work_phone !== profile.work_phone);
      return { ...await this.#read(base, item.id, signal), saved: operation, message: 'Cadastro salvo.' + (contact ? ' Convites pendentes foram cancelados porque o contato mudou; emita outro em Funcionários.' : '') };
    }, true);
  }
  // Read only when asked: opening a record does not fetch licence data.
  async #licence(base: string, id: string, signal: AbortSignal): Promise<Licence> {
    return parseLicence(await this.api.privatePost(base + 'employees/' + id + '/driver-profile/read', {}, signal), id);
  }
  get mayReview(): boolean {
    return this.active && this.whole(READ) && this.state.filter === 'ACTIVE' && this.state.authority?.organization.dataMode === 'SYNTHETIC';
  }
  async reviewLicences(ids: string[]) {
    if (this.locked || !this.mayReview || !ids.length || ids.length > 10 || new Set(ids).size !== ids.length ||
        ids.some(id => !this.state.items.some(row => row.id === id && !row.merged && row.state === 'ACTIVE'))) return;
    const selected = [...ids];
    this.state.renewals = [];
    this.state.licence = null;
    await this.run(async (base, signal) => {
      const renewals: Renewal[] = [];
      for (const id of selected) {
        signal.throwIfAborted();
        const value = await this.#licence(base, id, signal);
        if (!value.control) return { renewals: [], message: 'O controle de CNH está desligado. Nenhuma validade foi exibida.' };
        const { status, expiry, day } = value;
        renewals.push({ id, status, day, expiry });
      }
      return { renewals, message: 'Consulta concluída. Confira os prazos de renovação.' };
    });
  }
  async licence(): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.licensed) return;
    await this.run(async (base, signal) => ({ renewals: [], licence: await this.#licence(base, item.id, signal), message: '' }));
  }
  // No fact at all removes what is stored.
  async license(categories: string[], expiry: string, operation: string): Promise<void> {
    const { item, licence } = this.state, removal = !categories.length && !expiry;
    if (this.locked || !item || !licence || !isUuid(operation) || !(removal ? this.clears : this.licences)) {
      if (!this.locked && removal && this.licences) this.message('Marque ao menos uma categoria ou informe a validade.');
      return;
    }
    if (categories.some(v => !known(LICENCE, v)) || expiry && !day(expiry)) { this.message('Confira a validade da CNH.'); return; }
    const body = { schema_version: 1, operation_id: operation, expected_revision: licence.revision, licence_categories: categories, licence_expiry_day: expiry };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'employees/' + item.id + '/driver-profile/change', body, signal);
      check(raw.employee_id === item.id && isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && known(ELIGIBILITY, raw.eligibility));
      received();
      return { renewals: [], licence: await this.#licence(base, item.id, signal), saved: operation,
        message: removal ? 'Dados da CNH apagados.' : raw.eligibility === 'EXPIRED' ? 'Dados da CNH salvos. Atenção: a validade já passou.' : 'Dados da CNH salvos.' };
    }, true);
  }
  async course(name:string,expiry:string,operation:string) {
    const item=this.state.item,code=name.trim().toUpperCase();
    if(!item||this.locked||!this.controls||!this.licences||!isUuid(operation))return;
    if(!/^[A-Z][A-Z0-9_-]{0,31}$/.test(code)||!day(expiry)){this.message('Confira o código da capacitação e a validade.');return;}
    await this.run(async(base,signal,received)=>{
      const raw=await this.api.privatePost(base+'maintenance/plans/save',{schema_version:1,operation_id:operation,
        action:'COMPLIANCE_UPSERT',subject_kind:'EMPLOYEE',subject_id:item.id,item_kind:'TRAINING:'+code,expiry_day:expiry,lead_days:30},signal);
      check(isDataMode(raw.data_mode)&&typeof raw.replayed==='boolean'&&isUuid(record(raw.result).compliance_item_id));
      received();
      return {saved:operation,message:'Capacitação '+code+' registrada para '+item.display_name+' até '+plain(expiry)+'.'};
    },true);
  }
  // The control belongs to the whole company, not to the open record.
  async control(on: boolean, operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.controls || !isUuid(operation)) return;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'maintenance/plans/save', { schema_version: 1, operation_id: operation, action: 'COMPLIANCE_TOGGLE_LICENCE', licence_enabled: on }, signal);
      check(isDataMode(raw.data_mode) && record(raw.result).licence_control_enabled === on);
      received();
      return { renewals: [], licence: await this.#licence(base, item.id, signal), message: on ? 'Controle de CNH ligado para toda a empresa.' : 'Controle de CNH desligado para toda a empresa.' };
    }, true);
  }
  async rehire(reason: string, operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.rehires || !isUuid(operation)) return;
    if (!validReason(reason)) { this.message('Informe o motivo com até 280 caracteres.'); return; }
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'employees/' + item.id + '/rehire', { schema_version: 1, operation_id: operation, revision: item.identity, reason }, signal);
      check(raw.employee_id === item.id && raw.state === 'ACTIVE' && isDataMode(raw.data_mode) && positive(raw.identity_revision) && raw.access_provisioning === 'SEPARATE_INVITATION_REQUIRED');
      received();
      return { ...await this.#read(base, item.id, signal), saved: operation, message: 'Funcionário recontratado. Para dar acesso, emita um novo convite em Funcionários.' };
    }, true);
  }
  // The open record is the one that ends; the chosen one stays.
  async compare(target: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.edits || !this.others.some(v => v.id === target)) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'employees/' + item.id + '/merge/preview', { survivor_id: target }, signal);
      const source = parsePerson(raw.source), survivor = parsePerson(raw.survivor);
      check(source.id === item.id && survivor.id === target && isDataMode(raw.data_mode) && typeof raw.review_digest === 'string' && /^[a-f0-9]{64}$/.test(raw.review_digest) && Array.isArray(raw.teams) && raw.teams.length <= 500);
      const teams = raw.teams.map(value => { const v = record(value); check(line(v.name, 120) && typeof v.admissible === 'boolean'); return { name: v.name, admissible: v.admissible }; });
      const blocked = teams.some(v => !v.admissible);
      return { merge: { source, target: survivor, digest: raw.review_digest, teams: teams.map(v => v.name), blocked }, message: blocked ? 'Uma equipe deste cadastro está arquivada. Restaure a equipe ou retire a pessoa dela antes de unificar.' : '' };
    });
  }
  async join(reason: string, operation: string): Promise<void> {
    const { merge, item } = this.state;
    if (this.locked || !merge || !item || !this.edits || merge.blocked || !isUuid(operation)) return;
    if (!validReason(reason)) { this.message('Informe o motivo com até 280 caracteres.'); return; }
    const body = { schema_version: 1, operation_id: operation, revision: merge.source.identity, survivor_id: merge.target.id, survivor_revision: merge.target.identity, review_digest: merge.digest, reviewed: true, reason };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'employees/' + item.id + '/merge/confirm', body, signal);
      check(raw.source_id === item.id && raw.survivor_id === merge.target.id && raw.source_state === 'TERMINATED' && isDataMode(raw.data_mode));
      received();
      const kept = await this.#read(base, merge.target.id, signal);
      return { ...kept, items: kept.items.filter(v => v.id !== item.id), saved: operation, message: 'Cadastros unificados. O histórico dos dois foi mantido.' };
    }, true);
  }
}
