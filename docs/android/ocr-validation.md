# Fuel price OCR validation · January 2027

The [reader contract and device instructions](ocr-image.md) describe the
Android changes through `fa141f433`. The new rules check row order, wrapped
captions, historical documents, raised digits, dividers and illuminated
displays. Suggestions still require human confirmation. The app does not
publish a price based on recognition alone.

## Comparable results on saved recognition output

Run the same ordered text boxes through `FuelBoardOcr.associate` for each
view and `FuelBoardOcr.reconcile` once per image. This isolates text and
geometry rules. It excludes pixel checks, new crops, model calls and latency.
The comparison uses `f05b346d6` and the reader at `fa141f433`.

| Saved images | Correct pairs | Wrong suggestions | Fully correct images |
|---|---:|---:|---:|
| 155 field photos | 635 → 635 of 669 | 6 → 6 | 116 → 116 |
| 1,309 synthetic | 2,982 → 3,239 of 3,995 | 129 → 131 | 835 → 933 |
| All 1,464 | 3,617 → 3,874 of 4,664 | 135 → 137 | 951 → 1,049 |

Exact grade and amount in milli-BRL determine a match. Precision rose from
96.40% to 96.58% of suggested pairs. Recall rose from 77.55% to 83.06% of
expected pairs. The reader recovered 257 pairs and lost none. It added eight
incorrect suggestions and removed six. All changes came from synthetic
images. The eight additional errors came from four public roadside-blade
fixtures (005, 016, 075 and 083) with missing final digits. An earlier Android
check with pixel rereading on those four returned eight of eleven correct
pairs and zero incorrect suggestions. Recheck them on the shipping model.
A complete image must also retain required warnings and manual
amounts without extra unassigned values or a failed reading.

## End-to-end Android checks

Each row compares two versions on identical images within that row.
Sets overlap and deliberately include difficult cases. Keep timeouts in the
denominator. The emulator ran Android API 36 x86_64 offline with bundled
Latin ML Kit 16.0.1. The app uses Play Services 19.0.1. The cooperative
15-second deadline can expire during a native call. Host load varied.

| Revisions | Selection | Correct pairs | Wrong suggestions | Timeouts |
|---|---|---:|---:|---:|
| `36c718726` → `2adc459d1` | 36 field, 109 synthetic | 368 → 397 of 505 | 54 → 34 | 5 → 3 |
| `2adc459d1` → `d123da566` | 24 synthetic divider cases | 42 → 49 of 78 | 22 → 16 | 1 → 0 |
| `d123da566` → `fa141f433` | 36 field, 49 synthetic including 46 amber panels | 137 → 135 of 320 | 80 → 66 | 4 → 5 |

The last comparison recovered nine synthetic pairs and reduced synthetic
errors from 75 to 60. On real images, correct pairs fell from 113 to 102 of
153 as timeouts rose from two to five. Both readers returned the same results
on the 30 field photos they both finished, with 98 of 125 correct pairs and
five errors. The field set included 24 cases selected for previous mismatches.
Across all 77 images completed by both readers, the new version gained nine
pairs, lost none, removed 18 errors and added none. Median elapsed time
across all 85 rose from 10.373 to 11.229 seconds. The 95th percentile rose
from 14.184 to 15.101 seconds. Neither a field gain nor a speedup is established.

The [public evaluation runner](../../scripts/ocr-eval/README.md) includes
242 new synthetic fixtures. Further lab sets and private field material stay
outside the repository. The full catalog has not run on a single APK.
A dark segment can make one price look exactly like a different valid price.
In ten deliberately damaged images the intended amount on the damaged row
was wrong seven times and missing three times. Separate this test from
ordinary legibility. Preserve manual review and measure the shipping model
on a physical device before making claims about field accuracy or latency.
