import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { AgreementsApi, AgreementsController, AGREEMENTS_NO_ACCESS, agreementsAccess } = await load('agreements');
const { ApiError } = await load('api');
const { agreementLine, authorizationLine, redemptionLine } = await load('agreementspanel');

function authority(perms) {
  return {
    accountId: '00000000-0000-4000-8000-000000000010',
    organization: { id: '00000000-0000-4000-8000-000000000001', name: 'Org', membershipId: '00000000-0000-4000-8000-000000000020' },
    permissions: perms,
  };
}

test('F7 AgreementsController loads permitted sections and keeps the one-time code', async () => {
  const calls = [];
  const source = {
    async listAgreements() {
      return { agreements: [{ id: 'a1', stationId: 's1', orgLabel: 'Transportes Vale', state: 'ACTIVE', derivedState: 'ACTIVE', revision: 2, validFrom: '2026-12-01T00:00:00Z', validUntil: '2026-12-31T23:59:59Z', conditions: 'Faturamento mensal', terms: [{ product: 'DIESEL_S10', unit: 'L', priceMilliBrl: 5999, conditions: '' }], usable: true }] };
    },
    async readAgreement() { return { agreement: null }; },
    async proposeAgreement(_org, payload) { calls.push(['propose', payload.org_label]); },
    async applyAgreement(_org, id, action, payload) { calls.push(['apply', id, action, payload.revision]); },
    async listAuthorizations() {
      return { authorizations: [{ id: 'v1', agreementId: 'a1', stationId: 's1', employeeId: 'e1', assetId: '', product: 'DIESEL_S10', unit: 'L', maxQuantityMilli: 200000, maxCentavos: 300000, validUntil: '2026-12-10T23:59:59Z', state: 'ISSUED', derivedState: 'ISSUED', failedAttempts: 0 }] };
    },
    async issueAuthorization(_org, payload) {
      calls.push(['issue', payload.max_quantity_milli]);
      return { authorization: null, code: '9f8e7d6c5b4a39281706050403020100', replayed: false };
    },
    async cancelAuthorization(_org, id, payload) { calls.push(['cancel', id, payload.reason]); },
    async listRedemptions() {
      return { redemptions: [{ id: 'r1', agreementId: 'a1', authorizationId: 'v1', stationId: 's1', employeeId: 'e1', product: 'DIESEL_S10', unit: 'L', quantityMilli: 50000, priceMilliBrl: 5999, totalCentavos: 29995, confirmedAt: '2026-12-02T10:00:00Z' }] };
    },
  };

  const ctrl = new AgreementsController(source, () => {});
  ctrl.select(authority(['agree.agreement.manage', 'agree.authorization.issue']));
  await new Promise(r => setTimeout(r, 10));
  assert.equal(ctrl.state.phase, 'ready');
  assert.equal(ctrl.state.agreements[0].orgLabel, 'Transportes Vale');
  assert.equal(ctrl.state.agreements[0].terms[0].priceMilliBrl, 5999);
  assert.equal(ctrl.state.authorizations[0].maxCentavos, 300000);
  assert.equal(ctrl.state.redemptions[0].totalCentavos, 29995);

  await ctrl.propose('00000000-0000-4000-8000-000000000001', 's1', 'Transportes Vale', '2026-12-01T00:00:00Z', '2026-12-31T23:59:59Z', [{ product: 'DIESEL_S10', unit: 'L', priceMilliBrl: 5999 }]);
  await ctrl.apply('00000000-0000-4000-8000-000000000001', 'a1', 'SUSPEND', 2, 'Revisão contratual');
  await ctrl.issue('00000000-0000-4000-8000-000000000001', 'a1', 'e1', 'DIESEL_S10', 'L', 200000, 300000, '2026-12-10T23:59:59Z');
  await ctrl.cancel('00000000-0000-4000-8000-000000000001', 'v1', 'Motorista realocado');
  assert.deepEqual(calls, [
    ['propose', 'Transportes Vale'],
    ['apply', 'a1', 'SUSPEND', 2],
    ['issue', 200000],
    ['cancel', 'v1', 'Motorista realocado'],
  ]);
  assert.equal(ctrl.state.lastCode, '9f8e7d6c5b4a39281706050403020100');
});

