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
  assert.equal(kpiLine({ namePt: 'Volume por produto', status: 'COMPUTED', displayValue: '60000', unit: 'mL', sampleSmall: true, insufficiencyReason: '' }), 'Volume por produto: 60 L (amostra pequena)');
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
  ctrl.select(authority(['kpi.dashboard.read','fleet.asset.read','org.settings.read']));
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

test('BR-FIND-002: a finding shows the limit that was applied and what it put in doubt', async () => {
  const { evidenceLine } = await load('findings');
  const said = (type, e) => evidenceLine(type, e).replace(/[\u00a0\u202f]/g, ' ');
  assert.match(said('FT-001', { minutes_between: 13, window_minutes: 30 }), /^13 min entre eles, com limite de 30 min$/);
  assert.equal(said('FT-001', { document_ids: ['d'], product: 'DIESEL_S10', quantity_milli: 40002, paid_centavos: 40002, first_quantity_milli: 30001, first_paid_centavos: 30001, minutes_between: 90, window_minutes: 30 }),
    'o mesmo comprovante nos dois registros · um com 30,001 L e R$ 300,01, outro com 40,002 L e R$ 400,02 · 90 min entre eles');
  assert.equal(said('FT-002', { meter_kind: 'ODOMETER', value: 185900000, previous_value: 185000000, next_value: 185950000, flags: ['IMPLAUSIBLE_RATE'], limit_per_hour: 150000, invalidates: ['CONSUMPTION_INTERVAL', 'TRIP_DISTANCE', '<b>'] }),
    'leitura de 185.900 km · anterior de 185.000 km · seguinte de 185.950 km · uso acima do plausível no intervalo · limite de 150 km por hora · um intervalo de consumo ficou sem resultado · uma viagem aprovada usa esta leitura');
  assert.match(said('FT-002', { meter_kind: 'HOUR_METER', value: 7200, flags: ['IMPLAUSIBLE_RATE'], limit_per_hour: 3600 }), /limite de 1 hora de uso por hora$/);
  assert.match(said('FT-003', { product: 'ETHANOL', quantity_milli: 300000, capacity_milli: 275000, limit_milli: 288750, product_accepted: true }), /comportam 275 L, com folga até 288,75 L$/);
  assert.match(said('FT-004', { usage: 500000, quantity_milli: 200000, baseline_usage: 3600000, baseline_quantity_milli: 1050000, baseline_spans: 6, threshold_percent: 20 }), /limite de 20% de diferença$/);
});

test('BR-FIND-006, 011: a confirmation says what happens to which record, and a decided finding keeps its note', async () => {
  const { followups, decisionLine, DECISIONS } = await load('findings');
  const { IntelligenceApi, IntelligenceController } = await load('intelligence');
  const pair = { fueling_ids: ['a', 'b'], first_at: '2026-12-10T16:42:00Z', occurred_at: '2026-12-10T16:55:00Z' };
  assert.deepEqual(followups('FT-001', pair).map(f => [f.action, f.subject]), [['AMEND', 'fueling:a'], ['VOID', 'fueling:a'], ['AMEND', 'fueling:b'], ['VOID', 'fueling:b'], ['NONE', '']]);
  assert.equal(new Set(followups('FT-001', pair).map(f => f.label)).size, 5);
  assert.deepEqual(followups('FT-002', { reading_id: 'r', fueling_ids: ['a'] }).map(f => f.label), ['Corrigir a leitura', 'Anular a leitura', 'Corrigir o abastecimento', 'Anular o abastecimento', 'Manter os registros como estão']);
  assert.deepEqual(followups('FT-001', {}).map(f => f.action), ['NONE']);
  assert.equal(decisionLine('FT-003', { fueling_ids: ['a'] }, { action: 'VOID', subject: 'fueling:a', unsupported: true }), 'próximo passo: anular o abastecimento · uma análise posterior não apontou mais esta diferença');
  assert.equal(decisionLine('FT-003', { fueling_ids: ['a'] }, { action: 'free text', subject: '', unsupported: false }), '');
  assert.deepEqual(Object.keys(DECISIONS), ['EXPLAIN', 'CONFIRM', 'FALSE_POSITIVE', 'DISMISS']);
  const sent = [];
  const api = new IntelligenceApi({ privatePost: async (path, payload) => { sent.push([path, payload]); return path.endsWith('/list') ? { findings: [{ id: 'f', finding_type: 'FT-003', state: 'CONFIRMED', followup_action: 'VOID', followup_subject: 'fueling:a', unsupported_by_run_id: 'run' }, { id: 'g' }] } : {}; } });
  assert.deepEqual((await api.listFindings('org')).findings.map(f => f.followup), [{ action: 'VOID', subject: 'fueling:a', unsupported: true }, { action: '', subject: '', unsupported: false }]);
  const controller = new IntelligenceController(api, () => {});
  controller.select({ organization: { id: 'org', name: 'A', membershipId: 'm', state: 'ACTIVE' }, permissions: ['find.finding.read', 'find.finding.resolve'] });
  await controller.refresh();
  const last = () => { const all = sent.filter(([path]) => path.endsWith('/decide')); return all[all.length - 1][1]; };
  await controller.resolveFinding('op', 'f', 1, 'CONFIRM', 'motivo', followups('FT-001', pair)[3]);
  assert.equal(last().followup_action, 'VOID'); assert.equal(last().followup_subject, 'fueling:b');
  await controller.resolveFinding('op', 'f', 1, 'CONFIRM', 'motivo', followups('FT-001', pair)[4]);
  assert.equal(last().followup_action, 'NONE'); assert.equal('followup_subject' in last(), false);
  await controller.resolveFinding('op', 'f', 1, 'DISMISS', 'motivo', followups('FT-001', pair)[3]);
  assert.equal('followup_action' in last(), false);
});

