import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { BLOCKED, FACTS, type HeldCost, HeldCosts, type Queue, QUEUES, REASONS } from './heldcosts.js';
import { HELD } from './heldreadings.js';
import { controls } from './privatepanel.js';

export function mountHeldCosts(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'heldcosts');
  title.textContent = 'Abastecimentos e despesas retidos';
  button(heading, 'load', 'Consultar registros', () => { load(); });
  make(panel, 'p', '', 'Estes registros chegaram depois que o acesso, o veículo ou a empresa mudou. Nenhum deles conta no custo até alguém decidir.', 'field-help');
  const choose = area(panel, 'field-grid');
  const queue = select(choose, 'queue', 'Tipo de registro', {});
  const filter = select(choose, 'filter', 'Situação', { ...HELD, '': 'Todas' }, false);
  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const next = button(panel, 'next', 'Mais registros', () => { void c.list(c.state.queue, c.state.filter, true); });
  const detail = make(panel, 'section', 'detail', '', 'employee-detail');
  detail.setAttribute('aria-labelledby', 'heldcosts-heading');
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const fields = make(detail, 'dl', 'fields', '', 'record-fields');
  const decide = form(detail, 'decision');
  const box = make(decide, 'fieldset'); make(box, 'legend', '', 'Decidir este registro');
  const help = make(box, 'p', 'help', '', 'field-help');
  const grid = area(box, 'field-grid');
  const action = select(grid, 'action', 'Decisão', {});
  const reason = input(grid, 'reason', 'Motivo', 'text', false); reason.maxLength = 560;
  button(box, 'apply', 'Registrar decisão');
  let shown: HeldCost | null = null, offered = '';
  const line = (item: HeldCost) => [FACTS[item.kind], item.what, item.quantity, item.paid].filter(Boolean).join(' · ');
  function load() { if (queue.value) void c.list(queue.value as Queue, filter.value); }
  function draw(state: HeldCosts['state']) {
    const { item } = state, allowed = c.queues;
    if (offered !== allowed.join()) { offered = allowed.join(); options(queue, Object.fromEntries(allowed.map(q => [q, QUEUES[q].label]))); }
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    if (!state.busy) { filter.value = state.filter; if (allowed.includes(state.queue)) queue.value = state.queue; }
    for (const row of state.items) {
      const li = make(rows, 'li');
      make(li, 'strong', '', line(row));
      make(li, 'p', '', row.vehicle + ' · ' + row.author + ' · ' + dateTime(row.at));
      make(li, 'p', '', REASONS[row.code] + ' · ' + HELD[row.state]);
      button(li, '', 'Conferir registro', () => { void c.open(row.id); }).setAttribute('aria-label', 'Conferir registro · ' + line(row) + ' · ' + row.author);
    }
    const changed = shown !== item; shown = item;
    detail.hidden = !item; fields.replaceChildren();
    if (item) {
      name.textContent = line(item);
      const list: [string, string | null][] = [['Situação', HELD[item.state]], ['Por que ficou retido', REASONS[item.code]], ['Feito no aparelho em', dateTime(item.at)],
        ['Recebido em', dateTime(item.received)], ['Prazo da decisão', dateTime(item.expires)], ['Veículo', item.vehicle], ['Registrado por', item.author],
        ['Responsável', item.responsible === item.author ? '' : item.responsible], ['Total pago', item.paid], ['Parte da empresa', item.company], ['Quem pagou', item.payer],
        ['Forma de pagamento', item.payment], ['Tanque', item.fill], ['Local informado', item.place], ['Leitura', item.reading || item.missing && 'Sem leitura: ' + item.missing],
        ['Viagem', item.resolution ? '' : item.trip], ['Texto do registro', item.note]];
      if (item.resolution) list.push(['Decidido em', dateTime(item.resolution.at)], ['Motivo', item.resolution.reason || 'Sem motivo informado']);
      for (const [term, value] of list) if (value) { make(fields, 'dt', '', term); make(fields, 'dd', '', value); }
      if (changed) {
        decide.reset(); reason.required = false;
        options(action, { '': 'Escolha uma decisão', ...(c.acceptable(item) && { ACCEPT: 'Aceitar e enviar para aprovação' }), REFUSE: 'Recusar registro' });
        help.textContent = item.blocked ? BLOCKED[item.blocked] :
          'Aceitar guarda o custo com a data, os valores e o autor do aparelho. Depois ele segue para a aprovação normal. Recusar não cria custo.';
      }
      decide.hidden = !c.decidable(item);
    }
    update(state, c.retryable);
    if (changed && item) name.focus();
  }
  const c = new HeldCosts(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  filter.onchange = queue.onchange = load;
  action.onchange = () => { reason.required = action.value === 'REFUSE'; };
  decide.onsubmit = e => {
    e.preventDefault();
    const { authority, item } = c.state;
    if (!authority || !item || c.locked || action.value !== 'ACCEPT' && action.value !== 'REFUSE') return;
    if (browser.confirm(action.selectedOptions[0].text + ' em ' + authority.organization.name + '?\n' + line(item) + '\n' + item.vehicle + ' · ' + item.author +
      (reason.value && '\nMotivo: ' + reason.value))) void c.resolve(action.value, reason.value);
  };
  return c;
}
