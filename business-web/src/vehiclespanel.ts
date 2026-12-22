import { type CompanyTransport } from './api.js';
import { KINDS, PERIODS, STATES } from './fleet.js';
import { dateTime, instant } from './format.js';
import { controls } from './privatepanel.js';
import { type AssetState, type Belonging, BLOCK, BOOKING, type Change, DISPOSAL, Vehicles } from './vehicles.js';

const CONFIRM: Record<Change, string> = {
  DEACTIVATE: 'Retirar de uso', REACTIVATE: 'Voltar a usar', DISPOSE: 'Registrar a baixa de', REVERT_DISPOSAL: 'Desfazer a baixa de', ARCHIVE: 'Arquivar em definitivo', DISCARD: 'Descartar o rascunho de',
};

export function mountVehicles(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'vehicles');
  title.textContent = 'Situação e agenda dos veículos';
  button(heading, 'load', 'Consultar veículos', () => { void c.list(); });
  make(panel, 'p', '', 'Reserve um veículo, bloqueie o uso e registre venda, baixa ou retorno. O histórico nunca é apagado.', 'field-help');
  const filter = select(area(panel, 'field-grid'), 'filter', 'Situação', STATES);
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais veículos', () => { void c.list(c.state.filter, true); });
  const detail = make(panel, 'article', 'detail'), name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const facts = make(detail, 'p', 'facts', '', 'field-help');
  const id = () => browser.crypto.randomUUID();
  const block = (key: string, text: string) => { const part = make(detail, 'section', key); make(part, 'h4', '', text); return part; };

  const life = block('life', 'Situação');
  const act = (change: Change, fields = {}) => {
    const { item, authority } = c.state;
    if (item && authority && c.can(change) && !c.locked && browser.confirm(CONFIRM[change] + ' “' + item.name + '” em ' + authority.organization.name + '?')) void c.change(change, id(), fields);
  };
  const direct = area(life);
  const buttons = ([['REACTIVATE', 'Voltar a usar'], ['ARCHIVE', 'Arquivar'], ['DISCARD', 'Descartar rascunho']] as [Change, string][]).map(([change, text]) => [change, button(direct, change.toLowerCase(), text, () => act(change))] as const);
  const stop = form(life, 'stop'), stopReason = input(area(stop, 'field-grid'), 'stop-reason', 'Motivo'); stopReason.maxLength = 280;
  const stopSave = button(stop, 'stop-save', '');
  const leave = make(life, 'details', 'leave'); make(leave, 'summary', '', 'Vender, devolver ou dar baixa');
  const sale = form(leave, 'sale'), saleGrid = area(sale, 'field-grid');
  const saleKind = select(saleGrid, 'sale-kind', 'Tipo de baixa', DISPOSAL), saleAt = input(saleGrid, 'sale-at', 'Data e hora', 'datetime-local'), saleReason = input(saleGrid, 'sale-reason', 'Motivo');
  saleReason.maxLength = 280; button(sale, 'sale-save', 'Registrar baixa');
  const steps = make(life, 'ul', 'steps', '', 'record-list');
  const moreSteps = button(life, 'steps-next', 'Mudanças anteriores', () => { void c.next('steps'); });

  const got = make(life, 'details', 'acquisition'); make(got, 'summary', '', 'Data de aquisição');
  const gotForm = form(got, 'acquisition-form'), gotAt = input(area(gotForm, 'field-grid'), 'acquired-at', 'Data e hora', 'datetime-local');
  button(gotForm, 'acquisition-save', 'Registrar aquisição');

  const hitch = block('hitch', 'Implementos'), links = make(hitch, 'ul', 'links', '', 'record-list');
  const moreLinks = button(hitch, 'links-next', 'Engates anteriores', () => { void c.next('links'); });
  const loose = input(area(hitch, 'field-grid'), 'detach-reason', 'Motivo do desengate (opcional)', 'text', false);
  const join = make(hitch, 'details', 'join'); make(join, 'summary', '', 'Engatar');
  const joinForm = form(join, 'join-form'), joinGrid = area(joinForm, 'field-grid');
  const pair = select(joinGrid, 'pair', 'Equipamento', { '': 'Escolha' }), joinFrom = input(joinGrid, 'join-from', 'Início (vazio: agora)', 'datetime-local', false);
  const findPair = button(joinForm, 'pairs', 'Procurar equipamento', () => { void c.findPairs(); });
  const morePairs = button(joinForm, 'pairs-next', 'Mais equipamentos', () => { void c.findPairs(true); });
  const joinSave = button(joinForm, 'join-save', 'Engatar implemento');

  const owner = block('belonging', 'Unidade e centro de custo');
  const ask = button(owner, 'belonging-load', 'Ver histórico', () => { void c.belongings(); });
  const periods = make(owner, 'ul', 'belongings', '', 'record-list');

  const agenda = block('agenda', 'Reservas'), bookings = make(agenda, 'ul', 'bookings', '', 'record-list');
  const moreBookings = button(agenda, 'bookings-next', 'Mais reservas', () => { void c.next('bookings'); });
  const why = input(area(agenda, 'field-grid'), 'cancel-reason', 'Motivo do cancelamento (opcional)', 'text', false);
  const add = make(agenda, 'details', 'book'); make(add, 'summary', '', 'Nova reserva');
  const book = form(add, 'book-form'), bookGrid = area(book, 'field-grid');
  const from = input(bookGrid, 'from', 'Início', 'datetime-local'), to = input(bookGrid, 'to', 'Fim', 'datetime-local');
  const purpose = input(bookGrid, 'purpose', 'Finalidade'); purpose.maxLength = 280;
  const person = select(bookGrid, 'person', 'Funcionário (opcional)', { '': 'Sem funcionário definido' }, false);
  const find = button(book, 'find', 'Escolher funcionário', () => { void c.findPeople(); });
  const morePeople = button(book, 'people-next', 'Mais funcionários', () => { void c.findPeople(true); });
  const sure = make(make(book, 'label', '', '', 'check-label'), 'input', 'sure'); sure.type = 'checkbox'; sure.parentElement!.append(' Confirmar a reserva agora');
  button(book, 'book-save', 'Reservar veículo');

  const closed = block('blocks', 'Bloqueios'), blocks = make(closed, 'ul', 'holds', '', 'record-list');
  const moreBlocks = button(closed, 'holds-next', 'Mais bloqueios', () => { void c.next('blocks'); });
  const free = input(area(closed, 'field-grid'), 'free-reason', 'Motivo da liberação', 'text', false); why.maxLength = free.maxLength = loose.maxLength = 280;
  const hold = make(closed, 'details', 'hold'); make(hold, 'summary', '', 'Bloquear veículo');
  const holdForm = form(hold, 'hold-form'), holdGrid = area(holdForm, 'field-grid');
  const holdKind = select(holdGrid, 'hold-kind', 'Motivo do bloqueio', BLOCK), holdNote = input(holdGrid, 'hold-note', 'Observação (opcional)', 'text', false);
  const holdFrom = input(holdGrid, 'hold-from', 'Início (vazio: agora)', 'datetime-local', false), holdTo = input(holdGrid, 'hold-to', 'Fim (opcional)', 'datetime-local', false);
  holdNote.maxLength = 280; button(holdForm, 'hold-save', 'Bloquear uso');

  const forms = [stop, sale, book, holdForm, gotForm, joinForm], folds = [leave, add, hold, got, join];
  const closeForms = () => { for (const f of forms) f.reset(); for (const f of folds) f.open = false; };
  let shown = '', saved = '', pickable: unknown = null, pairable: unknown = null;
  function draw(state: Vehicles['state']) {
    const { item } = state;
    if (!state.busy) filter.value = state.filter;
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const v of state.items) {
      const row = make(rows, 'li');
      if (v.id === item?.id) row.setAttribute('aria-current', 'true');
      make(make(row, 'p'), 'strong', '', [v.name, v.plate, v.fleet_number].filter(Boolean).join(' · '));
      button(row, '', 'Abrir', () => { void c.open(v.id); }).setAttribute('aria-label', 'Abrir ' + v.name);
    }
    detail.hidden = !item;
    const current = item?.id ?? '';
    if (current !== shown || state.saved !== saved) { saved = state.saved; closeForms(); why.value = free.value = loose.value = ''; }
    why.parentElement!.hidden = !c.books || !state.bookings.some(b => b.state === 'REQUESTED' || b.state === 'CONFIRMED');
    if (item) { name.textContent = item.name; facts.textContent = [KINDS[item.kind], STATES[item.state], item.plate, item.category.label, item.acquired_at && 'Adquirido em ' + dateTime(item.acquired_at), 'Revisão ' + item.revision].filter(Boolean).join(' · '); }
    for (const [change, control] of buttons) control.hidden = !c.can(change);
    direct.hidden = buttons.every(([, control]) => control.hidden);
    stop.hidden = !c.can('DEACTIVATE') && !c.can('REVERT_DISPOSAL'); stopSave.textContent = c.can('REVERT_DISPOSAL') ? 'Desfazer baixa' : 'Retirar de uso';
    leave.hidden = !c.can('DISPOSE'); add.hidden = !c.bookable; hold.hidden = !c.blockable;
    steps.replaceChildren(); steps.hidden = !state.steps.length; moreSteps.hidden = !state.more.steps;
    for (const s of state.steps) {
      const row = make(steps, 'li'); make(row, 'strong', '', s.what + (s.disposal ? ': ' + s.disposal : ''));
      make(row, 'p', '', [dateTime(s.disposedAt || s.at), s.reason].filter(Boolean).join(' · '), 'field-help');
    }
    got.hidden = !c.acquirable;
    const own = item?.kind === 'IMPLEMENT';
    links.replaceChildren(); moreLinks.hidden = !state.more.links; join.hidden = !c.linkable;
    for (const v of state.links) {
      const other = state.names[own ? v.powered : v.implement] ?? 'Equipamento sem acesso', row = make(links, 'li');
      make(row, 'strong', '', (own ? 'Engatado em ' : '') + other + ' · ' + PERIODS[v.state]);
      make(row, 'p', '', 'De ' + dateTime(v.from) + (v.to ? ' até ' + dateTime(v.to) : ', sem data para terminar'), 'field-help');
      if (v.reason) make(row, 'p', '', v.reason, 'field-help');
      if (c.manages && v.state !== 'ENDED') button(row, '', 'Desengatar', () => {
        if (!c.locked && browser.confirm('Desengatar “' + other + '” agora?')) void c.detach(v.id, loose.value.trim(), id());
      }).setAttribute('aria-label', 'Desengatar ' + other);
    }
    if (!state.links.length) make(links, 'li', '', own ? 'Nunca foi engatado.' : 'Nenhum implemento engatado.');
    loose.parentElement!.hidden = !c.manages || !state.links.some(v => v.state !== 'ENDED');
    if (pairable !== state.pairs) { pairable = state.pairs; options(pair, { '': 'Escolha', ...Object.fromEntries(state.pairs.map(p => [p.id, p.name])) }); }
    findPair.hidden = state.pairs.length > 0; morePairs.hidden = !state.pairsCursor; joinSave.hidden = !state.pairs.length;
    ask.hidden = !!state.belonging; periods.replaceChildren(); periods.hidden = !state.belonging;
    if (state.belonging) {
      const list = (all: Belonging[], label: string) => { for (const v of all) {
        const row = make(periods, 'li'); make(row, 'strong', '', label + ': ' + (v.name || 'fora da sua lista ativa'));
        make(row, 'p', '', 'De ' + dateTime(v.from) + (v.to ? ' até ' + dateTime(v.to) : ', em vigor'), 'field-help');
      } };
      list(state.belonging.units, 'Unidade'); list(state.belonging.centres, 'Centro de custo');
      if (!periods.childElementCount) make(periods, 'li', '', 'Nenhum vínculo registrado.');
      if (state.belonging.partial) make(periods, 'li', '', 'Mostrando os 100 primeiros períodos de cada lista.', 'field-help');
    }
    bookings.replaceChildren(); moreBookings.hidden = !state.more.bookings;
    for (const b of state.bookings) {
      const row = make(bookings, 'li'); make(row, 'strong', '', dateTime(b.from) + ' até ' + dateTime(b.to));
      make(row, 'p', '', BOOKING[b.state] + ' · ' + b.purpose, 'field-help');
      const who = b.person && state.people.find(p => p.id === b.person)?.name;
      if (who) make(row, 'p', '', who, 'field-help');
      if (b.note) make(row, 'p', '', b.note, 'field-help');
      if (!c.books) continue;
      if (b.state === 'REQUESTED') button(row, '', 'Confirmar reserva', () => { if (!c.locked) void c.decide(b.id, 'confirm', id()); }).setAttribute('aria-label', 'Confirmar reserva de ' + dateTime(b.from));
      if (b.state === 'REQUESTED' || b.state === 'CONFIRMED') button(row, '', 'Cancelar reserva', () => {
        if (!c.locked && browser.confirm('Cancelar a reserva de ' + dateTime(b.from) + '?')) void c.decide(b.id, 'cancel', id(), why.value.trim());
      }).setAttribute('aria-label', 'Cancelar reserva de ' + dateTime(b.from));
    }
    if (!state.bookings.length) make(bookings, 'li', '', 'Nenhuma reserva neste veículo.');
    blocks.replaceChildren(); moreBlocks.hidden = !state.more.blocks;
    const now = Date.parse(state.evaluated);
    for (const b of state.blocks) {
      const over = b.removed !== '' || b.to !== '' && Date.parse(b.to) <= now, row = make(blocks, 'li');
      make(row, 'strong', '', BLOCK[b.kind] + (over ? ' · Encerrado' : ''));
      make(row, 'p', '', 'De ' + dateTime(b.from) + (b.removed ? ' até ' + dateTime(b.removed) : b.to ? ' até ' + dateTime(b.to) : ', sem data para terminar'), 'field-help');
      for (const text of [b.note, b.reason]) if (text) make(row, 'p', '', text, 'field-help');
      if (c.books && !over) button(row, '', 'Liberar veículo', () => {
        if (!free.value.trim()) { free.focus(); free.reportValidity(); }
        if (!c.locked) void c.unblock(b.id, free.value.trim(), id());
      }).setAttribute('aria-label', 'Liberar bloqueio: ' + BLOCK[b.kind]);
    }
    free.parentElement!.hidden = !c.books || !state.blocks.some(b => !b.removed && (!b.to || Date.parse(b.to) > now));
    if (!state.blocks.length) make(blocks, 'li', '', 'Nenhum bloqueio neste veículo.');
    find.hidden = !c.has('idn.employee.read') || state.people.length > 0; morePeople.hidden = !state.peopleCursor;
    if (pickable !== state.people) { pickable = state.people; options(person, { '': 'Sem funcionário definido', ...Object.fromEntries(state.people.map(p => [p.id, p.name])) }); }
    update(state, c.retryable);
    if (item && current !== shown && !state.busy) name.focus();
    if (!state.busy) shown = current;
  }
  const c = new Vehicles(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filter.onchange = () => { void c.list(filter.value as AssetState); };
  stop.onsubmit = e => { e.preventDefault(); act(c.can('REVERT_DISPOSAL') ? 'REVERT_DISPOSAL' : 'DEACTIVATE', { reason: stopReason.value.trim() }); };
  sale.onsubmit = e => { e.preventDefault(); act('DISPOSE', { kind: saleKind.value, at: instant(saleAt.value), reason: saleReason.value.trim() }); };
  gotForm.onsubmit = e => { e.preventDefault(); void c.acquired(instant(gotAt.value), id()); };
  joinForm.onsubmit = e => { e.preventDefault(); void c.attach(pair.value, instant(joinFrom.value), id()); };
  book.onsubmit = e => { e.preventDefault(); void c.book({ from: instant(from.value), to: instant(to.value), person: person.value, purpose: purpose.value.trim(), confirm: sure.checked }, id()); };
  holdForm.onsubmit = e => { e.preventDefault(); void c.block({ kind: holdKind.value, note: holdNote.value.trim(), from: instant(holdFrom.value), to: instant(holdTo.value) }, id()); };
  return c;
}
