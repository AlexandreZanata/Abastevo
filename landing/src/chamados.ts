/* The computer page of the problem reports, /chamados/ (B-BR-HELP-08). The
 * proof lives only in memory, and everything a person or support wrote is set
 * as text. Two views, Conversa and Protocolo, draw the same elements: what
 * changes between them is the stylesheet, so nothing typed or chosen is lost.
 */
import { accountKey, accountKeyError, call, CLOCK, Failure, fieldError, guard, Notice, statusLine } from './account-forms.js';
import { deliver, prepare, sendAgain, sha256, type Attachment, type Ports } from './chamados-files.js';
import {
  capabilityPath, CATEGORIES, check, codeError, bodyError, durationText, FILES_PER_MESSAGE, helpMessage, instant, listTime,
  oneLine, parsePage, parseReport, preview, record, refreshDelay, sizeText, STATUSES, steps, subjectError, textValue, tidySubject,
  webCode, type FileItem, type Message, type Report, type ReportPage, type Summary,
} from './chamados-model.js';
import { thumbnails } from './chamados-thumbs.js';

type Form = 'create' | 'reply';
type Screen = 'list' | 'create' | 'report';
type Visual = 'conversa' | 'protocolo';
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
function when(value: string): string {
  const at = new Date(value);
  const year = at.getFullYear() === new Date().getFullYear() ? undefined : '2-digit';
  return at.toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit', year }) + ' ' + hour(value);
}
const hour = (value: string) => new Date(value).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
const shortDay = (value: string) => new Date(value).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' });
function longDay(value: string): string {
  const at = new Date(value);
  const year = at.getFullYear() === new Date().getFullYear() ? undefined : 'numeric';
  return at.toLocaleDateString('pt-BR', { day: 'numeric', month: 'long', year });
}
function icon(name: string): SVGSVGElement {
  const namespace = 'http://www.w3.org/2000/svg';
  const picture = document.createElementNS(namespace, 'svg');
  picture.setAttribute('class', 'ch-icon');
  picture.setAttribute('aria-hidden', 'true');
  const use = document.createElementNS(namespace, 'use');
  use.setAttribute('href', '#ch-i-' + name);
  picture.append(use);
  return picture;
}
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
/** The unsent answers of the reports that are not on screen. */
const drafts = new Map<string, { body: string; files: Chosen[] }>();
/** The report on screen is no longer on the server. */
let gone = false;
let warning = 0;
let expiry = 0;
const files: Record<Form, Chosen[]> = { create: [], reply: [] };
const sends = new Map<string, { content: string; token: string }>();
const notice = statusLine('page-status');
const main = element('conteudo');
const visuals = document.querySelectorAll<HTMLButtonElement>('.ch [data-visual]');
const categories = document.querySelectorAll<HTMLButtonElement>('#category button');
let visual: Visual = new URLSearchParams(location.search).get('visual') === 'protocolo' ? 'protocolo' : 'conversa';
let screen: Screen = 'list';
let category = '';
/** Rows, messages and attachment tiles already drawn, reused on every read. */
const rows = new Map<string, HTMLLIElement>();
const drawn = new Map<string, HTMLLIElement>();
const tiles = new Map<string, HTMLLIElement>();
let listing: AbortController | undefined;
let viewing: AbortController | undefined;
let reading: AbortController | undefined;
let refresh = 0;
let readAt = 0;
let failures = 0;
let listed = false;

const open = { credentials: 'omit' as const };
const request = (path: string, body: object = {}, signal = busy?.signal) => call(path, { ...session?.proof, ...body }, { ...open, signal });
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
  // Signing out, changing the view and opening a file stay possible meanwhile.
  const controls = '.ch input, .ch textarea, .ch button:not(#logout, #viewer-close, .ch-tile, [data-visual])';
  for (const control of document.querySelectorAll<HTMLButtonElement>(controls)) control.disabled = !!controller;
  FORMS.forEach(lockPicker);
}

