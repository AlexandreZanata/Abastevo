import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi } = await load('api');
const { IntelligenceApi } = await load('intelligence');
const { AgreementsApi } = await load('agreements');

const csrf = 'abv_company_csrf_' + 'a'.repeat(64);
const now = Date.parse('2026-11-28T18:00:00Z');
const view = { account_id: uuid(1), authenticated_at: new Date(now).toISOString(), expires_at: new Date(now + 8 * 3600_000).toISOString() };
const proof = { account: { account_id: uuid(1) }, session: { family_id: uuid(2), access_token: 'synthetic-access' } };
async function signedIn(withOverview = false) {
  const calls = [];
  const api = new CompanyApi(async (path, init) => {
    calls.push(path);
    if (path.endsWith('/session/read') && init.headers['X-CSRF'] === undefined) return json({ error: { code: 'UNAUTHENTICATED' } }, 401);
    if (path.endsWith('/keys/login')) return json(proof);
    if (path.includes('/org-access/session/')) return json({ ...view, csrf_token: csrf });
    if (withOverview && path.endsWith('/stock/tanks/list')) return json({data_mode:'SYNTHETIC',tanks:[]});
    if (withOverview && path.endsWith('/intelligence/kpis/overview')) {
      return json({ data_mode: 'SYNTHETIC', overview: { dimension: 'ORG', include_pending: false, values: [] } });
    }
    return json({});
  }, () => now);
  await api.signIn('synthetic-key');
  calls.length = 0;
  return { api, calls };
}
const org = uuid(10), id = uuid(11);

// Exactly the paths intelligence.ts and agreements.ts send.
const ACCEPTED = [
  `/v1/orgs/${org}/intelligence/kpis/overview`, `/v1/orgs/${org}/intelligence/findings/list`, `/v1/orgs/${org}/intelligence/findings/decide`,
  `/v1/orgs/${org}/audit/events/list`, `/v1/orgs/${org}/maintenance/plans/list`, `/v1/orgs/${org}/maintenance/work-orders/list`,
  `/v1/orgs/${org}/maintenance/work-orders/save`, `/v1/orgs/${org}/stock/tanks/list`, `/v1/orgs/${org}/stock/tanks/save`,
  `/v1/orgs/${org}/stock/movements/list`, `/v1/orgs/${org}/stock/movements/record`, `/v1/orgs/${org}/consolidation/grants/list`,
  `/v1/orgs/${org}/station-agreements/list`, `/v1/orgs/${org}/station-agreements/propose`, `/v1/orgs/${org}/station-agreements/${id}/read`,
  `/v1/orgs/${org}/station-agreements/${id}/suspend`, `/v1/orgs/${org}/station-agreements/${id}/end`,
  `/v1/orgs/${org}/fueling-authorizations/list`, `/v1/orgs/${org}/fueling-authorizations/issue`, `/v1/orgs/${org}/fueling-authorizations/${id}/cancel`,
  `/v1/orgs/${org}/fueling-redemptions/list`,
];
const SUPPLIERS = ['create','list','names/list',id+'/update',id+'/archive'].map(path=>'/v1/orgs/'+org+'/fleet/suppliers/'+path);
const CONSUMPTION = ['/v1/orgs/'+org+'/intelligence/consumption/read'];
const DELEGATIONS = ['list','create',id+'/revoke'].map(path=>'/v1/orgs/'+org+'/delegations/'+path);
const MAINTENANCE = ['plans/save','work-orders/review/list','work-orders/review/decide'].map(path=>'/v1/orgs/'+org+'/maintenance/'+path);
const TRIPS = ['list',id+'/read'].map(path=>'/v1/orgs/'+org+'/trips/'+path);
// Near misses: unused server routes, other planes, suffixes, queries and traversal.
const REFUSED = [
  `/v1/orgs/${org}/intelligence/kpis/overviews`, `/v1/orgs/${org}/intelligence/findings/review/list`, `/v1/orgs/${org}/intelligence/settings/delete`,
  `/v1/orgs/${org}/audit/events/list?limit=500`, `/v1/orgs/${org}/audit/events/export`, `/v1/orgs/${org}/maintenance/plans/save/`,
  `/v1/orgs/${org}/maintenance/work-orders/review/decides`, `/v1/orgs/${org}/maintenance/work-orders/review/list?all`, `/v1/orgs/${org}/maintenance/requests/mine`, `/v1/orgs/${org}/stock/movements/list/`, `/v1/orgs/${org}/stock/movements/lists`,
  `/v1/orgs/${org}/trips/mine/list`, `/v1/orgs/${org}/trips/${id}/read/`, `/v1/orgs/${org}/trips/read`, `/v1/orgs/${org}/trips/lists`,
  `/v1/orgs/${org}/fleet/suppliers/${id}/delete`, `/v1/orgs/${org}/fleet/suppliers/names`, `/v1/orgs/${org}/fleet/suppliers/list/`, `/v1/orgs/${org}/fleet/suppliers/${id}`,
  `/v1/orgs/${org}/delegations/${id}`, `/v1/orgs/${org}/delegations/${id}/extend`, `/v1/orgs/${org}/delegations/revoke`, `/v1/orgs/${org}/delegations/list/`, `/v1/orgs/${org}/delegations/not-an-identifier/revoke`,
  `/v1/orgs/${org}/stock/tanks/list/`, `/v1/orgs/${org}/consolidation/grants/save`,
  `/v1/orgs/${org}/station-agreements/${id}/accept`, `/v1/orgs/${org}/station-agreements/not-an-identifier/read`, `/v1/orgs/${org}/station-agreements/${id}/read/x`,
  `/v1/orgs/${org}/fueling-authorizations/${id}/read`, `/v1/orgs/${org}/fueling-authorizations/${id}/redeem`, `/v1/orgs/${org}/fueling-redemptions/confirm`,
  `/v1/stations/${id}/agreements/list`, `/v1/stations/${id}/redemptions/confirm`, `/v1/orgs/../intelligence/kpis/overview`,
  `/v1/orgs/${org}/intelligence/kpis/overview#x`, `/v1/admin/orgs/${org}/audit/events/list`,
];

