// Moderation queue and decisions (B-BR-BO-20..23).

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, clear, Commands, facts, field, node, PagedList, when, type Page } from './dom.js';
import { recount } from './overview.js';

export const MODERATION_PATH = '/admin/moderation/';
const CASES = '/v1/admin/moderation/cases';

const TYPES: Record<string, string> = {
  OBSERVATION: 'Preço informado',
  CONTRIBUTION: 'Contribuição',
  DISPUTE: 'Contestação de preço',
  CONTRIBUTOR: 'Contribuidor',
  EVIDENCE: 'Foto de preço',
  COMMENT: 'Comentário em posto',
  STATION_CLAIM: 'Pedido de posto',
  QUALITY_REPORT: 'Relato de qualidade',
  FORUM_POST: 'Publicação do fórum',
  FORUM_COMMENT: 'Comentário do fórum',
  COMMUNITY_ACCOUNT: 'Conta da comunidade',
  DRIVER_PHOTO: 'Foto de perfil',
  CHARGING_OBSERVATION: 'Relato de recarga',
};
const STATUS: Record<string, string> = { OPEN: 'Aberto', IN_REVIEW: 'Em análise', RESOLVED: 'Resolvido', REJECTED: 'Denúncia recusada' };
const PRIORITY: Record<string, string> = { P1: 'Urgente', P2: 'Média', P3: 'Baixa' };
const REASONS: Record<string, string> = {
  SPAM: 'Spam', HARASSMENT: 'Ofensa ou assédio', VOTE_GAMING: 'Manipulação de votos', OFF_TOPIC: 'Fora do assunto',
  IMPERSONATION: 'Se passa por outra pessoa', OTHER: 'Outro motivo',
  DEFAMATION: 'Calúnia ou difamação', ILLEGAL: 'Conteúdo ilegal', SEXUAL: 'Conteúdo sexual', VIOLENCE: 'Violência ou ameaça', HATE: 'Discurso de ódio',
  NOTE_REVIEW: 'Texto novo para ler', INACCURATE: 'Informação errada', PRIVATE_DATA: 'Dados pessoais',
};
const ACTIONS: Record<string, [button: string, history: string]> = {
  REVIEW: ['Colocar em análise', 'Colocado em análise'],
  INVALIDATE: ['Retirar conteúdo', 'Conteúdo retirado'],
  RESOLVE: ['Encerrar sem retirar', 'Encerrado'],
  DISMISS: ['Recusar denúncia', 'Denúncia recusada'],
  BLOCK: ['Bloquear contribuidor', 'Contribuidor bloqueado'],
};
// The text of a charging report is public only after somebody reads it, so the
// same three decisions say what happens to that text.
const CHARGING_ACTIONS: typeof ACTIONS = {
  DISMISS: ['Publicar o texto', 'Texto publicado'],
  RESOLVE: ['Manter o relato sem o texto', 'Relato mantido sem o texto'],
  INVALIDATE: ['Retirar o relato', 'Relato retirado'],
};
const CONFIRM: Record<string, string> = {
  INVALIDATE: 'Retirar este conteúdo do ar?',
  BLOCK: 'Bloquear este contribuidor? Ele deixa de contribuir.',
};
const FACTS: Record<string, string> = {
  fuel: 'Combustível', unit: 'Unidade', condition: 'Condição', contributions: 'Contribuições', hidden: 'Ocultas',
  role: 'Função pedida', occurred_on: 'Data do fato', symptom: 'Sintoma', kind: 'Tipo', category: 'Categoria', reports: 'Denúncias recebidas', connector: 'Conector',
};

const VISIBILITY: Record<string, string> = {
  VISIBLE: 'No ar', PUBLIC: 'No ar', PUBLISHED: 'No ar', ACTIVE: 'Ativo', HIDDEN: 'Oculto', REMOVED: 'Removido', DELETED: 'Apagado', STORED: 'Guardado', PENDING: 'Pendente',
  PENDING_REVIEW: 'Aguardando revisão', DRAFT: 'Rascunho', REJECTED: 'Rejeitado',
};
export const FUELS: Record<string, string> = {
  GASOLINE: 'Gasolina', GASOLINE_REGULAR: 'Gasolina comum', GASOLINE_ADDITIVED: 'Gasolina aditivada', GASOLINE_PREMIUM_GRADE: 'Podium', ETHANOL: 'Etanol',
  DIESEL: 'Diesel', DIESEL_S10: 'Diesel S10', DIESEL_S500: 'Diesel S500', CNG: 'GNV', GNV: 'GNV', LPG: 'GLP', LPG_P13: 'Botijão de 13 kg',
};

