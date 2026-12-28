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

export function tileKeys(b: Bounds): string[] {
  const [s,n,w,e] = [b.south,b.north,b.west,b.east].map(v => Math.floor(v / cell));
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
  if (!/^[a-f0-9]{64}$/.test(pin)) return invalid();
  let size = 0;
  return async (offset, length) => {
    const end = offset + length - 1;
    const res = await request('/empresas/assets/streets-' + pin + '.abmap', {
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

export async function openStreets(read: Reader) {
  const decoder = new TextDecoder('utf-8', {fatal:true});
  const prefix = await read(0, 11), size = new DataView(prefix.buffer).getUint32(7, true);
  if (decoder.decode(prefix.subarray(0,7)) !== 'ABMAP1\n' || !size || size > 4 * mb) return invalid();
  const header = JSON.parse(decoder.decode(await read(11, size)));
  if (header?.version !== 1 || header.source !== 'OpenStreetMap' || typeof header.sha256 !== 'string' ||
      !/^[a-f0-9]{64}$/.test(header.sha256) || !header.tiles || typeof header.tiles !== 'object' ||
      Array.isArray(header.tiles)) return invalid();
  const tiles = new Map<string, [number, number]>();
  for (const [name, span] of Object.entries(header.tiles)) {
    if (tiles.size >= 100_000 || !/^-?\d{1,4}:-?\d{1,4}$/.test(name) || !Array.isArray(span) ||
        span.length !== 2 || !span.every(Number.isSafeInteger) || span[0] < 0 || span[0] > 2e11 ||
        span[1] <= 0 || span[1] > 2 * mb) return invalid();
    const [lat,lon] = name.split(':').map(Number);
    if (Math.abs(lat) >= 4501 || Math.abs(lon) >= 9001) return invalid();
    tiles.set(name,[span[0] + 11 + size, span[1]]);
  }
  if (!tiles.size) return invalid();
  // A depot can be drawn before the first driver starts a trip. Use the
  // closest populated cell to the centre of the public regional extract.
  const cells = Array.from(tiles.keys(),key=>key.split(':').map(Number));
  const axis = (i:number) => cells.reduce((sum,c)=>sum+c[i],0)/cells.length;
  const lat=axis(0), lon=axis(1);
  const delta = (c:number[]) => (c[0]-lat)**2+(c[1]-lon)**2;
  const middle = cells.reduce((a,b)=>delta(a)<delta(b)?a:b);
  return {
    center:{latE7:(middle[0]+.5)*cell,lonE7:(middle[1]+.5)*cell},
    async read(id: string): Promise<Street[]> {
      const span = tiles.get(id);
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
  let generation = 0, last = '', active: Street[] = [];
  let abort: AbortController | undefined;
  const cache = new Map<string, Street[]>();
  function reset() {
    generation++; last = ''; center = undefined; active = []; cache.clear();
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
      center=data.center;
      if (!last) redraw();
    }, () => {
      if (pending === archive) notice.textContent = 'Não foi possível abrir este pacote de ruas.';
    });
  }
  input.onchange = () => { const file = input.files?.[0]; if (file) { change(file); redraw(); } };
  remove.onclick = () => { change(); redraw(); };
  async function load(keys: string[], owner: number) {
    try {
      const source = await archive!;
      const layers = [];
      let total = 0;
      for (const key of keys) {
        if (owner !== generation) return;
        const page = cache.get(key) ?? await source.read(key);
        if (owner !== generation) return;
        for (const row of page) total += row[2].length;
        if (total > 1_500_000) return invalid();
        cache.set(key,page);
        if (cache.size > 8) cache.delete(cache.keys().next().value!);
        layers.push(page);
      }
      active = visibleRoads(layers);
      notice.textContent = !active.length ? 'Sem cobertura de ruas aqui.' :
        layers.some(rows => !rows.length) ? 'Ruas · cobertura parcial' : 'Ruas carregadas';
    } catch {
      if (owner !== generation) return;
      notice.textContent = 'Não foi possível abrir as ruas. Confira o pacote ou tente novamente.';
    }
    if (owner === generation) redraw();
  }
  return {
    reset,
    center() { if (!archive && pin) change(); return center; },
    at(b: Bounds): Street[] {
      if (!archive && pin) change();
      if (!archive) { notice.textContent = 'Abra um pacote de ruas para ver esta região.'; return []; }
      const keys = tileKeys(b), signature = keys.join('/') || 'wide';
      if (signature !== last) {
        generation++; last = signature; active = [];
        notice.textContent = keys.length ? 'Carregando ruas…' : 'Aproxime para ver as ruas.';
        if (keys.length) void load(keys,generation);
      }
      return active;
    },
  };
}
