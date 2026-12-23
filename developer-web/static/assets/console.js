/* Self-service Abastevo API Developer Console (/developers/console/).
 * Auth reuses the existing /v1/accounts/keys/login flow (same as Revendas).
 * Session tokens live exclusively in memory — never localStorage or cookies.
 */
(() => {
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
  function open(name) {
    page = name;
    draw();
    statusBanner('');
    byId(page).querySelector('h2').focus({ preventScroll: true });
    window.scrollTo(0, 0);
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
    el.textContent = msg;
  }

  async function apiJSON(url, body, allowAnonymous = false) {
    const opts = {
      method: body ? 'POST' : 'GET',
      credentials: 'omit',
      cache: 'no-store',
      referrerPolicy: 'no-referrer',
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
    };
    const res = await fetch(url, opts);
    if (res.status === 204) return null;
    const data = await res.json().catch(() => null);
    if (!res.ok) {
      const code = (data && data.error && data.error.code) || ('http_' + res.status);
      const err = new Error(code);
      err.status = res.status;
      err.code = code;
      if (!allowAnonymous && res.status === 401) {
        session = null;
        renderSignedOut();
      }
      throw err;
    }
    return data;
  }

  async function devPost(op, extra = {}) {
    if (!session) throw new Error('unauthorized');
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
        setText('terms-preview-text', terms.text);
      }
    } catch {
      statusBanner('A API comercial ainda não está habilitada neste ambiente (ANPFUEL_DATA_API_ENABLED=false). Use o Playground para explorar os contratos.', 'warn');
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
        byId('btn-create-ws').disabled = !freeSignupEnabled;
        if (!freeSignupEnabled) {
          statusBanner('Cadastro self-service temporariamente fechado neste ambiente.', 'warn');
        }
        return;
      }
      statusBanner('Erro ao consultar workspace: ' + err.code, 'err');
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

    const [keysRes, usage, billing] = await Promise.all([
      devPost('keys/list'),
      devPost('usage/read'),
      devPost('billing/status'),
    ]);

    renderKeys((keysRes && keysRes.keys) || []);
    renderUsage(usage);
    renderBilling(billing);
  }

  function renderKeys(keys) {
    const body = byId('keys-tbody');
    body.textContent = '';
    if (keys.length === 0) {
      const tr = document.createElement('tr');
      const td = document.createElement('td');
      td.colSpan = 5;
      td.className = 'muted';
      td.textContent = 'Nenhuma chave emitida ainda. Crie sua primeira chave acima.';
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
        revBtn.addEventListener('click', async () => {
          try {
            await devPost('keys/revoke', { key_id: k.id });
            statusBanner('Chave revogada imediatamente.', 'info');
            await refreshDashboard();
          } catch (err) {
            statusBanner('Falha ao revogar chave: ' + err.code, 'err');
          }
        });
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

  byId('form-login')?.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    statusBanner('');
    const raw = byId('login-key').value.trim().replace(/[ _-]/g, '');
    byId('login-key').value = '';
    try {
      const reply = await apiJSON('/v1/accounts/keys/login', { account_key: raw, purpose: 'company_web' }, true);
      session = { family_id: reply.session.family_id, access_token: reply.session.access_token };
      draw();
      await refreshDashboard();
      const title = document.querySelector(currentWorkspace ? `#${page} h2` : '#panel-onboarding h2');
      title?.focus({ preventScroll: true });
      window.scrollTo(0, 0);
    } catch (err) {
      statusBanner('Falha no login (' + err.code + '). Verifique sua chave de conta Abastevo.', 'err');
    }
  });

  byId('form-create-account')?.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    statusBanner('');
    const username = byId('signup-username').value.trim().toLowerCase();
    try {
      const data = await apiJSON('/v1/accounts/keys', { username }, true);
      byId('created-account-key').value = data.account_key;
      show('created-account-box', true);
      statusBanner('Conta criada! Guarde sua chave de conta em local seguro e use-a acima para entrar.', 'info');
    } catch (err) {
      statusBanner('Não foi possível criar conta (' + err.code + ').', 'err');
    }
  });

  byId('form-workspace')?.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    if (!terms) {
      statusBanner('Termos indisponíveis no momento.', 'err');
      return;
    }
    if (!byId('ws-terms-check').checked) {
      statusBanner('Confirme a leitura dos Termos de Uso da Abastevo API.', 'warn');
      return;
    }
    try {
      await devPost('workspace/create', {
        name: byId('ws-input-name').value.trim(),
        cnpj: byId('ws-input-cnpj').value.trim(),
        use_case: byId('ws-input-usecase').value,
        terms_version: terms.version,
        terms_sha256: terms.sha256,
      });
      page = 'chaves';
      await refreshDashboard();
      statusBanner('Workspace criado. Emita a sua primeira chave.', 'info');
    } catch (err) {
      statusBanner('Erro ao criar workspace: ' + err.code, 'err');
    }
  });

  byId('form-issue-key')?.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    show('issued-key-box', false);
    const label = byId('key-label').value.trim();
    const allowlistRaw = byId('key-allowlist').value.trim();
    const allowlist = allowlistRaw ? allowlistRaw.split(',').map((s) => s.trim()).filter(Boolean) : [];
    const scopes = [];
    document.querySelectorAll('input[name="scope"]:checked').forEach((c) => scopes.push(c.value));
    try {
      const res = await devPost('keys/issue', { label, scopes, ip_allowlist: allowlist, expires_days: 365 });
      byId('issued-key-secret').value = res.bearer;
      show('issued-key-box', true);
      byId('key-label').value = '';
      byId('key-allowlist').value = '';
      await refreshDashboard();
    } catch (err) {
      statusBanner('Erro ao emitir chave: ' + err.code, 'err');
    }
  });

  byId('btn-copy-secret')?.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(byId('issued-key-secret').value);
      setText('btn-copy-secret', 'Copiado!');
    } catch {
      byId('issued-key-secret').select();
    }
  });

  document.querySelectorAll('[data-upgrade-plan]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      try {
        const res = await devPost('billing/checkout', { plan_code: btn.dataset.upgradePlan });
        if (res && res.url && res.url.startsWith('https://buy.stripe.com/')) {
          window.location.assign(res.url);
        }
      } catch (err) {
        statusBanner('Checkout indisponível: ' + err.code, 'err');
      }
    });
  });

  byId('btn-portal')?.addEventListener('click', async () => {
    try {
      const res = await devPost('billing/portal');
      if (res && res.url && res.url.startsWith('https://billing.stripe.com/')) {
        window.location.assign(res.url);
      }
    } catch (err) {
      statusBanner('Portal de cobrança indisponível: ' + err.code, 'err');
    }
  });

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
