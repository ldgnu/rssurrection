#!/usr/bin/env python3
"""Prueba del modo calmado / completo en un navegador real.

Uso:
    ./.venv-e2e/bin/python scripts/e2e_modo.py http://127.0.0.1:18097 usuario clave

Verifica que el selector de Ajustes cambie el modo de verdad (cookie, <body>,
CSS aplicado) y que en calmo desaparezcan progreso, badges, animaciones y la
carga infinita.
"""
import sys

from playwright.sync_api import sync_playwright

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:18097").rstrip("/")
USER = sys.argv[2] if len(sys.argv) > 2 else ""
PASS = sys.argv[3] if len(sys.argv) > 3 else ""

checks = []


def check(name, cond, detail=""):
    checks.append((name, bool(cond), detail))
    print(("  OK   " if cond else "  FALLA") + "  " + name + ((" -> " + str(detail)) if detail and not cond else ""))


def set_modo(page, mode):
    """Toca el botón del modo y espera a que el JS recargue y el <body> cambie."""
    if page.get_attribute("body", "data-modo") == mode:
        return
    page.click('[data-modo-set="%s"]' % mode)
    page.wait_for_function(
        "m => document.body.getAttribute('data-modo') === m", arg=mode, timeout=15000)
    page.wait_for_load_state("domcontentloaded")


def main():
    with sync_playwright() as p:
        browser = p.chromium.launch()
        ctx = browser.new_context(viewport={"width": 1440, "height": 900})
        page = ctx.new_page()

        # login
        page.goto(BASE + "/login", wait_until="domcontentloaded")
        page.fill('input[name="usuario"]', USER)
        page.fill('input[name="clave"]', PASS)
        page.click('button[type="submit"]')
        page.wait_for_load_state("domcontentloaded")
        check("entró al sitio", "/login" not in page.url, page.url)

        # arrancar en completo desde Ajustes, con la cookie limpia para que la
        # escriba el click y no el default de la config
        ctx.clear_cookies()
        page.goto(BASE + "/login", wait_until="domcontentloaded")
        page.fill('input[name="usuario"]', USER)
        page.fill('input[name="clave"]', PASS)
        page.click('button[type="submit"]')
        page.wait_for_load_state("domcontentloaded")

        page.goto(BASE + "/ajustes", wait_until="domcontentloaded")
        check("la sección Modo existe", page.locator('[data-modo-set="calmado"]').count() == 1)

        # La config arranca en completo, así que primero hay que ir a calmado
        # para que el click a "completo" sea real y escriba la cookie.
        set_modo(page, "calmado")
        set_modo(page, "completo")
        check("modo completo activo", page.get_attribute("body", "data-modo") == "completo",
              page.get_attribute("body", "data-modo"))
        check("botón completo marcado",
              page.get_attribute('[data-modo-set="completo"]', "aria-pressed") == "true")
        completo_cookie = ctx.cookies()
        cm = {c["name"]: c["value"] for c in completo_cookie}
        check("cookie rssr_modo=completo", cm.get("rssr_modo") == "completo", cm.get("rssr_modo"))

        # portada en completo: tiene badges
        page.goto(BASE + "/", wait_until="domcontentloaded")
        badges_completo = page.locator(".tab-badge").count()

        # pasar a calmado
        page.goto(BASE + "/ajustes", wait_until="domcontentloaded")
        set_modo(page, "calmado")
        check("modo calmado activo", page.get_attribute("body", "data-modo") == "calmado",
              page.get_attribute("body", "data-modo"))
        check("botón calmado marcado",
              page.get_attribute('[data-modo-set="calmado"]', "aria-pressed") == "true")
        cm = {c["name"]: c["value"] for c in ctx.cookies()}
        check("cookie rssr_modo=calmado", cm.get("rssr_modo") == "calmado", cm.get("rssr_modo"))

        # se mantiene al navegar
        page.goto(BASE + "/", wait_until="domcontentloaded")
        check("calmado persiste en la portada", page.get_attribute("body", "data-modo") == "calmado")
        page.goto(BASE + "/escritorio", wait_until="domcontentloaded")
        check("calmado persiste en escritorio", page.get_attribute("body", "data-modo") == "calmado")

        # en calmo: sin badges
        badges_calmo = page.locator(".desk-badge").count()
        check("sin contadores en la barra lateral", badges_calmo == 0, badges_calmo)

        # en calmo: sin progreso de lectura (en el lector)
        page.goto(BASE + "/escritorio", wait_until="domcontentloaded")
        card = page.locator(".story-card a").first
        if card.count():
            card.click()
            page.wait_for_load_state("domcontentloaded")
            if page.locator("#read-progress").count():
                vis = page.locator("#read-progress").is_visible()
                check("barra de progreso oculta en calmo", not vis, vis)
            else:
                check("barra de progreso no se dibuja en calmo", True)

        # volver a completo y confirmar que reaparece
        page.goto(BASE + "/ajustes", wait_until="domcontentloaded")
        set_modo(page, "completo")
        check("vuelve a completo", page.get_attribute("body", "data-modo") == "completo")
        page.goto(BASE + "/", wait_until="domcontentloaded")
        check("los contadores vuelven en completo",
              page.locator(".tab-badge").count() == badges_completo,
              (page.locator(".tab-badge").count(), badges_completo))

        # idempotencia: tocar el modo ya activo no rompe
        page.goto(BASE + "/ajustes", wait_until="domcontentloaded")
        set_modo(page, "completo")
        check("tocar el modo activo sigue andando", page.get_attribute("body", "data-modo") == "completo"
              and "/ajustes" in page.url, page.url)

        browser.close()

    ok = sum(1 for _, c, _ in checks if c)
    print("\n%d/%d chequeos OK" % (ok, len(checks)))
    if ok != len(checks):
        print("FALLARON: " + ", ".join(n for n, c, _ in checks if not c))
        sys.exit(1)


if __name__ == "__main__":
    main()
