package engine

import (
        "context"
        "net/http"
        "time"

        "bago/internal/kernel"
        "bago/internal/store"
)

// applyKernel installs gates and shaping for an admitted session.
func (e *Engine) applyKernel(sess *store.Session) {
        ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
        defer cancel()
        ttl := e.Cfg.Network.GateTTLSeconds
        if ttl <= 0 {
                ttl = 20
        }
        _ = e.Plat.Admit(ctx, sess.DeviceMAC, sess.DeviceIP, ttl)
        _ = e.Plat.Shape(ctx, sess.DeviceIP, kernel.Shaper{DownloadBps: sess.DownloadBps, UploadBps: sess.UploadBps})
}

// dayBytes sums usage_daily for a principal on an entity-local day.
func (e *Engine) dayBytes(kind, principalID, mac, day string) int64 {
        var total int64
        rows, err := e.Store.Runtime.Query(`select coalesce(sum(upload_bytes + download_bytes), 0) from usage_daily
                where principal_kind = ? and principal_id = ? and day = ?`, kind, principalID, day)
        if err == nil {
                defer rows.Close()
                if rows.Next() {
                        _ = rows.Scan(&total)
                }
        }
        return total
}

// principalPayload renders the ready-state quota snapshot (no session yet).
// Verified live semantics:
//   - vouchers show their quota and, once punched, their time window
//   - customers show grants only when this device is already bound
//     (an unbound device sees an empty quota view at preview time)
func (e *Engine) principalPayload(pr *principal, mac, ip string, now time.Time) *Payload {
        p := e.basePayload(mac, ip, now)
        p.Kind = pr.kind
        p.PrincipalID = pr.id
        p.DisplayName = pr.display
        p.UploadBps = b2s(int64(pr.upBps))
        p.DownloadBps = b2s(int64(pr.downBps))
        loc := e.Entity().Location()
        today := now.In(loc).Format("2006-01-02")
        yesterday := now.In(loc).AddDate(0, 0, -1).Format("2006-01-02")
        p.TodayConsumedBytes = b2s(e.dayBytes(pr.kind, pr.id, mac, today))
        p.PreviousDayConsumedBytes = b2s(e.dayBytes(pr.kind, pr.id, mac, yesterday))
        if pr.kind == "voucher" {
                v := pr.voucher
                p.QuotaGrants = []GrantJSON{}
                consumed := e.voucherConsumed(v)
                p.ConsumedBytes = b2s(consumed)
                if v.LimitBytes != nil && *v.LimitBytes > 0 {
                        p.EligibleRemainingBytes = b2s(*v.LimitBytes - consumed)
                } else {
                        p.Unlimited = true
                }
                if v.PunchedAt != nil {
                        p.TimeWindowStart = rfc3339(time.Unix(*v.PunchedAt, 0))
                        if v.ExpiresAt != nil {
                                deadline := time.Unix(*v.ExpiresAt, 0)
                                p.ExpiresAt = rfc3339(deadline)
                                p.TimeWindowEnd = rfc3339(deadline)
                        }
                }
                if sched := PayloadSchedule(v.ScheduleJSON); sched != nil {
                        p.Schedule = sched
                        if closeAt := NextClose(ParseSchedule(v.ScheduleJSON), now.In(loc)); !closeAt.IsZero() {
                                p.ScheduleClosesAt = rfc3339(closeAt)
                        }
                }
        } else {
                c := pr.customer
                bound := false
                if _, err := e.Store.DeviceByMAC(c.ID, mac); err == nil {
                        bound = true
                }
                grants, remaining, earliest := e.customerGrantsView(c, now)
                p.ActiveDevices = e.Store.CountBoundDevices(c.ID) + len(e.unboundSlots(c.ID))
                p.MaxDevices = c.MaxDevices
                p.QuotaGrants = []GrantJSON{}
                if bound {
                        ram := e.ramPrincipal("customer", c.ID)
                        p.QuotaGrants = grantsPayload(grants, ram)
                        var used int64
                        for _, g := range grants {
                                used += g.LocalConsumed + g.OtherConsumed
                        }
                        p.ConsumedBytes = b2s(used)
                        if GrantsHaveUnlimited(grants) {
                                p.Unlimited = true
                                p.EligibleRemainingBytes = "0"
                        } else {
                                p.EligibleRemainingBytes = b2s(remaining)
                        }
                        if !earliest.IsZero() {
                                p.ExpiresAt = rfc3339(earliest)
                        }
                }
                if sched := PayloadSchedule(c.ScheduleJSON); sched != nil {
                        p.Schedule = sched
                        if closeAt := NextClose(ParseSchedule(c.ScheduleJSON), now.In(loc)); !closeAt.IsZero() {
                                p.ScheduleClosesAt = rfc3339(closeAt)
                        }
                }
        }
        return p
}

