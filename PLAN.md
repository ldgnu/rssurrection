# PLAN — RSSurrection

## Hecho

- **Etapa 0** — investigación del API Google Reader sobre el código de FreshRSS
  y una instancia real. Hallazgos en `docs/freshrss-api.md`.
- **Etapa 1** — binario Go, `net/http`, plantillas embebidas, configuración
  validada, `/healthz`, `/readyz`, Dockerfile multi-stage, compose.
- **Etapa 2** — cliente FreshRSS completo (`internal/freshrss`) con tests:
  login, renovación ante 401, streams, `items/ids`, `edit-tag`, timeouts,
  límite de respuesta, errores tipados, IDs hex↔decimal.
- **Etapa 3** — portada, categorías, lector, guardados, favoritos y leído
  reales contra FreshRSS, estados vacíos y de error.
- **Etapa 4 (parcial)** — PWA instalable, manifest, iconos, service worker,
  modo oscuro, temas, gestos, navegación inferior.
- **Etapa 5 (parcial)** — proxy de imágenes y `og:image` con guarda SSRF,
  saneador de HTML, límites de body, `Origin` check, tests.
- **Etapa 6** — rediseño de portada al estilo de una app de revista:
  mosaico 2×2 que llena la pantalla sin huecos, chips de secciones siempre a
  mano, dock flotante con vidrio (portada, secciones, guardados, ajustes),
  tarjetas de papel cuando la nota no trae foto, progreso de lectura en el
  lector y la hoja de opciones de la nota accesible desde el FAB (antes solo
  existía la página de respaldo sin JavaScript). Verificado con
  `scripts/verify.py` (83 chequeos) y `scripts/verify_auth.py` (10).

- **Etapa 7** — interfaz propia para navegador en `/escritorio`: barra lateral
  con secciones y contadores de no leídos reales, portada con nota destacada,
  grilla de tres columnas, fechas en español y lector en columna de revista.
  Es una plantilla y un armazón aparte (`layout-desk.html` + `escritorio.html`);
  la app móvil sigue igual. `scripts/verify.py` cubre las dos vistas.

- **Etapa 8** — funciones que faltaban de FreshRSS y armazón único:
  `mark-all-as-read` (todo, sección o feed), alta y baja de feeds por URL
  (`subscription/quickadd` y `subscription/edit`), botones de icono en la barra
  de la portada, y el lector movido al armazón de escritorio (barra lateral o
  dock según el ancho). `feeds`, `ajustes` y `categorias` también viven dentro
  del armazón. `verify.py`: 113 chequeos.

- **Etapa 9** — portadas livianas: el proxy redimensiona a anchos fijos
  (320/480/640/800/1000/1200/1600), firma el ancho, comprime a JPEG q78 y
  decodifica WebP. Las imágenes de `og:image` (a veces de 1 MB) también pasan
  por el resize. Medido: primera pantalla de 3.4 MB a ~79 KB.

- **Etapa 14** — rendimiento: caché en memoria delante de FreshRSS (`cache.go`) con TTL + **stale-while-revalidate**,
  deduplicación de llamadas concurrentes, parcheo en sitio para leída/estrella (auto-leída no enfría la portada),
  invalidación total en cambios estructurales e `ItemIDs` cacheado. Portada/sección/escritorio piden stream,
  secciones, unread y diag en paralelo. `cachedDiag` pasó a SWR. Tests de caché con `-race`.
- **Etapa 13** — tema persistente en el servidor (`/api/theme`, guardado en `STATE_PATH` junto al
  read-log): queda fijo en todos los dispositivos y al abrir, sin seguir al sistema; `data-theme`
  y `theme-color` salen del HTML; `color-scheme` explícito por tema.
- **Etapa 12** — portadas sin recortes (`object-fit: contain` + fondo desenfocado `.story-fill`),
  lector con **nota completa automática** (`fulltext.go`: si el feed trae <1400 chars baja el
  artículo original y extrae los párrafos, con cache 30 min) y **memoria de posición** por
  sección/pestaña en `sessionStorage` (`rssr-pos:<url>`), incluyendo el botón Volver del lector.
- **Etapa 11** — inspirado en Flit: triage con deslizamientos (→ **para después**,
  ← **descartar**, con etiquetas al arrastrar y **Deshacer**), notas personales
  por tarjeta (pulsación larga), **palabras bloqueadas** para saltar títulos en
  la portada, atajos de teclado (`s` guardar, `e` descartar, `o`/Enter abrir) y
  toast visible con botón de acción. Todo lo nuevo se guarda en `localStorage`
  y se puede apagar desde Ajustes → Reglas.
- **Etapa 10** — buscador de fuentes: catálogo `internal/discover/catalog.json`
  (70 feeds verificados con `scripts/check_catalog.py`), autodescubrimiento por
  `<link rel="alternate">` y sondeo de rutas típicas, y feeds por tema.
  La descarga usa el cliente con guarda SSRF del proxy de imágenes.
