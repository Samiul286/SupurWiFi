package admin

import (
	"crypto/tls"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"bago/assets"
	"bago/internal/config"
	"bago/internal/engine"
)

// Server is the admin listener.
type Server struct {
	Cfg    *config.NodeConfig
	Engine *engine.Engine
	CAPath string
	mux    *http.ServeMux
}

// NewServer builds the admin handler tree.
func NewServer(cfg *config.NodeConfig, eng *engine.Engine) *Server {
	s := &Server{Cfg: cfg, Engine: eng, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	// dashboard SPA (embedded ui/*) — full security header set incl. CSP
	uiFS := s.withStaticHeaders(http.FileServer(http.FS(assets.UI())))
	for _, p := range []string{"/app.js", "/app.css", "/fas.js", "/fas.css", "/i18n.js",
		"/i18n/", "/print-land.css", "/print-port.css", "/manifest.json", "/sw.js",
		"/fonts/", "/icons/"} {
		s.mux.Handle(p, uiFS)
	}
	s.mux.Handle("/fas-config.json", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	s.mux.HandleFunc("/", s.spaIndex)
	s.mux.HandleFunc("/bago-ca.crt", s.caDownload)
	// API responses carry the security set except CSP (verified live)
	s.mux.HandleFunc("/admin/api/v1/", s.withAPIHeaders(s.apiDispatch))
}

// spaIndex serves the shell for "/" only; anything else is a clean Go-style
// 404 (only text/plain + nosniff — verified live).
func (s *Server) spaIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", staticCSP)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Strict-Transport-Security", "max-age=31536000")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	serveAsset(w, r, "index.html")
}

const staticCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// withStaticHeaders is the SPA/asset header set (verified live).
func (s *Server) withStaticHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", staticCSP)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

// withAPIHeaders is the /admin/api/v1 set: everything except CSP (verified
// live, including 401/403/415 responses).
func (s *Server) withAPIHeaders(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		next(w, r)
	}
}

// Handler wraps host checks around the mux.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			h := w.Header()
			h.Set("Cache-Control", "no-store")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Strict-Transport-Security", "max-age=31536000")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Content-Type", "application/json")
			writeJSONError(w, http.StatusMisdirectedRequest, "host_rejected")
			return
		}
		s.mux.ServeHTTP(w, r)
	})
}

// hostAllowed enforces the DNS-rebinding protection allow-list.
func (s *Server) hostAllowed(host string) bool {
	host = strings.TrimSpace(host)
	if host == "" {
		return false
	}
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	for _, allowed := range s.Cfg.AdminHosts {
		if allowed == host || allowed == h {
			return true
		}
	}
	return false
}

// ListenAndServe starts the admin listener (TLS unless the mock profile).
func (s *Server) ListenAndServe(addr string, tlsCert, tlsKey string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if !s.Cfg.AdminTLS || tlsCert == "" {
		return srv.ListenAndServe()
	}
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return srv.ListenAndServeTLS(tlsCert, tlsKey)
}

func serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	f, err := assets.UI().Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	if seeker, ok := f.(interface {
		Read([]byte) (int, error)
		Seek(int64, int) (int64, error)
	}); ok {
		http.ServeContent(w, r, path.Base(name), time.Time{}, seeker)
	}
}
