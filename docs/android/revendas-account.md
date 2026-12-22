# Account deletion and Abastevo Revendas

B-BR-REV-ANDROID-DELETE-01. On the account deletion request only, a 409 response with the exact code `account.revendas_renewal` means that the account remains open until renewal has been turned off. Show instructions to open the Revendas store area, choose Manage subscription and then Cancel subscription. Ask the subscriber to wait for confirmation before retrying account deletion. No payment link or automatic retry belongs on this screen.

B-BR-PAUTA-ANDROID-DELETE-01. The code `account.pauta_renewal` follows the same rule and names the Abastevo Pauta page.

Keep the signed-in account, recovery key and private queue available under existing session rules. Successful deletion and genuine authentication denials still follow their existing erasure rules. An unrelated endpoint or HTTP status cannot show these subscription instructions. Backend messages and payment details never appear on the Android screen.
