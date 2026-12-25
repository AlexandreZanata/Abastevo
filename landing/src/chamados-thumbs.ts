/* The small pictures of the attachments: asked for only while on screen or
 * about to be, two at a time, and kept by file id, because the address changes
 * on every read.
 */
export const AT_ONCE = 2;
/** A failed one gets one more chance, with the address of a later read. */
const TRIES = 2;

interface Entry<T> { url: string; tried: string; tries: number; loading: boolean; picture?: T }

export function thumbnails<T>(load: (url: string) => Promise<T>, draw: (id: string, picture: T) => void) {
  const entries = new Map<string, Entry<T>>();
  const onScreen = new Set<string>();
  const queue = new Set<string>();
  let active = 0;

  const needed = (entry?: Entry<T>): entry is Entry<T> => !!entry && !entry.picture && !entry.loading &&
    !!entry.url && entry.url !== entry.tried && entry.tries < TRIES;

  function pump(): void {
    for (const id of queue) {
      if (active >= AT_ONCE) return;
      queue.delete(id);
      const entry = entries.get(id);
      if (!needed(entry)) continue;
      entry.loading = true;
      entry.tried = entry.url;
      entry.tries++;
      active++;
      void load(entry.url).then((picture) => {
        // Nothing arrives in a page that was emptied meanwhile.
        if (entries.get(id) !== entry) return;
        entry.picture = picture;
        draw(id, picture);
      }, () => { /* The neutral tile stays. */ }).finally(() => {
        entry.loading = false;
        active--;
        pump();
      });
    }
  }

  function want(id: string): void {
    if (!onScreen.has(id) || !needed(entries.get(id))) return;
    queue.add(id);
    pump();
  }

  return {
    /** The address of the latest read of a file. */
    offer(id: string, url: string): void {
      const entry = entries.get(id);
      if (!entry) entries.set(id, { url, tried: '', tries: 0, loading: false });
      else if (url) entry.url = url;
      want(id);
    },
    seen(id: string, visible: boolean): void {
      if (visible) {
        onScreen.add(id);
        want(id);
      } else {
        onScreen.delete(id);
        queue.delete(id);
      }
    },
    picture: (id: string) => entries.get(id)?.picture,
    clear(): void {
      entries.clear();
      onScreen.clear();
      queue.clear();
    },
  };
}
