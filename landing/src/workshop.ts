// Keep examples local and send values through the same validation as manual entries.
const examples: Record<string, Record<string, string | boolean>> = {
  'etanol-ou-gasolina': { gasolina: '6.29', etanol: '4.19' },
  'consumo-medio': { distancia: '412', litros: '35.6', preco: '6.29' },
  'custo-de-viagem': { distancia: '430', consumo: '12', preco: '6.29', pedagio: '45.80', pessoas: '2', ida_e_volta: true },
  'calculadora-de-frete': { trajeto: 'distancia', distancia_km: '430', pedagio_km: '45.80', diesel_preco: '6.25', diesel_consumo: '2.8' },
  'custo-por-km': { preco_combustivel: '6.29', consumo: '12', tarifa_kwh: '0.95', consumo_eletrico: '6.5', km_mes: '1200' },
  'encher-o-tanque': { capacidade: '48', nivel: '25', preco: '6.29', consumo: '12' },
};

function changed(field: HTMLInputElement | HTMLSelectElement): boolean {
  if (field instanceof HTMLSelectElement) {
    return field.selectedIndex !== Math.max(0, Array.from(field.options).findIndex(option => option.defaultSelected));
  }
  if (field.type === 'checkbox' || field.type === 'radio') return field.checked !== field.defaultChecked;
  return field.value !== field.defaultValue;
}

let observer: MutationObserver | undefined;
function start(): void {
  observer?.disconnect();
  const panel = document.querySelector<HTMLElement>('[data-calc-page]');
  const form = panel?.querySelector<HTMLFormElement>('form[data-tool],form[data-road-freight]');
  const result = panel?.querySelector<HTMLElement>('[data-tool-result]');
  const box = panel?.querySelector<HTMLElement>('.result-box');
  const example = panel?.querySelector<HTMLButtonElement>('.sample');
  const note = panel?.querySelector<HTMLElement>('.sample-notice');
  const hint = panel?.querySelector<HTMLElement>('.tutorial');
  const values = examples[panel?.dataset.current ?? ''];
  if (!panel || !form || !result || !box || !example || !note || !hint || !values || form.inert) return;

  const fields = Array.from(panel.querySelectorAll<HTMLInputElement | HTMLSelectElement>('.calc-form input, .calc-form select'));
  let reveal = false;
  const refresh = (): void => {
    const ready = !!result.querySelector('.result-value');
    const invalid = !!panel.querySelector('[aria-invalid="true"]');
    example.hidden = ready || invalid || fields.some(changed) || !!panel.querySelector('.tool-sample:not([hidden])');
    box.classList.toggle('has-value', ready);
    box.classList.toggle('has-error', invalid);
    hint.hidden = ready || invalid || fields.some(field => field.name.startsWith('consumo_') && field.value);
    if (ready && reveal) {
      reveal = false;
      requestAnimationFrame(() => {
        if (!box.isConnected) return;
        const rect = box.getBoundingClientRect();
        if (rect.top < 128 || rect.top > innerHeight - 180 || innerWidth < 880) box.scrollIntoView({ block: 'start' });
      });
    }
  };
  const edit = (): void => {
    note.hidden = true;
    reveal = false;
    refresh();
  };
  panel.querySelector('[data-tool-clear]')?.addEventListener('click', edit);
  panel.addEventListener('input', edit);
  panel.addEventListener('change', edit);
  panel.addEventListener('click', event => {
    if (event.target instanceof Element && event.target.closest('[data-step]')) edit();
  });
  form.addEventListener('submit', () => {
    reveal = !panel.querySelector('[aria-invalid="true"]');
    refresh();
  });
  example.addEventListener('click', () => {
    refresh();
    if (example.hidden) return;
    const decimal = document.documentElement.lang.startsWith('en') ? '.' : ',';
    for (const [name, value] of Object.entries(values)) {
      const field = form.elements.namedItem(name);
      if (field instanceof HTMLInputElement && typeof value === 'boolean') field.checked = value;
      else if ((field instanceof HTMLInputElement || field instanceof HTMLSelectElement || field instanceof RadioNodeList) && typeof value === 'string') {
        field.value = value.replace('.', decimal);
      }
    }
    form.dispatchEvent(new Event('input', { bubbles: true }));
    note.hidden = false;
    form.requestSubmit();
    box.focus({ preventScroll: true });
  });
  observer = new MutationObserver(refresh);
  observer.observe(result, { childList: true });
  refresh();
}

document.addEventListener('abastevo:page', start);
document.addEventListener('keydown', event => {
  const menu = document.querySelector<HTMLDetailsElement>('.section-list[open]');
  if (event.key === 'Escape' && menu) {
    menu.open = false;
    menu.querySelector('summary')?.focus();
  }
});
document.addEventListener('click', event => {
  const menu = document.querySelector<HTMLDetailsElement>('.section-list[open]');
  if (menu && event.target instanceof Element && (!menu.contains(event.target) || event.target.closest('a'))) menu.open = false;
});
if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', start);
else start();
export {};