test('BR-KPI-016: every ratio says how many observations it has', () => {
  const line = (indicatorId, n, sampleSmall) => kpiLine({ indicatorId, namePt: 'X', status: 'COMPUTED', displayValue: '10', unit: '%', approvedCount: n, excludedCount: 0, insufficiencyReason: '', sampleSmall });
  assert.match(line('IND-003', 2, true), /\(amostra pequena\) · 2 intervalos fechados$/);
  assert.match(line('IND-009', 1, true), /\(amostra pequena\) · 1 período com leituras$/);
  assert.match(line('IND-012', 3, false), /^X: 10% · 3 veículos e máquinas$|^X: 10 % · 3 veículos e máquinas$/);
});

const plain = text => text.replace(/[\u00a0\u202f]/g, ' ');
const indicator = (id, name, unit, extra) => ({ indicator_id: id, name_pt: name, unit, status: 'COMPUTED', display_value: '0', numerator: 0, denominator: 0,
  approved_count: 0, pending_count: 0, excluded_count: 0, sample_small: false, method_version: 'v1', ...extra });
async function shown(overview, period) {
  const { IntelligenceApi } = await load('intelligence');
  const { detailLines, leftOutLines } = await load('kpidetails');
  const sent = [];
  const api = new IntelligenceApi({ privatePost: async (_url, payload) => { sent.push(payload); return { data_mode: 'SYNTHETIC', overview: { dimension: 'ORG', include_pending: false, ...overview } }; } });
  const answer = await api.kpiOverview('org', 'ORG', false, '', undefined, period);
  const names = new Map(answer.values.map(k => [k.indicatorId, k.namePt]));
  return { sent, answer, lines: answer.values.map(k => [kpiLine(k), ...detailLines(k, names)].map(plain)), left: answer.values.map(leftOutLines) };
}

