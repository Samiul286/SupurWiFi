package admin

import (
        "encoding/json"
        "net/http"
        "time"

        "bago/internal/store"
)

func writeJSONHeaders(w http.ResponseWriter) {
        w.Header().Set("Content-Type", "application/json")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
        writeJSONHeaders(w)
        w.WriteHeader(status)
        _ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, code string) {
        writeJSON(w, status, map[string]any{"error": map[string]string{"code": code}})
}

// ctxKey carries the session through the request context.
type ctxKey int

const (
        ctxSession ctxKey = iota
        ctxAdmin
        ctxCSRF
)

// adminJSON is the account shape on the wire.
type adminJSON struct {
        ID        string `json:"id"`
        Username  string `json:"username"`
        Role      string `json:"role"`
        Active    bool   `json:"active"`
        CreatedAt string `json:"created_at"`
}

func adminToJSON(a *store.Admin) adminJSON {
        return adminJSON{ID: a.ID, Username: a.Username, Role: a.Role, Active: a.Active,
                CreatedAt: time.Unix(a.CreatedAt, 0).UTC().Format(time.RFC3339)}
}

// userView is the login/me user object.
type userView struct {
        ID        string `json:"id"`
        Username  string `json:"username"`
        Role      string `json:"role"`
        Active    bool   `json:"active"`
        CreatedAt string `json:"created_at"`
}

func userViewOf(a *store.Admin) userView {
        return userView{ID: a.ID, Username: a.Username, Role: a.Role, Active: a.Active,
                CreatedAt: time.Unix(a.CreatedAt, 0).UTC().Format(time.RFC3339)}
}

// entityView is the entity block of /auth/me (currency first — verified live).
type entityView struct {
        Currency string `json:"currency"`
        Name     string `json:"name"`
        TimeZone string `json:"time_zone"`
}

// authLogin handles POST /auth/login.
func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodPost {
                http.NotFound(w, r) // verified: GET /auth/login → 404 page not found
                return
        }
        var body struct {
                Username string `json:"username"`
                Password string `json:"password"`
        }
        if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        a, err := s.Engine.Store.AdminByUsername(body.Username)
        if err != nil || !a.Active {
                s.Engine.Store.AddSecurityEvent("login_failed", map[string]any{"username": body.Username}, time.Now())
                writeJSONError(w, http.StatusUnauthorized, "invalid_credentials")
                return
        }
        if !passwordOK(a.PasswordHash, body.Password) {
                s.Engine.Store.AddSecurityEvent("login_failed", map[string]any{"username": body.Username}, time.Now())
                writeJSONError(w, http.StatusUnauthorized, "invalid_credentials")
                return
        }
        token, _, err := store.NewToken()
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        sess, csrf, err := s.Engine.Store.CreateAdminSession(token, a.ID, clientIP(r), time.Now())
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        _ = sess
        http.SetCookie(w, &http.Cookie{
                Name: "bago_admin", Value: token, Path: "/", MaxAge: 7776000,
                HttpOnly: true, SameSite: http.SameSiteStrictMode,
        })
        writeJSON(w, http.StatusOK, map[string]any{"csrf_token": csrf, "user": userViewOf(a)})
}

// authMe handles GET /auth/me (rotates the rolling CSRF token).
func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodGet {
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                return
        }
        sess, a := r.Context().Value(ctxSession).(*store.AdminSession), r.Context().Value(ctxAdmin).(*store.Admin)
        csrf, err := s.Engine.Store.RotateSessionCSRF(sess.TokenHash, time.Now())
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        ent := s.Engine.Entity()
        writeJSON(w, http.StatusOK, map[string]any{
                "csrf_token": csrf,
                "entity":    entityView{Currency: ent.Currency, Name: ent.Name, TimeZone: ent.TimeZone},
                "user":      userViewOf(a),
        })
}

// authLogout handles POST /auth/logout (verified response: {"ok":true}).
func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodPost {
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                return
        }
        sess := r.Context().Value(ctxSession).(*store.AdminSession)
        _ = s.Engine.Store.DeleteAdminSession(sess.TokenHash)
        writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// authPassword handles POST /auth/password (signs out every device).
func (s *Server) authPassword(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodPost {
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
                return
        }
        a := r.Context().Value(ctxAdmin).(*store.Admin)
        var body struct {
                Password string `json:"password"`
        }
        if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
                writeJSONError(w, http.StatusBadRequest, "invalid_input")
                return
        }
        if len(body.Password) < 8 || len(body.Password) > 72 {
                writeJSONError(w, http.StatusBadRequest, "invalid_password")
                return
        }
        hash, err := hashPassword(body.Password)
        if err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        if err := s.Engine.Store.SetAdminPassword(a.ID, hash, time.Now()); err != nil {
                writeJSONError(w, http.StatusInternalServerError, "backend_unavailable")
                return
        }
        _ = s.Engine.Store.DeleteAdminSessionsOf(a.ID)
        writeJSON(w, http.StatusOK, map[string]bool{"relogin": true, "saved": true})
}

// caDownload serves /bago-ca.crt (admin TLS mode only).
func (s *Server) caDownload(w http.ResponseWriter, r *http.Request) {
        if s.Cfg.AdminTLS && s.CAPath != "" {
                w.Header().Set("Content-Disposition", `attachment; filename="bago-router-ca.crt"`)
                http.ServeFile(w, r, s.CAPath)
                return
        }
        // verified live: the mock 404 keeps the API header set
        w.Header().Set("Cache-Control", "no-store")
        http.NotFound(w, r)
}
