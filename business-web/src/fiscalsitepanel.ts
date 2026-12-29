import type { Fiscal } from './fiscal.js';
import { RANGES, type Sites } from './fiscalsites.js';
import type { controls } from './privatepanel.js';

const labels = (sites: Sites, active = false) => Object.fromEntries(sites.items.filter(i => i.active || !active).map(i => [i.id,i.label]));

// The establishment that the whole panel works in. Nothing appears while the
// company has only one, because the server then asks for none.
export function mountFiscalSites(ui: ReturnType<typeof controls>, host: HTMLElement, browser: Window, c: Fiscal) {
  const {make, area, form, button, select, options} = ui;
  host.hidden = true;
  const chooser = area(host);
  const grid = area(chooser, 'field-grid');
  const choice = select(grid, 'site', 'Estabelecimento', {}, false);
  const range = select(grid, 'site-range', 'Relatório mensal e caixa', RANGES, false);
  const note = make(chooser, 'p', 'site-note', '', 'field-help');
  choice.setAttribute('aria-describedby', note.id);
  choice.onchange = () => { void c.siteOpen(choice.value); };
  range.onchange = () => c.siteRange(range.value);

  const setup = form(host, 'site-default');
  make(setup, 'h3', '', 'Estabelecimento padrão');
  const rule = make(setup, 'p', 'site-rule', '', 'field-help');
  const fields = area(setup, 'inline-form');
  const home = select(fields, 'site-home', 'Estabelecimento dos lançamentos antigos', {});
  home.setAttribute('aria-describedby', rule.id);
  button(fields, 'site-save', 'Definir como padrão');
  setup.onsubmit = event => {
    event.preventDefault();
    void c.siteDefault(home.value, browser.crypto.randomUUID(), site => browser.confirm([c.state.authority?.organization.name,
      site.label, 'Definir como estabelecimento padrão?', 'Os lançamentos já feitos no Fiscal passam a ser deste estabelecimento. Não é possível trocar depois.'].join('\n')));
  };

  let previous: Sites | null = null;
  return function renderSites(state: Fiscal['state']) {
    const {sites, site} = state;
    const undecided = !!sites?.undecided;
    host.hidden = !sites || !undecided && !state.view;
    chooser.hidden = undecided;
    setup.hidden = !undecided;
    if (previous !== sites) {
      options(choice, sites ? labels(sites) : {});
      options(home, sites ? {'':'Selecione', ...labels(sites,true)} : {});
      previous = sites;
    }
    if (!sites) return;
    choice.value = site;
    range.value = state.range;
    range.parentElement!.hidden = !sites.company;
    fields.hidden = !sites.company;
    const shown = sites.items.find(i => i.id === site);
    note.textContent = shown && !shown.active ? 'Este estabelecimento saiu do cadastro da empresa. Você ainda pode consultar, corrigir e transferir o estoque dele para outro.'
      : 'Estoque, lançamentos, rascunhos e caixa são separados por estabelecimento.';
    rule.textContent = 'A empresa tem mais de um estabelecimento. ' + (sites.company
      ? 'Escolha qual deles fica com os lançamentos já feitos no Fiscal. A escolha é única.'
      : 'O titular ou quem tem o cargo Financeiro de toda a empresa precisa escolher qual deles fica com os lançamentos antigos.');
  };
}
