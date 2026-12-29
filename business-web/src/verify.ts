import { inspectPage, maxBytes, parseReference, reportInfo, requestProof, type Receipt } from './reportproof.js';

const get = <T extends HTMLElement = HTMLElement>(id:string) => document.getElementById(id) as T;
const form = get<HTMLFormElement>('inspection'), serial = get<HTMLInputElement>('serial'), page = get<HTMLInputElement>('page');
const file = get<HTMLInputElement>('document'), submit = get<HTMLButtonElement>('verify');
const status = get('proof-state'), note = get('proof-note'), result = get('proof-result'), fields = get('proof-fields');
const digests = get<HTMLDetailsElement>('proof-digests'), preview = get<HTMLDetailsElement>('proof-preview');
const canvas = preview.querySelector('canvas')!;
let controller: AbortController | undefined, derived = '';
function announce(title: string, text: string, state = '') {
  result.dataset.state = state; status.textContent = title; note.textContent = text;
}
function invalidate() {
  controller?.abort(); controller = undefined;
  submit.disabled = false;
  fields.replaceChildren(); digests.open = preview.open = false;
  digests.hidden = preview.hidden = true; canvas.width = canvas.height = 0;
  get('proof-image').textContent = get('proof-text').textContent = '';
  announce('Aguardando consulta','O número de série identifica a emissão. Selecione o PDF original para conferir a integridade do arquivo e da página.');
}
function pair(name: string, value: string) {
  const dt = document.createElement('dt'), dd = document.createElement('dd');
  dt.textContent = name; dd.textContent = value; fields.append(dt,dd);
}
// The skip link also writes to the address. It is not a QR Code.
const skipped = () => location.hash === '#conteudo';
function reference() {
  invalidate(); form.reset(); derived = '';
  const ref = parseReference(location.hash);
  if (ref) { serial.value = ref.serial; page.value = String(ref.page); void check(); }
  else if (location.hash && !skipped()) announce('Link incompleto','Leia o QR Code novamente ou informe os 32 caracteres do número de série.','warn');
}
function receipt(r: Receipt) {
  pair('Emissão', new Date(r.issued_at).toLocaleString('pt-BR',{timeZone:'America/Sao_Paulo'})+' · Brasília');
  pair('Número de série', r.serial);
  pair('Página', r.page + ' de ' + r.pages);
  if (!r.text_sha256 || !r.image_sha256) return;
  get('proof-text').textContent = r.text_sha256; get('proof-image').textContent = r.image_sha256;
  digests.hidden = false;
}
function show(rgb: Uint8Array) {
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  canvas.width = 1190; canvas.height = 1684;
  const image = ctx.createImageData(canvas.width,canvas.height);
  for (let i=0, j=0; i<rgb.length; i+=3,j+=4) {
    image.data[j] = rgb[i]; image.data[j+1] = rgb[i+1]; image.data[j+2] = rgb[i+2]; image.data[j+3] = 255;
  }
  ctx.putImageData(image,0,0); preview.hidden = false;
}
async function check() {
  invalidate();
  const operation = new AbortController(), signal = operation.signal;
  controller = operation; submit.disabled = true;
  announce('Verificando…','Aguarde a resposta do registro de emissões.');
  const timeout = window.setTimeout(()=>operation.abort(),30000);
  try {
    const input = file.files?.[0];
    if (input && (input.size > maxBytes || !input.size)) throw new Error('size');
    const bytes = input ? new Uint8Array(await input.arrayBuffer()) : null;
    signal.throwIfAborted();
    if (bytes && !serial.value.trim()) {
      const info = reportInfo(bytes);
      if (!info) throw new Error('format');
      serial.value = derived = info.serial;
    }
    const ref = parseReference('#'+serial.value.trim().toLowerCase()+'/'+page.value);
    if (!ref) throw new Error('input');
    const proof = await requestProof(ref,bytes,signal);
    signal.throwIfAborted();
    let pixels: Uint8Array | undefined;
    const match = bytes && proof.text_sha256 ? await inspectPage(bytes,ref,rgb=>{pixels=rgb;}) : null;
    signal.throwIfAborted();
    receipt(proof);
    if (proof.status === 'REGISTERED') {
      announce('Emissão localizada','O registro existe. Para verificar esta cópia, selecione o PDF completo e pressione Verificar.');
    } else {
      const correct = proof.status === 'VERIFIED';
      const text = match?.text === proof.text_sha256, image = match?.image === proof.image_sha256;
      pair('Arquivo completo',correct ? 'Idêntico ao emitido' : 'Divergente');
      const label = (same: boolean) => !match ? 'Não comparado' : same ? 'Coincide com a referência' : 'Divergente';
      pair('Texto da página',label(text)); pair('Pixels da página',label(image));
      if (!correct) {
        announce('Arquivo diferente','Este PDF não é o arquivo emitido com este número de série. Peça o arquivo original ao emissor. O texto e a imagem da página só são comparados no arquivo original.','warn');
      } else if (match && (!text || !image)) {
        announce('Conferência inconclusiva','As referências da página e do arquivo não são consistentes. Consulte o suporte.','warn');
      } else {
        announce('Arquivo íntegro',match ? 'O arquivo é idêntico ao emitido pelo Abastevo. O texto e cada pixel da página conferida coincidem com a referência.' :
          'O arquivo é idêntico ao emitido pelo Abastevo. A análise separada do texto e da imagem da página não foi possível.','ok');
        if (pixels) show(pixels);
      }
    }
  } catch (error) {
    if (operation !== controller) return;
    const messages: Record<string,string> = {
      input:'Informe o número de série com 32 caracteres de 0 a 9 e de a a f e o número da página.',
      size:'Selecione um PDF de até 16 MB que não esteja vazio.',
      format:'Não foi possível identificar a emissão. Leia o QR Code ou informe o número de série para comparar o arquivo.',
      missing:'Não localizamos esse número de série ou página. Confira o documento ou procure o emissor.',
      limited:'Muitas consultas. Aguarde e tente novamente.',
    };
    announce('Verificação não concluída', messages[error instanceof Error ? error.message : ''] ?? 'Confira sua conexão e tente novamente. O documento ainda não foi verificado.','warn');
  } finally {
    clearTimeout(timeout);
    if (controller === operation) { submit.disabled = false; controller = undefined; status.focus(); }
  }
}
form.onsubmit = e => {e.preventDefault(); void check();};
serial.oninput = () => { derived=''; invalidate(); };
page.oninput = invalidate;
file.onchange = () => { if (derived && serial.value===derived) serial.value = derived = ''; invalidate(); };
get('clear').onclick = () => {
  history.replaceState(null,'',location.pathname);
  reference(); file.focus();
};
window.addEventListener('hashchange',() => { if (!skipped()) reference(); });
window.addEventListener('pagehide',()=>{invalidate(); form.reset(); derived='';});
reference();
