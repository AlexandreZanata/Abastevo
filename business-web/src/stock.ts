import {ApiError} from './api.js';
import {dateTime, money, quantity, product} from './format.js';
import {isUuid, record} from './model.js';
import type {IntelligenceSource, IntelligenceState, StockTankItem} from './intelligence.js';

const actions = { RECEIPT:'Receber combustível', DISPENSE:'Abastecer veículo ou máquina', TRANSFER:'Transferir entre tanques',
  RECONCILE:'Conferir medição', ADJUST:'Registrar ajuste' };
const kinds = { RECEIPT:'Entrada', DISPENSE:'Abastecimento', TRANSFER_IN:'Transferência recebida', TRANSFER_OUT:'Transferência enviada', ADJUSTMENT:'Ajuste' };
const states = { OPEN:'Em aberto', EXPLAINED:'Justificada', ADJUSTED:'Ajustada' };
const units: Record<string,string> = {L:'L', M3:'m³', KWH:'kWh'};
type Row = Record<string, unknown>;
function ensure(value: unknown): asserts value { if (!value) throw new ApiError('unavailable'); }
function valid(value: unknown): asserts value { if (!value) throw new ApiError('invalid'); }

export function scaledStock(text:string, precision:2|3, signed = false):number {
  const match = /^(-?)([0-9]{1,13})(?:[.,]([0-9]+))?$/.exec(text.trim());
  valid(match && (signed || !match[1]) && (match[3]?.length ?? 0) <= precision);
  const integer = Number(match[1]+match[2]+(match[3] ?? '').padEnd(precision,'0'));
  valid(Number.isSafeInteger(integer) && Math.abs(integer) <= (precision === 2 ? 1_000_000_000_000 : 1_000_000_000));
  return integer;
}

export function stockTanks(res:Row):StockTankItem[] {
  ensure(res.data_mode === 'SYNTHETIC' && Array.isArray(res.tanks));
  const seen = new Set<string>();
  return res.tanks.map(value => {
    const r = record(value);
    ensure(isUuid(r.id) && !seen.has(r.id) && typeof r.name === 'string' && r.name.trim() &&
      typeof r.unit === 'string' && Object.hasOwn(units,r.unit) && typeof r.product === 'string' && r.product &&
      [r.quantity_milli,r.value_centavos].every(Number.isSafeInteger) && typeof r.allow_negative === 'boolean' &&
      (r.state === 'ACTIVE' || r.state === 'ARCHIVED'));
    seen.add(r.id);
    return {id:r.id, name:r.name, state:r.state, product:r.product, unit:r.unit, quantityMilli:Number(r.quantity_milli),
      valueCentavos:Number(r.value_centavos), allowNegative:r.allow_negative};
  });
}

interface StockInput {kind:string; volume:string; amount:string; reason:string; fill:string; asset:string; destination:string; adjust:boolean}
const compatible = (from:StockTankItem, to:StockTankItem) =>
  to.id !== from.id && to.state === 'ACTIVE' && to.unit === from.unit && to.product === from.product;
export function movement(tank:StockTankItem, input:StockInput, tanks:StockTankItem[], assets:string[], operationId:string):Row {
  const {kind, asset, destination, fill, adjust} = input;
  const reason = input.reason.trim();
  valid(tank.state === 'ACTIVE' && isUuid(tank.id) && isUuid(operationId) && Object.hasOwn(actions,kind) && reason.length <= 500);
  const value = scaledStock(input.volume,3,kind === 'ADJUST');
  const base = {schema_version:1, operation_id:operationId, tank_id:tank.id, product:tank.product, unit:tank.unit, kind};
  if (kind === 'RECONCILE') {
    valid(!adjust || reason);
    return {...base, measured_milli:value, apply_adjustment:adjust, reason};
  }
  if (kind === 'ADJUST') {
    valid(value && reason);
    return {...base, delta_milli:value, reason};
  }
  valid(value > 0);
  const cmd = {...base, quantity_milli:value};
  if (kind === 'RECEIPT') return {...cmd,amount_centavos:scaledStock(input.amount,2)};
  if (kind === 'TRANSFER') {
    valid(isUuid(destination) && tanks.some(t=>t.id === destination && compatible(tank,t)));
    return {...cmd,counterpart_tank_id:destination};
  }
  valid(isUuid(asset) && assets.includes(asset) && ['FULL','PARTIAL','UNKNOWN'].includes(fill));
  return {...cmd,asset_id:asset,fill};
}

