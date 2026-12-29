import fs from 'node:fs';
import { collection, requestExample } from './collection.mjs';
import path from 'node:path';
import crypto from 'node:crypto';
import vm from 'node:vm';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import {
  attributionNote, CALL_COST, DOCS_EXPLANATION, DOCS_HOW_TO, DOCS_REFERENCE, explanationSection, freightPanel, howToSections,
  LLMS_ROADS, parsePlans, priceTable, productSection, referenceSections,
} from './road-costs.mjs';
import { PORTAL_FILES, portalBar, portalFile, portalNav } from '../../landing/scripts/portal/shell.mjs';
import { BRAND_FILES, brandFile, fontHints, PORTAL_URL, SITE_ORIGIN, siteFonts, siteHeader, siteStyles } from '../../landing/scripts/site-chrome.mjs';
import { firstCall } from './first-call.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const ROOT = path.resolve(__dirname, '..');
const REPO_ROOT = path.resolve(ROOT, '..');
const DIST = path.join(ROOT, 'dist', 'developers');
const SPEC_YAML = path.join(REPO_ROOT, 'contracts', 'openapi', 'commercial-v1.yaml');

function write(rel, content) {
  const full = path.join(DIST, rel);
  fs.mkdirSync(path.dirname(full), { recursive: true });
  fs.writeFileSync(full, content);
}

// Assets keep stable names and a one-hour cache: the content hash in the
// address gives a new page its own files at once.
const versions = new Map();
const asset = (name) => {
  if (!versions.has(name)) throw new Error(`Unknown asset: ${name}`);
  return `/developers/assets/${name}?v=${versions.get(name)}`;
};
function writeAsset(name, bytes) {
  write(path.join('assets', name), bytes);
  versions.set(name, crypto.createHash('sha256').update(bytes).digest('hex').slice(0, 8));
}

const SITE_HEADER = siteHeader({ origin: SITE_ORIGIN, brand: '/developers/assets/brand' })
  .replaceAll(`href="${PORTAL_URL}"`, 'href="/developers/" aria-current="true"');

// The terms are split for reading only: parseTerms refuses any lost character,
// because the console records acceptance of the exact text by its SHA-256.
const forms = { TextEncoder };
vm.runInNewContext(fs.readFileSync(path.join(ROOT, 'static', 'assets', 'console-forms.js'), 'utf8'), forms);
const escapeText = (text) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
function termsArticle(text) {
  const terms = forms.consoleForms.parseTerms(text);
  if (!terms) throw new Error('The API terms no longer follow "N. Heading: text"; update parseTerms');
  const items = terms.items.map(({ number, heading, body }) => `
        <section><h2>${number}. ${escapeText(heading)}</h2><p>${escapeText(body)}</p></section>`);
  return `<div class="terms-page">
        <p class="terms-title">${escapeText(terms.title)}</p>${items.join('')}
      </div>`;
}

const PAGES = [
  ['/developers/', 'Visão Geral', 'home'],
  ['/developers/docs/', 'Documentação', 'docs'],
  ['/developers/reference/', 'Referência API', 'reference'],
  ['/developers/playground/', 'Playground', 'playground'],
  ['/developers/changelog/', 'Changelog', 'changelog'],
  ['/developers/status/', 'Status', 'status'],
];

function layout({ title, description, active, body, noindex = false, scripts = [], styles = [], frame = '' }) {
  const robots = noindex
    ? '<meta name="robots" content="noindex, nofollow" />'
    : '<meta name="robots" content="index, follow" />';
  const link = ([href, label, id]) => `<a href="${href}"${active === id ? ' aria-current="page"' : ''}>${label}</a>`;
  const scriptTags = [
    ...styles.map((s) => `<link rel="stylesheet" href="${asset(s)}" />`),
    ...scripts.map((s) => `<script src="${asset(s)}" ${s === 'portal.js' ? 'type="module"' : 'defer'}></script>`),
  ].join('\n  ');
  return `<!doctype html>
<html lang="pt-BR">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>${title} — Abastevo API</title>
  <meta name="description" content="${description}" />
  ${robots}
  <meta name="theme-color" content="#000000" />
  <link rel="icon" type="image/svg+xml" sizes="any" href="/developers/assets/brand/favicon-mono.svg" media="(prefers-color-scheme: light)" />
  <link rel="icon" type="image/svg+xml" sizes="any" href="/developers/assets/brand/favicon-dark.svg" media="(prefers-color-scheme: dark)" />
  ${fontHints('/developers/assets/fonts').join('\n  ')}
  <link rel="stylesheet" href="${asset('site.css')}" />
  ${styles.length > 0 ? '' : `<link rel="stylesheet" href="${asset('developers.css')}" />\n  `}${scriptTags}
</head>
<body class="landing-home">
  <a class="skip-link" href="#conteudo">Pular para o conteúdo</a>
  ${SITE_HEADER}
  <div class="docs-bar">
    <div class="shell docs-bar-inner">
      <nav class="docs-nav" aria-label="Navegação Developers">
        ${PAGES.map(link).join('\n        ')}
      </nav>
      <a class="btn btn-primary btn-sm" href="/developers/console/">Console / Chaves</a>
    </div>
  </div>
${frame}  <main id="conteudo" class="shell">
${body}
  </main>
  <footer class="footer">
    <div class="shell">
      <div class="footer-top">
        <a href="${SITE_ORIGIN}/" class="brand" aria-label="abastevo - início">
          <img src="/developers/assets/brand/abastevo-logo.svg" alt="" width="28" height="28">
          <img src="/developers/assets/brand/abastevo-wordmark.svg" alt="abastevo" class="brand-word" width="96" height="12">
        </a>
        <p class="footer-tagline"><strong>Abastevo API</strong> — Infraestrutura gerenciada de dados de combustíveis do Brasil.</p>
      </div>
      <div class="footer-cols">
        <nav aria-label="Portal">
          <h2>Portal</h2>
          ${PAGES.map(([href, label]) => `<a href="${href}">${label}</a>`).join('')}
        </nav>
        <nav aria-label="Contrato">
          <h2>Contrato</h2>
          <a href="/developers/openapi.yaml">OpenAPI YAML</a>
          <a href="/developers/openapi.json">OpenAPI JSON</a>
          <a href="/developers/llms.txt">llms.txt</a>
        </nav>
        <nav aria-label="Condições">
          <h2>Condições</h2>
          <a href="/developers/terms/">Termos da API</a>
          <a href="/developers/sla/">SLA</a>
        </nav>
      </div>
      <div class="footer-legal">
        <p>Dados públicos em <a href="${SITE_ORIGIN}/">abastevo.com.br</a> permanecem gratuitos. Fonte: ANP.</p>
      </div>
    </div>
  </footer>
</body>
</html>
`;
}

fs.rmSync(path.join(ROOT, 'dist'), { recursive: true, force: true });
fs.mkdirSync(path.join(DIST, 'assets'), { recursive: true });

