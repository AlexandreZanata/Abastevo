import { type CompanyTransport, type ExportTransport } from './api.js';
import { bytes, count, dateTime, instant, moment } from './format.js';
import { KINDS, STATES } from './fleet.js';
import { AUTHORS, CATEGORIES, EMPLOYEES, FORMATS, FUELS, JOBS, METERS, READINGS, Reports, type Format } from './exports.js';
import { auditArea } from './intelligencepanel.js';
import { isUuid } from './model.js';
import { day, known } from './reviewqueue.js';

const companyScope = 'O arquivo abrange toda a empresa, mesmo quando um estabelecimento está selecionado no Fiscal.';
const help: Record<Format, string> = {
  'fleet.asset_list.csv': 'Arquivo ZIP com a tabela CSV e o manifesto do cadastro.',
  'fleet.meter_reading_list.csv': 'Arquivo ZIP com a tabela CSV e o manifesto das leituras. Use o horário local deste aparelho.',
  'idn.employee_list.csv': 'Arquivo ZIP com a tabela CSV e o manifesto de colaboradores.',
  'fin.accounting_competence.csv': 'CSV de despesas aprovadas no período por competência. Informe as duas datas.',
  'fin.accounting_cash.csv': 'CSV de faturas liquidadas no período, por caixa. Informe as duas datas.',
  'rpt.period_summary.pdf': 'O período filtra os custos. As ordens de serviço e os achados abertos refletem a empresa. Preencha as duas datas ou deixe ambas em branco.',
  'rpt.trip_logbook.pdf': 'Use as duas datas de referência para emitir um índice com todas as viagens concluídas e aprovadas e solicitar os volumes. Sem filtros, o PDF mostra as 200 mais recentes.',
  'rpt.fueling_statement.pdf': 'O período usa o dia de referência de cada abastecimento. Informe as duas datas para emitir o índice e solicitar os volumes. Sem filtros, veja os 200 aprovados mais recentes.',
  'fiscal.entries.csv': companyScope + ' Arquivo ZIP com a tabela CSV e o manifesto. Uma linha por lançamento, de 1 a 12 meses, em centavos. O saldo inicial do caixa fica de fora.',
  'fiscal.income_statement.csv': companyScope + ' Arquivo ZIP com a tabela CSV e o manifesto. Uma linha por mês, de 1 a 12 meses, em centavos. Valores gerenciais, antes de qualquer imposto.',
  'fiscal.open_balance.csv': companyScope + ' Arquivo ZIP com a tabela CSV e o manifesto. Uma linha por parcela ou conta em aberto no momento do pedido, com a idade do vencimento.',
  'fiscal.cash.csv': companyScope + ' Arquivo ZIP com a tabela CSV e o manifesto. Uma linha por baixa, devolução ou estorno registrado, de 1 a 12 meses, em centavos. Separa o principal, os juros, o desconto e a tarifa, e inclui as baixas sem pagamento.',
  'fiscal.archive_month.zip': 'Documentos de teste, sem valor fiscal. Arquivo ZIP com os XML guardados no mês e o manifesto com o SHA-256 de cada um. Se o mês exceder o limite, solicite um dia de cada vez.',
  'org.full_export.zip': 'Inclui 38 tabelas de cadastro, frota, operação e finanças, com todos os eventos de auditoria até o pedido. Omite nomes e contatos de colaboradores, arquivos de documentos e trajetos de GPS. Os proprietários da empresa recebem um aviso a cada pedido.',
  'data.market_comparison.json': 'Informe duas séries e suas revisões disponíveis no seu plano. O arquivo usa o formato JSON.',
};
const all = (choices: Record<string, string>) => ({ '': 'Todos', ...choices });
const auditLabel = (action: string): string => {
  switch (action) {
    case 'rpt.export.requested': return 'Exportação solicitada';
    case 'rpt.schedule.saved': return 'Agendamento de relatório alterado';
    case 'org.lifecycle.closure_replayed': return 'Encerramento retomado pela operação';
    case 'data.watch.replayed': return 'Acompanhamento de mercado retomado pela operação';
    case 'export.access.issued': return 'Acesso à exportação autorizado';
    case 'export.content.accessed': return 'Arquivo de exportação entregue';
    case 'fiscal.archive.listed': return 'Notas guardadas consultadas';
    case 'fiscal.archive.opened': return 'XML guardado consultado';
    case 'fiscal.archive.hold_placed': return 'Nota guardada retida';
    case 'fiscal.archive.hold_released': return 'Retenção de nota liberada';
    case 'fiscal.archive.stored': return 'Nota guardada pela operação';
    case 'document.access.issued': return 'Acesso ao documento autorizado';
    case 'document.content.accessed': return 'Conteúdo de documento entregue';
    case 'location.live.accessed': return 'Localização ao vivo consultada';
    case 'location.track.issued': return 'Acesso ao trajeto autorizado';
    case 'location.track.accessed': return 'Trajeto consultado';
    default: return auditArea(action);
  }
};
const date = (s: string) => s.split('-').reverse().join('/');

