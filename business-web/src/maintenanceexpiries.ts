import { DUE, TABS, type Maintenance } from './maintenance.js';
import type { controls } from './privatepanel.js';

type State=Maintenance['state'];
const date=(iso:string)=>iso.split('-').reverse().join('/');
const yesNo={no:'Não',yes:'Sim'};

export function mountMaintenanceExpiries(ui:ReturnType<typeof controls>,browser:Window,controller:()=>Maintenance,
  ask:(action:string)=>boolean,assetLabel:(asset:State['vehicles'][number])=>string) {
  const {make,panel,area,button,form,input,select}=ui;
  const documents=make(panel,'details','documents');
  make(documents,'summary','','Documentos dos veículos · vencimentos');
  make(documents,'p','','A empresa escolhe os tipos de documento e quando avisar. O padrão é alertar sem bloquear o veículo.','field-help');
  button(documents,'load-documents','Consultar tipos e vencimentos',()=>void controller().documents());
  const docInfo=area(documents);
  let priorDocuments:State['documents'],documentVehicles:State['vehicles']|undefined;
  function drawDocuments(state:State) {
    const c=controller();
    documents.hidden=state.tab!=='plans'||!c.has(TABS.plans);
    if(!state.authority)documents.open=false;
    if(state.authority && priorDocuments===state.documents&&documentVehicles===state.vehicles)return;
    documentVehicles=state.vehicles;
    docInfo.replaceChildren();
    const data=priorDocuments=state.documents;
    if(!data)return;
    const types=make(docInfo,'ul','','','record-list');
    const editor=form(docInfo,'kind-form'),grid=area(editor,'field-grid');
    editor.hidden=!c.active;
    const code=input(grid,'kind-label','Nome do tipo de documento');code.maxLength=64;
    const lead=input(grid,'kind-days','Avisar com quantos dias de antecedência');lead.inputMode='numeric';lead.value='30';
    const block=select(grid,'kind-block','Bloquear após o dia do vencimento',yesNo);
    const controls=area(editor,'state-actions');
    let revision=0;
    const save=button(controls,'save-kind','Cadastrar tipo');
    const reset=button(controls,'reset-kind','Cancelar edição',()=>{
      code.readOnly=false;code.value='';lead.value='30';block.value='no';revision=0;
      save.textContent='Cadastrar tipo';reset.hidden=true;code.focus();
    });
    reset.hidden=true;
    make(editor,'p','','Exemplos opcionais da empresa: licenciamento e inspeção. Ajuste o alerta de 1 a 180 dias.','field-help');
    editor.onsubmit=e=>{
      e.preventDefault();
      if(ask(save.textContent+' · '+code.value+(block.value==='yes'?' e bloquear veículos com esse documento vencido':'')))
        void c.configureKind(code.value,lead.value,block.value==='yes',revision,browser.crypto.randomUUID());
    };
    for(const k of data.kinds){
      const row=make(types,'li');
      make(row,'p','',k.kind+' · '+(k.enabled?k.days+' dias · '+(k.blocking?'Bloqueia vencidos':'Só alerta'):'Desativado'));
      if(!c.active)continue;
      button(row,'',k.enabled?'Editar':'Reativar',()=>{
        code.value=k.kind;code.readOnly=true;lead.value=String(k.days);block.value=k.blocking?'yes':'no';
        revision=k.revision;save.textContent=k.enabled?'Salvar alterações':'Reativar tipo';reset.hidden=false;lead.focus();
      });
      if(k.enabled)button(row,'','Desativar tipo',()=>{
        if(ask('Desativar '+k.kind+' e remover seus bloqueios preservando o histórico'))void c.configureKind(k.kind,String(k.days),false,k.revision,browser.crypto.randomUUID(),true);
      });
    }
    const enabled=data.kinds.filter(k=>k.enabled);
    if(c.active && enabled.length && c.has('fleet.asset.read')){
      if(!state.vehicles.length)button(docInfo,'document-load-fleet','Consultar frota para registrar vencimento',()=>void c.vehicles());
      else{
        const renewal=form(docInfo,'document-renewal'),fields=area(renewal,'field-grid');
        const type=select(fields,'document-kind','Tipo de documento',Object.fromEntries(enabled.map(k=>[k.kind,k.kind])));
        const subject=select(fields,'document-asset','Veículo do documento',{'':'Selecione o veículo',...Object.fromEntries(state.vehicles.map(v=>[v.id,assetLabel(v)]))});
        const expiry=input(fields,'document-expiry','Válido até','date');
        button(renewal,'save-document','Registrar ou renovar vencimento');
        renewal.onsubmit=e=>{
          e.preventDefault();
          if(ask('Registrar '+type.value+' para '+subject.selectedOptions[0].text+' até '+date(expiry.value)))
            void c.renew(type.value,subject.value,expiry.value,browser.crypto.randomUUID());
        };
      }
    }
    if(!data.records.length)make(docInfo,'p','','Nenhum vencimento registrado.');
    else{
      const records=make(docInfo,'ul','','','record-list');
      for(const r of data.records){
        const row=make(records,'li');
        const vehicle=state.vehicles.find(v=>v.id===r.asset);
        const policy=data.kinds.find(k=>k.kind===r.kind);
        const status=policy&&!policy.enabled?'Acompanhamento desativado':DUE[r.state];
        make(row,'p','',[r.kind,vehicle?assetLabel(vehicle):'Ativo · '+r.asset.slice(-8),date(r.day),status,
          policy?.blocking&&r.state==='OVERDUE'?'Bloqueia o uso':''].filter(Boolean).join(' · '));
        if(!c.active||r.state==='DONE'||r.state==='SKIPPED')continue;
        const skip=make(row,'details');make(skip,'summary','','Dispensar este vencimento');
        const formSkip=form(skip,'skip-'+r.id);
        const reason=input(formSkip,'skip-reason-'+r.id,'Motivo da dispensa');reason.maxLength=500;
        button(formSkip,'','Confirmar dispensa');
        formSkip.onsubmit=e=>{
          e.preventDefault();
          if(ask('Dispensar o vencimento de '+r.kind+' de '+date(r.day)))void c.skipDocument(r.id,reason.value,browser.crypto.randomUUID());
        };
      }
    }
  }
  const insurance=make(panel,'details','insurance');
  make(insurance,'summary','','Controle de seguros');
  make(insurance,'p','','Ative o acompanhamento para gerenciar apólices. Desativar preserva os registros sem gerar despesas.','field-help');
  button(insurance,'check-insurance','Consultar situação',()=>void controller().insurance());
  const insuranceInfo=area(insurance);
  insuranceInfo.setAttribute('aria-live','polite');
  let priorPolicies:State['policies'],policyVehicles:State['vehicles']|undefined;
  function drawInsurance(state:State) {
    const c=controller();
    insurance.hidden=state.tab!=='plans'||!c.has(TABS.plans)||state.authority?.organization.dataMode==='PILOT';
    if(!state.authority)insurance.open=false;
    if(state.authority&&priorPolicies===state.policies&&policyVehicles===state.vehicles)return;
    priorPolicies=state.policies;policyVehicles=state.vehicles;
    insuranceInfo.replaceChildren();
    const enabled=state.insurance;
    if(enabled===undefined)return;
    make(insuranceInfo,'p','',enabled?'Controle ativo':'Controle desativado','ops-result');
    const action=enabled?'Desativar o controle de seguros':'Ativar o controle de seguros';
    if(c.active)button(insuranceInfo,'switch-insurance',action,()=>{
      if(ask(action))void c.insurance(!enabled,browser.crypto.randomUUID());
    });
    if(!enabled)return;
    const vehicleName=(id:string)=>{
      const vehicle=state.vehicles.find(v=>v.id===id);
      return vehicle?assetLabel(vehicle):'Veículo · '+id.slice(-8);
    };
    make(insuranceInfo,'p','','Prêmios, franquias e indenizações ficam em Despesas. Não informe dados de terceiros.','field-help');
    if(c.active&&c.has('fleet.asset.read')){
      if(!state.vehicles.length)button(insuranceInfo,'insurance-load','Consultar frota para cadastrar apólice',()=>void c.vehicles());
      else{
        if(state.cursor)button(insuranceInfo,'insurance-more','Carregar mais veículos',()=>void c.vehicles(true));
        const policy=form(insuranceInfo,'insurance-form'),fields=area(policy,'field-grid');
        const insurer=input(fields,'insurance-name','Seguradora');insurer.maxLength=160;
        const number=input(fields,'policy-number','Número da apólice');number.maxLength=80;
        const from=input(fields,'policy-from','Início da cobertura','date');
        const to=input(fields,'policy-to','Fim da cobertura','date');
        const assets=select(fields,'policy-assets','Veículos cobertos (um ou mais)',Object.fromEntries(state.vehicles.map(v=>[v.id,assetLabel(v)])));
        assets.multiple=true;
        button(policy,'policy-save','Registrar apólice ou renovação');
        policy.onsubmit=e=>{
          e.preventDefault();
          const ids=Array.from(assets.selectedOptions,o=>o.value);
          if(ask('Registrar a apólice '+number.value+' para '+ids.length+' veículo(s) até '+date(to.value)))
            void c.policy(insurer.value,number.value,from.value,to.value,ids,browser.crypto.randomUUID());
        };
      }
    }
    if(!state.policies?.length){make(insuranceInfo,'p','','Nenhuma apólice cadastrada.');return;}
    const policies=make(insuranceInfo,'ul','','','record-list');
    for(const p of state.policies){
      const row=make(policies,'li');
      make(row,'strong','',p.insurer+' · '+p.number);
      make(row,'p','',date(p.from)+' a '+date(p.to)+' · '+DUE[p.state]);
      make(row,'p','',p.assets.map(vehicleName).join(', ')||'Sem veículo identificado');
      for(const i of p.incidents){
        const status={NONE:'Informar sinistro',OPEN:'Sinistro aberto',SETTLED:'Sinistro encerrado',DENIED:'Sinistro recusado'}[i.state];
        const card=make(row,'details'),key=p.id+'-'+i.id;
        make(card,'summary','',status+' · '+vehicleName(i.asset)+' · '+date(i.day)+' · '+i.id.slice(-8));
        if(i.claim)make(card,'p','','Sinistro '+i.claim.number+' · Abertura em '+date(i.claim.opened)+(i.claim.settled?' · Encerramento em '+date(i.claim.settled):''));
        if(!c.active||i.state==='SETTLED'||i.state==='DENIED')continue;
        const editor=form(card,'claim-'+key),fields=area(editor,'field-grid');
        const number=i.claim?undefined:input(fields,'claim-number-'+key,'Número do sinistro');
        if(number)number.maxLength=80;
        const action=i.claim?select(fields,'claim-status-'+key,'Desfecho',{SETTLED:'Encerrado',DENIED:'Recusado'}):undefined;
        const at=input(fields,'claim-date-'+key,i.claim?'Data do encerramento':'Data de abertura','date');
        at.min=i.claim?.opened??i.day;
        const title=i.claim?'Registrar desfecho':'Abrir sinistro';
        button(editor,'claim-save-'+key,title);
        editor.onsubmit=e=>{
          e.preventDefault();
          if(ask(title+' na apólice '+p.number+' em '+date(at.value)))
            void c.claim(p.id,i.id,!action?'OPEN':action.value==='DENIED'?'DENIED':'SETTLED',
              i.claim?.number??number?.value??'',at.value,browser.crypto.randomUUID());
        };
      }
    }
  }
  return (state:State)=>{drawDocuments(state);drawInsurance(state);};
}
