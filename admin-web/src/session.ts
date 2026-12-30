// Signing in and out, and the invitation that becomes a personal key.

import { ApiError, errorMessage, type AdminApi, type Whoami } from './api.js';
import { node, setAlert } from './dom.js';
import { OVERVIEW_PATH } from './overview.js';

export const LOGIN_PATH = '/admin/login/';
const LOGOUT_REASON = 'admin logout via web panel';

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(id);

// What the rest of the panel does around a session.
export interface Panel {
  navigate(path: string): void;
  // The person is known: what they may open, and their pages.
  enter(session: Whoami): Promise<void>;
  // Nobody is signed in any more.
  leave(): void;
  // The person asked to leave, so nothing of theirs is kept.
  forget(): void;
}

export class Session {
  // A double click would send one code twice.
  private signingIn = false;
  private accepting = false;
  // Raised when the invitation is emptied: a later answer shows nothing.
  private invitation = 0;

  constructor(private readonly api: AdminApi, private readonly panel: Panel) {
    node('login-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.signIn();
    });
    node('invitation-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.accept();
    });
    node('personal-key-use').addEventListener('click', () => {
      input('admin-key').value = input('personal-key').value;
      input('personal-key').value = '';
      node('invitation-result').hidden = true;
      input('admin-key').focus();
    });
    node('logout-button').addEventListener('click', () => void this.signOut());
  }

  // Also called when the server says that the session is over.
  end(): void {
    this.api.clearSession();
    this.clearInvitation();
    this.panel.leave();
    this.panel.navigate(LOGIN_PATH);
  }

  private async signIn(): Promise<void> {
    if (this.signingIn) return;
    const keyInput = input('admin-key');
    const codeInput = input('login-code');
    const codeControl = node('login-code-control');
    setAlert('login-error', '');
    if (keyInput.value.trim() === '') {
      setAlert('login-error', 'Informe a chave de administração.');
      return;
    }
    this.signingIn = true;
    try {
      await this.api.login(keyInput.value, codeInput.value.replace(/\s/g, ''));
    } catch (failure) {
      // Including 401: a wrong key stays on this form with its message.
      setAlert('login-error', errorMessage(failure));
      // An enrolled person keeps the typed key and adds the code.
      const wantsCode = failure instanceof ApiError && (failure.code === 'admin.code-required' || failure.code === 'admin.code-refused');
      codeControl.hidden = !wantsCode;
      codeInput.value = '';
      if (!wantsCode) keyInput.value = '';
      else codeInput.focus();
      return;
    } finally {
      this.signingIn = false;
    }
    keyInput.value = '';
    codeInput.value = '';
    codeControl.hidden = true;
    this.clearInvitation();
    try {
      const session = await this.api.whoami();
      this.header(session);
      await this.panel.enter(session);
    } catch {
      return;
    }
    this.panel.navigate(OVERVIEW_PATH);
  }

  private header({ fingerprint, expiresAt, name }: Whoami): void {
    const person = node('session-fingerprint');
    person.textContent = name === '' ? 'Dono' : name;
    person.setAttribute('title', `Sessão ${fingerprint}`);
    const expiry = node<HTMLTimeElement>('session-expiry');
    expiry.dateTime = expiresAt;
    const time = Date.parse(expiresAt);
    expiry.textContent = Number.isNaN(time) ? '—' : new Date(time).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
  }

  // An employee exchanges the invitation for a personal key, shown only here.
  private async accept(): Promise<void> {
    if (this.accepting) return;
    this.accepting = true;
    const ticket = this.invitation;
    setAlert('invitation-error', '');
    try {
      const accepted = await this.api.acceptInvitation(input('invitation').value.trim());
      if (ticket !== this.invitation) return;
      input('personal-key').value = accepted.key;
      node('personal-key-name').textContent = accepted.name;
      node('invitation-result').hidden = false;
    } catch (failure) {
      if (ticket !== this.invitation) return;
      setAlert('invitation-error', failure instanceof ApiError && failure.status === 401 ? 'Convite inválido, usado ou vencido. Peça um novo ao dono.' : errorMessage(failure));
    } finally {
      this.accepting = false;
      if (ticket === this.invitation) input('invitation').value = '';
    }
  }

  // The key must not stay on the page for the next person (BO-06).
  private clearInvitation(): void {
    ++this.invitation;
    for (const id of ['invitation', 'personal-key']) input(id).value = '';
    for (const id of ['invitation-error', 'personal-key-name']) node(id).textContent = '';
    node('invitation-result').hidden = true;
  }

  private async signOut(): Promise<void> {
    try {
      await this.api.logout(LOGOUT_REASON);
    } catch {
      // Session already gone; still leave.
    }
    this.panel.forget();
    this.end();
  }
}
