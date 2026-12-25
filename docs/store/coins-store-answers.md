# Store answers for Abastevo Coins

What to change in Play Console and in App Store Connect before
[Abastevo Coins](../product/community/coins.md) is turned on. The owner enters
the answers. The Console labels are given as the
[Portuguese form shows them](https://support.google.com/googleplay/android-developer/answer/10787469?hl=pt-BR)
(read 2026-12-23). Every line comes from the code named beside it.

Order: the public [terms](https://abastevo.com.br/regulamento-abastevo-coins/)
and the [privacy policy](https://abastevo.com.br/privacidade/) 1.4 or later are on the
site → the app version with the program is in production → these answers are
sent → the program is turned on.

## Google Play

### 1. Data safety

Play Console → the app → **Conteúdo do app** → **Segurança dos dados** →
**Gerenciar**. Keep every answer that is there
([current answers](play-readiness.md#5-data-safety)) and change only these.

1. **Coleta de dados e segurança**: no change. Data is collected, it is
   encrypted in transit, the account can be deleted at
   `https://abastevo.com.br/excluir-conta/`.
2. **Tipos de dados**: tick one more type, **Atividade em apps → Outras ações**.
   Everything else that the program uses is already ticked.
3. **Uso e processamento de dados**: open these types.

| Tipo de dado | Coletado / compartilhado | Efêmero | Obrigatório ou opcional | Por que é coletado | Why |
|---|---|---|---|---|---|
| **Outras ações** (new) | Coletado; not shared | Não | Os usuários podem escolher | Funcionalidade do app; Segurança, conformidade e prevenção de fraudes; Gerenciamento de contas | Membership, balance, entries, visits and exchanges (`coin_accounts`, `coin_visits`, `coin_ledger`) |
| **Local exato** (change) | Coletado; not shared | Não | Os usuários podem escolher | Funcionalidade do app; **add** Segurança, conformidade e prevenção de fraudes | The photo receipt of a joined driver carries the position. The server uses it in memory and keeps near or far. "Efêmero" stays **Não**, because company trip tracking stores precise positions under the same type |
| **Identificadores do dispositivo e outros** (check) | Coletado; not shared | Não | Os usuários podem escolher | Must include Funcionalidade do app and Segurança, conformidade e prevenção de fraudes | A random installation identifier, stored as SHA-256 (`coin_installations`) |
| **Fotos** (check) | Coletado; not shared | Não | Os usuários podem escolher | Must include Funcionalidade do app and Segurança, conformidade e prevenção de fraudes | People of the team compare the photo with the prices within 24 hours |
| **IDs de usuários** (check) | Coletado; not shared | Não | Os usuários podem escolher | Funcionalidade do app; Gerenciamento de contas; Segurança, conformidade e prevenção de fraudes | The program belongs to an account |

Do not tick **Histórico de compras** or **Outras informações financeiras** for
the coins: they are never bought, sold or exchanged for money. Those two types
stay ticked for Premium purchases and the expense ledger.

4. **Prévia** → compare with the table → **Enviar**. The change goes to review.
   It can restart the review of a release that is waiting, so send it when none
   waits.

### 2. Other declarations

| Page of **Conteúdo do app** | Answer |
|---|---|
| Política de Privacidade | Same address, `https://abastevo.com.br/privacidade/` |
| Permissões de localização | No new permission and no background location. Add one sentence to the text of the feature: "Drivers who join Abastevo Coins send their position once, with a photo they take, to confirm that they are at the station." |
| Classificação do conteúdo | The coins are no gambling, no simulated gambling and no random item: each amount is fixed. No sharing of the current position with other users: the optional guardian title shows days with a visit. Check in the same form that **digital purchases** says yes, because Premium is sold in the app |
| Recursos financeiros | No change: no financial feature. Coins have no money value |
| Anúncios | No change by the coins |

Play asks a loyalty program with a fixed ratio to show the ratio in the app and
in public official terms
([policy](https://support.google.com/googleplay/android-developer/answer/9877032),
"Gamified Loyalty Programs", read 2026-12-23). The rules inside the app and the
terms page do. Amounts and exchange stay a fixed table. A draw or a prize by
position in the ranking would need new terms and another reading of that policy.

## App Store

The iPhone app is not published. The answers belong to its first submission, in
**App Store Connect → the app → App Privacy → Edit**, together with the
[inventory of the iPhone app](../../iosApp/APP_STORE.md#data-inventory-to-reconcile-with-app-store-connect).

| Data type | Collected | Linked to the user | Tracking | Purpose | Why |
|---|---|---|---|---|---|
| **Usage Data → Other Usage Data** (new) | Yes | Yes | No | App Functionality | Membership, balance, entries, visits and exchanges |
| **Location → Coarse Location** (there already) | Yes | Yes | No | App Functionality | The server keeps only near or far of the station. Apple asks to declare Coarse Location when a precise position is coarsened before it is stored ([definitions](https://developer.apple.com/app-store/app-privacy-details/), read 2026-12-23) |
| **Location → Precise Location** | No, for the coins | — | — | — | The position is not kept longer than the request. Another feature may still need it: see the inventory |
| **Identifiers → Device ID** (there already) | Yes | Yes | No | App Functionality | Random installation identifier, stored as SHA-256 |
| **User Content → Photos or Videos** (there already) | Yes | Yes | No | App Functionality | Photo of the board, at most 24 hours |

`iosApp/App/PrivacyInfo.xcprivacy` names the same types. Change both together.

Text for the review notes:

> Abastevo Coins is a free and optional loyalty program. Coins are earned only by
> photographing the public price board of a fuel station. They cannot be bought,
> sold, transferred or exchanged for money. 100 coins add 7 days of the same
> Premium that is sold with in-app purchase. Amounts are a fixed table shown in
> the app and at https://abastevo.com.br/regulamento-abastevo-coins/. There is no
> draw, bet or prize. Apple is not a sponsor of the program.

**Risk to decide before the submission:** guideline
[3.1.1](https://developer.apple.com/app-store/review/guidelines/#in-app-purchase)
says that an app may not unlock functions with a mechanism of its own instead of
in-app purchase. Coins that nobody can buy are a reward and not a sale, but a
reviewer may read it otherwise. If Apple refuses the exchange, the program can
stay readable on the iPhone while the exchange happens in the Android app.
