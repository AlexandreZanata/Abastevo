// The review of coin visits, the account in the program and its totals
// (B-BR-COIN-10..13, B-BR-BO-40..44, 50).

import { ApiError, errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, facts, field, menuCount, node, PagedList, when, type Page } from './dom.js';
import { FUELS } from './moderation.js';
import { isUuid, reasonError } from './validators.js';

export const COINS_PATH = '/admin/coins/';
const COINS = '/v1/admin/coins';
const REVIEWS = `${COINS}/reviews`;
const ACCOUNTS = `${COINS}/accounts`;

// What the audit keeps when nobody wrote more (B-BR-BO-44).
const OPENING = 'Leitura da foto para analisar a visita';
const COMPARED = 'Preços conferidos com a foto';
const GONE = 'A foto venceu ou foi apagada. Sem ela a visita não pode ser aprovada.';
const TICK_MS = 30_000;
const MAX_DAYS = 3650;

const FLAGS: Record<string, string> = {
  'no-station-pin': 'Posto sem ponto no mapa', 'external-camera': 'Foto da câmera do sistema', 'similar-photo': 'Foto parecida com outra',
  'unusual-price': 'Preço fora do normal da região', 'new-member': 'Menos de 5 visitas aprovadas', sample: 'Sorteio',
};
const PRESENCE: Record<string, string> = { NEAR: 'Perto do posto', FAR: 'Longe do posto', UNKNOWN: 'Local não confirmado', NO_PIN: 'Posto sem ponto no mapa' };
const REASONS: Record<string, string> = {
  'too-far': 'Longe do posto', 'no-location': 'Local não confirmado', 'price-removed': 'O preço foi retirado', 'own-station': 'Posto da própria pessoa',
  suspended: 'Conta suspensa no programa', blocked: 'Conta bloqueada na comunidade', 'recent-price': 'O preço já era recente',
  'daily-limit': 'Limite do dia', 'station-limit': 'Limite por posto', 'weekly-limit': 'Limite da semana',
  'review-expired': 'O prazo da foto terminou sem decisão', rejected: 'Recusada pela equipe', fraud: 'Fraude', expired: 'Visita antiga, encerrada sem decisão',
};
const UNITS: Record<string, string> = { L: 'por litro', M3: 'por m³', KG_13: 'por botijão de 13 kg' };
const CONDITIONS: Record<string, string> = {
  STANDARD: '', CASH: 'Em dinheiro', DEBIT: 'No débito', CREDIT: 'No crédito', APP: 'Pelo aplicativo', LOYALTY: 'Programa de fidelidade', OTHER: 'Outra condição',
};
const ACCOUNT_STATES: Record<string, string> = { active: 'Ativa', suspended: 'Suspensa', deleted: 'Excluída' };
const SUSPENDED_BY: Record<string, string> = { fraud: 'por fraude', team: 'por decisão da equipe' };

interface Station { id: string; name: string; uf: string }
interface Waiting { id: string; station: Station; coins: number; flags: string[]; presence: string; received_at: string; photo_until: string; unpaid_without_decision: boolean }
interface Price { fuel_product: string; unit: string; condition: string; qualifier: string; amount_milli_brl: number; counts: boolean; unusual: boolean }
interface Visit extends Omit<Waiting, 'station' | 'unpaid_without_decision'> {
  station: Station | null;
  state: string;
  review_state: string;
  reason: string | null;
  external_camera: boolean;
  decided_at: string | null;
  photo_available: boolean;
  prices: Price[];
  driver: { account_id: string | null; public_alias: string; joined_at: string; approved_visits: number; rejected_visits: number; fraud_visits?: number };
  allowed: string[];
}
interface Decided { closed_visits: number; reversed_coins: number; suspended_until: string | null }
interface Suspension { active: boolean; reason: string; from: string; until: string | null }
interface Account {
  account_id: string; public_alias: string; account_status: string; joined_at: string; left_at: string | null; terms_version: string;
  balance: number; pending_coins: number;
  visits: { pending: number; credited: number; approved: number; rejected: number; fraud: number };
  suspension: Suspension | null;
}
interface Totals {
  enabled: boolean; waiting_reviews: number; due_reviews: number; first_photo_until: string | null; oldest_received_at: string | null;
  pending_coins: number; credited_coins: number; exchanged_coins: number;
}