/** A picker also stops at the limit of one message. */
function lockPicker(form: Form): void {
  const picker = input(form + '-files');
  const full = files[form].length >= FILES_PER_MESSAGE;
  picker.disabled = !!busy || full;
  picker.parentElement!.classList.toggle('is-full', full);
}

async function run(line: HTMLElement, waiting: string, perform: () => Promise<void>): Promise<void> {
  if (busy) return;
  const controller = new AbortController();
  // A read in the background must not answer over what the person asked for.
  stopRefresh();
  listing?.abort();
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
    if (busy === controller) {
      setBusy();
      schedule();
    }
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

function markOpen(): void {
  for (const [id, row] of rows) {
    const shown = screen === 'report' && report?.report.id === id;
    if (shown) row.firstElementChild!.setAttribute('aria-current', 'true');
    else row.firstElementChild!.removeAttribute('aria-current');
  }
}

function view(name: Screen): void {
  screen = name;
  main.dataset.screen = name;
  show('create-view', name === 'create');
  show('report-view', name === 'report');
  if (name !== 'report') {
    stopRefresh();
    closeViewer();
  }
  markOpen();
}

function applyVisual(next: Visual): void {
  visual = next;
  main.classList.toggle('v-conversa', next === 'conversa');
  main.classList.toggle('v-protocolo', next === 'protocolo');
  for (const button of visuals) button.setAttribute('aria-pressed', String(button.dataset.visual === next));
  // Closing is drawn at the top of a conversation and at the end of a
  // protocol; the element moves, so the keyboard order follows the screen.
  // A new report keeps attaching beside sending in one view, beside the
  // evidence in the other.
  if (next === 'conversa') {
    element('report-refresh').after(element('closer'));
    element('create-send').prepend(element('create-pick'));
  } else {
    element('report-view').append(element('closer'));
    element('create-files-error').after(element('create-pick'));
  }
}

/** The view is kept in the address, never in the browser. */
function chooseVisual(next: Visual): void {
  applyVisual(next);
  const address = new URL(location.href);
  if (next === 'protocolo') address.searchParams.set('visual', next);
  else address.searchParams.delete('visual');
  history.replaceState(history.state, '', address);
  const thread = element('thread');
  if (screen === 'report' && next === 'conversa') thread.scrollTop = thread.scrollHeight;
}

function renderFiles(form: Form): void {
  element(form + '-file-list').replaceChildren(...files[form].map((item, index) => {
    const picture = item.kind === 'PICTURE';
    const row = make('li', '', 'ch-thumb');
    const shot = make('span', '', picture ? 'ch-shot' : 'ch-shot ch-rec');
    shot.append(item.preview ?? icon('play'));
    const note = item.state === 'refused' ? 'Recusado. Remova para enviar.' : item.note;
    const remove = make('button', 'Remover', 'ch-link');
    remove.type = 'button';
    remove.disabled = !!busy;
    remove.setAttribute('aria-label', 'Remover ' + item.name);
    remove.onclick = () => {
      files[form].splice(index, 1);
      fieldError(form + '-files', '');
      renderFiles(form);
    };
    row.append(shot, make('span', item.name, 'ch-name'),
      make('small', (picture ? 'Foto · ' : 'Gravação · ') + sizeText(item.blob.size)), make('small', note, 'ch-note'), remove);
    return row;
  }));
  lockPicker(form);
}

/** Scrolls to what a choice or a refused send left: the files, then the reason,
 *  which is last so that it is sure to show. The send bar of a new report lies
 *  over the foot of the form, so the person would not see them by themselves. */
function reveal(form: Form): void {
  const list = element(form + '-file-list');
  const refused = list.children[files[form].findIndex((item) => item.state === 'refused')];
  // The first file, so that they all show when there is room, then what matters most.
  for (const node of [list.firstElementChild, refused ?? list.lastElementChild, element(form + '-files-error'), element(form + '-status')]) {
    if (node?.textContent) node.scrollIntoView({ block: 'nearest' });
  }
}

/** After a send that failed, its reason is brought on screen. */
function revealRefusal(form: Form): void {
  if (element(form + '-status').hasAttribute('data-error')) reveal(form);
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
  }).then(() => reveal(form));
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

