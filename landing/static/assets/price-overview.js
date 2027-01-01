// Enhance only the portal overview. Keep the same edition and UF across controls.
function mountPriceOverview(root) {
  const q = (s) => root.querySelector(s);
  const all = (s) => [...root.querySelectorAll(s)];
  const data = JSON.parse(root.dataset.figures);
  const uf = root.dataset.area;
  const regional = uf !== 'BR';

  const pretty = new Intl.NumberFormat('pt-BR');
  const strong = (el, value) => {
    el.firstChild.nodeValue = value + ' ';
  };
  function renderQuick() {
    const current = data[q('[name=quick]:checked').value];
    q('.price-face span').textContent = current.label;
    const fuel = current[uf];
    if (regional) q('.national-figure').textContent = current.BR?.mean ?? '—';
    strong(q('.price-face strong'), fuel.mean === '—' ? 'Sem média' : fuel.mean);
    q('.price-face strong small').hidden = fuel.mean === '—';
    q('.price-face strong').classList.toggle('no-average', fuel.mean === '—');
    q('.price-face span:last-child').textContent =
      pretty.format(fuel.count) + (fuel.count === 1 ? ' posto na amostra' : ' postos na amostra');
    q('.spread div:first-child b').textContent = fuel.low;
    q('.spread div:nth-child(2) b').textContent = fuel.high;
  }
  all('input[name=quick]').forEach((input) => input.addEventListener('change', renderQuick));
  if (root.classList.contains('consultar')) {
    const input = q('#portal-q');
    const narrow = matchMedia('(max-width:600px)');
    const hint = () => { input.placeholder = narrow.matches ? 'Posto, CNPJ ou cidade' : 'Posto, CNPJ, cidade ou estado'; };
    narrow.addEventListener('change', hint);
    hint();
    for (const select of all('[data-finder-fuel], #fuel-state')) {
      let icon;
      const updateIcon = () => {
        const key = select.id === 'fuel-state' ? select.value : Object.keys(data).find(k => data[k].code === select.value);
        const source = all('.fuels tr[data-key]').find(row => row.dataset.key === key)?.querySelector('.app-fuel');
        icon?.remove();
        if (!source) return;
        icon = source.cloneNode(true);
        icon.classList.add('selected-fuel');
        select.before(icon);
      };
      select.addEventListener('change', updateIcon);
      window.addEventListener('pageshow', updateIcon);
      updateIcon();
    }
  }
  const table = q('.fuels tbody');
  const region = q('#region');
  let sortKey = '',
    sign = 1;
  const rows = all('tr[data-key]');
  function arrange() {
    const get = (tr) => {
      const item = data[tr.dataset.key];
      if (sortKey === 'label') return item.label;
      const val = item[regional ? uf : region.value]?.[sortKey];
      if (!val || val === '—') return null;
      return Number(
        String(val)
          .replaceAll('.', '')
          .replace(',', '.')
          .replace(/[^0-9.]/g, ''),
      );
    };
    if (sortKey)
      rows.sort((x, y) => {
        const a = get(x),
          b = get(y);
        if (a === null || b === null) return Number(a === null) - Number(b === null);
        return sign * (sortKey === 'label' ? a.localeCompare(b, 'pt-BR') : a - b);
      });
    table.append(...rows);
  }
  function showRegion() {
    if (regional) {
      region.value = uf;
      return;
    }
    const key = region.value;
    const place = region.selectedOptions[0].textContent;
    let missing = false;
    for (const row of rows) {
      const cell = data[row.dataset.key][key];
      row.hidden = !cell;
      if (!cell) continue;
      if (cell.mean === '—') missing = true;
      if (cell.href) row.querySelector('a').href = cell.href;
      else row.querySelector('a').removeAttribute('href');
      for (const col of row.querySelectorAll('[data-field]')) {
        const k = col.dataset.field;
        col.textContent = k === 'count' ? pretty.format(cell.count) : cell[k];
      }
    }
    q('#summary-caption').textContent = 'Preços por combustível em ' + place;
    q('.missing').hidden = !missing;
    q('.missing').textContent = 'O traço indica que a pesquisa não publicou uma média para essa amostra.';
    const link = q('#regional-link');
    link.href = key === 'BR' ? '#fonte' : '/precos/' + key.toLowerCase() + '/';
    link.firstChild.nodeValue = key === 'BR' ? 'Como calculamos a média ' : 'Ver preços em ' + place + ' ';
    q('.summary .section-row p').textContent =
      key === 'BR'
        ? 'Valores em reais por unidade, com base na pesquisa da ANP.'
        : 'Combustíveis com preços coletados em ' + place + '.';
    q('.more-detail').hidden = key !== 'BR';
    arrange();
  }
  for (const button of all('.fuels [data-sort]'))
    button.addEventListener('click', () => {
      sign = sortKey === button.dataset.sort ? -sign : 1;
      sortKey = button.dataset.sort;
      all('.fuels th').forEach((th) => th.removeAttribute('aria-sort'));
      button.parentElement.setAttribute('aria-sort', sign > 0 ? 'ascending' : 'descending');
      arrange();
    });
  region?.addEventListener('change', () => {
    if (!regional) return showRegion();
    location.assign(region.value === 'BR' ? '/precos/' : '/precos/' + region.value.toLowerCase() + '/');
  });
  function statePrices() {
    const k = q('#fuel-state').value,
      d = data[k];
    const names = {
      etanol: 'do etanol hidratado',
      'gasolina-comum': 'da gasolina comum',
      'gasolina-aditivada': 'da gasolina aditivada',
      gnv: 'do GNV',
      glp: 'do GLP',
    };
    q('#state-help').textContent =
      'Média ' + (names[k] || 'do ' + d.label) + ' por ' + d.unit + ' em cada estado e no Distrito Federal.';
    q('#state-more').href = d.BR?.href || '#resumo';
    let gap = false;
    all('#state-list [data-uf]').forEach((li) => {
      const s = d[li.dataset.uf],
        value = s?.mean || '—';
      li.querySelector('b').textContent = value;
      const sample = li.querySelector('small');
      if (sample) {
        sample.textContent = s?.count
          ? pretty.format(s.count) + (s.count === 1 ? ' posto na amostra' : ' postos na amostra')
          : 'Sem coleta';
      }
      if (value === '—') gap = true;
    });
    q('#state-limits').hidden = !gap;
  }
  q('#fuel-state')?.addEventListener('change', statePrices);
  function renderRanking() {
    all('[data-ranking]').forEach((panel) => {
      panel.hidden = panel.dataset.ranking !== q('#fuel-rank').value;
    });
  }
  q('#fuel-rank')?.addEventListener('change', renderRanking);
  for (const panel of all('[data-ranking]')) {
    const button = panel.querySelector('.extend');
    const toggle = (expand) => {
      panel.classList.toggle('limited', !expand);
      button.setAttribute('aria-expanded', String(expand));
      button.firstChild.nodeValue = expand
        ? 'Mostrar apenas 5 postos '
        : 'Ver os ' + button.dataset.total + ' postos do ranking ';
    };
    if (+button.dataset.total <= 5) {
      button.hidden = true;
      continue;
    }
    toggle(false);
    button.addEventListener('click', () => {
      const expand = panel.classList.contains('limited');
      toggle(expand);
      if (!expand) q('#menores').scrollIntoView();
    });
  }
  function restore() {
    if (q('.quick')) renderQuick();
    if (region) showRegion();
    if (q('#fuel-state')) statePrices();
    renderRanking();
  }
  restore();
  window.addEventListener('pageshow', restore);
  document.body.classList.add('prices-ready');
  table?.addEventListener('click', (e) => {
    const tr = e.target.closest('tr[data-key]');
    if (tr && !e.target.closest('a') && !window.getSelection()?.toString()) tr.querySelector('a').click();
  });
  const states = all('#state-list li').length;
  if (states > 9) {
    const showAll = document.createElement('button');
    showAll.type = 'button';
    showAll.className = 'extend';
    showAll.id = 'all-ufs';
    showAll.textContent = 'Ver todas as ' + states + ' UFs';
    showAll.setAttribute('aria-expanded', 'false');
    showAll.setAttribute('aria-controls', 'state-list');
    showAll.addEventListener('click', () => {
      const expanded = q('#state-list').classList.toggle('all');
      showAll.textContent = expanded ? 'Mostrar menos' : 'Ver todas as ' + states + ' UFs';
      showAll.setAttribute('aria-expanded', String(expanded));
      if (!expanded) q('#estados').scrollIntoView();
    });
    q('#state-list').after(showAll);
  }

  if (q('#city-fuel')) {
    const towns = JSON.parse(q('#cidades').dataset.towns);
    const fold = (s) =>
      s
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .toLocaleLowerCase('pt-BR')
        .trim();
    const search = q('#city-search'),
      menu = q('#city-fuel'),
      body = q('#city-results'),
      more = q('#more-cities');
    const articles = {
      'gasolina-comum': 'da gasolina comum',
      etanol: 'do etanol hidratado',
      'gasolina-aditivada': 'da gasolina aditivada',
    };
    const line = (tag, str, cls = '') => {
      const el = document.createElement(tag);
      el.textContent = str;
      el.className = cls;
      return el;
    };
    let limit = 10;
    function pickTown(t, key) {
      const exp = q('.explorer');
      q('#prices-fuel').value = data[key].code;
      exp.dispatchEvent(
        new CustomEvent('pick-city', {
          detail: { kind: 'city', code: t.code, uf, label: t.name + '/' + uf },
        }),
      );
      q('#explorar-precos').scrollIntoView();
      q('#prices-q').focus({ preventScroll: true });
    }
    function refresh() {
      const key = menu.value,
        fuel = data[key],
        term = fold(search.value);
      const townsWithData = towns.filter((t) => t.fuels[key] && fold(t.name).includes(term));
      const hiddenCities = [...root.querySelectorAll('.no-sample>div>div')];
      let other = 0;
      hiddenCities.forEach((a) => {
        a.hidden = !fold(a.querySelector('a').textContent).includes(term);
        if (!a.hidden) other++;
      });
      const extra = q('.no-sample');
      if (extra) {
        extra.hidden = !other;
        extra.querySelector('summary').firstChild.nodeValue =
          'Municípios sem preço na pesquisa (' + other + ') ';
        extra.open = !!term && other > 0 && !townsWithData.length;
      }
      q('.town-icon').replaceChildren(q('tr[data-key="' + key + '"] svg').cloneNode(true));
      const unit = fuel.unit;
      q('#city-period').textContent =
        'Preços ' + (articles[key] || 'do ' + fuel.label) + ' por ' + unit + '.';
      body.replaceChildren();
      const visible = townsWithData.slice(0, limit);
      for (const t of visible) {
        const [count, low, mean, high] = t.fuels[key];
        const row = document.createElement('tr');
        const city = line('td', '', 'city-name');
        const name = line('a', t.name);
        name.href = t.href;
        city.append(name);
        const n = line('td', count, 'num city-n');
        n.dataset.label = count === 1 ? 'posto' : 'postos';
        row.append(city, n);
        if (mean) {
          row.append(
            line('td', low, 'num low'),
            line('td', mean, 'num average'),
            line('td', high, 'num high'),
          );
        } else {
          const small = line('td', 'Amostra insuficiente', 'small-sample');
          small.colSpan = 3;
          row.append(small);
        }
        const end = line('td', '', 'city-action');
        if (t.code && q('.explorer')) {
          const control = line('button', 'Ver postos');
          control.type = 'button';
          control.setAttribute('aria-label', 'Ver postos de ' + t.name);
          control.append(q('.actions a:last-child svg').cloneNode(true));
          control.addEventListener('click', () => pickTown(t, key));
          end.append(control);
        }
        row.append(end);
        body.append(row);
      }
      const total = townsWithData.length;
      q('.town-frame').hidden = !total;
      q('#city-status').textContent = total
        ? (total === 1
            ? '1 cidade com coleta para esse combustível.'
            : (total === visible.length ? total + ' cidades' : visible.length + ' de ' + total + ' cidades') +
              ' com coleta para esse combustível.') +
          (visible.some((t) => !t.fuels[key][3])
            ? ' A pesquisa não divulga a média municipal com menos de cinco postos.'
            : '')
        : term
          ? 'Nenhuma cidade encontrada com preço para esse combustível.'
          : 'Sem preços municipais para esse combustível.';
      more.hidden = total <= 10;
      more.textContent = limit < total ? 'Mostrar todas as cidades (' + total + ')' : 'Mostrar menos';
      more.setAttribute('aria-expanded', String(limit >= total));
    }
    more.addEventListener('click', () => {
      limit = limit === 10 ? towns.length : 10;
      refresh();
      if (limit === 10) q('#cidades').scrollIntoView();
    });
    menu.addEventListener('change', () => {
      limit = 10;
      refresh();
    });
    search.addEventListener('input', () => {
      limit = 10;
      refresh();
    });
    refresh();
    window.addEventListener('pageshow', refresh);
  }
}
if (typeof document !== 'undefined') {
  const overview = document.querySelector('main.prices[data-figures]');
  if (overview) mountPriceOverview(overview);
}
