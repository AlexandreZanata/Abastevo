/* The computer page of the problem reports, /chamados/ (B-BR-HELP-08). The
 * proof lives only in memory, and everything a person or support wrote is set
 * as text.
 */
import { accountKey, accountKeyError, call, CLOCK, Failure, fieldError, guard, Notice, statusLine } from './account-forms.js';
import { deliver, prepare, sendAgain, sha256, type Attachment, type Ports } from './chamados-files.js';
import {
  capabilityPath, CATEGORIES, check, codeError, bodyError, FILES_PER_MESSAGE, helpMessage, instant, parsePage, parseReport,
  record, sizeText, STATUSES, subjectError, textValue, tidySubject, webCode, type FileItem, type Message, type Report, type Summary,
} from './chamados-model.js';

type Form = 'create' | 'reply';
interface Chosen extends Attachment { note: string }
interface Session {
  proof: object; kind: 'code' | 'key'; name: string;
  /** Tells whether a later sign-in is the same person. '' for a code: public
   *  names repeat, so a code cannot prove it. */
  owner: string; expiresAt: number;
}

const FORMS: Form[] = ['create', 'reply'];
const NOTES: Record<string, string> = {
  WAITING_SUPPORT: 'Aguardando o suporte. A resposta aparece aqui.',
  WAITING_USER: 'O suporte respondeu. Sem resposta sua em 30 dias, o chamado é encerrado.',
  RESOLVED: 'Marcado como resolvido. Se o problema continuar, responda para reabrir. Sem resposta, é encerrado em 7 dias.',
  CLOSED: 'Este chamado foi encerrado e não aceita respostas. Se precisar, abra outro.',
};
const FILE_NOTES: Record<string, string> = {
  RESERVED: 'O envio não terminou.', UPLOADED: 'Em processamento. Atualize em instantes.',
  REFUSED: 'Arquivo recusado e apagado.', REMOVED: 'Apagado pelo prazo de guarda.',
};

const element = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const input = (id: string) => element<HTMLInputElement>(id);
const text = (id: string, value: string) => { element(id).textContent = value; };
const show = (id: string, visible: boolean) => { element(id).hidden = !visible; };
const when = (value: string) => new Date(value).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' });
function make<K extends keyof HTMLElementTagNameMap>(tag: K, content = '', className = ''): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (content) node.textContent = content;
  if (className) node.className = className;
  return node;
}
function say(line: HTMLElement, message: string, error = false): void {
  line.textContent = message;
  line.toggleAttribute('data-error', error);
}

let session: Session | undefined;
let busy: AbortController | undefined;
let report: Report | undefined;
let cursor: string | null = null;
let draftOwner = '';
let replyFor = '';
let warning = 0;
let expiry = 0;
const files: Record<Form, Chosen[]> = { create: [], reply: [] };
const sends = new Map<string, { content: string; token: string }>();
const notice = statusLine('page-status');

const open = { credentials: 'omit' as const };
const request = (path: string, body: object = {}) => call(path, { ...session?.proof, ...body }, { ...open, signal: busy?.signal });
const end = (old: Session) =>
  call(old.kind === 'code' ? 'helpdesk/web-sessions/end' : 'pauta/logout', old.proof, { ...open, keepalive: true })
    .catch((error: unknown) => {
      // A token the server already refuses has nothing left to end.
      if (!(error instanceof Failure && error.status === 401)) throw error;
    });

/** One client token per content: a retry repeats it, an edit does not. */
function clientToken(key: string, payload: object): string {
  const content = JSON.stringify(payload);
  const last = sends.get(key);
  if (last?.content === content) return last.token;
  const token = crypto.randomUUID();
  sends.set(key, { content, token });
  return token;
}

function setBusy(controller?: AbortController): void {
  busy = controller;
  for (const control of document.querySelectorAll<HTMLButtonElement>('.ch input, .ch select, .ch textarea, .ch button:not(#logout)')) {
    control.disabled = !!controller;
  }
}

async function run(line: HTMLElement, waiting: string, perform: () => Promise<void>): Promise<void> {
  if (busy) return;
  const controller = new AbortController();
  setBusy(controller);
  say(line, waiting);
  try {
    await perform();
    if (busy === controller && line.textContent === waiting) say(line, '');
  } catch (error) {
    if (busy !== controller) return;
    if (session && error instanceof Failure && error.status === 401) {
      say(line, '');
      return expire();
    }
    say(line, helpMessage(error), true);
  } finally {
    if (busy === controller) setBusy();
  }
}

