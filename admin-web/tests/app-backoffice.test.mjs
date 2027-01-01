import { readdirSync, readFileSync } from 'node:fs';
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { renderShell } from '../scripts/portal.mjs';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const id = (n) => `7b0e2a54-0000-4000-8000-00000000040${n}`;
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

// Logs in and opens one route. The handler answers every call of the view.
async function open(path, handler, { who = { owner: true, member_name: '', permissions: [] }, background = [], home = true } = {}) {
  let logins = 0;
  const page = await app.mount({
    home,
    background: background === null ? [] : ['/v1/admin/overview', '/v1/admin/second-factor', ...background],
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        return jsonResponse(200, init.method === 'POST'
          ? { csrf_token: `fixture-session-${logins += 1}`, expires_at: '2026-12-22T20:00:00Z' }
          : { key_fingerprint: 'fixture', expires_at: '2026-12-22T20:00:00Z', ...who });
      }
      return handler(input, init);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(path);
  await settle();
  return page;
}
const buttons = (node) => node.querySelectorAll('button');
const press = (node, text) => {
  const found = buttons(node).find((b) => b.textContent.startsWith(text));
  assert.ok(found, `no button "${text}" in ${buttons(node).map((b) => b.textContent).join(' | ')}`);
  found.click();
  return settle();
};
const typeReason = (node, text) => { node.querySelectorAll('textarea').concat(node.querySelectorAll('input[type="text"]')).at(-1).value = text; };

// BO-01, BO-04: the panel offers only what the roles open.
test('an employee sees the own name and lands on the first screen when a route is not allowed', async () => {
  const page = await open('/admin/audit/', () => jsonResponse(500, {}), { who: { owner: false, member_name: 'Ana Revisora', permissions: ['claims.read'] }, background: ['/v1/admin/station-claims', '/v1/admin/station-representations'] });
  assert.equal(page.byId('session-fingerprint').textContent, 'Ana Revisora');
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-audit').hidden, true);
  page.window.popTo('/admin/stations/');
  await settle();
  assert.equal(page.byId('claims-section').hidden, false);
  page.window.popTo('/admin/team/');
  await settle();
  assert.equal(page.byId('view-team').hidden, true);
});

test('without the permission the station requests are neither shown nor asked for', async () => {
  const page = await open('/admin/stations/', () => assert.fail('no request expected'), { who: { owner: false, member_name: 'Beto', permissions: ['forum.read'] } });
  assert.equal(page.byId('claims-section').hidden, true);
  assert.equal(page.byId('representations-section').hidden, true);
  assert.equal(page.byId('view-stations').hidden, false);
});

// B-BR-BO-113.
test('a representation changed by who left draws and asks for nothing', async () => {
  const person = { id: id(8), station: { name: 'Posto Exemplo' }, alias: 'Alfa', role: 'owner', cnpj: '', status: 'active', valid_from: '2026-12-22T10:00:00Z', reason: '' };
  const isList = (input) => input.startsWith('/v1/admin/station-representations?');
  for (const leave of ['another page', 'Sair', 'the next person is there']) {
    let release;
    let gone = false;
    const page = await open('/admin/stations/', (input) => {
      if (isList(input)) return gone ? jsonResponse(401, { error: { code: 'admin.denied' } }) : jsonResponse(200, { items: [person], next_cursor: '' });
      return input.includes('/station-representations/') ? new Promise((resolve) => { release = () => resolve(jsonResponse(200, {})); }) : jsonResponse(200, { items: [], next_cursor: '' });
    });
    const list = page.byId('representations-list');
    for (const input of list.querySelectorAll('input')) input.value = 'Pedido do próprio representante';
    await press(list, 'Suspender');
    if (leave === 'another page') page.window.popTo('/admin/support/');
    else page.byId('logout-button').click();
    await settle();
    if (leave === 'the next person is there') {
      page.byId('admin-key').value = 'fixture-login';
      page.byId('login-form').dispatch('submit');
      await settle();
      page.window.popTo('/admin/stations/');
      await settle();
    } else {
      gone = true;
    }
    const asked = page.calls.length;
    release();
    await settle();
    assert.equal(page.calls.length, asked, leave);
    assert.equal(list.children.length, gone ? 0 : 1, leave);
    assert.equal(page.byId('representations-status').textContent, '', leave);
    assert.equal(page.byId('login-status').textContent, '', `${leave}: the person ended the session, not the server`);
  }
});

// BUC-BO-02: the key appears once and leaves the page when it is used.
test('an invitation becomes a personal key that fills the login', async () => {
  const sent = [];
  const page = await app.mount({ fetchHandler(input, init) {
    sent.push([input, JSON.parse(init.body)]);
    return sent.length === 1 ? jsonResponse(401, { error: { code: 'admin.denied' } }) : jsonResponse(201, { name: 'Ana', key: 'abv_staff_fixture' });
  } });
  page.byId('invitation').value = ' abv_invite_fixture ';
  page.byId('invitation-form').dispatch('submit');
  await settle();
  assert.match(page.byId('invitation-error').textContent, /Convite inválido/);
  assert.equal(page.byId('invitation').value, '');
  page.byId('invitation').value = 'abv_invite_fixture';
  page.byId('invitation-form').dispatch('submit');
  await settle();
  assert.deepEqual(sent[1], ['/v1/admin/team/accept', { invitation: 'abv_invite_fixture' }]);
  assert.equal(page.byId('personal-key').value, 'abv_staff_fixture');
  page.byId('admin-key').focus = () => {};
  page.byId('personal-key-use').click();
  assert.equal(page.byId('admin-key').value, 'abv_staff_fixture');
  assert.equal(page.byId('personal-key').value, '');
  assert.equal(page.byId('invitation-result').hidden, true);
});

// BO-06: whoever sits down after the person must not find the key on the page.
test('the personal key leaves the login page at the sign-in and at the sign-out', async () => {
  const page = await app.mount({ fetchHandler(input, init) {
    if (input === '/v1/admin/team/accept') return jsonResponse(201, { name: 'Ana', key: 'abv_staff_fixture' });
    if (init.method === 'DELETE') return new Response(null, { status: 204 });
    return jsonResponse(200, init.method === 'POST' ? { csrf_token: 'fixture-session' } : { key_fingerprint: 'fixture', owner: true, member_name: '', permissions: [] });
  } });
  const accept = async () => {
    page.byId('invitation').value = 'abv_invite_fixture';
    page.byId('invitation-form').dispatch('submit');
    await settle();
    assert.equal(page.byId('personal-key').value, 'abv_staff_fixture');
  };
  const nothingLeft = () => {
    assert.equal(page.byId('personal-key').value, '');
    assert.equal(page.byId('personal-key-name').textContent, '');
    assert.equal(page.byId('invitation').value, '');
    assert.equal(page.byId('invitation-error').textContent, '');
    assert.equal(page.byId('invitation-result').hidden, true);
  };
  await accept();
  page.byId('invitation').value = 'abv_invite_typed';
  page.byId('invitation-error').textContent = 'Falha anterior.';
  // Typed by hand, without "Usar para entrar".
  page.byId('admin-key').value = 'abv_staff_fixture';
  page.byId('login-form').dispatch('submit');
  await settle();
  assert.equal(page.window.location.pathname, '/admin/overview/');
  nothingLeft();
  // The browser's Back shows the login page again without ending the session.
  await accept();
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.window.location.pathname, '/admin/login/');
  nothingLeft();
});

test('an acceptance that arrives after the person left shows no key', async () => {
  let release;
  const page = await app.mount({ fetchHandler(input, init) {
    if (input === '/v1/admin/team/accept') return new Promise((resolve) => { release = () => resolve(jsonResponse(201, { name: 'Ana', key: 'abv_staff_fixture' })); });
    return jsonResponse(200, init.method === 'POST' ? { csrf_token: 'fixture-session' } : { key_fingerprint: 'fixture', owner: true, member_name: '', permissions: [] });
  } });
  page.byId('invitation').value = 'abv_invite_fixture';
  page.byId('invitation-form').dispatch('submit');
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  release();
  await settle();
  assert.equal(page.byId('personal-key').value, '');
  assert.equal(page.byId('invitation-result').hidden, true);
});

test('two submits of one invitation send it once', async () => {
  const sent = [];
  let answer;
  const page = await app.mount({ fetchHandler(input) {
    sent.push(input);
    if (sent.length > 1) return jsonResponse(401, { error: { code: 'admin.denied' } });
    return new Promise((resolve) => { answer = resolve; });
  } });
  page.byId('invitation').value = 'abv_invite_fixture';
  page.byId('invitation-form').dispatch('submit');
  page.byId('invitation-form').dispatch('submit');
  await settle();
  answer(jsonResponse(201, { name: 'Ana', key: 'abv_staff_fixture' }));
  await settle();
  assert.deepEqual(sent, ['/v1/admin/team/accept']);
  assert.equal(page.byId('invitation-error').textContent, '');
  assert.equal(page.byId('personal-key').value, 'abv_staff_fixture');
});

