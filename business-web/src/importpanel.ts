import { type CompanyTransport } from './api.js';
import { Imports, KINDS, RESULT } from './imports.js';
import { controls } from './privatepanel.js';
import { fieldsOf, type Kind, model } from './sheet.js';

export function mountImports(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, update } = controls(doc, 'imports');
  title.textContent = 'Importar planilha';
  make(panel, 'p', '', 'Cadastre vários funcionários ou veículos de uma vez. A planilha é lida neste computador e não é enviada: só as linhas que você confirmar são gravadas.', 'field-help');
  const start = form(panel, 'form'), grid = area(start, 'field-grid');
  const kind = select(grid, 'kind', 'O que você vai importar', {});
  const file = input(grid, 'file', 'Arquivo CSV', 'file', false); file.accept = '.csv,.tsv,.txt,text/csv';
  const pasted = area(start); make(pasted, 'label', '', 'Ou copie as células no Excel e cole aqui, com a linha de títulos').htmlFor = 'imports-text';
  const text = make(pasted, 'textarea', 'text'); text.rows = 4; text.spellcheck = false;
  const actions = area(start, 'state-actions');
  button(actions, 'read', 'Conferir planilha');
  const download = (content: string, name: string) => {
    const url = URL.createObjectURL(new Blob([content], { type: 'text/csv;charset=utf-8' })), link = doc.createElement('a');
    link.href = url; link.download = name; link.hidden = true;
    doc.body.append(link); link.click(); link.remove(); browser.setTimeout(() => URL.revokeObjectURL(url), 0);
  };
  button(actions, 'model', 'Baixar planilha modelo', () => download(model(kind.value as Kind, c.pilot), kind.value === 'EMPLOYEES' ? 'modelo-funcionarios.csv' : 'modelo-veiculos.csv'));

  const review = make(panel, 'section', 'review'); review.hidden = true;
  const heading = make(review, 'h3', 'heading', 'Confira antes de gravar'); heading.tabIndex = -1; review.setAttribute('aria-labelledby', heading.id);
  const columns = make(review, 'details', 'columns'); make(columns, 'summary', '', 'Colunas da planilha');
  const mapping = area(columns, 'field-grid');
  const more = area(review, 'field-grid'), fallback = select(more, 'unit', 'Unidade das linhas sem unidade', {}, false);
  const activeLabel = make(review, 'label', '', '', 'check-label'), active = make(activeLabel, 'input', 'activate'); active.type = 'checkbox';
  activeLabel.append(' Ativar o que vier com unidade, tanque e leitura do medidor');
  const progress = make(review, 'progress', 'progress'); progress.setAttribute('aria-label', 'Linhas processadas');
  const buttons = area(review, 'state-actions');
  const save = button(buttons, 'save', 'Gravar', () => {
    const count = c.ready.length;
    if (!c.locked && browser.confirm('Gravar ' + (count === 1 ? '1 linha' : count + ' linhas') + ' em ' + c.state.authority!.organization.name + '?')) void c.apply();
  });
  save.className = 'button-primary';
  const stop = button(buttons, 'stop', 'Parar', () => c.stop());
  const report = button(buttons, 'report', 'Baixar linhas a corrigir', () => download(c.report, 'linhas-a-corrigir.csv'));
  button(buttons, 'other', 'Escolher outra planilha', () => { c.reset(); start.reset(); kind.focus(); });
  const groups = (['problems', 'results', 'waiting'] as const).map(id => {
    const box = make(review, 'section', id), name = make(box, 'h4', id + '-title'); box.setAttribute('aria-labelledby', name.id);
    return { box, name, list: make(box, 'ul', id + '-list', '', 'record-list') };
  });

  let owner: unknown, sheet: unknown, drawn: unknown, painted = -1;
  function draw(state: Imports['state']) {
    if (owner !== state.authority) {
      owner = state.authority; start.reset();
      options(kind, Object.fromEntries(c.kinds.map(k => [k, KINDS[k]])));
    }
    const open = !!state.sheet, fresh = open && sheet !== state.sheet;
    start.hidden = open; review.hidden = !open;
    if (fresh) {
      columns.open = !c.mapped; mapping.replaceChildren();
      const choices = { '-1': 'Não importar', ...Object.fromEntries(state.sheet!.header.map((v, i) => [String(i), v || 'Coluna ' + (i + 1)])) };
      for (const f of fieldsOf(state.kind, c.pilot)) {
        const pick = select(mapping, 'column-' + f.key, f.title + (f.required ? '' : ' (opcional)'), choices, !!f.required);
        pick.value = String(state.mapping[f.key]); pick.onchange = () => c.choose({ field: f.key, column: Number(pick.value) });
      }
      options(fallback, { '': 'Deixar sem unidade', ...Object.fromEntries(state.units.map(u => [u.id, u.name])) }); fallback.value = state.fallback;
    }
    sheet = state.sheet;
    activeLabel.hidden = state.kind !== 'VEHICLES'; active.checked = state.activate;
    if (drawn !== state.rows || painted !== state.done || !state.busy) {
      drawn = state.rows; painted = state.done;
      const line = (list: HTMLElement, v: typeof state.rows[number], note: string) => {
        const item = make(list, 'li'); make(item, 'strong', '', 'Linha ' + v.line + (v.title ? ' · ' + v.title : ''));
        make(item, 'p', '', note, 'field-help'); if (v.facts.length) make(item, 'p', '', v.facts.join(' · '), 'field-help');
      };
      const bad = state.rows.filter(v => v.problem), over = state.rows.filter(v => v.outcome !== 'WAITING'), wait = state.rows.filter(v => !v.problem && v.outcome === 'WAITING');
      for (const [i, [rows, name]] of ([[bad, 'Com problema'], [over, 'Resultado'], [wait, 'Prontas para gravar']] as const).entries()) {
        const { box, name: caption, list } = groups[i]; box.hidden = !rows.length; caption.textContent = name + ' (' + rows.length + ')'; list.replaceChildren();
        for (const v of rows) line(list, v, v.problem ? 'Corrija: ' + v.problem + '.' : v.outcome === 'WAITING' ? RESULT.WAITING : RESULT[v.outcome] + (v.reason ? '. ' + v.reason : '.'));
      }
    }
    const left = c.ready.length;
    progress.hidden = !state.started; progress.max = Math.max(1, state.rows.filter(v => v.body).length); progress.value = state.done;
    save.hidden = !left; save.textContent = state.started ? 'Continuar (' + left + ')' : left === 1 ? 'Gravar 1 linha' : 'Gravar ' + left + ' linhas';
    stop.hidden = !state.running;
    report.hidden = state.running || !state.rows.some(v => v.problem || v.reason);
    heading.textContent = !state.started ? 'Confira antes de gravar' : left ? 'Importação em andamento' : 'Resultado da importação';
    update(state, c.retryable);
    for (const el of mapping.querySelectorAll('select')) el.disabled ||= state.started;
    fallback.disabled ||= state.started; active.disabled ||= state.started; text.disabled = state.busy;
    if (state.running) { stop.disabled = state.stopping; doc.getElementById('imports-status')!.textContent = 'Gravando ' + state.done + ' de ' + progress.max + '…'; }
    if (fresh) heading.focus();
  }
  const c = new Imports(api, draw, lost);
  start.onsubmit = async e => {
    e.preventDefault();
    const chosen = file.files?.[0];
    if (chosen && chosen.size > 1024 * 1024) { void c.open(kind.value, new Uint8Array(1024 * 1024 + 1)); return; }
    void c.open(kind.value, chosen ? new Uint8Array(await chosen.arrayBuffer()) : text.value);
  };
  fallback.onchange = () => c.choose({ fallback: fallback.value });
  active.onchange = () => c.choose({ activate: active.checked });
  return c;
}
