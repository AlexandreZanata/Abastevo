import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';
import { siteHeader } from '../../landing/scripts/site-chrome.mjs';
import { mount, root, hash } from './build.mjs';
// Links of the shared site header. They leave the panel; nothing loads from them.
const SITE_LINKS=new Set(['/',...[...siteHeader({brand:mount+'/assets'}).matchAll(/<a\b[^>]*?\shref="([^"]+)"/g)].map(m=>m[1])]);
// The staging web Caddyfile is the only served company policy (its ConfigMap
// mirror is checked by tests/caddy.py against actual Caddy responses).
export const caddyfile=path.resolve(root,'../infra/caddy/staging-web.Caddyfile');
function checkServedPolicy(file,errors){
 const text=fs.readFileSync(file,'utf8'),fail=what=>errors.push('Served company policy missing '+what);
 if(!text.includes('@companySecurity {\n\t\tpath /empresas/*\n\t\tnot path /empresas/google/\n\t}')||!text.includes('@companyGoogle path /empresas/google/\n'))fail('company security scope');
 const csp=/header @companySecurity \{\s*Referrer-Policy no-referrer\s*Content-Security-Policy "([^"]+)"/.exec(text)?.[1];
 if(csp?.includes('https:') || csp?.includes('unsafe-'))fail('external scripts outside isolated page');
 if(csp===undefined)fail('company referrer/CSP');
 else for(const value of ["default-src 'self'","script-src 'self'","connect-src 'self'","frame-ancestors 'none'","base-uri 'none'","form-action 'self'","object-src 'none'"])if(!csp.includes(value))fail(value);
 const page=/header @companyPage \{([^}]*)\}/.exec(text)?.[1]??'',error=/@companyError path \/empresas\/\*[\s\S]*?header \{([^}]*)\}/.exec(text)?.[1]??'';
 for(const [name,block]of [['page',page],['404',error]])for(const value of ['Cache-Control no-store','-ETag','-Last-Modified'])if(!block.split('\n').map(l=>l.trim()).includes(value))fail(name+' '+value);
 for(const value of ['request_header @companyPage -If-None-Match','request_header @companyPage -If-Modified-Since','header @companyAsset Cache-Control "public, max-age=31536000, immutable"'])if(!text.includes(value))fail(value);
 // Only content-fingerprinted files may be immutable.
 if(!/@companyAsset path_regexp companyAsset \^\/empresas\/assets\/[^\n]*\[a-f0-9\]\{8\}[^\n]*\$/.test(text))fail('fingerprinted-only immutable assets');
}
export function checkDist(dir=path.join(root,'dist'),served=caddyfile){
 const errors=[],files=[];
 function walk(at){for(const e of fs.readdirSync(at,{withFileTypes:true})){const name=path.join(at,e.name);if(e.isDirectory())walk(name);else files.push(path.relative(dir,name));}}
 walk(dir);
 for(const required of ['index.html','entrar/index.html','criar/index.html','404.html','robots.txt','verificar/index.html','ajuda/index.html'])if(!files.includes(required))errors.push('Missing '+required);
 if(files.includes('_headers'))errors.push('Unserved policy file _headers');
 for(const module of ['main','app','guide','verify','reportproof','finance','financepanel','dispatchreview','companygoogle','invitation','forms','api','controller','model','overview','sections','company','employees','panel','setup','setuppanel','roles','rolepanel','delegations','delegationspanel','fleet','fleetpanel','meters','meterpanel','heldreadings','heldpanel','missions','missionpanel','reviewqueue','tripreviews','tripreviewpanel','opentrips','opentrippanel','triplist','triplistpanel','approvals','approvalpanel','heldtrips','heldtrippanel','heldcosts','heldcostpanel','fuelreviews','fuelreviewpanel','fuelamendpanel','expensereviews','expensereviewpanel','expensesplits','expensesplitpanel','expensecategories','expensecategorypanel','templates','templatepanel','exports','exportpanel','schedules','schedulepanel','notices','noticepanel','connections','connectionpanel','trackers','trackerpanel','alertcases','privatepanel','periods','periodpanel','budgets','overruns','overrunpanel','reimbursements','reimbursementpanel','advances','advancepanel','payables','payablepanel','findinglimits','findinglimitpanel','approvallimits','approvallimitpanel','budgetpanel','support','supportpanel','structure','structurepanel','vehicles','vehiclespanel','suppliers','consumption','consumptionpanel','sheet','imports','importpanel','history','historypanel','supplierspanel','people','peoplepanel','legal','legalpanel','ownership','ownershippanel','trackingpolicy','maintenance','maintenancepanel','checks','checkpanel','mapport','maptools','streets','streetpaint','mapdeck','geolayer','fieldops','mappoints','itinerary','delivery','deliveryeditor','dispatch','rolehelp','operations','operationspanel','intelligence','intelligencepanel','kpidetails','fleetplanning','fleetplanningpanel','findings','stock','agreements','agreementspanel','format','fiscal','fiscalcommercial','fiscalcommercialpanel','fiscalledger','fiscalsites','fiscalsitepanel','fiscalpanel','fiscalvalues','fiscalstock','fiscalstockpanel','fiscalreview','fiscalreviewpanel','fiscalpreview','fiscalpreviewpanel','fiscalproducts','fiscalproductpanel','fiscalgoods','fiscalgoodspanel','fiscalprint','fiscalprintpanel','fiscalcash','fiscalofx','fiscalsettlement','fiscalsettlementpanel','fiscalcorrection','fiscalcorrectionpanel','fiscalcashpanel','fiscalbatchpanel','fiscalschedule','fiscalschedulepanel','fiscalclients','fiscalcodes','fiscalclientpanel','fiscalparties','fiscalpartypanel','fiscaljournal','fiscaljournalpanel','fiscalarchive','fiscalarchivepanel','fiscalaccountant','fiscalaccountantpanel'])if(!files.some(n=>new RegExp(`^assets/${module}\\.[a-f0-9]{8}\\.js$`).test(n)))errors.push('Missing module '+module);
 function mounted(ref,owner){
  if(ref.startsWith('#'))return;
  if(!ref.startsWith('/empresas/')||ref.includes('..')){errors.push('Unmounted resource in '+owner);return;}
  let local=ref.slice('/empresas/'.length);if(local===''||local.endsWith('/'))local+='index.html';
  if(!files.includes(local))errors.push('Missing resource '+local);
 }
 for(const file of files){
  if(/\.(?:ts|map)$/.test(file)||/(?:^|\/)(?:\.env|package(?:-lock)?\.json)/.test(file))errors.push('Source leak '+file);
  if(/\.(?:html|css|js)$/.test(file)){
   const source=fs.readFileSync(path.join(dir,file),'utf8');
   const text=file.endsWith('.html')?source.replace(/(<a\b[^>]*?\shref=)"([^"]+)"/g,(all,tag,link)=>SITE_LINKS.has(link)?tag+'"#"':all).replaceAll(' xmlns="http://www.w3.org/2000/svg"',''):source;
   const audited=/^assets\/googleidentity\.[a-f0-9]{8}\.js$/.test(file)
     ? text.replace("script.src = 'https://accounts.google.com/gsi/client';",'') : text;
   if(/https?:\/\/|@import|unsafe-inline|unsafe-eval/.test(audited))errors.push('Remote/unsafe executable reference '+file);
   if(file.endsWith('.html')){
    if(!text.includes('name="robots" content="noindex, nofollow"'))errors.push('Missing noindex '+file);
    if(/<script(?![^>]*src=)[^>]*>| on[a-z]+=/i.test(text))errors.push('Inline script '+file);
    // Without the module, a native submit would put a named key in the URL.
    const credential=/<input[^>]*id="account-key"[^>]*>/.exec(text)?.[0];
    if(credential!==undefined&&(/\sname=/.test(credential)||!/<button id="login-button"[^>]*\sdisabled[\s>]/.test(text)))errors.push('Natively submittable credential '+file);
    for(const m of text.matchAll(/(?:src|href|data-catalog)="([^"]+)"/g))mounted(m[1],file);
   }
   if(file.endsWith('.css'))for(const m of text.matchAll(/url\(['"]?([^)'"]+)['"]?\)/g))mounted(m[1],file);
   if(file.endsWith('.js'))for(const m of text.matchAll(/(?:from|import) ['"]\.\/([^'"]+)['"]/g))if(!files.includes('assets/'+m[1]))errors.push('Missing module import '+m[1]);
   // The page carries the shared site header, about 1.5 KiB, and the portal
   // frame with its icons, about 1.5 KiB, over its own 15.
   if(zlib.gzipSync(source).length>(file.endsWith('.css')?25:file.endsWith('.html')?18:15)*1024)errors.push('Budget exceeded '+file);
  }
  const fingerprint=/\.([a-f0-9]{8})\.(?:js|css|svg|jpg|json|png)$/.exec(file);
  if(/^assets\/lessons\.[a-f0-9]{8}\.json$/.test(file)) {
    const chapters=JSON.parse(fs.readFileSync(path.join(dir,file),'utf8'));
    for(const chapter of chapters)for(const step of chapter.steps)if(step.image)mounted(step.image,file);
  }
  if(fingerprint&&hash(fs.readFileSync(path.join(dir,file)))!==fingerprint[1])errors.push('Hash mismatch '+file);
 }
 checkServedPolicy(served,errors);
 if(!fs.readFileSync(path.join(dir,'robots.txt'),'utf8').includes('Disallow: /'))errors.push('Missing robots refusal');
 if(errors.length)throw new Error(errors.join('\n'));
 return files.length;
}
if(process.argv[1]===fileURLToPath(import.meta.url))console.log('Company artifact check:',checkDist(),'files');