test('BR-KPI-006: two products are two lines and never one number', async () => {
  const none = { status: 'INSUFFICIENT_DATA', display_value: undefined, insufficiency_reason: 'METHOD_UNSUPPORTED' };
  const { lines } = await shown({ values: [
    indicator('IND-002', 'Volume por produto', 'mL', { display_value: '110000', products: [
      { product: 'ARLA_32', status: 'COMPUTED', display_value: '10000', unit: 'mL', approved_count: 1, pending_count: 0, excluded_count: 0, sample_small: false },
      { product: 'CNG', status: 'COMPUTED', display_value: '12345', unit: 'milli_m3', approved_count: 2, pending_count: 1, excluded_count: 0, sample_small: false },
      { product: 'ELECTRICITY', status: 'COMPUTED', display_value: '7500', unit: 'Wh', approved_count: 1, pending_count: 0, excluded_count: 1, excluded_by: { REJECTED: 1 }, sample_small: false }] }),
    indicator('IND-003', 'Consumo (km/L)', 'km/L', { ...none, products: [
      { product: 'DIESEL_S10', status: 'COMPUTED', display_value: '10.00', unit: 'km/L', approved_count: 1, pending_count: 0, excluded_count: 2, excluded_by: { MIXED_PRODUCTS: 2 }, sample_small: true },
      { product: 'CNG', ...none, unit: 'km/L', approved_count: 0, pending_count: 0, excluded_count: 0, sample_small: false }] }),
    indicator('IND-004', 'Consumo (L/100 km)', 'L/100km', { display_value: '8.00', products: [{ product: 'DIESEL_S10', status: 'COMPUTED', display_value: '8.00', unit: 'L/100km' }] }),
  ] });
  assert.deepEqual(lines, [
    ['Volume por produto', 'ARLA 32: 10 L · 1 aprovado', 'GNV: 12,345 m³ · 2 aprovados · 1 pendente', 'Energia elétrica: 7,5 kWh · 1 aprovado · 1 excluído'],
    ['Consumo (km/L) por produto', 'Diesel S10: 10 km/L (amostra pequena) · 1 intervalo fechado · 2 excluídos: houve mais de um combustível no mesmo tanque (2)',
      'GNV: sem dados suficientes — método de cálculo não disponível para este recorte'],
    ['Consumo (L/100 km): 8 L/100 km'],
  ]);
});

test('BR-KPI-006: one product that the total does not say has its own line', async () => {
  const volume = (product, display, unit, extra) => indicator('IND-002', 'Volume por produto', 'mL', { ...extra, products: [{ product, status: 'COMPUTED', display_value: display, unit, approved_count: 1, pending_count: 0, excluded_count: 0, sample_small: false }] });
  const none = { status: 'INSUFFICIENT_DATA', display_value: undefined, insufficiency_reason: 'METHOD_UNSUPPORTED' };
  for (const [value, expected] of [
    [volume('CNG', '12000', 'milli_m3', none), ['Volume por produto', 'GNV: 12 m³ · 1 aprovado']],
    [volume('ELECTRICITY', '7500', 'Wh', none), ['Volume por produto', 'Energia elétrica: 7,5 kWh · 1 aprovado']],
    [volume('ARLA_32', '10000', 'mL', { display_value: '0' }), ['Volume por produto', 'ARLA 32: 10 L · 1 aprovado']],
    [volume('DIESEL_S10', '110000', 'mL', { display_value: '110000' }), ['Volume por produto: 110 L']],
  ]) assert.deepEqual((await shown({ values: [value] })).lines, [expected]);
});

test('IND-013..015/019: what waits is divided, with the age of the oldest', async () => {
  const day = 86400;
  const { lines } = await shown({ values: [
    indicator('IND-013', 'Registros aguardando revisão', 'count', { display_value: '4', oldest_seconds: 5 * day, groups: [
      { kind: 'FUELING', count: 3, oldest_seconds: 5 * day }, { kind: 'FUELING', returned: true, count: 1, oldest_seconds: day }, { kind: 'NEW_KIND', count: 1, oldest_seconds: 10 }] }),
    indicator('IND-014', 'Documentos não conciliados', 'count', { display_value: '1', oldest_seconds: day, groups: [{ kind: 'UNALLOCATED', count: 1, oldest_seconds: day }] }),
    indicator('IND-015', 'Envios offline aguardando decisão', 'count', { display_value: '1', oldest_seconds: 1, groups: [{ kind: 'STALE_REVISION', count: 1, oldest_seconds: 1 }] }),
    indicator('IND-019', 'Achados em aberto', 'count', { display_value: '2', oldest_seconds: 9 * day, groups: [{ kind: 'FT-001', severity: 'HIGH', count: 2, oldest_seconds: 9 * day }] }),
  ] });
  assert.deepEqual(lines, [
    ['Registros aguardando revisão: 4 · mais antigo há 5 dias', 'Abastecimentos: 3 · mais antigo há 5 dias', 'Abastecimentos, aguardando correção: 1 · mais antigo há 1 dia', 'Outro motivo: 1 · mais antigo há menos de 1 dia'],
    ['Documentos não conciliados: 1 · mais antigo há 1 dia', 'Sem lançamento ligado: 1 · mais antigo há 1 dia'],
    ['Envios offline aguardando decisão: 1 · mais antigo há menos de 1 dia', 'O registro mudou antes do envio: 1 · mais antigo há menos de 1 dia'],
    ['Achados em aberto: 2 · mais antigo há 9 dias', 'Possível abastecimento duplicado, prioridade alta: 2 · mais antigo há 9 dias'],
  ]);
});

