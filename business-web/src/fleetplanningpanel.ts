import { ApiError } from './api.js';
import { count, dateTime, money, product, quantity } from './format.js';
import { ownership, referenceRate, replenish, supplySample } from './fleetplanning.js';
import { allowedDimension, type IntelligenceSource, type IntelligenceState } from './intelligence.js';
import { isUuid } from './model.js';

function add<K extends keyof HTMLElementTagNameMap>(host: HTMLElement, tag: K, text = '', style = '') {
  const node = host.ownerDocument.createElement(tag);
  node.textContent = text;
  if (style) node.className = style;
  host.append(node);
  return node;
}
function input(host: HTMLElement, id: string, title: string, mode = 'decimal') {
  const box = add(host, 'div');
  const label = add(box, 'label', title), field = add(box, 'input');
  field.id = label.htmlFor = id;
  field.inputMode = mode;
  return field;
}
function select(host: HTMLElement, id: string, title: string, placeholder = '') {
  const box = add(host, 'div');
  const label = add(box, 'label', title), field = add(box, 'select');
  field.id = label.htmlFor = id;
  if (placeholder) add(field, 'option', placeholder).value = '';
  return field;
}
function action(host: HTMLElement, id: string, title: string, submit = false) {
  const button = add(host, 'button', title, submit ? 'button-primary' : 'button-quiet');
  button.id = id;
  button.type = submit ? 'submit' : 'button';
  return button;
}
function summary(host: HTMLElement, lines: string[][]) {
  const list = add(host, 'dl', '', 'record-fields');
  for (const [term, detail] of lines) {
    add(list, 'dt', term);
    add(list, 'dd', detail);
  }
}
function section(host: HTMLElement, id: string, title: string, intro: string) {
  const panel = add(host, 'details');
  panel.id = id;
  panel.dataset.planning = '';
  host.querySelector('ul')?.before(panel);
  add(panel, 'summary', title);
  add(panel, 'p', intro, 'field-help');
  const form = add(panel, 'form');
  form.autocomplete = 'off';
  const fields = add(form, 'fieldset');
  const status = add(panel, 'p');
  status.id = id + '-status';
  status.setAttribute('role', 'status');
  const result = add(panel, 'div');
  result.id = id + '-result';
  form.oninput = () => { status.replaceChildren(); result.replaceChildren(); };
  return { panel, form, fields, status, result };
}

type Run = (field: ReturnType<typeof section>, work: () => Promise<void>) => Promise<void>;