function ports(): Ports {
  const signal = busy!.signal;
  return {
    signal,
    // A sign-out during a send must not let a late step use another session.
    post: (path, body) => {
      signal.throwIfAborted();
      return request(path, body);
    },
    hash: sha256,
    token: () => crypto.randomUUID(),
    async put(path, bytes) {
      const controller = new AbortController();
      const stop = () => controller.abort();
      signal.addEventListener('abort', stop, { once: true });
      // A weak connection needs longer than a request; the server has its own end.
      const timer = setTimeout(stop, 45_000);
      try {
        signal.throwIfAborted();
        const response = await fetch(path, {
          method: 'PUT', headers: { 'Content-Type': 'application/octet-stream' }, body: bytes,
          cache: 'no-store', redirect: 'error', credentials: 'omit', referrerPolicy: 'no-referrer', signal: controller.signal,
        });
        return { status: response.status, retryAfter: Number(response.headers.get('Retry-After')) || 0 };
      } catch {
        throw new Failure(0, 'offline');
      } finally {
        clearTimeout(timer);
        signal.removeEventListener('abort', stop);
      }
    },
    wait: (milliseconds) => new Promise((done, fail) => {
      signal.throwIfAborted();
      const stop = () => { clearTimeout(timer); fail(signal.reason); };
      const timer = setTimeout(() => { signal.removeEventListener('abort', stop); done(); }, milliseconds);
      signal.addEventListener('abort', stop, { once: true });
    }),
  };
}

function view(name: 'list' | 'create' | 'report'): void {
  for (const each of ['list', 'create', 'report']) show(each + '-view', each === name);
}

function renderFiles(form: Form): void {
  element(form + '-file-list').replaceChildren(...files[form].map((item, index) => {
    const row = make('li');
    if (item.preview) row.append(item.preview);
    const note = item.state === 'refused' ? 'Recusado. Remova para enviar.' : item.note;
    const remove = make('button', 'Remover', 'text-link');
    remove.type = 'button';
    remove.disabled = !!busy;
    remove.onclick = () => {
      files[form].splice(index, 1);
      fieldError(form + '-files', '');
      renderFiles(form);
    };
    row.append(make('span', item.name + ' · ' + sizeText(item.blob.size)), make('small', note), remove);
    return row;
  }));
}

function choose(form: Form): void {
  const picker = input(form + '-files');
  const chosen = Array.from(picker.files ?? []);
  picker.value = '';
  if (!chosen.length) return;
  void run(element(form + '-status'), 'Preparando os arquivos…', async () => {
    const signal = busy!.signal;
    const problems: string[] = [];
    fieldError(form + '-files', '');
    for (const file of chosen) {
      if (files[form].length >= FILES_PER_MESSAGE) {
        problems.push('Cada mensagem aceita até ' + FILES_PER_MESSAGE + ' anexos.');
        break;
      }
      try {
        const item = await prepare(file, crypto.randomUUID());
        signal.throwIfAborted();
        files[form].push({ ...item, note: '' });
        renderFiles(form);
      } catch (error) {
        signal.throwIfAborted();
        problems.push(file.name + ': ' + helpMessage(error));
      }
    }
    fieldError(form + '-files', problems.join(' '));
  });
}

/** Every attachment of the form, READY, in the order chosen. */
async function upload(form: Form): Promise<string[]> {
  const chosen = files[form];
  if (chosen.some((item) => item.state === 'refused')) throw new Notice('Remova o arquivo recusado e envie de novo.');
  const line = element(form + '-status');
  const link = ports();
  for (const [index, item] of chosen.entries()) {
    try {
      await deliver(item, link, (note) => {
        item.note = note;
        renderFiles(form);
        say(line, 'Anexo ' + (index + 1) + ' de ' + chosen.length + ': ' + note);
      });
    } catch (error) {
      if (!link.signal?.aborted) {
        item.note = 'Ainda não pronto. Envie de novo para continuar.';
        renderFiles(form);
      }
      throw error;
    }
  }
  return chosen.map((item) => item.fileId);
}

const newToken = () => crypto.randomUUID();

/** After a refusal that the files can cause, they are uploaded again on the next send. */
function restartFiles(form: Form, error: unknown): boolean {
  if (!sendAgain(error, files[form], newToken)) return false;
  for (const item of files[form]) if (item.state === 'waiting') item.note = '';
  renderFiles(form);
  return true;
}