function chooseCategory(value: string): void {
  category = value;
  for (const button of categories) button.setAttribute('aria-pressed', String(button.dataset.category === value));
}

const countBody = () => text('body-count', Array.from(input('body').value.trim()).length + ' de 4000 caracteres.');

function resetCreate(): void {
  chooseCategory('');
  for (const id of ['subject', 'body']) input(id).value = '';
  countBody();
  files.create = [];
  renderFiles('create');
  createForm.clear();
  fieldError('create-files', '');
  say(element('create-status'), '');
  sends.delete('create');
}

function showDraft(body = '', chosen: Chosen[] = []): void {
  input('reply').value = body;
  files.reply = chosen;
  renderFiles('reply');
  replyForm.clear();
  fieldError('reply-files', '');
  say(element('reply-status'), '');
}

/** The answer on screen was sent or given up. */
function resetReply(): void {
  showDraft();
  sends.delete('reply:' + replyFor);
}

/** The reply form belongs to one report: what another one had waits for it. */
function holdReply(id: string): void {
  if (replyFor === id) return;
  const body = input('reply').value;
  if (body || files.reply.length) drafts.set(replyFor, { body, files: files.reply });
  const kept = drafts.get(id);
  drafts.delete(id);
  replyFor = id;
  showDraft(kept?.body, kept?.files);
}

function clearDrafts(): void {
  resetCreate();
  resetReply();
  drafts.clear();
  sends.clear();
  replyFor = '';
}

function stopMedia(): void {
  for (const video of document.querySelectorAll<HTMLVideoElement>('.ch video')) {
    video.onerror = video.onloadedmetadata = null;
    video.pause();
    video.removeAttribute('src');
    video.load();
  }
}

/** A small picture, fetched apart so that a failure stays silent. */
function fetchPicture(address: string): Promise<HTMLImageElement> {
  return new Promise((done, fail) => {
    const picture = new Image();
    picture.alt = '';
    picture.referrerPolicy = 'no-referrer';
    // A stuck request must not hold one of the two places.
    const timer = setTimeout(() => { picture.src = ''; fail(new Error('slow')); }, 20_000);
    picture.onload = () => { clearTimeout(timer); done(picture); };
    picture.onerror = () => { clearTimeout(timer); fail(new Error('refused')); };
    picture.src = address;
  });
}

const gallery = thumbnails<HTMLImageElement>(fetchPicture, (id, picture) => {
  tiles.get(id)?.querySelector('.ch-shot')?.replaceChildren(picture);
});
// scrollMargin reaches ahead inside the conversation, which scrolls by itself.
const near = { rootMargin: '300px', scrollMargin: '300px' } as IntersectionObserverInit;
const watch = new IntersectionObserver((entries) => {
  for (const entry of entries) gallery.seen((entry.target as HTMLElement).dataset.file!, entry.isIntersecting);
}, near);

