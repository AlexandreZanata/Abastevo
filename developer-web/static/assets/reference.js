/* Self-hosted OpenAPI 3.1 interactive reference (zero external CDN). */
(() => {
  const listEl = document.getElementById('ref-list');
  const filterEl = document.getElementById('ref-filter');
  const tagEl = document.getElementById('ref-tag');
  const langEl = document.getElementById('ref-lang');
  const statusEl = document.getElementById('ref-status');
  if (!listEl) return;

  let spec = null;

  function el(tag, attrs = {}, text = '') {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k === 'className') node.className = v;
      else node.setAttribute(k, v);
    }
    if (text) node.textContent = text;
    return node;
  }

  function snippet(lang, method, path, authed) {
    const url = 'https://api.abastevo.com.br' + path.replace(/\{([^}]+)\}/g, '<$1>');
    const authHeader = authed ? 'Authorization: Bearer $ABASTEVO_API_KEY' : '';
    switch (lang) {
      case 'ts':
        return [
          `const res = await fetch('${url}'${authed ? ", {\n  headers: { Authorization: `Bearer ${process.env.ABASTEVO_API_KEY}` }\n}" : ''});`,
          `if (!res.ok) throw new Error(\`HTTP \${res.status}\`);`,
          'const data = await res.json();',
          'console.log(data);',
        ].join('\n');
      case 'py':
        return [
          'import os, httpx',
          `r = httpx.${method.toLowerCase()}("${url}"${authed ? ', headers={"Authorization": f"Bearer {os.environ[\'ABASTEVO_API_KEY\']}"}' : ''}, timeout=10)`,
          'r.raise_for_status()',
          'print(r.json())',
        ].join('\n');
      case 'go':
        return [
          `req, _ := http.NewRequest("${method}", "${url}", nil)`,
          authed ? 'req.Header.Set("Authorization", "Bearer "+os.Getenv("ABASTEVO_API_KEY"))' : '// Sandbox endpoint requires no key',
          'resp, err := http.DefaultClient.Do(req)',
          'if err != nil { log.Fatal(err) }',
          'defer resp.Body.Close()',
        ].join('\n');
      case 'cs':
        return [
          'using var client = new HttpClient();',
          authed ? 'client.DefaultRequestHeaders.Authorization = new("Bearer", Environment.GetEnvironmentVariable("ABASTEVO_API_KEY"));' : '// Sandbox endpoint requires no key',
          `var body = await client.GetStringAsync("${url}");`,
          'Console.WriteLine(body);',
        ].join('\n');
      default:
        return authed
          ? `curl -sS "${url}" \\\n  -H "${authHeader}"`
          : `curl -sS "${url}"`;
    }
  }

  function render() {
    if (!spec) return;
    const q = (filterEl?.value || '').trim().toLowerCase();
    const tag = tagEl?.value || '';
    const lang = langEl?.value || 'curl';
    listEl.textContent = '';
    let count = 0;

    for (const [path, item] of Object.entries(spec.paths || {})) {
      for (const method of ['get', 'post', 'put', 'patch', 'delete']) {
        const op = item[method];
        if (!op) continue;
        const opTag = (op.tags && op.tags[0]) || 'General';
        if (tag && opTag !== tag) continue;
        const hay = `${method} ${path} ${op.summary || ''} ${op.description || ''} ${opTag}`.toLowerCase();
        if (q && !hay.includes(q)) continue;
        count++;

        const authed = !(Array.isArray(op.security) && op.security.length === 0);
        const det = el('details', { className: 'endpoint' });
        const sum = el('summary');
        sum.appendChild(el('span', { className: `pill pill-${method}` }, method.toUpperCase()));
        sum.appendChild(el('code', {}, path));
        sum.appendChild(el('span', { className: 'muted' }, op.summary || op.operationId || ''));
        det.appendChild(sum);

        if (op.description) {
          det.appendChild(el('p', {}, op.description));
        }
        const meta = el('p', { className: 'muted' });
        meta.textContent = `Tag: ${opTag} · Autenticação: ${authed ? 'Bearer abv_data_...' : 'Pública (sandbox)'} · Operation ID: ${op.operationId || '-'}`;
        det.appendChild(meta);

        if (Array.isArray(op.parameters) && op.parameters.length > 0) {
          det.appendChild(el('h3', {}, 'Parâmetros'));
          const table = el('table');
          const thead = el('thead');
          const hr = el('tr');
          ['Nome', 'Local', 'Obrigatório', 'Descrição'].forEach((h) => hr.appendChild(el('th', {}, h)));
          thead.appendChild(hr);
          table.appendChild(thead);
          const tbody = el('tbody');
          for (const rawParam of op.parameters) {
            const p = rawParam.$ref ? resolveRef(spec, rawParam.$ref) : rawParam;
            if (!p) continue;
            const tr = el('tr');
            tr.appendChild(el('td', {}, p.name || ''));
            tr.appendChild(el('td', {}, p.in || ''));
            tr.appendChild(el('td', {}, p.required ? 'Sim' : 'Não'));
            tr.appendChild(el('td', {}, p.description || ''));
            tbody.appendChild(tr);
          }
          table.appendChild(tbody);
          det.appendChild(table);
        }

        const code = snippet(lang, method.toUpperCase(), path, authed);
        det.appendChild(el('h3', {}, 'Exemplo'));
        const pre = el('pre');
        pre.appendChild(el('code', {}, code));
        det.appendChild(pre);

        const copyBtn = el('button', { type: 'button', className: 'btn btn-sm' }, 'Copiar exemplo');
        copyBtn.addEventListener('click', async () => {
          try {
            await navigator.clipboard.writeText(code);
            copyBtn.textContent = 'Copiado!';
            setTimeout(() => { copyBtn.textContent = 'Copiar exemplo'; }, 1500);
          } catch {
            copyBtn.textContent = 'Selecione e copie acima';
          }
        });
        det.appendChild(copyBtn);

        if (op.responses) {
          det.appendChild(el('h3', {}, 'Respostas'));
          const ul = el('ul');
          for (const [codeStr, respRaw] of Object.entries(op.responses)) {
            const resp = respRaw.$ref ? resolveRef(spec, respRaw.$ref) : respRaw;
            ul.appendChild(el('li', {}, `${codeStr} — ${(resp && resp.description) || ''}`));
          }
          det.appendChild(ul);
        }

        listEl.appendChild(det);
      }
    }
    statusEl.textContent = `${count} endpoint(s) exibido(s) · OpenAPI ${spec.openapi} · Versão ${spec.info.version}`;
  }

  function resolveRef(root, ref) {
    if (!ref || !ref.startsWith('#/')) return null;
    return ref.slice(2).split('/').reduce((acc, part) => (acc ? acc[part] : null), root);
  }

  fetch('/developers/openapi.json', { cache: 'no-cache' })
    .then((r) => {
      if (!r.ok) throw new Error('HTTP ' + r.status);
      return r.json();
    })
    .then((data) => {
      spec = data;
      const tags = new Set();
      for (const item of Object.values(spec.paths || {})) {
        for (const m of ['get', 'post', 'put', 'patch', 'delete']) {
          if (item[m] && item[m].tags && item[m].tags[0]) tags.add(item[m].tags[0]);
        }
      }
      if (tagEl) {
        [...tags].sort().forEach((t) => tagEl.appendChild(el('option', { value: t }, t)));
      }
      render();
    })
    .catch(() => {
      statusEl.textContent = 'Não foi possível carregar /developers/openapi.json.';
    });

  filterEl?.addEventListener('input', render);
  tagEl?.addEventListener('change', render);
  langEl?.addEventListener('change', render);
})();
