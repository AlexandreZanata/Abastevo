import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import crypto from 'node:crypto';
import os from 'node:os';
import path from 'node:path';
import {build,root} from '../scripts/build.mjs';
import {checkDist,caddyfile} from '../scripts/check.mjs';
import {companyShell} from '../scripts/portal.mjs';
import {crumbErrors} from '../../landing/scripts/site-contract.mjs';
const images = Object.keys(JSON.parse(fs.readFileSync(path.join(root,'guide/captures/index.json'),'utf8'))).length;
// The closed Fiscal beta keeps its three lessons and seven images out of a normal build.
const files = 209 + images - 7;
test('build is deterministic, self-contained under /empresas, content-hashed and rejects artifact drift',()=>{
 const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'empresas-artifact-'));
 try{
  const lessons=dir=>fs.readFileSync(path.join(dir,'assets',fs.readdirSync(path.join(dir,'assets')).find(name=>/^lessons\./.test(name))),'utf8');
  const beta=build({outDir:path.join(tmp,'beta'),fiscal:true}).outDir;
  assert.equal(checkDist(beta),files+7);
  assert.match(lessons(beta),/Testar o Fiscal/);
  const {outDir,assets}=build({outDir:path.join(tmp,'dist')});
  assert.equal(checkDist(outDir),files);
  assert.doesNotMatch(lessons(outDir),/Fiscal \(beta\)/);
  const fiscalKeys=dir=>JSON.parse(lessons(dir)).map(row=>row.key).filter(key=>key.startsWith('fiscal')).sort();
  const fiscalImages=dir=>fs.readdirSync(path.join(dir,'assets')).filter(name=>name.startsWith('guide-fiscal'));
  assert.deepEqual(fiscalKeys(beta),['fiscal','fiscalaccountant','fiscalarchive']);
  assert.deepEqual(fiscalKeys(outDir),[]);
  assert.equal(fiscalImages(beta).length,7);
  assert.deepEqual(fiscalImages(outDir),[]);
  const named=fs.readFileSync(path.join(outDir,'index.html'),'utf8').match(/<meta name="company-streets" content="brasil-([a-f0-9]{64})">/)?.[1];
  assert.ok(named);
  // A panel never names an archive without a recorded source, license and offer.
  assert.ok(fs.readFileSync(path.join(root,'../docs/architecture/sources/register.md'),'utf8').includes('streets-'+named+'.abmap'));
  for(const asset of ['rolehelp.js','maptools.js','geolayer.js','streets.js','streetpaint.js','mapdeck.js',
    'trackers.js','trackerpanel.js','dispatch.js','fieldops.js','itinerary.js','mappoints.js',
    'alertcases.js','delivery.js','deliveryeditor.js','fleetplanning.js','fleetplanningpanel.js']) assert.ok(assets[asset],asset);
  assert.ok(assets['companygoogle.js']);
  assert.ok(assets['subscriptions.js']);
  assert.ok(assets['subscriptionpanel.js']);
  assert.ok(assets['format.js']);
  assert.ok(assets['fiscal.js']);
  assert.ok(assets['fiscalledger.js']);
  assert.ok(assets['fiscalsites.js']);
  assert.ok(assets['fiscalsitepanel.js']);
  assert.ok(assets['fiscalpanel.js']);
  assert.ok(assets['fiscalvalues.js']);
  assert.ok(assets['fiscalreview.js']);
  assert.ok(assets['fiscalreviewpanel.js']);
  assert.ok(assets['fiscalpreview.js']);
  assert.ok(assets['fiscalpreviewpanel.js']);
  assert.ok(assets['fiscalstock.js']);
  assert.ok(assets['fiscalstockpanel.js']);
  assert.ok(assets['fiscalproducts.js']);
  assert.ok(assets['fiscalproductpanel.js']);
  assert.ok(assets['fiscalgoods.js']);
  assert.ok(assets['fiscalgoodspanel.js']);
  assert.ok(assets['fiscalcorrection.js']);
  assert.ok(assets['fiscalcorrectionpanel.js']);
  assert.ok(assets['fiscalcash.js']);
  assert.ok(assets['fiscalcashpanel.js']);
  assert.ok(assets['fiscalbatchpanel.js']);
  assert.ok(assets['fiscalschedule.js']);
  assert.ok(assets['fiscalschedulepanel.js']);
  assert.ok(assets['fiscalclients.js']);
  assert.ok(assets['fiscalclientpanel.js']);
  assert.ok(assets['fiscalparties.js']);
  assert.ok(assets['fiscalpartypanel.js']);
  assert.ok(assets['fiscaljournal.js']);
  assert.ok(assets['fiscaljournalpanel.js']);
  assert.ok(assets['fiscalarchive.js']);
  assert.ok(assets['fiscalarchivepanel.js']);
  assert.ok(assets['fiscalaccountant.js']);
  assert.ok(assets['fiscalaccountantpanel.js']);
  assert.ok(assets['data.js']);
  assert.ok(assets['datapanel.js']);
  assert.equal(fs.existsSync(path.join(outDir,'_headers')),false);
  const original=fs.readFileSync(path.join(outDir,'assets',assets['main.js']),'utf8');
  fs.writeFileSync(path.join(outDir,'stale.js'),'stale');
  const rebuilt=build({outDir});assert.deepEqual(rebuilt.assets,assets);assert.equal(fs.existsSync(path.join(outDir,'stale.js')),false);
  assert.equal(fs.readFileSync(path.join(outDir,'assets',assets['main.js']),'utf8'),original);
  fs.appendFileSync(path.join(outDir,'assets',assets['api.js']),'\n// modified');
  assert.throws(()=>checkDist(outDir),/Hash mismatch/);
  build({outDir});fs.writeFileSync(path.join(outDir,'secrets.ts'),'private source');
  assert.throws(()=>checkDist(outDir),/Source leak/);
  build({outDir});fs.appendFileSync(path.join(outDir,'index.html'),'<script src="/admin/assets/secret.js"></script>');
  assert.throws(()=>checkDist(outDir),/Unmounted resource/);
  // The site header may link out; anything else outside the mount is refused.
  build({outDir});const page=path.join(outDir,'index.html');
  assert.match(fs.readFileSync(page,'utf8'),/<a href="\/precos\/">Preços<\/a>/);
  for(const link of ['/admin/','https://example.org/']){
   fs.appendFileSync(page,`<a href="${link}">x</a>`);
   assert.throws(()=>checkDist(outDir),/Unmounted resource|Remote\/unsafe/,link);build({outDir});
  }
  fs.writeFileSync(page,fs.readFileSync(page,'utf8').replace('id="account-key"','id="account-key" name="account-key"'));
  assert.throws(()=>checkDist(outDir),/Natively submittable credential/);
  build({outDir});fs.writeFileSync(page,fs.readFileSync(page,'utf8').replace('id="login-button" class="button-primary" type="submit" disabled>','id="login-button" class="button-primary" type="submit">'));
  assert.throws(()=>checkDist(outDir),/Natively submittable credential/);
  // Caddy is the only served policy: a dead header file or a weakened Caddyfile fails.
  build({outDir});fs.writeFileSync(path.join(outDir,'_headers'),'/empresas/*\n  Cache-Control: no-store\n');
  assert.throws(()=>checkDist(outDir),/Unserved policy file/);
  build({outDir});const served=fs.readFileSync(caddyfile,'utf8'),drifted=path.join(tmp,'Caddyfile');
  for(const [from,to]of [["base-uri 'none'","base-uri 'self'"],['\t\t\t-Last-Modified\n',''],['Cache-Control no-store\n\t\t\t-ETag','Cache-Control no-cache\n\t\t\t-ETag'],['path_regexp companyAsset','path']]){
   assert.ok(served.includes(from),from);fs.writeFileSync(drifted,served.replace(from,to));
   assert.throws(()=>checkDist(outDir,drifted),/Served company policy/,from);
  }
  assert.equal(checkDist(outDir),files);
  assert.throws(()=>build({outDir:root}),/Unsafe output/);
 }finally{fs.rmSync(tmp,{recursive:true,force:true});}
});
test('the public pages use the breadcrumb of the site',()=>{
 for(const [name,here]of [['ajuda.html','Como usar'],['verificar.html','Verificar relatório']]){
  const page=fs.readFileSync(path.join(root,'static',name),'utf8');
  const crumb=/<nav class="site-crumb" aria-label="Caminho da página">([\s\S]*?)<\/nav>/.exec(page)?.[1]??'';
  assert.deepEqual(crumbErrors(page),[],name);
  assert.match(crumb,/^\s*<a href="\/">Início<\/a> \/ <a href="\/empresas\/">Abastevo Empresas<\/a> \/ /,name);
  assert.equal(/<strong aria-current="page"[^>]*>([^<]+)<\/strong>$/.exec(crumb)?.[1],here,name);
  assert.doesNotMatch(page+fs.readFileSync(path.join(root,'static/assets/reference.css'),'utf8'),/route-trail/,name);
 }
});
test('the first module names every other one, so none waits for the file that imports it',()=>{
 const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'empresas-graph-'));
 try{
  const {outDir}=build({outDir:path.join(tmp,'dist')}),read=file=>fs.readFileSync(path.join(outDir,'assets',file),'utf8');
  const imports=file=>[...read(file).matchAll(/(?:from|import) ['"]\.\/([^'"]+)['"]/g)].map(m=>m[1]);
  const main=/assets\/(main\.[a-f0-9]{8}\.js)/.exec(fs.readFileSync(path.join(outDir,'index.html'),'utf8'))[1];
  const named=new Set(imports(main));
  assert.ok(named.size>100,String(named.size));
  for(const file of named)for(const child of imports(file))assert.ok(named.has(child),child+' is found only inside '+file);
  // The source decides what runs first.
  assert.match(read(main),/^import \{ mountCompany \} from '\.\/app\./);
 }finally{fs.rmSync(tmp,{recursive:true,force:true});}
});
test('runtime source never uses unsafe DOM, persistence, console, privileged routes or service workers',()=>{
 for(const file of fs.readdirSync(path.join(root,'src'))){
  const source=fs.readFileSync(path.join(root,'src',file),'utf8');
  for(const pattern of [/innerHTML/,/outerHTML/,/insertAdjacentHTML/,/document\.write/,/\beval\s*\(/,/localStorage/,/sessionStorage/,/indexedDB/,/console\./,/serviceWorker/,/\/v1\/admin/,/X-Admin-CSRF/])assert.doesNotMatch(source,pattern,file);
 }
 const html=fs.readFileSync(path.join(root,'static/index.html'),'utf8')+Object.values(companyShell('/empresas')).join('');
 for(const required of ['for="account-key"','type="password"','for="organization-select"','aria-describedby="organization-help"','aria-live="polite"','Pular para o conteúdo',
  // EMP-TRIP-022 board: labelled choices and an announced status.
  'aria-labelledby="missions-title"','id="mission-status" role="status"','for="mission-vehicle"','for="assign-employee"','for="vehicle-asset"','for="plan-cost-centre"','for="cancel-reason"','aria-label="Reservas do veículo"',
  // EMP-CHECK-004 panel: labelled release and treatment, an announced status, the block list.
  'aria-labelledby="checks-title"','id="checks-status" role="status"','for="release-reason"','for="decide-action"','for="decide-note"','for="decide-duplicate"','aria-label="Motivos da disponibilidade do veículo"'])assert.ok(html.includes(required),required);
});

test('street publication requires a pinned public regional archive and exposes only its digest',()=>{
 const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'public-streets-'));
 try{
  const outDir=path.join(tmp,'out'),streetFile=path.join(tmp,'sample.abmap');
  fs.writeFileSync(streetFile,'ABMAP1\nfixture');
  const streetPin=crypto.createHash('sha256').update(fs.readFileSync(streetFile)).digest('hex');
  assert.throws(()=>build({outDir,streetFile,streetPin:'a'.repeat(64)}),/street pack/);
  assert.throws(()=>build({outDir,streetPin,streetFile:''}),/street pack/);
  build({outDir,streetFile,streetPin});
  const entry=fs.readFileSync(path.join(outDir,'index.html'),'utf8');
  assert.ok(entry.includes('<meta name="company-streets" content="'+streetPin+'">'));
  assert.ok(!entry.includes(streetFile));
  assert.equal(checkDist(outDir),files+1);
  assert.ok(fs.readFileSync(path.join(outDir,'assets','streets-'+streetPin+'.abmap')).equals(fs.readFileSync(streetFile)));
 }finally{fs.rmSync(tmp,{recursive:true,force:true});}
});
