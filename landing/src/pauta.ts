import {
  canCheckout, check, parseCatalog, parseEdition, parseStatus, record, referralCode,
  stripeURL, summary, validBrand, type City, type Edition, type Status,
} from './pauta-model.js';
import { drawCard } from './pauta-card.js';

const element = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const text = (id: string, value: string) => { element(id).textContent = value; };
const show = (id: string, visible: boolean) => { element(id).hidden = !visible; };
const input = (id: string) => element<HTMLInputElement>(id);
const anchor = (id: string) => element<HTMLAnchorElement>(id);
const city = element<HTMLSelectElement>('city');
const volume = element<HTMLSelectElement>('volume');
const poster = element<HTMLCanvasElement>('poster');
const brand = input('brand');
const code = input('code');
const tabs = document.querySelectorAll<HTMLButtonElement>('[data-copy-mode]');
const actions = document.querySelectorAll<HTMLInputElement | HTMLButtonElement | HTMLSelectElement>(
  '.pauta input, .pauta select, .pauta button:not(#logout)',
);

interface Proof { family_id: string; access_token: string }
let session: Proof | undefined;
let status: Status | undefined;
let edition: Edition | undefined;
let catalog: ReturnType<typeof parseCatalog> | undefined;
let mode: 'article' | 'radio' | 'caption' = 'article';
let expiresAt = 0;
let expiration = 0;
let busy: AbortController | undefined;
let suggested = '';

class HTTPFailure extends Error {
  constructor(readonly status: number) { super('Pauta request failed'); }
}

async function request(path: string, payload?: object, keepalive = false): Promise<unknown> {
  const signal = keepalive ? undefined : busy?.signal;
  const response = await fetch('/v1/' + path, {
    method: payload ? 'POST' : 'GET',
    headers: payload ? { 'Content-Type': 'application/json' } : {},
    body: payload ? JSON.stringify(payload) : undefined,
    cache: 'no-store', redirect: 'error', credentials: 'same-origin', referrerPolicy: 'no-referrer',
    signal, keepalive,
  });
  if (!response.ok) throw new HTTPFailure(response.status);
  const data = response.status === 204 ? undefined : await response.json();
  signal?.throwIfAborted();
  return data;
}

function failure(error: unknown, id: string): string {
  if (error instanceof HTTPFailure) {
    if (error.status === 401) return 'Chave inválida ou sessão expirada. Entre novamente.';
    if (error.status === 429) return 'Limite temporário de tentativas. Aguarde e tente mais tarde.';
    if (error.status === 409 && id === 'create') return 'Este nome de usuário não está disponível. Escolha outro.';
    if (error.status === 409 && id === 'edit') return 'A pesquisa ou a seleção da conta mudou. Atualize a pesquisa e o status antes de confirmar de novo.';
    if (error.status === 403 && id === 'edit') return 'Não foi possível confirmar o acesso. Atualize o status da assinatura.';
    if (error.status === 400 && id === 'purchase') return 'Não foi possível iniciar a compra. Confira a oferta e a indicação, se houver.';
    if (error.status === 400) return 'Confira os dados informados e tente novamente.';
  }
  if (id === 'purchase') return 'Não foi possível confirmar a solicitação. Atualize o status antes de tentar de novo.';
  if (id === 'create') return 'Não foi possível receber a chave. Verifique sua conexão. Se o nome já estiver em uso, escolha outro ou procure o atendimento.';
  if (id === 'catalog') return 'Pesquisa indisponível. Tente atualizar para conferir sua cidade.';
  return 'Não foi possível concluir. Confira sua conexão e tente novamente.';
}

function setBusy(controller?: AbortController) {
  busy = controller;
  for (const control of actions) control.disabled = !!controller;
}

