import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { root } from '../scripts/build.mjs';
import { guide } from '../scripts/guide.mjs';

test('every panel has steps, outcomes, recovery and a real annotated capture, with no orphan files',()=>{
  const seen = new Map();
  const catalog = guide(root, (name, bytes) => {seen.set(name,bytes); return name;}, true);
  assert.equal(new Set(catalog.map(row => row.key)).size,catalog.length);
  const source=fs.readFileSync(path.join(root,'src/sections.ts'),'utf8').split('const GROUPS:')[1].split('};')[0];
  const menu = [...source.matchAll(/'([a-z]+)'/g)].map(m=>m[1]);
  assert.equal(menu.length,48);
  for (const key of [...menu,'start','setup','verification','trackers','route']) {
    const lesson = catalog.find(l=>l.key===key);
    assert.ok(lesson && lesson.steps.length>=2,key);
    assert.ok(lesson.steps.some(s=>s.image),key);
    for (const step of lesson.steps) {
      for(const field of ['instruction','title','expected','recovery']) assert.ok(step[field]?.trim().length>4,key+' '+field);
    }
  }
  const steps = catalog.filter(l=>!l.mobile).flatMap(l=>l.steps);
  assert.equal(steps.length,255);
  for (const step of steps) {
    assert.match(step.image,/^\/empresas\/assets\/guide-.*\.jpg$/);
    assert.equal(step.focus.length,2);
  }
  const android = catalog.filter(l=>l.mobile);
  assert.equal(android.length,57);
  assert.equal(android.flatMap(l=>l.steps).length,192);
  for (const l of android) assert.ok(l.steps.every(s=>!s.image||s.image.endsWith('access.png')));
  const gallery = new Set(catalog.flatMap(l=>l.steps.flatMap(s=>s.image?[s.image.split('/').pop()]:[])));
  assert.deepEqual(gallery,new Set(seen.keys()));
  assert.equal(gallery.size,253);
  assert.doesNotMatch(JSON.stringify(catalog),/\.kt\b|\/home\/|data:|https?:|[?]key=/);
});

test('lessons about location say at the start that the free pilot does not have it',()=>{
  const lessons = JSON.parse(fs.readFileSync(path.join(root,'guide/lessons.json'),'utf8'));
  const step = (key,at) => lessons.find(l=>l.key===key).steps[at].recovery;
  // The panel closes these functions to a PILOT company.
  for (const [key,at] of [['ops',0],['route',0],['gps',0],['trackers',0],['connections',2],['people',3]]) {
    assert.match(step(key,at),/indisponível no piloto\./,key);
  }
  // The server does not let a pilot read or change the rule, so no lesson may ask it to keep one.
  assert.doesNotMatch(JSON.stringify(lessons.find(l=>l.key==='gps').steps),/durante o piloto/);
});

test('the fueling guide explains both issuance modes and how to resolve a pending day',()=>{
  const catalog=guide(root, (name) => name);
  const statement=catalog.find(l=>l.key==='exports').steps.find(step=>step.image.endsWith('fueling-period.jpg'));
  assert.match(statement.instruction,/Sem filtros.+200/);
  assert.match(statement.expected,/dia de referência/);
  assert.match(statement.recovery,/Dia pendente/);
});

test('every Android company Compose source has a reviewed lesson reference',()=>{
  const dir = 'app/src/main/kotlin/com/anpfuel/app/ui/enterprise';
  const lessons = JSON.parse(fs.readFileSync(path.join(root, 'guide/mobile.json'), 'utf8'));
  const reviewed = new Set(lessons.flatMap(lesson => lesson.sources));
  function inspect(folder) {
    for (const item of fs.readdirSync(path.join(root, '..', folder), {withFileTypes:true})) {
      const name = folder + '/' + item.name;
      if (item.isDirectory()) inspect(name);
      else if (name.endsWith('.kt') && fs.readFileSync(path.join(root, '..', name), 'utf8').includes('@Composable')) {
        assert.ok(reviewed.has(name), 'Review company lessons for ' + name);
      }
    }
  }
  inspect(dir);
});
