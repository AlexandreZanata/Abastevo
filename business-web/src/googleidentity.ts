// Only the dedicated, opener-free /empresas/google/ page loads this module.
interface GoogleIdentity {
  initialize(options: {client_id: string; nonce: string; auto_select: false; callback: (data: {credential: string}) => void}): void;
  renderButton(element: HTMLElement, options: {type: string; theme: string; size: string}): void;
}
declare const google: {accounts: {id: GoogleIdentity}};
const channelId = location.hash.slice(1);
history.replaceState(null, '', location.pathname);
const container = document.getElementById('google-identity');
const client = container?.dataset.client;
if (container && client && !window.opener && window.top === window && /^[0-9a-f-]{36}$/.test(channelId)) {
  const channel = new BroadcastChannel('company-' + channelId);
  let completed = false;
  function finish(credential?: string): void {
    if (completed) return;
    completed = true;
    channel.postMessage({credential});
    channel.close();
    window.close();
    if (container) container.textContent = 'Volte ao painel de Empresas.';
  }
  window.setTimeout(() => finish(), 120000);
  channel.onmessage = ({data: nonce}) => {
    if (completed || typeof nonce !== 'string' || !/^[a-f0-9]{64}$/.test(nonce)) return;
    channel.onmessage = null;
    const script = document.createElement('script');
    script.src = 'https://accounts.google.com/gsi/client';
    script.onerror = () => finish();
    script.onload = () => {
      if (completed) return;
      try {
        google.accounts.id.initialize({client_id:client, nonce, auto_select:false, callback: data => finish(data.credential)});
        container.replaceChildren();
        google.accounts.id.renderButton(container, {type:'standard', theme:'outline', size:'large'});
      } catch { finish(); }
    };
    document.head.append(script);
  };
  channel.postMessage('ready');
}
