# RSSurrection

Interfaz editorial para una instalación existente de **FreshRSS**. No es un
agregador: los feeds, los artículos, los estados de lectura y los favoritos
viven en FreshRSS. RSSurrection es la capa de lectura.

> RSS isn't dead. The open web lives on.

## Es una web app, a propósito

Decidí que RSSurrection sea **una web app** y no una aplicación nativa: se abre
desde el navegador, se instala en la pantalla de inicio y se usa igual en el
iPhone, en Android, en la compu o en una tablet. No hay tienda de por medio, no
hay binarios que firmar ni permisos que pedir.

La razón es simple: **que lo pueda usar cualquiera**. Con una URL alcanza. El
mismo código corre en el servidor de cada uno, contra su propio FreshRSS, sin
depender de ninguna plataforma ni de una cuenta ajena.

## Capturas

Tomadas de una instancia real. El contenido es de medios públicos.

| Portada (claro) | Portada (oscuro) | Mosaico Fibonacci |
|---|---|---|
| ![Portada clara](docs/capturas/portada-clara.jpg) | ![Portada oscura](docs/capturas/portada-oscura.jpg) | ![Mosaico](docs/capturas/mosaico-fibonacci.jpg) |

| Lector | Opciones de la nota | Buscar fuentes |
|---|---|---|
| ![Lector](docs/capturas/lector.jpg) | ![Opciones](docs/capturas/opciones-nota.jpg) | ![Buscar fuentes](docs/capturas/buscar-fuentes.jpg) |

| Escritorio | Temas | Escritorio con tema Nord |
|---|---|---|
| ![Escritorio](docs/capturas/escritorio.jpg) | ![Ajustes](docs/capturas/ajustes-temas.jpg) | ![Escritorio Nord](docs/capturas/escritorio-nord.jpg) |

Las capturas se regeneran con `./.venv-e2e/bin/python scripts/capturas.py`.

## Qué hace

**Lectura**

- Portada a pantalla completa, una nota por vez, con la foto de fondo y el
  titular de revista.
- **Gestos**: deslizar a los costados pasa de nota (la tarjeta sigue el dedo),
  deslizar hacia abajo la marca como leída y **mantener pulsado** abre las
  opciones de esa nota (guardar, marcar leída, abrir) sin entrar. En el mosaico
  el gesto horizontal abre el menú; desde el tope, el tirón actualiza.
- **Mosaico Fibonacci** opt-in con el botón de grilla: una nota alta (61.8%) y
  dos apiladas (38.2%), la misma proporción en el teléfono y en la compu.
- **Siguiente nota** al terminar un artículo: cada tarjeta conoce la que sigue,
  así se lee de corrido sin volver a la portada.
- Lector con tipografía de diario, contenido saneado, progreso de lectura,
  tiempo estimado y link al original.
- **Escuchar la nota**: lectura en voz alta con la mejor voz en español que
  tenga el equipo (prioriza rioplatense y las vocales "premium"), resalta el
  párrafo que suena, se puede pausar y elegir velocidad (lenta / normal /
  rápida).
- **Preguntale a la nota**: un campo en el lector para preguntar sobre lo que
  estás leyendo; la IA responde sólo con lo que dice el texto y avisa si no
  está. Usa el mismo proveedor que el resumen.
- Guardados, secciones por categoría, etiquetas por nota, y "marcar todo
  leído" por sección.

**Gestión**

- **Feeds**: agregar por URL, renombrar, **mover de categoría** y quitar, con
  iconos en lugar de texto.
- **OPML**: exportar en `/opml` (agrupado por categoría, sirve de backup) e
  **importar** en `/feeds/import` con vista previa: marca qué feeds ya tenés,
  deja elegir cuáles sumar y los deja en su categoría.
- **Buscar fuentes** en `/descubrir`: catálogo curado por tema,
  autodescubrimiento del feed de cualquier sitio que pegues y feeds armados con
  un tema (Google News o Bing News).
- Resumen "de qué trata" con IA, sin spoilers (opcional). Si el proveedor falla
  (por ejemplo, sin saldo), el bloque queda y explica el motivo en vez de
  desaparecer; Ajustes muestra el estado.

**Interfaz**

- **Siete temas**: Auto, Claro, Sepia, Alto contraste, **Nord**, **Solarized** y
  **Gruvbox**. El tema pinta solo la interfaz: las fotos de las noticias no se
  filtran ni se tiñen.
