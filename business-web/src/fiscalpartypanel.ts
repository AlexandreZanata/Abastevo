import type { CompanyTransport } from './api.js';
import { type Fiscal, MODELS } from './fiscal.js';
import { type DraftParty, INDICATORS, PRIVATE, Parties, type Party, type PartyRow, ROLES, blank, buyerGap, buyerNote, buys, documentKind, problems, supplies } from './fiscalparties.js';
import { SORRISO } from './fiscalpreview.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';

type Draft = NonNullable<Fiscal['state']['view']>['drafts'][number];

// B-BR-FIS-239. The registry and the customer of a draft share one section.
export function mountFiscalParties(ui: ReturnType<typeof controls>, host: HTMLElement, browser: Window, api: CompanyTransport,
  lost: (message: string) => void, c: Fiscal) {
  const box = ui.make(host,'details','parties');
  ui.make(box,'summary','','Clientes e fornecedores').dataset.find = 'cliente fornecedor destinatário tomador comprador cadastro CPF CNPJ endereço apagar dados pessoais';
  const own = controls(host.ownerDocument,'parties',box,'h3');
  const {make, area, form, button, input, select, options} = own;
  own.title.textContent = 'Cadastro da empresa';
  make(own.panel,'p','','Use dados fictícios enquanto a emissão estiver fechada. Registre só o que o documento precisa. O cadastro não comprova que a pessoa, a inscrição ou o endereço existe.','field-help');

  const draftBox = make(own.panel,'section','draft');
  const draftTitle = make(draftBox,'h4','draft-title','Cliente do rascunho');
  draftTitle.tabIndex = -1;
  draftBox.setAttribute('aria-labelledby',draftTitle.id);
  const draftSource = make(draftBox,'p','draft-source','','field-help');
  const draftFacts = make(draftBox,'p','draft-facts');
  const draftNote = make(draftBox,'p','draft-note','','field-help');
  const draftActions = area(draftBox,'state-actions');
  const remove = button(draftActions,'draft-remove','Retirar a escolha',() => {
    const {draft} = p.state;
    void p.choose(null,operation(),() => browser.confirm(company() + '\nRetirar o cliente deste rascunho?' + (draft?.frozen?.party ? '\n' + draft.frozen.party.name : '')));
  });
  const leave = button(draftActions,'draft-close','Concluir',() => {
    const back = trigger;
    p.closeDraft();
    if (back?.isConnected) back.focus();
  });

  const search = form(own.panel,'search','inline-form');
  const query = input(search,'query','Nome, CPF ou CNPJ','search',false);
  query.maxLength = 60;
  query.spellcheck = false;
  const role = select(search,'filter','Tipo',{'':'Todos',CUSTOMER:'Clientes',SUPPLIER:'Fornecedores'},false);
  button(search,'find','Pesquisar');
  const add = button(own.panel,'new','Novo cadastro',() => {
    if (!discard()) return;
    p.create();
    heading.focus();
  });
  const rows = make(own.panel,'ul','rows','','record-list');
  const more = button(own.panel,'more','Carregar mais',() => { void p.more(); });

  const card = form(own.panel,'form');
  card.spellcheck = false;
  const heading = make(card,'h4','form-title');
  heading.tabIndex = -1;
  const facts = make(card,'p','form-facts','','field-help');
  const grid = area(card,'field-grid');
  const kind = select(grid,'role','Tipo de cadastro',ROLES);
  const name = input(grid,'name','Nome ou razão social');
  const document = input(grid,'document','CPF ou CNPJ, sem pontuação (opcional)','text',false);
  document.placeholder = 'Só números no CPF';
  const indicator = select(grid,'ie-indicator','Situação no ICMS',{});
  // Object keys that look like integers lose their order.
  for (const key of ['9','1','2'] as const) make(indicator,'option','',INDICATORS[key]).value = key;
  const registration = input(grid,'state-registration','Inscrição estadual','text',false);
  const city = input(grid,'municipality-code','Código do IBGE do município (opcional)','text',false);
  city.placeholder = 'Sorriso (MT) é ' + SORRISO;
  const street = input(grid,'street','Logradouro (opcional)','text',false);
  const house = input(grid,'street-number','Número','text',false);
  const complement = input(grid,'complement','Complemento (opcional)','text',false);
  const district = input(grid,'district','Bairro','text',false);
  const postal = input(grid,'postal-code','CEP','text',false);
  postal.placeholder = '8 dígitos';
  const supplier = select(grid,'supplier','Fornecedor da frota vinculado (opcional)',{},false);
  const suppliers = button(supplier.parentElement!,'suppliers','Consultar fornecedores da frota',() => { void p.loadSuppliers(); });
  registration.inputMode = city.inputMode = postal.inputMode = 'numeric';
  const fields: Record<keyof Party, HTMLInputElement | HTMLSelectElement> = {role:kind,name,document,ie_indicator:indicator,
    state_registration:registration,street,street_number:house,complement,district,postal_code:postal,municipality_code:city,supplier_id:supplier};
  const keys = Object.keys(fields) as (keyof Party)[];
  for (const key of keys) fields[key].autocomplete = 'off';
  const pilot = make(card,'p','pilot','Em uma empresa piloto, o cadastro não guarda documento, inscrição nem endereço.','field-help');
  const actions = area(card,'state-actions');
  const save = button(actions,'save','Salvar cadastro');
  const erase = button(actions,'erase','Apagar dados pessoais',() => {
    void p.erase(operation(),party => browser.confirm(company() + '\nApagar definitivamente os dados de ' + party.name +
      '?\nTodas as revisões perdem nome, documento e endereço. Esta ação não pode ser desfeita.\nUm vínculo com fornecedores da frota e as cópias de segurança não são apagados por aqui.'));
  });
  const close = button(actions,'close','Fechar cadastro',() => {
    if (!discard()) return;
    p.closeRecord();
    (add.hidden ? query : add).focus();
  });

  const p = new Parties(api,render,lost,() => !!c.state.view?.write);
  const company = () => c.state.authority?.organization.name ?? '';
  const operation = () => browser.crypto.randomUUID();
  let trigger: HTMLButtonElement | null = null;
  let shownList: Parties['state']['list'] = null, shownDraft: Parties['state']['draft'] = null;
  let shownRecord: Parties['state']['open'] = null, shownNames: Parties['state']['suppliers'] = null;
  let changed = false;
  own.retry.onclick = () => { void p.retry(); };
  const discard = () => !changed || browser.confirm(company() + '\nDescartar os dados do cadastro em edição?');

  search.onsubmit = event => { event.preventDefault(); void p.find(role.value,query.value); };
  const entered = () => Object.fromEntries(keys.map(key => [key,fields[key].value])) as Party;
  function validate() {
    const found = problems(entered());
    for (const key of keys) fields[key].setCustomValidity(fields[key].parentElement!.hidden ? '' : found[key] ?? '');
  }
  function shape() {
    const {pilot:restricted, writable} = p;
    const exempt = indicator.value === '2', linked = supplies(kind.value);
    if (exempt) registration.value = '';
    if (!linked) supplier.value = '';
    for (const key of PRIVATE) fields[key].parentElement!.hidden = restricted;
    registration.parentElement!.hidden ||= exempt;
    supplier.parentElement!.hidden = !linked;
    pilot.hidden = !restricted;
    suppliers.hidden = !!p.state.suppliers;
    for (const key of keys) fields[key].disabled = !writable;
    validate();
  }
  card.oninput = card.onchange = () => {
    // Fold only ASCII letters, as the product code does.
    document.value = document.value.replace(/[a-z]/g,char => char.toUpperCase());
    changed = true;
    shape();
  };
  card.onsubmit = event => {
    event.preventDefault();
    if (card.hidden || !p.writable) return;
    void p.save(entered(),{operation:operation(),nonce:browser.crypto.randomUUID(),party:browser.crypto.randomUUID()},
      party => browser.confirm(company() + '\n' + (p.state.open?.id ? 'Salvar uma nova revisão de ' : 'Cadastrar ') + party.name + '?'));
  };

  function drawSuppliers(linked: string) {
    const names = p.state.suppliers ?? [];
    options(supplier,{'':'Sem vínculo',...(linked && !names.some(item => item.id === linked) ? {[linked]:'Fornecedor vinculado · ' + linked.slice(-8)} : {}),
      ...Object.fromEntries(names.map(item => [item.id,item.name + ' · ' + item.id.slice(-8)]))});
    supplier.value = linked;
  }
  function drawRecord() {
    const {open} = p.state, party = open?.party ?? blank();
    changed = false;
    drawSuppliers(party.supplier_id);
    for (const key of keys) fields[key].value = party[key];
    heading.textContent = !open ? '' : open.id ? 'Cadastro · revisão ' + open.revision : 'Novo cadastro';
    facts.textContent = !open?.id ? '' : open.party ? 'Registrado em ' + dateTime(open.at) + '. Salvar cria uma nova revisão. Os rascunhos guardam a revisão que receberam.'
      : 'Os dados deste cadastro foram apagados.';
  }
  function drawRow(item: PartyRow) {
    const li = make(rows,'li');
    make(li,'strong','',item.name);
    make(li,'span','',[ROLES[item.role],item.document && (item.document.startsWith('*') ? 'CPF ' : 'CNPJ ') + item.document,
      item.city && 'IBGE ' + item.city].filter(Boolean).join(' · '));
    const tools = area(li,'state-actions');
    button(tools,'','Abrir cadastro',() => {
      if (li.isConnected && discard()) void p.read(item.id).then(() => { if (p.state.open?.id === item.id) heading.focus(); });
    }).setAttribute('aria-label','Abrir cadastro de ' + item.name);
    if (!buys(item.role)) return;
    const use = button(tools,'','Usar no rascunho',() => {
      if (li.isConnected) void p.choose(item,operation(),() => browser.confirm(company() + '\nUsar ' + item.name +
        ' neste rascunho?\nO rascunho guarda a revisão ' + item.revision + '. Mudanças posteriores no cadastro não chegam a ele.'))
        .then(() => { if (!draftBox.hidden) draftTitle.focus(); });
    });
    use.dataset.choose = item.id;
    use.setAttribute('aria-label','Usar ' + item.name + ' no rascunho');
  }
  function drawDraft() {
    const {draft} = p.state, party = draft?.frozen?.party;
    draftSource.textContent = draftFacts.textContent = draftNote.textContent = '';
    if (!draft) return;
    draftSource.textContent = MODELS[draft.model] + ' · Rascunho ' + draft.draft.slice(-8) + ' · SEM VALOR FISCAL';
    // The complete document stays in the record. Two digits tell people apart.
    const id = party && documentKind(party.document) === 'CPF' ? 'CPF final ' + party.document.slice(-2) : party?.document && 'CNPJ ' + party.document;
    draftFacts.textContent = party ? [party.name,id,'revisão ' + draft.frozen!.revision].filter(Boolean).join(' · ')
      : draft.frozen ? 'Os dados do cliente escolhido foram apagados.' : 'Nenhum cliente escolhido. Pesquise e use um cadastro da lista.';
    draftNote.textContent = draft.reserved ? 'Este rascunho já está em uso por um documento. A escolha não pode mais mudar.'
      : party ? buyerGap(draft.model,party) : '';
  }

  function render(state: Parties['state']) {
    const {list, open, draft} = state;
    own.update(state,p.retryable);
    own.panel.setAttribute('aria-busy',String(state.busy));
    if (!state.authority) { search.reset(); trigger = null; }
    if (list !== shownList) {
      shownList = list;
      rows.replaceChildren();
      for (const item of list?.items ?? []) drawRow(item);
    }
    if (draft !== shownDraft) { shownDraft = draft; drawDraft(); }
    if (open !== shownRecord) { shownRecord = open; shownNames = state.suppliers; drawRecord(); }
    else if (state.suppliers !== shownNames) { shownNames = state.suppliers; drawSuppliers(supplier.value); }
    more.hidden = !list?.next;
    draftBox.hidden = !draft;
    card.hidden = !open?.party;
    const write = !!c.state.view?.write, frozen = draft?.frozen;
    const chosen = frozen && list?.items.find(item => item.id === frozen.id && item.revision === frozen.revision);
    for (const use of rows.querySelectorAll<HTMLButtonElement>('button[data-choose]')) {
      use.hidden = !draft || draft.reserved || !write || use.dataset.choose === chosen?.id;
    }
    remove.hidden = !frozen || draft.reserved || !write;
    add.hidden = save.hidden = !write;
    erase.hidden = !open?.id;
    shape();
    // Privacy first: a closed section keeps no person on the page.
    if (!box.open) p.release();
  }
  box.ontoggle = () => { if (!box.open) { changed = false; search.reset(); p.release(); } };
  new MutationObserver(() => { if (ui.panel.hasAttribute('data-off')) box.open = false; })
    .observe(ui.panel,{attributes:true,attributeFilter:['data-off']});

  return {
    offer(item: HTMLElement, draft: Draft) {
      const action = button(item,'','Cliente do rascunho',() => {
        if (!item.isConnected || !p.usable || !c.state.view?.drafts.includes(draft)) return;
        trigger = action;
        box.open = true;
        void p.openDraft(draft.id).then(() => { (draftBox.hidden ? own.title : draftTitle).focus(); });
      });
      action.dataset.partyDraft = draft.id;
      action.setAttribute('aria-controls',box.id);
      action.setAttribute('aria-label','Cliente do rascunho da venda ' + draft.sale.slice(-8));
    },
    render(state: Fiscal['state']) {
      p.follow(state.authority);
      if (p.state.draft && state.view && !state.view.drafts.some(item => item.id === p.state.draft?.draft)) p.closeDraft();
      render(p.state);
    },
  };
}

// The explicit fill of a preview form. Nothing is copied without the click.
export function mountBuyerFill(ui: ReturnType<typeof controls>, host: HTMLElement, c: Fiscal, kind: 'preview' | 'goods',
  apply: (party: Party, model: DraftParty['model']) => HTMLElement) {
  const place = ui.area(host);
  const fill = ui.button(place,kind + '-buyer-fill','Preencher com o cliente do rascunho',() => { void c.previewBuyer(kind); });
  const note = ui.make(place,'p',kind + '-buyer-note','','field-help');
  note.setAttribute('role','status');
  let previous: DraftParty | undefined, at: unknown = null;
  return function render(state: Fiscal['state']) {
    const preview = state[kind], buyer = preview?.buyer;
    if (at !== preview?.place) { at = preview?.place; note.textContent = ''; }
    if (buyer === previous || state.busy) return;
    previous = buyer;
    if (!buyer) { note.textContent = ''; return; }
    note.textContent = buyerNote(buyer);
    const party = buyer.frozen?.party;
    if (!party || buyerGap(buyer.model,party)) { fill.focus(); return; }
    apply(party,buyer.model).focus();
  };
}
