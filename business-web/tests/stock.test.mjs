import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { movement, stockHistory, stockRefusal, verifiedStockResult, scaledStock } = await load('stock');
const tank = { id: uuid(1), product: 'DIESEL_S10', name: 'Matriz', unit: 'L', state: 'ACTIVE', quantityMilli: 100000, valueCentavos: 60000 };
const other = {...tank, name: 'Destino', id: uuid(2)};
const input = { kind: 'RECEIPT', volume: '100,001', amount: '600,01', reason: '', fill: 'PARTIAL', asset: uuid(4), destination: other.id, adjust: false };
const make = (change = {}, targets = [other]) => movement(tank, {...input, ...change}, targets, [uuid(4)], uuid(3));
test('UC-STOCK-01/02: exact units, no implicit rounding and no price or expense invented at dispense', () => {
  const received = make();
  assert.deepEqual(received, {schema_version:1, operation_id:uuid(3), tank_id:tank.id, product:tank.product, unit:'L', kind:'RECEIPT', quantity_milli:100001, amount_centavos:60001});
  assert.equal(scaledStock('0,001',3),1);
  for (const volume of ['1,1234','', '0','1e4','-4','1.000,01','0x15','9007199254740993']) assert.throws(() => make({volume}));
  for (const amount of ['', '2,001','-5','NaN']) assert.throws(() => make({amount}));
  const dispense = make({kind:'DISPENSE', volume:'40'});
  assert.equal(dispense.quantity_milli,40000);
  assert.equal(dispense.asset_id,uuid(4));
  assert.equal(dispense.amount_centavos,undefined);
  assert.throws(()=>make({kind:'DISPENSE', asset:uuid(90)}));
  assert.throws(()=>make({kind:'DISPENSE', fill:'invalid'}));
});
test('UC-STOCK-03: transfer endpoints and physical count adjustments are explicit', () => {
  const sent = make({kind:'TRANSFER'});
  assert.equal(sent.counterpart_tank_id,other.id);
  assert.throws(()=>make({kind:'TRANSFER'},[{...other, product:'ETHANOL'}]));
  assert.throws(()=>make({kind:'TRANSFER',destination:tank.id},[tank]));
  assert.throws(()=>make({kind:'RECONCILE', volume:'0', adjust:true}));
  const measured = make({kind:'RECONCILE', volume:'0', adjust:false,reason:'Conferência'});
  assert.equal(measured.measured_milli,0);
  assert.equal(measured.apply_adjustment,false);
  assert.equal(measured.quantity_milli,undefined);
  assert.equal(make({kind:'ADJUST',volume:'-1,250',reason:'Ajuste medido'}).delta_milli,-1250);
  assert.throws(()=>make({kind:'ADJUST',volume:'1'}));
});
test('server history and replay are scoped to this exact tank, product and quantity', () => {
  const cmd = make();
  const m = { id:uuid(7), kind:'RECEIPT', tank_id:tank.id, product:tank.product, unit:'L', delta_quantity_milli:100001, amount_centavos:60001,
    occurred_at:'2026-05-01T09:15:00Z', pool_quantity_after_milli:200001, pool_value_after_centavos:120001, recognized_expense_centavos:0 };
  const response = { data_mode:'SYNTHETIC', replayed:true, result:{movement:m} };
  assert.doesNotThrow(()=>verifiedStockResult(cmd,response));
  const history = {data_mode:'SYNTHETIC', movements:[m],reconciliations:null};
  assert.match(stockHistory(tank,history)[0],/100,001 L/);
  for(const bad of [{unit:'KWH'}, {tank_id:uuid(9)}, {product:'ETHANOL'}, {amount_centavos:null}, {amount_centavos:1.5}]) {
    const changed = {...m,...bad};
    assert.throws(()=>verifiedStockResult(cmd,{...response,result:{movement:changed}}));
    assert.throws(()=>stockHistory(tank,{...history,movements:[changed]}));
  }
  assert.throws(()=>verifiedStockResult(cmd,{...response,result:{movement:{...m,delta_quantity_milli:100000}}}));
  assert.throws(()=>stockHistory(tank,{}));
  assert.throws(()=>stockHistory(tank,{...history,movements:[m,m]}));
});

test('UC-STOCK-02: dispense only queries active assets without filtering the historical dashboard', async () => {
  const { IntelligenceApi } = await load('intelligence');
  const calls = [];
  const api = new IntelligenceApi({
    async privatePost(path, body) {
      calls.push({path,body});
      return {items:[],next_cursor:''};
    }
  });
  const signal = new AbortController().signal;
  await api.targets(uuid(1),'ASSET','',signal,true);
  await api.targets(uuid(1),'ASSET','',signal);
  assert.deepEqual(calls.map(c=>c.body), [{limit:20,state:'ACTIVE'},{limit:20}]);
});
test('a receipt names a supplier in use and the ledger reads its name', () => {
  const names = [{ id: uuid(20), name: 'Posto Norte', kinds: ['STATION'], archived: false }, { id: uuid(21), name: 'Antigo', kinds: ['STATION'], archived: true }];
  const command = supplier => movement(tank, { ...input, supplier }, [tank, other], [], uuid(3), names);
  assert.equal(command(uuid(20)).supplier_id, uuid(20));
  assert.ok(!('supplier_id' in command('')));
  for (const wrong of [uuid(21), uuid(99)]) assert.throws(() => command(wrong), { kind: 'invalid' });
  assert.ok(!('supplier_id' in movement(tank, { ...input, kind: 'TRANSFER', supplier: uuid(20) }, [tank, other], [], uuid(3), names)));
  const row = { id: uuid(7), kind: 'RECEIPT', tank_id: tank.id, product: tank.product, unit: 'L', delta_quantity_milli: 1000, amount_centavos: 500,
    pool_quantity_after_milli: 1000, pool_value_after_centavos: 500, occurred_at: '2026-12-22T10:00:00Z', supplier_id: uuid(21) };
  const read = raw => stockHistory(tank, { data_mode: 'SYNTHETIC', movements: [raw], reconciliations: null }, names)[0];
  assert.match(read(row), /Antigo \(arquivado\)$/);
  assert.throws(() => read({ ...row, supplier_id: 'posto' }));
});

test('a movement refused by a closed month sends the person to who can reopen it', async () => {
  const { ApiError } = await load('api');
  assert.match(stockRefusal(new ApiError('conflict','PERIOD_LOCKED')),/período financeiro está fechado.*responsável financeiro/);
  assert.match(stockRefusal(new ApiError('conflict','STOCK_INSUFFICIENT')),/^Saldo insuficiente/);
  for (const other of [new ApiError('conflict','CONFLICT'), new ApiError('unavailable'), new Error('x')]) {
    assert.match(stockRefusal(other),/Confira os dados/);
  }
});