- **Vista de escritorio** en `/escritorio`: barra lateral con contadores de no
  leídos, nota destacada y grilla de tres columnas. La app móvil queda en `/`.
- PWA instalable, con vidrio esmerilado solo en lo que flota (dock, hoja de
  opciones, botón de la nota).
- Las fotos pasan por un proxy que las redimensiona y firma (800 px en
  tarjetas, 1440 en la portada de la nota) y las cachea una semana: la primera
  pantalla bajó de ~3,4 MB a menos de 100 KB. Si una foto no existe, la tarjeta
  se vuelve tipográfica; si es más chica que la pantalla, se muestra entera
  sobre un fondo desenfocado en vez de estirarse.

## Requisitos

- Go 1.27 (o Docker).
- Una instancia de FreshRSS con la API habilitada y una contraseña de API
  (Perfil → API).

## Arranque rápido

```sh
cp .env.example .env
$EDITOR .env          # FRESHRSS_BASE_URL, FRESHRSS_USER, FRESHRSS_API_PASSWORD
docker compose up -d --build
curl -fsS localhost:8080/healthz
```

En desarrollo, sin Docker:

```sh
set -a; . ./.env; set +a
go run ./cmd/rssurrection
```

Para usarlo desde el teléfono: abrí la URL en Safari o Chrome y "Agregar a la
pantalla de inicio". Queda a pantalla completa, sin barra del navegador.

## Variables

| Variable | Default | Para qué |
|---|---|---|
| `FRESHRSS_BASE_URL` | — | Host, subpath o URL completa del API. Se normaliza a `/api/greader.php`. |
| `FRESHRSS_USER` | — | Usuario de FreshRSS. |
| `FRESHRSS_API_PASSWORD` | — | Contraseña **de API**, no la del login. |
| `RSSURRECTION_AUTH_USER` | — | Usuario para entrar a la app. Vacío = sin login. |
| `RSSURRECTION_AUTH_PASSWORD` | — | Clave para entrar a la app. Vacío = sin login. |
| `RSSURRECTION_LISTEN_ADDR` | `:8080` | Dirección de escucha. |
| `RSSURRECTION_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `RSSURRECTION_SIGNING_SECRET` | derivado | Firma las URLs del proxy de imágenes. |
| `FRESHRSS_TIMEOUT` | `10s` | Timeout por request al API. |
| `FRESHRSS_MAX_RESPONSE_BYTES` | `8 MiB` | Límite de respuesta. |
| `RSSURRECTION_AI_BASE_URL` | — | Endpoint OpenAI-compatible. |
| `RSSURRECTION_AI_MODEL` | — | Modelo para el resumen. |
| `RSSURRECTION_AI_API_KEY` | — | Clave del modelo. Sin clave, no hay resumen. |
| `RSSURRECTION_REGIONAL_FEEDS` | lista AR | `Nombre|URL,...` o `none`. |

## Pruebas

```sh
gofmt -l . && go vet ./... && go test ./... && go test -race ./...

# HTTP y contratos, sin navegador
python3 scripts/verify.py http://127.0.0.1:8099

# Navegador real: recorre pantallas y toca los botones
./.venv-e2e/bin/python scripts/e2e.py http://127.0.0.1:8099
```

`verify.py` cubre 152 chequeos (rutas, estáticos, APIs, guards, OPML, imágenes
firmadas); `e2e.py` cubre 77 en Chromium a 393 y 1440 px, incluidos los gestos,
las etiquetas, la voz, los siete temas y que la noticia no cambie con el tema.

## Seguridad

- Las credenciales solo existen en el entorno del proceso. Nunca llegan al
  navegador, a los logs ni al repositorio.
- Todas las escrituras son `POST`, con chequeo de `Origin` y body limitado.
- Las imágenes y las páginas de terceros pasan por un proxy con URLs firmadas
  y bloqueo de IPs privadas (SSRF).
- El contenedor corre sin privilegios, con `read_only` y `cap_drop: ALL`.
- Con `RSSURRECTION_AUTH_USER` y `RSSURRECTION_AUTH_PASSWORD` la app pide login
  (sesión con cookie firmada y límite de intentos). Para exponerla a Internet
  hace falta, además, TLS.

## Estado

Etapas 0 a 14 completas. Ver `PLAN.md` y `docs/handoff-ui-portada.md`.

Pendiente: búsqueda de texto completa (la API GReader de FreshRSS no acepta
`search`) y modo sin conexión.
