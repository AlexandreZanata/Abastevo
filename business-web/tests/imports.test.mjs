import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { Imports } = await load('imports');
const { decode, guess, interpret, model, parseSheet, MAX_ROWS } = await load('sheet');
const org = uuid(1), base = '/v1/orgs/' + org + '/', matriz = uuid(10), sul = uuid(11);
const units = [{ id: matriz, name: 'Matriz', code: 'M1' }, { id: sul, name: 'São Félix', code: 'SF' }];
const auth = (over = {}, mode = 'SYNTHETIC') => ({ accountId: uuid(3), organization: { id: org, name: 'Empresa A', membershipId: uuid(4), dataMode: mode }, permissions: ['idn.employee.manage', 'fleet.asset.manage', 'fleet.asset.read'], ...over });
const read = (kind, text, pilot = false, fallback = '') => { const sheet = parseSheet(text); return interpret(kind, sheet, guess(kind, sheet.header, pilot), units, fallback, pilot); };

test('a sheet saved by Excel in Portuguese is read whatever its separator and encoding', () => {
  const latin = Uint8Array.from([0x4e, 0x6f, 0x6d, 0x65, 0x3b, 0x46, 0x75, 0x6e, 0xe7, 0xe3, 0x6f, 0x0a, 0x4a, 0x6f, 0xe3, 0x6f, 0x3b, 0x78]);
  assert.deepEqual(parseSheet(decode(latin)), { header: ['Nome', 'Função'], rows: [{ line: 2, cells: ['João', 'x'] }] });
  const wide = Uint8Array.from([0xff, 0xfe, ...[...'Nome\tFunção\r\nAna\tx'].flatMap(c => [c.charCodeAt(0) & 255, c.charCodeAt(0) >> 8])]);
  assert.deepEqual(parseSheet(decode(wide)).rows[0].cells, ['Ana', 'x']);
  assert.deepEqual(parseSheet('\uFEFF\r\nnome,cargo\r\n"Silva, Ana ""Aninha""","a\nb"\r\n,\r\nBia,c\r\n'), { header: ['nome', 'cargo'], rows: [{ line: 3, cells: ['Silva, Ana "Aninha"', 'a\nb'] }, { line: 5, cells: ['Bia', 'c'] }] });
  for (const bad of ['', 'nome\n', 'nome\n"aberta', 'PK\u0000x\ny', Array(42).join(';') + '\na', 'n\n' + 'a\n'.repeat(MAX_ROWS + 1), 'n\n' + 'a'.repeat(5000)]) assert.throws(() => parseSheet(bad), /[a-z]/);
  assert.equal(parseSheet('n\n' + 'a\n'.repeat(MAX_ROWS)).rows.length, MAX_ROWS);
});
test('employee rows find their columns and unit, and a wrong row says what to correct', () => {
  const rows = read('EMPLOYEES', 'Nome Completo;MATRÍCULA;Função;Filial;E-mail;Salário\nAna;1;Motorista;sao felix;ana@empresa.com;9\nBia;2;;M1;;\nCaio;1;;Norte;caio;\n;4;;;;');
  assert.deepEqual(rows[0].body, { display_name: 'Ana', registration_number: '1', work_email: 'ana@empresa.com', work_phone: '', job_title: 'Motorista', home_unit_id: sul });
  assert.equal(rows[1].body.home_unit_id, matriz);
  assert.equal(rows[2].body, null); assert.match(rows[2].problem, /unidade “Norte” não encontrada.*e-mail incompleto.*matrícula repetida na linha 2/);
  assert.match(rows[3].problem, /falta nome/); assert.equal(rows[3].line, 5);
  assert.equal(JSON.stringify(rows).includes('Salário'), false);
});
test('vehicle rows read Brazilian numbers, defaults and identifiers', () => {
  const rows = read('VEHICLES', 'nome;frota;placa;categoria;tipo;combustível;tanque;hodômetro\nCaminhão;F-1;abc-1d23;Pesados;;Diesel S10;1.200;125.300,5\nTrator;T1;;Agrícola;Máquina;diesel s500;80,5;1250:30\nArado;A1;;Agrícola;Implemento;;;\nX;f 1;ABC1D2;Y;Avião;querosene;0;dez', false, matriz);
  assert.deepEqual(rows[0].body, { kind: 'VEHICLE', name: 'Caminhão', fleet_number: 'F-1', plate: 'abc-1d23', serial_number: '', usage_basis: 'DISTANCE', unit_id: matriz, category: { new_label: 'Pesados' }, tanks: [{ role: 'MAIN', capacity_milli: '1200000', products: ['DIESEL_S10'] }], expected_consumption: [] });
  assert.equal(rows[0].reading, '125300500'); assert.ok(rows[0].facts.includes('Hodômetro 125.300,5 km') && rows[0].facts.includes('Diesel S10, tanque de 1200 L'));
  assert.deepEqual([rows[1].body.usage_basis, rows[1].reading, rows[1].body.tanks[0].capacity_milli], ['HOURS', '4501800', '80500']);
  assert.deepEqual([rows[2].body.kind, rows[2].body.tanks, rows[2].reading], ['IMPLEMENT', [], '']);
  assert.match(rows[3].problem, /tipo “Avião” não reconhecido.*placa precisa.*frota repetida na linha 2.*combustível “querosene”.*tanque “0”.*leitura “dez”/);
  assert.match(read('VEHICLES', 'nome;categoria\nA;B')[0].problem, /número de frota, a placa ou o número de série/);
});
test('a pilot company imports no contact, plate or serial number, and the model reads back clean', () => {
  const [row] = read('EMPLOYEES', 'nome;email;telefone\nM-01;a@b.com;659', true);
  assert.deepEqual([row.body.work_email, row.body.work_phone, row.facts.some(v => v.includes('@'))], ['', '', false]);
  assert.match(read('VEHICLES', 'nome;placa;categoria\nA;ABC1D23;B', true)[0].problem, /falta o número de frota/);
  for (const kind of ['EMPLOYEES', 'VEHICLES']) for (const pilot of [false, true]) {
    const [v] = read(kind, model(kind, pilot), pilot); assert.equal(v.problem, '', kind); assert.equal(/ABC1D23|exemplo@/.test(model(kind, pilot)), !pilot);
  }
});

