import { type CompanyTransport } from './api.js';
import { DECLARED, type Entity, HOLDER, Legal, PLACE, type Place } from './legal.js';
import { controls } from './privatepanel.js';

// A masked CPF has 14 characters too and stays as the server sent it.
export const document14 = (v: string) => v.replace(/^([0-9A-Z]{2})([0-9A-Z]{3})([0-9A-Z]{3})([0-9A-Z]{4})([0-9]{2})$/, '$1.$2.$3/$4-$5');

// Keep the formatter independent of route admission. The current entity
// parser admits DECLARED and REVOKED only. A future private review summary
// must carry its own valid decision, expiry and checked facts.
type LegalStatus = { state: Entity['state'] } |
  { state: 'VERIFIED'; checked: string; decided: string; until: string };

export function legalStatusText(summary: LegalStatus, now: number): string {
  if (summary.state === 'DECLARED') return 'Declarado pela empresa';
  if (summary.state === 'REVOKED') return 'Revogado';
  if (summary.state !== 'VERIFIED') return 'Sem verificação vigente';
  const decided = Date.parse(summary.decided), until = Date.parse(summary.until);
  const checked = summary.checked.trim();
  if (!checked || [...checked].length > 280 || /[\p{Cc}\p{Cs}]/u.test(checked) ||
      !Number.isFinite(now) || !Number.isFinite(decided) || !Number.isFinite(until) || decided > now || until <= decided) {
    return 'Sem verificação vigente';
  }
  if (until <= now) return 'Verificação vencida';
  const day = new Intl.DateTimeFormat('pt-BR', { timeZone: 'UTC' }).format(decided);
  return 'Verificado em ' + day + ': ' + checked;
}