function drawTile(file: FileItem): HTMLLIElement {
  const picture = file.kind === 'PICTURE';
  const ready = file.state === 'READY';
  const length = picture ? '' : durationText(file.duration_ms);
  const caption = (picture ? 'Foto' : 'Gravação' + (length ? ' ' + length : '')) + ' · ' + sizeText(file.bytes);
  const row = make('li', '', 'ch-thumb');
  row.dataset.file = file.id;
  row.dataset.state = file.state;
  const shot = make('span', '', 'ch-shot');
  if (ready && !picture) {
    shot.classList.add('ch-rec');
    shot.append(icon('play'), make('span', length, 'ch-dur'));
  } else {
    shot.append(make('span', picture ? 'Foto' : 'Gravação', 'ch-kind'), make('span', sizeText(file.bytes)));
  }
  if (!ready) {
    row.append(shot, make('small', caption), make('small', FILE_NOTES[file.state] ?? '', 'ch-note'));
    return row;
  }
  const button = make('button', '', 'ch-tile');
  button.type = 'button';
  button.setAttribute('aria-label', (picture ? 'Ver foto' : 'Ver gravação') + ': ' + caption);
  button.onclick = () => void openFile(file);
  button.append(shot);
  // The length of a ready recording is already on its tile.
  row.append(button, make('small', (picture ? 'Foto' : 'Gravação') + ' · ' + sizeText(file.bytes)));
  if (picture) watch.observe(row);
  return row;
}

/** The tile of a file is drawn once and follows the file from then on. */
function tileOf(file: FileItem): HTMLLIElement {
  let tile = tiles.get(file.id);
  if (tile?.dataset.state !== file.state) {
    if (tile) watch.unobserve(tile);
    tile = drawTile(file);
    tiles.set(file.id, tile);
    const known = gallery.picture(file.id);
    if (known && file.state === 'READY') tile.querySelector('.ch-shot')!.replaceChildren(known);
  }
  if (file.thumbnail) gallery.offer(file.id, file.thumbnail);
  return tile;
}

/** Puts the nodes in this order, moving only those that are out of place. */
function arrange(parent: Element, nodes: Element[]): void {
  nodes.forEach((node, index) => {
    if (parent.children[index] !== node) parent.insertBefore(node, parent.children[index] ?? null);
  });
  while (parent.children.length > nodes.length) parent.lastElementChild!.remove();
}

function written(message: Message): HTMLLIElement {
  const author = message.author === 'SUPPORT' ? 'Suporte' : 'Você';
  const row = make('li', '', 'ch-message');
  row.dataset.author = message.author;
  const time = make('p', '', 'ch-time ch-only-c');
  time.append(make('span', hour(message.created_at)), make('span', shortDay(message.created_at)));
  const entry = make('div', '', 'ch-entry');
  entry.append(make('p', author, 'ch-author ch-only-c'), make('p', message.body, 'ch-body'), make('ul', '', 'ch-thumbs ch-attached'));
  row.append(make('p', longDay(message.created_at), 'ch-day ch-only-b'), time, entry,
    make('p', author + ' · ' + hour(message.created_at), 'ch-stamp ch-only-b'));
  return row;
}

function drawMessages(messages: Message[]): void {
  let day = '';
  arrange(element('messages'), messages.map((message) => {
    let row = drawn.get(message.id);
    if (!row) {
      row = written(message);
      drawn.set(message.id, row);
    }
    arrange(row.querySelector('.ch-attached')!, message.files.map(tileOf));
    const label = row.querySelector<HTMLElement>('.ch-day')!;
    label.hidden = label.textContent === day;
    day = label.textContent ?? '';
    return row;
  }));
}

function closeViewer(): void {
  viewing?.abort();
  viewing = undefined;
  stopMedia();
  element('viewer-media').replaceChildren();
  say(element('viewer-status'), '');
  const dialog = element<HTMLDialogElement>('viewer');
  if (dialog.open) dialog.close();
}

const NOT_LOADED = 'O anexo não carregou. O endereço vale 5 minutos: abra de novo.';
const NOT_PLAYED = 'Este navegador não reproduz este vídeo. Abra o chamado no aplicativo ou em outro navegador.';

/** A refused address and an unknown format look alike to a player: asking the
 *  address again, for one byte, tells them apart. */
async function answers(address: string, signal: AbortSignal): Promise<boolean> {
  try {
    const response = await fetch(address, {
      headers: { Range: 'bytes=0-0' }, cache: 'no-store', redirect: 'error', credentials: 'omit', referrerPolicy: 'no-referrer', signal,
    });
    void response.body?.cancel();
    return response.ok;
  } catch {
    return false;
  }
}

