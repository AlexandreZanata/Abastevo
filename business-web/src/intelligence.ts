import { type FindingDecision, type Followup } from './findings.js';
import { type Basis, type KpiParts, parseBasis, parseParts, type Period } from './kpidetails.js';
import { ApiError, type CompanyTransport } from './api.js';
import { stockTanks } from './stock.js';
import { supplierNames, type SupplierName } from './suppliers.js';
import { FleetApi } from './fleet.js';
import { isDataMode, type Authority, isUuid, record } from './model.js';

function intelErrorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'STOCK_INSUFFICIENT': return 'Saldo insuficiente no tanque para a retirada informada.';
      case 'STOCK_PRODUCT_MISMATCH': return 'Produto ou unidade incompatível com o tanque.';
      case 'METER_REQUIRED': return 'Leitura de medidor válida é obrigatória para o plano.';
      case 'QUOTE_REQUIRED': return 'Orçamento aprovado é obrigatório antes de avançar a OS.';
      case 'QUOTE_EXPIRED': return 'Validade do orçamento expirada.';
      case 'OVERRUN_NOT_APPROVED': return 'Valor realizado excede a tolerância aprovada da OS.';
      case 'HOLD_OPEN': return 'Indisponibilidade aberta impede o encerramento ou expurgo.';
      case 'INVOICE_REQUIRED': return 'Documento fiscal obrigatório antes do fechamento da OS.';
      case 'CONTROL_DISABLED': return 'Controle de validade está desabilitado para a organização.';
      case 'FINDING_CLOSED': return 'Achado já encerrado; abra revisão por nova execução.';
      case 'SELF_APPROVAL': return 'Segregação de funções: outro responsável deve decidir este registro.';
      case 'CONFLICT': return 'Registro alterado por outra operação. Atualize os dados.';
      case 'FRESH_AUTH_REQUIRED': return 'Confirmação recente de acesso necessária para esta alteração.';
    }
    if (err.kind === 'denied') return 'O servidor não confirmou seu acesso a esta informação ou operação.';
    if (err.kind === 'fresh') return 'Entre novamente para confirmar seu acesso antes desta alteração.';
    if (err.kind === 'invalid') return 'Confira os dados informados.';
    return 'Não foi possível concluir a operação de gestão e inteligência.';
  }
  return err instanceof Error ? err.message : 'Falha na operação de gestão e inteligência.';
}

export interface KpiValueItem {
  reference?: { source: string; positive?: string; negative?: string };
  indicatorId: string;
  namePt: string;
  status: string;
  displayValue: string;
  unit: string;
  sampleSmall: boolean;
  insufficiencyReason: string;
  approvedCount: number;
  excludedCount: number;
  pendingCount: number;
  pendingCentavos?: string;
  parts?: KpiParts;
}

export interface FindingItem {
  id: string;
  findingType: string;
  subjectKey: string;
  severity: string;
  state: string;
  title: string;
  nonProofNote: string;
  revision: number;
  evidence: Record<string, unknown>;
  followup: { action: string; subject: string; unsupported: boolean };
}

export interface AuditEventItem {
  id: string;
  action: string;
  targetType: string;
  targetId: string;
  reason: string;
  occurredAt: string;
}

export interface MaintenancePlanItem {
  id: string;
  assetId: string;
  name: string;
  occurrenceState: string;
  decidingTrigger: string;
  blocking: boolean;
  revision: number;
}

export interface WorkOrderItem {
  id: string;
  number: number;
  assetId: string;
  kind: string;
  description: string;
  state: string;
  holdOpen: boolean;
  revision: number;
}

export interface StockTankItem {
  state: 'ACTIVE' | 'ARCHIVED';
  id: string;
  name: string;
  product: string;
  unit: string;
  quantityMilli: number;
  valueCentavos: number;
  allowNegative: boolean;
}

export interface ConsolidationGrantItem {
  id: string;
  counterpartOrgId: string;
  state: string;
  allowedDatasets: string[];
  revision: number;
}

const ACTIVATION_FIELDS = [
  'invitations_issued', 'invitations_accepted', 'missions_created', 'missions_completed',
  'seconds_to_first_completed_mission', 'sync_accepted', 'sync_rejected', 'sync_sent_to_review', 'sync_pending_review',
] as const;
export type Activation = Partial<Record<typeof ACTIVATION_FIELDS[number], number>>;
interface Overview { values: KpiValueItem[]; activation?: Activation; basis?: Basis }

