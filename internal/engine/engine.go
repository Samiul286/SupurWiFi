// Package engine is the local decision engine: sign-in pipeline, session
// lifecycle, accounting tick (10 s), flash-friendly flush (60 s) and the
// 20 s admission-gate keep-alive.
package engine

import (
        "context"
        "crypto/rand"
        "encoding/hex"
        "errors"
        "log"
        "os"
        "sort"
        "sync"
        "time"

        "bago/internal/config"
        "bago/internal/kernel"
        "bago/internal/store"
        "bago/internal/vcode"
)

// Engine ties storage, kernel enforcement and business rules together.
type Engine struct {
        Store *store.Store
        Plat  kernel.Platform
        Cfg   *config.NodeConfig
        Log   *log.Logger

        mu     sync.Mutex
        entity *store.Entity

        // flash-friendly RAM accounting, flushed every flush_seconds
        ramSess     map[string][2]int64 // session id → {down, up} unflushed
        ramDown     map[string]uint64   // last kernel counter snapshot (per IP)
        ramUp       map[string]uint64
        liveDownBps map[string]int
        liveUpBps   map[string]int
        lastTickAt  time.Time

        lastFlush time.Time

        limiter map[string][]time.Time // per-IP sliding 60 s window

        // Read-only account view state for quota-ended customers (no internet session).
        accountViews     map[string]accountView
        accountLoggedOut map[string]bool

        started time.Time
        cfgPath string
        stopCh  chan struct{}
        wg      sync.WaitGroup
        Ready   bool
}

type accountView struct {
        customerID string
        reason     string // "exhausted" | "paused"
        enteredAt  time.Time
        revisitAt  time.Time
}

// New builds an engine over store + platform.
func New(st *store.Store, plat kernel.Platform, cfg *config.NodeConfig, lg *log.Logger) *Engine {
        if lg == nil {
                lg = log.Default()
        }
        return &Engine{
                Store: st, Plat: plat, Cfg: cfg, Log: lg,
                ramSess:          map[string][2]int64{},
                ramDown:          map[string]uint64{},
                ramUp:            map[string]uint64{},
                liveDownBps:      map[string]int{},
                liveUpBps:        map[string]int{},
                limiter:          map[string][]time.Time{},
                accountViews:     map[string]accountView{},
                accountLoggedOut: map[string]bool{},
        }
}

// StartedAt is daemon boot time.
func (e *Engine) StartedAt() time.Time { return e.started }

// Entity returns the cached entity, loading it on demand.
func (e *Engine) Entity() *store.Entity {
        e.mu.Lock()
        defer e.mu.Unlock()
        if e.entity == nil {
                if ent, err := e.Store.GetEntity(); err == nil {
                        e.entity = ent
                } else {
                        e.entity = &store.Entity{Name: "", TimeZone: "Asia/Dhaka"}
                }
        }
        return e.entity
}

// ReloadEntity re-reads the entity after edits.
func (e *Engine) ReloadEntity() {
        e.mu.Lock()
        e.entity = nil
        e.mu.Unlock()
        _ = e.Entity()
}

// Now returns the current wall time.
func (e *Engine) Now() time.Time { return time.Now() }

// ClockSynced reports trusted time (NTP marker or cloud time).
func (e *Engine) ClockSynced() bool {
        if e.Cfg.NTPMarker != "" {
                if _, err := os.Stat(e.Cfg.NTPMarker); err == nil {
                        return true
                }
        }
        if v, ok := e.Store.SyncStateGet("last_known_utc"); ok && v != "" {
                return true
        }
        return false
}

// Start boots the loops.
func (e *Engine) Start() error {
        e.started = time.Now()
        ctx := context.Background()
        if err := e.Plat.Setup(ctx); err != nil {
                return err
        }
        ent := e.Entity()
        fam := ent.Settings.Family
        if fam.Enabled {
                if !kernel.FamilyProviderValid(fam.Provider) {
                        return errors.New("unknown family filter provider")
                }
                if err := e.Plat.ApplyFamilyFilter(ctx, true, fam.Provider); err != nil {
                        e.Log.Printf("family filter enabled (%s) but superwifi_dns missing", fam.Provider)
                }
        }
        e.ReadmitAll(ctx)
        e.lastFlush = time.Now()
        e.Ready = true
        e.stopCh = make(chan struct{})
        e.wg.Add(2)
        go e.tickLoop()
        go e.flushLoop()
        return nil
}