/** The full file, through a short link asked for at the moment of opening. */
async function openFile(file: FileItem): Promise<void> {
  closeViewer();
  const controller = viewing = new AbortController();
  const picture = file.kind === 'PICTURE';
  const line = element('viewer-status');
  text('viewer-title', picture ? 'Foto' : 'Gravação');
  element<HTMLDialogElement>('viewer').showModal();
  say(line, 'Abrindo…');
  try {
    const answer = record(await request('helpdesk/files/' + file.id + '/link', {}, controller.signal));
    if (controller.signal.aborted) return;
    const address = capabilityPath(answer.url, '/v1/helpdesk/content/' + file.id);
    const media = picture ? make('img') : make('video');
    if (media instanceof HTMLImageElement) media.alt = 'Foto enviada neste chamado';
    else media.controls = true;
    const give = (message: string) => {
      stopMedia();
      element('viewer-media').replaceChildren();
      say(line, message, true);
    };
    media.onerror = async () => {
      media.onerror = null;
      const code = media instanceof HTMLVideoElement ? media.error?.code : 0;
      const format = code === MediaError.MEDIA_ERR_DECODE ||
        (code === MediaError.MEDIA_ERR_SRC_NOT_SUPPORTED && await answers(address, controller.signal));
      if (!controller.signal.aborted) give(format ? NOT_PLAYED : NOT_LOADED);
    };
    // A browser without the video codec may still play the sound alone.
    if (media instanceof HTMLVideoElement) media.onloadedmetadata = () => { if (!media.videoWidth) give(NOT_PLAYED); };
    media.src = address;
    element('viewer-media').replaceChildren(media);
    say(line, '');
  } catch (error) {
    if (controller.signal.aborted) return;
    if (session && error instanceof Failure && error.status === 401) return expire();
    say(line, helpMessage(error), true);
  }
}

function drawSteps(data: Report): void {
  const { status, created_at } = data.report;
  const { current, names } = steps(status);
  const answered = data.messages.filter((message) => message.author === 'SUPPORT').at(-1)?.created_at ?? '';
  const dates = [created_at, current ? answered : '', status === 'CLOSED' ? data.closed_at : ''];
  element('steps').querySelectorAll('li').forEach((step, index) => {
    step.className = index < current ? 'is-done' : index === current ? 'is-now' : '';
    if (index === current) step.setAttribute('aria-current', 'step');
    else step.removeAttribute('aria-current');
    step.querySelector('strong')!.textContent = names[index];
    step.querySelector('small')!.textContent = dates[index] ? when(dates[index]) : '';
  });
}

/** Draws the report; `quiet` is a read in the background, which never moves the
 *  person from where they are. No read takes away what they typed or chose. */
