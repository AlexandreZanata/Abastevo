// Forms of the road-cost calculators (docs/product/road-costs.md): the
// distance and toll search of the trip calculator, the freight floor and the
// official consumption picker. src/road-tools.ts enhances them; without
// scripts they stay hidden and the page explains the formula.

import { escapeHtml as esc } from './markdown.mjs';
import { symbol, fuelIcon } from './workshop.mjs';
import { CARGO_TYPES } from './road-data.mjs';

export const FREIGHT_TOOL = 'calculadora-de-frete';

const say = (locale) => (path, vars = {}) => {
  const value = path.split('.').reduce((node, key) => node?.[key], locale.messages.roads.tools);
  if (typeof value !== 'string') throw new Error(`i18n ${locale.code}: missing roads.tools.${path}`);
  return esc(value.replace(/\{(\w+)\}/g, (match, name) => (Object.hasOwn(vars, name) ? String(vars[name]) : match)));
};

const error = (id, name) => `<p class="tool-error" id="${id}-erro" data-error-for="${name}" hidden></p>`;

function combobox(id, name, label, hint) {
  return `<div class="tool-field road-combo" data-road-combo>
                    <label for="${id}">${label}</label>
                    <div class="tool-input has-icon">${symbol(id === 'carro' ? 'car' : 'pin')}<input id="${id}" name="${name}" type="text" role="combobox" aria-autocomplete="list" aria-expanded="false" aria-controls="${id}-lista" aria-describedby="${id}-erro" autocomplete="off" spellcheck="false" placeholder="${hint}"></div>
                    <ul class="road-options" id="${id}-lista" role="listbox" aria-label="${label}" hidden></ul>
                    ${error(id, name)}
                  </div>`;
}

function select(id, name, label, options) {
  return `<div class="tool-field">
                    <label for="${id}">${label}</label>
                    <div class="tool-input${id === 'carro-uso' ? ' has-icon' : ''}">${id === 'carro-uso' ? symbol('route') : ''}<select id="${id}" name="${name}">${options.map(([value, text, selected]) => `<option value="${value}"${selected ? ' selected' : ''}>${text}</option>`).join('')}</select>${symbol('down', 17)}</div>
                  </div>`;
}

function number(id, name, label, { unit = '', money = false, example = '', optional = '' } = {}) {
  return `<div class="tool-field">
                    <label for="${id}">${id === 'frete-diesel' ? fuelIcon('diesel_s10') : ''}${label}</label>
                    <div class="tool-input">${money ? '<span class="tool-affix" aria-hidden="true">R$</span>' : ''}<input id="${id}" name="${name}" type="text" inputmode="decimal" autocomplete="off" spellcheck="false" placeholder="${optional || example}" aria-describedby="${unit ? `${id}-unidade ` : ''}${id}-erro">${unit ? `<span class="tool-affix tool-unit" id="${id}-unidade">${unit}</span>` : ''}</div>
                    ${error(id, name)}
                  </div>`;
}

function checkbox(id, name, label, hint) {
  return `<div class="tool-field tool-check road-check">
                    <input id="${id}" name="${name}" type="checkbox" value="on" aria-describedby="${id}-dica">
                    <div><label for="${id}">${label}</label><p class="tool-hint" id="${id}-dica">${hint}</p></div>
                  </div>`;
}

/** Above the trip form: finds the distance and the tolls between two cities. */
export function tripSearch(locale) {
  const s = say(locale);
  const vehicles = [
    ...['CAR', 'MOTORCYCLE', 'CAR_TRAILER_3_AXLES', 'CAR_TRAILER_4_AXLES'].map((value) => [value, s(`vehicles.${value}`)]),
    ...[2, 3, 4, 5, 6, 7, 8, 9].map((axles) => [`COMMERCIAL_${axles}`, s('vehicles.COMMERCIAL', { axles })]),
  ];
  return `<form class="tool-form road-form" data-road-trip novalidate hidden inert aria-labelledby="busca-pedagios">
                  <h2 id="busca-pedagios" class="road-form-title">${s('trip.title')}</h2>
                  ${combobox('rota-origem', 'origem', s('trip.origin'), s('trip.cityExample'))}
                  ${combobox('rota-destino', 'destino', s('trip.destination'), s('trip.cityExample'))}
                  ${select('rota-veiculo', 'veiculo', s('trip.vehicle'), vehicles)}
                  <button type="submit" class="road-button">${s('trip.submit')}</button>
                  <div class="road-result" data-road-result role="status" aria-live="polite"></div>
                  <p class="road-form-next">${s('trip.manual')}</p>
                </form>
                `;
}

