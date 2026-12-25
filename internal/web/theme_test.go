package web

import (
	"path/filepath"
	"testing"
)

func TestThemeStatePersistsAndPreservesReadLog(t *testing.T) {
	t.Setenv("STATE_PATH", filepath.Join(t.TempDir(), "state.json"))
	if got := themeState(); got != "auto" {
		t.Fatalf("tema inicial = %q", got)
	}
	noteRead("abc", true)
	setThemeState("sepia")
	if got := themeState(); got != "sepia" {
		t.Fatalf("tema guardado = %q", got)
	}
	if got := readLogKeys(); len(got) != 1 || got[0] != "abc" {
		t.Fatalf("se perdió el read-log al guardar tema: %v", got)
	}
	noteRead("def", true)
	if got := themeState(); got != "sepia" {
		t.Fatalf("se perdió el tema al guardar read-log: %q", got)
	}
	setThemeState("invalido")
	if got := themeState(); got != "auto" {
		t.Fatalf("tema inválido debería caer a auto, dio %q", got)
	}
}