const report = { id: id(1), target_type: 'FORUM_COMMENT', target_id: id(2), status: 'OPEN', priority: 'P1', reason: 'HARASSMENT', detail: '', opened_at: '2026-12-20T12:00:00Z' };

test('moderation shows the content as text, and a lost answer repeats the same decision', async () => {
  const sent = [];
  let decided = false;
  const page = await open('/admin/moderation/', (input, init) => {
    if (init.method === 'POST') {
      sent.push([input, JSON.parse(init.body), init.headers['Idempotency-Key']]);
      if (sent.length === 1) throw new TypeError('network');
      decided = true;
      return jsonResponse(200, { id: report.id, status: 'RESOLVED' });
    }
    if (input.startsWith('/v1/admin/moderation/cases?')) {
      return jsonResponse(200, decided ? { items: [], counts: [], next_cursor: '' } : { items: [report], counts: [{ target_type: 'FORUM_COMMENT', open: 1 }], next_cursor: '' });
    }
    assert.equal(input, `/v1/admin/moderation/cases/${report.id}`);
    return jsonResponse(200, { case: report, history: [], allowed: ['REVIEW', 'INVALIDATE'], content: { state: 'PUBLIC', author: 'motorista', title: '', body: '<img src=x>', created_at: null, station: null, facts: { post_id: 'x' } } });
  });
  assert.match(page.byId('moderation-type').textContent, /Comentário do fórum \(1\)/);
  await press(page.byId('moderation-list'), 'Comentário do fórum');
  const detail = page.byId('moderation-case');
  assert.match(detail.textContent, /Ofensa ou assédio.*<img src=x>/s);
  assert.doesNotMatch(detail.textContent, /post_id/);
  await press(detail, 'Retirar conteúdo');
  assert.equal(sent.length, 0);
  assert.match(page.byId('moderation-detail-error').textContent, /10 a 200/);
  typeReason(detail, 'Ofensa clara a outra pessoa');
  page.byId('count-moderation').hidden = false;
  await press(detail, 'Retirar conteúdo');
  assert.equal(page.byId('count-moderation').hidden, false);
  assert.match(page.byId('moderation-detail-error').textContent, /Falha de rede/);
  await press(detail, 'Retirar conteúdo');
  assert.equal(page.byId('count-moderation').hidden, true, 'the menu number follows (BO-112)');
  assert.equal(sent.length, 2);
  assert.deepEqual(sent[0], sent[1]);
  assert.deepEqual(sent[0].slice(0, 2), [`/v1/admin/moderation/cases/${report.id}/decide`, { action: 'INVALIDATE', reason: 'Ofensa clara a outra pessoa' }]);
  assert.equal(page.byId('moderation-detail').hidden, true);
  assert.equal(page.byId('moderation-status').textContent, 'Conteúdo retirado. Nenhuma denúncia aguardando.');
});

test('a charging report says what each decision does to its text', async () => {
  const sent = [];
  const note = { ...report, target_type: 'CHARGING_OBSERVATION', priority: 'P3', reason: 'NOTE_REVIEW' };
  const page = await open('/admin/moderation/', (input, init) => {
    if (init.method === 'POST') {
      sent.push(JSON.parse(init.body));
      return jsonResponse(200, { id: note.id, status: 'REJECTED' });
    }
    if (input.startsWith('/v1/admin/moderation/cases?')) return jsonResponse(200, { items: [note], counts: [{ target_type: note.target_type, open: 1 }], next_cursor: '' });
    return jsonResponse(200, { case: note, history: [], allowed: ['REVIEW', 'INVALIDATE', 'RESOLVE', 'DISMISS'], content: { state: 'PENDING', author: '', title: 'Eletroposto Modelo', body: 'cabo curto', created_at: null, station: null, facts: { connector: 'CCS2', price_milli_brl: 1890, unit: 'kWh', reports: 0 } } });
  });
  await press(page.byId('moderation-list'), 'Relato de recarga · Texto novo para ler · Baixa');
  const detail = page.byId('moderation-case');
  assert.match(detail.textContent, /Pendente.*1,890.*CCS2.*cabo curto/s);
  assert.deepEqual(buttons(detail).map((b) => b.textContent), ['Colocar em análise', 'Retirar o relato', 'Manter o relato sem o texto', 'Publicar o texto']);
  typeReason(detail, 'Texto útil e sem dados pessoais');
  await press(detail, 'Publicar o texto');
  assert.deepEqual(sent, [{ action: 'DISMISS', reason: 'Texto útil e sem dados pessoais' }]);
  assert.match(page.byId('moderation-status').textContent, /^Texto publicado\./);
});

// BO-20: what people said about the content, and the state a reader sees.
test('moderation names every reason and state, and shows what people wrote about a forum item', async () => {
  const code = (file) => readFileSync(new URL(`../../backend/internal/modules/${file}`, import.meta.url), 'utf8');
  const reasons = [
    ...[...code('forum/domain/models.go').matchAll(/ReportReason\w* +ReportReason = "([A-Z_]+)"/g)].map(([, name]) => name),
    .../case ("[^:]+"):/.exec(code('driverprofile/domain/report.go'))[1].match(/[A-Z_]+/g),
  ];
  assert.ok(reasons.includes('DEFAMATION') && reasons.includes('HATE'));
  const states = { PENDING_REVIEW: 'Aguardando revisão', DRAFT: 'Rascunho', REJECTED: 'Rejeitado', REMOVED: 'Removido' };
  const cases = [...reasons, ...Object.keys(states)].map((name) => ({ ...report, id: `case-${name}`, reason: name in states ? 'SPAM' : name, detail: '' }));
  const page = await open('/admin/moderation/', (input) => {
    if (input.startsWith('/v1/admin/moderation/cases?')) return jsonResponse(200, { items: cases, counts: [], next_cursor: '' });
    const name = input.split('/case-')[1];
    return jsonResponse(200, { case: cases.find((item) => item.id === `case-${name}`), history: [], allowed: [], content: {
      state: name in states ? name : 'VISIBLE', author: 'motorista', title: '', body: 'Texto', created_at: null, station: null,
      facts: { post_id: 'x', ...(name === 'HATE' ? { reports: 7, report_details: [{ reason: 'DEFAMATION', detail: 'mente <b>sobre</b> o posto' }, { reason: 'SPAM', detail: 'vende curso' }] } : name === 'SPAM' ? { reports: 1, report_details: [] } : {}) },
    } });
  });
  const rows = page.byId('moderation-list');
  assert.doesNotMatch(rows.textContent, new RegExp(reasons.join('|')));
  const detail = page.byId('moderation-case');
  for (const [at, item] of cases.entries()) {
    buttons(rows)[at].click();
    await settle();
    const text = detail.textContent;
    if (item.id.slice(5) in states) assert.match(text, new RegExp(`Estado${states[item.id.slice(5)]}`));
    if (item.reason === 'HATE') {
      assert.match(text, /O que as pessoas escreveram.*pode revelar quem denunciou.*Calúnia ou difamação: mente <b>sobre<\/b> o posto.*Spam: vende curso.*Denúncias recebidas7/s);
    } else assert.doesNotMatch(text, /O que as pessoas escreveram|report_details/);
  }
});

const station = { id: id(3), name: 'Posto Modelo', uf: 'MT' };
const request = { id: id(4), station, cnpj: '11222333000181', role: 'administrator', state: 'in_review', documents: 1, documents_until: '2026-12-23T12:00:00Z', competing: true, created_at: '2026-12-22T12:00:00Z', updated_at: '2026-12-22T12:00:00Z' };
const requestDetail = {
  claim: { id: id(4), station, address: { street: 'Rua A', number: '10' }, role: 'administrator', scopes: ['profile.edit'], state: 'in_review', requested_cnpj: '11222333000181', registered_cnpj: '11222333000181', created_at: request.created_at, snapshot: 'a1' },
  requester: { account_id: id(5), alias: 'dono-do-posto', status: 'active', since: '2026-01-01T00:00:00Z' },
  documents: [{ id: id(6), kind: 'scan', state: 'AVAILABLE', bytes: 1_048_576, created_at: request.created_at, expires_at: request.documents_until }, { id: id(7), kind: 'mandate', state: 'EXPIRED', bytes: 5, created_at: request.created_at, expires_at: request.created_at }],
  history: [], competing: [], representations: [], allowed: ['approved', 'needs_information', 'denied'],
};

