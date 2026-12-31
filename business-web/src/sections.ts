// One section per screen (B-BR-PORTAL-04). The black menu lists the sections
// that the open company offers to this person; the address keeps the open one
// after "#", so a reload and the back button return to it.

import type { Authority } from './model.js';
import { trackerAccess } from './trackers.js';

// Every section belongs to one group of the menu, by the prefix of its title.
const GROUPS: Record<string, string[]> = {
  people: ['employees', 'people', 'roles', 'delegations', 'structure', 'fleet', 'vehicles', 'suppliers', 'imports', 'templates'],
  operation: ['approvals', 'missions', 'running', 'triplist', 'trips', 'heldtrips', 'fuels', 'expenses', 'heldcosts', 'checks', 'ops', 'gps', 'maintenance'],
  finance: ['fiscal', 'fiscalaccountant', 'fiscalarchive', 'intel', 'consumption', 'history', 'findinglimits', 'approvallimits', 'categories', 'reimbursements', 'advances', 'payables', 'budgets', 'periods', 'exports', 'audit'],
  company: ['legal', 'ownership', 'notices', 'connections', 'support', 'subscription', 'data', 'pricewatches', 'agreements'],
};
// Offered on the first screen and by the empty search, in this order.
const QUICK = ['approvals', 'missions', 'fleet', 'running', 'vehicles', 'fuels', 'expenses', 'employees', 'maintenance', 'triplist'];
// Offered on the first screen only to who has none of those (B-BR-EMP-865).
const ALONE = 'audit';
// Other words people use for a section.
const FIND: Record<string, string> = {
  employees: 'pessoa equipe motorista convidar convite acesso', people: 'pessoa dados matrícula cnh', roles: 'acesso cargo permissão desligar suspender aparelho',
  delegations: 'férias substituto', structure: 'filial unidade equipe centro de custo', fleet: 'carro caminhão máquina placa hodômetro', vehicles: 'agenda reserva bloqueio baixa',
  suppliers: 'oficina posto', imports: 'excel csv', approvals: 'aprovar revisar pendência', missions: 'viagem planejar rota entrega', fuels: 'combustível diesel gasolina nota cupom',
  expenses: 'gasto nota recibo pedágio', checks: 'vistoria inspeção incidente avaria', ops: 'mapa gps ao vivo cerca', gps: 'gps rastreamento privacidade', maintenance: 'oficina conserto ordem de serviço estoque',
  fiscal: 'nota fiscal notas fiscais nf-e nfe nfc-e nfce nfs-e nfse rascunhos vendas estoque despesas compras inventário estorno',
  fiscalaccountant: 'contador dre lucro receita custo inadimplência vencido receber pagar',
  fiscalarchive: 'xml nota fiscal guarda arquivo retenção contador',
  intel: 'relatório indicador alerta reposição estoque tanque depreciação custo locação comprar alugar', audit: 'auditor registro alterações histórico quem mudou', consumption: 'km por litro média', budgets: 'limite saldo', exports: 'baixar planilha relatório pdf série qr code verificar autenticidade agendar enviar', payables: 'pagar boleto fornecedor',
  connections: 'integração api chave telemetria provedor', support: 'ajuda', subscription: 'plano assinatura cobrança', data: 'exportar excluir privacidade lgpd', agreements: 'posto convênio desconto autorização',
};

