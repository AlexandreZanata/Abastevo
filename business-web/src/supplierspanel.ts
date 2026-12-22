import { type AgreementsTransport } from './agreements.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';
import { KIND, STATES, Suppliers, type Supplier } from './suppliers.js';

const cnpj = (v: string) => v.replace(/^(.{2})(.{3})(.{3})(.{4})(.{2})$/, '$1.$2.$3/$4-$5');
export function mountSuppliers(doc: Document, browser: Window, api: AgreementsTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'suppliers');
  title.textContent = 'Fornecedores';
  button(heading, 'load', 'Consultar fornecedores', () => search());
  make(panel, 'p', '', 'Cadastro próprio da empresa para oficinas, peças, postos, locadoras e seguradoras. Ele não altera o mapa público de postos.', 'field-help');
  const filters = form(panel, 'filter'), fields = area(filters, 'field-grid');
  const wanted = input(fields, 'text', 'Nome ou documento completo', 'search', false); wanted.maxLength = 120;
  const kind = select(fields, 'kind', 'Tipo', { '': 'Todos os tipos', ...KIND }, false);
  const situation = select(fields, 'situation', 'Situação', { use: 'Em uso', archived: 'Arquivados' });
  const actions = area(filters, 'state-actions');
  button(actions, 'search', 'Filtrar');
  const create = button(actions, 'new', 'Cadastrar fornecedor', () => edit(null));
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const more = button(panel, 'more', 'Mais fornecedores', () => { void c.list(c.state.filter, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail'); detail.hidden = true;
  let editing: Supplier | null = null;
  let link: ((station: { id: string; name: string } | null) => void) | null = null;
  let saved = 0, last: Suppliers['state']['authority'] = null, listed: unknown = null, found: unknown = null;

  function search() {
    void c.list({ archived: situation.value === 'archived', kind: kind.value, text: wanted.value });
  }
  function close() { detail.replaceChildren(); detail.hidden = true; link = null; editing = null; }
  function edit(v: Supplier | null) {
    if (c.locked || !c.active) return;
    close(); detail.hidden = false; editing = v;
    const caption = make(detail, 'h3', 'heading', v ? 'Editar ' + v.name : 'Novo fornecedor'); caption.tabIndex = -1;
    detail.setAttribute('aria-labelledby', caption.id);
    const editor = form(detail, 'form');
    const group = make(editor, 'fieldset'); make(group, 'legend', '', 'Tipo de fornecedor');
    const choices = Object.entries(KIND).map(([key, label]) => {
      const row = make(group, 'label', '', '', 'check-label'), box = make(row, 'input', 'kind-' + key.toLowerCase());
      box.type = 'checkbox'; box.value = key; box.checked = !!v?.kinds.includes(key as keyof typeof KIND);
      row.append(' ' + label); return box;
    });
    const grid = area(editor, 'field-grid');
    const name = input(grid, 'name', 'Nome'); name.maxLength = 120; name.value = v?.name ?? '';
    const legal = input(grid, 'legal', 'Razão social (opcional)', 'text', false); legal.maxLength = 160; legal.value = v?.legalName ?? '';
    const shown = v?.documentKind === 'CNPJ' ? cnpj(v.document) : v?.document ?? '';
    const document = c.restricted ? null : input(grid, 'document', 'CNPJ ou CPF (opcional)', 'text', false);
    if (document) { document.maxLength = 18; document.value = shown; document.spellcheck = false; }
    const city = input(grid, 'city', 'Município (opcional)', 'text', false); city.maxLength = 120; city.value = v?.municipality ?? '';
    const state = select(grid, 'state', 'UF (opcional)', { '': 'Não informada', ...Object.fromEntries(STATES.map(uf => [uf, uf])) }, false); state.value = v?.state ?? '';
    const contact = c.restricted ? null : input(grid, 'contact', 'Contato (opcional)', 'text', false);
    if (contact) { contact.maxLength = 160; contact.value = v?.contact ?? ''; }
    if (document) make(editor, 'p', '', 'O CPF aparece mascarado. Deixe como está para manter o documento guardado.', 'field-help');
    const station = area(editor), stationGrid = area(station, 'field-grid');
    let linked = v?.station ? { id: v.station, name: v.stationName || 'Posto vinculado' } : null;
    const code = input(stationGrid, 'station-cnpj', 'CNPJ do posto no mapa (opcional)', 'text', false); code.maxLength = 18; code.spellcheck = false;
    button(station, 'station-find', 'Localizar posto', () => { void c.station(code.value); });
    const chosen = make(station, 'p', 'station');
    const unlink = button(station, 'station-remove', 'Remover vínculo', () => show(null));
    const show = (value: typeof linked) => {
      linked = value; unlink.hidden = !value;
      chosen.textContent = value ? 'Vinculado a ' + value.name : 'Sem vínculo com o mapa de postos.';
    };
    const toggle = () => { station.hidden = !choices.some(box => box.value === 'STATION' && box.checked); };
    for (const box of choices) box.onchange = toggle;
    toggle(); show(linked); link = show;
    const actions = area(editor, 'state-actions');
    button(actions, 'save', v ? 'Salvar alterações' : 'Cadastrar');
    button(actions, 'cancel', 'Cancelar', () => { close(); create.focus(); });
    editor.onsubmit = e => {
      e.preventDefault();
      const kinds = choices.filter(box => box.checked).map(box => box.value);
      void c.save(v, { kinds, name: name.value, legalName: legal.value, municipality: city.value, state: state.value,
        station: kinds.includes('STATION') && linked ? linked.id : '',
        ...(document && (!v || document.value !== shown) && { document: document.value }), ...(contact && { contact: contact.value }) }, browser.crypto.randomUUID());
    };
    caption.focus();
  }
  function draw(state: Suppliers['state']) {
    if (last !== state.authority) { last = state.authority; filters.reset(); close(); saved = state.saved; }
    if (state.saved !== saved) { saved = state.saved; close(); create.focus(); }
    if (editing && !state.items.includes(editing)) close();
    if (found !== state.station) { found = state.station; if (state.station) link?.(state.station); }
    create.hidden = !c.active; more.hidden = !state.cursor;
    if (listed !== state.items) {
      listed = state.items; rows.replaceChildren();
      for (const v of state.items) {
        const row = make(rows, 'li');
        make(row, 'strong', '', v.name + ' · ' + v.kinds.map(k => KIND[k]).join(', '));
        const lines = [v.legalName, v.document && v.documentKind + ' ' + (v.documentKind === 'CNPJ' ? cnpj(v.document) : v.document),
          [v.municipality, v.state].filter(Boolean).join(' · '), v.contact && 'Contato ' + v.contact, v.station && 'No mapa como ' + (v.stationName || 'posto sem nome'),
          v.archivedAt && 'Arquivado em ' + dateTime(v.archivedAt)];
        for (const line of lines) if (line) make(row, 'p', '', line);
        if (!c.active || v.archivedAt) continue;
        const actions = area(row, 'state-actions');
        button(actions, '', 'Editar', () => edit(v)).setAttribute('aria-label', 'Editar ' + v.name);
        button(actions, '', 'Arquivar', () => {
          if (!c.locked && browser.confirm('Arquivar ' + v.name + '?\nEle deixa de aparecer para novos registros. Isso não pode ser desfeito.')) void c.archive(v, browser.crypto.randomUUID());
        }).setAttribute('aria-label', 'Arquivar ' + v.name);
      }
    }
    rows.hidden = !state.items.length;
    update(state, c.retryable);
  }
  const c = new Suppliers(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filters.onsubmit = e => { e.preventDefault(); search(); };
  return c;
}
