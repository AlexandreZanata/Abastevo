// Tolls, trips and freight in the developer portal (docs/product/road-costs.md
// and BR-API-007). Plan numbers come from the backend catalog, so the price
// per query shown here cannot drift from what is charged.

const escape = (value) => String(value).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

/** Monthly calls that one 200 answer consumes. */
export const CALL_COST = { query: 1, calculation: 5 };

export const ROAD_ENDPOINTS = [
  { path: '/v1/data/tolls', cost: CALL_COST.query, summary: 'Praças e pórticos de pedágio, por estado, rodovia, concessionária ou tipo.', params: 'state, road, operator_id, kind, limit, cursor' },
  { path: '/v1/data/tolls/{toll_id}', cost: CALL_COST.query, summary: 'Um ponto de cobrança, com preço, fonte e data.', params: 'sem parâmetros' },
  { path: '/v1/data/trips/cost', cost: CALL_COST.calculation, summary: 'Distância, pedágios e combustível entre duas cidades.', params: 'from, to, vehicle, round_trip, weekend, avoid_tolls, km_l_tenths, price_milli' },
  { path: '/v1/data/freight/quote', cost: CALL_COST.calculation, summary: 'Piso mínimo da ANTT com os pedágios da rota.', params: 'from, to, avoid_tolls ou distance_km, toll; axles, cargo, combination, high_performance, empty_return, diesel_price_milli, diesel_km_l_tenths' },
  { path: '/v1/data/freight/floor', cost: CALL_COST.query, summary: 'Tabelas A, B, C e D do piso mínimo em vigor.', params: 'sem parâmetros' },
  { path: '/v1/data/vehicles/consumption', cost: CALL_COST.query, summary: 'Consumo oficial de cada versão de carro (Inmetro).', params: 'brand, model, q, limit, cursor' },
  { path: '/v1/data/energy/tariffs', cost: CALL_COST.query, summary: 'Tarifa residencial por distribuidora (ANEEL), sem impostos.', params: 'sem parâmetros' },
];

export const CARGO_TYPES = [
  ['GENERAL', 'Carga geral'],
  ['SOLID_BULK', 'Granel sólido'],
  ['LIQUID_BULK', 'Granel líquido'],
  ['REFRIGERATED', 'Frigorificada ou aquecida'],
  ['CONTAINER', 'Conteinerizada'],
  ['NEO_BULK', 'Neogranel'],
  ['PRESSURIZED_BULK', 'Granel pressurizado'],
  ['DANGEROUS_GENERAL', 'Perigosa: carga geral'],
  ['DANGEROUS_SOLID_BULK', 'Perigosa: granel sólido'],
  ['DANGEROUS_LIQUID_BULK', 'Perigosa: granel líquido'],
  ['DANGEROUS_REFRIGERATED', 'Perigosa: frigorificada ou aquecida'],
  ['DANGEROUS_CONTAINER', 'Perigosa: conteinerizada'],
];

/** Reads the four plans from commercialapi/domain/plan.go. */
export function parsePlans(planGo) {
  const pattern = /DisplayName: "([^"]+)",\s*MonthlyCalls: (\d+), PriceCentavos: (\d+)/g;
  const plans = [...planGo.matchAll(pattern)].map(([, name, calls, price]) => ({ name, calls: Number(calls), centavos: Number(price) }));
  if (plans.length !== 4) throw new Error(`Expected 4 plans in domain/plan.go, found ${plans.length}`);
  return plans;
}

const integer = (value) => value.toLocaleString('pt-BR');
const reais = (value, digits) => `R$ ${value.toLocaleString('pt-BR', { minimumFractionDigits: digits, maximumFractionDigits: digits })}`;

/** Price of one answer, in reais with four decimals, or "Grátis". */
export function unitPrice(plan, calls) {
  return plan.centavos === 0 ? 'Grátis' : reais((plan.centavos * calls) / plan.calls / 100, 4);
}

function table(head, rows) {
  // On phones each row becomes a block and the numbers carry their column name.
  return `<div class="table-stack">
        <table>
          <thead><tr>${head.map(({ text, num }) => `<th scope="col"${num ? ' class="num"' : ''}>${text}</th>`).join('')}</tr></thead>
          <tbody>
            ${rows.map((row) => `<tr>${row.map((text, index) => (head[index].num ? `<td class="num" data-label="${head[index].text}">${text}</td>` : `<td>${text}</td>`)).join('')}</tr>`).join('\n            ')}
          </tbody>
        </table>
      </div>`;
}

