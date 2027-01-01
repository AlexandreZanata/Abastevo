import { mountAccount } from './market-account.js';

type City = [string,string,string];
type Opportunity = { id:string; name:string; total:number; count:number; previous:number|null };
type Category = { name:string; count:number; percent:number|null; previous?:number };
type Fleet = { id:string; name:string; uf:string; total:number; annual:{delta:number;percent:number|null}|null;
  history:Record<string,number|null>; types:Category[]; models:{top:Category[]}; brands:{top:Category[]} };
type Sample = { files:Record<string,string>; month:string; cities:Fleet[] };
type Mesh = {uf:string;month:string;box:number[];paths:Record<string,string>;rows:Opportunity[];
  regionTotal:number;routes:Record<string,string> };
type Visuals = {month:string; icons:Record<string,string>; brands:Record<string,string>;
  models:Record<string,{title:string;route:string;image?:string}>};
let visuals:Visuals = { month:'', icons:{}, brands:{}, models:{} };
const ns = 'http://www.w3.org/2000/svg';
const number = Intl.NumberFormat('pt-BR');
const decimal = Intl.NumberFormat('pt-BR',{maximumFractionDigits:2});
const quantity = (n:number|null) => n === null ? '—' : number.format(n);
const percent = (n:number|null) => n === null ? '—' : decimal.format(n)+'%';
const signed = (n:number|null,ratio=false) => (n && n>0?'+':'')+(ratio?percent(n):quantity(n));
const fold = (text:string) => text.normalize('NFD').replace(/\p{M}/gu,'').toLowerCase().replace(/[^a-z0-9]/g,'');
const get = <T extends Element=HTMLElement>(selector:string) => document.querySelector<T>(selector)!;
const html = <K extends keyof HTMLElementTagNameMap>(tag:K,text='') => {
  const el = document.createElement(tag);
  el.textContent=text;
  return el;
};
function button(text:string,action:()=>void):HTMLButtonElement {
  const el=html('button',text);
  el.type='button';
  el.addEventListener('click',action);
  return el;
}
async function asset<T>(file:string):Promise<T> {
  if (!/^\.\/market-[a-zA-Z-]+(?:\.[0-9a-f]{8})?\.json$/.test(file)) throw Error('Arquivo inválido.');
  const response=await fetch(new URL(file,import.meta.url),{redirect:'error',referrerPolicy:'no-referrer',credentials:'omit'});
  if (!response.ok) throw Error('Não foi possível abrir os dados. Recarregue a página.');
  return response.json();
}
function picture(src:string,width=24,height=24) {
  const img=html('img');
  img.src=src; img.width=width; img.height=height; img.alt='';
  img.addEventListener('error',()=>img.remove(),{once:true});
  return img;
}
function trend(el:HTMLElement) {
  if (el.textContent?.startsWith('+')) el.dataset.gain='';
  if (el.textContent?.startsWith('-')) el.dataset.loss='';
}
function labelColumns(table:HTMLTableElement, rows:Fleet[]) {
  for(const tr of table.tBodies[0].rows){
    tr.cells[0].scope='row';
    rows.forEach(({name,uf},i)=>{
      const cell=tr.cells[i+1];
      cell.dataset.place=name+' · '+uf;
      trend(cell);
    });
  }
}
const detail=get('.mp-detail');
const list=get('.mp-list');
const filter=get<HTMLInputElement>('.mp-side input');
const metric=get<HTMLSelectElement>('#metric');
const svg=get<SVGSVGElement>('#regions');
const feedback=get('.mp-feedback');
const scale=get('.mp-scale');
const colors=['#d7f4dd','#90dbac','#46b181','#147854','#054934'];
const delta=(r:Opportunity) => r.previous==null ? null : r.count-r.previous;
const growth=(r:Opportunity) => !r.previous ? null : 100*(r.count-r.previous)/r.previous;
const share=(r:Opportunity) => !r.total ? null : r.count/r.total*100;
function value(r:Opportunity):number|null {
  if(metric.value==='growth') return growth(r);
  if(metric.value==='delta') return delta(r);
  if(metric.value==='share') return share(r);
  return r.count;
}
function display(n:number|null):string {
  if(metric.value==='growth') return signed(n,true);
  if(metric.value==='delta') return signed(n);
  return metric.value==='share'?percent(n):quantity(n);
}

