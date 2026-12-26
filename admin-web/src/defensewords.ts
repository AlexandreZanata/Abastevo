// The shapes and the plain words of the area Defesa. The server sends only
// entries of closed lists; an entry without words shows its code, so nothing is
// hidden.

export const RULES: Record<string, string> = {
  flood: 'Enxurrada de consultas de uma conexão',
  harvest: 'Uma conexão copiando muitos registros',
  guessing: 'Uma conexão tentando adivinhar chaves ou códigos',
  write_abuse: 'Muitos envios recusados de uma conexão',
  probing: 'Procura de falhas no servidor',
  flood_spread: 'Enxurrada de consultas de muitas conexões',
  overload: 'Pessoas recusadas por falta de vaga',
  guessing_spread: 'Muitas conexões tentando adivinhar chaves ou códigos',
  signup_burst: 'Cadastros ou códigos em massa',
  webhook_forgery: 'Avisos de pagamento falsos',
  admin_attempt: 'Tentativas de entrar neste painel',
  failures: 'Muitos erros do servidor',
};

export const MODES: [mode: string, name: string, what: string][] = [
  ['off', 'Desligada', 'Não conta, não avisa e não segura ninguém.'],
  ['observe', 'Só observar', 'Conta, abre incidentes e mostra o que teria feito. Não segura ninguém.'],
  ['suggest', 'Sugerir', 'Avisa você e espera a sua aprovação antes de desacelerar uma conexão.'],
  ['act', 'Agir', ''], // the policy of the servers decides: modeText
];

export const SEVERITIES: Record<string, string> = { low: 'Baixa', medium: 'Média', high: 'Alta', critical: 'Crítica' };
export const SERVERS: Record<string, string> = { primary: 'Servidor principal', follower: 'Segundo servidor' };
export const WHY: Record<string, string> = {
  chosen: '', ceiling: 'Este servidor permite menos do que foi escolhido.', stopped: 'Parada pelo comando no servidor. Escolha um modo de novo para voltar.',
  broken: 'A própria defesa falhou várias vezes e se desligou. Ela volta quando o servidor reiniciar.', starting: 'Começando, ainda sem ler a sua escolha.',
};
export const STATES: Record<string, string> = {
  would_slow: 'Teria sido desacelerada', offered: 'Espera a sua aprovação', slowed: 'Desacelerada agora', ended: 'A medida terminou',
  released: 'Liberada', no_room: 'A defesa chegou ao limite dela', watched: 'Só observada',
};
// A closed incident waits for nobody and slows nobody.
export const ENDED_STATES: Record<string, string> = { ...STATES, offered: 'Ficou sem medida', no_room: 'Ficou sem medida', slowed: 'A medida terminou junto' };
export const CLOSED: Record<string, string> = { quiet: 'O movimento parou', off: 'A defesa foi desligada', restart: 'O servidor reiniciou' };
export const RESULTS: Record<string, string> = {
  done: 'Feito.', partly: 'Feito só em parte: a defesa chegou a um limite dela.', not_found: 'A conexão ou o incidente já tinha saído da memória.',
  not_now: 'A defesa recusou: o modo atual, um limite ou uma leitura antiga não permite.',
};
// Nothing to release is an answer and not a failure.
export const RELEASE_RESULTS: Record<string, string> = { ...RESULTS, not_found: 'Ninguém estava desacelerado.' };
export const ORDERS: Record<string, string> = {
  approve: 'Desacelerar conexões', release: 'Liberar uma conexão', release_all: 'Liberar todas', test_notice: 'Aviso de teste', test_ai: 'Teste da IA',
};
export const TESTS: Record<string, string> = {
  done: 'Funcionou.', no_route: 'Nenhum endereço de aviso foi configurado no servidor.', running: 'Em andamento.', failed: 'Não funcionou. O registro do servidor tem o motivo.',
};

