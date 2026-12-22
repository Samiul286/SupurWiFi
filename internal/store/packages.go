package store

import (
        "crypto/sha256"
        "database/sql"
        "encoding/hex"
        "errors"
        "fmt"
        "os"
        "path/filepath"
        "regexp"
        "sort"
        "strings"
        "time"

        "bago/internal/vcode"
)

// Package is a prepaid package row.
type Package struct {
        ID              int    `json:"id"`
        Name            string `json:"name"`
        DownloadBps     int    `json:"download_bps"`
        UploadBps       int    `json:"upload_bps"`
        LimitBytes      *int64 `json:"limit_bytes"`
        DurationSeconds *int64 `json:"duration_seconds"`
        PriceMinor      int    `json:"price_minor"`
        ScheduleJSON    string `json:"-"`
        Archived        bool   `json:"archived"`
}

// PackageJSON is the admin API shape (schedule decoded, omitted when absent).
type PackageJSON struct {
        ID              int          `json:"id"`
        Name            string       `json:"name"`
        DownloadBps     int          `json:"download_bps"`
        UploadBps       int          `json:"upload_bps"`
        LimitBytes      *int64       `json:"limit_bytes"`
        DurationSeconds *int64       `json:"duration_seconds"`
        PriceMinor      int          `json:"price_minor"`
        Schedule        []ScheduleWin `json:"schedule,omitempty"`
        Archived        bool         `json:"archived"`
}

// ScheduleWin is one weekly window; stored verbatim as JSON on the row.
type ScheduleWin struct {
        Days []string `json:"days"`
        From string   `json:"from"`
        To   string   `json:"to"`
}

var pkgNameMin = regexp.MustCompile(`^.{4,}$`)

func (p *Package) toJSON() PackageJSON {
        out := PackageJSON{ID: p.ID, Name: p.Name, DownloadBps: p.DownloadBps, UploadBps: p.UploadBps,
                LimitBytes: p.LimitBytes, DurationSeconds: p.DurationSeconds, PriceMinor: p.PriceMinor, Archived: p.Archived}
        if p.ScheduleJSON != "" && p.ScheduleJSON != "null" && p.ScheduleJSON != "[]" {
                _ = jsonUnmarshal(p.ScheduleJSON, &out.Schedule)
        }
        return out
}

func jsonUnmarshal(s string, v any) error { return jsonDecode([]byte(s), v) }

const pkgCols = `id, name, download_bps, upload_bps, limit_bytes, duration_seconds, price_minor, schedule_json, archived, deleted`

func scanPackage(row interface{ Scan(...any) error }) (*Package, error) {
        var p Package
        var deleted int
        if err := row.Scan(&p.ID, &p.Name, &p.DownloadBps, &p.UploadBps, &p.LimitBytes, &p.DurationSeconds,
                &p.PriceMinor, &p.ScheduleJSON, &p.Archived, &deleted); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &p, nil
}

// ListPackages returns packages (live only, or all incl. archived).
func (s *Store) ListPackages(includeArchived bool) ([]PackageJSON, error) {
        q := `select ` + pkgCols + ` from "package" where deleted = 0`
        if !includeArchived {
                q += ` and archived = 0`
        }
        q += ` order by id`
        rows, err := s.Core.Query(q)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []PackageJSON
        for rows.Next() {
                p, err := scanPackage(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, p.toJSON())
        }
        return out, rows.Err()
}

// PackageByID loads one package.
func (s *Store) PackageByID(id int) (*Package, error) {
        return scanPackage(s.Core.QueryRow(`select `+pkgCols+` from "package" where id = ? and deleted = 0`, id))
}

// CreatePackage validates and inserts a package (IDs from 1,000,001).
func (s *Store) CreatePackage(p PackageJSON) (PackageJSON, error) {
        if !pkgNameMin.MatchString(p.Name) {
                return PackageJSON{}, errors.New("invalid_package_name")
        }
        var exists int
        s.Core.QueryRow(`select count(*) from "package" where name = ? and deleted = 0`, p.Name).Scan(&exists)
        if exists > 0 {
                return PackageJSON{}, ErrExists
        }
        var id int
        if err := s.Core.QueryRow(`select coalesce(max(id), 1000000) + 1 from "package"`).Scan(&id); err != nil {
                return PackageJSON{}, err
        }
        sched, _ := jsonEncode(p.Schedule)
        _, err := s.Core.Exec(`insert into "package"(id, name, download_bps, upload_bps, limit_bytes, duration_seconds,
                price_minor, schedule_json, archived, deleted, rev) values (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 0)`,
                id, p.Name, p.DownloadBps, p.UploadBps, p.LimitBytes, p.DurationSeconds, p.PriceMinor, sched)
        if err != nil {
                return PackageJSON{}, err
        }
        created, err := s.PackageByID(id)
        if err != nil {
                return PackageJSON{}, err
        }
        return created.toJSON(), nil
}