for (const file of fs.readdirSync(path.join(ROOT, 'static', 'assets'))) {
  if (file !== 'reference.js') writeAsset(file, fs.readFileSync(path.join(ROOT, 'static', 'assets', file)));
}
writeAsset('site.css', siteStyles({ fonts: '/developers/assets/fonts', blocks: ['header', 'page'] }));
for (const name of PORTAL_FILES) writeAsset(name, portalFile(name));
for (const { file, bytes } of siteFonts()) write(path.join('assets', 'fonts', file), bytes);
for (const name of BRAND_FILES) write(path.join('assets', 'brand', name), brandFile(name));

const yamlText = fs.readFileSync(SPEC_YAML, 'utf8');
write('openapi.yaml', yamlText);
const jsonText = execFileSync(
  'python3',
  ['-c', 'import json,sys,yaml; print(json.dumps(yaml.safe_load(open(sys.argv[1], encoding="utf-8")), ensure_ascii=False, indent=2))', SPEC_YAML],
  { encoding: 'utf8' },
);
write('openapi.json', jsonText);
const spec = JSON.parse(jsonText);
write('abastevo.postman_collection.json', JSON.stringify(collection(spec), null, 2) + '\n');

// SCR-DEV-03. Package the public fields the explorer displays in the same
// versioned asset as the renderer. SDK downloads keep the entire contract.
function referenceData(spec) {
  const resolve = (entry) => {
    if (!entry.$ref) return entry;
    const value = entry.$ref.startsWith('#/') && entry.$ref.slice(2).split('/').reduce((o, key) => o?.[key], spec);
    if (!value) throw new Error(`Unknown reference: ${entry.$ref}`);
    return value;
  };
  const paths = {};
  for (const [route, item] of Object.entries(spec.paths)) {
    paths[route] = {};
    for (const method of ['get', 'post', 'put', 'patch', 'delete']) {
      if (!item[method]) continue;
      const { tags, operationId, summary, description, security, parameters, responses } = item[method];
      paths[route][method] = {
        tags, operationId, summary, description, security, exampleUrl: requestExample(spec, route, item[method]),
        parameters: parameters?.map(resolve).map(({ name, in: location, required, description }) =>
          ({ name, in: location, required, description })),
        responses: Object.fromEntries(Object.entries(responses).map(([code, entry]) =>
          [code, { description: resolve(entry).description }])),
      };
    }
  }
  return { openapi: spec.openapi, info: { version: spec.info.version }, paths };
}

const renderer = fs.readFileSync(path.join(ROOT, 'static', 'assets', 'reference.js'), 'utf8');
const payload = JSON.stringify(referenceData(spec));
writeAsset('reference.js', `(${renderer})(JSON.parse(${JSON.stringify(payload)}));\n`);

write(
  'llms.txt',
  `# Abastevo Data API

> Managed REST API for Brazilian fuel station registry, official ANP prices, organized history, incremental changes, regional benchmarks, road tolls, trip costs and freight floor quotes.

- Overview & Pricing: https://developers.abastevo.com.br/developers/
- Documentation (Diátaxis): https://developers.abastevo.com.br/developers/docs/
- Interactive Reference: https://developers.abastevo.com.br/developers/reference/
- OpenAPI 3.1 (YAML): https://developers.abastevo.com.br/developers/openapi.yaml
- OpenAPI 3.1 (JSON): https://developers.abastevo.com.br/developers/openapi.json
- Postman 2.1: https://developers.abastevo.com.br/developers/abastevo.postman_collection.json
- Sandbox Playground: https://developers.abastevo.com.br/developers/playground/
- Changelog: https://developers.abastevo.com.br/developers/changelog/
- Terms: https://developers.abastevo.com.br/developers/terms/
- Status: https://developers.abastevo.com.br/developers/status/

Prices use exact integer milli-BRL (5899 = R$ 5.899). Mandatory attribution: "Fonte: ANP".
304 Not Modified responses do not consume monthly quota.
${LLMS_ROADS}`,
);

// Extract exact terms text from backend Go constant so legal text cannot drift.
const termsGo = fs.readFileSync(
  path.join(REPO_ROOT, 'backend', 'internal', 'modules', 'commercialapi', 'domain', 'terms.go'),
  'utf8',
);
const termsMatch = termsGo.match(/TermsTextPTBR = `([\s\S]*?)`/);
if (!termsMatch) throw new Error('Could not extract TermsTextPTBR from domain/terms.go');
const termsText = termsMatch[1];

const plans = parsePlans(fs.readFileSync(path.join(REPO_ROOT, 'backend', 'internal', 'modules', 'commercialapi', 'domain', 'plan.go'), 'utf8'));
const docsLinks = (links) => links.map(([id, label]) => `<li><a href="#${id}">${label}</a></li>`).join('\n          ');