test('a station request opens its document and is approved only with the three checks', async () => {
  const sent = [];
  const page = await open('/admin/stations/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, input.startsWith('/v1/admin/station-claims?') ? { items: [request], next_cursor: '' } : requestDetail);
    sent.push([input, JSON.parse(init.body)]);
    return input.includes('/documents/') ? new Response('%PDF-1.7', { status: 200, headers: { 'Content-Type': 'application/pdf' } }) : jsonResponse(200, { id: id(4), state: 'approved', representation_id: id(8) });
  }, { background: ['/v1/admin/station-representations'] });
  assert.match(page.byId('claims-queue-list').textContent, /há outro pedido para este posto/);
  await press(page.byId('claims-queue-list'), 'Posto Modelo');
  const detail = page.byId('claims-case');
  assert.match(detail.textContent, /Rua A, 10/);
  assert.match(detail.textContent, /11\.222\.333\/0001-81/);
  assert.equal(buttons(detail).filter((b) => b.textContent.startsWith('Abrir')).length, 1, 'a deleted document has no button');
  const created = [];
  const revoked = [];
  URL.createObjectURL = (blob) => { created.push(blob.size); return 'blob:fixture'; };
  URL.revokeObjectURL = (address) => revoked.push(address);
  await press(detail, 'Abrir');
  assert.deepEqual(created, [8]);
  assert.equal(sent[0][0], `/v1/admin/station-claims/${id(4)}/documents/${id(6)}`);
  assert.equal(detail.querySelector('a').getAttribute('rel'), 'noopener');
  typeReason(detail, 'Conferido com o contrato social');
  await press(detail, 'Aprovar');
  assert.equal(sent.length, 1);
  assert.match(page.byId('claims-detail-error').textContent, /três conferências/);
  for (const box of detail.querySelectorAll('input[type="checkbox"]')) box.checked = true;
  page.byId('count-station-claims').hidden = false;
  await press(detail, 'Aprovar');
  assert.equal(page.byId('count-station-claims').hidden, true, 'the menu number follows (BO-112)');
  assert.deepEqual(sent[1], [`/v1/admin/station-claims/${id(4)}/decide`, { decision: 'approved', checks: { identity: true, authority: true, registry: true }, reason: 'Conferido com o contrato social', snapshot: 'a1' }]);
  assert.deepEqual(revoked, ['blob:fixture'], 'the document leaves the page with the request');
  assert.equal(page.byId('claims-case').children.length, 0);
});

// BR-CLAIM-015.
test('a request that changed while it was read says so and stays open', async () => {
  const page = await open('/admin/stations/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, input.startsWith('/v1/admin/station-claims?') ? { items: [request], next_cursor: '' } : requestDetail);
    return jsonResponse(409, { error: { code: 'station-claim.changed' } });
  }, { background: ['/v1/admin/station-representations'] });
  await press(page.byId('claims-queue-list'), 'Posto Modelo');
  const detail = page.byId('claims-case');
  typeReason(detail, 'Falta a procuração no documento');
  await press(detail, 'Negar');
  assert.match(page.byId('claims-detail-error').textContent, /mudou depois que você o abriu/);
  assert.notEqual(detail.children.length, 0);
});

// BR-CLAIM-020.
test('a suspension asks for the text that the person reads', async () => {
  const person = { id: id(8), station, alias: 'Alfa', role: 'manager', cnpj: '', status: 'active', valid_from: '2026-12-22T10:00:00Z', reason: '' };
  const sent = [];
  const page = await open('/admin/stations/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, { items: input.includes('representations') ? [person] : [], next_cursor: '' });
    sent.push([input, JSON.parse(init.body)]);
    return jsonResponse(200, {});
  });
  const list = page.byId('representations-list');
  const [reason, message] = list.querySelectorAll('input');
  reason.value = 'Denúncia conferida pela equipe';
  await press(list, 'Suspender');
  assert.equal(sent.length, 0);
  assert.match(page.byId('representations-error').textContent, /texto que a pessoa vai ler/);
  message.value = ' Suspensa: escreva para contestar. ';
  await press(list, 'Suspender');
  assert.deepEqual(sent, [[`/v1/admin/station-representations/${id(8)}/state`, { action: 'suspend', reason: 'Denúncia conferida pela equipe', message: 'Suspensa: escreva para contestar.' }]]);
});

test('a decided request keeps its documents closed and says so', async () => {
  const closed = { ...requestDetail, claim: { ...requestDetail.claim, state: 'approved' }, allowed: [], documents: [{ ...requestDetail.documents[0], state: 'CLOSED' }, requestDetail.documents[1]] };
  const page = await open('/admin/stations/', (input) => jsonResponse(200, input.startsWith('/v1/admin/station-claims?') ? { items: [request], next_cursor: '' } : closed), { background: ['/v1/admin/station-representations'] });
  await press(page.byId('claims-queue-list'), 'Posto Modelo');
  const detail = page.byId('claims-case');
  assert.equal(buttons(detail).filter((b) => b.textContent.startsWith('Abrir')).length, 0);
  assert.match(detail.textContent, /Fechado porque o pedido já foi decidido\. Será apagado até/);
  assert.equal(detail.textContent.match(/Documento apagado/g).length, 1);
});

test('only a PDF opens as a document, and the reviewer reads the warning first', async () => {
  let answer = ['<h1>Entrar</h1>', 'text/html'];
  const page = await open('/admin/stations/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, input.startsWith('/v1/admin/station-claims?') ? { items: [request], next_cursor: '' } : requestDetail);
    return new Response(answer[0], { status: 200, headers: { 'Content-Type': answer[1] } });
  }, { background: ['/v1/admin/station-representations'] });
  await press(page.byId('claims-queue-list'), 'Posto Modelo');
  const detail = page.byId('claims-case');
  assert.match(detail.textContent, /não abra links nem preencha campos/);
  const created = [];
  URL.createObjectURL = (blob) => { created.push(blob.type); return 'blob:fixture'; };
  await press(detail, 'Abrir');
  assert.deepEqual(created, [], 'an answer of another type never gets an address');
  assert.equal(detail.querySelector('a'), null);
  assert.match(page.byId('claims-detail-error').textContent, /não é um PDF/);
  answer = ['%PDF-1.7', 'application/pdf'];
  await press(detail, 'Abrir');
  assert.deepEqual(created, ['application/pdf']);
  assert.equal(detail.querySelector('a').getAttribute('rel'), 'noopener');
  assert.equal(page.byId('claims-detail-error').textContent, '');
});

test('the owner creates a role and an invitation that is shown once', async () => {
  const sent = [];
  const role = { id: id(1), name: 'Moderação', permissions: ['moderation.read'], revision: 3, people: 1, updated_at: '2026-12-22T12:00:00Z' };
  const team = { permissions: ['moderation.read', 'moderation.decide'], roles: [role], members: [{ id: id(2), name: 'Ana', state: 'ACTIVE', role_ids: [role.id], revision: 2, invite_expires_at: null, access_until: null, created_at: '', activated_at: null, last_login_at: null }] };
  const page = await open('/admin/team/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, team);
    sent.push([input, JSON.parse(init.body)]);
    return input.endsWith('/members') ? jsonResponse(201, { member_id: id(3), expires_at: '2026-12-25T12:00:00Z', invitation: 'abv_invite_once' }) : jsonResponse(200, { id: role.id, revision: 4 });
  });
  await press(page.byId('team-roles'), 'Editar');
  const form = page.byId('team-form');
  const [read, decide] = form.querySelectorAll('input[type="checkbox"]');
  assert.deepEqual([read.checked, decide.checked], [true, false]);
  decide.checked = true;
  form.querySelectorAll('input').at(-1).value = 'Passa a decidir casos';
  await press(form, 'Salvar cargo');
  assert.deepEqual(sent[0], [`/v1/admin/team/roles/${role.id}/edit`, { name: 'Moderação', permissions: ['moderation.read', 'moderation.decide'], reason: 'Passa a decidir casos', revision: 3 }]);

  await press(page.byId('team-actions'), 'Convidar pessoa');
  await press(form, 'Criar convite');
  assert.match(page.byId('team-form-error').textContent, /10 a 500/);
  const inputs = form.querySelectorAll('input');
  inputs[0].value = 'Beto';
  form.querySelectorAll('input[type="checkbox"]')[0].checked = true;
  inputs.at(-1).value = 'Novo moderador da equipe';
  await press(form, 'Criar convite');
  assert.deepEqual(sent[1], ['/v1/admin/team/members', { name: 'Beto', role_ids: [role.id], account_id: '', access_until: null, reason: 'Novo moderador da equipe' }]);
  assert.equal(page.byId('team-invitation').value, 'abv_invite_once');
  assert.equal(page.byId('team-invited').hidden, false);
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(page.byId('team-invitation').value, '');
  assert.equal(page.byId('team-invited').hidden, true);
});

