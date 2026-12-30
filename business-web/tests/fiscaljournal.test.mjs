import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { parseJournal, JOURNAL_STATES } = await load('fiscaljournal');
const { Fiscal } = await load('fiscal');
const { ApiError } = await load('api');
const none = { preparing: 0, sent: 0, review: 0, matched: 0, rejected: 0, abandoned: 0 };
const since = '2027-01-04T15:00:00Z';
const goods = { ...none, sent: 1, review: 1, matched: 12, waiting_since: since };
const term = { enabled: true, plan: 'STARTER', term_start: 1798761600, term_end: 1801440000, limit: 100, confirmed: 12, pending: 2 };
const beta = { enabled: false, plan: '', term_start: 0, term_end: 0, limit: 0, confirmed: 0, pending: 0 };
const page = { goods, service: none, term };
const invalid = raw => assert.throws(() => parseJournal(raw), { kind: 'unavailable' });

test('the journal summary keeps counts and refuses anything else', () => {
  const value = parseJournal(page);
  assert.deepEqual(value.goods.values.map(v => v.state), Object.keys(JOURNAL_STATES));
  assert.equal(value.goods.total, 14);
  assert.equal(value.goods.since, since);
  assert.equal(value.service.total, 0);
  assert.deepEqual([value.term.used, value.term.limit], [14, 100]);
  assert.equal(parseJournal({ ...page, term: beta }).term, null);
  // An identifier must never reach the page, whatever its name is.
  invalid({ ...page, operation_id: uuid(1) });
  invalid({ ...page, goods: { ...goods, operation_id: uuid(1) } });
  invalid({ ...page, term: { ...term, org_id: uuid(1) } });
  for (const broken of [{ sent: -1 }, { sent: 1.5 }, { sent: '1' }, { matched: null }]) invalid({ ...page, goods: { ...goods, ...broken } });
  // The wait belongs to an open document.
  invalid({ ...page, goods: { ...none, matched: 1, waiting_since: since } });
  invalid({ ...page, goods: { ...none, sent: 1 } });
  invalid({ ...page, goods: { ...goods, waiting_since: 'ontem' } });
});

test('the document term agrees with the plan', () => {
  for (const broken of [{ plan: 'FREE' }, { limit: 1000 }, { confirmed: 99 }, { term_end: term.term_start }, { enabled: 'true' }]) invalid({ ...page, term: { ...term, ...broken } });
  invalid({ ...page, term: { ...beta, confirmed: 1 } });
  invalid({ ...page, term: { ...beta, plan: 'STARTER' } });
});

const org = uuid(1);
const who = (...permissions) => ({ accountId: uuid(2), organization: { id: org, name: 'Empresa A', membershipId: uuid(3) }, permissions });
const view = { items: [], entries: [], billing: { state: 'DISABLED', can_write: true, sales: false, plan: '', portal_url: '' }, drafts: [], more: false, next_cursor: '' };
function fixture(answer) {
  const calls = [];
  const c = new Fiscal({ async privatePost(path, body) {
    calls.push([path, body]);
    return path.endsWith('/overview/read') ? view : answer();
  } }, () => {}, () => {}, () => {});
  c.select(who('fiscal.ledger.manage'));
  return { c, calls };
}

test('the panel reads the summary on request and drops it with the page', async () => {
  let answer = () => page;
  const { c, calls } = fixture(() => answer());
  await c.journalRead();
  assert.equal(calls.length, 0, 'nothing to read before the overview');
  await c.load();
  await c.journalRead();
  assert.deepEqual(calls.at(-1), ['/v1/orgs/' + org + '/fiscal/journal/read', {}]);
  assert.equal(c.state.journal.goods.total, 14);
  // A failure never leaves an old count on screen.
  answer = () => { throw new ApiError('unavailable'); };
  await c.journalRead();
  assert.equal(c.state.journal, null);
  assert.equal(c.retryable, false);
  answer = () => page;
  await c.load();
  assert.equal(c.state.journal, null);
  await c.journalRead();
  c.select(who('fin.payment.record'));
  assert.equal(c.state.journal, null);
  await c.journalRead();
  assert.equal(calls.at(-1)[0].endsWith('/journal/read'), true);
  assert.equal(calls.length, 5);
});