const label = (labels: Record<string, string>, code: string): string => labels[code] ?? code;
const place = (station: Station | null): string => (station === null ? 'Posto já esquecido pela visita' : [station.name, station.uf].filter(Boolean).join(' · '));
const count = (total: number, one: string, many: string): string => `${total.toLocaleString('pt-BR')} ${total === 1 ? one : many}`;
const coins = (total: number): string => count(total, 'moeda', 'moedas');
const price = (milli: number): string => (milli / 1000).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL', minimumFractionDigits: 3 });
const alias = (name: string): string => name || 'Conta sem apelido';
const why = (flags: string[]): string => flags.map((flag, at) => (at === 0 ? label(FLAGS, flag) : label(FLAGS, flag).toLowerCase())).join(', ');
const period = (days: number): string => (days === 0 ? 'sem data para terminar' : `por ${count(days, 'dia', 'dias')}`);
const refused = (failure: unknown, ...codes: string[]): boolean => failure instanceof ApiError && codes.includes(failure.code);

const ended = (until: string): boolean => !(Date.parse(until) > Date.now());

// "3 h 20 min" between two moments, never less than a minute.
function span(from: number, to: number): string {
  const minutes = Math.floor((to - from) / 60_000);
  if (minutes < 1) return 'menos de 1 min';
  const [hours, rest] = [Math.floor(minutes / 60), minutes % 60];
  return [hours > 0 ? `${hours} h` : '', rest > 0 ? `${rest} min` : ''].filter(Boolean).join(' ');
}

function timeLeft(until: string): string {
  if (ended(until)) return 'Prazo encerrado';
  const left = span(Date.now(), Date.parse(until));
  return `${['menos de 1 min', '1 min', '1 h'].includes(left) ? 'Falta' : 'Faltam'} ${left}`;
}

// The whole queue in one sentence: how many, since when and until when.
function queueSummary({ waiting_reviews: total, oldest_received_at: oldest, first_photo_until: until }: Totals): string {
  if (total === 0 || oldest === null || until === null) return '';
  const [one, age] = [total === 1, span(Date.parse(oldest), Date.now())];
  return [
    `${count(total, 'visita espera', 'visitas esperam')} análise.`, `${one ? 'Ela' : 'A mais antiga'} chegou há ${age}.`,
    ended(until) ? 'O prazo da foto terminou. Atualize a fila.' : `${one ? 'A foto' : 'A primeira foto'} vence em ${span(Date.now(), Date.parse(until))}.`,
  ].join(' ');
}

// Moves the reader to a part that just appeared. The frame of the panel shows
// a part in a tab only after its own turn, hence the pause.
async function reach(id: string): Promise<void> {
  await null;
  node(id).focus();
}

function situation(visit: Visit): string {
  if (visit.state === 'CREDITED') return 'Moedas creditadas';
  if (visit.state === 'CLOSED') return 'Encerrada sem moedas';
  return visit.review_state === 'WAITING' ? 'Aguardando análise' : visit.review_state === 'APPROVED' ? 'Aprovada, esperando a liberação' : 'Sem análise no prazo, esperando a liberação';
}

// Why the server offers fewer decisions than usual, or none.
function limits(visit: Visit): string {
  if (visit.state !== 'PENDING') return 'Esta visita já foi encerrada e não muda mais.';
  if (visit.allowed.length === 0) return 'Esta visita é da conta ligada a você. Outra pessoa da equipe precisa decidir.';
  return visit.review_state === 'APPROVED' ? 'Esta visita já foi aprovada. Ela ainda pode ser recusada ou marcada como fraude até as moedas serem liberadas.' : '';
}

function suspensionText(held: Suspension | null): string {
  if (held === null) return 'Nenhuma';
  const by = label(SUSPENDED_BY, held.reason);
  if (!held.active) return `Encerrada em ${when(held.until)}. Começou em ${when(held.from)}, ${by}.`;
  return `Suspensa ${by} desde ${when(held.from)}, ${held.until === null ? 'sem data para terminar' : `até ${when(held.until)}`}`;
}