// BO-52: the owner hands the photos over without knowing the permissions.
const usage = { id: id(1), name: 'Uso', permissions: ['usage.read'], revision: 1, people: 1, updated_at: '2026-12-22T12:00:00Z' };
const ana = { id: id(2), name: 'Ana', state: 'ACTIVE', role_ids: [usage.id], account_id: id(5), revision: 2, invite_expires_at: null, access_until: '2099-01-10T02:59:59Z', created_at: '', activated_at: null, last_login_at: null };
const REVIEWER = { name: 'Revisor de fotos', permissions: ['coins.review'] };

// Keeps the team as the server would, so a lost answer can be tried again.
async function openTeam({ refuse = () => null, read = (team) => jsonResponse(200, team), permissions = ['coins.review', 'coins.manage', 'usage.read'] } = {}) {
  const team = { permissions, roles: [usage], members: [ana] };
  const sent = [];
  const page = await open('/admin/team/', (input, init) => {
    if (init.method !== 'POST') return read(team);
    const body = JSON.parse(init.body);
    sent.push([input, body, init.headers['Idempotency-Key']]);
    const refusal = refuse(input, sent);
    if (refusal !== null) return refusal;
    if (input.endsWith('/roles')) {
      team.roles = [...team.roles, { ...usage, id: id(9), name: body.name, permissions: body.permissions, people: 0 }];
      return jsonResponse(201, { id: id(9), revision: 1 });
    }
    if (input.endsWith('/members')) return jsonResponse(201, { member_id: id(3), expires_at: '2026-12-25T12:00:00Z', invitation: 'abv_invite_once' });
    team.members = [{ ...ana, role_ids: body.role_ids, revision: body.revision + 1 }];
    return jsonResponse(200, { id: ana.id, revision: body.revision + 1 });
  });
  const form = page.byId('team-form');
  const box = (label) => form.querySelectorAll('label').find((l) => l.textContent.startsWith(label)).querySelector('input');
  return { page, sent, form, box, reason: (text) => { form.querySelector('[id="team-reason"]').value = text; } };
}

test('one click creates the ready role for photo reviewers, and only when it is missing', async () => {
  const { page, sent } = await openTeam();
  const roles = page.byId('team-roles');
  assert.match(roles.textContent, /Revisor de fotos.*Cargo pronto.*visitas com moedas.*decide/s);
  await press(roles, 'Criar “Revisor de fotos”');
  assert.deepEqual(sent.map(([path, body]) => [path, body.name, body.permissions]), [['/v1/admin/team/roles', REVIEWER.name, REVIEWER.permissions]]);
  assert.ok(sent[0][1].reason.length >= 10);
  assert.doesNotMatch(roles.textContent, /Cargo pronto/);
  assert.match(page.byId('team-status').textContent, /^Cargo criado\./);
});

// B-BR-BO-116: a defect of the panel is said as one.
test('a row that the panel cannot draw is not called a network failure', async () => {
  const page = await open('/admin/moderation/', () => jsonResponse(200, { items: [null], counts: [], next_cursor: '' }));
  assert.equal(page.byId('moderation-error').textContent, 'Esta parte do painel falhou. Avise a pessoa responsável pelo painel.');
});

test('a panel that cannot start says so instead of staying blank', async (t) => {
  t.mock.method(globalThis, 'Event', function Broken() { throw new TypeError('no events here'); });
  await assert.rejects(app.mount({ fetchHandler: () => assert.fail('no request expected') }), /no events here/);
  assert.equal(document.getElementById('main').textContent, 'O painel não abriu. Recarregue a página. Se acontecer de novo, avise a pessoa responsável pelo painel.');
});

// B-BR-BO-116: the connection died, and the page is not left waiting for it.
test('a decision without an answer frees the page, and the next click repeats it', async (t) => {
  const report = { id: id(3), target_type: 'FORUM_COMMENT', target_id: id(4), status: 'OPEN', priority: 'P2', reason: 'SPAM', detail: '', opened_at: '2026-12-22T10:00:00Z' };
  const keys = [];
  const page = await open('/admin/moderation/', (input, init) => {
    if (init.method === 'POST') {
      keys.push(init.headers['Idempotency-Key']);
      if (keys.length > 1) return jsonResponse(200, { id: report.id, status: 'RESOLVED' });
      return new Promise((_resolve, reject) => { init.signal.addEventListener('abort', () => reject(init.signal.reason)); });
    }
    if (input.startsWith('/v1/admin/moderation/cases?')) return jsonResponse(200, { items: [report], counts: [], next_cursor: '' });
    return jsonResponse(200, { case: report, history: [], allowed: ['RESOLVE'], content: null });
  });
  await press(page.byId('moderation-list'), 'Comentário do fórum');
  const limit = new AbortController();
  t.mock.method(AbortSignal, 'timeout', () => limit.signal);
  typeReason(page.byId('moderation-case'), 'Conferido, nada a retirar');
  await press(page.byId('moderation-case'), 'Encerrar sem retirar');
  assert.equal(page.byId('moderation-status').textContent, 'Enviando…');
  t.mock.restoreAll();
  limit.abort(new DOMException('late', 'TimeoutError'));
  await settle();
  assert.equal(page.byId('moderation-status').textContent, '');
  assert.equal(page.byId('moderation-detail-error').textContent, 'O servidor não respondeu a tempo. Tente de novo. A mesma ação não é feita duas vezes.');
  await press(page.byId('moderation-case'), 'Encerrar sem retirar');
  assert.equal(page.byId('moderation-status').textContent, 'Encerrado.');
  assert.equal(keys.length, 2);
  assert.equal(keys[0], keys[1]);
});

test('a server without the coin permission offers no role that it would refuse', async () => {
  const { page } = await openTeam({ permissions: ['usage.read'] });
  assert.doesNotMatch(page.byId('team-roles').textContent, /Revisor de fotos/);
});

test('a new person gets the ready role in the same form, and a lost answer makes neither twice', async () => {
  let lost = true;
  const { page, sent, form, box, reason } = await openTeam({ refuse: (input) => {
    if (!input.endsWith('/members') || !lost) return null;
    lost = false;
    throw new TypeError('network');
  } });
  await press(page.byId('team-actions'), 'Convidar pessoa');
  form.querySelector('[id="team-name"]').value = 'Rita';
  box('Revisor de fotos').checked = true;
  reason('Vai conferir as fotos todo dia');
  await press(form, 'Criar convite');
  assert.match(page.byId('team-form-error').textContent, /Falha de rede/);
  await press(form, 'Criar convite');
  const paths = sent.map(([path]) => path.replace('/v1/admin/team/', ''));
  assert.deepEqual(paths, ['roles', 'members', 'members'], 'the role is created once');
  assert.deepEqual(sent[1], sent[2], 'the same invitation, with the same operation');
  assert.deepEqual(sent[2][1].role_ids, [id(9)]);
  assert.equal(page.byId('team-invitation').value, 'abv_invite_once');
});

test('the roles of a person who already works here change in one short form and nothing else does', async () => {
  const { page, sent, form, box, reason } = await openTeam();
  await press(page.byId('team-members'), 'Mudar cargos');
  assert.equal(page.byId('team-editor-title').textContent, 'Cargos de Ana');
  assert.equal(form.querySelector('[id="team-name"]'), null);
  assert.equal(box('Uso').checked, true);
  box('Revisor de fotos').checked = true;
  await press(form, 'Salvar cargos');
  assert.match(page.byId('team-form-error').textContent, /10 a 500/);
  assert.equal(sent.length, 0);
  reason('Também vai conferir as fotos');
  await press(form, 'Salvar cargos');
  const same = { name: 'Ana', account_id: ana.account_id, access_until: ana.access_until };
  assert.deepEqual(sent[1].slice(0, 2), [`/v1/admin/team/members/${ana.id}/edit`, { ...same, role_ids: [usage.id, id(9)], reason: 'Também vai conferir as fotos', revision: 2 }]);
  assert.match(page.byId('team-status').textContent, /próximo clique/);
  assert.match(page.byId('team-members').textContent, /Uso, Revisor de fotos/);

  await press(page.byId('team-members'), 'Mudar cargos');
  box('Revisor de fotos').checked = false;
  reason('Outra pessoa assumiu as fotos');
  await press(form, 'Salvar cargos');
  assert.deepEqual(sent[2][1], { ...same, role_ids: [usage.id], reason: 'Outra pessoa assumiu as fotos', revision: 3 });
  assert.equal(sent.length, 3);
});

