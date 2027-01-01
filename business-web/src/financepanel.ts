import type { Advances } from './advances.js';
import { type Budgets, CATEGORY, DIMENSION } from './budgets.js';
import { type Consumption, REASON, type Vehicle } from './consumption.js';
import { cashPlan, repeated, settlements, aging, pressure, simulate, benchmarks, missingData } from './finance.js';
import { consumptionRate, money, product } from './format.js';
import { type Payables, SITUATION } from './payables.js';
import type { Reimbursements } from './reimbursements.js';

const date = (value: string) => value.split('-').reverse().join('/');
function node<K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, text = '', style = '') {
  const n = parent.ownerDocument.createElement(tag);
  n.textContent = text;
  if (style) n.className = style;
  parent.append(n);
  return n;
}
function action(parent: HTMLElement, text: string, click: () => void) {
  const button = node(parent, 'button', text, 'button-quiet');
  button.type = 'button'; button.onclick = click;
  return button;
}
function field(parent: HTMLElement, title: string, type: string, value = '') {
  const input = node(node(parent, 'label', title), 'input');
  input.type = type; input.value = value; input.autocomplete = 'off';
  return input;
}
function review(before: HTMLElement, id: string, title: string) {
  const box = before.ownerDocument.createElement('details');
  box.id = id; box.className = 'money-review'; box.hidden = true;
  before.before(box);
  node(box, 'summary', title);
  const scope = node(box, 'p', '', 'field-help');
  const body = node(box, 'div');
  let current: unknown;
  // A new list or cleared authority invalidates simulations and every stored action.
  return (rows: unknown[], cursor: string, render: (root: HTMLElement) => void) => {
    if (rows === current) return;
    current = rows; body.replaceChildren();
    box.hidden = !rows.length;
    if (box.hidden) { box.open = false; scope.textContent = ''; return; }
    scope.textContent = cursor ? 'Consulta parcial. Carregue as próximas páginas para completar a análise.' :
      'Somente os registros da consulta atual. Consulte novamente antes de decidir.';
    render(body);
  };
}
function results(root: HTMLElement) {
  const info = node(root, 'p', '', 'money-result');
  info.setAttribute('role', 'status');
  const list = node(root, 'ul', '', 'record-list');
  return { info, list };
}

export function billReview(before: HTMLElement, open: (id: string) => void) {
  const cash = review(before, 'cash-plan', 'Planejar o caixa por vencimento');
  const duplicates = review(before, 'duplicate-bills', 'Conferir documentos repetidos');
  return (state: Payables['state'], today: string) => {
    const view = (row: HTMLElement, b: Payables['state']['items'][number]) =>
      action(row, [b.supplier, b.document, b.due && date(b.due), SITUATION[b.state],
        'Total ' + money(b.owed), 'Saldo ' + money(b.left)].filter(Boolean).join(' · '), () => open(b.id));
    cash(state.items, state.cursor, root => {
      const row = node(root, 'div', '', 'field-grid');
      const end = field(row, 'Planejar até, inclusive', 'date', today);
      end.min = today;
      node(row, 'p', 'Dia de referência · ' + date(today), 'field-help');
      const { info, list } = results(root);
      const update = () => {
        list.replaceChildren();
        const plan = cashPlan(state.items, today, end.value);
        if (!plan) { info.textContent = 'Informe uma data a partir do dia de referência.'; return; }
        info.textContent = 'Necessário até ' + date(end.value) + ' · ' + money(plan.needed) + ' · inclui atrasos, exclui contas sem vencimento.';
        const labels = ['Em atraso', 'Vencem hoje', 'Até a data escolhida', 'Após essa data', 'Sem vencimento'];
        plan.groups.forEach((g, i) => {
          if (!g.bills.length) return;
          const details = node(node(list, 'li'), 'details');
          node(details, 'summary', labels[i] + ' · ' + g.bills.length + ' · ' + money(g.total));
          for (const bill of g.bills) view(node(details, 'div', '', 'state-actions'), bill);
        });
      };
      end.oninput = update; update();
    });
    duplicates(state.items, state.cursor, root => {
      node(root, 'p', 'Mesmo fornecedor e número, sem contas canceladas. Abra cada conta para conferir as despesas. Uma repetição pode ser legítima.');
      const groups = repeated(state.items), { info, list } = results(root);
      info.textContent = (groups.length ? 'Documentos para conferir · ' + groups.length : 'Nenhuma repetição nesta consulta.') +
        (state.history ? '' : ' Consulte Todas as contas para comparar também com as pagas.');
      for (const group of groups) {
        const item = node(list, 'li');
        node(item, 'strong', group[0].supplier + ' · ' + group[0].document);
        for (const bill of group) view(node(item, 'div', '', 'state-actions'), bill);
      }
    });
  };
}
export function claimReview(before: HTMLElement, open: (id: string) => void) {
  const claims = review(before, 'claim-review', 'Conferir o saldo de cada funcionário');
  return (state: Reimbursements['state']) => claims(state.mine ? [] : state.items, state.cursor, root => {
    const groups = settlements(state.items), { info, list } = results(root);
    info.textContent = 'Pessoas com saldo · ' + groups.length + '. Abra a despesa para revisar os pagamentos. Agrupar não registra um pagamento.';
    for (const g of groups) {
      const details = node(node(list, 'li'), 'details'), first = g.items[0];
      node(details, 'summary', first.employee + ' · Cadastro ' + first.employeeId.slice(-8) + ' · ' + money(g.total));
      for (const item of g.items) action(node(details, 'div', '', 'state-actions'),
        [date(item.day), CATEGORY[item.category], money(item.left)].join(' · '), () => open(item.id));
    }
  });
}
export function advanceReview(before: HTMLElement, open: (id: string) => void) {
  const reviewAge = review(before, 'advance-age', 'Acompanhar o tempo sem acerto');
  return (state: Advances['state'], today: string) => reviewAge(state.mine ? [] : state.items, state.cursor, root => {
    const threshold = field(root, 'Em aberto há pelo menos quantos dias?', 'number', '7');
    threshold.min = '1'; threshold.max = '36500';
    node(root, 'p', 'Contagem por dia corrido até ' + date(today) + '. O prazo serve para esta consulta e não altera os acordos da empresa.', 'field-help');
    const { info, list } = results(root);
    const update = () => {
      list.replaceChildren();
      const rows = aging(state.items, today, threshold.valueAsNumber);
      if (!rows) { info.textContent = 'Informe de 1 a 36.500 dias inteiros.'; return; }
      info.textContent = 'Adiantamentos a revisar · ' + rows.length + ' · ' + money(rows.reduce((n, r) => n + BigInt(r.item.open), 0n));
      for (const { item, days } of rows) {
        const row = node(list, 'li');
        node(row, 'strong', item.employee + ' · ' + days + (days === 1 ? ' dia' : ' dias'));
        action(row, 'Revisar ' + money(item.open) + ' de ' + date(item.day), () => open(item.id));
      }
    };
    threshold.oninput = update; update();
  });
}