export function priceTable(plans) {
  return `<h3 id="preco-por-consulta">Preço por consulta</h3>
      <p class="muted">Uma consulta comum usa ${CALL_COST.query} chamada da cota. Um cálculo de viagem ou de frete usa ${CALL_COST.calculation}.</p>
      ${table(
        [{ text: 'Plano' }, { text: 'Por mês', num: true }, { text: 'Chamadas', num: true }, { text: 'Cada consulta', num: true }, { text: 'Cada viagem ou frete', num: true }, { text: 'Cálculos por mês', num: true }],
        plans.map((plan) => [
          escape(plan.name),
          plan.centavos === 0 ? 'Grátis' : reais(plan.centavos / 100, 2),
          integer(plan.calls),
          unitPrice(plan, CALL_COST.query),
          unitPrice(plan, CALL_COST.calculation),
          integer(Math.floor(plan.calls / CALL_COST.calculation)),
        ]),
      )}
      <p class="muted">Valor da mensalidade dividido pelas chamadas do plano, com a cota usada por inteiro. Não há cobrança por excedente.</p>`;
}

function endpointTable() {
  return table(
    [{ text: 'Endpoint' }, { text: 'O que devolve' }, { text: 'Chamadas', num: true }],
    ROAD_ENDPOINTS.map(({ path, summary, cost }) => [`<code>GET ${escape(path)}</code>`, escape(summary), String(cost)]),
  );
}

export function productSection() {
  return `<section id="estradas">
      <h2>Pedágio, viagem e frete</h2>
      <p class="muted">Preço de pedágio por categoria, custo de uma viagem entre duas cidades e piso mínimo de frete da ANTT com os pedágios da rota. Vale para todos os planos, com o escopo <code>roads.read</code>.</p>
      ${endpointTable()}
      <div class="toolbar">
        <a class="btn btn-primary" href="/developers/console/#frete">Abrir o painel de frete</a>
        <a class="btn" href="/developers/docs/#frete">Ver a documentação</a>
      </div>
      <p class="muted">Cada preço traz fonte, data e situação. Um pedágio sem preço publicado vem como <code>null</code>, nunca como zero.</p>
    </section>`;
}

export const DOCS_HOW_TO = [['viagem', 'Custo de viagem com pedágio'], ['frete', 'Piso mínimo de frete']];
export const DOCS_REFERENCE = [['estradas', 'Pedágio, viagem e frete'], ['consumo', 'Chamadas por consulta']];
export const DOCS_EXPLANATION = [['pedagio-sem-preco', 'Pedágio sem preço publicado']];

export function howToSections() {
  return `<section id="viagem">
          <h2>How-to: calcular o custo de uma viagem</h2>
          <p>Informe as cidades pelo código do IBGE e a categoria do veículo. Com <code>km_l_tenths</code> (décimos de km/l) e <code>price_milli</code> (milésimos de real por litro), a resposta soma o combustível. Use os dois ou nenhum.</p>
          <pre><code>curl -sS "https://api.abastevo.com.br/v1/data/trips/cost?from=4106902&amp;to=3550308&amp;vehicle=CAR&amp;km_l_tenths=120&amp;price_milli=6290" \\
  -H "Authorization: Bearer $ABASTEVO_API_KEY"</code></pre>
          <p>Resposta resumida, com valores de exemplo em centavos:</p>
          <pre><code>{
  "vehicle": "CAR",
  "distance_m": 408000,
  "toll": { "amount": 2580, "priced": 6, "unknown": 0, "unconfirmed": 1, "by_distance": 0 },
  "energy": { "volume_milli": 34000, "cost": 21386, "km_l_tenths": 120, "price_milli": 6290 },
  "total": 23966,
  "return_trip": null
}</code></pre>
          <p>Categorias em <code>vehicle</code>: <code>MOTORCYCLE</code>, <code>CAR</code>, <code>CAR_TRAILER_3_AXLES</code>, <code>CAR_TRAILER_4_AXLES</code> e de <code>COMMERCIAL_2</code> a <code>COMMERCIAL_9</code> (caminhão ou ônibus, pelo número de eixos). Com <code>round_trip=true</code>, a volta é outra rota: um pedágio que só cobra em um sentido entra uma vez.</p>
        </section>

        <section id="frete">
          <h2>How-to: calcular um frete</h2>
          <p>Envie <code>from</code> e <code>to</code>, ou <code>distance_km</code> com o pedágio que você já conhece em <code>toll</code> (centavos). O <a href="/developers/console/#frete">painel de frete</a> do console monta esta chamada para você.</p>
          <pre><code>curl -sS "https://api.abastevo.com.br/v1/data/freight/quote?distance_km=408&amp;axles=5&amp;cargo=GENERAL" \\
  -H "Authorization: Bearer $ABASTEVO_API_KEY"</code></pre>
          <p>Resposta resumida, em centavos:</p>
          <pre><code>{
  "act": "Portaria SUROC 22/2026",
  "effective_from": "2026-09-30",
  "table": "A", "axles": 5, "axles_used": 5,
  "displacement": 278599, "loading": 65756, "empty_return": 0,
  "floor": 344355, "toll": 0, "total": 344355,
  "diesel": null
}</code></pre>
          <ul>
            <li><code>combination</code> (padrão <code>true</code>) escolhe entre a composição completa e só o cavalo mecânico; <code>high_performance</code> usa as tabelas de alto desempenho.</li>
            <li><code>empty_return=true</code> soma o retorno vazio obrigatório, 92% do deslocamento da volta. O pedágio da volta vem em <code>toll_return</code>, fora do total, e <code>toll_return_unknown</code> conta os pontos sem valor nessa soma.</li>
            <li>O pedágio é somado ao piso, como a lei manda. O diesel é só informação: ele já faz parte dos coeficientes.</li>
            <li>Lucro, impostos e administração não estão no piso. O resultado é uma estimativa para negociar, não um parecer jurídico.</li>
          </ul>
        </section>`;
}

