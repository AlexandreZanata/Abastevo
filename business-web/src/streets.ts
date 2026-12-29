// Public vector backgrounds only. A viewport is resolved into byte ranges
// locally. Neither the organization nor a point ever goes into a tile URL.
export type StreetKind = 'motorway'|'primary'|'secondary'|'street'|'service'|'water'|'park'|'building';
export type Street = [StreetKind, string, number[]];
export interface Bounds { south: number; north: number; east: number; west: number }
type StreetCenter = {latE7:number; lonE7:number};
export interface StreetLayer { center():StreetCenter|undefined; at(bounds: Bounds): Street[] }
type Reader = (offset: number, length: number) => Promise<Uint8Array<ArrayBuffer>>;
const cell = 200_000, mb = 1024 * 1024;
function invalid(): never { throw new Error('Invalid street pack'); }

export function tileKeys(b: Bounds, step=cell): string[] {
  const [s,n,w,e] = [b.south,b.north,b.west,b.east].map(v => Math.floor(v / step));
  if (![s,n,w,e].every(Number.isSafeInteger) || s > n || w > e || (n-s+1)*(e-w+1) > 16) return [];
  const keys: string[] = [];
  for (let lat = s; lat <= n; lat++) for (let lon = w; lon <= e; lon++) keys.push(lat + ':' + lon);
  return keys;
}

async function limited(stream: ReadableStream<Uint8Array>, limit: number) {
  const reader = stream.getReader(), parts = [];
  let bytes = 0;
  try {
    for (;;) {
      const {done,value} = await reader.read();
      if (done) break;
      if ((bytes += value.length) > limit) return invalid();
      parts.push(value);
    }
  } finally { await reader.cancel(); }
  const result = new Uint8Array(bytes);
  let pos = 0;
  for (const part of parts) { result.set(part, pos); pos += part.length; }
  return result;
}

export function projectReader(pin: string, request: typeof fetch, signal?: AbortSignal): Reader {
  if (!/^(?:brasil-)?[a-f0-9]{64}$/.test(pin)) return invalid();
  const path = pin.startsWith('brasil-') ? '/dados/mapa-dist/empresas/streets-' + pin.slice(7) :
    '/empresas/assets/streets-' + pin;
  let size = 0;
  return async (offset, length) => {
    const end = offset + length - 1;
    const res = await request(path + '.abmap', {
      headers: { Range: 'bytes=' + offset + '-' + end }, mode: 'same-origin',
      credentials: 'omit', referrerPolicy: 'no-referrer', redirect: 'error', signal,
    });
    const range = res.headers.get('Content-Range');
    const total = Number(range?.split('/')[1]);
    if (res.status !== 206 || !res.body || !Number.isSafeInteger(total) || total <= end ||
        range !== 'bytes ' + offset + '-' + end + '/' + total || size && size !== total) {
      await res.body?.cancel(); return invalid();
    }
    size = total;
    const bytes = await limited(res.body, length);
    return bytes.length === length ? bytes : invalid();
  };
}

export function fileReader(blob: Blob): Reader {
  return async (start, length) => start + length <= blob.size ?
    new Uint8Array(await blob.slice(start, start + length).arrayBuffer()) : invalid();
}

function parseTile(bytes: Uint8Array): Street[] {
  const rows = JSON.parse(new TextDecoder('utf-8', {fatal:true}).decode(bytes));
  if (!Array.isArray(rows) || rows.length > 20_000) return invalid();
  let total = 0;
  for (const row of rows) {
    if (!Array.isArray(row) || row.length !== 3) return invalid();
    const [type,name,path] = row;
    const area = ['water','park','building'].includes(type);
    if (!area && !['motorway','primary','secondary','street','service'].includes(type) ||
        typeof name !== 'string' || name.length > 64 || !Array.isArray(path) || path.length % 2 ||
        path.length < (area ? 8 : 4) || (total += path.length) > 500_000 ||
        area && (path[0] !== path.at(-2) || path[1] !== path.at(-1))) return invalid();
    for (let i = 0; i < path.length; i++) {
      if (!Number.isSafeInteger(path[i]) || Math.abs(path[i]) > (i % 2 ? 180 : 90) * 1e7) return invalid();
    }
  }
  return rows;
}