test('IND-009/010: the vehicles left out are named with what each one misses', async () => {
  const one = { asset_id: fleetID, name: 'Caminhão', identifier: 'ABC1D23', reason: 'NO_DISTANCE_BASIS' };
  const { left } = await shown({ values: [
    indicator('IND-009', 'Custo operacional por km', 'centavos/km', { left_out_count: 1, left_out: [one] }),
    indicator('IND-010', 'Custo operacional por hora', 'centavos/h', { left_out_count: 3, left_out: [{ ...one, identifier: '', reason: 'METER_GAP' }] }),
    indicator('IND-017', 'Distância percorrida', 'm', {}),
  ] });
  assert.deepEqual(left, [
    { title: '1 veículo ou máquina fora desta conta', lines: ['Caminhão · ABC1D23 — faltam leituras de hodômetro válidas'] },
    { title: '3 veículos ou máquinas fora desta conta', lines: ['Caminhão — faltam leituras na troca de medidor', 'e mais 2'] },
    null,
  ]);
});

test('BR-KPI-007, IND-020: the days, the zone and the instant are shown, and a change says both sides', async () => {
  const { basisLine } = await load('kpidetails');
  const basis = { period_start: '2026-12-01', period_end: '2026-12-31', time_zone: 'America/Porto_Velho', computed_at: '2027-01-01T10:00:00Z', previous_start: '2026-10-31', previous_end: '2026-11-30' };
  const period = { start: '2026-12-01', end: '2026-12-31', compare: true };
  const values = [indicator('IND-008', 'Custo operacional total', 'centavos', { display_value: '4500' }),
    indicator('IND-020', 'Variação', '%', { status: 'INSUFFICIENT_DATA', display_value: undefined, insufficiency_reason: 'METHOD_UNSUPPORTED', changes: [
      { indicator_id: 'IND-008', status: 'COMPUTED', percent: '50.0', current_value: '4500', previous_value: '3000', unit: 'centavos', sample_small: false },
      { indicator_id: 'IND-002', product: 'ETHANOL', status: 'INSUFFICIENT_DATA', insufficiency_reason: 'ZERO_BASELINE', current_value: '50000', previous_value: '0', unit: 'mL', sample_small: false }] })];
  const { sent, answer, lines } = await shown({ basis, values }, period);
  assert.deepEqual(sent, [{ dimension: 'ORG', include_pending: false, period_start: '2026-12-01', period_end: '2026-12-31', compare_previous: true }]);
  assert.deepEqual(lines[1], ['Variação contra o período anterior', 'Custo operacional total: +50% · R$ 30,00 antes, R$ 45,00 agora', 'Indicador, Etanol: sem comparação — o período de comparação é zero']);
  assert.match(basisLine(answer.basis), /^Registros de 01\/12\/2026 a 31\/12\/2026 · dias no horário de Porto Velho · calculado em /);
  assert.match(basisLine({ ...answer.basis, start: '', end: '' }), /^Registros de todo o período · /);
  // An answer for other days is never shown as the one asked for.
  await assert.rejects(shown({ basis, values }), ApiError);
  for (const broken of [{ time_zone: '' }, { computed_at: 'x' }, { period_start: '01/12/2026' }]) await assert.rejects(shown({ basis: { ...basis, ...broken }, values }, period), ApiError);
});

test('an inverted period is refused here and asks nothing', async () => {
  const asked = [];
  const ctrl = new IntelligenceController(stubSource({ async kpiOverview(_org, _dimension, _pending, _id, _signal, period) { asked.push(period); return { values: [] }; } }).source, () => {});
  ctrl.select(authority(['kpi.dashboard.read']));
  await new Promise(r => setTimeout(r, 10));
  ctrl.setFilters('ORG', false, '', { start: '2026-12-31', end: '2026-12-01', compare: false });
  await new Promise(r => setTimeout(r, 10));
  assert.match(ctrl.state.message, /fim do período/);
  ctrl.setFilters('ORG', false, '', { start: '2026-12-01', end: '2026-12-31', compare: true });
  await new Promise(r => setTimeout(r, 10));
  assert.deepEqual(asked, [{ start: '', end: '', compare: false }, { start: '2026-12-01', end: '2026-12-31', compare: true }]);
});

