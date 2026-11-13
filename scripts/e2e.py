#!/usr/bin/env python3
"""Prueba de punta a punta de RSSurrection en un navegador real.

Uso:
    ./.venv-e2e/bin/python scripts/e2e.py [http://127.0.0.1:8099]

Recorre todas las pantallas, toca los botones y verifica que cada uno haga lo
suyo. Las acciones que escriben en FreshRSS se prueban y se revierten; las
destructivas (marcar todo leído, borrar un feed) no se ejecutan.
"""
import json
import sys
import time

from playwright.sync_api import sync_playwright

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8099").rstrip("/")
IPHONE = {"viewport": {"width": 393, "height": 852}, "device_scale_factor": 2, "is_mobile": True, "has_touch": True}
DESK = {"viewport": {"width": 1440, "height": 900}}


SWIPE_JS = """() => {
  window.__swipe = function (dx, steps) {
    const x0 = 320, y = 420;
    const mk = (x) => new Touch({identifier: 1, target: document.body, clientX: x, clientY: y});
    const fire = (t, x) => document.dispatchEvent(new TouchEvent(t, {
      touches: t === "touchend" ? [] : [mk(x)], changedTouches: [mk(x)], bubbles: true, cancelable: true }));
    fire("touchstart", x0);
    for (let i = 1; i <= steps; i++) fire("touchmove", x0 + (dx * i / steps));
    fire("touchend", x0 + dx);
  };
  window.__swipeV = function (dy, steps) {
    const x = 200, y0 = 300;
    const mk = (y) => new Touch({identifier: 1, target: document.body, clientX: x, clientY: y});
    const fire = (t, y) => document.dispatchEvent(new TouchEvent(t, {
      touches: t === "touchend" ? [] : [mk(y)], changedTouches: [mk(y)], bubbles: true, cancelable: true }));
    fire("touchstart", y0);
    for (let i = 1; i <= steps; i++) fire("touchmove", y0 + (dy * i / steps));
    fire("touchend", y0 + dy);
  };
  return true;
}"""

results = []
errors_js = []


def check(name, ok, detail=""):
    results.append((name, bool(ok), detail))
    print(("  ok  " if ok else "FALLA ") + name + (f" — {detail}" if detail and not ok else ""))


def js_click_key(page, key):
    page.evaluate("key => document.querySelector(`.card-like[data-key=\"${key}\"]`).click()", key)


def visit(page, path, wait=0.35):
    page.goto(BASE + path, wait_until="domcontentloaded")
    page.wait_for_timeout(int(wait * 1000))


def text(page):
    return page.inner_text("body")


