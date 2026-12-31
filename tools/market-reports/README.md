# Mercado comparison reports

Turns a comparison of two to five cities from Abastevo Mercado into an
accessible HTML preview, a print-ready A4 PDF and CSV spreadsheets. The product
rules are in [SPEC.md](SPEC.md). Nothing here is wired to the site, the API or
billing yet.

## Generate the examples

```sh
node tools/market-reports/demo.mjs --output build/market-reports/exemplos
```

The command needs no network and writes three real comparisons from the edition
embedded in the API, plus an `index.html` that links them. The output directory
must not exist. A failure leaves nothing behind. `build/` is ignored by Git, so
keep reports there and never commit them.

Requirements: Node 20.11 or newer (checked with 26), Python 3.12 with the
browser packages pinned in
[business-web/tests/requirements.txt](../../business-web/tests/requirements.txt)
and Google Chrome, or another Chromium named by `CHROME_BIN`. The tool adds no
dependency. Fonts and logo come from `landing/`, under the notice copied into
each document.

## Parts

| Path | Role |
| --- | --- |
| `report.mjs`, `lib/` | The library. Pure ES modules without I/O, so they run in a browser or in Node. |
| `dev/edition.mjs` | Development only. Verifies the version, month, sources and digest of the embedded edition, and answers like the comparison route. |
| `dev/package.mjs`, `dev/print.py` | Development only. Publish a complete directory or nothing, and print the PDF offline. |
| `dev/verify.py` | Recomputes every figure, highlight note, chart point and spreadsheet cell from the edition without the library, and compares every text of the PDF, in order, with the preview. |

`createReport({ month, rows }, { brand, edition, folder, pdf })` returns
`{ html, files, subject }` or throws a `ReportError` with a stable `code` and a
message in Portuguese. It copies only the fields it shows. Pass `rows` in the
order the reader chose, because the API sorts them by city code.

## Check

```sh
node --test tools/market-reports/tests/
python3 -B tools/market-reports/dev/verify.py build/market-reports/exemplos
cd tools/market-reports/tests && python3 -B -m unittest test_output
```

`test_output` opens the previews at 20 widths, from 160 to 1920 CSS pixels, and
with twice the default letter size, reads the PDF pages and plants errors that
`verify.py` must notice. It needs `poppler-utils`. Set `MARKET_REPORTS` to an
absolute package path to check that package instead of a new one. No CI job runs
these checks yet, so run all three before a change is merged.

Two runs with the same edition, code and Chrome version give identical bytes.
The PDF dates are the review date of the edition, not the time of printing.
Chromium runs without name resolution, so printing sends no packet.
