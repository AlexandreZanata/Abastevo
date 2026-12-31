import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { repeatsOperation } from './support/commands.mjs';
import { compileApp, jsonResponse, openings, settle } from './support/fake-dom.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

async function loadModules() {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'adm-web-forum-'));
  try {
    const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
    execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc', [
      '--project', path.join(root, 'tsconfig.json'), '--outDir', tmpDir,
    ], { cwd: root, stdio: 'pipe' });
    const validators = await import(pathToFileURL(path.join(tmpDir, 'validators.js')).href);
    const api = await import(pathToFileURL(path.join(tmpDir, 'api.js')).href);
    return { validators, api };
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

test('forum validators: title bounds and code points', async () => {
  const { validators: v } = await loadModules();
  assert.equal(v.FORUM_TITLE_MAX, 120);
  assert.equal(v.FORUM_EXCERPT_MAX, 400);
  assert.equal(v.FORUM_BODY_MAX, 4000);

  // Title
  assert.equal(v.forumTitleError(''), 'Título é obrigatório.');
  assert.equal(v.forumTitleError('   '), 'Título é obrigatório.');
  assert.equal(v.forumTitleError('A'), null);
  assert.equal(v.forumTitleError('x'.repeat(120)), null);
  assert.equal(v.forumTitleError('x'.repeat(121)), 'Título deve ter no máximo 120 caracteres.');
  // Multibyte unicode / emoji: 119 chars + 1 emoji = 120
  assert.equal(v.forumTitleError('x'.repeat(119) + '⛽'), null);
  assert.equal(v.forumTitleError('x'.repeat(120) + '⛽'), 'Título deve ter no máximo 120 caracteres.');

  // Excerpt
  assert.equal(v.forumExcerptError(''), null);
  assert.equal(v.forumExcerptError('x'.repeat(400)), null);
  assert.equal(v.forumExcerptError('x'.repeat(401)), 'Resumo deve ter no máximo 400 caracteres.');

  // Body
  assert.equal(v.forumBodyError(''), null);
  assert.equal(v.forumBodyError('x'.repeat(4000)), null);
  assert.equal(v.forumBodyError('x'.repeat(4001)), 'Corpo do texto deve ter no máximo 4000 caracteres.');

  // Categories
  assert.equal(v.isForumCategory('FUELS'), true);
  assert.equal(v.isForumCategory('ELECTRIC'), true);
  assert.equal(v.isForumCategory('TRAFFIC_RULES'), true);
  assert.equal(v.isForumCategory('VEHICLES_TECH'), true);
  assert.equal(v.isForumCategory('ROADS_MOBILITY'), true);
  assert.equal(v.isForumCategory('DRIVER_ECONOMY'), true);
  assert.equal(v.isForumCategory('ABASTEVO_DATA'), true);
  assert.equal(v.isForumCategory('UNKNOWN'), false);
  assert.equal(v.isForumCategory('fuels'), false);

  // Kinds
  assert.equal(v.isForumKind('EDITORIAL'), true);
  assert.equal(v.isForumKind('NEWS'), true);
  assert.equal(v.isForumKind('TOPIC'), true);
  assert.equal(v.isForumKind('BULLETIN'), true);
  assert.equal(v.isForumKind('OTHER'), false);
});

