// B-BR-BO-112: after a lost answer the same content repeats its operation, and
// changed content is a new one.
import assert from 'node:assert/strict';

// `sent` collects the commands with their key, `lose(on)` makes their answers
// get lost, `send` presses the button and `error` reads the line of the form.
export async function repeatsOperation({ sent, lose, send, change, error }) {
  sent.length = 0;
  lose(true);
  await send();
  assert.match(error(), /Falha de rede\. Verifique a conexão e tente de novo\.$/, sent[0]?.path);
  await send();
  change();
  await send();
  lose(false);
  await send();
  assert.equal(error(), '');
  const [first, same, other, last] = sent.map(({ key }) => key);
  assert.equal(sent.length, 4);
  assert.match(first, /^[0-9a-f-]{36}$/);
  assert.deepEqual([same === first, other === first, last === other], [true, false, true], sent[0].path);
}
