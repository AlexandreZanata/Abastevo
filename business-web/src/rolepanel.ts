import { type CompanyTransport } from './api.js';
import { reviewBox } from './dispatchreview.js';
import { mountGuide, PERMISSION_LABEL } from './rolehelp.js';
import { ROLES } from './company.js';
import { counted, dateTime } from './format.js';
import { DEVICE_STATES, endingRoles, roleImpact, REVOCATIONS, Roles, SCOPES, STATES, type Assignment, type Device, type RoleIntent } from './roles.js';

type Action = RoleIntent['action'];
const actions = {
  assign: ['Atribuir papel', 'Este papel será somado às atribuições existentes.'],
  change: ['Substituir papel', 'A atribuição selecionada será encerrada e substituída pela nova.'],
  end: ['Encerrar papel', 'As permissões desta atribuição deixarão de valer. Os demais papéis serão mantidos.'],
  suspend: ['Suspender acesso', 'A pessoa perderá o acesso à empresa até que o vínculo seja reativado.'],
  reactivate: ['Reativar acesso', 'A pessoa voltará a acessar a empresa com os papéis que ainda estiverem vigentes.'],
  offboard: ['Encerrar vínculo', 'O acesso à empresa será encerrado definitivamente. O cadastro só será desligado se você marcar essa opção.'],
  revoke: ['Desligar aparelho', 'A conta pessoal e as outras empresas não mudam. Para voltar a trabalhar, a pessoa conecta um aparelho pelo aplicativo.'],
};
const CAUSE_EFFECT = {
  LOST_OR_COMPROMISED: 'No próximo contato, o aparelho apaga os dados desta empresa. O que ainda não foi enviado por ele será perdido.',
  ACCESS_ENDED: 'O aparelho perde o acesso e ainda pode entregar o que ficou pendente dentro do prazo de recebimento.',
};
const short = (a: Assignment) => ROLES[a.role].split(' — ')[0] + ' · ' + SCOPES[a.scope] +
  (a.scope === 'ORG' || a.scope === 'SELF' ? '' : ' · ' + a.target.slice(-8));
function state(a: Assignment) {
  if (a.ended) return 'Encerrado em ' + dateTime(a.ended);
  if (a.until && Date.parse(a.until) <= Date.now()) return 'Expirado em ' + dateTime(a.until);
  if (Date.parse(a.from) > Date.now()) return 'Agendado para ' + dateTime(a.from);
  return 'Desde ' + dateTime(a.from);
}

