# Abastevo for the App Store

Prepare the iPhone and iPad app from a single reviewed Git revision. This project does not upload, sign agreements, set prices or submit for review. The app uses com.anpfuel.app. Keep this identifier distinct from the Play application ID. Verify availability in the developer account before reserving a record. The intended primary storefront language is Brazilian Portuguese.

## Candidate metadata

Use the following as editable pt-BR copy. Confirm availability of the name, category and contact channel. Omit any benefit that is disabled in the submitted configuration. See [Apple's product page fields](https://developer.apple.com/help/app-store-connect/reference/app-information/platform-version-information).

| Field | Candidate |
|---|---|
| Name | Abastevo |
| Subtitle | Combustíveis e postos no mapa |
| Category | Navigation |
| Keywords | gasolina,etanol,diesel,gnv,recarga,carro,viagem,economia,abastecimento,consumo |
| Promotional text | Compare o custo de abastecer em dois postos. Informe os litros, o consumo do veículo e os quilômetros extras para ver se o desvio compensa. |
| Privacy | https://abastevo.com.br/privacidade/ |
| Terms | https://abastevo.com.br/termos/ |
| Account deletion | https://abastevo.com.br/excluir-conta/ |
| Help | https://abastevo.com.br/como-usar/ |
| Private contact | https://abastevo.com.br/privacidade/#controlador |

> Veja os preços de combustíveis na sua cidade e compare postos antes de sair. O Abastevo separa os dados semanais da ANP das informações enviadas pela comunidade. Confira a fonte e a data de cada preço.
>
> Calcule se vale a pena rodar mais para abastecer. Informe o consumo do veículo, os litros e a distância extra para ver quanto pode economizar ou gastar a mais.
>
> Escolha sua cidade sem compartilhar sua localização. Explore postos e pontos de recarga no mapa, salve lugares e consulte pesquisas que já baixou. Na garagem, registre abastecimentos e acompanhe os gastos do mês.
>
> Você pode consultar preços sem criar conta. Para colaborar, crie uma conta gratuita. A cobertura varia por região. Confirme o valor e as condições no posto. O Abastevo é um aplicativo independente, sem vínculo com a ANP.

Provide a support page with current operator contact information and iOS-specific instructions. The general help site currently illustrates Android. Supply the required rights, contact, age rating, export-compliance and regional declarations from the actual operator records. Keep personal contact fields and review credentials exclusively in the appropriate private App Store Connect fields.

### Consent editions

Run `python3 scripts/ios_legal_copy.py` from the repository root after reviewing a change to the Portuguese terms or privacy policy. Set the versions in the generator and in `TermsAcceptance` together. The structural test checks the generated JSON against both articles. The release archive check compares the packaged resource to the reviewed file. Before submission, verify both public URLs against those editions, including the update dates, sections and contact links. Check the first-run and Privacy readers offline. Opening or closing a document must leave the checkmark unchanged.

## Data inventory to reconcile with App Store Connect

The [Apple privacy definitions](https://developer.apple.com/app-store/app-privacy-details/) apply to the service and third parties. The [manifest keys](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacycollecteddatatypes/nsprivacycollecteddatatype) mirror these app features. Treat the following as linked to the user for app functionality. The current iOS build has no advertising SDK or cross-app tracking. Audit again for each new integration.

| Data | Retained path and evidence |
|---|---|
| Name, email address | Optional public account name, recovery lookup hash and masked hint. Check mail provider retention. |
| User ID, device ID | Account and contributor IDs, provider subjects, bound installation public key and cloud devices. |
| Coarse location | Chosen city and region attached to public contributions, regional discussion or saved alert rules. |
| Photos or videos | Optional posted profile picture, private evidence, expense receipts and company submissions. A local garage photo stays local. |
| Other user content, customer support | Price submissions, posts, comments, suggestions, moderation reports and appeals. |
| Purchase history | Subscription transactions submitted for account verification. Inspect sandbox renewal, revocation and restore. |
| Other financial information | Driver-entered earnings, expenses and purchases when shared with the service. App Store payment credentials are handled by Apple. |

Cross-check the [service inventory](../docs/security/privacy-notice.md), [app policy](https://abastevo.com.br/privacidade/) and an Xcode privacy report from the final signed archive. The nearby query sends coordinates for real-time results. Check reverse-proxy logging, request retention, location-derived evidence, MapKit and any third-party processing before finalizing precise location and search history answers. GPS samples for local navigation and personal shifts are distinct from server records. Verify that no retained exact location, additional diagnostics, analytics, advertising or training uses exist beyond the declared flows. Update the manifest and store answers together if the audit finds any.

## Distribution gates

1. Verify the selected SDK against [Apple's upload requirements](https://developer.apple.com/news/upcoming-requirements/). Build and run the UI suite from the submitted revision. Verify both size classes, increased text, VoiceOver, rotation, light and dark mode, denied permissions and airplane mode. Use [Apple's screenshot sizes](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications) and only app-owned, authorized demo content. Reject screenshots showing test controls, private data, alerts or incomplete maps.
2. Configure the real Apple team, App ID, distribution identity and provisioning profile for Sign in with Apple and Associated Domains. Confirm Google iOS configuration and backend token audiences. Test login, account linking, key recovery, deletion and reinstall on hardware. Use the [signed app association procedure](README.md#universal-links-on-the-signed-build) and verify fresh installs from Safari.
3. Verify the production service origin, HTTPS, contact availability, public feeds, abuse reporting, blocking and moderation. Check background location and voice only during an explicit activity. Check the system location indicator, locking the phone, low power mode, ending guidance and ending shifts. Confirm notification permission, delivery, tap targets, and privacy after logout.
4. Configure any subscription group, products, trial, server verification and server notifications in the developer account and backend. Exercise purchase, pending approval, renewal, cancellation, refund, restore, switching accounts and loss of access with sandbox accounts. Never quote a Play price on iOS. Check that any displayed plan shows its actual period, renewal price, terms, privacy and management route.
5. Retain the signed archive and symbols privately. Compare entitlements and identity with the profile, run Organizer validation, then perform internal testing only under separate release authorization. Confirm the build number is unused. Never infer a distribution-ready archive from a simulator run or an unsigned build.

## Draft review notes

Select a city and download the weekly survey, then open Explore, Stations and Map. Compare a fill-up with Simulate and change the extra distance to check the net result. The app permits public price checks without login. Location can be skipped. Enable a price notification only after choosing it. Open the profile for vehicles, account and privacy. A reviewer account is needed for contributions and signed cloud features. Supply controlled test access and instructions for organization features separately. Explain the scope of location use while navigating and during opted-in driver activities. Keep a safe test environment available throughout review.

The iOS workflow runs testStoreDeviceScreens on iPhone 17 Pro Max and on a 13-inch iPad. In the ios-screens and ipad-screens artifacts, find the store-01-explore, store-02-stations and store-03-history attachments by name in manifest.json. Review each screen at full resolution and verify its dimensions, format and lack of transparency before considering it for the listing. The attachments stay in GitHub Actions for seven days. The workflow has no App Store submission step.

Extract the two artifacts from the same passing revision. Run `python3 scripts/ios_store_screens.py --iphone /path/to/ios-screens --ipad /path/to/ipad-screens --zip /private/path/screens.zip` from the repository root. It checks the portrait size, PNG structure, transparency, compression and attachment status. It preserves original bytes and excludes the deliberately offline station detail. Check every candidate for legibility and rights before publication. The compact phone evidence is separate and exercises the savings controls with accessibility text.
