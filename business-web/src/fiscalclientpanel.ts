import { type Fiscal, PLANS } from './fiscal.js';
import { CLIENT_LIMIT, type Client, type ClientList, SCOPE_LABELS, endingSoon } from './fiscalclients.js';
import { count, dateTime, moment } from './format.js';
import type { Sites } from './fiscalsites.js';
import type { controls } from './privatepanel.js';
import { known } from './reviewqueue.js';

const scopes = (client: Pick<Client,'scopes'>) => client.scopes.map(scope => SCOPE_LABELS[scope]).join('\n');
const instant = (unix: number) => dateTime(new Date(unix * 1000).toISOString());

export function mountFiscalClients(ui: ReturnType<typeof controls>, browser: Window, c: Fiscal) {
  const {make, area, input, form, button, panel} = ui;
  const box = make(panel, 'details', 'clients');
  box.hidden = true;
  make(box, 'summary', '', 'Clientes da API Fiscal').dataset.find = 'integração cliente chave consumo cota franquia atividade da API recuperações recusas';
  make(box, 'p', '', 'Somente o titular pode gerenciar as integrações da empresa. A API de teste não emite notas nem movimenta dinheiro.', 'field-help');
  const load = button(box, 'clients-load', 'Consultar clientes e consumo', () => { void c.listClients(); });
  const status = make(box, 'p', 'clients-status', '', 'field-help');
  status.setAttribute('role', 'status');
  const content = area(box);
  const ending = make(content, 'div', 'clients-ending');
  ending.setAttribute('role', 'status');
  const usage = make(content, 'div', 'clients-meter');
  const plan = make(usage, 'h3', 'clients-plan');
  const consumed = make(usage, 'strong', 'clients-count');
  const bar = make(usage, 'progress', 'clients-usage');
  bar.setAttribute('aria-labelledby', consumed.id);
  const period = make(usage, 'p', 'clients-period', '', 'field-help');
  const warning = make(usage, 'p', 'clients-alert');
  warning.setAttribute('role', 'status');
  const activity = make(usage,'div','clients-activity');
  const limit = make(content, 'p', 'clients-limit');
  const rotation = make(content, 'p', 'clients-rotation',
    'Use uma chave exclusiva por integração. Para trocar uma chave, cadastre outra e teste o novo ID. Confira os lançamentos pendentes antes de revogar o acesso anterior. Só o ID original recupera seus comprovantes.', 'field-help');

  const create = form(content, 'clients-create');
  const heading = make(create, 'h3', 'clients-heading');
  heading.tabIndex = -1;
  make(create, 'p', 'clients-help', 'Gere o par de chaves Ed25519 fora do Abastevo. Informe somente a chave pública em base64url sem preenchimento, com o prefixo ed25519:. Nunca cole uma chave privada.', 'field-help');
  const grid = area(create, 'field-grid');
  const key = input(grid, 'clients-key', 'Chave pública Ed25519');
  key.autocomplete = 'off';
  key.spellcheck = false;
  key.setAttribute('autocorrect','off');
  key.setAttribute('autocapitalize','none');
  key.setAttribute('aria-describedby','fiscal-clients-help');
  key.placeholder = 'ed25519:…';
  // Do not truncate oversize pastes to a public-key-shaped prefix.
  key.oninput = () => {
    if (key.value.length > 51 || /[^a-zA-Z0-9_:-]/.test(key.value)) {
      key.value = '';
      status.textContent = 'Formato inválido. Cole somente a chave pública Ed25519.';
    }
  };
  const days = input(grid, 'clients-days', 'Validade em dias (1 a 90)', 'number');
  days.min = '1';
  days.max = '90';
  days.step = '1';
  const group = make(create, 'fieldset', 'clients-scopes');
  make(group, 'legend', '', 'Permissões desta integração');
  make(group, 'p', '', 'Escolha somente o que a integração precisa. Permitir a escrita não concede leitura. O acesso ao caixa não inclui a agenda nem a gestão dos vencimentos.', 'field-help');
  const checks = Object.entries(SCOPE_LABELS).map(([scope, name]) => {
    const label = make(group, 'label', '', '', 'check-label');
    const check = make(label, 'input', 'clients-scope-' + scope.replace('.', '-'));
    check.type = 'checkbox';
    check.value = scope;
    label.append(' ' + name);
    return check;
  });
  const places = make(create, 'fieldset', 'clients-sites');
  make(places, 'legend', '', 'Estabelecimentos desta integração');
  make(places, 'p', '', 'A integração só consulta e registra nos estabelecimentos marcados. Um estabelecimento novo nunca entra sozinho.', 'field-help');
  const placeList = area(places);
  const chosenSites = () => [...placeList.querySelectorAll('input')].filter(v => v.checked).map(v => v.value);
  const siteLabel = (id: string) => c.state.sites?.items.find(i => i.id === id)?.label ?? 'Estabelecimento ' + id.slice(-8);
  button(create, 'clients-grant', 'Cadastrar cliente');
  const clientsTitle = make(content, 'h3', 'clients-title');
  make(content, 'p', '', 'Os horários seguem o fuso deste dispositivo. Uma troca de titular pode invalidar os acessos listados antes do vencimento.', 'field-help');
  const rows = make(content, 'ul', 'clients-list', '', 'record-list');

  const company = () => c.state.authority?.organization.name ?? '';
  const operation = () => browser.crypto.randomUUID();
  let generation = 0;
  box.ontoggle = () => {
    if (!box.open) {
      generation++;
      create.reset();
      heading.textContent = 'Cadastrar cliente';
      status.textContent = '';
    }
  };
  create.onsubmit = e => {
    e.preventDefault();
    const value = key.value;
    key.value = '';
    if (!box.open || create.hidden || !c.clientAccess || c.locked) return;
    const current = generation;
    void c.grantClient({key:value, days:days.value, scopes:checks.filter(v => v.checked).map(v => v.value), sites:chosenSites()}, operation(),
      proof => current === generation && box.open && browser.confirm([company(), 'Autorizar cliente da API Fiscal por ' + proof.days + (proof.days === 1 ? ' dia?' : ' dias?'),
        'Confira a impressão digital SHA-256 da chave pública', proof.fingerprint, scopes(proof), ...(proof.sites ?? []).map(siteLabel)].join('\n')));
  };

  async function copy(id: HTMLInputElement, page: ClientList) {
    if (!id.isConnected || c.locked || !c.clientAccess || c.state.clients !== page) return;
    try {
      await browser.navigator.clipboard.writeText(id.value);
      if (c.state.clients === page && c.clientAccess) status.textContent = 'ID do cliente copiado.';
    } catch {
      if (c.state.clients !== page || !c.clientAccess) return;
      id.select();
      status.textContent = 'Selecione e copie o ID do cliente manualmente.';
    }
  }

  function drawClient(page: ClientList, client: Client, index: number) {
    const row = make(rows, 'li');
    const facts = area(row, 'field-grid');
    const id = input(facts, 'clients-id-' + (index+1), 'ID do cliente', 'text', false);
    id.readOnly = true;
    id.value = client.id;
    const life = area(facts);
    make(life, 'strong', '', 'Expira em ' + dateTime(client.expires));
    make(life, 'p', '', 'Cadastrado em ' + dateTime(client.created), 'field-help');
    make(row, 'strong', '', 'Impressão digital SHA-256');
    make(row, 'code', '', client.fingerprint);
    const permissions = make(row, 'ul');
    for (const value of client.scopes) make(permissions, 'li', '', SCOPE_LABELS[value]);
    if (c.state.sites || client.sites.length) make(row, 'p', '', client.sites.map(siteLabel).join('\n') || 'Só o estabelecimento padrão');
    const actions = area(row, 'state-actions');
    button(actions, '', 'Copiar ID', () => { void copy(id, page); });
    if (page.enabled && page.clients.length < CLIENT_LIMIT) button(actions, '', 'Trocar chave', () => {
      if (!row.isConnected || c.state.clients !== page || !c.clientAccess || c.locked) return;
      create.reset();
      heading.textContent = 'Cadastrar substituto para ' + client.id;
      heading.focus();
    });
    button(actions, '', 'Revogar acesso', () => {
      if (!row.isConnected || c.state.clients !== page) return;
      void c.revokeClient(client.id, operation(), selected => browser.confirm([company(), 'Revogar o acesso deste cliente definitivamente?',
        selected.id, selected.fingerprint, 'A integração deixará de funcionar. Se estiver trocando a chave, teste o novo cliente antes de revogar.'].join('\n')));
    });
  }

  function drawActivity(data: ClientList['activity']) {
    make(activity,'h4','','Atividade sem consumo de cota');
    if (!data?.since) {
      make(activity,'p','clients-since','Ainda não há dados de atividade neste período. Pode ter havido recuperações ou recusas antes do início da contagem.','field-help');
      return;
    }
    const since = moment(new Date(data.since * 1000).toISOString());
    make(activity,'p','clients-since','Contagem desde ' + since + ' no horário deste dispositivo, para todos os clientes da empresa.','field-help');
    const grid = area(activity,'field-grid');
    function counter(list: HTMLElement, id: string, label: string, value: number) {
      make(list,'dt','',label);
      make(list,'dd','clients-' + id,count(value));
    }
    const summary = area(grid);
    make(summary,'strong','','Resultados');
    const outcomes = make(summary,'dl','','','record-fields');
    counter(outcomes,'replays','Comprovantes recuperados',data.replays);
    counter(outcomes,'refusals','Tentativas recusadas',data.refusals);
    const breakdown = area(grid);
    make(breakdown,'strong','','Motivos das recusas');
    const reasons = make(breakdown,'dl','','','record-fields');
    counter(reasons,'quota-exceeded','Cota esgotada',data.quota_exceeded);
    counter(reasons,'rate-limited','Excesso de repetições',data.rate_limited);
    counter(reasons,'other-refusals','Outros motivos',data.refusals - data.quota_exceeded - data.rate_limited);
    make(activity,'p','','Recuperar um comprovante não repete o lançamento. A contagem exclui falhas de autenticação, falta de permissão e bloqueios de rede.','field-help');
  }

  function drawEnding(page: ClientList | null) {
    ending.replaceChildren();
    const soon = endingSoon(page?.clients ?? []);
    ending.hidden = !soon.length;
    if (!soon.length) return;
    make(ending,'strong','',soon.length === 1 ? 'Uma chave termina nos próximos 14 dias' : soon.length + ' chaves terminam nos próximos 14 dias');
    const list = make(ending,'ul');
    for (const item of soon) make(list,'li','','Cliente ' + item.id + '… · ' + dateTime(item.expires));
    make(ending,'p','','Depois do prazo, a integração para de funcionar. Cadastre outra chave e teste o novo ID antes.');
  }

  function draw(page: ClientList | null) {
    drawEnding(page);
    activity.replaceChildren();
    rows.replaceChildren();
    create.reset();
    heading.textContent = 'Cadastrar cliente';
    content.hidden = !page;
    usage.hidden = !page?.enabled;
    create.hidden = !page?.enabled || page.clients.length >= CLIENT_LIMIT;
    load.textContent = page ? 'Atualizar clientes e consumo' : 'Consultar clientes e consumo';
    plan.textContent = consumed.textContent = warning.textContent = period.textContent = limit.textContent = clientsTitle.textContent = '';
    bar.max = 1;
    bar.value = 0;
    if (!page) return;
    if (page.enabled && known(PLANS, page.plan)) {
      plan.textContent = PLANS[page.plan] + ' · consumo da empresa';
      consumed.textContent = count(page.used) + ' de ' + count(page.limit) + ' chamadas · ' + Math.floor(100 * page.used / page.limit) + '%';
      bar.max = page.limit;
      bar.value = page.used;
      period.textContent = 'De ' + instant(page.start) + ' até ' + instant(page.end) +
        ' · Limite compartilhado por todos os clientes. As consultas deste painel não consomem chamadas.';
      warning.hidden = !page.warning;
      warning.textContent = page.exhausted ? 'Limite atingido. Novas chamadas serão recusadas até a renovação da cota. Ainda é possível recuperar comprovantes, respeitando o limite de repetições. Não há cobrança adicional.'
        : page.warning ? 'Atenção ao consumo. Restam ' + count(page.remaining) + ' chamadas neste período.' : '';
      drawActivity(page.activity);
    }
    limit.hidden = !create.hidden;
    rotation.hidden = !page.enabled;
    limit.textContent = !page.enabled ? 'Sem assinatura ativa para a API, que ainda não está aberta às empresas neste beta. Você ainda pode consultar e revogar acessos.'
      : create.hidden ? 'Limite de 20 clientes atingido. Aguarde um vencimento ou revogue um acesso sem uso antes de cadastrar outra chave.' : '';
    clientsTitle.textContent = 'Clientes sem revogação · ' + page.clients.length + ' de ' + CLIENT_LIMIT;
    if (!page.clients.length) make(rows, 'li', '', 'Nenhum cliente dentro do prazo de validade.');
    page.clients.forEach((client,index) => drawClient(page,client,index));
  }

  function drawSites(sites: Sites | null) {
    places.hidden = !sites;
    placeList.replaceChildren();
    sites?.items.forEach((site,index) => {
      const label = make(placeList, 'label', '', '', 'check-label');
      const check = make(label, 'input', 'clients-site-' + (index+1));
      check.type = 'checkbox';
      check.value = site.id;
      label.append(' ' + site.label);
    });
  }
  drawSites(null);

  let previous: ClientList | null = null, listed: Sites | null = null;
  return function renderClients(state: Fiscal['state']) {
    box.hidden = !c.clientAccess;
    box.dataset.denied = String(!c.clientAccess);
    if (!c.clientAccess) box.open = false;
    const page = c.clientAccess ? state.clients : null;
    if (listed !== state.sites) {
      drawSites(state.sites);
      listed = state.sites;
    }
    if (!state.authority || previous !== page) {
      draw(page);
      previous = page;
    }
    status.textContent = c.clientAccess && !state.busy && box.open ? state.message : '';
  };
}
