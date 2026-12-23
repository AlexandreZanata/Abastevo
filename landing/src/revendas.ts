import {
  canBuy, check, date, decimal, kmLabel, money, object, parseAmount, parseComparison, parseProposal,
  parseStatus, report, stripeURL, summary, unit, until, validID, validName, yearLabel,
  type Comparison, type Fuel, type Proposal, type Status, type Vehicle,
} from './revendas-model.js';
import { draw, pdf, png } from './revendas-file.js';
import {
  accountKey, accountKeyError, call, checked, CLOCK, copyKey, Failure, failure, fieldError, focusField, guard, keyWarning,
  nameError, Notice, refusedField, statusLine, tidyName, username, usernameError, type Action,
} from './account-forms.js';

const el = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const input = (id: string) => el<HTMLInputElement>(id);
const link = (id: string) => el<HTMLAnchorElement>(id);
const show = (id: string, visible: boolean) => { el(id).hidden = !visible; };
const text = (id: string, value: string) => { el(id).textContent = value; };
const focus = (id: string) => { el(id).focus({ preventScroll: true }); el(id).scrollIntoView({ block: 'start' }); };
const onClick = (id: string, action: () => void) => { el(id).onclick = action; };
const fields = el<HTMLFormElement>('compare');
const card = el<HTMLCanvasElement>('card');
const brand = input('brand');
const sample: Comparison = {
  km: 1000, years: 3,
  a: { name: 'Hatch 1.0', fuel: 'gasolina', price: 640, efficiency: 1250 },
  b: { name: 'Hatch elétrico', fuel: 'eletrico', price: 100, efficiency: 625 },
};
type Proof = { family_id: string; access_token: string };
let session: Proof | undefined;
let status: Status | undefined;
let sales: boolean | undefined;
let expires = 0;
let expiryTimer = 0;
let busy: AbortController | undefined;
let comparison: Comparison | undefined;
let shared: Proposal | undefined;
let issued: Proposal | undefined;
let image: File | undefined;
let touched = false;

const line = statusLine('account-message');
const say = line.say;
const warnKey = keyWarning();
const request = (route: string, data?: object, signal?: AbortSignal, keepalive = false) =>
  call(route, data, { credentials: 'omit', signal, keepalive });
const read = (route: string) => call('revendas/' + route, undefined, { credentials: 'omit', limit: 12000 });

function clearCopy(prefix: string) {
  show(prefix + '-fallback', false);
  el(prefix + '-fallback').querySelector('textarea')!.value = '';
  text(prefix + '-message', '');
}

function clearFiles() {
  issued = undefined;
  image = undefined;
  show('output', false);
  show('share', false);
  input('public-link').value = '';
  link('whatsapp').removeAttribute('href');
  text('output-caption', '');
  card.setAttribute('aria-label', 'Proposta de comparação');
  card.getContext('2d')?.clearRect(0, 0, card.width, card.height);
  clearCopy('file');
}

async function copy(prefix: 'file' | 'free', value: string) {
  const current = prefix === 'file' ? issued : comparison;
  clearCopy(prefix);
  let ok = false;
  try { await navigator.clipboard.writeText(value); ok = true; } catch { /* Manual fallback. */ }
  if (current !== (prefix === 'file' ? issued : comparison)) return;
  if (ok) text(prefix + '-message', 'Copiado.');
  else {
    const area = el(prefix + '-fallback').querySelector('textarea')!;
    area.value = value;
    show(prefix + '-fallback', true);
    area.focus();
    area.select();
  }
}

function review() {
  const c = comparison;
  text('review', c ? c.a.name + ' × ' + c.b.name + ' · ' + kmLabel(c.km) + ' · ' + yearLabel(c.years) :
    'Complete os dados da comparação antes de gerar a proposta.');
  input('issue').disabled = !c || !!busy;
  input('consent').checked = false;
}

