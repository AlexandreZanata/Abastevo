import { type CompanyTransport } from './api.js';
import { FUELS } from './exports.js';
import { PriceWatches } from './pricewatches.js';
import { controls } from './privatepanel.js';

const fuelName = (code: string): string => (FUELS as Record<string, string>)[code] ?? 'Produto não identificado';
export function mountPriceWatches(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, select, options, panel, title, heading, retry, update } = controls(doc, 'pricewatches');
  title.textContent = 'Séries de preços acompanhadas';
  button(area(heading, 'state-actions'), 'load', 'Consultar séries', () => { void c.load(); });
  make(panel, 'p', 'help', 'Escolha uma série regional e um combustível. O servidor compara os períodos oficiais uma vez por dia e avisa só você quando o preço médio muda. Sem amostra suficiente nos dois períodos, não há aviso.', 'field-help');
  const list = make(panel, 'ul', 'list', '', 'record-list');
  const none = make(panel, 'p', 'none', 'Nenhuma série regional está liberada para o seu acesso agora.', 'field-help');
  const follow = form(panel, 'follow'), grid = area(follow, 'field-grid');
  const series = select(grid, 'series', 'Série regional', {}), fuel = select(grid, 'fuel', 'Combustível', { '': 'Selecione', ...FUELS });
  button(follow, 'save', 'Acompanhar');
  const c = new PriceWatches(api, state => {
    const { watches, datasets, more } = state, name = (key: string) => datasets.find(d => d.key === key);
    const chosen = series.value;
    options(series, { '': 'Selecione', ...Object.fromEntries(datasets.map(d => [d.key, `${d.name} · ${d.region}`])) });
    series.value = datasets.some(d => d.key === chosen) ? chosen : '';
    if (!state.authority) follow.reset();
    follow.hidden = !watches || !datasets.length || !c.active; none.hidden = !watches || datasets.length > 0;
    list.replaceChildren();
    for (const watch of watches ?? []) {
      const item = make(list, 'li'), data = name(watch.dataset), text = area(item);
      const label = data ? `${data.name} · ${data.region}` : 'Série fora do seu acesso atual';
      make(text, 'strong', '', fuelName(watch.fuel));
      make(text, 'p', '', label);
      const stop = button(item, 'stop-' + watch.id, 'Parar de acompanhar', () => {
        if (!c.locked && browser.confirm(`Parar de acompanhar ${fuelName(watch.fuel)} em ${label}?`)) void c.stop(watch.id, browser.crypto.randomUUID());
      });
      stop.setAttribute('aria-label', `Parar de acompanhar ${fuelName(watch.fuel)} em ${label}`);
      stop.hidden = !c.active;
    }
    if (more) make(list, 'li', '', 'Há mais séries do que as exibidas aqui.');
    update(state, c.retryable);
  }, lost);
  retry.onclick = () => { void c.retry(); };
  follow.onsubmit = e => { e.preventDefault(); if (follow.reportValidity()) void c.follow({ dataset: series.value, fuel: fuel.value }, browser.crypto.randomUUID()); };
  return c;
}