test('forum api client: list, detail, create, edit, publish, visibility', async () => {
  const { api } = await loadModules();

  const recordedCalls = [];
  const fakeFetch = async (input, init) => {
    recordedCalls.push({ url: input, method: init.method, headers: init.headers, body: init.body });
    if (input === '/v1/admin/session') {
      return new Response(JSON.stringify({ csrf_token: 'test-csrf-token', expires_at: '2026-11-06T00:00:00Z' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (input.startsWith('/v1/admin/forum/sources')) {
      return new Response(JSON.stringify({
        items: [
          {
            id: '00000000-0000-0000-0000-000000000001',
            code: 'abastevo',
            name: 'Abastevo',
            kind: 'ABASTEVO',
            origin_url: 'https://abastevo.com.br',
            collection_enabled: true,
            publication_enabled: true,
            rights_status: 'APPROVED',
            title_allowed: true,
            excerpt_allowed: true,
            image_allowed: false,
            terms_url: 'https://abastevo.com.br/terms',
            attribution: 'Redação Abastevo',
            checkpoint_failures: 0,
          },
        ],
      }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }
    if (input.startsWith('/v1/admin/forum/posts')) {
      if (input.endsWith('/reject')) {
        return new Response(JSON.stringify({
          ID: '00000000-0000-0000-0000-000000000002',
          Kind: 'EDITORIAL',
          Category: 'FUELS',
          Title: 'Título de teste',
          Excerpt: 'Resumo de teste',
          BodyText: 'Corpo de teste completo',
          PublicationState: 'REJECTED',
          Visibility: 'VISIBLE',
          Revision: 2,
          SourceID: '00000000-0000-0000-0000-000000000001',
          SourceAttribution: { Name: 'Abastevo Editorial' },
          LocalCreatedAt: '2026-11-05T12:00:00Z',
          LocalUpdatedAt: '2026-11-05T12:30:00Z',
          FirstPublishedAt: null,
        }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      if (init.method === 'GET' && !input.includes('00000000-0000-0000-0000-000000000002')) {
        return new Response(JSON.stringify({
          items: [
            {
              ID: '00000000-0000-0000-0000-000000000002',
              Kind: 'EDITORIAL',
              Category: 'FUELS',
              Title: 'Título de teste',
              Excerpt: 'Resumo de teste',
              PublicationState: 'DRAFT',
              Visibility: 'VISIBLE',
              Revision: 1,
              LocalCreatedAt: '2026-11-05T12:00:00Z',
              LocalUpdatedAt: '2026-11-05T12:00:00Z',
              FirstPublishedAt: null,
              SourceID: '00000000-0000-0000-0000-000000000001',
            },
          ],
          next_cursor: '',
        }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      }
      return new Response(JSON.stringify({
        ID: '00000000-0000-0000-0000-000000000002',
        Kind: 'EDITORIAL',
        Category: 'FUELS',
        Title: 'Título de teste',
        Excerpt: 'Resumo de teste',
        BodyText: 'Corpo de teste completo',
        PublicationState: 'PUBLISHED',
        Visibility: 'VISIBLE',
        Revision: 2,
        SourceID: '00000000-0000-0000-0000-000000000001',
        SourceAttribution: { Name: 'Abastevo Editorial' },
        LocalCreatedAt: '2026-11-05T12:00:00Z',
        LocalUpdatedAt: '2026-11-05T12:30:00Z',
        FirstPublishedAt: '2026-11-05T12:30:00Z',
      }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }
    return new Response(JSON.stringify({ error: { code: 'admin.not-found', message: 'not found' } }), {
      status: 404,
      headers: { 'Content-Type': 'application/json' },
    });
  };

  const client = new api.AdminApi(fakeFetch);
  await client.login('test-key');
  assert.equal(client.hasSession(), true);

  // 1. List
  const list = await client.listForumPosts('draft', 'FUELS', 'c1', 10);
  assert.equal(list.items.length, 1);
  const lastCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(lastCall.method, 'GET');
  assert.ok(lastCall.url.includes('publication_state=DRAFT'));
  assert.ok(lastCall.url.includes('category=FUELS'));
  assert.ok(lastCall.url.includes('cursor=c1'));
  assert.ok(lastCall.url.includes('limit=10'));

  // 2. Detail
  const detail = await client.getForumPost('00000000-0000-0000-0000-000000000002');
  assert.equal(detail.body_text, 'Corpo de teste completo');
  assert.equal(detail.source_name, 'Abastevo Editorial');
  assert.equal(list.items[0].title, 'Título de teste');

  // 3. Create
  await client.createForumPost({
    category: 'FUELS',
    title: 'Novo Post',
    excerpt: 'Resumo',
    bodyText: 'Texto',
    reason: 'Criando post editorial para teste',
  });
  const createCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(createCall.method, 'POST');
  assert.equal(createCall.url, '/v1/admin/forum/posts');
  assert.equal(createCall.headers['X-Admin-CSRF'], 'test-csrf-token');
  assert.ok(createCall.headers['Idempotency-Key'] !== undefined);
  const createPayload = JSON.parse(createCall.body);
  assert.equal(createPayload.title, 'Novo Post');
  // The server refuses a post without its kind.
  assert.equal(createPayload.kind, 'EDITORIAL');
  assert.equal(createPayload.source_id, '00000000-0000-0000-0000-000000000001');

  // 4. Edit
  await client.editForumPost(detail, {
    category: 'ELECTRIC',
    title: 'Post Editado',
    excerpt: 'Resumo Editado',
    bodyText: 'Texto Editado',
    landingRoute: '',
    reason: 'Atualizando post editorial com correções',
  });
  const editCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(editCall.method, 'POST');
  assert.equal(editCall.url, '/v1/admin/forum/posts/00000000-0000-0000-0000-000000000002/edit');
  const editPayload = JSON.parse(editCall.body);
  assert.equal(editPayload.expected_revision, 2);
  assert.equal(editPayload.category, 'ELECTRIC');

  // 5. Publish
  await client.publishForumPost('00000000-0000-0000-0000-000000000002', 2, 'Publicando post aprovado');
  const pubCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(pubCall.method, 'POST');
  assert.equal(pubCall.url, '/v1/admin/forum/posts/00000000-0000-0000-0000-000000000002/publish');
  const pubPayload = JSON.parse(pubCall.body);
  assert.equal(pubPayload.expected_revision, 2);

  // 6. Visibility (hide / unhide)
  await client.setForumPostVisibility('00000000-0000-0000-0000-000000000002', true, 3, 'Ocultando post por moderacao');
  const hideCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(hideCall.url, '/v1/admin/forum/posts/00000000-0000-0000-0000-000000000002/hide');

  await client.setForumPostVisibility('00000000-0000-0000-0000-000000000002', false, 4, 'Reexibindo post moderado');
  const unhideCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(unhideCall.url, '/v1/admin/forum/posts/00000000-0000-0000-0000-000000000002/unhide');

  // 7. Reject candidate post
  const rejected = await client.rejectForumPost('00000000-0000-0000-0000-000000000002', 2, 'Rejeitando post por direitos');
  assert.equal(rejected.publication_state, 'REJECTED');
  const rejectCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(rejectCall.method, 'POST');
  assert.equal(rejectCall.url, '/v1/admin/forum/posts/00000000-0000-0000-0000-000000000002/reject');
  const rejectPayload = JSON.parse(rejectCall.body);
  assert.equal(rejectPayload.expected_revision, 2);

  // 8. List sources
  const sources = await client.listForumSources();
  assert.equal(sources.length, 1);
  assert.equal(sources[0].code, 'abastevo');
  assert.equal(sources[0].rights_status, 'APPROVED');
  const srcCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(srcCall.method, 'GET');
  assert.equal(srcCall.url, '/v1/admin/forum/sources');
});

test('forum api client: comment review queue and decisions', async () => {
  const { api } = await loadModules();

  const comment = {
    id: '00000000-0000-0000-0000-0000000000c1',
    post_id: '00000000-0000-0000-0000-000000000002',
    public_alias: 'Motorista',
    body_text: 'Comentário aguardando revisão',
    revision: 3,
    publication_state: 'PENDING_REVIEW',
    visibility: 'VISIBLE',
    created_at: '2026-11-08T12:00:00Z',
    updated_at: '2026-11-08T12:00:00Z',
  };
  const recordedCalls = [];
  const fakeFetch = async (input, init) => {
    recordedCalls.push({ url: input, method: init.method, body: init.body });
    if (input === '/v1/admin/session') {
      return new Response(JSON.stringify({ csrf_token: 'test-csrf-token', expires_at: '2026-11-06T00:00:00Z' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (input.startsWith('/v1/admin/forum/comments?')) {
      return new Response(JSON.stringify({ items: [comment], next_cursor: null }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    if (input.startsWith('/v1/admin/forum/posts')) {
      return new Response(JSON.stringify({ items: [], next_cursor: null }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    const published = input.endsWith('/publish');
    return new Response(JSON.stringify({
      ...comment,
      revision: 4,
      publication_state: published ? 'PUBLISHED' : 'REJECTED',
      visibility: published ? 'VISIBLE' : 'HIDDEN',
    }), { status: 200, headers: { 'Content-Type': 'application/json' } });
  };

  const client = new api.AdminApi(fakeFetch);
  await client.login('test-key');

  // A null cursor from the backend means "no more pages", never "null".
  const posts = await client.listForumPosts('pending_review');
  assert.equal(posts.next_cursor, '');
  assert.ok(recordedCalls[recordedCalls.length - 1].url.includes('publication_state=PENDING_REVIEW'));

  const page = await client.listPendingForumComments('cur-1', 5);
  assert.equal(page.items.length, 1);
  assert.equal(page.next_cursor, '');
  const listCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(listCall.method, 'GET');
  assert.ok(listCall.url.includes('cursor=cur-1'));
  assert.ok(listCall.url.includes('limit=5'));

  const approved = await client.reviewForumComment(comment.id, true, 3, 'Comentário dentro das regras');
  assert.equal(approved.publication_state, 'PUBLISHED');
  const approveCall = recordedCalls[recordedCalls.length - 1];
  assert.equal(approveCall.method, 'POST');
  assert.equal(approveCall.url, `/v1/admin/forum/comments/${comment.id}/publish`);
  assert.deepEqual(JSON.parse(approveCall.body), { expected_revision: 3, reason: 'Comentário dentro das regras' });

  const rejected = await client.reviewForumComment(comment.id, false, 3, 'Comentário fora das regras');
  assert.equal(rejected.publication_state, 'REJECTED');
  assert.equal(recordedCalls[recordedCalls.length - 1].url, `/v1/admin/forum/comments/${comment.id}/reject`);
});

test('forum error mapping', async () => {
  const { api } = await loadModules();
  assert.equal(
    api.errorMessage(new api.ApiError(404, 'forum.not-found', 'not found')),
    'Publicação do fórum não encontrada.',
  );
  assert.equal(
    api.errorMessage(new api.ApiError(409, 'forum.revision-conflict', 'conflict')),
    'A publicação foi alterada por outro usuário. Recarregue os dados antes de salvar.',
  );
  assert.equal(
    api.errorMessage(new api.ApiError(400, 'forum.missing-rights', 'missing rights')),
    'A fonte selecionada não possui direitos de publicação aprovados.',
  );
  assert.equal(
    api.errorMessage(new api.ApiError(400, 'forum.invalid', 'invalid')),
    'Dados da publicação inválidos. Revise os campos.',
  );
  assert.equal(
    api.errorMessage(new api.ApiError(404, 'forum.disabled', 'disabled')),
    'O módulo de fórum está desativado nesta instância.',
  );
  assert.equal(
    api.errorMessage(new api.ApiError(503, 'forum.unavailable', 'unavailable')),
    'Serviço de fórum indisponível. Tente mais tarde.',
  );
});

test('forum validators and api client handle landing_route', async () => {
  const { validators: v, api } = await loadModules();
  assert.equal(v.FORUM_LANDING_ROUTE_MAX, 120);
  assert.equal(v.forumLandingRouteError(''), null);
  assert.equal(v.forumLandingRouteError('   '), null);
  assert.equal(v.forumLandingRouteError('/guias/etanol-ou-gasolina/'), null);
  assert.equal(v.forumLandingRouteError(' /ferramentas/etanol-ou-gasolina/ '), null);
  assert.ok(v.forumLandingRouteError('/guias/etanol-ou-gasolina') !== null);
  assert.ok(v.forumLandingRouteError('https://abastevo.com.br/guias/etanol-ou-gasolina/') !== null);
  assert.ok(v.forumLandingRouteError('/en/guides/ethanol-vs-gasoline/') !== null);
  assert.ok(v.forumLandingRouteError('/guias/ETANOL/') !== null);
  assert.ok(v.forumLandingRouteError(`/guias/${'a'.repeat(115)}/`) !== null);

  const recorded = [];
  const samplePost = {
    ID: '22222222-2222-4222-8222-222222222222',
    Kind: 'EDITORIAL',
    Category: 'FUELS',
    Title: 'Rendimento do etanol no uso real',
    Excerpt: 'Resumo',
    BodyText: 'Texto',
    PublicationState: 'DRAFT',
    Visibility: 'VISIBLE',
    Revision: 1,
    LocalCreatedAt: '2026-11-18T12:00:00Z',
    LocalUpdatedAt: '2026-11-18T12:00:00Z',
    FirstPublishedAt: null,
    SourceID: '11111111-1111-4111-8111-111111111111',
    SourceAttribution: { Name: 'Redação Abastevo' },
    landing_route: '/guias/etanol-ou-gasolina/',
    CommentsEnabled: false,
    Correction: null,
    FuelProduct: 'GASOLINE_REGULAR',
    Region: { UF: 'SP', MunicipalityIBGE: null },
    StationID: null,
  };
  const fakeFetch = async (input, init) => {
    recorded.push({ url: input, method: init.method, body: init.body });
    if (input === '/v1/admin/session') {
      return new Response(JSON.stringify({ csrf_token: 'csrf', expires_at: '2026-11-18T13:00:00Z' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    }
    return new Response(JSON.stringify(samplePost), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  };
  const client = new api.AdminApi(fakeFetch);
  await client.login('test-key');

  await client.createForumPost({
    category: 'FUELS',
    title: 'Rendimento do etanol no uso real',
    excerpt: 'Resumo',
    bodyText: 'Texto',
    landingRoute: '/guias/etanol-ou-gasolina/',
    reason: 'criando artigo editorial com landing_route',
  });
  const createBody = JSON.parse(recorded[recorded.length - 1].body);
  assert.equal(createBody.landing_route, '/guias/etanol-ou-gasolina/');

  await client.editForumPost(await client.getForumPost(samplePost.ID), {
    category: 'FUELS',
    title: 'Rendimento do etanol no uso real',
    excerpt: 'Resumo',
    bodyText: 'Texto',
    landingRoute: '',
    reason: 'removendo vínculo com guia da landing',
  });
  const editBody = JSON.parse(recorded[recorded.length - 1].body);
  assert.equal(editBody.landing_route, null);
  // An edit replaces the post: what the panel does not show goes back as it came.
  assert.equal(editBody.comments_enabled, false);
  assert.equal(editBody.region_uf, 'SP');
  assert.equal(editBody.fuel_product, 'GASOLINE_REGULAR');
});

test('each choice of a post opens its tab, also with one already open', async (t) => {
  const app = compileApp(root);
  t.after(() => app.cleanup());
  const post = (n) => ({
    ID: `00000000-0000-4000-8000-00000000000${n}`, Kind: 'EDITORIAL', Category: 'FUELS', Title: `Post ${n}`, Excerpt: '', BodyText: 'Texto.', Source: null, SourceAttribution: { Name: 'Equipe Abastevo' },
    FirstPublishedAt: null, LocalCreatedAt: '2026-12-23T12:00:00Z', LocalUpdatedAt: '2026-12-23T12:00:00Z', PublicationState: 'DRAFT', Visibility: 'VISIBLE', Revision: 1, CommentsEnabled: true,
    Correction: null, Region: null, FuelProduct: null, StationID: null, landing_route: '',
  });
  const posts = [post(1), post(2)];
  const page = await app.mount({
    fetchHandler(input) {
      if (input === '/v1/admin/session') return jsonResponse(200, { csrf_token: 'fixture', key_fingerprint: 'fixture', expires_at: '2099-12-21T20:00:00Z' });
      const one = posts.find(({ ID }) => input.endsWith(`/posts/${ID}`));
      return jsonResponse(200, one ?? { items: input.includes('/forum/posts') ? posts : [], next_cursor: null });
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/forum/');
  await settle();
  const opened = openings(page.byId('forum-detail-card'));
  const rows = page.byId('forum-posts').children;
  assert.equal(rows.length, 2);
  for (const [at, row] of [...rows].entries()) {
    const before = opened();
    row.querySelector('button').click();
    await settle();
    assert.equal(page.byId('forum-detail-id').textContent, posts[at].ID);
    assert.ok(opened() > before);
  }
});

const OWNER = { owner: true };
const REASON = 'Motivo escrito para a auditoria';
const refusal = (status, code) => jsonResponse(status, { error: { code, message: 'x' } });
const draft = (n, more = {}) => ({
  ID: `00000000-0000-4000-8000-00000000000${n}`, Kind: 'EDITORIAL', Category: 'FUELS', Title: `Post ${n}`, Excerpt: '', BodyText: `Texto ${n}.`, Source: null, SourceAttribution: { Name: 'Equipe Abastevo' },
  FirstPublishedAt: null, LocalCreatedAt: '2026-12-23T12:00:00Z', LocalUpdatedAt: '2026-12-23T12:00:00Z', PublicationState: 'DRAFT', Visibility: 'VISIBLE', Revision: 1, CommentsEnabled: true,
  Correction: null, Region: null, FuelProduct: null, StationID: null, landing_route: '', ...more,
});
const comment = {
  id: '00000000-0000-4000-8000-0000000000c1', post_id: draft(1).ID, public_alias: 'Motorista', body_text: 'Um comentário.', revision: 3,
  publication_state: 'PENDING_REVIEW', visibility: 'VISIBLE', created_at: '2026-12-23T12:00:00Z', updated_at: '2026-12-23T12:00:00Z',
};

// The forum page of a person. `answer` may take over any call: it gives a
// response, a promise of one, or nothing. Posts are kept as a server would.
async function forumPage(t, { who = OWNER, answer = () => undefined } = {}) {
  const app = compileApp(root);
  t.after(() => app.cleanup());
  const posts = [draft(1), draft(2)];
  const sent = [];
  const person = { ...who };
  let logins = 0;
  const page = await app.mount({
    fetchHandler(input, init) {
      const method = init.method ?? 'GET';
      const path = input.split('?')[0].replace('/v1/admin/forum/', '');
      const body = init.body === undefined ? undefined : JSON.parse(init.body);
      if (method === 'POST' && path !== '/v1/admin/session') sent.push({ path, body, key: init.headers['Idempotency-Key'] });
      const given = answer(`${method} ${path}`, input);
      if (given !== undefined) return given;
      if (path === '/v1/admin/session') {
        if (method === 'DELETE') return new Response(null, { status: 204 });
        return jsonResponse(200, method === 'POST' ? { csrf_token: `csrf-${logins += 1}`, expires_at: '2099-12-21T20:00:00Z' } : { key_fingerprint: 'fixture', expires_at: '2099-12-21T20:00:00Z', ...person });
      }
      if (method === 'GET' && path === 'posts') return jsonResponse(200, { items: posts, next_cursor: null });
      if (method === 'GET' && path === 'comments') return jsonResponse(200, { items: [comment], next_cursor: null });
      if (method === 'POST' && path === 'posts') {
        posts.push(draft(posts.length + 1, { Title: body.title, BodyText: body.body_text }));
        return jsonResponse(201, posts.at(-1));
      }
      const at = posts.findIndex(({ ID }) => path.includes(ID));
      if (at >= 0) {
        const changed = {
          edit: () => ({ Title: body.title, BodyText: body.body_text, Excerpt: body.excerpt, Category: body.category }),
          publish: () => ({ PublicationState: 'PUBLISHED' }), reject: () => ({ PublicationState: 'REJECTED' }), hide: () => ({ Visibility: 'HIDDEN' }), unhide: () => ({ Visibility: 'VISIBLE' }),
        }[path.split('/')[2]];
        if (changed !== undefined) posts[at] = { ...posts[at], ...changed(), Revision: posts[at].Revision + 1 };
        return jsonResponse(200, posts[at]);
      }
      return jsonResponse(200, { items: [], next_cursor: null });
    },
  });
  const field = (name) => page.byId(`forum-${name}`);
  const text = (name) => field(name).textContent;
  const submit = async (form) => {
    field(`${form}-form`).dispatch('submit');
    await settle();
  };
  const write = (form, values) => { for (const [name, value] of Object.entries(values)) field(`${form}-${name}`).value = value; };
  const signIn = async (as = {}) => {
    Object.assign(person, as);
    page.byId('admin-key').value = 'fixture-login';
    page.byId('login-form').dispatch('submit');
    await settle();
  };
  const go = async (to) => {
    page.window.popTo(to);
    await settle();
  };
  const row = (n) => field('posts').children[n - 1].querySelector('button');
  const open = async (n) => {
    row(n).click();
    await settle();
  };
  await signIn();
  await go('/admin/forum/');
  return { page, posts, sent, field, text, submit, write, signIn, go, row, open };
}
const NEW = { 'title-input': 'Novo post', 'body-input': 'Texto novo.', reason: REASON };

// BO-112.
test('two submits of a draft send it once, and the page says what happens', async (t) => {
  let release;
  const { sent, field, text, submit, write } = await forumPage(t, {
    answer: (call) => (call === 'POST posts' ? new Promise((resolve) => { release = () => resolve(jsonResponse(201, draft(3))); }) : undefined),
  });
  write('create', NEW);
  await submit('create');
  await submit('create');
  assert.equal(sent.length, 1);
  assert.equal(text('create-status'), 'Enviando…');
  assert.equal(field('create-btn').disabled, true);
  release();
  await settle();
  assert.equal(text('create-status'), 'Rascunho criado: "Post 3".');
  assert.equal(field('create-btn').disabled, false);
  assert.equal(field('create-title-input').value, '');
  assert.equal(text('detail-id'), draft(3).ID);
});

test('each command of the forum repeats its operation after a lost answer, and changed content is a new one', async (t) => {
  let lost = false;
  const { page, sent, text, submit, write, open } = await forumPage(t, {
    answer: (call) => { if (lost && call.startsWith('POST ')) throw new TypeError('network'); },
  });
  const twice = (send, change, error) => repeatsOperation({ sent, lose: (on) => { lost = on; }, send, change, error: () => text(error) });
  write('create', NEW);
  await twice(() => submit('create'), () => write('create', { 'body-input': 'Outro texto.' }), 'create-error');
  await open(1);
  write('edit', { reason: REASON });
  await twice(() => submit('edit'), () => write('edit', { 'title-input': 'Outro título' }), 'edit-error');
  for (const [name, n] of [['publish', 1], ['reject', 2], ['visibility', 2]]) {
    await open(n);
    write(name, { reason: REASON });
    await twice(() => submit(name), () => write(name, { reason: `${REASON}, de novo` }), 'detail-error');
  }
  const approve = page.byId('forum-comments').querySelector('form');
  const reason = approve.querySelector('input');
  reason.value = REASON;
  await twice(async () => { approve.dispatch('submit'); await settle(); }, () => { reason.value = 'Outro motivo escrito'; }, 'comments-error');
  assert.equal(text('comments-status'), 'Comentário aprovado.');
});

test('a comment read again while another decision is on its way rests too', async (t) => {
  let release;
  const { field, go } = await forumPage(t, { answer: (call) => (call.startsWith('POST comments/') ? new Promise((resolve) => { release = () => resolve(jsonResponse(200, comment)); }) : undefined) });
  const presses = () => field('comments').querySelectorAll('button').map((press) => press.disabled);
  const approve = field('comments').querySelector('form');
  approve.querySelector('input').value = REASON;
  approve.dispatch('submit');
  await go('/admin/accounts/');
  await go('/admin/forum/');
  assert.deepEqual(presses(), [true, true]);
  release();
  await settle();
  assert.deepEqual(presses(), [false, false]);
});

// BO-113.
const denied = () => refusal(401, 'admin.denied');
test('the open post and its typed text wait for the same person after an ended session', async (t) => {
  let ended = false;
  const { page, sent, field, text, submit, write, signIn, open } = await forumPage(t, { answer: (call) => (ended && !call.endsWith('/v1/admin/session') ? denied() : undefined) });
  await open(1);
  write('edit', { 'body-input': 'Texto digitado agora.', reason: REASON });
  write('create', { 'title-input': 'Rascunho por enviar' });
  ended = true;
  await submit('filter');
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.equal(field('posts').children.length, 0, 'the records leave the page');
  ended = false;
  await signIn();
  assert.equal(page.window.location.pathname, '/admin/forum/');
  assert.equal(field('detail-card').hidden, false);
  assert.equal(field('create-title-input').value, 'Rascunho por enviar');
  await submit('edit');
  assert.deepEqual(sent.map(({ path, body }) => [path, body.body_text, body.expected_revision]), [[`posts/${draft(1).ID}/edit`, 'Texto digitado agora.', 1]]);
  assert.equal(text('edit-status'), 'Edição salva: "Post 1".');
});

test('nothing of the earlier person is there for the next one, nor after "Sair"', async (t) => {
  let ended = false;
  const { page, sent, field, text, submit, write, signIn, go, open } = await forumPage(t, {
    answer: (call, input) => (ended && !call.endsWith('/v1/admin/session') ? denied() : {
      'GET /v1/admin/audit': () => jsonResponse(200, { items: [{ id: 1, at: '2026-12-23T12:00:00Z', action: 'admin.login', target_id: 'x', reason: 'r', client_ip_hash: 'h' }], next_cursor: 'more' }),
      'GET /v1/admin/contributor-claims': () => jsonResponse(200, { items: [{ claim_id: 'c1', github_login: 'octocat', state: 'PENDING', proof_status: 'VERIFIED' }], next_cursor: 'more' }),
      'GET /v1/admin/github/contributors': () => jsonResponse(200, { repo: 'o/r', fetched_at: '2026-12-23T12:00:00Z', stale: true, contributors: [{ login: 'octocat' }] }),
      'GET /v1/admin/usage': () => jsonResponse(200, { time_zone: '', active_paid_accounts: 4, days: [{ day: '2026-12-18', price_reads: 1, premium_status_checks: 1, premium_catalog_reads: 1, purchase_verifications: 1, accounts_created: 1 }] }),
      'GET /v1/admin/sources': () => jsonResponse(200, { items: [{ source: 'anp-survey', state: 'HEALTHY', reason: '', since: null, data_on: null, failed_days: 0, hand_made: false, checked_at: '2026-12-25T11:00:00Z' }] }),
      'GET sources': () => jsonResponse(200, { items: [{ code: 'abastevo', name: 'Abastevo', rights_status: 'APPROVED', publication_enabled: true }] }),
    }[call]?.(input)),
  });
  const lists = ['forum-posts', 'forum-comments', 'forum-sources-list', 'audit-list', 'claims-list', 'snapshot-list', 'usage-rows', 'sources-rows'];
  const typed = {
    'forum-create-title-input': '', 'forum-create-body-input': '', 'forum-create-reason': '', 'forum-edit-body-input': '', 'forum-publish-reason': '', 'forum-filter-status': 'all', 'forum-filter-category': '',
    'link-account': '', 'link-login': '', 'link-reason': '', 'visibility-account': '', 'visibility-reason': '', 'claims-state': '', 'audit-action': '', 'audit-target': '', 'usage-days': '30',
  };
  const rows = () => lists.map((id) => page.byId(id).children.length);
  const visit = async () => {
    for (const area of ['usage', 'sources', 'audit', 'contributors', 'forum']) {
      const before = page.byId(`view-${area}`);
      await go(`/admin/${area}/`);
      assert.equal(before.hidden, false);
    }
  };
  for (const leave of ['Sair', 'another person']) {
    await visit();
    assert.deepEqual(rows(), [2, 1, 1, 0, 0, 0, 0, 0], 'each page empties when it is left');
    await open(1);
    for (const id of Object.keys(typed)) page.byId(id).value = id === 'usage-days' ? '90' : 'PUBLISHED';
    page.byId('link-override').checked = true;
    ended = leave !== 'Sair';
    if (ended) await submit('filter');
    else page.byId('logout-button').click();
    await settle();
    assert.equal(page.window.location.pathname, '/admin/login/');
    if (ended) assert.equal(field('edit-body-input').value, 'PUBLISHED', 'kept until it is known who comes');
    ended = false;
    await signIn(leave === 'Sair' ? {} : { owner: false, key_fingerprint: 'other', member_name: 'Ana', permissions: ['audit.read'] });
    await go('/admin/audit/');
    assert.deepEqual(rows(), [0, 0, 0, 1, 0, 0, 0, 0], leave);
    assert.deepEqual(Object.fromEntries(Object.keys(typed).map((id) => [id, page.byId(id).value])), typed, leave);
    assert.equal(page.byId('link-override').checked, false);
    assert.equal(field('detail-card').hidden, true);
    for (const id of ['snapshot-repo', 'usage-paid']) assert.equal(page.byId(id).textContent, '—');
    for (const id of ['forum-more', 'claims-more', 'snapshot-stale']) assert.equal(page.byId(id).hidden, true, id);
    assert.equal(page.calls.findLast(({ input }) => input.startsWith('/v1/admin/audit')).input, '/v1/admin/audit', 'without the earlier filter');
    for (const form of ['edit', 'publish']) {
      write(form, { reason: REASON });
      await submit(form);
    }
    assert.deepEqual([text('edit-error'), text('detail-error')], ['Abra a publicação de novo.', 'Abra a publicação de novo.']);
    assert.equal(sent.length, 0);
    page.byId('logout-button').click();
    await settle();
    await signIn({ owner: true, key_fingerprint: 'fixture', member_name: '' });
  }
});

test('an answer that arrives after "Sair" writes nothing on the pages', async (t) => {
  const held = [];
  let hold = false;
  const { page, field, text, submit, write, signIn, go, row } = await forumPage(t, {
    answer: (call) => (hold && !call.endsWith('/v1/admin/session') ? new Promise((resolve) => { held.push([call, resolve]); }) : undefined),
  });
  write('create', NEW);
  hold = true;
  row(1).click();
  await submit('create');
  for (const area of ['forum', 'usage', 'sources', 'contributors', 'audit']) await go(`/admin/${area}/`);
  page.byId('logout-button').click();
  await settle();
  hold = false;
  await signIn({ key_fingerprint: 'other', member_name: 'Ana', owner: true });
  const calls = page.calls.length;
  for (const [call, resolve] of held) {
    resolve(jsonResponse(200, {
      'POST posts': draft(3), [`GET posts/${draft(1).ID}`]: draft(1), 'GET posts': { items: [draft(1)], next_cursor: 'x' }, 'GET comments': { items: [comment], next_cursor: 'x' },
      'GET /v1/admin/usage': { days: [{ day: '2026-12-18' }], active_paid_accounts: 1 }, 'GET /v1/admin/github/contributors': { repo: 'o/r', contributors: [{ login: 'x' }] },
    }[call] ?? { items: [{ id: 1, source: 'x', name: 'x', reason: 'x', action: 'x', client_ip_hash: '' }], next_cursor: 'x' }));
  }
  await settle();
  assert.ok(held.length >= 8, held.map(([call]) => call).join());
  assert.equal(page.calls.length, calls, 'a late answer asks for nothing more');
  for (const id of ['forum-posts', 'forum-comments', 'forum-sources-list', 'audit-list', 'claims-list', 'snapshot-list', 'usage-rows', 'sources-rows']) assert.equal(page.byId(id).children.length, 0, id);
  assert.equal(field('detail-card').hidden, true);
  assert.deepEqual([text('create-status'), text('create-error'), field('create-btn').disabled], ['', '', false]);
});

// BO-114.
test('a text that was not saved stops the publication and stays', async (t) => {
  const { page, sent, field, text, submit, write, open } = await forumPage(t);
  await open(1);
  write('edit', { 'body-input': 'Texto digitado agora.' });
  write('publish', { reason: REASON });
  await submit('publish');
  assert.equal(sent.length, 0);
  assert.equal(text('detail-error'), 'Salve ou desfaça as alterações do texto antes de publicar.');
  assert.equal(field('edit-body-input').value, 'Texto digitado agora.');
  write('edit', { reason: REASON });
  await submit('edit');
  await submit('publish');
  assert.deepEqual(sent.map(({ path, body }) => [path.split('/')[2], body.expected_revision]), [['edit', 1], ['publish', 2]]);
  assert.equal(text('detail-status'), 'Publicado: "Post 1".');
  assert.equal(page.byId('forum-publish-btn').disabled, true);
});

test('a text that the browser wrote in another way was not edited', async (t) => {
  const { posts, sent, field, submit, write, open } = await forumPage(t);
  // As a browser does with the line ends of a text area.
  let value = '';
  Object.defineProperty(field('edit-body-input'), 'value', { get: () => value, set: (text) => { value = text.replace(/\r\n?/g, '\n'); } });
  posts[0].BodyText = 'Primeira linha.\r\nSegunda.';
  await open(1);
  write('publish', { reason: REASON });
  await submit('publish');
  assert.deepEqual(sent.map(({ path }) => path.split('/')[2]), ['publish']);
});

test('hiding and rejecting run with a text that was not saved, and leave it', async (t) => {
  const { sent, field, text, submit, write, open } = await forumPage(t);
  await open(1);
  write('edit', { 'body-input': 'Texto digitado agora.', reason: REASON });
  write('visibility', { reason: REASON });
  await submit('visibility');
  assert.deepEqual([text('detail-visibility'), text('detail-revision'), field('visibility-btn').textContent, field('visibility-reason').value], ['Oculto', '2', 'Exibir', '']);
  write('reject', { reason: REASON });
  await submit('reject');
  assert.deepEqual([text('detail-state'), text('detail-revision')], ['Rejeitado', '3']);
  assert.deepEqual([field('edit-body-input').value, field('edit-reason').value], ['Texto digitado agora.', REASON]);
  await submit('edit');
  assert.deepEqual(sent.map(({ path, body }) => [path.split('/')[2], body.expected_revision]), [['hide', 1], ['reject', 2], ['edit', 3]]);
  assert.equal(sent[2].body.body_text, 'Texto digitado agora.');
  // Saved now: nothing to ask about.
  assert.equal(field('edit-reason').value, '');
});

test('what is typed while the edition is saved is not lost', async (t) => {
  let release;
  const { posts, sent, field, text, submit, write, open } = await forumPage(t, {
    answer: (call) => (call.endsWith('/edit') && release === undefined ? new Promise((resolve) => { release = resolve; }) : undefined),
  });
  await open(1);
  write('edit', { 'body-input': 'Primeira parte.', reason: REASON });
  await submit('edit');
  write('edit', { 'body-input': 'Primeira parte. Segunda.' });
  posts[0] = { ...posts[0], BodyText: 'Primeira parte.', Revision: 2 };
  release(jsonResponse(200, posts[0]));
  await settle();
  assert.equal(text('edit-status'), 'Edição salva: "Post 1".');
  assert.equal(field('edit-body-input').value, 'Primeira parte. Segunda.');
  write('publish', { reason: REASON });
  await submit('publish');
  assert.match(text('detail-error'), /^Salve ou desfaça/);
  write('edit', { reason: REASON });
  await submit('edit');
  assert.deepEqual(sent.map(({ body }) => [body.body_text, body.expected_revision]), [['Primeira parte.', 1], ['Primeira parte. Segunda.', 2]]);
});

test('another post, or a new draft, asks before it discards a text', async (t) => {
  const { page, sent, field, text, submit, write, open } = await forumPage(t);
  const asked = [];
  let yes = false;
  page.window.confirm = (question) => { asked.push(question); return yes; };
  await open(1);
  await open(2);
  assert.deepEqual(asked, [], 'nothing was typed');
  write('edit', { 'title-input': 'Outro título' });
  write('create', NEW);
  await open(1);
  await submit('create');
  assert.equal(asked.length, 2);
  assert.match(asked[0], /não foram salvas/);
  assert.deepEqual([text('detail-id'), field('edit-title-input').value, field('create-title-input').value, sent.length], [draft(2).ID, 'Outro título', 'Novo post', 0]);
  yes = true;
  await submit('create');
  assert.equal(text('detail-id'), draft(3).ID);
  write('edit', { 'title-input': 'Outro título' });
  await open(1);
  assert.deepEqual([asked.length, text('detail-id'), field('edit-title-input').value], [4, draft(1).ID, 'Post 1']);
});

test('a late answer never swaps the post that is open', async (t) => {
  const held = [];
  let hold = '';
  const { page, field, text, submit, write, row, open } = await forumPage(t, {
    answer: (call) => (hold !== '' && call.startsWith(hold) ? new Promise((resolve) => { held.push(resolve); }) : undefined),
  });
  const late = async (post) => {
    held.shift()(jsonResponse(200, post));
    await settle();
  };
  // Reading: the last click wins, whatever answers last.
  hold = `GET posts/${draft(1).ID}`;
  await open(1);
  await open(2);
  await late(draft(1));
  assert.equal(text('detail-id'), draft(2).ID);
  // Typed while another post was on its way: it asks.
  let yes = false;
  page.window.confirm = () => yes;
  await open(1);
  write('edit', { 'title-input': 'Outro título' });
  await late(draft(1));
  assert.deepEqual([text('detail-id'), field('edit-title-input').value], [draft(2).ID, 'Outro título']);
  yes = true;
  await open(2);
  // Commands: the answer belongs to its own post.
  for (const [form, call] of [['visibility', 'hide'], ['edit', 'edit']]) {
    hold = `POST posts/${draft(2).ID}/${call}`;
    write(form, { reason: REASON });
    await submit(form);
    await open(1);
    await late(draft(2, { Revision: 2 }));
    assert.deepEqual([text('detail-id'), text('detail-revision'), field(`${form}-btn`).disabled], [draft(1).ID, '1', false]);
    assert.match(text('detail-status'), /^(Oculto|Edição salva): "Post 2"\.$/);
    await open(2);
    write(form, { reason: REASON });
    await submit(form);
    await open(1);
    held.shift()(refusal(409, 'forum.revision-conflict'));
    await settle();
    assert.match(text('detail-error'), /^"Post 2", envio não confirmado: A publicação foi alterada por outro usuário/);
    assert.equal(text('edit-error'), '');
    await open(2);
  }
  // A draft that was created after another post was opened waits in the list.
  hold = 'POST posts';
  write('create', NEW);
  await submit('create');
  await open(1);
  write('create', { 'body-input': 'Outro texto.' });
  await late(draft(3));
  assert.equal(field('create-body-input').value, 'Outro texto.', 'typed after it was sent');
  assert.equal(text('detail-id'), draft(1).ID);
  assert.equal(text('create-status'), 'Rascunho criado: "Post 3".');
  // An answer read before a decision never brings the earlier revision back.
  hold = `GET posts/${draft(1).ID}`;
  row(1).click();
  hold = '';
  write('visibility', { reason: REASON });
  await submit('visibility');
  await late(draft(1));
  assert.deepEqual([text('detail-revision'), text('detail-visibility')], ['2', 'Oculto']);
});

test('the post opened again while its text was being saved shows the saved one', async (t) => {
  let release;
  const { field, text, submit, write, open } = await forumPage(t, { answer: (call) => (call.endsWith('/edit') ? new Promise((resolve) => { release = resolve; }) : undefined) });
  await open(1);
  write('edit', { 'title-input': 'Outro título', reason: REASON });
  await submit('edit');
  await open(1);
  assert.equal(field('edit-title-input').value, 'Post 1');
  release(jsonResponse(200, draft(1, { Title: 'Outro título', Revision: 2 })));
  await settle();
  assert.deepEqual([field('edit-title-input').value, text('detail-revision')], ['Outro título', '2']);
});

test('what a decision says is beside its buttons, below the facts', () => {
  const shell = fs.readFileSync(new URL('../static/app/index.html', import.meta.url), 'utf8');
  const places = ['forum-detail-published', 'forum-visibility-form', 'forum-detail-status', 'forum-detail-error', 'forum-edit-form'].map((id) => shell.indexOf(`id="${id}"`));
  assert.deepEqual(places, [...places].sort((a, b) => a - b));
});

// B-BR-FOR-08: a comment is read with what it is about.
test('a comment under review shows its post and what it answers', async (t) => {
  const items = [
    { ...comment, id: 'c1', post_title: 'Rende mais <b>na estrada</b>?', parent_id: 'p1', parent_text: 'Sim, rende bem mais.' },
    { ...comment, id: 'c2', post_title: 'Outro', parent_id: 'p2', parent_text: '' },
    { ...comment, id: 'c3', post_title: 'Outro' },
    // An earlier server sends only the IDs.
    { ...comment, id: 'c4', parent_id: 'p4' },
  ];
  const { field } = await forumPage(t, { answer: (call) => (call === 'GET comments' ? jsonResponse(200, { items, next_cursor: null }) : undefined) });
  const told = field('comments').children.map((row) => row.querySelectorAll('p').map((line) => line.textContent));
  assert.deepEqual(told, [
    ['Em: Rende mais <b>na estrada</b>?', 'Resposta a: Sim, rende bem mais.', 'Um comentário.'],
    ['Em: Outro', 'Resposta a: Comentário removido', 'Um comentário.'],
    ['Em: Outro', 'Um comentário.'],
    [`Em: post ${comment.post_id}`, 'Resposta a: p4', 'Um comentário.'],
  ]);
});
