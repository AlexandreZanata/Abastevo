import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const route = '/admin/modules/';
const URL_HEALTH = '/v1/admin/module-health';
const OWNER = { owner: true, member_name: '', permissions: [] };
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const ago = (minutes) => new Date(Date.now() - minutes * 60e3).toISOString();
const local = (iso) => new Date(iso).toLocaleString('pt-BR');
const signal = (name, more = {}) => ({ signal: name, level: 'HEALTHY', look: 'HEALTHY', detail: '', looked_at: ago(2), ...more });
const module = (name, label, signals = [], more = {}) => ({
  module: name, label, declared: true, answered: 0, failed: 0, refused: 0, slow: 0, signals,
  level: signals.some((one) => one.level === 'BROKEN') ? 'BROKEN' : signals.some((one) => one.level === 'DEGRADED') ? 'DEGRADED' : 'HEALTHY', ...more,
});
const incident = (name, label, failed, more = {}) => ({
  module: name, label, signal: failed, level: 'BROKEN', detail: '', revision: '4fe273bec0123456789', opened_at: ago(90), closed_at: null, ...more,
});
const health = (modules, incidents = [], lookedAt = ago(2)) => ({ looked_at: lookedAt, modules, incidents });

async function openModules(answer, who = OWNER) {
  const asked = [];
  const page = await app.mount({
    home: false,
    background: [],
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        return jsonResponse(200, init.method === 'POST'
          ? { csrf_token: 'fixture-session', expires_at: ago(-600) }
          : { key_fingerprint: 'fixture', expires_at: ago(-600), ...who });
      }
      if (input === URL_HEALTH) {
        asked.push(`${init.method} ${input}`);
        return typeof answer === 'function' ? answer() : jsonResponse(200, answer);
      }
      if (input === '/v1/admin/overview') return jsonResponse(200, { items: [] });
      return jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  const home = asked.splice(0).length;
  page.window.popTo(route);
  await settle();
  const text = (id) => page.byId(`modules-${id}`).textContent;
  const lines = (id) => page.byId(`modules-${id}`).children.map((row) => row.querySelectorAll('p').map((line) => line.textContent));
  const cells = (id) => page.byId(`modules-${id}`).children.map((row) => row.children.map((cell) => cell.textContent));
  return { page, asked, home, text, lines, cells };
}

const forumLate = { signal: 'agenda-late', says: 'Um texto do fórum passou da hora e não foi publicado.', rule: 'B-BR-FOR-20' };

test('the page says first what is broken, since when, in which release and what it means', async () => {
  const opened = ago(90);
  const { page, asked, text, lines, cells } = await openModules(health([
    module('prices', 'Preços', [signal('http', { detail: 'answered=40 failed=0 slow=0 refused=0' })], { answered: 1200, failed: 1, slow: 4, refused: 2 }),
    module('coins', 'Moedas', [
      signal('http', { level: 'DEGRADED', look: 'HEALTHY', detail: 'answered=3 failed=0 slow=0 refused=0' }),
      signal('jobs', { level: 'DEGRADED', look: 'DEGRADED', detail: 'coin-visits:dead=2,failing=1,late=0 coin-totals:dead=0,failing=0,late=1' }),
    ]),
    module('forum', 'Fórum', [
      signal('agenda-late', { ...forumLate, level: 'BROKEN', look: 'BROKEN', detail: 'rows=3' }),
      signal('http', { detail: 'answered=9 failed=0 slow=0 refused=0' }),
    ]),
  ], [
    incident('coins', 'Moedas', 'http', { level: 'DEGRADED', detail: 'answered=20 failed=7 slow=1 refused=0', opened_at: opened }),
    incident('forum', 'Fórum', 'agenda-late', { says: forumLate.says, detail: 'rows=2', opened_at: opened }),
  ]));
  assert.deepEqual(asked, [`GET ${URL_HEALTH}`]);
  assert.equal(page.byId('view-modules').hidden, false);
  assert.match(text('status'), /^2 módulos têm problema\. Última verificação: \d/);
  assert.deepEqual(page.byId('modules-problems').children.map((row) => [row.querySelector('strong').textContent, row.querySelector('span').textContent]), [
    ['Fórum', 'Parado'], ['Moedas', 'Com falhas'],
  ]);
  const since = `Desde ${local(opened)}, na versão 4fe273bec.`;
  assert.deepEqual(lines('problems'), [
    [`${forumLate.says} Casos encontrados: 3.`, 'O produto não cumpre o que promete aqui. Resolva isto primeiro.', since],
    [
      'De 20 respostas em 15 minutos, 7 deram erro e 1 demorou mais de um segundo.',
      'Quem usa esta parte às vezes recebe um erro ou espera demais.',
      `${since} A última verificação não encontrou mais isto; o aviso fecha depois de três seguidas assim.`,
      'Trabalhos automáticos com problema. coin-visits: 2 desistiram e 1 ainda falha. coin-totals: 1 está atrasado.',
      'O que depende destes trabalhos pode estar atrasado. O que desistiu só volta com uma pessoa.',
      'Começou antes do que o histórico mostra.',
    ],
  ]);
  // Every module stays in the order of the server, with the last day in numbers.
  assert.deepEqual(cells('rows').map((row) => row.slice(0, 6)), [
    ['Preços', 'Funciona', '1.200', '1', '4', '2'], ['Moedas', 'Com falhas', '0', '0', '0', '0'], ['Fórum', 'Parado', '0', '0', '0', '0'],
  ]);
  assert.deepEqual(cells('history').map((row) => row.slice(0, 3)), [
    ['Moedas', 'De 20 respostas em 15 minutos, 7 deram erro e 1 demorou mais de um segundo.', 'Com falhas'],
    ['Fórum', `${forumLate.says} Casos encontrados: 2.`, 'Parado'],
  ]);
  assert.deepEqual(cells('history')[0].slice(3), [local(opened), 'Ainda aberto', '4fe273bec']);
});

test('each check shows its sentence, its rule and what the last look saw', async () => {
  const at = ago(3);
  const { page, text, cells } = await openModules(health([
    module('forum', 'Fórum', [
      signal('agenda-late', { ...forumLate, looked_at: at }),
      signal('comments-waiting', { says: 'Há comentários esperando.', rule: 'B-BR-FOR-08', look: 'DEGRADED', detail: 'rows=1', looked_at: at }),
      signal('erased-left', { says: 'Contas apagadas ainda aparecem.', rule: 'B-BR-FOR-13', look: 'UNKNOWN', detail: 'code=timeout', looked_at: at }),
      signal('http', { looked_at: at }), signal('jobs', { looked_at: at }), signal('older-check', { looked_at: at }),
    ]),
    module('new-product', 'new-product', [], { declared: false }),
  ]));
  assert.match(text('status'), /^Nenhum problema encontrado\. Última verificação: .+\. 1 verificação ficou sem resposta\.$/);
  assert.equal(page.byId('modules-problems').children.length, 0);
  const [forum, other] = page.byId('modules-rows').children;
  assert.equal(forum.querySelector('summary').textContent, '6 verificações');
  assert.deepEqual(forum.querySelectorAll('li').map((item) => item.querySelectorAll('p').map((line) => line.textContent)), [
    [forumLate.says, `Não encontrado em ${local(at)}. Regra B-BR-FOR-20.`],
    ['Há comentários esperando.', `Encontrado em ${local(at)}, e a próxima verificação confirma. Regra B-BR-FOR-08.`],
    ['Contas apagadas ainda aparecem.', `Sem resposta em ${local(at)}. Regra B-BR-FOR-13.`],
    ['Muitas respostas dão erro ou demoram.', `Não encontrado em ${local(at)}. Regra B-BR-MODULE-03.`],
    ['Trabalhos automáticos desistem, falham ou atrasam.', `Não encontrado em ${local(at)}.`],
    ['A verificação older-check falhou.', `Não encontrado em ${local(at)}.`],
  ]);
  assert.deepEqual([cells('rows')[1][1], other.querySelector('details')], ['Sem verificação', null]);
  assert.equal(text('history-status'), 'Nenhum problema registrado. Quando um módulo falhar, ele aparece aqui.');
  assert.equal(page.byId('modules-history-table').hidden, true);
});

test('a problem without an open incident never takes the date of one that ended', async () => {
  const { lines } = await openModules(health([module('coins', 'Moedas', [signal('jobs', { level: 'BROKEN', look: 'BROKEN' })])], [
    incident('coins', 'Moedas', 'jobs', { opened_at: ago(300), closed_at: ago(200) }),
  ]));
  assert.equal(lines('problems')[0].at(-1), 'Começou antes do que o histórico mostra.');
});

test('an old look is never shown as everything works', async () => {
  const works = [module('prices', 'Preços', [signal('http')])];
  const fine = await openModules(health(works));
  assert.match(fine.text('status'), /^Tudo funciona\. Última verificação: \d/);
  const old = ago(21);
  const late = await openModules(health(works, [], old));
  assert.equal(late.text('status'), `Ninguém olha os módulos há mais de 20 minutos. O que está abaixo é de ${local(old)} e pode ter mudado.`);
  const never = await openModules(health([module('prices', 'Preços')], [], null));
  assert.equal(never.text('status'), 'Ninguém olhou os módulos ainda. O programa que faz isso pode estar parado.');
  assert.equal(never.cells('rows')[0][1], 'Sem verificação');
});

test('a check of time says how long ago, a closed incident when it ended, and a word that is not known stays as it came', async () => {
  const [from, to] = [ago(300), ago(200)];
  const { cells, lines } = await openModules(health([module('site', 'Site', [signal('build', { says: 'O site parou de ser montado.', level: 'STUCK', look: 'UNKNOWN', detail: 'code=timeout' })], { level: 'STUCK' })], [
    incident('site', 'Site', 'build', { says: 'O site parou de ser montado.', level: 'STUCK', detail: 'age_minutes=780 limit_minutes=90', revision: '', opened_at: from }),
    incident('site', 'Site', 'http', { detail: 'other=1', opened_at: from, closed_at: to }),
    incident('site', 'Site', 'jobs', { detail: '', opened_at: from, closed_at: to }),
  ]));
  assert.deepEqual(lines('problems'), [[
    'O site parou de ser montado. A última vez foi há 13 horas, e o limite é de 90 minutos.', `Desde ${local(from)}. A última verificação ficou sem resposta.`,
  ]]);
  assert.deepEqual(cells('history'), [
    ['Site', 'O site parou de ser montado. A última vez foi há 13 horas, e o limite é de 90 minutos.', 'STUCK', local(from), 'Ainda aberto', '—'],
    ['Site', 'Muitas respostas dão erro ou demoram.', 'Parado', local(from), local(to), '4fe273bec'],
    ['Site', 'Trabalhos automáticos desistem, falham ou atrasam.', 'Parado', local(from), local(to), '4fe273bec'],
  ]);
});

test('only the owner opens it, a failure is no good news, and a late answer paints nothing', async () => {
  const employee = await openModules(health([]), { owner: false, member_name: 'Ana', permissions: ['sources.read', 'audit.read', 'usage.read'] });
  assert.deepEqual([employee.asked.length, employee.home], [0, 0]);
  assert.equal(employee.page.window.location.pathname, '/admin/overview/');
  const older = await openModules(() => new Response('404 page not found\n', { status: 404 }));
  assert.equal(older.text('error'), 'Esta área não respondeu: ou está desligada, ou sua rede mudou. Entre de novo para conferir.');
  assert.equal(older.text('status'), '');
  let answer = () => jsonResponse(200, health([module('prices', 'Preços', [signal('http')])]));
  const { page, text, asked } = await openModules(() => answer());
  answer = () => jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });
  page.byId('modules-refresh').dispatch('click');
  await settle();
  assert.equal(asked.length, 2);
  assert.deepEqual([text('status'), text('rows')], ['', '']);
  assert.notEqual(text('error'), '');
  // The first screen of the owner asks for the same: both answers arrive late.
  const held = [];
  answer = () => new Promise((resolve) => { held.push(() => resolve(jsonResponse(200, health([module('prices', 'Preços', [signal('http')])])))); });
  page.byId('modules-refresh').dispatch('click');
  await settle();
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(held.length, 2);
  for (const release of held) release();
  await settle();
  assert.deepEqual([text('status'), text('rows'), text('error')], ['', '', '']);
});