test('a refused change says why in words, beside the button of its form', async () => {
  const answers = [['team.name-taken', /Já existe um cargo com este nome/], ['team.stale', /Atualize a página/], ['team.limit', /200 pessoas.*50 cargos/]];
  let code = '';
  const { page, form, reason } = await openTeam({ refuse: () => jsonResponse(409, { error: { code, message: 'x' } }) });
  await press(page.byId('team-roles'), 'Editar');
  assert.equal(page.document.activeElement, page.byId('team-editor-title'), 'the form opens in view');
  reason('O nome do cargo mudou');
  for (const [refusal, words] of answers) {
    code = refusal;
    await press(form, 'Salvar cargo');
    assert.match(page.byId('team-form-error').textContent, words);
    assert.equal(page.byId('team-editor').hidden, false, 'what was typed stays');
  }
  await press(form, 'Cancelar');
  assert.equal(page.byId('team-form-error').textContent, '');
});

// BO-08.
test('the owner ends every session with a reason and goes back to the sign-in', async () => {
  let refusal = jsonResponse(503, { error: { code: 'admin.unavailable' } });
  // The button needs no list: it must work while the team does not load.
  const { page, sent, form, reason } = await openTeam({
    read: () => jsonResponse(503, { error: { code: 'admin.unavailable' } }),
    refuse: () => refusal ?? new Response(null, { status: 204 }),
  });
  await press(page.byId('team-actions'), 'Encerrar todas as sessões');
  assert.match(form.textContent, /você incluído.*entrar de novo.*chave vazou, troque a chave antes/s);
  await press(form, 'Confirmar');
  assert.match(page.byId('team-form-error').textContent, /10 a 500/);
  assert.equal(sent.length, 0);
  reason('Notebook perdido na rua');
  await press(form, 'Confirmar');
  assert.equal(page.window.location.pathname, '/admin/team/', 'nothing ended yet');
  assert.match(page.byId('team-form-error').textContent, /Serviço indisponível/);
  refusal = null;
  await press(form, 'Confirmar');
  assert.deepEqual(sent.map(([path, body]) => [path, body]), Array(2).fill(['/v1/admin/sessions/revoke-all', { reason: 'Notebook perdido na rua' }]));
  assert.match(sent[0][2], /^[0-9a-f-]{36}$/);
  assert.equal(sent[0][2], sent[1][2]);
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.equal(page.byId('login-status').textContent, 'Todas as sessões foram encerradas. Entre de novo para continuar.');
  assert.equal(page.byId('logout-warning').hidden, true);
  const { auditName } = await import(pathToFileURL(`${app.outDir}/audit.js`).href);
  assert.match(auditName('admin.sessions.revoke-all'), /^Todas as sessões/);
});

test('the end of every session follows its session, not the page', async () => {
  for (const again of [false, true]) {
    let release;
    const { page, form, reason } = await openTeam({ refuse: () => new Promise((resolve) => { release = () => resolve(new Response(null, { status: 204 })); }) });
    await press(page.byId('team-actions'), 'Encerrar todas as sessões');
    reason('Notebook perdido na rua');
    await press(form, 'Confirmar');
    page.window.popTo('/admin/support/');
    if (again) {
      page.window.popTo('/admin/login/');
      page.byId('admin-key').value = 'fixture-login';
      page.byId('login-form').dispatch('submit');
      await settle();
    }
    release();
    await settle();
    assert.equal(page.window.location.pathname, again ? '/admin/overview/' : '/admin/login/');
  }
});

// The answers of the server wait until the test lets them go.
function lateTeam() {
  const waiting = [];
  return {
    read: (team) => new Promise((resolve) => { waiting.push((answer) => resolve(answer ?? jsonResponse(200, team))); }),
    arrive: (answer) => { waiting.shift()(answer); return settle(); },
  };
}
const boxes = (form) => form.querySelectorAll('label[class="checkbox"]').map((label) => label.textContent);

test('a form asked for before the team arrives opens with its roles and permissions', async () => {
  const late = lateTeam();
  const { page, sent, form, box, reason } = await openTeam({ read: late.read });
  await press(page.byId('team-actions'), 'Convidar pessoa');
  await late.arrive();
  assert.deepEqual(boxes(form), ['Uso', 'Revisor de fotos (cargo pronto)']);
  assert.equal(page.byId('team-editor').hidden, false);
  form.querySelector('[id="team-name"]').value = 'Rita';
  box('Uso').checked = true;
  reason('Vai acompanhar os números de uso');
  await press(form, 'Criar convite');
  assert.deepEqual(sent[0][1].role_ids, [usage.id]);

  // The list is read again after the invitation, which appears only once.
  await press(page.byId('team-actions'), 'Criar cargo');
  await late.arrive();
  assert.equal(page.byId('team-editor-title').textContent, 'Criar cargo');
  assert.deepEqual(boxes(form), ['Moedas: analisar visitas e abrir fotos', 'Moedas: ver e suspender contas', 'Uso: consultar']);
  assert.equal(page.byId('team-invitation').value, 'abv_invite_once');
  assert.equal(page.byId('team-invited').hidden, false);
});

test('a team that does not load says so, opens no empty form, and the next click asks again', async () => {
  const late = lateTeam();
  const { page, form } = await openTeam({ read: late.read });
  const refused = jsonResponse(503, { error: { code: 'admin.unavailable' } });
  await press(page.byId('team-actions'), 'Criar cargo');
  await late.arrive(refused);
  assert.match(page.byId('team-error').textContent, /Serviço indisponível/);
  assert.equal(page.byId('team-editor').hidden, true);
  assert.equal(form.children.length, 0);
  await press(page.byId('team-actions'), 'Convidar pessoa');
  assert.equal(page.byId('team-error').textContent, '');
  await late.arrive();
  assert.equal(page.byId('team-editor').hidden, false);
  assert.deepEqual(boxes(form), ['Uso', 'Revisor de fotos (cargo pronto)']);
});

test('a form that still waits for the team gives way to a newer choice', async () => {
  const late = lateTeam();
  const { page, form } = await openTeam({ read: late.read });
  await press(page.byId('team-actions'), 'Convidar pessoa');
  page.window.popTo('/admin/support/');
  await settle();
  page.window.popTo('/admin/team/');
  await settle();
  await late.arrive();
  await late.arrive();
  assert.match(page.byId('team-members').textContent, /Ana/);
  assert.equal(page.byId('team-editor').hidden, true, 'who left the area and came back asked for no form');

  await press(page.byId('team-roles'), 'Criar “Revisor de fotos”');
  await press(page.byId('team-actions'), 'Convidar pessoa');
  await press(page.byId('team-members'), 'Suspender');
  await late.arrive();
  assert.equal(page.byId('team-editor-title').textContent, 'Suspender Ana');
  assert.equal(boxes(form).length, 0);
});

// BO-52: the server follows the roles at once, and so does the open panel.
test('a role given or taken while the panel is open reaches the menu on the next click', async () => {
  const who = { owner: false, member_name: 'Ana', permissions: ['usage.read'] };
  const page = await open('/admin/overview/', () => jsonResponse(200, { items: [], next_cursor: '', days: [] }), { who, background: ['/v1/admin/usage', '/v1/admin/coins'] });
  const link = page.document.createElement('a');
  link.setAttribute('data-route', '/admin/coins/');
  page.byId('main-nav').appendChild(link);
  const go = async (path) => { page.window.popTo(path); await settle(); };
  await go('/admin/usage/');
  assert.equal(link.hidden, true);
  who.permissions = ['usage.read', 'coins.review'];
  await go('/admin/overview/');
  assert.equal(link.hidden, false);
  await go('/admin/coins/');
  assert.equal(page.byId('view-coins').hidden, false);
  who.permissions = ['usage.read'];
  await go('/admin/usage/');
  assert.equal(link.hidden, true);
  await go('/admin/coins/');
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-coins').hidden, true);
});