export function mountSections(doc: Document, browser: Window) {
  const el = <T extends HTMLElement>(id: string) => doc.getElementById(id) as T;
  const nav = el('workspace-nav'), home = el<HTMLAnchorElement>('home-section-link'), card = el('workspace-state-card'), shortcuts = el('overview-shortcuts');
  const entries = new Map<string, { panel: HTMLElement; title: HTMLElement; link: HTMLAnchorElement }>();
  const other = nav.querySelector<HTMLElement>('[data-group="other"]')!;
  let ready = false, current = '';

  const place = (id: string): HTMLElement => {
    const group = Object.keys(GROUPS).find(name => GROUPS[name]!.includes(id));
    return (group && nav.querySelector<HTMLElement>(`[data-group="${group}"]`)) || other;
  };
  const found = [...doc.querySelectorAll<HTMLElement>('#workspace > section[aria-labelledby]:not(#setup-panel)')].flatMap(panel => {
    const title = doc.getElementById(panel.getAttribute('aria-labelledby')!);
    return title && panel.contains(title) ? [{ panel, title, id: title.id.replace(/-title$/, '') }] : [];
  });
  const order = Object.values(GROUPS).flat();
  const rank = (id: string) => (order.includes(id) ? order.indexOf(id) : order.length);
  for (const { panel, title, id } of found.sort((a, b) => rank(a.id) - rank(b.id))) {
    const link = doc.createElement('a'), name = doc.createElement('span');
    link.href = '#' + id;
    link.dataset.view = panel.id;
    link.dataset.find = FIND[id] ?? '';
    if (QUICK.includes(id)) link.dataset.quick = String(QUICK.indexOf(id) + 1);
    name.textContent = title.textContent;
    // The current row echoes the group's decorative icon in its indent.
    const group = place(id), icon = group.querySelector('summary > .portal-icon');
    if (icon) link.append(icon.cloneNode(true));
    link.append(name);
    link.hidden = true;
    link.onclick = event => { event.preventDefault(); show(id); };
    group.append(link);
    // The section is the page, so its title is the title of the page.
    title.setAttribute('aria-level', '1');
    title.tabIndex = -1;
    entries.set(id, { panel, title, link });
  }

  /** Draws what is open now, without moving the focus. */
  function draw(): void {
    if (current && (!ready || entries.get(current)!.panel.hidden)) current = '';
    for (const [id, { panel, link }] of entries) {
      link.hidden = !ready || panel.hidden;
      panel.toggleAttribute('data-off', id !== current);
      if (id === current) link.setAttribute('aria-current', 'page'); else link.removeAttribute('aria-current');
    }
    card.toggleAttribute('data-off', current !== '');
    home.hidden = !ready;
    if (ready && !current) home.setAttribute('aria-current', 'page'); else home.removeAttribute('aria-current');
    const rows = [...shortcuts.children] as HTMLElement[];
    for (const row of rows) row.hidden = entries.get(row.dataset.section!)!.link.hidden;
    for (const row of rows) if (row.dataset.section === ALONE && rows.some(other => other !== row && !other.hidden)) row.hidden = true;
    el('overview-quick').hidden = rows.every(row => row.hidden);
  }
  function focus(title: HTMLElement): void {
    title.tabIndex = -1;
    title.focus({ preventScroll: true });
    if (title.getAttribute('aria-level') === '1' || title.nodeName === 'H1') browser.scrollTo(0, 0);
    else title.scrollIntoView({ block: 'start' });
  }
  /** Opens a section, or the first screen with an empty name. */
  function show(id: string, quiet = false): boolean {
    if (!ready || (id && (!entries.has(id) || entries.get(id)!.panel.hidden))) return false;
    if (id !== current) {
      current = id;
      browser.history.pushState({}, '', browser.location.pathname + browser.location.search + (id ? '#' + id : ''));
      draw();
    }
    if (!quiet) focus(id ? entries.get(id)!.title : el('page-title'));
    return true;
  }
  const requested = () => browser.location.hash.slice(1);
  home.onclick = event => { event.preventDefault(); show(''); };
  for (const id of [...QUICK, ALONE]) {
    const entry = entries.get(id);
    if (!entry) continue;
    const row = doc.createElement('li'), open = doc.createElement('button');
    row.dataset.section = id;
    open.type = 'button';
    open.textContent = entry.title.textContent;
    open.onclick = () => { show(id); };
    row.append(open);
    shortcuts.append(row);
  }
  // A panel may appear or leave on its own, after an answer of the server.
  const watch = new MutationObserver(draw);
  for (const { panel } of entries.values()) watch.observe(panel, { attributes: true, attributeFilter: ['hidden'] });
  draw();

  return {
    /** The company, the person or a permission changed. */
    render(operational: boolean, authority?: Authority): void {
      const moved = !ready;
      ready = operational;
      const integrations = entries.get('connections');
      if (integrations) integrations.link.dataset.find = FIND.connections +
        (trackerAccess(authority) ? ' rastreador rastreadores gps sinal cobertura' : '');
      if (moved || requested() !== current) current = entries.has(requested()) ? requested() : '';
      for (const part of doc.querySelectorAll<HTMLElement>('[data-needs]')) {
        part.dataset.denied = String(!authority?.permissions?.includes(part.dataset.needs!));
      }
      draw();
      doc.dispatchEvent(new Event('portal:reset'));
    },
    /** The address changed in the same company: only the section follows. False with no company open. */
    follow(): boolean {
      if (!ready) return false;
      current = entries.has(requested()) && !entries.get(requested())!.panel.hidden ? requested() : '';
      draw();
      focus(current ? entries.get(current)!.title : el('page-title'));
      return true;
    },
    /** Opens the section of a title, also when it is inside another one. */
    open(id: string): void {
      const title = el(id);
      const section = [...entries].find(([, entry]) => entry.panel.contains(title));
      if (!section || !show(section[0], true) || title.closest('[hidden]')) return;
      focus(title);
    },
  };
}
