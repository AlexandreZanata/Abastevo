import {
  accountKey, accountKeyError, call, CLOCK, copyKey, Failure, failure, keyWarning,
  Notice, username, usernameError, type Action,
} from './account-forms.js';

interface Proof { family_id: string; access_token: string }
type Operation = 'compare' | 'opportunities';
interface Analysis<T> { month: string; rows: T[] }
interface Membership {
  state: string; active: boolean; cancelling: boolean; can_manage: boolean;
  start: string; end: string; free_limit: number; free_remaining: number;
  free_used: number; free_renews_at: string;
}

function check(ok: unknown): asserts ok {
  if (!ok) throw new Failure(502, 'unexpected');
}

function object(value: unknown): Record<string, unknown> {
  check(value && typeof value === 'object' && !Array.isArray(value));
  return value as Record<string, unknown>;
}

export function membership(value: unknown): Membership {
  const status = object(value);
  check(typeof status.state === 'string' &&
    ['free', 'pending', 'processing', 'active', 'cancelled', 'past_due', 'reversed'].includes(status.state));
  for (const field of ['active', 'cancelling', 'can_manage']) check(typeof status[field] === 'boolean');
  for (const field of ['start', 'end', 'free_renews_at']) {
    const date = status[field];
    check(typeof date === 'string' && (date === '' && !status.active && field !== 'free_renews_at' || Number.isFinite(Date.parse(date))));
  }
  const { free_remaining: remaining, free_used: used, free_limit: limit } = status;
  check(limit === 10 && typeof remaining === 'number' && typeof used === 'number' &&
    Number.isInteger(remaining) && remaining >= 0 && Number.isInteger(used) && used >= 0 && remaining + used === limit);
  check(!status.active || status.can_manage);
  return value as Membership;
}

// Stripe can include private tokens in both the query and the fragment.
// Accept only the two hosted destinations returned by our server.
export function hostedSession(raw: unknown, kind: 'checkout' | 'portal'): string {
  check(typeof raw === 'string' && !/[\s\\]/.test(raw));
  const url = new URL(raw);
  check(url.protocol === 'https:' && !url.username && !url.password && !url.port);
  if (kind === 'checkout') {
    check(url.hostname === 'checkout.stripe.com' && /^\/[a-z]\/pay\/cs_[a-zA-Z0-9_]+$/.test(url.pathname));
  } else {
    check(url.hostname === 'billing.stripe.com' && /^\/p\/session(?:\/[a-zA-Z0-9_-]+)?$/.test(url.pathname));
  }
  return url.href;
}

function element<K extends keyof HTMLElementTagNameMap>(tag: K, text = '', cls = '') {
  const item = document.createElement(tag);
  if (text) item.textContent = text;
  if (cls) item.className = cls;
  return item;
}

function button(text: string, submit = false) {
  const item = element('button', text);
  item.type = submit ? 'submit' : 'button';
  return item;
}

function field(form: HTMLFormElement, text: string, type = 'text') {
  const label = element('label');
  const input = element('input');
  input.type = type;
  if (type === 'checkbox') label.className = 'ma-check';
  else {
    input.autocomplete = 'off';
    input.autocapitalize = 'none';
    input.spellcheck = false;
  }
  if (type === 'checkbox') label.append(input, text);
  else label.append(text, input);
  form.append(label);
  return input;
}

function link(text: string, href: string) {
  const a = element('a', text);
  a.rel = 'noopener noreferrer';
  a.target = '_blank';
  a.href = href;
  return a;
}

const utcDate = (iso: string) => new Date(iso).toLocaleDateString('pt-BR', { timeZone: 'UTC' });
const api = 'market/pro/';
const expired = 'A sessão terminou. Entre novamente com a chave da conta.';

