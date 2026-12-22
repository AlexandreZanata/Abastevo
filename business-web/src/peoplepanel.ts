import { type CompanyTransport } from './api.js';
import { controls } from './privatepanel.js';
import { ACCESS, People, PERSON, type PersonState, type Profile } from './people.js';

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
  let shown = '', compared: unknown = null;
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
    detail.hidden = !item;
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
    join.hidden = !merge;
    if (merge) effect.textContent = '“' + label(merge.source) + '” será encerrado e “' + label(merge.target) + '” continua. ' + (merge.teams.length ? 'Equipes que passam para o cadastro mantido: ' + merge.teams.join(', ') + '. ' : '') + 'Os dados do cadastro mantido não mudam. Esta ação não pode ser desfeita.';
    update(state, c.retryable);
    joinSave.disabled ||= !!merge?.blocked;
    if (!state.busy) {
      if (item && key !== shown) name.focus(); else if (merge && merge !== compared) effect.focus();
      shown = key; compared = merge;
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
