# Forms, refusals and waiting

One rule for every form that signs a person up, signs them in, sells or gives
something: the app, the API console, Revendas, Pauta and Empresas.

## B-BR-FORM-01 A form explains the mistake where it happened

- **Check first.** What the client can know is wrong is not sent: empty
  required fields, a value outside the format the server accepts, a missing
  acceptance. The message names the accepted format and gives an example. It
  sits under its field, is announced to screen readers and leaves when the
  person corrects the field. The first wrong field gets the focus on the web.
  A message that appears while a button is being pressed waits for the click to
  end, so it never moves the button from under the pointer.
- **The client only hints.** It is never stricter than the server for a value
  people really use, and the server validates everything again.
- **One message per cause.** A wrong value, a taken value, a used or expired
  code, a limit, an outage and a lost connection are different messages, and
  each says what to do next. A limit shows the server's own wait
  (`Retry-After`) in minutes. Codes such as `account.bad-body` never reach the
  person.
- **Waiting is visible and ends.** A request shows that it is running, blocks a
  second click and stops at a time limit. What was typed stays after a failure
  that is not about it.
- **A retry never repeats the effect.** Payment, purchase confirmation and
  invitation answers reuse their operation while its result is unknown. A form
  without that protection does not retry by itself.
- **An outage is not a refusal.** A server failure answers 503, never 401: the
  client would end a valid session. The app deletes its saved session and
  account key only after a real refusal.

## B-BR-FORM-02 Terms are read and accepted before the account is used

The developer workspace needs an explicit acceptance: a visible, required,
unchecked box next to the terms. The page lays the terms out in titled items
without changing a word, because the server records the hash of that exact
text. If the text changed while the form was open, the box is cleared and the
new text is shown.

Shared checks: `AccountInput` (Android), `developer-web/static/assets/console-forms.js`
(API console). Server mapping: `account/adapters/http` `fail` and
`cmd/api/session_owner.go`.
