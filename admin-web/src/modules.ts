// Which modules of the product keep their contract (B-BR-BO-118). It only reads.
// The sentence of a check comes from its contract. What every module has, its
// answers and its jobs, has its words here.

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, clear, node, when } from './dom.js';

export const MODULES_PATH = '/admin/modules/';
export const MODULES_API = '/v1/admin/module-health';

interface Finding { signal: string; says?: string; level: string; detail: string }
interface ModuleSignal extends Finding { rule?: string; look: string; looked_at: string }
interface ModuleIncident extends Finding { module: string; label: string; revision: string; opened_at: string; closed_at: string | null }
interface ModuleState {
  module: string; label: string; level: string;
  answered: number; failed: number; refused: number; slow: number; signals: ModuleSignal[];
}
export interface ModuleHealth { looked_at: string | null; modules: ModuleState[]; incidents: ModuleIncident[] }

const LEVELS: Record<string, [label: string, tone: string]> = {
  BROKEN: ['Parado', 'wait'],
  DEGRADED: ['Com falhas', 'wait'],
  HEALTHY: ['Funciona', 'ok'],
};
// What every module is asked, as a sentence that holds when it goes wrong.
const COMMON: Record<string, [says: string, rule: string]> = {
  http: ['Muitas respostas dão erro ou demoram.', 'B-BR-MODULE-03'],
  jobs: ['Trabalhos automáticos desistem, falham ou atrasam.', ''],
};
const MEANS: Record<string, string> = {
  'http BROKEN': 'Quem usa esta parte recebe erro, sempre ou muitas vezes.',
  'http DEGRADED': 'Quem usa esta parte às vezes recebe um erro ou espera demais.',
  'jobs BROKEN': 'Estes trabalhos não voltam sozinhos. Alguém precisa ver a causa.',
  'jobs DEGRADED': 'O que depende destes trabalhos pode estar atrasado. O que desistiu só volta com uma pessoa.',
  BROKEN: 'O produto não cumpre o que promete aqui. Resolva isto primeiro.',
  DEGRADED: 'O resto do módulo funciona, mas isto precisa de uma pessoa.',
};
// The worker looks every five minutes, so three rounds may be missed (B-BR-MODULE-07).
const UNWATCHED_MS = 20 * 60e3;
const number = new Intl.NumberFormat('pt-BR');

export const troubled = (health: ModuleHealth): ModuleState[] => health.modules.filter(({ level }) => level !== 'HEALTHY')
  .sort((a, b) => Number(b.level === 'BROKEN') - Number(a.level === 'BROKEN'));
export const unwatched = ({ looked_at: at }: ModuleHealth): boolean => at === null || Date.now() - Date.parse(at) > UNWATCHED_MS;

const count = (n: number, one: string, many: string): string => `${number.format(n)} ${n === 1 ? one : many}`;
const some = (...parts: [n: number, one: string, many: string][]): string => parts.filter(([n]) => n > 0).map((part) => count(...part)).join(', ').replace(/, ([^,]*)$/, ' e $1');

function span(minutes: number): string {
  if (minutes < 120) return count(minutes, 'minuto', 'minutos');
  return minutes < 48 * 60 ? count(Math.floor(minutes / 60), 'hora', 'horas') : count(Math.floor(minutes / 1440), 'dia', 'dias');
}

const sentence = ({ signal, says }: Finding): string => says || (COMMON[signal]?.[0] ?? `A verificação ${signal} falhou.`);

// The sentence with the numbers of the look: `detail` has only counts and codes.
function saw(finding: Finding): string {
  const { signal, detail } = finding;
  const read = (name: string): number => Number(new RegExp(`\\b${name}=(\\d+)`).exec(detail)?.[1] ?? 0);
  if (signal === 'http') {
    const went = some([read('failed'), 'deu erro', 'deram erro'], [read('slow'), 'demorou mais de um segundo', 'demoraram mais de um segundo']);
    return went === '' ? sentence(finding) : `De ${count(read('answered'), 'resposta', 'respostas')} em 15 minutos, ${went}.`;
  }
  if (signal === 'jobs') {
    const kinds = [...detail.matchAll(/(\S+):dead=(\d+),failing=(\d+),late=(\d+)/g)].map(([, kind, dead, failing, late]) =>
      `${kind}: ${some([Number(dead), 'desistiu', 'desistiram'], [Number(failing), 'ainda falha', 'ainda falham'], [Number(late), 'está atrasado', 'estão atrasados'])}.`);
    return kinds.length === 0 ? sentence(finding) : `Trabalhos automáticos com problema. ${kinds.join(' ')}`;
  }
  const parts = [sentence(finding)];
  if (read('rows') > 1) parts.push(`Casos encontrados: ${number.format(read('rows'))}.`);
  if (read('limit_minutes') > 0) parts.push(`A última vez foi há ${span(read('age_minutes'))}, e o limite é de ${span(read('limit_minutes'))}.`);
  return parts.join(' ');
}

function chip(parent: HTMLElement, level: string): void {
  const [label, tone] = LEVELS[level] ?? [level, ''];
  add(parent, 'span', label, { class: 'portal-chip', 'data-tone': tone });
}

const release = (revision: string): string => revision.slice(0, 9);

