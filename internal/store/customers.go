package store

import (
        "database/sql"
        "errors"
        "regexp"
        "time"
)

// Customer is a monthly subscriber account.
type Customer struct {
        ID           string
        Username     string
        DisplayName  *string
        PasswordHash string
        MaxDevices   int
        DownloadBps  int
        UploadBps    int
        ScheduleJSON string
        Active       bool
}

const customerCols = `id, username, display_name, password_hash, max_devices, download_bps, upload_bps, schedule_json, active, deleted, rev`

func (s *Store) scanCustomer(row interface{ Scan(...any) error }) (*Customer, error) {
        var c Customer
        var deleted, rev int
        if err := row.Scan(&c.ID, &c.Username, &c.DisplayName, &c.PasswordHash, &c.MaxDevices, &c.DownloadBps,
                &c.UploadBps, &c.ScheduleJSON, &c.Active, &deleted, &rev); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &c, nil
}

var usernameRe = regexp.MustCompile(`^[a-z0-9_]{3,}$`)

// ValidUsername enforces lowercase >= 3 chars.
func ValidUsername(u string) bool { return usernameRe.MatchString(u) }

// CustomerByUsername finds a live account for sign-in.
func (s *Store) CustomerByUsername(username string) (*Customer, error) {
        return s.scanCustomer(s.Core.QueryRow(`select `+customerCols+` from customer_account where username = ? and deleted = 0 limit 1`, username))
}

// CustomerByID loads one account.
func (s *Store) CustomerByID(id string) (*Customer, error) {
        return s.scanCustomer(s.Core.QueryRow(`select `+customerCols+` from customer_account where id = ? and deleted = 0`, id))
}

// CreateCustomer validates and inserts a subscriber.
func (s *Store) CreateCustomer(c *Customer) (string, error) {
        if !ValidUsername(c.Username) {
                return "", errors.New("invalid_username")
        }
        if _, err := s.CustomerByUsername(c.Username); err == nil {
                return "", ErrExists
        }
        id := UUID()
        _, err := s.Core.Exec(`insert into customer_account(id, username, display_name, password_hash, max_devices,
                download_bps, upload_bps, schedule_json, active, deleted, rev) values (?, ?, ?, ?, ?, ?, ?, ?, 1, 0, 0)`,
                id, c.Username, c.DisplayName, c.PasswordHash, c.MaxDevices, c.DownloadBps, c.UploadBps, scheduleOrNull(c.ScheduleJSON))
        return id, err
}

// UpdateCustomer replaces an account (password optional on edit).
func (s *Store) UpdateCustomer(id string, c *Customer, newPasswordHash string) error {
        sched := scheduleOrNull(c.ScheduleJSON)
        if newPasswordHash != "" {
                _, err := s.Core.Exec(`update customer_account set display_name = ?, password_hash = ?, max_devices = ?,
                        download_bps = ?, upload_bps = ?, schedule_json = ?, active = ?, rev = rev + 1 where id = ? and deleted = 0`,
                        c.DisplayName, newPasswordHash, c.MaxDevices, c.DownloadBps, c.UploadBps, sched, c.Active, id)
                return err
        }
        _, err := s.Core.Exec(`update customer_account set display_name = ?, max_devices = ?,
                download_bps = ?, upload_bps = ?, schedule_json = ?, active = ?, rev = rev + 1 where id = ? and deleted = 0`,
                c.DisplayName, c.MaxDevices, c.DownloadBps, c.UploadBps, sched, c.Active, id)
        return err
}

// DeleteCustomer soft-deletes a subscriber, its grants, and deactivates its bound devices.
func (s *Store) DeleteCustomer(id string) error {
        tx, err := s.Core.Begin()
        if err != nil {
                return err
        }
        defer tx.Rollback()
        var exists int
        if err := tx.QueryRow(`select 1 from customer_account where id = ? and deleted = 0`, id).Scan(&exists); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return ErrNotFound
                }
                return err
        }
        if _, err := tx.Exec(`update quota_grant set deleted = 1, active = 0, rev = rev + 1 where customer_id = ? and deleted = 0`, id); err != nil {
                return err
        }
        if _, err := tx.Exec(`update access_device set active = 0, binding_code = null, rev = rev + 1 where customer_id = ? and active = 1`, id); err != nil {
                return err
        }
        if _, err := tx.Exec(`update customer_account set deleted = 1, active = 0, rev = rev + 1 where id = ? and deleted = 0`, id); err != nil {
                return err
        }
        return tx.Commit()
}

