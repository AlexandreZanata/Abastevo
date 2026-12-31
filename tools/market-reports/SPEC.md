# Mercado comparison report

Turns a comparison that Abastevo Mercado already authorized into a document a
shop owner or a sales manager can take to a meeting. It is a presentation
library. It never runs a query, spends the allowance, enables a plan or reads
a session. The access rules stay in
[Mercado Pro](../../docs/product/market-pro.md) and
[billing](../../docs/product/market-subscription.md).

## B-BR-MREP-01 · Authorized input only

The one input is the reply of `POST /v1/market/pro/compare`, `{month, rows}`.
The API sorts the rows by city code, so the caller puts them back in the order
the reader chose, as Mercado Pro does on screen. Copy the listed fields into a new object and
drop everything else, so an account, a token or billing state in the document
cannot reach an output. The library performs no I/O and imports no platform
module. The caller supplies fonts, logo and the optional edition reference.

## B-BR-MREP-02 · Reject an inconsistent document

Refuse the whole report, never repair it, when any of these fails.

- Two to five rows, with distinct seven-digit IBGE codes. The first two digits
  belong to the stated UF.
- One competence. Every row repeats the month of the reply. The history holds
  only valid months up to it and its last value equals the total.
- Counts are safe non-negative integers. Vehicle types add up to the plated
  total. Prior type counts are all present or all absent and add up to the
  fleet of the same month a year earlier.
- A published annual change matches the history. Published percentages match
  their counts within the eight-decimal rounding of the edition.
- A ranking has at most ten distinct names in descending order. Its rows,
  others and unidentified add up to the RENAVAM total of that city. Fewer than
  ten rows leave nothing in others.
- Names are printable text without control or direction-changing characters.
  Sources are HTTPS pages of the two official publishers.

## B-BR-MREP-03 · Change in twelve months

Compare with the same month of the previous year and with no other month.

| Base | Difference | Percentage | Status in CSV |
| --- | --- | --- | --- |
| Greater than zero | yes | yes | `calculada` |
| Zero | yes | undefined, never zero or infinite | `base_zero` |
| Absent | absent | absent | `base_ausente` |

A zero count is a value. An absent month, type or base is never shown as zero.

## B-BR-MREP-04 · Three highlights

1. **Largest fleet**, by plated vehicles.
2. **Largest change in vehicles**. Absolute means counted in vehicles, not
   without a sign. Order by the signed difference, as Mercado Pro does.
3. **Largest growth rate**, only among cities with a base above zero.

Name every tied city, or say that all of them tied. Compare rates as exact fractions. When two different
rates would print alike, show more decimals, up to six, and say so if even
that does not separate them. When no city grew, say it. When every comparable
city fell, title the highlight as a fall and give the smallest and the largest
one. When some city fell while another grew, name up to two that fell or, beyond
that, count them and point to the table with their figures. Point out a fall
larger than the best increase. Name the cities left out for lack of a base.

## B-BR-MREP-05 · Separate universes

Types use the plated total of the city. Brands and models use the RENAVAM total
of the city. Show both totals and never add, subtract or mix them in one share.
Always show others and unidentified beside a ranking. Unidentified brands are records
outside the equivalence list of [the model rules](../../docs/product/market-models.md)
or without a description, so never blame the source for them. A brand missing from a
city's ten rows is "outside the ten", which is neither zero nor absent from the
fleet. Never add truncated rankings into a regional one, and never infer a type
that a city did not report.

## B-BR-MREP-06 · History without invention

Show up to thirteen months ending at the competence. Break the line at a
missing month and list that month as having no data. Panels share one relative
scale, so slopes can be compared across cities of different sizes, and state
absolute counts at both ends. Label any axis that does not start at zero.

## B-BR-MREP-07 · Factual wording

Registered stock changes with entries, transfers and removals. The report
does not estimate revenue, sales, demand, traffic or whether a branch is
viable, and says so on the first page.

## B-BR-MREP-08 · One document, three forms

The HTML preview and the A4 PDF come from the same markup. The first page
stands alone. Every value drawn in a chart is also text in a table. Meaning
never depends on color. The preview needs no server, script or external
resource and works with a keyboard from 320 CSS pixels up. It also holds at a
zoom of 200% or twice the default letter size on those phones, which leaves
160 CSS pixels. Down to that width every number is whole, the page never slides
sideways and no word is cut in the middle, except a few of the longest words of
the edition. The preview guarantees nothing below 160 CSS pixels.

A table wider than the screen slides, says so and sizes its columns to exact
whole cities, or to one half of a city on narrow phones, so no number stops half
hidden below the names or sliced at the right edge of the frame. The name of the
city, and a note that stands in for its two numbers, stay visible in each half.
A single word of 12 letters or more in a city name, such as Pindamonhangaba, may
continue on the next line between two syllables, never with one letter alone.
Below 320 CSS pixels a model has one line for its name and another for its two
numbers. The PDF has searchable text, page numbers, source and competence on
every page.

CSV files use UTF-8 with BOM, semicolon, CRLF and decimal comma, as Brazilian
spreadsheets expect. Quote every text. Prefix a text that a spreadsheet could
run as a formula with an apostrophe. Numbers stay numbers, including negative
ones. An empty cell always has a status column that explains it, except a
share whose denominator, in the same row, is zero. Every city lists every type
that any compared city reports.

## B-BR-MREP-09 · Complete package or nothing

Build in a new private directory beside the target, write the manifest last and
rename once. Refuse a target that already exists, that sits inside the edition
or that Git could track in any checkout. A failure or a signal stops the
browser, removes the partial directory and leaves inputs untouched. Printing
sends no packet and repeats the same bytes for the same edition and browser. Outputs carry no local path, session or secret.

## Use cases

**BUC-MREP-01 · Take a comparison to a meeting.** The reader has a comparison
open and asks for the report. They read the answer to the three questions on
the first page, check the base of each number, print the PDF and open the same
numbers in a spreadsheet.

**BUC-MREP-02 · Understand a gap.** One city lacks the month of the previous
year. The report still shows its fleet, leaves it out of the growth highlights
by name and marks the missing base in the table and in the CSV.

**BUC-MREP-03 · Refuse a damaged document.** Totals disagree or months are
mixed. No report is produced and the reader gets one reason in Portuguese.

**BUC-MREP-04 · Reproduce the public examples.** A developer runs one command
without network. The development adapter checks the version, competence,
sources and digest of the embedded edition, resolves each city by name and UF
and hands the library only the requested rows.