// UpdatePackage replaces a package (name uniqueness respected).
func (s *Store) UpdatePackage(id int, p PackageJSON) (PackageJSON, error) {
        if !pkgNameMin.MatchString(p.Name) {
                return PackageJSON{}, errors.New("invalid_package_name")
        }
        var exists int
        s.Core.QueryRow(`select count(*) from "package" where name = ? and deleted = 0 and id <> ?`, p.Name, id).Scan(&exists)
        if exists > 0 {
                return PackageJSON{}, ErrExists
        }
        sched, _ := jsonEncode(p.Schedule)
        res, err := s.Core.Exec(`update "package" set name = ?, download_bps = ?, upload_bps = ?, limit_bytes = ?,
                duration_seconds = ?, price_minor = ?, schedule_json = ?, archived = ?, rev = rev + 1
                where id = ? and deleted = 0`,
                p.Name, p.DownloadBps, p.UploadBps, p.LimitBytes, p.DurationSeconds, p.PriceMinor, sched, p.Archived, id)
        if err != nil {
                return PackageJSON{}, err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return PackageJSON{}, ErrNotFound
        }
        updated, err := s.PackageByID(id)
        if err != nil {
                return PackageJSON{}, err
        }
        return updated.toJSON(), nil
}

// Batch is a card print/issue run.
type Batch struct {
        ID           int    `json:"id"`
        PackageID    int    `json:"package_id"`
        Name         string `json:"name"`
        VoucherCount int    `json:"voucher_count"`
        PriceMinor   int    `json:"price_minor"`
        Active       bool   `json:"active"`
        Archived     bool   `json:"archived"`
        CreatedAt    int64  `json:"created_at"`
        CreatedAtNano *int64 `json:"-"`
        UsedCount    int    `json:"used_count"`
        CostMinor    int    `json:"cost_minor"`
        CostError    string `json:"-"`
}

const batchCols = `id, package_id, name, voucher_count, price_minor, active, archived, deleted, created_at`

// scanBatchRaw reads the batch row without enrichment (safe inside Rows loops).
func (s *Store) scanBatchRaw(row interface{ Scan(...any) error }) (*Batch, error) {
        var b Batch
        var deleted int
        if err := row.Scan(&b.ID, &b.PackageID, &b.Name, &b.VoucherCount, &b.PriceMinor, &b.Active, &b.Archived, &deleted, &b.CreatedAt); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &b, nil
}

func (s *Store) enrichBatch(b *Batch) {
        s.Core.QueryRow(`select count(*) from voucher where batch_id = ? and punched_at is not null and deleted = 0`, b.ID).Scan(&b.UsedCount)
        s.Core.QueryRow(`select coalesce(sum(f.amount_minor), 0) from batch_cost bc join finance_entry f on f.id = bc.entry_id where bc.batch_id = ? and f.deleted = 0`, b.ID).Scan(&b.CostMinor)
}

func (s *Store) scanBatch(row interface{ Scan(...any) error }) (*Batch, error) {
        b, err := s.scanBatchRaw(row)
        if err != nil {
                return nil, err
        }
        s.enrichBatch(b)
        return b, nil
}

// ListBatches returns batches (live, or all incl. archived).
func (s *Store) ListBatches(includeArchived bool) ([]Batch, error) {
        q := `select ` + batchCols + ` from voucher_batch where deleted = 0`
        if !includeArchived {
                q += ` and archived = 0`
        }
        q += ` order by created_at desc, id desc`
        rows, err := s.Core.Query(q)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []Batch
        for rows.Next() {
                b, err := s.scanBatchRaw(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, *b)
        }
        if err := rows.Err(); err != nil {
                return nil, err
        }
        // enrich after the result set is fully materialized (single connection)
        for i := range out {
                s.enrichBatch(&out[i])
        }
        return out, nil
}

// BatchByID loads one batch.
func (s *Store) BatchByID(id int) (*Batch, error) {
        return s.scanBatch(s.Core.QueryRow(`select `+batchCols+` from voucher_batch where id = ? and deleted = 0`, id))
}

