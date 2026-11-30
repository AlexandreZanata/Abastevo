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
