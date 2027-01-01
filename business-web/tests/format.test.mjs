import test from 'node:test';
import assert from 'node:assert/strict';
import { compile } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const f = await load('format');
const { alertLine } = await load('operationspanel');
const { CAPABILITIES } = await load('subscriptionpanel');
const nbsp = '\u00a0';

test('dates use the shared short pt-BR format and never echo invalid input', () => {
  const at = '2026-11-28T15:04:05Z';
  assert.equal(f.dateTime(at), new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short' }).format(new Date(at)));
  assert.doesNotMatch(f.dateTime(at), /:05/);
  assert.match(f.moment(at), /:05/);
  for (const bad of ['', 'not-a-date', '2026-13-45T99:99:99Z']) {
    assert.equal(f.dateTime(bad), 'não informada');
    assert.equal(f.dateTime(bad, 'sem data'), 'sem data');
  }
});

test('a count of one takes the singular', () => {
  assert.equal(f.counted(1, 'parada', 'paradas'), '1 parada');
  assert.equal(f.counted(0, 'parada', 'paradas'), '0 paradas');
  assert.equal(f.counted(1200, 'parada', 'paradas'), '1.200 paradas');
});

test('money, prices, volumes, sizes and durations are human pt-BR units', () => {
  assert.equal(f.money(300000), `R$${nbsp}3.000,00`);
  assert.equal(f.money('29995'), `R$${nbsp}299,95`);
  assert.equal(f.money('x'), '—');
  assert.equal(f.money(-1), `-R$${nbsp}0,01`);
  assert.equal(f.money('9223372036854775807'), `R$${nbsp}92.233.720.368.547.758,07`);
  assert.equal(f.money(9007199254740992), '—');
  assert.equal(f.pricePerUnit(5999), `R$${nbsp}5,999/L`);
  assert.equal(f.quantity(200000), '200 L');
  assert.equal(f.quantity(1500, 'M3'), '1,5 m³');
  assert.equal(f.bytes(0), '0 bytes');
  assert.equal(f.bytes(4096), '4 KB');
  assert.equal(f.bytes(BigInt(1.5 * 1024 ** 3)), '1,5 GB');
  assert.equal(f.bytes(-1), '—');
  assert.equal(f.duration(45), '45 s');
  assert.equal(f.duration(900), '15 min');
  assert.equal(f.duration(14400), '4 h');
  assert.equal(f.duration(5400), '1 h 30 min');
  assert.equal(f.distance(850), '850 m');
  assert.equal(f.distance(12345), '12,3 km');
  assert.equal(f.product('GASOLINE_REGULAR'), 'Gasolina comum');
  assert.equal(f.product('PRIVATE_CODE'), 'Produto não identificado');
});

test('KPI values follow the indicator unit', () => {
  assert.equal(f.kpiValue('24000', 'centavos'), `R$${nbsp}240,00`);
  assert.equal(f.kpiValue('1250', 'centavos/km'), `R$${nbsp}12,50/km`);
  assert.equal(f.kpiValue('93.5', '%'), '93,5%');
  assert.equal(f.kpiValue('1234', 'count'), '1.234');
  assert.equal(f.kpiValue('7200', 's'), '2 h');
  assert.equal(f.kpiValue('', 'count'), 'Valor indisponível');
});

test('form inputs in human units convert to the integer units commands carry', () => {
  assert.equal(f.degreesToE7('-23.5505'), -235505000);
  assert.equal(f.degreesToE7('-46.6333'), -466333000);
  assert.equal(f.toMilli('5.999'), 5999);
  assert.equal(f.toMilli('200'), 200000);
  assert.equal(f.toCentavos('3000'), 300000);
  assert.equal(f.toCentavos('0.1'), 10);
  for (const bad of ['', '  ', 'abc', 'Infinity']) assert.ok(Number.isNaN(f.degreesToE7(bad)), bad);
  assert.equal(f.instant(''), '');
  assert.equal(f.instant('not-a-date'), '');
  assert.equal(f.instant('2026-12-01T10:00'), new Date('2026-12-01T10:00').toISOString());
  assert.match(f.instant('2026-12-01T10:00'), /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$/);
});

test('operational alerts and plan capabilities are labelled, never raw codes', () => {
  const line = alertLine({ kind: 'LONG_STOP', tripId: '7b0e2a54-0000-4000-8000-000000000100', eventKind: '', observedAt: '2026-11-18T10:00:00Z', durationSeconds: 14400, thresholdSeconds: 3600 });
  assert.match(line, /^Parada prolongada · viagem 7b0e2a54 · observado em .+ · duração 4 h \(limite 1 h\)$/);
  assert.doesNotMatch(line, /LONG_STOP|T10:00/);
  assert.match(alertLine({ kind: 'GEOFENCE', tripId: 'x', eventKind: 'EXIT', observedAt: '', durationSeconds: 0, thresholdSeconds: 0 }), /^Cerca geográfica \(saída\)/);
  assert.equal(alertLine({ kind: 'PRIVATE', tripId: 'x', eventKind: '', observedAt: '', durationSeconds: 0, thresholdSeconds: 0 }).startsWith('Alerta operacional'), true);
  assert.equal(CAPABILITIES.data, 'Abastevo Data (API de dados)');
  assert.equal(CAPABILITIES.organizations, 'Operações da empresa');
});