function showReport(data: Report, quiet = false): void {
  const { id, number, subject, category: kind, status, created_at } = data.report;
  const opening = report?.report.id !== id;
  const news = quiet && !opening && data.messages.at(-1)?.id !== report!.messages.at(-1)?.id;
  // What was said about the last send is old once something new arrives.
  if (news && !element('reply-status').hasAttribute('data-error')) say(element('reply-status'), '');
  holdReply(id);
  gone = false;
  report = data;
  if (!quiet) {
    view('report');
    failures = 0;
    readAt = Date.now();
  }
  // A conversation scrolls inside its box, a protocol with the page.
  const thread = element('thread');
  const inner = getComputedStyle(thread).overflowY === 'auto';
  const atEnd = inner ? thread.scrollHeight - thread.scrollTop - thread.clientHeight < 32
    : scrollY > 0 && document.documentElement.scrollHeight - scrollY - innerHeight < 32;

  text('report-protocol', '#' + number);
  text('report-title', subject);
  element('report-meta').replaceChildren(make('span', CATEGORIES[kind] ?? kind),
    make('span', 'aberto em ' + when(created_at), 'ch-only-c'), make('span', STATUSES[status] ?? status));
  drawSteps(data);
  if (opening) {
    element('messages').replaceChildren();
    drawn.clear();
  }
  drawMessages(data.messages);
  text('report-note', NOTES[status] ?? '');

  const closed = status === 'CLOSED';
  // What was not sent stays to be copied for as long as the page holds it.
  const unsent = closed && (!!input('reply').value || files.reply.length > 0);
  if (closed && !unsent) resetReply();
  element('reply-form').classList.toggle('is-closed', closed);
  show('reply-form', !closed || unsent);
  show('closer', !closed);
  if (!quiet || closed) {
    show('close-confirm', false);
    show('close', true);
  }
  if (unsent) say(element('reply-status'), 'Este chamado foi encerrado e não aceita respostas. Copie o seu texto antes de sair.', true);

  if (inner && (!quiet || atEnd)) thread.scrollTop = thread.scrollHeight;
  else if (!inner && quiet && atEnd) scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' });

  const last = data.messages.at(-1);
  const row = rows.get(id);
  if (row) {
    fillRow(row, {
      ...data.report,
      last_message_author: data.report.last_message_author || (last?.author ?? ''),
      last_message_preview: data.report.last_message_preview || oneLine(last?.body ?? ''),
    });
  }
  markOpen();
}

async function openReport(id: string): Promise<void> {
  showReport(parseReport(await request('helpdesk/reports/' + id + '/read')));
  element('report-title').focus();
}

function stopRefresh(): void {
  clearTimeout(refresh);
  reading?.abort();
  reading = undefined;
}

/** Only an open report that is on screen is read again. */
function schedule(): void {
  clearTimeout(refresh);
  if (!session || busy || reading || gone || screen !== 'report' || !report || report.report.status === 'CLOSED' || document.visibilityState === 'hidden') return;
  refresh = window.setTimeout(() => void readAgain(), Math.max(0, readAt + refreshDelay(failures) - Date.now()));
}

async function readAgain(): Promise<void> {
  const controller = reading = new AbortController();
  try {
    const data = parseReport(await request('helpdesk/reports/' + report!.report.id + '/read', {}, controller.signal));
    if (controller.signal.aborted) return;
    failures = 0;
    readAt = Date.now();
    showReport(data, true);
  } catch (error) {
    if (controller.signal.aborted) return;
    if (error instanceof Failure && error.status === 401) return expire();
    if (error instanceof Failure && error.code === 'helpdesk.not-found') {
      gone = true;
      say(element('reply-status'), helpMessage(error), true);
    }
    failures++;
    readAt = Date.now();
  } finally {
    if (reading === controller) {
      reading = undefined;
      schedule();
    }
  }
}

function fillRow(row: HTMLLIElement, item: Summary): void {
  const button = row.firstElementChild as HTMLButtonElement;
  const status = STATUSES[item.status] ?? item.status;
  const subject = make('span', '', 'ch-subject');
  subject.append(make('strong', item.subject), make('span', CATEGORIES[item.category] ?? item.category, 'ch-only-c'));
  const time = make('span', '', 'ch-when');
  time.append(make('span', listTime(item.last_message_at), 'ch-only-b'), make('span', when(item.last_message_at), 'ch-only-c'));
  const meter = make('span', '', 'ch-meter');
  meter.setAttribute('aria-hidden', 'true');
  const { current } = steps(item.status);
  meter.append(...[0, 1, 2].map((index) => make('i', '', index <= current ? 'is-on' : '')));
  const state = make('span', '', 'ch-state ch-only-c');
  state.append(meter, make('span', status));
  const parts: Node[] = [make('span', '#' + item.number, 'ch-num ch-only-c'), subject, make('span', preview(item), 'ch-preview ch-only-b'),
    time, state, make('span', status + ' · #' + item.number, 'ch-tag ch-only-b')];
  if (item.unread) {
    const flag = make('span', '', 'ch-flag');
    flag.append(make('span', 'Nova resposta'));
    parts.push(flag);
  }
  parts.push(make('span', 'Abrir', 'ch-open ch-only-c'));
  button.classList.toggle('is-new', item.unread);
  button.disabled = !!busy;
  button.replaceChildren(...parts);
}