interface Case {
  id: string;
  target_type: string;
  target_id: string;
  status: string;
  priority: string;
  reason: string;
  detail: string;
  opened_at: string;
}

interface Detail {
  case: Case;
  content: null | {
    state: string;
    author: string;
    title: string;
    body: string;
    created_at: string | null;
    station: null | { id: string; name: string; uf: string };
    facts: Record<string, unknown>;
  };
  history: { action: string; reason: string; actor: string; occurred_at: string }[];
  allowed: string[];
}

interface Queue extends Page<Case> {
  counts: { target_type: string; open: number }[];
}

const label = (labels: Record<string, string>, code: string): string => labels[code] ?? code;
const actionLabels = (item: Case, action: string): [button: string, history: string] =>
  (item.target_type === 'CHARGING_OBSERVATION' ? CHARGING_ACTIONS[action] : undefined) ?? ACTIONS[action] ?? [action, action];

export class ModerationView {
  private generation = 0;
  private readonly queue: PagedList<Case>;
  private readonly commands = new Commands('moderation-status', 'moderation-detail-error');

  constructor(private readonly api: AdminApi) {
    const type = node<HTMLSelectElement>('moderation-type');
    this.queue = new PagedList<Case>('moderation', async (cursor) => {
      const query = new URLSearchParams();
      if (type.value !== '') query.set('target_type', type.value);
      if (cursor !== '') query.set('cursor', cursor);
      const page = await this.api.read<Queue>(`${CASES}?${query.toString()}`);
      this.showTypes(type, page.counts);
      return page;
    }, (list, item) => {
      const row = add(list, 'li');
      button(row, `${label(TYPES, item.target_type)} · ${label(REASONS, item.reason)} · ${label(PRIORITY, item.priority)}`, () => void this.open(item.id));
      add(row, 'span', `${label(STATUS, item.status)} · desde ${when(item.opened_at)}`);
    }, 'Nenhuma denúncia aguardando.');
    type.addEventListener('change', () => { this.close(); void this.queue.load(); });
  }

  load(): void {
    void this.queue.load();
  }

  leave(): void {
    this.close();
    this.queue.leave();
  }

  reset(): void {
    this.commands.reset();
    node<HTMLSelectElement>('moderation-type').value = '';
  }

  private close(): void {
    ++this.generation;
    node('moderation-detail').hidden = true;
    clear(node('moderation-case'));
    node('moderation-detail-error').textContent = '';
  }

  // The filter shows what is open; the chosen type stays even when it empties.
  private showTypes(select: HTMLSelectElement, counts: Queue['counts']): void {
    const chosen = select.value;
    const open = new Map(counts.map((c) => [c.target_type, c.open]));
    if (chosen !== '' && !open.has(chosen)) open.set(chosen, 0);
    clear(select);
    add(select, 'option', 'Todas', { value: '' });
    for (const [type, total] of open) add(select, 'option', `${label(TYPES, type)} (${total})`, { value: type });
    select.value = chosen;
  }

  private async open(id: string): Promise<void> {
    this.close();
    const ticket = this.generation;
    try {
      const detail = await this.api.read<Detail>(`${CASES}/${encodeURIComponent(id)}`);
      if (ticket === this.generation) this.show(detail);
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      node('moderation-error').textContent = errorMessage(failure);
    }
  }

