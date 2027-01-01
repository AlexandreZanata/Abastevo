# Price OCR from real images

B-BR-PC02 / BUC-PC02: bounded local pixel recognition produces suggestions for
explicit human confirmation. Spatial proximity connects fuel labels and prices.
On tilted boards, compare price and label centres along a consistent
text angle. If angles are unavailable, infer the slope only from
multiple complete lines with matching word boxes and agreeing slopes.
The review separates regular, additive and Podium gasoline. Podium is the name
shown for the high-octane grade; the stored and wire value stays
`GASOLINE_PREMIUM_GRADE`. The Podium logo names that gasoline on its own or
beside the board's G icon, never on a row that says diesel. Other premium
brands need the word "gasolina". Bare diesel follows the existing S500 review
convention. A nearby S10 or S500 suffix can qualify a split diesel heading. A
conflicting price or unsupported specification requires manual choice.

B-BR-PC02-CONTEXT / BUC-PC02-CONTEXT. A price in a report of tax,
measurement, withdrawn offers or historical quotes is not a current offer.
When a reading clearly identifies such a document, a second crop without
its heading must not revive suggestions or manual amounts. When the first
full reading already identifies the document, keep that frame and its
warnings and skip further recognition passes. A withdrawn offer or a
line-specific notice alone cannot trigger that shortcut. Only a title
identifies the document. A top title opens its line, stands above the first price,
is about as large as the fuel names and has no amount or percentage of its
own. A two-line side title may identify a closed quote or tax breakdown
when it stands immediately left of the first of at least three stacked
fuel names. Both lines must match the explicit phrase and be comparable
in size to the names. A zero in the final letter of COTAÇÃO is allowed
only inside this phrase. A tax breakdown must also show repeated ICMS
captions and percentages at the fuel rows. A current price heading,
a separated caption or an amount in the title column vetoes the shortcut.
A sticker, a slogan, a small notice or a footer never removes the
prices of the board. When such text says that the amounts are no longer
valid, as in "sem vigência", keep them for manual choice in every reading.
"Preço anterior" beside an amount is about that amount only: it stays for
manual choice, and no reading can suggest it as the current price. Ordinary
volume lines on a pump receipt only exclude their own amounts. A tax or
points word excludes the next amount on its line when both have a similar
size, unless the amount has its own fuel name right above, right below or
before the word on the same row. It never removes a diesel grade, and a
raised last digit always follows its price. Keep the warning
for app-only prices and membership conditions, including split captions.
Seeing a condition alone cannot assign a fuel, a grade or a price.

B-BR-PC02-COLUMNS / BUC-PC02-COLUMNS. A horizontal sign can have a
single strip of adjacent prices and separate captions in each column.
Accept this reading only when the strip has consistent spacing, the
decimals have explicit separators and each price owns one unambiguous,
geometrically aligned caption. Check both caption directions. A line
which spans multiple cells must not override its individual word boxes.
Require an explicit, supported diesel grade in the column interpretation.
Reject inconsistent grades, duplicate fuels, uncertain amounts and
partial columns. A rejected strip leaves its amounts for manual choice.
When the board shows another price that the strip does not contain, such
as a display without its separator, the row reader decides. With names
above and below, use the side that is clearly closer in every column. A
grade or brand near the name, but outside its column or after a gap,
leaves the fuel open. Names read only under the prices need another
reading, because a lower row with unread prices looks the same. Do not use
color, fuel order or typical prices.

B-BR-PC02-ORDER / BUC-PC02-ORDER. Separate rows on the same board can
put the fuel name on either side of the price. A price before its name
requires an explicit decimal and a clearly aligned, separate fuel caption
on the same baseline, with support from another priced row. Match on
the measured slope. Do not borrow a name from the previous row, assign a
bare grade, cross a second offer or reuse a total or a quantity. A competing
product or price remains subject to the usual conflict and review rules.
Keep payment conditions and all visible fractional digits. A separate
TOTAL DA / COMPRA caption on two lines can follow its amount or precede
it. Exclude the aligned purchase total, even if the name above is nearer
than one of those two words. Only join an isolated ADITIVADA to GASOLINA
across a small extra line gap when the two words share a column and
describe the same price row. A single vertical panel edge next to the
qualifier is not a letter.

B-BR-PC02-WRAP / BUC-PC02-WRAP. A narrowly printed caption may wrap
between GÁS and NATURAL or between DIESEL S and its grade. Require both
parts, the same column edge and a separate price in that row. Never
complete a grade from a quantity, a partial number, an adjacent product
or a different row. Below tall prices in adjacent columns, a caption
directly under one display prevents the previous column from claiming
that price even if the first amount is unreadable. A bare diesel caption next to an amount on its left
does not supply the grade or turn that price into a second offer for the
row above.

B-BR-PC02-THOUSANDTHS / BUC-PC02-THOUSANDTHS. A small raised
final digit can disappear from the text returned by the recognizer.
On a repeated raised-digit layout, normalize the original glyphs in a
single bounded detail view. Accept a completion only for the same fuel
and the same explicitly read two-decimal prefix. Discard duplicate
shortened readings of that pair. Keep competing full amounts, conditions
and ambiguous products under the existing review rules. The extra view
counts against the four-view limit. Repeated raised ink can also be
supported by two distinctly aligned captions on opposite sides of their
respective prices. A degree-like mark cannot supply the digit. If the
detail read fails to confirm a visibly incomplete prefix, withhold it
even when the caption was already legible. Preserve an explicitly read
third zero, as well as unrelated offers.

