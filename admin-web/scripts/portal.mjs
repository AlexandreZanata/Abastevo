// The menu of the admin panel, in the shared portal frame. Every link keeps
// its route; src/app.ts hides what the session may not open.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { portalBar, portalNav } from '../../landing/scripts/portal/shell.mjs';

const LANDING = fileURLToPath(new URL('../../landing', import.meta.url));

const link = (name, label, icon, more = {}) => ({
  href: `/admin/${name}/`, data: { 'data-route': `/admin/${name}/` }, label, icon, view: `view-${name}`, ...more,
});
const GROUPS = [
  { links: [link('overview', 'Início', 'home', { find: 'painel resumo pendências' })] },
  { label: 'Revisar', links: [
    link('moderation', 'Moderação', 'flag', { count: 'count-moderation', find: 'denúncia abuso ocultar retirar conteúdo' }),
    link('stations', 'Postos', 'pin', { count: 'count-station-claims', find: 'estação combustível representante dono procuração cnpj' }),
    link('coins', 'Moedas', 'coin', { count: 'count-coin-reviews', find: 'visita foto placa preço aprovar recusar fraude saldo' }),
    link('forum', 'Fórum', 'chat', { count: 'count-forum-comments', find: 'comunidade artigo publicação comentário' }),
    link('agenda', 'Agenda do fórum', 'calendar', { count: 'count-forum-agenda', find: 'agendar programar post data hora calendário notícia relatório artigo escrever publicar depois' }),
    link('contributors', 'Contribuidores', 'check', { count: 'count-contributors', find: 'github código colaborador' }),
  ] },
  { label: 'Clientes', links: [
    link('accounts', 'Contas', 'user', { records: 'search-q', find: 'usuário pessoa cliente premium assinatura' }),
    link('helpdesk', 'Chamados', 'chat', { count: 'count-helpdesk', find: 'ajuda problema erro aplicativo captura tela gravação imagem anexo responder resolver encerrar' }),
    link('pilots', 'Empresas', 'building', { count: 'count-pilots', records: 'companies-name', find: 'cnpj frota piloto suspender reativar' }),
    link('support', 'Suporte', 'help', { find: 'ajuda atendimento extrato cartão' }),
    link('affiliates', 'Afiliados', 'link', { find: 'pauta indicação parceiro comissão' }),
  ] },
  // Folded: with it open the menu passes sixteen destinations (B-BR-PORTAL-02).
  { label: 'Números', icon: 'chart', fold: true, links: [
    link('indicators', 'Indicadores', 'chart', { find: 'gráfico relatório métricas' }),
    link('usage', 'Uso do app', 'pulse', { find: 'funil' }),
    link('sources', 'Fontes de dados', 'list', { find: 'anp preço atraso atualização importação tabela pedágio frete bandeira' }),
    link('modules', 'Saúde dos módulos', 'pulse', { find: 'funciona parado quebrado fora do ar problema erro incidente histórico monitoramento' }),
    link('crashes', 'Travamentos', 'pulse', { find: 'Android falhas' }),
  ] },
  { label: 'Administração', links: [
    link('team', 'Equipe', 'team', { find: 'funcionário acesso cargo convite chave convidar pessoa' }),
    link('security', 'Segurança', 'key', { find: 'segurança código autenticador dois fatores recuperação', hidden: true }),
    link('defense', 'Defesa', 'shield', { count: 'count-defense', find: 'ataque invasão segurança bloqueio enxurrada ddos robô proteção ia incidente parar' }),
    link('audit', 'Auditoria', 'list', { find: 'histórico registro log quem fez' }),
  ] },
];
const BRAND = '/admin/assets/brand';

// The guides and tools a forum post can point to: the published pages, so the
// panel never offers a broken address.
function guideOptions(landing) {
  const manifest = JSON.parse(fs.readFileSync(path.join(landing, 'content', 'manifest.json'), 'utf8'));
  const pages = manifest.staticPages.filter(({ guide }) => guide).map(({ route, guide }) => [route, guide.title]);
  for (const folder of ['guias', 'ferramentas']) {
    for (const file of fs.readdirSync(path.join(landing, 'content', folder)).filter((name) => name.endsWith('.md'))) {
      const text = fs.readFileSync(path.join(landing, 'content', folder, file), 'utf8');
      pages.push([`/${folder}/${/^slug: (.+)$/m.exec(text)[1]}/`, /^title: (.+)$/m.exec(text)[1]]);
    }
  }
  const escape = (value) => value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;');
  return pages.sort(([, a], [, b]) => a.localeCompare(b, 'pt-BR'))
    .map(([route, title]) => `<option value="${escape(route)}">${escape(title)}</option>`).join('');
}

/** Puts the frame and the list of guides in their places of the page. */
export function renderShell(html, landing = LANDING) {
  const bar = portalBar({
    brand: BRAND, home: '/admin/overview/', menu: 'main-nav',
    session: '<p><strong id="session-fingerprint">…</strong><span>Sessão até <time id="session-expiry">…</time></span></p><button id="logout-button" type="button" hidden>Sair</button>',
  });
  const nav = portalNav({ id: 'main-nav', label: 'Seções do painel', groups: GROUPS });
  for (const [slot, value] of [['<!-- PORTAL_BAR -->', bar], ['<!-- PORTAL_NAV -->', nav], ['<!-- GUIDE_OPTIONS -->', guideOptions(landing)]]) {
    if (html.split(slot).length !== 2) throw new Error(`Expected one ${slot}`);
    html = html.replace(slot, () => value);
  }
  return html;
}
