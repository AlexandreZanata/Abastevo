# Photo storage: the own one or an external service

The private files (price photos, driver photos, help report attachments, documents of
stations and companies) are in the own storage of the primary, bucket
`abastevo-dev-photos`. This page moves them to an external S3-compatible service, and
back. Rules: [B-BR-M07](../security/media-location-policy.md) and
[ADR-037](../decisions/037-external-photo-storage.md).

**While the Secret `abastevo-object-storage` does not exist, nothing here is in use.**

| | Secret | Read by |
|---|---|---|
| Prepare | `abastevo-object-storage-candidate` | the Job [`storage-copy-job.yaml`](../../infra/k8s/staging/jobs/storage-copy-job.yaml) only |
| In use | `abastevo-object-storage` | API and worker, when their pod starts |

Both have the keys `ANPFUEL_STORAGE_ENDPOINT`, `_BUCKET`, `_REGION`, `_ACCESS_KEY_ID`
and `_SECRET_ACCESS_KEY`. All five or none: with a part of them the API does not start.

## When it is worth it

The first of these:

- the driver photos reach 5 GB. Prepare at 2 GB. Each byte exists about twelve times
  on the disk of the primary (live, 7 daily and 4 weekly copies), so 5 GB take 60 GB;
- the storage program comes near its memory limit;
- the copy to the second server no longer ends within its two minutes;
- photos must survive the loss of the primary, at any size.

Price photos do not count for the size: they live one day. They bring seven or eight
requests each. A driver photo is read at the service each time somebody sees it,
because the API lets nobody keep it: when comparing prices, count views and outgoing
traffic, not only gigabytes. Stronger compression comes first; it delays this day.

## Prepare

Days before. Nothing in this part changes what is in use.

1. **Privacy.** The public privacy notice names the service and its country, and the
   owner accepted the contract about personal data.
