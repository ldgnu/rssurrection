// Simula el ciclo del service worker (install/activate/fetch) para verificar
// la lógica de caché offline sin navegador.
const fs = require('fs');
const vm = require('vm');
const path = require('path');

const src = fs.readFileSync(path.join(process.env.HOME, 'self-hosted/RSSurrection/internal/web/static/sw.js'), 'utf8')
  .replaceAll('__VERSION__', 'ver1');

let online = true;
const listeners = {};
const store = new Map(); // cacheName -> Map(key -> {body, status, type, url})

function keyOf(req) { var u = typeof req === 'string' ? req : req.url; return u.replace('https://rss.test', ''); }
const caches = {
  async open(name) {
    if (!store.has(name)) store.set(name, new Map());
    const m = store.get(name);
    return {
      async add(req) { m.set(keyOf(req), { body: 'shell:' + keyOf(req), status: 200, type: 'basic', url: keyOf(req) }); },
      async put(req, res) { m.set(keyOf(req), { body: res.body, status: res.status, type: res.type, url: res.url }); },
      async match(req, opts) {
        const k = keyOf(req);
        if (m.has(k)) return m.get(k);
        if (opts && opts.ignoreSearch) {
          const base = k.split('?')[0];
          for (const [kk, v] of m) if (kk.split('?')[0] === base) return v;
        }
        return undefined;
      },
      async keys() { return Array.from(m.keys()).map((k) => ({ url: k })); },
      async delete(req) { return m.delete(keyOf(req)); },
    };
  },
  async keys() { return Array.from(store.keys()); },
  async delete(name) { store.delete(name); },
  async match(req, opts) {
    for (const name of store.keys()) {
      const c = await caches.open(name);
      const hit = await c.match(req, opts);
      if (hit) return hit;
    }
    return undefined;
  },
};

class Response {
  constructor(body, init = {}) { this.body = body; this.status = init.status || 200; this.ok = this.status < 400; this.type = 'basic'; this.url = init.url || ''; }
  clone() { return new Response(this.body, { status: this.status, url: this.url }); }
}
class Request {
  constructor(url, init = {}) {
    this.url = url.startsWith('http') ? url : 'https://rss.test' + url;
    this.method = init.method || 'GET';
    this.mode = init.mode || 'cors';
    this.headers = { get: (h) => (init.headers || {})[h.toLowerCase()] || '' };
  }
}

const fetchCalls = [];
async function fetchMock(req) {
  fetchCalls.push(keyOf(req));
  if (!online) throw new Error('offline');
  const k = keyOf(req);
  if (k.includes('/login')) return new Response('login', { status: 200, url: 'https://rss.test/login' });
  return new Response('page:' + k, { status: 200, url: k.startsWith('http') ? k : 'https://rss.test' + k });
}

const sandbox = {
  self: {
    location: { origin: 'https://rss.test' },
    addEventListener: (t, fn) => { listeners[t] = fn; },
    skipWaiting: async () => {},
    clients: { claim: async () => {}, matchAll: async () => [] },
    registration: { unregister: async () => {} },
  },
  caches, fetch: fetchMock, Response, Request, URL, console,
  Promise,
};
vm.createContext(sandbox);
vm.runInContext(src, sandbox);

async function dispatchFetch(url, opts = {}) {
  let responsePromise = null;
  listeners.fetch({ request: new Request(url, opts), respondWith: (p) => { responsePromise = p; } });
  if (!responsePromise) return { passthrough: true };
  return await responsePromise;
}

(async () => {
  const results = [];
  const assert = (name, cond, extra = '') => { results.push([cond ? 'PASS' : 'FAIL', name, extra]); if (!cond) process.exitCode = 1; };

  // install
  let waited;
  listeners.install({ waitUntil: (p) => { waited = p; } });
  await waited;
  const shellKeys = Array.from(store.get('rssr-shell-ver1').keys());
  assert('install precachea el armazón versionado', shellKeys.includes('/static/app.js?v=ver1') && shellKeys.includes('/static/app.css?v=ver1'), String(shellKeys.length));
  assert('install no precachea / (requiere login)', !shellKeys.includes('/'), '');

  // activate: limpia cachés viejas
  await caches.open('rssr-shell-ver0').then((c) => c.put('/viejo', { body: 'x', status: 200 }));
  listeners.activate({ waitUntil: (p) => { waited = p; } });
  await waited;
  assert('activate borra cachés de versiones viejas', !store.has('rssr-shell-ver0'), Array.from(store.keys()).join(','));

  // fetch de estático: cache-first
  const n0 = fetchCalls.length;
  const css = await dispatchFetch('/static/app.css?v=ver1');
  assert('estático sale de caché sin tocar red', fetchCalls.length === n0 && css.body === 'shell:/static/app.css?v=ver1', String(css.body));

  // navegación online: red primero y se guarda
  const p1 = await dispatchFetch('/a/key1', { mode: 'navigate', headers: { accept: 'text/html' } });
  assert('navegación online devuelve red', p1.body.includes('/a/key1'), String(p1.body));

  // 40 notas más -> tope de 30
  for (let i = 0; i < 40; i++) await dispatchFetch('/a/n' + i, { mode: 'navigate', headers: { accept: 'text/html' } });
  const pageKeys = Array.from(store.get('rssr-pages-ver1').keys());
  assert('caché de páginas limitada a 30', pageKeys.length === 30, 'n=' + pageKeys.length);
  assert('se descartan las más viejas', !pageKeys.includes('/a/key1') && pageKeys.includes('/a/n39'), pageKeys[0]);

  // prefetch de /guardados (online) se cachea
  await dispatchFetch('/guardados', { headers: { accept: 'text/html' } });
  assert('prefetch de /guardados se cachea', Array.from(store.get('rssr-pages-ver1').keys()).indexOf('/guardados') >= 0, '');

  // offline: nota cacheada sale de caché
  online = false;
  const cached = await dispatchFetch('/a/n39', { mode: 'navigate', headers: { accept: 'text/html' } });
  assert('offline sirve la nota cacheada', cached.body.includes('/a/n39'), String(cached.body).slice(0, 60));

  // offline: nota no cacheada -> fallback HTML
  const miss = await dispatchFetch('/a/jamas-vista', { mode: 'navigate', headers: { accept: 'text/html' } });
  assert('offline sin caché da página de aviso', miss.body.includes('Sin conexión') && miss.status === 200, String(miss.status));


  // API y POST no se interceptan
  const api = await dispatchFetch('/api/read', { method: 'POST' });
  assert('POST /api no se intercepta', api.passthrough === true, '');
  const sw = await dispatchFetch('/sw.js', { mode: 'navigate' });
  assert('/sw.js no se intercepta', sw.passthrough === true, '');

  // imágenes: offline usa caché
  online = true;
  await dispatchFetch('/img?u=foto1');
  online = false;
  const img = await dispatchFetch('/img?u=foto1');
  assert('imagen offline sale de caché', img.body === 'page:/img?u=foto1', String(img.body).slice(0, 40));

  for (const r of results) console.log(r[0], '|', r[1], r[2] ? '[' + r[2] + ']' : '');
  console.log(results.filter((r) => r[0] === 'PASS').length + '/' + results.length + ' PASS');
})();
