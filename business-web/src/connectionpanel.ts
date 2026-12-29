import { type CompanyTransport } from './api.js';
import { mountTrackers } from './trackerpanel.js';
import { incidents } from './trackers.js';
import { dateTime, money } from './format.js';
import { Connections, card, restricted, KINDS, STATES, HEADER, OUTCOMES } from './connections.js';

export function mountConnections(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const make = <K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, id = '', text = '', style = '') => {
    const node = doc.createElement(tag);
    if (id) node.id = 'connections-' + id;
    node.textContent = text; node.className = style; parent.append(node); return node;
  };
  const area = (parent: HTMLElement, style = '') => make(parent, 'div', '', '', style);
  const form = (parent: HTMLElement, id: string) => {
    const node = make(parent, 'form', id); node.setAttribute('autocomplete', 'off'); return node;
  };
  const input = (parent: HTMLElement, id: string, title: string, type = 'text') => {
    const field = area(parent);
    make(field, 'label', '', title).htmlFor = 'connections-' + id;
    const el = make(field, 'input', id);
    el.type = type; el.required = true; el.spellcheck = false;
    return el;
  };
  const button = (parent: HTMLElement, id: string, text: string, click?: () => void) => {
    const node = make(parent, 'button', id, text, click ? 'button-quiet' : 'button-primary');
    node.type = click ? 'button' : 'submit'; if (click) node.onclick = click; return node;
  };
  const panel = make(doc.getElementById('workspace')!, 'section', 'panel', '', 'mission-board');
  panel.hidden = true; panel.setAttribute('aria-labelledby', 'connections-title');
  const heading = area(panel, 'section-heading'), banner = area(heading);
  const company = make(banner, 'p', 'company', '', 'eyebrow');
  make(banner, 'h2', 'title', 'Integrações').tabIndex = -1;
  const load = button(heading, 'load', 'Consultar conexões', () => { void c.list(); });
  const status = make(panel, 'p', 'status'); status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  const retry = button(panel, 'retry', 'Confirmar o mesmo pedido', () => { void c.retry(); });
  const devices = area(panel);
  const configure = make(panel, 'details', 'new');
  make(configure, 'summary', '', 'Configurar uma conexão aprovada');
  make(configure, 'p', '', 'Use a identificação e a revisão fornecidas na aprovação da integração. Não insira senhas, chaves ou dados de cartão.', 'field-help');
  const create = form(configure, 'create'), fields = area(create, 'field-grid');
  const name = input(fields, 'label', 'Nome da conexão'); name.maxLength = 100;
  const approval = input(fields, 'approval', 'ID da aprovação'); approval.maxLength = 36;
  const revision = input(fields, 'revision', 'Revisão aprovada', 'number'); revision.min = '1';
  button(create, 'configure', 'Salvar configuração');
  const health = area(panel);
  health.id = 'connections-health';
  make(health, 'h3', '', 'Saúde das integrações');
  const summary = make(health, 'p', 'summary');
  const filters = area(health, 'field-grid');
  const search = input(filters, 'search', 'Nome ou provedor', 'search');
  search.required = false; search.autocomplete = 'off'; search.maxLength = 160;
  const provider = make(make(filters, 'label', '', 'Provedor'), 'select', 'provider');
  const filter = make(make(filters, 'label', '', 'Situação'), 'select', 'filter');
  for (const [value, title] of Object.entries({ '': 'Todas as situações', attention: 'Requer atenção',
    expired: 'Aprovação vencida', ...STATES })) make(filter, 'option', '', title).value = value;
  const match = make(health, 'p', 'match', '', 'field-help'); match.setAttribute('role', 'status');
  const list = make(panel, 'ul', 'list', '', 'record-list'); list.setAttribute('aria-label', 'Conexões desta empresa');
  const next = button(panel, 'next', 'Carregar mais conexões', () => { void c.list(true); });
  const statements = make(panel, 'section', 'statements', '', 'employee-detail');
  make(statements, 'h3', 'card-title', 'Extrato do cartão de combustível');
  statements.setAttribute('aria-labelledby', 'connections-card-title');
  make(statements, 'p', '', 'A conciliação vincula transações a abastecimentos aprovados ou indica revisão. Não cria outra despesa.', 'field-help');
  const help = make(statements, 'details');
  make(help, 'summary', '', 'Formato do CSV');
  make(help, 'p', '', 'Use UTF-8 e o cabeçalho abaixo. Envie somente os identificadores da transação e do abastecimento em UUID, data e hora em UTC, moeda BRL e valor inteiro em centavos. O ID do abastecimento é opcional. Nunca inclua números de cartão.');
  make(help, 'code', '', HEADER);
  const account = form(statements, 'upload'), sourceFields = area(account, 'field-grid');
  const selector = area(sourceFields);
  make(selector, 'label', '', 'Conexão ativa').htmlFor = 'connections-choice';
  const choice = make(selector, 'select', 'choice');
  const manual = input(sourceFields, 'id', 'ID da conexão ativa'); manual.maxLength = 36;
  const source = input(sourceFields, 'source', 'ID da conta de origem'); source.maxLength = 36;
  const file = input(sourceFields, 'file', 'Extrato em CSV', 'file'); file.accept = '.csv,text/csv';
  button(account, 'preview', 'Gerar prévia');
  const advice = make(statements, 'p', 'help', 'Consulte as conexões para escolher um cartão de combustível ativo com aprovação vigente.', 'field-help');
  const result = make(statements, 'section', 'result', '', 'delivery-card');
  const resultTitle = make(result, 'h3', 'result-title'); resultTitle.tabIndex = -1;
  result.setAttribute('aria-labelledby', 'connections-result-title');
  const total = make(result, 'p', 'total');
  const rows = make(result, 'ol', 'rows', '', 'record-list');
  const actions = area(result, 'state-actions');
  const confirm = button(actions, 'confirm', 'Confirmar extrato', () => {
    if (browser.confirm('Confirmar a conciliação deste extrato em ' + company.textContent + '?')) void c.confirm();
  });
  confirm.className = 'button-primary';
  const discard = button(actions, 'discard', 'Descartar prévia', () => { c.discard(); });
  const c = new Connections(api, draw, lost);
  const drawTrackers = mountTrackers(devices, browser, c);
  let current = c.state.authority, items = c.state.items, outcome = c.state.rows;
  const cards = new Map<string, HTMLElement>();
  function filterItems() {
    const displayed = incidents(items, search.value, provider.value, filter.value);
    list.replaceChildren(...displayed.map(item => cards.get(item.id)!));
    const all = incidents(items, '', provider.value, '');
    const expired = all.filter(v => !v.current).length;
    const degraded = all.filter(v => v.current && v.state === 'DEGRADED').length;
    summary.textContent = [provider.value || 'Todos os provedores', 'Aprovação vencida · ' + expired, 'Com falhas · ' + degraded,
      c.state.cursor ? 'Contagem parcial. Carregue as próximas conexões.' : ''].filter(Boolean).join(' · ');
    match.textContent = displayed.length ? 'Conexões exibidas · ' + displayed.length : 'Nenhuma conexão corresponde aos filtros.';
  }
  search.oninput = provider.onchange = filter.onchange = filterItems;
  function draw(state: Connections['state']) {
    const { authority, busy, phase } = state;
    panel.hidden = !c.manage && !c.importer;
    company.textContent = panel.hidden ? '' : authority?.organization.name ?? '';
    if (current !== authority) {
      current = authority; create.reset(); account.reset(); configure.open = false; help.open = false;
    }
    configure.hidden = load.hidden = !c.manage;
    health.hidden = !c.manage || !state.items.length;
    status.textContent = busy ? 'Consultando o servidor…' : state.message;
    retry.hidden = !c.retryable; next.hidden = !state.cursor;
    if (items !== state.items) {
      items = state.items; list.replaceChildren(); choice.replaceChildren(); account.reset();
      if (!items.length) { search.value = filter.value = ''; }
      cards.clear();
      const previous = provider.value;
      provider.replaceChildren();
      make(provider, 'option', '', 'Todos os provedores').value = '';
      for (const code of [...new Set(items.map(item => item.provider))].sort()) make(provider, 'option', '', code).value = code;
      if (items.some(item => item.provider === previous)) provider.value = previous;
      make(choice, 'option', '', 'Selecione uma conexão').value = '';
      for (const item of incidents(items, '', '', '')) {
        const row = make(list, 'li'); cards.set(item.id,row);
        make(row, 'strong', '', item.label + ' · ' + STATES[item.state]);
        make(row, 'p', '', KINDS[item.kind] + ' · ' + item.provider + ' · Revisão ' + item.revision + ' · ' + dateTime(item.changed));
        make(row, 'p', '', 'ID da conexão · ' + item.id, 'field-help');
        make(row, 'p', '', !item.current ? 'A aprovação perdeu a validade. Solicite nova aprovação antes de usar.' :
          restricted(item) ? 'A ativação deste tipo de integração ainda não está liberada.' :
          item.state === 'DEGRADED' ? 'Confira o serviço com o provedor antes de reativar. Desative a conexão para interromper os envios.' :
          'Aprovação vigente. O servidor verifica a liberação do provedor a cada uso.', 'field-help');
        if (card(item)) make(choice, 'option', '', item.label + ' · ' + item.provider).value = item.id;
        for (const action of ['activate','disable'] as const) {
          if (!c.permits(item, action)) continue;
          const verb = action === 'activate' ? 'Ativar' : 'Desativar';
          const b = button(row, '', verb, () => {
            if (browser.confirm(verb + ' a conexão “' + item.label + '” em ' + company.textContent + '?')) {
              void c.set(item.id, action, browser.crypto.randomUUID());
            }
          });
          b.setAttribute('aria-label', verb + ' ' + item.label);
        }
      }
      filterItems();
    }
    drawTrackers();
    statements.hidden = !c.importer;
    selector.hidden = !c.manage; choice.required = c.manage;
    manual.parentElement!.hidden = c.manage; manual.required = !c.manage;
    const needsConnection = c.manage && choice.options.length < 2;
    account.hidden = phase !== 'idle' || needsConnection;
    advice.hidden = !needsConnection;
    result.hidden = phase === 'idle';
    confirm.hidden = phase !== 'preview';
    discard.textContent = phase === 'preview' ? 'Descartar prévia' : 'Concluir';
    if (outcome !== state.rows) {
      outcome = state.rows;
      resultTitle.textContent = ''; rows.replaceChildren(); total.textContent = '';
      if (outcome.length) {
        resultTitle.textContent = phase === 'preview' ? 'Prévia da conciliação' : 'Extrato confirmado';
        const cents = outcome.reduce((sum, row) => sum + BigInt(row.cents), 0n);
        total.textContent = 'Total do extrato · ' + money(cents);
        for (const row of outcome) make(rows, 'li', '', 'Linha ' + row.number + ' · ' + money(row.cents) + ' · ' + OUTCOMES[row.status]);
        resultTitle.focus();
      }
    }
    for (const element of panel.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLButtonElement>('input,button,select')) {
      element.disabled = element.dataset.bound === 'true' || busy || (c.retryable ? element !== retry : phase === 'preview' && !result.contains(element));
    }
    if (c.retryable && !busy) retry.focus();
  }
  create.onsubmit = e => {
    e.preventDefault();
    if (!c.manage || c.locked || !browser.confirm('Configurar “' + name.value.trim() + '” em ' + company.textContent + '?')) return;
    void c.configure(approval.value.trim(), Number(revision.value), name.value.trim(), browser.crypto.randomUUID());
    approval.value = ''; revision.value = ''; name.value = ''; configure.open = false;
  };
  account.onsubmit = e => {
    e.preventDefault();
    const data = file.files?.[0];
    if (!data || !c.importer || c.locked) return;
    void c.preview(c.manage ? choice.value : manual.value.trim(), source.value.trim(), data, browser.crypto.randomUUID());
    account.reset();
  };
  return c;
}