function validate(): Comparison | undefined {
  let error = '';
  function field<T>(id: string, parse: (value: string) => T, message: string, empty: string, label = '') {
    const { value } = input(id);
    try {
      const result = parse(value);
      fieldError(id, '');
      return result;
    } catch {
      const line = value.trim() ? message : empty;
      fieldError(id, line);
      if (!error) error = label + line;
      return undefined;
    }
  }
  const km = field('km', raw => {
    check(/^\d{1,5}$/.test(raw) && Number(raw) > 0 && Number(raw) <= 30000);
    return Number(raw);
  }, 'Informe de 1 a 30.000 km por mês, sem ponto ou vírgula.', 'Digite quantos km você roda por mês, de 1 a 30.000.');
  function vehicle(key: 'a' | 'b'): Vehicle | undefined {
    const label = 'Veículo ' + key.toUpperCase() + ': ';
    const fuel = input(key + '-fuel').value as Fuel;
    text(key + '-price-label', 'Preço (R$/' + unit(fuel) + ')');
    text(key + '-eff-label', 'Consumo (km/' + unit(fuel) + ')');
    const typed = input(key + '-name').value;
    const name = field(key + '-name', raw => {
      const n = tidyName(raw);
      check(validName(n, false));
      return n;
    }, nameError(typed, 1, 60, "&.,'()+/:-"), 'Digite o nome do veículo.', label);
    const efficiency = field(key + '-eff', v => parseAmount(v, 30000),
      'Informe de 0,01 a 300,00 km/' + unit(fuel) + ', com até duas casas decimais.',
      'Digite quantos km o veículo faz com 1 ' + unit(fuel) + '.', label);
    const price = field(key + '-price', v => parseAmount(v, 9999),
      'Informe de R$ 0,01 a R$ 99,99 por ' + unit(fuel) + ', com até duas casas decimais.',
      'Digite o preço de 1 ' + unit(fuel) + '.', label);
    if (name && efficiency && price) return { name, fuel, efficiency, price };
  }
  const a = vehicle('a');
  const b = vehicle('b');
  text('invalid', error);
  if (km && a && b) return parseComparison({ km, years: Number(input('years').value), a, b });
}

function clearResults() {
  clearFiles();
  clearCopy('free');
  el('totals').replaceChildren();
  for (const id of ['gap', 'lower', 'label-a', 'label-b', 'km-tag', 'month-a', 'month-b']) text(id, '');
}

function update() {
  clearResults();
  comparison = validate();
  review();
  const c = comparison;
  show('fix', !c);
  show('numbers', !!c);
  input('copy-free').disabled = !c;
  if (shared) {
    const modified = JSON.stringify(shared.comparison) !== JSON.stringify(c);
    show('restore', modified);
    text('received-title', (modified ? 'Sua versão da simulação de ' : 'Proposta de ') + shared.brand +
      ' · ' + date(shared.created_at) + (modified ? '. A original não mudou.' : '. Teste os valores abaixo.'));
  }
  if (!c) return;
  const month = report(c, 1);
  text('km-tag', kmLabel(c.km));
  text('gap', money(month.gap));
  text('lower', month.lower ? 'a menos por mês no veículo ' + month.lower.toUpperCase() : 'de diferença no mês. Os gastos estimados são iguais.');
  for (const k of ['a', 'b'] as const) {
    text('label-' + k, k.toUpperCase() + ' · ' + c[k].name);
    text('month-' + k, money(month[k]) + '/mês');
    el('bar-' + k).setAttribute('width', String(100 * month[k] / Math.max(1, month.a, month.b)));
  }
  for (const n of new Set([1, 12, 12 * c.years])) {
    const totals = report(c, n);
    const row = document.createElement('tr');
    const heading = document.createElement('th');
    heading.scope = 'row';
    heading.textContent = n === 1 ? '1 mês' : yearLabel(n / 12);
    row.append(heading);
    for (const value of [totals.a, totals.b, totals.gap]) {
      const cell = document.createElement('td');
      cell.textContent = money(value).slice(3);
      row.append(cell);
    }
    el('totals').append(row);
  }
}

function fill(c: Comparison) {
  input('km').value = String(c.km);
  input('years').value = String(c.years);
  for (const k of ['a', 'b'] as const) {
    const v = c[k];
    input(k + '-name').value = v.name;
    input(k + '-fuel').value = v.fuel;
    input(k + '-eff').value = decimal(v.efficiency);
    input(k + '-price').value = decimal(v.price);
  }
  update();
}