func scheduleOrNull(s string) any {
        if s == "" {
                return "null"
        }
        return s
}

// Device is a subscriber device slot.
type Device struct {
        ID          string
        CustomerID  string
        DeviceMAC   string
        Label       *string
        Role        string
        Active      bool
        LastSeenAt  *int64
        DeviceType  string
        BindingCode *string
}

const deviceCols = `id, customer_id, device_mac, label, role, active, last_seen_at, rev, dirty, device_type, binding_code`

func (s *Store) scanDevice(row interface{ Scan(...any) error }) (*Device, error) {
        var d Device
        var active, rev, dirty int
        if err := row.Scan(&d.ID, &d.CustomerID, &d.DeviceMAC, &d.Label, &d.Role, &active, &d.LastSeenAt,
                &rev, &dirty, &d.DeviceType, &d.BindingCode); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        d.Active = active == 1
        return &d, nil
}

// CustomerDevices lists the device slots of a customer (primary first).
func (s *Store) CustomerDevices(customerID string) ([]Device, error) {
        rows, err := s.Core.Query(`select `+deviceCols+` from access_device where customer_id = ? and active = 1 order by role, device_mac`, customerID)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := []Device{}
        for rows.Next() {
                d, err := s.scanDevice(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, *d)
        }
        return out, rows.Err()
}

// DeviceByID loads one slot.
func (s *Store) DeviceByID(id string) (*Device, error) {
        return s.scanDevice(s.Core.QueryRow(`select `+deviceCols+` from access_device where id = ?`, id))
}

// DeviceByMAC finds a customer's bound slot for a MAC.
func (s *Store) DeviceByMAC(customerID, mac string) (*Device, error) {
        return s.scanDevice(s.Core.QueryRow(`select `+deviceCols+` from access_device where customer_id = ? and device_mac = ? and active = 1 limit 1`, customerID, mac))
}

// CountBoundDevices returns the number of bound slots.
func (s *Store) CountBoundDevices(customerID string) int {
        var n int
        _ = s.Core.QueryRow(`select count(*) from access_device where customer_id = ? and active = 1 and device_mac <> ''`, customerID).Scan(&n)
        return n
}

// CreateDeviceSlot pre-creates a slot with a unique 4-digit binding code.
func (s *Store) CreateDeviceSlot(customerID, label, deviceType string, now time.Time) (*Device, error) {
        id := UUID()
        var code string
        for attempt := 0; attempt < 500; attempt++ {
                candidate := pad4(int(now.UnixNano()%10000) + attempt*137)
                var n int
                if err := s.Core.QueryRow(`select count(*) from access_device where customer_id = ? and active = 1 and binding_code = ?`, customerID, candidate).Scan(&n); err != nil {
                        return nil, err
                }
                if n == 0 {
                        code = candidate
                        break
                }
        }
        if code == "" {
                return nil, errors.New("invalid_binding_code")
        }
        if _, err := s.Core.Exec(`insert into access_device(id, customer_id, device_mac, label, role, active, last_seen_at, rev, dirty, device_type, binding_code)
                values (?, ?, '', ?, 'secondary', 1, null, 0, 1, ?, ?)`, id, customerID, label, deviceType, code); err != nil {
                return nil, err
        }
        return s.DeviceByID(id)
}

// BindDeviceSlot fills a slot from the portal (binding code or first sign-in).
func (s *Store) BindDeviceSlot(slotID, mac, role string, now time.Time) error {
        _, err := s.Core.Exec(`update access_device set device_mac = ?, role = ?, last_seen_at = ?, dirty = 1, rev = rev + 1 where id = ?`, mac, role, now.Unix(), slotID)
        return err
}

// RenameDeviceSlot updates name/type of a slot.
func (s *Store) RenameDeviceSlot(id, label, deviceType string) error {
        _, err := s.Core.Exec(`update access_device set label = ?, device_type = ?, dirty = 1, rev = rev + 1 where id = ?`, label, deviceType, id)
        return err
}

// PromoteDeviceSlot makes a slot primary (demoting the previous primary).
func (s *Store) PromoteDeviceSlot(customerID, id string) error {
        tx, err := s.Core.Begin()
        if err != nil {
                return err
        }
        defer tx.Rollback()
        if _, err := tx.Exec(`update access_device set role = 'secondary', dirty = 1 where customer_id = ? and role = 'primary'`, customerID); err != nil {
                return err
        }
        res, err := tx.Exec(`update access_device set role = 'primary', dirty = 1, rev = rev + 1 where id = ? and customer_id = ? and device_mac <> ''`, id, customerID)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrDeviceNotBound
        }
        return tx.Commit()
}