function fixture(over = () => undefined, who = auth()) {
  const calls = [], assets = new Map(); let n = 100, lost = '';
  const asset = (id, body, extra = {}) => ({ id, state: 'DRAFT', revision: 1, data_mode: 'SYNTHETIC', name: body.name, kind: body.kind, usage_basis: body.usage_basis, unit_id: body.unit_id, plate: body.plate, serial_number: '', fleet_number: body.fleet_number,
    category: { id: uuid(20), label: body.category.new_label }, tanks: body.tanks.map(t => ({ ...t, unit: 'L' })), expected_consumption: [], ...extra });
  const c = new Imports({ async privatePost(p, b, signal) {
    if (signal?.aborted) throw new ApiError('cancelled');
    calls.push([p, structuredClone(b)]); const special = over(p, b, calls); if (special instanceof Error) throw special; if (special) return special;
    const path = p.slice(base.length), mode = { data_mode: 'SYNTHETIC', replayed: false };
    if (path === 'units/list') return { items: units.map(u => ({ ...u, state: 'ACTIVE' })), next_cursor: '' };
    if (path === 'employees/create') return { ...mode, employee_id: uuid(++n) };
    if (path === 'fleet/assets/create') { const id = uuid(++n); assets.set(id, asset(id, b)); return { ...mode, asset_id: id, state: 'DRAFT', revision: 1 }; }
    const [, , id, action] = path.split('/'), at = assets.get(id);
    if (action === 'read') return at;
    if (path.endsWith('meters/list')) return { items: at.revision > 1 ? [{ id: uuid(90), asset_id: id, label: 'Principal', kind: 'ODOMETER' }] : [], next_cursor: '' };
    if (path.endsWith('meters/install')) { at.revision = 2; return { ...mode, asset_id: id, revision: 2, meter_id: uuid(90), segment_id: uuid(91), opening_reading_id: b.opening_reading_id }; }
    if (action === 'activate') { at.revision = 3; at.state = 'ACTIVE'; return { ...mode, asset_id: id, state: 'ACTIVE', revision: 3 }; }
    throw new Error(p);
  } }, () => {}, message => { lost = message; });
  c.select(who); return { c, calls, lost: () => lost, sent: () => calls.filter(([, b]) => b.operation_id) };
}
const people = 'nome;matrícula\nAna;1\nBia;2\nCaio;3\nDora;\n;9';