test('F7 AgreementsController hides sections without the F7 permissions', async () => {
  const calls = [];
  const source = {
    async listAgreements() { calls.push(['agreements']); return { agreements: [] }; },
    async readAgreement() { return { agreement: null }; },
    async proposeAgreement() {},
    async applyAgreement() {},
    async listAuthorizations() { calls.push(['authorizations']); return { authorizations: [] }; },
    async issueAuthorization() { return { authorization: null, code: '', replayed: false }; },
    async cancelAuthorization() {},
    async listRedemptions() { calls.push(['redemptions']); return { redemptions: [] }; },
  };
  const ctrl = new AgreementsController(source, () => {});
  ctrl.select(authority(['fleet.asset.read']));
  await new Promise(r => setTimeout(r, 10));
  // No agreement hint: the panel stays closed with an explanation, never "ready".
  assert.equal(ctrl.state.phase, 'closed');
  assert.equal(ctrl.state.message, AGREEMENTS_NO_ACCESS);
  assert.deepEqual(calls, []);
});

function source(overrides = {}) {
  const calls = [];
  const base = {
    async listAgreements() { calls.push('agreements'); return { agreements: [] }; },
    async readAgreement() { return { agreement: null }; },
    async proposeAgreement() {},
    async applyAgreement() {},
    async listAuthorizations() { calls.push('authorizations'); return { authorizations: [] }; },
    async issueAuthorization() { return { authorization: null, code: '', replayed: false }; },
    async cancelAuthorization() {},
    async listRedemptions() { calls.push('redemptions'); return { redemptions: [] }; },
  };
  return { calls, source: { ...base, ...overrides } };
}

test('agreement hints gate each read; the issue hint alone reads only authorizations', async () => {
  assert.deepEqual(agreementsAccess(authority(['agree.authorization.issue'])), { sections: ['authorizations'], manage: false, issue: true });
  assert.deepEqual(agreementsAccess(authority(['agree.agreement.manage'])).sections, ['agreements', 'redemptions']);
  assert.deepEqual(agreementsAccess(null).sections, []);
  const s = source();
  const ctrl = new AgreementsController(s.source, () => {});
  ctrl.select(authority(['agree.authorization.issue']));
  await new Promise(r => setTimeout(r, 10));
  assert.deepEqual(s.calls, ['authorizations']);
  assert.equal(ctrl.state.phase, 'ready');
  assert.deepEqual(ctrl.state.loaded, ['authorizations']);
  assert.match(ctrl.state.message, /atualizados/);
});

test('a failed agreement read is reported, emptied and never announced as success', async () => {
  const s = source({ async listAgreements() { throw new ApiError('denied', 'FORBIDDEN'); } });
  const ctrl = new AgreementsController(s.source, () => {});
  ctrl.state = { ...ctrl.state, agreements: [{ id: 'stale' }] };
  ctrl.select(authority(['agree.agreement.manage', 'agree.authorization.issue']));
  await new Promise(r => setTimeout(r, 10));
  assert.equal(ctrl.state.phase, 'failed');
  assert.deepEqual(ctrl.state.failed, ['agreements']);
  assert.deepEqual(ctrl.state.loaded, ['redemptions', 'authorizations']);
  assert.deepEqual(ctrl.state.agreements, []);
  assert.doesNotMatch(ctrl.state.message, /atualizados/);
  assert.match(ctrl.state.message, /convênios/);
});

test('an expired session during an agreement read hands the session back and clears the panel', async () => {
  let lost = '';
  const s = source({ async listAgreements() { throw new ApiError('unauthenticated'); } });
  const ctrl = new AgreementsController(s.source, () => {}, message => { lost = message; });
  ctrl.select(authority(['agree.agreement.manage']));
  await new Promise(r => setTimeout(r, 10));
  assert.match(lost, /Sessão encerrada/);
  assert.equal(ctrl.state.phase, 'closed');
  assert.equal(ctrl.state.authority, null);
});

