# Handoff — rediseño de portada (para hacker-agent y sre-agent)

Rama: `ui/portada-revista` · commit `0b24d4e` · imagen construida local como
`rssurrection:test` (no desplegada).

## Qué cambió

Front (CSS/JS/plantillas) y dos campos nuevos en el modelo de la vista:

- **Mosaico 2×2** que llena la pantalla (`internal/web/templates/cards.html`,
  `app.css`). Antes las tarjetas usaban `aspect-ratio` dentro de filas `1fr` y
  dejaban huecos de ~90 px; ahora estiran. Páginas de 1 a 4 tarjetas con clases
  `n-1`…`n-4`, sin `:has()`.
- **Chips de secciones** en la portada y **dock flotante** con 4 destinos
  (`home.html`). El dock es `position: fixed` con `backdrop-filter`.
- **Vidrio** solo en superficies que flotan sobre contenido: dock, hoja de
  opciones, FAB y barra del lector. El resto queda opaco.
- **Lector**: barra de progreso (`#read-progress`) y el FAB ahora abre la hoja
  de opciones; sin JS sigue navegando a la página de respaldo `/a/{key}/opciones`.
- Imágenes no prioritarias pasan a `loading="lazy"`.
- `app.env` agregado a `.gitignore` (tenía credenciales y **no** estaba
  ignorado: `.env.*` no matchea `app.env`).
- `internal/web/server.go` y `news.go`: campo `HasRegional` para decidir si se
  muestra el chip de Regional.

## Interfaz de escritorio

- Rutas nuevas: `GET /escritorio` y `GET /escritorio/guardados`. Plantillas
  propias (`layout-desk.html`, `escritorio.html`) registradas como página
  `escritorio`; no comparten armazón con la app móvil.
- `renderFeed` ahora delega en `renderFeedAs(..., tpl)`; el comportamiento de
  la app móvil no cambió.
- La barra lateral hace **una** llamada extra a `unread-count` por carga de
  página (sin caché). Si molesta, se cachea 30 s.
- `corto` y `fecha` son funciones de plantilla nuevas; `fechaLarga` evita las
  fechas en inglés que salían con `Format`.

## Funciones nuevas (Etapa 8)

- `POST /api/mark-all-read` `{scope: all|saved|category|feed, id}` →
  `mark-all-as-read` de FreshRSS. Marca en bloque: es la operación más
  destructiva de la app, por eso pide confirmación en el cliente.
- `POST /api/subscribe` `{url}` → `subscription/quickadd`. Solo http/https,
  validado antes de salir.
- `POST /api/unsubscribe` `{feed}` → `subscription/edit?ac=unsubscribe`.
- `POST /feeds/add` y `POST /feeds/remove` son las versiones sin JavaScript
  (formulario con `Origin` check y `data-confirm`).
- Los cuatro respetan `sameOrigin`, límite de body y códigos de error
  traducidos (`upstreamStatus`).
- `POST /api/label` `{key, label, on}` → `edit-tag` con
  `user/-/label/<nombre>`. Valida el nombre con la misma regla que los streams.
- Probado de punta a punta con un feed temporal: alta, marcar todo leído y
  baja, verificando que la cuenta quedara como estaba. Etiquetas probadas
  sobre una nota real (agregar, ver, quitar).

## Etapa 15: lector, voz y preguntas

- **Barra del lector**: el armazón de escritorio no tenía `viewport-fit=cover`,
  así que `env(safe-area-inset-top)` valía 0 y la barra quedaba pegada al borde
  en iOS. Ahora entra el inset y la barra tiene alto mínimo.
- **Regionales**: la lista pasa a Argentina y Córdoba (Clarín, La Nación,
  Perfil, Ámbito, Clarín Córdoba, Perfil Córdoba, Cba24N). Se configura con
  `RSSURRECTION_REGIONAL_FEEDS`.
- **Voz**: elige la mejor voz en español (es-AR > es-419 > es-US > es-MX >
  es-ES, prefiriendo locales y "premium"), lee por párrafos, resalta el que
  suena, permite pausar/seguir y tres velocidades.
- **IA**: `POST /api/ask` responde preguntas sobre la nota abierta
  (`ai.Ask`). El resumen y las preguntas devuelven el motivo real del fallo
  (`ai.StatusError`: sin saldo, clave inválida, límite) y Ajustes lo muestra.

## Lo que tomamos de Flipboard y de FreshRSS (Etapa 14)

