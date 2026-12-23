/**
 * B-BR-UPDATE-01: the short list the Android update notice reads from
 * /app-novidades.json. A bad entry stops the build, because the app would drop
 * it in silence. How to add one: docs/android/update-notice.md.
 */
export const APP_LANGUAGES = ['pt-BR', 'en', 'es', 'fr', 'de', 'ru', 'ja', 'zh-CN'];
export const HIGHLIGHT_ICONS = ['fuel', 'toll', 'weather', 'map', 'charging', 'community', 'savings', 'other'];
const MAX_TEXT = 80;

export function renderAppHighlights(source) {
  const { highlights, ...rest } = JSON.parse(source);
  if (!Array.isArray(highlights) || Object.keys(rest).length) throw new Error('app-highlights: only a "highlights" list is allowed');
  const items = highlights.map((item, index) => {
    const at = `app-highlights[${index}]`;
    if (!item || Object.keys(item).sort().join() !== 'icon,since,text') throw new Error(`${at}: needs since, icon and text`);
    if (!Number.isSafeInteger(item.since) || item.since < 1) throw new Error(`${at}: since is an Android version code`);
    if (!HIGHLIGHT_ICONS.includes(item.icon)) throw new Error(`${at}: unknown icon ${item.icon}`);
    const languages = Object.keys(item.text ?? {});
    if (languages.length !== APP_LANGUAGES.length || !APP_LANGUAGES.every((language) => languages.includes(language))) {
      throw new Error(`${at}: needs exactly ${APP_LANGUAGES.join(', ')}`);
    }
    for (const language of APP_LANGUAGES) {
      const text = item.text[language];
      if (typeof text !== 'string' || text !== text.trim() || !text || text.length > MAX_TEXT) {
        throw new Error(`${at}: ${language} needs 1 to ${MAX_TEXT} characters`);
      }
    }
    return { since: item.since, icon: item.icon, text: item.text };
  });
  return `${JSON.stringify({ highlights: items })}\n`;
}
