import {mapControls} from './mappoints.js';
import {assessLeg,deliveryBoard,type Truck,type Restriction,validSchedule} from './delivery.js';
import {dateTime} from './format.js';
import type {RouteWaypoint, RoutePlanData} from './operations.js';

const local=(date?:string)=>{
  if(!date)return '';
  const d=new Date(date);
  return new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,16);
};
const iso=(input:HTMLInputElement)=>input.value&&Number.isFinite(Date.parse(input.value))?new Date(input.value).toISOString():'';
function geometry(points:RouteWaypoint[]){
  return JSON.stringify(points.map(p=>[p.label,p.lat_e7,p.lon_e7]));
}

// A leg assessment never follows a reordered or moved stop. Rebuilding
// requires an explicit choice, and clears evidence for changed endpoints.
export function deliveryEditor(doc:Document,browser:Window,form:HTMLFormElement,heavy:HTMLInputElement,
    route:()=>RouteWaypoint[],warn:(text:string)=>void) {
  const {make,field,button}=mapControls(doc);
  const box=make(form,'details','','ops-points');
  box.id='ops-deliveries';
  make(box,'summary','Janelas de entrega e restrições por trecho');
  make(box,'p','Use o horário deste dispositivo ('+Intl.DateTimeFormat().resolvedOptions().timeZone+'). Confirme a origem, as paradas e o destino antes de configurar.','field-help');
  const grid=make(box,'div','','field-grid');
  function number(host:HTMLElement,label:string,id:string,max:number,min=1){
    const el=field(host,label,id,'number');el.min=String(min);el.max=String(max);el.step='1';return el;
  }
  function select(host:HTMLElement,title:string,id:string,choices:Record<string,string>){
    const group=make(host,'div'),label=make(group,'label',title),el=make(group,'select');
    el.id=label.htmlFor='ops-'+id;
    for(const [key,text] of Object.entries(choices))make(el,'option',text).value=key;
    return el;
  }
  const height=number(grid,'Altura total (mm)','truck-height',100000);
  const weight=number(grid,'Peso bruto (kg)','truck-weight',10000000);
  const cargo=select(grid,'Tipo de carga','truck-cargo',{'':'Selecione',GENERAL:'Geral',HAZARDOUS:'Perigosa',OVERSIZE:'Excedente'});
  const summary=make(box,'p','','ops-result');summary.setAttribute('role','status');
  const rows=make(box,'div');
  type Row={evidence:HTMLElement;read:(p:RouteWaypoint)=>void;note:HTMLElement;cargo:HTMLSelectElement};
  let inputs:Row[]=[],saved:RouteWaypoint[]=[];
  const showTruck=()=>{grid.hidden=!heavy.checked;for(const input of inputs)input.evidence.hidden=!heavy.checked;};
  heavy.addEventListener('change',()=>{showTruck();if(heavy.checked)box.open=true;});
  cargo.addEventListener('change',()=>{for(const row of inputs)row.cargo.value='';});
  function truck():Truck|undefined {
    if(!heavy.checked||!height.value&&!weight.value&&!cargo.value)return;
    return {height_mm:height.valueAsNumber,gross_kg:weight.valueAsNumber,cargo:cargo.value as Truck['cargo']};
  }
  function read(points:RouteWaypoint[]){
    if(!points.length)return false;
    const t=truck();
    for(const p of points){delete p.truck;delete p.restriction;delete p.delivery;}
    if(t)points[0].truck=t;
    if(inputs.length&&geometry(points)!==geometry(saved)){
      summary.textContent='O roteiro mudou. Atualize os trechos e confira novamente as janelas e restrições.';return false;
    }
    inputs.forEach((row,i)=>row.read(points[i+1]));
    const valid=validSchedule(points);
    const board=valid?deliveryBoard({waypoints:points} as RoutePlanData,[]):null;
    let unknown=0;
    inputs.forEach((row,i)=>{
      const p=points[i+1],v=board?.stops[i+1],state=assessLeg(t,p.restriction);
      if(heavy.checked&&state.startsWith('Sem dados'))unknown++;
      row.note.textContent=[heavy.checked&&state,v?.eta&&'Atendimento previsto '+dateTime(v.eta),v?.late&&'Após a janela'].filter(Boolean).join(' · ');
    });
    summary.textContent=!valid?'Confira as janelas, as referências únicas e os limites de cada trecho. Um limite incompatível impede o envio.':
      heavy.checked?(unknown||!inputs.length? (unknown||points.length-1)+' trecho(s) com dados incompletos. ':'')+
      'Confira o percurso com a transportadora. O navegador do app usa perfil de carro.':'Previsões com base nas janelas e nos tempos informados.';
    return valid;
  }
  function build(points:RouteWaypoint[]){
    saved=points;inputs=[];rows.replaceChildren();
    for(const [i,p] of points.entries()){
      if(!i)continue;
      const leg=make(rows,'fieldset');
      make(leg,'legend',i+' → '+(i+1)+' · '+points[i-1].label+' → '+p.label);
      const line=make(leg,'div','','field-grid'),id='leg-'+i+'-';
      const ref=field(line,'Referência da entrega',id+'ref');ref.maxLength=40;
      const from=field(line,'Início da janela',id+'from','datetime-local');
      const to=field(line,'Fim da janela',id+'to','datetime-local');
      const transit=number(line,'Deslocamento (min)',id+'travel',10080,0);
      const service=number(line,'Atendimento (min)',id+'service',10080,0);
      const d=p.delivery;
      if(d){ref.value=d.reference;from.value=local(d.window_start);to.value=local(d.window_end);
        transit.value=String(d.travel_minutes);service.value=String(d.service_minutes);}
      const evidence=make(leg,'div');
      make(evidence,'p','Informe somente limites verificados para este trecho e esta carga. Deixe as informações desconhecidas em branco.','field-help');
      const info=make(evidence,'div','','field-grid');
      const source=field(info,'Fonte verificada pela empresa',id+'source');source.maxLength=120;
      const day=field(info,'Data da verificação',id+'day','date');day.max=new Date().toISOString().slice(0,10);
      const h=number(info,'Altura máxima (mm)',id+'height',100000);
      const w=number(info,'Peso máximo (kg)',id+'weight',10000000);
      const allowed=select(info,'Circulação desta carga',id+'cargo',{'':'Sem dados',yes:'Permitida pela fonte',no:'Proibida pela fonte'});
      const r=p.restriction;
      if(r){source.value=r.source;day.value=r.verified_day;h.value=r.max_height_mm?String(r.max_height_mm):'';
        w.value=r.max_weight_kg?String(r.max_weight_kg):'';allowed.value=r.cargo_allowed===undefined?'':r.cargo_allowed?'yes':'no';}
      const note=make(leg,'p','','field-help');
      inputs.push({evidence,note,cargo:allowed,read(v){
        if(ref.value||from.value||to.value||transit.value||service.value){
          v.delivery={reference:ref.value.trim(),window_start:iso(from),window_end:iso(to),
            travel_minutes:transit.valueAsNumber,service_minutes:service.valueAsNumber};
        }
        if(heavy.checked&&(source.value||day.value||h.value||w.value||allowed.value)){
          const rule:Restriction={source:source.value.trim(),verified_day:day.value};
          if(h.value)rule.max_height_mm=h.valueAsNumber;
          if(w.value)rule.max_weight_kg=w.valueAsNumber;
          if(allowed.value)rule.cargo_allowed=allowed.value==='yes';
          v.restriction=rule;
        }
      }});
    }
    showTruck();
  }
  function refresh(){
    const points=route();
    if(points.length<2||points.some(p=>!p.label)){summary.textContent='Informe os nomes e coordenadas de todo o roteiro.';return;}
    if(geometry(points)!==geometry(saved)){
      if(inputs.length&&!browser.confirm('Atualizar a sequência e limpar as janelas e limites dos trechos alterados?'))return;
      inputs.forEach((row,i)=>row.read(saved[i+1]));
      for(const [i,p] of points.entries())if(i){
        delete p.delivery;delete p.restriction;
        if(geometry(points.slice(i-1,i+1))===geometry(saved.slice(i-1,i+1))){
          p.delivery=saved[i].delivery;p.restriction=saved[i].restriction;
        }
      }
      build(points);
    }
    read(points);
  }
  const check=button(box,'Atualizar trechos e conferir horários',refresh,'schedule-check');
  rows.before(check,summary);
  box.ontoggle=()=>{if(box.open&&!inputs.length)refresh();};
  function load(points:RouteWaypoint[]){
    const t=points[0]?.truck;
    height.value=t?String(t.height_mm):'';weight.value=t?String(t.gross_kg):'';cargo.value=t?.cargo??'';
    build(points.some(p=>p.delivery||p.restriction||p.truck)?points.map(p=>({...p})):[]);
    box.open=false;summary.textContent='';
    if(inputs.length)read(points.map(p=>({...p})));
  }
  load([]);
  return {load,apply(points:RouteWaypoint[]){
    if(!read(points)){box.open=true;warn(summary.textContent??'');return false;}
    if(heavy.checked&&points.slice(1).some(p=>assessLeg(points[0].truck,p.restriction).startsWith('Sem dados'))&&
        !browser.confirm('Há trechos sem verificação completa para este veículo. Salvar o roteiro com aviso de cobertura incompleta?'))return false;
    return true;
  }};
}
