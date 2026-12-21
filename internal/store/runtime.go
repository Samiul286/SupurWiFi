package store

import (
        "database/sql"
        "errors"
        "time"
)

// Session is a device session (runtime.db).
type Session struct {
        ID            string
        PrincipalKind string // "voucher" | "customer"
        PrincipalID   string
        PackageID     *int
        DeviceMAC     string
        DeviceIP      string
        Status        string // "active" | "ended" | "kicked" | "disconnected"
        StopReason    string
        DownloadBps   int
        UploadBps     int
        UploadBytes   int64
        DownloadBytes int64
        StartedAt     time.Time
        LastSeenAt    time.Time
        EndedAt       *time.Time
        RevisitAt     time.Time
        Dirty         bool
}

const sessionCols = `id, principal_kind, principal_id, package_id, device_mac, device_ip, status, stop_reason,
        download_bps, upload_bps, upload_bytes, download_bytes, started_at, last_seen_at, ended_at, revisit_at, dirty`

func scanSession(row interface{ Scan(...any) error }) (*Session, error) {
        var s Session
        var stop, deviceIP any
        var lastSeen, ended, revisit sql.NullInt64
        var started int64
        var dirty int
        if err := row.Scan(&s.ID, &s.PrincipalKind, &s.PrincipalID, &s.PackageID, &s.DeviceMAC, &deviceIP, &s.Status, &stop,
                &s.DownloadBps, &s.UploadBps, &s.UploadBytes, &s.DownloadBytes, &started, &lastSeen, &ended, &revisit, &dirty); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        if str, ok := deviceIP.(string); ok {
                s.DeviceIP = str
        }
        if str, ok := stop.(string); ok {
                s.StopReason = str
        }
        s.StartedAt = time.Unix(started, 0)
        s.LastSeenAt = s.StartedAt
        if lastSeen.Valid {
                s.LastSeenAt = time.Unix(lastSeen.Int64, 0)
        }
        if ended.Valid {
                t := time.Unix(ended.Int64, 0)
                s.EndedAt = &t
        }
        if revisit.Valid {
                s.RevisitAt = time.Unix(revisit.Int64, 0)
        }
        s.Dirty = dirty == 1
        return &s, nil
}

// InsertSession admits a device (status active).
func (s *Store) InsertSession(sess *Session, now time.Time) error {
        sess.StartedAt = now
        sess.LastSeenAt = now
        _, err := s.Runtime.Exec(`insert into session(id, principal_kind, principal_id, package_id, device_mac, device_ip, status, stop_reason,
                download_bps, upload_bps, upload_bytes, download_bytes, started_at, last_seen_at, ended_at, revisit_at, dirty)
                values (?, ?, ?, ?, ?, ?, 'active', null, ?, ?, 0, 0, ?, ?, null, ?, 1)`,
                sess.ID, sess.PrincipalKind, sess.PrincipalID, sess.PackageID, sess.DeviceMAC, sess.DeviceIP,
                sess.DownloadBps, sess.UploadBps, now.Unix(), now.Unix(), sess.RevisitAt.Unix())
        return err
}

// ActiveSessionByMAC returns the live session of a device (or ErrNotFound).
func (s *Store) ActiveSessionByMAC(mac string) (*Session, error) {
        return scanSession(s.Runtime.QueryRow(`select `+sessionCols+` from session where device_mac = ? and status = 'active'`, mac))
}

// ActiveSessions lists all live sessions.
func (s *Store) ActiveSessions() ([]*Session, error) {
        rows, err := s.Runtime.Query(`select ` + sessionCols + ` from session where status = 'active' order by started_at`)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []*Session
        for rows.Next() {
                sess, err := scanSession(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, sess)
        }
        return out, rows.Err()
}

// SessionsByPrincipal lists sessions of a principal, newest first.
func (s *Store) SessionsByPrincipal(kind, principalID string, limit int) ([]*Session, error) {
        rows, err := s.Runtime.Query(`select `+sessionCols+` from session where principal_kind = ? and principal_id = ?
                order by started_at desc limit ?`, kind, principalID, limit)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []*Session
        for rows.Next() {
                sess, err := scanSession(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, sess)
        }
        return out, rows.Err()
}

// CloseSession ends a session with a status + stop reason.
func (s *Store) CloseSession(id, status, reason string, now time.Time) error {
        _, err := s.Runtime.Exec(`update session set status = ?, stop_reason = ?, ended_at = ?, dirty = 1 where id = ? and status = 'active'`,
                status, reason, now.Unix(), id)
        return err
}

