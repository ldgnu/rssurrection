package freshrss

import "testing"

func TestBodyHTMLPrefersContent(t *testing.T) {
	it := Item{
		Summary: Summary{Content: "resumen corto de 20 chars"},
		Content: Summary{Content: "<p>cuerpo completo de la nota que sigue y sigue</p>"},
	}
	got := it.bodyHTML()
	if got != it.Content.Content {
		t.Fatalf("bodyHTML ignoró Content: %q", got)
	}
}

func TestBodyHTMLFallsBackToSummary(t *testing.T) {
	it := Item{Summary: Summary{Content: "solo resumen"}}
	if got := it.bodyHTML(); got != "solo resumen" {
		t.Fatalf("no usó Summary como respaldo: %q", got)
	}
}
