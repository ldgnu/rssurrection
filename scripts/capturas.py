#!/usr/bin/env python3
"""Saca las capturas que van en el README.

Uso: ./.venv-e2e/bin/python scripts/capturas.py [http://127.0.0.1:8099]

Necesita una instancia andando con datos. Escribe en docs/capturas/.
"""
import io
import os
import sys

from playwright.sync_api import sync_playwright
from PIL import Image

BASE = (sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8099").rstrip("/")
OUT = os.path.join(os.path.dirname(__file__), "..", "docs", "capturas")
IPHONE = {"viewport": {"width": 393, "height": 852}, "device_scale_factor": 2, "is_mobile": True, "has_touch": True}
DESK = {"viewport": {"width": 1440, "height": 900}}


def guardar(png, nombre, ancho=820):
    im = Image.open(io.BytesIO(png)).convert("RGB")
    if im.width > ancho:
        im = im.resize((ancho, round(im.height * ancho / im.width)), Image.LANCZOS)
    ruta = os.path.join(OUT, nombre)
    im.save(ruta, "JPEG", quality=82, optimize=True)
    print(f"{nombre}: {im.size[0]}x{im.size[1]} · {os.path.getsize(ruta) // 1024} KB")


def main():
    os.makedirs(OUT, exist_ok=True)
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        ctx = browser.new_context(**IPHONE)
        page = ctx.new_page()

        # portada, tema claro
        page.goto(BASE + "/", wait_until="domcontentloaded")
        page.evaluate("localStorage.setItem('rssr-theme','light')")
        page.reload(wait_until="domcontentloaded")
        page.wait_for_timeout(2600)
        guardar(page.screenshot(), "portada-clara.jpg")

        # portada, tema oscuro (el sistema pide oscuro y el tema está en auto)
        ctx.close()
        ctx = browser.new_context(**IPHONE, color_scheme="dark")
        page = ctx.new_page()
        page.goto(BASE + "/", wait_until="domcontentloaded")
        page.evaluate("localStorage.setItem('rssr-theme','auto')")
        page.reload(wait_until="domcontentloaded")
        page.wait_for_timeout(2400)
        guardar(page.screenshot(), "portada-oscura.jpg")

        # mosaico Fibonacci
        page.goto(BASE + "/?v=mosaic", wait_until="domcontentloaded")
        page.wait_for_timeout(2400)
        guardar(page.screenshot(), "mosaico-fibonacci.jpg")

        # lector
        page.goto(BASE + "/", wait_until="domcontentloaded")
        page.wait_for_timeout(1500)
        key = page.evaluate("document.querySelector('.story-link').getAttribute('data-key')")
        page.goto(BASE + f"/a/{key}", wait_until="domcontentloaded")
        page.wait_for_timeout(1800)
        guardar(page.screenshot(), "lector.jpg")

        # hoja de opciones de la nota (etiquetas, voz, tipografía)
        page.evaluate("document.querySelector('.fab').click()")
        page.wait_for_timeout(700)
        guardar(page.screenshot(), "opciones-nota.jpg")

        # ajustes con los temas
        page.goto(BASE + "/ajustes", wait_until="domcontentloaded")
        page.wait_for_timeout(900)
        guardar(page.screenshot(), "ajustes-temas.jpg")

        # buscar fuentes
        page.goto(BASE + "/descubrir?q=linux", wait_until="domcontentloaded")
        page.wait_for_timeout(1200)
        guardar(page.screenshot(), "buscar-fuentes.jpg")
        ctx.close()

        # escritorio
        ctx = browser.new_context(**DESK)
        page = ctx.new_page()
        page.goto(BASE + "/escritorio", wait_until="domcontentloaded")
        page.wait_for_timeout(2200)
        guardar(page.screenshot(), "escritorio.jpg", ancho=1180)

        # tema Nord en la portada de escritorio
        page.evaluate("localStorage.setItem('rssr-theme','nord')")
        page.reload(wait_until="domcontentloaded")
        page.wait_for_timeout(2000)
        guardar(page.screenshot(), "escritorio-nord.jpg", ancho=1180)
        ctx.close()
        browser.close()


if __name__ == "__main__":
    main()
