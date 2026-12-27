import {ApiError} from './api.js';
import {dateTime, money, quantity, product} from './format.js';
import { isDataMode, isUuid, may, record } from './model.js';
import { KIND, supplierLabel, type SupplierName } from './suppliers.js';
import type {IntelligenceSource, IntelligenceState, StockTankItem} from './intelligence.js';

const actions = { RECEIPT:'Receber combustível', DISPENSE:'Abastecer veículo ou máquina', TRANSFER:'Transferir entre tanques',
  RECONCILE:'Conferir medição', ADJUST:'Registrar ajuste' };
const kinds = { RECEIPT:'Entrada', DISPENSE:'Abastecimento', TRANSFER_IN:'Transferência recebida', TRANSFER_OUT:'Transferência enviada', ADJUSTMENT:'Ajuste' };
const states = { OPEN:'Em aberto', EXPLAINED:'Justificada', ADJUSTED:'Ajustada' };
const units: Record<string,string> = {L:'L', M3:'m³', KWH:'kWh'};
type Row = Record<string, unknown>;
function ensure(value: unknown): asserts value { if (!value) throw new ApiError('unavailable'); }
function valid(value: unknown): asserts value { if (!value) throw new ApiError('invalid'); }

export function scaledStock(text:string, precision:2|3, signed = false):number {
  const match = /^(-?)([0-9]{1,13})(?:[.,]([0-9]+))?$/.exec(text.trim());
  valid(match && (signed || !match[1]) && (match[3]?.length ?? 0) <= precision);
  const integer = Number(match[1]+match[2]+(match[3] ?? '').padEnd(precision,'0'));
  valid(Number.isSafeInteger(integer) && Math.abs(integer) <= (precision === 2 ? 1_000_000_000_000 : 1_000_000_000));
  return integer;
}

export function stockTanks(res:Row):StockTankItem[] {
  ensure(isDataMode(res.data_mode) && Array.isArray(res.tanks));
  const seen = new Set<string>();
  return res.tanks.map(value => {
    const r = record(value);
    ensure(isUuid(r.id) && !seen.has(r.id) && typeof r.name === 'string' && r.name.trim() &&
      typeof r.unit === 'string' && Object.hasOwn(units,r.unit) && typeof r.product === 'string' && r.product &&
      [r.quantity_milli,r.value_centavos].every(Number.isSafeInteger) && typeof r.allow_negative === 'boolean' &&
      (r.state === 'ACTIVE' || r.state === 'ARCHIVED'));
    seen.add(r.id);
    return {id:r.id, name:r.name, state:r.state, product:r.product, unit:r.unit, quantityMilli:Number(r.quantity_milli),
      valueCentavos:Number(r.value_centavos), allowNegative:r.allow_negative};
  });
}

interface StockInput {kind:string; volume:string; amount:string; reason:string; fill:string; asset:string; destination:string; adjust:boolean; supplier?:string}
const compatible = (from:StockTankItem, to:StockTankItem) =>
  to.id !== from.id && to.state === 'ACTIVE' && to.unit === from.unit && to.product === from.product;
export function movement(tank:StockTankItem, input:StockInput, tanks:StockTankItem[], assets:string[], operationId:string, suppliers:SupplierName[] = []):Row {
  const {kind, asset, destination, fill, adjust} = input;
  const reason = input.reason.trim();
  valid(tank.state === 'ACTIVE' && isUuid(tank.id) && isUuid(operationId) && Object.hasOwn(actions,kind) && reason.length <= 500);
  const value = scaledStock(input.volume,3,kind === 'ADJUST');
  const base = {schema_version:1, operation_id:operationId, tank_id:tank.id, product:tank.product, unit:tank.unit, kind};
  if (kind === 'RECONCILE') {
    valid(!adjust || reason);
    return {...base, measured_milli:value, apply_adjustment:adjust, reason};
  }
  if (kind === 'ADJUST') {
    valid(value && reason);
    return {...base, delta_milli:value, reason};
  }
  valid(value > 0);
  const cmd = {...base, quantity_milli:value};
  if (kind === 'RECEIPT') {
    valid(!input.supplier || suppliers.some(v=>v.id === input.supplier && !v.archived));
    return {...cmd,amount_centavos:scaledStock(input.amount,2),...(input.supplier && {supplier_id:input.supplier})};
  }
  if (kind === 'TRANSFER') {
    valid(isUuid(destination) && tanks.some(t=>t.id === destination && compatible(tank,t)));
    return {...cmd,counterpart_tank_id:destination};
  }
  valid(isUuid(asset) && assets.includes(asset) && ['FULL','PARTIAL','UNKNOWN'].includes(fill));
  return {...cmd,asset_id:asset,fill};
}

