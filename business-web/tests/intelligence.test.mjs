import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { IntelligenceController, INTELLIGENCE_NO_ACCESS, intelligenceAccess } = await load('intelligence');
const { ApiError } = await load('api');
const { kpiLine, auditArea, auditLine } = await load('intelligencepanel');

function authority(perms) {
  return {
    accountId: '00000000-0000-4000-8000-000000000010',
    organization: { id: '00000000-0000-4000-8000-000000000001', name: 'Org', membershipId: '00000000-0000-4000-8000-000000000020' },
    permissions: perms,
  };
}

test('F6 IntelligenceController loads permitted sections and records actions', async () => {
  const calls = [];
  const source = {
    async kpiOverview(_orgId, dim, pending) {
      calls.push(['kpi', dim, pending]);
      return { values: [{ indicatorId: 'IND-001', namePt: 'Gasto com combustível', status: 'COMPUTED', displayValue: '24000', unit: 'centavos', sampleSmall: false, insufficiencyReason: '' }] };
    },
    async listFindings() {
      return { findings: [{ id: 'f1', findingType: 'FT-001', subjectKey: 'fuel:1', severity: 'MEDIUM', state: 'OPEN', title: 'Discrepancia', nonProofNote: 'Nao constitui prova isolada.', revision: 1 }] };
    },
    async decideFinding(_org, payload) { calls.push(['decide', payload.action]); },
    async listAudit() { return { events: [{ id: 'a1', action: 'stock.tank.saved', targetType: 'tank', targetId: 't1', reason: '', occurredAt: '2026-11-18T10:00:00Z' }] }; },
    async listPlans() { return { plans: [{ id: 'p1', assetId: 'v1', name: 'Troca 10k', occurrenceState: 'DUE', decidingTrigger: 'DISTANCE', blocking: true, revision: 1 }], compliance: [{}] }; },
    async listWorkOrders() { return { workOrders: [{ id: 'w1', number: 1, assetId: 'v1', kind: 'CORRECTIVE', description: 'Freios', state: 'IN_EXECUTION', holdOpen: true, revision: 1 }] }; },
    async saveWorkOrder(_org, payload) { calls.push(['wo', payload.action]); },
    async listTanks() { return { tanks: [{ id: 't1', name: 'Tanque 1', product: 'DIESEL_S10', unit: 'LITRE', quantityMilli: 60000, valueCentavos: 36000, allowNegative: false }] }; },
    async saveTank(_org, payload) { calls.push(['tank', payload.name]); },
    async recordMovement() {},
    async listConsolidation() { return { grants: [] }; },
  };

  const ctrl = new IntelligenceController(source, () => {});
  ctrl.select(authority(['kpi.dashboard.read', 'find.finding.read', 'audit.event.read', 'maint.plan.manage', 'maint.workorder.manage', 'stock.tank.manage']));
  await new Promise(r => setTimeout(r, 10));
  assert.equal(ctrl.state.phase, 'ready');
  assert.equal(ctrl.state.kpis.length, 1);
  assert.equal(ctrl.state.findings[0].nonProofNote, 'Nao constitui prova isolada.');
  assert.equal(ctrl.state.workOrders[0].holdOpen, true);
  assert.equal(ctrl.state.tanks[0].valueCentavos, 36000);

  await ctrl.detectFindings('00000000-0000-4000-8000-000000000901');
  await ctrl.createTank('00000000-0000-4000-8000-000000000902', 'Tanque B', 'DIESEL_S10', 'LITRE', 1000000);
  await ctrl.createWorkOrder('00000000-0000-4000-8000-000000000903', 'v1', 'CORRECTIVE', 'Revisao');
  assert.deepEqual(calls.slice(1), [['decide', 'REPROCESS'], ['kpi', 'ORG', false], ['tank', 'Tanque B'], ['kpi', 'ORG', false], ['wo', 'CREATE'], ['kpi', 'ORG', false]]);
});

