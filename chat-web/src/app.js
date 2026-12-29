import '/assets/portal.js';

const $ = id => document.getElementById(id);
const pages = ['connections', 'budgets', 'setup'];
const authorization = location.pathname === '/authorize' ? location.search.slice(1) : '';
if (authorization) history.replaceState(null, '', '/conectar/');
let session, preview, timer, nextExpiry, busy = false;
const bytes = value => new TextEncoder().encode(value);
const base64 = data => btoa(String.fromCharCode(...new Uint8Array(data)));
const money = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' });
const fuels = { GASOLINE_REGULAR: 'Gasolina comum', ETHANOL: 'Etanol', DIESEL_S10: 'Diesel S10', DIESEL_S500: 'Diesel S500' };
const date = iso => iso.split('-').reverse().join('/');
const until = seconds => new Date(seconds * 1000).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });

async function send(path, body, headers = {}) {
  const response = await fetch(path, {
    method: 'POST', credentials: 'omit', redirect: 'error', cache: 'no-store', referrerPolicy: 'no-referrer',
    headers: { 'Content-Type': 'application/json', ...headers }, body, signal: AbortSignal.timeout(15000),
  });
  if (!response.ok) throw response.status;
  return response.json();
}

// A new ephemeral, non-extractable signing key per login. The public
// thumbprint and challenge follow the Abastevo signature profile.
async function signed(action, input = {}) {
  const current = session;
  const { key, point } = current;
  const { challenge, created, keyid } = await send('/challenge', JSON.stringify(point));
  // Use the server clock even on a device with an inaccurate wall clock.
  current.serverOffset = created * 1000 - performance.now();
  const body = JSON.stringify({ ...point, action, ...input });
  const digest = base64(await crypto.subtle.digest('SHA-512', bytes(body)));
  const nonce = challenge + '.' + crypto.randomUUID();
  const base = [
    '"@method": POST', '"@authority": ' + location.host, '"@path": /manage', '"@query": ',
    '"content-type": application/json', '"content-digest": "sha-512=:' + digest + ':"',
    '"created": ' + created, '"expires": ' + (created + 60), '"keyid": "' + keyid + '"', '"nonce": "' + nonce + '"',
  ].join('\n');
  const proof = await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-512' }, key, bytes(base));
  if (session !== current) throw 401;
  const answer = await send('/manage', body, {
    Signature: base64(proof).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, ''),
    'Signature-Created': created, 'Signature-Expires': created + 60,
    'Signature-Keyid': keyid, 'Signature-Nonce': nonce,
  });
  if (session !== current) throw 401;
  return answer;
}