function resetCreate(): void {
  for (const id of ['category', 'subject', 'body']) input(id).value = '';
  files.create = [];
  renderFiles('create');
  createForm.clear();
  fieldError('create-files', '');
  say(element('create-status'), '');
  sends.delete('create');
}

function resetReply(): void {
  input('reply').value = '';
  files.reply = [];
  renderFiles('reply');
  replyForm.clear();
  fieldError('reply-files', '');
  say(element('reply-status'), '');
  sends.delete('reply');
}

function clearDrafts(): void {
  resetCreate();
  resetReply();
  replyFor = '';
}

function stopMedia(): void {
  for (const video of document.querySelectorAll<HTMLVideoElement>('.ch video')) {
    video.onerror = null;
    video.pause();
    video.removeAttribute('src');
    video.load();
  }
}

function attached(file: FileItem): HTMLLIElement {
  const picture = file.kind === 'PICTURE';
  const measure = picture
    ? (file.width && file.height ? ' · ' + file.width + ' × ' + file.height : '')
    : (file.duration_ms ? ' · ' + Math.round(file.duration_ms / 1000) + ' s' : '');
  const row = make('li');
  row.append(make('span', (picture ? 'Foto' : 'Gravação') + ' · ' + sizeText(file.bytes) + measure));
  if (file.state !== 'READY') {
    row.append(make('small', FILE_NOTES[file.state] ?? ''));
    return row;
  }
  const label = picture ? 'Ver foto' : 'Ver gravação';
  const button = make('button', label, 'text-link');
  button.type = 'button';
  const holder = make('div', '', 'ch-media');
  const line = make('p');
  line.setAttribute('role', 'status');
  const hide = () => {
    stopMedia();
    holder.replaceChildren();
    button.textContent = label;
  };
  button.onclick = () => {
    if (holder.hasChildNodes()) return hide();
    void run(line, 'Abrindo…', async () => {
      const answer = record(await request('helpdesk/files/' + file.id + '/link'));
      const address = capabilityPath(answer.url, '/v1/helpdesk/content/' + file.id);
      const media = picture ? make('img') : make('video');
      if (media instanceof HTMLImageElement) media.alt = 'Foto enviada neste chamado';
      else media.controls = true;
      media.onerror = () => {
        media.onerror = null;
        holder.replaceChildren();
        button.textContent = label;
        say(line, 'O anexo não carregou. O endereço vale 5 minutos: abra de novo.', true);
      };
      media.src = address;
      holder.replaceChildren(media);
      button.textContent = 'Ocultar';
    });
  };
  row.append(button, line, holder);
  return row;
}

function written(message: Message): HTMLLIElement {
  const row = make('li', '', 'ch-message');
  row.dataset.author = message.author;
  const list = make('ul', '', 'ch-attached');
  list.append(...message.files.map(attached));
  row.append(make('p', (message.author === 'SUPPORT' ? 'Suporte' : 'Você') + ' · ' + when(message.created_at), 'ch-author'),
    make('p', message.body, 'ch-body'), list);
  return row;
}

function showReport(data: Report): void {
  const { id, number, subject, category, status, created_at } = data.report;
  if (replyFor !== id) {
    resetReply();
    replyFor = id;
  }
  report = data;
  view('report');
  text('report-title', '#' + number + ' · ' + subject);
  text('report-meta', (CATEGORIES[category] ?? category) + ' · ' + (STATUSES[status] ?? status) + ' · aberto em ' + when(created_at));
  stopMedia();
  element('messages').replaceChildren(...data.messages.map(written));
  text('report-note', NOTES[status] ?? '');
  const closed = status === 'CLOSED';
  if (closed) resetReply();
  show('reply-form', !closed);
  show('close', !closed);
  show('close-confirm', false);
}

async function openReport(id: string): Promise<void> {
  showReport(parseReport(await request('helpdesk/reports/' + id + '/read')));
  element('report-title').focus();
}

function summaryRow(item: Summary): HTMLLIElement {
  const row = make('li');
  const button = make('button', '', 'ch-item');
  button.type = 'button';
  button.append(make('strong', '#' + item.number + ' · ' + item.subject), make('span', STATUSES[item.status] ?? item.status, 'ch-chip'));
  if (item.unread) button.append(make('span', 'Nova resposta', 'ch-chip ch-unread'));
  button.append(make('small', (CATEGORIES[item.category] ?? item.category) + ' · última mensagem em ' + when(item.last_message_at)));
  button.onclick = () => void run(element('list-status'), 'Abrindo o chamado…', () => openReport(item.id));
  row.append(button);
  return row;
}