fields.oninput = event => {
  touched = true;
  const id = (event.target as HTMLElement).id;
  if (id.endsWith('-fuel')) {
    // A gasoline input must never silently become a tariff or an ethanol yield.
    input(id[0] + '-eff').value = '';
    input(id[0] + '-price').value = '';
  }
  if (id !== 'km') text('form-hint-label', 'Use o rendimento e o preço do combustível escolhido.');
  update();
};
fields.onsubmit = event => {
  event.preventDefault();
  if (comparison) focus('resultado');
  else fields.querySelector<HTMLInputElement>('[aria-invalid=true]')?.focus();
};
onClick('copy-free', () => { if (comparison) void copy('free', summary(comparison)); });
onClick('reset', () => {
  touched = true;
  text('form-hint-label', 'Valores de exemplo. Ajuste o consumo e os preços.');
  fill(sample);
});
onClick('restore', () => { if (shared) fill(shared.comparison); });

async function openProposal(id: string) {
  const example = ' A simulação abaixo é apenas um exemplo.';
  show('received', true);
  show('received-retry', false);
  text('received-title', 'Carregando a proposta…');
  if (!validID(id)) {
    text('received-title', 'Este link está incompleto. Abra de novo o link ou o QR Code enviado pela loja.' + example);
    return;
  }
  try {
    const p = parseProposal(await read('proposals/' + id));
    check(id === p.id);
    if (Date.parse(p.expires_at) <= Date.now()) throw new Failure(404);
    shared = p;
    text('form-hint-label', 'Valores informados pela loja. Altere para testar sua rotina.');
  } catch (error) {
    if (error instanceof Failure && [400, 404, 410].includes(error.status)) {
      text('received-title', 'Este link pode ter expirado ou foi removido pela loja. Peça um novo.' + example);
      return;
    }
    text('received-title', 'A proposta não abriu. ' + failure(error) + example);
    show('received-retry', true);
    onClick('received-retry', () => void openProposal(id).then(() => { if (shared) fill(shared.comparison); }));
  }
}

