# Code tables with candidate search

**B-BR-FIS-269 / BUC-FIS-269.** A member who can read the ledger searches a dated
copy of a public code table while filling in a [service review](nfse-review.md)
or a [DPS preview](nfse-preview.md). The answer is a list of candidates and never
a choice.

- Match the start of a code, or every typed word in any order and without
  accents. Return at most 20 candidates in code order and say when more exist.
- Give no score, default or tax effect. One match is still a candidate. The
  panel shows text only and never fills in a field, so a person types the code.
- Return the edition, the SHA-256 of the source and `currency` `UNCONFIRMED` with
  each answer. The panel states that nobody compared the copy with the list in
  force. A missing code is not proof that it does not exist.
- Refuse the whole table when one byte differs from the reviewed list.
- Keep the query out of URLs, logs and storage. A failed search keeps the
  rehearsal on the screen. A refused access clears it.

`POST /v1/orgs/{org_id}/fiscal/codes/search` takes exactly `table` and `query`,
from 2 to 80 characters without outer spaces and in at most 1,024 bytes. It needs
the company session and `fiscal.ledger.manage` for the whole company. Integration
clients cannot call it. It has no route while the Fiscal module is off.

## Tables

| Table | Content | Edition | Source |
|---|---|---|---|
| `NATIONAL_SERVICE` | 335 national service codes of six digits | 2025-10-03 | Annex B, sheet `LISTA.SERV.NAC.` |
| `NBS` | 917 NBS 2.0 codes of nine digits | 2025-10-03 | Annex B, sheet `LISTA.NBS_v2.0` |
| `IBGE_CITY` | 5,571 municipalities | 2026-10-26, the day the repository received it | The [municipality table](../../../backend/internal/platform/municipalities/municipalities.go) of this repository |

Annex B is the workbook
`anexo_b-nbs2-lista_servico_nacional-snnfse.xlsx` of the national NFS-e
documentation, 83,277 bytes, SHA-256
`a588fea05010a037826d826dd74520e32651bee926f2faa1ffd2794fba55d424`. The edition is
the last change recorded inside the file. The verification used a local copy.

**UNCONFIRMED.** On 2026-12-29 the copy was not compared with the file on the
official portal, so its origin and its currency rest on the local record. The
city table has no recorded source date. Compare both before using a code outside
a rehearsal.

`cIndOp`, `CST` and `cClassTrib` have no search. No reviewed copy of their tables
exists here, and a partial list would look complete.

## Reproduction

```sh
python3 -B -m unittest discover -s scripts/fiscal_codes
python3 -B scripts/fiscal_codes/extract.py --directory /private/annexes nbs
cd backend && go test -count=1 ./internal/modules/fiscalissuance/adapters/codes
```

The [extractor](../../../scripts/fiscal_codes/extract.py) expects the file name
`anexo-b.xlsx`, checks its size and digest and writes one list. Exit 2 means that
the file is not the reviewed one. To adopt another edition, review the
differences and change the pins, the lists and this page together.
