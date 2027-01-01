// Every state page includes a complete static table. Only replace it when
// the matching edition's directory can be read and validated.
type City = {
  id: string; name: string; total: number; rank: number;
  route: string; share: number | null; change: number | null;
};
type Mesh = { box: number[]; paths: Record<string,string> };
const area = document.querySelector<HTMLElement>('.town-area')!;
const { uf, month, selected } = area.dataset;
const element = <T extends HTMLElement = HTMLElement>(selector: string) => area.querySelector<T>(selector)!;
const linkPattern = new RegExp('^/mercado/' + uf?.toLowerCase() + '/[a-z0-9-]+/$');
const fold = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^a-z0-9]/g, '');
const names = new Intl.Collator('pt-BR', { sensitivity: 'base' });
const number = new Intl.NumberFormat('pt-BR');
const decimal = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });

async function asset<T>(url: string) {
  const response = await fetch(url, { mode:'same-origin', credentials:'omit', redirect:'error' });
  if (!response.ok) throw new Error('Unavailable directory');
  const data = await response.json();
  if (data.uf !== uf || data.month !== month) throw new Error('Different edition');
  return data as T;
}

function valid(city: City) {
  return /^\d{7}$/.test(city.id) && city.name && linkPattern.test(city.route)
    && Number.isSafeInteger(city.rank) && city.rank > 0 && Number.isSafeInteger(city.total) && city.total >= 0
    && [city.share, city.change].every(n => n === null || Number.isFinite(n));
}

function percent(value: number | null, signed = false) {
  if (value === null) return '—';
  const prefix = value < 0 ? '−' : signed && value > 0 ? '+' : '';
  const magnitude = Math.abs(value);
  return prefix + (value && magnitude < .005 ? '<0,01' : decimal.format(magnitude)) + '%';
}

function compare(a: City, b: City, order: string) {
  const alpha = names.compare(a.name, b.name);
  if (order === 'alpha') return alpha;
  if (order === 'change' || order === 'slow') {
    if (a.change === null || b.change === null) return Number(a.change === null) - Number(b.change === null) || alpha;
    return (a.change - b.change) * (order === 'slow' ? 1 : -1) || alpha;
  }
  return (a.total - b.total) * (order === 'low' ? 1 : -1) || alpha;
}

function makeRow(city: City) {
  const row = document.createElement('tr');
  row.dataset.code = city.id;
  const header = document.createElement('th');
  header.scope = 'row';
  const anchor = document.createElement('a');
  anchor.href = city.route;
  if (city.route === location.pathname) anchor.setAttribute('aria-current','page');
  const rank = document.createElement('span');
  rank.textContent = city.rank + 'º';
  anchor.append(rank, city.name, area.querySelector('.pager button:last-child svg')!.cloneNode(true));
  header.append(anchor);
  row.append(header);
  const values = [number.format(city.total), percent(city.share), percent(city.change, true)];
  values.forEach((value,i) => {
    const cell = row.insertCell();
    cell.textContent = value;
    if (i === 2 && city.change !== null && city.change < 0) cell.className = 'loss';
  });
  return row;
}