B-BR-PC02-REPEATED-GLYPH / BUC-PC02-REPEATED-GLYPH. On a repeated
raised-digit layout, a small 6 may look like a 5 to the recognizer.
Use only the large, separately segmented digits of the same price as
shape references. A strong, unambiguous match to a 6 in the prefix
may request verification of an apparent final 5. A normalized reread
must independently confirm the separator, prefix, final 6 and fuel.
Keep this as one observation. Never replace a third zero, an unrelated
digit, a competing offer or a different fuel. Retain payment warnings.

In a horizontal price strip, adjacent text lines can both contain the
same middle price. Use near-coincident, identically read element boxes
only once. Discard an enclosing line only when all its words match the
elements. Keep contradictory numbers, extra captions and footnotes.
Aligned, elevated numerals can sit almost entirely above the baseline
digits when the same geometry repeats across the strip. A wide row of
three or more separated prices may use the median angle only if every
baseline agrees with it. Two distant boxes alone are insufficient.

B-BR-PC02-CROPPED-FRACTIONS / BUC-PC02-CROPPED-FRACTIONS. A detail
view can clip the small third digit on several rows at once. Disregard
those shorter votes only when at least three complete views have the
same unambiguous fuel set, at least three distinct prices and one
unchanged anchor row. Two rows must shorten together in a later view.
At least one of those longer prices must be confirmed in another view.
The overview must show all thousandths on the affected rows, with no
other variation than truncation. Preserve any explicit third zero,
payment distinction, competing price or uncertainty. Count only the
full prices actually seen. A lone differing row is not this pattern.
When three views meet these requirements and the complete overview
survives reconciliation without a conflict, omit the fourth generic
crop. Other unresolved prices still require the existing retries.

B-BR-PC02-CURRENCY-STACK / BUC-PC02-CURRENCY-STACK. On a vertical board
the currency marker can shift the printed digits across rows. In a
column of at least three labelled amounts, validate the price elements
against their enclosing currency lines and inspect the pixels above
the cents. The small glyph may sit entirely outside the price box.
Measure alignment from the large digits and require the raised layout
on at least three prices before accepting the wider spacing. A detached
OCR digit must match the actual small glyph box and the strip read.
Never remove a currency line with any extra words or conflicting
amounts. Do not use a footnote, label, currency symbol or isolated
number as the final digit. Keep genuine two-decimal prices unchanged.

B-BR-PC02-CURRENCY-EDGES / BUC-PC02-CURRENCY-EDGES. In the same
three-row layout, a currency box may touch the leading edge of a price.
Allow only the separately recognized currency symbol from a matching
line. Keep any other touching text. Ignore small divider fragments
clipped at the edge of the crop above the price. A raised numeral can
sit just above the tops of the large digits. A quote alone supplies
no value. When two plain prices agree in layout, a third matching ink
pattern can support the layout even when its text ends in an asterisk.
Keep the additional numeral-shape check for changing that marked price.
A quote can nominate a glyph only in a verified vertical column.
If a horizontal line contains such a mark, preserve it for review and
never drop it as a duplicate of plain price boxes.

B-BR-PC02-STACK-DETAIL / BUC-PC02-STACK-DETAIL. Check row captions
along their measured angle. A small elevated digit can tilt its text box
or leave part of the cents outside it. Measure the large digits themselves
and avoid adjacent dividers. Accept an exact RS echo only alongside an
independent R$ line in the same column. Without a currency line, require
at least two full prices with the same raised layout before inspecting a
quote. A printed asterisk remains a note. An apparent asterisk may also
nominate a closed four if the pixels show a stem, enclosed space and a
crossbar extending beyond the stem. Require the normalized read of that
same price to confirm the four, separator and entire prefix.

On a column with at least three distinct prices, include complete raised
amounts in the same strip. A full reading must repeat its last digit.
Stop before further generic retries only if the strip independently reads
every price, both overview and crop agree on each fuel and prefix, and
the only difference is a missing last digit. Count this as one observation.
Keep competing amounts, explicit zeros, partial boards, payment conditions
and uncertain labels on the ordinary review path.

B-BR-PC02-COLUMN-RULES / BUC-PC02-COLUMN-RULES. A slanted divider
can touch just one side of the crop, above or below the price. Ignore only
long, thin strokes clipped at the margin, never an interior stroke or a
currency sign. In a currency column the OCR box can tilt in the opposite
direction to the main digits. Use their measured baselines to check the
rows against each other. A trailing question mark may nominate the same
pixel check only in such a column. It cannot supply a numeric value.
Keep the three-row layout, full separator and identical prefix checks.
Use the original decimal precision when there is no raised numeral.

B-BR-PC02-COMPACT / BUC-PC02-COMPACT. On a narrow sign the initial
recognizer may omit every separator and every raised last digit. With
no frame and no assigned price, retry only a repeated vertical stack
of narrow three-digit boxes with separate right-hand fuel captions.
Require a visible separator and raised glyph on every row. One normalized
strip must reproduce each observed digit and read the decimal separator
and thousandth independently. Withhold unverified rows. Never turn a
currency sign into a diesel specification.

