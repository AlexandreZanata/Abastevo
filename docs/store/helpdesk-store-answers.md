# Store answers for help reports

What to declare in Play Console before a build with
[help reports](../product/helpdesk.md) reaches users. The owner enters the
answers. Nothing was sent to a store and the Console was not opened. The labels
are those of the
[Portuguese help page](https://support.google.com/googleplay/android-developer/answer/10787469?hl=pt-BR)
(read 2026-12-24).

Order: the [privacy policy](https://abastevo.com.br/privacidade/) 1.5 and the
[terms](https://abastevo.com.br/termos/) describe report files → these answers
are sent → the app version with help reports goes to production. A push to
`main` publishes to Play, so send the answers before that merge.

## Google Play

### 1. Data safety

Play Console → the app → **Conteúdo do app** → **Segurança dos dados** →
**Gerenciar**. Keep every answer that is there
([current answers](play-readiness.md#5-data-safety)) and change only these.

1. **Coleta de dados e segurança**: no change. Data is collected, it is
   encrypted in transit, the account can be deleted at
   `https://abastevo.com.br/excluir-conta/`.
2. **Tipos de dados**: tick two more types, **Mensagens → Outras mensagens no
   app** and **Fotos e vídeos → Vídeos**.
3. **Uso e processamento de dados**: open these types.

| Tipo de dado | Coletado / compartilhado | Efêmero | Obrigatório ou opcional | Por que é coletado | Why |
|---|---|---|---|---|---|
| **Outras mensagens no app** (new) | Coletado; not shared | Não | Os usuários podem escolher | Funcionalidade do app | Category, title, messages and answers of a help report (`helpdesk_reports`, `helpdesk_messages`) |
| **Vídeos** (new) | Coletado; not shared | Não | Os usuários podem escolher | Funcionalidade do app | Screen recordings the person chooses to send (MP4, up to 90 seconds and 20 MB) |
| **Fotos** (check) | Coletado; not shared | Não | Os usuários podem escolher | Must include Funcionalidade do app | Screenshots and pictures attached to a report. Kept longer than a price photo: 30 days after the report closes, 180 days at most |
| **Diagnóstico** (change) | Coletado; not shared | Não | Os usuários podem escolher | Keep Análise; **add** Funcionalidade do app | A report opened in the app carries app version, system version and device model |
| **Nome** and **IDs de usuários** (check) | Coletado; not shared | Não | Os usuários podem escolher | Must include Funcionalidade do app | Support sees the public name; a report belongs to an account |

Do not tick **Arquivos e documentos** for help reports: only JPEG pictures and
MP4 recordings are accepted. **Identificadores do dispositivo e outros** does
not change: the device model is not an identifier.

4. **Prévia** → compare with the table → **Enviar**. The change goes to review.
   It can restart the review of a release that is waiting, so send it when none
   waits.

**The owner decides: sound.** A recording made with the phone's recorder can
carry microphone sound, and the server accepts it. The table declares it as
**Vídeos** only, because the person sends a video file and the app itself
records no sound. The stricter answer also ticks **Arquivos de áudio →
Gravações de voz ou som** (collected, not shared, optional, Funcionalidade do
app). The privacy policy already says that such a recording may have sound.

### 2. Other declarations

| Page of **Conteúdo do app** | Answer |
|---|---|
| Política de Privacidade | Same address, `https://abastevo.com.br/privacidade/` |
| Permissões de fotos e vídeos | Nothing to declare: files are chosen in the system picker and the manifest asks for no media permission |
| Serviços em primeiro plano | Nothing for a build without in-app recording. Before a build that records the screen reaches `main`: declare `mediaProjection` (`FOREGROUND_SERVICE_MEDIA_PROJECTION`) with a video and have it accepted (B-BR-HELP-09). The released manifest does not declare it |
| Classificação do conteúdo | No change: a report is read by its author and the support team, not by other users |
| Anúncios | No change |

## App Store

The iPhone app has no help reports, so **App Privacy** does not change for them.
When it gets them, declare **User Content → Customer Support** and **Photos or
Videos**, and **Diagnostics**, linked to the user, for App Functionality, and
change `iosApp/App/PrivacyInfo.xcprivacy` with it.