async function loadPublic() {
  const args = new URLSearchParams(location.search);
  const id = args.get('p');
  const payment = args.get('pagamento');
  if (payment) {
    show('return', true);
    text('return', payment === 'portal' ?
      'Você voltou da Stripe. Atualize o status na aba anterior ou entre aqui com a chave da conta.' :
      'Aguarde a confirmação da Stripe. Atualize o status ou entre com sua chave. Se já pagou, não pague outra vez.');
    history.replaceState(null, '', location.pathname + '#account');
  }
  if (id !== null) await openProposal(args.getAll('p').length === 1 ? id : '');
  if (!touched) fill(shared?.comparison ?? sample);
  fields.inert = false;
  if (payment) el('account').scrollIntoView();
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
const generateForm = guard({
  brand: () => nameError(brand.value, 2, 50, "&.,'()-"),
  lock: checked('lock', 'Confirme o nome da loja para gerar a proposta.'),
  consent: checked('consent', 'Autorize a publicação para gerar o link.'),
});
const removeForm = guard({ 'old-url': () => {
  const url = input('old-url').value.trim();
  if (!url) return 'Cole o link da proposta que será removida.';
  const id = url.slice(-36);
  return validID(id) && url === 'https://abastevo.com.br/revendas/?p=' + id ? '' :
    'Cole o link completo da proposta, como https://abastevo.com.br/revendas/?p=…';
} });

function clearStripe() {
  link('stripe').removeAttribute('href');
  show('handoff', false);
  input('unpaid').checked = input('accept').checked = false;
}
function clearAccount() {
  status = undefined;
  clearFiles();
  clearStripe();
  brand.value = '';
  brand.readOnly = false;
  text('membership', '');
  input('old-url').value = '';
  for (const form of [purchaseForm, generateForm, removeForm]) form.clear();
  text('review', '');
  el('records').replaceChildren();
  for (const id of ['purchase', 'generate', 'history', 'manage']) show(id, false);
  input('lock').checked = input('consent').checked = false;
  text('go-store', 'Criar proposta da loja ↓');
}
/** Ends the session. Only leaving on purpose also erases the comparison. */
function exit(message: string, forget = false) {
  const proof = session;
  session = undefined;
  busy?.abort();
  busy = undefined;
  clearTimeout(expiryTimer);
  clearAccount();
  for (const id of ['new-key','key','username']) input(id).value = '';
  for (const form of [loginForm, createForm, createdForm]) form.clear();
  warnKey(false);
  input('saved').checked = input('agree').checked = false;
  el<HTMLDetailsElement>('signup').open = false;
  show('auth', true);
  show('member', false);
  show('created', false);
  text('alias', '');
  say(message);
  if (proof) {
    if (forget) fill(shared?.comparison ?? sample);
    void request('revendas/logout', proof, undefined, true).catch(() => {
      if (!session) say('Sessão local encerrada. Não foi possível confirmar a saída no servidor.');
    });
  }
  lockActions(false);
}

function lockActions(disabled: boolean) {
  for (const control of document.querySelectorAll<HTMLInputElement>(
    '.rv-account input:not(#new-key),.rv-account button:not(#logout),#history button,#history input,#compare input,#compare select,#compare button,#restore')) {
    control.disabled = disabled;
  }
  input('issue').disabled = disabled || !comparison;
  input('copy-free').disabled = disabled || !comparison;
}
function scheduleExpiry() {
  clearTimeout(expiryTimer);
  const end = status?.active ? Math.min(expires, Date.parse(status.end)) : expires;
  expiryTimer = window.setTimeout(() => exit('Sua sessão ou o período pago terminou. Entre de novo.'), Math.max(0, end - Date.now()));
}
const ACTIONS: Record<string, Action> = { create: 'create', purchase: 'checkout', manage: 'portal' };
function message(error: unknown, operation: string) {
  const status = error instanceof Failure ? error.status : 0;
  if (operation === 'generate') {
    if (status === 400) return 'O servidor não aceitou o nome da loja ou os dados da comparação. Confira os campos e tente de novo.';
    if (status === 403) return 'A assinatura não está ativa. Atualize o status para conferir o período pago.';
    if (status === 409) return 'O nome da loja deste período mudou em outro acesso. Atualize o status para ver o nome confirmado.';
    if (status !== 429) return 'Proposta não confirmada. Atualize o status e confira as propostas recentes antes de tentar outra vez.';
  }
  const text = failure(error, ACTIONS[operation]);
  if (session && ['login', 'created'].includes(operation)) return 'Você entrou, mas a assinatura não foi conferida. ' + text;
  return operation === 'created' ? text + ' Sua chave continua na tela.' : text;
}

type Task = (signal: AbortSignal) => Promise<void>;
async function run(operation: string, beside: string, action: Task) {
  if (busy) return;
  const controller = new AbortController();
  let refused = '';
  busy = controller;
  lockActions(true);
  line.beside(el(beside));
  const waiting = operation === 'generate' ? 'Preparando sua proposta…' : 'Aguarde…';
  say(waiting);
  try {
    await action(controller.signal);
    if (busy === controller && el('account-message').textContent === waiting) say('');
  } catch (error) {
    if (busy !== controller) return;
    if (error instanceof Failure && error.status === 401 && session) {
      exit('Sua sessão expirou. Entre de novo com a chave da conta.');
      el('account').scrollIntoView();
      return;
    }
    if (operation === 'generate' && error instanceof Failure && [403,409].includes(error.status)) {
      const typed = brand.value;
      clearAccount();
      brand.value = typed;
    }
    refused = refusedField(error);
    if (refused && input(refused).offsetParent) {
      say('');
      fieldError(refused, message(error, operation));
    } else {
      refused = '';
      say(message(error, operation), true);
    }
  } finally {
    if (busy === controller) {
      busy = undefined;
      lockActions(false);
      if (refused) focusField(refused);
    }
  }
}
function submit(id: string, form: { valid(): boolean }, action: Task) {
  el(id).onsubmit = event => {
    event.preventDefault();
    if (!busy && form.valid()) void run(id, id, action);
  };
}
function describe(s: Status) {
  if (s.active) {
    const note = s.cancelling || s.state === 'cancelled' ? ' Renovação cancelada.' :
      s.state === 'past_due' ? ' Verifique a cobrança na Stripe.' : '';
    return 'Plano ativo até ' + until(s.end) + '.' + note;
  }
  switch (s.state) {
    case 'none': return 'Você ainda não tem o plano Revendas.';
    case 'pending': return 'Compra iniciada. Se já pagou, não pague de novo. Aguarde a confirmação e atualize o status.';
    case 'processing': return 'Aguardando confirmação da Stripe. Atualize o status em alguns minutos.';
    case 'past_due': return 'Pagamento em atraso. Confira a cobrança na Stripe.';
    case 'cancelled': return 'Assinatura cancelada.';
    case 'reversed': return 'Acesso suspenso após reversão de cobrança. Procure o atendimento.';
    default: return 'Sem acesso ativo. Atualize o status da assinatura.';
  }
}
function offer() {
  show('purchase', !!status && !!sales && canBuy(status));
}
async function catalog() {
  show('sales-retry', false);
  try {
    const data = object(await read('catalog'));
    sales = data.sales === true && data.amount_centavos === 7990;
  } catch { sales = undefined; }
  const rest = ' A comparação gratuita e o acesso de assinantes continuam disponíveis.';
  text('sales', sales ? '' : (sales === false ? 'Novas assinaturas indisponíveis.' :
    'Não deu para conferir se as novas assinaturas estão abertas.') + rest);
  show('sales-retry', sales === undefined);
  offer();
}
onClick('sales-retry', () => {
  text('sales', 'Conferindo as novas assinaturas…');
  void catalog();
});
async function refresh(signal: AbortSignal) {
  check(session);
  // The panel on screen is replaced only when the answer arrives.
  const answer = parseStatus(await request('revendas/status', session, signal));
  const typed = brand.value;
  clearAccount();
  status = answer;
  show('return', false);
  scheduleExpiry();
  text('membership', describe(status));
  show('manage', status.can_manage);
  show('generate', status.active);
  if (status.active) {
    brand.value = status.brand || typed;
    brand.readOnly = !!status.brand;
    show('lock-label', !status.brand);
    input('lock').required = !status.brand;
    text('go-store', 'Gerar proposta ↓');
    review();
  }
  const pending = status.state === 'pending';
  input('unpaid').required = pending;
  show('retry', pending);
  text('checkout', pending ? 'Retomar assinatura' : 'Assinar por R$ 79,90/mês');
  offer();
  historyRows(status);
}
async function login(key: string, signal: AbortSignal) {
  const reply = object(await request('accounts/keys/login', { account_key: key, purpose: 'company_web' }, signal));
  const account = object(reply.account);
  const { family_id, account_id, access_token, access_expires_at } = object(reply.session);
  check(typeof family_id === 'string' && family_id && typeof access_token === 'string' && access_token);
  check(typeof account.account_id === 'string' && account.account_id === account_id);
  check(typeof access_expires_at === 'string' && Date.parse(access_expires_at) > 0);
  if (Date.parse(access_expires_at) <= Date.now()) {
    void request('revendas/logout', { family_id, access_token }, undefined, true).catch(() => { /* It ends on its own. */ });
    throw new Notice(CLOCK);
  }
  session = { family_id, access_token };
  expires = Date.parse(access_expires_at);
  scheduleExpiry();
  // The keys leave the page only now that they are known to work.
  input('key').value = input('new-key').value = '';
  warnKey(false);
  show('created', false);
  show('auth', false);
  show('member', true);
  text('alias', account.public_alias ? 'Conta · ' + account.public_alias : 'Conta conectada');
  await refresh(signal);
}
submit('login', loginForm, signal => login(accountKey(input('key').value), signal));
submit('create', createForm, async signal => {
  const name = username(input('username').value);
  const data = object(await request('accounts/keys', { username: name }, signal));
  check(data.username === name && typeof data.account_key === 'string' && !accountKeyError(data.account_key));
  input('username').value = '';
  input('new-key').value = data.account_key;
  input('saved').checked = false;
  warnKey(true);
  show('auth', false);
  show('created', true);
  say('Conta criada. Guarde a chave antes de continuar.');
  focus('new-key');
});
submit('created', createdForm, signal => login(input('new-key').value, signal));
onClick('copy-key', () => {
  line.beside(el('copy-key'));
  void copyKey('new-key').then(message => { if (!el('created').hidden) say(message); });
});
async function stripe(action: 'checkout' | 'portal', signal: AbortSignal) {
  check(session && status);
  const buy = action === 'checkout';
  check(buy ? sales && canBuy(status) && input('accept').checked &&
    (status.state !== 'pending' || input('unpaid').checked) : status.can_manage);
  const data = object(await request('revendas/' + action, session, signal));
  const href = stripeURL(data.url, action);
  clearStripe();
  link('stripe').href = href;
  text('stripe', buy ? 'Continuar na Stripe ↗' : 'Abrir portal da Stripe ↗');
  show('handoff', true);
  show('payment-help', buy);
  show('portal-help', !buy);
  show(buy ? 'purchase' : 'manage', false);
  link('stripe').setAttribute('aria-describedby', buy ? 'payment-help' : 'portal-help');
  link('stripe').focus();
}
submit('purchase', purchaseForm, signal => stripe('checkout', signal));
onClick('manage', () => void run('manage', 'member-actions', signal => stripe('portal', signal)));
onClick('refresh', () => void run('refresh', 'member-actions', refresh));
onClick('logout', () => exit('Você saiu da conta da loja.', true));
onClick('stripe', () => window.setTimeout(() => {
  // The new tab is open by now. The link goes away so nobody pays twice.
  const portal = !el('portal-help').hidden;
  clearStripe();
  show('manage', !!status?.can_manage);
  line.beside(el('handoff'));
  say(portal ? 'Portal aberto em outra aba. Depois, volte aqui e atualize o status.' :
    'Pagamento aberto em outra aba. Depois de pagar, volte aqui e atualize o status.');
}));

function validAccess() {
  if (!session || !status?.active || Math.min(expires, Date.parse(status.end)) <= Date.now()) {
    exit('A sessão ou o período pago terminou. Entre novamente.');
    return false;
  }
  return true;
}
function shareText(p: Proposal) {
  return p.brand + ' · Comparação de gastos\n' + summary(p.comparison) +
    '\nSimule com seus valores até ' + until(p.expires_at) + '\n' + p.url;
}
function present(p: Proposal) {
  clearFiles();
  draw(card, p);
  issued = p;
  card.setAttribute('aria-label', shareText(p));
  input('public-link').value = p.url;
  link('whatsapp').href = 'https://wa.me/?text=' + encodeURIComponent(shareText(p));
  text('output-caption', p.brand + ' · link válido até ' + until(p.expires_at));
  show('output', true);
  focus('output-title');
  if (typeof navigator.share === 'function' && typeof navigator.canShare === 'function') {
    void png(card).then(blob => {
      const file = new File([blob], 'proposta.png', { type: blob.type });
      if (issued === p && navigator.canShare({ files: [file] })) {
        image = file;
        show('share', true);
      }
    }).catch(() => { /* Downloads and the text link remain available. */ });
  }
}
brand.oninput = () => {
  input('lock').checked = input('consent').checked = false;
};
submit('generate', generateForm, async signal => {
  if (!validAccess()) return;
  const name = tidyName(brand.value);
  check(session && status && comparison && input('consent').checked);
  check(status.brand ? name === status.brand : input('lock').checked);
  clearFiles();
  const p = parseProposal(await request('revendas/proposals', { ...session, brand: name, comparison, consent: true }, signal));
  check(p.brand === name && JSON.stringify(p.comparison) === JSON.stringify(comparison));
  check(Date.parse(p.expires_at) > Date.now() && validAccess());
  brand.value = status.brand = name;
  brand.readOnly = true;
  show('lock-label', false);
  input('lock').required = false;
  status.proposals = [p, ...status.proposals.filter(previous => previous.id !== p.id)].slice(0, 30);
  historyRows(status);
  review();
  say('Proposta criada e adicionada às propostas recentes.');
  present(p);
});

async function withProposal(action: (p: Proposal) => Promise<void>) {
  const p = issued;
  if (!p || !validAccess()) return;
  if (Date.parse(p.expires_at) <= Date.now()) {
    clearFiles();
    say('O link expirou. Gere uma nova proposta.', true);
    return;
  }
  try { await action(p); }
  catch (error) {
    if (p === issued && !(error instanceof DOMException && error.name === 'AbortError')) {
      text('file-message', 'Não foi possível concluir. Tente outra opção de envio ou copie o link.');
    }
  }
}
for (const type of ['pdf', 'png']) {
  onClick(type, () => void withProposal(async p => {
    const blob = type === 'pdf' ? pdf(card, p.url) : await png(card);
    if (p !== issued) return;
    const download = document.createElement('a');
    const url = URL.createObjectURL(blob);
    download.href = url;
    download.download = 'abastevo-revendas-' + date(p.created_at).replaceAll('/', '-') + '.' + type;
    document.body.append(download);
    download.click();
    download.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 60000);
  }));
}
onClick('copy-link', () => void withProposal(p => copy('file', p.url)));
onClick('copy-text', () => void withProposal(p => copy('file', shareText(p))));
onClick('share', () => void withProposal(async () => {
  if (image) await navigator.share({ files: [image] });
}));