async function run(id: string, output: string, perform: () => Promise<void>) {
  if (busy) return;
  const controller = new AbortController();
  setBusy(controller);
  const timeout = window.setTimeout(() => controller.abort(), 25000);
  const loading = id === 'catalog' ? 'Carregando a pesquisa da ANP…' :
    id === 'edit' ? 'Preparando sua edição…' : id === 'refresh' ? 'Conferindo a assinatura…' : 'Aguarde…';
  if (id === 'catalog') show('catalog-skeleton', true);
  element(output).setAttribute('data-waiting', '');
  text(output, loading);
  try {
    await perform();
    if (busy === controller && element(output).textContent === loading) text(output, '');
  } catch (error) {
    if (busy !== controller) return;
    if (error instanceof HTTPFailure && error.status === 401 && session) {
      exit('Sua sessão expirou. Entre de novo com a chave da conta.');
      element('conta').scrollIntoView();
      return;
    }
    if (id === 'edit' && error instanceof HTTPFailure && [403, 409].includes(error.status)) {
      clearAccess();
      text('membership', failure(error, id));
      show('reload', true);
      element('conta').scrollIntoView();
    }
    text(output, failure(error, id));
  } finally {
    if (id === 'catalog') show('catalog-skeleton', false);
    element(output).removeAttribute('data-waiting');
    clearTimeout(timeout);
    if (busy === controller) setBusy();
  }
}

function onSubmit(id: string, handler: () => Promise<void>, output = 'account-status') {
  element(id).addEventListener('submit', event => {
    event.preventDefault();
    void run(id, output, handler);
  });
}

function clearHandoff() {
  show('handoff', false);
  anchor('stripe').removeAttribute('href');
  input('accept').checked = false;
  input('unpaid').checked = false;
}

function clearEdition() {
  edition = undefined;
  show('download', false);
  show('edition', false);
  show('manual-copy', false);
  text('text', '');
  text('text-length', '');
  text('copy-status', '');
  element<HTMLTextAreaElement>('clipboard').value = '';
  poster.getContext('2d')?.clearRect(0, 0, poster.width, poster.height);
}

function clearAccess() {
  status = undefined;
  clearHandoff();
  brand.value = '';
  brand.readOnly = false;
  text('slots', '');
  input('lock').checked = false;
  text('membership', '');
  text('issue-status', '');
  text('lock-message', '');
  for (const id of ['purchase', 'manage', 'go-editor', 'editor']) show(id, false);
  show('intro-actions', true);
  preview();
}

function exit(message: string) {
  const old = session;
  session = undefined;
  clearTimeout(expiration);
  busy?.abort();
  setBusy();
  clearAccess();
  input('new-key').value = '';
  input('key').value = '';
  input('username').value = '';
  input('accept').checked = input('agree').checked = input('saved').checked = false;
  input('consent').checked = false;
  code.value = '';
  text('member-name', '');
  text('account-status', message);
  text('referral-status', '');
  show('created', false);
  show('member', false);
  element<HTMLDetailsElement>('signup').open = false;
  show('suggestion', false);
  suggested = '';
  show('auth', true);
  if (old) void request('pauta/logout', old, true).catch(() => {
    if (!session) text('account-status', 'Você saiu deste navegador. Não foi possível confirmar o encerramento no servidor.');
  });
}

function expire() {
  const end = status?.active ? Math.min(expiresAt, Date.parse(status.end)) : expiresAt;
  clearTimeout(expiration);
  expiration = window.setTimeout(() => exit('A sessão ou o período de acesso terminou. Entre novamente.'), Math.max(0, end - Date.now()));
}

function selected(): City | undefined {
  return catalog?.cities.find(c => c.id === city.value);
}

function renderPoster() {
  const c = selected();
  if (!c) return;
  const liters = Number(volume.value);
  const result = summary(c, liters);
  drawCard(poster, c, liters, edition?.brand ?? '');
  const title = edition ? edition.brand : 'Prévia gratuita';
  text('caption', title + ' · 1080 × 1350 px');
  poster.setAttribute('aria-label', title + '. Gasolina comum em ' + c.name + ' (' + c.uf + '), ' + result.date +
    '. ' + c.count + ' postos, de ' + result.low + ' a ' + result.high + ' por litro. Diferença de ' +
    result.spread + ' em ' + liters + ' litros. Fonte ANP. Cálculo do Abastevo.');
}

