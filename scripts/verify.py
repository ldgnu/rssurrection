#!/usr/bin/env python3
"""Batería de pruebas de RSSurrection contra una instancia local.

Uso: python3 scripts/verify.py [http://127.0.0.1:8099] [usuario clave]
o bien VERIFY_USER / VERIFY_PASS en el entorno. Si el sitio tiene login
(RSSURRECTION_AUTH_USER/PASSWORD), sin credenciales todas las páginas
devuelven 303 y la batería da ~55 fallos truchos.
No toca datos: el único POST que escribe (star/unstar) restaura el estado.
"""
import json
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

import http.cookiejar
import os

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8099").rstrip("/")
ORIGIN = BASE
USER = sys.argv[2] if len(sys.argv) > 2 else os.environ.get("VERIFY_USER", "")
PASS = sys.argv[3] if len(sys.argv) > 3 else os.environ.get("VERIFY_PASS", "")
COOKIES = http.cookiejar.CookieJar()
OPENER = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(COOKIES))


def login():
    if not USER or not PASS:
        return
    opener = OPENER
    opener.open(BASE + "/login")
    body = urllib.parse.urlencode({"usuario": USER, "clave": PASS}).encode()
    req = urllib.request.Request(BASE + "/login", data=body, method="POST",
                                 headers={"Content-Type": "application/x-www-form-urlencoded"})
    with opener.open(req) as resp:
        if "/login" in resp.geturl():
            sys.exit("verify: login rechazado, revisá usuario/clave")


login()
fails = []
warns = []
oks = []


def req(path, method="GET", data=None, headers=None, follow=True):
    url = BASE + path
    body = None
    hdrs = {"User-Agent": "rssr-verify/1"}
    if headers:
        hdrs.update(headers)
    if data is not None:
        body = json.dumps(data).encode()
        hdrs["Content-Type"] = "application/json"
    r = urllib.request.Request(url, data=body, headers=hdrs, method=method)
    try:
        with OPENER.open(r) as resp:
            return resp.status, dict(resp.headers), resp.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, dict(e.headers), e.read().decode("utf-8", "replace")


def check(name, cond, detail=""):
    if cond:
        oks.append(name)
    else:
        fails.append(f"{name} {detail}".strip())


def get(path, **kw):
    return req(path, **kw)


def post_form(path, data, origin=None):
    body = urllib.parse.urlencode(data).encode()
    hdrs = {"Content-Type": "application/x-www-form-urlencoded"}
    if origin:
        hdrs["Origin"] = origin
    r = urllib.request.Request(BASE + path, data=body, headers=hdrs, method="POST")
    try:
        with OPENER.open(r) as resp:
            return resp.status
    except urllib.error.HTTPError as e:
        return e.code


# ---------- 1. páginas ----------
PAGES = ["/", "/?v=full", "/guardados", "/ajustes", "/menu", "/diag", "/feeds", "/categorias", "/login",
         "/escritorio", "/escritorio/guardados", "/descubrir",
         "/descubrir?q=linux", "/descubrir?q=ciberseguridad"]
for p in PAGES:
    st, h, body = get(p)
    check(f"GET {p} -> 200", st == 200, f"(got {st})")
    if st != 200:
        continue
    check(f"{p} sin errores de plantilla", "<no value>" not in body and "template:" not in body)
    check(f"{p} tiene <title>", "<title>" in body)
    check(f"{p} charset utf-8", "utf-8" in h.get("Content-Type", "").lower())

st, h, desk = get("/escritorio")
check("escritorio trae barra lateral", 'class="desk-rail"' in desk)
check("escritorio trae hero", 'class="desk-hero-title"' in desk)
check("escritorio trae grilla", "desk-grid" in desk)
check("escritorio en español", "lunes" in desk or "martes" in desk or "miércoles" in desk
      or "jueves" in desk or "viernes" in desk or "sábado" in desk or "domingo" in desk)
