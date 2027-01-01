// Rendered plots are inert until selected. One observer and one set of
// delegated events serve all windows, resizes and input devices.
function mountHistory(section: HTMLElement): void {
  const series = section.querySelector<HTMLElement>('.market-series')!;
  const table = section.querySelector<HTMLDetailsElement>('.market-history')!;
  const controls = section.querySelector<HTMLElement>('.fleet-controls')!;
  const [chartMode, tableMode] = controls.querySelectorAll('button');
  const period = controls.querySelector('select')!;
  const range = section.querySelector<HTMLElement>('[data-range]')!;
  const rows = [...table.querySelectorAll<HTMLTableRowElement>('tbody tr')];
  const plots = new Map<number, HTMLElement>();
  const initial = series.firstElementChild as HTMLElement;
  const windowSize = (): number => period.value === 'all' ? rows.length : Number(period.value);
  plots.set(windowSize(), initial);
  for (const variant of section.querySelectorAll<HTMLTemplateElement>('template[data-window]')) {
    plots.set(Number(variant.dataset.window), variant.content.firstElementChild as HTMLElement);
  }
  let active = -1;
  let plot = initial;
  let svg: SVGSVGElement;
  let marks: SVGCircleElement[];
  let axis: HTMLElement[];
  let tip: HTMLElement;
  let guide: SVGLineElement;
  let selectedRows: HTMLTableRowElement[];

  function reset(): void {
    if (active < 0) return;
    marks[active].classList.remove('selected');
    axis[Number(marks[active].dataset.slot)].classList.remove('selected');
    guide.setAttribute('visibility', 'hidden');
    tip.hidden = true;
    active = -1;
  }

  function highlight(index: number): void {
    reset();
    const point = marks[index];
    const slot = Number(point.dataset.slot);
    const [month, value, delta] = [...selectedRows[slot].cells].map(cell => cell.textContent!);
    const change = delta === '—' ? 'Sem base de comparação' : delta + ' no mês';
    const x = point.cx.baseVal.value;
    const y = point.cy.baseVal.value;
    for (const edge of ['x1','x2']) guide.setAttribute(edge, String(x));
    guide.setAttribute('y1', String(y));
    guide.setAttribute('y2', '210');
    guide.setAttribute('visibility', 'visible');
    point.classList.add('selected');
    axis[slot].classList.add('selected');
    active = index;
    // Only a change of month updates the slider. The visual tip is aria-hidden.
    series.setAttribute('aria-valuenow', String(index + 1));
    series.setAttribute('aria-valuetext', [month, value + ' veículos', change].join(', '));
    const fields = tip.children;
    fields[0].textContent = month;
    fields[1].textContent = value;
    fields[2].textContent = change;
    tip.hidden = false;
    if (getComputedStyle(tip).position === 'absolute') {
      const bounds = svg.getBoundingClientRect();
      const offset = bounds.left - plot.getBoundingClientRect().left;
      const px = bounds.width * x / 1000;
      const py = bounds.height * y / 220;
      const left = px > bounds.width / 2;
      tip.classList.toggle('on-left', left);
      tip.style.left = offset + px + (left ? -tip.offsetWidth - 22 : 22) + 'px';
      const top = Math.max(-8, Math.min(py - tip.offsetHeight + 6, bounds.height - tip.offsetHeight));
      tip.style.top = top + 'px';
      tip.style.setProperty('--pointer', Math.max(10, Math.min(tip.offsetHeight - 10, py - top)) + 'px');
    }
  }

  function resize(): void {
    if (!svg) return;
    const { width, height } = svg.getBoundingClientRect();
    if (!width || !height) return;
    for (const point of marks) {
      const x = point.cx.baseVal.value, y = point.cy.baseVal.value;
      point.setAttribute('transform', `translate(${x} ${y}) scale(${1000/width} ${220/height}) translate(${-x} ${-y})`);
    }
    const last = axis.length - 1;
    plot.classList.add('measured');
    const stride = Math.max(1, Math.ceil(last / Math.max(1, Math.floor(width / 55))));
    axis.forEach((label, i) => {
      label.style.visibility = i === last || i === 0 || (i % stride === 0 && last - i >= stride * .75) ? 'visible' : 'hidden';
    });
    if (active >= 0) highlight(active);
  }

  function showWindow(): void {
    reset();
    const n = windowSize();
    plot = plots.get(n)!;
    series.replaceChildren(plot);
    selectedRows = rows.slice(-n);
    rows.forEach((row, i) => { row.hidden = i < rows.length - n; });
    const interval = [selectedRows[0], selectedRows.at(-1)!].map(row => {
      const [month, , year] = row.cells[0].textContent!.split(' ');
      return month.slice(0, 3) + '. ' + year;
    });
    range.textContent = interval[0] === interval[1] ? interval[0] : interval.join(' a ');
    svg = plot.querySelector('svg')!;
    if (!svg) return;
    marks = [...svg.querySelectorAll('circle')];
    axis = [...plot.querySelectorAll<HTMLElement>('.market-axis span')];
    tip = plot.querySelector<HTMLElement>('.market-tip')!;
    guide = svg.querySelector('line')!;
    const slots = new Map(selectedRows.map((row, i) => [row.dataset.month, String(i)]));
    marks.forEach(m => { m.dataset.slot = slots.get(m.dataset.month); });
    series.setAttribute('aria-valuemax', String(marks.length));
    series.setAttribute('aria-valuenow', String(marks.length));
    series.setAttribute('aria-valuetext', marks.at(-1)!.dataset.month!);
    resize();
  }

  function mode(asTable: boolean): void {
    reset();
    table.open = asTable;
    table.hidden = !asTable;
    series.hidden = asTable;
    chartMode.setAttribute('aria-pressed', String(!asTable));
    tableMode.setAttribute('aria-pressed', String(asTable));
    if (!asTable) resize();
  }

  function pointAt(event: PointerEvent): void {
    if (!svg || (!(event.target instanceof SVGElement) && event.target !== series)) return;
    const box = svg.getBoundingClientRect();
    const x = 1000 * (event.clientX - box.left) / box.width;
    const distance = (p: SVGCircleElement): number => Math.abs(p.cx.baseVal.value - x);
    const nearest = marks.reduce((best, m, i) => distance(m) < distance(marks[best]) ? i : best, 0);
    if (nearest !== active) highlight(nearest);
  }

  if (!series.querySelector('svg') || !rows.length) return;
  series.tabIndex = 0;
  series.setAttribute('role', 'slider');
  series.setAttribute('aria-label', 'Consultar mês no gráfico');
  series.setAttribute('aria-valuemin', '1');
  table.querySelector('summary')!.hidden = true;
  controls.hidden = false;
  showWindow();
  mode(false);
  new ResizeObserver(resize).observe(series);
  period.addEventListener('change', showWindow);
  chartMode.addEventListener('click', () => mode(false));
  tableMode.addEventListener('click', () => mode(true));
  series.addEventListener('pointermove', pointAt);
  series.addEventListener('pointerdown', event => {
    if (event.pointerType === 'touch') series.setPointerCapture(event.pointerId);
    pointAt(event);
  });
  series.addEventListener('pointerleave', event => { if (event.pointerType === 'mouse') reset(); });
  document.addEventListener('pointerdown', event => { if (!series.contains(event.target as Node)) reset(); });
  series.addEventListener('blur', reset);
  series.addEventListener('focus', () => {
    if (active < 0 && series.matches(':focus-visible')) highlight(marks.length - 1);
  });
  series.addEventListener('keydown', event => {
    if (event.key === 'Escape') { reset(); return; }
    const last = marks.length - 1;
    const i = active < 0 ? last : active;
    const next: Record<string, number> = {
      ArrowLeft: i - 1, ArrowDown: i - 1, ArrowUp: i + 1, ArrowRight: i + 1, Home: 0, End: last,
    };
    if (!Object.hasOwn(next, event.key)) return;
    event.preventDefault();
    highlight(Math.max(0, Math.min(last, next[event.key])));
  });
}

document.querySelectorAll<HTMLElement>('.fleet-history').forEach(mountHistory);
export {};