function updateLock() {
  const c = selected();
  if (!status?.active || !c) return;
  const taken = status.cities.includes(c.id);
  const allowed = taken || status.cities.length < 2;
  const confirm = allowed && (!taken || !status.brand);
  const names = status.cities.map(id => {
    const item = catalog?.cities.find(c => c.id === id);
    return item ? item.name + ' (' + item.uf + ')' : 'cidade sem pesquisa nesta edição';
  });
  text('slots', 'Cidades usadas neste período: ' + names.length + ' de 2' + (names.length ? ' · ' + names.join(', ') : '') + '.');
  show('edit', allowed);
  input('lock').required = confirm;
  input('lock').checked = false;
  show('lock-label', confirm);
  text('lock-message', 'Confirmo ' + c.name + ' (' + c.uf + ') e a marca “' + (brand.value.trim() || '…') +
    '”. A marca e as cidades escolhidas ficam fixas até o fim deste período mensal.');
  text('issue-status', allowed ? '' : 'As duas cidades já foram escolhidas. Selecione uma delas para gerar outra edição.');
}

function preview() {
  clearEdition();
  const c = selected();
  show('preview', !!c);
  show('poster', !!c);
  show('cover', !c);
  show('editor', !!status?.active && !!c);
  show('go-editor', !!status?.active && !!c);
  show('intro-actions', !status?.active || !c);
  if (!c) {
    text('caption', 'Exemplo de pauta local');
    return;
  }
  const liters = Number(volume.value);
  const q = summary(c, liters);
  text('price-range', liters + ' litros em ' + c.name + ' · ' + (q.low === q.high ? 'preço único de ' + q.costLow : q.costLow + ' a ' + q.costHigh));
  text('basis', 'Fonte: ANP · ' + q.date + ' · ' + c.count + ' postos. Cálculo do Abastevo. Os preços podem mudar.');
  anchor('source').href = c.url;
  renderPoster();
  updateLock();
}

function configureOffer() {
  show('purchase', !!status && canCheckout(status) && !!catalog?.sales && !!catalog.cities.length);
  show('referral', !!catalog?.affiliates);
  if (catalog?.affiliates && suggested) {
    text('suggestion', 'Indicação sugerida: ' + suggested + '. Digite o código abaixo se quiser usá-lo.');
    show('suggestion', true);
    element<HTMLDetailsElement>('referral').open = true;
  }
}

async function loadCatalog() {
  const previous = city.value;
  clearHandoff();
  catalog = undefined;
  configureOffer();
  preview();
  show('reload', true);
  catalog = parseCatalog(await request('pauta/catalog'));
  city.replaceChildren(...catalog.cities.map(c => new Option(c.name + ' · ' + c.uf, c.id)));
  const preferred = [previous, ...(status?.cities ?? []), '5103403'].find(id => catalog?.cities.some(c => c.id === id));
  if (preferred) city.value = preferred;
  configureOffer();
  preview();
  if (!catalog.cities.length) text('catalog-status', 'Sem pesquisa recente com cobertura suficiente. Tente novamente mais tarde.');
  else if (!catalog.sales) text('catalog-status', 'Novas assinaturas indisponíveis no momento. Você pode consultar os preços ou acessar uma assinatura existente.');
  else text('catalog-status', '');
  show('reload', !catalog.cities.length);
}

function describe(s: Status): string {
  if (s.active) {
    const until = new Date(s.end).toLocaleString('pt-BR', {
      timeZone: 'America/Sao_Paulo', dateStyle: 'short', timeStyle: 'short',
    });
    const note = s.cancelling || s.state === 'cancelled' ? ' Cancelamento solicitado.' :
      s.state === 'past_due' ? ' Confira a próxima cobrança na Stripe.' : '';
    return 'Acesso liberado até ' + until + ' (Brasília).' + note;
  }
  switch (s.state) {
    case 'none': return 'Sem assinatura Pauta.';
    case 'pending': return 'Compra iniciada. Se você já pagou, não pague de novo. Aguarde alguns minutos e atualize o status.';
    case 'processing': return 'Aguardando confirmação da Stripe. Atualize o status em alguns minutos. Não faça outra compra.';
    case 'past_due': return 'Pagamento em atraso. Confira os dados de cobrança na Stripe.';
    case 'cancelled': return 'Assinatura cancelada.';
    case 'reversed': return 'Acesso suspenso após uma reversão. Confira a cobrança ou procure o atendimento.';
    case 'expired': return 'Seu período de acesso acabou.';
    default: return 'Atualize o status para conferir a assinatura.';
  }
}

