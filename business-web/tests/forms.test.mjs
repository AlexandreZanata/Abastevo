import test from 'node:test';
import assert from 'node:assert/strict';
import { compile } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { accountKey, keyProblem, waitMessage } = await load('forms');

test('the key is checked like the server does before anything is sent', () => {
  const key = 'abcdefgh-jkmnpqrs_tuvwxyz2 3456789a';
  assert.equal(accountKey(key), 'abcdefghjkmnpqrstuvwxyz23456789a');
  for (const good of [key, key.toUpperCase(), ' ' + accountKey(key) + '\n', 'a'.repeat(32)]) assert.equal(keyProblem(good), '', good);
  for (const [raw, problem] of [
    ['', /Cole a chave/], [' -_ ', /Cole a chave/], ['a'.repeat(31) + '!', /só letras e números/], ['ç' + 'a'.repeat(31), /só letras e números/],
    ['a'.repeat(31), /a digitada tem 31/], ['a'.repeat(33), /a digitada tem 33/], ['a'.repeat(31) + '0', /nunca tem 0, 1, i, l nem o/], ['O' + 'a'.repeat(31), /nunca tem/],
  ]) assert.match(keyProblem(raw), problem, raw);
});

test('a wait is told in whole minutes', () => {
  assert.match(waitMessage(0), /Espere um minuto e/); assert.match(waitMessage(60), /um minuto/);
  assert.match(waitMessage(61), /Espere 2 minutos e/); assert.match(waitMessage(3600), /60 minutos/);
});