async function loadReports(more = false): Promise<void> {
  const page = parsePage(await request('helpdesk/reports/list', more && cursor ? { cursor, limit: 20 } : { limit: 20 }));
  const rows = element('reports');
  if (!more) rows.replaceChildren();
  rows.append(...page.items.map(summaryRow));
  cursor = page.next_cursor;
  show('more', !!cursor);
  show('empty', !rows.children.length);
  const full = page.open_count >= page.open_limit;
  text('open-count', 'Em aberto: ' + page.open_count + ' de ' + page.open_limit + '.' +
    (full ? ' Responda em um deles ou encerre um para abrir outro.' : ''));
  show('new', !full);
}

const refreshList = () => run(element('list-status'), 'Carregando os chamados…', () => loadReports());

function backToList(): void {
  stopMedia();
  view('list');
  element('list-title').focus();
  void refreshList();
}

/** The session ran out. Drafts stay only when the same person can be told apart. */
function expire(): void {
  const kept = !!session?.owner;
  exit(kept ? 'Sua sessão terminou. Entre de novo para continuar. O que você escreveu fica nesta página até lá.'
    : 'Sua sessão terminou. O que não foi enviado foi apagado. Gere um novo código no aplicativo para continuar.', kept);
}

function exit(message: string, keepDrafts = false): void {
  const old = session;
  session = undefined;
  clearTimeout(warning);
  clearTimeout(expiry);
  busy?.abort();
  setBusy();
  draftOwner = keepDrafts && old ? old.owner : '';
  if (!draftOwner) clearDrafts();
  report = undefined;
  cursor = null;
  stopMedia();
  element('reports').replaceChildren();
  element('messages').replaceChildren();
  for (const id of ['member-name', 'session-note', 'open-count', 'report-title', 'report-meta', 'report-note', 'list-status']) text(id, '');
  input('key').value = input('code').value = '';
  keyForm.clear();
  codeForm.clear();
  show('member', false);
  show('auth', true);
  show('new', true);
  show('more', false);
  show('empty', false);
  notice.say(message);
  if (old) void end(old).catch(() => {
    if (!session) notice.say('Você saiu deste navegador. Não foi possível confirmar o encerramento no servidor.');
  });
}

function enter(next: Session): void {
  if (next.expiresAt <= Date.now()) {
    void end(next).catch(() => { /* It ends on its own. */ });
    throw new Notice(CLOCK);
  }
  session = next;
  if (!draftOwner || draftOwner !== next.owner) clearDrafts();
  draftOwner = '';
  const left = next.expiresAt - Date.now();
  expiry = window.setTimeout(expire, left);
  warning = window.setTimeout(() => say(element('session-note'),
    'A sessão termina em menos de 2 minutos. Envie ou copie o que está escrevendo.', true), Math.max(0, left - 120_000));
  input('key').value = input('code').value = '';
  show('auth', false);
  show('member', true);
  view('list');
  text('member-name', next.name || 'uma conta sem nome público');
  say(element('session-note'), 'A sessão termina às ' + new Date(next.expiresAt).toLocaleTimeString('pt-BR', { timeStyle: 'short' }) + '.');
  element('list-title').focus();
}

async function loginWithCode(code: string): Promise<void> {
  let data: Record<string, unknown>;
  try {
    data = record(await call('helpdesk/web-sessions', { code }, { ...open, signal: busy?.signal }));
  } catch (error) {
    if (error instanceof Failure && error.status === 401) {
      throw new Notice('Código errado, já usado ou vencido. Gere um novo no aplicativo.');
    }
    throw error;
  }
  const helpdesk_token = textValue(data.helpdesk_token);
  const name = data.public_name === null ? '' : textValue(data.public_name);
  enter({ proof: { helpdesk_token }, kind: 'code', name, owner: '', expiresAt: Date.parse(instant(data.expires_at)) });
}

async function loginWithKey(key: string): Promise<void> {
  const data = record(await call('accounts/keys/login', { account_key: key, purpose: 'company_web' }, { ...open, signal: busy?.signal }));
  const account = record(data.account);
  const granted = record(data.session);
  const family_id = textValue(granted.family_id);
  const access_token = textValue(granted.access_token);
  const id = textValue(account.account_id);
  check(family_id && access_token && id && granted.account_id === id);
  enter({
    proof: { family_id, access_token }, kind: 'key', name: textValue(account.public_name || account.public_alias || ''),
    owner: 'account:' + id, expiresAt: Date.parse(instant(granted.access_expires_at)),
  });
}