type BudgetLine = Budgets['state']['lines'][number];
export function budgetReview(before: HTMLElement) {
  const limits = review(before, 'budget-pressure', 'Conferir o impacto das pendências');
  const model = review(before, 'budget-scenario', 'Simular uma despesa nos limites escolhidos');
  const amountDue = (n: bigint) => n < 0n ? 'Faltam ' + money(-n) : 'Restam ' + money(n);
  let state: Budgets['state'] | undefined, named: Budgets['state']['choices'] | undefined;
  const label = (v: BudgetLine) => [DIMENSION[v.dimension], v.target ?
    state?.choices.find(item => v.dimension === state?.dimension && item.id === v.target)?.name ?? 'Destino ' + String(v.target).slice(-8) :
    state?.authority?.organization.name, CATEGORY[v.category], date(v.start) + ' até antes de ' + date(v.end), 'Limite ' + money(v.limit)].join(' · ');
  const titled = (parent: HTMLElement, tag: 'strong' | 'span', v: BudgetLine) => { node(parent, tag, label(v)).dataset.line = v.id; };
  return (next: Budgets['state']) => {
    state = next;
    limits(next.lines, next.cursor, root => {
      const rows = pressure(next.lines), { info, list } = results(root);
      info.textContent = rows.length ? 'Limites para revisar · ' + rows.length + '. A simulação considera a aprovação de todas as pendências.' :
        'Nenhum dos limites consultados fica negativo com as pendências atuais.';
      for (const { line, after } of rows) {
        const row = node(list, 'li');
        titled(row, 'strong', line);
        node(row, 'p', (line.over ? 'Já excedido' : 'Em risco') + ' · Saldo ' + money(line.available) + ' · Pendente ' + money(line.pending));
        node(row, 'p', 'Com as pendências aprovadas · ' + amountDue(after));
      }
    });
    model(next.lines, next.cursor, root => {
      node(root, 'p', 'Marque os limites que deseja testar. O valor integral será aplicado a cada um, sem somar saldos. A simulação não confirma o enquadramento da despesa nem reserva orçamento.');
      const choices = node(root, 'fieldset');
      node(choices, 'legend', 'Limites da simulação');
      const selected = new Set<string>();
      for (const line of next.lines) {
        const wrap = node(choices, 'label', '', 'check-label');
        const box = node(wrap, 'input');
        box.type = 'checkbox';
        titled(wrap, 'span', line);
        box.onchange = () => { if (box.checked) selected.add(line.id); else selected.delete(line.id); update(); };
      }
      const amount = field(root, 'Despesa proposta (R$)', 'text');
      amount.inputMode = 'decimal'; amount.maxLength = 14;
      const { info, list } = results(root);
      function update() {
        list.replaceChildren();
        const rows = simulate(next.lines, selected, amount.value);
        info.textContent = rows ? 'Após a nova despesa' : !selected.size ? 'Marque pelo menos um limite.' : 'Informe um valor positivo em reais, com até duas casas decimais.';
        for (const { line, after, withPending } of rows ?? []) {
          const row = node(list, 'li');
          titled(row, 'strong', line);
          node(row, 'p', amountDue(after) + ' · Saldo anterior ' + money(line.available));
          node(row, 'p', 'Incluindo as pendências · ' + amountDue(withPending));
        }
      }
      amount.oninput = update; update();
    });
    // The names arrive after the balances. Only the texts change, so the marked limits and the typed value stay.
    if (named === next.choices) return;
    named = next.choices;
    for (const line of next.lines) {
      for (const el of before.parentElement!.querySelectorAll(`.money-review [data-line="${line.id}"]`)) el.textContent = label(line);
    }
  };
}