function stubSource(overrides = {}) {
  const calls = [];
  const base = {
    async kpiOverview() { calls.push('kpis'); return { values: [] }; },
    async listFindings() { calls.push('findings'); return { findings: [] }; },
    async decideFinding() { calls.push('decide'); },
    async listAudit() { calls.push('audit'); return { events: [] }; },
    async listPlans() { calls.push('plans'); return { plans: [], compliance: [] }; },
    async listWorkOrders() { calls.push('workOrders'); return { workOrders: [] }; },
    async saveWorkOrder() {},
    async listTanks() { calls.push('tanks'); return { tanks: [] }; },
    async saveTank() {},
    async recordMovement() {},
    async listConsolidation() { calls.push('grants'); return { grants: [] }; },
  };
  return { calls, source: { ...base, ...overrides } };
}

test('without a management hint (driver) the panel stays closed with an explanation and reads nothing', async () => {
  for (const perms of [[], ['fleet.asset.read', 'idn.employee.read'], ['gps.location.read_live']]) {
    const s = stubSource();
    const ctrl = new IntelligenceController(s.source, () => {});
    ctrl.select(authority(perms));
    await new Promise(r => setTimeout(r, 10));
    assert.equal(ctrl.state.phase, 'closed', String(perms));
    assert.equal(ctrl.state.message, INTELLIGENCE_NO_ACCESS);
    assert.equal(ctrl.state.authority, null);
    assert.deepEqual(s.calls, []);
  }
});

test('intelligence hints map one-to-one to the permissions the server reads check', () => {
  const all = intelligenceAccess(authority(['kpi.dashboard.read', 'find.finding.read', 'find.finding.resolve', 'audit.event.read', 'maint.plan.manage', 'maint.workorder.manage', 'stock.tank.manage', 'org.group.manage']));
  assert.deepEqual(all, { sections: ['kpis', 'findings', 'plans', 'workOrders', 'tanks', 'audit', 'grants'], detect: true, workOrders: true, tanks: true });
  const auditor = intelligenceAccess(authority(['kpi.dashboard.read', 'find.finding.read', 'audit.event.read']));
  assert.deepEqual(auditor, { sections: ['kpis', 'findings', 'audit'], detect: false, workOrders: false, tanks: false });
  assert.deepEqual(intelligenceAccess(null).sections, []);
});

test('a failed section read is named and emptied; success is announced only when every read succeeded', async () => {
  const s = stubSource({ async listAudit() { throw new ApiError('denied', 'FORBIDDEN'); } });
  const ctrl = new IntelligenceController(s.source, () => {});
  ctrl.select(authority(['kpi.dashboard.read', 'audit.event.read', 'stock.tank.manage']));
  await new Promise(r => setTimeout(r, 10));
  assert.deepEqual(s.calls, ['kpis', 'tanks']);
  assert.equal(ctrl.state.phase, 'failed');
  assert.deepEqual(ctrl.state.failed, ['audit']);
  assert.deepEqual(ctrl.state.loaded, ['kpis', 'tanks']);
  assert.deepEqual(ctrl.state.auditEvents, []);
  assert.doesNotMatch(ctrl.state.message, /atualizado/);
  assert.match(ctrl.state.message, /auditoria/);

  const none = stubSource({ async kpiOverview() { throw new ApiError('unavailable'); } });
  const empty = new IntelligenceController(none.source, () => {});
  empty.select(authority(['kpi.dashboard.read']));
  await new Promise(r => setTimeout(r, 10));
  assert.equal(empty.state.phase, 'failed');
  assert.match(empty.state.message, /^Nenhuma seção pôde ser consultada/);

  const ok = stubSource();
  const ready = new IntelligenceController(ok.source, () => {});
  ready.select(authority(['kpi.dashboard.read']));
  await new Promise(r => setTimeout(r, 10));
  assert.equal(ready.state.phase, 'ready');
  assert.equal(ready.state.message, 'Painel de gestão e inteligência atualizado.');
});

