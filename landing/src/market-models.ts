const q = <T extends HTMLElement = HTMLElement>(sel: string, within: ParentNode = document) => within.querySelector<T>(sel)!;
const all = <T extends HTMLElement = HTMLElement>(sel: string, within: ParentNode = document) => Array.from(within.querySelectorAll<T>(sel));
const menu=q<HTMLDetailsElement>('.section-list');
document.addEventListener('click',event=>{ if(!menu.contains(event.target as Node)) menu.open=false; });
document.addEventListener('keydown',event=>{
  if(event.key==='Escape' && menu.open){menu.open=false; q('summary',menu).focus()}
});
function tabs(group: HTMLElement, select: (visible: boolean) => void){
  const buttons=all('button',group);
  for(const button of buttons)button.addEventListener('click',()=>{
    for(const item of buttons)item.setAttribute('aria-pressed',String(item===button));
    select(button===buttons[1]);
  });
  group.hidden=false;
}
function gallery(){
  const link=q<HTMLAnchorElement>('.open-image'), dialog=q<HTMLDialogElement>('.lightbox');
  if(!dialog?.showModal || !link)return;
  link.addEventListener('click',e=>{
    if(e.metaKey||e.ctrlKey||e.shiftKey)return;
    e.preventDefault();
    q<HTMLImageElement>('img',dialog).src=link.href;
    dialog.showModal();
  });
  dialog.addEventListener('click',e=>{
    if(e.target===dialog)dialog.close();
  });
}
function explore(){
  const search=q<HTMLInputElement>('#model-find'),brands=q<HTMLSelectElement>('#model-brand'),more=q('.more-models');
  const cards=all('.vehicle-card');
  const fold=(s:string)=>s.normalize('NFD').replace(/\p{M}/gu,'').toLowerCase().replace(/[^a-z0-9]/g,'');
  let count=16;
  function draw(){
    const terms=search.value.split(/\s+/).map(fold);
    const hits=cards.filter(card=>(!brands.value||card.dataset.brand===brands.value)&&terms.every(term=>fold(card.dataset.filter + ' ' + card.textContent).includes(term)));
    const active=new Set(hits.slice(0,count));
    for(const card of cards)card.hidden=!active.has(card);
    more.hidden=count>=hits.length;
    q('#catalog-counter').textContent=hits.length===0?'Nenhum modelo encontrado':hits.length===1?'1 modelo encontrado':hits.length+' modelos e versões';
    return hits;
  }
  const reset=()=>{count=16;draw()};
  search.addEventListener('input',reset);
  brands.addEventListener('change',reset);
  more.addEventListener('click',()=>{
    const next=count;
    count+=16;
    const hits=draw();
    if(more.matches(':focus-visible'))hits[next].focus();
  });
  q('.catalog-controls').hidden=false;
  draw();
  window.addEventListener('pageshow',draw);
}
function timeline(){
  const box=q('.year-chart');
  if(!box)return;
  const rows=all<HTMLTableRowElement>('.year-table tbody tr').reverse();
  const stamp=document.createElement('div');
  stamp.className='year-readout';
  stamp.setAttribute('role','status');
  const bars=document.createElement('div'),axis=document.createElement('div');
  bars.className='year-bars';
  axis.className='year-axis';
  const known=rows.filter(r=>/^\d{4}$/.test(r.cells[0].textContent!));
  if(!known.length)return;
  const value=(row:HTMLTableRowElement)=>Number(row.cells[1].textContent!.replaceAll('.',''));
  const peak=Math.max(...known.map(value));
  const choose=(button:HTMLButtonElement)=>{
    for(const child of bars.children)child.setAttribute('aria-pressed',String(child===button));
    stamp.textContent=button.getAttribute('aria-label');
  };
  const first=Number(known[0].cells[0].textContent);
  const last=Number(known[known.length - 1].cells[0].textContent);
  const years=last-first+1;
  bars.style.setProperty('--years',String(years));
  const intervals=Math.min(4,years-1);
  for(let i=0;i<=intervals;i++){
    const offset=intervals?Math.round(i*(years-1)/intervals):0;
    const label=document.createElement('span');
    label.textContent=String(first+offset);
    label.style.left=((offset+.5)/years*100)+'%';
    axis.append(label);
  }
  known.forEach(row=>{
    const button=document.createElement('button');
    const [year,total,share]=[...row.cells].map(c=>c.textContent);
    button.setAttribute('aria-label',year+' · '+total+(value(row)===1?' veículo':' veículos')+' · '+share);
    button.style.gridColumn=String(Number(year)-first+1);
    button.style.setProperty('--value',value(row)/peak*100+'%');
    button.append(document.createElement('i'));
    bars.append(button);
    if(value(row)===peak)choose(button);
    else button.setAttribute('aria-pressed','false');
    for(const event of ['focus','click','pointerenter'])button.addEventListener(event,()=>choose(button));
    button.addEventListener('keydown',e=>{
      if(e.key==='ArrowLeft'||e.key==='ArrowRight'){
        e.preventDefault();
        ((e.key==='ArrowLeft'?button.previousElementSibling:button.nextElementSibling) as HTMLElement | null)?.focus();
      }
    });
  });
  box.append(stamp,bars,axis);
  const view=(table:boolean)=>{box.hidden=table;q('.year-table').hidden=!table};
  tabs(q('.year-tabs'),view);
  view(false);
}
function locations(){
  const rows=all<HTMLTableRowElement>('.geo-list.uf tbody tr'),more=q('.geo-more');
  const states=q('.geo-list.uf'),cities=q('.geo-list.city'),graphic=q('.geo-graphic');
  let expanded=false,local=false;
  const draw=()=>{
    more.hidden=local||rows.length<=5;
    more.setAttribute('aria-expanded',String(expanded));
    more.firstChild!.textContent=expanded?'Mostrar menos ':'Ver todos os estados ';
    rows.forEach((row,i)=>row.hidden=!expanded&&i>=5);
    states.hidden=local;
    cities.hidden=!local;
    graphic.hidden=local||!q('svg',graphic);
    q('.distribution').classList.toggle('city-mode',local);
  };
  more.addEventListener('click',()=>{expanded=!expanded;draw();if(!expanded)q('#distribuicao').scrollIntoView()});
  tabs(q('.geo-tabs'),showCities=>{local=showCities;expanded=false;draw()});
  draw();
  async function map(){
    const response=await fetch(new URL('./market-geo-BR.json', import.meta.url),{redirect:'error',credentials:'omit',referrerPolicy:'no-referrer'});
    if(!response.ok)return;
    const mesh=await response.json();
    if(mesh.month!==q('.profile').dataset.month||mesh.uf!=='BR')return;
    const ns='http://www.w3.org/2000/svg',svg=document.createElementNS(ns,'svg');
    svg.setAttribute('viewBox',mesh.box.join(' '));
    svg.setAttribute('role','group');
    svg.setAttribute('aria-label','Frota por estado');
    const maximum=Number(rows[0].dataset.count),parts=new Map<HTMLTableRowElement,SVGPathElement>();
    const paint=(row:HTMLTableRowElement)=>{
      for(const [other,path] of parts){
        path.classList.toggle('active',row===other);
        other.classList.toggle('active',row===other);
      }
      q('.geo-info').textContent=parts.get(row)!.getAttribute('aria-label');
    };
    for(const [uf,d] of Object.entries<string>(mesh.paths)){
      const path=document.createElementNS(ns,'path');
      path.setAttribute('d',d);
      const row=rows.find(el=>el.dataset.uf===uf);
      path.setAttribute('fill','#d2e4d9');
      if(row){
        const amount=Number(row.dataset.count);
        path.setAttribute('fill','hsl(156 54% '+(88-55*Math.sqrt(amount/maximum))+'%)');
        path.setAttribute('aria-label',row.cells[0].lastChild!.textContent+' · '+row.cells[1].textContent+' · '+row.cells[2].textContent);
        path.setAttribute('tabindex','0');
        path.setAttribute('role','button');
        for(const ev of ['focus','pointerenter','click'])path.addEventListener(ev,()=>paint(row));
        path.addEventListener('keydown',e=>{if(['Enter',' '].includes(e.key)){e.preventDefault();paint(row)}});
        row.addEventListener('pointerenter',()=>paint(row));
        row.addEventListener('click',()=>paint(row));
        parts.set(row,path);
      }
      svg.append(path);
    }
    if(parts.size!==rows.length)return;
    q('.geo-svg').append(svg);
    paint(rows[0]);draw();
  }
  map().catch(()=>{graphic.hidden=true});
}
if(q('.model-index'))explore();
if(q('.profile')){gallery();timeline();locations()}

export {};