B-BR-PC02-REVIEW / BUC-PC02-REVIEW. A board titled PRECOS EM REVISAO
does not offer confirmed prices. A review notice in a footer, or for an
unrelated subject, must not suppress valid rows.

B-BR-PC02-GRADE / BUC-PC02-GRADE. On closely spaced rows, a separate
S10 or S500 element already enclosed in its matching diesel caption below
a gasoline row belongs to that diesel caption. Do not borrow the element
to qualify gasoline. If the enclosing caption is absent, mismatched or
overlapping the gasoline line, keep the existing ambiguity checks.

B-BR-PC02-ETHANOL / BUC-PC02-ETHANOL. Withhold the ethanol suggestion
when a stacked ETANOL / COMUM caption is followed by an aligned, isolated
ADITIVADO beside a distinct unassigned price. Keep both amounts for
manual choice. Never identify a product from that qualifier alone.

The five-slot manual review limit must never hide a contradiction
from reconciliation. Apply the limit after checking for conflicts.
When a single reading overflows, retain the competing pair ahead of
unrelated values and order other candidates by their location. A price
without its last digit comes after every other candidate when the complete
price is in the list.

Across readings, an overflowing review list prioritizes prices in
explicit conflicts, then repeated observations, then values with a
fuel caption. Use numeric order only to stabilize equal ranks in the
manual list. No rank resolves a suggestion or changes any amount.

B-BR-PC02-REREAD / BUC-PC02-REREAD. Before processing a new crop or reverting
to the original, invalidate previous automatic rows, unassigned prices and
the previous confirmation, including saved suggestions. If the reader fails,
times out or the draft is restored mid-read, retain edits, removals and payment
warnings. Only the current successful reading may add automatic prices. Require
fresh confirmation for a conditional price after processing ends. Begin
this transition before loading the original file. A missing file, an I/O
error or a stale review URI cannot provide a new price or attachment.

Misspelled fuel words ("Gcsoling", "podiuri") are restored before any geometry
is read, against a closed vocabulary of board words. The accepted distance is
calibrated on real readings so that ordinary words stay as they are. A
partial brand prefix such as "PODI" or the ordinary word "podia" must
never assign a high-octane grade. A fuzzy logo needs a nearby gasoline
icon on the same line or an explicit gasoline caption. A complete brand
remains recognizable on its own. A damaged logo is still the name of its
own row: its price stays manual, never goes to the neighbouring fuel, and
a reading that missed the logo cannot settle that price. A reading that
gives the logo another price can. "Aditivado"
agrees with etanol and diesel, so on its own it never becomes gasoline.

B-BR-PC02-LABEL / BUC-PC02-LABEL. Preserve the price when a board font
splits the fuel into letters or fragments. Reassemble only a complete known
name, within a line or across adjacent unambiguous boxes on the same
baseline. For a tilted word, the reported angles must agree. A digit or
stroke resembling a letter may stand for that letter inside a complete
word. Never rewrite amounts, join across a price, infer a fuel from an
isolated letter, use price order or guess the grade from a truncated diesel
specification. Conflicting fuel families stay manual. Keep the existing
confirmation and payment rules.

Complete spaced words include grade, brand and CNG names. Keep the same
requirements for a brand to identify a product. Spacing in payment and
promotion terms must retain the warning, and a label such as "T O T A L"
must still exclude its amount. Never infer a product from a partial word.

B-BR-PC02-WARNING / BUC-PC02-WARNING. A full-length payment or
promotion word of at least eight letters with one alphabetic substitution
still triggers the review warning. This tolerance cannot supply a product,
edit a value or filter an amount. Do not approximate short codes, numbers,
partial words or substrings. An alert in any reading survives reconciliation.

B-BR-PC02-ELEMENTS / BUC-PC02-ELEMENTS. A price line duplicated by
matching word and digit boxes contributes only one heading. A separate
grade can overlap a bold diesel label slightly on the same baseline.
Accept digits beside an attached D only when a distinct DIESEL COMUM
caption below the icon confirms the row. Veto competing digits, an
unrelated number, an uncertain grade or a payment condition. When an
entire gasoline line includes an explicit additive or premium grade and
a decimal price, match it against its own word boxes. Preserve all digits
and never combine elements across rows. Check the price element for a
raised thousandth before merging it into a caption.

B-BR-PC02-CAPTION / BUC-PC02-CAPTION. For paired gasoline and additive
words in a small caption, require the full length and recognizable parts
of both names. A logo alone cannot establish a product. A weak fragment
inside unrelated small print must not outrank a complete heading. Keep
competing fuel names, incomplete captions and conflicting prices manual.

B-BR-PC02-RETRY / BUC-PC02-RETRY. When two rows agree, let a repeated
vertical stroke between price digits or a partially recovered set of
unassigned prices select wider grayscale lettering and a higher-contrast
crop. A vertical stroke never supplies a decimal separator. Keep the same
four views, image bounds, conflict rules, payment warnings and confirmation.
Agreement on S10 cannot close a board when both views also show an
explicit common diesel caption with no assigned price. Use the remaining
view budget without inferring a second grade from the first amount.

