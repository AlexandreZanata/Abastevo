// The review of coin visits (B-BR-COIN-10..13, B-BR-BO-40..44).
import test, { after, afterEach, before, beforeEach, mock } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, FakeElement, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const NOW = Date.parse('2026-12-23T12:00:00Z');
const id = (n) => `7b0e2a54-0000-4000-8000-00000000050${n}`;
const at = (minutes) => new Date(NOW + minutes * 60_000).toISOString();
const refusal = (status, code) => jsonResponse(status, { error: { code, message: 'x' } });
let app;
let drawn;
before(() => { app = compileApp(root); });
after(() => app.cleanup());
beforeEach(() => {
  mock.timers.enable({ apis: ['Date', 'setInterval'], now: NOW });
  // The browser decodes the bytes; the page never gives them an address.
  drawn = [];
  URL.createObjectURL = () => assert.fail('the photo must not get an address');
  globalThis.createImageBitmap = async (blob) => {
    const bytes = await blob.text();
    if (bytes === 'broken') throw new Error('not a picture');
    return { width: 1200, height: 900, close: () => drawn.push(`closed ${bytes}`), bytes };
  };
  FakeElement.prototype.getContext = () => ({ drawImage: (picture) => drawn.push(`drew ${picture.bytes}`) });
});
afterEach(() => mock.timers.reset());

const station = { id: id(1), name: 'Posto Modelo', uf: 'MT' };
const waiting = { id: id(2), station, coins: 20, flags: ['new-member', 'unusual-price'], presence: 'NEAR', received_at: at(-60), photo_until: at(200), unpaid_without_decision: true };
const later = { ...waiting, id: id(3), station: { ...station, name: 'Posto Central' }, coins: 5, flags: ['sample'], presence: 'NO_PIN', photo_until: at(1200), unpaid_without_decision: false };
const visit = {
  id: id(2), station, state: 'PENDING', review_state: 'WAITING', coins: 20, reason: null, flags: waiting.flags, presence: 'NEAR', external_camera: true,
  received_at: at(-60), decided_at: null, photo_until: at(200), photo_available: true,
  prices: [
    { fuel_product: 'ETHANOL', unit: 'L', condition: 'STANDARD', qualifier: 'STANDARD', amount_milli_brl: 3990, counts: true, unusual: false },
    { fuel_product: 'GASOLINE_PREMIUM_GRADE', unit: 'L', condition: 'APP', qualifier: 'Clube <b>', amount_milli_brl: 8199, counts: false, unusual: true },
  ],
  driver: { account_id: null, public_alias: 'motorista-azul', joined_at: at(-9000), approved_visits: 2, rejected_visits: 1 },
  allowed: ['approve', 'reject', 'fraud'],
};
const account = {
  account_id: id(4), public_alias: 'motorista-azul', account_status: 'active', joined_at: at(-9000), left_at: null, terms_version: 'coins-terms-v1',
  balance: 60, pending_coins: 40, visits: { pending: 2, credited: 3, approved: 3, rejected: 1, fraud: 0 }, suspension: null,
};
const totals = { enabled: false, waiting_reviews: 2, due_reviews: 1, first_photo_until: at(200), oldest_received_at: at(-1265), pending_coins: 1240, credited_coins: 3400, exchanged_coins: 900 };
const REVIEWER = { owner: false, member_name: 'Rita', permissions: ['coins.review'] };
const MANAGER = { owner: false, member_name: 'Gil', permissions: ['coins.review', 'coins.manage'] };

const buttons = (node) => node.querySelectorAll('button');
const names = (node) => buttons(node).map((b) => b.textContent);
const press = (node, text) => {
  const found = buttons(node).find((b) => b.textContent.startsWith(text));
  assert.ok(found, `no button "${text}" in ${names(node).join(' | ')}`);
  found.click();
  return settle();
};
const reason = (page, id, text) => { page.byId('coins-case').querySelector(`[id="${id}"]`).value = text; };

