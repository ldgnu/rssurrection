package discover

import (
	"context"
	"testing"
	"time"
)

func TestCatalog(t *testing.T) {
	if len(load()) < 50 {
		t.Fatalf("catálogo corto: %d", len(load()))
	}
	if got := Search("ciberseguridad"); len(got) < 5 {
		t.Fatalf("búsqueda por categoría: %d", len(got))
	}
	if got := Search("tecnologia"); len(got) < 3 {
		t.Fatalf("búsqueda sin acento: %d", len(got))
	}
	if got := Search("ars"); len(got) == 0 {
		t.Fatal("búsqueda por nombre")
	}
	if got := TopicFeeds("inteligencia artificial"); len(got) != 2 {
		t.Fatalf("temas: %d", len(got))
	}
	if got := TopicFeeds(""); got != nil {
		t.Fatal("tema vacío debe ser nil")
	}
}
func TestSite(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	feeds, err := Site(ctx, "https://blog.cloudflare.com")
	if err != nil {
		t.Skipf("sin red: %v", err)
	}
	t.Logf("encontrados: %d", len(feeds))
	for _, f := range feeds {
		t.Logf("  %s -> %s", f.Name, f.URL)
	}
	if len(feeds) == 0 {
		t.Fatal("no encontró feeds")
	}
}
