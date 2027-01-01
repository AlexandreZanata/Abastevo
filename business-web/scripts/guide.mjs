import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';

// Only the reviewed, guest profile capture is eligible on Android. Never copy
// screen source references, capture paths or private enterprise windows.
// A build without the closed Fiscal beta checks its lessons and leaves them out,
// as the site leaves out its page.
export function guide(root, write, fiscal = false) {
  const folder = path.join(root,'guide');
  const read = name => JSON.parse(fs.readFileSync(path.join(folder,name),'utf8'));
  const hashes = read('captures/index.json');
  const names = fs.readdirSync(path.join(folder,'captures')).filter(f=>f!=='index.json');
  if(names.length!==Object.keys(hashes).length) throw Error('Unexpected guide capture count');
  const published = new Map();
  const copy = (name,file,digest,put=write) => {
    if(!fs.lstatSync(file).isFile()) throw Error('Invalid guide source '+name);
    const bytes=fs.readFileSync(file);
    if(createHash('sha256').update(bytes).digest('hex')!==digest) throw Error('Unreviewed guide image '+name);
    return '/empresas/assets/'+put(name, bytes);
  };
  const open = key => fiscal || !key.startsWith('fiscal');
  const web = read('lessons.json').map(({ key, title, group, steps })=>({
    key,title,group,steps:steps.map(({title,instruction,expected,recovery,image})=>{
      const step={title,instruction,expected,recovery};
      if(!image) return step;
      if(!/^[a-z0-9-]+$/.test(image)||!Object.hasOwn(hashes,image)) throw Error('Missing capture '+image);
      const {sha256,focus}=hashes[image];
      if(!Array.isArray(focus)||focus.length!==2||!focus.every(i=>Number.isInteger(i)&&i>0&&i<=3000))throw Error('Invalid guide focus '+image);
      if(!published.has(image))published.set(image,copy('guide-'+image+'.jpg',path.join(folder,'captures',image+'.jpg'),sha256,open(key)?write:name=>name));
      return {...step,image:published.get(image),focus};
    })
  }));
  for(const key of Object.keys(hashes))if(!published.has(key)) throw Error('Unused capture '+key);
  const lessons = web.filter(({key})=>open(key));
  const profile = copy('access.png',path.join(root,'../docs/assets/app-tutorial/profile-and-tools/02-more-tools.png'),'19cf5984223c00a850f41224f7311799c877d1e561968fd9ad8edb92daf48cd4');
  const mobile=read('mobile.json').map(({key,title,group,steps,sources,guestEntry})=>{
    for(const source of sources) if(!/^app\/src\/main\/[\w/-]+\.kt$/.test(source)||!fs.existsSync(path.join(root,'..',source)))throw Error('Review Android guide '+key);
    return {key,title,group,mobile:true,steps:steps.map((instruction,index)=>({
      instruction,...(guestEntry && !index ? {image:profile,focus:[540,1037]}: {})
    }))};
  });
  return [...lessons,...mobile];
}
