import { ApiError, type CompanyTransport } from './api.js';
import { EmployeeAccessApi } from './employees.js';
import { type Authority, isUuid, record } from './model.js';

function agreementErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'LEGAL_ENTITY_NOT_VERIFIED': return 'Este convênio exige uma entidade legal verificada. A declaração da empresa, sozinha, não confirma a verificação.';
      case 'OPERATION_ID_REUSED': return 'Identificador de operação já utilizado. Gere um novo comando.';
      case 'CONFLICT': return 'Registro alterado por outra operação. Atualize os dados e tente novamente.';
      case 'VALIDATION_FAILED': return 'Produto ou unidade fora dos termos negociados do convênio.';
      case 'FRESH_AUTH_REQUIRED': return 'Confirmação recente de acesso necessária para esta alteração.';
      case 'ENTITLEMENT_REQUIRED': return 'Capacidade de organização desabilitada para convênios no momento.';
    }
    if (err.kind === 'denied') return 'O servidor não confirmou seu acesso a esta informação ou operação.';
    if (err.kind === 'fresh') return 'Entre novamente para confirmar seu acesso antes desta alteração.';
    if (err.kind === 'invalid') return 'Confira os dados informados.';
    return 'Não foi possível concluir a operação de convênios e autorizações.';
  }
  return err instanceof Error ? err.message : 'Falha na operação de convênios e autorizações.';
}

export interface AgreementTermItem {
  product: string;
  unit: string;
  priceMilliBrl: number;
  conditions: string;
}

export interface AgreementItem {
  id: string;
  stationId: string;
  orgLabel: string;
  state: string;
  derivedState: string;
  revision: number;
  validFrom: string;
  validUntil: string;
  conditions: string;
  terms: AgreementTermItem[];
  usable: boolean;
}

export interface AuthorizationItem {
  id: string;
  agreementId: string;
  stationId: string;
  employeeId: string;
  assetId: string;
  product: string;
  unit: string;
  maxQuantityMilli: number;
  maxCentavos: number;
  validUntil: string;
  state: string;
  derivedState: string;
  failedAttempts: number;
}

export interface RedemptionItem {
  id: string;
  agreementId: string;
  authorizationId: string;
  stationId: string;
  employeeId: string;
  product: string;
  unit: string;
  quantityMilli: number;
  priceMilliBrl: number;
  totalCentavos: number;
  confirmedAt: string;
}

export interface AgreementsSource {
  listAgreements(orgId: string): Promise<{ agreements: AgreementItem[] }>;
  readAgreement(orgId: string, agreementId: string): Promise<{ agreement: AgreementItem | null }>;
  proposeAgreement(orgId: string, payload: Record<string, unknown>): Promise<{ agreement: AgreementItem | null; replayed: boolean }>;
  applyAgreement(orgId: string, agreementId: string, action: 'SUSPEND' | 'END', payload: Record<string, unknown>): Promise<{ agreement: AgreementItem | null; replayed: boolean }>;
  listAuthorizations(orgId: string): Promise<{ authorizations: AuthorizationItem[] }>;
  issueAuthorization(orgId: string, payload: Record<string, unknown>): Promise<{ authorization: AuthorizationItem | null; code: string; replayed: boolean }>;
  cancelAuthorization(orgId: string, authorizationId: string, payload: Record<string, unknown>): Promise<{ authorization: AuthorizationItem | null; replayed: boolean }>;
  listRedemptions(orgId: string): Promise<{ redemptions: RedemptionItem[] }>;
  listEmployees(orgId: string, search: string, cursor: string, signal: AbortSignal): Promise<EmployeePage>;
  findStation(cnpj: string): Promise<StationItem>;
}
interface EmployeePage { employees: PersonItem[]; next: string }
export interface PersonItem { id: string; name: string }
export interface StationItem { id: string; name: string; cnpj: string }

