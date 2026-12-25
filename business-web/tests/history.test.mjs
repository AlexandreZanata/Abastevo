import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { createHash } from 'node:crypto';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { FuelHistory, interpret, model, columnsOf } = await load('history');
const { match, parseSheet } = await load('sheet');
const org = uuid(1), base = '/v1/orgs/' + org + '/fueling-imports/';
const auth = (over = {}, mode = 'SYNTHETIC') => ({ accountId: uuid(3), organization: { id: org, name: 'Empresa A', membershipId: uuid(4), dataMode: mode }, permissions: ['import.batch.run'], ...over });
const read = (text, pilot = false) => { const sheet = parseSheet(text); return interpret(sheet, match(columnsOf(pilot), sheet.header), pilot); };
const HEAD = 'Placa;Data;Hora;Combustível;Litros;Valor total;Tanque cheio;Km;Posto;Obs\n';

test('Brazilian dates, litres, money and readings are read exactly', () => {
  const rows = read(HEAD + 'ABC-1D23;03/11/2025;7:05;Diesel S10;1.150,125;R$ 6.900,75;Sim;125.300,5;Posto Um;nota\nF 2;2025-11-04 18:30:10;;etanol;80 L;400;não;1250:30;;\nF3;4/1/2025;;arla 32;20.5;99,9;;;;');
  assert.deepEqual(rows.map(r => r.problems), [[], [], []]);
  assert.deepEqual(rows[0].body, { line: 2, vehicle: 'ABC-1D23', day: '2025-11-03', time: '07:05', product: 'DIESEL_S10', quantity_milli: '1150125', paid_centavos: '690075', fill: 'FULL', reading: '125300.5', supplier_name: 'Posto Um', note: 'nota' });
  assert.deepEqual(rows[1].body, { line: 3, vehicle: 'F 2', day: '2025-11-04', time: '18:30', product: 'ETHANOL', quantity_milli: '80000', paid_centavos: '40000', fill: 'PARTIAL', reading: '1250:30' });
  assert.deepEqual(rows[2].body, { line: 4, vehicle: 'F3', day: '2025-01-04', product: 'ARLA_32', quantity_milli: '20500', paid_centavos: '9990', fill: 'UNKNOWN' });
});
test('what the sheet does not say clearly is a problem of its line, never a guess', () => {
  const rows = read(HEAD + 'A;03/11/25;;Diesel;x;1,234;talvez;dez;;\n;31/02/2025;25:00;;;;;;;\nB;03/11/2025;7h;Diesel S10;-5;-1;;-3;;' + 'n'.repeat(281));
  assert.match(rows[0].problems.join('; '), /data como 31\/12\/2025, e não “03\/11\/25”.*combustível não reconhecido: “Diesel”.*litros não reconhecidos: “x”.*total pago não reconhecido: “1,234”.*sim ou não, e não “talvez”.*leitura do medidor não reconhecida: “dez”/);
  assert.match(rows[1].problems.join('; '), /falta placa.*falta combustível.*falta litros.*falta total pago.*hora como 07:30, e não “31\/02\/2025”/);
  assert.match(rows[2].problems.join('; '), /observação tem texto longo demais.*litros não reconhecidos.*total pago não reconhecido.*leitura/);
  assert.ok(rows.every(r => r.body === null));
  const [note, supplier, company] = read(HEAD + 'A;03/11/2025;;Diesel S10;1;1;;;;motorista 000.000.001-91\nA;04/11/2025;;Diesel S10;1;1;;;Posto 00000000191;\nA;05/11/2025;;Diesel S10;1;1;;;Posto 00.000.000/0001-91;');
  assert.match(note.problems.join(), /observação tem um número com o formato de CPF/); assert.match(supplier.problems.join(), /fornecedor tem um número com o formato de CPF/);
  assert.deepEqual([note.body, supplier.body, company.problems], [null, null, []]);
});
test('B-BR-017: the note and the supplier are refused for the CPF shapes that the server refuses, and for no other number', () => {
  const examples = fs.readFileSync(new URL('../../contracts/testdata/privacy/cpf-shape-v1.psv', import.meta.url), 'utf8').trim().split('\n').slice(1).map(row => row.split('|'));
  assert.ok(examples.length >= 25);
  for (const [text, without, why] of examples) {
    const rows = read(HEAD + `A;03/11/2025;;Diesel S10;1;1;;;;${text}\nA;04/11/2025;;Diesel S10;1;1;;;${text};`);
    assert.deepEqual(rows.map(r => /formato de CPF/.test(r.problems.join())), [text !== without, text !== without], why);
  }
});
test('the model reads back clean, a pilot has no plate, and an unknown column never travels', () => {
  for (const pilot of [false, true]) { const [row] = read(model(pilot), pilot); assert.deepEqual(row.problems, []); assert.equal(model(pilot).includes('ABC1D23'), !pilot); }
  assert.deepEqual(read('Placa;Data;Combustível;Litros;Total;Motorista;CPF\nA;01/11/2025;S10;1;1;Nome Sintético;sem-numero', false).map(r => /Sintético|sem-numero/.test(JSON.stringify(r))), [false]);
  assert.match(read('Placa;Data;Combustível;Litros;Total\nA;01/11/2025;S10;1;1', true)[0].problems.join(), /falta número de frota/);
});