// 1. Landing (/developers/)
write(
  'index.html',
  layout({
    title: 'API de Combustíveis do Brasil',
    description: 'Infraestrutura gerenciada de dados cadastrais e histórico oficial ANP para apps de mobilidade, frotas, ERPs, logística, locadoras e fintechs.',
    active: 'home',
    body: `
    <section class="hero">
      <div>
        <p class="kicker">Abastevo Developers</p>
        <h1 class="lp-title">Dados de postos e preços da ANP para o seu sistema</h1>
        <p class="lp-lead">Com a Abastevo API, seu servidor consulta postos, compara preços semanais e calcula custos de viagem e frete. Experimente com dados de teste antes de criar uma conta.</p>
        <div class="cta-row">
          <a class="btn btn-primary" href="/developers/playground/">Testar sem chave</a>
          <a class="btn" href="/developers/docs/#quickstart">Integrar no servidor</a>
        </div>
        <p class="field-help">O <a href="#planos">plano Desenvolvedor</a> inclui 1.000 chamadas gratuitas por mês. <a href="/developers/reference/">Ver rotas e OpenAPI</a></p>
      </div>
      <div class="card card-dark">
        <span class="pill pill-get">GET</span> <code>/v1/data/sandbox/stations</code>
        <h2>Teste no terminal</h2>
        <p class="muted">Consulte postos fictícios sem login e sem consumir a cota mensal.</p>
        <pre tabindex="0"><code>curl -q -sS --max-time 10 'https://api.abastevo.com.br/v1/data/sandbox/stations'</code></pre>
        <p class="muted">Procure <code>sandbox: true</code> e a lista <code>items</code> no JSON. Com o <code>station_id</code> de um item, consulte os preços de teste no Playground.</p>
      </div>
    </section>

    <div class="notice">
      <strong>Transparência de dados abertos:</strong> os dados públicos exibidos em <a href="https://abastevo.com.br/">abastevo.com.br</a> e nos aplicativos permanecem gratuitos. A cobrança da Abastevo API refere-se exclusivamente à infraestrutura gerenciada, normalização, processamento, histórico organizado, disponibilidade e suporte.
    </div>

    <section>
      <h2>Quem usa a Abastevo API</h2>
      <div class="grid grid-3">
        <div class="card"><h3>Aplicativos de mobilidade</h3><p class="muted">Estime custos de rota e exiba postos próximos via consulta geoespacial sem armazenar coordenadas do usuário.</p></div>
        <div class="card"><h3>Gestão de frotas</h3><p class="muted">Audite abastecimentos comparando valor pago contra o benchmark estadual/municipal da semana ANP.</p></div>
        <div class="card"><h3>ERPs</h3><p class="muted">Resolva postos por CNPJ e sincronize alterações incrementais com <code>/stations/changes</code>.</p></div>
        <div class="card"><h3>Plataformas de logística</h3><p class="muted">Calcule custo médio de Diesel S10/S500 por UF e acompanhe revisões semanais publicadas.</p></div>
        <div class="card"><h3>Sistemas de locadoras</h3><p class="muted">Padronize estimativas de combustível e históricos comparáveis por período sem scrapers frágeis.</p></div>
        <div class="card"><h3>Fintechs de benefícios</h3><p class="muted">Enriqueça faturas e conciliações automotivas com dados normalizados e proveniência auditável.</p></div>
      </div>
    </section>

    ${productSection()}

    <section id="planos">
      <h2>Planos e preços</h2>
      <p class="muted">Cota rígida sem cobrança surpresa. Respostas <code>304 Not Modified</code>, erros <code>4xx</code>/<code>429</code>/<code>5xx</code> e <code>/usage</code> não consomem cota.</p>
      <div class="grid grid-4">
        <div class="card">
          <h3>Desenvolvedor</h3>
          <div class="price">Gratuito</div>
          <p class="muted">1.000 consultas / mês</p>
          <ul class="features">
            <li>10 req/min (burst 5)</li>
            <li>Histórico: últimas 4 semanas</li>
            <li>2 chaves ativas</li>
            <li>Documentação + Playground</li>
          </ul>
          <a class="btn" href="/developers/console/">Criar chave grátis</a>
        </div>
        <div class="card">
          <h3>Starter</h3>
          <div class="price">R$ 99,90<span>/mês</span></div>
          <p class="muted">25.000 consultas / mês</p>
          <ul class="features">
            <li>60 req/min (burst 15)</li>
            <li>Histórico: 6 meses</li>
            <li>5 chaves ativas</li>
            <li>Alertas 80% / 100% + e-mail 48h</li>
          </ul>
          <a class="btn btn-primary" href="/developers/console/">Assinar Starter</a>
        </div>
        <div class="card card-dark">
          <h3>Business</h3>
          <div class="price">R$ 299,90<span>/mês</span></div>
          <p class="muted">150.000 consultas / mês</p>
          <ul class="features">
            <li>300 req/min (burst 60)</li>
            <li>Histórico: 24 meses</li>
            <li>15 chaves ativas + <strong>IP allowlist</strong></li>
            <li>Suporte prioritário 24h úteis</li>
          </ul>
          <a class="btn btn-primary" href="/developers/console/">Assinar Business</a>
        </div>
        <div class="card">
          <h3>Scale</h3>
          <div class="price">R$ 999,90<span>/mês</span></div>
          <p class="muted">1.000.000 consultas / mês</p>
          <ul class="features">
            <li>1.200 req/min (burst 200)</li>
            <li>Histórico completo disponível</li>
            <li>50 chaves ativas + <strong>IP allowlist</strong></li>
            <li>Onboarding assistido</li>
          </ul>
          <a class="btn btn-primary" href="/developers/console/">Assinar Scale</a>
        </div>
      </div>
      ${priceTable(plans)}
    </section>

    <section>
      <div class="faq-split">
        <div class="faq-intro"><h2>Perguntas frequentes</h2></div>
        <div class="faq-list">
          <details class="faq-item"><summary class="faq-summary"><span>Por que usar valores em <code>milli_brl</code>?</span></summary>
            <div class="faq-content"><p>Combustíveis no Brasil usam três casas decimais (ex.: R$ 5,899). Inteiros evitam erros de ponto flutuante em ERPs e faturas.</p></div>
          </details>
          <details class="faq-item"><summary class="faq-summary"><span>Os preços são em tempo real na bomba?</span></summary>
            <div class="faq-content"><p>Não. O MVP comercial expõe preços oficiais semanais da ANP com semana de referência e checksum. Dados comunitários permanecem fora da API paga até revisão jurídica.</p></div>
          </details>
          <details class="faq-item"><summary class="faq-summary"><span>Preciso exibir atribuição da fonte?</span></summary>
            <div class="faq-content"><p>Sim. Exiba <code>Fonte: ANP</code>, link oficial e período de referência onde preços ou benchmarks aparecerem. Pedágios, frete e consumo têm <a href="/developers/docs/#atribuicao">créditos próprios</a>.</p></div>
          </details>
          <details class="faq-item"><summary class="faq-summary"><span>Como funcionam Pix, Boleto e Nota Fiscal?</span></summary>
            <div class="faq-content"><p>O beta usa assinatura recorrente via Stripe. Pix, Boleto e NFS-e automatizada para PJ entram na etapa de GA comercial via Asaas.</p></div>
          </details>
          <details class="faq-item"><summary class="faq-summary"><span>Quanto usa um cálculo de frete?</span></summary>
            <div class="faq-content"><p>Cinco chamadas da cota, no plano que você já tem. Uma consulta comum usa uma. Veja o <a href="#preco-por-consulta">preço por consulta</a>.</p></div>
          </details>
          <details class="faq-item"><summary class="faq-summary"><span>A base de pedágios é aberta?</span></summary>
            <div class="faq-content"><p>Sim. Baixe de graça em <a href="https://abastevo.com.br/pedagios/#dados-abertos">abastevo.com.br/pedagios</a>, sob a ODbL 1.0. A API cobra pela consulta, pela rota e pela hospedagem.</p></div>
          </details>
        </div>
      </div>
    </section>`,
  }),
);