function parseActivation(raw: unknown, dimension: string): Activation | undefined {
  if (raw === undefined) return undefined;
  if (dimension !== 'ORG') throw new ApiError('unavailable');
  const source = record(raw), result: Activation = {};
  for (const key of ACTIVATION_FIELDS) {
    if (!(key in source)) continue;
    const value = source[key];
    if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new ApiError('unavailable');
    result[key] = value;
  }
  const validCounts = (completed?: number, total?: number): boolean =>
    completed === undefined ? total === undefined : total !== undefined && completed <= total;
  const sync = [result.sync_accepted, result.sync_sent_to_review, result.sync_rejected].filter(n => n !== undefined);
  if (!Object.keys(result).length || !validCounts(result.invitations_accepted, result.invitations_issued) ||
      !validCounts(result.missions_completed, result.missions_created) ||
      (result.seconds_to_first_completed_mission !== undefined && !result.missions_completed) ||
      (sync.length !== 0 && sync.length !== 3) ||
      (result.sync_pending_review !== undefined && (result.sync_sent_to_review === undefined || result.sync_pending_review > result.sync_sent_to_review))) {
    throw new ApiError('unavailable');
  }
  return result;
}

interface Choice { id: string; name: string }
export function allowedDimension(auth: Authority | null, dimension: string): boolean {
  const permissions = auth?.permissions ?? [];
  return permissions.includes('kpi.dashboard.read') && (dimension === 'ORG' ||
    dimension === 'UNIT' && permissions.includes('org.settings.read') ||
    dimension === 'ASSET' && permissions.includes('fleet.asset.read'));
}

export interface IntelligenceSource {
  targets(orgId: string, dimension: string, cursor: string, signal: AbortSignal, activeOnly?: boolean): Promise<{items: Choice[]; nextCursor: string}>;
  kpiOverview(orgId: string, dimension: string, includePending: boolean, dimensionId?: string, signal?: AbortSignal, period?: Period): Promise<Overview>;
  listFindings(orgId: string): Promise<{ findings: FindingItem[] }>;
  decideFinding(orgId: string, payload: Record<string, unknown>): Promise<void>;
  listAudit(orgId: string): Promise<{ events: AuditEventItem[] }>;
  listPlans(orgId: string): Promise<{ plans: MaintenancePlanItem[]; compliance: Array<Record<string, unknown>> }>;
  listWorkOrders(orgId: string): Promise<{ workOrders: WorkOrderItem[] }>;
  saveWorkOrder(orgId: string, payload: Record<string, unknown>): Promise<void>;
  listTanks(orgId: string): Promise<{ tanks: StockTankItem[] }>;
  saveTank(orgId: string, payload: Record<string, unknown>): Promise<void>;
  movements(orgId:string, tank:string, signal?:AbortSignal):Promise<Record<string, unknown>>;
  replenishment(orgId: string, tank: string, signal: AbortSignal): Promise<Record<string, unknown>>;
  planningVehicles(orgId: string, cursor: string, signal: AbortSignal): Promise<{items: Choice[]; nextCursor: string}>;
  recordMovement(orgId:string, payload:Record<string, unknown>, signal?:AbortSignal):Promise<Record<string, unknown>>;
  suppliers(orgId:string, signal:AbortSignal):Promise<SupplierName[]>;
  listConsolidation(orgId: string): Promise<{ grants: ConsolidationGrantItem[] }>;
}

