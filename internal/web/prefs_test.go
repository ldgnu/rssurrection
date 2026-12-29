package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrefsStatePersistsAndPreservesReadLogAndTheme(t *testing.T) {
	t.Setenv("STATE_PATH", filepath.Join(t.TempDir(), "state.json"))
	if got := prefsCurrent(); got.Stored || !got.Triage || len(got.Block) != 0 || len(got.Notes) != 0 {
		t.Fatalf("defaults inesperados: %+v", got)
	}
	noteRead("abc", true)
	setThemeState("nord")
	setPrefsState(prefsState{
		Notes:  map[string]string{"k1": "nota mía"},
		Block:  []string{"Fútbol", "fútbol", "horóscopo", "x"},
		Triage: boolPtr(false),
	})
	got := prefsCurrent()
	if !got.Stored || got.Triage {
		t.Fatalf("prefs no persistieron: %+v", got)
	}
	if len(got.Block) != 2 || got.Block[0] != "fútbol" || got.Block[1] != "horóscopo" {
		t.Fatalf("bloqueadas mal sanitizadas: %v", got.Block)
	}
	if got.Notes["k1"] != "nota mía" {
		t.Fatalf("nota perdida: %v", got.Notes)
	}
	if k := readLogKeys(); len(k) != 1 || k[0] != "abc" {
		t.Fatalf("se perdió read-log: %v", k)
	}
	if th := themeState(); th != "nord" {
		t.Fatalf("se perdió tema: %q", th)
	}
	// El JSON embebido en el HTML no puede romper un <script>.
	setPrefsState(prefsState{Notes: map[string]string{"k": "</script><b>"}})
	if s := prefsJSON(); strings.Contains(s, "</script>") {
		t.Fatalf("prefsJSON sin escapar: %s", s)
	}
}

func TestHandlePrefsGetPostParcial(t *testing.T) {
	t.Setenv("STATE_PATH", filepath.Join(t.TempDir(), "state.json"))
	s := &Server{}

	do := func(method, body string) prefsResponse {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(method, "/api/prefs", nil)
		} else {
			r = httptest.NewRequest(method, "/api/prefs", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "https://rss.solisjavier.com.ar")
			r.Host = "rss.solisjavier.com.ar"
		}
		w := httptest.NewRecorder()
		s.handlePrefs(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s → %d %s", method, body, w.Code, w.Body.String())
		}
		var resp prefsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("json inválido: %v", err)
		}
		return resp
	}

	do("POST", `{"notes":{"k1":"hola"},"block":["futbol"],"triage":false}`)
	// POST parcial: sólo cambia notas, conserva block y triage.
	got := do("POST", `{"notes":{"k1":"hola","k2":"otra"}}`)
	if len(got.Block) != 1 || got.Triage || len(got.Notes) != 2 || !got.Stored {
		t.Fatalf("merge parcial roto: %+v", got)
	}
	// GET devuelve lo mismo.
	got = do("GET", "")
	if got.Notes["k2"] != "otra" || got.Block[0] != "futbol" || got.Triage {
		t.Fatalf("GET inesperado: %+v", got)
	}
	// POST con triage true solo.
	got = do("POST", `{"triage":true}`)
	if !got.Triage || len(got.Block) != 1 {
		t.Fatalf("triage parcial roto: %+v", got)
	}
	// Cross-origin bloqueado.
	r := httptest.NewRequest("POST", "/api/prefs", strings.NewReader(`{"triage":false}`))
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	s.handlePrefs(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin no bloqueado: %d", w.Code)
	}
}