- **Etapa 15** — preferencias del lector sincronizadas entre dispositivos
  (`/api/prefs` + `prefs.go`): notas, palabras bloqueadas y gestos (triage) se
  guardan en el mismo JSON de `STATE_PATH` que el read-log y el tema, con POST
  parcial, sanitizado y `sameOrigin`, tope de 256 KB. El HTML embebe las prefs
  en `<script id="rssr-prefs">` para pintar sin parpadeo; `app.js` espeja a
  `localStorage` y, si el servidor no tenía nada, migra lo local una vez.
  Pruebas en `prefs_test.go`; verificado en vivo (persistencia, merge parcial,
  cross-origin 403, latencia GET ~120 ms por Cloudflare).
- **Etapa 16** — buscador global de notas (`search.go`): índice liviano en
  memoria con título/fuente/texto normalizado sin acentos, persistido en
  `search-index.json` junto al `STATE_PATH` y refrescado de forma incremental
  contra el reading-list de FreshRSS (la API GReader ignora `search`).
  `/api/search?q=` alimenta el desplegable instantáneo (debounce 180 ms) en la
  barra superior de portada, guardados y escritorio; Enter va a `/buscar?q=`
  con los resultados como portada. Input `font-size: 1rem` para que iOS no
  haga zoom al enfocar. Pruebas en `search_test.go`.

- **Etapa 17** — "Resumen IA" de un toque desde la tarjeta: botón en el
  mini-sheet de pulsación larga que llama a `/api/summary` con estado de carga
  y muestra el resumen en el mismo sheet; caché por key en `localStorage`
  (`rssr-summary:<key>`, TTL 7 días) que el lector reutiliza al abrir la nota
  sin esperar a la IA. Nota demasiado corta devuelve 422 con mensaje claro
  (`ai.ErrTooShort`) y no ensucia el estado de error del proveedor; errores de
  resumen/pregunta con 422 para que Cloudflare no tape el mensaje. Pruebas en
  `summary_test.go`.

- **Etapa 18** — "Compartir cita como imagen": botón en el lector y en el
  mini-sheet de la tarjeta que dibuja en `<canvas>` una tarjeta PNG 1080×1080
  con la marca RSSurrection, la cita (texto seleccionado en el lector, si hay;
  si no, el título), la fuente y la fecha. Tamaño de letra adaptativo (74→36 px,
  hasta 8 líneas) y recorte con elipsis a 260 caracteres. Comparte el archivo por
  `navigator.share({files})` (AirDrop/WhatsApp en iOS) y, si el navegador no
  soporta archivos, lo descarga. En el lector la selección se recuerda en
  `selectionchange` porque en iOS tocar el botón colapsa el texto. Verificado
  con Playwright sobre el `app.js` real (ambos caminos: hoja del lector y
  mini-sheet): PNG `image/png` 1080×1080, ~1 MB, 130–210 ms, sin errores de
  página.
- **Etapa 19** — "Atajos de app y badge dinámico": el manifest suma `shortcuts`
  (No leídos `/?unread=1`, Para después `/guardados`, Aleatoria `/aleatoria`), y
  el badge del ícono instalado usa `navigator.setAppBadge`/`clearAppBadge` con
  la cuenta de no leídos. El total viaja en `body[data-unread]` (sólo en las
  páginas que lo calculan, `UnreadKnown`) y `app.js` lo ajusta al marcar
  leída/no leída (lector, auto-leída al scrollear, triage con deshacer,
  mini-sheet, marcar todo). `/aleatoria` pide hasta 100 ids sin leer al azar
  (lectura de ids con `OnlyUnread`) y redirige a `/a/{key}`; si no hay nada o
  FreshRSS falla cae a `/?unread=1`. El caché de `ItemIDs` ahora guarda los
  refs reales (antes devolvía sólo el conteo) para que los atajos funcionen
  también con caché caliente.

## Pendiente

- Autenticación propia (cookie `HttpOnly`, `SameSite`, CSRF) antes de exponer
  el servicio a Internet.
- Persistencia del caché de resúmenes y del orden de categorías entre
  dispositivos.
- Pruebas de carga y perfilado de memoria.
- Documento de despliegue en VPS con proxy inverso, backup y rollback.

## Decisiones

- **Sin base de datos.** FreshRSS es la fuente de verdad. El estado propio
  (tema, orden, tamaño de mosaico) vive en `localStorage`.
- **Sin framework de frontend.** HTML del servidor, CSS propio, JS mínimo.
- **Proxy de medios obligatorio**: sin él hay mixed content, hotlink y fuga de
  referrer.
- **Regionales fuera de FreshRSS** mientras no se importen como feeds; si se
  importan, la sección se elimina.
