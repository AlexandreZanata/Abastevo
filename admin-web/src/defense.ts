// The area Defesa: what the active defence sees, what it did and what the
// owner lets it do (B-BR-BO-80..89, docs/security/active-defense.md).

import { ApiError, errorMessage, isUnauthorized, type AdminApi } from './api.js';
import {
  ADVICES, CAUSES, CLOSED, ENDED_STATES, FAILURES, MODES, ORDERS, RULES, SERVERS, SEVERITIES, STATES, WHY, answered, answerText, clock, count, dollars,
  followed, minutesAgo, modeName, modesInForce, modeText, number, place, rank, serverName, serverNames, silences, unsure, words, type Hold, type Incident, type Minute,
  type Overview, type Sent, type Server,
} from './defensewords.js';
import { add, button, checkbox, clear, Commands, facts, menuCount, node, openPart, PagedList, when, type Page } from './dom.js';
import { reasonError } from './validators.js';

export const DEFENSE_PATH = '/admin/defense/';
const DEFENSE = '/v1/admin/defense';
const INCIDENTS = `${DEFENSE}/incidents`;
// After an order the page asks again for one minute, then stops: a request on
// a timer would keep the session of an empty chair alive.
const ASK_EVERY_MS = 4_000;
const ASK_TIMES = 15;

const chip = (parent: HTMLElement, text: string, tone = ''): HTMLElement => add(parent, 'span', text, { class: 'portal-chip', ...(tone === '' ? {} : { 'data-tone': tone }) });

export class DefenseView {
  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private data: Overview | null = null;
  private incident: Incident | null = null;
  private drawn = '';
  // What the owner marked in the open incident, by connection.
  private marks = new Map<string, boolean>();
  private readonly history: PagedList<Incident>;
  private readonly commands = new Commands('defense-status', 'defense-error');
  // Stopping never waits for another order.
  private readonly stopping = new Commands('defense-status', 'defense-error');
  private asked = 0; // the newest order: an older one no longer writes

  constructor(private readonly api: AdminApi) {
    this.history = new PagedList<Incident>('defense-incidents', (cursor) => this.api.read<Page<Incident>>(cursor === '' ? INCIDENTS : `${INCIDENTS}?${new URLSearchParams({ cursor }).toString()}`),
      (list, item) => this.row(list, item), 'Nenhum incidente nos últimos 180 dias.');
    node('defense-refresh').addEventListener('click', () => void this.refresh());
    node('defense-stop').addEventListener('click', () => this.stop());
    node('defense-release-all').addEventListener('click', () => this.releaseAll());
    node('defense-ai-switch').addEventListener('click', () => this.switchAI());
    node('defense-test-notice').addEventListener('click', () => this.test('notice'));
    node('defense-test-ai').addEventListener('click', () => this.test('ai'));
  }

  load(): void {
    void this.refresh();
  }

  leave(): void {
    ++this.generation;
    clearTimeout(this.timer);
    this.data = null;
    this.incident = null;
    this.drawn = '';
    this.marks.clear();
    this.history.leave();
    for (const id of ['modes', 'servers', 'open', 'peaks', 'chart', 'case', 'holds', 'providers', 'orders']) clear(node(`defense-${id}`));
    for (const id of ['state', 'summary', 'read', 'status', 'error', 'start', 'peak', 'end', 'ai-state', 'ai-note', 'notices', 'tally', 'holds-status', 'open-note', 'changed']) node(`defense-${id}`).textContent = '';
    for (const id of ['requests', 'slowed', 'refused', 'failed']) node(`defense-${id}`).textContent = '—';
    node('defense-detail').hidden = true;
    node<HTMLButtonElement>('defense-stop').disabled = false;
    node<HTMLInputElement>('defense-reason').value = '';
  }

  reset(): void {
    this.commands.reset();
    this.stopping.reset();
  }

  // Reads everything again. A late answer never paints over a newer page.
  private async refresh(): Promise<void> {
    void this.history.load();
    node('defense-error').textContent = '';
    await this.read(this.generation);
  }

  private async read(ticket: number): Promise<Overview | null> {
    try {
      const data = await this.api.read<Overview>(DEFENSE);
      if (ticket !== this.generation) return null;
      this.data = data;
      this.show(data);
      return data;
    } catch (failure) {
      if (ticket === this.generation && !isUnauthorized(failure)) {
        node<HTMLButtonElement>('defense-stop').disabled = false; // what is on the screen may be over
        node('defense-error').textContent = `${errorMessage(failure)}${this.data === null ? '' : ` Os dados na tela são das ${clock(this.data.now)}.`}`;
      }
      return null;
    }
  }