// Stop terminates loops and flushes counters (clean stop, bounded).
func (e *Engine) Stop() {
        e.Ready = false
        if e.stopCh != nil {
                close(e.stopCh)
        }
        e.wg.Wait()
        done := make(chan struct{})
        go func() {
                e.Flush()
                close(done)
        }()
        select {
        case <-done:
        case <-time.After(5 * time.Second):
                e.Log.Printf("flush timed out during stop; counters stay dirty")
        }
}

// tickLoop runs the 3 s accounting/live-speed/reconcile cadence.
func (e *Engine) tickLoop() {
        t := time.NewTicker(3 * time.Second)
        defer t.Stop()
        for {
                select {
                case <-e.stopCh:
                        return
                case <-t.C:
                        e.Tick()
                }
        }
}

// flushLoop runs the 60 s flash-friendly write cycle.
func (e *Engine) flushLoop() {
        interval := time.Duration(e.Cfg.FlushSeconds) * time.Second
        if interval <= 0 {
                interval = 60 * time.Second
        }
        t := time.NewTicker(interval)
        defer t.Stop()
        for {
                select {
                case <-e.stopCh:
                        return
                case <-t.C:
                        e.Flush()
                }
        }
}

// Tick polls HTB class stats, accumulates counters, closes expired sessions
// and refreshes the 20 s admission gates (fails closed within one TTL).
func (e *Engine) Tick() {
        ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
        defer cancel()
        now := e.Now()
        down, up := e.Plat.Stats(ctx)

        sessions, err := e.Store.ActiveSessions()
        if err != nil {
                return
        }
        e.mu.Lock()
        elapsed := 0.0
        if !e.lastTickAt.IsZero() {
                elapsed = now.Sub(e.lastTickAt).Seconds()
        }
        e.lastTickAt = now
        e.mu.Unlock()

        activeSet := make(map[string]bool, len(sessions))
        for _, sess := range sessions {
                activeSet[sess.ID] = true
                ip := sess.DeviceIP
                var d, u uint64
                if ip != "" {
                        if curD, ok := down[ip]; ok {
                                if curD >= e.ramDown[ip] {
                                        d = curD - e.ramDown[ip]
                                } else {
                                        d = curD
                                }
                                e.ramDown[ip] = curD
                        }
                        if curU, ok := up[ip]; ok {
                                if curU >= e.ramUp[ip] {
                                        u = curU - e.ramUp[ip]
                                } else {
                                        u = curU
                                }
                                e.ramUp[ip] = curU
                        }
                }
                if elapsed > 0 {
                        dBps := int(float64(d) * 8 / elapsed)
                        uBps := int(float64(u) * 8 / elapsed)
                        e.mu.Lock()
                        if e.liveDownBps == nil {
                                e.liveDownBps = map[string]int{}
                        }
                        if e.liveUpBps == nil {
                                e.liveUpBps = map[string]int{}
                        }
                        e.liveDownBps[sess.ID] = dBps
                        e.liveUpBps[sess.ID] = uBps
                        e.mu.Unlock()
                }
                if d > 0 || u > 0 {
                        e.addRAM(sess.ID, int64(d), int64(u))
                }
                e.Store.TouchSession(sess.ID, now)
                // re-check the principal against its current state
                if reason := e.stopReason(sess, now); reason != "" {
                        e.CloseSession(sess, reason, now)
                        continue
                }
                // gate keep-alive
                ttl := e.Cfg.Network.GateTTLSeconds
                if ttl <= 0 {
                        ttl = 20
                }
                if err := e.Plat.Admit(ctx, sess.DeviceMAC, ip, ttl); err != nil {
                        e.Log.Printf("gate refresh failed for %s: %v", ip, err)
                }
        }
        e.mu.Lock()
        for id := range e.liveDownBps {
                if !activeSet[id] {
                        delete(e.liveDownBps, id)
                }
        }
        for id := range e.liveUpBps {
                if !activeSet[id] {
                        delete(e.liveUpBps, id)
                }
        }
        e.mu.Unlock()
}

// LiveSpeed returns the latest measured download/upload throughput (bps) for a session.
func (e *Engine) LiveSpeed(sessionID string) (downBps, upBps int) {
        e.mu.Lock()
        defer e.mu.Unlock()
        return e.liveDownBps[sessionID], e.liveUpBps[sessionID]
}