// Voucher is one prepaid card.
type Voucher struct {
        ID              string
        BatchID         int
        PackageID       int
        CodeDigest      []byte
        CodeCipher      []byte
        Label           string
        DownloadBps     int
        UploadBps       int
        LimitBytes      *int64
        DurationSeconds *int64
        PriceMinor      int
        ScheduleJSON    string
        ValidUntil      int64
        Status          string
        BoundMAC        *string
        PunchedAt       *int64
        ExpiresAt       *int64
        Deleted         int
        LocalConsumed   int64
        OtherConsumed   int64
        UsageDirty      int
        PunchDirty      int
}

const voucherCols = `id, batch_id, package_id, code_digest, code_cipher, label, download_bps, upload_bps, limit_bytes,
        duration_seconds, price_minor, schedule_json, valid_until, status, bound_mac, punched_at, expires_at, deleted, rev,
        local_consumed, others_consumed, usage_dirty, punch_dirty`

func scanVoucher(row interface{ Scan(...any) error }) (*Voucher, error) {
        var v Voucher
        if err := row.Scan(&v.ID, &v.BatchID, &v.PackageID, &v.CodeDigest, &v.CodeCipher, &v.Label, &v.DownloadBps, &v.UploadBps,
                &v.LimitBytes, &v.DurationSeconds, &v.PriceMinor, &v.ScheduleJSON, &v.ValidUntil, &v.Status, &v.BoundMAC,
                &v.PunchedAt, &v.ExpiresAt, &v.Deleted, new(int), &v.LocalConsumed, &v.OtherConsumed, &v.UsageDirty, &v.PunchDirty); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        return &v, nil
}

// LookupVoucher finds a live voucher by HMAC digest of its normalized code.
func (s *Store) LookupVoucher(digest []byte) (*Voucher, error) {
        v, err := scanVoucher(s.Core.QueryRow(`select `+voucherCols+` from voucher where code_digest = ? and deleted = 0 limit 1`, digest))
        if err != nil {
                return nil, err
        }
        return v, nil
}

// VoucherByID loads one voucher.
func (s *Store) VoucherByID(id string) (*Voucher, error) {
        return scanVoucher(s.Core.QueryRow(`select `+voucherCols+` from voucher where id = ? and deleted = 0`, id))
}

// VoucherState derives the display state from stored status + counters.
func VoucherState(v *Voucher, now time.Time) string {
        switch v.Status {
        case "paused":
                return "paused"
        case "revoked":
                return "revoked"
        }
        if v.PunchedAt != nil && v.ExpiresAt != nil && now.Unix() >= *v.ExpiresAt {
                return "expired"
        }
        if v.LimitBytes != nil && *v.LimitBytes > 0 && v.LocalConsumed+v.OtherConsumed >= *v.LimitBytes {
                return "exhausted"
        }
        if v.PunchedAt == nil {
                return "unused"
        }
        return "active"
}

