import { type CompanyTransport } from './api.js';
import { ExpenseSplits, PLACES } from './expensesplits.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';

const LINE = { COST_CENTRE: 'Dividido entre centros de custo', ASSET: 'Dividido entre veículos e equipamentos', NONE: 'Divisão desfeita' };
export function mountExpenseSplit(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void, host: HTMLElement) {
  const { make, form, area, button, input, select, options, panel, title, status, heading, retry, update } = controls(doc, 'splits', host);
  title.textContent = 'Divisão do custo';
  button(heading, 'load', 'Consultar divisão', () => { void c.load(); });
  make(panel, 'p', '', 'Divida o valor aprovado quando o gasto é de mais de um centro de custo, veículo ou equipamento. O total da empresa não muda: mudam os valores por destino e o orçamento de cada um.', 'field-help');
  const now = make(panel, 'p', 'now'), current = make(panel, 'ul', 'current', '', 'record-list');
  const edit = form(panel, 'edit'), grid = area(edit, 'field-grid');
  const dimension = select(grid, 'dimension', 'Dividir entre', { '': 'Selecione uma opção', ...PLACES }, false);
  const place = select(grid, 'place', 'Destino', {}, false);
  const tools = area(edit, 'state-actions');
  const add = button(tools, 'add', 'Incluir destino', () => { const id = place.value; place.value = ''; c.add(id); doc.getElementById('splits-part-' + id)?.focus(); });
  const more = button(tools, 'more', 'Mais destinos', () => { if (dimension.value) void c.choose(dimension.value as keyof typeof PLACES, true); });
  const level = button(tools, 'level', 'Partes iguais', () => { c.level(); });
  const parts = make(edit, 'ul', 'parts', '', 'record-list'), rest = make(edit, 'p', 'rest', '', 'field-help');
  rest.setAttribute('aria-live', 'polite');
  const reason = input(edit, 'reason', 'Motivo da divisão', 'text', false); reason.maxLength = 560; reason.setAttribute('aria-describedby', 'splits-status');
  const actions = area(edit, 'state-actions'), save = button(actions, 'save', 'Salvar divisão'), end = button(actions, 'end', 'Desfazer divisão', () => {
    const { authority, view } = c.state;
    if (!authority || !view?.current || c.locked) return;
    if (reason.value.trim() === '') { void c.end('', browser.crypto.randomUUID()); reason.focus(); return; }
    if (browser.confirm('Desfazer a divisão de ' + money(view.total) + ' na empresa ' + authority.organization.name + '?\nO valor volta para ' + [view.vehicle, view.centre].filter(Boolean).join(' e ') + '. A divisão fica no histórico.')) void c.end(reason.value, browser.crypto.randomUUID());
  });
  const past = make(panel, 'details', 'past'); make(past, 'summary', '', 'Histórico da divisão');
  const history = make(past, 'ol', 'history', '', 'record-list');
  let shown: ExpenseSplits['state']['view'] = null, listed: unknown = null, rows: unknown = null;
  function left() {
    const value = c.rest, { view, parts } = c.state;
    rest.textContent = !view?.total || !parts.length ? '' : value === null ? 'Confira os valores: use reais com até duas casas decimais.' :
      value === 0n ? 'As partes somam ' + money(view.total) + '.' : value > 0n ? 'Falta distribuir ' + money(String(value)) + ' de ' + money(view.total) + '.' :
      'As partes passam ' + money(String(-value)) + ' do valor aprovado.';
  }
  function draw(state: ExpenseSplits['state']) {
    const { view } = state;
    if (view !== shown) {
      shown = view; reason.value = ''; past.open = false;
      now.textContent = !view ? '' : !view.total ? 'A despesa mudou e não está aprovada. Atualize a despesa.' : view.total === '0' ? 'Não há parte da empresa para dividir.' :
        view.current ? LINE[view.current.dimension] + '. Registro original: ' + [view.vehicle, view.centre].filter(Boolean).join(' e ') + '.' :
        'Sem divisão. ' + money(view.total) + ' em ' + [view.vehicle, view.centre].filter(Boolean).join(' e ') + '.';
      current.replaceChildren(); history.replaceChildren();
      for (const p of view?.current?.parts ?? []) make(current, 'li', '', p.name + ' · ' + money(p.amount));
      for (const v of view?.versions ?? []) {
        const li = make(history, 'li');
        make(li, 'p', '', [dateTime(v.at), LINE[v.dimension], v.reason, v.current && 'Em uso'].filter(Boolean).join(' · '));
        if (v.parts.length) make(li, 'p', '', v.parts.map(p => p.name + ' ' + money(p.amount)).join('; '));
      }
    }
    edit.hidden = !view?.total || view.total === '0' || !c.active; past.hidden = !view?.versions.length; now.hidden = !view;
    if (listed !== state.choices) {
      listed = state.choices;
      options(place, { '': state.choices.length ? 'Selecione uma opção' : 'Escolha antes entre o que dividir', ...Object.fromEntries(state.choices.map(item => [item.id, item.name])) });
    }
    if (!state.busy) dimension.value = state.dimension;
    if (rows !== state.parts) {
      rows = state.parts; parts.replaceChildren();
      for (const p of state.parts) {
        const li = make(parts, 'li'), field = input(li, 'part-' + p.id, p.name + ' (R$)', 'text', false);
        field.inputMode = 'decimal'; field.maxLength = 14; field.value = p.amount; field.setAttribute('aria-describedby', 'splits-rest');
        field.oninput = () => { c.type(p.id, field.value); status.textContent = ''; left(); };
        button(li, '', 'Retirar', () => { c.remove(p.id); place.focus(); }).setAttribute('aria-label', 'Retirar ' + p.name);
      }
    }
    left();
    more.hidden = !state.more; level.hidden = save.hidden = !state.parts.length; end.hidden = !view?.current;
    reason.parentElement!.hidden = save.hidden && end.hidden;
    update(state, c.retryable);
    place.disabled ||= !state.choices.length; add.disabled ||= !state.choices.length;
  }
  const c = new ExpenseSplits(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  dimension.onchange = () => { if (dimension.value) void c.choose(dimension.value as keyof typeof PLACES); };
  edit.onsubmit = e => {
    e.preventDefault();
    const { authority, view, parts, dimension: d } = c.state;
    if (!authority || !view || !d || c.locked) return;
    if (!c.problem(reason.value) && !browser.confirm('Dividir ' + money(view.total) + ' na empresa ' + authority.organization.name + '?\n' + parts.map(p => p.name + ': R$ ' + p.amount.trim()).join('\n') + '\nO motivo e as partes ficam no histórico.')) return;
    void c.save(reason.value, browser.crypto.randomUUID());
  };
  return c;
}
