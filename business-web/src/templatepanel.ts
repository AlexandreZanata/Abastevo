import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { CONTEXTS, MATCHES, MODES, STATES, TARGETS, Templates, type Item } from './templates.js';

const validity = (s: number) => [Math.floor(s / 3600) + ' h', Math.floor(s / 60) % 60 ? Math.floor(s / 60) % 60 + ' min' : '', s % 60 ? s % 60 + ' s' : ''].filter(Boolean).join(' ');
const level = (v: Item) => v.critical ? 'Crítico' : v.optional ? 'Opcional' : 'Obrigatório';
const blank = (): Item => ({ label: '', critical: false, optional: false, photo_on_not_ok: false });

export function mountTemplatePanel(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const el = <T extends HTMLElement = HTMLElement>(id: string) => doc.getElementById('templates-' + id) as T;
  const input = (id: string) => el<HTMLInputElement>(id);
  const select = (id: string) => el<HTMLSelectElement>(id);
  const node = <T extends keyof HTMLElementTagNameMap>(tag: T, text: string) => {
    const n = doc.createElement(tag); n.textContent = text; return n;
  };
  const option = (value: string, text: string) => {
    const n = node('option', text); n.value = value; return n;
  };
  // Build the private controls locally. The shared public shell carries only
  // the heading and stays within its independent compressed-size budget.
  const panel = el('panel');
  const make = <K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, id: string, label = '', style = '') => {
    const n = node(tag, label);
    if (id) n.id = 'templates-' + id;
    if (style) n.className = style;
    parent.append(n); return n;
  };
  const area = (parent: HTMLElement, style: string) => make(parent, 'div', '', '', style);
  const form = (parent: HTMLElement, id: string, style = '') => {
    const f = make(parent, 'form', id, '', style); f.setAttribute('autocomplete', 'off'); return f;
  };
  const control = (parent: HTMLElement, id: string, label: string, submit = false) => {
    const b = make(parent, 'button', id, label, submit ? 'button-primary' : 'button-quiet');
    b.type = submit ? 'submit' : 'button'; return b;
  };
  const dropdown = (parent: HTMLElement, id: string, title: string, values: Record<string, string>) => {
    const field = area(parent, '');
    make(field, 'label', '', title).htmlFor = 'templates-' + id;
    const list = make(field, 'select', id); list.required = true;
    for (const [key, text] of Object.entries(values)) list.append(option(key, text));
  };
  const number = (parent: HTMLElement, id: string, title: string, min: number, max: number) => {
    const field = area(parent, '');
    make(field, 'label', '', title).htmlFor = 'templates-' + id;
    const n = make(field, 'input', id); n.type = 'number'; n.required = true; n.min = String(min); n.max = String(max);
  };
  function buildControls() {
    const actions = area(panel, 'state-actions');
    control(actions, 'load', 'Consultar modelos'); control(actions, 'new', 'Criar modelo').className = 'button-primary';
    const status = make(panel, 'p', 'status'); status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
    control(panel, 'retry', 'Tentar novamente');
    make(panel, 'ul', 'list', '', 'record-list').setAttribute('aria-label', 'Modelos de checklist');
    control(panel, 'next', 'Próxima página de modelos');
    const detail = make(panel, 'section', 'detail', '', 'employee-detail');
    detail.setAttribute('aria-labelledby', 'templates-heading');
    make(detail, 'h3', 'heading').tabIndex = -1; make(detail, 'p', 'summary');
    make(detail, 'ol', 'items', '', 'record-list').setAttribute('aria-label', 'Itens desta versão');
    const manage = area(detail, 'state-actions');
    control(manage, 'current', 'Ver versão atual'); control(manage, 'publish', 'Preparar nova versão');
    control(manage, 'policy', 'Alterar política'); control(manage, 'archive', 'Arquivar modelo');
    const versions = form(detail, 'version-form', 'inline-form');
    number(versions, 'version', 'Versão anterior', 1, 1); control(versions, 'version-load', 'Consultar versão', true);
    const edit = form(panel, 'editor', 'employee-detail'); edit.hidden = true;
    make(edit, 'h3', 'edit-title').tabIndex = -1;
    const definition = make(edit, 'fieldset', 'definition');
    make(definition, 'legend', '', 'Quando e onde usar');
    const grid = area(definition, 'field-grid'), name = area(grid, '');
    make(name, 'label', '', 'Nome do modelo').htmlFor = 'templates-name';
    const field = make(name, 'input', 'name'); field.required = true; field.maxLength = 160;
    dropdown(grid, 'context', 'Momento da inspeção', { '': 'Escolha o momento', ...CONTEXTS });
    dropdown(grid, 'target', 'Abrangência', { '': 'Escolha a abrangência', ...TARGETS });
    const scope = make(definition, 'div', 'scope');
    make(scope, 'p', '', 'Selecione até 100 opções. As categorias são obtidas da frota disponível para consulta.', 'field-help');
    make(scope, 'div', 'targets', '', 'record-list'); control(scope, 'more-targets', 'Carregar mais opções');
    make(definition, 'h4', '', 'Itens da inspeção');
    make(definition, 'p', '', 'Insira de 1 a 40 itens na ordem da inspeção. Só itens opcionais aceitam a resposta “Não se aplica”.', 'field-help');
    make(definition, 'div', 'rows', '', 'record-list'); control(definition, 'add', 'Adicionar item');
    const rule = make(edit, 'fieldset', 'rule');
    make(rule, 'legend', '', 'Política para falha em item crítico');
    dropdown(rule, 'mode', 'Ao encontrar um problema crítico', { BLOCK: 'Bloquear o uso', WARN: 'Alertar e exigir ciência' });
    make(rule, 'p', '', 'O checklist pode valer de 1 a 72 horas. A política passa a valer na confirmação do servidor.', 'field-help');
    const validity = area(rule, 'field-grid');
    number(validity, 'hours', 'Horas de validade', 1, 72); number(validity, 'minutes', 'Minutos adicionais', 0, 59);
    number(validity, 'seconds', 'Segundos adicionais', 0, 59);
    const save = area(edit, 'state-actions');
    control(save, 'save', 'Criar e publicar', true); control(save, 'cancel', 'Cancelar edição');
    const fleet = make(panel, 'section', 'fleet', '', 'employee-detail');
    make(fleet, 'h3', 'lookup-title', 'Qual checklist se aplica?'); fleet.setAttribute('aria-labelledby', 'templates-lookup-title');
    control(fleet, 'fleet-load', 'Consultar veículos e equipamentos');
    const lookup = form(fleet, 'lookup'), choices = area(lookup, 'field-grid');
    dropdown(choices, 'asset', 'Veículo ou equipamento', {}); dropdown(choices, 'when', 'Momento a consultar', CONTEXTS);
    control(lookup, 'more-assets', 'Mais veículos e equipamentos'); control(lookup, 'apply', 'Ver checklist aplicável', true);
    make(fleet, 'div', 'match').setAttribute('role', 'status');
  }
  buildControls();
  const c = new Templates(api, draw, lost);
  const editor = el<HTMLFormElement>('editor');
  let mode: 'create' | 'publish' | 'policy' = 'create';
  let current = c.state.detail, directory = c.state.assets;
  function close() {
    editor.reset(); editor.hidden = true;
    el('rows').replaceChildren(); el('targets').replaceChildren(); el('edit-title').textContent = '';
  }
  function button(text: string, handler: () => void) {
    const b = node('button', text); b.className = 'button-quiet'; b.type = 'button'; b.onclick = handler; return b;
  }
  function rows(items: Item[], focus?: number) {
    const list = el('rows'); list.replaceChildren();
    items.forEach((item, i) => {
      const position = i + 1, group = node('fieldset', '');
      group.append(node('legend', 'Item ' + position));
      const name = doc.createElement('input'), label = node('label', 'O que verificar');
      name.type = 'text'; name.id = 'templates-item-' + position; name.value = item.label;
      name.required = true; name.maxLength = 240; label.htmlFor = name.id;
      const kind = doc.createElement('select'), kindLabel = node('label', 'Exigência');
      kind.id = 'templates-level-' + position; kindLabel.htmlFor = kind.id;
      kind.append(option('REQUIRED', 'Obrigatório'), option('OPTIONAL', 'Opcional'), option('CRITICAL', 'Crítico'));
      kind.value = item.critical ? 'CRITICAL' : item.optional ? 'OPTIONAL' : 'REQUIRED';
      const photo = doc.createElement('input'), photoLabel = node('label', 'Exigir foto em caso de problema');
      photo.id = 'templates-photo-' + position; photo.type = 'checkbox'; photo.checked = item.photo_on_not_ok;
      photoLabel.htmlFor = photo.id; photoLabel.className = 'check-label'; photoLabel.prepend(photo);
      // B-BR-EMP-439: without the run-photo channel the phone cannot finish this item as not OK.
      const limit = node('p', 'O app ainda não envia fotos de checklist. Com esta opção, o motorista não consegue concluir este item como Não OK.');
      limit.id = photo.id + '-limit'; limit.className = 'field-help'; limit.hidden = !photo.checked;
      photo.setAttribute('aria-describedby', limit.id);
      photo.onchange = () => { limit.hidden = !photo.checked; };
      if (c.state.authority?.organization.dataMode === 'PILOT') {
        photoLabel.hidden = limit.hidden = true;
        photo.checked = false;
      }
      group.append(label, name, kindLabel, kind, photoLabel, limit);
      const controls = node('div', ''); controls.className = 'state-actions';
      function move(destination: number) {
        const all = readRows();
        const removed = all.splice(i, 1)[0];
        if (destination >= 0) all.splice(destination, 0, removed);
        rows(all, destination < 0 ? Math.min(position, all.length) : destination + 1);
      }
      if (i > 0) controls.append(button('Subir item ' + position, () => move(i - 1)));
      if (position < items.length) controls.append(button('Descer item ' + position, () => move(i + 1)));
      if (items.length > 1) controls.append(button('Remover item ' + position, () => move(-1)));
      group.append(controls); list.append(group);
    });
    el('add').hidden = items.length >= 40;
    if (focus) input('item-' + focus).focus();
  }
  function readRows(): Item[] {
    return Array.from(el('rows').children, (_, i) => {
      const n = i + 1, kind = select('level-' + n).value;
      return { label: input('item-' + n).value, critical: kind === 'CRITICAL', optional: kind === 'OPTIONAL',
        photo_on_not_ok: c.state.authority?.organization.dataMode !== 'PILOT' && input('photo-' + n).checked };
    });
  }
  const checked = () => Array.from(el('targets').querySelectorAll<HTMLInputElement>('input:checked'), n => n.value);
  function targets(selected: string[] = []) {
    const kind = select('target').value;
    const group = el('targets'); group.replaceChildren();
    el('scope').hidden = kind !== 'CATEGORIES' && kind !== 'ASSETS';
    if (el('scope').hidden) return;
    const options = new Map<string, string>();
    for (const a of directory) {
      if (kind === 'CATEGORIES') options.set(a.category, a.categoryName);
      else if (a.eligible) options.set(a.id, a.name);
    }
    for (const id of selected) if (!options.has(id)) options.set(id, 'Referência ' + id);
    if (!options.size) group.append(node('p', 'Nenhuma opção nesta consulta.'));
    for (const [id, text] of options) {
      const box = doc.createElement('input'); box.type = 'checkbox'; box.value = id; box.checked = selected.includes(id);
      const label = node('label', text); label.className = 'check-label'; label.prepend(box); group.append(label);
    }
  }
  function begin(edit: typeof mode) {
    if (c.locked || !c.manage || edit !== 'create' && !c.editable) return;
    close(); mode = edit;
    const prior = edit === 'create' ? null : current;
    editor.hidden = false;
    el('edit-title').textContent = edit === 'create' ? 'Criar modelo de checklist' :
      (edit === 'publish' ? 'Publicar nova versão de ' : 'Alterar política de ') + prior!.selected_version.name;
    el('save').textContent = edit === 'create' ? 'Criar e publicar' : edit === 'publish' ? 'Publicar versão' : 'Salvar política';
    el('definition').hidden = edit === 'policy'; el('rule').hidden = edit === 'publish';
    input('name').value = prior?.selected_version.name ?? ''; select('context').value = prior?.context ?? '';
    select('target').value = prior?.selected_version.target_kind ?? '';
    const seconds = prior?.policy.validity_seconds ?? 43200;
    input('hours').value = String(Math.floor(seconds / 3600)); input('minutes').value = String(Math.floor(seconds / 60) % 60);
    input('seconds').value = String(seconds % 60); select('mode').value = prior?.policy.mode ?? 'BLOCK';
    if (edit !== 'policy') {
      rows(prior?.selected_version.items ?? [blank()]); targets(prior?.selected_version.target_ids);
      if (!el('scope').hidden && !c.state.directoryLoaded) void c.directory();
    }
    controls(); el('edit-title').focus();
  }
  function controls() {
    for (const n of el('panel').querySelectorAll<HTMLInputElement>('input,select,button')) n.disabled = c.locked;
    select('context').disabled = c.locked || mode !== 'create';
    el<HTMLFieldSetElement>('definition').disabled = mode === 'policy';
    el<HTMLFieldSetElement>('rule').disabled = mode === 'publish';
    el<HTMLButtonElement>('retry').disabled = !c.retryable;
    for (const o of select('target').options) if (o.value === 'ASSETS' || o.value === 'CATEGORIES') o.disabled = !c.readFleet && o.value !== select('target').value;
  }
  function showItems(list: HTMLElement, items: Item[]) {
    list.replaceChildren(...items.map((it, i) => node('li', (i + 1) + '. ' + it.label + ' · ' + level(it) + (it.photo_on_not_ok ? ' · Foto se houver problema' : ''))));
  }
  function draw() {
    const s = c.state, d = s.detail, changed = current !== d;
    current = d;
    if (changed || !s.authority || s.phase === 'idle') close();
    el('panel').hidden = !s.authority;
    el('company').textContent = s.authority?.organization.name ?? '';
    el('load').hidden = el('new').hidden = !c.manage;
    el('fleet').hidden = !c.readFleet;
    el('status').textContent = s.phase === 'loading' ? 'Aguardando o servidor…' : s.message;
    el('retry').hidden = !c.retryable; el('next').hidden = !s.cursor;
    el('list').replaceChildren();
    for (const row of s.items) {
      const li = node('li', '');
      li.append(node('p', [CONTEXTS[row.context], TARGETS[row.target_kind], STATES[row.state], 'Versão ' + row.version].join(' · ')),
        button('Abrir ' + row.name, () => { close(); void c.open(row.id); }));
      el('list').append(li);
    }
    el('detail').hidden = !d;
    el('heading').textContent = el('summary').textContent = '';
    el('items').replaceChildren();
    if (d) {
      const v = d.selected_version, p = d.policy;
      el('heading').textContent = v.name + ' · versão ' + v.version + ' de ' + d.version;
      const labels = v.target_ids.map(id => {
        const a = directory.find(row => v.target_kind === 'ASSETS' ? row.id === id : row.category === id);
        return a ? v.target_kind === 'ASSETS' ? a.name : a.categoryName : 'Referência ' + id.slice(-8);
      });
      el('summary').textContent = [CONTEXTS[d.context], STATES[d.state], TARGETS[v.target_kind], labels.join(', '),
        'Publicada em ' + dateTime(v.published_at), 'Política atual ' + p.revision, MODES[p.mode], validity(p.validity_seconds),
        'Vigente desde ' + dateTime(p.effective_at), d.archived ? 'Arquivado em ' + dateTime(d.archived) : ''].filter(Boolean).join(' · ');
      showItems(el('items'), v.items);
      el('publish').hidden = el('policy').hidden = el('archive').hidden = !c.editable;
      el('version-form').hidden = d.version <= 1;
      input('version').max = String(d.version - 1);
      if (changed) { input('version').value = String(Math.max(1, v.version - 1)); el('heading').focus(); }
    } else input('version').value = '';
    el('lookup').hidden = !s.directoryLoaded;
    el('more-assets').hidden = el('more-targets').hidden = !s.nextAsset;
    if (directory !== s.assets) {
      directory = s.assets;
      const selected = select('asset').value;
      select('asset').replaceChildren(option('', 'Selecione o veículo'), ...directory.map(a => option(a.id, a.name)));
      select('asset').value = selected; targets(checked());
    }
    const match = s.match, result = el('match'); result.replaceChildren();
    if (match) {
      select('asset').value = match.asset; select('when').value = match.context;
      result.append(node('p', [directory.find(a => a.id === match.asset)?.name, CONTEXTS[match.context], MATCHES[match.match], dateTime(match.evaluated)].join(' · ')));
      if (match.required) {
        const list = node('ol', ''); list.className = 'record-list'; showItems(list, match.items);
        result.append(node('strong', [match.name, 'Versão ' + match.version, MODES[match.policy.mode], validity(match.policy.validity_seconds)].join(' · ')), list);
      }
    }
    controls();
  }
  el('load').onclick = () => { close(); void c.list(); };
  el('next').onclick = () => { close(); void c.list(true); };
  el('retry').onclick = () => { void c.retry(); };
  el('new').onclick = () => begin('create');
  el('publish').onclick = () => begin('publish');
  el('policy').onclick = () => begin('policy');
  el('current').onclick = () => { if (current) void c.open(current.id); };
  el('archive').onclick = () => {
    if (current && c.editable && browser.confirm('Arquivar ' + current.selected_version.name + ' em ' + c.state.authority!.organization.name +
      '? O modelo deixará de ser aplicado. O arquivamento é definitivo.')) void c.archive();
  };
  el('version-form').onsubmit = e => { e.preventDefault(); if (current) void c.open(current.id, Number(input('version').value)); };
  el('fleet-load').onclick = () => { void c.directory(); };
  el('more-assets').onclick = el('more-targets').onclick = () => { void c.directory(true); };
  el('lookup').onsubmit = e => { e.preventDefault(); void c.applicable(select('asset').value, select('when').value); };
  select('target').onchange = () => {
    targets();
    if (!el('scope').hidden && !c.state.directoryLoaded) void c.directory();
  };
  el('add').onclick = () => { const all = readRows(); if (all.length < 40) rows([...all, blank()], all.length + 1); };
  el('cancel').onclick = () => { close(); el('new').focus(); };
  editor.onsubmit = e => {
    e.preventDefault();
    const { authority } = c.state;
    if (!authority || c.locked || editor.hidden) return;
    const rule = { mode: select('mode').value, validity_seconds: Number(input('hours').value) * 3600 +
      Number(input('minutes').value) * 60 + Number(input('seconds').value) };
    const draft = { name: input('name').value, target_kind: select('target').value, target_ids: checked(), items: readRows() };
    const lines = [el('save').textContent + ' em ' + authority.organization.name + '?', draft.name, select('context').selectedOptions[0]?.text];
    if (mode !== 'policy') lines.push(select('target').selectedOptions[0].text, 'Itens da inspeção · ' + draft.items.length);
    if (mode !== 'publish') lines.push(select('mode').selectedOptions[0].text, 'Validade de ' + validity(rule.validity_seconds));
    if (!browser.confirm(lines.join('\n'))) return;
    if (mode === 'create') void c.create(select('context').value, draft, rule);
    else if (mode === 'publish') void c.publish(draft);
    else void c.changePolicy(rule);
  };
  return c;
}