// UnbindDeviceSlot removes a slot (the portal may only remove unbound slots).
func (s *Store) UnbindDeviceSlot(id string, requireUnbound bool) error {
        q := `update access_device set active = 0, dirty = 1, rev = rev + 1 where id = ?`
        if requireUnbound {
                q += ` and device_mac = ''`
        }
        res, err := s.Core.Exec(q, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                if requireUnbound {
                        // the portal routes bound-slot removal to the dashboard
                        var mac string
                        if err := s.Core.QueryRow(`select device_mac from access_device where id = ?`, id).Scan(&mac); err == nil && mac != "" {
                                return ErrManageInDashboard
                        }
                }
                return ErrNotFound
        }
        return nil
}

// Grant is a data balance.
type Grant struct {
        ID            string
        CustomerID    string
        LimitBytes    int64
        StartsAt      int64
        ExpiresAt     int64
        Active        bool
        LocalConsumed int64
        OtherConsumed int64
        PriceMinor    int
}

const grantCols = `id, customer_id, limit_bytes, starts_at, expires_at, active, deleted, rev, local_consumed, others_consumed, usage_dirty, price_minor`

func (s *Store) scanGrant(row interface{ Scan(...any) error }) (*Grant, error) {
        var g Grant
        var deleted, rev, dirty int
        if err := row.Scan(&g.ID, &g.CustomerID, &g.LimitBytes, &g.StartsAt, &g.ExpiresAt, &g.Active, &deleted, &rev,
                &g.LocalConsumed, &g.OtherConsumed, &dirty, &g.PriceMinor); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &g, nil
}

// ActiveGrants returns in-window grants of a customer, oldest first.
// An expires_at of 0 means no time limit.
func (s *Store) ActiveGrants(customerID string, now time.Time) ([]*Grant, error) {
        rows, err := s.Core.Query(`select `+grantCols+` from quota_grant
                where customer_id = ? and deleted = 0 and active = 1 and starts_at <= ? and (expires_at = 0 or expires_at > ?) order by starts_at`, customerID, now.Unix(), now.Unix())
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []*Grant
        for rows.Next() {
                g, err := s.scanGrant(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, g)
        }
        return out, rows.Err()
}

// CustomerGrants lists all grants of a customer.
func (s *Store) CustomerGrants(customerID string) ([]*Grant, error) {
        rows, err := s.Core.Query(`select `+grantCols+` from quota_grant where customer_id = ? and deleted = 0 order by starts_at desc`, customerID)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []*Grant
        for rows.Next() {
                g, err := s.scanGrant(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, g)
        }
        return out, rows.Err()
}

// GrantByID loads one grant.
func (s *Store) GrantByID(id string) (*Grant, error) {
        return s.scanGrant(s.Core.QueryRow(`select `+grantCols+` from quota_grant where id = ? and deleted = 0`, id))
}

// CreateGrant adds a balance (starts now, expires days later, optional price).
// A limitBytes of 0 creates an unlimited-data grant for the validity window.
func (s *Store) CreateGrant(customerID string, limitBytes int64, days, priceMinor int, now time.Time) (string, error) {
        if days <= 0 {
                return "", errors.New("invalid_duration")
        }
        return s.createGrantAt(customerID, limitBytes, now.AddDate(0, 0, days).Unix(), priceMinor, now)
}

// CreateGrantDuration adds a balance lasting durationSeconds from now.
// A durationSeconds of 0 means no time limit (expires_at = 0).
func (s *Store) CreateGrantDuration(customerID string, limitBytes, durationSeconds int64, priceMinor int, now time.Time) (string, error) {
        if durationSeconds < 0 {
                return "", errors.New("invalid_duration")
        }
        var exp int64
        if durationSeconds > 0 {
                exp = now.Unix() + durationSeconds
        }
        return s.createGrantAt(customerID, limitBytes, exp, priceMinor, now)
}

func (s *Store) createGrantAt(customerID string, limitBytes, expiresAt int64, priceMinor int, now time.Time) (string, error) {
        if limitBytes < 0 {
                return "", errors.New("invalid_limit")
        }
        id := UUID()
        _, err := s.Core.Exec(`insert into quota_grant(id, customer_id, limit_bytes, starts_at, expires_at, active, deleted, rev,
                local_consumed, others_consumed, usage_dirty, price_minor) values (?, ?, ?, ?, ?, 1, 0, 0, 0, 0, 0, ?)`,
                id, customerID, limitBytes, now.Unix(), expiresAt, priceMinor)
        return id, err
}