export type AgreementsSection = 'agreements' | 'redemptions' | 'authorizations' | 'employees';
// Reads follow the hints for the permissions their server routes check.
export interface AgreementsAccess { sections: AgreementsSection[]; manage: boolean; issue: boolean }
export function agreementsAccess(authority: Authority | null): AgreementsAccess {
  const perms = new Set(authority?.permissions ?? []);
  const manage = perms.has('agree.agreement.manage'), issue = perms.has('agree.authorization.issue');
  return { sections: [...(manage ? ['agreements', 'redemptions'] as const : []), ...(issue ? ['authorizations'] as const : []),
    ...(issue && manage && perms.has('idn.employee.read') ? ['employees'] as const : [])], manage, issue };
}
export const AGREEMENTS_NO_ACCESS = 'Seu acesso atual não inclui convênios com postos nem autorizações de abastecimento desta empresa.';
const SECTION_NAMES: Record<AgreementsSection, string> = { agreements: 'convênios', redemptions: 'resgates', authorizations: 'autorizações', employees: 'funcionários' };

export interface AgreementsState {
  phase: 'closed' | 'idle' | 'loading' | 'ready' | 'failed';
  authority: Authority | null;
  agreements: AgreementItem[];
  authorizations: AuthorizationItem[];
  redemptions: RedemptionItem[];
  employees: PersonItem[];
  search: string;
  next: string;
  page: number;
  station: StationItem | null;
  // Sections confirmed by the latest read and sections whose read failed.
  loaded: AgreementsSection[];
  failed: AgreementsSection[];
  message: string;
  lastCode: string;
}
const initialAgreements = (): AgreementsState => ({ phase: 'closed', authority: null, agreements: [], authorizations: [], redemptions: [], employees: [], search: '', next: '', page: 1, station: null, loaded: [], failed: [], message: '', lastCode: '' });

export type AgreementsTransport = CompanyTransport & { publicStation(cnpj: string): Promise<Record<string, unknown>> };

export class AgreementsApi implements AgreementsSource {
  constructor(private readonly api: AgreementsTransport) {}

  async listEmployees(orgId: string, search = '', cursor = '', signal = new AbortController().signal): Promise<EmployeePage> {
    const page = await new EmployeeAccessApi(this.api).employees(orgId, 'ACTIVE', cursor, signal, search ? {search} : {});
    return { employees: page.items.map(e => ({ id: e.id,
      name: [e.displayName || 'Cadastro sem nome', e.registrationNumber || 'Ref. ' + e.id.slice(-8)].join(' · ') })), next: page.nextCursor };
  }

  async findStation(cnpj: string): Promise<StationItem> {
    const raw = await this.api.publicStation(cnpj);
    if (!isUuid(raw.station_id) || typeof raw.display_name !== 'string' || raw.cnpj_normalized !== cnpj) throw new ApiError('unavailable');
    return { id: raw.station_id, name: raw.display_name || 'Posto sem nome no cadastro', cnpj };
  }

