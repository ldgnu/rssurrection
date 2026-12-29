package web

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/ldgnu/rssurrection/internal/ai"
)

func TestSummaryErrMessage(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"nota corta", ai.ErrTooShort, "La nota es muy corta para resumirla con IA."},
		{"envuelto", fmt.Errorf("wrap: %w", ai.ErrTooShort), "La nota es muy corta para resumirla con IA."},
		{"sin saldo", &ai.StatusError{Code: http.StatusPaymentRequired}, (&ai.StatusError{Code: http.StatusPaymentRequired}).Reason()},
		{"generico", errors.New("boom"), "No se pudo resumir la nota."},
	}
	for _, c := range cases {
		if got := summaryErrMessage(c.err); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
