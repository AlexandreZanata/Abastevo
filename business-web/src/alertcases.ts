import { ApiError, type CompanyTransport } from './api.js';
import { reviewBox } from './dispatchreview.js';
import { dateTime } from './format.js';
import { type Authority, isUuid, record } from './model.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';

export const caseLabels = { OPEN:'A assumir', ASSIGNED:'Em atendimento', ESCALATED:'Escalado', RESOLVED:'Resolvido' };
const kinds = { STALE_TRACKER:'Posição sem atualização', LONG_STOP:'Parada prolongada', GEOFENCE:'Cerca geográfica' };
export function caseHeading(kind:string, trip:string, event=''):string {
  const title=known(kinds,kind) ? kinds[kind] : 'Alerta operacional';
  return title+event+' · viagem '+trip.slice(0,8);
}
const labels = { CLAIM:'Assumir alerta', SET_DUE:'Alterar prazo', ESCALATE:'Escalar pendência', RESOLVE:'Registrar solução', REOPEN:'Reabrir e assumir' };
const history = { CLAIM:'Assumiu o alerta', SET_DUE:'Alterou o prazo', ESCALATE:'Escalou a pendência', RESOLVE:'Registrou a solução', REOPEN:'Reabriu o alerta' };
type Action = keyof typeof labels;
type State = { status:keyof typeof caseLabels; revision:number; due_at?:string; owner_membership_id?:string };
type Entry = State & {alert_id:string;actor_membership_id?:string;recorded_at?:string;note?:string;action?:Action;kind?:string;trip_id?:string};
type Request = {alert_id?:string;closed?:boolean;before_revision?:number;after_id?:string};
type Command = {alert_id:string;action:Action;revision:number;note:string;due_at?:string;operation_id:string};
type Page = {current?:State;items:Entry[];next_before_revision:number;next_id:string};

export function actionsFor(state:State,member:string):Action[] {
  if (state.status==='OPEN') return ['CLAIM'];
  if (state.status==='RESOLVED') return ['REOPEN'];
  if (state.status==='ESCALATED') return state.owner_membership_id===member ? ['RESOLVE'] : ['CLAIM'];
  return state.owner_membership_id===member ? ['RESOLVE','SET_DUE','ESCALATE'] : ['ESCALATE'];
}
function validState(row:Record<string,unknown>) {
  return known(caseLabels,row.status) && positive(row.revision) && (row.status==='OPEN' ? row.revision===1 :
    row.revision>1 && isUuid(row.owner_membership_id) && instant(row.due_at));
}
function parse(response:Record<string,unknown>, id?:string): Page {
  const { items, current, next_before_revision:before, next_id:next }=response;
  check(Array.isArray(items) && items.length<=20 && (before===0 || positive(before)) && (next==='' || isUuid(next)));
  if (id) check(validState(record(current)));
  for (const raw of items) {
    const row=record(raw);
    check(validState(row) && isUuid(row.alert_id) && (id ? row.alert_id===id &&
      isUuid(row.actor_membership_id) && instant(row.recorded_at) && known(history,row.action) && validReason(row.note,false)
      : isUuid(row.trip_id) && typeof row.kind==='string'));
  }
  return {current:current as State|undefined, items, next_before_revision:before,next_id:next};
}
export class AlertCases {
  constructor(private readonly api:CompanyTransport) {}
  async read(org:string,request:Request,signal?:AbortSignal) {
    return parse(await this.api.privatePost(`/v1/orgs/${org}/tracking/alerts/cases/read`,request,signal),request.alert_id);
  }
  async change(org:string,body:Command,signal:AbortSignal) {
    return parse(await this.api.privatePost(`/v1/orgs/${org}/tracking/alerts/cases/change`,{...body,schema_version:1},signal),body.alert_id);
  }
}