// CreateBatch issues count vouchers with unique random codes, snapshotting
// the package onto each card, and optionally records a batch cost expense.
func (s *Store) CreateBatch(pkg *Package, name string, count, codeLength, validDays int, costAmount int, costCategory string, now time.Time) (*Batch, []VoucherBrief, []string, error) {
        hmacKey, err := s.Secret("voucher_hmac_key", 32)
        if err != nil {
                return nil, nil, nil, err
        }
        encKey, err := s.Secret("voucher_enc_key", 32)
        if err != nil {
                return nil, nil, nil, err
        }
        var id int
        if err := s.Core.QueryRow(`select coalesce(max(id), 1000000) + 1 from voucher_batch`).Scan(&id); err != nil {
                return nil, nil, nil, err
        }
        createdAt := now.Unix()
        if _, err := s.Core.Exec(`insert into voucher_batch(id, package_id, name, voucher_count, price_minor, active, archived,
                deleted, created_at, rev) values (?, ?, ?, ?, ?, 1, 0, 0, ?, 0)`,
                id, pkg.ID, name, count, pkg.PriceMinor, createdAt); err != nil {
                return nil, nil, nil, err
        }
        validUntil := now.AddDate(10, 0, 0).Unix()
        if validDays > 0 {
                validUntil = now.AddDate(0, 0, validDays).Unix()
        }
        briefs := make([]VoucherBrief, 0, count)
        codes := make([]string, 0, count)
        tx, err := s.Core.Begin()
        if err != nil {
                return nil, nil, nil, err
        }
        defer tx.Rollback()
        for i := 0; i < count; i++ {
                var code string
                for attempt := 0; attempt < 200; attempt++ {
                        candidate, err := vcode.RandomDigits(codeLength)
                        if err != nil {
                                return nil, nil, nil, err
                        }
                        digest := vcode.Digest(hmacKey, candidate)
                        var exists int
                        if err := tx.QueryRow(`select count(*) from voucher where code_digest = ?`, digest).Scan(&exists); err != nil {
                                return nil, nil, nil, err
                        }
                        if exists == 0 {
                                code = candidate
                                break
                        }
                }
                if code == "" {
                        return nil, nil, nil, fmt.Errorf("create batch %d-digit codes: no free %d-digit codes left", codeLength, codeLength)
                }
                cipher, err := vcode.Seal(encKey, []byte(code))
                if err != nil {
                        return nil, nil, nil, err
                }
                vid := uuid()
                sched := pkg.ScheduleJSON
                if sched == "" {
                        sched = "null"
                }
                if _, err := tx.Exec(`insert into voucher(id, batch_id, package_id, code_digest, code_cipher, label, download_bps, upload_bps,
                        limit_bytes, duration_seconds, price_minor, schedule_json, valid_until, status)
                        values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'ready')`,
                        vid, id, pkg.ID, vcode.Digest(hmacKey, code), cipher, pkg.Name, pkg.DownloadBps, pkg.UploadBps,
                        pkg.LimitBytes, pkg.DurationSeconds, pkg.PriceMinor, sched, validUntil); err != nil {
                        return nil, nil, nil, err
                }
                briefs = append(briefs, VoucherBrief{ID: vid, Code: code, Used: false})
                codes = append(codes, code)
        }
        if err := tx.Commit(); err != nil {
                return nil, nil, nil, err
        }
        batch, err := s.BatchByID(id)
        if err != nil {
                return nil, nil, nil, err
        }
        return batch, briefs, codes, nil
}

// VoucherBrief is the {id, code, used} shape from the create/codes endpoints.
type VoucherBrief struct {
        ID   string `json:"id"`
        Code string `json:"code"`
        Used bool   `json:"used"`
}

// BatchCodes decrypts every code of a batch (for print/copy).
func (s *Store) BatchCodes(batchID int) ([]VoucherBrief, error) {
        encKey, err := s.Secret("voucher_enc_key", 32)
        if err != nil {
                return nil, err
        }
        rows, err := s.Core.Query(`select id, code_cipher, punched_at is not null from voucher where batch_id = ? and deleted = 0 order by rowid`, batchID)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        var out []VoucherBrief
        for rows.Next() {
                var b VoucherBrief
                var cipher []byte
                var used bool
                if err := rows.Scan(&b.ID, &cipher, &used); err != nil {
                        return nil, err
                }
                code, err := vcode.Open(encKey, cipher)
                if err != nil {
                        return nil, err
                }
                b.Code, b.Used = code, used
                out = append(out, b)
        }
        return out, rows.Err()
}

// VoucherRow is the admin list shape.
type VoucherRow struct {
        ID            string  `json:"id"`
        BatchID       int     `json:"batch_id"`
        PackageID     int     `json:"package_id"`
        Label         string  `json:"label"`
        Status        string  `json:"status"`
        State         string  `json:"state"`
        LimitBytes    *int64  `json:"limit_bytes"`
        ConsumedBytes int64   `json:"consumed_bytes"`
        PriceMinor    int     `json:"price_minor"`
        BoundMAC      *string `json:"bound_mac,omitempty"`
        PunchedAt     *string `json:"punched_at,omitempty"`
        ExpiresAt     *string `json:"expires_at,omitempty"`
        ValidUntil    string  `json:"valid_until"`
}

// SearchVouchers lists vouchers by free-text query (code or MAC) or by batch.
func (s *Store) SearchVouchers(query string, batchID int, limit int, now time.Time) ([]VoucherRow, error) {
        if limit <= 0 {
                limit = 50
        }
        var (
                rows *sql.Rows
                err  error
        )
        order := `order by rowid desc`
        if query != "" {
                hmacKey, _ := s.Secret("voucher_hmac_key", 32)
                digest := vcode.Digest(hmacKey, vcode.Normalize(query))
                rows, err = s.Core.Query(`select `+voucherCols+` from voucher where deleted = 0 and (code_digest = ? or bound_mac like ?) limit ?`,
                        digest, "%"+strings.ToLower(query)+"%", limit)
        } else {
                rows, err = s.Core.Query(`select `+voucherCols+` from voucher where deleted = 0 and batch_id = ? `+order, batchID)
        }
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := []VoucherRow{}
        for rows.Next() {
                v, err := scanVoucher(rows)
                if err != nil {
                        return nil, err
                }
                out = append(out, voucherRowOf(v, now))
        }
        return out, rows.Err()
}

