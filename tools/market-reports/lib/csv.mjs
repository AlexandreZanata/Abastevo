// Spreadsheets for Brazilian Excel, LibreOffice and Google Sheets
// (B-BR-MREP-08). Every empty number has a status column that explains it.
import { changeFrom, position } from './analysis.mjs';
import { percentDigits } from './numbers.mjs';
import { UNLISTED_BRAND } from './wording.mjs';

/**
 * @typedef {import('./analysis.mjs').Analysis} Analysis
 * @typedef {string | number | null | { decimal: string }} Cell
 * @typedef {{ name: string, title: string, columns: [string, string][], rows: Cell[][] }} Sheet
 */

/** Quotes a text and disarms anything a spreadsheet could run. @param {string} value */
export function textCell(value) {
  const armed = /^[\s'"]*[=+\-@\uFF1D\uFF0B\uFF0D\uFF20]/u.test(value) || /^[\t\r\n]/.test(value);
  return `"${(armed ? "'" : '') + value.replaceAll('"', '""')}"`;
}

/** @param {Cell} cell */
function writeCell(cell) {
  if (cell === null) return '';
  if (typeof cell === 'string') return textCell(cell);
  if (typeof cell === 'object') return cell.decimal.replace('.', ',');
  if (!Number.isSafeInteger(cell)) throw new TypeError('A CSV count must be an integer');
  return String(cell);
}

/** @param {Sheet} sheet */
export function writeSheet({ columns, rows }) {
  for (const row of rows) if (row.length !== columns.length) throw new TypeError('A CSV row has the wrong width');
  const lines = [columns.map(([name]) => textCell(name)), ...rows.map((row) => row.map(writeCell))];
  return `\uFEFF${lines.map((line) => line.join(';')).join('\r\n')}\r\n`;
}

/** @param {number} part @param {number} whole @returns {Cell} */
const rate = (part, whole) => (whole ? { decimal: percentDigits({ part, whole }, 6) } : null);
/** @param {import('./analysis.mjs').Change} change @returns {Cell[]} */
const changeCells = (change) => [change.base, change.delta, change.rate && { decimal: percentDigits(change.rate, 6) }, change.status];

/** @type {[string, string][]} */
const CITY = [
  ['competencia', 'Mês dos dados, no formato AAAA-MM'],
  ['codigo_ibge', 'Código do município no IBGE, com sete dígitos'],
  ['municipio', 'Nome do município'],
  ['uf', 'Sigla da unidade da Federação'],
];
/** @param {string} absent */
const changeStatus = (absent) => `calculada: há base e percentual. base_zero: a base é zero e o percentual é indefinido. base_ausente: ${absent}`;

/** @param {Analysis} analysis @returns {Sheet[]} */
export function sheets({ month, months, baseMonth, cities }) {
  /** @param {import('./analysis.mjs').Studied} city @returns {Cell[]} */
  const key = (city) => [month, city.id, city.name, city.uf];
  /** @param {'brands' | 'models'} field @param {string} name @param {string} title @param {string} column @param {string} what @param {string} meaning @param {string} unidentified @returns {Sheet} */
  const rankingSheet = (field, name, title, column, what, meaning, unidentified) => ({
    name, title,
    columns: [...CITY,
      ['grupo', `ranking: uma das dez primeiras posições. outros: ${what} identificados fora das dez. nao_identificado: ${unidentified}`],
      ['posicao', 'Posição no município. Empates repetem a posição. Vazia nos grupos outros e nao_identificado'],
      [column, `${meaning}. Vazia nos grupos outros e nao_identificado`],
      ['veiculos_renavam', 'Quantidade na base de marca e modelo do RENAVAM'],
      ['base_renavam', 'Total do município na base do RENAVAM, denominador da participação. Não é a frota com placa'],
      ['participacao_renavam_pct', 'veiculos_renavam dividido por base_renavam, em %. Vazia quando a base é zero']],
    rows: cities.flatMap((city) => {
      const { top, other, unknown } = city[field];
      const total = city.modelTotal;
      return [
        ...top.map((row, i) => [...key(city), 'ranking', position(top, i), row.name, row.count, total, rate(row.count, total)]),
        [...key(city), 'outros', null, null, other, total, rate(other, total)],
        [...key(city), 'nao_identificado', null, null, unknown, total, rate(unknown, total)],
      ];
    }),
  });
  const kinds = [...new Set(cities.flatMap((city) => city.types.map((row) => row.name)))];
  return [
    {
      name: 'resumo.csv', title: 'Resumo por município',
      columns: [...CITY,
        ['frota_com_placa', 'Veículos registrados com placa na competência'],
        ['mes_base', 'Mesmo mês do ano anterior, no formato AAAA-MM'],
        ['frota_base', 'Veículos com placa no mês da base. Vazia quando a fonte não tem esse mês'],
        ['variacao_12m', 'frota_com_placa menos frota_base, em veículos'],
        ['variacao_12m_pct', 'variacao_12m dividida por frota_base, em %'],
        ['situacao_variacao', changeStatus('a fonte não tem o mês da base')],
        ['base_renavam', 'Total do município na base de marca e modelo do RENAVAM. Contagem separada da frota com placa'],
        ['fonte_frota', 'Página oficial da frota por município e tipo'],
        ['fonte_renavam', 'Página oficial da base de marca e modelo']],
      rows: cities.map((city) => {
        const [base, ...change] = changeCells(city.annual);
        return [...key(city), city.total, baseMonth, base, ...change, city.modelTotal, city.source, city.modelSource];
      }),
    },
    {
      name: 'evolucao.csv', title: 'Evolução mensal da frota com placa',
      columns: [...CITY.slice(1), ['mes', 'Mês da contagem, no formato AAAA-MM'],
        ['frota_com_placa', 'Veículos registrados com placa no mês. Vazia quando a fonte não tem o mês'],
        ['situacao', 'informado ou sem_dado']],
      rows: cities.flatMap((city) => months.map((key, i) =>
        [city.id, city.name, city.uf, key, city.series[i], city.series[i] === null ? 'sem_dado' : 'informado'])),
    },
    {
      name: 'tipos.csv', title: 'Tipos de veículo por município',
      columns: [...CITY, ['tipo', 'Tipo de veículo segundo a Senatran'],
        ['veiculos', 'Quantidade do tipo na frota com placa. Zero é uma contagem informada'],
        ['frota_com_placa', 'Total do município, denominador da participação'],
        ['participacao_pct', 'veiculos dividido por frota_com_placa, em %. Vazia quando a frota é zero'],
        ['mes_base', 'Mesmo mês do ano anterior, no formato AAAA-MM'],
        ['veiculos_base', 'Quantidade do tipo no mês da base'],
        ['variacao_12m', 'veiculos menos veiculos_base'],
        ['variacao_12m_pct', 'variacao_12m dividida por veiculos_base, em %'],
        ['situacao_variacao', `${changeStatus('a edição não traz a contagem do tipo no mês da base')}. nao_informado: a fonte não informa o tipo nesta cidade`]],
      rows: cities.flatMap((city) => [
        ...city.types.map((row) =>
          [...key(city), row.name, row.count, city.total, rate(row.count, city.total), baseMonth, ...changeCells(changeFrom(row.count, row.previous))]),
        ...kinds.filter((name) => !city.types.some((row) => row.name === name)).map((name) =>
          [...key(city), name, null, city.total, null, baseMonth, null, null, null, 'nao_informado']),
      ]),
    },
    rankingSheet('brands', 'marcas.csv', 'Dez primeiras marcas de cada município', 'marca', 'veículos de marcas', 'Marca identificada pelo Abastevo a partir da descrição da Senatran', UNLISTED_BRAND),
    rankingSheet('models', 'modelos.csv', 'Dez primeiros modelos de cada município', 'modelo', 'veículos de modelos', 'Descrição de marca, modelo e versão da Senatran', 'registros sem descrição de modelo'),
  ];
}

/** @param {Sheet[]} all @returns {Sheet} */
export const dictionary = (all) => ({
  name: 'dicionario.csv', title: 'Dicionário das colunas',
  columns: [['arquivo', ''], ['conteudo', ''], ['coluna', ''], ['descricao', '']],
  rows: all.flatMap((sheet) => sheet.columns.map(([name, text]) => [sheet.name, sheet.title, name, text])),
});