Revisado el código de FreshRSS 1.30 (`app/Controllers`, `p/api/greader.php`) y
la app de Flipboard para ver qué faltaba. Lo sumado:

| Función | De dónde | Cómo quedó |
|---|---|---|
| Escuchar la nota | Flipboard (lectura en voz alta) | Botón en la hoja del lector, `speechSynthesis`, parte el texto en frases porque iOS corta las locuciones largas |
| Mover feed de categoría | FreshRSS (`subscription/edit` con `a=user/-/label/…`) | Selector en cada fila de `/feeds`; si la categoría no existe la crea FreshRSS |
| Exportar OPML | FreshRSS (`importExport`) | `GET /opml`, armado desde las suscripciones, agrupado por categoría, con `Content-Disposition` |
| Gesto entre notas, siguiente nota, atajos | Flipboard | Etapa 12 |

Pendiente / descartado a propósito:

- **Búsqueda de texto**: el endpoint GReader de FreshRSS no acepta búsqueda
  (sólo fechas y estados). Requiere sesión web, no el token de API.
- **Importar OPML**: se puede, pero implica dar de alta feed por feed; hay que
  hacerlo con vista previa para no duplicar.
- **Modo sin conexión**: se descartó porque el service worker se usa hoy como
  kill-switch para no pelear con la caché de Cloudflare.
- **Revistas de Flipboard**: en GReader las etiquetas de artículo y las
  categorías comparten espacio de nombres, así que una "revista" se confundiría
  con una categoría.

## Temas (Etapa 13)

- El tema pinta **solo la interfaz**: fondos, barras, dock, botones, tipografía
  y el lector. Las noticias no cambian: las fotos no llevan filtro (antes el
  sepia las teñía y el alto contraste las pasaba a gris), el velo sobre la foto
  es siempre negro y los titulares de las tarjetas son siempre blancos.
- Siete temas: Auto, Claro, Sepia, Alto contraste, **Nord**, **Solarized**
  (claro) y **Gruvbox** (oscuro). Los tres nuevos usan las paletas oficiales de
  esos proyectos, con contraste AA sobre su fondo.
- Cada botón del selector lleva una muestra del color de acento del tema.
- `scripts/e2e.py` verifica que la foto y el titular no cambien entre temas.

## Gestos y lectura continua (Etapa 12)

- **Deslizar de costado** en la vista de una por pantalla pasa a la nota
  siguiente (izquierda) o vuelve a la anterior (derecha), con la tarjeta
  siguiendo el dedo. En el mosaico el gesto sigue abriendo el menú, y en la
  primera nota el deslizamiento a la derecha también.
- **Siguiente nota** al final del lector: cada tarjeta conoce la que le sigue
  (`?n=`), así se lee de corrido sin volver a la portada.
- **Tiempo de lectura** estimado en la línea de datos (200 palabras por minuto).
- **Contador de no leídas** en el dock, con tope "999+". Los contadores de
  FreshRSS se cachean 45 s para no pedirlos en cada carga.
- **Atajos**: ↑↓ / espacio pasan de nota en la portada, ←→ en el lector
  (anterior / siguiente) y `s` guarda la nota.
- El aviso "Deslizá para pasar de nota" aparece una sola vez por dispositivo.

## Testing (Etapa 11)

- `scripts/verify.py`: 144 chequeos HTTP (rutas, estáticos, APIs, guards).
- `scripts/e2e.py`: 48 chequeos en Chromium real (iPhone 393 y escritorio
  1440), toca botones: dock, hoja de secciones, toggle de vistas, corazón,
  etiquetas, tipografía, temas, buscador, barra lateral.
- Necesita Playwright: `python3 -m venv .venv-e2e && ./.venv-e2e/bin/pip install playwright && ./.venv-e2e/bin/playwright install chromium`.
- `DropImage` saca del cuerpo la foto que ya se muestra como portada (los
  feeds la repiten y se veía dos veces la misma imagen).
- Bugs que encontró y quedaron corregidos: el armazón de escritorio no cargaba
  `app.js` (sin hojas, sin etiquetas, sin temas), `article.html` tenía números
  de línea pegados, las imágenes dentro del cuerpo no pasaban por el proxy
  (el CSP las bloqueaba) y los 404 de `og:image` rompían las tarjetas.

## Buscador de fuentes (Etapa 10)