// 2. Documentation — Diátaxis (/developers/docs/)
write(
  'docs/index.html',
  layout({
    title: 'Documentação',
    description: 'Integre a Abastevo API no servidor com cURL ou Node.js. Consulte escopos, paginação, cache e orientações por código de erro.',
    active: 'docs',
    scripts: ['examples.js'],
    body: `
    <div class="docs-layout">
      <aside class="sidebar" aria-label="Índice da documentação">
        <details class="faq-item" id="docs-index">
          <summary class="faq-summary">Índice</summary>
          <nav aria-label="Seções da documentação">
            <h4>Tutorial</h4>
            <ul><li><a href="#quickstart">Primeira consulta de postos</a></li></ul>
            <h4>Guias práticos</h4>
            <ul>
              <li><a href="#paginacao">Paginação por cursor</a></li>
              <li><a href="#etag">Cache com ETag / 304 grátis</a></li>
              <li><a href="#rotacao">Rotação de chave sem downtime</a></li>
              <li><a href="#delta">Sync incremental no ERP</a></li>
              <li><a href="#atribuicao">Atribuição obrigatória</a></li>
              ${docsLinks(DOCS_HOW_TO)}
            </ul>
            <h4>Referência</h4>
            <ul>
              <li><a href="#erros">Códigos de erro</a></li>
              <li><a href="#headers">Headers RateLimit e HTTP</a></li>
              <li><a href="#escopos">Escopos de chave</a></li>
              ${docsLinks(DOCS_REFERENCE)}
              <li><a href="/developers/reference/">OpenAPI 3.1 interativo →</a></li>
            </ul>
            <h4>Explicações</h4>
            <ul>
              <li><a href="#metodologia">Metodologia e corte ≥ 5 postos</a></li>
              <li><a href="#privacidade">Privacidade em /nearby</a></li>
              ${docsLinks(DOCS_EXPLANATION)}
              <li><a href="#versionamento">Versionamento e depreciação</a></li>
            </ul>
          </nav>
        </details>
      </aside>
      <article>
        <h1>Documentação Abastevo API</h1>
        <p class="muted">Da primeira chamada no servidor à sincronização do cadastro. Para ver todos os parâmetros, abra a <a href="/developers/reference/">referência de rotas</a>.</p>

        ${firstCall(escapeText)}

        <section id="paginacao">
          <h2>Paginação por cursor</h2>
          <p>Em <code>/v1/data/stations</code>, use <code>limit</code> de 1 a 100 (padrão 20). Envie <code>next_cursor</code> como <code>cursor</code> na próxima consulta, com os mesmos filtros e limite. Pare quando vier <code>""</code>. Se trocar os filtros ou se o cursor expirar após 15 minutos, recomece sem cursor.</p>
        </section>

        <section id="etag">
          <h2>Economize cota com ETag</h2>
          <p>Guarde a resposta <code>200</code> e o <code>ETag</code> de cada consulta de postos, exceto <code>/stations/nearby</code>, que não fica em cache e sempre usa uma chamada. Para atualizar a mesma URL, envie esse valor inteiro em <code>If-None-Match</code>. Com <code>304 Not Modified</code>, reutilize a cópia salva sem tentar ler JSON no corpo. O <code>304</code> não consome a cota mensal e continua sujeito ao limite por minuto.</p>
          <p>O <code>304</code> só vale por pouco tempo, até cerca de dois minutos depois da primeira resposta. Depois disso, a mesma consulta volta com <code>200</code> e um <code>ETag</code> novo e usa a cota, mesmo que os dados da ANP não tenham mudado. Em <code>/stations/changes</code>, repita o mesmo <code>since</code>: sem esse parâmetro, o <code>ETag</code> muda a cada segundo.</p>
        </section>

        <section id="rotacao">
          <h2>How-to: rotacionar chaves sem downtime</h2>
          <p>Ao rotacionar uma chave com janela de overlap (1 a 168 horas), a chave antiga e a nova funcionam simultaneamente compartilhando o mesmo <code>family_id</code> (orçamento de rate limit). Atualize seu serviço, confirme tráfego na nova e deixe o overlap expirar (ou revogue manualmente). Cada chave tem uma troca por vez: enquanto a antiga ainda funcionar, uma nova rotação responde <code>409 developer.conflict</code>; para trocar de novo antes do fim do overlap, revogue a antiga.</p>
        </section>

        <section id="delta">
          <h2>How-to: sincronização incremental para ERPs</h2>
          <p>Evite varrer todo o cadastro repetidamente. Persista o maior <code>created_at</code> processado e consulte <code>GET /v1/data/stations/changes?since=2026-12-01T00:00:00Z</code> paginando via cursor. Um posto suspenso ou revogado que volta às listas aparece de novo, com o <code>created_at</code> original: grave por <code>station_id</code>.</p>
        </section>

        <section id="atribuicao">
          <h2>How-to: atribuição obrigatória (Fonte: ANP)</h2>
          <p>Exiba próximo aos valores exibidos ao usuário final:</p>
          <pre><code>Dados oficiais: Fonte: ANP (semana de 06/12/2026 a 12/12/2026) — https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos</code></pre>
          ${attributionNote()}
        </section>

        ${howToSections()}

        <section id="erros">
          <h2>Como resolver erros da API</h2>
          <p>Veja o status HTTP e <code>error.code</code> no JSON quando disponível. Se precisar de suporte, informe o horário, o código e o <code>X-Request-ID</code>. Remova chaves, cabeçalhos de autorização e parâmetros privados.</p>
          <table>
            <thead><tr><th>HTTP</th><th>Código</th><th>Próximo passo</th></tr></thead>
            <tbody>
              <tr><td>400</td><td><code>api.invalid_parameter</code></td><td>Confira parâmetros e formatos na <a href="/developers/reference/">referência</a>. Com cursor vencido ou filtros alterados, recomece a paginação.</td></tr>
              <tr><td>401</td><td><code>api.unauthorized</code></td><td>Confira no servidor se a chave de API está ativa e se há um único cabeçalho <code>Authorization</code> com o prefixo <code>Bearer</code>.</td></tr>
              <tr><td>403</td><td><code>api.scope_denied</code></td><td>Confira o <a href="#escopos">escopo da rota</a>. Para ampliar permissões, emita uma nova chave. A rotação não amplia o acesso.</td></tr>
              <tr><td>403</td><td><code>api.ip_not_allowed</code></td><td>Compare o IP de saída do servidor com a lista permitida na chave.</td></tr>
              <tr><td>404</td><td><code>api.not_found</code></td><td>Confira o identificador no ambiente consultado. Para dados reais use o <code>station_id</code> retornado pela busca autenticada de postos.</td></tr>
              <tr><td>429</td><td><code>api.rate_limited</code></td><td>Reduza a frequência e aguarde os segundos indicados em <code>Retry-After</code> antes de repetir.</td></tr>
              <tr><td>429</td><td><code>api.quota_exceeded</code></td><td>O saldo do ciclo é insuficiente para esta operação. Pause as consultas cobradas e confira Consumo no Console. Respeite <code>Retry-After</code>.</td></tr>
              <tr><td>503</td><td><code>api.source_withdrawn</code></td><td>Interrompa o uso da revisão retirada, inclusive de cópias em cache. Aguarde uma revisão disponível.</td></tr>
              <tr><td>503</td><td><code>api.unavailable</code></td><td>Serviço indisponível. Limite as tentativas e aumente o intervalo entre elas.</td></tr>
            </tbody>
          </table>
        </section>

        <section id="headers">
          <h2>Reference: headers padrão</h2>
          <ul>
            <li><code>RateLimit-Limit</code>, <code>RateLimit-Remaining</code>, <code>RateLimit-Reset</code> (IETF draft).</li>
            <li><code>Retry-After</code> (RFC 9110) em respostas <code>429</code>.</li>
            <li><code>Abastevo-Source-Attribution: Fonte: ANP</code> (nos dados de estrada, a fonte de cada base).</li>
            <li><code>Abastevo-Call-Cost</code>: chamadas da cota que uma resposta <code>200</code> usa.</li>
            <li><code>X-Request-ID</code> (incluir em tickets de suporte).</li>
            <li><code>Deprecation</code> / <code>Sunset</code> (RFC 8594) quando um endpoint entrar em depreciação.</li>
          </ul>
        </section>

        <section id="escopos">
          <h2>Reference: escopos de API Key</h2>
          <table>
            <thead><tr><th>Escopo</th><th>Endpoints liberados</th></tr></thead>
            <tbody>
              <tr><td><code>stations.read</code></td><td><code>/datasets</code>, <code>/stations</code>, <code>/stations/nearby</code>, <code>/stations/changes</code>, <code>/by-cnpj/{cnpj}</code>, <code>/{id}</code></td></tr>
              <tr><td><code>prices.read</code></td><td><code>/datasets</code>, <code>/revisions</code>, <code>/stations/{id}/prices</code>, <code>/benchmarks/*</code></td></tr>
              <tr><td><code>history.read</code></td><td><code>/datasets</code>, <code>/revisions</code>, <code>/stations/{id}/prices/history</code></td></tr>
              <tr><td><code>regional.read</code></td><td><code>/datasets</code>, <code>/revisions</code>, <code>/benchmarks/*</code> (compatível com Abastevo Empresas)</td></tr>
              <tr><td><code>roads.read</code></td><td><code>/tolls</code>, <code>/tolls/{toll_id}</code>, <code>/trips/cost</code>, <code>/freight/quote</code>, <code>/freight/floor</code>, <code>/vehicles/consumption</code>, <code>/energy/tariffs</code></td></tr>
              <tr><td><code>usage.read</code></td><td><code>/usage</code></td></tr>
            </tbody>
          </table>
          <p>O escopo não muda depois da emissão. Para usar <code>roads.read</code> em uma integração antiga, emita outra chave com ele.</p>
        </section>

        ${referenceSections()}

        <section id="metodologia">
          <h2>Explanation: metodologia e mínimo de 5 postos</h2>
          <p>Benchmarks usam média aritmética igualmente ponderada por posto dentro da revisão ANP publicada (<code>abastevo-metrics-v1</code>). Municípios ou UFs com menos de 5 postos precificados retornam <code>INSUFFICIENT_SAMPLE</code> sem média nem ranking. Valores ausentes nunca são substituídos por zero.</p>
        </section>

        <section id="privacidade">
          <h2>Explanation: privacidade em /stations/nearby</h2>
          <p>As coordenadas <code>lat</code> e <code>lon</code> enviadas pelo cliente são usadas somente na consulta PostGIS em trânsito: nunca são gravadas em banco, cache, métricas, logs ou mensagens de erro.</p>
        </section>

        ${explanationSection()}

        <section id="versionamento">
          <h2>Explanation: versionamento e depreciação</h2>
          <p>Mudanças aditivas (novos campos opcionais/endpoints) ocorrem em <code>/v1</code>. Mudanças incompatíveis exigirão <code>/v2</code> com aviso prévio mínimo de 6 meses e headers <code>Deprecation</code>/<code>Sunset</code> (RFC 8594).</p>
        </section>
      </article>
    </div>`,
  }),
);

