import { ITEM_COLUMNS, printout, type Paper, type Part } from './fiscalprint.js';
import type { controls } from './privatepanel.js';

type Make = ReturnType<typeof controls>['make'];
const PAGE = {a4:'A4 retrato',danfse:'A4 retrato',roll80:'bobina de 80 mm',roll58:'bobina de 58 mm'};

function drawPart(make: Make, host: HTMLElement, part: Part) {
  const box = make(host,'section','','','sheet-part sheet-' + part.kind);
  box.style.setProperty('--size',String(part.size));
  if (part.title) make(box,'h6','',part.title);
  switch (part.kind) {
    case 'cells': case 'pairs': {
      const list = make(box,'dl');
      const rows = part.kind === 'cells' ? part.cells : part.rows.map(([label,value]) => ({label,value,size:24}));
      for (const {label,value,size} of rows) {
        const cell = make(list,'div','','',size > 6 ? 'sheet-wide' : '');
        cell.style.setProperty('--size',String(size));
        make(cell,'dt','',label);
        make(cell,'dd','',value);
      }
      break;
    }
    case 'text':
      for (const line of part.lines) make(box,'p','',line);
      break;
    case 'code':
      make(box,'p','',part.text,'sheet-omitted sheet-' + part.shape);
      if (part.note) make(box,'p','',part.note);
      break;
    case 'items': {
      const scroll = make(box,'div','','','sheet-scroll');
      scroll.tabIndex = 0;
      scroll.setAttribute('role','region');
      scroll.setAttribute('aria-label','Tabela de itens. Role para ver todas as colunas.');
      const table = make(scroll,'table');
      const head = make(make(table,'thead'),'tr');
      for (const [label,width] of ITEM_COLUMNS) {
        const column = make(head,'th','',label);
        column.scope = 'col';
        column.style.width = width / 2 + '%';
      }
      const body = make(table,'tbody');
      for (const values of part.rows) {
        const row = make(body,'tr');
        for (const value of values) make(row,'td','',value);
      }
      if (part.more) make(box,'p','','Continua na próxima folha.');
    }
  }
}

// B-BR-FIS-180. Both marks are written here for every page, without a condition.
function draw(make: Make, host: HTMLElement, paper: Paper) {
  host.replaceChildren();
  for (const sheet of paper.sheets) {
    const page = make(host,'article','','','fiscal-sheet sheet-' + paper.kind);
    page.setAttribute('aria-label',paper.title + ' · ' + sheet.page);
    make(page,'p','',sheet.mark,'sheet-mark');
    const parts = make(page,'div','','','sheet-parts');
    for (const part of sheet.parts) drawPart(make,parts,part);
    make(page,'p','',sheet.mark + ' · ' + sheet.page,'sheet-mark');
  }
}

export function mountFiscalPrint(ui: ReturnType<typeof controls>, host: HTMLElement, key: 'preview' | 'goods') {
  const {make,area,button,select} = ui;
  const doc = host.ownerDocument;
  // A second copy, outside the panel, is the only thing the print style keeps
  // (B-BR-FIS-184). It exists while the representation is open.
  const root = doc.createElement('div');
  root.id = 'fiscal-print-root';
  const box = make(host,'section',key + '-print');
  const open = button(box,key + '-print-open','Ver representação para impressão',() => { if (body.hidden) show(); else close(); });
  const body = make(box,'div',key + '-print-body');
  open.setAttribute('aria-controls',body.id);
  const heading = make(body,'h5',key + '-print-title','Representação para impressão · SEM VALOR FISCAL');
  heading.tabIndex = -1;
  make(body,'p','','Disposição de teste montada somente com o XML conferido. Não é um documento auxiliar válido. O traço indica um dado ausente do XML. Nenhum código pode ser lido.','field-help');
  const width = select(body,key + '-print-width','Largura do papel',{'80':'80 mm','58':'58 mm'});
  const status = make(body,'p',key + '-print-status');
  status.setAttribute('role','status');
  const actions = area(body,'state-actions');
  const print = button(actions,key + '-print-run','Imprimir representação',() => { if (root.isConnected) doc.defaultView?.print(); });
  button(actions,key + '-print-close','Fechar representação',() => { close(); open.focus(); });
  const sheets = make(body,'div',key + '-print-sheets','','fiscal-sheets');
  let xml: string | null = null;

  function close() {
    root.remove();
    root.replaceChildren();
    sheets.replaceChildren();
    status.textContent = '';
    width.value = '80';
    body.hidden = true;
    open.setAttribute('aria-expanded','false');
  }
  function render() {
    try {
      const paper = printout(xml ?? '',Number(width.value));
      draw(make,sheets,paper);
      draw(make,root,paper);
      doc.body.append(root);
      width.parentElement!.hidden = !paper.kind.startsWith('roll');
      const count = paper.sheets.length;
      status.textContent = paper.title + ' · ' + count + (count === 1 ? ' página' : ' páginas') + ' · ' + PAGE[paper.kind] + '. Na impressão, use este papel e escala de 100%.';
      print.hidden = false;
    } catch {
      root.remove();
      root.replaceChildren();
      sheets.replaceChildren();
      width.parentElement!.hidden = print.hidden = true;
      status.textContent = 'Não foi possível montar a representação deste XML. Nenhuma página foi criada.';
    }
  }
  function show() {
    if (!xml) return;
    body.hidden = false;
    open.setAttribute('aria-expanded','true');
    render();
    heading.focus();
  }
  width.onchange = render;
  close();
  return function update(value: string | null) {
    if (value === xml) return;
    xml = value;
    close();
  };
}
