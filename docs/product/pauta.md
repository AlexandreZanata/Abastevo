# Abastevo Pauta

Pauta serves a local newsroom editing the same story for a website, social
media and radio. One recurring monthly card subscription costs BRL 49.90.
The value is editing, adapting, checking and formatting the story. Source
data, public city pages, the press bulletin and community access stay free.
A newsroom can test coverage and volume before signing up. No installation,
exclusivity, savings guarantee or ad placement is part of the offer.

## Rules

- B-BR-PAUTA-01. The public preview reads only the most recent current
  published gasoline survey. Use one observation per station (latest
  collection date then highest price UUID), gasoline in litres, the city's
  IBGE identity and the portal's five-station threshold. Do not compare
  different samples or infer current prices. A missing or stale survey
  cannot sell access. Source, dates and attribution travel with the text.
  The preview reads the survey at most once a minute. If a new reading fails,
  the last good one stays for five minutes, always inside the two weeks that a
  survey may be offered, and the database is asked again after five seconds.
  A [delisted station](stations/catalog.md) (B-BR-D13) is not in the sample.
  A correction invalidates an old selection. Links point to the updating
  public page. The editor sells formatting of facts already published for
  free. It does not publish raw ANP files, enterprise datasets or private
  station or contributor records.
- B-BR-PAUTA-02. A private request uses an existing free account's live
  family and access proof. Never derive ownership from the URL, an email,
  a checkout result or a browser flag. Logout revokes only that family.
  A customer manages their subscription with Stripe. A return URL grants
  nothing. The [billing rules](pauta-billing.md) govern settlement.
- B-BR-PAUTA-03. Only an active paid term can generate the formatted
  edition. Confirm brand and first city before committing. Use one brand
  and at most two distinct cities per term, with unlimited new versions
  within that scope. Check the term under lock and serialize concurrent
  slot claims. A new term starts with no slots taken. Failed generation
  consumes no slot. Keep only the current selection per account and mode,
  never drafts, messages, or reader identity. Delete it at account exit.
- B-BR-PAUTA-04. Affiliate attribution is disabled for launch. No referral
  cookies are set by default. [Affiliate rules](pauta-affiliates.md) govern
  consent and settlement if the operator enables it separately.

## Use cases

BUC-PAUTA-01. A reader chooses a city and a quantity of 10 to 100 whole
litres on the [Pauta page](https://abastevo.com.br/pauta/). A missing municipality must not be
filled from a different survey. Check price range, dates and number of
stations before deciding whether the coverage is useful.

BUC-PAUTA-02. A signed-in editor reviews the monthly terms, pays via the
dedicated Stripe link and refreshes their status. A pending or failed
payment never unlocks generation. The editor can manage renewals in the
Stripe customer portal.

BUC-PAUTA-03. After confirming a city, brand and volume, get draft copy for
the article, caption and voice-over plus a branded downloadable image.
Verify the draft against the dated survey before publishing. The difference
compares two hypothetical purchases. It excludes the journey and assumes
the same volume. The city link in the copy and the QR code in the artwork
let readers check the stations without disclosing who referred them.

## Product evaluation

Start with coverage and successful generation, then time a repeated
production task across two editions and ask the editor whether the outputs
were published and whether the subscription should renew. Track support
cost and successful paid renewals separately. Simulated browser and
payment journeys provide technical validation only. Never infer conversion
or unique users from endpoint counts.
