# ADR-029: Push delivery from our server through Firebase Cloud Messaging

Supersedes the OneSignal choice in
[notification content](../product/notification-content.md) (2026-10-13).

The owner chose on 2026-12-18 to send push messages directly from the API
and worker on the VPS through the Firebase Cloud Messaging HTTP v1 API. No
push vendor sits between our server and Google. OneSignal was dropped for
three reasons:

- it is a hosted service and cannot run on our VPS;
- on Android it still needs a Firebase project and its service-account key;
- since 2026-10-01 its free mobile push stops at 1,000 monthly active users
  per organization, and above that it charges per active user.

FCM itself has no per-user price.

- Our server decides who is told what: rules, texts, timing and retries stay
  in the modular monolith ([ADR-005](005-modular-monolith-and-postgresql.md)).
  Google only delivers. Nothing in a push payload identifies a person.
- The Firebase project exists only to issue the server key and the Android
  client identifiers. The app uses `firebase-messaging` with manual
  initialization, auto-init off and no Analytics, Crashlytics or other
  Firebase product.
- The server key is a service-account JSON key held only on the VPS: a
  mounted file, or a base64 value in the runtime secret where secrets arrive
  as environment variables. It never enters Git, the APK or logs. Without it,
  the push schedule stays off and the rest of the backend is unaffected.
- The first use is the new ANP week notice
  ([B-BR-NOTIF-07](../product/notifications.md#b-br-notif-07-new-anp-week-notice)).
  It goes to one FCM topic and carries no device data. Account-targeted push
  (PRM11–PRM14) will use this sender with the token registry of the alerts
  module and needs its own rules first.
