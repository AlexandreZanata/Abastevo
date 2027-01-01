import type { Fiscal } from './fiscal.js';
import { type CashEvent, type CashPage, type CashHistory, type Position, DIRECTIONS } from './fiscalcash.js';
import { type AllocationLine, type SettlementInput, METHODS, REASONS, bankAmount, payable, reasonFor } from './fiscalsettlement.js';
import { companyDay, dayField, dayText } from './companyday.js';
import { money } from './format.js';
import type { controls } from './privatepanel.js';
import { scaledStock } from './stock.js';

type UI = ReturnType<typeof controls>;
type Describe = (item:Position)=>string;
export function breakdown(value:CashEvent['components']) {
  if (!value) return '';
  if (value.reason) return [REASONS[value.reason],'Principal ' + money(value.principal),'Sem movimento de caixa'].join(' · ');
  return ['Principal ' + money(value.principal),'Juros ' + money(value.interest),'Desconto ' + money(value.discount),
    'Tarifa ' + money(value.fee)].join(' · ');
}

function calendar(ui:UI, host:HTMLElement, key:string, c:Fiscal) {
  const field = ui.input(host,key,'Data do registro (opcional)','date',false);
  dayField(field, () => companyDay(c.state.authority?.timeZone), () => ({ first:'2000-01-01', early:'Confira a data.' }));
  return field;
}

export function mountAllocation(ui:UI, host:HTMLDetailsElement, browser:Window, c:Fiscal, describe:Describe) {
  const {make,area,input,button,select,form} = ui;
  const section = make(host,'details','allocation');
  make(section,'summary','','Registrar transação com juros, desconto ou tarifa');
  const box = form(section,'allocation-form');
  make(box,'p','','Distribua uma transação fictícia entre até 20 contas desta página com o mesmo sentido. Informe o valor do extrato e a parte da dívida que será baixada em cada conta.','field-help');
  const grid = area(box,'field-grid');
  const direction = select(grid,'allocation-direction','Sentido',{'':'Selecione o sentido',...DIRECTIONS});
  const method = select(grid,'allocation-method','Meio de pagamento',{'':'Selecione o meio',...METHODS});
  const ref = input(grid,'allocation-reference','Referência fictícia');
  ref.minLength = 6;
  ref.maxLength = 64;
  ref.pattern = '[A-Z0-9][A-Z0-9_\\-]{5,63}';
  ref.autocomplete = 'off';
  ref.spellcheck = false;
  const date = calendar(ui,grid,'allocation-day',c);
  function decimal(host:HTMLElement, id:string, label:string, required=false) {
    const field = input(host,'allocation-' + id,label + ' (R$)','text',required);
    field.inputMode = 'decimal';
    return field;
  }
  const amount = decimal(grid,'bank','Valor no extrato',true);
  const hint = make(box,'p','allocation-privacy','Use um código fictício de 6 a 64 caracteres. Comece com letra maiúscula ou número. Use A a Z, números, traço ou sublinhado. Não informe dados bancários. Em branco, a data é a de hoje na empresa.','field-help');
  ref.setAttribute('aria-describedby',hint.id);
  const formula = make(box,'p');
  const accounts = area(box);
  const summary = make(box,'p','allocation-summary');
  summary.setAttribute('role','status');
  const error = make(box,'p','allocation-error','','form-error');
  error.setAttribute('role','alert');
  const actions = area(box,'state-actions');
  button(actions,'allocation-submit','Registrar transação');
  button(actions,'allocation-cancel','Cancelar e limpar',() => { section.open = false; reset(); });
  type Row = {checked:HTMLInputElement; value:()=>AllocationLine; update:()=>number};
  let rows:Row[] = [], current:CashPage|null = null;

  function offer(item:Position,index:number) {
    const group = make(accounts,'fieldset');
    const legend = make(group,'legend');
    const label = make(legend,'label','','','check-label');
    const checked = make(label,'input','allocation-pick-' + index);
    checked.type = 'checkbox';
    make(label,'span','',describe(item) + ' · saldo ' + money(item.balance));
    make(group,'p','','Conta ' + item.id + ' · revisão ' + item.revision,'field-help');
    const fields = area(group,'field-grid');
    fields.hidden = true;
    const principal = decimal(fields,'principal-' + index,'Principal');
    const interest = decimal(fields,'interest-' + index,'Juros');
    const discount = decimal(fields,'discount-' + index,'Desconto');
    const fee = decimal(fields,'fee-' + index,'Tarifa');
    const detail = make(group,'p');
    const value = () => ({id:item.id,principal:principal.value,interest:interest.value,discount:discount.value,fee:fee.value});
    checked.onchange = () => {
      if (checked.checked && rows.filter(r=>r.checked.checked).length > 20) {
        checked.checked = false;
        error.textContent = 'Escolha até 20 contas.';
        return;
      }
      fields.hidden = !checked.checked;
      principal.required = checked.checked;
      if (checked.checked) principal.focus();
      else for (const field of [principal,interest,discount,fee]) field.value = '';
      update();
    };
    function recalculate() {
      detail.textContent = '';
      if (!checked.checked) return 0;
      const cents = (field:HTMLInputElement) => field.value.trim() ? scaledStock(field.value,2) : 0;
      try {
        const parts = {principal:cents(principal),interest:cents(interest),discount:cents(discount),fee:cents(fee)};
        const bank = bankAmount(item.direction,parts);
        if (bank && parts.principal <= item.balance) {
          detail.textContent = 'Parte no extrato ' + money(bank) + ' · Saldo restante ' + money(item.balance - parts.principal);
          return bank;
        }
      } catch { /* Show no imported or typed value in an error. */ }
      detail.textContent = 'Confira o principal, os juros, o desconto e a tarifa.';
      return 0;
    }
    rows.push({checked,value,update:recalculate});
  }
  function update() {
    error.textContent = '';
    const total = rows.reduce((sum,row)=>sum + row.update(),0);
    summary.textContent = 'Soma das partes ' + money(total);
    try { if (amount.value) summary.textContent += ' · Diferença para o extrato ' + money(scaledStock(amount.value,2)-total); }
    catch { error.textContent = 'Confira o valor do extrato.'; }
  }
  function populate() {
    accounts.replaceChildren();
    rows = [];
    const dir = direction.value;
    formula.textContent = !dir ? '' : 'Some os juros ao principal e subtraia o desconto. ' +
      (dir === 'IN' ? 'Na entrada, subtraia a tarifa.' : 'Na saída, some a tarifa.') + ' Um ajuste em branco vale zero.';
    if (current && dir) {
      for (const item of current.items) if (item.direction === dir && payable(item)) offer(item,rows.length+1);
      if (!rows.length) make(accounts,'p','','Nenhuma conta em aberto neste sentido e nesta página.');
    }
    update();
  }
  function reset() { box.reset(); populate(); }
  direction.onchange = populate;
  box.oninput = () => update();
  section.ontoggle = () => { if (!section.open) reset(); };
  host.addEventListener('toggle',() => { if (!host.open) section.open = false; });
  box.onsubmit = event => {
    event.preventDefault();
    if (section.hidden || !section.open || !current || current !== c.state.cash) return;
    const lines = rows.filter(r=>r.checked.checked).map(row=>row.value());
    const data:SettlementInput = {kind:'ALLOCATE',direction:direction.value,method:method.value,reference:ref.value,
      occurred:date.value,amount:amount.value,lines};
    error.textContent = 'Escolha contas com saldo e confira se a soma das partes é igual ao valor do extrato.';
    void c.settle(data,browser.crypto.randomUUID(),command => {
      error.textContent = '';
      if (command.kind !== 'ALLOCATE') return false;
      const details = command.allocations.map(a => {
        const parts = {principal:a.principal_centavos,interest:a.interest_centavos,discount:a.discount_centavos,fee:a.fee_centavos};
        return [a.entry_id,'revisão ' + a.revision,breakdown(parts),'Extrato ' + money(bankAmount(command.direction,parts))].join(' · ');
      });
      const accepted = browser.confirm([c.place,direction.selectedOptions[0].text + ' · ' + METHODS[command.method] + ' · ' +
        money(command.amount_centavos) + ' · ' + (date.value ? dayText(date.value) : 'Hoje'),...details,
        'Registrar todas as baixas? Nenhum dinheiro será movimentado.'].join('\n'));
      if (accepted) ref.value = '';
      return accepted;
    });
  };
  return function render(state:Fiscal['state']) {
    const allowed = state.view?.write && c.cashAccess && !state.range && !state.history && !state.comparison;
    const page = allowed && state.cash?.items.some(payable) ? state.cash : null;
    section.hidden = !page;
    if (page !== current) { current = page; section.open = false; reset(); }
  };
}

