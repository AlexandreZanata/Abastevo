/* Account rules, requests and answers shared by the paid pages (Revendas and
 * Pauta). Same rules and wording as developer-web/static/assets/console-forms.js;
 * the backend stays the authority, here it is only asked after a valid field.
 */

/** Answers the server itself gives within 15 seconds; wait a little longer. */
const TIME_LIMIT = 16000;

const USERNAME = /^[a-z][a-z0-9]{2,19}$/;
export const username = (raw: string) => raw.trim().toLowerCase();

/** The closest accepted name, or '' when there is none to suggest. */
function suggestion(raw: string): string {
  const name = username(raw).normalize('NFD').replace(/[^a-z0-9]/g, '').replace(/^[0-9]+/, '').slice(0, 20);
  return USERNAME.test(name) ? ' Sugestão: ' + name + '.' : '';
}

export function usernameError(raw: string): string {
  const name = username(raw);
  if (!name) return 'Digite um nome de usuário.';
  if (USERNAME.test(name)) return '';
  if (/\s/.test(name)) return 'O nome não pode ter espaços.' + suggestion(raw);
  if (/[^a-z0-9]/.test(name)) return 'Use só letras sem acento e números, sem símbolos.' + suggestion(raw);
  if (/^[0-9]/.test(name)) return 'O nome precisa começar com uma letra.' + suggestion(raw);
  if (name.length < 3) return 'O nome precisa ter pelo menos 3 caracteres.';
  return 'O nome pode ter no máximo 20 caracteres. O seu tem ' + name.length + '.';
}

/** Separators are for reading only. */
export const accountKey = (raw: string) => raw.replace(/[\s_-]/g, '').toLowerCase();

export function accountKeyError(raw: string): string {
  const key = accountKey(raw);
  if (!key) return 'Cole a chave da sua conta.';
  if (/[^a-z0-9]/.test(key)) return 'A chave tem só letras e números. Copie de novo, sem outros símbolos.';
  if (key.length !== 32) return 'A chave tem 32 caracteres e a digitada tem ' + key.length + '. Confira se copiou inteira.';
  if (/[ilo01]/.test(key)) return 'A chave nunca tem as letras I, L e O nem os números 0 e 1. Confira os caracteres parecidos ou copie de novo.';
  return '';
}

/** Phones type a curly apostrophe and stray spaces; the server refuses both. */
export const tidyName = (raw: string) => raw.normalize('NFC').replace(/[‘’]/g, "'").trim().replace(/\s+/g, ' ');

/** A public name: letters, numbers, spaces and the listed symbols. */
export function nameError(raw: string, min: number, max: number, symbols: string): string {
  const name = tidyName(raw);
  const size = Array.from(name).length;
  if (!size) return 'Digite o nome.';
  const wrong = Array.from(name).find(char => !/[\p{L}0-9 ]/u.test(char) && !symbols.includes(char));
  if (wrong) return 'O símbolo “' + wrong + '” não é aceito. Use letras, números, espaços ou ' + Array.from(symbols).join(' ');
  if (!/[\p{L}0-9]/u.test(name)) return 'Inclua ao menos uma letra ou número.';
  if (size < min) return 'O nome precisa ter pelo menos ' + min + ' caracteres.';
  return size > max ? 'O nome pode ter no máximo ' + max + ' caracteres. O seu tem ' + size + '.' : '';
}

/** A refused or unanswered request. Status 0 means that no answer came. */
export class Failure extends Error {
  constructor(readonly status: number, readonly code = '', readonly retryAfter = 0) { super('Request failed'); }
}
/** An error whose message was written for the reader. */
export class Notice extends Error {}

export const CLOCK = 'O relógio deste aparelho parece errado. Confira a data e a hora e entre de novo.';