// SetGrantActive pauses/resumes a grant.
func (s *Store) SetGrantActive(id string, active bool) error {
        res, err := s.Core.Exec(`update quota_grant set active = ?, rev = rev + 1 where id = ? and deleted = 0`, active, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrNotFound
        }
        return nil
}

// GrantAddUsage consumes bytes from the oldest active grant first.
// Unlimited grants (limit_bytes == 0) still accumulate local_consumed for stats.
func (s *Store) GrantAddUsage(customerID string, bytes int64, now time.Time) error {
        if bytes <= 0 {
                return nil
        }
        grants, err := s.ActiveGrants(customerID, now)
        if err != nil {
                return err
        }
        remaining := bytes
        for _, g := range grants {
                if remaining <= 0 {
                        break
                }
                if g.LimitBytes <= 0 {
                        if _, err := s.Core.Exec(`update quota_grant set local_consumed = local_consumed + ?, usage_dirty = 1 where id = ?`, remaining, g.ID); err != nil {
                                return err
                        }
                        break
                }
                free := g.LimitBytes - g.LocalConsumed - g.OtherConsumed
                if free <= 0 {
                        continue
                }
                take := remaining
                if take > free {
                        take = free
                }
                if _, err := s.Core.Exec(`update quota_grant set local_consumed = local_consumed + ?, usage_dirty = 1 where id = ?`, take, g.ID); err != nil {
                        return err
                }
                remaining -= take
        }
        return nil
}

// Restriction is a block/ban.
type Restriction struct {
        ID         string
        VoucherID  *string
        CustomerID *string
        DeviceMAC  *string
        Reason     string
        ExpiresAt  *int64
}

// AddRestriction blocks a MAC, voucher or customer (minutes 0 = permanent).
func (s *Store) AddRestriction(voucherID, customerID, mac, reason string, minutes int, now time.Time) (string, error) {
        id := UUID()
        var expires any
        if minutes > 0 {
                v := now.Add(time.Duration(minutes) * time.Minute).Unix()
                expires = v
        }
        _, err := s.Core.Exec(`insert into access_restriction(id, voucher_id, customer_id, device_mac, reason, expires_at, active, deleted, rev)
                values (?, ?, ?, ?, ?, ?, 1, 0, 0)`, id, nullString(voucherID), nullString(customerID), nullString(mac), reason, expires)
        if err != nil {
                return "", err
        }
        return id, nil
}

// ListRestrictions returns active restrictions.
func (s *Store) ListRestrictions(now time.Time) ([]Restriction, error) {
        rows, err := s.Core.Query(`select id, voucher_id, customer_id, device_mac, reason, expires_at from access_restriction
                where active = 1 and deleted = 0 and (expires_at is null or expires_at > ?) order by rowid desc`, now.Unix())
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := []Restriction{}
        for rows.Next() {
                var r Restriction
                if err := rows.Scan(&r.ID, &r.VoucherID, &r.CustomerID, &r.DeviceMAC, &r.Reason, &r.ExpiresAt); err != nil {
                        return nil, err
                }
                out = append(out, r)
        }
        return out, rows.Err()
}

// DeleteRestriction unblocks.
func (s *Store) DeleteRestriction(id string) error {
        res, err := s.Core.Exec(`update access_restriction set active = 0, deleted = 1, rev = rev + 1 where id = ? and active = 1`, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrNotFound
        }
        return nil
}

// ActiveRestriction finds a live block for the principal triple.
func (s *Store) ActiveRestriction(voucherID, customerID, mac string, now time.Time) (*Restriction, error) {
        row := s.Core.QueryRow(`select id, voucher_id, customer_id, device_mac, reason, expires_at from access_restriction
                where active = 1 and deleted = 0 and (expires_at is null or expires_at > ?)
                and (device_mac = ? or voucher_id = ? or customer_id = ?) limit 1`, now.Unix(), nullString(mac), nullString(voucherID), nullString(customerID))
        var r Restriction
        if err := row.Scan(&r.ID, &r.VoucherID, &r.CustomerID, &r.DeviceMAC, &r.Reason, &r.ExpiresAt); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, nil
                }
                return nil, err
        }
        return &r, nil
}

func nullString(s string) any {
        if s == "" {
                return nil
        }
        return s
}

func pad4(n int) string {
        s := ""
        for i := 0; i < 4; i++ {
                s = string(rune('0'+n%10)) + s
                n /= 10
        }
        return s
}
