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
      index = undefined;
      if (ticket === turn) status.textContent = 'Não foi possível carregar a busca. Use os links de estados e cidades ou tente novamente.';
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
  root.hidden = false;
  window.addEventListener('pageshow', () => { if (input.value) void update(); });
}

document.querySelectorAll<HTMLElement>('[data-market-search]').forEach(initMarket);
export {};