function directory(cities: City[], first: City) {
  const search = element<HTMLInputElement>('#town-find');
  const order = element<HTMLSelectElement>('#town-order');
  const table = element<HTMLTableSectionElement>('tbody');
  const pager = element('.pager');
  const [previous, next] = pager.querySelectorAll('button');
  const limit = 6;
  const shapes = new Map<string, SVGPathElement>();
  const rows = new Map<string, HTMLTableRowElement>();
  let results = cities;
  let pinned = first;
  let index = Math.floor(cities.indexOf(first) / limit);
  let active: City | undefined;

  function show(city: City) {
    if (active) {
      rows.get(active.id)?.classList.remove('active');
      shapes.get(active.id)?.classList.remove('selected');
    }
    active = city;
    rows.get(city.id)?.classList.add('active');
    const path = shapes.get(city.id);
    if (path) {
      path.classList.add('selected');
      if (path.nextSibling) path.parentNode!.appendChild(path);
    }
    element('#map-town').textContent = city.name;
    element('#map-amount').textContent = number.format(city.total) + ' veículos · ' + percent(city.share) + ' da UF';
    const open = element<HTMLAnchorElement>('.open-town');
    const same = city.route === location.pathname;
    open.href = same ? '#conteudo' : city.route;
    open.firstChild!.textContent = same ? 'Ver resumo ' : 'Ver cidade ';
    open.setAttribute('aria-label', (same ? 'Ver resumo de ' : 'Ver frota de ') + city.name);
  }

  function paint() {
    const start = index * limit;
    const visible = results.slice(start, start + limit);
    rows.clear();
    for (const city of visible) {
      const row = makeRow(city);
      row.addEventListener('pointerenter', e => { if (e.pointerType === 'mouse') show(city); });
      row.addEventListener('focusin', () => show(city));
      rows.set(city.id, row);
    }
    table.replaceChildren(...rows.values());
    element('.no-hit').hidden = results.length > 0;
    element('.pager span').textContent = results.length === 0 ? 'Nenhum resultado' :
      results.length === 1 ? '1 localidade' : `${start+1}–${start+visible.length} de ${results.length} municípios`;
    previous.disabled = index === 0;
    next.disabled = start + limit >= results.length;
    element('.pager div').hidden = results.length <= limit;
    if (!visible.includes(pinned)) pinned = visible[0] || first;
    show(pinned);
  }

  function filter() {
    const term = fold(search.value);
    const score = (name: string) => Number(name === term) + Number(name.startsWith(term));
    results = cities.filter(c => fold(c.name).includes(term)).sort((a,b) =>
      (term && score(fold(b.name)) - score(fold(a.name))) || compare(a,b,order.value));
    index = 0;
    pinned = results[0] || first;
    paint();
  }

  function choose(city: City) {
    if (!results.includes(city)) {
      search.value = '';
      order.value = 'size';
      results = cities;
    }
    index = Math.floor(results.indexOf(city) / limit);
    pinned = city;
    paint();
  }

  function draw(mesh: Mesh) {
    if (mesh.box.length !== 4 || !mesh.box.every(Number.isFinite) || cities.some(c => !mesh.paths[c.id])) return;
    const ns = 'http://www.w3.org/2000/svg';
    const svg = document.createElementNS(ns,'svg');
    svg.setAttribute('viewBox',mesh.box.join(' '));
    // Keyboard users reach the same places through the adjacent table.
    svg.setAttribute('aria-hidden','true');
    const colors = ['#c1edd5','#95e4b9','#5ad49b','#25bb83','#0b9064','#056146'];
    for (const city of cities) {
      const path = document.createElementNS(ns,'path');
      path.setAttribute('d',mesh.paths[city.id]);
      path.dataset.code = city.id;
      path.setAttribute('fill',colors[Math.min(5, Math.floor(6 * (1 - (city.rank-1)/cities.length)))]);
      path.addEventListener('pointerenter', e => { if (e.pointerType === 'mouse') show(city); });
      path.addEventListener('click', () => choose(city));
      svg.append(path);
      shapes.set(city.id, path);
    }
    svg.addEventListener('pointerleave', () => show(pinned));
    element('.mesh').append(svg);
    element('.town-map').hidden = false;
    show(pinned);
  }

  table.addEventListener('pointerleave', () => show(pinned));
  previous.addEventListener('click', () => { if (index > 0) { index--; paint(); } });
  next.addEventListener('click', () => { if ((index+1) * limit < results.length) { index++; paint(); } });
  search.addEventListener('input', filter);
  search.addEventListener('keydown', e => {
    if (e.key === 'Escape') { search.value = ''; filter(); }
    if (e.key === 'Enter' && results.length) {
      e.preventDefault();
      table.querySelector('a')?.click();
    }
  });
  element('.no-hit button').addEventListener('click', () => { search.value = ''; filter(); search.focus(); });
  order.addEventListener('change', filter);
  paint();
  element('.town-tools').hidden = pager.hidden = cities.length < 2;
  asset<Mesh>(area.dataset.mesh!).then(draw).catch(() => { element('.town-map').hidden = true; });
}

asset<{cities: City[]}>(area.dataset.list!).then(({cities}) => {
  const first = cities.find(c => c.id === selected);
  if (first && cities.every(valid) && new Set(cities.map(c => c.id)).size === cities.length) directory(cities, first);
}).catch(() => { /* Keep static navigation on network or edition failure. */ });
export {};