func (e *Engine) addRAM(sessionID string, down, up int64) {
        if down == 0 && up == 0 {
                return
        }
        cur := e.ramSess[sessionID]
        e.ramSess[sessionID] = [2]int64{cur[0] + down, cur[1] + up}
}

func (e *Engine) ramPrincipal(kind, principalID string) int64 {
        // sum unflushed bytes of the active sessions of one principal
        sessions, _ := e.Store.ActiveSessions()
        var total int64
        for _, s := range sessions {
                if s.PrincipalKind == kind && s.PrincipalID == principalID {
                        if v, ok := e.ramSess[s.ID]; ok {
                                total += v[0] + v[1]
                        }
                }
        }
        return total
}

// Flush writes RAM counters to SQLite (also on clean stop and `sw flush`).
func (e *Engine) Flush() {
        e.mu.Lock()
        ram := e.ramSess
        e.ramSess = map[string][2]int64{}
        e.mu.Unlock()
        if len(ram) == 0 {
                e.lastFlush = e.Now()
                return
        }
        now := e.Now()
        day := now.In(e.Entity().Location()).Format("2006-01-02")
        for sessID, du := range ram {
                sess, err := e.sessionByID(sessID)
                if err != nil {
                        continue
                }
                e.Store.SessionAddBytes(sessID, du[0], du[1])
                e.Store.UpsertUsageDaily(day, sess.PrincipalKind, sess.PrincipalID, sess.DeviceMAC, sess.PackageID, du[0], du[1])
                if sess.PrincipalKind == "voucher" {
                        _ = e.Store.VoucherAddUsage(sess.PrincipalID, du[0]+du[1])
                } else {
                        _ = e.Store.GrantAddUsage(sess.PrincipalID, du[0]+du[1], now)
                }
        }
        e.lastFlush = e.Now()
}

// LastFlush exposes the flush timestamp for status.
func (e *Engine) LastFlush() time.Time { return e.lastFlush }

func (e *Engine) sessionByID(id string) (*store.Session, error) {
        row := e.Store.Runtime.QueryRow(`select id, principal_kind, principal_id, package_id, device_mac, device_ip, status, stop_reason,
                download_bps, upload_bps, upload_bytes, download_bytes, started_at, last_seen_at, ended_at, revisit_at, dirty
                from session where id = ?`, id)
        var s store.Session
        var stop, deviceIP any
        if err := row.Scan(&s.ID, &s.PrincipalKind, &s.PrincipalID, &s.PackageID, &s.DeviceMAC, &deviceIP, &s.Status, &stop,
                &s.DownloadBps, &s.UploadBps, &s.UploadBytes, &s.DownloadBytes, new(any), new(any), new(any), new(any), new(any)); err != nil {
                return nil, err
        }
        return &s, nil
}

// stopReason returns the first closing condition of a live session.
func (e *Engine) stopReason(sess *store.Session, now time.Time) string {
        if r, ok := e.principalStop(sess, now); ok {
                return r
        }
        return ""
}

func (e *Engine) principalStop(sess *store.Session, now time.Time) (string, bool) {
        switch sess.PrincipalKind {
        case "voucher":
                v, err := e.Store.VoucherByID(sess.PrincipalID)
                if err != nil {
                        return "revoked", true
                }
                if v.Status == "revoked" {
                        return "revoked", true
                }
                if v.Status == "paused" {
                        return "paused", true
                }
                if v.ExpiresAt != nil && now.Unix() >= *v.ExpiresAt {
                        return "expired", true
                }
                if v.LimitBytes != nil && *v.LimitBytes > 0 && e.voucherConsumed(v) >= *v.LimitBytes {
                        return "exhausted", true
                }
                if r, _ := e.Store.ActiveRestriction(v.ID, "", sess.DeviceMAC, now); r != nil {
                        return "banned", true
                }
                if !e.openSchedule(v.ScheduleJSON, now) {
                        return "schedule_closed", true
                }
        case "customer":
                c, err := e.Store.CustomerByID(sess.PrincipalID)
                if err != nil || !c.Active {
                        return "paused", true
                }
                if r, _ := e.Store.ActiveRestriction("", c.ID, sess.DeviceMAC, now); r != nil {
                        return "banned", true
                }
                grants, remaining, _ := e.customerGrantsView(c, now)
                if len(grants) == 0 || (!GrantsHaveUnlimited(grants) && remaining <= 0) {
                        return "exhausted", true
                }
                if !e.openSchedule(c.ScheduleJSON, now) {
                        return "schedule_closed", true
                }
        }
        return "", false
}

