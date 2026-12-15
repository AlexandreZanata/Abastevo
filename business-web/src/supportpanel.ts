import { type CompanyTransport } from './api.js';
import { controls } from './privatepanel.js';
import { ACTION, STATUS, Support } from './support.js';

const date = (value: string) => new Date(value).toLocaleString('pt-BR');
export function mountSupport(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, area, button, select, panel, title, heading, retry, update } = controls(doc, 'support');
  title.textContent = 'Acesso do suporte';
  button(heading, 'load', 'Consultar pedidos', () => { void c.list(); });
  make(panel, 'p', '', 'Por até 2 horas a partir do pedido, o suporte pode consultar as quantidades de linhas conciliadas e pendentes de um único extrato de cartão. Valores, documentos e localização ficam privados. Você pode encerrar o acesso a qualquer momento.', 'field-help');
  const reference = make(panel, 'p', 'reference', '', 'field-help');
  const list = area(panel); list.id = 'support-list';
  function draw(state: Support['state']) {
    list.replaceChildren();
    const company = state.authority?.organization;
    reference.textContent = company ? 'Código da empresa para o atendimento · ' + company.id : '';
    const choices: Record<string, string> = { '': 'Escolha o extrato' };
    for (const b of state.batches) choices[b.id] = date(b.at) + ' · ' + b.unmatched + ' de ' + b.total + ' sem vínculo · ' + b.id;
    for (const row of state.items) {
      const card = make(list, 'article');
      make(card, 'h3', '', STATUS[row.state]);
      make(card, 'p', '', 'Pedido ' + row.id, 'field-help');
      if (row.batch) make(card, 'p', '', 'Extrato · ' + (choices[row.batch] || row.batch));
      const live = row.state === 'APPROVED' || row.state === 'ACTIVE';
      make(card, 'p', '', 'Consultas registradas · ' + row.views);
      if (row.state === 'REQUESTED' || live || row.state === 'EXPIRED') {
        make(card, 'p', '', (row.state === 'REQUESTED' ? 'Decida até ' : 'Prazo de acesso · ') + date(row.expires));
      }
      const act = (action: keyof typeof ACTION, batch?: string) => {
        if (!company || c.locked || !list.contains(card)) return;
        const scope = batch ? '\nExtrato · ' + choices[batch] + '\nAcesso até ' + date(row.expires) + '\nSomente as quantidades de linhas conciliadas e pendentes serão liberadas.' : '';
        if (browser.confirm(ACTION[action] + ' em ' + company.name + '?\nPedido ' + row.id + scope)) {
          void c.decide(row.id, action, browser.crypto.randomUUID(), batch);
        }
      };
      if (live) button(area(card, 'state-actions'), '', ACTION.END, () => act('END'));
      if (row.state === 'REQUESTED') {
        const pick = state.batches.length ? select(card, 'batch-' + row.id, 'Extrato com pendências', choices) : null;
        if (!pick) make(card, 'p', '', 'Sem extrato confirmado com pendências para autorizar.');
        const actions = area(card, 'state-actions');
        if (pick) button(actions, '', ACTION.APPROVE, () => { if (pick.reportValidity()) act('APPROVE', pick.value); }).className = 'button-primary';
        button(actions, '', ACTION.DENY, () => act('DENY'));
      }
    }
    update(state, c.retryable);
    panel.hidden ||= !c.active;
  }
  const c = new Support(api, draw, lost);
  retry.onclick = () => { void c.retry(); };
  return c;
}