func voucherRowOf(v *Voucher, now time.Time) VoucherRow {
        r := VoucherRow{ID: v.ID, BatchID: v.BatchID, PackageID: v.PackageID, Label: v.Label, Status: v.Status,
                State: VoucherState(v, now), LimitBytes: v.LimitBytes,
                ConsumedBytes: v.LocalConsumed + v.OtherConsumed, PriceMinor: v.PriceMinor,
                ValidUntil: time.Unix(v.ValidUntil, 0).UTC().Format(time.RFC3339)}
        if v.BoundMAC != nil {
                r.BoundMAC = v.BoundMAC
        }
        if v.PunchedAt != nil {
                t := time.Unix(*v.PunchedAt, 0).UTC().Format(time.RFC3339)
                r.PunchedAt = &t
        }
        if v.ExpiresAt != nil {
                t := time.Unix(*v.ExpiresAt, 0).UTC().Format(time.RFC3339)
                r.ExpiresAt = &t
        }
        return r
}

// SetVoucherStatus moves a card between ready/paused/revoked.
func (s *Store) SetVoucherStatus(id, status string) error {
        res, err := s.Core.Exec(`update voucher set status = ? where id = ? and deleted = 0`, status, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrNotFound
        }
        return nil
}

// ResetVoucherDevice clears the device binding (404-equivalent when unbound).
func (s *Store) ResetVoucherDevice(id string) error {
        res, err := s.Core.Exec(`update voucher set bound_mac = null, punch_dirty = 1 where id = ? and bound_mac is not null and deleted = 0`, id)
        if err != nil {
                return err
        }
        if n, _ := res.RowsAffected(); n == 0 {
                return ErrNotFound
        }
        return nil
}

// PunchVoucher stamps first activation.
func (s *Store) PunchVoucher(id, mac string, punchedAt, expiresAt int64) error {
        _, err := s.Core.Exec(`update voucher set bound_mac = ?, punched_at = ?, expires_at = ?, punch_dirty = 1, rev = rev + 1
                where id = ?`, mac, punchedAt, nullZero(expiresAt), id)
        return err
}

// VoucherAddUsage records usage against a voucher (dirty-flag pipeline).
func (s *Store) VoucherAddUsage(id string, bytes int64) error {
        _, err := s.Core.Exec(`update voucher set local_consumed = local_consumed + ?, usage_dirty = 1 where id = ?`, bytes, id)
        return err
}

// AddBatchCost records (or extends) a batch's printing/service expense.
func (s *Store) AddBatchCost(batch *Batch, amountMinor int, category, note string, day string, now time.Time) (string, error) {
        tx, err := s.Core.Begin()
        if err != nil {
                return "", err
        }
        defer tx.Rollback()
        entryID := uuid()
        if note == "" {
                note = "Cost " + batch.Name
        }
        if _, err := tx.Exec(`insert into finance_entry(id, direction, category, amount_minor, day, note, created_at, deleted)
                values (?, 'expense', ?, ?, ?, ?, ?, 0)`, entryID, category, amountMinor, day, note, now.Unix()); err != nil {
                return "", err
        }
        if _, err := tx.Exec(`insert into batch_cost(entry_id, batch_id) values (?, ?)`, entryID, batch.ID); err != nil {
                return "", err
        }
        if err := tx.Commit(); err != nil {
                return "", err
        }
        return entryID, nil
}