If the generic reading disagrees on an uncertain display, require two
further matching readings for that fuel. The two confirmed displays do
not validate other prices on the same panel.

B-BR-PC02-MARK / BUC-PC02-MARK. If one lamp bank contains two possible
decimal marks, three other fully decoded rows may establish the decimal
column. A single unclipped mark must align with that column, with the
other clearly outside it. Keep vertical pairs of dots, conflicting
alignments and multiple missing rows unresolved. Never transfer a price,
a digit or a fuel grade between rows.

B-BR-PC02-LAMPS / BUC-PC02-LAMPS. In a column with at least three
independently verified displays, one more fully visible display may be
checked against both lit and dark segments. The same amount must have
an outright majority in the lit reading, a perfect fit to all 21 segments
and at least 74% support after giving dark segments equal weight. Preserve
the existing fit, boundary, amount and competing-offer checks. Do not use
this tie-breaker on cropped rows or to resolve a doubtful decimal mark.

Two well-formed lamp readings in a larger, partly unreadable LED stack
can replace the first pass only if an independent crop confirms both
fuel and price pairs. Keep uncertain rows under review. Reject overlapping
panels, extra decimals, sold-out digits, ambiguous labels and unexplained
plausible prices. Never count generic OCR of the same lamps as a second
vote in that first view. Revisit uncertain displays with an inverted grayscale
crop and wider lettering. When the crop loses a grade next to a common
diesel caption, try wider color text and inverted grayscale. When the
first two readings agree on the common caption but cannot separate two
diesel offers, try the minimum RGB channel before widening the text or
switching channels. This increases
contrast between white lettering and a saturated background. Color
selects no product or amount.

B-BR-PC02-DETACHED / BUC-PC02-DETACHED. Read a separate full diesel grade
above an additive caption with the same digit and letter substitutions as a
grade on the fuel line. Preserve the trailing S when the recognizer joins
it to DIESEL. Its digits must be adjacent. A truncated, longer or
unsupported grade stays manual. When two views show a distinct explicit
DIESEL COMUM or DIESEL S500 price alongside another bare diesel price,
require a separate S10 reading that accounts for exactly the latter. A
different price, a condition, a conflicting grade or a shared amount
blocks this recovery. When S10 itself cannot be confirmed, all four
readings must agree on both amounts and identify the same explicit common
price. Only the common price can be offered. Keep the other value manual.

If the first channel retry still cannot separate those same two
diesel offers, use the red channel for the last view. A reading showing
both the S10 price and the matching common price together corroborates
the common caption only if that price is not attached to a bare heading.
A price swap or disagreement must still block the recovery.

A lone bare "Diesel" reading can lose its suffix. If two or more other
readings identify S10 at exactly the same amount, keep the explicit grade.
Never apply this exception to an explicit S500 or common label, two bare
readings without independent grade evidence, or two fuel rows visible
together. For two bare readings the sole exception requires both to show
another explicit S500 heading with a zero display and both remaining
readings to agree on S10 at exactly that amount. Separate letters and digits of
an S10 or S500 specification must be adjacent on the same line. This
includes a split inside the digits ("S50" beside "0"). A longer or
truncated specification cannot supply a known grade. Thin, non-breaking
and zero-width spaces inside a grade must not change the product. A single
price under conflicting names remains unassigned even when the recognizer
also returns the individual words of the line.

B-BR-PC02-COLUMNS / BUC-PC02-COLUMNS. A centered heading directly over a
price takes precedence over a distant neighboring heading only when both
headings share the same sloping line. An angle alone cannot identify a row.
Keep a price under its own row icon apart from the previous fuel even if
the rest of the caption is illegible. When a premium caption and its last
word have the same top edge, keep the full caption if it contains the word
box and names the fuel. A detached qualifier alone cannot supply a product.
A damaged gasoline heading can use its brand and common qualifier as
supporting evidence. A damaged diesel
grade never supplies the preceding row's price. Read a three-digit price
joined to a diesel specification only when the line, the Diesel word box
and the full grade-plus-digits box agree on content and position.

B-BR-PC02-BOUNDED / BUC-PC02-BOUNDED. A fully numeric S-10 or S-500
may retain its hyphen when the diesel caption, name and grade-plus-three-digit
boxes agree. A trailing digit or telephone context cannot supply the price.
Keep an isolated E next to a dashed number unassigned.

After removing jointly clipped prefixes, when four views split evenly on a fuel,
the only exception to withholding both
is a repeated plausible one-digit-unit cents reading paired with its exact
out-of-bounds leading-one duplicate. Require two actual observations of
each, with no competing amount, uncertain heading or payment hint. Never
edit digits or accept a single observation under this rule.

B-BR-PC02-SMALL-GRADE / BUC-PC02-SMALL-GRADE. A small 510 directly
under DIESEL, with a separate large decimal price beside both words,
could be a misread specification. Use neither the digits as a second
price nor the caption as proof of S10 or S500. Preserve the real amount
for review and require independent grade evidence to resolve conflicts.

B-BR-PC02-BRAND-CAPTION / BUC-PC02-BRAND-CAPTION. A full gasoline
caption printed across the top edge of the DT Clean logo identifies
additive gasoline. Require a single complete logo and a smaller
gasoline caption on the same row. Do not classify the brand, a
standalone icon or the word Original alone. Other nearby product
or grade captions veto the qualification.