function supply(host: HTMLElement, source: IntelligenceSource, state: IntelligenceState, signal: AbortSignal, run: Run) {
  const org = state.authority!.organization.id;
  const active = state.tanks.filter(t => t.state === 'ACTIVE');
  const ui = section(host, 'replenish', 'Quando pedir combustível',
    'Simule a reposição de um tanque. Cada cálculo consulta o saldo atual e as retiradas dos últimos 30 dias. Nenhum pedido será enviado.');
  const { fields, form, result, status } = ui;
  const tank = select(fields, 'supply-tank', 'Tanque da base', 'Selecione um tanque');
  for (const t of active) add(tank, 'option', t.name + ' · ' + product(t.product) + ' · ' + quantity(t.quantityMilli, t.unit)).value = t.id;
  const grid = add(fields, 'div', '', 'field-grid');
  const reserve = input(grid, 'supply-reserve', 'Reserva mínima');
  const lead = input(grid, 'supply-lead', 'Prazo de entrega (dias)', 'numeric');
  const delay = input(grid, 'supply-delay', 'Atraso adicional (dias, opcional)', 'numeric');
  const daily = input(grid, 'supply-daily', 'Consumo diário previsto (opcional)');
  const help = add(fields, 'p', 'Preencha o consumo apenas para substituir a média medida.', 'field-help');
  tank.onchange = () => {
    const t = active.find(item => item.id === tank.value);
    daily.value = reserve.value = '';
    const unit = t ? quantity(1000, t.unit).slice(2) : '';
    reserve.labels![0]!.textContent = 'Reserva mínima' + (unit ? ' (' + unit + ')' : '');
    daily.labels![0]!.textContent = 'Consumo diário previsto (' + (unit ? unit + ', ' : '') + 'opcional)';
    help.textContent = t ? 'Deixe o consumo em branco para usar a média medida nesse tanque.' : 'Escolha o tanque para ver a unidade de medida.';
  };
  action(fields, 'supply-calculate', 'Calcular reposição', true);
  form.onsubmit = event => {
    event.preventDefault();
    const t = active.find(item => item.id === tank.value);
    if (!t) { status.textContent = 'Selecione o tanque da base.'; tank.focus(); return; }
    void run(ui, async () => {
      const data = await source.replenishment(org, t.id, signal);
      if (signal.aborted) return;
      const sample = supplySample(data, t);
      tank.selectedOptions[0]!.text = t.name + ' · ' + product(t.product) + ' · ' + quantity(sample.balance, t.unit);
      const plan = replenish(sample, { reserve: reserve.value, lead: lead.value, delay: delay.value, daily: daily.value });
      const amount = (milli: number) => quantity(milli, t.unit);
      const instant = (stamp: string) => state.authority?.timeZone ? new Intl.DateTimeFormat('pt-BR', {
        dateStyle: 'short', timeStyle: 'short', timeZone: state.authority.timeZone,
      }).format(new Date(stamp)) : dateTime(stamp);
      const dates = state.authority?.timeZone ? 'Fuso horário da empresa · ' + state.authority.timeZone : 'Horário deste dispositivo';
      const lines = [
        ['Tanque', t.name + ' · ' + product(t.product)],
        ['Saldo em ' + instant(sample.asOf), amount(sample.balance) + ' de ' + amount(sample.capacity)],
        ['Disponível acima da reserva', amount(plan.usable) + ' · reserva de ' + amount(plan.reserve)],
        ['Retiradas', amount(sample.consumed) + ' em ' + count(sample.dispenses) + ' abastecimentos · ' + count(sample.days) + ' dias de referência'],
        ['Prazo com atraso', count(plan.lead) + ' dias'],
      ];
      if (plan.days === null) {
        status.textContent = 'Sem consumo recente para estimar a data. Informe o consumo diário previsto e calcule de novo.';
      } else {
        const now = Date.parse(sample.asOf);
        status.textContent = plan.orderAt === null ? 'A previsão ultrapassa o calendário disponível.' :
          Date.parse(plan.orderAt) <= now ? 'Pedir agora para proteger a reserva.' : 'Pedir até ' + instant(plan.orderAt) + '.';
        lines.splice(1, 0, ['Autonomia até a reserva', plan.days.toLocaleString('pt-BR', {maximumFractionDigits: 2}) + ' dias'],
          ['Nível para pedir', amount(plan.orderLevel)]);
        lines.push([plan.manual ? 'Consumo diário informado' : 'Média diária das retiradas', amount(plan.daily)]);
        if (plan.shortfall > 0) lines.push(['Falta até a entrega', amount(plan.shortfall) + ' para manter a reserva. Antecipe a entrega ou providencie outra fonte.']);
        if (plan.orderLevel > sample.capacity) lines.push(['Acima da capacidade', 'Mesmo cheio, o tanque não cobre o prazo e a reserva.']);
      }
      summary(result, lines);
      add(result, 'p', dates + '. Transferências e ajustes alteram só o saldo. ' +
        (sample.days < 30 ? 'Histórico curto. A média inclui o dia parcial.' : 'A média inclui os dias sem retiradas.'), 'field-help');
    });
  };
  return ui;
}