// B-BR-BO-113: what the earlier person asked for is answered after the next sign-in.
test('the roles and the counts of the earlier person never reach the next one', async () => {
  const who = { member_name: 'Ana', permissions: ['moderation.read'] };
  let hold = false;
  const held = [];
  let logins = 0;
  const answer = (input, method) => {
    if (input === '/v1/admin/session') return method === 'POST' ? { csrf_token: `csrf-${logins += 1}` } : { key_fingerprint: 'fixture', expires_at: '', owner: false, ...who };
    if (input === '/v1/admin/overview') return { items: [{ area: 'moderation', count: who.member_name === 'Ana' ? 7 : 2 }] };
    if (input.includes(`/cases/${report.id}`)) return { case: report, content: null, history: [], allowed: ['INVALIDATE'] };
    return { items: input.includes('/moderation/') ? [report] : [], counts: [], next_cursor: '' };
  };
  const page = await app.mount({
    home: false,
    background: ['/v1/admin/second-factor'],
    fetchHandler(input, { method = 'GET' }) {
      if (method === 'DELETE') return new Response(null, { status: 204 });
      const given = jsonResponse(200, answer(input, method));
      return hold && ['/v1/admin/session', '/v1/admin/overview'].includes(input) ? new Promise((resolve) => { held.push(() => resolve(given)); }) : given;
    },
  });
  const signIn = async () => {
    page.byId('admin-key').value = 'fixture-login';
    page.byId('login-form').dispatch('submit');
    await settle();
  };
  const go = async (path) => {
    page.window.popTo(path);
    await settle();
  };
  await signIn();
  await go('/admin/moderation/');
  await press(page.byId('moderation-list'), 'Comentário do fórum');
  typeReason(page.byId('moderation-case'), 'Ofensa clara a outra pessoa');
  hold = true;
  who.permissions = ['moderation.read', 'usage.read'];
  await press(page.byId('moderation-case'), 'Retirar conteúdo');
  await go('/admin/moderation/');
  assert.equal(held.length, 2, 'the count after the decision, and the roles with the page');
  hold = false;
  Object.assign(who, { member_name: 'Beto', permissions: ['moderation.read', 'audit.read'] });
  page.byId('logout-button').click();
  await settle();
  await signIn();
  await go('/admin/audit/');
  for (const release of held) release();
  await settle();
  assert.equal(page.window.location.pathname, '/admin/audit/', 'Ana may not open it, and Beto is there');
  assert.equal(page.byId('count-moderation').textContent, '2 pendências');
});

const shell = renderShell(readFileSync(new URL('../static/app/index.html', import.meta.url), 'utf8'));

// B-BR-BO-113.
test('"Sair" empties every field of every page and forgets the command of every form', async (t) => {
  const { Commands } = await import(pathToFileURL(`${app.outDir}/dom.js`).href);
  const page = await open('/admin/overview/', () => jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } }), { home: false, background: null });
  const visit = async () => {
    for (const [, name] of shell.matchAll(/id="view-([a-z]+)"/g)) {
      page.window.popTo(`/admin/${name}/`);
      await settle();
    }
  };
  // The fake page has no options: each list opens on the one that the file chooses.
  // The search of the frame is emptied by the frame.
  const fields = [...shell.replace('"portal-query"', '""').matchAll(/<(?:input|select|textarea)\b[^>]* id="([^"]+)"[^>]*>((?:\s*<option.*<\/option>)*)/g)].map(([, name, list]) => {
    const options = [...list.matchAll(/value="([^"]*)"( selected)?/g)];
    const chosen = options.find(([, , selected]) => selected) ?? options[0];
    if (chosen !== undefined) page.byId(name).value = chosen[1];
    return { name, field: page.byId(name), other: options.filter((option) => option !== chosen).at(-1)?.[1] ?? 'x' };
  });
  const values = () => Object.fromEntries(fields.map(({ name, field }) => [name, field.type === 'checkbox' ? field.checked : field.value]));
  await visit();
  const first = values();
  for (const { field, other } of fields) Object.assign(field, { value: other, checked: !field.checked });
  assert.ok(Object.entries(values()).every(([name, value]) => value !== first[name]));
  page.byId('companies-filter').dispatch('submit');
  const forgotten = [];
  const { reset } = Commands.prototype;
  t.mock.method(Commands.prototype, 'reset', function forget() {
    forgotten.push(this.errorId);
    reset.call(this);
  });
  page.byId('logout-button').click();
  await settle();
  const source = fileURLToPath(new URL('../src/', import.meta.url));
  const forms = readdirSync(source).flatMap((name) => [...readFileSync(source + name, 'utf8').matchAll(/new Commands\('[^']+', '([^']+)'/g)].map(([, error]) => error));
  assert.ok(forms.length >= 19, String(forms.length));
  assert.deepEqual(forgotten.sort(), forms.sort());
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  await visit();
  assert.deepEqual(values(), first);
  assert.equal(page.calls.findLast(({ input }) => input.startsWith('/v1/admin/organizations?')).input, '/v1/admin/organizations?state=&name=&cursor=');
});

test('a decision on its way neither holds back nor speaks to the next person', async () => {
  const held = [];
  const keys = [];
  const page = await open('/admin/moderation/', (input, init) => {
    if (init.method === 'POST') {
      keys.push(init.headers['Idempotency-Key']);
      return new Promise((resolve) => { held.push(resolve); });
    }
    return jsonResponse(200, input.includes('/cases/') ? { case: report, content: null, history: [], allowed: ['INVALIDATE'] } : { items: [report], counts: [], next_cursor: '' });
  });
  const decide = async () => {
    await press(page.byId('moderation-list'), 'Comentário do fórum');
    typeReason(page.byId('moderation-case'), 'Ofensa clara a outra pessoa');
    await press(page.byId('moderation-case'), 'Retirar conteúdo');
  };
  await decide();
  page.byId('logout-button').click();
  await settle();
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/moderation/');
  await settle();
  await decide();
  assert.equal(held.length, 2, 'the second one is sent');
  assert.notEqual(keys[1], keys[0], 'and is an operation of its own');
  held[0](jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } }));
  await settle();
  assert.deepEqual([page.byId('moderation-status').textContent, page.byId('moderation-detail-error').textContent], ['Enviando…', '']);
});

// BO-01: the owner report and the affiliate ledger belong to no role.

test('an employee with every other permission neither sees nor loads the sections that ask for more', async () => {
  const permissions = ['accounts.read', 'accounts.benefits', 'usage.read', 'audit.read', 'companies.manage'];
  for (const path of ['/admin/indicators/', '/admin/affiliates/', '/admin/coins/']) {
    const page = await open('/admin/overview/', () => assert.fail('no request expected'), { who: { owner: false, member_name: 'Caio', permissions } });
    // The fake document starts empty: give it the links of the real page.
    for (const [, target] of shell.matchAll(/<a [^>]*data-route="([^"]+)"/g)) {
      const link = page.document.createElement('a');
      link.setAttribute('data-route', target);
      page.byId('main-nav').appendChild(link);
    }
    page.window.popTo(path);
    await settle();
    assert.equal(page.window.location.pathname, '/admin/overview/');
    const links = page.byId('main-nav').querySelectorAll('a[data-route]');
    assert.ok(links.some((link) => link.getAttribute('data-route') === path), `${path} is not in the navigation`);
    const shown = links.filter((link) => !link.hidden).map((link) => link.getAttribute('data-route'));
    assert.ok(shown.includes('/admin/accounts/') && !shown.includes(path), shown.join(' '));
    assert.equal(page.byId('view-indicators').hidden, true);
    assert.equal(page.byId('view-affiliates').hidden, true);
    assert.equal(page.byId('view-coins').hidden, true);
  }
});

test('the account directory opens with accounts.read and keeps benefits and badges closed', async () => {
  const account = { account_id: id(7), alias: 'motorista', status: 'active', granted: true, paid: false, created_at: '2026-12-16T12:00:00Z' };
  const page = await open('/admin/accounts/', (input) => jsonResponse(200, input.endsWith(account.account_id)
    ? { ...account, grants: [] } : { items: [account], next_cursor: '' }), { who: { owner: false, member_name: 'Dora', permissions: ['accounts.read'] } });
  // An employee looks one person up; only the owner lists every account.
  assert.equal(page.byId('account-all').hidden, true);
  page.byId('search-form').dispatch('submit');
  await settle();
  assert.match(page.byId('search-error').textContent, /ao menos 3/);
  assert.equal(buttons(page.byId('results')).length, 0);
  page.byId('search-q').value = 'motorista';
  page.byId('search-form').dispatch('submit');
  await settle();
  buttons(page.byId('results'))[0].click();
  await settle();
  assert.equal(page.byId('detail-alias').textContent, 'motorista');
  assert.equal(page.byId('detail-facts').hidden, false);
  assert.equal(page.byId('grant-section').hidden, true);
  assert.equal(page.byId('roles-section').hidden, true);
  assert.ok(!page.calls.some(({ input }) => input.endsWith('/roles')), 'the badges are not asked for either');
});