// 3. Interactive OpenAPI 3.1 Reference (/developers/reference/)
write(
  'reference/index.html',
  layout({
    title: 'Referência API (OpenAPI 3.1)',
    description: 'Explorador interativo self-hosted do contrato OpenAPI 3.1.0 da Abastevo API com snippets em cURL, TypeScript, Python, Go e C#.',
    active: 'reference',
    scripts: ['reference.js'],
    body: `
    <section>
      <h1>Referência OpenAPI 3.1</h1>
      <p class="muted">Veja parâmetros e respostas por rota. Use os exemplos com chave apenas no servidor. Troque UUIDs e CNPJs fictícios pelos identificadores de <code>/v1/data/stations</code> nas consultas de postos fora do sandbox. <a href="/developers/docs/#quickstart">Veja a primeira chamada</a>.</p>
      <div class="toolbar">
        <a class="btn btn-sm" href="/developers/abastevo.postman_collection.json" download>Coleção Postman</a>
        <a class="btn btn-sm" href="/developers/openapi.yaml" download>Baixar openapi.yaml</a>
        <a class="btn btn-sm" href="/developers/openapi.json" download>Baixar openapi.json</a>
        <a class="btn btn-sm" href="/developers/llms.txt">llms.txt</a>
      </div>
      <div class="toolbar">
        <input id="ref-filter" type="text" placeholder="Filtrar endpoints (ex.: nearby, history, cnpj)..." aria-label="Filtrar endpoints" />
        <select id="ref-tag" aria-label="Filtrar por grupo"><option value="">Todos os grupos</option></select>
        <select id="ref-lang" aria-label="Linguagem de exemplo">
          <option value="curl">cURL</option>
          <option value="ts">TypeScript</option>
          <option value="py">Python</option>
          <option value="go">Go</option>
          <option value="cs">C#</option>
        </select>
      </div>
      <p id="ref-status" class="muted">Carregando especificação...</p>
      <div id="ref-list"></div>
    </section>`,
  }),
);

// 4. Playground (/developers/playground/)
write(
  'playground/index.html',
  layout({
    title: 'Playground Sandbox',
    description: 'Teste os formatos de resposta da Abastevo API instantaneamente usando dados sintéticos de sandbox.',
    active: 'playground',
    scripts: ['playground.js', 'examples.js'],
    body: `
    <section>
      <h1>Playground da API</h1>
      <p class="muted">Teste sem conta e sem chave. O sandbox usa dados fictícios e limita as chamadas por IP, sem consumir cota mensal.</p>
      <div class="grid grid-2">
        <div class="card form-grid" id="pg-controls">
          <div>
            <label for="pg-endpoint">O que você quer consultar?</label>
            <select id="pg-endpoint" aria-describedby="pg-hint">
              <option value="stations">Lista de postos</option>
              <option value="prices">Preços de um posto</option>
              <option value="benchmark">Comparativo por estado</option>
            </select>
            <p class="field-help" id="pg-hint">Use um station_id da lista para consultar preços de teste.</p>
          </div>
          <div id="pg-param-wrap" hidden>
            <label id="pg-param-label" for="pg-param">Parâmetro</label>
            <input id="pg-param" type="text" autocomplete="off" spellcheck="false" aria-describedby="pg-error" />
            <p class="field-error" id="pg-error" role="alert"></p>
          </div>
          <div>
            <pre id="pg-command" tabindex="0" aria-label="Comando cURL"><code id="pg-request">curl -q -sS --max-time 10 'https://api.abastevo.com.br/v1/data/sandbox/stations'</code></pre>
            <div class="cta-row">
              <button id="pg-run" type="button" class="btn btn-primary" disabled>Executar chamada</button>
              <span id="pg-copy-wrap"><button type="button" class="btn" data-copy="pg-request" hidden>Copiar cURL</button></span>
            </div>
            <noscript>Ative o JavaScript ou execute o comando acima em um terminal.</noscript>
          </div>
        </div>
        <div class="card">
          <h2>Resposta JSON</h2>
          <p id="pg-meta" role="status" class="muted">Execute a chamada para ver a resposta do sandbox.</p>
          <pre id="pg-result" tabindex="0" aria-label="Resposta do sandbox" hidden><code id="pg-output"></code></pre>
          <div class="notice">
            <h3>No seu servidor</h3>
            <p id="pg-scope">Para buscar postos, use uma chave com stations.read.</p>
            <p>Substitua identificadores de teste pelos da busca autenticada.</p>
          </div>
          <div class="cta-row">
            <a class="btn btn-sm" href="/developers/docs/#quickstart">Integrar no servidor</a>
            <a class="btn btn-sm" href="/developers/docs/#erros">Resolver erros</a>
          </div>
        </div>
      </div>
    </section>`,
  }),
);