/** Within the optional economy fields: the official consumption of one exact version. */
export function carPicker(locale) {
  const s = say(locale);
  return `<div class="tool-form road-form" data-road-car data-road-combo hidden>
                  ${combobox('carro', 'carro', s('car.label'), s('car.example')).replace(' data-road-combo', '')}
                  ${select('carro-uso', 'uso', s('car.use'), [['city', s('car.city')], ['highway', s('car.highway')], ['mixed', s('car.mixed')]])}
                  <div class="road-share" data-road-share hidden>
                    <label for="carro-cidade">${s('car.share')}</label>
                    <input id="carro-cidade" type="range" min="0" max="100" step="1" value="50">
                    <output for="carro-cidade"></output>
                    <span data-drive-preview aria-hidden="true"></span>
                  </div>
                  <p class="road-result road-message" data-road-result role="status"></p>
                </div>
                `;
}

export function freightForm(locale) {
  const s = say(locale);
  const cargo = CARGO_TYPES.map((code) => [code, esc(locale.messages.roads.cargo[code]), code === 'GENERAL']);
  const axles = [2, 3, 4, 5, 6, 7, 8, 9].map((count) => [String(count), s('freight.axlesOption', { count }), count === 5]);
  return `<form class="tool-form road-freight" data-road-freight novalidate hidden inert>
                  <fieldset class="road-modes">
                    <legend>${s('freight.route')}</legend>
                    <label><input type="radio" name="trajeto" value="cidades" checked> <span>${s('freight.byCities')}</span></label>
                    <label><input type="radio" name="trajeto" value="distancia"> <span>${s('freight.byDistance')}</span></label>
                  </fieldset>
                  <div class="road-mode" data-road-mode="cidades">
                    ${combobox('frete-origem', 'origem', s('trip.origin'), s('trip.cityExample'))}
                    ${combobox('frete-destino', 'destino', s('trip.destination'), s('trip.cityExample'))}
                  </div>
                  <div class="road-mode" data-road-mode="distancia" hidden>
                    ${number('frete-distancia', 'distancia_km', s('freight.distance'), { unit: 'km', example: s('freight.distanceExample') })}
                    ${number('frete-pedagio', 'pedagio_km', s('freight.tollsField'), { money: true, optional: esc(locale.messages.chrome.optional) })}
                  </div>
                  ${select('frete-carga', 'carga', s('freight.cargo'), cargo)}
                  ${select('frete-eixos', 'eixos', s('freight.axles'), axles)}
                  ${checkbox('frete-cavalo', 'so_cavalo', s('freight.tractorOnly'), s('freight.tractorOnlyHint'))}
                  ${checkbox('frete-desempenho', 'alto_desempenho', s('freight.highPerformance'), s('freight.highPerformanceHint'))}
                  ${checkbox('frete-retorno', 'retorno_vazio', s('freight.emptyReturnField'), s('freight.emptyReturnHint'))}
                  ${number('frete-diesel', 'diesel_preco', s('freight.dieselPrice'), { money: true, unit: '/L', optional: esc(locale.messages.chrome.optional) })}
                  ${number('frete-consumo', 'diesel_consumo', s('freight.dieselEconomy'), { unit: 'km/l', optional: esc(locale.messages.chrome.optional) })}
                  <button type="submit" class="road-button">${s('freight.submit')}</button>
                </form>`;
}

/** Strings and published lists the calculators read, as page data. */
export function toolStrings(locale, roads) {
  return {
    decimal: locale.decimal,
    iso: locale.code === 'en',
    dueDays: roads.operators.free_flow_due_days,
    edition: roads.vehicles.edition,
    tools: Object.fromEntries(['trip', 'car', 'freight'].map((key) => [key, locale.messages.roads.tools[key]])),
    data: { vehicles: '/assets/road-vehicles.json', freight: '/assets/road-freight.json' },
  };
}
