import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';
import { KIND, type Kind, MOVE, STATE, Structure } from './structure.js';

export function mountStructure(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'structure');
  title.textContent = 'Estrutura da empresa';
  button(heading, 'load', 'Consultar cadastros', () => { void c.list(); });
  make(panel, 'p', '', 'Unidades, centros de custo e equipes organizam a operação e os relatórios. Fazer parte de uma equipe não dá acesso ao painel.', 'field-help');
  const filters = area(panel, 'field-grid');
  const kind = select(filters, 'kind', 'Cadastro', KIND), filter = select(filters, 'filter', 'Situação', STATE);
  const add = make(panel, 'details', 'new'), addTitle = make(add, 'summary', '', 'Novo cadastro');
  const create = form(add, 'create'), editor = (parent: HTMLElement, prefix: string) => {
    const grid = area(parent, 'field-grid');
    const name = input(grid, prefix + '-name', 'Nome'), code = input(grid, prefix + '-code', 'Código');
    const zone = input(grid, prefix + '-zone', 'Fuso horário (opcional)', 'text', false), unit = select(grid, prefix + '-unit', 'Unidade da equipe', {}, false);
    name.maxLength = code.maxLength = 120; zone.maxLength = 128; zone.placeholder = 'America/Sao_Paulo';
    return { name, code, zone, unit };
  };
  const fresh = editor(create, 'new'); button(create, 'create-save', 'Salvar cadastro');
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais registros', () => { void c.list(c.state.kind, c.state.filter, true); });
  const detail = make(panel, 'article', 'detail'), name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const facts = make(detail, 'p', 'facts', '', 'field-help');
  const edit = form(detail, 'edit'), current = editor(edit, 'edit');
  button(edit, 'edit-save', 'Salvar alterações');
  const move = button(detail, 'move', '', () => {
    const { item, authority } = c.state;
    if (!item || !authority || c.locked) return;
    const action = item.state === 'ACTIVE' ? 'archive' : 'restore';
    if (browser.confirm(MOVE[action] + ' “' + item.name + '” em ' + authority.organization.name + '?')) void c.move(action, browser.crypto.randomUUID());
  });
  const team = make(detail, 'section', 'team');
  make(team, 'h4', '', 'Integrantes');
  const members = make(team, 'ul', 'members', '', 'record-list');
  const moreMembers = button(team, 'members-next', 'Mais integrantes', () => { void c.moreMembers(); });
  const search = input(area(team, 'field-grid'), 'search', 'Nome, matrícula ou cargo', 'search', false);
  search.maxLength = 200;
  const find = button(team, 'find', 'Incluir funcionário', () => { void c.findPeople(false, search.value.trim()); });
  const join = form(team, 'join'), person = select(join, 'person', 'Funcionário', {});
  const morePeople = button(join, 'people-next', 'Mais funcionários', () => { void c.findPeople(true); });
  button(join, 'join-save', 'Incluir na equipe');
  let last: unknown = null, shown = '', saved = '', pickable: unknown = null;
  function visible(fields: ReturnType<typeof editor>, k: Kind) {
    for (const [el, on] of [[fields.code, k !== 'teams'], [fields.zone, k === 'units'], [fields.unit, k === 'teams']] as const) el.parentElement!.hidden = !on;
    fields.code.required = k !== 'teams';
  }
  function draw(state: Structure['state']) {
    const { authority, item, units } = state;
    if (last !== authority) { last = authority; create.reset(); add.open = false; shown = saved = ''; }
    if (!state.busy) { kind.value = state.kind; filter.value = state.filter; }
    visible(fresh, state.kind); visible(current, state.kind);
    const names = { '': 'Sem unidade', ...Object.fromEntries(units.map(u => [u.id, u.name])) };
    if (state.saved !== saved) { saved = state.saved; if (saved && !item) { create.reset(); add.open = false; } }
    addTitle.textContent = { units: 'Nova unidade', 'cost-centres': 'Novo centro de custo', teams: 'Nova equipe' }[state.kind];
    const chosen = fresh.unit.value;
    options(fresh.unit, names); if (units.some(u => u.id === chosen)) fresh.unit.value = chosen;
    add.hidden = !c.active; rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const entry of state.items) {
      const row = make(rows, 'li');
      if (entry.id === item?.id) row.setAttribute('aria-current', 'true');
      make(make(row, 'p'), 'strong', '', [entry.name, entry.code].filter(Boolean).join(' · '));
      if (entry.unit) make(row, 'p', '', units.find(u => u.id === entry.unit)?.name ?? 'Unidade arquivada', 'field-help');
      button(row, '', 'Abrir', () => { void c.open(entry.id); }).setAttribute('aria-label', 'Abrir ' + entry.name);
    }
    detail.hidden = !item;
    const key = item ? item.id + ':' + item.revision : '';
    if (item && key !== shown) {
      name.textContent = item.name;
      facts.textContent = (item.state === 'ACTIVE' ? 'Ativo' : 'Arquivado') + ' · Revisão ' + item.revision;
      options(current.unit, item.unit && !units.some(u => u.id === item.unit) ? { ...names, [item.unit]: 'Unidade arquivada' } : names);
      current.name.value = item.name; current.code.value = item.code; current.zone.value = item.zone; current.unit.value = item.unit;
      move.textContent = item.state === 'ACTIVE' ? 'Arquivar cadastro' : 'Restaurar cadastro';
    }
    team.hidden = state.kind !== 'teams'; members.replaceChildren();
    for (const m of state.members) {
      const row = make(members, 'li');
      make(row, 'strong', '', m.name); make(row, 'p', '', 'Desde ' + dateTime(m.since), 'field-help');
      if (c.active && item?.state === 'ACTIVE') button(row, '', 'Retirar da equipe', () => {
        if (!c.locked && browser.confirm('Retirar ' + m.name + ' da equipe ' + item.name + '?')) void c.link('remove', m.employee, browser.crypto.randomUUID());
      }).setAttribute('aria-label', 'Retirar ' + m.name + ' da equipe');
    }
    if (!state.members.length) make(members, 'li', '', 'Nenhum integrante nesta equipe.');
    moreMembers.hidden = !state.membersCursor;
    const joinable = c.active && c.people && item?.state === 'ACTIVE';
    search.parentElement!.hidden = find.hidden = !joinable;
    if (!joinable) search.value = '';
    find.textContent = state.people.length ? 'Buscar funcionários' : 'Incluir funcionário'; join.hidden = !joinable || !state.people.length; morePeople.hidden = !state.peopleCursor;
    if (pickable !== state.people) { pickable = state.people; options(person, { '': 'Selecione um funcionário', ...Object.fromEntries(state.people.map(p => [p.id, p.name])) }); }
    move.hidden = edit.hidden = !c.active;
    update(state, c.retryable);
    if (item && key !== shown && !state.busy) name.focus();
    if (!state.busy) shown = key;
  }
  const c = new Structure(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  // Half-typed text of one register never becomes a record of another.
  kind.addEventListener('change', () => { create.reset(); add.open = false; });
  kind.onchange = filter.onchange = () => { void c.list(kind.value as Kind, filter.value as keyof typeof STATE); };
  const values = (f: ReturnType<typeof editor>) => ({ name: f.name.value.trim(), code: f.code.value.trim(), zone: f.zone.value.trim(), unit: f.unit.value });
  create.onsubmit = e => { e.preventDefault(); void c.create(values(fresh), browser.crypto.randomUUID()); };
  edit.onsubmit = e => { e.preventDefault(); void c.change(values(current), browser.crypto.randomUUID()); };
  join.onsubmit = e => { e.preventDefault(); void c.link('add', person.value, browser.crypto.randomUUID()); };
  return c;
}
