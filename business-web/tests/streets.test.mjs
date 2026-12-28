import test from 'node:test';
import assert from 'node:assert/strict';
import { gzipSync } from 'node:zlib';
import { compile } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { openStreets, fileReader, projectReader, tileKeys, visibleRoads } = await load('streets');
const feature = ['street','Rua de teste',[-235500000,-466510000,-235500500,-466500000]];
const view = { south:-235510000,north:-235490000,west:-466520000,east:-466490000 };
function pack(entries=[feature], patch={}) {
 const body = gzipSync(JSON.stringify(entries));
 const header = Buffer.from(JSON.stringify({version:1,source:'OpenStreetMap',sha256:'c'.repeat(64),tiles:{'-1178:-2333':[0,body.length]},...patch}));
 const prefix = Buffer.alloc(11);prefix.write('ABMAP1\n');prefix.writeUInt32LE(header.length,7);
 return new Blob([prefix,header,body]);
}
test('local vector streets use the right southern and western cells and bounded windows',async()=>{
 assert.deepEqual(tileKeys(view),['-1178:-2333']);
 assert.deepEqual(tileKeys({...view,east:1000000}),[]);
 const archive=await openStreets(fileReader(pack()));
 assert.deepEqual(await archive.read('-1178:-2333'),[feature]);
 assert.deepEqual(await archive.read('0:0'),[]);
 assert.deepEqual(archive.center,{latE7:-235500000,lonE7:-466500000});
 assert.deepEqual(visibleRoads([[feature],[feature]]),[feature]);
});
test('corrupt archives and unsupported shapes cannot draw, even with an oversized gzip member',async()=>{
 for(const bad of [new Blob(['ABMAP1']),pack([],{version:2}),pack([],{tiles:{'a':[0,2]}}),pack([],{tiles:{'0:0':[0,1e9]}})]){
   await assert.rejects(openStreets(fileReader(bad)));
 }
 for(const bad of [[['html','name',[0,0,2,1]]],[['street','n',[10,0,0,1900000000]]],[['water','bad',[0,0,0,0]]],['a'.repeat(13*1024*1024)]]){
   const archive=await openStreets(fileReader(pack(bad)));await assert.rejects(archive.read('-1178:-2333'));
 }
});
test('hosted roads request only exact same-origin public byte ranges, without authority or fallback to a whole file',async()=>{
 const data=pack(), pin='f'.repeat(64);
 let calls=0;
 const reader=projectReader(pin,async (url,init)=>{
  assert.equal(url,'/empresas/assets/streets-'+pin+'.abmap');
  assert.equal(init.credentials,'omit');assert.equal(init.redirect,'error');assert.equal(init.referrerPolicy,'no-referrer');
  assert.equal(init.mode,'same-origin');
  const [,a,b]=/^bytes=(\d+)-(\d+)$/.exec(init.headers.Range);calls++;
  return new Response(data.slice(+a,+b+1),{status:206,headers:{'Content-Range':'bytes '+a+'-'+b+'/'+data.size}});
 });
 const archive=await openStreets(reader);
 assert.deepEqual(await archive.read('-1178:-2333'),[feature]);assert.equal(calls,3);
 assert.throws(()=>projectReader('../remote',fetch));
 for(const status of [200,206,404]) await assert.rejects(openStreets(projectReader(pin,async()=>new Response(data,{status}))));
});