// What a provider can answer. The words are ours: no text of a model appears.
export const CAUSES: Record<string, string> = {
  flood: 'Pedidos feitos para derrubar o serviço', scraping: 'Cópia automática dos dados públicos', credential_guessing: 'Tentativa de adivinhar chaves, códigos ou convites',
  signup_abuse: 'Criação de contas por um programa', content_abuse: 'Envio de contribuições falsas em quantidade', payment_abuse: 'Avisos falsos de pagamento ou da loja',
  vulnerability_search: 'Procura de pontos fracos', product_defect: 'Defeito nosso que faz pessoas honestas repetirem pedidos', normal_peak: 'Muita gente honesta ao mesmo tempo',
  unclear: 'Não sei dizer: os números não mostram uma causa',
};
export const ADVICES: Record<string, string> = {
  watch: 'Esperar e olhar de novo mais tarde', slow_clients: 'Desacelerar as conexões que se destacam', edge_challenge: 'Pedir uma regra na Cloudflare, só para o site',
  end_sessions: 'Encerrar as sessões da conta envolvida', rotate_secret: 'Trocar o segredo que está sendo usado ou adivinhado', contact_provider: 'Falar com o provedor de pagamento ou a loja',
  fix_product: 'Corrigir um defeito nosso',
};
export const FAILURES: Record<string, string> = {
  no_provider: 'nenhum provedor de IA configurado', ceiling: 'o limite de gasto foi atingido', storage: 'o banco não respondeu', bad_question: 'a pergunta não pôde ser montada',
  interrupted: 'o servidor reiniciou no meio', resting: 'todos os provedores falharam há pouco e descansam por alguns minutos',
  not_asked: 'o programa que pergunta estava parado e o pedido venceu', key_refused: 'o provedor recusou a chave', no_balance: 'o provedor pede pagamento ou créditos',
  limited: 'o provedor pediu para esperar', timed_out: 'o provedor demorou demais', bad_answer: 'a resposta não serve', refused: 'o provedor recusou a pergunta',
  unreachable: 'o provedor não respondeu', failed: 'a chamada falhou',
};

export const words = (list: Record<string, string>, code: string): string => list[code] ?? code;

// What the server answers.
export interface Minute { requests: number; reads: number; slowed: number; refused: number; busy: number; failed: number }
export interface Hold { ref: string; region: string; rule: string; since: string; until: string; refused: number }
export interface Server {
  id: string; server: string; fresh: boolean; ended: boolean; started_at: string; reported_at: string; mode: string; why: string; revision: number;
  status: { minutes: Minute[]; holds: Hold[]; peaks: { rule: string; percent: number; alone: boolean }[]; clients: number; full: boolean; open: number };
}
export interface Suspect { ref: string; region: string; count: number; state: string; until?: string }
export interface Incident {
  id: string; instance_id: string; server: string; rule: string; can_slow: boolean; severity: string; opened_at: string; last_at: string; closed_at: string | null; close_reason: string;
  reopened: number; count: number; limit: number; minutes: number; clients: number; limit_hit: boolean; regions: Record<string, number>; suspects: Suspect[];
  ai: { state: string; at: string | null; provider: string; cause: string; advice: string; failure: string }; verdict: string;
}
export interface Provider { name: string; daily_usd: number; monthly_usd: number; daily_calls: number; today_usd: number; month_usd: number; calls_today: number; halted: boolean }
export interface Order { id: number; kind: string; created_at: string; expires_at: string; result: string; answers: { server: string; result: string }[] }
export interface Overview {
  ceiling: string; ready: boolean; now: string;
  settings: { mode: string; ai: boolean; revision: number; changed_at: string; changed_by: string };
  servers: Server[]; open: Incident[]; orders: Order[];
  worker: { fresh: boolean; reported_at: string | null; notices: boolean; providers: Provider[] };
  tally: { real: number; false_alarms: number; unjudged: number };
}

export const number = new Intl.NumberFormat('pt-BR');
export const dollars = (value: number): string => `US$ ${value.toLocaleString('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 4 })}`;
export const count = (total: number, one: string, many: string): string => `${number.format(total)} ${total === 1 ? one : many}`;
export const clock = (raw: string): string => new Date(raw).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
export const place = (region: string): string => (region === 'unknown' ? 'estado desconhecido' : region);
export const modeName = (mode: string): string => MODES.find(([code]) => code === mode)?.[1] ?? mode;
export const rank = (mode: string): number => MODES.findIndex(([code]) => code === mode);
export const minutesAgo = (from: string, now: string): number => Math.max(0, Math.round((Date.parse(now) - Date.parse(from)) / 60_000));