export function mountAccount(root: HTMLElement, onSession: (active: boolean) => void) {
  root.classList.add('market-account');
  const intro = element('div', '', 'ma-intro');
  const heading = element('h2', 'Teste grátis, sem cartão');
  const free = 'Faça 10 análises por mês com sua conta Abastevo. Repetir a mesma consulta no mês não gasta outra análise.';
  const summary = element('p', free);
  const offer = element('p', '', 'ma-plan');
  const price = element('strong', 'Mercado Pro · R$ 49,90/mês');
  const availability = element('span');
  offer.append(price, availability);
  const details = element('p', '', 'ma-links');
  details.append(link('Plano e cancelamento', '/termos/#mercado-pro'), link('Uso dos dados', '/privacidade/#mercado-pro'));
  intro.append(heading, summary, offer, details);
  const panel = element('div', '', 'ma-panel');
  const auth = element('div');
  const tabs = element('div', '', 'ma-tabs');
  const sign = button('Entrar');
  const signup = button('Criar conta');
  tabs.append(sign, signup);
  const login = element('form');
  const key = field(login, 'Chave da conta', 'password');
  key.placeholder = 'Cole sua chave de 32 caracteres';
  login.append(button('Entrar com a chave', true));

  const create = element('form');
  const name = field(create, 'Nome de usuário');
  name.placeholder = 'De 3 a 20 letras e números';
  const consent = field(create, 'Li e aceito os termos de uso e a política de privacidade.', 'checkbox');
  const policies = element('p', '', 'ma-links');
  policies.append(link('Termos de uso', '/termos/'), link('Privacidade', '/privacidade/'));
  create.append(policies, button('Criar conta grátis', true));
  auth.append(tabs, login, create);
  const created = element('form');
  created.append(element('strong', 'Guarde a chave em um lugar seguro. Ela só aparece agora.'));
  const generated = field(created, 'Chave de acesso');
  generated.readOnly = true;
  generated.id = 'market-new-key';
  const copy = button('Copiar chave');
  created.append(copy);
  const saved = field(created, 'Guardei minha chave de acesso.', 'checkbox');
  created.append(button('Entrar e testar grátis', true));
  created.hidden = true;

  const member = element('div');
  member.hidden = true;
  const badge = element('strong');
  const balance = element('p', '', 'ma-balance');
  const actions = element('div', '', 'ma-actions');
  const update = button('Atualizar status');
  const manage = button('Gerenciar assinatura');
  const logout = button('Sair');
  actions.append(update, manage, logout);
  const purchase = element('form', '', 'ma-purchase');
  const accept = field(purchase, 'Aceito a cobrança de R$ 49,90 por mês, com renovação automática até o cancelamento.', 'checkbox');
  const buy = button('Assinar Mercado Pro', true);
  purchase.append(buy);
  const handoff = link('', '');
  handoff.removeAttribute('href');
  handoff.className = 'ma-handoff';
  member.append(badge, balance, actions, purchase, handoff);
  const note = element('p', '', 'ma-note');
  note.setAttribute('role', 'status');
  note.setAttribute('aria-live', 'polite');
  panel.append(auth, created, member, note);
  root.replaceChildren(intro, panel);

  let proof: Proof | undefined;
  let state: Membership | undefined;
  let sales: boolean | 'loading' | 'unknown' = 'loading';
  let running: AbortController | undefined;
  let sessionEnd = 0;
  let epoch = 0;
  let latestRead = 0;
  const warn = keyWarning();
  const say = (value: string, bad = false) => {
    note.textContent = value;
    note.toggleAttribute('data-error', bad);
  };
  const request = (path: string, body?: object) => call(path, body, { credentials: 'same-origin', signal: running?.signal });
  const showSignIn = (show: boolean) => {
    login.hidden = !show;
    create.hidden = show;
    sign.setAttribute('aria-pressed', String(show));
    signup.setAttribute('aria-pressed', String(!show));
    say('');
  };
  const clearLink = () => {
    handoff.removeAttribute('href');
    handoff.hidden = true;
    accept.checked = false;
  };
  function render() {
    const s = state;
    manage.hidden = !s?.can_manage;
    purchase.hidden = !s || sales !== true || s.active || !['free', 'pending', 'cancelled'].includes(s.state) || !handoff.hidden;
    heading.textContent = s?.active ? 'Mercado Pro ativo' : proof ? 'Sua conta Abastevo' : 'Teste grátis, sem cartão';
    summary.textContent = s?.active ? 'Explore o mapa e compare cidades sem limite mensal de análises.' : free;
    if (sales === 'loading') availability.textContent = 'Consultando disponibilidade…';
    else if (sales === 'unknown') availability.textContent = 'Não foi possível consultar o plano. Atualize a página para tentar de novo.';
    else availability.textContent = sales
        ? 'Sem limite mensal de análises. Cancele a renovação na Stripe quando quiser.'
        : 'Novas assinaturas estão pausadas. O acesso gratuito continua disponível.';
    offer.hidden = !!s?.active;
    intro.hidden = !created.hidden;
    if (!s) {
      balance.textContent = '';
      return;
    }
    if (s.active) {
      balance.textContent = 'Acesso até ' + utcDate(s.end) + (s.cancelling || s.state === 'cancelled' ? ', sem renovação.' : '.');
      if (s.state === 'past_due') balance.textContent += ' Confira o pagamento na Stripe.';
    } else {
      const warnings: Record<string, string> = {
        pending: 'Se já pagou, aguarde a confirmação e atualize o status.',
        processing: 'Aguardando confirmação do pagamento.',
        reversed: 'Pagamento revertido. Confira a cobrança na Stripe.',
        past_due: 'Pagamento em atraso. Atualize a forma de pagamento na Stripe.',
      };
      balance.textContent = 'Saldo de ' + s.free_remaining + ' de ' + s.free_limit + ' análises. Renovação em ' +
        utcDate(s.free_renews_at) + ' (UTC). ' + (warnings[s.state] ?? '');
    }
    buy.textContent = s.state === 'pending' ? 'Retomar pagamento' : 'Assinar Mercado Pro';
  }

  function revoke(p: Proof) {
    void call(api + 'logout', p, { credentials: 'same-origin', keepalive: true }).catch(() => { /* Session also expires on the server. */ });
  }
  function exit(message: string) {
    if (proof) revoke(proof);
    epoch++;
    running?.abort();
    running = undefined;
    window.clearTimeout(sessionEnd);
    proof = state = undefined;
    warn(false);
    clearLink();
    for (const input of root.querySelectorAll('input')) {
      if (input.type !== 'checkbox') input.value = '';
      input.checked = false;
    }
    busy(false);
    member.hidden = created.hidden = true;
    auth.hidden = false;
    showSignIn(true);
    onSession(false);
    render();
    say(message);
  }

  async function refresh() {
    const session = proof;
    if (!session) return;
    const read = ++latestRead;
    const result = membership(await request(api + 'status', session));
    if (proof !== session || read !== latestRead) return;
    state = result;
    if (state.can_manage || state.active) clearLink();
    render();
  }
  function busy(value: boolean) {
    for (const item of panel.querySelectorAll<HTMLInputElement | HTMLButtonElement>('button,input')) {
      if (item !== logout) item.disabled = value;
    }
    panel.setAttribute('aria-busy', String(value));
  }
  async function run(action: Action, work: () => Promise<void>) {
    if (running) return;
    const job = new AbortController();
    running = job;
    busy(true);
    say('Aguarde…');
    try {
      await work();
      if (running === job && note.textContent === 'Aguarde…') say('');
    } catch (error) {
      if (running !== job) return;
      if (proof && error instanceof Failure && error.status === 401) exit(expired);
      else say(failure(error, action), true);
    } finally {
      if (running === job) {
        running = undefined;
        busy(false);
      }
    }
  }

  async function enter(value: string) {
    const generation = epoch;
    const data = object(await request('accounts/keys/login', { account_key: accountKey(value), purpose: 'company_web' }));
    const owner = object(data.account);
    const { family_id, access_token, account_id, access_expires_at } = object(data.session);
    check(typeof family_id === 'string' && family_id && typeof access_token === 'string' && access_token);
    check(typeof account_id === 'string' && account_id && owner.account_id === account_id && typeof access_expires_at === 'string');
    const next = { family_id, access_token };
    const lifetime = Date.parse(access_expires_at) - Date.now();
    if (generation !== epoch || !Number.isFinite(lifetime) || lifetime <= 0) {
      revoke(next);
      throw new Notice(CLOCK);
    }
    proof = next;
    sessionEnd = window.setTimeout(() => exit(expired), Math.min(lifetime, 2147483647));
    warn(false);
    key.value = name.value = generated.value = '';
    auth.hidden = created.hidden = true;
    member.hidden = false;
    badge.textContent = typeof owner.public_alias === 'string' && owner.public_alias ? 'Conta · ' + owner.public_alias : 'Conta conectada';
    render();
    onSession(true);
    await refresh();
  }

  async function stripe(kind: 'checkout' | 'portal') {
    const current = proof;
    check(current && state && (kind === 'portal' ? state.can_manage : sales === true && !state.active && accept.checked && !purchase.hidden));
    const result = object(await request(api + kind, current));
    if (current !== proof) return;
    const href = hostedSession(result.url, kind);
    handoff.textContent = kind === 'portal' ? 'Abrir portal da Stripe ↗' : 'Continuar na Stripe ↗';
    handoff.href = href;
    purchase.hidden = true;
    handoff.hidden = false;
    handoff.focus();
    say('A Stripe abre em outra aba. Depois, volte para atualizar o status.');
  }
  handoff.onclick = () => window.setTimeout(() => {
    if (!proof) return;
    clearLink();
    say('Depois de concluir na Stripe, atualize o status aqui.');
  }, 0);
  const submit = (form: HTMLFormElement, action: Action, work: () => Promise<void>) => {
    form.onsubmit = event => { event.preventDefault(); void run(action, work); };
  };
  submit(login, '', async () => {
    const invalid = accountKeyError(key.value);
    if (invalid) throw new Notice(invalid);
    await enter(key.value);
  });
  submit(create, 'create', async () => {
    const invalid = usernameError(name.value);
    if (invalid) throw new Notice(invalid);
    if (!consent.checked) throw new Notice('Leia e aceite os termos para criar sua conta.');
    const user = username(name.value);
    const data = object(await request('accounts/keys', { username: user }));
    check(data.username === user && typeof data.account_key === 'string' && !accountKeyError(data.account_key));
    generated.value = data.account_key;
    saved.checked = false;
    warn(true);
    auth.hidden = true;
    created.hidden = false;
    render();
    say('Conta criada. Copie a chave antes de continuar.');
  });
  submit(created, '', async () => {
    if (!saved.checked) throw new Notice('Confirme que você guardou a chave para continuar.');
    await enter(generated.value);
  });
  submit(purchase, 'checkout', async () => {
    if (!accept.checked) throw new Notice('Confirme o valor e a renovação mensal antes de assinar.');
    await stripe('checkout');
  });
  copy.onclick = () => void copyKey(generated.id).then(text => { if (!created.hidden) say(text); });
  sign.onclick = () => { showSignIn(true); key.focus(); };
  signup.onclick = () => { showSignIn(false); name.focus(); };
  logout.onclick = () => exit('Você saiu da conta.');
  update.onclick = () => void run('', refresh);
  manage.onclick = () => void run('portal', () => stripe('portal'));
  window.addEventListener('pagehide', () => exit(''));
  showSignIn(true);
  clearLink();
  render();
  const params = new URLSearchParams(location.search);
  if (params.has('pagamento')) {
    say('Você voltou da Stripe. Atualize o status na aba anterior ou entre com a chave da compra. Se já pagou, não pague de novo.');
    history.replaceState(null, '', location.pathname + location.hash);
  }
  void request(api + 'catalog').then(value => {
    const c = object(value);
    check(c.amount_centavos === 4990 && c.currency === 'BRL' && c.interval === 'month' && c.free_limit === 10);
    check(typeof c.sales === 'boolean');
    sales = c.sales;
    render();
  }).catch(() => {
    sales = 'unknown';
    render();
  });

  function signIn() {
    if (!created.hidden) generated.focus();
    else if (proof) update.focus();
    else { showSignIn(true); key.focus(); }
    root.scrollIntoView({ block: 'nearest' });
  }

  async function analyze<T>(operation: Operation, query: unknown): Promise<Analysis<T>> {
    const current = proof;
    if (!current) {
      signIn();
      throw new Notice('Entre na conta para fazer a análise grátis.');
    }
    check(operation === 'compare' || operation === 'opportunities');
    try {
      const response = await fetch('/v1/' + api + operation, {
        method: 'POST', credentials: 'same-origin', cache: 'no-store', redirect: 'error', referrerPolicy: 'no-referrer',
        headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + current.access_token, 'X-Abastevo-Family': current.family_id },
        body: JSON.stringify(query), signal: AbortSignal.timeout(16000),
      });
      const body = object(await response.json());
      if (!response.ok) {
        const code = (body.error as { code?: unknown } | undefined)?.code;
        throw new Failure(response.status, typeof code === 'string' ? code : '', Number(response.headers.get('Retry-After')) || 0);
      }
      check(typeof body.month === 'string' && Array.isArray(body.rows) && body.rows.length);
      if (proof !== current) throw new Notice(expired);
      void refresh().catch(error => {
        if (proof !== current) return;
        if (error instanceof Failure && error.status === 401) exit(expired);
        else say('A análise foi feita. Atualize o status para conferir seu saldo.', true);
      });
      return { month: body.month, rows: body.rows as T[] };
    } catch (error) {
      if (proof !== current) throw new Notice(expired);
      if (error instanceof Failure && error.status === 401) {
        exit(expired);
        throw new Notice(expired);
      }
      if (error instanceof Failure && error.code === 'market-pro.quota') {
        throw new Notice('As 10 análises grátis deste mês acabaram. Repita uma consulta já feita ou ' +
          (sales === true ? 'confira o plano Pro.' : 'aguarde a renovação do saldo.'));
      }
      throw new Notice(failure(error));
    }
  }
  return { analyze, signIn };
}