// CloseMACSessions ends any active session of a device (used on replace/kick).
func (s *Store) CloseMACSessions(mac, status, reason string, now time.Time) error {
        _, err := s.Runtime.Exec(`update session set status = ?, stop_reason = ?, ended_at = ?, dirty = 1 where device_mac = ? and status = 'active'`,
                status, reason, now.Unix(), mac)
        return err
}

// TouchSession refreshes last_seen_at (20 s portal poll).
func (s *Store) TouchSession(id string, now time.Time) {
        _, _ = s.Runtime.Exec(`update session set last_seen_at = ?, dirty = 1 where id = ?`, now.Unix(), id)
}

// SessionAddBytes accumulates traffic counters (10 s tick).
func (s *Store) SessionAddBytes(id string, down, up int64) {
        if down == 0 && up == 0 {
                return
        }
        _, _ = s.Runtime.Exec(`update session set download_bytes = download_bytes + ?, upload_bytes = upload_bytes + ?, dirty = 1 where id = ?`, down, up, id)
}

// LastSessionOfMAC returns the most recent session (any status) of a device.
func (s *Store) LastSessionOfMAC(mac string) (*Session, error) {
        return scanSession(s.Runtime.QueryRow(`select `+sessionCols+` from session where device_mac = ? order by started_at desc limit 1`, mac))
}

// UpsertUsageDaily accumulates per-day usage rows (entity-time-zone days).
func (s *Store) UpsertUsageDaily(day, kind, principalID, mac string, packageID *int, down, up int64) {
        _, _ = s.Runtime.Exec(`insert into usage_daily(day, principal_kind, principal_id, device_mac, package_id, upload_bytes, download_bytes, dirty)
                values (?, ?, ?, ?, ?, ?, ?, 1)
                on conflict(day, principal_kind, principal_id, device_mac) do update set
                upload_bytes = upload_bytes + excluded.upload_bytes, download_bytes = download_bytes + excluded.download_bytes, dirty = 1`,
                day, kind, principalID, mac, packageID, up, down)
}

// UsageRow is one daily aggregate row.
type UsageRow struct {
        Day           string
        Kind          string
        PrincipalID   string
        MAC           string
        PackageID     *int
        Down          int64
        Up            int64
}

// UsageBetween returns daily rows within [from, to] (inclusive, YYYY-MM-DD).
func (s *Store) UsageBetween(from, to string) ([]UsageRow, error) {
        rows, err := s.Runtime.Query(`select day, principal_kind, principal_id, device_mac, package_id, upload_bytes, download_bytes from usage_daily
                where day between ? and ? order by day`, from, to)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []UsageRow
        for rows.Next() {
                var r UsageRow
                if err := rows.Scan(&r.Day, &r.Kind, &r.PrincipalID, &r.MAC, &r.PackageID, &r.Up, &r.Down); err != nil {
                        return nil, err
                }
                out = append(out, r)
        }
        return out, rows.Err()
}

// OutboxLen counts pending cloud edit operations.
func (s *Store) OutboxLen() int {
        var n int
        _ = s.Core.QueryRow(`select count(*) from outbox_op`).Scan(&n)
        return n
}

// SyncStateGet reads a sync_state key.
func (s *Store) SyncStateGet(key string) (string, bool) {
        var v string
        err := s.Core.QueryRow(`select value from sync_state where key = ?`, key).Scan(&v)
        return v, err == nil
}

// SyncStateSet writes a sync_state key.
func (s *Store) SyncStateSet(key, value string) {
        _, _ = s.Core.Exec(`insert into sync_state(key, value) values (?, ?) on conflict(key) do update set value = excluded.value`, key, value)
}

// PendingNodeCommands lists undelivered cloud commands.
func (s *Store) PendingNodeCommands() (id, kind, sessionID, deviceMAC string, ok bool) {
        row := s.Core.QueryRow(`select id, kind, coalesce(session_id,''), coalesce(device_mac,'') from node_command where done = 0 limit 1`)
        if err := row.Scan(&id, &kind, &sessionID, &deviceMAC); err != nil {
                return "", "", "", "", false
        }
        return id, kind, sessionID, deviceMAC, true
}

// CompleteNodeCommand marks a cloud command executed.
func (s *Store) CompleteNodeCommand(id string) {
        _, _ = s.Core.Exec(`update node_command set done = 1, ack_dirty = 0 where id = ?`, id)
}
