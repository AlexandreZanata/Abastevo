import type { Fiscal } from './fiscal.js';
import { FINDINGS, REGIMES } from './fiscalreview.js';
import { mountFiscalCodes } from './fiscalcodes.js';
import { mountFiscalPreview } from './fiscalpreviewpanel.js';
import { dateTime, money } from './format.js';
import type { controls } from './privatepanel.js';

type Draft = NonNullable<Fiscal['state']['view']>['drafts'][number];

export function mountFiscalReview(ui: ReturnType<typeof controls>, documents: HTMLDetailsElement, c: Fiscal) {
  const {make, area, form, input, select, button} = ui;
  const box = make(documents, 'section', 'review');
  make(box, 'p', '', 'Beta de Sorriso (MT) · SEM VALOR FISCAL', 'eyebrow');
  const heading = make(box, 'h3', 'review-title', 'Conferência de NFS-e');
  heading.tabIndex = -1;
  box.setAttribute('aria-labelledby', heading.id);
  const reference = make(box, 'p', 'review-source', '', 'field-help');
  make(box, 'p', '', 'Use apenas dados fictícios de serviços no Brasil. A consulta não salva estes campos, calcula impostos ou envia documentos ao fisco.');
  const fields = form(box, 'review-form');
  const grid = area(fields, 'field-grid');
  const competence = input(grid, 'review-competence', 'Data de competência do serviço', 'date');
  competence.min = '2000-01-01';
  competence.max = '2099-12-31';
  const chosen = make(competence.parentElement!, 'p', 'review-day', '', 'field-help');
  chosen.setAttribute('role', 'status');
  competence.setAttribute('aria-describedby', chosen.id);
  // HTML dates are represented at UTC midnight regardless of the device's time zone.
  const longDate = new Intl.DateTimeFormat('pt-BR', {dateStyle:'long', timeZone:'UTC'});
  competence.oninput = () => {
    chosen.textContent = competence.validity.valid ? longDate.format(competence.valueAsNumber) : 'Informe uma data entre 2000 e 2099.';
  };
  const regime = select(grid, 'review-regime', 'Regime do prestador nessa data', {'':'Selecione o regime', ...REGIMES});
  function code(id: string, label: string, size: number) {
    const field = input(grid, 'review-' + id, label);
    field.inputMode = 'numeric';
    field.placeholder = size + ' dígitos';
    field.pattern = '[0-9]{' + size + '}';
    field.oninput = () => field.setCustomValidity(field.value === '0'.repeat(size) ? 'O código não pode conter apenas zeros.' : '');
    return field;
  }
  const provider = code('provider', 'IBGE do município do estabelecimento', 7);
  const service = code('service', 'IBGE do município da prestação', 7);
  const classification = code('code', 'Código de tributação nacional do serviço', 6);
  make(grid, 'p', '', 'Mantenha os zeros à esquerda. A conferência verifica o formato dos códigos. O local da prestação, por si só, não define onde o ISS incide.', 'field-help');
  const actions = area(fields, 'state-actions');
  button(actions, 'review-submit', 'Conferir dados');
  button(actions, 'review-close', 'Fechar e limpar', () => close(true));
  const codes = mountFiscalCodes(ui, box, c);
  const result = make(box, 'div', 'review-result');
  const title = make(result, 'h4', 'review-outcome', 'Emissão bloqueada · SEM VALOR FISCAL');
  title.tabIndex = -1;
  const details = make(result, 'dl', 'review-summary');
  make(result, 'p', '', 'A receita bruta não indica quanto foi recebido nem determina a base de cálculo do imposto.', 'field-help');
  make(result, 'h4', '', 'Pontos para verificar com o responsável fiscal');
  const findings = make(result, 'ol', 'review-findings');
  make(result, 'p', '', 'Esta análise se limita ao beta. Ela não autoriza a emissão nem define se o serviço pode ser faturado por outro meio.', 'field-help');
  const renderPreview = mountFiscalPreview(ui, result, c);

  let selected = '', trigger: HTMLButtonElement | null = null;
  let previous: Fiscal['state']['review'] = null;
  let page: Fiscal['state']['view'] = null;
  function reset() {
    selected = reference.textContent = chosen.textContent = '';
    trigger?.setAttribute('aria-expanded', 'false');
    trigger = null;
    fields.reset();
    codes.reset();
    for (const field of [provider, service, classification]) field.setCustomValidity('');
    previous = null;
    details.replaceChildren();
    findings.replaceChildren();
    result.hidden = box.hidden = true;
    box.dataset.denied = 'true';
  }
  function close(restoreFocus: boolean) {
    const source = trigger;
    reset();
    c.discardReview();
    if (restoreFocus) source?.focus();
  }
  documents.addEventListener('toggle', () => { if (!documents.open && selected) close(false); });
  // Section navigation hides the panel without closing its details element.
  new MutationObserver(() => {
    if (selected && ui.panel.hasAttribute('data-off')) close(false);
  }).observe(ui.panel, {attributes:true, attributeFilter:['data-off']});
  fields.oninput = fields.onchange = () => c.discardReview();
  fields.onsubmit = event => {
    event.preventDefault();
    if (!selected || page !== c.state.view || box.hidden || !documents.open) return;
    void c.review({draft_id:selected, competence:competence.value, regime:regime.value,
      provider_city:provider.value, service_city:service.value, service_code:classification.value});
  };
  function offer(row: HTMLElement, draft: Draft) {
    if (draft.model !== 'NFSE') return;
    const start = button(row, '', 'Conferir NFS-e', () => {
      if (c.locked || !row.isConnected || !c.state.view?.drafts.includes(draft)) return;
      c.closeStock();
      if (c.state.productSelection) c.closeProduct();
      close(false);
      trigger = start;
      selected = draft.id;
      reference.textContent = 'Venda ' + draft.sale.slice(-8) + ' · Rascunho de ' + dateTime(draft.at) + ' (horário deste dispositivo)';
      start.setAttribute('aria-expanded', 'true');
      box.hidden = false;
      box.dataset.denied = 'false';
      heading.focus();
    });
    start.setAttribute('aria-expanded', 'false');
    start.setAttribute('aria-controls', box.id);
    start.setAttribute('aria-label', 'Conferir NFS-e da venda ' + draft.sale.slice(-8));
  }
  function render(state: Fiscal['state']) {
    renderPreview(state);
    codes.render();
    if (!state.authority || page !== state.view) {
      const refused = selected && state.authority && !state.view;
      reset();
      page = state.view;
      if (refused) { ui.status.tabIndex = -1; ui.status.focus(); }
    }
    const review = state.review;
    if (previous === review) return;
    previous = review;
    details.replaceChildren();
    findings.replaceChildren();
    result.hidden = !review || review.draft !== selected;
    if (!review || result.hidden) return;
    for (const [label, value] of [['Receita bruta do serviço', money(review.amount)], ['Data em Cuiabá (MT)', review.day.split('-').reverse().join('/')]]) {
      const group = area(details);
      make(group, 'dt', '', label);
      make(group, 'dd', '', value);
    }
    for (const finding of review.findings) make(findings, 'li', '', FINDINGS[finding]);
    title.focus();
  }
  reset();
  return {offer, render, discard: () => close(false)};
}
