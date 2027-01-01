import { type CompanyTransport } from './api.js';
import { ApprovalLimits } from './approvallimits.js';
import { dateTime, money } from './format.js';
import { controls } from './privatepanel.js';

const local = (value: number) => value ? String(value).padStart(3, '0').replace(/(\d{2})$/, ',$1') : '';
export function mountApprovalLimits(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, panel, title, heading, retry, update } = controls(doc, 'approvallimits');
  title.textContent = 'Alçadas de aprovação';
  button(area(heading, 'state-actions'), 'load', 'Consultar alçadas', () => { void c.load(); });
  make(panel, 'p', 'help', 'A partir de um valor, um abastecimento, uma despesa ou o orçamento de uma ordem de serviço só vale depois da aprovação de mais de uma pessoa. Cada aprovação é de uma pessoa diferente, e nenhuma delas é quem registrou o gasto.', 'field-help');
  const now = make(panel, 'p', 'now'), edit = form(panel, 'edit'), grid = area(edit, 'field-grid');
  const field = (id: string, label: string) => {
    const box = input(grid, id, label, 'text', false);
    box.inputMode = 'decimal'; box.maxLength = 14; box.placeholder = 'Sem limite'; box.setAttribute('aria-describedby', 'approvallimits-note approvallimits-status');
    return box;
  };
  const second = field('second', 'Segunda aprovação a partir de (R$)'), third = field('third', 'Terceira aprovação a partir de (R$)');
  make(edit, 'p', 'note', 'Em branco, não há limite. Nas despesas conta a parte da empresa. A segunda e a terceira aprovação são de quem analisa todos os registros da empresa: confira se há pessoas suficientes com esse acesso.', 'field-help');
  button(edit, 'save', 'Salvar alçadas');
  let shown: ApprovalLimits['state']['limits'] = null;
  const c = new ApprovalLimits(api, state => {
    const { limits } = state;
    edit.hidden = now.hidden = !limits;
    if (limits !== shown) {
      shown = limits;
      second.value = local(limits?.second ?? 0); third.value = local(limits?.third ?? 0);
      now.textContent = !limits ? '' : [limits.levels > 1 ? 'Por padrão, todo valor precisa de ' + limits.levels + ' pessoas.' : 'Por padrão, uma pessoa aprova.',
        limits.second ? 'A partir de ' + money(String(limits.second)) + ', duas.' : '', limits.third ? 'A partir de ' + money(String(limits.third)) + ', três.' : '',
        limits.at && 'Última mudança em ' + dateTime(limits.at) + '.'].filter(Boolean).join(' ');
    }
    update(state, c.retryable);
    if (!c.active) for (const el of edit.querySelectorAll<HTMLInputElement | HTMLButtonElement>('input,button')) el.disabled = true;
  }, lost);
  retry.onclick = () => { void c.retry(); };
  edit.onsubmit = e => {
    e.preventDefault();
    const { authority } = c.state;
    if (authority && !c.locked && c.active && browser.confirm('Mudar as alçadas de aprovação de ' + authority.organization.name + '?\nA mudança vale também para os registros em análise.')) {
      void c.save({ second: second.value, third: third.value }, browser.crypto.randomUUID());
    }
  };
  return c;
}
