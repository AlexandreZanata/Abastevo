import { type CompanyTransport } from './api.js';
import { moment } from './format.js';
import { ACTIONS, choices, CLOSURES, effect, FLAGS, formatMeter, KINDS, METHODS, Meters, ORIGINS, STATES } from './meters.js';

export function mountMeterPanel(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void,
  reloadVehicle: (id: string, message: string) => Promise<void>) {
  const el = <T extends HTMLElement = HTMLElement>(id: string) => doc.getElementById('meters-' + id) as T;
  const select = (id: string) => el<HTMLSelectElement>(id);
  const input = (id: string) => el<HTMLInputElement>(id);
  const node = <T extends keyof HTMLElementTagNameMap>(tag: T, label: string) => {
    const item = doc.createElement(tag); item.textContent = label; return item;
  };
  const option = (value: string, label: string) => {
    const item = node('option', label); item.value = value; return item;
  };
  const c = new Meters(api, draw, lost, reloadVehicle);
  const editor = el<HTMLFormElement>('editor');
  const line = (id: string, before: Element) => {
    const item = node('p', ''); item.id = 'meters-' + id; item.className = 'field-help'; before.before(item); return item;
  };
  const neighbours = line('neighbours', editor.querySelector('label')!), outcome = line('effect', el('correction').nextElementSibling!);
  outcome.setAttribute('role', 'status');
  let selected = '', current = c.state.latest, directory = c.state.meters;
  // A refused decision keeps what the member typed until the fresh row is here.
  let draft: { id: string; action: string; reason: string; value: string; at: string } | null = null;
  function cancel() {
    selected = ''; editor.reset(); editor.hidden = true;
    select('action').replaceChildren(); el('editor-title').textContent = '';
  }
  function configure() {
    const correct = select('action').value === 'SUPERSEDE';
    el('correction').hidden = !correct; input('value').required = correct;
    const item = c.state.items.find(v => v.id === selected);
    outcome.textContent = item && current ? effect(item, current, select('action').value as keyof typeof ACTIONS | '', input('value').value) : '';
  }
  function configureChange() {
    const reset = select('kind').value === 'RESET', replace = select('kind').value === 'REPLACE';
    el('reset').hidden = !reset; el('replace').hidden = !replace;
    input('before').required = input('after').required = reset;
    input('label').required = input('opening').required = replace;
    input('final').required = replace && !input('unknown').checked;
    input('final').disabled = c.locked || input('unknown').checked;
    if (input('unknown').checked) input('final').value = '';
  }
  function draw() {
    const s = c.state, meter = s.latest;
    el('panel').hidden = s.phase === 'closed';
    if (s.phase === 'closed') draft = null;
    el('company').textContent = s.asset ? s.authority!.organization.name + ' · ' + s.asset.name : '';
    if (directory !== s.meters) {
      directory = s.meters; el<HTMLFormElement>('query').reset();
      select('source').replaceChildren(...s.meters.map(m => option(m.id, m.label + (m.removed_at ? ' · removido' : ''))));
      el<HTMLOptionElement>('queue').disabled = el('queue').hidden = !c.canCorrect;
    }
    if (current !== meter || !meter) {
      cancel(); el<HTMLFormElement>('change').reset(); el<HTMLDetailsElement>('boundary').open = false;
    }
    el('boundary').hidden = !meter || !c.canCorrect || Boolean(meter.removed) || meter.segments >= 1_000_000;
    el('boundary-help').textContent = !meter ? '' : 'O período atual será encerrado. ' + (meter.kind === 'ODOMETER' ?
      'Informe os valores em km, com até três casas decimais.' : 'Informe horas com até duas casas decimais ou use o formato 14:30:00.');
    const changed = current !== meter;
    current = meter;
    el('list').replaceChildren(); el('heading').textContent = el('stamp').textContent = '';
    el('status').textContent = s.phase === 'loading' ? 'Aguardando o servidor…' : s.message;
    el('retry').hidden = !c.retryable;
    el('next').hidden = !s.cursor;
    for (const n of el('panel').querySelectorAll<HTMLInputElement>('input,select,button')) n.disabled = c.locked;
    el<HTMLButtonElement>('retry').disabled = !c.retryable;
    configureChange();
    if (!meter) return;
    select('source').value = meter.id; select('filter').value = s.filter;
    const value = (v: string) => formatMeter(meter.kind, v);
    el('heading').textContent = meter.label + ' · ' + (meter.removed ? 'Removido' : meter.current ?
      'Última leitura válida ' + value(meter.current.value) + ' em ' + moment(meter.current.at) : 'Sem leitura válida');
    el('stamp').textContent = 'Consulta em ' + moment(s.evaluated) + '. Horários no fuso do navegador (' +
      Intl.DateTimeFormat().resolvedOptions().timeZone + '). ' + KINDS[meter.kind] + ' instalado em ' + moment(meter.installed) + '.';
    const openers = new Map<string, () => string[]>();
    const periods = s.items.some(v => v.period?.closed);
    let shown = '';
    for (const item of s.items) {
      if (periods && item.period && item.period.id !== shown) {
        const { from, closed } = item.period;
        shown = item.period.id;
        el('list').append(node('li', closed ? 'Período de ' + moment(from) + ' até ' + moment(closed.at) + ', encerrado por ' + CLOSURES[closed.change] +
          (closed.value ? ' com ' + value(closed.value) : ', sem leitura final') : 'Período atual, desde ' + moment(from)));
      }
      const li = node('li', ''), summary = [value(item.value), STATES[item.state], moment(item.at)].join(' · ');
      const caption = node('strong', '');
      caption.append(item.state === 'VOIDED' ? node('s', summary) : summary); caption.id = 'meters-reading-' + item.id; caption.tabIndex = -1;
      li.append(caption, node('p', [ORIGINS[item.origin], METHODS[item.method], item.channel, item.retroactive ? 'Retroativa' : ''].filter(Boolean).join(' · ')));
      if (item.flags.length) li.append(node('p', item.flags.map(f => FLAGS[f]).join(' · ')));
      if (item.reason) li.append(node('p', 'Motivo — ' + item.reason));
      for (const [target, text] of [[item.replacement, 'Ver a leitura que a substituiu'], [item.replaces, 'Ver a leitura substituída']] as const) {
        if (!target) continue;
        if (!s.items.some(v => v.id === target)) { li.append(node('p', text.replace('Ver a', 'A') + ' está em outra página ou filtro.')); continue; }
        const go = node('button', text); go.type = 'button'; go.className = 'button-quiet'; go.disabled = c.locked;
        go.onclick = () => { doc.getElementById('meters-reading-' + target)?.focus(); };
        li.append(go);
      }
      const details = node('details', '');
      details.append(node('summary', 'Origem e histórico da leitura'));
      const fields = node('dl', ''); fields.className = 'record-fields';
      const facts = [['Leitura', item.id], ['Autor do registro', 'Vínculo ' + item.author.slice(-8)], ['Recebida em', moment(item.received)],
        ['Fuso de origem', item.zone], ['Situação inicial', STATES[item.original]], ['Revisão', String(item.revision)],
        ['Substitui', item.replaces], ['Substituída por', item.replacement]];
      for (const [key, text] of facts) if (text && key) fields.append(node('dt', key), node('dd', text));
      details.append(fields); li.append(details);
      const allowed = choices(item, meter);
      if (c.canCorrect && allowed.length) {
        const action = node('button', 'Analisar leitura');
        action.className = 'button-quiet'; action.type = 'button'; action.disabled = c.locked;
        action.setAttribute('aria-label', 'Analisar leitura de ' + summary);
        const near = (v: typeof item.previous, name: string) => v ? 'Válida ' + name + ': ' + value(v.value) + ' em ' + moment(v.at) : 'Não há leitura válida ' + name;
        const open = () => {
          cancel(); selected = item.id;
          neighbours.textContent = near(item.previous, 'anterior') + '. ' + near(item.next, 'seguinte') + '.';
          el('editor-title').textContent = meter.label + ' · ' + summary;
          select('action').append(option('', 'Escolha uma ação'), ...allowed.map(key => option(key, ACTIONS[key])));
          el('unit').textContent = meter.kind === 'ODOMETER' ? 'Leitura corrigida em km (até três casas decimais)' :
            'Leitura corrigida em horas (até duas casas decimais ou horas, minutos e segundos como 14:30:00)';
          configure(); editor.hidden = false; select('action').focus();
        };
        action.onclick = open; openers.set(item.id, () => { open(); return allowed; });
        li.append(action);
      }
      el('list').append(li);
    }
    if (!s.items.length) el('list').append(node('li', 'Nenhuma leitura encontrada nesta consulta.'));
    if (changed) el('heading').focus();
    if (draft && s.phase === 'ready') {
      const kept = draft; draft = null;
      const allowed = s.changed ? openers.get(kept.id)?.() : undefined;
      if (allowed) {
        if (allowed.includes(kept.action)) select('action').value = kept.action;
        input('reason').value = kept.reason; input('value').value = kept.value; input('at').value = kept.at; configure();
      } else if (s.changed) el('status').textContent = s.message + ' O motivo que você escreveu não foi gravado: ' + kept.reason;
    }
  }
  function query() { void c.list(select('source').value, select('filter').value); }
  el('query').onsubmit = e => { e.preventDefault(); query(); };
  select('filter').onchange = select('source').onchange = query;
  el('next').onclick = () => { if (current) void c.list(current.id, c.state.filter, true); };
  el('retry').onclick = () => { void c.retry(); };
  el('cancel').onclick = () => { cancel(); el('heading').focus(); };
  select('action').onchange = input('value').oninput = configure;
  editor.onsubmit = event => {
    event.preventDefault();
    const action = select('action').value as keyof typeof ACTIONS;
    if (!action || !selected || c.locked || !current) return;
    const reason = input('reason').value;
    if (!reason.trim()) { input('reason').focus(); return; }
    const lines = [ACTIONS[action] + '?', el('company').textContent, el('editor-title').textContent, reason];
    if (action === 'SUPERSEDE') lines.push('Nova leitura ' + input('value').value + (current.kind === 'ODOMETER' ? ' km' : ' h'), input('at').value);
    if (action === 'CONFIRM_ROLLOVER') lines.push('A virada encerra o período atual do medidor e inicia um novo período.');
    lines.push(neighbours.textContent!, outcome.textContent!);
    if (!browser.confirm(lines.filter(Boolean).join('\n'))) return;
    draft = { id: selected, action, reason, value: input('value').value, at: input('at').value };
    void c.decide(selected, action, reason, input('value').value, input('at').value);
  };
  select('kind').onchange = input('unknown').onchange = configureChange;
  el('change').onsubmit = e => {
    e.preventDefault();
    if (!current || c.locked || !c.canCorrect) return;
    const at = input('event').value;
    const unit = current.kind === 'ODOMETER' ? ' km' : ' h';
    const lines = [el('company').textContent, current.label, moment(at), 'O período do medidor será encerrado.'];
    if (select('kind').value === 'RESET') {
      const before = input('before').value, after = input('after').value;
      lines.unshift('Registrar o reinício deste medidor?');
      lines.push('Antes ' + before + unit, 'Depois ' + after + unit);
      if (browser.confirm(lines.join('\n'))) void c.change({ change: 'RESET', at, before, after });
    } else if (select('kind').value === 'REPLACE') {
      const label = input('label').value, final = input('final').value, opening = input('opening').value;
      const modulus = input('modulus').value, unknown = input('unknown').checked;
      lines.unshift('Registrar a troca deste medidor?');
      lines.push(unknown ? 'Leitura final desconhecida. O uso ficará incompleto.' : 'Leitura final ' + final + unit,
        'Novo medidor ' + label, 'Leitura inicial ' + opening + unit);
      if (modulus) lines.push('Volta a zero em ' + modulus + unit);
      if (browser.confirm(lines.join('\n'))) void c.change({ change: 'REPLACE', at, label, final, opening, unknown, modulus });
    }
  };
  return c;
}