export function mountWriteOff(ui:UI, host:HTMLElement, browser:Window, c:Fiscal, describe:Describe) {
  const {make,select,button,form,options} = ui;
  const section = make(host,'details','write-off');
  make(section,'summary','','Baixar saldo sem movimentar o caixa');
  const box = form(section,'write-off-form');
  const reason = select(box,'write-off-reason','Motivo da baixa',{});
  const date = calendar(ui,box,'write-off-day',c);
  const details = make(box,'p');
  button(box,'write-off-submit','Confirmar baixa sem pagamento');
  let current:CashHistory|null = null;
  box.onsubmit = event => {
    event.preventDefault();
    if (!current || current !== c.state.history || section.hidden || !section.open) return;
    const item = current.item;
    void c.settle({kind:'WRITE_OFF',reason:reason.value,occurred:date.value},browser.crypto.randomUUID(),command =>
      command.kind === 'WRITE_OFF' && browser.confirm([c.place,describe(item),item.id + ' · revisão ' + item.revision,
        REASONS[command.write_off_reason] + ' · ' + money(item.balance) + ' · ' + (date.value ? dayText(date.value) : 'Hoje'),
        'Encerrar o saldo inteiro sem pagamento? Nenhum dinheiro será movimentado.'].join('\n')));
  };
  return function render(state:Fiscal['state']) {
    const item = state.history?.item;
    section.hidden = !state.view?.write || !c.cashAccess || !!state.range || !item || !payable(item);
    if (state.history === current) return;
    current = state.history;
    box.reset();
    section.open = false;
    details.textContent = '';
    reason.replaceChildren();
    if (!item || section.hidden) return;
    const code = reasonFor(item.direction);
    options(reason,{'':'Selecione o motivo',[code]:REASONS[code]});
    details.textContent = 'O saldo inteiro de ' + money(item.balance) + ' será registrado como ' +
      (item.direction === 'IN' ? 'despesa' : 'receita') + ' financeira. Não haverá movimentação de caixa nem conferência no extrato. Em branco, a data é a de hoje na empresa.';
  };
}
