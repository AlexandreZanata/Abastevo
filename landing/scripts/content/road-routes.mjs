// Routes of the road-cost pages: the authored ones in content/estradas plus
// one toll page per state and one consumption page per brand in the snapshot.

import { STATES } from './data.mjs';
import { formatDateLong } from './layouts.mjs';

export const ROAD_DATASETS = ['tolls', 'free-flow', 'phones', 'economy', 'energy', 'motor-oil', 'freight'];
export const OPEN_DATA_DIR = 'pedagios/dados';

const STATE_BY_UF = new Map(STATES.map((state) => [state.uf.toUpperCase(), state.name]));
// "Pedágios no Paraná", "Pedágios na Bahia", "Pedágios em Goiás".
const PT_IN_STATE = {
  no: ['AC', 'AP', 'AM', 'CE', 'DF', 'ES', 'MA', 'PA', 'PR', 'PI', 'RJ', 'RN', 'RS', 'TO'],
  na: ['BA', 'PB'],
};

export const stateName = (uf) => STATE_BY_UF.get(uf) || uf;

export function inState(uf, locale) {
  if (locale.prefix === '') {
    const word = Object.keys(PT_IN_STATE).find((key) => PT_IN_STATE[key].includes(uf)) || 'em';
    return `${word} ${stateName(uf)}`;
  }
  return `${locale.code === 'en' ? 'in' : 'en'} ${stateName(uf)}`;
}

const fill = (template, vars) => template.replace(/\{(\w+)\}/g, (match, name) => (Object.hasOwn(vars, name) ? String(vars[name]) : match));

export function addRoadPages({ registry, roads, locales, add, checkText }) {
  const area = (parent, locale, dataset, slug, key, vars) => {
    const copy = locale.messages.roads.pages[dataset];
    const page = Object.fromEntries(['title', 'headline', 'summary', 'description'].map((field) => [field, fill(copy[field], vars)]));
    const route = `${parent.route}${slug}/`;
    checkText(route, 'title', page.title, [25, 65]);
    checkText(route, 'description', page.description, [110, 165]);
    add({
      ...page,
      route,
      kind: 'road-area',
      dataset,
      area: key,
      parent: parent.route,
      lastmod: roads.generatedOn,
      ...(parent.locale ? {
        locale: parent.locale, translationOf: `${parent.translationOf}${slug}/`, chrome: 'locale', stale: parent.stale, sourceDate: parent.sourceDate, indexable: parent.indexable,
      } : {}),
    });
  };
  for (const parent of [...registry.values()].filter((entry) => entry.kind === 'road')) {
    const locale = locales.find((entry) => (parent.locale ? entry.code === parent.locale : entry.prefix === ''));
    if (parent.dataset === 'tolls') {
      const { gathered, gatheredMap } = locale.messages.roads.source;
      for (const { uf, antt, tolls, roads: highways } of roads.states) {
        const origin = fill(antt ? gathered : gatheredMap, { date: formatDateLong(roads.tolls.generated_on, locale) });
        area(parent, locale, 'state', uf.toLowerCase(), uf, { state: stateName(uf), inState: inState(uf, locale), origin, count: tolls.length, roads: highways.filter(({ road }) => road !== null).length });
      }
    }
    // Model names are the same in every language: one page per brand is enough.
    if (parent.dataset === 'economy' && !parent.locale) {
      for (const { name, slug, vehicles } of roads.brands) {
        area(parent, locale, 'brand', slug, slug, { brand: name, count: vehicles.length, edition: roads.vehicles.edition });
      }
    }
  }
}
