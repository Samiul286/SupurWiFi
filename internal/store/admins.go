package store

import (
        "crypto/rand"
        "crypto/sha256"
        "database/sql"
        "encoding/base64"
        "errors"
        "time"
)

// Admin is a dashboard team account.
type Admin struct {
        ID               string
        Username         string
        PasswordHash     string
        Role             string
        Active           bool
        CreatedAt        int64
        PasswordChangedAt int64
}

// AdminRoles ranks: owner > operator > viewer.
var AdminRoles = map[string]int{"viewer": 1, "operator": 2, "owner": 3}

// Rank returns the numeric rank of a role (0 = unknown).
func Rank(role string) int { return AdminRoles[role] }

// AdminByUsername loads a dashboard account.
func (s *Store) AdminByUsername(username string) (*Admin, error) {
        return s.scanAdmin(s.Core.QueryRow(`select id, username, password_hash, role, active, created_at, password_changed_at from admin_user where username = ?`, username))
}

// AdminByID loads a dashboard account.
func (s *Store) AdminByID(id string) (*Admin, error) {
        return s.scanAdmin(s.Core.QueryRow(`select id, username, password_hash, role, active, created_at, password_changed_at from admin_user where id = ?`, id))
}

func (s *Store) scanAdmin(row interface{ Scan(...any) error }) (*Admin, error) {
        var a Admin
        if err := row.Scan(&a.ID, &a.Username, &a.PasswordHash, &a.Role, &a.Active, &a.CreatedAt, &a.PasswordChangedAt); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &a, nil
}

// ListAdmins returns every dashboard account.
func (s *Store) ListAdmins() ([]Admin, error) {
        rows, err := s.Core.Query(`select id, username, password_hash, role, active, created_at, password_changed_at from admin_user order by created_at`)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []Admin
        for rows.Next() {
                a, err := s.scanAdmin(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, *a)
        }
        return out, rows.Err()
}

// CreateAdmin inserts a dashboard account.
func (s *Store) CreateAdmin(username, passwordHash, role string, now time.Time) (string, error) {
        if Rank(role) == 0 {
                return "", errors.New("invalid_role")
        }
        if _, err := s.AdminByUsername(username); err == nil {
                return "", ErrExists
        }
        id := UUID()
        _, err := s.Core.Exec(`insert into admin_user(id, username, password_hash, role, active, created_at, password_changed_at)
                values (?, ?, ?, ?, 1, ?, ?)`, id, username, passwordHash, role, now.Unix(), now.Unix())
        return id, err
}

// SetAdminPassword replaces a password and stamps the change time.
func (s *Store) SetAdminPassword(id, passwordHash string, now time.Time) error {
        _, err := s.Core.Exec(`update admin_user set password_hash = ?, password_changed_at = ? where id = ?`, passwordHash, now.Unix(), id)
        return err
}

// SetAdminActive enables/disables an account.
func (s *Store) SetAdminActive(id string, active bool) error {
        res, err := s.Core.Exec(`update admin_user set active = ? where id = ?`, active, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrNotFound
        }
        return nil
}

// SetAdminRole changes the role of an account.
func (s *Store) SetAdminRole(id, role string) error {
        _, err := s.Core.Exec(`update admin_user set role = ? where id = ?`, role, id)
        return err
}

// CountActiveOwners returns how many active owners exist.
func (s *Store) CountActiveOwners() int {
        var n int
        _ = s.Core.QueryRow(`select count(*) from admin_user where role = 'owner' and active = 1`).Scan(&n)
        return n
}

// AdminSession is a dashboard session (token hash + per-session CSRF hash).
type AdminSession struct {
        TokenHash  []byte
        AdminID    string
        CSRFHash   []byte
        CreatedAt  int64
        LastSeenAt int64
        IP         string
}

// NewToken generates the opaque 48-char cookie token plus its SHA-256 hash.
func NewToken() (token string, hash []byte, err error) {
        raw := make([]byte, 36)
        if _, err = rand.Read(raw); err != nil {
                return "", nil, err
        }
        token = base64.RawURLEncoding.EncodeToString(raw)
        hash = TokenHash(token)
        return token, hash, nil
}

// TokenHash is the stored SHA-256 of a cookie value.
func TokenHash(token string) []byte {
        sum := sha256.Sum256([]byte(token))
        return sum[:]
}

// CreateAdminSession opens a dashboard session; it returns the raw CSRF
// token for the login response (only its hash is stored).
func (s *Store) CreateAdminSession(token string, adminID, ip string, now time.Time) (*AdminSession, string, error) {
        csrf, _, err := NewToken()
        if err != nil {
                return nil, "", err
        }
        sess := &AdminSession{TokenHash: TokenHash(token), AdminID: adminID, CSRFHash: TokenHash(csrf), CreatedAt: now.Unix(), LastSeenAt: now.Unix(), IP: ip}
        _, err = s.Runtime.Exec(`insert into admin_session(token_hash, admin_id, csrf_hash, created_at, last_seen_at, ip) values (?, ?, ?, ?, ?, ?)`,
                sess.TokenHash, sess.AdminID, sess.CSRFHash, sess.CreatedAt, sess.LastSeenAt, sess.IP)
        if err != nil {
                return nil, "", err
        }
        return sess, csrf, nil
}

// RotateSessionCSRF issues a fresh CSRF token for a session (single-use tokens).
func (s *Store) RotateSessionCSRF(tokenHash []byte, now time.Time) (string, error) {
        csrf, _, err := NewToken()
        if err != nil {
                return "", err
        }
        _, err = s.Runtime.Exec(`update admin_session set csrf_hash = ?, last_seen_at = ? where token_hash = ?`, TokenHash(csrf), now.Unix(), tokenHash)
        if err != nil {
                return "", err
        }
        return csrf, nil
}

// AdminSessionByToken loads a session (ErrNotFound when expired/signed out).
func (s *Store) AdminSessionByToken(token string) (*AdminSession, error) {
        row := s.Runtime.QueryRow(`select token_hash, admin_id, csrf_hash, created_at, last_seen_at, ip from admin_session where token_hash = ?`, TokenHash(token))
        var sess AdminSession
        if err := row.Scan(&sess.TokenHash, &sess.AdminID, &sess.CSRFHash, &sess.CreatedAt, &sess.LastSeenAt, &sess.IP); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &sess, nil
}

// TouchAdminSession updates last_seen_at.
func (s *Store) TouchAdminSession(tokenHash []byte, now time.Time) {
        _, _ = s.Runtime.Exec(`update admin_session set last_seen_at = ? where token_hash = ?`, now.Unix(), tokenHash)
}

// DeleteAdminSession signs out one session.
func (s *Store) DeleteAdminSession(tokenHash []byte) error {
        _, err := s.Runtime.Exec(`delete from admin_session where token_hash = ?`, tokenHash)
        return err
}

// DeleteAdminSessionsOf invalidates every session of an admin (password change).
func (s *Store) DeleteAdminSessionsOf(adminID string) error {
        _, err := s.Runtime.Exec(`delete from admin_session where admin_id = ?`, adminID)
        return err
}

// AddSecurityEvent records an audit event (replicated to the cloud when linked).
func (s *Store) AddSecurityEvent(kind string, detail map[string]any, now time.Time) {
        raw, _ := jsonEncodeMap(detail)
        if raw == "" {
                raw = "{}"
        }
        _, _ = s.Runtime.Exec(`insert into security_event(id, kind, detail_json, occurred_at, dirty) values (?, ?, ?, ?, 1)`, UUID(), kind, raw, now.Unix())
}
