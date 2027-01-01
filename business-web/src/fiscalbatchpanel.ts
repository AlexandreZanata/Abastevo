import { type Fiscal, KINDS } from './fiscal.js';
import { batchLimit, type Comparison, DIRECTIONS, EVENTS, METHODS, type StatementLine,
  statementLimit, statementLines } from './fiscalcash.js';
import { count, dateTime, money } from './format.js';
import type { controls } from './privatepanel.js';

type Choice = {line:number; direction:keyof typeof DIRECTIONS; amount:number};

function label(row: Choice) {
  return ['Linha ' + row.line, DIRECTIONS[row.direction], money(row.amount)].join(' · ');
}

function totals(rows: Choice[]) {
  // Up to 20 × 10^12 centavos fits exactly in a safe integer.
  const total = {IN:0,OUT:0};
  for (const row of rows) total[row.direction] += row.amount;
  return ['Selecionadas ' + count(rows.length), 'Entradas ' + money(total.IN), 'Saídas ' + money(total.OUT)].join(' · ');
}

export function mountFiscalBatch(ui: ReturnType<typeof controls>, host: HTMLDetailsElement, browser: Window, c: Fiscal) {
  const {make,area,button,input} = ui;
  const box = make(host,'details','cash-batch');
  const summary = make(box,'summary');
  make(summary,'strong','','Conferir extrato em lote');
  const upload = area(box);
  make(upload,'p','','Use um CSV ou OFX em XML fictício em UTF-8 com até 500 linhas e 64 KB. Cada referência deve ser única. Não inclua nomes, chaves Pix nem dados bancários.','field-help');
  const example = area(upload,'field-grid');
  make(example,'code','','referencia;sentido;valor_centavos');
  make(example,'code','','TEST-123;ENTRADA;2500');
  make(upload,'p','','No OFX, use somente TRNTYPE, TRNAMT e FITID, nessa ordem. Use CREDIT para entrada e DEBIT com valor negativo para saída. No CSV, use ENTRADA ou SAIDA e valores em centavos. O arquivo fica neste dispositivo. Só enviaremos a referência, o sentido e o valor das linhas que você escolher comparar.','field-help');
  const file = input(upload,'cash-batch-file','Extrato fictício para comparar (CSV ou OFX)','file',false);
  file.accept = '.csv,.ofx,text/csv,application/x-ofx';
  const status = make(box,'p','cash-batch-status','','field-help');
  status.setAttribute('role','status');
  const stage = area(box);
  const title = make(stage,'h4','cash-batch-step');
  title.tabIndex = -1;
  const hint = make(stage,'p','','','field-help');
  const list = make(stage,'ul','cash-batch-lines','','record-list');
  const nav = area(stage,'state-actions');
  const previous = button(nav,'cash-batch-prev','Anterior',() => turn(-1));
  const next = button(nav,'cash-batch-next','Próxima',() => turn(1));
  const total = make(stage,'p','cash-batch-totals');
  total.setAttribute('role','status');
  const actions = area(stage,'state-actions');
  const compare = button(actions,'cash-batch-compare','Comparar linhas',() => {
    if (c.locked || !c.cashAccess || !chosen.size || reviewed || !box.open) return;
    const selected = local.filter(r => chosen.has(r.line));
    reset();
    status.textContent = 'Comparando as linhas escolhidas…';
    void c.cashCompare(selected);
  });
  const submit = button(actions,'cash-batch-reconcile','Registrar conferências',() => {
    if (!reviewed || reviewed !== c.state.comparison || !chosen.size || !box.open) return;
    void c.cashReconcile([...chosen],browser.crypto.randomUUID(),proof => browser.confirm([
      c.state.authority?.organization.name, 'Registrar as conferências abaixo em um único lote?',
      ...proof.map(r => label(r) + ' · movimento ' + r.event.id.slice(-8) + ' · revisão ' + r.item.revision),
      totals(proof), 'Nenhum dinheiro será movimentado.',
    ].join('\n')));
  });
  compare.className = submit.className = 'button-primary';
  button(actions,'cash-batch-cancel','Cancelar e limpar',() => { cancel(); file.focus(); });

  const pageSize = 10;
  let local: StatementLine[] = [], offset = 0, generation = 0;
  let reviewed: Comparison | null = null;
  const chosen = new Set<number>();
  function reset() {
    generation++;
    chosen.clear();
    local = [];
    reviewed = null;
    offset = 0;
    list.replaceChildren();
    file.value = title.textContent = total.textContent = status.textContent = hint.textContent = '';
    stage.hidden = true;
    upload.hidden = false;
  }
  function cancel() {
    reset();
    c.cancelComparison();
  }
  box.addEventListener('toggle',() => { if (!box.open) cancel(); });
  host.addEventListener('toggle',() => { if (!host.open) { box.open = false; cancel(); } });
  file.onchange = async () => {
    const source = file.files?.[0];
    reset();
    if (c.locked || !c.cashAccess || !source || !box.open || box.hidden) return;
    const version = generation;
    try {
      if (source.size > statementLimit) throw new Error();
      const bytes = await source.arrayBuffer();
      if (generation !== version || !box.open || !host.open || c.locked || !c.cashAccess) return;
      local = statementLines(new Uint8Array(bytes));
      status.textContent = count(local.length) + (local.length === 1 ? ' linha lida' : ' linhas lidas') + ' neste dispositivo.';
      draw();
    } catch {
      if (generation === version) status.textContent = 'Arquivo inválido. Confira o formato, os limites e as referências repetidas.';
    }
  };
  function turn(direction: number) {
    const start = offset + direction * pageSize;
    if (c.locked || reviewed || start < 0 || start >= local.length) return;
    offset = start;
    draw();
    title.focus();
  }
  function updateSelection() {
    const rows = reviewed ? reviewed.items.filter(r => chosen.has(r.line)) :
      local.filter(r => chosen.has(r.line)).map(r => ({...r,amount:r.amount_centavos}));
    total.textContent = totals(rows);
    compare.hidden = !!reviewed || !chosen.size;
    submit.hidden = !reviewed || !chosen.size || !c.state.view?.write;
  }
  function choice(li: HTMLElement, row: Choice, text: string) {
    const group = make(li,'label','','','check-label');
    const check = make(group,'input','cash-batch-' + (reviewed ? 'match-' : 'pick-') + row.line);
    check.type = 'checkbox';
    check.autocomplete = 'off';
    check.checked = chosen.has(row.line);
    make(group,'span','',text);
    check.onchange = () => {
      if (!check.isConnected || c.locked) return;
      if (check.checked && chosen.size >= batchLimit) {
        check.checked = false;
        status.textContent = 'Limite de 20 linhas por lote. Desmarque uma para escolher outra.';
        return;
      }
      if (check.checked) chosen.add(row.line);
      else chosen.delete(row.line);
      status.textContent = '';
      updateSelection();
    };
  }
  function draw() {
    stage.hidden = false;
    upload.hidden = !!reviewed;
    list.replaceChildren();
    previous.hidden = !!reviewed || offset === 0;
    next.hidden = !!reviewed || offset + pageSize >= local.length;
    if (!reviewed) {
      title.textContent = '1. Escolha até 20 linhas · página ' + count(offset / pageSize + 1) + ' de ' + count(Math.ceil(local.length / pageSize));
      hint.textContent = 'A comparação considera o caixa de toda a empresa, em qualquer mês. As escolhas são mantidas ao mudar de página do arquivo.';
      for (const row of local.slice(offset,offset + pageSize)) {
        const line = {line:row.line,direction:row.direction,amount:row.amount_centavos};
        choice(make(list,'li'),line,label(line) + ' · final ' + row.reference.slice(-4));
      }
    } else {
      const ready = reviewed.items.filter(r => r.status === 'READY').length;
      title.textContent = '2. Revise os movimentos · ' + count(ready) + ' de ' + count(reviewed.items.length) + ' com correspondência';
      hint.textContent = !c.state.view?.write ? 'Somente consulta. A assinatura atual não permite registrar conferências.'
        : !ready ? 'Confira os dados na origem. Para comparar outro extrato, cancele e limpe a seleção.'
        : 'Selecione só o que você conferiu no extrato. O lote será registrado por inteiro ou recusado. Esta conferência manual não confirma a liquidação pelo banco.';
      for (const row of reviewed.items) {
        const li = make(list,'li');
        if (row.status === 'UNRESOLVED') {
          make(li,'strong','',label(row));
          make(li,'p','','Sem correspondência disponível.','field-help');
          continue;
        }
        if (c.state.view?.write) choice(li,row,label(row));
        else make(li,'strong','',label(row));
        const {item,event} = row;
        make(li,'p','',[EVENTS[event.kind],METHODS[event.method],dateTime(event.at) + ' no dispositivo','movimento ' + event.id.slice(-8)].join(' · '));
        make(li,'p','',[KINDS[item.kind],item.sku,'conta ' + item.id.slice(-8),'revisão ' + item.revision].filter(Boolean).join(' · '),'field-help');
      }
    }
    updateSelection();
  }

  let last: Fiscal['state']['cash'] | Fiscal['state']['agenda'] | Fiscal['state']['movements'] = null;
  return function render(state: Fiscal['state']) {
    const current = state.cash ?? state.agenda ?? state.movements;
    box.hidden = !c.cashAccess || !current || !!state.history;
    if (box.hidden || current !== last || reviewed && reviewed !== state.comparison) {
      reset();
      box.open = false;
    }
    last = current;
    if (state.comparison && state.comparison !== reviewed && !box.hidden) {
      reset();
      reviewed = state.comparison;
      draw();
      if (box.open) title.focus();
    }
  };
}
