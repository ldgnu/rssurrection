package web

import (
	"encoding/json"
	"net/http"
	"strings"
)

// handleMode cambia entre "calmado" y "completo". El modo viaja en dos
// lugares: una cookie para el HTML de la próxima carga y localStorage para que
// el JS no tenga que esperar.
func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "calmado" && mode != "completo" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid mode"})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "rssr_modo",
		Value:    mode,
		Path:     "/",
		HttpOnly: false, // el JS también lo necesita
		Secure:   s.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   60 * 60 * 24 * 365,
	})
	writeJSON(w, http.StatusOK, map[string]any{"mode": mode})
}
