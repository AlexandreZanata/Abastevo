import { baseValue } from './meters.js';
import { thousandths } from './fleet.js';

// EMP-IMPORT: a sheet is read here, in the member's browser. The file never
// leaves it: only the confirmed rows travel, each through its own command.
export const MAX_BYTES = 1024 * 1024, MAX_ROWS = 500, MAX_COLUMNS = 40, MAX_CELL = 500;
export type Kind = 'EMPLOYEES' | 'VEHICLES';
export interface Field { key: string; title: string; names: string[]; required?: boolean; private?: boolean }
export const FIELDS: Record<Kind, Field[]> = {
  EMPLOYEES: [
    { key: 'name', title: 'Nome', names: ['nome', 'nome completo', 'funcionario', 'colaborador', 'motorista', 'identificador', 'identificador interno'], required: true },
    { key: 'registration', title: 'Matrícula', names: ['matricula', 'registro', 'codigo', 'numero de matricula', 'chapa'] },
    { key: 'job', title: 'Cargo', names: ['cargo', 'funcao'] },
    { key: 'unit', title: 'Unidade', names: ['unidade', 'filial', 'base', 'local', 'codigo da unidade'] },
    { key: 'email', title: 'E-mail profissional', names: ['email', 'e-mail', 'email profissional', 'e-mail profissional'], private: true },
    { key: 'phone', title: 'Telefone profissional', names: ['telefone', 'celular', 'telefone profissional', 'whatsapp'], private: true },
  ],
  VEHICLES: [
    { key: 'name', title: 'Nome do veículo', names: ['nome', 'nome do veiculo', 'veiculo', 'descricao', 'modelo'], required: true },
    { key: 'number', title: 'Número de frota', names: ['numero de frota', 'frota', 'prefixo', 'numero', 'codigo'] },
    { key: 'plate', title: 'Placa', names: ['placa'], private: true },
    { key: 'serial', title: 'Número de série', names: ['numero de serie', 'serie', 'chassi'], private: true },
    { key: 'category', title: 'Categoria', names: ['categoria', 'classe', 'grupo'], required: true },
    { key: 'kind', title: 'Tipo (veículo, máquina ou implemento)', names: ['tipo', 'especie'] },
    { key: 'basis', title: 'Uso medido em (km ou horas)', names: ['medido em', 'uso', 'medicao', 'uso medido em'] },
    { key: 'unit', title: 'Unidade', names: ['unidade', 'filial', 'base', 'local', 'codigo da unidade'] },
    { key: 'product', title: 'Combustível', names: ['combustivel', 'produto'] },
    { key: 'capacity', title: 'Tanque em litros', names: ['tanque', 'capacidade', 'capacidade do tanque', 'tanque em litros', 'litros'] },
    { key: 'reading', title: 'Hodômetro ou horímetro atual', names: ['hodometro', 'horimetro', 'km', 'km atual', 'quilometragem', 'leitura', 'medidor'] },
  ],
};
export interface Place { id: string; name: string; code: string }
export interface Row { line: number; title: string; facts: string[]; problem: string; body: Record<string, unknown> | null; reading: string }
export type Mapping = Record<string, number>;

export const PRODUCTS: Record<string, string> = {
  'diesel s10': 'DIESEL_S10', 'diesel s-10': 'DIESEL_S10', s10: 'DIESEL_S10', 'diesel s500': 'DIESEL_S500', 'diesel s-500': 'DIESEL_S500', s500: 'DIESEL_S500',
  gasolina: 'GASOLINE_REGULAR', 'gasolina comum': 'GASOLINE_REGULAR', 'gasolina aditivada': 'GASOLINE_ADDITIVED', 'gasolina podium': 'GASOLINE_PREMIUM_GRADE', podium: 'GASOLINE_PREMIUM_GRADE',
  etanol: 'ETHANOL', alcool: 'ETHANOL',
};
const TYPES: Record<string, string> = { '': 'VEHICLE', veiculo: 'VEHICLE', caminhao: 'VEHICLE', carro: 'VEHICLE', moto: 'VEHICLE', onibus: 'VEHICLE', maquina: 'MACHINE', trator: 'MACHINE', implemento: 'IMPLEMENT', carreta: 'IMPLEMENT', reboque: 'IMPLEMENT' };
const BASES: Record<string, string> = { km: 'DISTANCE', quilometros: 'DISTANCE', quilometro: 'DISTANCE', distancia: 'DISTANCE', horas: 'HOURS', hora: 'HOURS', h: 'HOURS' };
export const plain = (v: string): string => v.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/[\s_]+/g, ' ').trim();