test('a late agreement read after the scope changed is discarded', async () => {
  const gate = deferred();
  const s = source({ async listAgreements() { await gate.promise; return { agreements: [{ id: 'late' }] }; } });
  const ctrl = new AgreementsController(s.source, () => {});
  ctrl.select(authority(['agree.agreement.manage']));
  ctrl.clear();
  gate.resolve();
  await new Promise(r => setTimeout(r, 10));
  assert.equal(ctrl.state.phase, 'closed');
  assert.deepEqual(ctrl.state.agreements, []);
});

test('agreement lines show pt-BR labels, money and dates, never raw codes or integer units', () => {
  const line = agreementLine({ id: 'a1', stationId: 's1', orgLabel: 'Transportes Vale', state: 'ACTIVE', derivedState: 'ACTIVE', revision: 2, validFrom: '2026-12-01T03:00:00Z', validUntil: '2026-12-31T23:59:59Z', conditions: '', terms: [{ product: 'DIESEL_S10', unit: 'L', priceMilliBrl: 5999, conditions: '' }], usable: true });
  assert.match(line, /Diesel S10 a R\$\s5,999\/L/);
  assert.match(line, /Ativo/);
  const auth = authorizationLine({ id: 'v1', agreementId: 'a1', stationId: 's1', employeeId: 'e1', assetId: '', product: 'ETHANOL', unit: 'L', maxQuantityMilli: 200000, maxCentavos: 300000, validUntil: '2026-12-10T23:59:59Z', state: 'ISSUED', derivedState: 'ISSUED', failedAttempts: 0 });
  assert.match(auth, /Etanol · Emitida · até 200 L e R\$\s3\.000,00/);
  const redemption = redemptionLine({ id: 'r1', agreementId: 'a1', authorizationId: 'v1', stationId: 's1', employeeId: 'e1', product: 'DIESEL_S10', unit: 'L', quantityMilli: 50000, priceMilliBrl: 5999, totalCentavos: 29995, confirmedAt: '2026-12-02T10:00:00Z' });
  assert.match(redemption, /50 L a R\$\s5,999\/L · total R\$\s299,95/);
  for (const text of [line, auth, redemption]) assert.doesNotMatch(text, /DIESEL_S10|ETHANOL|ISSUED|ACTIVE|milli|centavos|T\d\d:\d\d/);
});

test('an unanswered agreement command keeps its operation; a different request gets a new one', async () => {
  const sent = []; let answered = false;
  const s = source({ async applyAgreement(_org, id, action, body) { sent.push([id, action, body]); if (!answered) throw new ApiError('unavailable'); return { agreement: null, replayed: true }; } });
  const ctrl = new AgreementsController(s.source, () => {});
  ctrl.select(authority(['agree.agreement.manage']));
  await new Promise(r => setTimeout(r, 10));
  const org = '00000000-0000-4000-8000-000000000001';
  assert.equal(await ctrl.apply(org, 'a1', 'SUSPEND', 2, 'Revisão contratual'), false);
  answered = true;
  assert.equal(await ctrl.apply(org, 'a1', 'SUSPEND', 2, 'Revisão contratual'), true);
  assert.equal(await ctrl.apply(org, 'a2', 'SUSPEND', 2, 'Revisão contratual'), true);
  assert.equal(sent[0][2].operation_id, sent[1][2].operation_id);
  assert.notEqual(sent[1][2].operation_id, sent[2][2].operation_id);
  assert.equal(sent[2][2].schema_version, 1);
});

