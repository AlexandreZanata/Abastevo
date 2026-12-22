import { type CompanyTransport } from './api.js';
import { ExpenseCategories, ExpenseCategory } from './expensecategories.js';
import { CATEGORIES } from './expensereviews.js';
import { dateTime } from './format.js';
import { controls } from './privatepanel.js';

export function mountExpenseCategories(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, select, panel, title, heading, retry, update } = controls(doc, 'categories');
  title.textContent = 'Categorias de despesa';
  button(area(heading, 'state-actions'), 'load', 'Consultar categorias', () => { void c.load(); });
  make(panel, 'p', '', 'Crie categorias da empresa dentro das fixas, como Lavagem dentro de Outra despesa. Quem analisa a despesa escolhe a categoria da empresa. O aplicativo, os relatórios, os orçamentos e os arquivos continuam com a categoria fixa.', 'field-help');
  const edit = form(panel, 'edit'), grid = area(edit, 'field-grid');
  const fixed = select(grid, 'fixed', 'Dentro da categoria fixa', { '': 'Selecione uma opção', ...CATEGORIES }, false);
  const name = input(grid, 'name', 'Nome da categoria', 'text', false);
  name.maxLength = 120; name.setAttribute('aria-describedby', 'categories-note categories-status');
  const note = make(edit, 'p', 'note', '', 'field-help'), actions = area(edit, 'state-actions');
  const save = button(actions, 'save', ''), cancel = button(actions, 'cancel', 'Cancelar', () => { c.edit(''); name.focus(); });
  const active = make(panel, 'ul', 'active', '', 'record-list'), past = make(panel, 'details', 'past');
  make(past, 'summary', '', 'Categorias encerradas');
  const retired = make(past, 'ul', 'retired', '', 'record-list');
  let shown: ExpenseCategories['state']['items'] = null, target: ExpenseCategories['state']['editing'] = null;
  const c = new ExpenseCategories(api, state => {
    const { items, editing, limit } = state;
    if (items !== shown) {
      shown = items; name.value = fixed.value = ''; past.open = false;
      active.replaceChildren(); retired.replaceChildren();
      for (const item of items ?? []) {
        const li = make(item.active ? active : retired, 'li');
        make(li, 'p', '', item.name + ' · ' + CATEGORIES[item.category] + ' · ' + (item.active ? item.version > 1 ? 'Renomeada em ' : 'Criada em ' : 'Encerrada em ') + dateTime(item.at));
        if (!item.active) continue;
        const tools = area(li, 'state-actions');
        button(tools, '', 'Mudar nome', () => { c.edit(item.id); name.focus(); }).setAttribute('aria-label', 'Mudar o nome de ' + item.name);
        button(tools, '', 'Encerrar', () => {
          const { authority } = c.state;
          if (authority && !c.locked && c.active && browser.confirm('Encerrar a categoria ' + item.name + ' de ' + authority.organization.name + '?\nEla não poderá mais ser escolhida nem reaberta. As despesas que já a usam não mudam.')) void c.retire(item.id, browser.crypto.randomUUID());
        }).setAttribute('aria-label', 'Encerrar ' + item.name);
      }
    }
    if (editing !== target) { target = editing; name.value = editing?.name ?? ''; }
    edit.hidden = !items; cancel.hidden = !editing; past.hidden = !retired.childElementCount;
    fixed.parentElement!.hidden = !!editing;
    save.textContent = editing ? 'Salvar nome' : 'Criar categoria';
    const full = c.full && !editing;
    note.textContent = editing ? 'O nome novo vale para as próximas escolhas. As despesas anteriores continuam com ' + editing.name + '.' :
      full ? 'A empresa já tem ' + limit + ' categorias ativas. Encerre uma para criar outra.' : 'Até 60 caracteres. Duas categorias ativas não podem ter o mesmo nome.';
    update(state, c.retryable);
    if (full) save.disabled = true;
    if (!c.active) for (const el of panel.querySelectorAll<HTMLInputElement | HTMLSelectElement | HTMLButtonElement>('form input,form select,form button,li button')) el.disabled = true;
  }, lost);
  retry.onclick = () => { void c.retry(); };
  edit.onsubmit = e => { e.preventDefault(); void c.save(name.value, fixed.value, browser.crypto.randomUUID()); };
  return c;
}

const NONE = 'NONE';
export function mountExpenseCategory(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void, host: HTMLElement) {
  const { make, form, area, button, select, options, panel, title, status, heading, retry, update } = controls(doc, 'category', host);
  title.textContent = 'Categoria da empresa';
  button(heading, 'load', 'Consultar categoria', () => { void c.load(); });
  const now = make(panel, 'p', 'now'), edit = form(panel, 'edit');
  const pick = select(edit, 'pick', 'Nova categoria', {}, false);
  button(area(edit, 'state-actions'), 'save', 'Salvar categoria');
  const past = make(panel, 'details', 'past'); make(past, 'summary', '', 'Histórico da categoria');
  const history = make(past, 'ol', 'history', '', 'record-list');
  let shown: ExpenseCategory['state']['view'] = null;
  const c = new ExpenseCategory(api, state => {
    const { view } = state;
    if (view !== shown) {
      shown = view; past.open = false; history.replaceChildren();
      now.textContent = !view ? '' : view.current ? view.current.name + ', dentro de ' + CATEGORIES[view.category] + '.' :
        'Sem categoria da empresa. A despesa está em ' + CATEGORIES[view.category] + '.' + (view.options.length ? '' : ' Não há categorias da empresa dentro dela.');
      options(pick, { '': 'Selecione uma opção', ...(view?.current ? { [NONE]: 'Nenhuma, só a categoria fixa' } : {}), ...Object.fromEntries((view?.options ?? []).map(o => [o.id, o.name])) });
      for (const h of view?.choices ?? []) make(history, 'li', '', [dateTime(h.at), h.name || 'Categoria retirada', CATEGORIES[h.category], h.current && 'Em uso'].filter(Boolean).join(' · '));
    }
    now.hidden = !view; past.hidden = !view?.choices.length;
    edit.hidden = !view || !c.active || !view.current && !view.options.length;
    update(state, c.retryable);
  }, lost);
  retry.onclick = () => { void c.retry(); };
  edit.onsubmit = e => {
    e.preventDefault();
    if (!pick.value) { status.textContent = 'Selecione a nova categoria.'; pick.focus(); return; }
    void c.save(pick.value === NONE ? '' : pick.value, browser.crypto.randomUUID());
  };
  return c;
}
