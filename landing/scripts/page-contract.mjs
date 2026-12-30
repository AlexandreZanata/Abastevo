// The contract that every public page follows (B-BR-SEO-78). The numbers and
// the exceptions live in page-contract.json, which the browser test also reads.
import fs from 'node:fs';
import path from 'node:path';

export function loadPageContract(projectRoot) {
  return JSON.parse(fs.readFileSync(path.join(projectRoot, 'page-contract.json'), 'utf8'));
}

// The shared stylesheet clears the space above what follows this breadcrumb,
// so the breadcrumb must open the page's shell.
const SHARED_OPENING = /<main id="conteudo" class="legal-page">\s*<div class="shell">\s*<nav\b[^>]*crumb[^>]*>/;

/** Problems of one page's opening. */
export function openingErrors(html, route, contract) {
  const errors = [];
  const crumbs = (html.match(/<nav\b[^>]*>[\s\S]*?<\/nav>/g) ?? []).filter((nav) => /aria-current="page"/.test(nav) && /<nav\b[^>]*(?:crumb|Caminho da página)/.test(nav));
  if (contract.withoutBreadcrumb.includes(route)) return errors;
  if (crumbs.length !== 1) errors.push(`has ${crumbs.length} breadcrumbs instead of one`);
  else if (!contract.ownLayout.includes(route) && !SHARED_OPENING.test(html)) errors.push('does not open with the shared breadcrumb, so its distance to the title is not the standard one');
  return errors;
}
