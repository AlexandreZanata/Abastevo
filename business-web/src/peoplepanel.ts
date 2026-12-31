import { type CompanyTransport } from './api.js';
import { reviewBox } from './dispatchreview.js';
import { counted } from './format.js';
import { controls } from './privatepanel.js';
import { ACCESS, LICENCE, licenceText, People, renewalList, PERSON, type PersonState, type Profile } from './people.js';

const SITUATION: Record<PersonState, string> = { ACTIVE: 'Ativo', INACTIVE: 'Inativo', TERMINATED: 'Desligado' };

export function mountPeople(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, options, panel, title, heading, retry, update } = controls(doc, 'people');
  title.textContent = 'Cadastro de funcionários';
  button(heading, 'load', 'Consultar cadastros', () => { void c.list(); });
  make(panel, 'p', '', 'Corrija dados, recontrate e una cadastros repetidos da mesma pessoa. Convites e acesso ao painel ficam em Funcionários.', 'field-help');
  const filter = select(area(panel, 'field-grid'), 'filter', 'Situação', PERSON);
  const rows = make(panel, 'ul', 'list', '', 'record-list'), next = button(panel, 'next', 'Mais cadastros', () => { void c.list(c.state.filter, true); });
  const detail = make(panel, 'article', 'detail'), name = make(detail, 'h3', 'heading'), facts = make(detail, 'p', 'facts', '', 'field-help'); name.tabIndex = -1;
  const edit = form(detail, 'edit'), grid = area(edit, 'field-grid');
  const fields = {
    display_name: input(grid, 'name', 'Nome'), registration_number: input(grid, 'registration', 'Matrícula (opcional)', 'text', false), job_title: input(grid, 'job', 'Função (opcional)', 'text', false),
    work_email: input(grid, 'email', 'E-mail profissional (opcional)', 'email', false), work_phone: input(grid, 'phone', 'Telefone profissional (opcional)', 'tel', false),
  };
  const unit = select(grid, 'unit', 'Unidade', {}, false);
  fields.display_name.maxLength = 200; fields.registration_number.maxLength = 64; fields.job_title.maxLength = 120; fields.work_email.maxLength = 254; fields.work_phone.maxLength = 16;
  const sure = make(edit, 'label', '', '', 'check-label'), different = make(sure, 'input', 'different'); different.type = 'checkbox'; sure.append(' São pessoas diferentes; salvar mesmo assim');
  button(edit, 'save', 'Salvar cadastro');
  const licence = make(detail, 'section', 'licence'); make(licence, 'h4', '', 'Habilitação (CNH)');
  const ask = button(licence, 'licence-load', 'Ver CNH', () => { void c.licence(); });
  const standing = make(licence, 'p', 'licence-state'); standing.tabIndex = -1;
  const permit = form(licence, 'licence-form'), group = make(permit, 'fieldset'); make(group, 'legend', '', 'Categorias da CNH'); const boxes = area(group, 'setup-kind-grid');
  const kinds = Object.keys(LICENCE).map(key => {
    const box = make(boxes, 'label', '', '', 'check-label'), el = make(box, 'input', 'licence-' + key.toLowerCase());
    el.type = 'checkbox'; el.value = key; box.append(' ' + key); return el;
  });
  const until = input(area(permit, 'field-grid'), 'licence-expiry', 'Válida até (opcional)', 'date', false);
  make(permit, 'p', '', 'Guardamos só as categorias e a validade: nada de número nem foto da CNH. CNH vencida ou não informada não impede viagem nem uso de veículo.', 'field-help');
  button(permit, 'licence-save', 'Salvar CNH');
  const training=form(licence,'training'),trainGrid=area(training,'field-grid');
  const code=input(trainGrid,'course','Código da capacitação'), expires=input(trainGrid,'course-until','Capacitação válida até','date');
  code.maxLength=32;
  make(training,'p','','Use o código definido para o veículo e a carga em Missões. A nova validade substitui a anterior deste código para a escala.','field-help');
  button(training,'course-save','Registrar capacitação');
  training.onsubmit=event=>{
    event.preventDefault();
    if(c.state.item&&!c.locked&&browser.confirm('Registrar esta capacitação para '+label(c.state.item)+'?'))void c.course(code.value,expires.value,id());
  };
  const actions = area(licence, 'state-actions'), erase = button(actions, 'licence-erase', 'Apagar dados da CNH', () => {
    if (c.state.item && !c.locked && browser.confirm('Apagar os dados da CNH de ' + label(c.state.item) + '? Não é possível desfazer.')) void c.license([], '', id());
  });
  const control = button(actions, 'licence-control', '', () => {
    const on = !c.state.licence?.control;
    if (!c.locked && browser.confirm(on ? 'Ligar o controle de CNH para toda a empresa? A categoria e a validade da CNH dos motoristas poderão ser registradas.' : 'Desligar o controle de CNH para toda a empresa? Nenhum dado novo será aceito. O que já foi guardado fica oculto até você apagar ou ligar de novo.')) void c.control(on, id());
  });
  const again = form(detail, 'rehire'), againReason = input(area(again, 'field-grid'), 'rehire-reason', 'Motivo da recontratação'); againReason.maxLength = 280;
  button(again, 'rehire-save', 'Recontratar');
  const alike = make(detail, 'section', 'alike'); make(alike, 'h4', '', 'Unir cadastros repetidos');
  make(alike, 'p', '', 'Escolha o cadastro que continua. Este aqui será encerrado e o histórico dos dois fica guardado.', 'field-help');
  const pick = form(alike, 'pick'), other = select(area(pick, 'field-grid'), 'other', 'Cadastro que continua', {});
  button(pick, 'compare', 'Comparar cadastros');
  const join = form(alike, 'join'), effect = make(join, 'p', 'effect'); effect.tabIndex = -1;
  const joinReason = input(area(join, 'field-grid'), 'join-reason', 'Motivo da unificação'); joinReason.maxLength = 280;
  const joinSave = button(join, 'join-save', 'Unificar cadastros');
  const label = (v: Profile) => [v.display_name || 'Cadastro sem nome', v.registration_number].filter(Boolean).join(' · ');
  const campaign = reviewBox(rows, 'people-renewals', 'Planejar renovações de CNH',
    'Marque até 10 funcionários ativos da lista consultada. O prazo começa no dia local de cada cadastro. A consulta não impede viagens.');
  const windowDays = campaign.select('days', 'Prazo para renovar', { 7: 'Até 7 dias', 30: 'Até 30 dias', 60: 'Até 60 dias', 90: 'Até 90 dias' });
  const choices = make(campaign.box, 'div', 'renewals-choices', '', 'setup-kind-grid');
  campaign.actions.before(choices);
  const marked = new Set<string>();
  const search = campaign.action(campaign.actions, 'Conferir validades', () => {
    if (marked.size) void c.reviewLicences([...marked]);
    else campaign.status.textContent = 'Marque ao menos uma pessoa para consultar.';
  });
  search.id = 'people-renewals-check';
  const reset = () => { marked.clear(); choices.replaceChildren(); campaign.clear(); };
  let offered: People['state']['items'] | undefined;
  function drawRenewals() {
    const { items, renewals, cursor, busy } = c.state;
    if (!campaign.show(c.mayReview && items.length > 0)) { reset(); offered = undefined; return; }
    if (offered !== items) {
      reset(); offered = items; windowDays.value = '30';
      for (const person of items) {
        if (person.merged) continue;
        const wrap = make(choices, 'label', '', '', 'check-label');
        const field = make(wrap, 'input'); field.type = 'checkbox'; wrap.append(label(person));
        field.onchange = () => {
          if (field.checked && marked.size === 10) {
            field.checked = false; campaign.status.textContent = 'Desmarque alguém antes de adicionar outra pessoa.'; return;
          }
          if (field.checked) marked.add(person.id); else marked.delete(person.id);
          drawRenewals();
        };
      }
    }
    if (busy) return;
    if (!renewals.length || renewals.length !== marked.size || !renewals.every(v => marked.has(v.id))) {
      campaign.status.textContent = marked.size + ' de 10 selecionados.' + (cursor ? ' Há mais cadastros disponíveis.' : '');
      return;
    }
    const pending = renewalList(renewals, Number(windowDays.value));
    campaign.status.textContent = counted(renewals.length, 'consultado', 'consultados') + ' · ' + pending.length + ' com pendência ou no prazo de renovação.';
    for (const entry of pending) {
      const who = items.find(item => item.id === entry.id)!;
      const due = entry.days === null ? 'Dados incompletos ou não informados' :
        (entry.days < 0 ? 'Venceu em ' : entry.days === 0 ? 'Vence hoje · ' : 'Vence em ') + entry.expiry.split('-').reverse().join('/');
      const row = campaign.row(label(who), due + ' · Avaliação de ' + entry.day.split('-').reverse().join('/'));
      campaign.action(row, 'Abrir cadastro', () => void c.open(entry.id), label(who));
    }
  }
  windowDays.onchange = drawRenewals;
  let shown = '', compared: unknown = null, permitted: unknown = null;
  function draw(state: People['state']) {
    const { item, authority, merge } = state, limited = authority?.organization.dataMode === 'PILOT';
    // A pilot keeps no personal contact, only an internal identifier.
    for (const field of [fields.work_email, fields.work_phone]) field.parentElement!.hidden = limited;
    grid.querySelector('label')!.textContent = limited ? 'Identificador interno' : 'Nome';
    if (!state.busy) filter.value = state.filter;
    rows.replaceChildren(); rows.hidden = !state.items.length; next.hidden = !state.cursor;
    for (const v of state.items) {
      const row = make(rows, 'li'); if (v.id === item?.id) row.setAttribute('aria-current', 'true');
      make(make(row, 'p'), 'strong', '', label(v)); if (!v.profile) make(row, 'p', '', 'Cadastro incompleto', 'field-help');
      button(row, '', 'Abrir', () => { void c.open(v.id); }).setAttribute('aria-label', 'Abrir ' + label(v));
    }
    drawRenewals();
    detail.hidden = !item;
    if (!item) {
      name.textContent = facts.textContent = '';
      edit.reset(); permit.reset(); again.reset(); join.reset(); unit.replaceChildren(); other.replaceChildren();
    }
    const key = item ? [item.id, item.identity, item.profile].join(':') : '';
    if (item && key !== shown) {
      name.textContent = label(item);
      facts.textContent = SITUATION[item.state] + ' · ' + ACCESS[item.access] + (item.merged ? ' · Unificado em outro cadastro' : '');
      for (const [field, el] of Object.entries(fields)) el.value = item[field as keyof typeof fields];
      const units = Object.fromEntries(state.units.map(u => [u.id, u.name]));
      options(unit, { '': 'Sem unidade', ...units, ...(item.home_unit_id && !units[item.home_unit_id] && { [item.home_unit_id]: 'Unidade atual' }) });
      unit.value = item.home_unit_id; different.checked = false; again.reset(); join.reset();
    }
    unit.parentElement!.hidden = !c.structured;
    edit.hidden = !c.edits; sure.hidden = !state.duplicates; again.hidden = !c.rehires;
    alike.hidden = !c.edits || !c.others.length;
    if (!state.busy) {
      const kept = merge?.target.id ?? (key === shown ? other.value : ''), likely = new Set(state.matches.map(v => v.id));
      options(other, Object.fromEntries(c.others.map(v => [v.id, (likely.has(v.id) ? 'Parecido: ' : '') + [label(v), SITUATION[v.state], v.job_title].filter(Boolean).join(' · ')])));
      if (c.others.some(v => v.id === kept)) other.value = kept;
    }
    licence.hidden = !c.licensed; ask.hidden = !!state.licence; standing.hidden = !state.licence;
    training.hidden=!c.controls||!c.licences;
    if(training.hidden||state.licence!==permitted)training.reset();
    permit.hidden = !c.licences; erase.hidden = !c.clears; control.hidden = !c.controls;
    if (state.licence && state.licence !== permitted) {
      standing.textContent = licenceText(state.licence); until.value = state.licence.expiry;
      for (const el of kinds) el.checked = state.licence.categories.includes(el.value);
      control.textContent = state.licence.control ? 'Desligar o controle de CNH' : 'Ligar o controle de CNH';
    }
    join.hidden = !merge;
    if (merge) effect.textContent = '“' + label(merge.source) + '” será encerrado e “' + label(merge.target) + '” continua. ' + (merge.teams.length ? 'Equipes que passam para o cadastro mantido: ' + merge.teams.join(', ') + '. ' : '') + 'Os dados do cadastro mantido não mudam. Esta ação não pode ser desfeita.';
    update(state, c.retryable);
    joinSave.disabled ||= !!merge?.blocked;
    if (!state.busy) {
      if (item && key !== shown) name.focus(); else if (merge && merge !== compared) effect.focus(); else if (state.licence && state.licence !== permitted) standing.focus();
      shown = key; compared = merge; permitted = state.licence;
    }
  }
  const c = new People(api, draw, lost), id = () => browser.crypto.randomUUID();
  retry.onclick = () => { void c.retry(); };
  filter.onchange = () => { void c.list(filter.value as PersonState); };
  edit.onsubmit = e => {
    e.preventDefault();
    const text = Object.fromEntries(Object.entries(fields).map(([k, el]) => [k, el.value.trim()])) as unknown as Profile;
    void c.save({ ...text, home_unit_id: unit.value }, different.checked, id());
  };
  permit.onsubmit = e => { e.preventDefault(); void c.license(kinds.filter(el => el.checked).map(el => el.value), until.value, id()); };
  pick.onsubmit = e => { e.preventDefault(); void c.compare(other.value); };
  again.onsubmit = e => {
    e.preventDefault();
    if (c.state.item && !c.locked && browser.confirm('Recontratar ' + label(c.state.item) + '? O acesso antigo não volta.')) void c.rehire(againReason.value.trim(), id());
  };
  join.onsubmit = e => {
    e.preventDefault();
    const { merge } = c.state;
    if (merge && !c.locked && browser.confirm('Unificar os dois cadastros e manter ' + label(merge.target) + '? Não é possível desfazer.')) void c.join(joinReason.value.trim(), id());
  };
  return c;
}
