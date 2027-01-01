import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import {strict as assert} from 'node:assert';

const source=path=>readFileSync(new URL(path,import.meta.url),'utf8');

// Inspect only mission labels. Instructions for resolving a workshop hold
// legitimately refer the dispatcher to the corresponding work order.
test('BR-MAINT-017 the mission board and the workshop have distinct names',()=>{
 const html=source('../static/index.html');
 const actions=html.match(/<(?:summary|button|label)[^>]*(?:id|for)="mission-[^"]+"[^>]*>[^<]*/g);
 assert.ok(actions?.length>5);
 assert.match(actions.join(' '),/Criar missão/);
 const panel=source('../src/missionpanel.ts');
 assert.match(panel,/Abrir missão/);
 assert.doesNotMatch(actions.join(' ')+panel,/orde(?:m|ns) de serviço|work orders?/i);
 const workshop=source('../src/maintenancepanel.ts');
 assert.match(workshop,/Abrir ordem de serviço/);
 assert.match(workshop,/Ordem de serviço e veículo/);
 const ios=JSON.parse(source('../../iosApp/Sources/AnpFuelShell/Localizable.xcstrings')).strings;
 for(const [lang,dir,term] of [['en','values',/missions/i],['pt-BR','values-pt-rBR',/missões/i]]){
  const strings=source('../../app/src/main/res/'+dir+'/enterprise_missions.xml');
  assert.match(strings.match(/name="enterprise_missions_section_title">([^<]*)/)[1],term);
  assert.match(ios['android.enterprise_missions_section_title'].localizations[lang].stringUnit.value,term);
  const apple=Object.entries(ios).filter(([k])=>k.startsWith('android.enterprise_missions_')).map(([,s])=>s.localizations[lang].stringUnit.value);
  assert.doesNotMatch(strings+apple.join(' '),/orde(?:m|ns) de serviço|work orders?/i);
 }
});