test('an expired session hands control back; a late read after a scope change is discarded', async () => {
  let lost = '';
  const expired = stubSource({ async kpiOverview() { throw new ApiError('unauthenticated'); } });
  const ctrl = new IntelligenceController(expired.source, () => {}, message => { lost = message; });
  ctrl.select(authority(['kpi.dashboard.read', 'audit.event.read']));
  await new Promise(r => setTimeout(r, 10));
  assert.notEqual(lost, '');
  assert.deepEqual(expired.calls, []);

  const gate = deferred();
  const late = stubSource({ async kpiOverview() { await gate.promise; return { values: [{ indicatorId: 'IND-001' }] }; } });
  const other = new IntelligenceController(late.source, () => {});
  other.select(authority(['kpi.dashboard.read']));
  other.clear();
  gate.resolve();
  await new Promise(r => setTimeout(r, 10));
  assert.equal(other.state.phase, 'closed');
  assert.deepEqual(other.state.kpis, []);
});

test('KPI and audit lines use pt-BR values and labels, never raw codes or units', () => {
  assert.equal(kpiLine({ namePt: 'Gasto com combustível', status: 'COMPUTED', displayValue: '24000', unit: 'centavos', sampleSmall: false, insufficiencyReason: '' }), 'Gasto com combustível: R$ 240,00');
  assert.equal(kpiLine({ namePt: 'Volume por produto', status: 'COMPUTED', displayValue: '60000', unit: 'mL', sampleSmall: true, insufficiencyReason: '' }), 'Volume por produto: 60 L (amostra reduzida)');
  const insufficient = kpiLine({ namePt: 'Consumo (km/L)', status: 'INSUFFICIENT_DATA', displayValue: '', unit: 'km/L', sampleSmall: false, insufficiencyReason: 'NO_CLOSED_INTERVAL' });
  assert.match(insufficient, /sem dados suficientes — ainda não há intervalo fechado/);
  assert.doesNotMatch(insufficient, /NO_CLOSED_INTERVAL|INSUFFICIENT/);
  assert.equal(auditArea('stock.tank.saved'), 'Estoque interno');
  assert.equal(auditArea('unregistered.private.action'), 'Operação da empresa');
  const coded = auditLine({ action: 'membership.assignment.created', reason: 'member.authorized', occurredAt: '2026-11-28T15:04:05Z' });
  assert.match(coded, /· Pessoas e acessos$/);
  assert.doesNotMatch(coded, /member\.authorized|T15:04/);
  assert.match(auditLine({ action: 'settings.changed', reason: 'Ajuste do prazo de fechamento', occurredAt: '2026-11-28T15:04:05Z' }), /· Configurações · Ajuste do prazo de fechamento$/);
});

test('IND-001/008: an exact pending balance is never silently counted as approved', async () => {
  const { IntelligenceApi } = await load('intelligence');
  const indicator = { indicator_id: 'IND-008', status: 'COMPUTED', name_pt: 'Custo operacional total',
    unit: 'centavos', approved_count: 2, pending_count: 1, excluded_count: 3,
    display_value: '9007199254740993', pending_centavos: '1225', sample_small: false };
  const response = { data_mode: 'SYNTHETIC', overview: { dimension: 'ORG', include_pending: false, values: [indicator] } };
  const api = new IntelligenceApi({ privatePost: async () => response });
  const read = () => api.kpiOverview('org', 'ORG', false);
  const line = kpiLine((await read()).values[0]);
  assert.match(line, /90\.071\.992\.547\.409,93/);
  assert.match(line, /2 aprovados/);
  assert.match(line, /1 pendente .*12,25/);
  assert.match(line, /3 excluídos/);
  for (const invalid of [{ pending_count: -1 }, { pending_centavos: '12.34' }, { display_value: 'NaN' },
    { sample_small: 'false' }, { approved_count: 1.5 }]) {
    response.overview.values = [{ ...indicator, ...invalid }];
    await assert.rejects(read);
  }
  response.overview.values = [indicator];
  response.overview.include_pending = true;
  await assert.rejects(read);
  response.overview.include_pending = false;
  response.overview.dimension = 'ASSET';
  await assert.rejects(read);
});