function setupViewport(): (box:number[])=>void {
  let original=[0,0,1,1],zoom=1,cx=0,cy=0;
  const change=(z:number,x=cx,y=cy) => {
    const [left,top,width,height]=original;
    zoom=Math.max(1,Math.min(10,z));
    const w=width/zoom,h=height/zoom;
    cx=Math.max(left+w/2,Math.min(left+width-w/2,x));
    cy=Math.max(top+h/2,Math.min(top+height-h/2,y));
    svg.setAttribute('viewBox',[cx-w/2,cy-h/2,w,h].join(' '));
    svg.classList.toggle('zoomed',zoom>1);
  };
  const buttons=document.querySelectorAll('.mp-zoom button');
  buttons[0].addEventListener('click',()=>{
    const b=svg.querySelector<SVGPathElement>('.picked')?.getBBox();
    if(b && zoom===1) change(2,b.x+b.width/2,b.y+b.height/2);
    else change(zoom*2);
  });
  buttons[1].addEventListener('click',()=>change(zoom/2));
  buttons[2].addEventListener('click',()=>change(1));
  let drag:number[]|undefined;
  svg.addEventListener('pointerdown',e=>{
    if (zoom<=1) return;
    drag=[e.clientX,e.clientY,cx,cy];
    svg.setPointerCapture(e.pointerId);
  });
  svg.addEventListener('pointermove',e=>{
    if (!drag) return;
    const ratio=svg.getScreenCTM()?.a || 1;
    change(zoom,drag[2]-(e.clientX-drag[0])/ratio,drag[3]-(e.clientY-drag[1])/ratio);
  });
  svg.addEventListener('lostpointercapture',()=>{drag=undefined;});
  return box=>{original=box;change(1);};
}
const viewport=setupViewport();
function renderMap(mesh:Mesh,rows:Opportunity[]) {
  const total=rows===mesh.rows;
  const segment=get<HTMLSelectElement>('[name=type]').value;
  const noun=mesh.uf==='BR'?'UF':mesh.uf==='DF'?'Localidade':'Município';
  const label=noun==='UF'?'estado ou DF':noun.toLowerCase();
  filter.placeholder='Buscar '+label;
  get('.rank-head span:nth-child(2)').textContent=noun;
  get('.mp-map-head .count').textContent=mesh.uf==='BR'?'26 estados e DF':rows.length+' '+label+(rows.length>1?'s':'');
  const note=get('.segment-note');
  note.hidden=!(segment && total);
  note.textContent='O mapa ainda mostra a frota total. Para filtrar por tipo, selecione “Analisar região”. Uma consulta inédita usa uma análise do mês.';
  viewport(mesh.box);
  svg.replaceChildren();
  filter.value='';
  const paths=new Map<string,SVGPathElement>();
  const buttons=new Map<string,HTMLButtonElement>();
  let selected='';
  function inspect(r:Opportunity,reveal=false) {
    paths.get(selected)?.classList.remove('picked');
    buttons.get(selected)?.setAttribute('aria-pressed','false');
    selected=r.id;
    const path=paths.get(selected)!;
    path.classList.add('picked');
    svg.append(path);
    const item=buttons.get(selected);
    item?.setAttribute('aria-pressed','true');
    if (reveal && item) list.scrollTop=item.offsetTop-list.clientHeight/2;
    const title=html('div');title.className='detail-title';
    const link=html('a',mesh.uf==='BR'?'Ver UF':'Ver cidade');
    link.href=mesh.routes[r.id];
    link.append(get('.mp-start svg').cloneNode(true));
    link.setAttribute('aria-label','Ver frota de '+r.name);
    title.append(html('strong',r.name),link);
    detail.replaceChildren(title);
    const regional=total && metric.value!=='share';
    const part=regional ? mesh.regionTotal ? 100*r.total/mesh.regionTotal : null : share(r);
    const partTitle=regional ? mesh.uf==='BR'?'Do Brasil':'Da frota ('+mesh.uf+')' : 'Frota local';
    const dl=html('dl');
    for (const [title,text] of [['Veículos',quantity(r.count)],[partTitle,percent(part)],['Em 12 meses',signed(delta(r))],['Variação',signed(growth(r),true)]]) {
      const cell=html('div');
      const dd=html('dd',text);trend(dd);
      cell.append(html('dt',title),dd);dl.append(cell);
    }
    detail.append(dl);
  }
  for(const r of rows) {
    const path=document.createElementNS(ns,'path');
    path.setAttribute('d',mesh.paths[r.id]);
    path.setAttribute('fill-rule','evenodd');
    path.setAttribute('vector-effect','non-scaling-stroke');
    const title=document.createElementNS(ns,'title');
    title.textContent=r.name;path.append(title);
    path.dataset.id=r.id;
    path.addEventListener('pointerdown',()=>{
      if (filter.value && !buttons.has(r.id)) { filter.value=''; filter.dispatchEvent(new Event('input')); }
      inspect(r,true);
    });
    paths.set(r.id,path);svg.append(path);
  }
  function redraw() {
    get('.rank-head span:last-child').textContent=['Veículos','Em 12 meses','Crescimento','Participação'][metric.selectedIndex];
    get('.geo-label').hidden=true;
    const ordered=rows.slice().sort((a,b)=>((value(b)??-Infinity)-(value(a)??-Infinity))||a.name.localeCompare(b.name,'pt-BR'));
    const valid=ordered.map(value).filter((n):n is number=>n!==null).reverse();
    const thresholds=colors.slice(1).map((_,i)=>valid[Math.floor((i+1)*valid.length/5)]);
    scale.replaceChildren(html('span',display(valid[0]??null)));
    for(const [i] of colors.entries()){
      const mark=html('i');
      mark.className='mp-level-'+i;
      scale.append(mark);
    }
    scale.append(html('span',display(valid.at(-1)??null)));
    for(const row of ordered) {
      const n=value(row);
      const level=n===null?-1:thresholds.filter(t=>n>t).length;
      paths.get(row.id)!.setAttribute('fill',colors[level]??'#d9dedd');
    }
    function populate() {
      const query=fold(filter.value);
      const items=document.createDocumentFragment();
      buttons.clear();
      for(const [i,row] of ordered.entries()){
        if(query && !fold(row.name+' '+row.id).includes(query))continue;
        const item=button('',()=>inspect(row));
        item.dataset.id=row.id;
        item.append(html('small',value(row)===null?'—':String(i+1)),html('span',row.name),html('b',display(value(row))));
        item.setAttribute('aria-pressed',String(row.id===selected));
        buttons.set(row.id,item);items.append(item);
      }
      list.replaceChildren(items);
      if (!buttons.size) list.append(html('p','Nenhuma localidade encontrada.'));
      list.scrollTop=0;
    }
    filter.oninput=populate;
    populate();inspect(ordered[0],true);
  }
  metric.onchange=redraw;
  redraw();
}

