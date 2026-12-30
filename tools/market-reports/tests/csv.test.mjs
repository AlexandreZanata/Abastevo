import assert from 'node:assert/strict';
import test from 'node:test';
import { analyze } from '../lib/analysis.mjs';
import { readComparison } from '../lib/contract.mjs';
import { dictionary, sheets, textCell, writeSheet } from '../lib/csv.mjs';
import { city, ranking, reply } from './fixture.mjs';

/** Independent reader for the dialect in the specification. */
function parse(text) {
  assert.ok(text.startsWith('\uFEFF') && text.endsWith('\r\n'));
  const rows = [[]];
  const pattern = /("(?:[^"]|"")*"|[^;"\r\n]*)(;|\r\n)/gy;
  for (const [, cell, end] of text.slice(1).matchAll(pattern)) {
    rows.at(-1).push(cell.startsWith('"') ? { text: cell.slice(1, -1).replaceAll('""', '"') } : cell === '' ? null : { number: cell });
    if (end === '\r\n') rows.push([]);
  }
  assert.deepEqual(rows.pop(), []);
  const [head, ...body] = rows;
  return body.map((row) => {
    assert.equal(row.length, head.length);
    return Object.fromEntries(head.map(({ text: name }, i) => [name, row[i]]));
  });
}
const study = (...rows) => Object.fromEntries(sheets(analyze(readComparison(reply(...rows)))).map((sheet) => [sheet.name, parse(writeSheet(sheet))]));

test('keeps codes as text and numbers as numbers, including falls', () => {
  const { 'resumo.csv': rows } = study(city({ total: 995, base: 1000 }), city({ id: '1300002', name: 'Beta', uf: 'AM', total: 1200, base: 1000 }));
  assert.deepEqual(rows[0].codigo_ibge, { text: '5100001' });
  assert.deepEqual(rows[0].variacao_12m, { number: '-5' });
  assert.deepEqual(rows[0].variacao_12m_pct, { number: '-0,500000' });
  assert.deepEqual(rows[1].variacao_12m_pct, { number: '20,000000' });
  assert.deepEqual(rows[0].frota_com_placa, { number: '995' });
  assert.deepEqual(rows[0].base_renavam, { number: '985' });
});

test('explains every empty number', () => {
  const gap = city({ id: '1300002', name: 'Beta', uf: 'AM', base: null });
  gap.history['2026-02'] = null;
  const files = study(city({ total: 40, base: 0 }), gap);
  const [zero, absent] = files['resumo.csv'];
  assert.deepEqual([zero.frota_base, zero.variacao_12m, zero.variacao_12m_pct, zero.situacao_variacao.text], [{ number: '0' }, { number: '40' }, null, 'base_zero']);
  assert.deepEqual([absent.frota_base, absent.variacao_12m, absent.variacao_12m_pct, absent.situacao_variacao.text], [null, null, null, 'base_ausente']);
  const months = files['evolucao.csv'].filter((row) => row.uf.text === 'AM');
  assert.equal(months.length, 13);
  assert.deepEqual(months.filter((row) => row.frota_com_placa === null).map((row) => [row.mes.text, row.situacao.text]), [['2025-10', 'sem_dado'], ['2026-02', 'sem_dado']]);
  const kinds = files['tipos.csv'].filter((row) => row.uf.text === 'AM');
  assert.ok(kinds.every((row) => row.situacao_variacao.text === 'base_ausente' && row.veiculos_base === null));
  assert.deepEqual(kinds.at(-1).veiculos, { number: '0' });
});

