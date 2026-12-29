import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import crypto from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { BRAND_FILES,brandFile,fontHints,siteFonts,siteHeader,siteStyles } from '../../landing/scripts/site-chrome.mjs';
import { PORTAL_FILES,portalFile } from '../../landing/scripts/portal/shell.mjs';
import { guide } from './guide.mjs';
import { companyShell } from './portal.mjs';
export const root=path.resolve(path.dirname(fileURLToPath(import.meta.url)),'..');
export const mount='/empresas';
export const hash=bytes=>crypto.createHash('sha256').update(bytes).digest('hex').slice(0,8);
function publicStreets(out,file,pin){
 if(!file&&!pin)return '<meta name="company-streets" content="brasil-12fdb3bbbb594e03011569d35d1a1b5d8e56c393928f5932dadaec02a73734bb">';
 if(!file||!file.endsWith('.abmap')||!/^[a-f0-9]{64}$/.test(pin)||!fs.lstatSync(file).isFile())throw new Error('Invalid street pack configuration');
 const dest=path.join(out,'assets','streets-'+pin+'.abmap');
 fs.copyFileSync(file,dest,fs.constants.COPYFILE_EXCL);
 const digest=crypto.createHash('sha256'),buf=Buffer.alloc(256*1024),fd=fs.openSync(dest,'r');
 let valid=false;
 try{
  let n,first=true;
  while((n=fs.readSync(fd,buf,0,buf.length,null))>0){
   if(first&&!['ABMAP1\n','ABMAP2\n'].includes(buf.toString('ascii',0,7)))throw new Error('Invalid street pack format');
   first=false;digest.update(buf.subarray(0,n));
  }
  if(first||digest.digest('hex')!==pin)throw new Error('Unexpected street pack digest');
  valid=true;
 }finally{fs.closeSync(fd);if(!valid)fs.unlinkSync(dest);}
 return '<meta name="company-streets" content="'+pin+'">';
}
export function build({outDir=path.join(root,'dist'),googleClient=process.env.ANPFUEL_GOOGLE_COMPANY_AUDIENCE??'',
 streetFile=process.env.ANPFUEL_COMPANY_STREETS_FILE??'',streetPin=process.env.ANPFUEL_COMPANY_STREETS_SHA256??'',
 fiscal=process.env.ABASTEVO_FISCAL==='1'}={}){
 if(googleClient && (googleClient.length>255 || !/^[a-zA-Z0-9_-]+\.apps\.googleusercontent\.com$/.test(googleClient)))throw new Error('Invalid Google Web client ID');
 const out=path.resolve(outDir);
 if(root.startsWith(out+path.sep)||out===root||out.startsWith(path.join(root,'src')+path.sep)||out===path.join(root,'src')||out===path.join(root,'static'))throw new Error('Unsafe output directory');
 const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'empresas-build-'));
 try{
  execFileSync(path.join(root,'node_modules','.bin','tsc'),['--project',path.join(root,'tsconfig.json'),'--outDir',tmp],{stdio:'pipe'});
  fs.rmSync(out,{recursive:true,force:true});fs.mkdirSync(path.join(out,'assets'),{recursive:true});
  const pack=publicStreets(out,streetFile,streetPin);
  const assets=new Map(),visiting=new Set();
  const write=(name,bytes)=>{
   const parsed=path.parse(name),dest=`${parsed.name}.${hash(bytes)}${parsed.ext}`;
   fs.writeFileSync(path.join(out,'assets',dest),bytes);assets.set(name,dest);return dest;
  };
  function module(name){
   if(assets.has(name))return assets.get(name);
   if(visiting.has(name)||!/^[a-z]+\.js$/.test(name))throw new Error('Unsupported module graph');
   visiting.add(name);
   let text=fs.readFileSync(path.join(tmp,name),'utf8');
   text=text.replace(/from (['"])\.\/([a-z]+\.js)\1/g,(_all,quote,child)=>`from ${quote}./${module(child)}${quote}`);
   // A browser finds a module only inside the one that imports it, five deep
   // here. The first one names them all, so they arrive together; the order in
   // which they run stays that of the source.
   if(name==='main.js')text+=[...assets.values()].map(file=>`import './${file}';\n`).join('');
   visiting.delete(name);return write(name,text);
  }
  module('main.js');
  module('verify.js');
  module('guide.js');
  write('lessons.json',JSON.stringify(guide(root,write,fiscal)));
  if(googleClient){
   const script=module('googleidentity.js');
   fs.mkdirSync(path.join(out,'google'));
   fs.writeFileSync(path.join(out,'google/index.html'),`<!doctype html><html lang="pt-BR"><meta charset="utf-8"><meta name="robots" content="noindex, nofollow"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Entrar com Google · Abastevo Empresas</title><link rel="stylesheet" href="/empresas/assets/${write('signin.css',fs.readFileSync(path.join(root,'static/assets/signin.css')))}"><main><h1>Abastevo Empresas</h1><div id="google-identity" data-client="${googleClient}">Aguardando a solicitação do painel…</div><p>Ao finalizar, volte ao painel de Empresas.</p></main><script type="module" src="/empresas/assets/${script}"></script></html>`);
  }
  // Header, tokens, fonts and brand come from the home (B-BR-SEO-67).
  write('reference.css',fs.readFileSync(path.join(root,'static/assets/reference.css')));
  write('site.css',siteStyles({fonts:mount+'/assets/fonts',blocks:['header','crumb']}));write('business.css',fs.readFileSync(path.join(root,'static/assets/business.css')));
  // The frame of the signed-in portals (B-BR-PORTAL-01).
  for(const name of PORTAL_FILES)write(name,portalFile(name));
  fs.mkdirSync(path.join(out,'assets/fonts'),{recursive:true});
  for(const {file,bytes}of siteFonts())fs.writeFileSync(path.join(out,'assets/fonts',file),bytes);
  for(const name of BRAND_FILES)write(name,brandFile(name));
  const header=siteHeader({brand:mount+'/assets'}),shell=companyShell(mount),hints=fontHints(mount+'/assets/fonts').join('\n');
  for(const [source,dest]of [['index.html','index.html'],['index.html','entrar/index.html'],['index.html','criar/index.html'],['404.html','404.html'],['verificar.html','verificar/index.html'],['ajuda.html','ajuda/index.html']]){
   // Indentation serves the source only; the page has no preformatted text.
   let html=fs.readFileSync(path.join(root,'static',source),'utf8').replace(/^[ \t]+/gm,'');
   html=html.replace('<!-- STREET_PACK -->',pack);
   if(googleClient)html=html.replace('<!-- GOOGLE_LOGIN -->','<button type="button" hidden id="google-login" class="button-quiet">Entrar com Google</button>');
   for(const [slot,value]of Object.entries({'<!-- SITE_HEADER -->':header.replace(/^[ \t]+/gm,''),'<!-- FONT_HINTS -->':hints,...source==='index.html'?shell:{}})){
    if(!html.includes(slot))throw new Error('Missing '+slot+' in '+source);
    html=html.replace(slot,()=>value);
   }
   for(const [name,fingerprinted]of assets)html=html.replaceAll(`/empresas/assets/${name}`,`/empresas/assets/${fingerprinted}`);
   fs.mkdirSync(path.dirname(path.join(out,dest)),{recursive:true});fs.writeFileSync(path.join(out,dest),html);
  }
  // Caddy serves the response policy; a static header file would be ignored and served.
  fs.copyFileSync(path.join(root,'static','robots.txt'),path.join(out,'robots.txt'));
  return {outDir:out,assets:Object.fromEntries(assets)};
 }finally{fs.rmSync(tmp,{recursive:true,force:true});}
}
if(process.argv[1]===fileURLToPath(import.meta.url)){const result=build();console.log('Company build:',result.outDir);}