function summaryRow(item: Summary): HTMLLIElement {
  let row = rows.get(item.id);
  if (!row) {
    row = make('li');
    const button = make('button', '', 'ch-item');
    button.type = 'button';
    button.onclick = () => void run(element('list-status'), 'Abrindo o chamado…', () => openReport(item.id));
    row.append(button);
    rows.set(item.id, row);
  }
  fillRow(row, item);
  return row;
}

/** A new report is offered only once the server has answered the list, so nobody writes one it will refuse. */
function offerNew(full = false): void {
  show('new', listed && !full);
  show('new-here', listed && !full);
  show('new-hint', listed && !full);
  show('retry', !listed);
}

async function loadReports(more = false, signal = busy?.signal): Promise<void> {
  let page: ReportPage;
  try {
    page = parsePage(await request('helpdesk/reports/list', more && cursor ? { cursor, limit: 20 } : { limit: 20 }, signal));
  } catch (error) {
    if (!signal?.aborted) {
      if (error instanceof Failure && error.code === 'helpdesk.unavailable') {
        listed = false;
        text('open-count', '');
      }
      if (!listed) offerNew();
    }
    throw error;
  }
  const list = element('reports');
  const added = page.items.map(summaryRow);
  if (more) list.append(...added);
  else list.replaceChildren(...added);
  cursor = page.next_cursor;
  markOpen();
  show('more', !!cursor);
  show('empty', !list.children.length);
  const full = page.open_count >= page.open_limit;
  text('open-count', 'Em aberto: ' + page.open_count + ' de ' + page.open_limit + '.' +
    (full ? ' Responda em um deles ou encerre um para abrir outro.' : ''));
  listed = true;
  offerNew(full);
}