function comparison(host: HTMLElement, source: IntelligenceSource, state: IntelligenceState, signal: AbortSignal, run: Run) {
  const org = state.authority!.organization.id;
  const ui = section(host, 'ownership-cost', 'Manter, comprar ou alugar',
    'Compare duas opções pelo mesmo prazo e distância. Os valores são simulados e ficam só nesta tela.');
  const { fields, form, status, result } = ui;
  const common = add(fields, 'div', '', 'field-grid');
  const months = input(common, 'cost-months', 'Prazo (meses)', 'numeric');
  const km = input(common, 'cost-km', 'Quilômetros por mês', 'numeric');
  const more = action(fields, 'cost-assets', 'Carregar veículos');
  const sides = add(fields, 'div', '', 'field-grid');
  function scenario(letter: string) {
    const box = add(sides, 'fieldset');
    const prefix = 'cost-' + letter + '-';
    add(box, 'legend', 'Opção ' + letter.toUpperCase());
    const kind = select(box, prefix + 'kind', 'Modalidade');
    for (const [key, text] of Object.entries({ KEEP: 'Manter', BUY: 'Comprar', LEASE: 'Alugar' })) add(kind, 'option', text).value = key;
    if (letter === 'b') kind.value = 'BUY';
    const vehicle = select(box, prefix + 'asset', 'Veículo de referência', 'Usar apenas premissas');
    const ref = add(box, 'p', '', 'field-help');
    const apply = action(box, prefix + 'apply', 'Usar custo observado');
    apply.hidden = true;
    const rate = input(box, prefix + 'rate', 'Taxa operacional de referência (R$/km)');
    const priceBox = add(box, 'div');
    const price = input(priceBox, prefix + 'value', '');
    const priceLabel = priceBox.querySelector('label')!;
    const residual = input(priceBox, prefix + 'residual', 'Revenda no fim do prazo (R$)');
    const rentBox = add(box, 'div');
    const rent = input(rentBox, prefix + 'rent', 'Locação mensal (R$)');
    const included = input(rentBox, prefix + 'included', 'Parcela da taxa já coberta pela locação (R$/km, opcional)');
    function change() {
      priceBox.hidden = kind.value === 'LEASE';
      rentBox.hidden = !priceBox.hidden;
      priceLabel.textContent = kind.value === 'KEEP' ? 'Valor de venda hoje (R$)' : 'Preço de compra (R$)';
    }
    kind.onchange = change;
    change();
    let observed = '';
    vehicle.onchange = () => {
      observed = rate.value = included.value = '';
      apply.hidden = true;
      ref.replaceChildren();
      const id = vehicle.value;
      if (!isUuid(id)) return;
      void run(ui, async () => {
        const overview = await source.kpiOverview(org, 'ASSET', false, id, signal);
        if (signal.aborted || vehicle.value !== id) return;
        observed = referenceRate(overview.values);
        const rateInfo = overview.values.find(item => item.indicatorId === 'IND-009');
        const total = overview.values.find(item => item.indicatorId === 'IND-008' && item.status === 'COMPUTED' && item.unit === 'centavos');
        ref.textContent = (observed ? 'Observado nas leituras válidas da empresa · R$ ' + observed + '/km.' +
          (rateInfo?.sampleSmall ? ' Amostra pequena.' : '') : 'Sem custo por km comparável. Informe uma estimativa.') +
          (total ? ' Total operacional já registrado · ' + money(total.displayValue) + '.' : '');
        apply.hidden = !observed;
        status.textContent = 'Referência atualizada. Confira quais despesas estão incluídas antes de usar a taxa.';
      });
    };
    apply.onclick = () => {
      if (!observed) return;
      rate.value = observed;
      included.value = '';
      result.replaceChildren();
      status.textContent = 'Revise o custo por km e informe a parcela já coberta pela locação, se houver.';
      rate.focus();
    };
    return { vehicle, name: () => kind.selectedOptions[0]!.text + (vehicle.value ? ' · ' + vehicle.selectedOptions[0]!.text : ''),
      input: () => ({ kind: kind.value, rate: rate.value, value: price.value, residual: residual.value, rent: rent.value, included: included.value }) };
  }
  const a = scenario('a'), b = scenario('b');
  let cursor = '';
  const known = new Set<string>();
  more.onclick = () => void run(ui, async () => {
    const page = await source.planningVehicles(org, cursor, signal);
    if (signal.aborted) return;
    for (const item of page.items) {
      if (known.has(item.id)) continue;
      known.add(item.id);
      for (const side of [a, b]) add(side.vehicle, 'option', item.name).value = item.id;
    }
    cursor = page.nextCursor;
    more.hidden = !cursor;
    more.textContent = 'Mais veículos';
    status.textContent = known.size ? count(known.size) + ' veículos para comparar.' : 'Sem veículos cadastrados. Você pode simular as duas opções.';
  });
  add(fields, 'p', 'Inclua combustível, manutenção e outros custos de uso uma vez só na taxa operacional. Para alugar, informe a parcela dessa taxa coberta pelo contrato. Ela será descontada uma única vez. A depreciação é o valor atual ou de compra menos a revenda.', 'field-help');
  action(fields, 'cost-compare', 'Comparar cenários', true);
  form.onsubmit = event => {
    event.preventDefault();
    result.replaceChildren();
    const term = { months: months.value, kmPerMonth: km.value };
    try {
      const first = ownership(term, a.input()), second = ownership(term, b.input());
      const rows = [first, second];
      const difference = first.total - second.total;
      status.textContent = difference === 0n ? 'As duas opções têm o mesmo custo previsto.' :
        'A opção ' + (difference < 0n ? 'A' : 'B') + ' custa ' + money(difference < 0n ? -difference : difference) + ' a menos no período.';
      const details = add(result, 'div', '', 'field-grid');
      for (const [i, item] of rows.entries()) {
        const output = add(details, 'div');
        add(output, 'h4', (i ? 'B · ' + b.name() : 'A · ' + a.name()));
        summary(output, [['Custo estimado', money(item.total)], ['Por mês', money(item.monthly)], ['Por km', money(item.perKm)],
          ['Operação', money(item.operating)], ['Depreciação', money(item.loss)], ['Locação', money(item.lease)]]);
        if (item.covered) add(output, 'p', 'Operação já descontada em ' + money(item.covered) + ' pela cobertura da locação.', 'field-help');
      }
      add(result, 'p', 'Simulação para ' + count(first.km) + ' km em ' + term.months + ' meses, sem juros ou correção monetária. Nenhum lançamento foi alterado.', 'field-help');
    } catch {
      status.textContent = 'Confira prazo e distância em números inteiros positivos e os valores com até dois decimais. A revenda não pode superar o valor inicial, nem a cobertura superar o custo por km.';
    }
  };
  return ui;
}

