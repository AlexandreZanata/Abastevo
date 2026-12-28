import { type CompanyTransport } from './api.js';
import { Approvals, type Pending, type Queue, QUEUES } from './approvals.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';

function waiting(queue: Pending): string {
  if (queue.failed) return 'Não foi possível consultar agora. Isso não quer dizer que a fila está vazia.';
  const { one, many } = QUEUES[queue.key], { count, more, own } = queue;
  if (!count) return more ? 'Há registros além desta consulta. Abra a seção para conferir.' : 'Nada aguardando.';
  const text = (more ? 'Pelo menos ' : '') + count + ' ' + (count === 1 ? one : many);
  return text + (!own ? '' : own === 1 ? ' · 1 é seu e depende de outra pessoa' : ' · ' + own + ' são seus e dependem de outra pessoa');
}
export function mountApprovals(doc: Document, api: CompanyTransport, lost: (message: string) => void, go: (key: Queue, state: string) => void) {
  const { make, button, panel, title, heading, retry, update } = controls(doc, 'approvals');
  doc.getElementById('mission-board')!.before(panel);
  title.textContent = 'Aprovações pendentes';
  button(heading, 'load', 'Consultar pendências', () => { void c.load(); });
  make(panel, 'p', '', 'Tudo o que aguarda sua decisão, em um só lugar. Abra a seção para conferir e decidir. Um registro feito por você precisa ser analisado por outra pessoa.', 'field-help');
  const reach = make(panel, 'p', 'reach', 'Seu acesso cobre uma parte da empresa. As contagens incluem só o que você pode analisar.', 'field-help');
  const stamp = make(panel, 'p', 'stamp', '', 'field-help');
  const toggle = make(panel, 'label', '', '', 'check-label');
  const pending = make(toggle, 'input', 'pending');
  pending.type = 'checkbox';
  toggle.append('Ocultar filas vazias');
  const rows = make(panel, 'ul', 'list', '', 'record-list'); rows.setAttribute('aria-label', 'Filas para analisar');
  const filter = () => {
    for (const row of rows.querySelectorAll('li')) row.hidden = pending.checked && !row.querySelector('button');
  };
  pending.onchange = filter;
  const c = new Approvals(api, state => {
    reach.hidden = !c.limited;
    stamp.textContent = state.checked && 'Consulta em ' + dateTime(state.checked) + '.';
    if (!state.authority) pending.checked = false;
    rows.replaceChildren();
    toggle.hidden = rows.hidden = !state.queues || state.busy;
    for (const queue of state.queues ?? []) {
      const { label } = QUEUES[queue.key], li = make(rows, 'li');
      const details = make(li, 'div');
      make(details, 'strong', '', label);
      make(details, 'p', '', waiting(queue));
      const empty = !queue.failed && !queue.count && !queue.more;
      const status = queue.failed ? 'Indisponível' : queue.more ? 'Parcial' : queue.count ? 'Pendente' : 'Em dia';
      const chip = make(li, 'span', '', status, 'portal-chip');
      chip.dataset.tone = empty ? 'ok' : 'wait';
      if (!empty) {
        button(li, '', 'Abrir seção', () => { go(queue.key, queue.failed ? '' : queue.state); }).setAttribute('aria-label', 'Abrir seção · ' + label);
      }
    }
    filter();
    update(state, false);
  }, lost);
  retry.hidden = true;
  return c;
}
