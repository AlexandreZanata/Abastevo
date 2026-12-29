type Step = {title?:string; instruction:string; expected?:string; recovery?:string; image?:string; focus?:[number,number]};
type Lesson = {key:string; group:string; title:string; mobile?:boolean; steps:Step[]};
const byId = <T extends HTMLElement=HTMLElement>(id:string) => document.getElementById(id) as T;
const index = byId('guide-index'), groups = byId('guide-groups'), article = byId('lesson');
const query = byId<HTMLInputElement>('guide-query'), platform = byId<HTMLSelectElement>('guide-platform');
const notice = byId('guide-status'), retry = byId<HTMLButtonElement>('guide-retry');
const viewer = byId<HTMLDialogElement>('guide-dialog'), frame = viewer.querySelector<HTMLElement>('.guide-scroll')!;
const plain = (s:string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g,'').toLowerCase();
const catalog: Lesson[] = [];
const topics = new Map<string,string>();
const add = <K extends keyof HTMLElementTagNameMap>(parent:HTMLElement,tag:K,text='',css='') => {
  const node = document.createElement(tag);
  node.textContent = text;
  if(css)node.className=css;
  parent.append(node);
  return node;
};
function link(parent: HTMLElement, key:string, label:string, style='') {
  const anchor = add(parent,'a',label,style);
  anchor.href='#'+key;
  return anchor;
}
function list(heading='') {
  groups.replaceChildren();
  const terms=plain(query.value).split(/\s+/).filter(Boolean);
  const matches=catalog.filter(row=>(!platform.value||platform.value===(row.mobile?'app':'web'))&&
    terms.every(term=>topics.get(row.key)!.includes(term)));
  notice.textContent=heading || (matches.length ? matches.length+(matches.length===1?' tutorial encontrado':' tutoriais encontrados') :
    'Nenhum tutorial encontrado. Use uma palavra mais curta ou limpe os filtros.');
  const sections=new Map<string,HTMLElement>();
  for(const row of matches) {
    if(!sections.has(row.group)) {
      const group=add(groups,'section');
      add(group,'h2',row.group);
      sections.set(row.group, add(group,'ul'));
    }
    const a=link(add(sections.get(row.group)!,'li'),row.key,'');
    add(a,'strong',row.title);
    add(a,'span',row.steps.length+' passos');
  }
}
function photo(parent: HTMLElement, step:Step, description:string, mobile:boolean) {
  const box = add(parent,'span','',mobile?'guide-photo guest':'guide-photo');
  const pic = add(box,'img');
  pic.alt=description;
  pic.loading='lazy';
  pic.src=step.image!;
  if(mobile) add(box,'span','','guest-entry').setAttribute('aria-hidden','true');
  return pic;
}
function illustrate(item: HTMLElement, step:Step, mobile:boolean) {
  const desc = mobile ? 'Perfil com Entrar em uma empresa em destaque' : step.title!;
  const figure = add(item,'figure'), open = add(figure,'button');
  open.type='button';
  open.setAttribute('aria-label','Ampliar imagem · '+desc);
  const thumb=photo(open,step,desc,mobile);
  const caption=add(figure,'figcaption','Ampliar imagem');
  thumb.onerror=()=>{open.hidden=true;caption.textContent='Imagem indisponível. Siga a instrução escrita.';};
  open.onclick=()=>{
    byId('picture-label').textContent=desc;
    const image=photo(frame,step,desc,mobile);
    image.loading='eager';
    viewer.showModal();
    frame.scrollTo(0,0);
    const point=step.focus;
    if(point) void image.decode().then(()=>{
      if(viewer.open&&image.isConnected)frame.scrollTo(point[0]-frame.clientWidth/2,point[1]-frame.clientHeight/2);
    }).catch(()=>{ if(image.isConnected)frame.textContent='Imagem indisponível. Siga a instrução escrita.'; });
  };
}
function showLesson(row:Lesson) {
  const at = catalog.indexOf(row);
  add(article,'p',row.group,'eyebrow');
  const title = add(article,'h1',row.title);
  title.id='lesson-title'; title.tabIndex=-1;
  const summary = add(article,'div','','lesson-intro');
  add(summary,'p',row.mobile ?
    'As telas internas do modo empresa são protegidas. Siga as instruções no app. Os acessos dependem do seu vínculo com a empresa.' :
    row.key==='verification' ? 'A conferência é pública. Você não precisa entrar na conta da empresa.' :
    'Confira a empresa aberta antes de começar. Se uma opção faltar, peça ao responsável para revisar suas permissões.','field-help');
  const back=link(summary,'inicio','Todos os tutoriais','button-quiet');
  back.setAttribute('aria-label','Voltar a todos os tutoriais');
  if(row.key==='verification') {
    const verify=add(summary,'a','Verificar PDF','button-primary');
    verify.href='/empresas/verificar/';
  }
  const steps=add(article,'ol','','guide-steps');
  for(const [i,step] of row.steps.entries()) {
    const item=add(steps,'li','','guide-step'+(step.image?' illustrated':''));
    const words=add(item,'div');
    const heading=add(words,'h2');
    add(heading,'span',String(i+1));
    heading.append(step.title || 'Passo '+(i+1));
    add(words,'p',step.instruction);
    if(step.expected) {
      const notes=add(words,'dl');
      add(notes,'dt','O que deve acontecer');add(notes,'dd',step.expected);
      if(step.recovery) {add(notes,'dt','Se algo der errado');add(notes,'dd',step.recovery);}
    }
    if(step.image)illustrate(item,step,!!row.mobile);
  }
  const foot=add(article,'nav','','guide-more');
  foot.setAttribute('aria-label','Navegar entre tutoriais');
  for(const other of [catalog[at-1],catalog[at+1]])if(other) {
    const a=link(foot,other.key,'');
    add(a,'span',other===catalog[at-1]?'Anterior':'Próximo');
    add(a,'strong',other.title);
  }
  document.title=row.title+' · Abastevo Empresas';
  title.focus({preventScroll:true});
}
// The page has the breadcrumb of the site. An open lesson adds one level.
const crumb=document.querySelector('.site-crumb')!, here=crumb.querySelector('strong')!;
const levels=[...crumb.childNodes].slice(0,-1), guide=document.createElement('a');
guide.href='#inicio';guide.textContent='Como usar';
// The skip link also writes to the address. It names no lesson.
const skipped = () => location.hash==='#conteudo';
function route() {
  if(viewer.open)viewer.close();
  const key=skipped()?'':location.hash.slice(1);
  const row=catalog.find(item=>item.key===key);
  index.hidden=!!row;article.hidden=!row;
  article.replaceChildren();
  here.textContent=row?.title ?? 'Como usar';
  crumb.replaceChildren(...levels,...(row?[guide,' / ']:[]),here);
  if(row) showLesson(row);
  else {
    list(!key||key==='inicio'?'':'Tutorial não encontrado. Escolha uma tarefa abaixo.');
    document.title='Como usar o Abastevo Empresas';
    if(key)byId('guide-title').focus({preventScroll:true});
  }
  window.scrollTo(0,0);
}
async function load() {
  retry.hidden=true;
  notice.textContent='Carregando tutoriais…';
  const abort=new AbortController();
  const timer=window.setTimeout(()=>abort.abort(),15000);
  try {
    const response=await fetch(index.dataset.catalog!,{credentials:'omit',redirect:'error',signal:abort.signal});
    if(!response.ok)throw Error();
    const data:Lesson[]=await response.json();
    if(!Array.isArray(data)||!data.length)throw Error();
    for(const row of data) {
      if(!/^[a-z0-9-]+$/.test(row.key)||!Array.isArray(row.steps)||!row.steps.length||row.steps.some(step=>
        step.image&&!/^\/empresas\/assets\/(guide-[a-z0-9-]+\.[a-f0-9]{8}\.jpg|access\.[a-f0-9]{8}\.png)$/.test(step.image)))throw Error();
      topics.set(row.key,plain([row.title,row.group,...row.steps.flatMap(s=>[s.title,s.instruction,s.expected,s.recovery])].join(' ')));
    }
    catalog.push(...data);
    index.querySelector<HTMLElement>('.guide-tools')!.hidden=false;
    route();
  } catch {
    retry.hidden=false;
    notice.textContent='Não foi possível abrir os tutoriais. Confira sua conexão e tente novamente.';
  } finally {clearTimeout(timer);}
}
retry.onclick=()=>void load();
byId('guide-clear').onclick=()=>{query.value=platform.value='';list();query.focus();};
byId('picture-close').onclick=()=>viewer.close();
viewer.onclose=()=>frame.replaceChildren();
query.oninput=platform.onchange=()=>list();
window.addEventListener('hashchange',()=>{if(catalog.length&&!skipped())route();});
void load();
