import { ApiError, type CompanyTransport } from './api.js';
import { type Asset, FleetApi, meterOf } from './fleet.js';
import { isDataMode, isUuid } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, known } from './reviewqueue.js';
import { decode, FIELDS, guess, interpret, type Kind, type Mapping, MAX_BYTES, parseSheet, type Place, type Row, type Sheet } from './sheet.js';

export const KINDS: Record<Kind, string> = { EMPLOYEES: 'Funcionários', VEHICLES: 'Veículos, máquinas e implementos' };
export const NEEDS: Record<Kind, string> = { EMPLOYEES: 'idn.employee.manage', VEHICLES: 'fleet.asset.manage' };
export const RESULT = { WAITING: 'Pronta', SAVED: 'Cadastrada', PARTIAL: 'Cadastrada, falta completar', EXISTS: 'Já existe', REFUSED: 'Recusada', UNKNOWN: 'Sem confirmação' };
type Outcome = keyof typeof RESULT;
// One command identity per step. A line without an answer repeats the same
// request, so it never becomes two records.
export interface Entry extends Row { outcome: Outcome; reason: string; id: string; steps: { create: string; meter: string; reading: string; activate: string } }
interface State {
  kind: Kind; sheet: Sheet | null; mapping: Mapping; units: Place[]; fallback: string; activate: boolean;
  rows: Entry[]; done: number; running: boolean; stopping: boolean; started: boolean;
}
const initial = (): State => ({ kind: 'EMPLOYEES', sheet: null, mapping: {}, units: [], fallback: '', activate: true, rows: [], done: 0, running: false, stopping: false, started: false });

