import {
  canCheckout, check, parseCatalog, parseEdition, parseStatus, record, referralCode,
  stripeURL, summary, validBrand, type City, type Edition, type Status,
} from './pauta-model.js';
import { drawCard } from './pauta-card.js';
import {
  accountKey, accountKeyError, call, checked, CLOCK, copyKey, Failure, failure, fieldError, focusField, guard, keyWarning,
  nameError, Notice, refusedField, statusLine, tidyName, username, usernameError, type Action,
} from './account-forms.js';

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
let loading = false;

const account = statusLine('account-status');
const warnKey = keyWarning();
const request = (path: string, payload?: object, keepalive = false) =>
  call(path, payload, { credentials: 'same-origin', signal: keepalive ? undefined : busy?.signal, keepalive });

function codeError(required: boolean): string {
  if (!code.value.trim()) return required ? 'Digite o código que você recebeu.' : '';
  return referralCode(code.value) ? '' : 'O código tem de 4 a 24 letras, números ou hifens. Confira ou apague o campo para continuar.';
}
const loginForm = guard({ key: () => accountKeyError(input('key').value) });
const createForm = guard({
  username: () => usernameError(input('username').value),
  agree: checked('agree', 'Leia os termos e marque o aceite para continuar.'),
});
const createdForm = guard({ saved: checked('saved', 'Copie a chave e confirme que ela está guardada para continuar.') });
const purchaseForm = guard({
  unpaid: checked('unpaid', 'Confirme que a compra anterior não foi paga. Se já pagou, atualize o status.'),
  accept: checked('accept', 'Marque o aceite do valor e da renovação mensal para continuar.'),
});
const editForm = guard({
  brand: () => nameError(brand.value, 2, 40, "&.,'()-"),
  lock: checked('lock', 'Confirme a cidade e a marca para gerar a edição.'),
});
const referralForm = guard({
  code: () => codeError(true),
  consent: checked('consent', 'Autorize o cookie para salvar o código neste navegador.'),
});

// Without a code there is nothing to correct: the code is optional.
code.addEventListener('input', () => { if (!code.value.trim()) fieldError('code', ''); });

const ACTIONS: Record<string, Action> = { create: 'create', purchase: 'checkout', manage: 'portal' };
function message(error: unknown, id: string): string {
  const status = error instanceof Failure ? error.status : 0;
  if (id === 'edit') {
    if (status === 400) return 'O servidor não aceitou a marca ou a cidade. Confira os campos e tente de novo.';
    if (status === 403) return 'A assinatura não está ativa. Atualize o status para conferir o período pago.';
    if (status === 409) return 'A pesquisa ou a seleção da conta mudou. Atualize a pesquisa e o status antes de confirmar de novo.';
  }
  const text = failure(error, ACTIONS[id]);
  if (session && ['login', 'created'].includes(id)) return 'Você entrou, mas a assinatura não foi conferida. ' + text;
  return id === 'created' ? text + ' Sua chave continua na tela.' : text;
}

function setBusy(controller?: AbortController) {
  busy = controller;
  for (const control of actions) control.disabled = !!controller;
}

/** A refused code is corrected in its own field, which starts closed. */
function refuseCode(error: string) {
  element<HTMLDetailsElement>('referral').open = true;
  fieldError('code', error);
}

async function run(id: string, output: string, perform: () => Promise<void>, beside = '') {
  if (busy) return;
  const controller = new AbortController();
  let refused = '';
  setBusy(controller);
  const waiting = id === 'edit' ? 'Preparando sua edição…' : id === 'refresh' ? 'Conferindo a assinatura…' : 'Aguarde…';
  if (beside) account.beside(element(beside));
  const say = (value: string, error = false) => {
    if (output === 'account-status') return account.say(value, error);
    text(output, value);
    element(output).toggleAttribute('data-error', error);
  };
  element(output).setAttribute('data-waiting', '');
  say(waiting);
  try {
    await perform();
    if (busy === controller && element(output).textContent === waiting) say('');
  } catch (error) {
    if (busy !== controller) return;
    if (error instanceof Failure && error.status === 401 && session) {
      exit('Sua sessão expirou. Entre de novo com a chave da conta.');
      element('conta').scrollIntoView();
      return;
    }
    if (id === 'edit' && error instanceof Failure && [403, 409].includes(error.status)) {
      const typed = brand.value;
      clearAccess();
      brand.value = typed;
      text('membership', message(error, id));
      element('membership').setAttribute('data-error', '');
      show('reload', true);
      element('conta').scrollIntoView();
    }
    refused = refusedField(error);
    if (error instanceof Failure && error.status === 400 && code.value.trim() && ['purchase', 'remember'].includes(id)) {
      say('');
      refuseCode('Este código não foi aceito. Confira ou apague o campo para continuar.');
      refused = 'code';
    } else if (refused && input(refused).offsetParent) {
      say('');
      fieldError(refused, message(error, id));
    } else {
      refused = '';
      say(message(error, id), true);
    }
  } finally {
    element(output).removeAttribute('data-waiting');
    if (busy === controller) {
      setBusy();
      if (refused) focusField(refused);
    }
  }
}

