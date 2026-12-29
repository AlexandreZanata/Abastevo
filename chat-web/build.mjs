import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { brandFile, BRAND_FILES, siteFonts, siteStyles, siteHeader, SITE_ORIGIN } from '../landing/scripts/site-chrome.mjs';
import { portalBar, portalNav, portalFile, PORTAL_FILES } from '../landing/scripts/portal/shell.mjs';

const brand = '/assets';
const menu = 'chat-menu';
const links = [
  { href: '#connections', view: 'connections', label: 'Conexões', icon: 'link', find: 'revogar remover chat' },
  { href: '#budgets', view: 'budgets', label: 'Orçamentos', icon: 'chart', find: 'confirmar baixar CSV recusar frota viagens consumo rendimento' },
  { href: '#setup', view: 'setup', label: 'Conectar um chat', icon: 'plus', find: 'configurar MCP OAuth' },
];
const session = '<p>Sua conta</p><button type="button" id="exit">Sair</button>';
const read = name => readFileSync('src/' + name, 'utf8');
const put = (name, bytes) => writeFileSync('dist/assets/' + name, bytes);
mkdirSync('dist/assets', { recursive: true });
for (const file of BRAND_FILES) put(file, brandFile(file));
for (const { file, bytes } of siteFonts()) put(file, bytes);
for (const file of PORTAL_FILES) put(file, portalFile(file));
put('site.css', siteStyles({ fonts: brand }));
put('app.css', read('app.css'));
put('app.js', read('app.js'));
const page = read('index.html')
  .replace('<!-- HOME -->', () => siteHeader({ origin: SITE_ORIGIN, brand }))
  .replace('<!-- BAR -->', portalBar({ brand, home: '/conectar/', menu, session, hidden: true }))
  .replace('<!-- MENU -->', portalNav({ id: menu, label: 'Assistentes de IA', groups: [{ label: 'Assistentes de IA', links }] }));
writeFileSync('dist/index.html', page);