const codeForm = guard({ code: () => codeError(input('code').value) });
const keyForm = guard({ key: () => accountKeyError(input('key').value) });
const createForm = guard({
  category: () => input('category').value ? '' : 'Escolha o assunto.',
  subject: () => subjectError(input('subject').value),
  body: () => bodyError(input('body').value),
});
const replyForm = guard({ reply: () => bodyError(input('reply').value) });

function onSubmit(id: string, form: { valid(): boolean }, perform: () => void): void {
  element(id).addEventListener('submit', (event) => {
    event.preventDefault();
    if (!busy && form.valid()) perform();
  });
}

/** The list loads apart: its error must show inside the signed-in part. */
function signIn(form: string, perform: () => Promise<void>): void {
  notice.beside(element(form));
  void run(element('page-status'), 'Entrando…', perform).then(() => { if (session) void refreshList(); });
}

onSubmit('code-form', codeForm, () => signIn('code-form', () => loginWithCode(webCode(input('code').value))));
onSubmit('key-form', keyForm, () => signIn('key-form', () => loginWithKey(accountKey(input('key').value))));
onSubmit('create-form', createForm, () => void run(element('create-status'), 'Enviando…', async () => {
  const file_ids = await upload('create');
  // A computer has no app version or phone model to send (B-BR-HELP-02).
  const payload = {
    category: input('category').value, subject: tidySubject(input('subject').value), body: input('body').value.trim(),
    app_version: '', os_version: '', device_model: '', file_ids,
  };
  let data: Report;
  try {
    data = parseReport(await request('helpdesk/reports', { client_token: clientToken('create', payload), ...payload }));
  } catch (error) {
    if (!restartFiles('create', error)) throw error;
    throw new Notice('Um anexo já não podia ser usado. Confira na lista se o chamado já não foi aberto; se não, envie de novo, que os anexos vão outra vez.');
  }
  resetCreate();
  showReport(data);
  say(element('reply-status'), 'Chamado aberto.');
  element('report-title').focus();
}));
onSubmit('reply-form', replyForm, () => void run(element('reply-status'), 'Enviando…', async () => {
  const { id } = report!.report;
  const file_ids = await upload('reply');
  const payload = { body: input('reply').value.trim(), file_ids };
  let data: Report;
  try {
    data = parseReport(await request('helpdesk/reports/' + id + '/messages',
      { client_token: clientToken('reply', { id, ...payload }), ...payload }));
  } catch (error) {
    if (!restartFiles('reply', error)) throw error;
    // Show what the server has: an earlier try may have arrived after all.
    const now = parseReport(await request('helpdesk/reports/' + id + '/read'));
    // A closed report hides the form, so the text stays where it can be copied.
    if (now.report.status === 'CLOSED') {
      throw new Notice('Este chamado foi encerrado e não aceita respostas. Copie o seu texto antes de atualizar.');
    }
    showReport(now);
    throw new Notice('O envio não foi aceito: o chamado mudou, chegou ao limite ou um anexo já não podia ser usado. Confira acima se a mensagem já não chegou; se não, envie de novo, que os anexos vão outra vez.');
  }
  resetReply();
  showReport(data);
  say(element('reply-status'), 'Mensagem enviada.');
}));

for (const form of FORMS) input(form + '-files').addEventListener('change', () => choose(form));
for (const back of document.querySelectorAll<HTMLButtonElement>('.ch [data-back]')) back.onclick = backToList;
element('logout').onclick = () => exit('Você saiu.');
element('refresh').onclick = () => void refreshList();
element('more').onclick = () => void run(element('list-status'), 'Carregando…', () => loadReports(true));
element('new').onclick = () => {
  view('create');
  element('create-title').focus();
};
element('report-refresh').onclick = () => void run(element('reply-status'), 'Atualizando…', () => openReport(report!.report.id));
element('close').onclick = () => {
  show('close', false);
  show('close-confirm', true);
  element('close-no').focus();
};
element('close-no').onclick = () => {
  show('close-confirm', false);
  show('close', true);
};
element('close-yes').onclick = () => void run(element('reply-status'), 'Encerrando…', async () => {
  showReport(parseReport(await request('helpdesk/reports/' + report!.report.id + '/close')));
  say(element('reply-status'), 'Chamado encerrado.');
  element('report-title').focus();
});

show('auth', true);
window.addEventListener('pagehide', () => exit(''));
window.addEventListener('pageshow', (event) => { if (event.persisted) exit('Entre novamente.'); });