test('lists a type that one of the cities did not report', () => {
  const partial = city({ id: '1300002', name: 'Beta', uf: 'AM' });
  partial.types = partial.types.filter((row) => row.name !== 'Bonde');
  const { 'tipos.csv': rows } = study(city({ total: 0, base: 10 }), partial);
  const [row] = rows.filter((item) => item.uf.text === 'AM' && item.tipo.text === 'Bonde');
  assert.deepEqual([row.veiculos, row.participacao_pct, row.veiculos_base, row.variacao_12m, row.situacao_variacao.text], [null, null, null, null, 'nao_informado']);
  assert.deepEqual(row.frota_com_placa, { number: '1000' });
  assert.equal(rows.length, 6);
  // An empty share is explained by the zero beside it.
  assert.deepEqual([rows[0].participacao_pct, rows[0].frota_com_placa], [null, { number: '0' }]);
});

test('keeps others and unidentified apart from the ranking', () => {
  const rows = ranking(990, [['Honda', 300], ['Fiat', 300], ['Ford', 20], ...'abcdefg'.split('').map((name) => [name, 10])], 100);
  const { 'marcas.csv': brands } = study(city({ brands: rows }), city({ id: '1300002', name: 'Beta', uf: 'AM' }));
  const own = brands.filter((row) => row.uf.text === 'MT');
  assert.deepEqual(own.slice(0, 3).map((row) => row.posicao.number), ['1', '1', '3']);
  assert.deepEqual(own.slice(-2).map((row) => [row.grupo.text, row.marca, row.posicao, row.veiculos_renavam.number]), [['outros', null, null, '200'], ['nao_identificado', null, null, '100']]);
  assert.equal(own.reduce((sum, row) => sum + Number(row.veiculos_renavam.number), 0), 990);
});

test('gives each file its own reason for an empty value', () => {
  const rows = parse(writeSheet(dictionary(sheets(analyze(readComparison(reply(city(), city({ id: '1300002', name: 'Beta', uf: 'AM' }))))))));
  const text = (file, column) => rows.find((row) => row.arquivo.text === file && row.coluna.text === column).descricao.text;
  assert.match(text('resumo.csv', 'situacao_variacao'), /base_ausente: a fonte não tem o mês da base$/);
  assert.match(text('tipos.csv', 'situacao_variacao'), /base_ausente: a edição não traz a contagem do tipo no mês da base\. nao_informado: a fonte não informa o tipo nesta cidade$/);
  assert.match(text('marcas.csv', 'grupo'), /nao_identificado: registros sem descrição ou de marcas fora da lista de equivalências do Abastevo$/);
  assert.match(text('modelos.csv', 'grupo'), /nao_identificado: registros sem descrição de modelo$/);
  assert.match(text('marcas.csv', 'marca'), /^Marca identificada pelo Abastevo/);
});

test('disarms formulas in text only', () => {
  for (const value of ['=1+1', '+1', '-1', '@SUM(A1)', ' =1', "'=1", '"=1', '＝1', '\t=1', '\rx']) assert.ok(textCell(value).startsWith(`"'`), value);
  for (const value of ['Sorriso', "Alta Floresta d'Oeste", 'HONDA/CG 160', 'A=B', 'Semi-reboque', '5107925']) assert.equal(textCell(value), `"${value}"`);
  assert.equal(textCell('a;"b"\r\nc'), '"a;""b""\r\nc"');
  const { 'resumo.csv': [row] } = study(city({ name: '=HYPERLINK("http://x";"y")' }), city({ id: '1300002', name: 'Beta', uf: 'AM' }));
  assert.equal(row.municipio.text, `'=HYPERLINK("http://x";"y")`);
});

test('documents every column once', () => {
  const all = sheets(analyze(readComparison(reply(city(), city({ id: '1300002', name: 'Beta', uf: 'AM' })))));
  const rows = parse(writeSheet(dictionary(all)));
  assert.equal(rows.length, all.reduce((sum, sheet) => sum + sheet.columns.length, 0));
  assert.ok(rows.every((row) => row.descricao.text.length > 10));
  assert.throws(() => writeSheet({ ...all[0], rows: [[1]] }), /width/);
  assert.throws(() => writeSheet({ ...all[0], columns: [['a', '']], rows: [[1.5]] }), /integer/);
});
