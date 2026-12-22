import { type CompanyTransport } from './api.js';
import { count, dateTime } from './format.js';
import { COMPANY, OPEN, Ownership, type Step, TRANSFERS } from './ownership.js';
import { controls } from './privatepanel.js';

export function mountOwnership(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void, changed: () => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'ownership');
  title.textContent = 'Situação e propriedade da empresa';
  button(heading, 'load', 'Consultar situação', () => { void c.load(); });
  make(panel, 'p', '', 'Arquive, reabra ou encerre a empresa e transfira a propriedade para outra pessoa. O histórico nunca é apagado ao arquivar.', 'field-help');

  const company = make(panel, 'section', 'state'); make(company, 'h3', '', 'Situação');
  const facts = make(company, 'p', 'facts'), open = make(company, 'ul', 'open', '', 'record-list');
  const direct = area(company);
  const ask: Record<Step, string> = {
    ARCHIVE: 'Arquivar a empresa? Ninguém registra nada novo enquanto ela estiver arquivada.', RESTORE: 'Reabrir a empresa?',
    REQUEST_CLOSURE: 'Agendar o encerramento? Na data marcada a empresa é encerrada de forma definitiva.', CANCEL_CLOSURE: 'Cancelar o encerramento agendado?',
  };
  const act = (step: Step, text = '', days = 0) => {
    if (c.state.authority && c.can(step) && !c.locked && browser.confirm(ask[step] + ' Empresa: ' + c.state.authority.organization.name)) void c.change(step, text, days, id());
  };
  const buttons = ([['RESTORE', 'Reabrir empresa'], ['CANCEL_CLOSURE', 'Cancelar encerramento'], ['ARCHIVE', 'Arquivar empresa']] as [Step, string][])
    .map(([step, text]) => [step, button(direct, step.toLowerCase(), text, () => act(step))] as const);
  const end = make(company, 'details', 'end'); make(end, 'summary', '', 'Encerrar a empresa');
  const close = form(end, 'close'); make(close, 'p', '', 'Baixe antes as exportações de que precisa. Até a data você ainda pode cancelar.', 'field-help');
  const closeGrid = area(close, 'field-grid'), confirmation = input(closeGrid, 'confirmation', 'Digite o nome da empresa'), days = input(closeGrid, 'days', 'Prazo em dias (7 a 90)', 'number');
  confirmation.maxLength = 120; days.min = '7'; days.max = '90'; days.step = '1'; days.value = '30';
  button(close, 'close-save', 'Agendar encerramento');

  const hand = make(panel, 'section', 'transfer'); make(hand, 'h3', '', 'Transferência de propriedade');
  const pending = make(hand, 'p', 'pending'); pending.tabIndex = -1;
  const answers = area(hand);
  const reply = (accept: boolean, question: string) => { if (!c.locked && browser.confirm(question)) void c.answer(accept, id()); };
  const accept = button(answers, 'accept', 'Aceitar propriedade', () => reply(true, 'Aceitar a propriedade desta empresa? Você passa a responder por ela.'));
  const refuse = button(answers, 'refuse', '', () => reply(false, c.answers === 'cancel' ? 'Cancelar a transferência?' : 'Recusar a transferência?'));
  const offer = make(hand, 'details', 'offer'); make(offer, 'summary', '', 'Transferir para outra pessoa');
  const propose = form(offer, 'propose'), person = select(area(propose, 'field-grid'), 'person', 'Nova pessoa proprietária', {});
  button(propose, 'people', 'Buscar pessoas', () => { void c.findMembers(); });
  const leave = make(make(propose, 'label', '', '', 'check-label'), 'input', 'leave'); leave.type = 'checkbox'; leave.parentElement!.append(' Deixar de ser proprietário e continuar como administrador');
  const send = button(propose, 'propose-save', 'Propor transferência');

  const id = () => browser.crypto.randomUUID();
  let saved = '', listed: unknown = null, drawn: unknown = null;
  function draw(state: Ownership['state']) {
    const { status, transfer, members } = state;
    if (state.saved !== saved) { saved = state.saved; close.reset(); propose.reset(); days.value = '30'; end.open = offer.open = false; }
    company.hidden = !status; open.replaceChildren();
    if (status) {
      facts.textContent = COMPANY[status.state] + (status.closes ? ' · Encerramento em ' + dateTime(status.closes) : '');
      for (const [key, label] of Object.entries(OPEN)) if (status.open[key as keyof typeof OPEN]) make(open, 'li', '', label + ': ' + count(status.open[key as keyof typeof OPEN]));
      if (!open.children.length) make(open, 'li', '', 'Nada em aberto.');
    }
    for (const [step, control] of buttons) control.hidden = !c.can(step);
    direct.hidden = buttons.every(([, control]) => control.hidden); end.hidden = !c.can('REQUEST_CLOSURE');
    const name = (member: string) => member === c.me ? 'você' : members.find(v => v.id === member)?.name ?? 'outra pessoa da empresa';
    hand.hidden = !state.read || !transfer && !c.proposes;
    pending.hidden = !transfer;
    if (transfer) pending.textContent = TRANSFERS[transfer.state] + ' · De ' + name(transfer.from) + ' para ' + name(transfer.to) + (transfer.state === 'PENDING' ? ' · Responda até ' + dateTime(transfer.until) : '') + (transfer.steps ? ' · Quem propôs continua como administrador.' : '');
    accept.hidden = c.answers !== 'accept'; refuse.hidden = !c.answers; answers.hidden = !c.answers;
    refuse.textContent = c.answers === 'cancel' ? 'Cancelar transferência' : 'Recusar';
    offer.hidden = !c.proposes; person.parentElement!.hidden = leave.parentElement!.hidden = send.hidden = !members.length;
    if (listed !== members) { listed = members; const kept = person.value; options(person, Object.fromEntries(members.map(v => [v.id, v.name]))); if (members.some(v => v.id === kept)) person.value = kept; }
    update(state, c.retryable);
    if (!state.busy) { if (transfer && transfer !== drawn && c.answers) pending.focus(); drawn = transfer; }
  }
  const c = new Ownership(api, draw, lost, changed);
  retry.onclick = () => { void c.retry(); };
  close.onsubmit = e => { e.preventDefault(); act('REQUEST_CLOSURE', confirmation.value, Number(days.value)); };
  propose.onsubmit = e => {
    e.preventDefault();
    const target = c.state.members.find(v => v.id === person.value);
    if (target && !c.locked && browser.confirm('Propor a propriedade da empresa para ' + target.name + '?')) void c.propose(target.id, leave.checked, id());
  };
  return c;
}
