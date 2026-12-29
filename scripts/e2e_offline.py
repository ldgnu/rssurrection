"""E2E del modo offline: SW activo, notas cacheadas, aviso sin conexión.

Uso: python scripts/e2e_offline.py <base> <usuario> <clave>
"""
import sys
import time
from playwright.sync_api import sync_playwright

BASE, U, P = sys.argv[1], sys.argv[2], sys.argv[3]
ok = 0
tot = 0


def chk(name, cond, extra=""):
    global ok, tot
    tot += 1
    ok += 1 if cond else 0
    print(("  OK   " if cond else "  FALLA") + " " + name + ("" if cond else " -> " + str(extra)))


with sync_playwright() as pw:
    b = pw.chromium.launch()
    ctx = b.new_context(viewport={"width": 393, "height": 852}, is_mobile=True, has_touch=True)
    pg = ctx.new_page()
    pg.goto(BASE + "/login")
    pg.fill('input[name="usuario"]', U)
    pg.fill('input[name="clave"]', P)
    pg.click('button[type="submit"]')
    pg.wait_for_load_state()

    # 1) el SW se registra y queda activo
    pg.goto(BASE + "/")
    pg.wait_for_load_state()
    t0 = time.time()
    state = pg.evaluate("""async () => {
      const reg = await navigator.serviceWorker.ready;
      return { scope: reg.scope, active: !!(reg.active && reg.active.state === 'activated') };
    }""")
    chk("SW registrado y activo", state.get("active") is True, state)
    chk("scope raíz", state.get("scope", "").rstrip("/") == BASE.rstrip("/"), state.get("scope"))

    # 2) el SW precacheó el armazón
    caches_info = pg.evaluate("""async () => {
      const out = {};
      for (const n of await caches.keys()) { out[n] = (await (await caches.open(n)).keys()).length; }
      return out;
    }""")
    shell = [v for k, v in caches_info.items() if k.startswith("rssr-shell-")]
    chk("caché del armazón con assets", bool(shell) and shell[0] >= 5, caches_info)

    # 3) abrir dos notas para que queden cacheadas
    links = pg.eval_on_selector_all(".story-link", "els => els.slice(0,2).map(e => e.getAttribute('href'))")
    chk("hay notas en la portada", len(links) >= 1, len(links))
    notes = []
    for href in links[:2]:
        url = href if href.startswith("http") else BASE + href
        pg.goto(url)
        pg.wait_for_load_state()
        notes.append(url)
    chk("notas abiertas", len(notes) >= 1, notes)

    # 4) /guardados queda precargado por el prefetch
    pg.goto(BASE + "/")
    pg.wait_for_load_state()
    pg.wait_for_timeout(3500)
    has_saved = pg.evaluate("""async () => {
      for (const n of await caches.keys()) {
        if (!n.startsWith('rssr-pages-')) continue;
        const ks = (await (await caches.open(n)).keys()).map(r => r.url);
        if (ks.some(u => u.includes('/guardados'))) return ks.length;
      }
      return 0;
    }""")
    chk("/guardados precargado en caché", has_saved >= 2, has_saved)

    # 5) sin conexión: la portada y la nota salen de caché y aparece el aviso
    ctx.set_offline(True)
    pg.goto(BASE + "/")
    pg.wait_for_load_state()
    chk("offline: portada desde caché", pg.locator(".story-link").count() > 0, pg.title())
    bar = pg.locator(".offline-bar")
    chk("offline: indicador visible", bar.count() == 1 and bar.is_visible(), bar.count())

    # 6) offline: nota abierta antes se lee completa
    pg.goto(notes[0])
    pg.wait_for_load_state()
    body_txt = pg.inner_text("body")
    chk("offline: nota cacheada legible", len(body_txt) > 200 and "Sin conexión" not in body_txt[:40], len(body_txt))
    chk("offline: indicador en el lector", pg.locator(".offline-bar").count() == 1, "")

    # 7) offline: /guardados abre (biblioteca cacheada)
    pg.goto(BASE + "/guardados")
    pg.wait_for_load_state()
    chk("offline: /guardados abre", "Sin conexión" not in pg.inner_text("body")[:60], pg.title())

    # 8) offline: nota nunca vista -> página de aviso
    pg.goto(BASE + "/a/clave-que-no-existe-offline")
    pg.wait_for_load_state()
    chk("offline: nota no cacheada da aviso", "Sin conexión" in pg.inner_text("body"), pg.inner_text("body")[:80])

    # 9) de vuelta en línea: el aviso desaparece y la portada vuelve a pedir red
    ctx.set_offline(False)
    pg.goto(BASE + "/")
    pg.wait_for_load_state()
    chk("online: sin indicador offline", not pg.locator(".offline-bar").is_visible(), "")
    chk("online: portada fresca", pg.locator(".story-link").count() > 0, "")

    b.close()

print(f"\n{ok}/{tot} chequeos OK")
sys.exit(0 if ok == tot else 1)
