package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// readLog guarda las últimas notas marcadas como leídas desde RSSurrection.
// FreshRSS no permite listar el stream de leídas (responde 400), así que la
// pestaña "Leídos" se arma con este registro persistido en disco.
// El mismo archivo guarda el tema elegido: así queda prendido en todos los
// dispositivos y no "se readapta" al sistema al volver a abrir la app.
const readLogMax = 200

var (
	readLogMu   sync.Mutex
	readLogPath = func() string {
		if p := strings.TrimSpace(os.Getenv("STATE_PATH")); p != "" {
			return p
		}
		return "/tmp/rssurrection-state.json"
	}
)

type readLogFile struct {
	Read  []string    `json:"read"`
	Theme string      `json:"theme,omitempty"`
	Prefs *prefsState `json:"prefs,omitempty"`
}

func stateLoadLocked() readLogFile {
	b, err := os.ReadFile(readLogPath())
	if err != nil {
		return readLogFile{Read: []string{}}
	}
	var f readLogFile
	if json.Unmarshal(b, &f) != nil {
		return readLogFile{Read: []string{}}
	}
	if f.Read == nil {
		f.Read = []string{}
	}
	return f
}

func stateSaveLocked(f readLogFile) {
	p := readLogPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	b, _ := json.Marshal(f)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, p)
	}
}

// noteRead registra una nota como leída (o la quita si se desmarca).
func noteRead(key string, read bool) {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	f := stateLoadLocked()
	out := make([]string, 0, len(f.Read)+1)
	for _, k := range f.Read {
		if k != key {
			out = append(out, k)
		}
	}
	if read {
		out = append([]string{key}, out...)
		if len(out) > readLogMax {
			out = out[:readLogMax]
		}
	}
	f.Read = out
	stateSaveLocked(f)
}

// readLogKeys devuelve las claves leídas, de la más reciente a la más vieja.
func readLogKeys() []string {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	return stateLoadLocked().Read
}

func readCountLabel() string {
	n := len(readLogKeys())
	if n >= readLogMax {
		return "200+"
	}
	return strconv.Itoa(n)
}

var validThemes = map[string]bool{
	"auto": true, "light": true, "sepia": true, "contrast": true,
	"nord": true, "solarized": true, "gruvbox": true,
}

func themeState() string {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	t := stateLoadLocked().Theme
	if !validThemes[t] {
		return "auto"
	}
	return t
}

func setThemeState(theme string) {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	f := stateLoadLocked()
	f.Theme = theme
	stateSaveLocked(f)
}
