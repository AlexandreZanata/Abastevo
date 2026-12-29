// The menu of the company portal, in the shared portal frame. The sections
// come from the page itself (src/sections.ts); here are the groups that
// receive them, the company picker and the links of the account.
import { portalBar, portalNav } from '../../landing/scripts/portal/shell.mjs';

const PICKER = `<form id="organization-form" class="organization-form">
<label for="organization-select">Empresa atual</label>
<select id="organization-select" aria-describedby="organization-help" disabled><option value="">Selecione uma empresa</option></select>
<button id="organization-open" type="submit" disabled>Abrir empresa</button>
<p id="organization-help">Seus acessos aparecerão aqui.</p>
<p id="suspended-access" role="status" hidden></p>
</form>`;
const fold = (key, label, icon) => ({ key, label, icon, fold: true });
const link = (id, href, label, icon, more = {}) => ({ href, label, icon, data: { id }, ...more });

export function companyShell(mount) {
  return {
    '<!-- PORTAL_BAR -->': portalBar({
      brand: `${mount}/assets`, home: `${mount}/`, menu: 'workspace-nav', hidden: true,
      session: '<p><strong id="selected-company" hidden></strong><span id="session-mode">Sua conta</span></p><button id="logout-button" type="button" aria-label="Sair da conta" hidden>Sair</button>',
    }),
    '<!-- PORTAL_NAV -->': portalNav({
      id: 'workspace-nav', label: 'Navegação da empresa', before: PICKER,
      groups: [
        { links: [link('home-section-link', `${mount}/`, 'Início', 'home', { view: 'workspace-state-card', hidden: true, find: 'visão geral próximos passos resumo' })] },
        fold('operation', 'Operação', 'truck'),
        fold('people', 'Pessoas e frota', 'team'),
        fold('finance', 'Gestão e finanças', 'chart'),
        fold('company', 'Empresa', 'building'),
        fold('other', 'Outras seções', 'list'),
        { label: 'Sua conta', links: [
          link('company-help', `${mount}/ajuda/`, 'Como usar Empresas', 'help', { find: 'tutorial ajuda guia funções' }),
          link('overview-link', `${mount}/`, 'Minhas empresas', 'building', { find: 'trocar empresa' }),
          link('create-company-link', `${mount}/criar/`, 'Cadastrar ou retomar empresa', 'plus', { find: 'nova empresa piloto' }),
          link('company-settings-link', `${mount}/`, 'Configurações da empresa', 'gear', { hidden: true, find: 'fuso prazos convites responsáveis substitutos histórico' }),
        ] },
      ],
    }),
  };
}