check("escritorio sin <no value>", "<no value>" not in desk)
stU, _, deskU = get("/escritorio?unread=1")
check("escritorio filtra por no leídas", 'aria-pressed="true"' in deskU and 'Ver todas' in deskU)
check("escritorio tiene botón de marcar todo leído", 'data-action="mark-all"' in deskU)
check("escritorio usa botones de icono", 'class="iconbtn' in desk)
ajustes = get("/ajustes")[2]
check("ajustes ofrece los 7 temas", ajustes.count('data-theme-set="') == 7, f"(hay {ajustes.count('data-theme-set=')})")
check("los temas nuevos están en ajustes", '"nord"' in ajustes and '"solarized"' in ajustes and '"gruvbox"' in ajustes)
check("la noticia no se filtra por tema", 'html[data-theme="sepia"] img' not in get("/static/app.css")[2])
stO, hO, opml = get("/opml")
check("exporta OPML", stO == 200 and "<opml" in opml and "xmlUrl=" in opml)
check("OPML se descarga como archivo", "attachment" in hO.get("Content-Disposition", ""))
check("feeds enlaza el OPML", 'href="/opml"' in get("/feeds")[2])
stAsk, _, askBody = req("/api/ask", method="POST", data={"key": "1", "question": ""}, headers={"Origin": ORIGIN})
check("la API de preguntas existe y valida", stAsk == 400, f"(got {stAsk})")
stAsk2, _, _ = req("/api/ask", method="POST", data={"key": "1", "question": "hola"}, headers={"Origin": "https://evil.example"})
check("la API de preguntas rechaza otro origen", stAsk2 == 403, f"(got {stAsk2})")
stI, _, imp = get("/feeds/import")
check("la página de importar carga", stI == 200 and 'action="/feeds/import"' in imp)
check("importar acepta archivos", 'enctype="multipart/form-data"' in imp and 'name="opml"' in imp)
check("feeds enlaza importar", 'href="/feeds/import"' in get("/feeds")[2])
stBad = post_form("/feeds/import", {"nada": "1"}, origin=BASE)
check("importar sin archivo avisa", stBad == 200)
stX = post_form("/feeds/import", {"nada": "1"}, origin="https://evil.example")
check("importar rechaza otro origen", stX == 403, f"(got {stX})")
stTok = post_form("/feeds/import/apply", {"token": "noexiste", "pick": "0"}, origin=BASE)
check("importar con token vencido vuelve al formulario", stTok in (200, 303), f"(got {stTok})")
check("feeds deja elegir categoría", 'name="category"' in get("/feeds")[2] and "feed-cat-select" in get("/feeds")[2])
stMv = post_form("/feeds/move", {"id": "1", "category": "x"}, origin="https://evil.example")
check("mover feed rechaza otro origen", stMv == 403, f"(got {stMv})")
check("feeds permite agregar", 'action="/feeds/add"' in get("/feeds")[2])
check("feeds permite quitar", 'action="/feeds/remove"' in get("/feeds")[2])
check("escritorio linkea cargar más", 'Cargar más' in desk or 'Cargar más' in deskU)
st2, _, desk404 = get("/escritorio?cat=noexiste")
check("escritorio con categoría inválida da 404", st2 == 404, f"(got {st2})")

st, h, home = get("/")
check("home trae tarjetas", 'class="story-card' in home)
check("home trae chips de secciones", 'class="chip-cat' in home)
check("home trae dock", 'class="tabbar"' in home)
check("home no trae FAB viejo", 'id="menu-fab"' not in home)
check("home arranca en una por pantalla", 'data-view="full"' in home)
check("home muestra el botón de mosaico", 'class="view-fab"' in home and '?v=mosaic' in home)
stM, _, mosaic = get("/?v=mosaic")
check("mosaico responde", stM == 200 and 'data-view="mosaic"' in mosaic)
check("mosaico es Fibonacci de 3", 'class="fib-cards n-3"' in mosaic)
check("mosaico muestra la portada", 'class="feed-top"' in mosaic and 'class="tabbar"' in mosaic)
check("mosaico vuelve a full", 'class="feed-view" href="/"' in mosaic)

