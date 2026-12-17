package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"net/url"
)

// TokenHeader permette a client non-browser (es. la seconda istanza) di autenticarsi.
const TokenHeader = "X-NetRunner-Token"

// NewToken genera un token casuale di 32 byte in esadecimale.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Server) cookieName() string { return "netrunner_" + s.port }

func (s *Server) tokenOK(v string) bool {
	return v != "" && subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1
}

func (s *Server) authenticated(r *http.Request) bool {
	if s.tokenOK(r.Header.Get(TokenHeader)) {
		return true
	}
	c, err := r.Cookie(s.cookieName())
	return err == nil && s.tokenOK(c.Value)
}

// hostOK accetta solo richieste indirizzate all'origine locale (protegge dal DNS rebinding).
func (s *Server) hostOK(host string) bool {
	return host == "127.0.0.1:"+s.port || host == "localhost:"+s.port
}

func (s *Server) originOK(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Path != "" && u.Path != "/" {
		return false
	}
	return s.hostOK(u.Host)
}

// csp è la Content-Security-Policy dell'interfaccia: solo script, stili e
// connessioni dalla nostra origine, niente codice inline, niente frame. È una
// seconda difesa contro l'XSS (i testi sono già inseriti con textContent).
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; " +
	"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// cspStatic vale per la pagina "sessione non valida", che ha lo stile inline.
const cspStatic = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'"

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// guard applica i controlli di sicurezza a tutte le richieste.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", csp)

		if !s.hostOK(r.Host) {
			http.Error(w, "host non consentito", http.StatusForbidden)
			return
		}
		// Un header personalizzato non può essere inviato da un'altra origine senza
		// preflight CORS (che qui non è mai concesso): chi presenta il token
		// nell'header è un client locale (es. la seconda istanza), non un sito web.
		if !isSafeMethod(r.Method) && !s.tokenOK(r.Header.Get(TokenHeader)) {
			// Le richieste che modificano dati o lanciano processi devono arrivare
			// dalla nostra pagina: Origin obbligatorio e uguale all'origine locale.
			if !s.originOK(r.Header.Get("Origin")) {
				writeError(w, http.StatusForbidden, "origine non consentita")
				return
			}
		}
		if r.URL.Path == "/auth" {
			next.ServeHTTP(w, r)
			return
		}
		if !s.authenticated(r) {
			if r.URL.Path == "/" || r.URL.Path == "/index.html" {
				writeUnauthorizedPage(w)
				return
			}
			writeError(w, http.StatusUnauthorized, "non autorizzato")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleAuth scambia il token dell'URL con un cookie HttpOnly e toglie il token dall'URL.
func (s *Server) handleAuth(w http.ResponseWriter, r *http.Request) {
	if !s.tokenOK(r.URL.Query().Get("token")) {
		writeUnauthorizedPage(w)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(),
		Value:    s.token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// writeUnauthorizedPage risponde 401 con la pagina "sessione non valida".
func writeUnauthorizedPage(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", cspStatic)
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = w.Write([]byte(unauthorizedPage))
}

const unauthorizedPage = `<!doctype html><html lang="it"><meta charset="utf-8"><title>NetRunner</title>
<body style="background:#111;color:#ddd;font-family:system-ui;padding:3rem">
<h1>NetRunner</h1><p>Sessione non valida. Avvia <b>netrunner</b> (o rilancialo): aprirà il browser con un link valido.</p>
</body></html>`
