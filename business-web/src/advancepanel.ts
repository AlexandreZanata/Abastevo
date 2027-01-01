import { advanceReview } from './financepanel.js';
import { type CompanyTransport } from './api.js';
import { Advances, ENTRY, most, PROPOSAL, SITUATION } from './advances.js';
import { CATEGORY } from './budgets.js';
import { dayField } from './companyday.js';
import { cents } from './expensereviews.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';
import { MEANS } from './reimbursements.js';

const date = (value: string) => value.split('-').reverse().join('/');
const local = (value: string) => value.padStart(3, '0').replace(/(\d{2})$/, ',$1');
const OUTSIDE = '\nO Abastevo não movimenta dinheiro: confirme só se isso já aconteceu.';

export function mountAdvances(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, options, select, panel, title, heading, retry, update } = controls(doc, 'advances');
  title.textContent = 'Adiantamentos';
  const actions = area(heading, 'state-actions');
  const load = button(actions, 'load', 'Adiantamentos em aberto', () => { void c.list(false, false); });
  const all = button(actions, 'all', 'Todos os adiantamentos', () => { void c.list(false, true); });
  const mine = button(actions, 'mine', 'Meus adiantamentos', () => { void c.list(true, true); });
  const start = button(actions, 'start', 'Registrar adiantamento', () => { void c.people(); });
  make(panel, 'p', 'help', 'Dinheiro entregue ao funcionário antes da despesa. Depois ele é acertado com as despesas aprovadas que a pessoa pagou, e o que sobrar volta para a empresa. O Abastevo só registra: nenhum dinheiro sai por aqui, e o adiantamento não é custo.', 'field-help');
  const sum = make(panel, 'p', 'total');

  const giving = form(panel, 'give');
  make(giving, 'h3', '', 'Registrar adiantamento entregue');
  const grid = area(giving, 'field-grid');
  const employee = select(grid, 'employee', 'Quem recebeu', {});
  const given = input(grid, 'given', 'Valor entregue (R$)'); given.inputMode = 'decimal';
  const givenOn = input(grid, 'given-day', 'Data da entrega', 'date');
  const givenBy = select(grid, 'given-method', 'Meio', { '': 'Selecione o meio', ...MEANS });
  const purpose = input(grid, 'purpose', 'Motivo, por exemplo a viagem'); purpose.maxLength = 280;
  const others = button(giving, 'people-next', 'Mais funcionários', () => { void c.people(true); });
  button(giving, 'give-save', 'Registrar adiantamento');

  const rows = make(panel, 'ul', 'list', '', 'record-list');
  const analyze = advanceReview(rows, id => { void c.open(id); });
  const next = button(panel, 'next', 'Mais adiantamentos', () => { void c.list(c.state.mine, c.state.history, true); });
  const detail = area(panel); detail.id = 'advances-detail';
  const name = make(detail, 'h3', 'heading'); name.tabIndex = -1;
  const facts = make(detail, 'dl', 'facts', '', 'record-fields');
  const entries = make(detail, 'ol', 'entries', '', 'record-list');

  const proposalSection = area(detail);
  make(proposalSection, 'h4', '', 'Propostas do funcionário');
  const proposals = make(proposalSection, 'ul', 'proposals', '', 'record-list');
  const settle = form(detail, 'settle');
  make(settle, 'h4', '', 'Acertar com uma despesa aprovada');
  const settling = area(settle, 'field-grid');
  const cost = select(settling, 'cost', 'Despesa que a pessoa pagou', {});
  const settled = input(settling, 'settled', 'Valor do acerto (R$)'); settled.inputMode = 'decimal';
  const about = input(settling, 'settle-note', 'Observação (opcional)', 'text', false); about.maxLength = 280;
  const waiting = make(settle, 'p', 'costs-more', 'Há mais despesas a acertar. Elas aparecem conforme as primeiras forem acertadas.', 'field-help');
  button(settle, 'settle-save', 'Registrar acerto');
  const none = make(detail, 'p', 'costs-none', 'Esta pessoa não tem despesa aprovada a receber. Quando uma for aprovada, ela aparece aqui para o acerto.', 'field-help');

  const back = form(detail, 'return');
  make(back, 'h4', '', 'Registrar devolução de dinheiro');
  const returning = area(back, 'field-grid');
  const returned = input(returning, 'returned', 'Valor devolvido (R$)'); returned.inputMode = 'decimal';
  const returnedOn = input(returning, 'returned-day', 'Data da devolução', 'date');
  const returnedBy = select(returning, 'returned-method', 'Meio', { '': 'Selecione o meio', ...MEANS });
  const remark = input(returning, 'return-note', 'Observação (opcional)', 'text', false); remark.maxLength = 280;
  button(back, 'return-save', 'Registrar devolução');

  const undo = form(detail, 'reverse');
  make(undo, 'h4', '', 'Estornar um registro feito por engano');
  const undoing = area(undo, 'field-grid');
  const entry = select(undoing, 'entry', 'Registro', {});
  const reason = input(undoing, 'reason', 'Motivo do estorno'); reason.maxLength = 280;
  button(undo, 'undo', 'Registrar estorno');
  let shown: Advances['state']['detail'] = null, offered = false;
  const today = () => c.today;
  const giftDay = dayField(givenOn, today, () => ({ first: '2000-01-01', early: 'Esta data é antiga demais. Confira o ano.' }));
  const returnDay = dayField(returnedOn, today, () => ({ first: shown?.day ?? '', early: 'O dinheiro foi entregue em ' + date(shown?.day ?? '') + '. A devolução não pode ter data anterior.' }));

  // A settlement happens on the day it is recorded, so its day is not repeated.
  const line = (e: Advances['state']['items'][number]['entries'][number]) =>
    [e.title, money(e.amount), e.cost, e.method, e.cost ? '' : date(e.day), e.note, 'registrado em ' + dateTime(e.at)].filter(Boolean).join(' · ');
  function draw(state: Advances['state']) {
    load.hidden = all.hidden = !c.canRecord; mine.hidden = !c.canReadOwn; start.hidden = !c.canGive;
    sum.textContent = state.total && state.records ? (state.mine ? 'Com você, a acertar: ' : 'Em aberto com funcionários: ') + money(state.total) + ' em ' + state.records + (state.records === 1 ? ' adiantamento.' : ' adiantamentos.') : '';
    sum.hidden = !sum.textContent;
    giving.hidden = !state.giving; others.hidden = !state.more;
    if (state.giving) {
      const kept = employee.value;
      options(employee, { '': 'Selecione o funcionário', ...Object.fromEntries(state.people.map(p => [p.id, p.name])) });
      employee.value = state.people.some(p => p.id === kept) ? kept : '';
      if (!offered) { giving.reset(); giftDay.offer(c.today); }
    }
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const item of state.items) {
      const li = make(rows, 'li');
      make(li, 'strong', '', (state.mine ? '' : item.employee + ' · ') + (item.given === '0' ? 'Entrega de ' : money(item.given) + ' em ') + date(item.day));
      make(li, 'p', '', SITUATION[item.state] + (item.open === '0' ? '' : ' · em aberto ' + money(item.open)) +
        (state.mine || item.employeeOpen === item.open ? '' : ' · a pessoa tem ao todo ' + money(item.employeeOpen) + ' em aberto'));
      if (state.mine) {
        const history = make(li, 'ol', '', '', 'record-list');
        for (const e of item.entries) make(history, 'li', '', line(e));
      } else button(li, '', 'Ver adiantamento', () => { void c.open(item.id); }).setAttribute('aria-label', 'Ver adiantamento de ' + item.employee + ', ' + money(item.given) + ', ' + date(item.day));
    }
    const current = state.detail, changed = current !== shown;
    shown = current; detail.hidden = !current;
    if (changed) {
      facts.replaceChildren(); entries.replaceChildren(); proposals.replaceChildren();
      proposalSection.hidden = !current?.proposals.length;
      for (const f of [settle, back, undo]) f.reset();
      if (current) {
        name.textContent = 'Adiantamento de ' + current.employee + ' em ' + date(current.day);
        for (const [label, value] of [['Situação', SITUATION[current.state]], ['Entregue', money(current.given)], ['Acertado com despesas', money(current.settled)], ['Devolvido', money(current.returned)], ['Em aberto', money(current.open)]]) {
          make(facts, 'dt', '', label); make(facts, 'dd', '', value);
        }
        for (const p of current.proposals) {
          const cost = p.cost ? CATEGORY[p.cost.category] + ' de ' + date(p.cost.day) : 'Despesa';
          const line = [cost, money(p.amount), PROPOSAL[p.state]].join(' · ');
          const li = make(proposals, 'li', '', line);
          if (p.state !== 'PENDING' || !c.canRecord || !c.active) continue;
          const actions = area(li, 'state-actions');
          const decide = (approve: boolean) => {
            if (c.locked || c.state.detail !== current) return;
            const prompt = approve ? 'Registrar acerto de ' + money(p.amount) + ' com essa despesa?' : 'Recusar esta proposta e manter o saldo?';
            if (browser.confirm([company(), current.employee, line, prompt].join('\\n'))) void c.decide(p.id, approve, browser.crypto.randomUUID());
          };
          if (p.cost) button(actions, '', 'Aprovar acerto', () => decide(true));
          button(actions, '', 'Recusar proposta', () => decide(false));
        }
        for (const e of current.entries) make(entries, 'li', '', line(e));
        options(cost, { '': 'Selecione a despesa', ...Object.fromEntries(current.costs.map(x => [x.id, CATEGORY[x.category] + ' de ' + date(x.day) + ' · falta pagar ' + money(x.left)])) });
        options(entry, { '': 'Selecione o registro', ...Object.fromEntries(current.entries.filter(e => e.open).map(e => [e.id, [ENTRY[e.part], money(e.amount), e.cost || date(e.day)].join(' · ')])) });
        settled.value = ''; returned.value = local(current.open);
        returnDay.offer(c.today);
      }
    }
    const usable = !!current && c.active && current.open !== '0';
    settle.hidden = !usable || !current.costs.length; none.hidden = !usable || !!current.costs.length; waiting.hidden = !current?.more;
    back.hidden = !usable;
    undo.hidden = !current || !c.active || !current.entries.some(e => e.open);
    analyze(state, c.today);
    update(state, c.retryable);
    if (changed && current) name.focus();
    else if (state.giving && !offered) employee.focus();
    offered = state.giving;
    (state.giving ? giftDay : returnDay).refuse(c.refusedDay);
  }
  const c = new Advances(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  const chosen = (el: HTMLSelectElement) => el.selectedOptions[0]?.text ?? '';
  const company = () => c.state.authority?.organization.name ?? '';
  // The suggestion follows the cost and never exceeds either side.
  cost.onchange = () => {
    const current = c.state.detail, picked = current?.costs.find(x => x.id === cost.value);
    settled.value = current && picked ? local(most(current.open, picked.left)) : '';
  };
  giving.onsubmit = e => {
    e.preventDefault();
    const value = cents(given.value);
    if (c.locked) return;
    if (value !== null && employee.value && !browser.confirm('Registrar o adiantamento de ' + money(value) + ' a ' + chosen(employee) + ' em ' + company() + '?\n' + chosen(givenBy) + ' · ' + date(givenOn.value) + OUTSIDE)) return;
    void c.give({ employee: employee.value, amount: given.value, day: givenOn.value, method: givenBy.value, reason: purpose.value.trim() }, browser.crypto.randomUUID());
  };
  settle.onsubmit = e => {
    e.preventDefault();
    const { detail: current } = c.state, value = cents(settled.value);
    if (!current || c.locked) return;
    if (value !== null && cost.value && !browser.confirm('Acertar ' + money(value) + ' do adiantamento de ' + current.employee + ' em ' + company() + '?\n' + chosen(cost) + '\nEsse valor passa a contar como reembolso pago dessa despesa.')) return;
    void c.settle(cost.value, settled.value, about.value.trim(), browser.crypto.randomUUID());
  };
  back.onsubmit = e => {
    e.preventDefault();
    const { detail: current } = c.state, value = cents(returned.value);
    if (!current || c.locked) return;
    if (value !== null && !browser.confirm('Registrar a devolução de ' + money(value) + ' por ' + current.employee + ' em ' + company() + '?\n' + chosen(returnedBy) + ' · ' + date(returnedOn.value) + OUTSIDE)) return;
    void c.giveBack({ amount: returned.value, day: returnedOn.value, method: returnedBy.value, note: remark.value.trim() }, browser.crypto.randomUUID());
  };
  undo.onsubmit = e => {
    e.preventDefault();
    const { detail: current } = c.state, picked = current?.entries.find(x => x.id === entry.value);
    if (!current || !picked || c.locked) return;
    if (!browser.confirm('Estornar este registro de ' + current.employee + ' em ' + company() + '?\n' + chosen(entry) + (picked.part === 'SETTLEMENT' ? '\nA despesa volta a ficar a pagar.' : '') + '\nOs dois registros ficam no histórico.')) return;
    void c.reverse(picked.id, reason.value.trim(), browser.crypto.randomUUID());
  };
  return c;
}