async function refresh() {
  check(session);
  clearAccess();
  status = parseStatus(await request('pauta/status', session));
  expire();
  text('membership', describe(status));
  text('checkout', status.state === 'pending' ? 'Retomar assinatura' : 'Assinar por R$ 49,90/mês');
  input('unpaid').required = status.state === 'pending';
  show('retry', status.state === 'pending');
  show('manage', status.can_manage);
  if (status.active) {
    brand.value = status.brand;
    brand.readOnly = !!status.brand;
    const pinned = status.cities.find(id => catalog?.cities.some(c => c.id === id));
    if (pinned && !status.cities.includes(city.value)) city.value = pinned;
  }
  configureOffer();
  preview();
}

async function login(value: string) {
  const data = record(await request('accounts/keys/login', { account_key: value, purpose: 'company_web' }));
  const account = record(data.account);
  const { family_id, access_token, access_expires_at, account_id } = record(data.session);
  check(typeof family_id === 'string' && family_id && typeof access_token === 'string' && access_token);
  check(typeof access_expires_at === 'string' && Date.parse(access_expires_at) > Date.now());
  check(typeof account.account_id === 'string' && account.account_id === account_id);
  session = { family_id, access_token };
  expiresAt = Date.parse(access_expires_at);
  expire();
  input('new-key').value = '';
  show('auth', false);
  show('created', false);
  show('member', true);
  text('member-name', account.public_alias ? 'Conta · ' + account.public_alias : 'Conta conectada');
  await refresh();
}

async function stripe(mode: 'checkout' | 'portal') {
  check(session && status);
  const checkout = mode === 'checkout';
  check(checkout ? canCheckout(status) && catalog?.sales && catalog.cities.length && input('accept').checked : status.can_manage);
  if (checkout && status.state === 'pending') check(input('unpaid').checked);
  const referral = catalog?.affiliates ? referralCode(code.value) : '';
  if (checkout && catalog?.affiliates && code.value.trim() && !referral) {
    text('account-status', 'Confira o código de indicação ou apague o campo.');
    return;
  }
  clearHandoff();
  const data = record(await request('pauta/' + mode, checkout ? { ...session, code: referral } : session));
  anchor('stripe').href = stripeURL(data.url, mode);
  text('stripe', checkout ? 'Continuar na Stripe ↗' : 'Abrir portal da Stripe ↗');
  show('checkout-help', checkout);
  show('portal-help', !checkout);
  anchor('stripe').setAttribute('aria-describedby', checkout ? 'checkout-help' : 'portal-help');
  show('handoff', true);
  show(checkout ? 'purchase' : 'manage', false);
  anchor('stripe').focus();
}

async function referral(consent: boolean) {
  check(catalog?.affiliates);
  const normalized = referralCode(code.value);
  if (consent && (!input('consent').checked || !normalized)) {
    text('referral-status', 'Digite um código válido e autorize o cookie para salvar.');
    return;
  }
  await request('pauta/referral', consent ? { consent, code: normalized } : { consent });
  code.value = '';
  input('consent').checked = false;
  suggested = '';
  show('suggestion', false);
  text('referral-status', consent ? 'Indicação salva neste navegador por 30 dias.' : 'Indicação apagada deste navegador.');
}

function renderCopy() {
  if (!edition) return;
  for (const button of tabs) button.setAttribute('aria-pressed', String(button.dataset.copyMode === mode));
  text('text', edition[mode]);
  text('copy-status', '');
  show('manual-copy', false);
  element<HTMLTextAreaElement>('clipboard').value = '';
  const words = edition[mode].trim().split(/\s+/).length;
  text('text-length', mode === 'radio' ? 'Leitura estimada em ' + Math.ceil(words / 2.2) + ' segundos (132 palavras/min).' :
    words + ' palavras · ' + Array.from(edition[mode]).length + ' caracteres');
}

