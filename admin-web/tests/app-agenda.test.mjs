import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { compileApp, jsonResponse, openings, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const POST = '00000000-0000-4000-8000-000000000001';
const schedules = '/v1/admin/forum/schedules';
let app;
let agenda;
before(async () => {
  app = compileApp(root);
  agenda = await import(pathToFileURL(`${app.outDir}/agenda.js`).href);
});
after(() => app.cleanup());

const entry = (extra = {}) => ({
  post_id: POST, title: 'Etanol em janeiro', kind: 'EDITORIAL', category: 'FUELS', landing_route: '', format: 'REPORT',
  publish_at: '2099-01-05T12:00:00Z', state: 'SCHEDULED', failure_code: '', approved_revision: 3, revision: 3,
  publication_state: 'DRAFT', visibility: 'VISIBLE', published_at: null, ...extra,
});
const post = (extra = {}) => ({
  ID: POST, Kind: 'EDITORIAL', Category: 'FUELS', Title: 'Etanol em janeiro', Excerpt: '', BodyText: 'Texto.', Source: null,
  SourceAttribution: { Name: 'Equipe Abastevo' }, FirstPublishedAt: null, LocalCreatedAt: '2026-12-23T12:00:00Z', LocalUpdatedAt: '2026-12-23T12:00:00Z',
  PublicationState: 'DRAFT', Visibility: 'VISIBLE', Revision: 3, CommentsEnabled: true, Correction: null, Region: null, FuelProduct: null,
  StationID: null, landing_route: '/guias/gnv-compensa/', ...extra,
});

async function open(handler = () => null, { waiting = [], published = [], drafts = [], permissions } = {}) {
  const page = await app.mount({
    fetchHandler(input, init) {
      const answer = handler(input, init);
      if (answer) return answer;
      if (input === '/v1/admin/session') {
        return jsonResponse(200, {
          csrf_token: 'fixture-token', key_fingerprint: 'fixture', expires_at: '2099-12-21T20:00:00Z',
          ...(permissions === undefined ? {} : { owner: false, name: 'Pessoa', permissions }),
        });
      }
      if (input === schedules) return jsonResponse(200, { waiting, published, limit: 200 });
      if (input.startsWith('/v1/admin/forum/posts?')) return jsonResponse(200, { items: drafts, next_cursor: null });
      if (input === `/v1/admin/forum/posts/${POST}`) return jsonResponse(200, post());
      if (input.endsWith('/schedule')) return jsonResponse(200, entry());
      return jsonResponse(200, post());
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/agenda/');
  await settle();
  page.text = (id) => page.byId(`agenda-${id}`).textContent;
  page.type = (id, value) => { page.byId(`agenda-${id}`).value = value; page.byId(`agenda-${id}`).dispatch('input'); };
  page.posted = () => page.calls.filter(({ method, input }) => method === 'POST' && input !== '/v1/admin/session');
  return page;
}

test('hours are the ones of Brasília, whatever the clock of the computer', () => {
  assert.equal(agenda.instant('2027-01-05', '09:30').toISOString(), '2027-01-05T12:30:00.000Z');
  assert.deepEqual(agenda.brasilia('2027-01-05T01:15:00Z'), ['2027-01-04', '22:15']);
  assert.equal(agenda.whenText('2027-01-05T12:30:00Z'), 'terça-feira, 5 de janeiro, às 09:30');
});

test('the preview reads the text like the app and the site', () => {
  assert.deepEqual(agenda.blocks('Subtítulo\n\nUm parágrafo.\r\nOutra linha.\n \n- um\n- dois\n\nFim?'), [
    { kind: 'heading', text: 'Subtítulo' }, { kind: 'text', text: 'Um parágrafo.\nOutra linha.' },
    { kind: 'list', items: ['um', 'dois'] }, { kind: 'text', text: 'Fim?' },
  ]);
  assert.equal(agenda.blocks('a'.repeat(80))[0].kind, 'heading');
  assert.equal(agenda.blocks('a'.repeat(81))[0].kind, 'text');
});

test('the agenda is grouped by day and says what needs a person', async () => {
  const page = await open(undefined, {
    waiting: [
      entry({ post_id: 'late', title: 'Atrasado', publish_at: '2026-01-02T12:00:00Z' }),
      entry(),
      entry({ post_id: 'second', title: 'Segundo do dia', publish_at: '2099-01-05T21:00:00Z', format: 'NEWS' }),
      entry({ post_id: 'changed', title: 'Texto mudou', publish_at: '2099-01-06T12:00:00Z', revision: 4 }),
      entry({ post_id: 'failed', title: 'Sem fonte', publish_at: '2099-01-07T12:00:00Z', state: 'FAILED', failure_code: 'missing-rights' }),
    ],
    drafts: [post({ ID: 'draft', Title: 'Sem data' }), post()],
    published: [entry({ title: 'Já saiu', state: 'PUBLISHED', published_at: '2026-12-22T12:00:00Z' })],
  });
  assert.equal(page.byId('view-agenda').hidden, false);
  assert.equal(page.text('waiting'), '2');
  assert.equal(page.text('attention'), '3');
  assert.equal(page.text('next'), '05/01, 09:00');
  assert.equal(page.byId('agenda-days').children.length, 4);
  assert.match(page.byId('agenda-days').children[1].textContent, /05.*segunda-feira.*09:00Etanol em janeiroRelatório estatístico.*18:00Segundo do diaNotícia/);
  const text = page.text('days');
  assert.match(text, /Atrasado\. O servidor tenta de novo/);
  assert.match(text, /O texto mudou depois do agendamento/);
  assert.match(text, /a fonte está sem permissão/);
  // A scheduled draft is in the agenda, not in the list of drafts without a date.
  assert.match(page.text('drafts'), /Sem data/);
  assert.doesNotMatch(page.text('drafts'), /Etanol em janeiro/);
  assert.match(page.text('published'), /Já saiu.*terça-feira, 22 de dezembro, às 09:00/);
});

test('a new post is created and then scheduled with the revision it got', async () => {
  const page = await open();
  assert.match(page.text('status'), /Nenhum post agendado/);
  page.byId('agenda-new').click();
  assert.equal(page.byId('agenda-write').hidden, false);
  page.type('title', ' Etanol em janeiro ');
  page.type('body', 'Texto.');
  page.type('day', '2099-01-05');
  page.type('time', '09:00');
  assert.match(page.text('paper'), /Etanol em janeiro.*Texto\./);
  assert.match(page.text('date-text'), /Sai segunda-feira, 5 de janeiro, às 09:00, no horário de Brasília/);
  page.byId('agenda-format').value = 'REPORT';
  page.byId('agenda-form').dispatch('submit');
  await settle(20);
  const [created, scheduled, ...rest] = page.posted();
  assert.equal(rest.length, 0);
  assert.equal(created.input, '/v1/admin/forum/posts');
  assert.equal(created.body.kind, 'EDITORIAL');
  assert.equal(created.body.title, 'Etanol em janeiro');
  assert.equal(scheduled.input, `/v1/admin/forum/posts/${POST}/schedule`);
  assert.equal(scheduled.body.expected_revision, 3);
  assert.equal(scheduled.body.publish_at, '2099-01-05T12:00:00.000Z');
  assert.equal(scheduled.body.format, 'REPORT');
  assert.ok(scheduled.body.reason.length >= 10);
  assert.equal(page.byId('agenda-write').hidden, true);
  assert.match(page.text('status'), /Agendado: "Etanol em janeiro" sai segunda-feira, 5 de janeiro/);
});

test('a refused date keeps the text and the retry does not create the post again', async () => {
  let refuse = true;
  const keys = [];
  const page = await open((input, init) => {
    if (!input.endsWith('/schedule')) return null;
    keys.push(init.headers['Idempotency-Key']);
    return refuse ? jsonResponse(503, { error: { code: 'forum.unavailable', message: '' } }) : null;
  });
  page.byId('agenda-new').click();
  page.type('title', 'Etanol em janeiro');
  page.type('body', 'Texto.');
  page.type('day', '2099-01-05');
  page.byId('agenda-guide').value = '/guias/gnv-compensa/';
  page.byId('agenda-category').value = 'FUELS';
  page.byId('agenda-form').dispatch('submit');
  await settle(20);
  assert.equal(page.byId('agenda-write').hidden, false);
  assert.match(page.text('write-error'), /indisponível/);
  assert.equal(page.byId('agenda-title').value, 'Etanol em janeiro');
  refuse = false;
  page.byId('agenda-form').dispatch('submit');
  await settle(20);
  assert.equal(page.posted().filter(({ input }) => input === '/v1/admin/forum/posts').length, 1);
  assert.equal(keys.length, 2);
  assert.equal(keys[0], keys[1]);
  assert.equal(page.byId('agenda-write').hidden, true);
});

test('nothing is sent without a text or with a date that passed', async () => {
  const page = await open();
  page.byId('agenda-new').click();
  page.byId('agenda-form').dispatch('submit');
  assert.match(page.text('write-error'), /Título é obrigatório/);
  page.type('title', 'Título');
  page.byId('agenda-form').dispatch('submit');
  assert.match(page.text('write-error'), /Escreva o texto/);
  page.type('body', 'Texto.');
  page.byId('agenda-form').dispatch('submit');
  assert.match(page.text('write-error'), /Escolha o dia e a hora/);
  page.type('day', '2020-01-05');
  page.byId('agenda-form').dispatch('submit');
  assert.match(page.text('write-error'), /ainda não passou/);
  await settle();
  assert.equal(page.posted().length, 0);
});

test('an entry opens with its text and date, publishes now or leaves the agenda after a yes', async () => {
  const page = await open(undefined, { waiting: [entry()] });
  const press = (label) => page.byId('agenda-days').querySelectorAll('button').find((created) => created.textContent === label).click();
  press('Editar ou mudar a data');
  await settle();
  assert.equal(page.byId('agenda-title').value, 'Etanol em janeiro');
  assert.equal(page.byId('agenda-guide').value, '/guias/gnv-compensa/');
  assert.equal(page.byId('agenda-day').value, '2099-01-05');
  assert.equal(page.byId('agenda-time').value, '09:00');
  // Only the date changes: the text is not edited, so its revision stays.
  page.type('time', '10:00');
  page.byId('agenda-form').dispatch('submit');
  await settle(20);
  assert.deepEqual(page.posted().map(({ input }) => input), [`/v1/admin/forum/posts/${POST}/schedule`]);

  page.window.confirm = () => false;
  press('Tirar da agenda');
  press('Publicar agora');
  await settle();
  assert.equal(page.posted().length, 1);
  page.window.confirm = () => true;
  press('Tirar da agenda');
  await settle(20);
  assert.equal(page.posted().at(-1).input, `/v1/admin/forum/posts/${POST}/unschedule`);
  press('Publicar agora');
  await settle(20);
  assert.equal(page.posted().at(-1).input, `/v1/admin/forum/posts/${POST}/publish`);
  assert.equal(page.posted().at(-1).body.expected_revision, 3);
});

test('who only reads sees the agenda without actions, and sign-out clears the text', async () => {
  const reader = await open(undefined, { waiting: [entry()], permissions: ['forum.read'] });
  assert.equal(reader.byId('agenda-new').hidden, true);
  assert.equal(reader.byId('agenda-days').querySelector('button'), null);

  const page = await open(undefined, { waiting: [entry()] });
  page.byId('agenda-new').click();
  page.type('title', 'Segredo');
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.byId('agenda-title').value, '');
  assert.equal(page.text('days') + page.text('paper').replace('O post aparece aqui enquanto você escreve.', ''), '');
});

const line = (page, label) => page.byId('agenda-days').querySelectorAll('button').find((created) => created.textContent === label);
const later = () => {
  let release;
  return [new Promise((resolve) => { release = resolve; }), () => release()];
};

test('a text nobody approved is opened before it can be published', async () => {
  const page = await open(undefined, { waiting: [entry({ revision: 4 })] });
  assert.equal(line(page, 'Publicar agora'), undefined);
  assert.notEqual(line(page, 'Editar ou mudar a data'), undefined);
});

test('the same action done again later is a new operation', async () => {
  const keys = [];
  const page = await open((input, init) => {
    if (input.endsWith('/unschedule')) keys.push(init.headers['Idempotency-Key']);
    return null;
  }, { waiting: [entry()] });
  for (let time = 0; time < 2; time += 1) {
    line(page, 'Tirar da agenda').click();
    await settle(20);
  }
  assert.equal(new Set(keys).size, 2);
});

test('every draft without a date is listed, also behind a page of scheduled ones', async () => {
  const page = await open((input) => {
    if (!input.startsWith('/v1/admin/forum/posts?')) return null;
    return input.includes('cursor=older') ? jsonResponse(200, { items: [post({ ID: 'old', Title: 'Rascunho antigo' })], next_cursor: null })
      : jsonResponse(200, { items: [post()], next_cursor: 'older' });
  }, { waiting: [entry()] });
  assert.match(page.text('drafts'), /Rascunho antigo/);
  assert.equal(page.text('drafts-status'), '');
});

test('the desk opens its tab again when the search left it open behind another one', async () => {
  const page = await open(undefined, { waiting: [entry()] });
  const opened = openings(page.byId('agenda-write'));
  for (const press of [() => page.byId('agenda-new').click(), () => line(page, 'Editar ou mudar a data').click()]) {
    for (const time of ['first', 'second']) {
      const before = opened();
      press();
      await settle();
      assert.ok(opened() > before, time);
    }
  }
});

test('a text that arrives late never replaces what the person started to write', async () => {
  const [wait, release] = later();
  const page = await open((input) => (input === `/v1/admin/forum/posts/${POST}` ? wait.then(() => jsonResponse(200, post())) : null), { waiting: [entry()] });
  line(page, 'Editar ou mudar a data').click();
  page.byId('agenda-new').click();
  page.type('title', 'Outro post');
  release();
  await settle(20);
  assert.equal(page.byId('agenda-title').value, 'Outro post');
});

async function signIn(page, key) {
  page.byId('admin-key').value = key;
  page.byId('login-form').dispatch('submit');
  await settle();
}

test('the next person on the same page never gets the text or the pending work of the earlier one', async () => {
  const [wait, release] = later();
  let person = 'first';
  let expired = false;
  const page = await open((input) => {
    if (input === '/v1/admin/session' && person !== 'first') {
      return jsonResponse(200, { csrf_token: 'other-token', key_fingerprint: person, expires_at: '2099-12-21T20:00:00Z' });
    }
    if (expired && input === schedules) return jsonResponse(401, { error: { code: 'admin.denied', message: '' } });
    return input === '/v1/admin/forum/posts' ? wait.then(() => jsonResponse(200, post())) : null;
  });
  page.byId('agenda-new').click();
  page.type('title', 'Segredo');
  page.type('body', 'Texto.');
  page.type('day', '2099-01-05');
  page.byId('agenda-form').dispatch('submit');
  await settle();

  // The session ends without a sign-out, then somebody else signs in.
  expired = true;
  page.window.popTo('/admin/agenda/');
  await settle();
  expired = false;
  person = 'second';
  await signIn(page, 'fixture-other');
  page.window.popTo('/admin/agenda/');
  await settle();
  assert.equal(page.byId('agenda-title').value, '');
  page.type('title', 'Meu texto');
  release();
  await settle(20);
  assert.equal(page.posted().filter(({ input }) => input.endsWith('/schedule')).length, 0);
  assert.equal(page.byId('agenda-title').value, 'Meu texto');
  assert.doesNotMatch(page.text('status'), /Segredo/);
});

// B-BR-BO-116: the desk repeats its own operations, so it says it too.
test('a post without an answer frees the desk, and trying again is the same operation', async (t) => {
  const keys = [];
  const page = await open((input, init) => {
    if (input !== '/v1/admin/forum/posts' || init.method !== 'POST') return null;
    keys.push(init.headers['Idempotency-Key']);
    return keys.length > 1 ? null : new Promise((_resolve, reject) => { init.signal.addEventListener('abort', () => reject(init.signal.reason)); });
  });
  page.byId('agenda-new').click();
  page.type('title', 'Um rascunho');
  page.type('body', 'Texto.');
  const limit = new AbortController();
  t.mock.method(AbortSignal, 'timeout', () => limit.signal);
  page.byId('agenda-draft').click();
  await settle();
  assert.equal(page.byId('agenda-draft').disabled, true);
  t.mock.restoreAll();
  limit.abort(new DOMException('late', 'TimeoutError'));
  await settle();
  assert.equal(page.byId('agenda-draft').disabled, false);
  assert.equal(page.text('write-error'), 'O servidor não respondeu a tempo. Tente de novo. A mesma ação não é feita duas vezes.');
  page.byId('agenda-draft').click();
  await settle(20);
  assert.match(page.text('status'), /^Rascunho salvo/);
  assert.equal(new Set(keys).size, 1);
});

test('an action on a line of the agenda that gets no answer says that it is safe to repeat', async (t) => {
  const page = await open((input, { method, signal }) => {
    if (method === 'POST' && input.startsWith('/v1/admin/forum/')) throw signal.reason;
    return null;
  }, { waiting: [entry()] });
  const late = AbortSignal.abort(new DOMException('late', 'TimeoutError'));
  t.mock.method(AbortSignal, 'timeout', () => late);
  line(page, 'Tirar da agenda').click();
  await settle();
  assert.equal(page.text('error'), 'O servidor não respondeu a tempo. Tente de novo. A mesma ação não é feita duas vezes.');
});