// Opens the page. `answers` maps "METHOD path" to a body, a Response or a
// function; what is missing answers like an empty program.
async function open(answers = {}, who = REVIEWER) {
  const sent = [];
  const reads = [];
  const page = await app.mount({
    background: ['/v1/admin/overview', '/v1/admin/second-factor'],
    fetchHandler(input, init) {
      const method = init.method ?? 'GET';
      if (input === '/v1/admin/session') {
        return jsonResponse(200, method === 'POST' ? { csrf_token: 'fixture-session', expires_at: at(600) } : { key_fingerprint: 'fixture', expires_at: at(600), ...who });
      }
      const path = input.split('?')[0].replace('/v1/admin/coins/', '');
      if (method === 'POST') sent.push([path, JSON.parse(init.body), init.headers['Idempotency-Key']]);
      else reads.push(path);
      let answer = answers[`${method} ${path}`];
      if (typeof answer === 'function') answer = answer(sent);
      if (answer instanceof Response || answer instanceof Promise) return answer;
      if (answer !== undefined) return jsonResponse(200, answer);
      if (path === 'overview') return jsonResponse(200, totals);
      if (path === 'reviews') return jsonResponse(200, { items: [waiting, later], next_cursor: '' });
      if (path === `reviews/${visit.id}`) return jsonResponse(200, visit);
      return refusal(404, 'admin.not-found');
    },
  });
  const questions = [];
  page.window.confirm = (question) => { questions.push(question); return true; };
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/coins/');
  await settle();
  return { ...page, sent, reads, questions, detail: page.byId('coins-case'), error: () => page.byId('coins-detail-error').textContent };
}
const photo = (bytes = 'jpeg bytes') => new Response(bytes, { status: 200, headers: { 'Content-Type': 'image/jpeg', 'Cache-Control': 'no-store' } });
const PHOTO = `POST reviews/${visit.id}/photo`;
const DECIDE = `POST reviews/${visit.id}/decide`;

test('the queue keeps the order of the server and counts the time of each photo down', async () => {
  const page = await open();
  const list = page.byId('coins-queue-list');
  assert.deepEqual(names(list), ['Posto Modelo · MT', 'Posto Central · MT']);
  assert.match(list.children[0].textContent, /Faltam 3 h 20 min.*20 moedas.*Menos de 5 visitas aprovadas, preço fora do normal da região.*Perto do posto/s);
  assert.match(list.children[1].textContent, /Faltam 20 h.*5 moedas.*Sorteio.*Posto sem ponto no mapa/s);
  mock.timers.tick(150 * 60_000);
  assert.match(list.children[0].textContent, /Faltam 50 min/);
  mock.timers.tick(50 * 60_000);
  assert.match(list.children[0].textContent, /Prazo encerrado/);
  assert.equal(page.byId('coins-waiting').textContent, '2');
  assert.equal(page.byId('coins-pending').textContent, '1.240');
  assert.equal(page.byId('coins-enabled').textContent, 'desligado');
});

// B-BR-BO-50: nobody has to open each visit to know that time is short.
test('the page says how many photos wait, for how long, and warns before the time ends', async () => {
  let now = totals;
  const page = await open({ 'GET overview': () => now });
  const summary = page.byId('coins-queue-summary');
  const due = page.byId('coins-queue-due');
  assert.equal(summary.textContent, '2 visitas esperam análise. A mais antiga chegou há 21 h 5 min. A primeira foto vence em 3 h 20 min.');
  assert.equal(due.hidden, false);
  assert.match(due.textContent, /^1 foto vence em menos de 6 horas\./);
  const [first, second] = page.byId('coins-queue-list').children;
  assert.match(first.textContent, /Sem decisão, fecha com zero moedas/);
  assert.doesNotMatch(second.textContent, /Sem decisão/);
  assert.match(page.byId('count-coin-reviews').textContent, /^2/);
  mock.timers.tick(150 * 60_000);
  assert.match(summary.textContent, /há 23 h 35 min\. A primeira foto vence em 50 min\./);

  now = { ...totals, waiting_reviews: 1, due_reviews: 0, first_photo_until: at(1200), oldest_received_at: at(140) };
  const before = page.reads.length;
  page.byId('coins-queue-refresh').click();
  await settle();
  assert.deepEqual(page.reads.slice(before).sort(), ['overview', 'reviews']);
  assert.equal(summary.textContent, '1 visita espera análise. Ela chegou há 10 min. A foto vence em 17 h 30 min.');
  assert.equal(due.hidden, true);
  assert.match(page.byId('count-coin-reviews').textContent, /^1/);

  now = { ...totals, waiting_reviews: 0, due_reviews: 0, first_photo_until: null, oldest_received_at: null };
  page.byId('coins-queue-refresh').click();
  await settle();
  assert.equal(summary.textContent, '');
  assert.equal(page.byId('count-coin-reviews').hidden, true);
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(due.textContent, '');
});