func (e *Engine) openSchedule(raw string, now time.Time) bool {
        wins := ParseSchedule(raw)
        return Open(wins, now.In(e.Entity().Location()))
}

// CloseSession ends a live session and removes its kernel state.
func (e *Engine) CloseSession(sess *store.Session, reason string, now time.Time) {
        status := map[string]string{
                "replaced": "replaced", "expired": "expired", "exhausted": "exhausted",
                "schedule_closed": "schedule_closed", "kicked": "kicked",
                "logged_out": "disconnected", "revoked": "revoked", "banned": "banned",
                "disconnected": "disconnected", "logout": "disconnected",
        }[reason]
        if status == "" {
                status = "disconnected"
        }
        _ = e.Store.CloseSession(sess.ID, status, reason, now)
        ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cancel()
        _ = e.Plat.Release(ctx, sess.DeviceMAC, sess.DeviceIP)
        _ = e.Plat.Unshape(ctx, sess.DeviceIP)
        if sess.PrincipalKind == "customer" && (reason == "exhausted" || reason == "paused") {
                e.setAccountViewReason(sess.DeviceMAC, sess.PrincipalID, reason, now)
                e.clearAccountLoggedOut(sess.DeviceMAC)
        } else {
                e.clearAccountView(sess.DeviceMAC)
                if sess.PrincipalKind != "customer" {
                        e.clearAccountLoggedOut(sess.DeviceMAC)
                }
        }
        e.Log.Printf("session %s closed (%s)", sess.ID, reason)
}

func (e *Engine) setAccountViewReason(mac, customerID, reason string, now time.Time) {
        if mac == "" || customerID == "" {
                return
        }
        if reason != "paused" {
                reason = "exhausted"
        }
        revisit := e.Revisit(nil, now)
        e.mu.Lock()
        if e.accountViews == nil {
                e.accountViews = map[string]accountView{}
        }
        e.accountViews[mac] = accountView{customerID: customerID, reason: reason, enteredAt: now, revisitAt: revisit}
        e.mu.Unlock()
}

func (e *Engine) clearAccountView(mac string) {
        e.mu.Lock()
        delete(e.accountViews, mac)
        e.mu.Unlock()
}

func (e *Engine) hasAccountView(mac string) bool {
        e.mu.Lock()
        _, ok := e.accountViews[mac]
        e.mu.Unlock()
        return ok
}

func (e *Engine) markAccountLoggedOut(mac string) {
        if mac == "" {
                return
        }
        e.mu.Lock()
        if e.accountLoggedOut == nil {
                e.accountLoggedOut = map[string]bool{}
        }
        e.accountLoggedOut[mac] = true
        e.mu.Unlock()
}

func (e *Engine) clearAccountLoggedOut(mac string) {
        e.mu.Lock()
        delete(e.accountLoggedOut, mac)
        e.mu.Unlock()
}

func (e *Engine) isAccountLoggedOut(mac string) bool {
        e.mu.Lock()
        v := e.accountLoggedOut[mac]
        e.mu.Unlock()
        return v
}

func (e *Engine) lastSessionIsCustomer(mac string) bool {
        last, err := e.Store.LastSessionOfMAC(mac)
        return err == nil && last.PrincipalKind == "customer"
}

// ActiveAccountView returns the customer ID when this device holds a valid
// read-only account view (paused or quota-ended customer, no internet session).
func (e *Engine) ActiveAccountView(mac string) (string, bool) {
        custID, _, ok := e.activeAccountView(mac)
        return custID, ok
}

func (e *Engine) activeAccountView(mac string) (string, string, bool) {
        now := e.Now()
        e.mu.Lock()
        view, ok := e.accountViews[mac]
        e.mu.Unlock()
        if !ok {
                return "", "", false
        }
        if now.After(view.revisitAt) {
                e.clearAccountView(mac)
                return "", "", false
        }
        // Scope read-only views strictly to customer principals: if a voucher/card
        // session started on this dual-bound MAC at or after entering this view,
        // never surface the customer's read-only state.
        if last, err := e.Store.LastSessionOfMAC(mac); err == nil && last.PrincipalKind != "customer" {
                if !view.enteredAt.After(last.StartedAt) {
                        e.clearAccountView(mac)
                        return "", "", false
                }
        }
        c, err := e.Store.CustomerByID(view.customerID)
        if err != nil {
                e.clearAccountView(mac)
                return "", "", false
        }
        if r, _ := e.Store.ActiveRestriction("", c.ID, mac, now); r != nil {
                e.clearAccountView(mac)
                return "", "", false
        }
        if !c.Active {
                return c.ID, "paused", true
        }
        if e.customerQuotaEnded(c, now) {
                return c.ID, "exhausted", true
        }
        e.clearAccountView(mac)
        return "", "", false
}

