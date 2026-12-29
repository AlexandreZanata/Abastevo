# Fiscal operations: switch, limits, health and recovery

Who runs the servers starts here. None of these controls opens issuance or
billing; those keep the gates of [issuance](../modules/fiscal-issuance.md) and
[Stripe operations](stripe-operations.md).

## Switch

**B-BR-FIS-190 / BUC-FIS-190.** Fiscal has a switch of its own, separate from
Empresas. It is closed unless somebody opens it, or the process runs in an
environment explicitly named `development`.

| `ANPFUEL_FISCAL_ENABLED` | Result |
| --- | --- |
| absent | Open only with `ANPFUEL_ENV=development` written out and Empresas on. An unnamed environment, staging and production stay closed. |
| `false` | Closed everywhere, development included. |
| `true` | Open where Empresas is on. The process refuses to start without Empresas. |
| anything else | The process refuses to start. |

Closed means:

- The panel routes under `/v1/orgs/{org_id}/fiscal/` and the signed routes
  under `/v1/fiscal/organizations/` do not exist and answer 404.
- The company context omits `features`. The panel then hides Fiscal, leaves it
  out of the search and requests nothing from it. `features` is a display
  hint: every route still checks role, capability and proof.
- The webhook exists only when isolated test billing is configured. It keeps
  recording delayed signed events, because closing a screen must not lose the
  record of a payment.
- Company closure still checks an open Fiscal subscription.

The public page is a build choice, not a server one. `npm run build` leaves out
`/fiscal/`, its files, its links and its sitemap entry. Add `-- --fiscal`, or
set `ABASTEVO_FISCAL=1`, to publish them. The release workflow passes neither.

Close it: set `false` for the API on both servers, restart, then confirm that
`POST /v1/fiscal/organizations/{org_id}/overview/read` answers 404 and that the
context answer has no `features`. Data stays as it is and needs no migration.