test('IND-003: retain hundredths and distinguish intervals from unreviewed evidence', () => {
  const line = kpiLine({ indicatorId: 'IND-003', namePt: 'Consumo', status: 'COMPUTED', displayValue: '9.87',
    unit: 'km/L', approvedCount: 1, excludedCount: 2, sampleSmall: true });
  assert.match(line, /9,87 km\/L/);
  assert.match(line, /1 intervalo fechado/);
  assert.match(line, /2 excluídos/);
});

const fleetID = '00000000-0000-4000-8000-000000000030';
const unitID = '00000000-0000-4000-8000-000000000031';

test('a filtered overview requires an exact target and the same scope in the response', async () => {
  const { IntelligenceApi } = await load('intelligence');
  const calls = [];
  const overview = { dimension: 'ASSET', dimension_id: fleetID, include_pending: false, values: [] };
  const api = new IntelligenceApi({ privatePost: async (_url, payload) => {
    calls.push(payload);
    return { data_mode: 'SYNTHETIC', overview };
  } });
  await assert.rejects(api.kpiOverview('org', 'ASSET', false), ApiError);
  await assert.rejects(api.kpiOverview('org', 'UNIT', false, 'invalid'), ApiError);
  await assert.rejects(api.kpiOverview('org', 'ORG', false, fleetID), ApiError);
  assert.equal(calls.length, 0);
  await api.kpiOverview('org', 'ASSET', false, fleetID);
  assert.deepEqual(calls, [{ dimension: 'ASSET', dimension_id: fleetID, include_pending: false }]);
  overview.dimension_id = unitID;
  await assert.rejects(api.kpiOverview('org', 'ASSET', false, fleetID), ApiError);
  delete overview.dimension_id;
  await assert.rejects(api.kpiOverview('org', 'ASSET', false, fleetID), ApiError);
});

test('scoping clears totals, paginates authorized choices and drops late reads across companies', async () => {
  const calls = [], gate = deferred();
  const ctrl = new IntelligenceController(stubSource({
    async kpiOverview(org, dimension, pending, id) {
      calls.push([dimension, id]);
      return { values: [{ displayValue: dimension }] };
    },
    async targets(org, dimension, cursor, signal) {
      calls.push([dimension, cursor]);
      if (dimension === 'UNIT') { await gate.promise; assert.equal(signal.aborted, true); }
      return { items: [{ id: cursor ? unitID : fleetID, name: 'Frota' }], nextCursor: cursor ? '' : 'next' };
    },
  }).source, () => {});
  const next = () => new Promise(resolve => setImmediate(resolve));
  ctrl.select(authority(['kpi.dashboard.read','fleet.asset.read','org.structure.manage']));
  await next();
  ctrl.setFilters('ASSET', false);
  assert.deepEqual(ctrl.state.kpis, []);
  await next();
  assert.equal(ctrl.state.targets.length, 1);
  await ctrl.moreTargets();
  assert.equal(ctrl.state.targets.length, 2);
  ctrl.setFilters('ASSET', true, fleetID);
  await next();
  assert.deepEqual(calls, [['ORG',''], ['ASSET',''], ['ASSET','next'], ['ASSET',fleetID]]);
  assert.equal(ctrl.state.kpis[0].displayValue, 'ASSET');
  ctrl.setFilters('UNIT', false);
  ctrl.select(authority(['kpi.dashboard.read']));
  gate.resolve();
  await next();
  ctrl.setFilters('UNIT', false);
  assert.deepEqual(ctrl.state.targets, []);
  assert.equal(ctrl.state.dimension, 'ORG');
  assert.equal(calls.length, 6);
});

