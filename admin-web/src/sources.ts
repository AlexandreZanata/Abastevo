// The data sources as the daily check found them (B-BR-HEALTH-10). It only
// reads. The words for the codes of contracts/testdata/anp-source are here, and
// a code without words is shown as it is.

import { errorMessage, isUnauthorized, type AdminApi, type DataSource } from './api.js';
import { add, clear, node, when } from './dom.js';

export const SOURCES_PATH = '/admin/sources/';

export const SOURCE_NAMES: Record<string, string> = {
  'anp-survey': 'Preços semanais da ANP',
  'anp-registry': 'Cadastro de postos da ANP',
  'ibge-cities': 'Lista de cidades do IBGE',
  'rfb-names': 'Nomes fantasia da Receita Federal',
  'fuel-quality': 'Qualidade dos combustíveis (PMQC)',
  'anp-fines': 'Multas da ANP',
  'anp-enforcement': 'Fiscalizações da ANP',
  'inmet-alerts': 'Avisos de tempo do INMET',
  'road-tolls': 'Pedágios',
  'freight-table': 'Tabela de frete mínimo da ANTT',
  'energy-flag': 'Bandeira tarifária da ANEEL',
  'vehicle-economy': 'Consumo de veículos do Inmetro',
  lubricants: 'Lubrificantes da ANP',
  'map-data': 'Ruas e estradas do OpenStreetMap',
  'charging-stations': 'Pontos de recarga',
  'station-positions': 'Posição dos postos no mapa',
  'official-gazette': 'Diário Oficial da União',
  'forum-news': 'Notícias do fórum',
};

// In the order of the page: what needs a person comes first.
export const SOURCE_STATES: Record<string, [label: string, tone: string]> = {
  HELD: ['Retida', 'wait'],
  CHANGED: ['Mudou', 'wait'],
  UNREACHABLE: ['Fora do ar', 'wait'],
  LATE: ['Atrasada', 'wait'],
  HEALTHY: ['Em dia', 'ok'],
  OFF: ['Desligada', ''],
};
const ATTENTION = ['HELD', 'CHANGED', 'UNREACHABLE', 'LATE'];
const ORDER = [...ATTENTION, 'HEALTHY', '', 'OFF'];

export const SOURCE_REASONS: Record<string, string> = {
  'not-recorded': 'Uma versão anterior reteve o arquivo sem guardar o motivo.',
  'unreadable-csv': 'O arquivo não pode ser lido como a tabela conhecida: está cortado, mistura duas codificações ou é outra coisa.',
  'stations-changed': 'Mais de 20% dos postos têm outro nome, endereço, cidade ou bandeira do que na edição anterior.',
  'column-emptied': 'Uma coluna que tinha valores está vazia no arquivo inteiro.',
  'city-conflicts': 'Mais de 1% dos postos está em uma cidade diferente da que foi corrigida aqui à mão.',
  'cities-missing': 'A lista de cidades é menor que o país ou tem outra forma, e a última lista boa é usada.',
  'names-emptied': 'A parte dos postos com nome fantasia caiu mais de 20%, e os últimos nomes bons são usados.',
  'no-week-links': 'A página da ANP responde sem os arquivos de nenhuma semana.',
  'unknown-address': 'A ANP aponta para um endereço que não conhecemos, e nada foi baixado.',
  'moved-away': 'O endereço conhecido leva a outro, que não foi seguido.',
  'other-form': 'A resposta não é o arquivo conhecido.',
  'unreadable-alerts': 'Mais da metade dos avisos não pode ser lida.',
  'address-gone': 'O endereço conhecido não existe há três verificações seguidas.',
  'not-answering': 'O endereço conhecido não responde há três verificações seguidas.',
  'never-loaded': 'Nada desta fonte foi carregado, e ninguém vê nada dela.',
  'older-than-limit': 'O dado mais novo passou do limite de idade desta fonte.',
  'not-checked': 'O programa que carrega esta fonte não avisa nada há mais de dois dias.',
  'diesel-moved': 'O preço médio do diesel S10 mudou mais de 5% desde que a tabela foi feita.',
  'newer-edition': 'A fonte tem uma edição mais nova do que a que as pessoas veem.',
  'import-off': 'A importação está desligada, e as pessoas ainda veem o que foi carregado antes.',
  'known-second-address': 'A ANP usa o segundo endereço conhecido.',
  'kept-cities': 'Alguns postos mantêm a cidade corrigida aqui à mão, e o resto foi publicado.',
  'stored-list': 'A fonte não respondeu, e a última lista boa é usada.',
  'switched-off': 'Está desligada, e ninguém vê nada dela.',
  'unreadable-format': 'O arquivo não é uma planilha XLSX.',
  'period-changed': 'O período não vai de domingo a sábado.',
  'two-station-files': 'A página aponta arquivos de postos diferentes para a mesma semana.',
  'file-missing': 'A página aponta para um arquivo que não existe.',
  'listed-not-imported': 'O arquivo já foi lido e não trouxe preços para a semana: é de outra semana, ou uma versão anterior o reteve.',
  'survey-late': 'A ANP não publica uma semana nova há tempo demais.',
  'source-gone': 'A página da ANP não pode ser lida, e a semana não está nos nomes de costume.',
  'missing-column': 'Uma coluna necessária não aparece com nenhum nome conhecido.',
  'ambiguous-column': 'Duas colunas têm nome da mesma coluna necessária.',
  'sheets-differ': 'O arquivo tem mais de uma aba de postos, com colunas diferentes.',
  'summary-instead-of-stations': 'O arquivo é o resumo da semana, e não o de postos.',
  'other-week': 'O arquivo é de outra semana.',
  'title-other-week': 'O título diz outra semana, mas as linhas são desta.',
  'date-order': 'As datas só cabem na semana quando o mês é lido antes do dia.',
  'unit-mismatch': 'Vieram preços em uma unidade que não é a do combustível.',
  'ambiguous-product': 'Mais de 1% das linhas cita um combustível que pode ser um de vários.',
  'price-range': 'Mais de 1% dos preços é impossível para o combustível ou não tem sentido certo.',
  empty: 'Nenhuma linha do arquivo pôde ser usada.',
  'quarantine-share': 'Mais de 1% das linhas não pôde ser usada.',
  'row-drop': 'O arquivo tem mais de 20% menos linhas do que o publicado com que foi comparado.',
  'product-gone': 'Um combustível sumiu ou perdeu mais de 60% das linhas, ou 90% quando tem poucas.',
  'price-jump': 'O preço de um combustível mudou mais de 25% nos mesmos postos.',
  'states-missing': 'Estados com mais de 1% dos preços ficaram sem nenhum.',
  'cities-drop': 'O arquivo tem mais de 30% menos cidades.',
  'cities-unknown': 'Mais de 2% das linhas citam uma cidade desconhecida.',
};