// 5. Changelog (/developers/changelog/)
write(
  'changelog/index.html',
  layout({
    title: 'Changelog',
    description: 'Histórico de versões da Abastevo API seguindo Keep a Changelog 1.1.0 e SemVer.',
    active: 'changelog',
    body: `
    <section>
      <h1>Changelog</h1>
      <p class="muted">Formato baseado em <a href="https://keepachangelog.com/pt-BR/1.1.0/">Keep a Changelog 1.1.0</a> e SemVer.</p>
      <div class="card">
        <h2>[1.2.1] — 2026-12-26</h2>
        <h3>Alterado</h3>
        <ul>
          <li>Um posto suspenso ou revogado (<code>status</code>) não aparece mais em <code>/v1/data/stations</code>, <code>/v1/data/stations/nearby</code> e nos rankings. As rotas do próprio posto continuam respondendo.</li>
          <li><code>/v1/data/stations/changes</code> continua com todos os postos, também os suspensos e revogados. Um posto que volta a ser ativo aparece de novo na lista, no lugar do momento em que voltou, e mantém o seu <code>created_at</code>.</li>
        </ul>
        <h3>Corrigido</h3>
        <ul>
          <li><code>/v1/data/freight/quote</code>: entre duas cidades, o retorno vazio agora usa a distância do caminho de volta, e não a da ida. Por isso <code>empty_return</code>, <code>floor</code> e <code>total</code> podem mudar para a mesma pergunta com <code>empty_return=true</code>. Com uma distância digitada nada muda.</li>
        </ul>
      </div>
      <div class="card">
        <h2>[1.2.0] — 2026-12-22</h2>
        <h3>Adicionado</h3>
        <ul>
          <li>Histórico de preços: cada linha traz <code>current</code>. Uma semana corrigida mantém as linhas das revisões anteriores com <code>current: false</code>; use as linhas <code>current: true</code>.</li>
        </ul>
        <h3>Alterado</h3>
        <ul>
          <li><code>/v1/data/stations/{station_id}/prices</code> responde os preços da semana de pesquisa mais nova do posto, entre as últimas 12. Um combustível que a ANP não coletou nessa semana não aparece. Sem filtro de combustível, lista vazia quer dizer que a ANP não pesquisou o posto nas últimas 12 semanas; os preços mais antigos ficam no histórico.</li>
        </ul>
        <h3>Corrigido</h3>
        <ul>
          <li>Paginação de <code>/v1/data/stations/changes</code>, <code>/v1/data/stations/nearby</code> e <code>/v1/data/revisions</code>: seguir <code>next_cursor</code> até o fim entrega cada linha uma única vez. Cursores emitidos antes desta versão respondem <code>400 api.invalid_parameter</code>; recomece a lista sem cursor. Em <code>/nearby</code> o cursor vale só para os mesmos <code>lat</code> e <code>lon</code>.</li>
          <li>Os valores de <code>location_quality</code> que a API já respondia agora constam no contrato: <code>anp-reported</code>, <code>address-point</code> e <code>osm-mapped</code>.</li>
          <li>Nomes de postos seguem a mesma regra de privacidade das páginas públicas.</li>
        </ul>
      </div>
      <div class="card">
        <h2>[1.1.0] — 2026-12-21</h2>
        <h3>Adicionado</h3>
        <ul>
          <li>Pedágios: <code>/v1/data/tolls</code> e <code>/v1/data/tolls/{toll_id}</code>, com preço por categoria, fonte, data e situação.</li>
          <li>Cálculos: <code>/v1/data/trips/cost</code> e <code>/v1/data/freight/quote</code>, com ${CALL_COST.calculation} chamadas da cota por resposta <code>200</code>.</li>
          <li>Tabelas: <code>/v1/data/freight/floor</code>, <code>/v1/data/vehicles/consumption</code> e <code>/v1/data/energy/tariffs</code>.</li>
          <li>Escopo <code>roads.read</code> e header <code>Abastevo-Call-Cost</code>.</li>
          <li>Painel de cálculo de frete no console.</li>
        </ul>
      </div>
      <div class="card">
        <h2>[1.0.0] — 2026-12-20</h2>
        <h3>Adicionado</h3>
        <ul>
          <li>Contrato standalone OpenAPI 3.1.0 (<code>commercial-v1.yaml</code>) com 16 endpoints sob <code>/v1/data/*</code>.</li>
          <li>Autenticação por chave <code>abv_data_</code> com segredo verificador dedicado e suporte a rotação (<code>EMP-DATA-002</code>).</li>
          <li>Escopos granulares: <code>stations.read</code>, <code>prices.read</code>, <code>history.read</code>, <code>regional.read</code> e <code>usage.read</code>.</li>
          <li>Contadores sharded sem row lock global e isenção de cota para <code>304 Not Modified</code>.</li>
          <li>Portal Developer self-hosted com documentação Diátaxis, referência interativa, playground sintético e console de chaves.</li>
        </ul>
      </div>
    </section>`,
  }),
);

