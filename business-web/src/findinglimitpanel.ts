import { type CompanyTransport } from './api.js';
import { count } from './format.js';
import { CHECKED, FindingLimits, LIMIT_NAMES, LIMITS, type LimitName } from './findinglimits.js';
import { FINDING_TYPES } from './intelligencepanel.js';
import { controls } from './privatepanel.js';

export function mountFindingLimits(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const { make, form, area, button, input, panel, title, heading, retry, update } = controls(doc, 'findinglimits');
  title.textContent = 'Limites dos achados';
  button(area(heading, 'state-actions'), 'load', 'Consultar limites', () => { void c.load(); });
  make(panel, 'p', 'help', 'O servidor confere os registros da empresa de hora em hora com estes limites. Um achado é uma pergunta sobre um registro, não uma prova. O intervalo e a folga do tanque também valem para os avisos na aprovação de abastecimentos.', 'field-help');
  const edit = form(panel, 'edit'), grid = area(edit, 'field-grid');
  const fields = {} as Record<LimitName, { box: HTMLInputElement; help: HTMLElement }>;
  for (const name of LIMIT_NAMES) {
    const box = input(grid, name, LIMITS[name], 'number');
    box.step = '1'; box.inputMode = 'numeric';
    const help = make(box.parentElement!, 'p', name + '-range', '', 'field-help');
    box.setAttribute('aria-describedby', help.id);
    fields[name] = { box, help };
  }
  const group = make(edit, 'fieldset', 'types');
  make(group, 'legend', '', 'O que conferir');
  const boxes = CHECKED.map(kind => {
    const label = make(group, 'label', '', '', 'check-label'), box = make(label, 'input', kind);
    box.type = 'checkbox'; box.value = kind; label.append(' ' + FINDING_TYPES[kind]);
    return box;
  });
  button(edit, 'save', 'Salvar limites');
  const rerun = form(panel, 'rerun');
  make(rerun, 'h3', '', 'Conferir um período agora');
  const period = area(rerun, 'field-grid');
  const from = input(period, 'from', 'Primeiro dia', 'date'), to = input(period, 'to', 'Último dia', 'date');
  button(rerun, 'run', 'Conferir período');
  let shown: FindingLimits['state']['settings'] = null;
  const c = new FindingLimits(api, state => {
    const { settings } = state;
    edit.hidden = !settings; rerun.hidden = !settings || !c.active || !c.canRun;
    if (!state.authority) rerun.reset();
    if (settings !== shown) {
      shown = settings; edit.reset();
      for (const name of LIMIT_NAMES) {
        const { box, help } = fields[name], range = settings?.ranges[name];
        box.min = String(range?.min ?? ''); box.max = String(range?.max ?? '');
        box.value = settings ? String(settings.values[name]) : '';
        help.textContent = range ? `De ${count(range.min)} a ${count(range.max)}.` : '';
      }
      for (const box of boxes) box.checked = !!settings?.enabled.includes(box.value);
    }
    update(state, c.retryable);
    if (!c.active) for (const el of edit.querySelectorAll<HTMLInputElement | HTMLButtonElement>('input,button')) el.disabled = true;
  }, lost);
  retry.onclick = () => { void c.retry(); };
  rerun.onsubmit = e => { e.preventDefault(); void c.detect(from.value, to.value, browser.crypto.randomUUID()); };
  edit.onsubmit = e => {
    e.preventDefault();
    const { authority } = c.state;
    if (!authority || c.locked || !c.active || !browser.confirm('Mudar os limites dos achados de ' + authority.organization.name + '?\nA próxima conferência retira os achados em aberto que deixarem de valer.')) return;
    const values = {} as Record<LimitName, string>;
    for (const name of LIMIT_NAMES) values[name] = fields[name].box.value;
    void c.save({ values, types: boxes.filter(box => box.checked).map(box => box.value) }, browser.crypto.randomUUID());
  };
  return c;
}
