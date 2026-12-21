package engine

import (
        "net/http"
        "strings"
        "time"

        "bago/internal/store"
        "bago/internal/vcode"
        "golang.org/x/crypto/bcrypt"
)

// AuthRequest is one sign-in attempt (preview / login / resume).
type AuthRequest struct {
        Kind          string `json:"kind"` // voucher | customer | remembered
        Code          string `json:"voucher_code"`
        Username      string `json:"username"`
        Password      string `json:"password"`
        BindingCode   string `json:"binding_code"`
        RequestID     string `json:"request_id"`
        SwitchID      string `json:"switch_id"`
        ConfirmSwitch bool   `json:"confirm_switch"`

        MAC      string // resolved device MAC
        IP       string // resolved device IP
        ClientIP string // rate-limit key

        // IsLogin marks the commit pass: a missing customer password returns
        // password_required on login but plain denied on preview (verified live).
        IsLogin bool
        // resolved carries an internally authenticated principal from Resume()
        // so remembered logins never pass fake codes or password hashes.
        resolved *principal
}

// AuthResult is a pipeline outcome.
type AuthResult struct {
        Payload *Payload
        Status  int // 200 normally, 429 when rate limited
}

func (e *Engine) denied(req *AuthRequest, reason, next string, now time.Time) *AuthResult {
        return &AuthResult{Payload: e.deny(req.MAC, req.IP, reason, next, now), Status: http.StatusOK}
}

func (e *Engine) rateLimited(req *AuthRequest, now time.Time) *AuthResult {
        return &AuthResult{Payload: e.deny(req.MAC, req.IP, "rate_limited", "denied", now),
                Status: http.StatusTooManyRequests}
}

// principal is the resolved credential owner of an attempt.
type principal struct {
        kind        string // voucher | customer
        id          string
        display     string
        downBps     int
        upBps       int
        scheduleRaw string
        voucher     *store.Voucher
        customer    *store.Customer
        bindingNeed bool    // customer device slot waits for a binding code
        bindingSlot *store.Device
        autoBind    bool    // free slot: bind this device automatically
}

// Preview runs the dry-run sign-in (decision ready / stop / continue).
func (e *Engine) Preview(req *AuthRequest) *AuthResult {
        now := e.Now()
        if !e.AllowAuth(req.ClientIP, now) {
                return e.rateLimited(req, now)
        }
        pr := req.resolved
        var res *AuthResult
        if pr == nil {
                pr, res = e.resolve(req, now)
                if res != nil {
                        return res
                }
        }
        // an already-active session on this device for the same principal is
        // reported as connected (verified against the shipped binary)
        if sess, err := e.Store.ActiveSessionByMAC(req.MAC); err == nil &&
                sess.PrincipalKind == pr.kind && sess.PrincipalID == pr.id {
                return &AuthResult{Payload: e.sessionPayload(sess, pr, req.MAC, req.IP, now)}
        }
        if pr.kind == "customer" {
                if r, _ := e.Store.ActiveRestriction("", pr.customer.ID, req.MAC, now); r != nil {
                        return e.denied(req, "banned", "denied", now)
                }
                if reason := e.customerAccountOnlyReason(pr.customer, now); reason != "" {
                        return &AuthResult{Payload: e.accountOnlyPayload(pr, req.MAC, req.IP, reason, now)}
                }
        }
        if res := e.checkGates(req, pr, now, false); res != nil {
                return res
        }
        p := e.principalPayload(pr, req.MAC, req.IP, now)
        p.Decision = "ready"
        p.NextStep = "ready"
        if pr.bindingNeed {
                p.Decision = "stop"
                p.Reason = "binding_code_required"
                p.NextStep = "binding_code_required"
        }
        return &AuthResult{Payload: p}
}

// Login commits the sign-in (punch, bind, admit).
func (e *Engine) Login(req *AuthRequest) *AuthResult {
        now := e.Now()
        if !e.AllowAuth(req.ClientIP, now) {
                return e.rateLimited(req, now)
        }
        pr := req.resolved
        var res *AuthResult
        if pr == nil {
                pr, res = e.resolve(req, now)
                if res != nil {
                        return res
                }
        }
        return e.loginResolved(req, pr, now)
}