type Directory = Map<string, [number, number]>;
function directory(raw: unknown, base: number, maxEntries: number, maxSize: number, latitude: number,
                   parent?: string, group=50): Directory {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return invalid();
  const tiles: Directory = new Map();
  for (const [name, span] of Object.entries(raw)) {
    if (tiles.size >= maxEntries || !/^-?\d{1,4}:-?\d{1,4}$/.test(name) || !Array.isArray(span) ||
        span.length !== 2 || !span.every(Number.isSafeInteger) || span[0] < 0 || span[0] > 2e11 ||
        span[1] <= 0 || span[1] > maxSize) return invalid();
    const [lat,lon] = name.split(':').map(Number);
    if (name !== lat+':'+lon || lat < -latitude || lat >= latitude || lon < -2*latitude || lon >= 2*latitude ||
        parent && parent !== groupKey(name,group)) return invalid();
    tiles.set(name,[span[0] + base, span[1]]);
  }
  if (!tiles.size) return invalid();
  return tiles;
}

function groupKey(name: string, group: number) {
  const [lat,lon] = name.split(':').map(Number);
  return Math.floor(lat/group) + ':' + Math.floor(lon/group);
}

export function streetWindow(b: Bounds, overview: boolean) {
  for (let level=0; level <= (overview ? 3 : 0); level++) {
    const keys = tileKeys(b,cell*10**level);
    if (keys.length) return {level,keys};
  }
  return {level:0,keys:[]};
}

export async function openStreets(read: Reader) {
  const decoder = new TextDecoder('utf-8', {fatal:true});
  const prefix = await read(0, 11), size = new DataView(prefix.buffer,prefix.byteOffset).getUint32(7, true);
  const signature = decoder.decode(prefix.subarray(0,7));
  const national = signature === 'ABMAP2\n';
  if (!national && signature !== 'ABMAP1\n' || !size || size > 4 * mb) return invalid();
  const header = JSON.parse(decoder.decode(await read(11, size)));
  if (header?.version !== (national ? 2 : 1) || header.source !== 'OpenStreetMap' ||
      typeof header.sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(header.sha256)) return invalid();
  const base = size + 11;
  const roots = [national ? directory(header.tiles,base,64800,200*1024,90)
                          : directory(header.tiles,base,100000,2*mb,4500)];
  if (header.overview !== undefined) {
    if (!national || !Array.isArray(header.overview) || header.overview.length !== 3) return invalid();
    for (let i=1; i<=3; i++) {
      roots.push(directory(header.overview[i-1],base,5000,200*1024,Math.ceil(450/10**i)));
    }
  }
  // A directory covers 50 x 50 street cells or 10 x 10 highway cells.
  // Empty regions cost no request. A fleet spanning states never requires
  // downloading a nationwide street index or walking every cell between trips.
  const dirs = new Map<string,Promise<Directory>>();
  async function spanFor(id: string, level: number) {
    if (!national || !roots[level]) return level === 0 ? roots[0].get(id) : undefined;
    const group = level ? 10 : 50, parent = groupKey(id,group);
    const range = roots[level].get(parent);
    if (!range) return;
    const key = level+'/'+parent;
    let pending = dirs.get(key);
    if (!pending) {
      pending = read(...range).then(raw=>directory(JSON.parse(decoder.decode(raw)),base,group**2,2*mb,
        Math.ceil(4500/10**level),parent,group));
      dirs.set(key,pending);
      if (dirs.size > 8) dirs.delete(dirs.keys().next().value!);
    }
    try { return (await pending).get(id); }
    catch (err) { if (dirs.get(key)===pending) dirs.delete(key); throw err; }
  }
  // With no private geometry the national edition opens on central Brasília.
  // A local extract opens at the populated cell nearest its own centre.
  function center() {
    if (national) return {latE7:-157943000,lonE7:-478820000};
    const cells = Array.from(roots[0].keys(),key=>key.split(':').map(Number));
    const axis = (i:number) => cells.reduce((sum,c)=>sum+c[i],0)/cells.length;
    const lat=axis(0), lon=axis(1);
    const delta = (c:number[]) => (c[0]-lat)**2+(c[1]-lon)**2;
    const middle = cells.reduce((a,b)=>delta(a)<delta(b)?a:b);
    return {latE7:(middle[0]+.5)*cell,lonE7:(middle[1]+.5)*cell};
  }
  return {
    center:center(), overview:roots.length>1, national,
    async read(id: string, level=0): Promise<Street[]> {
      const span = await spanFor(id,level);
      if (!span) return [];
      const bytes = await read(...span);
      const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip'));
      return parseTile(await limited(stream, 12 * mb));
    },
  };
}

