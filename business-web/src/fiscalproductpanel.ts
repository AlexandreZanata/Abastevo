import type { Fiscal } from './fiscal.js';
import { orderLines, paymentLines } from './fiscalcommercialpanel.js';
import { mountFiscalGoods } from './fiscalgoodspanel.js';
import { type Product, type Profile, type ProductSelection, NO_GTIN, validDescription, validGTIN } from './fiscalproducts.js';
import { money, quantity } from './format.js';
import type { controls } from './privatepanel.js';

type Overview = NonNullable<Fiscal['state']['view']>;

// Portal Nacional da NF-e, NT 2013.006, p. 4. No origin is preselected.
const origins: Record<string,[string,string]> = {
  '0':['Nacional · demais casos','Produto nacional fora dos códigos 3, 4, 5 e 8.'],
  '1':['Estrangeira · importação direta','Importação direta fora do código 6.'],
  '2':['Estrangeira · compra no Brasil','Compra no mercado interno fora do código 7.'],
  '3':['Nacional · acima de 40% até 70%','Conteúdo de importação maior que 40% e de até 70%.'],
  '4':['Nacional · processo produtivo básico','Produção nacional conforme os processos produtivos básicos previstos na legislação aplicável.'],
  '5':['Nacional · até 40%','Conteúdo de importação de até 40%.'],
  '6':['Estrangeira · direta, casos especiais','Importação direta de bem sem similar nacional na lista da Camex ou de gás natural.'],
  '7':['Estrangeira · compra local, casos especiais','Compra no Brasil de bem sem similar nacional na lista da Camex ou de gás natural.'],
  '8':['Nacional · acima de 70%','Conteúdo de importação superior a 70%.'],
};
const originText = (value: string) => origins[value] ? value + ' · ' + origins[value][0] : 'Não selecionada';

export function profileRows(profile: Profile, reference: Product['ncmReference'] = null) {
  const rows: [string,string][] = [['Descrição',profile.description || 'Pendente'],['NCM',profile.ncm || 'Pendente']];
  if (reference) {
    const edition = reference.edition.split('-').reverse().join('/');
    rows.push(['NCM na lista do MDIC de ' + edition,reference.listed
      ? 'Consta na lista. A classificação ainda requer conferência.'
      : 'Não consta na lista. Confira o código e a vigência.']);
  }
  rows.push(['Origem',originText(profile.origin)],['GTIN',profile.gtin || 'Pendente'],['CEST',profile.cest || 'Não informado']);
  return rows;
}