// 6. Status (/developers/status/)
write(
  'status/index.html',
  layout({
    title: 'Status e Frescor ANP',
    description: 'Status operacional e informações de cobertura/revisão das fontes oficiais ANP.',
    active: 'status',
    body: `
    <section>
      <h1>Status operacional</h1>
      <div class="grid grid-3">
        <div class="card"><span class="pill pill-ok">Beta v1</span><h3>Meta operacional</h3><p class="muted">99,5% melhor esforço enquanto em infraestrutura compartilhada.</p></div>
        <div class="card"><span class="pill pill-ok">Fonte: ANP</span><h3>Ciclo oficial</h3><p class="muted">Atualização semanal conforme publicação oficial da ANP (<code>S-ESP-01</code> / <code>S-ESP-02</code>).</p></div>
        <div class="card"><span class="pill pill-warn">Pré-GA</span><h3>Dados comunitários</h3><p class="muted">Excluídos do MVP comercial até revisão jurídica de relicenciamento.</p></div>
      </div>
      <div class="notice">
        Para consultar a saúde em tempo real do serviço, utilize <code>GET https://api.abastevo.com.br/health/ready</code>. Clientes autenticados consultam revisões publicadas via <code>GET /v1/data/revisions</code>.
      </div>
    </section>`,
  }),
);

// 7. SLA (/developers/sla/)
write(
  'sla/index.html',
  layout({
    title: 'SLA e Disponibilidade',
    description: 'Compromissos honestos de disponibilidade e janelas de suporte por plano.',
    active: '',
    body: `
    <section>
      <h1>SLA e suporte</h1>
      <p>Na etapa Beta/v1, a Abastevo API opera sobre nó único k3s com backups diários verificados e cópia off-host. Não oferecemos multa contratual de 99,99% nesta etapa; adotamos metas operacionais transparentes:</p>
      <table>
        <thead><tr><th>Plano</th><th>Disponibilidade alvo</th><th>Canal / prazo de resposta</th></tr></thead>
        <tbody>
          <tr><td>Desenvolvedor</td><td>Melhor esforço</td><td>Documentação / issues</td></tr>
          <tr><td>Starter</td><td>99,5% mensal (alvo)</td><td>E-mail em até 48h úteis</td></tr>
          <tr><td>Business</td><td>99,5% mensal (alvo)</td><td>Prioritário em até 24h úteis</td></tr>
          <tr><td>Scale</td><td>99,5% mensal (alvo) → 99,9% após escala dedicada</td><td>Onboarding assistido + canal direto</td></tr>
        </tbody>
      </table>
    </section>`,
  }),
);

// 8. Terms (/developers/terms/)
write(
  'terms/index.html',
  layout({
    title: 'Termos de Uso da API',
    description: 'Termos de Uso versionados da Abastevo API (sincronizados com o hash SHA-256 validado pelo backend).',
    active: '',
    body: `
    <section>
      <h1>Termos de Uso da Abastevo API</h1>
      ${termsArticle(termsText)}
    </section>`,
  }),
);