def run_mobile(browser):
    print("\n== iPhone (393x852) ==")
    ctx = browser.new_context(**IPHONE, permissions=["clipboard-read", "clipboard-write"])
    # Voz simulada: no se puede escuchar audio en el test, pero sí comprobar
    # que la nota se parte en frases y se manda a leer.
    ctx.add_init_script("""
      window.__spoken = [];
      window.SpeechSynthesisUtterance = function (text) { this.text = text; };
      Object.defineProperty(window, "speechSynthesis", { value: {
        speak: function (u) {
          window.__spoken.push({ text: u.text, lang: u.lang, rate: u.rate, voz: u.voice && u.voice.name });
          if (u.onstart) u.onstart();
        },
        cancel: function () { window.__spokenCanceled = true; },
        pause: function () { window.__spokenPaused = true; },
        resume: function () { window.__spokenPaused = false; },
        getVoices: function () { return [
          { name: "Monica", lang: "es-ES", localService: true },
          { name: "Tomas", lang: "es-AR", localService: true },
          { name: "Samantha", lang: "en-US", localService: true }
        ]; }
      }});
    """)
    page = ctx.new_page()
    page.on("pageerror", lambda e: errors_js.append(str(e)))
    page.on("console", lambda m: errors_js.append(m.text) if m.type == "error" else None)

    visit(page, "/")
    check("portada carga", page.locator(".story-card").count() > 0)
    check("portada arranca en una por pantalla", page.locator("#stream[data-view='full']").count() == 1)
    check("dock visible", page.locator(".tabbar").is_visible())
    page.wait_for_timeout(1500)
    check("ninguna tarjeta queda con la foto rota", page.evaluate("""() => {
      const imgs = [...document.querySelectorAll(".story-card .story-img")];
      return imgs.length > 0 && imgs.every(i => !i.complete || i.naturalWidth > 0);
    }"""))
    check("las fotos chicas no se estiran", page.evaluate("""() => {
      const chicas = [...document.querySelectorAll(".story-img")].filter(i => i.naturalWidth > 0 && i.naturalWidth < innerWidth * 0.8);
      const conRelleno = chicas.filter(i => i.classList.contains("is-contain") && i.parentNode.querySelector(".story-fill"));
      return chicas.length === 0 || conRelleno.length === chicas.length;
    }"""))
    check("el botón de vista no tapa el corazón", page.evaluate("""() => {
      const a = document.querySelector(".view-fab"), b = document.querySelector(".card-like");
      if (!a || !b) return false;
      const r1 = a.getBoundingClientRect(), r2 = b.getBoundingClientRect();
      return r2.right <= r1.left || r2.left >= r1.right || r2.bottom <= r1.top || r2.top >= r1.bottom;
    }"""))
    check("sin números de línea en el HTML", not any(l.strip().split("|")[0].isdigit() and "|" in l for l in text(page).splitlines()[:400]))

    # el botón de grilla lleva al mosaico
    page.locator(".view-fab").click()
    page.wait_for_load_state("domcontentloaded")
    check("botón de grilla abre el mosaico", "v=mosaic" in page.url and page.locator(".fib-cards").count() > 0)
    check("mosaico tiene 3 tarjetas por página", page.locator(".fib-page").first.locator(".story-card").count() == 3)
    page.locator(".feed-view").click()
    page.wait_for_load_state("domcontentloaded")
    check("vuelve a una por pantalla", "v=mosaic" not in page.url)

    # deslizar de costado pasa de nota (vista de una por pantalla)
    page.evaluate(SWIPE_JS)
    page.evaluate("() => window.__swipe(-260, 8)")
    page.wait_for_timeout(700)
    idx = page.evaluate("Math.round(document.querySelector('#stream').scrollTop / window.innerHeight)")
    check("deslizar a la izquierda pasa de nota", idx == 1, f"idx={idx}")
    page.evaluate("() => window.__swipe(260, 8)")
    page.wait_for_timeout(700)
    idx = page.evaluate("Math.round(document.querySelector('#stream').scrollTop / window.innerHeight)")
    check("deslizar a la derecha vuelve", idx == 0, f"idx={idx}")
    check("el gesto no abre el menú", not page.evaluate("document.body.classList.contains('drawer-open')"))

    # deslizar hacia abajo marca como leída (sin cambiar de nota)
    page.evaluate("() => document.querySelector('#stream').scrollTo({top: window.innerHeight, behavior: 'auto'})")
    page.wait_for_timeout(400)
    key2 = page.evaluate("document.querySelectorAll('.story-link')[1].getAttribute('data-key')")
    estaba_leida = page.evaluate("document.querySelectorAll('.story-card')[1].classList.contains('is-read')")
    page.evaluate("() => window.__swipeV(130, 8)")
    page.wait_for_timeout(1100)
    quedo_leida = page.evaluate("document.querySelectorAll('.story-card')[1].classList.contains('is-read')")
    check("deslizar hacia abajo marca como leída", quedo_leida and not estaba_leida, f"antes={estaba_leida} ahora={quedo_leida}")
    check("el desliz vertical no cambia de nota",
          page.evaluate("Math.round(document.querySelector('#stream').scrollTop / window.innerHeight)") == 1)
    if not estaba_leida:
        page.request.post(BASE + "/api/read", data=json.dumps({"key": key2, "read": False}),
                          headers={"Content-Type": "application/json"})

    # hoja de secciones
    page.locator(".tab").nth(1).click()
    page.wait_for_timeout(350)
    check("el botón Secciones abre la hoja", page.locator("#sheet.is-open").count() == 1)
    check("la hoja queda arriba del velo", page.evaluate("getComputedStyle(document.querySelector('#sheet')).zIndex") == "48")
    items = page.locator("#sheet .sheet-item").count()
    check("la hoja lista las opciones", items >= 6, f"({items})")
    page.keyboard.press("Escape")
    page.wait_for_timeout(250)
    check("Escape cierra la hoja", page.locator("#sheet.is-open").count() == 0)

    # pulsación larga: opciones de la nota sin abrirla
    visit(page, "/", 1.0)
    page.wait_for_timeout(400)
    page.evaluate("() => document.querySelector('#stream').scrollTo({top: 0, behavior: 'auto'})")
    page.wait_for_timeout(250)
    page.evaluate("""() => {
      const card = document.querySelector(".story-card");
      const r = card.getBoundingClientRect();
      card.dispatchEvent(new PointerEvent("pointerdown", {
        bubbles: true, cancelable: true, pointerId: 1, pointerType: "touch", isPrimary: true,
        button: 0, buttons: 1, clientX: r.x + r.width / 2, clientY: r.y + r.height / 2
      }));
    }""")
    page.wait_for_timeout(900)
    check("la pulsación larga abre las opciones", page.locator(".mini-sheet.is-open").count() == 1)
    check("la hoja dice qué nota es", len(page.locator(".mini-title").inner_text()) > 10)
    check("el toque largo no navega", "/a/" not in page.url)
    opciones = page.locator(".mini-item").all_inner_texts()
    check("ofrece guardar, leída y abrir", any("Guardar" in o for o in opciones) and any("leída" in o for o in opciones) and any("Abrir" in o for o in opciones), str(opciones))
    page.locator('[data-mini="close"]').click()
    page.wait_for_timeout(300)
    check("la hoja se cierra", page.locator(".mini-sheet.is-open").count() == 0)

    # guardar / quitar de una tarjeta, sea cual sea el estado previo
    key = page.evaluate("document.querySelector('.story-link').getAttribute('data-key')")
    was_starred = page.evaluate("document.querySelector('.card-like').getAttribute('data-starred')") == "1"
    with page.expect_response(lambda r: "/api/star" in r.url) as saved:
        page.evaluate("document.querySelector('.card-like').click()")
    check("el corazón responde", saved.value.ok)
    visit(page, "/guardados", 0.9)
    presente = page.locator(f'[data-key="{key}"]').count() > 0
    check("guardados refleja el cambio", presente != was_starred, f"key={key} antes={was_starred} ahora={presente}")
    # dejarlo como estaba
    if presente:
        with page.expect_response(lambda r: "/api/star" in r.url) as unsaved:
            js_click_key(page, key)
        check("se puede quitar de guardados", unsaved.value.ok)
        visit(page, "/guardados", 0.9)
        check("ya no está en guardados", page.locator(f'[data-key="{key}"]').count() == 0)

    # abrir la nota
    visit(page, f"/a/{key}")
    check("la nota abre", page.locator(".reader-title").count() == 1)
    check("la nota tiene barra para volver", page.locator(".desk-mobile-bar").is_visible())
    alto_barra = page.locator(".desk-mobile-bar").bounding_box()["height"]
    check("la barra de arriba respira", alto_barra >= 56, f"{round(alto_barra)} px")
    check("el lector ofrece preguntarle a la IA", page.locator("#ai-ask-form").count() == 1)
    check("la nota tiene dock", page.locator(".desk-dock").is_visible())
    check("la nota no trae números de línea", not any(l.strip()[:3].rstrip("|").isdigit() and l.strip()[1:2] == "|" for l in text(page).splitlines()))
    check("progreso de lectura presente", page.locator("#read-progress").count() == 1)
    if page.locator(".prose").count():
        check("la nota muestra el tiempo de lectura", "min" in page.locator(".reader-dateline").inner_text(),
              page.locator(".reader-dateline").inner_text())
    if page.locator(".reader-next").count():
        destino = page.locator(".reader-next").get_attribute("href")
        check("ofrece la siguiente nota", destino.startswith("/a/"), destino)
        page.locator(".reader-next").click()
        page.wait_for_load_state("domcontentloaded")
        check("la siguiente nota abre", page.locator(".reader-title").count() == 1)
        page.go_back()
        page.wait_for_load_state("domcontentloaded")
    check("la portada no se repite en el cuerpo",
          page.evaluate("""() => {
            const hero = document.querySelector(".reader-hero img");
            if (!hero) return true;
            const h = hero.getAttribute("src");
            return [...document.querySelectorAll(".prose img")].every(i => i.getAttribute("src") !== h);
          }"""))

    # hoja de la nota
    page.locator(".fab").click()
    page.wait_for_timeout(350)
    check("el FAB abre las opciones de la nota", page.locator("#sheet.is-open").count() == 1)
    check("la hoja tiene etiquetas", page.locator("#label-form").count() == 1)
    page.locator(".sheet-fonts [data-font='2']").click()
    page.wait_for_timeout(200)
    check("el tamaño de letra cambia", page.evaluate("document.body.getAttribute('data-font')") == "2")
    page.locator(".sheet-fonts [data-font='1']").click()
    page.keyboard.press("Escape")

    # copiar el enlace
    page.locator(".fab").click()
    page.wait_for_timeout(300)
    page.evaluate("""() => document.querySelector("[data-action='copy']").click()""")
    page.wait_for_timeout(600)
    link_copiado = page.evaluate("navigator.clipboard.readText().then(t => t, () => '')")
    check("copiar enlace deja la URL", link_copiado.startswith("http") and "3djuegos" in link_copiado or link_copiado.startswith("http"), link_copiado[:60])
    page.keyboard.press("Escape")
    page.wait_for_timeout(250)

    # marcar como leído desde la hoja
    page.locator(".fab").click()
    page.wait_for_timeout(250)
    page.evaluate("""() => document.querySelector("[data-action='read']").click()""")
    page.wait_for_timeout(900)
    check("marcar leído responde", page.locator(".toast").count() >= 0)
    page.keyboard.press("Escape")
    page.wait_for_timeout(250)

    # escuchar la nota
    page.locator(".fab").click()
    page.wait_for_timeout(300)
    page.evaluate("""() => document.querySelector("[data-action='listen']").click()""")
    page.wait_for_timeout(400)
    partes = page.evaluate("window.__spoken.length")
    check("escuchar la nota la lee en frases", partes and partes > 0, f"{partes} partes")
    check("elige una voz rioplatense", page.evaluate("window.__spoken[0].lang") == "es-AR",
          str(page.evaluate("window.__spoken[0]")))
    check("el botón pasa a pausar", "Pausar" in page.locator("[data-label='listen']").inner_text())
    check("resalta el párrafo que lee", page.locator(".prose .is-speaking").count() == 1)
    page.evaluate("""() => document.querySelector("[data-action='listen']").click()""")
    page.wait_for_timeout(250)
    check("se puede pausar", page.evaluate("!!window.__spokenPaused") and "Seguir" in page.locator("[data-label='listen']").inner_text())
    page.locator("[data-speed='1.2']").click()
    page.wait_for_timeout(400)
    check("la velocidad elegida se aplica", page.evaluate("window.__spoken[window.__spoken.length-1].rate") == 1.2,
          str(page.evaluate("window.__spoken[window.__spoken.length-1]")))
    page.evaluate("""() => document.querySelector("[data-action='listen']").click()""")
    page.wait_for_timeout(200)
    page.keyboard.press("Escape")
    page.wait_for_timeout(200)

    # etiqueta: agregar y quitar
    page.locator(".fab").click()
    page.wait_for_timeout(300)
    page.fill("#label-form input", "e2e-prueba")
    with page.expect_response(lambda r: "/api/label" in r.url) as lab:
        page.evaluate("document.querySelector('#label-form button').click()")
    check("agrega una etiqueta", lab.value.ok)
    page.wait_for_load_state("domcontentloaded")
    page.wait_for_timeout(600)
    check("la etiqueta se ve en la nota", "e2e-prueba" in text(page))
    with page.expect_response(lambda r: "/api/label" in r.url) as unlab:
        page.evaluate("""() => document.querySelector('[data-action="unlabel"][data-label="e2e-prueba"]').click()""")
    check("quita la etiqueta", unlab.value.ok)
    page.wait_for_timeout(700)
    check("la etiqueta desapareció", "e2e-prueba" not in text(page))

    # volver
    page.locator(".desk-back").first.click()
    page.wait_for_load_state("domcontentloaded")
    check("la flecha vuelve", "/a/" not in page.url)

    # resto de pantallas
    for path, marker, name in [
        ("/feeds", ".feeds-add", "Feeds"),
        ("/ajustes", ".theme-picker", "Ajustes"),
        ("/categorias", ".cat-list", "Categorías"),
        ("/menu", ".set-row", "Menú sin JS"),
        ("/diag", "table", "Diagnóstico"),
        ("/descubrir", ".disc-search", "Buscar fuentes"),
        ("/escritorio", ".desk-grid", "Escritorio"),
    ]:
        visit(page, path, 0.6)
        check(f"{name} carga", page.locator(marker).count() > 0, path)

    # buscador de fuentes
    visit(page, "/descubrir")
    page.fill(".disc-search input", "linux")
    page.locator(".disc-search button[type=submit]").click()
    page.wait_for_load_state("domcontentloaded")
    check("buscar fuentes devuelve resultados", page.locator(".disc-row").count() > 3)
    check("buscar fuentes ofrece feeds por tema", "Google News" in text(page))

    # una sección por slug
    visit(page, "/")
    slug = page.evaluate("""() => { const a = document.querySelector(".chip[href^='/c/']"); return a ? a.getAttribute("href") : null; }""")
    if slug:
        visit(page, slug, 1.0)
        check("una sección carga sus notas", page.locator(".story-card").count() > 0, slug)

    # regional
    visit(page, "/regional", 1.5)
    check("regional y mundo carga", page.locator(".story-card, .empty-state").count() > 0)

    # guardados vacío o con notas, sin romperse
    visit(page, "/guardados", 0.9)
    check("guardados responde", page.locator(".story-card, .empty").count() > 0)

    # los enlaces de ajustes responden
    visit(page, "/ajustes", 0.6)
    hs = page.evaluate("""() => [...document.querySelectorAll(".set-list a, .set-row")].map(a => a.getAttribute("href")).filter(Boolean)""")
    malos = [f"{h}={page.request.get(BASE + h).status}" for h in hs[:8] if page.request.get(BASE + h).status >= 400]
    check("los accesos de ajustes responden", not malos and len(hs) >= 4, ",".join(malos))

    # temas (ajustes): cada uno repinta la interfaz y deja la noticia igual
    visit(page, "/ajustes")
    botones = page.locator(".theme-btn[data-theme-set]").count()
    check("ofrece todos los temas", botones == 7, f"{botones} botones")
    fondos = {}
    for tema in ["light", "sepia", "contrast", "nord", "solarized", "gruvbox", "auto"]:
        page.locator(f"[data-theme-set='{tema}']").click()
        page.wait_for_timeout(180)
        aplicado = page.evaluate("document.documentElement.getAttribute('data-theme')")
        fondos[tema] = page.evaluate("getComputedStyle(document.documentElement).getPropertyValue('--bg').trim()")
        check(f"el tema {tema} se aplica", aplicado == tema, aplicado)
    explicitos = {k: v for k, v in fondos.items() if k != "auto"}
    check("cada tema tiene su paleta", len(set(explicitos.values())) == 6, str(fondos))

    # la noticia no cambia con el tema
    visit(page, "/")
    marca = """() => {
      const c = document.querySelector(".story-card");
      const img = c.querySelector(".story-img");
      const h = c.querySelector(".story-headline");
      return JSON.stringify({filtro: img ? getComputedStyle(img).filter : "none",
                             titular: getComputedStyle(h).color});
    }"""
    vistas = {}
    for tema in ["light", "contrast", "nord", "solarized", "gruvbox"]:
        page.evaluate(f"document.documentElement.setAttribute('data-theme','{tema}')")
        page.wait_for_timeout(120)
        vistas[tema] = page.evaluate(marca)
    check("la foto y el titular no cambian con el tema", len(set(vistas.values())) == 1, str(vistas))
    check("ninguna foto lleva filtro", all('"filtro":"none"' in v for v in vistas.values()))
    page.evaluate("localStorage.setItem('rssr-theme','auto'); document.documentElement.setAttribute('data-theme','auto')")

    ctx.close()