test('the transport admits exactly the management and agreements routes the panels send', async () => {
  const { api, calls } = await signedIn();
  for (const path of [...ACCEPTED,...MAINTENANCE,...TRIPS,...SUPPLIERS,...CONSUMPTION,...DELEGATIONS]) assert.deepEqual(await api.privatePost(path, {}), {}, path);
  assert.deepEqual(calls, [...ACCEPTED,...MAINTENANCE,...TRIPS,...SUPPLIERS,...CONSUMPTION,...DELEGATIONS]);
});

test('near-miss management and agreement routes are refused before any request', async () => {
  const { api, calls } = await signedIn();
  for (const path of REFUSED) await assert.rejects(api.privatePost(path, {}), e => e.kind === 'denied', path);
  assert.deepEqual(calls, []);
});

test('B-BR-EMP-651: the decision about two similar fuelings is admitted, and nothing near it', async () => {
  const { api, calls } = await signedIn(), record = `/v1/orgs/${org}/fuelings/${id}`;
  assert.deepEqual(await api.privatePost(record + '/review/keep-both', {}), {});
  for (const tail of ['/review/keep-both/', '/review/keep-both?all', '/review/keep', '/keep-both']) {
    await assert.rejects(api.privatePost(record + tail, {}), e => e.kind === 'denied', tail);
  }
  assert.deepEqual(calls, [record + '/review/keep-both']);
});

test('B-BR-EMP-653: the void of an approved fueling is admitted, and nothing near it', async () => {
  const { api, calls } = await signedIn(), record = `/v1/orgs/${org}/fuelings/${id}`;
  assert.deepEqual(await api.privatePost(record + '/void', {}), {});
  for (const tail of ['/void/', '/void?all', '/review/void', '/unvoid', '/void/read']) {
    await assert.rejects(api.privatePost(record + tail, {}), e => e.kind === 'denied', tail);
  }
  assert.deepEqual(calls, [record + '/void']);
});