# enlaces internos del home
hrefs = set(re.findall(r'href="(/[^"#]*)"', home))
broken = []
for href in sorted(hrefs):
    if href.startswith("/static/"):
        continue
    st2, _, _ = get(href)
    if st2 not in (200, 302, 303):
        # FreshRSS puede tardar: un reintento antes de darlo por roto.
        time.sleep(0.4)
        st2, _, _ = get(href)
    if st2 not in (200, 302, 303):
        broken.append(f"{href}->{st2}")
check("todos los enlaces internos del home responden", not broken, str(broken[:6]))

# ---------- 1b. imágenes redimensionadas ----------
st, _, home2 = get("/")
m = re.search(r'src="(/img[^"]*?w=800[^"]*)"', home2)
check("las tapas piden 800px", bool(m))
if m:
    src = m.group(1).replace("&amp;", "&")
    st, h, data = get(src)
    check("la tapa redimensionada responde", st == 200, f"(got {st})")
    check("la tapa viene como jpeg", h.get("Content-Type", "").startswith("image/jpeg"), h.get("Content-Type", ""))
    check("la tapa pesa menos de 120KB", len(data) < 120 * 1024, f"({len(data)} bytes)")
    tampered = src.replace("w=800", "w=320")
    st2, _, _ = get(tampered)
    check("el ancho está firmado", st2 == 400, f"(got {st2})")

# ---------- 2. estáticos ----------
STATICS = [
    "/static/app.css",
    "/static/app.js",
    "/static/theme.js",
    "/static/manifest.webmanifest",
    "/static/icon.svg",
    "/static/icon-180.png",
    "/static/icon-192.png",
    "/static/icon-512.png",
    "/static/sw.js",
]
for s in STATICS:
    st, h, body = get(s)
    check(f"{s} -> 200", st == 200, f"(got {st})")
    check(f"{s} cacheable", "Cache-Control" in h or "ETag" in h)

st, h, css = get("/static/app.css")
check("css tiene reglas del mosaico", ".fib-cards" in css and ".tabbar" in css)
check("css sin restos del pagebox", ".fib-bg" not in css and ".fib-grip" not in css)
# El velo de la hoja (z 45) tapaba la hoja (z 41) y el menú no se podía usar.
check("la hoja queda arriba del velo", ".sheet { z-index: 48; }" in css)
st, h, js = get("/static/app.js")
check("js sin el grip viejo", "rssr-fib" not in js)
check("js con progreso de lectura", "read-progress" in js)

st, h, man = get("/static/manifest.webmanifest")
try:
    m = json.loads(man)
    check("manifest válido", m.get("name") and m.get("start_url"))
except Exception as e:
    fails.append(f"manifest inválido: {e}")

# ---------- 3. salud ----------
for p in ["/healthz", "/readyz"]:
    st, h, body = get(p)
    check(f"{p} -> 200", st == 200, f"(got {st})")

# ---------- 4. api ----------
st, h, body = get("/api/feed?c=&v=mosaic")
check("api/feed responde HTML", st == 200 and "story-card" in body, f"(got {st})")

st, h, body = get("/api/feed?c=&v=full")
check("api/feed full responde tarjetas", st == 200 and "story-card" in body, f"(got {st})")

st, h, _ = get("/api/summary", method="POST", data={"key": "1"}, headers={"Origin": "https://evil.example"})
check("api/summary cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/read", method="POST", data={"key": "1", "read": True}, headers={"Origin": "https://evil.example"})
check("api/read cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/star", method="POST", data={"key": "1", "starred": True}, headers={"Origin": "https://evil.example"})
check("api/star cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/translate", method="POST", data={"texts": ["hola"]}, headers={"Origin": "https://evil.example"})
check("api/translate cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/mark-all-read", method="POST", data={"scope": "all"}, headers={"Origin": "https://evil.example"})
check("api/mark-all-read cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/mark-all-read", method="POST", data={"scope": "nope"})
check("api/mark-all-read valida el alcance", st == 400, f"(got {st})")

st, h, _ = get("/api/subscribe", method="POST", data={"url": "no-es-una-url"})
check("api/subscribe valida la URL", st == 400, f"(got {st})")