export const serverName = (code: string): string => words(SERVERS, code);
// "Servidor principal e Segundo servidor", once for each server.
export const serverNames = (servers: { server: string }[]): string => [...new Set(servers.map((s) => serverName(s.server)))].join(' e ');

// The servers that went silent and may still be at work. A process that ended
// took its measures with it.
export const unsure = (servers: Server[]): Server[] => servers.filter((s) => !s.fresh && !s.ended && s.mode !== 'off');
export const silences = (silent: Server[], now: string, off: boolean): string => silent.map((s) => `${serverName(s.server)}: sem notícias há ${minutesAgo(s.reported_at, now)} min${off && unsure([s]).length > 0 ? ' e sem confirmar que parou' : ''}.`).join(' ');

// What a mode does. The private policy names the rules that act without asking,
// and it may name none.
export function modeText(mode: string, servers: Server[]): string {
  if (mode !== 'act') return MODES.find(([code]) => code === mode)?.[2] ?? '';
  const told = servers.filter((s) => s.fresh && s.status.peaks.length > 0);
  if (told.length === 0) return 'Desacelera sozinha, por tempo limitado, só o que a configuração do servidor permite. O resto ainda espera você.';
  const alone = Object.keys(RULES).filter((rule) => told.some((s) => s.status.peaks.some((p) => p.rule === rule && p.alone)));
  return alone.length === 0 ? 'Na configuração do servidor, nenhum caso age sozinho: este modo funciona como “Sugerir”.'
    : `Desacelera sozinha, por tempo limitado, só nestes casos: ${alone.map((rule) => `“${words(RULES, rule)}”`).join(' e ')}. O resto ainda espera você.`;
}

// The modes in force and not the chosen one: a server can allow less.
export function modesInForce(servers: Server[]): string {
  const found = [...new Set(servers.map((s) => s.mode))];
  return found.map((mode) => `“${modeName(mode)}” em ${count(servers.filter((s) => s.mode === mode).length, 'servidor', 'servidores')}`).join(' e ');
}

// What the processes answered to an order, in words. An order for everybody has
// an answer for each server.
export function answerText(order: Order): string {
  if (order.result !== '') return TESTS[order.result] ?? `Não funcionou: ${words(FAILURES, order.result)}.`;
  const list = order.kind === 'release_all' ? RELEASE_RESULTS : RESULTS;
  const said = [...new Set(order.answers.map((a) => (order.kind === 'release_all' ? `${serverName(a.server)}: ${words(list, a.result)}` : words(list, a.result))))];
  return said.join(' ');
}

export interface Sent { order_id?: number; revision?: number }

// What the servers do with a new mode. A silent server confirms nothing, and one
// that allows less does not follow.
export function followed(data: Overview, mode: string, revision: number): string {
  const alive = data.servers.filter((s) => s.fresh);
  const silent = data.servers.filter((s) => !s.fresh);
  if (alive.length === 0 || alive.some((s) => s.revision < revision && !(mode === 'off' && s.mode === 'off'))) return '';
  const other = alive.filter((s) => s.mode !== mode);
  return [`${serverNames(alive.filter((s) => s.mode === mode)) || 'Nenhum servidor'}: confirmado às ${clock(data.now)}.`,
    ...other.map((s) => `${serverName(s.server)}: ficou em “${modeName(s.mode)}”.`),
    silent.length > 0 ? `${serverNames(silent)}: sem notícias, não confirmou.` : ''].filter(Boolean).join(' ');
}

// What the process that was asked answered, or every one that works.
export function answered(data: Overview, { order_id: id }: Sent): string {
  const order = data.orders.find((o) => o.id === id);
  if (order === undefined || order.answers.length === 0) return '';
  if (order.kind !== 'release_all') return answerText(order);
  const missing = data.servers.filter((s) => !order.answers.some((a) => a.server === s.server));
  if (missing.some((s) => s.fresh)) return '';
  return `${answerText(order)}${missing.length > 0 ? ` ${serverNames(missing)}: sem notícias, não confirmou.` : ''}`;
}