B-BR-PC02-DIGIT-RETRY / BUC-PC02-DIGIT-RETRY. If two partial views
agree on three or more pairs but repeat a malformed display in the same
price column, use the remaining two views to re-read the pixels. Only
a matching fuel caption and aligned displays can trigger this retry.
Never substitute a decimal point for a digit or turn a letter into a number.

B-BR-PC02-CHANNELS / BUC-PC02-CHANNELS. If the overview and crop
agree on at least one pair and the same products but disagree on
one amount, try a single color channel and an inverted, widened view
only if the crop lost a plausible price to an implausible one or the
readings disagree over a possible third decimal. When the crop already
corrected an implausible amount, preserve the standard retry path.
For a detached icon and dashed number, use stronger luminance contrast
only if the two views disagree on the set of labels and leave an amount
unassigned. Neither path supplies a price or label. Keep all four
readings, all warnings and the same vote and ambiguity checks.

A repeated letter in place of the units digit can also request two
channels when three aligned prices agree. Retain a warning from either
view. If no board can be framed even after camera detail, only try an
enlarged overview when both empty results show the same broken display
beside multiple fuel captions. Never relax amount validation.

B-BR-PC02-AMBER / BUC-PC02-AMBER. Some vertical amber panels use
a small raised fourth digit. In a stack of at least three fully named
products, check matching lamp banks against the original text and the
existing product association. Only the same unit and cents may qualify.
Require a separate low decimal mark, aligned large digits, a distinct
raised glyph and consistent evidence from other displays. Never replace
an explicitly printed third decimal, resolve a conflict, introduce a fuel
or switch a grade. Keep payment warnings and require human confirmation.

A failed segment can turn one valid digit into another. If the missing
thousandth could result from a single dark segment in another digit,
leave the observed full amount for manual selection. Otherwise the
verified full price can supply one observation, regardless of how many
generic crops lost its final digit. A failed shape check leaves ordinary
recognition unchanged. This check cannot diagnose an already broken
display from one photograph.

B-BR-PC02-SEGMENTS / BUC-PC02-SEGMENTS. A regular stack of three or
more named rows can use its illuminated displays directly. Require aligned
decimal marks, three complete seven-segment digits per accepted amount,
consistent geometry, and clear agreement among competing fits. Exclude
additional digits and ambiguous shapes. Never infer a value from row order,
price history or neighboring prices. Read only small regions of the bounded
upright image after a cheap layout check.

In this layout the display supplies the digits and the text reader supplies
the headings. Only replace numeric fragments inside the same display.
Require at least three verified amounts and a one-to-one match to named
products. An unreadable display stays manual. Keep all other text, payment
warnings and conflicting offers. An explicit zero or a price with a third
decimal must not be overwritten, even for a tiny raised last digit. If the panel cannot be verified, fall
back to ordinary recognition. A verified panel is a single observation,
never four copies of the same evidence.

B-BR-PC02-CONTEXT / BUC-PC02-CONTEXT. If a crop leaves another complete
fuel name outside the frame along the same column, use the final retry to
look at the complete photo at compact scale. Keep the existing retry limit.
Ignore isolated icons and unrelated advertising in a different column.

B-BR-PC02-GLARE / BUC-PC02-GLARE. On small photos with a clipped fuel
column, look for at least three aligned light price cards next to the names.
Normalize local contrast only inside a card with three distinguishable cells.
Never fill a missing stroke, generate a digit or enhance a low-contrast cell
from another one. Keep the original whenever the geometry is uncertain or
the working image exceeds one megapixel. The recognizer still reads the
entire photo at compact scale in the same last attempt.

When the initial reading withholds every row because of conflicting labels,
try a larger, contrast-normalized crop before comparing the values. On a
small board where the crop resolves some conflicts but the same price still
has no name, spend the two remaining readings on a larger view and a wider
rendering of compressed lettering. If a tilted crop failed to resolve
any row, round the tilt to a tenth of a degree before the last retry so
small differences in the reported slope use the same sampling grid.
Stretch the middle tones after resampling the straightened region. These
alternatives share the existing limit of four readings and the 2048-pixel
bound. Never suggest a price without a matching fuel heading.

When two readings agree on the named rows but repeatedly leave the same
plausible amount without a fuel, use the remaining bounded views. A single
stray number or an amount already assigned does not request extra work.
When the third view still shows this amount, the default last crop favors
the much smaller fuel lettering unless an earlier crop cut off a heading. Keep the same image bounds and never take more than
four board readings.

B-BR-PC02-ICONS / BUC-PC02-ICONS. A board with a column of E, G and D
symbols and a matching column of distinct amounts may identify one ethanol
row. Require all three symbols, a single E and one aligned price per
symbol. A zero display can mark a sold-out neighboring row, but can never
supply a price. A competing label, overlapping rows or a second price makes
the pattern inconclusive. G and D never specify a grade on their own.

Board parsing preserves two or three decimal places, including a separated
decimal mark and a per-litre suffix. A raised third digit survives as a
superscript or as a single smaller digit immediately beside the cents and
aligned to the top. A detached number, a percentage or a fraction repeated
as a child of the full price cannot supply an extra price. Three digits
without a separator need a nearby fuel name.

