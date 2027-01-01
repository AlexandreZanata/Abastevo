import type { Connections } from './connections.js';
import { canReplace, coverage, normalize, reception, trackerIssue, type Tracker, type Vehicle } from './trackers.js';
import { reviewBox } from './dispatchreview.js';
import { moment } from './format.js';

const installation = {
  covered: 'Com conexão ativa', pending: 'Ativação pendente', missing: 'Sem rastreador', unknown: 'A conferir',
};
const signals = {
  recent: 'No intervalo', late: 'Acima do intervalo', never: 'Sem recepção', clock: 'Confira o relógio', inactive: 'Conexão inativa',
};
const caption = (v: Vehicle) => [v.name, v.fleet_number, v.plate].filter(Boolean).join(' · ');

export function mountTrackers(parent: HTMLElement, browser: Window, source: Connections) {
  const doc = parent.ownerDocument;
  const make = <T extends keyof HTMLElementTagNameMap>(container: HTMLElement, tag: T, text = '', style = '', id = '') => {
    const el = doc.createElement(tag);
    el.textContent = text;
    if (style) el.className = style;
    if (id) el.id = 'trackers-' + id;
    container.append(el);
    return el;
  };
  const action = (container: HTMLElement, title: string, id: string, click: () => void, full = '') => {
    const button = make(container, 'button', title, 'button-quiet', id);
    button.type = 'button'; button.onclick = click;
    if (full) button.setAttribute('aria-label', full);
    return button;
  };
  const field = <T extends 'input'|'select'>(parent: HTMLElement, type: T, id: string, title: string) => {
    const label = make(parent, 'label', title);
    const el = make(label, type, '', '', id);
    el.autocomplete = 'off';
    label.htmlFor = el.id;
    return el;
  };
  const option = (list: HTMLSelectElement, value: string, title: string) => {
    make(list, 'option', title).value = value;
  };

  const panel = make(parent, 'section', '', '', 'panel');
  panel.hidden = true;
  panel.setAttribute('aria-labelledby', 'trackers-title');
  const bar = make(panel, 'div', '', 'section-heading');
  make(bar, 'h3', 'Rastreadores GPS', '', 'title');
  const load = action(bar, 'Consultar rastreadores', 'load', () => void source.loadTrackers());
  const note = make(panel, 'p', 'Vincule o aparelho a um veículo ativo e confira a última transmissão aceita.', 'field-help');
  const board = make(panel, 'div', '', '', 'board');
  board.hidden = true;
  const summary = make(board, 'dl', '', '', 'summary');
  const completeness = make(board, 'p', '', 'field-help', 'scope');
  const controls = make(board, 'div', '', 'state-actions');
  const add = action(controls, 'Cadastrar rastreador', 'add', () => open());
  add.className = 'button-primary';
  const tab = action(controls, 'Ver cobertura', 'coverage', () => changeView(!byVehicle));
  const fold = action(controls, 'Recolher lista', 'fold', () => expand(results.hidden === true));
  const fleet = make(controls, 'a', 'Abrir frota', 'button-quiet', 'fleet');
  fleet.href = '#fleet';
  const map = make(controls, 'a', 'Abrir mapa', 'button-quiet', 'map');
  map.href = '#ops';

  const form = make(board, 'form', '', 'delivery-card', 'form');
  form.hidden = true; form.autocomplete = 'off';
  form.setAttribute('aria-labelledby', 'trackers-form-title');
  const quality = reviewBox(form, 'trackers-quality', 'Comparar qualidade do sinal',
    'Selecione até 10 veículos da lista carregada. Comparamos os envios esperados na mesma janela, só durante viagens com GPS preciso autorizado e conexão ativa. Pausas ficam de fora.');
  const hours = quality.select('hours', 'Período', {'1':'1 hora', '8':'8 horas', '24':'24 horas', '168':'7 dias'});
  hours.value = '24';
  const end = field(quality.controls, 'input', 'until', 'Até (horário local, em branco para agora)');
  end.type = 'datetime-local';
  const choose = make(quality.box, 'div', '', 'capacity-select', 'compare-vehicles');
  choose.setAttribute('role', 'group'); choose.setAttribute('aria-label', 'Veículos e provedores');
  quality.actions.before(choose);
  const picks = () => Array.from(choose.querySelectorAll<HTMLInputElement>('input:checked'), input => input.value);
  const clearComparison = () => { source.clearQuality(); quality.clear(); };
  const compare = quality.action(quality.actions, 'Comparar sinal', () => {
    const selected = picks();
    const until = end.value ? Date.parse(end.value) : Date.now();
    clearComparison();
    if (!selected.length || selected.length > 10) {
      quality.status.textContent = 'Escolha de 1 a 10 veículos para comparar.'; choose.querySelector('input')?.focus(); return;
    }
    if (!end.validity.valid || !Number.isFinite(until) || until > Date.now()) {
      quality.status.textContent = 'Confira o horário final. Ele não pode ficar no futuro.'; end.focus(); return;
    }
    quality.status.textContent = 'Consultando envios aceitos…';
    void source.compareQuality(selected, Number(hours.value), until);
  });
  hours.onchange = end.oninput = end.onchange = clearComparison;
  const clearPicks = quality.action(quality.actions, 'Limpar seleção', () => {
    for (const box of choose.querySelectorAll('input')) box.checked = false;
    clearComparison(); choose.querySelector('input')?.focus();
  });
  function renderQuality() {
    quality.clear();
    if (!current || !current.items.length) {
      quality.show(false); end.value = ''; hours.value = '24'; choose.replaceChildren(); return;
    }
    quality.show(true);
    const initial = !choose.querySelector('input');
    const selected = new Set(picks());
    choose.replaceChildren();
    for (const [i,t] of current.items.entries()) {
      const line = make(choose, 'label');
      const box = make(line, 'input');
      box.type = 'checkbox'; box.value = t.asset_id;
      box.checked = initial ? i < 10 : selected.has(t.asset_id);
      make(line, 'span', t.asset_label + ' · ' + t.provider);
      box.onchange = () => {
        clearComparison();
        if (picks().length > 10) {
          box.checked = false; quality.status.textContent = 'Desmarque um veículo para incluir outro.';
        } else quality.status.textContent = picks().length + ' de 10 selecionados.';
      };
    }
    const sample = current.quality;
    if (!sample) return;
    quality.status.textContent = moment(sample.starts_at) + ' a ' + moment(sample.ends_at) + (sample.rows.length ?
      ' · Cada intervalo com envio conta uma vez. A cobertura exige ao menos dois intervalos recebidos.' :
      ' · Nenhum rastreador no período.');
    const seconds = (ms: number) => (ms / 1000).toLocaleString('pt-BR', {maximumFractionDigits: 3}) + ' s';
    for (const q of sample.rows) {
      const ratio = q.coverage_permille === null ? 'Amostra insuficiente' :
        (q.coverage_permille / 10).toLocaleString('pt-BR') + '% de cobertura';
      const row = quality.row(q.asset_label + ' · ' + q.provider, ratio);
      make(row, 'p', q.expected ? q.received + ' de ' + q.expected + ' intervalos com sinal · ' + q.missing + ' sem envio' :
        'Sem intervalo ativo registrado no período.');
      if (q.mean_delay_ms !== null && q.peak_delay_ms !== null) {
        make(row, 'p', q.samples + ' amostras · Atraso médio de ' + seconds(q.mean_delay_ms) + ' · Máximo de ' + seconds(q.peak_delay_ms), 'field-help');
      }
    }
  }
  const heading = make(form, 'h4', '', '', 'form-title');
  const inputs = make(form, 'div', '', 'field-grid');
  const asset = field(inputs, 'select', 'asset', 'Veículo ativo');
  const label = field(inputs, 'input', 'label', 'Nome do rastreador');
  const provider = field(inputs, 'input', 'provider', 'Código do provedor');
  const device = field(inputs, 'input', 'device', 'Código do aparelho');
  const seconds = field(inputs, 'input', 'seconds', 'Intervalo esperado em segundos');
  for (const input of [asset, label, provider, device, seconds]) input.required = true;
  for (const input of [label, provider, device]) input.spellcheck = false;
  label.maxLength = 100;
  provider.maxLength = device.maxLength = 64;
  provider.pattern = '[a-z][a-z0-9]*(-[a-z0-9]+)*';
  device.pattern = '[A-Za-z0-9][A-Za-z0-9._\\-]*';
  seconds.type = 'number'; seconds.min = '3'; seconds.max = '3600'; seconds.step = '1';
  const additional = action(inputs, 'Carregar mais veículos', 'more-options', () => void source.loadTrackers('vehicles'));
  const binding = make(form, 'p', '', 'field-help', 'binding');
  make(form, 'p', 'Use os códigos fornecidos pelo integrador. Nunca informe senhas ou chaves. O intervalo de 3 a 3.600 segundos serve para conferir a recepção. Ele não altera a frequência do aparelho.', 'field-help');
  const error = make(form, 'p', '', 'form-error'); error.setAttribute('role', 'alert');
  const actions = make(form, 'div', '', 'state-actions');
  const save = make(actions, 'button', 'Salvar rastreador', 'button-primary', 'save');
  save.type = 'submit';
  action(actions, 'Cancelar', 'cancel', () => { close(); (add.hidden ? tab : add).focus(); });

  const results = make(board, 'div', '', '', 'results');
  fold.setAttribute('aria-controls', results.id);
  const filters = make(results, 'div', '', 'field-grid');
  const search = field(filters, 'input', 'search', 'Buscar nos itens carregados');
  search.type = 'search'; search.maxLength = 160; search.placeholder = 'Veículo, aparelho ou provedor';
  const filter = field(filters, 'select', 'filter', 'Recepção');
  const status = make(results, 'p', '', 'field-help', 'status'); status.setAttribute('role', 'status');
  const list = make(results, 'ul', '', 'record-list', 'list');
  const pager = make(results, 'div', '', 'state-actions');
  const more = action(pager, 'Carregar mais rastreadores', 'more', () => void source.loadTrackers('trackers'));
  const next = action(pager, 'Carregar mais veículos', 'next', () => void source.loadTrackers('vehicles'));
  let selected: Tracker | undefined, byVehicle = false;
  let current = source.state.board, saved = source.state.saved;
  let replacing = false, submitting = false;

  function close() {
    selected = undefined; replacing = submitting = false; form.reset(); form.hidden = true;
    error.textContent = heading.textContent = binding.textContent = '';
    asset.replaceChildren();
  }

  function vehicles(preset: string) {
    asset.replaceChildren();
    option(asset, '', 'Selecione um veículo');
    const board = source.state.board;
    if (!board) return;
    const bound = new Set(board.items.filter(t => t !== selected).map(t => t.asset_id));
    for (const vehicle of board.vehicles) if (!bound.has(vehicle.id)) option(asset, vehicle.id, caption(vehicle));
    if (selected && !board.vehicles.some(v => v.id === selected?.asset_id)) {
      option(asset, selected.asset_id, selected.asset_label);
    }
    asset.value = preset;
    additional.hidden = !board.nextVehicles || !!selected?.connection;
  }

  function open(row?: Tracker, preselect = '', replace = false) {
    if (!current || source.locked) return;
    close();
    selected = row; replacing = replace;
    form.hidden = false;
    save.textContent = replace ? 'Confirmar substituição' : 'Salvar rastreador';
    heading.textContent = replace ? 'Substituir aparelho de ' + row?.label : row ? 'Editar ' + row.label : 'Cadastrar rastreador';
    vehicles(row?.asset_id ?? preselect);
    asset.disabled = provider.readOnly = !!row?.connection;
    device.readOnly = !replace && !!row?.connection;
    asset.dataset.bound = String(asset.disabled);
    label.value = row?.label ?? '';
    device.value = replace ? '' : row?.device_code ?? '';
    provider.value = row?.provider ?? '';
    seconds.value = row ? String(row.expected_seconds) : '3';
    binding.textContent = replace ?
      'Informe o novo código. O aparelho ' + row?.device_code + ' sairá da lista e a conexão permanecerá desativada.' : row?.connection ?
      'O vínculo protege o veículo e os códigos. Você pode ajustar o nome e o intervalo.' :
      'O provedor usa letras minúsculas, números e hífens. O código do aparelho também aceita maiúsculas, ponto e sublinhado. A ativação depende da aprovação do provedor para este veículo.';
    (replace ? device : asset.value ? label : asset).focus();
  }

  form.oninput = () => { error.textContent = ''; };
  form.onsubmit = event => {
    event.preventDefault();
    if (!source.hardware || source.locked || !current) return;
    const draft = { asset_id: asset.value, label: label.value.trim(), provider: provider.value.trim(),
      device_code: device.value.trim(), expected_seconds: seconds.valueAsNumber };
    const issue = trackerIssue(current, draft, selected, replacing);
    if (issue) { error.textContent = issue; return; }
    const company = source.state.authority?.organization.name;
    const prompt = replacing ? 'Substituir ' + selected?.device_code + ' por ' + draft.device_code : 'Salvar “' + draft.label + '” · ' + draft.provider + ' · ' + draft.device_code + (selected ? '' : ' e vincular se já houver conexão aprovada');
    if (browser.confirm(prompt + ' para ' + asset.selectedOptions[0]?.textContent + ' em ' + company + '?')) {
      submitting = true;
      void source.saveTracker(draft, browser.crypto.randomUUID(), selected, replacing);
    }
  };
  function expand(open: boolean) {
    results.hidden = !open;
    fold.textContent = open ? 'Recolher lista' : 'Expandir lista';
    fold.setAttribute('aria-expanded', String(open));
  }
  function changeView(fleet: boolean) {
    expand(true);
    byVehicle = fleet;
    tab.textContent = fleet ? 'Ver rastreadores' : 'Ver cobertura';
    search.value = '';
    filter.replaceChildren();
    filter.parentElement!.firstChild!.textContent = fleet ? 'Cobertura do veículo' : 'Recepção';
    option(filter, '', fleet ? 'Todos os veículos' : 'Todas as situações');
    for (const [key, value] of Object.entries(fleet ? installation : signals)) option(filter, key, value);
    renderRows();
  }

  function card(t: Tracker, row: HTMLLIElement) {
    const c = t.connection;
    const link = t.binding_token ? 'Pronto para vincular' : !c ? 'Aguardando aprovação' : !c.current ? 'Aprovação vencida' : c.state === 'CONFIGURED' ?
      'Pronto para ativar' : c.state === 'DISABLED' ? 'Desativado' : c.state === 'DEGRADED' ? 'Com falhas' : 'Ativo';
    const state = reception(t);
    const top = make(row, 'div', '', 'tracker-head');
    make(top, 'strong', t.label + ' · ' + t.asset_label);
    make(top, 'span', link, 'tracker-state').dataset.state = state;
    make(row, 'p', t.provider + ' · ' + t.device_code + ' · Intervalo de ' + t.expected_seconds + ' s', 'field-help');
    if (t.binding_token) make(row, 'p', 'Aprovação disponível. Confira os dados antes de confirmar.');
    else if (!c?.current) make(row, 'p', 'Após a aprovação pelo integrador, atualize a lista para confirmar o vínculo.');
    else if (state !== 'inactive') {
      const received = t.last_received_at ? ' · Último lote aceito em ' + moment(t.last_received_at) : '';
      make(row, 'p', signals[state] + received + ' · Consulta em ' + moment(new Date(t.checked).toISOString()));
    }
    const buttons = make(row, 'div', '', 'state-actions');
    if (t.binding_token) action(buttons, 'Confirmar vínculo', '', () => {
      if (!source.locked && browser.confirm(`Confirmar vínculo do aparelho ${t.device_code} ao veículo ${t.asset_label} pelo provedor ${t.provider} em ${source.state.authority?.organization.name}? A conexão manterá o estado atual.`)) {
        void source.confirmTracker(t, browser.crypto.randomUUID());
      }
    }, 'Confirmar vínculo de ' + t.label);
    action(buttons, 'Editar', '', () => open(t), 'Editar ' + t.label);
    if (!c) return;
    if (canReplace(t)) action(buttons, 'Substituir aparelho', '', () => open(t, '', true), 'Substituir aparelho de ' + t.label);
    if (state !== 'inactive') action(buttons, 'Conferir sinal', '', () => void source.probeTracker(t), 'Conferir sinal de ' + t.label);
    for (const method of ['activate', 'disable'] as const) {
      if (!source.permits(c, method)) continue;
      const verb = method === 'activate' ? 'Ativar' : 'Desativar';
      action(buttons, verb, '', () => {
        if (!source.locked && browser.confirm(verb + ' o rastreador “' + t.label + '” de ' + t.asset_label +
          ' em ' + source.state.authority?.organization.name + '?')) void source.set(c.id, method, browser.crypto.randomUUID());
      }, verb + ' ' + t.label);
    }
  }

  function renderRows() {
    list.replaceChildren();
    if (!current) return;
    const query = normalize(search.value);
    const indexed = new Map(current.vehicles.map(v => [v.id,caption(v)]));
    const matches = (state: string, values: string[]) => (!filter.value || filter.value === state) &&
      normalize(values.join(' ')).includes(query);
    if (byVehicle) {
      for (const { tracker, vehicle, state } of coverage(current)) {
        if (!matches(state, [caption(vehicle), tracker?.device_code ?? '', tracker?.provider ?? '', tracker?.label ?? ''])) continue;
        const row = make(list, 'li');
        make(row, 'strong', caption(vehicle));
        make(row, 'p', [installation[state], tracker?.label, tracker?.provider].filter(Boolean).join(' · '));
        if (tracker) action(row, 'Editar rastreador', '', () => open(tracker), 'Editar rastreador de ' + vehicle.name);
        else if (state === 'missing') action(row, 'Cadastrar rastreador', '', () => open(undefined,vehicle.id), 'Cadastrar para ' + vehicle.name);
      }
    } else {
      for (const t of current.items) {
        if (matches(reception(t), [t.label, t.asset_label, indexed.get(t.asset_id) ?? '', t.provider, t.device_code])) card(t, make(list, 'li'));
      }
    }
    const count = list.children.length;
    status.textContent = !current.vehicles.length && !current.items.length ?
      'Nenhum veículo ativo. Consulte a frota para verificar os cadastros.' : count ? (byVehicle ? 'Veículos exibidos · ' : 'Rastreadores exibidos · ') + count :
      query || filter.value ? 'Nenhum resultado nos itens carregados.' :
      byVehicle ? 'Nenhum veículo ativo encontrado.' : 'Ainda não há rastreadores. Selecione um veículo ativo para cadastrar.';
  }
  filter.onchange = search.oninput = renderRows;
  changeView(false);

  return () => {
    const state = source.state;
    panel.hidden = !source.hardware;
    const nextBoard = state.board;
    compare.disabled = clearPicks.disabled = hours.disabled = end.disabled = source.locked;
    for (const box of choose.querySelectorAll('input')) box.disabled = source.locked;
    note.hidden = !!nextBoard;
    board.hidden = !nextBoard;
    map.hidden = !state.authority?.permissions?.includes('gps.location.read_live');
    load.textContent = nextBoard ? 'Atualizar rastreadores' : 'Consultar rastreadores';
    if (!nextBoard) {
      saved = ''; current = null; renderQuality(); close(); changeView(false); summary.replaceChildren();
      status.textContent = completeness.textContent = '';
      return;
    }
    if (current !== nextBoard) {
      current = nextBoard; renderQuality();
      const rows = coverage(current);
      add.hidden = !current.nextVehicles && rows.every(r => !!r.tracker);
      fleet.hidden = !add.hidden;
      fold.hidden = !rows.length && !current.items.length;
      if (fold.hidden) expand(true);
      summary.replaceChildren();
      for (const [title, count] of [
        ['Veículos ativos', rows.length],
        ['Com conexão ativa', rows.filter(r => r.state === 'covered').length],
        ['Ativação pendente', rows.filter(r => r.state === 'pending').length],
        ['Sem rastreador', current.cursor ? '—' : rows.filter(r => r.state === 'missing').length],
      ] as const) {
        const metric = make(summary, 'div');
        make(metric, 'dt', title); make(metric, 'dd', String(count));
      }
      completeness.textContent = [current.nextVehicles ? 'Totais dos veículos carregados.' : 'Veículos ativos da empresa.',
        current.cursor ? 'Carregue os demais rastreadores antes de concluir que falta um aparelho.' : '',
        'O sinal considera lotes aceitos em viagem autorizada. Uma pausa pode interromper os envios.'].filter(Boolean).join(' ');
      more.hidden = !current.cursor;
      next.hidden = !current.nextVehicles;
      if (saved !== state.saved) {
        saved = state.saved; close(); changeView(false);
      } else {
        if (selected && !current.items.includes(selected)) close();
        if (!form.hidden) vehicles(asset.value);
        renderRows();
      }
    }
    if (submitting) {
      error.textContent = state.busy ? '' : state.message;
      if (!state.busy) submitting = false;
    }
  };
}
