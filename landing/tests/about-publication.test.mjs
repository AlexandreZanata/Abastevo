import assert from 'node:assert/strict';
import path from 'node:path';
import { test } from 'node:test';
import { loadSite } from '../scripts/content/site.mjs';

const site = loadSite(path.resolve(import.meta.dirname, '..'));

for (const [route, tutorial, community] of [
  ['/sobre/', '/como-usar/', 'comunidade'],
  ['/en/about/', '/en/how-to/', 'community'],
  ['/es/sobre/', '/es/como-usar/', 'comunidad'],
]) {
  test(`${route} describes the Android app independently of Play publication`, () => {
    const page = site.registry.get(route);
    assert.ok(page?.indexable, `${route} should remain indexable`);
    if (route !== '/sobre/') {
      assert.equal(page.sourceRevision, site.registry.get('/sobre/').dateModified);
    }

    // This copy is shared by prelaunch and published builds.
    const app = page.html.match(/<li>.*?<\/li>/gs)?.find((item) => item.includes('Android'));
    assert.ok(app, 'Android app description');
    assert.doesNotMatch(app, /Google Play|em desenvolvimento|in development|en desarrollo/i);
    assert.ok(app.includes('ANP') && app.toLowerCase().includes(community));
    assert.ok(app.includes(`href="${tutorial}"`), 'link to the localized tutorial');
  });
}