const vehicleName = (v: Vehicle) => [v.name, v.identifier].filter(Boolean).join(' · ');
export function fuelReview(before: HTMLElement, open: (id: string) => void) {
  const averages = review(before, 'fleet-average', 'Comparar o consumo com a média da frota');
  const gaps = review(before, 'fuel-gaps', 'Resolver lacunas de medição');
  return (state: Consumption['state']) => {
    averages(state.vehicles, state.cursor, root => {
      const groups = benchmarks(state.vehicles);
      node(root, 'p', groups.length ? 'A média usa o uso e o volume totais dos intervalos válidos no período consultado. Compare veículos que trabalham em condições semelhantes.' :
        'Ainda não há intervalos completos com medição válida.');
      for (const g of groups) {
        const f = g.members[0].figure, hours = f.basis === 'HOURS';
        const per100 = state.authority?.consumptionPer100, rate = consumptionRate(Number(g.usage), Number(g.quantity), hours, per100);
        const part = node(root, 'details');
        node(part, 'summary', [product(f.product), f.imported ? 'Importado' : 'Aprovado', rate].join(' · '));
        const scaledCost = g.cost * (hours ? 3600n : 1000n);
        node(part, 'p', 'Custo médio · ' + money((scaledCost + g.usage / 2n) / g.usage) + (hours ? '/h' : '/km'));
        const list = node(part, 'ul', '', 'record-list');
        for (const { vehicle, figure } of g.members) {
          const item = node(list, 'li');
          // Above the average is said of the figure that is shown.
          const ratio = hours || per100 ? (figure.quantity / figure.usage) / (Number(g.quantity) / Number(g.usage)) :
            (figure.usage / figure.quantity) / (Number(g.usage) / Number(g.quantity));
          const difference = Math.round((ratio - 1) * 1000) / 10;
          const note = g.members.length === 1 ? 'Veículo único' : difference === 0 ? 'Na média' :
            Math.abs(difference).toLocaleString('pt-BR') + (difference > 0 ? '% acima da média' : '% abaixo da média');
          node(item, 'strong', vehicleName(vehicle));
          node(item, 'p', consumptionRate(figure.usage, figure.quantity, hours, per100) + ' · ' + note);
          action(item, 'Conferir intervalos de ' + vehicleName(vehicle), () => open(vehicle.id));
        }
      }
    });
    gaps(state.vehicles, state.cursor, root => {
      const data = missingData(state.vehicles), { info, list } = results(root);
      info.textContent = data.length ? 'Veículos a conferir · ' + data.length :
        'Os veículos consultados não têm pendências de medição informadas.';
      for (const { vehicle, incomplete } of data) {
        const row = node(list, 'li'), waiting = vehicle.waiting;
        node(row, 'strong', vehicleName(vehicle));
        if (incomplete) node(row, 'p', 'Intervalos sem cálculo · ' + incomplete + '. Confira o motivo em cada intervalo.');
        if (waiting.reason) node(row, 'p', 'Motivo registrado · ' + REASON[waiting.reason]);
        if (waiting.since || waiting.fuelings) node(row, 'p', 'Abastecimentos aguardando fechamento · ' + waiting.fuelings +
          (waiting.sinceDay ? ' desde ' + date(waiting.sinceDay) : '') + '. Confira a leitura e o registro de tanque cheio.');
        if (vehicle.totals.length) action(row, 'Revisar intervalos de ' + vehicleName(vehicle), () => open(vehicle.id));
      }
    });
  };
}
