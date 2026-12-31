# Incident response

For one person, under pressure, possibly at night and on a phone. Follow the
steps in order. The [active defence](active-defense.md) detects and slows down;
this page is what a person does. Private values (contacts, thresholds, addresses,
templates filled in) stay outside this repository.

## 1. First ten minutes

1. **Breathe and write down the hour.** Open a private note. Every step gets an
   hour and one line. Three legal terms count from the hour you *know* that
   personal data was affected.
2. **Look:** the notice, then the backoffice, area **Defesa**. It opens only from
   the networks of its fence: on mobile data it answers 404. Use the home network
   or the approved VPN; without them, the outside check and the server.
3. **Choose the level** in section 2. When in doubt, take the higher one.
4. **Stop the harm, smallest step first**, from section 3.
5. **Keep the evidence** of section 4 *before* a restart, a new release or a
   cleanup erases it.
6. Nobody is waiting for a perfect answer in the first hour. A wrong command costs
   more than five minutes of reading.

Never: pay a ransom as a first answer, attack back, scan the attacker, delete
logs, restore over the live database, or turn on a challenge for the whole
domain ([why](../operations/overload.md#steps-in-this-order)).

## 2. Levels

| Level | Examples | Start | Who is told |
|---|---|---|---|
| `low` | A scanner, a few refused logins | Next working day | Nobody |
| `medium` | One client copying prices, many refused webhooks | Same day | Owner |
| `high` | Readers refused, guessing from many clients, mass sign-up | Within one hour | Owner, status notice when people notice it |
| `critical` | Server or key taken, data read by a stranger, ransom, database lost | Now | Owner, then section 5 |

## 3. Steps for each case

| Case | First | Then | Back to normal |
|---|---|---|---|
| Flood | [Overload](../operations/overload.md): cache rules, one rate rule for each address on `/v1/` | Approve the measure in *Defesa*, only if it was already observing: turning it on needs a restart. Challenge only on the site, never on `/v1/` | Remove the rules when a day was quiet |
| Prices being copied | Approve the measure in *Defesa* | Rule at the edge for the one address that the server command shows, never for a whole network: it can be a mobile carrier. Offer the [data API](../../developer-web/README.md) | Remove the rule after a week |
| Guessing of keys or codes | Read the audit of accounts for a login after the refusals | If one was accepted: end the sessions of that account and ask for a new key | Leave the incident to close |
| Mass sign-up or false prices | [Moderation](../operations/moderation-feedback.md): block the contributors, invalidate | Lower the quota of new accounts. It restarts the API, and the defence forgets its clients: save the list first | Restore the quota |
| Forged webhooks | Compare with the panel of the provider | New webhook secret on both servers | Old secret removed |
| Owner key or session taken | Save the audit. New key hash in the Secret of **both** servers, restart the API: that ends every session of the owner. Ending sessions first only lets the thief enter again | Backoffice, Equipe: [*Encerrar todas as sessões*](../product/admin-accounts.md#vps-operator-cli) ends those of the team; read the audit from the last good day; undo each action, the mode of the defence included | New key in the password manager |
| Employee key taken | Backoffice, Equipe: suspend the person | Read what that person did | Invite again |
| Secret leaked | Rotate it at its provider first, then on both servers | List what it opened and since when | New encrypted copy of the keys |
| Dependency or release compromised | Stop the timer of the release agent on both servers, and wait for an apply that is running: stopping the timer does not stop it | Go back to the last good release ([recovery](../operations/recovery.md)); new release without the dependency | Start the timer |
| Server taken | Cut it off at the provider, do not turn it off if evidence matters. Remove its address from the DNS | The other server copied everything the attacker wrote: check owners, team, roles and audit **before** promoting it. Both servers hold the same secrets: rotate all of them. Build a new one | [Two servers](../operations/two-servers.md) |
| Domain or CDN account taken | Recover it at the provider with the second factor; end its sessions and tokens | Compare records and rules with the saved [configuration](../operations/edge-cache.md#cdn-rules) | New password, second factor and tokens |
| Ransom or loss of both | Do not answer the message | [Recovery](../operations/recovery.md) on a clean host from the copy outside | Deletion replay before traffic |

The defence itself misbehaves: *Parar tudo* in the area Defesa, or this on
**each** server. Nothing else changes ([runbook](../operations/active-defense.md#stop-everything)).

```bash
sudo k3s kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops defense stop
```

## 4. Evidence

Keep, in a private folder named with the date, encrypted, with a SHA-256 list:

1. The incidents of the area Defesa and the audit of the backoffice.
2. The logs of the API, worker, edge and system for the hours around it. They
   rotate: take them first.
3. The list of clients of the defence, from the server. It holds addresses, so it
   is personal data: only for this incident, deleted with it. Take it before you
   turn the defence off, which forgets it.
4. Versions: release running, digests, settings digests of both servers.
5. Messages of the attacker, screens, hours, and what you did.

Copy, never move. Do not edit a file after its hash. Extended log retention needs
the recorded case that [retention](security-privacy.md) asks for.

## 5. Communication

**Was personal data affected?** Seen, copied, changed, lost or made unavailable by
somebody who should not. If yes, and it may cause relevant risk or harm (sensitive
data, minors, elderly people, money, credentials, professional secrecy, large scale), the law asks for communication.

| To | Term | How |
|---|---|---|
| ANPD | 3 working days from knowing that personal data was affected | [Electronic form](https://www.gov.br/anpd/pt-br/canais_atendimento/agente-de-tratamento/comunicado-de-incidente-de-seguranca-cis); what is missing may follow within 20 working days |
| The people affected | The same 3 working days | Directly, in plain words. Many accounts keep only a hash of the e-mail: for them a notice in the app and on the site. Then declare to the ANPD that it was done; the lawyer confirms the term and how long the notice stays |
| Partners: stores, payment provider, companies with a contract | As the contract says | Their security contact |
| Police | When there was a crime | Report with the evidence list |

Source: Regulation of Resolution CD/ANPD 15/2024. Small companies may have the
terms doubled; count on three days until a lawyer confirms it.

What the message to people says: what happened and when, which data, the risks,
what was done, what the person should do, and the contact of the controller.
No guess, no blame, no technical detail that helps a second attack.

**Record every incident with personal data for at least five years**, also the
ones that were not communicated, with the reason for not communicating: date,
data and people affected, risk, measures, communication.

## 6. After it

Within a week, one page: what happened, what was noticed first and by whom, what
helped, what was missing, and at most three changes with a date. Then set the
defence back to its usual mode, delete the temporary rules at the edge, and
delete the evidence that has no purpose any more.

## 7. Table exercise

Twice a year, 30 minutes, nothing is touched. Read one card, say aloud what you
would do, and open the pages you would need. Write down what was hard to find.

1. Friday, 23:00: a notice says that readers are being refused and the site is
   slow.
2. A message shows a screen of the backoffice that only you should see.
3. A provider says that a key of yours is on a public page.
4. The first server does not answer, and a message asks for money.
5. A person writes that they see the photo of another person in their account.
