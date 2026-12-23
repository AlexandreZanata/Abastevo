import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { companyDay, dayProblem } = await load('companyday');
const { CurrentMemberships } = await load('company');
const { Advances } = await load('advances');
const { Payables } = await load('payables');
const { Reimbursements } = await load('reimbursements');
const org = uuid(1), account = uuid(5), member = uuid(6);

// BUC-EMP-423: 00:30 of 23/12 in Brasília is still 22/12 in Manaus.
const night = new Date('2026-12-23T03:30:00Z');
test('today is the day of the company, wherever the device is', () => {
  for (const [zone, day] of [['America/Sao_Paulo', '2026-12-23'], ['America/Manaus', '2026-12-22'], ['America/Rio_Branco', '2026-12-22'], ['America/Noronha', '2026-12-23']]) {
    assert.equal(companyDay(zone, night), day, zone);
  }
  assert.equal(companyDay('America/Manaus', new Date('2027-01-01T03:59:59Z')), '2026-12-31');
  assert.equal(companyDay('America/Manaus', new Date('2027-01-01T04:00:00Z')), '2027-01-01');
});
test('an older server names no zone and the day of the device is offered', () => {
  const local = [night.getFullYear(), night.getMonth() + 1, night.getDate()].map(n => String(n).padStart(2, '0')).join('-');
  for (const zone of [undefined, '', 'Not/AZone']) assert.equal(companyDay(zone, night), local, String(zone));
});
test('each wrong day has its own explanation', () => {
  assert.equal(dayProblem('2026-12-22', '2026-12-10', '2026-12-22', 'cedo'), '');
  assert.equal(dayProblem('2026-12-10', '2026-12-10', '2026-12-22', 'cedo'), '');
  assert.match(dayProblem('', '2026-12-10', '2026-12-22', 'cedo'), /Informe a data/);
  assert.match(dayProblem('2026-12-23', '2026-12-10', '2026-12-22', 'cedo'), /ainda é dia 22\/12\/2026/);
  assert.equal(dayProblem('2026-12-09', '2026-12-10', '2026-12-22', 'cedo'), 'cedo');
});
test('the company context names the zone and only a real one is used', async () => {
  const organization = { id: org, membership_id: member, name: 'Empresa A', data_mode: 'SYNTHETIC', state: 'ACTIVE', suspension_reason: '' };
  for (const [sent, kept] of [['America/Manaus', 'America/Manaus'], [undefined, undefined], ['', undefined], [7, undefined], ['Not/AZone', undefined]]) {
    const source = new CurrentMemberships({ async privatePost(path) {
      return path.endsWith('/list') ? { account_id: account, organizations: [organization], next_after_org_id: '' }
        : { account_id: account, organization, permissions: [], invitation_grants: [], invitation_validity_days: 7, time_zone: sent };
    } });
    const signal = new AbortController().signal;
    await source.list(account, signal);
    assert.equal((await source.authorize(account, org, signal)).timeZone, kept, String(sent));
  }
});