  private show(data: Overview): void {
    const { servers } = data;
    node('defense-read').textContent = `Lido às ${clock(data.now)}.`;
    menuCount('defense', data.open.filter((i) => i.severity !== 'low').length);
    this.showState(data, servers);
    this.showModes(data);
    this.showServers(data, servers);
    this.showOpen(data);
    this.showHour(servers.filter((s) => s.fresh));
    this.showPeaks(servers.filter((s) => s.fresh));
    this.showHolds(servers);
    this.showAI(data);
    this.showAgain(data);
  }

  // Follows the open detail. The owner may be reading or marking it, so it is
  // drawn again only when it changed.
  private showAgain(data: Overview): void {
    const { incident } = this;
    if (incident === null) return;
    const again = data.open.find((i) => i.id === incident.id);
    if (again !== undefined) this.showIncident(again);
    else if (incident.closed_at === null || ['wanted', 'asking'].includes(incident.ai.state)) void this.find(incident.id, this.generation);
  }

  // An incident that is no longer in the list of the open ones.
  private async find(id: string, ticket: number): Promise<Incident | null> {
    try {
      const found = await this.api.read<Incident>(`${INCIDENTS}/${id}`);
      if (ticket !== this.generation) return null;
      if (this.incident?.id === id) this.showIncident(found);
      return found;
    } catch {
      return null; // the next reading tries again
    }
  }

  // The one line that answers "are we protected now?".
  private showState(data: Overview, servers: Server[]): void {
    const { mode, revision } = data.settings;
    const alive = servers.filter((s) => s.fresh);
    const silent = servers.filter((s) => !s.fresh);
    const holds = alive.reduce((total, s) => total + s.status.holds.length, 0);
    const working = alive.filter((s) => s.mode !== 'off');
    const lost = unsure(servers);
    let named = silent;
    let [state, summary, tone] = ['Vigiando', '', 'ok'];
    if (mode === 'off' && working.length > 0) {
      [state, summary, tone] = ['Desligando', `Você desligou a defesa, e falta a confirmação de: ${serverNames(working)}. Isso leva até 20 segundos.`, 'wait'];
    } else if ((!data.ready || data.ceiling === 'off') && working.length === 0) {
      [state, tone] = ['Desligada', ''];
      summary = data.ceiling === 'off' ? 'Este servidor não permite a defesa. Ela só pode ser liberada na configuração do servidor.'
        : 'A configuração da defesa neste servidor tem um erro. O registro do servidor diz qual.';
      named = silent.filter((s) => !s.ended); // this server ended its own on purpose
    } else if (mode === 'off' && alive.length === 0 && lost.length > 0) {
      [state, summary, tone] = ['Desligada, sem confirmação', 'Não dá para saber se ela parou. As medidas em vigor vão até a hora marcada; para parar já, use o comando no servidor.', 'wait'];
    } else if (mode === 'off') {
      // Nobody is slowed only when every server said so.
      const free = lost.length === 0 && holds === 0;
      [state, summary, tone] = ['Desligada', `${free ? 'Nada é contado e ninguém é desacelerado.' : 'Os servidores que deram notícias pararam de contar. As medidas já tomadas vão até a hora marcada.'} As outras proteções do servidor continuam.`, ''];
    } else if (alive.length === 0) {
      const last = servers[0];
      [state, tone] = [last === undefined ? 'Sem notícias' : `Sem notícias há ${minutesAgo(last.reported_at, data.now)} min`, 'wait'];
      summary = 'Nenhum servidor está respondendo sobre a defesa. O site pode estar normal: confira Indicadores.';
      named = [];
    } else if (alive.some((s) => s.revision < revision)) {
      [state, summary, tone] = ['Esperando a confirmação', `Você escolheu “${modeName(mode)}”. Os servidores confirmam em até 20 segundos.`, 'wait'];
    } else if (working.length < alive.length) {
      [state, summary, tone] = [working.length === 0 ? 'Parada' : 'Parada em um servidor', 'Veja o motivo em Servidores.', 'wait'];
    } else {
      summary = [`Modo ${modesInForce(alive)}.`,
        data.open.length === 0 ? 'Nenhum incidente aberto.' : `${count(data.open.length, 'incidente aberto', 'incidentes abertos')}.`,
        holds > 0 ? `${count(holds, 'conexão desacelerada', 'conexões desaceleradas')} agora.` : lost.length > 0 ? '' : 'Ninguém está desacelerado.'].filter(Boolean).join(' ');
    }
    if (named.length > 0) {
      tone = 'wait';
      summary += ` ${silences(named, data.now, mode === 'off')}`;
    }
    const badge = node('defense-state');
    badge.textContent = state;
    badge.setAttribute('data-tone', tone);
    node('defense-summary').textContent = summary;
    node<HTMLButtonElement>('defense-stop').disabled = mode === 'off';
  }

