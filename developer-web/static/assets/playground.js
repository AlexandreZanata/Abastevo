/* SCR-DEV-04. Only explicit, anonymous GETs to the synthetic sandbox. */
(() => {
  const get = (id) => document.getElementById('pg-' + id);
  const endpoint = get('endpoint');
  const param = get('param');
  const run = get('run');
  const meta = get('meta');
  const output = get('output');
  const request = get('request');
  const stationID = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

  function route() {
    const value = param.value.trim();
    switch (endpoint.value) {
      case 'stations': return '/v1/data/sandbox/stations';
      case 'prices': return stationID.test(value) ? '/v1/data/sandbox/stations/' + value.toLowerCase() + '/prices' : '';
      case 'benchmark': return /^[a-z]{2}$/i.test(value) ? '/v1/data/sandbox/benchmarks/states/' + value.toUpperCase() : '';
      default: return '';
    }
  }

  function preview() {
    const path = route();
    get('error').textContent = '';
    param.removeAttribute('aria-invalid');
    get('result').hidden = true;
    output.textContent = '';
    meta.textContent = 'Execute a chamada para ver a resposta do sandbox.';
    request.textContent = path ? `curl -q -sS --max-time 10 'https://api.abastevo.com.br${path}'` : '';
    get('command').hidden = !path;
    get('copy-wrap').hidden = !path;
  }

  function syncParam() {
    const prices = endpoint.value === 'prices';
    get('param-wrap').hidden = endpoint.value === 'stations';
    get('param-label').textContent = prices ? 'ID de um posto do sandbox' : 'UF (2 letras)';
    param.value = prices ? '00000000-0000-4000-8000-000000000101' : 'SP';
    get('hint').textContent = {
      stations: 'Use o station_id de um item para consultar os preços de teste.',
      prices: 'Use o ID sugerido ou copie outro da lista de teste. O preço em amount_milli_brl está em milésimos de real.',
      benchmark: 'A média em mean_milli_brl está em milésimos de real. Os valores de teste são os mesmos para todas as UFs.',
    }[endpoint.value];
    get('scope').textContent = {
      stations: 'Para buscar postos, use uma chave com stations.read.',
      prices: 'Para consultar preços de um posto pelo ID, use uma chave com prices.read.',
      benchmark: 'Para o comparativo estadual, basta um dos escopos prices.read ou regional.read.',
    }[endpoint.value];
    preview();
  }

  function refusal(response) {
    if (response.status === 429) {
      const delay = response.headers.get('Retry-After');
      return /^\d{1,8}$/.test(delay) ? `Limite por IP atingido. Aguarde ${delay} s antes de repetir.` : 'Limite por IP atingido. Aguarde antes de repetir.';
    }
    if (response.status === 404 && endpoint.value === 'prices') return 'Confira o ID na lista de postos do sandbox.';
    if (response.status === 400) return 'Confira o parâmetro escolhido.';
    return 'Sandbox indisponível. Tente novamente mais tarde.';
  }

  async function execute() {
    if (run.disabled) return;
    const path = route();
    preview();
    if (!path) {
      param.setAttribute('aria-invalid', 'true');
      get('error').textContent = endpoint.value === 'prices' ? 'Use o station_id completo da lista de teste.' : 'Informe duas letras da UF.';
      param.focus();
      return;
    }

    run.disabled = endpoint.disabled = param.disabled = true;
    run.setAttribute('aria-busy', 'true');
    meta.textContent = 'Consultando o sandbox…';
    const started = performance.now();
    try {
      const response = await fetch(path, {
        credentials: 'omit', cache: 'no-store', redirect: 'error', referrerPolicy: 'no-referrer',
        signal: AbortSignal.timeout(10_000),
      });
      const status = `HTTP ${response.status}`;
      if (!response.ok) {
        meta.textContent = `${status} · ${refusal(response)}`;
        return;
      }
      const body = await response.json().catch(() => null);
      if (body?.sandbox !== true || !Array.isArray(body.items)) {
        meta.textContent = `${status} · Resposta fora do formato esperado do sandbox.`;
        return;
      }
      const elapsed = Math.round(performance.now() - started);
      const remaining = response.headers.get('RateLimit-Remaining');
      const rate = /^\d+$/.test(remaining) ? ` · RateLimit-Remaining: ${remaining}` : '';
      meta.textContent = `${status} · ${elapsed} ms · Dados de teste${rate}`;
      output.textContent = JSON.stringify(body, null, 2);
      get('result').hidden = false;
    } catch {
      meta.textContent = 'Sem resposta do sandbox. Confira a conexão e tente novamente.';
    } finally {
      run.removeAttribute('aria-busy');
      run.disabled = endpoint.disabled = param.disabled = false;
    }
  }

  endpoint.addEventListener('change', syncParam);
  param.addEventListener('input', preview);
  param.addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.isComposing) void execute();
  });
  run.addEventListener('click', execute);
  syncParam();
  run.disabled = false;
})();