/** The list beside a conversation follows what was just sent or closed. */
async function reloadList(): Promise<void> {
  listing?.abort();
  const controller = listing = new AbortController();
  try {
    await loadReports(false, controller.signal);
  } catch (error) {
    // Anything else shows on the next time the list is asked for.
    if (!controller.signal.aborted && error instanceof Failure && error.status === 401) expire();
  }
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
  stopRefresh();
  listing?.abort();
  closeViewer();
  draftOwner = keepDrafts && old ? old.owner : '';
  if (!draftOwner) clearDrafts();
  // A send stopped here has no one left to report it: drafts that stay lose its progress.
  for (const form of FORMS) {
    for (const item of files[form]) if (item.state === 'waiting') item.note = '';
    renderFiles(form);
    say(element(form + '-status'), '');
  }
  report = undefined;
  cursor = null;
  watch.disconnect();
  gallery.clear();
  rows.clear();
  drawn.clear();
  tiles.clear();
  element('reports').replaceChildren();
  element('messages').replaceChildren();
  for (const id of ['member-name', 'session-note', 'open-count', 'report-title', 'report-protocol', 'report-meta', 'report-note', 'list-status']) text(id, '');
  for (const note of element('steps').querySelectorAll('small')) note.textContent = '';
  input('key').value = input('code').value = '';
  drawCode();
  main.dataset.screen = 'entrar';
  show('visual', false);
  keyForm.clear();
  codeForm.clear();
  show('member', false);
  show('auth', true);
  listed = false;
  show('new', false);
  show('new-here', false);
  show('new-hint', false);
  show('retry', false);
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
  drawCode();
  show('auth', false);
  show('member', true);
  show('visual', true);
  listed = false;
  show('new', false);
  show('new-here', false);
  show('new-hint', false);
  show('retry', false);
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

/** The boxes of the Protocolo view repeat what the real field holds. */
function drawCode(): void {
  const code = webCode(input('code').value);
  const boxes = element('code-cells');
  // More than fits in the boxes shows in the plain field.
  boxes.parentElement!.classList.toggle('is-over', code.length > 8);
  Array.from(boxes.children).forEach((box, index) => {
    box.textContent = code[index] ?? '';
    box.classList.toggle('is-caret', index === code.length);
  });
}

const categoryError = () => category ? '' : 'Escolha o assunto.';
const codeForm = guard({ code: () => codeError(input('code').value) });
const keyForm = guard({ key: () => accountKeyError(input('key').value) });
const createForm = guard({
  category: categoryError,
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
    category, subject: tidySubject(input('subject').value), body: input('body').value.trim(),
    app_version: '', os_version: '', device_model: '', file_ids,
  };
  let data: Report;
  try {
    data = parseReport(await request('helpdesk/reports', { client_token: clientToken('create', payload), ...payload }));
  } catch (error) {
    // The count on screen is behind: reading it again also takes the button away.
    if (error instanceof Failure && error.code === 'helpdesk.open-limit') void reloadList();
    if (!restartFiles('create', error)) throw error;
    throw new Notice('Um anexo já não podia ser usado. Confira na lista se o chamado já não foi aberto; se não, envie de novo, que os anexos vão outra vez.');
  }
  resetCreate();
  showReport(data);
  say(element('reply-status'), 'Chamado aberto.');
  element('report-title').focus();
  void reloadList();
}).then(() => revealRefusal('create')));
onSubmit('reply-form', replyForm, () => void run(element('reply-status'), 'Enviando…', async () => {
  const { id } = report!.report;
  const file_ids = await upload('reply');
  const payload = { body: input('reply').value.trim(), file_ids };
  let data: Report;
  try {
    data = parseReport(await request('helpdesk/reports/' + id + '/messages',
      { client_token: clientToken('reply:' + id, payload), ...payload }));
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
  void reloadList();
}).then(() => revealRefusal('reply')));

for (const form of FORMS) input(form + '-files').addEventListener('change', () => choose(form));
for (const back of document.querySelectorAll<HTMLButtonElement>('.ch [data-back]')) back.onclick = backToList;
element('logout').onclick = () => exit('Você saiu.');
element('refresh').onclick = element('retry').onclick = () => void refreshList();
element('more').onclick = () => void run(element('list-status'), 'Carregando…', () => loadReports(true));
element('new').onclick = element('new-here').onclick = () => {
  view('create');
  element('create-title').focus();
};
for (const button of visuals) button.onclick = () => chooseVisual(button.dataset.visual as Visual);
for (const button of categories) button.onclick = () => {
  chooseCategory(button.dataset.category!);
  if (element('category').hasAttribute('aria-invalid')) fieldError('category', categoryError());
};
element('key-toggle').onclick = () => {
  const opened = element('key-box').classList.toggle('is-open');
  element('key-toggle').setAttribute('aria-expanded', String(opened));
  if (opened) input('key').focus();
};
input('code').addEventListener('input', drawCode);
input('body').addEventListener('input', countBody);
element('viewer-close').onclick = closeViewer;
element('viewer').addEventListener('close', () => { if (!element<HTMLDialogElement>('viewer').open) closeViewer(); });
document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'hidden') stopRefresh();
  else schedule();
});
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
  const data = parseReport(await request('helpdesk/reports/' + report!.report.id + '/close'));
  // Closing on purpose gives up what was being written.
  resetReply();
  showReport(data);
  say(element('reply-status'), 'Chamado encerrado.');
  element('report-title').focus();
  void reloadList();
});

applyVisual(visual);
drawCode();
show('auth', true);
window.addEventListener('pagehide', () => exit(''));
window.addEventListener('pageshow', (event) => { if (event.persisted) exit('Entre novamente.'); });
