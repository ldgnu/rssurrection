/* Service worker de RSSurrection: modo offline.
   Cachea el armazón estático y las últimas N páginas/notas que el lector abrió
   (más las imágenes por las que pasa) para poder leer sin señal. La red manda:
   si hay conexión siempre se sirve la respuesta fresca y se refresca la caché. */
const VERSION = '__VERSION__';
const SHELL = 'rssr-shell-' + VERSION;
const PAGES = 'rssr-pages-' + VERSION;
const IMGS = 'rssr-img-' + VERSION;
const MAX_PAGES = 30;  // últimas 30 notas/portadas guardadas
const MAX_IMGS = 60;   // imágenes asociadas (proxy /img)

const SHELL_ASSETS = [
  '/static/app.css?v=' + VERSION,
  '/static/app.js?v=' + VERSION,
  '/static/theme.js?v=' + VERSION,
  '/static/manifest.webmanifest',
  '/static/icon-192.png',
  '/static/icon-512.png',
  '/static/icon-maskable-512.png',
];

self.addEventListener('install', (event) => {
  event.waitUntil((async () => {
    try {
      const cache = await caches.open(SHELL);
      await Promise.all(SHELL_ASSETS.map((url) =>
        cache.add(new Request(url, { cache: 'reload' })).catch(() => {})));
    } catch (e) {}
    await self.skipWaiting();
  })());
});

self.addEventListener('activate', (event) => {
  event.waitUntil((async () => {
    try {
      const keep = [SHELL, PAGES, IMGS];
      const keys = await caches.keys();
      await Promise.all(keys.map((k) => (keep.indexOf(k) < 0 ? caches.delete(k) : null)));
    } catch (e) {}
    await self.clients.claim();
  })());
});

async function trim(cacheName, max) {
  try {
    const cache = await caches.open(cacheName);
    const keys = await cache.keys();
    if (keys.length <= max) return;
    // cache.keys() respeta el orden de inserción: se borran las más viejas.
    for (let i = 0; i < keys.length - max; i++) await cache.delete(keys[i]);
  } catch (e) {}
}

async function put(cacheName, request, response, max) {
  try {
    const cache = await caches.open(cacheName);
    await cache.put(request, response);
    await trim(cacheName, max);
  } catch (e) {}
}

function isShell(path) {
  return path.indexOf('/static/') === 0;
}

const OFFLINE_HTML = `<!DOCTYPE html><html lang="es"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#faf5ec"><title>Sin conexión · RSSurrection</title>
<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;
background:#faf5ec;color:#2b2118;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;
padding:2rem;text-align:center}h1{font-size:1.25rem;margin:0 0 .5rem}p{margin:0 0 1.2rem;opacity:.75;font-size:.95rem;line-height:1.4}
a{display:inline-block;padding:.65rem 1.2rem;border-radius:999px;background:#2b2118;color:#faf5ec;
text-decoration:none;font-weight:700;font-size:.9rem}</style></head><body><div>
<h1>Sin conexión</h1><p>Esta nota no está guardada para leer offline.<br>Las últimas que abriste sí siguen disponibles.</p>
<a href="/">Volver a la portada</a></div></body></html>`;

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (req.method !== 'GET') return;
  let url;
  try { url = new URL(req.url); } catch (e) { return; }
  if (url.origin !== self.location.origin) return;

  const path = url.pathname;
  // Lo que nunca se cachea: API, login, salud y el propio SW.
  if (path === '/sw.js' || path === '/login' || path === '/healthz' || path === '/readyz' ||
      path.indexOf('/api/') === 0) return;

  // Armazón estático (ya versionado por ?v=): cache primero.
  if (isShell(path)) {
    event.respondWith((async () => {
      const hit = await caches.match(req);
      if (hit) return hit;
      try {
        const res = await fetch(req);
        if (res && res.ok) await put(SHELL, req, res.clone(), 60);
        return res;
      } catch (e) {
        return new Response('', { status: 504, statusText: 'offline' });
      }
    })());
    return;
  }

  // Imágenes del proxy: red primero, caché si no hay señal.
  if (path === '/img' || path === '/img/og') {
    event.respondWith((async () => {
      try {
        const res = await fetch(req);
        if (res && (res.ok || res.type === 'opaque')) {
          await put(IMGS, req, res.clone(), MAX_IMGS);
        }
        return res;
      } catch (e) {
        const hit = await caches.match(req);
        return hit || new Response('', { status: 504, statusText: 'offline' });
      }
    })());
    return;
  }

  // Páginas y notas: red primero; si hay señal se guarda la última versión,
  // si no hay señal se sirve lo cacheado (últimas MAX_PAGES).
  const accept = req.headers.get('accept') || '';
  const isPage = req.mode === 'navigate' || accept.indexOf('text/html') >= 0;
  if (!isPage) return;

  event.respondWith((async () => {
    try {
      const res = await fetch(req);
      if (res && res.ok && res.type === 'basic' && !/\/login(\?|$)/.test(res.url || '')) {
        await put(PAGES, req, res.clone(), MAX_PAGES);
      }
      return res;
    } catch (e) {
      let hit = await caches.match(req);
      if (!hit) hit = await caches.match(req, { ignoreSearch: true });
      if (hit) return hit;
      if (req.mode === 'navigate') {
        return new Response(OFFLINE_HTML, {
          status: 200, headers: { 'Content-Type': 'text/html; charset=utf-8' },
        });
      }
      return new Response('', { status: 504, statusText: 'offline' });
    }
  })());
});
