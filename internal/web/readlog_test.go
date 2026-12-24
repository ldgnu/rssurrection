package web

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ldgnu/rssurrection/internal/freshrss"
)

func TestReadLogNoteUndoAndPersist(t *testing.T) {
	t.Setenv("STATE_PATH", filepath.Join(t.TempDir(), "state.json"))

	noteRead("111", true)
	noteRead("222", true)
	noteRead("111", true) // re-leer la mueve al frente sin duplicar
	got := readLogKeys()
	if len(got) != 2 || got[0] != "111" || got[1] != "222" {
		t.Fatalf("orden/duplicados: %v", got)
	}
	if lbl := readCountLabel(); lbl != "2" {
		t.Fatalf("contador = %q, quiero 2", lbl)
	}

	noteRead("111", false)
	if got = readLogKeys(); len(got) != 1 || got[0] != "222" {
		t.Fatalf("deshacer no quitó la nota: %v", got)
	}

	// Persistencia: se relee del disco (otra "instancia") y mantiene el tope.
	for i := 0; i < readLogMax+25; i++ {
		noteRead(fmt.Sprintf("k%d", i), true)
	}
	if got = readLogKeys(); len(got) != readLogMax {
		t.Fatalf("tope = %d, quiero %d", len(got), readLogMax)
	}
	if lbl := readCountLabel(); lbl != "200+" {
		t.Fatalf("contador lleno = %q, quiero 200+", lbl)
	}
}

func TestArticleItemRoundTrip(t *testing.T) {
	key := "1798097494920062"
	a := freshrss.Article{Key: key, Title: "Título", Author: "Autor", Link: "https://x.test/a",
		FeedID: "feed/9", FeedTitle: "Fuente", ContentHTML: "<p>hola</p>", Read: true, Starred: true}
	back := a.Item().Article()
	if back.Key != key || back.Title != a.Title || back.Link != a.Link || !back.Read || !back.Starred {
		t.Fatalf("round-trip distinto: %+v", back)
	}
}
