# ADR-040: A corrected ANP file replaces the stored prices of its week

## Status

Accepted. It replaces the "Updates" rows and the section "Corrections from ANP"
of [ADR-002](002-price-import-immutability.md). The keys, the audit log and the
repeated import of that record stay.

## Context

ANP sometimes publishes the file of a week again, with another address and
corrected prices. The app downloads the new file, but the rows of the week kept
their first values: the correction was ignored without a word, and the person
read a price that ANP had already withdrawn. The history screens read one value
for each week, so a second row for the same week would show two prices for one
date. The iPhone app already keeps only the last file of a week.

## Decision

- The key of a price is the week, the place or station, and the fuel. An import
  adds the rows that are missing and updates the values of the ones that exist.
- No row is deleted by an import. A row that the corrected file no longer has
  keeps its last value.
- Inside one file, the first row of a key counts, as before.
- The import stays one transaction: a refused or interrupted file changes no
  price (B-BR-ANP-LOCAL-01).
- The record that values changed is the append-only import log, which has one
  more `IMPORTED` line. The earlier value is not kept on the phone. The server
  keeps each file of ANP and each revision of a price.

## Consequences

- The screen, the comparison and the history show the last value that ANP
  published for the week.
- A repeated import of the same file still changes no row count and no value.
- A phone cannot say what the price was before the correction.

## Validation

- `AnpFuelDatabaseTest#aCorrectedFileOfTheSameWeekReplacesTheStoredValues`.
- `ImmutableImportHistoryTest`: the same file twice gives the same rows and one
  more audit entry.