const MESSAGES: Record<string, string> = {
  'account.username-taken': 'Esse nome de usuário já está em uso. Escolha outro.',
  'account.username-invalid': 'Use de 3 a 20 letras sem acento e números, começando com uma letra.',
  'account.bad-body': 'O servidor não aceitou os dados enviados. Confira o campo e tente de novo.',
  'account.key-invalid': 'Nenhuma conta usa essa chave. Confira se você copiou a chave inteira.',
  'account.account-suspended': 'Esta conta está suspensa. Fale com o suporte do Abastevo.',
  'account.account-deleted': 'Esta conta foi excluída. Crie uma nova conta.',
  'account.session-budget-exhausted': 'Esta conta já está aberta em muitos lugares. Saia em outro aparelho ou navegador, ou espere 15 minutos, e tente de novo.',
};

export type Action = '' | 'create' | 'checkout' | 'portal';

/** What to tell the reader. Creating an account is the only step that may
 *  have worked without an answer; opening a payment never charges. */
export function failure(error: unknown, action: Action = ''): string {
  if (error instanceof Notice) return error.message;
  const { status, code, retryAfter } = error instanceof Failure ? error : new Failure(502, 'unexpected');
  const portal = action === 'portal' ? 'Não foi possível abrir o portal da Stripe. ' : '';
  if (status === 429) {
    if (MESSAGES[code]) return MESSAGES[code];
    const minutes = Math.ceil(retryAfter / 60);
    return 'Muitas tentativas seguidas. ' + (minutes > 1 ? 'Espere ' + minutes + ' minutos' : 'Espere um minuto') + ' e tente de novo.';
  }
  if (status && status < 500) {
    if (status === 409 && action === 'checkout') {
      return 'Esta conta já tem uma assinatura ou um pagamento em conferência. Atualize o status e não pague de novo.';
    }
    if (status === 409 && action === 'portal') return 'Ainda não há assinatura para gerenciar. Atualize o status.';
    return MESSAGES[code] ?? portal + 'Não deu certo. Tente de novo e, se continuar, informe o código ' + (code || status) + ' ao suporte.';
  }
  const late = code === 'timeout';
  const cause = late ? 'O servidor demorou demais para responder' : 'Sem resposta do servidor';
  const next = late ? 'Espere um pouco' : 'Confira a conexão';
  // A 5xx with a code of ours means refused; anything else is unknown.
  if (action === 'create' && (!status || !code || code === 'unexpected')) {
    return cause + ', e a conta pode ter sido criada sem mostrar a chave. ' + next + ' e tente de novo; se o nome aparecer em uso, escolha outro.';
  }
  if (action === 'checkout') {
    return 'O pagamento não abriu e nada foi cobrado nesta etapa. ' + (status ? 'Tente de novo em alguns minutos.' : next + ' e tente de novo.');
  }
  if (!status) return portal + cause + '. ' + next + ' e tente de novo.';
  return portal + 'O serviço está fora do ar no momento. Tente de novo em alguns minutos.';
}

/** The field that a refused account request points at, or ''. */
export function refusedField(error: unknown): string {
  if (!(error instanceof Failure)) return '';
  if (error.code === 'account.key-invalid') return 'key';
  return ['account.username-taken', 'account.username-invalid'].includes(error.code) ? 'username' : '';
}

interface CallOptions { credentials: RequestCredentials; signal?: AbortSignal; keepalive?: boolean; limit?: number }