  private showModes(data: Overview): void {
    const list = node('defense-modes');
    clear(list);
    for (const [mode, name] of MODES) {
      const row = add(list, 'li');
      const line = add(row, 'div', '', { class: 'admin-row' });
      add(line, 'strong', name);
      const current = data.settings.mode === mode;
      if (current) chip(line, 'Escolhido', mode === 'off' ? '' : 'ok');
      add(row, 'p', modeText(mode, data.servers));
      const denied = mode !== 'off' && (!data.ready || rank(mode) > rank(data.ceiling));
      if (denied) add(row, 'p', 'O servidor não permite este modo. A permissão fica na configuração do servidor.');
      // A server that was stopped alone comes back with the same choice made again.
      const again = current && mode !== 'off' && data.servers.some((s) => s.fresh && s.why === 'stopped');
      if (current && !again) continue;
      button(add(row, 'div', '', { class: 'admin-actions' }), again ? `Voltar para “${name}”` : `Mudar para “${name}”`, () => this.choose(mode)).disabled = denied;
    }
    const { changed_at: at, changed_by: by } = data.settings;
    node('defense-changed').textContent = by === 'install' ? 'Ninguém mudou o modo até agora.' : `Última mudança em ${when(at)}, ${by === 'server' ? 'pelo comando no servidor' : 'por este painel'}.`;
  }

  private showServers(data: Overview, servers: Server[]): void {
    const list = node('defense-servers');
    clear(list);
    if (servers.length === 0) add(list, 'li', data.ceiling === 'off' ? 'A defesa não está ligada em nenhum servidor.' : 'Nenhum servidor deu notícias ainda.');
    for (const s of servers) {
      const row = add(list, 'li');
      const line = add(row, 'div', '', { class: 'admin-row' });
      add(line, 'strong', serverName(s.server));
      if (!s.fresh) chip(line, `Sem notícias há ${minutesAgo(s.reported_at, data.now)} min`, 'wait');
      else if (s.revision < data.settings.revision) chip(line, 'Ainda não confirmou', 'wait');
      else chip(line, modeName(s.mode), s.mode === 'off' ? '' : 'ok');
      const { status } = s;
      add(row, 'span', `${count(status.clients, 'conexão contada', 'conexões contadas')} · ${count(status.holds.length, 'desacelerada', 'desaceleradas')} · última notícia às ${clock(s.reported_at)} · no ar desde ${when(s.started_at)}`);
      const why = words(WHY, s.why);
      if (why !== '') add(row, 'p', why);
      if (status.full) add(row, 'p', 'A memória da defesa encheu há pouco: conexões demais ao mesmo tempo. As menos suspeitas são esquecidas primeiro, e as contagens de todo mundo continuam.', { class: 'admin-badge' });
    }
  }

  private showOpen(data: Overview): void {
    const list = node('defense-open');
    clear(list);
    for (const item of data.open) this.row(list, item);
    node('defense-open-note').textContent = data.open.length === 0 ? '' : 'Incidentes abertos. Escolha um para ver os números e decidir.';
    if (data.open.length === 0) add(list, 'li', 'Nenhum incidente aberto agora.');
  }

