# Backoffice second factor

An optional one-time code (TOTP) on top of the backoffice key. Rules:
B-BR-BO-40..48 in [backoffice.md](../product/backoffice.md). It is off until
the server has `ANPFUEL_ADMIN_TOTP_KEY`, and even then each person chooses to
enrol. Do the steps in this order, with time to recover: an enrolled person
cannot log in without a code or a recovery code.

## 1. Server key

Generate it once and keep a copy in the owner's password manager. It seals the
authenticator secrets; it is not a login credential. Both servers need the same
value on the same day ([two-servers.md](two-servers.md)): a server without it
asks nobody for a code, also after it becomes the primary.

```sh
openssl rand -base64 32          # keep the output in the password manager

# on each server; the value is read without echo and stays out of the history
read -rs KEY
printf '{"stringData":{"ANPFUEL_ADMIN_TOTP_KEY":"%s"}}' "$KEY" |
  kubectl -n abastevo-temp patch secret abastevo-temp-secrets --type merge --patch-file /dev/stdin
unset KEY
kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
kubectl -n abastevo-temp rollout status deploy/abastevo-temp-api
```

A malformed value stops every new process at start, the worker and `/ops`
included; the old API pod keeps serving, so patch a correct value at once. With
the right value the panel shows **Segurança** in the menu after a login.

## 2. Enrol

1. Log in to the panel and open **Segurança** (`/admin/security/`). If the menu
   entry is missing, the server that answered has no key.
2. Type your own backoffice key again and **Começar**, then add the shown key to the authenticator application (SHA-1,
   6 digits, 30 seconds, the usual defaults). The key is shown once.
3. Type the current code and **Confirmar**.
4. Save the 10 recovery codes in the password manager. They are shown once and
   each works once.
5. Before closing this tab, log in again in a private window: key, then code.

Each person enrols only themselves. The owner's enrolment stays when the owner
key is rotated. Sessions opened before the enrolment continue until they
expire; **revoke all sessions** ends them.

## Day to day

- Login asks for the key, then for the code. A recovery code works in the same
  field.
- Five refused codes in 15 minutes block that person, a right code included,
  until the oldest one leaves the window.
- To turn it off for yourself: **Segurança**, type a code, **Desativar**.
- `ops admin` commands need the code as a second line of the same pipe:
  `printf '%s\n%s\n' "$ADMIN_KEY" "$CODE" | ... ops admin grants`.
- Any script that logs in with a key alone stops working for an enrolled
  person, the staging validation script and publishing helpers included.
- The audit shows `admin.second_factor.begin`, `.confirm`, `.refused`,
  `.recovery_used`, `.disable` and `.reset`. Unexplained `.refused` rows mean
  that someone has the key: rotate it.

## 3. Reset one person

For a lost authenticator with no recovery codes left. It needs server access,
not the server key, and removes the secret and the recovery codes.

```sh
kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- \
  /ops second-factor reset --owner --operator <id> --reason "lost the authenticator"
# a person of the team: --member <uuid> instead of --owner
```

The uuid of a team member:

```sql
SELECT id, name, state FROM backoffice_members ORDER BY name;
```

The key alone logs that person in until they enrol again. If the reset follows
a lost or stolen device, also rotate that person's key and revoke all sessions.

## 4. Rollback

Remove the variable on both servers and restart the API. Login is then exactly
as before, also for enrolled people.

```sh
kubectl -n abastevo-temp patch secret abastevo-temp-secrets --type json \
  -p '[{"op":"remove","path":"/data/ANPFUEL_ADMIN_TOTP_KEY"}]'
kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
```

Enrolments stay in the database: putting the same key back asks for codes
again. Migration `000430` only adds two tables and stays.

## The server key was lost or replaced

Authenticator codes then answer "service unavailable"; recovery codes still
log in. There is no re-sealing: reset each enrolled person and enrol again
with the new key. To rotate the key on purpose, disable or reset everyone
first.
