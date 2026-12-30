import { ApiError } from './api.js';
import type { StatementLine } from './fiscalcash.js';

function requireOfx(ok:unknown): asserts ok {
  if (!ok) throw new ApiError('invalid');
}

// B-BR-FIS-283. Read only the synthetic OFX XML profile. No general XML
// parser, entities, attributes, extensions, external resources or diagnostics.
// Start at row 2 just like the equivalent normalized CSV with its header.
export function ofxLines(text:string, referencePattern:RegExp) {
  const rows:StatementLine[] = [], used = new Set<string>();
  let offset = 0;
  function take(pattern:RegExp) {
    pattern.lastIndex = offset;
    const found = pattern.exec(text);
    requireOfx(found);
    offset = pattern.lastIndex;
    return found;
  }
  take(/(?:<\?xml version="1\.0"(?: encoding="UTF-8")?\?>[ \r\n\t]*)?<OFX>[ \r\n\t]*<BANKMSGSRSV1>[ \r\n\t]*<STMTTRNRS>[ \r\n\t]*<STMTRS>[ \r\n\t]*<BANKTRANLIST>[ \r\n\t]*/y);
  while (text.startsWith('<STMTTRN>',offset)) {
    requireOfx(rows.length < 500);
    const [,type] = take(/<STMTTRN>[ \r\n\t]*<TRNTYPE>(CREDIT|DEBIT)<\/TRNTYPE>[ \r\n\t]*/y);
    const [,sign,whole,cents=''] = take(/<TRNAMT>(-?)(0|[1-9][0-9]{0,10})(?:\.([0-9]{1,2}))?<\/TRNAMT>[ \r\n\t]*/y);
    const [,reference] = take(/<FITID>([^<>]{1,64})<\/FITID>[ \r\n\t]*<\/STMTTRN>[ \r\n\t]*/y);
    const amount = Number(whole + cents.padEnd(2,'0'));
    requireOfx((type === 'DEBIT') === !!sign && amount >= 1 && amount <= 1_000_000_000_000 &&
      referencePattern.test(reference) && !used.has(reference));
    used.add(reference);
    rows.push({line:rows.length+2,reference,direction:sign ? 'OUT' : 'IN',amount_centavos:amount});
  }
  take(/<\/BANKTRANLIST>[ \r\n\t]*<\/STMTRS>[ \r\n\t]*<\/STMTTRNRS>[ \r\n\t]*<\/BANKMSGSRSV1>[ \r\n\t]*<\/OFX>[ \r\n\t]*/y);
  requireOfx(offset === text.length && rows.length > 0);
  return rows;
}
