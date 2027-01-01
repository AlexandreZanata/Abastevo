// The daily worker validates the source file. Validate the public wire format
// independently so a partial response cannot mix editions on the page.
const products = ['GASOLINE_REGULAR', 'ETHANOL', 'DIESEL_S10'] as const;
type Edition = {
  start: string;
  end: string;
  source: string;
  sha256: string;
  milliBRLPerLitre: Record<typeof products[number], number>;
};

const day = 86400000;
const date = (iso: string) => {
  const value = Date.parse(iso + 'T00:00:00Z');
  if (!Number.isFinite(value) || new Date(value).toISOString().slice(0, 10) !== iso) throw Error('Invalid day');
  return value;
};

function period(first: string, last: string, through: string): string {
  const short = (iso: string) => iso.split('-').reverse().join('/');
  const start = short(first).slice(0, first.slice(0, 7) === last.slice(0, 7) ? 2 : first.slice(0, 4) === last.slice(0, 4) ? 5 : 10);
  return [start, through, short(last)].join(' ');
}

function read(raw: Edition) {
  const start = date(raw.start);
  const end = date(raw.end);
  const today = Math.floor(Date.now() / day) * day;
  const url = new URL(raw.source);
  if (new Date(start).getUTCDay() !== 0 || end - start !== 6 * day || end >= today ||
      !/^sha256:[a-f0-9]{64}$/.test(raw.sha256) || url.origin !== 'https://www.gov.br' ||
      url.search || url.hash || url.username || url.password ||
      !/^\/anp\/pt-br\/assuntos\/precos-e-defesa-da-concorrencia\/(?:precos|arquivos-precos)\/arquivos-lpc\/.+\.xlsx$/i.test(url.pathname)) throw Error('Invalid summary');
  const values = products.map(id => {
    const milli = raw.milliBRLPerLitre[id];
    if (!Number.isInteger(milli) || milli < 1500 || milli > 20000) throw Error('Invalid price');
    const cents = Math.floor((milli + 5) / 10);
    return String(Math.floor(cents / 100)) + ',' + String(cents % 100).padStart(2, '0');
  });
  return { values, start: raw.start, end: raw.end, href: url.href, stale: today - end > 11 * day };
}

function apply(figure: HTMLElement, edition: ReturnType<typeof read>) {
  const caption = figure.querySelector('figcaption')!;
  const link = caption.querySelector('a')!;
  products.forEach((id, index) => {
    const price = edition.values[index];
    const digits = price.replace(',', '').padStart(4);
    const group = figure.querySelector(`[data-display="${id}"]`)!;
    group.setAttribute('transform', `translate(${digits[0] === ' ' ? -9 : 1}) skewX(-5)`);
    group.querySelectorAll('use').forEach((slot, i) => {
      slot.setAttribute('visibility', digits[i] === ' ' ? 'hidden' : 'visible');
      slot.setAttribute('href', '#pump-d' + (digits[i].trim() || '10'));
    });
    group.querySelector('path')!.setAttribute('visibility', 'visible');
    figure.querySelector(`[data-national="${id}"]`)!.textContent = price + ' R$/L';
  });
  caption.firstElementChild!.textContent = figure.dataset.title + ' · ';
  link.href = edition.href;
  link.hidden = false;
  caption.lastElementChild!.textContent = ' · ' + period(edition.start, edition.end, figure.dataset.through!) +
    (edition.stale ? ' · ' + figure.dataset.stale : '');
}

let pending = false;
let last: ReturnType<typeof read> | undefined;
async function refresh() {
  const figure = document.querySelector<HTMLElement>('.lp-hero-art[data-through]');
  if (!figure || pending) return;
  pending = true;
  try {
    const response = await fetch('/dados/anp/medias-nacionais.json', {
      credentials: 'omit', redirect: 'error', signal: AbortSignal.timeout(8000),
    });
    if (!response.ok) return;
    const edition = read(await response.json());
    if (!last || edition.start >= last.start) last = edition;
  } catch {
    // Keep the previous complete edition or the server-rendered unavailable state.
  } finally {
    pending = false;
    if (last && figure.isConnected) apply(figure, last);
  }
}

void refresh();
document.addEventListener('abastevo:page', refresh);
window.addEventListener('pageshow', event => { if (event.persisted) void refresh(); });
