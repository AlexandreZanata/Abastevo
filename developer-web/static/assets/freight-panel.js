/* Freight panel of the developer console (/developers/console/#frete).
 * Calls GET /v1/data/freight/quote with the API key the person typed. The key
 * lives in the form field and in the request header only: it is never stored,
 * never put in the URL and never printed in the cURL example.
 */
(() => {
  const ORIGIN = 'https://api.abastevo.com.br';
  const PATH = '/v1/data/freight/quote';
  const KEY_PATTERN = /^abv_data_[0-9a-f-]{36}\.[0-9a-f]{64}$/;

  /** "6,19" -> 6190 with three decimals. Returns null for anything else. */
  function scaled(raw, decimals) {
    const match = /^(\d{1,6})(?:[.,](\d+))?$/.exec(String(raw).trim());
    if (!match || (match[2] || '').length > decimals) return null;
    return Number(match[1]) * 10 ** decimals + Number((match[2] || '').padEnd(decimals, '0') || 0);
  }

  /** "1.200" -> "1200": the thousands dot of whole kilometres and tolls. */
  const ungroup = (raw) => raw.trim().replace(/\.(?=\d{3}(?:\D|$))/g, '');
  const money = (centavos) => (centavos / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' });
  const plain = (text) => text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase().trim();

  /** Cities whose name starts with, or contains, what was typed. */
  function suggest(cities, typed, limit = 20) {
    const text = plain(typed);
    if (text.length < 2) return [];
    const found = cities.filter((city) => city.text.includes(text));
    return found.sort((a, b) => (b.text.startsWith(text) - a.text.startsWith(text)) || a.text.length - b.text.length).slice(0, limit);
  }

  /** Query string of the quote, or the message about the first wrong field. */
  function buildQuery(form, cityCode) {
    const query = new URLSearchParams();
    if (form.mode === 'cities') {
      const from = cityCode(form.from);
      const to = cityCode(form.to);
      if (!from || !to) return { error: 'Escolha a origem e o destino na lista, no formato Cidade/UF.' };
      if (from === to) return { error: 'Escolha duas cidades diferentes.' };
      query.set('from', from);
      query.set('to', to);
      if (form.avoidTolls) query.set('avoid_tolls', 'true');
    } else {
      const distance = scaled(ungroup(form.distance), 0);
      if (!distance || distance > 12000) return { error: 'Informe a distância em km inteiros, de 1 a 12.000.' };
      query.set('distance_km', String(distance));
      if (form.toll.trim() !== '') {
        const toll = scaled(ungroup(form.toll), 2);
        if (toll === null || toll > 10000000) return { error: 'Informe o pedágio em reais. Exemplo: 128,40.' };
        query.set('toll', String(toll));
      }
    }
    query.set('axles', form.axles);
    query.set('cargo', form.cargo);
    query.set('combination', String(form.combination));
    query.set('high_performance', String(form.highPerformance));
    query.set('empty_return', String(form.emptyReturn));
    if (form.dieselPrice.trim() !== '' || form.dieselEconomy.trim() !== '') {
      const price = scaled(form.dieselPrice, 3);
      const economy = scaled(form.dieselEconomy, 1);
      if (!price || !economy || price > 100000 || economy > 1000) return { error: 'Para ver o diesel, informe o preço por litro e o consumo em km/l.' };
      query.set('diesel_price_milli', String(price));
      query.set('diesel_km_l_tenths', String(economy));
    }
    return { query: query.toString() };
  }

  /** The same request for a terminal; the key stays in an environment variable. */
  const curl = (query) => `curl -sS "${ORIGIN}${PATH}?${query}" \\\n  -H "Authorization: Bearer $ABASTEVO_API_KEY"`;

  function describe(quote) {
    const rows = [['Deslocamento', money(quote.displacement)], ['Carga e descarga', money(quote.loading)]];
    if (quote.empty_return > 0) rows.push(['Retorno vazio (92%)', money(quote.empty_return)]);
    rows.push(['Piso mínimo', money(quote.floor), true]);
    rows.push([quote.trip ? `Pedágios da rota (${quote.trip.tolls.length})` : 'Pedágio informado', money(quote.toll)]);
    rows.push(['Piso mínimo + pedágio', money(quote.total), true]);
    rows.push(['Distância', `${(quote.distance_m / 1000).toLocaleString('pt-BR', { maximumFractionDigits: 0 })} km`]);
    rows.push(['Tabela', `${quote.table}, ${quote.act}, desde ${quote.effective_from.split('-').reverse().join('/')}`]);
    if (quote.diesel) rows.push(['Diesel (só informação)', money(quote.diesel.cost)]);

    const notes = [];
    if (quote.axles_used !== quote.axles) notes.push(`A tabela não tem a coluna de ${quote.axles} eixos: foi usada a de ${quote.axles_used}.`);
    if (quote.toll_unknown > 0) notes.push(`${quote.toll_unknown} ponto(s) de pedágio sem valor na soma: sem preço publicado ou cobrados pela distância.`);
    const unconfirmed = quote.trip && quote.trip.totals ? quote.trip.totals.unconfirmed : 0;
    if (unconfirmed > 0) notes.push(`${unconfirmed} pedágio(s) somados com preço não confirmado.`);
    if (quote.toll_return > 0) notes.push(`Na volta vazia, os pedágios somam ${money(quote.toll_return)}, fora do total.`);
    if (quote.toll_return_unknown > 0) notes.push(`Na volta, ${quote.toll_return_unknown} ponto(s) de pedágio sem valor ficaram fora dessa soma.`);
    notes.push('Lucro, impostos e administração não estão no piso. É uma estimativa para negociar, não um parecer jurídico.');
    if (quote.attribution) notes.push(quote.attribution);
    return { rows, notes };
  }

  const FAILURES = {
    'api.unauthorized': 'Chave inválida, vencida ou revogada.',
    'api.scope_denied': 'Esta chave não tem o escopo roads.read. Emita outra com ele marcado.',
    'api.ip_not_allowed': 'O IP desta conexão está fora da allowlist da chave.',
    'api.invalid_parameter': 'A ANTT não publica valor para esta combinação, ou um campo está inválido.',
    'api.not_found': 'Não há rota entre essas cidades. Digite a distância.',
    'api.rate_limited': 'Limite por minuto atingido. Tente de novo em instantes.',
    'api.quota_exceeded': 'A cota do mês não cobre este cálculo.',
  };
  const failure = (status, code) => FAILURES[code] || `O cálculo não ficou pronto (HTTP ${status}). Tente de novo.`;

  if (typeof document === 'undefined') {
    globalThis.freightPanel = { KEY_PATTERN, scaled, suggest, buildQuery, curl, describe, failure, plain };
    return;
  }

  const byId = (id) => document.getElementById(id);
  const form = byId('form-freight');
  if (!form) return;

  let cities = null;
  let codes = new Map();
  let loading = null;
  let turn = 0;

  function loadCities() {
    loading ||= fetch('/v1/road-costs/cities', { credentials: 'omit' })
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error(String(res.status)))))
      .then((data) => {
        cities = data.cities.map(([code, name, uf]) => ({ code, label: `${name}/${uf}`, text: plain(`${name}/${uf}`) }));
        codes = new Map(cities.map((city) => [city.text, city.code]));
      })
      .catch(() => {
        loading = null;
        status('A lista de cidades não carregou. Use a distância digitada.');
      });
    return loading;
  }

  function status(text) { byId('fr-status').textContent = text; }

  function syncMode() {
    form.querySelectorAll('[data-freight-mode]').forEach((node) => { node.hidden = node.dataset.freightMode !== byId('fr-mode').value; });
  }

  function clearAnswer() {
    turn += 1;
    byId('fr-result').hidden = true;
    byId('fr-request').hidden = true;
    byId('fr-submit').disabled = false;
    status('');
  }

  function render(quote) {
    const { rows, notes } = describe(quote);
    byId('fr-rows').replaceChildren(...rows.map(([label, value, strong]) => {
      const row = document.createElement('tr');
      const head = document.createElement('th');
      head.scope = 'row';
      head.textContent = label;
      const cell = document.createElement('td');
      cell.className = 'num';
      cell.textContent = value;
      if (strong) row.className = 'row-strong';
      row.append(head, cell);
      return row;
    }));
    byId('fr-notes').replaceChildren(...notes.map((text) => {
      const item = document.createElement('li');
      item.textContent = text;
      return item;
    }));
    byId('fr-result').hidden = false;
  }

  for (const id of ['fr-from', 'fr-to']) {
    byId(id).addEventListener('focus', loadCities);
    byId(id).addEventListener('input', async (event) => {
      await loadCities();
      if (!cities) return;
      byId('fr-cities').replaceChildren(...suggest(cities, event.target.value).map((city) => {
        const option = document.createElement('option');
        option.value = city.label;
        return option;
      }));
    });
  }
  byId('fr-mode').addEventListener('change', syncMode);
  syncMode();

  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    clearAnswer();
    const mine = turn;
    const value = (id) => byId(id).value;
    const on = (id) => byId(id).checked;
    if (value('fr-mode') === 'cities') await loadCities();
    if (mine !== turn) return;
    const { query, error } = buildQuery({
      mode: value('fr-mode'), from: value('fr-from'), to: value('fr-to'), distance: value('fr-distance'), toll: value('fr-toll'),
      cargo: value('fr-cargo'), axles: value('fr-axles'), dieselPrice: value('fr-diesel-price'), dieselEconomy: value('fr-diesel-economy'),
      combination: on('fr-combination'), highPerformance: on('fr-high-performance'), emptyReturn: on('fr-empty-return'), avoidTolls: on('fr-avoid-tolls'),
    }, (label) => codes.get(plain(label)));
    if (error) { status(error); return; }
    byId('fr-curl').textContent = curl(query);
    byId('fr-request').hidden = false;
    const key = value('fr-key').trim();
    if (!KEY_PATTERN.test(key)) { status('Cole uma API Key válida, que começa com abv_data_.'); return; }

    byId('fr-submit').disabled = true;
    status('Calculando…');
    try {
      const res = await fetch(`${PATH}?${query}`, {
        credentials: 'omit', cache: 'no-store', referrerPolicy: 'no-referrer', headers: { Authorization: `Bearer ${key}` },
      });
      const data = await res.json().catch(() => null);
      if (mine !== turn) return;
      if (!res.ok || !data) {
        status(failure(res.status, data && data.error && data.error.code));
        return;
      }
      render(data);
      const cost = res.headers.get('Abastevo-Call-Cost');
      status(cost ? `Pronto. Este cálculo usou ${cost} chamadas da cota.` : 'Pronto.');
      document.dispatchEvent(new CustomEvent('abastevo:usage-changed'));
    } catch {
      if (mine === turn) status('Sem resposta do servidor. Confira a conexão e tente de novo.');
    } finally {
      if (mine === turn) byId('fr-submit').disabled = false;
    }
  });

  byId('fr-copy').addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(byId('fr-curl').textContent);
      byId('fr-copy').textContent = 'Copiado!';
    } catch {
      getSelection().selectAllChildren(byId('fr-curl'));
    }
  });

  // console.js announces the end of the session: the key goes with it.
  document.addEventListener('abastevo:signed-out', () => {
    form.reset();
    syncMode();
    clearAnswer();
  });
})();
