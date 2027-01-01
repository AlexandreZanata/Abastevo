// Poles of inaccessibility of the largest contiguous IBGE polygon per UF,
// in the BR mesh's coordinates. Verify containment against the loaded edition.
const anchors: Record<string, [number, number]> = {
  AC: [98, 578], AL: [1496, 620], AM: [342, 383], AP: [885, 167], BA: [1290, 719],
  CE: [1378, 420], DF: [1044, 866], ES: [1342, 1001], GO: [951, 903], MA: [1145, 424],
  MG: [1188, 953], MS: [754, 1041], MT: [745, 766], PA: [830, 443], PB: [1517, 509],
  PE: [1359, 549], PI: [1244, 549], PR: [877, 1227], RJ: [1255, 1139], RN: [1519, 453],
  RO: [422, 654], RR: [499, 104], RS: [841, 1440], SC: [957, 1340], SE: [1463, 648],
  SP: [1014, 1122], TO: [1017, 661],
};

type Mesh = {
  uf: string;
  month: string;
  box: number[];
  paths: Record<string, string>;
  rows: { id: string; name: string; total: number; count: number }[];
};

function init(card: HTMLElement) {
  const stage = card.querySelector<HTMLElement>('.mf-stage')!;
  const map = stage.querySelector('svg')!;
  const land = map.querySelector('#mf-land')!;
  const df = stage.querySelector<HTMLButtonElement>('.mf-df')!;
  const tip = stage.querySelector<HTMLElement>('.mf-tip')!;
  const hover = map.querySelector('.mf-over')!;
  const selected = map.querySelector('.mf-selected')!;
  const pin = map.querySelector('.mf-pin')!;
  const tools = card.querySelector<HTMLElement>('.mf-tools')!;
  const select = tools.querySelector('select')!;
  const options = new Map([...select.options].map(option => [option.value, option]));
  const reset = tools.querySelector('button')!;
  const hint = tools.querySelector<HTMLElement>('.mf-hint')!;
  const compact = tools.querySelector('.mf-choice span')!;
  const desktop = matchMedia('(width > 57rem)');
  const title = card.querySelector('.mf-title span')!;
  const total = card.querySelector('.mf-total strong')!;
  const change = card.querySelector<HTMLElement>('.mf-total span')!;
  const motion = matchMedia('(prefers-reduced-motion: no-preference)');
  const overview = card.closest<HTMLElement>('.prices-market');
  const detail = card.querySelector<HTMLAnchorElement>('.mf-links a:last-child')!;
  let current = 'BR';

  function preview(id?: string) {
    tip.hidden = !id;
    if (!id) {
      hover.removeAttribute('href');
      return;
    }
    tip.textContent = options.get(id)!.text.replace(' (', ' · ').replace(')', '');
    hover.setAttribute('href', '#mf-' + id);
  }

  function choose(id: string) {
    preview();
    if (current === id || !options.has(id)) return;
    current = select.value = id;
    if (overview) detail.href = id === 'BR' ? '/mercado/' : '/mercado/' + id.toLowerCase() + '/';
    compact.textContent = id === 'BR' ? options.get(id)!.text : id;
    const data = options.get(id)!.dataset;
    title.textContent = data.title!;
    total.textContent = data.total!;
    change.dataset.direction = data.direction;
    change.querySelector('b span')!.textContent = data.change!;
    if (motion.matches) total.animate([{ opacity: .55 }, { opacity: 1 }], 180);
    reset.hidden = id === 'BR';
    hint.hidden = !reset.hidden || stage.hidden;
    if (id === 'BR') {
      selected.removeAttribute('href');
      pin.setAttribute('visibility', 'hidden');
      return;
    }
    const [x, y] = anchors[id];
    selected.setAttribute('href', '#mf-' + id);
    pin.setAttribute('transform', `translate(${x} ${y}) scale(1 ${y < 300 ? -1 : 1})`);
    pin.setAttribute('visibility', 'visible');
    if (motion.matches) {
      pin.querySelector('.mf-pulse')!.animate([
        { transform: 'scale(.45)', opacity: .1 }, { transform: 'scale(1)', opacity: 1 },
      ], 240);
    }
  }

  // A browser can restore the native form after module evaluation on reload.
  window.addEventListener('pageshow', (event) => {
    if (!event.persisted && desktop.matches) select.value = current;
  });
  select.value = current;
  if (overview?.dataset.start) choose(overview.dataset.start);
  select.addEventListener('change', () => choose(select.value));
  reset.addEventListener('click', () => {
    select.focus({ preventScroll: true });
    choose('BR');
  });
  tools.hidden = false;
  hint.hidden = true;

  async function load() {
    try {
      const response = await fetch(card.dataset.mesh!, { credentials: 'omit' });
      if (!response.ok) throw new Error('Missing mesh');
      const { uf, month, box, rows, paths }: Mesh = await response.json();
      if (uf !== 'BR' || month !== card.dataset.month || box.length !== 4 || !box.every(Number.isFinite)
          || box[2] <= 0 || box[3] <= 0 || rows.length !== 27 || new Set(rows.map(row => row.id)).size !== 27
          || Object.keys(paths).length !== 27 || options.size !== 28) throw new Error('Invalid edition');
      map.setAttribute('viewBox', box.join(' '));
      const shape = document.querySelector<SVGSVGElement>('.prices .state-shape');
      if (shape && overview?.dataset.start && paths[overview.dataset.start]) {
        const outline = paths[overview.dataset.start];
        const coords = [...outline.matchAll(/(\d+),(\d+)/g)];
        const x = coords.map(match => Number(match[1]));
        const y = coords.map(match => Number(match[2]));
        if (x.length && /^M[0-9,MZ ]+Z$/.test(outline)) {
          shape.setAttribute('viewBox', [Math.min(...x), Math.min(...y), Math.max(...x)-Math.min(...x), Math.max(...y)-Math.min(...y)].join(' '));
          shape.querySelector('path')!.setAttribute('d', outline);
        }
      }
      // Draw the small Federal District last at its shared edge with Goiás.
      for (const { id, total, count, name } of rows.sort((a, b) => Number(a.id === 'DF') - Number(b.id === 'DF'))) {
        const option = options.get(id);
        if (!Object.hasOwn(anchors, id) || !option || Number(option.dataset.count) !== total || count !== total
            || option.text !== name + ' (' + id + ')' || !/^M[0-9,MZ ]+Z$/.test(paths[id])) throw new Error('Mismatched state');
        const path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
        path.id = 'mf-' + id;
        path.setAttribute('d', paths[id]);
        path.setAttribute('fill-rule', 'evenodd');
        land.append(path);
        const [x, y] = anchors[id];
        if (!path.isPointInFill(new DOMPoint(x, y))) throw new Error('Invalid marker');
        if (['RO', 'AM', 'PA', 'CE', 'BA', 'MS', 'MG', 'PR'].includes(id)) {
          const light = document.createElementNS('http://www.w3.org/2000/svg', 'ellipse');
          light.setAttribute('cx', String(x));
          light.setAttribute('cy', String(y));
          map.querySelector('.mf-lights')!.append(light);
        }
        path.addEventListener('pointerenter', event => {
          if (event.pointerType === 'mouse') preview(id);
        });
        path.addEventListener('pointerleave', () => preview());
        path.addEventListener('click', () => choose(id));
      }
      map.querySelector('.mf-leader')!.setAttribute('d', 'M' + anchors.DF.join(',') + ' 1645,1046');
      df.addEventListener('click', () => choose('DF'));
      df.hidden = false;
      stage.hidden = false;
      hint.hidden = current !== 'BR';
    } catch {
      // The selector only uses verified, pre-rendered summaries.
      stage.remove();
    }
  }

  if (!('IntersectionObserver' in window)) void load();
  else {
    const observer = new IntersectionObserver(entries => {
      if (!entries.some(entry => entry.isIntersecting)) return;
      observer.disconnect();
      void load();
    }, { rootMargin: '500px' });
    observer.observe(card);
    if (overview) observer.observe(document.querySelector('.prices .opening')!);
  }
}

const card = document.querySelector<HTMLElement>('.market-feature');
if (card) init(card);
export {};