async function generate() {
  const c = selected();
  check(c && session && status?.active);
  check(!input('lock').required || input('lock').checked);
  const liters = Number(volume.value);
  const label = brand.value.trim();
  if (!validBrand(label)) {
    text('issue-status', 'Confira o nome da marca. Inclua ao menos uma letra ou número.');
    return;
  }
  clearEdition();
  renderPoster();
  const raw = await request('pauta/edition', { ...session, city: c.id, revision: c.revision, liters, brand: label });
  edition = parseEdition(raw, c, liters, label);
  status.brand = label;
  brand.value = label;
  brand.readOnly = true;
  if (!status.cities.includes(c.id)) status.cities.push(c.id);
  updateLock();
  renderPoster();
  show('download', !!poster.getContext('2d'));
  renderCopy();
  show('edition', true);
  element('edition-title').focus();
}

async function copy() {
  const current = edition;
  const format = mode;
  if (!current) return;
  const value = current[format];
  try {
    await navigator.clipboard.writeText(value);
    if (current === edition && mode === format) text('copy-status', 'Texto copiado.');
  } catch {
    if (current !== edition || mode !== format) return;
    const area = element<HTMLTextAreaElement>('clipboard');
    show('manual-copy', true);
    area.value = value;
    area.select();
  }
}

city.onchange = volume.onchange = preview;
brand.oninput = updateLock;
element('reload').onclick = () => void run('catalog', 'catalog-status', loadCatalog);
element('logout').onclick = () => exit('Você saiu desta conta.');
element('refresh').onclick = () => void run('refresh', 'account-status', refresh);
element('manage').onclick = () => void run('manage', 'account-status', () => stripe('portal'));
element('remember').onclick = () => void run('remember', 'referral-status', () => referral(true));
element('forget').onclick = () => void run('forget', 'referral-status', () => referral(false));
element('copy').onclick = () => void copy();
element('download').onclick = () => {
  if (!edition) return;
  const a = document.createElement('a');
  a.download = 'abastevo-' + edition.city.id + '-' + edition.liters + 'L-' + edition.city.end + '.png';
  a.href = poster.toDataURL('image/png');
  a.click();
};
tabs.forEach(button => button.onclick = () => {
  const key = button.dataset.copyMode;
  if (key === 'article' || key === 'radio' || key === 'caption') mode = key;
  renderCopy();
});
onSubmit('edit', generate, 'issue-status');
onSubmit('purchase', () => stripe('checkout'));
onSubmit('login', () => {
  const value = input('key').value.trim().replace(/[ _-]/g, '');
  input('key').value = '';
  return login(value);
});
onSubmit('created', () => {
  const value = input('new-key').value;
  input('new-key').value = '';
  show('created', false);
  show('auth', true);
  return login(value);
});
onSubmit('create', async () => {
  const username = input('username').value.toLowerCase();
  const data = record(await request('accounts/keys', { username }));
  check(data.username === username && typeof data.account_key === 'string' && /^[a-z2-9]{32}$/.test(data.account_key));
  input('username').value = '';
  input('new-key').value = data.account_key;
  input('saved').checked = false;
  show('auth', false);
  show('created', true);
  element('created').scrollIntoView();
});

for (let n = 10; n <= 100; n++) volume.add(new Option(n + ' litros', String(n)));
volume.value = '50';
show('auth', true);
const params = new URLSearchParams(location.search);
suggested = referralCode(params.get('ref') ?? '');
if (params.get('pagamento') === 'sucesso') {
  text('return-note', 'Você voltou da Stripe. Aguarde a confirmação e atualize o status na aba anterior ou entre aqui com a chave da compra. Se já pagou, não faça outra compra.');
  show('return-note', true);
}
if (params.has('ref') || params.has('pagamento')) history.replaceState(null, '', location.pathname);
window.addEventListener('pagehide', () => exit(''));
window.addEventListener('pageshow', event => { if (event.persisted) exit('Entre novamente.'); });
void document.fonts.ready.then(renderPoster);
void run('catalog', 'catalog-status', loadCatalog);