// The two controls of a suspension; days() answers null when they say nothing valid.
function suspensionTerm(form: HTMLElement, id: string): () => number | null {
  const days = field(form, id, `Dias de suspensão (1 a ${MAX_DAYS.toLocaleString('pt-BR')})`, 'input', { type: 'number', min: '1', max: String(MAX_DAYS), step: '1', inputmode: 'numeric' });
  const forever = checkbox(form, 'Sem data para terminar');
  forever.addEventListener('change', () => { days.disabled = forever.checked; });
  return () => {
    if (forever.checked) return 0;
    const total = Number(days.value.trim());
    return Number.isInteger(total) && total >= 1 && total <= MAX_DAYS ? total : null;
  };
}
const TERM_ERROR = `Informe de 1 a ${MAX_DAYS.toLocaleString('pt-BR')} dias, ou marque “Sem data para terminar”.`;

export class CoinsView {
  private generation = 0;
  private accountGeneration = 0;
  private active = false;
  private timer: ReturnType<typeof setInterval> | undefined;
  private visit: Visit | null = null;
  private photo: 'closed' | 'open' | 'gone' = 'closed';
  private photoBox: HTMLElement | null = null;
  private account = '';
  private totals: Totals | null = null;
  private readonly queue: PagedList<Waiting>;
  private readonly decisions = new Commands('coins-detail-status', 'coins-detail-error');
  private readonly suspensions = new Commands('coins-account-status', 'coins-account-error');

