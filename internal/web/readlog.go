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
	Read []string `json:"read"`
}

func readLogLoad() []string {
	b, err := os.ReadFile(readLogPath())
	if err != nil {
		return nil
	}
	var f readLogFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	return f.Read
}

func readLogSave(keys []string) {
	p := readLogPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	b, _ := json.Marshal(readLogFile{Read: keys})
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, p)
	}
}

// noteRead registra una nota como leída (o la quita si se desmarca).
func noteRead(key string, read bool) {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	keys := readLogLoad()
	out := make([]string, 0, len(keys)+1)
	for _, k := range keys {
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
	readLogSave(out)
}

// readLogKeys devuelve las claves leídas, de la más reciente a la más vieja.
func readLogKeys() []string {
	readLogMu.Lock()
	defer readLogMu.Unlock()
	return readLogLoad()
}

func readCountLabel() string {
	n := len(readLogKeys())
	if n >= readLogMax {
		return "200+"
	}
	return strconv.Itoa(n)
}
