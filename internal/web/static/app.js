/* RSSurrection — UI y gestos. Cada bloque se inicializa aislado: si uno
   falla, el resto sigue funcionando. */
(function () {
  'use strict';

  function safe(name, fn) {
    try { fn(); } catch (err) {
      if (window.console && console.error) console.error('[rssurrection] ' + name + ':', err);
    }
  }

  // e.target puede ser document o un nodo de texto: sin closest, sin drama.
  function closestOf(e, sel) {
    var t = e && e.target;
    return t && typeof t.closest === 'function' ? t.closest(sel) : null;
  }

  function $(sel, root) { return (root || document).querySelector(sel); }
  function $$(sel, root) { return Array.prototype.slice.call((root || document).querySelectorAll(sel)); }

  // El modo lo resuelve el servidor y lo deja en <body data-modo>. Todo lo que
  // se apaga en calmo cuelga de acá para no preguntarlo en diez lugares.
  function calmMode() { return document.body.getAttribute('data-modo') === 'calmado'; }

  /* ---------- toast ---------- */
  var toastEl = null, toastTimer = 0;
  function toast(msg, actionLabel, actionFn) {
    try {
      if (!toastEl) {
        toastEl = document.createElement('div');
        toastEl.className = 'toast';
        toastEl.setAttribute('role', 'status');
        document.body.appendChild(toastEl);
      }
      toastEl.textContent = '';
      var span = document.createElement('span');
      span.textContent = msg;
      toastEl.appendChild(span);
      if (actionLabel && typeof actionFn === 'function') {
        var btn = document.createElement('button');
        btn.type = 'button';
        btn.className = 'toast-action';
        btn.textContent = actionLabel;
        btn.addEventListener('click', function (ev) {
          ev.preventDefault();
          ev.stopPropagation();
          toastEl.classList.remove('is-visible');
          actionFn();
        });
        toastEl.appendChild(btn);
      }
      toastEl.classList.add('is-visible');
      window.clearTimeout(toastTimer);
      toastTimer = window.setTimeout(function () { toastEl.classList.remove('is-visible'); },
        actionLabel ? 5200 : 1800);
    } catch (e) { /* nunca romper por un toast */ }
  }

  /* ---------- badge de la app (PWA) ----------
     navigator.setAppBadge existe en Chrome/Edge instalados y Safari iOS 16.4+;
     si no está, no pasa nada. El total viene del servidor en body[data-unread]
     y se ajusta localmente cada vez que se marca leída o no leída. */
  var unreadBadge = (function () {
    var raw = document.body.getAttribute('data-unread');
    if (raw === null) return null;
    var n = parseInt(raw, 10);
    return isNaN(n) ? null : n;
  })();
  function appBadge(delta) {
    if (unreadBadge === null) return;
    unreadBadge = Math.max(0, unreadBadge + (delta || 0));
    try {
      if (typeof navigator.setAppBadge !== 'function') return;
      if (unreadBadge > 0) navigator.setAppBadge(unreadBadge);
      else if (typeof navigator.clearAppBadge === 'function') navigator.clearAppBadge();
    } catch (e) {}
  }
  safe('app-badge', function () {
    if (unreadBadge === null) return;
    appBadge(0);
  });

  /* ---------- caché local de resúmenes IA ----------
     El servidor ya guarda el resumen 7 días, pero el punto del pedido es no
     esperar: pedir el resumen desde la tarjeta lo deja acá y el lector lo
     muestra al instante al abrir la nota. */
  var SUMMARY_TTL = 7 * 24 * 60 * 60 * 1000;
  function summaryCacheGet(key) {
    if (!key) return '';
    try {
      var raw = localStorage.getItem('rssr-summary:' + key);
      if (!raw) return '';
      var o = JSON.parse(raw);
      if (o && typeof o.text === 'string' && o.text && (Date.now() - (o.at || 0)) < SUMMARY_TTL) return o.text;
    } catch (e) {}
    return '';
  }
  function summaryCachePut(key, text) {
    if (!key || !text) return;
    try { localStorage.setItem('rssr-summary:' + key, JSON.stringify({ text: text, at: Date.now() })); } catch (e) {}
  }
  function fetchSummary(key) {
    return fetch('/api/summary', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key: key })
    }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (d) {
        return { ok: r.ok, data: d };
      });
    });
  }

  /* ---------- preferencias del lector (servidor + localStorage) ----------
     El servidor manda las prefs en <script id="rssr-prefs"> (STATE_PATH); se
     espejan en localStorage para que el arranque no dependa de la red. Si el
     servidor no tiene nada guardado (instalación vieja), se sube lo local. */
  var prefs = (function () {
    var el = document.getElementById('rssr-prefs');
    if (!el) return null;
    try {
      var p = JSON.parse(el.textContent || '{}');
      if (!p || typeof p !== 'object') return null;
      p.notes = p.notes || {};
      p.block = Array.isArray(p.block) ? p.block : [];
      return p;
    } catch (e) { return null; }
  })();
  function pushPrefs(patch) {
    if (!prefs) return;
    prefs.stored = true;
    fetch('/api/prefs', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(patch)
    }).then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
      .then(function (saved) {
        if (saved && typeof saved === 'object') {
          prefs.notes = saved.notes || {};
          prefs.block = Array.isArray(saved.block) ? saved.block : [];
          prefs.triage = !!saved.triage;
        }
      }).catch(function () { /* queda localStorage */ });
  }
  safe('prefs-sync', function () {
    if (!prefs) return;
    if (prefs.stored) {
      try {
        localStorage.setItem('rssr-triage', prefs.triage ? '1' : '0');
        localStorage.setItem('rssr-block', JSON.stringify(prefs.block || []));
        var quitar = [], k, i;
        for (i = 0; i < localStorage.length; i++) {
          k = localStorage.key(i);
          if (k && k.indexOf('rssr-note:') === 0 && !(k.slice(10) in prefs.notes)) quitar.push(k);
        }
        quitar.forEach(function (key) { localStorage.removeItem(key); });
        Object.keys(prefs.notes).forEach(function (key) {
          localStorage.setItem('rssr-note:' + key, prefs.notes[key]);
        });
      } catch (e) {}
      return;
    }
    // migración: no había nada en el servidor, subir lo que haya local
    var notes = {}, block = [], tri = true;
    try {
      for (var j = 0; j < localStorage.length; j++) {
        var key = localStorage.key(j);
        if (key && key.indexOf('rssr-note:') === 0) notes[key.slice(10)] = localStorage.getItem(key) || '';
      }
      block = JSON.parse(localStorage.getItem('rssr-block') || '[]') || [];
      if (!Array.isArray(block)) block = [];
      tri = localStorage.getItem('rssr-triage') !== '0';
    } catch (e) {}
    prefs.notes = notes; prefs.block = block; prefs.triage = tri;
    pushPrefs({ notes: notes, block: block, triage: tri });
  });

  /* ---------- reglas del lector (localStorage / prefs) ---------- */
  function triageEnabled() {
    if (prefs && typeof prefs.triage === 'boolean') return prefs.triage;
    try { return localStorage.getItem('rssr-triage') !== '0'; } catch (e) { return true; }
  }
  function blockedWords() {
    if (prefs && Array.isArray(prefs.block)) {
      return prefs.block.map(function (w) { return String(w).trim().toLowerCase(); })
        .filter(function (w) { return w.length > 1; });
    }
    try {
      var raw = JSON.parse(localStorage.getItem('rssr-block') || '[]');
      return (Array.isArray(raw) ? raw : []).map(function (w) { return String(w).trim().toLowerCase(); })
        .filter(function (w) { return w.length > 1; });
    } catch (e) { return []; }
  }
  function applyBlocked(root) {
    var words = blockedWords();
    if (!words.length) return;
    $$('.story-card:not(.story-end)', root || document).forEach(function (card) {
      var t = (card.getAttribute('data-title') || (card.querySelector('[data-title]') || card).getAttribute('data-title') || '').toLowerCase();
      if (!t) {
        var h = card.querySelector('.story-headline');
        t = h ? h.textContent.toLowerCase() : '';
      }
      var hit = words.some(function (w) { return t.indexOf(w) !== -1; });
      card.classList.toggle('is-blocked', hit);
    });
  }

  function copyText(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { toast('Link copiado'); },
        function () { toast('No se pudo copiar'); });
      return;
    }
    window.prompt('Copiá el link', text);
  }

  function shareData(data) {
    if (navigator.share) { navigator.share(data).catch(function () {}); return; }
    copyText(data.url);
  }

  /* ---------- cita como imagen (canvas, estilo Flit) ---------- */
  var lastQuoteSelection = '';

  function cutText(s, n) {
    s = String(s || '').replace(/\s+/g, ' ').trim();
    return s.length > n ? s.slice(0, n - 1).replace(/\s+\S*$/, '') + '…' : s;
  }

  function hostOf(url) {
    try { return new URL(url, location.href).hostname.replace(/^www\./, ''); } catch (e) { return ''; }
  }

  function wrapCanvasLines(g, text, maxWidth) {
    var words = String(text || '').split(/\s+/).filter(Boolean);
    var lines = [], line = '';
    for (var i = 0; i < words.length; i++) {
      var probe = line ? line + ' ' + words[i] : words[i];
      if (line && g.measureText(probe).width > maxWidth) { lines.push(line); line = words[i]; }
      else line = probe;
    }
    if (line) lines.push(line);
    return lines;
  }

  // recordar la última selección: en iOS tocar el botón colapsa el texto
  function rememberQuoteSelection() {
    var s = '';
    try {
      var sel = window.getSelection();
      if (sel && !sel.isCollapsed) s = String(sel).trim();
    } catch (e) {}
    if (s.length >= 12) lastQuoteSelection = s;
  }

  function currentQuote() {
    var s = '';
    try {
      var sel = window.getSelection();
      if (sel && !sel.isCollapsed) s = String(sel).trim();
    } catch (e) {}
    return cutText(s || lastQuoteSelection, 260);
  }

  // shareQuoteImage dibuja una tarjeta 1080x1080 con la cita, la fuente, la
  // fecha y la marca, y la comparte (AirDrop/WhatsApp) o la descarga.
  function shareQuoteImage(opts) {
    opts = opts || {};
    var quote = cutText(opts.quote || opts.title || '', 260);
    if (!quote) { toast('No hay texto para compartir'); return; }
    var W = 1080, H = 1080;
    var canvas = document.createElement('canvas');
    canvas.width = W; canvas.height = H;
    var g = canvas.getContext('2d');
    if (!g) { toast('No se pudo generar la imagen'); return; }
    var ink = '#f5ede2', soft = '#b9a794', accent = '#e28a68';
    var serif = 'Georgia, "Times New Roman", serif';
    var sans = '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif';

    // fondo oscuro + halo accent
    g.fillStyle = '#17130f';
    g.fillRect(0, 0, W, H);
    var grad = g.createRadialGradient(W * 0.88, H * 0.06, 20, W * 0.88, H * 0.06, W * 1.05);
    grad.addColorStop(0, 'rgba(226,138,104,.24)');
    grad.addColorStop(1, 'rgba(226,138,104,0)');
    g.fillStyle = grad;
    g.fillRect(0, 0, W, H);
    g.fillStyle = accent;
    g.fillRect(0, 0, W, 10);

    var pad = 96;

    // marca
    g.fillStyle = accent;
    g.beginPath();
    g.arc(pad + 13, pad + 6, 13, 0, Math.PI * 2);
    g.fill();
    g.fillStyle = ink;
    g.font = '600 40px ' + serif;
    g.textBaseline = 'middle';
    g.fillText('RSSurrection', pad + 42, pad + 8);

    // cita: tamaño adaptativo (baja hasta entrar en 8 líneas / 640 px)
    var maxW = W - pad * 2;
    var sizes = [74, 66, 58, 52, 46, 40, 36];
    var size = 36, lines = [], lh = 0, blockH = 0;
    for (var i = 0; i < sizes.length; i++) {
      size = sizes[i];
      g.font = 'italic ' + size + 'px ' + serif;
      lines = wrapCanvasLines(g, '“' + quote + '”', maxW);
      lh = Math.round(size * 1.34);
      blockH = lines.length * lh;
      if (lines.length <= 8 && blockH <= 640) break;
    }
    if (lines.length > 8) {
      lines = lines.slice(0, 8);
      lines[7] = cutText(lines[7] + ' …', 60);
      blockH = lines.length * lh;
    }
    var areaTop = 200, areaBottom = 840;
    var top = areaTop + Math.max(0, (areaBottom - areaTop - blockH) / 2);
    g.font = 'italic ' + size + 'px ' + serif;
    g.fillStyle = ink;
    for (var k = 0; k < lines.length; k++) g.fillText(lines[k], pad, top + k * lh + lh / 2);

    // pie: fuente, fecha y dominio
    var fy = H - 200;
    g.strokeStyle = 'rgba(245,237,226,.22)';
    g.lineWidth = 2;
    g.beginPath();
    g.moveTo(pad, fy);
    g.lineTo(W - pad, fy);
    g.stroke();
    var source = cutText(opts.source || hostOf(opts.url || ''), 40);
    g.font = '600 32px ' + sans;
    g.fillStyle = accent;
    g.fillText(source, pad, fy + 56);
    g.font = '400 28px ' + sans;
    g.fillStyle = soft;
    g.fillText(cutText(opts.date || '', 44), pad, fy + 108);
    g.textAlign = 'right';
    g.font = '400 26px ' + sans;
    g.fillText(opts.site || 'rss.solisjavier.com.ar', W - pad, fy + 56);
    g.textAlign = 'left';

    canvas.toBlob(function (blob) {
      if (!blob) { toast('No se pudo generar la imagen'); return; }
      var name = 'rssurrection-cita-' + Date.now() + '.png';
      var file = null;
      try { file = new File([blob], name, { type: 'image/png' }); } catch (e) {}
      var canShareFiles = false;
      try { canShareFiles = !!(file && navigator.share && navigator.canShare && navigator.canShare({ files: [file] })); } catch (e) {}
      if (canShareFiles) {
        navigator.share({ files: [file], title: opts.title || 'RSSurrection', text: opts.title || '' })
          .catch(function () {});
        return;
      }
      try {
        var url = URL.createObjectURL(blob);
        var a = document.createElement('a');
        a.href = url;
        a.download = name;
        a.rel = 'noopener';
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        setTimeout(function () { URL.revokeObjectURL(url); }, 10000);
        toast('Imagen de la cita descargada');
      } catch (e) {
        toast('No se pudo compartir la imagen');
      }
    }, 'image/png');
  }

  safe('quote-card', function () {
    document.addEventListener('selectionchange', rememberQuoteSelection);
  });

  /* ---------- hoja de opciones (portada y lector) ---------- */
  safe('sheet', function () {
    var sheet = $('#sheet');
    var backdrop = $('#sheet-backdrop');
    if (!sheet) return;
    var openers = $$('[data-action="open-sheet"], #actions-btn, #menu-fab');

    function open() {
      sheet.classList.add('is-open');
      sheet.setAttribute('aria-hidden', 'false');
      if (backdrop) backdrop.classList.add('is-open');
      openers.forEach(function (b) { b.setAttribute('aria-expanded', 'true'); });
    }
    function close() {
      sheet.classList.remove('is-open');
      sheet.setAttribute('aria-hidden', 'true');
      if (backdrop) backdrop.classList.remove('is-open');
      openers.forEach(function (b) { b.setAttribute('aria-expanded', 'false'); });
    }

    openers.forEach(function (btn) {
      btn.addEventListener('click', function (e) { e.preventDefault(); open(); });
    });
    if (backdrop) backdrop.addEventListener('click', close);
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') close(); });

    // acciones de la hoja del lector
    var key = sheet.getAttribute('data-key');
    var meta = {
      title: sheet.getAttribute('data-title') || document.title,
      link: sheet.getAttribute('data-link') || location.href,
      feed: sheet.getAttribute('data-feed') || '',
      date: sheet.getAttribute('data-when') || ''
    };
    function setFlag(name, on) {
      sheet.setAttribute('data-' + name, on ? '1' : '0');
      var label = sheet.querySelector('[data-label="' + name + '"]');
      if (label) {
        label.textContent = name === 'star'
          ? (on ? 'Quitar de guardados' : 'Guardar')
          : (on ? 'Marcar como no leído' : 'Marcar como leído');
      }
    }

    sheet.addEventListener('click', function (e) {
      var btn = closestOf(e, '[data-action]');
      if (!btn) return;
      var action = btn.getAttribute('data-action');

      if (action === 'close') { close(); return; }
      if (action === 'share') { shareData({ title: meta.title, url: meta.link }); close(); return; }
      if (action === 'quote') {
        shareQuoteImage({
          quote: currentQuote() || meta.title,
          title: meta.title,
          source: meta.feed,
          date: meta.date,
          url: meta.link
        });
        close();
        return;
      }
      if (action === 'copy') { copyText(meta.link); close(); return; }

      if (action === 'star' && key) {
        var nextStar = sheet.getAttribute('data-starred') !== '1';
        setFlag('star', nextStar);
        fetch('/api/star', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ key: key, starred: nextStar })
        }).then(function (r) { if (!r.ok) throw new Error(r.status); toast(nextStar ? 'Guardado' : 'Quitado'); })
          .catch(function () { setFlag('star', !nextStar); toast('No se pudo guardar'); });
        return;
      }
      if (action === 'read' && key) {
        var nextRead = sheet.getAttribute('data-read') !== '1';
        setFlag('read', nextRead);
        fetch('/api/read', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ key: key, read: nextRead })
        }).then(function (r) { if (!r.ok) throw new Error(r.status); appBadge(nextRead ? -1 : 1); toast(nextRead ? 'Leído' : 'No leído'); })
          .catch(function () { setFlag('read', !nextRead); toast('No se pudo actualizar'); });
        return;
      }
    });

    // tamaño de letra del lector
    var fontBtns = $$('[data-font]', sheet);
    if (fontBtns.length) {
      var applyFont = function (n) {
        document.body.setAttribute('data-font', n);
        fontBtns.forEach(function (b) {
          b.setAttribute('aria-pressed', b.getAttribute('data-font') === n ? 'true' : 'false');
        });
        try { localStorage.setItem('rssr-font', n); } catch (e) {}
      };
      var saved = '';
      try { saved = localStorage.getItem('rssr-font') || ''; } catch (e) {}
      applyFont(saved || '1');
      fontBtns.forEach(function (b) {
        b.addEventListener('click', function () { applyFont(b.getAttribute('data-font')); });
      });
    }
  });

  /* ---------- modo calmado / completo ---------- */
  safe('modo', function () {
    var btns = Array.prototype.slice.call(document.querySelectorAll('[data-modo-set]'));
    if (!btns.length) return;

    function apply(mode) {
      document.body.setAttribute('data-modo', mode);
      btns.forEach(function (b) {
        b.setAttribute('aria-pressed', b.getAttribute('data-modo-set') === mode ? 'true' : 'false');
      });
      // El estado vive en la cookie y el HTML lo relee en la próxima carga: sin
      // recargar, los badges y la portada seguirían como estaban.
      window.location.href = window.location.pathname + window.location.search;
    }

    btns.forEach(function (b) {
      b.addEventListener('click', function () {
        var mode = b.getAttribute('data-modo-set');
        if (document.body.getAttribute('data-modo') === mode) return;
        b.disabled = true;
        fetch('/api/modo', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ mode: mode })
        }).then(function (r) {
          if (!r.ok) throw new Error(r.status);
          apply(mode);
        }).catch(function () {
          b.disabled = false;
          toast('No se pudo cambiar el modo');
        });
      });
    });
  });

  /* ---------- tema (persistente en el servidor) ---------- */
  safe('theme', function () {
    var btns = Array.prototype.slice.call(document.querySelectorAll('[data-theme-set]'));
    var serverTheme = document.documentElement.getAttribute('data-theme') || 'auto';
    var saved = 'auto';
    try { saved = localStorage.getItem('rssr-theme') || 'auto'; } catch (e) {}
    function save(name) {
      try { localStorage.setItem('rssr-theme', name); } catch (e) {}
      fetch('/api/theme', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ theme: name })
      }).catch(function () {});
    }
    function apply(name, persist) {
      document.documentElement.setAttribute('data-theme', name);
      // color de la barra de estado (iOS) según el tema
      var colors = { light: '#faf5ec', sepia: '#f0e6d2', contrast: '#000000', nord: '#2e3440', solarized: '#fdf6e3', gruvbox: '#282828' };
      var mc = document.querySelector('meta[name="theme-color"]');
      if (mc && colors[name]) mc.setAttribute('content', colors[name]);
      btns.forEach(function (b) {
        b.setAttribute('aria-pressed', b.getAttribute('data-theme-set') === name ? 'true' : 'false');
      });
      if (persist) save(name);
    }
    // Migración: si el servidor está en "auto" pero había un tema elegido antes en este dispositivo, se sube.
    if (serverTheme === 'auto' && saved && saved !== 'auto') {
      apply(saved, true);
    } else {
      apply(serverTheme, false);
      if (saved !== serverTheme) { try { localStorage.setItem('rssr-theme', serverTheme); } catch (e) {} }
    }
    btns.forEach(function (b) {
      b.addEventListener('click', function () { apply(b.getAttribute('data-theme-set'), true); });
    });
  });

  /* ---------- idioma de las noticias traducidas ---------- */
  safe('lang', function () {
    var KEY = 'rssr-lang';
    var pref = 'es';
    try { pref = localStorage.getItem(KEY) || 'es'; } catch (e) {}
    var label = document.querySelector('.qa-lang');
    if (label) label.textContent = pref === 'es' ? 'ES' : 'EN';

    if (pref === 'es') {
      var nodes = Array.prototype.slice.call(document.querySelectorAll('[data-tr]')).slice(0, 12);
      if (nodes.length) {
        var texts = nodes.map(function (n) { return n.textContent.trim(); });
        fetch('/api/translate', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ texts: texts })
        }).then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
          .then(function (d) {
            (d.texts || []).forEach(function (t, i) {
              if (t && nodes[i]) nodes[i].textContent = t;
            });
          }).catch(function () {});
      }
    }
    document.addEventListener('click', function (e) {
      var btn = closestOf(e, '[data-action="toggle-lang"]');
      if (!btn) return;
      var cur = 'es';
      try { cur = localStorage.getItem(KEY) || 'es'; } catch (err) {}
      try { localStorage.setItem(KEY, cur === 'es' ? 'en' : 'es'); } catch (err) {}
      location.reload();
    });
  });

  /* ---------- actualizar ---------- */
  safe('refresh', function () {
    document.addEventListener('click', function (e) {
      var btn = closestOf(e, '[data-action="refresh"]');
      if (!btn) return;
      var ptr = $('#ptr');
      if (ptr) { ptr.classList.add('is-refreshing'); ptr.style.opacity = 1; }
      window.setTimeout(function () { location.reload(); }, 240);
    });
  });

  /* ---------- menú lateral ---------- */
  safe('drawer', function () {
    var d = $('#drawer'), b = $('#sheet-backdrop');
    if (!d) return;
    function open() {
      document.body.classList.add('drawer-open');
      d.setAttribute('aria-hidden', 'false');
      if (b) b.classList.add('is-open');
    }
    function close() {
      document.body.classList.remove('drawer-open');
      d.setAttribute('aria-hidden', 'true');
      if (b) b.classList.remove('is-open');
    }
    if (b) b.addEventListener('click', close);
    var btn = $('#qa-menu');
    if (btn) btn.addEventListener('click', open);
    document.addEventListener('keydown', function (e) { if (e.key === 'Escape') close(); });
    window.__rssrDrawer = { open: open, close: close };
  });

  /* ---------- cerrar el menú deslizando sobre él ---------- */
  safe('drawer-swipe', function () {
    var d = $('#drawer');
    if (!d) return;
    var on = false, x0 = 0, y0 = 0, lx = 0, ly = 0;

    d.addEventListener('touchstart', function (e) {
      if (e.touches.length !== 1) { on = false; return; }
      on = true;
      x0 = lx = e.touches[0].clientX;
      y0 = ly = e.touches[0].clientY;
    }, { passive: true });

    d.addEventListener('touchmove', function (e) {
      if (!on) return;
      var t = e.touches[0];
      if (!t) return;
      lx = t.clientX;
      ly = t.clientY;
    }, { passive: true });

    function end() {
      if (!on) return;
      on = false;
      var dx = lx - x0;
      var dy = ly - y0;
      if (Math.abs(dx) < 45 || Math.abs(dx) < Math.abs(dy) * 1.1) return;
      if (dx < 0 && window.__rssrDrawer) window.__rssrDrawer.close();
    }
    d.addEventListener('touchend', end, { passive: true });
    d.addEventListener('touchcancel', end, { passive: true });
  });

  /* ---------- toque largo: me gusta ---------- */
  safe('longpress-like', function () {
    var timer = 0, fired = false, ox = 0, oy = 0, programmatic = false;

    document.addEventListener('touchstart', function (e) {
      var card = closestOf(e, '.story-card');
      if (!card || e.touches.length !== 1) return;
      fired = false;
      ox = e.touches[0].clientX;
      oy = e.touches[0].clientY;
      window.clearTimeout(timer);
      timer = window.setTimeout(function () {
        var btn = card.querySelector('.card-like');
        if (!btn) return;
        fired = true;
        programmatic = true;
        btn.click();
      }, 520);
    }, { passive: true });

    // Solo se cancela si el dedo se mueve de verdad (>14px).
    document.addEventListener('touchmove', function (e) {
      if (!timer) return;
      var t = e.touches[0];
      if (!t) return;
      if (Math.abs(t.clientX - ox) > 14 || Math.abs(t.clientY - oy) > 14) {
        window.clearTimeout(timer);
        timer = 0;
      }
    }, { passive: true });
    function cancel() { window.clearTimeout(timer); timer = 0; }
    document.addEventListener('touchend', cancel, { passive: true });
    document.addEventListener('touchcancel', cancel, { passive: true });

    // si el long press disparó, el tap posterior no navega
    document.addEventListener('click', function (e) {
      if (programmatic) { programmatic = false; return; }
      if (!fired) return;
      if (!closestOf(e, '.story-link')) return;
      fired = false;
      e.preventDefault();
      e.stopPropagation();
    }, true);
  });

  /* ---------- corazón de tarjeta ---------- */
  safe('like', function () {
    document.addEventListener('click', function (e) {
      var btn = closestOf(e, '.card-like');
      if (!btn) return;
      e.preventDefault();
      e.stopPropagation();
      var key = btn.getAttribute('data-key');
      var on = btn.getAttribute('data-starred') === '1';
      var next = !on;
      btn.setAttribute('data-starred', next ? '1' : '0');
      btn.classList.toggle('is-on', next);
      btn.setAttribute('aria-pressed', next ? 'true' : 'false');
      fetch('/api/star', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: key, starred: next })
      }).then(function (r) { if (!r.ok) throw new Error(r.status); toast(next ? 'Guardado' : 'Quitado'); })
        .catch(function () {
          btn.setAttribute('data-starred', on ? '1' : '0');
          btn.classList.toggle('is-on', on);
          toast('No se pudo guardar');
        });
    });
  });

  /* ---------- marcar leído al abrir ---------- */
  safe('mark-read', function () {
    var reader = $('[data-read-key]');
    if (!reader) return;
    var yaLeida = reader.getAttribute('data-read') === '1';
    fetch('/api/read', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ key: reader.getAttribute('data-read-key'), read: true })
    }).then(function (r) { if (r.ok && !yaLeida) appBadge(-1); }).catch(function () {});
  });

  /* ---------- resumen con IA ---------- */
  safe('summary', function () {
    var box = $('#ai-box');
    if (!box) return;
    var text = $('#ai-text');
    var key = box.getAttribute('data-key');
    var cached = summaryCacheGet(key);
    if (cached) {
      if (text) text.textContent = cached;
      return;
    }
    fetchSummary(key).then(function (res) {
      if (res.ok && res.data.summary) {
        if (text) text.textContent = res.data.summary;
        summaryCachePut(key, res.data.summary);
        return;
      }
      // Sin saldo o sin clave el bloque queda, pero explicando qué pasa: antes
      // desaparecía sin decir nada.
      if (text) {
        text.textContent = res.data.message || 'No se pudo resumir la nota.';
        text.classList.add('is-error');
      }
    }).catch(function () {
      if (text) {
        text.textContent = 'No se pudo conectar con la IA.';
        text.classList.add('is-error');
      }
    });
  });

  /* ---------- preguntarle a la nota ---------- */
  safe('ask', function () {
    var form = $('#ai-ask-form');
    if (!form) return;
    var section = $('#ai-ask');
    var input = $('.ai-ask-input', form);
    var out = $('#ai-ask-answer');
    var boton = $('.ai-ask-btn', form);
    if (!input || !out) return;

    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var q = (input.value || '').trim();
      if (q.length < 3) { toast('Escribí una pregunta'); return; }
      out.hidden = false;
      out.classList.remove('is-error');
      out.textContent = 'Pensando…';
      if (boton) boton.disabled = true;

      fetch('/api/ask', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: section.getAttribute('data-key'), question: q })
      }).then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (d) { return { ok: r.ok, data: d }; });
      }).then(function (res) {
        if (res.ok && res.data.answer) {
          out.textContent = res.data.answer;
        } else {
          out.textContent = res.data.message || 'No se pudo responder.';
          out.classList.add('is-error');
        }
      }).catch(function () {
        out.textContent = 'No se pudo conectar con la IA.';
        out.classList.add('is-error');
      }).then(function () {
        if (boton) boton.disabled = false;
      });
    });
  });

  /* ---------- orden de categorías ---------- */
  safe('cat-order', function () {
    var CAT_KEY = 'rssr-cat-order';
    function order() {
      try {
        var raw = localStorage.getItem(CAT_KEY);
        var arr = raw ? JSON.parse(raw) : [];
        return Array.isArray(arr) ? arr : [];
      } catch (e) { return []; }
    }
    function apply(container, sel) {
      if (!container) return;
      var list = order();
      if (!list.length) return;
      var items = $$(sel, container);
      items.sort(function (a, b) {
        var ia = list.indexOf(a.getAttribute('data-cat') || a.getAttribute('data-slug'));
        var ib = list.indexOf(b.getAttribute('data-cat') || b.getAttribute('data-slug'));
        if (ia < 0) ia = 999;
        if (ib < 0) ib = 999;
        return ia - ib;
      });
      items.forEach(function (el) { container.appendChild(el); });
    }
    apply($('#sheet'), '.cat-order');
    apply($('#cat-list'), '.cat-row');

    var catList = $('#cat-list');
    if (catList) {
      // Arrastrar y soltar: se mantiene apretado y se mueve donde quieras.
      var holdTimer = 0, dragging = null, startY = 0;
      function persist() {
        var out = $$('.cat-row', catList).map(function (r) { return r.getAttribute('data-slug'); });
        try { localStorage.setItem(CAT_KEY, JSON.stringify(out)); } catch (e) {}
      }

      catList.addEventListener('pointerdown', function (e) {
        var row = closestOf(e, '.cat-row');
        if (!row) return;
        startY = e.clientY;
        window.clearTimeout(holdTimer);
        holdTimer = window.setTimeout(function () {
          dragging = row;
          row.classList.add('is-dragging');
          if (row.setPointerCapture && e.pointerId !== undefined) {
            try { row.setPointerCapture(e.pointerId); } catch (err) {}
          }
          if (navigator.vibrate) navigator.vibrate(8);
        }, 160);
      });

      catList.addEventListener('pointermove', function (e) {
        if (!dragging) {
          if (Math.abs(e.clientY - startY) > 10) { window.clearTimeout(holdTimer); }
          return;
        }
        e.preventDefault();
        var rows = $$('.cat-row', catList).filter(function (r) { return r !== dragging; });
        var after = null;
        for (var i = 0; i < rows.length; i++) {
          var box = rows[i].getBoundingClientRect();
          if (e.clientY < box.top + box.height / 2) { after = rows[i]; break; }
        }
        if (after) catList.insertBefore(dragging, after);
        else catList.appendChild(dragging);
      }, { passive: false });

      function drop() {
        window.clearTimeout(holdTimer);
        if (dragging) {
          dragging.classList.remove('is-dragging');
          dragging = null;
          persist();
          toast('Orden guardado');
        }
      }
      // Sin esto, en iOS el scroll se queda con el gesto y el arrastre no mueve.
      catList.addEventListener('touchmove', function (e) {
        if (dragging && e.cancelable) e.preventDefault();
      }, { passive: false });

      catList.addEventListener('pointerup', drop);
      catList.addEventListener('pointercancel', drop);
      catList.addEventListener('pointerleave', drop);

      catList.addEventListener('click', function (e) {
        var btn = closestOf(e, '[data-move]');
        if (!btn) return;
        var row = btn.closest('.cat-row');
        if (!row) return;
        if (btn.getAttribute('data-move') === 'up' && row.previousElementSibling) {
          catList.insertBefore(row, row.previousElementSibling);
        } else if (btn.getAttribute('data-move') === 'down' && row.nextElementSibling) {
          catList.insertBefore(row.nextElementSibling, row);
        }
        var out = $$('.cat-row', catList).map(function (r) { return r.getAttribute('data-slug'); });
        try { localStorage.setItem(CAT_KEY, JSON.stringify(out)); } catch (e) {}
      });
    }
  });

  /* ---------- etiquetas de la nota ---------- */
  safe('labels', function () {
    var sheet = $('#sheet');
    var form = $('#label-form');
    if (!sheet || !form) return;
    var key = sheet.getAttribute('data-key');
    if (!key) return;

    function send(label, on) {
      return fetch('/api/label', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: key, label: label, on: on })
      }).then(function (r) { if (!r.ok) throw new Error(r.status); });
    }

    form.addEventListener('submit', function (e) {
      e.preventDefault();
      var input = form.querySelector('input[name="label"]');
      var label = (input.value || '').trim();
      if (!label) return;
      send(label, true).then(function () { toast('Etiqueta agregada'); location.reload(); })
        .catch(function () { toast('No se pudo etiquetar'); });
    });

    document.addEventListener('click', function (e) {
      var chip = closestOf(e, '[data-action="unlabel"]');
      if (!chip) return;
      e.preventDefault();
      var label = chip.getAttribute('data-label');
      send(label, false).then(function () { toast('Etiqueta quitada'); location.reload(); })
        .catch(function () { toast('No se pudo quitar'); });
    });
  });

  /* ---------- volver donde estabas ---------- */
  safe('scroll-memory', function () {
    var KEY = 'rssr-scroll:' + location.pathname + location.search;
    var stream = $('#stream');
    function read() {
      try { return parseInt(sessionStorage.getItem(KEY) || '0', 10) || 0; } catch (e) { return 0; }
    }
    function save(v) {
      try { sessionStorage.setItem(KEY, String(Math.round(v))); } catch (e) {}
    }
    if ('scrollRestoration' in history) history.scrollRestoration = 'manual';

    if (stream) {
      var y = read();
      if (y > 0) stream.scrollTop = y;
      var raf = 0;
      stream.addEventListener('scroll', function () {
        if (raf) return;
        raf = window.requestAnimationFrame(function () {
          raf = 0;
          save(stream.scrollTop);
        });
      }, { passive: true });
      return;
    }
    var wy = read();
    if (wy > 0) window.scrollTo(0, wy);
    var t = 0;
    window.addEventListener('scroll', function () {
      window.clearTimeout(t);
      t = window.setTimeout(function () { save(window.scrollY || document.documentElement.scrollTop || 0); }, 250);
    }, { passive: true });
  });

  /* ---------- marcar todo como leído ---------- */
  safe('mark-all', function () {
    document.addEventListener('click', function (e) {
      var btn = closestOf(e, '[data-action="mark-all"]');
      if (!btn) return;
      e.preventDefault();
      var scope = btn.getAttribute('data-scope') || 'all';
      var id = btn.getAttribute('data-id') || '';
      var label = scope === 'category' ? 'esta sección' : (scope === 'saved' ? 'los guardados' : 'todas las notas');
      if (!window.confirm('¿Marcar ' + label + ' como leídas?')) return;
      fetch('/api/mark-all-read', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ scope: scope, id: id })
      }).then(function (r) { if (!r.ok) throw new Error(r.status); if (scope === 'all' && unreadBadge !== null) appBadge(-unreadBadge); toast('Marcado como leído'); window.setTimeout(function () { location.reload(); }, 600); })
        .catch(function () { toast('No se pudo marcar'); });
    });
  });

  /* ---------- formularios que piden confirmación ---------- */
  safe('confirm-forms', function () {
    document.addEventListener('submit', function (e) {
      var form = closestOf(e, 'form[data-confirm]');
      if (!form) return;
      if (!window.confirm(form.getAttribute('data-confirm'))) {
        e.preventDefault();
      }
    }, true);
  });

  /* ---------- progreso de lectura ---------- */
  safe('progress', function () {
    var bar = $('#read-progress');
    if (!bar) return;
    function update() {
      var doc = document.documentElement;
      var max = doc.scrollHeight - window.innerHeight;
      var top = window.scrollY || doc.scrollTop || 0;
      var p = max > 0 ? top / max : 0;
      bar.style.width = (Math.min(1, Math.max(0, p)) * 100).toFixed(2) + '%';
    }
    window.addEventListener('scroll', update, { passive: true });
    window.addEventListener('resize', update);
    update();
  });

  /* ---------- compartir del lector ---------- */
  safe('share', function () {
    var btn = $('#share-btn');
    if (!btn) return;
    btn.addEventListener('click', function () {
      shareData({
        title: btn.getAttribute('data-title') || document.title,
        url: btn.getAttribute('data-url') || location.href
      });
    });
  });

  /* ---------- stream: swipe, infinito, tirón ---------- */
  safe('stream', function () {
    var stream = $('#stream');
    if (!stream) return;
    applyBlocked(stream);

    var loading = false;

    function cards() { return $$('.story-card:not(.story-end):not(.is-blocked)', stream); }
    function current() {
      return stream.clientHeight ? Math.round(stream.scrollTop / stream.clientHeight) : 0;
    }
    function goTo(i) {
      stream.scrollTo({ top: i * stream.clientHeight, behavior: 'smooth' });
    }
    function ensureLabels(card) {
      if (!card || card.querySelector('.swipe-label')) return;
      var later = document.createElement('span');
      later.className = 'swipe-label label-later';
      later.textContent = 'PARA DESPUÉS';
      var skip = document.createElement('span');
      skip.className = 'swipe-label label-skip';
      skip.textContent = 'DESCARTAR';
      card.appendChild(later);
      card.appendChild(skip);
    }
    function heartOf(card) { return card ? card.querySelector('.card-like') : null; }

    document.addEventListener('keydown', function (e) {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      if (e.target && /^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName || '')) return;
      if (e.key === 'ArrowDown' || e.key === 'PageDown' || e.key === ' ') { e.preventDefault(); goTo(current() + 1); }
      if (e.key === 'ArrowUp' || e.key === 'PageUp') { e.preventDefault(); goTo(current() - 1); }
      if (fullView()) {
        if (e.key === 'ArrowRight') { e.preventDefault(); goTo(Math.min(current() + 1, cards().length - 1)); }
        if (e.key === 'ArrowLeft') { e.preventDefault(); goTo(Math.max(current() - 1, 0)); }
        // Atajos de teclado (escritorio): s = guardar, e/x = descartar, o/Enter = abrir
        var c = cards()[current()];
        if (c) {
          if (e.key === 's' || e.key === 'S') { e.preventDefault(); triage(c, current(), 'star'); }
          else if (e.key === 'e' || e.key === 'E' || e.key === 'x' || e.key === 'X') { e.preventDefault(); triage(c, current(), 'read'); }
          else if (e.key === 'o' || e.key === 'O' || e.key === 'Enter') {
            var lk = c.querySelector('.story-link');
            if (lk) { e.preventDefault(); lk.click(); }
          }
        }
      }
    });

    function loadMore() {
      var cont = stream.getAttribute('data-next');
      if (!cont || loading) return;
      loading = true;
      var slug = stream.getAttribute('data-category-slug') || '';
      var mosaic = stream.getAttribute('data-view') === 'mosaic';
      var url = '/api/feed?c=' + encodeURIComponent(cont)
        + (slug ? '&cat=' + encodeURIComponent(slug) : '')
        + (mosaic ? '&v=mosaic' : '');
      fetch(url, { headers: { 'Accept': 'text/html' } }).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        var next = r.headers.get('X-Next-Continuation') || '';
        return r.text().then(function (html) { return { html: html, next: next }; });
      }).then(function (res) {
        var holder = document.createElement('div');
        holder.innerHTML = res.html;
        var end = $('#stream-end');
        while (holder.firstElementChild) {
          var node = holder.firstElementChild;
          holder.removeChild(node);
          if (end) stream.insertBefore(node, end); else stream.appendChild(node);
        }
        stream.setAttribute('data-next', res.next);
        applyBlocked(stream);
        if (!res.next && end) end.remove();
      }).catch(function () { toast('No se pudieron cargar más noticias'); })
        .then(function () { loading = false; });
    }

    stream.addEventListener('scroll', function () {
      if (calmMode()) return; // en calmo la carga no se dispara sola
      if (stream.scrollTop + stream.clientHeight * 2.5 >= stream.scrollHeight) loadMore();
    }, { passive: true });

    // Al scrollear para abajo, las notas que van quedando atrás se marcan
    // como leídas (sin tocar las guardadas). En el primer asentamiento sólo
    // se toma la posición de base para no marcar nada al restaurar.
    var autoReadLast = 0, autoReadTimer = 0, autoReadReady = false;
    // Espera a que termine la restauración de posición y recién ahí toma la
    // tarjeta actual como base; si no, el primer scroll no marcaría nada.
    window.setTimeout(function () { autoReadLast = current(); autoReadReady = true; }, 600);
    stream.addEventListener('scroll', function () {
      if (!fullView()) return;
      window.clearTimeout(autoReadTimer);
      autoReadTimer = window.setTimeout(function () {
        if (!autoReadReady) return;
        var cur = current();
        if (cur > autoReadLast) {
          var list = cards();
          for (var i = autoReadLast; i < cur && i < list.length; i++) {
            var c = list[i];
            if (!c || c.classList.contains('is-read') || c.classList.contains('is-starred')) continue;
            var lk = c.querySelector('.story-link');
            var key = lk && lk.getAttribute('data-key');
            if (!key) continue;
            c.classList.add('is-read');
            fetch('/api/read', {
              method: 'POST', headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ key: key, read: true })
            }).then(function (r) { if (r.ok) appBadge(-1); }).catch(function () {});
          }
        }
        autoReadLast = cur;
      }, 380);
    }, { passive: true });

    // swipe horizontal: en la vista de una por pantalla pasa de nota;
    // en el resto (o desde el borde izquierdo) abre el menú.
    // Touch events y no pointer: en iOS el navegador cancela el pointer stream
    // (pointercancel) en cuanto considera que el gesto es un scroll, pero los
    // touchmove siguen llegando.
    var sx = 0, sy = 0, maxDx = 0, maxDy = 0, tracking = false, suppressClickUntil = 0;
    var dragCard = null;

    function fullView() { return stream.getAttribute('data-view') === 'full'; }

    function startSwipe(e) {
      if (e.touches.length !== 1) { tracking = false; return; }
      tracking = true;
      sx = e.touches[0].clientX;
      sy = e.touches[0].clientY;
      maxDx = 0;
      maxDy = 0;
      dragCard = fullView() ? cards()[current()] : null;
      if (dragCard && triageEnabled()) ensureLabels(dragCard);
    }

    function track(e) {
      if (!tracking) return;
      var t = e.touches && e.touches[0];
      if (!t) return;
      var dx = t.clientX - sx;
      var dy = t.clientY - sy;
      // Guardamos el desplazamiento máximo: iOS a veces informa la posición
      // final igual a la inicial (rebote), y con el delta final el gesto se
      // perdía. El máximo conserva la intención.
      if (Math.abs(dx) > Math.abs(maxDx)) maxDx = dx;
      if (Math.abs(dy) > Math.abs(maxDy)) maxDy = dy;
      // La nota sigue al dedo cuando el gesto es claramente horizontal.
      if (dragCard && Math.abs(maxDx) > 12 && Math.abs(maxDx) > Math.abs(maxDy) * 1.4) {
        dragCard.style.transition = 'none';
        var tri = triageEnabled();
        dragCard.style.transform = 'translateX(' + (maxDx * 0.55) + 'px)' +
          (tri ? ' rotate(' + (maxDx * 0.018) + 'deg)' : '');
        if (tri) {
          var lt = dragCard.querySelector('.label-later');
          var sk = dragCard.querySelector('.label-skip');
          if (lt) lt.style.opacity = Math.max(0, Math.min(1, maxDx / 90));
          if (sk) sk.style.opacity = Math.max(0, Math.min(1, -maxDx / 90));
        }
      }
    }

    function finishSwipe(e) {
      if (!tracking) return;
      tracking = false;
      var t = e && e.changedTouches && e.changedTouches[0];
      if (t) {
        var dx = t.clientX - sx;
        var dy = t.clientY - sy;
        if (Math.abs(dx) > Math.abs(maxDx)) maxDx = dx;
        if (Math.abs(dy) > Math.abs(maxDy)) maxDy = dy;
      }
      if (window.__rssrLogSwipe) {
        window.__rssrLogSwipe('swipe', Math.round(maxDx) + ',' + Math.round(maxDy));
      }
      var card = dragCard;
      dragCard = null;
      if (card) {
        card.style.transition = '';
        card.style.transform = '';
        var lt0 = card.querySelector('.label-later'), sk0 = card.querySelector('.label-skip');
        if (lt0) lt0.style.opacity = '';
        if (sk0) sk0.style.opacity = '';
      }

      // Desliz corto hacia abajo: marcar como leída. Tiene que ser vertical,
      // no mover el scroll (si no, sería pasar de nota) y no ser el tirón de
      // actualizar del principio de todo.
      if (fullView() && maxDy >= 60 && maxDy <= 300 && maxDy > Math.abs(maxDx) * 1.5 && stream.scrollTop > 2) {
        var idx = current();
        setTimeout(function () { marcarLeida(idx); }, 260);
        return;
      }

      if (Math.abs(maxDx) < 40) return;
      if (Math.abs(maxDx) < Math.abs(maxDy) * 1.15) return;
      suppressClickUntil = Date.now() + 450;

      // Estilo Flit: derecha = guardar para después, izquierda = descartar.
      // Si el gesto de triage está desactivado, sigue la navegación de siempre.
      if (fullView() && triageEnabled() && Math.abs(maxDx) >= 70) {
        var tc = cards()[current()];
        if (tc) { triage(tc, current(), maxDx > 0 ? 'star' : 'read'); return; }
      }

      // Una por pantalla: la izquierda pasa a la siguiente nota y la derecha
      // vuelve a la anterior. En el borde se comporta como el menú.
      if (fullView() && Math.abs(maxDx) >= 70) {
        var i = current();
        var list = cards();
        if (maxDx < 0 && i < list.length - 1) { flip(i, i + 1, 1); return; }
        if (maxDx > 0 && i > 0) { flip(i, i - 1, -1); return; }
      }

      var drawer = window.__rssrDrawer;
      if (!drawer) return;
      if (document.body.classList.contains('drawer-open')) {
        drawer.close();
      } else {
        drawer.open();
      }
    }

    // marcarLeida aplica el desliz hacia abajo: sólo si el gesto no cambió de
    // nota (el scroll sigue en la misma tarjeta).
    function marcarLeida(idx) {
      if (current() !== idx) return;
      var card = cards()[idx];
      if (!card || card.classList.contains('is-read')) return;
      var link = card.querySelector('.story-link');
      var key = link ? link.getAttribute('data-key') : '';
      if (!key) return;
      fetch('/api/read', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: key, read: true })
      }).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        card.classList.add('is-read');
        appBadge(-1);
        toast('Marcada como leída');
      }).catch(function () { toast('No se pudo marcar'); });
    }

    // triage: aplica la acción tipo Flit y avanza a la próxima tarjeta, con deshacer.
    function triage(card, idx, kind) {
      if (!card) return;
      var link = card.querySelector('.story-link');
      var key = link ? link.getAttribute('data-key') : '';
      if (!key) return;
      var heart = heartOf(card);
      var list = cards();
      var nextIdx = idx + 1 < list.length ? idx + 1 : -1;
      var wasStar = card.classList.contains('is-starred') || (heart && heart.getAttribute('data-starred') === '1');
      var wasRead = card.classList.contains('is-read');
      var url = kind === 'star' ? '/api/star' : '/api/read';
      var payload = kind === 'star' ? { key: key, starred: true } : { key: key, read: true };
      var already = kind === 'star' ? wasStar : wasRead;

      function visual(on) {
        if (kind === 'star') {
          card.classList.toggle('is-starred', on);
          if (heart) {
            heart.setAttribute('data-starred', on ? '1' : '0');
            heart.classList.toggle('is-on', on);
            heart.setAttribute('aria-pressed', on ? 'true' : 'false');
          }
        } else {
          card.classList.toggle('is-read', on);
        }
      }

      function advance() {
        if (nextIdx > 0 || nextIdx === 0) {
          if (idx !== nextIdx) flip(idx, nextIdx, kind === 'star' ? -1 : 1);
        }
      }

      if (already) {
        advance();
        toast(kind === 'star' ? 'Ya estaba para después' : 'Ya estaba leída');
        return;
      }
      visual(true);
      fetch(url, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload)
      }).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        if (kind === 'read') appBadge(-1);
        advance();
        toast(kind === 'star' ? 'Guardada para después' : 'Descartada', 'Deshacer', function () {
          visual(false);
          fetch(url, {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(kind === 'star' ? { key: key, starred: false } : { key: key, read: false })
          }).then(function (r2) { if (r2.ok && kind === 'read') appBadge(1); }).catch(function () {});
          goTo(idx);
        });
      }).catch(function () {
        visual(false);
        toast('No se pudo guardar el cambio');
      });
    }

    // flip cambia de nota con un deslizamiento lateral: la que sale se va,
    // la que entra aparece desde el lado contrario.
    function flip(from, to, dir) {
      var list = cards();
      var out = list[from], inc = list[to];
      if (!out || !inc) return;
      var w = stream.clientWidth || 360;
      out.style.transition = 'transform .22s ease-out, opacity .22s ease-out';
      out.style.transform = 'translateX(' + (-dir * w * 0.6) + 'px)';
      out.style.opacity = '0';
      stream.scrollTo({ top: to * stream.clientHeight, behavior: 'auto' });
      inc.style.transition = 'none';
      inc.style.transform = 'translateX(' + (dir * w * 0.4) + 'px)';
      inc.style.opacity = '0.6';
      requestAnimationFrame(function () {
        inc.style.transition = 'transform .28s cubic-bezier(.22,.7,.3,1), opacity .28s ease-out';
        inc.style.transform = 'translateX(0)';
        inc.style.opacity = '';
      });
      setTimeout(function () {
        out.style.transition = ''; out.style.transform = ''; out.style.opacity = '';
        inc.style.transition = ''; inc.style.transform = ''; inc.style.opacity = '';
      }, 360);
    }

    document.addEventListener('click', function (e) {
      if (Date.now() > suppressClickUntil) return;
      var t = e.target;
      if (!t || typeof t.closest !== 'function') return;
      if (t.closest('.qa') || t.closest('.drawer-item')) return;
      e.preventDefault();
      e.stopPropagation();
    }, true);

    document.addEventListener('touchstart', startSwipe, { passive: true });
    document.addEventListener('touchmove', track, { passive: true });
    document.addEventListener('touchend', finishSwipe, { passive: true });
    document.addEventListener('touchcancel', finishSwipe, { passive: true });

    // Una sola vez: avisar que se puede pasar de nota deslizando.
    safe('swipe-hint', function () {
      if (!fullView()) return;
      if (window.matchMedia && window.matchMedia('(pointer: fine)').matches) return;
      try {
        if (localStorage.getItem('rssr-swipe-hint') === '1') return;
        localStorage.setItem('rssr-swipe-hint', '1');
      } catch (err) { return; }
      setTimeout(function () {
        toast(triageEnabled() ? 'Deslizá: → para después · ← descartar' : 'Deslizá para pasar de nota');
      }, 1800);
    });
  });

  /* ---------- pulsación larga: opciones sin abrir la nota ---------- */
  safe('long-press', function () {
    var stream = $('#stream');
    if (!stream) return;

    var timer = 0, target = null, startX = 0, startY = 0, tragarClick = false;
    var sheet = null, backdrop = null, activo = null;

    function cerrar() {
      if (sheet) sheet.classList.remove('is-open');
      if (backdrop) backdrop.classList.remove('is-open');
      activo = null;
    }

    function crear() {
      backdrop = document.createElement('div');
      backdrop.className = 'mini-backdrop';
      sheet = document.createElement('div');
      sheet.className = 'mini-sheet';
      sheet.setAttribute('role', 'dialog');
      sheet.setAttribute('aria-label', 'Opciones de la nota');
      sheet.innerHTML =
        '<p class="mini-title"></p>' +
        '<div class="mini-summary" hidden><p class="mini-summary-text"></p></div>' +
        '<button class="mini-item" type="button" data-mini="summarize">Resumen IA</button>' +
        '<button class="mini-item" type="button" data-mini="quote">Compartir cita como imagen</button>' +
        '<button class="mini-item" type="button" data-mini="star"></button>' +
        '<button class="mini-item" type="button" data-mini="read"></button>' +
        '<button class="mini-item" type="button" data-mini="note">Agregar nota</button>' +
        '<button class="mini-item" type="button" data-mini="open">Abrir nota</button>' +
        '<button class="mini-item mini-cancel" type="button" data-mini="close">Cancelar</button>';
      document.body.appendChild(backdrop);
      document.body.appendChild(sheet);

      backdrop.addEventListener('click', cerrar);
      document.addEventListener('keydown', function (e) { if (e.key === 'Escape') cerrar(); });
      sheet.addEventListener('click', function (e) {
        var btn = closestOf(e, '[data-mini]');
        if (!btn || !activo) return;
        var action = btn.getAttribute('data-mini');
        if (action === 'close') { cerrar(); return; }
        if (action === 'open') { location.href = activo.link.getAttribute('href'); return; }
        if (action === 'note') { nota(activo); cerrar(); return; }
        if (action === 'summarize') { resumenIA(activo); return; }
        if (action === 'quote') {
          var feedEl = activo.card.querySelector('.story-feed');
          var timeEl = activo.card.querySelector('.story-time');
          shareQuoteImage({
            quote: activo.link.getAttribute('data-title') || '',
            title: activo.link.getAttribute('data-title') || '',
            source: feedEl ? feedEl.textContent : '',
            date: timeEl ? timeEl.textContent : '',
            url: activo.link.getAttribute('href') || ''
          });
          cerrar();
          return;
        }
        accion(activo, action);
        cerrar();
      });
    }

    function abrir(tarjeta) {
      var link = tarjeta.querySelector('.story-link');
      if (!link) return;
      if (!sheet) crear();
      activo = { card: tarjeta, link: link };
      var starred = link.getAttribute('data-starred') === '1';
      var read = tarjeta.classList.contains('is-read');
      $('[data-mini="star"]', sheet).textContent = starred ? 'Quitar de guardados' : 'Guardar';
      $('[data-mini="read"]', sheet).textContent = read ? 'Marcar como no leída' : 'Marcar como leída';
      try {
        var savedNote = localStorage.getItem('rssr-note:' + link.getAttribute('data-key'));
        $('[data-mini="note"]', sheet).textContent = savedNote ? 'Editar nota' : 'Agregar nota';
      } catch (e) {}
      // el resumen se muestra en el mismo sheet; al reabrirlo arranca oculto
      var sumBox = $('.mini-summary', sheet);
      if (sumBox) { sumBox.hidden = true; sumBox.classList.remove('is-loading'); }
      var sumBtn = $('[data-mini="summarize"]', sheet);
      if (sumBtn) {
        sumBtn.disabled = false;
        sumBtn.textContent = summaryCacheGet(link.getAttribute('data-key')) ? 'Ver resumen IA' : 'Resumen IA';
      }
      $('.mini-title', sheet).textContent = link.getAttribute('data-title') || '';
      sheet.classList.add('is-open');
      backdrop.classList.add('is-open');
    }

    // nota guarda una nota personal de la tarjeta (localStorage, por dispositivo).
    function nota(ctx) {
      var key = ctx.link.getAttribute('data-key');
      if (!key) return;
      var store = 'rssr-note:' + key, cur = '';
      try { cur = localStorage.getItem(store) || ''; } catch (e) {}
      var v = window.prompt('Nota personal (vacío para borrar)', cur);
      if (v === null) return;
      v = v.trim();
      try { if (v) localStorage.setItem(store, v); else localStorage.removeItem(store); } catch (e) {}
      if (prefs) {
        if (v) prefs.notes[key] = v; else delete prefs.notes[key];
        pushPrefs({ notes: prefs.notes });
      }
      toast(v ? 'Nota guardada' : 'Nota borrada');
    }

    // accion aplica el cambio en la tarjeta y en FreshRSS.
    function accion(ctx, kind) {
      var link = ctx.link, tarjeta = ctx.card;
      var key = link.getAttribute('data-key');
      if (!key) return;
      if (kind === 'star') {
        var proximo = link.getAttribute('data-starred') !== '1';
        fetch('/api/star', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ key: key, starred: proximo })
        }).then(function (r) { if (!r.ok) throw new Error(r.status); aplicar(); })
          .catch(function () { toast('No se pudo guardar'); });
        function aplicar() {
          link.setAttribute('data-starred', proximo ? '1' : '0');
          var heart = $('.card-like', tarjeta);
          if (heart) {
            heart.setAttribute('data-starred', proximo ? '1' : '0');
            heart.classList.toggle('is-on', proximo);
          }
          tarjeta.classList.toggle('is-starred', proximo);
          toast(proximo ? 'Guardado' : 'Quitado');
        }
        return;
      }
      var marcar = !tarjeta.classList.contains('is-read');
      fetch('/api/read', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ key: key, read: marcar })
      }).then(function (r) {
        if (!r.ok) throw new Error(r.status);
        tarjeta.classList.toggle('is-read', marcar);
        appBadge(marcar ? -1 : 1);
        toast(marcar ? 'Marcada como leída' : 'Marcada como no leída');
      }).catch(function () { toast('No se pudo marcar'); });
    }

    // resumenIA pide (o reusa) el resumen de IA de la tarjeta y lo muestra
    // dentro del mini-sheet, sin abrir la nota.
    function resumenIA(ctx) {
      var key = ctx.link.getAttribute('data-key');
      if (!key) return;
      var box = $('.mini-summary', sheet), txt = $('.mini-summary-text', sheet);
      if (!box || !txt) return;
      box.hidden = false;
      txt.classList.remove('is-error');
      var btn = $('[data-mini="summarize"]', sheet);
      if (btn) btn.disabled = true;

      var cached = summaryCacheGet(key);
      if (cached) {
        txt.textContent = cached;
        if (btn) btn.disabled = false;
        return;
      }
      box.classList.add('is-loading');
      txt.textContent = 'Pensando el resumen…';
      fetchSummary(key).then(function (res) {
        box.classList.remove('is-loading');
        if (btn) btn.disabled = false;
        if (res.ok && res.data.summary) {
          txt.textContent = res.data.summary;
          summaryCachePut(key, res.data.summary);
          if (btn) btn.textContent = 'Ver resumen IA';
          return;
        }
        txt.classList.add('is-error');
        txt.textContent = res.data.message || 'No se pudo resumir la nota.';
      }).catch(function () {
        box.classList.remove('is-loading');
        if (btn) btn.disabled = false;
        txt.classList.add('is-error');
        txt.textContent = 'No se pudo conectar con la IA.';
      });
    }

    function cancelar() {
      if (timer) { clearTimeout(timer); timer = 0; }
    }

    stream.addEventListener('pointerdown', function (e) {
      if (e.button !== undefined && e.button !== 0) return;
      var tarjeta = closestOf(e, '.story-card');
      if (!tarjeta || closestOf(e, '.card-like')) return;
      target = tarjeta;
      startX = e.clientX;
      startY = e.clientY;
      cancelar();
      timer = setTimeout(function () {
        timer = 0;
        // el toque que disparó el menú no tiene que navegar ni abrir la nota:
        // se traga el primer click, y sólo ese.
        tragarClick = true;
        setTimeout(function () { tragarClick = false; }, 700);
        abrir(target);
      }, 480);
    });
    stream.addEventListener('pointermove', function (e) {
      if (!timer) return;
      if (Math.abs(e.clientX - startX) > 10 || Math.abs(e.clientY - startY) > 10) cancelar();
    });
    stream.addEventListener('pointerup', cancelar);
    stream.addEventListener('pointercancel', cancelar);

    // iOS y Android abren su propio menú con la pulsación larga: acá no.
    stream.addEventListener('contextmenu', function (e) {
      if (closestOf(e, '.story-card')) e.preventDefault();
    });
    document.addEventListener('click', function (e) {
      if (!tragarClick) return;
      if (closestOf(e, '.mini-sheet') || closestOf(e, '.mini-backdrop')) return;
      tragarClick = false;
      e.preventDefault();
      e.stopPropagation();
    }, true);
  });

  /* ---------- nombre del archivo elegido ---------- */
  safe('file-name', function () {
    var input = document.querySelector('.import-file');
    if (!input) return;
    var salida = $('#' + input.getAttribute('data-file-label'));
    input.addEventListener('change', function () {
      if (!salida) return;
      var f = input.files && input.files[0];
      salida.textContent = f ? f.name : 'Ningún archivo elegido';
      salida.classList.toggle('is-set', !!f);
    });
  });

  /* ---------- fotos que no llegan ---------- */
  safe('img-fallback', function () {
    // Si la imagen del feed (o el og:image) no existe, la tarjeta se vuelve de
    // tipografía en vez de quedar un hueco vacío.
    function aTipografica(img) {
      var card = img.parentNode ? img.parentNode.closest('.story-card') : null;
      if (!card || card.classList.contains('story-plain')) return;
      card.classList.add('story-plain');
      if (img.parentNode) img.parentNode.removeChild(img);
    }
    // Una foto más chica que la pantalla se estira y se ve blanda: se muestra
    // entera, con la misma imagen desenfocada de fondo.
    function ajustarNitidez(img) {
      if (!img.naturalWidth) return;
      var card = img.parentNode ? img.parentNode.closest('.story-card') : null;
      if (!card || card.querySelector('.story-fill')) return;
      var necesario = window.innerWidth * Math.min(window.devicePixelRatio || 1, 3) * 0.8;
      if (img.naturalWidth >= necesario) return;
      var fill = document.createElement('div');
      fill.className = 'story-fill';
      fill.setAttribute('aria-hidden', 'true');
      fill.style.backgroundImage = 'url("' + (img.currentSrc || img.src) + '")';
      // La foto vive dentro del enlace que cubre la tarjeta: el relleno va ahí.
      img.parentNode.insertBefore(fill, img);
      img.classList.add('is-contain');
    }

    Array.prototype.forEach.call(document.querySelectorAll('.story-card .story-img'), function (img) {
      if (img.complete && img.naturalWidth === 0) { aTipografica(img); return; }
      img.addEventListener('error', function () { aTipografica(img); });
      if (img.complete) { ajustarNitidez(img); } else { img.addEventListener('load', function () { ajustarNitidez(img); }); }
    });
  });

  /* ---------- adelantar las fotos siguientes ---------- */
  safe('img-warm', function () {
    var stream = $('#stream');
    if (!stream) return;
    function calentar() {
      Array.prototype.slice.call(stream.querySelectorAll('.story-card .story-img'), 0, 8).forEach(function (img) {
        var src = img.getAttribute('src');
        if (!src || img.dataset.warm) return;
        img.dataset.warm = '1';
        var pre = new Image();
        pre.decoding = 'async';
        pre.src = src;
      });
    }
    setTimeout(calentar, 900);
  });

  /* ---------- escuchar la nota ---------- */
  safe('listen', function () {
    var btn = document.querySelector('[data-action="listen"]');
    if (!btn) return;
    if (!('speechSynthesis' in window) || !window.SpeechSynthesisUtterance) {
      btn.remove();
      var grupo = document.querySelector('[data-speed-group]');
      if (grupo) grupo.remove();
      return;
    }
    var synth = window.speechSynthesis;
    var label = btn.querySelector('[data-label="listen"]');
    var rate = 1;
    var hablando = false, pausado = false, piezas = [], actual = -1;

    try {
      var guardada = parseFloat(localStorage.getItem('rssr-voice-rate'));
      if (guardada > 0.5 && guardada < 2) rate = guardada;
    } catch (e) {}

    // La mejor voz disponible: primero rioplatense, después latinoamericana y
    // por último España. Entre iguales, la local y las "premium".
    function elegirVoz() {
      var voces = synth.getVoices() || [];
      if (!voces.length) return null;
      var prioridad = ['es-AR', 'es-419', 'es-US', 'es-MX', 'es-CL', 'es-UY', 'es-ES'];
      function puntaje(v) {
        var lang = (v.lang || '').replace('_', '-');
        var idx = prioridad.indexOf(lang);
        if (idx < 0) { idx = prioridad.indexOf(lang.slice(0, 2)); }
        if (idx < 0) return -1;
        var s = (prioridad.length - idx) * 10;
        if (v.localService) s += 4;
        if (/premium|enhanced|plus|siri|natural/i.test(v.name || '')) s += 6;
        return s;
      }
      var mejor = null, mejorP = -1;
      voces.forEach(function (v) {
        var p = puntaje(v);
        if (p > mejorP) { mejor = v; mejorP = p; }
      });
      return mejorP > 0 ? mejor : null;
    }

    // El cuerpo se lee por párrafos: así se puede resaltar el que suena.
    function armarPiezas() {
      var out = [];
      var cuerpo = document.querySelector('.prose');
      var titulo = document.querySelector('.reader-title');
      if (titulo && titulo.textContent.trim()) {
        out.push({ el: titulo, texto: titulo.textContent.trim() + '.' });
      }
      if (cuerpo) {
        var bloques = cuerpo.querySelectorAll('p, h2, h3, li, blockquote');
        if (!bloques.length) {
          out.push({ el: cuerpo, texto: cuerpo.innerText });
        } else {
          Array.prototype.forEach.call(bloques, function (b) {
            var t = (b.innerText || '').trim();
            if (t.length > 20) out.push({ el: b, texto: t });
          });
        }
      }
      return out.filter(function (p) { return p.texto; });
    }

    function frases(texto) {
      var plano = texto.replace(/\s+/g, ' ').trim();
      var partes = plano.split('. ');
      var out = [], buf = '';
      partes.forEach(function (f, i) {
        var frase = f + (i < partes.length - 1 ? '. ' : '');
        if (buf && (buf + frase).length > 190) { out.push(buf.trim()); buf = frase; }
        else { buf += frase; }
      });
      if (buf.trim()) out.push(buf.trim());
      return out;
    }

    function marcar(indice) {
      Array.prototype.forEach.call(document.querySelectorAll('.is-speaking'), function (el) {
        el.classList.remove('is-speaking');
      });
      var pieza = piezas[indice];
      if (!pieza || !pieza.el) return;
      pieza.el.classList.add('is-speaking');
    }

    function decir(desde) {
      var voz = elegirVoz();
      for (var i = desde; i < piezas.length; i++) {
        var trozos = frases(piezas[i].texto);
        for (var j = 0; j < trozos.length; j++) {
          (function (indice, texto, ultima) {
            var u = new SpeechSynthesisUtterance(texto);
            u.lang = voz ? voz.lang : 'es-AR';
            if (voz) u.voice = voz;
            u.rate = rate;
            u.pitch = 1;
            u.onstart = function () { actual = indice; marcar(indice); };
            if (ultima) u.onend = function () { if (!synth.pending && !synth.speaking) parar(); };
            u.onerror = function (e) { if (e.error !== 'interrupted' && e.error !== 'canceled') parar(); };
            synth.speak(u);
          })(i, trozos[j], i === piezas.length - 1 && j === trozos.length - 1);
        }
      }
    }

    function refrescarBoton() {
      if (!label) return;
      if (!hablando) label.textContent = 'Escuchar';
      else if (pausado) label.textContent = 'Seguir';
      else label.textContent = 'Pausar';
      btn.classList.toggle('is-on', hablando);
    }

    function parar() {
      hablando = false; pausado = false; actual = -1;
      try { synth.cancel(); } catch (e) {}
      marcar(-1);
      Array.prototype.forEach.call(document.querySelectorAll('.is-speaking'), function (el) {
        el.classList.remove('is-speaking');
      });
      refrescarBoton();
    }

    btn.addEventListener('click', function () {
      if (hablando && !pausado) {
        pausado = true;
        try { synth.pause(); } catch (e) {}
        refrescarBoton();
        return;
      }
      if (hablando && pausado) {
        pausado = false;
        try { synth.resume(); } catch (e) {}
        refrescarBoton();
        return;
      }
      piezas = armarPiezas();
      if (!piezas.length) { toast('No hay texto para leer'); return; }
      hablando = true; pausado = false;
      refrescarBoton();
      decir(0);
    });

    // velocidad: 0,9 / 1 / 1,2
    Array.prototype.forEach.call(document.querySelectorAll('[data-speed]'), function (chip) {
      var v = parseFloat(chip.getAttribute('data-speed'));
      chip.setAttribute('aria-pressed', Math.abs(v - rate) < 0.01 ? 'true' : 'false');
      chip.addEventListener('click', function () {
        rate = v;
        try { localStorage.setItem('rssr-voice-rate', String(v)); } catch (e) {}
        Array.prototype.forEach.call(document.querySelectorAll('[data-speed]'), function (c) {
          c.setAttribute('aria-pressed', c === chip ? 'true' : 'false');
        });
        // Cambiar la velocidad obliga a retomar: no se puede ajustar un
        // utterance que ya está sonando.
        if (hablando) {
          var desde = Math.max(actual, 0);
          try { synth.cancel(); } catch (e) {}
          pausado = false;
          refrescarBoton();
          decir(desde);
        }
      });
    });

    // Las voces llegan asincrónicamente en iOS y en Chrome.
    if (synth.addEventListener) {
      synth.addEventListener('voiceschanged', function () {});
    }

    window.addEventListener('pagehide', parar);
  });

  /* ---------- atajos del lector ---------- */
  safe('reader-keys', function () {
    var reader = $('.reader');
    if (!reader) return;
    document.addEventListener('keydown', function (e) {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      var tag = (e.target && e.target.tagName) || '';
      if (tag === 'INPUT' || tag === 'TEXTAREA') return;
      if (document.querySelector('#sheet.is-open')) return;
      var next = $('.reader-next');
      if (e.key === 'ArrowRight' && next) { e.preventDefault(); location.href = next.getAttribute('href'); return; }
      if (e.key === 'ArrowLeft') { e.preventDefault(); history.back(); return; }
      if (e.key === 's' || e.key === 'S') {
        var star = document.querySelector('[data-action="star"]');
        if (star) { e.preventDefault(); star.click(); }
      }
    });
  });

  /* ---------- tirar del diario ---------- */
  safe('pull', function () {
    var stream = $('#stream');
    var zone = $('#ptr-zone');
    var ptr = $('#ptr');
    if (!stream || !zone || !ptr) return;

    var startY = 0, startX = 0, dist = 0, active = false, done = false;
    var THRESHOLD = 70, MAX = 110;

    function label(v) {
      var el = $('.ptr-label', ptr);
      if (el) el.textContent = v >= THRESHOLD ? 'Soltá para actualizar' : 'Tirá para actualizar';
    }
    function reset() {
      active = false;
      dist = 0;
      stream.classList.remove('is-pulling');
      stream.style.transform = '';
      ptr.style.opacity = 0;
    }

    function begin(e) {
      if (done || e.touches.length !== 1) return;
      if (stream.scrollTop > 0) return;
      active = true;
      startY = e.touches[0].clientY;
      startX = e.touches[0].clientX;
    }

    zone.addEventListener('touchstart', begin, { passive: true });
    stream.addEventListener('touchstart', begin, { passive: true });

    function moveHandler(e) {
      if (!active || done) return;
      var dy = e.touches[0].clientY - startY;
      var dx = e.touches[0].clientX - startX;
      if (dy <= 0) return;
      if (Math.abs(dx) > Math.abs(dy) * 1.2) { reset(); return; }
      if (e.cancelable) e.preventDefault();
      stream.classList.add('is-pulling');
      dist = Math.min(Math.pow(dy, 0.86) * 2.1, MAX);
      stream.style.transform = 'translateY(' + dist.toFixed(1) + 'px)';
      ptr.style.opacity = Math.min(dist / 52, 1);
      label(dist);
    }
    zone.addEventListener('touchmove', moveHandler, { passive: false });
    stream.addEventListener('touchmove', moveHandler, { passive: false });

    function endHandler() {
      if (!active || done) return;
      if (dist < THRESHOLD) { reset(); return; }
      done = true;
      ptr.classList.add('is-refreshing');
      ptr.style.opacity = 1;
      label(999);
      stream.classList.remove('is-pulling');
      stream.style.transform = 'translateY(60px)';
      window.setTimeout(function () { location.reload(); }, 420);
    }
    zone.addEventListener('touchend', endHandler, { passive: true });
    stream.addEventListener('touchend', endHandler, { passive: true });
    zone.addEventListener('touchcancel', reset, { passive: true });
    stream.addEventListener('touchcancel', reset, { passive: true });
  });
  /* ---------- reglas estilo Flit (palabras bloqueadas + gestos) ---------- */
  safe('flit-rules', function () {
    var ta = $('#block-words'), btn = $('#block-save'), st = $('#block-status'), tg = $('#triage-toggle');
    if (!ta && !tg) return;
    function paint() {
      if (ta) { try { ta.value = (JSON.parse(localStorage.getItem('rssr-block') || '[]') || []).join('\n'); } catch (e) { ta.value = ''; } }
      if (tg) tg.checked = triageEnabled();
    }
    paint();
    if (btn) btn.addEventListener('click', function () {
      var ws = (ta.value || '').split(/[\n,]+/).map(function (w) { return w.trim(); })
        .filter(function (w) { return w.length > 1; });
      try { localStorage.setItem('rssr-block', JSON.stringify(ws)); } catch (e) {}
      if (prefs) { prefs.block = ws; pushPrefs({ block: ws }); }
      applyBlocked(document);
      if (st) st.textContent = ws.length ? (ws.length + ' palabra(s) bloqueada(s)') : 'Sin palabras bloqueadas';
    });
    if (tg) tg.addEventListener('change', function () {
      try { localStorage.setItem('rssr-triage', tg.checked ? '1' : '0'); } catch (e) {}
      if (prefs) { prefs.triage = tg.checked; pushPrefs({ triage: tg.checked }); }
    });
  });

  /* ---------- memoria de posición por sección (volver del lector) ---------- */
  safe('pos-mem', function () {
    var path = location.pathname + location.search;
    var isReader = path.indexOf('/a/') === 0;
    // Guardar por pestaña: última URL de listado para el botón "Volver" del lector.
    if (!isReader) {
      try { sessionStorage.setItem('rssr-last-list', path); } catch (e) {}
    } else {
      try {
        var last = sessionStorage.getItem('rssr-last-list');
        if (last && last.indexOf('/a/') !== 0) {
          var back = $('.desk-back');
          if (back) back.setAttribute('href', last);
          var readerBack = $('.reader-back');
          if (readerBack) readerBack.setAttribute('href', last);
        }
      } catch (e) {}
    }
    var stream = $('#stream');
    if (stream) {
      var pkey = 'rssr-pos:' + path;
      var saved = -1;
      try { saved = parseInt(sessionStorage.getItem(pkey) || '-1', 10); } catch (e) {}
      if (saved > 0 && stream.clientHeight) {
        requestAnimationFrame(function () {
          stream.scrollTop = saved * stream.clientHeight;
        });
      }
      var stTimer = 0;
      stream.addEventListener('scroll', function () {
        window.clearTimeout(stTimer);
        stTimer = window.setTimeout(function () {
          if (!stream.clientHeight) return;
          var idx = Math.round(stream.scrollTop / stream.clientHeight);
          try { sessionStorage.setItem(pkey, String(idx)); } catch (e) {}
        }, 120);
      }, { passive: true });
    } else {
      var wkey = 'rssr-pos:' + path;
      var wy = 0;
      try { wy = parseInt(sessionStorage.getItem(wkey) || '0', 10); } catch (e) {}
      if (wy > 10) {
        window.setTimeout(function () { window.scrollTo(0, wy); }, 60);
      }
      var wTimer = 0;
      window.addEventListener('scroll', function () {
        window.clearTimeout(wTimer);
        wTimer = window.setTimeout(function () {
          try { sessionStorage.setItem(wkey, String(Math.round(window.scrollY))); } catch (e) {}
        }, 120);
      }, { passive: true });
    }
  });

  safe('search', function () {
    var forms = $$('form[data-search]');
    if (!forms.length) return;
    var seq = 0;

    function hideBox(box) { box.hidden = true; box.innerHTML = ''; }

    function render(box, data) {
      box.innerHTML = '';
      var q = (data && data.q) || '';
      var list = (data && data.results) || [];
      if (!list.length) {
        var p = document.createElement('p');
        p.className = 'search-empty';
        p.textContent = 'Sin resultados para “' + q + '”';
        box.appendChild(p);
        box.hidden = false;
        return;
      }
      var ul = document.createElement('ul');
      ul.className = 'search-hits';
      list.forEach(function (r) {
        var li = document.createElement('li');
        var a = document.createElement('a');
        a.className = 'search-hit';
        a.href = r.href;
        if (r.image) {
          var img = document.createElement('img');
          img.src = r.image; img.alt = ''; img.loading = 'lazy'; img.decoding = 'async';
          a.appendChild(img);
        }
        var body = document.createElement('span');
        body.className = 'search-hit-body';
        var feed = document.createElement('span');
        feed.className = 'search-hit-feed'; feed.textContent = r.feed || '';
        var title = document.createElement('span');
        title.className = 'search-hit-title'; title.textContent = r.title || '';
        var tm = document.createElement('span');
        tm.className = 'search-hit-time'; tm.textContent = r.time || '';
        body.appendChild(feed); body.appendChild(title); body.appendChild(tm);
        a.appendChild(body);
        li.appendChild(a);
        ul.appendChild(li);
      });
      box.appendChild(ul);
      var all = document.createElement('a');
      all.className = 'search-all';
      all.href = '/buscar?q=' + encodeURIComponent(q);
      all.textContent = 'Ver todos los resultados →';
      box.appendChild(all);
      box.hidden = false;
    }

    forms.forEach(function (form) {
      var input = form.querySelector('[data-search-input]');
      var box = form.querySelector('[data-search-results]');
      if (!input || !box) return;
      var timer = 0;

      function run(q) {
        var my = ++seq;
        fetch('/api/search?q=' + encodeURIComponent(q), { headers: { 'Accept': 'application/json' } })
          .then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); })
          .then(function (data) { if (my === seq) render(box, data); })
          .catch(function () { if (my === seq) hideBox(box); });
      }

      input.addEventListener('input', function () {
        var q = input.value.trim();
        window.clearTimeout(timer);
        if (q.length < 2) { seq++; hideBox(box); return; }
        timer = window.setTimeout(function () { run(q); }, 180);
      });
      input.addEventListener('focus', function () {
        if (input.value.trim().length >= 2 && box.hidden) run(input.value.trim());
      });
      input.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') { hideBox(box); input.blur(); }
        if (e.key === 'ArrowDown') {
          var first = box.querySelector('.search-hit');
          if (first) { e.preventDefault(); first.focus(); }
        }
      });
      box.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') { hideBox(box); input.focus(); }
      });
      document.addEventListener('click', function (e) {
        if (!form.contains(e.target)) hideBox(box);
      });
      form.addEventListener('submit', function (e) {
        if (!input.value.trim()) { e.preventDefault(); input.focus(); }
      });
    });
  });

  safe('service-worker', function () {
    if (!('serviceWorker' in navigator)) return;
    // Modo offline: el SW cachea el armazón y las últimas notas abiertas.
    navigator.serviceWorker.register('/sw.js', { scope: '/' }).then(function () {
      // Calienta la biblioteca "Para después" para poder abrirla sin señal
      // (el SW guarda las respuestas HTML de este fetch).
      window.setTimeout(function () {
        if (!navigator.onLine) return;
        fetch('/guardados', { headers: { 'Accept': 'text/html' }, credentials: 'same-origin' })
          .catch(function () {});
      }, 2500);
    }).catch(function (err) {
      if (window.console && console.error) console.error('[rssurrection] sw:', err);
    });
  });

  safe('offline', function () {
    var bar = null;
    function render() {
      var off = navigator.onLine === false;
      if (off) {
        if (!bar) {
          bar = document.createElement('div');
          bar.className = 'offline-bar';
          bar.setAttribute('role', 'status');
          bar.textContent = 'Sin conexión — mostrando lo guardado';
          document.body.appendChild(bar);
        }
        bar.hidden = false;
        bar.classList.add('is-visible');
      } else if (bar) {
        bar.classList.remove('is-visible');
        bar.hidden = true;
      }
    }
    window.addEventListener('offline', function () {
      render();
      toast('Sin conexión — podés seguir con lo guardado');
    });
    window.addEventListener('online', function () {
      render();
      toast('De nuevo en línea');
    });
    render();
  });

  document.documentElement.setAttribute('data-js', 'ok');

  safe('beacon', function () {
    var buildEl = document.querySelector('meta[name="rssr-build"]');
    var build = buildEl ? buildEl.getAttribute('content') : '?';
    function send(kind, detail) {
      try {
        fetch('/api/client-log', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ kind: kind, build: build, js: 'ok', detail: detail }),
          keepalive: true
        }).catch(function () {});
      } catch (e) {}
    }
    send('load', navigator.userAgent.slice(0, 120));
    window.__rssrLogSwipe = send;
  });
})();
