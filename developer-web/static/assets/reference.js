/* Self-hosted OpenAPI 3.1 interactive reference (zero external CDN). */
// The build invokes this renderer with the public fields from the contract.
(spec) => {
  const listEl = document.getElementById('ref-list');
  const filterEl = document.getElementById('ref-filter');
  const tagEl = document.getElementById('ref-tag');
  const langEl = document.getElementById('ref-lang');
  const statusEl = document.getElementById('ref-status');
  if (!listEl) return;

  function el(tag, attrs = {}, text = '') {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
      if (k === 'className') node.className = v;
      else node.setAttribute(k, v);
    }
    if (text) node.textContent = text;
    return node;
  }

  function snippet(lang, url, authed) {
    switch (lang) {
      case 'ts':
        return [
          ...(authed ? [
            'const key = process.env.ABASTEVO_API_KEY;',
            "if (!key) throw new Error('Defina ABASTEVO_API_KEY');",
          ] : []),
          "const res = await fetch('" + url + "', {",
          "  signal: AbortSignal.timeout(10000), redirect: 'error',",
          ...(authed ? ["  headers: { Authorization: 'Bearer ' + key }"] : []),
          '});',
          'if (!res.ok) throw new Error("HTTP " + res.status);',
          'console.log(await res.json());',
        ].join('\n');
      case 'py':
        return [
          ...(authed ? ['import os'] : []),
          'import httpx',
          ...(authed ? [
            'key = os.environ["ABASTEVO_API_KEY"]',
            'if not key: raise ValueError("Defina ABASTEVO_API_KEY")',
          ] : []),
          'r = httpx.get("' + url + '", timeout=10, follow_redirects=False' +
            (authed ? ', headers={"Authorization": "Bearer " + key}' : '') + ')',
          'r.raise_for_status()',
          'print(r.json())',
        ].join('\n');
      case 'go':
        return [
          'package main', '', 'import (', '    "io"', '    "log"', '    "net/http"', '    "os"', '    "time"', ')', '',
          'func main() {',
          '    req, err := http.NewRequest("GET", "' + url + '", nil)',
          '    if err != nil { log.Fatal(err) }',
          ...(authed ? [
            '    key := os.Getenv("ABASTEVO_API_KEY")',
            '    if key == "" { log.Fatal("Defina ABASTEVO_API_KEY") }',
            '    req.Header.Set("Authorization", "Bearer "+key)',
          ] : []),
          '    client := &http.Client{',
          '        Timeout: 10 * time.Second,',
          '        CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },',
          '    }',
          '    resp, err := client.Do(req)',
          '    if err != nil { log.Fatal(err) }',
          '    defer resp.Body.Close()',
          '    if resp.StatusCode != http.StatusOK { log.Fatal(resp.Status) }',
          '    if _, err := io.Copy(os.Stdout, resp.Body); err != nil { log.Fatal(err) }',
          '}',
        ].join('\n');
      case 'cs':
        return [
          'using System;', 'using System.Net.Http;', '',
          'using var client = new HttpClient(new HttpClientHandler { AllowAutoRedirect = false });',
          'client.Timeout = TimeSpan.FromSeconds(10);',
          ...(authed ? [
            'var key = Environment.GetEnvironmentVariable("ABASTEVO_API_KEY");',
            'if (string.IsNullOrEmpty(key)) throw new InvalidOperationException("Defina ABASTEVO_API_KEY");',
            'client.DefaultRequestHeaders.Authorization = new("Bearer", key);',
          ] : []),
          'Console.WriteLine(await client.GetStringAsync("' + url + '"));',
        ].join('\n');
      default: {
        const command = "curl -q -fsS --max-time 10 " + (authed ? "--header @- " : "") + "'" + url + "'";
        if (!authed) return command;
        return [
          ': "${ABASTEVO_API_KEY:?Defina ABASTEVO_API_KEY}"',
          "printf 'Authorization: Bearer %s\\n' \"$ABASTEVO_API_KEY\" | " + command,
        ].join('\n');
      }
    }
  }

  function render() {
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
          for (const p of op.parameters) {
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

        const code = snippet(lang, op.exampleUrl, authed);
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
          for (const [codeStr, resp] of Object.entries(op.responses)) {
            ul.appendChild(el('li', {}, `${codeStr} — ${(resp && resp.description) || ''}`));
          }
          det.appendChild(ul);
        }

        listEl.appendChild(det);
      }
    }
    statusEl.textContent = `${count} endpoint(s) exibido(s) · OpenAPI ${spec.openapi} · Versão ${spec.info.version}`;
  }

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

  filterEl?.addEventListener('input', render);
  tagEl?.addEventListener('change', render);
  langEl?.addEventListener('change', render);
}
