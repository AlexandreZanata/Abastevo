import { type CompanyTransport } from './api.js';
import { Delegations, lastDay, PASSED, placeName, STANDING, type Choices, type Delegation } from './delegations.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';

const localDay = (at: Date) => [at.getFullYear(), at.getMonth() + 1, at.getDate()].map(n => String(n).padStart(2, '0')).join('-');
export function mountDelegations(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'delegations');
  title.textContent = 'Substituições temporárias';
  button(heading, 'load', 'Consultar substituições', () => { void c.list(false); });
  make(panel, 'p', '', 'Passe para outra pessoa, por alguns dias, uma função que é sua. Ela termina sozinha no dia escolhido, ou antes, se você encerrar ou perder a função. ' +
    'Quem substitui você não decide sobre os seus próprios registros e não pode passar a função adiante.', 'field-help');
  const actions = area(panel, 'state-actions');
  const create = button(actions, 'new', 'Nova substituição', () => { void c.prepare(); });
  button(actions, 'history', 'Ver também as encerradas', () => { void c.list(true); });
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const more = button(panel, 'more', 'Mais substituições', () => { void c.list(c.state.history, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail'); detail.hidden = true;
  let last: Delegations['state']['authority'] = null, listed: unknown = null, offered: Choices | null = null, saved = 0;
  // Where the keyboard goes when the answer arrives: every control is disabled until then.
  let back: HTMLElement | null = null;

  function close() { detail.replaceChildren(); detail.hidden = true; offered = null; }
  // A new search only changes the people; what was typed stays.
  let people: ((choices: Choices) => void) | null = null;
  function edit(choices: Choices) {
    detail.replaceChildren(); detail.hidden = false;
    const caption = make(detail, 'h3', 'heading', 'Nova substituição'); caption.tabIndex = -1;
    detail.setAttribute('aria-labelledby', caption.id);
    const finder = form(detail, 'finder'), find = area(finder, 'field-grid');
    const name = input(find, 'search', 'Procurar pessoa pelo nome', 'search', false); name.maxLength = 80;
    button(finder, 'find', 'Procurar');
    finder.onsubmit = e => { e.preventDefault(); back = member; void c.prepare(name.value); };
    const editor = form(detail, 'form'), grid = area(editor, 'field-grid');
    const member = select(grid, 'member', 'Quem vai substituir você', {});
    const source = select(grid, 'source', 'Sua função', Object.fromEntries(choices.sources.map(s => [s.id, s.role + ' · ' + placeName(s.place)])));
    const role = select(grid, 'role', 'O que a pessoa vai poder fazer', {});
    const unit = select(grid, 'place', 'Onde', {}, false);
    const start = input(grid, 'start', 'Começa em (vazio: agora)', 'date', false), end = input(grid, 'end', 'Vale até o fim do dia', 'date');
    const reason = input(grid, 'reason', 'Motivo'); reason.maxLength = 280;
    const note = make(editor, 'p', 'note', '', 'field-help');
    // The reason and the limits are part of each field for a screen reader.
    end.setAttribute('aria-describedby', note.id); start.setAttribute('aria-describedby', note.id);
    const limits = () => {
      const today = localDay(new Date()), from = start.value && start.value > today ? new Date(start.value + 'T00:00:00').getTime() : Date.now();
      start.min = today; end.min = start.value || today; end.max = Number.isFinite(from) ? lastDay(from, choices.maximum) : '';
      const chosen = choices.sources.find(s => s.id === source.value);
      note.textContent = 'O máximo nesta empresa é de ' + choices.maximum + ' dias. Os dias seguem o horário deste computador.' +
        (chosen?.end ? ' Sua função termina em ' + dateTime(chosen.end) + ' e a substituição termina junto.' : '');
    };
    const fit = () => {
      const chosen = choices.sources.find(s => s.id === source.value);
      options(role, Object.fromEntries((chosen?.roles ?? []).map(r => [r, PASSED[r]])));
      options(unit, chosen?.place.scope === 'ORG' ? { '': 'Toda a empresa', ...Object.fromEntries(choices.units.map(u => [u.id, 'Somente ' + u.name])) } : { '': chosen ? placeName(chosen.place) : '' });
      limits();
    };
    source.onchange = fit; start.onchange = limits; fit();
    people = next => {
      const before = member.value;
      options(member, { '': next.people.length ? 'Escolha a pessoa' : 'Ninguém encontrado', ...Object.fromEntries(next.people.map(p => [p.id, p.name])) });
      if (next.people.some(p => p.id === before)) member.value = before;
    };
    people(choices);
    const buttons = area(editor, 'state-actions');
    const save = button(buttons, 'save', 'Criar substituição');
    button(buttons, 'cancel', 'Cancelar', () => { close(); create.focus(); });
    editor.onsubmit = e => {
      e.preventDefault(); back = save;
      void c.give({ source: source.value, role: role.value, unit: unit.value, member: member.value, start: start.value, end: end.value, reason: reason.value }, browser.crypto.randomUUID());
    };
    caption.focus();
  }
  const between = (v: Delegation) => v.from.id === c.self ? 'Você passou para ' + v.to.name : v.to.id === c.self ? v.from.name + ' passou para você' : v.from.name + ' passou para ' + v.to.name;
  function draw(state: Delegations['state']) {
    if (last !== state.authority) { last = state.authority; close(); saved = state.saved; back = null; }
    if (state.saved !== saved) { saved = state.saved; close(); back = create; }
    if (!state.choices && !c.retryable && !state.busy) close();
    else if (state.choices && state.choices !== offered) {
      const open = !detail.hidden && offered; offered = state.choices;
      if (!state.choices.sources.length) close(); else if (open) people?.(state.choices); else edit(state.choices);
    }
    create.hidden = !c.active; more.hidden = !state.cursor;
    if (listed !== state.items) {
      listed = state.items; rows.replaceChildren();
      for (const v of state.items) {
        const row = make(rows, 'li');
        make(row, 'strong', '', between(v) + ' · ' + STANDING[v.state]);
        make(row, 'p', '', PASSED[v.role] + ' · ' + placeName(v.place));
        make(row, 'p', '', 'De ' + dateTime(v.start) + ' até ' + dateTime(v.end) + (v.ended ? ' · Encerrada em ' + dateTime(v.ended) : ''));
        make(row, 'p', '', 'Motivo: ' + v.reason);
        if (v.state === 'INEFFECTIVE') make(row, 'p', '', 'A função de origem terminou ou o acesso de uma das pessoas não está ativo.');
        if (!v.revocable) continue;
        const label = 'Encerrar substituição: ' + between(v);
        button(area(row, 'state-actions'), '', 'Encerrar agora', () => {
          if (!c.locked && browser.confirm(label + '?\nA pessoa perde na hora o que recebeu. Para voltar, crie outra substituição.')) void c.end(v, browser.crypto.randomUUID());
        }).setAttribute('aria-label', label);
      }
    }
    rows.hidden = !state.items.length;
    update(state, c.retryable);
    if (state.busy || c.retryable || !back) return;
    (!back.isConnected || back.hidden ? c.active ? create : title : back).focus(); back = null;
  }
  const c = new Delegations(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  return c;
}
