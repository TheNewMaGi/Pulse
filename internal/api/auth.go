package api

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"html/template"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pulse/internal/config"
)

//go:embed login.html
var loginHTML string

var loginTmpl = template.Must(template.New("login").Parse(loginHTML))

type attempt struct {
	count int
	reset time.Time
}

type auth struct {
	user     string
	hash     []byte
	ttl      time.Duration
	mu       sync.Mutex
	sessions map[string]time.Time
	fails    map[string]attempt
}

func newAuth(cfg config.Config) *auth {
	return &auth{
		user:     cfg.User,
		hash:     []byte(cfg.PasswordHash),
		ttl:      time.Duration(cfg.SessionHours) * time.Hour,
		sessions: map[string]time.Time{},
		fails:    map[string]attempt{},
	}
}

// valid reports true when the request carries a live session cookie.
// hashBytes returns the current hash. A password change replaces it.
func (a *auth) hashBytes() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hash
}

func (a *auth) setHash(h string) {
	a.mu.Lock()
	a.hash = []byte(h)
	a.mu.Unlock()
}

func (a *auth) valid(r *http.Request) bool {
	c, err := r.Cookie("pulse_session")
	if err != nil || c.Value == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[c.Value]
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		delete(a.sessions, c.Value)
		return false
	}
	return true
}

func (a *auth) start() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	token := hex.EncodeToString(b)
	a.mu.Lock()
	a.sessions[token] = time.Now().Add(a.ttl)
	a.mu.Unlock()
	return token
}

func (a *auth) stop(token string) {
	a.mu.Lock()
	delete(a.sessions, token)
	a.mu.Unlock()
}

func (a *auth) blocked(ip string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	f, ok := a.fails[ip]
	if !ok || now.After(f.reset) {
		return false
	}
	return f.count >= 10
}

func (a *auth) fail(ip string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f := a.fails[ip]
	if now.After(f.reset) {
		f = attempt{reset: now.Add(15 * time.Minute)}
	}
	f.count++
	a.fails[ip] = f
}

func (a *auth) clearFails(ip string) {
	a.mu.Lock()
	delete(a.fails, ip)
	a.mu.Unlock()
}

func (a *API) loginPage(w http.ResponseWriter, r *http.Request) {
	if a.auth.valid(r) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	a.renderLogin(w, http.StatusOK, "")
}

func (a *API) loginSubmit(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	now := time.Now()
	if a.auth.blocked(ip, now) {
		a.renderLogin(w, http.StatusTooManyRequests, "Too many tries. Wait 15 minutes.")
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderLogin(w, http.StatusBadRequest, "The form did not arrive. Try again.")
		return
	}
	user := r.FormValue("user")
	pass := r.FormValue("password")

	okUser := subtle.ConstantTimeCompare([]byte(user), []byte(a.auth.user)) == 1
	okPass := bcrypt.CompareHashAndPassword(a.auth.hashBytes(), []byte(pass)) == nil
	if !okUser || !okPass {
		a.auth.fail(ip, now)
		a.renderLogin(w, http.StatusUnauthorized, "Wrong user name or password.")
		return
	}
	a.auth.clearFails(ip)
	token := a.auth.start()
	if token == "" {
		a.renderLogin(w, http.StatusInternalServerError, "Could not start a session. Try again.")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "pulse_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.auth.ttl.Seconds()),
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("pulse_session"); err == nil {
		a.auth.stop(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "pulse_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *API) renderLogin(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	data := struct{ Error, User string }{msg, a.auth.user}
	if err := loginTmpl.Execute(w, data); err != nil {
		_, _ = w.Write([]byte("login page error"))
	}
}

// gate closes every path except the login form.
func (a *API) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/login" {
			next.ServeHTTP(w, r)
			return
		}
		if a.auth.valid(r) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/") {
			fail(w, http.StatusUnauthorized, "login required")
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// clientIP uses the proxy header only when the request comes from loopback.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if host == "127.0.0.1" || host == "::1" {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			if first, _, ok := strings.Cut(xff, ","); ok {
				return strings.TrimSpace(first)
			}
			return strings.TrimSpace(xff)
		}
	}
	return host
}
