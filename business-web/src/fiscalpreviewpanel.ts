import type { Fiscal } from './fiscal.js';
import { cents } from './expensereviews.js';
import { RTC_REQUIRED, SORRISO, rtcConflict, validLocalTime } from './fiscalpreview.js';
import { documentKind } from './fiscalparties.js';
import { mountBuyerFill } from './fiscalpartypanel.js';
import { mountFiscalPrint } from './fiscalprintpanel.js';
import { money } from './format.js';
import type { controls } from './privatepanel.js';

const longDate = new Intl.DateTimeFormat('pt-BR', {dateStyle:'long', timeZone:'UTC'});
export function localDateCaption(value: string) {
  if (!validLocalTime(value)) return '';
  // Display the entered civil time unchanged, regardless of the browser's zone.
  const [date, time] = value.split('T');
  return longDate.format(Date.parse(date)) + ' às ' + time + (time.length === 5 ? ':00' : '') + ' (MT)';
}

// Native maxlength truncates pasted text in UTF-16 units. The DPS limits are
// Unicode code points, so preserve the input and let the user correct it.
export function validatePreviewText(field: HTMLInputElement, limit: number) {
  let length = 0;
  for (const _ of field.value) {
    if (++length > limit) break;
  }
  field.setCustomValidity(length > limit ? 'Use no máximo ' + limit + ' caracteres.' : '');
}

type Preview = NonNullable<Fiscal['state']['preview']>;

export function mountProvider(ui: ReturnType<typeof controls>, section: HTMLElement, c: Fiscal, kind: 'preview' | 'goods') {
  const {make, area, button, select, options} = ui;
  const open = button(section,kind + '-open',kind === 'goods' ? 'Preparar prévia do XML' : 'Preparar prévia da DPS',
    () => { void c.previewEntities(false,kind); });
  const body = make(section,'div',kind + '-body');
  open.setAttribute('aria-controls', body.id);
  const heading = make(body,'h5',kind + '-provider',kind === 'goods' ? 'Escolha o emitente' : 'Escolha o prestador');
  heading.tabIndex = -1;
  make(body, 'p', '', 'Somente pessoas jurídicas declaradas e estabelecimentos de Sorriso aparecem aqui. O cadastro não comprova habilitação.', 'field-help');
  const grid = area(body, 'field-grid');
  const entity = select(grid,kind + '-entity','Pessoa jurídica',{});
  const nextEntity = button(entity.parentElement!,kind + '-more-entities','Carregar mais empresas',() => { void c.previewEntities(true,kind); });
  const place = select(grid,kind + '-place','Estabelecimento',{});
  const nextPlace = button(place.parentElement!,kind + '-more-places','Carregar mais estabelecimentos',() => { void c.previewPlaces(entity.value,true,kind); });
  entity.onchange = () => { void c.previewPlaces(entity.value,false,kind); };
  place.onchange = () => c.previewPlace(place.value,kind);
  entity.autocomplete = place.autocomplete = 'off';
  const info = make(body,'p',kind + '-info','','field-help');
  info.setAttribute('role','status');
  let previousEntities: Preview['entities'] | null = null, previousPlaces: Preview['places'] = null;
  function choices(field: HTMLSelectElement, items: {id: string; name: string}[], placeholder: string) {
    options(field, {'':placeholder, ...Object.fromEntries(items.map(row => [row.id, (row.name || 'Cadastro') + ' · ' + row.id.slice(-8)]))});
  }
  function render(state: Fiscal['state']) {
    section.hidden = kind === 'goods' ? !c.goodsAccess : !c.previewAccess;
    const preview = section.hidden ? null : state[kind];
    const entities = preview?.entities ?? null, places = preview?.places ?? null;
    const opening = !previousEntities && !!entities;
    open.hidden = !!preview;
    open.setAttribute('aria-expanded', String(!!preview));
    body.hidden = !preview;
    if (entities !== previousEntities) choices(entity, entities?.items ?? [], 'Selecione a empresa');
    if (places !== previousPlaces) choices(place, places?.items ?? [], 'Selecione o estabelecimento');
    previousEntities = entities;
    previousPlaces = places;
    entity.value = preview?.entity?.id ?? '';
    place.value = preview?.place?.id ?? '';
    place.parentElement!.hidden = !places;
    nextPlace.hidden = !places?.next;
    nextEntity.hidden = !entities?.next;
    info.textContent = !preview ? '' : state.busy ? 'Consultando…'
      : !entities?.items.length ? 'Nenhuma empresa elegível nas páginas carregadas.'
      : places && !places.items.length ? 'Nenhum estabelecimento elegível nas páginas carregadas.' : '';
    if (opening) heading.focus();
    return preview;
  }
  return {open,body,render};
}

