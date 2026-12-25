/* Aplica el tema antes del primer pintado.
   El servidor ya manda data-theme en el HTML (preferencia guardada en STATE_PATH).
   localStorage queda sólo como respaldo/migración de la elección vieja. */
(function () {
  try {
    var d = document.documentElement;
    var server = d.getAttribute('data-theme');
    if (server && server !== 'auto') return;
    var t = localStorage.getItem('rssr-theme');
    if (t && t !== 'auto') d.setAttribute('data-theme', t);
  } catch (e) {}
})();
