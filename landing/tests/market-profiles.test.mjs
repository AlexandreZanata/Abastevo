import test from 'node:test';
import assert from 'node:assert/strict';
import { profileIndex, resolveArt } from '../scripts/content/market-profiles.mjs';

test('exact model identity and same-edition source are required before adding pages', () => {
  const source = { month: '2026-10', sha256: '1'.repeat(64), assigned: 15 };
  const places = { BR: { modelTotal: 15 }, AC: { name: 'Acre', uf: 'AC' }, '1200401': { name: 'Rio Branco', uf:'AC' } };
  const stats = { states:{AC:15}, cities:[['1200401',15]], years:{2024:14,'?':1}, rank:1, total:15, brand:'Volkswagen' };
  const data = { version:1, source:source.sha256, month:source.month, profiles:{'VW/GOL 1.0':stats} };
  const result = profileIndex(data, source, places, new Map());
  assert.equal(result.get('VW/GOL 1.0').route, '/mercado/modelos/volkswagen-gol-1-0/');
  assert.equal(result.has('VW/GOL 1.6'), false);
  assert.equal(profileIndex(data, {...source,month:'2026-11'}, places, new Map()).size, 0);
  assert.equal(profileIndex(data, {...source,sha256:'2'.repeat(64)}, places, new Map()).size, 0);
  stats.years['?']++;
  assert.throws(() => profileIndex(data, source, places, new Map()), /total/);
});

test('a missing or mismatched visual cannot substitute another model', () => {
  assert.equal(resolveArt('VW/GOL 1.0', new Map()), null);
  const art = new Map([['VW/GOL 1.6',{ id:'ren-000000000000000000000000' }]]);
  assert.equal(resolveArt('VW/GOL 1.0', art), null);
  assert.throws(() => resolveArt('VW/GOL 1.6', art), /identity/);
});

import { vehicleIcons } from '../scripts/content/market.mjs';
import { readFileSync } from 'node:fs';

test('fleet types have a complete decorative 24px icon set independent of row order', () => {
  assert.equal(vehicleIcons.size, 21);
  assert.equal(new Set(vehicleIcons.values()).size, 21);
  for (const [label,file] of [['Caminhonete','pickup'],['Quadriciclo','atv'],['Automóvel','car'],['Bonde','tram'],['Camioneta','wagon']]) {
    assert.equal(vehicleIcons.get(label), file);
  }
  for (const file of vehicleIcons.values()) {
    const svg = readFileSync(new URL(`../static/assets/fleet-${file}.svg`, import.meta.url), 'utf8');
    assert.match(svg, /viewBox="0 0 48 48"/);
    assert.match(svg, /width="24"/);
    assert.match(svg, /height="24"/);
    assert.doesNotMatch(svg, /<(?:script|foreignObject|image)\b|on\w+=|href="(?!#)/i);
  }
});

import { orderCities } from '../scripts/content/market-region.mjs';

test('municipal fleet positions preserve equal ranks, IBGE identity and source order', () => {
  const group = [{id:'01', total:42}, {id:'02', total:47}, {id:'03', total:47}];
  const market = {children:new Map([['MT',group]]), routes:{'01':'/a/', '02':'/b/', '03':'/c/'}};
  const pins = {'01':[1,2],'02':[3,4],'03':[5,6]};
  const cities = orderCities(market,'MT',pins);
  assert.deepEqual(cities.map(c => [c.id,c.rank]), [['02',1],['03',1],['01',3]]);
  assert.equal(group[0].id, '01');
  assert.equal(cities[1].route, '/c/');
  assert.deepEqual(cities[1].pin, [5,6]);
  assert.equal(cities[1].change, null);
  assert.throws(() => orderCities(market,'MT',{}), /Incomplete/);
  assert.throws(() => orderCities(market,'MT',{...pins,'02':null}), /Invalid/);
});
