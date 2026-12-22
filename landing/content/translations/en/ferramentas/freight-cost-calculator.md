---
title: "Freight calculator for Brazil: ANTT rate and tolls"
headline: "Freight calculator"
description: "Calculate ANTT's minimum freight rate between two cities in Brazil, with tolls per axle, empty return, high performance and diesel cost, and print it."
summary: "ANTT's minimum rate plus the tolls on the route, by cargo type and number of axles."
slug: freight-cost-calculator
primaryQuery: "freight calculator Brazil"
datePublished: 2026-12-21
dateModified: 2026-12-21
translationOf: /ferramentas/calculadora-de-frete/
sourceRevision: 2026-12-21
translationStatus: reviewed
reviewedBy: AI review (Claude)
reviewedAt: 2026-12-21
related:
  - /en/minimum-freight-rates/
  - /en/tolls/
  - /en/guides/diesel-s10-or-s500/
  - /en/guides/save-fuel/
---

## How the math works

The minimum rate is the lowest amount the law allows for full-load freight. The
math uses two ANTT coefficients, which change with the cargo type and the number
of axles:

```
minimum rate = distance × CCD + CC
total = minimum rate + tolls
```

- **CCD**: travel cost, in reais per kilometer.
- **CC**: loading and unloading cost, in reais.
- **Tolls**: price per axle of each plaza on the route, times the number of
  axles.

With a **mandatory empty return**, 92% of the CCD times the return distance is
added. The coefficients in force are on the
[minimum freight rates](/en/minimum-freight-rates/) page.

## Worked example

General cargo, full truck with 5 axles, 408 km, with the coefficients of Order
SUROC 22/2026:

1. Travel: 408 × 6.8284 = R$ 2,785.99.
2. Loading and unloading: R$ 657.56.
3. Minimum rate: 2,785.99 + 657.56 = R$ 3,443.55.
4. Add the tolls on the route to reach the amount to negotiate.

## What the minimum rate leaves out

- **Profit, taxes, fees and administration** are negotiated separately.
- **Diesel** is already part of the coefficients. The field only shows how much
  of the freight goes into the tank.
- **Tolls** are not part of the minimum rate but must be paid on top. That is
  why they appear added and on their own line.

## Limits of the estimate

- The distance between cities is measured from center to center. For the exact
  address, choose “Type the distance”.
- A toll with no published price stays out of the total and is flagged.
- The result helps you negotiate and is not legal advice. If in doubt, check the
  [ANTT resolution](https://anttlegis.antt.gov.br/) (in Portuguese).
