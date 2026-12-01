import sys
from playwright.sync_api import sync_playwright
BASE, U, P = sys.argv[1], sys.argv[2], sys.argv[3]
IPHONE = {"viewport": {"width": 393, "height": 852}, "device_scale_factor": 3, "is_mobile": True, "has_touch": True,
          "user_agent": "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"}
ok = 0; tot = 0
def chk(n, c, d=""):
    global ok, tot
    tot += 1; ok += 1 if c else 0
    print(("  OK   " if c else "  FALLA") + " " + n + ("" if c else " -> " + str(d)))
with sync_playwright() as pw:
    b = pw.chromium.launch(); ctx = b.new_context(**IPHONE); pg = ctx.new_page()
    pg.goto(BASE + "/login"); pg.fill('input[name="usuario"]', U); pg.fill('input[name="clave"]', P)
    pg.click('button[type="submit"]'); pg.wait_for_load_state()
    for path in ["/", "/escritorio"]:
        pg.goto(BASE + path); pg.wait_for_load_state()
        chk(f"{path}: apple-touch-icon presente", pg.locator('link[rel="apple-touch-icon"]').count() == 1)
        chk(f"{path}: apple-mobile-web-app-capable", pg.get_attribute('meta[name="apple-mobile-web-app-capable"]', "content") == "yes")
        chk(f"{path}: manifest enlazado", pg.locator('link[rel="manifest"]').count() == 1)
        chk(f"{path}: barra de estado translucent", pg.get_attribute('meta[name="apple-mobile-web-app-status-bar-style"]', "content") == "black-translucent")
        chk(f"{path}: sin zoom accidental (max-scale ausente)", "user-scalable" not in pg.get_attribute('meta[name="viewport"]', "content"))
        chk(f"{path}: título de app corto", pg.get_attribute('meta[name="apple-mobile-web-app-title"]', "content") == "RSSurrection")
    # manifest parseado por el navegador
    m = pg.evaluate("""async () => { const r = await fetch('/static/manifest.webmanifest'); return await r.json(); }""")
    chk("manifest: lang es-AR", m.get("lang") == "es-AR", m.get("lang"))
    chk("manifest: display standalone", m.get("display") == "standalone")
    chk("manifest: tiene icono maskable", any(i.get("purpose") == "maskable" for i in m.get("icons", [])))
    chk("manifest: 3 iconos", len(m.get("icons", [])) == 3, len(m.get("icons", [])))
    # safe-area: el contenido no queda bajo el notch
    pg.goto(BASE + "/"); pg.wait_for_load_state()
    # El viewport de Playwright no tiene notch, así que env(safe-area-inset-top) vale 0.
    # Lo correcto es verificar que la regla exista en el CSS, no el valor computado.
    css = pg.evaluate("""async () => (await fetch('/static/app.css')).text()""")
    chk("CSS usa env(safe-area-inset-top)", "env(safe-area-inset-top)" in css)
    chk("chrome respeta el notch", ".chrome" in css and "padding-top: env(safe-area-inset-top)" in css)
    chk("dock respeta el borde inferior", "env(safe-area-inset-bottom)" in css)
    # icono realmente carga
    st = pg.evaluate("""async () => { const r = await fetch('/static/icon-180.png'); return r.status; }""")
    chk("icono 180 carga", st == 200, st)
    b.close()
print(f"\n{ok}/{tot} chequeos OK")
sys.exit(0 if ok == tot else 1)
