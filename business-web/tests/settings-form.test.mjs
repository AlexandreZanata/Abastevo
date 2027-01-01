import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {compile,root} from './support.mjs';

// B-BR-EMP-640. The form offers these settings. The others stay stored and go
// back unchanged. A setting that returns to the form enters SHOWN with its
// field. Two of KEPT have an effect today and no field: the default of the
// approval levels and the limit of a delegation.
const SHOWN={
 'time_zone':'setup-settings-time-zone','policies.intake_window_days':'setup-intake-days','policies.invitation_validity_days':'setup-invitation-days',
 'policies.require_invitation_confirmation':'setup-invitation-confirmation',
 ...Object.fromEntries(['review_fallback','platform_notices','data_protection','billing'].flatMap(kind=>['primary','substitute'].map(part=>[`responsibilities.${kind}.${part}`,`setup-${kind}-${part}`]))),
};
const KEPT=['consumption_display','review_required.trips','review_required.fuelings','review_required.expenses','approval_levels_default','closure_period_days','policies.clock_skew_limit_seconds','policies.delegation_maximum_days','policies.activation_validity_hours'];
const page=fs.readFileSync(path.join(root,'static/index.html'),'utf8'),types=fs.readFileSync(path.join(root,'src/setup.ts'),'utf8');
const {dir,cleanup}=compile();process.on('exit',cleanup);
const panel=fs.readFileSync(path.join(dir,'setuppanel.js'),'utf8');
const leaves=(value,at='')=>Object.entries(value).flatMap(([key,v])=>v&&typeof v==='object'?leaves(v,at+key+'.'):[[at+key,v]]);

test('the form holds one field for each offered setting and no other',()=>{
 const start=page.indexOf('id="setup-settings-form"'),form=page.slice(start,page.indexOf('</form>',start));
 assert.ok(start>0);
 const fields=[...form.matchAll(/<(?:input|select|textarea)\b[^>]*>/g)].map(([tag])=>tag.match(/\bid="([^"]+)"/)?.[1]);
 assert.deepEqual(fields.toSorted(),[...Object.values(SHOWN),'setup-reason'].toSorted());
});
test('a saved form changes the offered settings and sends every other one back as it was',()=>{
 const [code]=panel.match(/^( *)function values\(state\) \{[\s\S]*?^\1\}$/m);
 const typed={'setup-settings-time-zone':'America/Manaus','setup-intake-days':'21','setup-invitation-days':'3','setup-invitation-confirmation':true};
 const field=id=>({value:typed[id]??`typed in ${id}`,checked:typed[id]});
 const values=new Function('el','input','RESPONSIBILITIES',code+';return values;')(field,field,['review_fallback','platform_notices','data_protection','billing']);
 const pair=()=>({primary:'stored',substitute:'stored'});
 const stored={time_zone:'America/Cuiaba',consumption_display:'L_PER_100KM',review_required:{trips:false,fuelings:true,expenses:false},approval_levels_default:3,closure_period_days:11,
  policies:{intake_window_days:15,clock_skew_limit_seconds:'77',delegation_maximum_days:13,invitation_validity_days:7,activation_validity_hours:5,require_invitation_confirmation:false},
  responsibilities:{review_fallback:pair(),platform_notices:pair(),data_protection:pair(),billing:pair()}};
 // The setting names come from the type, so a new one has to enter one of the lists.
 const names=types.match(/export interface SettingsValues \{([\s\S]*?)\n\}/)[1];
 for(const name of names.matchAll(/(\w+)\??:/g))assert.ok([...Object.keys(SHOWN),...KEPT].some(key=>key.split('.').includes(name[1])),name[1]);
 assert.deepEqual(leaves(stored).map(([key])=>key).toSorted(),[...Object.keys(SHOWN),...KEPT].toSorted());
 const before=structuredClone(stored),sent=Object.fromEntries(leaves(values({snapshot:{settings:{values:stored}}})));
 assert.deepEqual(stored,before);
 const old=Object.fromEntries(leaves(before));
 assert.deepEqual(Object.keys(sent).toSorted(),Object.keys(old).toSorted());
 assert.deepEqual(Object.keys(sent).filter(key=>sent[key]!==old[key]).toSorted(),Object.keys(SHOWN).toSorted());
 assert.deepEqual([sent['policies.intake_window_days'],sent['policies.require_invitation_confirmation'],sent['responsibilities.billing.primary']],[21,true,'typed in setup-billing-primary']);
});