// BO-07: the first screen shows the work, the last actions and the month.
test('the first screen shows what waits, the last actions by name and the owner numbers', async () => {
  const report = {
    generated_at: '2026-12-22T12:00:00Z', accounts_total: 9, pauta_active: 1, play_last_day: '2026-12-21', pages: [], regions: [],
    days: [
      { day: '2026-12-21', visits: 30, play_clicks: 4, play_installs: 2, requests: 100, errors_5xx: 1, checkouts: 0, editions: 0 },
      { day: '2026-12-20', visits: 1200, play_clicks: 6, play_installs: null, requests: 90, errors_5xx: 0, checkouts: 0, editions: 0 },
    ],
    health: { database: true, schema: true, pool_total: 4, pool_busy: 1, survey_end: '2026-12-19', pending_jobs: 0, failed_jobs: 3 },
  };
  const events = Array.from({ length: 7 }, (_, n) => ({ id: n, at: '2026-12-22T12:00:00Z', session_id: 's', action: n === 0 ? 'admin.grant.create' : 'admin.future.action', target_type: '', target_id: '', reason: 'PRIVATE-REASON', request_id: '', client_ip_hash: '' }));
  const answers = {
    '/v1/admin/overview': { items: [{ area: 'moderation', count: 4 }, { area: 'coin-reviews', count: 3, due: 2 }, { area: 'pilots', count: 1 }, { area: 'unknown', count: 9 }] },
    '/v1/admin/audit': { items: events, next_cursor: '' },
    '/v1/admin/owner-overview': report,
    '/v1/admin/usage': { time_zone: '', active_paid_accounts: 0, days: [{ day: '2026-12-21', price_reads: 1, premium_status_checks: 0, premium_catalog_reads: 0, purchase_verifications: 0, accounts_created: 5 }] },
  };
  const page = await open('/admin/overview/', (input) => jsonResponse(200, answers[input.split('?')[0]]), { home: false, background: null });
  const text = (name) => page.byId(name).textContent;
  assert.deepEqual(buttons(page.byId('overview-list')).map((b) => b.textContent), ['4Denúncias para analisar', '3Visitas com moedas para analisar2 vencem em menos de 6 horas', '1Empresas aguardando liberação']);
  assert.match(text('overview-lead'), /8 itens esperam uma decisão/);
  assert.equal(text('count-moderation'), '4 pendências');
  assert.equal(page.byId('count-moderation').hidden, false);
  assert.equal(page.byId('count-contributors').hidden, true);
  const trail = text('overview-audit');
  assert.equal(page.byId('overview-audit').children.length, 5);
  assert.match(trail, /Benefício concedido/);
  assert.match(trail, /admin\.future\.action/, 'an unnamed action keeps its code');
  assert.doesNotMatch(trail, /PRIVATE-REASON/);
  assert.equal(text('overview-visits'), '1.230');
  assert.equal(text('overview-installs'), '2');
  assert.equal(text('overview-coverage'), 'Play, 1 de 2 dias');
  assert.equal(text('overview-new'), '5');
  assert.equal(text('overview-peak'), 'Maior dia: 20/12, 1.200 visitas');
  assert.equal(text('overview-survey'), '19/12/2026');
  // Leaving clears the page; only the counts of the menu stay, until sign-out.
  page.window.popTo('/admin/support/');
  await settle();
  assert.equal(text('overview-audit') + text('overview-lead'), '');
  assert.equal(page.byId('count-moderation').hidden, false);
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.byId('count-moderation').hidden, true);
});

test('a part of the first screen that fails says so and the rest stays', async () => {
  const page = await open('/admin/overview/', (input) => (input.startsWith('/v1/admin/overview')
    ? jsonResponse(200, { items: [{ area: 'forum-comments', count: 1 }] }) : jsonResponse(503, {})), { home: false, background: null });
  assert.match(page.byId('overview-lead').textContent, /1 item espera/);
  assert.notEqual(page.byId('overview-audit-error').textContent, '');
  assert.notEqual(page.byId('overview-month-error').textContent, '');
  assert.equal(page.byId('overview-visits').textContent, '—');
});

// BO-45, BO-47: a moderator removes a public name from the account page.
const named = (extra) => ({ account_id: id(8), alias: 'aaaa-1111-aaaa', status: 'active', created_at: '2026-12-16T12:00:00Z', ...extra });

async function openAccount(permissions, sent) {
  let name = 'Synthetic Rude Name';
  const page = await open('/admin/accounts/', (input, init) => {
    if (input.endsWith('/public-name/reset')) {
      sent.push([input, init.method, JSON.parse(init.body)]);
      name = '';
      return jsonResponse(200, { account_id: id(8), alias: 'aaaa-1111-aaaa' });
    }
    const account = named(name === '' ? {} : { display_name: name });
    return jsonResponse(200, input.endsWith(id(8)) ? { ...account, grants: [], paid: { state: 'NONE', valid_until: null } } : { items: [account], next_cursor: '' });
  }, { who: { owner: false, member_name: 'Eva', permissions } });
  page.byId('search-q').value = 'aaaa';
  page.byId('search-form').dispatch('submit');
  await settle();
  await press(page.byId('results'), 'Synthetic Rude Name');
  return page;
}

test('a public name is reset with a reason and the alias shows again', async () => {
  const sent = [];
  const page = await openAccount(['accounts.read', 'accounts.names'], sent);
  assert.equal(page.byId('name-section').hidden, false);
  assert.equal(page.byId('name-panel').hidden, false);
  page.byId('name-reason').value = 'short';
  page.byId('name-form').dispatch('submit');
  await settle();
  assert.match(page.byId('name-error').textContent, /10/);
  assert.deepEqual(sent, []);
  page.byId('name-reason').value = 'synthetic offensive name';
  page.byId('name-form').dispatch('submit');
  await settle();
  assert.deepEqual(sent, [[`/v1/admin/accounts/${id(8)}/public-name/reset`, 'POST', { reason: 'synthetic offensive name' }]]);
  assert.equal(page.byId('detail-alias').textContent, 'aaaa-1111-aaaa');
  assert.equal(page.byId('name-panel').hidden, true);
  assert.match(page.byId('name-success').textContent, /apelido/);
  assert.equal(page.byId('name-reason').value, '');
});

test('without accounts.names the reset is not offered', async () => {
  const sent = [];
  const page = await openAccount(['accounts.read', 'accounts.badges'], sent);
  assert.equal(page.byId('name-section').hidden, true);
  assert.deepEqual(sent, []);
});

// BO-117: no form that the server would refuse.
test('who only reads the forum and the contributors sees texts, not forms', async (t) => {
  const post = {
    ID: id(1), Kind: 'EDITORIAL', Category: 'FUELS', Title: 'Etanol em janeiro', Excerpt: 'Um resumo.', BodyText: 'Primeira linha.\n\nSegunda <b>linha</b>.', Source: null, SourceAttribution: { Name: 'Equipe Abastevo' },
    FirstPublishedAt: null, LocalCreatedAt: '2026-12-23T12:00:00Z', LocalUpdatedAt: '2026-12-23T12:00:00Z', PublicationState: 'DRAFT', Visibility: 'VISIBLE', Revision: 1, CommentsEnabled: true,
    Correction: null, Region: null, FuelProduct: null, StationID: null, landing_route: '',
  };
  const other = { ...post, ID: id(2), Title: 'Outro' };
  const pending = { claim_id: id(3), github_login: 'octocat', state: 'PENDING', proof_status: 'VERIFIED', override: false, created_at: '2026-12-20T12:00:00Z', expires_at: '2026-12-27T12:00:00Z' };
  const asked = [];
  const answer = (input) => {
    asked.push(input.split('?')[0]);
    if (input.startsWith('/v1/admin/contributor-claims')) return jsonResponse(200, { items: [pending], next_cursor: '' });
    if (input.startsWith('/v1/admin/github/contributors')) return jsonResponse(200, { repo: 'o/r', fetched_at: '2026-12-23T12:00:00Z', stale: false, contributors: [] });
    const one = [post, other].find(({ ID }) => input.endsWith(ID));
    return jsonResponse(200, one ?? { items: input.includes('/forum/posts') ? [post, other] : [], next_cursor: '' });
  };
  const reader = await open('/admin/forum/', answer, { who: { owner: false, member_name: 'Ana', permissions: ['forum.read', 'contributors.read'] } });
  assert.ok(!asked.includes('/v1/admin/forum/comments'));
  assert.equal(reader.byId('forum-comments-card').hidden, true);
  assert.deepEqual(buttons(reader.byId('forum-posts')).map((b) => b.textContent), ['Ver', 'Ver']);
  await press(reader.byId('forum-posts'), 'Ver');
  assert.equal(reader.byId('forum-detail-card').hidden, false);
  assert.equal(reader.byId('forum-detail-read').hidden, false);
  assert.deepEqual(reader.byId('forum-detail-read').children.map((part) => part.textContent), ['Etanol em janeiro', 'Um resumo.', 'Primeira linha.\n\nSegunda <b>linha</b>.']);
  assert.equal(reader.byId('forum-detail-actions').hidden, true);
  assert.equal(reader.byId('forum-edit-section').hidden, true);
  // Nothing was typed by this person, so nothing is asked.
  reader.byId('forum-edit-body-input').value = 'changed by the browser';
  t.mock.method(reader.window, 'confirm', () => assert.fail('no question expected'));
  buttons(reader.byId('forum-posts'))[1].click();
  await settle();
  assert.equal(reader.byId('forum-detail-id').textContent, id(2));
  reader.window.popTo('/admin/contributors/');
  await settle();
  assert.match(reader.byId('claims-list').textContent, /octocat/);
  assert.equal(reader.byId('claims-list').querySelector('form'), null);

  asked.length = 0;
  const editor = await open('/admin/forum/', answer);
  assert.ok(asked.includes('/v1/admin/forum/comments'));
  await press(editor.byId('forum-posts'), 'Ver / Editar');
  assert.equal(editor.byId('forum-detail-read').hidden, true);
  assert.equal(editor.byId('forum-edit-section').hidden, false);
  assert.equal(editor.byId('forum-detail-actions').hidden, false);
  editor.window.popTo('/admin/contributors/');
  await settle();
  assert.equal(buttons(editor.byId('claims-list')).map((b) => b.textContent).join(), 'Aprovar,Rejeitar');
});

