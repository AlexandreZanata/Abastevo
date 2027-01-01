// Retain every row in the static document, even with scripts disabled.
const input = document.querySelector<HTMLInputElement>('#localidade')!;
if (input) {
  input.required = true;
  document.querySelector('.submit-place')!.addEventListener('click', () => {
    const hit = document.querySelector<HTMLAnchorElement>('#destinos a');
    if (hit) return hit.click();
    input.focus();
    input.reportValidity();
  });
}

for (const panel of document.querySelectorAll<HTMLDetailsElement>('.section-list,.index-menu')) {
  document.addEventListener('click', e => {
    if (e.target instanceof Element && (!panel.contains(e.target) || e.target.closest('a'))) panel.open = false;
  });
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape' && panel.open) {
      panel.open = false;
      panel.querySelector('summary')!.focus();
    }
  });
}

if (document.querySelector('#state-list')) {
  const area = document.querySelector<HTMLSelectElement>('#state-area')!;
  const order = document.querySelector<HTMLSelectElement>('#state-order')!;
  const tbody = document.querySelector<HTMLTableSectionElement>('#state-list tbody')!;
  const more = document.querySelector<HTMLButtonElement>('.more-states')!;
  const status = document.querySelector('#state-status')!;
  const records = Array.from(tbody.rows);
  const byName = new Intl.Collator('pt-BR');
  function sort(a: HTMLTableRowElement, b: HTMLTableRowElement) {
    const alpha = byName.compare(a.dataset.name!, b.dataset.name!);
    if (order.value === 'alpha') return alpha;
    const key = ['change','slow'].includes(order.value) ? 'change' : 'total';
    const x = a.dataset[key], y = b.dataset[key];
    if (!x || !y) return Number(!x) - Number(!y) || alpha;
    return (Number(x) - Number(y)) * (['low','slow'].includes(order.value) ? 1 : -1) || alpha;
  }
  let expanded = false;
  function draw() {
    const selected = records.filter(row => !area.value || row.dataset.area === area.value).sort(sort);
    const visible = area.value || expanded ? selected : selected.slice(0,6);
    tbody.replaceChildren(...visible);
    more.hidden = !!area.value || selected.length <= 6;
    more.setAttribute('aria-expanded', String(expanded));
    more.querySelector('span')!.textContent = expanded ? 'Mostrar menos' : `Ver todas as UFs (${records.length})`;
    status.textContent = `Exibindo ${visible.length} de ${selected.length} unidades da Federação.`;
  }
  function reset() { expanded = false; draw(); }
  area.addEventListener('change', reset);
  order.addEventListener('change', reset);
  more.addEventListener('click', () => {
    expanded = !expanded;
    draw();
    if (!expanded) document.getElementById('locais')!.scrollIntoView({block:'start'});
    else if (more.matches(':focus-visible')) tbody.rows[6]?.querySelector('a')?.focus();
  });
  document.querySelector<HTMLElement>('.state-tools')!.hidden = false;
  window.addEventListener('pageshow', draw);
  draw();
}
export {};