export function mountFiscalPreview(ui: ReturnType<typeof controls>, host: HTMLElement, c: Fiscal) {
  const {make, area, button, input, select} = ui;
  const section = make(host, 'section', 'preview');
  const title = make(section, 'h4', 'preview-title', 'Prévia da declaração de prestação de serviços (DPS)');
  section.setAttribute('aria-labelledby', title.id);
  make(section, 'p', '', 'Simule o XML de um serviço em Sorriso (MT) com dados fictícios. O valor vem da venda original, mesmo quando parte dela já foi recebida.');
  const {open,body,render:provider} = mountProvider(ui,section,c,'preview');

  const form = ui.form(body, 'preview-form');
  form.spellcheck = false;
  function group(label: string, help = '') {
    const box = make(form, 'fieldset');
    make(box, 'legend', '', label);
    if (help) make(box, 'p', '', help, 'field-help');
    return area(box, 'field-grid');
  }
  function text(parent: HTMLElement, key: string, label: string, max: number, required = true) {
    const field = input(parent, 'preview-' + key, label, 'text', required);
    field.maxLength = max;
    return field;
  }
  function digits(parent: HTMLElement, key: string, label: string, width: number, required = true) {
    const field = text(parent, key, label, width, required);
    field.inputMode = 'numeric';
    field.pattern = '[0-9]{' + width + '}';
    field.placeholder = width + ' dígitos';
    return field;
  }
  function city(parent: HTMLElement, key: string, label: string) {
    const field = input(parent, 'preview-' + key, label + ' · Sorriso (MT)');
    field.readOnly = true;
    field.value = field.defaultValue = SORRISO;
    return field;
  }
  const issuance = group('Dados da simulação', 'Use o horário de Sorriso (UTC−4), a partir da competência e até o momento atual. A série e o número não serão reservados.');
  const issued = input(issuance, 'preview-issued-at', 'Data e hora simuladas', 'datetime-local');
  issued.step = '1';
  const dateHelp = make(issued.parentElement!, 'p', 'preview-date-help', '', 'field-help');
  dateHelp.setAttribute('role','status');
  issued.setAttribute('aria-describedby',dateHelp.id);
  issued.oninput = issued.onchange = () => { dateHelp.textContent = localDateCaption(issued.value); };
  const issueCity = city(issuance, 'issue-city', 'IBGE da emissão');
  const series = text(issuance, 'series', 'Série de 1 a 49999', 5);
  const number = text(issuance, 'number', 'Número da DPS · até 15 dígitos', 15);
  series.inputMode = number.inputMode = 'numeric';
  series.pattern = '([1-9][0-9]{0,3}|[1-4][0-9]{4})';
  number.pattern = '[1-9][0-9]{0,14}';
  const im = input(issuance, 'preview-provider-im', 'Inscrição municipal (opcional)', 'text', false);
  const municipal = digits(issuance, 'municipal-code', 'Código municipal do serviço (opcional)', 3, false);
  const description = input(issuance, 'preview-description', 'Descrição do serviço · até 2000 caracteres');
  description.parentElement!.className = 'preview-wide';
  const points = text(issuance, 'simples-basis-points', 'Tributos do Simples em pontos-base', 4);
  points.inputMode = 'numeric';
  points.pattern = '(0|[1-9][0-9]{0,3})';
  const example = make(issuance, 'p', 'preview-points-help', 'Informe de 0 a 9999. Por exemplo, 607 representa 6,07%. O sistema não calcula a alíquota.', 'field-help');
  points.setAttribute('aria-describedby',example.id);

  const fillBuyer = mountBuyerFill(ui,form,c,'preview',party => {
    const person = documentKind(party.document) === 'CPF';
    kind.value = person ? 'PERSON' : 'COMPANY';
    cpf.value = person ? party.document : '';
    cnpj.value = person ? '' : party.document;
    name.value = party.name;
    buyerCity.value = party.municipality_code;
    postal.value = party.postal_code;
    street.value = party.street;
    house.value = party.street_number;
    district.value = party.district;
    confirm.checked = false;
    requirements();
    return person ? cpf : cnpj;
  });
  const buyer = group('Tomador fictício', 'Quem contrata o serviço também é o destinatário. Use um documento de teste diferente do prestador, sem pontuação e com dígitos verificadores válidos.');
  const kind = select(buyer, 'preview-buyer-kind', 'Tipo de tomador', {COMPANY:'Pessoa jurídica (CNPJ)', PERSON:'Pessoa física (CPF)'});
  const cnpj = text(buyer, 'buyer-cnpj', 'CNPJ de teste', 14);
  cnpj.pattern = '[0-9A-Z]{12}[0-9]{2}';
  const cpf = digits(buyer, 'buyer-cpf', 'CPF de teste', 11);
  const name = input(buyer, 'preview-buyer-name', 'Nome ou razão social');
  const buyerCity = digits(buyer, 'buyer-city', 'IBGE do município do tomador · Sorriso é ' + SORRISO, 7);
  buyerCity.value = buyerCity.defaultValue = SORRISO;
  const postal = digits(buyer, 'buyer-postal-code', 'CEP', 8);
  const street = text(buyer, 'buyer-street', 'Logradouro', 255);
  const house = text(buyer, 'buyer-number', 'Número', 60);
  const district = text(buyer, 'buyer-district', 'Bairro', 60);

  const values = group('Desconto e retenção', 'Opcional. O desconto incondicionado reduz a base do ISS. Só uma empresa de Sorriso pode reter o ISS neste ensaio. A alíquota retida é a efetiva do Simples no mês anterior ao do serviço (LC 123/2006, art. 21, § 4º). O sistema não a calcula nem confirma se a retenção se aplica.');
  const discount = text(values, 'discount', 'Desconto incondicionado (R$)', 14, false);
  discount.inputMode = 'decimal';
  discount.placeholder = 'Ex. 49,90';
  const rate = text(values, 'withheld-rate', 'Alíquota do ISS retido, em pontos-base', 3, false);
  rate.inputMode = 'numeric';
  rate.pattern = '([1-9][0-9]?|[1-4][0-9]{2}|500)';
  rate.placeholder = 'Ex. 201 para 2,01%';

  const codes = group('Classificação e tributos', 'A partir da competência de 1º de março de 2027, o ensaio exige os quatro códigos. Antes disso, eles são opcionais. Ao indicar a operação, o CST ou a classificação, informe os quatro.');
  const conflict = make(codes.parentElement!, 'p', 'preview-rtc-conflict', 'Atenção: as fontes oficiais divergem para janeiro e fevereiro de 2027. O Ato Conjunto RFB/CGIBS 27/2026 começa a exigir o grupo de IBS e CBS em 1º de março para o Simples fora do regime regular. O Anexo I de teste da NFS-e, mais antigo, ainda indica datas anteriores. O serviço pode recusar uma declaração real sem o grupo. Confirme com a contabilidade.', 'setup-notice');
  conflict.setAttribute('role','note');
  const nbs = digits(codes, 'nbs', 'NBS do serviço', 9);
  const operation = digits(codes, 'operation', 'Indicador da operação', 6);
  const cst = digits(codes, 'cst', 'Código de situação tributária (CST)', 3);
  const classification = digits(codes, 'classification', 'Classificação tributária · começa com o CST', 6);
  const profile = make(form, 'label', 'preview-profile');
  const confirm = make(profile, 'input', 'preview-confirm');
  confirm.type = 'checkbox';
  confirm.required = true;
  const statement = make(profile, 'span');
  const error = make(form, 'p', 'preview-error', '', 'form-error');
  error.setAttribute('role', 'alert');
  button(area(form,'state-actions'), 'preview-submit', 'Gerar prévia sem assinatura');
  function requirements() {
    const person = kind.value === 'PERSON', away = buyerCity.value !== SORRISO;
    // The shared panel enables every control after a request, so a hidden
    // field stays empty and optional instead of disabled.
    for (const [field, used] of [[cnpj, !person], [cpf, person]] as const) {
      field.parentElement!.hidden = !(field.required = used);
      if (!used) field.value = '';
    }
    rate.setCustomValidity(rate.value && (person || away) ? 'A retenção exige uma empresa de Sorriso como tomadora.' : '');
    const off = discount.value ? cents(discount.value) : '0';
    discount.setCustomValidity(off === null ? 'Informe um valor em reais, sem separador de milhar.'
      : Number(off) && c.state.review && Number(off) >= c.state.review.amount ? 'O desconto precisa ser menor que o valor do serviço.' : '');
    statement.textContent = 'Confirmo que os dados são fictícios e que o cenário é de ME ou EPP do Simples Nacional que não optou pelo regime regular de IBS e CBS, ' +
      'com ISS incluído, serviço tributável sem regime especial ' + (rate.value ? 'e com o ISS retido pelo tomador, sem outras retenções,' : 'nem retenções') +
      ' e tomador ' + (person ? 'pessoa física' : 'pessoa jurídica') + ' como destinatário.';
    validatePreviewText(im,15);
    validatePreviewText(name,300);
    validatePreviewText(description,2000);
    const full = (c.state.reviewInput?.competence ?? '') >= RTC_REQUIRED || !!(operation.value || cst.value || classification.value);
    for (const field of [operation,cst,classification,nbs]) field.required = full;
    for (const code of [municipal,postal,buyerCity,nbs,operation,classification]) {
      code.setCustomValidity(/^0+$/.test(code.value) ? 'O código não pode conter apenas zeros.' : '');
    }
    if (cst.value && classification.value && !classification.value.startsWith(cst.value)) classification.setCustomValidity('Os três primeiros dígitos devem coincidir com o CST.');
  }
  form.oninput = form.onchange = event => {
    if (event.target !== confirm) confirm.checked = false;
    requirements();
    c.editPreview();
  };
  form.onsubmit = event => {
    event.preventDefault();
    if (section.hidden || body.hidden || form.hidden) return;
    const person = kind.value === 'PERSON', wide = person || buyerCity.value !== SORRISO || !!rate.value || Number(cents(discount.value) ?? discount.value) !== 0;
    void c.preparePreview({
      issued_at:issued.value, issue_city:issueCity.value, series:series.value, number:number.value, provider_im:im.value,
      municipal_code:municipal.value, description:description.value, simples_basis_points:points.value,
      buyer_cnpj:person ? '' : cnpj.value, buyer_name:name.value, buyer_city:buyerCity.value, buyer_postal_code:postal.value,
      buyer_street:street.value, buyer_number:house.value, buyer_district:district.value,
      nbs:nbs.value, operation:operation.value, cst:cst.value, classification:classification.value, confirmed:confirm.checked,
      ...(wide && {variant:{buyer_cpf:person ? cpf.value : '', rate:rate.value, discount:discount.value}})
    });
  };

  const result = make(body, 'div', 'preview-result');
  const outcome = make(result, 'h5', 'preview-outcome', 'DPS 1.02 · SEM VALOR FISCAL');
  outcome.tabIndex = -1;
  const summary = make(result, 'p', 'preview-summary');
  make(result, 'p', '', 'Ambiente de teste · Sem assinatura, reserva de número ou envio ao fisco. A comparação do SHA-256 confere apenas os bytes recebidos.', 'field-help');
  const print = mountFiscalPrint(ui,result,'preview');
  make(result, 'p', '', 'SHA-256 conferido');
  const sha = make(result, 'code', 'preview-sha');
  const xml = make(result, 'pre', 'preview-xml');
  xml.tabIndex = 0;
  xml.setAttribute('aria-label','XML da DPS sem assinatura e sem valor fiscal');
  const close = button(area(body,'state-actions'), 'preview-close', 'Fechar e limpar a prévia', () => {
    c.closePreview();
    open.focus();
  });

  let previousPlace: Preview['place'] = null, previousResult: Preview['result'] = null;
  return function render(state: Fiscal['state']) {
    const preview = provider(state);
    const selected = preview?.place ?? null, value = preview?.result ?? null;
    close.disabled = false;
    form.hidden = !selected;
    conflict.hidden = !rtcConflict(state.reviewInput?.competence ?? '');
    if (previousPlace !== selected || !preview) {
      form.reset();
      dateHelp.textContent = '';
      requirements();
      previousPlace = selected;
    }
    fillBuyer(state);
    issued.min = state.reviewInput ? state.reviewInput.competence + 'T00:00:00' : '';
    issued.max = state.review ? state.review.day + 'T23:59:59' : '';
    error.textContent = selected && !value && !state.busy ? state.message : '';
    result.hidden = !value;
    if (value !== previousResult) {
      previousResult = value;
      print(value?.xml ?? null);
      xml.textContent = value?.xml ?? '';
      sha.textContent = value?.sha256 ?? '';
      summary.textContent = value && state.review ? money(state.review.amount) +
        (value.discount ? ' · Desconto ' + money(value.discount) + ' · Base do ISS ' + money(state.review.amount - value.discount) : '') +
        (value.withheld ? ' · ISS retido pelo tomador a ' + (value.withheld / 100).toFixed(2).replace('.',',') + '%' : '') + ' · Conferência em ' + value.day.split('-').reverse().join('/') + ' (MT)' : '';
      if (value) outcome.focus();
    }
  };
}
