/* Live sandbox playground targeting synthetic /v1/data/sandbox/* endpoints. */
(() => {
  const endpointEl = document.getElementById('pg-endpoint');
  const paramWrap = document.getElementById('pg-param-wrap');
  const paramLabel = document.getElementById('pg-param-label');
  const paramInput = document.getElementById('pg-param');
  const runBtn = document.getElementById('pg-run');
  const outEl = document.getElementById('pg-output');
  const metaEl = document.getElementById('pg-meta');
  if (!endpointEl || !runBtn || !outEl) return;

  function syncParam() {
    const val = endpointEl.value;
    if (val === 'stations') {
      paramWrap.hidden = true;
    } else if (val === 'prices') {
      paramWrap.hidden = false;
      paramLabel.textContent = 'ID do posto de sandbox';
      paramInput.value = '00000000-0000-4000-8000-000000000101';
    } else {
      paramWrap.hidden = false;
      paramLabel.textContent = 'UF (2 letras)';
      paramInput.value = 'SP';
    }
  }

  endpointEl.addEventListener('change', syncParam);
  syncParam();

  runBtn.addEventListener('click', async () => {
    let url = '/v1/data/sandbox/stations';
    if (endpointEl.value === 'prices') {
      url = '/v1/data/sandbox/stations/' + encodeURIComponent(paramInput.value.trim()) + '/prices';
    } else if (endpointEl.value === 'benchmark') {
      url = '/v1/data/sandbox/benchmarks/states/' + encodeURIComponent(paramInput.value.trim().toUpperCase());
    }
    runBtn.disabled = true;
    metaEl.textContent = 'Consultando ' + url + ' ...';
    outEl.textContent = '';
    const started = performance.now();
    try {
      const res = await fetch(url, { credentials: 'omit', cache: 'no-store' });
      const elapsed = Math.round(performance.now() - started);
      const raw = await res.text();
      let pretty = raw;
      try { pretty = JSON.stringify(JSON.parse(raw), null, 2); } catch { /* leave raw */ }
      const rlRem = res.headers.get('RateLimit-Remaining');
      metaEl.textContent = `HTTP ${res.status} · ${elapsed} ms${rlRem !== null ? ` · RateLimit-Remaining: ${rlRem}` : ''}`;
      outEl.textContent = pretty;
    } catch {
      metaEl.textContent = 'Endpoint de sandbox indisponível neste ambiente.';
      outEl.textContent = JSON.stringify({
        sandbox: true,
        error: 'Não foi possível alcançar ' + url + ' (verifique se ANPFUEL_DATA_API_ENABLED=true está ativo).'
      }, null, 2);
    } finally {
      runBtn.disabled = false;
    }
  });
})();