export function referenceSections() {
  return `<section id="estradas">
          <h2>Reference: pedágio, viagem e frete</h2>
          <p>Todos usam o escopo <code>roads.read</code>. Dinheiro vem em centavos inteiros; campos <code>_e4</code> são décimos de milésimo de real.</p>
          ${table(
            [{ text: 'Endpoint' }, { text: 'Parâmetros' }, { text: 'Chamadas', num: true }],
            ROAD_ENDPOINTS.map(({ path, params, cost }) => [`<code>GET ${escape(path)}</code>`, escape(params), String(cost)]),
          )}
          <p>Tipos em <code>cargo</code>: ${CARGO_TYPES.map(([code, label]) => `<code>${code}</code> (${escape(label.toLowerCase())})`).join(', ')}.</p>
        </section>

        <section id="consumo">
          <h2>Reference: chamadas por consulta</h2>
          <p>Uma resposta <code>200</code> de consulta usa ${CALL_COST.query} chamada da cota mensal; uma de viagem ou de frete usa ${CALL_COST.calculation}, porque calcula a rota. O header <code>Abastevo-Call-Cost</code> traz esse número. Respostas <code>304</code>, erros e <code>/usage</code> não usam cota. Se a cota restante for menor que o custo, a resposta é <code>429 api.quota_exceeded</code>. Veja o <a href="/developers/#preco-por-consulta">preço por consulta em cada plano</a>.</p>
        </section>`;
}

export function explanationSection() {
  return `<section id="pedagio-sem-preco">
          <h2>Explanation: pedágio sem preço publicado</h2>
          <p>Nenhum preço é estimado. Cada pedágio traz <code>price_status</code>: <code>OFFICIAL</code> (tabela oficial), <code>COMMUNITY</code> (informado no OpenStreetMap), <code>UNCONFIRMED</code> (valor antigo ou sem data) ou <code>UNKNOWN</code> (sem preço). Na soma de uma rota, <code>unknown</code> conta os que ficaram de fora, <code>unconfirmed</code> os incluídos sem confirmação e <code>by_distance</code> os cobrados pela distância percorrida, que não entram no total. Mostre esses números junto do valor.</p>
        </section>`;
}

export function attributionNote() {
  return `<p>Nos dados de estrada, credite também a fonte de cada base:</p>
          <pre><code>Pedágios e rotas: © colaboradores do OpenStreetMap (ODbL 1.0) — https://www.openstreetmap.org/copyright
Tarifas federais e piso de frete: Fonte: ANTT
Consumo de carros: Fonte: Inmetro, PBE Veicular
Energia: Fonte: ANEEL</code></pre>
          <p>A base de pedágios é aberta: baixe de graça em <a href="https://abastevo.com.br/pedagios/#dados-abertos">abastevo.com.br/pedagios</a>. Se você publicar uma base derivada dela, a <a href="https://opendatacommons.org/licenses/odbl/1-0/">ODbL 1.0</a> pede a mesma licença. A cobrança da API é pela consulta, pela rota e pela hospedagem, não pela base.</p>`;
}

