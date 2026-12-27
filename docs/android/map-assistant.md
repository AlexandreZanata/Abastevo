# Ask an assistant from the map

## B-BR-MAP-ASSIST-01 · Share only after review

An optional Android handoff works with the user's own assistant app.
Abastevo does not sign in to an AI provider. No SDK, API key, location
permission, account access, or new network request is required for this flow.

1. Choose fuel or charging and what matters for the stop. The preview is
   the entire outgoing message. The map's selected municipality is off by
   default. It represents the city selected on the map, not the device.
   A city change closes the sheet. Consent expires on each send or copy
   attempt, including an unavailable app.
2. Choose [ChatGPT](https://play.google.com/store/apps/details?id=com.openai.chatgpt),
   [Gemini](https://play.google.com/store/apps/details?id=com.google.android.apps.bard),
   or [Claude](https://play.google.com/store/apps/details?id=com.anthropic.claude)
   to target its Android package. Other opens the Android chooser. Only the
   explicit share button starts an [ACTION_SEND text/plain handoff](https://developer.android.com/training/sharing/send).
   Installed apps may decline shared text. There is no automatic fallback.
   Explicit copy puts that same text on the system clipboard, marked sensitive.
   Other apps or devices may access clipboard data. The chosen app may keep
   the message under its own policy and use permissions it already has.
3. Only localized question templates and an optional checked city can leave.
   No coordinates, map pins, UUIDs, recent trips, search history, prices,
   account, or pasted text enter the outgoing message. Abastevo never reads
   the clipboard. It keeps this sheet's drafts in memory and does not log
   or persist them. Closing the sheet discards its state.

## BUC-MAP-ASSIST-01 · Check a suggestion locally

While stopped, paste just the line `ABAST: Posto Aurora` or type a name
in the reply field. A local lookup accepts a bounded single line, never a
URL, command, coordinate pair, or route. It takes the punctuation of real
station names, such as "J. S. Petróleo", "Posto A/B, Centro" and "Posto D+".
The sheet drops blanks and line breaks around the pasted text; a break in
the middle is refused. It matches station names and
registered names without accents or case. Up to five matching map pins for
the selected service appear, exact matches first. The result list uses
only current map data. It cannot verify assistant claims about opening
hours, facilities, availability, or prices. Similar names can refer to
different places.

The map loads only the pins nearest to its centre, so an empty list does not
mean that the station does not exist. In that case the sheet offers the
regular station search of the selected city. Only that tap sends the checked
name, as typing it in the map search field would. A final dot or comma is
left out, because that search compares names literally. The results open as a list
even when one station matches, and the driver picks it. Most registered names
have no accents, so a name that finds nothing is searched once more without them.

Only tapping a current match selects the existing pin by UUID and opens
its station details. Review the address before requesting a route with the
normal map controls. No result can request or start guidance. The action
and sheet disappear while guidance starts, runs, or shows arrival.
