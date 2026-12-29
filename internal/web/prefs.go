package web

import (
	"encoding/json"
	"net/http"
	"strings"
)

// prefsState guarda las preferencias del lector (notas, palabras bloqueadas y
// gestos) en el mismo JSON de STATE_PATH que el read-log y el tema, para que
// iPhone y escritorio compartan lo mismo.
type prefsState struct {
	Notes  map[string]string `json:"notes,omitempty"`
	Block  []string          `json:"block,omitempty"`
	Triage *bool             `json:"triage,omitempty"`
}

// prefsResponse es lo que ve el cliente: siempre completo, con defaults.
type prefsResponse struct {
	Notes  map[string]string `json:"notes"`
	Block  []string          `json:"block"`
	Triage bool              `json:"triage"`
	Stored bool              `json:"stored"`
}

const (
	prefsMaxNotes   = 500
	prefsMaxNoteLen = 4000
	prefsMaxBlock   = 200
	prefsMaxWordLen = 100
)

func boolPtr(b bool) *bool { return &b }

func sanitizePrefs(p prefsState) prefsState {
	out := prefsState{}
	if p.Triage != nil {
		out.Triage = boolPtr(*p.Triage)
	}
	if len(p.Notes) > 0 {
		out.Notes = make(map[string]string, len(p.Notes))
		for k, v := range p.Notes {
			k = strings.TrimSpace(k)
			if k == "" || len(out.Notes) >= prefsMaxNotes {
				continue
			}
			v = strings.TrimSpace(v)
			if len(v) > prefsMaxNoteLen {
				v = v[:prefsMaxNoteLen]
			}
			if v == "" {
				continue
			}
			out.Notes[k] = v
		}
	}
	if len(p.Block) > 0 {
		seen := map[string]bool{}
		out.Block = make([]string, 0, len(p.Block))
		for _, w := range p.Block {
			w = strings.ToLower(strings.TrimSpace(w))
			if len(w) < 2 || len(w) > prefsMaxWordLen || seen[w] {
				continue
			}
			seen[w] = true
			out.Block = append(out.Block, w)
			if len(out.Block) >= prefsMaxBlock {
				break
			}
		}
	}
	return out
}

func prefsLoadLocked() (prefsState, bool) {
	f := stateLoadLocked()
	if f.Prefs == nil {
		return prefsState{}, false
	}
	return sanitizePrefs(*f.Prefs), true
}

func prefsCurrent() prefsResponse {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	p, stored := prefsLoadLocked()
	resp := prefsResponse{Notes: map[string]string{}, Block: []string{}, Triage: true, Stored: stored}
	if p.Triage != nil {
		resp.Triage = *p.Triage
	}
	if p.Notes != nil {
		resp.Notes = p.Notes
	}
	if p.Block != nil {
		resp.Block = p.Block
	}
	return resp
}

// setPrefsState guarda las preferencias preservando read-log y tema.
func setPrefsState(p prefsState) {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	f := stateLoadLocked()
	s := sanitizePrefs(p)
	f.Prefs = &s
	stateSaveLocked(f)
}

// prefsJSON devuelve las preferencias serializadas para embeberlas en el HTML
// (json.Marshal escapa <, > y & así que es seguro dentro de <script>).
func prefsJSON() string {
	b, err := json.Marshal(prefsCurrent())
	if err != nil {
		return "{}"
	}
	return string(b)
}

// handlePrefs devuelve las preferencias del lector (GET) o las actualiza (POST
// parcial: sólo los campos presentes en el body).
func (s *Server) handlePrefs(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		writeJSON(w, http.StatusOK, prefsCurrent())
		return
	}
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "cross-origin request refused"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	var req struct {
		Notes  map[string]string `json:"notes"`
		Block  []string          `json:"block"`
		Triage *bool             `json:"triage"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid body"})
		return
	}
	readLogMu.Lock()
	cur, stored := prefsLoadLocked()
	if !stored {
		cur = prefsState{Triage: boolPtr(true)}
	}
	if req.Notes != nil {
		cur.Notes = req.Notes
	}
	if req.Block != nil {
		cur.Block = req.Block
	}
	if req.Triage != nil {
		cur.Triage = req.Triage
	}
	readLogMu.Unlock()
	setPrefsState(cur)
	writeJSON(w, http.StatusOK, prefsCurrent())
}