// sessionPayload renders the connected snapshot (decision continue) for
// login responses — includes next_step "ready".
func (e *Engine) sessionPayload(sess *store.Session, pr *principal, mac, ip string, now time.Time) *Payload {
        p := e.sessionSnapshot(sess, pr, mac, ip, now)
        p.NextStep = "ready"
        return p
}

// sessionSnapshot renders the connected payload without next_step
// (used by GET /api/status — verified: no next_step field there).
func (e *Engine) sessionSnapshot(sess *store.Session, pr *principal, mac, ip string, now time.Time) *Payload {
        p := e.principalPayload(pr, mac, ip, now)
        p.Decision = "continue"
        p.SessionID = sess.ID
        switch sess.PrincipalKind {
        case "voucher":
                if v := pr.voucher; v != nil {
                        if v.ExpiresAt != nil {
                                deadline := time.Unix(*v.ExpiresAt, 0)
                                p.ExpiresAt = rfc3339(deadline)
                                p.TimeWindowEnd = rfc3339(deadline)
                        }
                        if v.PunchedAt != nil {
                                p.TimeWindowStart = rfc3339(time.Unix(*v.PunchedAt, 0))
                        } else {
                                p.TimeWindowStart = rfc3339(sess.StartedAt)
                        }
                }
        case "customer":
                _, _, earliest := e.customerGrantsView(pr.customer, now)
                if !earliest.IsZero() {
                        p.ExpiresAt = rfc3339(earliest)
                        p.TimeWindowEnd = rfc3339(earliest)
                }
                p.TimeWindowStart = rfc3339(sess.StartedAt)
        }
        p.RevisitAt = rfc3339(sess.RevisitAt)
        return p
}

// accountOnlyPayload renders the read-only account snapshot for a paused or
// quota-ended customer without opening an internet session.
func (e *Engine) accountOnlyPayload(pr *principal, mac, ip, reason string, now time.Time) *Payload {
        if reason != "paused" {
                reason = "exhausted"
        }
        c := pr.customer
        p := e.basePayload(mac, ip, now)
        p.Decision = "stop"
        p.Reason = reason
        p.NextStep = "account_only"
        p.ReadOnly = true
        p.Kind = "customer"
        p.PrincipalID = pr.id
        p.DisplayName = pr.display
        p.UploadBps = b2s(int64(pr.upBps))
        p.DownloadBps = b2s(int64(pr.downBps))
        loc := e.Entity().Location()
        today := now.In(loc).Format("2006-01-02")
        yesterday := now.In(loc).AddDate(0, 0, -1).Format("2006-01-02")
        p.TodayConsumedBytes = b2s(e.dayBytes("customer", pr.id, mac, today))
        p.PreviousDayConsumedBytes = b2s(e.dayBytes("customer", pr.id, mac, yesterday))
        p.ActiveDevices = e.Store.CountBoundDevices(c.ID) + len(e.unboundSlots(c.ID))
        p.MaxDevices = c.MaxDevices
        p.EligibleRemainingBytes = "0"

        activeGrants, remaining, earliest := e.customerGrantsView(c, now)
        allGrants, _ := e.Store.CustomerGrants(c.ID)
        shown := make([]*store.Grant, 0, len(allGrants))
        for _, g := range allGrants {
                if g.Active {
                        shown = append(shown, g)
                }
        }
        p.QuotaGrants = grantsPayload(shown, 0)

        if len(activeGrants) > 0 {
                var used int64
                var earliestStart time.Time
                for _, g := range activeGrants {
                        used += g.LocalConsumed + g.OtherConsumed
                        s := time.Unix(g.StartsAt, 0)
                        if earliestStart.IsZero() || s.Before(earliestStart) {
                                earliestStart = s
                        }
                }
                p.ConsumedBytes = b2s(used)
                if reason == "paused" {
                        if GrantsHaveUnlimited(activeGrants) {
                                p.Unlimited = true
                                p.EligibleRemainingBytes = "0"
                        } else {
                                p.EligibleRemainingBytes = b2s(remaining)
                        }
                }
                if !earliestStart.IsZero() {
                        p.TimeWindowStart = rfc3339(earliestStart)
                }
                if !earliest.IsZero() {
                        p.ExpiresAt = rfc3339(earliest)
                        p.TimeWindowEnd = rfc3339(earliest)
                }
        } else {
                for _, g := range shown {
                        if g.ExpiresAt > 0 && g.ExpiresAt <= now.Unix() {
                                p.ConsumedBytes = b2s(g.LocalConsumed + g.OtherConsumed)
                                p.TimeWindowStart = rfc3339(time.Unix(g.StartsAt, 0))
                                deadline := time.Unix(g.ExpiresAt, 0)
                                p.ExpiresAt = rfc3339(deadline)
                                p.TimeWindowEnd = rfc3339(deadline)
                                break
                        }
                }
        }

        if sched := PayloadSchedule(c.ScheduleJSON); sched != nil {
                p.Schedule = sched
                if closeAt := NextClose(ParseSchedule(c.ScheduleJSON), now.In(loc)); !closeAt.IsZero() {
                        p.ScheduleClosesAt = rfc3339(closeAt)
                }
        }
        return p
}