test('the detail shows prices, station, reasons and the band, and never a position', async () => {
  const page = await open();
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  const { detail } = page;
  assert.match(detail.textContent, /Posto Modelo · MT/);
  assert.match(detail.textContent, /Etanol.*R\$\s?3,990 por litro.*Podium.*R\$\s?8,199 por litro.*Pelo aplicativo \(Clube <b>\).*fora do normal da região.*não vale mais/s);
  assert.match(detail.textContent, /Perto do posto/);
  assert.match(detail.textContent, /Câmera do sistema/);
  assert.match(detail.textContent, /motorista-azul.*2 aprovadas, 1 recusada/s);
  assert.match(detail.textContent, /Faltam 3 h 20 min/);
  assert.doesNotMatch(detail.textContent, /latitude|longitude|coordenada|metros|STANDARD/i);
  assert.ok(!names(detail).includes('Ver conta no programa'), 'the account needs coins.manage');
  assert.deepEqual(page.sent, [], 'reading a visit opens no photo');
});

test('the photo opens only through its audited route, is drawn without an address and leaves with the visit', async () => {
  const page = await open({ [PHOTO]: () => photo() });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Abrir foto');
  assert.equal(page.sent.length, 1);
  assert.equal(page.sent[0][0], `reviews/${visit.id}/photo`);
  assert.ok(page.sent[0][1].reason.length >= 10);
  assert.deepEqual(drawn, ['drew jpeg bytes', 'closed jpeg bytes']);
  const canvas = page.detail.querySelector('canvas');
  assert.deepEqual([canvas.width, canvas.height], [1200, 900]);
  assert.equal(page.detail.querySelectorAll('img').length + page.detail.querySelectorAll('a').length, 0);
  assert.ok(!names(page.detail).includes('Abrir foto'));

  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  assert.deepEqual([canvas.width, canvas.height], [0, 0], 'the pixels leave with the visit');
  assert.equal(page.detail.querySelector('canvas'), null);
  await press(page.detail, 'Abrir foto');
  assert.notEqual(page.sent[0][2], page.sent[1][2], 'each opening is audited on its own');
  const again = page.detail.querySelector('canvas');
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(again.width, 0);
});

test('the photo leaves the screen when its time ends', async () => {
  const page = await open({ [PHOTO]: () => photo() });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Abrir foto');
  reason(page, 'coins-reason', 'Placa ilegível nesta foto');
  mock.timers.tick(200 * 60_000);
  assert.equal(page.detail.querySelector('canvas'), null);
  assert.match(page.detail.textContent, /A foto venceu ou foi apagada/);
  await press(page.detail, 'Aprovar');
  assert.match(page.error(), /A foto venceu ou foi apagada/);
  assert.equal(page.sent.length, 1);
  assert.equal(page.detail.querySelector('[id="coins-reason"]').value, 'Placa ilegível nesta foto');
});

test('an expired, unreadable or damaged photo says what happened', async () => {
  let answer = refusal(404, 'admin.not-found');
  let gone = false;
  const page = await open({ [PHOTO]: () => { gone = answer.status === 404; return answer; }, [`GET reviews/${visit.id}`]: () => (gone ? { ...visit, photo_available: false, allowed: ['reject', 'fraud'] } : visit) });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Abrir foto');
  assert.match(page.detail.textContent, /A foto venceu ou foi apagada/);
  assert.deepEqual(names(page.detail), ['Recusar visita', 'Marcar fraude', 'Confirmar fraude'], 'the page shows what is still possible');
  gone = false;
  for (const [next, expected] of [[() => refusal(503, 'coins.photo-unavailable'), /não pôde ser lida com segurança/], [() => photo('broken'), /não pôde ser mostrada/]]) {
    answer = next();
    await press(page.byId('coins-queue-list'), 'Posto Modelo');
    await press(page.detail, 'Abrir foto');
    assert.match(page.error(), expected);
    assert.equal(page.detail.querySelector('canvas'), null);
    assert.ok(names(page.detail).includes('Abrir foto'), 'the opening can be tried again');
  }
});

