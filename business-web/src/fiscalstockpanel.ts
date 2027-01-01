import { type Fiscal, KINDS } from './fiscal.js';
import { quantityReturn } from './fiscalcorrection.js';
import type { StockItem, StockPage } from './fiscalstock.js';
import { count, moment, money, quantity } from './format.js';
import type { controls } from './privatepanel.js';

type Movement = StockPage['movements'][number];
const signed = (v:number, text:string) => (v > 0 ? '+' : '') + text;

export function mountFiscalStock(ui:ReturnType<typeof controls>, c:Fiscal, host:HTMLDetailsElement, clearReview:()=>void) {
  const {make,area,button} = ui;
  const card = make(host,'section','stock-card');
  const title = make(card,'h3','stock-title');
  title.tabIndex = -1;
  card.setAttribute('aria-labelledby',title.id);
  const page = make(card,'p','stock-page','','field-help');
  page.setAttribute('role','status');
  title.setAttribute('aria-describedby',page.id);
  const actions = area(card,'state-actions');
  const newer = button(actions,'stock-newer','Mais recentes',() => { void c.stockNewer(); });
  const older = button(actions,'stock-older','Mais antigos',() => { void c.stockOlder(); });
  const close = button(actions,'stock-close','Fechar extrato',() => {
    const source = trigger;
    c.closeStock();
    if (source?.disabled) host.querySelector('summary')?.focus();
    else source?.focus();
  });
  const body = area(card);
  const summary = make(body,'dl','stock-summary');
  function metric(key:string, label:string) {
    const group = area(summary);
    make(group,'dt','',label);
    return make(group,'dd','stock-'+key);
  }
  const opening = metric('opening','Saldo inicial da página');
  const closing = metric('closing','Saldo final da página');
  make(body,'p','','Do lançamento mais recente ao mais antigo. Os saldos mostram quantidade e valor em estoque pelo custo médio.','field-help');
  const list = make(body,'ol','stock-movements','','record-list');
  list.setAttribute('aria-label','Movimentações do produto');
  button(area(body,'state-actions'),'stock-top','Voltar ao início do extrato',() => title.focus());

  let trigger:HTMLButtonElement | null = null;
  let shown:StockPage | null = null;
  host.addEventListener('toggle',() => { if (!host.open) c.closeStock(); });

  function offer(row:HTMLElement, item:StockItem, fromCount=false) {
    const action = button(row,fromCount ? 'count-card' : '','Ver extrato',() => {
      if (c.locked || !row.isConnected || c.stockCurrent(item.sku) !== item) return;
      if (fromCount) host.open = true;
      if (!host.open) return;
      clearReview();
      trigger?.setAttribute('aria-expanded','false');
      trigger = action;
      action.setAttribute('aria-expanded','true');
      void c.stockOpen(item.sku);
    });
    action.dataset.stockSku = item.sku;
    action.setAttribute('aria-label','Ver extrato de '+item.sku);
    action.setAttribute('aria-controls',card.id);
    action.setAttribute('aria-expanded','false');
  }
  function row(m:Movement) {
    const li = make(list,'li');
    li.dataset.revision = String(m.revision);
    const label = area(li);
    make(label,'h4','',KINDS[m.kind]);
    const when = make(label,'p','','Revisão '+count(m.revision)+' · Dia da empresa ','field-help');
    make(when,'time','',m.day.split('-').reverse().join('/')).dateTime = m.day;
    function column(name:string, qty:number, amount:number, delta=false) {
      const group = area(li);
      make(group,'span','',name,'field-help');
      const units = quantity(qty,m.unit);
      make(group,'strong','',delta ? signed(qty,units) : units);
      make(group,'span','',delta ? signed(amount,money(amount)) : money(amount));
    }
    column('Movimento',m.quantity,m.value,true);
    column('Saldo após o lançamento',m.after.quantity,m.after.value);
    const effects = [];
    if (m.kind === 'SUPPLIER_RETURN') effects.push('Crédito do fornecedor '+money(m.adjustment-m.value));
    if (m.revenue || m.kind === 'CUSTOMER_RETURN') effects.push('Receita '+signed(m.revenue,money(m.revenue)), 'Custo da venda '+signed(m.cost,money(m.cost)));
    if (m.expense || m.kind === 'WITHDRAWAL') effects.push('Despesa de consumo '+signed(m.expense,money(m.expense)));
    if (m.adjustment || m.kind === 'COUNT') effects.push('Variação de inventário '+signed(m.adjustment,money(m.adjustment)));
    if (effects.length) make(li,'p','',effects.join(' · '),'stock-effects');
    make(li,'p','','Registro em '+moment(m.at)+' (horário do dispositivo) · Operação '+m.id+
      (m.original ? ' · Operação original '+m.original : '')+(m.corrects ? (quantityReturn(m.kind) ? ' · Origem ' : ' · Compra corrigida ')+m.corrects : ''),'stock-reference field-help');
  }
  function render(state:Fiscal['state']) {
    const {stock,stockItem} = state;
    close.disabled = false;
    card.hidden = !stockItem;
    card.dataset.denied = String(card.hidden);
    body.hidden = !stock;
    older.hidden = !stock?.more;
    newer.hidden = !stock?.index;
    if (!stockItem) {
      if (trigger && state.authority && !state.view) { ui.status.tabIndex = -1; ui.status.focus(); }
      trigger?.setAttribute('aria-expanded','false');
      trigger = null;
      page.textContent = title.textContent = '';
    } else {
      title.textContent = 'Extrato de estoque · '+stockItem.sku;
      page.textContent = stock ? 'Página '+count(stock.index+1)+' · Revisão consultada '+count(stockItem.revision) :
        'Consultando as movimentações…';
    }
    if (stock === shown) return;
    shown = stock;
    list.replaceChildren();
    opening.textContent = closing.textContent = '';
    if (!stock || !stockItem) return;
    const format = (b:StockPage['opening']) => quantity(b.quantity,stockItem.unit)+' · '+money(b.value);
    opening.textContent = format(stock.opening);
    closing.textContent = format(stock.closing);
    for (const m of stock.movements) row(m);
    title.focus();
  }
  return {offer,render};
}