  constructor(private readonly api: AdminApi, private readonly allows: (permission: string) => boolean) {
    this.queue = new PagedList<Waiting>('coins-queue', (cursor) => this.api.read<Page<Waiting>>(`${REVIEWS}?${new URLSearchParams({ cursor }).toString()}`), (list, item) => {
      const row = add(list, 'li');
      button(row, place(item.station), () => void this.open(item.id));
      const line = add(row, 'span');
      add(line, 'time', timeLeft(item.photo_until), { datetime: item.photo_until });
      add(line, 'span', ` · ${[coins(item.coins), why(item.flags), label(PRESENCE, item.presence)].join(' · ')}`);
      if (item.unpaid_without_decision) add(row, 'span', 'Sem decisão, fecha com zero moedas', { class: 'portal-chip', 'data-tone': 'wait' });
    }, 'Nenhuma visita aguardando análise.');
    node('coins-queue-refresh').addEventListener('click', () => this.refresh());
    node('coins-account-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.openAccount(node<HTMLInputElement>('coins-account-id').value.trim().toLowerCase());
    });
  }

  load(): void {
    this.active = true;
    if (!this.allows('coins.review')) return;
    this.timer = setInterval(() => this.tick(), TICK_MS);
    this.refresh();
  }

  // Only a person refreshes: a request on a timer would keep the session of an
  // empty chair alive.
  private refresh(): void {
    void this.queue.load();
    void this.loadTotals();
  }

  leave(): void {
    this.active = false;
    clearInterval(this.timer);
    this.close();
    this.closeAccount();
    this.queue.leave();
    node<HTMLInputElement>('coins-account-id').value = '';
    node('coins-program-error').textContent = '';
    this.showQueue(null);
    for (const id of ['waiting', 'pending', 'credited', 'exchanged', 'enabled']) node(`coins-${id}`).textContent = '—';
  }

  reset(): void {
    this.decisions.reset();
    this.suspensions.reset();
  }

  private async loadTotals(): Promise<void> {
    node('coins-program-error').textContent = '';
    try {
      const totals = await this.api.read<Totals>(`${COINS}/overview`);
      if (!this.active) return;
      const shown = { waiting: totals.waiting_reviews, pending: totals.pending_coins, credited: totals.credited_coins, exchanged: totals.exchanged_coins };
      for (const [id, value] of Object.entries(shown)) node(`coins-${id}`).textContent = value.toLocaleString('pt-BR');
      node('coins-enabled').textContent = totals.enabled ? 'ligado' : 'desligado';
      menuCount('coin-reviews', totals.waiting_reviews);
      this.showQueue(totals);
    } catch (failure) {
      if (this.active && !isUnauthorized(failure)) node('coins-program-error').textContent = errorMessage(failure);
    }
  }

  // An unreviewed flagged visit earns nothing, so short time is said first
  // (B-BR-BO-50).
  private showQueue(totals: Totals | null): void {
    this.totals = totals;
    const [soon, warning] = [totals?.due_reviews ?? 0, node('coins-queue-due')];
    node('coins-queue-summary').textContent = totals === null ? '' : queueSummary(totals);
    warning.hidden = soon === 0;
    warning.textContent = soon === 0 ? '' : `${count(soon, 'foto vence', 'fotos vencem')} em menos de 6 horas. Comece por ${soon === 1 ? 'ela' : 'elas'}.`;
  }

  private tick(): void {
    if (this.totals !== null) node('coins-queue-summary').textContent = queueSummary(this.totals);
    for (const id of ['coins-queue-list', 'coins-case']) {
      for (const clock of node(id).querySelectorAll('time')) clock.textContent = timeLeft(clock.getAttribute('datetime') ?? '');
    }
    if (this.visit?.photo_available === true && this.photo !== 'gone' && ended(this.visit.photo_until)) this.losePhoto();
  }

  private close(): void {
    ++this.generation;
    this.dropPhoto();
    this.visit = null;
    this.photoBox = null;
    node('coins-detail').hidden = true;
    clear(node('coins-case'));
    node('coins-detail-status').textContent = '';
    node('coins-detail-error').textContent = '';
  }

  private async open(id: string): Promise<void> {
    this.close();
    const ticket = this.generation;
    node('coins-queue-error').textContent = '';
    try {
      const visit = await this.api.read<Visit>(`${REVIEWS}/${encodeURIComponent(id)}`);
      if (ticket === this.generation) this.show(visit);
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      node('coins-queue-error').textContent = errorMessage(failure);
    }
  }

  // Prices and photo come first and together: the review compares them.
  private show(visit: Visit): void {
    this.visit = visit;
    const box = node('coins-case');
    add(box, 'h3', place(visit.station));
    const limit = limits(visit);
    if (limit !== '') add(box, 'p', limit, { class: 'admin-badge' });
    this.showPrices(box, visit.prices);
    if (visit.state === 'PENDING') this.showPhoto(box, visit);
    add(box, 'h3', 'Sobre a visita');
    facts(box, [
      ['Situação', situation(visit)],
      ['Motivo do encerramento', visit.reason === null ? '' : label(REASONS, visit.reason)],
      ['Moedas', visit.state === 'CLOSED' ? '' : coins(visit.coins)],
      ['Por que precisa de análise', why(visit.flags)],
      ['Distância', label(PRESENCE, visit.presence)],
      ['Câmera', visit.external_camera ? 'Câmera do sistema' : 'Câmera do aplicativo'],
      ['Recebida em', when(visit.received_at)],
      ['Decidida em', visit.decided_at === null ? '' : when(visit.decided_at)],
    ]);
    const { driver } = visit;
    // A server that does not say it yet is not a clean record.
    const { fraud_visits: fraud } = driver;
    add(box, 'h3', 'Motorista');
    facts(box, [
      ['Apelido público', alias(driver.public_alias)], ['No programa desde', when(driver.joined_at)],
      ['Análises anteriores', `${count(driver.approved_visits, 'aprovada', 'aprovadas')}, ${count(driver.rejected_visits, 'recusada', 'recusadas')}${fraud === undefined ? '' : `, ${fraud === 0 ? 'nenhuma' : fraud.toLocaleString('pt-BR')} com fraude`}`],
    ]);
    if (fraud) add(box, 'p', 'Já teve visita marcada como fraude.', { class: 'admin-badge' });
    const { account_id: account } = driver;
    if (account !== null) button(add(box, 'div', '', { class: 'admin-actions' }), 'Ver conta no programa', () => void this.openAccount(account));
    if (visit.allowed.length > 0) this.showDecision(box, visit);
    node('coins-detail').hidden = false;
    void reach('coins-detail-title');
  }

  private showPrices(box: HTMLElement, prices: Price[]): void {
    add(box, 'h3', 'Preços enviados');
    if (prices.length === 0) {
      add(box, 'p', 'A visita já esqueceu os preços.');
      return;
    }
    const list = add(box, 'dl', '', { class: 'admin-facts coins-prices' });
    for (const item of prices) {
      const row = add(list, 'div');
      add(row, 'dt', label(FUELS, item.fuel_product));
      add(row, 'dd', `${price(item.amount_milli_brl)} ${label(UNITS, item.unit)}`);
      const qualifier = item.qualifier === '' || item.qualifier === 'STANDARD' ? '' : ` (${item.qualifier})`;
      const notes = [`${label(CONDITIONS, item.condition)}${qualifier}`, item.unusual ? 'fora do normal da região' : '', item.counts ? '' : 'não vale mais: foi retirado ou recusado'].filter(Boolean);
      if (notes.length > 0) add(row, 'dd', notes.join(' · '));
    }
  }

  private showPhoto(box: HTMLElement, visit: Visit): void {
    add(box, 'h3', 'Foto da placa');
    this.photoBox = add(box, 'div', '', { class: 'admin-case' });
    if (!visit.photo_available) {
      this.losePhoto();
      return;
    }
    const left = add(box, 'p');
    add(left, 'time', timeLeft(visit.photo_until), { datetime: visit.photo_until });
    add(left, 'span', ` · a foto pode ser analisada até ${when(visit.photo_until)}`);
    const opener = button(add(this.photoBox, 'div', '', { class: 'admin-actions' }), 'Abrir foto', () => void this.openPhoto(visit, opener), 'btn-dark');
    add(this.photoBox, 'p', 'A abertura fica registrada na auditoria com o seu nome.');
  }

  // The server writes the audit before the first byte (B-BR-BO-41).
  private async openPhoto(visit: Visit, opener: HTMLButtonElement): Promise<void> {
    const ticket = this.generation;
    const error = node('coins-detail-error');
    error.textContent = '';
    opener.disabled = true;
    try {
      const content = await this.api.openDocument(`${REVIEWS}/${visit.id}/photo`, OPENING);
      const picture = await createImageBitmap(content).catch(() => null);
      if (ticket !== this.generation || this.photo === 'gone') picture?.close();
      else if (picture === null) error.textContent = 'A foto não pôde ser mostrada. Tente abrir de novo.';
      else this.drawPhoto(picture);
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      // The photo left first: show what the visit still accepts.
      if (refused(failure, 'admin.not-found')) await this.open(visit.id);
      else error.textContent = errorMessage(failure);
    } finally {
      opener.disabled = false;
    }
  }

  // Drawn, not linked: no address of the photo exists in the page (B-BR-BO-44).
  private drawPhoto(picture: ImageBitmap): void {
    if (this.photoBox === null) return;
    this.photo = 'open';
    clear(this.photoBox);
    const frame = add(this.photoBox, 'div', '', { class: 'coins-photo', role: 'group', 'aria-label': 'Foto da placa', tabindex: '0' });
    const canvas = add<HTMLCanvasElement>(frame, 'canvas', '', { role: 'img', 'aria-label': 'Foto da placa de preços enviada pelo motorista' });
    canvas.width = picture.width;
    canvas.height = picture.height;
    canvas.getContext('2d')?.drawImage(picture, 0, 0);
    picture.close();
    const size = button(add(this.photoBox, 'div', '', { class: 'admin-actions' }), 'Ver no tamanho real', () => {
      const full = frame.getAttribute('data-full') === 'true';
      frame.setAttribute('data-full', String(!full));
      size.textContent = full ? 'Ver no tamanho real' : 'Ajustar à tela';
    });
    frame.focus();
  }

  // The pixels leave the memory together with the picture.
  private dropPhoto(): void {
    this.photo = 'closed';
    if (this.photoBox === null) return;
    const canvas = this.photoBox.querySelector('canvas');
    if (canvas !== null) canvas.width = canvas.height = 0;
    clear(this.photoBox);
  }

  private losePhoto(): void {
    this.dropPhoto();
    this.photo = 'gone';
    if (this.photoBox !== null) add(this.photoBox, 'p', GONE, { class: 'admin-badge' });
  }

  private showDecision(box: HTMLElement, visit: Visit): void {
    const form = add(box, 'div', '', { class: 'admin-form' });
    add(form, 'h3', 'Decidir');
    const approves = visit.allowed.includes('approve');
    const reason = field(form, 'coins-reason', `Motivo (10 a 500 caracteres${approves ? '; para aprovar, pode ficar em branco' : ''})`, 'textarea', { rows: '3', maxlength: '500' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    if (approves) button(actions, 'Aprovar visita', () => this.decide(visit, 'approve', reason.value.trim() || COMPARED), 'btn-dark');
    if (visit.allowed.includes('reject')) button(actions, 'Recusar visita', () => this.decide(visit, 'reject', reason.value.trim()));
    if (!visit.allowed.includes('fraud')) return;
    const opener = button(actions, 'Marcar fraude', () => {
      fraud.hidden = !fraud.hidden;
      opener.setAttribute('aria-expanded', String(!fraud.hidden));
    });
    opener.setAttribute('aria-expanded', 'false');
    opener.setAttribute('aria-controls', 'coins-fraud');
    const fraud = add(form, 'div', '', { class: 'admin-form', id: 'coins-fraud' });
    fraud.hidden = true;
    add(fraud, 'h3', 'Fraude confirmada');
    add(fraud, 'p', 'Encerra todas as visitas pendentes da conta, retira o saldo e suspende o ganho e a troca de moedas. O Premium já recebido continua.');
    const term = suspensionTerm(fraud, 'coins-fraud-days');
    button(fraud, 'Confirmar fraude', () => {
      const days = term();
      if (days === null) node('coins-detail-error').textContent = TERM_ERROR;
      else this.decide(visit, 'fraud', reason.value.trim(), days);
    }, 'btn-dark');
  }

  private decide(visit: Visit, decision: 'approve' | 'reject' | 'fraud', reason: string, days = 0): void {
    const unseen = decision === 'approve' && this.photo !== 'open';
    const invalid = unseen ? (this.photo === 'gone' ? GONE : 'Abra a foto e compare com os preços antes de aprovar.') : reasonError(reason);
    if (invalid !== null) {
      node('coins-detail-error').textContent = invalid;
      return;
    }
    const where = place(visit.station);
    const question = {
      approve: `Aprovar a visita: ${where}? ${coins(visit.coins)} seguem para a liberação.`,
      reject: `Recusar a visita: ${where}? Ela fecha com zero moedas e não muda mais. A conta não sofre outro efeito.`,
      fraud: `Confirmar fraude na visita: ${where}? Isto encerra todas as visitas pendentes da conta, retira o saldo e suspende a conta no programa ${period(days)}. Uma visita encerrada não reabre e o saldo não volta.`,
    }[decision];
    if (!window.confirm(question)) return;
    const path = `${REVIEWS}/${visit.id}/decide`;
    const body = { decision, reason, ...(decision === 'fraud' ? { suspension_days: days } : {}) };
    const ticket = this.generation;
    void this.decisions.run(path, body, async (operation, waited) => {
      let done: Decided;
      try {
        done = await this.api.send<Decided>(path, body, operation);
      } catch (failure) {
        // Somebody decided first, or the photo left: show what is true now, then say why.
        if (ticket === this.generation && refused(failure, 'coins.closed', 'coins.review-not-ready')) await Promise.all([this.queue.load(), this.open(visit.id)]);
        throw failure;
      }
      if (!this.active || !waited()) return;
      if (ticket === this.generation) this.close();
      if (this.account === visit.driver.account_id) this.closeAccount();
      void reach('coins-queue-title');
      await Promise.all([this.queue.load({
        approve: 'Visita aprovada.',
        reject: 'Visita recusada. Ela fechou com zero moedas.',
        fraud: `Fraude registrada: ${count(done.closed_visits, 'visita encerrada', 'visitas encerradas')}, ${count(done.reversed_coins, 'moeda retirada', 'moedas retiradas')} e conta suspensa ${done.suspended_until === null ? 'sem data para terminar' : `até ${when(done.suspended_until)}`}.`,
      }[decision]), this.loadTotals()]);
    });
  }

  private closeAccount(): void {
    ++this.accountGeneration;
    this.account = '';
    node('coins-account-detail').hidden = true;
    clear(node('coins-account'));
    node('coins-account-status').textContent = '';
    node('coins-account-error').textContent = '';
  }

  private async openAccount(id: string, done = ''): Promise<void> {
    this.closeAccount();
    const ticket = this.accountGeneration;
    const status = node('coins-account-status');
    const error = node('coins-account-error');
    if (!isUuid(id)) {
      error.textContent = 'Informe o ID da conta completo, como aparece em Contas.';
      return;
    }
    node<HTMLInputElement>('coins-account-id').value = id;
    status.textContent = 'Carregando…';
    try {
      const account = await this.api.read<Account>(`${ACCOUNTS}/${encodeURIComponent(id)}`);
      if (ticket !== this.accountGeneration) return;
      this.showAccount(account);
      status.textContent = done;
    } catch (failure) {
      if (ticket !== this.accountGeneration) return;
      status.textContent = done;
      if (!isUnauthorized(failure)) error.textContent = refused(failure, 'admin.not-found') ? 'Esta conta não existe ou nunca entrou no programa.' : errorMessage(failure);
    }
  }

  private showAccount(account: Account): void {
    this.account = account.account_id;
    const box = node('coins-account');
    const { visits, suspension } = account;
    facts(box, [
      ['Apelido público', alias(account.public_alias)], ['ID da conta', account.account_id], ['Situação da conta', label(ACCOUNT_STATES, account.account_status)],
      ['Entrou no programa em', when(account.joined_at)], ['Saiu do programa em', account.left_at === null ? '' : when(account.left_at)], ['Termos aceitos', account.terms_version],
      ['Saldo', coins(account.balance)], ['Pendentes', coins(account.pending_coins)],
      ['Visitas', `${count(visits.pending, 'pendente', 'pendentes')}, ${count(visits.credited, 'creditada', 'creditadas')}`],
      ['Análises', `${count(visits.approved, 'aprovada', 'aprovadas')}, ${count(visits.rejected, 'recusada', 'recusadas')}, ${visits.fraud.toLocaleString('pt-BR')} por fraude`],
      ['Suspensão', suspensionText(suspension)],
    ]);
    const form = add(box, 'div', '', { class: 'admin-form' });
    const held = suspension?.active === true;
    add(form, 'h3', held ? 'Mudar a suspensão' : 'Suspender no programa');
    add(form, 'p', 'A suspensão impede ganhar e trocar moedas. O saldo continua, e a conta segue contribuindo com preços.');
    const reason = field(form, 'coins-suspension-reason', 'Motivo (10 a 500 caracteres)', 'textarea', { rows: '3', maxlength: '500' });
    const term = suspensionTerm(form, 'coins-suspension-days');
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    button(actions, held ? 'Trocar a suspensão' : 'Suspender', () => this.changeSuspension(account, reason.value.trim(), term()), 'btn-dark');
    if (held) button(actions, 'Encerrar a suspensão', () => this.changeSuspension(account, reason.value.trim(), 'lift'));
    node('coins-account-detail').hidden = false;
    void reach('coins-account-title');
  }

  private changeSuspension(account: Account, reason: string, term: number | null | 'lift'): void {
    const invalid = reasonError(reason) ?? (term === null ? TERM_ERROR : null);
    if (invalid !== null || term === null) {
      node('coins-account-error').textContent = invalid ?? '';
      return;
    }
    const lift = term === 'lift';
    const who = alias(account.public_alias);
    if (!window.confirm(lift ? `Encerrar agora a suspensão de ${who}? A conta volta a ganhar e trocar moedas.`
      : `Suspender ${who} no programa ${period(term)}? A conta não ganha nem troca moedas. O saldo continua.`)) return;
    const path = `${ACCOUNTS}/${account.account_id}/suspension`;
    const body = lift ? { action: 'lift', reason } : { action: 'suspend', days: term, reason };
    const ticket = this.accountGeneration;
    void this.suspensions.run(path, body, async (operation) => {
      await this.api.send(path, body, operation);
      if (ticket === this.accountGeneration) await this.openAccount(account.account_id, lift ? 'Suspensão encerrada.' : 'Conta suspensa no programa.');
    });
  }
}
