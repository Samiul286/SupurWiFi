package admin

import (
        "context"
        "crypto/sha256"
        "encoding/hex"
        "net"
        "net/http"
        "strings"
        "time"

        "bago/internal/store"
        "golang.org/x/crypto/bcrypt"
)

// apiDispatch is the /admin/api/v1 router. Auth endpoints are public; the
// rest require a session cookie, a CSRF token on mutations and the right role.
func (s *Server) apiDispatch(w http.ResponseWriter, r *http.Request) {
        path := strings.TrimPrefix(r.URL.Path, "/admin/api/v1")

        // public auth endpoints
        switch path {
        case "/auth/login":
                s.authLogin(w, r)
                return
        case "/fas/login", "/fas/recover", "/fas/reset":
                // cloud endpoints exist only in FAS mode
                http.NotFound(w, r)
                return
        }

        // json content-type gate (skip bodyless DELETE requests)
        if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && r.Method != http.MethodDelete {
                ct := r.Header.Get("Content-Type")
                if !strings.HasPrefix(ct, "application/json") {
                        writeJSONError(w, http.StatusUnsupportedMediaType, "json_required")
                        return
                }
        }

        // session resolution (cookie bago_admin)
        cookie, err := r.Cookie("bago_admin")
        if err != nil || cookie.Value == "" {
                writeJSONError(w, http.StatusUnauthorized, "login_required")
                return
        }
        sess, err := s.Engine.Store.AdminSessionByToken(cookie.Value)
        if err != nil {
                writeJSONError(w, http.StatusUnauthorized, "login_required")
                return
        }
        admin, err := s.Engine.Store.AdminByID(sess.AdminID)
        if err != nil || !admin.Active {
                writeJSONError(w, http.StatusUnauthorized, "login_required")
                return
        }

        // CSRF on mutations (single-use rolling token issued by login/me)
        if r.Method != http.MethodGet && r.Method != http.MethodHead {
                token := r.Header.Get("X-CSRF-Token")
                if token == "" || !csrfMatches(sess, token) {
                        writeJSONError(w, http.StatusForbidden, "csrf_required")
                        return
                }
        }

        s.Engine.Store.TouchAdminSession(sess.TokenHash, time.Now())
        ctx := context.WithValue(r.Context(), ctxSession, sess)
        ctx = context.WithValue(ctx, ctxAdmin, admin)
        r = r.WithContext(ctx)

        need := func(role string) bool {
                rank := map[string]int{"viewer": 1, "operator": 2, "owner": 3}[role]
                return store.Rank(admin.Role) >= rank
        }

        switch path {
        case "/auth/me":
                s.authMe(w, r)
        case "/auth/logout":
                s.authLogout(w, r)
        case "/auth/password":
                s.authPassword(w, r)
        case "/system/status":
                s.systemStatus(w, r)
        case "/system/sync":
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.systemSync(w, r)
        case "/modes":
                s.modes(w, r)
        case "/packages":
                if r.Method == http.MethodGet {
                        if !need("viewer") {
                                writeJSONError(w, http.StatusForbidden, "role_required:viewer")
                                return
                        }
                        s.packagesList(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.packageCreate(w, r)
        case "/vouchers":
                s.vouchersList(w, r)
        case "/batches":
                if r.Method == http.MethodGet {
                        s.batchesList(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.batchCreate(w, r)
        case "/customers":
                if r.Method == http.MethodGet {
                        s.customersList(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.customerCreate(w, r)
        case "/sessions":
                s.sessionsList(w, r)
        case "/restrictions":
                if r.Method == http.MethodGet {
                        s.restrictionsList(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.restrictionsAdd(w, r)
        case "/finance":
                if !need("viewer") {
                        writeJSONError(w, http.StatusForbidden, "role_required:viewer")
                        return
                }
                s.financeGet(w, r)
        case "/designs":
                s.designsGet(w, r)
        case "/admins":
                if !need("owner") {
                        writeJSONError(w, http.StatusForbidden, "role_required:owner")
                        return
                }
                if r.Method == http.MethodGet {
                        s.adminsList(w, r)
                        return
                }
                s.adminCreate(w, r)
        case "/admin-macs":
                if !need("owner") {
                        writeJSONError(w, http.StatusForbidden, "role_required:owner")
                        return
                }
                if r.Method == http.MethodGet {
                        s.adminMACsGet(w, r)
                        return
                }
                if r.Method == http.MethodPost {
                        s.adminMACsAdd(w, r)
                        return
                }
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        case "/network/wan":
                if !need("owner") {
                        writeJSONError(w, http.StatusForbidden, "role_required:owner")
                        return
                }
                if r.Method == http.MethodGet {
                        s.wanGet(w, r)
                        return
                }
                if r.Method == http.MethodPut {
                        s.wanPut(w, r)
                        return
                }
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        case "/network/wireless":
                if !need("owner") {
                        writeJSONError(w, http.StatusForbidden, "role_required:owner")
                        return
                }
                if r.Method == http.MethodGet {
                        s.wirelessGet(w, r)
                        return
                }
                if r.Method == http.MethodPut {
                        s.wirelessPut(w, r)
                        return
                }
                http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
        case "/portal":
                if r.Method == http.MethodGet {
                        s.portalGet(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.portalPut(w, r)
        case "/family":
                if r.Method == http.MethodGet {
                        s.familyGet(w, r)
                        return
                }
                if !need("operator") {
                        writeJSONError(w, http.StatusForbidden, "role_required:operator")
                        return
                }
                s.familyPut(w, r)
        case "/stats/overview":
                s.statsOverview(w, r)
        case "/stats/report":
                s.statsReport(w, r)
        case "/assets":
                if r.Method == http.MethodPost {
                        s.assetPost(w, r)
                        return
                }
                s.apiSubroute(w, r, need)
        default:
                s.apiSubroute(w, r, need)
        }
}

// apiSubroute handles the parameterized paths (/{id}/…).
func (s *Server) apiSubroute(w http.ResponseWriter, r *http.Request, need func(string) bool) {
        path := strings.TrimPrefix(r.URL.Path, "/admin/api/v1")
        seg := strings.Split(strings.Trim(path, "/"), "/")
        if len(seg) < 2 {
                // verified live: unknown API paths (authenticated) are bare Go 404s
                bareNotFound(w)
                return
        }
        mutating := r.Method != http.MethodGet && r.Method != http.MethodHead
        if mutating && !need("operator") {
                writeJSONError(w, http.StatusForbidden, "role_required:operator")
                return
        }
        switch seg[0] {
        case "packages":
                if len(seg) == 2 {
                        if r.Method == http.MethodPut {
                                s.packageUpdate(w, r, seg[1])
                                return
                        }
                        writeJSONError(w, http.StatusNotFound, "not_found")
                        return
                }
        case "batches":
                if len(seg) == 2 && r.Method == http.MethodDelete {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.batchDelete(w, r, seg[1])
                        return
                }
                if len(seg) == 3 {
                        switch seg[2] {
                        case "codes":
                                s.batchCodes(w, r, seg[1])
                                return
                        case "archive":
                                s.batchArchive(w, r, seg[1])
                                return
                        case "cost":
                                s.batchCost(w, r, seg[1])
                                return
                        }
                }
        case "vouchers":
                if len(seg) == 2 {
                        if r.Method == http.MethodGet {
                                s.vouchersList(w, r)
                                return
                        }
                        writeJSONError(w, http.StatusNotFound, "not_found")
                }
                if len(seg) == 3 {
                        switch seg[2] {
                        case "status":
                                s.voucherStatus(w, r, seg[1])
                                return
                        case "reset-device":
                                s.voucherResetDevice(w, r, seg[1])
                                return
                        }
                }
        case "customers":
                if len(seg) == 2 {
                        if r.Method == http.MethodPut {
                                s.customerUpdate(w, r, seg[1])
                                return
                        }
                        if r.Method == http.MethodDelete {
                                if !need("owner") {
                                        writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                        return
                                }
                                s.customerDelete(w, r, seg[1])
                                return
                        }
                        writeJSONError(w, http.StatusNotFound, "not_found")
                        return
                }
                if len(seg) == 3 && seg[2] == "grants" {
                        s.grantCreate(w, r, seg[1])
                        return
                }
        case "grants":
                if len(seg) == 3 && seg[2] == "active" {
                        s.grantActive(w, r, seg[1])
                        return
                }
        case "devices":
                if len(seg) == 3 {
                        switch seg[2] {
                        case "primary":
                                s.devicePrimary(w, r, seg[1])
                                return
                        case "unbind":
                                s.deviceUnbind(w, r, seg[1])
                                return
                        }
                }
        case "sessions":
                if len(seg) == 3 && seg[2] == "kick" {
                        s.sessionKick(w, r, seg[1])
                        return
                }
        case "restrictions":
                if len(seg) == 2 && r.Method == http.MethodDelete {
                        s.restrictionsDelete(w, r, seg[1])
                        return
                }
        case "finance":
                if len(seg) == 2 && seg[1] == "entries" && r.Method == http.MethodPost {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.financeEntryCreate(w, r)
                        return
                }
                if len(seg) == 3 && seg[1] == "entries" && seg[2] != "" && r.Method == http.MethodDelete {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.financeEntryDelete(w, r, seg[2])
                        return
                }
                if len(seg) == 2 && seg[1] == "recurring" && r.Method == http.MethodPost {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.financeRecurringCreate(w, r)
                        return
                }
                if len(seg) == 4 && seg[1] == "recurring" && seg[3] == "end" {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.financeRecurringEnd(w, r, seg[2])
                        return
                }
        case "designs":
                if len(seg) == 2 && r.Method == http.MethodPut {
                        s.designPut(w, r, seg[1])
                        return
                }
        case "assets":
                if len(seg) == 2 {
                        if r.Method == http.MethodPost {
                                s.assetPost(w, r)
                                return
                        }
                        s.assetGet(w, r, seg[1])
                        return
                }
        case "admins":
                if len(seg) == 2 && r.Method == http.MethodPatch {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.adminPatch(w, r, seg[1])
                        return
                }
        case "admin-macs":
                if len(seg) == 2 && r.Method == http.MethodDelete {
                        if !need("owner") {
                                writeJSONError(w, http.StatusForbidden, "role_required:owner")
                                return
                        }
                        s.adminMACsDelete(w, r, seg[1])
                        return
                }
        }
        // verified live: unmatched sub-paths are bare Go 404s
        bareNotFound(w)
}

// bareNotFound strips the API header set before the Go-default 404.
func bareNotFound(w http.ResponseWriter) {
        h := w.Header()
        for _, k := range []string{"Cache-Control", "Referrer-Policy", "Strict-Transport-Security", "X-Frame-Options"} {
                h.Del(k)
        }
        http.NotFound(w, nil)
}

// --- helpers -----------------------------------------------------------

func csrfMatches(sess *store.AdminSession, token string) bool {
        sum := sha256.Sum256([]byte(token))
        return hex.EncodeToString(sum[:]) == hex.EncodeToString(sess.CSRFHash)
}

func passwordOK(hash, password string) bool {
        return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func hashPassword(password string) (string, error) {
        if len(password) < 8 || len(password) > 72 {
                return "", errInvalidPassword
        }
        b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
        return string(b), err
}

var errInvalidPassword = &invalidPasswordError{}

type invalidPasswordError struct{}

func (*invalidPasswordError) Error() string { return "invalid_password" }

func clientIP(r *http.Request) string {
        host, _, err := net.SplitHostPort(r.RemoteAddr)
        if err != nil {
                return r.RemoteAddr
        }
        return host
}