- `GET /descubrir?q=` — catálogo embebido (`internal/discover/catalog.json`,
  70 feeds), búsqueda sin acentos y agrupada por categoría.
- Si `q` parece una dirección, `discover.Site` baja la página y busca
  `<link rel="alternate" type="application/rss+xml|atom+xml">`; si no hay,
  sondea `/feed`, `/rss`, `/rss.xml`, `/feed.xml`, `/atom.xml`, `/index.xml`.
- **Toda descarga usa `media.GuardedClient()`**: mismas reglas SSRF que el
  proxy (solo IPs públicas, sin credenciales en la URL, 512 KB y 12 s de tope).
- Los feeds por tema son URLs públicas de Google News y Bing News: no hay
  scraping ni API key.
- `subscription/quickadd` responde 200 aunque falle: ahora se lee el JSON y se
  devuelve error si `numResults` es 0.

## Proxy de imágenes con resize (Etapa 9)

- `/img?u=…&w=640&k=…`: el ancho viaja **firmado** (`Sign(raw + "|" + w)`), así
  que editar `w` a mano da 400. Solo se aceptan anchos de la lista blanca.
- `/img/og?u=…&w=640&k=…`: resuelve el `og:image` y redirige a la versión
  redimensionada.
- Límites: 36 MP por imagen decodificada (decompression bomb), 6 MiB de
  descarga, 1600 px de ancho máximo, nunca se agranda.
- Decodifica JPEG, PNG, GIF y WebP (`golang.org/x/image/webp`), re-encodea a
  JPEG q78 sobre fondo blanco (las PNG con transparencia no quedan negras).
- Caché en memoria por `raw` y por `raw|w`, TTL 6 h.
- Tests nuevos: `internal/media/resize_test.go` (escala, no agranda, rechaza
  basura, firma del ancho, manipulación del query).

## Para hacker-agent

Revisar, en este orden:

1. **`app.env`** — quedó fuera de git, pero el archivo existe en el working tree
   con `FRESHRSS_API_PASSWORD` y `RSSURRECTION_AI_API_KEY`. Confirmar que el
   `.gitignore` lo cubre y que no quedó en ningún commit del historial.
2. **Chequeo de `Origin`**: `sameOrigin()` en `star.go` permite requests **sin**
   header `Origin` (curl, clientes no-navegador). Los POST desde navegador
   siempre lo mandan, así que cubre CSRF de formulario, pero conviene decidir si
   se endurece (`Origin` obligatorio o `Sec-Fetch-Site`). No lo cambié.
3. **Cookies**: sesión `HttpOnly` + `SameSite=Lax` + `Secure` cuando
   `X-Forwarded-Proto: https`; la cookie de tamaño de letra es `HttpOnly: false`
   a propósito (la lee el JS).
4. **CSS nuevo**: nada de contenido dinámico interpolado en estilos; el dock y la
   hoja usan variables de tema. No hay `innerHTML` nuevo en `app.js`.
5. **Tests**: `python3 scripts/verify.py` (83 chequeos, incluye POST cross-origin
   rechazado) y `python3 scripts/verify_auth.py <base> <user> <pass>` (10
   chequeos de login, rate limit y cookie). Correr ambos contra una instancia
   local antes de dar el OK.

Resultado local: `gofmt` limpio, `go vet ./...` limpio, `go test -race ./...`
verde, `verify.py` 83/83, `verify_auth.py` 10/10.

## Para sre-agent

1. La imagen se reconstruye con `docker compose -f deploy/compose.prod.yaml up -d --build`
   (los estáticos van embebidos con `go:embed`: sin rebuild no hay cambio de CSS).
2. Cloudflare cachea agresivo y el token no puede purgar: el `AssetVer` de los
   assets se arma con el hash de build, así que un rebuild cambia la URL
   (`/static/app.css?v=…`). Verificar que el `?v=` cambió después del deploy.
3. Verificación post-deploy sin pasar por Cloudflare:
   `curl -fsS http://<ip-del-contenedor>:8080/healthz` desde dentro de la red
   `proxy`, y `curl -I https://rss.solisjavier.com.ar/static/app.css`.
4. El contenedor quedó sin cambios de seguridad: `read_only`, `cap_drop: ALL`,
   `no-new-privileges`, sin puertos publicados.
5. Si algo sale mal: volver a `main` (`git switch main`) y rebuild; el commit no
   toca migraciones ni variables de entorno nuevas.