  private row(list: HTMLElement, item: Incident): void {
    const row = add(list, 'li');
    button(row, words(RULES, item.rule), () => {
      this.showIncident(item);
      openPart('defense-detail');
      // The frame opens the tab of the part after its own turn.
      void Promise.resolve().then(() => node('defense-detail-title').focus());
    });
    const line = add(row, 'span');
    add(line, 'time', when(item.opened_at), { datetime: item.opened_at });
    add(line, 'span', ` · ${words(SERVERS, item.server)} · ${number.format(item.count)} em ${item.minutes} min · ${count(item.clients, 'conexão', 'conexões')}`);
    const tags = add(row, 'div', '', { class: 'admin-row' });
    chip(tags, `Gravidade ${words(SEVERITIES, item.severity).toLowerCase()}`, item.severity === 'low' ? '' : 'wait');
    chip(tags, item.closed_at === null ? 'Aberto' : 'Encerrado', item.closed_at === null ? 'wait' : '');
    if (item.closed_at === null && item.can_slow && item.suspects.some((s) => s.state === 'offered')) chip(tags, 'Espera a sua aprovação', 'wait');
    if (item.verdict !== '') chip(tags, item.verdict === 'real' ? 'Ataque de verdade' : 'Alarme falso');
  }

  private showHour(servers: Server[]): void {
    const hour: Minute[] = Array.from({ length: 60 }, (_, at) => servers.reduce((sum, s) => {
      const one = s.status.minutes[at];
      return one === undefined ? sum : {
        requests: sum.requests + one.requests, reads: sum.reads + one.reads, slowed: sum.slowed + one.slowed, refused: sum.refused + one.refused, busy: sum.busy + one.busy, failed: sum.failed + one.failed,
      };
    }, { requests: 0, reads: 0, slowed: 0, refused: 0, busy: 0, failed: 0 }));
    const total = (field: keyof Minute): string => (servers.length === 0 ? '—' : number.format(hour.reduce((sum, m) => sum + m[field], 0)));
    for (const field of ['requests', 'slowed', 'refused', 'failed'] as const) node(`defense-${field}`).textContent = total(field);
    const chart = node('defense-chart');
    clear(chart);
    chart.hidden = servers.length === 0;
    const top = hour.reduce((best, m, at) => (m.requests > (hour[best]?.requests ?? 0) ? at : best), 0);
    const most = hour[top]?.requests ?? 0;
    hour.forEach((m, at) => {
      const bar = add<HTMLProgressElement>(chart, 'progress', '', at === top && most > 0 ? { class: 'admin-peak' } : {});
      bar.max = most || 1;
      bar.value = m.requests;
      bar.title = `Há ${59 - at} min: ${number.format(m.requests)} pedidos, ${number.format(m.slowed)} desacelerados`;
    });
    node('defense-start').textContent = servers.length === 0 ? '' : 'há 1 hora';
    node('defense-end').textContent = servers.length === 0 ? '' : 'agora';
    node('defense-peak').textContent = most === 0 ? 'Nenhum pedido contado nesta hora' : `Maior minuto: há ${59 - top} min, ${number.format(most)} pedidos`;
  }

  // How close each rule came to its limit. It answers, before anybody lets the
  // defence act, whether ordinary traffic would fire it.
  private showPeaks(servers: Server[]): void {
    const list = node('defense-peaks');
    clear(list);
    for (const rule of Object.keys(RULES)) {
      const found = servers.flatMap((s) => s.status.peaks.filter((p) => p.rule === rule));
      if (found.length === 0) continue;
      const percent = Math.max(...found.map((p) => p.percent));
      const row = add(list, 'div');
      add(row, 'dt', words(RULES, rule));
      const value = add(row, 'dd');
      const bar = add<HTMLProgressElement>(value, 'progress', '', { 'aria-hidden': 'true' });
      bar.max = 100;
      bar.value = Math.min(100, percent);
      add(value, 'span', percent >= 100 ? `passou do limite (${number.format(percent)}%)` : `chegou a ${percent}% do limite`);
    }
    if (list.firstChild === null) add(list, 'p', 'Os números aparecem quando a defesa estiver ligada.');
  }