test('an approval needs the opened photo and a confirmation; the reason has a standard text', async () => {
  let decided = false;
  const page = await open({
    [PHOTO]: () => photo(),
    [DECIDE]: () => { decided = true; return { id: visit.id, decision: 'approve', closed_visits: 0, reversed_coins: 0, suspended: false, suspended_until: null }; },
    'GET reviews': () => ({ items: decided ? [later] : [waiting, later], next_cursor: '' }),
  });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Aprovar');
  assert.match(page.error(), /Abra a foto/);
  await press(page.detail, 'Abrir foto');
  page.window.confirm = (question) => { page.questions.push(question); return false; };
  await press(page.detail, 'Aprovar');
  assert.equal(page.sent.length, 1, 'without the confirmation nothing is sent');
  page.window.confirm = () => true;
  await press(page.detail, 'Aprovar');
  assert.match(page.questions[0], /Aprovar.*Posto Modelo · MT.*20 moedas/s);
  assert.deepEqual(page.sent[1].slice(0, 2), [`reviews/${visit.id}/decide`, { decision: 'approve', reason: 'Preços conferidos com a foto' }]);
  assert.equal(page.byId('coins-detail').hidden, true);
  assert.equal(page.byId('coins-queue-status').textContent, 'Visita aprovada.');
  assert.deepEqual(names(page.byId('coins-queue-list')), ['Posto Central · MT']);
  assert.equal(page.reads.filter((path) => path === 'overview').length, 2, 'the numbers follow the decision');
});

test('a refusal needs a reason and closes the visit with zero coins; a lost answer repeats the same decision', async () => {
  const page = await open({ [DECIDE]: (sent) => {
    if (sent.length === 1) throw new TypeError('network');
    return { id: visit.id, decision: 'reject', closed_visits: 1, reversed_coins: 0, suspended: false, suspended_until: null };
  } });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Recusar visita');
  assert.match(page.error(), /10 a 500/);
  reason(page, 'coins-reason', 'A placa mostra outro preço');
  await press(page.detail, 'Recusar visita');
  assert.match(page.error(), /Falha de rede/);
  await press(page.detail, 'Recusar visita');
  assert.deepEqual(page.sent[0], page.sent[1]);
  assert.deepEqual(page.sent[0][1], { decision: 'reject', reason: 'A placa mostra outro preço' });
  assert.match(page.questions[0], /zero moedas/);
  assert.match(page.byId('coins-queue-status').textContent, /^Visita recusada\. Ela fechou com zero moedas\./);
});

test('fraud states its suspension and says everything that it did', async () => {
  const page = await open({ [DECIDE]: { id: visit.id, decision: 'fraud', closed_visits: 3, reversed_coins: 60, suspended: true, suspended_until: at(90 * 1440) } });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  const box = page.detail.querySelector('[id="coins-fraud"]');
  assert.equal(box.hidden, true);
  await press(page.detail, 'Marcar fraude');
  assert.equal(box.hidden, false);
  assert.match(box.textContent, /visitas pendentes.*saldo.*suspende.*Premium/s);
  reason(page, 'coins-reason', 'Mesma foto em três postos');
  const [days, forever] = box.querySelectorAll('input');
  for (const wrong of ['', '0', '1.5', '3651', '-3']) {
    days.value = wrong;
    await press(box, 'Confirmar fraude');
    assert.match(page.error(), /1 a 3\.650/, wrong);
  }
  assert.equal(page.sent.length, 0);
  days.value = '90';
  await press(box, 'Confirmar fraude');
  assert.match(page.questions[0], /90 dias/);
  assert.deepEqual(page.sent[0][1], { decision: 'fraud', reason: 'Mesma foto em três postos', suspension_days: 90 });
  assert.match(page.byId('coins-queue-status').textContent, /Fraude registrada: 3 visitas encerradas, 60 moedas retiradas e conta suspensa até 23\/03\/2027/);

  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Marcar fraude');
  reason(page, 'coins-reason', 'Mesma foto em três postos');
  const open2 = page.detail.querySelector('[id="coins-fraud"]').querySelectorAll('input');
  open2[1].checked = true;
  open2[1].dispatch('change');
  assert.equal(open2[0].disabled, true);
  await press(page.detail, 'Confirmar fraude');
  assert.match(page.questions[1], /sem data para terminar/);
  assert.equal(page.sent[1][1].suspension_days, 0);
  assert.ok(forever);
});