// BO-05, BO-08: only what the server accepts in the state of the person.
test('the team offers what the state of each person accepts, and looks at the end date first', async () => {
  const over = '2026-12-20T02:59:59Z';
  const people = [
    { ...ana, access_until: null },
    { ...ana, id: id(6), name: 'Beto', state: 'INVITED', access_until: over },
    { ...ana, id: id(7), name: 'Caio', state: 'SUSPENDED', access_until: over },
    { ...ana, id: id(8), name: 'Duda', state: 'SUSPENDED', access_until: null },
    { ...ana, id: id(9), name: 'Eva', state: 'REMOVED' },
    { ...ana, id: id(5), name: 'Gil', access_until: over },
  ];
  const sent = [];
  const page = await open('/admin/team/', (input, init) => {
    if (init.method !== 'POST') return jsonResponse(200, { permissions: [], roles: [usage], members: people });
    sent.push(input);
    return jsonResponse(200, { member_id: id(8), expires_at: '2026-12-25T12:00:00Z', invitation: 'abv_invite_once' });
  });
  const rows = page.byId('team-members').children;
  const common = ['Mudar cargos', 'Editar', 'Novo convite'];
  assert.deepEqual([...rows].map((row) => buttons(row).map((b) => b.textContent)), [
    [...common, 'Suspender', 'Remover'], [...common, 'Remover'],
    [...common, 'Reativar', 'Remover'], [...common, 'Reativar', 'Remover'], [], [...common, 'Suspender', 'Remover'],
  ]);
  const form = page.byId('team-form');
  const confirm = async (row, button) => {
    await press(rows[row], button);
    form.querySelector('[id="team-reason"]').value = 'Volta depois das férias';
    await press(form, 'Confirmar');
  };
  for (const [row, button] of [[1, 'Novo convite'], [2, 'Novo convite'], [2, 'Reativar']]) {
    await confirm(row, button);
    assert.equal(page.byId('team-form-error').textContent, 'O acesso desta pessoa já terminou. Use “Editar” e escolha outra data.');
  }
  assert.deepEqual(sent, []);
  await press(rows[3], 'Novo convite');
  assert.match(form.textContent, /deixa de funcionar para sempre\. Para a pessoa voltar com a mesma chave, use “Reativar”/);
  await confirm(3, 'Novo convite');
  await confirm(5, 'Suspender');
  assert.deepEqual(sent, [`/v1/admin/team/members/${id(8)}/invite`, `/v1/admin/team/members/${id(5)}/suspend`], 'an end date in the past stops no suspension');
});

// BUC-BO-07: an area that could not be counted is named, never taken for empty.
test('an area without a count is named, keeps its menu number and never means that nothing waits', async () => {
  let items = [{ area: 'moderation', count: 4 }, { area: 'pilots', count: 1 }];
  let usage = 503;
  const page = await open('/admin/overview/', (input) => {
    if (input === '/v1/admin/overview') return jsonResponse(200, { items });
    if (input.startsWith('/v1/admin/usage')) return jsonResponse(usage, usage === 200 ? { days: [] } : { error: { code: 'usage.unavailable', message: 'x' } });
    if (input.startsWith('/v1/admin/owner-overview')) {
      return jsonResponse(200, { generated_at: '2026-12-22T12:00:00Z', accounts_total: 9, pauta_active: 1, play_last_day: '', pages: [], regions: [], days: [], health: { database: true, schema: true, pool_total: 4, pool_busy: 1, survey_end: '', pending_jobs: 0, failed_jobs: 3 } });
    }
    return jsonResponse(200, { items: [], next_cursor: '' });
  }, { home: false, background: null });
  const text = (name) => page.byId(name).textContent;
  assert.equal(text('overview-month-error'), 'Cadastros: Serviço indisponível. Tente mais tarde.');
  assert.equal(text('overview-new'), '—');
  assert.equal(text('overview-failed'), '3');
  const again = async () => {
    page.window.popTo('/admin/overview/');
    await settle();
  };
  usage = 200;
  items = [{ area: 'moderation', count: 0, unavailable: true }, { area: 'pilots', count: 2 }];
  await again();
  assert.deepEqual(buttons(page.byId('overview-list')).map((b) => b.textContent), ['2Empresas aguardando liberação']);
  assert.match(text('overview-lead'), /2 itens esperam uma decisão\.$/);
  assert.equal(text('overview-status'), 'Não foi possível contar: Denúncias para analisar.');
  assert.deepEqual([text('count-moderation'), text('count-pilots')], ['4 pendências', '2 pendências']);
  items = [{ area: 'moderation', count: 0, unavailable: true }, { area: 'sources', count: 0, unavailable: true }];
  await again();
  assert.match(text('overview-lead'), /Não foi possível contar tudo\.$/);
  assert.equal(text('overview-status'), 'Não foi possível contar: Denúncias para analisar, Fontes de dados que precisam de você.');
  assert.equal(page.byId('count-pilots').hidden, true);
});

test('forum topics wait beside the comments, and a data source is no decision', async () => {
  const both = [{ area: 'forum-comments', count: 2 }, { area: 'forum-topics', count: 3 }, { area: 'sources', count: 1 }];
  let items = both;
  const topic = {
    ID: id(1), Kind: 'TOPIC', Category: 'FUELS', Title: 'Um tópico', Excerpt: '', BodyText: 'Texto.', Source: null, SourceAttribution: { Name: 'Motorista' },
    FirstPublishedAt: null, LocalCreatedAt: '2026-12-23T12:00:00Z', LocalUpdatedAt: '2026-12-23T12:00:00Z', PublicationState: 'PENDING_REVIEW', Visibility: 'VISIBLE', Revision: 1, CommentsEnabled: true,
    Correction: null, Region: null, FuelProduct: null, StationID: null, landing_route: '',
  };
  const answer = (input, init) => {
    if (input === '/v1/admin/overview') return jsonResponse(200, { items });
    if (input.endsWith('/publish')) {
      items = [both[0], { ...both[1], count: 2 }, both[2]];
      return jsonResponse(200, { ...topic, PublicationState: 'PUBLISHED', Revision: 2 });
    }
    if (input.endsWith(topic.ID)) return jsonResponse(200, topic);
    return jsonResponse(200, { items: input.startsWith('/v1/admin/forum/posts') ? [topic] : [], next_cursor: '', time_zone: '', days: [] });
  };
  const who = { owner: false, member_name: 'Ana', permissions: ['forum.read', 'forum.publish', 'forum.comments', 'sources.read'] };
  const page = await open('/admin/overview/', answer, { who, home: false, background: null });
  const watch = page.byId('overview-watch');
  assert.deepEqual(buttons(page.byId('overview-list')).map((b) => b.textContent), ['2Comentários do fórum para revisar', '3Tópicos do fórum para revisar']);
  assert.match(page.byId('overview-lead').textContent, /5 itens esperam uma decisão/);
  assert.equal(page.byId('count-forum-comments').textContent, '5 pendências');
  assert.equal(page.byId('overview-watch-part').hidden, false);
  assert.deepEqual(buttons(watch).map((b) => b.textContent), ['1Fontes de dados que precisam de você']);
  await press(watch, '1');
  assert.equal(page.window.location.pathname, '/admin/sources/');
  page.window.popTo('/admin/forum/');
  await settle();
  await press(page.byId('forum-posts'), 'Ver / Editar');
  page.byId('forum-publish-reason').value = 'Um tópico dentro das regras';
  page.byId('forum-publish-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('count-forum-comments').textContent, '4 pendências');
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.byId('count-forum-comments').hidden, true);

  // Nothing about the sources is said by their absence, and a page that this
  // person cannot open is not offered.
  items = both.slice(0, 2);
  const publisher = await open('/admin/overview/', answer, { who: { ...who, permissions: ['forum.publish'] }, home: false, background: null });
  assert.equal(publisher.byId('overview-list').children.length, 0);
  assert.equal(publisher.byId('overview-watch-part').hidden, true);
  assert.match(publisher.byId('overview-lead').textContent, /Nada espera uma decisão sua/);
});
