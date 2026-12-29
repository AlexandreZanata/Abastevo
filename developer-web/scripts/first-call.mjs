// UC-API-01. These snippets are text for a partner's server. No API
// credential enters the public developer pages, including the clipboard.
const stationURL = 'https://api.abastevo.com.br/v1/data/stations?state=SP&limit=5';

const bash = `(
  : "\${ABASTEVO_API_KEY:?Defina ABASTEVO_API_KEY no servidor}"
  printf 'Authorization: Bearer %s\\n' "$ABASTEVO_API_KEY" |
    curl -q --max-time 10 -sS -i --header @- \\
      '${stationURL}'
)`;

const node = `const key = process.env.ABASTEVO_API_KEY;
if (!key) throw new Error("Defina ABASTEVO_API_KEY no servidor");

const res = await fetch("${stationURL}", {
  headers: { Authorization: "Bearer " + key },
  redirect: "error",
  signal: AbortSignal.timeout(10_000)
});
if (!res.ok) throw new Error("HTTP " + res.status);

const { items } = await res.json();
console.log(items.length);`;

export function firstCall(escapeText) {
  return `<section id="quickstart">
          <h2>Primeira consulta de postos</h2>
          <p>Comece no <a href="/developers/playground/">Playground sem chave</a>. A resposta traz <code>sandbox: true</code> e dados de teste. Para consultar o cadastro da ANP, siga os passos abaixo.</p>
          <ol>
            <li>Entre no <a href="/developers/console/#chaves" target="_blank" rel="noopener noreferrer">Console (nova aba)</a> com a chave da sua conta Abastevo ou crie uma conta. Se ainda não tiver um workspace, leia os termos e, se concordar, crie o seu quando o cadastro estiver aberto.</li>
            <li>Em <strong>Chaves de API</strong>, escolha <strong>Usar só stations.read</strong>, identifique o sistema e clique em <strong>Emitir chave</strong>. Para esta consulta basta esse <a href="#escopos">escopo</a>.</li>
            <li>Guarde a chave de API, exibida uma única vez, no gerenciador de segredos do servidor. Injete o valor completo em <code>ABASTEVO_API_KEY</code>. O exemplo inclui o prefixo <code>Bearer</code>.</li>
          </ol>
          <div class="notice"><strong>A chave da conta serve para entrar no Console.</strong> Use a chave de API somente no servidor da integração. Mantenha as duas fora de URLs, aplicativos distribuídos, código do navegador, repositórios e logs.</div>
          <h3>Busque até cinco postos de São Paulo</h3>
          <p>Escolha um exemplo. Cada resposta <code>200</code> desta busca consome uma chamada da cota mensal, indicada em <code>Abastevo-Call-Cost</code>.</p>
          <details class="endpoint faq-item" open>
            <summary class="faq-summary"><span>cURL no Bash <span class="muted">· Ver cabeçalhos e JSON</span></span></summary>
            <p>Execute em um terminal privado, com o rastreamento do shell desativado. O cURL lê a autorização pela entrada padrão.</p>
            <pre tabindex="0"><code id="first-curl">${escapeText(bash)}</code></pre>
            <div><button class="btn btn-sm" type="button" data-copy="first-curl" hidden>Copiar cURL</button></div>
          </details>
          <details class="endpoint faq-item">
            <summary class="faq-summary"><span>Node.js <span class="muted">· Contar postos na página</span></span></summary>
            <p>Salve como <code>postos.mjs</code> e execute <code>node postos.mjs</code> no servidor com Node.js 22 ou superior. O programa imprime apenas a quantidade de resultados.</p>
            <pre tabindex="0"><code id="first-node">${escapeText(node)}</code></pre>
            <div><button class="btn btn-sm" type="button" data-copy="first-node" hidden>Copiar Node.js</button></div>
          </details>
          <p class="field-help">Prefere importar as rotas? Baixe a <a href="/developers/abastevo.postman_collection.json" download>Coleção Postman</a>. Importe o arquivo e comece pela pasta Sandbox. Para as demais rotas, defina <code>ABASTEVO_API_KEY</code> só no ambiente local privado. Cada chamada pode consumir sua cota. Mantenha o segredo fora dos arquivos compartilhados.</p>
          <div class="notice">
            <strong>Como conferir a resposta</strong>
            <p>Com <code>200</code>, leia <code>items</code> e guarde o <code>station_id</code> de cada posto. Uma lista vazia indica que a busca não encontrou resultados. Preserve a <a href="#atribuicao">atribuição Fonte: ANP</a>.</p>
            <p>Se <code>next_cursor</code> tiver valor, há <a href="#paginacao">outra página</a>. Se a chamada falhar, consulte <a href="#erros">o que fazer por código HTTP</a>.</p>
          </div>
        </section>`;
}