  private showIncident(item: Incident): void {
    const before = this.incident;
    const box = node('defense-case');
    const drawn = JSON.stringify([item, this.data?.worker.providers.length ?? 0]);
    if (drawn === this.drawn) return;
    this.drawn = drawn;
    // The clients that wait for the owner start marked. One that shows up later
    // does not: the owner has not seen it yet.
    if (before?.id !== item.id) this.marks = new Map(item.suspects.map((s) => [s.ref, s.state === 'offered']));
    // A mark is about a connection that waits. Released, it is a new question.
    for (const s of item.suspects) if (s.state !== 'offered' && s.state !== 'no_room' && before?.suspects.find((old) => old.ref === s.ref)?.state !== s.state) this.marks.delete(s.ref);
    this.incident = item;
    const focused = document.activeElement?.getAttribute('data-key') ?? ''; // only this box has keys
    clear(box);
    const states = Object.entries(item.regions).sort(([, a], [, b]) => b - a).slice(0, 6).map(([region, total]) => `${place(region)} ${number.format(total)}`).join(', ');
    add(box, 'h3', words(RULES, item.rule));
    facts(box, [
      ['Situação', item.closed_at === null ? 'Aberto' : `Encerrado em ${when(item.closed_at)}. ${words(CLOSED, item.close_reason)}.`],
      ['Gravidade', words(SEVERITIES, item.severity)],
      ['Contagem mais alta', `${number.format(item.count)} em ${item.minutes} min. O limite é ${number.format(item.limit)}.`],
      ['Servidor', words(SERVERS, item.server)],
      ['Começou', when(item.opened_at)],
      ['Último sinal', when(item.last_at)],
      ['Conexões envolvidas', number.format(item.clients)],
      ['Estado aproximado', states],
      ['Voltou', item.reopened === 0 ? '' : count(item.reopened, 'vez', 'vezes')],
      ['Atenção', item.limit_hit ? 'A defesa chegou a um limite dela e não segurou todas as conexões.' : ''],
    ]);
    this.showSuspects(box, item);
    this.showGuess(box, item);
    add(box, 'h3', 'O que foi, na verdade?');
    add(box, 'p', item.verdict === '' ? 'A sua resposta mede quantas vezes a defesa erra. Ela não muda nenhuma medida.' : `Você respondeu: ${item.verdict === 'real' ? 'ataque de verdade' : 'alarme falso'}.`);
    const verdict = add(box, 'div', '', { class: 'admin-actions' });
    if (item.verdict !== 'real') button(verdict, 'Ataque de verdade', () => this.judge(item, 'real'));
    if (item.verdict !== 'false_alarm') button(verdict, 'Alarme falso', () => this.judge(item, 'false_alarm'));
    node('defense-detail').hidden = false;
    for (const action of box.querySelectorAll<HTMLElement>('button')) action.setAttribute('data-key', action.textContent ?? '');
    if (focused === '') return;
    // The owner goes on where they were, also when the new facts moved it.
    [...box.querySelectorAll<HTMLElement>('input'), ...box.querySelectorAll<HTMLElement>('button')].find((e) => e.getAttribute('data-key') === focused)?.focus({ preventScroll: true });
  }

  private showSuspects(box: HTMLElement, item: Incident): void {
    add(box, 'h3', 'Conexões vistas');
    if (item.suspects.length === 0) {
      add(box, 'p', 'Esta regra soma todo mundo e não aponta uma conexão.');
      return;
    }
    add(box, 'p', 'O nome é sorteado e não revela o endereço. Uma conexão de celular pode ser usada por muitas pessoas ao mesmo tempo.');
    const list = add(box, 'ul', '', { class: 'admin-list' });
    const open = item.closed_at === null;
    const inputs: [string, HTMLInputElement][] = [];
    for (const s of item.suspects) {
      const row = add(list, 'li');
      const text = `Conexão ${s.ref}`;
      // The owner can also slow one that was released or that found no place.
      if (open && item.can_slow && ['offered', 'no_room', 'released'].includes(s.state)) {
        const input = checkbox(row, text, this.marks.get(s.ref) ?? false);
        input.setAttribute('data-key', s.ref);
        input.addEventListener('change', () => this.marks.set(s.ref, input.checked));
        inputs.push([s.ref, input]);
      } else add(row, 'strong', text);
      add(row, 'span', `${place(s.region)} · ${number.format(s.count)} · ${words(open ? STATES : ENDED_STATES, s.state)}${open && s.until !== undefined && s.state === 'slowed' ? ` até ${clock(s.until)}` : ''}`);
    }
    if (inputs.length === 0) return;
    add(box, 'p', 'Desacelerar deixa a conexão continuar mais devagar, por tempo limitado. A hora do fim aparece em Medidas em vigor, e você pode liberar antes.');
    button(add(box, 'div', '', { class: 'admin-actions' }), 'Desacelerar as marcadas', () => this.approve(item, inputs.filter(([, input]) => input.checked).map(([ref]) => ref)), 'btn-dark');
  }