// 9. Console (/developers/console/) — private, noindex. Before sign-in it is a
// page of the site; after it, one of the portals (docs/product/portal-design-system.md).
const page = (id, label, icon, find) => ({ href: `#${id}`, label, icon, view: id, hidden: true, find, data: { 'data-page': id } });
const CONSOLE_FRAME = `${portalBar({
  brand: '/developers/assets/brand', home: '/developers/console/', menu: 'console-nav', hidden: true,
  session: '<p><strong id="ws-name"></strong><span id="ws-plan-line" hidden>Plano <span id="ws-plan"></span></span></p><button id="btn-logout" type="button" aria-label="Sair da conta">Sair</button>',
})}
${portalNav({
  id: 'console-nav', label: 'Navegação do console',
  groups: [
    { links: [
      page('consumo', 'Consumo', 'chart', 'uso cota limite chamadas gráfico'),
      page('chaves', 'Chaves de API', 'key', 'api key token credencial emitir revogar'),
      page('plano', 'Plano e cobrança', 'card', 'assinatura upgrade pagamento fatura starter business scale'),
      page('frete', 'Frete e pedágio', 'truck', 'antt piso mínimo rota calcular'),
    ] },
    { label: 'Documentação', links: [
      { href: '/developers/docs/', label: 'Documentação', icon: 'book', find: 'guia como usar' },
      { href: '/developers/reference/', label: 'Referência da API', icon: 'list', find: 'endpoints openapi contrato' },
      { href: '/developers/playground/', label: 'Playground', icon: 'play', find: 'testar exemplo' },
      { href: '/developers/status/', label: 'Status', icon: 'pulse', find: 'disponibilidade saúde' },
    ] },
  ],
})}
`;
write(
  'console/index.html',
  layout({
    title: 'Console do Desenvolvedor',
    description: 'Gerencie seu workspace, chaves de API, cotas e assinatura da Abastevo API.',
    active: '',
    noindex: true,
    styles: ['portal.css', 'developers.css'],
    scripts: ['portal.js', 'console-forms.js', 'console.js', 'freight-panel.js'],
    frame: CONSOLE_FRAME,
    body: `
    <section>
      <h1 id="console-title">Console do Desenvolvedor</h1>
      <div id="console-banner" class="notice" role="status" hidden></div>

      <div id="panel-auth" class="grid grid-2">
        <div class="card">
          <h2>Entrar com chave de conta Abastevo</h2>
          <p class="muted">Sua chave de sessão fica apenas em memória nesta aba (nunca em cookies ou localStorage).</p>
          <form id="form-login" class="form-grid" novalidate>
            <div>
              <label for="login-key">Chave da conta (32 caracteres)</label>
              <input id="login-key" type="password" autocomplete="off" required aria-describedby="login-key-error" />
              <p id="login-key-error" class="field-error" hidden></p>
            </div>
            <p id="form-login-error" class="field-error" role="alert"></p>
            <button type="submit" class="btn btn-primary">Entrar</button>
          </form>
        </div>
        <div class="card">
          <h2>Criar nova conta gratuita</h2>
          <form id="form-create-account" class="form-grid" novalidate>
            <div>
              <label for="signup-username">Nome de usuário</label>
              <input id="signup-username" type="text" maxlength="64" required autocomplete="username" autocapitalize="none" spellcheck="false" aria-describedby="signup-username-error signup-username-help" />
              <p id="signup-username-error" class="field-error" hidden></p>
              <p id="signup-username-help" class="field-help">De 3 a 20 letras sem acento e números, sem espaços. Comece com uma letra.</p>
            </div>
            <p id="form-create-account-error" class="field-error" role="alert"></p>
            <button type="submit" class="btn">Criar conta</button>
          </form>
          <div id="created-account-box" class="notice notice-warn" hidden>
            <strong>Guarde sua chave (exibida uma única vez):</strong>
            <input id="created-account-key" type="text" readonly />
          </div>
        </div>
      </div>

      <div id="panel-onboarding" hidden>
        <h2 tabindex="-1" aria-level="1">Criar Workspace Desenvolvedor (1.000/mês grátis)</h2>
        <form id="form-workspace" class="form-grid" novalidate>
          <div>
            <label for="ws-input-name">Nome da empresa / projeto</label>
            <input id="ws-input-name" type="text" maxlength="200" required aria-describedby="ws-input-name-error" />
            <p id="ws-input-name-error" class="field-error" hidden></p>
          </div>
          <div>
            <label for="ws-input-cnpj">CNPJ (opcional no plano Desenvolvedor)</label>
            <input id="ws-input-cnpj" type="text" inputmode="numeric" maxlength="32" placeholder="00.000.000/0000-00" aria-describedby="ws-input-cnpj-error" />
            <p id="ws-input-cnpj-error" class="field-error" hidden></p>
          </div>
          <div>
            <label for="ws-input-usecase">Caso de uso principal</label>
            <select id="ws-input-usecase">
              <option value="fleet">Gestão de frotas</option>
              <option value="mobility">App de mobilidade</option>
              <option value="erp">ERP / integração fiscal</option>
              <option value="logistics">Logística</option>
              <option value="rental">Locadora</option>
              <option value="fintech">Fintech de benefícios</option>
              <option value="other">Outro</option>
            </select>
          </div>
          <div class="terms">
            <div class="terms-head">
              <h3 id="terms-heading">Termos de Uso da API</h3>
              <a href="/developers/terms/" target="_blank" rel="noopener">Abrir em outra aba</a>
            </div>
            <div id="terms-body" class="terms-body" role="region" aria-labelledby="terms-heading" tabindex="0"></div>
            <p class="terms-id">Versão <span id="terms-version-label">-</span> · SHA-256 <span id="terms-sha-label">-</span></p>
          </div>
          <div>
            <label class="check check-accept" for="ws-terms-check"><input id="ws-terms-check" type="checkbox" required aria-describedby="ws-terms-check-error" /> <span>Li e aceito os Termos de Uso da Abastevo API <span class="required">(obrigatório)</span></span></label>
            <p id="ws-terms-check-error" class="field-error" hidden></p>
          </div>
          <p id="form-workspace-error" class="field-error" role="alert"></p>
          <button id="btn-create-ws" type="submit" class="btn btn-primary">Criar workspace gratuito</button>
        </form>
      </div>

      <div id="panel-workspace" hidden>
        <section id="consumo" class="console-page" hidden>
          <h2 tabindex="-1" aria-level="1">Consumo</h2>
          <p class="muted">Quantas consultas o workspace já fez neste ciclo e quanto ainda pode fazer.</p>
          <h3>Consumo no ciclo</h3>
          <p id="usage-summary"><strong>-</strong></p>
          <p id="usage-rate" class="muted">-</p>
          <h3>Chamadas por dia</h3>
          <div id="usage-chart" class="chart-box"></div>
        </section>

        <section id="chaves" class="console-page" hidden>
          <h2 tabindex="-1" aria-level="1">Chaves de API</h2>
          <p class="muted">Use uma chave por sistema e selecione apenas os <a href="/developers/docs/#escopos" target="_blank" rel="noopener noreferrer">escopos necessários (nova aba)</a>. A revogação pode levar até 30 segundos para valer em outras instâncias.</p>
          <h3>Chaves do workspace</h3>
          <div class="table-scroll" tabindex="0"><table>
            <thead><tr><th>Label</th><th>Estado</th><th>Escopos</th><th>Expira em</th><th>Ações</th></tr></thead>
            <tbody id="keys-tbody"></tbody>
          </table></div>
          <h3>Emitir nova API Key</h3>
          <p>Vai fazer a <a href="/developers/docs/#quickstart" target="_blank" rel="noopener noreferrer">primeira consulta de postos (nova aba)</a>? Selecione somente a permissão de busca antes de emitir.</p>
          <div class="toolbar">
            <button type="button" id="key-quickstart" class="btn btn-sm" aria-controls="key-scopes">Usar só stations.read</button>
          </div>
          <div id="issued-key-box" class="notice notice-warn" hidden>
            <strong>Guarde a chave de API agora. Ela aparece uma única vez.</strong>
            <div class="toolbar">
              <input id="issued-key-secret" type="text" readonly />
              <button id="btn-copy-secret" type="button" class="btn btn-sm">Copiar</button>
            </div>
            <p>Use o gerenciador de segredos do servidor. <a href="/developers/docs/#quickstart" target="_blank" rel="noopener noreferrer">Ver exemplos em cURL e Node.js (nova aba)</a>.</p>
          </div>
          <form id="form-issue-key" class="form-grid" novalidate>
            <div>
              <label for="key-label">Identificação (ex.: erp-prod)</label>
              <input id="key-label" type="text" maxlength="200" required aria-describedby="key-label-error" />
              <p id="key-label-error" class="field-error" hidden></p>
            </div>
            <div>
              <span class="muted">Escopos:</span>
              <div id="key-scopes" class="checks" role="group" aria-label="Escopos" aria-describedby="key-scopes-error">
              <label class="check"><input type="checkbox" name="scope" value="stations.read" checked /> stations.read</label>
              <label class="check"><input type="checkbox" name="scope" value="prices.read" checked /> prices.read</label>
              <label class="check"><input type="checkbox" name="scope" value="history.read" checked /> history.read</label>
              <label class="check"><input type="checkbox" name="scope" value="regional.read" checked /> regional.read</label>
              <label class="check"><input type="checkbox" name="scope" value="roads.read" checked /> roads.read</label>
              <label class="check"><input type="checkbox" name="scope" value="usage.read" checked /> usage.read</label>
              </div>
              <p id="key-scopes-error" class="field-error" hidden></p>
            </div>
            <div>
              <label for="key-allowlist">IP / CIDR allowlist (opcional — Business/Scale, separado por vírgula)</label>
              <input id="key-allowlist" type="text" placeholder="203.0.113.10, 198.51.100.0/24" aria-describedby="key-allowlist-error" />
              <p id="key-allowlist-error" class="field-error" hidden></p>
            </div>
            <p id="form-issue-key-error" class="field-error" role="alert"></p>
            <button type="submit" class="btn btn-primary">Emitir chave</button>
          </form>
        </section>

        <section id="plano" class="console-page" hidden>
          <h2 tabindex="-1" aria-level="1">Plano e cobrança</h2>
          <p class="muted">O plano atual, a troca de plano e os dados do workspace.</p>
          <p id="billing-state">-</p>
          <p id="billing-note" class="muted">-</p>
          <div class="toolbar">
            <button type="button" class="btn btn-primary btn-sm" data-upgrade-plan="starter">Starter (R$ 99,90)</button>
            <button type="button" class="btn btn-primary btn-sm" data-upgrade-plan="business">Business (R$ 299,90)</button>
            <button type="button" class="btn btn-primary btn-sm" data-upgrade-plan="scale">Scale (R$ 999,90)</button>
            <button id="btn-portal" type="button" class="btn btn-sm" hidden>Gerenciar assinatura</button>
          </div>
          <h3>Dados do workspace</h3>
          <dl class="console-facts">
            <div><dt>Identificação</dt><dd><code id="ws-id">-</code></dd></div>
            <div><dt>Estado</dt><dd id="ws-state">-</dd></div>
          </dl>
        </section>

        ${freightPanel()}
      </div>
    </section>`,
  }),
);

console.log('Built developer-web to', DIST);