  async listAgreements(orgId: string): Promise<{ agreements: AgreementItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/station-agreements/list`, {});
    const raw = Array.isArray(res.agreements) ? res.agreements : [];
    return { agreements: raw.map(parseAgreement) };
  }

  async readAgreement(orgId: string, agreementId: string): Promise<{ agreement: AgreementItem | null }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/station-agreements/${agreementId}/read`, {});
    return { agreement: res.agreement ? parseAgreement(res.agreement) : null };
  }

  async proposeAgreement(orgId: string, payload: Record<string, unknown>): Promise<{ agreement: AgreementItem | null; replayed: boolean }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/station-agreements/propose`, payload);
    return { agreement: res.agreement ? parseAgreement(res.agreement) : null, replayed: Boolean(res.replayed) };
  }

  async applyAgreement(orgId: string, agreementId: string, action: 'SUSPEND' | 'END', payload: Record<string, unknown>): Promise<{ agreement: AgreementItem | null; replayed: boolean }> {
    const suffix = action === 'SUSPEND' ? 'suspend' : 'end';
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/station-agreements/${agreementId}/${suffix}`, payload);
    return { agreement: res.agreement ? parseAgreement(res.agreement) : null, replayed: Boolean(res.replayed) };
  }

  async listAuthorizations(orgId: string): Promise<{ authorizations: AuthorizationItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/fueling-authorizations/list`, {});
    const raw = Array.isArray(res.authorizations) ? res.authorizations : [];
    return { authorizations: raw.map(parseAuthorization) };
  }

  async issueAuthorization(orgId: string, payload: Record<string, unknown>): Promise<{ authorization: AuthorizationItem | null; code: string; replayed: boolean }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/fueling-authorizations/issue`, payload);
    return { authorization: res.authorization ? parseAuthorization(res.authorization) : null, code: String(res.code ?? ''), replayed: Boolean(res.replayed) };
  }

  async cancelAuthorization(orgId: string, authorizationId: string, payload: Record<string, unknown>): Promise<{ authorization: AuthorizationItem | null; replayed: boolean }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/fueling-authorizations/${authorizationId}/cancel`, payload);
    return { authorization: res.authorization ? parseAuthorization(res.authorization) : null, replayed: Boolean(res.replayed) };
  }

  async listRedemptions(orgId: string): Promise<{ redemptions: RedemptionItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/fueling-redemptions/list`, {});
    const raw = Array.isArray(res.redemptions) ? res.redemptions : [];
    return {
      redemptions: raw.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          agreementId: String(r.agreement_id ?? ''),
          authorizationId: String(r.authorization_id ?? ''),
          stationId: String(r.station_id ?? ''),
          employeeId: String(r.employee_id ?? ''),
          product: String(r.fuel_product ?? ''),
          unit: String(r.unit ?? ''),
          quantityMilli: Number(r.quantity_milli ?? 0),
          priceMilliBrl: Number(r.price_milli_brl ?? 0),
          totalCentavos: Number(r.total_centavos ?? 0),
          confirmedAt: String(r.confirmed_at ?? ''),
        };
      }),
    };
  }
}

function parseAgreement(item: unknown): AgreementItem {
  const r = record(item) ?? {};
  const rawTerms = Array.isArray(r.terms) ? r.terms : [];
  return {
    id: String(r.id ?? ''),
    stationId: String(r.station_id ?? ''),
    orgLabel: String(r.org_label ?? ''),
    state: String(r.state ?? ''),
    derivedState: String(r.derived_state ?? r.state ?? ''),
    revision: Number(r.revision ?? 1),
    validFrom: String(r.valid_from ?? ''),
    validUntil: String(r.valid_until ?? ''),
    conditions: String(r.conditions ?? ''),
    terms: rawTerms.map((term) => {
      const t = record(term) ?? {};
      return { product: String(t.fuel_product ?? ''), unit: String(t.unit ?? ''), priceMilliBrl: Number(t.price_milli_brl ?? 0), conditions: String(t.conditions ?? '') };
    }),
    usable: Boolean(r.usable),
  };
}

function parseAuthorization(item: unknown): AuthorizationItem {
  const r = record(item) ?? {};
  return {
    id: String(r.id ?? ''),
    agreementId: String(r.agreement_id ?? ''),
    stationId: String(r.station_id ?? ''),
    employeeId: String(r.employee_id ?? ''),
    assetId: String(r.asset_id ?? ''),
    product: String(r.fuel_product ?? ''),
    unit: String(r.unit ?? ''),
    maxQuantityMilli: Number(r.max_quantity_milli ?? 0),
    maxCentavos: Number(r.max_centavos ?? 0),
    validUntil: String(r.valid_until ?? ''),
    state: String(r.state ?? ''),
    derivedState: String(r.derived_state ?? r.state ?? ''),
    failedAttempts: Number(r.failed_attempts ?? 0),
  };
}