function comparison(rows:Fleet[]):void {
  const root=get('.mp-comparison');
  root.replaceChildren(html('h2','Perfil das frotas'));
  const scroll=html('div');scroll.className='mp-scroll';scroll.tabIndex=0;
  const table=html('table');
  const head=table.createTHead().insertRow();
  head.append(html('th','Indicador'));
  rows.forEach(r=>head.append(html('th',r.name+' · '+r.uf)));
  const body=table.createTBody();
  const add=(title:string,cells:string[])=>{
    const row=body.insertRow();
    const label=html('th',title);label.scope='row';row.append(label);
    cells.forEach(n=>row.append(html('td',n)));
  };
  add('Veículos registrados',rows.map(r=>quantity(r.total)));
  add('Variação em 12 meses',rows.map(r=>signed(r.annual?.delta??null)));
  add('Crescimento em 12 meses',rows.map(r=>signed(r.annual?.percent??null,true)));
  const history=body.insertRow();history.append(html('th','Evolução em 13 meses'));
  for(const r of rows){
    const chart=document.createElementNS(ns,'svg');
    chart.setAttribute('viewBox','0 0 160 54');
    const points=Object.entries(r.history).sort().map(([,n])=>n);
    const known=points.filter((n):n is number=>n!==null);
    const min=Math.min(...known),range=Math.max(1,Math.max(...known)-min);
    const line=document.createElementNS(ns,'path');
    line.setAttribute('d',points.map((n,i)=>n===null?'':(points[i-1]==null?'M':'L')+(3+154*i/Math.max(1,points.length-1))+','+(50-46*(n-min)/range)).join(''));
    chart.setAttribute('role','img');
    chart.setAttribute('aria-label',known.map(quantity).join(', '));
    const end=document.createElementNS(ns,'circle');
    if (known.length>1 && known.length===points.length) {
      const shade=document.createElementNS(ns,'path');
      shade.setAttribute('d',line.getAttribute('d')+'L157,54H3Z');
      shade.setAttribute('stroke','none');shade.setAttribute('fill','#def7ed');
      chart.append(shade);
      end.setAttribute('cx','157');
      end.setAttribute('cy',String(50-46*(known[known.length-1]-min)/range));
      end.setAttribute('r','2.4');end.setAttribute('fill','#00825a');
    }
    chart.append(line);
    if (end.hasAttribute('cx')) chart.append(end);
    history.insertCell().append(chart);
  }
  for(const field of ['brands','models'] as const) {
    for(let i=0;i<3;i++){
      const tr=body.insertRow();
      tr.append(html('th',(i+1)+(field==='brands'?'ª marca':'º modelo')));
      for (const row of rows) {
        const item=row[field].top[i];
        const cell=tr.insertCell();
        if (!item) { cell.textContent='—'; continue; }
        const box=html('div');box.className='identity';
        const brand=field==='brands' && visuals.brands[item.name.toLowerCase()];
        const model=field==='models' && Object.hasOwn(visuals.models,item.name) ? visuals.models[item.name] : null;
        if (typeof brand==='string' && brand.startsWith('/assets/')) box.append(picture(brand,31,24));
        if (model?.image) box.append(picture(model.image,52,36));
        const label=model ? html('a',model.title) : html('span',item.name);
        if (model && label instanceof HTMLAnchorElement) label.href=model.route;
        label.append(html('small',percent(item.percent)));
        box.append(label);
        cell.append(box);
      }
    }
  }
  labelColumns(table,rows);
  scroll.append(table);root.append(scroll);
  const hint=html('p','Cada gráfico usa a escala da própria cidade. As participações de marcas e modelos usam os totais do RENAVAM.');
  hint.className='mp-note';root.append(hint);
  const controls=html('div');controls.className='mp-controls';
  const by=html('select');by.setAttribute('aria-label','Medida por tipo');
  for(const title of ['Participação local','Quantidade','Variação em 12 meses','Crescimento em %'])by.append(html('option',title));
  controls.append(html('h2','Frota por tipo'),by);
  const area=html('div');area.className='mp-scroll';area.tabIndex=0;
  const types=html('table');types.append(table.tHead!.cloneNode(true));area.append(types);
  root.append(controls,area);
  const typeBody=types.createTBody();
  function breakdown() {
    typeBody.replaceChildren();
    for(const t of rows[0].types){
      const tr=typeBody.insertRow();
      const th=html('th',t.name);
      if (visuals.icons[t.name]) th.prepend(picture(visuals.icons[t.name]));
      tr.append(th);
      for(const r of rows){
        const item=r.types.find(x=>x.name===t.name);
        const diff=item?.previous==null?null:item.count-item.previous;
        const measures=item?[percent(item.percent),quantity(item.count),signed(diff),signed(item.previous && diff!=null?100*diff/item.previous:null,true)]:[];
        tr.append(html('td',measures[by.selectedIndex]??'—'));
      }
    }
    labelColumns(types,rows);
  }
  by.onchange=breakdown;breakdown();
}