test('a visit that somebody closed first shows its state now and the reason', async () => {
  let closed = false;
  const page = await open({
    [DECIDE]: () => { closed = true; return refusal(409, 'coins.closed'); },
    [`GET reviews/${visit.id}`]: () => (closed ? { ...visit, state: 'CLOSED', review_state: 'REJECTED', coins: 0, reason: 'rejected', decided_at: at(0), photo_available: false, allowed: [] } : visit),
  });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  reason(page, 'coins-reason', 'A placa mostra outro preço');
  await press(page.detail, 'Recusar visita');
  assert.match(page.error(), /já foi decidida ou encerrada/);
  assert.match(page.detail.textContent, /Encerrada sem moedas.*Recusada pela equipe/s);
  assert.match(page.detail.textContent, /não muda mais/);
  assert.deepEqual(names(page.detail), [], 'nothing is left to decide');
  assert.equal(page.reads.filter((path) => path === 'reviews').length, 2, 'the queue follows');
});

test('the own visit offers no decision, and the refusal of the server has a clear text', async () => {
  let allowed = [];
  const page = await open({ [`GET reviews/${visit.id}`]: () => ({ ...visit, allowed }), [DECIDE]: () => refusal(403, 'coins.own-visit') });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  assert.match(page.detail.textContent, /conta ligada a você.*Outra pessoa da equipe/s);
  assert.deepEqual(names(page.detail), ['Abrir foto']);
  allowed = visit.allowed;
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  reason(page, 'coins-reason', 'A placa mostra outro preço');
  await press(page.detail, 'Recusar visita');
  assert.match(page.error(), /conta ligada a você/);
});

test('an approved visit can still be refused, and says why it cannot be approved again', async () => {
  const page = await open({ [`GET reviews/${visit.id}`]: { ...visit, review_state: 'APPROVED', decided_at: at(-5), allowed: ['reject', 'fraud'] } });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  assert.match(page.detail.textContent, /já foi aprovada.*liberadas/s);
  assert.deepEqual(names(page.detail), ['Abrir foto', 'Recusar visita', 'Marcar fraude', 'Confirmar fraude']);
});

test('a late answer never paints over the visit that is open', async () => {
  let release;
  const page = await open({ [`GET reviews/${later.id}`]: () => ({ ...visit, id: later.id, station: later.station }), [PHOTO]: () => new Promise((resolve) => { release = () => resolve(photo()); }) });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Abrir foto');
  await press(page.byId('coins-queue-list'), 'Posto Central');
  release();
  await settle();
  assert.match(page.detail.textContent, /Posto Central/);
  assert.equal(page.detail.querySelector('canvas'), null);
  assert.deepEqual(drawn, ['closed jpeg bytes']);
});

// B-BR-BO-113.
test('a decision of the earlier person says and reads nothing for the next one', async () => {
  let release;
  const page = await open({ [`POST reviews/${visit.id}/decide`]: () => new Promise((resolve) => { release = () => resolve(jsonResponse(200, { closed_visits: 1, reversed_coins: 0, suspended_until: null })); }) });
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  reason(page, 'coins-reason', 'O preço não é o da foto.');
  await press(page.detail, 'Recusar visita');
  assert.equal(page.sent.length, 1);
  page.byId('logout-button').click();
  await settle();
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/coins/');
  await settle();
  const asked = page.reads.length;
  release();
  await settle();
  assert.equal(page.reads.length, asked);
  assert.equal(page.byId('coins-queue-status').textContent, '');
});

test('the account view opens from a visit and suspends and lifts with a confirmation', async () => {
  let now = account;
  const suspended = { active: true, reason: 'team', from: at(0), until: at(30 * 1440) };
  const page = await open({
    [`GET reviews/${visit.id}`]: { ...visit, driver: { ...visit.driver, account_id: account.account_id } },
    [`GET accounts/${account.account_id}`]: () => now,
    [`POST accounts/${account.account_id}/suspension`]: (sent) => {
      now = { ...account, suspension: sent.at(-1)[1].action === 'suspend' ? suspended : { ...suspended, active: false, until: at(1) } };
      return { account_id: account.account_id, suspension: now.suspension };
    },
  }, MANAGER);
  await press(page.byId('coins-queue-list'), 'Posto Modelo');
  await press(page.detail, 'Ver conta no programa');
  const box = page.byId('coins-account');
  assert.equal(page.byId('coins-account-detail').hidden, false);
  assert.equal(page.byId('coins-account-id').value, account.account_id);
  assert.match(box.textContent, /motorista-azul.*Ativa.*60 moedas.*40 moedas.*2 pendentes, 3 creditadas.*3 aprovadas, 1 recusada, 0 por fraude.*Nenhuma/s);
  assert.deepEqual(names(box), ['Suspender']);
  const suspensionReason = () => box.querySelector('[id="coins-suspension-reason"]');
  suspensionReason().value = 'Contas trocando de telefone';
  box.querySelectorAll('input')[0].value = '30';
  await press(box, 'Suspender');
  assert.match(page.questions[0], /30 dias.*O saldo continua/s);
  assert.deepEqual(page.sent[0].slice(0, 2), [`accounts/${account.account_id}/suspension`, { action: 'suspend', days: 30, reason: 'Contas trocando de telefone' }]);
  assert.match(box.textContent, /Suspensa.*decisão da equipe/s);
  assert.equal(page.byId('coins-account-status').textContent, 'Conta suspensa no programa.');
  assert.deepEqual(names(box), ['Trocar a suspensão', 'Encerrar a suspensão']);
  suspensionReason().value = 'Caso explicado pelo motorista';
  await press(box, 'Encerrar a suspensão');
  assert.deepEqual(page.sent[1][1], { action: 'lift', reason: 'Caso explicado pelo motorista' });
  assert.match(box.textContent, /Encerrada em/);
  assert.deepEqual(names(box), ['Suspender']);
});