  // The facts come before the guess, and the guess says that it is one.
  private showGuess(box: HTMLElement, item: Incident): void {
    const { ai } = item;
    add(box, 'h3', 'Palpite da IA (acerto ainda não medido)');
    if (ai.state === 'answered') {
      facts(box, [['Causa provável', words(CAUSES, ai.cause)], ['O que sugere', words(ADVICES, ai.advice)], ['Quem respondeu', `${ai.provider}, em ${when(ai.at)}`]]);
    } else {
      add(box, 'p', { none: 'Ninguém perguntou à IA sobre este incidente.', wanted: 'A pergunta espera a vez.', asking: 'A pergunta foi enviada.',
        failed: `Sem palpite: ${words(FAILURES, ai.failure)}.` }[ai.state] ?? ai.state);
    }
    const providers = this.data?.worker.providers.length ?? 0;
    if (providers === 0) add(box, 'p', 'Nenhum provedor de IA foi configurado no servidor. A defesa não precisa dele para funcionar.');
    else if (ai.state !== 'wanted' && ai.state !== 'asking') button(add(box, 'div', '', { class: 'admin-actions' }), ai.state === 'none' ? 'Pedir palpite' : 'Pedir outro palpite', () => this.ask(item));
  }

  private showHolds(servers: Server[]): void {
    const list = node('defense-holds');
    clear(list);
    const holds = servers.filter((s) => s.fresh).flatMap((s) => s.status.holds.map((hold) => ({ s, hold })));
    const lost = unsure(servers);
    node('defense-holds-status').textContent = [holds.length > 0 ? `${count(holds.length, 'conexão está mais lenta', 'conexões estão mais lentas')} por causa da defesa.` : lost.length > 0 ? '' : 'Ninguém está desacelerado agora.',
      lost.length > 0 ? `Sem notícias de ${serverNames(lost)}: as medidas de lá, se houver, vão até a hora marcada.` : ''].filter(Boolean).join(' ');
    node<HTMLButtonElement>('defense-release-all').disabled = holds.length === 0;
    for (const { s, hold } of holds) {
      const row = add(list, 'li');
      add(row, 'strong', `Conexão ${hold.ref}`);
      add(row, 'span', `${place(hold.region)} · ${words(RULES, hold.rule)} · ${words(SERVERS, s.server)}`);
      add(row, 'span', `Desde ${clock(hold.since)}, termina às ${clock(hold.until)} · ${count(hold.refused, 'pedido segurado', 'pedidos segurados')}`);
      button(add(row, 'div', '', { class: 'admin-actions' }), 'Liberar', () => this.release(s, hold));
    }
  }

  private showAI(data: Overview): void {
    const { worker, settings, tally } = data;
    const configured = worker.providers.length > 0;
    node('defense-ai-state').textContent = !configured ? 'Nenhum provedor de IA foi configurado no servidor.' : settings.ai ? 'A IA dá um palpite em cada incidente novo.' : 'A IA só responde quando você pede.';
    const change = node<HTMLButtonElement>('defense-ai-switch');
    change.textContent = settings.ai ? 'Parar os palpites automáticos' : 'Ligar os palpites automáticos';
    change.disabled = !configured && !settings.ai;
    node<HTMLButtonElement>('defense-test-ai').disabled = !configured || !worker.fresh;
    const list = node('defense-providers');
    clear(list);
    for (const p of worker.providers) {
      const row = add(list, 'li');
      const line = add(row, 'div', '', { class: 'admin-row' });
      add(line, 'strong', p.name);
      if (p.halted) chip(line, 'Parado até amanhã: cobrou mais do que o previsto', 'wait');
      add(row, 'span', `Hoje: ${dollars(p.today_usd)} de ${dollars(p.daily_usd)} · ${number.format(p.calls_today)} de ${count(p.daily_calls, 'pergunta', 'perguntas')}`);
      add(row, 'span', `Neste mês: ${dollars(p.month_usd)} de ${dollars(p.monthly_usd)}`);
    }
    // The worker reports rarely while the defence is not allowed.
    const rests = data.ceiling === 'off';
    node('defense-ai-note').textContent = rests ? 'As perguntas descansam enquanto o servidor não permite a defesa.' : worker.reported_at === null ? 'O programa que envia avisos e perguntas ainda não deu notícias.'
      : worker.fresh ? '' : `O programa que envia avisos e perguntas está sem notícias desde ${when(worker.reported_at)}.`;
    node('defense-notices').textContent = rests ? 'Os avisos descansam enquanto o servidor não permite a defesa.' : !worker.fresh ? 'O programa que envia os avisos não está dando notícias: por enquanto você só vê os incidentes aqui.'
      : worker.notices ? 'Os avisos vão para o mesmo canal dos outros alertas do servidor.' : 'Nenhum endereço de aviso foi configurado no servidor: você só vê os incidentes aqui.';
    node<HTMLButtonElement>('defense-test-notice').disabled = !worker.notices || !worker.fresh;
    node('defense-tally').textContent = `Nas últimas duas semanas: ${count(tally.real, 'ataque de verdade', 'ataques de verdade')}, ${count(tally.false_alarms, 'alarme falso', 'alarmes falsos')} e ${count(tally.unjudged, 'incidente sem resposta', 'incidentes sem resposta')}.`;
    const orders = node('defense-orders');
    clear(orders);
    for (const o of data.orders.slice(0, 10)) {
      const row = add(orders, 'li');
      add(row, 'time', when(o.created_at), { datetime: o.created_at });
      add(row, 'strong', words(ORDERS, o.kind));
      const waiting = Date.parse(o.expires_at) > Date.parse(data.now);
      // An order for everybody can miss one server.
      const missing = o.kind !== 'release_all' ? [] : data.servers.filter((s) => !o.answers.some((a) => a.server === s.server));
      add(row, 'span', [answerText(o) || (waiting ? 'Esperando.' : 'Sem resposta. O pedido venceu.'),
        o.answers.length > 0 && missing.length > 0 ? `${serverNames(missing)}: ${waiting ? 'esperando' : 'sem resposta'}.` : ''].filter(Boolean).join(' '));
    }
    if (data.orders.length === 0) add(orders, 'li', 'Nenhum pedido nesta semana.');
  }