async function start():Promise<void>{
  const visualFile=get('.mp-tool').dataset.visuals!.replace('/assets/', './');
  const [sample, catalog]=await Promise.all([
    asset<Sample>('./market-example.json'), asset<Visuals>(visualFile).catch(()=>null),
  ]);
  if(catalog?.month===sample.month) visuals=catalog;
  const mapForm=get<HTMLFormElement>('#mapa form');
  const compareForm=get<HTMLFormElement>('#comparacao form');
  const search=get<HTMLInputElement>('#comparacao input');
  const matches=get('.mp-matches');
  const chips=get('.mp-chips');
  const scope=get('[data-scope]');
  const tabs=[...document.querySelectorAll<HTMLButtonElement>('.mp-tabs button')];
  const region=get<HTMLSelectElement>('#mapa [name=uf]');
  const category=get<HTMLSelectElement>('#mapa [name=type]');
  const submitMap=get<HTMLButtonElement>('#mapa [type=submit]');
  const heading=get('[data-title]');
  const grid=get('.mp-grid');
  const titles=['','Exemplo gratuito · Três cidades de MT'];
  let cities:City[]|undefined,selected:City[]=[];
  let mapToken=0,comparisonToken=0,signedIn=false,tab=0;
  const meshes=new Map<string,Promise<Mesh>>();
  function matchesRegion(mesh:Mesh,rows:Opportunity[]) {
    return rows.length>0 && rows.length===Object.keys(mesh.paths).length &&
      new Set(rows.map(r=>r.id)).size===rows.length && rows.every(r=>Object.hasOwn(mesh.paths,r.id));
  }
  function geometry(key:string) {
    const existing=meshes.get(key);
    if(existing)return existing;
    const pending=asset<Mesh>(sample.files[key]).then(mesh=>{
      if(mesh.uf!==key||mesh.month!==sample.month||mesh.box.length!==4||!mesh.box.every(Number.isSafeInteger)||
        !mesh.paths||!matchesRegion(mesh,mesh.rows))throw Error('Mapa indisponível.');
      return mesh;
    }).catch(error=>{meshes.delete(key);throw error;});
    meshes.set(key,pending);
    return pending;
  }
  function mapTitle(title:string,caption:string) {
    heading.textContent=title;
    svg.setAttribute('aria-label',title+'. Os mesmos dados estão na lista.');
    titles[0]=caption;
    if(tab===0)scope.textContent=caption;
  }
  async function showRegion() {
    const current=++mapToken;
    const uf=region.value, name=region.selectedOptions[0].text;
    const area=region.selectedOptions[0].dataset.area;
    const segment=category.value;
    submitMap.disabled=true;
    submitMap.textContent=segment?'Analisar região':'Ver ranking';
    grid.setAttribute('aria-busy','true');
    grid.hidden=true;
    get('.mp-map-head .count').textContent='';
    get('.geo-label').hidden=get('.segment-note').hidden=true;
    const group=category.parentElement!;
    group.querySelector('img')?.remove();
    const icon=visuals.icons[segment];
    group.querySelector('svg')?.toggleAttribute('hidden',!!icon);
    if(icon)group.prepend(picture(icon));
    filter.oninput=metric.onchange=null;
    metric.disabled=true;
    filter.value='';
    for(const node of [svg,list,scale,detail])node.replaceChildren();
    mapTitle('Carregando mapa…','Carregando · '+name);
    if(tab===0)feedback.textContent='';
    try{
      const mesh=await geometry(uf);
      if(current!==mapToken)return;
      renderMap(mesh,mesh.rows);
      mapTitle('Frota '+area,(segment?'Frota total · ':'Mapa gratuito · ')+name);
      grid.hidden=false;
      metric.disabled=false;
    }catch{
      if(current!==mapToken)return;
      mapTitle('Não foi possível abrir o mapa '+area,'Mapa indisponível · '+name);
      submitMap.textContent='Tentar novamente';
    }finally{
      if(current===mapToken){
        grid.removeAttribute('aria-busy');
        submitMap.disabled=false;
      }
    }
  }
  const sampleIds=sample.cities.map(city=>city.id);
  let displayed=sampleIds;
  function selectionNote(){
    const note=get('.compare-note');
    const same=selected.length===displayed.length && selected.every(([id],i)=>id===displayed[i]);
    note.textContent=selected.length<2?'Selecione ao menos duas cidades para comparar.':
      same?titles[1]+'.':'A seleção mudou. Selecione “Comparar cidades” para atualizar a tabela.';
    search.placeholder=selected.length>=5?'Limite de cinco cidades atingido':'Buscar cidade ou UF';
  }
  function reset() {
    displayed=sampleIds;
    ++comparisonToken;mapForm.reset();metric.selectedIndex=0;
    titles[1]='Exemplo gratuito · Três cidades de MT';
    scope.textContent=titles[tab];
    void showRegion();comparison(sample.cities);
    selected=sample.cities.map(r=>[r.id,r.name,r.uf]);
    search.value='';matches.replaceChildren();feedback.textContent='';refreshChips();
  }
  const account=mountAccount(get('#conta'),active=>{
    signedIn=active;
    if(!active)reset();
  });
  region.onchange=category.onchange=showRegion;
  for (const [i,el] of tabs.entries())el.onclick=()=>{
    tabs.forEach((b,j)=>b.setAttribute('aria-pressed',String(i===j)));
    tab=i;get('#mapa').hidden=tab!==0;get('#comparacao').hidden=tab!==1;
    scope.textContent=titles[tab];feedback.textContent='';
  };
  function refreshChips(){
    chips.replaceChildren();
    for(const [id,name,uf] of selected){
      const chip=button(name+' · '+uf+' ×',()=>{
        selected=selected.filter(row=>row[0]!==id);refreshChips();search.focus();
      });
      chip.setAttribute('aria-label','Remover '+name+' de '+uf);chips.append(chip);
    }
    search.disabled=selected.length>=5;
    selectionNote();
    get<HTMLButtonElement>('#comparacao [type=submit]').disabled=selected.length<2;
  }
  search.oninput=async()=>{
    matches.replaceChildren();
    const query=fold(search.value);
    if(query.length<2)return;
    try{
      cities??=await asset<City[]>('./market-cities.json');
      if(query!==fold(search.value))return;
      const found=cities.filter(([id,name,uf])=>!selected.some(c=>c[0]===id)&&fold(name+uf).includes(query))
        .sort((a,b)=>fold(a[1]).indexOf(query)-fold(b[1]).indexOf(query)||a[1].localeCompare(b[1],'pt-BR'));
      if(!found.length)matches.append(html('p','Nenhuma cidade encontrada.'));
      for(const city of found.slice(0,8))matches.append(button(city[1]+' · '+city[2],()=>{
        if (selected.length>=5||selected.some(c=>c[0]===city[0]))return;
        selected.push(city);search.value='';matches.replaceChildren();refreshChips();search.focus();
      }));
    }catch{matches.textContent='Falha ao carregar cidades. Tente novamente.';}
  };
  for(const [i,form] of [mapForm,compareForm].entries()){
    form.onsubmit=async event=>{
      event.preventDefault();
      const data=new FormData(form);
      const uf=String(data.get('uf')),segment=String(data.get('type'));
      const ids=selected.map(c=>c[0]);
      if(i===0 && grid.hidden){await showRegion();return;}
      if(i===0 && !segment){
        filter.focus({preventScroll:true});
        get(matchMedia('(max-width:800px)').matches?'.mp-side':'.mp-map-head').scrollIntoView({block:'start'});
        feedback.textContent='Ranking da frota total. Nenhuma análise usada.';
        return;
      }
      const demo=i===1&&ids.length===sample.cities.length&&sample.cities.every(r=>ids.includes(r.id));
      if(!demo&&!signedIn){account.signIn();return;}
      const current=i===0?++mapToken:++comparisonToken;
      const valid=()=>current===(i===0?mapToken:comparisonToken);
      feedback.textContent='Preparando consulta…';
      const submit=form.querySelector<HTMLButtonElement>('[type=submit]')!;
      submit.disabled=true;
      try{
        if(i===0){
          const mesh=await geometry(uf);
          if(!valid())return;
          const result=await account.analyze<Opportunity>('opportunities',{uf,type:segment});
          if(!valid())return;
          if(!matchesRegion(mesh,result.rows)||result.month!==sample.month)throw Error('A edição mudou. Atualize a página para abrir o mapa.');
          const title=segment+' · '+region.selectedOptions[0].text;
          mapTitle(title,'Sua análise · '+title);
          renderMap(mesh,result.rows);
        }else{
          if(ids.length<2||ids.length>5)throw Error('Selecione de duas a cinco cidades.');
          const result=demo?{month:sample.month,rows:sample.cities}:await account.analyze<Fleet>('compare',{cities:ids});
          if(!valid())return;
          if(result.month!==sample.month||result.rows.length!==ids.length||!ids.every(id=>result.rows.some(r=>r.id===id)))throw Error('Recarregue a página para obter a edição mais recente.');
          comparison(ids.map(id=>result.rows.find(r=>r.id===id)!));
          titles[1]=demo?'Exemplo gratuito · Três cidades de MT':'Sua análise · '+ids.length+' cidades';
          displayed=ids;selectionNote();
          if(tab===1)get('.mp-comparison').scrollIntoView({block:'start'});
        }
        if(tab===i){scope.textContent=titles[tab];feedback.textContent=demo?'Exemplo aberto. Nenhuma análise usada.':'Consulta concluída.';}
      }catch(error){if(valid()&&tab===i)feedback.textContent=error instanceof Error?error.message:'Consulta indisponível.';}
      finally{if(valid())submit.disabled=i===1&&selected.length<2;}
    };
  }
  for(const tag of document.querySelectorAll<HTMLElement>('[data-example]')){
    tag.addEventListener('click',async e=>{
      if(e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)return;
      e.preventDefault();
      tabs[0].click();
      region.value='MT';category.value='';metric.value='growth';
      const token=mapToken+1;
      await showRegion();
      if(token!==mapToken || tab!==0)return;
      const row=list.querySelector<HTMLButtonElement>('[data-id="'+tag.dataset.example+'"]');
      if(row) {row.click();row.focus({preventScroll:true});list.scrollTop=Math.max(0,row.offsetTop-110);}
      get('.mp-map-head').scrollIntoView({block:'start'});
    });
  }
  const close=()=>{ matches.replaceChildren(); search.value=''; };
  get('.town-field').addEventListener('keydown',e=>{
    if(e.key==='Escape'){close();search.focus();}
    if(e.key==='Enter' && e.target===search && search.value){
      e.preventDefault(); matches.querySelector('button')?.click();
    }
    if((e.key==='ArrowDown'||e.key==='ArrowUp') && matches.querySelector('button')){
      e.preventDefault();
      const items=[search,...matches.querySelectorAll('button')];
      const index=items.findIndex(item=>item===document.activeElement);
      items[(index+(e.key==='ArrowDown'?1:-1)+items.length)%items.length].focus();
    }
  });
  document.addEventListener('click',e=>{
    if(e.target instanceof Element && !e.target.closest('.town-field') && search.value)close();
  });
  svg.addEventListener('pointerover',e=>{
    if(e.pointerType==='touch'||!(e.target instanceof SVGPathElement))return;
    const tip=get('.geo-label');tip.textContent=e.target.querySelector('title')!.textContent;tip.hidden=false;
  });
  svg.addEventListener('pointerout',()=>get('.geo-label').hidden=true);
  reset();
  get('.mp-tool').hidden=false;
  if(location.hash==='#comparacao')tabs[1].click();
  if(['#comparacao','#mapa'].includes(location.hash))requestAnimationFrame(()=>get('.tabs-line').scrollIntoView());
  get<HTMLAnchorElement>('.mp-start a').onclick=e=>{if(!signedIn){e.preventDefault();account.signIn();}};
  if(location.hash==='#conta')get('#conta').scrollIntoView();
}
start().catch(()=>{
  get('.mp-tool').hidden=false;
  get('.mp-tool').replaceChildren(html('p','Não foi possível abrir as análises. Recarregue a página ou consulte a frota pública abaixo.'));
});