export function mountLegal(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'legal');
  title.textContent = 'CNPJ e estabelecimentos';
  button(heading, 'load', 'Consultar cadastros', () => { void c.list(); });
  make(panel, 'p', '', 'Declare os documentos da empresa e de cada filial. A declaração não é uma verificação do Abastevo.', 'field-help');
  const filter = select(area(panel, 'field-grid'), 'filter', 'Situação', DECLARED);
  const rows = make(panel, 'ul', 'list', '', 'record-list'), next = button(panel, 'next', 'Mais cadastros', () => { void c.list(c.state.filter, true); });
  const id = () => browser.crypto.randomUUID();
  const placeFields = (parent: HTMLElement, key: string) => {
    const role = select(parent, key + '-role', 'Tipo', PLACE), trade = input(parent, key + '-trade', 'Nome fantasia (opcional)', 'text', false), city = input(parent, key + '-city', 'Código IBGE do município (opcional)', 'text', false);
    trade.maxLength = 120; city.maxLength = 7; city.inputMode = 'numeric';
    return { fields: [role, trade, city] as (HTMLInputElement | HTMLSelectElement)[], value: () => ({ role: role.value, name: trade.value, city: city.value.trim() }),
      fill: (v: Place) => { role.value = v.role; trade.value = v.name; city.value = v.city; } };
  };

  const add = make(panel, 'details', 'new'); make(add, 'summary', '', 'Novo cadastro');
  const create = form(add, 'create'), grid = area(create, 'field-grid');
  const kind = select(grid, 'kind', 'Tipo de cadastro', HOLDER), legal = input(grid, 'name', 'Razão social ou nome completo'), number = input(grid, 'number', 'CNPJ ou CPF');
  legal.maxLength = 120; number.maxLength = 32;
  const first = placeFields(grid, 'new');
  make(create, 'p', 'purpose', 'O CPF é usado só para verificar e assinar acordos e aparece mascarado no painel.', 'field-help');
  button(create, 'create-save', 'Declarar');

  const detail = make(panel, 'article', 'detail'), name = make(detail, 'h3', 'heading'), facts = make(detail, 'p', 'facts', '', 'field-help'); name.tabIndex = -1;
  const reveal = button(detail, 'reveal', 'Mostrar CPF completo', () => { if (!c.locked && browser.confirm('Mostrar o CPF completo? A consulta fica registrada na auditoria.')) void c.reveal(); });
  const withdraw = button(detail, 'withdraw', 'Retirar declaração', () => {
    if (c.state.item && !c.locked && browser.confirm('Retirar a declaração de “' + c.state.item.name + '”?')) void c.withdraw(id());
  });
  const houses = make(detail, 'section', 'houses'); make(houses, 'h4', '', 'Estabelecimentos');
  const places = make(houses, 'ul', 'places', '', 'record-list'), morePlaces = button(houses, 'places-next', 'Mais estabelecimentos', () => { void c.nextPlaces(); });
  const edit = form(houses, 'edit'), editing = make(edit, 'p', 'editing'), editGrid = area(edit, 'field-grid'), changed = placeFields(editGrid, 'edit');
  editing.tabIndex = -1; button(edit, 'edit-save', 'Salvar estabelecimento');
  const extra = make(houses, 'details', 'add'); make(extra, 'summary', '', 'Novo estabelecimento');
  const branch = form(extra, 'branch'), branchGrid = area(branch, 'field-grid'), branchNumber = input(branchGrid, 'branch-number', 'CNPJ'), second = placeFields(branchGrid, 'branch');
  branchNumber.maxLength = 32; button(branch, 'branch-save', 'Cadastrar estabelecimento');

  let shown = '', saved = '', chosen = '';
  const person = () => {
    for (const el of first.fields) el.parentElement!.hidden = kind.value === 'NATURAL_PERSON';
    doc.getElementById('legal-purpose')!.hidden = kind.value !== 'NATURAL_PERSON';
  };
  function draw(state: Legal['state']) {
    const { item } = state;
    if (state.saved !== saved) { saved = state.saved; create.reset(); branch.reset(); person(); add.open = extra.open = false; chosen = ''; }
    if (item?.id !== shown) chosen = '';
    if (!state.busy) filter.value = state.filter;
    add.hidden = !c.writes; rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const v of state.items) {
      const row = make(rows, 'li'); if (v.id === item?.id) row.setAttribute('aria-current', 'true');
      make(make(row, 'p'), 'strong', '', v.name); make(row, 'p', '', document14(v.identifier), 'field-help');
      button(row, '', 'Abrir', () => { void c.open(v.id); }).setAttribute('aria-label', 'Abrir ' + v.name);
    }
    detail.hidden = !item;
    if (item) { name.textContent = item.name; facts.textContent = [HOLDER[item.kind], document14(state.full || item.identifier), legalStatusText(item, Date.now())].join(' · '); }
    reveal.hidden = !c.edits || item?.kind !== 'NATURAL_PERSON' || !!state.full; withdraw.hidden = !c.edits;
    houses.hidden = !c.houses; places.replaceChildren(); morePlaces.hidden = !state.morePlaces; extra.hidden = !c.edits;
    for (const v of state.places) {
      const row = make(places, 'li'), label = v.name || document14(v.cnpj);
      make(row, 'strong', '', label); make(row, 'p', '', [document14(v.cnpj), PLACE[v.role], v.city && 'Município ' + v.city].filter(Boolean).join(' · '), 'field-help');
      if (c.edits) button(row, '', 'Editar', () => { if (c.locked) return; chosen = v.id; changed.fill(v); draw(c.state); editing.focus(); }).setAttribute('aria-label', 'Editar ' + label);
    }
    if (item && !state.places.length) make(places, 'li', '', 'Nenhum estabelecimento.');
    const place = state.places.find(v => v.id === chosen);
    edit.hidden = !place || !c.edits; editing.textContent = place ? 'Editando ' + (place.name || document14(place.cnpj)) : '';
    update(state, c.retryable);
    if (!state.busy) { if (item && item.id !== shown) name.focus(); shown = item?.id ?? ''; }
  }
  const c = new Legal(api, draw, lost);
  person(); kind.onchange = person; retry.onclick = () => { void c.retry(); };
  filter.onchange = () => { void c.list(filter.value as Entity['state']); };
  create.onsubmit = e => { e.preventDefault(); void c.create(kind.value, legal.value, number.value, { cnpj: '', ...first.value() }, id()); };
  branch.onsubmit = e => { e.preventDefault(); void c.addPlace({ cnpj: branchNumber.value, ...second.value() }, id()); };
  edit.onsubmit = e => { e.preventDefault(); void c.changePlace(chosen, { cnpj: '', ...changed.value() }, id()); };
  return c;
}