test('a station is found by its exact CNPJ and a repeated authorization never shows a code', async () => {
  const id = '00000000-0000-4000-8000-000000000077', cnpj = '12345678000195', asked = [];
  const answers = { station_id: id, display_name: 'Posto Exemplo', cnpj_normalized: cnpj };
  const api = new AgreementsApi({ async publicStation(value) { asked.push(value); return answers; }, async privatePost() { return {}; } });
  assert.deepEqual(await api.findStation(cnpj), { id, name: 'Posto Exemplo', cnpj });
  answers.cnpj_normalized = '99999999000199';
  await assert.rejects(api.findStation(cnpj), { kind: 'unavailable' });
  assert.deepEqual(asked, [cnpj, cnpj]);

  const s = source({ async issueAuthorization() { return { authorization: null, code: 'must-not-show', replayed: true }; }, async findStation() { throw new ApiError('denied', 'NOT_FOUND'); } });
  const ctrl = new AgreementsController(s.source, () => {});
  ctrl.select(authority(['agree.agreement.manage', 'agree.authorization.issue']));
  await new Promise(r => setTimeout(r, 10));
  await ctrl.issue('00000000-0000-4000-8000-000000000001', 'a1', 'e1', 'DIESEL_S10', 'L', 1, 1, '2026-12-10T23:59:59Z');
  assert.equal(ctrl.state.lastCode, ''); assert.match(ctrl.state.message, /já tinha sido emitida/);
  await ctrl.find(cnpj);
  assert.equal(ctrl.state.station, null); assert.match(ctrl.state.message, /Nenhum posto/);
});

test('search reaches employee 1001 on the server, pages homonyms and cancels on organization change', async () => {
  const { uuid } = await import('./support.mjs');
  const people = Array.from({length: 1001}, (_, i) => ({ id: uuid(i+1), display_name: 'Alex Silva', registration_number: 'M'+(i+1),
    state: 'ACTIVE', access_state: 'ACTIVE', profile_revision: 1, home_unit_id: '', work_email: '', work_phone: '', job_title: '' }));
  const calls = [], pending = deferred();
  const api = new AgreementsApi({ async privatePost(path, body, signal) {
    if (!path.endsWith('employees/list')) return {};
    calls.push({body,signal});
    if (body.search === 'pending') return pending.promise;
    const start = Number(body.cursor || 0), list=people.filter(p => !body.search || p.registration_number === body.search);
    return {items:list.slice(start,start+50),next_cursor:start+50<list.length?String(start+50):''};
  }});
  const ctrl = new AgreementsController(api, () => {});
  ctrl.select(authority(['agree.agreement.manage','agree.authorization.issue','idn.employee.read']));
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(calls.length,1);
  assert.match(ctrl.state.employees[1].name,/M2$/);
  await ctrl.searchEmployees('',true);
  assert.equal(calls[1].body.cursor,'50');
  assert.equal(ctrl.state.employees[0].id,uuid(51));
  await ctrl.searchEmployees(' M1001 ');
  assert.deepEqual(ctrl.state.employees,[{id:uuid(1001),name:'Alex Silva · M1001'}]);
  const searching = ctrl.searchEmployees('pending');
  ctrl.select(authority(['agree.authorization.issue']));
  assert.ok(calls.at(-1).signal.aborted);
  pending.resolve({items:[people[0]],next_cursor:''});
  await searching;
  assert.deepEqual(ctrl.state.employees,[]);
});

test('a declaration alone does not verify the company for agreements', async () => {
  const s = source({ async proposeAgreement() { throw new ApiError('conflict', 'LEGAL_ENTITY_NOT_VERIFIED'); } });
  const ctrl = new AgreementsController(s.source, () => {});
  const actor = authority(['agree.agreement.manage']);
  ctrl.select(actor);
  await new Promise(resolve => setTimeout(resolve, 10));
  await ctrl.propose(actor.organization.id, 's1', 'Synthetic name', '2026-12-01T00:00:00Z', '2026-12-31T23:59:59Z', [{ product: 'DIESEL_S10', unit: 'L', priceMilliBrl: 5999 }]);
  assert.equal(ctrl.state.phase, 'failed');
  assert.match(ctrl.state.message, /entidade legal verificada/i);
  assert.match(ctrl.state.message, /declara/i);
  assert.equal(ctrl.state.lastCode, '');
});
