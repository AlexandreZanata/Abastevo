import { type CompanyTransport } from './api.js';
import { dateTime, distance, duration, money, product, quantity } from './format.js';
import { type Batch, columnsOf, type Entry, FuelHistory, model, shown } from './history.js';
import { controls } from './privatepanel.js';

const FILL = { FULL: 'tanque completo', PARTIAL: 'sem completar o tanque', UNKNOWN: '' };
const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);
const plural = (n: number, one: string, many: string) => n === 1 ? '1 ' + one : n + ' ' + many;

export function mountHistory(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'history');
  title.textContent = 'Histórico de abastecimentos';
  button(area(heading, 'state-actions'), 'load', 'Lotes importados', () => { void c.list(); });
  make(panel, 'p', '', 'Traga os abastecimentos de antes do Abastevo em uma planilha de até 500 linhas. Eles entram como informados pela empresa: sem motorista, sem comprovante e sem aprovação. Aparecem marcados em Consumo por veículo e não viram despesa, reembolso ou aviso.', 'field-help');
  const start = form(panel, 'form'), grid = area(start, 'field-grid');
  const file = input(grid, 'file', 'Arquivo CSV', 'file', false); file.accept = '.csv,.tsv,.txt,text/csv';
  const pasted = area(start); make(pasted, 'label', '', 'Ou copie as células no Excel e cole aqui, com a linha de títulos').htmlFor = 'history-text';
  const text = make(pasted, 'textarea', 'text'); text.rows = 4; text.spellcheck = false;
  make(start, 'p', '', 'A planilha é lida neste computador. O arquivo não é enviado. Só seguem as colunas da planilha modelo, e nenhuma delas pede nome ou CPF de motorista.', 'field-help');
  const actions = area(start, 'state-actions');
  button(actions, 'open', 'Conferir planilha');
  const download = (content: string, name: string) => {
    const url = URL.createObjectURL(new Blob([content], { type: 'text/csv;charset=utf-8' })), link = doc.createElement('a');
    link.href = url; link.download = name; link.hidden = true;
    doc.body.append(link); link.click(); link.remove(); browser.setTimeout(() => URL.revokeObjectURL(url), 0);
  };
  button(actions, 'model', 'Baixar planilha modelo', () => download(model(c.pilot), 'modelo-historico-abastecimentos.csv'));

  const review = make(panel, 'section', 'review'); review.hidden = true;
  const caption = make(review, 'h3', 'heading', 'Confira antes de importar'); caption.tabIndex = -1; review.setAttribute('aria-labelledby', caption.id);
  const columns = make(review, 'details', 'columns'); make(columns, 'summary', '', 'Colunas da planilha');
  const mapping = area(columns, 'field-grid');
  const totals = make(review, 'p', 'totals'), answers = make(review, 'p', 'answers', '', 'field-help');
  const buttons = area(review, 'state-actions');
  const verify = button(buttons, 'verify', 'Conferir linhas', () => { void c.preview(); });
  const save = button(buttons, 'save', 'Importar', () => {
    const { preview, authority } = c.state;
    if (c.locked || !preview || !authority) return;
    if (browser.confirm('Importar ' + plural(preview.accepted, 'abastecimento', 'abastecimentos') + ' em ' + authority.organization.name + '?\n' + quantity(preview.quantity) + ' e ' + money(preview.paid) + ' ao todo.\n' +
      'Você responde por este lote: ninguém mais aprova estas linhas. Se houver erro, o lote pode ser desfeito inteiro, com um motivo.')) void c.confirm();
  });
  save.className = 'button-primary';
  const report = button(buttons, 'report', 'Baixar linhas a corrigir', () => download(c.report, 'historico-linhas-a-corrigir.csv'));
  button(buttons, 'other', 'Escolher outra planilha', () => { c.reset(); start.reset(); file.focus(); });
  const groups = (['problems', 'doubts', 'ready'] as const).map(id => {
    const box = make(review, 'section', id), name = make(box, 'h4', id + '-title'); box.setAttribute('aria-labelledby', name.id);
    return { box, name, list: make(box, 'ul', id + '-list', '', 'record-list') };
  });

  const batches = make(panel, 'ul', 'list', '', 'record-list');
  const more = button(panel, 'more', 'Mais lotes', () => { void c.list(true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail'); detail.hidden = true;
  const name = make(detail, 'h3', 'detail-heading'); name.tabIndex = -1; detail.setAttribute('aria-labelledby', name.id);
  const about = make(detail, 'p', 'detail-about'), lines = make(detail, 'ul', 'lines', '', 'record-list');
  const next = button(detail, 'next', 'Mais linhas', () => { if (c.state.opened) void c.read(c.state.opened.id, true); });
  const undo = form(detail, 'undo'); make(undo, 'h4', '', 'Desfazer o lote inteiro');
  make(undo, 'p', '', 'As linhas saem das consultas e podem ser importadas de novo. O lote e o motivo ficam no histórico. Nada além deste lote muda.', 'field-help');
  const reason = input(area(undo, 'field-grid'), 'reason', 'Motivo'); reason.maxLength = 280;
  button(undo, 'undo-save', 'Desfazer lote');

  const span = (b: Batch) => b.first === b.last ? shown(b.first) : shown(b.first) + ' a ' + shown(b.last);
  const summary = (b: Batch) => [plural(b.lines, 'abastecimento', 'abastecimentos') + ' de ' + plural(b.vehicles, 'veículo', 'veículos'), quantity(b.quantity), money(b.paid),
    b.doubts ? plural(b.doubts, 'leitura não usada', 'leituras não usadas') : ''].filter(Boolean).join(' · ');
  const person = (name: string) => ' por ' + (name || 'uma pessoa sem nome no cadastro');
  const origin = (b: Batch) => 'Importado em ' + dateTime(b.at) + person(b.by) + (b.file ? ', de um arquivo' : ', de células coladas') +
    (b.undone ? '. Desfeito em ' + dateTime(b.undone.at) + person(b.undone.by) + ': ' + b.undone.reason : '');
  const row = (list: HTMLElement, v: Entry, note: string) => {
    const item = make(list, 'li'); make(item, 'strong', '', 'Linha ' + v.line + (v.title && ' · ' + v.title));
    if (note) make(item, 'p', '', note); if (v.facts.length) make(item, 'p', '', v.facts.join(' · '), 'field-help');
  };
  let owner: unknown, sheet: unknown, drawn: unknown, done = false, listed: unknown, opened: Batch | null = null, painted: unknown;
  function draw(state: FuelHistory['state']) {
    if (owner !== state.authority) { owner = state.authority; start.reset(); undo.reset(); }
    const open = !!state.sheet, fresh = open && sheet !== state.sheet;
    start.hidden = open; review.hidden = !open;
    if (fresh) {
      columns.open = !c.mapped; mapping.replaceChildren();
      const choices = { '-1': 'Não usar', ...Object.fromEntries(state.sheet!.header.map((v, i) => [String(i), v || 'Coluna ' + (i + 1)])) };
      for (const f of columnsOf(c.pilot)) {
        const pick = select(mapping, 'column-' + f.key, f.title + (f.required ? '' : ' (opcional)'), choices, !!f.required);
        pick.value = String(state.mapping[f.key]); pick.onchange = () => c.choose(f.key, Number(pick.value));
      }
    }
    sheet = state.sheet;
    const { preview, stored } = state, bad = state.rows.filter(v => v.problems.length), good = state.rows.filter(v => !v.problems.length);
    if (drawn !== state.rows || fresh || done !== !!stored) {
      drawn = state.rows; done = !!stored;
      const checked = !!(preview || stored);
      for (const [i, [rows, label]] of ([[bad, stored ? 'Não entraram' : 'Não entram'], [good.filter(v => v.doubt), (stored ? 'Entraram' : 'Entram') + ' sem usar a leitura do medidor'], [good.filter(v => !v.doubt), stored ? 'Entraram' : checked ? 'Entram' : 'A conferir']] as const).entries()) {
        const { box, name: groupTitle, list } = groups[i]; box.hidden = !rows.length; groupTitle.textContent = label + ' (' + rows.length + ')'; list.replaceChildren();
        for (const v of rows) row(list, v, v.problems.length ? sentence(v.problems.join('; ')) + '.' : v.doubt ? 'A leitura contradiz outras leituras deste veículo.' : '');
      }
    }
    caption.textContent = stored ? 'Lote importado' : 'Confira antes de importar';
    totals.textContent = stored ? summary(stored) + ' · ' + span(stored) : preview?.accepted ? plural(preview.accepted, 'abastecimento', 'abastecimentos') + ' · ' + quantity(preview.quantity) + ' · ' + money(preview.paid) : '';
    totals.hidden = !totals.textContent;
    answers.textContent = stored ? origin(stored) + '. Ninguém mais aprovou estas linhas.' : 'Quem importa responde pelo lote. Nenhuma outra pessoa aprova estas linhas.';
    answers.hidden = !stored && !preview?.accepted;
    verify.hidden = !!preview || !!stored || !c.mapped || !c.sendable;
    save.hidden = !preview?.accepted; if (preview) save.textContent = 'Importar ' + plural(preview.accepted, 'abastecimento', 'abastecimentos');
    report.hidden = !(preview || stored || !c.sendable) || !state.rows.some(v => v.problems.length || v.doubt);
    columns.hidden = !!stored;

    if (listed !== state.batches) {
      listed = state.batches; batches.replaceChildren();
      for (const b of state.batches) {
        const li = make(batches, 'li'); make(li, 'strong', '', (b.undone ? 'Desfeito · ' : '') + span(b));
        make(li, 'p', '', summary(b)); make(li, 'p', '', origin(b), 'field-help');
        button(area(li, 'state-actions'), '', b.undone || !c.active ? 'Ver linhas' : 'Ver linhas ou desfazer', () => { void c.read(b.id); }).setAttribute('aria-label', 'Ver o lote de ' + span(b) + ', importado em ' + dateTime(b.at));
      }
    }
    batches.hidden = !state.batches.length; more.hidden = !state.cursor;
    const changed = opened !== state.opened; let read = false;
    if (changed || painted !== state.lines) {
      const same = opened?.id === state.opened?.id && state.lines.length > lines.childElementCount;
      opened = state.opened; painted = state.lines; lines.replaceChildren();
      if (opened) {
        name.textContent = (opened.undone ? 'Lote desfeito de ' : 'Lote de ') + span(opened); about.textContent = summary(opened) + '. ' + origin(opened) + '.';
        for (const v of state.lines) {
          const li = make(lines, 'li'); make(li, 'strong', '', 'Linha ' + v.line + ' · ' + v.vehicle);
          make(li, 'p', '', [shown(v.day) + (v.time && ' às ' + v.time), product(v.product), quantity(v.quantity), money(v.paid), FILL[v.fill]].filter(Boolean).join(' · '));
          const facts = [v.reading === undefined ? 'Sem leitura do medidor' : 'Medidor em ' + (v.hours ? duration(v.reading) : distance(v.reading)) + (v.doubt ? ', em dúvida e não usada' : ''), v.supplier, v.note];
          make(li, 'p', '', facts.filter(Boolean).join(' · '), 'field-help');
        }
      }
      detail.hidden = !opened; undo.hidden = !opened || !!opened.undone || !c.active;
      if (opened?.undone) undo.reset();
      read = changed && !!opened && !same;
    }
    next.hidden = !state.next;
    update(state, c.retryable);
    panel.hidden ||= !c.allowed;
    text.disabled = state.busy;
    for (const el of mapping.querySelectorAll('select')) el.disabled ||= !!stored;
    if (fresh) caption.focus(); else if (read) name.focus();
  }
  const c = new FuelHistory(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  start.onsubmit = async e => {
    e.preventDefault();
    const chosen = file.files?.[0];
    if (chosen && chosen.size > 1024 * 1024) { void c.open(new Uint8Array(1024 * 1024 + 1)); return; }
    void c.open(chosen ? new Uint8Array(await chosen.arrayBuffer()) : text.value);
  };
  undo.onsubmit = e => {
    e.preventDefault();
    const { opened: current, authority } = c.state;
    if (c.locked || !current || !authority) return;
    if (reason.value.trim() && !browser.confirm('Desfazer o lote de ' + span(current) + ' em ' + authority.organization.name + '?\n' + summary(current) + '\nSó pode ser feito uma vez, e vale para o lote inteiro.')) return;
    void c.undo(reason.value.trim());
  };
  return c;
}