test('activation counts only server-confirmed work and omits inaccessible or unknown metrics', async () => {
  const { IntelligenceApi } = await load('intelligence');
  const { activationRows } = await load('intelligencepanel');
  const activation = { invitations_issued: 3, invitations_accepted: 2, missions_created: 4, missions_completed: 1,
    seconds_to_first_completed_mission: 3710, sync_accepted: 10, sync_rejected: 0, sync_sent_to_review: 1 };
  const overview = { dimension: 'ORG', include_pending: false, values: [], activation };
  const api = new IntelligenceApi({privatePost: async () => ({ data_mode: 'SYNTHETIC', overview })});
  const loadRows = async () => activationRows((await api.kpiOverview('org', 'ORG', false)).activation);
  assert.deepEqual(await loadRows(), [
    ['Convites aceitos', '2 de 3 emitidos'], ['Missões concluídas', '1 de 4 criadas'],
    ['Da criação da empresa à primeira missão concluída', '1 h 1 min'],
    ['Envios aceitos', '10'], ['Envios recusados', '0'], ['Encaminhados para revisão', '1'],
  ]);
  overview.activation = {sync_accepted: 4, sync_rejected: 2, sync_sent_to_review: 2, sync_pending_review: 1};
  assert.equal((await loadRows()).length, 4);
  for (const invalid of [{invitations_issued: 0, invitations_accepted: 1}, {sync_accepted: null},
    {missions_completed: -1}, {missions_created: 1, missions_completed: 0, seconds_to_first_completed_mission: 0},
    {missions_created: 1}, {sync_accepted: 4}, {sync_pending_review: -1}]) {
    overview.activation = invalid;
    await assert.rejects(loadRows(), ApiError);
  }
  overview.dimension = 'ASSET';
  overview.dimension_id = fleetID;
  overview.activation = activation;
  await assert.rejects(api.kpiOverview('org', 'ASSET', false, fleetID), ApiError);
  delete overview.activation;
  assert.deepEqual(activationRows((await api.kpiOverview('org','ASSET',false,fleetID)).activation), []);
});

test('a finding shows the compared values in plain words and leaves unknown data out', async () => {
  const { evidenceLine, undecided, isDecision } = await load('findings');
  const at = { occurred_at: 'not a date' };
  assert.equal(evidenceLine('FT-001', { ...at, product: 'DIESEL_S10', quantity_milli: 150000, paid_centavos: 97350, minutes_between: 13 }).replace(/\u00a0/g, ' '),
    'dois registros de Diesel S10 com 150 L e R$ 973,50 · 13 min entre eles');
  assert.equal(evidenceLine('FT-002', { meter_kind: 'ODOMETER', value: 184300000, previous_value: 184700000, flags: ['READING_BELOW_PREVIOUS', '<b>'] }),
    'leitura de 184.300 km · anterior de 184.700 km · menor que a anterior');
  assert.match(evidenceLine('FT-003', { product: 'ETHANOL', quantity_milli: 300000, capacity_milli: 275000, product_accepted: true }), /300 L de Etanol · tanques cadastrados comportam 275 L/);
  assert.match(evidenceLine('FT-003', { product: 'ETHANOL', quantity_milli: 300000, capacity_milli: 0, product_accepted: false }), /não aceitam este produto/);
  assert.equal(evidenceLine('FT-004', { usage: 500000, quantity_milli: 200000, baseline_usage: 3600000, baseline_quantity_milli: 1050000, baseline_spans: 6, usage_unit: 'METRE' }),
    '2,50 km/L neste intervalo · 3,43 km/L nos 6 intervalos anteriores');
  assert.match(evidenceLine('FT-004', { usage: 36000, quantity_milli: 120000, usage_unit: 'SECOND' }), /^12,00 L\/h neste intervalo$/);
  assert.equal(evidenceLine('FT-009', { value: '<script>' }), '');
  assert.equal(evidenceLine('FT-004', { usage: 0, quantity_milli: 0 }), '');
  assert.deepEqual(['OPEN', 'IN_REVIEW', 'CONFIRMED', 'SUPERSEDED'].map(undecided), [true, true, false, false]);
  assert.equal(isDecision('CONFIRM') && !isDecision('toString'), true);
});