function eventTime(value:unknown) {
  ensure(typeof value === 'string' && Number.isFinite(Date.parse(value)));
  return dateTime(value);
}
function entry(row:Row, id:unknown, code:unknown, unit:unknown, suppliers:SupplierName[] = []):string {
  ensure(isUuid(row.id) && row.tank_id === id && row.unit === unit && typeof unit === 'string' && row.product === code &&
    typeof row.kind === 'string' && Object.hasOwn(kinds,row.kind) && (row.supplier_id === undefined || isUuid(row.supplier_id)) &&
    [row.delta_quantity_milli,row.amount_centavos,row.pool_quantity_after_milli,row.pool_value_after_centavos].every(Number.isSafeInteger));
  return [eventTime(row.occurred_at), kinds[row.kind as keyof typeof kinds], quantity(row.delta_quantity_milli,unit),
    money(row.amount_centavos),'Saldo '+quantity(row.pool_quantity_after_milli,unit),
    ...(isUuid(row.supplier_id) ? [supplierLabel(suppliers,row.supplier_id)] : [])].join(' · ');
}
function measurement(row:Row,id:unknown,unit:string):string {
  ensure(isUuid(row.id) && row.tank_id === id && typeof row.state === 'string' && Object.hasOwn(states,row.state) &&
    [row.measured_milli,row.variance_milli,row.recorded_milli].every(Number.isSafeInteger) &&
    Number(row.measured_milli)-Number(row.recorded_milli) === row.variance_milli);
  return [eventTime(row.measured_at),states[row.state as keyof typeof states],'Medição '+quantity(row.measured_milli,unit),
    'Diferença '+quantity(row.variance_milli,unit)].join(' · ');
}
export function stockHistory(tank:StockTankItem, raw:Row, suppliers:SupplierName[] = []):string[] {
  ensure(isDataMode(raw.data_mode));
  // The Go reader serializes a nil slice as null. A missing field is not an empty list.
  const read = (value:unknown, limit:number, line:(r:Row)=>string) => {
    if (value === null) return [];
    ensure(Array.isArray(value) && value.length <= limit);
    const ids = new Set<unknown>();
    return value.map(v => {
      const row = record(v);
      ensure(!ids.has(row.id));
      ids.add(row.id);
      return line(row);
    });
  };
  return [...read(raw.movements,200,r=>entry(r,tank.id,tank.product,tank.unit,suppliers)),
    ...read(raw.reconciliations,100,r=>measurement(r,tank.id,tank.unit))];
}
export function verifiedStockResult(command:Row, raw:Row):void {
  const result = record(raw.result);
  ensure(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean');
  if (command.kind === 'TRANSFER') {
    ensure([result.transfer_centavos,result.source_after_milli,result.destination_after_milli].every(Number.isSafeInteger));
  } else if (command.kind === 'ADJUST') {
    ensure([result.after_quantity_milli,result.after_value_centavos].every(Number.isSafeInteger));
  } else if (command.kind === 'RECONCILE') {
    const row = record(result.reconciliation);
    measurement(row,command.tank_id,String(command.unit));
    ensure(row.measured_milli === command.measured_milli);
  } else {
    const row = record(result.movement);
    entry(row,command.tank_id,command.product,command.unit);
    ensure(row.kind === command.kind);
    if (row.kind === 'RECEIPT') {
      ensure(row.delta_quantity_milli === command.quantity_milli && row.amount_centavos === command.amount_centavos &&
        row.recognized_expense_centavos === 0);
    } else {
      ensure(row.delta_quantity_milli === -Number(command.quantity_milli) && row.asset_id === command.asset_id &&
        isUuid(row.fueling_id) && isUuid(row.expense_id) && row.recognized_expense_centavos === row.amount_centavos);
    }
  }
}

// What a refused movement says. A closed month needs another person, not another try.
export function stockRefusal(error:unknown):string {
  switch (error instanceof ApiError && error.code) {
    case 'STOCK_INSUFFICIENT': return 'Saldo insuficiente. Consulte o histórico antes de tentar novamente.';
    case 'PERIOD_LOCKED': return 'O período financeiro está fechado. Consulte o responsável financeiro.';
  }
  return 'Não foi possível confirmar a operação. Confira os dados e tente novamente.';
}

// A browser losing a write response can only repeat that exact operation.
// The command and every choice are discarded when the active company changes.
export function mountStock(doc:Document, browser:Window, api:IntelligenceSource,
  reload:(message:string)=>Promise<void>, lost?:(message:string)=>void) {
  const parent = doc.getElementById('intel-stock-section')!;
  const add = <K extends keyof HTMLElementTagNameMap>(host:HTMLElement, tag:K, text='') => {
    const node = doc.createElement(tag);
    node.textContent = text;
    host.append(node);
    return node;
  };
  const root = add(parent,'details');
  root.id = 'stock-entry';
  root.hidden = true;
  add(root,'summary','Movimentar estoque e consultar histórico');
  const form = add(root,'form');
  form.autocomplete = 'off';
  const fields = add(form,'fieldset');
  add(fields,'legend','Movimentação de estoque');
  const grid = add(fields,'div');
  grid.className = 'field-grid';
  const button = (host:HTMLElement, id:string, text:string) => {
    const b = add(host,'button',text);
    b.id = 'stock-'+id;
    b.type = 'button';
    b.className = 'button-quiet';
    return b;
  };
  const field = <K extends 'select'|'input'>(tag:K, id:string, title:string) => {
    const box = add(grid,'div');
    const label = add(box,'label',title);
    const input = add(box,tag);
    label.htmlFor = input.id = 'stock-'+id;
    return {box,label,input};
  };
  const option = (select:HTMLSelectElement,value:string,label:string) => { add(select,'option',label).value = value; };
  const tank = field('select','tank','Tanque de origem');
  const kind = field('select','kind','Operação');
  for (const [id,title] of Object.entries(actions)) option(kind.input,id,title);
  const volume = field('input','volume','Quantidade');
  const total = field('input','amount','Valor total pago (R$)');
  volume.input.inputMode = total.input.inputMode = 'decimal';
  const supplier = field('select','supplier','Fornecedor (opcional)');
  const names = button(supplier.box,'suppliers','Carregar fornecedores');
  const asset = field('select','asset','Veículo ou máquina');
  const more = button(asset.box,'more','Mais veículos');
  const fill = field('select','fill','Nível após abastecer');
  for (const [code,title] of Object.entries({UNKNOWN:'Não informado',PARTIAL:'Parcial',FULL:'Cheio'})) option(fill.input,code,title);
  const destination = field('select','destination','Tanque de destino');
  const reason = field('input','reason','Motivo');
  reason.input.maxLength = 500;
  const adjust = field('input','apply','Ajustar o saldo conforme a medição');
  adjust.input.type = 'checkbox';
  const help = add(fields,'p');
  help.className = 'field-help';
  const save = button(fields,'save','Registrar movimentação');
  save.type = 'submit';
  save.className = 'button-primary';
  const status = add(root,'p');
  status.id = 'stock-status';
  status.setAttribute('role','status');
  const retry = button(root,'retry','Reenviar a mesma operação');
  retry.hidden = true;
  const history = button(root,'history','Consultar histórico do tanque');
  const list = add(root,'ul');
  list.id = 'stock-ledger';
  list.className = 'record-list';

  let scope = new AbortController(), company = '', companyName = '', tanks:StockTankItem[] = [];
  let suppliers:SupplierName[] = [], assets:string[] = [], cursor = '', allowed = false, pending:Row|undefined;
  let working = false, loading = false;
  const selected = () => tanks.find(t=>t.id === tank.input.value);
  function lock() {
    fields.disabled = working || loading || !!pending;
    history.disabled = working || loading || !selected();
    more.hidden = !cursor && !!assets.length;
    more.textContent = assets.length ? 'Mais veículos' : 'Carregar veículos';
    retry.hidden = !pending || working;
    retry.disabled = loading;
  }
  function clear() {
    scope.abort();
    scope = new AbortController();
    company = companyName = cursor = '';
    tanks = []; assets = []; suppliers = []; working = loading = false; pending = undefined;
    root.hidden = true; root.open = false;
    form.reset();
    for (const node of [tank.input,supplier.input,asset.input,destination.input,list,status,help]) node.replaceChildren();
    lock();
  }
  function describe() {
    const t = selected(), k = kind.input.value;
    total.box.hidden = k !== 'RECEIPT';
    supplier.box.hidden = k !== 'RECEIPT' || !allowed;
    asset.box.hidden = fill.box.hidden = k !== 'DISPENSE';
    destination.box.hidden = k !== 'TRANSFER';
    reason.box.hidden = k !== 'RECONCILE' && k !== 'ADJUST';
    adjust.box.hidden = k !== 'RECONCILE';
    volume.label.textContent = (k === 'RECONCILE' ? 'Quantidade medida' : k === 'ADJUST' ? 'Variação com sinal' : 'Quantidade')+
      (t ? ' ('+units[t.unit]+')' : '');
    const prior = destination.input.value;
    destination.input.replaceChildren();
    option(destination.input,'','Selecione um tanque compatível');
    if (t) for (const candidate of tanks.filter(v=>compatible(t,v))) option(destination.input,candidate.id,candidate.name);
    if (t && tanks.some(v=>v.id === prior && compatible(t,v))) destination.input.value = prior;
    help.textContent = !t ? 'Escolha um tanque para consultar seu saldo.' :
      'Saldo de '+quantity(t.quantityMilli,t.unit)+' · '+money(t.valueCentavos)+'. '+({
        RECEIPT:'A compra aumenta o estoque. O custo é reconhecido na retirada.',
        DISPENSE:'O servidor calcula o custo pelo valor médio e registra o abastecimento.',
        TRANSFER:'O destino precisa usar o mesmo produto e unidade.',
        ADJUST:'Para reduzir o saldo, use uma quantidade negativa. Informe o motivo.',
        RECONCILE:'A medição só altera o saldo se você marcar a opção de ajuste e informar o motivo.',
      }[k] ?? '');
    save.hidden = !t || t.state !== 'ACTIVE';
    lock();
  }
  function render(state:IntelligenceState) {
    const auth = state.authority;
    if (!auth || !auth.permissions?.includes('stock.movement.record') || !auth.permissions.includes('stock.tank.manage')) {
      clear(); return;
    }
    if (auth.organization.id !== company) clear();
    company = auth.organization.id;
    companyName = auth.organization.name;
    loading = state.phase === 'loading';
    allowed = may(auth, 'fleet.asset.read');
    kind.input.querySelector<HTMLOptionElement>('[value="DISPENSE"]')!.disabled = !allowed;
    if (state.failed.includes('tanks') || !state.loaded.includes('tanks')) {
      if (!pending) { clear(); return; }
      loading = true;
    }
    const prior = tank.input.value;
    tanks = state.tanks;
    tank.input.replaceChildren();
    option(tank.input,'','Selecione um tanque');
    for (const t of tanks) option(tank.input,t.id,t.name+' · '+product(t.product)+(t.state === 'ARCHIVED' ? ' · Arquivado' : ''));
    if (tanks.some(t=>t.id === prior)) tank.input.value = prior;
    else list.replaceChildren();
    root.hidden = !tanks.length && !pending;
    describe();
  }

  async function run(work:(signal:AbortSignal)=>Promise<void>) {
    if (!company || working || loading) return;
    const signal = scope.signal;
    working = true; lock();
    status.textContent = 'Aguardando confirmação do servidor…';
    try { await work(signal); }
    catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && (e.kind === 'fresh' || e.kind === 'unauthenticated')) {
        clear(); lost?.('Entre novamente para consultar o estoque.'); return;
      }
      if (e instanceof ApiError && ['denied','invalid','conflict','limited'].includes(e.kind)) pending = undefined;
      if (pending) {
        status.textContent = 'Resultado não confirmado. Reenvie a mesma operação para evitar duplicidade.';
      } else if (e instanceof ApiError && e.kind === 'denied') {
        clear(); await reload('Acesso ao estoque atualizado.');
      } else {
        status.textContent = stockRefusal(e);
      }
    } finally {
      if (!signal.aborted) { working = false; lock(); }
    }
  }
  more.onclick = () => void run(async signal => {
    if (!allowed) return;
    const page = await api.targets(company,'ASSET',cursor,signal,true);
    if (signal.aborted) return;
    if (!assets.length) { asset.input.replaceChildren(); option(asset.input,'','Selecione um veículo ou máquina'); }
    for (const item of page.items) {
      if (!assets.includes(item.id)) { option(asset.input,item.id,item.name); assets.push(item.id); }
    }
    cursor = page.nextCursor;
    status.textContent = assets.length ? 'Veículos e máquinas atualizados.' : 'Nenhum veículo ou máquina disponível.';
  });
  async function loadSuppliers(signal:AbortSignal) {
    const found = await api.suppliers(company,signal);
    if (signal.aborted) return;
    const prior = supplier.input.value;
    suppliers = found;
    supplier.input.replaceChildren();
    option(supplier.input,'','Não informado');
    // Stations first: they are who usually delivers fuel.
    const offered = found.filter(v=>!v.archived), first = offered.filter(v=>v.kinds.includes('STATION'));
    for (const v of [...first,...offered.filter(v=>!first.includes(v))]) option(supplier.input,v.id,v.name+' · '+v.kinds.map(k=>KIND[k]).join(', '));
    supplier.input.value = offered.some(v=>v.id === prior) ? prior : '';
  }
  names.onclick = () => void run(async signal => {
    if (!allowed) return;
    await loadSuppliers(signal);
    if (!signal.aborted) status.textContent = suppliers.some(v=>!v.archived) ? 'Fornecedores atualizados.' : 'Nenhum fornecedor cadastrado.';
  });
  history.onclick = () => void run(async signal => {
    const t = selected();
    if (!t) return;
    list.replaceChildren();
    const raw = await api.movements(company,t.id,signal);
    // The name is only help: the ledger stays readable without it.
    if (allowed && !suppliers.length && Array.isArray(raw.movements) && raw.movements.some(v=>record(v).supplier_id)) {
      try { await loadSuppliers(signal); } catch (e) { if (signal.aborted || e instanceof ApiError && (e.kind === 'fresh' || e.kind === 'unauthenticated')) throw e; }
    }
    if (signal.aborted) return;
    const lines = stockHistory(t,raw,suppliers);
    if (signal.aborted) return;
    for (const line of lines) add(list,'li',line);
    status.textContent = lines.length ? 'Até 200 movimentos e 100 medições recentes.' : 'Sem movimentações ou medições neste tanque.';
  });
  function submit() {
    void run(async signal => {
      const command = pending;
      if (!command) return;
      const result = await api.recordMovement(company,command,signal);
      if (signal.aborted) return;
      verifiedStockResult(command,result);
      pending = undefined;
      list.replaceChildren();
      volume.input.value = total.input.value = reason.input.value = '';
      adjust.input.checked = false;
      status.textContent = 'Movimentação confirmada. Consulte o histórico para conferir o saldo.';
      await reload('Estoque atualizado.');
    });
  }
  retry.onclick = submit;
  form.onsubmit = event => {
    event.preventDefault();
    const t = selected();
    if (working || loading || pending || !t) return;
    try {
      const cmd = movement(t,{kind:kind.input.value, volume:volume.input.value, amount:total.input.value, reason:reason.input.value,
        fill:fill.input.value, asset:asset.input.value,destination:destination.input.value,adjust:adjust.input.checked,
        supplier:supplier.input.value},tanks,assets,browser.crypto.randomUUID(),suppliers);
      const review = [companyName, actions[kind.input.value as keyof typeof actions], t.name,
        quantity(cmd.quantity_milli ?? cmd.measured_milli ?? cmd.delta_milli,t.unit)];
      if (cmd.kind === 'RECEIPT') review.push(money(cmd.amount_centavos));
      if (cmd.kind === 'TRANSFER') review.push('Destino: '+destination.input.selectedOptions[0]!.text);
      if (cmd.kind === 'DISPENSE') review.push(asset.input.selectedOptions[0]!.text);
      if (cmd.kind === 'RECONCILE' && cmd.apply_adjustment) review.push('Ajustar saldo');
      if (!browser.confirm(review.join(' · ')+'\nConfirmar movimentação?')) return;
      pending = cmd;
      submit();
    } catch {
      status.textContent = 'Confira os campos. Use até três casas na quantidade e duas no valor. Ajustes exigem motivo.';
    }
  };
  tank.input.onchange = kind.input.onchange = () => {
    list.replaceChildren(); status.textContent = '';
    volume.input.value = total.input.value = reason.input.value = '';
    adjust.input.checked = false;
    describe();
    if (kind.input.value === 'DISPENSE' && allowed && !assets.length) more.click();
  };
  return {render, clear};
}