// StatusResult is the /api/status envelope (no session snapshot when
// disconnected — verified live).
type StatusResult struct {
        Connected bool     `json:"connected"`
        ReadOnly  bool     `json:"read_only,omitempty"`
        Reason    string   `json:"reason,omitempty"`
        Session   *Payload `json:"session,omitempty"`
}

// Status is the 20 s portal poll.
func (e *Engine) Status(mac, ip string) *StatusResult {
        now := e.Now()
        sess, err := e.Store.ActiveSessionByMAC(mac)
        if err != nil {
                if custID, reason, ok := e.activeAccountView(mac); ok {
                        if c, err2 := e.Store.CustomerByID(custID); err2 == nil {
                                pr := &principal{
                                        kind: "customer", id: c.ID, display: customerDisplay(c),
                                        downBps: c.DownloadBps, upBps: c.UploadBps,
                                        scheduleRaw: c.ScheduleJSON, customer: c,
                                }
                                return &StatusResult{
                                        Connected: false,
                                        ReadOnly:  true,
                                        Reason:    reason,
                                        Session:   e.accountOnlyPayload(pr, mac, ip, reason, now),
                                }
                        }
                }
                if e.isAccountLoggedOut(mac) {
                        if last, err2 := e.Store.LastSessionOfMAC(mac); err2 != nil || last.PrincipalKind == "customer" {
                                return &StatusResult{Connected: false, Reason: "logout"}
                        }
                }
                if last, err2 := e.Store.LastSessionOfMAC(mac); err2 == nil && last.StopReason != "" {
                        return &StatusResult{Connected: false, Reason: last.StopReason}
                }
                return &StatusResult{Connected: false}
        }
        pr := e.principalOfSession(sess)
        if pr == nil {
                return &StatusResult{Connected: false, Reason: "invalid_credentials"}
        }
        p := e.sessionSnapshot(sess, pr, mac, ip, now)
        return &StatusResult{Connected: true, Session: p}
}

// principalOfSession reconstructs the principal of a session row.
func (e *Engine) principalOfSession(sess *store.Session) *principal {
        switch sess.PrincipalKind {
        case "voucher":
                if v, err := e.Store.VoucherByID(sess.PrincipalID); err == nil {
                        return &principal{kind: "voucher", id: v.ID, display: v.Label, downBps: v.DownloadBps,
                                upBps: v.UploadBps, scheduleRaw: v.ScheduleJSON, voucher: v}
                }
        case "customer":
                if c, err := e.Store.CustomerByID(sess.PrincipalID); err == nil {
                        return &principal{kind: "customer", id: c.ID, display: customerDisplay(c), downBps: c.DownloadBps,
                                upBps: c.UploadBps, scheduleRaw: c.ScheduleJSON, customer: c}
                }
        }
        return nil
}

// Logout ends the device session (stop_reason "logout" on the wire);
// {stopped:true} is reported even when the session already ended
// (verified live).
func (e *Engine) Logout(mac string) bool {
        now := e.Now()
        hadActive := false
        wasCustomer := false
        if sess, err := e.Store.ActiveSessionByMAC(mac); err == nil {
                hadActive = true
                wasCustomer = sess.PrincipalKind == "customer"
                e.CloseSession(sess, "logout", now)
        }
        hadView := e.hasAccountView(mac)
        e.clearAccountView(mac)
        if hadView || wasCustomer || (!hadActive && e.lastSessionIsCustomer(mac)) {
                e.markAccountLoggedOut(mac)
        }
        return true
}

