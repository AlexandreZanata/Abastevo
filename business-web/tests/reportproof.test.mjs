import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { deflateSync } from 'node:zlib';
import { compile } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit',cleanup);
const { parseReference, reportInfo, inspectPage, requestProof } = await load('reportproof');
const serial='1234567890abcdef'.repeat(2);
const hash=bytes=>createHash('sha256').update(bytes).digest('hex');
const pixels=Buffer.alloc(1190*1684*3,120), text=Buffer.from('Frota • São Luís');
const image=deflateSync(pixels);
function file(visual=image,line=text,extra='') {
 const marker=(type,n,b)=>Buffer.concat([Buffer.from('\n%ABASTEVO-'+type+' '+n+' '+b.length+'\nstream\n'),b,Buffer.from('\nendstream\n')]);
 return new Uint8Array(Buffer.concat([Buffer.from('%PDF-1.4\n%ABASTEVO-REPORT 1 '+serial+' 2\n'),
  marker('TEXT',1,text),marker('IMAGE',1,image),marker('TEXT',2,line),marker('IMAGE',2,visual),Buffer.from(extra+'%%EOF\n')]));
}
const ref={serial,page:2}, source=file(), record={...ref,pages:2,status:'VERIFIED',issued_at:'2026-12-18T15:30:00Z',text_sha256:hash(text),image_sha256:hash(pixels)};
test('read only a canonical public QR fragment, never credentials or a foreign URL',()=>{
 assert.deepEqual(parseReference('#'+serial+'/2'),ref);
 for(const v of [serial+'/2','#'+serial+'/0','#'+serial+'/33','#'+serial+'/02','#'+serial+'/1?x','#../../2']) assert.equal(parseReference(v),null);
 assert.deepEqual(reportInfo(source),{serial,pages:2});
 assert.equal(reportInfo(source.slice(1)),null);
});
test('measure the selected page independently, including a change to one character or one reference pixel',async()=>{
 const a=await inspectPage(source,ref);
 assert.deepEqual(a,{text:hash(text),image:hash(pixels)});
 const changed=Buffer.from(pixels);changed[1000]++;
 const changedPDF=file(deflateSync(changed),Buffer.from('Frota • São LuíS'));
 assert.notEqual((await inspectPage(changedPDF,ref)).image,a.image);
 assert.notEqual((await inspectPage(changedPDF,ref)).text,a.text);
 assert.deepEqual(await inspectPage(changedPDF,{serial,page:1}),a);
});
test('truncation, duplicated markers, inflated size, corrupt data and foreign page are refused',async()=>{
 for(const pdf of [source.slice(0,-16),file(Buffer.from('bad')),file(deflateSync(Buffer.alloc(pixels.length+1))),file(image,text,'\n%ABASTEVO-TEXT 1 2\nstream\nab\nendstream\n')])
   assert.equal(await inspectPage(pdf,ref),null);
 assert.equal(await inspectPage(source,{serial,page:3}),null);
});
test('public proof is bound to the page and file and never sends content or account context',async()=>{
 const send=async (url,opts)=>{
  assert.equal(url,'/v1/reports/verify');
  assert.equal(opts.credentials,'omit');assert.equal(opts.cache,'no-store');assert.equal(opts.redirect,'error');
  assert.deepEqual(JSON.parse(opts.body),{...ref,sha256:hash(source)});
  return Response.json(record,{headers:{'Cache-Control':'no-store'}});
 };
 const reply=await requestProof(ref,source,new AbortController().signal,send);
 assert.equal(reply.status,'VERIFIED');
 for(const sample of [{...record,page:1},{...record,serial:'b'.repeat(32)},{...record,pages:1},{...record,issued_at:'yesterday'},record]){
   await assert.rejects(requestProof(ref,null,new AbortController().signal,async()=>Response.json(sample,{headers:{'Cache-Control':'no-store'}})));
 }
});
test('a receipt is accepted without page digests, which come only for the verified file',async()=>{
 const ask=(bytes,reply)=>requestProof(ref,bytes,new AbortController().signal,async()=>Response.json(reply,{headers:{'Cache-Control':'no-store'}}));
 const {text_sha256,image_sha256,...plain}=record;
 assert.deepEqual(await ask(null,{...plain,status:'REGISTERED'}),{...plain,status:'REGISTERED'});
 assert.deepEqual(await ask(source,{...plain,status:'MISMATCH'}),{...plain,status:'MISMATCH'});
 assert.equal((await ask(source,plain)).status,'VERIFIED');
 // Digests from another version of the service say nothing about a file that differs.
 for(const [bytes,status]of [[null,'REGISTERED'],[source,'MISMATCH']])assert.deepEqual(await ask(bytes,{...record,status}),{...plain,status});
 for(const damaged of [{...plain,text_sha256},{...plain,image_sha256},{...record,text_sha256:'x'},{...record,image_sha256:null}])await assert.rejects(ask(source,damaged),/unavailable/);
});
test('a copied page marker or metadata-only edit cannot authorize the full PDF',async()=>{
 const edited=file(image,text,'extra');
 const reply=await requestProof(ref,edited,new AbortController().signal,async(_,x)=>{
   assert.notEqual(JSON.parse(x.body).sha256,hash(source));
   const {text_sha256,image_sha256,...plain}=record;
   return Response.json({...plain,status:'MISMATCH'},{headers:{'Cache-Control':'no-store'}});
 });
 assert.equal(reply.status,'MISMATCH');
});
