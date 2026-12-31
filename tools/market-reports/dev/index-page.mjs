// Local start page of the example package.
import { checkBrand } from '../lib/document.mjs';
import { html, raw } from '../lib/markup.mjs';
import { list, monthName } from '../lib/numbers.mjs';
import { stylesheet } from '../lib/style.mjs';
import { place } from '../lib/wording.mjs';

/**
 * @param {{ folder: string, title: string, subject: ReturnType<typeof import('../report.mjs').createReport>['subject'], files: { name: string, title: string }[] }[]} examples
 * @param {import('../lib/document.mjs').Brand} brand
 */
export function renderIndex(examples, brand) {
  checkBrand(brand);
  const css = stylesheet({ fonts: brand.fonts, header: 'Abastevo Mercado', footer: 'Exemplos de comparação de frotas' });
  return html`<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Exemplos de relatórios do Abastevo Mercado</title>
${raw(`<!-- ${brand.notice} -->`)}
<style>${raw(css)}</style>
</head>
<body>
<header class="band"><div class="wrap"><img class="mark" src="${brand.mark}" alt="" width="28" height="28"><img class="word" src="${brand.word}" alt="Abastevo" width="126" height="15"><span>Mercado</span></div></header>
<main class="wrap">
<h1>Relatórios de comparação</h1>
<p class="intro">Três exemplos com dados reais da edição de ${monthName(examples[0].subject.month)}. Cada pacote tem a prévia, o PDF em A4 e as planilhas.</p>
${examples.map(({ folder, title, subject, files }) => html`<section><h2>${title}</h2>
  <p class="lead">${list(subject.cities.map(place))}</p>
  <nav class="files" aria-label="${title}"><ul>
    <li><a href="${folder}/relatorio.html"><strong>Abrir prévia</strong></a></li>
    <li><a href="${folder}/relatorio.pdf"><strong>Abrir PDF</strong></a></li>
    ${files.map((file) => html`<li><a href="${folder}/planilhas/${file.name}">${file.title} (CSV)</a></li>`)}
    <li><a href="${folder}/manifesto.json">Manifesto</a></li>
  </ul></nav></section>`)}
</main>
</body>
</html>
`.text;
}
