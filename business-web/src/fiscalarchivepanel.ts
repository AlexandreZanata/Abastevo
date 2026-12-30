import { type CompanyTransport } from './api.js';
import { dayText } from './companyday.js';
import { FiscalArchive, MODELS, REASONS, RETENTION, type StoredDocument } from './fiscalarchive.js';
import { bytes, count } from './format.js';
import { controls } from './privatepanel.js';

const name = (item: StoredDocument) => MODELS[item.model] + ' · série ' + item.series + ' · número ' + item.number;

const reference = (item: StoredDocument) => 'ID do documento ' + item.id;
const identity = (item: StoredDocument) => name(item) + ' · ' + reference(item);

export function mountFiscalArchive(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, area, form, button, input, select, panel, title, retry, update } = controls(doc, 'fiscalarchive');
  title.textContent = 'Notas guardadas';
  make(panel, 'p', '', 'Beta com dados fictícios. Nenhum destes documentos tem valor fiscal. O mês segue o dia do recibo da autoridade. Cada consulta e cada XML baixado ficam na auditoria.', 'field-help');
  const search = form(panel, 'search', 'inline-form');
  const month = input(search, 'month', 'Mês do recibo', 'month');
  month.min = '2000-01'; month.max = '2099-12'; month.placeholder = 'AAAA-MM';
  button(search, 'load', 'Consultar mês');
  const body = area(panel);
  const summary = make(body, 'p', 'term', '', 'field-help');
  const hold = area(body);
  const reason = select(hold, 'reason', 'Motivo da retenção', { '': 'Selecione o motivo', ...REASONS }, false);
  const help = make(hold, 'p', 'reason-help', 'O motivo vale para reter e para liberar. A retenção fica no histórico e vale mais que qualquer prazo. Nenhum documento é apagado, com ou sem ela.', 'field-help');
  reason.setAttribute('aria-describedby', help.id);
  const list = make(body, 'ul', 'list', '', 'record-list');
  list.setAttribute('aria-label', 'Documentos guardados no mês em toda a empresa');
  const next = button(body, 'next', 'Carregar mais documentos', () => { void c.next(); });

  function decide(item: StoredDocument) {
    const { authority } = c.state;
    if (!authority || c.locked || !c.canHold || !reason.value) { reason.required = true; reason.reportValidity(); reason.required = false; return; }
    const step = item.held ? 'Liberar a retenção' : 'Reter o documento';
    if (browser.confirm(authority.organization.name + ' · toda a empresa\n' + identity(item) + '\n' + step + '? Motivo: ' + REASONS[reason.value as keyof typeof REASONS] + '.')) {
      void c.hold(item, reason.value, browser.crypto.randomUUID());
    }
  }
  let shown: StoredDocument[] | null = null;
  function show(state: FiscalArchive['state']) {
    body.hidden = !state.month || month.value !== state.month;
    next.hidden = !state.cursor;
    hold.hidden = !c.canHold || !state.items.length;
    if (shown === state.items) return;
    shown = state.items;
    list.replaceChildren();
    summary.textContent = !state.month ? '' : (state.term ? 'Prazo de guarda configurado: ' + count(state.term) + (state.term === 1 ? ' mês.' : ' meses.')
      : 'O prazo de guarda ainda não foi definido. Todos os documentos ficam guardados.');
    // Issuers can reuse a series and number. Keep IDs visible from the first
    // page even before the other issuer's document is loaded.
    const showIDs = c.paged || new Set(state.items.map(name)).size !== state.items.length;
    if (showIDs) summary.append(' A lista abrange toda a empresa. Confira o ID do documento antes de escolher.');
    for (const item of state.items) {
      const row = make(list, 'li');
      make(row, 'strong', '', name(item));
      row.append(' ');
      const chip = make(row, 'span', '', RETENTION[item.state], 'portal-chip');
      if (item.held) chip.dataset.tone = 'wait';
      make(row, 'p', '', 'Recibo em ' + dayText(item.day) + ' · ' + bytes(item.bytes) + (item.until ? ' · Guarda até ' + dayText(item.until) : ''));
      if (showIDs) make(row, 'p', '', reference(item), 'field-help');
      const actions = area(row, 'state-actions');
      button(actions, '', 'Baixar XML', () => { void c.open(item); }).setAttribute('aria-label', 'Baixar XML de ' + identity(item));
      if (c.canHold) button(actions, '', item.held ? 'Liberar retenção' : 'Reter documento', () => decide(item))
        .setAttribute('aria-label', (item.held ? 'Liberar retenção de ' : 'Reter documento ') + identity(item));
      const proof = make(row, 'details');
      make(proof, 'summary', '', 'Conferência');
      make(proof, 'p', '', 'SHA-256 ' + item.sha, 'field-help');
      if (!showIDs) make(proof, 'p', '', reference(item), 'field-help');
    }
  }
  const c = new FiscalArchive(api, state => {
    if (!state.authority) { search.reset(); reason.value = ''; }
    show(state);
    update(state, c.retryable);
  }, lost, (file, filename) => {
    const url = URL.createObjectURL(file), link = doc.createElement('a');
    try {
      link.href = url; link.download = filename; link.hidden = true;
      doc.body.append(link); link.click();
    } finally { link.remove(); browser.setTimeout(() => URL.revokeObjectURL(url), 0); }
  });
  month.oninput = () => show(c.state);
  search.onsubmit = event => { event.preventDefault(); void c.list(month.value); };
  retry.onclick = () => { void c.retry(); };
  return c;
}