export function mountExportPanel(doc: Document, browser: Window, api: CompanyTransport & ExportTransport, lost: (message: string) => void) {
  const make = <K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, id = '', text = '', style = '') => {
    const node = doc.createElement(tag);
    if (id) node.id = id;
    if (style) node.className = style;
    node.textContent = text; parent.append(node); return node;
  };
  const area = (parent: HTMLElement, style = '') => make(parent, 'div', '', '', style);
  const form = (parent: HTMLElement, id: string, style = '') => {
    const n = make(parent, 'form', id, '', style); n.setAttribute('autocomplete', 'off'); return n;
  };
  const button = (parent: HTMLElement, id: string, text: string, submit = false) => {
    const b = make(parent, 'button', id, text, submit ? 'button-primary' : 'button-quiet');
    b.type = submit ? 'submit' : 'button'; return b;
  };
  const options = (select: HTMLSelectElement, values: Record<string, string>) => {
    select.replaceChildren();
    for (const [key, label] of Object.entries(values)) make(select, 'option', '', label).value = key;
  };
  const dropdown = (parent: HTMLElement, id: string, label: string, values: Record<string, string>) => {
    const box = area(parent);
    make(box, 'label', '', label).htmlFor = id;
    const select = make(box, 'select', id); options(select, values); return select;
  };
  const input = (parent: HTMLElement, id: string, label: string, type = 'text', required = false) => {
    const box = area(parent);
    make(box, 'label', '', label).htmlFor = id;
    const field = make(box, 'input', id);
    field.type = type; field.required = required; field.spellcheck = false; field.maxLength = 128;
    if (type === 'number') field.min = '1';
    return field;
  };
  const status = (parent: HTMLElement, id: string) => {
    const s = make(parent, 'p', id);
    s.setAttribute('role', 'status'); s.setAttribute('aria-live', 'polite'); s.setAttribute('aria-atomic', 'true'); return s;
  };
  const panel = (prefix: string, title: string, help: string) => {
    const section = make(doc.getElementById('workspace')!, 'section', prefix + '-panel', '', 'mission-board');
    section.hidden = true; section.setAttribute('aria-labelledby', prefix + '-title');
    const heading = area(area(section, 'section-heading'));
    const company = make(heading, 'p', prefix + '-company', '', 'eyebrow');
    make(heading, 'h2', prefix + '-title', title).tabIndex = -1;
    make(section, 'p', '', help, 'field-help');
    return { section, company };
  };
  const readFields = (parent: HTMLElement, prefix: string) => {
    const fields: Record<string, string> = {};
    for (const field of parent.querySelectorAll<HTMLInputElement | HTMLSelectElement>('input,select')) {
      const value = field.value.trim();
      if (value) fields[field.id.slice(prefix.length)] = field.type === 'datetime-local' ? instant(value).replace(/\.000Z$/, 'Z') : value;
    }
    return fields;
  };
  const pair = (parent: HTMLElement, name: string, value: string) => {
    make(parent, 'dt', '', name); make(parent, 'dd', '', value);
  };

  const reports = panel('exports', 'Relatórios e exportações', 'Somente você pode baixar seus pedidos. Cada acesso exige confirmação recente da sua identidade e fica registrado.');
  const studio = make(reports.section, 'section', 'pdf-studio');
  make(studio, 'h3', '', 'Emitir um PDF');
  make(studio, 'p', '', 'Cada emissão tem um número de série e um QR Code por página. Quem receber o arquivo pode conferir a cópia sem entrar na empresa. Essa conferência pública continua depois que o arquivo expira e não pode ser cancelada.');
  const cards = area(studio, 'report-options');
  const publicCheck = button(reports.section, 'verify-reports', 'Verificar autenticidade de um PDF');
  publicCheck.onclick = () => { browser.open('/empresas/verificar/', '_blank', 'noopener,noreferrer'); };
  const create = form(reports.section, 'exports-create');
  const kinds = dropdown(create, 'exports-kind', 'Relatório', {});
  kinds.required = true;
  const hint = make(create, 'p', 'exports-help', '', 'field-help');
  const fields = make(create, 'div', 'exports-fields', '', 'field-grid');
  const request = button(create, 'exports-request', 'Solicitar exportação', true);
  const retry = button(reports.section, 'exports-retry', 'Confirmar o mesmo pedido');
  const lookup = form(reports.section, 'exports-lookup', 'employee-detail');
  const lookupGrid = area(lookup, 'inline-form');
  const filter = dropdown(lookupGrid, 'exports-filter', 'Situação do pedido', all(JOBS));
  button(lookupGrid, 'exports-load', 'Consultar pedidos', true).className = 'button-quiet';
  const notice = status(reports.section, 'exports-status');
  const list = make(reports.section, 'ul', 'exports-list', '', 'record-list');
  list.setAttribute('aria-label', 'Meus pedidos');
  const next = button(reports.section, 'exports-next', 'Carregar mais pedidos');
  const detail = make(reports.section, 'section', 'exports-detail', '', 'delivery-card');
  detail.setAttribute('aria-labelledby', 'exports-heading');
  const title = make(detail, 'h3', 'exports-heading'); title.tabIndex = -1;
  const data = make(detail, 'dl', 'exports-data', '', 'record-fields');
  const detailHelp = make(detail, 'p', 'exports-detail-help', '', 'field-help');
  const actions = area(detail, 'state-actions');
  const volumes = area(detail, 'state-actions');
  const refresh = button(actions, 'exports-refresh', 'Atualizar pedido');
  const download = button(actions, 'exports-download', 'Baixar arquivo'); download.className = 'button-primary';
  const about = button(actions, 'exports-manifest', 'Baixar manifesto');

  const verify = button(actions, 'exports-verify', 'Conferir esta emissão');
  verify.hidden = true;

  const audit = panel('audit', 'Pesquisar auditoria', 'Consulte os registros mais recentes. Todos os filtros são opcionais. As datas usam o horário local deste aparelho.');
  const query = form(audit.section, 'audit-query');
  const grid = area(query, 'field-grid');
  dropdown(grid, 'audit-category', 'Categoria', all(CATEGORIES));
  dropdown(grid, 'audit-limit', 'Máximo de eventos', { '25': '25', '50': '50', '100': '100' });
  input(grid, 'audit-recorded_from', 'A partir de', 'datetime-local');
  input(grid, 'audit-recorded_before', 'Antes de', 'datetime-local');
  input(grid, 'audit-action', 'Código da ação');
  input(grid, 'audit-actor_id', 'ID de quem executou');
  input(grid, 'audit-target_type', 'Tipo de registro');
  input(grid, 'audit-target_id', 'ID do registro');
  const search = area(query, 'state-actions');
  button(search, 'audit-load', 'Pesquisar eventos', true);
  const reset = button(search, 'audit-reset', 'Limpar filtros');
  const auditStatus = status(audit.section, 'audit-status');
  const auditList = make(audit.section, 'ul', 'audit-list', '', 'record-list');
  auditList.setAttribute('aria-label', 'Eventos encontrados');

  const month = (id: string, label: string) => {
    const field = input(fields, id, label, 'month', true);
    field.min = '2000-01'; field.max = '2099-12'; field.placeholder = 'AAAA-MM';
  };
  function choose() {
    const kind = kinds.value;
    for (const card of cards.querySelectorAll('button')) card.setAttribute('aria-pressed', String(card.value === kind));
    fields.replaceChildren(); request.hidden = !known(FORMATS, kind);
    hint.textContent = known(FORMATS, kind) ? help[kind] : '';
    switch (kind) {
      case 'rpt.trip_logbook.pdf':
      case 'rpt.fueling_statement.pdf': {
        const start = input(fields, 'exports-period_start', 'Data inicial', 'date');
        const end = input(fields, 'exports-period_end', 'Data final', 'date');
        const asset = input(fields, 'exports-asset_id', 'ID do veículo (opcional)');
        const sync = () => {
          const series = !!(start.value || end.value || asset.value);
          start.required = end.required = series;
          end.min = start.value; start.max = end.value;
        };
        for (const f of [start,end,asset]) f.oninput = sync;
        break;
      }
      case 'fleet.asset_list.csv':
        dropdown(fields, 'exports-state', 'Situação do ativo', { '': 'Todos, exceto arquivados', ...STATES });
        dropdown(fields, 'exports-kind-filter', 'Tipo de ativo', all(KINDS));
        break;
      case 'fleet.meter_reading_list.csv':
        dropdown(fields, 'exports-state', 'Classificação', all(READINGS));
        dropdown(fields, 'exports-meter_kind', 'Tipo de medidor', all(METERS));
        input(fields, 'exports-occurred_from', 'A partir de', 'datetime-local');
        input(fields, 'exports-occurred_to', 'Antes de', 'datetime-local');
        input(fields, 'exports-asset_id', 'ID do veículo ou equipamento');
        break;
      case 'idn.employee_list.csv':
        dropdown(fields, 'exports-state', 'Situação do colaborador', all(EMPLOYEES)); break;
      case 'fin.accounting_cash.csv':
      case 'fin.accounting_competence.csv':
      case 'rpt.period_summary.pdf': {
        const summary = kind === 'rpt.period_summary.pdf';
        input(fields, 'exports-period_start', 'Data inicial', 'date', !summary);
        input(fields, 'exports-period_end', 'Data final', 'date', !summary);
        if (summary) dropdown(fields, 'exports-include_pending', 'Custos do período', { '': 'Somente aprovados', yes: 'Mostrar pendências em separado' });
        break;
      }
      case 'fiscal.entries.csv':
      case 'fiscal.income_statement.csv':
      case 'fiscal.cash.csv':
        month('exports-from', 'Primeiro mês'); month('exports-to', 'Último mês');
        break;
      case 'fiscal.archive_month.zip': {
        month('exports-month', 'Mês do recibo');
        input(fields, 'exports-day', 'Somente um dia do mês (opcional)', 'date');
        break;
      }
      case 'data.market_comparison.json':
        input(fields, 'exports-baseline', 'Código da série inicial', 'text', true);
        input(fields, 'exports-baseline_revision', 'Revisão inicial', 'number', true);
        input(fields, 'exports-reference', 'Código da série de referência', 'text', true);
        input(fields, 'exports-reference_revision', 'Revisão de referência', 'number', true);
        dropdown(fields, 'exports-fuel', 'Produto', { '': 'Selecione o produto', ...FUELS }).required = true;
        break;
    }
  }
  const c = new Reports(api, draw, lost, (blob, filename) => {
    const url = URL.createObjectURL(blob);
    const link = doc.createElement('a');
    try {
      link.href = url; link.download = filename; link.hidden = true;
      doc.body.append(link); link.click();
    } finally {
      link.remove(); browser.setTimeout(() => URL.revokeObjectURL(url), 0);
    }
  });
  let current = c.state.authority, selected = c.state.job, rows = c.state.jobs, events = c.state.events;
  function draw(state: Reports['state']) {
    const { authority, job, busy } = state;
    reports.section.hidden = !c.exports; audit.section.hidden = !c.audits;
    if (current !== authority) {
      current = authority;
      reports.company.textContent = c.exports ? authority!.organization.name : '';
      audit.company.textContent = c.audits ? authority!.organization.name : '';
      create.reset(); lookup.reset(); query.reset();
      const allowed = Object.keys(FORMATS).filter(k => c.allowed(k));
      cards.replaceChildren();
      for (const key of allowed) {
        const format = key as Format;
        if (FORMATS[format][2] !== 'application/pdf') continue;
        const card = button(cards, '', '');
        card.value = key;
        make(card, 'span', '', 'PDF', 'eyebrow');
        make(card, 'strong', '', FORMATS[format][0]);
        make(card, 'span', '', help[format], 'field-help');
        card.onclick = () => {
          kinds.value = key; choose();
          (fields.querySelector<HTMLInputElement>('input') ?? request).focus();
        };
      }
      studio.hidden = !cards.childElementCount;
      options(kinds, { '': 'Escolha o relatório', ...Object.fromEntries(allowed.map(k => [k, FORMATS[k as Format][0]])) });
      choose();
    }
    const canRequest = kinds.options.length > 1;
    create.hidden = !canRequest;
    notice.textContent = busy === 'exports' ? (c.downloading ? 'Baixando o arquivo. Pode levar até dois minutos.' : 'Consultando o servidor…') : state.message ||
      (!canRequest && c.exports ? 'O acesso atual permite consultar pedidos, mas nenhum formato de leitura está habilitado.' : '');
    retry.hidden = !c.retryable;
    next.hidden = !state.cursor || state.filter !== filter.value;
    if (rows !== state.jobs) {
      rows = state.jobs; list.replaceChildren();
      for (const row of rows) {
        const item = make(list, 'li');
        make(item, 'strong', '', FORMATS[row.kind][0]);
        make(item, 'p', '', dateTime(row.requested) + ' · ' + JOBS[row.state]);
        if (row.serial) make(item, 'p', '', 'Série · ' + row.serial, 'field-help');
        const open = button(item, '', 'Ver pedido');
        open.setAttribute('aria-label', 'Ver pedido de ' + FORMATS[row.kind][0] + ' de ' + moment(row.requested));
        open.onclick = () => { void c.read(row.id); };
      }
    }
    detail.hidden = !job;
    if (selected !== job) {
      selected = job;
      data.replaceChildren(); volumes.replaceChildren(); volumes.hidden = true; title.textContent = ''; detailHelp.textContent = '';
      verify.hidden = true; verify.onclick = null;
      if (job) {
        title.textContent = FORMATS[job.kind][0];
        pair(data, 'Situação', JOBS[job.state]); pair(data, 'Solicitado em', moment(job.requested));
        if (job.kind.startsWith('fiscal.') && job.kind.endsWith('.csv')) pair(data, 'Abrangência', companyScope);
        const params = JSON.parse(job.params);
        if (day(params.period_start) && day(params.period_end)) pair(data, 'Período', date(params.period_start) + ' a ' + date(params.period_end));
        if (typeof params.from === 'string' && typeof params.to === 'string') pair(data, 'Período', date(params.from) + ' a ' + date(params.to));
        if (day(params.day) || typeof params.month === 'string') pair(data, 'Período', date(params.day ?? params.month));
        if (job.kind === 'rpt.trip_logbook.pdf' || job.kind === 'rpt.fueling_statement.pdf') {
          if (isUuid(params.asset_id)) pair(data, 'Veículo', params.asset_id);
          if (day(params.period_start) && day(params.period_end)) {
            title.textContent = 'Índice · ' + FORMATS[job.kind][0];
            if (job.file && job.serial && c.downloadable && job.file.rows <= 200 && job.file.rows > 0) {
              volumes.hidden = false;
              const items = Object.fromEntries(Array.from({length:job.file.rows},(_,i)=>[i+1,'Volume '+(i+1)+' de '+job.file!.rows]));
              const part = dropdown(volumes, 'exports-volume', 'Até 200 registros por PDF', items);
              const issue = button(volumes, 'exports-volume-issue', 'Emitir volume');
              issue.onclick = () => {
                if (c.state.job === job && c.downloadable && !c.retryable && browser.confirm('Emitir ' + part.selectedOptions[0].textContent + ' do índice ' + job.serial + '?'))
                  void c.request(job.kind, {index_id:job.id,volume:part.value}, browser.crypto.randomUUID());
              };
            }
          } else if (isUuid(params.index_id) && Number.isSafeInteger(params.volume)) {
            pair(data, 'Volume', String(params.volume));
            volumes.hidden = false;
            button(volumes, 'exports-index', 'Voltar ao índice').onclick = () => void c.read(params.index_id);
          }
        }
        if (params.include_pending === true) pair(data, 'Custos', 'Inclui pendências em separado');
        if (job.manifest) {
          pair(data, 'Base', job.manifest.basis);
          pair(data, 'Gerado em', dateTime(job.manifest.generated));
          pair(data, 'Fuso horário da empresa', job.manifest.zone);
        }
        pair(data, 'Tentativas', job.attempts + ' de ' + job.max);
        if (job.file) {
          pair(data, 'Arquivo', bytes(job.file.size) + ' · ' + count(job.file.rows) + (day(params.period_start) && ['rpt.trip_logbook.pdf','rpt.fueling_statement.pdf'].includes(job.kind) ? job.file.rows === 1 ? ' volume' : ' volumes' : job.file.rows === 1 ? ' registro' : ' registros'));
          pair(data, 'Validade', dateTime(job.file.expires));
        }
        if (job.serial) {
          pair(data, 'Número de série', job.serial);
          const reference = '/empresas/verificar/#' + job.serial + '/1';
          verify.onclick = () => { browser.open(reference, '_blank', 'noopener,noreferrer'); };
          verify.hidden = false;
        }
        pair(data, 'ID do pedido', job.id);
        detailHelp.textContent = job.failure || (job.state === 'EXPIRED' || job.file && Date.parse(job.file.expires) <= Date.now()
          ? 'Arquivo expirado. Solicite uma nova exportação.' : job.file && !c.allowed(job.kind)
          ? 'Seu acesso atual não permite baixar este formato.' : '');
        title.focus();
      }
    }
    download.hidden = !c.downloadable; about.hidden = !c.downloadable || !job?.manifest;
    auditStatus.textContent = busy === 'audit' ? 'Pesquisando eventos…' : state.auditMessage;
    if (events !== state.events) {
      events = state.events; auditList.replaceChildren();
      for (const event of events) {
        const info = make(make(auditList, 'li'), 'details');
        make(info, 'summary', '', moment(event.at) + ' · ' + CATEGORIES[event.category] + ' · ' + auditLabel(event.action) + (event.who && ' · ' + event.who));
        const pairs = make(info, 'dl', '', '', 'record-fields');
        pair(pairs, 'Ação', event.action);
        if (event.who) pair(pairs, 'Quem executou', event.who === AUTHORS.PERSON ? AUTHORS.PERSON + '. Esta conta está sem nome no cadastro, não é desta empresa ou foi excluída.' : event.who);
        // The account of an unattended or platform entry is not its author.
        pair(pairs, event.kind === 'AUTOMATIC' || event.kind === 'PLATFORM' ? 'ID da conta relacionada' : 'ID de quem executou', event.actor);
        pair(pairs, 'Tipo de registro', event.type); pair(pairs, 'ID do registro', event.target);
        if (event.reason) pair(pairs, 'Código do motivo', event.reason);
        pair(pairs, 'ID do evento', event.id);
      }
    }
    for (const panel of [audit, reports]) {
      for (const element of panel.section.querySelectorAll<HTMLButtonElement | HTMLSelectElement | HTMLInputElement>('input,button,select')) {
        // The schedules inside this section lock their own controls.
        if (!element.closest('#schedules-panel')) element.disabled = !!busy || ((create.contains(element) || studio.contains(element)) && c.retryable);
      }
    }
  }
  kinds.onchange = choose;
  create.onsubmit = event => {
    event.preventDefault();
    if (!c.allowed(kinds.value) || c.state.busy || c.retryable) return;
    const params = readFields(fields, 'exports-');
    if (params['kind-filter']) { params.kind = params['kind-filter']; delete params['kind-filter']; }
    if (browser.confirm('Solicitar ' + FORMATS[kinds.value][0] + ' para ' + reports.company.textContent + '?')) {
      void c.request(kinds.value, params, browser.crypto.randomUUID());
    }
  };
  lookup.onsubmit = event => { event.preventDefault(); void c.list(filter.value); };
  filter.onchange = () => { next.hidden = !c.state.cursor || filter.value !== c.state.filter; };
  next.onclick = () => { void c.next(); };
  retry.onclick = () => { void c.retry(); };
  refresh.onclick = () => { if (c.state.job) void c.read(c.state.job.id); };
  download.onclick = () => { void c.download(); };
  about.onclick = () => { c.saveManifest(); };
  query.onsubmit = event => { event.preventDefault(); void c.audit(readFields(grid, 'audit-')); };
  reset.onclick = () => { query.reset(); void c.audit(readFields(grid, 'audit-')); };
  return c;
}
