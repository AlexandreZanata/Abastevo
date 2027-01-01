# Stored documents: archive, holds and monthly package

What happens to a synthetic document after its authority confirmed it, who may
read it and how it leaves the product. Beta boundary: restricted environment
(2), synthetic companies and loopback authorities. No stored document has fiscal
validity, and nothing here issues, cancels or transmits one.

## Rules

- **B-BR-FIS-250 — Separate rights.** Each step of a document is a permission
  of its own (`org-permissions-v12`):

  | Permission | Allows | Roles |
  | --- | --- | --- |
  | `fiscal.document.read` | List and open stored documents | OWNER, ADMIN, FINANCE |
  | `fiscal.document.prepare` | Prepare a draft, together with `fiscal.ledger.manage` | OWNER, ADMIN, FINANCE |
  | `fiscal.document.approve` | Decide about a document that somebody prepared. Today: place and lift a legal hold | OWNER, ADMIN |
  | `fiscal.document.export` | Take the package of a month, together with `fiscal.document.read` and `rpt.export.run` | OWNER, ADMIN |
  | `fiscal.document.issue`, `fiscal.document.cancel` | Nothing. Registered so that no other key can stand for them | Nobody |

  None can be delegated. A unit role can prepare a draft only for a sale at
  an establishment covered by both its ledger and preparation rights
  ([B-BR-FIS-207](establishments.md)). A signed client also needs its owner's
  preparation right and a grant that covers the sale. Neither path opens the
  archive. Reading, approving and exporting stored documents require direct
  rights for the whole company. `AUDITOR` keeps
  only the change log, and the complete company export stays with who manages the
  company settings ([permissions](../permissions.md)). While Fiscal is closed,
  the company context names no `fiscal.*` permission.
- **B-BR-FIS-251 — Register.** Only the restricted operator stores a document,
  and only one that its journal holds as `MATCHED`. The background process
  that advances the journal has no storage mandate. For models 55 and 65 it
  uses the receipt verified under that model. It copies the exact XML to
  the private storage first, reads it back, and then writes one row with the
  digest, the size, the instant on the receipt of the authority and the day of
  that instant in the offset of the receipt. A repeat is the same command. The
  first DPS evidence format kept no instant, so its documents are refused, never
  dated by guess.
- **B-BR-FIS-252 — Retention is a setting.** The product proposes no term. Until
  counsel approves one, `ANPFUEL_FISCAL_ARCHIVE_RETENTION_MONTHS` stays absent
  and each document reports `NO_TERM`. With a term, it reports `KEPT` until its
  last day and `TERM_ENDED` after it. That is information for a person: **no
  state removes a document, and the product has no command that does.** The start
  is the day on the receipt, which is a recorded fact and not the legal start of
  a term. That start also needs the opinion.
- **B-BR-FIS-253 — Legal hold.** A hold is a new row, never a change. Each
  document has a revision: odd means held. The command names the revision that
  the person saw, a closed reason (`TAX_AUDIT`, `LITIGATION`,
  `INTERNAL_REVIEW`) and nothing written freely, so that no name or case number
  enters. A held document reports `HELD` whatever the term.
- **B-BR-FIS-254 — Monthly package.** `fiscal.archive_month.zip` is one more kind
  of the existing [export job](../modules/intelligence.md). It takes `month` and
  optionally one `day` of it, has at most 5,000 documents and 16 MiB, and is
  whole or does not exist: a missing or changed file fails the job. A month over
  the limit leaves in days. The rights are checked at the request, at the build
  and at each delivery.
- **B-BR-FIS-255 — Access after the plan, and audit.** Reading, holding and
  exporting stored documents ask for a role and never for a paid plan, and go on
  in an archived company. Every page that is listed and every document that is
  opened is one audit event, written before the storage is asked for the file, so
  that a refused file is in the log too.

## Use cases

| Case | Path | Refusals |
| --- | --- | --- |
| **BUC-FIS-250** | A unit member prepares a draft for a sale in the unit | Sale outside the ledger grant, missing preparation right or preparation right for another unit |
| **BUC-FIS-251** | The operator runs `Archive` on a finished job of the [NF-e](nfe-recovery.md) or [DPS](dps-recovery.md) journal | Unfinished job, another company, storage down: no row |
| **BUC-FIS-252** | A reader lists a month by the day of the receipt and opens one document | Another company sees 404. A file that is lost or changed answers 503 |
| **BUC-FIS-253** | An approver places or lifts a hold on the revision that is on the screen | Another revision, or placing a hold twice, conflicts |
| **BUC-FIS-254** | An owner or administrator asks for a month, downloads it and checks it offline | No right at any of the three moments, unknown day, closed switch |

The operator worker is a library and has no command or schedule yet. Until
someone authorizes one, the archive of a real installation stays empty.

## Routes

`POST /v1/orgs/{org_id}/fiscal/archive/list`, `archive/open` and `archive/hold`,
in the [contract](../../../contracts/openapi/v1.yaml). The signed client API has
none of them. The package uses the export routes.

## Company panel

`Notas guardadas` is a section of its own, so that it stays open to who may read
documents after the plan ended. It appears only when the server announces Fiscal
and the reader holds `fiscal.document.read` for the whole company, and it asks
the server for nothing until a month is chosen. The browser refuses a list whose
state disagrees with the hold or with the term, and saves an XML only when its
bytes match the digest of the list. Two issuers can use the same model, series
and number. The whole-company list shows document IDs when those fields repeat
or the result spans pages. The accessible action names and every hold decision
include the full document ID. Other rows show the ID under `Conferência`.
A hold asks for the reason and a confirmation, names the revision on the screen,
repeats an uncertain command
with the same operation and reads the month again. The package is one of the
formats under `Relatórios e exportações`, offered with both document rights.

## Storage

The file is in the private bucket of the export files, as
`fiscal/{org_id}/{document_id}/{sha256}`. The product never deletes under that
prefix and [the storage check](../../operations/photo-storage.md) refuses an
expiry on it. The daily copy of the storage keeps it. The register is in
[`org_fiscal_archive`](../../../backend/db/migrations/000690_fiscal_archive.sql):
the serving login reads it, and only appends to `org_fiscal_archive_holds`.
The operator login needs `INSERT` on `org_fiscal_archive`, granted by hand with
the grants of its journal.

## Check a package offline

```bash
python3 scripts/fiscal_archive/verify.py package.zip --package-sha256 HEX
```

The [verifier](../../../scripts/fiscal_archive/verify.py) uses the Python
standard library and no network. It accepts a package only when the manifest and
the files agree one by one in name, size, digest and period. The manifest is not
signed: whoever can change a document can write its new digest there. Give the
digest that the product shows for the file to know that it is the one delivered.
A good result says nothing about fiscal validity.

## Open decisions

| Question | Who decides | What changes |
| --- | --- | --- |
| Term, its start and what happens after it | Tax counsel, then the owner | The setting, and a new rule before anything is removed |
| Purpose, access and term of buyer data inside an XML | Privacy review | Who may open and export |
| Who keeps the documents after a company closes | Counsel and the owner | Today they stay, and a closed company has no route to them |