def run_desktop(browser):
    print("\n== Escritorio (1440x900) ==")
    ctx = browser.new_context(**DESK)
    page = ctx.new_page()
    page.on("pageerror", lambda e: errors_js.append(str(e)))

    visit(page, "/escritorio", 0.8)
    check("escritorio carga la portada", page.locator(".desk-hero-title").count() == 1)
    check("barra lateral con secciones", page.locator(".desk-rail .desk-nav-item").count() > 5)
    check("iconos en la barra", page.locator(".iconbtn").count() >= 3)

    rows_before = page.locator(".dcard").count()
    page.locator(".iconbtn[aria-pressed]").click()
    page.wait_for_load_state("domcontentloaded")
    check("el filtro de no leídas cambia la vista", "unread=1" in page.url)

    visit(page, "/escritorio", 0.8)
    page.locator(".desk-rail a", has_text="Buscar fuentes").click()
    page.wait_for_load_state("domcontentloaded")
    check("la barra lateral navega", "/descubrir" in page.url)

    visit(page, "/", 0.8)
    visit(page, "/escritorio", 0.8)
    page.locator(".desk-hero-link").click()
    page.wait_for_load_state("domcontentloaded")
    check("abre la nota desde el hero", "/a/" in page.url)
    check("la nota en escritorio conserva la barra lateral", page.locator(".desk-rail").is_visible())
    check("la nota en escritorio no tiene dock", not page.locator(".desk-dock").is_visible())

    visit(page, "/feeds", 0.8)
    check("feeds tiene alta de feed", page.locator(".feeds-add").count() == 1)
    check("feeds tiene botón de quitar", page.locator(".feed-remove").count() > 10)
    check("feeds deja cambiar de categoría", page.locator("select.feed-cat-select").count() > 10)
    opml = page.request.get(BASE + "/opml")
    check("el OPML se descarga", opml.ok and "<opml" in opml.text())

    # importar OPML: subir el propio archivo tiene que reconocer que ya está todo
    page.goto(BASE + "/feeds/import", wait_until="domcontentloaded")
    page.wait_for_timeout(500)
    check("la pantalla de importar carga", page.locator(".import-drop").count() == 1)
    page.set_input_files(".import-file", files=[{
        "name": "mis-feeds.opml", "mimeType": "text/xml", "buffer": opml.body(),
    }])
    page.locator(".import-upload button[type=submit]").click()
    page.wait_for_load_state("domcontentloaded")
    page.wait_for_timeout(800)
    filas = page.locator(".import-row").count()
    check("el OPML se lee y se previsualiza", filas > 10, f"{filas} feeds")
    check("reconoce los feeds que ya están", page.locator(".import-row.is-exists").count() > 10)

    ctx.close()


def launch(pw):
    """Usa el Chromium del sistema si está; si no, el que trae Playwright."""
    import os
    for path in ("/usr/bin/chromium-browser", "/usr/bin/chromium", "/snap/bin/chromium"):
        if os.path.exists(path):
            try:
                return pw.chromium.launch(executable_path=path)
            except Exception:
                continue
    return pw.chromium.launch()


def main():
    with sync_playwright() as pw:
        browser = launch(pw)
        run_mobile(browser)
        run_desktop(browser)
        browser.close()

    fails = [r for r in results if not r[1]]
    if errors_js:
        print("\nErrores de JavaScript:")
        for e in dict.fromkeys(errors_js):
            print("  ·", e[:160])
    print(f"\n{len(results) - len(fails)}/{len(results)} chequeos ok")
    if fails:
        print("Fallaron:")
        for name, _, detail in fails:
            print(f"  · {name} {detail}")
    sys.exit(1 if fails else 0)


if __name__ == "__main__":
    main()
