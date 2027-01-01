// Calendar slots retain gaps even when a month was omitted from the snapshot.
const labels = 'jan fev mar abr mai jun jul ago set out nov dez'.split(' ');
const number = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 4 });
const serial = key => Number(key.slice(0, 4)) * 12 + Number(key.slice(5)) - 1;

function change(current, base) {
  if (current == null || base == null) return null;
  const delta = current - base;
  return { delta, percent: base ? delta / base * 100 : null };
}

export function fleetMonths(history) {
  const keys = Object.keys(history).sort();
  if (!keys.length) return [];
  if (keys.some(k => !/^\d{4}-(0[1-9]|1[012])$/.test(k))) throw new Error('Invalid fleet month');
  const rows = [];
  for (let n = serial(keys[0]); n <= serial(keys.at(-1)); n++) {
    const key = Math.floor(n / 12) + '-' + String(1 + n % 12).padStart(2, '0');
    const value = history[key] ?? null;
    if (value !== null && (!Number.isSafeInteger(value) || value < 0)) throw new Error('Invalid fleet observation');
    rows.push({ key, value, change: change(value, rows.at(-1)?.value), annual: change(value, rows.at(-12)?.value) });
  }
  return rows;
}

export function fleetWindows(rows) {
  return [...[3, 6, 12].filter(n => n + 1 < rows.length).map(n => rows.slice(-n - 1)), rows];
}

export function shortMonth(key, year = true) {
  return labels[Number(key.slice(5)) - 1] + (year ? '/' + key.slice(2, 4) : '');
}

function scale(values) {
  const low = Math.min(...values);
  const high = Math.max(...values);
  const target = Math.max(1, (high - low) / 6);
  const unit = 10 ** Math.floor(Math.log10(target));
  const step = [1, 2, 2.5, 5, 10].map(n => n * unit).find(n => n >= target && Number.isInteger(n));
  const base = Math.max(0, Math.floor(low / step) * step - (low === high ? 2 * step : 0));
  const lines = Math.max(4, Math.ceil((high - base) / step));
  const factor = high >= 1e6 && step >= 1000 ? 1e6 : high >= 1e3 && step >= 10 ? 1e3 : 1;
  const suffix = factor === 1e6 ? ' mi' : factor === 1e3 ? ' mil' : '';
  const ticks = Array.from({ length: lines + 1 }, (_, i) => number.format((base + (lines - i) * step) / factor) + suffix);
  return { ticks, y: n => Math.round(100 * (210 - 200 * (n - base) / (lines * step))) / 100 };
}

// The server draws the initial chart and inert templates for shorter periods.
// All metadata for the readout comes from the same monthly table.
export function plot(rows, id = 'fleet-fill') {
  const known = rows.map(r => r.value).filter(n => n !== null);
  if (!known.length) return '<p>Sem dados para este período.</p>';
  const { ticks, y } = scale(known);
  const segments = [[]];
  const marks = [];
  const labels = [];
  for (const [i, { key, value }] of rows.entries()) {
    labels.push(`<span>${shortMonth(key, !i || i === rows.length - 1 || key.endsWith('-01'))}</span>`);
    if (value === null) { segments.push([]); continue; }
    const x = rows.length === 1 ? 500 : Math.round(10000 * i / (rows.length - 1)) / 10;
    segments.at(-1).push([x, y(value)]);
    marks.push(`<circle data-month="${key}" cx="${x}" cy="${y(value)}" r="3"/>`);
  }
  const curves = segments.filter(s => s.length > 1).map(s => `<polygon points="${s[0][0]},210 ${s.join(' ')} ${s.at(-1)[0]},210" fill="url(#${id})"/>
    <polyline points="${s.join(' ')}" fill="none" stroke="currentColor" stroke-width="3.3" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>`).join('');
  const grid = ticks.map((_, i) => 'M0 ' + (10 + 200 * i / (ticks.length - 1)) + 'H1000').join('');
  return `<div class="market-plot" data-fleet-chart>
    <div class="market-y" aria-hidden="true">${ticks.map(t => '<span>' + t + '</span>').join('')}</div>
    <svg viewBox="0 0 1000 220" preserveAspectRatio="none" aria-hidden="true" focusable="false">
      <defs><linearGradient id="${id}" x2="0" y2="1"><stop stop-color="#26bb85" stop-opacity=".27"/><stop offset="1" stop-color="#26bb85" stop-opacity=".025"/></linearGradient></defs>
      <path d="${grid}" fill="none" stroke="#c6dcd4" stroke-dasharray="3 4" vector-effect="non-scaling-stroke"/>
      ${curves}<line stroke="currentColor" stroke-dasharray="5 5" visibility="hidden"/>${marks.join('')}
    </svg>
    <div class="market-axis" aria-hidden="true">${labels.join('')}</div>
    <div class="market-tip" hidden aria-hidden="true"><span></span><strong></strong><small></small></div>
  </div>`;
}

export function historyChart(history) {
  const rows = fleetMonths(history);
  return rows.length ? plot(rows.slice(-13)) : '';
}
