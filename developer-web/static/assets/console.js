/* Self-service Abastevo API Developer Console (/developers/console/).
 * Auth reuses the existing /v1/accounts/keys/login flow (same as Revendas).
 * Session tokens live exclusively in memory — never localStorage or cookies.
 */
(() => {
  const forms = globalThis.consoleForms;
  const TIMEOUT_MS = 20000;
  const byId = (id) => document.getElementById(id);
  const show = (id, on) => { const n = byId(id); if (n) n.hidden = !on; };
  const setText = (id, value) => { const n = byId(id); if (n) n.textContent = value; };

  let session = null; // { family_id, access_token }
  let terms = null;   // { version, sha256, text }
  let salesEnabled = false;
  let freeSignupEnabled = false;
  let currentWorkspace = null;

  // Signed in, the console wears the frame of the portals: black strip, black
  // menu and one page at a time (B-BR-PORTAL-04). The address keeps the page.
  const nav = byId('console-nav');
  const links = [...document.querySelectorAll('#console-nav a[data-page]')];
  const START = links[0].dataset.page;
  let page = '';

  function draw() {
    document.body.classList.toggle('portal', Boolean(session));
    document.querySelector('.portal-bar').hidden = !session;
    nav.hidden = !session;
    show('console-title', !session);
    for (const link of links) {
      link.hidden = !currentWorkspace;
      byId(link.dataset.page).hidden = !currentWorkspace || link.dataset.page !== page;
      if (currentWorkspace && link.dataset.page === page) link.setAttribute('aria-current', 'page');
      else link.removeAttribute('aria-current');
    }
    show('ws-plan-line', Boolean(currentWorkspace));
    document.dispatchEvent(new CustomEvent('portal:reset'));
  }
  const asked = () => links.find((link) => link.hash === location.hash)?.dataset.page || START;
  /** The page that just opened starts at its title. */
  function focusPage() {
    document.querySelector(currentWorkspace ? `#${page} h2` : '#panel-onboarding h2').focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }
  function open(name) {
    page = name;
    draw();
    statusBanner('');
    focusPage();
  }
  for (const link of links) link.addEventListener('click', (event) => {
    event.preventDefault();
    if (link.dataset.page !== page) history.pushState(null, '', link.hash);
    open(link.dataset.page);
  });
  window.addEventListener('popstate', () => { if (currentWorkspace) open(asked()); });

  function statusBanner(msg, kind = 'info') {
    const el = byId('console-banner');
    if (!el) return;
    el.hidden = !msg;
    el.className = 'notice' + (kind === 'err' ? ' notice-err' : kind === 'warn' ? ' notice-warn' : '');
    el.setAttribute('role', kind === 'err' ? 'alert' : 'status');
    el.textContent = msg;
    if (msg && kind === 'err') el.scrollIntoView({ block: 'nearest' });
  }

  /** Shows a field message below its input, or clears it. Returns true while there is an error. */
  function fieldError(id, message) {
    const line = byId(id + '-error');
    line.textContent = message;
    line.hidden = !message;
    byId(id).toggleAttribute('data-invalid', Boolean(message));
    if (message) byId(id).setAttribute('aria-invalid', 'true');
    else byId(id).removeAttribute('aria-invalid');
    return Boolean(message);
  }

  /** Keeps a button busy while its request runs, so a second click sends nothing. */
  async function busy(button, label, work) {
    if (button.disabled) return;
    const text = button.textContent;
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
    button.textContent = label;
    // Signing out drops the answer that is on its way, so it frees the button too.
    let release;
    const signedOut = new Promise((resolve) => { release = resolve; });
    document.addEventListener('abastevo:signed-out', release, { once: true });
    try {
      await Promise.race([work(), signedOut]);
    } finally {
      document.removeEventListener('abastevo:signed-out', release);
      button.disabled = false;
      button.removeAttribute('aria-busy');
      button.textContent = text;
    }
  }

  let pressed = false;
  const follow = (event) => { pressed = event.type === 'pointerdown'; };
  for (const type of ['pointerdown', 'pointerup', 'pointercancel']) document.addEventListener(type, follow, true);
  /** Runs once the click that is under way has ended: a message that shows up
   * between press and release moves the button away and the click is lost. */
  function afterPress(work) {
    if (pressed) document.addEventListener('pointerup', () => setTimeout(work), { once: true });
    else setTimeout(work);
  }

  /**
   * One form: its fields are checked here first, each message sits below its
   * field, and a refusal shows beside the button that caused it. The server
   * code in `refused` names the field a refusal belongs to.
   */
  function onSubmit(formId, { rules, label, action, refused = {}, send }) {
    const form = byId(formId);
    if (!form) return;
    const formError = byId(formId + '-error');
    for (const [id, rule] of Object.entries(rules)) {
      const field = byId(id);
      const recheck = () => { if (field.hasAttribute('data-invalid')) fieldError(id, rule()); };
      field.addEventListener('input', recheck);
      field.addEventListener('change', () => afterPress(() => { if (field.type !== 'checkbox' && field.value) fieldError(id, rule()); else recheck(); }));
    }
    form.addEventListener('submit', async (ev) => {
      ev.preventDefault();
      const button = form.querySelector('button[type="submit"]');
      if (button.disabled) return;
      statusBanner('');
      formError.textContent = '';
      const wrong = Object.entries(rules).filter(([id, rule]) => fieldError(id, rule())).map(([id]) => byId(id));
      if (wrong.length > 0) {
        (wrong[0].matches('input') ? wrong[0] : wrong[0].querySelector('input')).focus();
        return;
      }
      await busy(button, label, async () => {
        try {
          await send();
        } catch (err) {
          const message = forms.failure(err, action);
          if (refused[err.code]) {
            fieldError(refused[err.code], message);
            byId(refused[err.code]).focus();
          } else if (form.closest('[hidden]')) statusBanner(message, 'err');
          else formError.textContent = message;
        }
      });
    });
  }

  async function apiJSON(url, body, allowAnonymous = false) {
    const opts = {
      method: body ? 'POST' : 'GET',
      credentials: 'omit',
      cache: 'no-store',
      referrerPolicy: 'no-referrer',
      signal: AbortSignal.timeout?.(TIMEOUT_MS),
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    };
    const res = await fetch(url, opts);
    if (res.status === 204) return null;
    const data = await res.json().catch((err) => {
      if (res.ok) throw err;
      return null;
    });
    if (!res.ok) {
      const code = (data && data.error && data.error.code) || ('http_' + res.status);
      const err = new Error(code);
      err.status = res.status;
      err.code = code;
      err.retryAfter = res.headers.get('Retry-After');
      if (!allowAnonymous && res.status === 401) {
        session = null;
        renderSignedOut();
      }
      throw err;
    }
    return data;
  }

  async function devPost(op, extra = {}) {
    if (!session) throw Object.assign(new Error('unauthorized'), { status: 401, code: 'developer.unauthorized' });
    const owner = session;
    const data = await apiJSON('/v1/developer/' + op, { ...session, ...extra });
    // An answer for somebody who has signed out goes nowhere: it may hold a key.
    return session === owner ? data : new Promise(() => {});
  }

  function renderSignedOut() {
    document.dispatchEvent(new CustomEvent('abastevo:signed-out'));
    show('panel-auth', true);
    show('panel-onboarding', false);
    show('panel-workspace', false);
    currentWorkspace = null;
    setText('ws-name', '');
    page = '';
    draw();
    // Both keys are shown once, and never to the next person on this page.
    for (const name of ['created-account', 'issued-key']) show(name + '-box', false);
    for (const id of ['created-account-key', 'issued-key-secret']) byId(id).value = '';
  }

  async function loadCatalogAndTerms() {
    try {
      const [cat, t] = await Promise.all([
        apiJSON('/v1/developer/billing/catalog', null, true),
        apiJSON('/v1/developer/terms', null, true),
      ]);
      salesEnabled = Boolean(cat && cat.sales);
      freeSignupEnabled = Boolean(cat && cat.free_signup);
      terms = t;
      if (terms) {
        setText('terms-version-label', terms.version);
        setText('terms-sha-label', terms.sha256);
        renderTerms(terms.text);
      }
    } catch {
      statusBanner('O serviço da Abastevo API não respondeu. Tente de novo em alguns minutos. O Playground continua disponível.', 'warn');
    }
  }

  /** Same words as the accepted text; only the layout changes. */
  function renderTerms(text) {
    const body = byId('terms-body');
    const add = (tag, value, className = '') => {
      const node = document.createElement(tag);
      node.textContent = value;
      if (className) node.className = className;
      body.appendChild(node);
    };
    const parsed = forms.parseTerms(text);
    body.textContent = '';
    if (!parsed) {
      add('p', text, 'terms-plain');
      return;
    }
    add('p', parsed.title, 'terms-title');
    for (const { number, heading, body: words } of parsed.items) {
      add('h4', `${number}. ${heading}`);
      add('p', words);
    }
  }

  async function refreshDashboard() {
    show('panel-auth', false);
    try {
      currentWorkspace = await devPost('workspace/read');
    } catch (err) {
      if (err.status === 404) {
        currentWorkspace = null;
        draw();
        show('panel-onboarding', true);
        show('panel-workspace', false);
        if (!terms) await loadCatalogAndTerms();
        byId('btn-create-ws').disabled = Boolean(terms) && !freeSignupEnabled;
        if (terms && !freeSignupEnabled) {
          statusBanner('O cadastro de novos workspaces está fechado no momento.', 'warn');
        }
        return;
      }
      if (session) show('panel-auth', !currentWorkspace);
      statusBanner(forms.failure(err), 'err');
      return;
    }
    show('panel-onboarding', false);
    show('panel-workspace', true);
    if (!page) page = asked();
    draw();
    setText('ws-name', currentWorkspace.name);
    setText('ws-id', currentWorkspace.workspace_id);
    setText('ws-plan', currentWorkspace.plan_code.toUpperCase());
    setText('ws-state', currentWorkspace.state);

    // One panel that fails does not hide the others.
    const panels = await Promise.allSettled([
      devPost('keys/list').then((res) => renderKeys((res && res.keys) || [])),
      devPost('usage/read').then(renderUsage),
      devPost('billing/status').then(renderBilling),
    ]);
    const failed = panels.find((panel) => panel.status === 'rejected');
    if (failed) statusBanner(`Parte do painel não carregou. ${forms.failure(failed.reason)}`, 'err');
  }

  function renderKeys(keys) {
    const body = byId('keys-tbody');
    body.textContent = '';
    if (keys.length === 0) {
      const tr = document.createElement('tr');
      const td = document.createElement('td');
      td.colSpan = 5;
      td.className = 'muted';
      td.textContent = 'Nenhuma chave emitida ainda. Crie a primeira no formulário abaixo.';
      tr.appendChild(td);
      body.appendChild(tr);
      return;
    }
    for (const k of keys) {
      const tr = document.createElement('tr');
      const cells = [
        k.label,
        k.state,
        (k.scopes || []).join(', '),
        (k.expires_at || '').slice(0, 10),
      ];
      cells.forEach((txt) => {
        const td = document.createElement('td');
        td.textContent = txt;
        tr.appendChild(td);
      });
      const actTd = document.createElement('td');
      if (k.state === 'ACTIVE') {
        const revBtn = document.createElement('button');
        revBtn.type = 'button';
        revBtn.className = 'btn btn-danger btn-sm';
        revBtn.textContent = 'Revogar';
        revBtn.addEventListener('click', () => busy(revBtn, 'Revogando…', async () => {
          try {
            await devPost('keys/revoke', { key_id: k.id });
            statusBanner('Chave revogada imediatamente.', 'info');
            await refreshDashboard();
          } catch (err) {
            statusBanner(forms.failure(err, 'revoke'), 'err');
          }
        }));
        actTd.appendChild(revBtn);
      } else {
        actTd.textContent = '—';
      }
      tr.appendChild(actTd);
      body.appendChild(tr);
    }
  }

  function renderUsage(u) {
    if (!u) return;
    setText('usage-summary', `${u.calls_used.toLocaleString('pt-BR')} / ${u.calls_limit.toLocaleString('pt-BR')} consultas neste ciclo`);
    setText('usage-rate', `${u.rate_limit_per_min} req/min (burst ${u.burst}) · Máx. ${u.max_active_keys} chaves ativas`);
    const chart = byId('usage-chart');
    if (!chart) return;
    chart.textContent = '';
    const byDay = new Map();
    for (const pt of u.daily || []) {
      byDay.set(pt.day, (byDay.get(pt.day) || 0) + pt.calls);
    }
    const entries = [...byDay.entries()].sort().slice(-14);
    if (entries.length === 0) {
      const p = document.createElement('p');
      p.className = 'muted';
      p.textContent = 'Nenhuma chamada registrada neste ciclo ainda.';
      chart.appendChild(p);
      return;
    }
    const maxVal = Math.max(1, ...entries.map((e) => e[1]));
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns, 'svg');
    svg.setAttribute('viewBox', '0 0 560 120');
    svg.setAttribute('width', '100%');
    svg.setAttribute('height', '120');
    svg.setAttribute('preserveAspectRatio', 'xMinYMid');
    svg.setAttribute('role', 'img');
    svg.setAttribute('aria-label', 'Gráfico de chamadas diárias');
    const step = 560 / entries.length;
    entries.forEach(([day, calls], i) => {
      const h = Math.max(4, Math.round((calls / maxVal) * 86));
      const rect = document.createElementNS(ns, 'rect');
      rect.setAttribute('x', String(i * step + 4));
      rect.setAttribute('y', String(96 - h));
      rect.setAttribute('width', String(Math.min(40, Math.max(8, step - 8))));
      rect.setAttribute('height', String(h));
      rect.setAttribute('rx', '4');
      rect.setAttribute('fill', '#000000');
      const title = document.createElementNS(ns, 'title');
      title.textContent = `${day}: ${calls} chamada(s)`;
      rect.appendChild(title);
      svg.appendChild(rect);
    });
    chart.appendChild(svg);
  }

  function renderBilling(b) {
    if (!b) return;
    setText('billing-state', `Plano atual: ${b.plan.toUpperCase()} · Estado: ${b.state}${b.cancelling ? ' (cancelamento agendado)' : ''}`);
    byId('btn-portal').hidden = !b.can_manage;
    document.querySelectorAll('[data-upgrade-plan]').forEach((btn) => {
      btn.disabled = !salesEnabled;
    });
    if (!salesEnabled) {
      setText('billing-note', 'Vendas online estão em modo fechado neste ambiente. Solicite acesso beta via suporte.');
    } else {
      setText('billing-note', 'Checkout seguro hospedado pelo Stripe (cartão recorrente).');
    }
  }

  onSubmit('form-login', {
    rules: { 'login-key': () => forms.accountKeyError(byId('login-key').value) },
    label: 'Entrando…',
    refused: { 'account.key-invalid': 'login-key', 'account.bad-body': 'login-key' },
    send: async () => {
      const key = forms.accountKey(byId('login-key').value);
      const reply = await apiJSON('/v1/accounts/keys/login', { account_key: key, purpose: 'company_web' }, true);
      byId('login-key').value = '';
      session = { family_id: reply.session.family_id, access_token: reply.session.access_token };
      draw();
      await refreshDashboard();
      focusPage();
    },
  });

  onSubmit('form-create-account', {
    rules: { 'signup-username': () => forms.usernameError(byId('signup-username').value) },
    label: 'Criando conta…',
    action: 'account',
    refused: {
      'account.username-taken': 'signup-username',
      'account.username-invalid': 'signup-username',
      'account.bad-body': 'signup-username',
    },
    send: async () => {
      const data = await apiJSON('/v1/accounts/keys', { username: forms.username(byId('signup-username').value) }, true);
      byId('created-account-key').value = data.account_key;
      byId('signup-username').value = '';
      show('created-account-box', true);
      byId('created-account-key').focus();
      statusBanner('Conta criada! Guarde a chave em local seguro e use-a em "Entrar com chave de conta Abastevo".', 'info');
    },
  });

  onSubmit('form-workspace', {
    rules: {
      'ws-input-name': () => forms.workspaceNameError(byId('ws-input-name').value),
      'ws-input-cnpj': () => forms.cnpjError(byId('ws-input-cnpj').value),
      'ws-terms-check': () => (byId('ws-terms-check').checked ? '' : 'Leia os termos e marque o aceite para continuar.'),
    },
    label: 'Criando workspace…',
    action: 'workspace',
    refused: {},
    send: async () => {
      if (!terms) {
        await loadCatalogAndTerms();
        byId('ws-terms-check').checked = false;
        fieldError('ws-terms-check', terms
          ? 'Os termos carregaram agora. Leia e marque o aceite para continuar.'
          : 'Os termos não carregaram. Tente de novo em alguns minutos.');
        return;
      }
      const accepted = terms.sha256;
      let done = 'Workspace criado. Emita a sua primeira chave.';
      try {
        await devPost('workspace/create', {
          name: byId('ws-input-name').value.trim(),
          cnpj: byId('ws-input-cnpj').value.trim(),
          use_case: byId('ws-input-usecase').value,
          terms_version: terms.version,
          terms_sha256: accepted,
        });
      } catch (err) {
        if (err.code === 'developer.invalid_input') await loadCatalogAndTerms();
        if (terms.sha256 !== accepted) {
          byId('ws-terms-check').checked = false;
          fieldError('ws-terms-check', 'Os termos mudaram agora. Leia e marque o aceite de novo.');
          return;
        }
        // An earlier try that got no answer may have created it: open it.
        if (err.code !== 'developer.conflict') throw err;
        done = 'Esta conta já tinha um workspace. Ele está aberto aqui.';
      }
      page = 'chaves';
      statusBanner(done, 'info');
      await refreshDashboard();
      focusPage();
    },
  });

  const chosenScopes = () => [...document.querySelectorAll('input[name="scope"]:checked')].map((box) => box.value);

  byId('key-quickstart').addEventListener('click', () => {
    const station = byId('key-scopes').querySelector('input[value="stations.read"]');
    for (const box of byId('key-scopes').querySelectorAll('input[name="scope"]')) box.checked = box === station;
    fieldError('key-scopes', '');
    (byId('key-label').value ? station : byId('key-label')).focus();
  });

  onSubmit('form-issue-key', {
    rules: {
      'key-label': () => forms.labelError(byId('key-label').value),
      // The server reads an empty list as "every scope", which is not what the person chose.
      'key-scopes': () => (chosenScopes().length > 0 ? '' : 'Marque pelo menos um escopo.'),
      'key-allowlist': () => forms.allowlistError(byId('key-allowlist').value),
    },
    label: 'Emitindo chave…',
    action: 'key',
    send: async () => {
      show('issued-key-box', false);
      const res = await devPost('keys/issue', {
        label: byId('key-label').value.trim(),
        scopes: chosenScopes(),
        ip_allowlist: forms.allowlist(byId('key-allowlist').value),
        expires_days: 365,
      }).catch((err) => {
        if (!err.status) void refreshDashboard();
        throw err;
      });
      byId('issued-key-secret').value = res.bearer;
      setText('btn-copy-secret', 'Copiar');
      show('issued-key-box', true);
      // The box sits above the form, and the key shows only once.
      byId('issued-key-secret').focus();
      byId('key-label').value = '';
      byId('key-allowlist').value = '';
      await refreshDashboard();
    },
  });

  function openStripe(button, op, body, prefix) {
    return busy(button, 'Abrindo…', async () => {
      statusBanner('');
      try {
        const res = await devPost(op, body);
        if (!res?.url?.startsWith(prefix)) throw new Error('unexpected address');
        window.location.assign(res.url);
      } catch (err) {
        statusBanner(forms.failure(err, op), 'err');
      }
    });
  }

  byId('btn-copy-secret')?.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(byId('issued-key-secret').value);
      setText('btn-copy-secret', 'Copiado!');
    } catch {
      byId('issued-key-secret').select();
    }
  });

  document.querySelectorAll('[data-upgrade-plan]').forEach((btn) => {
    // The backend answers the same payment link until it is paid, so trying again never charges twice.
    btn.addEventListener('click', () => openStripe(btn, 'billing/checkout', { plan_code: btn.dataset.upgradePlan }, 'https://buy.stripe.com/'));
  });

  byId('btn-portal')?.addEventListener('click', () => openStripe(byId('btn-portal'), 'billing/portal', {}, 'https://billing.stripe.com/'));

  byId('btn-logout')?.addEventListener('click', async () => {
    try { await devPost('logout'); } catch { /* ignore */ }
    session = null;
    renderSignedOut();
    statusBanner('Sessão encerrada.', 'info');
  });

  // A calculation in the freight panel used part of the monthly quota.
  document.addEventListener('abastevo:usage-changed', async () => {
    try { renderUsage(await devPost('usage/read')); } catch { /* the next refresh shows it */ }
  });

  // The search of the frame reads the pages once, before any record arrives.
  // Its module runs before this event: the document is still loading.
  document.addEventListener('DOMContentLoaded', () => document.dispatchEvent(new CustomEvent('portal:ready')));
  loadCatalogAndTerms();
})();