function eventTime(value:unknown) {
  ensure(typeof value === 'string' && Number.isFinite(Date.parse(value)));
  return dateTime(value);
}
function entry(row:Row, id:unknown, code:unknown, unit:unknown):string {
  ensure(isUuid(row.id) && row.tank_id === id && row.unit === unit && typeof unit === 'string' && row.product === code &&
    typeof row.kind === 'string' && Object.hasOwn(kinds,row.kind) &&
    [row.delta_quantity_milli,row.amount_centavos,row.pool_quantity_after_milli,row.pool_value_after_centavos].every(Number.isSafeInteger));
  return [eventTime(row.occurred_at), kinds[row.kind as keyof typeof kinds], quantity(row.delta_quantity_milli,unit),
    money(row.amount_centavos),'Saldo '+quantity(row.pool_quantity_after_milli,unit)].join(' · ');
}
function measurement(row:Row,id:unknown,unit:string):string {
  ensure(isUuid(row.id) && row.tank_id === id && typeof row.state === 'string' && Object.hasOwn(states,row.state) &&
    [row.measured_milli,row.variance_milli,row.recorded_milli].every(Number.isSafeInteger) &&
    Number(row.measured_milli)-Number(row.recorded_milli) === row.variance_milli);
  return [eventTime(row.measured_at),states[row.state as keyof typeof states],'Medição '+quantity(row.measured_milli,unit),
    'Diferença '+quantity(row.variance_milli,unit)].join(' · ');
}
export function stockHistory(tank:StockTankItem, raw:Row):string[] {
  ensure(raw.data_mode === 'SYNTHETIC');
  // The Go reader serializes a nil slice as null. A missing field is not an empty list.
  const read = (value:unknown, limit:number, line:(r:Row)=>string) => {
    if (value === null) return [];
    ensure(Array.isArray(value) && value.length <= limit);
    const ids = new Set<unknown>();
    return value.map(v => {
      const row = record(v);
      ensure(!ids.has(row.id));
      ids.add(row.id);
      return line(row);
    });
  };
  return [...read(raw.movements,200,r=>entry(r,tank.id,tank.product,tank.unit)),
    ...read(raw.reconciliations,100,r=>measurement(r,tank.id,tank.unit))];
}
export function verifiedStockResult(command:Row, raw:Row):void {
  const result = record(raw.result);
  ensure(raw.data_mode === 'SYNTHETIC' && typeof raw.replayed === 'boolean');
  if (command.kind === 'TRANSFER') {
    ensure([result.transfer_centavos,result.source_after_milli,result.destination_after_milli].every(Number.isSafeInteger));
  } else if (command.kind === 'ADJUST') {
    ensure([result.after_quantity_milli,result.after_value_centavos].every(Number.isSafeInteger));
  } else if (command.kind === 'RECONCILE') {
    const row = record(result.reconciliation);
    measurement(row,command.tank_id,String(command.unit));
    ensure(row.measured_milli === command.measured_milli);
  } else {
    const row = record(result.movement);
    entry(row,command.tank_id,command.product,command.unit);
    ensure(row.kind === command.kind);
    if (row.kind === 'RECEIPT') {
      ensure(row.delta_quantity_milli === command.quantity_milli && row.amount_centavos === command.amount_centavos &&
        row.recognized_expense_centavos === 0);
    } else {
      ensure(row.delta_quantity_milli === -Number(command.quantity_milli) && row.asset_id === command.asset_id &&
        isUuid(row.fueling_id) && isUuid(row.expense_id) && row.recognized_expense_centavos === row.amount_centavos);
    }
  }
}