export type IntelligenceSection = 'kpis' | 'findings' | 'audit' | 'plans' | 'workOrders' | 'tanks' | 'grants';
// Each section is read only with the hint for the permission its server read
// checks (ContextHints). Hints shape the panel; the server rechecks everything.
export const INTELLIGENCE_SECTIONS: ReadonlyArray<readonly [IntelligenceSection, string]> = [
  ['kpis', 'kpi.dashboard.read'], ['findings', 'find.finding.read'], ['plans', 'maint.plan.manage'], ['workOrders', 'maint.workorder.manage'],
  ['tanks', 'stock.tank.manage'], ['audit', 'audit.event.read'], ['grants', 'org.group.manage'],
];
export interface IntelligenceAccess { sections: IntelligenceSection[]; detect: boolean; workOrders: boolean; tanks: boolean }
export function intelligenceAccess(authority: Authority | null): IntelligenceAccess {
  const perms = new Set(authority?.permissions ?? []);
  return {
    sections: INTELLIGENCE_SECTIONS.filter(([, permission]) => perms.has(permission)).map(([section]) => section),
    detect: perms.has('find.finding.resolve'), workOrders: perms.has('maint.workorder.manage'), tanks: perms.has('stock.tank.manage'),
  };
}
export const INTELLIGENCE_NO_ACCESS = 'Seu acesso atual não inclui indicadores, achados, manutenção, estoque ou auditoria desta empresa.';
const SECTION_NAMES: Record<IntelligenceSection, string> = { kpis: 'indicadores', findings: 'achados', audit: 'auditoria', plans: 'planos preventivos', workOrders: 'ordens de serviço', tanks: 'tanques internos', grants: 'consolidação' };

export interface IntelligenceState {
  phase: 'closed' | 'idle' | 'loading' | 'ready' | 'failed';
  authority: Authority | null;
  dimension: string;
  dimensionId: string;
  targets: Choice[];
  nextCursor: string;
  includePending: boolean;
  period: Period;
  activation?: Activation;
  basis?: Basis;
  kpis: KpiValueItem[];
  findings: FindingItem[];
  auditEvents: AuditEventItem[];
  plans: MaintenancePlanItem[];
  complianceCount: number;
  workOrders: WorkOrderItem[];
  tanks: StockTankItem[];
  grants: ConsolidationGrantItem[];
  // Sections confirmed by the latest read and sections whose read failed.
  loaded: IntelligenceSection[];
  failed: IntelligenceSection[];
  message: string;
}
const initialIntelligence = (): IntelligenceState => ({
  phase: 'closed', authority: null, dimension: 'ORG', dimensionId: '', targets: [], nextCursor: '', includePending: false, period: { start: '', end: '', compare: false },
  kpis: [], findings: [], auditEvents: [], plans: [], complianceCount: 0,
  workOrders: [], tanks: [], grants: [], loaded: [], failed: [], message: '',
});

export class IntelligenceApi implements IntelligenceSource {
  constructor(private readonly api: CompanyTransport) {}

  async targets(org: string, dimension: string, cursor: string, signal: AbortSignal, activeOnly = false) {
    const fleet = new FleetApi(this.api);
    if (dimension === 'UNIT') {
      const page = await fleet.units(org, cursor, signal);
      return { ...page, items: page.items.map(u => ({id: u.id, name: [u.name, u.code].filter(Boolean).join(' · ')})) };
    }
    if (dimension !== 'ASSET') throw new ApiError('invalid');
    const page = await fleet.assets(org, activeOnly ? 'ACTIVE' : '', cursor, signal);
    return { ...page, items: page.items.map(a => ({id: a.id, name: [a.name, a.fleet_number, a.plate].filter(Boolean).join(' · ')})) };
  }