export const LLMS_ROADS = `
## Tolls, trips and freight (scope roads.read)

${ROAD_ENDPOINTS.map(({ path, cost }) => `- GET ${path} — ${cost} monthly call${cost === 1 ? '' : 's'} per 200 answer`).join('\n')}

Amounts are integer centavos. A null toll price means nobody published it; never read it as zero.
Toll data derives from OpenStreetMap (ODbL 1.0). Open download: https://abastevo.com.br/pedagios/
`;

/** Signed-in calculator; freight-panel.js runs it with the person's own key. */
export function freightPanel() {
  const options = (items, selected) => items.map(([value, label]) => `<option value="${value}"${value === selected ? ' selected' : ''}>${escape(label)}</option>`).join('');
  const check = (id, label, checked = false) => `<label class="check"><input id="${id}" type="checkbox"${checked ? ' checked' : ''} /> ${label}</label>`;
  return `<section id="frete" class="console-page" hidden>
          <h2 tabindex="-1" aria-level="1">Frete e pedágio</h2>
          <p class="muted">Piso mínimo da ANTT com os pedágios da rota. Cada cálculo usa ${CALL_COST.calculation} chamadas da sua cota.</p>
          <form id="form-freight" class="form-grid" novalidate>
            <div>
              <label for="fr-key">API Key com o escopo roads.read</label>
              <input id="fr-key" type="password" autocomplete="off" spellcheck="false" aria-describedby="fr-key-hint" />
              <p id="fr-key-hint" class="muted">Fica só na memória desta aba. Ao sair, ela é apagada.</p>
            </div>
            <div class="field-row">
              <div>
                <label for="fr-mode">Trajeto</label>
                <select id="fr-mode"><option value="cities">Entre duas cidades</option><option value="distance">Distância digitada</option></select>
              </div>
              <div data-freight-mode="cities"><label for="fr-from">Origem</label><input id="fr-from" type="text" list="fr-cities" autocomplete="off" placeholder="Ex.: Curitiba/PR" /></div>
              <div data-freight-mode="cities"><label for="fr-to">Destino</label><input id="fr-to" type="text" list="fr-cities" autocomplete="off" placeholder="Ex.: São Paulo/SP" /></div>
              <div data-freight-mode="distance" data-find="off" hidden><label for="fr-distance">Distância (km)</label><input id="fr-distance" type="text" inputmode="numeric" autocomplete="off" /></div>
              <div data-freight-mode="distance" data-find="off" hidden><label for="fr-toll">Pedágio (R$, opcional)</label><input id="fr-toll" type="text" inputmode="decimal" autocomplete="off" /></div>
            </div>
            <datalist id="fr-cities"></datalist>
            <div class="field-row">
              <div><label for="fr-cargo">Tipo de carga</label><select id="fr-cargo">${options(CARGO_TYPES, 'GENERAL')}</select></div>
              <div><label for="fr-axles">Eixos</label><select id="fr-axles">${options([2, 3, 4, 5, 6, 7, 8, 9].map((axles) => [axles, `${axles} eixos`]), 5)}</select></div>
              <div><label for="fr-diesel-price">Diesel (R$/l, opcional)</label><input id="fr-diesel-price" type="text" inputmode="decimal" autocomplete="off" /></div>
              <div><label for="fr-diesel-economy">Consumo (km/l, opcional)</label><input id="fr-diesel-economy" type="text" inputmode="decimal" autocomplete="off" /></div>
            </div>
            <div class="checks">
              ${check('fr-combination', 'Composição completa', true)}
              ${check('fr-high-performance', 'Alto desempenho')}
              ${check('fr-empty-return', 'Retorno vazio obrigatório')}
              ${check('fr-avoid-tolls', 'Evitar pedágios')}
            </div>
            <div class="toolbar">
              <button id="fr-submit" type="submit" class="btn btn-primary">Calcular frete</button>
              <p id="fr-status" class="muted" role="status" aria-live="polite"></p>
            </div>
          </form>
          <div id="fr-result" hidden>
            <div class="table-scroll" tabindex="0"><table>
              <caption class="sr-only">Resultado do cálculo de frete</caption>
              <tbody id="fr-rows"></tbody>
            </table></div>
            <ul id="fr-notes" class="muted"></ul>
          </div>
          <div id="fr-request" hidden>
            <div class="toolbar"><h3>Mesma consulta em cURL</h3><button id="fr-copy" type="button" class="btn btn-sm">Copiar</button></div>
            <pre><code id="fr-curl"></code></pre>
          </div>
        </section>`;
}
