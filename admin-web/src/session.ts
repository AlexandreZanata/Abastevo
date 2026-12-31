// Signing in and out, the end of a session, and the invitation that becomes a
// personal key.

import { ApiError, errorMessage, type AdminApi, type Whoami } from './api.js';
import { node, setAlert } from './dom.js';
import { OVERVIEW_PATH } from './overview.js';

export const LOGIN_PATH = '/admin/login/';
const LOGOUT_REASON = 'admin logout via web panel';
// The idle limit of the server is 30 minutes (ADM-05).
const IDLE_MINUTES = 30;
const WARN_MINUTES = 25;
const MINUTE = 60_000;

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(id);
const press = (id: string): HTMLButtonElement => node<HTMLButtonElement>(id);
const hour = (time: number): string => (Number.isNaN(time) ? '—' : new Date(time).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' }));

// What the rest of the panel does around a session.
export interface Panel {
  navigate(path: string): void;
  // A page of the panel, whoever is signed in.
  known(path: string): boolean;
  // The person signed in may open it.
  opens(path: string): boolean;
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
  // The key was accepted, and the panel is not open yet.
  private entering = false;
  // The page to open after the sign-in, in memory only (BO-110).
  private wanted = '';
  private quiet: ReturnType<typeof setTimeout> | undefined;
  // The absolute limit of the session.
  private ends = Infinity;
  private leaving: Promise<void> = Promise.resolve();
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
    node('logout-button').addEventListener('click', () => this.signOut());
    node('logout-retry').addEventListener('click', () => {
      if (!node('logout-warning').hidden) this.leaving = this.confirmSignOut();
    });
    node('session-continue').addEventListener('click', () => void this.stay());
    window.addEventListener('pagehide', () => this.forgetSignOut());
  }

  // The page that the address asks for, before the sign-in or after a refusal.
  remember(): void {
    const { pathname, search } = window.location;
    if (this.panel.known(pathname)) this.wanted = pathname + search;
  }

  // The server used the session: its idle time starts again.
  used(): void {
    this.rest();
    const idle = Date.now() + IDLE_MINUTES * MINUTE;
    this.quiet = setTimeout(() => {
      // A computer that slept is told late.
      const end = Math.min(idle, this.ends);
      node('session-warning-text').textContent = `Painel sem uso. A sessão ${end > Date.now() ? 'termina' : 'terminou'} às ${hour(end)}.`;
      node('session-warning').hidden = false;
    }, WARN_MINUTES * MINUTE);
  }

  // The server says that the session is over.
  expire(): void {
    if (this.entering) return;
    this.remember();
    this.close('Sua sessão terminou. Entre de novo para continuar.');
  }

  // Back to the login page, with nobody signed in.
  close(message = ''): void {
    this.api.clearSession();
    this.rest();
    this.clearInvitation();
    this.panel.leave();
    this.panel.navigate(LOGIN_PATH);
    setAlert('login-status', message);
  }

  private rest(): void {
    clearTimeout(this.quiet);
    node('session-warning').hidden = true;
  }

  private async stay(): Promise<void> {
    if (press('session-continue').disabled) return;
    press('session-continue').disabled = true;
    try {
      await this.api.whoami();
    } catch (failure) {
      node('session-warning-text').textContent = errorMessage(failure);
    } finally {
      press('session-continue').disabled = false;
    }
  }

  private async signIn(): Promise<void> {
    if (this.signingIn) return;
    const keyInput = input('admin-key');
    const codeInput = input('login-code');
    const codeControl = node('login-code-control');
    setAlert('login-error', '');
    setAlert('login-status', '');
    if (keyInput.value.trim() === '') {
      setAlert('login-error', 'Informe a chave de administração.');
      return;
    }
    this.signingIn = true;
    try {
      // The answer of a sign-out empties the cookie, so it must come first.
      await this.leaving;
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
    this.forgetSignOut();
    const session = await this.whoEntered();
    if (session === null) {
      this.close();
      setAlert('login-error', 'A chave foi aceita, mas o painel não abriu. Tente de novo em instantes.');
      return;
    }
    this.header(session);
    await this.panel.enter(session);
    if (!this.api.hasSession()) return;
    const { wanted } = this;
    this.wanted = '';
    this.panel.navigate(wanted !== '' && this.panel.opens(wanted.split('?')[0] ?? '') ? wanted : OVERVIEW_PATH);
  }

  private async whoEntered(): Promise<Whoami | null> {
    this.entering = true;
    try {
      return await this.api.whoami().catch(() => this.api.whoami());
    } catch {
      return null;
    } finally {
      this.entering = false;
    }
  }

  private header({ fingerprint, expiresAt, name }: Whoami): void {
    const person = node('session-fingerprint');
    person.textContent = name === '' ? 'Dono' : name;
    person.setAttribute('title', `Sessão ${fingerprint}`);
    this.ends = Date.parse(expiresAt) || Infinity;
    const expiry = node<HTMLTimeElement>('session-expiry');
    expiry.dateTime = expiresAt;
    expiry.textContent = hour(Date.parse(expiresAt));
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

  // The pages empty at once: who leaves does not wait for the network.
  private signOut(): void {
    if (!this.api.hasSession()) return;
    this.leaving = this.confirmSignOut();
    this.wanted = '';
    this.panel.forget();
    this.close();
  }

  private async confirmSignOut(): Promise<void> {
    press('logout-retry').disabled = true;
    try {
      await this.api.logout(LOGOUT_REASON);
      node('logout-warning').hidden = true;
    } catch {
      node('logout-warning').hidden = false;
    } finally {
      press('logout-retry').disabled = false;
    }
  }

  private forgetSignOut(): void {
    this.api.forgetLogout();
    node('logout-warning').hidden = true;
  }
}