// CloseMAC ends any active session on a device.
func (e *Engine) CloseMAC(mac, reason string, now time.Time) {
        if sess, err := e.Store.ActiveSessionByMAC(mac); err == nil {
                e.CloseSession(sess, reason, now)
        }
}

// KickByMAC disconnects a device by MAC (admin kick / CLI alias).
func (e *Engine) KickByMAC(mac string) error {
        now := e.Now()
        sess, err := e.Store.ActiveSessionByMAC(mac)
        if err != nil {
                return store.ErrNotFound
        }
        e.CloseSession(sess, "kicked", now)
        return nil
}

// KickByID disconnects a session by id.
func (e *Engine) KickByID(id string) error {
        sess, err := e.sessionByID(id)
        if err != nil {
                return store.ErrNotFound
        }
        e.CloseSession(sess, "kicked", e.Now())
        return nil
}

// Recheck rebuilds kernel state and re-admits every online device
// (used by `sw reload`, ifup hotplug and package/subject edits).
func (e *Engine) Recheck() {
        ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
        defer cancel()
        _ = e.Plat.Rebuild(ctx)
        e.ReadmitAll(ctx)
}

// ReadmitAll re-admits every still-valid active session after a restart.
func (e *Engine) ReadmitAll(ctx context.Context) {
        now := e.Now()
        sessions, _ := e.Store.ActiveSessions()
        for _, sess := range sessions {
                if reason, blocked := e.principalStop(sess, now); blocked {
                        e.CloseSession(sess, reason, now)
                        continue
                }
                ttl := e.Cfg.Network.GateTTLSeconds
                if ttl <= 0 {
                        ttl = 20
                }
                _ = e.Plat.Admit(ctx, sess.DeviceMAC, sess.DeviceIP, ttl)
                _ = e.Plat.Shape(ctx, sess.DeviceIP, kernel.Shaper{DownloadBps: sess.DownloadBps, UploadBps: sess.UploadBps})
        }
}

// ActiveSessionsCount is the engine session census.
func (e *Engine) ActiveSessionsCount() int {
        n, _ := e.Store.ActiveSessions()
        return len(n)
}

// AllowAuth applies the per-IP sliding-window limiter (20 requests / 60 s).
func (e *Engine) AllowAuth(ip string, now time.Time) bool {
        e.mu.Lock()
        defer e.mu.Unlock()
        cutoff := now.Add(-60 * time.Second)
        kept := e.limiter[ip][:0]
        for _, t := range e.limiter[ip] {
                if t.After(cutoff) {
                        kept = append(kept, t)
                }
        }
        e.limiter[ip] = kept
        if len(kept) >= 20 {
                return false
        }
        e.limiter[ip] = append(e.limiter[ip], now)
        return true
}

// Revisit computes the known-device resume deadline:
// min(session expiry, now + portal_revisit_hours).
func (e *Engine) Revisit(expiresAt *time.Time, now time.Time) time.Time {
        limit := now.Add(time.Duration(e.Entity().PortalRevisitHour) * time.Hour)
        if expiresAt != nil && expiresAt.Before(limit) {
                return *expiresAt
        }
        return limit
}

func newSwitchID() string {
        b := make([]byte, 8)
        _, _ = rand.Read(b)
        return hex.EncodeToString(b)
}

// sortedMACs is a tiny helper for deterministic output.
func sortedMACs(in []string) []string {
        out := append([]string{}, in...)
        sort.Strings(out)
        return out
}

var _ = vcode.Normalize
var _ = errors.New

// ConfigPath returns the path this daemon was started with.
func (e *Engine) ConfigPath() string {
        if e.cfgPath == "" {
                return "node.json"
        }
        return e.cfgPath
}

// SetConfigPath records the config path for status output.
func (e *Engine) SetConfigPath(p string) { e.cfgPath = p }