The [live viewfinder](ocr-live-framing.md) and still photo use the same
board detector. A complete line with a fuel and a plausible amount can
locate a board on its own. An unlabelled amount returned twice by the
recognizer cannot. When straightening the photo, the output rectangle
includes the rotated corners and the scale fits the full rectangle into
the 2048-pixel budget.

Before framing or restoring split digits,
exclude numbers identified as contact details, dates, pump totals, volumes,
percentages or discounts by their own text, their enclosing line or an
adjacent label. A payment or membership hint anywhere in the readings
requires explicit confirmation of the standard price. No reading chooses
the cheapest offer or starts a submission.

Use `BoardDecisionTest` for exact amounts, payment warnings and negative
controls at the token level. Run `BoardDecisionDeviceTest` on an emulator
with the Play Services model installed for generated plain, rotated,
low-light, glare and non-price scenes. Its instrumentation status reports
correct fuels, spurious rows, spurious unassigned amounts and elapsed
recognition time per scene. It excludes JPEG generation and model setup.

Run `FuelLabelTypefaceDeviceTest` on an Android device with the Latin
recognition model available. The test draws six system typefaces at
four letter spacings and reads five rows per scene. All 120 pairs must
match the expected grade and price in thousandths of a real.
Unexpected prices and products fail the test. The test uses no private
fixtures. Like the other model-dependent tests, it runs separately
from the offline CI emulator, which has no Play Services model.

```sh
./gradlew :data:connectedDebugAndroidTest \
  -Pandroid.testInstrumentationRunnerArguments.class=com.anpfuel.data.ocr.FuelLabelTypefaceDeviceTest
```

B-BR-PC02-REGRESSION / BUC-PC02-REGRESSION. Run
`python3 scripts/score-ocr.py MANIFEST CANDIDATE --baseline PREVIOUS --output PRIVATE_REPORT`
on matching private device exports. Both runs must identify every input by
its manifest digest. The comparison fails if any image loses a correct
product and price pair or an existing payment warning, or gains an unlisted
pair. A gain on one photo cannot offset a loss on another. Set
`--minimum-exact` and `--maximum-wrong` for aggregate thresholds. Keep the
manifest, exports and reports outside version control.

`FuelBoardLabelTest` is the deterministic regression suite for word
fragments, letter spacing, tilted boxes, conflicting headings and
payment warnings. The companion `FuelBoardTypographyMatrixTest` varies
angle, size, spacing and price independently. Both run in the ordinary
domain tests without a device.