// DeleteBatch soft-deletes a batch and all of its vouchers inside one transaction.
// It returns the deleted voucher IDs so the caller can close any active sessions.
func (s *Store) DeleteBatch(id int) ([]string, error) {
        tx, err := s.Core.Begin()
        if err != nil {
                return nil, err
        }
        defer tx.Rollback()
        var exists int
        if err := tx.QueryRow(`select 1 from voucher_batch where id = ? and deleted = 0`, id).Scan(&exists); err != nil {
                if errors.Is(err, sql.ErrNoRows) {
                        return nil, ErrNotFound
                }
                return nil, err
        }
        rows, err := tx.Query(`select id from voucher where batch_id = ? and deleted = 0`, id)
        if err != nil {
                return nil, err
        }
        var voucherIDs []string
        for rows.Next() {
                var vid string
                if err := rows.Scan(&vid); err != nil {
                        rows.Close()
                        return nil, err
                }
                voucherIDs = append(voucherIDs, vid)
        }
        rows.Close()
        if err := rows.Err(); err != nil {
                return nil, err
        }
        if _, err := tx.Exec(`update voucher set deleted = 1, status = 'revoked' where batch_id = ? and deleted = 0`, id); err != nil {
                return nil, err
        }
        if _, err := tx.Exec(`update voucher_batch set deleted = 1, active = 0 where id = ? and deleted = 0`, id); err != nil {
                return nil, err
        }
        if err := tx.Commit(); err != nil {
                return nil, err
        }
        return voucherIDs, nil
}

// GetDesigns returns saved card designs keyed by package ("" = default).
func (s *Store) GetDesigns() (map[string]map[string]any, error) {
        rows, err := s.Core.Query(`select package_id, design_json from card_design`)
        if err != nil {
                return nil, err
        }
        defer rows.Close()
        out := map[string]map[string]any{}
        for rows.Next() {
                var pid, raw string
                if err := rows.Scan(&pid, &raw); err != nil {
                        return nil, err
                }
                var d map[string]any
                if err := jsonDecode([]byte(raw), &d); err != nil {
                        continue
                }
                out[pid] = d
        }
        return out, rows.Err()
}

// PutDesign saves a design for one package ("" default via path "default").
func (s *Store) PutDesign(pkgKey string, design map[string]any, now time.Time) error {
        raw, err := jsonEncodeMap(design)
        if err != nil {
                return err
        }
        _, err = s.Core.Exec(`insert into card_design(package_id, design_json, updated_at) values (?, ?, ?)
                on conflict(package_id) do update set design_json = excluded.design_json, updated_at = excluded.updated_at`,
                pkgKey, raw, now.Unix())
        return err
}

// ResetDesign removes a package design (falls back to the default).
func (s *Store) ResetDesign(pkgKey string) error {
        _, err := s.Core.Exec(`delete from card_design where package_id = ?`, pkgKey)
        return err
}

// AssetsDir is where uploaded design images live (inside the data dir).
func (s *Store) AssetsDir() string { return filepath.Join(s.DataDir, "assets") }

// SaveAsset stores a data: URL image; id = sha256 + extension.
func (s *Store) SaveAsset(dataURL string) (string, int, error) {
        idx := strings.Index(dataURL, ";base64,")
        if !strings.HasPrefix(dataURL, "data:") || idx <= 5 {
                return "", 0, errors.New("invalid_image")
        }
        mime := strings.TrimPrefix(dataURL[:idx], "data:")
        raw, err := base64Decode(dataURL[idx+len(";base64,"):])
        if err != nil || len(raw) == 0 {
                return "", 0, errors.New("invalid_image")
        }
        sum := sha256.Sum256(raw)
        ext := ".bin"
        switch {
        case strings.Contains(mime, "png"):
                ext = ".png"
        case strings.Contains(mime, "jpeg"), strings.Contains(mime, "jpg"):
                ext = ".jpg"
        case strings.Contains(mime, "webp"):
                ext = ".webp"
        }
        id := hex.EncodeToString(sum[:]) + ext
        if err := os.MkdirAll(s.AssetsDir(), 0o700); err != nil {
                return "", 0, err
        }
        if err := os.WriteFile(filepath.Join(s.AssetsDir(), id), raw, 0o600); err != nil {
                return "", 0, err
        }
        return id, len(raw), nil
}

// AssetPath resolves an asset id to its file (safe name check).
func (s *Store) AssetPath(id string) (string, error) {
        if !regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|webp|bin)$`).MatchString(id) {
                return "", ErrNotFound
        }
        p := filepath.Join(s.AssetsDir(), id)
        if _, err := os.Stat(p); err != nil {
                return "", ErrNotFound
        }
        return p, nil
}

// SortedKeys is a tiny helper used by handlers.
func SortedKeys(m map[string]map[string]any) []string {
        keys := make([]string, 0, len(m))
        for k := range m {
                keys = append(keys, k)
        }
        sort.Strings(keys)
        return keys
}

func nullZero(v int64) any {
        if v == 0 {
                return nil
        }
        return v
}