export function mountFiscalProduct(ui: ReturnType<typeof controls>, c: Fiscal, stock: HTMLDetailsElement,
  documents: HTMLDetailsElement, operation: () => string, clearReview: () => void) {
  const {make, area, button, input, select} = ui;
  const panel = make(stock,'section','product');
  make(panel,'p','','Beta · SEM VALOR FISCAL','eyebrow');
  const heading = make(panel,'h3','product-title','Perfil fiscal do produto');
  heading.tabIndex = -1;
  panel.setAttribute('aria-labelledby',heading.id);
  const source = make(panel,'p','product-source');
  const status = make(panel,'p','product-status');
  status.setAttribute('role','status');
  const summary = make(panel,'dl','product-summary','','record-fields');
  const guidance = make(panel,'p','','Classificação pendente de conferência. Emissão bloqueada. Confira com o responsável fiscal a origem, a classificação, o estabelecimento e os dados da operação.','field-help');
  const renderGoods = mountFiscalGoods(ui,panel,c);
  const fields = ui.form(panel,'product-form');
  fields.spellcheck = false;
  const editTitle = make(fields,'h4');
  make(fields,'p','','Use dados fictícios, sem informações pessoais. A declaração vale para este SKU em toda a empresa. Ela não altera o saldo, as vendas nem os rascunhos anteriores.','field-help');
  const grid = area(fields,'field-grid');
  const description = input(grid,'product-description','Descrição do produto');
  description.parentElement!.className = 'product-wide';
  description.placeholder = 'Até 120 caracteres';
  const ncm = input(grid,'product-ncm','NCM · 8 dígitos');
  const cest = input(grid,'product-cest','CEST · 7 dígitos (opcional)','text',false);
  ncm.pattern = '[0-9]{8}';
  cest.pattern = '[0-9]{7}';
  const note = make(grid,'p','product-codes','Mantenha os zeros à esquerda. Deixar o CEST em branco não confirma uma dispensa.','field-help product-wide');
  ncm.setAttribute('aria-describedby',note.id);
  cest.setAttribute('aria-describedby',note.id);
  const origin = select(grid,'product-origin','Origem da mercadoria',{'':'Selecione a origem'});
  for (const code of Object.keys(origins)) make(origin,'option','',originText(code)).value = code;
  const details = make(grid,'p','product-origin-help','','field-help');
  origin.setAttribute('aria-describedby',details.id);
  const gtin = input(grid,'product-gtin','GTIN · 8, 12, 13 ou 14 dígitos');
  ncm.inputMode = cest.inputMode = gtin.inputMode = 'numeric';
  const absence = make(grid,'label','','','check-label');
  const noGtin = make(absence,'input','product-no-gtin');
  noGtin.type = 'checkbox';
  make(absence,'span','','Declaro que o produto não possui GTIN (SEM GTIN).');
  make(fields,'h4','','Confira antes de salvar');
  const review = make(fields,'dl','product-fields','','record-fields');
  const confirmation = make(fields,'label','','','check-label');
  const confirmed = make(confirmation,'input','product-confirm');
  confirmed.type = 'checkbox';
  confirmed.required = true;
  make(confirmation,'span','','Revisei os dados fictícios e confirmo a declaração do produto para toda a empresa.');
  const save = button(area(fields,'state-actions'),'product-save','Salvar declaração');
  const close = button(area(panel,'state-actions'),'product-close','Fechar e limpar',() => discard(true));

  let trigger: HTMLButtonElement | null = null;
  let shown: Fiscal['state']['product'] = null;
  function row(list: HTMLDListElement, label: string, value: string) {
    make(list,'dt','',label);
    make(list,'dd','',value);
  }
  function entered() {
    return {description:description.value,ncm:ncm.value,origin:origin.value,gtin:gtin.value,cest:cest.value};
  }
  function updateFields() {
    close.disabled = false;
    gtin.disabled = c.locked || noGtin.checked;
    gtin.required = !noGtin.checked;
    save.disabled = !c.writable || !confirmed.checked;
  }
  function edits() {
    if (noGtin.checked) gtin.value = '';
    gtin.setCustomValidity(gtin.value && !validGTIN(gtin.value) ? 'Confira o tamanho e o dígito verificador do GTIN.' : '');
    description.setCustomValidity(description.value && !validDescription(description.value) ?
      'Use até 120 caracteres imprimíveis do alfabeto latino, sem espaços nas extremidades.' : '');
    for (const field of [ncm,cest]) field.setCustomValidity(/^0+$/.test(field.value) ? 'O código não pode conter apenas zeros.' : '');
    details.textContent = origins[origin.value]?.[1] ?? 'Consulte a tabela de origem da NF-e. Os percentuais se referem ao conteúdo de importação.';
    review.replaceChildren();
    const proposed = {...entered(),gtin:noGtin.checked ? NO_GTIN : gtin.value};
    for (const [label,value] of profileRows(proposed)) row(review,label,value);
    updateFields();
  }
  fields.oninput = fields.onchange = event => {
    if (event.target !== confirmed) {
      confirmed.checked = false;
      c.editProduct();
    }
    edits();
  };
  fields.onsubmit = event => {
    event.preventDefault();
    if (panel.hidden || fields.hidden || save.disabled || !shown || shown !== c.state.product) return;
    void c.productSave({...entered(),noGtin:noGtin.checked,confirmed:confirmed.checked},operation());
  };

  function clear() {
    fields.reset();
    for (const field of [description,ncm,cest,gtin]) field.setCustomValidity('');
    summary.replaceChildren();
    review.replaceChildren();
    source.textContent = status.textContent = details.textContent = editTitle.textContent = '';
    shown = null;
    guidance.hidden = fields.hidden = true;
  }
  function discard(restoreFocus: boolean) {
    const previous = trigger;
    c.closeProduct();
    if (restoreFocus && previous?.isConnected) previous.focus();
  }
  for (const host of [stock,documents]) host.addEventListener('toggle',() => {
    if (!host.open && panel.parentElement === host && c.state.productSelection) discard(false);
  });
  new MutationObserver(() => {
    if (c.state.productSelection && ui.panel.hasAttribute('data-off')) discard(false);
  }).observe(ui.panel,{attributes:true,attributeFilter:['data-off']});

  function offer(listItem: HTMLElement, ref: Overview['items'][number] | Overview['drafts'][number]) {
    if ('model' in ref && ref.model === 'NFSE') return;
    const action = button(listItem,'','sku' in ref ? 'Perfil fiscal' : 'Conferir produto',() => {
      const view = c.state.view;
      const fromStock = 'sku' in ref;
      const host = fromStock ? stock : documents;
      if (!view || c.locked || !listItem.isConnected || !host.open ||
        !(fromStock ? view.items.includes(ref) : view.drafts.includes(ref))) return;
      clearReview();
      trigger?.setAttribute('aria-expanded','false');
      trigger = action;
      action.setAttribute('aria-expanded','true');
      host.append(panel);
      const selection: ProductSelection = fromStock ? {sku:ref.sku} : {draft_id:ref.id};
      void c.productRead(selection);
    });
    action.setAttribute('aria-controls',panel.id);
    action.setAttribute('aria-expanded','false');
    if ('sku' in ref) {
      action.dataset.sku = ref.sku;
      action.setAttribute('aria-label','Perfil fiscal de ' + ref.sku);
    } else {
      action.dataset.draftId = ref.id;
      action.setAttribute('aria-label','Conferir produto da venda ' + ref.sale.slice(-8));
    }
  }
  function render(state: Fiscal['state']) {
    renderGoods(state);
    const {product,productSelection,view} = state;
    if (!state.authority || !view || !productSelection) {
      if (trigger && state.authority && !view) { ui.status.tabIndex = -1; ui.status.focus(); }
      trigger?.setAttribute('aria-expanded','false');
      trigger = null;
      panel.hidden = true;
      panel.dataset.denied = 'true';
      clear();
      return;
    }
    panel.hidden = false;
    panel.dataset.denied = 'false';
    updateFields();
    if (!product) {
      clear();
      status.textContent = 'Consultando o perfil fiscal…';
      return;
    }
    if (product === shown) return;
    clear();
    shown = product;
    const {sku,unit,revision,profile,draft} = product;
    source.textContent = sku + ' · ' + unit + (draft ? ' · ' + (draft.model === '55' ? 'NF-e' : 'NFC-e') +
      ' · Modelo ' + draft.model + ' · Venda ' + draft.sale : ' · Estoque da empresa');
    status.textContent = profile ? 'Perfil declarado · Revisão ' + revision : 'Perfil ainda não declarado · Revisão 0';
    if (draft) {
      row(summary,'Rascunho',draft.id);
      const order = draft.document;
      if (order) {
        row(summary,'Número comercial',order.external_number);
        for (const [n,[label,value]] of orderLines(order).entries()) {
          const detail = product.products?.get(order.items[n].sku);
          const version = detail?.profile ? detail.profile.description + ' · NCM ' + detail.profile.ncm + ' · Revisão ' + detail.revision
            : 'Perfil pendente. Declare este produto no estoque antes da prévia.';
          row(summary,label,value + ' · ' + version);
        }
        row(summary,'Total da venda',money(order.total_centavos));
        row(summary,'Pagamentos',paymentLines(order).join(' · '));
        row(summary,'Perfil em edição','Primeiro item · ' + sku + '. Confira os outros produtos no estoque.');
      } else {
        row(summary,'Quantidade vendida',quantity(draft.quantity,unit));
        row(summary,'Valor original da venda',money(draft.amount));
        row(summary,'Base da conferência','Perfil atual do SKU. O rascunho não guarda a classificação da data da venda.');
      }
    }
    if (profile) {
      for (const [label,value] of profileRows(profile,product.ncmReference)) row(summary,label,value);
    }
    guidance.hidden = false;
    fields.hidden = !view.write;
    if (view.write) {
      editTitle.textContent = profile ? 'Declarar nova revisão' : 'Declarar perfil do produto';
      description.value = profile?.description ?? '';
      ncm.value = profile?.ncm ?? '';
      origin.value = profile?.origin ?? '';
      cest.value = profile?.cest ?? '';
      noGtin.checked = profile?.gtin === NO_GTIN;
      gtin.value = noGtin.checked ? '' : profile?.gtin ?? '';
      edits();
    }
    heading.focus();
  }
  return {offer,render};
}