const RECORD = 'fin.payment.record', PEOPLE = 'idn.employee.read', person = uuid(8), id = uuid(2), op = uuid(20), cost = uuid(3), supplier = uuid(9);
const authority = { accountId: account, organization: { id: org, name: 'Empresa A', membershipId: member }, permissions: [RECORD, PEOPLE], timeZone: 'America/Manaus' };
const at = '2026-12-11T10:00:00Z', page = items => ({ data_mode: 'SYNTHETIC', items, open_records: items.length, open_centavos: '50000', next_cursor: '' });
const advance = { advance_id: id, employee_id: person, employee_name: 'Pessoa sintética', given_on: '2026-12-10', state: 'PAID', revision: 1, given_centavos: '50000', settled_centavos: '0', returned_centavos: '0', open_centavos: '50000', employee_open_centavos: '50000' };
const given = { entry_id: id, kind: 'GIVEN', part: 'GIVEN', amount_centavos: '50000', happened_on: '2026-12-10', method: 'PIX', note: 'Viagem a Santos', recorded_at: at };
const reimbursement = { expense_id: id, source: 'DIRECT', category: 'TOLL', asset_id: uuid(7), reporting_day: '2026-12-10', employee_id: person, employee_name: 'Pessoa sintética', state: 'OPEN', revision: 1, due_centavos: '50000', paid_centavos: '0', remaining_centavos: '50000' };
const payable = { payable_id: id, supplier_id: supplier, supplier_name: 'Posto sintético', document_number: '', due_on: '', overdue: false, state: 'OPEN', revision: 1, expenses: 1, owed_centavos: '50000', paid_centavos: '0', remaining_centavos: '50000', supplier_open_centavos: '50000' };
const line = { expense_id: cost, source: 'DIRECT', category: 'TOLL', asset_id: uuid(7), reporting_day: '2026-12-10', amount_centavos: '50000' };
const recorded = { entry_id: id, kind: 'RECORDED', note: '', recorded_at: at };
const employee = { id: person, state: 'ACTIVE', access_state: 'ACTIVE', profile_revision: 1, display_name: 'Pessoa sintética', registration_number: '001', home_unit_id: '', work_email: '', work_phone: '', job_title: '' };
const typed = { amount: '10,00', day: '2026-12-22', method: 'PIX', note: '' };
const giving = async c => { await c.people(); }, opened = async c => { await c.list(...(c instanceof Payables ? [false] : [false, false])); await c.open(id); };
const forms = [
  ['given_on', Advances, giving, (c, day) => c.give({ employee: person, amount: '10,00', day, method: 'PIX', reason: 'Viagem' }, op), c => c.state.giving],
  ['returned_on', Advances, opened, (c, day) => c.giveBack({ ...typed, day }, op), c => c.state.detail],
  ['paid_on', Reimbursements, opened, (c, day) => c.pay({ ...typed, day }, op), c => c.state.detail],
  ['paid_on', Payables, opened, (c, day) => c.pay({ ...typed, day }, op), c => c.state.detail],
];
function server(refusal, sent) {
  return async (path, body) => {
    if (body.operation_id) { sent.push(body); throw refusal; }
    if (path.endsWith('/employees/list')) return { items: [employee], next_cursor: '' };
    if (path.includes('/suppliers/')) return { data_mode: 'SYNTHETIC', items: [], next_cursor: '' };
    const read = path.endsWith('/read');
    if (path.includes('/advances/')) return read ? { ...advance, entries: [given], costs: [], more_costs: false } : page([advance]);
    if (path.includes('/reimbursements/')) return read ? { ...reimbursement, entries: [] } : page([reimbursement]);
    return read ? { ...payable, lines: [line], entries: [recorded] } : { ...page([payable]), overdue_records: 0, overdue_centavos: '0' };
  };
}
for (const [field, Type, prepare, write, form] of forms) {
  const name = Type.name + ' ' + field;
  const open = async refusal => {
    const sent = [], c = new Type({ privatePost: server(refusal, sent) }, () => {}, () => {}, () => night);
    c.select(authority); await prepare(c); assert.ok(form(c), name + ': ' + c.state.message);
    return { c, sent };
  };
  test(name + ': a later day than the company is in is never sent', async () => {
    const { c, sent } = await open(new ApiError('invalid', 'VALIDATION_FAILED'));
    assert.equal(c.today, '2026-12-22');
    await write(c, '2026-12-23'); assert.equal(sent.length, 0); assert.match(c.state.message, /data/);
    await write(c, '2026-12-22'); assert.equal(sent.length, 1);
  });
  test(name + ': a refused day keeps the form and says which field', async () => {
    for (const reason of ['AFTER_TODAY', 'TOO_EARLY']) {
      const { c } = await open(new ApiError('invalid', 'VALIDATION_FAILED', [field], null, { reasons: { [field]: reason } }));
      const before = form(c);
      await write(c, '2026-12-22');
      assert.equal(c.refusedDay, reason); assert.equal(form(c), before, 'the form was lost'); assert.equal(c.state.busy, false); assert.equal(c.retryable, false);
      assert.match(c.state.message, /Nada foi registrado/);
      await write(c, '2026-12-22'); assert.equal(c.refusedDay, reason, 'a second try is judged again');
      c.select(authority); assert.equal(c.refusedDay, '');
    }
  });
  test(name + ': another refusal keeps the form and blames no day; a conflict reads again', async () => {
    const { c } = await open(new ApiError('invalid', 'VALIDATION_FAILED'));
    await write(c, '2026-12-22'); assert.equal(c.refusedDay, ''); assert.ok(form(c)); assert.match(c.state.message, /recusou os dados/);
    const stale = (await open(new ApiError('conflict', 'CONFLICT'))).c;
    await write(stale, '2026-12-22'); assert.ok(!form(stale)); assert.match(stale.state.message, /mudou/);
  });
}
test('the refusal of a day is read only as a registered code', () => {
  for (const field of ['given_on', 'returned_on', 'paid_on']) {
    const named = new ApiError('invalid', 'VALIDATION_FAILED', [field], null, { reasons: { [field]: 'AFTER_TODAY' } });
    assert.deepEqual([named.fields, named.reasons], [[field], { [field]: 'AFTER_TODAY' }]);
  }
  assert.deepEqual(new ApiError('invalid', 'VALIDATION_FAILED', ['paid_on'], null, { reasons: { paid_on: 'private text' } }).reasons, {});
});