func (e *Engine) loginResolved(req *AuthRequest, pr *principal, now time.Time) *AuthResult {
        if sess, err := e.Store.ActiveSessionByMAC(req.MAC); err == nil {
                if sess.PrincipalKind == pr.kind && sess.PrincipalID == pr.id {
                        // same principal re-signing in: keep the live session
                        return &AuthResult{Payload: e.sessionPayload(sess, pr, req.MAC, req.IP, now)}
                }
                if !req.ConfirmSwitch {
                        p := e.deny(req.MAC, req.IP, "switch_confirmation_required", "switch_confirmation_required", now)
                        p.Kind = pr.kind
                        p.SwitchID = newSwitchID()
                        return &AuthResult{Payload: p}
                }
                e.CloseSession(sess, "replaced", now)
        }
        if pr.kind == "customer" {
                if r, _ := e.Store.ActiveRestriction("", pr.customer.ID, req.MAC, now); r != nil {
                        return e.denied(req, "banned", "denied", now)
                }
                if reason := e.customerAccountOnlyReason(pr.customer, now); reason != "" {
                        e.setAccountViewReason(req.MAC, pr.customer.ID, reason, now)
                        e.clearAccountLoggedOut(req.MAC)
                        return &AuthResult{Payload: e.accountOnlyPayload(pr, req.MAC, req.IP, reason, now)}
                }
        }
        if res := e.checkGates(req, pr, now, true); res != nil {
                return res
        }
        sess, err := e.admit(req, pr, now)
        if err != nil {
                return e.denied(req, "invalid_credentials", "denied", now)
        }
        e.clearAccountView(req.MAC)
        e.clearAccountLoggedOut(req.MAC)
        return &AuthResult{Payload: e.sessionPayload(sess, pr, req.MAC, req.IP, now)}
}

// Resume is the known-device one-tap sign-in (kind "remembered").
func (e *Engine) Resume(req *AuthRequest) *AuthResult {
        now := e.Now()
        if !e.AllowAuth(req.ClientIP, now) {
                return e.rateLimited(req, now)
        }
        req.Kind = "remembered"
        // resolve "remembered" to the concrete principal, then commit directly
        // without passing synthetic codes or password hashes back through resolve().
        pr, res := e.resolve(req, now)
        if res != nil {
                return res
        }
        if pr.kind == "voucher" {
                if v := pr.voucher; v.BoundMAC != nil && *v.BoundMAC != req.MAC {
                        return e.denied(req, "mac_mismatch", "denied", now)
                }
        } else {
                req.Username = pr.customer.Username
        }
        req.Kind = pr.kind
        req.resolved = pr
        return e.loginResolved(req, pr, now)
}