const day = (date: string | null): string => (date === null ? '—' : date.split('-').reverse().join('/'));
// The check runs once a day, so six hours are left for a late one, as in the alert.
const STOPPED_MS = 30 * 3600e3;
const place = (item: DataSource): number => ORDER.indexOf(item.state ?? '');

function words(item: DataSource, last: string): string {
  const parts = item.reason === '' ? [] : [SOURCE_REASONS[item.reason] ?? item.reason];
  if (item.state === 'LATE' && item.hand_made) parts.push('Esta tabela é renovada à mão.');
  if (item.failed_days > 0 && item.state !== 'UNREACHABLE') parts.push(`Sem resposta há ${item.failed_days} ${item.failed_days === 1 ? 'dia' : 'dias'}.`);
  // The check of this source failed on our side since then.
  const checked = item.checked_at?.slice(0, 10) ?? null;
  if (checked !== null && checked !== last.slice(0, 10)) parts.push(`Verificada pela última vez em ${day(checked)}.`);
  return parts.join(' ');
}

// What the page says above the list. An old state never passes as the one of today.
function summary(items: DataSource[], last: string): string {
  if (last === '') return 'Nenhuma verificação ainda. A verificação diária pode estar desligada.';
  const waiting = items.filter((item) => ATTENTION.includes(item.state ?? '')).length;
  const unchecked = items.filter((item) => item.state === null).length;
  const parts = [waiting === 0 ? 'Nenhuma fonte precisa de atenção.' : waiting === 1 ? '1 fonte precisa de atenção.' : `${waiting} fontes precisam de atenção.`];
  parts.push(`Última verificação: ${when(last)}.`);
  if (unchecked > 0) parts.push(unchecked === 1 ? '1 fonte está sem verificação.' : `${unchecked} fontes estão sem verificação.`);
  if (Date.now() - Date.parse(last) > STOPPED_MS) parts.push('A verificação diária parou, e os estados podem ter mudado desde então.');
  return parts.join(' ');
}

export class SourcesView {
  private generation = 0;

  constructor(private readonly api: AdminApi) {}

  leave(): void {
    ++this.generation;
    clear(node('sources-rows'));
    for (const id of ['sources-status', 'sources-error']) node(id).textContent = '';
  }

  async load(): Promise<void> {
    this.leave();
    const ticket = this.generation;
    node('sources-status').textContent = 'Carregando…';
    try {
      const items = await this.api.dataSources();
      // A late answer never paints over another route.
      if (ticket === this.generation && window.location.pathname === SOURCES_PATH) this.render(items);
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('sources-status').textContent = '';
      if (!isUnauthorized(failure)) node('sources-error').textContent = errorMessage(failure);
    }
  }

  private render(items: DataSource[]): void {
    const last = items.map((item) => item.checked_at ?? '').sort().at(-1) ?? '';
    node('sources-status').textContent = summary(items, last);
    for (const item of [...items].sort((a, b) => place(a) - place(b))) {
      const row = add(node('sources-rows'), 'tr');
      add(row, 'th', SOURCE_NAMES[item.source] ?? item.source, { scope: 'row' });
      const [label, tone] = item.state === null ? ['Sem verificação', ''] : SOURCE_STATES[item.state] ?? [item.state, ''];
      add(add(row, 'td'), 'span', label, { class: 'portal-chip', 'data-tone': tone });
      add(row, 'td', words(item, last));
      add(row, 'td', day(item.data_on));
      add(row, 'td', day(item.since));
    }
  }
}
