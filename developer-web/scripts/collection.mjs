const origin = 'https://api.abastevo.com.br';
const isPublic = route => route.startsWith('/v1/data/sandbox/');
const safeSegment = /^[a-zA-Z0-9_-]+$/;

// A contract edit must not silently change which requests receive a secret.
export function requestExample(spec, route, op) {
  const auth = op.security ?? spec.security;
  const fields = op['x-abastevo-example'];
  const fail = () => { throw new Error('Invalid commercial request example for ' + route); };
  if (spec.servers[0]?.url !== origin || !route.startsWith('/v1/data/') ||
      JSON.stringify(auth) !== JSON.stringify(isPublic(route) ? [] : [{ bearerApiKey: [] }]) ||
      !fields || Array.isArray(fields) || typeof fields !== 'object') fail();

  const remaining = new Set(Object.keys(fields));
  const query = new URLSearchParams();
  let path = route;
  for (const raw of op.parameters ?? []) {
    const ref = raw.$ref?.match(/^#\/components\/parameters\/([\w-]+)$/);
    const p = raw.$ref ? ref && spec.components.parameters[ref[1]] : raw;
    if (!p || !safeSegment.test(p.name)) fail();
    if (!remaining.delete(p.name)) {
      if (p.required || p.in === 'path') fail();
      continue;
    }
    const value = fields[p.name];
    if (!(typeof value === 'boolean' || Number.isFinite(value) ||
          (typeof value === 'string' && value.trim() && !/[\r\n]/.test(value)))) fail();
    if (p.in === 'path') {
      const token = '{' + p.name + '}';
      if (!path.includes(token) || !safeSegment.test(String(value))) fail();
      path = path.replace(token, encodeURIComponent(value));
    } else if (p.in === 'query' && !/token|key|auth|password|secret/i.test(p.name)) {
      query.set(p.name, String(value));
    } else fail();
  }
  if (remaining.size || !path.slice(1).split('/').every(part => safeSegment.test(part))) fail();
  return origin + path + (query.size ? '?' + query : '');
}

export function collection(spec) {
  const folders = new Map([['Sandbox', []]]);
  for (const [route, item] of Object.entries(spec.paths)) {
    const op = item.get;
    if (Object.keys(item).some(k => k !== 'get') || !op) throw new Error('Review new method on ' + route);
    const group = op.tags[0];
    if ((group === 'Sandbox') !== isPublic(route)) throw new Error('Review sandbox grouping on ' + route);
    if (!folders.has(group)) folders.set(group, []);
    const auth = isPublic(route) ? { type: 'noauth' } : {
      type: 'bearer', bearer: [{ key: 'token', value: '{{ABASTEVO_API_KEY}}', type: 'string' }],
    };
    folders.get(group).push({
      name: op.operationId,
      protocolProfileBehavior: { followRedirects: false },
      request: { method: 'GET', auth, url: requestExample(spec, route, op), description: op.summary },
    });
  }
  return {
    info: {
      name: 'Abastevo API ' + spec.info.version,
      schema: 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json',
      description: 'Comece por Sandbox, sem chave. Nas demais pastas, use ABASTEVO_API_KEY em um ambiente local privado. As chamadas podem consumir sua cota. Substitua os identificadores de exemplo antes da consulta.',
    },
    item: Array.from(folders, ([name, item]) => ({ name, item })),
  };
}
