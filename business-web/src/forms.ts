import { type ApiError } from './api.js';

// Local rules and wording shared by the sign-in, company and invitation forms.
// Each rule mirrors the server, which stays the authority: it only answers
// before a request the server would refuse.

// account/domain/keyaccount.go CanonicalKey: separators are for reading only.
export const accountKey = (raw: string): string => raw.replace(/[\s_-]/g, '').toLowerCase();
export function keyProblem(raw: string): string {
  const key = accountKey(raw);
  if (!key) return 'Cole a chave da sua conta.';
  if (/[^a-z0-9]/.test(key)) return 'A chave tem só letras e números. Copie de novo, sem outros símbolos.';
  if (key.length !== 32) return `A chave tem 32 caracteres e a digitada tem ${key.length}. Confira se copiou inteira.`;
  return /[01ilo]/.test(key) ? 'A chave nunca tem 0, 1, i, l nem o. Confira os caracteres digitados.' : '';
}
export function waitMessage(retryAfter: number): string {
  const minutes = Math.ceil(retryAfter / 60);
  return `Muitas tentativas seguidas. Espere ${minutes > 1 ? `${minutes} minutos` : 'um minuto'} e tente de novo.`;
}
export const outage = (error: ApiError): string => error.noAnswer
  ? 'Sem resposta do servidor. Confira a conexão e tente de novo.'
  : 'O serviço está fora do ar no momento. Tente de novo em alguns minutos.';
// Writes the problem below its field and ties both for screen readers. An
// empty message clears it.
export function showProblem(field: HTMLElement, message: string, after: Element = field.closest('label') ?? field): void {
  const id = field.id + '-error';
  let text = field.ownerDocument.getElementById(id);
  if (!text && message) {
    text = field.ownerDocument.createElement('p');
    text.id = id; text.className = 'form-error';
    after.after(text);
    field.setAttribute('aria-describedby', [field.getAttribute('aria-describedby'), id].filter(Boolean).join(' '));
  }
  if (text) text.textContent = message;
  if (message) field.setAttribute('aria-invalid', 'true');
  else field.removeAttribute('aria-invalid');
}
// Brings the field, its label and its problem into view together.
export function reveal(node: HTMLElement): void {
  node.scrollIntoView({ block: 'center' });
  node.focus({ preventScroll: true });
}