  async kpiOverview(orgId: string, dimension: string, includePending: boolean, dimensionId = '', signal?: AbortSignal, period: Period = { start: '', end: '', compare: false }): Promise<Overview> {
    if (dimension === 'ORG' ? dimensionId !== '' : !['UNIT','ASSET'].includes(dimension) || !isUuid(dimensionId)) {
      throw new ApiError('invalid');
    }
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/intelligence/kpis/overview`, {
      dimension, include_pending: includePending, ...(dimensionId && {dimension_id: dimensionId}),
      ...(period.start && {period_start: period.start}), ...(period.end && {period_end: period.end}), ...(period.compare && {compare_previous: true}),
    }, signal);
    const ov = record(res.overview);
    if (!isDataMode(res.data_mode) || ov.dimension !== dimension || (ov.dimension_id ?? '') !== dimensionId || ov.include_pending !== includePending ||
        !Array.isArray(ov.values)) throw new ApiError('unavailable');
    const basis = parseBasis(ov.basis);
    if (basis && (basis.start !== period.start || basis.end !== period.end)) throw new ApiError('unavailable');
    const identifiers = new Set<string>();
    const count = (value: unknown): number => {
      if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new ApiError('unavailable');
      return value;
    };
    const values = ov.values.map(item => {
      const r = record(item);
      if (typeof r.indicator_id !== 'string' || !/^IND-\d{3}$/.test(r.indicator_id) || identifiers.has(r.indicator_id) ||
          typeof r.name_pt !== 'string' || !r.name_pt.trim() || typeof r.unit !== 'string' ||
          typeof r.sample_small !== 'boolean' || (r.status !== 'COMPUTED' && r.status !== 'INSUFFICIENT_DATA')) throw new ApiError('unavailable');
      identifiers.add(r.indicator_id);
      const display = r.display_value ?? '', reason = r.insufficiency_reason ?? '';
      if (typeof display !== 'string' || typeof reason !== 'string' ||
          (r.status === 'COMPUTED' ? !/^-?\d{1,19}(?:\.\d+)?$/.test(display) : !reason) ||
          (r.unit.startsWith('centavos') && display.includes('.'))) throw new ApiError('unavailable');
      const pending = r.pending_centavos;
      if (pending !== undefined && (typeof pending !== 'string' || !/^\d{1,19}$/.test(pending) || r.unit !== 'centavos')) {
        throw new ApiError('unavailable');
      }
      const source = r.reference_source, positive = r.positive_centavos, negative = r.negative_centavos;
      let reference: KpiValueItem['reference'];
      // Previous servers did not return any of these fields. When present,
      // the parts must reconcile exactly, even outside the safe integer range.
      if (source !== undefined || positive !== undefined || negative !== undefined) {
        if (r.indicator_id !== 'IND-016' || r.unit !== 'centavos' || typeof source !== 'string' ||
            !['OFFICIAL', 'COMMUNITY', 'ANNOUNCED', 'NEGOTIATED'].includes(source)) throw new ApiError('unavailable');
        if (r.status === 'COMPUTED') {
          if (typeof positive !== 'string' || !/^\d{1,19}$/.test(positive) ||
              typeof negative !== 'string' || !/^(?:0|-[1-9]\d{0,18})$/.test(negative) ||
              BigInt(positive) + BigInt(negative) !== BigInt(display)) throw new ApiError('unavailable');
          reference = { source, positive, negative };
        } else {
          if (positive !== undefined || negative !== undefined) throw new ApiError('unavailable');
          reference = { source };
        }
      }
      return { indicatorId: r.indicator_id, namePt: r.name_pt, status: r.status, displayValue: display,
        ...(reference && { reference }),
        unit: r.unit, sampleSmall: r.sample_small, insufficiencyReason: reason, approvedCount: count(r.approved_count),
        pendingCount: count(r.pending_count), pendingCentavos: pending, excludedCount: count(r.excluded_count), parts: parseParts(r) };
    });
    return { values, activation: parseActivation(ov.activation, dimension), basis };
  }

  async listFindings(orgId: string): Promise<{ findings: FindingItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/intelligence/findings/list`, {});
    const raw = Array.isArray(res.findings) ? res.findings : [];
    return {
      findings: raw.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          findingType: String(r.finding_type ?? ''),
          subjectKey: String(r.subject_key ?? ''),
          severity: String(r.severity ?? ''),
          state: String(r.state ?? ''),
          title: String(r.title ?? ''),
          nonProofNote: String(r.non_proof_note ?? ''),
          revision: Number(r.revision ?? 1),
          evidence: record(r.evidence) ?? {},
          followup: { action: String(r.followup_action ?? ''), subject: String(r.followup_subject ?? ''), unsupported: Boolean(r.unsupported_by_run_id) },
        };
      }),
    };
  }

  async decideFinding(orgId: string, payload: Record<string, unknown>): Promise<void> {
    await this.api.privatePost(`/v1/orgs/${orgId}/intelligence/findings/decide`, payload);
  }

  async listAudit(orgId: string): Promise<{ events: AuditEventItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/audit/events/list`, { limit: 25 });
    const raw = Array.isArray(res.events) ? res.events : [];
    return {
      events: raw.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          action: String(r.action ?? ''),
          targetType: String(r.target_type ?? ''),
          targetId: String(r.target_id ?? ''),
          reason: String(r.reason ?? ''),
          occurredAt: String(r.occurred_at ?? ''),
        };
      }),
    };
  }

  async listPlans(orgId: string): Promise<{ plans: MaintenancePlanItem[]; compliance: Array<Record<string, unknown>> }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/maintenance/plans/list`, {});
    const rawPlans = Array.isArray(res.plans) ? res.plans : [];
    const rawComp = Array.isArray(res.compliance) ? res.compliance : [];
    return {
      plans: rawPlans.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          assetId: String(r.asset_id ?? ''),
          name: String(r.name ?? ''),
          occurrenceState: String(r.occurrence_state ?? ''),
          decidingTrigger: String(r.deciding_trigger ?? ''),
          blocking: Boolean(r.blocking),
          revision: Number(r.revision ?? 1),
        };
      }),
      compliance: rawComp.map((c) => record(c) ?? {}),
    };
  }

  async listWorkOrders(orgId: string): Promise<{ workOrders: WorkOrderItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/maintenance/work-orders/list`, {});
    const raw = Array.isArray(res.work_orders) ? res.work_orders : [];
    return {
      workOrders: raw.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          number: Number(r.number ?? 0),
          assetId: String(r.asset_id ?? ''),
          kind: String(r.kind ?? ''),
          description: String(r.description ?? ''),
          state: String(r.state ?? ''),
          holdOpen: Boolean(r.hold_open),
          revision: Number(r.revision ?? 1),
        };
      }),
    };
  }

  async saveWorkOrder(orgId: string, payload: Record<string, unknown>): Promise<void> {
    await this.api.privatePost(`/v1/orgs/${orgId}/maintenance/work-orders/save`, payload);
  }

  async listTanks(orgId: string): Promise<{ tanks: StockTankItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/stock/tanks/list`, {});
    return {tanks:stockTanks(res)};
  }

  async planningVehicles(org: string, cursor: string, signal: AbortSignal) {
    const page = await new FleetApi(this.api).assets(org, '', cursor, signal, 'VEHICLE');
    return { ...page, items: page.items.map(a => ({ id: a.id, name: [a.name, a.fleet_number, a.plate].filter(Boolean).join(' · ') })) };
  }

  replenishment(orgId: string, tank: string, signal: AbortSignal) {
    if (!isUuid(tank)) throw new ApiError('invalid');
    return this.api.privatePost(`/v1/orgs/${orgId}/stock/movements/list`, { tank_id: tank, replenishment_only: true }, signal);
  }

  movements(orgId:string, tank:string, signal?:AbortSignal) {
    if (!isUuid(tank)) throw new ApiError('invalid');
    return this.api.privatePost(`/v1/orgs/${orgId}/stock/movements/list`, {tank_id:tank}, signal);
  }

  async saveTank(orgId: string, payload: Record<string, unknown>): Promise<void> {
    await this.api.privatePost(`/v1/orgs/${orgId}/stock/tanks/save`, payload);
  }

  suppliers(orgId:string, signal:AbortSignal) { return supplierNames(this.api, orgId, signal); }
  recordMovement(orgId:string, payload:Record<string, unknown>, signal?:AbortSignal) {
    return this.api.privatePost(`/v1/orgs/${orgId}/stock/movements/record`, payload, signal);
  }

  async listConsolidation(orgId: string): Promise<{ grants: ConsolidationGrantItem[] }> {
    const res = await this.api.privatePost(`/v1/orgs/${orgId}/consolidation/grants/list`, {});
    const raw = Array.isArray(res.grants) ? res.grants : [];
    return {
      grants: raw.map((item) => {
        const r = record(item) ?? {};
        return {
          id: String(r.id ?? ''),
          counterpartOrgId: String(r.counterpart_org_id ?? ''),
          state: String(r.state ?? ''),
          allowedDatasets: Array.isArray(r.allowed_datasets) ? r.allowed_datasets.map(String) : [],
          revision: Number(r.revision ?? 1),
        };
      }),
    };
  }
}