function revoke(id: string, fromURL = false) {
  if (!window.confirm('Remover o link e desativar o QR Code? Não será possível desfazer.')) return;
  void run('revoke', fromURL ? 'remove-old' : 'records', async signal => {
    check(session && validID(id));
    await request('revendas/revoke', { ...session, id }, signal);
    clearFiles();
    if (shared?.id === id) {
      shared = undefined;
      show('received', false);
      history.replaceState(null, '', location.pathname);
      text('form-hint-label', 'Valores de exemplo. Ajuste o consumo e os preços.');
      fill(sample);
    }
    await refresh(signal);
    say((fromURL ? 'Se o link pertencia a esta conta, foi removido.' : 'Link removido.') +
      ' Cópias já enviadas não são apagadas.');
  });
}
el('remove-old').onsubmit = event => {
  event.preventDefault();
  if (!busy && removeForm.valid()) revoke(input('old-url').value.trim().slice(-36), true);
};
function historyRows(s: Status) {
  const container = el('records');
  container.replaceChildren();
  show('history', true);
  for (const p of s.proposals) {
    const row = document.createElement('article');
    const label = document.createElement('h3');
    label.textContent = p.comparison.a.name + ' × ' + p.comparison.b.name;
    const meta = document.createElement('p');
    meta.textContent = p.brand + ' · ' + date(p.created_at) + ' · ' + kmLabel(p.comparison.km) +
      ' · até ' + until(p.expires_at);
    const actions = document.createElement('div');
    actions.className = 'rv-actions';
    const open = document.createElement('a');
    open.href = p.url;
    open.target = '_blank';
    open.rel = 'noopener noreferrer';
    open.textContent = 'Ver link público ↗';
    actions.append(open);
    if (s.active && Date.parse(p.expires_at) > Date.now()) {
      const restore = document.createElement('button');
      restore.type = 'button';
      restore.textContent = 'Reabrir proposta';
      restore.onclick = () => {
        if (!validAccess()) return;
        shared = undefined;
        show('received', false);
        history.replaceState(null, '', location.pathname);
        text('form-hint-label', 'Valores da proposta de ' + date(p.created_at) + '.');
        fill(p.comparison);
        present(p);
      };
      actions.append(restore);
    }
    const remove = document.createElement('button');
    remove.type = 'button';
    remove.textContent = 'Remover link';
    remove.onclick = () => revoke(p.id);
    actions.append(remove);
    row.append(label, meta, actions);
    container.append(row);
  }
}
window.addEventListener('pagehide', () => exit('', true));
window.addEventListener('pageshow', event => {
  if (event.persisted) {
    exit('Entre novamente para acessar a área da loja.');
    void catalog();
  }
});
show('auth', true);
void catalog();
void loadPublic();