test('BR-IMPORT-001: nothing is sent before the confirmation and each row keeps its own result', async () => {
  const { c, sent } = fixture((p, b) => b.display_name === 'Bia' ? new ApiError('invalid', 'VALIDATION_FAILED', ['registration_number']) : b.display_name === 'Dora' ? new ApiError('review', 'DUPLICATE_REVIEW_REQUIRED') : b.display_name === 'Caio' ? new ApiError('invalid', 'VALIDATION_FAILED') : undefined);
  await c.open('EMPLOYEES', people);
  assert.equal(sent().length, 0); assert.match(c.state.message, /4 linhas prontas e 1 com problema.*Nada foi gravado/);
  await c.apply();
  assert.deepEqual(c.state.rows.map(v => v.outcome), ['SAVED', 'EXISTS', 'REFUSED', 'EXISTS', 'WAITING']);
  assert.match(c.state.rows[1].reason, /matrícula/); assert.match(c.state.rows[3].reason, /parecido/);
  assert.match(c.state.message, /1 linha cadastrada, 2 já existiam, 1 recusada/);
  assert.deepEqual(c.report.split('\r\n').slice(0, 3), ['\uFEFFLinha;Situação;Motivo', '"3";"Já existe";"Outro funcionário já usa esta matrícula."', '"4";"Recusada";"O servidor recusou os dados desta linha."']);
  assert.equal(/Ana|Bia|Caio|Dora/.test(c.report), false); assert.match(c.report, /"6";"Não importada";"falta nome"/);
  assert.equal(sent().length, 4); assert.ok(sent().every(([, b]) => b.allow_possible_duplicate === false && b.schema_version === 1)); assert.equal(new Set(sent().map(([, b]) => b.operation_id)).size, 4);
  await c.apply(); assert.equal(sent().length, 4);
});
test('a lost answer stops the import and the same request is repeated when it continues', async () => {
  let down = true;
  const { c, sent } = fixture((_, b) => b.display_name === 'Bia' && down ? new ApiError('unavailable') : undefined);
  await c.open('EMPLOYEES', people); await c.apply();
  assert.deepEqual(c.state.rows.map(v => v.outcome).slice(0, 3), ['SAVED', 'UNKNOWN', 'WAITING']); assert.match(c.state.message, /parou na linha 3/); assert.equal(sent().length, 2);
  c.choose({ field: 'name', column: 1 }); assert.equal(c.state.rows[0].outcome, 'SAVED');
  down = false; await c.apply();
  assert.equal(c.state.rows.filter(v => v.outcome === 'SAVED').length, 4); assert.deepEqual(sent()[1], sent()[2]); assert.equal(sent().length, 5);
});
test('a vehicle with unit, tank and reading becomes active; without them it stays a draft that says what is missing', async () => {
  const sheet = 'nome;frota;categoria;unidade;combustível;tanque;km\nA;1;Leves;Matriz;Etanol;50;1000\nB;2;Leves;;Etanol;50;1000\nC;3;Leves;Matriz;;;';
  const { c, calls } = fixture(); await c.open('VEHICLES', sheet); await c.apply();
  assert.deepEqual(c.state.rows.map(v => v.outcome), ['SAVED', 'PARTIAL', 'PARTIAL']); assert.match(c.state.rows[1].reason, /falta a unidade\. Complete/); assert.match(c.state.rows[2].reason, /falta o tanque e a leitura/);
  const install = calls.find(([p]) => p.endsWith('meters/install'))[1]; assert.deepEqual([install.kind, install.opening_value, install.revision], ['ODOMETER', '1000000', 1]);
  assert.equal(calls.filter(([p]) => p.endsWith('/activate')).length, 1);
  const quiet = fixture(); await quiet.c.open('VEHICLES', sheet); quiet.c.choose({ activate: false }); await quiet.c.apply();
  assert.equal(quiet.calls.some(([p]) => p.endsWith('/activate')), false); assert.equal(quiet.c.state.rows[0].reason, 'Salva como rascunho.');
  const full = fixture(p => p.endsWith('/activate') ? new ApiError('denied', 'ENTITLEMENT_REQUIRED') : undefined); await full.c.open('VEHICLES', sheet); await full.c.apply();
  assert.match(full.c.state.rows[0].reason, /plano da empresa/); assert.equal(full.c.state.rows[2].outcome, 'PARTIAL');
});
test('a vehicle whose activation was not answered is not created twice', async () => {
  let down = true;
  const { c, calls } = fixture(p => p.endsWith('/activate') && down ? new ApiError('unavailable') : undefined);
  await c.open('VEHICLES', 'nome;frota;categoria;unidade;combustível;tanque;km\nA;1;Leves;Matriz;Etanol;50;1000'); await c.apply();
  assert.equal(c.state.rows[0].outcome, 'UNKNOWN'); down = false; await c.apply();
  assert.equal(c.state.rows[0].outcome, 'SAVED'); assert.equal(calls.filter(([p]) => p.endsWith('assets/create')).length, 1);
  const activations = calls.filter(([p]) => p.endsWith('/activate')); assert.equal(activations[0][1].operation_id, activations[1][1].operation_id);
});
test('lost permission stops, an expired proof closes, another company forgets the sheet', async () => {
  const denied = fixture(p => p.endsWith('employees/create') ? new ApiError('denied', 'FORBIDDEN') : undefined); await denied.c.open('EMPLOYEES', people); await denied.c.apply();
  assert.equal(denied.sent().length, 1); assert.match(denied.c.state.message, /recusou o acesso/); assert.equal(denied.c.state.rows[0].outcome, 'WAITING');
  const old = fixture(p => p.endsWith('employees/create') ? new ApiError('fresh') : undefined); await old.c.open('EMPLOYEES', people); await old.c.apply();
  assert.match(old.lost(), /Entre novamente/); assert.deepEqual([old.c.state.rows, old.c.state.sheet], [[], null]);
  const reader = fixture(undefined, auth({ permissions: ['fleet.asset.manage'] })); assert.deepEqual(reader.c.kinds, ['VEHICLES']); await reader.c.open('EMPLOYEES', people); assert.equal(reader.calls.length, 0);
  const paused = fixture(undefined, { ...auth(), organization: { ...auth().organization, state: 'SUSPENDED' } }); await paused.c.open('EMPLOYEES', people); assert.equal(paused.calls.length, 0);
  let other; const moved = fixture((p, b) => { if (b.display_name === 'Bia') other(); return undefined; }); other = () => moved.c.select({ ...auth(), organization: { ...auth().organization, id: uuid(2) } });
  await moved.c.open('EMPLOYEES', people); await moved.c.apply(); assert.equal(moved.sent().length, 2); assert.deepEqual(moved.c.state.rows, []); assert.equal(moved.c.state.busy, false);
});
test('stopping keeps what was saved and continues with the rest', async () => {
  const { c, sent } = fixture((_, b) => { if (b.display_name === 'Bia') c.stop(); return undefined; });
  await c.open('EMPLOYEES', people); await c.apply();
  assert.equal(sent().length, 2); assert.match(c.state.message, /interrompida/); assert.equal(c.ready.length, 2);
  await c.apply(); assert.equal(sent().length, 4); c.reset(); assert.equal(c.state.sheet, null);
});
test('a file that is too large or has no name column is not applied', async () => {
  const { c, sent } = fixture(); await c.open('EMPLOYEES', new Uint8Array(1024 * 1024 + 1)); assert.match(c.state.message, /1 MB/);
  await c.open('EMPLOYEES', 'coluna;outra\nAna;1'); assert.equal(c.mapped, false); assert.match(c.state.message, /colunas obrigatórias/); await c.apply(); assert.equal(sent().length, 0);
  c.choose({ field: 'name', column: 0 }); assert.equal(c.ready.length, 1);
});
