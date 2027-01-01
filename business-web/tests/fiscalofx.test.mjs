import assert from 'node:assert/strict';
import test from 'node:test';
import {compile} from './support.mjs';

const {load,cleanup} = compile();
process.on('exit',cleanup);
const {statementLines,statementCandidates,selectedLines} = await load('fiscalcash');
const bytes = text => new TextEncoder().encode(text);
const line = (id,amount,type='CREDIT') =>
  '<STMTTRN><TRNTYPE>'+type+'</TRNTYPE><TRNAMT>'+amount+'</TRNAMT><FITID>'+id+'</FITID></STMTTRN>';
const start='<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>';
const end='</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>';
const statement = rows => start + rows + end;
const one = line('TEST-123','25.00'), two = line('TEST-456','-0.07','DEBIT');

test('B-BR-FIS-283 local OFX reads exact signed cents, separate references and direction for manual or batch review',()=>{
  const raw=bytes('\ufeff<?xml version="1.0" encoding="UTF-8"?>\r\n'+statement(one+'\n'+two));
  const fields=[{line:2,direction:'IN',reference:'TEST-123',amount_centavos:2500},
    {line:3,direction:'OUT',reference:'TEST-456',amount_centavos:7}];
  assert.deepEqual(statementLines(raw),fields);
  assert.deepEqual(selectedLines([statementLines(raw)[1]]),[{direction:'OUT',reference:'TEST-456',amount_centavos:7}]);
  const part={direction:'IN',amount:1000,whole:2500};
  assert.deepEqual(statementCandidates(raw,part),[{line:2,reference:'TEST-123'}]);
  assert.deepEqual(statementCandidates(raw,{...part,whole:1000}),[]);
  for(const [amount,expected] of [['10000000000.00',1e12],['0.01',1],['100.1',10010],['1',100]])
    assert.equal(statementLines(bytes(statement(line('TEST-123',amount))))[0].amount_centavos,expected);
  const many=Array.from({length:500},(_,i)=>line('TEST-'+(i+1000),'1.23'));
  assert.equal(statementLines(bytes(statement(many.join('')))).length,500);
  assert.throws(()=>statementLines(bytes(statement(many.join('')+one))));
});

test('B-BR-FIS-283 malformed documents, external data, duplicate rows or ambiguous signs fail as a unit without file diagnostics',()=>{
  const normal=statement(one);
  for(const broken of ['',statement(''),normal+normal,normal+'X',normal.slice(0,-6),statement(one+one),
    statement(one+line('TEST-123','-10','DEBIT')),statement(one+line('TEST-222','-1.20')),
    normal.replace('CREDIT','DEBIT'),normal.replace('CREDIT','OTHER'),normal.replace('TEST-123','TOO'),
    normal.replace('TEST-123','TEST-1&amp;2'),normal.replace('<STMTTRN>','<STMTTRN a="PRIVATE">'),
    normal.replace('<TRNTYPE>','<FITID>PRIVATE</FITID><TRNTYPE>'),normal.replace('25.00','25.00</TRNAMT><TRNAMT>7'),
    normal.replace('TEST-123','<![CDATA[PRIVATE]]>'),normal.replace('TEST-123','&#65;PRIVATE'),
    '<!DOCTYPE OFX SYSTEM "PRIVATE">'+normal,'<?xml-stylesheet href="PRIVATE"?>'+normal,
    normal.replace('<FITID>','<MEMO>PRIVATE</MEMO><FITID>'),normal.replace('TEST-123','TEST-123\n'),
    normal.replace('<OFX>','<OFX xmlns="PRIVATE">'),statement(one)+' '.repeat(65536),
    ...['0','0.00','+1.00','1.000','10000000000.01','0.001','01.00','1,00','1e2','1.',' 1.00'].map(v=>statement(line('TEST-123',v)))])
    assert.throws(()=>statementLines(bytes(broken)),e=>!String(e).includes('PRIVATE')&&!String(e).includes('TEST-123'));
});