test('the first screen of the owner counts the modules with a problem and never invents a zero', async () => {
  const home = async (answer) => {
    const { page } = await openModules(answer);
    page.window.popTo('/admin/overview/');
    await settle();
    return page;
  };
  const bad = module('forum', 'Fórum', [signal('agenda-late', { ...forumLate, level: 'BROKEN', look: 'BROKEN' })]);
  const page = await home(health([bad, module('prices', 'Preços', [signal('http')])]));
  assert.equal(page.byId('overview-modules').textContent, '1');
  assert.equal(page.byId('overview-watch-part').hidden, false);
  const row = page.byId('overview-watch').querySelector('button');
  assert.match(row.textContent, /^1Módulos com problema$/);
  row.dispatch('click');
  await settle();
  assert.equal(page.window.location.pathname, route);
  const fine = await home(health([module('prices', 'Preços', [signal('http')])]));
  assert.equal(fine.byId('overview-modules').textContent, '0');
  assert.equal(fine.byId('overview-watch-part').hidden, true);
  assert.equal((await home(health([module('prices', 'Preços', [signal('http')])], [], ago(30)))).byId('overview-modules').textContent, '—');
  assert.equal((await home(() => new Response('404 page not found\n', { status: 404 }))).byId('overview-modules').textContent, '—');
});