// A long road or park can appear in multiple cells. Paint it once.
export function visibleRoads(tiles: Street[][]): Street[] {
  const seen = new Set<string>(), rows = [];
  let total = 0;
  for (const tile of tiles) for (const street of tile) {
    if ((total += street[2].length) > 1_500_000 || rows.length >= 80_000) return invalid();
    const key = JSON.stringify(street);
    if (!seen.has(key)) { seen.add(key); rows.push(street); }
  }
  return rows;
}

export function streetLayer(doc: Document, input: HTMLInputElement, notice: HTMLElement,
                            redraw: () => void, remove: HTMLButtonElement) {
  const pin = doc.querySelector<HTMLMetaElement>('meta[name="company-streets"]')?.content;
  let archive: ReturnType<typeof openStreets> | undefined;
  let center: StreetCenter | undefined;
  let overview=false, generation = 0, last = '', active: Street[] = [];
  let abort: AbortController | undefined;
  const cache = new Map<string, Street[]>();
  function reset() {
    generation++; overview=false; last = ''; center = undefined; active = []; cache.clear();
    abort?.abort(); abort = undefined; archive = undefined;
    notice.textContent = input.value = ''; remove.hidden = true;
  }
  function change(file?: File) {
    reset();
    if (file) { archive = openStreets(fileReader(file)); remove.hidden = false; }
    else if (pin) {
      abort = new AbortController();
      archive = openStreets(projectReader(pin, fetch, abort.signal));
    }
    const pending = archive;
    if (!pending) return;
    pending.then(data => {
      if (pending !== archive) return;
      center=data.center; overview=data.overview;
      if (!last || last==='wide' && overview) redraw();
    }, () => {
      if (pending === archive) notice.textContent = file ? 'Não foi possível abrir este pacote de ruas.' : 'Ruas indisponíveis. Tente novamente ou abra um pacote local.';
    });
  }
  input.onchange = () => { const file = input.files?.[0]; if (file) { change(file); redraw(); } };
  remove.onclick = () => { change(); redraw(); };
  async function load(keys: string[], level: number, owner: number) {
    try {
      const source = await archive!;
      const layers: Street[][] = [];
      let total = 0;
      // Bound concurrent decodes and preserve draw order across network races.
      for (let i=0;i<keys.length;i+=3) {
        if (owner !== generation) return;
        const batch = await Promise.all(keys.slice(i,i+3).map(async key=>{
          const id=level+'/'+key;
          return {id,page:cache.get(id) ?? await source.read(key,level)};
        }));
        if (owner !== generation) return;
        for (const {id,page} of batch) {
          for (const row of page) total += row[2].length;
          if (total > 1_500_000) return invalid();
          cache.delete(id);cache.set(id,page);
          if (cache.size > 8) cache.delete(cache.keys().next().value!);
          layers.push(page);
        }
      }
      active = visibleRoads(layers);
      notice.textContent = level ? active.length ? 'Rodovias · aproxime para ver as ruas' : 'Aproxime para ver as ruas.' :
        !active.length ? 'Sem vias mapeadas nesta área.' :
        layers.some(rows => !rows.length) ? 'Ruas · cobertura parcial' : 'Ruas carregadas';
    } catch {
      if (owner !== generation) return;
      active=[];
      notice.textContent = remove.hidden ? 'Ruas indisponíveis. Tente novamente ou abra um pacote local.' : 'Não foi possível abrir as ruas. Confira o pacote ou tente novamente.';
    }
    if (owner === generation) redraw();
  }
  return {
    reset,
    center() { if (!archive && pin) change(); return center; },
    at(b: Bounds): Street[] {
      if (!archive && pin) change();
      if (!archive) { notice.textContent = 'Abra um pacote de ruas para ver esta região.'; return []; }
      const {keys,level} = streetWindow(b,overview), signature = keys.length ? level+'/'+keys.join('/') : 'wide';
      if (signature !== last) {
        generation++; last = signature;
        if (!keys.length) active = [];
        notice.textContent = keys.length ? 'Carregando ruas…' : 'Aproxime para ver as ruas.';
        if (keys.length) void load(keys,level,generation);
      }
      return active;
    },
  };
}
