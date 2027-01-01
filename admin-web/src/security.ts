// The optional second factor of the person signed in (B-BR-BO-60..66). The
// secret and the recovery codes are shown once and leave with the view.

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { node } from './dom.js';

export const SECURITY_PATH = '/admin/security/';
const FACTOR = '/v1/admin/second-factor';

interface Factor { state: string; recovery_codes_left: number }
interface Enrolment { secret: string; otpauth_uri: string; recovery_codes: string[] }

export class SecurityView {
  // False while the server does not have the feature: no menu entry, no page.
  available = false;
  private generation = 0;
  private enrolling = false;
  private busy = false;

  constructor(private readonly api: AdminApi) {
    node('security-start-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.start();
    });
    node('security-code-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.submit();
    });
  }

  async probe(): Promise<void> {
    try {
      const factor = await this.api.read<Factor>(FACTOR);
      this.available = typeof factor?.state === 'string';
    } catch {
      this.available = false;
    }
  }

  signOut(): void {
    this.available = false;
    this.leave();
  }

  leave(): void {
    ++this.generation;
    this.busy = false;
    this.enrolling = false;
    this.input('security-key').value = '';
    this.input('security-secret').value = '';
    this.input('security-code').value = '';
    node('security-link').setAttribute('href', '#');
    for (const id of ['security-status', 'security-error', 'security-recovery']) node(id).textContent = '';
    for (const id of ['security-start-form', 'security-enrolment', 'security-code-form', 'security-codes']) node(id).hidden = true;
  }

  async load(): Promise<void> {
    await this.run(async (current) => {
      const factor = await this.api.read<Factor>(FACTOR);
      if (current()) this.show(factor);
    });
  }

  private show(factor: Factor): void {
    const active = factor.state === 'ACTIVE';
    node('security-status').textContent = active
      ? `Ativada. Restam ${factor.recovery_codes_left} códigos de recuperação. Para desativar, informe um código.`
      : 'Desativada. A sua chave sozinha abre o painel.';
    node('security-start-form').hidden = active;
    node('security-code-form').hidden = !active;
    node('security-submit').textContent = 'Desativar';
  }

  private async start(): Promise<void> {
    const key = this.input('security-key').value;
    if (key.trim() === '') return;
    await this.run(async (current) => {
      this.input('security-key').value = '';
      const enrolment = await this.api.send<Enrolment>(FACTOR, { key }, crypto.randomUUID());
      if (!current()) return;
      this.enrolling = true;
      this.input('security-secret').value = enrolment.secret.replace(/(.{4})(?=.)/g, '$1 ');
      node('security-link').setAttribute('href', enrolment.otpauth_uri);
      node('security-status').textContent = 'Adicione a chave no autenticador e confirme com o código que ele mostrar.';
      node('security-start-form').hidden = true;
      node('security-enrolment').hidden = false;
      node('security-recovery').textContent = enrolment.recovery_codes.join('\n');
      node('security-codes').hidden = false;
      node('security-code-form').hidden = false;
      node('security-submit').textContent = 'Confirmar';
    });
  }

  private async submit(): Promise<void> {
    const code = this.input('security-code').value.replace(/\s/g, '');
    if (code === '') return;
    await this.run(async (current) => {
      this.input('security-code').value = '';
      if (!this.enrolling) {
        await this.api.send<void>(`${FACTOR}/disable`, { code }, crypto.randomUUID());
        const factor = await this.api.read<Factor>(FACTOR);
        if (current()) this.show(factor);
        return;
      }
      await this.confirm(code);
      if (current()) this.activated();
    });
  }

  // A lost answer does not say whether the factor is on, so the state is read
  // back before the panel calls it a failure.
  private async confirm(code: string): Promise<void> {
    try {
      await this.api.send<void>(`${FACTOR}/confirm`, { code }, crypto.randomUUID());
    } catch (failure) {
      if (isUnauthorized(failure)) throw failure;
      const factor = await this.api.read<Factor>(FACTOR).catch(() => null);
      if (factor?.state !== 'ACTIVE') throw failure;
    }
  }

  // The recovery codes stay on the screen until the person leaves the view.
  private activated(): void {
    this.enrolling = false;
    this.input('security-secret').value = '';
    node('security-link').setAttribute('href', '#');
    node('security-enrolment').hidden = true;
    node('security-code-form').hidden = true;
    node('security-status').textContent = 'Ativada. A partir de agora entrar pede a chave e um código. Guarde os códigos de recuperação antes de sair desta tela.';
  }

  private input(id: string): HTMLInputElement {
    return node<HTMLInputElement>(id);
  }

  // One command at a time, and a late answer never paints on another view nor
  // frees the command of a later visit.
  private async run(command: (current: () => boolean) => Promise<void>): Promise<void> {
    if (this.busy) return;
    const ticket = this.generation;
    const current = (): boolean => ticket === this.generation;
    this.busy = true;
    node('security-error').textContent = '';
    try {
      await command(current);
    } catch (failure) {
      if (current() && !isUnauthorized(failure)) node('security-error').textContent = errorMessage(failure);
    } finally {
      if (current()) this.busy = false;
    }
  }
}