// UC-IMPORT-01. The preview is local and changes nothing. The confirmation
// sends each accepted row through the command of its own screen, which checks
// permission, unit, plan and duplicates again.
export class Imports extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Imports['state']) => void, lost: (message: string) => void, private readonly identity: () => string = () => crypto.randomUUID()) {
    super(api, render, lost, Object.values(NEEDS), initial);
  }
  get pilot(): boolean { return this.state.authority?.organization.dataMode === 'PILOT'; }
  get kinds(): Kind[] { return (Object.keys(KINDS) as Kind[]).filter(k => this.whole(NEEDS[k])); }
  get ready(): Entry[] { return this.state.rows.filter(v => v.body && (v.outcome === 'WAITING' || v.outcome === 'UNKNOWN')); }
  get mapped(): boolean { return FIELDS[this.state.kind].every(f => !f.required || this.state.mapping[f.key] >= 0); }

  async open(kind: string, content: Uint8Array | string): Promise<void> {
    if (this.locked || !this.active || !known(KINDS, kind) || !this.whole(NEEDS[kind])) return;
    if (content.length > MAX_BYTES) { this.message('A planilha passa de 1 MB. Divida em partes menores.'); return; }
    let sheet: Sheet;
    try { sheet = parseSheet(typeof content === 'string' ? content : decode(content)); }
    catch (e) { this.message(e instanceof Error && e.message ? e.message : 'Não foi possível ler a planilha.'); return; }
    const org = this.state.authority!.organization.id;
    await this.run(async (_, signal) => {
      const units: Place[] = [], source = new FleetApi(this.api);
      for (let cursor = '', page = 0; page < 50; page++) {
        const v = await source.units(org, cursor, signal);
        units.push(...v.items); cursor = v.nextCursor;
        if (!cursor) break;
      }
      return { ...initial(), kind, sheet, units, mapping: guess(kind, sheet.header, this.pilot), fallback: units.length === 1 ? units[0].id : '', message: '' };
    });
    this.#preview();
  }
  choose(change: { field?: string; column?: number; fallback?: string; activate?: boolean }): void {
    const { state } = this;
    if (this.locked || !state.sheet || state.started) return;
    if (change.field && FIELDS[state.kind].some(f => f.key === change.field) && Number.isInteger(change.column) && change.column! < state.sheet.header.length) state.mapping = { ...state.mapping, [change.field]: change.column! };
    if (change.fallback !== undefined && (!change.fallback || state.units.some(u => u.id === change.fallback))) state.fallback = change.fallback;
    if (change.activate !== undefined) state.activate = change.activate;
    this.#preview();
  }
  #preview(): void {
    const { state } = this, { sheet } = state;
    if (!sheet) return;
    state.rows = this.mapped ? interpret(state.kind, sheet, state.mapping, state.units, state.fallback, this.pilot).map(v => ({ ...v, outcome: 'WAITING', reason: '', id: '',
      steps: { create: this.identity(), meter: this.identity(), reading: this.identity(), activate: this.identity() } })) : [];
    const bad = state.rows.filter(v => v.problem).length, good = state.rows.length - bad;
    this.message(!this.mapped ? 'Escolha as colunas obrigatórias para conferir as linhas.' :
      (good === 1 ? '1 linha pronta' : good + ' linhas prontas') + (bad ? ' e ' + (bad === 1 ? '1 com problema, que não será importada' : bad + ' com problema, que não serão importadas') : '') + '. Nada foi gravado ainda.');
  }
  stop(): void { if (this.state.running) { this.state.stopping = true; this.message(this.state.message); } }
  reset(): void { if (!this.state.busy) { Object.assign(this.state, initial()); this.message(''); } }

  async apply(): Promise<void> {
    const { state } = this, rows = this.ready;
    if (this.locked || !this.active || !rows.length || !this.whole(NEEDS[state.kind])) return;
    state.started = true; state.running = true; state.stopping = false;
    try {
      await this.run(async (base, signal) => {
        for (const row of rows) {
          if (state.stopping) break;
          try { await (state.kind === 'EMPLOYEES' ? this.#employee(base, row, signal) : this.#vehicle(row, signal)); }
          catch (e) {
            const error = e instanceof ApiError ? e : new ApiError('unavailable');
            if (signal.aborted || error.kind === 'cancelled' || error.kind === 'fresh' || error.kind === 'unauthenticated') throw error;
            // The company itself is refused, or the server is away: the other
            // lines would have the same answer.
            if (['unavailable', 'limited', 'denied'].includes(error.kind)) {
              if (error.kind === 'unavailable') row.outcome = 'UNKNOWN';
              return { message: this.#summary() + ' ' + (error.kind === 'denied' ? 'O servidor recusou o acesso. Confira suas permissões e a situação da empresa.' : 'A importação parou na linha ' + row.line + '. Use Continuar para seguir de onde parou.') };
            }
            this.#refuse(row, error);
          }
          state.done = state.rows.filter(v => !['WAITING', 'UNKNOWN'].includes(v.outcome)).length;
          this.message('');
        }
        return { message: this.#summary() + (state.stopping ? ' Importação interrompida. Use Continuar para seguir.' : '') };
      });
    } finally { this.state.running = false; this.state.stopping = false; this.message(this.state.message); }
  }
  #summary(): string {
    const count = (...kinds: Outcome[]) => this.state.rows.filter(v => kinds.includes(v.outcome)).length, saved = count('SAVED', 'PARTIAL'), partial = count('PARTIAL'), exists = count('EXISTS'), refused = count('REFUSED');
    return [saved + (saved === 1 ? ' linha cadastrada' : ' linhas cadastradas'), partial && partial + ' para completar', exists && exists + ' já existiam', refused && refused + (refused === 1 ? ' recusada' : ' recusadas')].filter(Boolean).join(', ') + '.';
  }
  // Line, situation and reason only: the member's own file keeps the data.
  get report(): string {
    const cell = (v: string) => '"' + v.replaceAll('"', '""') + '"';
    return '\uFEFFLinha;Situação;Motivo\r\n' + this.state.rows.filter(v => v.problem || v.reason || v.outcome === 'UNKNOWN')
      .map(v => [String(v.line), v.problem ? 'Não importada' : RESULT[v.outcome], v.problem || v.reason].map(cell).join(';') + '\r\n').join('');
  }
  #refuse(row: Entry, error: ApiError): void {
    const repeated = error.kind === 'review' || error.code === 'ASSET_IDENTIFIER_TAKEN' || error.fields.includes('registration_number');
    row.outcome = repeated ? 'EXISTS' : 'REFUSED';
    row.reason = error.fields.includes('registration_number') ? 'Outro funcionário já usa esta matrícula.' :
      error.kind === 'review' ? 'Há um funcionário parecido. Confira em Funcionários e convites e cadastre lá, se for outra pessoa.' :
      error.code === 'ASSET_IDENTIFIER_TAKEN' ? 'Outro veículo já usa esta placa, este número de frota ou este número de série.' : 'O servidor recusou os dados desta linha.';
  }
  async #employee(base: string, row: Entry, signal: AbortSignal): Promise<void> {
    const raw = await this.api.privatePost(base + 'employees/create', { schema_version: 1, operation_id: row.steps.create, ...row.body, allow_possible_duplicate: false }, signal);
    check(isUuid(raw.employee_id) && isDataMode(raw.data_mode));
    row.id = raw.employee_id; row.outcome = 'SAVED';
  }
  // A draft is already a record. What follows it can be finished in Frota.
  async #vehicle(row: Entry, signal: AbortSignal): Promise<void> {
    const org = this.state.authority!.organization.id, fleet = new FleetApi(this.api);
    if (!row.id) row.id = await fleet.send(org, { type: 'create', profile: row.body! }, row.steps.create, signal);
    row.outcome = 'PARTIAL';
    let asset: Asset = await fleet.detail(org, row.id, signal);
    const powered = asset.kind !== 'IMPLEMENT', later = (reason: string) => { row.reason = reason + ' Complete em Frota.'; };
    if (asset.state === 'DRAFT' && row.reading) try {
      const now = new Date();
      if (!(await fleet.meters(org, row.id, '', signal)).items.some(m => m.kind === meterOf(asset) && !m.removed_at)) {
        await fleet.send(org, { type: 'meter', asset: row.id, revision: asset.revision, kind: meterOf(asset), value: row.reading, reading: row.steps.reading,
          instant: now.toISOString(), zone: Intl.DateTimeFormat().resolvedOptions().timeZone, offset: -now.getTimezoneOffset() * 60 }, row.steps.meter, signal);
        asset = await fleet.detail(org, row.id, signal);
      }
    } catch (e) { if (!this.#kept(e)) throw e; later('A leitura do medidor não foi aceita.'); return; }
    const missing = [!asset.unit_id && 'a unidade', powered && !asset.tanks.length && 'o tanque', powered && !row.reading && 'a leitura do medidor'].filter(Boolean);
    if (asset.state !== 'DRAFT') { row.outcome = 'SAVED'; return; }
    if (!this.state.activate) { row.outcome = 'SAVED'; row.reason = 'Salva como rascunho.'; return; }
    if (missing.length) { later('Ficou como rascunho: falta ' + missing.join(', ').replace(/, ([^,]*)$/, ' e $1') + '.'); return; }
    try { await fleet.send(org, { type: 'activate', asset: row.id, revision: asset.revision }, row.steps.activate, signal); row.outcome = 'SAVED'; row.reason = 'Ativa e pronta para uso.'; }
    catch (e) {
      if (!this.#kept(e)) throw e;
      later(e instanceof ApiError && e.code === 'ENTITLEMENT_REQUIRED' ? 'Ficou como rascunho: o plano da empresa não permite mais veículos ativos.' : 'Ficou como rascunho: a ativação foi recusada.');
    }
  }
  #kept(e: unknown): boolean { return e instanceof ApiError && (['invalid', 'conflict', 'review'].includes(e.kind) || e.code === 'ENTITLEMENT_REQUIRED'); }
}
