import { type CompanyTransport } from './api.js';
import { moment } from './format.js';
import { CAUSES, HELD, HeldReadings, undecided } from './heldreadings.js';
import { formatMeter, KINDS } from './meters.js';

export function mountHeldReadings(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const el = <T extends HTMLElement = HTMLElement>(id: string) => doc.getElementById('held-' + id) as T;
  const node = <T extends keyof HTMLElementTagNameMap>(tag: T, text: string) => {
    const n = doc.createElement(tag); n.textContent = text; return n;
  };
  const c = new HeldReadings(api, draw, lost);
  const filter = el<HTMLSelectElement>('filter'), action = el<HTMLSelectElement>('action'), reason = el<HTMLInputElement>('reason');
  let current = c.state.detail;
  function draw() {
    const { phase, authority, items, cursor, detail, message } = c.state;
    el('panel').hidden = phase === 'closed';
    el('company').textContent = authority?.organization.name ?? '';
    el('status').textContent = phase === 'loading' ? 'Aguardando confirmação do servidor…' : message;
    el('list').replaceChildren(); el('fields').replaceChildren();
    el('note').textContent = el('heading').textContent = '';
    el('detail').hidden = !detail; el('next').hidden = !cursor; el('retry').hidden = !c.retryable;
    if (!authority) el<HTMLFormElement>('query').reset();
    const changed = current !== detail;
    current = detail;
    if (changed || !detail) { el<HTMLFormElement>('decision').reset(); reason.required = false; }
    for (const row of items) {
      const li = node('li', '');
      const label = [moment(row.at), formatMeter(row.kind, row.value), HELD[row.state], CAUSES[row.code]].join(' · ');
      const open = node('button', 'Conferir leitura'); open.type = 'button'; open.className = 'button-quiet';
      open.setAttribute('aria-label', 'Conferir leitura · ' + label);
      open.onclick = () => { void c.open(row.id); };
      li.append(node('p', label), open); el('list').append(li);
    }
    for (const n of el('panel').querySelectorAll<HTMLInputElement>('button,input,select')) n.disabled = c.locked;
    el<HTMLButtonElement>('retry').disabled = !c.retryable;
    if (!detail) return;
    el('heading').textContent = KINDS[detail.kind] + ' · ' + formatMeter(detail.kind, detail.value);
    const fields = [['Situação', HELD[detail.state]], ['Motivo da retenção', CAUSES[detail.code]], ['Veículo', detail.asset],
      ['Medidor', detail.meter], ['Vínculo de origem', detail.author.slice(-8)], ['Leitura feita em', moment(detail.at)],
      ['Recebida em', moment(detail.received)], ['Prazo da análise', moment(detail.expires)]];
    if (detail.resolution) fields.push(['Decisão em', moment(detail.resolution.at)], ['Motivo', detail.resolution.reason || 'Sem motivo informado']);
    for (const [name, value] of fields) el('fields').append(node('dt', name), node('dd', value));
    el('decision').hidden = !undecided(detail.state) || detail.own;
    el('note').textContent = !undecided(detail.state) ? '' : detail.own ? 'Outra pessoa deve analisar seu registro.' :
      'A aceitação mantém o valor e o instante informados pelo dispositivo. A recusa não aplica a leitura.';
    if (changed) el('heading').focus();
  }
  el('query').onsubmit = e => { e.preventDefault(); void c.list(filter.value); };
  filter.onchange = () => { void c.list(filter.value); };
  el('next').onclick = () => { void c.list(c.state.filter, true); };
  el('retry').onclick = () => { void c.retry(); };
  el('reload').onclick = () => { if (current) void c.open(current.id); };
  action.onchange = () => { reason.required = action.value === 'REFUSE'; };
  el('decision').onsubmit = e => {
    e.preventDefault();
    if (!current || c.locked || current.own || !undecided(current.state) || !action.value) return;
    if (browser.confirm(action.selectedOptions[0].text + ' esta leitura em ' + c.state.authority!.organization.name + '?\n' +
      formatMeter(current.kind, current.value) + ' · ' + moment(current.at) + '\n' + CAUSES[current.code] + '\n' + reason.value)) {
      void c.resolve(action.value as 'ACCEPT' | 'REFUSE', reason.value);
    }
  };
  return c;
}
