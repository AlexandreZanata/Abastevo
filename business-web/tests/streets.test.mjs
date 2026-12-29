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

function country(patch={}, alter={}) {
 const data = gzipSync(JSON.stringify([feature]));
 const dir = Buffer.from(JSON.stringify({'-1178:-2333':[0,data.length],...alter}));
 const header = Buffer.from(JSON.stringify({version:2,source:'OpenStreetMap',sha256:'a'.repeat(64),
   tiles:{'-24:-47':[data.length,dir.length]},...patch}));
 const prefix = Buffer.alloc(11);prefix.write('ABMAP2\n');prefix.writeUInt32LE(header.length,7);
 return new Blob([prefix,header,data,dir]);
}
test('national streets fetch one geographic directory, on demand, with exact range and cache isolation',async()=>{
 const data=country(), requests=[];
 const reader=projectReader('brasil-'+'d'.repeat(64),async(url,options)=>{
   assert.equal(url,'/dados/mapa-dist/empresas/streets-'+'d'.repeat(64)+'.abmap');
   assert.equal(options.credentials,'omit');assert.equal(options.referrerPolicy,'no-referrer');
   const [,a,b]=/^bytes=(\d+)-(\d+)$/.exec(options.headers.Range);
   requests.push([+a,+b]);return new Response(data.slice(+a,+b+1),{status:206,headers:{'Content-Range':'bytes '+a+'-'+b+'/'+data.size}});
 });
 const archive=await openStreets(reader);
 assert.equal(requests.length,2);
 assert.deepEqual(await archive.read('-180:-3021'),[]);
 assert.equal(requests.length,2);
 assert.deepEqual(await archive.read('-1178:-2333'),[feature]);
 assert.deepEqual(await archive.read('-1178:-2334'),[]);
 assert.equal(requests.length,4);
 assert.throws(()=>projectReader('brasil-../../example',fetch));
});
test('malformed national directories cannot alias a neighbouring region or exceed byte limits',async()=>{
 for(const file of [country({tiles:{'1:-91':[0,205000]}}),country({tiles:{'90:0':[0,1]}}),
                   country({tiles:{'0:0':[0.1,10]}}),country({overview:{'4:0:0':[0,10]}})]){
   await assert.rejects(openStreets(fileReader(file)));
 }
 for(const alter of [{'0:0':[0,2]},{'-1178:-2333':[0,3*1024*1024]}]){
   const archive=await openStreets(fileReader(country({},alter)));
   await assert.rejects(archive.read('-1178:-2333'));
 }
});
test('long trips use coarser highway levels without an unbounded tile walk',async()=>{
 const {streetWindow}=await load('streets');
 assert.equal(streetWindow(view,true).level,0);
 assert.equal(streetWindow({...view,east:view.west+5e6},true).level,1);
 const countryView={south:-340000000,north:58000000,west:-740000000,east:-340000000};
 assert.equal(streetWindow(countryView,true).level,3);
 assert.ok(streetWindow(countryView,true).keys.length<=16);
 assert.deepEqual(streetWindow(countryView,false).keys,[]);
});

test('national scale directories load the requested road level and keep local files optional',async()=>{
 const road=['motorway','BR-000',feature[2]];
 const raw=gzipSync(JSON.stringify([road]));
 const parts=[raw], overview=[];
 let offset=raw.length;
 const cells=['-118:-234','-12:-24','-2:-3'];
 for (const key of cells) {
   const page=Buffer.from(JSON.stringify({[key]:[0,raw.length]}));
   const parent=key.split(':').map(n=>Math.floor(+n/10)).join(':');
   overview.push({[parent]:[offset,page.length]});
   parts.push(page);offset+=page.length;
 }
 const head=Buffer.from(JSON.stringify({version:2,source:'OpenStreetMap',sha256:'b'.repeat(64),
   tiles:{'0:0':[0,10]},overview}));
 const prefix=Buffer.alloc(11);prefix.write('ABMAP2\n');prefix.writeUInt32LE(head.length,7);
 const atlas=await openStreets(fileReader(new Blob([prefix,head,...parts])));
 assert.equal(atlas.overview,true);
 for (const [i,key] of cells.entries()) {
   assert.deepEqual(await atlas.read(key,i+1),[road]);
   assert.deepEqual(await atlas.read(key),[]);
 }
});

test('a nationwide fleet leaves every vehicle visible when choosing a label position', async()=>{
 const {placeMapLabel}=await load('mapport');
 const controls=[[250,0,50,160]], markers=[[85,85,30,30],[130,85,30,30]];
 assert.deepEqual(placeMapLabel(300,210,100,100,60,markers),[18,87]);
 assert.deepEqual(placeMapLabel(300,210,220,100,60,controls),[138,87]);
 assert.deepEqual(placeMapLabel(300,210,100,100,60,[...markers,[0,80,79,40]]),[70,53]);
 assert.equal(placeMapLabel(300,210,100,100,60,[[0,0,300,210]]),undefined);
 assert.deepEqual(placeMapLabel(300,210,5,5,60,[]),[27,3]);
});
