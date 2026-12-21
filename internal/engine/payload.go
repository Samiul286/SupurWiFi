package engine

import (
        "fmt"
        "time"

        "bago/internal/store"
)

// GrantJSON is one quota grant in the portal payload (string numerics, ES5).
type GrantJSON struct {
        ID             string `json:"id"`
        LimitBytes     string `json:"limit_bytes"`
        ConsumedBytes  string `json:"consumed_bytes"`
        RemainingBytes string `json:"remaining_bytes"`
        StartsAt       string `json:"starts_at"`
        ExpiresAt      string `json:"expires_at"`
}

// Payload is the §8.2 sign-in / session snapshot. Field order matches the
// shipped binary exactly (verified live against release v2026.12.20.17).
type Payload struct {
        Decision                 string         `json:"decision"`
        Reason                   string         `json:"reason"`
        NextStep                 string         `json:"next_step,omitempty"`
        Kind                     string         `json:"kind"`
        SessionID                string         `json:"session_id"`
        PrincipalID              string         `json:"principal_id"`
        DisplayName              string         `json:"display_name"`
        EntityName               string         `json:"entity_name"`
        DeviceMAC                string         `json:"device_mac"`
        DeviceIP                 string         `json:"device_ip"`
        UploadBps                string         `json:"upload_bps"`
        DownloadBps              string         `json:"download_bps"`
        ConsumedBytes            string         `json:"consumed_bytes"`
        EligibleRemainingBytes   string         `json:"eligible_remaining_bytes"`
        Unlimited                bool           `json:"unlimited"`
        ExpiresAt                string         `json:"expires_at,omitempty"`
        TimeWindowStart          string         `json:"time_window_start,omitempty"`
        TimeWindowEnd            string         `json:"time_window_end,omitempty"`
        RevisitAt                string         `json:"revisit_at,omitempty"`
        TodayConsumedBytes       string         `json:"today_consumed_bytes"`
        PreviousDayConsumedBytes string         `json:"previous_day_consumed_bytes"`
        UsageTimeZone            string         `json:"usage_time_zone"`
        ActiveDevices            int            `json:"active_devices"`
        MaxDevices               int            `json:"max_devices"`
        QuotaGrants              []GrantJSON    `json:"quota_grants"`
        Schedule                 []scheduleWinJSON `json:"schedule,omitempty"`
        ScheduleClosesAt         string         `json:"schedule_closes_at,omitempty"`
        ScheduleOpensAt          string         `json:"schedule_opens_at,omitempty"`
        SwitchID                 string         `json:"switch_id,omitempty"`
        RetryAfterSeconds       int            `json:"retry_after_seconds,omitempty"`
        ReadOnly                 bool           `json:"read_only,omitempty"`
        ServerTime               string         `json:"server_time"`
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func b2s(v int64) string { return fmt.Sprintf("%d", v) }

// basePayload seeds the device/entity view of a response.
func (e *Engine) basePayload(mac, ip string, now time.Time) *Payload {
        ent := e.Entity()
        p := &Payload{
                EntityName:               ent.Name,
                DeviceMAC:                mac,
                DeviceIP:                 ip,
                UploadBps:                "0",
                DownloadBps:              "0",
                ConsumedBytes:            "0",
                EligibleRemainingBytes:   "0",
                TodayConsumedBytes:       "0",
                PreviousDayConsumedBytes: "0",
                UsageTimeZone:            ent.TimeZone,
                QuotaGrants:              nil,
                ServerTime:               rfc3339(now),
        }
        return p
}

func (e *Engine) deny(mac, ip, reason, nextStep string, now time.Time) *Payload {
        p := e.basePayload(mac, ip, now)
        p.Decision = "stop"
        p.Reason = reason
        p.NextStep = nextStep
        return p
}

// voucherConsumed is DB + unflushed RAM accounting (customer-favouring).
func (e *Engine) voucherConsumed(v *store.Voucher) int64 {
        return v.LocalConsumed + v.OtherConsumed + e.ramPrincipal("voucher", v.ID)
}

func (e *Engine) grantConsumed(g *store.Grant) int64 {
        return g.LocalConsumed + g.OtherConsumed
}

// GrantsHaveUnlimited reports whether any grant in the slice is unlimited (limit_bytes == 0).
func GrantsHaveUnlimited(grants []*store.Grant) bool {
        for _, g := range grants {
                if g.LimitBytes <= 0 {
                        return true
                }
        }
        return false
}

// customerGrantsView returns active grants + totals.
func (e *Engine) customerGrantsView(c *store.Customer, now time.Time) (grants []*store.Grant, remaining int64, earliestExpiry time.Time) {
        grants, err := e.Store.ActiveGrants(c.ID, now)
        if err != nil {
                return nil, 0, time.Time{}
        }
        for _, g := range grants {
                if g.LimitBytes > 0 {
                        free := g.LimitBytes - e.grantConsumed(g) - e.ramPrincipal("customer", c.ID)
                        if free > 0 {
                                remaining += free
                        }
                }
                if g.ExpiresAt > 0 && (earliestExpiry.IsZero() || time.Unix(g.ExpiresAt, 0).Before(earliestExpiry)) {
                        earliestExpiry = time.Unix(g.ExpiresAt, 0)
                }
        }
        return grants, remaining, earliestExpiry
}

func grantsPayload(grants []*store.Grant, ram int64) []GrantJSON {
        out := make([]GrantJSON, 0, len(grants))
        for _, g := range grants {
                consumed := g.LocalConsumed + g.OtherConsumed
                var remaining int64
                if g.LimitBytes > 0 {
                        remaining = g.LimitBytes - consumed - ram
                        if remaining < 0 {
                                remaining = 0
                        }
                }
                exp := ""
                if g.ExpiresAt > 0 {
                        exp = rfc3339(time.Unix(g.ExpiresAt, 0))
                }
                out = append(out, GrantJSON{
                        ID: g.ID, LimitBytes: b2s(g.LimitBytes), ConsumedBytes: b2s(consumed),
                        RemainingBytes: b2s(remaining), StartsAt: rfc3339(time.Unix(g.StartsAt, 0)),
                        ExpiresAt: exp,
                })
        }
        return out
}

// ActiveGrantsView exposes the customer grant census for the admin API.
func (e *Engine) ActiveGrantsView(customerID string, now time.Time) ([]*store.Grant, int64, time.Time) {
        return e.customerGrantsView(&store.Customer{ID: customerID}, now)
}

func jsonEncodeBytes(v any) ([]byte, error) { return jsonMarshalRaw(v) }