st, h, _ = get("/api/unsubscribe", method="POST", data={"feed": "abc"})
check("api/unsubscribe valida el feed", st == 400, f"(got {st})")

st, h, _ = get("/api/label", method="POST", data={"key": "1", "label": "x", "on": True},
               headers={"Origin": "https://evil.example"})
check("api/label cross-origin se rechaza", st == 403, f"(got {st})")

st, h, _ = get("/api/label", method="POST", data={"key": "1", "label": "", "on": True})
check("api/label rechaza etiqueta vacía", st == 400, f"(got {st})")

st, h, _ = get("/api/label", method="POST", data={"key": "abc", "label": "x", "on": True})
check("api/label rechaza id inválido", st == 400, f"(got {st})")

st, h, _ = get("/api/read", method="POST", data={"key": "1", "read": False})
check("api/read con body raro no explota", st in (200, 400, 404), f"(got {st})")

# ---------- 5. round trip de favorito ----------
st, h, home = get("/")
keys = re.findall(r'data-key="(\d+)"[^>]*data-starred="([01])"', home)
if keys:
    key, starred = keys[0]
    flipped = starred != "1"
    st, _, _ = req("/api/star", method="POST", data={"key": key, "starred": flipped}, headers={"Origin": ORIGIN})
    check("api/star con Origin responde 2xx", 200 <= st < 300, f"(got {st})")
    st2, _, home2 = get("/")
    check("el favorito quedó guardado en el servidor", f'data-key="{key}" data-starred="{1 if flipped else 0}"' in home2)
    # restaurar
    st3, _, _ = req("/api/star", method="POST", data={"key": key, "starred": starred == "1"}, headers={"Origin": ORIGIN})
    check("api/star restaura el estado", 200 <= st3 < 300, f"(got {st3})")
else:
    warns.append("no encontré tarjetas con data-key para probar favoritos")

# ---------- 6. seguridad básica ----------
st, h, body = get("/")
for hdr in ["Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"]:
    if hdr in h:
        oks.append(f"header {hdr} presente")
    else:
        warns.append(f"falta header {hdr}")

st, h, body = get("/no-existe-esta-ruta")
check("404 en ruta inexistente", st == 404, f"(got {st})")

st, h, body = get("/a/999999999")
check("nota inexistente no explota", st in (404, 502), f"(got {st})")

# ---------- 7. PWA / cache ----------
st, h, sw = get("/static/sw.js")
check("service worker se sirve", st == 200 and len(sw) > 50)

# ---------- 7b. buscar fuentes ----------
st, _, disc = get("/descubrir")
check("descubrir muestra el catálogo", disc.count('class="disc-row"') > 20, f"({disc.count('class=\"disc-row\"')})")
check("descubrir tiene buscador", 'name="q"' in disc)
check("descubrir agrupa por categoría", disc.count("<h2>") > 3)

st, _, discq = get("/descubrir?q=linux")
check("buscar por tema devuelve resultados", discq.count('class="disc-row"') > 3)
check("buscar ofrece feeds por tema", "Google News" in discq)

st, _, discnone = get("/descubrir?q=zzzzqqqq")
check("sin coincidencias avisa", "Sin coincidencias" in discnone or 'disc-row' in discnone)

# ---------- 8. lector ----------
st, _, home_art = get("/")
art = re.search(r'/a/(\d+)"', home_art)
if art:
    page = get("/a/" + art.group(1))[2]
    check("la nota tiene etiquetas", 'id="label-form"' in page)
    check("la nota tiene dock o barra para volver", 'desk-dock' in page or 'desk-mobile-bar' in page)
    check("la nota trae progreso de lectura", 'read-progress' in page)
    check("las fotos de la nota pasan por el proxy", 'src="http' not in page.split('class=\"prose\"')[1][:4000] if 'class="prose"' in page else True)
    check("la nota no trae números de línea", not any(l.strip().rstrip("|").isdigit() and "|" in l for l in page.splitlines()))

print(json.dumps({
    "ok": len(oks),
    "fails": fails,
    "warns": warns,
}, indent=1, ensure_ascii=False))
sys.exit(1 if fails else 0)
