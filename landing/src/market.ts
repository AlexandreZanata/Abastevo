import './market-chart.js';

// A user types locally. Only a versioned list of public names and paths is
// requested, once, without a query string or referrer.
type Place = [string, string, string];
const foldPlace = (value: string): string => value.normalize('NFD').replace(/\p{M}/gu, '')
  .toLowerCase().replace(/['’]/g, '').replace(/[^a-z0-9]+/g, ' ').trim();

async function destinations(): Promise<Place[]> {
  const response = await fetch(new URL('./market-places.json', import.meta.url), {
    credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error',
  });
  if (!response.ok) throw new Error('Market index unavailable');
  const rows: unknown = await response.json();
  if (!Array.isArray(rows) || !rows.length || rows.some((row) => !Array.isArray(row) || row.length !== 3 ||
    row.some((cell) => typeof cell !== 'string') || !/^[A-Z]{2}$/.test(row[1]) ||
    !/^\/mercado\/[a-z]{2}\/(?:[a-z0-9-]+\/)?$/.test(row[2]))) throw new Error('Invalid market index');
  return rows;
}

function initMarket(root: HTMLElement): void {
  const input = root.querySelector('input')!;
  const status = root.querySelector<HTMLElement>('[role="status"]')!;
  const list = root.querySelector('ul')!;
  let index: Promise<Place[]> | undefined;
  let turn = 0;
  const update = async (): Promise<void> => {
    const ticket = ++turn;
    const query = foldPlace(input.value);
    list.replaceChildren();
    status.textContent = '';
    if (!query) return;
    status.textContent = 'Buscando localidades…';
    try {
      const all = await (index ??= destinations());
      if (ticket !== turn) return;
      const hits = [];
      for (const [name, uf, route] of all) {
        const state = route === '/mercado/' + uf.toLowerCase() + '/';
        const place = foldPlace(name);
        const code = uf.toLowerCase();
        const full = place + ' ' + code;
        const rank = state && query === code ? 0 : query === full ? 1 : place === query ? 2 :
          full.startsWith(query) ? 3 : full.includes(query) ? 4 : -1;
        if (rank >= 0) hits.push({ name, uf, route, state, rank });
      }
      const local = location.pathname.split('/')[2]?.toUpperCase();
      hits.sort((a, b) => a.rank - b.rank || Number(b.uf === local) - Number(a.uf === local));
      for (const { name, uf, route, state } of hits.slice(0, 12)) {
        const item = document.createElement('li');
        const link = document.createElement('a');
        link.href = route;
        link.textContent = name + ' (' + uf + ')';
        const kind = document.createElement('span');
        kind.textContent = state ? 'UF' : 'Cidade';
        item.append(link, kind);
        list.append(item);
      }
      status.textContent = hits.length > 12 ? 'Mostrando 12 de ' + hits.length + '. Digite mais para refinar.' :
        hits.length ? (hits.length === 1 ? '1 resultado' : hits.length + ' resultados') :
          'Nenhuma localidade encontrada. Confira o nome ou tente a sigla do estado.';
    } catch {
      if (ticket !== turn) return;
      index = undefined;
      status.textContent = 'Não foi possível carregar a busca. Use os links de estados e cidades ou tente novamente.';
    }
  };
  input.addEventListener('input', update);
  root.addEventListener('keydown', (event) => {
    const links = [...list.querySelectorAll('a')];
    const active = links.findIndex((link) => link === document.activeElement);
    if (event.key === 'Escape') {
      input.value = '';
      input.focus();
      void update();
    } else if (event.key === 'Enter' && event.target === input) {
      if (links.length) links[0].click();
    } else if (links.length && ['ArrowUp', 'ArrowDown'].includes(event.key)) {
      event.preventDefault();
      const next = active + (event.key === 'ArrowDown' ? 1 : -1);
      (next < 0 ? input : links[next % links.length]).focus();
    }
  });
  root.addEventListener('focusout', event => {
    if (root.contains(event.relatedTarget as Node | null)) return;
    turn++;
    list.replaceChildren();
    status.textContent = '';
  });
  input.addEventListener('focus', () => { if (input.value && !list.children.length) void update(); });
  const locate = document.querySelector<HTMLButtonElement>('.fleet-locate');
  if (locate) {
    locate.hidden = false;
    locate.addEventListener('click', () => {
      input.focus({ preventScroll: true });
      input.select();
      input.scrollIntoView({ block: 'center', behavior: 'instant' });
    });
  }
  root.hidden = false;
  window.addEventListener('pageshow', () => { if (input.value) void update(); });
}

document.querySelectorAll<HTMLElement>('[data-market-search]').forEach(initMarket);
export {};

function activateSections(nav: HTMLElement): void {
  const links = [...nav.querySelectorAll('a')];
  const targets = links.map(link => link.hash === '#tipos'
    ? document.querySelector<HTMLElement>('.market-invite')!
    : document.getElementById(link.hash.slice(1))!);
  let pending = false;
  function update(): void {
    pending = false;
    const threshold = nav.getBoundingClientRect().bottom + 54;
    let index = 0;
    targets.forEach((target, i) => { if (target.getBoundingClientRect().top <= threshold) index = i; });
    const selected = links[index];
    const previous = nav.querySelector('[aria-current]');
    if (previous !== selected) {
      previous?.removeAttribute('aria-current');
      selected.setAttribute('aria-current', 'location');
    }
    const box = selected.getBoundingClientRect();
    const rect = nav.getBoundingClientRect();
    if ((previous !== selected || location.hash === selected.hash) && (box.left < rect.left || box.right > rect.right)) {
      nav.scrollLeft += box.left - rect.left - (rect.width - box.width) / 2;
    }
  }
  function schedule(): void {
    if (!pending) requestAnimationFrame(update);
    pending = true;
  }
  for (const name of ['scroll', 'resize', 'pageshow', 'hashchange']) {
    window.addEventListener(name, schedule, { passive: true });
  }
  new ResizeObserver(schedule).observe(nav.parentElement!);
  update();
}
document.querySelectorAll<HTMLElement>('.market .road-jump').forEach(activateSections);

const toggleTypes = document.querySelector<HTMLButtonElement>('.fleet-types button');
if (toggleTypes) {
  const rows = document.querySelectorAll<HTMLTableRowElement>('#lista-tipos tbody tr:nth-child(n+6)');
  const toggle = (open: boolean): void => {
    toggleTypes.setAttribute('aria-expanded', String(open));
    toggleTypes.querySelector('span')!.textContent = open ? 'Mostrar menos tipos' : 'Ver todos os tipos';
    rows.forEach(row => { row.hidden = !open; });
  };
  toggleTypes.addEventListener('click', () => toggle(toggleTypes.getAttribute('aria-expanded') !== 'true'));
  toggle(false);
  toggleTypes.hidden = false;
}

for (const mark of document.querySelectorAll<HTMLImageElement>('.fleet-badge img')) {
  const fallback = (): void => {
    mark.hidden = true;
    (mark.previousElementSibling as HTMLElement).hidden = false;
  };
  mark.addEventListener('error', fallback, { once: true });
  if (mark.complete && !mark.naturalWidth) fallback();
}

// The fuel portal deploys independently. Enhance only links that lack a
// pinned target and only after confirming a matching canonical route.
const priceLink=document.querySelector<HTMLAnchorElement>('a[data-prices]');
if(priceLink) {
  const link=priceLink;
  const {prices:id,uf,location:name}=link.dataset;
  const enable=async():Promise<void>=>{
    const response=await fetch('/precos/market-routes.json',{credentials:'omit',referrerPolicy:'no-referrer',redirect:'error'});
    if(!response.ok || !id || !uf || !name)return;
    const index=await response.json();
    if(index?.version!==1 || !index.routes)return;
    const local=location.pathname.replace('/mercado/','/precos/');
    const state='/precos/'+uf.toLowerCase()+'/';
    if(index.routes[id]===local){
      link.href=local;
      link.textContent='Ver preços de combustíveis '+(id==='BR'?'no Brasil':'· '+name);
    }else if(uf!=='BR'&&index.routes[uf]===state){
      link.href=state;
      link.textContent='Ver preços de combustíveis · '+uf;
    }
  };
  if ('IntersectionObserver' in window) {
    const observer=new IntersectionObserver(entries=>{
      if(entries.some(entry=>entry.isIntersecting)){observer.disconnect();void enable().catch(()=>{});}
    },{rootMargin:'600px'});
    observer.observe(link);
  }else void enable().catch(()=>{});
}