// Excel in Portuguese saves either UTF-8 or Windows-1252, and "Unicode text"
// as UTF-16 with its mark.
export function decode(bytes: Uint8Array): string {
  if (bytes[0] === 0xff && bytes[1] === 0xfe) return new TextDecoder('utf-16le').decode(bytes);
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes); }
  catch { return new TextDecoder('windows-1252').decode(bytes); }
}

export interface Sheet { header: string[]; rows: { line: number; cells: string[] }[] }
// The delimiter is the one the first filled line uses most outside quotes.
// Lines keep the number the member sees in the spreadsheet.
export function parseSheet(text: string): Sheet {
  const source = text.replace(/^\uFEFF/, '');
  if (source.includes('\u0000')) throw new Error('Este arquivo não é uma planilha em CSV. No Excel, use Salvar como e escolha CSV.');
  const first = (source.split(/\r?\n/).find(v => v.trim()) ?? '').replace(/"[^"]*"/g, ''), count = (c: string) => first.split(c).length;
  const delimiter = ['\t', ';', ','].reduce((a, b) => count(b) > count(a) ? b : a);
  const filled: Sheet['rows'] = [];
  let cells: string[] = [], cell = '', quoted = false, line = 0;
  const endCell = () => { cells.push(cell.trim()); cell = ''; if (cells.length > MAX_COLUMNS) throw new Error('A planilha tem mais de ' + MAX_COLUMNS + ' colunas.'); };
  const endRow = () => {
    endCell(); line++;
    if (cells.some(Boolean)) filled.push({ line, cells });
    cells = [];
    if (filled.length > MAX_ROWS + 1) throw new Error('Importe até ' + MAX_ROWS + ' linhas por vez.');
  };
  for (let i = 0; i < source.length; i++) {
    const c = source[i];
    if (quoted) {
      if (c !== '"') cell += c;
      else if (source[i + 1] === '"') { cell += '"'; i++; }
      else quoted = false;
    } else if (c === '"' && !cell.trim()) { cell = ''; quoted = true; }
    else if (c === delimiter) endCell();
    else if (c === '\n') endRow();
    else if (c !== '\r') cell += c;
    if (cell.length > 8 * MAX_CELL) throw new Error('Uma célula tem texto demais. Confira as aspas da planilha.');
  }
  if (quoted) throw new Error('A planilha tem aspas abertas sem fechar.');
  if (cell || cells.length) endRow();
  if (filled.length < 2) throw new Error('A planilha precisa de uma linha de títulos e pelo menos uma linha de dados.');
  return { header: filled[0].cells, rows: filled.slice(1) };
}
export const guess = (kind: Kind, header: string[], pilot: boolean): Mapping => match(fieldsOf(kind, pilot), header);
export function match(fields: Field[], header: string[]): Mapping {
  const titles = header.map(plain), taken = new Set<number>(), found: Mapping = {};
  for (const field of fields) {
    const at = field.names.concat(plain(field.title)).map(name => titles.findIndex((t, i) => t === name && !taken.has(i))).find(i => i >= 0) ?? -1;
    found[field.key] = at;
    if (at >= 0) taken.add(at);
  }
  return found;
}
export const fieldsOf = (kind: Kind, pilot: boolean): Field[] => FIELDS[kind].filter(f => !pilot || !f.private);

// "1.200" and "125.300,5" are Brazilian thousands; "80.5" is a decimal.
export const amount = (v: string): string => /^\d{1,3}(?:\.\d{3})+(?:,\d+)?$/.test(v) ? v.replaceAll('.', '') : v;
const bytes = (v: string) => new TextEncoder().encode(v).length;
const code = (v: string) => v.replace(/[ -]/g, '').toUpperCase();

