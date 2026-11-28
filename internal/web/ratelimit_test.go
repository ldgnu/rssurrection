package web

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	cases := []struct {
		name string
		ra   string
		hdr  map[string]string
		want string
	}{
		{"CF gana siempre", "172.18.0.5:443", map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}, "203.0.113.9"},
		{"CF invalida se ignora", "172.18.0.5:443", map[string]string{"Cf-Connecting-Ip": "no-soy-ip"}, "172.18.0.5"},
		{"XFF solo desde peer privado", "172.18.0.5:443", map[string]string{"X-Forwarded-For": "198.51.100.7, 10.0.0.1"}, "198.51.100.7"},
		{"XFF ignorado desde peer publico", "203.0.113.50:443", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "203.0.113.50"},
		{"sin headers", "172.18.0.5:443", nil, "172.18.0.5"},
		{"tailscale es privada", "100.64.0.9:443", map[string]string{"X-Forwarded-For": "198.51.100.20"}, "198.51.100.20"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/login", nil)
		r.RemoteAddr = c.ra
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("%s: clientIP = %q, quería %q", c.name, got, c.want)
		}
	}
}

func TestAILimiterAllow(t *testing.T) {
	l := newAILimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if !l.allow("s:abc") {
			t.Fatalf("llamada %d debería entrar", i+1)
		}
	}
	if l.allow("s:abc") {
		t.Error("la cuarta debería rebotar")
	}
	if !l.allow("s:otra") {
		t.Error("otra sesión no debería estar limitada")
	}
}

func TestLoginLimiterPorIPNoGlobal(t *testing.T) {
	// Regresión: antes la clave era RemoteAddr, así que todos compartían cupo.
	l := &loginLimiter{fails: map[string][]time.Time{}}
	for i := 0; i < 5; i++ {
		l.fail("203.0.113.9")
	}
	if !l.blocked("203.0.113.9") {
		t.Error("la IP atacante debería estar bloqueada")
	}
	if l.blocked("198.51.100.7") {
		t.Error("una IP distinta NO debería quedar bloqueada")
	}
}
