// A user-selected reference map stays in this panel. Never resolve links,
// evaluate styles, or attach file contents to a company request.
export interface ReferenceShape {
  name: string;
  area: boolean;
  rings: Array<Array<{ latE7: number; lonE7: number }>>;
}

export const maxBytes = 2 * 1024 * 1024;

export function readReference(text: string): ReferenceShape[] {
  const invalid = (): never => { throw new Error('Invalid reference layer'); };
  if (text.length > maxBytes) invalid();
  const data = JSON.parse(text);
  if (data?.type !== 'FeatureCollection' || !Array.isArray(data.features) ||
      !data.features.length || data.features.length > 1000 || data.crs) invalid();
  const shapes: ReferenceShape[] = [];
  let vertices = 0;
  function path(raw: unknown, ring: boolean) {
    if (!Array.isArray(raw) || raw.length < (ring ? 4 : 2) || (vertices += raw.length) > 25000) return invalid();
    const points = raw.map(coord => {
      if (!Array.isArray(coord) || !Number.isFinite(coord[0]) || !Number.isFinite(coord[1]) ||
          Math.abs(coord[0]) > 180 || Math.abs(coord[1]) > 90) invalid();
      return { latE7: Math.round(coord[1] * 1e7), lonE7: Math.round(coord[0] * 1e7) };
    });
    const first = points[0], last = points[points.length - 1];
    if (ring && (first.latE7 !== last.latE7 || first.lonE7 !== last.lonE7)) invalid();
    return points;
  }
  for (const feature of data.features) {
    if (feature?.type !== 'Feature' || feature.crs) invalid();
    const g = feature.geometry, raw = g?.coordinates;
    if (!Array.isArray(raw) || !raw.length || g.crs) invalid();
    const name = typeof feature.properties?.name === 'string' ? feature.properties.name.trim().slice(0, 48) : '';
    const area = g.type === 'Polygon' || g.type === 'MultiPolygon';
    if (!area && g.type !== 'LineString' && g.type !== 'MultiLineString') invalid();
    for (const shape of g.type.startsWith('Multi') ? raw : [raw]) {
      if (!Array.isArray(shape) || !shape.length || shapes.length >= 1000) invalid();
      shapes.push({ name, area, rings: (area ? shape : [shape]).map((coords: unknown) => path(coords, area)) });
    }
  }
  return shapes;
}
