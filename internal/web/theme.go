package web

import (
	"encoding/json"
	"net/http"
	"strings"
)

func themeColorFor(theme string) string {
	switch theme {
	case "light":
		return "#faf5ec"
	case "sepia":
		return "#f0e6d2"
	case "contrast":
		return "#000000"
	case "nord":
		return "#2e3440"
	case "solarized":
		return "#fdf6e3"
	case "gruvbox":
		return "#282828"
	}
	return ""
}

// handleTheme guarda el tema elegido en el estado del servidor (STATE_PATH)
// para que quede fijo en todos los dispositivos y no siga al sistema al abrir.
func (s *Server) handleTheme(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxStarBody)
	var req struct {
		Theme string `json:"theme"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	theme := strings.ToLower(strings.TrimSpace(req.Theme))
	if !validThemes[theme] {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid theme"})
		return
	}
	setThemeState(theme)
	writeJSON(w, http.StatusOK, map[string]any{"theme": theme})
}
