# Vehicle profile review

B-BR-MARKET-07. Count each exact registration label at most once per
geography in the verified public top-ten rankings. Preserve variants and
do not infer a registration year, paint distribution or exact trim from
a count. Frequency here means appearances across geographic rankings.
The public snapshot does not enumerate the whole vehicle registry.

BUC-MARKET-07. The reviewer selects the next distinct models, partitions
the list across researchers, then checks each profile on light and dark
backgrounds. Review files remain separate from the published fleet data.

## Dispatch

Run from the repository root. Use a different, empty output directory
for a new review. Keep the list with the edition and never reassign an
in-progress item to a second researcher.

```sh
python3 -B tools/market-prep/release.py verify
python3 -B tools/market-prep/profile_queue.py review --workers carros motos catalogo \
  --limit 100 --powered-only --skip 'VW/GOL 1.0' 'FIAT/STRADA WORKING' \
  'I/M.BENZ313CDI SPRINTERM' 'HONDA/CG 160 FAN' 'HONDA/BIZ 125 ES'
python3 -B tools/market-prep/profile_queue.py review --check
```

Use the same worker names when resuming a list. The first batch excludes
trailer and semi-trailer registration prefixes and the five initial
concepts. Each worker receives its own CSV, writes one UTF-8 JSON record
to `registros/NNN.json` and one transparent PNG to `png/NNN.png`.
Record the assigned id, exact model, worker, source URLs, color, prompt
and review notes, including uncertainties. See the check command for
field names. Keep the per-item records alongside the assignment list to
resume after interruptions. Run the check again before review. It verifies
assignment, PNG headers and duplicate files. Inspect the rendered alpha,
framing and actual vehicle separately.

## Reference and art direction

- Search by manufacturer, model and variant. Prefer manufacturer pages,
  technical manuals and period photographs. Preserve links to the pages
  actually used. Distinguish a family match from exact trim confirmation.
  Keep uncertain matches in review.
- Use the recurring body color in relevant references. Exclude black
  bodywork for visibility on dark surfaces. Prefer the next supported
  color. Record a tie or an illustrative neutral choice when evidence is
  insufficient. Tires, seats, glass and trim can stay dark.
- Generate a single original stock vehicle in strict right-facing side
  elevation. Target a landscape 3:2 transparent frame, small clear margins
  around both ends, intact wheels, level ground line, clean studio
  highlights and no floor, caption, person, cast shadow or scenery.
- Inspect both backgrounds at display and full sizes. Check model and
  generation, wheelbase, mirrors, body style, direction and alpha. Flag
  questionable badges, details or silhouette for review before publication.
  Image approval is independent of data publication. Never request images
  from external sites in the visitor's browser.
