import { type CompanyTransport } from './api.js';
import { KINDS, PERIODS, STATES } from './fleet.js';
import { dateTime, instant } from './format.js';
import { controls } from './privatepanel.js';
import { type AssetState, type Belonging, BLOCK, BOOKING, type Change, DISPOSAL, MOVE, TENURE, Vehicles } from './vehicles.js';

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
  const moves = make(owner, 'ul', 'moves', '', 'record-list');
  const shift = make(owner, 'details', 'move'); make(shift, 'summary', '', 'Transferir');
  const moveForm = form(shift, 'move-form'), moveGrid = area(moveForm, 'field-grid');
  const moveUnit = select(moveGrid, 'move-unit', 'Nova unidade', {}), moveCentre = select(moveGrid, 'move-centre', 'Centro de custo', { '': 'Sem centro de custo' }, false);
  const moveAt = input(moveGrid, 'move-at', 'Vale a partir de (vazio: agora)', 'datetime-local', false), moveReason = input(moveGrid, 'move-reason', 'Motivo da transferência');
  moveReason.maxLength = 280;
  make(moveForm, 'p', '', 'Viagens, abastecimentos e despesas já registrados continuam na unidade em que foram feitos.', 'field-help');
  button(moveForm, 'move-save', 'Transferir veículo');

  const tenure = block('tenure', 'Posse do veículo');
  const askHeld = button(tenure, 'tenure-load', 'Ver posse', () => { void c.holdings(); });
  const helds = make(tenure, 'ul', 'tenures', '', 'record-list');
  const moreHeld = button(tenure, 'tenures-next', 'Períodos anteriores', () => { void c.holdings(true); });
  const change = make(tenure, 'details', 'own'); make(change, 'summary', '', 'Registrar mudança de posse');
  const ownForm = form(change, 'own-form'), ownGrid = area(ownForm, 'field-grid');
  const ownKind = select(ownGrid, 'own-kind', 'Como a empresa tem o veículo', TENURE), ownFrom = input(ownGrid, 'own-from', 'Desde (vazio: agora)', 'datetime-local', false);
  const ownWho = select(ownGrid, 'own-supplier', 'De quem é', { '': 'Escolha' }), ownContract = input(ownGrid, 'own-contract', 'Contrato (opcional)', 'text', false);
  const ownEnd = input(ownGrid, 'own-end', 'Término previsto (opcional)', 'date', false); ownContract.maxLength = 80;
  make(ownForm, 'p', '', 'O término previsto é só um lembrete: chegar à data não muda a posse nem a situação do veículo.', 'field-help');
  button(ownForm, 'own-save', 'Registrar posse');
  const counterpart = () => { const mine = ownKind.value === 'OWNED'; ownWho.required = !mine; for (const v of [ownWho, ownContract, ownEnd]) v.parentElement!.hidden = mine; };
  ownKind.onchange = counterpart;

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

  // Put the day-to-day schedule within reach even after a long history.
  const jumps = area(detail, 'state-actions');
  facts.after(jumps);
  for (const target of [agenda, closed, life, hitch, owner, tenure]) {
    const heading = target.querySelector('h4')!;
    heading.tabIndex = -1;
    button(jumps, '', heading.textContent!, () => {
      heading.focus({ preventScroll: true });
      heading.scrollIntoView({ block: 'start' });
    });
  }
  const forms = [stop, sale, book, holdForm, gotForm, joinForm, moveForm, ownForm], folds = [leave, add, hold, got, join, shift, change];
  const closeForms = () => { for (const f of forms) f.reset(); for (const f of folds) f.open = false; counterpart(); };
  let shown = '', saved = '', pickable: unknown = null, pairable: unknown = null, placed: unknown = null, lessors: unknown = null;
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
        const ahead = Date.parse(v.from) > Date.parse(state.evaluated);
        make(row, 'p', '', (ahead ? 'A partir de ' : 'De ') + dateTime(v.from) + (v.to ? ' até ' + dateTime(v.to) : ahead ? '' : ', em vigor'), 'field-help');
      } };
      const { places, costs, units, centres } = state.belonging, called = (all: { id: string; name: string }[], id: string) => all.find(v => v.id === id)?.name || 'fora da sua lista ativa';
      list(state.belonging.units, 'Unidade'); list(state.belonging.centres, 'Centro de custo');
      if (!periods.childElementCount) make(periods, 'li', '', 'Nenhum vínculo registrado.');
      if (state.belonging.partial) make(periods, 'li', '', 'Mostrando os 100 primeiros períodos de cada lista.', 'field-help');
      moves.replaceChildren(); moves.hidden = !state.belonging.moves.length;
      for (const v of state.belonging.moves) {
        const to = called([...places, ...units], v.unit) + (v.centre ? ' · ' + called([...costs, ...centres], v.centre) : ' · sem centro de custo'), row = make(moves, 'li');
        make(row, 'strong', '', 'Transferência para ' + to + ' · ' + MOVE[v.state]);
        make(row, 'p', '', dateTime(v.at) + ' · ' + v.reason, 'field-help');
        if (c.movable && v.state === 'SCHEDULED' && c.standing?.id === v.id) button(row, '', 'Desfazer agendamento', () => {
          if (!c.locked && browser.confirm('Desfazer a transferência para ' + to + '?')) void c.undoMove(v.id, id());
        }).setAttribute('aria-label', 'Desfazer a transferência para ' + to);
      }
      if (placed !== state.belonging) {
        placed = state.belonging;
        const choices = (all: { id: string; name: string }[], current: string, known: Belonging[]) => ({ ...(current && !all.some(v => v.id === current) && { [current]: known.find(v => v.id === current)?.name || 'Manter o atual' }), ...Object.fromEntries(all.map(v => [v.id, v.name])) });
        options(moveUnit, choices(places, c.place.unit, units)); options(moveCentre, { '': 'Sem centro de custo', ...choices(costs, c.place.centre, centres) });
        moveUnit.value = c.place.unit; moveCentre.value = c.place.centre;
      }
    } else { moves.replaceChildren(); moves.hidden = true; placed = null; }
    shift.hidden = !c.movable;
    askHeld.hidden = !!state.held; helds.replaceChildren(); helds.hidden = !state.held; moreHeld.hidden = !state.held?.cursor; change.hidden = !c.acquirable || !state.held;
    if (state.held) {
      for (const v of state.held.periods) {
        const row = make(helds, 'li'); make(row, 'strong', '', TENURE[v.kind] + (v.supplier ? ' · ' + v.supplier : '') + (v.to ? '' : ' · em vigor'));
        make(row, 'p', '', ['De ' + dateTime(v.from) + (v.to ? ' até ' + dateTime(v.to) : ''), v.contract && 'Contrato ' + v.contract, v.end && 'Término previsto em ' + v.end.split('-').reverse().join('/')].filter(Boolean).join(' · '), 'field-help');
      }
      if (!state.held.cursor) make(helds, 'li', '', state.held.periods.length ? 'Antes disso, o veículo consta como próprio.' : 'Veículo próprio. Nenhuma mudança de posse registrada.', 'field-help');
      if (lessors !== state.held.suppliers) {
        lessors = state.held.suppliers; const chosen = ownWho.value;
        options(ownWho, { '': state.held.suppliers.length ? 'Escolha' : 'Nenhum fornecedor cadastrado', ...Object.fromEntries([...state.held.suppliers].sort((a, b) => Number(b.kinds.includes('LESSOR')) - Number(a.kinds.includes('LESSOR'))).map(v => [v.id, v.name])) });
        ownWho.value = state.held.suppliers.some(v => v.id === chosen) ? chosen : '';
      }
    } else lessors = null;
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
    if (!item) name.textContent = facts.textContent = '';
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
  moveForm.onsubmit = e => {
    e.preventDefault();
    const { item } = c.state, to = moveUnit.selectedOptions[0]?.textContent ?? '';
    if (item && !c.locked && browser.confirm('Transferir “' + item.name + '” para ' + to + '?')) void c.move({ unit: moveUnit.value, centre: moveCentre.value, at: instant(moveAt.value), reason: moveReason.value.trim() }, id());
  };
  ownForm.onsubmit = e => {
    e.preventDefault();
    const { item } = c.state;
    if (item && !c.locked && browser.confirm('Registrar “' + item.name + '” como ' + TENURE[ownKind.value as keyof typeof TENURE].toLowerCase() + '? O registro não pode ser apagado.'))
      void c.hold({ kind: ownKind.value, supplier: ownWho.value, contract: ownContract.value.trim(), from: instant(ownFrom.value), end: ownEnd.value }, id());
  };
  book.onsubmit = e => { e.preventDefault(); void c.book({ from: instant(from.value), to: instant(to.value), person: person.value, purpose: purpose.value.trim(), confirm: sure.checked }, id()); };
  holdForm.onsubmit = e => { e.preventDefault(); void c.block({ kind: holdKind.value, note: holdNote.value.trim(), from: instant(holdFrom.value), to: instant(holdTo.value) }, id()); };
  return c;
}