function show(page) {
  for (const id of ['login', 'consent', ...pages]) $(id).hidden = id !== page;
  $('home').hidden = pages.includes(page);
  $('session-until').hidden = !pages.includes(page);
  $('chat-menu').hidden = document.querySelector('.portal-bar').hidden = !pages.includes(page);
  for (const link of document.querySelectorAll('#chat-menu a')) {
    if (link.dataset.view === page) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  $(page).querySelector('h1').focus();
}
function move() {
  if (!session?.expires || authorization) return;
  const hash = location.hash.slice(1);
  show(pages.includes(hash) ? hash : pages[0]);
}
function clearRecords() {
  for (const id of ['grants', 'queue', 'clients', 'name', 'destination', 'summary']) $(id).replaceChildren();
}
function reset() {
  clearInterval(timer);
  nextExpiry = null;
  $('retry').hidden = true;
  $('session-until').textContent = '';
  session = preview = null;
  $('key').value = '';
  $('permit').checked = false;
  clearRecords();
  document.dispatchEvent(new Event('portal:reset'));
  show('login');
}
function tick() {
  if (!session?.expires) return;
  const now = (performance.now() + session.serverOffset) / 1000;
  const remaining = Math.ceil(session.expires - now);
  if (remaining <= 0) {
    reset();
    notify('A sessão terminou. Entre de novo.');
    return;
  }
  const minutes = Math.ceil(remaining / 60);
  const label = 'Sessão do painel · ' + (minutes === 1 ? 'até 1 min' : 'até ' + minutes + ' min');
  if ($('session-until').textContent !== label) $('session-until').textContent = label;
  if (!busy && nextExpiry && nextExpiry <= now) {
    nextExpiry = null;
    run(reload);
  }
}

function notify(text) {
  $('notice').textContent = text;
  if (text) $('notice').focus();
}
async function run(work) {
  if (busy) return;
  busy = true;
  notify('');
  document.querySelectorAll('main button, #exit').forEach(b => b.disabled = true);
  try {
    await work();
  } catch (status) {
    const login = !$('login').hidden;
    if (status === 401 || login) reset();
    else if (!preview) {
      clearRecords();
      $('retry').hidden = false;
    }
    notify(status === 401 ? (login ? 'Confira a chave da conta e tente novamente.' : 'A sessão terminou. Entre de novo.')
      : status === 409 ? (preview ? 'Não foi possível autorizar. Confira suas conexões e reinicie o pedido no chat.' : 'Pedido encerrado. Atualize a lista.')
      : status === 429 ? 'Muitas tentativas. Aguarde um minuto.'
      : !preview && !login ? 'Confira seus downloads e recarregue a lista antes de repetir uma ação.'
      : 'Não foi possível concluir. Confira a conexão e tente novamente.');
  } finally {
    busy = false;
    document.querySelectorAll('main button, #exit').forEach(b => b.disabled = false);
  }
}
function add(parent, tag, text) {
  const node = document.createElement(tag);
  node.textContent = text;
  parent.append(node);
  return node;
}
function action(parent, label, work, secondary = false) {
  const button = add(parent, 'button', label);
  if (secondary) button.className = 'secondary';
  button.onclick = () => run(work);
}
function row(parent, title, status, tone) {
  const article = add(parent, 'article', '');
  const chip = add(article, 'span', status);
  chip.className = 'portal-chip';
  chip.dataset.tone = tone;
  add(article, 'h2', title);
  return article;
}
async function copyPublic(text) {
  try {
    await navigator.clipboard.writeText(text);
    notify('Copiado.');
  } catch {
    notify('O navegador bloqueou a cópia. Selecione o texto e copie manualmente.');
  }
}

function budget(client, item, expires) {
  const box = row($('queue'), fuels[item.fuel] + ' · ' + item.state, 'Aguardando revisão', 'wait');
  const fleet = item.fleet;
  if (fleet) {
    add(box, 'p', client + ' pediu uma estimativa mensal para a frota.');
    const trips = fleet.trips_per_month.toLocaleString('pt-BR') + (fleet.trips_per_month === 1 ? ' viagem' : ' viagens');
    add(box, 'p', trips + ' de ' + fleet.trip_km.toLocaleString('pt-BR') + ' km cada · ' +
      fleet.monthly_km.toLocaleString('pt-BR') + ' km no mês.');
    const economy = (fleet.km_per_litre_tenths / 10).toLocaleString('pt-BR', { minimumFractionDigits: 1 });
    const volume = Number(fleet.monthly_litres).toLocaleString('pt-BR', { maximumFractionDigits: 3 });
    add(box, 'p', 'Com rendimento de ' + economy + ' km/L, o consumo estimado é de ' + volume + ' L por mês.');
    add(box, 'p', 'Confira se a distância inclui a volta, quando houver. O valor cobre apenas o combustível e exclui pedágios e outras despesas. O cálculo usa o volume e a média sem arredondamento prévio.');
  } else {
    add(box, 'p', client + ' pediu uma estimativa para ' + item.litres + ' litros por mês.');
  }
  add(box, 'strong', money.format(item.monthly_brl_cents / 100) + ' por mês');
  const price = item.mean_milli_brl_numerator / item.mean_milli_brl_denominator / 1000;
  add(box, 'p', 'Média de ' + price.toLocaleString('pt-BR', { style: 'currency', currency: 'BRL', minimumFractionDigits: 3 }) +
    '/L · ' + item.observations + (item.observations === 1 ? ' observação' : ' observações') + ' da ANP de ' + date(item.survey_week_start) + ' a ' + date(item.survey_week_end) + '.');
  add(box, 'p', 'Revise até ' + until(expires) + '. O chat verá a decisão, mas o arquivo fica no seu dispositivo. Nenhum pagamento será feito.');
  const buttons = add(box, 'div', '');
  buttons.className = 'actions';
  action(buttons, 'Confirmar e baixar CSV', async () => {
    const result = await signed('confirm', { id: item.id });
    const link = document.createElement('a');
    link.download = 'abastevo-orcamento.csv';
    link.href = URL.createObjectURL(new Blob([result.csv], { type: 'text/csv;charset=utf-8' }));
    link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 30000);
    await reload();
    notify('Orçamento gerado. Confira os downloads do navegador.');
  });
  action(buttons, 'Recusar', async () => {
    await signed('reject', { id: item.id });
    await reload();
    notify('Pedido descartado.');
  }, true);
}
async function reload() {
  $('retry').hidden = true;
  clearRecords();
  const { connections, clients } = await signed('list');
  const pending = connections.filter(connection => connection.pending).length;
  nextExpiry = connections.length ? Math.min(...connections.map(connection => connection.expires)) : null;
  $('summary').textContent = (connections.length === 1 ? '1 conexão ativa' : connections.length + ' conexões ativas') +
    ' · ' + (pending === 1 ? '1 orçamento para revisar' : pending + ' orçamentos para revisar');
  $('server').textContent = location.origin + '/mcp';
  for (const client of clients) {
    const article = add($('clients'), 'article', '');
    add(article, 'h3', client.name);
    add(article, 'p', 'Identificador público do cliente');
    const setting = add(article, 'div', '');
    setting.className = 'public-setting';
    add(setting, 'code', client.client_id);
    action(setting, 'Copiar identificador', () => copyPublic(client.client_id), true);
    add(article, 'p', 'Retorno do OAuth');
    add(article, 'code', client.redirect_uri);
  }
  for (const grant of connections) {
    const box = row($('grants'), grant.client, 'Ativa até ' + until(grant.expires), 'ok');
    add(box, 'p', grant.scope.includes('budget.prepare') ? 'Consultar preços e preparar orçamentos para revisão.' : 'Somente consultar preços.');
    const buttons = add(box, 'div', '');
    buttons.className = 'actions';
    if (grant.pending) {
      budget(grant.client, grant.pending, grant.expires);
      const review = add(buttons, 'a', grant.pending.fleet ? 'Revisar orçamento da frota' : 'Revisar orçamento');
      review.className = 'primary';
      review.href = '#budgets';
    }
    action(buttons, 'Revogar acesso', async () => {
      await signed('revoke', { id: grant.id });
      await reload();
      notify('Acesso revogado.');
    }, true);
  }
  if (!connections.length) add($('grants'), 'p', 'Nenhum chat conectado. Consulte as instruções em Conectar um chat.');
  if (!$('queue').children.length) add($('queue'), 'p', 'Nenhum pedido em aberto. Depois de pedir um orçamento no chat, atualize esta lista.');
}