// resolve maps credentials to a principal or a stop payload.
func (e *Engine) resolve(req *AuthRequest, now time.Time) (*principal, *AuthResult) {
        switch req.Kind {
        case "voucher":
                code := vcode.Normalize(req.Code)
                if len(code) < 2 || len(code) > 32 {
                        return nil, e.denied(req, "invalid_code", "denied", now)
                }
                hmacKey, err := e.Store.Secret("voucher_hmac_key", 32)
                if err != nil {
                        return nil, e.denied(req, "backend_unavailable", "denied", now)
                }
                v, err := e.Store.LookupVoucher(vcode.Digest(hmacKey, code))
                if err != nil {
                        return nil, e.denied(req, "invalid_code", "denied", now)
                }
                return &principal{kind: "voucher", id: v.ID, display: v.Label, downBps: v.DownloadBps,
                        upBps: v.UploadBps, scheduleRaw: v.ScheduleJSON, voucher: v}, nil
        case "customer":
                username := strings.ToLower(strings.TrimSpace(req.Username))
                if username == "" {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                c, err := e.Store.CustomerByUsername(username)
                if err != nil {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                if req.Password == "" {
                        if req.IsLogin {
                                return nil, e.denied(req, "invalid_credentials", "password_required", now)
                        }
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                if !knownPassword(c, req.Password) {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                _ = req.IsLogin
                return &principal{kind: "customer", id: c.ID, display: customerDisplay(c), downBps: c.DownloadBps,
                        upBps: c.UploadBps, scheduleRaw: c.ScheduleJSON, customer: c}, nil
        case "remembered":
                last, err := e.Store.LastSessionOfMAC(req.MAC)
                if err != nil || last.RevisitAt.Before(now) {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                if last.PrincipalKind == "voucher" {
                        v, err := e.Store.VoucherByID(last.PrincipalID)
                        if err != nil {
                                return nil, e.denied(req, "invalid_credentials", "denied", now)
                        }
                        return &principal{kind: "voucher", id: v.ID, display: v.Label, downBps: v.DownloadBps,
                                upBps: v.UploadBps, scheduleRaw: v.ScheduleJSON, voucher: v}, nil
                }
                if last.PrincipalKind == "customer" && e.isAccountLoggedOut(req.MAC) {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                c, err := e.Store.CustomerByID(last.PrincipalID)
                if err != nil {
                        return nil, e.denied(req, "invalid_credentials", "denied", now)
                }
                return &principal{kind: "customer", id: c.ID, display: customerDisplay(c), downBps: c.DownloadBps,
                        upBps: c.UploadBps, scheduleRaw: c.ScheduleJSON, customer: c, autoBind: true, bindingSlot: e.boundSlotOf(c.ID, req.MAC)}, nil
        }
        return nil, e.denied(req, "invalid_credentials", "denied", now)
}

func knownPassword(c *store.Customer, password string) bool {
        return bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(password)) == nil
}

func (e *Engine) customerAccountOnlyReason(c *store.Customer, now time.Time) string {
        if !c.Active {
                return "paused"
        }
        if e.customerQuotaEnded(c, now) {
                return "exhausted"
        }
        return ""
}

func (e *Engine) customerQuotaEnded(c *store.Customer, now time.Time) bool {
        grants, remaining, _ := e.customerGrantsView(c, now)
        return len(grants) == 0 || (!GrantsHaveUnlimited(grants) && remaining <= 0)
}

func customerDisplay(c *store.Customer) string {
        if c.DisplayName != nil && *c.DisplayName != "" {
                return *c.DisplayName
        }
        return "@" + c.Username
}

// checkGates runs the ordered stop-condition catalog (§7.1). commit marks
// the login pass (binding side effects allowed).
func (e *Engine) checkGates(req *AuthRequest, pr *principal, now time.Time, commit bool) *AuthResult {
        loc := e.Entity().Location()
        if pr.kind == "voucher" {
                v := pr.voucher
                if v.Status == "revoked" {
                        return e.denied(req, "revoked", "denied", now)
                }
                if v.Status == "paused" {
                        return e.denied(req, "paused", "denied", now)
                }
                if v.PunchedAt == nil && now.Unix() > v.ValidUntil {
                        return e.denied(req, "expired", "denied", now)
                }
                if v.ExpiresAt != nil && now.Unix() >= *v.ExpiresAt {
                        return e.denied(req, "expired", "denied", now)
                }
                if v.LimitBytes != nil && *v.LimitBytes > 0 && e.voucherConsumed(v) >= *v.LimitBytes {
                        return e.denied(req, "exhausted", "denied", now)
                }
                if !e.openSchedule(v.ScheduleJSON, now) {
                        p := e.deny(req.MAC, req.IP, "schedule_closed", "denied", now)
                        p.ScheduleOpensAt = rfc3339(NextOpen(ParseSchedule(v.ScheduleJSON), now.In(loc)))
                        return &AuthResult{Payload: p}
                }
                if r, _ := e.Store.ActiveRestriction(v.ID, "", req.MAC, now); r != nil {
                        return e.denied(req, "banned", "denied", now)
                }
                if v.BoundMAC != nil && *v.BoundMAC != req.MAC {
                        return e.denied(req, "mac_mismatch", "denied", now)
                }
                if v.PunchedAt == nil && !e.ClockSynced() {
                        return e.denied(req, "clock_not_synced", "denied", now)
                }
        } else {
                c := pr.customer
                if !c.Active {
                        return e.denied(req, "paused", "denied", now)
                }
                grants, remaining, _ := e.customerGrantsView(c, now)
                if len(grants) == 0 || (!GrantsHaveUnlimited(grants) && remaining <= 0) {
                        return e.denied(req, "exhausted", "denied", now)
                }
                if !e.openSchedule(c.ScheduleJSON, now) {
                        p := e.deny(req.MAC, req.IP, "schedule_closed", "denied", now)
                        p.ScheduleOpensAt = rfc3339(NextOpen(ParseSchedule(c.ScheduleJSON), now.In(loc)))
                        return &AuthResult{Payload: p}
                }
                if r, _ := e.Store.ActiveRestriction("", c.ID, req.MAC, now); r != nil {
                        return e.denied(req, "banned", "denied", now)
                }
                // device slot policy (binding challenge / auto-bind / device_limit)
                if _, err := e.Store.DeviceByMAC(c.ID, req.MAC); err != nil {
                        unbound := e.unboundSlots(c.ID)
                        bound := e.Store.CountBoundDevices(c.ID)
                        if req.BindingCode != "" {
                                slot := e.slotByCode(c.ID, vcode.Normalize(req.BindingCode))
                                if slot == nil {
                                        return e.denied(req, "invalid_binding_code", "denied", now)
                                }
                                pr.bindingSlot = slot
                        } else if len(unbound) > 0 {
                                pr.bindingNeed = true
                                if !commit {
                                        return nil // preview surfaces binding_code_required
                                }
                                return e.denied(req, "binding_code_required", "binding_code_required", now)
                        } else if bound >= c.MaxDevices {
                                return e.denied(req, "device_limit", "denied", now)
                        } else {
                                pr.autoBind = true
                        }
                }
        }
        if active := e.ActiveSessionsCount(); active >= e.Cfg.Network.MaxSessions {
                return e.denied(req, "max_sessions", "denied", now)
        }
        return nil
}

func (e *Engine) unboundSlots(customerID string) []store.Device {
        devices, _ := e.Store.CustomerDevices(customerID)
        var out []store.Device
        for _, d := range devices {
                if d.DeviceMAC == "" {
                        out = append(out, d)
                }
        }
        return out
}

func (e *Engine) slotByCode(customerID, code string) *store.Device {
        for _, d := range e.unboundSlots(customerID) {
                if d.BindingCode != nil && *d.BindingCode == code {
                        s := d
                        return &s
                }
        }
        return nil
}

func (e *Engine) boundSlotOf(customerID, mac string) *store.Device {
        if d, err := e.Store.DeviceByMAC(customerID, mac); err == nil {
                return d
        }
        return nil
}

// admit punches the card / binds the device and installs the session.
func (e *Engine) admit(req *AuthRequest, pr *principal, now time.Time) (*store.Session, error) {
        var expiresAt *time.Time
        if pr.kind == "voucher" {
                v := pr.voucher
                if v.PunchedAt == nil {
                        var exp int64
                        if v.DurationSeconds != nil && *v.DurationSeconds > 0 {
                                exp = now.Unix() + *v.DurationSeconds
                        }
                        if err := e.Store.PunchVoucher(v.ID, req.MAC, now.Unix(), exp); err != nil {
                                return nil, err
                        }
                        if exp > 0 {
                                t := time.Unix(exp, 0)
                                expiresAt = &t
                        }
                        e.Log.Printf("voucher %s punched by %s", v.ID, req.MAC)
                } else if v.BoundMAC == nil {
                        // re-bind after reset-device (the card keeps its punch state)
                        if _, err := e.Store.Core.Exec(`update voucher set bound_mac = ?, punch_dirty = 1 where id = ?`, req.MAC, v.ID); err != nil {
                                return nil, err
                        }
                } else if v.ExpiresAt != nil {
                        t := time.Unix(*v.ExpiresAt, 0)
                        expiresAt = &t
                }
        } else {
                c := pr.customer
                switch {
                case pr.bindingSlot != nil:
                        role := "secondary"
                        if e.Store.CountBoundDevices(c.ID) == 0 {
                                role = "primary"
                        }
                        _ = e.Store.BindDeviceSlot(pr.bindingSlot.ID, req.MAC, role, now)
                case pr.autoBind:
                        if slot, err := e.Store.CreateDeviceSlot(c.ID, "", "mobile", now); err == nil {
                                role := "secondary"
                                if e.Store.CountBoundDevices(c.ID) == 0 {
                                        role = "primary"
                                }
                                _ = e.Store.BindDeviceSlot(slot.ID, req.MAC, role, now)
                        }
                }
                if _, _, earliest := e.customerGrantsView(c, now); !earliest.IsZero() {
                        expiresAt = &earliest
                }
        }
        var pkgID *int
        if pr.kind == "voucher" && pr.voucher.PackageID != 0 {
                id := pr.voucher.PackageID
                pkgID = &id
        }
        sess := &store.Session{
                ID: store.UUID(), PrincipalKind: pr.kind, PrincipalID: pr.id, PackageID: pkgID,
                DeviceMAC: req.MAC, DeviceIP: req.IP, DownloadBps: pr.downBps, UploadBps: pr.upBps,
                RevisitAt: e.Revisit(expiresAt, now),
        }
        if err := e.Store.InsertSession(sess, now); err != nil {
                return nil, err
        }
        e.applyKernel(sess)
        e.Log.Printf("session %s admitted (%s %s)", sess.ID, pr.kind, pr.display)
        return sess, nil
}
