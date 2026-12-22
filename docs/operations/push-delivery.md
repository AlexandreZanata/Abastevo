# Push delivery

Rule: [B-BR-NOTIF-07](../product/notifications.md#b-br-notif-07-new-anp-week-notice).
Decision: [ADR-029](../decisions/029-push-delivery-from-the-vps-through-fcm.md).
App side: [New ANP week push](../android/anp-week-push.md).

The worker checks every 15 minutes for a newly published ANP week and sends
one FCM data message to topic `anp_week`. Google only delivers it; the
devices decide the alert. The server stores no device data. Table
`anp_week_notices` keeps one row per week and its state.

## Set up (owner, once)

1. **Firebase project.** In the [Firebase console](https://console.firebase.google.com/)
   create a project (Analytics off) or reuse the app's Google Cloud project.
2. **Android app.** Add an Android app with package `com.abastevo`. Skip the
   `google-services.json` download and the SDK steps; the build takes the
   values directly. From *Project settings → General*, copy the App ID,
   Project ID, Web API key and Project number into these repository variables
   (GitHub → Settings → Secrets and variables → Actions → Variables):
   `ANPFUEL_FIREBASE_APP_ID`, `ANPFUEL_FIREBASE_PROJECT_ID`,
   `ANPFUEL_FIREBASE_API_KEY` and `ANPFUEL_FIREBASE_SENDER_ID`.
3. **API key restriction.** In Google Cloud → *APIs & Services →
   Credentials*, restrict that key to Android apps (`com.abastevo` and the
   Play app-signing SHA-1). Limit its APIs to *Firebase Installations API*
   and *FCM Registration API*.
4. **Sender key.** In Google Cloud → *IAM & Admin → Service accounts*, create
   `abastevo-fcm-sender` with only the role *Firebase Cloud Messaging API
   Admin*. Create a JSON key, then move it straight to the VPS (step 5). Never
   put it in Git, chat, a ticket or the APK. Check that *Firebase Cloud
   Messaging API* (V1) is enabled for the project.
5. **VPS.** Add the key to the runtime secret and restart the pod. The key
   never appears in a command line:

   ```bash
   NS=abastevo-temp SECRET=abastevo-temp-secrets KEY=/root/abastevo-fcm-sender.json
   jq -n --rawfile k "$KEY" '{stringData:{ANPFUEL_FCM_SERVICE_ACCOUNT_BASE64:($k|@base64)}}' \
     | kubectl -n "$NS" patch secret "$SECRET" --type=merge --patch-file=/dev/stdin
   kubectl -n "$NS" rollout restart deployment/abastevo-temp-api
   shred -u "$KEY"
   ```

   Compose and other file-based hosts can mount the file instead and set
   `ANPFUEL_FCM_SERVICE_ACCOUNT_FILE`. Set only one of the two variables.
6. **Play Data safety.** Declare *Device or other IDs*: collected, not shared,
   for app functionality, processed ephemerally by Google to deliver
   messages. The privacy policy already describes it (section 3).
7. **Release.** The next Play build after the variables exist includes the
   Firebase values. Older app versions are unaffected.

## Check it

- The worker starts with one `worker.started` line that says
  `"push_configured":true`, and writes no `push.config_issue` warning:

  ```sh
  kubectl -n abastevo-temp logs deploy/abastevo-temp-api -c worker | grep -E 'worker\.started|push\.config_issue'
  ```

- After the first 15-minute check, the newest published week has a row with
  state `baseline`. Nothing is sent for a week that was already out before
  setup.
- When ANP publishes the next week, its row goes `sending` → `sent`.

```sql
SELECT survey_start, survey_end, state, sent_at FROM anp_week_notices ORDER BY survey_end DESC LIMIT 5;
```

## Send a test notice

Return the newest row to `pending`, as the owner role on the VPS database.
The next check, within 15 minutes, sends that week again through the real
path. Devices that already have the week ignore it. The others import it
earlier than their daily sync would, so the test is safe for all users.

```sql
UPDATE anp_week_notices
SET state = 'pending', claimed_at = NULL, sent_at = NULL, updated_at = now()
WHERE survey_end = (SELECT max(survey_end) FROM anp_week_notices) AND state IN ('baseline', 'sent');
```

To see it on a phone, use a Play test build that has not downloaded that
week yet: it schedules the sync within 30 minutes.

## Failures

- **Send failed** (Google unavailable, quota, key revoked): the worker writes a
  `jobs.finished` line with `"job_type":"anp-week-notice"`, `"result":"retry"`
  and the error. The row goes back to `pending` and the job retries. A rejected
  key (`ErrRejected`) keeps failing until the key or role is fixed. Delete the
  key variable to stop the checks.
- **Worker died mid-send:** a `sending` row older than 10 minutes is claimed
  again. A device may get the same week twice and ignores the second.
- **Key rotation:** create the new key, repeat step 5, then delete the old
  key in Google Cloud.