Dependency review (2026-10-07): final Latin recognizer is the on-device
Play-Services `com.google.android.gms:play-services-mlkit-text-recognition:19.0.1`.
Initial comparison used bundled `com.google.mlkit:text-recognition:16.0.1`
for immediate offline recognition including first use. The prior comment incorrectly described this
artifact as unbundled and Apache-2.0. The SDK and models are governed by the
[ML Kit terms](https://developers.google.com/ml-kit/terms), incorporating Google
API terms. Apache-2.0 refers to their sample code, not the proprietary SDK.
[Official integration guide](https://developers.google.com/ml-kit/vision/text-recognition/v2/android).
No new capture permissions, no server recognition. SDK usage/performance metrics
may contact Google; input images and recognition output are processed on-device.
This disclosure must appear in app privacy text. Transitives are resolved from
Google Maven; no dynamic versions. Release size must remain below 15 MB.

Decoder probes headers first, rejects >32 MiB encoded input and >100MP bounds,
samples to bounded dimensions and normalizes JPEG EXIF orientation, then releases
native bitmap/recognizer resources. Work runs off the UI thread; cancellation
suppresses publication of stale analysis. Private device corpus is loaded only
at runtime by instrumentation; no real photos enter Git or APK assets.

Native adapter benchmark is complete; production review integration and statistical acceptance continue in PC03/PC06.

Initial genuine POCO run (2026-10-07), model 2311DRK48G / API 36:
12 private images recognized, synthetic pixel/invalid-input instrumentation
passed (2 tests). Cold first image 404ms, remaining 163–282ms. Baseline association
is NOT_ACCEPTED: 13/40 supported rows matched, three false suggestions (two variants and one LED digit).
Raw text/geometry and results stay in ignored `combustiveis/teste_ocr/device/`.
Android refused installation until the owner enabled USB installation; no app
user data was erased. ExifInterface 1.3.7 (AndroidX, Apache-2.0) normalizes rotations.

Model choice revised after measurement: bundled native libraries alone compress
to 16.16 MiB across required Android ABIs, exceeding the entire 15 MB release
budget before app/model assets. Production now uses pinned
`com.google.android.gms:play-services-mlkit-text-recognition:19.0.1` and
`play-services-base:18.11.0` per the
[official module-install guide](https://developers.google.com/android/guides/module-install-apis).
The API checks availability before recognizing; a missing model requests a
model-only download and returns a stable pending outcome for retry/manual entry.
Photos are never sent with that request. Offline first use without an installed
model cannot recognize and must not pretend otherwise. Once installed, pixels
remain local. The private harness waits at most 45 seconds for model readiness.

Measured model comparison: bundled release APK 46,454,168 bytes; final chosen
Play-Services release APK 4,048,037 bytes, below 15 MB. The size build passed
release compilation/R8/vital lint. Subsequent pure association corrections are
covered by the final native debug run; their next release build is part of PC03.

**B-BR-PC02-INIT-01.** Starting the application does not initialize ML Kit. The first
photo, receipt, model preparation or live board request initializes the SDK on a worker
thread with the application context, before creating a recognizer. The SDK is shared
within the process. Each request or camera session owns and closes its own recognizer.
Keep ML Kit component discovery in both the application and the standalone data tests.

**BUC-PC02-INIT-01.** A photo and live preview can start together. Neither client may be
constructed before initialization completes. Closing the camera while initialization
runs must not block the UI or leak its recognizer. If initialization fails, do not
start recognition or claim model readiness. Existing retry and manual entry remain available.

Selected regression validation: 34 unit tests passed across spatial association,
portable money/parser and fuel-wire mapping; native private-corpus and synthetic
pixel/corrupt tests passed on POCO. Mobile static/import/no-background-tracking
checks, `git diff --check` and tracked secret scan passed. No real photographs,
raw OCR or coordinates enter Git. Native raw diagnostics and per-image scores
stay private in ignored device artifacts.

Limits: a twelve-image challenge smoke is not statistical accuracy acceptance.
Generic diesel, true premium, absent labels, worn digits and conditional prices
require explicit manual review/crop. One LED digit remains wrong in the smoke;
no automatic submission is permitted. Training collection is not involved.

A verified-TLS staging probe from this host failed because the network presents
a Fortinet-issued certificate outside the local CA trust. TLS was not disabled;
this is an integration limitation, not proof of a backend outage or deployment.

Final genuine POCO run: 12/12 images processed, 21/40 supported exact rows,
19 misses and one incorrect LED digit on the explicitly conditional board.
Precision 21/22 (95.45%), recall 21/40 (52.5%); p50 331.5ms, p95/cold 769ms.
All other offered rows matched the manual smoke labels. This challenge corpus
makes crop, omission and human correction essential; no broad accuracy claim.


## Reproducible synthetic boards

B-BR-PC02-CORPUS / BUC-PC02-CORPUS. Evaluate name, grade and exact amount
together on generated Android JPEGs. Fix cases before recognition and
preserve every result, including misses, spurious suggestions, negative
controls and missed payment hints. Keep generated results separate from
real photos. Neither dataset authorizes automatic submission.

The test-only generator and its versioned catalog specify each case before
drawing. Case IDs select 20 font/layout combinations, five rows in all
120 orders per combination, varied price strings, illumination, tilt and
JPEG quality. Another 240 controls have prices without fuel offers.
The catalog digest is stable. Font rasterization and JPEG bytes can vary
between Android builds, so record the actual pixel input digest separately.

The [v1 catalog](../../scripts/ocr-boards-v1.tsv) has no header. Each UTF-8
line contains the numeric ID, level, font and layout, width, height, JPEG
quality, payment hint and five tab-separated cells. Each cell encodes
`product:caption:milli-BRL`. A dash denotes an absent hint or a non-offer.
Check the SHA-256 over all LF-terminated lines in ID order. Changing the
labels or case generator requires a new catalog revision.

Run on a disposable test device with the Latin model installed. Install the
data module's debug test APK and invoke the runner directly to retain its
output between extraction and teardown. Select one device with
`ANDROID_SERIAL`. The following example collects 22 non-overlapping shards
in a new local directory. Commands assume Bash.

```bash
set -euo pipefail
./gradlew :data:assembleDebugAndroidTest
adb install -r -t data/build/outputs/apk/androidTest/debug/data-debug-androidTest.apk
results=$(mktemp -d)
pkg=com.anpfuel.data.test
for ((start=0; start<2640; start+=120)); do
    adb shell am instrument -w -r \
        -e class com.anpfuel.data.local.ocr.SyntheticBoardCorpusDeviceTest \
        -e measureBoards true -e firstBoard "$start" -e endBoard "$((start+120))" \
        "$pkg/androidx.test.runner.AndroidJUnitRunner" > "$results/$start.log"
    grep -q '^INSTRUMENTATION_STATUS_CODE: 0' "$results/$start.log"
    grep -q '^INSTRUMENTATION_CODE: -1' "$results/$start.log"
    adb exec-out run-as "$pkg" cat files/synthetic-board-results.jsonl > "$results/$start.jsonl"
done
python3 scripts/score-synthetic-boards.py "$results"/*.jsonl \
    --minimum-exact 11760 --maximum-wrong 120 --maximum-missed-warnings 8
```

The scorer requires all 2,640 unique IDs and JPEG hashes. This validation
target requires 98% of 12,000 expected pairs, at most 120 unlisted pairs,
at least 392 of 400 payment hints, and zero suggestions on negative images.
`clean` counts exact row sets with the expected payment flag. Report
`unresolved`, extra warnings and durations above the 15-second UI budget
separately. These are engine measurements. Verify production model loading,
camera capture and the confirmation flow on the intended devices before
relying on the measurements for release.

## Price boards with mixed reading order

The Android adapter keeps the original image and the normal colour and
grade retries. It can spend one of the four views on a strip of at most
six small, isolated crops. These crops are transient and stay on device.
An unavailable optional reading leaves the earlier results intact.
Cancellation still propagates.

- For a horizontal display, require a consistent price pitch and a separate
  fuel name per cell. A wrapped grade belongs to the caption in that cell.
  A partial strip may fill gaps in the row result. Conflicting line and
  element prices or a competing side label prevent automatic completion.
- For a repeated raised last digit, align the original ink and require a
  reread of the separator, prefix and final digit. A fully read third
  zero remains a vote for the original value. A separated final digit
  needs the box of the isolated last glyph.
- For otherwise unreadable dot displays, require a price heading, separate
  captions, repeated rows and a visible decimal mark. Join nearby lit
  points, read the normalized digits and check the geometry and number
  of digits. A volume or tax report must not contribute a price.
- The title of a report with earlier prices, unavailable offers,
  measurements or taxes invalidates a whole image, including crops that
  lost the title. The same words on a sticker or footer do not.
  Preserve warnings such as a members-only or app-only offer.

The parser never reads a fixture name, expected value, brand price list
or station history. A suggested pair still requires user review.

## Evaluating the public synthetic boards

The [rendered corpus](../../scripts/ocr-eval/README.md) and
[synthetic scenes](../../scripts/ocr-scenes/README.md) are evaluation-only
fixtures. Freeze the candidate before using `held-out` or `challenge`.
Measure each separately from the private regression set and from the older
2,640 Android cases. The three public sets contain 864, 432 and 13 images.
The integrity check reads all 1,309 files and rejects missing or duplicate
inputs. It does not run inference.

The development and held-out sets share the wording of their negative
boards and payment notices. Only the layouts differ. Their results for
non-offers and warnings measure layout, not how well the reader recognizes
notices with other words.

With Python 3.10+, a disposable Android emulator selected by
`ANDROID_SERIAL`, and the Latin text model available, run from the root:

```bash
set -euo pipefail
python3 -B -m unittest scripts.tests.test_public_ocr_corpus scripts.tests.test_score_ocr
./gradlew :data:assembleDebugAndroidTest
adb install -r -t data/build/outputs/apk/androidTest/debug/data-debug-androidTest.apk
results=$(mktemp -d)
python3 scripts/ocr-eval/device.py development "$results/development"
python3 scripts/ocr-eval/device.py held-out "$results/held-out"
python3 scripts/ocr-eval/device.py challenge "$results/challenge"
```

The runner transfers only numbered JPEGs, in batches of up to 54, to a
fresh directory owned by the test package. It checks SHA-256 on the host
and in the emulator, strips token diagnostics before saving predictions,
and removes each staged batch. Reports include misses, incorrect pairs,
non-offers, missing condition warnings, recognition failures and latency.
A wrong price or product counts as both a miss and a false suggestion.
A successful process alone does not establish an accuracy target.
Use the same device and model revision when comparing versions.

## Repeated seven-segment price displays

B-BR-PC02-DISPLAY / BUC-PC02-DISPLAY. A posted price board with a separate
illuminated display beside or above each named fuel can be read from the
lit segments. Require an explicit price or refuelling heading, at least three
aligned displays, a visible decimal mark per price, two or three fractional
digits and a complete, unambiguous caption for each display. A printed
condition still needs a warning. Keep withdrawn prices, competing offers,
taxes, totals and volumes out of this shortcut. A missing lamp, clipped
digit, stray separator, extra digit or unsure association must never be
filled in from expected prices or fuel order. Keep the ordinary reader
available when the panel cannot be verified. A malformed numeric token
with a letter in a digit position can be discarded only inside a verified
display, never to derive a digit. The shape of the lit segments alone
provides the digits. All suggestions require review.

## Supplemental evaluation

Keep each set separate from the 1,309 earlier synthetic images and from
real photos. Compare the same inputs on the same device with the same model.
The [stress fixtures](../../scripts/ocr-eval/stress/README.md) include
two development and two reserved layouts. Freeze the candidate before using
the reserved split. The [extended scenes](../../scripts/ocr-scenes/extended/manifest.json)
also include PNG inputs. The [fractional-price controls](../../scripts/ocr-eval/fractions/README.md)
pair raised digits with ordinary decimal and non-offer examples. Use the
same frozen reader for the first exposure and report later tuning separately.
The [independent check](../../scripts/ocr-eval/fraction-check/README.md) changes
the prices and product order. Keep the [currency scenes](../../scripts/ocr-scenes/currency/manifest.json)
separate to distinguish handwritten, LED and printed digits.
The device receives only the numbered image bytes.

After installing the test APK as above, select the disposable emulator and
run the following commands from the repository root.

```sh
results=$(mktemp -d)
python3 scripts/ocr-eval/device.py stress-development "$results/development"
python3 scripts/ocr-eval/device.py stress-held-out "$results/held-out"
python3 scripts/ocr-eval/device.py extended "$results/extended"
python3 scripts/ocr-eval/device.py reserve "$results/reserve"
python3 scripts/ocr-eval/device.py price-order "$results/price-order"
python3 scripts/ocr-eval/device.py fractions "$results/fractions"
python3 scripts/ocr-eval/device.py fraction-check "$results/fraction-check"
python3 scripts/ocr-eval/device.py currency "$results/currency"
```

See the [January validation results and limits](ocr-validation.md) for the
paired Android runs and the separate saved-text comparison.