export function mountCases(before:HTMLElement,browser:Window,api:AlertCases|undefined,refresh:()=>void,lost?:(message:string)=>void) {
  const box=reviewBox(before,'ops-cases','Atendimento de alertas','Consulte os prazos e as soluções anteriores, inclusive de alertas que já saíram do mapa.');
  let context:Authority|null=null, pending:AbortController|undefined;
  const live=box.status;
  const who=(id:string)=>id===context?.organization.membershipId ? 'Você' : 'Vínculo '+id.slice(-8);
  const summary=(item:State)=>item.due_at ? who(item.owner_membership_id!)+' · '+caseLabels[item.status]+' · '+
    (item.status!=='RESOLVED' && Date.parse(item.due_at)<Date.now() ? 'Vencido em ' : 'Prazo ')+dateTime(item.due_at) : 'Aguardando responsável';
  function cancel(){ pending?.abort();pending=undefined;box.clear();box.controls.replaceChildren(); }
  function select(auth:Authority|null){
    const next=api && auth?.permissions?.includes('gps.geofence.manage') ? auth : null;
    if (context===next) return;
    context=next;cancel();box.show(!!next);
  }
  async function load(request:Request,command?:Command) {
    if (!context || !api) return;
    const org=context.organization.id, member=context.organization.membershipId;
    cancel();box.box.open=true;
    const signal=(pending=new AbortController()).signal;
    live.textContent=command?'Registrando decisão…':'Consultando atendimento…';
    try{
      const result=command ? await api.change(org,command,signal) : await api.read(org,request,signal);
      if(signal.aborted)return;
      const id=request.alert_id;
      if(id && result.current){
        const state=result.current;
        live.textContent=(command?'Decisão registrada. ':'')+'Alerta '+id.slice(-8)+' · '+summary(state);
        const edit=box.row('Próxima ação','Use o horário local deste dispositivo. Evite dados pessoais no registro.');
        const fields=box.child(edit,'div','','field-grid');
        const choice=box.child(box.child(fields,'label','Ação'),'select');
        for(const key of actionsFor(state,member))box.child(choice,'option',labels[key]).value=key;
        const label=box.child(fields,'label','Novo prazo');
        const due=box.child(label,'input');
        due.type='datetime-local';
        const reason=box.child(edit,'label');
        const note=box.child(edit,'input');note.maxLength=280;note.id='ops-case-note';reason.htmlFor=note.id;
        const actions=box.child(edit,'div','','state-actions');
        const save=box.action(actions,'Registrar',()=>{
          const action=choice.value as Action;
          const date=label.hidden?undefined:new Date(due.value);
          if(date&&!(date.getTime()>Date.now())){live.textContent='Escolha um prazo futuro.';due.focus();return;}
          if(!validReason(note.value.trim(),action!=='CLAIM')){live.textContent='Descreva a decisão em até 280 caracteres.';note.focus();return;}
          void load({alert_id:id},{alert_id:id,revision:state.revision,operation_id:browser.crypto.randomUUID(),action,note:note.value.trim(),due_at:date?.toISOString()});
        });
        save.className='button-primary';
        const update=()=>{
          label.hidden=!['CLAIM','SET_DUE','REOPEN'].includes(choice.value);
          reason.textContent=choice.value==='RESOLVE'?'Solução adotada':choice.value==='CLAIM'?'Observação opcional':'Motivo da decisão';
          save.textContent=labels[choice.value as Action];
        };
        choice.onchange=update;update();
        box.action(actions,'Atualizar histórico',()=>void load({alert_id:id}));
        for(const item of result.items){
          box.row(history[item.action!]+' · '+dateTime(item.recorded_at!),who(item.actor_membership_id!)+' · '+(item.note||'Sem observação')+' · Prazo '+dateTime(item.due_at!));
        }
        if(result.next_before_revision)box.action(box.row('Histórico',''),'Ver decisões anteriores',()=>void load({alert_id:id,before_revision:result.next_before_revision}));
        if(command)refresh();
      }else{
        live.textContent=result.items.length ? request.closed?'Alertas resolvidos':'Atendimentos em aberto' : 'Nenhum atendimento neste filtro.';
        for(const item of result.items){
          const row=box.row(caseHeading(item.kind!,item.trip_id!),summary(item));
          box.action(row,'Abrir atendimento',()=>void load({alert_id:item.alert_id}),item.alert_id.slice(-8));
        }
        if(result.next_id)box.action(box.row('Mais atendimentos',''),'Próxima página',()=>void load({...request,after_id:result.next_id}));
      }
    }catch(error){
      if(signal.aborted)return;
      if(error instanceof ApiError && ['unauthenticated','fresh','denied'].includes(error.kind)){
        cancel();live.textContent='Confirme seu acesso para consultar o atendimento.';
        if(error.kind!=='denied')lost?.(live.textContent);
        return;
      }
      const conflict=error instanceof ApiError&&(error.kind==='conflict'||error.code==='CONFLICT');
      live.textContent=conflict?'Outra pessoa atualizou o alerta. Consulte a decisão atual.':'Não foi possível confirmar o atendimento.';
      const row=box.row('Atendimento','');
      box.action(row,'Consultar novamente',()=>void load(request));
      if(command && error instanceof ApiError && error.noAnswer)box.action(row,'Reenviar a mesma decisão',()=>void load(request,command));
    }
  }
  box.action(box.actions,'Em aberto',()=>void load({closed:false}));
  box.action(box.actions,'Resolvidos',()=>void load({closed:true}));
  return { select, open(id:string) {
    void load({alert_id:id});
    live.tabIndex=-1;live.focus({preventScroll:true});box.box.scrollIntoView({block:'nearest'});
  } };
}