// KnownDevice is the one-tap resume probe.
type KnownResult struct {
        Known     bool   `json:"known"`
        DeviceMAC string `json:"device_mac"`
}

func (e *Engine) KnownDevice(mac string) KnownResult {
        now := e.Now()
        if last, err := e.Store.LastSessionOfMAC(mac); err == nil && last.RevisitAt.After(now) {
                if last.PrincipalKind == "customer" && e.isAccountLoggedOut(mac) {
                        return KnownResult{Known: false, DeviceMAC: mac}
                }
                return KnownResult{Known: true, DeviceMAC: mac}
        }
        return KnownResult{Known: false, DeviceMAC: mac}
}

// ConnectionNode is one live session in the multi-node view.
type ConnectionNode struct {
        NodeID        string `json:"node_id"`
        NodeName      string `json:"node_name"`
        DeviceMAC     string `json:"device_mac"`
        Current       bool   `json:"current"`
        UploadBytes   string `json:"upload_bytes"`
        DownloadBytes string `json:"download_bytes"`
}

type ConnectionsResult struct {
        Sessions      []ConnectionNode `json:"sessions"`
        CurrentNodeID string            `json:"current_node_id"`
}

// Connections lists the principal's live sessions grouped by node.
func (e *Engine) Connections(sess *store.Session) *ConnectionsResult {
        ent := e.Entity()
        sessions, _ := e.Store.ActiveSessions()
        out := []ConnectionNode{}
        for _, s := range sessions {
                if s.PrincipalKind != sess.PrincipalKind || s.PrincipalID != sess.PrincipalID {
                        continue
                }
                ram := e.ramSess[s.ID]
                out = append(out, ConnectionNode{
                        NodeID: ent.ID, NodeName: ent.Name, DeviceMAC: s.DeviceMAC,
                        Current:       s.DeviceMAC == sess.DeviceMAC,
                        UploadBytes:   b2s(s.UploadBytes + ram[1]),
                        DownloadBytes: b2s(s.DownloadBytes + ram[0]),
                })
        }
        return &ConnectionsResult{Sessions: out, CurrentNodeID: ent.ID}
}

// DisconnectResult reports how many nodes were asked to disconnect.
type DisconnectResult struct {
        Requested int `json:"requested"`
}

// Disconnect asks one or all nodes to end the principal's sessions. A
// portal-initiated disconnect of your own device behaves like a logout on
// the wire (stop_reason "logout" — verified live).
func (e *Engine) Disconnect(sess *store.Session, scope, nodeID string) *DisconnectResult {
        ent := e.Entity()
        count := 0
        if scope == "all" || nodeID == "" || nodeID == ent.ID {
                sessions, _ := e.Store.ActiveSessions()
                for _, s := range sessions {
                        if s.PrincipalKind != sess.PrincipalKind || s.PrincipalID != sess.PrincipalID {
                                continue
                        }
                        if scope == "device" && s.DeviceMAC != sess.DeviceMAC {
                                continue
                        }
                        e.CloseSession(s, "logout", e.Now())
                        count++
                }
        } else {
                e.enqueueNodeCommand("disconnect", sess)
                count++
        }
        return &DisconnectResult{Requested: count}
}

func (e *Engine) enqueueNodeCommand(kind string, sess *store.Session) {
        args, _ := jsonMarshal(map[string]string{
                "principal_kind": sess.PrincipalKind, "principal_id": sess.PrincipalID, "device_mac": sess.DeviceMAC,
        })
        _, _ = e.Store.Core.Exec(`insert into node_command(id, kind, session_id, device_mac, done, ack_dirty)
                values (?, ?, ?, ?, 0, 1)`, store.UUID(), kind, sess.ID, sess.DeviceMAC)
        _ = args
}

func jsonMarshal(v any) ([]byte, error) { return jsonEncodeBytes(v) }

// HTTPStatusOf maps store errors to HTTP statuses.
func HTTPStatusOf(err error) int {
        if err == store.ErrNotFound {
                return http.StatusNotFound
        }
        return http.StatusInternalServerError
}