export function interpret(kind: Kind, sheet: Sheet, mapping: Mapping, units: Place[], fallback: string, pilot: boolean): Row[] {
  const seen = new Map<string, number>(), fields = fieldsOf(kind, pilot);
  return sheet.rows.map(({ line, cells }) => {
    const at = (key: string) => fields.some(f => f.key === key) && mapping[key] >= 0 ? cells[mapping[key]] ?? '' : '';
    const problems: string[] = [];
    for (const f of fields) {
      const v = at(f.key);
      if (f.required && !v) problems.push('falta ' + f.title.toLowerCase());
      if (v.length > MAX_CELL || /\p{Cc}/u.test(v)) problems.push(f.title.toLowerCase() + ' tem texto que não pode ser usado');
    }
    const once = (what: string, value: string) => {
      if (!value) return;
      const key = what + ':' + value.toLowerCase(), before = seen.get(key);
      if (before) problems.push(what + ' repetida na linha ' + before); else seen.set(key, line);
    };
    const place = at('unit'), wanted = plain(place), unit = place ? units.find(u => plain(u.code) === wanted) ?? units.find(u => plain(u.name) === wanted) : units.find(u => u.id === fallback);
    if (place && !unit) problems.push('unidade “' + place + '” não encontrada');
    const where = unit?.name ?? 'sem unidade';
    if (kind === 'EMPLOYEES') {
      const body = { display_name: at('name'), registration_number: at('registration'), work_email: at('email'), work_phone: at('phone'), job_title: at('job'), home_unit_id: unit?.id ?? '' };
      if (bytes(body.display_name) > 200) problems.push('nome longo demais');
      if (bytes(body.registration_number) > 64) problems.push('matrícula longa demais');
      if (bytes(body.job_title) > 120) problems.push('cargo longo demais');
      if (body.work_email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(body.work_email)) problems.push('e-mail incompleto');
      once('matrícula', body.registration_number);
      return { line, title: body.display_name, facts: [body.registration_number && 'Matrícula ' + body.registration_number, body.job_title, where, body.work_email, body.work_phone].filter(Boolean),
        problem: problems.join('; '), body: problems.length ? null : body, reading: '' };
    }
    const type = TYPES[plain(at('kind'))], basis = at('basis') ? BASES[plain(at('basis'))] : type === 'MACHINE' ? 'HOURS' : 'DISTANCE';
    if (!type) problems.push('tipo “' + at('kind') + '” não reconhecido');
    if (!basis) problems.push('uso medido em “' + at('basis') + '” não reconhecido');
    const [number, plate, serial] = [at('number'), at('plate'), at('serial')];
    if (!number && !plate && !serial) problems.push(pilot ? 'falta o número de frota' : 'falta o número de frota, a placa ou o número de série');
    if (plate && !/^[A-Z0-9]{7}$/.test(code(plate))) problems.push('placa precisa de sete letras ou números');
    once('frota', code(number)); once('placa', code(plate)); once('série', code(serial));
    const powered = type !== 'IMPLEMENT', facts = [number && 'Frota ' + number, plate && 'Placa ' + code(plate), serial && 'Série ' + serial, at('category'), where];
    let tanks: object[] = [], reading = '';
    if (powered) {
      const product = PRODUCTS[plain(at('product'))];
      if (at('product') && !product) problems.push('combustível “' + at('product') + '” não reconhecido');
      if (Boolean(at('product')) !== Boolean(at('capacity'))) problems.push('informe o combustível e o tanque juntos');
      if (at('capacity')) try {
        const capacity = thousandths(amount(at('capacity')));
        if (capacity === '0') throw new Error();
        if (product) { tanks = [{ role: 'MAIN', capacity_milli: capacity, products: [product] }]; facts.push(at('product') + ', tanque de ' + Number(capacity) / 1000 + ' L'); }
      } catch { problems.push('tanque “' + at('capacity') + '” não é uma quantidade'); }
      if (at('reading')) try {
        reading = baseValue(basis === 'HOURS' ? 'HOUR_METER' : 'ODOMETER', amount(at('reading')));
        facts.push(basis === 'HOURS' ? 'Horímetro ' + at('reading') : 'Hodômetro ' + (Number(reading) / 1000).toLocaleString('pt-BR', { maximumFractionDigits: 3 }) + ' km');
      } catch { problems.push('leitura “' + at('reading') + '” não reconhecida'); }
    }
    return { line, title: at('name'), facts: facts.filter(Boolean) as string[], problem: problems.join('; '), reading,
      body: problems.length ? null : { kind: type, name: at('name'), fleet_number: number, plate, serial_number: serial, usage_basis: basis, unit_id: unit?.id ?? '', category: { new_label: at('category') }, tanks, expected_consumption: [] } };
  });
}
export const model = (kind: Kind, pilot: boolean): string => {
  const example: Record<Kind, Record<string, string>> = {
    EMPLOYEES: { name: 'Exemplo da Silva', registration: '1001', job: 'Motorista', unit: 'Matriz', email: 'exemplo@empresa.com.br', phone: '(65) 90000-0000' },
    VEHICLES: { name: 'Caminhão 01', number: 'F-01', plate: 'ABC1D23', category: 'Caminhões', kind: 'Veículo', basis: 'km', unit: 'Matriz', product: 'Diesel S10', capacity: '275', reading: '125300' },
  };
  const fields = fieldsOf(kind, pilot);
  return '\uFEFF' + fields.map(f => f.title).join(';') + '\r\n' + fields.map(f => example[kind][f.key] ?? '').join(';') + '\r\n';
};
