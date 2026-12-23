// The menu of the admin panel, in the shared portal frame. Every link keeps
// its route; src/app.ts hides what the session may not open.
import { portalBar, portalNav } from '../../landing/scripts/portal/shell.mjs';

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
    link('contributors', 'Contribuidores', 'check', { count: 'count-contributors', find: 'github código colaborador' }),
  ] },
  { label: 'Clientes', links: [
    link('accounts', 'Contas', 'user', { records: 'search-q', find: 'usuário pessoa cliente premium assinatura' }),
    link('pilots', 'Empresas', 'building', { count: 'count-pilots', records: 'companies-name', find: 'cnpj frota piloto suspender reativar' }),
    link('support', 'Suporte', 'help', { find: 'ajuda atendimento extrato cartão' }),
    link('affiliates', 'Afiliados', 'link', { find: 'pauta indicação parceiro comissão' }),
  ] },
  { label: 'Números', links: [
    link('indicators', 'Indicadores', 'chart', { find: 'gráfico relatório métricas' }),
    link('usage', 'Uso do app', 'pulse', { find: 'funil' }),
  ] },
  { label: 'Administração', links: [
    link('team', 'Equipe', 'team', { find: 'funcionário acesso cargo convite chave convidar pessoa' }),
    link('audit', 'Auditoria', 'list', { find: 'histórico registro log quem fez' }),
  ] },
];
const BRAND = '/admin/assets/brand';

/** Puts the frame in its two places of the page. */
export function renderShell(html) {
  const bar = portalBar({
    brand: BRAND, home: '/admin/overview/', menu: 'main-nav',
    session: '<p><strong id="session-fingerprint">…</strong><span>Sessão até <time id="session-expiry">…</time></span></p><button id="logout-button" type="button" hidden>Sair</button>',
  });
  const nav = portalNav({ id: 'main-nav', label: 'Seções do painel', groups: GROUPS });
  for (const [slot, value] of [['<!-- PORTAL_BAR -->', bar], ['<!-- PORTAL_NAV -->', nav]]) {
    if (html.split(slot).length !== 2) throw new Error(`Expected one ${slot}`);
    html = html.replace(slot, () => value);
  }
  return html;
}
