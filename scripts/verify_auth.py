#!/usr/bin/env python3
"""Prueba el login propio (cookie firmada) contra una instancia con auth activa.

Uso: python3 scripts/verify_auth.py http://127.0.0.1:8098 usuario clave
"""
import http.cookiejar
import sys
import urllib.error
import urllib.parse
import urllib.request

BASE = sys.argv[1].rstrip("/")
USER = sys.argv[2]
PASS = sys.argv[3]
fails, oks = [], []


def check(name, cond, detail=""):
    (oks if cond else fails).append(name if cond else f"{name} {detail}".strip())


def client():
    jar = http.cookiejar.CookieJar()
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar)), jar


def call(opener, path, data=None, follow=True):
    body = urllib.parse.urlencode(data).encode() if data else None
    req = urllib.request.Request(BASE + path, data=body, method="POST" if data else "GET")
    if data:
        req.add_header("Content-Type", "application/x-www-form-urlencoded")
    try:
        with opener.open(req) as r:
            return r.status, r.geturl(), r.read().decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return e.code, e.geturl(), e.read().decode("utf-8", "replace")


op, jar = client()
st, url, body = call(op, "/")
check("sin sesión redirige a /login", "/login" in url, f"(url={url})")

st, url, body = call(op, "/login")
check("/login muestra el formulario", st == 200 and 'type="password"' in body, f"(status={st})")

st, url, body = call(op, "/login", {"usuario": USER, "clave": "clave-mala"})
check("clave incorrecta no entra", "rssr_session" not in body and st in (200, 401, 403), f"(status={st})")

op2, jar2 = client()
st, url, body = call(op2, "/login", {"usuario": USER, "clave": PASS})
sess = [c for c in jar2 if c.name == "rssr_session"]
check("login correcto entrega cookie de sesión", bool(sess), f"(status={st}, cookies={[c.name for c in jar2]})")
if sess:
    c = sess[0]
    rest = str(getattr(c, "_rest", {})).lower()
    check("cookie HttpOnly", c.has_nonstandard_attr("HttpOnly") or "httponly" in rest, "(falta HttpOnly)")
    check("cookie SameSite", "samesite" in rest, "(falta SameSite)")
st, url, body = call(op2, "/")
check("con sesión la portada responde", st == 200 and "story-card" in body or "chip-cat" in body, f"(status={st})")

# rate limit: 6 fallos seguidos bloquean
op3, _ = client()
codes = []
for i in range(7):
    st, _, _ = call(op3, "/login", {"usuario": USER, "clave": f"mala-{i}"})
    codes.append(st)
check("el login bloquea tras varios intentos", 429 in codes, f"(codes={codes})")

# estáticos y salud sin sesión
op4, _ = client()
st, _, body = call(op4, "/healthz")
check("/healthz sin sesión responde", st == 200)
st, _, _ = call(op4, "/static/app.css")
check("/static/app.css sin sesión responde", st == 200, f"(status={st})")

print({"ok": len(oks), "fails": fails})
sys.exit(1 if fails else 0)
