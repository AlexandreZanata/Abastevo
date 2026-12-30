import { type Fiscal, UNITS } from './fiscal.js';
import { commercialInput, net, TENDERS, type CommercialInput, type CommercialReview } from './fiscalcommercial.js';
import { companyDay, dayField, dayText } from './companyday.js';
import { money, quantity } from './format.js';
import type { controls } from './privatepanel.js';
import { scaledStock } from './stock.js';

export function orderLines(order: CommercialReview) {
  return order.items.map((i,n) => [
    'Item ' + (n+1) + ' · ' + i.sku + ' · ' + quantity(i.quantity_milli,i.unit),
    ['Bruto ' + money(i.amount_centavos), 'Desconto ' + money(i.discount_centavos),
      'Frete ' + money(i.freight_centavos), 'Líquido ' + money(net(i))].join(' · '),
  ] as const);
}
export function paymentLines(order: CommercialReview) {
  return order.payments.map(p => TENDERS[p.method] + ' · ' + money(p.amount_centavos));
}

// B-BR-FIS-278 and 279. Keep the company's commercial number separate from
// the simulated series and number in the unsigned preview.
export function mountCommercial(ui:ReturnType<typeof controls>, host:HTMLElement, browser:Window, c:Fiscal) {
  const {make,area,input,select,form,button} = ui;
  const section = make(host,'details','commercial');
  make(section,'summary','','Venda com produtos e pagamentos');
  const box = form(section,'commercial-form');
  make(box,'p','','Somente dados fictícios. A venda gera um rascunho e uma conta com as baixas informadas. Nenhum dinheiro será movimentado e nenhuma nota será emitida.','field-help');
  const head = area(box,'field-grid');
  const number = input(head,'commercial-number','Número comercial de teste');
  number.pattern = '[1-9][0-9]{0,8}';
  number.inputMode = 'numeric';
  number.placeholder = '1 a 9 dígitos';
  const model = select(head,'commercial-model','Modelo do rascunho',{'55':'NF-e · 55','65':'NFC-e · 65'});
  const day = input(head,'commercial-day','Dia da venda (opcional)','date',false);
  const calendar = dayField(day,() => companyDay(c.state.authority?.timeZone),() => ({first:'2000-01-01',early:'Confira a data da venda.'}));
  make(box,'p','','Use um número diferente para cada venda no estabelecimento. Em branco, a data é a de hoje na empresa.','field-help');
  function decimal(parent:HTMLElement, key:string, label:string, required=true) {
    const field = input(parent,'commercial-' + key,label,'text',required);
    field.inputMode = 'decimal';
    return field;
  }
  let serial = 0;
  function repeat<T>(label:string, key:string, limit:number, build:(grid:HTMLElement,index:number)=>()=>T) {
    const host = area(box);
    type Row = {group:HTMLFieldSetElement; legend:HTMLLegendElement; remove:HTMLButtonElement; read:()=>T};
    const rows:Row[] = [];
    function refresh() {
      rows.forEach(({legend,remove},index) => {
        legend.textContent = label + ' ' + (index+1);
        remove.setAttribute('aria-label','Remover ' + legend.textContent);
        remove.hidden = rows.length === 1;
      });
      add.hidden = rows.length >= limit;
    }
    function append(focus = true) {
      if (rows.length >= limit) return;
      const group = make(host,'fieldset');
      const legend = make(group,'legend');
      const grid = area(group,'field-grid');
      const read = build(grid, ++serial);
      const remove = button(group,'','Remover',() => {
        const index = rows.findIndex(row => row.group === group);
        if (index < 0 || rows.length <= 1) return;
        rows.splice(index,1);
        group.remove();
        refresh();
        update();
        add.focus();
      });
      rows.push({group,legend,read,remove});
      refresh();
      if (focus) {
        grid.querySelector<HTMLElement>('input, select')?.focus();
        update();
      }
    }
    const add = button(box,'commercial-add-' + key,'Adicionar ' + label.toLowerCase(),() => append());
    return {
      reset() { rows.length = 0; host.replaceChildren(); append(false); },
      values:() => rows.map(row => row.read()),
    };
  }
  make(box,'h3','','Produtos');
  make(box,'p','','Inclua até 20 itens. Informe o valor bruto de cada linha antes do desconto e do frete. Use vírgula para separar os decimais.','field-help');
  const items = repeat('Produto','item',20,(grid,n) => {
    const sku = input(grid,'commercial-sku-' + n,'Código do produto (SKU)');
    sku.pattern = '[A-Z0-9][A-Z0-9_.\\-]{0,39}';
    const unit = select(grid,'commercial-unit-' + n,'Unidade',UNITS);
    const units = decimal(grid,'quantity-' + n,'Quantidade');
    const amount = decimal(grid,'gross-' + n,'Valor bruto (R$)');
    return () => ({sku:sku.value,unit:unit.value,quantity:units.value,amount:amount.value});
  });
  const adjustments = area(box,'field-grid');
  const discount = decimal(adjustments,'discount','Desconto total (R$)',false);
  const freight = decimal(adjustments,'freight','Frete total (R$)',false);
  make(box,'p','','O desconto e o frete são divididos entre os produtos. O modelo 65 não aceita frete.','field-help');
  make(box,'h3','','Pagamentos já recebidos');
  make(box,'p','','Use até quatro pagamentos que somem o total da venda. Não informe dados de cartão.','field-help');
  const paid = repeat('Pagamento','payment',4,(grid,n) => {
    const method = select(grid,'commercial-method-' + n,'Meio de pagamento',TENDERS);
    const amount = decimal(grid,'paid-' + n,'Valor recebido (R$)');
    return () => ({method:method.value,amount:amount.value});
  });
  const summary = make(box,'p','commercial-summary');
  summary.setAttribute('role','status');
  const detail = make(box,'ol','commercial-shares','','record-list');
  const error = make(box,'p','commercial-error','','form-error');
  error.setAttribute('role','alert');
  button(area(box,'state-actions'),'commercial-post','Registrar venda e pagamentos');
  function values(): CommercialInput {
    return {model:model.value,number:number.value,occurred:day.value,discount:discount.value,freight:freight.value,
      items:items.values(),payments:paid.values()};
  }
  function update() {
    const data = values();
    error.textContent = '';
    summary.textContent = '';
    detail.replaceChildren();
    const cents = (v:string) => v.trim() ? scaledStock(v,2) : 0;
    try {
      const gross = data.items.reduce((sum,row) => sum + cents(row.amount),0);
      const paid = data.payments.reduce((sum,row) => sum + cents(row.amount),0);
      const total = gross - cents(data.discount) + cents(data.freight);
      summary.textContent = ['Produtos ' + money(gross), 'Total ' + money(total), 'Pagamentos ' + money(paid),
        total !== paid && 'Diferença ' + money(total-paid)].filter(Boolean).join(' · ');
      const {review} = commercialInput(data);
      for (const [title,details] of orderLines(review)) {
        const row = make(detail,'li');
        make(row,'strong','',title);
        make(row,'p','',details);
      }
      return review;
    } catch { return null; }
  }
  box.oninput = box.onchange = () => { update(); };
  box.onsubmit = event => {
    event.preventDefault();
    if (section.hidden || !c.writable) return;
    if (!update()) {
      error.textContent = 'Confira as quantidades, os descontos e o frete. Cada produto precisa ter valor líquido positivo e os pagamentos devem somar o total da venda.';
      return;
    }
    void c.commercial(values(),browser.crypto.randomUUID(),order => browser.confirm([
      c.place, 'Venda ' + order.external_number + ' · Modelo ' + order.model + ' · ' + (day.value ? dayText(day.value) : 'Hoje'),
      ...orderLines(order).map(line => line.join(' · ')), ...paymentLines(order), 'Total ' + money(order.total_centavos),
      'Registrar a venda, as baixas e o rascunho sem valor fiscal? Nenhum pagamento será cobrado.',
    ].join('\n')));
  };
  let previous: Fiscal['state']['view'] | undefined;
  return function render(state:Fiscal['state']) {
    section.hidden = !c.commercialAccess;
    if (previous !== state.view || !state.authority) {
      previous = state.view;
      box.reset();
      calendar.offer('');
      section.open = false;
      items.reset();
      paid.reset();
      update();
    }
  };
}
