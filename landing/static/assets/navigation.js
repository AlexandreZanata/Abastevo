// One document, one visit. The static portal and the landing use the same file.
function enhancePublicPage() {
  let path;
  try {
    path = decodeURIComponent(location.pathname).toLowerCase().replace(/^\/(?:en|es)(?=\/)/, '');
  } catch {
    return;
  }
  if (/^\/(?:admin|empresas|conta|account|cuenta|excluir-conta|delete-account|eliminar-cuenta|v1)(?:\/|$)/.test(path)) return;
  const section = path.split('/')[1];
  const page = !section || section === 'index.html' ? 'home' :
    section === 'pauta' ? 'pauta' :
    ['precos', 'fuel-prices', 'precios'].includes(section) ? 'prices' :
    ['guias', 'guides'].includes(section) ? 'guide' : 'other';

  function count(event) {
    if (navigator.globalPrivacyControl ||
      [navigator.doNotTrack, navigator.msDoNotTrack, window.doNotTrack].some(value => value === '1' || value === 'yes')) return;
    if (typeof fetch !== 'function') return;
    void fetch('/v1/usage/web', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ event, page }), keepalive: true, credentials: 'omit',
      referrerPolicy: 'no-referrer', redirect: 'error', cache: 'no-store',
    }).catch(() => {});
  }

  if (document.prerendering) document.addEventListener('prerenderingchange', () => count('visit'), { once: true });
  else count('visit');

  // Keep the current document usable. Never intercept a click, submit or history change.
  const notice = document.createElement('div');
  notice.className = 'ab-page-loading';
  notice.setAttribute('role', 'status');
  notice.setAttribute('aria-live', 'polite');
  document.body.append(notice);
  const lang = document.documentElement.lang.slice(0, 2);
  const message = lang === 'en' ? 'Loading page…' : lang === 'es' ? 'Cargando página…' : 'Carregando página…';
  let timer;
  function clearNotice() {
    clearTimeout(timer);
    notice.textContent = '';
  }
  function pending(url) {
    if (url.origin !== location.origin || !url.pathname.endsWith('/') ||
        (url.pathname === location.pathname && url.search === location.search)) return;
    clearNotice();
    timer = setTimeout(() => {
      notice.textContent = message;
      timer = setTimeout(clearNotice, 10000);
    }, 160);
  }
  function linkActivated(event) {
    if (!event.isTrusted || event.defaultPrevented || !(event.target instanceof Element)) return;
    const link = event.target.closest('a[href]');
    if (!link || link.hasAttribute('download')) return;
    let url;
    try { url = new URL(link.href); } catch { return; }
    if (url.origin === 'https://play.google.com' && url.pathname === '/store/apps/details' &&
        url.searchParams.get('id') === 'com.abastevo') count('play_click');
    if (event.button || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey ||
        (link.target && link.target !== '_self')) return;
    pending(url);
  }
  window.addEventListener('click', linkActivated);
  window.addEventListener('auxclick', event => { if (event.button === 1) linkActivated(event); });
  window.addEventListener('submit', event => {
    const form = event.target;
    if (!event.defaultPrevented && form.method === 'get' && (!form.target || form.target === '_self')) {
      pending(new URL(form.action));
    }
  });
  for (const type of ['pagehide', 'pageshow', 'pointerdown', 'keydown', 'popstate']) {
    window.addEventListener(type, clearNotice);
  }
  document.addEventListener('visibilitychange', clearNotice);

  // Reserve intrinsic image dimensions and remove the tint on success or error.
  for (const image of document.querySelectorAll('main img[width][height]')) {
    if (image.complete) continue;
    image.classList.add('ab-media-loading');
    const ready = () => image.classList.remove('ab-media-loading');
    image.addEventListener('load', ready, { once: true });
    image.addEventListener('error', ready, { once: true });
  }
}

if (typeof window !== 'undefined') enhancePublicPage();
