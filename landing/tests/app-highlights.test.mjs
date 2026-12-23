import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';
import { APP_LANGUAGES, HIGHLIGHT_ICONS, renderAppHighlights } from '../scripts/app-highlights.mjs';

const read = (path) => fs.readFileSync(new URL(path, import.meta.url), 'utf8');
const text = Object.fromEntries(APP_LANGUAGES.map((language) => [language, 'Novidade']));
const render = (item) => renderAppHighlights(JSON.stringify({ highlights: [{ since: 91, icon: 'toll', text, ...item }] }));

test('the published list is valid and the build writes it where the app reads', () => {
  JSON.parse(renderAppHighlights(read('../content/app-highlights.json')));
  const client = read('../../data/src/main/kotlin/com/anpfuel/data/remote/AppReleaseHttpClient.kt');
  assert.match(client, /https:\/\/abastevo\.com\.br\/app-novidades\.json/);
  assert.match(read('../scripts/build.mjs'), /'app-novidades\.json'/);
});

test('icons and languages are the ones the app has', () => {
  const rule = read('../../domain/src/main/kotlin/com/anpfuel/domain/rule/UpdateNoticeRule.kt');
  const icons = rule.match(/enum class UpdateHighlightIcon \{([^}]*)\}/)[1].match(/[A-Z]+/g).map((name) => name.toLowerCase());
  assert.deepEqual([...HIGHLIGHT_ICONS].sort(), icons.sort());
});

test('an entry the app would drop stops the build', () => {
  assert.deepEqual(JSON.parse(render({})).highlights[0].since, 91);
  const { en, ...missing } = text;
  for (const bad of [
    { since: 0 }, { since: '91' }, { since: 1.5 }, { icon: 'rocket' }, { extra: 1 }, { text: missing },
    { text: { ...text, it: 'Novità' } }, { text: { ...text, en: 'x'.repeat(81) } }, { text: { ...text, en: ' ' } }, { text: { ...text, en: '' } },
  ]) assert.throws(() => render(bad), /app-highlights/, JSON.stringify(bad).slice(0, 60));
  assert.throws(() => renderAppHighlights('{"highlights":{}}'), /app-highlights/);
  assert.throws(() => renderAppHighlights('{"highlights":[],"note":1}'), /app-highlights/);
});