  private show(detail: Detail): void {
    const box = node('moderation-case');
    const { case: item, content } = detail;
    add(box, 'h3', label(TYPES, item.target_type));
    facts(box, [['Situação', label(STATUS, item.status)], ['Motivo da denúncia', label(REASONS, item.reason)], ['Detalhe da denúncia', item.detail], ['Recebida em', when(item.opened_at)], ['Referência', item.target_id]]);
    this.showReports(box, content?.facts.report_details);
    add(box, 'h3', 'Conteúdo denunciado');
    if (content === null) {
      add(box, 'p', 'O conteúdo não existe mais.');
    } else {
      this.showContent(box, item, content);
    }
    if (detail.history.length > 0) {
      add(box, 'h3', 'Decisões anteriores');
      const list = add(box, 'ul', '', { class: 'admin-list' });
      for (const past of detail.history) {
        const row = add(list, 'li');
        add(row, 'strong', actionLabels(item, past.action)[1]);
        add(row, 'span', ` · ${past.actor} · ${when(past.occurred_at)} · ${past.reason}`);
      }
    }
    this.showDecision(box, detail);
    node('moderation-detail').hidden = false;
  }

  // What the people who reported wrote, without who they are (B-BR-BO-20).
  private showReports(box: HTMLElement, reports: unknown): void {
    if (!Array.isArray(reports) || reports.length === 0) return;
    add(box, 'h3', 'O que as pessoas escreveram');
    add(box, 'p', 'Os textos mais novos, até cinco. Um texto pode revelar quem denunciou: não o repita na decisão.');
    const list = add(box, 'ul', '', { class: 'admin-list' });
    for (const { reason, detail } of reports as { reason: string; detail: string }[]) add(list, 'li', `${label(REASONS, reason)}: ${detail}`);
  }

  private showContent(box: HTMLElement, item: Case, content: NonNullable<Detail['content']>): void {
    const { price_milli_brl: price, photo_alias: photo, ...rest } = content.facts;
    const station = content.station === null ? '' : [content.station.name, content.station.uf].filter(Boolean).join(' · ');
    facts(box, [
      ['Estado', label(VISIBILITY, content.state)], ['Autor', content.author], ['Posto', station], ['Criado em', content.created_at === null ? '' : when(content.created_at)],
      ['Preço', typeof price === 'number' ? (price / 1000).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL', minimumFractionDigits: 3 }) : ''],
      ...Object.entries(rest).filter(([name, value]) => name in FACTS && value !== null && value !== '').map(([name, value]): [string, string] => [FACTS[name] ?? name, name === 'fuel' ? label(FUELS, String(value)) : String(value)]),
    ]);
    if (content.title !== '') add(box, 'p', content.title, { class: 'admin-quote-title' });
    if (content.body !== '') add(box, 'p', content.body, { class: 'admin-quote' });
    if (item.target_type === 'DRIVER_PHOTO' && typeof photo === 'string') {
      add(box, 'img', '', { class: 'admin-photo', alt: 'Foto de perfil denunciada', src: `/v1/community/drivers/${encodeURIComponent(photo)}/photo` });
    }
  }

  private showDecision(box: HTMLElement, detail: Detail): void {
    if (detail.allowed.length === 0) return;
    const form = add(box, 'div', '', { class: 'admin-form' });
    add(form, 'h3', 'Decidir');
    const reason = field(form, 'moderation-reason', 'Motivo da decisão (10 a 200 caracteres)', 'textarea', { rows: '3', maxlength: '200' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    for (const action of detail.allowed) {
      button(actions, actionLabels(detail.case, action)[0], () => this.decide(detail.case, action, reason.value.trim()));
    }
  }

  private decide(item: Case, action: string, reason: string): void {
    if (Array.from(reason).length < 10) {
      node('moderation-detail-error').textContent = 'Explique a decisão em 10 a 200 caracteres.';
      return;
    }
    const question = CONFIRM[action];
    if (question !== undefined && !window.confirm(question)) return;
    const path = `${CASES}/${item.id}/${action === 'BLOCK' ? 'block' : 'decide'}`;
    const body = action === 'BLOCK' ? { reason } : { action, reason };
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      await this.api.send(path, body, operation);
      void recount(this.api, 'moderation');
      if (ticket !== this.generation) return;
      this.close();
      await this.queue.load(`${actionLabels(item, action)[1]}.`);
    });
  }
}