function onSubmit(id: string, form: { valid(): boolean }, handler: () => Promise<void>, output = 'account-status') {
  element(id).addEventListener('submit', event => {
    event.preventDefault();
    if (!busy && form.valid()) void run(id, output, handler, output === 'account-status' ? id : '');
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
  element('membership').removeAttribute('data-error');
  text('issue-status', '');
  text('lock-message', '');
  editForm.clear();
  purchaseForm.clear();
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
  for (const form of [loginForm, createForm, createdForm, referralForm]) form.clear();
  warnKey(false);
  text('member-name', '');
  text('referral-status', '');
  show('created', false);
  show('member', false);
  element<HTMLDetailsElement>('signup').open = false;
  show('suggestion', false);
  suggested = '';
  show('auth', true);
  account.say(message);
  if (old) void request('pauta/logout', old, true).catch(() => {
    if (!session) account.say('Você saiu deste navegador. Não foi possível confirmar o encerramento no servidor.');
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
  text('lock-message', 'Confirmo ' + c.name + ' (' + c.uf + ') e a marca “' + (tidyName(brand.value) || '…') +
    '”. A marca e as cidades escolhidas ficam fixas até o fim deste período mensal.');
  element('issue-status').removeAttribute('data-error');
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

/** Opens on a city already chosen for this period. */
function pinCity() {
  const pinned = status?.cities.find(id => catalog?.cities.some(c => c.id === id));
  if (pinned && !status?.cities.includes(city.value)) city.value = pinned;
}

// The survey loads apart from the account box: a slow list never holds a login.
async function loadCatalog() {
  if (loading) return;
  loading = true;
  const before = status;
  const previous = city.value;
  clearHandoff();
  catalog = undefined;
  configureOffer();
  preview();
  show('reload', false);
  show('catalog-skeleton', true);
  const output = element('catalog-status');
  output.removeAttribute('data-error');
  output.setAttribute('data-waiting', '');
  text('catalog-status', 'Carregando a pesquisa da ANP…');
  try {
    catalog = parseCatalog(await call('pauta/catalog', undefined, { credentials: 'same-origin' }));
    city.replaceChildren(...catalog.cities.map(c => new Option(c.name + ' · ' + c.uf, c.id)));
    const preferred = [previous, ...(status?.cities ?? []), '5103403'].find(id => catalog?.cities.some(c => c.id === id));
    if (preferred) city.value = preferred;
    if (status !== before) pinCity();
    text('catalog-status', !catalog.cities.length ? 'Sem pesquisa recente com cobertura suficiente. Tente novamente mais tarde.' :
      catalog.sales ? '' : 'Novas assinaturas indisponíveis no momento. Você pode consultar os preços ou acessar uma assinatura existente.');
  } catch (error) {
    text('catalog-status', 'A pesquisa não carregou. ' + failure(error));
    output.setAttribute('data-error', '');
  } finally {
    loading = false;
    show('catalog-skeleton', false);
    output.removeAttribute('data-waiting');
    configureOffer();
    preview();
    show('reload', !catalog?.cities.length);
  }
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
  // The panel on screen is replaced only when the answer arrives.
  const answer = parseStatus(await request('pauta/status', session));
  const typed = brand.value;
  clearAccess();
  status = answer;
  expire();
  text('membership', describe(status));
  text('checkout', status.state === 'pending' ? 'Retomar assinatura' : 'Assinar por R$ 49,90/mês');
  input('unpaid').required = status.state === 'pending';
  show('retry', status.state === 'pending');
  show('manage', status.can_manage);
  if (status.active) {
    brand.value = status.brand || typed;
    brand.readOnly = !!status.brand;
    pinCity();
  }
  configureOffer();
  preview();
}

async function login(value: string) {
  const data = record(await request('accounts/keys/login', { account_key: value, purpose: 'company_web' }));
  const owner = record(data.account);
  const { family_id, access_token, access_expires_at, account_id } = record(data.session);
  check(typeof family_id === 'string' && family_id && typeof access_token === 'string' && access_token);
  check(typeof access_expires_at === 'string' && Date.parse(access_expires_at) > 0);
  check(typeof owner.account_id === 'string' && owner.account_id === account_id);
  if (Date.parse(access_expires_at) <= Date.now()) {
    void request('pauta/logout', { family_id, access_token }, true).catch(() => { /* It ends on its own. */ });
    throw new Notice(CLOCK);
  }
  session = { family_id, access_token };
  expiresAt = Date.parse(access_expires_at);
  expire();
  // The keys leave the page only now that they are known to work.
  input('key').value = input('new-key').value = '';
  warnKey(false);
  show('auth', false);
  show('created', false);
  show('member', true);
  text('member-name', owner.public_alias ? 'Conta · ' + owner.public_alias : 'Conta conectada');
  await refresh();
}

async function stripe(mode: 'checkout' | 'portal') {
  check(session && status);
  const checkout = mode === 'checkout';
  check(checkout ? canCheckout(status) && catalog?.sales && catalog.cities.length && input('accept').checked : status.can_manage);
  if (checkout && status.state === 'pending') check(input('unpaid').checked);
  const referral = catalog?.affiliates ? referralCode(code.value) : '';
  const data = record(await request('pauta/' + mode, checkout ? { ...session, code: referral } : session));
  const href = stripeURL(data.url, mode);
  clearHandoff();
  anchor('stripe').href = href;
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
  await request('pauta/referral', consent ? { consent, code: referralCode(code.value) } : { consent });
  referralForm.clear();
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
  const label = tidyName(brand.value);
  check(validBrand(label));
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
element('reload').onclick = () => void loadCatalog();
element('logout').onclick = () => exit('Você saiu desta conta.');
element('refresh').onclick = () => void run('refresh', 'account-status', refresh, 'member-actions');
element('manage').onclick = () => void run('manage', 'account-status', () => stripe('portal'), 'manage');
element('stripe').onclick = () => void window.setTimeout(() => {
  // The new tab is open by now. The link goes away so nobody pays twice.
  const portal = !element('portal-help').hidden;
  clearHandoff();
  show('manage', !!status?.can_manage);
  account.beside(element('handoff'));
  account.say(portal ? 'Portal aberto em outra aba. Depois, volte aqui e atualize o status.' :
    'Pagamento aberto em outra aba. Depois de pagar, volte aqui e atualize o status.');
});
element('copy-key').onclick = () => {
  account.beside(element('copy-key'));
  void copyKey('new-key').then(value => { if (!element('created').hidden) account.say(value); });
};
element('remember').onclick = () => {
  if (!busy && referralForm.valid()) void run('remember', 'referral-status', () => referral(true));
};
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
onSubmit('edit', editForm, generate, 'issue-status');
onSubmit('purchase', { valid() {
  const wrong = catalog?.affiliates ? codeError(false) : '';
  if (!purchaseForm.valid()) return false;
  if (!wrong) return true;
  refuseCode(wrong);
  focusField('code');
  return false;
} }, () => stripe('checkout'));
onSubmit('login', loginForm, () => login(accountKey(input('key').value)));
onSubmit('created', createdForm, () => login(input('new-key').value));
onSubmit('create', createForm, async () => {
  const name = username(input('username').value);
  const data = record(await request('accounts/keys', { username: name }));
  check(data.username === name && typeof data.account_key === 'string' && !accountKeyError(data.account_key));
  input('username').value = '';
  input('new-key').value = data.account_key;
  input('saved').checked = false;
  warnKey(true);
  show('auth', false);
  show('created', true);
  account.say('Conta criada. Guarde a chave antes de continuar.');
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
void loadCatalog();
