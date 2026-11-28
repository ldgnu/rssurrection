package web

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "rssr_session"
	sessionTTL    = 7 * 24 * time.Hour
	loginPath     = "/login"
)

type loginLimiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func (l *loginLimiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := l.fails[key][:0]
	for _, t := range l.fails[key] {
		if now.Sub(t) < 5*time.Minute {
			recent = append(recent, t)
		}
	}
	l.fails[key] = recent
	return len(recent) >= 5
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.fails[key], time.Now())
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}

func (s *Server) authEnabled() bool {
	return s.cfg.AuthUser != "" && s.cfg.AuthPassword != ""
}

// aiLimiter acota cuántas llamadas al proveedor de IA se aceptan por sesión en
// una ventana de tiempo. Sin esto, un bucle en el front (o dos pestañas
// peleando por el mismo resumen) puede quemar el saldo del proveedor sin que
// nadie lo note: cada request es una llamada paga.
type aiLimiter struct {
	mu    sync.Mutex
	calls map[string][]time.Time
	limit int
	win   time.Duration
}

func newAILimiter(limit int, win time.Duration) *aiLimiter {
	return &aiLimiter{calls: make(map[string][]time.Time), limit: limit, win: win}
}

// allow registra un intento y dice si entra dentro del cupo.
func (l *aiLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	recent := l.calls[key][:0]
	for _, t := range l.calls[key] {
		if now.Sub(t) < l.win {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.limit {
		l.calls[key] = recent
		return false
	}
	recent = append(recent, now)
	l.calls[key] = recent
	return true
}

// aiKey identifica la sesión que está gastando cuota.
func (s *Server) aiKey(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return "s:" + c.Value
	}
	return "ip:" + clientIP(r)
}

func (s *Server) sessionToken(exp int64) string {
	mac := hmac.New(sha256.New, []byte(s.cfg.SigningSecret))
	fmt.Fprintf(mac, "%d", exp)
	return strconv.FormatInt(exp, 10) + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) validSession(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	want := s.sessionToken(exp)
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(want)) == 1
}

func (s *Server) secureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// sessionAuth redirects anonymous visitors to the login panel.
func (s *Server) sessionAuth(next http.Handler) http.Handler {
	if !s.authEnabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == loginPath, p == "/healthz", p == "/readyz", p == "/sw.js",
			strings.HasPrefix(p, "/static/"), p == "/favicon.ico":
			next.ServeHTTP(w, r)
			return
		}
		if s.validSession(r) {
			next.ServeHTTP(w, r)
			return
		}
		_, err := r.Cookie(sessionCookie)
		s.log.Info("session rejected",
			"path", r.URL.Path,
			"cookie_present", err == nil,
			"secure_req", s.secureRequest(r),
			"proto", r.Header.Get("X-Forwarded-Proto"),
			"ua", shortUA(r.UserAgent()))
		http.Redirect(w, r, loginPath+"?next="+r.URL.Path, http.StatusSeeOther)
	})
}

// clientIP devuelve la IP real del cliente para el rate limit de login.
//
// Detrás del túnel de Cloudflare, RemoteAddr es siempre la IP del proxy, así
// que usarla como clave hace que el límite de intentos sea global: cinco
// fallos de cualquiera bloquean a todos. Se prefiere CF-Connecting-IP (que
// Cloudflare sobrescribe y no se puede inyectar desde el exterior), después
// X-Forwarded-For sólo si el peer inmediato es de la red local, y si nada de
// eso es válido se cae a RemoteAddr.
func clientIP(r *http.Request) string {
	if ip := parseIPHeader(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if peer, _, err := net.SplitHostPort(r.RemoteAddr); err == nil && isPrivateIP(peer) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			// La primera entrada es el cliente original.
			if ip := parseIPHeader(parts[0]); ip != "" {
				return ip
			}
		}
	}
	if peer, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return peer
	}
	return r.RemoteAddr
}

// parseIPHeader valida que el valor sea una IP y la devuelve normalizada.
func parseIPHeader(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	ip := net.ParseIP(v)
	if ip == nil {
		return ""
	}
	return ip.String()
}

// isPrivateIP reporta si la IP es de loopback, red privada, link-local o la
// red de Tailscale (100.64/10), donde vive el reverse proxy de la casa.
func isPrivateIP(s string) bool {
	ip := net.ParseIP(s)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil && ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return false
}

func shortUA(ua string) string {
	if len(ua) > 70 {
		return ua[:70]
	}
	return ua
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() || s.validSession(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	s.renderLogin(w, r, http.StatusOK, "")
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.authEnabled() {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	ip := clientIP(r)
	if s.limiter.blocked(ip) {
		s.renderLogin(w, r, http.StatusTooManyRequests, "Demasiados intentos. Esperá unos minutos.")
		return
	}
	if err := r.ParseForm(); err != nil {
		s.renderLogin(w, r, http.StatusBadRequest, "Formulario inválido.")
		return
	}
	user := strings.TrimSpace(r.PostFormValue("usuario"))
	pass := r.PostFormValue("clave")

	okUser := subtle.ConstantTimeCompare([]byte(user), []byte(s.cfg.AuthUser)) == 1
	okPass := subtle.ConstantTimeCompare([]byte(pass), []byte(s.cfg.AuthPassword)) == 1
	if !okUser || !okPass {
		s.limiter.fail(ip)
		s.log.Warn("login failed", "user", user)
		time.Sleep(300 * time.Millisecond)
		s.renderLogin(w, r, http.StatusUnauthorized, "Usuario o contraseña incorrectos.")
		return
	}

	s.limiter.reset(ip)
	exp := time.Now().Add(sessionTTL).Unix()
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    s.sessionToken(exp),
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(exp, 0),
	})
	next := r.PostFormValue("next")
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	http.Redirect(w, r, loginPath, http.StatusSeeOther)
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, status int, msg string) {
	t, ok := s.pages["login"]
	if !ok {
		http.Error(w, "login no disponible", http.StatusInternalServerError)
		return
	}
	data := s.baseData("Entrar", "")
	data.Bare = true
	data.LoginError = msg
	data.LoginNext = r.URL.Query().Get("next")
	if data.LoginNext == "" {
		data.LoginNext = r.PostFormValue("next")
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := t.ExecuteTemplate(w, "layout", data); err != nil {
		s.log.Error("login render failed", "error", err)
	}
}