export function mountFleetPlanning(doc: Document, source: IntelligenceSource, lost?: (message: string) => void) {
  let scope = new AbortController();
  const mounted: ReturnType<typeof section>[] = [];
  function clear() {
    scope.abort();
    scope = new AbortController();
    for (const ui of mounted.splice(0)) ui.panel.remove();
  }
  function render(state: IntelligenceState) {
    clear();
    const auth = state.authority;
    if (!auth || state.phase === 'loading' || state.phase === 'closed') return;
    const signal = scope.signal;
    const run: Run = async (ui, work) => {
      if (signal.aborted || ui.fields.disabled) return;
      ui.fields.disabled = true;
      ui.form.setAttribute('aria-busy', 'true');
      ui.result.replaceChildren();
      ui.status.textContent = 'Consultando a empresa…';
      try { await work(); }
      catch (error) {
        if (signal.aborted) return;
        if (error instanceof ApiError && ['denied', 'unauthenticated', 'fresh'].includes(error.kind)) {
          clear();
          if (error.kind === 'denied') doc.getElementById('intel-status')!.textContent = 'Acesso alterado. Atualize os indicadores para conferir as permissões.';
          else lost?.('Confirme novamente seu acesso para consultar os dados da empresa.');
          return;
        }
        ui.status.textContent = error instanceof ApiError && error.kind === 'invalid'
          ? 'Confira a reserva, o consumo e o prazo. Use dias inteiros e até três casas na quantidade.'
          : 'Não foi possível atualizar os dados. Tente de novo.';
      } finally {
        if (!signal.aborted) { ui.fields.disabled = false; ui.form.removeAttribute('aria-busy'); }
      }
    };
    if (auth.permissions?.includes('stock.tank.manage') && auth.permissions.includes('stock.movement.record') &&
        state.loaded.includes('tanks') && state.tanks.some(t => t.state === 'ACTIVE')) {
      mounted.push(supply(doc.getElementById('intel-stock-section')!, source, state, signal, run));
    }
    if (allowedDimension(auth, 'ASSET')) {
      mounted.push(comparison(doc.getElementById('intel-kpis-section')!, source, state, signal, run));
    }
  }
  return { render, clear };
}