/** Sends a request and throws a Failure with the code and wait of a refusal. */
export async function call(path: string, payload: object | undefined, options: CallOptions): Promise<unknown> {
  const { credentials, signal, keepalive = false, limit = TIME_LIMIT } = options;
  const controller = new AbortController();
  const cancel = () => controller.abort();
  signal?.addEventListener('abort', cancel, { once: true });
  let late = false;
  const timer = setTimeout(() => { late = true; cancel(); }, limit);
  try {
    signal?.throwIfAborted();
    const response = await fetch('/v1/' + path, {
      method: payload ? 'POST' : 'GET',
      headers: payload ? { 'Content-Type': 'application/json' } : {},
      body: payload ? JSON.stringify(payload) : undefined,
      cache: 'no-store', redirect: 'error', credentials, referrerPolicy: 'no-referrer',
      signal: controller.signal, keepalive,
    });
    if (!response.ok) {
      const body = await response.json().catch(() => undefined) as { error?: { code?: unknown } } | undefined;
      const code = body?.error?.code;
      throw new Failure(response.status, typeof code === 'string' ? code : '', Number(response.headers.get('Retry-After')) || 0);
    }
    const data: unknown = response.status === 204 ? undefined : await response.json();
    controller.signal.throwIfAborted();
    return data;
  } catch (error) {
    throw error instanceof Failure ? error : new Failure(0, late ? 'timeout' : 'offline');
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', cancel);
  }
}

const field = (id: string) => document.getElementById(id) as HTMLInputElement;

/** Writes the line below a field; an empty message clears it. */
export function fieldError(id: string, message: string): void {
  document.getElementById(id + '-error')!.textContent = message;
  if (message) field(id).setAttribute('aria-invalid', 'true');
  else field(id).removeAttribute('aria-invalid');
}

/** Focus, clear of the fixed header (the pages set the scroll margins). */
export function focusField(id: string): void {
  field(id).focus({ preventScroll: true });
  field(id).scrollIntoView({ block: 'nearest' });
}

let pressed = false;
const follow = (event: Event) => { pressed = event.type === 'pointerdown'; };
/** Runs once the click that is under way has ended: a message that shows up
 *  between press and release moves the button away and the click is lost. */
function afterPress(work: () => void): void {
  if (pressed) document.addEventListener('pointerup', () => setTimeout(work), { once: true });
  else setTimeout(work);
}

/** Checks a form before sending: one line per field and focus on the first
 *  wrong one. After an error, the line follows what the reader types. */
export function guard(rules: Record<string, () => string>) {
  const list = Object.entries(rules);
  for (const type of ['pointerdown', 'pointerup', 'pointercancel']) document.addEventListener(type, follow, true);
  for (const [id, rule] of list) {
    const control = field(id);
    control.addEventListener('input', () => { if (control.hasAttribute('aria-invalid')) fieldError(id, rule()); });
    control.addEventListener('change', () => afterPress(() => { if (control.type !== 'checkbox' && control.value) fieldError(id, rule()); }));
  }
  return {
    valid(): boolean {
      for (const [id, rule] of list) fieldError(id, rule());
      const wrong = list.find(([id]) => field(id).hasAttribute('aria-invalid'));
      if (wrong) focusField(wrong[0]);
      return !wrong;
    },
    clear(): void { for (const [id] of list) fieldError(id, ''); },
  };
}

export const checked = (id: string, message: string) => () => field(id).checked || !field(id).required ? '' : message;

/** The page's status line, moved next to the control that was pressed. A
 *  message never stays inside a panel that the same step has hidden. */
export function statusLine(id: string) {
  const line = document.getElementById(id)!;
  const home = document.createComment('');
  line.before(home);
  return {
    beside(control: Element): void { control.after(line); },
    say(message: string, error = false): void {
      if (!(line.parentElement as HTMLElement).offsetParent) home.after(line);
      line.textContent = message;
      line.toggleAttribute('data-error', error);
      if (error) line.scrollIntoView({ block: 'nearest' });
    },
  };
}

/** Keeps the one-time key on screen: warns before the page is left. */
export function keyWarning() {
  const warn = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = true; };
  return (showing: boolean) => {
    window.removeEventListener('beforeunload', warn);
    if (showing) window.addEventListener('beforeunload', warn);
  };
}

export async function copyKey(id: string): Promise<string> {
  const control = field(id);
  try {
    await navigator.clipboard.writeText(control.value);
    return 'Chave copiada. Cole em um local seguro antes de continuar.';
  } catch {
    control.focus();
    control.select();
    return 'O navegador não deixou copiar. A chave está selecionada: copie manualmente.';
  }
}
