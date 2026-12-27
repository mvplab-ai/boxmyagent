// The documentation host is read-only. It has no connection to a controller.
const origin = 'https://boxmyagent.com';
const types = {
  md: 'text/markdown; charset=utf-8', txt: 'text/plain; charset=utf-8',
  xml: 'application/xml; charset=utf-8', json: 'application/json; charset=utf-8',
  cast: 'application/x-asciicast', vtt: 'text/vtt; charset=utf-8',
  js: 'text/javascript; charset=utf-8', mp4: 'video/mp4'
};

function markdownPreferred(accept) {
  const scores = new Map();
  for (const item of (accept || '').toLowerCase().split(',')) {
    const [type, ...params] = item.trim().split(/\s*;\s*/);
    const q = params.find(v => v.startsWith('q='));
    scores.set(type, q ? Number(q.slice(2)) : 1);
  }
  const md = scores.get('text/markdown');
  return md > 0 && md >= (scores.get('text/html') || 0);
}

function missing(method) {
  const page = '<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Page not found | BoxMyAgent</title><main><h1>Page not found</h1><p><a href="/docs/">Browse BoxMyAgent documentation</a> or <a href="/">return home</a>.</p></main></html>';
  return new Response(method === 'HEAD' ? null : page, {status:404,headers:{
    'Content-Type':'text/html; charset=utf-8', 'X-Robots-Tag':'noindex', 'Cache-Control':'no-store'
  }});
}

// The static asset binding can return a 200 for a Range request. Our short
// demos are size-checked during export. Slice only when the store didn't.
async function videoResponse(request, response, headers) {
  headers.set('Accept-Ranges', 'bytes');
  const range = request.headers.get('Range')?.match(/^bytes=(\d*)-(\d*)$/);
  const condition = request.headers.get('If-Range');
  if (response.status !== 200 || request.method !== 'GET' || !range ||
      (condition && condition !== headers.get('ETag'))) {
    return new Response(response.body, {status:response.status,headers});
  }
  const body = await response.arrayBuffer();
  const size = body.byteLength;
  const start = range[1] ? Number(range[1]) : Math.max(0, size - Number(range[2]));
  const end = range[1] && range[2] ? Math.min(size - 1, Number(range[2])) : size - 1;
  if (start >= size || start > end) {
    headers.delete('Content-Length');
    headers.set('Content-Range', 'bytes */'+size);
    return new Response(null, {status:416,headers});
  }
  headers.set('Content-Range', 'bytes '+start+'-'+end+'/'+size);
  headers.set('Content-Length', String(end-start+1));
  return new Response(body.slice(start, end+1), {status:206,headers});
}

export default {
  async fetch(request, env) {
    if (!['GET','HEAD'].includes(request.method)) {
      return new Response(null, {status:405,headers:{Allow:'GET, HEAD'}});
    }
    const url = new URL(request.url);
    const path = url.pathname;
    if (path.includes('//') || path.startsWith('/v1/') || path === '/v1') return missing(request.method);
    let canonical = path.replace(/\/index\.html$/, '/');
    if (/^\/(?:docs|api)(?:\/[a-z0-9-]+)?$/.test(canonical)) canonical += '/';
    if (url.origin !== origin || canonical !== path) {
      return Response.redirect(origin + canonical + url.search, 308);
    }
    const page = path.endsWith('/');
    const md = page && markdownPreferred(request.headers.get('Accept'));
    const asset = page ? path + (md ? 'index.md' : 'index.html') : path;
    const resource = new URL(origin + asset);
    const response = await env.ASSETS.fetch(new Request(resource, request));
    if (response.status === 404) return missing(request.method);

    const headers = new Headers(response.headers);
    const ext = asset.split('.').pop();
    if (Object.hasOwn(types, ext)) headers.set('Content-Type', types[ext]);
    if (asset === '/.well-known/api-catalog') headers.set('Content-Type', 'application/linkset+json');
    headers.set('X-Content-Type-Options', 'nosniff');
    headers.set('Referrer-Policy', 'strict-origin-when-cross-origin');
    headers.set('Strict-Transport-Security', 'max-age=31536000');
    headers.set('Permissions-Policy', 'camera=(), microphone=(), geolocation=()');
    headers.set('Cache-Control', page || ext === 'md' ? 'public, max-age=0, must-revalidate, no-transform' : 'public, max-age=300');
    if (page) {
      headers.append('Vary', 'Accept');
      headers.set('Content-Security-Policy', "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self' blob:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'");
    }
    if (page || path.endsWith('/index.md')) {
      const html = origin + path.replace(/index\.md$/, '');
      headers.set('Link', [
        '<'+html+'>; rel="canonical"',
        '<'+html+'index.md>; rel="alternate"; type="text/markdown"',
        '<'+origin+'/llms.txt>; rel="index"; type="text/plain"',
        '<'+origin+'/.well-known/api-catalog>; rel="api-catalog"'
      ].join(', '));
    }
    if (ext === 'md' || ext === 'txt' || ext === 'json' || path === '/.well-known/api-catalog') {
      headers.set('Access-Control-Allow-Origin','*');
    }
    if (ext === 'mp4') return videoResponse(request, response, headers);
    return new Response(response.body, {status:response.status,headers});
  }
};