2. **Release and manifests.** Both servers run a release with `ops storage`, and have
   [`storage-networkpolicy.yaml` and `api-deployment.yaml`](../../infra/k8s/staging/README.md#render-and-compare)
   of it. Applying them restarts the API once and changes nothing else without the
   Secret. A release alone does not bring them, and without them the Secret of the
   switch has no effect. On both servers this prints `10`:

   ```sh
   kubectl -n abastevo-temp get deployment abastevo-temp-api -o json \
     | jq '[.. | .secretKeyRef? | select(.name? == "abastevo-object-storage")] | length'
   ```

3. **Bucket, rules and key**, by the owner: [infra/object-storage](../../infra/object-storage/README.md).
4. **Candidate**, as root on **both** servers. `candidate.env` has the five lines
   `NAME=value`, is typed on the server and leaves at once:

   ```sh
   umask 077; nano candidate.env
   kubectl -n abastevo-temp create secret generic abastevo-object-storage-candidate --from-env-file=candidate.env
   shred -u candidate.env
   ```

5. **Check from both servers.** Render the Job
   ([render](../../infra/k8s/staging/README.md#render-and-compare)) into
   `storage-copy.json`, then:

   ```sh
   jq '.metadata.name = "abastevo-storage-check" | .spec.template.spec.containers[0].args = ["check"]' \
     storage-copy.json | kubectl create -f -
   kubectl -n abastevo-temp logs -f job/abastevo-storage-check
   kubectl -n abastevo-temp delete job abastevo-storage-check
   ```

   Go on with `the storage can be used`. A line `FAIL` says what to correct; a line
   `look` is a thing that the service does not show and a person confirms in its
   console. The check leaves nothing behind; if it could not delete its files, it says
   their names.
6. **Dry run**, on the primary, while the product runs. The Job as it is compares
   and copies nothing. It ends with an error that counts the files still to copy.
   `a file is outside of the prefixes of the product` means that somebody put one there
   by hand: find it with `mc ls` (step 7 of the switch) and take it away first.

   ```sh
   kubectl create -f storage-copy.json
   kubectl -n abastevo-temp logs -f job/abastevo-storage-copy
   kubectl -n abastevo-temp delete job abastevo-storage-copy
   ```

## Switch

Choose a quiet hour. From step 2 to step 5 the edge answers writes with 503 and
`Retry-After`, and the app sends its contributions again. The second server goes on
answering stations, prices and the map. Accounts, photos, signed reads and the
backoffice wait. With few files the restart takes longer than the copy.

1. Both servers: `systemctl stop abastevo-deploy-agent.timer`, then
   `systemctl is-active abastevo-deploy-agent.service`. Go on with `inactive` or
   `failed`. `activating` is a release that is being installed, which would start the
   API again in the middle: wait and ask again.
2. Both servers: `abastevo-replica hold`. Then the primary, where the storage program
   keeps running:

   ```sh
   kubectl -n abastevo-temp scale deployment/abastevo-temp-api --replicas=0
   kubectl -n abastevo-temp wait --for=delete pod -l app=abastevo-temp-api --timeout=90s
   ```

3. **Copy**, on the primary:

   ```sh
   jq '.spec.template.spec.containers[0].args = ["copy"]' storage-copy.json | kubectl create -f -
   kubectl -n abastevo-temp logs -f job/abastevo-storage-copy
   ```

   Go on **only** with `0 missing, 0 different, 0 extra`. The command reads every file
   back and compares it. It can be repeated: delete the Job and create it again, and
   it copies only what is missing. *Extra* means files that were deleted here after an
   earlier copy; the target is not in use, so empty it and copy again.
4. **Both** servers, the same content under the name that is in use:

   ```sh
   kubectl -n abastevo-temp get secret abastevo-object-storage-candidate -o json \
     | jq '{apiVersion, kind, type, data, metadata: {name: "abastevo-object-storage", namespace: .metadata.namespace}}' \
     | kubectl create -f -
   ```

5. The primary, then both:

   ```sh
   kubectl -n abastevo-temp scale deployment/abastevo-temp-api --replicas=1
   kubectl -n abastevo-temp rollout status deployment/abastevo-temp-api --timeout=180s
   abastevo-replica unhold       # both servers
   ```

   Second server: `kubectl -n abastevo-temp rollout restart deployment/abastevo-temp-api`.
   `abastevo-replica settings` is equal on both.
6. **Accept.** First, on both servers, the API itself says which storage it uses:

   ```sh
   kubectl -n abastevo-temp exec deploy/abastevo-temp-api -c api -- /ops storage check
   ```

   It names the bucket of the service and ends with `the storage can be used`. With
   `the external storage is not set` the product still uses the own storage, where the
   rest of this step passes too: **do not do step 7**, look at step 2 of the
   preparation.

   Then a driver photo from before opens. A price contribution with a photo
   reaches the review and the photo opens there. A new driver photo is published and
   then removed. The worker's log has no storage error. If something fails, use the
   [way back](#way-back) now.
7. **Within the same hour, empty the old storage** on the primary. Nothing deletes
   there any more: a photo that its owner removes would stay in the old copy.

   ```sh
   kubectl -n abastevo-temp exec deploy/abastevo-temp-storage -- env MC_CONFIG_DIR=/tmp/abastevo-mc \
     mc rm --recursive --force owned/abastevo-dev-photos/ >/dev/null
   kubectl -n abastevo-temp exec deploy/abastevo-temp-storage -- env MC_CONFIG_DIR=/tmp/abastevo-mc \
     mc ls --recursive owned/abastevo-dev-photos/ | wc -l     # 0
   ```

   Within two minutes the second server has none either. The program keeps running,
   empty: it is the way back.
8. Delete the candidate Secret on both servers and the Job on the primary, and start
   `abastevo-deploy-agent.timer` on both.

The [backups](backup.md#photos-in-an-external-storage) from before still have the
driver photos of their day, and leave within 35 days.

## Way back

The same steps with the direction changed.

1. Steps 1 and 2 of the switch. Create the candidate Secret on both servers from the
   one in use, if it is gone (the command of step 4 with the names exchanged).
2. Empty the old storage, when step 7 was not done yet. Otherwise what was deleted
   since the switch would come back.
3. Copy with `["copy", "--reverse"]`. Again only `0 missing, 0 different, 0 extra`.
4. Delete `abastevo-object-storage` on both servers. Then steps 5 and 6, where the
   check must now answer `the external storage is not set`. With any other answer the
   service is still in use: do not empty its bucket.
5. Empty the bucket of the service within the same hour, and delete its key when it
   is not used again.

**Going back to a release without this page** needs the way back first. That release
does not know the new variables: it would use the own storage, empty, and every photo
would be missing.

## Later

- **New key.** Create the second key at the service, change the Secret on both servers,
  restart the API on both, then delete the first key.
- **Service out of reach.** Prices, stations and the map do not need it. Photos and
  the contributions with a photo wait. The worker repeats deletions, and tries a
  verification five times in 45 minutes: a photo that misses all five is not verified
  later. The check in step 6 of the switch says whether the address, the key or a
  right is the problem. An outage longer than a day leaves photos past their deadline:
  that is a [policy violation](../security/media-location-policy.md) to report, and
  the rules of the bucket still erase them.
- **Company documents** in `org/` expire after one day, here and there. Before a
  product keeps them longer, that rule has to leave both places.