export function mountRolePanel(doc: Document, browser: Window, api: CompanyTransport, sessionLost: (message: string) => void) {
  const el = <T extends HTMLElement = HTMLElement>(id: string) => doc.getElementById('roles-' + id) as T;
  const select = (id: string) => el<HTMLSelectElement>(id);
  const input = (id: string) => el<HTMLInputElement>(id);
  function node<K extends keyof HTMLElementTagNameMap>(tag: K, label: string) {
    const n = doc.createElement(tag); n.textContent = label; return n;
  }
  function option(id: string, text: string) {
    const n = node('option', text); n.value = id; return n;
  }
  const guide = mountGuide(doc, el('lookup'), 'roles');
  const controller = new Roles(api, draw, sessionLost);
  const editor = el<HTMLFormElement>('editor');
  const filter = node('select', '');
  filter.id = 'roles-filter';
  filter.append(option('', 'Todos os papéis'), ...Object.entries(ROLES).map(([key, label]) => option(key, label.split(' — ')[0])));
  const field = node('label', 'Filtrar por papel');
  field.append(filter);
  el('load').before(field);
  const terms = reviewBox(el('list'), 'roles-ending', 'Revisar papéis a vencer',
    'Use o prazo para revisar concessões em vigor nas páginas consultadas. O vencimento de um papel não encerra o vínculo.');
  const horizon = terms.select('days', 'Vencimento', { 7: 'Em até 7 dias', 30: 'Em até 30 dias', 90: 'Em até 90 dias' });
  function drawTerms() {
    const s = controller.state;
    if (!terms.show(controller.roles && !s.memberId && s.items.length > 0)) return;
    const rows = endingRoles(s.items, Number(horizon.value));
    terms.status.textContent = rows.length + ' a vencer entre ' + counted(s.items.length, 'concessão consultada', 'concessões consultadas') + '.' +
      (s.cursor ? ' Há mais páginas.' : '');
    for (const grant of rows) {
      const who = 'Vínculo ' + grant.memberId.slice(-8);
      const item = terms.row(short(grant), who + ' · Até ' + dateTime(grant.until));
      terms.action(item, 'Conferir vínculo', () => void controller.open(grant.memberId), who + ' · ' + short(grant));
    }
  }
  horizon.onchange = drawTerms;
  const identifier = node('details', ''), code = node('p', '');
  identifier.id = 'roles-identifier';
  identifier.append(node('summary', 'Ver código completo do vínculo'), code);
  el('info').after(identifier);
  const simulation = node('section', '');
  simulation.id = 'roles-impact';
  el('effect').after(simulation);
  function impact(grant: Assignment) {
    simulation.replaceChildren();
    const { items, cursor, authority } = controller.state;
    const result = roleImpact(grant, items, authority?.roleGuide);
    if (!result) return;
    simulation.append(node('h4', 'Se este papel sair'), node('p',
      'Atividades sem outra concessão consultada para este vínculo e alcance. A simulação não confirma o acesso efetivo.' +
      (cursor ? ' A lista está incompleta. Consulte as próximas páginas antes de decidir.' : '')));
    for (const [mode, title] of [['assigned', 'No alcance concedido'], ['own', 'Registros próprios e veículos atribuídos']] as const) {
      if (result[mode].length) simulation.append(node('p', title + ' · ' + result[mode].map(k => PERMISSION_LABEL[k] ?? k).join(', ')));
    }
    simulation.append(node('p', counted(result.overlap, 'atividade também aparece', 'atividades também aparecem') + ' em outros papéis consultados com o mesmo alcance.'));
  }
  let action: Action | null = null, chosen: Assignment | undefined, phone: Device | undefined, member = '';
  let shown: typeof controller.state.handover = null;
  let lastTargets = controller.state.targets;
  function cancel() {
    simulation.replaceChildren();
    editor.hidden = true; editor.reset(); chosen = undefined; phone = undefined; action = null;
    el('flags').replaceChildren(); el('effect').textContent = ''; el('action').textContent = '';
    for (const key of ['role', 'scope', 'target']) select(key).replaceChildren();
  }
  function scopeFields() {
    const scope = select('scope').value, structural = controller.canTarget(scope);
    el('target-field').hidden = !structural;
    select('target').required = structural;
    el('more').hidden = !structural || !controller.state.more;
  }
  function causeEffect() {
    const value = select('cause').value;
    el('cause-effect').textContent = value === 'LOST_OR_COMPROMISED' || value === 'ACCESS_ENDED' ? CAUSE_EFFECT[value] : '';
  }
  function begin(kind: Action, current?: Assignment, target?: Device) {
    if (controller.locked) return;
    cancel();
    action = kind; chosen = current; phone = target;
    el('cause-field').hidden = kind !== 'revoke'; select('cause').required = kind === 'revoke';
    select('cause').replaceChildren(option('', 'Escolha a situação'), ...Object.entries(REVOCATIONS).map(([id, name]) => option(id, name)));
    causeEffect();
    const grant = kind === 'assign' || kind === 'change';
    el('action').textContent = actions[kind][0];
    el('effect').textContent = (current ? short(current) + '. ' : target ? target.label + '. ' : '') + actions[kind][1];
    if (current && (kind === 'end' || kind === 'change')) impact(current);
    el('grant').hidden = !grant;
    select('role').required = grant; select('scope').required = grant;
    if (grant) {
      select('role').append(option('', 'Escolha um papel'));
      for (const [id, name] of Object.entries(ROLES)) select('role').append(option(id, name));
      select('scope').append(option('', 'Escolha o alcance'));
      for (const [id, name] of Object.entries(SCOPES)) {
        if (id === 'SELF' || id === 'ORG' || controller.canTarget(id)) select('scope').append(option(id, name));
      }
    }
    scopeFields();
    el('handover').hidden = kind !== 'offboard';
    if (kind === 'offboard' && shown) {
      shown.items.forEach(({ key, label, revision }, i) => {
        const box = doc.createElement('input');
        box.type = 'checkbox'; box.value = key; box.required = true; box.id = 'roles-flag-' + i;
        const field = node('label', 'Assumo o acompanhamento desta pendência. ' + label + ' · revisão ' + revision);
        field.className = 'check-label'; field.htmlFor = box.id; field.prepend(box);
        el('flags').append(field);
      });
      if (!shown.items.length) el('flags').append(node('p', 'Nenhuma pendência encontrada nesta consulta.'));
    }
    editor.hidden = false;
    el('action').focus();
  }
  function row(item: Assignment) {
    const li = node('li', '');
    li.append(node('strong', short(item)));
    li.append(node('p', [state(item), item.until && !item.ended && Date.parse(item.until) > Date.now() ? 'Até ' + dateTime(item.until) : '',
      member ? item.reason : 'Vínculo ' + item.memberId.slice(-8)].filter(Boolean).join(' · ')));
    const group = node('div', ''); group.className = 'state-actions';
    function button(title: string, fn: () => void) {
      const control = node('button', title); control.className = 'button-quiet'; control.type = 'button';
      control.setAttribute('aria-label', title + ' · ' + short(item) + ' · vínculo ' + item.memberId.slice(-8));
      control.disabled = controller.locked;
      control.addEventListener('click', fn); group.append(control);
    }
    if (!member) button('Abrir vínculo', () => { void controller.open(item.memberId); });
    else if (!item.ended && (!item.until || Date.parse(item.until) > Date.now()) && controller.editable) {
      button('Substituir papel', () => begin('change', item));
      button('Encerrar papel', () => begin('end', item));
    }
    if (group.childElementCount) li.append(group);
    return li;
  }
  function deviceRow(item: Device) {
    const li = node('li', '');
    li.append(node('strong', item.label));
    li.append(node('p', [DEVICE_STATES[item.state], item.cause, item.revoked ? 'Desde ' + dateTime(item.revoked) : 'Conectado em ' + dateTime(item.enrolled),
      item.received ? 'Último envio recebido em ' + dateTime(item.received) : 'Nenhum envio recebido'].filter(Boolean).join(' · ')));
    if (item.state === 'ENROLLED') {
      const group = node('div', ''), control = node('button', 'Desligar aparelho');
      group.className = 'state-actions'; control.className = 'button-quiet'; control.type = 'button';
      control.setAttribute('aria-label', 'Desligar aparelho · ' + item.label);
      control.addEventListener('click', () => begin('revoke', undefined, item));
      group.append(control); li.append(group);
    }
    return li;
  }
  function draw() {
    const s = controller.state, detail = s.member;
    guide(s.authority?.roleGuide);
    const changed = member !== s.memberId;
    member = s.memberId;
    el('panel').hidden = s.phase === 'closed';
    el('company').textContent = s.authority?.organization.name ?? '';
    el('status').textContent = s.phase === 'loading' ? 'Aguardando o servidor…' : s.message;
    el('status').setAttribute('role', s.phase === 'failed' || s.phase === 'denied' ? 'alert' : 'status');
    el('lookup').hidden = !s.authority;
    field.hidden = el('load').hidden = el('history').hidden = !controller.roles;
    if (!s.authority || member) filter.value = '';
    el('detail').hidden = !member;
    if (changed || !member) identifier.open = false;
    code.textContent = member;
    el('info').textContent = member ? [detail ? STATES[detail.state] : '',
      detail?.managed ? 'Acesso gerenciado' : '', detail?.origin === 'EMPLOYEE_INACTIVE' ? 'Cadastro inativo' : '',
      controller.own ? 'Seu vínculo. Apenas o proprietário pode reduzir os próprios papéis.' : ''].filter(Boolean).join(' · ') : '';
    el('heading').textContent = member ? s.name || 'Vínculo ' + member.slice(-8) : '';
    if (changed || !member || detail?.state === 'ENDED' || s.phase === 'idle') cancel();
    else if (chosen && !controller.locked) {
      const live = s.items.find(a => a.id === chosen?.id && a.revision === chosen.revision);
      if (live) impact(live);
      else cancel();
    }
    if (!s.authority || changed) { input('code').value = ''; el<HTMLDetailsElement>('lookup').open = false; }
    if (changed && member) el('heading').focus();
    el('assign').hidden = !controller.roles || controller.own || !controller.editable;
    el('suspend').hidden = controller.own || detail?.state !== 'ACTIVE';
    el('reactivate').hidden = controller.own || detail?.state !== 'SUSPENDED';
    el('devices').hidden = !controller.manage || !member;
    el('device-list').hidden = !s.devices?.length;
    el('device-list').replaceChildren(...(s.devices ?? []).map(deviceRow));
    el('preview').hidden = !detail || detail.managed || controller.own || !controller.editable;
    drawTerms();
    el('list').replaceChildren(...s.items.map(row));
    el('next').hidden = !s.cursor;
    if (shown !== s.handover) {
      shown = s.handover;
      if (shown) begin('offboard');
    }
    if (lastTargets !== s.targets) {
      lastTargets = s.targets;
      select('target').replaceChildren(option('', 'Escolha o destino'), ...s.targets.map(t => option(t.id, t.name + ' · ' + t.id.slice(-8))));
      scopeFields();
    }
    for (const n of el('panel').querySelectorAll<HTMLInputElement>('button,input,select')) n.disabled = controller.locked;
    el('retry').hidden = !controller.retryable;
    el<HTMLButtonElement>('retry').disabled = !controller.retryable;
  }
  el('load').addEventListener('click', () => { void controller.list(false, false, filter.value); });
  el('history').addEventListener('click', () => { void controller.list(false, true, filter.value); });
  el('next').addEventListener('click', () => { cancel(); void controller.list(true); });
  el('retry').addEventListener('click', () => { void controller.retry(); });
  el('reload').addEventListener('click', () => { void controller.open(member); });
  el('search').addEventListener('submit', e => { e.preventDefault(); void controller.open(input('code').value.trim()); });
  el('cancel').addEventListener('click', () => { cancel(); el('heading').focus(); });
  el('assign').addEventListener('click', () => begin('assign'));
  el('devices').addEventListener('click', () => { cancel(); void controller.devices(); });
  select('cause').addEventListener('change', causeEffect);
  el('suspend').addEventListener('click', () => begin('suspend'));
  el('reactivate').addEventListener('click', () => begin('reactivate'));
  el('preview').addEventListener('click', () => { cancel(); void controller.preview(); });
  select('scope').addEventListener('change', () => { scopeFields(); void controller.targets(select('scope').value); });
  el('more').addEventListener('click', () => { void controller.targets(select('scope').value, true); });
  editor.addEventListener('submit', event => {
    event.preventDefault();
    if (!action || controller.locked || !member || editor.hidden) return;
    const reason = input('reason').value.trim();
    if (!reason) { input('reason').focus(); return; }
    const command: RoleIntent = { action, reason, id: chosen?.id };
    const lines = [actions[action][0] + '?', el('company').textContent, el('heading').textContent, 'Vínculo ' + member, el('effect').textContent];
    if (action === 'change' || action === 'assign') {
      const end = input('until').value;
      command.role = select('role').value; command.scope = select('scope').value;
      lines.push(ROLES[command.role], select('scope').selectedOptions[0].text);
      if (controller.canTarget(command.scope)) { command.target = select('target').value; lines.push(select('target').selectedOptions[0].text); }
      if (end) {
        const until = new Date(end);
        if (!Number.isFinite(until.getTime()) || until.getTime() <= Date.now()) {
          el('status').textContent = 'Escolha uma data futura para o fim da validade.'; input('until').focus(); return;
        }
        command.until = until.toISOString();
      }
      lines.push(command.until ? 'Até ' + dateTime(command.until) : 'Sem prazo definido');
    }
    if (action === 'revoke') {
      command.id = phone?.id; command.cause = select('cause').value;
      lines.push(select('cause').selectedOptions[0].text, el('cause-effect').textContent);
    }
    if (action === 'offboard') {
      command.terminate = input('terminate').checked;
      lines.push(command.terminate ? 'Desligar o funcionário e encerrar seu acesso' : 'Encerrar apenas o acesso e manter o cadastro');
      command.flags = Array.from(el('flags').querySelectorAll<HTMLInputElement>('input:checked'), n => n.value);
      lines.push('Pendências sob responsabilidade da gestão · ' + command.flags.length);
    }
    lines.push('Motivo da mudança', reason);
    if (browser.confirm(lines.join('\n'))) void controller.apply(command);
  });
  return controller;
}