test('BR-KPI-014: no text of the indicators and findings calls a price difference a loss or a saving', async () => {
  const fs = await import('node:fs');
  const sources = ['intelligence', 'intelligencepanel', 'kpidetails', 'findings', 'findinglimits', 'findinglimitpanel', 'fleetplanning', 'fleetplanningpanel'];
  for (const name of sources) {
    const code = fs.readFileSync(new URL(`../src/${name}.ts`, import.meta.url), 'utf8').toLowerCase();
    for (const word of ['perda', 'perdeu', 'prejuízo', 'economi', 'desperd', 'sobrepre', 'pagou a mais', 'pago a mais']) assert.ok(!code.includes(word), `${name}: ${word}`);
  }
  assert.equal(kpiLine({ indicatorId: 'IND-016', namePt: 'Diferença em relação à referência (1 de 2 comparados)', status: 'COMPUTED', displayValue: '4000', unit: 'centavos', approvedCount: 1, excludedCount: 0 }).replace(/\u00a0/g, ' '),
    'Diferença em relação à referência (1 de 2 comparados): R$ 40,00');
});

test('IND-016: show one named source, both signed totals and the coverage together', async () => {
  const value = (extra = {}) => indicator('IND-016', 'Diferença em relação à referência (2 de 3 comparados)', 'centavos',
    { reference_source: 'OFFICIAL', display_value: '3100', positive_centavos: '4000', negative_centavos: '-900', approved_count: 2, excluded_count: 1, ...extra });
  const answer = await shown({ values: [value()] });
  assert.match(answer.lines[0][0], /2 de 3 comparados.*R\$ 31,00.*Referência oficial.*Acima.*R\$ 40,00.*Abaixo.*-R\$ 9,00/);
  for (const inconsistent of [{ reference_source: 'MIXED' }, { negative_centavos: '900' }, { positive_centavos: '3999' },
    { negative_centavos: undefined }, { positive_centavos: '9999999999999999999999' }]) {
    await assert.rejects(shown({ values: [value(inconsistent)] }));
  }
});

test('FT-006 shows the source, matched units, difference and thresholds without echoing commercial terms', async () => {
  const { evidenceLine } = await load('findings');
  const evidence = { reference_source: 'COMMUNITY', effective_unit_milli: 6490, reference_unit_milli: 6090,
    unit: 'L', difference_centavos: 6000, price_threshold_percent: 5, price_min_diff_cents: 1000, terms: '<b>private</b>' };
  const text = evidenceLine('FT-006', evidence).replace(/\u00a0/g, ' ');
  assert.match(text, /6,490\/L.*comunitária.*6,090\/L.*6,57%.*60,00.*5%.*10,00/);
  assert.doesNotMatch(text, /private|prejuízo|perda|fraude/i);
  assert.equal(evidenceLine('FT-006', { ...evidence, reference_source: '__proto__' }), '');
  assert.equal(evidenceLine('FT-006', { ...evidence, reference_unit_milli: 0 }), '');
});

test('IND-014 separates exact known totals from missing totals and handles legacy servers', async () => {
  const { lines } = await shown({ values: [
    indicator('IND-014', 'Documentos não conciliados', 'count', { display_value: '6', groups: [
      { kind: 'UNALLOCATED', count: 3, oldest_seconds: 1, total_centavos: '97350', missing_totals: 1 },
      { kind: 'PARTIALLY_ALLOCATED', count: 2, oldest_seconds: 1, total_centavos: '0', missing_totals: 2 },
      { kind: 'OVER_ALLOCATED', count: 1, oldest_seconds: 1, total_centavos: '0', missing_totals: 0 },
    ] }),
  ] });
  assert.match(lines[0][1], /R\$\s973,50 em valores informados · 1 sem valor informado/);
  assert.match(lines[0][2], /2 sem valor informado/);
  assert.doesNotMatch(lines[0][2], /R\$/);
  assert.match(lines[0][3], /R\$\s0,00 em valores informados/);
});