test('an account is found by its ID, and one that never joined says so', async () => {
  const page = await open({ [`GET accounts/${account.account_id}`]: account }, MANAGER);
  const search = async (value) => {
    page.byId('coins-account-id').value = value;
    page.byId('coins-account-form').dispatch('submit');
    await settle();
    return page.byId('coins-account-error').textContent;
  };
  assert.match(await search('motorista'), /ID da conta/);
  assert.match(await search(id(9)), /nunca entrou no programa/);
  assert.equal(page.byId('coins-account-detail').hidden, true);
  assert.equal(await search(` ${account.account_id.toUpperCase()} `), '');
  assert.equal(page.byId('coins-account-detail').hidden, false);
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(page.byId('coins-account').children.length, 0);
  assert.equal(page.byId('coins-account-id').value, '');
});

// BO-43: the menu hides what would be refused, and the route goes home.
test('each permission opens only its part, and nobody else reaches the page', async () => {
  const enter = async (permissions) => {
    const page = await open({}, { owner: false, member_name: 'Caio', permissions });
    const link = page.document.createElement('a');
    link.setAttribute('data-route', '/admin/coins/');
    page.byId('main-nav').appendChild(link);
    page.window.popTo('/admin/coins/');
    await settle();
    return { ...page, link };
  };
  const other = await enter(['accounts.read', 'moderation.read', 'moderation.decide']);
  assert.equal(other.window.location.pathname, '/admin/overview/');
  assert.equal(other.byId('view-coins').hidden, true);
  assert.equal(other.link.hidden, true);
  assert.deepEqual(other.reads, []);

  const reviewer = await enter(['coins.review']);
  assert.equal(reviewer.byId('view-coins').hidden, false);
  assert.equal(reviewer.link.hidden, false);
  assert.equal(reviewer.byId('coins-review-section').hidden, false);
  assert.equal(reviewer.byId('coins-program-section').hidden, false);
  assert.equal(reviewer.byId('coins-account-section').hidden, true);

  const manager = await enter(['coins.manage']);
  assert.equal(manager.byId('view-coins').hidden, false);
  assert.equal(manager.byId('coins-review-section').hidden, true);
  assert.equal(manager.byId('coins-program-section').hidden, true);
  assert.equal(manager.byId('coins-account-section').hidden, false);
  assert.deepEqual(manager.reads, [], 'the queue is not asked for without its permission');
});

// BO-40: absent is unknown, not zero.
test('a visit says how many earlier ones of the driver were fraud', async () => {
  let driver = visit.driver;
  const page = await open({ [`GET reviews/${visit.id}`]: () => ({ ...visit, driver }) });
  for (const [fraud, line, badge] of [
    [undefined, '2 aprovadas, 1 recusada', false], [0, '2 aprovadas, 1 recusada, nenhuma com fraude', false], [1, '2 aprovadas, 1 recusada, 1 com fraude', true],
  ]) {
    driver = { ...visit.driver, ...(fraud === undefined ? {} : { fraud_visits: fraud }) };
    await press(page.byId('coins-queue-list'), 'Posto Modelo');
    const earlier = page.detail.querySelectorAll('div').find((row) => row.children[0]?.textContent === 'Análises anteriores');
    assert.equal(earlier.children[1].textContent, line);
    assert.equal(page.detail.textContent.includes('Já teve visita marcada como fraude.'), badge);
  }
});
