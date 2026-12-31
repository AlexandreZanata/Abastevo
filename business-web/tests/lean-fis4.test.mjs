// Replays contracts/lean Fis4Panel, Fis4Settlement, Fis4Schedule, Fis4Report and Fis4Print, and the missing codes of
// Fis2Service. Synthetic values only.
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { compile, root, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { parseOverview, parseReport, entryInput } = await load('fiscal');
const { otherModel } = await load('fiscalledger');
const { correctionInput } = await load('fiscalcorrection');
const { cashCommand, statementCandidates, statementLines } = await load('fiscalcash');
const { settlement } = await load('fiscalsettlement');
const { monthlySchedule, parseTerms, scheduleCommand } = await load('fiscalschedule');
const { rtcMissing } = await load('fiscalpreview');
const { paginate, printout, wrapped } = await load('fiscalprint');

const cases = model => {
  const file = JSON.parse(fs.readFileSync(path.join(root, '..', 'contracts', 'testdata', 'lean', model + '.json'),
      'utf8'));
  assert.equal(file.model, model);
  assert.ok(file.cases.length > 0);
  return file.cases;
};
const replay = (model, answer) => test(model, () => {
  for (const { in: given, out } of cases(model)) assert.deepEqual(answer(given), out, JSON.stringify(given));
});
// The refusal of the code, by its name. Anything but a refusal is a defect.
const attempt = run => {
  try { return run(); } catch (error) {
    assert.ok(error.kind, String(error));
    return error.code && error.code !== error.kind ? error.code : error.kind;
  }
};
const accepted = run => attempt(() => { run(); return true; }) === true;
const text = (value, places) => String(Math.floor(value / 10 ** places)) + ',' +
    String(value % 10 ** places).padStart(places, '0');
const money = value => text(value, 2), pad = value => String(value).padStart(2, '0');
const sku = 'ITEM-01', reference = 'SINTETICO-1', clock = '2026-12-20T15:00:00Z';
const billing = { state: 'DISABLED', can_write: true, sales: false, plan: '', portal_url: '' };
const empty = { items: [], entries: [], drafts: [], billing, more: false, next_cursor: '' };

replay("fis4/purchase-correction", ({ offered, now: [quantity, value], target, stock, revision }) => attempt(() => {
  const closed = offered ? {} : target[0] % 2 ? { corrected: true } : { returned: true };
  const source = { id: uuid(1), kind: 'PURCHASE', sku, unit: 'UN', quantity: 5000, value: 5000,
      acquired: { quantity, value }, ...closed };
  const sent = correctionInput(source, { sku, unit: 'UN', quantity: stock, value: 0, revision },
    { id: uuid(1), quantity: text(target[0], 3), amount: money(target[1]) });
  assert.equal(sent.corrects_id, uuid(1));
  return [sent.quantity_delta_milli, sent.value_delta_centavos, sent.expected_revision,
    sent.expected_acquired_quantity_milli, sent.expected_acquired_value_centavos];
}));

// The panel names each missing code by its label, in the same order as the server.
const labels = { 'NBS do serviço': 'nbs', 'Indicador da operação': 'operation',
  'Código de situação tributária (CST)': 'cst', 'Classificação tributária': 'classification' };
replay("fis2/dps-missing", ({ competence, ...codes }) => {
  const [, named] = /Faltam?: (.+)\.$/.exec(rtcMissing(codes, competence)) ?? [];
  return named ? named.split(', ').map(label => labels[label]) : [];
});

replay("fis4/draft-model", ({ model }) => otherModel(model));

replay("fis4/entry-item", ({ kind, item, unit, quantity, amount, first }) => attempt(() => {
  const goods = kind === 'EXPENSE' ? {} : { sku, unit, quantity: text(quantity, 3) };
  const sent = entryInput({ kind, ...goods, amount: amount ? '1,00' : '', initial: first,
      ...(kind === 'TRANSFER' && { destination: uuid(5) }) },
    { items: item ? [{ sku, ...item }] : [] });
  return { revision: sent.expected_revision ?? null };
}));

replay("fis4/divided-payment", ({ balance, amount, whole }) => attempt(() => {
  const sent = cashCommand({ kind: 'SETTLE', amount: money(amount), whole: whole === null ? '' : money(whole),
      method: 'PIX', reference },
    { item: { id: uuid(1), revision: 1, state: 'OPEN', balance }, events: [] });
  return { part: sent.amount_centavos, total: sent.transaction_centavos ?? null };
}));

replay("fis4/divided-statement", ({ part, whole, statement }) => {
  const event = { id: uuid(2), kind: 'SETTLE', original: '', matched: false, reversed: false, amount: part, whole,
      direction: 'IN' };
  const matched = accepted(() => cashCommand({ kind: 'MATCH', original: event.id, amount: money(statement),
      direction: 'IN', reference },
    { item: { id: uuid(1), revision: 1, state: 'SETTLED', balance: 0 }, events: [event] }));
  const file = new TextEncoder().encode('referencia;sentido;valor_centavos\n' + reference + ';ENTRADA;' + statement +
      '\n');
  assert.equal(statement > 0 && statementCandidates(file, event).length === 1, matched);
  return matched;
});

replay("fis4/checkout-offer", ({ state, payer, sales, canWrite, plan, pending }) => attempt(() => {
  const view = parseOverview({ ...empty, billing: { state, sales, can_write: canWrite, plan: plan ? 'STARTER' : '',
      portal_url: '',
    ...(pending && { resume_operation_id: uuid(8) }) } }, payer);
  return { checkout: view.checkout, resume: view.resume === uuid(8) };
}));

replay("fis4/bank-allocation", ({ incoming, amount, page, lines }) => attempt(() => {
  const items = page.map(a => ({ id: a.id, direction: a.incoming ? 'IN' : 'OUT', balance: a.balance, state: 'OPEN',
      revision: a.id }));
  const sent = settlement({ kind: 'ALLOCATE', direction: incoming ? 'IN' : 'OUT', amount: money(amount), method: 'PIX',
      reference,
    lines: lines.map(([id, principal, interest, discount, fee]) =>
        ({ id, principal: money(principal), interest: money(interest),
      discount: money(discount), fee: money(fee) })) }, { items }, null);
  assert.equal(sent.amount_centavos, amount);
  return sent.allocations.map(a => [a.entry_id, a.principal_centavos, a.interest_centavos, a.discount_centavos,
      a.fee_centavos]);
}));

replay("fis4/write-off", ({ incoming, payable, balance, reason }) => attempt(() => {
  const item = { id: uuid(1), revision: 3, direction: incoming ? 'IN' : 'OUT', balance,
      state: payable ? 'PARTIAL' : 'OVERPAID' };
  const sent = settlement({ kind: 'WRITE_OFF', reason }, null, { item });
  return { amount: sent.amount_centavos, reason: sent.write_off_reason };
}));

replay("fis4/ofx-rows", ({ rows }) => attempt(() => {
  const wrap = (name, value) => '<' + name + '>' + value + '</' + name + '>';
  const body = rows.map(r => wrap('STMTTRN', wrap('TRNTYPE', r.debit ? 'DEBIT' : 'CREDIT') +
    wrap('TRNAMT', (r.minus ? '-' : '') + r.whole + (r.cents ? '.' + r.cents.join('') : '')) +
        wrap('FITID', r.reference))).join('\n');
  const file = ['BANKTRANLIST', 'STMTRS', 'STMTTRNRS', 'BANKMSGSRSV1', 'OFX'].reduce((inner, name) => wrap(name, inner),
      body);
  return statementLines(new TextEncoder().encode(file)).map(l => [l.line, l.direction, l.amount_centavos, l.reference]);
}));

replay("fis4/monthly-proposal", ({ face, first, count }) => attempt(() =>
  monthlySchedule(face, first, String(count)).map(row => [row.date, Number(row.amount.replace(',', ''))])));

const account = paid => ({ entry_id: uuid(3), kind: 'SERVICE', sku: '', recorded_at: clock, face_centavos: 10000,
    due_centavos: 10000,
  paid_centavos: paid, balance_centavos: 10000 - paid, direction: 'IN',
      state: !paid ? 'OPEN' : paid === 10000 ? 'SETTLED' : 'PARTIAL', revision: 2, unmatched: 1 });
test("fis4/plan-payments", () => {
  for (const { in: { today, paid, plan }, out } of cases("fis4/plan-payments")) {
    const raw = account(paid);
    const item = { id: raw.entry_id, kind: raw.kind, sku: '', at: clock, occurred: undefined, state: raw.state,
        direction: 'IN', face: 10000,
      due: 10000, paid, balance: 10000 - paid, revision: 2, unmatched: 1 };
    const read = rows => parseTerms({ item: raw, today, schedule_revision: 1, installments: plan.map(([due_date,
        amount_centavos], i) =>
      ({ number: i + 1, due_date, amount_centavos, paid_centavos: rows[i][0], balance_centavos: rows[i][1],
          state: rows[i][2] })) }, item);
    assert.deepEqual(read(out).lines.map(l => [l.paid, l.balance, l.state]), out);
    // The panel derives the same figures, so an answer with any other one is refused.
    for (const i of out.keys()) {
      for (const [field, value] of [[0, out[i][0] + 1], [1, out[i][1] + 1],
          [2, out[i][2] === 'PAID' ? 'TODAY' : 'PAID']]) {
        const wrong = out.map(row => [...row]);
        wrong[i][field] = value;
        assert.ok(!accepted(() => read(wrong)), JSON.stringify([today, paid, plan, wrong]));
      }
    }
  }
});

replay("fis4/plan-replacement", ({ due, current, next }) => {
  const lines = current.map(([date, amount], i) => ({ number: i + 1, date, amount }));
  const terms = { item: { id: uuid(3), revision: 2, state: 'OPEN', due }, revision: 1, today: '2027-02-28', lines };
  return accepted(() => scheduleCommand(next.map(([date, amount]) => ({ date, amount: money(amount) })), terms));
});

function record(kind, [revenue, , cost, expense, adjustment], sign = 1) {
  const goods = kind !== 'SERVICE' && kind !== 'EXPENSE';
  const value = kind === 'PURCHASE' ? 640 : kind === 'COUNT' ? adjustment : 0 - cost - (goods ? expense : 0);
  const quantity = !goods ? 0 : value > 0 ? 1000 : -1000;
  const amounts = { quantity_delta_milli: quantity, value_delta_centavos: value, cost_centavos: cost,
    revenue_centavos: revenue, expense_centavos: expense, adjustment_centavos: adjustment };
  for (const name of Object.keys(amounts)) if (sign < 0) amounts[name] = 0 - amounts[name];
  return { sku: goods ? sku : '', unit: goods ? 'UN' : '', recorded_at: clock, original_id: '', ...amounts };
}
replay("fis4/overview-page", ({ rows, undone, visited, more }) => {
  const entries = [...rows.map(({ kind, amounts }, i) => ({ ...record(kind, amounts), operation_id: uuid(20 + i),
      kind })),
    ...undone.map(i => ({ ...record(rows[i].kind, rows[i].amounts, -1), operation_id: uuid(40 + i),
        original_id: uuid(20 + i), kind: 'REVERSAL' }))];
  const view = parseOverview({ ...empty, entries, more, next_cursor: more ? 'seguinte' : '' }, false,
      Array.from({ length: visited }, (_, i) => 'pagina-' + i));
  const { revenue, service, cost, expense, adjustment } = view.totals;
  return { sums: [revenue, service, cost, expense, adjustment], partial: view.partial };
});

replay("fis4/overview-cursor", ({ visited, next, more, rows }) => {
  const token = ([id, size]) => String(id).repeat(size);
  const entries = rows ? [{ ...record('SERVICE', [100, 100, 0, 0, 0]), operation_id: uuid(20), kind: 'SERVICE' }] : [];
  return accepted(() => parseOverview({ ...empty, entries, more, next_cursor: next ? token(next) : '' }, false,
      visited.map(token)));
});

const report = (month, fields = {}) => ({ month, revenue_centavos: '0', cost_centavos: '0', expense_centavos: '0',
  adjustment_centavos: '0', result_centavos: '0', entries: 0, sales: 0, open_drafts: 0,
  expense_breakdown: [], ...fields });
const amounts = (r, ...names) => Object.fromEntries(names.map(name => [name + '_centavos', String(r[name])]));
replay("fis4/monthly-report", r => accepted(() => parseReport(report('2026-12', {
  ...amounts(r, 'revenue', 'cost', 'expense', 'adjustment', 'result'), entries: r.entries, sales: r.sales,
  expense_breakdown: r.groups.map(g => ({ category: g.category, ...amounts(g, 'charges', 'reversed', 'net') })),
}), '2026-12', true)));
replay("fis4/report-month", ({ year, month }) => {
  const value = year + '-' + pad(month);
  return accepted(() => parseReport(report(value), value));
});

replay("fis4/print-pages", ({ costs, first, rest, tail }) => attempt(() => paginate(costs, first, rest, tail)));
replay("fis4/print-lines", ({ words, columns }) => wrapped(words.map(length => 'x'.repeat(length)).join(' '), columns));

const tag = (name, value) => '<' + name + '>' + value + '</' + name + '>';
const tags = fields => Object.entries(fields).filter(([, value]) => value !== null).map(([name, value]) =>
    tag(name, value)).join('');
const place = { xLgr: 'Rua Sintética', nro: 'S/N', xBairro: 'Centro', cMun: '5107925', xMun: 'SORRISO', UF: 'MT',
    CEP: '78890000' };
const point = value => (value / 100).toFixed(2);
const share = value => value ? point(value) : null;
function document({ consumer, items, products, freight, discount, total, payments }) {
  const model = consumer ? '65' : '55';
  const ide = { natOp: 'VENDA DE MERCADORIA', mod: model, serie: 1, nNF: 7, dhEmi: '2026-12-22T11:00:09-04:00', tpNF: 1,
      tpEmis: 1, tpAmb: 2 };
  const seller = { CNPJ: 'ZZTEST00000101', xNome: 'Oficina sintética', enderEmit: tags(place), IE: '000000001' };
  const buyer = { CNPJ: 'ZZBUYER0000140', xNome: 'Compradora sintética', enderDest: tags(place) };
  const tax = tag('imposto', tag('ICMS', tag('ICMSSN102', tags({ orig: 0, CSOSN: 102 }))));
  const lines = items.map(([value, part, less]) => tag('det',
      tag('prod', tags({ cProd: 'MESA-01', xProd: 'Mesa', NCM: '94033000', CFOP: 5102,
    uCom: 'UN', qCom: '1.000', vUnCom: '1.00', vProd: point(value), uTrib: 'UN', qTrib: '1.000', vUnTrib: '1.00',
        vFrete: share(part),
    vDesc: share(less) })) + tax));
  const sums = { vBC: '0.00', vICMS: '0.00', vBCST: '0.00', vST: '0.00', vProd: point(products), vFrete: point(freight),
      vSeg: '0.00',
    vDesc: point(discount), vIPI: '0.00', vOutro: '0.00', vNF: point(total) };
  const paid = payments.map(value => tag('detPag', tags({ tPag: '01', vPag: point(value) }))).join('');
  return '<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe versao="4.00" Id="NFe512612ZZTEST00000101' + model +
      '0010000000071482615370">' +
    tags({ ide: tags(ide), emit: tags(seller), dest: consumer ? null : tags(buyer) }) + lines.join('') +
    tags({ total: tag('ICMSTot', tags(sums)), transp: tag('modFrete', freight ? '0' : '9'), pag: paid }) +
        '</infNFe></NFe>';
}
replay("fis4/print-sums", given => accepted(() => printout(document(given))));
