import { DOCUMENTS } from './fiscalclients.js';
import { tally } from './fiscalvalues.js';
import { record } from './model.js';
import { check, instant, known } from './reviewqueue.js';

// States of the private journals (B-BR-FIS-246). The server sends counts only.
export const JOURNAL_STATES = {
  preparing: 'Em preparação, ainda não enviados',
  sent: 'Enviados, aguardando resposta',
  review: 'Em análise por uma pessoa',
  matched: 'Confirmados no ensaio',
  rejected: 'Recusados no ensaio',
  abandoned: 'Desistências antes do envio',
};
const STATES = Object.keys(JOURNAL_STATES) as (keyof typeof JOURNAL_STATES)[];

function counts(raw: unknown) {
  const r = record(raw), waiting = Object.hasOwn(r, 'waiting_since');
  check(Object.keys(r).length === STATES.length + (waiting ? 1 : 0));
  const values = STATES.map(state => ({state, total: tally(r[state])}));
  const open = values.some(v => v.total > 0 && (v.state === 'preparing' || v.state === 'sent' || v.state === 'review'));
  // A wait without an open document, or the reverse, is a broken summary.
  check(open === waiting);
  let since = '';
  if (waiting) {
    check(instant(r.waiting_since));
    since = r.waiting_since;
  }
  return {values, since, total: values.reduce((sum, v) => sum + v.total, 0)};
}

function documentTerm(raw: unknown) {
  const r = record(raw), plan = r.plan;
  check(Object.keys(r).length === 7 && typeof r.enabled === 'boolean');
  const start = tally(r.term_start), end = tally(r.term_end), limit = tally(r.limit);
  const confirmed = tally(r.confirmed), pending = tally(r.pending);
  if (!r.enabled) {
    check(plan === '' && !start && !end && !limit && !confirmed && !pending);
    return null;
  }
  check(known(DOCUMENTS, plan) && limit === DOCUMENTS[plan] && confirmed + pending <= limit && start > 0 && end > start && end <= 253402300799);
  return {plan, start, end, limit, confirmed, pending, used: confirmed + pending};
}

export function parseJournal(raw: unknown) {
  const r = record(raw);
  check(Object.keys(r).length === 3);
  return {goods: counts(r.goods), service: counts(r.service), term: documentTerm(r.term)};
}
export type Journal = ReturnType<typeof parseJournal>;
