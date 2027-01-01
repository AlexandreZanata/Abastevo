// Contract of the public header and breadcrumb (B-BR-SEO-76 and B-BR-SEO-77).
// `check.mjs` runs it on every emitted page, so a page that loses a header
// entry, forgets the current one or draws its own breadcrumb never ships. The
// price portal is held to the same file by header_contract_test.go.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { currentMark } from './content/layouts.mjs';

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
export const HEADER_CONTRACT = path.join(REPO, 'contracts', 'i18n', 'site-header.json');

export function loadHeaderContract(file = HEADER_CONTRACT) {
  const contract = JSON.parse(fs.readFileSync(file, 'utf8'));
  if (contract.version !== 1) throw new Error('Unsupported header contract');
  return contract.locales;
}

const text = (html) => html.replace(/<[^>]+>/g, '').replace(/\s+/g, ' ').trim();

function links(html, className) {
  const nav = html.match(new RegExp(`<nav class="${className}"[^>]*>([\\s\\S]*?)</nav>`))?.[1];
  return nav && [...nav.matchAll(/<a\b([^>]*)>([\s\S]*?)<\/a>/g)].map(([, attributes, body]) => ({
    href: attributes.match(/\bhref="([^"]*)"/)?.[1] ?? '',
    current: attributes.match(/\baria-current="([^"]*)"/)?.[1] ?? '',
    label: text(body.replace(/<small>[\s\S]*?<\/small>/, '')),
    note: text(body.match(/<small>([\s\S]*?)<\/small>/)?.[1] ?? '').replace(/^\(|\)$/g, ''),
  }));
}

/** What is wrong with the header of one page; empty when it is right. */
export function headerErrors(html, route, entries) {
  const header = html.match(/<header class="topbar">[\s\S]*?<\/header>/)?.[0];
  if (!header) return ['has no site header'];
  const errors = [];
  const bar = links(header, 'topnav') ?? [];
  const home = (href) => (href.startsWith('#') ? route + href : href);
  const show = (list) => list.map((entry) => `${entry.label}${entry.note ? ` (${entry.note})` : ''} → ${home(entry.href)}`).join(' | ');
  if (show(bar) !== show(entries)) errors.push(`header must list "${show(entries)}", found "${show(bar)}"`);
  const menu = links(header, 'site-nav') ?? [];
  for (const { label, href } of entries) {
    if (!menu.some((link) => home(link.href) === href)) errors.push(`the header menu lost ${label} (${href})`);
  }
  for (const link of [...bar, ...menu]) {
    const expected = currentMark(link.href, route);
    if (link.current !== expected) errors.push(`header entry ${link.label} has aria-current "${link.current}", expected "${expected}"`);
  }
  return errors;
}

const CRUMB = /^<nav class="site-crumb" aria-label="[^"]+">(?:<a href="[^"]+"(?: hreflang="[^"]+")?>[^<]+<\/a> \/ )+<strong aria-current="page">[^<]+<\/strong><\/nav>$/;

/** What is wrong with the breadcrumb of one page; empty when it is right. */
export function crumbErrors(html) {
  const errors = [];
  const crumbs = [...html.matchAll(/<nav\b[^>]*>[\s\S]*?<\/nav>/g)].map(([nav]) => nav)
    .filter((nav) => /^<nav\b[^>]*crumb/.test(nav) || nav.includes('class="site-crumb"'));
  const other = html.match(/class="[^"]*crumb[^"]*"/g)?.filter((name) => !/^class="(?:site-crumb|wrap crumb-row)"$/.test(name)) ?? [];
  if (other.length > 0) errors.push(`draws its own breadcrumb: ${other[0]}`);
  if (crumbs.length > 1) errors.push('has more than one breadcrumb');
  if (/"@type":\s*"BreadcrumbList"/.test(html) && crumbs.length === 0) errors.push('declares a breadcrumb and does not show it');
  for (const crumb of crumbs) if (!CRUMB.test(crumb)) errors.push(`breadcrumb is not the shared one: ${crumb.replace(/\s+/g, ' ').slice(0, 160)}`);
  return errors;
}

/** Style rules whose selector holds `selector`, normalized, with their media query. */
export function rulesFor(css, selector) {
  const clean = (value) => value.replace(/\s+/g, ' ').trim();
  const found = [];
  const open = [];
  let start = 0;
  const source = css.replace(/\/\*[\s\S]*?\*\//g, '');
  for (const { 0: brace, index } of source.matchAll(/[{};]/g)) {
    const piece = clean(source.slice(start, index));
    if (brace === '{') open.push({ head: piece, from: index + 1 });
    if (brace === '}') {
      const { head, from } = open.pop();
      if (!head.startsWith('@') && head.includes(selector)) {
        found.push([...open.map((outer) => outer.head), head, clean(source.slice(from, index))].join(' | '));
      }
    }
    if (brace !== ';' || open.length === 0 || open.at(-1).head.startsWith('@')) start = index + 1;
  }
  return found.sort();
}