// Since when, and whether the last look still saw it.
function since(signal: ModuleSignal, incident: ModuleIncident | undefined): string {
  const parts = [incident === undefined ? 'Começou antes do que o histórico mostra.'
    : `Desde ${when(incident.opened_at)}${incident.revision === '' ? '' : `, na versão ${release(incident.revision)}`}.`];
  if (signal.look === 'HEALTHY') parts.push('A última verificação não encontrou mais isto; o aviso fecha depois de três seguidas assim.');
  if (signal.look === 'UNKNOWN') parts.push('A última verificação ficou sem resposta.');
  return parts.join(' ');
}

function lastLook({ signal, rule, level, look, looked_at: at }: ModuleSignal): string {
  const seen = look === 'HEALTHY' ? `Não encontrado em ${when(at)}.` : look === 'UNKNOWN' ? `Sem resposta em ${when(at)}.`
    : `Encontrado em ${when(at)}${level === 'HEALTHY' ? ', e a próxima verificação confirma' : ''}.`;
  const from = rule || COMMON[signal]?.[1];
  return from ? `${seen} Regra ${from}.` : seen;
}

// What the page says above everything. An old look never passes as the one of now.
function summary(health: ModuleHealth): string {
  const last = health.looked_at;
  if (last === null) return 'Ninguém olhou os módulos ainda. O programa que faz isso pode estar parado.';
  if (unwatched(health)) return `Ninguém olha os módulos há mais de 20 minutos. O que está abaixo é de ${when(last)} e pode ter mudado.`;
  const bad = troubled(health).length;
  const silent = health.modules.flatMap(({ signals }) => signals).filter(({ look }) => look === 'UNKNOWN').length;
  const parts = [bad > 0 ? `${count(bad, 'módulo tem', 'módulos têm')} problema.` : silent > 0 ? 'Nenhum problema encontrado.' : 'Tudo funciona.', `Última verificação: ${when(last)}.`];
  if (silent > 0) parts.push(`${count(silent, 'verificação ficou', 'verificações ficaram')} sem resposta.`);
  return parts.join(' ');
}

export class ModulesView {
  private generation = 0;

  constructor(private readonly api: AdminApi) {
    node('modules-refresh').addEventListener('click', () => void this.load());
  }

  leave(): void {
    ++this.generation;
    for (const id of ['problems', 'rows', 'history']) clear(node(`modules-${id}`));
    for (const id of ['status', 'error', 'history-status']) node(`modules-${id}`).textContent = '';
    node('modules-history-table').hidden = true;
  }

  async load(): Promise<void> {
    this.leave();
    const ticket = this.generation;
    node('modules-status').textContent = 'Carregando…';
    try {
      const health = await this.api.read<ModuleHealth>(MODULES_API);
      if (ticket === this.generation) this.render(health);
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('modules-status').textContent = '';
      if (!isUnauthorized(failure)) node('modules-error').textContent = errorMessage(failure);
    }
  }

  private render(health: ModuleHealth): void {
    node('modules-status').textContent = summary(health);
    for (const module of troubled(health)) this.problem(module, health.incidents);
    for (const module of health.modules) this.module(module);
    for (const incident of health.incidents) this.incident(incident);
    const none = health.incidents.length === 0;
    node('modules-history-table').hidden = none;
    node('modules-history-status').textContent = none ? 'Nenhum problema registrado. Quando um módulo falhar, ele aparece aqui.' : '';
  }

  private problem(module: ModuleState, incidents: ModuleIncident[]): void {
    const row = add(node('modules-problems'), 'li');
    const head = add(row, 'div', '', { class: 'admin-row' });
    add(head, 'strong', module.label);
    chip(head, module.level);
    for (const signal of module.signals.filter(({ level }) => level !== 'HEALTHY')) {
      const incident = incidents.find((one) => one.closed_at === null && one.module === module.module && one.signal === signal.signal);
      // A clean look has no numbers of the fault: the incident keeps them.
      const finding = signal.look === signal.level || incident === undefined ? signal : { ...signal, detail: incident.detail };
      const part = add(row, 'div', '', { class: 'modules-problem' });
      add(part, 'p', saw(finding));
      const means = MEANS[`${signal.signal} ${signal.level}`] ?? MEANS[signal.level];
      if (means !== undefined) add(part, 'p', means);
      add(part, 'p', since(signal, incident));
    }
  }

  private module({ label, level, signals, answered, failed, slow, refused }: ModuleState): void {
    const row = add(node('modules-rows'), 'tr');
    add(row, 'th', label, { scope: 'row' });
    const state = add(row, 'td');
    if (signals.length > 0) chip(state, level);
    else add(state, 'span', 'Sem verificação', { class: 'portal-chip' });
    for (const value of [answered, failed, slow, refused]) add(row, 'td', number.format(value));
    const cell = add(row, 'td');
    if (signals.length === 0) return;
    const checks = add(cell, 'details');
    add(checks, 'summary', count(signals.length, 'verificação', 'verificações'));
    const list = add(checks, 'ul');
    for (const signal of signals) {
      const item = add(list, 'li');
      add(item, 'p', sentence(signal));
      add(item, 'p', lastLook(signal));
    }
  }

  private incident(incident: ModuleIncident): void {
    const row = add(node('modules-history'), 'tr');
    add(row, 'th', incident.label, { scope: 'row' });
    add(row, 'td', saw(incident));
    chip(add(row, 'td'), incident.level);
    add(row, 'td', when(incident.opened_at));
    add(row, 'td', incident.closed_at === null ? 'Ainda aberto' : when(incident.closed_at));
    add(row, 'td', release(incident.revision) || '—');
  }
}