test('B-BR-EMP-760: the commands of a proposed correction are admitted, and nothing near them', async () => {
  const { api, calls } = await signedIn(), record = `/v1/orgs/${org}/fuelings/${id}`, tails = ['propose', 'decide', 'withdraw'].map(v => '/amendments/' + v);
  for (const tail of tails) assert.deepEqual(await api.privatePost(record + tail, {}), {});
  for (const tail of ['/amendments', '/amendments/propose/', '/amendments/approve', '/amendments/list', '/amendments/' + id + '/decide', '/review/amendments/decide', '/amendments/decide?all']) {
    await assert.rejects(api.privatePost(record + tail, {}), e => e.kind === 'denied', tail);
  }
  assert.deepEqual(calls, tails.map(tail => record + tail));
});

test('B-BR-EMP-744: the link of a fueling to a supplier is admitted, and nothing near it', async () => {
  const { api, calls } = await signedIn(), record = `/v1/orgs/${org}/fuelings/${id}`;
  assert.deepEqual(await api.privatePost(record + '/place/link', {}), {});
  for (const tail of ['/place', '/place/link/', '/place/unlink', '/place/read', '/review/place/link']) {
    await assert.rejects(api.privatePost(record + tail, {}), e => e.kind === 'denied', tail);
  }
  assert.deepEqual(calls, [record + '/place/link']);
});

test('every IntelligenceApi and AgreementsApi call reaches the server through the allowlist', async () => {
  const { api, calls } = await signedIn(true);
  const intel = new IntelligenceApi(api), agreements = new AgreementsApi(api);
  await intel.kpiOverview(org, 'ORG', false); await intel.listFindings(org); await intel.decideFinding(org, {}); await intel.listAudit(org);
  await intel.listPlans(org); await intel.listWorkOrders(org); await intel.saveWorkOrder(org, {}); await intel.listTanks(org);
  await intel.saveTank(org, {}); await intel.movements(org, id); await intel.recordMovement(org, {}); await intel.listConsolidation(org);
  await agreements.listAgreements(org); await agreements.readAgreement(org, id); await agreements.proposeAgreement(org, {});
  await agreements.applyAgreement(org, id, 'SUSPEND', {}); await agreements.applyAgreement(org, id, 'END', {});
  await agreements.listAuthorizations(org); await agreements.issueAuthorization(org, {}); await agreements.cancelAuthorization(org, id, {});
  await agreements.listRedemptions(org);
  assert.equal(calls.length, 21);
  assert.deepEqual([...calls].sort(), [...ACCEPTED].sort());
});

test('B-BR-EMP-690: the driver profile is read and changed, and nothing near it', async () => {
  const { api, calls } = await signedIn(), profile = `/v1/orgs/${org}/employees/${id}/driver-profile`;
  for (const tail of ['/read', '/change']) assert.deepEqual(await api.privatePost(profile + tail, {}), {});
  for (const tail of ['', '/', '/delete', '/photo', '/read/', '/change?all', '/list']) {
    await assert.rejects(api.privatePost(profile + tail, {}), e => e.kind === 'denied', tail);
  }
  await assert.rejects(api.privatePost(`/v1/orgs/${org}/employees/driver-profile/read`, {}), e => e.kind === 'denied');
  assert.deepEqual(calls, [profile + '/read', profile + '/change']);
});

test('B-BR-EMP-831: the import of past fuelings is admitted, and nothing near it', async () => {
  const { api, calls } = await signedIn(), root = `/v1/orgs/${org}/fueling-imports/`, tails = ['preview', 'confirm', 'list', id + '/read', id + '/reverse'];
  for (const tail of tails) assert.deepEqual(await api.privatePost(root + tail, {}), {});
  for (const tail of ['', 'preview/', 'confirm?all', 'lists', id, id + '/delete', id + '/lines/read', 'x/read', id + '/reverse/']) {
    await assert.rejects(api.privatePost(root + tail, {}), e => e.kind === 'denied', tail);
  }
  assert.deepEqual(calls, tails.map(tail => root + tail));
});
