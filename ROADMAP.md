# Roadmap

Open work only. Finished work lives in git history and merged pull requests;
never record progress or completed items here. Each item says what remains and
why. An identifier in parentheses is the old task ID, kept so `git log --grep`
finds its history. Enterprise task specifications are in
[docs/enterprise/backlog/](docs/enterprise/backlog/INDEX.md).

## Release chain

Android device end-acceptance → Android commercial acceptance → first real
production release → controlled public pilot → optional paid services. The Play submission runs in parallel but needs the
owner-signed AAB, the Console declarations and the CoMaps legal sign-off.

## Backend

- **Free-account data export.** Add the account data export endpoint (access right); the contract was frozen but no route or OpenAPI entry exists (only premium/cloud export). (P36-T03)
- **Payments sandbox and test mode.** Run the gated sandbox harness with owner Stripe test-mode and Asaas sandbox credentials, then enable test mode on the VPS (real checkout off) and prove callbacks and order → access → renewal/cancel/refund. Live channels open one at a time after merchant approval and Pix Automático eligibility. (PAY-21, PAY-23)
- **Commercial inputs (owner).** Real BRL prices, the Enterprise offer and fiscal/invoice/legal terms are undecided, so every paid channel stays disabled. (PAY-01, PRM10)
- **Store billing activation (owner + ops).** Code for Play Billing and App Store In-App Purchase is in place ([store billing](docs/product/payments/store-billing.md)). Remaining: create the Play subscription and base plans, the App Store subscription group and products, the Play service account with Console permissions, the RTDN Pub/Sub push subscription, the App Store In-App Purchase key and notification URLs; mount the keys and set the `ANPFUEL_STORE_*`, `ANPFUEL_PLAY_*` and `ANPFUEL_APPSTORE_*` values on a `test` deployment; run the [acceptance checklist](docs/backend/payments/store-billing-integration.md#acceptance-checklist) with license and sandbox testers; then production with the sandbox fallback on for App Review.
- **Push delivery.** The VPS sends through FCM HTTP v1 (ADR-029). The new ANP week notice (B-BR-NOTIF-07) is built; it goes live after the owner steps in [push delivery](docs/operations/push-delivery.md#set-up-owner-once): Firebase project, repository variables, sender key on the VPS, Play Data safety. Account push from the alerts module's token registry is still open; implement per the notification content contract. (PRM11–PRM14)
- **Admin suite contract decisions, then code.** Decide and implement: account detail with roles and contributor link (code returns only account, grants, paid summary); `/contribuidores/` API origin, CSP and paging; signed-owner proof and a quota on contributor writes, gist visibility; admin keys in headers/cookies (ADM-03) and logout reason; role codes vs pt-BR labels. Then mark ADR-023 accepted.
- **Backoffice, the rest** ([contract](docs/product/backoffice.md)). A second factor for the owner and employees (passkey or one-time code). Opening profile editing, official replies and prices to approved station representatives. Writing the 12 `/v1/admin/forum/*` operations into the OpenAPI contract, which the parity test skips today. (B-BR-BO)
- **Station requests activation (owner).** `ANPFUEL_STATION_CLAIMS_ENABLED` stays off until the owner accepts receiving personal documents. The app then needs signed claim requests and the reviewer's message on the request screen. (B-BR-BO-37)
- **Community reliability without GPS (stage B).** Media independence, abuse and price-context signals, contributor outcomes, a calibrated publication policy and its in-app explanation; never started. (OPT-B00–B08)
- **Cacheable community reads.** Conditional GET (ETag/304) or bounded public caching for the community summary and feed; the backend is still no-store while the app cache exists. (OPT-A02)
- **Economy (stage C).** Link the manual detour simulator to bounded, current route evidence once there is a provider decision. Keep the editable calculation available offline. (OPT-C05–C07)
- **Fuel quality activation.** Compose the live enforcement-event source, revalidate fine ↔ station links live, then switch on quality imports on the VPS through scoped acceptance. (FQ-06, FQ-17)
- **DOU regulatory discovery.** The INLABS adapter exists but nothing calls it and there are no credentials: obtain access, reconfirm the live format, add the job and the review runbook.
- **Forum extensions.** Automated news ingestion stays blocked until a licensed source exists; follows, personalized feed, push alerts, deep links and images each need explicit scope; per-endpoint SQL/lock tracing and burst-delivery measurements are missing. (FOR-10, FOR-28)
- **EV results.** Reported-energy price ranking and complete scenario cost need place-level aggregates and provider tariffs. (EE-25, MEX-31)
- **Security candidate.** Reproduce AB-STATIC-001 (percent-encoded official-source URLs vs the allowlist) and fix only if confirmed; the anonymous-signup shared-capacity hypothesis stays inconclusive.
- **Security leftovers.** Build a real training-content minimizer before any image-training collection (RVA06); verify RVA10–RVA14 (outbox bounds, redirect/parser memory bounds, retention/proxy/quota wiring, final terms review); run the wall-clock all-copy deletion soak (SEC05-E).
- **Driver photo moderation leftovers.** Tell the owner in the app when moderation removes a photo, with the reason class and the appeal route. Decide whether a reader can hide one public driver in the rankings without linking the alias to a forum identity.
- **Community-safety live evidence.** Guarded read/abuse performance runs and the consent-purge soak SLO on the current VPS. (CS07B, CS13)
- **CPF-name projection (owner).** Decide whether the stored Directory projection must also be minimized (public reads already strip CPF-shaped tokens); if yes, add the rule, migration and PostGIS tests.

## Android app

- **ANP attribution capture refresh.** Recreate the affected app tutorial images on the frozen emulator fixture before the next landing publication. Home now opens with the savings card, so the Home steps that `tutorial_contract.py stale` lists need it too. The ANP link belongs next to the official observations and their dates. Verify official-registry and quality surfaces separately for the same source treatment.
- **Device end-acceptance rerun.** Fix/triage the harness and HomeScreen failures; private OCR corpus on the device only (never Git); admitted regional map fixture; triage environment/Compose cases; low-end ARM and signed-release rows; manual and novice/TalkBack journeys; live Apple sign-in and the 24-hour photo path on abastevo.com.br; P25–P33 rows. Then one complete matrix on a single revision. (P38-T02)
- **Owed device evidence for shipped features** (run with the rerun): native map reopen, two-device sync/restore on the live origin, MEX-35 performance campaign, community-first rollout (PRM21-T02), home-feed reopen, forum device/TalkBack/IME (FOR-28); run or retire the fake-GPS phone matrix (SEC08-D, ADR-021 dropped mandatory GPS).
- **Map performance and accessibility.** Performance gate (frame pacing, PostGIS load/EXPLAIN, API 26, ARMv7, physical battery, national capacity), live wire, two-device restore, TalkBack, live runbook acceptance. (MAP-29, MAP-31, MAP-32, MAP-20)
- **Map markers with Abastevo icon art.** The pinned engine cannot draw custom native icon art yet. (MAP-18)
- **National map in the app.** Read pins from the static national overlay (keep `/v1/stations/nearby` for taps) within offline/size budgets; confirm base tiles outside Paraná on a device; fix `MapRouteInstrumentedTest` and `NativeRouteScreenInstrumentedTest`.
- **Map completion residuals** (verify existing code first: a correction backend and dialog exist): street-segment pin tier, station dossier, "help locate" for ~5,300 L5 stations via the community location flow plus a published coverage list, correction auto-verification and admin review, Brazil coverage budgets, offline station points, airplane-mode device run.
- **Native navigation.** My-position modes, route from the current location, follow camera, rerouting, screen-off guidance; fix the suspected main-thread stall at TTS start-up.
- **Offline community.** Outbox for votes, comments and reports; city packs; revalidation and deletion propagation; offline media expiry; end-to-end acceptance. (CS16–CS25)
- **Driver suite (Premium, `ANPFUEL_DRIVER_ENABLED` off).** Owner decisions D1 shift checkpoints, D2 Play foreground-service location declaration, D3 session invalidation events; close DRV-18–25 (logout/Room races, permission/account changes, break-even and cost windows, Compose/a11y tests, field GPS/battery proof); DRV-26–35 (import, reports, privacy/offline/battery/security acceptance, pilot) not started.
- **Premium Play purchase acceptance.** Check purchase, pending state, cancellation, restore, refund and outage recovery on a signed Play build with license testers and the backend verify/restore routes. (PRM09-T02)
- **Cloud vehicles for Android ledger sync.** Verify explicit vehicle enrollment and missing-only recovery with two devices in staging. Check ledger upload after enrollment, conflict handling, lapse, revocation and erase before promoting cloud transfer on the store page.
- **Fuel-quality journeys.** Enforcement/sanction screens once safe station links exist; check overlap with the existing occurrence explorer first. (FQ-14)
- **Optional: Android Auto.** Select and license-review the Car App Library; no adapter exists. (MAP-30)
- **Optional: games.** Backend ranking/leaderboard and the device/performance matrix. (GME-03, GME-05)

## Enterprise suite

Task specifications live in [docs/enterprise/backlog/](docs/enterprise/backlog/INDEX.md)
(81 indexed open tasks). Summary:

- **M4 acceptance (BLOCKED).** Native runs on the locked emulator, real-device tracking interruption matrix on three or more manufacturers, VAL-23(f) clock skew, `trip.start` through the suspension check, VAL-02 sweep, and the GPS and odometer divergence of a trip, which the panel does not show yet (VAL-27). Tracking stays off for real employees until it passes or the owner records the accepted risk. (EMP-REL-005, EDR-362)
- **F5–F7 Android integration.** The open trip shows the enrolled driver's route, field-management and fueling-authorization cards after signed confirmation. Coordinates open a transient native route preview. Trip-aware guidance, arrival confirmation, the shared guidance/tracking location lease, protected offline plan use, and the cross-service revocation and organization-switch matrix remain open. (EDR-373, EDR-383, EDR-391)
- **Earlier gates never accepted.** C1 end-to-end scenario and pilot runbook/rollback, M1 access/isolation, M3 cost acceptance; each needs its gate run before a pilot with a real company. (REL-001–004)
- **Enterprise release grants.** The migration job adds the runtime privileges of each release (EDR-411). Left: converge the role with the complete script when a release stops needing a privilege. (EDR-364)
- **Retained design obligations.** Per-operation authority denial must not become a whole-batch denial (L2), managed-account managers on acceptance (L5), DB defense for ACTIVE↔SUSPENDED (L6), per-reading time-zone scan (L10), synthetic intake budget measurement (L11), sign-in trigger for delivery, automatic deletion of licence facts 90 days after the membership ends (privacy §10.1) and the own-data screen (SCR-IDN-13).
- **F0 decisions open.** Tracking spike on target devices (now effectively the M4 matrix), organization billing (gates F8), fiscal-document consultation, managed-credential security review (gates M1), e-mail/push channels, stage-D activation of station claims and the station portal (the F7 commerce override itself is recorded, EDR-386). (GOV-006, GOV-009, GOV-011, GOV-013..015)
- **F1 remainder (6).** Managed corporate credentials (activation code, enrolment, recovery), transactional e-mail port, and the server half of clock skew: no route produces the flag and several intakes refuse it.
- **F2 remainder (3).** Personal-vehicle separation; the C1 scenario gate and its pilot runbook.
- **F3 remainder (17).** Choice of the supplier in the app, document conference, fiscal items, on-device extraction, reconciliation, budget holds; notification delivery; historical imports. The app does not yet read supplier names or record a fueling at a private supplier.
- **Own reimbursements, advances and returned records in the app.** A member sees what the company still owes and the paid total of each cost. Advances stay in the company panel. The separate payments need a read of the member's own, because the present one asks for `fin.payment.record`. The server has no list of own returned fuelings or trips, so the app finds a return only when the member opens the record. Only a manager corrects readings, times and vehicle of a trip. The list derives every obligation from the expenses at read time; a company with tens of thousands of employee-paid expenses needs a stored open balance first. (EDR-410, EDR-437, EDR-440)
- **Sign out on one phone, unsent work on another.** Signing out revokes every session of the account. A second phone whose session is refused as revoked erases its company data, sent or not (BR-PRIV-017). Decide whether an ordinary sign out should end only the session of that phone, or keep unsent work on the others.
- **Supplier payables stay a panel feature.** Work orders and stock receipts have their own costs and cannot enter a payable yet, and the due day or the number of a payable cannot be corrected without cancelling it. The list adds the expenses of every payable at read time, with the same limit as the reimbursements. (EDR-446, EDR-447)
- **Field entries without their last step.** A checklist item that requires a photo cannot be finished as not OK until run photos have an upload channel. The author of an expense that was approved in part sees the approved amount in the panel; the apps show the submitted share, the decision and its reason (EMP-APPR-007). The same receipt linked to purchases of two vehicles raises no duplicate warning. (B-BR-EMP-439, JRN-06, JRN-08)
- **F6 local checkpoint recorded (EMP-REL-007, EMP-REL-010, EDR-375..385; 0 open backlog tasks).** KPIs/dashboards (`IND-001..020`), price comparisons, findings detection/review/reprocessing, preventive plans/work orders/holds/expiries/components/parts/insurance, internal fuel stock (`VAL-32`), competence/cash CSV/PDF/ZIP reports and audit viewer, custom roles, consolidation grants, retention/legal holds/DSR/erasure tombstones, voluntary price publishing, panel & Android field slices, and synthetic host benchmark; M4 physical device matrix, and production `G09` remain owed before release.
- **F7 remainder (25; the maintainer recorded the stage-D commerce override, EDR-386).** Delivered: station-announced prices, labelled promotions, fleet agreements with private negotiated terms, bounded single-use fueling authorizations, once-only station redemption and the cross-organization sharing guards (EMP-STN-002..004, EMP-AGREE-001..006, EMP-AGREE-009, EDR-386..391). Open: station claims and contests, commercial profile revisions, official replies, catalog corrections, interaction metrics, station portal, ranking-neutrality proofs, statement reconciliation, panel/portal split, legal-entity verification and its backoffice queue.
- **F8 (23, in local construction).** Organization subscriptions on Stripe/Asaas, Data API keys/datasets/metering, integrations (telematics, fuel cards, fiscal retrieval, webhooks, accounting), organization closure, M8 gate; needs the billing decision, digest-bound source approvals and M8 validation.
- **Dedicated Data API key verifier secret.** The verifier still derives from the API cursor secret. Introduce independent secret provisioning and define how existing key digests are migrated or rotated without widening access or silently invalidating clients. (EMP-DATA-002)
- **Enterprise job dead letters.** Use the existing aggregate dead-job alert and replay primitive to expose a scoped, audited operator recovery for exhausted closure and Data watch jobs. Recheck closure scope, current rights and idempotency before each retry. (EMP-ORG-013, EMP-DATA-007)
- **F1 Android final verification.** The existing-account invitation and personal/company switching flows are tested on the JVM and against in-app fake gateways only. Run them from the app against the real backend (company cookie and CSRF for invitation and context, signed device transport for queued work), including stale acceptance, revoked membership, offline queues, process recreation and cross-organization isolation. (EMP-REL-003; retired EMP-IDN-017, EMP-IDN-018)
- **Retired F5–F6 tasks without working behavior.** Confirmed in the F0–F7 review: custom roles are stored and read by no authorization path (EMP-AUTH-010). Reported by the same review and still to confirm: the shared guidance/tracking location lease is not wired into the app (EMP-ROUTE-006); consolidation grants, voluntary price publishing, report schedules and erasure replay only record rows; maintenance due uses unsafe inputs (EMP-ORG-012, EMP-PUB-002, EMP-RPT-004, EMP-PRIV-001, EMP-MAINT-002). Restore a backlog task for each confirmed item before F5 or F6 is called complete.
- **Findings that still have no input.** The hourly detector covers FT-001..FT-004 (EDR-409). FT-005 needs extracted document values and FT-006 needs stored price comparisons and the municipality of a fueling. A finding that nobody took after 15 days is not escalated to the administrators yet (BR-FIND-005).
- **F7 redemption follow-through.** A redemption creates no fueling, cost or receivable (VAL-34), and foreign-station, expired and over-limit redemptions are covered by pure vectors only. (EMP-AGREE-005, EMP-AGREE-006, EMP-REL-008)
- **Company settlement before binding.** A first Stripe invoice and any Asaas charge, including each Pix Automático cycle, that is paid before its reviewed binding ends as a terminal inbox conflict; only Stripe renewals wait. Decide whether these wait too, and define the operator recovery for a paid charge left in conflict. (EMP-SUBS-004)
- **Payment provider guide screenshots.** Add redacted test-mode Stripe and Asaas Sandbox screens to the [provider setup guide](docs/operations/payment-providers-guide.md) from the owner's test accounts, and exercise its company subscription order (unpaid first invoice, binding, payment) in the sandbox. (PAY-21, EMP-SUBS-004)
- **Company provider lifecycle coverage.** Reconcile canonical cancellation and failed-renewal states for a scoped company contract. Prove the effective entitlement and retained work under review, and exercise both cases in the provider sandbox. (EMP-SUBS-004, VAL-18)
- **Governance drift.** Reconcile GOV-006 with owner decision EDR-271. (GOV-006)
- **Regional Fuel Price Brief (B2B).** Validate demand (customer, price, contract) before building. (ESP-05)

## Web/landing/SEO

The organic growth and multilingual items follow
[decision 026](docs/decisions/026-multilingual-public-site.md). Their specifications are in the
[multilingual contract](docs/product/landing/organic-growth-i18n-plan.md), section 10.

- **Organic traffic expansion (owner decision).** Accept or amend the open decisions of the [expansion plan](docs/product/landing/organic-traffic-expansion-plan.md) (G-D02 and G-D07 to G-D09). Still to build: price history, EV charging and vehicle pages, a glossary, more locales, an app page and the link program. (SEO-46–SEO-65)
- **Editor byline (owner).** Optionally name an editor with a bio. Until then, authorship stays "Equipe abastevo". (SEO-18)
- **Forum post retarget (owner).** The keyword map is built. Still to do: apply the two payloads in the contract's section 7.1, so the editorial forum posts stop duplicating `/guias/etanol-ou-gasolina/` and `/guias/pesquisa-anp/`. (SEO-20)
- **Wave 1 activation (owner).** Apply the web-tier ConfigMap and verify the canonical `robots.txt` URL through the public edge. Then set `ANPFUEL_ENTERPRISE_EXPORT_WINDOW_WEEKS=12` on the worker, verify readiness and inspect a refreshed history table. Install and enable the IndexNow timer and verify its first run before collecting a [search baseline](scripts/seo/README.md). Follow the [deploy agent runbook](docs/operations/deploy-agent.md#indexnow-submitter). (SEO-23, SEO-40)
- **Grow `en` and `es` on the landing.** The 13 editorial guides and five category pages have both translations. Translate the app page when it exists and replace AI review with human review when a fluent reviewer is available. (SEO-56)
- **Guide links from the portal.** Add the remaining links from data families to their pillar guides in the matching locale where a guide exists. (SEO-26)
- **Localized landing and portal publication.** After the locale release, reapply the web-tier ConfigMap and verify public `en` and `es` landing, portal and sitemap responses before submitting their URLs. Portal behavior is defined in [decision 028](docs/decisions/028-ai-reviewed-portal-translations.md) and the [route contract](docs/enterprise/portal-routes.md). (SEO-28)
- **Units and visitor currency (deferred).** Revisit a BRL-per-gallon display and approximate foreign currencies in a separately authorized change. Exchange-rate displays depend on an admitted rate source. (SEO-30, SEO-58)
- **Editorial wave 2.** 24 pt-BR pieces at 2 per week, each with primary sources and ≥ 10 internal links to data pages and tools. (SEO-31)
- **International content.** The visitor, border, ethanol-blend, payment and open-data pieces of the contract's section 7.4, in `en` and `es`. The build accepts a locale page only as the translation of a pt-BR page, so each piece needs a pt-BR original or a build change. The tutorials follow with captures taken in the same locale. (SEO-32, SEO-33)
- **Share links, the rest.** Station pages and the Home savings card share canonical links, and `/postos/` links open the app ([share links](docs/product/share-links.md)). Left: the Play app signing fingerprint of `com.abastevo` in `assetlinks.json` (owner: Play Console, App integrity), editorial forum post URLs in the forum share, and App Links for `/precos/` and `/forum/`. (SEO-34)
- **Social images, press page, store locales.** Build-time OG images per hub and guide, `/imprensa/` (how to cite, logos, contact, archive) around the [gasoline bulletin](docs/operations/press-bulletin.md), with a monthly data release, and `es` and Wave B Play listings. (SEO-35–SEO-37)
- **First-party aggregated stats.** Cookie-free daily counts from Caddy logs, with IP truncated and 30-day raw retention. Enabled only together with the privacy policy update. (SEO-38)
- **Portal source rights.** Portal indexing is on in staging (worker env set by hand). The owner admitted attributed reuse of registry, prices, enforcement and fines (EDR-394); PMQC remains rights-pending. Make `ANPFUEL_ENTERPRISE_PORTAL_INDEXABLE` in `infra/k8s/staging/api-deployment.yaml` match the live value. (ESP-18, SEO-03/04)
- **Search engine onboarding (owner).** Confirm the Google verification TXT record and submit `sitemap.xml` and `sitemap-portal.xml` in the domain or root HTTPS property. Add one Search Console URL-prefix property each for `/en/` and `/es/`. Import into Bing Webmaster, inspect sample URLs per page family, and export the first coverage and performance baseline. (SEO-16, SEO-19, SEO-56)
- **SEO measurement loop.** Monthly review by URL family and locale. Tune the station indexing window, prune pages that stay unindexed, and open Wave B locales only by the contract's demand rule. (SEO-17)
- **Weekly bulletin pages.** `/boletim/{date}/` from the accepted ANP survey, noindex until an editor adds a summary. (SEO-14)
- **Forum UGC indexing gate (later).** Index only moderated threads above a threshold, user links `rel="ugc nofollow"`; needs a privacy review. (SEO-13)
- **Forum card on the home (owner design).** The landing footer links `/forum/` and the home states grid is live. A card in the home "Explore" grid needs art in the approved style. (SEO-24)
- **Portal measurements.** Public capacity and browser campaign; live fine-link revalidation. (ESP-16, ESP-11)
- **Search shard size (optional).** Bound the largest search shard (São Paulo 461 KB gzip) while `portalcheck` stays strict.
- **Store-published switch.** When the Play listing goes live, change storeState/storeUrl, badge, MobileApplication JSON-LD, sameAs, sitemap and copy together, and recheck Play legal destinations. (D-L08)

## Infrastructure/CD

- **Deploy agent acceptance on the VPS.** Broken-image automatic rollback, contract-floor refusal and landing rollback drills; three measured zero-unavailable rollouts and a surge measurement before surge becomes default; migration rehearsal on a restored dump; confirm which zero-downtime pieces are installed. (ZD-01–ZD-07)
- **Deploy operations.** Status screen, owner failure notification, retention/GC of images, releases and backups, verified pause procedure; fix the `imagePullPolicy` drift. (ZD-08)
- **Hand-managed pieces into signed releases.** Web Caddy config, worker environment (forum, portal URLs and indexing; branch `forum-enable-staging` holds an unmerged manifest change), registry-sync tool releases, charging review timers. (EVC-08)
- **National overlay automation.** Rebuild when a new data generation or ANP week lands (today a manual `mapoverlay` run), switch atomically, keep the previous release; document the national location pipeline rerun cadence with byte-identical reruns.
- **Admin suite live checks.** After the owner sets the admin key hash, origin and allowed CIDRs: the 16-step admin script, the panel walkthrough and the app/landing contributors checks, synthetic accounts only. (A5b, B3, C4)
- **Capacity decisions (owner).** CPU quota or replicas for the nearby-stations API; optional batching of the registry publish step (164 s/day).
- **Station-prep performance (optional).** 24/48-hour soak and the final decision; streaming parse, COPY loading, durable reaping/retention, HTTP budget, per-state partitioning only as a matched trial. (RST-20, RST-21)

## Store/release

- **Account access live acceptance.** Enable SMTP and Google's OAuth clients using the [account sign-in runbook](docs/operations/account-sign-in.md). On a real Android device verify email delivery, key replacement and session revocation, Google first sign-in and relink, and legacy recovery email setup.
- **Google sign-in on Abastevo Empresas web.** Integrate Google sign-in and update the business-web CSP for Google's identity resources.
- **Public name moderation.** Add an audited moderator action for public name review and reset.
- **Play submission (verdict NOT READY).** Owner-signed AAB through Play App Signing with the new upload key (automate signed `bundleRelease` and run artifact checks on AAB-derived APKs); Console declarations (Data safety, including collected name and email, foreground-service location videos, content rating, target audience, news/government/financial, ads, app access); developer verification and a public contact email.
- **CoMaps legal sign-off.** SRC-COMAPS is still ADMITTED_FOR_SPIKE ("do not ship an AAR/APK until accepted") while release APKs carry the engine: get legal sign-off and publish the source offer before the Play upload.
- **Play code follow-ups.** Upgrade AGP to one that supports compileSdk 36 without warnings.
- **First production release (never done).** abastevo.com.br is served by the staging manifests (`infra/k8s/staging`); no production release or certification exists. Needs one immutable candidate and full release matrix; TLS, private storage, secret/dependency review; off-host encrypted backup restored into a new environment within accepted RPO/RTO with deletion-ledger replay; retention/export/erasure and legal review of the notice; load/fault/cache budgets against an accepted capacity; tested operator runbooks; production apply of the national map, overlay and portal. (P09-T03)
- **Controlled public pilot.** After the production release: choose city/cohort and capacity, rehearse rollback, watch aggregate freshness/dispute/cost metrics, write the pilot report. (P10-T09)
- **Optional paid services.** Only after the pilot, through the payments/Premium items above. (P11)
- **Stranded draft release.** Remove the asset-less draft `android-v3.1.18` left by the 2026-11-16 publish failure.

## Growth and subscriptions

- **Play listing follow-up.** The phone kit and the full description went to Play review on 15 Dec 2026. Once they are live, upload the [tablet cards](docs/store/README.md#photographic-kit-for-portuguese-brazil) and label their AI scenes, then watch listing visitors and conversion for two weeks before the next change.
- **Data safety after the grid release (owner).** The precise-location declaration and the Data safety answers went to Play review on 19 Dec 2026; answer any rejection before 28 Jan 2027, when updates stop without them. Once a Play release sends Nominatim only the grid position (BR-021), change Data safety so precise location is no longer shared and approximate location is shared with OSM for app functionality ([inventory](docs/store/play-readiness.md#5-data-safety)).
- **Open Premium to everyone.** Verify production billing on both API and worker with an actual non-license purchase, renewal and cancellation before activating the yearly base plan. Public catalog visibility alone does not establish eligibility or payment.
- **Premium worth paying for (owner decision).** Measure uptake of favorite price targets and combined monthly reports alongside the second and third vehicle. Keep individual reports, rewarded access and existing driver features available under their current rules.
- **Route from the Home vehicle card.** "Ir até o posto" opened the planner with no origin and no destination on the emulator. Reproduce it after the map rework and fix it there.
- **See the rating card once on Play.** The app asks for it under [B-BR-REVIEW-01](docs/android/play-rating.md#check-it), but only a build installed from Play can show it.
- **Crash reporting.** Needs a dependency, a license check and a privacy review. Until then Play Console vitals are the only source.
- **Purchase refresh capacity.** Reconciliation takes 25 purchases per minute and a proof lasts 15 minutes. Raise the batch before active purchases pass about 300.

## Data sources

- **Road-cost snapshot refresh.** Toll, freight, energy and consumption values change through the year and the snapshot is prepared by hand ([source register](docs/architecture/sources/road-costs.md)). Schedule the source check, alert when a table changed, and prepare the next edition when the diesel trigger publishes a new freight act.
- **State toll tables.** São Paulo and the other state concessions have no current machine-readable tariff, so their prices depend on OpenStreetMap and may be unconfirmed. Ask ARTESP and the state regulators for a table; the `ARTESP` source value is reserved.
- **National EV charger catalog.** Run the owner-authorized import and activation on the VPS and verify app and portal; also open: CNEFE dataset licence, 30 imagery candidates to review, 11 sites without a state. (SNA-07, EVC-10)
- **Rights work before publishing derived map/EV data.** Per-asset font/style/symbol review and a reproducible regional map build; OSM ODbL derived-database offer; OSM/OCM eligibility and conflation; OCM per-provider attribution; community-data relicense review. (SRC-GEN)
- **Live charging status and tariffs.** No source exists; the optional operator adapter needs real credentials. (EE-17)
- **Optional licensed coverage.** Partner opening feeds or paid POI data only if a measured gap remains after the OSM/CNEFE/RFB pipeline. (P28)

## iOS app

- **iOS device and staging acceptance.** Exercise the [iOS journey contracts](iosApp/PARITY.md) against staging and on physical iPhone and iPad. Record evidence for signed owner and company flows, accessibility and languages, background location and voice, local notifications, camera media, Keychain, Sign in with Apple, and StoreKit.
- **Trip cost calculator on iOS.** The Android trip calculator (tolls, freight and fuel of a route) has no iPhone screen yet. The [flow evidence](scripts/ios_flow_evidence.py) lists it as Android only.
- **Server-wide forum text search.** Provide a cursor-based public search over published forum text. The iOS search currently covers the titles and excerpts loaded into the feed.
- **Cross-device station comment ownership.** Add a private, session-scoped projection of a station's comments owned by the reader. iOS uses accepted local receipts to find eligible edit and removal controls.
- **Idempotent station comment and reply creation.** Have the feedback routes bind the result to a stable client operation ID. This would let clients recover the receipt after a connection drops during creation.
- **Private station representation activation.** Replace `profile.integration-pending` only after the signed account boundary and private PDF storage, validation, lifecycle and erasure are deployed and verified in staging. This unblocks claim history, proof submission and owner editing from iOS.
- **Account-wide export inventory.** Expose cursor-paged owner inventories for forum content and reactions, contributor history across bound keys, station suggestion history and derived reports. Offer a device-independent metadata export for cloud snapshots. The iOS manifest identifies lookup-only, capped or unavailable sections.
- **Advanced alert delivery on iOS.** Schedule the rule evaluator and inbox dispatcher, implement city-target evaluation, and admit APNs enrollment and delivery with revocation and recipient isolation. Verify dispatch and device delivery before exposing a push setting. The iOS client supports signed rule management, inbox reads and opt-in local notifications for admitted dispatched items.
- **Hosted Driver Hub distance and epoch recovery.** Expose a signed owner route for attributed distance aggregates and an owner epoch read for a fresh device recovering after server erasure. iOS keeps GPS estimates local and parks a stale epoch until it can be reconciled. Preserve the separate coverage and source fields and admit no GPS samples or traces.
- **Driver fueling authorization redemption.** Redemption confirmation requires a station operator, and no driver-side redemption contract with recipient isolation exists. Any driver redemption needs that contract first; keep the iOS driver out of issuer and station roles.
- **Return checklist photo evidence.** Admit checklist-run attachment sessions with an exact run and item target, storage capability and receipt validation. The current run parser refuses photo evidence and the attachment gateway has no checklist-run target, so iOS reports the unavailable requirement.
- **Sign in with Apple activation.** The backend exchange and deletion-time token revocation exist but are off: the app must send the raw nonce (request nonce = its SHA-256 hex) plus `authorization_code` to `POST /v1/accounts/providers/login`; the owner creates the Sign in with Apple key, sets `ANPFUEL_APPLE_*` and mounts the `.p8` and grant-key files for API and worker on the VPS; then live evidence with a real Apple ID (sign-in, re-sign-in, deletion → `/auth/revoke` accepted). Apple server-to-server notifications (consent revoked, Apple ID deleted) are not consumed yet. ([free account access](docs/security/free-account-access.md))

## Deferred (start only on an explicit owner request)

- **Stage D.** Fuel-purchase receipts/NFC-e and business claim/management/portal, until the app is consolidated with thousands of real users; this also holds enterprise F7 and station-profile activation (code exists, routes contained with 503 until trust roots, revocation sources and proof storage are accepted).
- **Mandatory contribution proximity.** Only after more than 90% of stations have verified coordinates and the owner decides. (PRM22)

## Repository hygiene

- **EV prepared-contract test.** `scripts/tests/test-ev-prepared-contract.py` fails with `KeyError: 'provider_license_sha256'` against its sample fixture and no CI job runs it: fix the fixture or the test, then wire it into a gate.