export class AgreementsController {
  state: AgreementsState = initialAgreements();
  #generation = 0;
  #directory?: AbortController;
  #invalidate(): void {
    this.#directory?.abort();
    this.#generation++;
    this.#last = null;
  }
  #last: { command: string; id: string } | null = null;

  constructor(
    private readonly source: AgreementsSource,
    private readonly onRender: (state: AgreementsState) => void,
    private readonly sessionLost?: (message: string) => void,
  ) {}

  // Without either hint the panel stays closed with an explanation and sends nothing.
  select(authority: Authority): void {
    this.#invalidate();
    if (agreementsAccess(authority).sections.length === 0) {
      this.state = { ...initialAgreements(), message: AGREEMENTS_NO_ACCESS };
      this.onRender(this.state);
      return;
    }
    this.state = { ...initialAgreements(), authority, phase: 'idle' };
    void this.refresh();
  }

  clear(): void {
    this.#invalidate();
    this.state = initialAgreements();
    this.onRender(this.state);
  }

  async searchEmployees(value: string, more = false): Promise<void> {
    const { authority, phase, next, search, page } = this.state;
    if (!authority || !agreementsAccess(authority).sections.includes('employees') || phase === 'loading' || (more && !next)) return;
    const query = more ? search : value.trim();
    this.#directory?.abort();
    const request = this.#directory = new AbortController();
    this.state = { ...this.state, phase: 'loading', employees: [], next: '', search: query, message: 'Buscando funcionários…' };
    this.onRender(this.state);
    try {
      const result = await this.source.listEmployees(authority.organization.id, query, more ? next : '', request.signal);
      if (request.signal.aborted) return;
      const failed = this.state.failed.filter(s => s !== 'employees');
      this.state = { ...this.state, ...result, failed, phase: failed.length ? 'failed' : 'ready', page: more ? page+1 : 1,
        message: result.employees.length ? 'Escolha o funcionário pela matrícula ou referência.' : 'Nenhum resultado. Confira o nome ou a matrícula.' };
      this.onRender(this.state);
    } catch (err) {
      if (!request.signal.aborted) this.fail(err);
    }
  }

  // Success is reported only when every permitted read succeeded; a failed
  // section is emptied and named instead of showing stale records.
  async refresh(done = ''): Promise<void> {
    const auth = this.state.authority;
    if (!auth) return;
    const generation = this.#generation;
    this.state = { ...this.state, phase: 'loading', message: 'Carregando convênios, autorizações e resgates…' };
    this.onRender(this.state);
    this.#directory?.abort();
    const request = this.#directory = new AbortController();
    const next: AgreementsState = { ...this.state, search: '', next: '', page: 1 };
    const loaded: AgreementsSection[] = [], failed: AgreementsSection[] = [];
    let first: unknown = null;
    for (const section of agreementsAccess(auth).sections) {
      try {
        if (section === 'agreements') next.agreements = (await this.source.listAgreements(auth.organization.id)).agreements;
        if (section === 'redemptions') next.redemptions = (await this.source.listRedemptions(auth.organization.id)).redemptions;
        if (section === 'employees') Object.assign(next, await this.source.listEmployees(auth.organization.id, '', '', request.signal));
        if (request.signal.aborted) return;
        if (section === 'authorizations') next.authorizations = (await this.source.listAuthorizations(auth.organization.id)).authorizations;
        if (generation !== this.#generation) return;
        loaded.push(section);
      } catch (err) {
        if (generation !== this.#generation) return;
        if (this.#lost(err)) return;
        failed.push(section);
        first ??= err;
        next[section] = [];
      }
    }
    const message = failed.length === 0 ? (done || 'Convênios, autorizações e resgates atualizados.') :
      loaded.length === 0 ? `Nenhuma seção pôde ser consultada. ${agreementErrorMessage(first)}` :
      `Não foi possível consultar: ${failed.map(s => SECTION_NAMES[s]).join(', ')}. ${agreementErrorMessage(first)}`;
    this.state = { ...next, phase: failed.length === 0 ? 'ready' : 'failed', loaded, failed, message };
    this.onRender(this.state);
  }

  #lost(err: unknown): boolean {
    if (!(err instanceof ApiError) || err.kind !== 'unauthenticated') return false;
    this.sessionLost?.('Sessão encerrada. Entre novamente para continuar.');
    this.clear();
    return true;
  }

  // An unanswered command keeps its operation, so sending it again cannot
  // create a second agreement or authorization.
  async #send(key: string, payload: Record<string, unknown>, work: (body: Record<string, unknown>) => Promise<string>): Promise<boolean> {
    if (!this.state.authority || this.state.phase === 'loading') return false;
    const generation = this.#generation, command = key + JSON.stringify(payload);
    if (this.#last?.command !== command) this.#last = { command, id: crypto.randomUUID() };
    this.state = { ...this.state, phase: 'loading', message: 'Enviando ao servidor…' };
    this.onRender(this.state);
    try {
      const done = await work({ schema_version: 1, operation_id: this.#last.id, ...payload });
      if (generation !== this.#generation) return false;
      this.#last = null;
      await this.refresh(done);
      return true;
    } catch (err) {
      if (generation === this.#generation) this.fail(err);
      return false;
    }
  }

  async find(cnpj: string): Promise<void> {
    if (!this.state.authority || this.state.phase === 'loading') return;
    const generation = this.#generation, was = this.state.phase;
    this.state = { ...this.state, phase: 'loading', station: null, message: 'Consultando o cadastro de postos…' };
    this.onRender(this.state);
    let station: StationItem | null = null, message = 'Posto encontrado. Confira o nome antes de propor o convênio.';
    try { station = await this.source.findStation(cnpj); } catch (err) {
      message = err instanceof ApiError && err.kind === 'denied' ? 'Nenhum posto do cadastro público usa este CNPJ.' :
        err instanceof ApiError && err.kind === 'invalid' ? 'Confira o CNPJ do posto.' : 'Não foi possível consultar o cadastro de postos agora.';
    }
    if (generation !== this.#generation) return;
    this.state = { ...this.state, phase: was, station, message };
    this.onRender(this.state);
  }

  propose(orgId: string, stationId: string, orgLabel: string, validFrom: string, validUntil: string, terms: Array<{ product: string; unit: string; priceMilliBrl: number }>): Promise<boolean> {
    return this.#send('propose', {
      station_id: stationId,
      org_label: orgLabel,
      valid_from: validFrom,
      valid_until: validUntil,
      terms: terms.map((t) => ({ fuel_product: t.product, unit: t.unit, price_milli_brl: t.priceMilliBrl })),
    }, async body => {
      await this.source.proposeAgreement(orgId, body);
      this.state = { ...this.state, station: null };
      return 'Convênio proposto ao posto. Ele passa a valer depois do aceite do posto.';
    });
  }

  apply(orgId: string, agreementId: string, action: 'SUSPEND' | 'END', revision: number, reason: string): Promise<boolean> {
    return this.#send(action + agreementId, { revision, reason }, async body => {
      await this.source.applyAgreement(orgId, agreementId, action, body);
      return action === 'SUSPEND' ? 'Convênio suspenso.' : 'Convênio encerrado.';
    });
  }

  issue(orgId: string, agreementId: string, employeeId: string, product: string, unit: string, maxQuantityMilli: number, maxCentavos: number, validUntil: string): Promise<boolean> {
    const generation = this.#generation;
    return this.#send('issue', {
      agreement_id: agreementId,
      employee_id: employeeId,
      fuel_product: product,
      unit,
      max_quantity_milli: maxQuantityMilli,
      max_centavos: maxCentavos,
      valid_until: validUntil,
    }, async body => {
      const out = await this.source.issueAuthorization(orgId, body);
      if (generation !== this.#generation) return '';
      // The one-time code is shown exactly once; reads never repeat it.
      this.state = { ...this.state, lastCode: out.replayed ? '' : out.code };
      return out.replayed ? 'Esta autorização já tinha sido emitida. O código não pode ser exibido de novo: cancele e emita outra se não o recebeu.' : 'Autorização emitida.';
    });
  }

  cancel(orgId: string, authorizationId: string, reason: string): Promise<boolean> {
    return this.#send('cancel' + authorizationId, { reason }, async body => {
      await this.source.cancelAuthorization(orgId, authorizationId, body);
      return 'Autorização cancelada.';
    });
  }

  private fail(err: unknown): void {
    if (this.#lost(err)) return;
    this.state = { ...this.state, phase: 'failed', message: agreementErrorMessage(err) };
    this.onRender(this.state);
  }
}