export class IntelligenceController {
  state: IntelligenceState = initialIntelligence();
  #generation = 0;
  #readScope = new AbortController();

  #cancel(): void {
    this.#generation++;
    this.#readScope.abort();
    this.#readScope = new AbortController();
  }

  constructor(
    private readonly source: IntelligenceSource,
    private readonly onRender: (state: IntelligenceState) => void,
    private readonly sessionLost?: (message: string) => void,
  ) {}

  // Without a hint for any section the panel stays closed with an explanation
  // and sends nothing; the server would refuse the reads anyway.
  select(authority: Authority): void {
    this.#cancel();
    if (intelligenceAccess(authority).sections.length === 0) {
      this.state = { ...initialIntelligence(), message: INTELLIGENCE_NO_ACCESS };
      this.onRender(this.state);
      return;
    }
    this.state = { ...initialIntelligence(), authority, phase: 'idle' };
    void this.refresh();
  }

  clear(): void {
    this.#cancel();
    this.state = initialIntelligence();
    this.onRender(this.state);
  }

  setFilters(dimension: string, includePending: boolean, dimensionId = '', period: Period = this.state.period): void {
    if (!allowedDimension(this.state.authority, dimension)) return;
    const changed = this.state.dimension !== dimension;
    if (dimensionId && (changed || !this.state.targets.some(t => t.id === dimensionId))) return;
    this.#cancel();
    this.state = { ...this.state, dimension, dimensionId, includePending, period, kpis: [], activation: undefined, basis: undefined,
      loaded: this.state.loaded.filter(key => key !== 'kpis'), failed: this.state.failed.filter(key => key !== 'kpis'),
      ...(changed && { targets: [], nextCursor: '' }) };
    if (period.start && period.end && period.start > period.end) {
      this.state = { ...this.state, phase: 'ready', message: 'O fim do período não pode ser anterior ao início.' };
      this.onRender(this.state);
      return;
    }
    if (dimension !== 'ORG' && !dimensionId) {
      if (!this.state.targets.length) { void this.#choices(''); return; }
      this.state = { ...this.state, phase: 'ready', message: 'Escolha uma opção para consultar os indicadores.' };
      this.onRender(this.state);
      return;
    }
    void this.refresh();
  }

  async moreTargets(): Promise<void> {
    if (this.state.nextCursor && this.state.phase !== 'loading') await this.#choices(this.state.nextCursor);
  }

  async #choices(cursor: string): Promise<void> {
    const { authority, dimension } = this.state;
    if (!authority || dimension === 'ORG' || !allowedDimension(authority, dimension)) return;
    const generation = this.#generation;
    this.state = { ...this.state, phase: 'loading', message: 'Carregando opções…' };
    this.onRender(this.state);
    try {
      const page = await this.source.targets(authority.organization.id, dimension, cursor, this.#readScope.signal);
      if (generation !== this.#generation) return;
      const targets = [...(cursor ? this.state.targets : []), ...page.items];
      if (new Set(targets.map(t => t.id)).size !== targets.length) throw new ApiError('unavailable');
      this.state = { ...this.state, phase: 'ready', targets, nextCursor: page.nextCursor,
        message: targets.length ? 'Opções atualizadas.' : 'Nenhuma opção disponível neste recorte.' };
    } catch (err) {
      if (generation !== this.#generation) return;
      if (err instanceof ApiError && err.kind === 'unauthenticated' && this.sessionLost) {
        this.sessionLost(intelErrorMessage(err));
        return;
      }
      this.state = { ...this.state, phase: 'failed', message: intelErrorMessage(err) };
    }
    this.onRender(this.state);
  }

  async #read(section: IntelligenceSection, orgId: string, next: IntelligenceState): Promise<void> {
    switch (section) {
      case 'kpis': {
        const result = await this.source.kpiOverview(orgId, next.dimension, next.includePending, next.dimensionId, this.#readScope.signal, next.period);
        next.kpis = result.values;
        next.basis = result.basis;
        next.activation = result.activation;
        return;
      }
      case 'findings': next.findings = (await this.source.listFindings(orgId)).findings; return;
      case 'audit': next.auditEvents = (await this.source.listAudit(orgId)).events; return;
      case 'plans': { const res = await this.source.listPlans(orgId); next.plans = res.plans; next.complianceCount = res.compliance.length; return; }
      case 'workOrders': next.workOrders = (await this.source.listWorkOrders(orgId)).workOrders; return;
      case 'tanks': next.tanks = (await this.source.listTanks(orgId)).tanks; return;
      case 'grants': next.grants = (await this.source.listConsolidation(orgId)).grants; return;
    }
  }

  // Every permitted section is read on its own; success is reported only when
  // every read succeeded, and a failed section never shows stale data.
  async refresh(done = ''): Promise<void> {
    const auth = this.state.authority;
    if (!auth) return;
    const generation = this.#generation;
    const choosing = this.state.dimension !== 'ORG' && !this.state.dimensionId;
    if (choosing && !this.state.targets.length && !done) { await this.#choices(''); return; }
    const sections = intelligenceAccess(auth).sections.filter(key => key !== 'kpis' || !choosing);
    this.state = { ...this.state, phase: 'loading', message: 'Carregando indicadores e controles de gestão…' };
    this.onRender(this.state);
    const next: IntelligenceState = { ...this.state };
    const loaded: IntelligenceSection[] = [], failed: IntelligenceSection[] = [];
    let first: unknown = null;
    for (const section of sections) {
      try {
        await this.#read(section, auth.organization.id, next);
        if (generation !== this.#generation) return;
        loaded.push(section);
      } catch (err) {
        if (generation !== this.#generation) return;
        if (err instanceof ApiError && err.kind === 'unauthenticated' && this.sessionLost) {
          this.sessionLost(intelErrorMessage(err));
          return;
        }
        failed.push(section);
        first ??= err;
      }
    }
    for (const section of failed) {
      if (section === 'kpis') { next.kpis = []; next.activation = undefined; }
      if (section === 'findings') next.findings = [];
      if (section === 'audit') next.auditEvents = [];
      if (section === 'plans') { next.plans = []; next.complianceCount = 0; }
      if (section === 'workOrders') next.workOrders = [];
      if (section === 'tanks') next.tanks = [];
      if (section === 'grants') next.grants = [];
    }
    const message = failed.length === 0 ? (done || 'Painel de gestão e inteligência atualizado.') :
      loaded.length === 0 ? `Nenhuma seção pôde ser consultada. ${intelErrorMessage(first)}` :
      `Não foi possível consultar: ${failed.map(s => SECTION_NAMES[s]).join(', ')}. ${intelErrorMessage(first)}`;
    this.state = { ...next, phase: failed.length === 0 ? 'ready' : 'failed', loaded, failed, message };
    this.onRender(this.state);
  }

  // Commands are offered only with their hint (panel), but the server alone
  // decides; nothing here grants or assumes the outcome.
  async #command(pending: string, done: string, work: (orgId: string) => Promise<void>): Promise<void> {
    const auth = this.state.authority;
    if (!auth) return;
    const generation = this.#generation;
    this.state = { ...this.state, phase: 'loading', message: pending };
    this.onRender(this.state);
    try {
      await work(auth.organization.id);
      if (generation !== this.#generation) return;
      await this.refresh(done);
    } catch (err) {
      if (generation !== this.#generation) return;
      if (err instanceof ApiError && err.kind === 'unauthenticated' && this.sessionLost) {
        this.sessionLost(intelErrorMessage(err));
        return;
      }
      this.state = { ...this.state, phase: 'failed', message: intelErrorMessage(err) };
      this.onRender(this.state);
    }
  }

  async detectFindings(operationId: string): Promise<void> {
    await this.#command('Executando detecção de achados…', 'Detecção de achados registrada.',
      orgId => this.source.decideFinding(orgId, { schema_version: 1, operation_id: operationId, action: 'REPROCESS' }));
  }

  async resolveFinding(operationId: string, findingId: string, revision: number, action: FindingDecision, reason: string, next?: Followup): Promise<void> {
    await this.#command('Registrando decisão sobre achado…', 'Decisão sobre o achado registrada.',
      orgId => this.source.decideFinding(orgId, { schema_version: 1, operation_id: operationId, action, finding_id: findingId, revision, reason,
        ...(action === 'CONFIRM' && next && { followup_action: next.action, ...(next.subject && { followup_subject: next.subject }) }) }));
  }

  async createTank(operationId: string, name: string, product: string, unit: string, capacityMilli: number): Promise<void> {
    await this.#command('Salvando tanque interno…', 'Tanque interno salvo.',
      orgId => this.source.saveTank(orgId, { schema_version: 1, operation_id: operationId, name, product, unit, capacity_milli: capacityMilli }));
  }

  async createWorkOrder(operationId: string, assetId: string, kind: string, description: string): Promise<void> {
    await this.#command('Abrindo ordem de serviço…', 'Ordem de serviço aberta.',
      orgId => this.source.saveWorkOrder(orgId, { schema_version: 1, operation_id: operationId, action: 'CREATE', asset_id: assetId, kind, description }));
  }
}
