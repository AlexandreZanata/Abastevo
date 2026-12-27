// Keep the browser proof in this page only. The isolated page receives its
// hash, never the account key, account credentials or the company CSRF value.
export interface GoogleProof { credential: string; nonce: string }
export function googleEntry(browser: Window, button: HTMLButtonElement | null,
                            exchange: (proof: GoogleProof) => void, report: (message: string) => void): () => void {
  if (!button || !browser.crypto?.subtle || typeof browser.crypto.randomUUID !== 'function' || typeof BroadcastChannel === 'undefined') return () => {};
  let active: BroadcastChannel | null = null;
  let deadline = 0;
  function cancel(): void {
    browser.clearTimeout(deadline);
    active?.close();
    active = null;
  }
  button.hidden = false;
  button.onclick = () => {
    cancel();
    const nonce = Array.from(browser.crypto.getRandomValues(new Uint8Array(32)), b => b.toString(16).padStart(2, '0')).join('');
    const id = browser.crypto.randomUUID();
    const channel = active = new BroadcastChannel('company-' + id);
    const expires = Date.now() + 120000;
    const fail = () => {
      if (channel !== active) return;
      cancel();
      report('A entrada com Google não foi concluída. Tente novamente ou use a chave.');
    };
    deadline = browser.setTimeout(fail, 120000);
    channel.onmessage = ({data}) => {
      if (channel !== active) return;
      if (Date.now() >= expires) { fail(); return; }
      if (data === 'ready') {
        void browser.crypto.subtle.digest('SHA-256', new TextEncoder().encode(nonce)).then(bytes => {
          if (channel === active) channel.postMessage(Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, '0')).join(''));
        }).catch(fail);
        return;
      }
      if (typeof data?.credential !== 'string' || !/^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(data.credential)
        || data.credential.length > 4096) { fail(); return; }
      cancel();
      exchange({credential:data.credential, nonce});
    };
    browser.open('/empresas/google/#' + id, '_blank', 'noopener,noreferrer');
    report('Conclua a entrada na nova janela. Se ela não abrir, permita pop-ups e tente novamente.');
  };
  return cancel;
}
