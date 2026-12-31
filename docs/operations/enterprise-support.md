# Scoped support for a company's card import

Scope: BUC-EMP-345 and B-BR-EMP-634. A support agent reads two counts of one
fuel card statement after the company approves that statement. The company
keeps the control. The admin key alone opens nothing.

The running service can only read an operator binding. A second person adds it
on the database host, as the migration owner, for one live admin session and
one company. Use synthetic companies until the pilot is approved.

Never paste the admin key, a session token or a DSN. The identifiers below
are not secrets, but keep them out of public tickets.

## 1. Before the request

1. The support agent has an active `support_agent` role: open their account in
   the admin panel (`/admin/accounts/`).
2. The agent signs in to the panel and stays there. A request needs a session
   less than 15 minutes old, and the session ends after 30 minutes idle. An
   older session gets `403 admin.sign-in-required` and sends nothing: copy the
   text, sign in again and bind the new session.
3. The company confirmed a statement that still has unmatched rows. A file
   refused before confirmation has no statement to share.

## 2. Bind the session

Run as root in the session of step 0 of the
[activation runbook](enterprise-activation.md#0-session-root-on-the-vps-host).
Confirm the sign-in time with the agent before choosing a session.

```sh
db() { kubectl -n "$NS" exec -i "$DBPOD" -- psql -U "$OWNER_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 -qtA "$@"; }
db <<'SQL'
SELECT 'session',id,created_at,expires_at FROM admin_sessions
 WHERE revoked_at IS NULL AND expires_at>clock_timestamp() AND created_at>clock_timestamp()-interval '15 minutes';
SELECT 'assignment',id,start_at,end_at FROM staff_assignments
 WHERE role='support_agent' AND state='ACTIVE' AND (end_at IS NULL OR end_at>clock_timestamp());
SQL
ORG=<organization> SESSION_ID=<session> ASSIGNMENT=<assignment>
GRANT="$(python3 -c 'import uuid; print(uuid.uuid4())')"
db -v org="$ORG" -v grant="$GRANT" -v session="$SESSION_ID" -v assignment="$ASSIGNMENT" <<'SQL'
BEGIN;
SELECT set_config('anpfuel.org_id',:'org',true);
INSERT INTO org_support_operator_grants(org_id,id,admin_session_id,staff_assignment_id)
 VALUES(:'org',:'grant',:'session',:'assignment');
COMMIT;
SQL
```

A new sign-in needs a new binding. Only one binding exists per company and
session.

## 3. Request, approve, read

1. The agent opens **Suporte** (`/admin/support/`), enters the company and
   sends the request. The panel shows a reference.
2. A company member with `back.support.approve` opens **Suporte** in the
   company panel, compares the reference, chooses the statement and approves.
   The request expires two hours after it was created.
3. The agent reads the counts of matched and unmatched rows. Each read is
   recorded in both audits, and the company sees the number of reads.
4. The company can end the access at any moment. The next read is refused.

A refused read answers the same "unavailable" for a missing, expired, denied
or ended consent. Ask the company for a new approval. Do not bind again to
work around a refusal.

## 4. Remove the binding

Remove it when the case closes, and at once if the admin session or the role
is in doubt. The row stays as history and cannot be reopened.

```sh
db -v org="$ORG" -v grant="$GRANT" <<'SQL'
BEGIN;
SELECT set_config('anpfuel.org_id',:'org',true);
UPDATE org_support_operator_grants SET revoked_at=clock_timestamp()
 WHERE org_id=:'org' AND id=:'grant' AND revoked_at IS NULL;
COMMIT;
SQL
```

Ending the admin session, the role or the agent's account also stops the next
read without this step.

## Release and rollback

Apply the [runtime role script](enterprise-activation.md#after-every-later-release)
right after the release that adds `org_support_operator_grants`. Until then the
default privileges also allow the service to write bindings.

To close the feature, revoke every open binding with step 4. Reads stop at
once. The company keeps its history and its decisions. The schema and the
records stay.
