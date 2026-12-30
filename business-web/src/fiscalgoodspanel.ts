import type { Fiscal } from './fiscal.js';
import { SCENARIOS, consumerDocument, consumerRequired, saleAmount, scenarioAt, validNumericCode } from './fiscalgoods.js';
import { type Preview, cnpj, line } from './fiscalpreview.js';
import { localDateCaption, mountProvider } from './fiscalpreviewpanel.js';
import { mountBuyerFill } from './fiscalpartypanel.js';
import { mountFiscalPrint } from './fiscalprintpanel.js';
import { money, quantity } from './format.js';
import type { controls } from './privatepanel.js';

export function mountFiscalGoods(ui: ReturnType<typeof controls>, host: HTMLElement, c: Fiscal) {
  const {make,area,button,input,select} = ui;
  const section = make(host,'section','goods');
  const title = make(section,'h4','goods-title','Prévia da venda de mercadoria');
  section.setAttribute('aria-labelledby',title.id);
  make(section,'p','','Simule um XML sem assinatura com o perfil salvo e a venda original. Use somente dados fictícios de Sorriso (MT).','field-help');
  make(section,'p','','A lista mostra somente emitentes com razão social de 2 a 60 caracteres imprimíveis em Latin-1, sem espaços nas extremidades.','field-help');
  const {open,body,render:provider} = mountProvider(ui,section,c,'goods');
  const form = ui.form(body,'goods-form');
  form.spellcheck = false;
  const source = make(form,'p','goods-source');
  const scenario = select(form,'goods-scenario','Cenário de teste',{'':'Escolha um cenário',...Object.fromEntries(SCENARIOS.map(row => [row.id,row.label]))});
  const simple = make(form,'p','','Venda presencial de mercadoria nacional comum a consumidor final não contribuinte. Sem entrega, frete, desconto, crédito, retenção, substituição tributária ou outros ajustes. Combustíveis e setores especiais ficam fora do teste.','field-help');
  const commercial = make(form,'p','','Simulação com todos os itens, valores rateados e pagamentos de teste do documento comercial. Confira as revisões dos produtos. Nenhuma cobrança será feita.','field-help');
  const cash = make(form,'p','','O ensaio simula o valor integral em dinheiro, sem movimentar o caixa. Usa CRT 1, CFOP 5102, CSOSN 102 e CST 49 para PIS e Cofins com valores zerados. Não inclui detalhes de IBS e CBS nem determina a tributação aplicável.','field-help');
  function group(label: string, hint: string, id = '') {
    const box = make(form,'fieldset',id);
    make(box,'legend','',label);
    make(box,'p','',hint,'field-help');
    return {box,grid:area(box,'field-grid')};
  }
  function digits(grid: HTMLElement, key: string, label: string, size: number) {
    const field = input(grid,'goods-' + key,label);
    field.inputMode = 'numeric';
    field.placeholder = size + ' dígitos';
    field.pattern = '[0-9]{' + size + '}';
    return field;
  }
  const {grid} = group('Data e numeração simuladas','Use o horário de Sorriso (UTC−4), dentro do período do cenário e até o momento atual. Nenhum número será gerado ou reservado.');
  const issued = input(grid,'goods-issued-at','Data e hora simuladas','datetime-local');
  issued.step = '1';
  const dateHelp = make(issued.parentElement!,'p','goods-date-help','','field-help');
  dateHelp.setAttribute('role','status');
  issued.setAttribute('aria-describedby',dateHelp.id);
  const series = digits(grid,'series','Série de 1 a 889',3);
  series.pattern = '[1-9][0-9]{0,2}';
  series.placeholder = 'Até 3 dígitos';
  const number = digits(grid,'number','Número do documento',9);
  number.pattern = '[1-9][0-9]{0,8}';
  number.placeholder = 'Até 9 dígitos';
  const numeric = digits(grid,'numeric-code','Código numérico (cNF)',8);
  numeric.placeholder = 'Ex. 48261537';

  function address(parent: HTMLElement, id: string) {
    const postal = digits(parent,id + '-postal-code','CEP',8);
    const street = input(parent,'goods-' + id + '-street','Logradouro');
    const house = input(parent,'goods-' + id + '-number','Número');
    const district = input(parent,'goods-' + id + '-district','Bairro');
    return {postal,street,house,district};
  }
  const issuer = group('Estabelecimento em Sorriso','O CNPJ e o nome vêm do cadastro selecionado. Informe a inscrição e o endereço fictícios.');
  const ie = digits(issuer.grid,'issuer-ie','Inscrição estadual',9);
  const from = address(issuer.grid,'issuer');
  const fillBuyer = mountBuyerFill(ui,form,c,'goods',(party,model) => {
    if (model === '65') consumerId.value = party.document;
    else {
      buyerCnpj.value = party.document;
      to.postal.value = party.postal_code;
      to.street.value = party.street;
      to.house.value = party.street_number;
      to.district.value = party.district;
    }
    confirm.checked = false;
    validate();
    return model === '65' ? consumerId : buyerCnpj;
  });
  const buyer = group('Destinatário fictício em Sorriso','Para o modelo 55, informe o CNPJ de teste da empresa, diferente do emitente, em maiúsculas e sem pontuação.','goods-buyer');
  const buyerCnpj = input(buyer.grid,'goods-buyer-cnpj','CNPJ de teste');
  buyerCnpj.pattern = '[0-9A-Z]{12}[0-9]{2}';
  const to = address(buyer.grid,'buyer');
  const anonymous = make(form,'p','goods-anonymous','Modelo 65 · Simulação abaixo de R$ 10.000, sem entrega nem crédito. O primeiro item usa a descrição de teste.','field-help');
  const consumer = group('Consumidor fictício','Em Mato Grosso, a NFC-e a partir de R$ 1.000,00 exige o CPF ou o CNPJ do consumidor (Portaria SEFAZ-MT 177/2021). Abaixo desse valor, informe só se o consumidor pedir.','goods-consumer');
  const consumerId = input(consumer.grid,'goods-consumer-document','CPF ou CNPJ de teste, sem pontuação','text',false);
  consumerId.pattern = '[0-9]{11}|[0-9A-Z]{12}[0-9]{2}';
  consumerId.placeholder = 'Só números no CPF';
  const confirmation = make(form,'label','goods-profile');
  const confirm = make(confirmation,'input','goods-confirm');
  confirm.type = 'checkbox';
  confirm.required = true;
  make(confirmation,'span','','Revisei o perfil salvo e confirmo os dados fictícios e as condições deste cenário. A classificação, o regime e as demais exigências fiscais ainda precisam de conferência.');
  const error = make(form,'p','goods-error','','form-error');
  error.setAttribute('role','alert');
  button(area(form,'state-actions'),'goods-submit','Gerar prévia sem assinatura');

  function validate() {
    dateHelp.textContent = localDateCaption(issued.value);
    const chosen = SCENARIOS.find(row => row.id === scenario.value), dated = scenarioAt(issued.value.slice(0,10));
    issued.min = (chosen ?? SCENARIOS[0]).from + 'T00:00:00';
    issued.max = (chosen ?? SCENARIOS[SCENARIOS.length-1]).until + 'T23:59:59';
    const local = issued.value + (issued.value.length === 16 ? ':00' : '') + '-04:00';
    issued.setCustomValidity(!issued.value ? '' : !dated ? 'Nenhum cenário revisado cobre esta data. O último vai até 28/02/2027. A partir de 01/03/2027, IBS e CBS exigem um novo cenário.' :
      chosen && dated !== chosen ? 'Esta data pertence a outro cenário de teste.' :
      Date.parse(local) > Date.now() ? 'Escolha um horário que não esteja no futuro.' : '');
    series.setCustomValidity(Number(series.value) > 889 ? 'Use uma série de 1 a 889.' : '');
    numeric.setCustomValidity(numeric.value && !validNumericCode(numeric.value,number.value) ?
      'Informe oito dígitos diferentes do número do documento. Evite sequências crescentes ou um único dígito repetido.' : '');
    for (const field of [ie,from.postal,to.postal]) field.setCustomValidity(/^0+$/.test(field.value) ? 'Não use apenas zeros.' : '');
    for (const data of [from,to]) {
      for (const field of [data.street,data.house,data.district]) {
        const min = field === data.house ? 1 : 2;
        field.setCustomValidity(field.value && (field.value.length < min || !line(field.value,60,true)) ?
          'Use de ' + min + ' a 60 caracteres latinos, sem espaços nas extremidades.' : '');
      }
    }
    buyerCnpj.setCustomValidity(buyerCnpj.value && (!cnpj(buyerCnpj.value) || buyerCnpj.value === c.state.goods?.place?.cnpj) ?
      'Confira os dígitos do CNPJ de teste. Ele deve ser diferente do emitente.' : '');
    consumerId.setCustomValidity(consumerId.value && !consumerDocument(consumerId.value,c.state.goods?.place?.cnpj ?? '') ?
      'Confira os dígitos do CPF ou CNPJ de teste. O CNPJ deve ser diferente do emitente.' : '');
  }
  form.oninput = form.onchange = event => {
    if (event.target !== confirm) confirm.checked = false;
    validate();
    c.editPreview('goods');
  };
  form.onsubmit = event => {
    event.preventDefault();
    if (section.hidden || body.hidden || form.hidden || !c.goodsAccess) return;
    void c.prepareGoods({
      confirmed:confirm.checked, scenario:scenario.value, issued_at:issued.value, series:series.value, number:number.value,
      numeric_code:numeric.value, issuer_ie:ie.value, issuer_postal_code:from.postal.value, issuer_street:from.street.value,
      issuer_number:from.house.value, issuer_district:from.district.value, buyer_cnpj:buyerCnpj.value,
      buyer_postal_code:to.postal.value, buyer_street:to.street.value, buyer_number:to.house.value, buyer_district:to.district.value,
      consumer_document:consumerId.value
    });
  };

  const result = make(body,'div','goods-result');
  const outcome = make(result,'h5','goods-outcome','XML 4.00 · SEM VALOR FISCAL');
  outcome.tabIndex = -1;
  const summary = make(result,'p','goods-summary');
  make(result,'p','','Ambiente de teste · Emissão bloqueada. Sem assinatura, reserva ou envio ao fisco. A comparação do SHA-256 verifica somente a integridade dos dados recebidos.','field-help');
  const qr = make(result,'p','goods-qr');
  outcome.setAttribute('aria-describedby',summary.id + ' ' + qr.id);
  const print = mountFiscalPrint(ui,result,'goods');
  make(result,'p','','SHA-256 conferido');
  const sha = make(result,'code','goods-sha');
  const xml = make(result,'pre','goods-xml');
  xml.tabIndex = 0;
  xml.setAttribute('aria-label','XML sem assinatura e sem valor fiscal');
  const close = button(area(body,'state-actions'),'goods-close','Fechar e limpar a prévia',() => {
    c.closePreview('goods');
    open.focus();
  });

  let previousPlace: Preview['place'] = null, previousResult: Preview['result'] = null;
  return function render(state: Fiscal['state']) {
    const current = provider(state);
    const place = current?.place ?? null, value = current?.result ?? null;
    const product = state.product, draft = product?.draft;
    const identified = draft?.model === '55';
    simple.hidden = cash.hidden = !!draft?.document;
    commercial.hidden = !draft?.document;
    close.disabled = false;
    form.hidden = !place;
    buyer.box.hidden = buyer.box.disabled = !identified;
    anonymous.hidden = identified;
    consumer.box.hidden = consumer.box.disabled = identified;
    consumerId.required = !identified && !!draft && consumerRequired(saleAmount(draft));
    if (!current || previousPlace !== place) {
      form.reset();
      validate();
      previousPlace = place;
    }
    fillBuyer(state);
    source.textContent = place && current?.entity && draft && product ?
      (identified ? 'NF-e · 55' : 'NFC-e · 65') + ' · ' + current.entity.name + ' · ' + (place.name || 'Estabelecimento') +
      (draft.document ? ' · Venda ' + draft.document.external_number + ' · ' + money(saleAmount(draft)) :
        ' · ' + product.sku + ' · Revisão ' + product.revision + ' · Venda ' + draft.sale.slice(-8)) : '';
    error.textContent = place && !value && !state.busy ? state.message : '';
    result.hidden = !value;
    qr.hidden = !value || draft?.model !== '65';
    qr.textContent = qr.hidden ? '' : 'QR Code v3 simulado. Os endereços de teste são fictícios e não permitem consulta à SEFAZ.';
    if (value !== previousResult) {
      previousResult = value;
      print(value?.xml ?? null);
      xml.textContent = value?.xml ?? '';
      sha.textContent = value?.sha256 ?? '';
      summary.textContent = value && draft && product ? (draft.document ? 'Venda ' + draft.document.external_number : quantity(draft.quantity,product.unit)) + ' · ' + money(saleAmount(draft)) +
        ' · Simulação de ' + value.day.split('-').reverse().join('/') + ' (MT)' : '';
      if (value) outcome.focus();
    }
  };
}
