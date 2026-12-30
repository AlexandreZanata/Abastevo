# Backoffice second factor

An optional one-time code (TOTP) on top of the backoffice key. Rules:
B-BR-BO-60..68 in [backoffice.md](../product/backoffice.md). It is off until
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

Before anyone enrols, install the
[command wrapper](owner-overview.md#commands) of this release on both servers. A
release does not update it, and an older one never asks for the code: the
command then ends with `403`. The new one always shows a second prompt; leave it
empty without a factor.

## 2. Enrol

1. Log in to the panel and open **Segurança** (`/admin/security/`). If the menu
   entry is missing, the server that answered has no key.
2. Type your own backoffice key again and **Começar**. The page shows the
   authenticator key and 10 recovery codes, both only now.
3. Save the recovery codes in the password manager. They work after the
   confirmation, each once.
4. Add the shown key to the authenticator application (SHA-1, 6 digits, 30
   seconds, the usual defaults), type the current code and **Confirmar**. If the
   connection drops here, open **Segurança** again: it says whether the factor
   is on.
5. Before closing this tab, log in again in a private window: key, then code.

Each person enrols only themselves. The owner's enrolment stays when the owner
key is rotated. Confirming ends every other session of the same person, so
whoever was logged in with the key alone is out.

## Day to day

- Login asks for the key, then for the code. A recovery code works in the same
  field.
- Five refused codes in 15 minutes block that person, a right code included,
  until the oldest one leaves the window. An unused recovery code still logs
  in. Refusals at **Desativar** are counted apart and do not block login.
- A code works once. Sending it again is refused without counting.
- To turn it off for yourself: **Segurança**, type a code, **Desativar**.
- `ops admin` commands need the code as a second line of the same pipe:
  `printf '%s\n%s\n' "$ADMIN_KEY" "$CODE" | ... ops admin grants`. Each command
  logs in, so wait for a new code before the next one, or use a recovery code.
  `abastevo` on the VPS asks for the code after the key.
- Any script that logs in with a key alone stops working for an enrolled
  person, the staging validation script and publishing helpers included.
- The audit shows `admin.second_factor.begin`, `.confirm`, `.refused`,
  `.required`, `.replayed`, `.recovery_used`, `.disable` and `.reset`.
  `.required` is a right key sent without a code and `.replayed` a used code
  sent again, each recorded once per address in 15 minutes. A normal login in
  the panel writes `.required` too, so look for an address or a time that is not
  yours: each row shows `endereço` and the start of its hash, the same for the
  same address. A wrong key typed at **Começar** is `admin.login.failed`.

### Right codes are refused

Waiting for the next code does not help in these two cases.

- **A wrong clock.** A code is good for one step (30 seconds) before and after
  the time of the server. Set the phone to automatic time, and run `timedatectl`
  on the primary server: it must say `System clock synchronized: yes`. An unused
  recovery code logs in with any clock, also during a block, and ends the block.
  If the server clock was ahead, the refusals have times in the future: after
  the correction the block lasts longer than 15 minutes, by the same difference.
  Then use a recovery code, or section 3.
- **A restored backup.** The enrolments are those of the backup. Whoever
  enrolled again since then has a new phone and new recovery codes that are
  refused, while the old ones work, also a recovery code used in the meantime.
  Whoever turned the factor off is asked for a code again. Before the traffic
  opens, reset each person whose enrolment changed since the backup (section 3);
  they enrol again. The audit of that time is lost too, so ask the team. If this
  has to wait, take the server key away first (section 4) and put it back after
  the last reset: until then the key alone logs in.

### A leaked key, or an enrolment that nobody recognises

`.refused` rows, or `.required` from an unknown address, mean that someone has
that person's key. Do both:

1. Change the key: rotate the owner key, or issue a new invitation to a team
   member. Both end that person's sessions.
2. Remove the factor with `ops second-factor reset` (section 3), because it
   survives a key change and may be the intruder's. It ends the sessions too.
   Then enrol again.

## 3. Reset one person

For a lost authenticator with no recovery codes left, or an enrolment that the
person did not make. It needs server access, not the server key, removes the
secret and the recovery codes and ends that person's sessions.

Run it on the server where `abastevo-replica status` answers `"role" : "primary"`.
The other server has the same command, but its database is a
[read-only copy](two-servers.md): there the command changes nothing and says to
run it on the primary server.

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
a lost or stolen device, also change that person's key.

## 4. Rollback

Remove the variable on both servers and restart the API. Login is then exactly
as before, also for enrolled people.

```sh
kubectl -n abastevo-temp patch secret abastevo-temp-secrets --type json \
  -p '[{"op":"remove","path":"/data/ANPFUEL_ADMIN_TOTP_KEY"}]'
kubectl -n abastevo-temp rollout restart deploy/abastevo-temp-api
```

Enrolments stay in the database: putting the same key back asks for codes
again. Migration `000490` only adds two tables and stays, with its grants:
removing a person deletes from them also without the key.

## The server key was lost or replaced

Authenticator codes then answer "service unavailable"; recovery codes still
log in. There is no re-sealing: reset each enrolled person and enrol again
with the new key. To rotate the key on purpose, disable or reset everyone
first.
