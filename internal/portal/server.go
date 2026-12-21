// Package portal serves the customer captive portal: static files, the
// /api/* JSON endpoints, healthz and OS captive-probe redirects.
package portal

import (
	"net"
	"net/http"
	"strings"
	"time"

	"bago/internal/config"
	"bago/internal/engine"
)

// Server is the portal listener.
type Server struct {
	Cfg    *config.NodeConfig
	Engine *engine.Engine
	mux    *http.ServeMux
}

// NewServer builds the portal HTTP handler.
func NewServer(cfg *config.NodeConfig, eng *engine.Engine) *Server {
	s := &Server{Cfg: cfg, Engine: eng, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	s.mux.Handle("/portal/", s.staticHandler())
	s.mux.HandleFunc("/cgi-bin/capport-api.sh", s.capport)
	s.mux.HandleFunc("/api/", s.apiDispatch)
	s.mux.HandleFunc("/", s.captiveRedirect)
}

// Handler returns the wrapped handler for http.Serve.
func (s *Server) Handler() http.Handler {
	return s.withHeaders(s.mux)
}

// withHeaders applies the shared security headers (verified live).
func (s *Server) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy",
			"default-src 'self'; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// lanIP returns the router LAN address used in captive redirects.
func (s *Server) lanIP() string {
	subnet := s.Cfg.Network.LanSubnet
	if i := strings.Index(subnet, "/"); i > 0 {
		return subnet[:i]
	}
	return subnet
}

// captiveRedirect answers OS probes: port 80 traffic lands here after the
// nft NAT redirect, so any unknown path bounces into the portal with a
// bodyless 302 Found.
func (s *Server) captiveRedirect(w http.ResponseWriter, r *http.Request) {
	target := "http://" + s.lanIP() + "/portal/?cp=1"
	if r.URL.Path == "/" {
		target = "http://" + s.lanIP() + "/portal/"
	}
	w.Header().Set("Location", target)
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusFound)
}

// resolveDevice maps the HTTP request to (mac, ip, clientIP).
func (s *Server) resolveDevice(r *http.Request) (mac, ip, clientIP string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	clientIP = host
	mac, ip = s.Engine.Plat.DeviceIdent(r.RemoteAddr)
	return mac, ip, clientIP
}

// staticHandler serves /usr/share/bago/portal with no-store caching.
func (s *Server) staticHandler() http.Handler {
	fs := http.FileServer(http.Dir(s.Cfg.PortalDir))
	return http.StripPrefix("/portal/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		fs.ServeHTTP(w, r)
	}))
}

// ListenAndServe starts the portal listener.
func (s *Server) ListenAndServe(addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}