$('signin').onsubmit = event => {
  event.preventDefault();
  const account_key = $('key').value;
  $('key').value = '';
  run(async () => {
    const pair = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign', 'verify']);
    const { x, y } = await crypto.subtle.exportKey('jwk', pair.publicKey);
    session = { key: pair.privateKey, point: { x, y } };
    const { expires } = await signed('login', { account_key });
    session.expires = expires;
    timer = setInterval(tick, 1000);
    tick();
    if (!session) return;
    if (authorization) {
      preview = await signed('preview', { request: authorization });
      $('name').textContent = preview.client.name;
      $('destination').textContent = preview.client.redirect_uri;
      $('receipt-hint').hidden = $('optional').hidden = !preview.scope.includes('budget.prepare');
      show('consent');
    } else {
      move();
      await reload();
    }
  });
};
$('copy-server').onclick = () => copyPublic(location.origin + '/mcp');
$('copy-example').onclick = () => copyPublic($('example').textContent);
const copyFleet = document.querySelector('[data-copy-fleet]');
copyFleet.onclick = () => copyPublic(copyFleet.previousElementSibling.textContent);
for (const op of ['allow', 'deny']) $(op).onclick = () => run(async () => {
  const { redirect } = await signed(op, { id: preview.id, prepare: $('permit').checked });
  reset();
  location.replace(redirect);
});
$('exit').onclick = () => run(async () => {
  try { await signed('logout'); } finally { reset(); }
});
for (const button of document.querySelectorAll('[data-refresh]')) button.onclick = () => run(reload);
window.addEventListener('hashchange', move);
window.addEventListener('pagehide', reset);
document.dispatchEvent(new Event('portal:ready'));
