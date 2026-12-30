import { type Fiscal, PLANS } from './fiscal.js';
import { type Journal, JOURNAL_STATES } from './fiscaljournal.js';
import { count, dateTime } from './format.js';
import type { controls } from './privatepanel.js';

const day = (unix: number) => dateTime(new Date(unix * 1000).toISOString());

export function mountFiscalJournal(ui: ReturnType<typeof controls>, host: HTMLElement, c: Fiscal) {
  const { make, area, button } = ui;
  const box = make(host, 'section', 'journal');
  const title = make(box, 'h3', 'journal-title', 'Situação dos documentos de teste');
  box.setAttribute('aria-labelledby', title.id);
  make(box, 'p', '', 'SEM VALOR FISCAL. A consulta reúne os documentos de teste de toda a empresa, mesmo quando um estabelecimento está selecionado. Os números dos documentos, as pessoas e os valores não aparecem aqui.', 'field-help');
  const load = button(box, 'journal-load', 'Consultar situação', () => { void c.journalRead(); });
  const results = area(box);
  results.setAttribute('role', 'status');

  function kind(name: string, values: Journal['goods']) {
    const part = area(results);
    make(part, 'h4', '', name);
    if (!values.total) {
      make(part, 'p', '', 'Nenhum documento de teste.');
      return;
    }
    const list = make(part, 'dl', '', '', 'record-fields');
    for (const {state, total} of values.values) {
      make(list, 'dt', '', JOURNAL_STATES[state]);
      make(list, 'dd', '', count(total));
    }
    if (values.since) make(part, 'p', '', 'O mais antigo em aberto espera desde ' + dateTime(values.since) + '.', 'field-help');
  }
  function draw(page: Journal | null) {
    results.replaceChildren();
    results.hidden = !page;
    load.textContent = page ? 'Atualizar situação' : 'Consultar situação';
    if (!page) return;
    kind('NF-e e NFC-e · mercadorias', page.goods);
    kind('NFS-e · serviços', page.service);
    const { term } = page;
    if (!term) return;
    const usage = area(results);
    make(usage, 'h4', '', PLANS[term.plan] + ' · documentos do período');
    make(usage, 'strong', '', count(term.used) + ' de ' + count(term.limit) + ' documentos de teste');
    make(usage, 'p', '', 'Confirmados: ' + count(term.confirmed) + ' · Ainda sem resposta final: ' + count(term.pending));
    make(usage, 'p', '', 'De ' + day(term.start) + ' até ' + day(term.end) + '. Um documento sem resposta final guarda o seu lugar. Os recusados e as desistências não contam.', 'field-help');
  }
  let previous: Journal | null | undefined;
  return function render(state: Fiscal['state']) {
    box.hidden = !c.journalAccess;
    const page = box.hidden ? null : state.journal;
    if (previous === page) return;
    previous = page;
    draw(page);
  };
}