  // Orders. The server answers at once; the processes answer later. outcome
  // gives the words of what really happened, or nothing while it is not known.
  private send(path: string, body: Record<string, unknown>, sent: string, outcome: (data: Overview, answer: Sent) => string | Promise<string>, commands = this.commands): void {
    const ticket = this.generation;
    void commands.run(path, body, async (operation) => {
      const order = ++this.asked;
      let answer: Sent;
      try {
        answer = await this.api.send(path, body, operation);
      } catch (failure) {
        if (ticket === this.generation && failure instanceof ApiError && failure.status === 409) void this.read(ticket);
        throw failure;
      }
      if (ticket !== this.generation || order !== this.asked) return;
      node('defense-status').textContent = `${sent} Esperando a confirmação…`;
      this.follow(ticket, order, ASK_TIMES, sent, (data) => outcome(data, answer));
    }).then((went) => this.waited(went, ticket));
  }

  private waited(went: boolean, ticket: number): void {
    if (!went && ticket === this.generation) node('defense-error').textContent = 'O pedido anterior ainda está sendo enviado, e este não foi. Tente de novo em alguns segundos.';
  }

  private follow(ticket: number, order: number, left: number, sent: string, outcome: (data: Overview) => string | Promise<string>): void {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void (async () => {
      const data = await this.read(ticket);
      if (ticket !== this.generation || order !== this.asked) return;
      const said = data === null ? '' : await outcome(data);
      if (ticket !== this.generation || order !== this.asked) return;
      if (said !== '') {
        node('defense-status').textContent = `${sent} ${said}`;
        void this.history.load();
      } else if (left > 1) this.follow(ticket, order, left - 1, sent, outcome);
      else node('defense-status').textContent = `${sent} Ainda sem confirmação. Use Atualizar para ver de novo.`;
    })(), ASK_EVERY_MS);
  }

  private settle(mode: string, reason: string, sent: string, commands = this.commands): void {
    this.send(`${DEFENSE}/settings`, { mode, revision: this.data?.settings.revision ?? 1, reason }, sent, (data, answer) => followed(data, mode, answer.revision ?? 0), commands);
  }

  private choose(mode: string): void {
    if (this.data === null) return;
    const written = node<HTMLInputElement>('defense-reason').value.trim();
    const reason = written === '' ? `Modo da defesa mudado para “${modeName(mode)}” no painel` : written;
    const invalid = reasonError(reason);
    if (invalid !== null) {
      node('defense-error').textContent = invalid;
      return;
    }
    if (window.confirm(`Mudar a defesa para “${modeName(mode)}” nos dois servidores? ${modeText(mode, this.data.servers)}`)) this.settle(mode, reason, `Modo “${modeName(mode)}” escolhido.`);
  }

  // It needs no reading: the page may have none when it matters most. The server
  // accepts off whatever the revision is.
  private stop(): void {
    if (window.confirm('Parar a defesa nos dois servidores agora? Todas as medidas terminam e nada mais é contado. As outras proteções do servidor continuam.')) {
      this.settle('off', 'Defesa parada pelo botão Parar tudo do painel', 'Ordem de parar enviada.', this.stopping);
    }
  }

  private switchAI(): void {
    if (this.data === null) return;
    const { ai } = this.data.settings;
    const question = ai ? 'Parar os palpites automáticos da IA?' : 'Ligar os palpites automáticos? A cada incidente novo, um provedor de fora recebe só totais, horários e estados aproximados. Nunca endereço, conta ou texto.';
    // Only this switch goes: the mode on an old screen must not go with it.
    if (window.confirm(question)) {
      this.send(`${DEFENSE}/settings`, { ai: !ai, reason: ai ? 'Palpites automáticos da IA parados no painel' : 'Palpites automáticos da IA ligados no painel' }, 'Escolha guardada.',
        (data) => (data.settings.ai === ai ? '' : ai ? 'Os palpites automáticos pararam.' : 'Os palpites automáticos estão ligados.'));
    }
  }

  private approve(item: Incident, clients: string[]): void {
    if (clients.length === 0) {
      node('defense-error').textContent = 'Marque pelo menos uma conexão.';
      return;
    }
    if (!window.confirm(`Desacelerar ${count(clients.length, 'conexão', 'conexões')} (${clients.join(', ')}) no ${words(SERVERS, item.server).toLowerCase()}, por tempo limitado?`)) return;
    this.send(`${INCIDENTS}/${item.id}/approve`, { clients, reason: 'Medida aprovada no painel depois de ver os números' }, 'Pedido enviado.', answered);
  }

  private release(server: Server, hold: Hold): void {
    if (!window.confirm(`Liberar a conexão ${hold.ref} agora?`)) return;
    this.send(`${DEFENSE}/clients/${hold.ref}/release`, { instance_id: server.id, reason: 'Conexão liberada no painel' }, 'Pedido enviado.', answered);
  }

  private releaseAll(): void {
    if (!window.confirm('Liberar todas as conexões nos dois servidores? A defesa continua ligada e pode desacelerar de novo.')) return;
    this.send(`${DEFENSE}/release-all`, { reason: 'Todas as conexões liberadas no painel' }, 'Pedido enviado.', answered);
  }

  private test(kind: 'notice' | 'ai'): void {
    if (kind === 'ai' && !window.confirm('Fazer uma pergunta de teste à IA? Ela usa um incidente inventado e gasta uma fração de centavo.')) return;
    this.send(`${DEFENSE}/tests`, { kind, reason: kind === 'ai' ? 'Teste da IA pedido no painel' : 'Teste do aviso pedido no painel' }, 'Teste pedido.',
      (data, answer) => {
        const order = data.orders.find((o) => o.id === answer.order_id);
        return order === undefined || ['', 'running'].includes(order.result) ? '' : answerText(order);
      });
  }

  private ask(item: Incident): void {
    this.send(`${INCIDENTS}/${item.id}/diagnose`, { reason: 'Palpite da IA pedido no painel' }, 'Pergunta enviada.', async (data) => {
      const { ai } = data.open.find((i) => i.id === item.id) ?? await this.find(item.id, this.generation) ?? item;
      if (ai.at === item.ai.at) return '';
      return ai.state === 'answered' ? 'O palpite chegou.' : ai.state === 'failed' ? `Sem palpite: ${words(FAILURES, ai.failure)}.` : '';
    });
  }

  private judge(item: Incident, verdict: 'real' | 'false_alarm'): void {
    const path = `${INCIDENTS}/${item.id}/verdict`;
    const body = { verdict, reason: verdict === 'real' ? 'O dono confirmou que foi um ataque' : 'O dono marcou como alarme falso' };
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      await this.api.send(path, body, operation);
      if (ticket !== this.generation) return;
      node('defense-status').textContent = 'Resposta guardada.';
      // Another incident may be open by now.
      if (this.incident?.id === item.id) this.showIncident({ ...this.incident, verdict });
      void this.refresh();
    }).then((went) => this.waited(went, ticket));
  }
}
