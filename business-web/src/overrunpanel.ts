import { CATEGORY, DIMENSION } from './budgets.js';
import { money } from './format.js';
import { type OverLine } from './overruns.js';
import { type RecordRef, type reviewElements, type ReviewQueue } from './reviewqueue.js';

const date = (value: string) => value.split('-').reverse().join('/');
// A refused approval that a person may still make as an exception, or who has
// to decide it (B-BR-EMP-791..795). Built here because the page itself is at
// its size limit. `forms` are the decisions that a budget can refuse.
export function mountOverrun<I extends RecordRef, D extends RecordRef>(doc: Document, browser: Window, prefix: string, controller: () => ReviewQueue<I, D>, { el, node }: ReturnType<typeof reviewElements>, ...forms: string[]): () => void {
  const box = doc.createElement('section'), title = node('h4', 'Acima do orçamento'), text = node('p', ''), list = doc.createElement('ul'),
    form = doc.createElement('form'), label = node('label', 'Motivo da exceção'), reason = doc.createElement('input'), help = node('p', 'Até 280 caracteres. O limite do orçamento não muda. A exceção fica registrada com o seu motivo.'),
    send = node('button', 'Aprovar como exceção'), field = doc.createElement('div');
  box.id = prefix + '-overrun'; title.id = box.id + '-title'; title.tabIndex = -1; box.setAttribute('aria-labelledby', title.id); box.hidden = true;
  list.id = box.id + '-lines'; list.className = 'record-list'; list.setAttribute('aria-label', 'Limites que este gasto ultrapassa');
  form.id = box.id + '-form'; form.autocomplete = 'off'; send.type = 'submit'; send.className = 'button-primary';
  reason.id = label.htmlFor = box.id + '-reason'; reason.maxLength = 560; reason.required = true; help.id = box.id + '-help'; help.className = 'field-help';
  reason.setAttribute('aria-describedby', help.id + ' ' + prefix + '-status');
  field.append(label, reason, help); form.append(field, send); box.append(title, text, list, form);
  el(forms[0]).after(box);
  const name = (line: OverLine) => [DIMENSION[line.dimension], line.target && (controller().state.overrun?.names[line.target] || 'Referência ' + line.target.slice(-8)),
    Object.hasOwn(CATEGORY, line.category) ? CATEGORY[line.category as keyof typeof CATEGORY] : 'Outra categoria'].filter(Boolean).join(' · ');
  let shown: unknown = null;
  form.addEventListener('submit', event => {
    event.preventDefault();
    const { overrun, authority } = controller().state;
    if (controller().locked || !authority || overrun?.who !== 'AVAILABLE') return;
    const lines = overrun.lines.slice(0, 5).map(line => name(line) + ': ' + money(line.over) + ' acima do limite'), rest = overrun.lines.length - lines.length;
    if (browser.confirm('Aprovar acima do orçamento na empresa ' + authority.organization.name + '?\n' + lines.join('\n') + (rest ? '\nE mais ' + rest + (rest > 1 ? ' limites.' : ' limite.') : '') + '\nA exceção ficará registrada.')) void controller().except(reason.value);
  });
  // The box repeats the decision that was refused, so another choice closes it.
  for (const id of forms) for (const kind of ['input', 'change']) el(id).addEventListener(kind, () => controller().dismiss());
  return () => {
    const { overrun } = controller().state;
    box.hidden = !overrun;
    if (overrun === shown) return;
    shown = overrun;
    list.replaceChildren();
    if (!overrun) return;
    const { who, maximum, lines } = overrun;
    form.hidden = who !== 'AVAILABLE';
    text.textContent = who === 'OTHER_PERSON' ? 'Pode aprovar como exceção uma pessoa que analise este registro e cuide do orçamento de toda a empresa. Não pode ser quem registrou o gasto, o responsável por ele, quem propôs a correção, quem já aprovou nem alguém que substitua uma dessas pessoas.' :
      who === 'ABOVE_MAXIMUM' ? 'A empresa permite até ' + money(maximum) + ' acima de cada limite. Para aprovar este gasto, é preciso mudar essa regra na seção Orçamento da empresa.' :
      maximum === '0' ? 'A empresa permite passar destes limites com um motivo.' : 'A empresa permite até ' + money(maximum) + ' acima de cada limite, com um motivo.';
    for (const line of lines) {
      const item = doc.createElement('li'), facts = doc.createElement('dl');
      facts.className = 'record-fields';
      for (const [term, value] of [['Limite', money(line.limit)], ['Acima do limite, com este gasto', money(line.over)]]) facts.append(node('dt', term), node('dd', value));
      item.append(node('strong', name(line)), node('p', 'De ' + date(line.start) + ' até antes de ' + date(line.end)), facts);
      list.append(item);
    }
    (forms.map(id => el(id)).find(item => !item.hidden) ?? el(forms[0])).after(box);
    title.focus();
  };
}
