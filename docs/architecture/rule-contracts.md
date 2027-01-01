# Rule contracts

Every business rule that the documents define has one row in
[`contracts/rules/`](../../contracts/rules). The row says what kind of rule it
is and what holds it. Rules that decide over values are also modelled in
[Lean](https://lean-lang.org) in [`contracts/lean/`](../../contracts/lean),
proved there, and compared with the code case by case.

## What a proof says, and what it does not

A Lean theorem is about a **model** of the rule. It holds for every input, not
for a sample. The model is tied to the product by **cases**: Lean writes the
answers of the model to `contracts/testdata/lean/<area>/<function>.json`, and a
test of the product replays each one against the real function. If the code
changes its answer, its test fails. If the model changes, the cases change and
the same test fails.

The proof does not cover what the cases do not reach: the database, the
network, the clock, a race between two transactions, a screen. Those rules are
held by ordinary tests, and the row names them.

## The row

| Field | Meaning |
|-------|---------|
| `rule`, `title`, `doc` | Identifier, short text and the document that defines it. |
| `kind` | `logic`: a decision over values. `data`: held by the database, a transaction or a lock. `interface`: text, layout or what a screen shows. `operation`: how the service is run, released or licensed. |
| `state` | `proved`: a theorem carries it and its cases run against the code. `tested`: a named test fails when the rule breaks. `open`: nothing in the register holds it. `statement`: the line is no rule, and `note` says why. |
| `code`, `tests` | `path#name`, checked: the file must exist and contain the name. |
| `models` | The case files that the tests replay. |
| `note` | What a `proved` or `tested` row does not cover, or why a row is open. |

`open` is an honest answer. A row is never promoted without a proof or a test
that was seen to fail when the rule is broken.

`statement` is for a line that has the shape of a rule and gives the product
nothing to do: the number of a road or of a task, the order of past work, the
record of a gate, a limit of scope, a policy about evidence. It is not a softer
`open`. When in doubt the row stays `open`.

## Rules

- **B-BR-RULE-01 — One row for each rule.** A rule that a document defines has
  a row. The check names the new rules that have none; it does not fail for
  them, so a branch that is older than the register can still be merged.
- **B-BR-RULE-02 — No claim without its evidence.** The check fails when a row
  names a file, function, test, model or theorem that is not there.
- **B-BR-RULE-03 — Finished proofs only.** The audit refuses a theorem that
  rests on anything but `propext`, `Classical.choice` and `Quot.sound`. This
  excludes `sorry`, new axioms and `native_decide`.
- **B-BR-RULE-04 — The model answers, the code obeys.** Case files are written
  by Lean only. CI generates them again and fails when they differ from the
  files in the repository.
- **B-BR-RULE-05 — A line that is no rule is counted apart.** A `statement` has
  the kind `operation`, a reason in `note`, and no code, test, model or
  theorem. The check refuses any other, and the reports do not count it among
  the rules.

## Adding or changing a rule

1. Write the rule in its document, then `python3 scripts/rule_contracts.py sync`.
2. Model it in `contracts/lean/Abastevo/Rules/<Area>.lean`: the function that
   the code implements, the theorems marked `@[rule "…"]`, and `vectors` with
   the limits and at least one case on each side of them.
3. `make rule-contracts` builds the proofs, audits them and writes the cases.
4. Replay the cases with `leancontract.Replay` (Go) or `LeanContract.replay`
   (Kotlin), then fill the row.

`python3 scripts/rule_contracts.py check` needs neither Lean nor a network and
is part of the quick verification. `… report` counts the rules by family.
