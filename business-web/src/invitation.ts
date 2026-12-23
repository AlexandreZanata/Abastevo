// A handed-over invitation link carries its one-time code after "#", so the
// code never reaches a server log. It leaves the address at once and is only
// shown to be pasted in the app, where the person signs in and decides.
const CODE = /^AIN1\.[A-Za-z0-9._-]{16,251}$/;
export function takeInvitation(browser: Window): string {
  const { hash, pathname, search } = browser.location;
  if (!hash.startsWith('#invitation=')) return '';
  browser.history.replaceState({}, '', pathname + search);
  try {
    const code = decodeURIComponent(hash.slice('#invitation='.length));
    return CODE.test(code) ? code : '';
  } catch { return ''; }
}
export function mountInvitation(doc: Document, browser: Window): void {
  const el = <T extends HTMLElement>(id: string) => doc.getElementById('invitation-' + id) as T;
  const card = el('card'), field = el<HTMLInputElement>('code'), status = el('status'), broken = el('broken');
  function show(): void {
    if (!browser.location.hash.startsWith('#invitation=')) return;
    const code = takeInvitation(browser);
    card.hidden = !code; field.value = code; status.textContent = '';
    broken.textContent = code ? '' : 'Este link de convite está incompleto. Peça um novo convite a quem convidou você.';
    if (code) el('title').focus();
  }
  el('copy').onclick = () => {
    const value = field.value;
    const manual = () => { if (!value || field.value !== value) return; field.select(); status.textContent = 'Selecione e copie o código acima.'; };
    if (!browser.navigator.clipboard) { manual(); return; }
    void browser.navigator.clipboard.writeText(value).then(() => { if (value && field.value === value) status.textContent = 'Código copiado.'; }, manual);
  };
  // Opening another link in this tab only changes the fragment.
  browser.addEventListener('hashchange', show);
  show();
}