const TEXT = HEAD + 'A1;03/11/2025;;Diesel S10;100;600;sim;1000;;\nA1;10/11/2025;;Diesel S10;90;540;sim;900;;\nZZ;11/11/2025;;Diesel S10;80;480;;;;\nA1;12/11/25;;Diesel S10;70;420;;;;';
const batch = (id, over = {}) => ({ import_id: id, source: 'PASTED', content_sha256: 'a'.repeat(64), imported_at: '2026-12-22T10:00:00Z', imported_by: 'Ana', lines: 2, vehicles: 1, doubts: 1, first_day: '2025-11-03', last_day: '2025-11-10', quantity_milli: '190000', paid_centavos: '114000', ...over });
const line = n => ({ line: n, asset_id: uuid(50), vehicle: 'Caminhão', identifier: 'A1', day: '2025-11-03', product: 'DIESEL_S10', quantity_milli: 100000, paid_centavos: 60000, fill: 'FULL', meter_kind: 'ODOMETER', reading: 1000000, reading_in_doubt: false });
function fixture(over = () => undefined, who = auth()) {
  const calls = []; let n = 100, lost = '';
  const c = new FuelHistory({ async privatePost(p, b, signal) {
    if (signal?.aborted) throw new ApiError('cancelled');
    calls.push([p.slice(base.length), structuredClone(b)]); const special = over(p.slice(base.length), b, calls); if (special instanceof Error) throw special; if (special) return special;
    if (p === base + 'preview') return { preview: { accepted: 2, refused: 1, doubts: 1, quantity_milli: '190000', paid_centavos: '114000', problems: [{ line: 3, code: 'READING_IN_DOUBT' }, { line: 4, code: 'VEHICLE_UNKNOWN' }] }, preview_token: 'proof', data_mode: 'SYNTHETIC' };
    if (p === base + 'confirm') return { import: batch(b.operation_id), replayed: false, data_mode: 'SYNTHETIC' };
    if (p === base + 'list') return { items: b.cursor ? [batch(uuid(61))] : [batch(uuid(60))], next_cursor: b.cursor ? '' : 'next', data_mode: 'SYNTHETIC' };
    if (p.endsWith('/read')) return { import: batch(uuid(60)), lines: b.cursor ? [line(3)] : [line(2)], next_cursor: b.cursor ? '' : 'more', data_mode: 'SYNTHETIC' };
    return { import: batch(uuid(60), { undone: { reason: b.reason, undone_at: '2026-12-22T11:00:00Z', undone_by: 'Ana' } }), replayed: false, data_mode: 'SYNTHETIC' };
  } }, () => {}, v => { lost = v; }, () => uuid(++n));
  c.select(who); return { c, calls, lost: () => lost };
}
test('the preview stores nothing, names every problem, and the confirmation carries its proof', async () => {
  const { c, calls } = fixture();
  await c.open(TEXT);
  assert.equal(calls.length, 1); assert.equal(calls[0][0], 'preview');
  assert.deepEqual([calls[0][1].source, calls[0][1].content_sha256, calls[0][1].lines.map(l => l.line)], ['PASTED', createHash('sha256').update(TEXT).digest('hex'), [2, 3, 4]]);
  assert.match(c.state.message, /2 abastecimentos podem ser importados\. 2 linhas não entram\. Nada foi gravado/);
  assert.deepEqual(c.state.rows.map(r => [r.problems.length, r.doubt]), [[0, false], [0, true], [1, false], [1, false]]);
  await c.confirm(); const sent = calls[1][1];
  assert.equal(calls[1][0], 'confirm'); assert.equal(sent.preview_token, 'proof'); assert.notEqual(sent.operation_id, calls[0][1].operation_id); assert.deepEqual(sent.lines, calls[0][1].lines);
  assert.equal(c.state.stored.id, sent.operation_id); assert.equal(c.state.message, '2 abastecimentos importados.');
  assert.equal(c.report, '\uFEFFLinha;Situação;Motivo\r\n"3";"Leitura não usada";"a leitura contradiz outras leituras deste veículo. O abastecimento entra, mas esta leitura não é usada"\r\n"4";"Não importada";"não há veículo desta empresa com esta placa ou este número de frota"\r\n"5";"Não importada";"use a data como 31/12/2025, e não “12/11/25”"\r\n');
  await c.confirm(); await c.preview(); assert.equal(calls.length, 2);
  c.reset(); assert.equal(c.state.sheet, null); assert.equal(c.state.batches.length, 1);
});
test('a lost answer repeats the same request, and a changed company asks for a new preview', async () => {
  let down = true; const { c, calls } = fixture(p => { if (p === 'confirm' && down) { down = false; return new ApiError('unavailable'); } });
  await c.open(TEXT); await c.confirm();
  assert.ok(c.retryable); await c.preview(); c.reset(); assert.equal(calls.length, 2);
  await c.retry(); assert.deepEqual(calls[2], calls[1]); assert.ok(c.state.stored);
  const other = fixture(p => p === 'confirm' ? new ApiError('conflict', 'CONFLICT') : undefined);
  await other.c.open(TEXT); await other.c.confirm();
  assert.match(other.c.state.message, /Nada foi gravado\. Confira as linhas de novo/); assert.equal(other.c.state.preview, null); assert.equal(other.c.state.rows.length, 4); assert.equal(other.c.state.rows[3].problems.length, 1);
  await other.c.confirm(); assert.equal(other.calls.length, 2); await other.c.preview(); assert.ok(other.c.state.preview);
});
test('an answer that does not add up is refused, never confirmed', async () => {
  const good = { accepted: 2, refused: 1, doubts: 1, quantity_milli: '190000', paid_centavos: '114000', problems: [{ line: 3, code: 'READING_IN_DOUBT' }, { line: 4, code: 'VEHICLE_UNKNOWN' }] };
  for (const bad of [{ accepted: 3 }, { doubts: 0 }, { refused: 0 }, { problems: [] }, { problems: [{ line: 9, code: 'TOO_OLD' }] }, { problems: [{ line: 3, code: 'NEW' }, { line: 4, code: 'TOO_OLD' }] }, { quantity_milli: 190000 }]) {
    const { c } = fixture(p => p === 'preview' ? { preview: { ...good, ...bad }, preview_token: 'x', data_mode: 'SYNTHETIC' } : undefined);
    await c.open(TEXT); assert.equal(c.state.preview, null, JSON.stringify(bad));
  }
  for (const bad of [{ import_id: uuid(9) }, { lines: 3 }, { paid_centavos: '1' }]) {
    const { c } = fixture((p, b) => p === 'confirm' ? { import: batch(b.operation_id, bad), replayed: false, data_mode: 'SYNTHETIC' } : undefined);
    await c.open(TEXT); await c.confirm(); assert.equal(c.state.stored, null, JSON.stringify(bad));
  }
});
test('batches are read page by page and undone whole, once, with a reason', async () => {
  const { c, calls } = fixture();
  await c.list(); await c.list(true); assert.deepEqual(c.state.batches.map(b => b.id), [uuid(60), uuid(61)]);
  await c.read(uuid(60)); assert.equal(c.state.next, 'more'); await c.read(uuid(60), true); assert.deepEqual(c.state.lines.map(l => l.line), [2, 3]);
  await c.undo(' '); assert.match(c.state.message, /motivo/); assert.equal(calls.length, 4);
  await c.undo('Planilha errada'); assert.deepEqual([calls[4][0], calls[4][1].reason], [uuid(60) + '/reverse', 'Planilha errada']);
  assert.equal(c.state.opened.undone.reason, 'Planilha errada'); assert.ok(c.state.batches[0].undone); await c.undo('De novo'); assert.equal(calls.length, 5);
  const closed = fixture(p => p.endsWith('/reverse') ? new ApiError('conflict', 'PERIOD_LOCKED') : undefined);
  await closed.c.list(); await closed.c.read(uuid(60)); await closed.c.undo('Planilha errada'); assert.match(closed.c.state.message, /mês fechado/);
});
test('only a right over the whole company imports, and a sheet too large never leaves', async () => {
  for (const who of [auth({ permissions: [] }), auth({ permissions: ['fin.payment.record'] }), auth({ permissions: [], partial: ['import.batch.run'] })]) { const { c, calls } = fixture(undefined, who); await c.open(TEXT); await c.list(); assert.equal(calls.length, 0); }
  const { c, calls } = fixture();
  await c.open(new Uint8Array(1024 * 1024 + 1)); assert.match(c.state.message, /1 MB/);
  await c.open(HEAD + ('A;03/11/2025;;Diesel S10;1;1;;;' + '😀'.repeat(120) + ';' + '😀'.repeat(280) + '\n').repeat(500)); assert.equal(calls.length, 0); assert.match(c.state.message, /1 MB|texto demais/);
  await c.open('coluna\nx'); assert.match(c.state.message, /Escolha as colunas/); assert.equal(calls.length, 0);
});
